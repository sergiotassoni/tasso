package main

// Scritte "NUOVO" delle novità della versione (3.2): si vedono per 14 giorni dal primo avvio della
// versione e poi spariscono da sole. La data si salva in settings.json (novitaDal) con accanto la
// versione a cui è legata (novitaVer, solo "maggiore.minore": un 3.2.1 di correzioni non fa
// ripartire il conto). Se c'è già non cambia: riaprire, reinstallare o aggiornare alla stessa
// versione non la azzera. Una versione più nuova (3.3) riparte con la sua data.

import (
	"strings"
	"time"
)

const giorniNovita = 14

// versioneNovita: "3.2.1" -> "3.2".
func versioneNovita(v string) string {
	p := strings.Split(strings.TrimSpace(v), ".")
	if len(p) > 2 {
		p = p[:2]
	}
	return strings.Join(p, ".")
}

// segnaNovita mette la data delle novità se manca, se non si legge o se la versione è più nuova
// di quella salvata. True se ha cambiato qualcosa (da salvare).
func segnaNovita(s *Settings, ver string, oggi time.Time) bool {
	ver = versioneNovita(ver)
	if s.NovitaVer != "" && !verNewer(ver, s.NovitaVer) {
		// fin331-15: una data nel futuro (orologio sbagliato alla prima apertura) si rifà, se no le
		// scritte resterebbero per anni dopo aver rimesso l'ora giusta
		if d, err := time.Parse("2006-01-02", s.NovitaDal); err == nil && !dataNelFuturo(d, oggi) {
			return false
		}
	}
	s.NovitaVer = ver
	s.NovitaDal = oggi.Format("2006-01-02")
	return true
}

// novitaFino: il primo giorno (AAAA-MM-GG) in cui le scritte "NUOVO" non si vedono più ("" se la
// data non c'è: la pagina allora non le mostra).
func novitaFino(s *Settings) string {
	d, err := time.Parse("2006-01-02", s.NovitaDal)
	if err != nil {
		return ""
	}
	return d.AddDate(0, 0, giorniNovita).Format("2006-01-02")
}

func novitaFinoOra() string {
	setMu.Lock()
	defer setMu.Unlock()
	return novitaFino(&settings)
}

// fin331-18: la scheda "Novità" di una versione di correzioni (3.3.1) ha una finestra di 14 giorni
// sua, che parte dal primo avvio di QUELLA versione (versione intera, non solo maggiore.minore).
// Così chi aggiorna dalla 3.3 dopo la fine dei 14 giorni della 3.3 vede lo stesso "Novità della
// 3.3.1", senza che tornino le schede delle versioni di prima (NovitaVer/NovitaDal non cambiano).

// segnaNovitaPatch: come segnaNovita, sui campi NovitaPatchVer/NovitaPatchDal e con la versione intera.
func segnaNovitaPatch(s *Settings, ver string, oggi time.Time) bool {
	ver = strings.TrimSpace(ver)
	if s.NovitaPatchVer != "" && !verNewer(ver, s.NovitaPatchVer) {
		if d, err := time.Parse("2006-01-02", s.NovitaPatchDal); err == nil && !dataNelFuturo(d, oggi) {
			return false
		}
	}
	s.NovitaPatchVer = ver
	s.NovitaPatchDal = oggi.Format("2006-01-02")
	return true
}

// novitaPatchFino: il primo giorno in cui la scheda della versione di correzioni non si vede più.
func novitaPatchFino(s *Settings) string {
	d, err := time.Parse("2006-01-02", s.NovitaPatchDal)
	if err != nil {
		return ""
	}
	return d.AddDate(0, 0, giorniNovita).Format("2006-01-02")
}

// novitaPatchAppena: in questa apertura Tasso è passato a una versione nuova (la pagina mostra una
// volta l'avviso con il tasto per le novità; collaudo 3.3.2, D-12).
var novitaPatchAppena bool

func novitaPatchFinoOra() string {
	setMu.Lock()
	defer setMu.Unlock()
	return novitaPatchFino(&settings)
}

// dataNelFuturo: la data salvata (giorno) è dopo domani rispetto a oggi (un giorno di margine per i fusi orari).
func dataNelFuturo(d, oggi time.Time) bool {
	o, _ := time.Parse("2006-01-02", oggi.Format("2006-01-02"))
	return d.After(o.AddDate(0, 0, 1))
}
