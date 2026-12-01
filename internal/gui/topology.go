package gui

import (
	"image/color"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"vpnway/internal/config"
	"vpnway/internal/gui/vm"
)

// Medidas del mapa de conexiones. Siguen una retícula de 2 px: los carriles
// comparten el mismo padding interno y las filas el mismo alto.
const (
	topoMinWidth  = 880
	topoPad       = 0
	topoPCWidth   = 156
	topoPCHeight  = 132
	topoGap       = 32
	topoExitWidth = 176
	topoExitH     = 96
	topoBandGap   = 10
	topoBandPad   = 8
	topoHeaderH   = 30
	topoRowH      = 56
	topoRowGap    = 8
	topoRestH     = 56
)

// topoCallbacks conecta el mapa con las acciones de la ventana.
type topoCallbacks struct {
	launch  func(string)
	remove  func(config.App)
	close   func(vm.AppView)
	add     func()
	vpnInfo func()
	netInfo func()
}

// topoWidget pinta el equipo, los dos carriles de salida y las apps enlazadas.
type topoWidget struct {
	widget.BaseWidget

	s        vm.State
	cb       topoCallbacks
	gen      int
	renderer *topoRenderer
}

func newTopology(cb topoCallbacks) *topoWidget {
	t := &topoWidget{cb: cb}
	t.ExtendBaseWidget(t)
	return t
}

// SetState reemplaza el estado y reconstruye los nodos.
func (t *topoWidget) SetState(s vm.State) {
	t.s = s
	t.gen++
	if t.renderer != nil {
		t.renderer.rebuild()
	}
	t.Refresh()
}

// CreateRenderer implementa fyne.Widget.
func (t *topoWidget) CreateRenderer() fyne.WidgetRenderer {
	r := &topoRenderer{t: t}
	r.rebuild()
	t.renderer = r
	return r
}

// topoMetrics son las posiciones calculadas para un ancho dado.
type topoMetrics struct {
	width, height float32
	bandX, bandW  float32
	vpnY, vpnH    float32
	dirY, dirH    float32
	pcX, pcY      float32
	pcW, pcH      float32
	exitX         float32
	vpnExitY      float32
	dirExitY      float32
	rowX, rowW    float32
	appsBand      int
	restBand      int
}

func (t *topoWidget) measure(w float32) topoMetrics {
	if w < topoMinWidth {
		w = topoMinWidth
	}
	n := len(t.s.Apps)
	if n < 1 {
		n = 1
	}
	activeH := float32(topoBandPad*2+topoHeaderH+8) + float32(n)*topoRowH + float32(n-1)*topoRowGap
	inactiveH := float32(topoBandPad*2 + topoHeaderH + 8 + topoRestH)

	m := topoMetrics{width: w, appsBand: 0, restBand: 1}
	if t.s.Mode == config.ModeDirectExcept {
		m.appsBand, m.restBand = 1, 0
	}
	m.vpnH, m.dirH = inactiveH, activeH
	if m.appsBand == 0 {
		m.vpnH, m.dirH = activeH, inactiveH
	}
	m.vpnY = topoPad
	m.dirY = m.vpnY + m.vpnH + topoBandGap
	m.height = m.dirY + m.dirH + topoPad

	m.pcX, m.pcW, m.pcH = topoPad, topoPCWidth, topoPCHeight
	m.pcY = (m.height - m.pcH) / 2
	m.bandX = m.pcX + m.pcW + topoGap
	m.exitX = w - topoPad - topoExitWidth
	m.bandW = m.exitX - topoGap - m.bandX
	m.rowX = m.bandX + topoBandPad
	m.rowW = m.bandW - 2*topoBandPad - 20
	m.vpnExitY = m.vpnY + m.vpnH/2 - topoExitH/2
	m.dirExitY = m.dirY + m.dirH/2 - topoExitH/2
	return m
}

func (m topoMetrics) bandY(band int) float32 {
	if band == 0 {
		return m.vpnY
	}
	return m.dirY
}

func (m topoMetrics) bandH(band int) float32 {
	if band == 0 {
		return m.vpnH
	}
	return m.dirH
}

func (m topoMetrics) rowsTop(band int) float32 {
	return m.bandY(band) + topoBandPad + topoHeaderH + 8
}

func (m topoMetrics) rowTop(band, i int) float32 {
	return m.rowsTop(band) + float32(i)*(topoRowH+topoRowGap)
}

func (m topoMetrics) exitY(band int) float32 {
	if band == 0 {
		return m.vpnExitY
	}
	return m.dirExitY
}

// appRow es una fila-nodo clicable y con hover.
type appRow struct {
	widget.BaseWidget

	content    fyne.CanvasObject
	bg         *canvas.Rectangle
	fill       color.NRGBA
	stroke     color.NRGBA
	hoverFill  color.NRGBA
	hoverEdge  color.NRGBA
	hover      bool
	onTap      func()
	onHover    func(bool)
	cursorOnly bool
}

var _ desktop.Hoverable = (*appRow)(nil)
var _ fyne.Tappable = (*appRow)(nil)

func (r *appRow) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(r.content) }

func (r *appRow) Tapped(*fyne.PointEvent) {
	if r.onTap != nil {
		r.onTap()
	}
}

func (r *appRow) Cursor() desktop.Cursor {
	if r.cursorOnly {
		return desktop.DefaultCursor
	}
	return desktop.PointerCursor
}

func (r *appRow) MouseIn(*desktop.MouseEvent) {
	if r.hover || r.cursorOnly {
		return
	}
	r.hover = true
	r.bg.FillColor, r.bg.StrokeColor = r.hoverFill, r.hoverEdge
	r.bg.Refresh()
	if r.onHover != nil {
		r.onHover(true)
	}
}

func (r *appRow) MouseOut() {
	if !r.hover {
		return
	}
	r.hover = false
	r.bg.FillColor, r.bg.StrokeColor = r.fill, r.stroke
	r.bg.Refresh()
	if r.onHover != nil {
		r.onHover(false)
	}
}

func (r *appRow) MouseMoved(*desktop.MouseEvent) {}

// topoFlow es un punto que recorre el enlace de una app activa.
type topoFlow struct {
	band, row int
	rest      bool
	dot       *canvas.Circle
	anim      *fyne.Animation
}

// topoRenderer dibuja y coloca todos los nodos del mapa.
type topoRenderer struct {
	t    *topoWidget
	objs []fyne.CanvasObject

	vpnBand, dirBand         *canvas.Rectangle
	bandIcon                 [2]*canvas.Image
	bandTitle, bandStatus    [2]*canvas.Text
	pc                       *fyne.Container
	vpnExit, dirExit         fyne.CanvasObject
	vpnGlow, dirGlow         *canvas.Circle
	forks                    [2]*canvas.BezierCurve
	rows                     []*appRow
	rowLinks                 []*canvas.BezierCurve
	rowLinkColor, rowLinkHot []color.NRGBA
	rowLinkWidth             []float32
	rowPorts                 []*canvas.Circle
	restRow                  *appRow
	emptyRow                 *appRow
	restLink                 *canvas.BezierCurve
	restLinkColor            color.NRGBA
	exitPorts                [2]*canvas.Circle
	pcPort                   *canvas.Circle
	flows                    []*topoFlow
	anims                    []*fyne.Animation
	metrics                  topoMetrics
	appsBand, restBand       int
}

func (r *topoRenderer) MinSize() fyne.Size {
	m := r.t.measure(topoMinWidth)
	return fyne.NewSize(topoMinWidth, m.height)
}

func (r *topoRenderer) Objects() []fyne.CanvasObject { return r.objs }

func (r *topoRenderer) Destroy() { r.stopAnims() }

func (r *topoRenderer) Refresh() {
	r.Layout(r.t.Size())
	for _, o := range r.objs {
		o.Refresh()
	}
}

func (r *topoRenderer) stopAnims() {
	for _, a := range r.anims {
		a.Stop()
	}
	r.anims = nil
	for _, f := range r.flows {
		if f.anim != nil {
			f.anim.Stop()
		}
	}
	r.flows = nil
}

// rebuild reconstruye todos los objetos a partir del estado.
func (r *topoRenderer) rebuild() {
	r.stopAnims()
	r.objs = nil
	r.rows = nil
	r.rowLinks = nil
	r.rowLinkColor = nil
	r.rowLinkHot = nil
	r.rowLinkWidth = nil
	r.rowPorts = nil
	r.flows = nil
	r.restRow = nil
	r.emptyRow = nil

	s := r.t.s
	m := r.t.measure(topoMinWidth)
	r.metrics = m
	r.appsBand, r.restBand = m.appsBand, m.restBand

	vpnTone, directTone := bandTones(s)
	appsTone := vpnTone
	if m.appsBand == 1 {
		appsTone = directTone
	}
	if s.Alive {
		switch s.Tone {
		case vm.ToneDanger:
			appsTone = colDanger
		case vm.ToneWarning:
			appsTone = colWarning
		}
	}

	// 1. Carriles.
	r.vpnBand = bandRect(s.Alive, vpnTone, m.appsBand == 0)
	r.dirBand = bandRect(s.Alive, directTone, m.appsBand == 1)
	r.objs = append(r.objs, r.vpnBand, r.dirBand)

	// 2. Bifurcación del equipo hacia cada carril.
	for b := 0; b < 2; b++ {
		tone := vpnTone
		if b == 1 {
			tone = directTone
		}
		c := canvas.NewCubicBezierCurve(fyne.NewPos(0, 0), fyne.NewPos(0, 0), fyne.NewPos(0, 0), fyne.NewPos(0, 0), withAlpha(tone, 0x88))
		c.StrokeWidth = 2.4
		r.forks[b] = c
		r.objs = append(r.objs, c)
	}

	// 3. Enlaces de cada app a su salida.
	for _, a := range s.Apps {
		base := withAlpha(appsTone, 0x3d)
		w := float32(1.8)
		hot := withAlpha(appsTone, 0xff)
		if a.Running > 0 {
			base = withAlpha(appsTone, 0xcc)
			w = 2.8
		}
		c := canvas.NewCubicBezierCurve(fyne.NewPos(0, 0), fyne.NewPos(0, 0), fyne.NewPos(0, 0), fyne.NewPos(0, 0), base)
		c.StrokeWidth = w
		r.rowLinks = append(r.rowLinks, c)
		r.rowLinkColor = append(r.rowLinkColor, base)
		r.rowLinkHot = append(r.rowLinkHot, hot)
		r.rowLinkWidth = append(r.rowLinkWidth, w)
		r.objs = append(r.objs, c)
	}

	// 4. Enlace del resto del equipo (carril sin apps).
	restTone := vpnTone
	if m.restBand == 1 {
		restTone = directTone
	}
	r.restLinkColor = withAlpha(restTone, 0x2f)
	r.restLink = canvas.NewCubicBezierCurve(fyne.NewPos(0, 0), fyne.NewPos(0, 0), fyne.NewPos(0, 0), fyne.NewPos(0, 0), r.restLinkColor)
	r.restLink.StrokeWidth = 1.8
	r.objs = append(r.objs, r.restLink)

	// 5. Puertos de conexión.
	r.pcPort = portDot(withAlpha(colMuted, 0xcc))
	r.objs = append(r.objs, r.pcPort)
	for range s.Apps {
		p := portDot(withAlpha(appsTone, 0xdd))
		r.rowPorts = append(r.rowPorts, p)
		r.objs = append(r.objs, p)
	}
	for b := 0; b < 2; b++ {
		tone := vpnTone
		if b == 1 {
			tone = directTone
		}
		r.exitPorts[b] = portDot(withAlpha(tone, 0xff))
		r.objs = append(r.objs, r.exitPorts[b])
	}

	// 6. Cabeceras de los carriles.
	for b := 0; b < 2; b++ {
		var iconRes fyne.Resource
		var title string
		var status string
		var statusCol color.NRGBA
		if b == 0 {
			iconRes = ShieldResource(vpnIconTone(s))
			title = "VÍA VPN"
			status, statusCol = vpnBandStatus(s)
		} else {
			iconRes = GlobeResource(globeTone(s))
			title = "VÍA DIRECTA"
			status, statusCol = directBandStatus(s)
		}
		img := canvas.NewImageFromResource(iconRes)
		img.FillMode = canvas.ImageFillContain
		r.bandIcon[b] = img
		r.objs = append(r.objs, img)

		t := text(title, colText, 12, true)
		r.bandTitle[b] = t
		r.objs = append(r.objs, t)

		st := text(status, statusCol, 11, false)
		st.Alignment = fyne.TextAlignTrailing
		r.bandStatus[b] = st
		r.objs = append(r.objs, st)
	}

	// 7. Equipo y nodos de salida.
	r.pc = r.t.buildPC(s)
	r.objs = append(r.objs, r.pc)

	r.vpnGlow = canvas.NewCircle(withAlpha(vpnTone, 0x1a))
	r.dirGlow = canvas.NewCircle(withAlpha(directTone, 0x1a))
	r.objs = append(r.objs, r.vpnGlow, r.dirGlow)

	r.vpnExit = r.t.buildExit("VPN", vpnExitSub(s), vpnExitDetail(s), ShieldResource(vpnIconTone(s)), vpnTone, r.t.cb.vpnInfo)
	r.dirExit = r.t.buildExit("Internet", directExitSub(s), directExitDetail(s), GlobeResource(globeTone(s)), directTone, r.t.cb.netInfo)
	r.objs = append(r.objs, r.vpnExit, r.dirExit)

	// 8. Filas de apps (o invitación a añadir la primera).
	if len(s.Apps) == 0 {
		r.emptyRow = r.t.buildEmptyRow(appsTone, m.appsBand == 1)
		r.objs = append(r.objs, r.emptyRow)
	} else {
		for i, a := range s.Apps {
			row := r.t.buildRow(a, s, appsTone)
			idx := i
			row.onHover = func(on bool) { r.setHover(idx, on) }
			r.rows = append(r.rows, row)
			r.objs = append(r.objs, row)
		}
	}

	// 9. Resto del equipo en el carril inactivo.
	restTone = vpnTone
	if m.restBand == 1 {
		restTone = directTone
	}
	r.restRow = r.t.buildRestRow(m.restBand, restTone)
	r.objs = append(r.objs, r.restRow)

	// 10. Puntos de flujo de las apps activas.
	if s.Alive && (s.Tone == vm.ToneGood || s.Tone == vm.ToneDirect) {
		for i, a := range s.Apps {
			if a.Running == 0 {
				continue
			}
			dot := canvas.NewCircle(appsTone)
			dot.Resize(fyne.NewSize(8, 8))
			start, _, _, _ := r.linkPoints(m, m.appsBand, i, false)
			dot.Move(fyne.NewPos(start.X-4, start.Y-4))
			fl := &topoFlow{band: m.appsBand, row: i, dot: dot}
			r.flows = append(r.flows, fl)
			r.objs = append(r.objs, dot)
		}
	}

	// 11. Animaciones (halo de las salidas y puntos de flujo).
	if fyne.CurrentApp() != nil {
		if s.Alive {
			r.anims = append(r.anims, pulseRect(r.vpnGlow, vpnTone))
			r.anims = append(r.anims, pulseRect(r.dirGlow, directTone))
		}
		for i, fl := range r.flows {
			d := 1500*time.Millisecond + time.Duration(i)*170*time.Millisecond
			fl.anim = fyne.NewAnimation(d, func(f float32) {
				mm := r.metrics
				if mm.width == 0 {
					return
				}
				p0, p1, p2, p3 := r.linkPoints(mm, fl.band, fl.row, fl.rest)
				p := bezierAt(p0, p1, p2, p3, f)
				fl.dot.Move(fyne.NewPos(p.X-4, p.Y-4))
			})
			fl.anim.RepeatCount = fyne.AnimationRepeatForever
			fl.anim.Start()
		}
	}
}

func (r *topoRenderer) setHover(i int, on bool) {
	for j, ln := range r.rowLinks {
		if j >= len(r.rowLinkColor) {
			continue
		}
		if on && j == i {
			ln.StrokeColor = r.rowLinkHot[j]
			ln.StrokeWidth = 3.8
		} else {
			ln.StrokeColor = r.rowLinkColor[j]
			ln.StrokeWidth = r.rowLinkWidth[j]
		}
		ln.Refresh()
	}
}

// Layout coloca todos los nodos.
func (r *topoRenderer) Layout(size fyne.Size) {
	m := r.t.measure(size.Width)
	r.metrics = m

	r.vpnBand.Move(fyne.NewPos(m.bandX, m.vpnY))
	r.vpnBand.Resize(fyne.NewSize(m.bandW, m.vpnH))
	r.dirBand.Move(fyne.NewPos(m.bandX, m.dirY))
	r.dirBand.Resize(fyne.NewSize(m.bandW, m.dirH))

	for b := 0; b < 2; b++ {
		by := m.bandY(b)
		icon := r.bandIcon[b]
		icon.Move(fyne.NewPos(m.bandX+topoBandPad, by+6))
		icon.Resize(fyne.NewSize(18, 18))
		title := r.bandTitle[b]
		title.Move(fyne.NewPos(m.bandX+topoBandPad+24, by+7))
		title.Resize(title.MinSize())
		st := r.bandStatus[b]
		st.Move(fyne.NewPos(m.bandX+topoBandPad, by+8))
		st.Resize(fyne.NewSize(m.bandW-2*topoBandPad, 15))
	}

	r.pc.Move(fyne.NewPos(m.pcX, m.pcY))
	r.pc.Resize(fyne.NewSize(m.pcW, m.pcH))

	for b, obj := range []fyne.CanvasObject{r.vpnExit, r.dirExit} {
		obj.Move(fyne.NewPos(m.exitX, m.exitY(b)))
		obj.Resize(fyne.NewSize(topoExitWidth, topoExitH))
	}
	r.vpnGlow.Move(fyne.NewPos(m.exitX-16, m.vpnExitY-16))
	r.vpnGlow.Resize(fyne.NewSize(topoExitWidth+32, topoExitH+32))
	r.dirGlow.Move(fyne.NewPos(m.exitX-16, m.dirExitY-16))
	r.dirGlow.Resize(fyne.NewSize(topoExitWidth+32, topoExitH+32))

	for i, row := range r.rows {
		row.Move(fyne.NewPos(m.rowX, m.rowTop(m.appsBand, i)))
		row.Resize(fyne.NewSize(m.rowW, topoRowH))
	}
	if r.emptyRow != nil {
		r.emptyRow.Move(fyne.NewPos(m.rowX, m.rowTop(m.appsBand, 0)))
		r.emptyRow.Resize(fyne.NewSize(m.rowW, topoRowH))
	}
	if r.restRow != nil {
		r.restRow.Move(fyne.NewPos(m.rowX, m.rowsTop(m.restBand)))
		r.restRow.Resize(fyne.NewSize(m.rowW, topoRestH))
	}

	r.layoutLinks(m)

	r.pcPort.Move(fyne.NewPos(m.pcX+m.pcW-4, m.pcY+m.pcH/2-4))
	for i, p := range r.rowPorts {
		p.Move(fyne.NewPos(m.rowX+m.rowW+3, m.rowTop(m.appsBand, i)+topoRowH/2-4))
	}
	for b, p := range r.exitPorts {
		p.Move(fyne.NewPos(m.exitX-4, m.exitY(b)+topoExitH/2-4))
	}
}

func (r *topoRenderer) layoutLinks(m topoMetrics) {
	size := fyne.NewSize(m.width, m.height)
	set := func(c *canvas.BezierCurve, p0, p1, p2, p3 fyne.Position) {
		c.Move(fyne.NewPos(0, 0))
		c.Resize(size)
		c.StartPoint, c.EndPoint = p0, p3
		c.ControlPoints = []fyne.Position{p1, p2}
		c.Refresh()
	}
	for b, c := range r.forks {
		p0, p1, p2, p3 := r.forkPoints(m, b)
		set(c, p0, p1, p2, p3)
	}
	for i, c := range r.rowLinks {
		p0, p1, p2, p3 := r.linkPoints(m, m.appsBand, i, false)
		set(c, p0, p1, p2, p3)
	}
	if r.restLink != nil {
		p0, p1, p2, p3 := r.linkPoints(m, m.restBand, 0, true)
		set(r.restLink, p0, p1, p2, p3)
	}
}

func (r *topoRenderer) forkPoints(m topoMetrics, band int) (fyne.Position, fyne.Position, fyne.Position, fyne.Position) {
	start := fyne.NewPos(m.pcX+m.pcW+2, m.pcY+m.pcH/2)
	end := fyne.NewPos(m.bandX-3, m.bandY(band)+m.bandH(band)/2)
	var c1, c2 fyne.Position
	if band == 0 {
		c1 = fyne.NewPos(start.X+30, start.Y-50)
		c2 = fyne.NewPos(end.X-30, end.Y)
	} else {
		c1 = fyne.NewPos(start.X+30, start.Y+50)
		c2 = fyne.NewPos(end.X-30, end.Y)
	}
	return start, c1, c2, end
}

func (r *topoRenderer) linkPoints(m topoMetrics, band, row int, rest bool) (fyne.Position, fyne.Position, fyne.Position, fyne.Position) {
	var y float32
	if rest {
		y = m.rowsTop(band) + topoRestH/2
	} else {
		y = m.rowTop(band, row) + topoRowH/2
	}
	start := fyne.NewPos(m.rowX+m.rowW+7, y)
	end := fyne.NewPos(m.exitX-5, m.exitY(band)+topoExitH/2)
	c1 := fyne.NewPos(start.X+56, y)
	c2 := fyne.NewPos(end.X-70, end.Y)
	return start, c1, c2, end
}

func bezierAt(p0, p1, p2, p3 fyne.Position, t float32) fyne.Position {
	u := 1 - t
	a := u * u * u
	b := 3 * u * u * t
	c := 3 * u * t * t
	d := t * t * t
	return fyne.NewPos(
		a*p0.X+b*p1.X+c*p2.X+d*p3.X,
		a*p0.Y+b*p1.Y+c*p2.Y+d*p3.Y,
	)
}

// ---------- piezas visuales ----------

func bandRect(alive bool, tone color.NRGBA, active bool) *canvas.Rectangle {
	fill := colSurface
	stroke := colBorder
	if alive {
		fill = mixColor(colSurface, tone, 0.09)
	}
	if active {
		stroke = withAlpha(tone, 0xaa)
	} else {
		fill = mixColor(colSurface, tone, 0.03)
	}
	r := cardRect(fill, stroke, 18)
	if active {
		r.StrokeWidth = 2
	}
	return r
}

func portDot(c color.NRGBA) *canvas.Circle {
	d := canvas.NewCircle(c)
	d.Resize(fyne.NewSize(8, 8))
	return d
}

func pulseRect(c *canvas.Circle, tone color.NRGBA) *fyne.Animation {
	a := canvas.NewColorRGBAAnimation(withAlpha(tone, 0x10), withAlpha(tone, 0x40), 1600*time.Millisecond, func(col color.Color) {
		c.FillColor = col
		c.Refresh()
	})
	a.AutoReverse = true
	a.RepeatCount = fyne.AnimationRepeatForever
	a.Start()
	return a
}

func bandTones(s vm.State) (vpn, direct color.NRGBA) {
	vpn, direct = colGood, colDirect
	if !s.Alive {
		return colOff, colOff
	}
	if !s.Status.Info.VPNUp {
		vpn = colDanger
	}
	if s.Status.Info.LANGateway == "" {
		direct = colOff
		if s.Status.KillSwitch {
			direct = colDanger
		}
	}
	return vpn, direct
}

func vpnIconTone(s vm.State) vm.Tone {
	if !s.Alive {
		return vm.ToneOff
	}
	if !s.Status.Info.VPNUp {
		return vm.ToneDanger
	}
	return vm.ToneGood
}

func globeTone(s vm.State) vm.Tone {
	if !s.Alive || s.Status.Info.LANGateway == "" {
		return vm.ToneOff
	}
	return vm.ToneDirect
}

func vpnBandStatus(s vm.State) (string, color.NRGBA) {
	if !s.Alive {
		return "Servicio apagado", colOff
	}
	if !s.Status.Info.VPNUp {
		return "VPN desconectada", colDanger
	}
	name := s.Status.Info.VPNName
	if name == "" {
		name = "VPN conectada"
	}
	if s.Status.Info.VPNDev != "" {
		name += " · " + s.Status.Info.VPNDev
	}
	return shortText(name, 34), colGood
}

func directBandStatus(s vm.State) (string, color.NRGBA) {
	if !s.Alive {
		return "Servicio apagado", colOff
	}
	if s.Status.Info.LANGateway == "" {
		return "Sin conexión directa", colDanger
	}
	if s.Status.Info.LANDev != "" {
		return "LAN · " + s.Status.Info.LANDev, colDirect
	}
	return "Conexión directa", colDirect
}

func vpnExitSub(s vm.State) string {
	if !s.Alive {
		return "Apagado"
	}
	if !s.Status.Info.VPNUp {
		return "Desconectada"
	}
	return "Conectada"
}

func vpnExitDetail(s vm.State) string {
	if !s.Alive || !s.Status.Info.VPNUp {
		return "—"
	}
	if s.Status.Info.VPNName != "" {
		return shortText(s.Status.Info.VPNName, 22)
	}
	return s.Status.Info.VPNDev
}

func directExitSub(s vm.State) string {
	if !s.Alive {
		return "Apagado"
	}
	if s.Status.Info.LANGateway == "" {
		return "Sin salida"
	}
	return "Salida directa"
}

func directExitDetail(s vm.State) string {
	if !s.Alive || s.Status.Info.LANDev == "" {
		return "—"
	}
	return s.Status.Info.LANDev
}

func shortText(s string, max int) string {
	rs := []rune(s)
	if len(rs) <= max {
		return s
	}
	if max < 2 {
		return string(rs[:max])
	}
	return string(rs[:max-1]) + "…"
}

// buildPC construye el nodo «Este equipo».
func (t *topoWidget) buildPC(s vm.State) *fyne.Container {
	img := canvas.NewImageFromResource(PCResource)
	img.FillMode = canvas.ImageFillContain
	img.SetMinSize(fyne.NewSize(52, 52))
	title := text("Este equipo", colText, 16, true)
	n := len(s.Apps)
	sub := text(plural(n, "app en vpnway", "apps en vpnway"), colMuted, 11, false)
	body := container.New(columnLayout{gap: 4, center: true},
		container.NewCenter(img),
		container.NewCenter(title),
		container.NewCenter(sub),
	)
	return container.NewStack(
		nodeRect(mixColor(colSurface, colAccent2, 0.08), withAlpha(colAccent2, 0x77), 18),
		container.New(layout.NewCustomPaddedLayout(12, 12, 12, 12), container.NewCenter(body)),
	)
}

// buildExit construye un nodo de salida (VPN o Internet).
func (t *topoWidget) buildExit(title, sub, detail string, icon fyne.Resource, tone color.NRGBA, onTap func()) fyne.CanvasObject {
	img := canvas.NewImageFromResource(icon)
	img.FillMode = canvas.ImageFillContain
	img.SetMinSize(fyne.NewSize(40, 40))
	body := container.New(columnLayout{gap: 2, center: true},
		text(title, colText, 16, true),
		text(sub, tone, 12, true),
		text(detail, colMuted, 11, false),
	)
	content := container.NewStack(
		nodeRect(mixColor(colSurface, tone, 0.12), withAlpha(tone, 0x99), 16),
		container.New(layout.NewCustomPaddedLayout(12, 12, 12, 12),
			container.NewBorder(nil, nil, container.NewCenter(img), nil, body)),
	)
	return newTapCard(content, onTap)
}

// buildRow construye una fila-nodo de app.
func (t *topoWidget) buildRow(a vm.AppView, s vm.State, tone color.NRGBA) *appRow {
	var icon fyne.CanvasObject
	if a.IconPath != "" {
		img := canvas.NewImageFromFile(a.IconPath)
		img.FillMode = canvas.ImageFillContain
		img.SetMinSize(fyne.NewSize(38, 38))
		icon = img
	} else {
		img := canvas.NewImageFromResource(AppGlyphResource)
		img.FillMode = canvas.ImageFillContain
		img.SetMinSize(fyne.NewSize(38, 38))
		icon = img
	}
	name := widget.NewLabelWithStyle(a.App.Name, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	name.Truncation = fyne.TextTruncateEllipsis
	state := text("Cerrada", colMuted, 11, false)
	switch {
	case a.Running > 0:
		state.Text, state.Color = "● Activa · "+plural(a.Running, "proceso", "procesos"), tone
	case vm.NeedsCloseWarning(a):
		state.Text, state.Color = "⚠ Abierta fuera: ciérrala antes", colWarning
	}
	info := container.New(columnLayout{gap: 2, center: true}, name, state)

	open := widget.NewButtonWithIcon("Abrir", theme.MediaPlayIcon(), func() {
		if t.cb.launch != nil {
			t.cb.launch(a.App.ID)
		}
	})
	open.Importance = widget.MediumImportance
	actions := []fyne.CanvasObject{open}
	if vm.NeedsCloseWarning(a) {
		closeBtn := widget.NewButtonWithIcon("Cerrar", theme.MediaStopIcon(), func() {
			if t.cb.close != nil {
				t.cb.close(a)
			}
		})
		closeBtn.Importance = widget.WarningImportance
		actions = append(actions, closeBtn)
	}
	del := widget.NewButtonWithIcon("", theme.DeleteIcon(), func() {
		if t.cb.remove != nil {
			t.cb.remove(a.App)
		}
	})
	del.Importance = widget.LowImportance
	actions = append(actions, del)

	fill := mixColor(colSurface, tone, 0.05)
	stroke := colBorder
	if a.Running > 0 {
		stroke = withAlpha(tone, 0x99)
	}
	bg := nodeRect(fill, stroke, 12)
	content := container.NewStack(
		bg,
		container.New(layout.NewCustomPaddedLayout(6, 6, 12, 12),
			container.NewBorder(nil, nil,
				container.NewGridWrap(fyne.NewSize(44, 44), container.NewCenter(icon)),
				container.NewHBox(actions...),
				info)),
	)
	row := &appRow{
		content:   content,
		bg:        bg,
		fill:      fill,
		stroke:    stroke,
		hoverFill: mixColor(fill, tone, 0.16),
		hoverEdge: withAlpha(tone, 0xff),
	}
	row.onTap = func() {
		if t.cb.launch != nil {
			t.cb.launch(a.App.ID)
		}
	}
	row.ExtendBaseWidget(row)
	return row
}

// buildEmptyRow invita a añadir la primera app.
func (t *topoWidget) buildEmptyRow(tone color.NRGBA, direct bool) *appRow {
	plus := text("＋", tone, 30, false)
	plusBox := container.NewGridWrap(fyne.NewSize(44, 44), container.NewCenter(plus))
	title := widget.NewLabelWithStyle("Añade tu primera app", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	subText := "Pulsa aquí y elige qué app sale por la VPN"
	if direct {
		subText = "Pulsa aquí y elige qué app sale sin VPN"
	}
	sub := text(subText, colMuted, 11, false)
	info := container.New(columnLayout{gap: 2, center: true}, title, sub)
	fill := mixColor(colSurface, tone, 0.04)
	stroke := withAlpha(tone, 0x66)
	bg := nodeRect(fill, stroke, 12)
	bg.StrokeWidth = 2
	content := container.NewStack(
		bg,
		container.New(layout.NewCustomPaddedLayout(6, 6, 12, 12),
			container.NewBorder(nil, nil, plusBox, nil, info)),
	)
	row := &appRow{
		content:   content,
		bg:        bg,
		fill:      fill,
		stroke:    stroke,
		hoverFill: mixColor(colSurface, tone, 0.12),
		hoverEdge: withAlpha(tone, 0xdd),
	}
	row.onTap = func() {
		if t.cb.add != nil {
			t.cb.add()
		}
	}
	row.ExtendBaseWidget(row)
	return row
}

// buildRestRow muestra el tráfico que no pasa por vpnway.
func (t *topoWidget) buildRestRow(band int, tone color.NRGBA) *appRow {
	img := canvas.NewImageFromResource(PCResource)
	img.FillMode = canvas.ImageFillContain
	img.SetMinSize(fyne.NewSize(32, 32))
	iconBox := container.NewGridWrap(fyne.NewSize(40, 40), container.NewCenter(img))

	title := widget.NewLabelWithStyle("Resto del equipo", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	sub := text("Navegación, sistema y apps fuera de vpnway", colMuted, 11, false)
	info := container.New(columnLayout{gap: 2, center: true}, title, sub)

	label := "sin VPN"
	if band == 0 {
		label = "por VPN"
	}
	tag := container.NewCenter(pill(label, tone))

	bg := nodeRect(mixColor(colSurface, tone, 0.02), withAlpha(tone, 0x33), 12)
	content := container.NewStack(
		bg,
		container.New(layout.NewCustomPaddedLayout(6, 6, 12, 12),
			container.NewBorder(nil, nil, iconBox, tag, info)),
	)
	row := &appRow{
		content:    content,
		bg:         bg,
		fill:       mixColor(colSurface, tone, 0.02),
		stroke:     withAlpha(tone, 0x33),
		hoverFill:  mixColor(colSurface, tone, 0.02),
		hoverEdge:  withAlpha(tone, 0x33),
		cursorOnly: true,
	}
	row.ExtendBaseWidget(row)
	return row
}
