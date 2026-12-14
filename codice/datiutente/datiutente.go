// Package datiutente: togliere dalle righe dei registri di Tasso (logs\*.txt) le cartelle e i
// nomi degli utenti di Windows. Lo usano updates.go (aggiornamenti.txt) e sensori_avvio_windows.go
// (sensori.txt), tramite senzaDatiUtente.
package datiutente

import (
	"path/filepath"
	"sort"
	"strings"

	"tasso/maiuscole"
)

// Segnaposti messi al posto dei dati dell'utente nei registri.
const (
	segnoProfilo = "%USERPROFILE%"
	segnoNome    = "%USERNAME%"
)

// Togli: toglie da una riga di registro le cartelle dei profili e i nomi degli utenti.
// Sempre in una sola passata per ogni pezzo e senza mai ricercare dentro i segnaposti già messi:
// con il nome "User" (pezzo di %USERNAME%) prima girava all'infinito (collaudo 3.3.2, D1).
//  1. le cartelle dei profili diventano %USERPROFILE%;
//  2. il nome dopo ogni "\Users\" (o "/Users/") diventa %USERNAME%, anche se è corto o di un
//     altro utente (B-12: sempre, non solo quando è uguale a USERNAME);
//  3. il nome dell'utente (3 lettere o più) diventa %USERNAME% anche fuori dai percorsi.
func Togli(l string, profili, nomi []string) string {
	l = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return ' '
		}
		return r
	}, l)
	nomi = append([]string(nil), nomi...) // non cambiare l'elenco di chi chiama
	visti := map[string]bool{}
	var tutti []string
	for _, p := range profili {
		p = strings.TrimRight(strings.TrimSpace(p), `\/`)
		if len(p) < 3 || visti[strings.ToLower(p)] {
			continue
		}
		visti[strings.ToLower(p)] = true
		tutti = append(tutti, p, strings.ReplaceAll(p, `\`, "/"))
		if b := filepath.Base(strings.ReplaceAll(p, `\`, "/")); b != "" && b != "." && b != "/" {
			nomi = append(nomi, b)
		}
	}
	sort.Slice(tutti, func(i, j int) bool { return len(tutti[i]) > len(tutti[j]) }) // prima i più lunghi
	for _, p := range tutti {
		l = fuoriSegnaposti(l, func(t string) string { return maiuscole.Sostituisci(t, p, segnoProfilo) })
	}
	l = fuoriSegnaposti(l, nomiDopoUsers)
	sort.Slice(nomi, func(i, j int) bool { return len(nomi[i]) > len(nomi[j]) })
	for _, n := range nomi {
		n = strings.TrimSpace(n)
		if len(n) < 3 {
			continue // un nome di 1-2 lettere si toglie solo nei percorsi (passo 2)
		}
		l = fuoriSegnaposti(l, func(t string) string { return maiuscole.Sostituisci(t, n, segnoNome) })
	}
	return l
}

// fuoriSegnaposti: applica f ai pezzi di l che non sono segnaposti già messi.
func fuoriSegnaposti(l string, f func(string) string) string {
	var b strings.Builder
	for l != "" {
		i, seg := len(l), ""
		for _, s := range []string{segnoProfilo, segnoNome} {
			if j := strings.Index(l, s); j >= 0 && j < i {
				i, seg = j, s
			}
		}
		b.WriteString(f(l[:i]))
		b.WriteString(seg)
		l = l[i+len(seg):]
	}
	return b.String()
}

// nomiDopoUsers: in "C:\Users\<nome>\..." il nome diventa %USERNAME% (cartelle comuni escluse).
func nomiDopoUsers(t string) string {
	var b strings.Builder
	// giro 2 (N-12): le due ricerche si ricordano dove hanno trovato il pezzo e si rifanno solo
	// quando il testo lo ha superato (prima ogni giro rileggeva tutto il resto: lento su testi enormi).
	type pos struct{ i, f int }
	cerca := func(sub string) pos { i, f := maiuscole.Indice(t, sub); return pos{i, f} }
	ib, is := cerca(`\users\`), cerca("/users/")
	for {
		i, f := ib.i, ib.f
		if is.i >= 0 && (i < 0 || is.i < i) {
			i, f = is.i, is.f
		}
		if i < 0 {
			b.WriteString(t)
			return b.String()
		}
		b.WriteString(t[:f])
		t = t[f:]
		k := strings.IndexAny(t, `\/"'<>|:*?`)
		if k < 0 {
			k = len(t)
		}
		switch nome := t[:k]; strings.ToLower(strings.TrimSpace(nome)) {
		case "", "public", "default", "default user", "all users":
			b.WriteString(nome)
		default:
			b.WriteString(segnoNome)
		}
		t = t[k:]
		avanti := f + k // byte tolti dall'inizio di t in questo giro
		for _, p := range []*pos{&ib, &is} {
			if p.i < 0 {
				continue
			}
			p.i, p.f = p.i-avanti, p.f-avanti
			if p.i < 0 { // trovato prima del punto dove sono arrivato: cerco di nuovo
				if p == &ib {
					*p = cerca(`\users\`)
				} else {
					*p = cerca("/users/")
				}
			}
		}
	}
}
