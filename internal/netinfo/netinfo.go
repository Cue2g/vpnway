// Package netinfo detecta el estado de red relevante para vpnway: qué VPN
// está activa, por qué interfaz sale, qué DNS usa y cuál es la salida
// directa (LAN) con su gateway.
package netinfo

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"vpnway/internal/execx"
)

// Route es una ruta tal como la devuelve `ip -j route`.
type Route struct {
	Dst      string   `json:"dst"`
	Gateway  string   `json:"gateway"`
	Dev      string   `json:"dev"`
	Protocol string   `json:"protocol"`
	Metric   int      `json:"metric"`
	Flags    []string `json:"flags"`
}

// IsDefault indica si la ruta cubre todo el espacio (o la mitad, estilo
// "def1" de OpenVPN: 0.0.0.0/1, 128.0.0.0/1, ::/1, 2000::/3...).
func (r Route) IsDefault() bool {
	switch r.Dst {
	case "default", "0.0.0.0/0", "::/0":
		return true
	}
	return false
}

// IsDefaultLike incluye además las rutas "split default" que usan las VPN.
func (r Route) IsDefaultLike() bool {
	if r.IsDefault() {
		return true
	}
	switch r.Dst {
	case "0.0.0.0/1", "128.0.0.0/1", "::/1", "8000::/1", "2000::/3":
		return true
	}
	return false
}

// ParseRoutes parsea la salida JSON de `ip -j route`.
func ParseRoutes(b []byte) ([]Route, error) {
	s := strings.TrimSpace(string(b))
	if s == "" {
		return nil, nil
	}
	var rs []Route
	if err := json.Unmarshal([]byte(s), &rs); err != nil {
		return nil, fmt.Errorf("parse routes: %w", err)
	}
	return rs, nil
}

// Connection es una conexión activa de NetworkManager.
type Connection struct {
	Name, UUID, Type, Device string
}

// SplitTerse divide una línea en modo terse de nmcli respetando los escapes
// `\:` y `\\`.
func SplitTerse(line string) []string {
	var fields []string
	var cur strings.Builder
	esc := false
	for _, c := range line {
		switch {
		case esc:
			cur.WriteRune(c)
			esc = false
		case c == '\\':
			esc = true
		case c == ':':
			fields = append(fields, cur.String())
			cur.Reset()
		default:
			cur.WriteRune(c)
		}
	}
	return append(fields, cur.String())
}

// ParseActive parsea `nmcli -t -f NAME,UUID,TYPE,DEVICE con show --active`.
func ParseActive(text string) []Connection {
	var out []Connection
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		f := SplitTerse(line)
		if len(f) < 4 {
			continue
		}
		out = append(out, Connection{Name: f[0], UUID: f[1], Type: f[2], Device: f[3]})
	}
	return out
}

// ParseMulti parsea valores de `nmcli -g` que pueden venir separados por
// " | " o por líneas.
func ParseMulti(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		for _, v := range strings.Split(line, "|") {
			v = strings.TrimSpace(v)
			if v != "" {
				out = append(out, v)
			}
		}
	}
	return out
}

// Info resume el estado de red.
type Info struct {
	VPNUp      bool     `json:"vpn_up"`
	VPNName    string   `json:"vpn_name"`
	VPNUUID    string   `json:"vpn_uuid"`
	VPNType    string   `json:"vpn_type"`
	VPNDev     string   `json:"vpn_dev"`
	VPNGateway string   `json:"vpn_gateway"`
	VPNDNS     []string `json:"vpn_dns"`
	VPNHas6    bool     `json:"vpn_has6"`

	LANDev      string `json:"lan_dev"`
	LANGateway  string `json:"lan_gateway"`
	LANGateway6 string `json:"lan_gateway6"`
}

// Key es una representación estable para detectar cambios.
func (i Info) Key() string {
	b, _ := json.Marshal(i)
	return string(b)
}

// VPNConnections devuelve las conexiones VPN (vpn/wireguard) entre las dadas.
func VPNConnections(cs []Connection) []Connection {
	var out []Connection
	for _, c := range cs {
		if c.Type == "vpn" || c.Type == "wireguard" {
			out = append(out, c)
		}
	}
	return out
}

var tunnelDev = regexp.MustCompile(`^(tun|tap|wg|ppp|ipsec|vti|proton|nordlynx|mullvad)`)

// IsTunnelDev indica si un nombre de interfaz parece un túnel VPN.
func IsTunnelDev(dev string) bool { return tunnelDev.MatchString(dev) }

// Build calcula Info a partir de datos ya obtenidos (función pura).
func Build(active []Connection, r4, r6 []Route, preferVPN string) Info {
	var info Info
	vpns := VPNConnections(active)
	var vpn *Connection
	for i := range vpns {
		if preferVPN == "" || vpns[i].Name == preferVPN || vpns[i].UUID == preferVPN {
			vpn = &vpns[i]
			break
		}
	}
	if vpn != nil {
		info.VPNUp = true
		info.VPNName, info.VPNUUID, info.VPNType = vpn.Name, vpn.UUID, vpn.Type
		if vpn.Type == "wireguard" {
			info.VPNDev = vpn.Device
		} else {
			for _, c := range active {
				if c.Type == "tun" && IsTunnelDev(c.Device) {
					info.VPNDev = c.Device
					break
				}
			}
		}
		if info.VPNDev == "" {
			info.VPNDev = tunnelFromRoutes(r4, vpn.Device)
		}
	} else if preferVPN == "" {
		// VPN fuera de NetworkManager (p. ej. openvpn/wg-quick manual).
		if dev := tunnelFromRoutes(r4, ""); dev != "" && IsTunnelDev(dev) {
			info.VPNUp, info.VPNName, info.VPNType, info.VPNDev = true, dev, "tun", dev
		}
	}
	if info.VPNUp && info.VPNDev == "" {
		info.VPNUp = false
	}

	for _, r := range sortedByMetric(r4) {
		if !info.VPNUp || r.Dev != info.VPNDev {
			continue
		}
		if r.IsDefaultLike() && r.Gateway != "" {
			info.VPNGateway = r.Gateway
			break
		}
	}
	for _, r := range r6 {
		if info.VPNUp && r.Dev == info.VPNDev && r.IsDefaultLike() {
			info.VPNHas6 = true
		}
	}
	for _, r := range sortedByMetric(r4) {
		if r.IsDefault() && r.Gateway != "" && (!info.VPNUp || r.Dev != info.VPNDev) && !IsTunnelDev(r.Dev) {
			info.LANDev, info.LANGateway = r.Dev, r.Gateway
			break
		}
	}
	for _, r := range sortedByMetric(r6) {
		if r.IsDefault() && r.Gateway != "" && (!info.VPNUp || r.Dev != info.VPNDev) && !IsTunnelDev(r.Dev) {
			info.LANGateway6 = r.Gateway
			break
		}
	}
	return info
}

func tunnelFromRoutes(r4 []Route, exclude string) string {
	for _, r := range sortedByMetric(r4) {
		if r.IsDefaultLike() && r.Dev != exclude && IsTunnelDev(r.Dev) {
			return r.Dev
		}
	}
	return ""
}

func sortedByMetric(rs []Route) []Route {
	out := append([]Route(nil), rs...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Metric < out[j].Metric })
	return out
}

// Detect consulta el sistema (ip y nmcli) y construye Info.
func Detect(r execx.Runner, preferVPN string) (Info, error) {
	o4, err := r.Run("ip", "-j", "-4", "route", "show", "table", "main")
	if err != nil {
		return Info{}, err
	}
	r4, err := ParseRoutes([]byte(o4))
	if err != nil {
		return Info{}, err
	}
	var r6 []Route
	if o6, err := r.Run("ip", "-j", "-6", "route", "show", "table", "main"); err == nil {
		r6, _ = ParseRoutes([]byte(o6))
	}
	var active []Connection
	if out, err := r.Run("nmcli", "-t", "-f", "NAME,UUID,TYPE,DEVICE", "con", "show", "--active"); err == nil {
		active = ParseActive(out)
	}
	info := Build(active, r4, r6, preferVPN)
	if info.VPNUp && info.VPNUUID != "" {
		if out, err := r.Run("nmcli", "-t", "-g", "IP4.DNS", "con", "show", info.VPNUUID); err == nil {
			info.VPNDNS = ParseMulti(out)
		}
	}
	return info, nil
}
