package traduce

// Che tipo di scritta è (3.4), deciso prima di tradurre guardando la scritta e le sue vicine:
// sottotitolo (in basso, centrato, frase), dialogo (frase lunga o "Nome: battuta"), voce di menu
// (corta, senza punto, in colonna con altre), HUD (corta, sui bordi dello schermo), titolo (tutta
// maiuscola e più grande delle vicine). Serve all'ordine: prima si traducono le scritte che si
// leggono per prime (sottotitoli e dialoghi, poi le più grandi), così con tante scritte le
// importanti arrivano subito. Le voci corte passano già prima dal glossario e dalla memoria
// (traduciEtichetta), i dialoghi dalla traduzione completa.

import (
	"context"
	"image"
	"sort"
	"strings"
)

type tipoScritta int

const (
	tipoMenu tipoScritta = iota
	tipoSottotitolo
	tipoDialogo
	tipoHUD
	tipoTitolo
)

func (t tipoScritta) String() string {
	return [...]string{"menu", "sottotitolo", "dialogo", "HUD", "titolo"}[t]
}

// classificaScritta: il tipo della scritta b tra tutte quelle lette (schermo largo w, alto h).
func classificaScritta(b Blocco, tutte []Blocco, w, h int) tipoScritta {
	parole := len(strings.Fields(b.Testo))
	t := strings.TrimSpace(b.Testo)
	frase := parole >= 5 || (parole >= 3 && strings.ContainsAny(t[max(0, len(t)-1):], ".!?…"))
	parla := reChiParlaRiga.MatchString(t) && strings.Contains(t, ":")
	cx := b.X + b.W/2
	if w > 0 && h > 0 && (frase || parla) && b.Y > h*62/100 && abs(cx-w/2) <= w/8 {
		return tipoSottotitolo
	}
	if frase || parla {
		return tipoDialogo
	}
	if tuttoMaiuscolo(t) && parole <= 5 {
		piuGrande := true
		for _, o := range tutte {
			if o.X != b.X || o.Y != b.Y {
				if o.Em >= b.Em*0.95 && o.Em > 0 {
					piuGrande = false
					break
				}
			}
		}
		if piuGrande && len(tutte) > 1 {
			return tipoTitolo
		}
	}
	if w > 0 && h > 0 && parole <= 3 && (b.X < w*8/100 || b.X+b.W > w*92/100 || b.Y < h*8/100 || b.Y+b.H > h*92/100) {
		return tipoHUD
	}
	return tipoMenu
}

// ordineTraduzione: gli indici delle scritte nell'ordine in cui tradurle: sottotitoli, dialoghi,
// titoli, poi le altre dalla più grande (grandezza delle lettere per larghezza) alla più piccola.
func ordineTraduzione(bl []Blocco, w, h int) []int {
	peso := map[tipoScritta]int{tipoSottotitolo: 0, tipoDialogo: 1, tipoTitolo: 2, tipoMenu: 3, tipoHUD: 4}
	idx := make([]int, len(bl))
	tipi := make([]tipoScritta, len(bl))
	for i := range bl {
		idx[i] = i
		tipi[i] = classificaScritta(bl[i], bl, w, h)
	}
	area := func(b Blocco) float64 {
		em := b.Em
		if em <= 0 {
			em = float64(b.H) / float64(max(1, b.Righe))
		}
		return em * float64(b.W)
	}
	sort.SliceStable(idx, func(a, c int) bool {
		i, j := idx[a], idx[c]
		if peso[tipi[i]] != peso[tipi[j]] {
			return peso[tipi[i]] < peso[tipi[j]]
		}
		return area(bl[i]) > area(bl[j])
	})
	return idx
}

type chiaveSchermo struct{}

// conSchermo: la grandezza della schermata letta, per classificare le scritte (bordi, centro).
func conSchermo(ctx context.Context, r image.Rectangle) context.Context {
	return context.WithValue(ctx, chiaveSchermo{}, r)
}

func grandezzaSchermo(ctx context.Context) (int, int) {
	if r, ok := ctx.Value(chiaveSchermo{}).(image.Rectangle); ok {
		return r.Dx(), r.Dy()
	}
	return 0, 0
}
