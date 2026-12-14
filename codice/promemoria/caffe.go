// Package promemoria: quando mostrare il promemoria gentile "Offrimi un caffè" (3.3.2, Sergio).
// Regole: una volta ogni 2 mesi al massimo; mai nei primi 7 giorni dopo l'installazione o
// l'aggiornamento; mai più dopo "Non mostrarlo più". Gioco aperto, schermo intero e lavori in corso
// li controlla Tasso (caffe.go): qui solo le date, così si provano anche su Linux.
package promemoria

import "time"

const (
	OgniGiorni   = 60 // tra un promemoria e l'altro
	AttesaGiorni = 7  // dopo installazione o aggiornamento
)

// giorno: "2006-01-02" come data (false se vuota o rovinata).
func giorno(s string) (time.Time, bool) {
	t, err := time.Parse("2006-01-02", s)
	return t, err == nil
}

// Dovuto: si può mostrare il promemoria oggi. ultimo = l'ultima volta che si è visto ("" = mai),
// dal = il giorno dell'installazione o dell'ultimo aggiornamento ("" = non si sa: niente promemoria),
// mai = "Non mostrarlo più". Giro 6 (G6-05): una data nel futuro (orologio avanti quando si è salvata)
// vale come oggi (NonFutura): il conto riparte da oggi invece di bloccare per mesi. Tasso la salva
// anche corretta (caffe.go/voto.go), così il conto va avanti nei giorni dopo.
func Dovuto(ultimo, dal string, mai bool, oggi time.Time) bool {
	if mai {
		return false
	}
	ultimo, _ = NonFutura(ultimo, oggi)
	dal, _ = NonFutura(dal, oggi)
	o, _ := giorno(oggi.Format("2006-01-02"))
	d, ok := giorno(dal)
	if !ok || o.Sub(d) < AttesaGiorni*24*time.Hour {
		return false
	}
	if u, ok := giorno(ultimo); ok && o.Sub(u) < OgniGiorni*24*time.Hour {
		return false
	}
	return true
}

// NonFutura (giro 6, G6-05): una data "AAAA-MM-GG" dopo oggi diventa oggi (true = cambiata, da salvare).
// Vuota o rovinata resta com'è. Prima (giro 2, N-10) solo una data più di un anno avanti si scartava:
// pochi mesi avanti bloccavano caffè e voto per mesi.
func NonFutura(d string, oggi time.Time) (string, bool) {
	t, ok := giorno(d)
	if !ok {
		return d, false
	}
	o, _ := giorno(oggi.Format("2006-01-02"))
	if !t.After(o) {
		return d, false
	}
	return Oggi(oggi), true
}

// Oggi: la data da salvare come "ultima volta".
func Oggi(t time.Time) string { return t.Format("2006-01-02") }
