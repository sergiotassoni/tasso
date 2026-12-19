package main

// Tasso Dock: la pulizia dall'isola. Il tasto Pulisci fa partire subito il livello scelto nelle
// impostazioni dell'isola (di base Media, la consigliata: circa 8 minuti); l'isola segue la pulizia vera
// (qualunque l'abbia fatta partire, anche Tasso) leggendo gli stessi eventi della finestra di Tasso,
// e alla fine dice quanto ha liberato davvero.

import (
	"math"
	"strconv"
	"sync"
	"time"
)

type dkPuliziaStato struct {
	mu      sync.Mutex
	attiva  bool
	livello int
	passi   []float64 // minuti stimati di ogni passaggio
	nomi    []string
	ora     int       // passaggio in corso
	frac    float64   // avanzamento vero dentro il passaggio (onStepProgress)
	prog    bool      // il passaggio manda l'avanzamento vero
	stima   float64   // la stima del tempo quando è arrivato il primo avanzamento vero (poi resta ferma)
	passoDa time.Time // quando è partito il passaggio in corso
	inizio  int64
}

var dkPul dkPuliziaStato

// dockSeguiPulizia: chiamata da emit per ogni evento della pulizia.
func dockSeguiPulizia(nome string, payload interface{}) {
	m, _ := payload.(map[string]interface{})
	switch nome {
	case "onRunStart":
		if lv, _ := m["level"].(int); lv <= 0 {
			return // Risolvi (livello 0) non è una pulizia
		}
		dkPul.mu.Lock()
		dkPul.attiva, dkPul.ora, dkPul.frac, dkPul.inizio = true, 0, 0, time.Now().Unix()
		dkPul.prog, dkPul.stima, dkPul.passoDa = false, 0, time.Now()
		dkPul.livello, _ = m["level"].(int)
		dkPul.passi, dkPul.nomi = nil, nil
		if l, ok := m["steps"].([]map[string]interface{}); ok {
			for _, s := range l {
				mi, _ := s["minutes"].(float64)
				n, _ := s["name"].(string)
				dkPul.passi = append(dkPul.passi, mi)
				dkPul.nomi = append(dkPul.nomi, n)
			}
		}
		dkPul.mu.Unlock()
	case "onStepStart":
		dkPul.mu.Lock()
		// 3.3.3: mai indietro (un evento arrivato in ritardo non riporta l'isola a un passaggio già finito)
		if i, ok := m["index"].(int); ok && i >= dkPul.ora {
			dkPul.ora = i
			dkPul.nuovoPasso()
		}
		dkPul.mu.Unlock()
	case "onStepDone":
		// come la finestra di Tasso: il passaggio finito conta intero, si passa al prossimo
		dkPul.mu.Lock()
		if i, ok := m["index"].(int); ok && i+1 >= dkPul.ora { // 3.3.3: mai indietro
			dkPul.ora = i + 1
			dkPul.nuovoPasso()
		}
		dkPul.mu.Unlock()
	case "onStepProgress":
		dkPul.mu.Lock()
		if i, ok := m["index"].(int); ok && i == dkPul.ora {
			if f, ok := m["frac"].(float64); ok && f >= 0 && f <= 1 {
				if !dkPul.prog {
					dkPul.prog, dkPul.stima = true, dkPul.stimaOra()
				}
				dkPul.frac = f
			}
		}
		dkPul.mu.Unlock()
	case "onRunDone":
		dkPul.mu.Lock()
		era := dkPul.attiva
		dkPul.attiva = false
		dkPul.mu.Unlock()
		if !era {
			return
		}
		lib, _ := m["freed"].(int64)
		ann, _ := m["cancelled"].(bool)
		sec, _ := m["seconds"].(int)
		fatti, _ := m["done"].(int)
		tot, _ := m["total"].(int)
		prob, _ := m["problemi"].(int)
		errore, _ := m["errore"].(bool)
		go func() {
			defer guard("dock:pulizia-esito")
			dati := map[string]interface{}{"liberato": lib, "annullata": ann && !errore, "errore": errore, "problemi": prob, "secondi": sec, "fatti": fatti, "totale": tot}
			if dockEventoMostra("pulizia", dati, 6*time.Second, true) {
				return
			}
			// l'isola non può mostrarlo (gioco davanti, isola nascosta): l'esito non si perde
			t := trGo("Pulizia finita")
			switch {
			case errore:
				t = trGo("Pulizia interrotta da un errore: apri Tasso per vedere cosa è successo.")
			case ann:
				t = trGo("Pulizia fermata")
			case lib > 0:
				t = trGo("Pulizia finita") + ": " + trGo("liberati") + " " + fmtBytes(lib)
			}
			// come nell'isola: si dice anche se qualche passaggio non è andato
			if !errore && !ann && prob > 0 {
				pp := "passaggi saltati o non riusciti"
				if prob == 1 {
					pp = "passaggio saltato o non riuscito"
				}
				t += " · " + strconv.Itoa(prob) + " " + trGo(pp)
			}
			trayAvvisoTesto("Tasso", t) // il testo è già tradotto qui sopra
		}()
	}
}

// nuovoPasso: un passaggio nuovo riparte da zero (con dkPul.mu preso).
func (p *dkPuliziaStato) nuovoPasso() {
	p.frac, p.prog, p.stima, p.passoDa = 0, false, 0, time.Now()
}

// stimaOra: quanto è avanti il passaggio in corso secondo il tempo passato, con la stessa formula
// della barra di Tasso (index.html, creepTimer): 1-e^(-1,6·t/durata), al massimo 0,92 (con dkPul.mu preso).
func (p *dkPuliziaStato) stimaOra() float64 {
	minuti := 1.0
	if p.ora >= 0 && p.ora < len(p.passi) {
		minuti = p.passi[p.ora]
	}
	sec := time.Since(p.passoDa).Seconds()
	return math.Min(0.92, 1-math.Exp(-1.6*sec/(60*math.Max(0.1, minuti))))
}

// dockPuliziaOra: l'avanzamento per l'isola (nil = nessuna pulizia). La percentuale è pesata
// sui minuti stimati di ogni passaggio e dentro il passaggio usa la stessa stima del tempo (o
// l'avanzamento vero, se il passaggio lo manda) della barra della finestra di Tasso.
func dockPuliziaOra() map[string]interface{} {
	dkPul.mu.Lock()
	defer dkPul.mu.Unlock()
	if !dkPul.attiva || !isRunning() {
		return nil
	}
	frac := dkPul.stimaOra()
	if dkPul.prog {
		frac = math.Min(0.99, math.Max(dkPul.stima, dkPul.frac))
	}
	var tot, fatto float64
	for i, mi := range dkPul.passi {
		if mi <= 0 {
			mi = 0.1
		}
		tot += mi
		if i < dkPul.ora {
			fatto += mi
		} else if i == dkPul.ora {
			fatto += mi * frac
		}
	}
	perc := 0.0
	if tot > 0 {
		perc = fatto * 100 / tot
	}
	if perc > 99 {
		perc = 99 // il 100% lo dice solo la fine vera
	}
	// n e passo mai oltre l'ultimo passaggio (dopo l'ultimo onStepDone, prima di onRunDone)
	n := dkPul.ora
	if n >= len(dkPul.passi) {
		n = len(dkPul.passi) - 1
	}
	if n < 0 {
		n = 0
	}
	passo := ""
	if n < len(dkPul.nomi) {
		passo = dkPul.nomi[n]
	}
	return map[string]interface{}{"perc": perc, "passo": trGo(passo), "n": n + 1, "di": len(dkPul.passi), "livello": dkPul.livello, "da": dkPul.inizio}
}

// dockPulisci: fa partire la pulizia del livello scelto per l'isola, senza aprire Tasso.
func dockPulisci() string {
	if runningGame() != "" {
		return "C'è un gioco aperto: la pulizia la fai a gioco chiuso."
	}
	dkPul.mu.Lock()
	seguita := dkPul.attiva
	dkPul.mu.Unlock()
	if isRunning() && !seguita {
		// un lavoro di Tasso che l'isola non segue (Risolvi, un passaggio da solo): niente "già in corso"
		return "Tasso sta lavorando: riprova quando ha finito."
	}
	lv := dockImp().LivelloPulizia
	r := startLevel(lv, fineAcceso, true)
	switch r {
	case "ok":
		return "ok"
	case "busy":
		return "Una pulizia è già in corso."
	}
	return r
}

// dockMinutiLivelli: quanto dura circa ogni livello (1…5), con gli stessi passaggi di startLevel.
func dockMinutiLivelli() []float64 {
	m := make([]float64, 5)
	ufficio := officeMode()
	for _, s := range allSteps {
		if s.Level <= 0 || (ufficio && s.ID == "game_cache") {
			continue
		}
		for lv := s.Level; lv <= 5; lv++ {
			m[lv-1] += s.Minutes
		}
	}
	return m
}
