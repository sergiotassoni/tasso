package modipc

import "sync"

// Guardia (correzioni-4, Caccia-4 BUG-C4-01 e Ufficio-4 U4-O3): la Modalità riunione (quando parte, quando
// la spegni e quando la spegne la guardia a fine chiamata) e lo script di una modalità del PC (a mano, dal
// Boost o dalla modalità gioco automatica) non lavorano mai insieme. Se no la modalità non vede la riunione
// che sta partendo (il suo file non c'è ancora) e salva come "tue" notifiche spente e piano al massimo messi
// dalla riunione, oppure riscrive il file di una riunione appena spenta.
type Guardia struct {
	mu       sync.Mutex
	riunione bool // la Modalità riunione sta cambiando
	modi     int  // script di modalità in corso
}

// RiunioneInizia: la Modalità riunione può cambiare adesso (nessuna modalità in corso). Se dice sì, va
// chiamata RiunioneFine quando ha finito.
func (g *Guardia) RiunioneInizia() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.riunione || g.modi > 0 {
		return false
	}
	g.riunione = true
	return true
}

// RiunioneFine: la Modalità riunione ha finito di cambiare.
func (g *Guardia) RiunioneFine() {
	g.mu.Lock()
	g.riunione = false
	g.mu.Unlock()
}

// Riunione: la Modalità riunione sta cambiando adesso.
func (g *Guardia) Riunione() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.riunione
}

// ModoInizia: lo script di una modalità può partire adesso (la riunione non sta cambiando). Se dice sì, va
// chiamata ModoFine quando ha finito.
func (g *Guardia) ModoInizia() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.riunione {
		return false
	}
	g.modi++
	return true
}

// ModoFine: lo script della modalità ha finito.
func (g *Guardia) ModoFine() {
	g.mu.Lock()
	if g.modi > 0 {
		g.modi--
	}
	g.mu.Unlock()
}

// Occupata (correzioni-5, SB5-01): la Modalità riunione sta cambiando o lo script di una modalità è in corso
// (per "Spegni del tutto il PC": mai a metà).
func (g *Guardia) Occupata() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.riunione || g.modi > 0
}
