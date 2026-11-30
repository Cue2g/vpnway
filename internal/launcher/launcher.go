// Package launcher prepara el lanzamiento de una app dentro del namespace
// vpnway. El lado de usuario escribe el entorno en un fichero privado y llama
// al helper privilegiado mediante pkexec; el helper (ver helper.go) valida,
// entra en el namespace, abandona privilegios y ejecuta la app.
package launcher

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

const (
	// HelperPath es la ruta instalada del helper privilegiado.
	HelperPath = "/usr/libexec/vpnway/vpnway-exec"
	// EnvMarker se añade al entorno de las apps lanzadas por vpnway.
	EnvMarker = "VPNWAY=1"
)

// BrowserKind clasifica los navegadores que necesitan un perfil aparte para
// no reutilizar una instancia abierta fuera de vpnway.
type BrowserKind int

const (
	NotBrowser BrowserKind = iota
	Chromium
	Firefox
)

var chromiumBins = map[string]bool{
	"brave": true, "brave-browser": true, "brave-browser-stable": true, "brave-browser-beta": true,
	"google-chrome": true, "google-chrome-stable": true, "google-chrome-beta": true,
	"chromium": true, "chromium-browser": true, "microsoft-edge": true, "microsoft-edge-stable": true,
	"vivaldi": true, "vivaldi-stable": true, "opera": true, "thorium-browser": true,
}

var firefoxBins = map[string]bool{"firefox": true, "firefox-esr": true, "librewolf": true, "waterfox": true, "floorp": true}

// Kind devuelve el tipo de navegador según el ejecutable.
func Kind(argv0 string) BrowserKind {
	b := filepath.Base(argv0)
	switch {
	case chromiumBins[b]:
		return Chromium
	case firefoxBins[b]:
		return Firefox
	}
	return NotBrowser
}

func hasFlag(argv []string, prefixes ...string) bool {
	for _, a := range argv[1:] {
		for _, p := range prefixes {
			if a == p || strings.HasPrefix(a, p+"=") {
				return true
			}
		}
	}
	return false
}

// ProfileDir decide dónde guardar el perfil aislado de un navegador. Firefox
// en snap solo puede escribir dentro de ~/snap/firefox.
func ProfileDir(argv0, home, dataDir string, snapFirefox bool) string {
	b := filepath.Base(argv0)
	if Kind(argv0) == Firefox && b == "firefox" && snapFirefox {
		return filepath.Join(home, "snap", "firefox", "common", "vpnway-profile")
	}
	return filepath.Join(dataDir, "vpnway", "profiles", b)
}

// Isolate añade los parámetros de perfil separado si el comando es un
// navegador conocido. Devuelve el argv nuevo y el directorio a crear ("" si no aplica).
func Isolate(argv []string, profile string) ([]string, string) {
	if len(argv) == 0 {
		return argv, ""
	}
	switch Kind(argv[0]) {
	case Chromium:
		if hasFlag(argv, "--user-data-dir") {
			return argv, ""
		}
		out := append([]string{argv[0], "--user-data-dir=" + profile}, argv[1:]...)
		return out, profile
	case Firefox:
		if hasFlag(argv, "--profile", "-profile", "-P", "--new-instance") {
			return argv, ""
		}
		out := append([]string{argv[0], "--new-instance", "--profile", profile}, argv[1:]...)
		return out, profile
	}
	return argv, ""
}

// WriteEnvFile guarda el entorno (separado por NUL) en un fichero 0600.
func WriteEnvFile(dir string, env []string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, "env-*")
	if err != nil {
		return "", err
	}
	defer f.Close()
	if err := f.Chmod(0o600); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	for _, e := range env {
		if strings.ContainsRune(e, 0) {
			continue
		}
		f.WriteString(e)
		f.Write([]byte{0})
	}
	return f.Name(), nil
}

// RuntimeDir devuelve el directorio privado donde dejar el fichero de entorno.
func RuntimeDir(getenv func(string) string) string {
	if d := getenv("XDG_RUNTIME_DIR"); d != "" {
		return filepath.Join(d, "vpnway")
	}
	return filepath.Join(os.TempDir(), "vpnway-"+getenv("USER"))
}

// Options controla cómo se construye el comando.
type Options struct {
	Pkexec string // por defecto "pkexec"
	Helper string // por defecto HelperPath
	// Direct ejecuta el helper sin pkexec (cuando ya se es root, o en tests).
	Direct bool
}

// HelperArgv construye la línea de comando completa.
func HelperArgv(o Options, envFile, cwd string, argv []string) []string {
	helper := o.Helper
	if helper == "" {
		helper = HelperPath
	}
	var out []string
	if !o.Direct {
		pk := o.Pkexec
		if pk == "" {
			pk = "pkexec"
		}
		out = append(out, pk)
	}
	out = append(out, helper, "--env-file", envFile, "--cwd", cwd, "--")
	return append(out, argv...)
}

// Prepared es un lanzamiento listo para ejecutarse.
type Prepared struct {
	Argv       []string // comando final (pkexec helper ... -- app)
	AppArgv    []string // comando de la app (tras aislar)
	EnvFile    string
	ProfileDir string
}

// Prepare escribe el entorno, aplica el aislamiento y construye el comando.
func Prepare(o Options, argv []string, isolate bool, env []string, cwd, home, dataDir string, snapFirefox bool) (Prepared, error) {
	if len(argv) == 0 || argv[0] == "" {
		return Prepared{}, errors.New("no hay comando que lanzar")
	}
	p := Prepared{AppArgv: argv}
	if isolate {
		prof := ProfileDir(argv[0], home, dataDir, snapFirefox)
		p.AppArgv, p.ProfileDir = Isolate(argv, prof)
		if p.ProfileDir != "" {
			if err := os.MkdirAll(p.ProfileDir, 0o700); err != nil {
				return Prepared{}, err
			}
		}
	}
	getenv := func(k string) string {
		for _, e := range env {
			if strings.HasPrefix(e, k+"=") {
				return e[len(k)+1:]
			}
		}
		return ""
	}
	f, err := WriteEnvFile(RuntimeDir(getenv), append(append([]string{}, env...), EnvMarker))
	if err != nil {
		return Prepared{}, err
	}
	p.EnvFile = f
	p.Argv = HelperArgv(o, f, cwd, p.AppArgv)
	return p, nil
}

// Command crea el exec.Cmd. Si detach es true la app queda en su propia
// sesión, sin terminal, para lanzarla desde la GUI.
func (p Prepared) Command(detach bool) *exec.Cmd {
	cmd := exec.Command(p.Argv[0], p.Argv[1:]...)
	if detach {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		var discard bytes.Buffer
		cmd.Stdout, cmd.Stderr = &discard, &discard
	} else {
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	}
	return cmd
}

// SnapFirefox indica si Firefox está instalado como snap.
func SnapFirefox(root string) bool {
	_, err := os.Stat(filepath.Join(root, "/snap/bin/firefox"))
	return err == nil
}
