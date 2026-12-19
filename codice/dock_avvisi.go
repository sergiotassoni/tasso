package main

// Tasso Dock: gli avvisi delle app (WhatsApp, Telegram, Discord, Twitch, Steam…) letti da Windows.
//
// Il modo permesso è l'API di Windows UserNotificationListener: Windows chiede una volta il
// permesso ("Consenti a … di accedere alle notifiche"), poi Tasso legge titolo e testo degli avvisi
// che le app mostrano già nell'angolo dello schermo. Nessun accesso a WhatsApp o Discord, nessun
// token, nessuna lettura dei loro programmi. La lettura la fa un piccolo PowerShell che resta aperto
// solo mentre il Dock è acceso (un controllo ogni 2 secondi, consuma pochissimo); si chiude con
// Tasso (Job Object). Gli avvisi restano solo in memoria: niente file.
//
// Ogni avviso prende il colore della sua app (dock.Riconosci): il pallino e il puntino si colorano
// così, senza aprire niente.

import (
	"bufio"
	"encoding/json"
	"errors"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"golang.org/x/sys/windows"

	"tasso/dock"
)

type dkAvviso struct {
	ID       string   `json:"id"`
	App      string   `json:"app"`     // id dell'app (dock.Apps) o "altro"
	NomeApp  string   `json:"nomeApp"` // come la chiama Windows
	Colori   []string `json:"colori"`  // colori dell'app ([] = quello del tema)
	Anello   []string `json:"anello,omitempty"`
	Titolo   string   `json:"titolo"`           // di solito chi scrive
	Testo    string   `json:"testo"`            // il messaggio
	Ora      int64    `json:"ora"`              // ora unix
	Chiamata bool     `json:"chiamata"`         // sembra una chiamata in arrivo
	Gruppo   bool     `json:"gruppo,omitempty"` // da un gruppo o da un server: non accende l'isola chiusa
	Letto    bool     `json:"letto"`
	Loghi    []string `json:"loghi,omitempty"` // chiavi dell'icona vera dell'app (dock_loghi.go)
	// fin331-12: com'era Windows quando è arrivato. Silenzio = "Non disturbare", presentazione o
	// programma di diretta: l'isola chiusa non fa la striscia né l'occhiolino (l'icona si accende lo
	// stesso). Diretta = OBS o simili accesi: l'isola allargata non mostra il nome di chi scrive o chiama.
	Silenzio bool `json:"silenzio,omitempty"`
	Diretta  bool `json:"diretta,omitempty"`
	aumid    string
	// rinnovato: unito a un doppione già letto, ma arrivato più di 2 minuti dopo: è un messaggio
	// nuovo vero (Luca riscrive "ok"), torna non letto e la pagina lo riceve (dkAvMetti)
	rinnovato bool
}

// dkAvChiamataViva: per quanto una chiamata resta "in arrivo" (secondi). Dopo, anche se l'app
// lascia la sua notifica nel centro notifiche, è una notifica normale: niente bordo che squilla
// per ore e niente "Chiamata in arrivo…" (fin331-12).
const dkAvChiamataViva = 90

// dkAvGruppi: i nomi visti prima dei ":" in ogni chat (dock.Gruppi). Con dkAvMu preso.
var dkAvGruppi dock.Gruppi

var (
	dkAvMu     sync.Mutex
	dkAvLista  []*dkAvviso
	dkAvStato  = "spento" // spento, avvio, ok, negato, errore
	dkAvFerma  func()
	dkAvAvvio  bool
	dkAvErrore string
	dkAvFermo  bool // fermata chiesta: gli avvisi che arrivano ancora non si tengono
	// riavvio chiesto mentre la lettura vecchia si stava ancora chiudendo: riparte appena ha finito
	dkAvRiavvia bool
	dkAvRiprova time.Time // ultima volta che si è riprovato dopo "negato" o "errore"
	dkAvTentativi int     // G2-N6: prove fatte di fila dall'apertura dell'isola (l'attesa cresce)
	// 3.3.1 (sw331-02): avvisi tolti da te ("Più tardi", "Nascondi") o uniti a un doppione: id -> ora
	// in cui li ho tolti. Se la lettura riparte e Windows li rimanda, non tornano come nuovi.
	dkAvTolti = map[string]int64{}
	// dkAvGiro sale a ogni cambio della lista: la pagina può scartare una lista vecchia arrivata tardi
	dkAvGiro int64
)

// Sergio 5/12: nella barra restano al massimo 30 messaggi e ognuno si cancella da solo dopo 2 ore.
const dkAvMax = 30 // avvisi tenuti in memoria (oltre, i più vecchi si tolgono)

const dkAvDurata = 2 * 60 * 60 // secondi: dopo 2 ore un avviso sparisce da solo

// dkAvPota toglie gli avvisi più vecchi di 2 ore (e dimentica quelli tolti da più di 2 ore). Va
// chiamata con dkAvMu preso.
func dkAvPota() {
	limite := time.Now().Unix() - dkAvDurata
	tieni := dkAvLista[:0]
	for _, x := range dkAvLista {
		if x.Ora >= limite {
			tieni = append(tieni, x)
		}
	}
	if len(tieni) != len(dkAvLista) {
		dkAvGiro++
	}
	for i := len(tieni); i < len(dkAvLista); i++ {
		dkAvLista[i] = nil
	}
	dkAvLista = tieni
	for id, quando := range dkAvTolti {
		if quando < limite {
			delete(dkAvTolti, id)
		}
	}
}

// dockAvvisiStato: per le Impostazioni e per il Dock ("ok", "negato" = permesso non dato…).
func dockAvvisiStato() map[string]interface{} {
	dkAvMu.Lock()
	defer dkAvMu.Unlock()
	return map[string]interface{}{"stato": dkAvStato, "errore": dkAvErrore}
}

// dockAvvisiElenco: gli avvisi per la pagina, dal più nuovo, senza quelli delle app spente.
func dockAvvisiElenco() map[string]interface{} {
	im := dockImp()
	if !im.AvvisiSi {
		// spente (di base, o da te): niente messaggi e niente "non riesco a leggerle" (non è un errore)
		return map[string]interface{}{"stato": "tolte", "lista": []dkAvviso{}}
	}
	spente := map[string]bool{}
	for _, a := range im.AppSpente {
		spente[a] = true
	}
	dkAvMu.Lock()
	defer dkAvMu.Unlock()
	dkAvPota()
	out := make([]dkAvviso, 0, len(dkAvLista))
	now := time.Now().Unix()
	for i := len(dkAvLista) - 1; i >= 0; i-- {
		if !spente[dkAvLista[i].App] {
			x := *dkAvLista[i]
			// fin331-12: dopo 90 secondi una chiamata non è più "in arrivo" (l'app può lasciare la sua
			// notifica per ore): resta nella lista come una notifica normale
			if x.Chiamata && now-x.Ora > dkAvChiamataViva {
				x.Chiamata = false
			}
			out = append(out, x)
		}
	}
	// 3.3.3: anche "errore", se no l'isola non distingue gli script bloccati dall'ufficio
	return map[string]interface{}{"stato": dkAvStato, "errore": dkAvErrore, "lista": out, "giro": dkAvGiro}
}

// dockAvvisiAvvia fa partire la lettura degli avvisi (se non gira già).
func dockAvvisiAvvia() {
	dkAvMu.Lock()
	if dockChiusura.Load() {
		dkAvMu.Unlock()
		return
	}
	if dkAvAvvio {
		// gira già; se si sta chiudendo (spento e riacceso in fretta) riparte appena ha finito
		if dkAvFermo {
			dkAvRiavvia = true
		}
		dkAvMu.Unlock()
		return
	}
	dkAvAvvio, dkAvStato, dkAvErrore, dkAvFermo = true, "avvio", "", false
	ferma := make(chan struct{})
	var una sync.Once
	dkAvFerma = func() { una.Do(func() { close(ferma) }) }
	dkAvMu.Unlock()
	go func() {
		defer guard("dock:avvisi")
		defer func() {
			dkAvMu.Lock()
			dkAvAvvio, dkAvFerma = false, nil
			if (dkAvStato == "avvio" || dkAvStato == "ok") && !dkAvFermo {
				// non l'ha fermata nessuno: la lettura è caduta 3 volte. Lo dico (e "Riprova" all'apertura
				// dell'isola ci prova di nuovo), non "spento" come se l'avessi spenta tu.
				dkAvStato, dkAvErrore = "errore", "la lettura degli avvisi si è chiusa"
			} else if dkAvStato == "avvio" || dkAvStato == "ok" {
				dkAvStato = "spento"
			}
			riparti := dkAvRiavvia
			dkAvRiavvia = false
			dkAvMu.Unlock()
			if riparti {
				if im := dockImp(); im.AvvisiSi && !im.Nascosta {
					dockAvvisiAvvia()
				}
			}
		}()
		for tentativi := 0; tentativi < 3; tentativi++ {
			inizio := time.Now()
			fine := dockAvvisiGiro(ferma)
			if fine {
				return
			}
			if time.Since(inizio) > 10*time.Minute {
				tentativi = -1 // è andato a lungo: una caduta ogni tanto non spegne gli avvisi per sempre
			}
			select {
			case <-ferma:
				return
			case <-time.After(30 * time.Second):
			}
		}
	}()
}

// dockAvvisiRiprova: se la lettura si è fermata per il permesso di Windows o per un errore, ci
// riprova (al massimo ogni 15 s). Si chiama quando l'isola si apre: chi ha appena dato il permesso
// nelle Impostazioni di Windows vede le notifiche senza dover spegnere e riaccendere niente.
func dockAvvisiRiprova() {
	defer guard("dockAvvisiRiprova")
	dockAvvisiRiprovaDa(false)
}

// dockAvvisiRiprovaSubito: dalla pagina Tasso Island di Tasso (chi ha appena dato il permesso):
// al massimo ogni 15 s, senza l'attesa che cresce.
func dockAvvisiRiprovaSubito() {
	defer guard("dockAvvisiRiprovaSubito")
	dockAvvisiRiprovaDa(true)
}

// G2-N6: all'apertura dell'isola l'attesa fra due prove cresce (15 s, 1 min, 5 min, poi 30 min) e
// con un gioco davanti non si riprova: prima ogni apertura (anche passandoci col mouse) faceva
// partire un PowerShell. dkAvTentativi si azzera quando la lettura torna a funzionare.
var dkAvAttese = []time.Duration{15 * time.Second, time.Minute, 5 * time.Minute, 30 * time.Minute}

func dockAvvisiRiprovaDa(subito bool) {
	defer guard("dock:avvisi-riprova")
	im := dockImp()
	if !im.AvvisiSi || im.Nascosta {
		return
	}
	if !subito && gameInFront() {
		return
	}
	dkAvMu.Lock()
	fermo := dkAvStato == "negato" || dkAvStato == "errore"
	if !fermo {
		dkAvTentativi = 0
	}
	attesa := 15 * time.Second
	if !subito {
		attesa = dkAvAttese[min(dkAvTentativi, len(dkAvAttese)-1)]
	}
	ok := !dkAvAvvio && fermo && time.Since(dkAvRiprova) > attesa
	if ok {
		dkAvRiprova = time.Now()
		if !subito {
			dkAvTentativi++
		}
	}
	dkAvMu.Unlock()
	if ok {
		dockAvvisiAvvia()
	}
}

// dockAvvisiFerma chiude la lettura degli avvisi e dimentica quelli letti: i testi dei messaggi
// non restano in memoria quando la lettura è spenta.
func dockAvvisiFerma() {
	dkAvMu.Lock()
	dkAvRiavvia = false
	f := dkAvFerma
	dkAvLista, dkAvStato, dkAvErrore, dkAvFermo = nil, "spento", "", true
	dkAvTolti = map[string]int64{}
	dkAvGruppi = dock.Gruppi{} // 3.3.3: anche i nomi di chi scrive nelle chat non restano in memoria
	dkAvGiro++
	dkAvMu.Unlock()
	if f != nil {
		f()
	}
}

// dkErrScriptBloccati: il motivo (in Go) quando l'ufficio blocca gli script di PowerShell.
const dkErrScriptBloccati = "script bloccati dal criterio dell'ufficio"

// dkScriptBloccati: un criterio di gruppo dell'azienda (GPO) blocca gli script di PowerShell non
// firmati ("Esecuzione script" = solo firmati o spenta). Il criterio vince sempre su
// -ExecutionPolicy della riga di comando: gli script dell'isola (notifiche, agenda) non partirebbero.
// Stessa regola del motore (runner.go): il criterio del computer vale prima di quello dell'utente.
func dkScriptBloccati() bool {
	return scriptBloccatiDaUfficio()
}

// dockAvvisiGiro: un PowerShell che legge gli avvisi finché non lo fermo. fine = non riprovare
// (fermato, permesso negato o API che su questo Windows non c'è).
func dockAvvisiGiro(ferma chan struct{}) bool {
	if dkScriptBloccati() {
		// il PowerShell rifiuterebbe lo script ("exit status 1"): si dice il motivo vero
		dockAvvisiMetti("errore", dkErrScriptBloccati)
		return true
	}
	path, err := writeScript(psAvvisi)
	if err != nil {
		dockAvvisiMetti("errore", "non riesco a preparare la lettura degli avvisi")
		return true
	}
	defer togliScript(path)
	cmd := exec.Command(sysExe("powershell.exe"), "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "RemoteSigned", "-File", path)
	cmd.Dir = sistema32()
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := cmd.StdoutPipe()
	if err != nil {
		dockAvvisiMetti("errore", "PowerShell non parte")
		return true
	}
	if err := cmd.Start(); err != nil {
		if errors.Is(err, windows.ERROR_ACCESS_DISABLED_BY_POLICY) {
			dockAvvisiMetti("errore", dkErrScriptBloccati) // AppLocker vieta powershell.exe
			return true
		}
		dockAvvisiMetti("errore", "PowerShell non parte")
		return true
	}
	job := jobCheMuore(cmd.Process.Pid)
	defer job.close()
	finito := make(chan struct{})
	go func() {
		defer guard("dock_avvisi.go:ferma") // giro 2 (N-03)
		select {
		case <-ferma:
			job.kill()
			_ = cmd.Process.Kill()
		case <-finito:
		}
	}()
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	fine := false
	for sc.Scan() {
		riga := strings.TrimPrefix(strings.TrimSpace(sc.Text()), "\ufeff")
		switch {
		case riga == "LIMITATO":
			// AppLocker: lo script gira in modalità linguaggio limitato e non legge niente (psLimitato)
			dockAvvisiMetti("errore", dkErrScriptBloccati)
			fine = true
		case strings.HasPrefix(riga, "STATO "):
			switch strings.TrimSpace(strings.TrimPrefix(riga, "STATO ")) {
			case "Allowed":
				dockAvvisiMetti("ok", "")
			case "Denied":
				dockAvvisiMetti("negato", "")
				fine = true
			default:
				dockAvvisiMetti("negato", strings.TrimPrefix(riga, "STATO "))
				fine = true
			}
		case strings.HasPrefix(riga, "ERRORE lettura "):
			// Windows non dà più gli avvisi (servizio ripartito, risveglio): lo dico e riprovo
			dockAvvisiMetti("errore", strings.TrimPrefix(riga, "ERRORE "))
		case strings.HasPrefix(riga, "ERRORE "):
			dockAvvisiMetti("errore", strings.TrimPrefix(riga, "ERRORE "))
			fine = true
		case strings.HasPrefix(riga, "AVVISO "):
			dockAvvisoNuovo(strings.TrimPrefix(riga, "AVVISO "))
		case strings.HasPrefix(riga, "LOGO "):
			var l struct {
				App   string `json:"app"`
				Aumid string `json:"aumid"`
				Img   string `json:"img"`
			}
			if json.Unmarshal([]byte(strings.TrimPrefix(riga, "LOGO ")), &l) == nil {
				dockLogoDaWindows(l.Aumid, dock.Riconosci(l.App, l.Aumid, "").ID, l.Img)
			}
		case strings.HasPrefix(riga, "VIA "):
			dockAvvisoVia(strings.TrimSpace(strings.TrimPrefix(riga, "VIA ")))
		case strings.HasPrefix(riga, "ATTUALI"):
			// primo giro di un PowerShell nuovo: gli avvisi che Windows ha ancora. Quelli tolti in
			// Windows mentre la lettura ripartiva (risveglio) non restano nell'isola per 2 ore.
			dockAvvisiTieniSolo(idsAttuali(strings.TrimPrefix(riga, "ATTUALI")))
		}
	}
	close(finito)
	_ = cmd.Wait()
	select {
	case <-ferma:
		return true
	default:
	}
	return fine
}

func dockAvvisiMetti(stato, errore string) {
	dkAvMu.Lock()
	dkAvStato, dkAvErrore = stato, errore
	dkAvMu.Unlock()
	if errore != "" {
		scriviAvvio("Tasso Dock, avvisi: " + stato + " " + errore)
	}
	emitRaw("onDock", dockInfo())
}

func dockAvvisoNuovo(js string) {
	var r struct {
		ID    json.Number `json:"id"`
		App   string      `json:"app"`
		Aumid string      `json:"aumid"`
		T     int64       `json:"t"`
		Testi []string    `json:"testi"`
	}
	d := json.NewDecoder(strings.NewReader(js))
	d.UseNumber()
	if err := d.Decode(&r); err != nil || r.ID.String() == "" {
		return
	}
	titolo, testo := "", ""
	if len(r.Testi) > 0 {
		titolo = r.Testi[0]
	}
	if len(r.Testi) > 1 {
		testo = strings.Join(r.Testi[1:], " · ")
	}
	// per i browser conta anche l'ultima riga: Chrome ed Edge ci scrivono il sito ("www.twitch.tv")
	sito := ""
	if len(r.Testi) > 2 {
		sito = r.Testi[len(r.Testi)-1]
	}
	app := dock.Riconosci(r.App, r.Aumid, strings.TrimSpace(titolo+" "+sito))
	// 3.3.1 (sw331-02): app di cui hai spento gli avvisi: non entra nemmeno in memoria, così non
	// occupa i 30 posti (e non fa sparire i messaggi delle altre app) e il suo testo non resta in Tasso
	for _, sp := range dockImp().AppSpente {
		if sp == app.ID {
			return
		}
	}
	nome := app.Nome
	if app.ID == "altro" {
		nome = r.App
	}
	// WhatsApp a volte non dice chi ha scritto ("You may have new messages"): quel titolo non è
	// una chat. Senza titolo l'isola mostra "WhatsApp" (e "Nuovo messaggio" con il testo dei messaggi spento).
	if app.ID == "whatsapp" && (titoloSenzaMittente(titolo) || (titolo == "" && titoloSenzaMittente(testo))) {
		// 3.3.1: la frase inglese di WhatsApp diventa una frase chiara nella lingua di Tasso
		titolo, testo = "", trGo("Nuovi messaggi: WhatsApp non dice chi ha scritto. Aprilo per leggerli.")
	}
	// frasi intere ("Chiamata in arrivo", "Incoming call"), mai le chiamate perse: "Call of Duty"
	// o "join the call" non fanno comparire "Chiamata in arrivo…" sopra il gioco
	chiamata := app.Chiamate && dock.EChiamata(titolo, testo)
	a := &dkAvviso{
		ID: r.ID.String(), App: app.ID, NomeApp: nome, Colori: app.Colori, Anello: app.Anello,
		Titolo: taglia(titolo, 80), Testo: taglia(testo, 240), Ora: r.T, Chiamata: chiamata, aumid: r.Aumid,
		Loghi: dockChiaviLogo(app.ID, r.Aumid),
	}
	now := time.Now().Unix()
	a.Ora = dkAvOraGiusta(a.Ora, now)
	// già più vecchio di 2 ore (un'app che ripubblica una notifica vecchia): non entra
	if now-a.Ora > dkAvDurata {
		return
	}
	// al primo giro arrivano anche le notifiche ancora nel centro notifiche (fino a 30 min prima):
	// stanno nella lista, ma l'isola non si allarga per loro, e una chiamata vecchia non è "in arrivo"
	vecchio := now-a.Ora > 120
	if vecchio {
		a.Chiamata = false
	} else {
		// fin331-12: Windows in silenzio o in diretta (si guarda solo per gli avvisi nuovi)
		a.Silenzio, a.Diretta = dockSilenzioDiretta()
	}
	dkAvMu.Lock()
	// fin331-12: "Nome: …" è un gruppo solo dal secondo nome diverso nella stessa chat (dock.Gruppi):
	// nel dubbio si avvisa. Anche gli avvisi vecchi insegnano i nomi.
	grp := dkAvGruppi.EGruppo(app.ID, titolo, testo, a.Ora)
	a.Gruppo = !chiamata && grp
	unito, ok := dkAvMetti(a)
	copia := *a // la pagina riceve una copia: "letto" si scrive sotto dkAvMu, non mentre la mando
	dkAvMu.Unlock()
	if !ok {
		return
	}
	if unito {
		// 3.3.1 (sw331-10): un doppione unito è la stessa notifica: la pagina la riceve col prossimo
		// giro dei dati (1-3 s), senza card doppia, senza riallargare l'isola e senza la serpe.
		// fin331-12: se però il vecchio era già letto e questo è arrivato più di 2 minuti dopo, è un
		// messaggio nuovo vero: la pagina lo riceve subito (icona accesa), ma l'isola non si allarga.
		if copia.rinnovato && !vecchio {
			dockManda("avviso", copia)
		}
		return
	}
	dockManda("avviso", copia) // il puntino dell'isola si colora subito
	if !vecchio && !a.Gruppo {
		go dockMostraAvviso(a.Chiamata)
	}
}

// dkAvOraGiusta: l'ora di un avviso. Ora 0, negativa o nel futuro (orologio di Windows avanti, app
// che scrive un'ora sbagliata) diventa l'ora di arrivo: se no l'avviso non scadrebbe mai dopo 2 ore
// e resterebbe in cima con "adesso" (sw331-02).
func dkAvOraGiusta(ora, now int64) int64 {
	if ora <= 0 || ora > now+60 {
		return now
	}
	return ora
}

// dkAvMetti mette a nella lista. Va chiamata con dkAvMu preso. ok = false se non entra (lettura
// fermata, stesso id già in lista, o tolto da te prima). unito = era un doppione di uno già in lista
// (stessa app, stesso titolo e testo, entro 30 minuti): resta uno solo, il più nuovo, e se il
// vecchio era già letto resta letto.
func dkAvMetti(a *dkAvviso) (unito, ok bool) {
	if dkAvFermo {
		return false, false
	}
	for _, x := range dkAvLista {
		if x.ID == a.ID {
			return false, false
		}
	}
	if _, tolto := dkAvTolti[a.ID]; tolto {
		return false, false // "Più tardi" / "Nascondi" / doppione già unito: non torna come nuovo
	}
	// 3.3.1 (Sergio 5/12): la stessa notifica due volte (stessa app, stesso titolo e testo, entro
	// 30 minuti) resta una sola: si tiene la più nuova
	tieni := dkAvLista[:0]
	for _, x := range dkAvLista {
		if x.App == a.App && x.NomeApp == a.NomeApp && x.Titolo == a.Titolo && x.Testo == a.Testo && absI64(a.Ora-x.Ora) <= 30*60 {
			// fin331-12: "letto" resta solo se è la stessa notifica rimandata da Windows (meno di 2
			// minuti fra le due). Oltre è un messaggio nuovo vero ("ok" riscritto dopo 10 minuti).
			if x.Letto && !a.Letto {
				if absI64(a.Ora-x.Ora) < 120 {
					a.Letto = true
				} else {
					a.rinnovato = true
				}
			}
			if x.Ora > a.Ora {
				a.Ora = x.Ora
			}
			unito = true
			dkAvTolti[x.ID] = time.Now().Unix() // se Windows lo rimanda (lettura ripartita) non rientra
			continue
		}
		tieni = append(tieni, x)
	}
	for i := len(tieni); i < len(dkAvLista); i++ {
		dkAvLista[i] = nil
	}
	dkAvLista = tieni
	dkAvPota()
	dkAvLista = append(dkAvLista, a)
	sort.SliceStable(dkAvLista, func(i, j int) bool { return dkAvLista[i].Ora < dkAvLista[j].Ora })
	if len(dkAvLista) > dkAvMax {
		for i := 0; i < len(dkAvLista)-dkAvMax; i++ {
			dkAvLista[i] = nil
		}
		dkAvLista = dkAvLista[len(dkAvLista)-dkAvMax:]
	}
	dkAvGiro++
	return unito, true
}

// idsAttuali: gli id della riga "ATTUALI 12,34,56" (vuota = Windows non ha più avvisi).
func idsAttuali(s string) []string {
	var out []string
	for _, id := range strings.Split(s, ",") {
		if id = strings.TrimSpace(id); id != "" {
			out = append(out, id)
		}
	}
	return out
}

// dockAvvisiTieniSolo: tiene in lista solo gli avvisi che Windows ha ancora (ids), e dimentica i
// "tolti" che Windows non ha più (non possono tornare).
func dockAvvisiTieniSolo(ids []string) {
	ci := make(map[string]bool, len(ids))
	for _, id := range ids {
		ci[id] = true
	}
	dkAvMu.Lock()
	defer dkAvMu.Unlock()
	tieni := dkAvLista[:0]
	for _, x := range dkAvLista {
		if ci[x.ID] {
			tieni = append(tieni, x)
		}
	}
	if len(tieni) != len(dkAvLista) {
		dkAvGiro++
	}
	for i := len(tieni); i < len(dkAvLista); i++ {
		dkAvLista[i] = nil
	}
	dkAvLista = tieni
	for id := range dkAvTolti {
		if !ci[id] {
			delete(dkAvTolti, id)
		}
	}
}

// dockAvvisoVia: l'avviso è stato tolto in Windows (letto sul telefono, chiuso nel centro notifiche).
// Windows non ce l'ha più: non può tornare, quindi non serve ricordarlo fra i "tolti".
func dockAvvisoVia(id string) {
	dkAvMu.Lock()
	dkAvLevaSenzaLucchetto(id)
	delete(dkAvTolti, id)
	dkAvMu.Unlock()
}

// dockAvvisoTogli: "Più tardi" o "Nascondi" nell'isola. Si ricorda l'id (per 2 ore): se la lettura
// riparte e Windows lo rimanda, non torna come nuovo (sw331-02).
func dockAvvisoTogli(id string) {
	dkAvMu.Lock()
	dkAvLevaSenzaLucchetto(id)
	if id != "" && !dkAvFermo {
		dkAvTolti[id] = time.Now().Unix()
	}
	dkAvMu.Unlock()
}

// dkAvLevaSenzaLucchetto toglie l'avviso id dalla lista. Con dkAvMu preso.
func dkAvLevaSenzaLucchetto(id string) {
	for i, x := range dkAvLista {
		if x.ID == id {
			dkAvLista = append(dkAvLista[:i:i], dkAvLista[i+1:]...)
			dkAvGiro++
			break
		}
	}
}

// dockAvvisiLetti: "Letto" sul pannello degli avvisi (restano nella lista, il pallino torna bianco).
// fin331-12: solo quelli che la pagina aveva (ids, separati da virgole): un messaggio arrivato in
// quel secondo, che la pagina non ha ancora mostrato, resta nuovo.
func dockAvvisiLetti(ids string) {
	visti := map[string]bool{}
	for _, id := range idsAttuali(ids) {
		visti[id] = true
	}
	dkAvMu.Lock()
	for _, x := range dkAvLista {
		if visti[x.ID] {
			x.Letto = true
		}
	}
	dkAvGiro++
	dkAvMu.Unlock()
}

// dockAvvisoApri apre l'app dell'avviso (come utente normale, dal suo identificativo di Windows).
func dockAvvisoApri(id string) string {
	dkAvMu.Lock()
	var a *dkAvviso
	for _, x := range dkAvLista {
		if x.ID == id {
			a = x
			x.Letto = true
		}
	}
	dkAvMu.Unlock()
	if a == nil {
		return "Avviso non trovato."
	}
	if !aumidSicuro(a.aumid) {
		return "Non so come aprire questa app: aprila tu."
	}
	if !openPath(explorerExe(), `shell:AppsFolder\`+a.aumid) {
		return "Non riesco ad aprire l'app."
	}
	go dockChiudi()
	return "ok"
}

// aumidSicuro: un identificativo di app di Windows (lettere, numeri, punti, trattini, _ e un "!"),
// niente percorsi o comandi.
func aumidSicuro(s string) bool {
	if s == "" || len(s) > 200 {
		return false
	}
	for _, c := range s {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '.' || c == '-' || c == '_' || c == '!' || c == ' ':
		default:
			return false
		}
	}
	return !strings.Contains(s, "..")
}

func taglia(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// psAvvisi: lo script che legge gli avvisi. Righe: "STATO <permesso>", "AVVISO {json}",
// "VIA <id>" (avviso tolto), "ATTUALI <id,id,…>" (al primo giro: quelli che Windows ha ancora),
// "ERRORE <motivo>".
const psAvvisi = `
$ErrorActionPreference = 'Stop'
try {
  Add-Type -AssemblyName System.Runtime.WindowsRuntime
  $null = [Windows.UI.Notifications.Management.UserNotificationListener, Windows.UI.Notifications, ContentType = WindowsRuntime]
  $null = [Windows.UI.Notifications.UserNotification, Windows.UI.Notifications, ContentType = WindowsRuntime]
  $null = [Windows.UI.Notifications.KnownNotificationBindings, Windows.UI.Notifications, ContentType = WindowsRuntime]
  $null = [Windows.Storage.Streams.IRandomAccessStreamWithContentType, Windows.Storage.Streams, ContentType = WindowsRuntime]
} catch { 'ERRORE api ' + $_.Exception.Message; exit 2 }
$asTask = [System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object { $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 -and $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation` + "`" + `1' } | Select-Object -First 1
function Aspetta($op, [Type]$tipo) {
  $t = $asTask.MakeGenericMethod($tipo).Invoke($null, @($op))
  if (-not $t.Wait(20000)) { throw 'tempo scaduto' }
  $t.Result
}
try {
  $l = [Windows.UI.Notifications.Management.UserNotificationListener]::Current
  $acc = $l.GetAccessStatus()
  if ($acc -ne 'Allowed') { $acc = Aspetta ($l.RequestAccessAsync()) ([Windows.UI.Notifications.Management.UserNotificationListenerAccessStatus]) }
} catch { 'ERRORE permesso ' + $_.Exception.Message; exit 3 }
'STATO ' + $acc
if ($acc -ne 'Allowed') { exit 4 }
$visti = @{}
$loghi = @{}
$primo = $true
$tipoLista = [System.Collections.Generic.IReadOnlyList[Windows.UI.Notifications.UserNotification]]
$errori = 0
$giri = 0
while ($true) {
  try { $lista = Aspetta ($l.GetNotificationsAsync([Windows.UI.Notifications.NotificationKinds]::Toast)) $tipoLista }
  catch {
    $errori++
    $acc = 'Allowed'; try { $acc = [string]$l.GetAccessStatus() } catch {}
    if ($acc -ne 'Allowed') { 'STATO ' + $acc; exit 4 } # permesso tolto in Windows
    if ($errori -ge 12) { 'ERRORE lettura ' + $_.Exception.Message; exit 5 } # un minuto di errori: lo dico
    if (-not (Get-Process -Id $TassoPid -ErrorAction SilentlyContinue)) { exit 0 }
    Start-Sleep -Seconds 5; continue
  }
  $errori = 0
  $ora = @{}
  foreach ($n in $lista) {
    $id = [string]$n.Id
    $ora[$id] = 1
    if ($visti.ContainsKey($id)) { continue }
    $visti[$id] = 1
    # al primo giro solo gli avvisi degli ultimi 30 minuti (non tutta la storia del centro notifiche)
    if ($primo -and $n.CreationTime -lt [DateTimeOffset]::Now.AddMinutes(-30)) { continue }
    $app = ''; $aumid = ''; $testi = @()
    try { $app = $n.AppInfo.DisplayInfo.DisplayName } catch {}
    try { $aumid = $n.AppInfo.AppUserModelId } catch {}
    try {
      $b = $n.Notification.Visual.GetBinding([Windows.UI.Notifications.KnownNotificationBindings]::ToastGeneric)
      if ($b) { $testi = @($b.GetTextElements() | ForEach-Object { $_.Text }) }
    } catch {}
    # il logo dell'app come lo mostra Windows (una volta per app), prima dell'avviso
    if ($aumid -and -not $loghi.ContainsKey($aumid)) {
      $loghi[$aumid] = 1
      try {
        $rif = $n.AppInfo.DisplayInfo.GetLogo([Windows.Foundation.Size]::new(64, 64))
        $st = Aspetta ($rif.OpenReadAsync()) ([Windows.Storage.Streams.IRandomAccessStreamWithContentType])
        $ms = New-Object System.IO.MemoryStream
        $rs = [System.IO.WindowsRuntimeStreamExtensions]::AsStreamForRead($st)
        $rs.CopyTo($ms); $rs.Dispose()
        if ($ms.Length -gt 0 -and $ms.Length -lt 300000) {
          'LOGO ' + ([ordered]@{ app = $app; aumid = $aumid; img = [Convert]::ToBase64String($ms.ToArray()) } | ConvertTo-Json -Compress)
        }
      } catch {}
    }
    $o = [ordered]@{ id = $id; app = $app; aumid = $aumid; t = $n.CreationTime.ToUnixTimeSeconds(); testi = $testi }
    'AVVISO ' + ($o | ConvertTo-Json -Compress -Depth 3)
  }
  foreach ($k in @($visti.Keys)) { if (-not $ora.ContainsKey($k)) { $visti.Remove($k); 'VIA ' + $k } }
  if ($primo) { 'ATTUALI ' + (@($ora.Keys) -join ',') }
  $primo = $false
  [Console]::Out.Flush()
  # Tasso chiuso: mi chiudo anch'io. Controllo ogni 30 s, non a ogni giro (3.3.1, fin331-07 C5)
  $giri++
  if ($giri % 15 -eq 0 -and -not (Get-Process -Id $TassoPid -ErrorAction SilentlyContinue)) { exit 0 }
  Start-Sleep -Seconds 2
}
`

func absI64(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}

// titoloSenzaMittente: le frasi con cui WhatsApp avvisa senza dire chi ha scritto (anteprima
// spenta o WhatsApp che si sta ancora collegando al telefono).
func titoloSenzaMittente(t string) bool {
	// 3.3.1: spazi strani (spazio fisso, a larghezza zero) non devono far sbagliare il confronto
	l := strings.ToLower(strings.Join(strings.FieldsFunc(t, func(r rune) bool {
		return unicode.IsSpace(r) || r == '\u200b' || r == '\u200e' || r == '\u200f' || r == '\ufeff'
	}), " "))
	for _, f := range []string{"may have new messages", "potresti avere nuovi messaggi", "neue nachrichten", "nouveaux messages", "mensajes nuevos"} {
		if strings.Contains(l, f) {
			return true
		}
	}
	return false
}
