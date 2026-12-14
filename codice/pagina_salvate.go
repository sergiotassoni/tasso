package main

// 3.3.2: scelte delle pagine di Tasso (finestra e isola) che stavano nel localStorage. Le pagine sono
// caricate con SetHtml (NavigateToString, origine about:blank): lì il localStorage non c'è e le
// scelte si perdevano. Ora stanno in settings.json, con gli stessi valori di base di prima:
// "Aggiorna tutto da solo" spento, riquadro "Altro" della home chiuso, nessun giorno ricordato.

import "strings"

// setUpdAuto: "Aggiorna tutto da solo" (pagina Programmi). Se settings.json non si salva la scelta
// vale lo stesso fino alla chiusura di Tasso (la pagina mostra già la spunta).
// Collaudo 3.3.2 (D-01): la pagina la accende solo dopo la conferma (stessa finestra di "Aggiorna i
// selezionati"): acceso vuol dire anche "confermato" (UpdAutoOk); spento toglie anche la conferma.
func setUpdAuto(on bool) string {
	if updateSettings(func(s *Settings) { s.UpdAuto, s.UpdAutoOk = on, on }) {
		return "ok"
	}
	return trGo(msgSalvaImpossibile)
}

// setHomeAltro: il riquadro "Altro" della home aperto o chiuso.
func setHomeAltro(on bool) string {
	if updateSettings(func(s *Settings) { s.HomeAltro = on }) {
		return "ok"
	}
	return trGo(msgSalvaImpossibile)
}

// tvGiornoValido: il giorno come lo scrive la pagina (Date.toDateString, es. "Thu Dec 10 2026"):
// corto, solo lettere, cifre e spazi.
func tvGiornoValido(g string) bool {
	if g == "" || len(g) > 40 {
		return false
	}
	for _, r := range g {
		if !(r == ' ' || r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z') {
			return false
		}
	}
	return true
}

// setTvGiorno: il giorno dell'ultimo "Buongiorno" del tasso nell'isola (una scrittura al giorno).
func setTvGiorno(g string) string {
	g = strings.TrimSpace(g)
	if !tvGiornoValido(g) {
		return "no"
	}
	setMu.Lock()
	uguale := settings.TvGiorno == g
	setMu.Unlock()
	if uguale {
		return "ok"
	}
	if updateSettings(func(s *Settings) { s.TvGiorno = g }) {
		return "ok"
	}
	return trGo(msgSalvaImpossibile)
}
