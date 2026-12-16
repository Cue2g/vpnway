// Package vm es la lógica de la ventana de vpnway, separada de Fyne para
// poder probarla sin pantalla.
package vm

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"vpnway/internal/cli"
	"vpnway/internal/config"
	"vpnway/internal/desktop"
	"vpnway/internal/launcher"
	"vpnway/internal/nsproc"
	"vpnway/internal/status"
)

// Tone es el color semántico de un estado.
type Tone string

const (
	ToneGood    Tone = "good"    // verde: todo según lo previsto
	ToneDirect  Tone = "direct"  // ámbar: salida directa a propósito
	ToneDanger  Tone = "danger"  // rojo: bloqueado / caído
	ToneWarning Tone = "warning" // amarillo: funcionando pero sin protección
	ToneOff     Tone = "off"     // gris: servicio apagado
)

// AppView es una tarjeta de app en la ventana.
type AppView struct {
	App      config.App
	Running  int // procesos dentro de vpnway
	Outside  int // procesos del mismo programa fuera de vpnway
	IconPath string
}

// State es todo lo que la ventana pinta.
type State struct {
	Alive    bool
	Status   status.Status
	Route    status.RouteKind
	Tone     Tone
	Title    string
	Subtitle string
	Badge    string // texto de la etiqueta de las apps ("VPN" o "DIRECTO")
	Mode     config.Mode
	Config   config.Config
	Apps     []AppView
	Others   []string // programas en vpnway que no son apps guardadas
	Err      string
}

// VM agrupa el entorno de la CLI (reutiliza toda su lógica).
type VM struct {
	E *cli.Env
}

// Headline devuelve título, subtítulo y tono para un estado.
func Headline(alive bool, st status.Status) (string, string, Tone) {
	if !alive {
		return "SERVICIO APAGADO", "Pulsa «Encender» para arrancarlo", ToneOff
	}
	switch st.Route() {
	case status.RouteVPN:
		name := st.Info.VPNName
		if name == "" {
			name = "VPN conectada"
		}
		sub := "VPN «" + name + "»"
		if st.Info.VPNDev != "" {
			sub += " · " + st.Info.VPNDev
		}
		return "APPS PROTEGIDAS", sub, ToneGood
	case status.RouteDirect:
		sub := "Salida directa"
		if st.Info.LANDev != "" {
			sub += " · " + st.Info.LANDev
		}
		return "APPS EN DIRECTO", sub, ToneDirect
	case status.RouteBlocked:
		return "APPS BLOQUEADAS", "Sin salida para las apps elegidas", ToneDanger
	case status.RouteDefault:
		return "SIN PROTECCIÓN", "Usando la otra conexión", ToneWarning
	}
	return "ERROR", st.Describe(), ToneDanger
}

// BadgeFor es la etiqueta que llevan las apps de vpnway según el modo.
func BadgeFor(m config.Mode) string {
	if m == config.ModeDirectExcept {
		return "DIRECTO"
	}
	return "VPN"
}

// SectionTitle es el título de la lista de apps según el modo.
func SectionTitle(m config.Mode) string {
	if m == config.ModeDirectExcept {
		return "Apps sin VPN"
	}
	return "Apps por VPN"
}

// State lee todo el estado (hace E/S: llamar fuera del hilo de la UI).
func (v *VM) State() State {
	var s State
	st, err := status.Read(v.E.StatusPath)
	s.Alive = err == nil && st.Alive(v.E.Now(), cli.AliveWindow)
	s.Status = st
	s.Route = st.Route()
	cfg, cerr := config.Load(v.E.ConfigPath)
	if cerr != nil {
		s.Err = cerr.Error()
		cfg = config.Default()
	}
	if s.Alive {
		s.Mode = st.Mode
	} else {
		s.Mode = cfg.Mode
	}
	s.Config = cfg
	s.Title, s.Subtitle, s.Tone = Headline(s.Alive, st)
	s.Badge = BadgeFor(s.Mode)

	apps, aerr := config.LoadApps(v.E.AppsPath)
	if aerr != nil {
		s.Err = aerr.Error()
	}
	var procs []nsproc.Proc
	var ino uint64
	if v.E.NSInode != nil && v.E.Procs != nil {
		if i, err := v.E.NSInode(); err == nil {
			ino = i
			procs, _ = v.E.Procs()
		}
	}
	inside := nsproc.InNamespace(procs, ino)
	if ino == 0 {
		inside = nil
	}
	counted := map[int]bool{}
	for _, app := range apps.Apps {
		av := AppView{App: app, IconPath: desktop.ResolveIcon(app.Icon, v.E.DataDirs)}
		argv, _ := desktop.SplitExec(app.Exec)
		bases := programBases(argv)
		for _, p := range inside {
			if procMatches(p, bases) {
				av.Running++
				counted[p.PID] = true
			}
		}
		if len(bases) > 0 && ino != 0 {
			for _, p := range procs {
				if p.NetNS != ino && procMatches(p, bases) {
					av.Outside++
				}
			}
		}
		s.Apps = append(s.Apps, av)
	}
	others := map[string]bool{}
	for _, p := range inside {
		if !counted[p.PID] {
			others[p.Base()] = true
		}
	}
	for o := range others {
		s.Others = append(s.Others, o)
	}
	sort.Strings(s.Others)
	return s
}

// programBases devuelve los nombres de programa que identifican a una app:
// el ejecutable y, para lanzadores tipo /usr/bin/brave-browser-stable, el
// binario real (brave). Así se cuentan bien los procesos.
func programBases(argv []string) map[string]bool {
	m := map[string]bool{}
	if len(argv) == 0 {
		return m
	}
	b := argv[0]
	if i := strings.LastIndexByte(b, '/'); i >= 0 {
		b = b[i+1:]
	}
	m[b] = true
	for _, alias := range aliases[b] {
		m[alias] = true
	}
	return m
}

// aliases relaciona lanzadores con el binario que realmente corre.
var aliases = map[string][]string{
	"brave-browser":        {"brave"},
	"brave-browser-stable": {"brave"},
	"google-chrome":        {"chrome"},
	"google-chrome-stable": {"chrome"},
	"chromium-browser":     {"chromium"},
	"microsoft-edge":       {"msedge"},
	"code":                 {"code"},
	"spotify":              {"spotify"},
	"discord":              {"Discord"},
	// Lanzadores que son scripts que hacen «exec python3 -m <módulo>»: el
	// proceso real se llama python3 y se reconoce por el módulo.
	"faugus-launcher": {"faugus"},
}

// interpreters son los ejecutables que pueden correr una app como módulo (-m).
var interpreters = []string{"python", "python3"}

func isInterpreter(base string) bool {
	for _, i := range interpreters {
		if base == i || strings.HasPrefix(base, i+".") {
			return true
		}
	}
	return false
}

// procMatches indica si un proceso pertenece a la app identificada por bases.
func procMatches(p nsproc.Proc, bases map[string]bool) bool {
	return bases[p.Base()] || cmdlineMatches(p, bases)
}

// cmdlineMatches reconoce scripts lanzadores (p. ej. "/bin/bash /usr/bin/brave-browser-stable")
// y apps Python lanzadas como módulo (p. ej. "/usr/bin/python3 -m faugus.tray_only").
func cmdlineMatches(p nsproc.Proc, bases map[string]bool) bool {
	if len(p.Cmdline) >= 3 && p.Cmdline[1] == "-m" && isInterpreter(filepath.Base(p.Cmdline[0])) {
		mod, _, _ := strings.Cut(p.Cmdline[2], ".")
		if bases[mod] {
			return true
		}
	}
	for i, c := range p.Cmdline {
		if i > 1 {
			break
		}
		if j := strings.LastIndexByte(c, '/'); j >= 0 {
			c = c[j+1:]
		}
		if bases[c] {
			return true
		}
	}
	return false
}

// Installed devuelve las apps instaladas que aún no están en la lista, filtradas.
func (v *VM) Installed(filter string) []desktop.Entry {
	apps, _ := config.LoadApps(v.E.AppsPath)
	have := map[string]bool{}
	for _, a := range apps.Apps {
		have[a.ID] = true
		if a.Desktop != "" {
			have[a.Desktop] = true
		}
	}
	filter = strings.ToLower(strings.TrimSpace(filter))
	var out []desktop.Entry
	for _, e := range desktop.Scan(v.E.DataDirs, v.E.Getenv("LANG")) {
		if have[config.Slug(e.ID)] || have[e.Path] {
			continue
		}
		if filter != "" && !strings.Contains(strings.ToLower(e.Name+" "+e.ID+" "+e.Comment), filter) {
			continue
		}
		out = append(out, e)
	}
	return out
}

// Add añade una app instalada (con lanzador en el menú).
func (v *VM) Add(e desktop.Entry) (config.App, error) {
	app, err := e.ToApp()
	if err != nil {
		return config.App{}, err
	}
	app, _, err = v.E.AddApp(app, true)
	return app, err
}

// AddCommand añade un comando escrito a mano.
func (v *VM) AddCommand(name, cmdline string) (config.App, error) {
	argv, err := desktop.SplitExec(cmdline)
	if err != nil {
		return config.App{}, err
	}
	if len(argv) == 0 {
		return config.App{}, errors.New("escribe un comando")
	}
	app := config.App{Name: strings.TrimSpace(name), Exec: desktop.JoinExec(argv), Isolate: true}
	if app.Name != "" {
		app.ID = config.Slug(app.Name)
	}
	app, _, err = v.E.AddApp(app, true)
	return app, err
}

// Remove quita una app.
func (v *VM) Remove(id string) error {
	_, err := v.E.RemoveApp(id)
	return err
}

// Launch abre una app guardada dentro de vpnway (sin esperar).
func (v *VM) Launch(id string) error {
	apps, err := config.LoadApps(v.E.AppsPath)
	if err != nil {
		return err
	}
	app, ok := apps.Find(id)
	if !ok {
		return fmt.Errorf("no existe la app %q", id)
	}
	if err := v.E.CheckReady(); err != nil {
		return err
	}
	argv, err := desktop.SplitExec(app.Exec)
	if err != nil {
		return err
	}
	p, err := v.E.PrepareApp(argv, app.Isolate)
	if err != nil {
		return err
	}
	_, err = v.E.Launch(p, true)
	return err
}

// NeedsCloseWarning indica si conviene avisar de que la app ya está abierta fuera.
func NeedsCloseWarning(a AppView) bool {
	if a.Outside == 0 || a.Running > 0 {
		return false
	}
	argv, _ := desktop.SplitExec(a.App.Exec)
	return len(argv) == 0 || !a.App.Isolate || launcher.Kind(argv[0]) == launcher.NotBrowser
}

// OutsidePIDs devuelve los procesos de una app guardada que están abiertos
// fuera del namespace de vpnway.
func (v *VM) OutsidePIDs(id string) ([]int, error) {
	apps, err := config.LoadApps(v.E.AppsPath)
	if err != nil {
		return nil, err
	}
	app, ok := apps.Find(id)
	if !ok {
		return nil, fmt.Errorf("no existe la app %q", id)
	}
	if v.E.NSInode == nil || v.E.Procs == nil {
		return nil, errors.New("no se pueden listar los procesos")
	}
	ino, err := v.E.NSInode()
	if err != nil {
		return nil, err
	}
	procs, err := v.E.Procs()
	if err != nil {
		return nil, err
	}
	argv, err := desktop.SplitExec(app.Exec)
	if err != nil {
		return nil, err
	}
	bases := programBases(argv)
	if len(bases) == 0 {
		return nil, nil
	}
	seen := map[int]bool{}
	var pids []int
	for _, p := range procs {
		if p.NetNS == ino || seen[p.PID] {
			continue
		}
		if procMatches(p, bases) {
			seen[p.PID] = true
			pids = append(pids, p.PID)
		}
	}
	return pids, nil
}

// CloseOutside cierra (SIGTERM) los procesos de la app que están abiertos
// fuera de vpnway. Devuelve cuántos procesos se cerraron.
func (v *VM) CloseOutside(id string) (int, error) {
	pids, err := v.OutsidePIDs(id)
	if err != nil {
		return 0, err
	}
	kill := v.E.Kill
	if kill == nil {
		kill = func(pid int) error { return syscall.Kill(pid, syscall.SIGTERM) }
	}
	closed := 0
	var firstErr error
	for _, pid := range pids {
		if err := kill(pid); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		closed++
	}
	return closed, firstErr
}

// Tiempos del cierre de lo que corre dentro de vpnway (variables para tests).
var (
	closeGrace = 5 * time.Second        // margen para terminar tras SIGTERM
	closeForce = 2 * time.Second        // margen para desaparecer tras SIGKILL
	closePoll  = 100 * time.Millisecond // cada cuánto se vuelve a mirar
)

// Inside lista los procesos que corren ahora mismo dentro del namespace de
// vpnway, sin contar esta ventana. Sin namespace no hay nada que listar.
func (v *VM) Inside() ([]nsproc.Proc, error) {
	if v.E.NSInode == nil || v.E.Procs == nil {
		return nil, nil
	}
	ino, err := v.E.NSInode()
	if err != nil || ino == 0 {
		return nil, nil
	}
	procs, err := v.E.Procs()
	if err != nil {
		return nil, err
	}
	var out []nsproc.Proc
	for _, p := range nsproc.InNamespace(procs, ino) {
		if p.PID != os.Getpid() {
			out = append(out, p)
		}
	}
	return out, nil
}

// ProcNames resume procesos por programa, en orden: "brave (12)", "curl (1)".
func ProcNames(ps []nsproc.Proc) []string {
	var names []string
	for n, c := range nsproc.Group(ps) {
		names = append(names, fmt.Sprintf("%s (%d)", n, c))
	}
	sort.Strings(names)
	return names
}

// CloseInside cierra todo lo que corre dentro de vpnway: primero SIGTERM y, a
// lo que siga vivo pasado el margen, SIGKILL. Espera a que termine (no llamar
// en el hilo de la UI). Relee la lista en cada vuelta para alcanzar también a
// los procesos nuevos y no señalar nunca un PID que ya no esté dentro.
func (v *VM) CloseInside() error {
	term, force := v.E.Kill, v.E.ForceKill
	if term == nil {
		term = func(pid int) error { return syscall.Kill(pid, syscall.SIGTERM) }
	}
	if force == nil {
		force = func(pid int) error { return syscall.Kill(pid, syscall.SIGKILL) }
	}
	asked := map[int]bool{}
	start := time.Now()
	for {
		ps, err := v.Inside()
		if err != nil {
			return err
		}
		if len(ps) == 0 {
			return nil
		}
		elapsed := time.Since(start)
		if elapsed >= closeGrace+closeForce {
			return fmt.Errorf("siguen abiertos: %s", strings.Join(ProcNames(ps), ", "))
		}
		for _, p := range ps {
			// Los errores se ignoran: si el proceso sigue ahí, lo dirá la
			// siguiente lectura.
			if elapsed >= closeGrace {
				_ = force(p.PID)
			} else if !asked[p.PID] {
				asked[p.PID] = true
				_ = term(p.PID)
			}
		}
		time.Sleep(closePoll)
	}
}

func (v *VM) elevate(args ...string) error {
	code, err := v.E.Elevate(args)
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("operación cancelada o fallida (código %d)", code)
	}
	return nil
}

// SetMode cambia el modo (pide contraseña de administrador).
func (v *VM) SetMode(m config.Mode) error { return v.elevate("mode", string(m)) }

// SetKillSwitch activa o desactiva el kill switch.
func (v *VM) SetKillSwitch(on bool) error { return v.elevate("set", "kill-switch", onOff(on)) }

// SetLAN activa o desactiva el acceso a la red local.
func (v *VM) SetLAN(on bool) error { return v.elevate("set", "lan", onOff(on)) }

// StartService arranca el servicio.
func (v *VM) StartService() error { return v.elevate("apply") }

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

// IPs consulta la IP pública fuera y dentro de vpnway.
func (v *VM) IPs() (outside, inside string) {
	outside, err := v.E.PublicIP()
	if err != nil {
		outside = "sin conexión"
	}
	if err := v.E.CheckReady(); err != nil {
		return outside, "servicio apagado"
	}
	p, err := v.E.PrepareApp([]string{v.E.Self, "ip"}, false)
	if err != nil {
		return outside, "error"
	}
	out, err := v.E.Capture(p)
	inside = strings.TrimSpace(out)
	if err != nil || inside == "" {
		inside = "bloqueada"
	}
	return outside, inside
}
