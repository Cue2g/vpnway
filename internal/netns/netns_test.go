package netns

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vpnway/internal/execx"
)

func fakeRoot(t *testing.T, ns, ifc bool) string {
	t.Helper()
	root := t.TempDir()
	if ns {
		os.MkdirAll(filepath.Join(root, "run/netns"), 0o755)
		os.WriteFile(filepath.Join(root, "run/netns", Name), nil, 0o644)
	}
	if ifc {
		os.MkdirAll(filepath.Join(root, "sys/class/net", HostIf), 0o755)
	}
	return root
}

func TestSetupCommandsFresh(t *testing.T) {
	c := SetupCommands(false, false)
	if strings.Join(c[0], " ") != "ip netns add vpnway" || c[1][2] != "add" || c[1][3] != HostIf {
		t.Fatalf("%v", c[:2])
	}
	last := strings.Join(c[len(c)-1], " ")
	if last != "sysctl -q -w net.ipv4.ip_forward=1" {
		t.Fatal(last)
	}
}

func TestSetupCommandsNSWithoutIfRecreatesVeth(t *testing.T) {
	c := SetupCommands(true, false)
	if c[0][1] != "link" || c[0][2] != "add" {
		t.Fatalf("%v", c[0])
	}
}

func TestSetupCommandsMissingNSForcesVeth(t *testing.T) {
	// Si el namespace no existe, el veth tampoco sirve: hay que crear ambos.
	c := SetupCommands(false, true)
	if c[1][2] != "add" {
		t.Fatalf("%v", c[1])
	}
}

func TestSetupCommandsExistingIsOnlyReconfigure(t *testing.T) {
	for _, c := range SetupCommands(true, true) {
		j := strings.Join(c, " ")
		if strings.Contains(j, "netns add") || strings.Contains(j, "link add") {
			t.Fatal("should not recreate:", j)
		}
	}
}

func TestEnsureRunsAll(t *testing.T) {
	f := execx.NewFake()
	m := Manager{R: f, Root: fakeRoot(t, true, true)}
	if err := m.Ensure(); err != nil {
		t.Fatal(err)
	}
	if len(f.Lines()) != len(SetupCommands(true, true)) {
		t.Fatal(f.Lines())
	}
}

func TestEnsureStopsOnError(t *testing.T) {
	f := execx.NewFake()
	f.On("ip link add *", "", errors.New("boom"))
	m := Manager{R: f, Root: fakeRoot(t, false, false)}
	if err := m.Ensure(); err == nil {
		t.Fatal("want error")
	}
	if len(f.Lines()) != 2 {
		t.Fatal(f.Lines())
	}
}

func TestExistsAndPath(t *testing.T) {
	root := fakeRoot(t, true, false)
	m := Manager{Root: root}
	if !m.Exists() || m.HostIfExists() || m.Path() != filepath.Join(root, "run/netns/vpnway") {
		t.Fatal("exists")
	}
}

func TestDown(t *testing.T) {
	f := execx.NewFake()
	if err := (Manager{R: f, Root: fakeRoot(t, true, false)}).Down(); err != nil || len(f.Lines()) != 0 {
		t.Fatal("no iface: nothing to do")
	}
	if err := (Manager{R: f, Root: fakeRoot(t, true, true)}).Down(); err != nil || f.Lines()[0] != "ip link set vw-host down" {
		t.Fatal(f.Lines())
	}
}

func TestTeardown(t *testing.T) {
	f := execx.NewFake()
	if err := (Manager{R: f, Root: fakeRoot(t, true, true)}).Teardown(); err != nil {
		t.Fatal(err)
	}
	want := []string{"ip link del vw-host", "ip netns del vpnway"}
	if strings.Join(f.Lines(), "|") != strings.Join(want, "|") {
		t.Fatal(f.Lines())
	}
	f = execx.NewFake()
	f.On("ip link del vw-host", "", errors.New("a"))
	f.On("ip netns del vpnway", "", errors.New("b"))
	err := (Manager{R: f, Root: fakeRoot(t, true, true)}).Teardown()
	if err == nil || err.Error() != "a" || len(f.Lines()) != 2 {
		t.Fatal("first error must win and continue", err, f.Lines())
	}
	f = execx.NewFake()
	if err := (Manager{R: f, Root: fakeRoot(t, false, false)}).Teardown(); err != nil || len(f.Lines()) != 0 {
		t.Fatal("nothing")
	}
}
