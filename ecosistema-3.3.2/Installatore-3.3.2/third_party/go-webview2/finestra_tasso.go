//go:build windows
// +build windows

package webview2

// Modifiche di Tasso (fix331, sw331-16 e gra331-27): la finestra del setup usa la scala dello
// schermo dove nasce (non quella del sistema), segue il cambio di scala quando la sposti su un altro
// schermo e resta sempre dentro l'area di lavoro.

import (
	"unsafe"

	"github.com/jchv/go-webview2/internal/w32"
	"golang.org/x/sys/windows"
)

var (
	shcoreGetDpiForMonitor = windows.NewLazySystemDLL("shcore.dll").NewProc("GetDpiForMonitor")
	user32GetDpiForWindow  = user32Coda.NewProc("GetDpiForWindow") // Windows 10 1607+
	user32MonitorFromRect  = user32Coda.NewProc("MonitorFromRect")
)

// ScalaSchermoMouse: la scala di Windows (1 = 100%) dello schermo dove c'è il mouse, cioè dove
// nascerà la finestra (areaDiLavoro(0)). 0 se Windows non la sa dire (Windows 7/8.0): allora chi
// chiama usa la scala del sistema.
func ScalaSchermoMouse() float64 {
	if shcoreGetDpiForMonitor.Find() != nil || user32GetCursorPos.Find() != nil || user32MonitorFromPoint.Find() != nil {
		return 0
	}
	var pt w32.Point
	if r, _, _ := user32GetCursorPos.Call(uintptr(unsafe.Pointer(&pt))); r == 0 {
		return 0
	}
	punto := uintptr(uint32(pt.X)) | uintptr(uint32(pt.Y))<<32 // POINT per valore (amd64/arm64)
	mon, _, _ := user32MonitorFromPoint.Call(punto, 1)         // MONITOR_DEFAULTTOPRIMARY
	if mon == 0 {
		return 0
	}
	var dx, dy uint32
	if r, _, _ := shcoreGetDpiForMonitor.Call(mon, 0, uintptr(unsafe.Pointer(&dx)), uintptr(unsafe.Pointer(&dy))); r != 0 || dx < 96 {
		return 0
	}
	return float64(dx) / 96
}

// dpiFinestra: i DPI dello schermo dove sta la finestra adesso; 0 se Windows non lo sa dire.
func dpiFinestra(hwnd uintptr) int32 {
	if user32GetDpiForWindow.Find() == nil {
		if d, _, _ := user32GetDpiForWindow.Call(hwnd); int32(d) >= 96 {
			return int32(d)
		}
	}
	return 0
}

// minimoOra: la misura minima per lo schermo dove sta la finestra adesso. minsz è in pixel dello
// schermo dove è nata (dpiNascita): se la finestra passa su uno schermo con un'altra scala si
// riporta a quella scala, e non supera mai l'area di lavoro dello schermo.
func (w *webview) minimoOra(hwnd uintptr) w32.Point {
	mx, my := w.minsz.X, w.minsz.Y
	if d := dpiFinestra(hwnd); d > 0 && w.dpiNascita > 0 && d != w.dpiNascita {
		mx, my = mx*d/w.dpiNascita, my*d/w.dpiNascita
	}
	mw, mh := massimoFinestra(areaDiLavoro(hwnd))
	if mw > 0 && mx > mw {
		mx = mw
	}
	if mh > 0 && my > mh {
		my = mh
	}
	return w32.Point{X: mx, Y: my}
}

// dentroLavoro: il rettangolo suggerito da WM_DPICHANGED (stessa grandezza a vista sullo schermo
// nuovo) stretto all'area di lavoro di quello schermo. Il posto resta quello suggerito (se la stai
// trascinando, la barra del titolo resta sotto il mouse).
func dentroLavoro(r [4]int32) [4]int32 {
	if user32MonitorFromRect.Find() != nil || user32GetMonitorInfoW.Find() != nil {
		return r
	}
	mon, _, _ := user32MonitorFromRect.Call(uintptr(unsafe.Pointer(&r)), 2) // MONITOR_DEFAULTTONEAREST
	if mon == 0 {
		return r
	}
	mi := monitorInfo{CbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
	if ok, _, _ := user32GetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi))); ok == 0 {
		return r
	}
	a := mi.RcWork
	w, h := r[2]-r[0], r[3]-r[1]
	if aw := a.Right - a.Left; aw > 0 && w > aw {
		w = aw
	}
	if ah := a.Bottom - a.Top; ah > 0 && h > ah {
		h = ah
	}
	return [4]int32{r[0], r[1], r[0] + w, r[1] + h}
}

var gdi32CreateSolidBrush = windows.NewLazySystemDLL("gdi32.dll").NewProc("CreateSolidBrush")

// pennelloFondo: il colore di fondo della pagina (#050506) per la classe della finestra; 0 (nessun
// fondo, come prima) se gdi32 non risponde.
func pennelloFondo() uintptr {
	if gdi32CreateSolidBrush.Find() != nil {
		return 0
	}
	b, _, _ := gdi32CreateSolidBrush.Call(0x00060505) // COLORREF 0x00BBGGRR
	return b
}

// barraScura: barra del titolo scura (Windows 10 2004+/11) e, su Windows 11, dello stesso colore
// della pagina. Sui Windows che non lo conoscono la chiamata non fa niente.
func barraScura(hwnd uintptr) {
	h := windows.HWND(hwnd)
	v := uint32(1)
	if windows.DwmSetWindowAttribute(h, 20, unsafe.Pointer(&v), 4) != nil { // DWMWA_USE_IMMERSIVE_DARK_MODE
		_ = windows.DwmSetWindowAttribute(h, 19, unsafe.Pointer(&v), 4) // Windows 10 prima del 2004
	}
	c := uint32(0x00060505)
	_ = windows.DwmSetWindowAttribute(h, 35, unsafe.Pointer(&c), 4) // DWMWA_CAPTION_COLOR (Windows 11)
}

// finestraIngrandita: la finestra è ingrandita (IsZoomed). Con WM_DPICHANGED allora la misura la
// decide Windows (fin331-14, come in Tasso).
var user32IsZoomed = user32Coda.NewProc("IsZoomed")

func finestraIngrandita(hwnd uintptr) bool {
	if user32IsZoomed.Find() != nil {
		return false
	}
	r, _, _ := user32IsZoomed.Call(hwnd)
	return r != 0
}
