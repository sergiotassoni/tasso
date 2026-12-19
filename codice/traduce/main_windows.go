//go:build windows

// Tasso Traduce - traduce in italiano i dialoghi inglesi dei giochi, sul PC, senza internet.
// Strumento a sé della famiglia Tasso, di Sergio Tassoni. Licenza GPL-3.0.
package traduce

import (
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/sys/windows/registry"
	"image"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"

	"tasso/conserva"
)

const versione = "0.16"

//go:embed ui
var fileUI embed.FS

var (
	wv webview2.WebView
)

// ---------------------------------------------------------------- impostazioni

type Impostazioni struct {
	Zona      Zona   `json:"zona"`
	Auto      bool   `json:"auto"`
	MostraEN  bool   `json:"mostra_en"`
	DimFont   int    `json:"dim_font"`
	Posizione string `json:"posizione"`
	TuttoAuto bool   `json:"tutto_auto"` // traduce da solo tutte le scritte dei giochi
	Motore    string `json:"motore"`     // "auto", "ia", "mozilla"
	LivelloIA string `json:"livello_ia"` // "auto" (o vuoto), "grande", "media", "piccola": scelto nella procedura a passi
	MozillaSi bool   `json:"mozilla_si"`
	IASi      bool   `json:"ia_si"`
	Glossario Glossario
	// Profili: le scelte fatte per ogni gioco (nome dell'exe, es. "thecursed.exe").
	Profili map[string]Profilo `json:"profili"`
	// Versione delle impostazioni: dalla 2 niente parte da sola (richiesta di Sergio 7/11/2026)
	Versione int `json:"versione"`
	// Tasti: scelti dall'utente (nome funzione -> codice, vedi tasti.go)
	Tasti map[string]uint32 `json:"tasti"`
	// GiochiTradotti: giochi con la traduzione "applicata" dalla Traduzione gioco a passi:
	// partono da soli quando li apri (nome del gioco come lo riconosco da Steam, Epic…)
	GiochiTradotti map[string]bool `json:"giochi_tradotti"`
	// CartelleTradotte (3.1): le cartelle dei giochi tradotti, per riconoscerli anche quando
	// non sono nelle cartelle dei negozi che Traduce conosce (Xbox, Riot, aggiunti a mano…).
	CartelleTradotte []string `json:"cartelle_tradotte,omitempty"`
	// lingua del gioco ("auto" = la riconosco dalle scritte) e lingua in cui tradurre
	LinguaDa string `json:"lingua_da"`
	LinguaA  string `json:"lingua_a"`
	// 3.1 chat degli altri: zona della chat del gioco e interruttore
	ZonaChat  Zona `json:"zona_chat"`
	ChatAltri bool `json:"chat_altri,omitempty"`
}

// Profilo di un gioco: si carica da solo quando quel gioco è in primo piano.
type Profilo struct {
	Zona      Zona   `json:"zona"`
	ZonaChat  Zona   `json:"zona_chat"`           // 3.1: dove sta la chat degli altri in questo gioco
	ChatDove  string `json:"chat_dove,omitempty"` // cartella del programma (per dire nella pagina del gioco se è scelta)
	Posizione string `json:"posizione"`
	DimFont   int    `json:"dim_font"`
}

var (
	muImp sync.Mutex
	imp   = Impostazioni{DimFont: 24, Motore: "auto", Versione: 2}
)

func fileImp() string { return filepath.Join(dirApp, "impostazioni.json") }

func caricaImp() {
	// vuoto prima di leggere: json unirebbe le parole salvate a quelle di base, e una parola che
	// hai tolto tornerebbe al riavvio (se il file non si legge, sotto rimetto quelle di base)
	imp.Glossario = Glossario{}
	b, err := leggiSenzaLink(dirApp, "impostazioni.json")
	for i := 0; i < 5 && errors.Is(err, errNonVerificato); i++ {
		time.Sleep(300 * time.Millisecond) // file occupato o Windows lento a dire dove sta: riprovo
		b, err = leggiSenzaLink(dirApp, "impostazioni.json")
	}
	switch {
	case err == nil:
		// conserva.Leggi: anche col BOM (Blocco note, PowerShell) o rovinato in parte: si tiene
		// tutto quello che si legge; i campi di una versione più nuova restano per salvaImp
		g, esito := conserva.Leggi(b, &imp)
		muImp.Lock()
		impGrezzo = g
		muImp.Unlock()
		if esito != conserva.Intero && len(bytes.TrimSpace(b)) > 0 {
			// la copia com'era, prima che un salvataggio ci scriva sopra
			_ = scriviDati(fileImp()+".bad", b)
		}
	case errors.Is(err, errNonVerificato):
		// non so se è un collegamento: non lo leggo, ma non lo sovrascrivo nemmeno (glossario, lingue)
		impSolaLettura.Store(true)
	case errors.Is(err, errLink):
		// collegamento o giunzione vero: lo metto da parte rinominandolo (si sposta il collegamento,
		// non quello a cui porta), così non si perde niente, e riparto dai valori di base
		if fi, e := os.Lstat(fileImp()); e == nil && fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			if os.Rename(fileImp(), fileImp()+".collegamento-"+time.Now().Format("20060102-150405")) != nil {
				impSolaLettura.Store(true)
			}
		} else {
			impSolaLettura.Store(true) // il collegamento è più in alto: non scrivo
			if fd, e := os.Lstat(dirApp); e == nil && fd.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
				// la cartella TassoTraduce è una giunzione (spesso voluta, per tenere i modelli su un
				// altro disco): da amministratore non ci scrivo, quindi le scelte non si salvano. Lo dico.
				go avvisaGiunzioneUnaVolta()
			}
		}
	}
	if imp.Glossario.Termini == nil {
		imp.Glossario = glossarioBase()
	}
	if imp.Versione < 2 { // le versioni vecchie partivano "in quinta": spengo le partenze da sole
		imp.Auto, imp.TuttoAuto, imp.Versione = false, false, 2
		imp.Zona = Zona{} // niente zona vecchia: di base si traduce tutto lo schermo del gioco
	}
}

// muFileImp: un salvataggio alla volta (due insieme scriverebbero lo stesso .tmp).
var muFileImp sync.Mutex

// impSolaLettura: impostazioni.json c'era ma non si è potuto leggere in modo sicuro: non lo
// sovrascrivo con i valori di base (si perderebbero glossario e scelte).
var impSolaLettura atomic.Bool

// impGrezzo: i campi di impostazioni.json come erano scritti (per rimettere quelli che questa
// versione non conosce: conserva.Scrivi). Sotto muImp.
var impGrezzo conserva.Grezzo

func salvaImp() {
	if impSolaLettura.Load() {
		return
	}
	muFileImp.Lock()
	defer muFileImp.Unlock()
	muImp.Lock()
	b, err := conserva.Scrivi(imp, impGrezzo) // i campi di una versione più nuova restano nel file
	if err != nil {
		b, _ = json.MarshalIndent(imp, "", "  ")
	}
	muImp.Unlock()
	_ = scriviDati(fileImp(), b) // R3-1: niente scritture attraverso collegamenti o giunzioni
}

func leggiImp() Impostazioni {
	muImp.Lock()
	defer muImp.Unlock()
	return imp
}

// ---------------------------------------------------------------- avvio dentro Tasso

// Tasso Traduce è una parte di Tasso: Tasso lo prepara con Prepara (prima di caricare la sua
// pagina, così i collegamenti ttXxx esistono già) e poi lo avvia con Avvia. Il traduttore
// Mozilla (WebAssembly) gira in una seconda finestra WebView2 invisibile ("motore"), che parte
// solo quando serve: chi non usa la traduzione non spende memoria.
var (
	motoreMu   sync.Mutex
	motore     webview2.WebView // finestra invisibile del traduttore Mozilla
	motoreURL  string           // pagina del motore sul server locale (percorso segreto)
	motoreDati string           // cartella dei dati di WebView2 (la stessa di Tasso)
	avviato    atomic.Bool
	srvLocale  *http.Server
)

// Prepara collega le funzioni ttXxx alla finestra di Tasso. Va chiamata prima di SetHtml.
// dati = cartella dei dati di WebView2 di Tasso.
func Prepara(w webview2.WebView, dati string) {
	base, err := os.UserCacheDir() // %LOCALAPPDATA%: stessa cartella di Tasso Traduce da solo (modelli già scaricati)
	if err != nil {
		base = os.TempDir()
	}
	dirApp = filepath.Join(base, "TassoTraduce")
	_ = creaCartellaDati(filepath.Join(dirApp, "logs"))
	avviaLogErrori(false) // dentro Tasso: gli errori gravi li scrive il crash.txt di Tasso
	caricaImp()
	wv = w
	motoreDati = dati
	if cartellaWebView != "WebView2" && dati != "" {
		// Tasso-collaudo: il motore ha una cartella dati sua (WebView2-prova accanto a quella di
		// Tasso), così una prova non tocca il browser della copia vera dell'utente
		motoreDati = filepath.Join(filepath.Dir(dati), cartellaWebView)
	}
	collega(w)
}

// Avvia fa partire il resto in sottofondo (server locale, librerie di frasi, finestrella
// sopra i giochi). Non legge lo schermo finché l'utente non accende la traduzione.
func Avvia() {
	if wv == nil || !avviato.CompareAndSwap(false, true) {
		return
	}
	srv, indirizzo, err := avviaServerLocale()
	if err != nil {
		logErrore("server-locale", err, nil)
		return
	}
	srvLocale = srv
	go func() { // script della traduzione rimasti da sessioni vecchie (più di un giorno)
		defer guard("pulisci-script")
		pulisciScriptTT(cartellaScript(), time.Now())
	}()
	motoreMu.Lock()
	motoreURL = indirizzo
	motoreMu.Unlock()
	// memoria in un file nuovo (formato a lista): le versioni di prima leggono il vecchio come una
	// mappa e lo sovrascriverebbero. Il vecchio resta, e la prima volta le sue frasi passano qui.
	traduttore = NuovoTraduttore(filepath.Join(dirApp, "memoria-traduzioni-2.json"), leggiImp().Glossario, moz)
	traduttore.passaDaVecchiaMemoria(filepath.Join(dirApp, "memoria-traduzioni.json"))
	traduttore.QuandoCorretta(correzioneArrivata)
	traduttore.Coppia = coppiaAttiva
	// Chi non ha mai scelto il traduttore (Beta, spento di base): niente server sulla porta fissa del
	// gioco (127.0.0.1:47321), niente finestrella trasparente sopra gli altri programmi e niente
	// librerie di frasi (2 s di processore e 10 MB) a ogni apertura di Tasso. Partono al primo uso:
	// tastoSeScelto, accendi, scelta della zona.
	quandoCambiaIA = func() { emetti("aggiorna", stato()) }
	if traduttoreScelto() {
		avviaServerModGioco()
		assicuraFinestrella()
	}
	// le librerie di frasi si caricano quando la traduzione si accende (preparaLibrerie), o alla
	// prima frase: mai all'avvio
	ov.ImpostaPosizione(leggiImp().Posizione)
	ov.ImpostaInglese(leggiImp().MostraEN)
	go cicloAutomatico()
	go cicloChatAltri()
	go cicloTuttoAutomatico()
	go preparaMotori()
	if traduttoreScelto() { // chi non usa il traduttore: nessun PowerShell all'avvio (antivirus, 2/12)
		caricaLingueOCRInSottofondo() // PowerShell in sottofondo: la finestra non aspetta
	}
	go func() { // le traduzioni nuove su disco ogni 2 minuti (se Windows si spegne di colpo)
		defer guard("salva-memoria")
		for range time.Tick(2 * time.Minute) {
			traduttore.SalvaMemoria()
		}
	}()
	if !InUfficio.Load() && (leggiImp().TuttoAuto || len(leggiImp().GiochiTradotti) > 0) {
		assicuraMotore() // traduzione "da sola" scelta dall'utente: il motore deve essere pronto
	}
	// all'avvio la traduzione resta spenta (scelta di Sergio del 7/11: niente legge lo schermo da
	// solo), ma F7 premuto nel gioco la accende
	cambiaTasti(soloTastoAccendi())
}

// finestrellaOnce: la finestrella sopra i giochi (e i suoi tasti) nasce una volta sola, al primo uso.
var finestrellaOnce sync.Once

// assicuraFinestrella crea la finestrella sopra i giochi se non c'è ancora (solo dopo Avvia).
func assicuraFinestrella() {
	if !avviato.Load() {
		return
	}
	finestrellaOnce.Do(func() {
		avviaFinestrella(leggiImp().DimFont, suTasto, suZonaScelta)
	})
}

// librerieOnce: le librerie di frasi si preparano in sottofondo una volta, quando la traduzione si
// accende (così la prima scritta non aspetta). Mai in Ufficio.
var librerieOnce sync.Once

func preparaLibrerie() {
	if InUfficio.Load() {
		return
	}
	librerieOnce.Do(func() {
		go func() {
			defer guard("librerie")
			caricaCataloghi()
			caricaLiberi()
		}()
	})
}

// InUfficio: Tasso è in modalità Ufficio (niente giochi né traduzione). Lo imposta Tasso
// all'avvio e a ogni cambio di modalità con ImpostaUfficio.
var InUfficio atomic.Bool

// ImpostaUfficio segna la modalità di Tasso. Passando a Ufficio spegne la traduzione: tasti dei
// giochi liberi in tutto Windows e voci che smettono di ascoltare (vale per ogni strada: menu
// delle modalità, prima apertura, installatore). Tornando a Gaming riapre il motore se serve
// (traduzione "da sola" o giochi tradotti dentro il gioco); la traduzione la riaccendi tu con F7.
func ImpostaUfficio(on bool) {
	if InUfficio.Swap(on) == on || !avviato.Load() {
		return
	}
	if on {
		go func() {
			defer guard("spegni-per-ufficio")
			spegniPerUfficio()
		}()
		return
	}
	if !acceso.Load() {
		go func() { defer guard("traduce:cambiaTasti"); cambiaTasti(soloTastoAccendi()) }() // di nuovo Gaming: F7 nel gioco accende la traduzione
	}
	if leggiImp().TuttoAuto || len(leggiImp().GiochiTradotti) > 0 {
		go func() {
			defer guard("motore-gaming")
			assicuraMotore()
		}()
	}
}

// SalvaAdesso: impostazioni e memoria delle traduzioni su disco, senza fermare niente.
// Serve quando Windows si spegne o si disconnette (lì Tasso può essere chiuso senza Chiudi).
func SalvaAdesso() {
	if !avviato.Load() {
		return
	}
	salvaImp()
	if traduttore != nil {
		traduttore.SalvaMemoria()
	}
}

// Chiudi salva tutto quando Tasso si chiude.
func Chiudi() {
	if !avviato.Load() {
		return
	}
	if traduttore != nil {
		traduttore.SalvaMemoria() // libreria del gioco e correzioni dell'IA: niente va perso all'uscita
	}
	ia.Ferma()
	if traduttore != nil {
		// una correzione dell'IA arrivata mentre il motore si chiudeva: salvo anche quella
		// (salva solo se qualcosa è cambiato, quindi di solito non scrive niente)
		traduttore.SalvaMemoria()
	}
	sv.ferma()
	if ocr != nil {
		ocr.Chiudi()
	}
	motoreMu.Lock()
	m := motore
	motoreMu.Unlock()
	if m != nil {
		m.Dispatch(func() { m.Terminate() })
	}
	if srvLocale != nil {
		_ = srvLocale.Close()
	}
}

// assicuraMotore apre (una volta sola) la finestra invisibile con il traduttore Mozilla.
// Serve il traduttore già scaricato; altrimenti parte dopo lo scaricamento.
// motoreAvviato: il motore è aperto (o si sta aprendo). Se la finestra non parte torna false,
// così il prossimo tentativo (scaricamento, interruttore) riprova invece di restare bloccato.
var (
	motoreAvviato atomic.Bool
	motoreAvvioMu sync.Mutex
)

func assicuraMotore() {
	if !avviato.Load() || !mozillaPresente() {
		return
	}
	motoreMu.Lock()
	url := motoreURL
	motoreMu.Unlock()
	if url == "" {
		return
	}
	motoreAvvioMu.Lock()
	defer motoreAvvioMu.Unlock()
	if motoreAvviato.Load() {
		motoreMu.Lock()
		m := motore
		motoreMu.Unlock()
		if e, _ := mozErr.Load().(string); m != nil && !mozOK.Load() && e != "" {
			// il motore c'è ma ha detto che non è pronto (file mancanti o rovinati): ricarico la sua pagina
			mozErr.Store("") // l'errore vecchio non vale più: aspetto la risposta della pagina ricaricata
			m.Dispatch(func() { m.Navigate(url) })
			rinascondiMotore(m)
		}
		return
	}
	motoreAvviato.Store(true)
	mozErr.Store("")
	// Il motore nasce nel suo filo e chi chiama non aspetta (prima aspettava tutta la nascita di
	// WebView2 tenendo il lucchetto: i pulsanti di Tasso e F7 restavano fermi, e per sempre se
	// WebView2 non rispondeva). Lo stato arriva con mozillaPronto / emetti("aggiorna").
	go filoMotore(url)
}

// scadenzaMotore: quanto aspettare al massimo che WebView2 crei la finestra del motore.
const scadenzaMotore = 20 * time.Second

// filoMotore: il filo della finestra del motore (COM in STA come vuole WebView2, giro di
// messaggi suo). Finisce quando la finestra si chiude.
func filoMotore(url string) {
	defer guard("motore")
	defer motoreAvviato.Store(false)
	runtime.LockOSThread() // la finestra del motore ha il suo giro di messaggi su questo filo
	// Niente UnlockOSThread: alla fine del goroutine Go chiude questo filo, con il suo COM.
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil {
		// S_FALSE (già STA) va bene; RPC_E_CHANGED_MODE: filo già in MTA, si prova lo stesso
		scriviLog("motore: CoInitializeEx: " + err.Error())
	} else {
		defer windows.CoUninitialize()
	}
	m := creaMotore()
	if m == nil {
		mozillaPronto(false, "la finestra nascosta del traduttore non si è aperta")
		emetti("aggiorna", stato())
		return
	}
	_ = m.Bind("goMozillaPronto", func(ok bool, errore string) string {
		h := uintptr(m.Window())
		m.Dispatch(func() { nascondiMotore(h) }) // pagina caricata: la rimetto via, per sicurezza
		mozTimeout.Store(0)
		mozillaPronto(ok, errore)
		emetti("aggiorna", stato())
		if ok {
			go func() { defer guard("traduce:scalda"); scaldaCoppia() }()
		}
		return "ok"
	})
	_ = m.Bind("goMozFatto", func(id int64, testo, errore string) string { moz.fatto(id, testo, errore); return "ok" })
	// se un processo di WebView2 cade: la pagina si ricarica; se cade il browser, il motore si
	// chiude e il prossimo assicuraMotore lo ricrea (prima restava "pronto" e ogni frase
	// aspettava 15 s)
	webview2.SuProcessoCaduto(m, func(tipo uint32) {
		scriviLog(fmt.Sprintf("motore: processo di WebView2 caduto (tipo %d)", tipo))
		mozOK.Store(false)
		mozErr.Store("il traduttore veloce si è fermato: lo riavvio")
		emetti("aggiorna", stato())
		switch tipo {
		case 1, 2: // pagina caduta o bloccata: si ricarica
			m.Navigate(url)
		case 0: // browser caduto: la WebView non si usa più
			m.Destroy()
			go func() {
				defer guard("traduce:motore-riavvio")
				time.Sleep(2 * time.Second)
				assicuraMotore()
			}()
		}
	})
	motoreMu.Lock()
	motore = m
	motoreMu.Unlock()
	m.Navigate(url)
	rinascondiMotore(m)
	m.Run()
	motoreMu.Lock()
	if motore == m {
		motore = nil
	}
	motoreMu.Unlock()
	mozOK.Store(false) // finito il giro della finestra il traduttore veloce non c'è più
}

// evalMotore esegue del codice nella pagina del motore (se c'è).
func evalMotore(js string) bool {
	motoreMu.Lock()
	m := motore
	motoreMu.Unlock()
	if m == nil {
		return false
	}
	m.Dispatch(func() { m.Eval(js) })
	return true
}

// creaMotore: finestra WebView2 fuori dallo schermo, senza icona nella barra e senza prendere
// il fuoco. Non la nascondo del tutto: una WebView nascosta può rallentare i suoi calcoli.
//
// Primo tentativo: la finestra nasce GIÀ fuori dallo schermo (FuoriSchermo: stile normale,
// TOOLWINDOW|NOACTIVATE, SW_SHOWNOACTIVATE, niente SetFocus, niente LAYERED, niente argomenti
// in più per il browser): niente lampo bianco, niente pulsante nella barra, niente fuoco rubato
// al gioco. Se WebView2 non parte così (il 26/11 una finestra nata nascosta in un altro modo,
// WS_POPUP a -32000, non partiva), secondo tentativo con il modo di prima (finestra normale
// spostata subito dopo): così non può mai andare peggio di prima. Tutto finisce nel log.
func creaMotore() webview2.WebView {
	if w := creaMotoreCon(true); w != nil {
		return w
	}
	scriviLog("motore: non partito fuori dallo schermo (" + webview2.UltimoErrore() + "): riprovo nel modo di prima")
	w := creaMotoreCon(false)
	if w == nil {
		scriviLog("motore: non partito neanche nel modo di prima (" + webview2.UltimoErrore() + ")")
		logErrore("motore-finestra", "WebView2 non partito: "+webview2.UltimoErrore(), nil)
	}
	return w
}

func creaMotoreCon(fuori bool) (w webview2.WebView) {
	defer func() {
		if r := recover(); r != nil {
			logErrore("motore-finestra", r, debug.Stack())
			w = nil
		}
	}()
	// Niente WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS: il motore usa la stessa cartella dati della
	// finestra di Tasso, e WebView2 rifiuta di creare l'ambiente se gli argomenti sono diversi
	// (il motore non partiva più e il traduttore veloce restava "non pronto", 25/11/2026).
	// 3.3.3: gli argomenti li mette ora per tutti webviewloader/opzioni.go (argomentiBrowser), uguali ovunque.
	w = webview2.NewWithOptions(webview2.WebViewOptions{
		DataPath:      motoreDati,
		AutoFocus:     false,
		ScadenzaAvvio: scadenzaMotore,
		WindowOptions: webview2.WindowOptions{
			Title: "Tasso Traduce (motore)", Width: 320, Height: 240,
			FuoriSchermo: fuori,
		},
	})
	if w == nil {
		return nil
	}
	nascondiMotore(uintptr(w.Window()))
	return w
}

// rinascondiMotore ripete nascondiMotore nel filo della finestra (subito e dopo 0,5, 2 e 5
// secondi): WebView2 a volte rimette a posto la finestra mentre si avvia o carica la pagina.
func rinascondiMotore(m webview2.WebView) {
	if m == nil {
		return
	}
	h := uintptr(m.Window())
	m.Dispatch(func() { nascondiMotore(h) })
	for _, d := range []time.Duration{500 * time.Millisecond, 2 * time.Second, 5 * time.Second} {
		time.AfterFunc(d, func() {
			motoreMu.Lock()
			ancora := motore == m
			motoreMu.Unlock()
			if ancora {
				m.Dispatch(func() { nascondiMotore(h) })
			}
		})
	}
}

// avviaLogErrori: una riga in crash.txt di Tasso Traduce a ogni apertura. comeProgramma=true
// solo quando Tasso Traduce gira da solo: allora anche gli errori fatali del programma vanno lì.
// Dentro Tasso NO: SetCrashOutput vale per tutto il processo e l'ultima chiamata vince, e i
// crash di tutto Tasso finivano nel file del traduttore (collaudo 26/11).
func avviaLogErrori(comeProgramma bool) {
	p := filepath.Join(dirApp, "logs", "crash.txt")
	ruotaLogDati(p, 1<<20)
	f, err := apriLogDati(p)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString("--- Tasso Traduce " + versione + " aperto il " + time.Now().Format("02/01/2006 15:04:05") + "\r\n")
	if comeProgramma {
		_ = debug.SetCrashOutput(f, debug.CrashOptions{})
	}
}

func logErrore(dove string, r interface{}, stack []byte) {
	f, err := apriLogDati(filepath.Join(dirApp, "logs", "crash.txt"))
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = fmt.Fprintf(f, "--- Errore fermato il %s in %s: %v\r\n%s\r\n", time.Now().Format("02/01/2006 15:04:05"), dove, r, stack)
}

// scriviLog: una riga in logs\motore.txt (nascita del motore, tentativi, processi caduti).
func scriviLog(riga string) {
	p := filepath.Join(dirApp, "logs", "motore.txt")
	ruotaLogDati(p, 256<<10)
	f, err := apriLogDati(p)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = fmt.Fprintf(f, "%s %s\r\n", time.Now().Format("02/01/2006 15:04:05"), riga)
}

// guard: con defer all'inizio di ogni goroutine, così un errore non chiude il programma.
func guard(dove string) {
	if r := recover(); r != nil {
		logErrore(dove, r, debug.Stack())
	}
}

// ---------------------------------------------------------------- server locale per l'interfaccia

// L'interfaccia e il traduttore Mozilla (WebAssembly) girano dentro WebView2 e leggono i file
// da questo piccolo server, che ascolta SOLO su 127.0.0.1 e solo con un percorso segreto.
func avviaServerLocale() (*http.Server, string, error) {
	tok := make([]byte, 16)
	_, _ = rand.Read(tok)
	pre := "/" + hex.EncodeToString(tok) + "/"
	ui, _ := fs.Sub(fileUI, "ui")
	mux := http.NewServeMux()
	mux.Handle(pre, http.StripPrefix(pre, http.FileServer(http.FS(ui))))
	mux.HandleFunc(pre+"modelli/registry.json", func(w http.ResponseWriter, r *http.Request) {
		reg := map[string]map[string]interface{}{"enit": {}}
		for _, f := range fileMozillaENIT {
			parte := "model"
			if strings.HasPrefix(f.Nome, "lex") {
				parte = "lex"
			} else if strings.HasPrefix(f.Nome, "vocab") {
				parte = "vocab"
			}
			reg["enit"][parte] = map[string]interface{}{"name": pre + "modelli/" + f.Nome, "size": f.Byte, "expectedSha256Hash": f.SHA256}
		}
		reg["iten"] = map[string]interface{}{}
		for _, f := range fileMozillaITEN {
			parte := "model"
			if strings.HasPrefix(f.Nome, "lex") {
				parte = "lex"
			} else if strings.HasPrefix(f.Nome, "vocab") {
				parte = "vocab"
			}
			reg["iten"][parte] = map[string]interface{}{"name": pre + "modelli-iten/" + f.Nome, "size": f.Byte, "expectedSha256Hash": f.SHA256}
		}
		// le altre lingue scaricate (ognuna verso e dall'inglese)
		for _, l := range lingueGioco {
			for _, c := range [][2]string{{l.Codice, "en"}, {"en", l.Codice}} {
				if c[0] == c[1] || c == [2]string{"en", "it"} || c == [2]string{"it", "en"} || !coppiaPresente(dirApp, c[0], c[1]) {
					continue
				}
				k := c[0] + c[1]
				reg[k] = map[string]interface{}{}
				for _, f := range filesCoppia(c[0], c[1]) {
					reg[k][parteFile(f.Nome)] = map[string]interface{}{"name": pre + "modelli-lingue/" + k + "/" + f.Nome, "size": f.Byte, "expectedSha256Hash": f.SHA256}
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(reg)
	})
	mux.Handle(pre+"modelli-lingue/", http.StripPrefix(pre+"modelli-lingue/", http.FileServer(http.Dir(filepath.Join(dirApp, "modelli", "lingue")))))
	mux.Handle(pre+"modelli/", http.StripPrefix(pre+"modelli/", http.FileServer(http.Dir(dirMozilla()))))
	mux.Handle(pre+"modelli-iten/", http.StripPrefix(pre+"modelli-iten/", http.FileServer(http.Dir(dirMozillaITEN()))))
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, "", err
	}
	srv := &http.Server{Handler: soloLocale(mux), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		defer guard("server-locale")
		_ = srv.Serve(l)
	}()
	return srv, fmt.Sprintf("http://%s%smotore.html", l.Addr().String(), pre), nil
}

func soloLocale(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		if host != "127.0.0.1" {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		if strings.HasSuffix(r.URL.Path, ".wasm") {
			w.Header().Set("Content-Type", "application/wasm")
		}
		w.Header().Set("Cache-Control", "no-store")
		h.ServeHTTP(w, r)
	})
}

// ---------------------------------------------------------------- collegamento con l'interfaccia

func emetti(nome string, dati interface{}) {
	if wv == nil {
		return
	}
	b, err := json.Marshal(dati)
	if err != nil {
		return
	}
	js := "window.tt && window.tt." + nome + " && window.tt." + nome + "(" + string(b) + ");"
	wv.Dispatch(func() { wv.Eval(js) })
}

func collega(w webview2.WebView) {
	_ = w.Bind("ttStato", func() map[string]interface{} { return stato() })
	// ttPrepara: la pagina Giochi è aperta (mai in Ufficio) e il traduttore è già scaricato:
	// lo preparo, così l'interruttore e la procedura lo trovano pronto
	_ = w.Bind("ttPrepara", func() string {
		if mozillaPresente() && !motoreAvviato.Load() {
			go func() { defer guard("traduce:assicuraMotore"); assicuraMotore() }()
		}
		return "ok"
	})
	_ = w.Bind("ttScaricaMozilla", func() string { go scaricaMozilla(); return "ok" })
	_ = w.Bind("ttScaricaIA", func() string { go scaricaIA(); return "ok" })
	_ = w.Bind("ttScaricaChat", func() string { go scaricaChat(); return "ok" })
	_ = w.Bind("ttApplicaTraduzione", func(nome, cartella, modo string) string {
		accendiTraduzione()
		if modo == "file" {
			go applicaModGioco(nome, cartella)
		} else {
			go applicaTraduzione(nome, cartella)
		}
		return "ok"
	})
	_ = w.Bind("ttLingue", func() []map[string]any { return elencoLingue() })
	_ = w.Bind("ttImpostaLingue", func(da, a string) string {
		if _, ok := linguaDa(a); !ok {
			return "no"
		}
		if _, ok := linguaDa(da); !ok && da != "auto" {
			return "no"
		}
		if da == a {
			return "uguali"
		}
		muImp.Lock()
		cambiata := imp.LinguaDa != da || imp.LinguaA != a
		imp.LinguaDa, imp.LinguaA = da, a
		muImp.Unlock()
		salvaImp()
		if cambiata {
			linguaRilevata.Store("") // nuova scelta: riparto da zero con il riconoscimento
		}
		// fix331 (sw331-17): coppia nuova → carico subito il suo modello, così il primo F7 è svelto
		if cambiata && mozOK.Load() {
			go func() { defer guard("traduce:scalda"); scaldaCoppia() }()
		}
		return "ok"
	})
	// lingue scelte in Impostazioni ma non scaricate: scarico i modelli che mancano
	_ = w.Bind("ttScaricaLingue", func(da, a string) string {
		if da == "" || da == "auto" {
			da = "en"
		}
		if _, ok := linguaDa(da); !ok {
			return "no"
		}
		if _, ok := linguaDa(a); !ok {
			return "no"
		}
		if !scaricandoLin.CompareAndSwap(false, true) {
			return "occupato"
		}
		go func() {
			defer guard("scarica-lingue")
			defer scaricandoLin.Store(false)
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
			defer cancel()
			err := scaricaLingue(ctx, da, a, func(p int) {
				emetti("avanzamento", map[string]interface{}{"cosa": "lingue", "fatti": p, "totale": 100})
			})
			if err != nil {
				emetti("erroreScarica", map[string]string{"cosa": "lingue", "errore": erroreScaricaPerUtente("lingue", err)})
				return
			}
			if da == "en" && a == "it" {
				assicuraMotore() // il traduttore veloce è arrivato adesso: apro il motore
			} else {
				ricaricaMozilla()
			}
			tastoSeScelto() // le lingue scaricate: F7 nel gioco accende la traduzione
			emetti("lingue", elencoLingue())
			emetti("scaricato", map[string]string{"cosa": "lingue"})
		}()
		return "ok"
	})
	_ = w.Bind("ttInstallaOCR", func(codice string) string { return installaLetturaOCR(codice) })
	// 3.1: dopo "Apri il gioco" di Tasso controllo se la traduzione parte davvero.
	_ = w.Bind("ttVerifica", func(cartella string) string { return VerificaDopoAvvio(cartella) })
	_ = w.Bind("ttFermaTraduzione", func(cartella string) string {
		if e := fermaModGioco(cartella); e != "" {
			if e == msgElencoNonValido {
				// non lo posso togliere io, ma non lo considero più tradotto (il messaggio dice cosa fare)
				impostaGiocoTradotto(cartella, false)
			}
			emetti("aggiorna", stato()) // fermaModGioco può averlo già segnato come non tradotto
			return e
		}
		impostaGiocoTradotto(cartella, false)
		emetti("aggiorna", stato())
		return "ok"
	})
	_ = w.Bind("ttScaricaVoci", func() string { go scaricaVoci(); return "ok" })
	_ = w.Bind("ttAccendiVoci", func(on bool) map[string]string {
		if on && !acceso.Load() {
			// le voci si traducono solo con la traduzione accesa: la accendo io (come la chat degli
			// altri), perché nella pagina non c'è più un interruttore generale
			if !mozOK.Load() && !mozillaPresente() {
				return map[string]string{"errore": "Prima scarica il traduttore veloce in Impostazioni giochi."}
			}
			if !accendi(true) {
				return map[string]string{"errore": "Non riesco ad accendere la traduzione adesso: chiudi Tasso e riaprilo, poi riprova."}
			}
		}
		go func() {
			defer guard("voci-finestra")
			if err := accendiVoci(on); err != nil {
				emetti("info", map[string]string{"testo": testoTasso("Voci: ", "Voices: ") + trTasso(err.Error())})
			}
			emetti("aggiorna", stato())
		}()
		return map[string]string{}
	})
	// le traduzioni passano da Mozilla dentro questa stessa pagina: se aspettassi qui bloccherei
	// la pagina, quindi rispondo subito e mando il risultato con l'evento "chat"
	_ = w.Bind("ttScegliZona", func() string { go scegliZonaGioco(); return "ok" })
	_ = w.Bind("ttScegliZonaChat", func() string { go scegliZonaChat(); return "ok" })
	_ = w.Bind("ttImpostaChatAltri", func(on bool) string {
		if on && !zonaChatPresente(leggiImp()) {
			return "zona" // prima va scelta la zona della chat
		}
		if on {
			accendiTraduzione() // la chat degli altri legge lo schermo solo con la traduzione accesa
		}
		impostaChatAltri(on)
		return "ok"
	})
	_ = w.Bind("ttImpostaTasto", func(nome string, codice uint32) map[string]string {
		muImp.Lock()
		attuali := tastiCompleti(imp.Tasti)
		muImp.Unlock()
		if err := controllaTasto(nome, codice, attuali); err != nil {
			return map[string]string{"errore": err.Error()}
		}
		vecchio := attuali[nome]
		attuali[nome] = codice
		occupato := map[string]string{"errore": etichettaTasto(codice) + " lo usa già Windows o un altro programma: scegline un altro."}
		var altri []string // altri tasti (non quello nuovo) presi da un altro programma
		if acceso.Load() {
			for _, f := range cambiaTasti(attuali) {
				if f == nome { // il tasto nuovo è preso da un altro programma: rimetto com'era
					attuali[nome] = vecchio
					cambiaTasti(attuali)
					return occupato
				}
				altri = append(altri, f)
			}
		} else if !InUfficio.Load() {
			// traduzione spenta: provo lo stesso il tasto nuovo (un attimo), così dico subito se è
			// già preso, poi rimetto solo il tasto che accende la traduzione dal gioco
			f := cambiaTasti(map[string]uint32{nome: codice})
			if len(f) > 0 {
				cambiaTasti(soloTastoAccendi())
				return occupato
			}
		}
		muImp.Lock()
		imp.Tasti = attuali
		muImp.Unlock()
		salvaImp()
		if !acceso.Load() {
			cambiaTasti(soloTastoAccendi()) // subito il tasto nuovo, senza riavviare
		}
		r := map[string]string{"etichetta": etichettaTasto(codice)}
		if len(altri) > 0 {
			r["avviso"] = "Già usati da un altro programma: " + nomiTasti(altri, attuali) + "."
		}
		return r
	})
	_ = w.Bind("ttTastiDiBase", func() string {
		muImp.Lock()
		imp.Tasti = nil
		muImp.Unlock()
		salvaImp()
		if acceso.Load() {
			if f := cambiaTasti(tastiCompleti(nil)); len(f) > 0 {
				return fmt.Sprintf("occupati:%d", len(f))
			}
		} else if f := cambiaTasti(soloTastoAccendi()); len(f) > 0 {
			return "occupati:1"
		}
		return "ok"
	})
	_ = w.Bind("ttAccendi", func(on bool) bool { return accendi(on) })
	// passando a Ufficio la traduzione si spegne e i tasti dei giochi si tolgono; tornando a Gaming
	// tornano i tasti (la traduzione la riaccendi tu con F7)
	_ = w.Bind("ttSpegniPerUfficio", func() bool {
		spegniPerUfficio()
		return false
	})
	_ = w.Bind("ttImpostaTuttoAuto", func(on bool) bool {
		muImp.Lock()
		imp.TuttoAuto = on
		muImp.Unlock()
		salvaImp()
		tastoSeScelto()
		if !on && paginaAttiva.Load() {
			paginaAttiva.Store(false)
			paginaGiro.Add(1)
			NascondiPagina()
		}
		return on
	})
	_ = w.Bind("ttImpostaInglese", func(on bool) string {
		muImp.Lock()
		imp.MostraEN = on
		muImp.Unlock()
		salvaImp()
		ov.ImpostaInglese(on)
		return "ok"
	})
	_ = w.Bind("ttImpostaPosizione", func(p string) string {
		switch p {
		case "sopra", "sotto", "copri", "lato", "sottotitoli":
		default:
			p = "sopra"
		}
		muImp.Lock()
		imp.Posizione = p
		muImp.Unlock()
		salvaImp()
		ov.ImpostaPosizione(p)
		ricordaProfilo()
		return p
	})
	_ = w.Bind("ttImpostaFont", func(px int) int {
		muImp.Lock()
		imp.DimFont = clamp(px, 14, 48)
		px = imp.DimFont
		muImp.Unlock()
		salvaImp()
		ov.ImpostaFont(px)
		ricordaProfilo()
		return px
	})
	_ = w.Bind("ttImpostaMotore", func(m string) string {
		if m != "auto" && m != "ia" && m != "mozilla" {
			return "no"
		}
		muImp.Lock()
		imp.Motore = m
		muImp.Unlock()
		salvaImp()
		go preparaMotori()
		sveglia() // l'IA si accende o si spegne subito, non al prossimo controllo
		return "ok"
	})
	_ = w.Bind("ttImpostaLivelloIA", func(l string) string {
		if l != "auto" && l != "grande" && l != "media" && l != "piccola" {
			return "no"
		}
		muImp.Lock()
		imp.LivelloIA = l
		muImp.Unlock()
		salvaImp()
		livelloCambiato.Store(true) // si applica subito, anche se è un livello più alto
		sveglia()
		return "ok"
	})
	_ = w.Bind("ttCronologia", func() []Risultato { return cronologia() })
	_ = w.Bind("ttSalvaCronologia", func() string { return salvaCronologia() })
	// Parole fisse: i nomi da non tradurre valgono per tutte le lingue, le parole "sempre così"
	// sono quelle verso la lingua che vuoi adesso (ogni lingua di arrivo ha le sue).
	_ = w.Bind("ttGlossario", func() map[string]any {
		i := leggiImp()
		a := linguaArrivo(i)
		g := i.Glossario.perArrivo(a)
		if g.NonTradurre == nil {
			g.NonTradurre = []string{}
		}
		if g.Termini == nil {
			g.Termini = map[string]string{}
		}
		return map[string]any{"non_tradurre": g.NonTradurre, "termini": g.Termini, "lingua_a": a}
	})
	_ = w.Bind("ttSalvaGlossario", func(g Glossario, a string) string {
		if _, ok := linguaDa(a); !ok {
			return "no"
		}
		if g.NonTradurre == nil {
			g.NonTradurre = []string{}
		}
		muImp.Lock()
		nuovo := imp.Glossario
		nuovo.NonTradurre = g.NonTradurre
		nuovo = nuovo.conTerminiPer(a, g.Termini)
		if nuovo.Termini == nil {
			nuovo.Termini = map[string]string{}
		}
		imp.Glossario = nuovo
		muImp.Unlock()
		salvaImp()
		if traduttore != nil {
			traduttore.ImpostaGlossario(nuovo)
		}
		return "ok"
	})
}

// ---------------------------------------------------------------- stato generale

var (
	traduttore *Traduttore
	ocr        *LettoreOCR
	ia         = &ServerIA{}
	motoreAtt  atomic.Value // stringa: "IA", "Mozilla", ""
	mozOK      atomic.Bool
	mozErr     atomic.Value
	scaricando atomic.Bool
	occupato   atomic.Bool
)

// gpu e ocrErr si scrivono da altri fili mentre stato() li legge: sempre col lucchetto.
var (
	muStatoVario sync.Mutex
	gpu          InfoGPU
	ocrErr       string
)

func gpuAttuale() InfoGPU {
	muStatoVario.Lock()
	defer muStatoVario.Unlock()
	return gpu
}

func impostaGPU(g InfoGPU) {
	muStatoVario.Lock()
	gpu = g
	muStatoVario.Unlock()
}

func ocrErrore() string {
	muStatoVario.Lock()
	defer muStatoVario.Unlock()
	return ocrErr
}

func impostaOcrErr(s string) {
	muStatoVario.Lock()
	ocrErr = s
	muStatoVario.Unlock()
}

// giochiTradottiCopia: copia della mappa, fatta col lucchetto (json.Marshal della mappa vera
// mentre impostaGiocoTradotto la cambia farebbe chiudere Tasso).
func giochiTradottiCopia() map[string]bool {
	muImp.Lock()
	defer muImp.Unlock()
	out := make(map[string]bool, len(imp.GiochiTradotti))
	for k, v := range imp.GiochiTradotti {
		out[k] = v
	}
	return out
}

func stato() map[string]interface{} {
	i := leggiImp()
	ma, _ := motoreAtt.Load().(string)
	me, _ := mozErr.Load().(string)
	return map[string]interface{}{
		"versione":        versione,
		"zona":            i.Zona,
		"auto":            i.Auto,
		"mostra_en":       i.MostraEN,
		"dim_font":        i.DimFont,
		"posizione":       i.Posizione,
		"tutto_auto":      i.TuttoAuto,
		"chat_altri":      i.ChatAltri,
		"zona_chat_ok":    zonaChatPresente(i),
		"chat_giochi":     giochiConChat(),
		"acceso":          acceso.Load(),
		"tasti":           etichetteTasti(i.Tasti),
		"motore":          i.Motore,
		"mozilla_file":    mozillaPresente(),
		"mozilla_ok":      mozOK.Load(),
		"mozilla_err":     me,
		"ia_file":         iaPresenteSvelto(),
		"ia_offerta":      motoreIADisponibile(),
		"ia_pc_ok":        iaAdattaPC(),
		"ia_pc_motivo":    iaMotivoPC(),
		"ia_attiva":       ia.Attivo(),
		"ia_profilo":      profiloAttuale(),
		"ia_livello":      i.LivelloIA,
		"ia_media":        mediaPresenteSvelto(), // Officina SW-02: mai l'impronta di 4,5 GB qui
		"ia_piccola":      mediaPresenteSvelto(),
		"ia_gb":           map[string]float64{"piccola": vramPiccola, "piccola_min": vramPiccolaStrati(stratiPiccolaMin), "media": vramMedia, "grande": vramIntero},
		"ia_corrette":     correzioniFatte(),
		"gpu":             gpuAttuale(),
		"motore_ora":      ma,
		"ocr_err":         ocrErrore(),
		"scaricando":      scaricando.Load(),
		"scaricando_ia":   scaricandoIA.Load(),
		"chat_file":       chatPresente(),
		"giochi_tradotti": giochiTradottiCopia(),
		"lingua_da":       i.LinguaDa,
		"lingua_a":        linguaArrivo(i),
		"voci":            statoVoci(),
		"scaricando_chat": scaricandoChat.Load(),
	}
}

func mozillaPresente() bool {
	for _, f := range fileMozillaENIT {
		if _, err := os.Stat(filepath.Join(dirMozilla(), f.Nome)); err != nil {
			return false
		}
	}
	return true
}

// erroreScaricaPerUtente: il messaggio semplice per la pagina; l'errore tecnico (nome del file,
// indirizzo, errore di rete) va nel registro logs\motore.txt.
func erroreScaricaPerUtente(cosa string, err error) string {
	scriviLog("scaricamento non riuscito (" + cosa + "): " + err.Error())
	return msgErroreScarica(err)
}

func scaricaMozilla() {
	defer guard("scarica-mozilla")
	if !scaricando.CompareAndSwap(false, true) {
		return
	}
	defer scaricando.Store(false)
	muImp.Lock()
	imp.MozillaSi = true
	muImp.Unlock()
	salvaImp()
	err := scaricaTutti(context.Background(), dirMozilla(), fileMozillaENIT, func(f, t int64) {
		emetti("avanzamento", map[string]interface{}{"cosa": "mozilla", "fatti": f, "totale": t})
	})
	if err != nil {
		emetti("erroreScarica", map[string]string{"cosa": "mozilla", "errore": erroreScaricaPerUtente("mozilla", err)})
		return
	}
	assicuraMotore() // il traduttore è arrivato: apro il motore
	tastoSeScelto()  // scelto adesso: da qui F7 nel gioco lo accende
	emetti("scaricato", map[string]string{"cosa": "mozilla"})
}

func mozillaPronto(ok bool, errore string) {
	mozOK.Store(ok)
	mozErr.Store(errore)
	if ok {
		go preparaMotori()
		avviaCollaudoSeServe()
		if paginaAttiva.Load() {
			// le scritte rimaste in inglese aspettando il traduttore si traducono adesso
			paginaRileggi.Store(true)
		}
	}
}

// muMotori: un solo preparaMotori alla volta.
var muMotori sync.Mutex

func profiloAttuale() string {
	p, _ := profiloIA.Load().(string)
	return p
}

func correzioniFatte() map[string]int64 {
	if traduttore == nil { // Tasso Traduce non ancora avviato
		return map[string]int64{"fatte": 0, "cambiate": 0, "attesa": 0}
	}
	f, c, n := traduttore.StatoCorrezioni()
	return map[string]int64{"fatte": f, "cambiate": c, "attesa": int64(n)}
}

// preparaMotori sceglie i motori in base alle impostazioni e alla scheda video.
func preparaMotori() {
	defer guard("motori")
	muMotori.Lock()
	defer muMotori.Unlock()
	// Mozilla traduce sempre e subito; l'IA (se installata) fa solo da correttore in sottofondo:
	// come traduttore da zero andava peggio di Mozilla (prova del 7/11/2026).
	var motori []Motore
	if mozOK.Load() {
		motori = append(motori, moz)
	}
	traduttore.ImpostaMotori(motori...)
	if len(motori) > 0 {
		motoreAtt.Store(motori[0].Nome())
	} else {
		motoreAtt.Store("")
	}
	if iaPresente() {
		avviaSorveglianzaIA()
	}
	emetti("aggiorna", stato())
}

// ---------------------------------------------------------------- motore Mozilla (dentro WebView2)

type ponteMozilla struct {
	mu     sync.Mutex
	id     int64
	attesa map[int64]chan [2]string
}

var moz = &ponteMozilla{attesa: map[int64]chan [2]string{}}

// mozTimeout: quante frasi di fila il motore non ha risposto.
var mozTimeout atomic.Int32

func (p *ponteMozilla) Nome() string { return "Mozilla" }

func (p *ponteMozilla) Traduci(ctx context.Context, r RichiestaTraduzione) (string, error) {
	return p.traduciCoppia(ctx, r.Testo, "en", "it")
}

// TraduciCoppia: per le lingue diverse da inglese → italiano (con l'inglese in mezzo se serve).
func (p *ponteMozilla) TraduciCoppia(ctx context.Context, testo, da, a string) (string, error) {
	return p.traduciCoppia(ctx, testo, da, a)
}

// traduciCoppia: Mozilla dentro WebView2, da una lingua all'altra ("en"→"it" o "it"→"en").
func (p *ponteMozilla) traduciCoppia(ctx context.Context, testo, da, a string) (string, error) {
	if !mozOK.Load() {
		return "", errors.New("traduttore veloce non pronto")
	}
	p.mu.Lock()
	p.id++
	id := p.id
	ch := make(chan [2]string, 1)
	p.attesa[id] = ch
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.attesa, id)
		p.mu.Unlock()
	}()
	b, _ := json.Marshal(testo)
	lotto := ctx.Value(chiaveLotto{}) != nil
	js := fmt.Sprintf("window.tt && window.tt.moz(%d, %s, %q, %q, %v);", id, b, da, a, lotto)
	if !evalMotore(js) {
		return "", errors.New("traduttore veloce non pronto")
	}
	select {
	case v := <-ch:
		mozTimeout.Store(0)
		if v[1] != "" {
			return "", errors.New(v[1])
		}
		return v[0], nil
	case <-time.After(15 * time.Second):
		// due frasi di fila senza risposta: la pagina del motore è ferma o morta. Non è più
		// "pronto" (le frasi non aspettano più 15 s l'una) e la pagina si ricarica.
		if mozTimeout.Add(1) >= 2 && mozOK.CompareAndSwap(true, false) {
			mozErr.Store("il traduttore veloce non risponde")
			scriviLog("motore: due frasi senza risposta, ricarico la pagina")
			emetti("aggiorna", stato())
			go func() { defer guard("traduce:assicuraMotore"); assicuraMotore() }()
		}
		return "", errors.New("il traduttore veloce non risponde")
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (p *ponteMozilla) fatto(id int64, testo, errore string) {
	p.mu.Lock()
	ch := p.attesa[id]
	p.mu.Unlock()
	if ch != nil {
		select {
		case ch <- [2]string{testo, errore}:
		default:
		}
	}
}

// ---------------------------------------------------------------- tasti, zona, traduzione

// acceso: interruttore generale. All'avvio è sempre spento: niente legge lo schermo finché
// non lo accendi tu.
var acceso atomic.Bool

// accendiTraduzione accende la traduzione dei giochi (motore e tasti rapidi), se era spenta.
func accendiTraduzione() {
	if !avviato.Load() || InUfficio.Load() {
		return // Tasso Traduce non è ancora partito (niente tasti senza la finestrella), o Tasso è in Ufficio
	}
	assicuraFinestrella()
	avviaServerModGioco()
	preparaLibrerie()
	assicuraMotore()
	if acceso.CompareAndSwap(false, true) {
		cambiaTasti(tastiCompleti(leggiImp().Tasti))
	}
}

func suTasto(id int) {
	if !acceso.Load() && id == tastoPagina && !InUfficio.Load() {
		// traduttore spento (gioco aperto fuori da Tasso, o interruttore mai acceso): il tasto
		// nel gioco lo accende da solo, se il traduttore è scaricato, e lo dice con un avviso
		if !mozOK.Load() && !mozillaPresente() {
			avvisoBreve(testoTasso("Tasso: prima scarica il traduttore in Tasso → Giochi → Impostazioni.",
				"Tasso: first download the translator in Tasso → Games → Settings."))
			return
		}
		if !accendi(true) {
			emetti("info", map[string]string{"testo": "Non riesco ad accendere la traduzione adesso: chiudi Tasso e riaprilo, poi riprova."})
			return
		}
		emetti("aggiorna", stato())
		// niente fascia nera: il badge in alto al centro dice "Traduco…" appena parte la schermata
		emetti("info", map[string]string{"testo": testoTasso("Traduttore acceso: traduco le scritte del gioco.", "Translator on: translating the game text.")})
	}
	if !acceso.Load() && id != tastoCronologia {
		emetti("info", map[string]string{"testo": "La traduzione dei giochi è spenta: premi " + nomeTasto("pagina") + " nel gioco per accenderla."})
		return
	}
	switch id {
	case tastoSeleziona:
		if sel.hwnd.Load() != 0 {
			return // la scelta è già aperta: il velo davanti non è il gioco
		}
		selPerChat.Store(false) // F9 sceglie sempre la zona dei dialoghi
		ov.RicordaGioco()       // F9 premuto mentre giochi: quella è la finestra del gioco
		ov.ApriSelezione()
	case tastoTraduci:
		traduciOra(true)
	case tastoAuto:
		impostaAuto(!leggiImp().Auto)
	case tastoInglese:
		muImp.Lock()
		imp.MostraEN = !imp.MostraEN
		on := imp.MostraEN
		muImp.Unlock()
		salvaImp()
		ov.ImpostaInglese(on)
		emetti("aggiorna", stato())
	case tastoPagina:
		attivaPagina()
	case tastoChat:
		go suTastoChat()
	case tastoVoci:
		go func() {
			defer guard("commuta-voci")
			on, err := commutaVoci()
			if err != nil {
				avvisoBreve(testoTasso("Voci: ", "Voices: ") + trTasso(err.Error()))
			} else if on {
				avvisoBreve(testoTasso("Sottotitoli delle voci accesi: ascolto l'audio del gioco (tutto resta sul PC)",
					"Voice subtitles on: I'm listening to the game audio (everything stays on the PC)"))
			} else {
				avvisoBreve(testoTasso("Sottotitoli delle voci spenti", "Voice subtitles off"))
			}
			emetti("aggiorna", stato())
		}()
	case tastoCronologia:
		emetti("apriCronologia", nil)
		if wv != nil {
			h := uintptr(wv.Window())
			pShowWindow.Call(h, 9) // SW_RESTORE
			pSetForeground.Call(h)
		}
	}
}

func suZonaScelta(z Zona) {
	if selPerChat.Swap(false) {
		zonaChatScelta(z)
		return
	}
	if ov.giocoAttuale() == 0 {
		// zona scelta col pulsante in Tasso: il gioco è la finestra sotto il riquadro
		ov.impostaGioco(finestraInZona(z))
	}
	if paginaAttiva.Load() {
		// hai scelto una zona: traduco solo quella. La traduzione di tutta la schermata si ferma,
		// se no c'erano due traduzioni una sopra l'altra (PC Cafe Simulator, 24/11)
		paginaAttiva.Store(false)
		paginaGiro.Add(1)
		NascondiPagina()
		// e il tutto automatico non la riaccende da solo su questo gioco (ci sarebbero di nuovo due traduzioni)
		impostaPausa(exeDiFinestra(paginaGiocoA.Load()), true)
	}
	muImp.Lock()
	imp.Zona = z
	muImp.Unlock()
	ricordaProfilo()
	dimenticaFinestre() // il gioco ha appena il suo profilo: va riconosciuto subito
	salvaImp()
	muImpronte.Lock()
	ultimaImp = Impronta{}
	muImpronte.Unlock()
	emetti("aggiorna", stato())
	traduciOra(true)
}

func impostaAuto(on bool) {
	muImp.Lock()
	imp.Auto = on
	muImp.Unlock()
	salvaImp()
	if !on {
		ov.Spegni()
		dimenticaDialogo()
	}
	emetti("aggiorna", stato())
}

var (
	muImpronte   sync.Mutex
	ultimaImp    Impronta // impronta dell'ultima zona letta
	precedente   Impronta // cattura del giro prima (per aspettare che il testo smetta di scorrere)
	ultimoTesto  string
	erroreVisto  bool        // sullo schermo c'è "Non riesco a tradurre adesso."
	ultimaSub    Impronta    // sottotitoli: ultima immagine letta
	fermiSub     int         // sottotitoli: giri di fila con l'immagine ferma
	candidatoSub string      // sottotitoli: ultima lettura, in attesa di una seconda uguale
	ultimoGrezzo string      // ultima lettura dell'OCR (per le prove)
	erroreSub    time.Time   // sottotitoli: ultimo errore di traduzione (non riprovo a raffica)
	rileggi      atomic.Bool // traduzione riaccesa: il testo di adesso va rimostrato
	muCronologia sync.Mutex
	righe        []Risultato
)

// soglie di cambiamento (0-255): sotto "fermo" il testo non si muove più
const (
	sogliaCambiato = 4.0
	sogliaFermo    = 1.2
)

func cicloAutomatico() {
	defer guard("ciclo")
	for {
		time.Sleep(450 * time.Millisecond)
		controllaProfilo()
		i := leggiImp()
		if !acceso.Load() || !i.Auto || !i.Zona.Valida() || occupato.Load() || paginaAttiva.Load() || zonaInPausa.Load() {
			continue
		}
		// davanti c'è Tasso (anche un'altra copia) o il desktop: niente da tradurre, risparmio il PC
		fg, _, _ := pGetForeground.Call()
		if finestraNostra(fg) {
			continue
		}
		// davanti c'è un altro programma (non il gioco della zona): stessa regola della finestrella
		if !ov.giocoDavanti(fg) {
			continue
		}
		img, err := cattura(i.Zona)
		if err != nil {
			continue
		}
		adesso := calcolaImpronta(img)
		if i.Posizione == "sottotitoli" {
			// nei video lo sfondo si muove sempre: niente confronto delle immagini, leggo il
			// testo ogni volta e traduco solo quando cambia o sparisce. Se l'immagine è proprio
			// ferma (pausa, menu) non rileggo: niente lavoro per niente
			// (due letture della stessa immagine servono comunque: il sottotitolo si conferma così)
			if adesso.differenza(ultimaSub) < 0.3 {
				fermiSub++
			} else {
				fermiSub = 0
			}
			ultimaSub = adesso
			if fermiSub >= 2 && !rileggi.Load() {
				continue
			}
			leggiETraduci(img, adesso, false)
			continue
		}
		muImpronte.Lock()
		fermo := adesso.differenza(precedente) < sogliaFermo
		precedente = adesso
		// anche poche celle cambiate: una battuta nuova nello stesso riquadro cambia poco la media
		cambiato := adesso.cambiata(ultimaImp)
		muImpronte.Unlock()
		// Il dialogo è cambiato rispetto all'ultimo letto, e ha smesso di comparire lettera per lettera.
		if cambiato && fermo {
			leggiETraduci(img, adesso, false)
		}
	}
}

// assicuraOCR: il lettore di Windows pronto e nella lingua del gioco di adesso (se la lingua
// è cambiata lo riapro). Va chiamata con occupato preso.
func assicuraOCR() error {
	if da, _ := coppiaAttiva(); ocr != nil {
		if tag, _ := ocrPerLingua(da); tag != ocr.lingua {
			ocr.Chiudi() // la lingua del gioco è cambiata: riparto con il lettore giusto
			ocr = nil
		}
	}
	if ocr == nil {
		l, err := avviaOCR(filepath.Join(dirApp, "lavoro"))
		if err != nil {
			return err
		}
		ocr = l
		impostaOcrErr("")
	}
	return nil
}

func traduciOra(forza bool) {
	defer guard("traduci-ora")
	i := leggiImp()
	if paginaAttiva.Load() {
		// la schermata intera si sta già traducendo (anche con una zona scelta): "ritraduci" la
		// rilegge, non la spegne
		paginaRileggi.Store(true)
		return
	}
	if !i.Zona.Valida() {
		// nessuna zona scelta: traduco tutto lo schermo del gioco (quello dove sta la sua finestra)
		attivaPaginaCome(true) // a richiesta, ma solo in un gioco
		return
	}
	if fg, _, _ := pGetForeground.Call(); !ov.giocoDavanti(fg) {
		// fuori da un gioco (Tasso, browser, desktop) la zona non si legge, nemmeno a richiesta.
		// Davanti c'è Tasso (zona scelta col pulsante di Tasso): niente avviso, si traduce
		// appena torni nel gioco
		if !finestraNostra(fg) {
			badgeStato(statoBadgeNonGioco)
		}
		return
	}
	zonaInPausa.Store(false)
	img, err := cattura(i.Zona)
	if err != nil {
		emetti("info", map[string]string{"testo": err.Error()})
		return
	}
	leggiETraduci(img, calcolaImpronta(img), forza)
}

func leggiETraduci(img *image.RGBA, impronta Impronta, forza bool) {
	if !occupato.CompareAndSwap(false, true) {
		return
	}
	defer occupato.Store(false)
	muImpronte.Lock()
	ultimaImp = impronta
	muImpronte.Unlock()
	if err := assicuraOCR(); err != nil {
		e := "La lettura del testo di Windows non parte: " + err.Error()
		impostaOcrErr(e)
		emetti("info", map[string]string{"testo": e})
		return
	}
	var buf bytes.Buffer
	if err := preparaPerOCR(img, &buf); err != nil {
		return
	}
	t0 := time.Now()
	grezzo, err := ocr.Leggi(buf.Bytes())
	if err != nil {
		emetti("info", map[string]string{"testo": "Lettura del testo: " + err.Error()})
		return
	}
	// lettura dubbia (simboli strani o quasi niente): riprovo tenendo solo le scritte chiare
	// o colorate, e tengo la lettura più sensata
	// Sottotitoli: lettere chiare col bordo scuro sopra un video che si muove; la lettura "solo
	// scritte chiare" è quasi sempre la migliore (prova del 24/11), quindi la faccio sempre
	sub := leggiImp().Posizione == "sottotitoli"
	if stranezza(grezzo) > 0.02 || sub {
		var buf2 bytes.Buffer
		if preparaLuminosoPerOCR(img, &buf2) == nil {
			if g2, err2 := ocr.Leggi(buf2.Bytes()); err2 == nil && (stranezza(g2) < stranezza(grezzo) || (sub && stranezza(g2) == stranezza(grezzo))) {
				grezzo = g2
			}
		}
	}
	msOCR := time.Since(t0).Milliseconds()
	if g := ov.giocoAttuale(); g != 0 {
		apriLibreriaPer(g)
	} else if fg, _, _ := pGetForeground.Call(); fg != 0 {
		apriLibreriaPer(fg)
	}
	if sub {
		// prima tolgo le righe di rumore (lettere sparse sullo sfondo che si muove), poi pulisco:
		// pulisci unisce le righe e il rumore non si potrebbe più togliere
		grezzo = righeSottotitolo(grezzo)
	}
	pulito := pulisci(grezzo)
	if da, _ := coppiaAttiva(); da != "en" {
		pulito = pulisciFile(grezzo) // le correzioni di lettura sono per l'inglese ("Inventar" non è "Inventor")
	}
	if sub {
		pulito = righeSottotitolo(pulito)
		grezzo = righeSottotitolo(grezzo)
	}
	// righe lette male, simboli spuri, righe di soli nomi: via prima di tradurre (affidabilita_ocr.go)
	menu := sembraMenu(grezzo)
	if da, _ := coppiaAttiva(); true {
		grezzo = righeAffidabili(grezzo, da == "en", menu)
		if grezzo == "" {
			pulito = ""
		} else if p := pulisci(grezzo); da == "en" {
			pulito = p
		} else {
			pulito = pulisciFile(grezzo)
		}
	}
	ultimoGrezzo = grezzo
	if rileggi.Swap(false) {
		ultimoTesto, candidatoSub = "", ""
	}
	if pulito == "" {
		candidatoSub = ""
		// il dialogo o il sottotitolo è sparito: tolgo anche la traduzione
		if ultimoTesto != "" || erroreVisto {
			ultimoTesto, erroreVisto = "", false
			muDialogo.Lock()
			dialogoMostrato = mostratoDialogo{}
			muDialogo.Unlock()
			ov.Nascondi()
		}
		return
	}
	if pulito == ultimoTesto && !forza {
		return
	}
	if !forza && sub {
		if time.Since(erroreSub) < 5*time.Second {
			return // il traduttore ha appena dato errore: riprovo tra poco, non due volte al secondo
		}
		var ok bool
		if ok, candidatoSub = sottotitoloPronto(pulito, ultimoTesto, candidatoSub); !ok {
			return
		}
	}
	if !acceso.Load() || paginaAttiva.Load() || zonaInPausa.Load() {
		return // spenta mentre leggevo: niente "…" rimasto sullo schermo
	}
	ultimoTesto = pulito
	z := leggiImp().Zona
	ov.Mostra(z, "…", pulito, "")
	var r Risultato
	if menu {
		r = traduciZonaMenu(img, grezzo)
	} else {
		r = traduttore.Traduci(context.Background(), grezzo)
	}
	if !acceso.Load() || paginaAttiva.Load() || zonaInPausa.Load() {
		ultimoTesto = "" // tornando alla traduzione normale questo dialogo si rimostra
		if !acceso.Load() {
			ov.Nascondi() // via anche il "…" (la schermata intera invece non la tocco)
		}
		return
	}
	if r.Errore != "" {
		ultimoTesto = "" // alla prossima lettura ci riprovo (il traduttore può essere ancora in partenza)
		if sub {
			erroreSub = time.Now()
		}
		// 3.3.3: sopra il gioco non il motivo tecnico (in italiano per tutti), ma una frase tradotta;
		// il motivo resta nel diario qui sotto
		ov.Mostra(z, testoTasso("Non riesco a tradurre adesso.", "I can't translate right now."), pulito, testoTasso("Riprova tra poco.", "Try again in a moment."))
		erroreVisto = true
		emetti("info", map[string]string{"testo": "Traduzione non riuscita: " + r.Errore})
		return
	}
	erroreVisto = false
	if !traduzioneDaMostrare(r.Originale, r.Tradotto) {
		// niente di tradotto (solo nomi, voci rimaste uguali): non lo mostro come "tradotto"
		ov.Nascondi()
		dimenticaDialogo()
		return
	}
	testo := r.Tradotto
	if r.Parlante != "" {
		testo = r.Parlante + ": " + testo
	}
	auto := nomeTasto("auto") + testoTasso(" automatico: no", " automatic: off")
	if leggiImp().Auto {
		auto = testoTasso("● Automatico", "● Automatic")
	}
	// "F7 spegne" subito dopo lo stato: si deve capire come togliere il riquadro (28/11)
	statoRiga := fmt.Sprintf(testoTasso("%s   ·   %s spegne   ·   %s   ·   %.1f s   ·   %s ritraduci   ·   %s inglese", "%s   ·   %s turns off   ·   %s   ·   %.1f s   ·   %s translate again   ·   %s English"),
		auto, nomeTasto("pagina"), nomeMotore(r.Motore), float64(msOCR+r.Millisec)/1000, nomeTasto("traduci"), nomeTasto("inglese"))
	ov.Mostra(z, testo, r.Originale, statoRiga)
	muDialogo.Lock()
	dialogoMostrato = mostratoDialogo{z, r.Parlante, r.Tradotto, r.Originale, statoRiga}
	muDialogo.Unlock()
	r.Millisec += msOCR // tempo totale: lettura + traduzione
	aggiungiCronologia(r, false)
	emetti("riga", r)
}

// traduciZonaMenu: una zona con più voci (menu, impostazioni): rileggo le scritte con la loro
// posizione e traduco ognuna da sola, una riga per riga di gioco (nome e valore con " — ").
// Se la lettura con le posizioni non riesce, traduco il testo intero come prima.
func traduciZonaMenu(img *image.RGBA, grezzo string) Risultato {
	t0 := time.Now()
	var buf bytes.Buffer
	f, err := preparaPaginaPerOCR(img, &buf)
	if err != nil {
		return traduttore.Traduci(context.Background(), grezzo)
	}
	righeOCR, err := ocr.LeggiPosizioni(buf.Bytes())
	if err != nil {
		return traduttore.Traduci(context.Background(), grezzo)
	}
	blocchi := segmenti(righeOCR, f)
	da, _ := coppiaAttiva()
	tenuti := blocchi[:0]
	for i := range blocchi {
		// righe lette male o fatte solo di nomi: non si traducono e non si mostrano
		t, ok := rigaDaTradurre(blocchi[i].Testo, da == "en")
		if !ok {
			continue
		}
		blocchi[i].Testo = correggiParole(separaAttaccate(t))
		tenuti = append(tenuti, blocchi[i])
	}
	blocchi = unisciParagrafi(tenuti)
	if len(blocchi) == 0 {
		return Risultato{Originale: grezzo} // niente di affidabile da tradurre: non mostro niente
	}
	if len(blocchi) < 2 {
		return traduttore.Traduci(context.Background(), grezzo)
	}
	ctx := conLotto(context.Background())
	tradotti := make([]Risultato, len(blocchi))
	var wg sync.WaitGroup
	for i := range blocchi {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			defer guard("zona-voce")
			tradotti[i] = traduttore.TraduciScritta(ctx, blocchi[i].Testo)
		}(i)
	}
	wg.Wait()
	trad := map[string]string{}
	motore := ""
	errori := 0
	primoErrore := ""
	for _, r := range tradotti {
		if r.Errore != "" || strings.TrimSpace(r.Tradotto) == "" {
			errori++
			if primoErrore == "" {
				primoErrore = r.Errore
			}
		}
	}
	if errori == len(tradotti) {
		// nessuna voce tradotta (motore spento o occupato): lo dico, invece di mostrare l'inglese
		if primoErrore == "" {
			primoErrore = "Non riesco a tradurre adesso: riprova tra poco."
		}
		return Risultato{Originale: grezzo, Errore: primoErrore, Millisec: time.Since(t0).Milliseconds()}
	}
	for i, b := range blocchi {
		t := strings.TrimSpace(tradotti[i].Tradotto)
		if !traduzioneDaMostrare(b.Testo, t) {
			continue // rimasta uguale (nome, sigla) o non tradotta: non la mostro come tradotta
		}
		if motore == "" {
			motore = tradotti[i].Motore
		}
		trad[fmt.Sprint(b.X, ",", b.Y)] = t
	}
	var it, en []string
	for _, riga := range righeDiBlocchi(blocchi) {
		var a, b []string
		for _, x := range riga {
			if v, ok := trad[fmt.Sprint(x.X, ",", x.Y)]; ok {
				a = append(a, v)
				b = append(b, x.Testo)
			}
		}
		if len(a) == 0 {
			continue
		}
		it = append(it, strings.Join(a, " — "))
		en = append(en, strings.Join(b, " — "))
	}
	if len(it) == 0 {
		return Risultato{Originale: grezzo, Millisec: time.Since(t0).Milliseconds()}
	}
	return Risultato{Originale: strings.Join(en, "\n"), Tradotto: strings.Join(it, "\n"), Motore: motore, Millisec: time.Since(t0).Milliseconds()}
}

// ultimo dialogo mostrato nella finestrella: serve per sostituirlo quando arriva la correzione
type mostratoDialogo struct {
	z                                  Zona
	parlante, tradotto, inglese, stato string
}

var (
	muDialogo       sync.Mutex
	dialogoMostrato mostratoDialogo
)

// correzioneArrivata: l'IA ha migliorato una frase. Se è ancora sullo schermo (scritte della
// schermata o finestrella dei dialoghi) la cambio subito.
func correzioneArrivata(inglese, bozza, corretta string) {
	modCorretta(inglese, bozza, corretta)
	// la traduzione già mostrata di una scritta dello schermo resta quella per tutta la sessione
	// (fisse.go): la correzione vale per le scritte non ancora viste
	if paginaAttiva.Load() && !fissePagina.fissata(coppiaDi(traduttore), inglese) {
		sostituisciTraduzione(inglese, bozza, corretta)
	}
	if ov.staMostrandoVoce() {
		if ov.cambiaVoce(bozza, corretta) {
			return
		}
	}
	muDialogo.Lock()
	d := dialogoMostrato
	// anche la frase inglese deve essere la stessa: "Yes." e "Yeah." hanno la stessa bozza "Sì."
	// E solo se la finestrella c'è ancora: con la traduzione spenta o con tutta la schermata
	// tradotta una correzione arrivata tardi non deve far ricomparire il riquadro
	ok := d.tradotto != "" && d.tradotto == bozza && stessaFraseInglese(d.inglese, inglese) && acceso.Load() && !paginaAttiva.Load()
	if ok {
		dialogoMostrato.tradotto = corretta
	}
	muDialogo.Unlock()
	if ok {
		testo := corretta
		if d.parlante != "" {
			testo = d.parlante + ": " + corretta
		}
		if !ov.staMostrandoVoce() {
			ov.Mostra(d.z, testo, d.inglese, strings.Replace(d.stato, nomeMotore("Mozilla"), testoTasso("Traduzione veloce + IA", "Fast translation + AI"), 1))
		}
	}
}

// aggiungiCronologia: una riga nella cronologia (F8), al massimo 1000. Con unica salta la
// scritta se è già tra le ultime (le schermate e i giochi chiedono spesso le stesse scritte).
func aggiungiCronologia(r Risultato, unica bool) {
	muCronologia.Lock()
	defer muCronologia.Unlock()
	if unica {
		for i := len(righe) - 1; i >= 0 && i >= len(righe)-300; i-- {
			if righe[i].Originale == r.Originale && righe[i].Tradotto == r.Tradotto {
				return
			}
		}
	}
	righe = append(righe, r)
	if len(righe) > 1000 {
		righe = righe[len(righe)-1000:]
	}
}

func cronologia() []Risultato {
	muCronologia.Lock()
	defer muCronologia.Unlock()
	return append([]Risultato{}, righe...) // mai nil: vuota è [] per la pagina, null vuol dire "nessuna risposta"
}

// salvaCronologia scrive i dialoghi tradotti in Documenti\Tasso Traduce (solo sul PC).
func salvaCronologia() string {
	righe := cronologia()
	if len(righe) == 0 {
		return "vuota" // niente file vuoto: la pagina dice che non c'è niente da salvare
	}
	// la cartella Documenti vera (può essere spostata, per esempio in OneDrive), non %USERPROFILE%\Documents
	docs, err := windows.KnownFolderPath(windows.FOLDERID_Documents, 0)
	if err != nil || docs == "" {
		home, _ := os.UserHomeDir()
		docs = filepath.Join(home, "Documents")
	}
	dir := filepath.Join(docs, "Tasso Traduce")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ""
	}
	p := filepath.Join(dir, "dialoghi-"+time.Now().Format("2006-01-02_15-04")+".txt")
	var b strings.Builder
	for _, r := range righe {
		chi := ""
		if r.Parlante != "" {
			chi = r.Parlante + ": "
		}
		b.WriteString(chi + r.Originale + "\r\n→ " + chi + r.Tradotto + "\r\n\r\n")
	}
	if os.WriteFile(p, []byte("\uFEFF"+b.String()), 0o644) != nil {
		return ""
	}
	return p
}

func etichetteTasti(t map[string]uint32) map[string]string {
	out := map[string]string{}
	for k, v := range tastiCompleti(t) {
		out[k] = etichettaTasto(v)
	}
	return out
}

// cartellaWebView: "WebView2" = il motore usa la cartella dati della finestra di Tasso (stesso
// browser). Tasso-collaudo la cambia (collaudo_windows.go): cartella a parte per le prove.
var cartellaWebView = "WebView2"

// accendi: l'interruttore Traduzione (dalla finestra, da F7 nel gioco o spegnendo per Ufficio).
func accendi(on bool) bool {
	if on && (!avviato.Load() || InUfficio.Load()) {
		return false // Tasso Traduce non è ancora partito (Tasso aperto dall'attività pianificata), o Tasso è in Ufficio
	}
	if on {
		assicuraFinestrella()
		avviaServerModGioco()
		preparaLibrerie()
		assicuraMotore()
	}
	acceso.Store(on)
	if on {
		rileggi.Store(true) // il dialogo di adesso si rimostra anche se è lo stesso di prima
		sveglia()           // l'IA si prepara subito
		go preparaOCR()     // la lettura di Windows parte adesso: il primo F7 non aspetta PowerShell
		t := tastiCompleti(leggiImp().Tasti)
		if f := cambiaTasti(t); len(f) > 0 {
			emetti("info", map[string]string{"testo": "Già usati da un altro programma: " + nomiTasti(f, t) + ". Cambiali in Giochi → Impostazioni giochi → Tasti rapidi."})
		}
	} else {
		cambiaTasti(soloTastoAccendi()) // spento: libero i tasti, tranne quello che la riaccende dal gioco
	}
	if !on {
		_ = accendiVoci(false) // spento: niente più ascolto dell'audio
	}
	if !on { // spento: tolgo subito ogni traduzione dallo schermo
		paginaAttiva.Store(false)
		paginaGiro.Add(1)
		NascondiPagina()
		ov.Spegni()
		dimenticaDialogo()
		ovChat.Nascondi()
	}
	return on
}

// spegniPerUfficio: traduzione spenta, voci ferme e, in Ufficio, nessun tasto dei giochi (F7 compreso:
// soloTastoAccendi in Ufficio è vuoto). Se nel frattempo si è già tornati a Gaming resta F7, che la
// riaccende dal gioco. La pagina Giochi si aggiorna subito.
func spegniPerUfficio() {
	accendi(false)
	emetti("aggiorna", stato())
}

// traduttoreScelto: l'utente ha già scelto il traduttore (Beta), scaricandolo o usandolo. Finché
// non lo fa, Tasso non registra il tasto che lo accende dal gioco: niente gancio della tastiera
// dall'avvio su un PC dove il traduttore non si usa (meno sospetti per gli antivirus, 2/12).
// Il pulsante del traduttore (Tasso e isola) funziona sempre: accenderlo registra i tasti.
func traduttoreScelto() bool {
	i := leggiImp()
	return i.MozillaSi || i.IASi || i.TuttoAuto || len(i.GiochiTradotti) > 0 || mozillaPresente()
}

// tastoSeScelto: appena l'utente sceglie il traduttore (scarica, traduzione da sola, gioco
// tradotto) il tasto che lo accende dal gioco funziona subito, senza riavviare Tasso.
func tastoSeScelto() {
	if !avviato.Load() {
		return
	}
	// scelto adesso: ora servono la finestrella (tasti) e il server per i giochi tradotti dentro
	assicuraFinestrella()
	avviaServerModGioco()
	if !acceso.Load() {
		go func() { defer guard("traduce:cambiaTasti"); cambiaTasti(soloTastoAccendi()) }()
	}
}

// soloTastoAccendi: a traduzione spenta resta solo il tasto della schermata (F7): premuto nel
// gioco la accende, anche se il gioco non è stato aperto da Tasso. In Ufficio nessun tasto.
func soloTastoAccendi() map[string]uint32 {
	if InUfficio.Load() || !traduttoreScelto() {
		return map[string]uint32{}
	}
	return map[string]uint32{"pagina": tastiCompleti(leggiImp().Tasti)["pagina"]}
}

// preparaOCR: accende la lettura del testo di Windows in sottofondo (PowerShell + WinRT impiegano
// qualche secondo la prima volta). Se è già occupata da una lettura non fa niente.
func preparaOCR() {
	defer guard("prepara-ocr")
	if !occupato.CompareAndSwap(false, true) {
		return
	}
	defer occupato.Store(false)
	if err := assicuraOCR(); err != nil {
		impostaOcrErr(err.Error())
	}
}

// avvisaGiunzioneUnaVolta: l'avviso sulla cartella TassoTraduce giunzione, una volta sola per
// sempre (segno in HKCU\Software\Tasso, AvvisoTraduceGiunzione).
func avvisaGiunzioneUnaVolta() {
	defer func() { _ = recover() }()
	k, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Tasso`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	if v, _, err := k.GetIntegerValue("AvvisoTraduceGiunzione"); err == nil && v == 1 {
		return
	}
	if Ospite.Avvisa == nil {
		return
	}
	time.Sleep(20 * time.Second) // l'icona vicino all'orologio c'è già
	Ospite.Avvisa("Tasso Traduce", "La cartella dei dati di Tasso Traduce porta a un'altra cartella (collegamento o giunzione): per sicurezza Tasso non ci scrive, quindi le scelte del traduttore non vengono salvate e i modelli non si scaricano. Per salvarle, rimetti la cartella TassoTraduce normale dentro AppData\\Local.")
	_ = k.SetDWordValue("AvvisoTraduceGiunzione", 1)
}

// dimenticaDialogo: la finestrella dei dialoghi è stata spenta: una correzione dell'IA arrivata
// dopo non la deve rimettere.
func dimenticaDialogo() {
	muDialogo.Lock()
	dialogoMostrato = mostratoDialogo{}
	muDialogo.Unlock()
}
