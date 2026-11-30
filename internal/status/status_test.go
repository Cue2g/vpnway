package status

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vpnway/internal/config"
	"vpnway/internal/netinfo"
)

func TestWriteRead(t *testing.T) {
	p := filepath.Join(t.TempDir(), "run", "status.json")
	if _, err := Read(p); !errors.Is(err, ErrNotRunning) {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 29, 18, 0, 0, 0, time.UTC)
	in := Status{Running: true, PID: 42, Mode: config.ModeVPNOnly, Info: netinfo.Info{VPNUp: true, VPNDev: "tun0"}, UpdatedAt: now}
	if err := Write(p, in); err != nil {
		t.Fatal(err)
	}
	out, err := Read(p)
	if err != nil || out.PID != 42 || !out.UpdatedAt.Equal(now) || out.Info.VPNDev != "tun0" {
		t.Fatal(out, err)
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o644 {
		t.Fatal(st.Mode())
	}
	os.WriteFile(p, []byte("{"), 0o644)
	if _, err := Read(p); err == nil || !strings.Contains(err.Error(), "corrupto") {
		t.Fatal(err)
	}
	if _, err := Read(filepath.Dir(p)); err == nil {
		t.Fatal("dir")
	}
}

func TestWriteErrors(t *testing.T) {
	f := filepath.Join(t.TempDir(), "f")
	os.WriteFile(f, nil, 0o644)
	if err := Write(filepath.Join(f, "s.json"), Status{}); err == nil {
		t.Fatal("mkdir")
	}
	if os.Geteuid() != 0 {
		ro := filepath.Join(t.TempDir(), "ro")
		os.Mkdir(ro, 0o555)
		if err := Write(filepath.Join(ro, "s.json"), Status{}); err == nil {
			t.Fatal("ro")
		}
	}
}

func TestAlive(t *testing.T) {
	now := time.Now()
	s := Status{Running: true, UpdatedAt: now.Add(-5 * time.Second)}
	if !s.Alive(now, 10*time.Second) || s.Alive(now, time.Second) {
		t.Fatal("alive")
	}
	s.Running = false
	if s.Alive(now, time.Hour) {
		t.Fatal("stopped")
	}
}

func TestRouteAndDescribe(t *testing.T) {
	up := netinfo.Info{VPNUp: true, VPNName: "TB", VPNDev: "tun0", LANDev: "enp5s0", LANGateway: "192.168.0.1"}
	down := netinfo.Info{LANDev: "enp5s0", LANGateway: "192.168.0.1"}
	none := netinfo.Info{}
	cases := []struct {
		s    Status
		want RouteKind
		text string
	}{
		{Status{}, RouteOff, "apagado"},
		{Status{Running: true, Error: "boom"}, RouteOff, "Error: boom"},
		{Status{Running: true, Applied: true, Mode: config.ModeVPNOnly, Info: up}, RouteVPN, "«TB» (tun0)"},
		{Status{Running: true, Applied: true, Mode: config.ModeVPNOnly, Info: down, KillSwitch: true}, RouteBlocked, "VPN está caída"},
		{Status{Running: true, Applied: true, Mode: config.ModeVPNOnly, Info: down}, RouteDefault, "otra conexión"},
		{Status{Running: true, Applied: true, Mode: config.ModeDirectExcept, Info: up}, RouteDirect, "directo por enp5s0"},
		{Status{Running: true, Applied: true, Mode: config.ModeDirectExcept, Info: none, KillSwitch: true}, RouteBlocked, "No hay conexión directa"},
	}
	for i, c := range cases {
		if c.s.Route() != c.want || !strings.Contains(c.s.Describe(), c.text) {
			t.Errorf("%d: %v %q", i, c.s.Route(), c.s.Describe())
		}
	}
}

func TestPublicIP(t *testing.T) {
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<html>")) }))
	defer bad.Close()
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }))
	defer errSrv.Close()
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("203.0.113.7\n")) }))
	defer good.Close()

	ip, err := PublicIP(good.Client(), []string{"http://127.0.0.1:1", bad.URL, errSrv.URL, good.URL})
	if err != nil || ip != "203.0.113.7" {
		t.Fatal(ip, err)
	}
	if _, err := PublicIP(nil, []string{bad.URL}); err == nil {
		t.Fatal("want error")
	}
	if _, err := PublicIP(nil, nil); err == nil {
		t.Fatal("no services")
	}
}
