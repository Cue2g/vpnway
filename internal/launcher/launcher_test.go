package launcher

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestKind(t *testing.T) {
	cases := map[string]BrowserKind{
		"/usr/bin/brave-browser-stable": Chromium,
		"google-chrome":                 Chromium,
		"firefox":                       Firefox,
		"/usr/bin/librewolf":            Firefox,
		"spotify":                       NotBrowser,
		"":                              NotBrowser,
	}
	for in, want := range cases {
		if Kind(in) != want {
			t.Error(in)
		}
	}
}

func TestProfileDir(t *testing.T) {
	if got := ProfileDir("/usr/bin/firefox", "/home/u", "/home/u/.local/share", true); got != "/home/u/snap/firefox/common/vpnway-profile" {
		t.Fatal(got)
	}
	if got := ProfileDir("firefox", "/home/u", "/d", false); got != "/d/vpnway/profiles/firefox" {
		t.Fatal(got)
	}
	if got := ProfileDir("brave-browser", "/home/u", "/d", true); got != "/d/vpnway/profiles/brave-browser" {
		t.Fatal(got)
	}
}

func TestIsolate(t *testing.T) {
	got, dir := Isolate([]string{"brave-browser", "https://x"}, "/p")
	if !reflect.DeepEqual(got, []string{"brave-browser", "--user-data-dir=/p", "https://x"}) || dir != "/p" {
		t.Fatal(got, dir)
	}
	got, dir = Isolate([]string{"firefox"}, "/p")
	if !reflect.DeepEqual(got, []string{"firefox", "--new-instance", "--profile", "/p"}) || dir != "/p" {
		t.Fatal(got)
	}
	// Ya tienen perfil: no se toca.
	for _, argv := range [][]string{
		{"chromium", "--user-data-dir=/mine"},
		{"chromium", "--user-data-dir", "/mine"},
		{"firefox", "-P", "x"},
		{"firefox", "--new-instance"},
		{"spotify"},
	} {
		got, dir := Isolate(argv, "/p")
		if !reflect.DeepEqual(got, argv) || dir != "" {
			t.Error(argv, got)
		}
	}
	if got, _ := Isolate(nil, "/p"); got != nil {
		t.Fatal("nil")
	}
}

func TestWriteEnvFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "rt")
	p, err := WriteEnvFile(dir, []string{"A=1", "B=dos palabras", "MALO=\x00x"})
	if err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o600 {
		t.Fatal(st.Mode())
	}
	b, _ := os.ReadFile(p)
	if string(b) != "A=1\x00B=dos palabras\x00" {
		t.Fatalf("%q", b)
	}
	if ds, _ := os.Stat(dir); ds.Mode().Perm() != 0o700 {
		t.Fatal(ds.Mode())
	}
}

func TestWriteEnvFileError(t *testing.T) {
	f := filepath.Join(t.TempDir(), "file")
	os.WriteFile(f, nil, 0o644)
	if _, err := WriteEnvFile(filepath.Join(f, "sub"), nil); err == nil {
		t.Fatal("want error")
	}
	if os.Geteuid() != 0 {
		ro := filepath.Join(t.TempDir(), "ro")
		os.Mkdir(ro, 0o500)
		if _, err := WriteEnvFile(ro, nil); err == nil {
			t.Fatal("read-only")
		}
	}
}

func TestRuntimeDir(t *testing.T) {
	env := map[string]string{"XDG_RUNTIME_DIR": "/run/user/1000"}
	if RuntimeDir(func(k string) string { return env[k] }) != "/run/user/1000/vpnway" {
		t.Fatal("xdg")
	}
	env = map[string]string{"USER": "ana"}
	if !strings.HasSuffix(RuntimeDir(func(k string) string { return env[k] }), "vpnway-ana") {
		t.Fatal("fallback")
	}
}

func TestHelperArgv(t *testing.T) {
	got := HelperArgv(Options{}, "/e", "/c", []string{"curl", "x"})
	want := []string{"pkexec", HelperPath, "--env-file", "/e", "--cwd", "/c", "--", "curl", "x"}
	if !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
	got = HelperArgv(Options{Direct: true, Helper: "/h"}, "/e", "/c", []string{"a"})
	if got[0] != "/h" {
		t.Fatal(got)
	}
	got = HelperArgv(Options{Pkexec: "/bin/pk"}, "/e", "/c", []string{"a"})
	if got[0] != "/bin/pk" {
		t.Fatal(got)
	}
}

func TestPrepare(t *testing.T) {
	tmp := t.TempDir()
	env := []string{"XDG_RUNTIME_DIR=" + tmp, "HOME=/h"}
	p, err := Prepare(Options{}, []string{"brave-browser"}, true, env, "/cwd", "/h", filepath.Join(tmp, "data"), false)
	if err != nil {
		t.Fatal(err)
	}
	if p.ProfileDir == "" || p.AppArgv[1] != "--user-data-dir="+p.ProfileDir {
		t.Fatal(p)
	}
	if _, err := os.Stat(p.ProfileDir); err != nil {
		t.Fatal("profile not created")
	}
	b, _ := os.ReadFile(p.EnvFile)
	if !strings.Contains(string(b), EnvMarker) || !strings.Contains(string(b), "HOME=/h") {
		t.Fatalf("%q", b)
	}
	if p.Argv[0] != "pkexec" || p.Argv[len(p.Argv)-2] != "brave-browser" {
		t.Fatal(p.Argv)
	}
	// Sin aislar.
	p2, _ := Prepare(Options{}, []string{"brave-browser"}, false, env, "/", "/h", tmp, false)
	if p2.ProfileDir != "" || len(p2.AppArgv) != 1 {
		t.Fatal(p2)
	}
	if _, err := Prepare(Options{}, nil, false, env, "/", "/h", tmp, false); err == nil {
		t.Fatal("empty argv")
	}
	// Directorio de perfil imposible.
	f := filepath.Join(tmp, "f")
	os.WriteFile(f, nil, 0o644)
	if _, err := Prepare(Options{}, []string{"chromium"}, true, env, "/", "/h", f, false); err == nil {
		t.Fatal("profile mkdir error")
	}
	// Directorio de runtime imposible.
	if _, err := Prepare(Options{}, []string{"true"}, false, []string{"XDG_RUNTIME_DIR=" + f}, "/", "/h", tmp, false); err == nil {
		t.Fatal("runtime error")
	}
}

func TestCommandDetachAndAttached(t *testing.T) {
	p := Prepared{Argv: []string{"sh", "-c", "exit 0"}}
	c := p.Command(true)
	if c.SysProcAttr == nil || !c.SysProcAttr.Setsid || c.Stdin != nil {
		t.Fatal("detach")
	}
	if err := c.Run(); err != nil {
		t.Fatal(err)
	}
	c = p.Command(false)
	if c.Stdout != os.Stdout {
		t.Fatal("attached")
	}
}

func TestSnapFirefox(t *testing.T) {
	root := t.TempDir()
	if SnapFirefox(root) {
		t.Fatal("none")
	}
	os.MkdirAll(filepath.Join(root, "snap/bin"), 0o755)
	os.WriteFile(filepath.Join(root, "snap/bin/firefox"), nil, 0o755)
	if !SnapFirefox(root) {
		t.Fatal("snap")
	}
}

// ---- helper ----

func TestParseHelperArgs(t *testing.T) {
	h, err := ParseHelperArgs([]string{"--env-file", "/e", "--cwd", "/c", "--", "curl", "-s"})
	if err != nil || h.EnvFile != "/e" || h.Cwd != "/c" || !reflect.DeepEqual(h.Argv, []string{"curl", "-s"}) {
		t.Fatal(h, err)
	}
	if h, err := ParseHelperArgs([]string{"--", "x"}); err != nil || h.Argv[0] != "x" {
		t.Fatal(err)
	}
	for _, bad := range [][]string{{}, {"--"}, {"--env-file"}, {"--cwd"}, {"--uid", "0", "--", "x"}, {"x"}} {
		if _, err := ParseHelperArgs(bad); err == nil {
			t.Error(bad)
		}
	}
}

func TestTargetUID(t *testing.T) {
	env := map[string]string{}
	get := func(k string) string { return env[k] }
	if u, _ := TargetUID(get, 1000); u != 1000 {
		t.Fatal("real")
	}
	env["SUDO_UID"] = "1001"
	if u, _ := TargetUID(get, 0); u != 1001 {
		t.Fatal("sudo")
	}
	env["PKEXEC_UID"] = "1002"
	if u, _ := TargetUID(get, 0); u != 1002 {
		t.Fatal("pkexec has priority")
	}
	env["PKEXEC_UID"] = "-5"
	if _, err := TargetUID(get, 0); err == nil {
		t.Fatal("negative")
	}
	env["PKEXEC_UID"] = "abc"
	if _, err := TargetUID(get, 0); err == nil {
		t.Fatal("nan")
	}
}

func TestReadEnvFile(t *testing.T) {
	dir := t.TempDir()
	uid := os.Getuid()
	p, _ := WriteEnvFile(dir, []string{"A=1", "B=2"})
	env, err := ReadEnvFile(p, uid)
	if err != nil || !reflect.DeepEqual(env, []string{"A=1", "B=2"}) {
		t.Fatal(env, err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("must be removed after reading")
	}

	// Enlace simbólico: rechazado (evita leer ficheros ajenos como /etc/shadow).
	target, _ := WriteEnvFile(dir, []string{"X=1"})
	link := filepath.Join(dir, "link")
	os.Symlink(target, link)
	if _, err := ReadEnvFile(link, uid); err == nil {
		t.Fatal("symlink accepted")
	}
	// Otro dueño.
	if _, err := ReadEnvFile(target, uid+1); err == nil || !strings.Contains(err.Error(), "pertenece") {
		t.Fatal(err)
	}
	// Permisos abiertos.
	os.Chmod(target, 0o644)
	if _, err := ReadEnvFile(target, uid); err == nil || !strings.Contains(err.Error(), "permisos") {
		t.Fatal(err)
	}
	// Directorio.
	if _, err := ReadEnvFile(dir, uid); err == nil {
		t.Fatal("dir")
	}
	// Inexistente.
	if _, err := ReadEnvFile(filepath.Join(dir, "no"), uid); err == nil {
		t.Fatal("missing")
	}
	// Vacío.
	empty, _ := WriteEnvFile(dir, nil)
	if env, err := ReadEnvFile(empty, uid); err != nil || env != nil {
		t.Fatal(env, err)
	}
	// Demasiado grande.
	big, _ := WriteEnvFile(dir, []string{"A=" + strings.Repeat("x", 1<<20+10)})
	if _, err := ReadEnvFile(big, uid); err == nil {
		t.Fatal("big")
	}
}

func TestUserInfo(t *testing.T) {
	gid, groups, home, err := UserInfo(os.Getuid())
	if err != nil || gid != os.Getgid() || home == "" || len(groups) == 0 {
		t.Fatal(gid, groups, home, err)
	}
	if _, _, _, err := UserInfo(987654); err == nil {
		t.Fatal("missing user")
	}
}

func TestDefaultEnv(t *testing.T) {
	env := DefaultEnv(os.Getuid(), "/h")
	j := strings.Join(env, "\n")
	if !strings.Contains(j, "HOME=/h") || !strings.Contains(j, "XDG_RUNTIME_DIR=/run/user/"+strconv.Itoa(os.Getuid())) || !strings.Contains(j, EnvMarker) {
		t.Fatal(env)
	}
	if env := DefaultEnv(987654, "/h"); !strings.Contains(strings.Join(env, " "), "USER= ") {
		t.Fatal(env)
	}
}
