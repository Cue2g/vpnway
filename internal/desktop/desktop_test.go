package desktop

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"vpnway/internal/config"
)

func parseFile(t *testing.T, name, locale string) Entry {
	t.Helper()
	f, err := os.Open("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	e, err := Parse(f, locale)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestParseRealBrave(t *testing.T) {
	e := parseFile(t, "brave-browser.desktop", "")
	if e.Name != "Brave Web Browser" || e.Exec != "/usr/bin/brave-browser-stable %U" || e.Icon != "brave-browser" || e.Type != "Application" {
		t.Fatalf("%+v", e)
	}
}

func TestParseRealFirefoxSnap(t *testing.T) {
	e := parseFile(t, "firefox_firefox.desktop", "es_ES.UTF-8")
	if e.Exec != "/snap/bin/firefox %u" || !strings.HasPrefix(e.Icon, "/snap/") {
		t.Fatalf("%+v", e)
	}
}

func TestParseLocaleAndFlags(t *testing.T) {
	src := `# comentario
[Desktop Entry]
Name=Files
Name[es]=Archivos
Name[es_MX]=Archivos MX
Name[fr]=Fichiers
Comment=Browse\sfiles
Exec=nautilus --new-window %U
Terminal=true
Hidden=true
Categories=Utility;
lineasinigual
[Desktop Action new]
Name=Otra
Exec=otra
`
	e, err := Parse(strings.NewReader(src), "es_ES.UTF-8@euro")
	if err != nil {
		t.Fatal(err)
	}
	if e.Name != "Archivos" || e.Comment != "Browse files" || !e.Terminal || !e.NoDisplay || e.Exec != "nautilus --new-window %U" || e.Categories != "Utility;" {
		t.Fatalf("%+v", e)
	}
	e, _ = Parse(strings.NewReader(src), "es_MX")
	if e.Name != "Archivos MX" {
		t.Fatal(e.Name)
	}
	e, _ = Parse(strings.NewReader(src), "C")
	if e.Name != "Files" {
		t.Fatal(e.Name)
	}
	// La traducción aparece antes que la base: no debe sobrescribirse.
	e, _ = Parse(strings.NewReader("[Desktop Entry]\nName[es]=Hola\nName=Hello\n"), "es")
	if e.Name != "Hola" {
		t.Fatal(e.Name)
	}
}

func TestParseErrors(t *testing.T) {
	if _, err := Parse(strings.NewReader("Name=x\n"), ""); err == nil {
		t.Fatal("no group")
	}
	long := "[Desktop Entry]\nName=" + strings.Repeat("x", 2*1024*1024) + "\n"
	if _, err := Parse(strings.NewReader(long), ""); err == nil {
		t.Fatal("line too long")
	}
}

func TestUnescape(t *testing.T) {
	if got := unescape(`a\sb\nc\td\re\\f\q`); got != "a b\nc\td\re\\\\f\\q" {
		t.Fatalf("%q", got)
	}
	if unescape("plain") != "plain" {
		t.Fatal()
	}
}

func TestSplitExec(t *testing.T) {
	cases := map[string][]string{
		"/usr/bin/brave-browser-stable %U":            {"/usr/bin/brave-browser-stable"},
		`env FOO=1 "/opt/My App/app" --x=%f`:          {"env", "FOO=1", "/opt/My App/app", "--x="},
		`app "quoted \"inner\" \\ back" 100%%`:        {"app", `quoted "inner" \ back`, "100%"},
		"flatpak run --branch=stable org.app.App %U ": {"flatpak", "run", "--branch=stable", "org.app.App"},
		`app ""`:     {"app"},
		"app %i %c":  {"app"},
		"\tapp\targ": {"app", "arg"},
	}
	for in, want := range cases {
		got, err := SplitExec(in)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%q -> %q (%v), want %q", in, got, err, want)
		}
	}
	if _, err := SplitExec(`app "abierta`); err == nil {
		t.Fatal("unterminated quote")
	}
}

func TestJoinExecRoundTrip(t *testing.T) {
	argvs := [][]string{
		{"brave-browser"},
		{"/opt/My App/app", `con "comillas"`, `back\slash`, "$HOME", "100%", "`cmd`"},
	}
	for _, argv := range argvs {
		got, err := SplitExec(JoinExec(argv))
		if err != nil || !reflect.DeepEqual(got, argv) {
			t.Errorf("%q -> %q -> %q", argv, JoinExec(argv), got)
		}
	}
	if JoinExec([]string{"a", ""}) != `a ""` {
		t.Fatal(JoinExec([]string{"a", ""}))
	}
}

func TestDataDirs(t *testing.T) {
	env := map[string]string{"HOME": "/home/u", "XDG_DATA_DIRS": "/usr/share/:/usr/local/share::/usr/share"}
	get := func(k string) string { return env[k] }
	if got := DataDirs(get); !reflect.DeepEqual(got, []string{"/home/u/.local/share", "/usr/share", "/usr/local/share"}) {
		t.Fatal(got)
	}
	env = map[string]string{"XDG_DATA_HOME": "/x"}
	if got := DataDirs(get); !reflect.DeepEqual(got, []string{"/x", "/usr/local/share", "/usr/share"}) {
		t.Fatal(got)
	}
	env = map[string]string{}
	if got := DataDirs(get); len(got) != 2 {
		t.Fatal(got)
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte(content), 0o644)
}

func TestScan(t *testing.T) {
	user, sys := t.TempDir(), t.TempDir()
	write(t, filepath.Join(user, "applications/brave-browser.desktop"), "[Desktop Entry]\nType=Application\nName=Brave (mío)\nExec=brave\n")
	brave, _ := os.ReadFile("testdata/brave-browser.desktop")
	write(t, filepath.Join(sys, "applications/brave-browser.desktop"), string(brave))
	write(t, filepath.Join(sys, "applications/kde/dolphin.desktop"), "[Desktop Entry]\nName=Dolphin\nExec=dolphin\n")
	write(t, filepath.Join(sys, "applications/hidden.desktop"), "[Desktop Entry]\nName=H\nExec=h\nNoDisplay=true\n")
	write(t, filepath.Join(sys, "applications/link.desktop"), "[Desktop Entry]\nType=Link\nName=L\nExec=l\n")
	write(t, filepath.Join(sys, "applications/noexec.desktop"), "[Desktop Entry]\nName=N\n")
	write(t, filepath.Join(sys, "applications/broken.desktop"), "garbage")
	write(t, filepath.Join(sys, "applications/vpnway-brave.desktop"), "[Desktop Entry]\nName=Brave (VPN)\nExec=vpnway run\n")
	write(t, filepath.Join(sys, "applications/vpnway.desktop"), "[Desktop Entry]\nName=vpnway\nExec=vpnway gui\n")
	write(t, filepath.Join(sys, "applications/readme.txt"), "x")
	os.MkdirAll(filepath.Join(sys, "applications/unreadable.desktop"), 0o755)

	got := Scan([]string{user, sys, "/nonexistent"}, "")
	var names []string
	for _, e := range got {
		names = append(names, e.ID+"="+e.Name)
	}
	want := []string{"brave-browser=Brave (mío)", "kde-dolphin=Dolphin"}
	if !reflect.DeepEqual(names, want) {
		t.Fatal(names)
	}
}

func TestToApp(t *testing.T) {
	e := parseFile(t, "brave-browser.desktop", "")
	e.ID, e.Path = "brave-browser", "/usr/share/applications/brave-browser.desktop"
	app, err := e.ToApp()
	want := config.App{ID: "brave-browser", Name: "Brave Web Browser", Exec: "/usr/bin/brave-browser-stable", Icon: "brave-browser", Desktop: e.Path, Isolate: true}
	if err != nil || app != want {
		t.Fatalf("%+v %v", app, err)
	}
	if _, err := (Entry{Exec: `"x`}).ToApp(); err == nil {
		t.Fatal("bad exec")
	}
	if _, err := (Entry{Exec: "%U"}).ToApp(); err == nil {
		t.Fatal("empty exec")
	}
}

func TestResolveIcon(t *testing.T) {
	d := t.TempDir()
	write(t, filepath.Join(d, "icons/hicolor/256x256/apps/brave-browser.png"), "png")
	write(t, filepath.Join(d, "icons/hicolor/scalable/apps/vec.svg"), "svg")
	write(t, filepath.Join(d, "pixmaps/old.png"), "png")
	abs := filepath.Join(d, "abs.png")
	write(t, abs, "png")
	cases := map[string]string{
		"brave-browser":    filepath.Join(d, "icons/hicolor/256x256/apps/brave-browser.png"),
		"vec":              filepath.Join(d, "icons/hicolor/scalable/apps/vec.svg"),
		"old":              filepath.Join(d, "pixmaps/old.png"),
		abs:                abs,
		"/nonexistent.png": "",
		"nada":             "",
		"":                 "",
	}
	for in, want := range cases {
		if got := ResolveIcon(in, []string{"/nonexistent", d}); got != want {
			t.Errorf("%q -> %q want %q", in, got, want)
		}
	}
}

func TestLaunchers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "applications")
	app := config.App{ID: "brave-browser", Name: "Brave", Icon: "brave-browser"}
	p, err := WriteLauncher(dir, app, "/usr/bin/vpnway", "VPN")
	if err != nil || p != filepath.Join(dir, "vpnway-brave-browser.desktop") {
		t.Fatal(p, err)
	}
	f, _ := os.Open(p)
	e, err := Parse(f, "")
	f.Close()
	if err != nil || e.Name != "Brave (VPN)" || e.Exec != "/usr/bin/vpnway run --app brave-browser" || e.Icon != "brave-browser" {
		t.Fatalf("%+v %v", e, err)
	}
	if c := LauncherContent(config.App{ID: "x", Name: "X"}, "vpnway", "Directo"); !strings.Contains(c, "Icon=vpnway") || !strings.Contains(c, "abrir x directo") && !strings.Contains(c, "Abrir X directo") {
		t.Fatal(c)
	}
	if err := RemoveLauncher(dir, "brave-browser"); err != nil {
		t.Fatal(err)
	}
	if err := RemoveLauncher(dir, "brave-browser"); err != nil {
		t.Fatal("second remove must be nil")
	}
	f2 := filepath.Join(t.TempDir(), "file")
	os.WriteFile(f2, nil, 0o644)
	if _, err := WriteLauncher(filepath.Join(f2, "x"), app, "v", "VPN"); err == nil {
		t.Fatal("mkdir error")
	}
	// Quitar dentro de un "directorio" que es fichero -> error distinto de NotExist.
	if err := RemoveLauncher(f2, "x"); err == nil {
		t.Fatal("want error")
	}
}
