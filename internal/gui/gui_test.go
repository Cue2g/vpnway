package gui

import (
	"bytes"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"vpnway/internal/cli"
	"vpnway/internal/config"
	"vpnway/internal/gui/vm"
	"vpnway/internal/launcher"
	"vpnway/internal/netinfo"
	"vpnway/internal/nsproc"
	"vpnway/internal/status"
)

func runNow(fn func()) { fn() }

// newUI crea una UI con ejecución síncrona (determinista en tests).
func newUI(v *vm.VM, w fyne.Window) *UI {
	u := New(v, w)
	u.Go = runNow
	return u
}

func newVM(t *testing.T) *vm.VM {
	t.Helper()
	dir := t.TempDir()
	share := filepath.Join(dir, "share")
	os.MkdirAll(filepath.Join(share, "applications"), 0o755)
	os.WriteFile(filepath.Join(share, "applications/brave-browser.desktop"),
		[]byte("[Desktop Entry]\nType=Application\nName=Brave\nExec=brave-browser %U\n"), 0o644)
	os.WriteFile(filepath.Join(share, "applications/spotify.desktop"),
		[]byte("[Desktop Entry]\nType=Application\nName=Spotify\nComment=Música\nExec=spotify\n"), 0o644)
	e := &cli.Env{
		Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{}, Version: "t",
		Getenv:     func(string) string { return "" },
		Environ:    func() []string { return []string{"XDG_RUNTIME_DIR=" + filepath.Join(dir, "rt")} },
		Getuid:     func() int { return 1000 },
		Getwd:      func() (string, error) { return "/", nil },
		Now:        time.Now,
		ConfigPath: filepath.Join(dir, "config.json"), StatusPath: filepath.Join(dir, "status.json"),
		AppsPath: filepath.Join(dir, "apps.json"), AppsDir: filepath.Join(dir, "applications"),
		DataDirs: []string{share}, Home: "/home/u", DataHome: dir, Self: "/usr/bin/vpnway",
		Launch:    func(launcher.Prepared, bool) (int, error) { return 0, nil },
		Capture:   func(launcher.Prepared) (string, error) { return "2.2.2.2", nil },
		Elevate:   func([]string) (int, error) { return 0, nil },
		Systemctl: func(...string) error { return nil },
		PublicIP:  func() (string, error) { return "1.1.1.1", nil },
		NSInode:   func() (uint64, error) { return 1, nil },
		Procs: func() ([]nsproc.Proc, error) {
			return []nsproc.Proc{{PID: 9, Exe: "/usr/bin/brave-browser", NetNS: 1}}, nil
		},
		Kill: func(int) error { return nil },
	}
	return &vm.VM{E: e}
}

func TestToneColorsAndTint(t *testing.T) {
	seen := map[color.NRGBA]bool{}
	for _, tone := range []vm.Tone{vm.ToneGood, vm.ToneDirect, vm.ToneDanger, vm.ToneWarning, vm.ToneOff} {
		c := ToneColor(tone)
		if seen[c] {
			t.Fatal("duplicate color", tone)
		}
		seen[c] = true
		tint := ToneTint(tone)
		if tint.A != 0xff || tint == c {
			t.Fatal("tint")
		}
	}
	if ToneColor("raro") != colOff {
		t.Fatal("default")
	}
	if hex("#ff8000") != (color.NRGBA{255, 128, 0, 255}) {
		t.Fatal("hex")
	}
}

func TestTheme(t *testing.T) {
	th := Theme{}
	if th.Color(theme.ColorNameBackground, theme.VariantLight) != colBg || th.Color(theme.ColorNamePrimary, 0) != colGood {
		t.Fatal("colors")
	}
	names := []fyne.ThemeColorName{theme.ColorNameForeground, theme.ColorNameForegroundOnPrimary, theme.ColorNameButton,
		theme.ColorNameDisabledButton, theme.ColorNameDisabled, theme.ColorNameInputBackground, theme.ColorNameInputBorder,
		theme.ColorNameHover, theme.ColorNamePressed, theme.ColorNameSelection, theme.ColorNameScrollBar, theme.ColorNameShadow,
		theme.ColorNameSuccess, theme.ColorNameWarning, theme.ColorNameError, theme.ColorNameHyperlink, theme.ColorNameHeaderBackground}
	for _, n := range names {
		if th.Color(n, theme.VariantDark) == nil {
			t.Error(n)
		}
	}
	if th.Size(theme.SizeNameText) != 13 || th.Size(theme.SizeNameHeadingText) != 20 || th.Size(theme.SizeNameScrollBar) <= 0 {
		t.Fatal("sizes")
	}
	for _, n := range []fyne.ThemeSizeName{theme.SizeNameSubHeadingText, theme.SizeNamePadding, theme.SizeNameInnerPadding, theme.SizeNameInputRadius} {
		if th.Size(n) <= 0 {
			t.Error(n)
		}
	}
	if th.Font(fyne.TextStyle{}) == nil || th.Icon(theme.IconNameHome) == nil {
		t.Fatal("font/icon")
	}
}

func TestColumnLayoutGaps(t *testing.T) {
	mk := func(h float32) *canvas.Rectangle {
		r := canvas.NewRectangle(color.Transparent)
		r.SetMinSize(fyne.NewSize(10, h))
		return r
	}
	a, b, c := mk(10), mk(20), mk(30)
	box := container.New(columnLayout{gap: 8}, a, b, c)
	box.Resize(fyne.NewSize(100, 100))
	for i, want := range []float32{0, 18, 46} {
		if got := []*canvas.Rectangle{a, b, c}[i].Position().Y; got != want {
			t.Fatalf("objeto %d en y=%v, quiero %v", i, got, want)
		}
	}
	if a.Size().Width != 100 || b.Size().Width != 100 || c.Size().Width != 100 {
		t.Fatal("el layout debe estirar al ancho disponible")
	}

	d, e := mk(10), mk(20)
	centered := container.New(columnLayout{gap: 8, center: true}, d, e)
	centered.Resize(fyne.NewSize(100, 100))
	if d.Position().Y != 31 || e.Position().Y != 49 {
		t.Fatalf("centrado vertical: d=%v e=%v", d.Position().Y, e.Position().Y)
	}
}

func TestShieldSVGValid(t *testing.T) {
	for _, tone := range []vm.Tone{vm.ToneGood, vm.ToneDirect, vm.ToneDanger, vm.ToneWarning, vm.ToneOff, "desconocido"} {
		svg := string(ShieldSVG(tone))
		if !strings.HasPrefix(svg, "<svg") || !strings.HasSuffix(svg, "</svg>") || !strings.Contains(svg, cssColor(ToneColor(tone))) {
			t.Fatal(tone)
		}
		if r := ShieldResource(tone); r.Name() != "shield-"+string(tone)+".svg" {
			t.Fatal(r.Name())
		}
	}
	if !strings.Contains(AppIconSVG, "<svg") || AppIcon.Name() != "vpnway.svg" {
		t.Fatal("app icon")
	}
}

func findTexts(o fyne.CanvasObject, out *[]string) {
	switch x := o.(type) {
	case *canvas.Text:
		*out = append(*out, x.Text)
	case *widget.Label:
		*out = append(*out, x.Text)
	case *widget.Button:
		*out = append(*out, x.Text)
	case *widget.Check:
		*out = append(*out, x.Text)
	case *fyne.Container:
		for _, c := range x.Objects {
			findTexts(c, out)
		}
	case *container.Scroll:
		findTexts(x.Content, out)
	case *tapCard:
		findTexts(x.content, out)
	case *appRow:
		findTexts(x.content, out)
	case *topoWidget:
		if x.renderer != nil {
			for _, obj := range x.renderer.objs {
				findTexts(obj, out)
			}
		}
	}
}

func allText(o fyne.CanvasObject) string {
	var ts []string
	findTexts(o, &ts)
	return strings.Join(ts, "\n")
}

func TestBuildAndApplyStates(t *testing.T) {
	a := test.NewTempApp(t)
	v := newVM(t)
	u, w := Setup(a, v)
	u.Go = runNow
	defer w.Close()
	root := w.Content()

	// Apagado.
	u.Apply(v.State())
	if !strings.Contains(allText(root), "SERVICIO APAGADO") || u.startBtn.Hidden || !u.ipBtn.Hidden {
		t.Fatal("off state")
	}
	if !strings.Contains(allText(root), "Añade tu primera app") {
		t.Fatal("empty state")
	}

	// Encendido y protegido, con una app activa.
	status.Write(v.E.StatusPath, status.Status{Running: true, Applied: true, Version: "0.1", Mode: config.ModeVPNOnly, KillSwitch: true, AllowLAN: true,
		Info: netinfo.Info{VPNUp: true, VPNName: "TunnelBear Spain", VPNDev: "tun0", LANDev: "enp5s0", LANGateway: "192.168.0.1"}, UpdatedAt: time.Now()})
	for _, e := range v.Installed("brave") {
		v.Add(e)
	}
	s := v.State()
	u.Apply(s)
	txt := allText(root)
	for _, want := range []string{"APPS PROTEGIDAS", "TunnelBear Spain", "LAN · enp5s0", "Kill switch", "Apps por VPN", "Brave", "● Activa · 1 proceso", "VÍA VPN", "VÍA DIRECTA", "Resto del equipo"} {
		if !strings.Contains(txt, want) {
			t.Errorf("falta %q", want)
		}
	}
	if !u.startBtn.Hidden || !u.kill.Checked || !u.lan.Checked {
		t.Fatal("widgets")
	}
	if u.ipBtn.Hidden {
		t.Fatal("ip button should be visible when service is running")
	}
	if u.modeChecks[config.ModeVPNOnly].Text != "●" || u.modeChecks[config.ModeDirectExcept].Text != "○" {
		t.Fatal("mode highlight")
	}
	// Repintar con el mismo estado no reconstruye el mapa.
	gen := u.topo.gen
	u.Apply(s)
	if u.topo.gen != gen {
		t.Fatal("topology rebuilt unnecessarily")
	}

	// Modo directo + otro proceso + error.
	s.Mode = config.ModeDirectExcept
	s.Tone = vm.ToneDirect
	s.Badge = vm.BadgeFor(config.ModeDirectExcept)
	s.Others = []string{"htop"}
	s.Err = "algo raro"
	u.Apply(s)
	txt = allText(root)
	if !strings.Contains(txt, "VÍA DIRECTA") || !strings.Contains(txt, "htop") || !strings.Contains(txt, "algo raro") {
		t.Fatal(txt)
	}
	// VPN caída y sin apps.
	s.Status.Info.VPNUp = false
	s.Apps = nil
	s.Others = nil
	u.Apply(s)
	if !strings.Contains(allText(root), "VPN desconectada") || !strings.Contains(allText(root), "Añade tu primera app") {
		t.Fatal("vpn down")
	}
}

func TestTopologyMetricsAndBezier(t *testing.T) {
	topo := newTopology(topoCallbacks{})
	topo.s = vm.State{Mode: config.ModeVPNOnly}
	h0 := topo.measure(topoMinWidth).height
	topo.s.Apps = []vm.AppView{
		{App: config.App{ID: "a"}},
		{App: config.App{ID: "b"}},
	}
	h2 := topo.measure(topoMinWidth).height
	if h2 <= h0 {
		t.Fatalf("height should grow with apps: %v -> %v", h0, h2)
	}
	if m := topo.measure(100); m.width != topoMinWidth {
		t.Fatalf("width should clamp to minimum: %v", m.width)
	}
	p0, p1 := fyne.NewPos(0, 0), fyne.NewPos(10, 10)
	p2, p3 := fyne.NewPos(20, 10), fyne.NewPos(30, 0)
	if got := bezierAt(p0, p1, p2, p3, 0); got != p0 {
		t.Fatalf("bezier start: %v", got)
	}
	if got := bezierAt(p0, p1, p2, p3, 1); got != p3 {
		t.Fatalf("bezier end: %v", got)
	}
}

func TestTopologyHoverAndFlows(t *testing.T) {
	a := test.NewTempApp(t)
	v := newVM(t)
	u, w := Setup(a, v)
	defer w.Close()
	w.SetContent(u.Build())

	status.Write(v.E.StatusPath, status.Status{Running: true, Applied: true, Version: "0.1", Mode: config.ModeVPNOnly, KillSwitch: true, AllowLAN: true,
		Info: netinfo.Info{VPNUp: true, VPNName: "TunnelBear Spain", VPNDev: "tun0", LANDev: "enp5s0", LANGateway: "192.168.0.1"}, UpdatedAt: time.Now()})
	for _, e := range v.Installed("brave") {
		v.Add(e)
	}
	s := v.State()
	if len(s.Apps) == 0 {
		t.Fatal("expected an app")
	}
	s.Apps[0].Running = 3
	u.Apply(s)

	r := u.topo.renderer
	if r == nil || len(r.rows) == 0 || len(r.rowLinks) == 0 {
		t.Fatal("rows")
	}
	base := r.rowLinks[0].StrokeWidth
	r.rows[0].MouseIn(nil)
	if r.rowLinks[0].StrokeWidth <= base {
		t.Fatal("hover should highlight the link")
	}
	r.rows[0].MouseOut()
	if r.rowLinks[0].StrokeWidth != base {
		t.Fatal("unhover should restore the link")
	}
	if len(r.flows) == 0 {
		t.Fatal("active app should have a flow dot")
	}
}

func TestAppRowVariants(t *testing.T) {
	test.NewTempApp(t)
	topo := newTopology(topoCallbacks{})
	s := vm.State{Mode: config.ModeVPNOnly, Badge: "VPN"}
	warn := topo.buildRow(vm.AppView{App: config.App{ID: "s", Name: "Spotify", Exec: "spotify"}, Outside: 2}, s, colGood)
	if !strings.Contains(allText(warn), "Abierta fuera") || !strings.Contains(allText(warn), "Cerrar") {
		t.Fatal("warning row")
	}
	closed := topo.buildRow(vm.AppView{App: config.App{ID: "x", Name: "X", Exec: "x"}}, s, colGood)
	if !strings.Contains(allText(closed), "Cerrada") || strings.Contains(allText(closed), "Cerrar") {
		t.Fatal("closed row")
	}
	active := topo.buildRow(vm.AppView{App: config.App{ID: "b", Name: "Brave", Exec: "brave"}, Running: 2}, s, colGood)
	if !strings.Contains(allText(active), "Activa · 2 procesos") {
		t.Fatal("active row")
	}
	vpnEmpty := topo.buildEmptyRow(colGood)
	if !strings.Contains(allText(vpnEmpty), "Pulsa para elegirla") {
		t.Fatal("empty row")
	}
}

func TestTopologyBands(t *testing.T) {
	a := test.NewTempApp(t)
	v := newVM(t)
	u, w := Setup(a, v)
	defer w.Close()
	w.SetContent(u.Build())

	status.Write(v.E.StatusPath, status.Status{Running: true, Applied: true, Version: "0.1", Mode: config.ModeVPNOnly, KillSwitch: true, AllowLAN: true,
		Info: netinfo.Info{VPNUp: true, VPNName: "TunnelBear Spain", VPNDev: "tun0", LANDev: "enp5s0", LANGateway: "192.168.0.1"}, UpdatedAt: time.Now()})
	for _, e := range v.Installed("brave") {
		v.Add(e)
	}
	u.Apply(v.State())
	if u.topo.renderer.appsBand != 0 {
		t.Fatal("apps should start in VPN band")
	}
	if u.topo.renderer.restBand != 1 {
		t.Fatal("rest should be in direct band")
	}

	s := v.State()
	s.Mode = config.ModeDirectExcept
	s.Tone = vm.ToneDirect
	s.Badge = vm.BadgeFor(config.ModeDirectExcept)
	u.Apply(s)
	if u.topo.renderer.appsBand != 1 {
		t.Fatal("apps should move to direct band")
	}
	if u.topo.renderer.restBand != 0 {
		t.Fatal("rest should move to VPN band")
	}
}

func TestTopologyReusesRenderer(t *testing.T) {
	a := test.NewTempApp(t)
	v := newVM(t)
	u, w := Setup(a, v)
	defer w.Close()
	w.SetContent(u.Build())

	u.Apply(v.State())
	gen := u.topo.gen
	u.Apply(v.State())
	if u.topo.gen != gen {
		t.Fatal("same state should not rebuild topology")
	}
}

func TestTopologyShadows(t *testing.T) {
	r := cardRect(colSurface, colBorder, 14)
	if r.Shadow.BlurRadius == 0 {
		t.Fatal("card shadow expected")
	}
}

func TestShowIPs(t *testing.T) {
	test.NewTempApp(t)
	v := newVM(t)
	w := test.NewWindow(nil)
	u := newUI(v, w)
	w.SetContent(u.Build())
	u.ShowIPs("1.1.1.1", "2.2.2.2")
	if u.ipIn.Color != colGood || u.ipOut.Text != "1.1.1.1" || u.ipBtn.Disabled() {
		t.Fatal("good")
	}
	u.ShowIPs("1.1.1.1", "1.1.1.1")
	if u.ipIn.Color != colDanger {
		t.Fatal("same ip must be red")
	}
	u.ShowIPs("1.1.1.1", "bloqueada")
	if u.ipIn.Color != colDanger {
		t.Fatal("blocked")
	}
}

func TestAddDialogContent(t *testing.T) {
	test.NewTempApp(t)
	v := newVM(t)
	w := test.NewWindow(nil)
	u := newUI(v, w)
	w.SetContent(u.Build())
	done := 0
	content := u.AddDialogContent(func() { done++ })
	tabs := content.(*container.AppTabs)
	if len(tabs.Items) != 2 {
		t.Fatal("tabs")
	}
	border := tabs.Items[0].Content.(*fyne.Container)
	var search *widget.Entry
	var list *widget.List
	for _, o := range border.Objects {
		switch x := o.(type) {
		case *widget.Entry:
			search = x
		case *widget.List:
			list = x
		}
	}
	if search == nil || list == nil || list.Length() != 2 {
		t.Fatal("list", list.Length())
	}
	test.Type(search, "músic")
	if list.Length() != 1 {
		t.Fatal("filter", list.Length())
	}
	// Renderiza una fila (cubre la función de actualización).
	w.SetContent(content)
	w.Resize(fyne.NewSize(500, 500))
	list.Select(0)
	if done != 1 {
		t.Fatal("selected app should be added")
	}
	apps, _ := config.LoadApps(v.E.AppsPath)
	if len(apps.Apps) != 1 || apps.Apps[0].Name != "Spotify" {
		t.Fatal(apps)
	}
	list.OnSelected(99) // fuera de rango: no hace nada

	// Pestaña de comando.
	custom := tabs.Items[1].Content.(*fyne.Container)
	entries := []*widget.Entry{}
	var btn *widget.Button
	for _, o := range custom.Objects {
		switch x := o.(type) {
		case *widget.Entry:
			entries = append(entries, x)
		case *widget.Button:
			btn = x
		}
	}
	test.Type(entries[0], "Curl")
	test.Type(entries[1], "curl ifconfig.me")
	test.Tap(btn)
	if done != 2 {
		t.Fatal("command add")
	}
	if apps, _ := config.LoadApps(v.E.AppsPath); len(apps.Apps) != 2 {
		t.Fatal(apps)
	}
}

func TestTapCardAndHelpers(t *testing.T) {
	test.NewTempApp(t)
	n := 0
	c := newTapCard(widget.NewLabel("x"), func() { n++ })
	test.Tap(c)
	if n != 1 || c.Cursor() == nil {
		t.Fatal("tap")
	}
	newTapCard(widget.NewLabel("y"), nil).Tapped(nil)
	if r := roundRect(colBg, nil, 4); r.StrokeWidth != 0 || r.CornerRadius != 4 {
		t.Fatal("rect")
	}
	if p := pill("VPN", colGood); !strings.Contains(allText(p), "VPN") {
		t.Fatal("pill")
	}
	if plural(1, "a", "as") != "1 a" || plural(3, "a", "as") != "3 as" {
		t.Fatal("plural")
	}
	if topoSignature(vm.State{Mode: "m"}) == "" {
		t.Fatal("sig")
	}
	a := vm.State{Mode: "m"}
	b := a
	b.Status.Info.LANGateway = "192.168.0.1"
	if topoSignature(a) == topoSignature(b) {
		t.Fatal("sig should change with LAN gateway")
	}
	appState := a
	appState.Apps = []vm.AppView{{App: config.App{ID: "x", Name: "X"}, IconPath: "/tmp/x.png"}}
	if topoSignature(a) == topoSignature(appState) {
		t.Fatal("sig should change with app icon")
	}
}

func TestChooseSameModeDoesNothing(t *testing.T) {
	test.NewTempApp(t)
	v := newVM(t)
	called := 0
	v.E.Elevate = func([]string) (int, error) { called++; return 0, nil }
	w := test.NewWindow(nil)
	u := newUI(v, w)
	w.SetContent(u.Build())
	u.Apply(v.State())
	u.chooseMode(config.ModeVPNOnly)
	if called != 0 {
		t.Fatal("same mode")
	}
}

func TestInteractiveFlows(t *testing.T) {
	test.NewTempApp(t)
	v := newVM(t)
	var elevated [][]string
	v.E.Elevate = func(a []string) (int, error) { elevated = append(elevated, a); return 0, nil }
	launched := 0
	v.E.Launch = func(launcher.Prepared, bool) (int, error) { launched++; return 0, nil }
	w := test.NewWindow(nil)
	u := newUI(v, w)
	answer := true
	var confirms []string
	u.Confirm = func(title, _ string, cb func(bool)) { confirms = append(confirms, title); cb(answer) }
	var errs []error
	u.OnError = func(err error) { errs = append(errs, err) }
	w.SetContent(u.Build())
	u.Apply(v.State())

	// Cambiar de modo: pide confirmación y eleva.
	u.chooseMode(config.ModeDirectExcept)
	if len(confirms) != 1 || strings.Join(elevated[0], " ") != "mode direct-except" {
		t.Fatal(confirms, elevated)
	}
	answer = false
	u.chooseMode(config.ModeDirectExcept)
	if len(elevated) != 1 {
		t.Fatal("cancelled must not elevate")
	}
	answer = true

	// Checkboxes del usuario elevan; los cambios programáticos no.
	u.kill.SetChecked(false)
	u.lan.SetChecked(false)
	if len(elevated) != 3 || elevated[1][1] != "kill-switch" || elevated[2][1] != "lan" {
		t.Fatal(elevated)
	}
	u.Apply(v.State())
	if len(elevated) != 3 {
		t.Fatal("Apply must not trigger elevation")
	}

	// Encender servicio.
	u.startService()
	if strings.Join(elevated[3], " ") != "apply" {
		t.Fatal(elevated)
	}

	// Mientras hay una operación en curso no se lanza otra.
	u.busy = true
	u.elevated(func() error { t.Fatal("must not run"); return nil })
	u.busy = false

	// Error de elevación se muestra.
	v.E.Elevate = func([]string) (int, error) { return 126, nil }
	u.startService()
	if len(errs) != 1 {
		t.Fatal(errs)
	}

	// Lanzar sin servicio -> error; con servicio -> lanza.
	for _, e := range v.Installed("brave") {
		v.Add(e)
	}
	u.launch("brave")
	if len(errs) != 2 || launched != 0 {
		t.Fatal(errs, launched)
	}
	status.Write(v.E.StatusPath, status.Status{Running: true, Applied: true, Mode: config.ModeVPNOnly, UpdatedAt: time.Now()})
	u.launch("brave")
	if launched != 1 {
		t.Fatal("launch")
	}

	// Comprobar IP.
	u.checkIPs()
	if u.ipOut.Text != "1.1.1.1" || u.ipIn.Text != "2.2.2.2" {
		t.Fatal(u.ipOut.Text, u.ipIn.Text)
	}

	// Quitar app con confirmación.
	u.confirmRemove(config.App{ID: "brave", Name: "Brave"})
	if apps, _ := config.LoadApps(v.E.AppsPath); len(apps.Apps) != 0 {
		t.Fatal("remove")
	}
	u.confirmRemove(config.App{ID: "brave", Name: "Brave"})
	if len(errs) != 3 {
		t.Fatal("remove missing must error", errs)
	}

	// Diálogo de añadir se abre sin pánico.
	u.showAddDialog()

	// Ticker: se detiene limpio.
	stop := make(chan struct{})
	u.StartTicker(stop)
	close(stop)
	u.Refresh()
}

func TestConfirmCloseOutsideApp(t *testing.T) {
	test.NewTempApp(t)
	v := newVM(t)
	for _, e := range v.Installed("brave") {
		if _, err := v.Add(e); err != nil {
			t.Fatal(err)
		}
	}
	apps, _ := config.LoadApps(v.E.AppsPath)
	if len(apps.Apps) != 1 {
		t.Fatal(apps)
	}
	app := apps.Apps[0]
	v.E.Procs = func() ([]nsproc.Proc, error) {
		return []nsproc.Proc{
			{PID: 9, Exe: "/usr/bin/brave-browser", NetNS: 1},
			{PID: 21, Exe: "/usr/bin/brave-browser", NetNS: 2},
			{PID: 22, Exe: "/usr/bin/brave-browser", NetNS: 2},
		}, nil
	}
	var killed []int
	v.E.Kill = func(pid int) error { killed = append(killed, pid); return nil }
	w := test.NewWindow(nil)
	u := newUI(v, w)
	w.SetContent(u.Build())
	u.Apply(v.State())

	answer := false
	u.Confirm = func(_, _ string, cb func(bool)) { cb(answer) }
	u.confirmClose(vm.AppView{App: app, Outside: 2})
	if len(killed) != 0 {
		t.Fatal("cancelled close must not kill")
	}
	answer = true
	u.confirmClose(vm.AppView{App: app, Outside: 2})
	if len(killed) != 2 || killed[0] != 21 || killed[1] != 22 {
		t.Fatal(killed)
	}
}

func TestDefaultDialogsDoNotPanic(t *testing.T) {
	test.NewTempApp(t)
	w := test.NewWindow(nil)
	u := New(newVM(t), w)
	w.SetContent(u.Build())
	u.showErr(nil)
	u.showErr(os.ErrNotExist)
	u.confirm("t", "m", func(bool) {})
	u.async(func() {})
}

func TestRequestClose(t *testing.T) {
	setup := func(t *testing.T) (*UI, *map[int]bool, *int, *[]string) {
		v := newVM(t)
		alive := map[int]bool{9: true}
		v.E.Procs = func() ([]nsproc.Proc, error) {
			var ps []nsproc.Proc
			for pid := range alive {
				ps = append(ps, nsproc.Proc{PID: pid, Exe: "/usr/bin/brave", NetNS: 1})
			}
			return ps, nil
		}
		v.E.Kill = func(pid int) error { delete(alive, pid); return nil }
		u, w := Setup(test.NewTempApp(t), v)
		u.Go = runNow
		closed := 0
		w.SetOnClosed(func() { closed++ })
		return u, &alive, &closed, &[]string{}
	}

	t.Run("sin procesos sale sin preguntar", func(t *testing.T) {
		u, alive, closed, _ := setup(t)
		delete(*alive, 9)
		u.Confirm = func(string, string, func(bool)) { t.Fatal("no debe preguntar") }
		u.RequestClose()
		if *closed != 1 {
			t.Fatal("no se cerró")
		}
	})
	t.Run("cancelar no toca nada y permite reintentar", func(t *testing.T) {
		u, alive, closed, msgs := setup(t)
		u.Confirm = func(_, msg string, cb func(bool)) {
			*msgs = append(*msgs, msg)
			u.RequestClose() // segundo clic con el aviso abierto: se ignora
			cb(false)
		}
		u.RequestClose()
		if *closed != 0 || !(*alive)[9] || len(*msgs) != 1 || !strings.Contains((*msgs)[0], "brave (1)") {
			t.Fatal(*closed, *alive, *msgs)
		}
		u.RequestClose()
		if len(*msgs) != 2 {
			t.Fatal("debe volver a avisar")
		}
	})
	t.Run("aceptar cierra los procesos y luego sale", func(t *testing.T) {
		u, alive, closed, _ := setup(t)
		u.Confirm = func(_, _ string, cb func(bool)) { cb(true) }
		u.RequestClose()
		if len(*alive) != 0 || *closed != 1 {
			t.Fatal(*alive, *closed)
		}
	})
	t.Run("si falla pregunta si salir igualmente", func(t *testing.T) {
		u, _, closed, _ := setup(t)
		u.VM.E.Procs = func() ([]nsproc.Proc, error) { return nil, os.ErrPermission }
		answer := false
		u.Confirm = func(_, _ string, cb func(bool)) { cb(answer) }
		u.RequestClose()
		if *closed != 0 {
			t.Fatal("cancelado")
		}
		answer = true
		u.RequestClose()
		if *closed != 1 {
			t.Fatal("salir igualmente")
		}
	})
}
