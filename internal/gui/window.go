package gui

import (
	"fmt"
	"image/color"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"vpnway/internal/config"
	dsk "vpnway/internal/desktop"
	"vpnway/internal/gui/vm"
)

// RefreshInterval es cada cuánto se relee el estado.
const RefreshInterval = 2 * time.Second

// ---------- piezas reutilizables ----------

// tapCard es un contenedor clicable con cursor de mano.
type tapCard struct {
	widget.BaseWidget
	content fyne.CanvasObject
	onTap   func()
}

func newTapCard(content fyne.CanvasObject, onTap func()) *tapCard {
	c := &tapCard{content: content, onTap: onTap}
	c.ExtendBaseWidget(c)
	return c
}

func (c *tapCard) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(c.content) }
func (c *tapCard) Tapped(*fyne.PointEvent) {
	if c.onTap != nil {
		c.onTap()
	}
}
func (c *tapCard) Cursor() desktop.Cursor { return desktop.PointerCursor }

func roundRect(fill, stroke color.Color, radius float32) *canvas.Rectangle {
	r := canvas.NewRectangle(fill)
	r.CornerRadius = radius
	if stroke != nil {
		r.StrokeColor, r.StrokeWidth = stroke, 1.5
	}
	return r
}

// Reglas de maqueta de la ventana.
const (
	pagePadX      = 16
	pagePadTop    = 10
	pagePadBottom = 8
	sectionGap    = 16
	cardPad       = 12
	itemGap       = 6
)

// cardRect es una tarjeta de sección con sombra suave.
func cardRect(fill, stroke color.Color, radius float32) *canvas.Rectangle {
	r := roundRect(fill, stroke, radius)
	r.Shadow = canvas.Shadow{
		Color:      shadowColor,
		BlurRadius: 16,
		Spread:     0.5,
		Offset:     fyne.NewPos(0, 6),
		Variant:    canvas.BoxShadow,
	}
	return r
}

// nodeRect es una tarjeta interactiva: misma familia, sombra más contenida.
func nodeRect(fill, stroke color.Color, radius float32) *canvas.Rectangle {
	r := roundRect(fill, stroke, radius)
	r.Shadow = canvas.Shadow{
		Color:      shadowColor,
		BlurRadius: 9,
		Spread:     0.3,
		Offset:     fyne.NewPos(0, 3),
		Variant:    canvas.BoxShadow,
	}
	return r
}

// columnLayout apila objetos con un gap exacto y, opcionalmente, los centra
// verticalmente. Evita los huecos implícitos de VBox y fija la retícula.
type columnLayout struct {
	gap    float32
	center bool
}

func (l columnLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	var w, h float32
	first := true
	for _, o := range objects {
		if !o.Visible() {
			continue
		}
		ms := o.MinSize()
		if ms.Width > w {
			w = ms.Width
		}
		if !first {
			h += l.gap
		}
		h += ms.Height
		first = false
	}
	return fyne.NewSize(w, h)
}

func (l columnLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	var total float32
	first := true
	for _, o := range objects {
		if !o.Visible() {
			continue
		}
		if !first {
			total += l.gap
		}
		total += o.MinSize().Height
		first = false
	}
	y := float32(0)
	if l.center {
		y = (size.Height - total) / 2
	}
	first = true
	for _, o := range objects {
		if !o.Visible() {
			continue
		}
		if !first {
			y += l.gap
		}
		first = false
		ms := o.MinSize()
		o.Move(fyne.NewPos(0, y))
		o.Resize(fyne.NewSize(size.Width, ms.Height))
		y += ms.Height
	}
}

// minHeight garantiza una altura mínima sin fijar el ancho.
func minHeight(h float32, o fyne.CanvasObject) fyne.CanvasObject {
	bg := canvas.NewRectangle(color.Transparent)
	bg.SetMinSize(fyne.NewSize(1, h))
	return container.NewStack(bg, o)
}

// mutedLabel es texto secundario, con tamaño y color de la escala.
func mutedLabel(s string, size fyne.ThemeSizeName) *widget.Label {
	l := widget.NewLabel(s)
	l.SizeName = size
	l.Importance = widget.LowImportance
	l.Wrapping = fyne.TextWrapWord
	return l
}

func text(s string, c color.Color, size float32, bold bool) *canvas.Text {
	t := canvas.NewText(s, c)
	t.TextSize = size
	t.TextStyle.Bold = bold
	return t
}

// pill es una etiqueta redondeada de color.
func pill(label string, c color.NRGBA) fyne.CanvasObject {
	bg := roundRect(withAlpha(c, 0x2a), withAlpha(c, 0x99), 8)
	t := text(label, c, 11, true)
	return container.NewStack(bg, container.New(layout.NewCustomPaddedLayout(3, 3, 10, 10), t))
}

// ---------- UI ----------

// UI es la ventana de vpnway.
type UI struct {
	VM  *vm.VM
	Win fyne.Window
	// Go ejecuta trabajo en segundo plano (por defecto, una goroutine). En
	// tests se sustituye por una ejecución síncrona.
	Go func(func())
	// Confirm y OnError permiten sustituir los diálogos en tests.
	Confirm func(title, msg string, cb func(bool))
	OnError func(error)

	mu    sync.Mutex
	state vm.State
	busy  bool
	// closing evita repetir el aviso si se pulsa cerrar varias veces.
	closing bool

	headerBg   *canvas.LinearGradient
	glow       *canvas.Circle
	glowAnim   *fyne.Animation
	shield     *canvas.Image
	title      *canvas.Text
	subtitle   *widget.Label
	scroll     *container.Scroll
	ipOut      *canvas.Text
	ipIn       *canvas.Text
	ipBtn      *widget.Button
	startBtn   *widget.Button
	modeBoxes  map[config.Mode]*canvas.Rectangle
	modeChecks map[config.Mode]*canvas.Text
	kill, lan  *widget.Check
	suppress   bool
	section    *canvas.Text
	sectionSub *canvas.Text
	topo       *topoWidget
	topoSig    string
	others     *widget.Label
	footer     *canvas.Text
	lastTone   vm.Tone
}

// New crea la UI (sin mostrarla).
func New(v *vm.VM, win fyne.Window) *UI {
	return &UI{VM: v, Win: win, modeBoxes: map[config.Mode]*canvas.Rectangle{}, modeChecks: map[config.Mode]*canvas.Text{}}
}

// Build construye el contenido de la ventana.
func (u *UI) Build() fyne.CanvasObject {
	body := container.New(columnLayout{gap: sectionGap},
		u.buildModes(),
		u.buildSettings(),
		u.buildApps(),
	)
	page := container.New(layout.NewCustomPaddedLayout(pagePadTop, pagePadBottom, pagePadX, pagePadX), body)
	u.scroll = container.NewVScroll(page)
	return container.NewBorder(u.buildHeader(), u.buildFooter(), nil, nil, u.scroll)
}

func (u *UI) buildHeader() fyne.CanvasObject {
	u.headerBg = canvas.NewHorizontalGradient(ToneTint(vm.ToneOff), colBg)
	u.glow = canvas.NewCircle(withAlpha(colOff, 0x30))
	u.shield = canvas.NewImageFromResource(ShieldResource(vm.ToneOff))
	u.shield.FillMode = canvas.ImageFillContain
	u.shield.SetMinSize(fyne.NewSize(60, 60))
	glowBox := container.NewGridWrap(fyne.NewSize(92, 92), container.NewStack(u.glow, container.NewCenter(u.shield)))

	u.title = text("vpnway", colText, 24, true)
	u.subtitle = widget.NewLabel("Cargando…")
	u.subtitle.SizeName = theme.SizeNameText
	u.subtitle.Importance = widget.LowImportance
	u.subtitle.Wrapping = fyne.TextWrapWord
	brand := text("vpnway", colMuted, 11, true)
	info := container.New(columnLayout{gap: 2, center: true}, brand, u.title, u.subtitle)

	u.ipOut = text("—", colText, 15, true)
	u.ipIn = text("—", colGood, 15, true)
	u.ipBtn = widget.NewButtonWithIcon("Comprobar IP", theme.SearchIcon(), u.checkIPs)
	u.startBtn = widget.NewButtonWithIcon("Encender", theme.MediaPlayIcon(), u.startService)
	u.startBtn.Importance = widget.HighImportance
	u.startBtn.Hide()
	// Mismo hueco para ambos botones: al apagar el servicio se ofrece encenderlo
	// en lugar de comprobar la IP, sin cambiar la altura de la tarjeta.
	ipActions := container.NewStack(u.ipBtn, u.startBtn)
	ipTop := container.New(columnLayout{gap: 6},
		container.New(columnLayout{gap: 2}, text("TU IP NORMAL", colMuted, 10, true), u.ipOut),
		container.New(columnLayout{gap: 2}, text("IP DE VPNWAY", colMuted, 10, true), u.ipIn),
	)
	ipCard := container.NewStack(
		cardRect(withAlpha(colSurface, 0xdd), colBorder, 12),
		container.New(layout.NewCustomPaddedLayout(cardPad, cardPad, cardPad, cardPad),
			container.NewBorder(ipTop, ipActions, nil, nil)),
	)
	row := container.NewBorder(nil, nil,
		container.NewCenter(glowBox),
		container.NewGridWrap(fyne.NewSize(190, 118), ipCard),
		info)
	return container.NewStack(u.headerBg, container.New(layout.NewCustomPaddedLayout(12, 12, pagePadX, pagePadX), row))
}

func (u *UI) modeCard(m config.Mode, title, desc string, icon fyne.Resource) fyne.CanvasObject {
	box := cardRect(colSurface, colBorder, 12)
	u.modeBoxes[m] = box
	check := text("○", colMuted, 16, true)
	u.modeChecks[m] = check
	img := canvas.NewImageFromResource(icon)
	img.FillMode = canvas.ImageFillContain
	img.SetMinSize(fyne.NewSize(18, 18))
	top := container.NewHBox(
		container.NewGridWrap(fyne.NewSize(18, 18), img),
		text(title, colText, 13, true),
		layout.NewSpacer(),
		check,
	)
	body := minHeight(38, mutedLabel(desc, theme.SizeNameCaptionText))
	content := container.New(columnLayout{gap: itemGap}, top, body)
	padded := container.New(layout.NewCustomPaddedLayout(10, 10, cardPad, cardPad), content)
	return newTapCard(container.NewStack(box, padded), func() { u.chooseMode(m) })
}

func (u *UI) buildModes() fyne.CanvasObject {
	return container.New(columnLayout{gap: itemGap},
		text("MODO", colMuted, 10, true),
		container.NewGridWithColumns(2,
			u.modeCard(config.ModeVPNOnly, "Solo mis apps", "Solo las apps elegidas van por la VPN.", ModeVPNIcon),
			u.modeCard(config.ModeDirectExcept, "Todo salvo mis apps", "Todo va por la VPN salvo las apps elegidas.", ModeDirectIcon),
		),
	)
}

func (u *UI) buildSettings() fyne.CanvasObject {
	u.kill = widget.NewCheck("Kill switch", func(b bool) {
		if !u.suppress {
			u.elevated(func() error { return u.VM.SetKillSwitch(b) })
		}
	})
	u.lan = widget.NewCheck("Permitir LAN", func(b bool) {
		if !u.suppress {
			u.elevated(func() error { return u.VM.SetLAN(b) })
		}
	})
	card := container.NewStack(
		cardRect(colSurface, colBorder, 12),
		container.New(layout.NewCustomPaddedLayout(8, 8, cardPad, cardPad),
			container.NewGridWithColumns(2, u.kill, u.lan)),
	)
	return container.New(columnLayout{gap: itemGap},
		text("AJUSTES", colMuted, 10, true),
		card,
	)
}

func (u *UI) buildApps() fyne.CanvasObject {
	u.section = text("Conexiones", colText, 16, true)
	u.sectionSub = text("", colMuted, 10, false)
	add := widget.NewButtonWithIcon("Añadir", theme.ContentAddIcon(), u.showAddDialog)
	add.Importance = widget.HighImportance
	u.topo = newTopology(topoCallbacks{
		launch:  u.launch,
		remove:  u.confirmRemove,
		close:   u.confirmClose,
		add:     u.showAddDialog,
		vpnInfo: func() { u.showExitInfo(true) },
		netInfo: func() { u.showExitInfo(false) },
	})
	u.others = widget.NewLabel("")
	u.others.SizeName = theme.SizeNameCaptionText
	u.others.Importance = widget.LowImportance
	u.others.Hide()
	head := container.NewBorder(nil, nil, nil, add,
		container.New(columnLayout{gap: 1}, u.section, u.sectionSub))
	mapBody := container.New(columnLayout{gap: 10}, head, u.topo)
	return container.New(columnLayout{gap: itemGap}, mapBody, u.others)
}

func (u *UI) buildFooter() fyne.CanvasObject {
	u.footer = text("", colMuted, 10, false)
	return container.NewBorder(widget.NewSeparator(), nil, nil, nil,
		container.New(layout.NewCustomPaddedLayout(6, 6, pagePadX, pagePadX), u.footer))
}

// Apply pinta un estado (llamar en el hilo de la UI).
func (u *UI) Apply(s vm.State) {
	dirty := false
	u.mu.Lock()
	u.state = s
	u.mu.Unlock()

	tone := s.Tone
	c := ToneColor(tone)
	u.title.Text, u.title.Color = s.Title, c
	u.title.Refresh()
	u.subtitle.SetText(s.Subtitle)
	if tone != u.lastTone {
		u.lastTone = tone
		u.shield.Resource = ShieldResource(tone)
		u.shield.Refresh()
		u.headerBg.StartColor = ToneTint(tone)
		u.headerBg.Refresh()
		u.pulse(c)
		// La IP mostrada ya no vale si cambió la ruta.
		u.ipOut.Text, u.ipIn.Text, u.ipIn.Color = "—", "—", colText
		u.ipOut.Refresh()
		u.ipIn.Refresh()
	}

	if s.Alive {
		u.startBtn.Hide()
		u.ipBtn.Show()
	} else {
		u.ipBtn.Hide()
		u.startBtn.Show()
	}

	for m, box := range u.modeBoxes {
		active := m == s.Mode
		mc := colGood
		if m == config.ModeDirectExcept {
			mc = colDirect
		}
		if active {
			box.FillColor, box.StrokeColor, box.StrokeWidth = withAlpha(mc, 0x1c), mc, 2.5
			u.modeChecks[m].Text, u.modeChecks[m].Color = "●", mc
		} else {
			box.FillColor, box.StrokeColor, box.StrokeWidth = colSurface, colBorder, 1.5
			u.modeChecks[m].Text, u.modeChecks[m].Color = "○", colMuted
		}
		box.Refresh()
		u.modeChecks[m].Refresh()
	}

	u.suppress = true
	u.kill.SetChecked(s.Config.KillSwitch)
	u.lan.SetChecked(s.Config.AllowLAN)
	u.suppress = false

	u.sectionSub.Text = vm.SectionTitle(s.Mode)
	u.sectionSub.Refresh()

	sig := topoSignature(s)
	if sig != u.topoSig {
		u.topoSig = sig
		u.topo.SetState(s)
		dirty = true
	}
	if s.Alive && len(s.Others) > 0 {
		u.others.SetText("Otras apps dentro de vpnway: " + strings.Join(s.Others, ", "))
		if !u.others.Visible() {
			u.others.Show()
			dirty = true
		}
	} else {
		u.others.SetText("")
		if u.others.Visible() {
			u.others.Hide()
			dirty = true
		}
	}
	foot := fmt.Sprintf("Actualizado %s", time.Now().Format("15:04:05"))
	if s.Err != "" {
		foot += " · ⚠ " + s.Err
	}
	u.footer.Text = foot
	u.footer.Refresh()
	if dirty && u.scroll != nil {
		u.scroll.Refresh()
	}
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func topoSignature(s vm.State) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%s|%t|%t|%t|%s|%s|%s|%s",
		s.Mode, s.Tone, s.Alive, s.Status.Info.VPNUp, s.Status.KillSwitch,
		s.Status.Info.VPNName, s.Status.Info.VPNDev, s.Status.Info.LANDev, s.Status.Info.LANGateway)
	for _, a := range s.Apps {
		fmt.Fprintf(&b, "|%s:%s:%d:%t:%s", a.App.ID, a.App.Name, a.Running, vm.NeedsCloseWarning(a), a.IconPath)
	}
	return b.String()
}

// pulse hace "respirar" el halo del escudo.
func (u *UI) pulse(c color.NRGBA) {
	if u.glowAnim != nil {
		u.glowAnim.Stop()
	}
	u.glowAnim = canvas.NewColorRGBAAnimation(withAlpha(c, 0x18), withAlpha(c, 0x70), 1400*time.Millisecond, func(col color.Color) {
		u.glow.FillColor = col
		u.glow.Refresh()
	})
	u.glowAnim.AutoReverse = true
	u.glowAnim.RepeatCount = fyne.AnimationRepeatForever
	u.glowAnim.Start()
}

func (u *UI) async(fn func()) {
	if u.Go != nil {
		u.Go(fn)
		return
	}
	go fn()
}

// Refresh relee el estado en segundo plano y lo pinta.
func (u *UI) Refresh() {
	u.async(func() {
		s := u.VM.State()
		fyne.Do(func() { u.Apply(s) })
	})
}

// StartTicker refresca periódicamente hasta que se cierre stop.
func (u *UI) StartTicker(stop <-chan struct{}) {
	go func() {
		t := time.NewTicker(RefreshInterval)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				s := u.VM.State()
				fyne.Do(func() { u.Apply(s) })
			}
		}
	}()
}

func (u *UI) showErr(err error) {
	if err == nil {
		return
	}
	if u.OnError != nil {
		u.OnError(err)
		return
	}
	dialog.ShowError(err, u.Win)
}

func (u *UI) confirm(title, msg string, cb func(bool)) {
	if u.Confirm != nil {
		u.Confirm(title, msg, cb)
		return
	}
	dialog.ShowConfirm(title, msg, cb, u.Win)
}

// elevated ejecuta una acción que pide contraseña (pkexec) sin congelar la ventana.
func (u *UI) elevated(fn func() error) {
	u.mu.Lock()
	if u.busy {
		u.mu.Unlock()
		return
	}
	u.busy = true
	u.mu.Unlock()
	if u.footer != nil {
		u.footer.Text = "⏳ Esperando permiso de administrador…"
		u.footer.Refresh()
	}
	u.async(func() {
		err := fn()
		s := u.VM.State()
		fyne.Do(func() {
			u.mu.Lock()
			u.busy = false
			u.mu.Unlock()
			u.Apply(s)
			u.showErr(err)
		})
	})
}

func (u *UI) chooseMode(m config.Mode) {
	u.mu.Lock()
	cur := u.state.Mode
	u.mu.Unlock()
	if m == cur {
		return
	}
	u.confirm("Cambiar modo", m.Describe()+".\n\nSe pedirá tu contraseña de administrador.", func(ok bool) {
		if ok {
			u.elevated(func() error { return u.VM.SetMode(m) })
		}
	})
}

func (u *UI) startService() { u.elevated(u.VM.StartService) }

func (u *UI) launch(id string) {
	if u.footer != nil {
		u.footer.Text = "🚀 Abriendo " + id + " dentro de vpnway…"
		u.footer.Refresh()
	}
	u.async(func() {
		err := u.VM.Launch(id)
		fyne.Do(func() { u.showErr(err) })
		if u.Go == nil {
			time.Sleep(1500 * time.Millisecond) // dar tiempo a que arranque antes de recontar
		}
		u.Refresh()
	})
}

func (u *UI) showExitInfo(vpn bool) {
	u.mu.Lock()
	s := u.state
	u.mu.Unlock()
	var title, body string
	if vpn {
		title = "Salida VPN"
		switch {
		case !s.Alive:
			body = "El servicio de vpnway está apagado."
		case !s.Status.Info.VPNUp:
			body = "No hay ninguna VPN conectada en NetworkManager."
		default:
			body = fmt.Sprintf("Conexión: %s\nInterfaz: %s\nPuerta de enlace: %s\nDNS: %s",
				s.Status.Info.VPNName, s.Status.Info.VPNDev, s.Status.Info.VPNGateway,
				strings.Join(s.Status.Info.VPNDNS, ", "))
		}
	} else {
		title = "Salida a Internet directa"
		switch {
		case !s.Alive:
			body = "El servicio de vpnway está apagado."
		case s.Status.Info.LANGateway == "":
			body = "No se ha detectado una puerta de enlace local."
		default:
			body = fmt.Sprintf("Interfaz local: %s\nPuerta de enlace: %s",
				s.Status.Info.LANDev, s.Status.Info.LANGateway)
		}
	}
	dialog.ShowInformation(title, body, u.Win)
}

// confirmClose cierra las instancias de la app que están abiertas fuera de
// vpnway y bloquean la aplicación del aislamiento.
func (u *UI) confirmClose(a vm.AppView) {
	u.confirm("Cerrar app", fmt.Sprintf("«%s» está abierta fuera de vpnway. ¿Cerrar sus %s para poder aplicarlo?",
		a.App.Name, plural(a.Outside, "proceso", "procesos")), func(ok bool) {
		if !ok {
			return
		}
		u.async(func() {
			n, err := u.VM.CloseOutside(a.App.ID)
			fyne.Do(func() {
				if err == nil && n > 0 && u.footer != nil {
					u.footer.Text = fmt.Sprintf("Cerrando %s de «%s»…", plural(n, "proceso", "procesos"), a.App.Name)
					u.footer.Refresh()
				}
				u.showErr(err)
				u.Refresh()
			})
		})
	})
}

// RequestClose atiende el cierre de la ventana: si hay algo corriendo dentro
// de vpnway avisa, lo cierra todo y solo entonces sale. Cancelar deja la
// ventana y las apps como estaban.
func (u *UI) RequestClose() {
	u.mu.Lock()
	if u.closing {
		u.mu.Unlock()
		return
	}
	u.closing = true
	u.mu.Unlock()
	u.async(func() {
		ps, err := u.VM.Inside()
		fyne.Do(func() {
			switch {
			case err != nil:
				u.confirmExitAnyway(err)
			case len(ps) == 0:
				u.Win.Close()
			default:
				u.confirm("Cerrar vpnway", fmt.Sprintf(
					"Antes de salir se cerrará todo lo que está pasando por vpnway:\n\n%s\n\nGuarda tu trabajo antes de continuar. ¿Cerrar todo y salir?",
					strings.Join(vm.ProcNames(ps), "\n")), func(ok bool) {
					if ok {
						u.closeInsideAndExit()
					} else {
						u.cancelClose()
					}
				})
			}
		})
	})
}

func (u *UI) cancelClose() {
	u.mu.Lock()
	u.closing = false
	u.mu.Unlock()
}

func (u *UI) closeInsideAndExit() {
	// Modal sin botones: impide abrir más apps mientras se cierran las demás.
	wait := dialog.NewCustomWithoutButtons("Cerrando vpnway",
		widget.NewLabel("Cerrando las apps que pasan por vpnway…"), u.Win)
	wait.Show()
	u.async(func() {
		err := u.VM.CloseInside()
		fyne.Do(func() {
			wait.Hide()
			if err != nil {
				u.confirmExitAnyway(err)
				return
			}
			u.Win.Close()
		})
	})
}

// confirmExitAnyway evita que un proceso imposible de cerrar atrape al usuario.
func (u *UI) confirmExitAnyway(err error) {
	u.confirm("No se pudo cerrar todo", fmt.Sprintf("%v.\n\n¿Salir de todos modos?", err), func(ok bool) {
		if ok {
			u.Win.Close()
			return
		}
		u.cancelClose()
		u.Refresh()
	})
}

func (u *UI) confirmRemove(a config.App) {
	u.confirm("Quitar app", fmt.Sprintf("¿Quitar «%s» de vpnway?\nTambién se borra su lanzador del menú.", a.Name), func(ok bool) {
		if ok {
			u.showErr(u.VM.Remove(a.ID))
			u.Refresh()
		}
	})
}

func (u *UI) checkIPs() {
	u.ipBtn.Disable()
	u.ipOut.Text, u.ipIn.Text = "consultando…", "consultando…"
	u.ipOut.Refresh()
	u.ipIn.Refresh()
	u.async(func() {
		out, in := u.VM.IPs()
		fyne.Do(func() { u.ShowIPs(out, in) })
	})
}

// ShowIPs pinta el resultado de la comprobación de IP.
func (u *UI) ShowIPs(out, in string) {
	u.ipOut.Text, u.ipIn.Text = out, in
	u.ipIn.Color = colGood
	if in == out || in == "bloqueada" || in == "servicio apagado" || in == "error" {
		u.ipIn.Color = colDanger
	}
	u.ipOut.Refresh()
	u.ipIn.Refresh()
	u.ipBtn.Enable()
}

// AddDialogContent construye el contenido del diálogo de añadir (exportado para tests).
func (u *UI) AddDialogContent(onDone func()) fyne.CanvasObject {
	var items []dsk.Entry
	search := widget.NewEntry()
	search.SetPlaceHolder("Buscar app instalada… (brave, firefox, spotify)")
	list := widget.NewList(
		func() int { return len(items) },
		func() fyne.CanvasObject {
			img := canvas.NewImageFromResource(theme.ComputerIcon())
			img.SetMinSize(fyne.NewSize(32, 32))
			img.FillMode = canvas.ImageFillContain
			return container.NewBorder(nil, nil, img, nil, container.NewVBox(text("", colText, 14, true), text("", colMuted, 11, false)))
		},
		func(i widget.ListItemID, o fyne.CanvasObject) {
			row := o.(*fyne.Container)
			e := items[i]
			img := row.Objects[1].(*canvas.Image)
			if p := dsk.ResolveIcon(e.Icon, u.VM.E.DataDirs); p != "" {
				img.File, img.Resource = p, nil
			} else {
				img.File, img.Resource = "", theme.ComputerIcon()
			}
			img.Refresh()
			labels := row.Objects[0].(*fyne.Container)
			n, c := labels.Objects[0].(*canvas.Text), labels.Objects[1].(*canvas.Text)
			n.Text, c.Text = e.Name, e.Comment
			if c.Text == "" {
				c.Text = e.ID
			}
			n.Refresh()
			c.Refresh()
		},
	)
	load := func(f string) { items = u.VM.Installed(f); list.Refresh() }
	search.OnChanged = load
	load("")
	list.OnSelected = func(i widget.ListItemID) {
		if i < 0 || i >= len(items) {
			return
		}
		_, err := u.VM.Add(items[i])
		u.showErr(err)
		list.UnselectAll()
		u.Refresh()
		if err == nil && onDone != nil {
			onDone()
		}
	}

	name := widget.NewEntry()
	name.SetPlaceHolder("Nombre (opcional)")
	cmd := widget.NewEntry()
	cmd.SetPlaceHolder("Comando, p. ej. curl ifconfig.me")
	addCmd := widget.NewButtonWithIcon("Añadir comando", theme.ContentAddIcon(), func() {
		_, err := u.VM.AddCommand(name.Text, cmd.Text)
		u.showErr(err)
		u.Refresh()
		if err == nil && onDone != nil {
			onDone()
		}
	})
	custom := container.NewVBox(widget.NewLabel("¿No aparece en la lista? Escribe el comando:"), name, cmd, addCmd)

	return container.NewAppTabs(
		container.NewTabItemWithIcon("Instaladas", theme.ListIcon(), container.NewBorder(search, nil, nil, nil, list)),
		container.NewTabItemWithIcon("Comando", theme.ComputerIcon(), custom),
	)
}

func (u *UI) showAddDialog() {
	var d dialog.Dialog
	content := u.AddDialogContent(func() {
		if d != nil {
			d.Hide()
		}
	})
	d = dialog.NewCustom("Añadir app a vpnway", "Cerrar", content, u.Win)
	d.Resize(fyne.NewSize(500, 440))
	d.Show()
}

// Setup prepara la ventana: tema, contenido, tamaño.
func Setup(a fyne.App, v *vm.VM) (*UI, fyne.Window) {
	a.Settings().SetTheme(Theme{})
	a.SetIcon(AppIcon)
	w := a.NewWindow("vpnway")
	u := New(v, w)
	w.SetContent(u.Build())
	w.SetCloseIntercept(u.RequestClose)
	w.Resize(fyne.NewSize(800, 720))
	return u, w
}
