package dock

import "time"

// 3.3.2 (isola "che balla"): a volte la pagina dell'isola manda due misure che si alternano (la
// finestra cambia → la pagina si ridispone → misura diversa → la finestra cambia di nuovo...). Se
// in 2 secondi le misure si alternano (A, B, A, B), si tiene la più grande finché continuano ad
// arrivare quelle due. Una misura diversa (aprire o chiudere un pannello) passa subito; un solo
// "apri e chiudi" veloce (A, B, A) non conta come ballo.

// Antiballo: il freno per uno stato dell'isola (chiusa, allargata, aperta). Lo zero è pronto.
type Antiballo struct {
	storia  []misuraA // le misure diverse arrivate negli ultimi 2 secondi
	insieme [][2]float64
	tieni   [2]float64
	fino    time.Time
}

type misuraA struct {
	m   [2]float64
	ora time.Time
}

const finestraBallo = 2 * time.Second

func contieneMisura(l [][2]float64, m [2]float64) bool {
	for _, x := range l {
		if x == m {
			return true
		}
	}
	return false
}

// Misura: la misura da usare al posto di m (larghezza, altezza) arrivata adesso.
func (b *Antiballo) Misura(m [2]float64, ora time.Time) [2]float64 {
	if ora.Before(b.fino) && contieneMisura(b.insieme, m) {
		b.fino = ora.Add(finestraBallo)
		return b.tieni
	}
	b.insieme, b.fino = nil, time.Time{}
	// tengo solo gli ultimi 2 secondi (e al massimo 8 misure)
	i := 0
	for i < len(b.storia) && ora.Sub(b.storia[i].ora) > finestraBallo {
		i++
	}
	b.storia = b.storia[i:]
	if n := len(b.storia); n > 0 && b.storia[n-1].m == m {
		b.storia[n-1].ora = ora
		return m
	}
	b.storia = append(b.storia, misuraA{m, ora})
	if len(b.storia) > 8 {
		b.storia = b.storia[len(b.storia)-8:]
	}
	n := len(b.storia)
	if n >= 4 {
		a, c := b.storia[n-1].m, b.storia[n-2].m
		if b.storia[n-3].m == a && b.storia[n-4].m == c {
			b.tieni = [2]float64{max(a[0], c[0]), max(a[1], c[1])}
			b.insieme = [][2]float64{a, c, b.tieni}
			b.fino = ora.Add(finestraBallo)
			return b.tieni
		}
	}
	return m
}
