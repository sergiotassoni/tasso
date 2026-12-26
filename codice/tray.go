package main

// Icona di Tasso nell'area di notifica (in basso a destra, vicino a Wi-Fi e volume, anche sotto la
// freccetta). Con l'icona Tasso resta acceso in background:
//   - clic (o doppio clic) sull'icona: riapre la finestra e la porta davanti;
//   - clic destro: Apri Tasso, Boost / Rimetti com'era, Traduzione dei giochi, Modalità, Chiudi Tasso
//     (in Ufficio niente Boost e niente traduzione);
//   - la X della finestra la nasconde qui (Impostazioni → "Resta acceso vicino all'orologio");
//     la prima volta un avviso dall'icona spiega come chiuderlo davvero. Ridurre a icona resta normale.
//
// Tutto il lavoro con l'icona gira su un solo filo (LockOSThread) con una sua finestra nascosta e il
// suo ciclo dei messaggi. La finestra è una finestra vera mai mostrata e non "message-only": solo
// le finestre vere ricevono "TaskbarCreated", che Windows manda quando Esplora risorse si riavvia
// (l'icona va rimessa). Nessuna chiamata alla WebView fuori da wv.Dispatch.

import (
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf16"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"

	"tasso/dock"
	"tasso/modipc"
	"tasso/traduce"
)

var (
	shell32              = windows.NewLazySystemDLL("shell32.dll")
	pShellNotifyIcon     = shell32.NewProc("Shell_NotifyIconW")
	pRegisterWindowMsg   = user32.NewProc("RegisterWindowMessageW")
	pChangeWndMsgFilter  = user32.NewProc("ChangeWindowMessageFilterEx")
	pCreatePopupMenu     = user32.NewProc("CreatePopupMenu")
	pAppendMenu          = user32.NewProc("AppendMenuW")
	pTrackPopupMenuEx    = user32.NewProc("TrackPopupMenuEx")
	pDestroyMenu         = user32.NewProc("DestroyMenu")
	pSetMenuDefaultItem  = user32.NewProc("SetMenuDefaultItem")
	pEndMenu             = user32.NewProc("EndMenu")
	pLoadImage           = user32.NewProc("LoadImageW")
	pLoadIcon            = user32.NewProc("LoadIconW")
	pDestroyWindowTray   = user32.NewProc("DestroyWindow")
	pPostQuitMessageTray = user32.NewProc("PostQuitMessage")
	pKillTimer           = user32.NewProc("KillTimer")
)

// NOTIFYICONDATAW (Vista e successivi): 976 byte a 64 bit.
type notifyIconData struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         windows.GUID
	HBalloonIcon     uintptr
}

const (
	trayID        = 1
	wmTrayIcona   = 0x8000 + 41 // WM_APP+41: messaggi dell'icona (clic, menu)
	wmTrayFerma   = 0x8000 + 42 // togli l'icona e chiudi il filo
	wmTrayAvviso  = 0x8000 + 43 // mostra l'avviso preparato da trayAvviso
	trayTimerAdd  = 1           // riprova a mettere l'icona (Esplora risorse non ancora pronto)
	nimAdd        = 0
	nimModify     = 1
	nimDelete     = 2
	nimSetVersion = 4
	nifMessage    = 0x01
	nifIcon       = 0x02
	nifTip        = 0x04
	nifInfo       = 0x10
	nifShowTip    = 0x80
	niifUser      = 0x04
	niifLargeIcon = 0x20
	niifQuiet     = 0x80 // NIIF_RESPECT_QUIET_TIME
	ninSelect     = 0x400
	ninKeySelect  = 0x401
	ninBalloonClk = 0x405
	wmContextMenu = 0x007B
	wmLButtonDbl  = 0x0203
	wmTimerMsg    = 0x0113
	wmDestroyMsg  = 0x0002

	// voci del menu
	tmApri       = 1
	tmBoost      = 2
	tmRimetti    = 3
	tmTraduzione = 4
	tmDock       = 5
	tmChiudi     = 9
	tmModo       = 20 // + indice in trayModi
)

var trayModi = []struct{ id, nome string }{
	{"normale", "Normale"}, {"gaming", "Gaming"}, {"fps", "FPS competitivo"}, {"film", "Film"}, {"silenzioso", "Silenziosa"},
}

var (
	trayOnce       sync.Once
	trayHwnd       atomic.Uintptr
	trayIcona      atomic.Bool // l'icona è davvero nell'area di notifica (solo allora la X nasconde)
	trayFermata    atomic.Bool // trayStop chiamata: niente più icona
	trayFinito     = make(chan struct{})
	trayMsgBarra   uint32 // "TaskbarCreated"
	trayIco        uintptr
	trayIcoBig     uintptr
	trayIcoProprie bool // trayIco/trayIcoBig vengono da LoadImage (non condivise)
	trayAvvMu      sync.Mutex
	trayAvvCoda    []trayAvvisoDati // avvisi in attesa: due insieme non si sovrascrivono
)

// startTray mette l'icona (da chiamare una volta, dopo aver creato la finestra di Tasso).
func startTray() {
	trayOnce.Do(func() {
		webview2.ChiusuraHook = trayChiusuraX
		go trayFilo()
	})
}

// trayStop toglie l'icona: chiusura vera, aggiornamento, Togli Tasso. Si può chiamare più volte.
func trayStop() {
	if trayFermata.Swap(true) {
		return
	}
	trayIcona.Store(false)
	h := trayHwnd.Load()
	if h == 0 {
		return
	}
	pPostMessage.Call(h, wmTrayFerma, 0, 0)
	select {
	case <-trayFinito:
	case <-time.After(2 * time.Second):
		// il filo dell'icona non risponde: la tolgo da qui (Shell_NotifyIcon va bene da ogni filo)
		nid := notifyIconData{HWnd: h, UID: trayID}
		nid.CbSize = uint32(unsafe.Sizeof(nid))
		pShellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
	}
}

// bindTray: l'interruttore delle Impostazioni.
func bindTray(w webview2.WebView) {
	bindApriSenzaUAC(w)   // apri_senza_uac.go: la domanda "senza la domanda di Windows" e il suo interruttore
	bindChiediPermessi(w) // apri_admin.go: "Chiedi i permessi" nel banner di un account non amministratore
	_ = w.Bind("goSetCloseToTray", func(on bool) string { return setCloseToTray(on) })
}

// setCloseToTray: con la X Tasso resta vicino all'orologio (on) o si chiude. UFF-01: se settings.json
// non si salva resta com'era anche in memoria e la pagina mostra il messaggio.
func setCloseToTray(on bool) string {
	var prima bool
	if !updateSettings(func(s *Settings) { prima, s.NoCloseToTray = s.NoCloseToTray, !on }) {
		rimettiInMemoria(func(s *Settings) { s.NoCloseToTray = prima })
		return trGo(msgSalvaImpossibile)
	}
	return "ok"
}

// trayChiusuraX: la X della finestra (gira nel filo della finestra, via ChiusuraHook). true = ci pensa
// Tasso (nascosta, o chiusura vera come "Chiudi Tasso"); false = la finestra si chiude subito.
func trayChiusuraX() bool {
	if wv == nil {
		return false
	}
	if trayFermata.Load() {
		return false // l'icona è già tolta: Tasso si sta già chiudendo (Chiudi Tasso, aggiornamento, Togli Tasso)
	}
	if !trayIcona.Load() {
		return xChiudeDavvero() // senza icona la X chiude davvero, se no Tasso resterebbe acceso senza modo di riaprirlo
	}
	// Gira nel filo della finestra: non deve mai aspettare un lucchetto (blocco al primo avvio: con
	// setMu preso da un lavoro fermo la finestra diventava "Non risponde"). Se le impostazioni non
	// si leggono entro mezzo secondo, la X chiude davvero: meglio che una finestra bloccata.
	preso := false
	for t0 := time.Now(); time.Since(t0) < 500*time.Millisecond; time.Sleep(10 * time.Millisecond) {
		if preso = setMu.TryLock(); preso {
			break
		}
	}
	if !preso {
		go func() {
			defer guard("tray.go:scriviAvvio")
			scriviAvvio("X: impostazioni occupate da un lavoro fermo, chiudo Tasso invece di nasconderlo")
		}()
		return xChiudeDavvero()
	}
	no, visto := settings.NoCloseToTray, settings.TrayTipShown
	setMu.Unlock()
	if no {
		return xChiudeDavvero()
	}
	// fin331-10: con la X il portachiavi si chiude subito (prima restava aperto per altri 5 minuti,
	// riapribile dall'icona vicino all'orologio senza PIN). In un filo a parte: vaultMu non blocca la finestra.
	go func() { defer guard("tray.go:vaultChiudi"); vaultChiudiEAvvisa("x") }()
	pShowWin.Call(uintptr(wv.Window()), 0) // SW_HIDE
	if !visto {
		go func() {
			defer guard("tray.go:avviso")
			updateSettings(func(s *Settings) { s.TrayTipShown = true })
			trayAvviso("Tasso resta acceso qui", "Clic sull'icona per riaprirlo, clic destro per chiuderlo.", false)
		}()
	}
	return true
}

// xChiudeDavvero (3.3.3, AZ8 🔴1): la X che chiude davvero passa dagli stessi controlli e dalla stessa
// chiusura di "Chiudi Tasso" (tray.go, goQuit): prima chiudeva la finestra e basta, anche a metà di una
// pulizia o di un aggiornamento, e lasciava acceso il Boost, la modalità della partita e la frequenza in
// prova. Gira in un filo a parte: tassoNonSiChiude e chiudiTasso possono aspettare dei lucchetti.
func xChiudeDavvero() bool {
	go func() {
		defer guard("tray.go:xChiudeDavvero")
		if tassoNonSiChiude() {
			trayApri()
			trayAvviso("Tasso", fraseNonSiChiude(), false)
			if !trayIcona.Load() { // senza icona l'avviso di Windows non si vede
				messageBox(fraseNonSiChiude(), "Tasso")
			}
			return
		}
		chiudiTasso()
	}()
	return true
}

// mostraFinestra riapre una finestra nascosta o ridotta a icona e la porta davanti. Se era
// ingrandita resta ingrandita (SW_RESTORE solo se è ridotta a icona).
func mostraFinestra(hwnd uintptr) {
	pShowWin.Call(hwnd, 5) // SW_SHOW
	if ic, _, _ := pIsIconic.Call(hwnd); ic != 0 {
		pShowWin.Call(hwnd, 9) // SW_RESTORE
	}
	rimettiSulloSchermo(hwnd)
	pSetFg.Call(hwnd)
}

// rimettiSulloSchermo (fix331-schermi, fin331-14 punto 7): Tasso nascosta vicino all'orologio può
// tenere le coordinate di uno schermo che intanto è stato spento o staccato. Se la finestra non
// tocca più nessuno schermo, torna al centro dello schermo principale (con la sua misura, stretta
// se non ci sta). Se era ingrandita, si ingrandisce di nuovo sullo schermo principale.
func rimettiSulloSchermo(hwnd uintptr) {
	if m, _, _ := dkMonitorFromWnd.Call(hwnd, 0); m != 0 { // MONITOR_DEFAULTTONULL
		return
	}
	var princ dkSchermo
	trovato := false
	for _, s := range dkSchermi() {
		if s.princ {
			princ, trovato = s, true
			break
		}
	}
	if !trovato {
		return
	}
	zoom, _, _ := dkIsZoomed.Call(hwnd)
	if zoom != 0 {
		pShowWin.Call(hwnd, 9) // SW_RESTORE: prima la misura normale, poi di nuovo ingrandita
	}
	var r dock.Rett
	pGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	a := princ.lavoro
	w, h := r.Larg(), r.Alt()
	if w <= 0 || w > a.Larg() {
		w = a.Larg()
	}
	if h <= 0 || h > a.Alt() {
		h = a.Alt()
	}
	x, y := a.L+(a.Larg()-w)/2, a.T+(a.Alt()-h)/2
	// HWND_TOP, SWP_NOZORDER|SWP_NOACTIVATE
	dkSetWindowPos.Call(hwnd, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(h), 0x4|0x10)
	if zoom != 0 {
		pShowWin.Call(hwnd, 3) // SW_MAXIMIZE: sullo schermo dove ora si trova
	}
}

// trayApri: riapre Tasso (nel filo della finestra).
func trayApri() {
	if wv == nil {
		return
	}
	// portaDavanti (bentornato_apri.go): Windows a volte rifiuta il fuoco a un clic arrivato dall'isola
	// (finestra che non si attiva): senza l'aggancio "Dettagli" e "Apri" non aprivano niente (Sergio)
	wv.Dispatch(func() { portaDavanti(uintptr(wv.Window())) })
}

type trayAvvisoDati struct {
	tit, txt string
	quiet    bool
}

func trayAvvMetti(tit, txt string, quiet bool) {
	trayAvvMu.Lock()
	if len(trayAvvCoda) < 20 {
		trayAvvCoda = append(trayAvvCoda, trayAvvisoDati{tit, txt, quiet})
	}
	trayAvvMu.Unlock()
}

// trayAvviso mostra un avviso dall'icona (su Windows 10/11 diventa una notifica). Testi in italiano:
// li traduco qui. quiet: rispetta "Non disturbare" e la prima ora dopo l'installazione.
func trayAvviso(titolo, testo string, quiet bool) {
	h := trayHwnd.Load()
	if h == 0 || !trayIcona.Load() {
		return
	}
	trayAvvMetti(trGo(titolo), trGo(testo), quiet)
	pPostMessage.Call(h, wmTrayAvviso, 0, 0)
}

// trayAvvisoTesto: come trayAvviso, ma traduce solo il titolo: il testo è dell'utente (un
// promemoria, un appunto…) e resta com'è. Mai silenzioso.
// false se non si può mostrare (l'icona vicino all'orologio è spenta o non c'è ancora).
func trayAvvisoTesto(titolo, testo string) bool {
	h := trayHwnd.Load()
	if h == 0 || !trayIcona.Load() {
		return false
	}
	trayAvvMetti(trGo(titolo), testo, false)
	pPostMessage.Call(h, wmTrayAvviso, 0, 0)
	return true
}

// trayTesto: testo di una voce del menu, tradotto e con la prima lettera maiuscola.
func trayTesto(s string) string {
	r := []rune(trGo(s))
	if len(r) > 0 {
		r[0] = unicode.ToUpper(r[0])
	}
	return strings.ReplaceAll(string(r), "&", "&&")
}

func copiaUTF16(dst []uint16, s string) {
	u := tagliaUTF16(s, len(dst)-1)
	n := copy(dst, u)
	dst[n] = 0
}

// tagliaUTF16 (correzioni-5, island-A ⚪): il testo in al massimo max unità UTF-16. Se è più lungo si taglia a
// una parola intera con "…" (prima si tagliava a metà, anche a metà di una lettera fuori dal BMP).
func tagliaUTF16(s string, max int) []uint16 {
	u := utf16.Encode([]rune(s))
	if max <= 0 {
		return nil
	}
	if len(u) <= max {
		return u
	}
	r := []rune(s)
	for len(r) > 0 && len(utf16.Encode(r))+1 > max {
		r = r[:len(r)-1]
	}
	t := string(r)
	if i := strings.LastIndexAny(t, " \n"); i > len(t)/2 {
		t = t[:i]
	}
	t = strings.TrimRight(t, " ,;:·-") + "…"
	return utf16.Encode([]rune(t))
}

// ---------------- Il filo dell'icona ----------------

func trayFilo() {
	defer guard("tray.go:filo")
	runtime.LockOSThread()
	defer close(trayFinito)
	var hinst windows.Handle
	_ = windows.GetModuleHandleEx(0, nil, &hinst)
	cls, _ := windows.UTF16PtrFromString("TassoIcona")
	wc := ovClass{lpfnWndProc: windows.NewCallback(trayWndProc), lpszClassName: cls, hInstance: uintptr(hinst)}
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	if r, _, _ := pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return
	}
	// WS_EX_TOOLWINDOW, WS_POPUP, mai mostrata: niente pulsante nella barra delle applicazioni.
	h, _, _ := pCreateWindowEx.Call(0x80, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(cls)), 0x80000000, 0, 0, 0, 0, 0, 0, uintptr(hinst), 0)
	if h == 0 {
		return
	}
	defer pDestroyWindowTray.Call(h) // se il ciclo esce senza wmTrayFerma (per sicurezza)
	nome, _ := windows.UTF16PtrFromString("TaskbarCreated")
	r, _, _ := pRegisterWindowMsg.Call(uintptr(unsafe.Pointer(nome)))
	trayMsgBarra = uint32(r)
	// Tasso gira da amministratore: senza questo Windows non lascerebbe arrivare i messaggi di
	// Esplora risorse (che gira come utente normale): TaskbarCreated e i clic sull'icona.
	for _, m := range []uintptr{uintptr(trayMsgBarra), wmTrayIcona} {
		if m != 0 {
			pChangeWndMsgFilter.Call(h, m, 1, 0) // MSGFLT_ALLOW
		}
	}
	trayCaricaIcone(uintptr(hinst))
	trayHwnd.Store(h)
	if trayFermata.Load() {
		return
	}
	if !trayAggiungi(h) {
		pSetTimer.Call(h, trayTimerAdd, 3000, 0) // Esplora risorse non è ancora pronto (appena acceso il PC)
	}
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

// trayCaricaIcone: il tassino dalle risorse di Tasso.exe: l'icona del tema in uso
// (icone_tema.go), di base IconId 2 (assets/tasso.ico).
func trayCaricaIcone(hinst uintptr) {
	id := idIconaAttuale()
	cx, _, _ := pGetSysMetrics.Call(49)                      // SM_CXSMICON
	cy, _, _ := pGetSysMetrics.Call(50)                      // SM_CYSMICON
	trayIco, _, _ = pLoadImage.Call(hinst, id, 1, cx, cy, 0) // IMAGE_ICON
	bx, _, _ := pGetSysMetrics.Call(11)                      // SM_CXICON
	by, _, _ := pGetSysMetrics.Call(12)                      // SM_CYICON
	trayIcoBig, _, _ = pLoadImage.Call(hinst, id, 1, bx, by, 0)
	if trayIco == 0 && id != 2 {
		trayIco, _, _ = pLoadImage.Call(hinst, 2, 1, cx, cy, 0)
		trayIcoBig, _, _ = pLoadImage.Call(hinst, 2, 1, bx, by, 0)
	}
	trayIcoProprie = trayIco != 0 // caricate con LoadImage: si possono liberare al cambio di tema
	if trayIco == 0 {
		trayIco, _, _ = pLoadIcon.Call(hinst, 2)
	}
	if trayIco == 0 {
		trayIco, _, _ = pLoadIcon.Call(0, 32512) // IDI_APPLICATION
	}
}

func trayDati(h uintptr) notifyIconData {
	nid := notifyIconData{HWnd: h, UID: trayID}
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	return nid
}

// trayAggiungi mette l'icona (anche dopo il riavvio di Esplora risorse).
func trayAggiungi(h uintptr) bool {
	nid := trayDati(h)
	nid.UFlags = nifMessage | nifIcon | nifTip | nifShowTip
	nid.UCallbackMessage = wmTrayIcona
	nid.HIcon = trayIco
	copiaUTF16(nid.SzTip[:], "Tasso "+appVersion)
	ok, _, _ := pShellNotifyIcon.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	if ok == 0 {
		// c'è già (TaskbarCreated arrivato due volte): la aggiorno
		ok, _, _ = pShellNotifyIcon.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
	}
	if ok == 0 {
		return false
	}
	nid.UVersion = 4 // NOTIFYICON_VERSION_4: clic, tastiera e menu come le icone di Windows
	pShellNotifyIcon.Call(nimSetVersion, uintptr(unsafe.Pointer(&nid)))
	if trayFermata.Load() { // trayStop arrivata mentre la mettevo
		d := trayDati(h)
		pShellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&d)))
		return true
	}
	trayIcona.Store(true)
	return true
}

func trayWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch {
	case msg == wmTrayIcona:
		switch uint32(lp & 0xFFFF) {
		case ninSelect, ninKeySelect, wmLButtonDbl, ninBalloonClk:
			trayApri()
		case wmContextMenu:
			x, y := int32(int16(wp&0xFFFF)), int32(int16((wp>>16)&0xFFFF))
			trayMenu(hwnd, x, y)
		}
		return 0
	case msg == wmTrayAvviso:
		trayAvvMu.Lock()
		if len(trayAvvCoda) == 0 {
			trayAvvMu.Unlock()
			return 0
		}
		a := trayAvvCoda[0]
		trayAvvCoda = trayAvvCoda[1:]
		trayAvvMu.Unlock()
		tit, txt, quiet := a.tit, a.txt, a.quiet
		if trayIcona.Load() {
			nid := trayDati(hwnd)
			nid.UFlags = nifInfo
			copiaUTF16(nid.SzInfoTitle[:], tit)
			copiaUTF16(nid.SzInfo[:], txt)
			nid.DwInfoFlags = niifUser
			if trayIcoBig != 0 {
				nid.HBalloonIcon = trayIcoBig
				nid.DwInfoFlags |= niifLargeIcon
			} else {
				nid.HBalloonIcon = trayIco
			}
			if quiet {
				nid.DwInfoFlags |= niifQuiet
			}
			pShellNotifyIcon.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
		}
		return 0
	case msg == wmTrayTema:
		// è cambiato il tema (icone_tema.go): nuova icona, la vecchia si libera dopo averla tolta
		vecchia, vecchiaBig, proprie := trayIco, trayIcoBig, trayIcoProprie
		var hinst windows.Handle
		_ = windows.GetModuleHandleEx(0, nil, &hinst)
		trayCaricaIcone(uintptr(hinst))
		if trayIcona.Load() {
			nid := trayDati(hwnd)
			nid.UFlags = nifIcon
			nid.HIcon = trayIco
			pShellNotifyIcon.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
		}
		for _, v := range []uintptr{vecchia, vecchiaBig} {
			if proprie && v != 0 && v != trayIco && v != trayIcoBig {
				pDestroyIcoTe.Call(v) // mai quelle di LoadIcon (condivise)
			}
		}
		return 0
	case msg == wmTrayFerma:
		pEndMenu.Call()
		nid := trayDati(hwnd)
		pShellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
		trayIcona.Store(false)
		pDestroyWindowTray.Call(hwnd)
		return 0
	case msg == wmTimerMsg && wp == trayTimerAdd:
		if trayFermata.Load() || trayAggiungi(hwnd) {
			pKillTimer.Call(hwnd, trayTimerAdd)
		}
		return 0
	case msg == 0x0011: // WM_QUERYENDSESSION: Windows si spegne o ci si disconnette
		salvaAlloSpegnimento()
		return 1 // Tasso non blocca mai lo spegnimento
	case msg == 0x0016: // WM_ENDSESSION
		if wp != 0 {
			salvaAlloSpegnimento()
		} else {
			fineSessione.Store(false) // spegnimento annullato (da un programma o dall'utente)
			// 3.3.5: Tasso resta aperto e rimette da sé, ma se poi manca la corrente col Boost acceso serve ancora la
			// voce del prossimo accesso: la toglie solo se non c'è niente da rimettere
			go func() { defer guard("runonce"); rimettiAlProssimoAccesso() }()
		}
		return 0
	case msg == wmDestroyMsg:
		pPostQuitMessageTray.Call(0)
		return 0
	case trayMsgBarra != 0 && msg == uintptr(trayMsgBarra):
		// Esplora risorse si è riavviato (o è cambiata la scala dello schermo): rimetto l'icona.
		if !trayFermata.Load() {
			trayIcona.Store(false)
			vecchia, vecchiaBig, proprie := trayIco, trayIcoBig, trayIcoProprie
			var hinst windows.Handle
			_ = windows.GetModuleHandleEx(0, nil, &hinst)
			trayCaricaIcone(uintptr(hinst))
			if !trayAggiungi(hwnd) {
				pSetTimer.Call(hwnd, trayTimerAdd, 3000, 0)
			}
			// le icone di prima (la barra nuova non le ha più): si liberano, come nel cambio di tema
			for _, v := range []uintptr{vecchia, vecchiaBig} {
				if proprie && v != 0 && v != trayIco && v != trayIcoBig {
					pDestroyIcoTe.Call(v) // mai quelle di LoadIcon (condivise)
				}
			}
		}
		return 0
	}
	r, _, _ := pDefWindowProc.Call(hwnd, msg, wp, lp)
	return r
}

// ---------------- Menu del clic destro ----------------

// trayStato (3.3.3, AZ8): le impostazioni che servono al menu, lette l'ultima volta che setMu era libero.
type trayStato struct {
	paused, office, dockNascosto bool
	mode                         string
}

var trayUltimo atomic.Pointer[trayStato]

func trayMenu(hwnd uintptr, x, y int32) {
	if x == 0 && y == 0 {
		var p struct{ X, Y int32 }
		pGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
		x, y = p.X, p.Y
	}
	// 3.3.3 (AZ8): il menu gira nel filo dell'icona: non aspetta mai setMu più di 300 ms (con setMu preso
	// da un lavoro fermo l'icona non rispondeva più). Se non si libera uso gli ultimi valori letti; mai
	// letti = Boost e modalità in grigio (non so se Tasso è in pausa).
	var st trayStato
	preso := false
	for t0 := time.Now(); time.Since(t0) < 300*time.Millisecond; time.Sleep(10 * time.Millisecond) {
		if preso = setMu.TryLock(); preso {
			break
		}
	}
	if preso {
		st = trayStato{paused: settings.Paused, mode: settings.Mode, office: settings.Profile == "ufficio"}
		if settings.Dock == nil {
			st.dockNascosto = dock.Normalizza(dock.Impostazioni{}, true).Nascosta
		} else {
			st.dockNascosto = dock.Normalizza(*settings.Dock, false).Nascosta
		}
		setMu.Unlock()
		trayUltimo.Store(&st)
	} else if u := trayUltimo.Load(); u != nil {
		st = *u
	} else {
		st.paused = true
	}
	paused, mode, office := st.paused, st.mode, st.office
	if mode == "" {
		mode = "normale"
	}

	m, _, _ := pCreatePopupMenu.Call()
	if m == 0 {
		return
	}
	defer pDestroyMenu.Call(m)
	add := func(menu uintptr, flags, id uintptr, s string) {
		p, _ := windows.UTF16PtrFromString(trayTesto(s))
		pAppendMenu.Call(menu, flags, id, uintptr(unsafe.Pointer(p)))
	}
	const mfGrayed, mfChecked, mfPopup, mfSeparator = 0x1, 0x8, 0x10, 0x800
	grigio := func(off bool) uintptr {
		if off {
			return mfGrayed
		}
		return 0
	}
	add(m, 0, tmApri, "Apri Tasso")
	pSetMenuDefaultItem.Call(m, tmApri, 0) // in grassetto, come il clic sull'icona
	pAppendMenu.Call(m, mfSeparator, 0, 0)
	if !office {
		b := boostInfo()
		on, _ := b["on"].(bool)
		pending, _ := b["pending"].(bool)
		game, _ := b["game"].(string)
		add(m, grigio(paused || on || game != ""), tmBoost, "Boost")
		add(m, grigio(!on && !pending && game == ""), tmRimetti, "Rimetti com'era")
		f := uintptr(0)
		if traduce.Accesa() {
			f = mfChecked
		}
		add(m, f, tmTraduzione, "Traduzione dei giochi")
	}
	sub, _, _ := pCreatePopupMenu.Call()
	if sub != 0 {
		vis := map[string]bool{}
		for _, v := range modipc.Visibili(office, mode) {
			vis[v.ID] = true
		}
		for i, md := range trayModi {
			// le stesse della Home e di Tasso Island (modipc.Visibili): in Gaming tutte e cinque, in
			// Ufficio Gaming e FPS competitivo solo se sono già accese
			if !vis[md.id] {
				continue
			}
			f := grigio(paused)
			if md.id == mode {
				f |= mfChecked
			}
			add(sub, f, uintptr(tmModo+i), md.nome)
		}
		add(m, mfPopup, sub, "Modalità del PC") // il sottomenu si distrugge con il menu
	}
	// 3.3: Tasso Dock, la barra laterale (spunta = sullo schermo). Da qui si riapre anche dopo "Nascondi".
	fd := uintptr(0)
	if !st.dockNascosto {
		fd = mfChecked
	}
	if !dockAvviato.Load() { // 3.3.3 (AZ8): l'isola non è partita (pulizia programmata): la voce non farebbe niente
		fd = mfGrayed
	}
	add(m, fd, tmDock, "Tasso Island")
	pAppendMenu.Call(m, mfSeparator, 0, 0)
	add(m, 0, tmChiudi, "Chiudi Tasso")

	// Senza SetForegroundWindow il menu non si chiude cliccando altrove (regola di Windows).
	pSetFg.Call(hwnd)
	align := uintptr(0x20)                          // TPM_BOTTOMALIGN
	if a, _, _ := pGetSysMetrics.Call(40); a != 0 { // SM_MENUDROPALIGNMENT
		align |= 0x8 // TPM_RIGHTALIGN
	}
	cmd, _, _ := pTrackPopupMenuEx.Call(m, 0x100|0x80|0x2|align, uintptr(x), uintptr(y), hwnd, 0) // RETURNCMD|NONOTIFY|RIGHTBUTTON
	pPostMessage.Call(hwnd, 0, 0, 0)                                                              // WM_NULL
	if cmd != 0 {
		go trayComando(int(cmd))
	}
}

// trayComando: la voce scelta nel menu (fuori dal filo dell'icona: i lavori possono essere lunghi).
func trayComando(cmd int) {
	defer guard("tray.go:comando")
	switch {
	case cmd == tmApri:
		trayApri()
	case cmd == tmBoost:
		if officeMode() {
			return
		}
		// come il pulsante Boost (goBoostAll in boost.go)
		if async("boostall", func() {
			if m := boostProvaBlocca(); m != "" { // giro 10 (G10-04): Test Boost in corso
				trayAvvisoMsgs("Boost", []string{m})
				return
			}
			msgs, ok := boostOnOK()
			emit("onBoost", map[string]interface{}{"msgs": msgs, "state": boostInfo()})
			trayAvvisoMsgs("Boost", msgs)
			if ok {
				// Dal menu dell'icona la finestra di Tasso di solito non si vede: niente prova della
				// frequenza dello schermo (la conferma di 15 secondi resterebbe nascosta).
				fpsAutoFix(false)
			}
		}) == "busy" {
			trayAvviso("Tasso", "Tasso sta lavorando: riprova quando ha finito.", false)
		}
	case cmd == tmRimetti:
		// come "Rimetti com'era" (goBoostAllOff in boost.go)
		if async("boostoff", func() {
			if m := boostProvaBlocca(); m != "" { // giro 10 (G10-04): Test Boost in corso
				trayAvvisoMsgs("Rimetti com'era", []string{m})
				return
			}
			msgs := boostOff(true)
			emit("onBoost", map[string]interface{}{"msgs": msgs, "state": boostInfo()})
			trayAvvisoMsgs("Rimetti com'era", msgs)
		}) == "busy" {
			trayAvviso("Tasso", "Tasso sta lavorando: riprova quando ha finito.", false)
		}
	case cmd == tmTraduzione:
		if officeMode() {
			return
		}
		on := !traduce.Accesa()
		r, perche := traduce.Accendi(on)
		switch {
		case perche != "":
			trayAvviso("Traduzione dei giochi", perche, false)
		case r:
			// il tasto scelto in Giochi → Impostazioni → Tasti rapidi (di base F7)
			trayAvviso("Traduzione dei giochi", trGo("Traduzione accesa. Nel gioco premi ")+traduce.NomeTasto("pagina")+trGo(" per vedere le scritte tradotte."), false)
		default:
			trayAvviso("Traduzione dei giochi", "Traduzione spenta.", false)
		}
	case cmd >= tmModo && cmd < tmModo+len(trayModi):
		md := trayModi[cmd-tmModo]
		// come la finestra e Tasso Island (modoCambia in modi_pc.go: stessi controlli)
		if r := modoCambia(md.id, func(ok bool, nota string) {
			if nota != "" { // giro 12 (G12-02): "Ho spento il Boost e messo la modalità …" (già tradotta)
				trayAvviso("Modalità del PC", nota, ok)
			} else if ok {
				trayAvviso("Modalità del PC", trGo("Modalità attivata: ")+trayTesto(md.nome), true)
			} else {
				trayAvviso("Modalità del PC", "Non riuscito, riprova.", false)
			}
		}); r != "ok" {
			trayAvviso("Modalità del PC", r, false)
		}
	case cmd == tmDock:
		if dockImp().Nascosta {
			dockMostra()
		} else {
			dockNascondi()
			if dockTastoOK() {
				trayAvviso("Tasso Island", "L'isola è nascosta. La riapri con Ctrl+Alt+B o da questo menu.", false)
			} else {
				trayAvviso("Tasso Island", "L'isola è nascosta. La riapri da questo menu.", false)
			}
		}
	case cmd == tmChiudi:
		// come la X della finestra delle Impostazioni: non a metà di una pulizia o di Togli Tasso
		if tassoNonSiChiude() { // ecosistema.go (lo stesso controllo di Tasso.exe --chiudi)
			trayApri()
			trayAvviso("Tasso", fraseNonSiChiude(), false)
			return
		}
		chiudiTasso()
	}
}

// trayAvvisoMsgs: i messaggi del Boost in un avviso (tradotti uno per uno, come fa la finestra).
func trayAvvisoMsgs(titolo string, msgs []string) {
	t := make([]string, 0, len(msgs))
	for _, m := range msgs {
		t = append(t, trGo(m))
	}
	trayAvviso(titolo, strings.Join(t, " "), false)
}
