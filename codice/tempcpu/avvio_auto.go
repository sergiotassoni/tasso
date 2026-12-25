package tempcpu

import (
	"sync"
	"time"
)

// Giro 4 della 3.3.2 (Sergio: "le temperature e le ventole devono arrivare da sole, senza aprire
// HWiNFO io"). Quando Tasso è aperto (anche a icona, anche partito con Windows) e la temperatura
// del processore non arriva da nessuna fonte, Tasso apre da solo l'HWiNFO che c'è già sul PC
// (installato o ricordato), solo con la firma giusta, in "solo sensori" e a icona vicino all'orologio.
// Qui la parte che decide, senza Windows (si prova anche su Linux: go test ./tempcpu/).
//
// Limiti (rispettano l'utente):
//   - impostazione spenta: mai;
//   - al massimo un avvio automatico ogni AutoOgni;
//   - se l'utente chiude HWiNFO lui, Tasso non lo riapre da solo per AutoRispettaChiusura (o fino al
//     prossimo avvio di Tasso, se viene prima): un tocco su "Temp. CPU" invece lo apre sempre;
//   - dopo AutoMaxFallimenti avvii che non partono (permesso negato nella finestra di Windows, errore)
//     basta fino al prossimo avvio di Tasso: niente richieste di permesso a ripetizione;
//   - firma non valida: non lo apre e non riprova quel percorso fino al prossimo avvio di Tasso.

const (
	AutoPrimaAttesa      = 45 * time.Second // dopo l'apertura di Tasso: Windows si assesta, un HWiNFO in esecuzione automatica parte da sé
	AutoGiro             = 2 * time.Minute  // ogni quanto Tasso guarda (costa poco: elenco dei programmi e memoria condivisa)
	AutoOgni             = 10 * time.Minute // al massimo un avvio automatico ogni 10 minuti
	AutoRispettaChiusura = 12 * time.Hour   // chiuso a mano: Tasso non lo riapre da solo per 12 ore
	AutoMaxFallimenti    = 2                // avvii non partiti, poi basta fino al prossimo avvio di Tasso
	autoChiusoDaTasso    = 2 * time.Minute  // HWiNFO sparito entro 2 minuti da una chiusura fatta da Tasso: non l'ha chiuso l'utente
	autoRiavvioDopo      = time.Hour        // l'HWiNFO aperto da Tasso si riapre (memoria scaduta) solo se acceso da almeno un'ora: mai a ripetizione
)

// ChiaviINIAuto: le chiavi di HWiNFO64.INI per l'avvio automatico, oltre a ChiaviINI.
//   - MinimalizeSensors=1: "Minimize Sensors on Startup", la finestra Sensori parte a icona;
//   - MinimalizeMainWnd=1: "Minimize Main Window on Startup", lo stesso per la finestra principale.
//
// In "solo sensori" a icona HWiNFO mette la sua icona vicino all'orologio (risposta dell'autore di
// HWiNFO sul forum ufficiale, discussione "Minimize on Startup"). I nomi sono quelli dei file
// HWiNFO64.INI pubblicati sul forum ufficiale (discussione "Prevent opening main window when open
// sensor window": MinimalizeMainWnd=1, MinimalizeSensors=1 insieme a ShowWelcomeAndProgress=0).
// Non si usano apposta: MinimalizeSensorsClose (la X di HWiNFO lo terrebbe acceso a icona: cambierebbe
// la scelta dell'utente quando lo chiude), Autorun (HWiNFO con Windows: lo decide l'utente),
// ShowRegDialog e altre chiavi non confermate da fonti ufficiali.
var ChiaviINIAuto = append(append([][2]string{}, ChiaviINI...), [2]string{"MinimalizeSensors", "1"}, [2]string{"MinimalizeMainWnd", "1"})

// CasoAuto: com'è il PC adesso.
type CasoAuto struct {
	Acceso         bool // impostazione "Avvia HWiNFO da solo per le temperature"
	TempArriva     bool // la temperatura del processore arriva da una fonte (HWiNFO, LHM, OHM)
	HwinfoAcceso   bool // HWiNFO è acceso
	MemoriaScaduta bool // HWiNFO acceso ma la memoria condivisa è spenta o scaduta (12 ore nella versione gratuita)
	Trovato        bool // c'è un HWiNFO da aprire (installato, ricordato o trovato nelle cartelle dell'utente)
	// Giro 7 (G7-01): l'HWiNFO acceso è il processo che Tasso ha avviato lui (ApertoDaTasso riconosciuto:
	// PID, ora di avvio e percorso), in QUALUNQUE modo (giro automatico, "Sistema HWiNFO", "Aggiorna la
	// copia", tocco su "Temp. CPU"). Prima il Guardiano sapeva "aperto da Tasso" solo se l'aveva aperto il
	// giro automatico: dopo i pulsanti o un tocco, con la memoria scaduta (12 ore) non lo riapriva più.
	DiTasso        bool
	PartitoDiTasso time.Time // ora di avvio di quel processo (Processo.Creato): la regola dell'ora vale anche qui
}

// PassiAuto: le azioni vere (su Windows), date da chi chiama; nei test sono finte.
type PassiAuto struct {
	Firma   func() (libera func(), err error) // controlla la firma subito prima di aprirlo
	Chiudi  func() bool                       // solo per riaprire l'HWiNFO aperto da Tasso con la memoria scaduta
	Avvia   func() bool                       // apre HWiNFO come un doppio clic dell'utente
	Partito func() bool                       // aspetta che parta davvero (anche la risposta alla finestra del permesso)
}

// Esiti di Esegui (per logs\sensori.txt).
const (
	AutoSpenta      = "impostazione spenta"
	AutoTempOk      = "la temperatura arriva già"
	AutoGiaAcceso   = "HWiNFO già acceso"
	AutoManca       = "HWiNFO non trovato"
	AutoFallimenti  = "troppi avvii non partiti: basta fino al prossimo avvio di Tasso"
	AutoFirmaNo     = "firma non valida (già vista): non lo apro"
	AutoChiusoAMano = "chiuso a mano da poco: rispetto la scelta"
	AutoPresto      = "aperto da Tasso da poco: aspetto"
	AutoInCorso     = "avvio già in corso"
	AutoFirma       = "firma non valida o non controllabile: non lo apro"
	AutoNonChiuso   = "non sono riuscito a chiuderlo"
	AutoNonAvviato  = "Windows non l'ha aperto"
	AutoNonPartito  = "non è partito (permesso negato o errore)"
	AutoAvviato     = "avviato da solo"
	AutoRiavviato   = "riaperto da solo (memoria scaduta)"
)

// Guardiano: lo stato dell'avvio automatico. Si usa da più fili insieme.
type Guardiano struct {
	mu            sync.Mutex
	ultimo        time.Time // ultimo avvio automatico tentato
	chiusoAMano   time.Time // quando l'utente ha chiuso HWiNFO
	chiusoDaTasso time.Time // quando Tasso ha chiuso HWiNFO (riapertura dopo un tocco o memoria scaduta)
	fallimenti    int
	firmaNo       bool
	visto         bool      // HWiNFO era acceso all'ultima occhiata
	daTasso       bool      // l'HWiNFO acceso adesso l'ha aperto Tasso da solo
	partito       time.Time // quando è partito l'ultimo HWiNFO aperto da Tasso da solo
	inCorso       bool
	senzaTemp     int // riaperture di fila dopo le quali la temperatura non è arrivata (3.3.4)
}

// SenzaTemperatura (3.3.4): aperto da solo, ma dopo un minuto la temperatura non c'è. Dopo AutoMaxFallimenti volte
// di fila non lo chiudo e riapro più ogni ora: riprende con un tocco, con la temperatura o al prossimo avvio di Tasso.
func (g *Guardiano) SenzaTemperatura() {
	g.mu.Lock()
	g.senzaTemp++
	g.mu.Unlock()
}

// SegnaChiusoDaTasso: Tasso sta chiudendo HWiNFO lui (non conta come chiusura dell'utente).
func (g *Guardiano) SegnaChiusoDaTasso(ora time.Time) {
	g.mu.Lock()
	g.chiusoDaTasso = ora
	g.mu.Unlock()
}

// Tocco: l'utente ha toccato "Temp. CPU" (richiesta esplicita): la chiusura a mano di prima, la firma
// già vista e gli avvii non partiti non contano più (il tocco li ricontrolla da sé).
func (g *Guardiano) Tocco() {
	g.mu.Lock()
	g.chiusoAMano, g.fallimenti, g.firmaNo, g.senzaTemp = time.Time{}, 0, false, 0
	g.mu.Unlock()
}

// Riparti (giro 5, G5-06): dopo "Sistema HWiNFO" (o l'aggiornamento della copia) i limiti di prima non
// contano più, anche quello dei 10 minuti: il giro dopo apre subito la copia sistemata.
func (g *Guardiano) Riparti() {
	g.mu.Lock()
	g.chiusoAMano, g.fallimenti, g.firmaNo, g.ultimo, g.senzaTemp = time.Time{}, 0, false, time.Time{}, 0
	g.mu.Unlock()
}

// DaTasso: l'HWiNFO acceso adesso l'ha aperto Tasso da solo.
func (g *Guardiano) DaTasso() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.daTasso && g.visto
}

// Osserva: un'occhiata a HWiNFO. Se era acceso e adesso non c'è più, e non l'ha chiuso Tasso,
// l'ha chiuso l'utente.
func (g *Guardiano) Osserva(acceso bool, ora time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.osserva(acceso, ora)
}

func (g *Guardiano) osserva(acceso bool, ora time.Time) {
	if g.visto && !acceso {
		if g.chiusoDaTasso.IsZero() || ora.Sub(g.chiusoDaTasso) > autoChiusoDaTasso {
			g.chiusoAMano = ora
		}
		g.daTasso = false
	}
	g.visto = acceso
}

// ChiusoAMano: quando l'utente ha chiuso HWiNFO (zero se non è successo).
func (g *Guardiano) ChiusoAMano() time.Time {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.chiusoAMano
}

// Esegui: guarda il caso, decide e, se serve, apre HWiNFO (Firma, poi Avvia, poi Partito).
// riavvia = HWiNFO acceso da Tasso con la memoria scaduta: si chiude e si riapre.
func (g *Guardiano) Esegui(c CasoAuto, p PassiAuto, ora func() time.Time) string {
	g.mu.Lock()
	adesso := ora()
	g.osserva(c.HwinfoAcceso, adesso)
	riavvia := false
	switch {
	case !c.Acceso:
		g.mu.Unlock()
		return AutoSpenta
	case g.inCorso:
		g.mu.Unlock()
		return AutoInCorso
	case c.TempArriva:
		g.senzaTemp = 0
		g.mu.Unlock()
		return AutoTempOk
	case c.HwinfoAcceso:
		// riapro solo l'HWiNFO che ho aperto io, con la memoria scaduta; quello dell'utente non si tocca
		if !c.MemoriaScaduta || !c.Trovato || !g.riapribile(c, adesso) {
			g.mu.Unlock()
			return AutoGiaAcceso
		}
		if g.senzaTemp >= AutoMaxFallimenti {
			g.mu.Unlock()
			return AutoFallimenti
		}
		riavvia = true
	case !c.Trovato:
		g.mu.Unlock()
		return AutoManca
	}
	if e := g.puoAvviare(adesso); e != "" {
		g.mu.Unlock()
		return e
	}
	g.inCorso, g.ultimo = true, adesso // il limite conta anche i tentativi
	g.mu.Unlock()
	defer func() {
		g.mu.Lock()
		g.inCorso = false
		g.mu.Unlock()
	}()

	libera, err := p.Firma()
	if err != nil || libera == nil {
		g.mu.Lock()
		g.firmaNo = true
		g.mu.Unlock()
		return AutoFirma
	}
	if riavvia {
		// 3.3.3 (G7-20): "chiuso da Tasso" solo se la chiusura è riuscita (chi chiude davvero lo segna
		// anche subito prima di chiudere: chiudiProcessoHwinfoDiTasso)
		if !p.Chiudi() {
			libera()
			return AutoNonChiuso
		}
		g.SegnaChiusoDaTasso(ora())
		g.mu.Lock()
		g.visto, g.daTasso = false, false
		g.mu.Unlock()
	}
	aperto := p.Avvia()
	libera()
	partito := aperto && p.Partito()
	g.mu.Lock()
	defer g.mu.Unlock()
	if !aperto {
		g.fallimenti++
		return AutoNonAvviato
	}
	if !partito {
		g.fallimenti++
		return AutoNonPartito
	}
	g.fallimenti, g.visto, g.daTasso, g.partito = 0, true, true, ora()
	if riavvia {
		return AutoRiavviato
	}
	return AutoAvviato
}

// riapribile (con g.mu preso): l'HWiNFO acceso è di Tasso e gira da almeno autoRiavvioDopo. Se chi chiama
// sa che è il processo avviato da Tasso (c.DiTasso, G7-01: in qualunque modo) conta l'ora di avvio di QUEL
// processo (un HWiNFO riaperto da poco da un tocco non si riapre subito, anche se il giro automatico ne
// aveva aperto uno ore prima); se no vale il ricordo del giro automatico (g.daTasso). Ora di avvio
// sconosciuta o nel futuro: non si riapre (mai a ripetizione).
func (g *Guardiano) riapribile(c CasoAuto, adesso time.Time) bool {
	if c.DiTasso {
		return !c.PartitoDiTasso.IsZero() && adesso.Sub(c.PartitoDiTasso) >= autoRiavvioDopo
	}
	return g.daTasso && !g.partito.IsZero() && adesso.Sub(g.partito) >= autoRiavvioDopo
}

// puoAvviare: "" se i limiti permettono un avvio adesso, se no il motivo (con g.mu preso).
func (g *Guardiano) puoAvviare(ora time.Time) string {
	switch {
	case g.fallimenti >= AutoMaxFallimenti:
		return AutoFallimenti
	case g.firmaNo:
		return AutoFirmaNo
	case !g.chiusoAMano.IsZero() && ora.Sub(g.chiusoAMano) < AutoRispettaChiusura:
		return AutoChiusoAMano
	case !g.ultimo.IsZero() && ora.Sub(g.ultimo) < AutoOgni:
		return AutoPresto
	}
	return ""
}
