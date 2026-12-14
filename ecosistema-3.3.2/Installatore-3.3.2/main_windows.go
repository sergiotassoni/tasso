// Tasso Setup: installatore unico dell'Ecosistema Tasso (Tasso Gaming, Tasso Ufficio,
// Tasso Zip, Tasso PDF). Lo stesso codice, compilato con -tags disinstallatore,
// diventa "Disinstalla Tasso.exe".
package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/webviewloader"
	"golang.org/x/sys/windows"

	"tassosetup/installa"
	"tassosetup/pacco"
	"tassosetup/testi"
	"tassosetup/ui"
)

// Pagina Microsoft del WebView2 Runtime: si apre SOLO se l'utente risponde Sì.
const paginaWebView2 = "https://go.microsoft.com/fwlink/p/?LinkId=2124703"

// nomeMutex: una sola copia di Tasso Setup alla volta (anche con l'aggiornamento silenzioso).
const nomeMutex = "Global\\TassoSetup" // Global: una sola copia anche con più utenti collegati (cartella di lavoro comune)

var (
	finestra webview2.WebView
	lingua   atomic.Value // string
	inCorso  atomic.Bool  // installazione o disinstallazione in corso
	// tassoPulito: Tasso ha già tolto le sue cose (goPreparaDisinstalla)
	tassoPulito atomic.Bool
	// tuttoToltoPulito: la disinstallazione ha tolto tutto, senza file rimasti: all'uscita va via
	// anche la cartella di lavoro dell'installatore (%ProgramData%\TassoSetup, vedi togliCartellaLavoro)
	tuttoToltoPulito atomic.Bool
	// avvisiTasso: le righe TOGLI-AVVISO di Tasso --togli-silenzioso (pagina finale)
	avvisiMu    sync.Mutex
	avvisiTasso []string
	annullaMu   sync.Mutex
	annullaFn   context.CancelFunc
	elenco      *installa.Elenco
	errElenco   error
	reg         = registroWin{}
	modoDisins  bool
	baseDisins  string
	// --scegli=gaming,ufficio: nel disinstallatore sono già spuntati solo questi (lo usa
	// "Togli Tasso dal PC" dentro Tasso). Si possono sempre cambiare.
	preScelti []installa.Componente
	// cartellaLav: la cartella protetta per diario e dati della WebView2 ("" = %TEMP%, come prima)
	cartellaLav string
)

func L() string {
	if l, ok := lingua.Load().(string); ok && l != "" {
		return l
	}
	return "en"
}

// codiceUscita: il codice con cui main esce dopo aver fatto le sue pulizie (fix WebView2 3.3.2:
// finestra che non si apre = errore, non 0).
var codiceUscita int

func main() {
	// registrato per primo: gira per ultimo, dopo tutte le altre pulizie di main
	defer func() {
		if codiceUscita != 0 {
			os.Exit(codiceUscita)
		}
	}()
	protezioneAvvio()
	cartellaLav = cartellaLavoro() // %ProgramData%\TassoSetup, solo gli amministratori la cambiano
	if cartellaLav != "" {
		installa.ImpostaDiario(filepath.Join(cartellaLav, installa.NomeDiario))
	} else {
		installa.ImpostaDiario(filepath.Join(os.TempDir(), installa.NomeDiario))
		installa.Diario("cartella protetta per il diario non disponibile: uso %%TEMP%%")
	}
	installa.Diario("---- Tasso Setup avviato (%s, %s), argomenti %q", versioneSetup(), buildInterna, os.Args[1:])
	modoDisins = !pacco.Pieno
	lingua.Store(testi.DaWindows(linguaWindows()))
	// Aggiornamento silenzioso chiesto da Tasso (aggiorna_windows.go): niente pagine, esce con 0/1/2.
	silenzioso, solo, riapri := false, false, false
	for _, a := range os.Args[1:] {
		switch a {
		case argAggiornaSilenzioso:
			silenzioso = true
		case argSoloControlla:
			solo = true
		case argRiapriTasso:
			riapri = true
		}
	}
	if silenzioso {
		os.Exit(aggiornaSilenzioso(solo, riapri))
	}
	for _, a := range os.Args[1:] {
		if a == "--disinstalla" {
			modoDisins = true
		}
		if v, ok := strings.CutPrefix(a, "--scegli="); ok {
			if cc, err := installa.Normalizza(componenti(strings.Split(v, ","))); err == nil {
				preScelti = cc
			}
		}
	}
	// Installazione o disinstallazione silenziosa (/S, /s, /silent, --silenzioso: Microsoft Store):
	// niente pagine, esce con 0, 1, 1603, 1618 o 3010 (silenzioso_windows.go).
	if argomentiSilenziosi(os.Args[1:]) {
		if modoDisins {
			os.Exit(disinstallaSilenziosa())
		}
		os.Exit(installaSilenziosa())
	}

	// una sola copia alla volta
	mn, _ := windows.UTF16PtrFromString(nomeMutex)
	h, err := windows.CreateMutex(nil, true, mn)
	if err == windows.ERROR_ALREADY_EXISTS || err == windows.ERROR_ACCESS_DENIED || h == 0 {
		// un'altra copia c'è già (anche di un altro utente, o un mutex che non posso aprire): se la sua
		// finestra è qui la porto davanti, altrimenti lo dico. Mai chiudere senza dire niente.
		if h != 0 {
			windows.CloseHandle(h)
		}
		installa.Diario("Tasso Setup è già aperto (mutex: %v)", err)
		if !portaDavanti() {
			tit, _ := windows.UTF16PtrFromString(testi.T(L(), "titolo"))
			txt, _ := windows.UTF16PtrFromString(testi.T(L(), "gia_aperto"))
			const mbOK, mbIconInformation = 0x0, 0x40
			_, _ = windows.MessageBox(0, txt, tit, mbOK|mbIconInformation)
		}
		return
	}
	if h != 0 {
		defer windows.CloseHandle(h)
	}

	if modoDisins {
		me, _ := os.Executable()
		baseDisins = filepath.Dir(me)
		if st, _ := installa.LeggiStato(baseDisins); st == nil {
			if b, ok := installa.Installato(reg); ok {
				baseDisins = b
			}
		}
		if st, _ := installa.LeggiStato(baseDisins); st != nil && testi.Valida(st.Lingua) {
			lingua.Store(st.Lingua)
		}
	} else {
		elenco, errElenco = installa.LeggiElenco(pacco.Sorgente())
		if b, ok := installa.Installato(reg); ok {
			if st, _ := installa.LeggiStato(b); st != nil && testi.Valida(st.Lingua) {
				lingua.Store(st.Lingua)
			}
		}
		// la lingua di adesso (scelta magari dopo, nelle Impostazioni di Tasso) vince su quella
		// dell'installazione: aggiornando dalla finestra non torna quella vecchia. Vale anche se Tasso
		// è stato tolto tenendo i dati: la lingua scelta è rimasta apposta (sorpresa-11).
		if l := conUtenteSessione(&installa.Installatore{Registro: reg}).LeggiLingua(); testi.Valida(l) {
			lingua.Store(l)
		}
	}

	// WebView2 Runtime: senza non si può mostrare la pagina. Spiego e offro il collegamento
	// di Microsoft solo se l'utente lo chiede (risponde Sì). Nessuna connessione da parte nostra.
	if v, err := webviewloader.GetInstalledVersion(); err != nil || v == "" {
		tit, _ := windows.UTF16PtrFromString(testi.T(L(), "wv2_titolo"))
		txt, _ := windows.UTF16PtrFromString(testi.T(L(), "wv2_testo"))
		const mbYesNo, mbIconWarning, idYes = 0x4, 0x30, 6
		if r, _ := windows.MessageBox(0, txt, tit, mbYesNo|mbIconWarning); r == idYes {
			verbo, _ := windows.UTF16PtrFromString("open")
			url, _ := windows.UTF16PtrFromString(paginaWebView2)
			_ = windows.ShellExecute(0, verbo, url, nil, nil, 1)
		}
		return
	}

	togliDatiWebView2Vecchi(cartellaLav)
	var dati []string // le cartelle dei dati della WebView2 di tutti i tentativi
	defer func() {
		for _, d := range dati {
			togliDatiWebView2(d)
		}
		if tuttoToltoPulito.Load() {
			togliCartellaLavoro(cartellaLav)
		}
		cancellaAllUscita()
	}()

	scala := scalaSchermo()
	webview2.SuFinestra["goScegliCartella"] = true // finestra di Windows legata alla nostra
	webview2.Subito["goAnnulla"] = true
	webview2.ChiusuraHook = func() bool {
		if inCorso.Load() {
			manda("chiusura", nil)
			return true // non si chiude a metà
		}
		return false
	}
	// fix WebView2 3.3.2: al massimo 25 secondi per tentativo, poi una volta in %TEMP%; se non va
	// nemmeno così, un messaggio con il comando /S ed esco con errore (prima: finestra nera per sempre)
	w, create, err := apriWebView2(webview2.WebViewOptions{
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title:  testi.T(L(), "titolo"),
			Width:  uint(900 * scala),
			Height: uint(640 * scala),
			IconId: 2,
			Center: true,
		},
	}, true)
	dati = create
	if w == nil {
		installa.Diario("la finestra dell'installatore non si apre (%v): messaggio con il comando /S e uscita con %d", err, installa.UscitaErroreGenerico)
		finestraNonParte()
		codiceUscita = installa.UscitaErroreGenerico
		return
	}
	finestra = w
	w.SetSize(int(760*scala), int(560*scala), webview2.HintMin)
	collega(w)
	w.SetHtml(ui.Pagina())
	w.Run()
	w.Destroy()
}

// togliDatiWebView2 cancella la cartella temporanea della WebView2. I processi di WebView2
// escono un attimo dopo la finestra: riprova per circa 3 secondi.
func togliDatiWebView2(dati string) {
	for i := 0; i < 10; i++ {
		if os.RemoveAll(dati) == nil {
			break
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// scalaSchermo: 1 a 96 DPI, 1.5 a 144 DPI... (per le dimensioni delle finestre). fix331
// (sw331-16): la scala dello schermo dove c'è il mouse, cioè dove nasce la finestra; quella del
// sistema solo se Windows non la sa dire (prima: principale al 100% e setup aperto su un 4K al
// 200% dava una finestra grande la metà).
func scalaSchermo() float64 {
	if s := webview2.ScalaSchermoMouse(); s >= 1 {
		return s
	}
	scala := 1.0
	if procGetDpiForSystem.Find() == nil {
		if dpi, _, _ := procGetDpiForSystem.Call(); dpi >= 96 {
			scala = float64(dpi) / 96
		}
	}
	return scala
}

// portaDavanti: porta davanti la finestra di Tasso Setup già aperta; false se qui non c'è (per
// esempio è aperta da un altro utente collegato). Cerca la classe della finestra della WebView2
// ("webview", third_party/go-webview2/webview.go) con il titolo: una cartella di Esplora file che
// si chiama "Tasso Setup" non conta.
func portaDavanti() bool {
	cl, _ := windows.UTF16PtrFromString("webview")
	tit, _ := windows.UTF16PtrFromString(testi.T(L(), "titolo"))
	if hw, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(cl)), uintptr(unsafe.Pointer(tit))); hw != 0 {
		procSetForegroundWindow.Call(hw)
		return true
	}
	return false
}

// manda un evento alla pagina: window.TS.<nome>(dati).
func manda(nome string, dati any) {
	w := finestra
	if w == nil {
		return
	}
	b, err := json.Marshal(dati)
	if err != nil {
		return
	}
	js := "window.TS && TS." + nome + " && TS." + nome + "(" + string(b) + ")"
	w.Dispatch(func() { w.Eval(js) })
}

func componenti(ss []string) []installa.Componente {
	out := make([]installa.Componente, 0, len(ss))
	for _, s := range ss {
		out = append(out, installa.Componente(s))
	}
	return out
}

func nuovoInstallatore() *installa.Installatore {
	return conUtenteSessione(&installa.Installatore{Sorgente: pacco.Sorgente(), Elenco: elenco, Registro: reg,
		CreaCollegamento: creaCollegamento, TogliFile: togliFile, CancellaAlRiavvio: cancellaAlRiavvio,
		PreparaCartella: preparaCartellaTasso})
}

// versioneSetup: la versione dell'ecosistema dentro questo installatore (per il diario).
func versioneSetup() string {
	if !pacco.Pieno {
		return "disinstallatore"
	}
	if e, err := installa.LeggiElenco(pacco.Sorgente()); err == nil {
		return e.Versione
	}
	return "?"
}

func collega(w webview2.WebView) {
	_ = w.Bind("goAvvio", func() map[string]any {
		var lingue []map[string]string
		for _, l := range testi.Lingue {
			lingue = append(lingue, map[string]string{"codice": l.Codice, "nome": l.Nome})
		}
		cartella := installa.CartellaPredefinita(programFiles())
		var st *installa.Stato
		if modoDisins {
			cartella = baseDisins
			st, _ = installa.LeggiStato(baseDisins)
		} else if b, ok := installa.Installato(reg); ok {
			if s, _ := installa.LeggiStato(b); s != nil {
				st, cartella = s, b
			}
		}
		var comp []map[string]any
		for _, c := range installa.TuttiComponenti {
			p := installa.ProgrammaDi(c)
			if !modoDisins && elenco != nil && elenco.Prog(p) == nil {
				continue // non incorporato in questo installatore
			}
			inst := ""
			if st != nil {
				for _, x := range st.Componenti {
					if x == c {
						inst = st.Programmi[p].Versione
						if inst == "" {
							inst = "?"
						}
					}
				}
			}
			// già installato in una versione più nuova di quella di questo installatore: non si
			// spunta e non si sostituisce (mai tornare indietro, come l'aggiornamento silenzioso)
			piuNuovo := ""
			if st != nil && !modoDisins && elenco != nil && inst != "" {
				if ep := elenco.Prog(p); ep != nil && installa.PiuNuova(versioneInstallata(st, p), ep.Versione) {
					piuNuovo = versioneInstallata(st, p)
				}
			}
			comp = append(comp, map[string]any{"id": c, "installato": inst, "piuNuovo": piuNuovo})
		}
		var installata any
		if st != nil {
			// aggiornamento: la casella del Desktop parte spuntata se i collegamenti lì ci sono già
			// vecchio: questo installatore è più vecchio dell'ecosistema installato (avviso)
			vecchio := !modoDisins && elenco != nil && installa.PiuNuova(st.Versione, elenco.Versione)
			installata = map[string]any{"versione": st.Versione, "componenti": st.Componenti,
				"desktop": installa.DesktopUsato(st, desktopPubblico()), "vecchio": vecchio}
		}
		ver := ""
		if elenco != nil {
			ver = elenco.Versione
		} else if st != nil {
			ver = st.Versione
		}
		modo := "installa"
		if modoDisins {
			modo = "disinstalla"
		}
		pre := []installa.Componente{}
		if modoDisins {
			pre = append(pre, preScelti...)
		}
		return map[string]any{"modo": modo, "lingua": L(), "lingue": lingue, "testi": testi.Dizionario,
			"componenti": comp, "cartella": cartella, "installata": installata, "versione": ver, "preScelti": pre,
			"vuoto": !modoDisins && (elenco == nil || errElenco != nil),
			// "Come ti chiami?": il nome già salvato (reinstallando o aggiornando dalla finestra), per riempire il campo
			"nome": conUtenteSessione(&installa.Installatore{Registro: reg}).LeggiNome()}
	})
	_ = w.Bind("goLingua", func(l string) bool {
		if testi.Valida(l) {
			lingua.Store(l)
			w.SetTitle(testi.T(l, "titolo"))
			return true
		}
		return false
	})
	// goNomeControlla: Go decide se il nome va bene (la pagina lo chiede quando premi Avanti nel
	// passo "Come ti chiami?"). Restituisce il nome pulito, il codice dell'errore ("" = va bene) e
	// il simbolo che non va.
	_ = w.Bind("goNomeControlla", func(scritto string) map[string]any {
		n := installa.PulisciNome(scritto)
		c, sim := installa.ControllaNome(n)
		return map[string]any{"nome": n, "errore": c, "simbolo": sim}
	})
	_ = w.Bind("goControllaCartella", func(p string, cc []string) map[string]any {
		p = strings.TrimSpace(p)
		out := map[string]any{"errore": ""}
		if err := installa.ControllaCartellaWin(p, cartellaWindows()); err != nil {
			var ec *installa.ErroreCartella
			if errors.As(err, &ec) {
				out["errore"] = ec.Codice
			} else {
				out["errore"] = installa.ErrCartCaratteri
			}
			return out
		}
		// Tasso va sempre in una cartella sua (...\Tasso): vedi installa.CartellaDedicata
		p = filepath.Clean(installa.CartellaDedicata(p, infoCartella))
		out["cartella"] = p
		scelti, _ := installa.Normalizza(componenti(cc))
		// lo spazio di quello che si copierà davvero: i programmi già più nuovi restano come sono
		// (come in goInstalla) e non devono bloccare "Avanti" su un disco quasi pieno
		st, _ := installa.LeggiStato(p)
		serve := installa.SpazioNecessario(elenco, st, scelti, versioneTasso(p))
		out["percorsi"] = map[string]string{
			"tasso": installa.CartellaDi(p, installa.ProgTasso),
			"zip":   installa.CartellaDi(p, installa.ProgZip),
			"pdf":   installa.CartellaDi(p, installa.ProgPDF),
		}
		out["serve"] = serve
		out["libero"] = spazioLibero(p)
		out["fuoriProgrammi"] = !installa.DentroProgrammi(p, programFiles())
		if out["fuoriProgrammi"] == true {
			// fuori da Programmi: si usa solo una cartella che nessun utente normale può cambiare
			s := sicurezzaCartella(p)
			if _, err := installa.DecidiCartellaSicura(s); err != nil && !installa.InfoCartellaDisco(p).DiTasso {
				out["errore"] = installa.ErrCartNonSicura
				var ec *installa.ErroreCartella
				if errors.As(err, &ec) {
					out["errore"] = ec.Codice
				}
			}
			out["senzaPermessi"] = s.SenzaPermessi // avviso: chiunque può cambiare i file
		}
		return out
	})
	_ = w.Bind("goScegliCartella", func(attuale, titolo string) string {
		return scegliCartella(uintptr(w.Window()), attuale, titolo)
	})
	_ = w.Bind("goProgrammiAperti", func(base string, cc []string) []string {
		var nomi []string
		visti := map[string]bool{}
		for _, a := range programmiAperti(filepath.Clean(base), componenti(cc)) {
			if !visti[a.nome] {
				visti[a.nome] = true
				nomi = append(nomi, a.nome)
			}
		}
		return nomi
	})
	// goPreparaDisinstalla: prima di chiudere gli altri programmi, se va via Tasso chiudo SOLO Tasso
	// e gli chiedo di togliere le sue cose (Tasso.exe --togli-silenzioso). Se rifiuta (un gioco
	// tradotto è aperto, la modalità riunione è accesa...) lo riapro e mi fermo: Zip e PDF restano
	// aperti, niente è stato tolto. "ok", "chiuso" (Tasso non si chiude) o il motivo del rifiuto.
	_ = w.Bind("goPreparaDisinstalla", func(cc []string) map[string]any {
		st, _ := installa.LeggiStato(baseDisins)
		if !modoDisins || len(preScelti) > 0 || !installa.TogliTasso(st, componenti(cc)) {
			return map[string]any{"ok": true}
		}
		// mentre Tasso toglie le sue cose (anche minuti) la X non chiude l'installatore (ChiusuraHook)
		if !inCorso.CompareAndSwap(false, true) {
			return map[string]any{"ok": false, "codice": "dis_gia_in_corso"}
		}
		defer inCorso.Store(false)
		eraAperto := tassoGira(baseDisins)
		if eraAperto && !chiudiProgrammi(baseDisins, []installa.Componente{installa.Gaming, installa.Ufficio}) {
			return map[string]any{"ok": false, "chiuso": false}
		}
		avvisi, err := pulisciTasso(baseDisins)
		if err != nil {
			installa.Diario("Tasso non ha tolto le sue cose: %v", err)
			if eraAperto {
				riapriTasso(baseDisins)
			}
			return map[string]any{"ok": false, "rifiuta": true, "dettagli": err.Error()}
		}
		tassoPulito.Store(true)
		avvisiMu.Lock()
		avvisiTasso = avvisi
		avvisiMu.Unlock()
		return map[string]any{"ok": true}
	})
	_ = w.Bind("goChiudiProgrammi", func(base string, cc []string) bool {
		return chiudiProgrammi(filepath.Clean(base), componenti(cc))
	})
	_ = w.Bind("goInstalla", func(o struct {
		Cartella   string   `json:"cartella"`
		Componenti []string `json:"componenti"`
		Desktop    bool     `json:"desktop"`
		// la casella era spuntata perché c'erano già i collegamenti sul Desktop e l'hai tolta tu
		DesktopTogli bool   `json:"desktopTogli"`
		DesktopNuovi bool   `json:"desktopNuovi"` // correzioni-6 (C6-01): casella spuntata adesso (vale per i programmi nuovi)
		Lingua       string `json:"lingua"`
		Nome         string `json:"nome"` // "Come ti chiami?" (installa/nome.go: un nome non valido non si salva)
	}) any {
		if modoDisins || elenco == nil {
			return map[string]any{"codice": "err_vuoto"}
		}
		// "Come ti chiami?" è obbligatorio anche qui, non solo nella pagina: se il nome non va
		// bene si torna al passo del nome con il motivo (la pagina mostra l'errore di Go)
		n := installa.PulisciNome(o.Nome)
		if c, sim := installa.ControllaNome(n); c != "" {
			return map[string]any{"codice": "nome", "errore": c, "simbolo": sim}
		}
		o.Nome = n
		if !inCorso.CompareAndSwap(false, true) {
			return "ok"
		}
		if err := installa.ControllaCartellaWin(o.Cartella, cartellaWindows()); err != nil {
			inCorso.Store(false)
			var ec *installa.ErroreCartella
			errors.As(err, &ec)
			return map[string]any{"codice": ec.Codice}
		}
		l := testi.Normalizza(o.Lingua)
		if l == "" {
			l = L()
		}
		// sempre una cartella sua: mai C:\Program Files o D:\Giochi come "cartella di Tasso"
		base := filepath.Clean(installa.CartellaDedicata(o.Cartella, infoCartella))
		scelti := componenti(o.Componenti)
		tieni := false
		if st, _ := installa.LeggiStato(base); st != nil {
			// mai tornare indietro: i programmi già più nuovi restano come sono
			scelti = installa.SenzaPiuNuovi(st, elenco, scelti, versioneTasso(base))
			tieni = installa.PiuNuova(st.Versione, elenco.Versione)
			if len(scelti) == 0 {
				inCorso.Store(false)
				return map[string]any{"codice": "agg_vecchio", "dettagli": elenco.Versione}
			}
		}
		opz := installa.Opzioni{Base: base, Componenti: scelti, Desktop: o.Desktop,
			DesktopTogli: o.DesktopTogli && !o.Desktop, DesktopNuovi: o.DesktopNuovi, Lingua: l, Nome: o.Nome, CartellaMenu: menuStart(), CartellaDesktop: desktopPubblico(),
			TieniDisinstallatore: tieni}
		ctx, annulla := context.WithCancel(context.Background())
		annullaMu.Lock()
		annullaFn = annulla
		annullaMu.Unlock()
		go installaInFondo(ctx, opz)
		return "ok"
	})
	_ = w.Bind("goAnnulla", func() bool {
		annullaMu.Lock()
		defer annullaMu.Unlock()
		if annullaFn != nil {
			annullaFn()
		}
		return true
	})
	_ = w.Bind("goApri", func(ids []string) bool {
		base, ok := installa.Installato(reg)
		if !ok {
			return false
		}
		for _, id := range ids {
			switch installa.Programma(id) {
			case installa.ProgTasso:
				apri(filepath.Join(base, "Tasso.exe"), false)
			case installa.ProgZip:
				apri(filepath.Join(installa.CartellaDi(base, installa.ProgZip), "TassoZip.exe"), true)
			case installa.ProgPDF:
				apri(filepath.Join(installa.CartellaDi(base, installa.ProgPDF), "TassoPDF.exe"), true)
			}
		}
		return true
	})
	_ = w.Bind("goChiudi", func() bool {
		if inCorso.Load() {
			return false
		}
		w.Dispatch(func() { w.Terminate() })
		return true
	})
	_ = w.Bind("goDisinstalla", func(cc []string, togliDati bool) map[string]any {
		if !inCorso.CompareAndSwap(false, true) {
			return map[string]any{"ok": false, "codice": "dis_gia_in_corso"}
		}
		defer inCorso.Store(false)
		// CreaCollegamento serve anche qui: se resta Tasso con un'altra modalità (es. tolto
		// Gaming, resta Ufficio) il collegamento "Tasso Gaming" diventa "Tasso".
		in := &installa.Installatore{Registro: reg, TogliFile: togliFile, CreaCollegamento: creaCollegamento,
			DestinazioneCollegamento: destinazioneCollegamento, CartellaDatiUtente: datiLocaliUtente, CancellaAlRiavvio: cancellaAlRiavvio, TogliAttivita: togliAttivitaTasso,
			MeteCopieGiochi: meteCopieGiochi}
		conUtenteSessione(in)
		st, _ := installa.LeggiStato(baseDisins)
		viaTasso := installa.TogliTasso(st, componenti(cc))
		installa.Diario("disinstallo %v da %s (dati: %v, via Tasso: %v)", cc, baseDisins, togliDati, viaTasso)
		// Da "Togli Tasso dal PC" (--scegli=) Tasso ha già tolto le sue cose e i suoi dati: non lo
		// riapro. Da App e funzionalità invece Tasso toglie le sue cose prima di sparire: PRIMA di
		// chiudere qualsiasi altro programma, così se rifiuta (un gioco tradotto aperto...) non ho
		// chiuso niente per niente.
		if viaTasso && len(preScelti) == 0 && !tassoPulito.Load() {
			// (di solito l'ha già fatto goPreparaDisinstalla, prima di chiudere Zip e PDF)
			avvisi, err := pulisciTasso(baseDisins)
			if err != nil {
				installa.Diario("Tasso non ha tolto le sue cose: %v", err)
				return map[string]any{"ok": false, "rifiuta": true, "dettagli": err.Error()}
			}
			avvisiMu.Lock()
			avvisiTasso = avvisi
			avvisiMu.Unlock()
		}
		// R9: Tasso ha finito: la finestra torna a "Tolgo i programmi scelti…" (passo -2)
		manda("passoTasso", -2)
		chiudiAiutanti(baseDisins, componenti(cc), nil, nil)
		r, err := in.DisinstallaCon(baseDisins, componenti(cc), installa.OpzioniDisinstalla{
			TogliDati: togliDati && viaTasso && len(preScelti) == 0, TassoGiaPulito: true,
			// Tasso fuori da Programmi lavora in C:\Program Files\Tasso (cartellaTasso di Tasso)
			CartellaLavoroTasso:  installa.CartellaPredefinita(programFiles()),
			CartelleCollegamenti: []string{menuStart(), desktopPubblico()}})
		if err != nil {
			installa.Diario("disinstallazione NON riuscita: %v", err)
		}
		aggiornaIcone()
		var rif *installa.ErroreTassoRifiuta
		if errors.As(err, &rif) {
			return map[string]any{"ok": false, "rifiuta": true, "dettagli": rif.Error()}
		}
		var nonSalv *installa.ErroreCopieNonSalvate
		if errors.As(err, &nonSalv) {
			return map[string]any{"ok": false, "copieNonSalvate": true, "dettagli": strings.Join(nonSalv.Dove, ", ")}
		}
		if err != nil {
			// può essersi fermata dopo aver già tolto file o collegamenti: mai "non è cambiato niente"
			return map[string]any{"ok": false, "codice": "dis_err_parziale", "dettagli": err.Error(), "diario": installa.PercorsoDiario()}
		}
		if r.TuttoTolto && len(r.NonTolti) == 0 && len(r.AlRiavvio) == 0 {
			tuttoToltoPulito.Store(true)
		}
		if viaTasso {
			togliCollegamentoVecchio(baseDisins) // il Tasso.lnk della 3.0 sistemato all'installazione
		}
		avvisiMu.Lock()
		avvisi := avvisiTasso
		avvisiMu.Unlock()
		return map[string]any{"ok": true, "tuttoTolto": r.TuttoTolto, "nonTolti": r.NonTolti, "alRiavvio": r.AlRiavvio, "datiTenuti": r.DatiTenuti, "copieSalvate": r.CopieSalvate,
			"avvisiTasso": avvisi} // impostazioni di Windows che Tasso non ha rimesso com'erano (F20-1)
	})
}

// infoCartella: installa.InfoCartellaDisco, ma i "resti di un Tasso disinstallato" contano solo
// dentro Programmi (lì solo gli amministratori scrivono). Fuori, una cartella non vuota resta da
// controllare come prima (si aggiunge \Tasso e valgono i controlli di sicurezza).
func infoCartella(p string) installa.InfoCartella {
	i := installa.InfoCartellaDisco(p)
	if i.SoloResti && !installa.DentroProgrammi(p, programFiles()) {
		i.SoloResti = false
	}
	return i
}

// versioneInstallata: la versione installata di un programma (per Tasso vale anche il file
// VERSIONE, che Tasso riscrive quando si aggiorna da solo).
func versioneInstallata(st *installa.Stato, p installa.Programma) string {
	v := st.Programmi[p].Versione
	if p == installa.ProgTasso {
		v = installa.Maggiore(v, versioneTasso(st.Cartella))
	}
	return v
}

func installaInFondo(ctx context.Context, o installa.Opzioni) {
	defer inCorso.Store(false)
	in := nuovoInstallatore()
	var ultimo time.Time
	var ultimaFase string
	in.Avanzamento = func(a installa.Avanzamento) {
		// al massimo 20 aggiornamenti al secondo (più i cambi di fase)
		if a.Fase == ultimaFase && time.Since(ultimo) < 50*time.Millisecond {
			return
		}
		ultimo, ultimaFase = time.Now(), a.Fase
		manda("avanza", a)
	}
	// processi rimasti da prima (es. un llama-server di un Tasso chiuso male) che tengono occupati i file
	chiudiAiutanti(o.Base, o.Componenti, nil, nil)
	_, err := in.Installa(ctx, o)
	aggiornaIcone()
	var avviso *installa.AvvisoCollegamenti
	if err == nil || errors.As(err, &avviso) {
		// reinstallato prima di riavviare dopo una disinstallazione: Windows non deve cancellare i file nuovi
		annullaCancellazioniPendenti(o.Base, o.Componenti)
		preparaAperturaTasso(o.Base, o.Componenti) // solo rinnova \Tasso\Apri Tasso se c'è già: non la crea (la domanda la fa Tasso)
		// collegamenti di Tasso anche sul Desktop: il Tasso.lnk della 3.0 portatile non deve più
		// aprire la 3.0 scaricata (solo se è proprio quello, vedi CollegamentoVecchioDaAggiornare)
		if o.Desktop {
			for _, p := range installa.ProgrammiPer(o.Componenti) {
				if p == installa.ProgTasso {
					aggiornaCollegamentoVecchio(o.Base)
				}
			}
		}
	}
	if err != nil && !errors.As(err, &avviso) {
		r := map[string]any{"ok": false, "codice": "err_generico", "dettagli": err.Error(), "diario": installa.PercorsoDiario()}
		var ec *installa.ErroreCartella
		var eb *installa.ErroreBloccato
		switch {
		case errors.Is(err, installa.ErrAnnullato):
			r["codice"] = "err_annullato"
		case errors.Is(err, installa.ErrVerifica):
			r["codice"] = "err_verifica"
		case errors.Is(err, installa.ErrRiparaNonRiuscito) || errors.As(err, new(*installa.ErroreNonRimesso)):
			r["codice"] = "err_non_rimesso"
		case errors.As(err, &eb):
			r["codice"], r["dettagli"] = "err_bloccato", filepath.Base(eb.File)
		case errors.As(err, &ec):
			r["codice"] = ec.Codice
		}
		manda("finito", r)
		return
	}
	var apribili []installa.Programma
	apribili = append(apribili, installa.ProgrammiPer(o.Componenti)...)
	manda("finito", map[string]any{"ok": true, "avvisoCollegamenti": avviso != nil, "apribili": apribili})
}

// protezioneAvvio: l'installatore gira come amministratore (come Tasso, vedi codice/main.go
// hardenProcess): le DLL si caricano solo da System32, mai dalla cartella dell'exe (es. Download,
// dove qualcuno potrebbe aver messo una DLL falsa), e le variabili WEBVIEW2_* dell'utente
// (cambiabili senza permessi) si tolgono prima di aprire la finestra. Va chiamata per prima.
func protezioneAvvio() {
	if err := windows.SetDefaultDllDirectories(windows.LOAD_LIBRARY_SEARCH_SYSTEM32); err != nil {
		installa.Diario("SetDefaultDllDirectories: %v", err)
	}
	for _, kv := range os.Environ() {
		if i := strings.IndexByte(kv, '='); i > 0 && strings.HasPrefix(strings.ToUpper(kv[:i]), "WEBVIEW2_") {
			_ = os.Unsetenv(kv[:i])
		}
	}
}
