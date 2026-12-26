package main

// BOOST (3.1): un solo pulsante che prepara il PC per giocare, misura gli FPS veri e rimette
// tutto com'era. Usa regolazioni che il Tasso sapeva già fare e le mette insieme. Non tocca i file
// del gioco né la sua memoria.
//
// Onestà (dopo la revisione con 4 revisori + scettico):
//   - Le regolazioni di Windows di solito danno da 0 al 10% di FPS in più; aiutano soprattutto sui
//     PC con tanti programmi aperti e sui portatili. I salti enormi delle pubblicità (92 -> 218)
//     vengono quasi sempre da grafica diversa, DLSS/FSR o generazione di fotogrammi.
//   - Le ottimizzazioni in finestra valgono dal prossimo avvio del gioco
//     (la priorità a volte dal riavvio del PC): per questo il Boost le lascia accese finché non premi
//     "Rimetti com'era", invece di accenderle e spegnerle a ogni partita.
//   - Niente svuotamento della memoria in standby durante il gioco: toglierebbe al gioco i suoi file
//     già in memoria e farebbe più scatti, non meno.
//   - La misura FPS usa PresentMon di Intel (gratuito, licenza MIT, firmato da Intel): legge gli
//     eventi di Windows sui fotogrammi, come i contatori FPS, senza entrare nel gioco. Il confronto
//     prima/dopo dice "simile" quando la differenza è nella variazione normale.
//
// Boost automatico ("capacità di adattamento"): la modalità giusta per QUEL gioco la mette la
// modalità gioco automatica (Gaming, FPS, Potenza per ogni gioco, Regola con Tasso), che il Boost
// automatico accende. In più a ogni partita il Boost chiude i programmi di sincronizzazione e chat in
// background e li riapre un minuto dopo la fine. Con programmi normali non fa niente.

import (
	"bufio"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"tasso/boostpiu"
	"tasso/modipc"
	"tasso/ottimizza"
)

//go:embed strumenti/PresentMon.exe
var presentMonExe []byte

// SHA-256 di PresentMon 2.4.1 x64 (release ufficiale Intel su GitHub).
const presentMonSHA = "d74183e7ae630f72cd3690be0373ecbfdc6cbb86578148aab8fa2a7166068f34"

// boostInChiamata (P27): i programmi (nome .exe in minuscolo) che usano adesso il microfono o la
// webcam, secondo Windows (inUsoTutti, dock_funzioni.go).
func boostInChiamata() map[string]bool {
	out := map[string]bool{}
	for _, cosa := range []string{"microphone", "webcam"} {
		for _, v := range inUsoTutti(cosa) {
			if n := strings.ToLower(nomeProgramma(v.Nome)); n != "" {
				out[n+".exe"] = true
			}
		}
	}
	return out
}

// Comandi gaming del Boost (accesi solo se erano spenti, rispenti con "Rimetti com'era").
// Niente pianificazione GPU (vuole il riavvio e su alcuni PC peggiora). Niente "Priorità ai giochi"
// (mmcss) e "Rete più reattiva" (nagle): ritirati da tutto Tasso (non documentati da Microsoft,
// comandiRitirati in gamingcmd.go). Il Boost li sa ancora spegnere se li aveva accesi una versione
// di prima (boostCmdsDaRimettere).
var boostCmds = []string{"gamedvr", "winopt"}

// boostCmdsDaRimettere: anche i comandi che il Boost accendeva nelle versioni di prima, così un
// boost.json scritto prima dell'aggiornamento si rimette comunque com'era.
var boostCmdsDaRimettere = []string{"gamedvr", "mmcss", "nagle", "winopt"}

// Programmi che il Boost chiude, solo se sono in background (senza finestra) e non sono app dello
// Store: sincronizzazione e chat. Mai Office, Outlook, Acrobat o programmi con lavoro non salvato.
var boostClosable = map[string]bool{
	"onedrive.exe": true, "dropbox.exe": true, "googledrivefs.exe": true, "icloudservices.exe": true,
	"iclouddrive.exe": true, "teams.exe": true, "zoom.exe": true, "skype.exe": true,
}

type fpsResult struct {
	Game      string  `json:"game"`
	When      string  `json:"when"`
	Boost     bool    `json:"boost"`
	Seconds   float64 `json:"seconds"`
	Frames    int     `json:"frames"`
	Avg       float64 `json:"avg"`       // FPS medi
	Low1      float64 `json:"low1"`      // 1% low: media del centesimo di fotogrammi più lenti
	Stutter   int     `json:"stutter"`   // scatti: fotogrammi lunghi più del doppio del normale
	StutterPM float64 `json:"stutterPm"` // scatti al minuto (per confrontare misure di durata diversa)
	GpuBusy   float64 `json:"gpuBusy"`   // % del tempo di ogni fotogramma in cui la scheda video lavora (alto = limite della scheda video)
	CpuTemp   float64 `json:"cpuTemp,omitempty"`
	GpuTemp   float64 `json:"gpuTemp,omitempty"`
	Throttle  bool    `json:"throttle,omitempty"` // la scheda video NVIDIA ha rallentato per il caldo
	Hz        int     `json:"hz,omitempty"`       // frequenza dello schermo durante la misura
	Spread    float64 `json:"spread,omitempty"`   // differenza % tra fotogrammi veloci e lenti (bassa = FPS fermi su un limite)
	VramPct   float64 `json:"vramPct,omitempty"`  // memoria della scheda video usata (%)
	pid       string
	path      string
}

type boostState struct {
	On         bool                    `json:"on"`                   // Boost acceso a mano
	Auto       bool                    `json:"auto"`                 // Boost automatico acceso
	Cmds       []string                `json:"cmds"`                 // comandi accesi dal Boost (da rispegnere)
	PrevMode   string                  `json:"prevMode"`             // modalità da rimettere ("" = non l'ha cambiata il Boost)
	PrevSempre bool                    `json:"prevSempre,omitempty"` // la modalità Gaming si è accesa a metà: rimettere PrevMode anche se non risulta Gaming
	PrevAG     *bool                   `json:"prevAutoGame,omitempty"`
	GpuPrev    map[string]string       `json:"gpuPrev,omitempty"`  // gioco -> scelta della scheda video di prima ("0" = nessuna)
	Mouse      *[3]int32               `json:"mouse,omitempty"`    // accelerazione del mouse di prima (solo se l'ha tolta il Boost)
	MouseReg   string                  `json:"mouseReg,omitempty"` // MouseSpeed salvato in Windows quando il Boost l'ha tolta
	Closed     []string                `json:"closed,omitempty"`   // programmi chiusi da riaprire (anche se Tasso si riavvia)
	History    map[string][]*fpsResult `json:"history,omitempty"`  // per gioco, ultime misure
	Piu        *boostpiu.Stato         `json:"piu,omitempty"`      // 3.3.2: priorità e servizi cambiati dal Boost (boost_piu.go)
	// 3.3.3 (P91, MAI MENO FPS): giochi per cui il Test Boost ha detto che con il Boost va peggio
	// (nome del gioco in minuscolo -> data). Con questi giochi il Boost non si accende e, se è acceso,
	// si spegne quando il gioco si apre. Si toglie rifacendo il Test Boost.
	NoBoost map[string]string `json:"noBoost,omitempty"`
}

var (
	pMessageBeep    = user32.NewProc("MessageBeep")
	pForegroundWin  = user32.NewProc("GetForegroundWindow")
	pGetPowerStatus = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetSystemPowerStatus")

	bMu     sync.Mutex // protegge bState, bClosed, bSkip, bGame
	bState  *boostState
	bOpMu   sync.Mutex         // un'accensione/spegnimento alla volta, dall'inizio alla fine
	bSess   *boostpiu.Sessione // giro 9: cosa ha fatto DAVVERO il Boost acceso adesso (riepilogo); nil = spento
	fpsMu   sync.Mutex         // una misura alla volta
	bWatch  sync.Once
	bClosed []string  // programmi chiusi da riaprire (copia in boost.json, solo nomi ammessi in boostClosable)
	bSkip   string    // gioco per cui hai premuto "Rimetti com'era": niente Boost automatico finché resta aperto
	bGame   string    // gioco della partita col Boost automatico in corso
	bOnAt   time.Time // quando è stato acceso a mano il Boost (per lo spegnimento automatico)
	// bAutoFlag: copia di bState.Auto che si legge senza bMu (serve dentro updateSettings).
	bAutoFlag atomic.Bool
)

func boostFile() string { return filepath.Join(appDir, "boost.json") }

// boostSpegniDopo: il Boost acceso a mano si spegne da solo ("Rimetti com'era") dopo questo tempo
// di fila senza giochi aperti. È l'unico punto dove si sceglie: i testi della finestra lo leggono da
// boostInfo ("offMin").
const boostSpegniDopo = 30 * time.Minute // Sergio 13/12: 30 minuti (prima 15)

// boostDaSpegnere decide se il Boost acceso a mano va spento da solo. Il conteggio parte
// dall'accensione (accesoAlle) e si azzera ogni volta che c'è un gioco aperto (ultimoGioco = l'ultima
// volta che ne ho visto uno). Mai durante una pulizia o un aggiornamento (occupato): aspetta la fine.
func boostDaSpegnere(acceso, giocoAperto, occupato bool, accesoAlle, ultimoGioco, adesso time.Time) bool {
	if !acceso || giocoAperto || occupato {
		return false
	}
	da := accesoAlle
	if ultimoGioco.After(da) {
		da = ultimoGioco
	}
	return !da.IsZero() && adesso.Sub(da) >= boostSpegniDopo
}

// boostSpentoTesto: l'avviso quando il Boost si spegne da solo.
func boostSpentoTesto() string {
	return "Boost spento da solo: nessun gioco aperto da " + strconv.Itoa(int(boostSpegniDopo/time.Minute)) + " minuti. Il PC è tornato com'era."
}

// boostSpentoTestoGPU (S02, 3.3.3): spento da solo, ma la scheda video scelta con "Sistemalo" resta
// (boostOffOpt con explicit=false): "Il PC è tornato com'era" sarebbe falso.
func boostSpentoTestoGPU() string {
	return "Boost spento da solo: nessun gioco aperto da " + strconv.Itoa(int(boostSpegniDopo/time.Minute)) + " minuti. Il resto è tornato com'era; la scheda video scelta con \"Sistemalo\" resta: si rimette con \"Rimetti com'era\"."
}

// boostSpentoTestoBreve (S02, 3.3.3): spento da solo, ma qualcosa non è tornato (lo dice il messaggio dopo).
func boostSpentoTestoBreve() string {
	return "Boost spento da solo: nessun gioco aperto da " + strconv.Itoa(int(boostSpegniDopo/time.Minute)) + " minuti."
}

// boostMsgGPUResta: il messaggio di boostOffOpt quando resta solo la scheda video scelta per i giochi.
const boostMsgGPUResta = "Il resto è com'era prima del Boost. La scheda video scelta per i giochi la rimette \"Rimetti com'era\"."

// senzaExe (3.3.4): il nome di un programma senza ".exe" in fondo, scritto in qualunque modo (".EXE",
// ".Exe"): Windows non distingue, e i giochi vecchi hanno spesso l'estensione maiuscola. Una funzione
// sola per tutti, così lo stesso gioco ha lo stesso nome dappertutto.
func senzaExe(nome string) string {
	if n := len(nome) - 4; n >= 0 && strings.EqualFold(nome[n:], ".exe") {
		return nome[:n]
	}
	return nome
}

// boostGiocoNuovo (3.3.4): con il Boost acceso a mano, il gioco aperto adesso è "nuovo" per il giro
// (chiudo i programmi in background, tolgo l'accelerazione del mouse)? Mai durante il Test Boost:
// lì il Boost lo accende e lo spegne il test, che il mouse non lo tocca fino alla fine
// (boostOnProva); il giro lo vede come nuovo appena il test è finito.
func boostGiocoNuovo(cur, manGame string, test bool) bool {
	return cur != "" && !test && !strings.EqualFold(cur, manGame)
}

// nomeGiocoSicuro: come safeName, ma per un gioco aperto con il nome tutto in caratteri non latini
// (cinese, giapponese, cirillico) dà "gioco" invece di "": il gioco conta comunque come aperto.
func nomeGiocoSicuro(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	n := safeName(s)
	base := strings.TrimSpace(strings.TrimSuffix(strings.ToLower(n), ".exe"))
	if strings.Trim(base, " .-_") == "" { // rimasta solo l'estensione o la punteggiatura
		return "gioco"
	}
	return n
}

// safeName: i nomi dei giochi arrivano da fuori (nome del programma): tengo solo caratteri semplici.
func safeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if b.Len() >= 60 {
			break
		}
		if r == ' ' || r == '.' || r == '-' || r == '_' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// loadBoost legge lo stato salvato. boost.json si può modificare senza essere amministratore:
// tengo solo valori ammessi. Chiamare con bMu preso.
func loadBoost() *boostState {
	if bState != nil && boostOccupato.Load() && time.Since(boostRiletto) > 3*time.Second { // 3.3.5: era occupato all'avvio
		boostRiletto = time.Now()
		if _, err := leggiFileApp(boostFile()); err == nil {
			boostSolaLettura.Store(false)
			bState = nil // quello vero, adesso che si legge
		}
	}
	if bState != nil {
		return bState
	}
	boostSegnaScrittoAllAvvio() // P12: prima di ogni saveBoost di questo avvio
	raw := leggiBoostGrezzo(boostFile())
	s := &boostState{On: raw.On, Auto: raw.Auto, PrevAG: raw.PrevAG, History: map[string][]*fpsResult{}}
	s.Piu = boostpiu.Pulisci(raw.Piu) // solo valori ammessi (boost.json si modifica senza permessi)
	for _, c := range raw.Cmds {
		if hasStr(boostCmdsDaRimettere, c) && !hasStr(s.Cmds, c) {
			s.Cmds = append(s.Cmds, c)
		}
	}
	for k, v := range raw.GpuPrev {
		if strings.HasSuffix(strings.ToLower(k), ".exe") && len(k) < 400 && len(v) < 300 && (v == "0" || strings.HasPrefix(v, "1")) {
			if s.GpuPrev == nil {
				s.GpuPrev = map[string]string{}
			}
			s.GpuPrev[k] = v
		}
	}
	if _, ok := modeScripts[raw.PrevMode]; ok || raw.PrevMode == "originale" {
		s.PrevMode = raw.PrevMode
		s.PrevSempre = raw.PrevSempre
	}
	// Mouse di prima: se il Tasso si è chiuso a metà partita, all'avvio lo rimetto com'era.
	if m := raw.Mouse; m != nil && m[0] >= 0 && m[0] <= 99 && m[1] >= 0 && m[1] <= 99 && m[2] >= 0 && m[2] <= 2 {
		v := *m
		s.Mouse = &v
		s.MouseReg = raw.MouseReg
	}
	// Programmi chiusi dal Boost: tengo solo percorsi completi di programmi dell'elenco boostClosable
	// (vengono riaperti come utente normale tramite Esplora file).
	for _, p := range raw.Closed {
		if len(p) < 400 && filepath.IsAbs(p) && boostClosable[strings.ToLower(filepath.Base(p))] && !hasStr(s.Closed, p) && len(s.Closed) < len(boostClosable) {
			s.Closed = append(s.Closed, p)
		}
	}
	if len(bClosed) == 0 {
		bClosed = append([]string(nil), s.Closed...)
	}
	for k, v := range raw.NoBoost { // P91: solo nomi di gioco puliti e date corte
		k = senzaExe(k) // fino alla 3.3.3 un gioco "NOME.EXE" era salvato con l'estensione
		if k != "" && k == strings.ToLower(safeName(k)) && len(v) < 40 && len(s.NoBoost) < maxNoBoost {
			if s.NoBoost == nil {
				s.NoBoost = map[string]string{}
			}
			s.NoBoost[k] = safeName(v)
		}
	}
	for k, v := range raw.History {
		k = senzaExe(k)
		if k == "" || k != strings.ToLower(safeName(k)) || len(v) > 10 {
			continue
		}
		for _, r := range v {
			if r != nil {
				r.Game = safeName(r.Game)
				s.History[k] = append(s.History[k], r)
			}
		}
	}
	bState = s
	bAutoFlag.Store(s.Auto)
	return s
}

// P12 (3.3.3): quando è stato scritto boost.json l'ultima volta PRIMA che questo Tasso lo toccasse.
// Si legge una volta sola, alla prima lettura di boost.json (loadBoost), cioè prima di ogni saveBoost.
var (
	boostScrittoOnce sync.Once
	boostScritto     time.Time
)

func boostSegnaScrittoAllAvvio() {
	boostScrittoOnce.Do(func() {
		if fi, err := os.Stat(boostFile()); err == nil {
			boostScritto = fi.ModTime()
		}
	})
}

// boostDaPrimaDellAccesso (pura): boost.json è stato scritto l'ultima volta prima che il PC si
// accendesse o prima che tu entrassi in Windows. Con il Boost acceso vuol dire che il PC si è spento
// (o sei uscito da Windows) con il Boost ancora acceso: va rimesso tutto com'era. L'ora dell'accesso
// serve con l'Avvio rapido di Windows, dove l'ora di accensione del PC non cambia allo spegnimento.
func boostDaPrimaDellAccesso(scritto, accensionePC, accesso time.Time) bool {
	if scritto.IsZero() {
		return false
	}
	return (!accensionePC.IsZero() && accensionePC.After(scritto)) || (!accesso.IsZero() && accesso.After(scritto))
}

// oraAccessoDaWTSINFO (pura): l'ora in cui sei entrato in Windows, dai byte di WTSINFOW (x64).
// Struttura: 8 numeri da 4 byte (32), WinStationName 32 WCHAR, Domain 17, UserName 21 (140 byte),
// riempimento fino a 176, poi ConnectTime, DisconnectTime, LastInputTime, LogonTime (200),
// CurrentTime (208), in FILETIME. Per sicurezza CurrentTime deve essere vicino all'ora di adesso
// (struttura letta giusta), se no niente.
func oraAccessoDaWTSINFO(b []byte, adesso time.Time) time.Time {
	if len(b) < 216 {
		return time.Time{}
	}
	ft := func(o int) time.Time {
		var v uint64
		for i := 7; i >= 0; i-- {
			v = v<<8 | uint64(b[o+i])
		}
		if v == 0 {
			return time.Time{}
		}
		const dal1601al1970 = 116444736000000000 // in unità da 100 ns
		if v < dal1601al1970 {
			return time.Time{}
		}
		return time.Unix(0, int64(v-dal1601al1970)*100)
	}
	cur, logon := ft(208), ft(200)
	if cur.IsZero() || logon.IsZero() || logon.After(cur) {
		return time.Time{}
	}
	if d := adesso.Sub(cur); d > 24*time.Hour || d < -24*time.Hour {
		return time.Time{}
	}
	return logon
}

// sessioneDavanti (3.3.5): questo account è quello che si vede sullo schermo. Con "Cambia utente" il PC lo sta
// usando un altro account: la pulizia programmata aspetta, come con un gioco. Se Windows non lo dice: sì.
func sessioneDavanti() bool {
	if pWTSQuerySession.Find() != nil {
		return true
	}
	const wtsConnectState = 8
	var buf *byte
	var n uint32
	r, _, _ := pWTSQuerySession.Call(0, uintptr(0xFFFFFFFF), wtsConnectState, uintptr(unsafe.Pointer(&buf)), uintptr(unsafe.Pointer(&n)))
	if r == 0 || buf == nil {
		return true
	}
	defer pWTSFreeMemory.Call(uintptr(unsafe.Pointer(buf)))
	if n < 4 || *(*uint32)(unsafe.Pointer(buf)) == windows.WTSActive {
		return true
	}
	return !altraSessioneAttiva()
}

// altraSessioneAttiva: qualcun altro sta usando il PC. Con il Desktop remoto scollegato questa sessione non è
// davanti, ma il PC è libero.
func altraSessioneAttiva() bool {
	var info *windows.WTS_SESSION_INFO
	var n uint32
	if windows.WTSEnumerateSessions(0, 0, 1, &info, &n) != nil || info == nil {
		return true // non si sa: per prudenza si aspetta, come prima
	}
	defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(info)))
	for _, s := range unsafe.Slice(info, n) {
		if s.State == windows.WTSActive {
			return true
		}
	}
	return false
}

// oraAccessoWindows: quando sei entrato in Windows in questa sessione (zero se non si sa).
func oraAccessoWindows() time.Time {
	if pWTSQuerySession.Find() != nil {
		return time.Time{}
	}
	const wtsSessionInfo = 24
	var buf *byte
	var n uint32
	r, _, _ := pWTSQuerySession.Call(0, uintptr(0xFFFFFFFF), wtsSessionInfo, uintptr(unsafe.Pointer(&buf)), uintptr(unsafe.Pointer(&n)))
	if r == 0 || buf == nil {
		return time.Time{}
	}
	defer pWTSFreeMemory.Call(uintptr(unsafe.Pointer(buf)))
	if n < 216 {
		return time.Time{}
	}
	return oraAccessoDaWTSINFO(unsafe.Slice(buf, 216), time.Now())
}

// maxNoBoost: quanti giochi "senza Boost" (P91) si ricordano al massimo.
const maxNoBoost = 100

// boostNoGioco (P91): con questo gioco il Test Boost ha detto che il Boost fa andare peggio.
func boostNoGioco(gioco string) bool {
	k := strings.ToLower(safeName(gioco))
	if k == "" {
		return false
	}
	bMu.Lock()
	defer bMu.Unlock()
	_, no := loadBoost().NoBoost[k]
	return no
}

// boostSegnaNoGioco (P91): ricorda (no=true) o dimentica (no=false) che con questo gioco il Boost va peggio.
func boostSegnaNoGioco(gioco string, no bool) {
	k := strings.ToLower(safeName(gioco))
	if k == "" {
		return
	}
	bMu.Lock()
	defer bMu.Unlock()
	s := loadBoost()
	_, ce := s.NoBoost[k]
	switch {
	case no && !ce && len(s.NoBoost) < maxNoBoost:
		if s.NoBoost == nil {
			s.NoBoost = map[string]string{}
		}
		s.NoBoost[k] = time.Now().Format("2006-01-02")
		saveBoost()
	case !no && ce:
		delete(s.NoBoost, k)
		saveBoost()
	}
}

// boostNoGiocoTesto (P91): la frase quando il Boost non si accende (o si spegne) per un gioco.
func boostNoGiocoTesto(gioco string) string {
	return "Con " + gioco + " il Boost non aiuta (lo ha detto il Test Boost): lo lascio spento. Se vuoi riprovare, rifai il Test Boost."
}

// boostSolaLettura: boost.json cera ma non si è potuto controllare: non lo sovrascrivo.
var boostSolaLettura atomic.Bool

// boostOccupato (3.3.5): sola lettura solo perché il file era occupato: alla prossima loadBoost si riprova.
var boostOccupato atomic.Bool

// boostRiletto: ultima prova di rileggere un boost.json occupato (con bMu preso).
var boostRiletto time.Time

// boostPausaLettura: quanto aspettare fra una prova e l'altra con boost.json occupato.
var boostPausaLettura = 200 * time.Millisecond

// saveBoost scrive boost.json. P11 (3.3.3, E5-2): false = non si è scritto (disco pieno, file che non
// si è potuto controllare): chi sta per cambiare Windows si ferma prima.
func saveBoost() bool {
	if bState == nil || boostSolaLettura.Load() {
		return false
	}
	bAutoFlag.Store(bState.Auto)
	b, err := json.MarshalIndent(bState, "", "  ")
	if err != nil {
		return false
	}
	return scriviBoostSicuro(boostFile(), b) == nil
}

// scriviBoostSicuro: boost.json dice cosa rimettere dopo il Boost, quindi non deve mai restare a metà
// (PC spento mentre scrive). Scrivo in un file a parte, sposto quello vecchio in boost.json.bak e poi
// metto il nuovo al suo posto: in ogni momento c'è almeno un file intero.
// F20-6: Tasso è amministratore e la cartella è dell'utente: niente collegamenti o giunzioni nel
// percorso (controllaPercorsoApp, sicuro_scrittura.go) e il file a parte si crea sempre nuovo
// (O_EXCL: un collegamento messo al suo posto non si segue, si toglie prima).
func scriviBoostSicuro(path string, b []byte) error {
	if err := controllaPercorsoApp(path); err != nil {
		return err
	}
	tmp := path + ".tmp"
	_ = togliFileApp(tmp)              // un resto (o un collegamento): togliFileApp toglie il collegamento, non quello a cui porta
	f, err := creaNuovoApp(tmp, 0o644) // dalla radice di appDir (file_sicuro.go)
	if err != nil {
		return err
	}
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = togliFileApp(tmp)
		return err
	}
	if _, err := os.Lstat(path); err == nil {
		_ = togliFileApp(path + ".bak")
		_ = rinominaApp(path, path+".bak")
	}
	if err := rinominaApp(tmp, path); err != nil {
		// il file vero è già diventato .bak: se non c'è più, rimetto la versione di prima (mai senza file)
		if _, e := os.Lstat(path); os.IsNotExist(e) {
			_ = rinominaApp(path+".bak", path)
		}
		return err
	}
	return nil
}

// leggiBoostGrezzo: boost.json così com'è; se manca o è rovinato uso la copia di prima (boost.json.bak).
// Un file rovinato lo tengo da parte (boost.json.rotto) invece di ripartire da zero in silenzio.
func leggiBoostGrezzo(path string) *boostState {
	boostOccupato.Store(false)
	for i, p := range []string{path, path + ".bak"} {
		b, err := leggiFileApp(p)
		for n := 0; n < 3 && errors.Is(err, errNonVerificato); n++ {
			time.Sleep(300 * time.Millisecond)
			b, err = leggiFileApp(p)
		}
		if errors.Is(err, errNonVerificato) {
			// non so se è un collegamento: non lo uso, ma non lo sovrascrivo nemmeno (dentro c'è
			// cosa rimettere dopo il Boost)
			boostSolaLettura.Store(true)
			return &boostState{}
		}
		// 3.3.5: il file c'è ma per ora non si apre (antivirus, backup): aspetto, e se non si libera non uso la
		// copia di prima (è più vecchia: direbbe "Boost spento") e non ci scrivo sopra; loadBoost lo rilegge
		for n := 0; i == 0 && n < 10 && err != nil && !os.IsNotExist(err) && !errors.Is(err, errPercorsoLink); n++ {
			time.Sleep(boostPausaLettura)
			b, err = leggiFileApp(p)
		}
		if i == 0 && err != nil && !os.IsNotExist(err) && !errors.Is(err, errPercorsoLink) {
			boostSolaLettura.Store(true)
			boostOccupato.Store(true)
			return &boostState{}
		}
		if err != nil {
			continue
		}
		raw := &boostState{}
		if json.Unmarshal(b, raw) == nil {
			return raw
		}
		if i == 0 && controllaPercorsoApp(path) == nil {
			_ = togliFileApp(path + ".rotto")
			_ = rinominaApp(path, path+".rotto")
		}
	}
	return &boostState{}
}

func boostInfo() map[string]interface{} {
	bMu.Lock()
	defer bMu.Unlock()
	s := loadBoost()
	// pending: è rimasto qualcosa da rimettere (regolazioni di Windows, modalità, scheda video, mouse,
	// programmi chiusi), anche con il Boost spento: "Rimetti com'era" serve ancora.
	pending := len(s.Cmds) > 0 || s.PrevMode != "" || len(s.GpuPrev) > 0 || s.Mouse != nil || len(bClosed) > 0 || boostPiuDaRimettere(s)
	out := map[string]interface{}{"on": s.On, "auto": s.Auto, "game": bGame, "battery": onBattery(), "gpuFix": len(s.GpuPrev) > 0, "pending": pending, "offMin": int(boostSpegniDopo / time.Minute)}
	if r := boostRiepilogo(); r != nil {
		out["sess"] = r
	}
	if len(s.NoBoost) > 0 { // F3-3: i giochi "senza Boost" (P91), così Massima + GIOCA non accende il Boost per niente
		no := make([]string, 0, len(s.NoBoost))
		for k := range s.NoBoost {
			no = append(no, k)
		}
		out["noBoost"] = no
	}
	return out
}

// boostSessione (giro 9): aggiunge al riepilogo della sessione quello che il Boost ha appena fatto
// davvero. Senza Boost acceso (bSess nil) non fa niente. Chiamare SENZA bMu.
func boostSessione(f func(*boostpiu.Sessione)) {
	bMu.Lock()
	defer bMu.Unlock()
	if bSess != nil {
		f(bSess)
	}
}

// boostRiepilogo (giro 9): il riepilogo per la finestra e l'isola: le azioni vere della sessione
// (la finestra scrive le righe tradotte), le righe in italiano (boostpiu.Righe) e da quanti minuti è
// acceso. nil se il Boost è spento. Chiamare con bMu preso.
func boostRiepilogo() map[string]interface{} {
	if bSess == nil {
		return nil
	}
	c := *bSess
	c.Rallentati = append([]string(nil), bSess.Rallentati...)
	c.Chiusi = append([]string(nil), bSess.Chiusi...)
	c.Regolazioni = append([]string(nil), bSess.Regolazioni...)
	return map[string]interface{}{"azioni": c, "righe": boostpiu.Righe(c), "min": boostpiu.AttivoDa(c.Da, time.Now().Unix())}
}

// boostCambiAttivi: cosa il Boost ha cambiato davvero adesso (letto da boost.json), con frasi corte
// in italiano che l'isola traduce. Vuota se il Boost non ha cambiato niente. I programmi chiusi
// li conta boostChiusi.
func boostCambiAttivi() []string {
	// 3.3.3: "Modalità Gaming accesa" solo se è ancora Gaming (scelta un'altra a mano, resta PrevMode).
	// setMu letto prima e da solo: mai insieme a bMu.
	setMu.Lock()
	gaming := settings.Mode == "gaming"
	setMu.Unlock()
	bMu.Lock()
	defer bMu.Unlock()
	s := loadBoost()
	var out []string
	if s.PrevMode != "" && !s.PrevSempre && gaming { // PrevSempre: la modalità Gaming NON è riuscita (boostOnOK)
		out = append(out, "Modalità Gaming accesa")
	}
	for _, c := range s.Cmds {
		switch c {
		case "gamedvr":
			out = append(out, "Registrazione in background spenta")
		case "winopt":
			out = append(out, "Ottimizzazioni dei giochi in finestra accese")
		case "mmcss":
			out = append(out, "Priorità ai giochi")
		case "nagle":
			out = append(out, "Rete più reattiva")
		}
	}
	if len(s.GpuPrev) > 0 {
		out = append(out, "Scheda video più potente per il gioco")
	}
	if s.Mouse != nil {
		out = append(out, "Accelerazione del mouse tolta")
	}
	if s.Piu.Basse() > 0 {
		out = append(out, "Programmi in sottofondo con priorità più bassa")
	}
	if s.Piu != nil && len(s.Piu.Servizi) > 0 {
		out = append(out, "Indicizzazione della ricerca in pausa")
	}
	return out
}

// boostChiusi: quanti programmi in background ha chiuso il Boost (li riapre "Rimetti com'era").
func boostChiusi() int {
	bMu.Lock()
	defer bMu.Unlock()
	loadBoost() // la prima volta rilegge anche i programmi chiusi salvati in boost.json
	return len(bClosed)
}

// onBattery: portatile senza caricatore. In quel caso niente piano energetico al massimo.
func onBattery() bool {
	var st struct {
		ACLineStatus, BatteryFlag, BatteryLifePercent, SystemStatusFlag byte
		BatteryLifeTime, BatteryFullLifeTime                            uint32
	}
	r, _, _ := pGetPowerStatus.Call(uintptr(unsafe.Pointer(&st)))
	return r != 0 && st.ACLineStatus == 0
}

func removeStr(list []string, v string) []string {
	var out []string
	for _, x := range list {
		if x != v {
			out = append(out, x)
		}
	}
	return out
}

// ---------------- Parti del Boost ----------------

// Come si chiamano, per te, i comandi del Boost.
var boostCmdNames = map[string]string{
	"gamedvr": "registrazione in background spenta", "mmcss": "priorità ai giochi",
	"nagle": "rete più reattiva", "winopt": "giochi in finestra",
}

// boostCmdsOn accende i comandi spenti e si ricorda quali. Salvo PRIMA di cambiare: se il Tasso si
// chiude a metà, "Rimetti com'era" sa comunque cosa rispegnere. Restituisce i comandi accesi.
func boostCmdsOn() []string {
	st := gamingState()
	var done []string
	for _, id := range boostCmds {
		if on, _ := st[id].(bool); on {
			continue
		}
		if id == "winopt" && (winBuild() < 22000 || winoptSceltoSpento(dxGlobal())) {
			continue // Windows 10, o l'hai spenta tu nelle impostazioni della grafica: non la riaccendo
		}
		bMu.Lock()
		s := loadBoost()
		if !s.On && !s.Auto { // spento nel frattempo ("Rimetti com'era" o Boost automatico spento)
			bMu.Unlock()
			break
		}
		aggiunto := !hasStr(s.Cmds, id)
		if aggiunto {
			s.Cmds = append(s.Cmds, id)
		}
		if !saveBoost() { // P11 (F2-8): se "com'era" non si salva, non cambio niente
			if aggiunto {
				s.Cmds = removeStr(s.Cmds, id)
			}
			bMu.Unlock()
			break
		}
		bMu.Unlock()
		if strings.HasPrefix(gamingSet(id, true), "ok:") {
			done = append(done, id)
		} else {
			bMu.Lock()
			s.Cmds = removeStr(s.Cmds, id)
			saveBoost()
			bMu.Unlock()
		}
	}
	return done
}

// boostCmdsText: "Accese le regolazioni per giocare (…)" con solo quelle accese davvero.
func boostCmdsText(ids []string) string {
	var names []string
	for _, id := range ids {
		names = append(names, boostCmdNames[id])
	}
	return "Accese le regolazioni per giocare (" + strings.Join(names, ", ") + "). Valgono dal prossimo avvio del gioco e restano finché premi \"Rimetti com'era\"."
}

// boostCmdsOff rispegne solo i comandi accesi dal Boost. Se uno non si spegne resta nell'elenco,
// così si può riprovare.
func boostCmdsOff() int {
	bMu.Lock()
	cmds := append([]string(nil), loadBoost().Cmds...)
	bMu.Unlock()
	setMu.Lock()
	active := map[string]bool{}
	for k, v := range settings.GamingCmds {
		active[k] = v
	}
	setMu.Unlock()
	n := 0
	for _, id := range cmds {
		if active[id] && profiloTiene(id) {
			// 3.3.5: è fra le scelte del Profilo gioco acceso: resta, e la rimette lui quando si spegne
			bMu.Lock()
			s := loadBoost()
			s.Cmds = removeStr(s.Cmds, id)
			saveBoost()
			bMu.Unlock()
			continue
		}
		ok := true
		if active[id] { // se "Rimetti com'era" generale l'ha già spento, non lo tocco
			ok = strings.HasPrefix(gamingSet(id, false), "ok:")
		}
		if ok {
			n++
			bMu.Lock()
			s := loadBoost()
			s.Cmds = removeStr(s.Cmds, id)
			saveBoost()
			bMu.Unlock()
		}
	}
	return n
}

// closeBackground chiude con gentilezza (mai di forza) i programmi di sincronizzazione e chat che
// girano senza finestra. Restituisce i nomi chiusi.
func closeBackground() []string {
	withWin := pidsWithWindow(1, 1)
	keep := boostKeepSet()
	chiamata := boostInChiamata() // P27: mai chiudere chi sta usando microfono o webcam
	var names []string
	for exe := range boostClosable {
		if keep[exe] || neverClose[exe] {
			continue // "Non chiudere mai anche": scelto da te; P28-B: mai i programmi di neverClose (games.go)
		}
		if chiamata[exe] {
			continue // P27 (3.3.3, A7-7): chiamata in corso (Teams, Zoom, Skype): non la interrompo
		}
		pids := pidsByExe(exe)
		if len(pids) == 0 {
			continue
		}
		path, skip := "", false
		for _, p := range pids {
			if withWin[p] {
				skip = true
			}
			if pp := processPath(p); pp != "" {
				path = pp
			}
		}
		if skip || path == "" || strings.Contains(strings.ToLower(path), `\windowsapps\`) {
			continue
		}
		// G1-N4 (3.3.3): mi segno il programma PRIMA di chiedergli di chiudersi. Prima si segnava solo se
		// si chiudeva entro 8 secondi: chi ci metteva di più non veniva più riaperto. reopenBackground
		// salta quelli ancora aperti. P11: se non riesco a segnarlo su disco, non lo chiudo.
		bMu.Lock()
		nuovo := !hasStr(bClosed, path)
		if nuovo {
			bClosed = append(bClosed, path)
		}
		st := loadBoost()
		st.Closed = append([]string(nil), bClosed...)
		salvato := saveBoost()
		if !salvato && nuovo {
			bClosed = removeStr(bClosed, path)
			st.Closed = append([]string(nil), bClosed...)
		}
		bMu.Unlock()
		if !salvato {
			continue
		}
		for _, p := range pids { // solo questa sessione (pidsByExe), mai /IM che prende anche gli altri utenti
			_, _ = runHidden("taskkill.exe", "/PID", strconv.FormatUint(uint64(p), 10)) // senza /F: chiusura normale, finiscono di salvare
		}
		for i := 0; i < 16 && len(pidsByExe(exe)) > 0; i++ {
			time.Sleep(500 * time.Millisecond)
		}
		if len(pidsByExe(exe)) == 0 {
			names = append(names, strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)))
		}
	}
	return names
}

// reopenMu: una riapertura alla volta, dall'inizio alla fine. Le chiamate possono arrivare quasi
// insieme (avvio dopo un crash, watcher a gioco finito, "Rimetti com'era"): senza, tutte e due
// leggerebbero lo stesso elenco e aprirebbero due volte lo stesso programma (explorer.exe lo avvia
// dopo un attimo, quindi il controllo "è già aperto" non basta).
var reopenMu sync.Mutex

// riapriGiaAperto e riapriApri: le due cose che reopenBackground chiede a Windows (programma già
// aperto? apri con Esplora file). Variabili solo perché il test possa provare reopenBackground vera.
var (
	riapriGiaAperto = func(p string) bool { return len(pidsByExe(filepath.Base(p))) > 0 }
	riapriApri      = openPath
	// C1A-9 (3.3.3): i programmi che hanno un'opzione "parti in sottofondo" si riaprono con quella, come
	// all'avvio di Windows (niente finestra che salta fuori sopra un film o un gioco), come utente normale.
	riapriSottofondo = func(p, args string) bool { return avviaDaUtente(p, args, filepath.Dir(p), false) == nil }
)

// riapriArgs (C1A-9): le opzioni "in sottofondo" che questi programmi usano loro stessi all'avvio di
// Windows. Teams no: la sua voce d'avvio passa da un altro programma (Update.exe), si riapre come prima.
var riapriArgs = map[string]string{"onedrive.exe": "/background", "dropbox.exe": "/systemstartup"}

// reopenBackground riapre i programmi chiusi (se non sono già ripartiti da soli), come utente
// normale tramite Esplora file.
func reopenBackground() []string {
	reopenMu.Lock()
	defer reopenMu.Unlock()
	bMu.Lock()
	list := append([]string(nil), bClosed...)
	bMu.Unlock()
	win, err := windows.GetSystemWindowsDirectory()
	if err != nil {
		return nil
	}
	explorer := filepath.Join(win, "explorer.exe")
	var names, restano []string
	for _, p := range list {
		if riapriGiaAperto(p) || !fileExists(p) {
			continue // già ripartito da solo, o non c'è più: niente da riaprire
		}
		args := riapriArgs[strings.ToLower(filepath.Base(p))]
		if (args != "" && riapriSottofondo(p, args)) || riapriApri(explorer, "\""+p+"\"") {
			names = append(names, strings.TrimSuffix(filepath.Base(p), filepath.Ext(p)))
		} else {
			restano = append(restano, p) // non si è riaperto: resta nell'elenco, "Rimetti com'era" ci riprova
		}
	}
	// Tolgo dall'elenco solo quelli sistemati (e tengo quelli chiusi nel frattempo da un'altra parte).
	bMu.Lock()
	st := loadBoost()
	bClosed = tieniDaRiaprire(bClosed, list, restano)
	st.Closed = append([]string(nil), bClosed...)
	saveBoost()
	bMu.Unlock()
	return names
}

// riapriAllAvvio: dopo un crash con il Boost già spento riapro i programmi chiusi solo se non c'è
// un gioco aperto (riconosciuto da Tasso o un programma a schermo intero davanti).
func riapriAllAvvio(daRiaprire, giocoAperto, schermoIntero bool) bool {
	return daRiaprire && !giocoAperto && !schermoIntero
}

// tieniDaRiaprire: dall'elenco di adesso tolgo quelli che ho provato a riaprire (provati), tranne quelli
// non riusciti (restano). Quelli aggiunti nel frattempo restano.
func tieniDaRiaprire(adesso, provati, restano []string) []string {
	var out []string
	for _, p := range adesso {
		if !hasStr(provati, p) || hasStr(restano, p) {
			out = append(out, p)
		}
	}
	return out
}

// ---------------- Accendi / spegni (pulsante) ----------------

// boostOnOK: come boostOn, e dice anche se il Boost è stato acceso adesso (false = rifiutato:
// Tasso spento, in Ufficio o Boost già acceso).
func boostOnOK() ([]string, bool) { return boostOnOpt(false) }

// boostOnProva: l'accensione del Boost dentro il Test Boost (P24, E7-10): solo le parti che valgono
// SUBITO (modalità e piano, programmi in sottofondo, ricerca, priorità). Le regolazioni che valgono dal
// prossimo avvio del gioco e il mouse restano come sono; si mettono alla fine del test (boostProvaCompleta).
func boostOnProva() ([]string, bool) { return boostOnOpt(true) }

func boostOnOpt(prova bool) ([]string, bool) {
	// P91: con un gioco per cui il Test Boost ha detto "va peggio" il Boost non si accende (il test sì: è
	// proprio il modo per riprovare)
	if !prova {
		if g := nomeGiocoSicuro(runningGame()); g != "" && boostNoGioco(g) {
			return []string{boostNoGiocoTesto(g)}, false
		}
	}
	// 3.3.5: la modalità si legge quando nessuno la sta cambiando (la fine di una partita, o tu un attimo fa): se no
	// il Boost crede Gaming già accesa e un momento dopo torna Normale
	scelta := modoScelte.Load()
	aspettaModoGioco(3 * time.Minute)
	aspettaModoFermo()
	bOpMu.Lock()
	defer bOpMu.Unlock()
	if modoScelte.Load() != scelta { // mentre aspettavo hai scelto Normale, Film, Silenziosa o "Rimetti tutto": vale quella
		return []string{modipc.MsgInCorso}, false
	}
	setMu.Lock()
	paused, mode, ufficio := settings.Paused, settings.Mode, settings.Profile == "ufficio"
	setMu.Unlock()
	if paused {
		return []string{"Tasso è spento: riaccendilo per usare il Boost."}, false
	}
	if ufficio { // giro 11 (G11-01): in Ufficio il Boost non si accende mai, chiunque lo chieda
		return []string{"In modalità Ufficio il Boost è spento."}, false
	}
	bMu.Lock()
	s := loadBoost()
	if s.On || bGame != "" { // acceso a mano o dal Boost automatico durante una partita
		bMu.Unlock()
		return []string{"Il Boost è già acceso."}, false
	}
	s.On = true
	if !saveBoost() {
		// P11 (3.3.3, E5-2): boost.json non si scrive: se Tasso si chiudesse non saprebbe cosa rimettere.
		s.On = false
		bMu.Unlock()
		return []string{msgNonSalvoComEra}, false
	}
	bOnAt = time.Now()                           // da qui parte il conteggio dello spegnimento automatico
	bSess = &boostpiu.Sessione{Da: bOnAt.Unix()} // giro 9: il riepilogo parte vuoto, si riempie con quello che riesce
	bMu.Unlock()
	// C1B-1 (3.3.3): la voce che fa ripartire Tasso al prossimo accesso si scrive SUBITO, non solo
	// quando Windows si spegne bene: così vale anche se Tasso cade, salta la corrente o finisce la
	// batteria in partita. boostOffOpt la toglie quando non resta niente da rimettere.
	go func() { defer guard("runonce-boost"); rimettiAlProssimoAccesso() }()
	startBoostWatcher() // guarda i giochi aperti e spegne il Boost dopo boostSpegniDopo senza giochi

	var msgs []string
	if !prova {
		if ids := boostCmdsOn(); len(ids) > 0 {
			msgs = append(msgs, boostCmdsText(ids))
			boostSessione(func(r *boostpiu.Sessione) { r.Regolazioni = boostpiu.AggiungiNomi(r.Regolazioni, ids...) })
		}
	}
	if onBattery() {
		msgs = append(msgs, "Sei a batteria: lascio il risparmio energetico. Per avere tutta la potenza collega il caricatore, poi spegni e riaccendi il Boost.")
	} else if mode != "gaming" && mode != "fps" {
		prev := mode
		if _, ok := modeScripts[prev]; !ok && prev != "originale" {
			prev = "normale"
		}
		bMu.Lock()
		// 3.3.3: PrevSempre finché Gaming non è accesa davvero: se Tasso si chiude a metà dello script,
		// "Rimetti com'era" rimette la modalità di prima anche se settings.Mode non dice ancora Gaming.
		s.PrevMode, s.PrevSempre = prev, true
		salvato := saveBoost()
		if !salvato { // P11: senza la modalità di prima su disco non cambio la modalità
			s.PrevMode, s.PrevSempre = "", false
		}
		bMu.Unlock()
		pianoPrima, giocoSpento := pianoAttivoOra(), modoGiocoSpento()
		if !salvato {
			msgs = append(msgs, msgNonSalvoComEra)
		} else if setMode("gaming") {
			bMu.Lock()
			s.PrevSempre = false // 3.3.3: Gaming accesa davvero
			saveBoost()
			bMu.Unlock()
			msgs = append(msgs, "Modalità Gaming accesa: notifiche in pausa.") // il piano vero lo dice lo script
			// giro 9: nel riepilogo solo quello che è cambiato davvero (piano letto prima e dopo)
			pianoDopo := pianoAttivoOra()
			boostSessione(func(r *boostpiu.Sessione) {
				r.Gaming = true
				r.ModoGioco = giocoSpento && !modoGiocoSpento()
				r.Piano = pianoDopo == pianoAlto && pianoPrima != pianoAlto
			})
		} else if setModeBoost(prev) {
			// La modalità Gaming si è fermata a metà (piano energetico o notifiche già cambiati):
			// rimetto subito la modalità di prima, così non resta niente di mezzo.
			bMu.Lock()
			s.PrevMode, s.PrevSempre = "", false
			saveBoost()
			bMu.Unlock()
			msgs = append(msgs, "Non sono riuscito a mettere la modalità Gaming: il resto del Boost è acceso.")
		} else {
			// Non riesco nemmeno a rimettere quella di prima: lo ricordo, e "Rimetti com'era" ci riprova.
			bMu.Lock()
			s.PrevSempre = true
			saveBoost()
			bMu.Unlock()
			msgs = append(msgs, "Non sono riuscito a mettere la modalità Gaming: il resto del Boost è acceso.")
		}
	}
	if names := closeBackground(); len(names) > 0 {
		msgs = append(msgs, "Chiusi in background: "+strings.Join(names, ", ")+". Li riapro quando premi \"Rimetti com'era\".")
		boostSessione(func(r *boostpiu.Sessione) { r.Chiusi = boostpiu.AggiungiNomi(r.Chiusi, names...) })
	}
	msgs = append(msgs, boostPiuAccendi()...) // 3.3.2: priorità, memoria, indicizzazione (boost_piu.go)
	if !prova {
		if m := mouseAccelOff(safeName(runningGame())); m != "" {
			msgs = append(msgs, m) // il watcher rimette il mouse quando chiudi il gioco
			boostSessione(func(r *boostpiu.Sessione) { r.Mouse = true })
		}
	}
	if len(msgs) == 0 {
		msgs = append(msgs, "Il PC era già pronto per giocare: non c'era niente da cambiare.")
	}
	return msgs, true
}

// modoScelte (3.3.5): cresce a ogni scelta a mano che toglie il Boost (una modalità non per giocare, "Rimetti tutto").
// Un Boost premuto prima e ancora in attesa non si accende sopra.
var modoScelte atomic.Int64

// aspettaModoFermo: aspetta che finisca il cambio di modalità in corso.
func aspettaModoFermo() {
	modeMu.Lock()
	defer modeMu.Unlock()
}

// boostTieneModo (3.3.5): finita una partita con il Boost acceso a mano, che aveva trovato la modalità per giocare
// già messa: resta, e la modalità di prima (back) passa al Boost. Anche spegnendo il Profilo gioco. false = la rimette subito chi chiama.
func boostTieneModo(back, cur string) bool {
	if back == "gaming" || back == "fps" || (cur != "gaming" && cur != "fps") || onBattery() {
		return false
	}
	bMu.Lock()
	defer bMu.Unlock()
	s := loadBoost()
	if !s.On {
		return false
	}
	if s.PrevMode != "" {
		return true // la modalità di prima ce l'ha già (Boost premuto prima che Tasso notasse il gioco)
	}
	s.PrevMode, s.PrevSempre = back, false
	if !saveBoost() {
		s.PrevMode = ""
		return false
	}
	return true
}

// restoreBoostMode rimette la modalità di prima, se l'ha cambiata il Boost e non l'hai cambiata tu.
// fatto: la modalità è stata rimessa; fallito: andava rimessa ma setMode non ci è riuscito.
func restoreBoostMode(prev string, sempre bool) (fatto, fallito bool) {
	if prev == "" {
		return false, false
	}
	prev = profiloTieneModo(prev) // 3.3.5: col Profilo gioco acceso la modalità è la sua
	setMu.Lock()
	cur, target, before := settings.Mode, settings.GameTarget, settings.ModeBeforeGame
	setMu.Unlock()
	// Partita in corso con la modalità gioco automatica: a fine gioco deve tornare la TUA modalità,
	// non "gaming" messa dal Boost.
	if before == "gaming" || before == "fps" {
		updateSettings(func(st *Settings) { st.ModeBeforeGame = prev })
	}
	// giro 12 (G12-02): con sempre solo se la modalità è ancora quella di prima (modipc.RimettiDopoBoost):
	// una modalità scelta a mano nel frattempo (es. Silenziosa) resta.
	if modipc.RimettiDopoBoost(cur, target, prev, sempre) {
		ok := setModeBoost(prev)
		if ok && before == "" && target != "" {
			updateSettings(func(st *Settings) { // lasciata da endGameMode con FPS: non serve più
				if st.ModeBeforeGame == "" {
					st.GameTarget = ""
				}
			})
		}
		return ok, !ok
	}
	return false, false
}

// setModeBoost: rimette la modalità di prima del Boost. "Impostazioni originali di Windows" non ha
// uno script suo: Normale rimette le TUE impostazioni, salvate proprio da quello stato quando il
// Boost ha acceso Gaming; poi la modalità torna a chiamarsi com'era.
func setModeBoost(prev string) bool {
	if prev != "originale" {
		return setMode(prev)
	}
	if !setMode("normale") {
		return false
	}
	updateSettings(func(st *Settings) { st.Mode = "originale" })
	// C1B-5 (3.3.3): getSettings() come tutti gli altri (prima: la struttura vera, letta fuori dal
	// lucchetto mentre un altro filo la poteva cambiare, e con campi che la pagina non deve vedere)
	emit("onModeDone", map[string]interface{}{"id": "originale", "ok": true, "settings": getSettings()})
	return true
}

// boostOff ("Rimetti com'era"): spegne il Boost e anche il Boost automatico, e rimette solo
// quello che il Boost ha cambiato.
func boostOff(explicit bool) []string { return boostOffOpt(explicit, false) }

// boostOffOpt: con keepAuto (passaggio a Ufficio) annulla solo gli effetti del Boost e lascia la scelta
// "Boost automatico" com'è, così tornando a Gaming riprende da solo.
func boostOffOpt(explicit, keepAuto bool) []string { return boostOffCore(explicit, keepAuto, false) }

// boostOffProva: lo spegnimento dentro il Test Boost (P24, E7-10): come boostOffOpt(false, true), ma le
// regolazioni che valgono dal prossimo avvio del gioco e il mouse restano come sono (non cambiano la
// misura e non si riscrive il registro a ogni giro).
func boostOffProva() []string { return boostOffCore(false, true, true) }

func boostOffCore(explicit, keepAuto, prova bool) []string {
	fermaMisuraAuto() // P24: una misura automatica "con Boost" non vale più
	bOpMu.Lock()
	defer bOpMu.Unlock()
	bMu.Lock()
	s := loadBoost()
	prev, prevSempre, auto, prevAG := s.PrevMode, s.PrevSempre, s.Auto, s.PrevAG
	keepCmds := (keepAuto && s.Auto) || prova // Ufficio col Boost automatico acceso: le regolazioni per giocare restano (come dice GIOCA)
	var gpuPrev map[string]string
	if explicit { // la scheda video per i giochi la rimette solo il pulsante "Rimetti com'era"
		// C1B-7 (3.3.3): una copia; in boost.json resta tutto finché non è rimesso davvero (se Tasso cade
		// a metà, com'era non si perde)
		gpuPrev = make(map[string]string, len(s.GpuPrev))
		for k, v := range s.GpuPrev {
			gpuPrev[k] = v
		}
	}
	if keepAuto {
		s.On = false
		auto = false // la modalità gioco automatica non si tocca: serve ancora al Boost automatico
	} else {
		s.On, s.Auto, s.PrevAG = false, false, nil
		if bGame != "" {
			bSkip = bGame
		}
	}
	bGame = ""
	bSess = nil // giro 9: niente più riepilogo
	saveBoost()
	bMu.Unlock()

	var msgs []string
	if !keepCmds && boostCmdsOff() > 0 {
		msgs = append(msgs, "Regolazioni per giocare rimesse come prima.")
	}
	gpuNo := false
	if len(gpuPrev) > 0 {
		// 3.3.3: quelle che Windows non ha lasciato rimettere tornano in GpuPrev (si riprova), e la frase
		// "rimessa com'era" solo se sono tornate tutte
		resto := gpuPrefRestore(gpuPrev)
		// C1B-7: dal file tolgo solo quelle rimesse; quelle che Windows non ha lasciato rimettere restano
		// (si riprova), e così anche quelle aggiunte nel frattempo
		bMu.Lock()
		st := loadBoost()
		for k := range gpuPrev {
			if _, ancora := resto[k]; !ancora {
				delete(st.GpuPrev, k)
			}
		}
		if len(st.GpuPrev) == 0 {
			st.GpuPrev = nil
		}
		saveBoost()
		bMu.Unlock()
		if len(resto) > 0 {
			gpuNo = true
		} else {
			msgs = append(msgs, "Scelta della scheda video per i giochi rimessa com'era.")
		}
	}
	// PrevMode resta in boost.json finché la modalità non è davvero rimessa: se setMode fallisce,
	// "Rimetti com'era" (o lo spegnimento automatico) ci riprova la volta dopo.
	modoFatto, modoFallito := restoreBoostMode(prev, prevSempre)
	if modoFatto {
		msgs = append(msgs, "Rimessa la modalità di prima.")
	}
	bMu.Lock()
	if st := loadBoost(); !modoFallito && st.PrevMode == prev {
		st.PrevMode, st.PrevSempre = "", false
		saveBoost()
	}
	bMu.Unlock()
	if auto && prevAG != nil && !*prevAG {
		if autoGameNeeded() {
			// La usano ancora la potenza per gioco o Regola con Tasso: resta accesa, ma solo per quei giochi.
			updateSettings(func(st *Settings) { st.AutoGameTune = true })
		} else {
			setAutoGame(false)
		}
	}
	piuMsgs, piuResta := boostPiuRipristina() // 3.3.2: priorità, indicizzazione, timer (boost_piu.go)
	msgs = append(msgs, piuMsgs...)
	if names := reopenBackground(); len(names) > 0 {
		msgs = append(msgs, "Riaperti: "+strings.Join(names, ", ")+".")
	}
	if !prova {
		if m := mouseAccelRestore(); m != "" {
			msgs = append(msgs, m)
		}
	}
	bMu.Lock()
	left, gpuLeft := len(loadBoost().Cmds), len(loadBoost().GpuPrev) > 0
	// 3.3.3: anche programmi non riaperti o mouse non rimesso: niente "Tutto com'era"
	altroResta := len(bClosed) > 0 || loadBoost().Mouse != nil
	bMu.Unlock()
	if prova { // Test Boost: regolazioni e mouse restano apposta, non sono "non rimessi"
		left, altroResta = 0, len(bClosed) > 0
	}
	switch {
	case left > 0 || modoFallito || piuResta || altroResta || gpuNo:
		msgs = append(msgs, "Qualcosa non si è potuto rimettere: premi di nuovo \"Rimetti com'era\".")
	case gpuLeft: // Boost automatico spento: la scheda video scelta per i giochi resta
		msgs = append(msgs, boostMsgGPUResta)
	case hzTenuto.Load():
		msgs = append(msgs, "Tutto com'era prima del Boost, tranne la frequenza dello schermo che hai confermato con \"Tengo\": quella resta (la cambi dalle impostazioni dello schermo di Windows).")
	default:
		msgs = append(msgs, "Tutto com'era prima del Boost.")
	}
	// C1B-1: toglie la voce del prossimo accesso se non resta niente da rimettere (se resta, la tiene)
	rimettiAlProssimoAccesso()
	return msgs
}

// boostOffForOffice: passando alla modalità Ufficio, se il Boost è acceso (o ha chiuso dei
// programmi) lo spengo come con "Rimetti com'era", che in Ufficio non si vede: così OneDrive,
// Teams e gli altri programmi chiusi tornano aperti.
func boostOffForOffice() {
	bMu.Lock()
	s := loadBoost()
	need := s.On || bGame != "" || len(bClosed) > 0 || boostPiuDaRimettere(s)
	// 3.3.5: Test Boost interrotto in un giro "senza": Boost spento, regolazioni e mouse ancora cambiati
	need = need || (len(s.Cmds) > 0 && !s.Auto) || s.Mouse != nil
	bMu.Unlock()
	if !need {
		return
	}
	go func() {
		defer guard("boost.go:office")
		msgs := append([]string{"Modalità Ufficio: ho spento il Boost e rimesso com'era quello che aveva cambiato."}, boostOffOpt(false, true)...)
		emit("onBoost", map[string]interface{}{"msgs": msgs, "state": boostInfo()})
	}()
}

// boostSpegniPerUscita: chiudendo Tasso spengo il Boost acceso a mano (o quello automatico di una partita
// in corso) e riapro i programmi chiusi. La scelta "Boost automatico" resta, come passando a Ufficio.
func boostSpegniPerUscita() {
	bMu.Lock()
	s := loadBoost()
	need := boostDaRimettereAllUscita(s.On, bGame != "", len(bClosed) > 0, s.PrevMode != "" || boostPiuDaRimettere(s))
	// F2-3: Tasso chiuso a metà Test Boost (giro "senza"): Boost spento ma regolazioni e mouse ancora
	// accesi apposta. Si rimettono anche loro (con il Boost automatico acceso le regolazioni restano).
	need = need || (len(s.Cmds) > 0 && !s.Auto) || s.Mouse != nil
	bMu.Unlock()
	if need {
		_ = boostOffOpt(false, true)
	}
}

// boostDaRimettere: il Boost ha ancora qualcosa di suo da rimettere (per il "Rimetti com'era" generale).
func boostDaRimettere() bool {
	bMu.Lock()
	defer bMu.Unlock()
	s := loadBoost()
	return s.On || bGame != "" || len(s.Cmds) > 0 || s.PrevMode != "" || len(s.GpuPrev) > 0 || s.Mouse != nil || len(bClosed) > 0 || boostPiuDaRimettere(s)
}

// boostDaRimettereAlRiavvio: quello del Boost che Tasso rimette da solo quando riparte (Boost acceso,
// partita automatica, modalità, mouse, programmi chiusi). La scelta della scheda video (GpuPrev) e i
// comandi lasciati apposta restano finché premi "Rimetti com'era": non servono un avvio in più.
func boostDaRimettereAlRiavvio() bool {
	bMu.Lock()
	defer bMu.Unlock()
	s := loadBoost()
	return s.On || bGame != "" || s.PrevMode != "" || s.Mouse != nil || len(bClosed) > 0
}

// boostDaRimettereAllUscita: c'è qualcosa del Boost che deve tornare com'era prima di chiudere Tasso.
func boostDaRimettereAllUscita(acceso, partitaAuto, programmiChiusi, modalitaDaRimettere bool) bool {
	return acceso || partitaAuto || programmiChiusi || modalitaDaRimettere
}

// nonSchermoIntero: il desktop e la schermata di blocco (Win+L) coprono tutto ma non sono un gioco né un film.
var nonSchermoIntero = map[string]bool{"explorer.exe": true, "lockapp.exe": true, "logonui.exe": true}

// primoPianoSchermoIntero: la finestra davanti copre tutto il suo schermo (gioco a schermo intero o
// senza bordi, video a schermo intero...). Il desktop e Esplora file non contano.
func primoPianoSchermoIntero() bool {
	h, _, _ := pForegroundWin.Call()
	if h == 0 {
		return false
	}
	var pid uint32
	pGetWindowPid.Call(h, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 || pid == windows.GetCurrentProcessId() || nonSchermoIntero[strings.ToLower(filepath.Base(processPath(pid)))] {
		return false
	}
	mon, _, _ := pMonitorFromWindow.Call(h, 2) // MONITOR_DEFAULTTONEAREST
	if mon == 0 {
		return false
	}
	var mi struct {
		Size          uint32
		Monitor, Work [4]int32
		Flags         uint32
	}
	mi.Size = uint32(unsafe.Sizeof(mi))
	if r, _, _ := pGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi))); r == 0 {
		return false
	}
	var wr [4]int32
	if r, _, _ := pGetWindowRect.Call(h, uintptr(unsafe.Pointer(&wr))); r == 0 {
		return false
	}
	// G1-N2 (3.3.3): una finestra normale ingrandita (Chrome, Word) esce di 8 pixel da ogni lato e, dove
	// non c'è la barra delle applicazioni, copre tutto lo schermo: non è un gioco.
	z, _, _ := dkIsZoomed.Call(h)
	st, _, _ := pGetWindowLong.Call(h, ^uintptr(15)) // GWL_STYLE = -16
	if ingranditaConCornice(z != 0, uint32(st)) {
		return false
	}
	return copreSchermo(wr, mi.Monitor)
}

// ingranditaConCornice (G1-N2, pura): finestra ingrandita con la barra del titolo (WS_CAPTION).
func ingranditaConCornice(ingrandita bool, stile uint32) bool {
	const wsCaption = 0x00C00000
	return ingrandita && stile&wsCaption == wsCaption
}

// copreSchermo: il rettangolo della finestra (sinistra, alto, destra, basso) copre tutto lo schermo.
func copreSchermo(finestra, schermo [4]int32) bool {
	if schermo[2] <= schermo[0] || schermo[3] <= schermo[1] {
		return false
	}
	return finestra[0] <= schermo[0] && finestra[1] <= schermo[1] && finestra[2] >= schermo[2] && finestra[3] >= schermo[3]
}

// boostBatteria (C1B-4, 3.3.3): il Boost acceso con il caricatore ha messo il piano energetico per
// giocare; se stacchi la spina, quel piano scaricherebbe il portatile in fretta. Il giro del Boost
// guarda la corrente ogni 10 secondi: a batteria rimette il piano di prima delle modalità (o Bilanciato),
// con il caricatore di nuovo rimette quello per giocare. Un avviso per ogni cambio.
type boostBatteria struct {
	letta, batteria bool
	pianoGioco      string // il piano per giocare tolto andando a batteria ("" = niente da rimettere)
	pianoMesso      string // il piano messo a batteria
}

// giro: da chiamare a ogni giro del Boost. acceso = Boost acceso a mano. Restituisce l'avviso ("" = niente).
func (b *boostBatteria) giro(acceso bool) string {
	batt := onBattery()
	if !b.letta || batt == b.batteria {
		b.letta, b.batteria = true, batt
		if !acceso {
			b.pianoGioco, b.pianoMesso = "", ""
		}
		return ""
	}
	b.batteria = batt
	if !acceso {
		b.pianoGioco, b.pianoMesso = "", ""
		return ""
	}
	en := enVera{}
	if batt {
		bMu.Lock()
		messo := bSess != nil && bSess.Piano // il piano per giocare l'ha messo questo Boost
		bMu.Unlock()
		att := pianoAttivoOra()
		if !messo || att == "" {
			return ""
		}
		prima, _ := regString(registry.CURRENT_USER, `Software\Tasso\PrimaDelleModalita`, "Plan")
		prima = strings.ToLower(strings.Trim(strings.TrimSpace(prima), "{}"))
		if !ottimizza.GUIDValido(prima) || prima == att || !en.PianoEsiste(prima) {
			prima = ottimizza.PianoBilanciato
		}
		if prima == att || en.AttivaPiano(prima) != nil {
			return ""
		}
		b.pianoGioco, b.pianoMesso = att, prima
		return "Sei a batteria: ho rimesso il piano energetico di prima per non scaricare il portatile. Con il caricatore torna quello per giocare."
	}
	if b.pianoGioco == "" {
		return ""
	}
	gioco, messo := b.pianoGioco, b.pianoMesso
	b.pianoGioco, b.pianoMesso = "", ""
	// solo se il piano è ancora quello messo da me (non l'hai cambiato tu nel frattempo)
	if pianoAttivoOra() != messo || !en.PianoEsiste(gioco) || en.AttivaPiano(gioco) != nil {
		return ""
	}
	return "Caricatore collegato: di nuovo il piano energetico per giocare."
}

// ---------------- Boost automatico ----------------
// C1B-15: codice del Boost automatico SPENTO dalla 3.3.x (nessun pulsante lo accende più, boostAutoMigra
// lo spegne all'avvio). Resta solo per rimettere com'era chi l'aveva acceso: non toglierlo adesso
// (stabilità), non riaccenderlo.

func setBoostAuto(on bool) string {
	if !on {
		bMu.Lock()
		manual := loadBoost().On
		bMu.Unlock()
		if !manual {
			go func() {
				defer guard("boost.go:autooff")
				emit("onBoost", map[string]interface{}{"msgs": boostOff(false), "state": boostInfo()})
			}()
			return "ok:Boost automatico spento: rimetto tutto com'era."
		}
		bMu.Lock()
		s := loadBoost()
		s.Auto = false
		prevAG := s.PrevAG
		s.PrevAG = nil
		saveBoost()
		bMu.Unlock()
		if prevAG != nil && !*prevAG {
			// La modalità gioco automatica l'aveva accesa il Boost automatico: la tengo solo se serve ad altro.
			if autoGameNeeded() {
				updateSettings(func(st *Settings) { st.AutoGameTune = true })
			} else {
				setAutoGame(false)
			}
		}
		return "ok:Boost automatico spento. Il Boost acceso a mano resta acceso."
	}
	setMu.Lock()
	ag := settings.AutoGame
	setMu.Unlock()
	bMu.Lock()
	s := loadBoost()
	if !s.Auto {
		s.PrevAG = &ag
	}
	s.Auto = true
	saveBoost()
	bMu.Unlock()
	if !ag {
		setAutoGame(true) // sceglie la modalità giusta per ogni gioco
	}
	go func() {
		defer guard("boost.go:autoon")
		conBoostOp(func() { boostCmdsOn() }) // una volta sola, restano accese: valgono dal prossimo avvio del gioco
	}()
	startBoostWatcher()
	return "ok:Boost automatico acceso: quando apri un gioco Tasso prepara il PC da solo e misura gli FPS."
}

// conBoostOp: f con bOpMu preso, lasciato anche se f va in panic (3.3.3: prima un panic dentro
// closeBackground o reopenBackground lasciava bOpMu preso e il Boost non si spegneva più da solo).
func conBoostOp(f func()) {
	bOpMu.Lock()
	defer bOpMu.Unlock()
	f()
}

// boostAutoMigra (3.1, scelta di Sergio): il "Boost automatico" non si vede più nella finestra. Chi
// l'aveva acceso lo trova spento, senza avvisi, così non resta attivo senza che si veda. Il codice
// dell'automatico resta (setBoostAuto), ma nessun pulsante lo accende più. Le regolazioni per
// giocare già accese restano: le rimette "Rimetti com'era", che si vede finché c'è da rimettere.
func boostAutoMigra() {
	bMu.Lock()
	s := loadBoost()
	if !s.Auto {
		bMu.Unlock()
		return
	}
	s.Auto = false
	prevAG := s.PrevAG
	s.PrevAG = nil
	saveBoost()
	bMu.Unlock()
	if prevAG != nil && !*prevAG {
		// La modalità gioco automatica l'aveva accesa il Boost automatico: resta solo se serve ad altro
		// (potenza per gioco, Regola con Tasso, pannellino in gioco), e solo per quello.
		if autoGameNeeded() {
			updateSettings(func(st *Settings) { st.AutoGameTune = true })
		} else {
			setAutoGame(false)
		}
	}
}

// startBoostWatcher: guarda ogni 10 secondi se c'è un gioco aperto.
func startBoostWatcher() {
	bWatch.Do(func() {
		// 3.3.3: se il giro del watcher va in panic (guard lo registra), riparte dopo 30 secondi:
		// prima restava fermo fino al riavvio di Tasso e il Boost non si spegneva più da solo.
		go func() {
			defer guard("boost.go:watcher-riavvio")
			attesa := 30 * time.Second
			for {
				inizio := time.Now()
				boostWatcherGiro()
				if time.Since(inizio) > 10*time.Minute {
					attesa = 30 * time.Second // ha girato a lungo: un panic isolato
				}
				time.Sleep(attesa)
				if attesa < 30*time.Minute {
					attesa *= 2 // panic che si ripete: riprovo sempre più di rado
				}
			}
		}()
	})
}

// boostWatcherGiro: il controllo ogni 10 secondi. Esce solo con un panic (recuperato da guard).
func boostWatcherGiro() {
	defer guard("boost.go:watcher")
	var missing int
	var measured string
	var since time.Time
	var ultimoGioco time.Time // Boost a mano: l'ultima volta che ho visto un gioco aperto
	var manGame string        // Boost a mano: gioco aperto adesso
	var batt boostBatteria    // C1B-4
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for range t.C {
		bMu.Lock()
		st := loadBoost()
		auto, game, skip, manual := st.Auto, bGame, bSkip, st.On
		bMu.Unlock()
		if m := batt.giro(manual && !boostTestInCorso.Load()); m != "" {
			emit("onBoost", map[string]interface{}{"msgs": []string{m}, "state": boostInfo(), "auto": true})
		}
		bMu.Lock()
		if manual && bOnAt.IsZero() { // acceso prima che Tasso ripartisse: conto da adesso
			bOnAt = time.Now()
		}
		onAt := bOnAt
		bMu.Unlock()
		setMu.Lock()
		paused := settings.Paused || settings.Profile == "ufficio" // in Ufficio niente Boost automatico
		setMu.Unlock()
		cur := "" // gioco aperto adesso (lo cerco solo se serve)
		if manual || (auto && !paused) || mouseAccelActive() {
			cur = nomeGiocoSicuro(runningGame())
		}
		name := ""
		if auto && !paused {
			name = cur
		}
		// Boost acceso a mano: vale per qualunque gioco apri. Quando ne apri uno chiudo di nuovo i
		// programmi in background (se nel frattempo sono ripartiti), tolgo l'accelerazione del
		// mouse agli sparatutto e misuro gli FPS una volta, dopo 2 minuti.
		if manual && game == "" {
			if cur != "" {
				ultimoGioco = time.Now()
				if boostGiocoNuovo(cur, manGame, boostTestInCorso.Load()) {
					manGame, measured, since = cur, "", time.Now()
					var msgs []string
					if boostNoGioco(cur) && !boostTestInCorso.Load() {
						// P91 (MAI MENO FPS): con questo gioco il Test Boost ha detto che il Boost fa andare
						// peggio: lo spengo (come "Rimetti com'era") e lo dico. Niente misura automatica.
						measured = cur
						g := cur
						go func() {
							defer guard("boost.go:noboost")
							bMu.Lock()
							ancora := loadBoost().On
							bMu.Unlock()
							if !ancora || boostTestInCorso.Load() {
								return
							}
							// F2-2: come il Test Boost (ramo GiudizioNonAiuta): NON "explicit", così la scheda
							// video scelta con "Sistemalo" per questo gioco resta (toglierla = meno FPS)
							m := append([]string{boostNoGiocoTesto(g)}, boostOffOpt(false, true)...)
							emit("onBoost", map[string]interface{}{"msgs": m, "state": boostInfo(), "auto": true})
						}()
					} else if bOpMu.TryLock() { // se sto accendendo o spegnendo il Boost, salto
						func() {
							defer bOpMu.Unlock() // 3.3.3: lasciato anche dopo un panic
							// Ricontrollo dentro il lucchetto: "Rimetti com'era" può essere finito un attimo fa,
							// e con Tasso in pausa il Boost non chiude niente.
							bMu.Lock()
							ancora := loadBoost().On
							bMu.Unlock()
							setMu.Lock()
							inPausa := settings.Paused
							setMu.Unlock()
							if ancora && !inPausa {
								if closed := closeBackground(); len(closed) > 0 {
									msgs = append(msgs, "Chiusi in background: "+strings.Join(closed, ", ")+". Li riapro quando premi \"Rimetti com'era\".")
									boostSessione(func(r *boostpiu.Sessione) { r.Chiusi = boostpiu.AggiungiNomi(r.Chiusi, closed...) })
								}
								if m := mouseAccelOff(cur); m != "" {
									msgs = append(msgs, m)
									boostSessione(func(r *boostpiu.Sessione) { r.Mouse = true })
								}
								msgs = append(msgs, boostPiuPartita(cur)...) // 3.3.2: programmi in sottofondo partiti nel frattempo
							}
						}()
					}
					if len(msgs) > 0 {
						emit("onBoost", map[string]interface{}{"msgs": msgs, "state": boostInfo(), "auto": true})
					}
				}
				if measured != cur && time.Since(since) > 2*time.Minute && !boostTestInCorso.Load() {
					measured = cur
					go func(g string) {
						defer guard("boost.go:manmeasure")
						if r, err := fpsMisuraAuto(g); err == nil {
							emit("onFpsAuto", map[string]interface{}{"game": g, "result": r})
							fpsAutoFix(false)
						}
					}(cur)
				}
			} else {
				manGame = ""
			}
			// Spegnimento automatico: nessun gioco aperto da boostSpegniDopo, e niente pulizia o
			// aggiornamento in corso. Fa "Rimetti com'era" (anche programmi riaperti e mouse).
			// Un gioco che Tasso non riconosce (cartella strana, emulatore, Minecraft) di solito è a
			// schermo intero: finché c'è un programma a schermo intero davanti il Boost resta acceso.
			aperto := cur != ""
			if !aperto && primoPianoSchermoIntero() {
				aperto, ultimoGioco = true, time.Now()
			}
			if boostDaSpegnere(manual, aperto, isRunning() || updating.Load() || boostTestInCorso.Load(), onAt, ultimoGioco, time.Now()) {
				if async("boostoff", func() {
					bMu.Lock()
					still := loadBoost().On && bOnAt.Equal(onAt) // nel frattempo non l'hai spento o riacceso tu
					bMu.Unlock()
					if !still {
						return
					}
					var msgs []string
					failed, gpu := "", false
					// V1 (3.3.3, V04-1): NON "explicit": la scheda video scelta con "Sistemalo" per un gioco resta
					// (la rimette solo il pulsante "Rimetti com'era"; toglierla = meno FPS). keepAuto falso: il resto
					// del Boost (anche la modalità gioco automatica) torna com'era come prima.
					for _, m := range boostOffOpt(false, false) {
						if m == "Tutto com'era prima del Boost." {
							continue // lo dice già l'avviso
						}
						if strings.HasPrefix(m, "Qualcosa non si è potuto rimettere") {
							failed = m
						}
						if m == boostMsgGPUResta {
							gpu = true
							continue // S02: lo dice già la prima frase
						}
						msgs = append(msgs, m)
					}
					// S02 (3.3.3): "Il PC è tornato com'era" solo se è vero
					testa := boostSpentoTesto()
					if failed != "" {
						testa = boostSpentoTestoBreve()
					} else if gpu {
						testa = boostSpentoTestoGPU()
					}
					msgs = append([]string{testa}, msgs...)
					emit("onBoost", map[string]interface{}{"msgs": msgs, "state": boostInfo(), "auto": true, "autoOff": true})
					if failed != "" { // finestra di Tasso (se aperta) + avviso vicino all'orologio
						trayAvvisoMsgs("Boost", []string{testa, failed})
					} else {
						trayAvviso("Boost", testa, false)
					}
				}) == "ok" {
					ultimoGioco, manGame = time.Time{}, ""
				}
			}
		} else if !manual {
			ultimoGioco, manGame = time.Time{}, ""
		}
		if name == "" && skip != "" {
			bMu.Lock()
			bSkip = ""
			bMu.Unlock()
		}
		// Boost a mano (senza automatico): il mouse torna com'era appena chiudi lo sparatutto.
		if game == "" && mouseAccelActive() && !competitiveGame(cur) {
			if m := mouseAccelRestore(); m != "" {
				emit("onBoost", map[string]interface{}{"msgs": []string{m}, "state": boostInfo(), "auto": true})
			}
		}
		switch {
		case name != "" && game == "" && !strings.EqualFold(name, skip):
			missing, measured, since = 0, "", time.Now()
			var closed []string
			conBoostOp(func() {
				bMu.Lock()
				bGame = name
				if bSess == nil { // giro 9: riepilogo del Boost automatico (se è già acceso a mano, tiene quello)
					bSess = &boostpiu.Sessione{Da: time.Now().Unix()}
				}
				bMu.Unlock()
				closed = closeBackground()
			})
			msgs := []string{"Boost automatico per " + name + "."}
			if len(closed) > 0 {
				msgs = append(msgs, "Chiusi in background: "+strings.Join(closed, ", ")+". Li riapro quando chiudi il gioco.")
				boostSessione(func(r *boostpiu.Sessione) { r.Chiusi = boostpiu.AggiungiNomi(r.Chiusi, closed...) })
			}
			if m := mouseAccelOff(name); m != "" {
				msgs = append(msgs, m)
				boostSessione(func(r *boostpiu.Sessione) { r.Mouse = true })
			}
			emit("onBoost", map[string]interface{}{"msgs": msgs, "state": boostInfo(), "auto": true})
		case name != "" && game != "":
			missing = 0
			if !strings.EqualFold(name, game) {
				bMu.Lock()
				if bGame != "" {
					bGame = name
				}
				bMu.Unlock()
				measured, since = "", time.Now()
				// Cambio gioco: mouse senza accelerazione solo se anche il nuovo è competitivo.
				m := ""
				if competitiveGame(name) {
					m = mouseAccelOff(name)
				} else {
					m = mouseAccelRestore()
				}
				if m != "" {
					emit("onBoost", map[string]interface{}{"msgs": []string{m}, "state": boostInfo(), "auto": true})
				}
			}
			// Una misura per partita, dopo 2 minuti (così salto il caricamento), senza bip.
			if measured != name && time.Since(since) > 2*time.Minute {
				measured = name
				go func(g string) {
					defer guard("boost.go:automeasure")
					if r, err := fpsMisuraAuto(g); err == nil {
						emit("onFpsAuto", map[string]interface{}{"game": g, "result": r})
						fpsAutoFix(false)
					}
				}(name)
			}
		case name == "" && game != "":
			missing++
			if missing >= 6 || !auto || paused { // un minuto senza giochi aperti
				missing = 0
				var names []string
				conBoostOp(func() {
					bMu.Lock()
					bGame = ""
					if !loadBoost().On {
						bSess = nil // giro 9: Boost automatico finito (quello a mano, se acceso, tiene il suo)
					}
					bMu.Unlock()
					names = reopenBackground()
				})
				msgs := []string{"Gioco chiuso."}
				if len(names) > 0 {
					msgs = append(msgs, "Riaperti: "+strings.Join(names, ", ")+".")
				}
				if m := mouseAccelRestore(); m != "" {
					msgs = append(msgs, m)
				}
				emit("onBoost", map[string]interface{}{"msgs": msgs, "state": boostInfo(), "auto": true})
			}
		}
	}
}

// ---------------- Misura FPS (PresentMon) ----------------

var notFpsApp = map[string]bool{
	"dwm.exe": true, "tasso.exe": true, "msedgewebview2.exe": true, "explorer.exe": true,
	"msedge.exe": true, "chrome.exe": true, "firefox.exe": true, "opera.exe": true, "brave.exe": true,
	"discord.exe": true, "steamwebhelper.exe": true, "obs64.exe": true, "nvidia overlay.exe": true,
	"textinputhost.exe": true, "searchhost.exe": true, "startmenuexperiencehost.exe": true,
	"shellexperiencehost.exe": true, "applicationframehost.exe": true, "claude.exe": true,
}

// presentMonDir: Programmi\Tasso\strumenti. Il percorso lo chiedo a Windows, non alle variabili
// d'ambiente (che un utente normale può cambiare).
func presentMonDir() (string, error) {
	pf, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil || pf == "" {
		return "", errors.New("cartella Programmi non trovata")
	}
	return filepath.Join(cartellaTasso(), "strumenti"), nil // ecosistema.go: di base Programmi\Tasso
}

// lockedPresentMon apre PresentMon bloccando scrittura, rinomina e cancellazione, controlla che sia
// identico all'originale e lascia il file bloccato finché il chiamante non chiude la maniglia
// (cioè finché PresentMon non è partito): nessuno può sostituirlo in mezzo.
func lockedPresentMon() (string, windows.Handle, error) {
	dir, err := presentMonDir()
	if err != nil {
		return "", 0, err
	}
	p := filepath.Join(dir, "PresentMon.exe")
	open := func() (windows.Handle, error) {
		u, _ := windows.UTF16PtrFromString(p)
		return windows.CreateFile(u, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	}
	check := func(h windows.Handle) bool {
		hs := sha256.New()
		buf := make([]byte, 64*1024)
		for {
			var n uint32
			if err := windows.ReadFile(h, buf, &n, nil); err != nil {
				return false
			}
			if n == 0 {
				break
			}
			hs.Write(buf[:n])
		}
		return hex.EncodeToString(hs.Sum(nil)) == presentMonSHA
	}
	if h, err := open(); err == nil {
		if check(h) {
			return p, h, nil
		}
		windows.CloseHandle(h)
	}
	sum := sha256.Sum256(presentMonExe)
	if hex.EncodeToString(sum[:]) != presentMonSHA {
		return "", 0, errors.New("il misuratore di FPS dentro Tasso è danneggiato")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", 0, err
	}
	tmp := p + ".nuovo"
	_ = togliFileApp(tmp)
	if err := os.WriteFile(tmp, presentMonExe, 0o755); err != nil {
		return "", 0, err
	}
	_ = togliFileApp(p)
	if err := os.Rename(tmp, p); err != nil {
		return "", 0, err
	}
	h, err := open()
	if err != nil {
		return "", 0, err
	}
	if !check(h) {
		windows.CloseHandle(h)
		return "", 0, errors.New("non riesco a preparare il misuratore di FPS")
	}
	return p, h, nil
}

func beep(n int) {
	for i := 0; i < n; i++ {
		pMessageBeep.Call(0xFFFFFFFF)
		time.Sleep(250 * time.Millisecond)
	}
}

// chiudiSessioneFPS ferma la sessione ETW lasciata aperta da un PresentMon fermato a forza.
func chiudiSessioneFPS() {
	pm, lock, err := lockedPresentMon() // di nuovo controllato (impronta) e tenuto bloccato fino all'avvio
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, pm, "--terminate_existing_session", "--session_name", "TassoFPS")
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	c.Dir = filepath.Dir(pm)
	err = c.Start()
	windows.CloseHandle(lock)
	if err == nil {
		_ = c.Wait()
	}
}

func foregroundPid() uint32 {
	h, _, _ := pForegroundWin.Call()
	if h == 0 {
		return 0
	}
	var pid uint32
	pGetWindowPid.Call(h, uintptr(unsafe.Pointer(&pid)))
	return pid
}

// fpsMeasure misura per secs secondi dopo delay secondi, leggendo i dati da PresentMon senza file
// intermedi. prefer = nome del gioco riconosciuto (se c'è), altrimenti vince la finestra con più
// fotogrammi. Il gioco deve restare davanti: se non lo era, la misura non vale.
// P24 (E7-3): la misura automatica del Boost (60 s, 2 minuti dopo l'apertura del gioco) si può fermare:
// quando parte il Test Boost o quando il Boost si spegne. Fermata, non dà risultato e non entra nella
// cronologia come "con Boost" (fpsMeasureCtx).
var (
	misuraAutoMu    sync.Mutex
	misuraAutoN     int
	misuraAutoFerma context.CancelFunc
)

func fpsMisuraAuto(g string) (*fpsResult, error) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	misuraAutoMu.Lock()
	misuraAutoN++
	n := misuraAutoN
	misuraAutoFerma = cancel
	misuraAutoMu.Unlock()
	defer func() {
		misuraAutoMu.Lock()
		if misuraAutoN == n {
			misuraAutoFerma = nil
		}
		misuraAutoMu.Unlock()
	}()
	return fpsMeasureCtx(ctx, 0, 60, true, false, g)
}

// fermaMisuraAuto: ferma la misura automatica in corso (se c'è).
func fermaMisuraAuto() {
	misuraAutoMu.Lock()
	f := misuraAutoFerma
	misuraAutoMu.Unlock()
	if f != nil {
		f()
	}
}

func fpsMeasure(delay, secs int, boosted, beeps bool, prefer string) (*fpsResult, error) {
	return fpsMeasureCtx(context.Background(), delay, secs, boosted, beeps, prefer)
}

// errMisuraFermata (giro 11, G11-01): la misura è stata fermata da fuori (Test Boost fermato da
// "Rimetti tutto com'era", Togli Tasso, Ufficio o Tasso spento): PresentMon si chiude subito.
var errMisuraFermata = errors.New("misura fermata")

// fpsMeasureCtx: come fpsMeasure, ma si ferma subito quando parent viene annullato (niente risultato).
func fpsMeasureCtx(parent context.Context, delay, secs int, boosted, beeps bool, prefer string) (*fpsResult, error) {
	if parent.Err() != nil {
		return nil, errMisuraFermata
	}
	if !fpsMu.TryLock() {
		return nil, errors.New("c'è già una misura in corso")
	}
	defer fpsMu.Unlock()
	pm, lock, err := lockedPresentMon()
	if err != nil {
		return nil, errors.New("Misura FPS non disponibile: " + err.Error() + ".")
	}
	args := []string{"--output_stdout", "--timed", strconv.Itoa(secs), "--terminate_after_timed",
		"--session_name", "TassoFPS", "--stop_existing_session", "--no_console_stats", "--no_track_input"}
	if delay > 0 {
		args = append(args, "--delay", strconv.Itoa(delay))
	}
	for e := range notFpsApp {
		args = append(args, "--exclude", e)
	}
	ctx, cancel := context.WithTimeout(parent, time.Duration(delay+secs+30)*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, pm, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	cmd.Dir = filepath.Dir(pm)
	out, err := cmd.StdoutPipe()
	if err != nil {
		windows.CloseHandle(lock)
		return nil, errors.New("non riesco ad avviare la misura degli FPS")
	}
	var errBuf strings.Builder
	cmd.Stderr = &errBuf
	startErr := cmd.Start()
	windows.CloseHandle(lock)
	if startErr != nil {
		return nil, errors.New("non riesco ad avviare la misura degli FPS")
	}
	done := make(chan struct{})
	// chi è davanti, controllato ogni secondo durante la misura (prima solo due volte: bastava un
	// attimo sbagliato per buttare una misura buona, visto con PC Cafe Simulator il 24/11)
	fg := map[uint32]int{}
	fgTot := 0
	var fgMu sync.Mutex
	go func() {
		defer guard("boost.go:fg")
		select {
		case <-done:
			return
		case <-time.After(time.Duration(delay)*time.Second + 2*time.Second):
		}
		if beeps {
			beep(1) // inizia
		}
		for {
			fgMu.Lock()
			fg[foregroundPid()]++
			fgTot++
			fgMu.Unlock()
			select {
			case <-done:
				return
			case <-time.After(time.Second):
			}
		}
	}()
	res, perr := parsePresentMon(bufio.NewReader(out), prefer)
	_, _ = io.Copy(io.Discard, out)
	werr := cmd.Wait()
	close(done)
	if ctx.Err() != nil {
		// PresentMon fermato per tempo scaduto: la sessione ETW "TassoFPS" sopravvive al processo.
		chiudiSessioneFPS()
	}
	if parent.Err() != nil { // fermata da fuori: niente risultato, niente bip di fine
		return nil, errMisuraFermata
	}
	fgMu.Lock()
	durante := fgTot      // controlli fatti mentre misuravo
	fg[foregroundPid()]++ // ultimo controllo a misura finita: solo un complemento
	fgTot++
	fgMu.Unlock()
	hzAtEnd := gameScreenHz()
	if beeps {
		beep(2) // finita
	}
	if werr != nil && perr != nil {
		var ee *exec.ExitError
		if (errors.As(werr, &ee) && ee.ExitCode() == 6) || strings.Contains(strings.ToLower(errBuf.String()), "access") {
			return nil, errors.New("Windows non mi lascia misurare gli FPS: serve aprire Tasso come amministratore")
		}
		return nil, errors.New("la misura degli FPS si è fermata: riprova")
	}
	if perr != nil {
		return nil, perr
	}
	pidN, _ := strconv.ParseUint(res.pid, 10, 32)
	fgMu.Lock()
	// davanti quasi sempre: il gioco, o un suo processo con lo stesso nome
	// (alcuni giochi hanno un lanciatore e il gioco vero con due numeri diversi)
	davanti := 0
	for pid, n := range fg {
		if (pidN != 0 && pid == uint32(pidN)) || (pid != 0 && strings.EqualFold(safeName(senzaExe(filepath.Base(processPath(pid)))), res.Game)) {
			davanti += n
		}
	}
	// fuori al massimo 2 controlli (o un decimo nelle misure lunghe): con un terzo accettato un
	// alt-tab di 9 secondi su 30 passava, e dietro molti giochi rallentano (misura sbagliata)
	tolti := max(2, fgTot/10)
	if fgTot < 10 {
		tolti = 1 // misura fermata presto: con 4 controlli, 2 fuori sarebbe metà misura
	}
	front := fgTot > 0 && fgTot-davanti <= tolti
	fgMu.Unlock()
	if durante < 3 {
		// troppo pochi controlli per sapere chi era davanti: la misura non vale
		return nil, errors.New("la misura è stata troppo breve per controllare che il gioco fosse davanti: riprova")
	}
	if !front {
		return nil, errors.New("il gioco non era in primo piano durante la misura: tienilo davanti e riprova")
	}
	res.Boost, res.When = boosted, time.Now().Format(time.RFC3339)
	// Il programma con quel numero deve essere ancora il gioco (i numeri dei processi si riusano).
	if pp := processPath(uint32(pidN)); pp != "" && strings.EqualFold(safeName(strings.TrimSuffix(filepath.Base(pp), filepath.Ext(pp))), res.Game) {
		res.path = pp
	}
	res.Hz = hzAtEnd
	// Temperature e memoria video: le leggo subito DOPO la fine della registrazione (il gioco è
	// ancora aperto e caldo). Prima partivano 8 secondi prima della fine: PowerShell e nvidia-smi
	// rubavano tempo al processore e sporcavano l'1% low.
	t := readTemps()
	res.CpuTemp, res.GpuTemp, res.Throttle, res.VramPct = t.cpu, t.gpu, t.throttle, t.vram
	setLastFps(res)
	bMu.Lock()
	s := loadBoost()
	if k := strings.ToLower(res.Game); k != "" {
		s.History[k] = append(s.History[k], res)
		if n := len(s.History[k]); n > 10 {
			s.History[k] = s.History[k][n-10:]
		}
		saveBoost()
	}
	bMu.Unlock()
	return res, nil
}

// parsePresentMon legge il CSV di PresentMon e calcola FPS medi, 1% low e scatti della finestra del
// gioco (prefer) o di quella con più fotogrammi. I tempi tra due fotogrammi valgono per singola
// finestra (swapchain), quindi raggruppo per programma + finestra.
func parsePresentMon(r io.Reader, prefer string) (*fpsResult, error) {
	errNone := errors.New("nessun gioco visto: apri il gioco e tienilo davanti mentre misuro")
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	head, err := cr.Read()
	if err != nil {
		return nil, errNone
	}
	col := map[string]int{}
	for i, h := range head {
		col[strings.TrimSpace(strings.TrimPrefix(h, "\ufeff"))] = i
	}
	ib, okB := col["MsGPUBusy"]
	if !okB {
		ib, okB = col["GPUBusy"]
	}
	ia, ok1 := col["Application"]
	ip, ok2 := col["ProcessID"]
	is, okS := col["SwapChainAddress"]
	// Colonna del tempo tra due fotogrammi: versione attuale, 1.x e 2.x di PresentMon.
	it, ok3 := col["MsBetweenPresents"]
	for _, alt := range []string{"msBetweenPresents", "FrameTime"} {
		if !ok3 {
			it, ok3 = col[alt]
		}
	}
	if !ok1 || !ok2 || !ok3 {
		return nil, errors.New("il misuratore di FPS ha dato un risultato che non conosco")
	}
	type grp struct {
		app, pid string
		ft       []float64
		busy     float64
		busyFt   float64
		nBusy    int
	}
	groups := map[string]*grp{}
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		// G1-N11 (3.3.3): una riga rovinata si salta, ma un errore di lettura (che si ripete per sempre)
		// ferma il ciclo
		var pe *csv.ParseError
		if err != nil && !errors.As(err, &pe) {
			break
		}
		if err != nil || len(rec) <= it || len(rec) <= ia || len(rec) <= ip {
			continue
		}
		app := rec[ia]
		if notFpsApp[strings.ToLower(app)] {
			continue
		}
		v, err := strconv.ParseFloat(rec[it], 64)
		// 0 = primo fotogramma; oltre 2 secondi = pausa, menu o cambio finestra, non uno scatto.
		if err != nil || v <= 0 || v > 2000 {
			continue
		}
		key := rec[ip]
		if okS && len(rec) > is {
			key += "/" + rec[is]
		}
		g := groups[key]
		if g == nil {
			if len(groups) > 500 {
				continue
			}
			g = &grp{app: app, pid: rec[ip]}
			groups[key] = g
		}
		g.ft = append(g.ft, v)
		if okB && len(rec) > ib {
			if b, err := strconv.ParseFloat(rec[ib], 64); err == nil && b >= 0 && b <= 2000 {
				g.busy += b
				g.busyFt += v
				g.nBusy++
			}
		}
	}
	var best *grp
	isPref := func(g *grp) bool {
		return prefer != "" && strings.EqualFold(safeName(senzaExe(g.app)), prefer)
	}
	for _, g := range groups {
		if len(g.ft) < 100 {
			continue
		}
		if best == nil || (isPref(g) && !isPref(best)) || (isPref(g) == isPref(best) && len(g.ft) > len(best.ft)) {
			best = g
		}
	}
	if best == nil {
		return nil, errNone
	}
	res := fpsStats(safeName(senzaExe(best.app)), best.ft)
	res.pid = best.pid
	if best.nBusy > len(best.ft)/2 && best.busyFt > 0 {
		res.GpuBusy = math.Round(math.Min(100, best.busy/best.busyFt*100))
	}
	return res, nil
}

func fpsStats(app string, ft []float64) *fpsResult {
	total := 0.0
	for _, v := range ft {
		total += v
	}
	s := append([]float64(nil), ft...)
	sort.Float64s(s)
	median := s[len(s)/2]
	n := len(s) / 100
	if n < 1 {
		n = 1
	}
	slow := 0.0
	for _, v := range s[len(s)-n:] {
		slow += v
	}
	p5, p95 := s[len(s)*5/100], s[len(s)*95/100]
	stutter := 0
	for _, v := range ft {
		if v > 2*median && v > 1000.0/60 { // sopra i 60 FPS un fotogramma "doppio" non si nota
			stutter++
		}
	}
	round := func(x float64) float64 { return math.Round(x*10) / 10 }
	return &fpsResult{
		Game: app, Seconds: round(total / 1000), Frames: len(ft),
		Avg: round(float64(len(ft)) * 1000 / total), Low1: round(1000 / (slow / float64(n))),
		Stutter: stutter, StutterPM: round(float64(stutter) / (total / 60000)),
		Spread: round((p95 - p5) / median * 100),
	}
}

// fpsCompare: confronto onesto tra una misura senza Boost e una con. Una sola misura di gioco
// libero varia facilmente del 5-10%: soglie larghe ma UGUALI nei due sensi (boostpiu.Giudizio,
// FPS medi ±10%, cali ±15%). Tra le soglie: "nessuna differenza misurabile".
func fpsCompare(a, b *fpsResult) map[string]interface{} {
	out := map[string]interface{}{"sameGame": strings.EqualFold(a.Game, b.Game)}
	if a.Avg <= 0 || b.Avg <= 0 || a.Low1 <= 0 {
		return out
	}
	da := (b.Avg - a.Avg) / a.Avg * 100
	dl := (b.Low1 - a.Low1) / a.Low1 * 100
	out["avgPct"], out["lowPct"] = math.Round(da*10)/10, math.Round(dl*10)/10
	if !strings.EqualFold(a.Game, b.Game) {
		out["verdict"] = "Le due misure sono di giochi diversi: non si possono confrontare."
		return out
	}
	// 3.3.3 (P24, P91): una frase sola, vera, con soglie uguali nei due sensi su FPS medi E cali
	// (boostpiu.Giudizio): un calo è sempre "non aiuta", la frase positiva parla di stabilità, mai di
	// "+X FPS". I numeri veri restano nei "Dettagli". Il tipo va in "esito" (P24-UI, lotto M): finché
	// la pagina non lo legge, mostra "verdict" così com'è.
	hz := b.Hz
	if hz <= 0 {
		hz = a.Hz
	}
	tipo, frase := boostpiu.Giudizio(misuraBoost(a), misuraBoost(b), hz)
	// "tipo" e "rumore" come li legge la pagina (P24-UI, lotto M): con "rumore" la frase positiva è quella
	// sulla stabilità, mai "+X% FPS"
	out["esito"], out["tipo"], out["verdict"], out["hz"], out["rumore"] = tipo, tipo, frase, hz, nil
	out["sopraHz"] = hz > 0 && b.Avg > float64(hz) // la finestra aggiunge "Lo schermo mostra al massimo…"
	out["pct"] = boostpiu.Percentuale(a.Avg, b.Avg)
	out["senzaFps"], out["conFps"] = math.Round(a.Avg), math.Round(b.Avg)
	out["dettagli"] = boostpiu.Dettagli(a.Avg, b.Avg)
	return out
}

// misuraBoost: i numeri di una misura per il giudizio (boostpiu).
func misuraBoost(r *fpsResult) boostpiu.Misura {
	return boostpiu.Misura{Avg: r.Avg, Low1: r.Low1, StutterPM: r.StutterPM}
}

// stessaSeduta (C1A-3): due misure si confrontano solo se fatte a meno di 30 minuti l'una dall'altra e
// con la stessa frequenza dello schermo. Se no, solo i numeri: il giudizio vero lo dà il Test Boost.
func stessaSeduta(a, b *fpsResult) bool {
	if a == nil || b == nil || a.Hz != b.Hz {
		return false
	}
	ta, e1 := time.Parse(time.RFC3339, a.When)
	tb, e2 := time.Parse(time.RFC3339, b.When)
	if e1 != nil || e2 != nil {
		return false
	}
	d := ta.Sub(tb)
	return d <= 30*time.Minute && d >= -30*time.Minute
}

// fpsSummary: per ogni gioco l'ultima misura senza Boost, l'ultima con Boost e il confronto.
func fpsSummary() map[string]interface{} {
	bMu.Lock()
	defer bMu.Unlock()
	out := map[string]interface{}{}
	for k, list := range loadBoost().History {
		var off, on *fpsResult
		for _, r := range list {
			if r.Boost {
				on = r
			} else {
				off = r
			}
		}
		e := map[string]interface{}{"without": off, "with": on, "list": list}
		if off != nil && on != nil && stessaSeduta(off, on) { // C1A-3: misure di momenti diversi, solo i numeri
			e["compare"] = fpsCompare(off, on)
		}
		out[k] = e
	}
	return out
}

// ---------------- Collegamento all'interfaccia ----------------

// bindBoost collega il Boost all'interfaccia (una riga in main.go) e fa ripartire il Boost
// automatico se era acceso.
// Misura FPS (giro 9): le frasi dell'attesa del gioco.
const (
	msgFpsTrovato    = "Gioco trovato: resta in gioco e gioca normalmente. Fra 10 secondi misuro per 30 secondi. Un bip quando inizio, due quando ho finito."
	msgFpsNonTornato = "Non ho trovato il gioco in 20 secondi. Apri il gioco, poi riprova e torna subito nel gioco."
)

func bindBoost(w webview2.WebView) {
	_ = w.Bind("goBoostAll", func() string {
		return async("boostall", func() {
			if m := boostProvaBlocca(); m != "" { // giro 10 (G10-04): Test Boost in corso
				emit("onBoost", map[string]interface{}{"msgs": []string{m}, "state": boostInfo()})
				return
			}
			msgs, ok := boostOnOK()
			emit("onBoost", map[string]interface{}{"msgs": msgs, "state": boostInfo()})
			if ok { // niente sistemazioni se il Boost ha rifiutato (Tasso spento o già acceso)
				// C1A-1 (3.3.3): false = il Boost NON cambia mai da solo la frequenza dello schermo (prima:
				// schermo nero per un attimo a ogni Boost, anche sugli schermi dove non giochi). Resta il
				// consiglio in "Cosa rallenta il gioco" con il pulsante "Sistemalo", che decidi tu.
				fpsAutoFix(false)
			}
		})
	})
	_ = w.Bind("goBoostAllOff", func() string {
		return async("boostoff", func() {
			if m := boostProvaBlocca(); m != "" { // giro 10 (G10-04): Test Boost in corso
				emit("onBoost", map[string]interface{}{"msgs": []string{m}, "state": boostInfo()})
				return
			}
			emit("onBoost", map[string]interface{}{"msgs": boostOff(true), "state": boostInfo()})
		})
	})
	_ = w.Bind("goBoostInfo", func() map[string]interface{} { return boostInfo() })
	_ = w.Bind("goBoostAuto", func(on bool) string { return setBoostAuto(on) })
	_ = w.Bind("goFpsMeasure", func() string {
		return async("fps", func() {
			bMu.Lock()
			s := loadBoost()
			boosted := s.On || s.Auto
			bMu.Unlock()
			// giro 9: premi "Misura FPS" in Tasso, quindi il gioco non è davanti (a schermo intero è ridotto a
			// icona): Tasso aspetta 20 secondi che torni nel gioco; poi, come sempre, 10 s e la misura.
			gioco := aspettaGiocoDavanti(func(m string) {
				emit("onFps", map[string]interface{}{"wait": true, "msg": m})
			}, nil)
			if gioco == "" {
				emit("onFps", map[string]interface{}{"ok": false, "msg": msgFpsNonTornato})
				return
			}
			emit("onFps", map[string]interface{}{"wait": true, "msg": msgFpsTrovato})
			r, err := fpsMeasure(10, 30, boosted, true, safeName(gioco))
			if err != nil {
				emit("onFps", map[string]interface{}{"ok": false, "msg": err.Error()})
				return
			}
			emit("onFps", map[string]interface{}{"ok": true, "result": r, "summary": fpsSummary()})
		})
	})
	_ = w.Bind("goFpsSummary", func() map[string]interface{} { return fpsSummary() })
	// 3.3.2: "Test Boost": 60 s senza e 60 s con il Boost, a gioco aperto (boost_prova.go). Giro 2 (N-08):
	// durante un aggiornamento async risponde "busy": la pagina deve dire di aspettare, non "misura in corso".
	_ = w.Bind("goBoostTest", func() string {
		if updating.Load() {
			return "updating"
		}
		return async("boosttest", boostProva)
	})
	_ = w.Bind("goFpsCheck", func() string {
		return async("fpscheck", func() { emit("onFpsCheck", fpsCheck()) })
	})
	_ = w.Bind("goFpsFixHz", func() string { return async("fpshz", screenHzMax) })
	_ = w.Bind("goFpsKeepHz", func() string { go func() { defer guard("boost.go:screenHzKeep"); screenHzKeep() }(); return "ok" })
	_ = w.Bind("goFpsUndoHz", func() string { go func() { defer guard("boost.go:screenHzUndo"); screenHzUndo(false) }(); return "ok" })
	_ = w.Bind("goFpsFixGpu", func() string { return fpsSetGpu() })
	_ = w.Bind("goFpsDriver", func(id string) string {
		if id != "nvidia" && id != "amd" && id != "intel" {
			return "no"
		}
		return openVendorPage(id)
	})
	boostAutoMigra() // il Boost automatico non c'è più nella finestra: se era acceso lo spengo, in silenzio
	boostRecuperoAvvio()
	if boostOccupato.Load() {
		// 3.3.5: boost.json era occupato (antivirus): appena si legge rifaccio il recupero, se no resterebbe tutto cambiato
		go func() {
			defer guard("boost.go:recupero-dopo")
			for i := 0; i < 120 && boostOccupato.Load(); i++ {
				time.Sleep(5 * time.Second)
				bMu.Lock()
				loadBoost()
				bMu.Unlock()
			}
			if !boostOccupato.Load() {
				boostRecuperoAvvio()
			}
		}()
	}
}

// boostRecuperoAvvio: rimette quello che un Boost di prima (PC spento, Tasso chiuso male) ha lasciato cambiato.
func boostRecuperoAvvio() {
	bMu.Lock()
	st := loadBoost()
	auto, manual := st.Auto, st.On
	daRiaprire := !manual && bGame == "" && len(bClosed) > 0
	piuDaRimettere := !manual && bGame == "" && boostPiuDaRimettere(st)
	modoDaRimettere := !manual && bGame == "" && st.PrevMode != ""
	// P12 (3.3.3): il PC si è spento (o sei uscito da Windows) con il Boost acceso a mano: alla
	// riaccensione si rimette tutto com'era subito, non dopo altri 30 minuti.
	spentoConBoost := manual && bGame == "" && boostDaPrimaDellAccesso(boostScritto, time.Unix(avvioWindows(), 0), oraAccessoWindows())
	// F2-3: Tasso (o il PC) si era fermato a metà Test Boost, in un giro "senza": Boost spento ma le
	// regolazioni per giocare ancora accese. Le rimetto com'erano (se non c'è un gioco aperto).
	cmdsRimasti := !manual && !auto && bGame == "" && len(st.Cmds) > 0
	bMu.Unlock()
	// 3.3.3: Tasso si era chiuso (crash) con il Boost già spento ma la modalità Gaming del Boost ancora
	// accesa: rimetto tutto come "Rimetti com'era" (modalità, priorità, programmi chiusi), se non c'è un
	// gioco aperto. boostOffOpt fa anche quello dei due casi qui sotto, che quindi non partono.
	if (modoDaRimettere || spentoConBoost) && runningGame() == "" && !primoPianoSchermoIntero() {
		piuDaRimettere, daRiaprire = false, false
		go func() {
			defer guard("boost.go:modo-avvio")
			msgs := boostOffOpt(false, true) // keepAuto: la scelta "Boost automatico" resta com'è
			if spentoConBoost {
				msgs = append([]string{"Il PC si era spento con il Boost acceso: l'ho spento e ho rimesso com'era."}, msgs...)
				emit("onBoost", map[string]interface{}{"msgs": msgs, "state": boostInfo()})
			}
		}()
	} else if cmdsRimasti && runningGame() == "" && !primoPianoSchermoIntero() {
		go func() {
			defer guard("boost.go:cmds-avvio")
			conBoostOp(func() { boostCmdsOff() })
		}()
	}
	// 3.3.2: Tasso si era chiuso (crash) con il Boost già spento ma priorità o indicizzazione ancora da
	// rimettere: le rimetto subito (le priorità dei processi chiusi o dopo un riavvio non contano più).
	if piuDaRimettere {
		go func() {
			defer guard("boost.go:piu-avvio")
			bOpMu.Lock()
			defer bOpMu.Unlock()
			boostPiuRipristina()
		}()
	}
	// Tasso si era chiuso (crash) con il Boost già spento ma programmi ancora chiusi: li riapro,
	// se non c'è un gioco aperto (se c'è, lo farà "Rimetti com'era").
	// Un gioco che Tasso non riconosce di solito è a schermo intero: anche lì non riapro niente
	// (Teams o OneDrive aprirebbero una finestra sopra il gioco).
	if riapriAllAvvio(daRiaprire, runningGame() != "", primoPianoSchermoIntero()) {
		go func() {
			defer guard("boost.go:riapri-avvio")
			reopenBackground()
		}()
	}
	// 3.0 → 3.1: la "Modalità gioco automatica" accesa a mano non ha più un suo interruttore
	// (ora c'è il Boost automatico). La passo alle regole della 3.1: resta solo se serve a una
	// potenza scelta per un gioco, altrimenti si spegne (prima non si poteva più spegnere)
	if !auto {
		updateSettings(func(s *Settings) {
			if s.AutoGame && !s.AutoGameTune {
				s.AutoGameTune = true
				autoGameTuneCleanup(s)
			}
		})
	}
	// Il Tasso si era chiuso con il mouse ancora senza accelerazione: lo rimetto com'era.
	if !competitiveGame(safeName(runningGame())) {
		mouseAccelRestore()
	} else {
		startBoostWatcher()
	}
	if auto || manual { // Boost acceso a mano: serve anche per lo spegnimento automatico
		startBoostWatcher()
	}
}
