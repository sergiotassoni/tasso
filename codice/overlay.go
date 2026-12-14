package main

// Pannellino in gioco: una scritta piccola e trasparente nell'angolo in alto con CPU, scheda
// video e RAM. È una normale finestra "sempre in primo piano" che non si può cliccare:
// non entra dentro il gioco, quindi gli anti-cheat non hanno niente da dire.
// Si vede nei giochi in finestra o "schermo intero senza bordi".

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"tasso/tempcpu"

	"golang.org/x/sys/windows"
)

var (
	gdi32            = windows.NewLazySystemDLL("gdi32.dll")
	pRegisterClassEx = user32.NewProc("RegisterClassExW")
	pCreateWindowEx  = user32.NewProc("CreateWindowExW")
	pDefWindowProc   = user32.NewProc("DefWindowProcW")
	pGetMessage      = user32.NewProc("GetMessageW")
	pTranslateMsg    = user32.NewProc("TranslateMessage")
	pDispatchMsg     = user32.NewProc("DispatchMessageW")
	pSetLayeredAttr  = user32.NewProc("SetLayeredWindowAttributes")
	pSetTimer        = user32.NewProc("SetTimer")
	pInvalidateRect  = user32.NewProc("InvalidateRect")
	pBeginPaint      = user32.NewProc("BeginPaint")
	pEndPaint        = user32.NewProc("EndPaint")
	pFillRect        = user32.NewProc("FillRect")
	pSetWindowPos    = user32.NewProc("SetWindowPos")
	pGetSysMetrics   = user32.NewProc("GetSystemMetrics")
	pRegisterHotKey  = user32.NewProc("RegisterHotKey")
	pUnregHotKey     = user32.NewProc("UnregisterHotKey")
	pSendMessage     = user32.NewProc("SendMessageW")
	pGetClientRect   = user32.NewProc("GetClientRect")
	pCreateFont      = gdi32.NewProc("CreateFontW")
	pCreateBrush     = gdi32.NewProc("CreateSolidBrush")
	pSelectObject    = gdi32.NewProc("SelectObject")
	pSetBkMode       = gdi32.NewProc("SetBkMode")
	pSetTextColor    = gdi32.NewProc("SetTextColor")
	pTextOut         = gdi32.NewProc("TextOutW")
	pTextExtent      = gdi32.NewProc("GetTextExtentPoint32W")
)

const (
	ovW, ovH   = 560, 30
	ovKey      = 0x00010001 // colore "trasparente" (quasi nero, non usato dal testo)
	wmOvUpdate = 0x0400 + 7
)

type ovPaint struct {
	hdc         uintptr
	fErase      int32
	rcPaint     rect
	fRestore    int32
	fIncUpdate  int32
	rgbReserved [32]byte
}

type ovMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	ptX     int32
	ptY     int32
	private uint32
}

type ovClass struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

var (
	ovTick                 int
	ovLastSig              string
	ovMon                  uintptr // lo schermo dove ho messo il pannellino (0 = principale, senza gioco)
	pGetWindowLong         = user32.NewProc("GetWindowLongW")
	pSetWndDisplayAffinity = user32.NewProc("SetWindowDisplayAffinity")
	ovMu                   sync.Mutex
	ovHwnd                 uintptr
	ovInGame               bool
	ovManual               bool // mostrato a mano (tasto in Tasso o Ctrl+Maiusc+F12)
	ovSuppress             bool // nascosto a mano durante questa partita
	ovShown                bool
	ovFont                 uintptr
	ovKeyBrush             uintptr
	ovCPUTemp              float64 = -1
	ovOnce                 sync.Once
	ovTempStart            sync.Once
	ovHotkey               bool // Ctrl+Maiusc+F12 registrato (solo sul thread del pannellino)
)

func startOverlay() {
	ovOnce.Do(func() {
		go func() { defer guard("overlay.go:overlayThread"); overlayThread() }()
	})
}

func overlayThread() {
	runtime.LockOSThread()
	cls, _ := windows.UTF16PtrFromString("TassoOverlay")
	wc := ovClass{lpfnWndProc: windows.NewCallback(ovWndProc), lpszClassName: cls}
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	if r, _, _ := pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return
	}
	exStyle := uintptr(0x80000 | 0x20 | 0x8 | 0x80 | 0x08000000) // LAYERED|TRANSPARENT|TOPMOST|TOOLWINDOW|NOACTIVATE
	h, _, _ := pCreateWindowEx.Call(exStyle, uintptr(unsafe.Pointer(cls)), 0, 0x80000000, 0, 0, ovW, ovH, 0, 0, 0, 0)
	if h == 0 {
		return
	}
	pSetLayeredAttr.Call(h, ovKey, 245, 1|2) // COLORKEY | ALPHA
	// Niente "escluso dalle catture" (WDA_EXCLUDEFROMCAPTURE): il pannellino sta sopra i giochi ed è
	// il segno che gli anti-cheat cercano negli overlay dei trucchi (come per il mirino e l'isola).
	face, _ := windows.UTF16PtrFromString("Segoe UI")
	ovFont, _, _ = pCreateFont.Call(19, 0, 0, 0, 700, 0, 0, 0, 1, 0, 0, 3, 0, uintptr(unsafe.Pointer(face)))
	ovKeyBrush, _, _ = pCreateBrush.Call(ovKey)
	pSetTimer.Call(h, 1, 1000, 0)
	// Ctrl+Maiusc+F12 si registra in ovApply solo in Gaming con il pannellino acceso (in Word è Stampa).
	// Il tasto dell'autoclick si registra solo quando apri la pagina Giochi (acArm), così non
	// "ruba" F6 alle altre app se l'autoclick non lo usi.
	ovMu.Lock()
	ovHwnd = h
	ovMu.Unlock()
	ovApply(h)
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

func ovWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch msg {
	case 0x000F: // WM_PAINT
		ovPaintNow(hwnd)
		return 0
	case 0x0113: // WM_TIMER
		ovMu.Lock()
		shown, auto := ovShown, ovInGame && !ovManual && !ovSuppress
		ovMu.Unlock()
		if auto && shown != gameInFront() {
			ovApply(hwnd) // sei passato a un'altra finestra (o sei tornato al gioco): nascondo/mostro
			return 0
		}
		if shown {
			// il gioco è passato su un altro schermo: il pannellino lo segue (senza gioco davanti resta dov'è)
			if m := ovSchermoGioco(); m != 0 && m != ovMon {
				ovApply(hwnd)
				return 0
			}
		}
		if shown {
			// Mi rimetto sopra a tutto solo ogni 4 secondi e solo se non sono già in cima:
			// ri-assegnare "sempre in primo piano" ogni secondo faceva sfarfallare lo schermo.
			ovTick++
			if ovTick%4 == 0 && !ovIsTopmost(hwnd) {
				pSetWindowPos.Call(hwnd, ^uintptr(0), 0, 0, 0, 0, 0x1|0x2|0x10|0x4) // TOPMOST, NOSIZE|NOMOVE|NOACTIVATE|NOREDRAW
			}
			// Ridipingo solo se i numeri sono cambiati davvero (niente sfarfallio).
			if sig := ovSig(); sig != ovLastSig {
				ovLastSig = sig
				pInvalidateRect.Call(hwnd, 0, 0) // 0 = non cancellare lo sfondo prima: meno flicker
			}
		}
		return 0
	case 0x0312: // WM_HOTKEY
		if wp == 2 { // F6: autoclick
			acMu.Lock()
			running := acRunning
			acMu.Unlock()
			if running {
				go func() { defer guard("overlay.go:autoClickStop"); autoClickStop() }()
			} else {
				go func() { defer guard("overlay.go:autoClickStart"); autoClickStart(true) }()
			}
			return 0
		}
		ovMu.Lock()
		if ovShown {
			ovManual, ovSuppress = false, ovInGame
		} else {
			ovManual, ovSuppress = true, false
		}
		ovMu.Unlock()
		ovApply(hwnd)
		return 0
	case wmOvUpdate:
		ovApply(hwnd)
		return 0
	case wmOvUpdate + 1: // registra (o cambia) il tasto dell'autoclick
		pUnregHotKey.Call(hwnd, 2)
		if acRegister(hwnd) {
			return 1
		}
		return 0
	case wmOvUpdate + 2: // libera il tasto dell'autoclick
		pUnregHotKey.Call(hwnd, 2)
		return 0
	case wmOvUpdate + 3: // tasto del pannellino cambiato (tasti_rapidi.go)
		return ovKeyRegister(hwnd)
	}
	r, _, _ := pDefWindowProc.Call(hwnd, msg, wp, lp)
	return r
}

// ovApply decide se mostrare il pannellino e dove (sempre sul thread della finestra).
func ovApply(hwnd uintptr) {
	setMu.Lock()
	office := settings.Profile == "ufficio"
	paused := settings.Paused
	auto, pos := settings.OverlayOn && !paused && !office, settings.OverlayPos
	setMu.Unlock()
	ovMu.Lock()
	manuale := ovManual
	ovMu.Unlock()
	// Il tasto Ctrl+Maiusc+F12 (o quello scelto) è di Tasso solo quando serve: pannellino acceso da solo o aperto a
	// mano con "Mostra ora" (così si chiude anche dal gioco), mai in Ufficio né in pausa.
	vuoleTasto := (auto || manuale) && !office && !paused
	if vuoleTasto != ovHotkey {
		if vuoleTasto {
			// di base Ctrl+Maiusc+F12 (tasti_rapidi.go)
			c := ovKeyCode()
			r, _, _ := pRegisterHotKey.Call(hwnd, 1, uintptr(c>>16)|0x4000, uintptr(c&0xFFFF)) // senza ripetizione
			ovHotkey = r != 0
		} else {
			pUnregHotKey.Call(hwnd, 1)
			ovHotkey = false
		}
	}
	ovMu.Lock()
	if office {
		ovManual = false // in Ufficio niente pannellino, neanche chiesto a mano
	}
	show := ovManual || (auto && ovInGame && !ovSuppress && gameInFront())
	ovShown = show
	ovMu.Unlock()
	if !show {
		pShowWin.Call(hwnd, 0) // SW_HIDE
		return
	}
	// Sullo schermo del gioco (come l'isola e il mirino), non sempre sul principale. Senza gioco
	// davanti ("Mostra ora") resta sullo schermo principale.
	sw, _, _ := pGetSysMetrics.Call(0) // larghezza dello schermo principale
	sh, _, _ := pGetSysMetrics.Call(1) // altezza
	area := rect{0, 0, int32(sw), int32(sh)}
	ovMon = ovSchermoGioco()
	if ovMon != 0 {
		mi := monInfo{}
		mi.cbSize = uint32(unsafe.Sizeof(mi))
		if r, _, _ := pGetMonInfo.Call(ovMon, uintptr(unsafe.Pointer(&mi))); r != 0 {
			area = mi.monitor
		}
	}
	x := area.Right - ovW - 14
	if ovLeft(pos) {
		x = area.Left + 14
	}
	y := area.Top + 8
	if ovBottom(pos) {
		y = area.Bottom - ovH - 8
	}
	pSetWindowPos.Call(hwnd, ^uintptr(0), uintptr(x), uintptr(y), ovW, ovH, 0x10|0x40) // NOACTIVATE|SHOWWINDOW
	pShowWin.Call(hwnd, 4)                                                             // SW_SHOWNOACTIVATE
	pInvalidateRect.Call(hwnd, 0, 1)
	ovTempStart.Do(func() { go func() { defer guard("overlay.go:cpuTempLoop"); cpuTempLoop() }() })
}

// ovSchermoGioco: lo schermo (HMONITOR) della finestra del gioco davanti, 0 se il gioco non è davanti.
func ovSchermoGioco() uintptr {
	fg, _, _ := pGetFgWnd.Call()
	if fg == 0 || !gameInFront() {
		return 0
	}
	mon, _, _ := pMonFromWnd.Call(fg, 2) // MONITOR_DEFAULTTONEAREST
	return mon
}

type ovSeg struct {
	text  string
	color uint32
}

func rgb(r, g, b uint32) uint32 { return r | g<<8 | b<<16 }

// tempColorCPU: come Tasso e l'isola, il processore è giallo oltre 80 °C e rosso oltre 90 °C.
func tempColorCPU(t float64) uint32 {
	switch {
	case t > 90:
		return rgb(255, 90, 90)
	case t > 80:
		return rgb(255, 196, 70)
	}
	return rgb(120, 255, 190)
}

func tempColor(t float64, warn, hot float64) uint32 {
	switch {
	case t >= hot:
		return rgb(255, 90, 90)
	case t >= warn:
		return rgb(255, 196, 70)
	}
	return rgb(120, 255, 190)
}

func ovSegments() []ovSeg {
	ls := liveStats()
	white, lab := rgb(245, 245, 250), rgb(190, 160, 255)
	on := ovItems()
	var segs []ovSeg
	sep := func() {
		if len(segs) > 0 {
			segs = append(segs, ovSeg{"    ", white})
		}
	}
	if on["cpu"] || on["cputemp"] {
		ovMu.Lock()
		ct := ovCPUTemp
		ovMu.Unlock()
		if on["cpu"] || ct > 0 {
			sep()
			segs = append(segs, ovSeg{"CPU ", lab})
		}
		if on["cpu"] {
			if cpu, ok := ls["cpu"].(float64); ok {
				segs = append(segs, ovSeg{fmt.Sprintf("%d%%", int(cpu+0.5)), white})
			} else {
				segs = append(segs, ovSeg{"—", white}) // prima misura non ancora pronta: niente "0%" inventato
			}
		}
		if on["cputemp"] && ct > 0 {
			segs = append(segs, ovSeg{strings.Repeat(" ", b2i(on["cpu"])) + fmt.Sprintf("%d°", int(ct+0.5)), tempColorCPU(ct)})
		}
	}
	if g, ok := ls["gpu"].(map[string]interface{}); ok && g != nil && (on["gpu"] || on["gputemp"]) {
		u, uok := g["util"].(float64)
		t, tok := g["temp"].(float64)
		if (on["gpu"] && uok) || (on["gputemp"] && tok) {
			sep()
			segs = append(segs, ovSeg{"GPU ", lab})
			if on["gpu"] && uok {
				segs = append(segs, ovSeg{fmt.Sprintf("%d%%", int(u+0.5)), white})
			}
			if on["gputemp"] && tok {
				segs = append(segs, ovSeg{strings.Repeat(" ", b2i(on["gpu"])) + fmt.Sprintf("%d°", int(t+0.5)), tempColor(t, 78, 86)})
			}
		}
	}
	if tot, _ := ls["ramTotal"].(uint64); tot > 0 && on["ram"] {
		used, _ := ls["ramUsed"].(uint64)
		p := float64(used) * 100 / float64(tot)
		c := white
		if p >= 90 {
			c = rgb(255, 196, 70)
		}
		sep()
		segs = append(segs, ovSeg{"RAM ", lab}, ovSeg{fmt.Sprintf("%d%%", int(p+0.5)), c})
	}
	if on["ora"] {
		sep()
		segs = append(segs, ovSeg{time.Now().Format("15:04"), rgb(170, 175, 190)})
	}
	if len(segs) == 0 {
		segs = append(segs, ovSeg{"Tasso", lab})
	}
	return segs
}

func ovPaintNow(hwnd uintptr) {
	var ps ovPaint
	hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	defer pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	var cr rect
	pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&cr)))
	pFillRect.Call(hdc, uintptr(unsafe.Pointer(&cr)), ovKeyBrush)
	pSelectObject.Call(hdc, ovFont)
	pSetBkMode.Call(hdc, 1) // TRANSPARENT
	segs := ovSegments()
	// Larghezza totale per allineare a destra (o a sinistra).
	widths := make([]int32, len(segs))
	var total int32
	for i, s := range segs {
		u, _ := windows.UTF16FromString(s.text)
		var sz struct{ cx, cy int32 }
		pTextExtent.Call(hdc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&sz)))
		widths[i] = sz.cx
		total += sz.cx
	}
	setMu.Lock()
	left := ovLeft(settings.OverlayPos)
	setMu.Unlock()
	x := cr.Right - total - 6
	if left {
		x = 6
	}
	for i, s := range segs {
		u, _ := windows.UTF16FromString(s.text)
		n := uintptr(len(u) - 1)
		// Contorno scuro per leggerlo su qualsiasi sfondo del gioco.
		pSetTextColor.Call(hdc, uintptr(rgb(0, 0, 0)))
		for _, d := range [][2]int32{{-1, 0}, {1, 0}, {0, -1}, {0, 1}, {1, 1}} {
			pTextOut.Call(hdc, uintptr(x+d[0]), uintptr(4+d[1]), uintptr(unsafe.Pointer(&u[0])), n)
		}
		pSetTextColor.Call(hdc, uintptr(s.color))
		pTextOut.Call(hdc, uintptr(x), 4, uintptr(unsafe.Pointer(&u[0])), n)
		x += widths[i]
	}
}

func ovPost() {
	ovMu.Lock()
	h := ovHwnd
	ovMu.Unlock()
	if h != 0 {
		pPostMessage.Call(h, wmOvUpdate, 0, 0)
	}
}

func overlayGameStarted() {
	ovMu.Lock()
	ovInGame, ovSuppress = true, false
	ovMu.Unlock()
	ovPost()
}

func overlayGameEnded() {
	ovMu.Lock()
	ovInGame, ovSuppress = false, false
	ovMu.Unlock()
	ovPost()
}

func setOverlay(on bool, pos string) string {
	r, _ := setOverlayConIndietro(on, pos)
	return r
}

// setOverlayConIndietro: come setOverlay, e in più la funzione che rimette in memoria i valori di
// prima. BUG-C2-02: se settings.json non si salva la risposta lo dice. Per il profilo gioco (già
// acceso) la scelta resta in memoria; dalla pagina setOverlayPagina la rimette com'era.
func setOverlayConIndietro(on bool, pos string) (string, func()) {
	if pos != "sx" && pos != "sxb" && pos != "dxb" {
		pos = "dx"
	}
	var pOn, pAG, pT bool
	var pPos string
	ok := updateSettings(func(s *Settings) {
		pOn, pPos, pAG, pT = s.OverlayOn, s.OverlayPos, s.AutoGame, s.AutoGameTune
		s.OverlayOn = on
		s.OverlayPos = pos
		// Il pannellino appare da solo quando la modalità gioco automatica vede un gioco aperto. Prima
		// la accendeva il Boost automatico (tolto dalla finestra in 3.1): la accendo qui solo per
		// guardare i giochi (AutoGameTune: non cambia la modalità dei giochi senza una loro potenza).
		if on && !s.AutoGame {
			s.AutoGame, s.AutoGameTune = true, true
		}
		if !on {
			autoGameTuneCleanup(s)
		}
	})
	ovPost()
	indietro := func() {
		rimettiInMemoria(func(s *Settings) { s.OverlayOn, s.OverlayPos, s.AutoGame, s.AutoGameTune = pOn, pPos, pAG, pT })
		ovPost()
	}
	if !ok {
		return trGo(msgSalvaImpossibile), indietro
	}
	return "ok", indietro
}

// setOverlayPagina: l'interruttore del pannellino nella pagina. Se settings.json non si salva il
// pannellino resta com'era anche in memoria (la pagina non lo cambia e mostra il messaggio).
func setOverlayPagina(on bool, pos string) string {
	r, indietro := setOverlayConIndietro(on, pos)
	if r != "ok" {
		indietro()
	}
	return r
}

func overlayShow(show bool) string {
	if show {
		// Stessi controlli di ovApply: in Ufficio il pannellino non si mostra, neanche a mano.
		setMu.Lock()
		office := settings.Profile == "ufficio"
		setMu.Unlock()
		if office {
			return "In modalità Ufficio il pannellino non si mostra."
		}
		ovMu.Lock()
		pronto := ovHwnd != 0
		ovMu.Unlock()
		if !pronto {
			return "Il pannellino non è ancora pronto: riprova tra poco."
		}
	}
	ovMu.Lock()
	ovManual = show
	if !show {
		ovSuppress = ovInGame
	}
	ovMu.Unlock()
	ovPost()
	return "ok"
}

// cpuTempLoop legge la temperatura del processore mentre il pannellino è visibile o una pagina che
// la mostra è davanti (Hardware, Home, Giochi: Tasso in primo piano, mai durante un gioco).
// Fonti (tempcpu): prima HWiNFO con la memoria condivisa (in Go, ogni 2-5 secondi, niente PowerShell);
// poi, con PowerShell, LibreHardwareMonitor e OpenHardwareMonitor; per ultima la zona termica ACPI,
// che spesso è la scheda madre: la finestra la mostra come "zona termica (stima)", il pannellino no.
// PowerShell: ogni 15 secondi sulla pagina Hardware, ogni minuto altrove (più spesso darebbe piccoli
// scatti nel gioco). Dopo 3 letture vuote (o zona termica sempre uguale) PowerShell si ferma per
// tutta la sessione: riprovo solo se si apre LibreHardwareMonitor o OpenHardwareMonitor (controllo i
// processi, senza PowerShell). HWiNFO si controlla sempre: aprire la memoria condivisa non costa niente.
// cpuTempRiprova: chiesto da accendiTempCPU (un tocco su "Temp. CPU").
var cpuTempRiprova atomic.Bool

func cpuTempLoop() {
	var last, lastH, procCheck, gameCheck time.Time
	inGioco := false
	var acpiLast float64
	acpiSame, empty := 0, 0
	stopped := false
	progWas := false
	src := ""
	hOK := false
	metti := func(v float64, s string) {
		ovMu.Lock()
		ovCPUTemp, hwCPUTemp, hwCPUTempSrc = -1, -1, ""
		if v > 0 {
			hwCPUTemp, hwCPUTempSrc = v, s
			if s != tempcpu.FonteZona {
				ovCPUTemp = v // la stima della zona termica non va nel pannellino (non c'è posto per dirlo)
			}
		}
		ovCPUTempAt = time.Now()
		ovMu.Unlock()
	}
	for {
		ovMu.Lock()
		shown := ovShown
		watch := time.Since(hwWatchAt) < 30*time.Second && !ovInGame
		hwPage := hwWatchView == "hw"
		inPartita := ovInGame
		ovMu.Unlock()
		// anche l'isola usa la temperatura del processore: aperta (Temp. CPU), o in partita per
		// l'avviso di caldo e il riepilogo. Con LibreHardwareMonitor/OpenHardwareMonitor serve
		// questa lettura (HWiNFO l'isola lo legge da sola)
		isola := false
		if !shown {
			im := dockImp()
			isola = dockGuarda() || (inPartita && !im.Nascosta && (im.Fa("caldo") || im.Fa("riepilogo")))
			shown = isola
		}
		if watch && !shown {
			// un gioco è aperto: niente letture per le pagine di Tasso (controllo ogni 15 secondi)
			if time.Since(gameCheck) >= 15*time.Second {
				gameCheck = time.Now()
				bMu.Lock()
				partita := bGame != ""
				bMu.Unlock()
				inGioco = partita || runningGame() != ""
			}
			if inGioco {
				watch = false
			}
		}
		if watch && wv != nil {
			if fg, _, _ := pGetFgWindow.Call(); fg != uintptr(wv.Window()) {
				watch = false // Tasso non è in primo piano: nessuno guarda la pagina
			}
		}
		if !shown && !watch {
			time.Sleep(2 * time.Second)
			continue
		}
		if shown && !watch && !isola && !ovItems()["cputemp"] {
			time.Sleep(2 * time.Second) // il pannellino non mostra la temperatura
			continue
		}
		// 1) HWiNFO: ogni 2 secondi con una pagina davanti, ogni 5 col pannellino
		everyH := 5 * time.Second
		if watch {
			everyH = 2 * time.Second
		}
		if time.Since(lastH) >= everyH {
			lastH = time.Now()
			if l, ok := leggiHWiNFO(); ok {
				hOK, src = true, tempcpu.FonteHWiNFO
				ovMu.Lock()
				cpuTempProvato = false
				ovMu.Unlock()
				metti(l.Gradi, src)
				time.Sleep(2 * time.Second)
				continue
			}
			if hOK { // HWiNFO chiuso adesso: provo subito le altre fonti
				hOK, src, last = false, "", time.Time{}
				metti(-1, "")
			}
		}
		if hOK {
			time.Sleep(2 * time.Second)
			continue
		}
		// 3.3.1 (fin331-07 B5): in partita la temperatura del processore viene solo da HWiNFO (memoria
		// condivisa, letta in Go). Niente PowerShell ogni minuto: darebbe piccoli scatti nel gioco.
		// L'avviso di caldo e il riepilogo usano la sola °GPU.
		if inPartita {
			time.Sleep(2 * time.Second)
			continue
		}
		// 2) e 3) con PowerShell: solo se l'utente ha scelto di vederla (un tocco su "Temp. CPU")
		if !tempCPUScelta() {
			time.Sleep(2 * time.Second)
			continue
		}
		// un tocco su "Temp. CPU": si riprova subito. Prima, se PowerShell si era fermato, la tessera
		// restava su "Sto leggendo…" per sempre (prova sul PC di Sergio 5/12, HWiNFO non installato).
		if cpuTempRiprova.Swap(false) {
			stopped, empty, acpiSame, acpiLast, src = false, 0, 0, 0, ""
			last = time.Time{}
		}
		if stopped || src == tempcpu.FonteZona {
			// niente letture inutili: controllo solo (ogni 10 secondi) se è comparso un programma di monitoraggio
			if time.Since(procCheck) >= 10*time.Second {
				procCheck = time.Now()
				prog := exeRunning(programmiMonitor)
				if prog && !progWas {
					stopped, empty, acpiSame, acpiLast, src = false, 0, 0, 0, ""
					last = time.Time{}
				}
				progWas = prog
			}
			if stopped {
				time.Sleep(2 * time.Second)
				continue
			}
		}
		if shown && !watch && src == tempcpu.FonteZona {
			time.Sleep(2 * time.Second) // solo la stima della zona termica, che il pannellino non mostra
			continue
		}
		every := 60 * time.Second
		if watch && hwPage {
			every = 15 * time.Second // la pagina Hardware è davanti: lettura fresca anche col pannellino acceso
		}
		if time.Since(last) >= every {
			last = time.Now()
			r := runPS(cpuTempScript, 30*time.Second, nil)
			v, s := cpuTempDaScript(r.JSON)
			// la zona termica su molti PC dà sempre lo stesso numero: se resta identico per 3 letture
			// di fila non è un sensore vero, non lo mostro
			if s == tempcpu.FonteZona && v > 0 {
				if v == acpiLast {
					acpiSame++
				} else {
					acpiLast, acpiSame = v, 1
				}
				if acpiSame >= 3 {
					v = -1
				}
			} else {
				acpiLast, acpiSame = 0, 0
			}
			if v > 0 {
				empty = 0
				src = s
			} else {
				empty++
				src, s = "", ""
				if empty >= 3 || acpiSame >= 3 {
					stopped = true // 3 letture vuote o ferme: per questa sessione basta PowerShell
					progWas = exeRunning(programmiMonitor)
					procCheck = time.Now()
				}
			}
			ovMu.Lock()
			cpuTempProvato = v <= 0
			ovMu.Unlock()
			metti(v, s)
		}
		time.Sleep(2 * time.Second)
	}
}

// tempCPUScelta: l'utente ha scelto di vedere la temperatura del processore anche senza HWiNFO
// (PowerShell). Spenta di base: su un PC nuovo all'avvio non parte niente di nascosto.
func tempCPUScelta() bool {
	setMu.Lock()
	defer setMu.Unlock()
	return settings.TempCPUSi
}

// accendiTempCPU: il tocco su "Temp. CPU" (isola o finestra). Da qui in poi Tasso la legge da solo.
func accendiTempCPU() string {
	updateSettings(func(s *Settings) { s.TempCPUSi = true })
	ovMu.Lock()
	cpuTempProvato = false
	hwWatchAt = time.Now() // la prima lettura parte subito, anche se nessuna pagina è aperta
	ovMu.Unlock()
	cpuTempRiprova.Store(true) // il giro rifà subito una lettura anche se si era fermato (3 letture vuote)
	ovTempStart.Do(func() { go func() { defer guard("overlay.go:cpuTempLoop"); cpuTempLoop() }() })
	go avvisaSensori() // 3.3.1: se HWiNFO/LibreHardwareMonitor sono installati ma chiusi, si aprono da soli
	return "ok"
}

// cpuTempDaScript legge la riga di cpuTempScript: una lettera della fonte e i gradi ("L63.5").
// -1 se manca o non è plausibile.
func cpuTempDaScript(out string) (float64, string) {
	raw := strings.TrimSpace(out)
	if raw == "" {
		return -1, ""
	}
	s := raw[:1]
	f, err := strconv.ParseFloat(raw[1:], 64)
	if err != nil || (s != tempcpu.FonteLHM && s != tempcpu.FonteOHM && s != tempcpu.FonteZona) || !tempcpu.Plausibile(s, f) {
		return -1, ""
	}
	return f, s
}

// hwWatchAt: l'ultima volta che una pagina con la temperatura del processore era aperta;
// hwWatchView: quale ("hw" Hardware, "home", "games").
var (
	hwWatchAt   time.Time
	hwWatchView string
)

// ovCPUTempAt: quando è stata letta la temperatura (una lettura vecchia non si mostra come attuale).
var ovCPUTempAt time.Time

// hwCPUTemp: l'ultima temperatura del processore per la finestra (anche la stima della zona termica),
// hwCPUTempSrc la sua fonte (lettera di tempcpu). cpuTempProvato: l'ultima prova non ha trovato
// nessuna fonte (la finestra spiega come vederla).
var (
	hwCPUTemp      float64 = -1
	hwCPUTempSrc   string
	cpuTempProvato bool
)

// hwWatch: una pagina che mostra la temperatura del processore è aperta, quindi la leggo.
// Restituisce cpuTemp e src (lettera della fonte) se c'è una lettura di adesso, oppure
// cpuTempNone se nessuna fonte è disponibile.
func hwWatch(view string) map[string]interface{} {
	if view != "hw" && view != "home" && view != "games" {
		view = "hw"
	}
	ovMu.Lock()
	hwWatchAt, hwWatchView = time.Now(), view
	t, src, none := hwCPUTemp, hwCPUTempSrc, cpuTempProvato
	if time.Since(ovCPUTempAt) > 25*time.Second && !(view != "hw" && time.Since(ovCPUTempAt) < 75*time.Second) {
		t, src = -1, "" // fuori dalla pagina Hardware PowerShell legge ogni minuto: vale fino a 75 secondi
	}
	ovMu.Unlock()
	ovTempStart.Do(func() { go func() { defer guard("overlay.go:cpuTempLoop"); cpuTempLoop() }() })
	out := map[string]interface{}{}
	if t > 0 && src != "" {
		out["cpuTemp"] = t
		out["src"] = src
	} else if !tempCPUScelta() {
		out["cpuTempTocca"] = true // senza HWiNFO si legge dopo un tocco: la pagina mostra il tasto
	} else if none {
		out["cpuTempNone"] = true
	}
	return out
}

// cpuTempScript: LibreHardwareMonitor, poi OpenHardwareMonitor (stessa classe Sensor, SensorType
// 'Temperature'), poi la zona termica ACPI solo tra 20 e 110 °C. Scrive la fonte e i gradi.
const cpuTempScript = `
$t = $null; $src = ''
foreach ($ns in @(@('root/LibreHardwareMonitor', 'L'), @('root/OpenHardwareMonitor', 'O'))) {
  if ($t) { break }
  try {
    $all = @(Get-CimInstance -Namespace $ns[0] -ClassName Sensor -ErrorAction Stop | Where-Object { $_.SensorType -eq 'Temperature' })
    $s = $null
    foreach ($re in @('Core \(Tctl/Tdie\)|^CPU \(Tctl/Tdie\)', 'CPU Package', 'Tdie', 'Tctl', 'Core Max', 'CPU Total|CPU Core$|Core Average')) { if (-not $s) { $s = $all | Where-Object { $_.Name -match $re } | Select-Object -First 1 } }
    if ($s -and [double]$s.Value -ge 10 -and [double]$s.Value -le 125) { $t = [double]$s.Value; $src = $ns[1] }
  } catch {}
}
if (-not $t) {
  try {
    $z = Get-CimInstance -Namespace root/wmi -ClassName MSAcpi_ThermalZoneTemperature -ErrorAction Stop | Sort-Object -Property CurrentTemperature -Descending | Select-Object -First 1
    if ($z) { $c = ([double]$z.CurrentTemperature / 10) - 273.15; if ($c -ge 20 -and $c -le 110 -and ($c -gt 28 -or $c -lt 27)) { $t = $c; $src = 'A' } }
  } catch {}
}
if ($t) { [Console]::Out.WriteLine('JSON ' + $src + ([math]::Round($t, 1)).ToString([Globalization.CultureInfo]::InvariantCulture)) }
`

// acRegister registra il tasto scelto per l'autoclick (di base F6). Va chiamata sul thread del pannellino.
func acRegister(hwnd uintptr) bool {
	setMu.Lock()
	vk, mods := settings.AcVK, settings.AcMods
	setMu.Unlock()
	if vk == 0 {
		vk = 0x75 // F6
	}
	r, _, _ := pRegisterHotKey.Call(hwnd, 2, uintptr(mods&0xF|0x4000), uintptr(vk))
	return r != 0
}

// acArm registra il tasto dell'autoclick (pagina Giochi aperta). Restituisce false se è già usato da altri.
func acArm() bool {
	setMu.Lock()
	paused := settings.Paused || settings.Profile == "ufficio" // in Ufficio F6 resta alle altre app
	setMu.Unlock()
	ovMu.Lock()
	h := ovHwnd
	ovMu.Unlock()
	if h == 0 || paused {
		return false
	}
	r, _, _ := pSendMessage.Call(h, wmOvUpdate+1, 0, 0)
	return r != 0
}

func acDisarm() {
	ovMu.Lock()
	h := ovHwnd
	ovMu.Unlock()
	if h != 0 {
		pSendMessage.Call(h, wmOvUpdate+2, 0, 0)
	}
}

func setAutoClickKey(vk, mods uint32) string {
	// stesse regole di tutti i tasti rapidi di Tasso (tasti_rapidi.go, traduce/tasti.go): niente
	// Esc, lettere da sole, combinazioni di Windows, né un tasto già usato da un'altra funzione
	if vk == 0x0D {
		return "Questo tasto non si può usare: scegline un altro."
	}
	if m := controllaTastoTasso((mods&0xF)<<16|vk, nomeTastoAc); m != "" {
		return m
	}
	setMu.Lock()
	oldVK, oldMods := settings.AcVK, settings.AcMods
	setMu.Unlock()
	if !updateSettings(func(s *Settings) { s.AcVK, s.AcMods = vk, mods&0xF }) {
		rimettiInMemoria(func(s *Settings) { s.AcVK, s.AcMods = oldVK, oldMods }) // BUG-C2-02
		return trGo(msgSalvaImpossibile)
	}
	ovMu.Lock()
	h := ovHwnd
	ovMu.Unlock()
	if h == 0 {
		return "ok"
	}
	if r, _, _ := pSendMessage.Call(h, wmOvUpdate+1, 0, 0); r == 0 {
		updateSettings(func(s *Settings) { s.AcVK, s.AcMods = oldVK, oldMods })
		pSendMessage.Call(h, wmOvUpdate+1, 0, 0)
		return "Questo tasto è già usato da un altro programma: scegline un altro."
	}
	return "ok"
}

// gameInFront: il pannellino automatico si vede solo quando il gioco è la finestra davanti,
// così non resta sopra Chrome o Discord se esci un attimo dal gioco.
func gameInFront() bool {
	pid := gamePid.Load()
	if pid == 0 {
		return false
	}
	fg, _, _ := pGetFgWindow.Call()
	if fg == 0 {
		return false
	}
	var fpid uint32
	pGetWindowPid.Call(fg, uintptr(unsafe.Pointer(&fpid)))
	return fpid == pid
}

// ovIsTopmost dice se la finestra ha già il flag "sempre in primo piano" (WS_EX_TOPMOST = 0x8).
func ovIsTopmost(hwnd uintptr) bool {
	ex, _, _ := pGetWindowLong.Call(hwnd, ^uintptr(19)) // GWL_EXSTYLE = -20
	return ex&0x8 != 0
}

// ovSig è una firma dei numeri mostrati: se non cambia, non ridipingo (niente sfarfallio).
func ovSig() string {
	var b strings.Builder
	for _, s := range ovSegments() {
		b.WriteString(s.text)
	}
	return b.String()
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
