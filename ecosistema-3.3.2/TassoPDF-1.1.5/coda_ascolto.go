// Tasso PDF - Copyright (C) 2026 Sergio Tassoni - GPL-3.0-or-later (vedi LICENSE).

package main

import (
	"runtime/debug"
	"time"
)

// voceCoda: una riga della coda: "modo\tpercorso" ("mostra\t" = solo in primo piano).
type voceCoda struct{ modo, percorso string }

// pausaCoda (giro 3, P2): la coda non si legge più ogni 300 ms per sempre. La copia che passa i
// suoi file accende un evento di Windows (coda_windows.go) e la finestra si sveglia subito; il
// file si guarda da solo solo ogni pausaCoda, per sicurezza (per esempio con una copia vecchia di
// Tasso PDF che non accende l'evento).
const pausaCoda = 10 * time.Second

// ascoltaCodaCon: il giro di ascolto, senza Windows (per i test).
//   - aspetta(d): aspetta l'evento o al massimo d; false = basta, il programma si chiude;
//   - leggi: le voci arrivate; arrivate: cosa farne;
//   - errore: una panic in un giro si scrive (errori.txt) e l'ascolto continua: non chiude
//     Tasso PDF.
func ascoltaCodaCon(aspetta func(time.Duration) bool, leggi func() []voceCoda, arrivate func([]voceCoda), errore func(r interface{}, stack []byte)) {
	// un giro subito (quello che è arrivato prima che l'evento ci fosse), poi solo al risveglio
	for {
		func() {
			defer func() {
				if r := recover(); r != nil && errore != nil {
					errore(r, debug.Stack())
				}
			}()
			if vv := leggi(); len(vv) > 0 {
				arrivate(vv)
			}
		}()
		if !aspetta(pausaCoda) {
			return
		}
	}
}
