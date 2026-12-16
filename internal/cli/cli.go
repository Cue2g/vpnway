// Package cli implementa los subcomandos de `vpnway`.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"vpnway/internal/config"
	"vpnway/internal/desktop"
	"vpnway/internal/launcher"
	"vpnway/internal/nsproc"
	"vpnway/internal/status"
)

// Env reúne todo lo que la CLI necesita del sistema (inyectable en tests).
type Env struct {
	Stdout, Stderr io.Writer
	Version        string
	Getenv         func(string) string
	Environ        func() []string
	Getuid         func() int
	Getwd          func() (string, error)
	Now            func() time.Time

	ConfigPath string
	StatusPath string
	AppsPath   string
	// AppsDir es donde se escriben los lanzadores (~/.local/share/applications).
	AppsDir  string
	DataDirs []string
	Home     string
	DataHome string
	Self     string // ruta del binario vpnway
	SnapFF   bool

	Launcher launcher.Options
	// Launch ejecuta un lanzamiento preparado y devuelve su código de salida.
	Launch func(p launcher.Prepared, detach bool) (int, error)
	// Capture ejecuta un lanzamiento y devuelve su salida estándar.
	Capture func(p launcher.Prepared) (string, error)
	// Elevate vuelve a ejecutar vpnway con pkexec con esos argumentos.
	Elevate func(args []string) (int, error)
	// Systemctl ejecuta systemctl (como root).
	Systemctl func(args ...string) error
	// LookPath comprueba si existe un programa.
	LookPath   func(string) (string, error)
	FileExists func(string) bool

	PublicIP func() (string, error)
	NSInode  func() (uint64, error)
	Procs    func() ([]nsproc.Proc, error)
	// Kill envía SIGTERM a un proceso del usuario.
	Kill func(pid int) error
	// ForceKill envía SIGKILL a un proceso del usuario que ignoró SIGTERM.
	ForceKill func(pid int) error

	Daemon   func(ctx context.Context) error
	Teardown func() error
	GUI      func() error
}

// AliveWindow es cuánto puede tardar el servicio en refrescar su estado.
const AliveWindow = 15 * time.Second

func (e *Env) out(f string, a ...any) { fmt.Fprintf(e.Stdout, f, a...) }
func (e *Env) errf(f string, a ...any) int {
	fmt.Fprintf(e.Stderr, "vpnway: "+f+"\n", a...)
	return 1
}

const usage = `vpnway — elige qué aplicaciones salen por la VPN

Uso:
  vpnway gui                         abre la ventana
  vpnway status [--json]             estado del servicio y apps activas
  vpnway run [--no-isolate] -- CMD   lanza CMD a través de vpnway
  vpnway run --app ID                lanza una app guardada
  vpnway apps                        lista tus apps guardadas
  vpnway installed                   lista las apps instaladas que se pueden añadir
  vpnway add --desktop ID            añade una app instalada (crea lanzador en el menú)
  vpnway add [--name N] -- CMD       añade un comando
  vpnway remove ID                   quita una app y su lanzador
  vpnway mode [vpn-only|direct-except]   muestra o cambia el modo
  vpnway set kill-switch|lan on|off  ajustes del servicio
  vpnway vpn [NOMBRE|auto]           elige qué conexión VPN usar
  vpnway ip                          IP pública de este proceso
  vpnway check                       compara tu IP directa y la de vpnway
  vpnway doctor                      comprueba la instalación
  vpnway apply | off                 reinicia / detiene el servicio
  vpnway version

Modos:
  vpn-only       todo sale directo; SOLO las apps de vpnway van por la VPN
  direct-except  todo va por la VPN; las apps de vpnway salen directo
`

// Main ejecuta la CLI y devuelve el código de salida.
func Main(args []string, e *Env) int {
	if len(args) == 0 {
		e.out("%s", usage)
		return 0
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "help", "-h", "--help":
		e.out("%s", usage)
		return 0
	case "version", "--version":
		e.out("vpnway %s\n", e.Version)
		return 0
	case "status":
		return e.cmdStatus(rest)
	case "mode":
		return e.cmdMode(rest)
	case "set":
		return e.cmdSet(rest)
	case "vpn":
		return e.cmdVPN(rest)
	case "apps", "list":
		return e.cmdApps()
	case "installed":
		return e.cmdInstalled()
	case "add":
		return e.cmdAdd(rest)
	case "remove", "rm":
		return e.cmdRemove(rest)
	case "run":
		return e.cmdRun(rest)
	case "ip":
		return e.cmdIP()
	case "check":
		return e.cmdCheck()
	case "doctor":
		return e.cmdDoctor()
	case "apply":
		return e.asRoot(args, func() int { return e.systemctl("restart", "vpnway.service") })
	case "off":
		return e.asRoot(args, func() int { return e.systemctl("stop", "vpnway.service") })
	case "daemon":
		if e.Getuid() != 0 {
			return e.errf("el servicio necesita root (lo arranca systemd)")
		}
		if err := e.Daemon(context.Background()); err != nil {
			return e.errf("%v", err)
		}
		return 0
	case "teardown":
		if e.Getuid() != 0 {
			return e.errf("teardown necesita root")
		}
		if err := e.Teardown(); err != nil {
			return e.errf("%v", err)
		}
		return 0
	case "gui":
		if err := e.GUI(); err != nil {
			return e.errf("%v", err)
		}
		return 0
	}
	return e.errf("comando desconocido %q (prueba `vpnway help`)", cmd)
}

func (e *Env) systemctl(args ...string) int {
	if err := e.Systemctl(args...); err != nil {
		return e.errf("%v", err)
	}
	return 0
}

// asRoot ejecuta fn si ya somos root; si no, se relanza con pkexec.
func (e *Env) asRoot(args []string, fn func() int) int {
	if e.Getuid() == 0 {
		return fn()
	}
	code, err := e.Elevate(args)
	if err != nil {
		return e.errf("no se pudo obtener permisos de administrador: %v", err)
	}
	return code
}

func (e *Env) readStatus() (status.Status, bool) {
	st, err := status.Read(e.StatusPath)
	if err != nil {
		return st, false
	}
	return st, st.Alive(e.Now(), AliveWindow)
}

func (e *Env) cmdStatus(args []string) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	asJSON := fs.Bool("json", false, "salida JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	st, alive := e.readStatus()
	procs := e.managedProcs()
	if *asJSON {
		b, _ := json.MarshalIndent(map[string]any{"alive": alive, "status": st, "processes": procs}, "", "  ")
		e.out("%s\n", b)
		return 0
	}
	if !alive {
		e.out("● vpnway: servicio APAGADO\n  Arráncalo con: sudo systemctl start vpnway\n")
		return 3
	}
	icon := map[status.RouteKind]string{status.RouteVPN: "🛡", status.RouteDirect: "↗", status.RouteBlocked: "⛔", status.RouteDefault: "⚠"}[st.Route()]
	e.out("● vpnway %s  modo: %s\n", st.Version, st.Mode)
	e.out("  %s %s\n", icon, st.Describe())
	vpn := "desconectada"
	if st.Info.VPNUp {
		vpn = fmt.Sprintf("%s (%s)", st.Info.VPNName, st.Info.VPNDev)
	}
	e.out("  VPN: %s   LAN: %s vía %s\n", vpn, st.Info.LANDev, st.Info.LANGateway)
	e.out("  Kill switch: %s   Acceso LAN: %s   Consultas DNS: %d\n", onOff(st.KillSwitch), onOff(st.AllowLAN), st.DNSQueries)
	if st.Error != "" {
		e.out("  ⚠ %s\n", st.Error)
	}
	groups := nsproc.Group(procs)
	if len(groups) == 0 {
		e.out("  Apps en vpnway: ninguna\n")
	} else {
		names := make([]string, 0, len(groups))
		for n, c := range groups {
			names = append(names, fmt.Sprintf("%s (%d)", n, c))
		}
		sort.Strings(names)
		e.out("  Apps en vpnway: %s\n", strings.Join(names, ", "))
	}
	return 0
}

func onOff(b bool) string {
	if b {
		return "sí"
	}
	return "no"
}

// managedProcs lista los procesos del usuario que viven en el namespace.
func (e *Env) managedProcs() []nsproc.Proc {
	if e.NSInode == nil || e.Procs == nil {
		return nil
	}
	ino, err := e.NSInode()
	if err != nil {
		return nil
	}
	ps, err := e.Procs()
	if err != nil {
		return nil
	}
	return nsproc.InNamespace(ps, ino)
}

func (e *Env) loadConfig() (config.Config, int) {
	c, err := config.Load(e.ConfigPath)
	if err != nil {
		return c, e.errf("%v", err)
	}
	return c, 0
}

// saveConfig guarda (como root) y avisa al servicio.
func (e *Env) saveConfig(c config.Config) int {
	if err := config.Save(e.ConfigPath, c); err != nil {
		return e.errf("%v", err)
	}
	e.Systemctl("reload", "vpnway.service") // si no está en marcha da igual
	return 0
}

func (e *Env) cmdMode(args []string) int {
	c, code := e.loadConfig()
	if code != 0 {
		return code
	}
	if len(args) == 0 {
		e.out("%s — %s\n", c.Mode, c.Mode.Describe())
		return 0
	}
	m, err := config.ParseMode(args[0])
	if err != nil {
		return e.errf("%v", err)
	}
	return e.asRoot(append([]string{"mode"}, args...), func() int {
		c.Mode = m
		if code := e.saveConfig(c); code != 0 {
			return code
		}
		e.out("Modo cambiado a %s: %s\n", m, m.Describe())
		return 0
	})
}

func parseOnOff(s string) (bool, error) {
	switch strings.ToLower(s) {
	case "on", "si", "sí", "yes", "true", "1":
		return true, nil
	case "off", "no", "false", "0":
		return false, nil
	}
	return false, fmt.Errorf("valor %q: usa on u off", s)
}

func (e *Env) cmdSet(args []string) int {
	if len(args) != 2 {
		return e.errf("uso: vpnway set kill-switch|lan on|off")
	}
	v, err := parseOnOff(args[1])
	if err != nil {
		return e.errf("%v", err)
	}
	if args[0] != "kill-switch" && args[0] != "lan" {
		return e.errf("ajuste desconocido %q", args[0])
	}
	c, code := e.loadConfig()
	if code != 0 {
		return code
	}
	return e.asRoot(append([]string{"set"}, args...), func() int {
		if args[0] == "kill-switch" {
			c.KillSwitch = v
		} else {
			c.AllowLAN = v
		}
		if code := e.saveConfig(c); code != 0 {
			return code
		}
		e.out("%s = %s\n", args[0], onOff(v))
		return 0
	})
}

func (e *Env) cmdVPN(args []string) int {
	c, code := e.loadConfig()
	if code != 0 {
		return code
	}
	if len(args) == 0 {
		if c.VPN == "" {
			e.out("auto (la VPN activa)\n")
		} else {
			e.out("%s\n", c.VPN)
		}
		return 0
	}
	return e.asRoot(append([]string{"vpn"}, args...), func() int {
		c.VPN = strings.Join(args, " ")
		if c.VPN == "auto" {
			c.VPN = ""
		}
		return e.saveConfig(c)
	})
}

func (e *Env) loadApps() (config.Apps, int) {
	a, err := config.LoadApps(e.AppsPath)
	if err != nil {
		return a, e.errf("%v", err)
	}
	return a, 0
}

func (e *Env) cmdApps() int {
	a, code := e.loadApps()
	if code != 0 {
		return code
	}
	if len(a.Apps) == 0 {
		e.out("No tienes apps guardadas. Añade una con `vpnway add --desktop ID` (mira `vpnway installed`).\n")
		return 0
	}
	for _, app := range a.Apps {
		e.out("%-20s %-24s %s\n", app.ID, app.Name, app.Exec)
	}
	return 0
}

func (e *Env) cmdInstalled() int {
	for _, en := range desktop.Scan(e.DataDirs, e.Getenv("LANG")) {
		e.out("%-40s %s\n", en.ID, en.Name)
	}
	return 0
}

func (e *Env) cmdAdd(args []string) int {
	fs := flag.NewFlagSet("add", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	name := fs.String("name", "", "nombre visible")
	desk := fs.String("desktop", "", "ID del .desktop instalado (ver `vpnway installed`)")
	noIso := fs.Bool("no-isolate", false, "no usar perfil separado en navegadores")
	noLauncher := fs.Bool("no-launcher", false, "no crear lanzador en el menú")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	var app config.App
	switch {
	case *desk != "":
		found, ok := e.FindInstalled(*desk)
		if !ok {
			return e.errf("no encuentro la app instalada %q (mira `vpnway installed`)", *desk)
		}
		var err error
		if app, err = found.ToApp(); err != nil {
			return e.errf("%v", err)
		}
	case fs.NArg() > 0:
		app = config.App{Exec: desktop.JoinExec(fs.Args()), Isolate: true}
	default:
		return e.errf("uso: vpnway add --desktop ID  |  vpnway add [--name N] -- comando")
	}
	if *name != "" {
		app.Name = *name
		if *desk == "" {
			app.ID = config.Slug(*name)
		}
	}
	if *noIso {
		app.Isolate = false
	}
	app, launcherPath, err := e.AddApp(app, !*noLauncher)
	if app.ID != "" {
		e.out("Añadida «%s» (id %s)\n", app.Name, app.ID)
	}
	if err != nil {
		return e.errf("%v", err)
	}
	if launcherPath != "" {
		e.out("Lanzador creado en el menú: %s\n", launcherPath)
	}
	return 0
}

// FindInstalled busca una app instalada por su ID de .desktop.
func (e *Env) FindInstalled(id string) (desktop.Entry, bool) {
	id = strings.TrimSuffix(id, ".desktop")
	for _, en := range desktop.Scan(e.DataDirs, e.Getenv("LANG")) {
		if en.ID == id {
			return en, true
		}
	}
	return desktop.Entry{}, false
}

// AddApp guarda una app y, si se pide, crea su lanzador en el menú.
func (e *Env) AddApp(app config.App, withLauncher bool) (config.App, string, error) {
	a, err := config.LoadApps(e.AppsPath)
	if err != nil {
		return config.App{}, "", err
	}
	if app, err = a.Add(app); err != nil {
		return config.App{}, "", err
	}
	if err := config.SaveApps(e.AppsPath, a); err != nil {
		return config.App{}, "", err
	}
	if !withLauncher {
		return app, "", nil
	}
	p, err := desktop.WriteLauncher(e.AppsDir, app, e.Self, "vía vpnway")
	if err != nil {
		return app, "", fmt.Errorf("no se pudo crear el lanzador: %w", err)
	}
	return app, p, nil
}

// RemoveApp quita una app guardada y su lanzador.
func (e *Env) RemoveApp(idOrName string) (config.App, error) {
	a, err := config.LoadApps(e.AppsPath)
	if err != nil {
		return config.App{}, err
	}
	app, ok := a.Find(idOrName)
	if !ok {
		return config.App{}, fmt.Errorf("no tienes ninguna app %q", idOrName)
	}
	a.Remove(app.ID)
	if err := config.SaveApps(e.AppsPath, a); err != nil {
		return app, err
	}
	return app, desktop.RemoveLauncher(e.AppsDir, app.ID)
}

func (e *Env) cmdRemove(args []string) int {
	if len(args) != 1 {
		return e.errf("uso: vpnway remove ID")
	}
	app, err := e.RemoveApp(args[0])
	if err != nil {
		return e.errf("%v", err)
	}
	e.out("Quitada «%s»\n", app.Name)
	return 0
}

// PrepareApp construye el lanzamiento de una app guardada o de un comando.
func (e *Env) PrepareApp(argv []string, isolate bool) (launcher.Prepared, error) {
	cwd, err := e.Getwd()
	if err != nil {
		cwd = e.Home
	}
	return launcher.Prepare(e.Launcher, argv, isolate, e.Environ(), cwd, e.Home, e.DataHome, e.SnapFF)
}

// CheckReady comprueba que el servicio está listo para lanzar apps.
func (e *Env) CheckReady() error {
	st, alive := e.readStatus()
	if !alive {
		return errors.New("el servicio vpnway no está en marcha (sudo systemctl start vpnway)")
	}
	if !st.Applied {
		return fmt.Errorf("el servicio no pudo aplicar las reglas: %s", st.Error)
	}
	return nil
}

func (e *Env) cmdRun(args []string) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	appID := fs.String("app", "", "ID de una app guardada")
	noIso := fs.Bool("no-isolate", false, "no usar perfil separado en navegadores")
	detach := fs.Bool("detach", false, "no esperar a que termine")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	argv := fs.Args()
	isolate := !*noIso
	if *appID != "" {
		a, code := e.loadApps()
		if code != 0 {
			return code
		}
		app, ok := a.Find(*appID)
		if !ok {
			return e.errf("no tienes ninguna app %q", *appID)
		}
		var err error
		if argv, err = desktop.SplitExec(app.Exec); err != nil {
			return e.errf("%v", err)
		}
		argv = append(argv, fs.Args()...)
		isolate = app.Isolate && !*noIso
	}
	if len(argv) == 0 {
		return e.errf("uso: vpnway run -- comando [args]  |  vpnway run --app ID")
	}
	if err := e.CheckReady(); err != nil {
		return e.errf("%v", err)
	}
	if launcher.Kind(argv[0]) == launcher.NotBrowser || !isolate {
		e.warnOutside(argv[0])
	}
	p, err := e.PrepareApp(argv, isolate)
	if err != nil {
		return e.errf("%v", err)
	}
	code, err := e.Launch(p, *detach)
	if err != nil {
		return e.errf("no se pudo lanzar: %v", err)
	}
	return code
}

// OutsideInstances cuenta procesos de ese programa que ya corren fuera de vpnway.
func (e *Env) OutsideInstances(argv0 string) int {
	if e.NSInode == nil || e.Procs == nil {
		return 0
	}
	ino, err := e.NSInode()
	if err != nil {
		return 0
	}
	ps, err := e.Procs()
	if err != nil {
		return 0
	}
	base := argv0
	if i := strings.LastIndexByte(base, '/'); i >= 0 {
		base = base[i+1:]
	}
	return len(nsproc.OutsideByBase(ps, ino, base))
}

func (e *Env) warnOutside(argv0 string) {
	if n := e.OutsideInstances(argv0); n > 0 {
		fmt.Fprintf(e.Stderr, "vpnway: aviso: %s ya está abierto fuera de vpnway (%d procesos). "+
			"Muchas apps reutilizan la instancia abierta; ciérrala antes para que la nueva salga por vpnway.\n", argv0, n)
	}
}

func (e *Env) cmdIP() int {
	ip, err := e.PublicIP()
	if err != nil {
		return e.errf("no se pudo obtener la IP pública: %v", err)
	}
	e.out("%s\n", ip)
	return 0
}

func (e *Env) cmdCheck() int {
	direct, err := e.PublicIP()
	if err != nil {
		direct = "error: " + err.Error()
	}
	e.out("Fuera de vpnway: %s\n", direct)
	if err := e.CheckReady(); err != nil {
		return e.errf("%v", err)
	}
	p, err := e.PrepareApp([]string{e.Self, "ip"}, false)
	if err != nil {
		return e.errf("%v", err)
	}
	out, err := e.Capture(p)
	inside := strings.TrimSpace(out)
	if err != nil {
		inside = "sin conexión (" + err.Error() + ")"
	}
	e.out("Dentro de vpnway: %s\n", inside)
	if inside == direct {
		e.out("⚠ Ambas IP coinciden: revisa `vpnway status`.\n")
	}
	return 0
}

func (e *Env) cmdDoctor() int {
	bad := 0
	check := func(ok bool, okMsg, badMsg string) {
		if ok {
			e.out("  ✔ %s\n", okMsg)
		} else {
			bad++
			e.out("  ✘ %s\n", badMsg)
		}
	}
	for _, bin := range []string{"ip", "nft", "nmcli", "pkexec", "systemctl"} {
		_, err := e.LookPath(bin)
		check(err == nil, bin+" disponible", bin+" no encontrado")
	}
	helper := e.Launcher.Helper
	if helper == "" {
		helper = launcher.HelperPath
	}
	check(e.FileExists(helper), "helper instalado ("+helper+")", "falta el helper "+helper)
	check(e.FileExists("/usr/share/polkit-1/actions/org.vpnway.policy"), "política polkit instalada", "falta la política polkit")
	st, alive := e.readStatus()
	check(alive, "servicio en marcha", "servicio apagado: sudo systemctl enable --now vpnway")
	if alive {
		check(st.Applied, "reglas aplicadas", "reglas sin aplicar: "+st.Error)
		check(st.Info.VPNUp, "VPN detectada: "+st.Info.VPNName, "no hay VPN conectada")
		check(st.Info.LANGateway != "", "salida directa por "+st.Info.LANDev, "no se detecta la salida directa (LAN)")
	}
	if bad > 0 {
		e.out("%d problema(s) encontrados\n", bad)
		return 1
	}
	e.out("Todo correcto\n")
	return 0
}

// DefaultFileExists comprueba si existe un fichero.
func DefaultFileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
