package main

// Ripristino: la foto di come era il PC prima di Tasso e il modo di rimettere tutto com'era.

import (
	"encoding/json"
	"math"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows/registry"
)

var snapMu sync.Mutex

// ensureSnapshot salva le impostazioni originali di Windows la prima volta che Tasso sta per cambiarle.
// ensureSnapshot salva com'era Windows prima del primo cambio. Restituisce false se non ci
// riesce: in quel caso chi chiama non cambia niente (altrimenti "Rimetti com'era" non potrebbe funzionare).
func ensureSnapshot() bool { return ensureSnapshotDa(false) }

// ensureSnapshotOtt: come ensureSnapshot, per Ottimizza tutto. Se la foto la fa lui lo ricorda
// (SnapshotDaOtt): quando tutte le sue modifiche sono rimesse, la foto non serve più e "Torna
// indietro" non deve mostrare "Impostazioni di Windows" come se restasse qualcosa (P3).
func ensureSnapshotOtt() bool { return ensureSnapshotDa(true) }

func ensureSnapshotDa(ott bool) bool {
	snapMu.Lock()
	defer snapMu.Unlock()
	setMu.Lock()
	has, daOtt := len(settings.Snapshot) > 0, settings.SnapshotDaOtt
	setMu.Unlock()
	if has {
		if !ott && daOtt {
			// un'altra parte di Tasso cambia Windows partendo da questa foto: adesso serve a tutti
			updateSettings(func(s *Settings) { s.SnapshotDaOtt = false })
		}
		return true
	}
	r := runPS(snapshotScript, 2*time.Minute, nil)
	if r.JSON == "" || !json.Valid([]byte(r.JSON)) {
		r = runPS(snapshotScript, 2*time.Minute, nil) // secondo tentativo
		if r.JSON == "" || !json.Valid([]byte(r.JSON)) {
			return false
		}
	}
	messa := false
	ok := updateSettings(func(s *Settings) {
		if len(s.Snapshot) > 0 {
			return // c'è già quella vera (per esempio dal file ricaricato): non la sostituisco
		}
		// i valori messi da Ottimizza tutto o dal passo Privacy diventano il loro com'era vero
		s.Snapshot = json.RawMessage(fotoConPrimaVera(r.JSON))
		s.SnapshotAt = time.Now().Format("2006-01-02 15:04")
		s.SnapshotDaOtt = ott
		messa = true
	})
	if !ok {
		// P11 (3.3.3, E5-1): settings.json non si è scritto (disco pieno, file bloccato). La foto vivrebbe
		// solo in memoria: se Tasso si chiude, al giro dopo se ne farebbe una di un Windows già cambiato.
		// Tolgo quella appena messa e rispondo false: chi chiama non cambia niente.
		if messa {
			rimettiInMemoria(func(s *Settings) { s.Snapshot, s.SnapshotAt, s.SnapshotDaOtt = nil, "", false })
		}
		return false
	}
	return true
}

// fotoSoloOttDaTogliere: la regola di togliFotoSoloOtt (foto fatta solo da Ottimizza, niente di
// Ottimizza o della Privacy ancora da rimettere).
func fotoSoloOttDaTogliere(daOtt bool, attiveOtt, attivePrivacy int) bool {
	return daOtt && attiveOtt == 0 && attivePrivacy == 0
}

// togliFotoSoloOtt (P3): la foto fatta da Ottimizza tutto, che nessun'altra parte di Tasso ha usato,
// si toglie quando non resta niente di suo da rimettere (né di Ottimizza né della Privacy). Così
// dopo "Rimetti com'era tutto" in "Torna indietro" non resta la riga "Impostazioni di Windows".
// Restituisce true se l'ha tolta.
func togliFotoSoloOtt() bool {
	setMu.Lock()
	daOtt := settings.SnapshotDaOtt && len(settings.Snapshot) > 0
	setMu.Unlock()
	if !daOtt || !fotoSoloOttDaTogliere(daOtt, attiveOtt(), privacyAttive()) {
		return false
	}
	snapMu.Lock()
	defer snapMu.Unlock()
	tolta := false
	updateSettings(func(s *Settings) {
		if s.SnapshotDaOtt {
			s.Snapshot, s.SnapshotAt, s.SnapshotDaOtt = nil, "", false
			tolta = true
		}
	})
	return tolta
}

// rimettiIniHWiNFOHook (C1A-13): rimettiIniHWiNFOUtente del lotto F (hwinfo_ini_windows.go). Finché i
// rami non sono uniti la funzione qui non c'è: dopo l'unione basta una riga in un file qualsiasi,
//
//	func init() { rimettiIniHWiNFOHook = rimettiIniHWiNFOUtente }
//
// (o chiamarla direttamente in rimettiHWiNFOMsgs). nil = niente da fare.
var rimettiIniHWiNFOHook func() (rimessi, rimasti int)

// rimettiHWiNFOMsgs: le frasi di "Rimetti tutto com'era" per le impostazioni di HWiNFO.
func rimettiHWiNFOMsgs() []string {
	if rimettiIniHWiNFOHook == nil {
		return nil
	}
	rimessi, rimasti := rimettiIniHWiNFOHook()
	var m []string
	if rimessi > 0 {
		m = append(m, "Impostazioni di HWiNFO rimesse com'erano.")
	}
	if hwIniRotto.Load() {
		m = append(m, "Il file di Tasso con le impostazioni di prima di HWiNFO è rovinato: non le ho potute rimettere. Controllale tu nelle Impostazioni di HWiNFO.")
	} else if rimasti > 0 {
		m = append(m, "HWiNFO è aperto: le sue impostazioni le rimetto dopo che lo chiudi (premi di nuovo \"Rimetti tutto com'era\").")
	}
	return m
}

// rememberStartup ricorda com'era un programma all'avvio prima del primo cambio fatto da Tasso.
// P11 (3.3.3, E5-2): false = com'era non si è salvato su disco (chi chiama non deve cambiare niente);
// in memoria si toglie quello appena messo.
func rememberStartup(scope, name string, newState bool) bool {
	id := scope + "|" + name
	messo := false
	ok := updateSettings(func(s *Settings) {
		if s.StartupOrig == nil {
			s.StartupOrig = map[string]bool{}
		}
		if _, ok := s.StartupOrig[id]; !ok {
			s.StartupOrig[id] = !newState
			messo = true
		}
	})
	if !ok && messo {
		rimettiInMemoria(func(s *Settings) { delete(s.StartupOrig, id) })
	}
	return ok
}

// restoreOriginal rimette le impostazioni di Windows com'erano prima di Tasso.
// ok = false se non ha potuto rimettere tutto (Tasso occupato, script non arrivato alla fine, un
// programma all'avvio o Ottimizza tutto che non tornano). nulla = non c'era niente da rimettere
// (F14-3: allora la finestra non scrive "Fatto: impostazioni rimesse com'erano").
func restoreOriginal() (msgs []string, ok, nulla bool) {
	e := restoreOriginalEsito()
	// giro 15 (G15-01): turbo della Silenziosa, porte USB, regolazioni per giocare, Privacy o Boost non
	// tornati non fermavano niente: la finestra diceva anche "Fatto: impostazioni rimesse com'erano" e,
	// con "e metti in pausa", spegneva Tasso. Adesso contano in ok (Tasso resta acceso e si può riprovare).
	// G15-02: solo se "Rimetti tutto" è partito davvero (con una pulizia in corso non ha toccato niente:
	// dire "Windows non ha lasciato rimettere…" sarebbe falso)
	var resto []string
	if e.partito {
		resto = restoQualcosaDaRimettere(e.msgs)
		e.msgs, e.nulla = restoNeiMessaggi(e.msgs, resto, e.nulla)
	}
	return e.msgs, e.ok && len(e.avvioNo) == 0 && e.ottOK && len(resto) == 0, e.nulla
}

// restoNeiMessaggi (giro 15, G15-02): ogni cosa non tornata si dice una volta (se il suo passo non l'ha
// già detto, per esempio le regolazioni per giocare, che non lo dicevano mai, o lo script della Silenziosa
// che non è partito); e se è rimasto qualcosa non si dice più "non c'è niente da rimettere".
func restoNeiMessaggi(msgs, resto []string, nulla bool) ([]string, bool) {
	if len(resto) == 0 {
		return msgs, nulla
	}
	if nulla {
		msgs, nulla = nil, false // c'era solo "Tasso non ha ancora cambiato impostazioni di Windows…"
	}
	for _, m := range resto {
		if !giaDettoRimasto(msgs, m) {
			msgs = append(msgs, m)
		}
	}
	return msgs, nulla
}

// giaDettoRimasto: la frase m (o quella del suo passo che dice la stessa cosa) è già tra i messaggi.
func giaDettoRimasto(msgs []string, m string) bool {
	simili := map[string][]string{
		msgUsbAudioRimasto: {"Non sono riuscito a rimettere il risparmio energetico delle porte USB"},
		msgPrivacyRimasta:  {"Privacy: "},
		msgBoostRimasto:    {"Qualcosa non si è potuto rimettere"},
	}[m]
	for _, x := range msgs {
		if x == m {
			return true
		}
		for _, p := range simili {
			if strings.HasPrefix(x, p) {
				return true
			}
		}
	}
	return false
}

// restoQualcosaDaRimettere (giro 15, G15-01): dopo "Rimetti tutto com'era", cosa non è tornato e non
// era già contato in ok (valoriDiPrimaRimasti più il Boost che chiede di premere di nuovo).
func restoQualcosaDaRimettere(msgs []string) []string {
	r := valoriDiPrimaRimasti()
	// 3.3.3: le regolazioni per giocare non spente da gamingResetAll (anche senza copia di com'era)
	if hasStr(msgs, msgGiocoRimasto) && !hasStr(r, msgGiocoRimasto) {
		r = append(r, msgGiocoRimasto)
	}
	for _, m := range msgs {
		if strings.HasPrefix(m, "Qualcosa non si è potuto rimettere") {
			r = append(r, msgBoostRimasto)
			break
		}
	}
	return r
}

// restoreOriginalDett: come restoreOriginal, ma i programmi all'avvio che non sono tornati com'erano
// non contano in ok: vengono restituiti a parte (avvioNo), così "Togli Tasso dal PC" può avvisare e
// andare avanti invece di bloccarsi per sempre (un criterio di gruppo può impedire di rimetterli).
// Neanche Ottimizza tutto conta in ok (lo rimette da solo, e se non torna non blocca mai).
func restoreOriginalDett() (msgs []string, ok bool, avvioNo []string) {
	e := restoreOriginalEsito()
	return e.msgs, e.ok, e.avvioNo
}

// esitoRimetti: com'è andato "Rimetti tutto com'era".
type esitoRimetti struct {
	msgs    []string
	ok      bool     // impostazioni di Windows e giochi rimessi (senza avvio e Ottimizza)
	avvioNo []string // programmi all'avvio non tornati com'erano
	ottOK   bool     // Ottimizza tutto: tutto rimesso (o niente da rimettere)
	nulla   bool     // non c'era niente da rimettere
	partito bool     // giro 15 (G15-02): è partito davvero (non c'era una pulizia in corso)
}

func restoreOriginalEsito() esitoRimetti {
	e := esitoRimetti{ottOK: true}
	e.msgs, e.ok, e.avvioNo = restoreOriginalDentro(&e.ottOK, &e.nulla, &e.partito)
	return e
}

func restoreOriginalDentro(ottOK, nulla, partito *bool) (msgs []string, ok bool, avvioNo []string) {
	if !claimRun() {
		return []string{"Sta girando una pulizia: aspetta che finisca, poi rimetti com'era."}, false, nil
	}
	defer releaseRun()
	*partito = true
	modoScelte.Add(1)
	profileForget()
	// Prima del modeMu (ordine dei blocchi: bOpMu poi modeMu): se il Boost ha cambiato qualcosa
	// (programmi chiusi, scheda video, mouse, modalità) lo rimetto anche qui.
	provaFermaPerRimettiTutto()                 // giro 11 (G11-01): ferma subito il Test Boost, che non riaccende il Boost
	msgs = append(msgs, rimettiHWiNFOMsgs()...) // C1A-13 (lotto F): impostazioni di HWiNFO dell'utente
	if boostDaRimettere() {
		msgs = append(msgs, boostOff(true)...)
	}
	modeMu.Lock()
	defer modeMu.Unlock()
	// 3.3.3: prima la Modalità riunione (rimette com'era prima della riunione), poi la foto: se restava accesa,
	// a fine chiamata rimetteva le notifiche e il piano della modalità di Tasso appena tolta.
	// 3.3.3 (RIC1): e lo dico (prima si spegneva senza dirlo); se non si spegne, non conta come riuscito
	riunNo := 0
	if accesa, spenta, nota := riunioneSpegniSeAccesa("Rimetti tutto"); accesa {
		switch {
		case !spenta:
			riunNo = 1
			msgs = append(msgs, msgRiunioneNonSpenta)
		case nota != "":
			msgs = append(msgs, nota)
		default:
			msgs = append(msgs, msgRiunioneSpenta)
		}
	}
	msgs = append(msgs, silenziosaRimetti()...) // 3.3.2: turbo e ricerca di Windows (silenziosa.go)
	setMu.Lock()
	snap := append(json.RawMessage(nil), settings.Snapshot...)
	orig := map[string]bool{}
	for k, v := range settings.StartupOrig {
		orig[k] = v
	}
	setMu.Unlock()
	// una foto fatta dopo Ottimizza tutto o la Privacy (anche con una versione di prima): i valori di
	// Tasso diventano il loro com'era vero, finché le voci sono ancora attive (prima di rimetterle)
	if len(snap) > 0 {
		snap = json.RawMessage(fotoConPrimaVera(string(snap)))
	}

	setMu.Lock()
	var tuned []string
	for id := range settings.GameTunes {
		tuned = append(tuned, id)
	}
	hasCmds := len(settings.GamingCmds) > 0
	setMu.Unlock()
	if hasCmds {
		gm, gok := gamingResetAll()
		msgs = append(msgs, gm...)
		if !gok { // 3.3.3: anche un comando senza copia di com'era (versioni di prima) che non si spegne
			msgs = append(msgs, msgGiocoRimasto)
		}
	}
	msgs = append(msgs, restoreUsbAudio()...)
	// Ottimizza tutto (3.2): anche le sue modifiche. Se qualcuna non torna lo dico, ma non blocca
	// (si riprova dalla sua pagina; "Togli Tasso" la mette con le copie di sicurezza)
	ottMsgs, ottTutto := msgRimettiOtt()
	*ottOK = ottTutto
	if ottTutto {
		msgs = append(msgs, ottMsgs...)
	}
	// poi il passo Privacy (i valori che tiene lui Ottimizza li ha lasciati), prima della foto
	msgs = append(msgs, privacyRimettiTutto()...)
	busy, iniNo, regNo := 0, 0, 0
	for _, id := range tuned {
		if gameTuneBusy(id) {
			busy++
			continue
		}
		// 3.3.3: file della grafica o valori del registro non rimessi: lo dico, e non conta come riuscito
		switch gameTuneUndoQuiet(id, false) {
		case "!ini":
			iniNo++
		case "!reg":
			regNo++
		}
	}
	if len(tuned) > busy+iniNo+regNo {
		msgs = append(msgs, "Regolazioni dei giochi tolte.")
	}
	if iniNo > 0 {
		msgs = append(msgs, msgIniNonRimesso)
	}
	if regNo > 0 {
		msgs = append(msgs, msgRegGiocoNonRimesso)
	}
	if busy > 0 {
		msgs = append(msgs, "Un gioco regolato è aperto: chiudilo e premi di nuovo per togliere anche la sua regolazione.")
	}
	if len(snap) == 0 && len(orig) == 0 {
		if !ottTutto {
			msgs = append(msgs, ottMsgs...)
		}
		if len(msgs) > 0 {
			return msgs, busy+iniNo+regNo+riunNo == 0, nil // 3.3.3: ok solo se tutte le regolazioni sono tornate davvero (e la Modalità riunione)
		}
		*nulla = true
		return []string{"Tasso non ha ancora cambiato impostazioni di Windows: non c'è niente da rimettere."}, true, nil
	}
	snapOK := true
	if len(snap) > 0 {
		snapOK = runRestoreScript(snap, func(m string) { msgs = append(msgs, m) })
		if !snapOK {
			msgs = append(msgs, "Non sono riuscito a rimettere tutte le impostazioni di Windows: le tengo salvate, così puoi riprovare.")
		}
	}
	if snapOK {
		msgs = append(msgs, togliPianoCreato()...) // dopo la foto: il piano di prima è di nuovo quello attivo
	}
	n := 0
	var falliti []string         // nomi da mostrare all'utente
	rimasti := map[string]bool{} // quelli da riprovare la prossima volta
	for id, enabled := range orig {
		parts := strings.SplitN(id, "|", 2)
		if len(parts) != 2 || !scopeAvvioNoto(parts[0]) {
			continue // voce rovinata: non la riprovo per sempre
		}
		r := runPSArgs(startupSetScript, map[string]interface{}{"scope": parts[0], "name": parts[1], "enable": enabled}, time.Minute, nil)
		if !startupRimessoOK(r) {
			falliti = append(falliti, nomeProgrammaAvvio(parts[1]))
			rimasti[id] = enabled
			continue
		}
		n++
	}
	if n > 0 && len(falliti) == 0 {
		msgs = append(msgs, "Programmi all'avvio rimessi com'erano.")
	}
	if len(falliti) > 0 {
		msgs = append(msgs, msgAvvioFalliti(falliti))
	}
	updateSettings(func(s *Settings) {
		if snapOK {
			s.Snapshot = nil
			s.SnapshotAt = ""
			s.SnapshotDaOtt = false
			s.Mode = "originale"
		}
		s.StartupOrig = nil
		if len(rimasti) > 0 {
			s.StartupOrig = rimasti // li tengo: premendo di nuovo "Rimetti com'era" riprovo
		}
	})
	if !ottTutto {
		// F04-2: le voci di Ottimizza tutto che una modalità di Tasso teneva: adesso la modalità è
		// tornata com'era, quindi riprovo (si chiudono, o si rimettono se hanno ancora il valore di Tasso)
		if m, ok := msgRimettiOtt(); m != nil || ok {
			ottMsgs = m
			*ottOK = ok // esito vero dopo il secondo tentativo (conta in ok di restoreOriginal)
		}
		msgs = append(msgs, ottMsgs...)
	}
	return msgs, snapOK && busy+iniNo+regNo+riunNo == 0, falliti // 3.3.3: anche ini e registro dei giochi, e la Modalità riunione
}

// togliPianoCreato (F20-15): il piano "Prestazioni elevate" che Tasso ha aggiunto quando mancava
// (powercfg -duplicatescheme in steps.go, ricordato in HKLM\SOFTWARE\Tasso\PianoCreato) si toglie,
// se non è quello in uso. Se è in uso resta, e si riprova la prossima volta.
func togliPianoCreato() []string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Tasso`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()
	g, _, err := k.GetStringValue("PianoCreato")
	if err != nil {
		return nil
	}
	if !snapGUID.MatchString(g) {
		_ = k.DeleteValue("PianoCreato") // valore strano: non lo uso
		return nil
	}
	pc := filepath.Join(sistema32(), "powercfg.exe")
	if out, err := runHidden(pc, "/getactivescheme"); err != nil || strings.Contains(strings.ToLower(out), strings.ToLower(g)) {
		return nil // è quello in uso (o non lo so): non lo tolgo adesso
	}
	if _, err := runHidden(pc, "/query", g); err != nil {
		_ = k.DeleteValue("PianoCreato") // non c'è più
		return nil
	}
	if _, err := runHidden(pc, "/delete", g); err != nil {
		return []string{"Non sono riuscito a togliere il piano energetico \"Prestazioni elevate\" aggiunto da Tasso: se vuoi, toglilo tu in Pannello di controllo > Opzioni risparmio energia."}
	}
	_ = k.DeleteValue("PianoCreato")
	return []string{"Piano energetico \"Prestazioni elevate\" aggiunto da Tasso: tolto."}
}

// 3.3.3 (RIC1): "Rimetti tutto com'era" e Torna indietro > Impostazioni di Windows con la Modalità riunione
// accesa (riunioneSpegniSeAccesa, steps_office3.go). Testi nuovi: TESTI-NUOVI-G1.
const (
	msgRiunioneSpenta    = "Modalità riunione spenta: rimesso com'era prima della chiamata."
	msgRiunioneNonSpenta = "Non sono riuscito a spegnere la Modalità riunione: passa alla modalità Ufficio e, in Risolvi un problema, premi di nuovo \"Modalità riunione\"."
)

// Risparmio energetico delle porte USB cambiato da "L'audio gracchia": il valore di prima sta in
// HKCU\Software\Tasso\AudioUSB (nome = GUID del piano energetico, valore = numero di prima).
const (
	usbAudioKey = `Software\Tasso\AudioUSB`
	usbSubGUID  = "2a737441-1930-4402-8d77-b2bebba308a3"
	usbSetGUID  = "48e6b7a6-50f5-4782-a5d4-53bb8f07e226"
)

// restoreUsbAudio rimette il risparmio energetico delle porte USB com'era prima di Tasso.
// Il registro dell'utente lo può scrivere chiunque: accetto solo GUID veri e i valori 0 o 1.
func restoreUsbAudio() []string {
	k, err := registry.OpenKey(registry.CURRENT_USER, usbAudioKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return nil
	}
	names, _ := k.ReadValueNames(50)
	done, failed := 0, 0
	for _, n := range names {
		v, _, err := k.GetIntegerValue(n)
		if err != nil || !snapGUID.MatchString(n) || v > 1 {
			_ = k.DeleteValue(n) // valore strano: non lo uso
			continue
		}
		if _, err := runHidden("powercfg.exe", "/query", n); err != nil {
			_ = k.DeleteValue(n) // il piano energetico non c'è più
			continue
		}
		if _, err := runHidden("powercfg.exe", "/setacvalueindex", n, usbSubGUID, usbSetGUID, strconv.FormatUint(v, 10)); err != nil {
			failed++ // lo tengo salvato per riprovare
			continue
		}
		_ = k.DeleteValue(n)
		done++
	}
	rest, _ := k.ReadValueNames(1)
	k.Close()
	if len(rest) == 0 {
		_ = registry.DeleteKey(registry.CURRENT_USER, usbAudioKey)
	}
	var msgs []string
	if done > 0 {
		_, _ = runHidden("powercfg.exe", "/setactive", "SCHEME_CURRENT")
		msgs = append(msgs, "Risparmio energetico delle porte USB: rimesso com'era.")
	}
	if failed > 0 {
		msgs = append(msgs, "Non sono riuscito a rimettere il risparmio energetico delle porte USB: riprova.")
	}
	return msgs
}

// runRestoreScript rimette la foto delle impostazioni e dice se lo script è arrivato davvero alla fine.
func runRestoreScript(snap json.RawMessage, onMsg func(string)) bool {
	args := sanitizeSnapshot(snap)
	if args == nil {
		return false
	}
	args["aBatteria"] = onBattery() // P13: quale modalità rimettere (caricatore o batteria)
	ok := false
	r := runPSArgs(restoreScript, args, 3*time.Minute, func(m string) {
		if m == "RESTORE_OK" {
			ok = true
			return
		}
		if onMsg != nil {
			onMsg(m)
		}
	})
	return ok && r.Err == nil
}

func restoreAndMaybePause(pause bool) string {
	return async("restore", func() {
		msgs, ok, nulla := restoreOriginal()
		// Se non ha rimesso tutto, Tasso resta acceso: spento non potrebbe più avvisarti.
		paused := pause && ok
		if paused {
			if r := setPaused(true); strings.HasPrefix(r, "ok:") {
				msgs = append(msgs, strings.TrimPrefix(r, "ok:")) // un'attività pianificata non si è tolta: lo dico
			} else if r != "ok" {
				paused = false // non salvato: Tasso resta acceso
				msgs = append(msgs, r)
			}
		}
		// fin331-17: la traccia per il tecnico (logs\rimetti.txt), anche quando non è tornato tutto
		cosa := "Rimetti tutto com'era prima di Tasso"
		if nulla {
			cosa += " (non c'era niente da rimettere)"
		} else if paused {
			cosa += " e metti in pausa"
		}
		scriviRimetti(cosa, ok, msgs)
		// "nulla": non c'era niente da rimettere, quindi la finestra non scrive "Fatto: rimesse" (F14-3)
		emit("onRestoreDone", map[string]interface{}{"msgs": msgs, "ok": ok, "nulla": nulla, "paused": paused, "settings": getSettings()})
	})
}

const snapshotScript = `
function Q([string]$scheme, [string]$sub, [string]$set) {
  # 3.3.5: /qh mostra anche le voci nascoste (il limite del processore su alcuni portatili)
  foreach ($q in @('/query', '/qh')) {
    $o = powercfg $q $scheme $sub $set 2>$null
    if ($LASTEXITCODE -ne 0 -or -not $o) { continue }
    $hex = @([regex]::Matches(($o -join ' '), '0x[0-9a-fA-F]{8}') | ForEach-Object { $_.Value })
    if ($hex.Count -ge 2) { return @([Convert]::ToInt64($hex[$hex.Count - 2], 16), [Convert]::ToInt64($hex[$hex.Count - 1], 16)) }
  }
  return $null
}
function RV([string]$path, [string]$name) {
  try {
    $k = Get-Item -LiteralPath $path -ErrorAction Stop
    $v = $k.GetValue($name, $null)
    if ($v -eq $null) { return [ordered]@{ path = $path; name = $name; exists = $false } }
    return [ordered]@{ path = $path; name = $name; exists = $true; value = $v; kind = $k.GetValueKind($name).ToString() }
  } catch { return [ordered]@{ path = $path; name = $name; exists = $false } }
}
$guidRx = '[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}'
$active = [regex]::Match(((powercfg /getactivescheme) -join ' '), $guidRx).Value
$schemes = New-Object System.Collections.ArrayList
$seen = @{}
foreach ($g in @($active, '381b4222-f694-41f0-9685-ff5bb260df2e', '8c5e7fda-e8bf-4a96-9a85-a6e23a8c635c', 'a1841308-3541-4fab-bc81-f71556f20b4a')) {
  if (-not $g -or $seen.ContainsKey($g.ToLower())) { continue }
  $seen[$g.ToLower()] = $true
  $cpu = Q $g 'SUB_PROCESSOR' 'PROCTHROTTLEMAX'
  $video = Q $g 'SUB_VIDEO' 'VIDEOIDLE'; $sleep = Q $g 'SUB_SLEEP' 'STANDBYIDLE'
  if ($cpu -eq $null -and $video -eq $null -and $sleep -eq $null) { continue }  # 3.3.5: un valore che non si legge non fa perdere gli altri
  [void]$schemes.Add([ordered]@{ guid = $g; cpu = $cpu; video = $video; sleep = $sleep })
}
$ps = 'HKLM:\SYSTEM\CurrentControlSet\Control\Power\User\PowerSchemes'
$ovAc = ''; $ovDc = ''
try { $pk = Get-Item -LiteralPath $ps -ErrorAction Stop; $ovAc = [string]$pk.GetValue('ActiveOverlayAcPowerScheme', ''); $ovDc = [string]$pk.GetValue('ActiveOverlayDcPowerScheme', '') } catch {}
$ovAc = Get-OverlayVero 'AC' $ovAc; $ovDc = Get-OverlayVero 'DC' $ovDc
$cdm = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\ContentDeliveryManager'
$reg = New-Object System.Collections.ArrayList
$list = @(
  @('HKCU:\Software\Microsoft\Windows\CurrentVersion\PushNotifications', 'ToastEnabled'),
  @('HKCU:\Software\Microsoft\GameBar', 'AutoGameModeEnabled'),
  @('HKCU:\Control Panel\Mouse', 'MouseSpeed'),
  @('HKCU:\Control Panel\Mouse', 'MouseThreshold1'),
  @('HKCU:\Control Panel\Mouse', 'MouseThreshold2'),
  @('HKCU:\Software\Microsoft\Windows\CurrentVersion\AdvertisingInfo', 'Enabled'),
  @('HKCU:\Software\Microsoft\Windows\CurrentVersion\Privacy', 'TailoredExperiencesWithDiagnosticDataEnabled'),
  @('HKCU:\Software\Microsoft\Windows\CurrentVersion\Explorer\Advanced', 'ShowSyncProviderNotifications'),
  @('HKCU:\Software\Microsoft\Windows\CurrentVersion\Explorer\Advanced', 'Start_IrisRecommendations'),
  @('HKCU:\Software\Policies\Microsoft\Windows\Explorer', 'DisableSearchBoxSuggestions'),
  @('HKLM:\SOFTWARE\Policies\Microsoft\Windows\DataCollection', 'AllowTelemetry'),
  @('HKCU:\Software\Microsoft\Input\TIPC', 'Enabled'),
  @('HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion\SystemRestore', 'SystemRestorePointCreationFrequency')
)
foreach ($n in @('SilentInstalledAppsEnabled','SystemPaneSuggestionsEnabled','SoftLandingEnabled','SubscribedContent-338388Enabled','SubscribedContent-338389Enabled','SubscribedContent-338393Enabled','SubscribedContent-353694Enabled','SubscribedContent-353696Enabled','SubscribedContent-310093Enabled')) { $list += ,@($cdm, $n) }
foreach ($e in $list) { [void]$reg.Add((RV $e[0] $e[1])) }
$o = [ordered]@{ active = $active; overlayAc = $ovAc; overlayDc = $ovDc; schemes = @($schemes); reg = @($reg) }
[Console]::Out.WriteLine('JSON ' + (ConvertTo-Json -InputObject $o -Compress -Depth 5))
`

const restoreScript = `
# F20-9: ogni comando si controlla (exit code di powercfg, valore riletto dal registro). RESTORE_OK
# solo se è tornato tutto: se no la foto resta salvata e si può riprovare.
$bad = @{ p = 0; r = 0 } # tabella: la funzione PC la cambia anche dentro altri blocchi
function PC([string[]]$x) { & powercfg @x 2>$null | Out-Null; if ($LASTEXITCODE -ne 0) { $bad.p++ } }
foreach ($s in @($A.schemes)) {
  $g = [string]$s.guid
  if (-not $g) { continue }
  # un piano che non c'è più (cancellato nel frattempo) non ha niente da rimettere
  powercfg /query $g 2>$null | Out-Null
  if ($LASTEXITCODE -ne 0) { continue }
  if ($s.cpu)   { PC @('/setacvalueindex', $g, 'SUB_PROCESSOR', 'PROCTHROTTLEMAX', [string]$s.cpu[0]); PC @('/setdcvalueindex', $g, 'SUB_PROCESSOR', 'PROCTHROTTLEMAX', [string]$s.cpu[1]) }
  if ($s.video) { PC @('/setacvalueindex', $g, 'SUB_VIDEO', 'VIDEOIDLE', [string]$s.video[0]); PC @('/setdcvalueindex', $g, 'SUB_VIDEO', 'VIDEOIDLE', [string]$s.video[1]) }
  if ($s.sleep) { PC @('/setacvalueindex', $g, 'SUB_SLEEP', 'STANDBYIDLE', [string]$s.sleep[0]); PC @('/setdcvalueindex', $g, 'SUB_SLEEP', 'STANDBYIDLE', [string]$s.sleep[1]) }
}
if ($A.active) {
  powercfg /query ([string]$A.active) 2>$null | Out-Null
  if ($LASTEXITCODE -eq 0) { PC @('/setactive', [string]$A.active) }
}
# P13 (3.3.3): la modalità si ricorda separata per caricatore e batteria; powercfg cambia quella della
# fonte di adesso; l'altra la rimette Set-OverlayAltroLato (3.3.5)
$ov = [string]$A.overlayAc
$altro = [string]$A.overlayDc; $lato = 'DC'
if ($A.aBatteria) { $ov = [string]$A.overlayDc; $altro = [string]$A.overlayAc; $lato = 'AC' }
if (-not $altro) { $altro = '00000000-0000-0000-0000-000000000000' }
Set-OverlayAltroLato $lato $altro
if (-not $ov) { $ov = '00000000-0000-0000-0000-000000000000' }
powercfg /overlaysetactive $ov 2>$null | Out-Null
if ($bad.p -eq 0) { Say 'Piano energetico, processore, schermo e sospensione: rimessi com''erano.' }
else { Say 'Piano energetico, processore, schermo e sospensione: non sono riuscito a rimetterli tutti com''erano.' }
foreach ($r in @($A.reg)) {
  $path = [string]$r.path; $name = [string]$r.name
  if (-not $path -or -not $name) { continue }
  if ($r.exists) {
    $kind = [string]$r.kind
    if ($kind -ne 'String' -and $kind -ne 'DWord' -and $kind -ne 'QWord' -and $kind -ne 'ExpandString') { continue }
    if (-not (Test-Path -LiteralPath $path)) { New-Item -Path $path -Force | Out-Null }
    $val = $r.value
    if ($kind -eq 'DWord') { $val = [int]$val } elseif ($kind -eq 'QWord') { $val = [long]$val } else { $val = [string]$val }
    New-ItemProperty -LiteralPath $path -Name $name -Value $val -PropertyType $kind -Force | Out-Null
    $ora = $null; try { $ora = (Get-Item -LiteralPath $path -ErrorAction Stop).GetValue($name, $null, 'DoNotExpandEnvironmentNames') } catch {}
    if ($ora -eq $null -or [string]$ora -ne [string]$val) { $bad.r++ }
  } else {
    if (Test-Path -LiteralPath $path) {
      Remove-ItemProperty -LiteralPath $path -Name $name -ErrorAction SilentlyContinue
      $ora = $null; try { $ora = (Get-Item -LiteralPath $path -ErrorAction Stop).GetValue($name, $null, 'DoNotExpandEnvironmentNames') } catch {}
      if ($ora -ne $null) { $bad.r++ }
    }
  }
}
if ($bad.r -eq 0) { Say 'Notifiche, Modalità Gioco e privacy: rimesse com''erano.' }
else { Say 'Notifiche, Modalità Gioco e privacy: alcune impostazioni non sono tornate com''erano (forse le decide un criterio dell''ufficio).' }
try {
  $m = Get-Item -LiteralPath 'HKCU:\Control Panel\Mouse'
  $t1 = [int]$m.GetValue('MouseThreshold1', '6'); $t2 = [int]$m.GetValue('MouseThreshold2', '10'); $sp = [int]$m.GetValue('MouseSpeed', '1')
  $sig = '[DllImport("user32.dll")] public static extern bool SystemParametersInfo(int a, int b, int[] c, int d);'
  Add-Type -MemberDefinition $sig -Name SPI -Namespace TassoMouseRestore | Out-Null
  [void][TassoMouseRestore.SPI]::SystemParametersInfo(4, 0, [int[]]($t1, $t2, $sp), 3)
  Say 'Mouse: rimesso com''era.'
} catch {}
if ($bad.p -eq 0 -and $bad.r -eq 0) {
  Remove-Item -Path 'HKCU:\Software\Tasso\PrimaDelleModalita' -Recurse -Force -ErrorAction SilentlyContinue
  Remove-Item -Path 'HKCU:\Software\Tasso\PrimaDelProfilo' -Recurse -Force -ErrorAction SilentlyContinue
  Say 'RESTORE_OK'
}
`

// ---------------- Controllo della foto prima di rimetterla ----------------

// La foto sta in settings.json, che un programma normale (senza permessi) può modificare.
// Prima di rimetterla da amministratore tengo solo quello che snapshotScript salva davvero:
// le chiavi del registro del suo elenco, GUID veri per i piani energetici e numeri per powercfg.
// Qualsiasi altra chiave o valore scritto nel file viene ignorato.

var snapGUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

var snapRegAllowed = func() map[string]bool {
	cdm := `HKCU:\Software\Microsoft\Windows\CurrentVersion\ContentDeliveryManager`
	list := [][2]string{
		{`HKCU:\Software\Microsoft\Windows\CurrentVersion\PushNotifications`, "ToastEnabled"},
		{`HKCU:\Software\Microsoft\GameBar`, "AutoGameModeEnabled"},
		{`HKCU:\Control Panel\Mouse`, "MouseSpeed"},
		{`HKCU:\Control Panel\Mouse`, "MouseThreshold1"},
		{`HKCU:\Control Panel\Mouse`, "MouseThreshold2"},
		{`HKCU:\Software\Microsoft\Windows\CurrentVersion\AdvertisingInfo`, "Enabled"},
		{`HKCU:\Software\Microsoft\Windows\CurrentVersion\Privacy`, "TailoredExperiencesWithDiagnosticDataEnabled"},
		{`HKCU:\Software\Microsoft\Windows\CurrentVersion\Explorer\Advanced`, "ShowSyncProviderNotifications"},
		{`HKCU:\Software\Microsoft\Windows\CurrentVersion\Explorer\Advanced`, "Start_IrisRecommendations"},
		{`HKCU:\Software\Policies\Microsoft\Windows\Explorer`, "DisableSearchBoxSuggestions"},
		{`HKLM:\SOFTWARE\Policies\Microsoft\Windows\DataCollection`, "AllowTelemetry"},
		{`HKCU:\Software\Microsoft\Input\TIPC`, "Enabled"},
		{`HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion\SystemRestore`, "SystemRestorePointCreationFrequency"},
	}
	for _, n := range []string{"SilentInstalledAppsEnabled", "SystemPaneSuggestionsEnabled", "SoftLandingEnabled", "SubscribedContent-338388Enabled", "SubscribedContent-338389Enabled", "SubscribedContent-338393Enabled", "SubscribedContent-353694Enabled", "SubscribedContent-353696Enabled", "SubscribedContent-310093Enabled"} {
		list = append(list, [2]string{cdm, n})
	}
	m := map[string]bool{}
	for _, e := range list {
		m[strings.ToLower(e[0])+"|"+strings.ToLower(e[1])] = true
	}
	return m
}()

// snapPair: [ac, dc] di powercfg, due numeri interi tra 0 e 0xFFFFFFFF.
func snapPair(v interface{}) ([]interface{}, bool) {
	a, ok := v.([]interface{})
	if !ok || len(a) != 2 {
		return nil, false
	}
	for _, x := range a {
		f, ok := x.(float64)
		if !ok || f < 0 || f > math.MaxUint32 || f != math.Trunc(f) {
			return nil, false
		}
	}
	return a, true
}

// snapList: PowerShell a volte scrive un elenco di un solo elemento come oggetto singolo.
func snapList(v interface{}) ([]interface{}, bool) {
	if a, ok := v.([]interface{}); ok {
		return a, true
	}
	if m, ok := v.(map[string]interface{}); ok {
		return []interface{}{m}, true
	}
	return nil, false
}

func sanitizeSnapshot(snap json.RawMessage) map[string]interface{} {
	var in map[string]interface{}
	if json.Unmarshal(snap, &in) != nil || in == nil {
		return nil
	}
	out := map[string]interface{}{}
	for _, k := range []string{"active", "overlayAc", "overlayDc"} {
		if g, ok := in[k].(string); ok && snapGUID.MatchString(g) {
			out[k] = g
		}
	}
	schemes := []interface{}{}
	if arr, ok := snapList(in["schemes"]); ok {
		for _, x := range arr {
			sc, ok := x.(map[string]interface{})
			if !ok {
				continue
			}
			g, ok := sc["guid"].(string)
			if !ok || !snapGUID.MatchString(g) {
				continue
			}
			o := map[string]interface{}{"guid": g}
			for _, f := range []string{"cpu", "video", "sleep"} {
				if p, ok := snapPair(sc[f]); ok {
					o[f] = p
				}
			}
			schemes = append(schemes, o)
		}
	}
	out["schemes"] = schemes
	reg := []interface{}{}
	if arr, ok := snapList(in["reg"]); ok {
		for _, x := range arr {
			r, ok := x.(map[string]interface{})
			if !ok {
				continue
			}
			path, _ := r["path"].(string)
			name, _ := r["name"].(string)
			if !snapRegAllowed[strings.ToLower(path)+"|"+strings.ToLower(name)] {
				continue
			}
			exists, _ := r["exists"].(bool)
			o := map[string]interface{}{"path": path, "name": name, "exists": exists}
			if exists {
				kind, _ := r["kind"].(string)
				switch kind {
				case "DWord", "QWord":
					f, ok := r["value"].(float64)
					if !ok || f != math.Trunc(f) {
						continue
					}
				case "String", "ExpandString":
					sv, ok := r["value"].(string)
					if !ok || len(sv) > 260 {
						continue
					}
				default:
					continue
				}
				o["kind"], o["value"] = kind, r["value"]
			}
			reg = append(reg, o)
		}
	}
	out["reg"] = reg
	return out
}

// startupRimessoOK: lo script ha davvero cambiato la voce (ha scritto "JSON ok" alla fine).
func startupRimessoOK(r psResult) bool {
	return r.Err == nil && !r.TooSlow && r.JSON == "ok"
}

// nomeProgrammaAvvio: il nome da mostrare. Per le app dello Store la voce è "pacchetto\app":
// tengo solo la parte dopo la barra.
func nomeProgrammaAvvio(name string) string {
	name = strings.TrimSpace(name)
	if i := strings.LastIndex(name, "\\"); i >= 0 && i < len(name)-1 {
		name = name[i+1:]
	}
	if name == "" {
		return "?"
	}
	return name
}

// msgAvvioFalliti: il messaggio semplice per i programmi all'avvio che non sono tornati com'erano.
// I due pezzi fissi sono nei dizionari (i18n/*.json, "go"), i nomi restano come sono.
func msgAvvioFalliti(nomi []string) string {
	sort.Strings(nomi)
	if len(nomi) > 8 {
		nomi = append(nomi[:8:8], "…")
	}
	return "Non sono riuscito a rimettere com'erano questi programmi all'avvio: " + strings.Join(nomi, ", ") +
		". Li tengo segnati: premi di nuovo \"Rimetti com'era\" tra poco. Se non basta, cambiali a mano in Gestione attività, scheda \"App di avvio\"."
}

// scopeAvvioNoto: i posti che startupSetScript sa cambiare.
func scopeAvvioNoto(scope string) bool {
	switch scope {
	case "hkcu", "hklm", "hklm32", "fu", "fc", "appx":
		return true
	}
	return false
}

// msgAvvioFallitiTogli: per "Togli Tasso dal PC", che va avanti lo stesso.
func msgAvvioFallitiTogli(nomi []string) string {
	sort.Strings(nomi)
	if len(nomi) > 8 {
		nomi = append(nomi[:8:8], "…")
	}
	return "Attenzione: non sono riuscito a rimettere com'erano questi programmi all'avvio: " + strings.Join(nomi, ", ") +
		". Tolgo Tasso lo stesso. Se vuoi, cambiali a mano in Gestione attività, scheda \"App di avvio\"."
}
