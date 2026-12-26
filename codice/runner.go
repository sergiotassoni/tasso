package main

// Esecuzione degli script PowerShell: file temporanei, tempi massimi, messaggi di avanzamento.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"tasso/dock"
	"tasso/modipc"
	"tasso/wuocc"
)

type psResult struct {
	Freed   int64
	Reboot  bool
	JSON    string
	Err     error
	TooSlow bool     // fermato (tutto o in parte) perché superava il tempo massimo
	Skipped bool     // il passaggio dice di essersi saltato (riga SKIPPED), es. Windows aspetta già un riavvio
	Finito  bool     // lo script è arrivato in fondo (riga FINITO, solo runPSDetto)
	Failed  bool     // il passaggio dice di non essere riuscito (riga FAILED), anche se PowerShell finisce bene
	InParte bool     // fatto in parte senza errori (riga PARTE), es. la deframmentazione che finisce Windows da solo
	Aperti  []string // programmi aperti che il passaggio ha saltato (righe APERTO nome)
	WUInst  int      // aggiornamenti di Windows installati (riga WUINST n)
}

var scriptSeq atomic.Int64

// passoConFoto: i passaggi che cambiano impostazioni di Windows coperte dalla foto di "com'era"
// (piano energetico, limite del processore, Modalità Gioco, privacy): prima di loro la foto si fa per
// forza, così "Rimetti tutto com'era" e Torna indietro li possono annullare. Senza foto non partono.
// "Pochi FPS" e "Il gioco va a scatti" prima cambiavano il piano energetico senza nessuna foto.
var passoConFoto = map[string]bool{"privacy": true, "backup": true, "fix_game_fps": true, "fix_game_lag": true}

var (
	scriptDirMu   sync.Mutex
	scriptDirPath string
)

// errLavoroNonPronto: Programmi\Tasso\lavoro non si può usare. Gli script da amministratore non si
// scrivono mai in una cartella dove scrive anche un programma qualsiasi dell'utente (AppData): lì,
// fra la scrittura e l'avvio, il .ps1 si potrebbe sostituire e girerebbe da amministratore.
// errScriptBloccati: il criterio di gruppo dell'ufficio permette solo script firmati (AllSigned) o
// nessuno script (Restricted, EnableScripts=0). Il criterio vale più del "-ExecutionPolicy" della riga
// di comando: PowerShell rifiutava lo script e Tasso scriveva solo "exit status 1".
var errScriptBloccati = errors.New("Su questo PC l'ufficio blocca gli script di Windows: Tasso non può fare questa riparazione. Chiedi all'assistenza (IT).")

// psLimitato: prima riga di ogni script di Tasso (anche quelli dell'isola). Con AppLocker lo script
// gira in ConstrainedLanguage: lo dice con la riga LIMITATO ed esce con 3, senza fare niente a metà.
const psLimitato = "if ($ExecutionContext.SessionState.LanguageMode -ne 'FullLanguage') { Write-Output 'LIMITATO'; exit 3 }"

// scriptBloccatiDaUfficio: come decide PowerShell, il criterio del computer vale prima di quello
// dell'utente; senza criteri non è bloccato.
func scriptBloccatiDaUfficio() bool {
	const k = `SOFTWARE\Policies\Microsoft\Windows\PowerShell`
	for _, root := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
		on, ok := regDword(root, k, "EnableScripts")
		if !ok {
			continue // nessun criterio qui: decide il prossimo
		}
		if on == 0 {
			return true
		}
		pol, _ := regStringRunner(root, k, "ExecutionPolicy")
		switch strings.ToLower(strings.TrimSpace(pol)) {
		case "allsigned", "restricted":
			return true
		}
		return false
	}
	return false
}

func regStringRunner(root registry.Key, path, name string) (string, bool) {
	kk, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return "", false
	}
	defer kk.Close()
	v, _, err := kk.GetStringValue(name)
	return v, err == nil
}

var errLavoroNonPronto = errors.New("Non riesco a preparare la cartella di lavoro di Tasso in Programmi: chiudi Tasso e riaprilo, poi riprova.")

// scriptDir: gli script partono come amministratore, quindi li scrivo in Programmi\Tasso\lavoro,
// dove un programma normale dell'utente non può scrivere né sostituirli prima che partano.
// Se non si può: "" (niente ripiego in AppData); alla chiamata dopo si riprova.
func scriptDir() string {
	scriptDirMu.Lock()
	defer scriptDirMu.Unlock()
	if scriptDirPath != "" {
		return scriptDirPath
	}
	if !elevato() {
		// Tasso senza permessi (account normale): gli script girano con gli stessi diritti
		// dell'utente, quindi la sua cartella non è un rischio (nessun salto di permessi da
		// proteggere); in Programmi non potrebbe scrivere.
		if d := cartellaLavoroUtente(cartelleVere.Local); d != "" && os.MkdirAll(d, 0o700) == nil {
			if fi, err := os.Lstat(d); err == nil && fi.IsDir() {
				scriptDirPath = d
				go pulisciScriptVecchi(d)
			}
		}
		return scriptDirPath
	}
	if pf := programFilesDir(); pf != "" {
		d := filepath.Join(cartellaTasso(), "lavoro") // ecosistema.go: di base Programmi\Tasso
		if os.MkdirAll(d, 0o755) == nil {
			if fi, err := os.Lstat(d); err == nil && fi.IsDir() {
				scriptDirPath = d
				go pulisciScriptVecchi(d)
				go pulisciTempTasso() // lavoro\tmp: i temporanei dei programmi avviati da Tasso (ambiente.go)
			}
		}
	}
	return scriptDirPath
}

// pulisciScriptVecchi: se Tasso è stato chiuso mentre uno script girava (o Windows non ha lasciato
// cancellare il file subito), il .ps1 resta in lavoro. Tolgo i nostri più vecchi di un giorno:
// tasso_*.ps1 (passaggi), tt_*.ps1 e tt_ocr_*.ps1 (traduzione: lettura del testo, scheda video).
// Prima toglievo solo tasso_*.ps1 e i tt_ si accumulavano a decine.
func pulisciScriptVecchi(d string) {
	defer guard("pulisciScriptVecchi")
	l, _ := filepath.Glob(filepath.Join(d, "tasso_*.ps1"))
	l2, _ := filepath.Glob(filepath.Join(d, "tt_*.ps1"))
	l = append(l, l2...)
	for _, f := range l {
		fi, err := os.Stat(f)
		if err != nil || fi.IsDir() {
			continue
		}
		// tasso_<pid>_…: se quel Tasso non è più acceso, il file è rimasto da una chiusura: via subito
		if time.Since(fi.ModTime()) > 24*time.Hour || scriptDiTassoChiuso(filepath.Base(f)) {
			_ = os.Remove(f)
		}
	}
}

// ultimaClipIsola: l'ultima lettura di clipIsolaPerScript, per quando setMu è già preso.
var ultimaClipIsola atomic.Bool

// clipIsolaPerScript: la clip dell'isola è accesa (serve la registrazione in sottofondo di Windows).
// Come ufficioPerScript non aspetta mai setMu: se è preso usa l'ultima lettura.
func clipIsolaPerScript() bool {
	if !setMu.TryLock() {
		return ultimaClipIsola.Load()
	}
	im := dock.Normalizza(dock.Impostazioni{}, true)
	if settings.Dock != nil {
		im = dock.Normalizza(*settings.Dock, false)
	}
	setMu.Unlock()
	on := im.Fa("clip")
	ultimaClipIsola.Store(on)
	return on
}

func scriptDiTassoChiuso(nome string) bool {
	p := strings.Split(strings.TrimPrefix(nome, "tasso_"), "_")
	if !strings.HasPrefix(nome, "tasso_") || len(p) < 3 {
		return false
	}
	pid, err := strconv.Atoi(p[0])
	if err != nil || pid <= 0 || pid == os.Getpid() {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		// Solo "nessun programma con quel numero" vuol dire Tasso chiuso. Accesso negato (il Tasso di
		// un altro utente collegato) o altro: non lo so, decide la regola delle 24 ore.
		return errors.Is(err, windows.ERROR_INVALID_PARAMETER)
	}
	defer windows.CloseHandle(h)
	var code uint32
	if windows.GetExitCodeProcess(h, &code) == nil && code != 259 { // 259 = STILL_ACTIVE
		return true
	}
	return false
}

// corpoScript: il testo del .ps1 (BOM, a capo di Windows): prima psLimitato, poi le cartelle vere.
func corpoScript(resto string) string {
	// 3.3.2: $TassoWUOccupato solo negli script che lo usano (la misura dura 2 secondi); lo stesso per
	// $TassoPortatile (giro 10, G10-02: la decisione di Ottimizza tutto, un UPS non è un portatile)
	return "\uFEFF" + strings.ReplaceAll(psLimitato+"\n"+psCartelle()+psWUOccupato(resto)+psPortatile(resto)+"\n"+resto, "\n", "\r\n")
}

// writeScript salva lo script come normale file .ps1 (UTF-8 con BOM, così PowerShell 5.1 legge bene le lettere accentate).
func writeScript(script string) (string, error) {
	dir := scriptDir()
	if dir == "" {
		return "", errLavoroNonPronto
	}
	p := filepath.Join(dir, fmt.Sprintf("tasso_%d_%d_%d.ps1", os.Getpid(), scriptSeq.Add(1), time.Now().UnixNano()))
	// $TassoAuto: lo script gira dalla pulizia programmata (nessuno davanti al PC), quindi va più cauto.
	auto := "$TassoAuto = $false"
	if runAuto.Load() {
		auto = "$TassoAuto = $true"
	}
	auto += "\n$TassoLang = '" + curLang() + "'"
	auto += "\n$TassoPid = " + strconv.Itoa(os.Getpid()) // gli script che girano a lungo si chiudono se Tasso non c'è più
	if runSingle.Load() {
		auto += "\n$TassoSingle = $true"
	} else {
		auto += "\n$TassoSingle = $false"
	}
	// $TassoGpuTemp: la temperatura della scheda video letta come nella pagina Hardware (live.go),
	// solo per gli script che la usano (Risolvi: caldo, errori della scheda video).
	if strings.Contains(script, "$TassoGpuTemp") {
		auto += "\n$TassoGpuTemp = " + gpuTempPerScript()
	}
	// $TassoCpuTemp e $TassoCpuFonte: la temperatura del processore letta da Tasso (HWiNFO con la
	// memoria condivisa, o l'ultima lettura di LibreHardwareMonitor/OpenHardwareMonitor), vedi temp_cpu.go.
	if strings.Contains(script, "$TassoCpuTemp") {
		auto += "\n" + cpuTempPerScript()
	}
	// $TassoClipIsola: la clip dell'isola (Gaming) è accesa e usa la registrazione in sottofondo di
	// Windows: chi la spegnerebbe (Risolvi: programmi sopra al gioco) la lascia accesa.
	if strings.Contains(script, "$TassoClipIsola") {
		auto += "\n$TassoClipIsola = " + map[bool]string{true: "$true", false: "$false"}[clipIsolaPerScript()]
	}
	// 3.3.3: $TassoGiocoAperto: c'è un gioco aperto (chi chiude i launcher, che chiuderebbero anche lui, si ferma).
	if strings.Contains(script, "$TassoGiocoAperto") {
		auto += "\n$TassoGiocoAperto = " + map[bool]string{true: "$true", false: "$false"}[giocoAperto()]
	}
	// $TassoSicAV/$TassoSicFW: il giudizio su antivirus e firewall, lo stesso per tutta Tasso
	// (sicurezza_windows.go): Salute del PC, Controllo sicurezza, scansione dell'Ufficio.
	if strings.Contains(script, "$TassoSicAV") || strings.Contains(script, "$TassoSicFW") {
		auto += sicurezzaPerScript()
	}
	// Le cartelle vere vanno per prime (fuori dalla traduzione: sono percorsi, non frasi).
	// Prima riga: con AppLocker (regole degli script) uno script fuori da Windows/Programmi gira in
	// "modalità linguaggio limitato": [Console]::Out.WriteLine (Say, FAILED, FREED) e Add-Type non
	// vanno e il passaggio finirebbe "ok" senza aver fatto niente. Write-Output e LanguageMode
	// funzionano anche lì: lo script dice LIMITATO e si ferma, Tasso lo tratta come script bloccati.
	body := corpoScript(trPS(psPrelude + "\n" + auto + "\n" + script))
	riserva := filepath.Join(dir, "riserva.bin")
	err := scriviNuovo(p, body)
	if err != nil && os.Remove(riserva) == nil {
		err = scriviNuovo(p, body) // disco pieno: uso lo spazio tenuto da parte
	} else if err == nil {
		if _, e := os.Lstat(riserva); os.IsNotExist(e) {
			_ = scriviNuovo(riserva, strings.Repeat("Tasso ", 1<<20/6))
		}
	}
	if errors.Is(err, windows.ERROR_DISK_FULL) || errors.Is(err, windows.ERROR_HANDLE_DISK_FULL) {
		err = errDiscoPieno
	}
	if err != nil {
		return "", err
	}
	return p, nil
}

// errDiscoPieno (3.3.5): prima i passaggi fallivano tutti senza dire perché.
var errDiscoPieno = errors.New("Il disco di Windows è pieno: non c'è posto neanche per lavorare. Cancella a mano un file grande che non ti serve (per esempio nei Download), poi riprova.")

// scriviNuovo: un file nuovo, intero o niente (scritto a metà si toglie: mangerebbe l'ultimo spazio).
func scriviNuovo(p, testo string) error {
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.WriteString(testo)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(p)
	}
	return err
}

// runPS esegue uno script PowerShell nascosto. Le righe "MSG ..." vanno nel registro,
// "FREED n" sommano lo spazio liberato, "REBOOT" segnala un riavvio, "JSON ..." restituisce dati,
// "PROG x" (da 0 a 1) dice a che punto è il passaggio (per la barra).
func runPS(script string, timeout time.Duration, onMsg func(string)) psResult {
	return runPSCtx(context.Background(), script, timeout, onMsg)
}

func runPSCtx(parent context.Context, script string, timeout time.Duration, onMsg func(string)) psResult {
	return runPSOpt(parent, script, timeout, onMsg, nil, false)
}

// psDeadline: la riga che dice allo script quanti secondi ha (Time-Left in steps.go): così i comandi
// lunghi dentro lo script si fermano da soli un po' prima che Tasso debba chiudere tutto.
func psDeadline(timeout time.Duration) string {
	s := int(timeout / time.Second)
	if s < 1 {
		s = 1
	}
	return "$TassoSecondi = " + strconv.Itoa(s) + "\n"
}

// runPSOpt: come runPSCtx; onProg riceve l'avanzamento (PROG), heartbeat=true scrive nel registro
// "sto ancora lavorando" quando il passaggio resta in silenzio a lungo (così non sembra fermo).
func runPSOpt(parent context.Context, script string, timeout time.Duration, onMsg func(string), onProg func(float64), heartbeat bool) psResult {
	return runPSInfo(parent, script, timeout, onMsg, onProg, nil, heartbeat)
}

// runPSInfo: come runPSOpt; onInfo riceve le righe "INFO ..." (la riga sotto il passaggio in corso,
// es. "Installo 3 aggiornamenti: 2 di 3 fatti").
func runPSInfo(parent context.Context, script string, timeout time.Duration, onMsg func(string), onProg func(float64), onInfo func(string), heartbeat bool) psResult {
	return runPSInfoJob(parent, script, timeout, onMsg, onProg, onInfo, heartbeat, false)
}

// runPSInfoJob: come runPSInfo. muore=true: PowerShell sta in un Job Object che Windows chiude
// insieme a Tasso (KILL_ON_JOB_CLOSE, jobCheMuore), per gli script che restano aperti a lungo in
// sottofondo (il lettore della musica dell'isola): se Tasso si chiude male non restano accesi.
func runPSInfoJob(parent context.Context, script string, timeout time.Duration, onMsg func(string), onProg func(float64), onInfo func(string), heartbeat, muore bool) psResult {
	res := psResult{}
	if scriptBloccatiDaUfficio() {
		res.Err = errScriptBloccati
		if onMsg != nil {
			onMsg(errScriptBloccati.Error())
		}
		return res
	}
	path, err := writeScript(psDeadline(timeout) + script)
	if err != nil {
		res.Err = err
		return res
	}
	// dopo l'uso: subito, e se Windows lo tiene ancora aperto (antivirus che lo controlla, PowerShell
	// appena chiuso) riprovo per qualche secondo invece di lasciarlo lì
	defer togliScript(path)
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	// L'uscita la leggo da una pipe mia: se un programma aperto dallo script (dism, sfc...) restasse
	// vivo tenendola aperta, smetto di aspettarla appena PowerShell è finito o è stato fermato.
	pr, pw, err := os.Pipe()
	if err != nil {
		res.Err = err
		return res
	}
	// RemoteSigned e non Bypass: gli script li scrive Tasso sul PC (non arrivano da internet), quindi
	// partono uguale, e "-ExecutionPolicy Bypass" è una delle scritte che gli antivirus guardano di più.
	cmd := exec.Command(sysExe("powershell.exe"), "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "RemoteSigned", "-File", path)
	// cartella di lavoro = System32: i programmi chiamati per nome (dism, sfc, reg…) non possono
	// essere presi da una cartella dove chiunque può scrivere (per es. quella di Tasso.exe)
	cmd.Dir = sistema32()
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	cmd.Stdout = pw
	if err := cmd.Start(); err != nil {
		pw.Close()
		pr.Close()
		if errors.Is(err, windows.ERROR_ACCESS_DISABLED_BY_POLICY) {
			// AppLocker vieta powershell.exe: è il blocco dell'ufficio, non mancano i permessi
			err = errScriptBloccati
			if onMsg != nil {
				onMsg(errScriptBloccati.Error())
			}
		}
		res.Err = err
		return res
	}
	pw.Close() // la mia copia: la tiene solo PowerShell (e i suoi figli)
	// Job Object: se il passaggio va fermato (tempo scaduto o tasto Ferma) chiudo anche
	// tutti i programmi che PowerShell ha aperto (dism, sfc, defrag...), non solo PowerShell.
	var job *killJob
	if muore {
		job = jobCheMuore(cmd.Process.Pid)
	} else {
		job = newKillJob(cmd.Process.Pid)
	}
	defer job.close()
	pid := cmd.Process.Pid
	// Una maniglia mia su PowerShell: finché è aperta Windows non riusa il suo numero (PID), così
	// taskkill (solo se il Job Object non c'è) non può mai colpire un altro programma.
	ph, _ := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if ph != 0 {
		defer windows.CloseHandle(ph)
	}

	lines := make(chan string, 256)
	readDone := make(chan struct{})
	quit := make(chan struct{}) // chiuso all'uscita: la lettura non resta appesa su una coda piena
	defer close(quit)
	go func() {
		defer guard("runner.go:lettura")
		defer close(readDone)
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 64*1024), 8*1024*1024)
		for sc.Scan() {
			select {
			case lines <- sc.Text():
			case <-quit:
				return
			}
		}
		if sc.Err() != nil {
			// Riga troppo lunga: svuoto il resto, altrimenti PowerShell resta bloccato sulla scrittura.
			_, _ = io.Copy(io.Discard, pr)
		}
	}()
	procDone := make(chan error, 1)
	go func() {
		defer guard("runner.go:attesa")
		procDone <- cmd.Wait()
	}()

	limitato := false // lo script ha detto LIMITATO (AppLocker): non ha fatto niente
	handle := func(raw string) {
		line := strings.TrimPrefix(strings.TrimRight(raw, "\r"), "\uFEFF")
		switch {
		case strings.HasPrefix(line, "MSG "):
			if onMsg != nil {
				onMsg(strings.TrimPrefix(line, "MSG "))
			}
		case strings.HasPrefix(line, "FREED "):
			if n, e := strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(line, "FREED ")), 10, 64); e == nil && n > 0 {
				res.Freed += n
			}
		case line == "REBOOT":
			res.Reboot = true
		case line == "SLOW": // una parte lunga del passaggio è stata fermata perché troppo lenta
			res.TooSlow = true
		case line == "PARTE": // 3.3.4: fatto in parte, il resto lo finisce Windows da solo (non è un errore)
			res.InParte = true
		case strings.HasPrefix(line, "APERTO "): // 3.3.4: un programma aperto che ho saltato (la pagina dice quali chiudere)
			res.Aperti = append(res.Aperti, strings.TrimSpace(strings.TrimPrefix(line, "APERTO ")))
		case line == "SKIPPED":
			res.Skipped = true
		case line == "FINITO": // 3.3.5: lo script è arrivato in fondo (runPSDetto)
			res.Finito = true
		case line == "FAILED":
			res.Failed = true
		case line == "LIMITATO": // AppLocker: modalità linguaggio limitato (vedi psLimitato)
			limitato = true
		case strings.HasPrefix(line, "WUINST "):
			if n, e := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "WUINST "))); e == nil && n > 0 {
				res.WUInst += n
			}
		case strings.HasPrefix(line, "INFO "):
			if onInfo != nil {
				onInfo(strings.TrimPrefix(line, "INFO "))
			}
		case strings.HasPrefix(line, "JSON "):
			res.JSON = strings.TrimPrefix(line, "JSON ")
		case strings.HasPrefix(line, "PROG "):
			if f, e := strconv.ParseFloat(strings.TrimSpace(strings.TrimPrefix(line, "PROG ")), 64); e == nil && onProg != nil && f >= 0 && f <= 1 {
				onProg(f)
			}
		}
	}

	start := time.Now()
	lastOut := start
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	stopped := false // fermato da me (tempo scaduto o Ferma)
	var waitErr error
	exited := false
	ctxDone := ctx.Done()
loop:
	for {
		select {
		case l := <-lines:
			lastOut = time.Now()
			handle(l)
		case <-readDone:
			// Fine dell'uscita: aspetto PowerShell (al massimo 30 s, poi lo chiudo io).
			for !exited {
				select {
				case waitErr = <-procDone:
					exited = true
				case <-ctxDone:
					ctxDone = nil
					stopped = true
					killTree(job, pid, ph, cmd)
				case <-time.After(30 * time.Second):
					killTree(job, pid, ph, cmd)
				}
			}
			break loop
		case waitErr = <-procDone:
			exited = true
			// PowerShell è finito: leggo quello che resta, ma non aspetto per sempre un nipote che
			// tiene aperta la pipe (lo chiudo solo se il passaggio era già da fermare).
			grace := time.After(5 * time.Second)
		drain:
			for {
				select {
				case l := <-lines:
					handle(l)
				case <-readDone:
					break drain
				case <-grace:
					break drain
				}
			}
			break loop
		case <-ctxDone:
			ctxDone = nil
			stopped = true
			killTree(job, pid, ph, cmd)
		case <-tick.C:
			if stopped {
				// Chiuso ma ancora qui dopo 15 s: riprovo a chiudere l'albero.
				killTree(job, pid, ph, cmd)
				continue
			}
			if heartbeat && onMsg != nil && time.Since(lastOut) >= 90*time.Second {
				lastOut = time.Now()
				el := int(time.Since(start).Minutes())
				mx := int(timeout.Minutes())
				onMsg(fmt.Sprintf(trGo("… sto ancora lavorando su questo passaggio (%d min su un massimo di %d, poi lo salto)."), el, mx))
			}
		}
	}
	// Le righe già arrivate e non ancora lette (la lettura le mette in coda prima di finire).
	for more := true; more; {
		select {
		case l := <-lines:
			handle(l)
		default:
			more = false
		}
	}
	_ = pr.Close() // se un nipote la tiene aperta, la lettura in sospeso finisce da sola quando lui esce
	res.Err = waitErr
	if limitato {
		res.Err = errScriptBloccati
		if onMsg != nil {
			onMsg(errScriptBloccati.Error())
		}
	}
	if stopped || ctx.Err() != nil {
		if strings.Contains(script, "'ipconfig.exe' '/release'") {
			// 3.3.5: "Interrompi" tra /release e /renew lasciava il PC senza indirizzo: lo richiedo comunque
			go func() { defer guard("rinnovo-rete"); _, _ = runHidden("ipconfig.exe", "/renew") }()
		}
		if ctx.Err() == context.DeadlineExceeded {
			res.TooSlow = true
			if onMsg != nil {
				onMsg(fmt.Sprintf(trGo("Saltato perché troppo lento: dopo %d minuti l'ho fermato e vado avanti con il prossimo."), int(timeout.Minutes()+0.5)))
			}
		} else if onMsg != nil {
			onMsg("Passaggio fermato.")
		}
	}
	return res
}

// killTree chiude PowerShell e tutti i programmi che ha aperto. Prima il Job Object (prende anche i
// nipoti); se Windows non l'aveva accettato, taskkill /T sul PID di PowerShell (solo il suo albero).
func killTree(job *killJob, pid int, ph windows.Handle, cmd *exec.Cmd) {
	if job.kill() {
		return
	}
	// taskkill solo se PowerShell è ancora vivo (e la mia maniglia tiene fermo il suo PID).
	if ph == 0 {
		_ = cmd.Process.Kill()
		return
	}
	if ev, _ := windows.WaitForSingleObject(ph, 0); ev != uint32(windows.WAIT_TIMEOUT) {
		return
	}
	tk := exec.Command(sysExe("taskkill.exe"), "/T", "/F", "/PID", strconv.Itoa(pid))
	tk.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	if tk.Start() == nil {
		done := make(chan struct{})
		go func() { _ = tk.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(15 * time.Second):
			_ = tk.Process.Kill()
		}
	}
	_ = cmd.Process.Kill()
}

var (
	runMu     sync.Mutex
	running   bool
	cancelReq atomic.Bool
)

// claimRun prende il "posto" della pulizia per un lavoro lungo che cambia Windows (Rimetti com'era,
// Torna indietro): così una pulizia programmata non può partire nel mezzo. false = c'è già qualcosa.
func claimRun() bool {
	runMu.Lock()
	defer runMu.Unlock()
	if running || updating.Load() {
		return false
	}
	running = true
	return true
}

func releaseRun() {
	runMu.Lock()
	running = false
	runMu.Unlock()
}

func isRunning() bool {
	runMu.Lock()
	defer runMu.Unlock()
	return running
}

// runCtx è il contesto della pulizia in corso: il tasto Ferma lo annulla e ferma subito
// anche il passaggio che sta lavorando.
var (
	runCtxMu  sync.Mutex
	curCtx    = context.Background()
	curCancel context.CancelFunc
)

func runCtx() context.Context {
	runCtxMu.Lock()
	defer runCtxMu.Unlock()
	return curCtx
}

func newRunCtx() {
	runCtxMu.Lock()
	curCtx, curCancel = context.WithCancel(context.Background())
	runCtxMu.Unlock()
}

func endRunCtx() {
	runCtxMu.Lock()
	if curCancel != nil {
		curCancel()
	}
	curCtx, curCancel = context.Background(), nil
	runCtxMu.Unlock()
}

func cancelRun() {
	cancelReq.Store(true)
	runCtxMu.Lock()
	if curCancel != nil {
		curCancel()
	}
	runCtxMu.Unlock()
}

func startLevel(level int, fine string, winupdate bool) string {
	if level < 1 || level > 5 {
		return "livello non valido"
	}
	var ids []string
	ufficio := officeMode()
	for _, s := range allSteps {
		// 3.1: in Ufficio niente pulizia delle cache dei giochi (come nella lista dei passaggi).
		if ufficio && s.ID == "game_cache" {
			continue
		}
		if s.Level > 0 && s.Level <= level {
			ids = append(ids, s.ID)
		}
	}
	return startSteps(ids, level, fine, winupdate)
}

// Pulizia programmata: chi la chiede (avvio con --scheduled o la copia già aperta svegliata
// dall'attività) segna il livello qui; la pulizia di quel livello che parte entro poco (3 o 30 minuti) è
// "automatica" (nessuno davanti al PC) e solo quella gira con $TassoAuto.
var (
	autoMu      sync.Mutex
	autoPending int
	autoAt      time.Time
	autoTTL     time.Duration
	runAuto     atomic.Bool
	runSingle   atomic.Bool // un solo passaggio scelto da te, con "Quando ha finito: Lascia acceso"
)

func markAutoRun(level int, ttl time.Duration) {
	autoMu.Lock()
	autoPending, autoAt, autoTTL = level, time.Now(), ttl
	autoMu.Unlock()
}

func takeAutoRun(level int) bool {
	autoMu.Lock()
	defer autoMu.Unlock()
	ok := level > 0 && autoPending == level && time.Since(autoAt) < autoTTL
	autoPending = 0
	return ok
}

// startSteps avvia la pulizia. fine: "acceso", "riavvia" o "spegni" (Quando ha finito);
// winupdate=false toglie gli aggiornamenti di Windows ("Aggiorna anche Windows" tolto).
func startSteps(ids []string, level int, fine string, winupdate bool) string {
	fine = sceltaFine(fine)
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var sel []Step
	for _, s := range allSteps {
		if want[s.ID] {
			sel = append(sel, s)
		}
	}
	if !winupdate && len(sel) > 1 {
		sel = senzaPasso(sel, "winupdate")
	}
	sel = componentiPrimaDeiDriver(winupdatePerUltimo(sel)) // 3.1.1: Windows Update sempre per ultimo
	if len(sel) == 0 {
		return "nessun passaggio"
	}
	runMu.Lock()
	if updating.Load() {
		runMu.Unlock()
		return "Tasso si sta aggiornando: riprova tra un minuto."
	}
	if running {
		runMu.Unlock()
		return "busy"
	}
	running = true
	runMu.Unlock()
	// correzioni-4 (BUG-C4-01): la Modalità riunione non parte (o si spegne) mentre una modalità cambia.
	riunione := false
	for _, s := range sel {
		riunione = riunione || s.ID == "of_new_meeting"
	}
	if riunione {
		if m := riunionePrendi(); m != "" {
			runMu.Lock()
			running = false
			runMu.Unlock()
			return m
		}
	}
	runAuto.Store(takeAutoRun(level))
	runSingle.Store((len(sel) == 1 || level == 0) && fine == fineAcceso) // Risolvi (livello 0): si può chiedere/aprire come per un passaggio solo
	cancelReq.Store(false)
	newRunCtx()

	inizio := time.Now()
	var fatti atomic.Int32 // i passaggi finiti, per dirli veri anche se la pulizia cade
	var liberati atomic.Int64
	var probl atomic.Int32
	go func() {
		if riunione {
			defer riunioneModo.RiunioneFine() // per ultimo, anche se la pulizia va in errore
		}
		// Se un passaggio va in errore grave, Tasso non si chiude: lo scrive in crash.txt
		// e mostra la pulizia come interrotta, così l'interfaccia non resta bloccata.
		defer func() {
			if r := recover(); r != nil {
				logPanic("pulizia", r, debug.Stack())
				// una parte dei file può essere già cancellata: il "da liberare" di prima non vale più
				letturaAnalisi.vecchia()
				go func() { defer guard("runner.go:analyze"); analyze(false) }() // giro 2 (N-03)
				emit("onRunDone", map[string]interface{}{
					"freed": liberati.Load(), "problemi": int(probl.Load()), "seconds": int(time.Since(inizio).Seconds()), "reboot": false, "cancelled": true,
					"done": int(fatti.Load()), "total": len(sel), "log": "", "shutdown": false, "restart": false,
					"errore": true,
				})
			}
		}()
		// G5-N5 (3.3.3): subito dopo il recover, prima di tutto il resto: un errore in tienSveglio o nella
		// riunione non lascia Tasso "occupato" fino al riavvio.
		defer func() {
			for _, x := range sel {
				if x.ID == "wipe_free" {
					cleanWipeTemp() // anche se interrotto o scaduto: i file di riempimento non devono restare
					break
				}
			}
			endRunCtx()
			runAuto.Store(false)
			runSingle.Store(false)
			runMu.Lock()
			running = false
			runMu.Unlock()
		}()
		// Il PC resta sveglio fino alla fine (anche se la pulizia va in errore o la fermi).
		sveglio := tienSveglio()
		defer sveglio()
		// correzioni-5 (F5-UB-01): la Modalità riunione sta per accendersi e i fumetti sono in pausa per una
		// partita (Ottimizza tutto): li rimetto com'erano prima che la riunione li salvi spenti come "tuoi"
		// (a fine riunione resterebbero spenti per sempre). Come setModeOpt. Mentre la riunione cambia la
		// pausa non riparte (ottNotificheInizio guarda riunioneModo).
		if riunione {
			if _, err := os.Stat(fileUfficio("riunione")); os.IsNotExist(err) {
				ottNotificheFine()
			}
		}
		logPath := filepath.Join(appDir, "logs", "tasso_"+time.Now().Format("20060102_150405")+".txt")
		potaRegistri(filepath.Join(appDir, "logs"), registriDaTenere)
		lf, _ := apriLogApp(logPath, os.O_RDWR|os.O_CREATE|os.O_TRUNC) // come os.Create, senza giunzioni
		defer func() {
			if lf != nil {
				lf.Close()
			}
		}()
		logLine := func(s string) {
			if lf != nil {
				t := trGo(s)                                                // il file di registro nella lingua di Tasso
				if strings.Contains(t, `:\`) || strings.Contains(t, `\\`) { // 3.3.5: nei percorsi c'è il nome dell'utente: sullo schermo sì, nel file no
					t = senzaDatiUtente(t)
				}
				fmt.Fprintln(lf, time.Now().Format("15:04:05")+"  "+t)
			}
			emit("onLog", s)
		}
		// 3.3.4: il titolo di un passaggio. Il nome si traduce da solo ("» Cestino" intero non è nel
		// dizionario e nel file restava in italiano); la pagina riceve il nome originale e lo traduce lei.
		logPasso := func(nome string) {
			if lf != nil {
				fmt.Fprintln(lf, time.Now().Format("15:04:05")+"  » "+trGo(nome))
			}
			emit("onLog", "» "+nome)
		}

		list := make([]map[string]interface{}, 0, len(sel))
		for _, s := range sel {
			list = append(list, map[string]interface{}{"id": s.ID, "name": s.Name, "minutes": s.Minutes})
		}
		emit("onRunStart", map[string]interface{}{"level": level, "steps": list, "end": fine})
		logLine(fmt.Sprintf(trGo("Tasso %s - inizio (%d passaggi)"), appVersion, len(sel)))
		// fin331-17 (6): per il tecnico, solo nel file (non nella finestra): livello, chi l'ha avviata, permessi
		soloFile := func(s string) {
			if lf != nil {
				fmt.Fprintln(lf, time.Now().Format("15:04:05")+"  "+s)
			}
		}
		{
			chi := "avviata da te"
			if scheduledRun.Load() || runAuto.Load() {
				chi = "programmata"
			}
			adm := "no"
			if elevato() {
				adm = "sì"
			}
			soloFile(fmt.Sprintf("   livello %d, %s, amministratore: %s", level, chi, adm))
		}

		snapOK := true
		for _, s := range sel {
			if passoConFoto[s.ID] {
				snapOK = ensureSnapshot() // salva le impostazioni originali prima di cambiarle
				break
			}
		}
		setMu.Lock()
		benchOn := settings.BenchAround && level > 0
		setMu.Unlock()
		var before benchResult
		battPrima := onBattery() // C1B-6: il voto prima/dopo solo con la stessa corrente
		if benchOn {
			logLine("Voto al PC prima della pulizia (circa 20 secondi)…")
			before = runBench("prima")
		}
		start := time.Now()
		var total int64
		slow := 0 // passaggi saltati perché troppo lenti
		freePrima := spazioLiberoDischi()
		reboot := false
		done := 0
		errori := 0   // passaggi di pulizia non riusciti (errore vero, non saltati apposta)
		problemi := 0 // passaggi saltati, fermati o non riusciti: il riepilogo non li conta come fatti
		var doneNames []string
		var passi []passoFatto // per il "Bentornato"
		wuInst := 0
		wuCacheSaltata := false
		stati := make([]string, len(sel)) // com'è andato ogni passaggio (statoPasso), per il riepilogo
		daRifare := map[string]bool{}     // 3.3.4: cache di Windows Update e componenti: lasciati perché Windows aggiorna?
		var aperti []string               // 3.3.4: programmi aperti saltati
		// 3.3.2: passaggi saltati perché Windows Update lavorava, da riprovare a fine pulizia
		type daRiprovare struct {
			indice, passo int
			problema      bool // contato fra i problemi al primo giro
		}
		var riprova []daRiprovare
		riavvioPrima := wuRiavvioInAttesa() // c'era già prima di partire: riprovare senza riavviare non serve
		// 3.3.4: Windows sta lavorando ai suoi aggiornamenti (spesso solo una ricerca): prima di saltare
		// "Cache di Windows Update" e "Pulizia componenti" aspetto un po'. Non lo fermo mai: interrompere
		// un'installazione può rovinare Windows. Con un riavvio in attesa aspettare non serve.
		attesaWU := func(idx int, max time.Duration) string {
			m := windowsUpdateOccupato()
			if m != wuocc.Lavora {
				return m
			}
			t := fmt.Sprintf(trGo("Windows sta lavorando ai suoi aggiornamenti: aspetto che finisca (al massimo %d min)."), int(max/time.Minute))
			logLine("   " + t)
			emit("onStepInfo", map[string]interface{}{"index": idx, "text": t})
			m = aspettaWindowsUpdate(max, func() bool { return cancelReq.Load() || runCtx().Err() != nil })
			emit("onStepInfo", map[string]interface{}{"index": idx, "text": ""})
			return m
		}
		// riprovaWU: rifà i passaggi lasciati per dopo. Si prova prima dei passaggi che riaccendono Windows
		// Update o chiedono un riavvio (chiedeWindowsUpdate) e poi in fondo. ultimo: quello che resta è saltato.
		riprovaWU := func(max time.Duration, ultimo bool) {
			if len(riprova) == 0 || (cancelReq.Load() && !ultimo) {
				return
			}
			if cancelReq.Load() { // fermata da te: non si riprova, e sullo schermo non resta "ci riprovo dopo"
				for _, rp := range riprova {
					emit("onStepDone", map[string]interface{}{"index": rp.indice, "freed": 0, "stato": "saltato"})
				}
				riprova = nil
				return
			}
			primo := riprova[0].indice
			emit("onStepStart", map[string]interface{}{"index": primo})
			logLine("Riprovo i passaggi lasciati per dopo.")
			m := attesaWU(primo, max)
			// Un riavvio "in attesa" comparso durante la pulizia può essere solo un segno di passaggio della
			// riparazione di Windows (visto sul PC di Sergio il 25/12: c'era alle 02:31 e alle 02:50 non più).
			for i := 0; ultimo && m == wuocc.Riavvio && !riavvioPrima && !reboot && i < 12 && !cancelReq.Load(); i++ {
				time.Sleep(5 * time.Second)
				m = attesaWU(primo, max)
			}
			var ancora []daRiprovare
			if m != wuocc.Libero || cancelReq.Load() {
				if ultimo && m == wuocc.Riavvio {
					reboot = true
					logLine("Windows aspetta un riavvio per finire un aggiornamento: riavvia il PC e rifai questi passaggi.")
				} else if ultimo && m == wuocc.Lavora {
					logLine("Windows Update lavora ancora: lascio questi passaggi per la prossima pulizia.")
				}
				if !ultimo {
					emit("onStepDone", map[string]interface{}{"index": primo, "freed": 0, "stato": "dopo"})
					return
				}
				ancora = riprova
			} else {
				for n, rp := range riprova {
					s := sel[rp.indice]
					idx := rp.indice
					if cancelReq.Load() { // 3.3.4: fermata da te mentre riprovo: gli altri restano saltati
						ancora = append(ancora, riprova[n:]...)
						break
					}
					emit("onStepStart", map[string]interface{}{"index": idx})
					logPasso(s.Name)
					r := eseguiPasso(runCtx(), s, func(m string) { logLine("   " + m) }, func(f float64) {
						emit("onStepProgress", map[string]interface{}{"index": idx, "frac": f})
					}, func(t string) {
						emit("onStepInfo", map[string]interface{}{"index": idx, "text": t})
					})
					total += r.Freed
					liberati.Store(total)
					if r.Reboot {
						reboot = true
					}
					stato := statoPasso(r, cancelReq.Load())
					passi[rp.passo] = passoFatto{Nome: s.Name, Liberato: r.Freed, Saltato: stato == "saltato" || stato == "errore", InParte: stato == "parte"}
					stati[idx] = stato
					wuOcc := ""
					if r.Skipped && !r.Failed {
						wuOcc = windowsUpdateOccupato()
					}
					// fermata da te: quello che Windows aveva fatto saltare resta da rifare
					daRifare[s.ID] = wuOcc != "" || (stato == "saltato" && cancelReq.Load())
					if s.ID == "wu_cache" && stato == "ok" {
						wuCacheSaltata = false
					}
					problema := statoProblema(s.ID, stato, r, wuOcc)
					if problema != rp.problema {
						if problema {
							problemi++
						} else {
							problemi--
						}
						probl.Store(int32(problemi))
					}
					if stato == "errore" && passoChePulisce[s.ID] {
						errori++
					}
					if wuOcc != wuocc.Libero && !ultimo {
						rp.problema = problema
						ancora = append(ancora, rp)
						emit("onStepDone", map[string]interface{}{"index": idx, "freed": r.Freed, "stato": "dopo"})
						continue
					}
					soloFile("   → " + stato)
					emit("onStepDone", map[string]interface{}{"index": idx, "freed": r.Freed, "stato": stato})
				}
			}
			if ultimo {
				for _, rp := range ancora { // sullo schermo erano "ci riprovo dopo"
					emit("onStepDone", map[string]interface{}{"index": rp.indice, "freed": 0, "stato": "saltato"})
				}
				ancora = nil
			}
			riprova = ancora
		}
		for i, s := range sel {
			if cancelReq.Load() {
				logLine("Interrotto da te: i passaggi rimanenti sono stati saltati.")
				break
			}
			if chiedeWindowsUpdate[s.ID] {
				riprovaWU(time.Minute, false)
			}
			emit("onStepStart", map[string]interface{}{"index": i})
			logPasso(s.Name)
			if passoConFoto[s.ID] && s.ID != "backup" && !snapOK {
				// Senza la foto di com'era Windows non si potrebbe tornare indietro: lo salto.
				logLine("   Saltato: non sono riuscito a salvare com'era Windows, quindi per sicurezza non cambio niente.")
				passi = append(passi, passoFatto{Nome: s.Name, Saltato: true})
				stati[i] = "saltato"
				done++
				fatti.Store(int32(done))
				problemi++
				probl.Store(int32(problemi))
				soloFile("   → saltato")
				emit("onStepDone", map[string]interface{}{"index": i, "freed": 0, "stato": "saltato"})
				continue
			}
			idx := i
			if s.ID == "wu_cache" || s.ID == "dism_cleanup" {
				attesaWU(idx, 2*time.Minute)
			}
			lastProg := -1.0
			r := eseguiPasso(runCtx(), s, func(m string) { logLine("   " + m) }, func(f float64) {
				if f-lastProg >= 0.01 || f >= 1 { // al massimo 100 aggiornamenti per passaggio
					lastProg = f
					emit("onStepProgress", map[string]interface{}{"index": idx, "frac": f})
				}
			}, func(t string) {
				emit("onStepInfo", map[string]interface{}{"index": idx, "text": t})
			})
			if r.TooSlow {
				slow++
			}
			// la frase degli script bloccati o dei permessi l'ha già scritta il passaggio: non la ripeto
			if r.Err != nil && !cancelReq.Load() && r.Freed == 0 && !errors.Is(r.Err, errScriptBloccati) && !errors.Is(r.Err, errServeAmministratore) {
				logLine("   (dettaglio tecnico: " + r.Err.Error() + ")")
			}
			total += r.Freed
			liberati.Store(total)
			rebootGia := reboot
			if r.Reboot {
				reboot = true
			}
			if s.ID == "winupdate" {
				wuInst += r.WUInst
			}
			if s.ID == "wu_cache" && r.Skipped {
				wuCacheSaltata = true // Windows stava aggiornando: il riepilogo lo ricorda (Tasso 3.1.1)
			}
			done++
			fatti.Store(int32(done))
			doneNames = append(doneNames, s.Name)
			// Stato onesto del passaggio: la spunta verde solo se è andato davvero.
			stato := statoPasso(r, cancelReq.Load())
			// Nel "Bentornato" un passaggio non riuscito non compare tra quelli fatti.
			passi = append(passi, passoFatto{Nome: s.Name, Liberato: r.Freed, Saltato: stato == "saltato" || stato == "errore", InParte: stato == "parte"})
			stati[i] = stato
			// quello lasciato apposta (Windows sta aggiornando, programmi aperti) non è un passaggio
			// "non andato": il riepilogo lo spiega già con la sua nota
			wuOcc := ""
			if s.ID == "wu_cache" || s.ID == "dism_cleanup" {
				if r.Skipped && !r.Failed {
					wuOcc = windowsUpdateOccupato()
				}
				// fermata da te prima di farlo: non è "fatto", quello lasciato da una pulizia di prima resta da rifare
				if wuOcc != "" || stato == "ok" || !cancelReq.Load() {
					daRifare[s.ID] = wuOcc != ""
				}
			}
			problema := statoProblema(s.ID, stato, r, wuOcc)
			if problema {
				problemi++
				probl.Store(int32(problemi))
			}
			for _, n := range r.Aperti {
				if !slices.Contains(aperti, n) {
					aperti = append(aperti, n)
				}
			}
			// Per la data dell'ultima pulizia contano solo i passaggi che puliscono: un punto di
			// ripristino che Windows non permette (es. criterio aziendale) o una riparazione/controllo
			// non riusciti hanno già il loro segno rosso, ma la pulizia è stata fatta.
			if stato == "errore" && passoChePulisce[s.ID] {
				errori++
			}
			soloFile("   → " + stato) // fin331-17 (6): l'esito di ogni passaggio anche nel file
			mostra := stato
			rifaro := wuOcc == wuocc.Lavora || (wuOcc == wuocc.Riavvio && !riavvioPrima)
			if rifaro && !cancelReq.Load() {
				reboot = rebootGia // il riavvio può essere solo di passaggio: se serve davvero lo dice l'ultimo tentativo
				mostra = "dopo"    // niente punto esclamativo: ci riprovo io più avanti
				logLine("   Lo lascio per dopo: ci riprovo io prima di finire.")
			}
			emit("onStepDone", map[string]interface{}{"index": i, "freed": r.Freed, "stato": mostra})
			if rifaro {
				riprova = append(riprova, daRiprovare{indice: i, passo: len(passi) - 1, problema: problema})
			}
		}
		riprovaWU(5*time.Minute, true)
		// Spazio liberato onesto: oltre alla somma di quello che i passaggi dicono di aver tolto,
		// misuro lo spazio libero dei dischi prima e dopo (DISM, Ottimizzazione recapito, punti di
		// ripristino e Windows stesso liberano spazio che i passaggi non sanno contare). Aspetto un
		// attimo perché Windows finisca di liberarlo. Mai un numero negativo (spazioOnesto).
		somma := total
		// Solo passaggi di Risolvi (livello 0): controllano o cambiano impostazioni, non puliscono.
		// I pochi che tolgono file lo contano da soli; la differenza dei dischi qui sarebbe solo
		// quello che Windows e i programmi scrivono o tolgono nel frattempo (es. "liberati 20 KB"
		// dopo un controllo in sola lettura), quindi non la uso.
		soloRisolvi := soloPassiRisolvi(sel)
		// Tutti i passaggi di pulizia contano da soli quello che tolgono (anche DISM e Ottimizzazione
		// recapito): la differenza dei dischi la uso solo se c'è un passaggio che non sa contarlo. Se
		// no sarebbe anche lo spazio liberato da Windows o da altri programmi in quei minuti, e
		// "Liberati" direbbe più di quello che Tasso ha fatto (e non tornerebbe con "Da liberare").
		if !contieneUnPasso(sel, passoSenzaConto) {
			freePrima = nil
		}
		if len(freePrima) > 0 && !soloRisolvi {
			select {
			case <-runCtx().Done():
			case <-time.After(5 * time.Second):
			}
			reale := diffSpazioLibero(freePrima, spazioLiberoDischi())
			total = spazioOnesto(somma, reale)
			if total != somma {
				logLine(fmt.Sprintf(trGo("Spazio liberato: i passaggi ne hanno contato %s, sui dischi ne è tornato libero %s: ti dico quello vero dei dischi."), fmtBytes(somma), fmtBytes(reale)))
			}
		}
		if slow > 0 {
			logLine(fmt.Sprintf(trGo("Passaggi fermati prima della fine perché troppo lenti: %d (li puoi rifare da soli più tardi)."), slow))
		}
		dur := time.Since(start)
		if soloRisolvi && total <= 0 {
			logLine(fmt.Sprintf(trGo("Fine: durata %s"), fmtDurata(dur)))
		} else {
			logLine(fmt.Sprintf(trGo("Fine: liberati %s in %s"), fmtBytes(total), fmtDurata(dur)))
		}
		// L'ultima pulizia si segna solo se è andata davvero (nessun passaggio non riuscito).
		// 3.3.3: fermata da te (anche durante l'ultimo passaggio) non conta come pulizia fatta.
		if level > 0 && done == len(sel) && errori == 0 && !cancelReq.Load() {
			updateSettings(func(st *Settings) {
				st.LastClean = &LastClean{Date: time.Now().Format("2006-01-02"), Level: level, Freed: total}
			})
			discordAfterClean(total)
		}
		if benchOn && !cancelReq.Load() {
			logLine("Voto al PC dopo la pulizia…")
			after := runBench("dopo")
			if onBattery() != battPrima {
				// C1B-6 (3.3.3): corrente cambiata a metà: niente confronto (sarebbe finto)
				logLine(msgCorrenteCambiata(battPrima))
				emit("onBench", map[string]interface{}{"result": after, "before": nil, "history": benchHistory()})
			} else {
				if before.Light >= 0 && after.Light >= 0 { // "—" (non misurata): niente prima/dopo inventato
					logLine(fmt.Sprintf(trGo("Leggerezza di Windows: %d → %d su 100. Velocità dei componenti: %d → %d su 100."), before.Light, after.Light, score100(before.Score), score100(after.Score)))
				}
				emit("onBench", map[string]interface{}{"result": after, "before": before, "history": benchHistory()})
			}
		}
		cancelled := cancelReq.Load()
		rifare := segnaDaRifare(daRifare)
		nonCompleti, inParte := contaStati(stati)
		shutdown, restart, fineErr := false, false, false
		if fine != fineAcceso && !cancelled {
			riavvia := fine == fineRiavvia
			if riavvia {
				logLine("Quando ha finito: riavvio. Il PC si riavvia tra 60 secondi (puoi annullarlo da Tasso).")
			} else {
				logLine("Quando ha finito: spengo. Il PC si spegne tra 60 secondi (puoi annullarlo da Tasso).")
			}
			msg := trGo("Tasso ha finito la manutenzione: il PC si spegne tra 60 secondi.")
			if riavvia {
				msg = trGo("Tasso ha finito la manutenzione: il PC si riavvia tra 60 secondi.")
			}
			riep := riepilogoPulizia{
				Livello: level, Fine: fine, FinitaAlle: time.Now().Format("15:04"), Quando: time.Now().Unix(),
				Liberato: total, Aggiornamenti: wuInst, Fatti: done, Totale: len(sel), Passi: passi, // i saltati/non riusciti (Saltato) li toglie la finestra "Bentornato"
			}
			if pianificaFine(riavvia, fineSecondi, msg) {
				restart, shutdown = riavvia, !riavvia
				salvaBentornato(riep)
			} else {
				fineErr = true
				bentornatoInSospeso(riep) // se poi "Riavvia adesso" parte, il Bentornato c'è lo stesso
				logLine("Windows non ha accettato il riavvio o lo spegnimento: lo puoi chiedere da Tasso con il pulsante.")
			}
		}
		if !soloRisolvi || total > 0 {
			// L'analisi di prima della pulizia non vale più: finché non arriva quella nuova "Da
			// liberare" dice "—" (non il numero appena tolto). La nuova la chiede la pagina di Tasso
			// su onRunDone; se la pagina non c'è, la chiedo io.
			letturaAnalisi.vecchia()
			time.AfterFunc(3*time.Second, func() {
				letturaAnalisi.mu.Lock()
				serve := !letturaAnalisi.inCorso && !letturaAnalisi.riuscita
				letturaAnalisi.mu.Unlock()
				if serve {
					analyze(false)
				}
			})
		}
		emit("onRunDone", map[string]interface{}{
			"freed":       total,
			"seconds":     int(dur.Seconds()),
			"reboot":      reboot,
			"cancelled":   cancelled,
			"done":        done,
			"problemi":    problemi,
			"total":       len(sel),
			"log":         logPath,
			"shutdown":    shutdown,
			"restart":     restart,
			"end":         fine,
			"endErr":      fineErr,
			"endSecs":     fineSecondi,
			"updates":     wuInst,
			"wuSkipped":   wuCacheSaltata,
			"nonCompleti": nonCompleti, // passaggi non finiti del tutto (saltati, non riusciti, in parte)
			"inParte":     inParte,
			"daRifare":    rifare,
			"aperti":      aperti,
			"settings":    getSettings(),
		})
		go func() { defer guard("numeri"); statsRun(level, doneNames, total, int(dur.Seconds()), cancelled) }()
		autoRiavvioServe.Store(reboot && !restart && !shutdown)
		go func() { defer guard("runner.go:maybeAutoExit"); maybeAutoExit() }()
	}()
	return "ok"
}

// statoPasso: com'è andato un passaggio, detto com'è. "ok" (spunta verde) solo se è finito davvero.
// 3.3.4: "parte" se si è fermato prima della fine (errore, troppo lento, fermato da te) ma qualcosa
// l'ha fatto, o se lo script dice PARTE. Prima un errore con dei byte liberati aveva la spunta verde.
func statoPasso(r psResult, annullato bool) string {
	fermato := r.TooSlow || r.Skipped || (r.Err != nil && annullato)
	fatto := r.Freed > 0 || r.WUInst > 0
	switch {
	case (fermato || r.Err != nil) && !r.Failed && fatto:
		return "parte"
	case fermato:
		return "saltato"
	case r.Failed || r.Err != nil:
		return "errore"
	case r.InParte:
		return "parte"
	}
	return "ok"
}

// statoProblema: il passaggio va contato fra quelli "non andati"? No se è andato (anche in parte) o se
// l'ho lasciato apposta e il riepilogo lo spiega: Windows sta aggiornando, o i programmi sono aperti.
func statoProblema(id, stato string, r psResult, wuOccupato string) bool {
	if stato == "ok" || stato == "parte" {
		return false
	}
	apposta := r.Skipped && !r.Failed && (id == "wu_cache" || wuOccupato != "" || len(r.Aperti) > 0)
	return !apposta
}

// contaStati: quanti passaggi non sono finiti del tutto e, fra questi, quanti sono fatti in parte.
func contaStati(stati []string) (nonCompleti, inParte int) {
	for _, s := range stati {
		switch s {
		case "parte":
			nonCompleti++
			inParte++
		case "saltato", "errore":
			nonCompleti++
		}
	}
	return
}

// soloPassiRisolvi: true se tutti i passaggi sono di Risolvi (livello 0, nessuna pulizia).
// passoSenzaConto: passaggi che possono liberare spazio senza saperlo contare (aggiornamenti e
// riparazioni di Windows). dism_cleanup non c'è: conta da solo lo spazio che libera.
var passoSenzaConto = map[string]bool{"winupdate": true, "drivers": true, "repair": true}

// contieneUnPasso: fra i passaggi scelti ce n'è almeno uno dell'insieme.
func contieneUnPasso(sel []Step, ids map[string]bool) bool {
	for _, x := range sel {
		if ids[x.ID] {
			return true
		}
	}
	return false
}

func soloPassiRisolvi(sel []Step) bool {
	for _, x := range sel {
		if x.Level > 0 {
			return false
		}
	}
	return len(sel) > 0
}

// spazioLiberoDischi: lo spazio libero di ogni disco fisso (C:, D:...), per lettera.
func spazioLiberoDischi() map[string]uint64 {
	out := map[string]uint64{}
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return out
	}
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		rp, err := windows.UTF16PtrFromString(root)
		if err != nil || windows.GetDriveType(rp) != windows.DRIVE_FIXED {
			continue
		}
		// lo spazio per l'utente (come liveStats ed Esplora file), non quello di tutto il disco:
		// con le quote disco sono diversi, e Tasso deve dire un solo numero dappertutto
		var free, tot, totFree uint64
		if windows.GetDiskFreeSpaceEx(rp, &free, &tot, &totFree) == nil {
			out[root] = free
		}
	}
	return out
}

// fmtBytes: lo stesso formato di fmtBytes in ui/index.html e fmtByte in ui/dock.html, così Tasso e
// l'isola scrivono lo stesso numero ("2,1 GB", mai "2,14 GB" da una parte e "2,1 GB" dall'altra):
// KB e MB interi, GB e TB con un decimale, l'unità scelta sul numero già arrotondato; virgola
// decimale (punto in inglese) e Ko/Mo/Go/To in francese.
func fmtBytes(b int64) string {
	u := [4]string{"KB", "MB", "GB", "TB"}
	if curLang() == "fr" {
		u = [4]string{"Ko", "Mo", "Go", "To"}
	}
	dec := func(x float64) string {
		// metà sempre verso l'alto, come toFixed della pagina (con %.1f Go va verso il pari:
		// 2,25 GB diventava "2,2" nel registro e "2,3" nella finestra)
		t := strconv.FormatFloat(math.Floor(x*10+0.5)/10, 'f', 1, 64)
		if !isEN() {
			t = strings.Replace(t, ".", ",", 1)
		}
		return t
	}
	f := float64(b)
	switch {
	case b > 0 && b < 1024:
		return "< 1 " + u[0]
	case math.Round(f/(1<<10)) < 1024:
		return fmt.Sprintf("%.0f %s", math.Round(f/(1<<10)), u[0])
	case math.Round(f/(1<<20)) < 1024:
		return fmt.Sprintf("%.0f %s", math.Round(f/(1<<20)), u[1])
	case math.Round(f/(1<<30)*10)/10 < 1024:
		return dec(f/(1<<30)) + " " + u[2]
	default:
		return dec(f/(1<<40)) + " " + u[3]
	}
}

// fmtDurata: "2 min 5 s", "1 h 2 min" o "40 s" (prima il formato di Go: "2m5s", "1h2m5s").
func fmtDurata(d time.Duration) string {
	sec := int(d.Round(time.Second).Seconds())
	h, m, s := sec/3600, sec%3600/60, sec%60
	switch {
	case h > 0 && m > 0:
		return fmt.Sprintf("%d h %d min", h, m)
	case h > 0:
		return fmt.Sprintf("%d h", h)
	case m > 0 && s > 0:
		return fmt.Sprintf("%d min %d s", m, s)
	case m > 0:
		return fmt.Sprintf("%d min", m)
	default:
		return fmt.Sprintf("%d s", s)
	}
}

// lettura: un controllo lungo (PowerShell) che risponde alla pagina con un emit. Ne gira uno solo
// alla volta; dopo un cambio di lingua (riusa) la pagina nuova riceve l'ultimo risultato già pronto
// invece di far ripartire un altro PowerShell (i18n.go: la pagina si ricarica a ogni cambio).
type lettura struct {
	mu      sync.Mutex
	inCorso bool
	ancora  bool // chiesta di nuovo mentre girava (es. dopo una pulizia): rifaccio una volta
	dati    map[string]interface{}
	// riuscita: l'ultimo giro ha dato un risultato. dati resta quello dell'ultimo giro riuscito
	// (per "riusa"), ma chi mostra un numero dal vivo deve dire "—" se l'ultimo giro è fallito.
	riuscita bool
	fine     time.Time // quando è finito l'ultimo giro
}

// recente: un giro sta girando o è finito da meno di d (analisi_viva.go non ne fa partire un altro).
func (l *lettura) recente(d time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.inCorso || (!l.fine.IsZero() && time.Since(l.fine) < d)
}

func (l *lettura) chiedi(riusa bool, evento string, f func() map[string]interface{}) {
	l.mu.Lock()
	if l.inCorso { // il risultato arriverà comunque alla pagina di adesso
		l.ancora = l.ancora || !riusa
		l.mu.Unlock()
		return
	}
	// si riusa solo un giro ancora valido: dopo una pulizia (vecchia) i numeri di prima non sono più veri
	if riusa && l.dati != nil && l.riuscita {
		d := l.dati
		l.mu.Unlock()
		emit(evento, d)
		return
	}
	l.inCorso = true
	l.mu.Unlock()
	go func() {
		defer guard("runner.go:lettura " + evento)
		defer func() { // anche se f si ferma con un errore, la prossima richiesta può ripartire
			l.mu.Lock()
			l.inCorso, l.ancora, l.fine = false, false, time.Now()
			l.mu.Unlock()
		}()
		for {
			d := f()
			l.mu.Lock()
			if d != nil {
				l.dati = d
			}
			di := l.ancora
			l.riuscita = d != nil && !di // chiesta di nuovo: questo giro è già vecchio
			l.ancora = false
			l.mu.Unlock()
			if !di {
				emit(evento, d)
				return
			}
		}
	}()
}

// vecchia: i dati non valgono più (es. dopo una pulizia): chi mostra un numero dal vivo dice "—"
// finché non arriva il giro nuovo. Se un giro sta già girando, è partito prima: lo rifaccio.
func (l *lettura) vecchia() {
	l.mu.Lock()
	l.riuscita = false
	if l.inCorso {
		l.ancora = true
	}
	l.mu.Unlock()
}

var letturaAnalisi, letturaHardware lettura

func analyze(riusa bool) {
	letturaAnalisi.chiedi(riusa, "onAnalysis", func() map[string]interface{} {
		r := runPS(analyzeScript, 3*time.Minute, nil)
		var data map[string]interface{}
		if r.JSON != "" {
			_ = json.Unmarshal([]byte(r.JSON), &data)
		}
		return data
	})
}

func hardwareInfo(riusa bool) {
	letturaHardware.chiedi(riusa, "onHardware", leggiHardware)
}

// componentiPC: i componenti letti da hardwareScript, con pc.laptop deciso da portatileDa (lo stesso di
// Ottimizza tutto). 3.3.5: le due letture vanno insieme, prima la seconda aspettava la prima.
func componentiPC() map[string]interface{} {
	portatile := make(chan bool, 1)
	go func() {
		si := false
		defer func() { portatile <- si }()
		defer guard("runner.go:portatile")
		p, dubbio := portatileDa(leggiInfoPC())
		si = p && !dubbio
	}()
	var data map[string]interface{}
	if r := runPS(hardwareScript, 2*time.Minute, nil); r.JSON != "" {
		_ = json.Unmarshal([]byte(r.JSON), &data)
	}
	if pc, ok := data["pc"].(map[string]interface{}); ok {
		pc["laptop"] = <-portatile
	}
	return data
}

func leggiHardware() map[string]interface{} {
	data := componentiPC()
	// Risoluzione e Hz dello schermo principale: Windows li dà giusti per ogni schermo, mentre WMI
	// ne dà uno solo per scheda video (spesso quello sbagliato con più monitor).
	if data != nil {
		// Tutti gli schermi collegati (prima il principale), non solo il principale (chiesto da Sergio).
		var tutti []map[string]interface{}
		for _, s := range screens() {
			m := map[string]interface{}{"res": fmt.Sprintf("%dx%d", s.W, s.H), "hz": s.Hz, "maxHz": s.MaxHz, "monitor": s.Monitor, "primary": s.Primary}
			if s.Primary {
				data["screen"] = m
				tutti = append([]map[string]interface{}{m}, tutti...)
			} else {
				tutti = append(tutti, m)
			}
		}
		data["screens"] = tutti
	}
	return data
}

var modeMu sync.Mutex

// setMode cambia modalità e dice se ci è riuscita.
func setMode(id string) bool { return setModeOpt(id, false) }

// setModeOpt: noPiano = la modalità la mette la modalità gioco automatica con il portatile a batteria:
// Gaming e FPS non cambiano il piano energetico (come il Boost).
func setModeOpt(id string, noPiano bool) bool {
	script, ok := modeScripts[id]
	if !ok {
		emit("onModeDone", map[string]interface{}{"id": id, "ok": false, "msgs": []string{"Modalità sconosciuta"}})
		return false
	}
	modeMu.Lock()
	defer modeMu.Unlock()
	// correzioni-4 (BUG-C4-01, U4-O3): se la Modalità riunione sta partendo o spegnendosi aspetto che abbia
	// finito, così lo script vede com'è davvero (e non riscrive il file di una riunione appena spenta).
	if !modoAspettaRiunione(3 * time.Minute) {
		// correzioni-5 (gaming-B): la riunione poteva anche spegnersi: non dico "è accesa"
		emit("onModeDone", map[string]interface{}{"id": id, "ok": false, "msgs": []string{modipc.MsgInCorso}})
		return false
	}
	defer riunioneModo.ModoFine()
	alimentazioneSospesaOra() // 3.3.5: prima di guardare com'era e di cambiare
	// Ottimizza tutto: se i fumetti delle notifiche sono in pausa per una partita, li rimetto com'erano
	// prima che la foto e Save-Prev li salvino spenti come "tuoi" (tornando a Normale resterebbero spenti per sempre).
	// Con una modalità per i giochi accesa la pausa non riparte: le notifiche le gestisce lei.
	ottNotificheFine()
	if !ensureSnapshot() {
		emit("onModeDone", map[string]interface{}{"id": id, "ok": false, "msgs": []string{"Non riesco a salvare com'era Windows, quindi per sicurezza non cambio niente. Riprova tra poco."}})
		return false
	}
	// Le impostazioni "tue" si salvano solo se adesso il PC è in Normale (o com'era):
	// se è già in Gaming/FPS/Film salverei quelle messe da Tasso.
	setMu.Lock()
	prev := settings.Mode
	setMu.Unlock()
	canSave := "$TassoCanSave = $false\n"
	if prev == "" || prev == "normale" || prev == "originale" {
		canSave = "$TassoCanSave = $true\n"
	}
	// Se il Boost ha tolto l'accelerazione del mouse (solo finché gioca), Save-Prev deve salvare
	// quella di prima, non lo 0,0,0 di adesso: se no "Normale" la spegnerebbe per sempre.
	mousePrev := "$TassoMousePrev = ''\n"
	// 3.3.2 Silenziosa: la ricerca di Windows fermata dal Boost resta in pausa e passa alla
	// Silenziosa (che la riprende uscendo), così il Boost spegnendosi non la riaccende.
	ricercaBoost := "$TassoRicercaDalBoost = $false\n"
	bMu.Lock()
	if m := loadBoost().Mouse; m != nil {
		mousePrev = fmt.Sprintf("$TassoMousePrev = '%d,%d,%d'\n", m[0], m[1], m[2])
	}
	if id == "silenzioso" {
		if p := loadBoost().Piu; p != nil && hasStr(p.Servizi, "WSearch") {
			ricercaBoost = "$TassoRicercaDalBoost = $true\n"
		}
	}
	bMu.Unlock()
	// Undo-FpsMouse rimette l'accelerazione solo uscendo da FPS competitivo (che l'aveva spenta).
	fromFps := "$TassoFromFps = $false\n"
	if prev == "fps" {
		fromFps = "$TassoFromFps = $true\n"
	}
	// Modalità riunione accesa: notifiche spente e piano al massimo li ha messi lei. Save-Prev salva
	// quelli di prima della riunione (dal suo file) e nessuna modalità riaccende le notifiche.
	riunione := riunionePrima(fileUfficio("riunione"))
	if strings.HasPrefix(riunione, "$TassoInMeeting = $true") && !strings.Contains(riunione, "$TassoMeetOk = $true") {
		canSave = "$TassoCanSave = $false\n" // file illeggibile: non so com'era, non salvo niente come "tuo"
	}
	batt := "$TassoBatteria = $false\n"
	if onBattery() {
		batt = "$TassoBatteria = $true\n"
	}
	if noPiano {
		batt += "$TassoNoPiano = $true\n"
	} else {
		batt += "$TassoNoPiano = $false\n"
	}
	var msgs []string
	updateSettings(func(s *Settings) { s.ModoInArrivo = id })
	r := runPS(canSave+mousePrev+fromFps+riunione+batt+ricercaBoost+script, 2*time.Minute, func(m string) { msgs = append(msgs, m) })
	updateSettings(func(s *Settings) {
		s.ModoInArrivo = ""
		if r.Err == nil {
			s.Mode = id
		}
	})
	if r.Err == nil {
		if strings.HasSuffix(ricercaBoost, "$true\n") {
			silenziosaPrendeRicerca()
		}
	}
	emit("onModeDone", map[string]interface{}{"id": id, "ok": r.Err == nil, "msgs": msgs, "settings": getSettings()})
	dockModoAggiorna(false, "") // Tasso Island mostra subito la modalità nuova (anche quella messa dal Boost)
	return r.Err == nil
}

// modoInterrotto (3.3.5): all'avvio, se la corrente è andata via (o Tasso è caduto) a metà di una modalità, il nome
// torna quello vero: se no la pagina diceva Normale con il PC in Gaming, e finita la partita nessuno rimetteva.
func modoInterrotto() {
	setMu.Lock()
	cur, arrivo, prima := settings.Mode, settings.ModoInArrivo, settings.ModeBeforeGame
	setMu.Unlock()
	if arrivo == "" {
		return
	}
	bMu.Lock()
	b := loadBoost()
	// tornava quella di prima della partita o del Boost: col nome vecchio Tasso finisce di rimetterla adesso
	tornava := arrivo != "normale" && (arrivo == prima || (!b.On && arrivo == b.PrevMode))
	bMu.Unlock()
	v, _ := regDword(registry.CURRENT_USER, `Software\Tasso\PrimaDelleModalita`, "Ok")
	m := cur
	if !tornava {
		m = modoRimasto(cur, arrivo, v == 1)
	}
	updateSettings(func(s *Settings) { s.Mode, s.ModoInArrivo = m, "" })
	scriviAvvio("una modalità si era interrotta a metà (" + modipc.Nome(arrivo) + "): adesso risulta " + modipc.Nome(m))
}

// modoRimasto: la modalità dopo un'interruzione. salvato = c'è il "com'era" di Save-Prev: ogni modalità lo scrive
// tutto prima di cambiare qualcosa, e Normale lo toglie solo dopo aver rimesso tutto.
func modoRimasto(cur, arrivo string, salvato bool) string {
	if _, ok := modeScripts[arrivo]; !ok || salvato == (arrivo == "normale") {
		return cur
	}
	return arrivo
}

// riunionePrima: le variabili per gli script delle modalità con la Modalità riunione accesa.
// $TassoMeetToast e $TassoMeetPlan sono le notifiche e il piano di prima della riunione, letti dal
// suo file e controllati (solo 0/1 e un GUID: niente altro finisce nello script). $TassoMeetPlanTasso
// (correzioni-3, UFF3-01) è il piano messo dalla riunione (planTasso: ” se non l'ha cambiato, '*' se
// il file è di una versione di prima, senza planTasso).
func riunionePrima(f string) string {
	b, err := os.ReadFile(f)
	if err != nil {
		return "$TassoInMeeting = $false\n$TassoMeetOk = $false\n$TassoMeetToast = '1'\n$TassoMeetPlan = ''\n$TassoMeetPlanTasso = ''\n$TassoMeetFile = ''\n"
	}
	file := "$TassoMeetFile = " + psQuote(f) + "\n" // psQuote: anche gli apici tipografici (D’Amico)
	var st struct {
		Toast     interface{} `json:"toast"`
		Plan      string      `json:"plan"`
		PlanTasso *string     `json:"planTasso"`
	}
	if json.Unmarshal(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), &st) != nil {
		return "$TassoInMeeting = $true\n$TassoMeetOk = $false\n$TassoMeetToast = '0'\n$TassoMeetPlan = ''\n$TassoMeetPlanTasso = ''\n" + file
	}
	// toast vuoto: a fine riunione Fine-Riunione toglie il valore e Windows tiene le notifiche accese
	toast := "1"
	if v := fmt.Sprint(st.Toast); v == "0" || v == "1" {
		toast = v
	}
	plan := ""
	if guidPiano.MatchString(st.Plan) {
		plan = st.Plan
	}
	pt := "*"
	if st.PlanTasso != nil {
		pt = ""
		if guidPiano.MatchString(*st.PlanTasso) {
			pt = *st.PlanTasso
		}
	}
	return "$TassoInMeeting = $true\n$TassoMeetOk = $true\n$TassoMeetToast = '" + toast + "'\n$TassoMeetPlan = '" + plan + "'\n$TassoMeetPlanTasso = '" + pt + "'\n" + file
}

var guidPiano = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// togliScript: cancella lo script; se il file è ancora aperto da qualcuno riprova in sottofondo
// (fino a circa un minuto). Quelli che restano li toglie pulisciScriptVecchi al prossimo avvio.
func togliScript(p string) {
	if os.Remove(p) == nil || !esisteFile(p) {
		return
	}
	go func() {
		defer guard("togliScript")
		for i := 0; i < 12; i++ {
			time.Sleep(time.Duration(250*(i+1)) * time.Millisecond)
			if os.Remove(p) == nil || !esisteFile(p) {
				return
			}
		}
	}()
}

func esisteFile(p string) bool { _, err := os.Stat(p); return err == nil }

// passoChePulisce: i passaggi che tolgono file. Solo un loro errore toglie la data dell'ultima
// pulizia; gli altri (punto di ripristino, aggiornamenti, riparazioni, controlli, deframmentazione)
// se non riescono hanno il loro segno rosso, ma la pulizia è stata fatta.
var passoChePulisce = map[string]bool{
	"temp_user": true, "temp_win": true, "recycle": true, "recycle_all": true, "thumbs": true,
	"browser": true, "app_cache": true, "gpu_cache": true, "wu_cache": true, "cleanmgr": true,
	"dism_cleanup": true, "driver_leftovers": true, "old_drivers": true, "game_cache": true, "extra_junk": true,
}

// registriDaTenere: quanti registri delle pulizie (logs\tasso_AAAAMMGG_hhmmss.txt) restano. Prima
// si accumulavano per sempre, uno per ogni pulizia o riparazione.
const registriDaTenere = 100

// potaRegistri: tiene solo gli ultimi n registri tasso_*.txt (il nome ha data e ora, quindi
// l'ordine dei nomi è l'ordine nel tempo). Tocca solo file di Tasso nella sua cartella dati, e li
// toglie dalla radice aperta (togliFileApp): niente giunzioni. Gli altri file (avvio.txt,
// crash.txt) restano.
func potaRegistri(dir string, n int) {
	voci, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	nomi := registriVecchi(voci, n)
	for _, nome := range nomi {
		_ = togliFileApp(filepath.Join(dir, nome))
	}
}

// registriVecchi: i nomi dei registri da togliere (i più vecchi oltre gli ultimi n).
// I due tipi (tasso_ delle pulizie, ottimizza_ di Ottimizza tutto) si contano ognuno per conto suo.
func registriVecchi(voci []os.DirEntry, n int) []string {
	var out []string
	for _, pre := range []string{"tasso_", "ottimizza_"} {
		var reg []string
		for _, v := range voci {
			nome := v.Name()
			if v.Type().IsRegular() && strings.HasPrefix(nome, pre) && strings.HasSuffix(strings.ToLower(nome), ".txt") {
				reg = append(reg, nome)
			}
		}
		if len(reg) <= n {
			continue
		}
		sort.Strings(reg)
		out = append(out, reg[:len(reg)-n]...)
	}
	return out
}
