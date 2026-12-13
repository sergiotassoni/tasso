package telecomando

// 3.3.2: scelta dello schermo per "Usa il PC → Schermo" (PC con più schermi).
//
// Qui solo la logica pura (si prova su Linux): l'elenco degli schermi arriva da Windows (DXGI,
// telecomando_cattura_windows.go) con la posizione di ognuno nel desktop virtuale, in pixel veri
// (Tasso è "per-monitor DPI aware"). La scelta vale per tutti i telefoni (una sola cattura per tutti)
// e resta solo in memoria: alla riapertura di Tasso si riparte dallo schermo principale.

import (
	"sort"
	"sync"
)

// Monitor: uno schermo attaccato al PC.
type Monitor struct {
	ID         string `json:"id"`         // nome di Windows (\\.\DISPLAY2): resta lo stesso finché lo schermo è attaccato
	N          int    `json:"n"`          // numero da mostrare (1, 2, 3... da sinistra a destra)
	X          int    `json:"x"`          // posizione nel desktop virtuale (negativa a sinistra/sopra del principale)
	Y          int    `json:"y"`          //
	W          int    `json:"w"`          // grandezza in pixel veri
	H          int    `json:"h"`          //
	Principale bool   `json:"principale"` // quello con la barra delle applicazioni (in 0,0)
	Ruotato    bool   `json:"ruotato,omitempty"`
}

// Rett: il rettangolo dello schermo nel desktop virtuale.
func (m Monitor) Rett() Rett { return Rett{X: m.X, Y: m.Y, W: m.W, H: m.H} }

// MaxMonitor: oltre non si mostrano (nessun PC di casa ne ha di più; la pagina resta semplice).
const MaxMonitor = 8

// OrdinaMonitor: tiene solo gli schermi validi (grandezza vera, senza doppioni), li mette in ordine
// da sinistra a destra (poi dall'alto) e li numera da 1. Se nessuno è segnato come principale, lo
// diventa quello in 0,0 o, se manca, il primo.
func OrdinaMonitor(l []Monitor) []Monitor {
	out := make([]Monitor, 0, len(l))
	visti := map[string]bool{}
	for _, m := range l {
		if m.ID == "" || m.W <= 0 || m.H <= 0 || visti[m.ID] {
			continue
		}
		visti[m.ID] = true
		out = append(out, m)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].X != out[j].X {
			return out[i].X < out[j].X
		}
		return out[i].Y < out[j].Y
	})
	if len(out) > MaxMonitor {
		out = out[:MaxMonitor]
	}
	prim := -1
	for i := range out {
		if out[i].Principale && prim < 0 {
			prim = i
		} else {
			out[i].Principale = false
		}
	}
	if prim < 0 {
		for i := range out {
			if out[i].X == 0 && out[i].Y == 0 {
				prim = i
				break
			}
		}
		if prim < 0 && len(out) > 0 {
			prim = 0
		}
		if prim >= 0 {
			out[prim].Principale = true
		}
	}
	for i := range out {
		out[i].N = i + 1
	}
	return out
}

// Virtuale: il desktop virtuale (tutti gli schermi insieme). Rett vuoto se l'elenco è vuoto.
func Virtuale(l []Monitor) Rett {
	if len(l) == 0 {
		return Rett{}
	}
	x0, y0, x1, y1 := l[0].X, l[0].Y, l[0].X+l[0].W, l[0].Y+l[0].H
	for _, m := range l[1:] {
		x0, y0 = min(x0, m.X), min(y0, m.Y)
		x1, y1 = max(x1, m.X+m.W), max(y1, m.Y+m.H)
	}
	return Rett{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

// SceltaMonitor: lo schermo scelto dal telefono. Elenca dà gli schermi attaccati adesso (Windows;
// nei test una funzione finta). Sicura da usare da più goroutine.
type SceltaMonitor struct {
	Elenca func() []Monitor

	mu sync.Mutex
	id string // "" = il principale
}

func (s *SceltaMonitor) elenco() []Monitor {
	if s == nil || s.Elenca == nil {
		return nil
	}
	return OrdinaMonitor(s.Elenca())
}

// Stato: gli schermi (ordinati e numerati) e l'ID di quello che si vede sul telefono. Se lo schermo
// scelto non c'è più (staccato, spento) la scelta torna al principale.
func (s *SceltaMonitor) Stato() ([]Monitor, string) {
	l := s.elenco()
	m, ok := s.attualeIn(l)
	if !ok {
		return l, ""
	}
	return l, m.ID
}

// Attuale: lo schermo da catturare e su cui mandare i tocchi. ok = falso se Windows non ha dato
// nessuno schermo (allora si usa lo schermo principale di GetSystemMetrics).
func (s *SceltaMonitor) Attuale() (Monitor, bool) {
	return s.attualeIn(s.elenco())
}

func (s *SceltaMonitor) attualeIn(l []Monitor) (Monitor, bool) {
	if s == nil || len(l) == 0 {
		return Monitor{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var prim Monitor
	for _, m := range l {
		if s.id != "" && m.ID == s.id {
			return m, true
		}
		if m.Principale {
			prim = m
		}
	}
	// scelto sparito (o mai scelto): il principale, e la scelta si dimentica (se lo schermo torna
	// non salta su da solo mentre si sta usando l'altro)
	s.id = ""
	if prim.ID == "" {
		prim = l[0]
	}
	return prim, true
}

// Scegli: lo schermo con questo ID (deve essere tra quelli attaccati adesso). "" = il principale.
func (s *SceltaMonitor) Scegli(id string) bool {
	if s == nil {
		return false
	}
	l := s.elenco()
	if id == "" {
		s.mu.Lock()
		s.id = ""
		s.mu.Unlock()
		return true
	}
	for _, m := range l {
		if m.ID == id {
			s.mu.Lock()
			if m.Principale {
				s.id = ""
			} else {
				s.id = id
			}
			s.mu.Unlock()
			return true
		}
	}
	return false
}

// Dimentica: si torna al principale (telecomando spento).
func (s *SceltaMonitor) Dimentica() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.id = ""
	s.mu.Unlock()
}
