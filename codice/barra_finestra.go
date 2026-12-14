//go:build windows

package main

import (
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// barra_finestra.go: la barra in alto della finestra (titolo e tasti _ □ X) prende i colori di Tasso,
// così sembra un pezzo unico con il programma (chiesto da Sergio). Resta la barra vera di Windows:
// trascinare, doppio clic, Snap, ridimensionare e i tre tasti funzionano come sempre.
// Windows 11: colore del fondo, della scritta e del bordo. Windows 10: solo barra scura (o chiara).
var dwmSetAttr = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")

// coloreRGB: "#RRGGBB" in COLORREF (0x00BBGGRR). ok=false se il testo non è un colore.
func coloreRGB(s string) (uint32, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) != 6 {
		return 0, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return 0, false
	}
	r, g, b := uint32(v>>16)&0xFF, uint32(v>>8)&0xFF, uint32(v)&0xFF
	return r | g<<8 | b<<16, true
}

func dwmAttr(h uintptr, attr uint32, val uint32) {
	if dwmSetAttr.Find() != nil {
		return
	}
	_, _, _ = dwmSetAttr.Call(h, uintptr(attr), uintptr(unsafe.Pointer(&val)), 4)
}

// barraColori: fondo e scritta della barra del titolo. Il fondo scuro accende anche la barra scura di Windows 10.
func barraColori(h uintptr, fondo, testo string) {
	f, ok := coloreRGB(fondo)
	if !ok || h == 0 {
		return
	}
	r, g, b := f&0xFF, (f>>8)&0xFF, (f>>16)&0xFF
	scura := uint32(0)
	if r*299+g*587+b*114 < 128000 {
		scura = 1
	}
	dwmAttr(h, 20, scura) // DWMWA_USE_IMMERSIVE_DARK_MODE (Windows 10 20H1+ e 11)
	dwmAttr(h, 19, scura) // lo stesso sulle versioni di Windows 10 più vecchie
	dwmAttr(h, 35, f)     // DWMWA_CAPTION_COLOR (Windows 11)
	dwmAttr(h, 34, f)     // DWMWA_BORDER_COLOR: niente filo chiaro intorno
	if t, ok := coloreRGB(testo); ok {
		dwmAttr(h, 36, t) // DWMWA_TEXT_COLOR
	}
}
