package main

// Tasso Dock (3.3): la barra laterale semitrasparente sul bordo dello schermo.
//
// Come è fatta (vedi anche dock/ per la parte senza Windows, con i test):
//   - una finestra WebView2 sua (ui/dock.html), in un filo suo, con lo stile Barra di
//     third_party/go-webview2: sempre in primo piano, senza bordi, trasparente, non prende mai il
//     fuoco (il gioco resta attivo). Non è esclusa da foto dello schermo e registrazioni: quel segno
//     (WDA_EXCLUDEFROMCAPTURE) è quello che gli anti-cheat cercano negli overlay dei trucchi. Niente iniezione
//     nei giochi: si vede sopra i giochi in finestra o "finestra senza bordi", non nello schermo
//     intero esclusivo (limite di Windows, come il pannellino e l'overlay nuovo di Discord);
//   - due barre separate, Gaming e Ufficio, ognuna con le sue scelte (trasparenza, tema, lato,
//     schermo, strumenti): si vede quella della modalità in cui è Tasso;
//   - stati: filo sul bordo (o pallino tondo, a scelta), barra con le icone, pannello aperto.
//     Il filo si apre passandoci col mouse; Ctrl+Alt+B apre e chiude sempre. Togliendo il mouse
//     la barra rientra; aperta col tasto resta finché ripremi il tasto o clicchi fuori;
//   - con un film o un video a schermo intero sparisce del tutto; nei giochi, se scegli "Nei giochi
//     solo il tasto", resta solo il tasto.
//
// La finestra la muove e la misura Go; la pagina dice solo quanto spazio le serve (goDockMisura).

import (
	"embed"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"tasso/dock"
)

//go:embed ui/dock.html
var dockHTML string

var (
	dkUser32          = windows.NewLazySystemDLL("user32.dll")
	dkShcore          = windows.NewLazySystemDLL("shcore.dll")
	dkShell32         = windows.NewLazySystemDLL("shell32.dll")
	dkGetCursorPos    = dkUser32.NewProc("GetCursorPos")
	dkGetAsyncKey     = dkUser32.NewProc("GetAsyncKeyState")
	dkEnumMonitors    = dkUser32.NewProc("EnumDisplayMonitors")
	dkGetMonitorInfo  = dkUser32.NewProc("GetMonitorInfoW")
	dkMonitorFromWnd  = dkUser32.NewProc("MonitorFromWindow")
	dkMonitorFromPt   = dkUser32.NewProc("MonitorFromPoint")
	dkGetFg           = dkUser32.NewProc("GetForegroundWindow")
	dkGetWindowRect   = dkUser32.NewProc("GetWindowRect")
	dkGetClassName    = dkUser32.NewProc("GetClassNameW")
	dkGetWindowPid    = dkUser32.NewProc("GetWindowThreadProcessId")
	dkSetWindowPos    = dkUser32.NewProc("SetWindowPos")
	dkShowWindow      = dkUser32.NewProc("ShowWindow")
	dkShowWinAsync    = dkUser32.NewProc("ShowWindowAsync")
	dkRegisterHotKey  = dkUser32.NewProc("RegisterHotKey")
	dkUnregHotKey     = dkUser32.NewProc("UnregisterHotKey")
	dkGetMessage      = dkUser32.NewProc("GetMessageW")
	dkPostThreadMsg   = dkUser32.NewProc("PostThreadMessageW")
	dkKeybdEvent      = dkUser32.NewProc("keybd_event")
	dkGetDpiForMon    = dkShcore.NewProc("GetDpiForMonitor")
	dkQueryUserNotifS = dkShell32.NewProc("SHQueryUserNotificationState")
	dkSHAppBarMessage = dkShell32.NewProc("SHAppBarMessage")
)

// Stati della finestra del Dock.
const (
	dkNascosto = "nascosto" // niente sullo schermo (nascosto da te, film a schermo intero, solo tasto nei giochi)
	dkFilo     = "filo"     // l'isola piccola in alto al centro (il nome resta "filo" dalla prima barra)
	dkPallino  = "pallino"  // pallino tondo (prima barra: non si sceglie più)
	dkSbircia  = "avviso"   // l'isola allargata per un attimo da un messaggio o da una chiamata
	dkAperto   = "aperto"   // l'isola aperta (app al passaggio del mouse; tutto il pannello col clic)
)

// Misure in pixel CSS (poi moltiplicate per la scala dello schermo).
const (
	dkFiloLarg = 260
	dkFiloAlt  = 56
	dkPallDim  = 60
)

// dkMisureBase: quanto è grande la finestra in ogni stato finché la pagina non l'ha misurata.
var dkMisureBase = map[string][2]float64{dkFilo: {dkFiloLarg, dkFiloAlt}, dkSbircia: {480, 76}, dkAperto: {640, 180}}

type dockStatoT struct {
	mu          sync.Mutex
	wv          webview2.WebView
	hwnd        uintptr
	stato       string                // uno degli stati qui sopra
	fisso       bool                  // aperto col tasto: resta aperto finché ripremi il tasto o clicchi fuori
	mis         map[string][2]float64 // spazio chiesto dalla pagina per ogni stato (pixel CSS)
	sopraDa     time.Time             // da quando il mouse è sopra l'isola piccola
	asciuga     bool                  // chiusa col mouse ancora sopra (Esc, Ctrl+Alt+B): non si riapre finché il mouse non esce
	avvisoN     int                   // conta gli "avviso": il timer chiude solo l'ultimo
	cosaSbircia string                // cosa mostra l'isola allargata: "avviso" o "musica"
	prioSbircia int                   // quanto conta quello che mostra (vedi dockAllarga)
	rett        dock.Rett             // dove è adesso la finestra
	monitor     uintptr               // lo schermo dove sta
	monTutto    dock.Rett             // com'era quello schermo (intero, senza barra, scala) quando
	monLavoro   dock.Rett             // l'isola è stata messa: se cambia (risoluzione, DPI, schermi)
	monScala    float64               // dockGuardaDavanti la rimette a posto
	monGioco    bool                  // messa sopra un gioco (tutto lo schermo) o sul desktop (senza la barra)
	motivo      string                // perché è nascosta in automatico ("" = non lo è): per le Impostazioni
	errore      string                // perché la finestra non è partita ("" = partita)
	fuoriDa     time.Time             // da quando il mouse è fuori dalla barra aperta
	trascina    atomic.Bool           // il pallino si sta trascinando
	pronta      bool                  // la pagina ha detto "pronta"
	ufficio     bool                  // si vede la barra Ufficio (altrimenti Gaming)
	giocoDav    bool                  // un gioco è davanti, sullo schermo del Dock
	filmDav     bool                  // un video o un programma a schermo intero è davanti
	tastoOK     bool                  // Ctrl+Alt+B registrato
	tastoNoto   bool                  // si è già provato a registrarlo (prima tastoOK non vuol dire niente)
	tastoFilo   uint32                // il filo del tasto (per fermarlo)
	postoVisto  string                // l'ultimo posto dell'isola (su, sx, giu-dx…) visto da dockVai
	postoFino   time.Time             // posto appena cambiato: fino a quest'ora la finestra cambia misura subito
}

var dk = &dockStatoT{stato: dkNascosto}

// dockImp: le impostazioni del Dock, con i valori di base se non ci sono ancora.
// P72 (A7-11): dockImp si chiama 10-20 volte al secondo dai cicli dell'isola. L'ultima Impostazioni
// normalizzata resta in memoria e si rifà solo quando settings.Dock cambia: chi la cambia mette
// sempre un puntatore nuovo (dockSalvaEsito, lettura di settings.json), mai lo stesso modificato.
// Chi riceve il risultato non deve modificarne mappe e liste (si leggono soltanto).
var dkImpCache struct {
	ok bool
	da *dock.Impostazioni
	im dock.Impostazioni
}

func dockImp() dock.Impostazioni {
	setMu.Lock()
	defer setMu.Unlock()
	if dkImpCache.ok && dkImpCache.da == settings.Dock {
		return dkImpCache.im
	}
	var im dock.Impostazioni
	if settings.Dock == nil {
		im = dock.Normalizza(dock.Impostazioni{}, true)
	} else {
		im = dock.Normalizza(*settings.Dock, false)
	}
	dkImpCache.ok, dkImpCache.da, dkImpCache.im = true, settings.Dock, im
	return im
}

// dockSalva cambia le impostazioni del Dock e le salva.
// ATTENZIONE: f gira dentro updateSettings, con setMu già preso (sync.Mutex, non rientrante):
// f non deve chiamare officeMode, dockImp, getSettings né altro che prenda setMu, o Tasso si blocca.
// Ciò che serve va letto prima di chiamare dockSalva.
func dockSalva(f func(im *dock.Impostazioni)) dock.Impostazioni {
	out, _ := dockSalvaEsito(f)
	return out
}

// dockSalvaEsito: come dockSalva, e dice se settings.json si è scritto davvero (fin331-15: con il
// disco pieno le scelte dell'isola non devono sembrare salvate).
func dockSalvaEsito(f func(im *dock.Impostazioni)) (dock.Impostazioni, bool) {
	var out dock.Impostazioni
	ok := updateSettings(func(s *Settings) {
		var im dock.Impostazioni
		if s.Dock == nil {
			im = dock.Normalizza(dock.Impostazioni{}, true)
		} else {
			im = dock.Normalizza(*s.Dock, false)
		}
		f(&im)
		im = dock.Normalizza(im, false)
		s.Dock = &im
		out = im
	})
	return out, ok
}

// dockSalvaAvvisa (correzioni-5, island-A ⚪): come dockSalva, per le scelte fatte senza la pagina (menu
// dell'icona, Ctrl+Alt+B, trascinamento): col disco pieno lo dice vicino all'orologio (in memoria la scelta vale
// lo stesso, ma dopo un riavvio tornerebbe com'era).
func dockSalvaAvvisa(f func(im *dock.Impostazioni)) dock.Impostazioni {
	im, ok := dockSalvaEsito(f)
	if !ok {
		trayAvviso("Tasso Island", msgSalvaImpossibile, false)
	}
	return im
}

// dockBarra: la barra in uso adesso (quella della modalità di Tasso).
func dockBarra(im dock.Impostazioni) (dock.Barra, bool) {
	if officeMode() {
		return im.Ufficio, true
	}
	return im.Gaming, false
}

// startDock: fa partire Tasso Dock poco dopo la finestra di Tasso (non rallenta l'apertura).
// dockAvviato: l'isola parte una volta sola (all'avvio, o quando una pulizia programmata diventa
// un Tasso normale perché l'hai aperto tu).
var dockAvviato atomic.Bool

func startDock() {
	if scheduledRun.Load() {
		return // pulizia programmata: niente barra
	}
	if !dockAvviato.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer guard("dock:avvio")
		time.Sleep(2 * time.Second)
		go func() { defer guard("dock:tasto-loop"); dockTastoLoop() }()
		dockFinestraLoop()
	}()
	go func() {
		defer guard("dock:controllo")
		time.Sleep(3 * time.Second)
		dockControlloLoop()
	}()
	go func() {
		defer guard("dock_finestra.go:funzioni") // giro 2 (N-03): ogni goroutine con guard
		time.Sleep(4 * time.Second)
		dockFunzioniLoop()
	}()
	startMirino()
}

// dockFinestraLoop: il filo della finestra del Dock (WebView2 vuole un filo suo con i messaggi).
// Se WebView2 cade la finestra si rifà, al massimo 3 volte di fila (una finestra rimasta viva più
// di 5 minuti azzera il conto). Se si arrende, le Impostazioni di Tasso lo dicono (dk.errore).
func dockFinestraLoop() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// WebView2 vuole COM "a filo singolo" sul filo che crea la finestra. go-webview2 lo prepara
	// solo sul filo principale (init in pkg/edge): senza questo l'ambiente non si crea
	// (0x800401F0, CO_E_NOTINITIALIZED).
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err == nil {
		defer windows.CoUninitialize()
	} else {
		scriviAvvio("Tasso Dock: CoInitializeEx: " + err.Error())
	}
	for tentativi := 0; tentativi < 3; tentativi++ {
		if dockChiusura.Load() {
			return
		}
		w := webview2.NewWithOptions(webview2.WebViewOptions{
			DataPath:      filepath.Join(appDir, "WebView2"),
			AutoFocus:     false,
			ScadenzaAvvio: 60 * time.Second,
			WindowOptions: webview2.WindowOptions{Title: "Tasso Island", Width: dkFiloLarg, Height: dkFiloAlt, Barra: true},
		})
		if w == nil {
			e := webview2.UltimoErrore()
			scriviAvvio("Tasso Dock non partito: " + e)
			if e == "" {
				e = "WebView2"
			}
			dk.mu.Lock()
			dk.errore = e // solo il codice: la pagina delle Impostazioni ci mette intorno la frase tradotta
			dk.mu.Unlock()
			time.Sleep(20 * time.Second)
			continue
		}
		h := uintptr(w.Window())
		dkShowWindow.Call(h, 0) // SW_HIDE: si mostra quando la pagina è pronta
		dkVetroVisto.Store("")
		dockVetroEsito(webview2.ErroreBarra(w)) // P95: se la trasparenza non è riuscita, avvio.txt lo dice
		dk.mu.Lock()
		dk.wv, dk.hwnd, dk.errore, dk.pronta, dk.stato = w, h, "", false, dkNascosto
		dk.mu.Unlock()
		dkInitLingua.Store(0) // finestra nuova: un solo Init, quello qui sotto
		dockBind(w)
		ricariche, primaRicarica := 0, time.Time{}
		var gpuInAttesa atomic.Bool // V1 (3.3.3): per questa finestra c'è già un rifacimento in programma
		webview2.SuProcessoCaduto(w, func(tipo uint32) {
			defer guard("dock:processo-caduto") // V1 (3.3.3): callback di WebView2, nessun altro recover la protegge
			// Officina SW-03: si scrive anche se Windows si sta spegnendo, per distinguere le cadute di
			// notte (Windows Update che riavvia il PC) dalle cadute vere.
			fine := ""
			if spegnimentoInCorso() {
				fine = ", Windows si sta spegnendo"
			}
			scriviAvvio(fmt.Sprintf("Tasso Dock: processo di WebView2 caduto (%d%s)", tipo, fine))
			switch tipo {
			case 1, 2: // pagina caduta o bloccata: la ricarico
				// assemblaggio 3.3.2 (Caccia ⚪-5): al massimo 5 ricariche in 10 minuti; se la pagina cade
				// ancora la finestra si rifà da capo (il ciclo qui sotto, con il suo limite di tentativi).
				if time.Since(primaRicarica) > 10*time.Minute {
					ricariche, primaRicarica = 0, time.Now()
				}
				if ricariche++; ricariche > 5 {
					w.Destroy()
					return
				}
				w.SetHtml(dockPagina())
			case 0: // browser caduto: la finestra non si usa più, il ciclo la rifà
				w.Destroy()
			case 6: // P95: processo GRAFICO caduto. Sul PC vero dopo questa caduta l'isola restava con il
				// rettangolo nero (trasparenza persa) fino al riavvio di Tasso. Subito vetro e fondo
				// trasparente di nuovo; poi la finestra dell'isola si rifà da capo (al massimo una volta
				// ogni 10 minuti, e non conta come caduta: l'isola non si arrende per questo).
				dockVetroEsito(webview2.VetroBarra(w))
				// rifai: la finestra si rifà tra "dopo" (se è ancora questa e Tasso non si chiude)
				rifai := func(dopo time.Duration) {
					time.AfterFunc(dopo, func() {
						defer guard("dock:rifai-gpu")
						defer gpuInAttesa.Store(false)
						dk.mu.Lock()
						ancoraLei := dk.wv == w
						dk.mu.Unlock()
						if !ancoraLei || dockChiusura.Load() {
							return // nel frattempo la finestra è già stata rifatta (o Tasso si chiude)
						}
						dkGpuRifatta.Store(time.Now().UnixNano())
						scriviAvvio("Tasso Dock: processo grafico caduto, rifaccio la finestra dell'isola (trasparenza)")
						dkRifaiPerGPU.Store(true)
						w.Destroy() // solo un messaggio alla finestra: si può da qualsiasi filo
					})
				}
				ultima := dkGpuRifatta.Load()
				if gpuInAttesa.CompareAndSwap(false, true) {
					if ultima == 0 || time.Since(time.Unix(0, ultima)) > 10*time.Minute {
						dkGpuRifatta.Store(time.Now().UnixNano())
						rifai(2 * time.Second) // il tempo che il processo grafico riparta
					} else {
						// V1 (3.3.3): seconda caduta entro 10 minuti: prima si rimetteva solo il vetro (che
						// da solo non basta) e il rettangolo nero restava. Ora la finestra si rifà appena
						// passano i 10 minuti dall'ultima volta.
						rifai(time.Until(time.Unix(0, ultima).Add(10*time.Minute)) + 2*time.Second)
					}
				}
			}
			// gli altri (utility, frame…): WebView2 si riprende da solo, come in Tasso Traduce
		})
		b, _ := json.Marshal(dockBoot())
		w.Init("window.__DOCK_BOOT__ = " + string(b) + "; window.__TASSO_I18N__ = " + uiDictJSON() + ";")
		w.SetHtml(dockPagina())
		inizio := time.Now()
		w.Run()
		// la finestra è morta: la tastiera non è più sua, torna alla finestra di prima
		if dkTastieraSi {
			dkTastieraSi = false
			if p := dkTastieraPrima; p != 0 {
				if ok, _, _ := dkIsWindow.Call(p); ok != 0 {
					dkSetFg.Call(p)
				}
			}
		}
		dkTastieraPrima = 0
		if time.Since(inizio) > 5*time.Minute {
			tentativi = -1 // è rimasta viva a lungo: una caduta ogni tanto non la spegne per sempre
		}
		perLingua := dkRifaiPerLingua.Swap(false)
		if dkRifaiPerGPU.Swap(false) && !perLingua {
			perLingua = true // P95: rifatta apposta dopo la caduta del processo grafico: non è una caduta
		}
		if perLingua {
			tentativi-- // chiusa apposta per il cambio di lingua (Caccia ⚪-6): non è una caduta
		}
		dk.mu.Lock()
		dk.wv, dk.hwnd, dk.pronta, dk.stato = nil, 0, false, dkNascosto
		chiusura := dockChiusura.Load()
		dk.mu.Unlock()
		dockFpsFerma()
		if chiusura {
			return
		}
		if !perLingua {
			time.Sleep(3 * time.Second)
		}
	}
	// mi arrendo: le Impostazioni lo dicono. Il gioco aperto lo segue sempre dockControlloLoop
	// (dockAggiornaGioco gira anche senza finestra), così le ore di gioco restano vere.
	scriviAvvio("Tasso Dock: WebView2 caduto troppe volte, la finestra non si rifà")
	motivoCaduta := trGo("WebView2 si è chiuso troppe volte") // 3.3.4: tradotto prima (trGo prende setMu: mai con dk.mu in mano)
	dk.mu.Lock()
	if dk.errore == "" {
		dk.errore = motivoCaduta
	}
	dk.mu.Unlock()
	emitRaw("onDock", dockInfo())
}

// dockChiusura: Tasso si sta chiudendo (la finestra del Dock non si rifà).
var dockChiusura atomic.Bool

// stopDock chiude il Dock (alla chiusura di Tasso): finestra, tasto, FPS e avvisi.
func stopDock() {
	dockChiusura.Store(true)
	// il gioco degli FPS lo prendo prima di chiudere la finestra: chiudendosi lei ferma il lettore
	fpsPid := dockFpsFerma()
	dk.mu.Lock()
	w, t := dk.wv, dk.tastoFilo
	dk.mu.Unlock()
	if w != nil {
		w.Destroy()
	}
	if t != 0 {
		dkPostThreadMsg.Call(uintptr(t), 0x0012, 0, 0) // WM_QUIT al filo del tasto
	}
	dockSalvaOreAdesso()
	// alla chiusura di Tasso il processo esce subito: la sessione degli FPS (ETW) la chiudo qui,
	// aspettando al massimo 5 s, se no resterebbe accesa in Windows
	if fpsPid != 0 {
		chiudiSessioneDockEntro(fpsPid, 5*time.Second)
	}
	dockMusicaFerma()
	dockAvvisiFerma()
}

// dockSalvaOreAdesso: il pezzo di ore di gioco non ancora salvato (si salva ogni 5 minuti), alla
// chiusura di Tasso e allo spegnimento di Windows. oreMu e poi fz.mu, come in dockFzPartita.
func dockSalvaOreAdesso() {
	oreMu.Lock()
	fz.mu.Lock()
	var nome string
	var da, a int64
	if p := fz.partita; p != nil && time.Now().Unix() > p.salvato {
		nome, da, a = p.Nome, p.salvato, time.Now().Unix()
		p.salvato = a
	}
	fz.mu.Unlock()
	if nome != "" {
		oreAggiungiSenzaLucchetto(nome, time.Unix(da, 0), time.Unix(a, 0))
	}
	oreMu.Unlock()
}

// dockBoot: i dati che la pagina del Dock legge all'apertura.
func dockBoot() map[string]interface{} {
	im := dockImp()
	// anche l'isola riceve il numero dello schermo di ADESSO (cercato per nome), come la pagina
	// Tasso Island: rimanda la barra intera a ogni cambio (colore, pannelli…) e con il numero
	// vecchio, dopo il cambio dello schermo principale, l'isola salterebbe su un altro schermo.
	// dkSchermi prende solo dkEnumMu (mai setMu): niente stallo.
	sc := dkSchermi()
	nomiSc := make([]string, len(sc))
	for i, s := range sc {
		nomiSc[i] = s.nome
	}
	dock.SchermoAdesso(&im.Gaming, nomiSc)
	dock.SchermoAdesso(&im.Ufficio, nomiSc)
	setMu.Lock()
	tema, temaU, tvGiorno := settings.Theme, settings.ThemeOffice, settings.TvGiorno
	setMu.Unlock()
	return map[string]interface{}{
		"tvGiorno":     tvGiorno,       // 3.3.2: giorno dell'ultimo "Buongiorno" (era nel localStorage)
		"ventoleViste": ventoleViste(), // 3.3.4: le ventole già viste girare (erano nel localStorage)
		"imp":          im,
		"ufficio":      officeMode(),
		"temaTasso":    tema, "temaUfficio": temaU,
		"lang":     curLang(),
		"app":      dock.Apps,
		"versione": appVersion,
		"icone":    dockIcone(),
		"mieApp":   dockMieApp(im),
		// le app di Tasso installate (Zip, PDF, Cattura…): nell'isola compaiono solo queste
		"eco": map[string]bool{"zip": ecoHa("zip"), "pdf": ecoHa("pdf"), "studio": ecoHa("studio")},
		// "gioco"/"ufficio": l'installatore ha messo una sola modalità, l'altra non si mostra
		"modoFisso": modalitaFissa(),
	}
}

//go:embed ui/icone-dock/gaming.svg ui/icone-dock/ufficio.svg ui/icone-dock/zip.svg ui/icone-dock/pdf.svg ui/icone-dock/studio.svg
var dockIconeFS embed.FS

// dockIcone: le icone delle app di Tasso (Gaming e Ufficio col tema in uso), come disegni SVG.
// 3.3.1: se l'isola ha uno stile suo (Oro, Argento, Neon RGB, Carbonio…) il logo segue quello stile,
// non il tema di Tasso. Per uno stile senza cartella (Nero) resta l'icona di base.
// dockImp prende setMu: va chiamata PRIMA di setMu.Lock (sync.Mutex non rientrante).
func dockIcone() map[string]string {
	out := map[string]string{}
	im := dockImp()
	setMu.Lock()
	t, tu := settings.Theme, settings.ThemeOffice
	setMu.Unlock()
	if im.Gaming.Tema != "" {
		t = im.Gaming.Tema
	}
	if im.Ufficio.Tema != "" {
		tu = im.Ufficio.Tema
	}
	leggi := func(percorsi ...string) string {
		for _, p := range percorsi {
			if strings.HasPrefix(p, "assets/") {
				if b, err := temiFS.ReadFile(p); err == nil {
					return string(b)
				}
			} else if b, err := dockIconeFS.ReadFile(p); err == nil {
				return string(b)
			}
		}
		return ""
	}
	out["gaming"] = leggi("assets/temi/"+t+"/tasso-gaming.svg", "ui/icone-dock/gaming.svg")
	out["ufficio"] = leggi("assets/temi/"+tu+"/tasso-ufficio.svg", "ui/icone-dock/ufficio.svg")
	for _, n := range []string{"zip", "pdf", "studio"} {
		out[n] = leggi("ui/icone-dock/" + n + ".svg")
	}
	return out
}

// dockEval esegue del codice nella pagina del Dock (se c'è).
func dockEval(js string) {
	dk.mu.Lock()
	w, ok := dk.wv, dk.pronta
	dk.mu.Unlock()
	if w == nil || !ok {
		return
	}
	w.Dispatch(func() { w.Eval(js) })
}

// dockManda chiama window.dock.<nome>(dati) nella pagina del Dock.
func dockManda(nome string, dati interface{}) {
	b, err := json.Marshal(dati)
	if err != nil {
		return
	}
	dockEval("window.dock && window.dock." + nome + " && window.dock." + nome + "(" + string(b) + ");")
}

// ------------------------------------------------------------------ schermi

type dkSchermo struct {
	h      uintptr
	tutto  dock.Rett // lo schermo intero
	lavoro dock.Rett // senza la barra delle applicazioni
	princ  bool
	scala  float64
	nome   string // \\.\DISPLAYn: resta lo stesso anche se cambia lo schermo principale o l'ordine
}

// dkMonInfo: MONITORINFOEXW (con il nome del dispositivo)
type dkMonInfo struct {
	cbSize  uint32
	monitor dock.Rett
	work    dock.Rett
	flags   uint32
	device  [32]uint16
}

var (
	dkEnumMu  sync.Mutex
	dkEnumOut []dkSchermo
	dkEnumCb  = windows.NewCallback(func(h, hdc, r, lp uintptr) uintptr {
		if s, ok := dkInfoSchermo(h); ok {
			dkEnumOut = append(dkEnumOut, s)
		}
		return 1
	})
)

func dkInfoSchermo(h uintptr) (dkSchermo, bool) {
	mi := dkMonInfo{cbSize: uint32(unsafe.Sizeof(dkMonInfo{}))}
	if r, _, _ := dkGetMonitorInfo.Call(h, uintptr(unsafe.Pointer(&mi))); r == 0 {
		return dkSchermo{}, false
	}
	s := dkSchermo{h: h, tutto: mi.monitor, lavoro: mi.work, princ: mi.flags&1 != 0, scala: 1, nome: windows.UTF16ToString(mi.device[:])}
	var dx, dy uint32
	if dkGetDpiForMon.Find() == nil {
		if r, _, _ := dkGetDpiForMon.Call(h, 0, uintptr(unsafe.Pointer(&dx)), uintptr(unsafe.Pointer(&dy))); r == 0 && dx > 0 {
			s.scala = float64(dx) / 96
		}
	}
	return s, true
}

// dkAppBarData: APPBARDATA per SHAppBarMessage.
type dkAppBarData struct {
	cbSize           uint32
	hWnd             uintptr
	uCallbackMessage uint32
	uEdge            uint32
	rc               dock.Rett
	lParam           uintptr
}

// dkLiberaBarraNascosta (fix331-schermi, fin331-14 punto 4): con la barra delle applicazioni
// "nascosta automaticamente" l'area di lavoro è tutto lo schermo, e l'isola toccherebbe proprio il
// bordo dove Windows aspetta il mouse per far uscire la barra. Per ogni bordo di quello schermo
// dove c'è una barra nascosta lascia libera una striscia di qualche pixel (scalata).
func dkLiberaBarraNascosta(s dkSchermo, area dock.Rett) dock.Rett {
	if dkSHAppBarMessage.Find() != nil {
		return area
	}
	px := int32(math.Round(2 * math.Max(1, s.scala)))
	for bordo := uint32(0); bordo < 4; bordo++ { // ABE_LEFT, ABE_TOP, ABE_RIGHT, ABE_BOTTOM
		d := dkAppBarData{cbSize: uint32(unsafe.Sizeof(dkAppBarData{})), uEdge: bordo, rc: s.tutto}
		// ABM_GETAUTOHIDEBAREX (0x0b): la barra nascosta su quel bordo di quello schermo (0 = nessuna)
		if hb, _, _ := dkSHAppBarMessage.Call(0x0b, uintptr(unsafe.Pointer(&d))); hb == 0 {
			continue
		}
		switch bordo {
		case 0:
			if area.L < s.tutto.L+px {
				area.L = s.tutto.L + px
			}
		case 1:
			if area.T < s.tutto.T+px {
				area.T = s.tutto.T + px
			}
		case 2:
			if area.R > s.tutto.R-px {
				area.R = s.tutto.R - px
			}
		case 3:
			if area.B > s.tutto.B-px {
				area.B = s.tutto.B - px
			}
		}
	}
	return area
}

// dkSchermi: gli schermi nell'ordine di Windows (il principale per primo).
func dkSchermi() []dkSchermo {
	dkEnumMu.Lock()
	defer dkEnumMu.Unlock()
	dkEnumOut = nil
	dkEnumMonitors.Call(0, 0, dkEnumCb, 0)
	out := dkEnumOut
	dkEnumOut = nil
	// il principale per primo, gli altri da sinistra a destra; a parità, dall'alto in basso e poi per
	// nome (uno sopra l'altro: l'ordine non dipende da come Windows li elenca)
	ordinaSchermi(out)
	return out
}

// ordinaSchermi: principale, poi sinistra → destra, alto → basso, nome.
func ordinaSchermi(out []dkSchermo) {
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.princ != b.princ {
			return a.princ
		}
		if a.tutto.L != b.tutto.L {
			return a.tutto.L < b.tutto.L
		}
		if a.tutto.T != b.tutto.T {
			return a.tutto.T < b.tutto.T
		}
		return a.nome < b.nome
	})
}

// dkSchermoScelto: lo schermo scelto nelle impostazioni. Prima per nome (\\.\DISPLAYn): se cambia
// lo schermo principale o se ne stacchi uno, l'isola resta su quello giusto; se quello schermo non
// c'è più, il principale. Senza nome (scelta fatta con una versione vecchia) il numero d'ordine.
func dkSchermoScelto(n int, nome string) (dkSchermo, bool) {
	sc := dkSchermi()
	if len(sc) == 0 {
		return dkSchermo{}, false
	}
	return schermoSceltoOra(sc, n, nome), true
}

// 3.3.2: "Apri le facce del Tasso" (pagina Tasso Island) apre l'isola sullo schermo dove sta la
// finestra di Tasso, solo per quella volta: quando l'isola si chiude torna sullo schermo scelto.
var (
	dkSchermoTempMu sync.Mutex
	dkSchermoTemp   string // \\.\DISPLAYn dello schermo della finestra di Tasso, "" = quello scelto
)

func dkSchermoTempMetti(nome string) {
	dkSchermoTempMu.Lock()
	dkSchermoTemp = nome
	dkSchermoTempMu.Unlock()
}

// dkSchermoDiTasso: il nome dello schermo dove sta la finestra di Tasso ("" se non si sa).
func dkSchermoDiTasso() string {
	if wv == nil {
		return ""
	}
	h, _, _ := dkMonitorFromWnd.Call(uintptr(wv.Window()), 2) // MONITOR_DEFAULTTONEAREST
	if h == 0 {
		return ""
	}
	if s, ok := dkInfoSchermo(h); ok {
		return s.nome
	}
	return ""
}

// schermoSceltoOra: lo schermo scelto, o per questa volta quello della finestra di Tasso (vedi sopra).
func schermoSceltoOra(sc []dkSchermo, n int, nome string) dkSchermo {
	dkSchermoTempMu.Lock()
	t := dkSchermoTemp
	dkSchermoTempMu.Unlock()
	if t != "" {
		for _, s := range sc {
			if strings.EqualFold(s.nome, t) {
				return s
			}
		}
	}
	return schermoScelto(sc, n, nome)
}

func schermoScelto(sc []dkSchermo, n int, nome string) dkSchermo {
	if nome != "" {
		for _, s := range sc {
			if strings.EqualFold(s.nome, nome) {
				return s
			}
		}
		return sc[0]
	}
	if n > 0 && n < len(sc) {
		return sc[n]
	}
	return sc[0]
}

// ------------------------------------------------------------------ cosa c'è davanti

func dkClasse(h uintptr) string {
	var b [64]uint16
	n, _, _ := dkGetClassName.Call(h, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	return windows.UTF16ToString(b[:n])
}

func dkPid(h uintptr) uint32 {
	var pid uint32
	dkGetWindowPid.Call(h, uintptr(unsafe.Pointer(&pid)))
	return pid
}

// dkSchermoInteroDavanti: la finestra davanti copre tutto lo schermo s (film, gioco senza bordi,
// presentazione). Il desktop, la barra delle applicazioni e le finestre di Tasso non contano.
var (
	dkIsZoomed      = user32.NewProc("IsZoomed")
	dkGetWindowLong = user32.NewProc("GetWindowLongPtrW")
)

func dkSchermoInteroDavanti(s dkSchermo) (bool, uintptr) {
	fg, _, _ := dkGetFg.Call()
	if fg == 0 {
		return false, 0
	}
	switch dkClasse(fg) {
	case "Progman", "WorkerW", "Shell_TrayWnd", "Shell_SecondaryTrayWnd", "webview-tasso-dock":
		return false, fg
	}
	if dkPid(fg) == uint32(os.Getpid()) {
		return false, fg
	}
	// una finestra normale ingrandita (con la barra del titolo) non è un film a schermo intero,
	// anche quando copre tutto perché la barra delle applicazioni è nascosta
	if z, _, _ := dkIsZoomed.Call(fg); z != 0 {
		if st, _, _ := dkGetWindowLong.Call(fg, ^uintptr(15)); st&0x00C00000 == 0x00C00000 { // GWL_STYLE, WS_CAPTION
			return false, fg
		}
	}
	var r dock.Rett
	if ok, _, _ := dkGetWindowRect.Call(fg, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return false, fg
	}
	t := s.tutto
	return r.L <= t.L && r.T <= t.T && r.R >= t.R && r.B >= t.B, fg
}

// dkGiocoCopreSchermo: una finestra visibile del gioco (pid) copre tutto lo schermo s, anche se il
// fuoco è su un altro schermo. Una sola callback per tutto il programma (NewCallback ha un limite).
var (
	dkCopreMu  sync.Mutex
	dkCoprePid uint32
	dkCopreS   dock.Rett
	dkCopreSi  bool
	dkCopreCb  = windows.NewCallback(func(h, _ uintptr) uintptr {
		if dkPid(h) != dkCoprePid {
			return 1
		}
		if v, _, _ := dkIsVisible.Call(h); v == 0 {
			return 1
		}
		if ic, _, _ := dkIsIconic.Call(h); ic != 0 {
			return 1
		}
		var r dock.Rett
		if ok, _, _ := dkGetWindowRect.Call(h, uintptr(unsafe.Pointer(&r))); ok == 0 {
			return 1
		}
		t := dkCopreS
		if t.R > t.L && t.B > t.T && r.L <= t.L && r.T <= t.T && r.R >= t.R && r.B >= t.B {
			dkCopreSi = true
			return 0 // trovata: basta così
		}
		return 1
	})
	dkIsIconic = user32.NewProc("IsIconic")
)

func dkGiocoCopreSchermo(pid uint32, s dkSchermo) bool {
	dkCopreMu.Lock()
	defer dkCopreMu.Unlock()
	dkCoprePid, dkCopreS, dkCopreSi = pid, s.tutto, false
	dkEnumWindows.Call(dkCopreCb, 0)
	return dkCopreSi
}

// dkFilmFin: la finestra del film (o video) a schermo intero vista davanti l'ultima volta. Solo dal filo
// di dockControlloLoop.
var dkFilmFin uintptr

// dkFilmAncora (3.3.5): il film h copre ancora lo schermo s e quella davanti (fg) sta su un altro schermo.
func dkFilmAncora(h, fg uintptr, s dkSchermo) bool {
	if fg == 0 || fg == h {
		return false
	}
	if m, _, _ := dkMonitorFromWnd.Call(fg, 2); m == s.h { // MONITOR_DEFAULTTONEAREST: davanti c'è altro, qui
		return false
	}
	if v, _, _ := dkIsVisible.Call(h); v == 0 {
		return false
	}
	if ic, _, _ := dkIsIconic.Call(h); ic != 0 {
		return false
	}
	var r dock.Rett
	if ok, _, _ := dkGetWindowRect.Call(h, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return false
	}
	t := s.tutto
	return r.L <= t.L && r.T <= t.T && r.R >= t.R && r.B >= t.B
}

// dkStatoNotifiche: SHQueryUserNotificationState (3 = gioco Direct3D a schermo intero esclusivo,
// 4 = presentazione). 0 se non si sa.
func dkStatoNotifiche() int {
	var st int32
	if dkQueryUserNotifS.Find() != nil {
		return 0
	}
	if r, _, _ := dkQueryUserNotifS.Call(uintptr(unsafe.Pointer(&st))); r != 0 {
		return 0
	}
	return int(st)
}

// ------------------------------------------------------------------ controllo (mouse, film, giochi)

var (
	dkGiocoNome   atomic.Value // string: il gioco aperto (per il titolo del pannello)
	dkGiocoDa     atomic.Int64 // ora unix in cui il Dock ha visto il gioco la prima volta
	dkUltimoGioco time.Time
)

// dockControlloLoop: ogni 50 ms (con il mouse vicino) guarda il mouse (filo e barra aperta), ogni secondo cosa c'è
// davanti (film, giochi) e ogni 5 secondi se c'è un gioco aperto. Con la barra chiusa costa
// pochissimo: GetCursorPos e qualche confronto.
func dockControlloLoop() {
	var st dkCtrlStato
	for !dockChiusura.Load() {
		time.Sleep(dockPausaControllo()) // P72: svelto solo quando serve
		// V1 (3.3.3): ogni giro ha il suo guard (come liveGiro): un panic in un giro non ferma più per
		// sempre l'isola (mouse, giochi, dati). Dopo un panic aspetto 2 s, per non riempire crash.txt.
		if !dockControlloGiro(&st) {
			time.Sleep(2 * time.Second)
		}
	}
}

// dkCtrlStato: quello che dockControlloLoop ricorda da un giro all'altro.
type dkCtrlStato struct {
	ultimoDavanti, ultimoDati time.Time
	datiInCorso               atomic.Bool // un solo filo dei dati alla volta: se un disco lento lo ferma, non se ne accumulano altri
}

// dockControlloGiro: un giro di dockControlloLoop; false se è andato in panic (guard lo registra).
func dockControlloGiro(st *dkCtrlStato) (ok bool) {
	defer guard("dock:controllo-giro")
	// il gioco aperto si cerca anche senza la finestra dell'isola: ore di gioco e FPS lo usano
	dockAggiornaGioco()
	dk.mu.Lock()
	h, pronta := dk.hwnd, dk.pronta
	dk.mu.Unlock()
	if h == 0 || !pronta {
		return true
	}
	ora := time.Now()
	if ora.Sub(st.ultimoDavanti) >= time.Second {
		st.ultimoDavanti = ora
		dockGuardaDavanti()
		// L'isola non si riduce mai a icona: con Win+M ("riduci tutto") o con un programma che
		// riduce le finestre degli altri, Windows la lasciava come una barretta bianca con scritto
		// "Tasso Island" (Sergio 5/12). La rimetto com'era, senza rubare il fuoco (SW_SHOWNOACTIVATE),
		// in modo asincrono: il filo dell'isola, se è occupato, non ferma questo giro.
		dk.mu.Lock()
		daNascondere := dk.stato == dkNascosto
		dk.mu.Unlock()
		if ic, _, _ := dkIsIconic.Call(h); ic != 0 && !daNascondere {
			dkShowWinAsync.Call(h, 4)
		}
	}
	dockGuardaMouse()
	dk.mu.Lock()
	aperto, nascosto := dk.stato == dkAperto, dk.stato == dkNascosto
	dk.mu.Unlock()
	// dati per la pagina: ogni secondo da aperta, ogni 3 secondi da chiusa (avvisi sul filo e sul
	// pallino), mai da nascosta (nessuno li vede: dockVai li manda appena l'isola ricompare)
	ogni := 3 * time.Second
	if aperto {
		ogni = time.Second
	}
	if !nascosto && ora.Sub(st.ultimoDati) >= ogni && st.datiInCorso.CompareAndSwap(false, true) {
		st.ultimoDati = ora
		go func() {
			defer guard("dock:dati")
			defer st.datiInCorso.Store(false)
			dockManda("dati", dockDati(aperto))
		}()
	}
	return true
}

// dockPausaControllo (P72, A7-6): quanto aspetta il giro di dockControlloLoop. 25 ms col mouse sull'isola chiusa, 50 ms solo quando il
// mouse conta davvero: isola chiusa con il mouse vicino (400 px) e senza un gioco davanti; 120 ms aperta o
// trascinata; 250 ms con il mouse lontano. Nascosta o sopra un gioco: 400 ms, come prima.
// 3.3.4 (Sergio: "rapida, veloce"): prima 120 ms entro 200 px e 400 ms lontano, e un mouse veloce arrivava
// sull'isola prima del giro. Il Tasso vivo non cambia: lo muove la pagina.
func dockPausaControllo() time.Duration {
	const sopra, vicino, svelto, lontano, calmo = 25 * time.Millisecond, 50 * time.Millisecond, 120 * time.Millisecond, 250 * time.Millisecond, 400 * time.Millisecond
	if dk.trascina.Load() {
		return svelto
	}
	dk.mu.Lock()
	stato, r, giocoDav, h, pronta := dk.stato, dk.rett, dk.giocoDav, dk.hwnd, dk.pronta
	dk.mu.Unlock()
	if h == 0 || !pronta {
		return calmo
	}
	switch stato {
	case dkAperto:
		return svelto // chiusura dopo dkFuoriChiude, clic fuori
	case dkFilo:
		if giocoDav {
			return calmo // sopra un gioco il passaggio del mouse non apre l'isola
		}
		var p struct{ X, Y int32 }
		if ok, _, _ := dkGetCursorPos.Call(uintptr(unsafe.Pointer(&p))); ok != 0 && r.Dentro(p.X, p.Y, 400) {
			if r.Dentro(p.X, p.Y, 24) {
				return sopra // sta per aprirsi: ogni giro in meno è un'attesa in meno
			}
			return vicino // il mouse si avvicina: l'isola si apre puntuale
		}
		return lontano
	}
	return calmo
}

// dkDellIsola: la finestra h appartiene all'isola (una sua finestrella: tavolozza dei colori, elenco a discesa).
func dkDellIsola(h, isola uintptr) bool {
	if h == 0 || isola == 0 {
		return false
	}
	r, _, _ := telGetAncestor.Call(h, 3) // GA_ROOTOWNER
	return r == isola
}

// dockAggiornaGioco: il gioco aperto, cercato ogni 5 secondi (runningGame guarda i processi).
// Solo dal filo di dockControlloLoop (dkUltimoGioco non ha lucchetto).
func dockAggiornaGioco() {
	if time.Since(dkUltimoGioco) < 5*time.Second {
		return
	}
	dkUltimoGioco = time.Now()
	g := runningGame()
	if g == "" {
		g = dkGiocoNascosto() // 3.3.5: Alt+Tab da un gioco che nasconde la finestra: la partita continua
	}
	if g != "" {
		if prima, _ := dkGiocoNome.Load().(string); !strings.EqualFold(prima, g) {
			dkGiocoDa.Store(time.Now().Unix())
		}
		dkGiocoNome.Store(g)
	} else {
		dkGiocoNome.Store("")
		gamePid.Store(0) // nessun gioco: PresentMon non parte su un pid vecchio
		dockFpsFerma()
	}
}

// dkGiocoNascosto (3.3.5): il gioco di un attimo fa, se il suo programma è ancora aperto ma la finestra è
// nascosta (alcuni giochi a schermo intero esclusivo la nascondono con Alt+Tab). "" se è finito, o se è
// nascosto da più di 3 minuti (un programma rimasto aperto da solo non è una partita).
func dkGiocoNascosto() string {
	nome, _ := dkGiocoNome.Load().(string)
	pid := uint32(gamePid.Load())
	if nome == "" || pid == 0 || !strings.EqualFold(senzaExe(filepath.Base(processPath(pid))), nome) {
		dkNascostoDa = time.Time{}
		return ""
	}
	if dkNascostoDa.IsZero() || dkNascostoPid != pid || time.Since(dkNascostoVisto) > 12*time.Second {
		dkNascostoDa, dkNascostoPid = time.Now(), pid
	}
	dkNascostoVisto = time.Now()
	if time.Since(dkNascostoDa) > 3*time.Minute {
		return ""
	}
	return nome
}

// solo dal filo di dockControlloLoop
var (
	dkNascostoDa, dkNascostoVisto time.Time
	dkNascostoPid                 uint32
)

// dockGuardaDavanti: decide se il Dock si vede (film, giochi, nascosto) e su quale schermo.
func dockGuardaDavanti() {
	if dkFotoInCorso.Load() {
		return // il tasto Foto sta scattando: l'isola resta nascosta (si rimostra da sola dopo lo scatto)
	}
	im := dockImp()
	b, ufficio := dockBarra(im)
	sc := dkSchermi()
	if len(sc) == 0 {
		return
	}
	s := schermoSceltoOra(sc, b.Schermo, b.SchermoNome)
	// la lista degli schermi è cambiata (staccato, attaccato, cambiato il principale o la
	// risoluzione): la pagina Tasso Island, se è aperta, rifà numeri e "principale". Una volta per
	// cambio, non ogni secondo.
	f := dkFirmaSchermi(sc)
	dkFirmaMu.Lock()
	manda := dkUltimaFirma != "" && f != dkUltimaFirma
	dkUltimaFirma = f
	dkFirmaMu.Unlock()
	if manda {
		// anche l'isola (aperta) prende il numero dello schermo di adesso: con il numero di prima
		// del cambio, al primo colore o pannello cambiato salterebbe su un altro schermo
		// (ricontrollo4-23). Nessun lucchetto in mano qui: come dockDopoCambio.
		dockManda("imp", dockBoot())
		emitRaw("onDock", dockInfo())
	}
	intero, fg := dkSchermoInteroDavanti(s)
	gioco := false
	if gp := gamePid.Load(); gp != 0 && fg != 0 && dkPid(fg) == gp {
		m, _, _ := dkMonitorFromWnd.Call(fg, 2) // MONITOR_DEFAULTTONEAREST
		gioco = m == s.h
	} else if gp != 0 {
		// due schermi: clic sulla chat o su OBS nell'altro schermo, il gioco senza bordi resta sotto
		// l'isola anche senza il fuoco. Conta come "gioco davanti" (Concentrazione, solo tasto).
		gioco = dkGiocoCopreSchermo(uint32(gp), s)
	}
	quns := dkStatoNotifiche()
	film := intero && !gioco
	if film {
		dkFilmFin = fg
	} else if dkFilmFin != 0 && !gioco {
		// 3.3.5: due schermi, clic sull'altro: il film a schermo intero è ancora lì, l'isola non torna sopra
		film = dkFilmAncora(dkFilmFin, fg, s)
		if !film {
			dkFilmFin = 0
		}
	}
	dk.mu.Lock()
	tastoOK := dk.tastoOK
	dk.mu.Unlock()
	motivo := ""
	switch {
	case im.Nascosta:
		motivo = "nascosta"
	case quns == 3:
		motivo = "esclusivo" // gioco a schermo intero esclusivo: Windows non lascia disegnare sopra
	case quns == 4:
		motivo = "presentazione"
	case film && !b.SopraFilm:
		motivo = "film"
	case gioco && b.SoloTasto && !ufficio && tastoOK:
		// senza Ctrl+Alt+B registrato (lo usa un altro programma) l'isola resterebbe irraggiungibile
		motivo = "soloTasto"
	}
	dk.mu.Lock()
	cambioBarra := dk.ufficio != ufficio
	dk.ufficio, dk.giocoDav, dk.filmDav = ufficio, gioco, film
	prima := dk.motivo
	dk.motivo = motivo
	stato, fisso := dk.stato, dk.fisso
	dk.mu.Unlock()
	if cambioBarra {
		dockManda("imp", dockBoot()) // Tasso è passato da Gaming a Ufficio (o il contrario)
	}
	switch {
	case motivo != "" && stato != dkNascosto && !(stato == dkAperto && fisso):
		// aperta col tasto resta aperta anche sopra un gioco "solo tasto" o un film
		dockVai(dkNascosto)
	case motivo == "" && (stato == dkNascosto || prima != ""):
		if stato != dkAperto {
			dockVai(dockStatoChiuso(im))
		}
	default:
		// schermi, risoluzione o scala (DPI) cambiati: posizione, misura e dk.rett si rifanno
		dk.mu.Lock()
		cambiato := stato != "" && stato != dkNascosto && !dk.trascina.Load() &&
			(dk.monitor != s.h || dk.monTutto != s.tutto || dk.monLavoro != s.lavoro || dk.monScala != s.scala ||
				(dk.monGioco != gioco && s.lavoro != s.tutto))
		dk.mu.Unlock()
		if cambiato {
			dockVai(stato)
		}
	}
}

// dkUltimaFirma: la lista degli schermi vista l'ultima volta da dockGuardaDavanti.
var (
	dkFirmaMu     sync.Mutex
	dkUltimaFirma string
)

// dkFirmaSchermi: nomi, posizioni, misure, scala e principale di tutti gli schermi, in ordine.
func dkFirmaSchermi(sc []dkSchermo) string {
	var sb strings.Builder
	for _, s := range sc {
		fmt.Fprintf(&sb, "%s|%v|%v|%v|%v;", s.nome, s.princ, s.tutto, s.lavoro, s.scala)
	}
	return sb.String()
}

// dockTastoOK: Ctrl+Alt+B è registrato davvero (se no nessun testo lo promette).
func dockTastoOK() bool {
	dk.mu.Lock()
	defer dk.mu.Unlock()
	return dk.tastoOK
}

// dockStatoChiuso: filo o pallino, come scelto.
func dockStatoChiuso(im dock.Impostazioni) string {
	return dkFilo // dalla 3.3 isola: filo e pallino della prima barra non si scelgono più
}

// dockGuardaMouse: apre la barra quando il mouse arriva sul filo, la chiude quando se ne va.
func dockGuardaMouse() {
	if dk.trascina.Load() {
		return
	}
	var p struct{ X, Y int32 }
	if r, _, _ := dkGetCursorPos.Call(uintptr(unsafe.Pointer(&p))); r == 0 {
		return
	}
	dk.mu.Lock()
	stato, r, fisso := dk.stato, dk.rett, dk.fisso
	dk.mu.Unlock()
	if stato != dkAperto {
		dkGiriAperto.Store(0)
	}
	switch stato {
	case dkFilo:
		// il mouse sopra l'isola per un attimo: chi va solo verso la barra del titolo di una finestra non la
		// apre per sbaglio. Fermo o quasi bastano 0,1 s, in movimento 0,2 come prima (dockSopraPronto)
		// Sopra un gioco no: nei MOBA e negli RTS il mouse va sul bordo alto per scorrere la mappa.
		// Lì l'isola si apre col clic o con Ctrl+Alt+B.
		dk.mu.Lock()
		if dk.giocoDav {
			dk.sopraDa = time.Time{}
			dk.mu.Unlock()
			return
		}
		premuto := false
		if v, _, _ := dkGetAsyncKey.Call(tastoSinistro()); v&0x8000 != 0 { // tasto premuto: forse la trascini
			premuto = true
			dk.asciuga = true // chi trascina una finestra fin lassù per ingrandirla non la apre lasciando il tasto
		}
		if !r.Dentro(p.X, p.Y, 0) {
			dk.asciuga = false // il mouse è uscito: passandoci sopra si riapre
		}
		if !r.Dentro(p.X, p.Y, 0) || premuto || dk.asciuga {
			dk.sopraDa = time.Time{}
			dk.mu.Unlock()
			return
		}
		if dk.sopraDa.IsZero() {
			dk.sopraDa = time.Now()
		}
		mosso := max(absI32(p.X-dkSopraX), absI32(p.Y-dkSopraY))
		dkSopraX, dkSopraY = p.X, p.Y
		pronto := dockSopraPronto(time.Since(dk.sopraDa), mosso)
		dk.mu.Unlock()
		// ricontrollato adesso: se nel frattempo il mouse è già andato via l'isola non si apre
		if ok, _, _ := dkGetCursorPos.Call(uintptr(unsafe.Pointer(&p))); pronto && ok != 0 && r.Dentro(p.X, p.Y, 0) {
			dockApri(false)
		}
	case dkAperto:
		dentro := r.Dentro(p.X, p.Y, 24)
		premuto := false
		// 0x8000: premuto adesso; 0x0001: premuto dopo l'ultima lettura. Il giro è ogni 120 ms: un clic
		// veloce fuori (meno di 120 ms) senza il secondo bit si perdeva e l'isola aperta col clic non
		// rientrava (prova sul PC di Sergio, 5/12).
		// Il secondo bit non conta nel giro in cui l'isola si è appena spostata (per esempio dopo un
		// tocco su "Dove sta l'isola"): quel clic era dentro, al posto di prima.
		// Conta solo dal secondo giro a isola aperta (fin331-05): i clic fatti prima (nel gioco, con
		// l'isola chiusa o nascosta, quando quei tasti non si leggono) restano nel bit e la
		// richiuderebbero subito dopo Ctrl+Alt+B.
		bit := uintptr(0x8001)
		if dkGiriAperto.Add(1) <= 1 || r != dkUltimoRettAperto {
			bit = 0x8000
			dkUltimoRettAperto = r
		}
		if v, _, _ := dkGetAsyncKey.Call(tastoSinistro()); v&bit != 0 { // VK_LBUTTON
			premuto = true
		}
		if v, _, _ := dkGetAsyncKey.Call(0x02); v&bit != 0 { // VK_RBUTTON
			premuto = true
		}
		dk.mu.Lock()
		if dentro {
			dkEntrato.Store(true)
			dk.fuoriDa = time.Time{}
			dk.mu.Unlock()
			return
		}
		if dk.fuoriDa.IsZero() {
			dk.fuoriDa = time.Now()
		}
		fuori := time.Since(dk.fuoriDa)
		dk.mu.Unlock()
		// Aperta col clic e con la tastiera presa: un clic su un'altra finestra la porta davanti; se il
		// clic è stato troppo veloce per il giro dei 120 ms, lo vedo da qui (prova sul PC di Sergio, 5/12).
		if fisso {
			dk.mu.Lock()
			hIsola := dk.hwnd
			dk.mu.Unlock()
			if fg, _, _ := dkGetFg.Call(); fg != 0 && hIsola != 0 {
				if fg == hIsola {
					dkFgIsola.Store(true)
				} else if dkFgIsola.Load() && !r.Dentro(p.X, p.Y, 0) && !dkDellIsola(fg, hIsola) {
					premuto = true
				}
			}
		}
		// Aperta col mouse: rientra dopo mezzo secondo fuori (0,8 fino alla 3.3.3). Aperta col tasto: rientra con un clic fuori.
		// Chi ci è solo passato sopra (mai dentro dopo l'apertura): rientra subito, senza un lampo del pannello.
		if premuto && fisso {
			dk.mu.Lock()
			hIsola := dk.hwnd
			dk.mu.Unlock()
			if sotto, _, _ := telWinFromPt.Call(uintptr(uint32(p.X)) | uintptr(uint32(p.Y))<<32); sotto != 0 && dkDellIsola(sotto, hIsola) {
				return // 3.3.5: la tavolozza di "un colore tuo" esce dal bordo dell'isola ma è sua
			}
		}
		if (!fisso && (fuori >= dkFuoriChiude || !dkEntrato.Load())) || (fisso && premuto && !r.Dentro(p.X, p.Y, 0)) {
			dockChiudi()
		}
	}
}

// ------------------------------------------------------------------ aprire, chiudere, muovere

// dkFuoriChiude: aperta passandoci sopra, rientra quando il mouse è fuori (di 24 punti) da questo tempo.
const dkFuoriChiude = 450 * time.Millisecond

// dkSopraX, dkSopraY: dov'era il mouse sopra l'isola al giro di prima (solo dal filo del controllo).
var dkSopraX, dkSopraY int32

// dockSopraPronto: il mouse è sopra l'isola chiusa da da e dal giro di prima si è spostato di mosso punti: si apre?
func dockSopraPronto(da time.Duration, mosso int32) bool {
	return da >= 200*time.Millisecond || (da >= 90*time.Millisecond && mosso <= 3)
}

// dkUltimoRettAperto: il posto dell'isola aperta al giro di prima (solo dal filo del controllo).
var dkUltimoRettAperto dock.Rett

// dkGiriAperto: giri del controllo del mouse fatti con l'isola aperta (0 = appena aperta).
var dkGiriAperto atomic.Int32

// dkEntrato: da quando è aperta, il mouse è stato visto dentro almeno una volta.
var dkEntrato atomic.Bool

// dkFgIsola: da quando è aperta, l'isola è stata la finestra davanti (ha preso la tastiera).
var dkFgIsola atomic.Bool

// dockApri apre la barra (fisso = col tasto: non rientra togliendo il mouse).
func dockApri(fisso bool) {
	defer guard("dock:apri") // parte quasi sempre in un filo suo (go dockApri): un errore non chiude Tasso
	dk.mu.Lock()
	dk.fisso, dk.fuoriDa, dk.sopraDa = fisso, time.Time{}, time.Time{}
	dk.mu.Unlock()
	dkGiriAperto.Store(0)
	dkFgIsola.Store(false)
	dkEntrato.Store(false)
	dockVai(dkAperto)
	// aperta apposta (clic, Ctrl+Alt+B) e senza giochi aperti: prende la tastiera (Esc la chiude),
	// chiudendola torna al programma di prima. Vale anche in Gaming: senza gioco non c'è niente da
	// proteggere, e chi usa solo la tastiera o l'Assistente vocale deve poter entrare con Tab.
	// Aperta passandoci sopra col mouse no: chi sta scrivendo non perde la tastiera. Con un gioco
	// aperto mai: il gioco resta attivo.
	if gioco, _ := dkGiocoNome.Load().(string); fisso && gamePid.Load() == 0 && gioco == "" {
		dockTastiera(true)
	}
	go dockAvvisiRiprova()
}

// dockChiudi fa rientrare la barra nel filo (o nel pallino).
func dockChiudi() {
	defer guard("dock:chiudi")
	dk.mu.Lock()
	motivo := dk.motivo
	dk.fisso = false
	dk.asciuga = true // se il mouse è ancora sopra, l'isola chiusa non si riapre da sola
	dk.mu.Unlock()
	if motivo != "" {
		dockVai(dkNascosto)
		return
	}
	dockVai(dockStatoChiuso(dockImp()))
}

// dockTasto: Ctrl+Alt+B. Apre e chiude; se il Dock era nascosto da te, lo rimette.
func dockTasto() {
	dk.mu.Lock()
	stato, w := dk.stato, dk.wv
	dk.mu.Unlock()
	if w == nil {
		return
	}
	if stato == dkAperto {
		dockChiudi()
		return
	}
	if dockImp().Nascosta {
		im := dockSalvaAvvisa(func(im *dock.Impostazioni) { im.Nascosta = false })
		dockManda("imp", dockBoot())
		emitRaw("onDock", dockInfo())
		if im.AvvisiSi {
			dockAvvisiAvvia() // nascondendola la lettura delle notifiche si era fermata
		}
	}
	dockApri(true)
}

// dockVai porta la finestra nello stato voluto: misura, posizione e pagina. L'isola sta in alto al
// centro dello schermo scelto. Quando si allarga la finestra cresce subito e la pagina anima
// l'isola; quando si stringe prima anima la pagina e poi (0,2 s dopo) si stringe la finestra.
func dockVai(stato string) {
	dk.mu.Lock()
	w, h := dk.wv, dk.hwnd
	prima := dk.stato
	dk.stato = stato
	m, ok := dk.mis[stato]
	vecchio := dk.rett
	fisso := dk.fisso
	cosa := dk.cosaSbircia
	dk.mu.Unlock()
	if w == nil || h == 0 {
		return
	}
	if stato != dkAperto && prima == dkAperto {
		dkSchermoTempMetti("") // 3.3.2: isola chiusa, torna sullo schermo scelto
	}
	if stato == dkAperto && prima != dkAperto {
		dockCopertineDaRimandare() // isola che si apre: le copertine dei giochi recenti si rimandano
	}
	if stato != dkAperto && prima == dkAperto {
		w.Dispatch(func() { dockTastieraSulFilo(w, h, false) }) // chiusa: la tastiera torna a chi l'aveva
	}
	if prima == dkNascosto && stato != dkNascosto {
		go func() { // da nascosta non riceveva dati: subito quelli di adesso, non quelli vecchi
			defer guard("dock:dati")
			dockManda("dati", dockDati(stato == dkAperto))
		}()
	}
	if !ok {
		m = dkMisureBase[stato]
	}
	im := dockImp()
	b, ufficio := dockBarra(im)
	s, okS := dkSchermoScelto(b.Schermo, b.SchermoNome)
	if !okS {
		return
	}
	// Sopra un gioco o un film tutto lo schermo; sul desktop senza la barra delle applicazioni.
	area := s.lavoro
	dk.mu.Lock()
	giocoDav := dk.giocoDav
	if giocoDav {
		area = s.tutto
	}
	dk.mu.Unlock()
	if !giocoDav {
		area = dkLiberaBarraNascosta(s, area) // fix331-schermi: la barra nascosta deve poter uscire
	}
	var r dock.Rett
	dk.mu.Lock()
	stessoPosto := dk.monitor == s.h && dk.monScala == s.scala && dk.monLavoro == s.lavoro && dk.monTutto == s.tutto
	dk.mu.Unlock()
	if stato != dkNascosto {
		r = dock.PosizionaIsola(area, b.Posto, m[0], m[1], s.scala)
		// fix331-balla (fin331-14): di lato, con l'isola già aperta sullo stesso schermo, se cambia solo
		// l'altezza (pannello → Prestazioni, dati nuovi) il bordo alto resta fermo: si muove solo quello
		// basso. Prima si ricentrava e l'isola andava su e giù a ogni cambio. Si ricentra solo se non ci sta.
		if (b.Posto == "sx" || b.Posto == "dx") && stato == dkAperto && prima == dkAperto && stessoPosto &&
			vecchio.Alt() > 0 && vecchio.L == r.L && vecchio.R == r.R && vecchio.Alt() != r.Alt() {
			if t := vecchio.T; t >= area.T && t+r.Alt() <= area.B {
				r.T, r.B = t, t+r.Alt()
			}
		}
		dk.mu.Lock()
		dk.rett, dk.monitor = r, s.h
		dk.monTutto, dk.monLavoro, dk.monScala, dk.monGioco = s.tutto, s.lavoro, s.scala, giocoDav
		dk.mu.Unlock()
	}
	// la pagina sta ferma in un rettangolo fisso dello schermo (e), la finestra ne mostra il pezzo r
	e := dkInvolucro(s, b.Posto, r)
	info := map[string]interface{}{"stato": stato, "lato": b.Posto, "posto": b.Posto, "colore": dockColoreIsola(b, ufficio), "ufficio": ufficio, "fisso": fisso, "prima": prima, "cosa": cosa}
	if stato != dkNascosto {
		info["fin"] = []int32{r.L - e.L, r.T - e.T, r.Larg(), r.Alt()} // dov'è la finestra nella pagina (pixel veri)
	}
	js, _ := json.Marshal(info)
	// P95: il vetro (trasparenza) si rimette quando l'isola torna visibile o cambia posto/schermo
	dk.mu.Lock()
	postoDiverso := dk.postoVisto != b.Posto
	dk.mu.Unlock()
	rimettiVetro := prima == dkNascosto || !stessoPosto || postoDiverso
	// mettiIn mette la finestra nel rettangolo q (la pagina resta ferma in e)
	mettiIn := func(q dock.Rett) {
		webview2.VisibileBarra(w, true) // prima di rimostrarla: la pagina torna a disegnarsi
		if rimettiVetro {
			dockVetroEsito(webview2.VetroBarra(w))
		}
		// La pagina resta ferma sullo schermo (in e) mentre la finestra cambia posto e misura: si
		// sposta dentro la finestra nella stessa chiamata. Così l'isola che si apre non compare mai,
		// nemmeno per un fotogramma, nel punto sbagliato (prima la pagina restava attaccata
		// all'angolo della finestra finché non si ridisegnava).
		webview2.VistaBarra(w, e.L-q.L, e.T-q.T, e.Larg(), e.Alt(), false)
		// HWND_TOPMOST, SWP_NOACTIVATE|SWP_SHOWWINDOW|SWP_NOCOPYBITS
		dkSetWindowPos.Call(h, ^uintptr(0), uintptr(q.L), uintptr(q.T), uintptr(q.Larg()), uintptr(q.Alt()), 0x10|0x40|0x100)
		webview2.VistaBarra(w, e.L-q.L, e.T-q.T, e.Larg(), e.Alt(), true) // se la finestra non si è mossa
	}
	metti := func() {
		if stato == dkNascosto {
			dkShowWindow.Call(h, 0)          // SW_HIDE
			webview2.VisibileBarra(w, false) // nascosta: WebView2 non disegna (meno lavoro sopra film e giochi)
			return
		}
		mettiIn(r)
	}
	piu := r.Larg() >= vecchio.Larg() && r.Alt() >= vecchio.Alt()
	// 3.3.1 (gra331-06): posto appena cambiato (isola trascinata da sx a su, posto scelto nelle
	// Impostazioni): per un secondo nessuna attesa, se no la finestra vecchia (stretta e alta)
	// taglia l'isola nuova (larga e bassa) per 0,42 s.
	dk.mu.Lock()
	if dk.postoVisto != b.Posto {
		if dk.postoVisto != "" {
			dk.postoFino = time.Now().Add(time.Second)
		}
		dk.postoVisto = b.Posto
	}
	postoNuovo := time.Now().Before(dk.postoFino)
	dk.mu.Unlock()
	attesa := dkAttesaMisura(prima, stato, vecchio, r, stessoPosto, postoNuovo)
	if stato == dkNascosto || piu || prima == dkNascosto || attesa == 0 {
		w.Dispatch(func() {
			metti()
			w.Eval("window.dock && window.dock.stato && window.dock.stato(" + string(js) + ");")
		})
	} else {
		ancora := func() bool {
			dk.mu.Lock()
			defer dk.mu.Unlock()
			return dk.stato == stato && dk.rett == r
		}
		// 3.3.1 (gra331-01): la misura nuova non contiene la vecchia (di lato: isola chiusa stretta e
		// alta, avviso largo e basso). Subito la finestra copre tutte e due (stesso bordo fermo), così
		// l'animazione non viene tagliata; dopo l'attesa si stringe alla misura giusta.
		u, okU := dkUnione(vecchio, r)
		okU = okU && stessoPosto && dkInvolucro(s, b.Posto, u) == e
		w.Dispatch(func() {
			if okU && ancora() {
				mettiIn(u)
			}
			w.Eval("window.dock && window.dock.stato && window.dock.stato(" + string(js) + ");")
		})
		time.AfterFunc(attesa, func() {
			defer guard("dock_finestra.go:attesa") // 3.3.3: un panic qui non chiude più Tasso
			if ancora() {
				w.Dispatch(func() {
					if ancora() { // nel frattempo può essere arrivata un'altra misura: vale l'ultima
						metti()
					}
				})
			}
		})
	}
	if dkFotoInCorso.Load() {
		return // G2-N9: durante la foto l'isola si nasconde per un attimo: PresentMon e musica restano accesi
	}
	dockFpsGiro() // l'isola piccola mostra gli FPS del gioco; nascosta, li usano ancora riepilogo o Tasso
	// 3.3.2: il lettore della musica resta acceso anche se lo vuole la modalità TV del Telecomando
	dockMusicaIsola(stato != dkNascosto)
}

// dkAttesaMisura: quanto aspettare prima di stringere la finestra alla misura nuova. La finestra si
// stringe solo a fine animazione: prima l'isola si rimpicciolisce (0,2 s chiudendo, 0,4 s cambiando
// pannello), così il bordo non viene mai tagliato a metà. Solo sullo stesso schermo e nello stesso
// punto: cambiando schermo, scala, lato o posto (postoNuovo) va subito (0).
func dkAttesaMisura(prima, stato string, vecchio, r dock.Rett, stessoPosto, postoNuovo bool) time.Duration {
	if postoNuovo {
		return 0
	}
	attesa := 200 * time.Millisecond
	if prima == stato {
		attesa = 420 * time.Millisecond
		fermaV := vecchio.T == r.T || vecchio.B == r.B
		fermaO := vecchio.L == r.L || vecchio.R == r.R || absI32((vecchio.L+vecchio.R)-(r.L+r.R)) <= 2
		if !stessoPosto || !fermaV || !fermaO {
			attesa = 0
		}
	}
	return attesa
}

// dkUnione: il rettangolo più piccolo che contiene a e b. ok = false se a è vuoto (finestra mai
// messa) o se l'unione è uguale ad a (la finestra di adesso copre già tutto: niente da fare).
func dkUnione(a, b dock.Rett) (dock.Rett, bool) {
	if a.Larg() <= 0 || a.Alt() <= 0 || b.Larg() <= 0 || b.Alt() <= 0 {
		return dock.Rett{}, false
	}
	u := dock.Rett{L: min(a.L, b.L), T: min(a.T, b.T), R: max(a.R, b.R), B: max(a.B, b.B)}
	return u, u != a
}

// dkInvolucro: il rettangolo fisso dello schermo dove sta la pagina dell'isola (pixel veri). È
// grande quanto basta per l'isola più grande (fino a 1000 pixel CSS di larghezza, alto quanto lo
// schermo), attaccato allo stesso bordo dell'isola. Non dipende dallo stato (piccola, avviso,
// aperta) né dal gioco davanti: aprendo e chiudendo l'isola la pagina non si sposta e non cambia
// misura. Se l'isola non ci sta dentro, tutto lo schermo.
func dkInvolucro(s dkSchermo, posto string, r dock.Rett) dock.Rett {
	t := s.tutto
	sc := s.scala
	if sc <= 0 || math.IsNaN(sc) {
		sc = 1
	}
	larg := int32(math.Ceil(1000 * sc))
	if larg > t.Larg() {
		larg = t.Larg()
	}
	x := t.L + (t.Larg()-larg)/2
	v, o, _ := strings.Cut(posto, "-")
	if v == "sx" || v == "dx" {
		o = v
	}
	switch o {
	case "sx":
		x = t.L
	case "dx":
		x = t.R - larg
	}
	e := dock.Rett{L: x, T: t.T, R: x + larg, B: t.B}
	if r.L < e.L || r.T < e.T || r.R > e.R || r.B > e.B {
		return t
	}
	return e
}

// dkMisDa, dkMisN, dkMisFermo: freno del ridimensionamento (sotto dk.mu).
var (
	dkMisDa, dkMisFermo time.Time
	dkMisN              int
	dkMisLog            bool
	dkAntiballo         map[string]*dock.Antiballo // 3.3.2: per stato (sotto dk.mu)
	dkMisUltimo         string                     // 3.3.2: lo stato (correzioni-7b: con il verso) dell'ultima misura contata nel freno
	dkProntaDa          time.Time                  // 3.3.2: quando la pagina dell'isola è pronta (sotto dk.mu)
)

// dkMisContaNelFreno: 3.3.2 (avvio.txt a ogni apertura: "misure che si alternano"). All'avvio la pagina
// manda una dopo l'altra la prima misura di ogni stato (filo, piccola, aperta) e qualche ritocco mentre
// carica caratteri e icone: non è un ballo. Contano solo i cambi di uno stato che aveva già una misura,
// dello stesso stato del cambio prima, e non nei primi 3 secondi di vita della pagina.
func dkMisContaNelFreno(prima [2]float64, stato, ultimo string, daPronta time.Duration) bool {
	return prima != [2]float64{} && stato == ultimo && daPronta >= 3*time.Second
}

// dkOrdineMis: correzioni-6, solo le misure più nuove e del verso giusto (vedi goDockMisura).
var dkOrdineMis dock.OrdineMisure

// dkCodaMis: correzioni-7b (C7-03), le misure tenute si applicano in ordine da un solo lavoratore.
var dkCodaMis dock.CodaMisure

// dockMisura: la pagina dice quanto spazio le serve nello stato in cui è.
func dockMisura(larg, alt float64, stato string) {
	// correzioni-6: il freno antiballo è per stato E per verso (in alto/in basso o di lato): l'isola chiusa
	// larga e bassa e quella stretta e alta non si mescolano mai
	b, _ := dockBarra(dockImp())
	chiave := dock.ChiaveMisura(stato, b.Posto)
	dk.mu.Lock()
	if dk.mis == nil {
		dk.mis = map[string][2]float64{}
	}
	nuova := [2]float64{larg, alt}
	// 3.3.2: misure che si alternano entro 2 secondi (A, B, A, B): tengo la più grande (dock.Antiballo)
	if dkAntiballo == nil {
		dkAntiballo = map[string]*dock.Antiballo{}
	}
	if dkAntiballo[chiave] == nil {
		dkAntiballo[chiave] = &dock.Antiballo{}
	}
	nuova = dkAntiballo[chiave].Misura(nuova, time.Now())
	cambia := dk.mis[stato] != nuova
	// Freno contro il "ballo" (Sergio 5/12, isola a destra): se la pagina alterna due misure
	// (la finestra cambia → la pagina si ridispone → misura diversa → la finestra cambia di nuovo),
	// dopo più di 4 cambi in 2 secondi tengo la misura più grande delle due e smetto di ridimensionare
	// per 3 secondi. Una misura nuova vera (aprire un pannello) arriva comunque dopo.
	ora := time.Now()
	var daPronta time.Duration // pagina non ancora pronta: 0 (niente freno)
	if !dkProntaDa.IsZero() {
		daPronta = ora.Sub(dkProntaDa)
	}
	// correzioni-7b (C7-02): anche qui stato E verso (chiave): alto <-> lato veloce non è un ballo
	conta := cambia && dkMisContaNelFreno(dk.mis[stato], chiave, dkMisUltimo, daPronta)
	if cambia && !conta && chiave != dkMisUltimo {
		dkMisN = 0 // un altro stato o un altro verso: il conto ricomincia
	}
	if cambia {
		dkMisUltimo = chiave
	}
	if conta {
		if ora.Sub(dkMisDa) > 2*time.Second {
			dkMisDa, dkMisN = ora, 0
		}
		dkMisN++
		if dkMisN > 4 {
			if p := dk.mis[stato]; p[0] > nuova[0] || p[1] > nuova[1] {
				nuova = [2]float64{max(p[0], nuova[0]), max(p[1], nuova[1])}
			}
			if ora.Before(dkMisFermo) || dkMisN == 5 {
				if dkMisN == 5 {
					dkMisFermo = ora.Add(3 * time.Second)
					dkMisLog = true
					// finito il freno, un solo ridimensionamento con l'ultima misura (fin331-19: se no la
					// finestra poteva restare della misura sbagliata, con un pannello tagliato)
					time.AfterFunc(3100*time.Millisecond, func() {
						defer guard("dock:fineFreno")
						dk.mu.Lock()
						st2 := dk.stato
						dk.mu.Unlock()
						if st2 != dkNascosto && !dk.trascina.Load() {
							dockVai(st2)
						}
					})
				}
				cambia = dk.mis[stato] != nuova
				if ora.Before(dkMisFermo) && dkMisN > 5 {
					cambia = false
				}
			}
		}
	}
	dk.mis[stato] = nuova
	st := dk.stato
	scrivi := dkMisLog
	dkMisLog = false
	dk.mu.Unlock()
	if scrivi { // il registro fuori dal lucchetto (fin331-19)
		scriviAvvio("isola: misure che si alternano, ridimensionamento fermato 3 secondi")
	}
	if cambia && st == stato && st != dkNascosto && !dk.trascina.Load() {
		dockVai(st)
	}
}

// dockMostraAvviso: un messaggio nuovo allarga l'isola piccola per qualche secondo (una chiamata
// di più). Non se l'isola è aperta o nascosta, né in partita con Concentrazione (tranne le chiamate).
func dockMostraAvviso(chiamata bool) {
	defer guard("dock:avviso")
	durata := 4500 * time.Millisecond
	if chiamata {
		durata = 25 * time.Second
	}
	// una chiamata passa anche con "Non disturbare"; con OBS o simili accesi la pagina la mostra
	// solo col nome dell'app, senza chi chiama (avviso.diretta, fin331-12)
	if !chiamata && dockAvvisoMeglioDiNo() {
		return // il puntino si colora lo stesso, e il messaggio resta nella lista
	}
	if tassoSpento() {
		return // "Tasso è spento ... non manda avvisi": l'isola non si allarga (il messaggio resta nella lista)
	}
	dockAllarga("avviso", durata, chiamata, false, nil)
}

// dkInDiretta: programmi che trasmettono o registrano lo schermo (OBS, Streamlabs, XSplit…).
var dkInDiretta = []string{"obs64.exe", "obs32.exe", "streamlabs obs.exe", "streamlabs desktop.exe",
	"xsplit.core.exe", "xsplit.broadcaster.exe", "twitchstudio.exe", "twitch studio.exe"}

// dockAvvisoMeglioDiNo: un messaggio non allarga l'isola quando lo schermo potrebbe vederlo
// qualcun altro o quando hai chiesto silenzio a Windows: "Non disturbare" (o notifiche di Windows
// spente), presentazione, programma di diretta acceso. L'isola non è esclusa dalle catture.
func dockAvvisoMeglioDiNo() bool {
	s, _ := dockSilenzioDiretta()
	return s
}

// dockSilenzioDiretta: silenzio = come dockAvvisoMeglioDiNo; diretta = un programma di diretta
// acceso (fin331-12: allora anche una chiamata allarga l'isola senza il nome di chi chiama).
func dockSilenzioDiretta() (silenzio, diretta bool) {
	acc := processiAccesi()
	for _, n := range dkInDiretta {
		if acc[n] {
			return true, true
		}
	}
	switch dkStatoNotifiche() {
	case 4, 6: // QUNS_PRESENTATION_MODE, QUNS_QUIET_TIME (silenzio di Windows)
		return true, false
	}
	if v, ok := regDword(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Notifications\Settings`, "NOC_GLOBAL_SETTING_TOASTS_ENABLED"); ok && v == 0 {
		return true, false // Windows 11: "Non disturbare" acceso (o notifiche spente)
	}
	return false, false
}

// dockMostraAvvisoMusica: un brano nuovo allarga l'isola per 3 secondi (mai sopra un gioco).
func dockMostraAvvisoMusica() {
	defer guard("dock:musica-avviso")
	dockAllarga("musica", 3*time.Second, false, true, nil)
}

// dockAllarga porta l'isola piccola nello stato "allargato" con dentro cosa (avviso o musica).
// Dice true solo se l'isola si è davvero allargata (così chi chiama sa se l'utente l'ha visto).
// prima (se c'è) gira dopo tutti i controlli, subito prima di allargarla: lì chi chiama manda
// alla pagina quello da mostrare.
func dockAllarga(cosa string, durata time.Duration, chiamata, maiInGioco bool, prima func()) bool {
	im := dockImp()
	dk.mu.Lock()
	st, gioco := dk.stato, dk.giocoDav
	if st != dkFilo && st != dkSbircia {
		dk.mu.Unlock()
		return false
	}
	if gioco && (maiInGioco || (im.Concentrazione && !chiamata)) {
		dk.mu.Unlock()
		return false
	}
	// già allargata: una cosa che conta meno non copre quella che si sta mostrando
	// (0 musica, 1 messaggio o evento, 2 chiamata, promemoria, appuntamento, clip)
	prio := 1
	if cosa == "musica" {
		prio = 0
	} else if chiamata {
		prio = 2
	}
	if st == dkSbircia && prio < dk.prioSbircia {
		dk.mu.Unlock()
		return false
	}
	dk.mu.Unlock()
	// in riunione aspetta tutto tranne le chiamate, i promemoria e quello che chiedi tu
	if !chiamata && dockInRiunione() {
		return false
	}
	dk.mu.Lock()
	dk.avvisoN++
	n := dk.avvisoN
	dk.cosaSbircia, dk.prioSbircia = cosa, prio
	dk.mu.Unlock()
	if prima != nil {
		prima()
	}
	dockVai(dkSbircia)
	var chiudi func()
	chiudi = func() {
		defer guard("dock:avviso")
		dk.mu.Lock()
		ancora := dk.stato == dkSbircia && dk.avvisoN == n
		r := dk.rett
		dk.mu.Unlock()
		if !ancora {
			return
		}
		// col mouse sopra resta: magari stai per toccare "Apri"
		var p struct{ X, Y int32 }
		if ok, _, _ := dkGetCursorPos.Call(uintptr(unsafe.Pointer(&p))); ok != 0 && r.Dentro(p.X, p.Y, 4) {
			time.AfterFunc(1200*time.Millisecond, chiudi)
			return
		}
		dockChiudi()
	}
	time.AfterFunc(durata, chiudi)
	return true
}

// dockRiposiziona: la pagina ha cambiato misura (pannello aperto o chiuso) o è cambiata un'impostazione.
func dockRiposiziona() {
	dk.mu.Lock()
	st := dk.stato
	dk.mu.Unlock()
	if st != dkNascosto {
		dockVai(st)
	}
}

// dockTrascinaPallino: l'isola segue il mouse finché tieni premuto, poi va nel posto del bordo più
// vicino (lati e angoli). Senza movimento è un clic: apre l'isola e la tiene aperta.
// Gira fuori dal filo della finestra (la muove con SetWindowPos asincrona).
func dockTrascinaPallino() {
	if !dk.trascina.CompareAndSwap(false, true) {
		return
	}
	defer dk.trascina.Store(false)
	dk.mu.Lock()
	h, r, st := dk.hwnd, dk.rett, dk.stato
	dk.mu.Unlock()
	if h == 0 {
		return
	}
	var p0 struct{ X, Y int32 }
	dkGetCursorPos.Call(uintptr(unsafe.Pointer(&p0)))
	dx, dy := p0.X-r.L, p0.Y-r.T
	mosso := false
	inizio := time.Now()
	monOra, _, _ := dkMonitorFromPt.Call(uintptr(uint32(p0.X))|uintptr(uint32(p0.Y))<<32, 2)
	scalaOra := 0.0
	for _, s := range dkSchermi() {
		if s.h == monOra {
			scalaOra = s.scala
		}
	}
	scala0 := scalaOra          // la scala dello schermo dove è partito il clic
	for i := 0; i < 4000; i++ { // al massimo 60 secondi
		if v, _, _ := dkGetAsyncKey.Call(tastoSinistro()); v&0x8000 == 0 {
			break
		}
		var p struct{ X, Y int32 }
		dkGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
		// da aperta serve un movimento più deciso (12 px): un clic con la mano che trema un po'
		// non deve far rientrare l'isola (Sergio: "clicco e si chiude")
		// fix331-balla (fin331-14): la soglia segue la scala (6 px veri al 175% erano 3,4 punti: un clic
		// con la mano che si muove appena diventava un trascinamento)
		soglia := int32(math.Round(6 * math.Max(1, scala0)))
		if st != dkFilo {
			soglia = int32(math.Round(12 * math.Max(1, scala0)))
		}
		if !mosso && (abs32(p.X-p0.X) > soglia || abs32(p.Y-p0.Y) > soglia) {
			mosso = true
			if st != dkFilo {
				// da aperta si trascina piccola
				dockVai(dkFilo)
				time.Sleep(280 * time.Millisecond)
				dk.mu.Lock()
				r = dk.rett
				dk.mu.Unlock()
				dx, dy = r.Larg()/2, r.Alt()/2
			}
		}
		if mosso {
			// entrata in uno schermo con un'altra scala: la finestra prende subito la misura di lì
			if m, _, _ := dkMonitorFromPt.Call(uintptr(uint32(p.X))|uintptr(uint32(p.Y))<<32, 2); m != monOra {
				monOra = m
				for _, s := range dkSchermi() {
					if s.h == m && s.scala != scalaOra {
						scalaOra = s.scala
						r = dockTrascinaSuSchermo(s, p.X, p.Y)
						dx, dy = r.Larg()/2, r.Alt()/2
					}
				}
			}
			// SWP_NOSIZE|SWP_NOZORDER|SWP_NOACTIVATE|SWP_ASYNCWINDOWPOS
			dkSetWindowPos.Call(h, 0, uintptr(p.X-dx), uintptr(p.Y-dy), 0, 0, 0x1|0x4|0x10|0x4000)
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !mosso {
		// tenuta premuta (più di 0,7 secondi senza muoverla) in Gaming: clip degli ultimi momenti (quanti li sceglie Windows, vedi dockClipSecondi)
		// solo dall'isola piccola e con un gioco davanti: un clic lento altrove apre l'isola
		if st == dkFilo && time.Since(inizio) >= 700*time.Millisecond && !officeMode() && dockImp().Fa("clip") && gameInFront() {
			go dockClip()
			return
		}
		dockApri(true)
		return
	}
	var p struct{ X, Y int32 }
	dkGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	// fix331-balla (fin331-14): un movimento piccolo (meno di 32 punti) vale come clic: l'isola non
	// cambia posto né schermo (a destra, con un altro schermo accanto, il mouse passava di là e
	// l'isola si attaccava all'altro schermo)
	if lim := int32(math.Round(32 * math.Max(1, scala0))); abs32(p.X-p0.X) < lim && abs32(p.Y-p0.Y) < lim {
		dockApri(true)
		return
	}
	cx, cy := p.X-dx+r.Larg()/2, p.Y-dy+r.Alt()/2
	m, _, _ := dkMonitorFromPt.Call(uintptr(uint32(cx))|uintptr(uint32(cy))<<32, 2)
	area := dock.Rett{}
	n, nome := 0, ""
	for i, s := range dkSchermi() {
		if s.h == m {
			area, n, nome = s.lavoro, i, s.nome
		}
	}
	if area.Larg() == 0 {
		dockVai(dkFilo)
		return
	}
	posto := dock.AttaccaIsola(area, cx, cy)
	uff := officeMode() // fuori da dockSalva: dentro c'è già setMu
	prima := dockImp()
	im := dockSalvaAvvisa(func(im *dock.Impostazioni) {
		b := &im.Gaming
		if uff {
			b = &im.Ufficio
		}
		b.Posto, b.Schermo, b.SchermoNome = posto, n, nome
	})
	dk.mu.Lock()
	dk.fisso = false
	dk.mu.Unlock()
	dockDopoCambio(prima, im) // rimanda le impostazioni all'isola (il posto nuovo) e la rimette lì
}

// dockTrascinaSuSchermo: durante il trascinamento l'isola piccola entra in uno schermo con un'altra
// scala (portatile al 150%, monitor al 100%): la finestra prende la misura giusta per quello schermo,
// centrata sul mouse, e la pagina il suo pezzo. Senza, l'isola restava tagliata (o con un bordo
// vuoto che prende i clic) fino al rilascio.
func dockTrascinaSuSchermo(s dkSchermo, cx, cy int32) dock.Rett {
	dk.mu.Lock()
	w, h := dk.wv, dk.hwnd
	m, ok := dk.mis[dkFilo]
	dk.mu.Unlock()
	if !ok {
		m = dkMisureBase[dkFilo]
	}
	pw, ph := int32(math.Ceil(m[0]*s.scala)), int32(math.Ceil(m[1]*s.scala))
	r := dock.Rett{L: cx - pw/2, T: cy - ph/2}
	r.R, r.B = r.L+pw, r.T+ph
	if w == nil || h == 0 {
		return r
	}
	im := dockImp()
	b, _ := dockBarra(im)
	e := s.tutto // mentre la trascini la pagina copre tutto lo schermo: l'isola ci sta sempre
	js, _ := json.Marshal(map[string]interface{}{"stato": dkFilo, "posto": b.Posto, "lato": b.Posto, "prima": dkFilo,
		"fin": []int32{r.L - e.L, r.T - e.T, pw, ph}})
	w.Dispatch(func() {
		webview2.VistaBarra(w, e.L-r.L, e.T-r.T, e.Larg(), e.Alt(), false)
		dkSetWindowPos.Call(h, 0, uintptr(r.L), uintptr(r.T), uintptr(pw), uintptr(ph), 0x4|0x10) // SWP_NOZORDER|SWP_NOACTIVATE
		webview2.VistaBarra(w, e.L-r.L, e.T-r.T, e.Larg(), e.Alt(), true)
		w.Eval("window.dock && window.dock.stato && window.dock.stato(" + string(js) + ");")
	})
	return r
}

func abs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

// ------------------------------------------------------------------ tasto rapido

// dockTastoLoop: Ctrl+Alt+B in un filo suo (i messaggi del tasto arrivano al filo, senza finestra).
func dockTastoLoop() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dk.mu.Lock()
	dk.tastoFilo = windows.GetCurrentThreadId()
	dk.mu.Unlock()
	// finito il ciclo il filo torna a Go e può fare altro: stopDock non gli deve più mandare WM_QUIT
	defer func() {
		dk.mu.Lock()
		dk.tastoFilo = 0
		dk.mu.Unlock()
	}()
	// MOD_ALT|MOD_CONTROL|MOD_NOREPEAT, 'B'
	r, _, _ := dkRegisterHotKey.Call(0, 0xD0C, 0x1|0x2|0x4000, 'B')
	dk.mu.Lock()
	dk.tastoOK, dk.tastoNoto = r != 0, true
	dk.mu.Unlock()
	emitRaw("onDock", dockInfo()) // le Impostazioni già aperte scrivevano "non si sa ancora"
	if r == 0 {
		scriviAvvio("Tasso Dock: Ctrl+Alt+B lo usa già un altro programma")
		return
	}
	defer dkUnregHotKey.Call(0, 0xD0C)
	var m ovMsg
	for {
		g, _, _ := dkGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(g) <= 0 {
			return
		}
		if m.message == 0x0312 && m.wParam == 0xD0C { // WM_HOTKEY
			go func() {
				defer guard("dock:tasto")
				dockTasto()
			}()
		}
	}
}

// ------------------------------------------------------------------ per le Impostazioni di Tasso

// dockInfo: lo stato del Dock per la scheda "Tasso Dock" delle Impostazioni.
func dockInfo() map[string]interface{} {
	im := dockImp()
	dk.mu.Lock()
	errore, motivo, stato := dk.errore, dk.motivo, dk.stato
	var tastoOK interface{} // nil finché non si sa (il tasto si registra 2 secondi dopo l'avvio)
	if dk.tastoNoto {
		tastoOK = dk.tastoOK
	}
	dk.mu.Unlock()
	var schermi []map[string]interface{}
	sc := dkSchermi()
	for i, s := range sc {
		// altCss: l'altezza utile in pixel CSS (con la scala di quello schermo), per le grandezze
		// che sullo schermo dell'isola non cambiano niente; nome: \\.\DISPLAYn
		alt := float64(s.lavoro.Alt())
		if s.scala > 0 {
			alt /= s.scala
		}
		schermi = append(schermi, map[string]interface{}{"n": i, "principale": s.princ, "larg": s.tutto.Larg(), "alt": s.tutto.Alt(),
			"altCss": math.Round(alt), "nome": s.nome, "x": s.tutto.L, "y": s.tutto.T})
	}
	// il numero dello schermo come è adesso (lo schermo si cerca per nome): la pagina segna quello giusto
	nomiSc := make([]string, len(sc))
	for i, s := range sc {
		nomiSc[i] = s.nome
	}
	dock.SchermoAdesso(&im.Gaming, nomiSc)
	dock.SchermoAdesso(&im.Ufficio, nomiSc)
	eco := dockEcoStato()
	ha := func(id string) bool { return eco != nil && eco.Ha(id) }
	installati := map[string]bool{}
	for _, id := range dock.TassoTogliibili {
		installati[id] = ha(id)
	}
	return map[string]interface{}{
		"imp": im, "errore": errore, "motivo": motivo, "tastoOK": tastoOK, "stato": stato,
		"tassoInstallati": installati, "postiMie": dock.PostiPerMie(im, ha), "postiIsola": dock.PostiIsola,
		"schermi": schermi, "avvisi": dockAvvisiStato(), "app": dock.Apps,
		"mieApp": dockMieApp(im), "posti": dock.Posti, "colori": dock.ColoriIsola,
		"strumentiGaming": dock.StrumentiGaming, "strumentiUfficio": dock.StrumentiUfficio,
	}
}

// dockImposta: cambia le impostazioni del Dock (dalle Impostazioni di Tasso o dal Dock stesso).
// Le scelte arrivano come JSON delle impostazioni intere; i valori fuori dai limiti si correggono.
func dockImposta(js string) string {
	var nuove dock.Impostazioni
	if err := json.Unmarshal([]byte(js), &nuove); err != nil {
		return "Impostazioni non valide."
	}
	prima := dockImp()
	// lo schermo si ricorda anche per nome: il confronto si fa col numero di ADESSO dello schermo
	// salvato (cercato per nome), quello che la pagina vede; regole in dock.NomeSchermoScelto
	var nomi []string
	for _, s := range dkSchermi() {
		nomi = append(nomi, s.nome)
	}
	for _, c := range []struct{ n, p *dock.Barra }{{&nuove.Gaming, &prima.Gaming}, {&nuove.Ufficio, &prima.Ufficio}} {
		c.n.SchermoNome = dock.NomeSchermoScelto(*c.n, *c.p, nomi)
	}
	nuove.MieApp = dock.TieniMieApp(nuove.MieApp, prima.MieApp) // un programma nuovo solo da "Aggiungi"
	// i promemoria li cambiano solo le loro azioni (aggiungi, togli, scattato): una copia vecchia
	// della pagina non deve farne tornare uno già suonato o sparire uno appena aggiunto
	im, salvato := dockSalvaEsito(func(im *dock.Impostazioni) { pm := im.Promemoria; *im = nuove; im.Promemoria = pm })
	dockDopoCambio(prima, im)
	return salvatoOk(salvato) // fin331-15: con il disco pieno lo dice, invece di "ok"
}

// dockDopoCambio: aggiorna la finestra e le due pagine dopo un cambio delle impostazioni.
func dockDopoCambio(prima, im dock.Impostazioni) {
	dockManda("imp", dockBoot())
	emitRaw("onDock", dockInfo())
	dockFzColoreGioco(im) // "Colore per gioco" scelto o tolto durante la partita: l'isola cambia subito
	if im.Fa("mirino") {
		startMirino() // 3.3.4: se la sua finestra non era nata si riprova adesso (se c'è già non fa niente)
	}
	if (!prima.Fa("sconti") && im.Fa("sconti")) || (!prima.Fa("gratis") && im.Fa("gratis")) {
		negoziSveglia() // appena accesi: la prima lettura (o il motivo per cui non arriva) subito
	}
	// le notifiche si leggono solo se le hai accese e l'isola non l'hai nascosta tu (non per film o giochi)
	vuole := im.AvvisiSi && !im.Nascosta
	primaVoleva := prima.AvvisiSi && !prima.Nascosta
	if vuole != primaVoleva {
		if vuole {
			dockAvvisiAvvia()
		} else {
			dockAvvisiFerma() // svuota anche la lista degli avvisi in memoria
		}
	}
	dk.mu.Lock()
	st := dk.stato
	dk.mu.Unlock()
	switch {
	case im.Nascosta && st != dkNascosto:
		dockVai(dkNascosto)
	case !im.Nascosta && st == dkNascosto:
		dockGuardaDavanti()
		dk.mu.Lock()
		motivo := dk.motivo
		dk.mu.Unlock()
		if motivo == "" {
			dockVai(dockStatoChiuso(im))
		}
	case st == dkFilo || st == dkPallino:
		dockVai(dockStatoChiuso(im)) // stile, lato o schermo cambiati
	case st == dkSbircia:
		// un messaggio è aperto (per esempio un promemoria, salvato come visto proprio adesso):
		// resta aperto, si rimette solo al posto giusto; si chiude da solo quando ha finito
		dockRiposiziona()
	default:
		dockRiposiziona()
	}
}

// dockTemaCambiato: Tasso ha cambiato tema o modalità (la barra "come Tasso" cambia insieme).
func dockTemaCambiato() {
	dockManda("imp", dockBoot())
	dockRiposiziona()
}

// dockRicaricaLingua: dopo un cambio di lingua l'isola ricarica la pagina con testi e date nuovi.
func dockRicaricaLingua() {
	dk.mu.Lock()
	w := dk.wv
	dk.mu.Unlock()
	if w == nil {
		return
	}
	// Caccia ⚪-6 (3.3.2): ogni Init resta nella finestra per sempre (~1 MB di testi a ogni cambio di lingua).
	// Dopo dkMaxInitLingua cambi la finestra dell'isola si rifà da capo (come dopo una caduta, ma senza
	// contare come tentativo fallito): la finestra nuova ha un solo Init, con la lingua di adesso.
	if dkInitLingua.Add(1) > dkMaxInitLingua {
		dkRifaiPerLingua.Store(true)
		w.Destroy()
		return
	}
	b, _ := json.Marshal(dockBoot())
	js := "window.__DOCK_BOOT__ = " + string(b) + "; window.__TASSO_I18N__ = " + uiDictJSON() + ";"
	w.Dispatch(func() {
		w.Init(js)
		w.SetHtml(dockPagina())
	})
}

// dkInitLingua: quanti Init di lingua ha la finestra dell'isola di adesso; dkRifaiPerLingua: la finestra
// è stata chiusa apposta per il cambio di lingua (il ciclo la rifà subito, senza contarla come caduta).
const dkMaxInitLingua = 3

var (
	dkInitLingua     atomic.Int32
	dkRifaiPerLingua atomic.Bool
	// P95: finestra dell'isola chiusa apposta dopo la caduta del processo grafico (non è una caduta);
	// dkGpuRifatta: quando è successo l'ultima volta (UnixNano), per farlo al massimo ogni 10 minuti
	dkRifaiPerGPU atomic.Bool
	dkGpuRifatta  atomic.Int64
	// dkVetroVisto: l'ultimo esito del vetro scritto in avvio.txt (così la stessa riga non si ripete)
	dkVetroVisto atomic.Value
)

// dockPagina: ui/dock.html con i caratteri di Tasso (le @font-face di ui/index.html, già nell'exe):
// così la barra usa le stesse scritte della finestra senza una seconda copia dei caratteri.
func dockPagina() string {
	var f strings.Builder
	for _, riga := range strings.Split(indexHTML[:min(len(indexHTML), 4<<20)], "\n") {
		if strings.HasPrefix(riga, "@font-face{font-family:'Tasso") {
			f.WriteString(riga)
			f.WriteString("\n")
		}
	}
	return strings.Replace(dockHTML, "/*FONTS*/", f.String(), 1)
}

var dkGetSysMetrics = user32.NewProc("GetSystemMetrics")

// tastoSinistro: il tasto principale del mouse (con i tasti invertiti per i mancini è il destro).
func tastoSinistro() uintptr {
	if v, _, _ := dkGetSysMetrics.Call(23); v != 0 { // SM_SWAPBUTTON
		return 0x02 // VK_RBUTTON
	}
	return 0x01 // VK_LBUTTON
}

// La tastiera nell'isola (promemoria, note, città del meteo, indirizzo di un sito). L'isola di solito
// non si attiva mai: il gioco o il programma davanti resta attivo. Quando si tocca un campo di testo
// la pagina chiede la tastiera; quando il campo perde il fuoco (o l'isola si chiude) la ridà alla
// finestra che c'era prima.
var (
	dkSetWindowLong = user32.NewProc("SetWindowLongPtrW")
	dkSetFg         = user32.NewProc("SetForegroundWindow")
	dkIsWindow      = user32.NewProc("IsWindow")
	dkTastieraPrima uintptr // la finestra attiva prima che l'isola prendesse la tastiera
	dkTastieraSi    bool    // solo sul filo della finestra (Dispatch)
)

func dockTastiera(on bool) {
	dk.mu.Lock()
	w, h := dk.wv, dk.hwnd
	aperto := dk.stato == dkAperto
	dk.mu.Unlock()
	if w == nil || h == 0 {
		return
	}
	w.Dispatch(func() {
		if on { // ricontrollo sul filo della finestra: se nel frattempo si è chiusa, niente tastiera
			dk.mu.Lock()
			aperto = dk.stato == dkAperto
			dk.mu.Unlock()
		}
		dockTastieraSulFilo(w, h, on && aperto)
	})
}

func dockTastieraSulFilo(w webview2.WebView, h uintptr, on bool) {
	const gwlExStyle = ^uintptr(19) // GWL_EXSTYLE = -20
	const noActivate = 0x08000000   // WS_EX_NOACTIVATE
	if on == dkTastieraSi {
		return
	}
	dkTastieraSi = on
	ex, _, _ := dkGetWindowLong.Call(h, gwlExStyle)
	if on {
		fg, _, _ := dkGetFg.Call()
		if fg != h {
			dkTastieraPrima = fg
		}
		webview2.PermettiFuoco(w, true)
		dkSetWindowLong.Call(h, gwlExStyle, ex&^noActivate)
		dkSetFg.Call(h)
		return
	}
	webview2.PermettiFuoco(w, false)
	dkSetWindowLong.Call(h, gwlExStyle, ex|noActivate)
	prima := dkTastieraPrima
	dkTastieraPrima = 0
	if fg, _, _ := dkGetFg.Call(); fg == h && prima != 0 {
		if ok, _, _ := dkIsWindow.Call(prima); ok != 0 {
			dkSetFg.Call(prima) // la tastiera torna al gioco o al programma di prima
		}
	}
}

func absI32(x int32) int32 {
	if x < 0 {
		return -x
	}
	return x
}

// dockVetroEsito (P95): se vetro o fondo trasparente dell'isola non sono riusciti lo scrive in
// avvio.txt (una volta per esito, non a ogni apertura).
func dockVetroEsito(e string) {
	prima, _ := dkVetroVisto.Load().(string)
	if e == prima {
		return
	}
	dkVetroVisto.Store(e)
	if e != "" {
		scriviAvvio("Tasso Dock: trasparenza non riuscita (" + e + ")")
	} else if prima != "" {
		scriviAvvio("Tasso Dock: trasparenza di nuovo a posto")
	}
}

// G7-1: se WebView2 rifiuta una pagina data con SetHtml (finestra di Tasso o isola), avvio.txt lo
// dice (prima la finestra restava bianca senza nessuna riga). Il messaggio per l'utente nella finestra
// principale è del lotto A (main.go).
func init() {
	webview2.SuErroreNavigazione(func(hr uint32) {
		scriviAvvio(fmt.Sprintf("WebView2: la pagina non è stata caricata (NavigateToString %08x)", hr))
		avvisaFinestraNonAperta(hr) // G7-1: unione dei lotti A e D (agisce solo per la finestra principale)
	})
}
