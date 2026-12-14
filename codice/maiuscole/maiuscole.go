// Package maiuscole: cercare un pezzo di testo senza badare a maiuscole e minuscole, dando la
// posizione nel testo ORIGINALE.
//
// Perché serve (collaudo 3.3.2, D2): strings.ToLower può cambiare la lunghezza in byte di alcune
// lettere ("Ⱥ" diventa più lunga, "K" del segno Kelvin più corta). Un indice trovato nel testo in
// minuscolo e usato per tagliare il testo originale dà un taglio sbagliato o un panic. Qui si
// confronta lettera per lettera come strings.EqualFold, senza cambiare il testo: gli indici che
// escono valgono sempre per il testo passato.
package maiuscole

import (
	"unicode"
	"unicode/utf8"
)

// ugualeLettera: a e b sono la stessa lettera a meno di maiuscole (come strings.EqualFold).
func ugualeLettera(a, b rune) bool {
	if a == b {
		return true
	}
	if a < utf8.RuneSelf && b < utf8.RuneSelf {
		if 'A' <= a && a <= 'Z' {
			a += 'a' - 'A'
		}
		if 'A' <= b && b <= 'Z' {
			b += 'a' - 'A'
		}
		return a == b
	}
	for r := unicode.SimpleFold(a); r != a; r = unicode.SimpleFold(r) {
		if r == b {
			return true
		}
	}
	return false
}

// combaciaDa: se il testo s, a partire dal byte i, comincia con sub (senza maiuscole), dice dove
// finisce il pezzo in s (byte).
func combaciaDa(s string, i int, sub string) (int, bool) {
	j := i
	for _, rs := range sub {
		if j >= len(s) {
			return 0, false
		}
		r, n := utf8.DecodeRuneInString(s[j:])
		if !ugualeLettera(r, rs) {
			return 0, false
		}
		j += n
	}
	return j, true
}

// Indice: il primo pezzo di s uguale a sub senza badare alle maiuscole. inizio e fine sono byte
// di s (s[inizio:fine] è il pezzo trovato); inizio = -1 se non c'è. sub vuoto: 0, 0.
func Indice(s, sub string) (inizio, fine int) {
	if sub == "" {
		return 0, 0
	}
	for i := 0; i < len(s); {
		if f, ok := combaciaDa(s, i, sub); ok {
			return i, f
		}
		_, n := utf8.DecodeRuneInString(s[i:])
		i += n
	}
	return -1, -1
}

// UltimoIndice: come Indice, ma l'ultimo pezzo trovato.
func UltimoIndice(s, sub string) (inizio, fine int) {
	if sub == "" {
		return len(s), len(s)
	}
	inizio, fine = -1, -1
	for i := 0; i < len(s); {
		if f, ok := combaciaDa(s, i, sub); ok {
			inizio, fine = i, f
		}
		_, n := utf8.DecodeRuneInString(s[i:])
		i += n
	}
	return inizio, fine
}

// Contiene: sub è dentro s senza badare alle maiuscole.
func Contiene(s, sub string) bool {
	i, _ := Indice(s, sub)
	return i >= 0
}

// Sostituisci: mette nuovo al posto di ogni vecchio (senza badare alle maiuscole), in una sola
// passata da sinistra a destra: il testo messo non viene più cercato, così non può girare
// all'infinito anche se nuovo contiene vecchio (D1: nome utente "User" e "%USERNAME%").
func Sostituisci(s, vecchio, nuovo string) string {
	if vecchio == "" {
		return s
	}
	var b []byte
	cambiato := false // giro 3 (G3-03): con nuovo "" b può restare vuoto anche se ho tolto qualcosa
	ultimo := 0
	for i := 0; i < len(s); {
		if f, ok := combaciaDa(s, i, vecchio); ok {
			cambiato = true
			b = append(b, s[ultimo:i]...)
			b = append(b, nuovo...)
			i, ultimo = f, f
			continue
		}
		_, n := utf8.DecodeRuneInString(s[i:])
		i += n
	}
	if !cambiato {
		return s
	}
	return string(append(b, s[ultimo:]...))
}
