// Package packaging valida los ficheros del paquete .deb antes de construirlo.
package packaging

import (
	"encoding/xml"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"vpnway/internal/config"
	"vpnway/internal/desktop"
	"vpnway/internal/gui"
	"vpnway/internal/launcher"
)

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestControlFields(t *testing.T) {
	c := read(t, "DEBIAN/control.in")
	for _, f := range []string{"Package: vpnway", "Version: @VERSION@", "Architecture: @ARCH@", "Installed-Size: @SIZE@", "Maintainer: ", "Depends: ", "Description: "} {
		if !strings.Contains(c, f) {
			t.Errorf("control sin %q", f)
		}
	}
	for _, dep := range []string{"iproute2", "nftables", "network-manager", "pkexec", "polkitd", "libxxf86vm1"} {
		if !strings.Contains(c, dep) {
			t.Errorf("falta dependencia %s", dep)
		}
	}
	// Las líneas de continuación de la descripción empiezan por espacio.
	lines := strings.Split(strings.TrimRight(c, "\n"), "\n")
	inDesc := false
	for _, l := range lines {
		if strings.HasPrefix(l, "Description:") {
			inDesc = true
			continue
		}
		if inDesc && !strings.HasPrefix(l, " ") {
			t.Fatalf("línea de descripción mal formada: %q", l)
		}
	}
	if !strings.HasSuffix(c, "\n") {
		t.Fatal("control debe terminar en salto de línea")
	}
}

func TestConffilesExist(t *testing.T) {
	for _, l := range strings.Fields(read(t, "DEBIAN/conffiles")) {
		if _, err := os.Stat(filepath.Join("root", l)); err != nil {
			t.Errorf("conffile %s no existe en root/", l)
		}
	}
}

func TestDefaultConfigIsValid(t *testing.T) {
	c, err := config.Load("root/etc/vpnway/config.json")
	if err != nil || c != config.Default() {
		t.Fatal(c, err)
	}
}

func TestScriptsSyntaxAndPermissions(t *testing.T) {
	scripts := []string{"DEBIAN/postinst", "DEBIAN/prerm", "DEBIAN/postrm", "root/usr/lib/NetworkManager/dispatcher.d/90-vpnway"}
	for _, s := range scripts {
		st, err := os.Stat(s)
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm() != 0o755 {
			t.Errorf("%s: permisos %v, deben ser 0755", s, st.Mode().Perm())
		}
		if !strings.HasPrefix(read(t, s), "#!/bin/sh\n") {
			t.Errorf("%s: debe empezar por #!/bin/sh", s)
		}
		for _, sh := range []string{"sh", "dash"} {
			if _, err := exec.LookPath(sh); err != nil {
				continue
			}
			if out, err := exec.Command(sh, "-n", s).CombinedOutput(); err != nil {
				t.Errorf("%s -n %s: %v %s", sh, s, err, out)
			}
		}
		if _, err := exec.LookPath("shellcheck"); err == nil {
			if out, err := exec.Command("shellcheck", "-s", "sh", s).CombinedOutput(); err != nil {
				t.Errorf("shellcheck %s: %s", s, out)
			}
		}
	}
}

func TestDispatcherOnlyReloads(t *testing.T) {
	// Ejecuta el dispatcher con un systemctl falso y comprueba qué hace.
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	os.WriteFile(filepath.Join(dir, "systemctl"), []byte("#!/bin/sh\necho \"$@\" >> "+log+"\n"), 0o755)
	for _, ev := range []struct {
		action string
		reload bool
	}{{"vpn-up", true}, {"vpn-down", true}, {"up", true}, {"pre-up", false}, {"hostname", false}} {
		os.Remove(log)
		cmd := exec.Command("root/usr/lib/NetworkManager/dispatcher.d/90-vpnway", "tun0", ev.action)
		cmd.Env = []string{"PATH=" + dir + ":/usr/bin:/bin"}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(ev.action, err, string(out))
		}
		b, _ := os.ReadFile(log)
		if got := strings.TrimSpace(string(b)) == "reload vpnway.service"; got != ev.reload {
			t.Errorf("%s: reload=%v (%q)", ev.action, got, b)
		}
	}
}

func TestSystemdUnit(t *testing.T) {
	u := read(t, "root/usr/lib/systemd/system/vpnway.service")
	for _, want := range []string{"ExecStart=/usr/bin/vpnway daemon", "ExecReload=/bin/kill -HUP $MAINPID", "RuntimeDirectory=vpnway", "WantedBy=multi-user.target", "CAP_SYS_ADMIN", "CAP_NET_ADMIN"} {
		if !strings.Contains(u, want) {
			t.Errorf("unidad sin %q", want)
		}
	}
	// Opciones que crean un namespace de montaje romperían `ip netns add`.
	for _, bad := range []string{"ProtectSystem", "ProtectHome", "PrivateTmp", "PrivateMounts", "ReadOnlyPaths", "TemporaryFileSystem"} {
		if strings.Contains(u, bad) {
			t.Errorf("la unidad no debe usar %s", bad)
		}
	}
	if _, err := exec.LookPath("systemd-analyze"); err == nil {
		// verify necesita que los ExecStart existan; se comprueba solo la sintaxis general.
		out, _ := exec.Command("systemd-analyze", "verify", "--man=no", "root/usr/lib/systemd/system/vpnway.service").CombinedOutput()
		for _, l := range strings.Split(string(out), "\n") {
			if strings.Contains(l, "Unknown key") || strings.Contains(l, "Unknown section") || strings.Contains(l, "Failed to parse") {
				t.Errorf("systemd-analyze: %s", l)
			}
		}
	}
}

type policy struct {
	XMLName xml.Name `xml:"policyconfig"`
	Actions []struct {
		ID       string `xml:"id,attr"`
		Defaults struct {
			Any      string `xml:"allow_any"`
			Inactive string `xml:"allow_inactive"`
			Active   string `xml:"allow_active"`
		} `xml:"defaults"`
		Annotate []struct {
			Key   string `xml:"key,attr"`
			Value string `xml:",chardata"`
		} `xml:"annotate"`
	} `xml:"action"`
}

func TestPolkitPolicy(t *testing.T) {
	var p policy
	if err := xml.Unmarshal([]byte(read(t, "root/usr/share/polkit-1/actions/org.vpnway.policy")), &p); err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, a := range p.Actions {
		path := ""
		for _, an := range a.Annotate {
			if an.Key == "org.freedesktop.policykit.exec.path" {
				path = an.Value
			}
		}
		switch a.ID {
		case "org.vpnway.exec":
			found[a.ID] = true
			if path != launcher.HelperPath || a.Defaults.Active != "yes" || a.Defaults.Any != "no" || a.Defaults.Inactive != "no" {
				t.Errorf("exec: %+v %s", a.Defaults, path)
			}
		case "org.vpnway.admin":
			found[a.ID] = true
			if path != "/usr/bin/vpnway" || !strings.HasPrefix(a.Defaults.Active, "auth_admin") || !strings.HasPrefix(a.Defaults.Any, "auth_admin") {
				t.Errorf("admin: %+v %s", a.Defaults, path)
			}
		}
	}
	if !found["org.vpnway.exec"] || !found["org.vpnway.admin"] {
		t.Fatal(found)
	}
}

func TestDesktopEntryAndIcon(t *testing.T) {
	f, err := os.Open("root/usr/share/applications/vpnway.desktop")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	e, err := desktop.Parse(f, "")
	if err != nil || e.Exec != "/usr/bin/vpnway gui" || e.Icon != "vpnway" || e.Type != "Application" || e.Name != "vpnway" {
		t.Fatalf("%+v %v", e, err)
	}
	if svg := read(t, "root/usr/share/icons/hicolor/scalable/apps/vpnway.svg"); svg != gui.AppIconSVG {
		t.Fatal("el icono instalado no coincide con gui.AppIconSVG (ejecuta make icon)")
	}
}
