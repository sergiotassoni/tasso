// Package erroriregistro decide quanti "errori fermati" (logs\crash.txt) scrivere in una sola apertura
// di Tasso. Assemblaggio 3.3.2 (Officina SW-04, Caccia ⚪-7): crash.txt si accorciava solo
// all'apertura di Tasso (oltre 1 MB); con il PC acceso per settimane e un errore che si ripete ogni
// pochi secondi cresceva senza limite fino alla chiusura.
// Regola: per ogni punto del codice al massimo MaxPerPunto errori con la pila intera, poi UNA riga
// "altri errori uguali non scritti"; e niente più righe se il file ha già passato MaxByte (si
// accorcia alla prossima apertura, come prima). Senza Windows: si prova anche su Linux.
package erroriregistro

import "sync"

const (
	MaxPerPunto = 20
	MaxByte     = 2 << 20
)

// Cosa fare con un errore.
const (
	Niente = iota // non scrivere
	Scrivi        // scrivi l'errore con la sua pila
	Avvisa        // scrivi solo la riga "altri errori uguali non scritti"
)

// Conta: quante volte è stato fermato un errore in ogni punto, in questa apertura.
type Conta struct {
	mu sync.Mutex
	n  map[string]int
}

// Decidi: cosa fare con un errore fermato in "dove", con il file grande dimensione byte.
func (c *Conta) Decidi(dove string, dimensione int64) int {
	c.mu.Lock()
	if c.n == nil {
		c.n = map[string]int{}
	}
	// i punti sono nomi scritti nel codice (guard("…")): pochi, la mappa non cresce senza limite
	c.n[dove]++
	n := c.n[dove]
	c.mu.Unlock()
	switch {
	case dimensione > MaxByte:
		return Niente
	case n <= MaxPerPunto:
		return Scrivi
	case n == MaxPerPunto+1:
		return Avvisa
	}
	return Niente
}
