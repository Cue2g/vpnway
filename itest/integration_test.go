//go:build integration

// Pruebas de integración REALES: requieren root, el paquete instalado, el
// servicio en marcha y una VPN conectada. Ejecutar con:
//
//	make itest  # o: sudo env "PATH=$PATH" go test -tags integration -count=1 -v ./itest/
//
// Con VPNWAY_ITEST_KILLSWITCH=1 además desconecta y reconecta la VPN para
// comprobar el kill switch (corta la VPN unos segundos).
package itest

import (
	"context"
	"encoding/binary"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"vpnway/internal/config"
	"vpnway/internal/netns"
	"vpnway/internal/nsenter"
	"vpnway/internal/rules"
	"vpnway/internal/status"
)

var nsPath = netns.Manager{}.Path()

func requireRoot(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("requiere root: ejecuta make itest")
	}
}

func sh(t *testing.T, name string, args ...string) string {
	t.Helper()
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return string(out)
}

// nsClient es un cliente HTTP cuyas conexiones se abren DENTRO del namespace.
func nsClient() *http.Client {
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		var c net.Conn
		err := nsenter.Do(nsPath, func() (e error) {
			// FallbackDelay<0 y tcp4: la conexión se crea en ESTE hilo (dentro del namespace),
			// sin goroutines de "happy eyeballs" que correrían en otros hilos.
			c, e = (&net.Dialer{Timeout: 8 * time.Second, FallbackDelay: -1}).DialContext(ctx, "tcp4", addr)
			return
		})
		return c, err
	}
	return &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DialContext: dial}}
}

func waitStatus(t *testing.T, ok func(status.Status) bool) status.Status {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	var st status.Status
	for time.Now().Before(deadline) {
		st, _ = status.Read(status.Path)
		if st.Alive(time.Now(), 10*time.Second) && ok(st) {
			return st
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatalf("el servicio no llegó al estado esperado: %+v", st)
	return st
}

func setMode(t *testing.T, m config.Mode) status.Status {
	t.Helper()
	c, err := config.Load(config.SystemPath)
	if err != nil {
		t.Fatal(err)
	}
	c.Mode = m
	if err := config.Save(config.SystemPath, c); err != nil {
		t.Fatal(err)
	}
	sh(t, "systemctl", "reload", "vpnway.service")
	return waitStatus(t, func(s status.Status) bool { return s.Mode == m && s.Applied })
}

func ips(t *testing.T) (host, inside string) {
	t.Helper()
	host, err := status.PublicIP(nil, status.IPServices)
	if err != nil {
		t.Fatalf("IP del sistema: %v", err)
	}
	inside, err = status.PublicIP(nsClient(), status.IPServices)
	if err != nil {
		t.Fatalf("IP dentro de vpnway: %v", err)
	}
	return
}

func TestMain(m *testing.M) {
	code := m.Run()
	os.Exit(code)
}

func TestServiceIsUpWithVPN(t *testing.T) {
	requireRoot(t)
	st := waitStatus(t, func(s status.Status) bool { return s.Applied })
	if !st.Info.VPNUp {
		t.Fatal("conecta la VPN antes de ejecutar las pruebas de integración")
	}
	if _, err := os.Stat(nsPath); err != nil {
		t.Fatal("namespace ausente:", err)
	}
	t.Logf("VPN %s por %s, LAN %s vía %s", st.Info.VPNName, st.Info.VPNDev, st.Info.LANDev, st.Info.LANGateway)
}

func TestModesRouteTraffic(t *testing.T) {
	requireRoot(t)
	orig, _ := config.Load(config.SystemPath)
	defer func() {
		config.Save(config.SystemPath, orig)
		exec.Command("systemctl", "reload", "vpnway.service").Run()
	}()

	setMode(t, config.ModeVPNOnly)
	homeIP, vpnIP := ips(t)
	t.Logf("vpn-only: sistema=%s vpnway=%s", homeIP, vpnIP)
	if homeIP == vpnIP {
		t.Fatal("en vpn-only la IP de vpnway debe ser distinta (la de la VPN)")
	}

	setMode(t, config.ModeDirectExcept)
	host2, inside2 := ips(t)
	t.Logf("direct-except: sistema=%s vpnway=%s", host2, inside2)
	if host2 != vpnIP {
		t.Errorf("en direct-except el sistema debe salir por la VPN (%s), sale por %s", vpnIP, host2)
	}
	if inside2 != homeIP {
		t.Errorf("en direct-except vpnway debe salir directo (%s), sale por %s", homeIP, inside2)
	}
}

// dnsQuery construye una consulta DNS mínima (tipo A) para name.
func dnsQuery(id uint16, name string) []byte {
	b := make([]byte, 12)
	binary.BigEndian.PutUint16(b[0:], id)
	binary.BigEndian.PutUint16(b[2:], 0x0100) // RD
	binary.BigEndian.PutUint16(b[4:], 1)      // QDCOUNT
	for _, label := range strings.Split(name, ".") {
		b = append(b, byte(len(label)))
		b = append(b, label...)
	}
	return append(b, 0, 0, 1, 0, 1)
}

func TestDNSProxyInsideNamespace(t *testing.T) {
	requireRoot(t)
	waitStatus(t, func(s status.Status) bool { return s.Applied })
	for _, network := range []string{"udp", "tcp"} {
		var resp []byte
		err := nsenter.Do(nsPath, func() error {
			c, err := net.DialTimeout(network, "127.0.0.53:53", 3*time.Second)
			if err != nil {
				return err
			}
			defer c.Close()
			c.SetDeadline(time.Now().Add(5 * time.Second))
			q := dnsQuery(0x5150, "example.com")
			if network == "tcp" {
				q = append([]byte{byte(len(q) >> 8), byte(len(q))}, q...)
			}
			if _, err := c.Write(q); err != nil {
				return err
			}
			buf := make([]byte, 1500)
			n, err := c.Read(buf)
			resp = buf[:n]
			return err
		})
		if err != nil {
			t.Fatalf("%s: %v", network, err)
		}
		if network == "tcp" {
			resp = resp[2:]
		}
		if len(resp) < 12 || binary.BigEndian.Uint16(resp) != 0x5150 || resp[3]&0x0f != 0 {
			t.Fatalf("%s: respuesta DNS inválida %x", network, resp)
		}
	}
}

func TestHelperRunsAsUserInsideNamespace(t *testing.T) {
	requireRoot(t)
	uid := os.Getenv("SUDO_UID")
	if uid == "" {
		t.Skip("ejecuta con sudo para conocer tu usuario")
	}
	ino, err := nsenter.Inode(nsPath)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/usr/libexec/vpnway/vpnway-exec", "--cwd", "/", "--", "/bin/sh", "-c", "id -u; readlink /proc/self/ns/net")
	cmd.Env = []string{"SUDO_UID=" + uid, "PATH=/usr/bin:/bin"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	lines := strings.Fields(string(out))
	if len(lines) != 2 || lines[0] != uid || lines[1] != "net:["+strconv.FormatUint(ino, 10)+"]" {
		t.Fatalf("salida inesperada: %q (uid %s, ns %d)", out, uid, ino)
	}
}

func TestKillSwitchRouteInstalled(t *testing.T) {
	requireRoot(t)
	st := waitStatus(t, func(s status.Status) bool { return s.Applied })
	if !st.KillSwitch {
		t.Skip("kill switch desactivado en la configuración")
	}
	s := rules.Set(st.Set)
	out := sh(t, "ip", "-4", "route", "show", "table", strconv.Itoa(s.NSTable()))
	if !strings.Contains(out, "unreachable default") {
		t.Fatalf("falta la ruta kill switch:\n%s", out)
	}
}

func TestKillSwitchLive(t *testing.T) {
	requireRoot(t)
	if os.Getenv("VPNWAY_ITEST_KILLSWITCH") != "1" {
		t.Skip("define VPNWAY_ITEST_KILLSWITCH=1 para desconectar la VPN durante la prueba")
	}
	orig, _ := config.Load(config.SystemPath)
	defer func() {
		config.Save(config.SystemPath, orig)
		exec.Command("systemctl", "reload", "vpnway.service").Run()
	}()
	st := setMode(t, config.ModeVPNOnly)
	vpn := st.Info.VPNUUID
	sh(t, "nmcli", "con", "down", vpn)
	defer exec.Command("nmcli", "con", "up", vpn).Run()
	waitStatus(t, func(s status.Status) bool { return !s.Info.VPNUp && s.Applied })
	if ip, err := status.PublicIP(nsClient(), status.IPServices); err == nil {
		t.Fatalf("con la VPN caída vpnway NO debe tener salida, pero salió con %s", ip)
	}
	sh(t, "nmcli", "con", "up", vpn)
	waitStatus(t, func(s status.Status) bool { return s.Info.VPNUp && s.Applied })
	if _, err := status.PublicIP(nsClient(), status.IPServices); err != nil {
		t.Fatalf("tras reconectar la VPN, vpnway debería volver a tener salida: %v", err)
	}
}

func TestStopLeavesNoTrace(t *testing.T) {
	requireRoot(t)
	sh(t, "systemctl", "stop", "vpnway.service")
	defer func() {
		sh(t, "systemctl", "start", "vpnway.service")
		waitStatus(t, func(s status.Status) bool { return s.Applied })
	}()
	for _, fam := range []string{"-4", "-6"} {
		out := sh(t, "ip", "-j", fam, "rule", "show")
		prefs, _ := rules.ParsePrefs([]byte(out))
		for _, p := range prefs {
			if rules.SetA.OwnsPref(p) || rules.SetB.OwnsPref(p) {
				t.Errorf("queda la regla %s pref %d", fam, p)
			}
		}
	}
	if err := exec.Command("nft", "list", "table", "ip", rules.NFTTable).Run(); err == nil {
		t.Error("queda la tabla nft vpnway")
	}
}
