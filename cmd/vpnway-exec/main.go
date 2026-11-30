// vpnway-exec es el helper privilegiado (vía pkexec) que mete una app en el
// namespace vpnway y la ejecuta como el usuario que la pidió.
package main

import (
	"fmt"
	"io"
	"os"

	"vpnway/internal/launcher"
	"vpnway/internal/netns"
	"vpnway/internal/nsenter"
)

// deps permite probar la lógica sin root.
type deps struct {
	Args     []string
	Getenv   func(string) string
	Geteuid  func() int
	Getuid   func() int
	Stderr   io.Writer
	NSPath   string
	NSExists func(string) bool
	UserInfo func(int) (int, []int, string, error)
	Exec     func(nsenter.ExecSpec) error
}

func run(d deps) int {
	fail := func(f string, a ...any) int {
		fmt.Fprintf(d.Stderr, "vpnway-exec: "+f+"\n", a...)
		return 1
	}
	if d.Geteuid() != 0 {
		return fail("debe ejecutarse con pkexec (no tiene privilegios)")
	}
	h, err := launcher.ParseHelperArgs(d.Args)
	if err != nil {
		return fail("%v", err)
	}
	uid, err := launcher.TargetUID(d.Getenv, d.Getuid())
	if err != nil {
		return fail("%v", err)
	}
	gid, groups, home, err := d.UserInfo(uid)
	if err != nil {
		return fail("usuario %d: %v", uid, err)
	}
	env := launcher.DefaultEnv(uid, home)
	if h.EnvFile != "" {
		if env, err = launcher.ReadEnvFile(h.EnvFile, uid); err != nil {
			return fail("%v", err)
		}
	}
	if !d.NSExists(d.NSPath) {
		return fail("el namespace vpnway no existe: ¿está en marcha el servicio? (sudo systemctl start vpnway)")
	}
	err = d.Exec(nsenter.ExecSpec{NSPath: d.NSPath, UID: uid, GID: gid, Groups: groups, Env: env, Dir: h.Cwd, Argv: h.Argv})
	return fail("no se pudo ejecutar %s: %v", h.Argv[0], err)
}

func main() {
	os.Exit(run(deps{
		Args: os.Args[1:], Getenv: os.Getenv, Geteuid: os.Geteuid, Getuid: os.Getuid, Stderr: os.Stderr,
		NSPath:   netns.Manager{}.Path(),
		NSExists: func(p string) bool { _, err := os.Stat(p); return err == nil },
		UserInfo: launcher.UserInfo,
		Exec:     nsenter.Exec,
	}))
}
