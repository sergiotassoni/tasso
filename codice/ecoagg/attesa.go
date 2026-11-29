package ecoagg

import "time"

// Attesa di Tasso Cattura durante "Aggiorna ora" (REVISIONE-33, N3): se Cattura sta registrando,
// Tasso aspetta che finisca e salvi, poi aspetta anche la fine del gioco. Si può annullare in ogni
// momento. Se l'attesa è durata tanto, alla fine l'aggiornamento non parte da solo: serve di
// nuovo "Aggiorna ora" (intanto potresti esserti allontanato, e l'installatore scaricato può
// essere vecchio).

// EsitoAttesa: come è finita l'attesa.
type EsitoAttesa int

const (
	AttesaFinita       EsitoAttesa = iota // si può aggiornare adesso
	AttesaAnnullata                       // hai premuto Annulla
	AttesaRegistra                        // dopo il tempo massimo Cattura registra ancora
	AttesaGioco                           // dopo il tempo massimo il gioco è ancora aperto
	AttesaDaConfermare                    // tutto finito, ma dopo troppo tempo: serve di nuovo "Aggiorna ora"
)

// Fase: cosa sta aspettando adesso (per il messaggio).
type Fase int

const (
	FaseRegistra Fase = iota // Cattura sta registrando o salvando
	FaseGioco                // la registrazione è salva, il gioco è ancora aperto
)

// Attesa: i controlli e i tempi. Registra e Gioco si chiamano spesso; Annullata ancora più spesso.
type Attesa struct {
	Registra  func() bool // Tasso Cattura (aperto) sta registrando o salvando
	Gioco     func() bool // c'è un gioco aperto
	Annullata func() bool // hai premuto Annulla
	Fase      func(Fase)  // la fase cambia (per il messaggio); può essere nil
	Ora       func() time.Time
	Dormi     func(time.Duration)

	Massimo       time.Duration // al massimo così (di solito 4 ore)
	SenzaConferma time.Duration // oltre questo tempo alla fine non si aggiorna da solo (di solito 15 minuti)
	Passo         time.Duration // ogni quanto si ricontrolla (di solito 5 secondi)
	Pausa         time.Duration // dopo la fine della registrazione (rinomina finale), di solito 3 secondi
}

// dormi aspetta d, ma controllando Annulla ogni mezzo secondo.
func (a Attesa) dormi(d time.Duration) bool {
	for d > 0 {
		p := min(d, 500*time.Millisecond)
		a.Dormi(p)
		d -= p
		if a.Annullata() {
			return false
		}
	}
	return !a.Annullata()
}

// Aspetta: da chiamare solo se Cattura sta registrando (altrimenti non serve aspettare).
func (a Attesa) Aspetta() EsitoAttesa {
	inizio := a.Ora()
	fase := Fase(-1)
	segna := func(f Fase) {
		if f != fase && a.Fase != nil {
			a.Fase(f)
		}
		fase = f
	}
	segna(FaseRegistra)
	for a.Ora().Sub(inizio) < a.Massimo {
		if !a.dormi(a.Passo) {
			return AttesaAnnullata
		}
		if a.Registra() {
			segna(FaseRegistra)
			continue
		}
		if !a.dormi(a.Pausa) { // il salvataggio finale (rinomina) ha appena finito
			return AttesaAnnullata
		}
		if a.Registra() {
			segna(FaseRegistra)
			continue
		}
		// di solito si registra giocando: finita la registrazione aspetto anche la fine del gioco
		if a.Gioco() {
			segna(FaseGioco)
			continue
		}
		if a.Ora().Sub(inizio) > a.SenzaConferma {
			return AttesaDaConfermare
		}
		return AttesaFinita
	}
	if a.Registra() {
		return AttesaRegistra
	}
	if a.Gioco() {
		return AttesaGioco
	}
	return AttesaDaConfermare
}
