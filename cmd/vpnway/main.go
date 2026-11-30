// vpnway: elige qué aplicaciones salen por la VPN y cuáles no.
package main

import (
	"os"

	"fyne.io/fyne/v2/app"

	"vpnway/internal/cli"
	"vpnway/internal/gui"
	"vpnway/internal/gui/vm"
	"vpnway/internal/wiring"
)

// version se fija al compilar con -ldflags "-X main.version=..."
var version = "dev"

func runGUI(e *cli.Env) error {
	a := app.NewWithID("io.github.vpnway")
	u, w := gui.Setup(a, &vm.VM{E: e})
	stop := make(chan struct{})
	defer close(stop)
	u.Refresh()
	u.StartTicker(stop)
	w.ShowAndRun()
	return nil
}

func main() {
	e := wiring.NewEnv(version, os.Stdout, os.Stderr)
	e.GUI = func() error { return runGUI(e) }
	os.Exit(cli.Main(os.Args[1:], e))
}
