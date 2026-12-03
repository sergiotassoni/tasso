//go:build windows
// +build windows

package webview2

// Modifiche di Tasso per la finestra principale:
//   - misura e posto al primo avvio: la misura chiesta è in punti (come a 100%), si moltiplica per la
//     scala di Windows dello schermo e si stringe all'area di lavoro (senza la barra delle
//     applicazioni). Il centro si calcola con numeri con segno (prima, con 1366x768, un conto senza
//     segno metteva la finestra 16 px sopra lo schermo e il fondo sotto la barra);
//   - pagina "visibile" solo quando la finestra si vede: ridotta a icona o nascosta vicino
//     all'orologio, WebView2 riceve IsVisible = false (lo chiede Microsoft per le prestazioni).

import (
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32MonitorFromPoint = user32Coda.NewProc("MonitorFromPoint")
	user32GetMonitorInfoW  = user32Coda.NewProc("GetMonitorInfoW")
	user32GetCursorPos     = user32Coda.NewProc("GetCursorPos")
	user32IsIconic         = user32Coda.NewProc("IsIconic")
	shcoreGetDpiForMonitor = windows.NewLazySystemDLL("shcore.dll").NewProc("GetDpiForMonitor")
)

// windowPosTasso: la struttura WINDOWPOS di Windows (WM_WINDOWPOSCHANGED).
type windowPosTasso struct {
	hwnd, dopo   uintptr
	x, y, cx, cy int32
	flags        uint32
}

type monitorInfoTasso struct {
	cb     uint32
	monito [4]int32
	lavoro [4]int32
	flags  uint32
}

// misuraFinestra: dati l'area di lavoro (sinistra, alto, destra, basso, in pixel veri), la scala
// (1 = 100%) e la misura voluta in punti, restituisce posto e misura in pixel veri. La finestra
// non è mai più grande dell'area di lavoro (meno un piccolo margine) ed è centrata in essa.
// Separata dalle chiamate a Windows per poterla provare.
func misuraFinestra(area [4]int32, scala float64, wPunti, hPunti uint) (x, y, w, h int32) {
	if scala < 1 {
		scala = 1
	}
	aw, ah := area[2]-area[0], area[3]-area[1]
	margine := int32(16*scala + 0.5)
	w = int32(float64(wPunti)*scala + 0.5)
	h = int32(float64(hPunti)*scala + 0.5)
	if mw := aw - 2*margine; w > mw {
		w = mw
	}
	if mh := ah - margine; h > mh {
		h = mh
	}
	if w < 320 {
		w = min32(320, aw)
	}
	if h < 240 {
		h = min32(240, ah)
	}
	x = area[0] + (aw-w)/2
	y = area[1] + (ah-h)/2
	return
}

func min32(a, b int32) int32 {
	if a < b {
		return a
	}
	return b
}

// misuraCentrata: posto e misura per la finestra principale sullo schermo dove c'è il mouse (lo
// schermo da cui l'utente ha aperto Tasso). ok = false se Windows non risponde: allora si usa il
// vecchio modo, stretto allo schermo principale.
func misuraCentrata(wPunti, hPunti uint) (x, y, w, h int32, ok bool) {
	var pt [2]int32
	_, _, _ = user32GetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	punto := uintptr(uint32(pt[0])) | uintptr(uint32(pt[1]))<<32
	mon, _, _ := user32MonitorFromPoint.Call(punto, 1) // MONITOR_DEFAULTTOPRIMARY
	if mon == 0 {
		return
	}
	mi := monitorInfoTasso{cb: uint32(unsafe.Sizeof(monitorInfoTasso{}))}
	if r, _, _ := user32GetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi))); r == 0 {
		return
	}
	scala := 1.0
	if shcoreGetDpiForMonitor.Find() == nil {
		var dx, dy uint32
		if r, _, _ := shcoreGetDpiForMonitor.Call(mon, 0, uintptr(unsafe.Pointer(&dx)), uintptr(unsafe.Pointer(&dy))); r == 0 && dx >= 96 {
			scala = float64(dx) / 96
		}
	}
	x, y, w, h = misuraFinestra(mi.lavoro, scala, wPunti, hPunti)
	return x, y, w, h, w > 0 && h > 0
}

// paginaVisibile (finestra principale): dice a WebView2 se la pagina si vede. Solo quando cambia.
func (w *webview) paginaVisibile(v bool) {
	if w.fuori || w.barra {
		return
	}
	n := int32(0)
	if v {
		n = 1
	}
	if atomic.SwapInt32(&w.nascostaPagina, 1-n) == 1-n {
		return // era già così
	}
	if c, ok := w.browser.(interface{ MettiVisibile(bool) }); ok {
		c.MettiVisibile(v)
	}
}

// VisibileBarra (modifica di Tasso, isola): l'isola nascosta (film, gioco a schermo intero, nascosta
// da te) dice a WebView2 che la pagina non si vede, così non disegna; prima di rimostrarla torna
// visibile. Solo quando cambia. Va chiamata dal filo della finestra (dentro Dispatch).
func VisibileBarra(v WebView, vis bool) {
	w, ok := v.(*webview)
	if !ok || !w.barra {
		return
	}
	n := int32(0)
	if vis {
		n = 1
	}
	if atomic.SwapInt32(&w.nascostaPagina, 1-n) == 1-n {
		return // era già così
	}
	if c, ok := w.browser.(interface{ MettiVisibile(bool) }); ok {
		c.MettiVisibile(vis)
	}
}

func finestraAIcona(hwnd uintptr) bool {
	r, _, _ := user32IsIconic.Call(hwnd)
	return r != 0
}
