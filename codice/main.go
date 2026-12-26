// Tasso - pulizia, manutenzione e controllo del PC. Creato da Sergio Tassoni.
package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"tasso/erroriregistro"
	"tasso/traduce"
)

//go:embed ui/index.html
var indexHTML string

const appVersion = "3.3.5"

var (
	wv       webview2.WebView
	appDir   string
	exePath  string
	user32   = windows.NewLazySystemDLL("user32.dll")
	pShowWin = user32.NewProc("ShowWindow")
	pFindWin = user32.NewProc("FindWindowW")
	pSetFg   = user32.NewProc("SetForegroundWindow")
	pMsgBox  = user32.NewProc("MessageBoxW")
)

// avvioT0: quando è partito Tasso, per misurare quanto ci mette ad aprirsi (logs\avvio.txt).
var avvioT0 = time.Now()

func main() {
	hardenProcess()
	// Partito dall'attività \Tasso\Apri Tasso: tengo solo gli argomenti permessi (apri_admin.go).
	argomentiDaAttivita()
	// Tasso.old.exe --guarda-agg=PID: la guardia dell'aggiornamento (aggiornamento_ritorno.go), senza finestra.
	if guardaAggSeChiesto() {
		return
	}
	// Cancellazione sicura chiesta da uno script di pulizia (cancella_sicura.go): niente finestra,
	// niente copia unica, fa il lavoro e chiude.
	if len(os.Args) > 1 && os.Args[1] == argCancellaSicura {
		os.Exit(cancellaSicuraDaRiga(os.Args[2:]))
	}
	// Copie e spostamenti sicuri chiesti da uno script (file_sicuro.go): come sopra, niente finestra.
	if len(os.Args) > 1 && os.Args[1] == argFileSicuro {
		os.Exit(fileSicuroDaRiga(os.Args[2:]))
	}
	// Tasso.exe --chiudi (lo usa l'installatore): chiede al Tasso aperto di chiudersi bene ed esce
	// (0 chiuso, 1 rifiutato o non chiuso in 20 secondi). Niente finestra. Vedi ecosistema.go.
	for _, a := range os.Args[1:] {
		if a == argChiudi {
			os.Exit(chiudiCopiaAperta())
		}
	}
	// Tasso.exe --prepara-apertura (lo usa l'installatore): prepara l'attività \Tasso\Apri Tasso ed esce.
	for _, a := range os.Args[1:] {
		if a == argPreparaApertura {
			os.Exit(preparaAperturaDaRiga())
		}
	}
	// Dalla 3.1.1 il manifest non chiede l'amministratore (niente scudo sull'icona): senza permessi
	// Tasso si riapre dall'attività \Tasso\Apri Tasso, o chiede i permessi a Windows (apri_admin.go).
	if apriConPermessi() {
		return
	}
	// chiave della firma degli elenchi delle traduzioni nei giochi: dove scrivono solo gli amministratori
	traduce.CartellaSicura = cartellaTasso() // ecosistema.go: di base Programmi\Tasso (solo amministratori)
	// Profilo gioco all'accensione del PC (Tasso non parte con Windows): rimetto il profilo e chiudo,
	// senza finestra e senza tenere occupato Tasso, così se lo apri tu si apre normalmente.
	for _, a := range os.Args[1:] {
		if a == "--profile" {
			runProfileOnly()
			return
		}
	}
	// Una sola copia di Tasso alla volta: se è già aperto lo porta in primo piano.
	mname, _ := windows.UTF16PtrFromString("Local\\TassoSingleInstance")
	// La copia aperta tiene il mutex per tutta la sua vita (initialOwner = true).
	h, err := windows.CreateMutex(nil, true, mname)
	// 3.3.3 (AZ8): con --min (la voce RunOnce di rimettiAlProssimoAccesso) Tasso già aperto fa da sé:
	// non lo porto davanti (prima la finestra saltava fuori all'accesso a Windows)
	soloMin := false
	for _, a := range os.Args[1:] {
		soloMin = soloMin || a == "--min"
	}
	if err == windows.ERROR_ACCESS_DENIED && !elevato() {
		if soloMin {
			return
		}
		// Il mutex c'è ma è del Tasso aperto da amministratore (permessi Amministratori/SYSTEM,
		// livello alto): questa copia senza permessi non lo può aprire. Tasso è già aperto: lo
		// porto davanti (se si sta ancora aprendo riprovo per qualche secondo) e non ne apro un altro.
		for i := 0; i < 10 && !bringToFront(); i++ {
			time.Sleep(500 * time.Millisecond)
		}
		return
	}
	if err == windows.ERROR_ALREADY_EXISTS {
		// Pulizia programmata con Tasso già aperto: la passo alla copia aperta, senza disturbare.
		for _, a := range os.Args[1:] {
			if strings.HasPrefix(a, "--auto=") && askRunningInstance(strings.TrimPrefix(a, "--auto=")) {
				return
			}
		}
		// Nessuna finestra: o Tasso si sta ancora aprendo, o è la copia veloce del Profilo gioco
		// all'accensione. Aspetto (al massimo 2 minuti) che la finestra compaia o che l'altra copia finisca.
		// Dopo un aggiornamento la copia vecchia si sta chiudendo: la aspetto e basta.
		afterUpd, autoArg, controllaAgg := false, "", false
		for _, a := range os.Args[1:] {
			afterUpd = afterUpd || a == "--after-update" || a == "--restart"
			controllaAgg = controllaAgg || a == argControllaAgg
			if strings.HasPrefix(a, "--auto=") {
				autoArg = strings.TrimPrefix(a, "--auto=")
			}
		}
		got := false
		for i := 0; i < 120 && !got; i++ {
			if autoArg != "" {
				// Pulizia programmata: la copia aperta forse si sta ancora avviando, riprovo a passargliela.
				if askRunningInstance(autoArg) {
					return
				}
			} else if !afterUpd && soloMin {
				// 3.3.3 (AZ8): la finestra di Tasso c'è già (la cerco come bringToFront, senza portarla davanti)
				c, _ := windows.UTF16PtrFromString("webview")
				t, _ := windows.UTF16PtrFromString("Tasso")
				if hw, _, _ := pFindWin.Call(uintptr(unsafe.Pointer(c)), uintptr(unsafe.Pointer(t))); hw != 0 {
					return
				}
			} else if !afterUpd && bringToFront() {
				if controllaAgg {
					segnalaControllaAgg() // ecoupdate.go: apre Impostazioni → Aggiornamenti e controlla
				}
				return
			}
			ev, _ := windows.WaitForSingleObject(h, 1000)
			got = ev == windows.WAIT_OBJECT_0 || ev == windows.WAIT_ABANDONED
		}
		if !got {
			return
		}
	}
	defer windows.CloseHandle(h)

	exePath, _ = os.Executable()
	lockSelfExe()
	appDir = filepath.Join(os.Getenv("LOCALAPPDATA"), "Tasso")
	_ = creaCartellaApp(filepath.Join(appDir, "logs"))
	startCrashLog()
	go func() { defer guard("wifi-vecchi"); togliWifiVecchi() }() // le password in chiaro lasciate dalle versioni vecchie
	if cartelleVere.TempTassoNota != "" {
		scriviAvvio(cartelleVere.TempTassoNota) // ambiente.go: temporanei non in Programmi\Tasso\lavoro\tmp
	}
	if cartelleVere.LocalNota != "" {
		scriviAvvio(cartelleVere.LocalNota) // ambiente.go, localVera: AppData\Local presa dal profilo vero
	}
	webview2.PanicHook = logPanic
	loadSettings()
	modoInterrotto()
	// Tasso.exe --togli-silenzioso (lo usa il disinstallatore, anche da App e funzionalità):
	// Tasso toglie le sue cose senza finestra ed esce (uninstall.go).
	// Prima di PreparaCartella e di qualsiasi uso delle copie dei giochi: anche --togli-silenzioso
	// deve trovare le copie in Programmi\Tasso\lavoro (traduce/copie_protette.go).
	impostaOspiteTraduce()
	traduce.PreparaCartella()
	if codice, si := togliSilenziosoSeChiesto(); si {
		os.Exit(codice)
	}
	// Installato con Tasso Setup: modalità scelta nell'installatore (ecosistema.go).
	profiloInstallatore, modalitaCambiata := applicaModalitaInstallatore()
	go officeGuardia()
	go ottAllAvvio() // ottimizza_win.go: notifiche durante il gioco, accensione "dopo" in Ufficio

	autoLevel := 0
	minimized := false
	for _, a := range os.Args[1:] {
		switch {
		case strings.HasPrefix(a, "--auto="):
			switch strings.TrimPrefix(a, "--auto=") {
			case "1":
				autoLevel = 1
			case "2":
				autoLevel = 2
			case "3":
				autoLevel = 3
			case "4":
				autoLevel = 4
			case "5":
				autoLevel = 5
			}
		case a == "--min":
			minimized = true
			avvioNascosto.Store(true) // analisi_viva.go: le letture della pagina aspettano la finestra
		case a == "--scheduled":
			scheduledRun.Store(true)
		}
	}

	setMu.Lock()
	if settings.Paused {
		autoLevel = 0 // Tasso è spento: niente pulizie automatiche
	}
	// Prima apertura ("Come userai questo PC?"): nessuna lettura con PowerShell o powercfg finché
	// non premi Continua (analisi_viva.go, primaConfig). La pagina mostra la stessa schermata.
	if !settings.Onboarded && autoLevel == 0 {
		primaConfig.Store(true)
	}
	setMu.Unlock()
	if scheduledRun.Load() && autoLevel == 0 {
		return // attività pianificata con Tasso spento: non apro neanche la finestra
	}
	if scheduledRun.Load() && autoLevel > 0 && occupatoPerPulizia() {
		// stai giocando o sei in chiamata: la pulizia programmata parte quando hai finito
		lvl := autoLevel
		autoLevel = 0
		go func() {
			defer guard("main.go:attesa-gioco")
			time.Sleep(20 * time.Second) // la finestra deve essere pronta per ricevere l'avvio
			avviaQuandoNessunGioco(lvl)
		}()
	}
	if scheduledRun.Load() && autoLevel > 0 {
		markAutoRun(autoLevel, 30*time.Minute) // su un PC lento appena acceso la finestra può metterci un po'

	}
	listenAutoRequests()

	w := newWindow()
	if w == nil && dllSafe {
		// Per sicurezza le DLL si cercano solo in System32. Se così la finestra non si apre
		// (caso raro), riprovo con la ricerca sicura standard di Windows. Il WebView2 si carica
		// sempre dal percorso completo della sua installazione (vedi third_party/go-webview2/webviewloader).
		_ = windows.SetDefaultDllDirectories(windows.LOAD_LIBRARY_SEARCH_DEFAULT_DIRS)
		w = newWindow()
	}
	if w == nil {
		scriviAvvio("WebView2 non partito: " + webview2.UltimoErrore())
		if v, _ := webviewloader.GetInstalledVersion(); v != "" {
			// WebView2 c'è: non mando l'utente a installare una cosa che ha già
			scriviAvvio("WebView2 installato: " + v)
			// fin331-17 (9): con il percorso vero della cartella logs (qui non c'è il pulsante "Apri i registri")
			messageBoxGiaTradotto(trGo("La finestra di Tasso non si è aperta, anche se Microsoft Edge WebView2 è installato.\n\nRiavvia il PC e riapri Tasso. Se succede ancora, il dettaglio è nel file avvio.txt (cartella logs di Tasso).")+"\n\n"+filepath.Join(appDir, "logs", "avvio.txt"), "Tasso")
			return
		}
		// OK apre la pagina Microsoft; Annulla o la X chiudono e basta
		if messageBoxOkAnnulla("Per funzionare Tasso ha bisogno di Microsoft Edge WebView2, un componente gratuito di Windows.\n\nPremi OK: si apre la pagina ufficiale Microsoft per installarlo, poi riapri Tasso.", "Tasso") {
			openURL("https://go.microsoft.com/fwlink/p/?LinkId=2124703")
		}
		return
	}
	wv = w
	defer w.Destroy()
	// pacco-14: misura minima della finestra (punti a 100%, il WM_GETMINMAXINFO la moltiplica per la scala):
	// prima si poteva stringere fino ai tre tasti _ □ X e sotto ~420 px la pagina usciva a destra.
	w.SetSize(520, 440, webview2.HintMin)
	// come l'isola: solo la pagina di Tasso, niente navigazioni verso file o siti trascinati sopra
	webview2.SoloPaginaInterna(w)
	finestraSuCaduta(w) // assemblaggio 3.3.2 (Caccia BUG-01 + Officina SW-03): WebView2 caduto
	if daAttivita && !minimized {
		pSetFg.Call(uintptr(w.Window())) // partito dall'attività, non da un clic: la porto davanti
	}
	scriviAvvio("finestra creata")

	// SuFinestra, Subito e LentaHook: impostati in init() qui sotto, prima di ogni finestra.
	bindAll(w)
	bindTray(w) // tray.go: interruttore "Resta acceso vicino all'orologio"
	_ = w.Bind("goPronto", func() string { scriviAvvio("pagina pronta"); prontoDopoAgg(); return "ok" })
	// Errori della pagina (window.onerror, promesse rifiutate, chiamate senza risposta): una riga in
	// logs\avvio.txt, al massimo 60 per apertura, così il file resta piccolo.
	_ = w.Bind("goJsErrore", func(testo string) string {
		if jsErroriScritti.Add(1) > 60 {
			return "ok"
		}
		if r := []rune(testo); len(r) > 600 {
			testo = string(r[:600]) + "…"
		}
		scriviAvvio("pagina: " + strings.NewReplacer("\r", " ", "\n", " ").Replace(testo))
		return "ok"
	})
	// Tasso Traduce (sezione Traduci): collegamenti prima di caricare la pagina; il resto parte
	// in sottofondo e non legge lo schermo finché non accendi la traduzione.
	traduce.Ospite.GiocoDiTasso = func(percorso string) bool { // extras.go: libreria di Tasso e cartelle dei giochi
		p := strings.ToLower(percorso)
		exe := filepath.Base(p)
		if p == "" || notGameExe[exe] {
			return false
		}
		dirs, exes := libraryGamePaths()
		return isGamePath(p, exe, dirs, exes)
	}
	traduce.Ospite.VociLibreria = func() []traduce.VoceLibreria { // giochi e launcher della libreria (anche aggiunti a mano)
		libMu.Lock()
		defer libMu.Unlock()
		out := make([]traduce.VoceLibreria, 0, len(library))
		for _, g := range library {
			if g.Hidden {
				continue
			}
			exe := g.exe
			if exe != "" && notGameExe[strings.ToLower(filepath.Base(exe))] {
				exe = "" // Steam, Epic…: il negozio non è il gioco
			}
			out = append(out, traduce.VoceLibreria{Nome: g.Name, Exe: exe})
			if g.launcherName != "" && g.launcherName != g.Name {
				out = append(out, traduce.VoceLibreria{Nome: g.launcherName, Exe: exe})
			}
		}
		return out
	}
	traduce.InIngleseTasso = traduciTasso // es/fr/de: le scritte sopra il gioco che non sono nel dizionario restano in inglese
	traduce.LinguaTasso = curLang
	traduce.InUfficio.Store(officeMode())
	traduce.TraduciTasso = trGo
	traduce.TraduciTassoIntero = trGoIntero // fin331-04: testoTasso solo con la traduzione intera (mai a pezzi)
	traduce.AltriTasti = altriTastiTasso    // tasti_rapidi.go: niente doppioni tra traduzione, autoclick e pannellino
	traduce.Prepara(w, filepath.Join(appDir, "WebView2"))
	if !scheduledRun.Load() {
		go func() {
			defer guard("traduce")
			traduce.Avvia()
		}()
	}
	defer traduce.Chiudi()
	// Icona vicino all'orologio (tray.go): la X nasconde Tasso lì. Si toglie alla chiusura vera.
	applicaIconeTema() // icone_tema.go: finestra, collegamenti e (subito dopo) tray col tema salvato
	startTray()
	defer trayStop()
	togliRimettiAlProssimoAccesso() // Tasso è aperto: rimette da sé quello che serve (Boost, modalità di gioco)
	ascoltaChiudi()                 // ecosistema.go: Tasso.exe --chiudi
	ascoltaControllaAgg()           // ecoupdate.go: Tasso.exe --controlla-aggiornamenti con Tasso già aperto
	if profiloInstallatore != "" || modalitaCambiata {
		go func() {
			defer guard("profilo-installatore")
			time.Sleep(3 * time.Second)
			if profiloInstallatore != "" {
				// come il pulsante "Continua" della prima apertura, con la scelta fatta nell'installatore
				lookChanged(profiloInstallatore == "ufficio")
				// La pulizia programmata resta spenta anche in Ufficio (prima la accendeva, F01-4):
				// niente più avviso "Ho acceso la Pulizia programmata".
				profiloPC(profiloInstallatore)
			} else {
				lookChanged(officeMode()) // come il menu delle modalità (Boost, autoclick, pannellino)
			}
		}()
	}
	defer screenHzUndoAllaChiusura()
	startLiveMonitor()
	startGameWatcher()
	startOverlay()
	startAnalisiViva() // analisi_viva.go: "Da liberare" si aggiorna da solo
	// dock_finestra.go: Tasso Island (3.3). Alla prima apertura aspetta "Come userai questo PC?":
	// parte da finePrimaConfig, così non spunta mentre Tasso fa la domanda (gra331-35).
	if !primaConfig.Load() {
		startDock()
	}
	startDiscordReporter()
	startTelecomando()     // telecomando_windows.go: solo se l'utente l'ha acceso
	startHwinfoAuto()      // hwinfo_auto_windows.go (giro 4): HWiNFO da solo quando la temperatura non arriva
	go togliCopiaRimasta() // hwinfo_admin_windows.go (giro 6, G6-04): il file di prova rimasto da una copia non riuscita
	go func() { defer guard("main.go:refreshScheduledTasks"); refreshScheduledTasks() }()
	go func() { defer guard("main.go:cleanOldExe"); cleanOldExe() }()
	go gdPacchettoVecchio() // gpudriver.go (3.3.4): pacchetto NVIDIA scaricato e rimasto lì da una volta scorsa
	go guardiaBloccoVault() // vault_blocco.go: fin331-10, il portachiavi si chiude con Win+L
	go potaBackup()         // registro_rimetti.go: fin331-17 (10), backup e backup-registro non crescono per sempre
	// Resto di un "Cancella lo spazio libero" interrotto (per es. PC spento a metà): può occupare tanti GB.
	go func() {
		defer guard("main.go:153")
		cleanWipeTemp()
		fixRestoreFreq()
		togliCopiaSetup()
	}()
	if profileIsOn() {
		go func() {
			defer guard("main.go:162")
			time.Sleep(6 * time.Second)
			if fixed := profileCheck(); len(fixed) > 0 {
				emit("onProfileCheck", map[string]interface{}{"fixed": fixed, "profile": profileCopy()})
			}
		}()
	}

	boot := datiPagina(autoLevel, func() bool { // Tasso.exe --controlla-aggiornamenti (da Tasso Zip / Tasso PDF)
		for _, a := range os.Args[1:] {
			if a == argControllaAgg {
				return true
			}
		}
		return false
	}())
	b, _ := json.Marshal(boot)
	w.Init("window.__TASSO_BOOT__ = " + string(b) + "; window.__TASSO_I18N__ = " + uiDictJSON() + ";")
	caricaIndex(w)
	scriviAvvio("pagina caricata nella finestra")
	if minimized {
		pShowWin.Call(uintptr(w.Window()), 6) // SW_MINIMIZE
	}
	go normaleQuandoSiVede()
	apriBentornatoAllAvvio(minimized, autoLevel > 0 || scheduledRun.Load()) // bentornato_apri.go
	w.Run()
	// La finestra è chiusa. Le chiusure qui sotto (l'isola, e i defer: traduzione, icona, frequenza
	// dello schermo) rimettono a posto quello che possono; se una resta ferma (un lucchetto preso da
	// un lavoro bloccato), dopo 20 secondi Tasso esce lo stesso invece di restare acceso senza finestra.
	// Il controllo parte prima dell'isola: anche lei può restare ferma su un lucchetto.
	go func() {
		defer guard("main.go:uscita") // giro 2 (N-03)
		time.Sleep(20 * time.Second)
		scriviAvvio("chiusura ferma dopo la finestra: esco lo stesso")
		os.Exit(0)
	}()
	pulisciAppuntiAllUscita()    // vault.go: una password appena copiata non resta negli appunti
	stopDock()                   // dock_finestra.go: la barra si chiude con Tasso
	stopTelecomando()            // telecomando_windows.go: il server della rete di casa si spegne
	apriDisinstallatoreSeServe() // dopo "Togli Tasso dal PC" con l'installatore (uninstall.go)
	scriviChiusuraCrash()        // fin331-17 (7): logs\crash.txt, chiusura normale
}

// scriviAvvio: una riga in logs\avvio.txt con i secondi passati dall'apertura di Tasso.
// Serve a capire cosa rende lenta l'apertura sul PC di chi lo usa (il file resta piccolo).
func scriviAvvio(cosa string) {
	p := filepath.Join(appDir, "logs", "avvio.txt")
	giraRegistroBreve(p)                                         // fin331-17: oltre i 64 KB diventa avvio.txt.old (prima si cancellava tutto)
	f, err := apriLogApp(p, os.O_WRONLY|os.O_CREATE|os.O_APPEND) // sicuro_scrittura.go: niente giunzioni
	if err != nil {
		return
	}
	defer f.Close()
	// C3A-N12: il nome dell'utente e la sua cartella non finiscono nel registro
	_, _ = fmt.Fprintf(f, "%s  %5.2f s  %s\r\n", time.Now().Format("02/01 15:04:05"), time.Since(avvioT0).Seconds(), senzaDatiUtente(cosa))
}

func newWindow() webview2.WebView {
	return webview2.NewWithOptions(webview2.WebViewOptions{
		DataPath:  filepath.Join(appDir, "WebView2"),
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title:  "Tasso",
			Width:  1220,
			Height: 800,
			IconId: 2,
			Center: true,
			// con --min nasce ridotta a icona e senza fuoco (niente finestra vuota durante l'avvio)
			Ridotta: avvioNascosto.Load(),
		},
	})
}

var dllSafe bool

// hardenProcess: Tasso gira come amministratore (dalla 3.1.1 tramite apri_admin.go), quindi all'avvio chiude due porte che un
// programma normale potrebbe usare per prendere il controllo di Tasso:
//   - le DLL si caricano solo da System32, mai dalla cartella di Tasso.exe (es. Download), dove
//     qualcuno potrebbe aver messo una DLL falsa;
//   - le variabili WEBVIEW2_* dell'utente (cambiabili senza permessi) potrebbero aprire la finestra
//     di Tasso ad altri programmi o farle usare un browser finto: le tolgo prima di aprirla;
//   - le altre variabili importanti (TEMP, SystemRoot, PSModulePath, COR_*...) tornano ai valori
//     veri chiesti a Windows, per Tasso e per tutti i programmi che fa partire (ambiente.go).
//
// Va chiamata per prima in main, prima di qualsiasi goroutine.
func hardenProcess() {
	dllSafe = windows.SetDefaultDllDirectories(windows.LOAD_LIBRARY_SEARCH_SYSTEM32) == nil
	for _, kv := range os.Environ() {
		if i := strings.IndexByte(kv, '='); i > 0 && strings.HasPrefix(strings.ToUpper(kv[:i]), "WEBVIEW2_") {
			_ = os.Unsetenv(kv[:i])
		}
	}
	ambientePulito()
}

// logPanic: scrive in logs\crash.txt un errore grave che Tasso ha fermato senza chiudersi.
// Assemblaggio 3.3.2 (Officina SW-04, Caccia ⚪-7): con un limite anche mentre Tasso resta aperto
// (erroriregistro: 20 errori per punto del codice, poi una riga; niente oltre 2 MB).
func logPanic(where string, r interface{}, stack []byte) {
	p := filepath.Join(appDir, "logs", "crash.txt")
	var dim int64
	if fi, err := os.Lstat(p); err == nil {
		dim = fi.Size()
	}
	cosa := crashConta.Decidi(where, dim)
	if cosa == erroriregistro.Niente {
		return
	}
	f, err := apriLogApp(p, os.O_WRONLY|os.O_CREATE|os.O_APPEND)
	if err != nil {
		return
	}
	defer f.Close()
	ora := time.Now().Format("02/01/2006 15:04:05")
	if cosa == erroriregistro.Avvisa {
		_, _ = fmt.Fprintf(f, "--- Altri errori in %s dal %s: non li scrivo fino alla prossima apertura di Tasso\r\n", where, ora)
		return
	}
	// C3A-N12: il nome dell'utente e la sua cartella non finiscono nel registro
	// F1-N2: pulito riga per riga (senzaDatiUtente toglie gli "a capo": tutto il blocco finiva su una
	// riga sola, lo stack non si leggeva e stats.go contava un errore solo)
	testo := fmt.Sprintf("--- Errore fermato (Tasso resta aperto) il %s in %s: %v\n%s", ora, where, r, stack)
	var b strings.Builder
	for _, riga := range strings.Split(strings.TrimRight(testo, "\r\n"), "\n") {
		b.WriteString(senzaDatiUtente(strings.TrimRight(riga, "\r")))
		b.WriteString("\r\n")
	}
	b.WriteString("\r\n")
	_, _ = f.WriteString(b.String())
}

var crashConta erroriregistro.Conta

// guard: da mettere con defer all'inizio di ogni goroutine, così un errore non chiude Tasso.
func guard(where string) {
	if r := recover(); r != nil {
		logPanic(where, r, debug.Stack())
	}
}

// startCrashLog: se Tasso si chiude per un errore grave, Go scrive il motivo in logs\crash.txt
// (con data e versione), così si può capire cosa è successo sul PC di chi lo usa.
func startCrashLog() {
	p := filepath.Join(appDir, "logs", "crash.txt")
	if fi, err := os.Lstat(p); err == nil && fi.Size() > 1<<20 && !èLink(fi) {
		_ = rinominaApp(p, p+".old") // non lo lascio crescere all'infinito
	}
	f, err := apriLogApp(p, os.O_WRONLY|os.O_CREATE|os.O_APPEND)
	if err != nil {
		return
	}
	defer f.Close() // SetCrashOutput tiene una sua copia del file
	// Una riga a ogni apertura: se poi sotto compare un errore, si sa con quale versione e quando.
	// fin331-17 (7): con gli argomenti che dicono chi l'ha aperto (pulizia programmata, aggiornamento…)
	_, _ = f.WriteString("--- Tasso " + appVersion + " aperto il " + time.Now().Format("02/01/2006 15:04:05") + argomentiPerCrash(os.Args[1:]) + "\r\n")
	_ = debug.SetCrashOutput(f, debug.CrashOptions{})
}

// argomentiPerCrash: solo gli argomenti che dicono chi ha aperto Tasso (niente percorsi o altro).
func argomentiPerCrash(args []string) string {
	var out []string
	for _, a := range args {
		if strings.HasPrefix(a, "--auto=") || a == "--min" || a == "--after-update" || a == "--restart" || a == "--scheduled" || a == "--profile" || a == argControllaAgg {
			out = append(out, a)
		}
	}
	if len(out) == 0 {
		return ""
	}
	return " (" + strings.Join(out, " ") + ")"
}

// scriviChiusuraCrash: fin331-17 (7) la riga della chiusura normale in logs\crash.txt. Due "aperto il"
// di fila senza questa riga in mezzo vogliono dire una chiusura improvvisa (WebView2 caduta, processo
// chiuso da Gestione attività, PC spento).
func scriviChiusuraCrash() {
	f, err := apriLogApp(filepath.Join(appDir, "logs", "crash.txt"), os.O_WRONLY|os.O_CREATE|os.O_APPEND)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString("--- chiuso normalmente il " + time.Now().Format("02/01/2006 15:04:05") + "\r\n")
}

// Le mappe di go-webview2 si scrivono solo qui, all'avvio, prima di ogni finestra: dopo si
// leggono soltanto (scriverle mentre la finestra dell'isola le legge chiuderebbe Tasso di colpo).
func init() {
	// Il traduttore scarica i suoi file con lo stesso proxy di tutto Tasso (uffici col proxy).
	traduce.ProxyInternet = proxyTasso
	// Una chiamata in coda che dura più di 5 secondi lascia il suo nome in logs\avvio.txt.
	webview2.LentaHook = func(nome string, d time.Duration, finita bool) {
		if finita {
			scriviAvvio(fmt.Sprintf("chiamata lenta finita: %s dopo %.1f s", nome, d.Seconds()))
			return
		}
		scriviAvvio("chiamata lenta, la coda aspetta: " + nome)
	}
	// Le finestre "Scegli un file" vogliono il filo della finestra: tutte le altre chiamate
	// girano in un filo a parte, così la finestra non si blocca mai (vedi third_party/go-webview2).
	for _, n := range []string{"goPickFiles", "goFeedbackPhoto", "goAddGame"} {
		webview2.SuFinestra[n] = true
	}
	// Chiamate veloci di sola lettura (e "Ferma"): partono subito, senza aspettare in coda dietro un
	// lavoro lento, così il tasto Ferma funziona sempre e i numeri dal vivo non si bloccano.
	// Anche i tasti "Ferma" del driver video e del clic automatico e "Spegni tutto il Boost": sono
	// protetti dai loro lucchetti (gdMu, acMu, e async per il Boost), quindi possono partire subito.
	// Anche il cambio di lingua (i18n.go): è veloce e non deve aspettare dietro un lavoro lento,
	// se no i pulsanti delle lingue restano spenti per qualche secondo.
	for _, n := range []string{"goCancel", "goIsRunning", "goLive", "goHwWatch", "goGpuDrvCancel", "goAutoClickStop", "goBoostAllOff", "goPronto", "goIconaTema", "goSetLang", "goRiapriLingua", "goScrivendo"} {
		webview2.Subito[n] = true
	}
	// Blocco al primo avvio (FIX-BLOCCO-AVVIO): anche queste non devono aspettare dietro una chiamata
	// ferma. goJsErrore scrive solo una riga nei registri; ttCronologia copia una lista sotto il suo
	// lucchetto; goBoostInfo legge boost.json e lo stato della batteria; goQuit guarda solo se Tasso
	// sta lavorando e poi chiude in un filo a parte (chiudiTasso), così "Chiudi Tasso" funziona sempre.
	// Girano ognuna nel suo filo: nessuna blocca mai il filo della finestra.
	for _, n := range []string{"goJsErrore", "ttCronologia", "goBoostInfo", "goQuit"} {
		webview2.Subito[n] = true
	}
}

// emit invia un evento all'interfaccia: window.tasso.<name>(payload)
func emit(name string, payload interface{}) {
	if name == "onRunStart" || name == "onStepStart" || name == "onStepProgress" || name == "onStepDone" || name == "onRunDone" {
		dockSeguiPulizia(name, payload) // l'isola segue la pulizia (dock_pulizia.go)
	}
	if wv == nil {
		return
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return
	}
	// window.__tx traduce i messaggi in inglese (se la lingua è l'inglese; in italiano non fa niente).
	js := "window.tasso && window.tasso." + name + " && window.tasso." + name + "(window.__tx ? window.__tx(" + string(b) + ") : " + string(b) + ");"
	wv.Dispatch(func() { wv.Eval(js) })
}

// emitRaw: come emit ma senza traduzione (nomi di giochi e programmi, password del Wi-Fi: non vanno tradotti).
func emitRaw(name string, payload interface{}) {
	if wv == nil {
		return
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return
	}
	js := "window.tasso && window.tasso." + name + " && window.tasso." + name + "(" + string(b) + ");"
	wv.Dispatch(func() { wv.Eval(js) })
}

func bringToFront() bool {
	// Cerco la finestra di Tasso per classe ("webview") e titolo, così non confondo
	// la finestra di Esplora file della cartella "Tasso".
	c, _ := windows.UTF16PtrFromString("webview")
	t, _ := windows.UTF16PtrFromString("Tasso")
	hwnd, _, _ := pFindWin.Call(uintptr(unsafe.Pointer(c)), uintptr(unsafe.Pointer(t)))
	if hwnd != 0 {
		portaDavanti(hwnd) // bentornato_apri.go: anche se è nascosta nell'icona vicino all'orologio
		return true
	}
	return false
}

// impostaOspiteTraduce: le funzioni di Tasso che Tasso Traduce usa (cartelle protette, aprire come
// utente). Va chiamata prima di traduce.PreparaCartella.
func impostaOspiteTraduce() {
	traduce.Ospite.ApriComeUtente = openUser
	traduce.Ospite.CartellaScript = scriptDir
	traduce.Ospite.CartellaProtetta = scriptDir  // Programmi\Tasso\lavoro, "" se non si può usare (runner.go)
	traduce.Ospite.CartellaTasso = cartellaTasso // ecosistema.go
	traduce.Ospite.Avvisa = func(t, s string) { trayAvviso(t, s, false) }
}

// fineSessione: Windows ha mandato WM_QUERYENDSESSION/WM_ENDSESSION (si spegne, si riavvia o ci si
// disconnette). Serve alla finestra per non dire "il riavvio non è partito" mentre Windows chiude.
var fineSessione atomic.Bool

// spegnimentoInCorso: Windows sta chiudendo la sessione (GetSystemMetrics SM_SHUTTINGDOWN) o ce
// l'ha già detto con WM_QUERYENDSESSION.
func spegnimentoInCorso() bool {
	if fineSessione.Load() {
		return true
	}
	v, _, _ := pGetSysMetrics.Call(0x2000) // SM_SHUTTINGDOWN
	return v != 0
}

// salvaAlloSpegnimento: Windows si spegne o l'utente si disconnette (WM_QUERYENDSESSION /
// WM_ENDSESSION, arrivano alla finestra nascosta di tray.go). Salvo impostazioni e memoria delle
// traduzioni: dopo Windows può chiudere Tasso senza passare dalla chiusura normale.
func salvaAlloSpegnimento() {
	defer guard("salvaAlloSpegnimento")
	if !fineSessione.Swap(true) {
		// Officina SW-03: così nei registri si distinguono le cadute di WebView2 di notte (Windows Update
		// che riavvia il PC) dalle cadute vere.
		scriviAvvio("Windows si spegne, si riavvia o chiude la sessione")
	}
	salvaPrimaDiChiudere()
}

// salvaPrimaDiChiudere: impostazioni e memoria delle traduzioni sul disco (spegnimento, o "--chiudi" dell'installatore).
func salvaPrimaDiChiudere() {
	for i := 0; i < 40; i++ { // aspetto al massimo 2 secondi che le impostazioni siano libere
		if setMu.TryLock() {
			saveSettings()
			setMu.Unlock()
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	traduce.SalvaAdesso()
	pulisciAppuntiAllUscita()
	// Al massimo 1 secondo (i lucchetti del Boost potrebbero essere presi da un lavoro in corso).
	// Nello stesso secondo anche le ore di gioco non ancora salvate (stopDock dopo w.Run può non
	// arrivare mai a fine sessione).
	fatto, ore := make(chan struct{}), make(chan struct{})
	go func() { defer close(fatto); rimettiAlProssimoAccesso() }()
	go func() { defer close(ore); defer guard("salvaOre"); dockSalvaOreAdesso() }()
	limite := time.After(time.Second)
	for fatto != nil || ore != nil {
		select {
		case <-fatto:
			fatto = nil
		case <-ore:
			ore = nil
		case <-limite:
			return
		}
	}
}

// rimettiAlProssimoAccesso: se Windows si spegne con il Boost acceso (o con la modalità messa per una
// partita), al prossimo accesso Tasso deve ripartire ridotto a icona per rimettere tutto com'era
// (piano energetico, notifiche, comandi del Boost): senza "Avvio con Windows" nessuno lo farebbe.
// Una voce RunOnce si scrive in un attimo anche durante lo spegnimento e Windows la toglie da sola.
// Solo per il Tasso installato in Programmi (cartella protetta).
func rimettiAlProssimoAccesso() {
	defer guard("rimettiAlProssimoAccesso")
	setMu.Lock()
	auto, back := settings.Autostart, settings.ModeBeforeGame
	setMu.Unlock()
	// 3.3.3 (AZ8): anche con la Modalità riunione ancora accesa (chiamata in corso chiudendo Tasso, o PC
	// spento): al prossimo accesso Tasso riparte e la spegne a fine chiamata (officeGuardia)
	_, errRiun := os.Stat(fileUfficio("riunione"))
	if auto || (back == "" && !boostDaRimettereAlRiavvio() && errRiun != nil && !notificheInPausaOtt()) {
		togliRimettiAlProssimoAccesso() // niente da rimettere: nessun avvio in più al prossimo accesso
		return
	}
	pf := programFilesDir()
	if pf == "" || exePath == "" || !strings.HasPrefix(strings.ToLower(exePath), strings.ToLower(strings.TrimRight(pf, `\`)+`\`)) {
		return
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\RunOnce`, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	_ = k.SetStringValue("TassoRimettiBoost", `"`+exePath+`" --min`)
}

// togliRimettiAlProssimoAccesso: toglie la voce RunOnce (spegnimento annullato, Tasso chiuso dopo
// aver rimesso tutto, o Tasso già aperto che farà da sé).
func togliRimettiAlProssimoAccesso() {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\RunOnce`, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	_ = k.DeleteValue("TassoRimettiBoost")
}

// chiusuraPartita (3.3.3, AZ8): la chiusura vera è già partita. Con la X che adesso passa di qui
// (trayChiusuraX), due richieste insieme (X due volte, X e menu) non rimettono le cose due volte.
var chiusuraPartita atomic.Bool

// chiudiTasso: la chiusura vera, da "Chiudi Tasso" delle Impostazioni e dall'icona vicino all'orologio.
func chiudiTasso() {
	if chiusuraPartita.Swap(true) {
		return
	}
	go func() {
		defer guard("main.go:320")
		time.Sleep(150 * time.Millisecond)
		// Lo spegnimento dopo 30 minuti esiste solo con Tasso aperto: chiudendo Tasso, il Boost acceso
		// (o i programmi che ha chiuso) va rimesso com'era adesso, se no resterebbe acceso per giorni.
		boostSpegniPerUscita()
		// Anche la modalità messa per una partita in corso e la frequenza dello schermo in prova
		// (non ancora confermata) tornano com'erano: senza Tasso aperto nessuno le rimetterebbe.
		modalitaGiocoPerUscita()
		// 3.3.3 (AZ8): la Modalità riunione accesa: senza Tasso aperto nessuno la spegne a fine chiamata.
		// Se il microfono è libero la chiamata è finita: la spengo adesso. Se è in chiamata resta accesa (non
		// tolgo il "non disturbare" a metà chiamata) e rimettiAlProssimoAccesso fa ripartire Tasso.
		if !micInUso() {
			riunioneSpegniSeAccesa("Chiudi Tasso")
		}
		ottNotificheFine() // Ottimizza tutto: notifiche in pausa per una partita in corso
		screenHzUndo(false)
		rimettiAlProssimoAccesso() // dopo aver rimesso: scrive la voce solo se qualcosa è rimasto da rimettere, se no la toglie
		trayStop()
		wv.Dispatch(func() { wv.Terminate() })
	}()
	// Se uno dei passi qui sopra resta fermo (un lucchetto preso da un lavoro bloccato), dopo 15
	// secondi la finestra si chiude lo stesso: quello che si è potuto rimettere è già rimesso.
	go func() {
		defer guard("main.go:chiudi-scadenza")
		time.Sleep(15 * time.Second)
		// 3.3.3 (AZ8): non a metà dello script di una modalità (per la partita, o quella di prima che
		// modalitaGiocoPerUscita sta rimettendo) o della Modalità riunione: aspetto al massimo 2 minuti e mezzo
		for fine := time.Now().Add(150 * time.Second); (modoGiocoAvvii.Load() > 0 || riunioneModo.Occupata()) && time.Now().Before(fine); {
			time.Sleep(200 * time.Millisecond)
		}
		scriviAvvio("Chiudi Tasso: un passo della chiusura non ha risposto in 15 s, chiudo lo stesso")
		// Prima di uscire: la voce per rimettere tutto al prossimo accesso (se no il Boost resterebbe acceso).
		fatto := make(chan struct{})
		go func() { defer guard("main.go:chiudi-runonce"); rimettiAlProssimoAccesso(); close(fatto) }()
		select {
		case <-fatto:
		case <-time.After(time.Second):
		}
		wv.Dispatch(func() { wv.Terminate() })
	}()
}

// jsErroriScritti: quante righe "pagina: …" sono già in avvio.txt in questa apertura.
var jsErroriScritti atomic.Int32

// G7-1 (richiesta del lotto D): la pagina della finestra di Tasso si carica con SetHtml
// (NavigateToString). Se WebView2 la rifiuta (per esempio oltre i 2 MB) la finestra restava bianca e
// muta. caricaIndex segna che la pagina in arrivo è quella della finestra principale: il gancio di
// webview2.SuErroreNavigazione (dock_finestra.go, lotto D) chiama avvisaFinestraNonAperta mentre
// paginaPrincipale è vera. SetHtml è sincrona, quindi il segno vale solo per questa chiamata.
var paginaPrincipale atomic.Bool

// avvisoFinestraDato: l'avviso si mostra una volta sola per apertura di Tasso.
var avvisoFinestraDato atomic.Bool

func caricaIndex(w webview2.WebView) {
	paginaPrincipale.Store(true)
	defer paginaPrincipale.Store(false)
	w.SetHtml(indexHTML)
}

// avvisaFinestraNonAperta: da chiamare dal gancio degli errori di navigazione (hr = HRESULT).
// Non fa niente se la pagina rifiutata non è quella della finestra principale (per esempio l'isola).
func avvisaFinestraNonAperta(hr uint32) {
	if !paginaPrincipale.Load() || !avvisoFinestraDato.CompareAndSwap(false, true) {
		return
	}
	scriviAvvio(fmt.Sprintf("finestra di Tasso: pagina rifiutata da WebView2 (%08x)", hr))
	// in un altro filo: il messaggio non blocca la finestra (che intanto è bianca)
	go func() {
		defer guard("avvisaFinestraNonAperta")
		messageBox("La finestra di Tasso non si è aperta: Windows non è riuscito a caricare la pagina. Chiudi Tasso e riaprilo. Se succede ancora, riavvia il PC o scrivici.", "Tasso")
	}()
}

func messageBox(text, title string) {
	t, _ := windows.UTF16PtrFromString(trGo(text))
	c, _ := windows.UTF16PtrFromString(title)
	pMsgBox.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), 0x40)
}

// messageBoxGiaTradotto: come messageBox, per un testo già tradotto (con dentro un percorso, che non si traduce).
func messageBoxGiaTradotto(text, title string) {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString(title)
	pMsgBox.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), 0x40)
}

// messageBoxOkAnnulla: true solo se l'utente preme OK (la X conta come Annulla).
func messageBoxOkAnnulla(text, title string) bool {
	t, _ := windows.UTF16PtrFromString(trGo(text))
	c, _ := windows.UTF16PtrFromString(title)
	r, _, _ := pMsgBox.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), 0x41) // MB_OKCANCEL|MB_ICONINFORMATION
	return r == 1                                                                            // IDOK
}

func openURL(u string) {
	// virgolette o a capo darebbero argomenti in più a explorer.exe: mai, in nessun ramo
	if strings.ContainsAny(u, "\"\r\n") {
		return
	}
	// G4-11: siti, indirizzi con protocollo (ms-settings:, windowsdefender:…) e percorsi si aprono
	// tutti con explorer.exe, cioè come utente normale e mai da amministratore: con ShellExecute qui
	// dentro Windows sceglierebbe il programma da HKCU\Software\Classes, che un programma qualsiasi
	// può cambiare.
	// 3.3.5: un doppio clic apriva due volte la stessa pagina
	urlMu.Lock()
	doppio := u == urlUltimo && time.Since(urlQuando) < time.Second
	if !doppio {
		urlUltimo, urlQuando = u, time.Now()
	}
	urlMu.Unlock()
	if doppio {
		return
	}
	openPath(explorerExe(), "\""+u+"\"")
}

var (
	urlMu     sync.Mutex
	urlUltimo string
	urlQuando time.Time
)

func openPath(p string, args string) bool {
	verb, _ := windows.UTF16PtrFromString("open")
	target, _ := windows.UTF16PtrFromString(p)
	var a *uint16
	if args != "" {
		a, _ = windows.UTF16PtrFromString(args)
	}
	return windows.ShellExecute(0, verb, target, a, nil, windows.SW_SHOWNORMAL) == nil
}

// paginaPronta si chiude quando la pagina ha finito di partire (goPaginaPronta): gli avvisi che non
// devono perdersi aspettano questo, non un ritardo fisso.
var (
	paginaPronta     = make(chan struct{})
	paginaProntaOnce sync.Once
)

func bindAll(w webview2.WebView) {
	// caffe.go: "Offrimi un caffè" in Info (3.3.2)
	bindCaffe(w)
	bindVoto(w) // 3.3.2: "Dai un voto a Tasso" (voto.go)
	bindAiutoAmico(w)
	bindDockTasso(w) // dock_dati.go: la sezione "Tasso Dock" delle Impostazioni
	bindOttimizza(w) // ottimizza_win.go: Ottimizza tutto (3.2)
	// telecomando_windows.go: Tasso Telecomando
	bindTelecomando(w)
	_ = w.Bind("goPaginaPronta", func() string { paginaProntaOnce.Do(func() { close(paginaPronta) }); return "ok" })
	_ = w.Bind("goPuliziaDetta", func() string { updateSettings(func(s *Settings) { s.PuliziaDaDire = false }); return "ok" })
	_ = w.Bind("goGetSettings", func() map[string]interface{} { return getSettings() })
	_ = w.Bind("goSetProfile", func(id, p string) string { return bgCall("sched", id, func() string { return setProfile(p) }) })
	_ = w.Bind("goBarra", func(fondo, testo string) string { barraColori(uintptr(w.Window()), fondo, testo); return "ok" })
	_ = w.Bind("goSetLook", func(p string) string {
		r := setLook(p)
		if r == "ok" {
			lookChanged(p == "ufficio")
		}
		return r
	})
	_ = w.Bind("goAutoClickDisarm", func(stop bool) string {
		// Uscendo dalla pagina Giochi (stop=false) libero il tasto solo se l'autoclick è fermo,
		// così con l'autoclick in funzione lo stesso tasto lo ferma ancora.
		acMu.Lock()
		running := acRunning
		acMu.Unlock()
		if stop {
			autoClickStop()
		} else if running {
			return "running"
		}
		acDisarm()
		return "ok"
	})
	// riusa (dopo un cambio di lingua): l'ultimo risultato già pronto, senza un altro PowerShell (runner.go)
	// analisi, hardware, salute e programmi all'avvio: con Tasso partito ridotto a icona (avvio con
	// Windows) aspettano che apri la finestra (analisi_viva.go, quandoSiVede)
	_ = w.Bind("goAnalyze", func(riusa ...bool) string {
		r := len(riusa) > 0 && riusa[0]
		quandoSiVede("analisi", func() { analyze(r) })
		return "ok"
	})
	_ = w.Bind("goHardware", func(riusa ...bool) string {
		r := len(riusa) > 0 && riusa[0]
		quandoSiVede("hardware", func() { hardwareInfo(r) })
		return "ok"
	})
	_ = w.Bind("goLive", func() map[string]interface{} {
		liveFpsGiro() // la scheda FPS della finestra di Tasso (liveStats solo legge), un giro alla volta
		t0 := time.Now()
		r := liveStats()
		// 3.3.2: se goLive è lenta dentro Go lo scrivo; se la pagina dice "senza risposta" e questa
		// riga manca, il ritardo è nel ritorno alla pagina (filo della finestra), non qui.
		if d := time.Since(t0); d > time.Second {
			scriviAvvio("goLive lenta dentro Go: " + d.Round(time.Millisecond).String())
		}
		return r
	})
	_ = w.Bind("goHwWatch", func(view string) map[string]interface{} { return hwWatch(view) })
	_ = w.Bind("goTempCpuSi", func() string { return accendiTempCPU() })
	// fine: "acceso" / "riavvia" / "spegni" (Quando ha finito; dalla 3.1 arrivava un vero/falso =
	// spegni sì/no, e va ancora bene). wu (facoltativo, di base sì): "Aggiorna anche Windows".
	_ = w.Bind("goStartLevel", func(level int, fine interface{}, wu ...bool) string {
		return startLevel(level, sceltaFine(fine), len(wu) == 0 || wu[0])
	})
	_ = w.Bind("goStartSteps", func(ids []string, fine interface{}, wu ...bool) string {
		return startSteps(ids, 0, sceltaFine(fine), len(wu) == 0 || wu[0])
	})
	// 3.3.4: "Chiudi tutto e pulisci". Risponde (onBg) con l'elenco JSON dei programmi rimasti aperti.
	_ = w.Bind("goChiudiProgrammi", func(id string, nomi []string) string {
		if isRunning() {
			return "busy"
		}
		return bgCall("chiudiprogrammi", id, func() string {
			b, _ := json.Marshal(chiudiProgrammi(nomi, giocoAlClic() != "" /* anche un gioco ridotto a icona */, micInUso()))
			return string(b)
		})
	})
	_ = w.Bind("goBattery", func() map[string]interface{} { return statoBatteria() })
	_ = w.Bind("goDaRifare", func() string { go chiediDaRifare(); return "ok" })  // 3.3.4: risponde con onDaRifare
	_ = w.Bind("goDaRifareTolto", func() string { togliDaRifare(); return "ok" }) // 3.3.4: "No, grazie"
	_ = w.Bind("goBentornato", func() map[string]interface{} { return leggiBentornato() })
	// "Riavvia adesso" / "Spegni adesso" (banner di fine pulizia, o quando il riavvio non è partito).
	_ = w.Bind("goEndNow", func(kind string) string {
		if occupatoPerRiavviare() {
			return trGo("Tasso sta lavorando: riprova quando ha finito.")
		}
		if adessoFine(kind != fineSpegni) {
			return "ok"
		}
		return "no"
	})
	_ = w.Bind("goCancelShutdown", func() string { return cancelShutdown() })
	// Richiesta di Sergio (12/12): "Spegni del tutto il PC" nella guida periferiche (codice 10/43), solo dopo
	// la conferma della finestra; mai con Tasso al lavoro o con il Boost acceso (fine_logica.go).
	_ = w.Bind("goPerifSpegniDelTutto", func(conferma string) string {
		r := spegniDelTuttoCon(conferma, occupatoPerSpegnere, func() bool {
			bMu.Lock()
			defer bMu.Unlock()
			return loadBoost().On
		}, fineDepsVeri(false))
		if r == "ok" {
			scriviAvvio("spegnimento completo chiesto dalla guida delle periferiche")
			salvaBentornatoInSospeso()
		}
		if r == "ok" || r == "no" {
			return r
		}
		return trGo(r)
	})
	_ = w.Bind("goSpegnimentoInCorso", func() string { // "1": Windows sta già chiudendo per spegnersi o riavviarsi
		if spegnimentoInCorso() {
			return "1"
		}
		return "0"
	})
	_ = w.Bind("goSetTheme", func(id, look string) string {
		r := setTheme(id, look)
		if r == "ok" {
			applicaIconeTema() // icone_tema.go
			dockTemaCambiato() // la barra "Come Tasso" segue il tema
		}
		return r
	})
	_ = w.Bind("goIconaTema", func(tema string, ufficio bool) string { return svgIconaTema(tema, ufficio) })
	// 3.2: sfondo del desktop abbinato al tema (sfondo_desktop.go).
	_ = w.Bind("goSfondoInfo", func(tema string, ufficio bool) map[string]interface{} { return sfondoInfo(tema, ufficio) })
	_ = w.Bind("goSfondoRisposta", func(id string, si, maiPiu bool) string { return sfondoRisposta(id, si, maiPiu) })
	_ = w.Bind("goSfondoMai", func(on bool) string { return sfondoMai(on) })
	_ = w.Bind("goSfondoMetti", func(id string) string { return sfondoMetti(id) })
	_ = w.Bind("goSfondoRimetti", func() string { return sfondoRimetti() })
	_ = w.Bind("goSetStats", func(on bool) string { return setStats(on) })
	_ = w.Bind("goStatsHW", func(osName, cpu, gpu string, ram float64) string { return statsHardware(osName, cpu, gpu, ram) })
	_ = w.Bind("goSetSmartAlerts", func(on bool) string { return setSmartAlerts(on) })
	_ = w.Bind("goSetPaused", func(id string, on bool) string { return bgCall("sched", id, func() string { return setPaused(on) }) })
	_ = w.Bind("goRestore", func(pause bool) string { return restoreAndMaybePause(pause) })
	_ = w.Bind("goEnergia", func() map[string]interface{} { return energiaInfo() })
	_ = w.Bind("goEnergiaImposta", func(voce string, rete bool, minuti int) string { return energiaImposta(voce, rete, minuti) })
	_ = w.Bind("goTogliTassoInfo", func() map[string]interface{} { return togliTassoInfo() })
	_ = w.Bind("goTogliTasso", func(rimetti bool) string {
		return async("uninstall-tasso", func() {
			avvisi := false // F14-6: con un avviso da leggere Tasso non si chiude dopo 10 secondi
			err := togliTasso(rimetti, func(i int, t string) {
				av := strings.HasPrefix(t, avvisoTogli)
				avvisi = avvisi || av
				emit("onTogliTasso", map[string]interface{}{"step": i, "text": strings.TrimPrefix(t, avvisoTogli), "avviso": av})
			})
			emit("onTogliTasso", map[string]interface{}{"done": err == "", "error": err, "eco": err == "" && disinstDallaCopia.Load(), "avvisi": avvisi})
			if err == "" {
				attesa := 10 * time.Second
				if avvisi {
					attesa = 10 * time.Minute // si chiude con "Chiudi adesso" (la copia di Tasso che cancella aspetta 16 minuti)
				}
				time.Sleep(attesa)
				wv.Dispatch(func() { wv.Terminate() })
				// se la finestra non si chiude, la copia di Tasso che cancella aspetterebbe invano: esco comunque
				time.Sleep(20 * time.Second)
				apriDisinstallatoreSeServe()
				os.Exit(0)
			}
		})
	})
	_ = w.Bind("goQuit", func() string {
		// F14-5: come "Chiudi Tasso" dal menu dell'icona, non a metà di una pulizia, di un
		// aggiornamento o di una traduzione che si sta installando in un gioco
		if tassoNonSiChiude() {
			return trGo(fraseNonSiChiude()) // la pagina lo mostra così com'è (ecosistema.go)
		}
		chiudiTasso()
		return "ok"
	})
	// F14-7: un avviso intelligente con Tasso nascosto vicino all'orologio o ridotto a icona arriva
	// anche come avviso di Windows (dentro la finestra non lo vedresti). Con la finestra davanti no.
	_ = w.Bind("goAvvisoTray", func(testo string) string {
		if wv == nil || testo == "" {
			return "no"
		}
		h := uintptr(wv.Window())
		vis, _, _ := pIsWindowVisible.Call(h)
		ic, _, _ := pIsIconic.Call(h)
		if vis != 0 && ic == 0 {
			return "no"
		}
		trayAvviso("Tasso", testo, true)
		return "ok"
	})
	_ = w.Bind("goStartupList", func() string {
		// la risposta di async passa da un canale: se la lettura è rimandata (Tasso partito a icona)
		// la funzione gira dopo, in un altro filo, e non deve scrivere una variabile già restituita
		r := make(chan string, 1)
		if quandoSiVede("startup", func() { r <- async("startup", startupList) }) {
			return "ok"
		}
		return <-r
	})
	_ = w.Bind("goStartupSet", func(scope, name string, enable bool) string {
		return async("startup", func() { defer scrittura("startup")(); startupSet(scope, name, enable) })
	})
	_ = w.Bind("goPrograms", func() string { return async("programs", programsList) })
	_ = w.Bind("goUninstall", func(key string) string { return async("uninstall", func() { uninstallProgram(key) }) })
	_ = w.Bind("goRemoveOrphan", func(key string) string { return async("uninstall", func() { removeOrphanProgram(key) }) })
	_ = w.Bind("goRemoveLeftovers", func(paths []string, keys []string) string {
		return async("leftovers", func() { removeLeftovers(paths, keys) })
	})
	_ = w.Bind("goBackup", func() string { return async("backup", backup) })
	_ = w.Bind("goDesktopShortcut", func() string { return desktopShortcut() })
	_ = w.Bind("goPerfScan", func() string { return async("perf", perfScan) })
	_ = w.Bind("goPerfProfile", func(id string, on bool) string {
		return bgCall("perf", id, func() string { defer scrittura("perf")(); return setPerfProfile(on) })
	})
	_ = w.Bind("goPerfTool", func(id string) string { return openPerfTool(id) })
	_ = w.Bind("goSetAlert", func(key string, on bool) string { return setAlert(key, on) })
	_ = w.Bind("goBloat", func() string { return async("bloat", bloatScan) })
	_ = w.Bind("goBloatRemove", func(ids []string) string {
		return async("bloat", func() { defer scrittura("bloat")(); bloatRemove(ids) })
	})
	_ = w.Bind("goScanFiles", func(extra string, minMB int) string { return async("files", func() { filesScan(extra, minMB) }) })
	_ = w.Bind("goPickScanFolder", func() string { return async("pickfolder", pickScanFolder) })
	_ = w.Bind("goRecycle", func(paths []string, kind string, gruppi [][]string) string {
		return async("recycle", func() { recyclePaths(paths, kind, gruppi) })
	})
	_ = w.Bind("goPickFiles", func() []string { return pickFiles() })
	_ = w.Bind("goShred", func(paths []string) string { return async("shred", func() { shredFiles(paths) }) })
	_ = w.Bind("goCancel", func() string { cancelRun(); return "ok" })
	_ = w.Bind("goIsRunning", func() bool { return isRunning() })
	// modi_pc.go: gli stessi controlli dell'isola e del menu dell'icona ("ok" o il motivo, tradotto)
	_ = w.Bind("goSetMode", func(id string) string { return modoCambia(id, nil) })
	_ = w.Bind("goSetAutostart", func(id string, on bool) string { return bgCall("sched", id, func() string { return setAutostart(on) }) })
	_ = w.Bind("goSetWeekly", func(id string, on bool) string { return bgCall("sched", id, func() string { return setWeekly(on) }) })
	_ = w.Bind("goSetWeeklyPlan", func(id string, day, hour, level, every int) string {
		return bgCall("sched", id, func() string { return setWeeklyPlan(day, hour, level, every) })
	})
	// Come le altre cartelle (undo.go): la apre Esplora file come utente normale. Con ShellExecute qui
	// dentro Windows userebbe il comando "apri cartella" di HKCU, che un programma qualsiasi può cambiare.
	_ = w.Bind("goOpenLogs", func() string {
		_ = creaCartellaApp(filepath.Join(appDir, "logs"))
		openUser(filepath.Join(appDir, "logs"), "")
		return "ok"
	})
	_ = w.Bind("goOfficeStati", func() map[string]bool { return officeStati() })
	_ = w.Bind("goGiochiGratis", func(fresca bool) map[string]interface{} { return giochiGratis(fresca) })
	_ = w.Bind("goGiochiOfferta", func(fresca bool) map[string]interface{} { return giochiInOfferta(fresca) })
	_ = w.Bind("goApriGiocoNegozio", func(u string) string { return apriGiocoNegozio(u) })
	_ = w.Bind("goOpenURL", func(u string) string {
		// la pagina apre solo i siti di Tasso (download dell'aggiornamento), mai un indirizzo qualsiasi
		if urlDiTasso(u) {
			openURL(u)
			return "ok"
		}
		return "no"
	})
	_ = w.Bind("goBiosSearch", func(boardMaker, boardModel, pcMaker, pcModel string, laptop bool) string {
		return biosPage(boardMaker, boardModel, pcMaker, pcModel, laptop)
	})
	_ = w.Bind("goGpuPanel", func(vendor string) string { return openGpuPanel(vendor) })
	_ = w.Bind("goHealth", func() string {
		// la risposta di async passa da un canale: se la lettura è rimandata (Tasso partito a icona)
		// la funzione gira dopo, in un altro filo, e non deve scrivere una variabile già restituita
		r := make(chan string, 1)
		if quandoSiVede("salute", func() { r <- async("health", healthCheck) }) {
			return "ok"
		}
		return <-r
	})
	_ = w.Bind("goDetect", func() string { return async("detect", detectProblems) })
	_ = w.Bind("goDetIgnore", func(id string, on bool) string { return setDetIgnored(id, on) })
	_ = w.Bind("goSpeedTest", func() string { return async("speed", speedTest) })
	_ = w.Bind("goReteAConsumo", func() string { return reteAConsumo() }) // rete_consumo.go: conferma prima del test
	_ = w.Bind("goUpdatesList", func() string { return async("updates", updatesList) })
	_ = w.Bind("goUpdatesApply", func(ids []string) string {
		return async("updates", func() { defer scrittura("updates")(); updatesApply(ids) })
	})
	// 3.3.2: programmi a cui l'utente ha tolto la spunta (updates_esclusi.go, salvati in settings.json)
	_ = w.Bind("goUpdEscludi", func(chiavi []string) string { return updEscludi(chiavi) })
	_ = w.Bind("goUpdIncludi", func(chiavi []string) string { return updIncludi(chiavi) })
	_ = w.Bind("goUpdEsclusi", func() []string { return updEsclusiElenco() })
	// 3.3.2: scelte della pagina salvate in settings.json invece del localStorage (pagina_salvate.go)
	_ = w.Bind("goSetUpdAuto", func(on bool) string { return setUpdAuto(on) })
	_ = w.Bind("goSetHomeAltro", func(on bool) string { return setHomeAltro(on) })
	_ = w.Bind("goBench", func() string { return async("bench", benchNow) })
	_ = w.Bind("goBenchHistory", func() []benchResult { return benchHistory() })
	_ = w.Bind("goSetBenchAround", func(on bool) string { return setBenchAround(on) })
	_ = w.Bind("goVotoSalva", func(dataURL, forma string) string { return salvaCartolina(dataURL, forma) })
	_ = w.Bind("goVotoCopia", func(dataURL string) string { return copiaCartolina(dataURL) })
	_ = w.Bind("goChanges", func() map[string]interface{} { return changesList() })
	_ = w.Bind("goUndoChange", func(kind, id string) string { return async("restore", func() { undoChange(kind, id) }) })
	_ = w.Bind("goGamePing", func(region string) string { return async("ping", func() { gamePing(region) }) })
	_ = w.Bind("goNetUsage", func() string { return async("net", netUsage) })
	_ = w.Bind("goWifi", func() string { return async("wifi", wifiList) })
	_ = w.Bind("goDiskMap", func() string { return async("diskmap", diskMap) })
	_ = w.Bind("goSetDiscord", func(url string, on bool) string { return setDiscord(url, on) })
	_ = w.Bind("goDiscordTest", func() string { return async("discord", discordSendNow) })
	_ = w.Bind("goDiscordEvery", func(h int) string { return setDiscordEvery(h) })
	_ = w.Bind("goOverlaySet", func(on bool, pos string) string { return setOverlayPagina(on, pos) })
	_ = w.Bind("goOverlayShow", func(show bool) string { return overlayShow(show) })
	_ = w.Bind("goOverlayItems", func(items []string) string { return setOverlayItems(items) })
	_ = w.Bind("goLibrary", func() string {
		if updating.Load() {
			return "busy"
		}
		rescanLibrary() // anche mentre cerca le copertine: la ricerca riparte e la libreria arriva sempre
		return "ok"
	})
	_ = w.Bind("goLaunchGame", func(id string) string { return launchGame(id) })
	// 3.1: traduzione e "Tasso si ricorda" per ogni gioco della libreria
	_ = w.Bind("goGameTr", func(id string) map[string]any { return gameTrInfo(id) })
	_ = w.Bind("goGameMemo", func(id string, m GameMemo) string { return setGameMemo(id, m) })
	_ = w.Bind("goBoostKeep", func() map[string]interface{} { return boostKeepInfo() })
	_ = w.Bind("goSetBoostKeep", func(list []string) string { return setBoostKeep(list) })
	_ = w.Bind("goUninstallGame", func(id string) string { return uninstallGame(id) })
	_ = w.Bind("goAddGame", func() string { return addGame() })
	_ = w.Bind("goHideGame", func(id string, on bool) string { return hideGame(id, on) })
	_ = w.Bind("goUnhideGames", func() string { return unhideAllGames() })
	_ = w.Bind("goSetShowAll", func(on bool) string { return setShowAll(on) })
	_ = w.Bind("goSetCoverInternet", func(on bool) string { return setCoverInternet(on) })
	_ = w.Bind("goSetAutoUpdate", func(on bool) string { return setAutoUpdate(on) })
	// giro 4: HWiNFO avviato da solo per le temperature (hwinfo_auto_windows.go)
	_ = w.Bind("goSetHwinfoAuto", func(on bool) string { return setHwinfoAuto(on) })
	_ = w.Bind("goHwinfoStato", func() map[string]interface{} { return statoHwinfoAuto() })
	_ = w.Bind("goHwinfoSito", func() string { return apriSitoHwinfo() })
	_ = w.Bind("goHwinfoSistema", func() string { return sistemaHwinfo() })   // giro 4 bis: copia protetta, la pagina chiede prima
	_ = w.Bind("goHwinfoAggiorna", func() string { return aggiornaHwinfo() }) // giro 5 (G5-05): copia protetta aggiornata, la pagina chiede prima
	_ = w.Bind("goGamePower", func() map[string]interface{} { return gamePowerList() })
	_ = w.Bind("goSetGamePower", func(id, mode string) string {
		return async("gpower", func() { emit("onGamePower", setGamePower(id, mode)) })
	})
	_ = w.Bind("goProfile", func() map[string]interface{} { return profileInfo() })
	_ = w.Bind("goProfileSet", func(r profileReq) string {
		return async("profile", func() { profileSet(r.On, r.Mode, r.Cmds, r.Overlay, r.AutoGame, r.Standby) })
	})
	_ = w.Bind("goGamingState", func() map[string]interface{} { return gamingState() })
	_ = w.Bind("goGamingSet", func(id string, on bool) string {
		if !on {
			profileDropCmd(id) // spento a mano: il profilo gioco non lo riaccende più
		}
		return gamingSet(id, on)
	})
	_ = w.Bind("goPurgeStandby", func() string { return purgeStandby() })
	_ = w.Bind("goSetLang", func(l string) string { return setLang(l) })
	_ = w.Bind("goRiapriLingua", func() string { return riapriLinguaScelta() })
	_ = w.Bind("goGameTune", func(id string) string { return async("tune", func() { gameTuneInfo(id) }) })
	_ = w.Bind("goGameTuneApply", func(id, preset string, o tuneOpts) string {
		return async("tune", func() { gameTuneApply(id, preset, o) })
	})
	_ = w.Bind("goGameTuneUndo", func(id string) string { return async("tune", func() { gameTuneUndo(id) }) })
	_ = w.Bind("goBoostScan", func() string { return async("boostscan", boostScan) })
	_ = w.Bind("goBoostStart", func(names []string) string { return async("boost", func() { boostStart(names) }) })
	_ = w.Bind("goBoostEnd", func() string { return async("boost", boostEnd) })
	bindBoost(w)     // Boost 3.1 (boost.go)
	bindGpuDrv(w)    // driver NVIDIA dentro il Tasso (gpudriver.go)
	bindVaultFill(w) // Portachiavi > Compila (vault_compila.go)
	bindNome(w)      // "Il tuo nome" (nome_utente.go)
	_ = w.Bind("goAutoClickSet", func(c acConfig) string { return autoClickSet(c) })
	_ = w.Bind("goAutoClickStart", func() string { return autoClickStart(false) })
	_ = w.Bind("goAutoClickStop", func() string { return autoClickStop() })
	_ = w.Bind("goAutoClickKey", func(vk, mods uint32) string { return setAutoClickKey(vk, mods) })
	_ = w.Bind("goOverlayKey", func(c uint32) string { return setOverlayKey(c) })
	_ = w.Bind("goTastiRapidi", func() map[string]interface{} { return tastiRapidiInfo() })
	_ = w.Bind("goAutoClickArm", func() bool { return acArm() })
	_ = w.Bind("goScrivendo", func(si bool) string { pagScrivendo.Store(si); return "ok" })
	_ = w.Bind("goSelfUpdate", func() string { return async("update", selfUpdate) })
	// 3.1 "Aggiorna Tasso da solo": mai mentre un gioco è aperto o c'è una partita col Boost.
	// Con l'ecosistema, da solo non chiude mai Tasso Zip o Tasso PDF aperti, né Tasso Studio mentre
	// registra: riprova più tardi ("apps"). Studio vicino all'orologio invece si chiude e si riapre
	// dopo l'aggiornamento (ecoupdate.go, REVISIONE-33 M2).
	_ = w.Bind("goSelfUpdateAuto", func() string {
		// collaudo 3.3.2: anche Go controlla la scelta dell'utente ("Aggiorna Tasso da solo" spento: niente)
		setMu.Lock()
		spento := settings.NoAutoUpdate
		setMu.Unlock()
		if spento {
			return "off"
		}
		if !aggiornabileDaSolo() {
			return "unsigned" // selfupdate.go: versione di prova non firmata, niente aggiornamento da solo
		}
		if !elevato() {
			return "unsigned" // senza permessi non si aggiorna (sorpresa-12): la finestra non riprova
		}
		if giocoAperto() {
			return "game"
		}
		if isRunning() {
			return "run" // 3.3.5: pulizia in corso: la pagina riprova più tardi, senza avviso di errore
		}
		if ecoAltriAperti() {
			return "apps"
		}
		return async("update", selfUpdate)
	})
	_ = w.Bind("goEcoApri", func(id string) string { return ecoApri(id) }) // ecoupdate.go: Zip, PDF, Studio
	// "Annulla" mentre "Aggiorna ora" aspetta la fine della registrazione di Tasso Studio (N3)
	_ = w.Bind("goAnnullaAttesaAgg", func() string { annullaAttesaAgg.Store(true); return "ok" })
	_ = w.Bind("goCheckUpdate", func() string {
		return async("update", func() {
			soloControlloAgg.Store(true) // i18n.go: il solo controllo non ferma il cambio di lingua
			defer soloControlloAgg.Store(false)
			emit("onUpdate", checkUpdate())
		})
	})
	_ = w.Bind("goOpenDiscord", func() string { openURL(discordURL); return "ok" })
	_ = w.Bind("goFeedbackPhoto", func() map[string]interface{} { return pickFeedbackPhoto() })
	_ = w.Bind("goFeedbackSend", func(kind, text, contact, pc string, photos []string, stars int, publish bool, name string) string {
		return async("feedback", func() { sendFeedback(kind, text, contact, pc, photos, stars, publish, name) })
	})
	_ = w.Bind("goFeedbackMail", func(kind, text, pc string) string { return feedbackMailOpen(kind, text, pc) })
	_ = w.Bind("goFeedbackAsked", func() string { return feedbackAsked() })
	_ = w.Bind("goIcons", func(req map[string][]string) string { return queueIcons(req) })
	_ = w.Bind("goDrivers", func() string { return async("drivers", driversScan) })
	_ = w.Bind("goDriversCheck", func() string { return async("drvcheck", driversCheck) })
	// 3.3.2: driver nuovi nel riquadro "Aggiornamenti dei programmi" (solo lettura). Stesso lavoro di
	// goDriversCheck ("drvcheck"): mai due ricerche di Windows Update insieme.
	_ = w.Bind("goDriverAgg", func() string { return async("drvcheck", driverAggList) })
	// 3.3.2: la mini guida "scarica il driver dal sito ufficiale" (e il suo Ricontrolla)
	_ = w.Bind("goPerifGuida", func(id string) string { return async("perifguida", func() { perifGuida(id) }) })
	_ = w.Bind("goDriversInstall", func(ids []string) string {
		return async("drvcheck", func() { defer scrittura("drvcheck")(); driversInstall(ids) })
	})
	_ = w.Bind("goDriverFix", func(id string) string { return async("drvfix", func() { driverFix(id) }) })
	_ = w.Bind("goDriversAuto", func(on bool) string { return setDriversAuto(on) })
	_ = w.Bind("goVendorPage", func(id string) string { return openVendorPage(id) })
	_ = w.Bind("goRevealFile", func(p string) string { return openFolderOf(p) })
	_ = w.Bind("goAutoClickPick", func() string { return async("acpick", autoClickPick) })
	_ = w.Bind("goOpenFolder", func(p string) string {
		// Solo cartelle che esistono davvero: niente programmi o comandi.
		if st, err := os.Stat(p); err != nil || !st.IsDir() {
			return "no"
		}
		openUser(p, "")
		return "ok"
	})
	_ = w.Bind("goOpenWin", func(id string) string { return openWinPage(id) })
	_ = w.Bind("goVaultStatus", func() map[string]interface{} { return vaultStatus() })
	_ = w.Bind("goVaultCreate", func(pin string) string { return vaultCreate(pin) })
	_ = w.Bind("goVaultUnlock", func(pin string) string { return vaultUnlock(pin) })
	_ = w.Bind("goVaultLock", func() string { return vaultLock() })
	_ = w.Bind("goVaultList", func() map[string]interface{} { return vaultList() })
	_ = w.Bind("goVaultSave", func(e vaultEntry) string { return vaultSave(e) })
	_ = w.Bind("goVaultDelete", func(id string) string { return vaultDelete(id) })
	_ = w.Bind("goVaultReveal", func(id string) string { return vaultReveal(id) })
	_ = w.Bind("goVaultCopy", func(id, what string) string { return vaultCopy(id, what) })
	_ = w.Bind("goVaultChangePin", func(o, n string) string { return vaultChangePIN(o, n) })
	_ = w.Bind("goVaultReset", func() string { return vaultReset() })
	_ = w.Bind("goCopySecret", func(t string) string { return copySecret(t, true) })
	_ = w.Bind("goVaultGen", func(n int, sym bool) string { return genPassword(n, sym) })
	_ = w.Bind("goVaultPwned", func(id string) string {
		return async("pwned", func() { r := vaultPwned(id); r["id"] = id; emit("onPwned", r) })
	})
	// 3.1.1: prima l'errore di shutdown.exe era ignorato e la finestra mostrava il conto alla
	// rovescia anche se Windows non aveva accettato (portatile di Sergio: mai riavviato). Ora
	// "ok" solo se il riavvio è davvero programmato (shutdown.exe con riprova, o ExitWindowsEx
	// dopo il conto alla rovescia di Tasso); altrimenti "no" e la finestra lo dice.
	_ = w.Bind("goRestart", func() string {
		if occupatoPerRiavviare() { // 3.3.5: mai a metà di una pulizia, come dal telefono
			return trGo("Tasso sta lavorando: riprova quando ha finito.")
		}
		if pianificaFine(true, 15, trGo("Tasso riavvia il PC tra 15 secondi per completare la manutenzione.")) {
			return "ok"
		}
		return "no"
	})
}

func urlQuery(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		switch {
		case (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.':
			b.WriteByte(c)
		case c == ' ':
			b.WriteByte('+')
		default:
			b.WriteString("%")
			b.WriteString(strings.ToUpper(string("0123456789abcdef"[c>>4])) + strings.ToUpper(string("0123456789abcdef"[c&15])))
		}
	}
	return b.String()
}

func openGpuPanel(vendor string) string {
	v := strings.ToLower(vendor)
	pf := programFilesDir()
	switch {
	case strings.Contains(v, "nvidia"):
		app := filepath.Join(pf, "NVIDIA Corporation", "NVIDIA app", "CEF", "NVIDIA app.exe")
		if fileExists(app) && openUser(app, "") { // V1 (3.3.3): come utente normale, non da amministratore
			return "ok"
		}
		// G4-3: il Pannello di controllo NVIDIA solo se è installato (se no explorer mostra un errore)
		if len(pacchettiPerID("NVIDIACorp.NVIDIAControlPanel", leggiPacchettiAppx())) > 0 &&
			openPath(explorerExe(), "shell:AppsFolder\\NVIDIACorp.NVIDIAControlPanel_56jk4w8tv9wjp!NVIDIACorp.NVIDIAControlPanel") {
			return "ok"
		}
		openURL(sitoInLingua("https://www.nvidia.com/it-it/software/nvidia-app/"))
		return "web"
	case strings.Contains(v, "amd") || strings.Contains(v, "radeon"):
		app := filepath.Join(pf, "AMD", "CNext", "CNext", "RadeonSoftware.exe")
		if fileExists(app) && openUser(app, "") { // V1 (3.3.3): come utente normale, non da amministratore
			return "ok"
		}
		openURL(sitoInLingua("https://www.amd.com/it/support/download/drivers.html"))
		return "web"
	case strings.Contains(v, "intel"):
		openURL(sitoInLingua("https://www.intel.it/content/www/it/it/support/detect.html"))
		return "web"
	}
	return "none"
}

// biosVendor riconosce la marca (solo quelle con la pagina ufficiale in vendorPages).
func biosVendor(maker string) string {
	m := strings.ToLower(strings.TrimSpace(maker))
	switch {
	case strings.Contains(m, "asus"):
		return "asus"
	case strings.Contains(m, "micro-star") || m == "msi" || strings.HasPrefix(m, "msi "):
		return "msi"
	case strings.Contains(m, "gigabyte"):
		return "gigabyte"
	case strings.Contains(m, "asrock"):
		return "asrock"
	case strings.Contains(m, "lenovo"):
		return "lenovo"
	case strings.Contains(m, "hewlett") || m == "hp" || strings.HasPrefix(m, "hp "):
		return "hp"
	case strings.Contains(m, "dell"):
		return "dell"
	case strings.Contains(m, "acer"):
		return "acer"
	}
	return ""
}

// biosPage apre il sito di assistenza ufficiale della marca giusta: sui portatili e sui PC di marca
// (Lenovo, HP, Dell, Acer) quella del PC, sui PC assemblati quella della scheda madre.
// Risponde "vendor:pc"/"vendor:board" (pagina ufficiale, con il modello da cercare) oppure
// "search:pc"/"search:board" se la marca non la conosco: allora, come ultima scelta, una ricerca Google.
func biosPage(boardMaker, boardModel, pcMaker, pcModel string, laptop bool) string {
	// F19-1: senza nessun dato (componenti non ancora letti) non apro niente: lo dice la finestra.
	if strings.TrimSpace(boardMaker+boardModel+pcMaker+pcModel) == "" {
		return "none"
	}
	pk, bk := biosVendor(pcMaker), biosVendor(boardMaker)
	oem := pk == "lenovo" || pk == "hp" || pk == "dell" || pk == "acer"
	key, which := "", "board"
	switch {
	case pk != "" && (laptop || oem):
		key, which = pk, "pc"
	case bk != "":
		key = bk
	case pk != "":
		key, which = pk, "pc"
	}
	if p, ok := vendorPages[key]; ok && key != "" {
		openURL(sitoInLingua(p[1]))
		return "vendor:" + which
	}
	q := strings.TrimSpace(boardMaker + " " + boardModel)
	which = "board"
	if laptop || q == "" {
		if pq := strings.TrimSpace(pcMaker + " " + pcModel); pq != "" {
			q, which = pq, "pc"
		}
	}
	if q == "" {
		q = "motherboard"
	}
	openURL("https://www.google.com/search?q=" + urlQuery(q+" BIOS download"))
	return "search:" + which
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// openWinPage apre una pagina delle Impostazioni di Windows (solo quelle di questo elenco).
func openWinPage(id string) string {
	pages := map[string]string{
		"firewall":    "windowsdefender://network",
		"security":    "windowsdefender:",
		"virus":       "windowsdefender://threat", // Salute: antivirus spento o di un'altra marca (sicurezza/)
		"gamebar":     "ms-settings:gaming-gamebar",
		"graphics":    "ms-settings:display-advancedgraphics",
		"startupapps": "ms-settings:startupapps",
		"display":     "ms-settings:display",
	}
	u, ok := pages[id]
	if !ok {
		u, ok = pagineDriver()[id] // 3.3.2: driver di una periferica (periferiche.go), indirizzi fissi
	}
	if !ok {
		return "no"
	}
	openURL(u)
	return "ok"
}

// fixRestoreFreq: se il passaggio "backup" è stato interrotto, rimetto il limite di Windows ai punti
// di ripristino com'era (il passaggio lo toglie solo per un momento).
func fixRestoreFreq() {
	defer guard("fixRestoreFreq")
	const mark = `SOFTWARE\Tasso\PuntoRipristino`
	old, ok := regGet(registry.LOCAL_MACHINE, mark, "Old")
	if !ok {
		return
	}
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion\SystemRestore`, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	if old == "none" {
		_ = k.DeleteValue("SystemRestorePointCreationFrequency")
	} else if n, err := strconv.ParseUint(old, 10, 32); err == nil {
		_ = k.SetDWordValue("SystemRestorePointCreationFrequency", uint32(n))
	} else {
		return
	}
	_ = registry.DeleteKey(registry.LOCAL_MACHINE, mark)
}

// cleanWipeTemp toglie la cartella di riempimento di cipher /w (C:\EFSTMPWP) rimasta da un
// "Cancella lo spazio libero" interrotto: può occupare tutto lo spazio libero del disco.
// In C:\ un utente normale può creare cartelle: niente os.RemoveAll (lavora per nome e, a metà, potrebbe
// finire in una giunzione messa lì apposta), ma la cancellazione sicura, che apre ogni cartella partendo
// da quella sopra e non segue mai i collegamenti (cancella_sicura.go).
func cleanWipeTemp() {
	if sd := filepath.VolumeName(winDir()); sd != "" {
		p := filepath.Join(sd+`\`, "EFSTMPWP")
		if fi, err := os.Lstat(p); err == nil && fi.IsDir() {
			_ = (&cancellatore{}).togliElemento(p)
		}
	}
}

// lookChanged: Tasso è passato a Ufficio (o a Gaming). In Ufficio niente traduzione, niente tasto
// dell'autoclick, niente pannellino né Ctrl+Maiusc+F12; Boost automatico, modalità gioco
// automatica e Profilo gioco si fermano da soli (guardano settings.Profile) e riprendono in Gaming.
func lookChanged(office bool) {
	traduce.ImpostaUfficio(office)
	applicaIconeTema() // icone_tema.go: Gaming e Ufficio hanno ognuna il suo tema e la sua icona
	if office {
		provaFermaPerUfficio() // giro 11 (G11-01): ferma subito il Test Boost, che non riaccende il Boost
		autoClickStop()
		acDisarm()
		boostOffForOffice()
	}
	ovPost()
	dockTemaCambiato() // la barra passa a quella di Gaming o di Ufficio
}

// finestraSuCaduta (assemblaggio 3.3.2: Caccia BUG-01 + Officina SW-03, una sola correzione): la finestra
// di Tasso, l'isola e Tasso Traduce usano la stessa cartella WebView2, quindi lo stesso processo
// "browser". Prima solo l'isola e Tasso Traduce sapevano riprendersi: se cadeva un processo di WebView2
// la finestra di Tasso restava vuota per sempre (riaprire Tasso portava davanti la stessa finestra
// vuota) e nei registri non restava niente.
//   - tipo 1/2 (pagina caduta o bloccata): la pagina si ricarica con i dati di adesso, come al cambio di
//     lingua (le ricariche contano in linguaGen: oltre maxRicariche Tasso si riapre);
//   - tipo 0 (browser caduto): Tasso si chiude e si riapre da solo, ma solo quando non sta lavorando
//     (una pulizia a metà non si tronca);
//   - Windows si sta spegnendo: solo la riga nel registro (Windows chiude i processi, niente da riprendere);
//   - gli altri tipi (scheda video, utility…): WebView2 si riprende da solo, resta solo la riga.
func finestraSuCaduta(w webview2.WebView) {
	webview2.SuProcessoCaduto(w, func(tipo uint32) {
		spegne := spegnimentoInCorso()
		fine := ""
		if spegne {
			fine = ", Windows si sta spegnendo"
		}
		scriviAvvio(fmt.Sprintf("finestra di Tasso: processo di WebView2 caduto (%d%s)", tipo, fine))
		if spegne {
			return
		}
		switch tipo {
		case 1, 2:
			if linguaGen.Load() >= maxRicariche {
				go riapriDopoCaduta()
				return
			}
			w.Init(scriptPagina(linguaGen.Add(1), "dopoCaduta"))
			caricaIndex(w)
		case 0:
			go riapriDopoCaduta()
		}
	})
}
