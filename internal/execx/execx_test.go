package execx

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestOSRunSuccess(t *testing.T) {
	out, err := OS{}.Run("echo", "hola")
	if err != nil || out != "hola\n" {
		t.Fatalf("got %q %v", out, err)
	}
}

func TestOSRunStdin(t *testing.T) {
	out, err := OS{}.RunStdin("abc", "cat")
	if err != nil || out != "abc" {
		t.Fatalf("got %q %v", out, err)
	}
}

func TestOSRunFailureIncludesStderr(t *testing.T) {
	_, err := OS{}.Run("sh", "-c", "echo boom >&2; exit 3")
	var ce *CmdError
	if !errors.As(err, &ce) {
		t.Fatalf("want CmdError, got %v", err)
	}
	if !strings.Contains(err.Error(), "boom") || !strings.Contains(err.Error(), "sh -c") {
		t.Fatalf("bad message: %v", err)
	}
	if ce.Unwrap() == nil {
		t.Fatal("unwrap nil")
	}
}

func TestOSRunTimeout(t *testing.T) {
	_, err := OS{Timeout: 50 * time.Millisecond}.Run("sleep", "2")
	if err == nil {
		t.Fatal("expected timeout error")
	}
}

func TestOSRunMissingBinary(t *testing.T) {
	if _, err := (OS{}).Run("/nonexistent/vpnway-bin"); err == nil {
		t.Fatal("expected error")
	}
}

func TestCmdErrorWithoutStderr(t *testing.T) {
	e := &CmdError{Cmd: "x", Err: errors.New("fail")}
	if e.Error() != "x: fail" {
		t.Fatal(e.Error())
	}
}

func TestJoin(t *testing.T) {
	if Join("ip") != "ip" || Join("ip", "-j", "route") != "ip -j route" {
		t.Fatal("join")
	}
}

func TestFakeExactPrefixAndDefault(t *testing.T) {
	f := NewFake()
	f.On("ip -j route", "[]", nil)
	f.On("ip *", "pref", nil)
	f.On("ip -j *", "longer", nil)
	f.On("nft *", "", errors.New("x"))

	if out, _ := f.Run("ip", "-j", "route"); out != "[]" {
		t.Fatal("exact", out)
	}
	if out, _ := f.Run("ip", "-j", "addr"); out != "longer" {
		t.Fatal("longest prefix", out)
	}
	if out, _ := f.Run("ip", "rule"); out != "pref" {
		t.Fatal("prefix", out)
	}
	if _, err := f.RunStdin("script", "nft", "-f", "-"); err == nil {
		t.Fatal("err")
	}
	if out, err := f.Run("other"); out != "" || err != nil {
		t.Fatal("default")
	}
	lines := f.Lines()
	if len(lines) != 5 || lines[3] != "nft -f -" || f.Calls[3].Stdin != "script" {
		t.Fatalf("calls %v", lines)
	}
	f.Reset()
	if len(f.Lines()) != 0 {
		t.Fatal("reset")
	}
}

func TestFakeHandler(t *testing.T) {
	f := &Fake{}
	f.On("a", "resp", nil)
	f.Handler = func(line, _ string) (string, error, bool) {
		if line == "b" {
			return "handled", nil, true
		}
		return "", nil, false
	}
	if out, _ := f.Run("b"); out != "handled" {
		t.Fatal(out)
	}
	if out, _ := f.Run("a"); out != "resp" {
		t.Fatal(out)
	}
}
