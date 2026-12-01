package gui

import (
	"fmt"
	"image/color"

	"fyne.io/fyne/v2"

	"vpnway/internal/gui/vm"
)

func cssColor(c color.NRGBA) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

const shieldPath = `M32 4 L56 13 V30 C56 45 45.5 55.5 32 60 C18.5 55.5 8 45 8 30 V13 Z`

// glyphs dibujados dentro del escudo según el tono.
var glyphs = map[vm.Tone]string{
	vm.ToneGood:    `<path d="M21 32 L29 40 L44 24" fill="none" stroke="#0A0F1E" stroke-width="6" stroke-linecap="round" stroke-linejoin="round"/>`,
	vm.ToneDirect:  `<path d="M23 41 L41 23 M27 23 H41 V37" fill="none" stroke="#0A0F1E" stroke-width="6" stroke-linecap="round" stroke-linejoin="round"/>`,
	vm.ToneDanger:  `<path d="M24 24 L40 40 M40 24 L24 40" fill="none" stroke="#0A0F1E" stroke-width="6" stroke-linecap="round"/>`,
	vm.ToneWarning: `<path d="M32 20 V35" stroke="#0A0F1E" stroke-width="6" stroke-linecap="round"/><circle cx="32" cy="44" r="3.6" fill="#0A0F1E"/>`,
	vm.ToneOff:     `<path d="M32 18 V31 M23.5 24.5 A12 12 0 1 0 40.5 24.5" fill="none" stroke="#0A0F1E" stroke-width="5" stroke-linecap="round"/>`,
}

// ShieldSVG genera el escudo de estado (con brillo) para un tono.
func ShieldSVG(t vm.Tone) []byte {
	c := ToneColor(t)
	light := color.NRGBA{R: uint8(min(255, int(c.R)+60)), G: uint8(min(255, int(c.G)+60)), B: uint8(min(255, int(c.B)+60)), A: 255}
	g, ok := glyphs[t]
	if !ok {
		g = glyphs[vm.ToneOff]
	}
	return []byte(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" width="256" height="256">
<defs><linearGradient id="g" x1="0" y1="0" x2="0" y2="1">
<stop offset="0" stop-color="%s"/><stop offset="1" stop-color="%s"/></linearGradient></defs>
<path d="%s" fill="url(#g)"/>
<path d="M32 9 L51 16 V30 C51 32 50.8 34 50.3 36 C44 22 32 15 13.5 17 L13 16 Z" fill="#ffffff" fill-opacity="0.18"/>
%s</svg>`, cssColor(light), cssColor(c), shieldPath, g))
}

// ShieldResource devuelve el recurso Fyne del escudo para un tono.
func ShieldResource(t vm.Tone) fyne.Resource {
	return fyne.NewStaticResource("shield-"+string(t)+".svg", ShieldSVG(t))
}

// AppIconSVG es el icono de la aplicación (también se instala en el sistema).
const AppIconSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" width="256" height="256">
<defs>
<linearGradient id="a" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#00E58F"/><stop offset="1" stop-color="#3D7BFF"/></linearGradient>
</defs>
<rect x="2" y="2" width="60" height="60" rx="16" fill="#0A0F1E"/>
<path d="M32 9 L52 16.5 V30.5 C52 43 43.3 51.8 32 55.5 C20.7 51.8 12 43 12 30.5 V16.5 Z" fill="url(#a)"/>
<path d="M22 40 C26 40 27 32 32 32 C37 32 38 24 42 24" fill="none" stroke="#0A0F1E" stroke-width="4.5" stroke-linecap="round"/>
<path d="M32 32 C37 32 38 40 42 40" fill="none" stroke="#0A0F1E" stroke-width="4.5" stroke-linecap="round" stroke-opacity="0.55"/>
<circle cx="22" cy="40" r="3.6" fill="#0A0F1E"/>
</svg>`

// AppIcon es el recurso del icono de la aplicación.
var AppIcon = fyne.NewStaticResource("vpnway.svg", []byte(AppIconSVG))

// PCSVG dibuja un portátil: representa este equipo en el mapa de conexiones.
const PCSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" width="256" height="256">
<defs><linearGradient id="m" x1="0" y1="0" x2="1" y2="1">
<stop offset="0" stop-color="#EAF0FF"/><stop offset="1" stop-color="#8C98BC"/></linearGradient></defs>
<rect x="9" y="9" width="46" height="33" rx="5" fill="#131A2E" stroke="url(#m)" stroke-width="3"/>
<path d="M4 47 H60 L56 54 H8 Z" fill="url(#m)"/>
<rect x="27" y="44" width="10" height="3" rx="1.5" fill="#7A86A8"/>
<circle cx="32" cy="27" r="5" fill="#00E58F"/>
<path d="M21 27 H27 M37 27 H43" stroke="#00E58F" stroke-width="2.2" stroke-linecap="round" opacity="0.65"/>
</svg>`

// PCResource es el icono del equipo.
var PCResource = fyne.NewStaticResource("pc.svg", []byte(PCSVG))

// GlobeSVG dibuja un globo terráqueo para la salida directa.
func GlobeSVG(c color.NRGBA) string {
	col := cssColor(c)
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" width="256" height="256">
<circle cx="32" cy="32" r="21" fill="none" stroke="%s" stroke-width="3"/>
<ellipse cx="32" cy="32" rx="9.5" ry="21" fill="none" stroke="%s" stroke-width="2" stroke-opacity="0.65"/>
<path d="M11 32 H53 M14.5 21 H49.5 M14.5 43 H49.5" fill="none" stroke="%s" stroke-width="2" stroke-opacity="0.65" stroke-linecap="round"/>
</svg>`, col, col, col)
}

// GlobeResource devuelve el globo del color del tono.
func GlobeResource(t vm.Tone) fyne.Resource {
	return fyne.NewStaticResource("globe-"+string(t)+".svg", []byte(GlobeSVG(ToneColor(t))))
}

// AppGlyphSVG dibuja una ventana genérica de aplicación.
func AppGlyphSVG(c color.NRGBA) string {
	col := cssColor(c)
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" width="256" height="256">
<rect x="9" y="12" width="46" height="40" rx="8" fill="none" stroke="%s" stroke-width="3"/>
<path d="M9 23 H55" fill="none" stroke="%s" stroke-width="2.4"/>
<circle cx="16" cy="17.5" r="1.8" fill="%s"/><circle cx="22" cy="17.5" r="1.8" fill="%s"/><circle cx="28" cy="17.5" r="1.8" fill="%s"/>
<rect x="17" y="30" width="13" height="13" rx="3" fill="none" stroke="%s" stroke-width="2.2" stroke-opacity="0.75"/>
<path d="M36 33 H48 M36 39 H48 M36 45 H44" fill="none" stroke="%s" stroke-width="2.2" stroke-linecap="round" stroke-opacity="0.55"/>
</svg>`, col, col, col, col, col, col, col)
}

// AppGlyphResource es el icono genérico de una app.
var AppGlyphResource = fyne.NewStaticResource("app.svg", []byte(AppGlyphSVG(colText)))

// ModeVPNIcon ilustra el modo «solo mis apps por VPN».
var ModeVPNIcon = fyne.NewStaticResource("mode-vpn.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" width="256" height="256">
<path d="M32 6 L54 14.5 V31 C54 44.5 44.5 54 32 58 C19.5 54 10 44.5 10 31 V14.5 Z" fill="#00E58F"/>
<path d="M21 32 L29 40 L44 23" fill="none" stroke="#0A0F1E" stroke-width="6" stroke-linecap="round" stroke-linejoin="round"/>
</svg>`))

// ModeDirectIcon ilustra el modo «todo por VPN salvo mis apps».
var ModeDirectIcon = fyne.NewStaticResource("mode-direct.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" width="256" height="256">
<path d="M10 46 C22 46 20 18 34 18 H48" fill="none" stroke="#FFB020" stroke-width="5" stroke-linecap="round"/>
<path d="M42 10 L52 18 L42 26" fill="none" stroke="#FFB020" stroke-width="5" stroke-linecap="round" stroke-linejoin="round"/>
<path d="M10 46 C24 46 24 38 36 38 H50" fill="none" stroke="#8C98BC" stroke-width="5" stroke-linecap="round"/>
<path d="M44 31 L52 38 L44 45" fill="none" stroke="#8C98BC" stroke-width="5" stroke-linecap="round" stroke-linejoin="round"/>
</svg>`))
