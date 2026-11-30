// Package daemon es el bucle del servicio vpnway: vigila la red y la
// configuración y mantiene el namespace, el enrutado y el DNS al día.
package daemon

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"time"

	"vpnway/internal/config"
	"vpnway/internal/netinfo"
	"vpnway/internal/rules"
	"vpnway/internal/status"
)

// Namespace es lo que el demonio necesita del gestor del namespace.
type Namespace interface {
	Ensure() error
	Down() error
	Teardown() error
	Path() string
	Exists() bool
	HostIfExists() bool
}

// Router aplica y retira el enrutado.
type Router interface {
	Apply(config.Config, netinfo.Info) (rules.Plan, error)
	Remove() error
}

// DNS es el proxy DNS del namespace.
type DNS interface {
	Start() error
	Stop()
	Running() bool
}

// Daemon agrupa dependencias y estado del servicio.
type Daemon struct {
	ConfigPath string
	StatusPath string
	Version    string
	NS         Namespace
	Router     Router
	DNS        DNS
	Detect     func(preferVPN string) (netinfo.Info, error)
	Inode      func(path string) (uint64, error)
	Queries    func() int
	Now        func() time.Time
	Logf       func(format string, args ...any)

	lastKey   string
	lastInode uint64
	applied   bool
	set       rules.Set
	lastErr   string
}

func (d *Daemon) logf(f string, a ...any) {
	if d.Logf != nil {
		d.Logf(f, a...)
	}
}

func (d *Daemon) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

// Tick hace una pasada: si algo cambió, reaplica. Devuelve el estado publicado.
func (d *Daemon) Tick() status.Status {
	cfg, cfgErr := config.Load(d.ConfigPath)
	if cfgErr != nil {
		d.logf("configuración inválida, uso la anterior/por defecto: %v", cfgErr)
		cfg = config.Default()
	}
	info, err := d.Detect(cfg.VPN)
	errMsg := ""
	if err != nil {
		errMsg = "detectar red: " + err.Error()
	}
	healthy := d.NS.Exists() && d.NS.HostIfExists()
	key := fmt.Sprintf("%s|%t|%t|%s|%t", cfg.Mode, cfg.KillSwitch, cfg.AllowLAN, info.Key(), healthy)

	if err == nil && (key != d.lastKey || !d.applied) {
		d.applied = false
		if e := d.NS.Ensure(); e != nil {
			errMsg = "namespace: " + e.Error()
		} else if plan, e := d.Router.Apply(cfg, info); e != nil {
			errMsg = "enrutado: " + e.Error()
		} else {
			d.applied, d.set = true, plan.Set
			// Recalcular la clave: Ensure pudo crear el namespace.
			healthy = d.NS.Exists() && d.NS.HostIfExists()
			d.lastKey = fmt.Sprintf("%s|%t|%t|%s|%t", cfg.Mode, cfg.KillSwitch, cfg.AllowLAN, info.Key(), healthy)
			d.logf("aplicado: modo=%s vpn=%v(%s) lan=%s juego=%d", cfg.Mode, info.VPNUp, info.VPNDev, info.LANDev, plan.Set)
		}
	}

	var inode uint64
	if d.Inode != nil && d.NS.Exists() {
		inode, _ = d.Inode(d.NS.Path())
	}
	if d.DNS != nil && d.applied && (inode != d.lastInode || !d.DNS.Running()) {
		if e := d.DNS.Start(); e != nil {
			errMsg = "dns: " + e.Error()
		} else {
			d.lastInode = inode
			d.logf("proxy DNS en marcha en el namespace (inodo %d)", inode)
		}
	}
	if cfgErr != nil && errMsg == "" {
		errMsg = "config: " + cfgErr.Error()
	}
	if errMsg != "" && errMsg != d.lastErr {
		d.logf("error: %s", errMsg)
	}
	d.lastErr = errMsg

	st := status.Status{
		Running: true, PID: os.Getpid(), Version: d.Version,
		Mode: cfg.Mode, KillSwitch: cfg.KillSwitch, AllowLAN: cfg.AllowLAN,
		Info: info, Applied: d.applied, Set: int(d.set), Error: errMsg,
		NetnsInode: inode, UpdatedAt: d.now(),
	}
	if d.Queries != nil {
		st.DNSQueries = d.Queries()
	}
	if d.StatusPath != "" {
		if err := status.Write(d.StatusPath, st); err != nil {
			d.logf("no se pudo escribir el estado: %v", err)
		}
	}
	return st
}

// Force hace que el próximo Tick reaplique aunque no haya cambios.
func (d *Daemon) Force() { d.lastKey = "" }

// Loop ejecuta Tick cada intervalo o cuando llega algo por wake, hasta ctx.Done().
func (d *Daemon) Loop(ctx context.Context, interval time.Duration, wake <-chan struct{}) {
	t := time.NewTicker(interval)
	defer t.Stop()
	d.Tick()
	for {
		select {
		case <-ctx.Done():
			return
		case <-wake:
			d.Force()
			d.Tick()
		case <-t.C:
			d.Tick()
		}
	}
}

// Shutdown retira el enrutado. Con teardown=true también borra el namespace;
// si no, solo baja el enlace (las apps abiertas se quedan sin red, nunca sin protección).
func (d *Daemon) Shutdown(teardown bool) error {
	if d.DNS != nil {
		d.DNS.Stop()
	}
	var first error
	if err := d.NS.Down(); err != nil {
		first = err
	}
	if err := d.Router.Remove(); err != nil && first == nil {
		first = err
	}
	if teardown {
		if err := d.NS.Teardown(); err != nil && first == nil {
			first = err
		}
	}
	d.applied, d.lastKey = false, ""
	if d.StatusPath != "" {
		st := status.Status{Running: false, Version: d.Version, UpdatedAt: d.now()}
		if first != nil {
			st.Error = first.Error()
		}
		status.Write(d.StatusPath, st)
	}
	d.logf("detenido (teardown=%s)", strconv.FormatBool(teardown))
	return first
}
