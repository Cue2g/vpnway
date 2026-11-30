//go:build linux

// Package nsenter ejecuta código y programas dentro de un network namespace.
package nsenter

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// Do ejecuta fn con el hilo actual dentro del namespace de red nsPath.
// Los sockets creados dentro de fn pertenecen a ese namespace aunque se usen
// después desde otros hilos.
func Do(nsPath string, fn func() error) error {
	target, err := os.Open(nsPath)
	if err != nil {
		return err
	}
	defer target.Close()

	errc := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		orig, err := os.Open("/proc/thread-self/ns/net")
		if err != nil {
			runtime.UnlockOSThread()
			errc <- err
			return
		}
		defer orig.Close()
		if err := unix.Setns(int(target.Fd()), unix.CLONE_NEWNET); err != nil {
			runtime.UnlockOSThread()
			errc <- fmt.Errorf("setns %s: %w", nsPath, err)
			return
		}
		ferr := fn()
		if err := unix.Setns(int(orig.Fd()), unix.CLONE_NEWNET); err != nil {
			// Hilo contaminado: no se desbloquea, Go lo destruirá al salir.
			errc <- errors.Join(ferr, fmt.Errorf("restaurar namespace: %w", err))
			return
		}
		runtime.UnlockOSThread()
		errc <- ferr
	}()
	return <-errc
}

// ListenPacket abre un socket UDP dentro del namespace.
func ListenPacket(nsPath, network, addr string) (net.PacketConn, error) {
	var pc net.PacketConn
	err := Do(nsPath, func() (e error) { pc, e = net.ListenPacket(network, addr); return })
	return pc, err
}

// Listen abre un socket TCP dentro del namespace.
func Listen(nsPath, network, addr string) (net.Listener, error) {
	var l net.Listener
	err := Do(nsPath, func() (e error) { l, e = net.Listen(network, addr); return })
	return l, err
}

// Inode devuelve el identificador (inodo) de un namespace a partir de su fichero.
func Inode(path string) (uint64, error) {
	var st unix.Stat_t
	if err := unix.Stat(path, &st); err != nil {
		return 0, err
	}
	return st.Ino, nil
}

// ParseNSLink convierte "net:[4026531840]" en 4026531840.
func ParseNSLink(s string) (uint64, error) {
	if !strings.HasPrefix(s, "net:[") || !strings.HasSuffix(s, "]") {
		return 0, fmt.Errorf("enlace de namespace inválido %q", s)
	}
	return strconv.ParseUint(s[5:len(s)-1], 10, 64)
}

// ProcInode devuelve el namespace de red de un proceso (procRoot suele ser "/proc").
func ProcInode(procRoot string, pid int) (uint64, error) {
	l, err := os.Readlink(fmt.Sprintf("%s/%d/ns/net", procRoot, pid))
	if err != nil {
		return 0, err
	}
	return ParseNSLink(l)
}

// ExecSpec describe un programa a ejecutar dentro del namespace como un usuario.
type ExecSpec struct {
	NSPath string
	UID    int
	GID    int
	Groups []int
	Env    []string
	Dir    string
	Argv   []string
}

// Validate comprueba la especificación antes de tocar nada.
func (s ExecSpec) Validate() error {
	if len(s.Argv) == 0 || s.Argv[0] == "" {
		return errors.New("falta el comando a ejecutar")
	}
	if s.NSPath == "" {
		return errors.New("falta el namespace")
	}
	if s.UID < 0 || s.GID < 0 {
		return errors.New("usuario inválido")
	}
	return nil
}

// LookPath busca el ejecutable usando el PATH de env (no el del proceso actual).
func LookPath(file string, env []string) (string, error) {
	if strings.Contains(file, "/") {
		return file, nil
	}
	path := ""
	for _, e := range env {
		if strings.HasPrefix(e, "PATH=") {
			path = e[5:]
		}
	}
	if path == "" {
		path = "/usr/local/bin:/usr/bin:/bin"
	}
	for _, dir := range strings.Split(path, ":") {
		if dir == "" {
			dir = "."
		}
		p := dir + "/" + file
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", &exec.Error{Name: file, Err: exec.ErrNotFound}
}

// Exec entra en el namespace, abandona los privilegios y reemplaza el proceso
// actual por el programa. Solo vuelve si hay un error.
func Exec(s ExecSpec) error {
	if err := s.Validate(); err != nil {
		return err
	}
	runtime.LockOSThread() // execve usa el namespace del hilo que lo llama
	f, err := os.Open(s.NSPath)
	if err != nil {
		return err
	}
	if err := unix.Setns(int(f.Fd()), unix.CLONE_NEWNET); err != nil {
		f.Close()
		return fmt.Errorf("setns: %w", err)
	}
	f.Close()
	if err := syscall.Setgroups(s.Groups); err != nil {
		return fmt.Errorf("setgroups: %w", err)
	}
	if err := syscall.Setgid(s.GID); err != nil {
		return fmt.Errorf("setgid: %w", err)
	}
	if err := syscall.Setuid(s.UID); err != nil {
		return fmt.Errorf("setuid: %w", err)
	}
	if os.Geteuid() != s.UID || os.Getegid() != s.GID {
		return errors.New("no se pudieron abandonar los privilegios")
	}
	if s.Dir != "" {
		if err := os.Chdir(s.Dir); err != nil {
			os.Chdir("/")
		}
	}
	bin, err := LookPath(s.Argv[0], s.Env)
	if err != nil {
		return err
	}
	return syscall.Exec(bin, s.Argv, s.Env)
}
