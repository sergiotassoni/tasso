package main

// Aggiornamento di tutto l'Ecosistema Tasso (Tasso, Tasso Zip, Tasso PDF, Tasso Studio) dalle Impostazioni.
//
// Se Tasso è quello installato da Tasso Setup (accanto c'è tasso-setup.json con "Disinstalla
// Tasso.exe", vedi ecosistema.go), "Controlla aggiornamenti" legge TassoSetup.sha256 dalla stessa
// fonte di Tasso.zip (il progetto su GitHub, ramo main) e confronta le versioni di ogni programma
// installato. "Aggiorna ora" (o "Aggiorna da solo") scarica TassoSetup.exe, controlla l'impronta
// SHA-256 e la firma digitale con gli stessi controlli di Tasso.exe (selfupdate.go), lo prova con
// "--aggiorna-silenzioso --solo-controlla" e, se c'è davvero qualcosa da fare, Tasso si chiude e
// lo avvia con "--aggiorna-silenzioso --riapri-tasso": l'installatore aggiorna solo i programmi già
// installati (mai indietro) con una piccola barra e alla fine riapre Tasso.
// Senza ecosistema, o se TassoSetup.sha256 non c'è, resta l'aggiornamento del solo Tasso.exe.
//
// File da pubblicare nel progetto (accanto a Tasso.zip, Tasso.sha256 e VERSION):
//   TassoSetup.exe     l'installatore firmato
//   TassoSetup.sha256  "<sha256>  TassoSetup.exe  <versione ecosistema>" + righe "tasso|zip|pdf <versione>"
//                      (lo scrive l'installatore: strumenti/impronta, dopo la firma)

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"tasso/ecoagg"
	"tasso/promemoria"
	"tasso/traduce"
)

const (
	setupURL    = "https://github.com/sergiotassoni/tasso/raw/main/" + ecoagg.NomeSetup
	setupShaURL = "https://raw.githubusercontent.com/sergiotassoni/tasso/main/" + ecoagg.NomeManifesto
	// Tasso.exe --controlla-aggiornamenti (lo usano Tasso Zip e Tasso PDF): apre Impostazioni →
	// Aggiornamenti e controlla. Se Tasso è già aperto glielo dice con l'evento qui sotto.
	argControllaAgg    = "--controlla-aggiornamenti"
	eventoControllaAgg = `Local\TassoControllaAggiornamenti`
	// dopo un aggiornamento dell'ecosistema non riuscito non riprovo da solo per un giorno
	ecoRiprova = 24 * time.Hour
)

// chiusuraAgg: Tasso ha avviato l'installatore e si sta chiudendo (Tasso.exe --chiudi non rifiuta).
var chiusuraAgg atomic.Bool

// ecoInstallato: la cartella e tasso-setup.json, se il Tasso aperto è quello dell'ecosistema.
func ecoInstallato() (string, *ecoagg.Stato) {
	_, dir := disinstallatoreEcosistema()
	if dir == "" {
		return "", nil
	}
	me, err := os.Executable()
	if err != nil || !strings.EqualFold(filepath.Clean(me), filepath.Join(filepath.Clean(dir), "Tasso.exe")) {
		return "", nil // un altro Tasso (es. lo zip in Download): si aggiorna da solo come prima
	}
	p := filepath.Join(dir, "tasso-setup.json")
	if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() || fi.Size() > 4<<20 {
		return "", nil
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return "", nil
	}
	st, err := ecoagg.LeggiStato(b)
	if err != nil || !st.Ha("tasso") {
		return "", nil
	}
	return dir, st
}

// ecoInfo: per la pagina all'apertura (BOOT.eco): i programmi installati con le loro versioni.
func ecoInfo() map[string]interface{} {
	_, st := ecoInstallato()
	if st == nil {
		return nil
	}
	return map[string]interface{}{"componenti": ecoagg.Componenti(st, nil, appVersion)}
}

// checkEcoUpdate: il controllo con TassoSetup.sha256. nil = niente ecosistema o file non
// raggiungibile: allora vale il controllo del solo Tasso (version.go).
func checkEcoUpdate() map[string]interface{} {
	_, st := ecoInstallato()
	if st == nil {
		return nil
	}
	// P10 "ponte" (version.go): prima l'ultima Release, con l'installatore preso dal suo tag; se non c'è o
	// non ha niente di nuovo, main come prima
	var m ecoagg.Manifesto
	var cc []ecoagg.Componente
	scarica := setupURL
	if b, err := httpGet(releaseElencoSetup, 4096, 12*time.Second); err == nil {
		if mr, err := ecoagg.LeggiManifesto(b); err == nil {
			if u := urlRelease(mr.Versione, ecoagg.NomeSetup); u != "" {
				if c := ecoagg.Componenti(st, &mr, appVersion); ecoagg.QualcosaDiNuovo(c) {
					m, cc, scarica = mr, c, u
				}
			}
		}
	}
	if cc == nil {
		b, err := httpGet(setupShaURL, 4096, 12*time.Second)
		if err != nil {
			return nil
		}
		m, err = ecoagg.LeggiManifesto(b)
		if err != nil {
			return nil
		}
		cc = ecoagg.Componenti(st, &m, appVersion)
	}
	res := map[string]interface{}{"current": appVersion, "download": scarica, "setup": scarica, "componenti": cc,
		"latest": m.Versione, "newer": ecoagg.QualcosaDiNuovo(cc), "eco": true, "sha": m.SHA256}
	setMu.Lock()
	t := settings.EcoTentata
	setMu.Unlock()
	// G7-04: un'ora salvata nel futuro (orologio avanti) vale come adesso e si salva corretta: si riprova
	// dopo un giorno, non quando l'orologio arriva a quella data
	tentata, nuova := promemoria.EcoTentata(t, m.SHA256, time.Now(), ecoRiprova)
	if nuova != "" {
		updateSettings(func(s *Settings) {
			if s.EcoTentata == t {
				s.EcoTentata = nuova
			}
		})
	}
	if tentata {
		res["tentata"] = true // ci ho già provato da poco con questo stesso installatore e non è andata
	}
	return res
}

// giocoAperto: c'è un gioco aperto o una partita col Boost (come "Aggiorna da solo").
// C1A-5-C: anche un gioco che Tasso non riconosce, se è davanti a schermo intero (o un video a
// schermo intero): l'aggiornamento chiuderebbe Tasso e farebbe partire l'installatore mentre giochi.
func giocoAperto() bool {
	bMu.Lock()
	inPartita := bGame != ""
	bMu.Unlock()
	return inPartita || runningGame() != "" || primoPianoSchermoIntero()
}

// ecoAperti: i programmi dell'ecosistema aperti adesso (solo quelli della cartella installata).
// zipPdf: Tasso Zip o Tasso PDF (l'aggiornamento li chiuderebbe, anche con un archivio a metà o
// un PDF non salvato: li chiudi tu). studio: i processi di Tasso Studio (anche solo vicino
// all'orologio, anche con il nome di prima TassoCattura.exe): quelli li chiude Tasso con
// gentilezza (chiudiStudioPerAgg), se non registra.
func ecoAperti() (zipPdf bool, studio []uint32) {
	dir, st := ecoInstallato()
	if st == nil {
		return false, nil
	}
	cerca, nomi := map[string]bool{}, map[string]bool{}
	cartelle, exes := ecoagg.AltriProgrammi()
	for i, c := range cartelle {
		cerca[strings.ToLower(filepath.Join(dir, c, exes[i]))] = true
		nomi[strings.ToLower(exes[i])] = true
	}
	_, exeStudio, _ := ecoagg.Programma("studio")
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false, nil
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		n := strings.ToLower(windows.UTF16ToString(pe.ExeFile[:]))
		if !nomi[n] {
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pe.ProcessID)
		if err != nil {
			continue
		}
		buf := make([]uint16, 1024)
		sz := uint32(len(buf))
		ok := windows.QueryFullProcessImageName(h, 0, &buf[0], &sz) == nil && cerca[strings.ToLower(windows.UTF16ToString(buf[:sz]))]
		windows.CloseHandle(h)
		switch {
		case !ok:
		case strings.EqualFold(n, exeStudio) || strings.EqualFold(n, ecoagg.ExeVecchioStudio):
			studio = append(studio, pe.ProcessID)
		default:
			zipPdf = true
		}
	}
	return zipPdf, studio
}

// ecoAltriAperti: c'è un motivo per non aggiornare da solo adesso: Tasso Zip o Tasso PDF aperti,
// Tasso aperto anche in un altro account di Windows, o Tasso Studio che registra. (Studio solo
// aperto non conta: si chiude e si riapre.)
func ecoAltriAperti() bool {
	zp, cc := ecoAperti()
	return zp || tassoAltroAccount() || len(cc) > 0 && studioRegistra()
}

// msgTassoAltroAccount: lo stesso testo dell'installatore (tasso_altra_sessione).
const msgTassoAltroAccount = "Tasso è aperto in un altro account di Windows: chiudilo da quell'account (o esci da quell'account) e riprova."

// tassoAltroAccount (3.3.3, come tassoGira e stessaSessione dell'installatore, C6B-1): il Tasso.exe
// della cartella installata è aperto anche in un'altra sessione di Windows (un altro account
// collegato con "Cambia utente"). L'installatore non lo può chiudere e si fermerebbe senza
// aggiornare: allora Tasso non si chiude per niente. Nel dubbio (sessione non leggibile) no, come
// l'installatore.
func tassoAltroAccount() bool {
	dir, st := ecoInstallato()
	if st == nil {
		return false
	}
	mioExe := strings.ToLower(filepath.Join(dir, "Tasso.exe"))
	mioPid := windows.GetCurrentProcessId()
	var mia uint32
	if windows.ProcessIdToSessionId(mioPid, &mia) != nil {
		return false
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		if pe.ProcessID == mioPid || !strings.EqualFold(windows.UTF16ToString(pe.ExeFile[:]), "Tasso.exe") {
			continue
		}
		var sua uint32
		if windows.ProcessIdToSessionId(pe.ProcessID, &sua) != nil || sua == mia {
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pe.ProcessID)
		if err != nil {
			continue
		}
		buf := make([]uint16, 1024)
		sz := uint32(len(buf))
		ok := windows.QueryFullProcessImageName(h, 0, &buf[0], &sz) == nil && strings.ToLower(windows.UTF16ToString(buf[:sz])) == mioExe
		windows.CloseHandle(h)
		if ok {
			return true
		}
	}
	return false
}

// studioApertoCheRegistra: Tasso Studio dell'ecosistema è aperto e sta registrando.
func studioApertoCheRegistra() bool {
	_, cc := ecoAperti()
	return len(cc) > 0 && studioRegistra()
}

// mutexRegistraStudio: se Tasso Studio lo tiene, sta registrando o salvando una registrazione.
// mutexRegistraVecchio: lo stesso con il nome di prima (Tasso Studio 1.0.3): finché sul PC c'è
// ancora quella versione si guardano tutti e due. (Per le versioni che non lo creano vale il
// controllo dei file in studioRegistra.)
const (
	mutexRegistraStudio  = `Local\TassoStudioRegistra`
	mutexRegistraVecchio = `Local\TassoCatturaRegistra`
)

// studioRegistra: Tasso Studio sta registrando un video (Ctrl+Alt+R) o lo sta salvando.
// Mentre registra Studio scrive ogni secondo ".tasso-registrazione-*.tmp" nella cartella delle
// clip, e salvando scrive "*.mp4.parziale": se uno di questi è cambiato negli ultimi 20 secondi,
// la registrazione è in corso. (Un file rimasto da una registrazione interrotta è vecchio: non conta.)
func studioRegistra() bool {
	for _, nome := range []string{mutexRegistraStudio, mutexRegistraVecchio} {
		n, err := windows.UTF16PtrFromString(nome)
		if err != nil {
			continue
		}
		h, err := windows.OpenMutex(windows.SYNCHRONIZE, false, n)
		if err == nil {
			windows.CloseHandle(h)
			return true
		}
		// solo "non c'è" vuol dire che non registra: con un altro errore (per esempio
		// ERROR_ACCESS_DENIED) il mutex esiste, quindi registra (REVISIONE-33, N2)
		if err != windows.ERROR_FILE_NOT_FOUND {
			return true
		}
	}
	for _, dir := range cartelleClipStudio() {
		for _, pat := range []string{".tasso-registrazione-*.tmp", "*.mp4.parziale"} {
			m, _ := filepath.Glob(filepath.Join(dir, pat))
			for _, f := range m {
				if fi, err := os.Lstat(f); err == nil && fi.Mode().IsRegular() && time.Since(fi.ModTime()) < 20*time.Second {
					return true
				}
			}
		}
	}
	return false
}

// cartelleClipStudio: la cartella delle clip di Tasso Studio (quella scelta nelle sue
// Impostazioni, %LOCALAPPDATA%\Tasso Studio\impostazioni.json) e quella di base, Video\Tasso Studio,
// e le stesse con il nome di prima (Tasso Studio 1.0.3: %LOCALAPPDATA%\Tasso Studio, Video\Tasso Studio).
func cartelleClipStudio() []string {
	var out []string
	nomi := []string{"Tasso Studio", ecoagg.CartellaVecchiaStudio}
	if v, err := windows.KnownFolderPath(windows.FOLDERID_Videos, 0); err == nil && v != "" {
		for _, n := range nomi {
			out = append(out, filepath.Join(v, n))
		}
	}
	for _, n := range nomi {
		p := filepath.Join(os.Getenv("LOCALAPPDATA"), n, "impostazioni.json")
		if fi, err := os.Lstat(p); err == nil && fi.Mode().IsRegular() && fi.Size() < 1<<20 {
			if b, err := os.ReadFile(p); err == nil {
				var imp struct {
					Cartella string `json:"cartella"`
				}
				if json.Unmarshal(b, &imp) == nil && imp.Cartella != "" && filepath.IsAbs(imp.Cartella) {
					out = append(out, filepath.Clean(imp.Cartella))
				}
			}
		}
	}
	return out
}

// chiudiStudioPerAgg: chiede a Tasso Studio di chiudersi, come fa l'installatore (WM_CLOSE alle
// sue finestre: Studio salva e si chiude, senza la domanda della X; se è solo vicino
// all'orologio il messaggio va a tutte le sue finestre). Mai a forza. Aspetta al massimo 30 secondi.
func chiudiStudioPerAgg(pids []uint32) bool {
	for _, pid := range pids {
		for _, soloVisibili := range []bool{true, false} {
			mandati := 0
			cb := windows.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
				var p uint32
				_, _ = windows.GetWindowThreadProcessId(windows.HWND(hwnd), &p)
				if p == pid {
					if v, _, _ := pIsWindowVisibleEco.Call(hwnd); v != 0 || !soloVisibili {
						pPostMessageEco.Call(hwnd, 0x0010 /*WM_CLOSE*/, 0, 0)
						mandati++
					}
				}
				return 1
			})
			_ = windows.EnumWindows(cb, nil)
			if mandati > 0 {
				break
			}
		}
	}
	fine := time.Now().Add(30 * time.Second)
	for _, pid := range pids {
		h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
		if err != nil {
			continue // già chiuso
		}
		resta := time.Until(fine)
		if resta < 0 {
			resta = 0
		}
		ev, _ := windows.WaitForSingleObject(h, uint32(resta/time.Millisecond))
		windows.CloseHandle(h)
		if ev != windows.WAIT_OBJECT_0 {
			return false
		}
	}
	return true
}

var (
	pIsWindowVisibleEco = user32.NewProc("IsWindowVisible")
	pPostMessageEco     = user32.NewProc("PostMessageW")
)

// annullaAttesaAgg: "Annulla" durante l'attesa di Tasso Studio (goAnnullaAttesaAgg).
var annullaAttesaAgg atomic.Bool

// aspettaFineRegistrazione: "Aggiorna ora" mentre Tasso Studio registra: lo dico (con il pulsante
// Annulla) e aspetto che la registrazione finisca e sia salvata, poi che il gioco sia chiuso (al
// massimo 4 ore). Se l'attesa è durata più di 15 minuti l'aggiornamento non parte da solo: lo dico
// e serve di nuovo "Aggiorna ora" (REVISIONE-33, N3). "" = si può aggiornare; altrimenti il
// messaggio da mostrare (stage "stop": l'attesa è finita senza aggiornare).
func aspettaFineRegistrazione() string {
	annullaAttesaAgg.Store(false)
	if !studioApertoCheRegistra() {
		return ""
	}
	a := ecoagg.Attesa{
		Registra:  studioApertoCheRegistra,
		Gioco:     giocoAperto,
		Annullata: annullaAttesaAgg.Load,
		Fase: func(f ecoagg.Fase) {
			if f == ecoagg.FaseGioco {
				updMsg("wait", msgAspettoGioco)
			} else {
				updMsg("wait", msgStudioRegistra)
			}
		},
		Ora: time.Now, Dormi: time.Sleep,
		Massimo: 4 * time.Hour, SenzaConferma: 15 * time.Minute, Passo: 5 * time.Second, Pausa: 3 * time.Second,
	}
	defer annullaAttesaAgg.Store(false)
	switch a.Aspetta() {
	case ecoagg.AttesaFinita:
		return ""
	case ecoagg.AttesaAnnullata:
		return msgAttesaAnnullata
	case ecoagg.AttesaRegistra:
		return msgStudioAncora
	case ecoagg.AttesaGioco:
		return msgGiocoAncora
	default:
		return msgAttesaConferma
	}
}

const (
	msgEcoZipPdfAperti   = "Tasso Zip o Tasso PDF sono aperti e potresti avere lavoro non salvato: chiudili e premi di nuovo Aggiorna ora."
	msgStudioRegistra    = "Tasso Studio sta registrando: lo aggiorno quando finisci."
	msgStudioChiudo      = "Chiudo Tasso Studio per aggiornarlo: dopo si riapre da solo."
	msgStudioNonSiChiude = "Tasso Studio non si chiude: chiudilo dall'icona vicino all'orologio (Esci) e premi di nuovo Aggiorna ora."
	msgStudioAncora      = "Tasso Studio sta ancora registrando: aggiorna quando hai finito."
	msgAspettoGioco      = "Tasso Studio ha salvato la registrazione: aggiorno quando hai finito di giocare."
	msgGiocoAncora       = "Hai un gioco aperto: aggiorna quando hai finito di giocare." // stesso testo di ecoSelfUpdate
	msgAttesaAnnullata   = "Aggiornamento annullato: puoi aggiornare quando vuoi con Aggiorna ora."
	msgAttesaConferma    = "Tasso Studio ha finito di registrare. È passato un po' di tempo: premi di nuovo Aggiorna ora per aggiornare."
	// dopo l'aggiornamento il Tasso nuovo riapre Studio se l'ha chiuso lui da poco (riapriStudioDopoAgg)
	riapriStudioEntro = 30 * time.Minute
)

// riapriStudioDopoAgg: all'avvio dopo un aggiornamento, se prima Tasso aveva chiuso Tasso Studio
// per aggiornarlo, lo riapre (come utente normale): clip retroattive e tasti rapidi tornano.
func riapriStudioDopoAgg() {
	setMu.Lock()
	q := settings.RiapriStudio
	setMu.Unlock()
	if q == 0 {
		return
	}
	updateSettings(func(s *Settings) { s.RiapriStudio = 0 })
	if time.Since(time.Unix(q, 0)) > riapriStudioEntro {
		return
	}
	if _, cc := ecoAperti(); len(cc) > 0 {
		return // già aperto (l'hai riaperto tu)
	}
	if r := ecoApri("studio"); r != "ok" {
		scriviAvvio("Tasso Studio non riaperto dopo l'aggiornamento: " + r)
	}
}

// ecoApri: Impostazioni → Aggiornamenti, "Apri" accanto a Tasso Zip, Tasso PDF o Tasso Studio.
// Solo i programmi installati dall'installatore, nella loro cartella (id fisso, mai un percorso
// dalla pagina), e come utente normale (openuser.go: Tasso gira da amministratore).
func ecoApri(id string) string {
	cartella, exe, ok := ecoagg.Programma(id)
	if !ok {
		return "Programma non valido."
	}
	dir, st := ecoInstallato()
	if st == nil || !st.Ha(id) {
		return "Questo programma non è installato."
	}
	p := filepath.Join(dir, cartella, exe)
	if fi, err := os.Lstat(p); (err != nil || !fi.Mode().IsRegular()) && id == "studio" {
		// installato prima del cambio di nome (Tasso Studio 1.0.3, non ancora aggiornato)
		p = filepath.Join(dir, ecoagg.CartellaVecchiaStudio, ecoagg.ExeVecchioStudio)
	}
	if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() {
		return "Non trovo il programma: reinstallalo con l'installatore di Tasso."
	}
	if !openUser(p, "") {
		return "Non riesco ad aprire il programma."
	}
	return "ok"
}

// ecoSelfUpdate: scarica, controlla e avvia l'installatore (u è il risultato di checkEcoUpdate).
func ecoSelfUpdate(u map[string]interface{}) {
	if !aggiornabileDaSolo() { // selfupdate.go: un Tasso di prova non firmato non si aggiorna da solo
		updMsg("error", msgNonFirmato)
		return
	}
	if !elevato() { // senza permessi l'installatore non si può controllare né avviare (sorpresa-12)
		updMsg("error", msgSenzaPermessiAgg)
		return
	}
	if giocoAperto() {
		updMsg("error", "Hai un gioco aperto: aggiorna quando hai finito di giocare.")
		return
	}
	// Tasso Zip e Tasso PDF aperti: l'installatore li chiuderebbe, anche con un archivio a metà o
	// un PDF non salvato. Prima li chiudi tu (vale anche per "Aggiorna ora", non solo per "da solo").
	// Tasso Studio invece lo chiude Tasso subito prima di partire (e dopo lo riapre); se sta
	// registrando aspetto che finisca e salvi (REVISIONE-33 M2).
	if zp, _ := ecoAperti(); zp {
		updMsg("error", msgEcoZipPdfAperti)
		return
	}
	if tassoAltroAccount() { // 3.3.3: l'installatore non lo chiuderebbe e Tasso si chiuderebbe per niente
		updMsg("error", msgTassoAltroAccount)
		return
	}
	if msg := aspettaFineRegistrazione(); msg != "" {
		updMsg("stop", msg)
		return
	}
	if giocoAperto() { // di solito si registra giocando: finita la registrazione il gioco può essere ancora aperto
		updMsg("error", "Hai un gioco aperto: aggiorna quando hai finito di giocare.")
		return
	}
	want, _ := u["sha"].(string)
	scarica, _ := u["setup"].(string) // P10: dalla Release (tag) o da main
	if scarica == "" {
		scarica = setupURL
	}
	updMsg("work", "Scarico l'aggiornamento dei programmi di Tasso…")
	data, err := httpGet(scarica, 200<<20, 15*time.Minute)
	if err != nil {
		updMsg("error", msgSenzaRete("Download non riuscito: controlla la connessione e riprova.", err))
		return
	}
	h := sha256.Sum256(data)
	if want == "" || hex.EncodeToString(h[:]) != want {
		updMsg("error", "Il file scaricato non è quello giusto (impronta diversa): non lo uso. Riprova tra qualche minuto.")
		return
	}
	if len(data) < 1<<20 || !bytes.HasPrefix(data, []byte("MZ")) {
		updMsg("error", "Il file scaricato è rovinato: riprova.")
		return
	}
	// Da qui in poi non deve partire nient'altro: tra poco Tasso si chiude.
	updating.Store(true)
	if isRunning() || otherBusy("update") || traduce.StaInstallando() {
		updating.Store(false)
		updMsg("error", "Tasso sta facendo un altro lavoro: aspetta che finisca, poi aggiorna.")
		return
	}
	cur, err := os.Executable()
	if err != nil {
		updating.Store(false)
		updMsg("error", "Non trovo dove si trova Tasso.")
		return
	}
	if exeHasSignature(cur) {
		updMsg("work", "Controllo la firma digitale…")
	} else {
		updMsg("work", "Controllo che il file sia quello giusto…")
	}
	// Come per Tasso.exe: una copia nuova in Programmi (ci scrivono solo gli amministratori), su cui
	// controllo la firma e che poi avvio così com'è, senza che nessuno possa cambiarla nel frattempo.
	setup, err := copiaPerVerifica(data)
	if err != nil {
		updating.Store(false)
		// F18-4: il collegamento per scaricare a mano è nelle Impostazioni, non in Info
		updMsg("error", "Non riesco a preparare il controllo della firma: per sicurezza non aggiorno. Scarica l'installatore a mano: Impostazioni, \"oppure scarica l'installatore\".")
		return
	}
	fallito := func(msg string) {
		_ = os.Remove(setup)
		updating.Store(false)
		updMsg("error", msg)
	}
	if msg := checkUpdateSignature(cur, setup); msg != "" {
		fallito(msg)
		return
	}
	// Prova: l'installatore dice se c'è davvero qualcosa da aggiornare (0) o no (2), senza toccare niente.
	switch provaSetup(setup) {
	case 0:
	case 2:
		fallito("Hai già l'ultima versione.")
		return
	case 3: // 3.3.5: installa.UscitaSetupAperto
		fallito("L'installatore di Tasso è già aperto (o si sta chiudendo): chiudilo e riprova.")
		return
	default:
		fallito("L'installatore scaricato non riesce ad aggiornare i programmi adesso. Riprova più tardi.")
		return
	}
	// 3.3.5: prima dei controlli: mentre aspetto che tu finisca di scrivere puoi aprire un gioco, Zip o Studio
	attesa := 600
	aspettaChiScrive(&attesa)
	// 3.3.3: EcoTentata si scrive più sotto, subito prima di avviare l'installatore: se uno dei controlli
	// qui sotto ferma l'aggiornamento (Zip o PDF aperti, un gioco, Tasso Studio) non è un tentativo fallito
	// di questo installatore, e il promemoria non deve tacere un giorno.
	// di nuovo, subito prima di partire: durante il download (minuti) potresti averli aperti.
	// "Fatto" non si scrive qui: l'aggiornamento non è ancora partito e questi controlli lo possono fermare.
	if zp, _ := ecoAperti(); zp {
		fallito(msgEcoZipPdfAperti)
		return
	}
	// Tasso Studio aperto (di solito vicino all'orologio, con le clip retroattive): se registra
	// aspetto, poi gli chiedo di chiudersi come fa l'installatore (WM_CLOSE, mai a forza).
	if msg := aspettaFineRegistrazione(); msg != "" {
		_ = os.Remove(setup)
		updating.Store(false)
		updMsg("stop", msg)
		return
	}
	if giocoAperto() {
		fallito("Hai un gioco aperto: aggiorna quando hai finito di giocare.")
		return
	}
	chiusoStudio := false
	if _, cc := ecoAperti(); len(cc) > 0 {
		updMsg("work", msgStudioChiudo)
		updateSettings(func(s *Settings) { s.RiapriStudio = time.Now().Unix() })
		if studioRegistra() || !chiudiStudioPerAgg(cc) {
			// ha cominciato a registrare proprio adesso, o non si chiude: non aggiorno
			updateSettings(func(s *Settings) { s.RiapriStudio = 0 })
			if _, ancora := ecoAperti(); len(ancora) == 0 {
				_ = ecoApri("studio") // si era chiuso lo stesso: lo riapro
			}
			if studioRegistra() {
				fallito(msgStudioAncora)
			} else {
				fallito(msgStudioNonSiChiude)
			}
			return
		}
		chiusoStudio = true
	}
	// tutti i controlli sono passati: adesso lo dico, e lascio il tempo di leggerlo
	riapriStudio := func() {
		if chiusoStudio {
			updateSettings(func(s *Settings) { s.RiapriStudio = 0 })
			_ = ecoApri("studio")
		}
	}
	aspettaChiScrive(&attesa) // di solito passa subito: ho già aspettato sopra
	if giocoAperto() {
		riapriStudio()
		fallito("Hai un gioco aperto: aggiorna quando hai finito di giocare.")
		return
	}
	if studioApertoCheRegistra() {
		fallito(msgStudioAncora)
		return
	}
	updMsg("work", "Tasso si chiude, aggiorna i programmi e si riapre tra un attimo.")
	time.Sleep(1500 * time.Millisecond)
	if zp, _ := ecoAperti(); zp { // aperti proprio in questo attimo
		riapriStudio()
		fallito(msgEcoZipPdfAperti)
		return
	}
	// 3.3.3: di nuovo, subito prima di chiudermi: durante il download qualcuno può aver aperto Tasso
	// nel suo account
	if tassoAltroAccount() {
		riapriStudio()
		fallito(msgTassoAltroAccount)
		return
	}
	// 3.3.3: qui, subito prima di partire
	updateSettings(func(s *Settings) { s.EcoTentata = want + "|" + strconv.FormatInt(time.Now().Unix(), 10) })
	modeMu.Lock() // come selfUpdate: non chiudo Tasso a metà di un cambio di modalità
	cmd := exec.Command(setup, "--aggiorna-silenzioso", "--riapri-tasso")
	// 3.3.2: parte dalla sua cartella (Programmi\Tasso\lavoro\verifica, dove copiaPerVerifica l'ha messo,
	// come provaSetup) e non più dalla radice di Programmi: un programma che parte da lì è uno dei segnali
	// che alcuni antivirus guardano. La cartella è già bloccata dal file dell'installatore stesso, quindi
	// non blocca niente in più di quello che si aggiorna.
	cmd.Dir = filepath.Dir(setup)
	if err := cmd.Start(); err != nil {
		modeMu.Unlock()
		if chiusoStudio {
			updateSettings(func(s *Settings) { s.RiapriStudio = 0 })
			_ = ecoApri("studio")
		}
		fallito("Non riesco ad avviare l'aggiornamento. Riprova più tardi.")
		return
	}
	chiusuraAgg.Store(true)
	trayStop()
	wv.Dispatch(func() { wv.Terminate() })
}

// provaSetup: "TassoSetup.exe --aggiorna-silenzioso --solo-controlla" (nessuna finestra, nessuna
// modifica). 0 c'è da aggiornare, 2 niente da fare, 3 un altro Tasso Setup è aperto, altro = errore.
func provaSetup(exe string) int {
	ctx, annulla := context.WithTimeout(context.Background(), 2*time.Minute)
	defer annulla()
	cmd := exec.CommandContext(ctx, exe, "--aggiorna-silenzioso", "--solo-controlla")
	cmd.Dir = filepath.Dir(exe)
	err := cmd.Run()
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) && ctx.Err() == nil {
		return ee.ExitCode()
	}
	return 1
}

// cleanEcoSetup toglie da Programmi le copie dell'installatore rimaste da un aggiornamento
// (riprova per un po': l'installatore che ha riaperto Tasso si sta ancora chiudendo).
func cleanEcoSetup() {
	dopoAggiornamento := false // 3.3.3
	for _, a := range os.Args[1:] {
		if a == "--after-update" {
			dopoAggiornamento = true
		}
	}
	togliVecchiSetup(cartellaTasso())
	for i := 0; i < 15; i++ {
		var resti []string
		for _, d := range cartelleResteVerifica() { // fin331-06: Programmi\Tasso\lavoro\verifica e la radice di prima
			g, _ := filepath.Glob(filepath.Join(d, "tasso-verifica-*.exe"))
			resti = append(resti, g...)
		}
		rimasti := 0
		for _, p := range resti {
			if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() {
				continue
			}
			// il nome è tasso-verifica-<pid>-<n>.exe (selfupdate.go, copiaPerVerifica)
			if strings.HasPrefix(filepath.Base(p), "tasso-verifica-"+strconv.Itoa(os.Getpid())+"-") {
				continue // la mia, se sto controllando proprio adesso
			}
			// 3.3.3: come in cleanOldExe, una copia di meno di 10 minuti può essere il controllo in corso di
			// un'altra copia di Tasso (un altro utente): la tolgo solo subito dopo un aggiornamento
			// (--after-update), quando è quella dell'installatore che mi ha riaperto.
			if fi, err := os.Lstat(p); err == nil && time.Since(fi.ModTime()) < 10*time.Minute && !dopoAggiornamento {
				continue
			}
			if os.Remove(p) != nil {
				rimasti++
			}
		}
		if rimasti == 0 {
			return
		}
		time.Sleep(4 * time.Second)
	}
}

// togliVecchiSetup (3.3.5): se Tasso Setup viene chiuso proprio alla fine, in Programmi\Tasso resta la
// copia dei file vecchi (.tasso-setup-vecchio, circa 80 MB) fino all'installazione dopo. La tolgo solo
// se è un avanzo sicuro: senza il segno e senza i file nuovi (nomi di installa/motore.go: con uno dei
// due l'installazione è a metà e quei file servono a Ripara) e vecchia di almeno 10 minuti.
func togliVecchiSetup(base string) {
	if base == "" {
		return
	}
	for _, n := range []string{".tasso-setup-in-corso", ".tasso-setup-nuovo"} {
		if _, err := os.Lstat(filepath.Join(base, n)); !os.IsNotExist(err) {
			return
		}
	}
	v := filepath.Join(base, ".tasso-setup-vecchio")
	fi, err := os.Lstat(v)
	if err != nil || !fi.IsDir() || fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 || time.Since(fi.ModTime()) < 10*time.Minute {
		return
	}
	if err := os.RemoveAll(v); err == nil {
		scriviAvvio("tolti i file vecchi lasciati da un'installazione fermata alla fine")
	}
}

// ---------------- Tasso.exe --controlla-aggiornamenti ----------------

// segnalaControllaAgg: Tasso è già aperto, gli dico di aprire Aggiornamenti e controllare.
func segnalaControllaAgg() {
	n, _ := windows.UTF16PtrFromString(eventoControllaAgg)
	if ev, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, n); err == nil {
		_ = windows.SetEvent(ev)
		windows.CloseHandle(ev)
	}
}

// ascoltaControllaAgg: la copia aperta aspetta le richieste di Tasso.exe --controlla-aggiornamenti.
func ascoltaControllaAgg() {
	n, _ := windows.UTF16PtrFromString(eventoControllaAgg)
	// P38-C: con ERROR_ALREADY_EXISTS CreateEvent dà anche un errore, ma la maniglia è buona: conta solo quella
	ev, _ := windows.CreateEvent(nil, 0, 0, n)
	if ev == 0 {
		return
	}
	go func() {
		defer guard("ecoupdate.go:ascoltaControllaAgg")
		for {
			if r, _ := windows.WaitForSingleObject(ev, windows.INFINITE); r != windows.WAIT_OBJECT_0 {
				return
			}
			trayApri()
			emit("onControllaAgg", map[string]interface{}{})
		}
	}()
}
