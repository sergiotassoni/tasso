package ottimizza

import "strings"

// PianoUtenteRiunione (correzioni-3, UFF3-01): con la Modalità riunione accesa e nessuna modalità di
// Tasso, il piano dell'utente (dove vanno le impostazioni della batteria) è quello che la fine della
// riunione lascerà acceso. È la stessa regola di Fine-Riunione (steps_office3.go): il piano di prima
// (plan) torna solo se adesso c'è ancora quello messo da Tasso (planTasso). Se Tasso non l'aveva
// cambiato (planTasso vuoto, o tolto da una modalità di Tasso accesa durante la riunione) o se
// l'utente ne ha messo un altro, resta quello di adesso: è già il suo (piano "").
// conPT=false: file di una versione di prima, senza planTasso: come prima, torna sempre plan.
// attivo: il piano acceso adesso ("" se non si legge). ignoto=true: non si sa qual è quello dell'utente.
func PianoUtenteRiunione(plan string, conPT bool, planTasso string, attivo func() string) (piano string, ignoto bool) {
	plan = strings.ToLower(plan)
	if plan == "" {
		return "", false // la riunione non ha cambiato il piano
	}
	if !GUIDValido(plan) {
		return "", true
	}
	if !conPT {
		return plan, false
	}
	pt := strings.ToLower(planTasso)
	if pt == "" {
		return "", false
	}
	if !GUIDValido(pt) {
		return "", true
	}
	ora := strings.ToLower(attivo())
	if ora == "" {
		return "", true
	}
	if ora != pt {
		return "", false
	}
	return plan, false
}
