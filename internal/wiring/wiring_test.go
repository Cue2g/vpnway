package wiring

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vpnway/internal/config"
	"vpnway/internal/execx"
	"vpnway/internal/launcher"
	"vpnway/internal/status"
)

func TestExitCode(t *testing.T) {
	if c, err := ExitCode(nil); c != 0 || err != nil {
		t.Fatal()
	}
	err := exec.Command("sh", "-c", "exit 5").Run()
	if c, err := ExitCode(err); c != 5 || err != nil {
		t.Fatal(c, err)
	}
	if c, err := ExitCode(errors.New("x")); c != 1 || err == nil {
		t.Fatal(c, err)
	}
}

func TestLaunchAndCapture(t *testing.T) {
	envf := filepath.Join(t.TempDir(), "env")
	os.WriteFile(envf, nil, 0o600)
	if code, err := Launch(launcher.Prepared{Argv: []string{"sh", "-c", "exit 3"}}, false); code != 3 || err != nil {
		t.Fatal(code, err)
	}
	if code, err := Launch(launcher.Prepared{Argv: []string{"sh", "-c", "exit 126"}, EnvFile: envf}, false); code != 126 || err != nil {
		t.Fatal(code, err)
	}
	if _, err := os.Stat(envf); !os.IsNotExist(err) {
		t.Fatal("env file should be removed when helper did not run")
	}
	if code, err := Launch(launcher.Prepared{Argv: []string{"true"}}, true); code != 0 || err != nil {
		t.Fatal(code, err)
	}
	if _, err := Launch(launcher.Prepared{Argv: []string{"/nonexistent/x"}}, true); err == nil {
		t.Fatal("start error")
	}
	if out, err := Capture(launcher.Prepared{Argv: []string{"echo", "hola"}}); out != "hola\n" || err != nil {
		t.Fatal(out, err)
	}
}

func TestElevateUsesPkexec(t *testing.T) {
	// Un pkexec falso en el PATH que imprime sus argumentos.
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "pkexec"), []byte("#!/bin/sh\necho \"$@\" > "+filepath.Join(dir, "args")+"\nexit 4\n"), 0o755)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	code, err := Elevate("/usr/bin/vpnway")([]string{"mode", "vpn-only"})
	if code != 4 || err != nil {
		t.Fatal(code, err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "args"))
	if strings.TrimSpace(string(b)) != "/usr/bin/vpnway mode vpn-only" {
		t.Fatal(string(b))
	}
}

func TestSystemctlMissing(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if err := Systemctl("status"); err == nil {
		t.Fatal("want error")
	}
}

func TestNewEnv(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "/tmp/xdgdata")
	t.Setenv("XDG_CONFIG_HOME", "/tmp/xdgcfg")
	var out, errb bytes.Buffer
	e := NewEnv("9.9", &out, &errb)
	if e.Version != "9.9" || e.ConfigPath != config.SystemPath || e.StatusPath != status.Path ||
		e.AppsPath != "/tmp/xdgcfg/vpnway/apps.json" || e.AppsDir != "/tmp/xdgdata/applications" || e.DataHome != "/tmp/xdgdata" {
		t.Fatalf("%+v", e)
	}
	if e.Self == "" || e.Getuid() != os.Getuid() {
		t.Fatal("self/uid")
	}
	if ps, err := e.Procs(); err != nil || len(ps) == 0 {
		t.Fatal("procs", err)
	}
	if _, err := e.NSInode(); err == nil && !fileExists("/run/netns/vpnway") {
		t.Fatal("inode without netns")
	}
	if e.Daemon == nil || e.Teardown == nil || e.PublicIP == nil || e.Launch == nil || e.Elevate == nil {
		t.Fatal("missing funcs")
	}
	t.Setenv("XDG_DATA_HOME", "")
	if e := NewEnv("x", &out, &errb); !strings.HasSuffix(e.AppsDir, ".local/share/applications") {
		t.Fatal(e.AppsDir)
	}
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

func TestNewDaemonWithFakeRunner(t *testing.T) {
	f := execx.NewFake()
	d := NewDaemon("t", f)
	if d.ConfigPath != config.SystemPath || d.Version != "t" || d.NS == nil || d.Router == nil || d.DNS == nil || d.Queries() != 0 {
		t.Fatalf("%+v", d)
	}
	f.On("ip -j -4 route show table main", `[{"dst":"default","gateway":"192.168.0.1","dev":"eth0","metric":100}]`, nil)
	info, err := d.Detect("")
	if err != nil || info.LANDev != "eth0" {
		t.Fatal(info, err)
	}
	// El proxy DNS intenta abrir sockets dentro de un namespace inexistente: error limpio.
	if err := d.DNS.Start(); err == nil {
		t.Fatal("dns start without netns")
	}
	_ = time.Second
}
