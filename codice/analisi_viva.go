// "Da liberare" e Salute del PC dal vivo: l'analisi (la stessa del pulsante e dell'avvio) si rifà da sola ogni
// minuto e mezzo mentre Tasso è acceso, così se si accumulano altri MB il numero sale da solo, in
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
			if time.Since(ultima) < analisiOgni {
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

// daLiberareOra: quanto toglierebbe adesso la pulizia consigliata secondo l'ultima analisi (la
// somma delle categorie, come daLiberare() in ui/index.html: sono tutte della pulizia consigliata).
// -1 = analisi non ancora arrivata.
func daLiberareOra() float64 {
	letturaAnalisi.mu.Lock()
	d := letturaAnalisi.dati
	letturaAnalisi.mu.Unlock()
	if d == nil {
		return -1
	}
	cat, ok := d["cat"].(map[string]interface{})
	if !ok {
		if j, ok := d["junk"].(float64); ok {
			return j
		}
		return -1
	}
	t := 0.0
	for _, v := range cat {
		if f, ok := v.(float64); ok && f > 0 {
			t += f
		}
	}
	return t
}
