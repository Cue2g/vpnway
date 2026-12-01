package gui

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"vpnway/internal/config"
	"vpnway/internal/netinfo"
	"vpnway/internal/status"
)

// TestScreenshots genera capturas de la ventana si VPNWAY_SHOTS apunta a un directorio.
func TestScreenshots(t *testing.T) {
	dir := os.Getenv("VPNWAY_SHOTS")
	if dir == "" {
		t.Skip("define VPNWAY_SHOTS=dir para generar capturas")
	}
	a := test.NewTempApp(t)
	a.Settings().SetTheme(Theme{})
	v := newVM(t)
	w := test.NewWindow(nil)
	u := newUI(v, w)
	w.SetContent(u.Build())
	w.Resize(fyne.NewSize(1040, 1000))
	shot := func(name string) {
		w.Canvas().Refresh(w.Content())
		f, _ := os.Create(filepath.Join(dir, name+".png"))
		png.Encode(f, w.Canvas().Capture())
		f.Close()
	}
	u.Apply(v.State())
	shot("off")
	st := status.Status{Running: true, Applied: true, Version: "0.1.0", Mode: config.ModeVPNOnly, KillSwitch: true, AllowLAN: true, DNSQueries: 42,
		Info: netinfo.Info{VPNUp: true, VPNName: "TunnelBear Spain", VPNDev: "tun0", LANDev: "enp5s0", LANGateway: "192.168.0.1"}, UpdatedAt: time.Now()}
	status.Write(v.E.StatusPath, st)
	for _, e := range v.Installed("") {
		v.Add(e)
	}
	v.AddCommand("Terminal curl", "curl ifconfig.me")
	u.Apply(v.State())
	u.ShowIPs("88.12.34.56", "146.70.180.51")
	shot("vpn")
	st.Mode = config.ModeDirectExcept
	status.Write(v.E.StatusPath, st)
	config.Save(v.E.ConfigPath, config.Config{Mode: config.ModeDirectExcept, KillSwitch: true, AllowLAN: true})
	u.Apply(v.State())
	shot("direct")
	st.Mode, st.Info.VPNUp = config.ModeVPNOnly, false
	status.Write(v.E.StatusPath, st)
	config.Save(v.E.ConfigPath, config.Default())
	u.Apply(v.State())
	shot("blocked")
	w.SetContent(u.AddDialogContent(nil))
	w.Resize(fyne.NewSize(560, 520))
	shot("add")
}
