// Package nsproc lista procesos según su namespace de red leyendo /proc.
package nsproc

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Proc es un proceso visible en /proc.
type Proc struct {
	PID     int      `json:"pid"`
	Comm    string   `json:"comm"`
	Exe     string   `json:"exe"`
	Cmdline []string `json:"cmdline"`
	NetNS   uint64   `json:"netns"`
}

// Base devuelve el nombre del ejecutable (o comm si no se pudo leer exe).
func (p Proc) Base() string {
	if p.Exe != "" {
		return filepath.Base(strings.TrimSuffix(p.Exe, " (deleted)"))
	}
	return p.Comm
}

func parseLink(s string) (uint64, bool) {
	if !strings.HasPrefix(s, "net:[") || !strings.HasSuffix(s, "]") {
		return 0, false
	}
	n, err := strconv.ParseUint(s[5:len(s)-1], 10, 64)
	return n, err == nil
}

// Scan lee todos los procesos accesibles (los de otros usuarios se omiten).
func Scan(procRoot string) ([]Proc, error) {
	ents, err := os.ReadDir(procRoot)
	if err != nil {
		return nil, err
	}
	var out []Proc
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		dir := filepath.Join(procRoot, e.Name())
		link, err := os.Readlink(filepath.Join(dir, "ns/net"))
		if err != nil {
			continue
		}
		ino, ok := parseLink(link)
		if !ok {
			continue
		}
		p := Proc{PID: pid, NetNS: ino}
		if b, err := os.ReadFile(filepath.Join(dir, "comm")); err == nil {
			p.Comm = strings.TrimSpace(string(b))
		}
		p.Exe, _ = os.Readlink(filepath.Join(dir, "exe"))
		if b, err := os.ReadFile(filepath.Join(dir, "cmdline")); err == nil {
			for _, a := range strings.Split(strings.TrimRight(string(b), "\x00"), "\x00") {
				if a != "" {
					p.Cmdline = append(p.Cmdline, a)
				}
			}
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PID < out[j].PID })
	return out, nil
}

// InNamespace filtra los procesos que están en el namespace ino.
func InNamespace(ps []Proc, ino uint64) []Proc {
	var out []Proc
	for _, p := range ps {
		if p.NetNS == ino {
			out = append(out, p)
		}
	}
	return out
}

// OutsideByBase devuelve los procesos con ese ejecutable que NO están en el namespace.
func OutsideByBase(ps []Proc, ino uint64, base string) []Proc {
	var out []Proc
	for _, p := range ps {
		if p.NetNS != ino && p.Base() == base {
			out = append(out, p)
		}
	}
	return out
}

// Group resume procesos por ejecutable: nombre -> número de procesos.
func Group(ps []Proc) map[string]int {
	m := map[string]int{}
	for _, p := range ps {
		m[p.Base()]++
	}
	return m
}
