package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseMode(t *testing.T) {
	for _, s := range []string{"vpn-only", " direct-except "} {
		if _, err := ParseMode(s); err != nil {
			t.Error(s, err)
		}
	}
	if _, err := ParseMode("todo"); err == nil {
		t.Error("want error")
	}
}

func TestDescribe(t *testing.T) {
	if !strings.Contains(ModeVPNOnly.Describe(), "Solo") ||
		!strings.Contains(ModeDirectExcept.Describe(), "menos") ||
		Mode("x").Describe() != "Modo desconocido" {
		t.Fatal("describe")
	}
}

func TestDefaultValid(t *testing.T) {
	c := Default()
	if c.Validate() != nil || c.Mode != ModeVPNOnly || !c.KillSwitch || !c.AllowLAN {
		t.Fatalf("%+v", c)
	}
}

func TestLoadMissingReturnsDefault(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "nope.json"))
	if err != nil || c != Default() {
		t.Fatal(c, err)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "config.json")
	want := Config{Mode: ModeDirectExcept, VPN: "TunnelBear Spain", KillSwitch: false, AllowLAN: true}
	if err := Save(p, want); err != nil {
		t.Fatal(err)
	}
	got, err := Load(p)
	if err != nil || got != want {
		t.Fatal(got, err)
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o644 {
		t.Fatalf("perm %v", st.Mode())
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(p), ".vpnway-*"))
	if len(left) != 0 {
		t.Fatal("temp files left", left)
	}
}

func TestLoadPartialKeepsDefaults(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.json")
	os.WriteFile(p, []byte(`{"mode":"direct-except"}`), 0o644)
	c, err := Load(p)
	if err != nil || c.Mode != ModeDirectExcept || !c.KillSwitch {
		t.Fatal(c, err)
	}
}

func TestLoadErrors(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.json")
	os.WriteFile(bad, []byte("{"), 0o644)
	if _, err := Load(bad); err == nil {
		t.Error("invalid json")
	}
	badMode := filepath.Join(dir, "mode.json")
	os.WriteFile(badMode, []byte(`{"mode":"x"}`), 0o644)
	if _, err := Load(badMode); err == nil {
		t.Error("invalid mode")
	}
	if _, err := Load(dir); err == nil {
		t.Error("directory")
	}
	if err := Save(filepath.Join(dir, "x.json"), Config{Mode: "x"}); err == nil {
		t.Error("save invalid")
	}
}

func TestSaveUnwritable(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "f")
	os.WriteFile(file, nil, 0o644)
	if err := Save(filepath.Join(file, "c.json"), Default()); err == nil {
		t.Error("parent is a file")
	}
	ro := filepath.Join(dir, "ro")
	os.Mkdir(ro, 0o555)
	if os.Geteuid() != 0 {
		if err := Save(filepath.Join(ro, "c.json"), Default()); err == nil {
			t.Error("read-only dir")
		}
	}
}

func TestUserAppsPath(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/tmp/xdgtest")
	p, err := UserAppsPath()
	if err != nil || p != "/tmp/xdgtest/vpnway/apps.json" {
		t.Fatal(p, err)
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	if _, err := UserAppsPath(); err == nil {
		t.Fatal("want error without HOME")
	}
}

func TestSlug(t *testing.T) {
	cases := map[string]string{
		"Brave Browser":      "brave-browser",
		"  Firefox!! ":       "firefox",
		"Señal Ñ 2":          "se-al-2",
		"***":                "app",
		"org.gnome.Nautilus": "org-gnome-nautilus",
	}
	for in, want := range cases {
		if got := Slug(in); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}

func TestAppsAddRemoveFind(t *testing.T) {
	var a Apps
	if _, err := a.Add(App{Name: "x"}); err == nil {
		t.Fatal("exec required")
	}
	app, err := a.Add(App{Exec: "/usr/bin/brave-browser --incognito"})
	if err != nil || app.ID != "brave-browser" || app.Name != "brave-browser" {
		t.Fatal(app, err)
	}
	a.Add(App{Name: "Firefox", Exec: "firefox"})
	a.Add(App{ID: "brave-browser", Name: "Brave", Exec: "brave-browser"})
	if len(a.Apps) != 2 || a.Apps[0].Name != "Brave" {
		t.Fatalf("replace failed %+v", a.Apps)
	}
	if got, ok := a.Find("FIREFOX"); !ok || got.ID != "firefox" {
		t.Fatal("find by name")
	}
	if _, ok := a.Find("brave-browser"); !ok {
		t.Fatal("find by id")
	}
	if _, ok := a.Find("nada"); ok {
		t.Fatal("find missing")
	}
	if !a.Remove("firefox") || a.Remove("firefox") || len(a.Apps) != 1 {
		t.Fatal("remove")
	}
}

func TestAppsSaveLoad(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "apps.json")
	if a, err := LoadApps(p); err != nil || len(a.Apps) != 0 {
		t.Fatal("missing file")
	}
	if err := SaveApps(p, Apps{}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); !strings.Contains(string(b), `"apps": []`) {
		t.Fatalf("empty list should serialize as []: %s", b)
	}
	in := Apps{Apps: []App{{ID: "f", Name: "F", Exec: "firefox", Isolate: true}}}
	SaveApps(p, in)
	out, err := LoadApps(p)
	if err != nil || len(out.Apps) != 1 || out.Apps[0] != in.Apps[0] {
		t.Fatal(out, err)
	}
	os.WriteFile(p, []byte("nope"), 0o644)
	if _, err := LoadApps(p); err == nil {
		t.Fatal("invalid")
	}
	if _, err := LoadApps(dir); err == nil {
		t.Fatal("dir")
	}
}
