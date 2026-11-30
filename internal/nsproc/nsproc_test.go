package nsproc

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func mkproc(t *testing.T, root string, pid, ns, exe, comm, cmdline string) {
	t.Helper()
	d := filepath.Join(root, pid)
	os.MkdirAll(filepath.Join(d, "ns"), 0o755)
	if ns != "" {
		os.Symlink(ns, filepath.Join(d, "ns/net"))
	}
	if exe != "" {
		os.Symlink(exe, filepath.Join(d, "exe"))
	}
	if comm != "" {
		os.WriteFile(filepath.Join(d, "comm"), []byte(comm+"\n"), 0o644)
	}
	if cmdline != "" {
		os.WriteFile(filepath.Join(d, "cmdline"), []byte(cmdline), 0o644)
	}
}

func fakeProc(t *testing.T) string {
	root := t.TempDir()
	mkproc(t, root, "100", "net:[111]", "/opt/brave.com/brave/brave", "brave", "brave\x00--type=renderer\x00")
	mkproc(t, root, "101", "net:[111]", "/usr/bin/curl", "curl", "curl\x00ifconfig.me\x00")
	mkproc(t, root, "50", "net:[999]", "/opt/brave.com/brave/brave", "brave", "brave\x00")
	mkproc(t, root, "60", "net:[999]", "", "kworker", "")                   // sin exe legible
	mkproc(t, root, "70", "", "", "", "")                                   // otro usuario: sin ns
	mkproc(t, root, "80", "mnt:[1]", "", "", "")                            // enlace raro
	mkproc(t, root, "90", "net:[999]", "/usr/bin/app (deleted)", "app", "") // binario borrado
	os.WriteFile(filepath.Join(root, "self"), nil, 0o644)
	os.Mkdir(filepath.Join(root, "sys"), 0o755)
	return root
}

func TestScan(t *testing.T) {
	ps, err := Scan(fakeProc(t))
	if err != nil {
		t.Fatal(err)
	}
	var pids []int
	for _, p := range ps {
		pids = append(pids, p.PID)
	}
	if !reflect.DeepEqual(pids, []int{50, 60, 90, 100, 101}) {
		t.Fatal(pids)
	}
	if ps[3].Comm != "brave" || ps[3].NetNS != 111 || !reflect.DeepEqual(ps[3].Cmdline, []string{"brave", "--type=renderer"}) {
		t.Fatalf("%+v", ps[3])
	}
	if ps[1].Base() != "kworker" || ps[2].Base() != "app" {
		t.Fatal(ps[1].Base(), ps[2].Base())
	}
}

func TestScanMissingRoot(t *testing.T) {
	if _, err := Scan("/nonexistent/proc"); err == nil {
		t.Fatal("want error")
	}
}

func TestScanRealProc(t *testing.T) {
	ps, err := Scan("/proc")
	if err != nil || len(ps) == 0 {
		t.Fatal(len(ps), err)
	}
	self := false
	for _, p := range ps {
		if p.PID == os.Getpid() {
			self = true
		}
	}
	if !self {
		t.Fatal("own process not found")
	}
}

func TestFilters(t *testing.T) {
	ps, _ := Scan(fakeProc(t))
	in := InNamespace(ps, 111)
	if len(in) != 2 {
		t.Fatal(in)
	}
	out := OutsideByBase(ps, 111, "brave")
	if len(out) != 1 || out[0].PID != 50 {
		t.Fatal(out)
	}
	if g := Group(in); g["brave"] != 1 || g["curl"] != 1 {
		t.Fatal(g)
	}
}
