// Package status define el estado que publica el servicio en
// /run/vpnway/status.json y que leen la CLI y la GUI sin privilegios.
package status

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"vpnway/internal/config"
	"vpnway/internal/netinfo"
)

// Path es donde el servicio publica su estado.
const Path = "/run/vpnway/status.json"

// Status es la foto del servicio.
type Status struct {
	Running    bool         `json:"running"`
	PID        int          `json:"pid"`
	Version    string       `json:"version"`
	Mode       config.Mode  `json:"mode"`
	KillSwitch bool         `json:"kill_switch"`
	AllowLAN   bool         `json:"allow_lan"`
	Info       netinfo.Info `json:"info"`
	Applied    bool         `json:"applied"`
	Set        int          `json:"set"`
	Error      string       `json:"error,omitempty"`
	NetnsInode uint64       `json:"netns_inode"`
	DNSQueries int          `json:"dns_queries"`
	UpdatedAt  time.Time    `json:"updated_at"`
}

// Write guarda el estado de forma atómica (legible por todos).
func Write(path string, s Status) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(s, "", "  ")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ErrNotRunning indica que el servicio no ha publicado estado.
var ErrNotRunning = errors.New("el servicio vpnway no está en marcha")

// Read lee el estado publicado.
func Read(path string) (Status, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Status{}, ErrNotRunning
	}
	if err != nil {
		return Status{}, err
	}
	var s Status
	if err := json.Unmarshal(b, &s); err != nil {
		return Status{}, fmt.Errorf("estado corrupto: %w", err)
	}
	return s, nil
}

// Alive indica si el servicio está en marcha y ha actualizado el estado hace poco.
func (s Status) Alive(now time.Time, maxAge time.Duration) bool {
	return s.Running && now.Sub(s.UpdatedAt) <= maxAge
}

// RouteKind resume por dónde salen las apps gestionadas.
type RouteKind string

const (
	RouteVPN     RouteKind = "vpn"
	RouteDirect  RouteKind = "direct"
	RouteBlocked RouteKind = "blocked"
	RouteDefault RouteKind = "default" // sin kill switch, cae a la otra salida
	RouteOff     RouteKind = "off"
)

// Route calcula por dónde salen ahora mismo las apps de vpnway.
func (s Status) Route() RouteKind {
	if !s.Running || !s.Applied {
		return RouteOff
	}
	switch s.Mode {
	case config.ModeVPNOnly:
		if s.Info.VPNUp {
			return RouteVPN
		}
	case config.ModeDirectExcept:
		if s.Info.LANGateway != "" {
			return RouteDirect
		}
	}
	if s.KillSwitch {
		return RouteBlocked
	}
	return RouteDefault
}

// Describe explica el estado en una frase.
func (s Status) Describe() string {
	switch s.Route() {
	case RouteVPN:
		return fmt.Sprintf("Tus apps elegidas salen por la VPN «%s» (%s)", s.Info.VPNName, s.Info.VPNDev)
	case RouteDirect:
		return fmt.Sprintf("Tus apps elegidas salen directo por %s, sin VPN", s.Info.LANDev)
	case RouteBlocked:
		if s.Mode == config.ModeVPNOnly {
			return "La VPN está caída: tus apps elegidas están bloqueadas para no exponer tu IP"
		}
		return "No hay conexión directa: tus apps elegidas están bloqueadas"
	case RouteDefault:
		return "La salida elegida no está disponible: tus apps usan la otra conexión"
	}
	if s.Error != "" {
		return "Error: " + s.Error
	}
	return "vpnway está apagado"
}

// IPServices son los servicios para consultar la IP pública (texto plano).
var IPServices = []string{"https://api.ipify.org", "https://ifconfig.me/ip", "https://icanhazip.com"}

// PublicIP consulta la IP pública con el primer servicio que responda.
func PublicIP(c *http.Client, services []string) (string, error) {
	if c == nil {
		c = &http.Client{Timeout: 6 * time.Second}
	}
	var last error = errors.New("sin servicios")
	for _, u := range services {
		resp, err := c.Get(u)
		if err != nil {
			last = err
			continue
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 256))
		resp.Body.Close()
		ip := strings.TrimSpace(string(b))
		if err != nil || resp.StatusCode != 200 || net.ParseIP(ip) == nil {
			last = fmt.Errorf("%s: respuesta inválida", u)
			continue
		}
		return ip, nil
	}
	return "", last
}
