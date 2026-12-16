package vm

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"vpnway/internal/cli"
	"vpnway/internal/config"
	"vpnway/internal/launcher"
	"vpnway/internal/netinfo"
	"vpnway/internal/nsproc"
	"vpnway/internal/status"
)

type fx struct {
	v        *VM
	dir      string
	now      time.Time
	procs    []nsproc.Proc
	elevated [][]string
	elevCode int
	elevErr  error
	launched []launcher.Prepared
	capture  string
	capErr   error
	ipErr    error
	kills    []int
	killErr  error
}

func newFx(t *testing.T) *fx {
	t.Helper()
	f := &fx{dir: t.TempDir(), now: time.Unix(9000, 0)}
	share := filepath.Join(f.dir, "share")
	os.MkdirAll(filepath.Join(share, "applications"), 0o755)
	os.MkdirAll(filepath.Join(share, "icons/hicolor/256x256/apps"), 0o755)
	os.WriteFile(filepath.Join(share, "icons/hicolor/256x256/apps/brave-browser.png"), []byte("png"), 0o644)
	os.WriteFile(filepath.Join(share, "applications/brave-browser.desktop"),
		[]byte("[Desktop Entry]\nType=Application\nName=Brave Web Browser\nExec=/usr/bin/brave-browser-stable %U\nIcon=brave-browser\nComment=Navegar\n"), 0o644)
	os.WriteFile(filepath.Join(share, "applications/spotify.desktop"),
		[]byte("[Desktop Entry]\nType=Application\nName=Spotify\nExec=spotify %U\nIcon=spotify-client\n"), 0o644)
	os.WriteFile(filepath.Join(share, "applications/bad.desktop"),
		[]byte("[Desktop Entry]\nType=Application\nName=Bad\nExec=\"roto\n"), 0o644)
	rt := filepath.Join(f.dir, "rt")
	e := &cli.Env{
		Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{}, Version: "t",
		Getenv:  func(k string) string { return map[string]string{"LANG": "es_ES"}[k] },
		Environ: func() []string { return []string{"XDG_RUNTIME_DIR=" + rt} },
		Getuid:  func() int { return 1000 },
		Getwd:   func() (string, error) { return "/", nil },
		Now:     func() time.Time { return f.now },

		ConfigPath: filepath.Join(f.dir, "etc/config.json"),
		StatusPath: filepath.Join(f.dir, "status.json"),
		AppsPath:   filepath.Join(f.dir, "apps.json"),
		AppsDir:    filepath.Join(f.dir, "applications"),
		DataDirs:   []string{share},
		Home:       "/home/u", DataHome: filepath.Join(f.dir, "data"), Self: "/usr/bin/vpnway",

		Launch:    func(p launcher.Prepared, d bool) (int, error) { f.launched = append(f.launched, p); return 0, nil },
		Capture:   func(p launcher.Prepared) (string, error) { return f.capture, f.capErr },
		Elevate:   func(a []string) (int, error) { f.elevated = append(f.elevated, a); return f.elevCode, f.elevErr },
		Systemctl: func(...string) error { return nil },
		PublicIP:  func() (string, error) { return "1.1.1.1", f.ipErr },
		NSInode:   func() (uint64, error) { return 111, nil },
		Procs:     func() ([]nsproc.Proc, error) { return f.procs, nil },
		Kill:      func(pid int) error { f.kills = append(f.kills, pid); return f.killErr },
		Daemon:    func(context.Context) error { return nil },
	}
	f.v = &VM{E: e}
	return f
}

func (f *fx) live(mut func(*status.Status)) {
	st := status.Status{Running: true, Applied: true, Mode: config.ModeVPNOnly, KillSwitch: true, AllowLAN: true,
		Info: netinfo.Info{VPNUp: true, VPNName: "TunnelBear Spain", VPNDev: "tun0", LANDev: "enp5s0", LANGateway: "192.168.0.1"}, UpdatedAt: f.now}
	if mut != nil {
		mut(&st)
	}
	status.Write(f.v.E.StatusPath, st)
}

func TestHeadline(t *testing.T) {
	base := status.Status{Running: true, Applied: true, Mode: config.ModeVPNOnly, Info: netinfo.Info{VPNUp: true}}
	cases := []struct {
		alive bool
		st    status.Status
		title string
		tone  Tone
	}{
		{false, base, "SERVICIO APAGADO", ToneOff},
		{true, base, "APPS PROTEGIDAS", ToneGood},
		{true, status.Status{Running: true, Applied: true, Mode: config.ModeDirectExcept, Info: netinfo.Info{LANGateway: "x"}}, "APPS EN DIRECTO", ToneDirect},
		{true, status.Status{Running: true, Applied: true, Mode: config.ModeVPNOnly, KillSwitch: true}, "APPS BLOQUEADAS", ToneDanger},
		{true, status.Status{Running: true, Applied: true, Mode: config.ModeVPNOnly}, "SIN PROTECCIÓN", ToneWarning},
		{true, status.Status{Running: true, Error: "x"}, "ERROR", ToneDanger},
	}
	for _, c := range cases {
		title, sub, tone := Headline(c.alive, c.st)
		if title != c.title || tone != c.tone || sub == "" {
			t.Errorf("%v: %s %s", c.st, title, tone)
		}
	}
}

func TestBadgeAndSection(t *testing.T) {
	if BadgeFor(config.ModeVPNOnly) != "VPN" || BadgeFor(config.ModeDirectExcept) != "DIRECTO" {
		t.Fatal("badge")
	}
	if !strings.Contains(SectionTitle(config.ModeVPNOnly), "VPN") || !strings.Contains(SectionTitle(config.ModeDirectExcept), "sin VPN") {
		t.Fatal("section")
	}
}

func TestStateOffline(t *testing.T) {
	f := newFx(t)
	s := f.v.State()
	if s.Alive || s.Tone != ToneOff || s.Mode != config.ModeVPNOnly || len(s.Apps) != 0 || s.Err != "" {
		t.Fatalf("%+v", s)
	}
	config.Save(f.v.E.ConfigPath, config.Config{Mode: config.ModeDirectExcept})
	if s := f.v.State(); s.Mode != config.ModeDirectExcept || s.Badge != "DIRECTO" {
		t.Fatal("mode from config when offline")
	}
}

func TestStateWithAppsAndProcesses(t *testing.T) {
	f := newFx(t)
	f.live(nil)
	brave := f.v.Installed("brave")
	if len(brave) != 1 {
		t.Fatal(brave)
	}
	if _, err := f.v.Add(brave[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := f.v.AddCommand("Mi curl", "curl -s ifconfig.me"); err != nil {
		t.Fatal(err)
	}
	f.procs = []nsproc.Proc{
		{PID: 1, Exe: "/opt/brave.com/brave/brave", NetNS: 111},
		{PID: 2, Exe: "/opt/brave.com/brave/brave", NetNS: 111},
		{PID: 3, Exe: "/usr/bin/bash", Cmdline: []string{"/bin/bash", "/usr/bin/brave-browser-stable"}, NetNS: 111},
		{PID: 4, Exe: "/usr/bin/htop", NetNS: 111},
		{PID: 5, Exe: "/usr/bin/curl", NetNS: 999},
	}
	s := f.v.State()
	if !s.Alive || s.Tone != ToneGood || len(s.Apps) != 2 {
		t.Fatalf("%+v", s)
	}
	b := s.Apps[0]
	if b.App.ID != "brave-browser" || b.Running != 3 || !strings.HasSuffix(b.IconPath, "brave-browser.png") {
		t.Fatalf("%+v", b)
	}
	c := s.Apps[1]
	if c.App.ID != "mi-curl" || c.Running != 0 || c.Outside != 1 {
		t.Fatalf("%+v", c)
	}
	if len(s.Others) != 1 || s.Others[0] != "htop" {
		t.Fatal(s.Others)
	}
	if !NeedsCloseWarning(c) || NeedsCloseWarning(b) {
		t.Fatal("warnings")
	}
	// Navegador aislado abierto fuera: no hace falta avisar (usa otro perfil).
	if NeedsCloseWarning(AppView{App: b.App, Outside: 3}) {
		t.Fatal("isolated browser")
	}
	if !NeedsCloseWarning(AppView{App: config.App{Exec: ""}, Outside: 1}) {
		t.Fatal("empty exec")
	}
	// Ya no se ofrece como instalable.
	if len(f.v.Installed("brave")) != 0 {
		t.Fatal("already added")
	}
}

func TestOutsidePIDsAndClose(t *testing.T) {
	f := newFx(t)
	brave := f.v.Installed("brave")
	if len(brave) != 1 {
		t.Fatal(brave)
	}
	if _, err := f.v.Add(brave[0]); err != nil {
		t.Fatal(err)
	}
	f.procs = []nsproc.Proc{
		{PID: 10, Exe: "/opt/brave.com/brave/brave", NetNS: 111},
		{PID: 11, Exe: "/opt/brave.com/brave/brave", NetNS: 222},
		{PID: 12, Exe: "/usr/bin/spotify", NetNS: 222},
		{PID: 13, Exe: "/usr/bin/bash", Cmdline: []string{"/bin/bash", "/usr/bin/brave-browser-stable"}, NetNS: 222},
	}
	pids, err := f.v.OutsidePIDs("brave-browser")
	if err != nil || !slices.Equal(pids, []int{11, 13}) {
		t.Fatalf("%v %v", pids, err)
	}
	n, err := f.v.CloseOutside("brave-browser")
	if err != nil || n != 2 || !slices.Equal(f.kills, []int{11, 13}) {
		t.Fatalf("n=%d err=%v kills=%v", n, err, f.kills)
	}
	if _, err := f.v.CloseOutside("no-existe"); err == nil {
		t.Fatal("missing app")
	}
	f.killErr = errors.New("sin permiso")
	f.kills = nil
	if n, err := f.v.CloseOutside("brave-browser"); n != 0 || err == nil {
		t.Fatalf("kill error: %d %v", n, err)
	}
}

func TestStateErrors(t *testing.T) {
	f := newFx(t)
	os.MkdirAll(filepath.Dir(f.v.E.ConfigPath), 0o755)
	os.WriteFile(f.v.E.ConfigPath, []byte("{"), 0o644)
	if s := f.v.State(); s.Err == "" || s.Config.Mode != config.ModeVPNOnly {
		t.Fatal("config error")
	}
	os.Remove(f.v.E.ConfigPath)
	os.WriteFile(f.v.E.AppsPath, []byte("x"), 0o644)
	if s := f.v.State(); s.Err == "" {
		t.Fatal("apps error")
	}
	os.Remove(f.v.E.AppsPath)
	f.v.E.NSInode = func() (uint64, error) { return 0, errors.New("x") }
	if s := f.v.State(); len(s.Others) != 0 {
		t.Fatal()
	}
	f.v.E.NSInode = nil
	f.v.State()
}

func TestInstalledFilter(t *testing.T) {
	f := newFx(t)
	if n := len(f.v.Installed("")); n != 3 {
		t.Fatal(n)
	}
	if got := f.v.Installed("NAVEGAR"); len(got) != 1 || got[0].ID != "brave-browser" {
		t.Fatal("filter by comment", got)
	}
	if len(f.v.Installed("zzz")) != 0 {
		t.Fatal()
	}
}

func TestAddErrors(t *testing.T) {
	f := newFx(t)
	for _, e := range f.v.Installed("bad") {
		if _, err := f.v.Add(e); err == nil {
			t.Fatal("bad exec")
		}
	}
	if _, err := f.v.AddCommand("x", `"roto`); err == nil {
		t.Fatal()
	}
	if _, err := f.v.AddCommand("x", "   "); err == nil {
		t.Fatal()
	}
	if app, err := f.v.AddCommand("", "htop"); err != nil || app.ID != "htop" {
		t.Fatal(app, err)
	}
}

func TestRemoveAndLaunch(t *testing.T) {
	f := newFx(t)
	f.v.AddCommand("Curl", "curl -s ifconfig.me")
	if err := f.v.Launch("curl"); err == nil {
		t.Fatal("service off")
	}
	f.live(nil)
	if err := f.v.Launch("curl"); err != nil {
		t.Fatal(err)
	}
	if len(f.launched) != 1 || f.launched[0].AppArgv[0] != "curl" {
		t.Fatal(f.launched)
	}
	if err := f.v.Launch("nada"); err == nil {
		t.Fatal("missing")
	}
	if err := f.v.Remove("curl"); err != nil {
		t.Fatal(err)
	}
	if err := f.v.Remove("curl"); err == nil {
		t.Fatal("twice")
	}
	config.SaveApps(f.v.E.AppsPath, config.Apps{Apps: []config.App{{ID: "r", Exec: `"roto`}}})
	if err := f.v.Launch("r"); err == nil {
		t.Fatal("bad exec")
	}
	os.WriteFile(f.v.E.AppsPath, []byte("x"), 0o644)
	if err := f.v.Launch("r"); err == nil {
		t.Fatal("bad apps")
	}
	// PrepareApp falla.
	config.SaveApps(f.v.E.AppsPath, config.Apps{Apps: []config.App{{ID: "c", Exec: "curl"}}})
	file := filepath.Join(f.dir, "file")
	os.WriteFile(file, nil, 0o644)
	f.v.E.Environ = func() []string { return []string{"XDG_RUNTIME_DIR=" + file} }
	if err := f.v.Launch("c"); err == nil {
		t.Fatal("prepare")
	}
}

func TestElevatedActions(t *testing.T) {
	f := newFx(t)
	if f.v.SetMode(config.ModeDirectExcept) != nil || f.v.SetKillSwitch(false) != nil || f.v.SetLAN(true) != nil || f.v.StartService() != nil {
		t.Fatal()
	}
	want := []string{"mode direct-except", "set kill-switch off", "set lan on", "apply"}
	for i, w := range want {
		if strings.Join(f.elevated[i], " ") != w {
			t.Fatal(f.elevated)
		}
	}
	f.elevCode = 126
	if err := f.v.SetMode(config.ModeVPNOnly); err == nil || !strings.Contains(err.Error(), "126") {
		t.Fatal(err)
	}
	f.elevErr = errors.New("sin agente polkit")
	if err := f.v.SetLAN(false); err == nil {
		t.Fatal()
	}
}

func TestIPs(t *testing.T) {
	f := newFx(t)
	if o, i := f.v.IPs(); o != "1.1.1.1" || i != "servicio apagado" {
		t.Fatal(o, i)
	}
	f.live(nil)
	f.capture = "2.2.2.2\n"
	if o, i := f.v.IPs(); o != "1.1.1.1" || i != "2.2.2.2" {
		t.Fatal(o, i)
	}
	f.capErr = errors.New("x")
	if _, i := f.v.IPs(); i != "bloqueada" {
		t.Fatal(i)
	}
	f.ipErr = errors.New("offline")
	if o, _ := f.v.IPs(); o != "sin conexión" {
		t.Fatal(o)
	}
	file := filepath.Join(f.dir, "file")
	os.WriteFile(file, nil, 0o644)
	f.v.E.Environ = func() []string { return []string{"XDG_RUNTIME_DIR=" + file} }
	if _, i := f.v.IPs(); i != "error" {
		t.Fatal(i)
	}
}

func TestProgramBases(t *testing.T) {
	if len(programBases(nil)) != 0 {
		t.Fatal()
	}
	m := programBases([]string{"/usr/bin/google-chrome-stable"})
	if !m["google-chrome-stable"] || !m["chrome"] {
		t.Fatal(m)
	}
	if cmdlineMatches(nsproc.Proc{}, m) {
		t.Fatal()
	}
}

func TestFaugusPythonModule(t *testing.T) {
	m := programBases([]string{"faugus-launcher"})
	tray := nsproc.Proc{PID: 10, Comm: "python3", Exe: "/usr/bin/python3.13",
		Cmdline: []string{"/usr/bin/python3", "-m", "faugus.tray_only"}}
	ui := nsproc.Proc{PID: 11, Exe: "/usr/bin/python3.13",
		Cmdline: []string{"/usr/bin/python3", "-m", "faugus.launcher", "--ui-child"}}
	other := nsproc.Proc{PID: 12, Exe: "/usr/bin/python3.13",
		Cmdline: []string{"/usr/bin/python3", "-m", "http.server"}}
	if !procMatches(tray, m) || !procMatches(ui, m) {
		t.Fatal("faugus no reconocido", m)
	}
	if procMatches(other, m) {
		t.Fatal("otro módulo de python reconocido como faugus")
	}
}

func TestCloseInside(t *testing.T) {
	g, k, p := closeGrace, closeForce, closePoll
	closeGrace, closeForce, closePoll = 40*time.Millisecond, 40*time.Millisecond, time.Millisecond
	defer func() { closeGrace, closeForce, closePoll = g, k, p }()

	for _, tc := range []struct {
		name            string
		dieTerm, dieKil bool
		wantErr         bool
	}{
		{"termina con SIGTERM", true, true, false},
		{"necesita SIGKILL", false, true, false},
		{"no se puede cerrar", false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFx(t)
			alive := map[int]bool{20: true, 21: true}
			var terms, kills []int
			f.v.E.NSInode = func() (uint64, error) { return 7, nil }
			f.v.E.Procs = func() ([]nsproc.Proc, error) {
				ps := []nsproc.Proc{{PID: 10, Exe: "/usr/bin/brave", NetNS: 1}, {PID: os.Getpid(), Exe: "/usr/bin/vpnway", NetNS: 7}}
				for pid := range alive {
					ps = append(ps, nsproc.Proc{PID: pid, Exe: "/usr/bin/brave", NetNS: 7})
				}
				return ps, nil
			}
			f.v.E.Kill = func(pid int) error {
				terms = append(terms, pid)
				if tc.dieTerm {
					delete(alive, pid)
				}
				return nil
			}
			f.v.E.ForceKill = func(pid int) error {
				kills = append(kills, pid)
				if tc.dieKil {
					delete(alive, pid)
				}
				return nil
			}
			ps, err := f.v.Inside()
			if err != nil || !slices.Equal(ProcNames(ps), []string{"brave (2)"}) {
				t.Fatal(ps, err)
			}
			if err := f.v.CloseInside(); (err != nil) != tc.wantErr {
				t.Fatal(err)
			}
			slices.Sort(terms)
			if !slices.Equal(terms, []int{20, 21}) {
				t.Fatal("SIGTERM una sola vez y solo a los de dentro:", terms)
			}
			if tc.dieTerm != (len(kills) == 0) {
				t.Fatal("SIGKILL", kills)
			}
			for _, pid := range kills {
				if pid != 20 && pid != 21 {
					t.Fatal("SIGKILL fuera de vpnway:", pid)
				}
			}
		})
	}
}

func TestInsideWithoutNamespace(t *testing.T) {
	f := newFx(t)
	f.v.E.NSInode = func() (uint64, error) { return 0, errors.New("x") }
	if ps, err := f.v.Inside(); err != nil || len(ps) != 0 {
		t.Fatal(ps, err)
	}
	if err := f.v.CloseInside(); err != nil {
		t.Fatal(err)
	}
}
