//go:build windows

package main

// Tasso Telecomando: i tocchi del telefono diventano clic, rotella e tasti veri sul PC, con
// SendInput di Windows (come l'autoclick di Tasso). Niente PowerShell, niente programmi esterni.
//
// Il tocco arriva come punto tra 0 e 1 sull'immagine dello schermo che si vede sul telefono (3.3.2:
// quello scelto, di base il principale); telecomando.Assoluto lo porta alle coordinate del mouse su
// tutto il desktop virtuale (anche con schermi a sinistra o sopra, in coordinate negative).

import (
	"errors"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"

	"tasso/dock"
	"tasso/telecomando"
)

var (
	telSendInput       = user32.NewProc("SendInput")
	telGetSystemMetric = user32.NewProc("GetSystemMetrics")
	telLockWorkStation = user32.NewProc("LockWorkStation")
)

// telMouse: come MOUSEINPUT dentro INPUT (64 bit: 40 byte).
type telMouse struct {
	tipo      uint32
	_         uint32
	dx, dy    int32
	mouseData uint32
	flags     uint32
	time      uint32
	_         uint32
	extra     uintptr
}

// telTasto: come KEYBDINPUT dentro INPUT, con lo spazio che manca per arrivare a 40 byte.
type telTasto struct {
	tipo  uint32
	_     uint32
	vk    uint16
	scan  uint16
	flags uint32
	time  uint32
	_     uint32
	extra uintptr
	_     [8]byte
}

const (
	mfMove        = 0x0001
	mfSinGiu      = 0x0002
	mfSinSu       = 0x0004
	mfDesGiu      = 0x0008
	mfDesSu       = 0x0010
	mfRotella     = 0x0800
	mfVirtualDesk = 0x4000
	mfAssoluto    = 0x8000

	kfEsteso  = 0x0001
	kfSu      = 0x0002
	kfUnicode = 0x0004
)

// telMetrica: GetSystemMetrics (Tasso è "per-monitor DPI aware": pixel veri).
func telMetrica(i int) int {
	r, _, _ := telGetSystemMetric.Call(uintptr(i))
	return int(int32(r))
}

// telSchermi: lo schermo che si vede sul telefono (3.3.2: quello scelto, di base il principale) e il
// desktop virtuale (tutti gli schermi), in pixel.
func telSchermi() (prim, virt telecomando.Rett) {
	prim = telBersaglio().Rett()
	virt = telecomando.Rett{X: telMetrica(76), Y: telMetrica(77), W: telMetrica(78), H: telMetrica(79)} // SM_*VIRTUALSCREEN
	if virt.W <= 0 || virt.H <= 0 {
		virt = telecomando.Virtuale(telMonitorAdesso())
	}
	if virt.W <= 0 || virt.H <= 0 {
		virt = prim
	}
	return prim, virt
}

func telManda(in []telMouse) error {
	if len(in) == 0 {
		return nil
	}
	r, _, _ := telSendInput.Call(uintptr(len(in)), uintptr(unsafe.Pointer(&in[0])), unsafe.Sizeof(in[0]))
	if int(r) != len(in) {
		return errors.New("Windows non ha accettato il tocco (forse c'è una finestra di sicurezza aperta).")
	}
	return nil
}

func telMandaTasti(in []telTasto) error {
	if len(in) == 0 {
		return nil
	}
	for i := range in {
		in[i].tipo = 1 // INPUT_KEYBOARD (con 0 Windows lo prende per un evento del mouse vuoto e non scrive niente)
	}
	r, _, _ := telSendInput.Call(uintptr(len(in)), uintptr(unsafe.Pointer(&in[0])), unsafe.Sizeof(in[0]))
	if int(r) != len(in) {
		return errors.New("Windows non ha accettato il tasto (forse c'è una finestra di sicurezza aperta).")
	}
	return nil
}

// telMuovi porta il mouse nel punto toccato.
func telMuovi(nx, ny float64) error {
	prim, virt := telSchermi()
	ax, ay := telecomando.Assoluto(nx, ny, prim, virt)
	return telManda([]telMouse{{dx: ax, dy: ay, flags: mfMove | mfAssoluto | mfVirtualDesk}})
}

// ---------------------------------------------------------------- 3.3.3 (P17): finestre da amministratore
// Tasso gira da amministratore, quindi i suoi clic e tasti arriverebbero anche a un PowerShell o a un
// Prompt "Amministratore", all'Editor del Registro... Dal telefono no: si usano dal PC.

var (
	telWinFromPt  = user32.NewProc("WindowFromPoint")
	telCursorPos  = user32.NewProc("GetCursorPos")
	telPaginaTelV atomic.Int64 // ultima volta che la pagina Telecomando di Tasso si vedeva (goTelVisibile)
)

// errTelFinTasso (3.3.5): la finestra è di Tasso (Portachiavi aperto, pagina Telecomando, una sua finestrella).
var errTelFinTasso = errors.New("Qui davanti c'è una pagina protetta di Tasso: per sicurezza dal telefono non la comando. Usala dal PC, o passa a un'altra finestra dal PC.")

// telPerche: il motivo giusto per la finestra vietata h.
func telPerche(h uintptr) error {
	for _, k := range []uintptr{2, 3} { // GA_ROOT, GA_ROOTOWNER
		if r, _, _ := telGetAncestor.Call(h, k); r != 0 && telPidDi(r) == windows.GetCurrentProcessId() {
			return errTelFinTasso
		}
	}
	return errTelFinAdmin
}

var errTelFinAdmin = errors.New("Questa finestra è da amministratore: dal telefono non la comando. Usala dal PC.")

// Tipo di elevazione di un token (TokenElevationType): 1 = Default (UAC spento, account Administrator
// integrato, utente normale: un token solo, nessun confine da proteggere), 2 = Full (alzato con la
// richiesta UAC: "Amministratore"), 3 = Limited (il programma normale di un amministratore con UAC).
const (
	telElevDefault = 1
	telElevFull    = 2
)

// telTipoElevazione: il tipo del token tok; 0 se Windows non lo dice.
func telTipoElevazione(tok windows.Token) uint32 {
	var tipo, n uint32
	if windows.GetTokenInformation(tok, windows.TokenElevationType,
		(*byte)(unsafe.Pointer(&tipo)), uint32(unsafe.Sizeof(tipo)), &n) != nil {
		return 0
	}
	return tipo
}

var (
	telMioTipoOnce sync.Once
	telMioTipo     uint32
)

// telTassoSenzaConfine (F1-N1): Tasso ha un token "Default". Succede con il Controllo account utente
// spento o con l'account Administrator integrato: lì Windows segna come "da amministratore" TUTTI i
// programmi (Esplora file, browser, giochi), quindi non c'è nessuna finestra "più alta" da proteggere
// e il blocco fermerebbe ogni clic dal telefono. Allora non si blocca niente.
func telTassoSenzaConfine() bool {
	telMioTipoOnce.Do(func() { telMioTipo = telTipoElevazione(windows.GetCurrentProcessToken()) })
	return telMioTipo == telElevDefault
}

// telProcessoAdmin: il programma pid è stato alzato "da amministratore" con la richiesta UAC (token
// Full). Se Windows non lo dice (processi protetti), nel dubbio sì.
func telProcessoAdmin(pid uint32) bool {
	if pid == 0 {
		return true
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return true
	}
	defer windows.CloseHandle(h)
	var tok windows.Token
	if windows.OpenProcessToken(h, windows.TOKEN_QUERY, &tok) != nil {
		return true
	}
	defer tok.Close()
	switch telTipoElevazione(tok) {
	case telElevFull:
		return true
	case 0:
		return tok.IsElevated() // Windows non dice il tipo: come prima
	}
	return false // Default o Limited: non è una finestra "Amministratore"
}

// telFinestraVietata: la finestra h (o quella che la contiene) non si comanda dal telefono: è di un
// programma da amministratore che non è Tasso, o è una finestra di Tasso che non è la principale. La
// finestra principale sì, ma non mentre il Portachiavi è aperto o si vede la pagina Telecomando (lì si
// staccano i telefoni).
func telFinestraVietata(h uintptr) bool {
	if h == 0 {
		return false // nessuna finestra (desktop vuoto, schermata di blocco): Windows decide da solo
	}

	// V1 (3.3.3, V06-1): delle finestre del processo di Tasso (che gira da amministratore) si comanda
	// solo la finestra principale. La finestra "Scegli file" di Windows, le altre finestre di dialogo e
	// l'isola sono di Tasso: dal telefono un "Apri" o "Esegui" lì partirebbe da amministratore senza
	// richiesta UAC. GA_ROOT (la finestra in cima, non quella che la possiede) dice di chi è davvero.
	if r, _, _ := telGetAncestor.Call(h, 2); r != 0 { // GA_ROOT
		if telPidDi(r) == windows.GetCurrentProcessId() {
			if wv == nil || r != uintptr(wv.Window()) {
				return true
			}
			vista := telPaginaTelV.Load()
			return vaultAperto() || (vista != 0 && time.Since(time.Unix(0, vista)) < 20*time.Second)
		}
	}
	if r, _, _ := telGetAncestor.Call(h, 3); r != 0 { // GA_ROOTOWNER
		h = r
	}
	pid := telPidDi(h)
	if pid == windows.GetCurrentProcessId() {
		return true // una finestra di un altro programma posseduta da Tasso: come sopra, solo da PC
	}
	if telTassoSenzaConfine() {
		return false // UAC spento / account Administrator: nessun confine da proteggere (F1-N1)
	}
	return telProcessoAdmin(pid)
}

// telSottoIlMouse: la finestra sotto il puntatore adesso.
func telSottoIlMouse() uintptr {
	var p struct{ x, y int32 }
	if r, _, _ := telCursorPos.Call(uintptr(unsafe.Pointer(&p))); r == 0 {
		return 0
	}
	h, _, _ := telWinFromPt.Call(uintptr(uint64(uint32(p.x)) | uint64(uint32(p.y))<<32))
	return h
}

// telControllaAdmin (P17): prima di tasti, testo, clic, destro e rotella.
func telControllaAdmin(t telecomando.Tocco) error {
	switch t.Tipo {
	case "testo", "tasto":
		fg, _, _ := telGetFg.Call()
		if telFinestraVietata(fg) {
			return telPerche(fg)
		}
	case "clic", "destro", "rotella":
		fg, _, _ := telGetFg.Call()
		if telFinestraVietata(fg) {
			return telPerche(fg)
		}
		if h := telSottoIlMouse(); telFinestraVietata(h) {
			return telPerche(h)
		}
	}
	return nil
}

var telToccoMu sync.Mutex

// sinDes (3.3.5): SendInput preme i tasti fisici. Con il mouse impostato per mancini in Windows (tasti scambiati)
// il clic normale è il tasto fisico destro.
func sinDes(destro bool) (giu, su uint32) {
	if scambiati, _, _ := dkGetSysMetrics.Call(23); (scambiati != 0) != destro { // SM_SWAPBUTTON
		return mfDesGiu, mfDesSu
	}
	return mfSinGiu, mfSinSu
}

// telTocco: quello che il telefono ha chiesto (già controllato da Tocco.Valida).
func telTocco(t telecomando.Tocco) error {
	// 3.3.5: uno alla volta. Un clic è fatto di più passi (il mouse arriva, pausa, giù, su): un trascinamento
	// arrivato in mezzo spostava il mouse e il clic finiva nel punto sbagliato
	telToccoMu.Lock()
	defer telToccoMu.Unlock()
	// P17: per clic e rotella su un punto, prima il mouse ci arriva (muoverlo non fa niente), poi si
	// guarda la finestra sotto
	if (t.Tipo == "clic" || t.Tipo == "destro" || t.Tipo == "rotella") && !t.Qui {
		if err := telMuovi(t.X, t.Y); err != nil {
			return err
		}
		t.Qui = true
		time.Sleep(12 * time.Millisecond)
	}
	if err := telControllaAdmin(t); err != nil {
		return err
	}
	switch t.Tipo {
	case "muovi":
		return telMuovi(t.X, t.Y)
	case "rel":
		// 3.3.2, touchpad: spostamento relativo, come un touchpad vero (Windows applica la sua velocità)
		return telManda([]telMouse{{dx: int32(t.DX), dy: int32(t.DY), flags: mfMove}})
	case "clic", "destro":
		if !t.Qui {
			if err := telMuovi(t.X, t.Y); err != nil {
				return err
			}
		}
		// una piccola pausa tra "arriva lì" e il clic: i pulsanti dei client (come quello di League
		// of Legends) si accendono al passaggio del mouse e il clic arriva sul pulsante già pronto
		time.Sleep(12 * time.Millisecond)
		giu, su := sinDes(t.Tipo == "destro")
		if err := telManda([]telMouse{{flags: giu}}); err != nil {
			return err
		}
		time.Sleep(25 * time.Millisecond)
		if err := telManda([]telMouse{{flags: su}}); err != nil {
			return err
		}
		// 3.3.3 (T1-N3): doppio clic vero, nello stesso punto e in tempo per Windows
		if t.Tipo == "clic" && t.Due {
			time.Sleep(60 * time.Millisecond)
			if err := telManda([]telMouse{{flags: giu}}); err != nil {
				return err
			}
			time.Sleep(25 * time.Millisecond)
			return telManda([]telMouse{{flags: su}})
		}
		return nil
	case "rotella":
		if !t.Qui {
			if err := telMuovi(t.X, t.Y); err != nil {
				return err
			}
		}
		return telManda([]telMouse{{mouseData: uint32(int32(t.D * 120)), flags: mfRotella}})
	case "testo":
		var in []telTasto
		for _, u := range utf16.Encode([]rune(t.Testo)) {
			if u == '\n' || u == '\r' {
				in = append(in, telTasto{vk: 0x0D}, telTasto{vk: 0x0D, flags: kfSu})
				continue
			}
			in = append(in, telTasto{scan: u, flags: kfUnicode}, telTasto{scan: u, flags: kfUnicode | kfSu})
		}
		return telMandaTasti(in)
	case "tasto":
		if c, ok := telScorciatoie[t.Tasto]; ok {
			return telCombinazione(c)
		}
		return telPremi(telVK[t.Tasto])
	}
	return errors.New("no")
}

// tasti speciali del telefono -> codici dei tasti di Windows (e se sono "estesi")
type telCodice struct {
	vk     uint16
	esteso bool
}

var telVK = map[string]telCodice{
	"invio": {0x0D, false}, "esc": {0x1B, false}, "indietro": {0x08, false}, "tab": {0x09, false},
	"spazio": {0x20, false}, "sinistra": {0x25, true}, "su": {0x26, true}, "destra": {0x27, true},
	"giu": {0x28, true}, "canc": {0x2E, true},
	"volMuto": {0xAD, true}, "volGiu": {0xAE, true}, "volSu": {0xAF, true},
	// 3.3.2, modalità TV: tasti multimediali (vanno al lettore che Windows conosce, senza toccare le finestre)
	"mediaSucc": {0xB0, true}, "mediaPrec": {0xB1, true}, "mediaPlay": {0xB3, true},
	// tasti che usano i siti di film e musica nel browser (Netflix, Prime Video, Disney+, YouTube...)
	"f": {0x46, false}, "j": {0x4A, false}, "l": {0x4C, false},
}

// 3.3.2: scorciatoie del telefono (elenco chiuso): tasti tenuti giù in ordine, poi lasciati al contrario
var telScorciatoie = map[string][]telCodice{
	"alttab":  {{0x12, false}, {0x09, false}}, // Alt+Tab: la finestra di prima
	"start":   {{0x5B, true}},                 // tasto Windows: menu Start
	"copia":   {{0x11, false}, {0x43, false}}, // Ctrl+C
	"incolla": {{0x11, false}, {0x56, false}}, // Ctrl+V
	"annulla": {{0x11, false}, {0x5A, false}}, // Ctrl+Z
}

func telCombinazione(cc []telCodice) error {
	var in []telTasto
	for _, c := range cc {
		f := uint32(0)
		if c.esteso {
			f = kfEsteso
		}
		in = append(in, telTasto{vk: c.vk, flags: f})
	}
	for i := len(cc) - 1; i >= 0; i-- {
		f := uint32(kfSu)
		if cc[i].esteso {
			f |= kfEsteso
		}
		in = append(in, telTasto{vk: cc[i].vk, flags: f})
	}
	return telMandaTasti(in)
}

func telPremi(c telCodice) error {
	if c.vk == 0 {
		return errors.New("no")
	}
	f := uint32(0)
	if c.esteso {
		f = kfEsteso
	}
	return telMandaTasti([]telTasto{{vk: c.vk, flags: f}, {vk: c.vk, flags: f | kfSu}})
}

// ---------------------------------------------------------------- modalità TV (3.3.2)
//
// Play/pausa, precedente e successivo sono tasti multimediali: Windows li manda al lettore che suona
// (Netflix, Spotify, YouTube nel browser...) anche se la sua finestra è dietro. Avanti/indietro di
// 10 secondi, schermo intero ed Esc invece sono tasti normali (frecce, F, Esc) e vanno alla finestra
// davanti: Tasso cerca la finestra che sta suonando (dalla sessione multimediale di Windows, la
// stessa dell'isola "Film e serie") e, se non è già davanti, chiede UNA volta a Windows di portarla
// davanti (SetForegroundWindow, senza trucchi per scavalcare il blocco di Windows). Se Windows non
// lo permette, o davanti c'è un gioco, i tasti non partono: mai frecce o F in un'altra finestra.

var (
	telSetFg       = user32.NewProc("SetForegroundWindow")
	telGetFg       = user32.NewProc("GetForegroundWindow")
	telShowWin     = user32.NewProc("ShowWindow")
	telIsIconic    = user32.NewProc("IsIconic")
	telIsVisible   = user32.NewProc("IsWindowVisible")
	telWinTxtLen   = user32.NewProc("GetWindowTextLengthW")
	telWinTxt      = user32.NewProc("GetWindowTextW")
	telWinPid      = user32.NewProc("GetWindowThreadProcessId")
	telEnumWin     = user32.NewProc("EnumWindows")
	telGetAncestor = user32.NewProc("GetAncestor")

	telFinMu   sync.Mutex
	telFinList []telFinestra
	telFinCB   = windows.NewCallback(func(h, _ uintptr) uintptr {
		if v, _, _ := telIsVisible.Call(h); v == 0 {
			return 1
		}
		n, _, _ := telWinTxtLen.Call(h)
		if n == 0 || n > 500 {
			return 1
		}
		b := make([]uint16, n+1)
		telWinTxt.Call(h, uintptr(unsafe.Pointer(&b[0])), n+1)
		pid := telPidDi(h)
		telFinList = append(telFinList, telFinestra{h: h, pid: pid, exe: strings.ToLower(filepath.Base(processPath(pid))), titolo: windows.UTF16ToString(b)})
		return 1
	})

	// AUMID di Firefox: 16 cifre esadecimali (dipende dalla cartella in cui è installato)
	reAumidFirefox = regexp.MustCompile(`^[0-9A-Fa-f]{16}$`)
)

type telFinestra struct {
	h      uintptr
	pid    uint32
	exe    string
	titolo string
}

func telPidDi(h uintptr) uint32 {
	var pid uint32
	telWinPid.Call(h, uintptr(unsafe.Pointer(&pid)))
	return pid
}

// telFinestre: le finestre visibili con un titolo, dalla più in alto (ordine di EnumWindows).
func telFinestre() []telFinestra {
	telFinMu.Lock()
	defer telFinMu.Unlock()
	telFinList = nil
	telEnumWin.Call(telFinCB, 0)
	l := telFinList
	telFinList = nil
	return l
}

// telExePerApp: i programmi che possono avere la finestra dell'app che suona (AUMID o exe di Windows).
func telExePerApp(app string) []string {
	a := strings.ToLower(app)
	switch {
	case a == "":
		return nil
	case strings.Contains(a, "msedge") || strings.Contains(a, "microsoftedge"):
		return []string{"msedge.exe"}
	case strings.Contains(a, "chrome"):
		return []string{"chrome.exe"}
	case strings.Contains(a, "firefox") || reAumidFirefox.MatchString(app):
		return []string{"firefox.exe"}
	case strings.Contains(a, "opera"):
		return []string{"opera.exe"}
	case strings.Contains(a, "brave"):
		return []string{"brave.exe"}
	case strings.Contains(a, "vivaldi"):
		return []string{"vivaldi.exe"}
	case strings.Contains(a, "spotify"):
		return []string{"spotify.exe"}
	case strings.Contains(a, "vlc"):
		return []string{"vlc.exe"}
	case strings.Contains(a, "!"):
		// app del Microsoft Store (Netflix, Prime Video, Disney+): la finestra è di ApplicationFrameHost
		return []string{"applicationframehost.exe"}
	case strings.HasSuffix(a, ".exe"):
		return []string{filepath.Base(a)}
	}
	return nil
}

// telBrowserOLettore: programmi in cui frecce, F ed Esc fanno quello che serve per un video o un brano.
var telBrowserOLettore = map[string]bool{"chrome.exe": true, "msedge.exe": true, "firefox.exe": true, "opera.exe": true,
	"brave.exe": true, "vivaldi.exe": true, "spotify.exe": true, "vlc.exe": true, "applicationframehost.exe": true}

// telFinestraVideo: la finestra che sta suonando (0 se non si trova) e se è YouTube.
func telFinestraVideo() (uintptr, bool) {
	dkSmMu.Lock()
	m, at := dkSm, dkSmAt
	dkSmMu.Unlock()
	fresco := !at.IsZero() && time.Since(at) < 15*time.Second && m.Titolo != ""
	fin := telFinestre()
	if fresco {
		exe := telExePerApp(m.App)
		titolo := strings.ToLower(strings.TrimSpace(m.Titolo))
		servizio, _ := telecomando.ServizioDa(telecomando.RiconosciServizio(m.App, "", m.Titolo, nil))
		var primo uintptr
		primoYT, quante := false, 0
		for _, f := range fin {
			ok := false
			for _, e := range exe {
				ok = ok || f.exe == e
			}
			if !ok {
				continue
			}
			t := strings.ToLower(f.titolo)
			yt := strings.Contains(t, "youtube")
			// la scheda giusta ha il titolo di quello che suona; per le app dello Store il nome del servizio
			// B-11: il titolo vale da solo solo se è abbastanza lungo e preciso (non "A", "Live", "Home")
			if (telecomando.TitoloBastaPerFinestra(titolo) && strings.Contains(t, titolo)) || (servizio.Nome != "" && strings.Contains(t, strings.ToLower(servizio.Nome))) {
				return f.h, yt
			}
			if f.exe != "applicationframehost.exe" {
				if primo == 0 {
					primo, primoYT = f.h, yt
				}
				quante++
			}
		}
		// 3.3.2 (controllo): senza titolo giusto, una finestra a caso del programma solo se è l'unica
		// (con due finestre di Chrome potrebbe essere quella sbagliata, con un modulo aperto); se no
		// vale solo quella che è già davanti (qui sotto)
		if primo != 0 && quante == 1 {
			return primo, primoYT
		}
	}
	fg, _, _ := telGetFg.Call()
	// 3.3.2: Netflix (Prime Video...) nel browser senza sessione multimediale, o con una sessione del
	// browser senza il titolo giusto: la finestra col nome del servizio nel titolo, come per l'isola
	// (dock/film.go). Quella davanti; se no l'unica visibile e non ridotta a icona. Mai mentre un
	// altro lettore (Spotify...) suona.
	if !fresco || m.Stato != "Playing" || dock.FamigliaBrowser(m.App) != "" {
		if h := telFinestraFilm(fin, fg); h != 0 {
			return h, false
		}
	}
	// niente sessione di Windows: va bene la finestra davanti, se è un browser o un lettore.
	// 3.3.3 (T1-N5): ma se un altro lettore sta suonando (Spotify nascosto...), la finestra davanti vale
	// solo se è proprio di quel lettore: mai frecce, F o Esc in un browser che non c'entra
	altro := fresco && m.Stato == "Playing" && dock.FamigliaBrowser(m.App) == ""
	var suoi []string
	if altro {
		suoi = telExePerApp(m.App)
	}
	for _, f := range fin {
		if f.h == fg && telBrowserOLettore[f.exe] {
			if altro {
				mio := false
				for _, e := range suoi {
					mio = mio || e == f.exe
				}
				if !mio {
					break
				}
			}
			// 3.3.2 (controllo): ApplicationFrameHost ospita tutte le app dello Store (Impostazioni,
			// Calcolatrice...): vale solo se la finestra è di uno dei servizi (Netflix, Prime Video...)
			if f.exe == "applicationframehost.exe" && !telTitoloServizio(f.titolo) {
				break
			}
			return f.h, strings.Contains(strings.ToLower(f.titolo), "youtube")
		}
	}
	return 0, false
}

// telFinestraFilm (3.3.2): la finestra di un servizio di film (titolo "Stranger Things | Netflix -
// Google Chrome", app dello Store "Netflix"): quella davanti, se no l'unica visibile, non ridotta a
// icona e non nascosta da Windows. 0 se non c'è o se ce ne sono due (potrebbe essere quella sbagliata).
func telFinestraFilm(fin []telFinestra, fg uintptr) uintptr {
	var una uintptr
	quante := 0
	for _, f := range fin {
		if s, _ := dock.FilmDaFinestra(f.exe, f.titolo); s == "" {
			continue
		}
		var cloaked uint32
		if r, _, _ := vtpDwmAttr.Call(f.h, 14, uintptr(unsafe.Pointer(&cloaked)), 4); r == 0 && cloaked != 0 {
			continue // app dello Store chiusa o su un altro desktop
		}
		if f.h == fg {
			return f.h
		}
		if ic, _, _ := telIsIconic.Call(f.h); ic != 0 {
			continue
		}
		if una == 0 {
			una = f.h
		}
		quante++
	}
	if quante == 1 {
		return una
	}
	return 0
}

// telDavanti: la finestra h è davanti (o una finestra sua, come un pannello che le appartiene).
// 3.3.2 (controllo): un'altra finestra dello stesso programma vale solo per i lettori con una
// finestra sola (Spotify, VLC a schermo intero). Per i browser (un'altra finestra di Chrome con un
// modulo aperto) e per le app dello Store (tutte dentro ApplicationFrameHost: Impostazioni,
// Calcolatrice...) deve essere proprio quella finestra: mai frecce o F in un'altra.
func telDavanti(h uintptr) bool {
	fg, _, _ := telGetFg.Call()
	if fg == 0 || h == 0 {
		return false
	}
	if fg == h {
		return true
	}
	if r, _, _ := telGetAncestor.Call(fg, 3); r == h { // GA_ROOTOWNER
		return true
	}
	if telPidDi(fg) != telPidDi(h) {
		return false
	}
	switch strings.ToLower(filepath.Base(processPath(telPidDi(h)))) {
	case "spotify.exe", "vlc.exe":
		return true
	}
	return false
}

// telPortaDavanti: chiede a Windows, una volta, di portare davanti la finestra del video.
func telPortaDavanti(h uintptr) error {
	if telDavanti(h) {
		return nil
	}
	if gameInFront() {
		return errors.New("C'è un gioco davanti: Tasso non sposta le finestre. Usa Play/Pausa, oppure metti davanti il video sul PC.")
	}
	if ic, _, _ := telIsIconic.Call(h); ic != 0 {
		telShowWin.Call(h, 9) // SW_RESTORE: ridotta a icona i tasti non arriverebbero
	}
	telSetFg.Call(h)
	for i := 0; i < 6 && !telDavanti(h); i++ {
		time.Sleep(25 * time.Millisecond)
	}
	if !telDavanti(h) {
		return errors.New("Windows non ha portato davanti la finestra del video: toccala una volta sul PC (anche dallo schermo dal vivo) e riprova.")
	}
	time.Sleep(60 * time.Millisecond) // la finestra appena arrivata davanti prende i tasti
	return nil
}

// telTV: un pulsante della modalità TV (nome già controllato con telecomando.AzioniTV).
func telTV(nome string) error {
	switch nome {
	case "tvPlay":
		return telPremi(telVK["mediaPlay"])
	case "tvSucc":
		return telPremi(telVK["mediaSucc"])
	case "tvPrec":
		return telPremi(telVK["mediaPrec"])
	case "tvIndietro", "tvAvanti", "tvPieno", "tvEsc":
	default:
		return errors.New("no")
	}
	h, yt := telFinestraVideo()
	if h == 0 {
		return errors.New("Non trovo la finestra del video sul PC. Avvia il video (o aprilo con i pulsanti qui sotto) e riprova.")
	}
	if err := telPortaDavanti(h); err != nil {
		return err
	}
	// 3.3.2 (controllo): ancora davanti proprio adesso (nel frattempo può essere partito un gioco)
	if !telDavanti(h) || gameInFront() {
		return errors.New("Windows non ha portato davanti la finestra del video: toccala una volta sul PC (anche dallo schermo dal vivo) e riprova.")
	}
	tasto := map[string]string{"tvIndietro": "sinistra", "tvAvanti": "destra", "tvPieno": "f", "tvEsc": "esc"}[nome]
	if yt && (nome == "tvIndietro" || nome == "tvAvanti") {
		// su YouTube le frecce vanno di 5 secondi: J e L di 10
		tasto = map[string]string{"tvIndietro": "j", "tvAvanti": "l"}[nome]
	}
	return telPremi(telVK[tasto])
}

// telTitoloServizio: nel titolo della finestra c'è il nome di uno dei servizi della modalità TV.
func telTitoloServizio(titolo string) bool {
	t := strings.ToLower(titolo)
	for _, sv := range telecomando.Servizi {
		if strings.Contains(t, strings.ToLower(sv.Nome)) {
			return true
		}
	}
	return false
}
