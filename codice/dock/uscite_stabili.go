package dock

import "sync"

// V5 (Sergio 17/12, isola aperta, sezione Audio "trema tutto"): l'elenco "Cuffie o casse" cambiava da
// solo ogni pochi secondi. Le uscite audio dei monitor (HDMI/DisplayPort: "3 - U28E590", "1 - MSI G27C4")
// passano da accese a scollegate e ritorno quando il monitor risparmia energia, e Windows le dà accese a
// una lettura sì e a una no: l'elenco passava da 4 a 6 righe, l'altezza del pannello cambiava e tutto
// saltava. Qui l'elenco diventa stabile:
//   - l'ordine è quello in cui le uscite si sono viste la prima volta (Windows a volte le dà in un altro ordine);
//   - un'uscita nuova compare subito (cuffie appena attaccate);
//   - un'uscita che non c'è più resta nell'elenco finché manca per GiriPrimaDiTogliere letture di fila
//     (la pagina rilegge ogni 5 s: circa 15 s), così un monitor che va e viene non fa saltare niente;
//   - "quella di adesso" (Pred) è sempre quella che dice Windows nell'ultima lettura.

// Uscita: un'uscita audio come la vede la pagina.
type Uscita struct {
	ID   string
	Nome string
	Pred bool
	// Assente (H05, 3.3.3): l'uscita manca dall'ultima lettura di Windows e resta solo per non far
	// saltare l'elenco. Il tasto "Cuffie o casse" della colonna la salta.
	Assente bool
}

// GiriPrimaDiTogliere: quante letture di fila deve mancare un'uscita prima di sparire dall'elenco.
const GiriPrimaDiTogliere = 3

// UsciteStabili ricorda le ultime letture. Lo zero è pronto; si può usare da più fili.
type UsciteStabili struct {
	mu     sync.Mutex
	ordine []string
	voci   map[string]*vocePiu
}

type vocePiu struct {
	u       Uscita
	assente int
}

// Aggiorna prende la lettura nuova di Windows (già filtrata: solo uscite accese) e dà l'elenco da mostrare.
func (s *UsciteStabili) Aggiorna(nuova []Uscita) []Uscita {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.voci == nil {
		s.voci = map[string]*vocePiu{}
	}
	ci := map[string]bool{}
	for _, u := range nuova {
		if u.ID == "" || ci[u.ID] {
			continue
		}
		ci[u.ID] = true
		u.Assente = false
		if v, ok := s.voci[u.ID]; ok {
			v.u, v.assente = u, 0
		} else {
			s.voci[u.ID] = &vocePiu{u: u}
			s.ordine = append(s.ordine, u.ID)
		}
	}
	tieni := s.ordine[:0]
	out := make([]Uscita, 0, len(s.ordine))
	for _, id := range s.ordine {
		v := s.voci[id]
		if !ci[id] {
			v.assente++
			v.u.Pred = false // quella di adesso la dice solo la lettura nuova
			v.u.Assente = true
			if v.assente >= GiriPrimaDiTogliere {
				delete(s.voci, id)
				continue
			}
		}
		tieni = append(tieni, id)
		out = append(out, v.u)
	}
	s.ordine = tieni
	return out
}
