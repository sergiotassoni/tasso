package dock

import "sync"

// correzioni-6 (Sergio 13/12, isola di lato chiusa "tagliata a metà": si vedeva solo il ping).
// La pagina dell'isola manda le sue misure (goDockMisura) e Go le riceve in fili separati: l'ordine
// di arrivo non è garantito. All'avvio la pagina misura prima l'isola orizzontale (non sa ancora
// che sta di lato: 260x64) e subito dopo quella di lato (68x194): se la prima arrivava per ultima,
// la finestra restava alta 64 px e mostrava solo il pezzo centrale dell'isola alta 172.
// OrdineMisure tiene solo le misure più nuove (per ora della pagina) e solo quelle fatte con lo
// stesso verso (di lato o in alto/in basso) del posto scelto adesso.

// Verticale: il posto è di lato (sinistra o destra).
func Verticale(posto string) bool { return posto == "sx" || posto == "dx" }

// OrdineMisure: lo zero è pronto.
type OrdineMisure struct {
	mu     sync.Mutex
	ultima map[string]float64 // stato → ora (della pagina, ms) dell'ultima misura tenuta
}

// Vale: la misura dello stato st, fatta dalla pagina col posto postoPagina all'ora quando (ms,
// performance.timeOrigin + performance.now(): cresce anche fra una pagina e la successiva), si usa
// adesso che il posto scelto è postoOra. quando <= 0: pagina vecchia senza ora (si tiene).
func (o *OrdineMisure) Vale(st, postoPagina, postoOra string, quando float64) bool {
	if postoPagina != "" && Verticale(postoPagina) != Verticale(postoOra) {
		return false // misurata con l'altro verso: non va bene per la finestra di adesso
	}
	if quando <= 0 {
		return true
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.ultima == nil {
		o.ultima = map[string]float64{}
	}
	if quando < o.ultima[st] {
		return false // arrivata dopo una più nuova
	}
	o.ultima[st] = quando
	return true
}

// Azzera: correzioni-7b (caccia-7 C7-01). Pagina nuova (goDockPronta: cambio lingua, WebView2 ripartito):
// si dimenticano le ore della pagina vecchia. Se l'orologio del PC è tornato indietro, la pagina nuova ha
// ore più piccole e senza questo tutte le sue misure verrebbero rifiutate.
func (o *OrdineMisure) Azzera() {
	o.mu.Lock()
	o.ultima = nil
	o.mu.Unlock()
}

// ChiaveMisura: correzioni-7b (C7-02). Lo stato più il verso del posto: "filo" in alto/in basso,
// "filo|lato" di lato. Usata da tutti e due i freni del ridimensionamento.
func ChiaveMisura(stato, posto string) string {
	if Verticale(posto) {
		return stato + "|lato"
	}
	return stato
}

// CodaMisure: correzioni-7b (caccia-7 C7-03). Le misure tenute da OrdineMisure si applicano una alla
// volta, nello stesso ordine, da un solo lavoratore (prima ognuna partiva in un filo suo e due misure
// potevano applicarsi al contrario). Metti non aspetta mai: il filo della pagina non resta fermo.
// Lo zero è pronto.
type CodaMisure struct {
	mu     sync.Mutex
	lavori []func()
	va     bool // il lavoratore è già in giro
}

// ValeEMetti: controllo d'ordine e messa in coda sotto lo stesso lucchetto, così l'ordine della coda è
// quello dei controlli. Restituisce Vale.
func (c *CodaMisure) ValeEMetti(o *OrdineMisure, st, postoPagina, postoOra string, quando float64, f func()) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !o.Vale(st, postoPagina, postoOra, quando) {
		return false
	}
	c.lavori = append(c.lavori, f)
	if !c.va {
		c.va = true
		go c.lavora()
	}
	return true
}

func (c *CodaMisure) lavora() {
	for {
		c.mu.Lock()
		if len(c.lavori) == 0 {
			c.va = false
			c.mu.Unlock()
			return
		}
		f := c.lavori[0]
		c.lavori[0] = nil
		c.lavori = c.lavori[1:]
		c.mu.Unlock()
		func() {
			defer func() { _ = recover() }() // un lavoro che cade non ferma la coda (f ha comunque il suo guard)
			f()
		}()
	}
}
