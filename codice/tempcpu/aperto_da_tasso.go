package tempcpu

import "time"

// Giro 6 (G6-02): "Sistema HWiNFO" chiudeva l'HWiNFO acceso se il suo PERCORSO era quello dell'ultimo
// HWiNFO aperto da Tasso, e quel ricordo non si azzerava mai. Se l'utente chiudeva l'HWiNFO aperto da
// Tasso e poi lo riapriva lui dallo stesso Desktop, "Sistema HWiNFO" chiudeva il SUO HWiNFO.
// Adesso Tasso ricorda il PROCESSO che ha avviato lui: numero (PID), ora di avvio del processo
// (GetProcessTimes: un PID riusato da Windows ha un'altra ora) e percorso. Quando quel processo finisce
// il ricordo si azzera. Un HWiNFO aperto a mano dall'utente non è mai "di Tasso".

// Processo: un programma acceso. Creato zero = ora di avvio non letta (non è mai "di Tasso").
type Processo struct {
	PID      uint32
	Creato   time.Time
	Percorso string
}

// ApertoDaTasso: l'HWiNFO che Tasso ha avviato. Proc.PID == 0: avviato con un doppio clic (openUser,
// passando da Esplora file e dalla richiesta di Windows) e non ancora riconosciuto: è il primo HWiNFO
// con quel percorso partito DOPO Chiesto.
type ApertoDaTasso struct {
	Percorso string
	Chiesto  time.Time // un attimo prima che Tasso lo avviasse
	Proc     Processo
}

const (
	// AttesaRiconosci: un avvio con openUser non riconosciuto entro questo tempo si dimentica (meglio non
	// chiudere niente che chiudere un HWiNFO dell'utente).
	AttesaRiconosci = 3 * time.Minute
	// MarginePartenza: l'ora di avvio del processo può essere registrata pochissimo prima di Chiesto
	// (risoluzione dell'orologio di Windows).
	MarginePartenza = time.Second
)

// stesso: q è proprio il processo p (stesso PID, stessa ora di avvio, stesso file).
func stesso(p, q Processo) bool {
	return p.PID != 0 && !p.Creato.IsZero() && q.PID == p.PID && q.Creato.Equal(p.Creato) && StessoFile(q.Percorso, p.Percorso)
}

// Aggiorna: il ricordo guardando gli HWiNFO accesi adesso. Se il processo di Tasso non c'è più (chiuso,
// anche dall'utente) torna vuoto; un avvio non ancora riconosciuto si riconosce (il primo processo con
// quel percorso partito dopo Chiesto) o, passata AttesaRiconosci, si dimentica.
func (a ApertoDaTasso) Aggiorna(accesi []Processo, ora time.Time) ApertoDaTasso {
	if a.Percorso == "" {
		return ApertoDaTasso{}
	}
	if a.Proc.PID != 0 {
		for _, q := range accesi {
			if stesso(a.Proc, q) {
				return a
			}
		}
		return ApertoDaTasso{} // finito: il ricordo si azzera
	}
	var scelto Processo
	for _, q := range accesi {
		if q.PID == 0 || q.Creato.IsZero() || !StessoFile(q.Percorso, a.Percorso) || q.Creato.Before(a.Chiesto.Add(-MarginePartenza)) {
			continue // acceso PRIMA che Tasso lo avviasse: è dell'utente
		}
		if scelto.PID == 0 || q.Creato.Before(scelto.Creato) {
			scelto = q
		}
	}
	if scelto.PID != 0 {
		a.Proc = scelto
		return a
	}
	if ora.Sub(a.Chiesto) > AttesaRiconosci {
		return ApertoDaTasso{}
	}
	return a
}

// Adottabile (3.3.4): l'HWiNFO acceso che Tasso può riaprire quando la memoria è scaduta anche se non ricorda di
// averlo avviato lui: gira dalla copia di Tasso (la apre solo Tasso) oppure l'utente ha già toccato "Temp. CPU"
// (consenso). Con più HWiNFO accesi, o senza ora di avvio, non se ne sceglie nessuno.
func Adottabile(accesi []Processo, copia func(string) bool, consenso func(Processo) bool) (Processo, bool) {
	if len(accesi) != 1 {
		return Processo{}, false
	}
	q := accesi[0]
	if q.PID == 0 || q.Creato.IsZero() || q.Percorso == "" || !(copia(q.Percorso) || consenso(q)) {
		return Processo{}, false
	}
	return q, true
}

// MemoriaDura: nella versione gratuita HWiNFO spegne la memoria condivisa dopo 12 ore.
const MemoriaDura = 12 * time.Hour

// Riconosciuto: si sa quale processo è.
func (a ApertoDaTasso) Riconosciuto() bool { return a.Proc.PID != 0 }

// DiTasso: q è il processo avviato da Tasso (riconosciuto: PID, ora di avvio e percorso uguali).
func (a ApertoDaTasso) DiTasso(q Processo) bool {
	return a.Percorso != "" && stesso(a.Proc, q)
}

// RiapriDopoCopia (giro 6, G6-01): dopo "Sistema HWiNFO" o "Aggiorna la copia di HWiNFO", se Tasso ha
// chiuso un HWiNFO (la copia di prima o il suo HWiNFO dalle cartelle dell'utente), la copia protetta si
// riapre SUBITO, sia se la copia è riuscita sia se no (resta quella di prima), anche con "Avvia HWiNFO da
// solo" spento: è la conseguenza del pulsante premuto dall'utente, come un tocco. Mai durante "Togli Tasso
// dal PC" (fermo) e mai se una copia da aprire non c'è.
func RiapriDopoCopia(chiusoDaTasso, copiaEsiste, fermo bool) bool {
	return chiusoDaTasso && copiaEsiste && !fermo
}

// Acceso (giro 7, G7-01): il processo di Tasso tra quelli accesi adesso, se c'è.
func (a ApertoDaTasso) Acceso(accesi []Processo) (Processo, bool) {
	for _, q := range accesi {
		if a.DiTasso(q) {
			return q, true
		}
	}
	return Processo{}, false
}
