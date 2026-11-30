// "Da liberare" e Salute del PC dal vivo: l'analisi (la stessa del pulsante e dell'avvio) si rifà da sola ogni
// minuto e mezzo mentre guardi Tasso o l'isola aperta (altrimenti ogni 15 minuti), così se si accumulano altri MB il numero sale da solo, in
// Tasso e nell'isola. Mai durante una partita, il Boost, una pulizia o Ottimizza tutto: lì il
// disco serve ad altro (il numero si rifà subito dopo).

package main

import (
	"time"
)

const (
	analisiOgni = 90 * time.Second
	saluteOgni  = 10 * time.Minute // la Salute del PC pesa di più: ogni 10 minuti
)

func startAnalisiViva() {
	go func() {
		defer guard("analisi viva")
		ultima, salute := time.Now(), time.Now()
		for {
			time.Sleep(10 * time.Second)
			// ogni minuto e mezzo se qualcuno guarda il numero (Tasso o l'isola aperti),
			// altrimenti ogni 15 minuti: l'analisi fa lavorare il disco
			ogni := analisiOgni
			if !dockGuarda() && !tassoVisibile() {
				ogni = 15 * time.Minute
			}
			if time.Since(ultima) < ogni {
				continue
			}
			if gamePid.Load() != 0 || isRunning() || ottInCorso.Load() {
				continue
			}
			if on, _ := boostInfo()["on"].(bool); on {
				continue
			}
			ultima = time.Now()
			analyze(false)
			if time.Since(salute) >= saluteOgni {
				salute = time.Now()
				async("health", healthCheck)
			}
		}
	}()
}

// daLiberareOra: quanto toglierebbe adesso la pulizia del livello dato (1 Classica … 5 Eccezionale)
// secondo l'ultima analisi: la somma delle categorie misurate che quel livello pulisce davvero
// (come daLiberare() in ui/index.html, che usa il livello consigliato). Così il numero accanto al
// tasto Pulisci dell'isola è quello che il suo livello libera. -1 = analisi non ancora arrivata
// o l'ultima non riuscita.
func daLiberareOra(livello int) float64 {
	letturaAnalisi.mu.Lock()
	d, ok := letturaAnalisi.dati, letturaAnalisi.riuscita
	letturaAnalisi.mu.Unlock()
	if d == nil || !ok {
		return -1 // l'ultima analisi è fallita: come Tasso, "—" e non il numero di prima
	}
	cat, ok := d["cat"].(map[string]interface{})
	if !ok {
		if j, ok := d["junk"].(float64); ok {
			return j
		}
		return -1
	}
	ufficio := officeMode()
	t := 0.0
	for _, s := range allSteps {
		if s.Level <= 0 || s.Level > livello || (ufficio && s.ID == "game_cache") {
			continue
		}
		if f, ok := cat[s.ID].(float64); ok && f > 0 {
			t += f
		}
	}
	return t
}
