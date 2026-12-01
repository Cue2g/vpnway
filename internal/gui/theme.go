// Package gui es la ventana de vpnway (Fyne).
package gui

import (
	"fmt"
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"

	"vpnway/internal/gui/vm"
)

func hex(s string) color.NRGBA {
	var r, g, b uint8
	fmt.Sscanf(s, "#%02x%02x%02x", &r, &g, &b)
	return color.NRGBA{R: r, G: g, B: b, A: 0xff}
}

func withAlpha(c color.NRGBA, a uint8) color.NRGBA { c.A = a; return c }

// mixColor mezcla dos colores (t=0 devuelve a, t=1 devuelve b).
func mixColor(a, b color.NRGBA, t float64) color.NRGBA {
	mix := func(x, y uint8) uint8 { return uint8(float64(x)*(1-t) + float64(y)*t) }
	return color.NRGBA{R: mix(a.R, b.R), G: mix(a.G, b.G), B: mix(a.B, b.B), A: 0xff}
}

// shadowColor es el color base de las sombras de tarjetas y nodos.
var shadowColor = color.NRGBA{A: 0x7a}

// Paleta.
var (
	colBg      = hex("#0A0F1E")
	colSurface = hex("#131A2E")
	colRaised  = hex("#1A2340")
	colBorder  = hex("#263257")
	colText    = hex("#EAF0FF")
	colMuted   = hex("#8C98BC")
	colGood    = hex("#00E58F")
	colDirect  = hex("#FFB020")
	colDanger  = hex("#FF4D6A")
	colWarning = hex("#FFD84D")
	colOff     = hex("#7A86A8")
	colAccent2 = hex("#3D7BFF")
)

// ToneColor devuelve el color de un tono.
func ToneColor(t vm.Tone) color.NRGBA {
	switch t {
	case vm.ToneGood:
		return colGood
	case vm.ToneDirect:
		return colDirect
	case vm.ToneDanger:
		return colDanger
	case vm.ToneWarning:
		return colWarning
	}
	return colOff
}

// ToneTint es un fondo oscuro teñido del color del tono (para el degradado de cabecera).
func ToneTint(t vm.Tone) color.NRGBA {
	c := ToneColor(t)
	mix := func(a, b uint8) uint8 { return uint8((int(a)*22 + int(b)*78) / 100) }
	return color.NRGBA{R: mix(c.R, colBg.R), G: mix(c.G, colBg.G), B: mix(c.B, colBg.B), A: 0xff}
}

// Theme es el tema oscuro de vpnway.
type Theme struct{}

var _ fyne.Theme = Theme{}

// Color implementa fyne.Theme.
func (Theme) Color(n fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	switch n {
	case theme.ColorNameBackground:
		return colBg
	case theme.ColorNameForeground:
		return colText
	case theme.ColorNamePrimary, theme.ColorNameFocus:
		return colGood
	case theme.ColorNameForegroundOnPrimary:
		return colBg
	case theme.ColorNameButton:
		return colRaised
	case theme.ColorNameDisabledButton:
		return colSurface
	case theme.ColorNameDisabled, theme.ColorNamePlaceHolder:
		return colMuted
	case theme.ColorNameInputBackground, theme.ColorNameMenuBackground, theme.ColorNameOverlayBackground:
		return colSurface
	case theme.ColorNameInputBorder, theme.ColorNameSeparator:
		return colBorder
	case theme.ColorNameHover:
		return withAlpha(colGood, 0x22)
	case theme.ColorNamePressed:
		return withAlpha(colGood, 0x44)
	case theme.ColorNameSelection:
		return withAlpha(colGood, 0x33)
	case theme.ColorNameScrollBar:
		return withAlpha(colMuted, 0x66)
	case theme.ColorNameShadow:
		return color.NRGBA{A: 0x88}
	case theme.ColorNameSuccess:
		return colGood
	case theme.ColorNameWarning:
		return colDirect
	case theme.ColorNameError:
		return colDanger
	case theme.ColorNameHyperlink:
		return colAccent2
	}
	return theme.DefaultTheme().Color(n, theme.VariantDark)
}

// Font implementa fyne.Theme.
func (Theme) Font(s fyne.TextStyle) fyne.Resource { return theme.DefaultTheme().Font(s) }

// Icon implementa fyne.Theme.
func (Theme) Icon(n fyne.ThemeIconName) fyne.Resource { return theme.DefaultTheme().Icon(n) }

// Size implementa fyne.Theme.
func (Theme) Size(n fyne.ThemeSizeName) float32 {
	switch n {
	case theme.SizeNameText:
		return 13
	case theme.SizeNameHeadingText:
		return 20
	case theme.SizeNameSubHeadingText:
		return 15
	case theme.SizeNameCaptionText:
		return 10
	case theme.SizeNamePadding:
		return 4
	case theme.SizeNameInnerPadding:
		return 8
	case theme.SizeNameInputRadius, theme.SizeNameSelectionRadius:
		return 8
	}
	return theme.DefaultTheme().Size(n)
}
