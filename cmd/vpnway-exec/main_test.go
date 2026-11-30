package main

import (
	"bytes"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"vpnway/internal/launcher"
	"vpnway/internal/nsenter"
)

func base(t *testing.T) (*deps, *nsenter.ExecSpec, *bytes.Buffer) {
	var got nsenter.ExecSpec
	errb := &bytes.Buffer{}
	env := map[string]string{"PKEXEC_UID": "1000"}
	d := &deps{
		Args:     []string{"--cwd", "/home/u", "--", "curl", "-s"},
		Getenv:   func(k string) string { return env[k] },
		Geteuid:  func() int { return 0 },
		Getuid:   func() int { return 0 },
		Stderr:   errb,
		NSPath:   "/run/netns/vpnway",
		NSExists: func(string) bool { return true },
		UserInfo: func(uid int) (int, []int, string, error) { return 1000, []int{27, 1000}, "/home/u", nil },
		Exec:     func(s nsenter.ExecSpec) error { got = s; return errors.New("exec devolvió") },
	}
	return d, &got, errb
}

func TestRunBuildsSpecForPkexecUser(t *testing.T) {
	d, got, errb := base(t)
	if code := run(*d); code != 1 {
		t.Fatal(code)
	}
	if got.UID != 1000 || got.GID != 1000 || !reflect.DeepEqual(got.Groups, []int{27, 1000}) || got.Dir != "/home/u" ||
		!reflect.DeepEqual(got.Argv, []string{"curl", "-s"}) || got.NSPath != "/run/netns/vpnway" {
		t.Fatalf("%+v", got)
	}
	if !strings.Contains(strings.Join(got.Env, " "), "HOME=/home/u") {
		t.Fatal(got.Env)
	}
	if !strings.Contains(errb.String(), "no se pudo ejecutar curl") {
		t.Fatal(errb.String())
	}
}

func TestRunWithEnvFile(t *testing.T) {
	d, got, _ := base(t)
	uid := os.Getuid()
	d.Getenv = func(k string) string {
		if k == "PKEXEC_UID" {
			return itoa(uid)
		}
		return ""
	}
	f, _ := launcher.WriteEnvFile(t.TempDir(), []string{"DISPLAY=:0", "WAYLAND_DISPLAY=wayland-1"})
	d.Args = []string{"--env-file", f, "--", "app"}
	run(*d)
	if !reflect.DeepEqual(got.Env, []string{"DISPLAY=:0", "WAYLAND_DISPLAY=wayland-1"}) {
		t.Fatal(got.Env)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}

func TestRunRejects(t *testing.T) {
	cases := map[string]func(d *deps){
		"pkexec":     func(d *deps) { d.Geteuid = func() int { return 1000 } },
		"uso":        func(d *deps) { d.Args = nil },
		"PKEXEC_UID": func(d *deps) { d.Getenv = func(string) string { return "x" } },
		"usuario": func(d *deps) {
			d.UserInfo = func(int) (int, []int, string, error) { return 0, nil, "", errors.New("no") }
		},
		"namespace": func(d *deps) { d.NSExists = func(string) bool { return false } },
		"entorno":   func(d *deps) { d.Args = []string{"--env-file", "/nonexistent", "--", "x"} },
	}
	for want, mut := range cases {
		d, got, errb := base(t)
		mut(d)
		if code := run(*d); code != 1 || got.Argv != nil {
			t.Errorf("%s: code=%d exec=%v", want, code, got.Argv)
		}
		if !strings.Contains(errb.String(), want) {
			t.Errorf("%s: %s", want, errb.String())
		}
	}
}
