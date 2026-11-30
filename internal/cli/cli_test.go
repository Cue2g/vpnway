package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vpnway/internal/config"
	"vpnway/internal/launcher"
	"vpnway/internal/netinfo"
	"vpnway/internal/nsproc"
	"vpnway/internal/status"
)

type harness struct {
	e          *Env
	out, err   *bytes.Buffer
	uid        int
	elevated   [][]string
	systemctl  [][]string
	launched   []launcher.Prepared
	launchCode int
	launchErr  error
	capture    string
	captureErr error
	dir        string
	now        time.Time
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	dir := t.TempDir()
	h := &harness{out: &bytes.Buffer{}, err: &bytes.Buffer{}, uid: 1000, dir: dir, now: time.Unix(5000, 0)}
	sys := filepath.Join(dir, "share")
	os.MkdirAll(filepath.Join(sys, "applications"), 0o755)
	os.WriteFile(filepath.Join(sys, "applications/brave-browser.desktop"),
		[]byte("[Desktop Entry]\nType=Application\nName=Brave Web Browser\nExec=/usr/bin/brave-browser-stable %U\nIcon=brave-browser\n"), 0o644)
	os.WriteFile(filepath.Join(sys, "applications/bad.desktop"),
		[]byte("[Desktop Entry]\nType=Application\nName=Bad\nExec=\"unterminated\n"), 0o644)
	envmap := map[string]string{"XDG_RUNTIME_DIR": filepath.Join(dir, "run"), "LANG": "es_ES.UTF-8"}
	h.e = &Env{
		Stdout: h.out, Stderr: h.err, Version: "1.2.3",
		Getenv:  func(k string) string { return envmap[k] },
		Environ: func() []string { return []string{"XDG_RUNTIME_DIR=" + envmap["XDG_RUNTIME_DIR"], "HOME=/home/u"} },
		Getuid:  func() int { return h.uid },
		Getwd:   func() (string, error) { return "/home/u", nil },
		Now:     func() time.Time { return h.now },

		ConfigPath: filepath.Join(dir, "etc/config.json"),
		StatusPath: filepath.Join(dir, "status.json"),
		AppsPath:   filepath.Join(dir, "cfg/apps.json"),
		AppsDir:    filepath.Join(dir, "local/applications"),
		DataDirs:   []string{sys},
		Home:       "/home/u",
		DataHome:   filepath.Join(dir, "data"),
		Self:       "/usr/bin/vpnway",

		Launch: func(p launcher.Prepared, detach bool) (int, error) {
			h.launched = append(h.launched, p)
			return h.launchCode, h.launchErr
		},
		Capture: func(p launcher.Prepared) (string, error) {
			h.launched = append(h.launched, p)
			return h.capture, h.captureErr
		},
		Elevate:    func(a []string) (int, error) { h.elevated = append(h.elevated, a); return 0, nil },
		Systemctl:  func(a ...string) error { h.systemctl = append(h.systemctl, a); return nil },
		LookPath:   func(s string) (string, error) { return "/usr/bin/" + s, nil },
		FileExists: func(string) bool { return true },
		PublicIP:   func() (string, error) { return "1.1.1.1", nil },
		NSInode:    func() (uint64, error) { return 111, nil },
		Procs: func() ([]nsproc.Proc, error) {
			return []nsproc.Proc{
				{PID: 1, Exe: "/usr/bin/curl", NetNS: 111},
				{PID: 2, Exe: "/usr/bin/spotify", NetNS: 999},
			}, nil
		},
		Daemon:   func(context.Context) error { return nil },
		Teardown: func() error { return nil },
		GUI:      func() error { return nil },
	}
	return h
}

func (h *harness) run(args ...string) int {
	h.out.Reset()
	h.err.Reset()
	return Main(args, h.e)
}

func (h *harness) writeStatus(st status.Status) {
	st.UpdatedAt = h.now
	status.Write(h.e.StatusPath, st)
}

func liveStatus() status.Status {
	return status.Status{Running: true, Applied: true, Version: "1.2.3", Mode: config.ModeVPNOnly, KillSwitch: true, AllowLAN: true,
		Info: netinfo.Info{VPNUp: true, VPNName: "TunnelBear Spain", VPNDev: "tun0", LANDev: "enp5s0", LANGateway: "192.168.0.1"}}
}

func TestHelpVersionUnknown(t *testing.T) {
	h := newHarness(t)
	for _, a := range [][]string{{}, {"help"}, {"--help"}} {
		if h.run(a...) != 0 || !strings.Contains(h.out.String(), "vpn-only") {
			t.Fatal("help")
		}
	}
	if h.run("version") != 0 || h.out.String() != "vpnway 1.2.3\n" {
		t.Fatal(h.out.String())
	}
	if h.run("bailar") != 1 || !strings.Contains(h.err.String(), "desconocido") {
		t.Fatal(h.err.String())
	}
}

func TestStatus(t *testing.T) {
	h := newHarness(t)
	if h.run("status") != 3 || !strings.Contains(h.out.String(), "APAGADO") {
		t.Fatal(h.out.String())
	}
	st := liveStatus()
	st.Error = "aviso x"
	h.writeStatus(st)
	if h.run("status") != 0 {
		t.Fatal(h.err.String())
	}
	o := h.out.String()
	for _, want := range []string{"modo: vpn-only", "«TunnelBear Spain»", "Apps en vpnway: curl (1)", "⚠ aviso x", "Kill switch: sí"} {
		if !strings.Contains(o, want) {
			t.Errorf("falta %q en:\n%s", want, o)
		}
	}
	// Estado viejo = servicio muerto.
	h.now = h.now.Add(time.Hour)
	if h.run("status") != 3 {
		t.Fatal("stale")
	}
	h.now = h.now.Add(-time.Hour)
	// JSON.
	if h.run("status", "--json") != 0 {
		t.Fatal()
	}
	var m map[string]any
	if err := json.Unmarshal(h.out.Bytes(), &m); err != nil || m["alive"] != true {
		t.Fatal(err, h.out.String())
	}
	if h.run("status", "--nope") != 2 {
		t.Fatal("bad flag")
	}
	// Sin apps y VPN caída.
	h.e.Procs = func() ([]nsproc.Proc, error) { return nil, nil }
	st = liveStatus()
	st.Info.VPNUp = false
	h.writeStatus(st)
	h.run("status")
	if !strings.Contains(h.out.String(), "ninguna") || !strings.Contains(h.out.String(), "desconectada") {
		t.Fatal(h.out.String())
	}
}

func TestManagedProcsErrors(t *testing.T) {
	h := newHarness(t)
	h.e.NSInode = func() (uint64, error) { return 0, errors.New("x") }
	if h.e.managedProcs() != nil || h.e.OutsideInstances("a") != 0 {
		t.Fatal()
	}
	h.e.NSInode = func() (uint64, error) { return 1, nil }
	h.e.Procs = func() ([]nsproc.Proc, error) { return nil, errors.New("x") }
	if h.e.managedProcs() != nil || h.e.OutsideInstances("a") != 0 {
		t.Fatal()
	}
	h.e.NSInode = nil
	if h.e.managedProcs() != nil || h.e.OutsideInstances("a") != 0 {
		t.Fatal()
	}
}

func TestModeShowAndElevate(t *testing.T) {
	h := newHarness(t)
	if h.run("mode") != 0 || !strings.Contains(h.out.String(), "vpn-only — Solo") {
		t.Fatal(h.out.String())
	}
	if h.run("mode", "raro") != 1 {
		t.Fatal("invalid")
	}
	// No root: se relanza con pkexec.
	if h.run("mode", "direct-except") != 0 || len(h.elevated) != 1 || strings.Join(h.elevated[0], " ") != "mode direct-except" {
		t.Fatal(h.elevated)
	}
	// Root: guarda y recarga el servicio.
	h.uid = 0
	if h.run("mode", "direct-except") != 0 {
		t.Fatal(h.err.String())
	}
	c, _ := config.Load(h.e.ConfigPath)
	if c.Mode != config.ModeDirectExcept || len(h.systemctl) != 1 || h.systemctl[0][0] != "reload" {
		t.Fatal(c, h.systemctl)
	}
}

func TestElevateFailure(t *testing.T) {
	h := newHarness(t)
	h.e.Elevate = func([]string) (int, error) { return 0, errors.New("cancelado") }
	if h.run("mode", "vpn-only") != 1 || !strings.Contains(h.err.String(), "cancelado") {
		t.Fatal(h.err.String())
	}
	h.e.Elevate = func([]string) (int, error) { return 126, nil }
	if h.run("apply") != 126 {
		t.Fatal("exit code passthrough")
	}
}

func TestBrokenConfig(t *testing.T) {
	h := newHarness(t)
	os.MkdirAll(filepath.Dir(h.e.ConfigPath), 0o755)
	os.WriteFile(h.e.ConfigPath, []byte("{"), 0o644)
	for _, a := range [][]string{{"mode"}, {"vpn"}, {"set", "lan", "on"}} {
		if h.run(a...) != 1 {
			t.Error(a)
		}
	}
}

func TestSaveConfigFailure(t *testing.T) {
	h := newHarness(t)
	h.uid = 0
	f := filepath.Join(h.dir, "file")
	os.WriteFile(f, nil, 0o644)
	h.e.ConfigPath = filepath.Join(f, "config.json")
	if h.run("mode", "vpn-only") != 1 || h.run("set", "lan", "off") != 1 {
		t.Fatal("save error")
	}
}

func TestSet(t *testing.T) {
	h := newHarness(t)
	h.uid = 0
	if h.run("set", "kill-switch", "off") != 0 || h.run("set", "lan", "no") != 0 {
		t.Fatal(h.err.String())
	}
	c, _ := config.Load(h.e.ConfigPath)
	if c.KillSwitch || c.AllowLAN {
		t.Fatal(c)
	}
	h.run("set", "lan", "sí")
	if c, _ := config.Load(h.e.ConfigPath); !c.AllowLAN {
		t.Fatal("on")
	}
	for _, bad := range [][]string{{"set"}, {"set", "lan", "quizás"}, {"set", "color", "on"}} {
		if h.run(bad...) != 1 {
			t.Error(bad)
		}
	}
	for _, v := range []string{"on", "yes", "true", "1", "off", "false", "0"} {
		if _, err := parseOnOff(v); err != nil {
			t.Error(v)
		}
	}
}

func TestVPN(t *testing.T) {
	h := newHarness(t)
	if h.run("vpn") != 0 || !strings.Contains(h.out.String(), "auto") {
		t.Fatal()
	}
	h.uid = 0
	h.run("vpn", "TunnelBear", "Spain")
	h.run("vpn")
	if strings.TrimSpace(h.out.String()) != "TunnelBear Spain" {
		t.Fatal(h.out.String())
	}
	h.run("vpn", "auto")
	if c, _ := config.Load(h.e.ConfigPath); c.VPN != "" {
		t.Fatal(c.VPN)
	}
}

func TestAppsAddRemoveFlow(t *testing.T) {
	h := newHarness(t)
	if h.run("apps") != 0 || !strings.Contains(h.out.String(), "No tienes apps") {
		t.Fatal()
	}
	if h.run("installed") != 0 || !strings.Contains(h.out.String(), "brave-browser") {
		t.Fatal(h.out.String())
	}
	if h.run("add", "--desktop", "brave-browser.desktop") != 0 {
		t.Fatal(h.err.String())
	}
	launcherFile := filepath.Join(h.e.AppsDir, "vpnway-brave-browser.desktop")
	b, err := os.ReadFile(launcherFile)
	if err != nil || !strings.Contains(string(b), "Exec=/usr/bin/vpnway run --app brave-browser") {
		t.Fatal(string(b), err)
	}
	if h.run("add", "--name", "Mi Curl", "--no-isolate", "--no-launcher", "--", "curl", "-s", "ifconfig.me") != 0 {
		t.Fatal(h.err.String())
	}
	h.run("apps")
	if !strings.Contains(h.out.String(), "mi-curl") || !strings.Contains(h.out.String(), "curl -s ifconfig.me") {
		t.Fatal(h.out.String())
	}
	a, _ := config.LoadApps(h.e.AppsPath)
	if app, _ := a.Find("mi-curl"); app.Isolate {
		t.Fatal("no-isolate")
	}
	if h.run("remove", "brave-browser") != 0 {
		t.Fatal(h.err.String())
	}
	if _, err := os.Stat(launcherFile); !os.IsNotExist(err) {
		t.Fatal("launcher should be removed")
	}
	if h.run("remove", "brave-browser") != 1 || h.run("remove") != 1 {
		t.Fatal("errors")
	}
}

func TestAddErrors(t *testing.T) {
	h := newHarness(t)
	for _, a := range [][]string{{"add"}, {"add", "--desktop", "nada"}, {"add", "--desktop", "bad"}, {"add", "--bogus"}} {
		if h.run(a...) == 0 {
			t.Error(a)
		}
	}
	// Lista de apps corrupta.
	os.MkdirAll(filepath.Dir(h.e.AppsPath), 0o755)
	os.WriteFile(h.e.AppsPath, []byte("x"), 0o644)
	for _, a := range [][]string{{"apps"}, {"add", "--", "x"}, {"remove", "x"}, {"run", "--app", "x"}} {
		if h.run(a...) != 1 {
			t.Error(a)
		}
	}
}

func TestAddSaveAndLauncherErrors(t *testing.T) {
	h := newHarness(t)
	f := filepath.Join(h.dir, "file")
	os.WriteFile(f, nil, 0o644)
	h.e.AppsDir = filepath.Join(f, "apps")
	if h.run("add", "--", "curl") != 1 || !strings.Contains(h.err.String(), "lanzador") {
		t.Fatal(h.err.String())
	}
	h.e.AppsPath = filepath.Join(f, "apps.json")
	if h.run("add", "--", "curl") != 1 {
		t.Fatal("save")
	}
}

func TestRemoveErrors(t *testing.T) {
	h := newHarness(t)
	h.run("add", "--no-launcher", "--", "curl")
	f := filepath.Join(h.dir, "file")
	os.WriteFile(f, nil, 0o644)
	h.e.AppsDir = f // RemoveLauncher dentro de un fichero -> error
	if h.run("remove", "curl") != 1 {
		t.Fatal("launcher remove error")
	}
	h.run("add", "--no-launcher", "--", "curl")
	h.e.AppsPath = filepath.Join(f, "x.json")
	if h.run("remove", "curl") != 1 {
		t.Fatal("load error")
	}
}

func TestRun(t *testing.T) {
	h := newHarness(t)
	if h.run("run") != 1 {
		t.Fatal("usage")
	}
	if h.run("run", "--", "curl") != 1 || !strings.Contains(h.err.String(), "no está en marcha") {
		t.Fatal(h.err.String())
	}
	st := liveStatus()
	st.Applied, st.Error = false, "boom"
	h.writeStatus(st)
	if h.run("run", "--", "curl") != 1 || !strings.Contains(h.err.String(), "boom") {
		t.Fatal(h.err.String())
	}
	h.writeStatus(liveStatus())
	h.launchCode = 7
	if h.run("run", "--", "spotify") != 7 {
		t.Fatal("exit code")
	}
	if !strings.Contains(h.err.String(), "ya está abierto fuera") {
		t.Fatal("warning expected", h.err.String())
	}
	p := h.launched[len(h.launched)-1]
	if p.Argv[0] != "pkexec" || p.AppArgv[0] != "spotify" {
		t.Fatal(p)
	}
	// App guardada de navegador: aislada con perfil propio.
	h.run("add", "--desktop", "brave-browser")
	h.launchCode = 0
	if h.run("run", "--app", "brave-browser", "https://x") != 0 {
		t.Fatal(h.err.String())
	}
	p = h.launched[len(h.launched)-1]
	if !strings.HasPrefix(p.AppArgv[1], "--user-data-dir=") || p.AppArgv[2] != "https://x" {
		t.Fatal(p.AppArgv)
	}
	if h.run("run", "--no-isolate", "--app", "brave-browser") != 0 || len(h.launched[len(h.launched)-1].AppArgv) != 1 {
		t.Fatal("no isolate")
	}
	if h.run("run", "--app", "nada") != 1 || h.run("run", "--bogus") != 2 {
		t.Fatal("errors")
	}
	h.launchErr = errors.New("pkexec missing")
	if h.run("run", "--", "curl") != 1 || !strings.Contains(h.err.String(), "pkexec missing") {
		t.Fatal(h.err.String())
	}
}

func TestRunBadSavedExecAndPrepareError(t *testing.T) {
	h := newHarness(t)
	h.writeStatus(liveStatus())
	config.SaveApps(h.e.AppsPath, config.Apps{Apps: []config.App{{ID: "x", Name: "X", Exec: `"roto`}}})
	if h.run("run", "--app", "x") != 1 {
		t.Fatal("bad exec")
	}
	f := filepath.Join(h.dir, "file")
	os.WriteFile(f, nil, 0o644)
	h.e.Environ = func() []string { return []string{"XDG_RUNTIME_DIR=" + f} }
	h.e.Getwd = func() (string, error) { return "", errors.New("x") }
	if h.run("run", "--", "curl") != 1 {
		t.Fatal("prepare error")
	}
}

func TestIPAndCheck(t *testing.T) {
	h := newHarness(t)
	if h.run("ip") != 0 || h.out.String() != "1.1.1.1\n" {
		t.Fatal(h.out.String())
	}
	h.e.PublicIP = func() (string, error) { return "", errors.New("offline") }
	if h.run("ip") != 1 {
		t.Fatal()
	}
	if h.run("check") != 1 || !strings.Contains(h.out.String(), "error: offline") {
		t.Fatal(h.out.String())
	}
	h.e.PublicIP = func() (string, error) { return "1.1.1.1", nil }
	h.writeStatus(liveStatus())
	h.capture = "2.2.2.2\n"
	if h.run("check") != 0 || !strings.Contains(h.out.String(), "Dentro de vpnway: 2.2.2.2") {
		t.Fatal(h.out.String())
	}
	p := h.launched[len(h.launched)-1]
	if p.AppArgv[0] != "/usr/bin/vpnway" || p.AppArgv[1] != "ip" {
		t.Fatal(p.AppArgv)
	}
	h.capture = "1.1.1.1"
	h.run("check")
	if !strings.Contains(h.out.String(), "coinciden") {
		t.Fatal(h.out.String())
	}
	h.captureErr = errors.New("bloqueado")
	h.run("check")
	if !strings.Contains(h.out.String(), "sin conexión") {
		t.Fatal(h.out.String())
	}
	f := filepath.Join(h.dir, "file")
	os.WriteFile(f, nil, 0o644)
	h.e.Environ = func() []string { return []string{"XDG_RUNTIME_DIR=" + f} }
	if h.run("check") != 1 {
		t.Fatal("prepare error")
	}
}

func TestDoctor(t *testing.T) {
	h := newHarness(t)
	h.writeStatus(liveStatus())
	if h.run("doctor") != 0 || !strings.Contains(h.out.String(), "Todo correcto") {
		t.Fatal(h.out.String())
	}
	h.e.LookPath = func(s string) (string, error) { return "", errors.New("no") }
	h.e.FileExists = func(string) bool { return false }
	st := liveStatus()
	st.Applied, st.Info = false, netinfo.Info{}
	h.writeStatus(st)
	if h.run("doctor") != 1 || !strings.Contains(h.out.String(), "10 problema") {
		t.Fatal(h.out.String())
	}
	if !DefaultFileExists("/") || DefaultFileExists("/nonexistent") {
		t.Fatal("DefaultFileExists")
	}
}

func TestRootOnlyCommands(t *testing.T) {
	h := newHarness(t)
	if h.run("daemon") != 1 || h.run("teardown") != 1 {
		t.Fatal("must need root")
	}
	h.uid = 0
	if h.run("daemon") != 0 || h.run("teardown") != 0 {
		t.Fatal("root ok")
	}
	h.e.Daemon = func(context.Context) error { return errors.New("x") }
	h.e.Teardown = func() error { return errors.New("y") }
	if h.run("daemon") != 1 || h.run("teardown") != 1 {
		t.Fatal("errors")
	}
	if h.run("apply") != 0 || h.run("off") != 0 || strings.Join(h.systemctl[0], " ") != "restart vpnway.service" || h.systemctl[1][0] != "stop" {
		t.Fatal(h.systemctl)
	}
	h.e.Systemctl = func(...string) error { return errors.New("z") }
	if h.run("apply") != 1 {
		t.Fatal()
	}
}

func TestGUI(t *testing.T) {
	h := newHarness(t)
	if h.run("gui") != 0 {
		t.Fatal()
	}
	h.e.GUI = func() error { return errors.New("sin pantalla") }
	if h.run("gui") != 1 {
		t.Fatal()
	}
}
