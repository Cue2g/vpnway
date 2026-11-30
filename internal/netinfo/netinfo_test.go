package netinfo

import (
	"errors"
	"os"
	"reflect"
	"testing"

	"vpnway/internal/execx"
)

func load(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func mustRoutes(t *testing.T, name string) []Route {
	t.Helper()
	rs, err := ParseRoutes([]byte(load(t, name)))
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

func TestParseRoutesReal(t *testing.T) {
	rs := mustRoutes(t, "route4_vpn.json")
	if len(rs) < 3 {
		t.Fatalf("few routes: %d", len(rs))
	}
	if rs[0].Dst != "default" || rs[0].Dev != "tun0" || rs[0].Metric != 50 {
		t.Fatalf("first route %+v", rs[0])
	}
}

func TestParseRoutesEmptyAndInvalid(t *testing.T) {
	if rs, err := ParseRoutes([]byte("  ")); err != nil || rs != nil {
		t.Fatal("empty")
	}
	if _, err := ParseRoutes([]byte("{nope")); err == nil {
		t.Fatal("invalid should fail")
	}
}

func TestRouteDefaultness(t *testing.T) {
	cases := map[string][2]bool{
		"default":        {true, true},
		"0.0.0.0/0":      {true, true},
		"::/0":           {true, true},
		"0.0.0.0/1":      {false, true},
		"128.0.0.0/1":    {false, true},
		"2000::/3":       {false, true},
		"::/1":           {false, true},
		"8000::/1":       {false, true},
		"10.0.0.0/8":     {false, false},
		"192.168.0.0/24": {false, false},
	}
	for dst, want := range cases {
		r := Route{Dst: dst}
		if r.IsDefault() != want[0] || r.IsDefaultLike() != want[1] {
			t.Errorf("%s: got %v %v", dst, r.IsDefault(), r.IsDefaultLike())
		}
	}
}

func TestSplitTerse(t *testing.T) {
	got := SplitTerse(`My\:VPN:uuid:vpn:enp5s0`)
	want := []string{"My:VPN", "uuid", "vpn", "enp5s0"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
	if got := SplitTerse(`a\\b:c`); got[0] != `a\b` || got[1] != "c" {
		t.Fatalf("%v", got)
	}
}

func TestParseActiveReal(t *testing.T) {
	cs := ParseActive(load(t, "nm_active_openvpn.txt") + "\nbroken-line\n\n")
	if cs[0].Name != "TunnelBear Spain" || cs[0].Type != "vpn" || cs[0].Device != "enp5s0" {
		t.Fatalf("%+v", cs[0])
	}
	vpns := VPNConnections(cs)
	if len(vpns) != 1 {
		t.Fatalf("vpns %v", vpns)
	}
}

func TestParseMulti(t *testing.T) {
	got := ParseMulti("1.1.1.1 | 8.8.8.8\n9.9.9.9\n\n")
	if !reflect.DeepEqual(got, []string{"1.1.1.1", "8.8.8.8", "9.9.9.9"}) {
		t.Fatalf("%v", got)
	}
	if ParseMulti("") != nil {
		t.Fatal("empty")
	}
}

func TestIsTunnelDev(t *testing.T) {
	for _, d := range []string{"tun0", "wg0", "tap1", "ppp0", "proton0", "nordlynx"} {
		if !IsTunnelDev(d) {
			t.Error(d)
		}
	}
	for _, d := range []string{"enp5s0", "wlan0", "docker0", "br-x", "vw-host"} {
		if IsTunnelDev(d) {
			t.Error(d)
		}
	}
}

func TestBuildRealOpenVPN(t *testing.T) {
	info := Build(ParseActive(load(t, "nm_active_openvpn.txt")),
		mustRoutes(t, "route4_vpn.json"), mustRoutes(t, "route6_vpn.json"), "")
	want := Info{
		VPNUp: true, VPNName: "TunnelBear Spain", VPNUUID: "03428223-1fc1-474f-b78c-05c837a5743c",
		VPNType: "vpn", VPNDev: "tun0", VPNGateway: "172.18.11.165", VPNHas6: true,
		LANDev: "enp5s0", LANGateway: "192.168.0.1",
	}
	if !reflect.DeepEqual(info, want) {
		t.Fatalf("\n got %+v\nwant %+v", info, want)
	}
}

func TestBuildNoVPN(t *testing.T) {
	info := Build(ParseActive(load(t, "nm_active_novpn.txt")), mustRoutes(t, "route4_novpn.json"), nil, "")
	if info.VPNUp || info.VPNDev != "" || info.LANDev != "enp5s0" || info.LANGateway != "192.168.0.1" {
		t.Fatalf("%+v", info)
	}
}

func TestBuildPreferredVPN(t *testing.T) {
	active := ParseActive(load(t, "nm_active_openvpn.txt"))
	r4 := mustRoutes(t, "route4_vpn.json")
	if info := Build(active, r4, nil, "03428223-1fc1-474f-b78c-05c837a5743c"); !info.VPNUp {
		t.Fatal("uuid match")
	}
	if info := Build(active, r4, nil, "Otra VPN"); info.VPNUp {
		t.Fatalf("other vpn should be down: %+v", info)
	}
}

func TestBuildWireGuard(t *testing.T) {
	active := []Connection{{"eth", "u1", "802-3-ethernet", "eth0"}, {"wg-casa", "u2", "wireguard", "wg0"}}
	r4 := []Route{
		{Dst: "default", Gateway: "10.0.0.1", Dev: "eth0", Metric: 100},
		{Dst: "0.0.0.0/1", Dev: "wg0", Metric: 50},
	}
	r6 := []Route{{Dst: "default", Gateway: "fe80::1", Dev: "eth0", Metric: 100}}
	info := Build(active, r4, r6, "")
	if !info.VPNUp || info.VPNDev != "wg0" || info.VPNGateway != "" || info.LANDev != "eth0" || info.LANGateway6 != "fe80::1" || info.VPNHas6 {
		t.Fatalf("%+v", info)
	}
}

func TestBuildManualTunnelOutsideNM(t *testing.T) {
	r4 := []Route{
		{Dst: "default", Gateway: "10.8.0.1", Dev: "tun3", Metric: 10},
		{Dst: "default", Gateway: "192.168.1.1", Dev: "wlan0", Metric: 600},
	}
	info := Build(nil, r4, nil, "")
	if !info.VPNUp || info.VPNDev != "tun3" || info.VPNName != "tun3" || info.LANDev != "wlan0" {
		t.Fatalf("%+v", info)
	}
}

func TestBuildVPNWithoutDeviceIsDown(t *testing.T) {
	active := []Connection{{"v", "u", "vpn", "eth0"}}
	r4 := []Route{{Dst: "default", Gateway: "10.0.0.1", Dev: "eth0"}}
	if info := Build(active, r4, nil, ""); info.VPNUp {
		t.Fatalf("%+v", info)
	}
}

func TestInfoKeyChanges(t *testing.T) {
	a := Info{VPNDev: "tun0"}
	b := Info{VPNDev: "tun1"}
	if a.Key() == b.Key() || a.Key() != (Info{VPNDev: "tun0"}).Key() {
		t.Fatal("key")
	}
}

func TestDetectWithFake(t *testing.T) {
	f := execx.NewFake()
	f.On("ip -j -4 route show table main", load(t, "route4_vpn.json"), nil)
	f.On("ip -j -6 route show table main", load(t, "route6_vpn.json"), nil)
	f.On("nmcli -t -f NAME,UUID,TYPE,DEVICE con show --active", load(t, "nm_active_openvpn.txt"), nil)
	f.On("nmcli -t -g IP4.DNS con show 03428223-1fc1-474f-b78c-05c837a5743c", "172.18.11.1\n", nil)
	info, err := Detect(f, "")
	if err != nil {
		t.Fatal(err)
	}
	if !info.VPNUp || info.VPNDev != "tun0" || !reflect.DeepEqual(info.VPNDNS, []string{"172.18.11.1"}) {
		t.Fatalf("%+v", info)
	}
}

func TestDetectErrors(t *testing.T) {
	f := execx.NewFake()
	f.On("ip -j -4 route show table main", "", errors.New("no ip"))
	if _, err := Detect(f, ""); err == nil {
		t.Fatal("want error")
	}
	f = execx.NewFake()
	f.On("ip -j -4 route show table main", "garbage", nil)
	if _, err := Detect(f, ""); err == nil {
		t.Fatal("want parse error")
	}
	// nmcli ausente: se cae a detección por rutas.
	f = execx.NewFake()
	f.On("ip -j -4 route show table main", load(t, "route4_vpn.json"), nil)
	f.On("ip -j -6 route show table main", "", errors.New("no v6"))
	f.On("nmcli *", "", errors.New("no nmcli"))
	info, err := Detect(f, "")
	if err != nil || !info.VPNUp || info.VPNDev != "tun0" || info.VPNDNS != nil {
		t.Fatalf("%+v %v", info, err)
	}
}
