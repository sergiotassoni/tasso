package boostpiu

// risultato.go (giro 9, misura vera di Sergio: League of Legends a 144 Hz, senza Boost 188 FPS medi,
// con Boost 160 e 168): il riepilogo del Boost e il giudizio del Test Boost.
// Regole decise con Sergio: frasi VERE ma positive, mai FPS promessi, numeri mai nascosti.
//  1. Riepilogo (Sessione, Righe): solo quello che il Boost ha fatto DAVVERO in questa sessione, con le
//     cifre vere ("✓ Memoria liberata: 312 MB", "✓ 3 programmi in sottofondo rallentati"…); se non ha
//     cambiato niente "✓ Boost attivo: il PC era già sistemato". Mai cose non fatte.
//  2. Giudizio: una sola misura di gioco libero varia molto (in LoL i fotogrammi andavano da 40 a 110
//     FPS). 3.3.3 (P24, P91): il Test Boost fa 4 giri alternati (GiudizioGiri), guarda prima i cali
//     e gli scatti, ha soglie uguali nei due sensi e, se va peggio, il Boost si spegne per quel gioco.
//  3. I numeri veri (Dettagli) in una riga che la finestra apre a richiesta ("Dettagli").
// La finestra (ui/index.html, boostRighe e boostGiudizioTesto) scrive le stesse frasi tradotte.

import (
	"fmt"
	"math"
)

// Sessione: quello che il Boost ha cambiato DAVVERO da quando è acceso (boost.go, bSess). Ogni campo
// si riempie solo dopo che l'azione è riuscita.
type Sessione struct {
	Da          int64    `json:"da"`                    // acceso alle (secondi Unix)
	MemoriaMB   int      `json:"mb,omitempty"`          // memoria tolta ai programmi in sottofondo (misurata prima e dopo)
	Rallentati  []string `json:"rallentati,omitempty"`  // programmi in sottofondo con priorità più bassa
	Chiusi      []string `json:"chiusi,omitempty"`      // programmi in sottofondo chiusi (si riaprono)
	Ricerca     bool     `json:"ricerca,omitempty"`     // indicizzazione della Ricerca di Windows in pausa
	Gaming      bool     `json:"gaming,omitempty"`      // modalità Gaming di Tasso accesa (notifiche in pausa)
	ModoGioco   bool     `json:"modoGioco,omitempty"`   // Modalità Gioco di Windows accesa (prima era spenta)
	Piano       bool     `json:"piano,omitempty"`       // piano Prestazioni elevate messo (prima ce n'era un altro)
	Regolazioni []string `json:"regolazioni,omitempty"` // regolazioni accese: "gamedvr", "winopt"
	Mouse       bool     `json:"mouse,omitempty"`       // accelerazione del mouse tolta
	Timer       bool     `json:"timer,omitempty"`       // timer di Windows a 1 ms
}

// AggiungiNomi: l'elenco con i nomi nuovi in più (senza doppioni, al massimo MaxPriorita).
func AggiungiNomi(l []string, nuovi ...string) []string {
	for _, n := range nuovi {
		if n == "" || len(l) >= MaxPriorita {
			continue
		}
		if !contiene(l, n) {
			l = append(l, n)
		}
	}
	return l
}

// Righe: il riepilogo, una riga per azione fatta davvero.
func Righe(s Sessione) []string {
	var r []string
	if s.MemoriaMB > 0 {
		r = append(r, fmt.Sprintf("✓ Memoria liberata: %d MB", s.MemoriaMB))
	}
	switch n := len(s.Rallentati); {
	case n == 1:
		r = append(r, "✓ 1 programma in sottofondo rallentato")
	case n > 1:
		r = append(r, fmt.Sprintf("✓ %d programmi in sottofondo rallentati", n))
	}
	switch n := len(s.Chiusi); {
	case n == 1:
		r = append(r, "✓ 1 programma in sottofondo chiuso")
	case n > 1:
		r = append(r, fmt.Sprintf("✓ %d programmi in sottofondo chiusi", n))
	}
	if s.Ricerca {
		r = append(r, "✓ Ricerca di Windows in pausa")
	}
	if s.Gaming {
		r = append(r, "✓ Modalità Gaming accesa: notifiche in pausa")
	}
	if s.ModoGioco {
		r = append(r, "✓ Modalità Gioco di Windows accesa")
	}
	if s.Piano {
		r = append(r, "✓ Piano Prestazioni elevate")
	}
	for _, id := range s.Regolazioni {
		switch id {
		case "gamedvr":
			r = append(r, "✓ Registrazione in background spenta")
		case "winopt":
			r = append(r, "✓ Ottimizzazioni per i giochi in finestra accese")
		}
	}
	if s.Mouse {
		r = append(r, "✓ Accelerazione del mouse tolta")
	}
	if s.Timer {
		r = append(r, "✓ Timer di Windows più preciso")
	}
	if len(r) == 0 {
		r = append(r, "✓ Boost attivo: il PC era già sistemato")
	}
	return r
}

// AttivoDa: "Boost attivo da M min" (minuti interi da quando è acceso; meno di un minuto = 0).
func AttivoDa(da, adesso int64) int {
	if da <= 0 || adesso <= da {
		return 0
	}
	return int((adesso - da) / 60)
}

// Tipi di giudizio (per i test e per la finestra). 3.3.3 (P24, C1A-6): niente più "massimo": un calo
// oltre il rumore è sempre "non aiuta", anche sopra la frequenza dello schermo (punto 91: MAI MENO FPS).
const (
	GiudizioAiuta    = "aiuta"
	GiudizioUguale   = "uguale"    // dentro il rumore della misura
	GiudizioNonAiuta = "non-aiuta" // con il Boost va peggio (FPS medi O cali)
	GiudizioRifai    = "rifai"     // Test Boost: il gioco è cambiato troppo durante il test
)

// Frasi del giudizio (3.3.3, P91): ogni frase positiva parla di stabilità, mai di "+X FPS". I numeri
// veri restano nei "Dettagli" della finestra.
const (
	FraseAiuta    = "Il Boost aiuta: partita più fluida, meno cali."
	FraseUguale   = "Nessuna differenza misurabile: con questo gioco il Boost non cambia le cose."
	FraseNonAiuta = "Con questo gioco il Boost non aiuta: meglio giocare senza. Premi «Rimetti com'era»."
	// FraseNonAiutaSpento e FraseRifai: scritte uguali a quelle della pagina (P24-UI e P91-UI, lotto M)
	// F2-6: Tasso ha già spento il Boost da solo (niente "Premi «Rimetti com'era»") e con questo gioco
	// non lo accende nemmeno a mano finché non rifai il Test Boost
	FraseNonAiutaSpento = "Con questo gioco il Boost non aiuta: l'ho spento. Con questo gioco resta spento finché non rifai il Test Boost."
	FraseSpentoPerGioco = "Con questo gioco resta spento finché non rifai il Test Boost."
	FraseRifai          = "Il gioco è cambiato troppo durante il test (zona diversa, caricamento, menu). Rifallo restando nello stesso posto."
	FraseHz             = "Lo schermo mostra al massimo %d immagini al secondo e tu ne hai di più."
)

// Soglie (in %). Una misura sola di gioco libero varia facilmente del 5-10% (FPS medi) e di più nei cali
// (1% low): per due misure sole (confronto della cronologia) le soglie sono larghe e UGUALI nei due sensi.
const (
	SogliaUnaMedia = 10.0 // FPS medi, una misura senza e una con
	SogliaUnaCali  = 15.0 // 1% low, una misura senza e una con
	SogliaGiri     = 5.0  // Test Boost a 4 giri: soglia minima (si alza fino al rumore misurato)
	RumoreMaxMedia = 15.0 // Test Boost: oltre, il gioco è cambiato troppo ("rifai")
	RumoreMaxCali  = 25.0
)

// Misura: i numeri di un giro di misura (fpsResult in boost.go).
type Misura struct {
	Avg       float64 // FPS medi
	Low1      float64 // 1% low ("cali")
	StutterPM float64 // scatti al minuto
}

// misuraValida: FPS medi veri (> 0 e finiti). Giro 10 (osservazione della squadra): con una misura
// rovinata (NaN, infinito) niente giudizio, mai "++Inf%" nella frase.
func misuraValida(v float64) bool { return v > 0 && !math.IsInf(v, 0) && !math.IsNaN(v) }

// Percentuale: la differenza degli FPS medi in %, arrotondata SOLO per scriverla (+4,6% = +5%).
// Il giudizio usa il valore vero (C1A-6: l'arrotondamento aiutava sempre il Boost).
func Percentuale(senza, con float64) float64 {
	if !misuraValida(senza) || !misuraValida(con) {
		return 0
	}
	return math.Round((con-senza)/senza*100) + 0 // +0: niente "-0"
}

func diffPct(senza, con float64) float64 { return (con - senza) / senza * 100 }

func rigaHz(hz int, con float64) string {
	if hz > 0 && con > float64(hz) {
		return " " + fmt.Sprintf(FraseHz, hz)
	}
	return ""
}

// Giudizio: confronto di UNA misura senza e UNA con il Boost (cronologia, fpsCompare). Soglie uguali nei
// due sensi: FPS medi ±10%, cali ±15%. Peggio sui medi O sui cali = "non aiuta" (punto 91).
func Giudizio(senza, con Misura, hz int) (tipo, frase string) {
	if !misuraValida(senza.Avg) || !misuraValida(con.Avg) {
		return "", ""
	}
	dm := diffPct(senza.Avg, con.Avg)
	dc := 0.0
	if misuraValida(senza.Low1) && misuraValida(con.Low1) {
		dc = diffPct(senza.Low1, con.Low1)
	}
	switch {
	case dm <= -SogliaUnaMedia || dc <= -SogliaUnaCali:
		return GiudizioNonAiuta, FraseNonAiuta
	case dc >= SogliaUnaCali || dm >= SogliaUnaMedia:
		return GiudizioAiuta, FraseAiuta
	}
	return GiudizioUguale, FraseUguale + rigaHz(hz, con.Avg)
}

// Esito del Test Boost a 4 giri (GiudizioGiri). Effetti e rumori in %, NON arrotondati.
type Esito struct {
	Tipo, Frase             string
	EffettoMedia            float64 // + = con il Boost più FPS medi
	EffettoCali             float64 // + = con il Boost cali più alti (meglio)
	RumoreMedia, RumoreCali float64 // quanto cambia il gioco da solo (le due misure senza)
	ScattiSenza, ScattiCon  float64 // scatti al minuto, media dei due giri
}

// effettoGiri: la stima che annulla la deriva (PC che si scalda, mappa che cambia piano piano).
// Ordine S1 C1 S2 C2: ogni "con" si confronta con i "senza" che gli stanno intorno e viceversa.
//
//	e1 = C1/((S1+S2)/2) - 1, e2 = 1 - S2/((C1+C2)/2), effetto = (e1+e2)/2, rumore = |S1-S2|/((S1+S2)/2)
//
// Con una deriva lineare il suo peso è zero. Risultati in %.
func effettoGiri(s1, c1, s2, c2 float64) (effetto, e1, e2, rumore float64) {
	ms, mc := (s1+s2)/2, (c1+c2)/2
	e1 = (c1/ms - 1) * 100
	e2 = (1 - s2/mc) * 100
	return (e1 + e2) / 2, e1, e2, math.Abs(s1-s2) / ms * 100
}

// opposte: le due coppie dicono cose opposte (una oltre +soglia, l'altra oltre -soglia).
func opposte(e1, e2, soglia float64) bool {
	return (e1 >= soglia && e2 <= -soglia) || (e1 <= -soglia && e2 >= soglia)
}

// GiudizioGiri (P24, E7 M1): il giudizio del Test Boost con 4 giri S1 C1 S2 C2.
//   - gioco cambiato troppo (rumore oltre RumoreMax* o coppie opposte) -> "rifai";
//   - peggio oltre la soglia sui FPS medi O sui cali O più scatti -> "non aiuta" (punto 91);
//   - meglio oltre la soglia sui cali (o meno scatti, o FPS medi) -> "aiuta" (frase sulla stabilità);
//   - altrimenti "nessuna differenza misurabile".
//
// La soglia è uguale nei due sensi: max(SogliaGiri, rumore misurato).
func GiudizioGiri(s1, c1, s2, c2 Misura, hz int) Esito {
	for _, m := range []Misura{s1, c1, s2, c2} {
		if !misuraValida(m.Avg) {
			return Esito{}
		}
	}
	var e Esito
	var em1, em2, ec1, ec2 float64
	e.EffettoMedia, em1, em2, e.RumoreMedia = effettoGiri(s1.Avg, c1.Avg, s2.Avg, c2.Avg)
	cali := misuraValida(s1.Low1) && misuraValida(c1.Low1) && misuraValida(s2.Low1) && misuraValida(c2.Low1)
	if cali {
		e.EffettoCali, ec1, ec2, e.RumoreCali = effettoGiri(s1.Low1, c1.Low1, s2.Low1, c2.Low1)
	}
	e.ScattiSenza, e.ScattiCon = (s1.StutterPM+s2.StutterPM)/2, (c1.StutterPM+c2.StutterPM)/2
	sogliaM, sogliaC := math.Max(SogliaGiri, e.RumoreMedia), math.Max(SogliaGiri, e.RumoreCali)
	// scatti: differenza che conta solo se grande (almeno 3 al minuto e un terzo), oltre il rumore e
	// nello STESSO verso in tutte e due le coppie (F2-4: prima 3 scatti in tutto nei giri "con" e 0 nei
	// "senza" bastavano a dire "non aiuta" e a bloccare il Boost per quel gioco: rumore puro)
	sogliaS := math.Max(3, math.Max(math.Abs(s1.StutterPM-s2.StutterPM), e.ScattiSenza/3))
	piuScatti := c1.StutterPM > s1.StutterPM && c2.StutterPM > s2.StutterPM && e.ScattiCon-e.ScattiSenza >= sogliaS
	menoScatti := c1.StutterPM < s1.StutterPM && c2.StutterPM < s2.StutterPM && e.ScattiSenza-e.ScattiCon >= sogliaS
	switch {
	case e.RumoreMedia > RumoreMaxMedia || (cali && e.RumoreCali > RumoreMaxCali) ||
		opposte(em1, em2, SogliaGiri) || (cali && opposte(ec1, ec2, SogliaGiri)):
		e.Tipo, e.Frase = GiudizioRifai, FraseRifai
	case e.EffettoMedia <= -sogliaM || (cali && e.EffettoCali <= -sogliaC) || piuScatti:
		e.Tipo, e.Frase = GiudizioNonAiuta, FraseNonAiutaSpento
	case (cali && e.EffettoCali >= sogliaC) || menoScatti || e.EffettoMedia >= sogliaM:
		e.Tipo, e.Frase = GiudizioAiuta, FraseAiuta
	default:
		e.Tipo, e.Frase = GiudizioUguale, FraseUguale+rigaHz(hz, (c1.Avg+c2.Avg)/2)
	}
	return e
}

// Dettagli: i numeri veri, in una riga piccola e neutra ("Senza Boost: 188 FPS · Con Boost: 168 FPS").
func Dettagli(senza, con float64) string {
	return fmt.Sprintf("Senza Boost: %.0f FPS · Con Boost: %.0f FPS", math.Round(senza), math.Round(con))
}
