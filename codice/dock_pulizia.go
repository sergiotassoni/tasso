package main

// Tasso Dock: la pulizia dall'isola. Il tasto Pulisci fa partire subito il livello scelto nelle
// impostazioni dell'isola (di base Media, la consigliata: circa 8 minuti); l'isola segue la pulizia vera
// (qualunque l'abbia fatta partire, anche Tasso) leggendo gli stessi eventi della finestra di Tasso,
// e alla fine dice quanto ha liberato davvero.

import (
	"sync"
	"time"
)

type dkPuliziaStato struct {
	mu      sync.Mutex
	attiva  bool
	livello int
	passi   []float64 // minuti stimati di ogni passaggio
	nomi    []string
	ora     int     // passaggio in corso
	frac    float64 // avanzamento dentro il passaggio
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
		if i, ok := m["index"].(int); ok {
			dkPul.ora, dkPul.frac = i, 0
		}
		dkPul.mu.Unlock()
	case "onStepProgress":
		dkPul.mu.Lock()
		if i, ok := m["index"].(int); ok && i == dkPul.ora {
			if f, ok := m["frac"].(float64); ok && f >= 0 && f <= 1 {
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
		go dockEvento("pulizia", map[string]interface{}{"liberato": lib, "annullata": ann && !errore, "errore": errore, "problemi": prob, "secondi": sec, "fatti": fatti, "totale": tot}, 9*time.Second, true)
	}
}

// dockPuliziaOra: l'avanzamento per l'isola (nil = nessuna pulizia). La percentuale è pesata
// sui minuti stimati di ogni passaggio, come la barra della finestra di Tasso.
func dockPuliziaOra() map[string]interface{} {
	dkPul.mu.Lock()
	defer dkPul.mu.Unlock()
	if !dkPul.attiva || !isRunning() {
		return nil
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
			fatto += mi * dkPul.frac
		}
	}
	perc := 0.0
	if tot > 0 {
		perc = fatto * 100 / tot
	}
	if perc > 99 {
		perc = 99 // il 100% lo dice solo la fine vera
	}
	passo := ""
	if dkPul.ora >= 0 && dkPul.ora < len(dkPul.nomi) {
		passo = dkPul.nomi[dkPul.ora]
	}
	return map[string]interface{}{"perc": perc, "passo": trGo(passo), "n": dkPul.ora + 1, "di": len(dkPul.passi), "livello": dkPul.livello, "da": dkPul.inizio}
}

// dockPulisci: fa partire la pulizia del livello scelto per l'isola, senza aprire Tasso.
func dockPulisci() string {
	if runningGame() != "" {
		return "C'è un gioco aperto: la pulizia la fai a gioco chiuso."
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
