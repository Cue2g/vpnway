// Package netns crea y mantiene el network namespace "vpnway" donde viven
// las aplicaciones gestionadas, unido al sistema mediante un par veth.
package netns

import (
	"os"
	"path/filepath"

	"vpnway/internal/execx"
)

const (
	// Name es el nombre del namespace (/run/netns/vpnway).
	Name = "vpnway"
	// HostIf es el extremo del veth en el sistema.
	HostIf = "vw-host"
	// NSIf es el extremo del veth dentro del namespace.
	NSIf = "vw-ns"
	// HostIP es la IP del sistema en el enlace veth (gateway del namespace).
	HostIP = "10.153.0.1"
	// NSIP es la IP del namespace.
	NSIP = "10.153.0.2"
	// Subnet es la red del enlace veth.
	Subnet = "10.153.0.0/30"
	// PrefixLen es el prefijo del enlace.
	PrefixLen = "30"
)

// Manager crea/destruye el namespace. Root permite redirigir /run y /sys en tests.
type Manager struct {
	R    execx.Runner
	Root string
}

// Path devuelve la ruta del fichero del namespace.
func (m Manager) Path() string { return filepath.Join(m.Root, "/run/netns", Name) }

// Exists indica si el namespace existe.
func (m Manager) Exists() bool {
	_, err := os.Stat(m.Path())
	return err == nil
}

// HostIfExists indica si existe el extremo veth del sistema.
func (m Manager) HostIfExists() bool {
	_, err := os.Stat(filepath.Join(m.Root, "/sys/class/net", HostIf))
	return err == nil
}

// SetupCommands devuelve los comandos (idempotentes) para dejar el namespace listo.
func SetupCommands(nsExists, ifExists bool) [][]string {
	var c [][]string
	if !nsExists {
		c = append(c, []string{"ip", "netns", "add", Name})
		ifExists = false
	}
	if !ifExists {
		c = append(c, []string{"ip", "link", "add", HostIf, "type", "veth", "peer", "name", NSIf, "netns", Name})
	}
	return append(c,
		[]string{"ip", "addr", "replace", HostIP + "/" + PrefixLen, "dev", HostIf},
		[]string{"ip", "link", "set", HostIf, "up"},
		[]string{"ip", "-n", Name, "link", "set", "lo", "up"},
		[]string{"ip", "-n", Name, "addr", "replace", NSIP + "/" + PrefixLen, "dev", NSIf},
		[]string{"ip", "-n", Name, "link", "set", NSIf, "up"},
		[]string{"ip", "-n", Name, "route", "replace", "default", "via", HostIP},
		// Sin IPv6 dentro: las apps usan IPv4 y nunca escapan por IPv6.
		[]string{"ip", "netns", "exec", Name, "sysctl", "-q", "-w", "net.ipv6.conf.all.disable_ipv6=1"},
		[]string{"sysctl", "-q", "-w", "net.ipv4.ip_forward=1"},
	)
}

// Ensure crea lo que falte y (re)configura direcciones y rutas.
func (m Manager) Ensure() error {
	for _, c := range SetupCommands(m.Exists(), m.HostIfExists()) {
		if _, err := m.R.Run(c[0], c[1:]...); err != nil {
			return err
		}
	}
	return nil
}

// Down desactiva el enlace: las apps del namespace se quedan sin red
// pero el namespace sigue existiendo (para no huérfanos si se reinicia el servicio).
func (m Manager) Down() error {
	if !m.HostIfExists() {
		return nil
	}
	_, err := m.R.Run("ip", "link", "set", HostIf, "down")
	return err
}

// Teardown elimina veth y namespace por completo.
func (m Manager) Teardown() error {
	var first error
	if m.HostIfExists() {
		if _, err := m.R.Run("ip", "link", "del", HostIf); err != nil {
			first = err
		}
	}
	if m.Exists() {
		if _, err := m.R.Run("ip", "netns", "del", Name); err != nil && first == nil {
			first = err
		}
	}
	return first
}
