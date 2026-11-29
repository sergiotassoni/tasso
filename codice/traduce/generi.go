package traduce

// Glossario per genere (3.4): alcune parole cambiano senso secondo il gioco ("Gear" è la marcia
// nelle corse e l'equipaggiamento nei giochi di ruolo, "Race" è la gara o la razza). Il genere si
// sceglie da solo: dal nome del gioco (libreria o finestra) e, se il nome non basta, dalle parole
// che si leggono sullo schermo (munizioni e granate: sparatutto; giro e box: corse). I termini del
// genere vanno sopra il glossario da gioco; quelli dell'utente vincono sempre.

import (
	_ "embed"
	"sort"
	"strings"
	"sync"
)

//go:embed dati/glossario-generi.tsv
var glossarioGeneriTSV string

// generiNoti: i generi del glossario, in ordine fisso (per i test e per la parità dei punti).
var generiNoti = []string{"sparatutto", "gdr", "strategia", "sopravvivenza", "corse", "sport", "simulazione"}

type datiGeneri struct {
	termini map[string]map[string]string // genere -> inglese -> italiano
	indizi  map[string][]string          // genere -> parole sullo schermo (minuscole)
	titoli  map[string][]string          // genere -> parole nel nome del gioco (minuscole)
}

var generiDati = sync.OnceValue(func() datiGeneri {
	d := datiGeneri{termini: map[string]map[string]string{}, indizi: map[string][]string{}, titoli: map[string][]string{}}
	for _, l := range strings.Split(glossarioGeneriTSV, "\n") {
		l = strings.TrimRight(l, "\r")
		if strings.HasPrefix(l, "#") || strings.TrimSpace(l) == "" {
			continue
		}
		c := strings.Split(l, "\t")
		if len(c) != 3 {
			continue
		}
		a, b, v := strings.TrimSpace(c[0]), strings.TrimSpace(c[1]), strings.TrimSpace(c[2])
		switch a {
		case "indizio", "titolo":
			for _, p := range strings.Split(v, ",") {
				if p = strings.ToLower(strings.TrimSpace(p)); p != "" {
					if a == "indizio" {
						d.indizi[b] = append(d.indizi[b], p)
					} else {
						d.titoli[b] = append(d.titoli[b], p)
					}
				}
			}
		default:
			if d.termini[a] == nil {
				d.termini[a] = map[string]string{}
			}
			d.termini[a][b] = v
		}
	}
	return d
})

// terminiGenere: i termini del genere g (nil se il genere non c'è).
func terminiGenere(g string) map[string]string { return generiDati().termini[g] }

// contienePezzo: p compare in s (minuscole) come parole intere ("lap" sì in "best lap", no in "laptop").
func contienePezzo(s, p string) bool {
	for i := 0; ; {
		j := strings.Index(s[i:], p)
		if j < 0 {
			return false
		}
		a, b := i+j, i+j+len(p)
		if (a == 0 || !lettera(s[a-1])) && (b >= len(s) || !lettera(s[b])) {
			return true
		}
		i = a + 1
	}
}

func lettera(c byte) bool { return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c >= 0x80 }

// genereDaNome: il genere dal nome del gioco ("Forza Horizon 5" -> corse); "" se non lo so.
func genereDaNome(nome string) string {
	n := strings.ToLower(strings.Join(strings.Fields(nome), " "))
	if n == "" {
		return ""
	}
	migliore, lung := "", 0
	for _, g := range generiNoti {
		for _, p := range generiDati().titoli[g] {
			if len(p) > lung && contienePezzo(n, p) { // il pezzo più lungo vince ("gears tactics" su "gear")
				migliore, lung = g, len(p)
			}
		}
	}
	return migliore
}

// sceltaGenere: il genere di un gioco, deciso dal nome o dalle parole viste sullo schermo.
// Ogni scritta diversa conta una volta sola (la stessa barra in basso non deve pesare a ogni
// fotogramma), e ogni indizio al massimo una volta per scritta.
type sceltaGenere struct {
	mu     sync.Mutex
	gioco  string
	nome   string // genere dal nome del gioco (vince sempre)
	punti  map[string]int
	viste  map[string]bool
	indizi map[string]bool // indizi già contati (genere + parola)
	scelto string
}

// indizi diversi minimi per decidere dal testo (e almeno il doppio del secondo genere)
const (
	puntiGenere     = 3
	puntiGenereSolo = 2 // indizi diversi che bastano se nessun altro genere ne ha
	maxScritteViste = 4000
)

// osserva: nuove scritte lette nel gioco. Restituisce il genere scelto adesso ("" = non so).
func (s *sceltaGenere) osserva(gioco string, scritte []string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if gioco != s.gioco || s.punti == nil {
		s.gioco, s.punti, s.viste, s.indizi, s.scelto = gioco, map[string]int{}, map[string]bool{}, map[string]bool{}, ""
		s.nome = genereDaNome(gioco)
	}
	if s.nome != "" {
		s.scelto = s.nome
		return s.scelto
	}
	for _, t := range scritte {
		k := strings.ToLower(strings.Join(strings.Fields(t), " "))
		if k == "" || s.viste[k] || len(s.viste) >= maxScritteViste {
			continue
		}
		if len(strings.Fields(k)) > 6 {
			// solo le scritte dell'interfaccia (menu, HUD, voci): nei dialoghi "cargo" o "race"
			// sono parole qualsiasi
			continue
		}
		s.viste[k] = true
		for _, g := range generiNoti {
			for _, p := range generiDati().indizi[g] {
				if !s.indizi[g+"\x00"+p] && contienePezzo(k, p) {
					// ogni indizio conta una volta sola per gioco: "Swing Sword" letto in dieci
					// modi diversi non fa un gioco di ruolo, servono parole diverse
					s.indizi[g+"\x00"+p] = true
					s.punti[g]++
				}
			}
		}
	}
	primo, secondo := "", 0
	for _, g := range generiNoti {
		switch p := s.punti[g]; {
		case primo == "" || p > s.punti[primo]:
			if primo != "" {
				secondo = s.punti[primo]
			}
			primo = g
		case p > secondo:
			secondo = p
		}
	}
	// deciso: abbastanza indizi e almeno il doppio del secondo. Una volta scelto, cambia solo se un
	// altro genere lo supera nettamente (niente salti avanti e indietro a metà partita)
	// Un po' meno prudente (prova dei menu del 29/11: inventario con Quest, Equip, Consumables e
	// genere "nessuno"): bastano anche due indizi diversi se nessun altro genere ne ha.
	if p := s.punti[primo]; (p >= puntiGenere && p >= 2*secondo) || (p >= puntiGenereSolo && secondo == 0) {
		if s.scelto == "" || p >= 2*s.punti[s.scelto] {
			s.scelto = primo
		}
	}
	return s.scelto
}

// conGiochiGenere: come conGiochi, con i termini del genere g sopra il glossario da gioco (quelli
// dell'utente vincono sempre).
func (g Glossario) conGiochiGenere(genere string) Glossario {
	out := g.conGiochi()
	tg := terminiGenere(genere)
	if len(tg) == 0 {
		return out
	}
	for k, v := range tg {
		if _, dellUtente := g.Termini[k]; dellUtente {
			continue
		}
		// la stessa parola scritta diversa nel glossario da gioco ("Pit stop") lascia il posto
		for k2 := range out.Termini {
			if k2 != k && strings.EqualFold(k2, k) {
				if _, u := g.Termini[k2]; !u {
					delete(out.Termini, k2)
				}
			}
		}
		out.Termini[k] = v
	}
	for _, n := range g.NonTradurre {
		delete(out.Termini, n)
	}
	return out
}

// Genere: il genere usato adesso per il glossario ("" = nessuno).
func (t *Traduttore) Genere() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.genere
}

// OsservaGenere: le scritte lette nel gioco (e il suo nome) aggiornano il genere; se cambia, il
// glossario completo si rifà con i termini del genere nuovo. Le traduzioni in memoria restano:
// le scritte brevi passano prima dal glossario, quindi prendono subito il termine giusto.
func (t *Traduttore) OsservaGenere(gioco string, scritte []string) string {
	g := t.sceltaG.osserva(gioco, scritte)
	t.mu.Lock()
	defer t.mu.Unlock()
	if g != t.genere {
		t.genere = g
		t.glossarioPieno = t.glossario.conGiochiGenere(g)
	}
	return g
}

// nomeGenere: il nome del genere da mostrare (registro e banco di prova).
func nomeGenere(g string) string {
	switch g {
	case "gdr":
		return "gioco di ruolo"
	case "":
		return "nessuno"
	}
	return g
}

// generiElenco: per i test, i generi con almeno un termine, in ordine.
func generiElenco() []string {
	var out []string
	for g := range generiDati().termini {
		out = append(out, g)
	}
	sort.Strings(out)
	return out
}
