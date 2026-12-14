package boostpiu

// risultato.go (giro 9, misura vera di Sergio: League of Legends a 144 Hz, senza Boost 188 FPS medi,
// con Boost 160 e 168): il riepilogo del Boost e il giudizio del Test Boost.
// Regole decise con Sergio: frasi VERE ma positive, mai FPS promessi, numeri mai nascosti.
//  1. Riepilogo (Sessione, Righe): solo quello che il Boost ha fatto DAVVERO in questa sessione, con le
//     cifre vere ("✓ Memoria liberata: 312 MB", "✓ 3 programmi in sottofondo rallentati"…); se non ha
//     cambiato niente "✓ Boost attivo: il PC era già sistemato". Mai cose non fatte.
//  2. Giudizio: una sola misura di gioco libero varia molto (in LoL i fotogrammi andavano da 40 a 110
//     FPS), quindi tra -10% e +5% è rumore: "Nessuna differenza misurabile".
//  3. I numeri veri (Dettagli) in una riga che la finestra apre a richiesta ("Dettagli").
// La finestra (ui/index.html, boostRighe e boostGiudizioTesto) scrive le stesse frasi tradotte.

import (
	"fmt"
	"math"
)

// Soglie del giudizio (in % sugli FPS medi, una misura senza e una con il Boost).
const (
	SogliaAiuta    = 5.0   // da +5% in su: il Boost aiuta
	SogliaNonAiuta = -10.0 // sotto -10% (e sotto la frequenza dello schermo): meglio giocare senza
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

// Tipi di giudizio (per i test e per la finestra).
const (
	GiudizioAiuta    = "aiuta"
	GiudizioUguale   = "uguale"    // dentro il rumore di una misura
	GiudizioMassimo  = "massimo"   // calo oltre il 10% ma sempre sopra la frequenza dello schermo: non si vede
	GiudizioNonAiuta = "non-aiuta" // calo oltre il 10% e sotto la frequenza dello schermo
)

// misuraValida: FPS medi veri (> 0 e finiti). Giro 10 (osservazione della squadra): con una misura
// rovinata (NaN, infinito) niente giudizio, mai "++Inf%" nella frase.
func misuraValida(v float64) bool { return v > 0 && !math.IsInf(v, 0) }

// Percentuale: la differenza degli FPS medi in %, arrotondata come la vede l'utente (+4,6% = +5%).
func Percentuale(senza, con float64) float64 {
	if !misuraValida(senza) || !misuraValida(con) {
		return 0
	}
	return math.Round((con-senza)/senza*100) + 0 // +0: niente "-0"
}

// Giudizio: tipo e frase del risultato. senza e con = FPS medi, hz = frequenza dello schermo
// (0 = non si sa).
//   - da +5% in su: "Il Boost aiuta: +X% FPS."
//   - calo oltre il 10% con gli FPS con Boost sotto la frequenza dello schermo (o frequenza non nota):
//     "Con questo gioco il Boost non aiuta: meglio giocare senza. Premi «Rimetti com'era»."
//   - tutto il resto: "Nessuna differenza misurabile: il tuo PC va già al massimo con questo gioco.";
//     un calo oltre il 10% sempre sopra la frequenza dello schermo (LoL di Sergio: 188 → 160 a 144 Hz)
//     non si vede: "Nessuna differenza visibile…" (vero: lo schermo ne mostra al massimo hz).
//   - se gli FPS con il Boost sono più degli hz: "Lo schermo mostra al massimo N immagini al secondo e
//     tu ne hai di più." (non con "aiuta").
func Giudizio(senza, con float64, hz int) (tipo, frase string) {
	if !misuraValida(senza) || !misuraValida(con) {
		return "", ""
	}
	d := Percentuale(senza, con)
	sopraHz := hz > 0 && con > float64(hz)
	rigaHz := ""
	if sopraHz {
		rigaHz = fmt.Sprintf(" Lo schermo mostra al massimo %d immagini al secondo e tu ne hai di più.", hz)
	}
	switch {
	case d >= SogliaAiuta:
		return GiudizioAiuta, fmt.Sprintf("Il Boost aiuta: +%.0f%% FPS.", d)
	case d < SogliaNonAiuta && (hz <= 0 || con < float64(hz)):
		return GiudizioNonAiuta, "Con questo gioco il Boost non aiuta: meglio giocare senza. Premi «Rimetti com'era»."
	case d < SogliaNonAiuta:
		return GiudizioMassimo, "Nessuna differenza visibile: il tuo PC va già al massimo con questo gioco." + rigaHz
	}
	return GiudizioUguale, "Nessuna differenza misurabile: il tuo PC va già al massimo con questo gioco." + rigaHz
}

// Dettagli: i numeri veri, in una riga piccola e neutra ("Senza Boost: 188 FPS · Con Boost: 168 FPS").
func Dettagli(senza, con float64) string {
	return fmt.Sprintf("Senza Boost: %.0f FPS · Con Boost: %.0f FPS", math.Round(senza), math.Round(con))
}
