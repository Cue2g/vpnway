// Package config gestiona la configuración del sistema (/etc/vpnway) y la
// lista de aplicaciones de cada usuario (~/.config/vpnway/apps.json).
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// Mode decide qué hacen las apps gestionadas por vpnway.
type Mode string

const (
	// ModeVPNOnly: todo sale directo y SOLO las apps de vpnway van por la VPN.
	ModeVPNOnly Mode = "vpn-only"
	// ModeDirectExcept: todo va por la VPN salvo las apps de vpnway, que salen directo.
	ModeDirectExcept Mode = "direct-except"
)

// SystemPath es la ruta de la configuración global.
const SystemPath = "/etc/vpnway/config.json"

// ParseMode valida un texto y lo convierte en Mode.
func ParseMode(s string) (Mode, error) {
	switch Mode(strings.TrimSpace(s)) {
	case ModeVPNOnly:
		return ModeVPNOnly, nil
	case ModeDirectExcept:
		return ModeDirectExcept, nil
	}
	return "", fmt.Errorf("modo desconocido %q (usa %q o %q)", s, ModeVPNOnly, ModeDirectExcept)
}

// Describe devuelve una explicación corta del modo, para humanos.
func (m Mode) Describe() string {
	switch m {
	case ModeVPNOnly:
		return "Solo las apps elegidas salen por la VPN"
	case ModeDirectExcept:
		return "Todo va por la VPN menos las apps elegidas"
	}
	return "Modo desconocido"
}

// Config es la configuración global del servicio.
type Config struct {
	Mode Mode `json:"mode"`
	// VPN es el nombre o UUID de la conexión de NetworkManager a usar; vacío = la VPN activa.
	VPN string `json:"vpn,omitempty"`
	// KillSwitch: si la ruta elegida cae, las apps de vpnway se quedan sin red en vez de usar la otra.
	KillSwitch bool `json:"kill_switch"`
	// AllowLAN: las apps de vpnway pueden acceder a la red local.
	AllowLAN bool `json:"allow_lan"`
}

// Default devuelve la configuración por defecto.
func Default() Config {
	return Config{Mode: ModeVPNOnly, KillSwitch: true, AllowLAN: true}
}

// Validate comprueba la configuración.
func (c Config) Validate() error {
	if _, err := ParseMode(string(c.Mode)); err != nil {
		return err
	}
	return nil
}

// Load lee la configuración; si el fichero no existe devuelve Default().
func Load(path string) (Config, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return Config{}, err
	}
	c := Default()
	if err := json.Unmarshal(b, &c); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return c, c.Validate()
}

// Save escribe la configuración de forma atómica.
func Save(path string, c Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	return writeJSON(path, c, 0o644)
}

func writeJSON(path string, v any, perm os.FileMode) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".vpnway-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// App es una aplicación gestionada por vpnway.
type App struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Exec es la línea de comando (sin códigos de campo %u, %f...).
	Exec string `json:"exec"`
	Icon string `json:"icon,omitempty"`
	// Desktop es el .desktop de origen, si la app se añadió desde el menú.
	Desktop string `json:"desktop,omitempty"`
	// Isolate usa un perfil separado en navegadores para no reutilizar una instancia ya abierta.
	Isolate bool `json:"isolate"`
}

// Apps es la lista de aplicaciones de un usuario.
type Apps struct {
	Apps []App `json:"apps"`
}

// UserAppsPath devuelve ~/.config/vpnway/apps.json (respetando XDG_CONFIG_HOME).
func UserAppsPath() (string, error) {
	d, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "vpnway", "apps.json"), nil
}

// LoadApps lee la lista; si no existe devuelve una lista vacía.
func LoadApps(path string) (Apps, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Apps{}, nil
	}
	if err != nil {
		return Apps{}, err
	}
	var a Apps
	if err := json.Unmarshal(b, &a); err != nil {
		return Apps{}, fmt.Errorf("%s: %w", path, err)
	}
	return a, nil
}

// SaveApps escribe la lista.
func SaveApps(path string, a Apps) error {
	if a.Apps == nil {
		a.Apps = []App{}
	}
	return writeJSON(path, a, 0o644)
}

// Slug convierte un nombre en un identificador seguro (a-z0-9-).
func Slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		switch {
		case r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.TrimSuffix(b.String(), "-")
	if out == "" {
		return "app"
	}
	return out
}

// Add añade o reemplaza (por ID) una app. Si no tiene ID se genera uno.
func (a *Apps) Add(app App) (App, error) {
	if strings.TrimSpace(app.Exec) == "" {
		return App{}, errors.New("la app necesita un comando")
	}
	if app.Name == "" {
		app.Name = strings.Fields(app.Exec)[0]
		app.Name = filepath.Base(app.Name)
	}
	if app.ID == "" {
		app.ID = Slug(app.Name)
	}
	for i := range a.Apps {
		if a.Apps[i].ID == app.ID {
			a.Apps[i] = app
			return app, nil
		}
	}
	a.Apps = append(a.Apps, app)
	return app, nil
}

// Remove elimina una app por ID; devuelve false si no existía.
func (a *Apps) Remove(id string) bool {
	for i := range a.Apps {
		if a.Apps[i].ID == id {
			a.Apps = append(a.Apps[:i], a.Apps[i+1:]...)
			return true
		}
	}
	return false
}

// Find busca una app por ID (o por nombre, sin distinguir mayúsculas).
func (a Apps) Find(idOrName string) (App, bool) {
	for _, app := range a.Apps {
		if app.ID == idOrName || strings.EqualFold(app.Name, idOrName) {
			return app, true
		}
	}
	return App{}, false
}
