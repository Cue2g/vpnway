// Package desktop lee las aplicaciones instaladas (.desktop según la
// especificación freedesktop) y genera lanzadores "vía vpnway".
package desktop

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"vpnway/internal/config"
)

// Entry es una aplicación instalada.
type Entry struct {
	ID         string // nombre del fichero sin .desktop
	Path       string
	Name       string
	Comment    string
	Exec       string
	Icon       string
	Categories string
	Terminal   bool
	NoDisplay  bool
	Type       string
}

// unescape aplica los escapes de valores de la especificación (\s \n \t \r \\).
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			switch s[i] {
			case 's':
				b.WriteByte(' ')
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'r':
				b.WriteByte('\r')
			case '\\':
				b.WriteString(`\\`) // se resuelve al partir Exec
			default:
				b.WriteByte('\\')
				b.WriteByte(s[i])
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// Parse lee el grupo [Desktop Entry]. locale (p. ej. "es_ES") elige Name[...] traducido.
func Parse(r io.Reader, locale string) (Entry, error) {
	var e Entry
	langs := localeKeys(locale)
	best := map[string]int{} // clave -> prioridad de la traducción usada
	in := false
	found := false
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			in = line == "[Desktop Entry]"
			found = found || in
			continue
		}
		if !in {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), unescape(strings.TrimSpace(v))
		base, prio := k, 0
		if i := strings.IndexByte(k, '['); i > 0 && strings.HasSuffix(k, "]") {
			base = k[:i]
			prio = -1
			for j, l := range langs {
				if k[i+1:len(k)-1] == l {
					prio = len(langs) - j
				}
			}
			if prio < 0 {
				continue
			}
		}
		if p, seen := best[base]; seen && p > prio {
			continue
		}
		best[base] = prio
		switch base {
		case "Name":
			e.Name = v
		case "Comment":
			e.Comment = v
		case "Exec":
			e.Exec = v
		case "Icon":
			e.Icon = v
		case "Categories":
			e.Categories = v
		case "Type":
			e.Type = v
		case "Terminal":
			e.Terminal = v == "true"
		case "NoDisplay", "Hidden":
			e.NoDisplay = e.NoDisplay || v == "true"
		}
	}
	if err := sc.Err(); err != nil {
		return e, err
	}
	if !found {
		return e, errors.New("no hay grupo [Desktop Entry]")
	}
	return e, nil
}

// localeKeys devuelve las variantes de un locale de más a menos específica.
func localeKeys(locale string) []string {
	locale, _, _ = strings.Cut(locale, ".")
	locale, _, _ = strings.Cut(locale, "@")
	if locale == "" || locale == "C" || locale == "POSIX" {
		return nil
	}
	out := []string{locale}
	if l, _, ok := strings.Cut(locale, "_"); ok {
		out = append(out, l)
	}
	return out
}

// SplitExec parte una línea Exec en argumentos, quitando los códigos de campo (%u, %F...).
func SplitExec(s string) ([]string, error) {
	var args []string
	var cur strings.Builder
	inArg, quoted := false, false
	flush := func() {
		if inArg {
			args = append(args, cur.String())
		}
		cur.Reset()
		inArg = false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quoted && c == '\\' && i+1 < len(s):
			i++
			cur.WriteByte(s[i])
		case c == '"':
			quoted = !quoted
			inArg = true
		case !quoted && (c == ' ' || c == '\t'):
			flush()
		case c == '%' && i+1 < len(s):
			i++
			if s[i] == '%' {
				cur.WriteByte('%')
				inArg = true
			}
			// otros códigos de campo se eliminan
		default:
			cur.WriteByte(c)
			inArg = true
		}
	}
	if quoted {
		return nil, fmt.Errorf("comillas sin cerrar en %q", s)
	}
	flush()
	var out []string
	for _, a := range args {
		if a != "" {
			out = append(out, a)
		}
	}
	return out, nil
}

// JoinExec es la operación inversa: une argumentos citando los que lo necesitan.
func JoinExec(argv []string) string {
	parts := make([]string, len(argv))
	for i, a := range argv {
		if a == "" || strings.ContainsAny(a, " \t\"\\`$%") {
			r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", `$`, `\$`, `%`, `%%`)
			parts[i] = `"` + r.Replace(a) + `"`
		} else {
			parts[i] = a
		}
	}
	return strings.Join(parts, " ")
}

// DataDirs devuelve los directorios de datos XDG, de mayor a menor prioridad.
func DataDirs(getenv func(string) string) []string {
	var dirs []string
	if h := getenv("XDG_DATA_HOME"); h != "" {
		dirs = append(dirs, h)
	} else if home := getenv("HOME"); home != "" {
		dirs = append(dirs, filepath.Join(home, ".local/share"))
	}
	sys := getenv("XDG_DATA_DIRS")
	if sys == "" {
		sys = "/usr/local/share:/usr/share"
	}
	var out []string
	seen := map[string]bool{}
	for _, d := range append(dirs, strings.Split(sys, ":")...) {
		if d == "" {
			continue
		}
		d = filepath.Clean(d)
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return out
}

// LauncherPrefix es el prefijo de los lanzadores que genera vpnway.
const LauncherPrefix = "vpnway-"

// Scan busca aplicaciones visibles en <dir>/applications. El primer ID encontrado gana.
func Scan(dataDirs []string, locale string) []Entry {
	seen := map[string]bool{}
	var out []Entry
	for _, d := range dataDirs {
		root := filepath.Join(d, "applications")
		filepath.WalkDir(root, func(p string, de os.DirEntry, err error) error {
			if err != nil || de.IsDir() || !strings.HasSuffix(p, ".desktop") {
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			id := strings.TrimSuffix(strings.ReplaceAll(rel, string(filepath.Separator), "-"), ".desktop")
			if seen[id] {
				return nil
			}
			seen[id] = true
			f, err := os.Open(p)
			if err != nil {
				return nil
			}
			e, err := Parse(f, locale)
			f.Close()
			if err != nil || e.NoDisplay || e.Exec == "" || (e.Type != "" && e.Type != "Application") ||
				strings.HasPrefix(id, LauncherPrefix) || id == "vpnway" {
				return nil
			}
			e.ID, e.Path = id, p
			out = append(out, e)
			return nil
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// ToApp convierte una entrada en una App de vpnway.
func (e Entry) ToApp() (config.App, error) {
	argv, err := SplitExec(e.Exec)
	if err != nil {
		return config.App{}, err
	}
	if len(argv) == 0 {
		return config.App{}, errors.New("Exec vacío")
	}
	return config.App{ID: config.Slug(e.ID), Name: e.Name, Exec: JoinExec(argv), Icon: e.Icon, Desktop: e.Path, Isolate: true}, nil
}

var iconSizes = []string{"scalable", "256x256", "512x512", "128x128", "96x96", "64x64", "48x48", "32x32"}

// ResolveIcon encuentra el fichero de un icono por nombre (o lo devuelve si ya es ruta).
func ResolveIcon(icon string, dataDirs []string) string {
	if icon == "" {
		return ""
	}
	if filepath.IsAbs(icon) {
		if _, err := os.Stat(icon); err == nil {
			return icon
		}
		return ""
	}
	exts := []string{".svg", ".png"}
	for _, d := range dataDirs {
		for _, theme := range []string{"hicolor", "Adwaita", "Yaru"} {
			for _, size := range iconSizes {
				for _, ext := range exts {
					p := filepath.Join(d, "icons", theme, size, "apps", icon+ext)
					if _, err := os.Stat(p); err == nil {
						return p
					}
				}
			}
		}
		for _, ext := range exts {
			p := filepath.Join(d, "pixmaps", icon+ext)
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	return ""
}

// LauncherContent genera un .desktop que abre la app a través de vpnway.
func LauncherContent(app config.App, vpnwayBin, label string) string {
	icon := app.Icon
	if icon == "" {
		icon = "vpnway"
	}
	return fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=%s (%s)
Comment=Abrir %s %s
Exec=%s run --app %s
Icon=%s
Categories=Network;
Terminal=false
X-vpnway-App=%s
`, app.Name, label, app.Name, strings.ToLower(label), vpnwayBin, app.ID, icon, app.ID)
}

// LauncherPath devuelve la ruta del lanzador de una app.
func LauncherPath(dir, id string) string {
	return filepath.Join(dir, LauncherPrefix+id+".desktop")
}

// WriteLauncher escribe el lanzador en dir (normalmente ~/.local/share/applications).
func WriteLauncher(dir string, app config.App, vpnwayBin, label string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	p := LauncherPath(dir, app.ID)
	return p, os.WriteFile(p, []byte(LauncherContent(app, vpnwayBin, label)), 0o644)
}

// RemoveLauncher borra el lanzador (sin error si no existía).
func RemoveLauncher(dir, id string) error {
	err := os.Remove(LauncherPath(dir, id))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
