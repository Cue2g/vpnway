package daemon

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"vpnway/internal/config"
	"vpnway/internal/netinfo"
	"vpnway/internal/rules"
	"vpnway/internal/status"
)

type fakeNS struct {
	mu                        sync.Mutex
	exists, ifc               bool
	ensures, downs, teardowns int
	ensureErr, downErr, tdErr error
}

func (f *fakeNS) Ensure() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensures++
	if f.ensureErr != nil {
		return f.ensureErr
	}
	f.exists, f.ifc = true, true
	return nil
}
func (f *fakeNS) Down() error        { f.downs++; return f.downErr }
func (f *fakeNS) Teardown() error    { f.teardowns++; f.exists, f.ifc = false, false; return f.tdErr }
func (f *fakeNS) Path() string       { return "/run/netns/vpnway" }
func (f *fakeNS) Exists() bool       { f.mu.Lock(); defer f.mu.Unlock(); return f.exists }
func (f *fakeNS) HostIfExists() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.ifc }

type fakeRouter struct {
	mu      sync.Mutex
	applies []config.Config
	err     error
	removes int
	rmErr   error
	set     rules.Set
}

func (r *fakeRouter) Apply(c config.Config, _ netinfo.Info) (rules.Plan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.applies = append(r.applies, c)
	if r.err != nil {
		return rules.Plan{}, r.err
	}
	r.set = r.set.Other()
	return rules.Plan{Set: r.set}, nil
}
func (r *fakeRouter) Remove() error { r.removes++; return r.rmErr }
func (r *fakeRouter) count() int    { r.mu.Lock(); defer r.mu.Unlock(); return len(r.applies) }

type fakeDNS struct {
	starts  int
	running bool
	err     error
}

func (d *fakeDNS) Start() error {
	d.starts++
	if d.err != nil {
		return d.err
	}
	d.running = true
	return nil
}
func (d *fakeDNS) Stop()         { d.running = false }
func (d *fakeDNS) Running() bool { return d.running }

type env struct {
	d      *Daemon
	ns     *fakeNS
	router *fakeRouter
	dns    *fakeDNS
	info   netinfo.Info
	detErr error
	inode  uint64
	logs   []string
	dir    string
}

func newEnv(t *testing.T) *env {
	e := &env{ns: &fakeNS{}, router: &fakeRouter{}, dns: &fakeDNS{}, inode: 1, dir: t.TempDir(),
		info: netinfo.Info{VPNUp: true, VPNDev: "tun0", LANDev: "enp5s0", LANGateway: "192.168.0.1"}}
	e.d = &Daemon{
		ConfigPath: filepath.Join(e.dir, "config.json"),
		StatusPath: filepath.Join(e.dir, "run/status.json"),
		Version:    "test",
		NS:         e.ns, Router: e.router, DNS: e.dns,
		Detect:  func(string) (netinfo.Info, error) { return e.info, e.detErr },
		Inode:   func(string) (uint64, error) { return e.inode, nil },
		Queries: func() int { return 7 },
		Now:     func() time.Time { return time.Unix(1000, 0) },
		Logf:    func(f string, a ...any) { e.logs = append(e.logs, fmt.Sprintf(f, a...)) },
	}
	return e
}

func TestTickAppliesOnceThenOnlyOnChange(t *testing.T) {
	e := newEnv(t)
	st := e.d.Tick()
	if !st.Applied || st.Error != "" || e.router.count() != 1 || e.ns.ensures != 1 || e.dns.starts != 1 {
		t.Fatalf("%+v applies=%d", st, e.router.count())
	}
	if st.DNSQueries != 7 || st.NetnsInode != 1 || st.Version != "test" || !st.Running {
		t.Fatalf("%+v", st)
	}
	e.d.Tick()
	e.d.Tick()
	if e.router.count() != 1 || e.dns.starts != 1 {
		t.Fatal("no change should not reapply", e.router.count())
	}
	// La VPN cae.
	e.info.VPNUp, e.info.VPNDev = false, ""
	e.d.Tick()
	if e.router.count() != 2 {
		t.Fatal("vpn change")
	}
	// Cambio de modo en el fichero.
	config.Save(e.d.ConfigPath, config.Config{Mode: config.ModeDirectExcept, KillSwitch: true})
	st = e.d.Tick()
	if e.router.count() != 3 || st.Mode != config.ModeDirectExcept || e.router.applies[2].Mode != config.ModeDirectExcept {
		t.Fatal("mode change")
	}
	// Alguien borró el veth.
	e.ns.ifc = false
	e.d.Tick()
	if e.router.count() != 4 || e.ns.ensures != 4 {
		t.Fatal("namespace repair")
	}
	// Status publicado.
	got, err := status.Read(e.d.StatusPath)
	if err != nil || !got.Applied || got.Mode != config.ModeDirectExcept {
		t.Fatal(got, err)
	}
}

func TestTickRestartsDNSWhenNamespaceChanges(t *testing.T) {
	e := newEnv(t)
	e.d.Tick()
	e.inode = 2
	e.d.Tick()
	if e.dns.starts != 2 {
		t.Fatal("inode change", e.dns.starts)
	}
	e.dns.running = false
	e.d.Tick()
	if e.dns.starts != 3 {
		t.Fatal("dns died")
	}
	e.dns.err = errors.New("addr in use")
	e.dns.running = false
	st := e.d.Tick()
	if !strings.Contains(st.Error, "dns: addr in use") {
		t.Fatal(st.Error)
	}
}

func TestTickErrors(t *testing.T) {
	e := newEnv(t)
	e.detErr = errors.New("sin ip")
	st := e.d.Tick()
	if st.Applied || !strings.Contains(st.Error, "detectar red") || e.router.count() != 0 {
		t.Fatal(st)
	}
	e.detErr = nil
	e.ns.ensureErr = errors.New("ns")
	if st := e.d.Tick(); st.Applied || !strings.Contains(st.Error, "namespace: ns") {
		t.Fatal(st)
	}
	e.ns.ensureErr = nil
	e.router.err = errors.New("rt")
	if st := e.d.Tick(); st.Applied || !strings.Contains(st.Error, "enrutado: rt") {
		t.Fatal(st)
	}
	// Tras el fallo se reintenta en cada pasada aunque no cambie nada.
	n := e.router.count()
	e.d.Tick()
	if e.router.count() != n+1 {
		t.Fatal("retry")
	}
	e.router.err = nil
	if st := e.d.Tick(); !st.Applied || st.Error != "" {
		t.Fatal("recovered", st)
	}
	// Errores repetidos solo se registran una vez.
	cnt := 0
	for _, l := range e.logs {
		if strings.Contains(l, "enrutado: rt") {
			cnt++
		}
	}
	if cnt != 1 {
		t.Fatal("logged", cnt)
	}
}

func TestTickBadConfigFallsBackToDefault(t *testing.T) {
	e := newEnv(t)
	config.Save(e.d.ConfigPath, config.Default())
	writeFile(e.d.ConfigPath, `{"mode":"loco"}`)
	st := e.d.Tick()
	if !st.Applied || st.Mode != config.ModeVPNOnly || !strings.Contains(st.Error, "config:") {
		t.Fatal(st)
	}
}

func TestTickStatusWriteFailureIsLogged(t *testing.T) {
	e := newEnv(t)
	e.d.StatusPath = filepath.Join(e.d.ConfigPath, "x", "status.json") // padre inexistente/archivo
	writeFile(e.d.ConfigPath, `{"mode":"vpn-only"}`)
	e.d.Tick()
	if !strings.Contains(strings.Join(e.logs, "\n"), "no se pudo escribir el estado") {
		t.Fatal(e.logs)
	}
}

func TestTickWithoutOptionalDeps(t *testing.T) {
	e := newEnv(t)
	e.d.DNS, e.d.Inode, e.d.Queries, e.d.Logf, e.d.Now, e.d.StatusPath = nil, nil, nil, nil, nil, ""
	if st := e.d.Tick(); !st.Applied || st.UpdatedAt.IsZero() {
		t.Fatal(st)
	}
}

func TestLoopTicksAndWakes(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	wake := make(chan struct{})
	done := make(chan struct{})
	go func() { e.d.Loop(ctx, 10*time.Millisecond, wake); close(done) }()
	time.Sleep(30 * time.Millisecond)
	before := e.router.count()
	wake <- struct{}{} // fuerza reaplicar aunque no haya cambios
	deadline := time.Now().Add(time.Second)
	for e.router.count() == before && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
	if e.router.count() <= before {
		t.Fatal("wake should force apply")
	}
}

func TestShutdown(t *testing.T) {
	e := newEnv(t)
	e.d.Tick()
	if err := e.d.Shutdown(false); err != nil {
		t.Fatal(err)
	}
	if e.ns.downs != 1 || e.router.removes != 1 || e.ns.teardowns != 0 || e.dns.running {
		t.Fatal("shutdown")
	}
	st, _ := status.Read(e.d.StatusPath)
	if st.Running {
		t.Fatal("status must say stopped")
	}
	if err := e.d.Shutdown(true); err != nil || e.ns.teardowns != 1 {
		t.Fatal("teardown")
	}
	e.ns.downErr = errors.New("down")
	e.router.rmErr = errors.New("rm")
	e.ns.tdErr = errors.New("td")
	if err := e.d.Shutdown(true); err == nil || err.Error() != "down" {
		t.Fatal(err)
	}
	st, _ = status.Read(e.d.StatusPath)
	if st.Error != "down" {
		t.Fatal(st)
	}
	e.ns.downErr = nil
	if err := e.d.Shutdown(true); err == nil || err.Error() != "rm" {
		t.Fatal(err)
	}
	e.router.rmErr = nil
	if err := e.d.Shutdown(true); err == nil || err.Error() != "td" {
		t.Fatal(err)
	}
	e.d.DNS = nil
	e.d.StatusPath = ""
	e.ns.tdErr = nil
	if err := e.d.Shutdown(false); err != nil {
		t.Fatal(err)
	}
}

func writeFile(p, s string) { _ = osWriteFile(p, []byte(s)) }
