package main

// Aggiornamento di tutto l'Ecosistema Tasso (Tasso, Tasso Zip, Tasso PDF, Tasso Cattura) dalle Impostazioni.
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
	b, err := httpGet(setupShaURL, 4096, 12*time.Second)
	if err != nil {
		return nil
	}
	m, err := ecoagg.LeggiManifesto(b)
	if err != nil {
		return nil
	}
	cc := ecoagg.Componenti(st, &m, appVersion)
	res := map[string]interface{}{"current": appVersion, "download": setupURL, "componenti": cc,
		"latest": m.Versione, "newer": ecoagg.QualcosaDiNuovo(cc), "eco": true, "sha": m.SHA256}
	setMu.Lock()
	t := settings.EcoTentata
	setMu.Unlock()
	if sha, quando, ok := strings.Cut(t, "|"); ok && sha == m.SHA256 {
		if n, err := strconv.ParseInt(quando, 10, 64); err == nil && time.Since(time.Unix(n, 0)) < ecoRiprova {
			res["tentata"] = true // ci ho già provato da poco con questo stesso installatore e non è andata
		}
	}
	return res
}

// giocoAperto: c'è un gioco aperto o una partita col Boost (come "Aggiorna da solo").
func giocoAperto() bool {
	bMu.Lock()
	inPartita := bGame != ""
	bMu.Unlock()
	return inPartita || runningGame() != ""
}

// ecoAperti: i programmi dell'ecosistema aperti adesso (solo quelli della cartella installata).
// zipPdf: Tasso Zip o Tasso PDF (l'aggiornamento li chiuderebbe, anche con un archivio a metà o
// un PDF non salvato: li chiudi tu). cattura: i processi di Tasso Cattura (anche solo vicino
// all'orologio): quelli li chiude Tasso con gentilezza (chiudiCatturaPerAgg), se non registra.
func ecoAperti() (zipPdf bool, cattura []uint32) {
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
	_, exeCattura, _ := ecoagg.Programma("cattura")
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
		case strings.EqualFold(n, exeCattura):
			cattura = append(cattura, pe.ProcessID)
		default:
			zipPdf = true
		}
	}
	return zipPdf, cattura
}

// ecoAltriAperti: c'è un motivo per non aggiornare da solo adesso: Tasso Zip o Tasso PDF aperti,
// o Tasso Cattura che registra. (Cattura solo aperto non conta: si chiude e si riapre.)
func ecoAltriAperti() bool {
	zp, cc := ecoAperti()
	return zp || len(cc) > 0 && catturaRegistra()
}

// catturaApertaCheRegistra: Tasso Cattura dell'ecosistema è aperto e sta registrando.
func catturaApertaCheRegistra() bool {
	_, cc := ecoAperti()
	return len(cc) > 0 && catturaRegistra()
}

// mutexRegistraCattura: se Tasso Cattura lo tiene, sta registrando o salvando una registrazione.
// (Per le versioni di Cattura che non lo creano vale il controllo dei file in catturaRegistra.)
const mutexRegistraCattura = `Local\TassoCatturaRegistra`

// catturaRegistra: Tasso Cattura sta registrando un video (Ctrl+Alt+R) o lo sta salvando.
// Mentre registra Cattura scrive ogni secondo ".tasso-registrazione-*.tmp" nella cartella delle
// clip, e salvando scrive "*.mp4.parziale": se uno di questi è cambiato negli ultimi 20 secondi,
// la registrazione è in corso. (Un file rimasto da una registrazione interrotta è vecchio: non conta.)
func catturaRegistra() bool {
	if n, err := windows.UTF16PtrFromString(mutexRegistraCattura); err == nil {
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
	for _, dir := range cartelleClipCattura() {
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

// cartelleClipCattura: la cartella delle clip di Tasso Cattura (quella scelta nelle sue
// Impostazioni, %LOCALAPPDATA%\Tasso Cattura\impostazioni.json) e quella di base, Video\Tasso Cattura.
func cartelleClipCattura() []string {
	var out []string
	if v, err := windows.KnownFolderPath(windows.FOLDERID_Videos, 0); err == nil && v != "" {
		out = append(out, filepath.Join(v, "Tasso Cattura"))
	}
	p := filepath.Join(os.Getenv("LOCALAPPDATA"), "Tasso Cattura", "impostazioni.json")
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
	return out
}

// chiudiCatturaPerAgg: chiede a Tasso Cattura di chiudersi, come fa l'installatore (WM_CLOSE alle
// sue finestre: Cattura salva e si chiude, senza la domanda della X; se è solo vicino
// all'orologio il messaggio va a tutte le sue finestre). Mai a forza. Aspetta al massimo 30 secondi.
func chiudiCatturaPerAgg(pids []uint32) bool {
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

// annullaAttesaAgg: "Annulla" durante l'attesa di Tasso Cattura (goAnnullaAttesaAgg).
var annullaAttesaAgg atomic.Bool

// aspettaFineRegistrazione: "Aggiorna ora" mentre Tasso Cattura registra: lo dico (con il pulsante
// Annulla) e aspetto che la registrazione finisca e sia salvata, poi che il gioco sia chiuso (al
// massimo 4 ore). Se l'attesa è durata più di 15 minuti l'aggiornamento non parte da solo: lo dico
// e serve di nuovo "Aggiorna ora" (REVISIONE-33, N3). "" = si può aggiornare; altrimenti il
// messaggio da mostrare (stage "stop": l'attesa è finita senza aggiornare).
func aspettaFineRegistrazione() string {
	annullaAttesaAgg.Store(false)
	if !catturaApertaCheRegistra() {
		return ""
	}
	a := ecoagg.Attesa{
		Registra:  catturaApertaCheRegistra,
		Gioco:     giocoAperto,
		Annullata: annullaAttesaAgg.Load,
		Fase: func(f ecoagg.Fase) {
			if f == ecoagg.FaseGioco {
				updMsg("wait", msgAspettoGioco)
			} else {
				updMsg("wait", msgCatturaRegistra)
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
		return msgCatturaAncora
	case ecoagg.AttesaGioco:
		return msgGiocoAncora
	default:
		return msgAttesaConferma
	}
}

const (
	msgEcoZipPdfAperti    = "Tasso Zip o Tasso PDF sono aperti e potresti avere lavoro non salvato: chiudili e premi di nuovo Aggiorna ora."
	msgCatturaRegistra    = "Tasso Cattura sta registrando: lo aggiorno quando finisci."
	msgCatturaChiudo      = "Chiudo Tasso Cattura per aggiornarlo: dopo si riapre da solo."
	msgCatturaNonSiChiude = "Tasso Cattura non si chiude: chiudilo dall'icona vicino all'orologio (Esci) e premi di nuovo Aggiorna ora."
	msgCatturaAncora      = "Tasso Cattura sta ancora registrando: aggiorna quando hai finito."
	msgAspettoGioco       = "Tasso Cattura ha salvato la registrazione: aggiorno quando hai finito di giocare."
	msgGiocoAncora        = "Hai un gioco aperto: aggiorna quando hai finito di giocare." // stesso testo di ecoSelfUpdate
	msgAttesaAnnullata    = "Aggiornamento annullato: puoi aggiornare quando vuoi con Aggiorna ora."
	msgAttesaConferma     = "Tasso Cattura ha finito di registrare. È passato un po' di tempo: premi di nuovo Aggiorna ora per aggiornare."
	// dopo l'aggiornamento il Tasso nuovo riapre Cattura se l'ha chiuso lui da poco (riapriCatturaDopoAgg)
	riapriCatturaEntro = 30 * time.Minute
)

// riapriCatturaDopoAgg: all'avvio dopo un aggiornamento, se prima Tasso aveva chiuso Tasso Cattura
// per aggiornarlo, lo riapre (come utente normale): clip retroattive e tasti rapidi tornano.
func riapriCatturaDopoAgg() {
	setMu.Lock()
	q := settings.RiapriCattura
	setMu.Unlock()
	if q == 0 {
		return
	}
	updateSettings(func(s *Settings) { s.RiapriCattura = 0 })
	if time.Since(time.Unix(q, 0)) > riapriCatturaEntro {
		return
	}
	if _, cc := ecoAperti(); len(cc) > 0 {
		return // già aperto (l'hai riaperto tu)
	}
	if r := ecoApri("cattura"); r != "ok" {
		scriviAvvio("Tasso Cattura non riaperto dopo l'aggiornamento: " + r)
	}
}

// ecoApri: Impostazioni → Aggiornamenti, "Apri" accanto a Tasso Zip, Tasso PDF o Tasso Cattura.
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
	if giocoAperto() {
		updMsg("error", "Hai un gioco aperto: aggiorna quando hai finito di giocare.")
		return
	}
	// Tasso Zip e Tasso PDF aperti: l'installatore li chiuderebbe, anche con un archivio a metà o
	// un PDF non salvato. Prima li chiudi tu (vale anche per "Aggiorna ora", non solo per "da solo").
	// Tasso Cattura invece lo chiude Tasso subito prima di partire (e dopo lo riapre); se sta
	// registrando aspetto che finisca e salvi (REVISIONE-33 M2).
	if zp, _ := ecoAperti(); zp {
		updMsg("error", msgEcoZipPdfAperti)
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
	updMsg("work", "Scarico l'aggiornamento dei programmi di Tasso…")
	data, err := httpGet(setupURL, 200<<20, 15*time.Minute)
	if err != nil {
		updMsg("error", "Download non riuscito: controlla la connessione e riprova.")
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
	default:
		fallito("L'installatore scaricato non riesce ad aggiornare i programmi adesso. Riprova più tardi.")
		return
	}
	updateSettings(func(s *Settings) { s.EcoTentata = want + "|" + strconv.FormatInt(time.Now().Unix(), 10) })
	updMsg("done", "Fatto! Tasso si chiude, aggiorna i programmi e si riapre tra un attimo.")
	time.Sleep(1500 * time.Millisecond)
	// di nuovo, subito prima di partire: durante il download (minuti) potresti averli aperti
	if zp, _ := ecoAperti(); zp {
		fallito(msgEcoZipPdfAperti)
		return
	}
	// Tasso Cattura aperto (di solito vicino all'orologio, con le clip retroattive): se registra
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
	chiusaCattura := false
	if _, cc := ecoAperti(); len(cc) > 0 {
		updMsg("work", msgCatturaChiudo)
		updateSettings(func(s *Settings) { s.RiapriCattura = time.Now().Unix() })
		if catturaRegistra() || !chiudiCatturaPerAgg(cc) {
			// ha cominciato a registrare proprio adesso, o non si chiude: non aggiorno
			updateSettings(func(s *Settings) { s.RiapriCattura = 0 })
			if _, ancora := ecoAperti(); len(ancora) == 0 {
				_ = ecoApri("cattura") // si era chiuso lo stesso: lo riapro
			}
			if catturaRegistra() {
				fallito(msgCatturaAncora)
			} else {
				fallito(msgCatturaNonSiChiude)
			}
			return
		}
		chiusaCattura = true
	}
	modeMu.Lock() // come selfUpdate: non chiudo Tasso a metà di un cambio di modalità
	cmd := exec.Command(setup, "--aggiorna-silenzioso", "--riapri-tasso")
	cmd.Dir = filepath.Dir(setup)
	if err := cmd.Start(); err != nil {
		modeMu.Unlock()
		if chiusaCattura {
			updateSettings(func(s *Settings) { s.RiapriCattura = 0 })
			_ = ecoApri("cattura")
		}
		fallito("Non riesco ad avviare l'aggiornamento. Riprova più tardi.")
		return
	}
	chiusuraAgg.Store(true)
	trayStop()
	wv.Dispatch(func() { wv.Terminate() })
}

// provaSetup: "TassoSetup.exe --aggiorna-silenzioso --solo-controlla" (nessuna finestra, nessuna
// modifica). 0 c'è da aggiornare, 2 niente da fare, altro = errore.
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
	pf := programFilesDir()
	for i := 0; i < 15; i++ {
		resti, _ := filepath.Glob(filepath.Join(pf, "tasso-verifica-*.exe"))
		rimasti := 0
		for _, p := range resti {
			if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() {
				continue
			}
			if strings.HasSuffix(filepath.Base(p), "-"+strconv.Itoa(os.Getpid())+".exe") {
				continue // la mia, se sto controllando proprio adesso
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
	ev, err := windows.CreateEvent(nil, 0, 0, n)
	if err != nil || ev == 0 {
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
