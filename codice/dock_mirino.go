package main

// Tasso Dock: il mirino sopra i giochi. È una finestrella trasparente "sempre in primo piano"
// al centro dello schermo del gioco, che non si può cliccare e non entra nel gioco (come il
// pannellino in gioco). Si vede nei giochi in finestra o a schermo intero senza bordi; in quelli
// a schermo intero "esclusivo" Windows non lascia disegnare sopra. Di base è spento.

import (
	"runtime"
	"strconv"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"tasso/dock"
)

const (
	mirLato = 80 // la finestra è un quadrato di 80x80 al centro
	mirKey  = 0x00010001
)

var (
	mirMu        sync.Mutex
	mirHwnd      uintptr
	mirOnce      sync.Once
	mirShown     bool
	mirAttuale   dock.Mirino
	pEllipse     = gdi32.NewProc("Ellipse")
	pCreatePen   = gdi32.NewProc("CreatePen")
	pDeleteObj   = gdi32.NewProc("DeleteObject")
	pGetStockObj = gdi32.NewProc("GetStockObject")
	pMonFromWnd  = user32.NewProc("MonitorFromWindow")
	pGetMonInfo  = user32.NewProc("GetMonitorInfoW")
	pGetFgWnd    = user32.NewProc("GetForegroundWindow")
)

func startMirino() {
	mirMu.Lock()
	defer mirMu.Unlock()
	mirOnce.Do(func() { go mirinoThread() })
}

// mirNonPartito (3.3.4): la finestra del mirino non è nata (RegisterClassEx o CreateWindowEx falliti).
// Come il pannellino (ovNonPartito): rimetto mirOnce, così la prossima volta che serve (isola
// riaccesa, impostazioni dell'isola cambiate con il mirino acceso) si riprova. Prima non si
// riprovava più fino al riavvio di Tasso.
func mirNonPartito(cosa string) {
	scriviAvvio("mirino: " + cosa + " non riuscito, riprovo alla prossima richiesta")
	mirMu.Lock()
	mirOnce = sync.Once{}
	mirMu.Unlock()
}

// mirCb: la funzione della finestra si registra una volta sola (ogni NewCallback occupa un posto
// che non si libera più: riprovando non se ne consumano altri).
var (
	mirCbOnce sync.Once
	mirCb     uintptr
)

var pClientToScreen = user32.NewProc("ClientToScreen")

func mirinoThread() {
	defer guard("mirino")
	runtime.LockOSThread()
	cls, _ := windows.UTF16PtrFromString("TassoMirino")
	mirCbOnce.Do(func() { mirCb = windows.NewCallback(mirWndProc) })
	wc := ovClass{lpfnWndProc: mirCb, lpszClassName: cls}
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	if r, _, e := pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 && e != windows.Errno(1410) { // 1410 = classe già registrata (secondo tentativo)
		mirNonPartito("RegisterClassEx")
		return
	}
	exStyle := uintptr(0x80000 | 0x20 | 0x8 | 0x80 | 0x08000000) // LAYERED|TRANSPARENT|TOPMOST|TOOLWINDOW|NOACTIVATE
	h, _, _ := pCreateWindowEx.Call(exStyle, uintptr(unsafe.Pointer(cls)), 0, 0x80000000, 0, 0, mirLato, mirLato, 0, 0, 0, 0)
	if h == 0 {
		mirNonPartito("CreateWindowEx")
		return
	}
	pSetLayeredAttr.Call(h, mirKey, 255, 1) // COLORKEY
	// niente "escluso dalle catture": è il segno che gli anti-cheat cercano negli overlay dei trucchi
	pSetTimer.Call(h, 1, 500, 0)
	mirMu.Lock()
	mirHwnd = h
	mirMu.Unlock()
	var m ovMsg
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		pTranslateMsg.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMsg.Call(uintptr(unsafe.Pointer(&m)))
	}
}

type monInfo struct {
	cbSize  uint32
	monitor rect
	work    rect
	flags   uint32
}

func mirWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch msg {
	case 0x000F: // WM_PAINT
		mirDisegna(hwnd)
		return 0
	case 0x0113: // WM_TIMER
		mirControlla(hwnd)
		return 0
	}
	r, _, _ := pDefWindowProc.Call(hwnd, msg, wp, lp)
	return r
}

var (
	mirLento   bool // P72: il timer del mirino è a 4 s (funzione spenta); solo dal filo del mirino
	mirX, mirY int32
	mirPosAt   time.Time
)

// mirControlla: il mirino si vede solo con la funzione accesa, in Gaming e con il gioco davanti.
func mirControlla(hwnd uintptr) {
	im := dockImp()
	// P72 (A7-6): con la funzione mirino spenta il timer gira ogni 4 s invece che ogni 0,5 s (accendendola,
	// il mirino compare al più dopo 4 s); accesa torna a 0,5 s.
	if acceso := im.Fa("mirino"); acceso == mirLento {
		ms := uintptr(4000)
		if acceso {
			ms = 500
		}
		pSetTimer.Call(hwnd, 1, ms, 0)
		mirLento = !acceso
	}
	// a schermo intero esclusivo Windows non lascia disegnare sopra (come l'isola, che lì si nasconde)
	vedi := im.Fa("mirino") && !officeMode() && gameInFront() && dkStatoNotifiche() != 3
	if !vedi {
		if mirShown {
			pShowWin.Call(hwnd, 0)
			mirShown = false
		}
		return
	}
	cambiato := im.Mirino != mirAttuale
	mirAttuale = im.Mirino
	fg, _, _ := pGetFgWnd.Call()
	mon, _, _ := pMonFromWnd.Call(fg, 2)
	mi := monInfo{}
	mi.cbSize = uint32(unsafe.Sizeof(mi))
	if r, _, _ := pGetMonInfo.Call(mon, uintptr(unsafe.Pointer(&mi))); r == 0 {
		return
	}
	cx := (mi.monitor.Left + mi.monitor.Right) / 2
	cy := (mi.monitor.Top + mi.monitor.Bottom) / 2
	// al centro dell'area del gioco (anche in finestra), non del monitor
	var cr rect
	if r, _, _ := pGetClientRect.Call(fg, uintptr(unsafe.Pointer(&cr))); r != 0 && cr.Right > 0 && cr.Bottom > 0 {
		pt := struct{ X, Y int32 }{cr.Right / 2, cr.Bottom / 2}
		if r, _, _ := pClientToScreen.Call(fg, uintptr(unsafe.Pointer(&pt))); r != 0 {
			cx, cy = pt.X, pt.Y
		}
	}
	x, y := cx-mirLato/2, cy-mirLato/2
	// la posizione si rimette solo se è cambiata (o ogni 5 s, per restare sopra il gioco)
	if mirShown && !cambiato && x == mirX && y == mirY && time.Since(mirPosAt) < 5*time.Second {
		return
	}
	mirX, mirY, mirPosAt = x, y, time.Now()
	pSetWindowPos.Call(hwnd, ^uintptr(0), uintptr(x), uintptr(y), mirLato, mirLato, 0x10|0x40)
	if !mirShown {
		pShowWin.Call(hwnd, 4)
		mirShown = true
		cambiato = true
	}
	if cambiato {
		pInvalidateRect.Call(hwnd, 0, 1)
	}
}

func coloreMirino(c string) uint32 {
	if len(c) != 7 {
		return rgb(57, 255, 136)
	}
	v, err := strconv.ParseUint(c[1:], 16, 32)
	if err != nil {
		return rgb(57, 255, 136)
	}
	r, g, b := uint32(v>>16)&255, uint32(v>>8)&255, uint32(v)&255
	col := rgb(r, g, b)
	if col == mirKey {
		col = rgb(r, g, b+1) // il colore "trasparente" non si può usare
	}
	return col
}

// mirDisegna: croce, croce con punto, punto o cerchio, con un bordino scuro per vederlo sul chiaro.
func mirDisegna(hwnd uintptr) {
	var ps ovPaint
	hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	if hdc == 0 {
		return
	}
	defer pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	sfondo, _, _ := pCreateBrush.Call(mirKey)
	tutto := rect{0, 0, mirLato, mirLato}
	pFillRect.Call(hdc, uintptr(unsafe.Pointer(&tutto)), sfondo)
	pDeleteObj.Call(sfondo)
	m := mirAttuale
	col := coloreMirino(m.Colore)
	scuro := rgb(10, 10, 10)
	c := int32(mirLato / 2)
	mezza := int32(m.Misura / 2)
	if mezza < 4 {
		mezza = 4
	}
	riempi := func(l, t, r, b int32, colore uint32) {
		br, _, _ := pCreateBrush.Call(uintptr(colore))
		rr := rect{l, t, r, b}
		pFillRect.Call(hdc, uintptr(unsafe.Pointer(&rr)), br)
		pDeleteObj.Call(br)
	}
	croce := func() {
		spazio := int32(3)
		// bordino scuro
		riempi(c-mezza-1, c-2, c-spazio+1, c+2, scuro)
		riempi(c+spazio-1, c-2, c+mezza+1, c+2, scuro)
		riempi(c-2, c-mezza-1, c+2, c-spazio+1, scuro)
		riempi(c-2, c+spazio-1, c+2, c+mezza+1, scuro)
		riempi(c-mezza, c-1, c-spazio, c+1, col)
		riempi(c+spazio, c-1, c+mezza, c+1, col)
		riempi(c-1, c-mezza, c+1, c-spazio, col)
		riempi(c-1, c+spazio, c+1, c+mezza, col)
	}
	punto := func() {
		riempi(c-2, c-2, c+2, c+2, scuro)
		riempi(c-1, c-1, c+1, c+1, col)
	}
	switch m.Forma {
	case "croce":
		croce()
	case "punto":
		riempi(c-3, c-3, c+3, c+3, scuro)
		riempi(c-2, c-2, c+2, c+2, col)
	case "cerchio":
		penna, _, _ := pCreatePen.Call(0, 2, uintptr(col))
		vecchia, _, _ := pSelectObject.Call(hdc, penna)
		vuoto, _, _ := pGetStockObj.Call(5) // NULL_BRUSH
		vb, _, _ := pSelectObject.Call(hdc, vuoto)
		pEllipse.Call(hdc, uintptr(c-mezza), uintptr(c-mezza), uintptr(c+mezza), uintptr(c+mezza))
		pSelectObject.Call(hdc, vb)
		pSelectObject.Call(hdc, vecchia)
		pDeleteObj.Call(penna)
		punto()
	default: // croce-punto
		croce()
		punto()
	}
}
