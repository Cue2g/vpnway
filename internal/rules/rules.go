// Package rules genera y aplica el enrutado por políticas (ip rule/route),
// el NAT (nftables) y la apertura del forwarding necesarios para que el
// tráfico del namespace vpnway salga por la VPN o directo según el modo.
//
// Para no dejar nunca un hueco por el que se escape tráfico al reaplicar,
// se usan dos juegos (A y B) de tablas y prioridades: se rellena el juego
// inactivo, se activan sus reglas y solo después se borra el anterior.
package rules

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"vpnway/internal/config"
	"vpnway/internal/execx"
	"vpnway/internal/netinfo"
	"vpnway/internal/netns"
)

// Set identifica uno de los dos juegos de tablas/prioridades.
type Set int

const (
	SetA Set = 0
	SetB Set = 1
)

const (
	basePref  = 5200
	baseTable = 5151
	setStride = 10
	// UnreachableMetric es la métrica de la ruta "kill switch".
	UnreachableMetric = "9999"
	// NFTTable es la tabla nftables propia.
	NFTTable = "vpnway"
	// MaxDNSRules limita cuántos DNS de la VPN se fuerzan por el túnel.
	MaxDNSRules = 5
	fwComment   = "vpnway"
)

// Other devuelve el juego contrario.
func (s Set) Other() Set { return 1 - s }

// Pref devuelve la prioridad base del juego.
func (s Set) Pref() int { return basePref + int(s)*setStride }

// NSTable es la tabla que enruta el tráfico del namespace.
func (s Set) NSTable() int { return baseTable + int(s)*setStride }

// HostTable es la tabla con la salida directa para el resto del sistema (modo vpn-only).
func (s Set) HostTable() int { return baseTable + 1 + int(s)*setStride }

// OwnsPref indica si una prioridad pertenece al juego.
func (s Set) OwnsPref(p int) bool { return p >= s.Pref() && p < s.Pref()+setStride }

// Plan es el conjunto de acciones para un juego concreto.
type Plan struct {
	Set      Set
	NFT      string
	Commands [][]string
}

func ipc(args ...string) []string { return append([]string{"ip"}, args...) }

// NFTScript devuelve el script atómico de nftables (NAT del namespace).
func NFTScript() string {
	return fmt.Sprintf(`table ip %[1]s
delete table ip %[1]s
table ip %[1]s {
	chain postrouting {
		type nat hook postrouting priority srcnat; policy accept;
		ip saddr %[2]s oifname != "%[3]s" masquerade
	}
}
`, NFTTable, netns.Subnet, netns.HostIf)
}

// Build calcula el plan (función pura) para el juego s.
func Build(cfg config.Config, info netinfo.Info, s Set) Plan {
	p := Plan{Set: s, NFT: NFTScript()}
	add := func(c ...string) { p.Commands = append(p.Commands, c) }
	ns, host, pref := strconv.Itoa(s.NSTable()), strconv.Itoa(s.HostTable()), s.Pref()
	pr := func(off int) string { return strconv.Itoa(pref + off) }

	// 1) Tablas de rutas del juego (vacías primero por si quedaron restos).
	for _, fam := range []string{"-4", "-6"} {
		add(ipc(fam, "route", "flush", "table", ns)...)
		add(ipc(fam, "route", "flush", "table", host)...)
	}
	killswitch := func(table string) {
		if cfg.KillSwitch {
			add(ipc("-4", "route", "replace", "unreachable", "default", "metric", UnreachableMetric, "table", table)...)
		}
	}

	switch cfg.Mode {
	case config.ModeVPNOnly:
		if info.VPNUp {
			r := []string{"-4", "route", "replace", "default"}
			if info.VPNGateway != "" {
				r = append(r, "via", info.VPNGateway)
			}
			add(ipc(append(r, "dev", info.VPNDev, "table", ns)...)...)
		}
		killswitch(ns)
		if info.LANGateway != "" {
			add(ipc("-4", "route", "replace", "default", "via", info.LANGateway, "dev", info.LANDev, "table", host)...)
		}
		if info.LANGateway6 != "" {
			add(ipc("-6", "route", "replace", "default", "via", info.LANGateway6, "dev", info.LANDev, "table", host)...)
		}
		// El resto del sistema nunca sale por IPv6 a través de la VPN.
		add(ipc("-6", "route", "replace", "unreachable", "default", "metric", UnreachableMetric, "table", host)...)

		// 2) Reglas. Sin acceso LAN, el namespace se desvía antes de mirar "main".
		if cfg.AllowLAN {
			add(ipc("-4", "rule", "add", "pref", pr(0), "lookup", "main", "suppress_prefixlength", "1")...)
			add(ipc("-4", "rule", "add", "pref", pr(1), "iif", netns.HostIf, "lookup", ns)...)
		} else {
			add(ipc("-4", "rule", "add", "pref", pr(0), "iif", netns.HostIf, "lookup", ns)...)
			add(ipc("-4", "rule", "add", "pref", pr(1), "lookup", "main", "suppress_prefixlength", "1")...)
		}
		// El DNS del sistema (systemd-resolved) sigue usando el DNS de la VPN por el túnel.
		for i, d := range info.VPNDNS {
			if i >= MaxDNSRules || !info.VPNUp || strings.Contains(d, ":") {
				continue
			}
			add(ipc("-4", "rule", "add", "pref", pr(2+i), "to", d, "lookup", ns)...)
		}
		add(ipc("-4", "rule", "add", "pref", pr(9), "lookup", host)...)
		add(ipc("-6", "rule", "add", "pref", pr(0), "lookup", "main", "suppress_prefixlength", "3")...)
		add(ipc("-6", "rule", "add", "pref", pr(9), "lookup", host)...)
		if info.VPNUp {
			// Respuestas por el túnel mientras la ruta por defecto del sistema es la LAN.
			add("sysctl", "-q", "-w", "net/ipv4/conf/"+info.VPNDev+"/rp_filter=2")
		}

	case config.ModeDirectExcept:
		if info.LANGateway != "" {
			add(ipc("-4", "route", "replace", "default", "via", info.LANGateway, "dev", info.LANDev, "table", ns)...)
		}
		killswitch(ns)
		off := 0
		if cfg.AllowLAN {
			add(ipc("-4", "rule", "add", "pref", pr(0), "iif", netns.HostIf, "lookup", "main", "suppress_prefixlength", "1")...)
			off = 1
		}
		add(ipc("-4", "rule", "add", "pref", pr(off), "iif", netns.HostIf, "lookup", ns)...)
	}
	return p
}

type ipRule struct {
	Priority int `json:"priority"`
}

// ParsePrefs extrae las prioridades de `ip -j rule show`.
func ParsePrefs(b []byte) ([]int, error) {
	s := strings.TrimSpace(string(b))
	if s == "" {
		return nil, nil
	}
	var rs []ipRule
	if err := json.Unmarshal([]byte(s), &rs); err != nil {
		return nil, fmt.Errorf("parse rules: %w", err)
	}
	out := make([]int, len(rs))
	for i, r := range rs {
		out[i] = r.Priority
	}
	return out, nil
}

// ActiveSet indica qué juego tiene reglas instaladas (ok=false si ninguno).
func ActiveSet(prefs []int) (Set, bool) {
	for _, p := range prefs {
		if SetA.OwnsPref(p) {
			return SetA, true
		}
		if SetB.OwnsPref(p) {
			return SetB, true
		}
	}
	return SetA, false
}

// Manager aplica y retira planes en el sistema.
type Manager struct {
	R execx.Runner
}

func (m Manager) run(c []string) error {
	_, err := m.R.Run(c[0], c[1:]...)
	return err
}

func (m Manager) prefs(fam string) []int {
	out, err := m.R.Run("ip", "-j", fam, "rule", "show")
	if err != nil {
		return nil
	}
	p, _ := ParsePrefs([]byte(out))
	return p
}

// deleteSet borra reglas y tablas de un juego (errores ignorados: puede no existir).
func (m Manager) deleteSet(s Set, prefs4, prefs6 []int) {
	for fam, prefs := range map[string][]int{"-4": prefs4, "-6": prefs6} {
		for _, p := range prefs {
			if s.OwnsPref(p) {
				m.R.Run("ip", fam, "rule", "del", "pref", strconv.Itoa(p))
			}
		}
		m.R.Run("ip", fam, "route", "flush", "table", strconv.Itoa(s.NSTable()))
		m.R.Run("ip", fam, "route", "flush", "table", strconv.Itoa(s.HostTable()))
	}
}

// Apply instala el plan en el juego inactivo y retira el anterior.
// Si algo falla, deshace el juego nuevo y deja el anterior intacto.
func (m Manager) Apply(cfg config.Config, info netinfo.Info) (Plan, error) {
	p4, p6 := m.prefs("-4"), m.prefs("-6")
	active, ok := ActiveSet(append(append([]int{}, p4...), p6...))
	next := SetA
	if ok {
		next = active.Other()
	}
	// Restos de un intento anterior en el juego que vamos a usar.
	m.deleteSet(next, p4, p6)

	plan := Build(cfg, info, next)
	for _, c := range plan.Commands {
		if isFlush(c) {
			m.run(c) // vaciar una tabla vacía puede devolver error: no importa
			continue
		}
		if err := m.run(c); err != nil {
			m.deleteSet(next, m.prefs("-4"), m.prefs("-6"))
			return plan, err
		}
	}
	if _, err := m.R.RunStdin(plan.NFT, "nft", "-f", "-"); err != nil {
		m.deleteSet(next, m.prefs("-4"), m.prefs("-6"))
		return plan, err
	}
	if err := m.EnsureForward(); err != nil {
		m.deleteSet(next, m.prefs("-4"), m.prefs("-6"))
		return plan, err
	}
	if ok {
		m.deleteSet(active, p4, p6)
	}
	return plan, nil
}

func isFlush(c []string) bool { return len(c) > 3 && c[2] == "route" && c[3] == "flush" }

// forwardRules son las reglas de iptables que abren el forwarding del veth
// cuando otro firewall (Docker, ufw) pone la política FORWARD en DROP.
func forwardRules() [][]string {
	return [][]string{
		{"FORWARD", "-i", netns.HostIf, "-m", "comment", "--comment", fwComment, "-j", "ACCEPT"},
		{"FORWARD", "-o", netns.HostIf, "-m", "conntrack", "--ctstate", "RELATED,ESTABLISHED", "-m", "comment", "--comment", fwComment, "-j", "ACCEPT"},
	}
}

// NeedsForward decide, a partir de `iptables -S FORWARD`, si hace falta abrir el forwarding.
func NeedsForward(iptablesS string) bool {
	for _, l := range strings.Split(iptablesS, "\n") {
		l = strings.TrimSpace(l)
		if l == "-P FORWARD DROP" || strings.HasSuffix(l, "-j DROP") || strings.HasSuffix(l, "-j REJECT") ||
			strings.Contains(l, "-j DOCKER") || strings.Contains(l, "-j ufw-") {
			return true
		}
	}
	return false
}

// EnsureForward inserta las reglas de forwarding si hacen falta (idempotente).
func (m Manager) EnsureForward() error {
	out, err := m.R.Run("iptables", "-S", "FORWARD")
	if err != nil || !NeedsForward(out) {
		return nil // sin iptables o sin bloqueo: nada que hacer
	}
	for _, r := range forwardRules() {
		if _, err := m.R.Run("iptables", append([]string{"-C"}, r...)...); err == nil {
			continue
		}
		if _, err := m.R.Run("iptables", append([]string{"-I", r[0], "1"}, r[1:]...)...); err != nil {
			return err
		}
	}
	return nil
}

// Remove retira todo lo instalado por vpnway (ambos juegos, NAT y forwarding).
func (m Manager) Remove() error {
	p4, p6 := m.prefs("-4"), m.prefs("-6")
	m.deleteSet(SetA, p4, p6)
	m.deleteSet(SetB, p4, p6)
	m.R.Run("nft", "delete", "table", "ip", NFTTable)
	for _, r := range forwardRules() {
		for i := 0; i < 5; i++ {
			if _, err := m.R.Run("iptables", append([]string{"-D"}, r...)...); err != nil {
				break
			}
		}
	}
	// Comprobación final: no debe quedar ninguna regla nuestra.
	left := append(m.prefs("-4"), m.prefs("-6")...)
	for _, p := range left {
		if SetA.OwnsPref(p) || SetB.OwnsPref(p) {
			return fmt.Errorf("no se pudo borrar la regla ip con prioridad %d", p)
		}
	}
	return nil
}
