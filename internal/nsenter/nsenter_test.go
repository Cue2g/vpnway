//go:build linux

package nsenter

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseNSLink(t *testing.T) {
	if n, err := ParseNSLink("net:[4026531840]"); err != nil || n != 4026531840 {
		t.Fatal(n, err)
	}
	for _, bad := range []string{"mnt:[1]", "net:[x]", "net:[1", ""} {
		if _, err := ParseNSLink(bad); err == nil {
			t.Error(bad)
		}
	}
}

func TestProcInodeSelfMatchesInode(t *testing.T) {
	a, err := ProcInode("/proc", os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	b, err := Inode("/proc/self/ns/net")
	if err != nil || a != b {
		t.Fatal(a, b, err)
	}
	if _, err := ProcInode("/proc", 0); err == nil {
		t.Fatal("pid 0")
	}
	if _, err := Inode("/nonexistent"); err == nil {
		t.Fatal("missing")
	}
}

func TestDoOwnNamespace(t *testing.T) {
	// Entrar en el namespace propio requiere CAP_SYS_ADMIN; sin root debe fallar limpio.
	called := false
	err := Do("/proc/self/ns/net", func() error { called = true; return nil })
	if os.Geteuid() == 0 {
		if err != nil || !called {
			t.Fatal(err)
		}
		return
	}
	if err == nil || called {
		t.Fatal("should fail without privileges")
	}
}

func TestDoMissingPath(t *testing.T) {
	if err := Do("/nonexistent/ns", func() error { return nil }); err == nil {
		t.Fatal("want error")
	}
	if _, err := Listen("/nonexistent", "tcp", "127.0.0.1:0"); err == nil {
		t.Fatal("listen")
	}
	if _, err := ListenPacket("/nonexistent", "udp", "127.0.0.1:0"); err == nil {
		t.Fatal("listenpacket")
	}
}

func TestDoAsRootPropagatesError(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("requiere root")
	}
	want := errors.New("x")
	if err := Do("/proc/self/ns/net", func() error { return want }); !errors.Is(err, want) {
		t.Fatal(err)
	}
	l, err := Listen("/proc/self/ns/net", "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l.Close()
	var _ net.Listener = l
}

func TestValidate(t *testing.T) {
	ok := ExecSpec{NSPath: "/run/netns/vpnway", Argv: []string{"curl"}}
	if ok.Validate() != nil {
		t.Fatal("ok")
	}
	for _, s := range []ExecSpec{
		{NSPath: "x"},
		{NSPath: "x", Argv: []string{""}},
		{Argv: []string{"a"}},
		{NSPath: "x", Argv: []string{"a"}, UID: -1},
	} {
		if s.Validate() == nil {
			t.Errorf("%+v", s)
		}
	}
}

func TestLookPath(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "miapp")
	os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755)
	os.WriteFile(filepath.Join(dir, "noexec"), nil, 0o644)
	os.Mkdir(filepath.Join(dir, "carpeta"), 0o755)
	env := []string{"HOME=/x", "PATH=/nonexistent::" + dir}
	if p, err := LookPath("miapp", env); err != nil || p != bin {
		t.Fatal(p, err)
	}
	if p, _ := LookPath("/abs/path", env); p != "/abs/path" {
		t.Fatal(p)
	}
	for _, n := range []string{"noexec", "carpeta", "nada"} {
		if _, err := LookPath(n, env); !errors.Is(err, exec.ErrNotFound) {
			t.Error(n, err)
		}
	}
	if p, err := LookPath("sh", nil); err != nil || !strings.HasSuffix(p, "/sh") {
		t.Fatal("default PATH", p, err)
	}
}

func TestExecErrorsBeforeExec(t *testing.T) {
	if err := Exec(ExecSpec{}); err == nil {
		t.Fatal("invalid spec")
	}
	if err := Exec(ExecSpec{NSPath: "/nonexistent", Argv: []string{"true"}}); err == nil {
		t.Fatal("missing ns")
	}
	if os.Geteuid() != 0 {
		// Sin privilegios setns falla y nunca se llega a ejecutar nada.
		if err := Exec(ExecSpec{NSPath: "/proc/self/ns/net", Argv: []string{"true"}, UID: os.Getuid(), GID: os.Getgid()}); err == nil || !strings.Contains(err.Error(), "setns") {
			t.Fatal(err)
		}
	}
}
