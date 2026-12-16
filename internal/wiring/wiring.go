// Package wiring conecta las piezas de vpnway con el sistema real.
package wiring

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"vpnway/internal/cli"
	"vpnway/internal/config"
	"vpnway/internal/daemon"
	"vpnway/internal/desktop"
	"vpnway/internal/dnsproxy"
	"vpnway/internal/execx"
	"vpnway/internal/launcher"
	"vpnway/internal/netinfo"
	"vpnway/internal/netns"
	"vpnway/internal/nsenter"
	"vpnway/internal/nsproc"
	"vpnway/internal/rules"
	"vpnway/internal/status"
)

// DaemonInterval es cada cuánto revisa el servicio la red.
const DaemonInterval = 2 * time.Second

// ExitCode extrae el código de salida de un error de exec.
func ExitCode(err error) (int, error) {
	if err == nil {
		return 0, nil
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode(), nil
	}
	return 1, err
}

// Launch ejecuta un lanzamiento. Si detach, no espera (pero recoge el proceso al terminar).
func Launch(p launcher.Prepared, detach bool) (int, error) {
	cmd := p.Command(detach)
	if detach {
		if err := cmd.Start(); err != nil {
			os.Remove(p.EnvFile)
			return 1, err
		}
		go cmd.Wait()
		return 0, nil
	}
	err := cmd.Run()
	code, err := ExitCode(err)
	if code == 126 || code == 127 {
		os.Remove(p.EnvFile) // el helper no llegó a leerlo
	}
	return code, err
}

// Capture ejecuta y devuelve la salida estándar.
func Capture(p launcher.Prepared) (string, error) {
	out, err := exec.Command(p.Argv[0], p.Argv[1:]...).Output()
	return string(out), err
}

// Elevate relanza self con pkexec.
func Elevate(self string) func([]string) (int, error) {
	return func(args []string) (int, error) {
		cmd := exec.Command("pkexec", append([]string{self}, args...)...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		return ExitCode(cmd.Run())
	}
}

// Systemctl ejecuta systemctl.
func Systemctl(args ...string) error {
	_, err := execx.OS{}.Run("systemctl", args...)
	return err
}

// NewEnv construye el entorno real de la CLI.
func NewEnv(version string, stdout, stderr io.Writer) *cli.Env {
	self, err := os.Executable()
	if err != nil {
		self = "/usr/bin/vpnway"
	}
	if r, err := filepath.EvalSymlinks(self); err == nil {
		self = r
	}
	home, _ := os.UserHomeDir()
	dataHome := os.Getenv("XDG_DATA_HOME")
	if dataHome == "" {
		dataHome = filepath.Join(home, ".local/share")
	}
	appsPath, _ := config.UserAppsPath()
	nsm := netns.Manager{}
	return &cli.Env{
		Stdout: stdout, Stderr: stderr, Version: version,
		Getenv: os.Getenv, Environ: os.Environ, Getuid: os.Getuid, Getwd: os.Getwd, Now: time.Now,
		ConfigPath: config.SystemPath, StatusPath: status.Path, AppsPath: appsPath,
		AppsDir: filepath.Join(dataHome, "applications"), DataDirs: desktop.DataDirs(os.Getenv),
		Home: home, DataHome: dataHome, Self: self, SnapFF: launcher.SnapFirefox("/"),
		Launch: Launch, Capture: Capture, Elevate: Elevate(self), Systemctl: Systemctl,
		LookPath: exec.LookPath, FileExists: cli.DefaultFileExists,
		PublicIP:  func() (string, error) { return status.PublicIP(nil, status.IPServices) },
		NSInode:   func() (uint64, error) { return nsenter.Inode(nsm.Path()) },
		Procs:     func() ([]nsproc.Proc, error) { return nsproc.Scan("/proc") },
		Kill:      func(pid int) error { return syscall.Kill(pid, syscall.SIGTERM) },
		ForceKill: func(pid int) error { return syscall.Kill(pid, syscall.SIGKILL) },
		Daemon:    func(ctx context.Context) error { return RunDaemon(ctx, version) },
		Teardown:  func() error { return NewDaemon(version, execx.OS{}).Shutdown(true) },
	}
}

// NewDaemon construye el servicio con dependencias reales (r permite inyectar un Runner).
func NewDaemon(version string, r execx.Runner) *daemon.Daemon {
	nsm := netns.Manager{R: r}
	proxy := &dnsproxy.Proxy{}
	srv := &dnsproxy.Server{
		Proxy: proxy,
		ListenPacket: func(n, a string) (net.PacketConn, error) {
			return nsenter.ListenPacket(nsm.Path(), n, a)
		},
		Listen: func(n, a string) (net.Listener, error) { return nsenter.Listen(nsm.Path(), n, a) },
	}
	return &daemon.Daemon{
		ConfigPath: config.SystemPath, StatusPath: status.Path, Version: version,
		NS: nsm, Router: rules.Manager{R: r}, DNS: srv,
		Detect:  func(vpn string) (netinfo.Info, error) { return netinfo.Detect(r, vpn) },
		Inode:   nsenter.Inode,
		Queries: proxy.Queries,
		Logf:    log.Printf,
	}
}

// RunDaemon ejecuta el servicio hasta recibir SIGTERM/SIGINT. SIGHUP fuerza reaplicar.
func RunDaemon(ctx context.Context, version string) error {
	log.SetFlags(0)
	d := NewDaemon(version, execx.OS{})
	ctx, cancel := signal.NotifyContext(ctx, syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	defer signal.Stop(hup)
	wake := make(chan struct{}, 1)
	go func() {
		for range hup {
			select {
			case wake <- struct{}{}:
			default:
			}
		}
	}()
	log.Printf("vpnway %s: servicio iniciado", version)
	d.Loop(ctx, DaemonInterval, wake)
	return d.Shutdown(false)
}
