package rules

import (
	"errors"
	"flag"
	"os"
	"strconv"
	"strings"
	"testing"

	"vpnway/internal/config"
	"vpnway/internal/execx"
	"vpnway/internal/netinfo"
)

var update = flag.Bool("update", false, "regenera los ficheros golden")

var realInfo = netinfo.Info{
	VPNUp: true, VPNName: "TunnelBear Spain", VPNType: "vpn", VPNDev: "tun0",
	VPNGateway: "172.18.11.165", VPNDNS: []string{"172.18.11.1"}, VPNHas6: true,
	LANDev: "enp5s0", LANGateway: "192.168.0.1",
}

func render(p Plan) string {
	var b strings.Builder
	for _, c := range p.Commands {
		b.WriteString(strings.Join(c, " "))
		b.WriteByte('\n')
	}
	return b.String()
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := "testdata/" + name + ".golden"
	if *update {
		os.MkdirAll("testdata", 0o755)
		os.WriteFile(path, []byte(got), 0o644)
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (ejecuta go test -update)", err)
	}
	if string(want) != got {
		t.Fatalf("%s distinto:\n--- got\n%s\n--- want\n%s", name, got, want)
	}
}

func TestSetHelpers(t *testing.T) {
	if SetA.Other() != SetB || SetB.Other() != SetA {
		t.Fatal("other")
	}
	if SetA.Pref() != 5200 || SetB.Pref() != 5210 || SetA.NSTable() != 5151 || SetA.HostTable() != 5152 ||
		SetB.NSTable() != 5161 || SetB.HostTable() != 5162 {
		t.Fatal("numbers")
	}
	if !SetA.OwnsPref(5209) || SetA.OwnsPref(5210) || !SetB.OwnsPref(5210) || SetB.OwnsPref(5199) {
		t.Fatal("owns")
	}
}

func TestNFTScript(t *testing.T) {
	golden(t, "nft", NFTScript())
}

func TestBuildGolden(t *testing.T) {
	down := realInfo
	down.VPNUp, down.VPNDev, down.VPNGateway, down.VPNDNS = false, "", "", nil
	v6 := realInfo
	v6.LANGateway6 = "fe80::1"
	v6.VPNDNS = []string{"10.0.0.1", "fd00::53", "10.0.0.2", "10.0.0.3", "10.0.0.4", "10.0.0.5", "10.0.0.6"}
	noGw := realInfo
	noGw.VPNGateway = ""
	cases := []struct {
		name string
		cfg  config.Config
		info netinfo.Info
		set  Set
	}{
		{"vpnonly_up", config.Default(), realInfo, SetA},
		{"vpnonly_up_setB", config.Default(), realInfo, SetB},
		{"vpnonly_down", config.Default(), down, SetA},
		{"vpnonly_nolan_nokill", config.Config{Mode: config.ModeVPNOnly}, noGw, SetA},
		{"vpnonly_v6_manydns", config.Default(), v6, SetA},
		{"direct_up", config.Config{Mode: config.ModeDirectExcept, KillSwitch: true, AllowLAN: true}, realInfo, SetA},
		{"direct_nolan_nokill", config.Config{Mode: config.ModeDirectExcept}, realInfo, SetB},
		{"direct_no_lan_gw", config.Config{Mode: config.ModeDirectExcept, KillSwitch: true}, netinfo.Info{}, SetA},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := Build(c.cfg, c.info, c.set)
			if p.Set != c.set || p.NFT != NFTScript() {
				t.Fatal("plan meta")
			}
			golden(t, "plan_"+c.name, render(p))
		})
	}
}

func TestBuildInvariants(t *testing.T) {
	// Pase lo que pase, ninguna regla sale del rango de su juego y con kill switch siempre hay unreachable.
	infos := []netinfo.Info{realInfo, {}, {LANDev: "eth0", LANGateway: "10.0.0.1"}}
	for _, mode := range []config.Mode{config.ModeVPNOnly, config.ModeDirectExcept} {
		for _, info := range infos {
			for _, s := range []Set{SetA, SetB} {
				p := Build(config.Config{Mode: mode, KillSwitch: true, AllowLAN: true}, info, s)
				hasKill := false
				for _, c := range p.Commands {
					j := strings.Join(c, " ")
					if strings.Contains(j, "rule add pref") {
						var pref int
						for i := range c {
							if c[i] == "pref" {
								pref = atoi(c[i+1])
							}
						}
						if !s.OwnsPref(pref) {
							t.Fatalf("%s pref fuera de rango: %s", mode, j)
						}
					}
					if strings.Contains(j, "-4 route replace unreachable default") && strings.HasSuffix(j, itoa(s.NSTable())) {
						hasKill = true
					}
				}
				if !hasKill {
					t.Fatalf("%s %v sin kill switch", mode, info)
				}
			}
		}
	}
}

func atoi(s string) int   { n, _ := strconv.Atoi(s); return n }
func itoa(n int) string   { return strconv.Itoa(n) }
func fmtInt(n int) string { return strconv.Itoa(n) }

func TestParsePrefs(t *testing.T) {
	real := `[{"priority":0,"src":"all","table":"local"},{"priority":32766,"src":"all","table":"main"},{"priority":32767,"src":"all","table":"default"}]`
	p, err := ParsePrefs([]byte(real))
	if err != nil || len(p) != 3 || p[1] != 32766 {
		t.Fatal(p, err)
	}
	if p, err := ParsePrefs([]byte("\n")); p != nil || err != nil {
		t.Fatal("empty")
	}
	if _, err := ParsePrefs([]byte("x")); err == nil {
		t.Fatal("invalid")
	}
}

func TestActiveSet(t *testing.T) {
	if _, ok := ActiveSet([]int{0, 32766}); ok {
		t.Fatal("none")
	}
	if s, ok := ActiveSet([]int{0, 5201}); !ok || s != SetA {
		t.Fatal("A")
	}
	if s, ok := ActiveSet([]int{0, 5219}); !ok || s != SetB {
		t.Fatal("B")
	}
}

func TestNeedsForward(t *testing.T) {
	cases := map[string]bool{
		"-P FORWARD ACCEPT\n":                                     false,
		"-P FORWARD DROP\n":                                       true,
		"-P FORWARD ACCEPT\n-A FORWARD -j DOCKER-USER\n":          true,
		"-P FORWARD ACCEPT\n-A FORWARD -j ufw-before-forward\n":   true,
		"-P FORWARD ACCEPT\n-A FORWARD -s 1.2.3.4/32 -j REJECT\n": true,
		"-P FORWARD ACCEPT\n-A FORWARD -s 1.2.3.4/32 -j DROP\n":   true,
	}
	for in, want := range cases {
		if NeedsForward(in) != want {
			t.Errorf("%q", in)
		}
	}
}

// fakeSystem simula el estado de `ip rule` para comprobar Apply/Remove de forma realista.
type fakeSystem struct {
	*execx.Fake
	prefs4, prefs6 []int
	failOn         string
}

func newFakeSystem(p4 ...int) *fakeSystem {
	fs := &fakeSystem{Fake: execx.NewFake(), prefs4: append([]int{0, 32766, 32767}, p4...), prefs6: []int{0, 32766}}
	fs.Handler = func(line, _ string) (string, error, bool) {
		if fs.failOn != "" && strings.HasPrefix(line, fs.failOn) {
			return "", errors.New("fallo simulado"), true
		}
		f := strings.Fields(line)
		if len(f) >= 4 && f[0] == "ip" && f[1] == "-j" && f[3] == "rule" {
			ps := fs.prefs4
			if f[2] == "-6" {
				ps = fs.prefs6
			}
			var parts []string
			for _, p := range ps {
				parts = append(parts, `{"priority":`+fmtInt(p)+`}`)
			}
			return "[" + strings.Join(parts, ",") + "]", nil, true
		}
		if len(f) >= 6 && f[0] == "ip" && f[2] == "rule" {
			ps := &fs.prefs4
			if f[1] == "-6" {
				ps = &fs.prefs6
			}
			p := atoi(f[5])
			switch f[3] {
			case "add":
				*ps = append(*ps, p)
			case "del":
				for i, x := range *ps {
					if x == p {
						*ps = append((*ps)[:i], (*ps)[i+1:]...)
						break
					}
				}
			}
			return "", nil, true
		}
		return "", nil, false
	}
	return fs
}

func ours(ps []int) []int {
	var out []int
	for _, p := range ps {
		if SetA.OwnsPref(p) || SetB.OwnsPref(p) {
			out = append(out, p)
		}
	}
	return out
}

func TestApplyFreshUsesSetAAndNFT(t *testing.T) {
	fs := newFakeSystem()
	plan, err := Manager{R: fs}.Apply(config.Default(), realInfo)
	if err != nil || plan.Set != SetA {
		t.Fatal(plan.Set, err)
	}
	for _, p := range ours(fs.prefs4) {
		if !SetA.OwnsPref(p) {
			t.Fatal("pref", p)
		}
	}
	found := false
	for _, c := range fs.Calls {
		if c.Line == "nft -f -" && c.Stdin == NFTScript() {
			found = true
		}
	}
	if !found {
		t.Fatal("nft not applied")
	}
}

func TestApplySwitchesSetsWithoutGap(t *testing.T) {
	fs := newFakeSystem()
	m := Manager{R: fs}
	m.Apply(config.Default(), realInfo)
	fs.Reset()
	plan, err := m.Apply(config.Default(), realInfo)
	if err != nil || plan.Set != SetB {
		t.Fatal(plan.Set, err)
	}
	// Las reglas nuevas (B) se añaden antes de borrar las viejas (A).
	lines := fs.Lines()
	firstAddB, firstDelA := -1, -1
	for i, l := range lines {
		if strings.Contains(l, "rule add pref 521") && firstAddB < 0 {
			firstAddB = i
		}
		if strings.Contains(l, "rule del pref 520") && firstDelA < 0 {
			firstDelA = i
		}
	}
	if firstAddB < 0 || firstDelA < 0 || firstAddB > firstDelA {
		t.Fatalf("orden incorrecto add=%d del=%d\n%s", firstAddB, firstDelA, strings.Join(lines, "\n"))
	}
	for _, p := range ours(fs.prefs4) {
		if !SetB.OwnsPref(p) {
			t.Fatalf("quedan reglas de A: %v", fs.prefs4)
		}
	}
	// Tercera vez vuelve a A.
	if plan, _ := m.Apply(config.Default(), realInfo); plan.Set != SetA {
		t.Fatal("back to A")
	}
}

func TestApplyFailureRollsBackNewSetKeepsOld(t *testing.T) {
	fs := newFakeSystem()
	m := Manager{R: fs}
	m.Apply(config.Default(), realInfo) // A activo
	before := ours(fs.prefs4)
	fs.failOn = "ip -4 rule add pref 5219"
	if _, err := m.Apply(config.Default(), realInfo); err == nil {
		t.Fatal("want error")
	}
	after := ours(fs.prefs4)
	if fmtList(before) != fmtList(after) {
		t.Fatalf("antes %v después %v", before, after)
	}
}

func fmtList(ps []int) string {
	s := ""
	for _, p := range ps {
		s += fmtInt(p) + " "
	}
	return s
}

func TestApplyNFTFailureRollsBack(t *testing.T) {
	fs := newFakeSystem()
	fs.failOn = "nft -f -"
	if _, err := (Manager{R: fs}).Apply(config.Default(), realInfo); err == nil {
		t.Fatal("want error")
	}
	if len(ours(fs.prefs4)) != 0 {
		t.Fatal("rules left", fs.prefs4)
	}
}

func TestApplyFlushErrorsIgnored(t *testing.T) {
	fs := newFakeSystem()
	fs.failOn = "ip -4 route flush"
	if _, err := (Manager{R: fs}).Apply(config.Default(), realInfo); err != nil {
		t.Fatal(err)
	}
}

func TestApplyCleansLeftoversOfTargetSet(t *testing.T) {
	// Hay una regla huérfana de A (5209) sin el resto: A se considera activo -> se usa B y se borra A.
	fs := newFakeSystem(5209)
	plan, err := (Manager{R: fs}).Apply(config.Default(), realInfo)
	if err != nil || plan.Set != SetB {
		t.Fatal(plan.Set, err)
	}
	for _, p := range fs.prefs4 {
		if p == 5209 {
			t.Fatal("orphan left")
		}
	}
}

func TestEnsureForward(t *testing.T) {
	f := execx.NewFake()
	f.On("iptables -S FORWARD", "-P FORWARD ACCEPT\n", nil)
	if err := (Manager{R: f}).EnsureForward(); err != nil || len(f.Lines()) != 1 {
		t.Fatal("no need", f.Lines())
	}

	f = execx.NewFake()
	f.On("iptables -S FORWARD", "-P FORWARD DROP\n-A FORWARD -j DOCKER-USER\n", nil)
	f.On("iptables -C *", "", errors.New("no existe"))
	if err := (Manager{R: f}).EnsureForward(); err != nil {
		t.Fatal(err)
	}
	ins := 0
	for _, l := range f.Lines() {
		if strings.HasPrefix(l, "iptables -I FORWARD 1 ") {
			ins++
		}
	}
	if ins != 2 {
		t.Fatal(f.Lines())
	}

	f = execx.NewFake()
	f.On("iptables -S FORWARD", "-P FORWARD DROP\n", nil) // -C ok: ya existen
	(Manager{R: f}).EnsureForward()
	for _, l := range f.Lines() {
		if strings.HasPrefix(l, "iptables -I") {
			t.Fatal("idempotente")
		}
	}

	f = execx.NewFake()
	f.On("iptables -S FORWARD", "-P FORWARD DROP\n", nil)
	f.On("iptables -C *", "", errors.New("no"))
	f.On("iptables -I *", "", errors.New("perm"))
	if err := (Manager{R: f}).EnsureForward(); err == nil {
		t.Fatal("want error")
	}

	f = execx.NewFake()
	f.On("iptables -S FORWARD", "", errors.New("sin iptables"))
	if err := (Manager{R: f}).EnsureForward(); err != nil {
		t.Fatal("missing iptables is fine")
	}
}

func TestApplyForwardFailureRollsBack(t *testing.T) {
	fs := newFakeSystem()
	fs.On("iptables -S FORWARD", "-P FORWARD DROP\n", nil)
	fs.On("iptables -C *", "", errors.New("no"))
	fs.On("iptables -I *", "", errors.New("perm"))
	if _, err := (Manager{R: fs}).Apply(config.Default(), realInfo); err == nil {
		t.Fatal("want error")
	}
	if len(ours(fs.prefs4)) != 0 {
		t.Fatal("rules left")
	}
}

func TestRemove(t *testing.T) {
	fs := newFakeSystem()
	m := Manager{R: fs}
	m.Apply(config.Default(), realInfo)
	fs.Reset()
	if err := m.Remove(); err != nil {
		t.Fatal(err)
	}
	if len(ours(fs.prefs4)) != 0 || len(ours(fs.prefs6)) != 0 {
		t.Fatal("left", fs.prefs4, fs.prefs6)
	}
	got := strings.Join(fs.Lines(), "\n")
	for _, want := range []string{"nft delete table ip vpnway", "ip -4 route flush table 5151", "ip -6 route flush table 5162", "iptables -D FORWARD -i vw-host"} {
		if !strings.Contains(got, want) {
			t.Fatal("missing", want)
		}
	}
}

func TestRemoveReportsStuckRule(t *testing.T) {
	fs := newFakeSystem(5203)
	fs.failOn = "ip -4 rule del"
	if err := (Manager{R: fs}).Remove(); err == nil || !strings.Contains(err.Error(), "5203") {
		t.Fatal(err)
	}
}

func TestPrefsWithBrokenIP(t *testing.T) {
	f := execx.NewFake()
	f.On("ip -j *", "", errors.New("x"))
	if p := (Manager{R: f}).prefs("-4"); p != nil {
		t.Fatal(p)
	}
}
