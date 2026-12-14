package telecomando

import (
	"bytes"
	"encoding/json"
	"image"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// 3.3.2: scelta dello schermo (PC con più schermi). Logica pura: l'elenco di Windows è finto.

// elencoFinto: gli schermi "attaccati", cambiabili dal test (schermo staccato o riattaccato).
type elencoFinto struct {
	mu sync.Mutex
	l  []Monitor
}

func (e *elencoFinto) metti(l ...Monitor) {
	e.mu.Lock()
	e.l = append([]Monitor(nil), l...)
	e.mu.Unlock()
}

func (e *elencoFinto) elenca() []Monitor {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]Monitor(nil), e.l...)
}

// i 3 schermi di Sergio (esempio): uno a sinistra, il principale, un 4K (150%) a destra e più in alto.
// Tasso è "per-monitor DPI aware": tutto in pixel veri, anche con DPI diversi.
var (
	monSin  = Monitor{ID: `\\.\DISPLAY2`, X: -1920, Y: 0, W: 1920, H: 1080}
	monPrim = Monitor{ID: `\\.\DISPLAY1`, X: 0, Y: 0, W: 2560, H: 1440, Principale: true}
	monDes  = Monitor{ID: `\\.\DISPLAY3`, X: 2560, Y: -360, W: 3840, H: 2160}
)

func TestOrdinaMonitor(t *testing.T) {
	// ordine di Windows a caso, un doppione (stessa uscita vista da due schede), uno senza grandezza
	l := OrdinaMonitor([]Monitor{monDes, monPrim, {ID: "rotto", W: 0, H: 100}, monSin, monPrim})
	if len(l) != 3 {
		t.Fatalf("schermi: %d, voglio 3 (%+v)", len(l), l)
	}
	for i, id := range []string{monSin.ID, monPrim.ID, monDes.ID} {
		if l[i].ID != id || l[i].N != i+1 {
			t.Errorf("posto %d: %s n=%d, voglio %s n=%d", i, l[i].ID, l[i].N, id, i+1)
		}
	}
	if !l[1].Principale || l[0].Principale || l[2].Principale {
		t.Errorf("principale sbagliato: %+v", l)
	}
	// nessuno segnato principale: quello in 0,0
	l = OrdinaMonitor([]Monitor{{ID: "a", X: 1920, W: 1920, H: 1080}, {ID: "b", X: 0, W: 1920, H: 1080}})
	if !l[0].Principale || l[0].ID != "b" {
		t.Errorf("senza principale: %+v", l)
	}
	// due segnati principale (non deve succedere): ne resta uno
	l = OrdinaMonitor([]Monitor{{ID: "a", W: 10, H: 10, Principale: true}, {ID: "b", X: 10, W: 10, H: 10, Principale: true}})
	if !l[0].Principale || l[1].Principale {
		t.Errorf("due principali: %+v", l)
	}
	if len(OrdinaMonitor(nil)) != 0 {
		t.Error("elenco vuoto")
	}
	// mai più di MaxMonitor
	var tanti []Monitor
	for i := 0; i < 20; i++ {
		tanti = append(tanti, Monitor{ID: string(rune('a' + i)), X: i * 100, W: 100, H: 100})
	}
	if n := len(OrdinaMonitor(tanti)); n != MaxMonitor {
		t.Errorf("tanti schermi: %d", n)
	}
}

func TestVirtuale(t *testing.T) {
	v := Virtuale([]Monitor{monSin, monPrim, monDes})
	if v != (Rett{X: -1920, Y: -360, W: 1920 + 2560 + 3840, H: 2160}) {
		t.Errorf("desktop virtuale %+v", v)
	}
	if Virtuale(nil) != (Rett{}) {
		t.Error("vuoto")
	}
}

// pixelDa: il contrario di Assoluto, come fa Windows con MOUSEEVENTF_VIRTUALDESK.
func pixelDa(ax, ay int32, virt Rett) (float64, float64) {
	return float64(virt.X) + float64(ax)*float64(virt.W-1)/65535, float64(virt.Y) + float64(ay)*float64(virt.H-1)/65535
}

// Il tocco sul telefono va sullo schermo che si vede, anche se è a sinistra o sopra del principale
// (coordinate negative) e con grandezze (DPI) diverse.
func TestAssolutoSchermoScelto(t *testing.T) {
	sopra := Monitor{ID: "sopra", X: 0, Y: -1080, W: 1920, H: 1080}
	casi := []struct {
		nome  string
		tutti []Monitor
	}{
		{"tre in fila (sinistra negativa, 4K più in alto)", []Monitor{monSin, monPrim, monDes}},
		{"uno sopra", []Monitor{monPrim, sopra}},
		{"sopra e a sinistra", []Monitor{monSin, monPrim, sopra}},
	}
	for _, c := range casi {
		virt := Virtuale(c.tutti)
		for _, m := range c.tutti {
			r := m.Rett()
			for _, p := range [][2]float64{{0, 0}, {1, 1}, {0.5, 0.5}, {0, 1}, {1, 0}, {0.25, 0.75}} {
				ax, ay := Assoluto(p[0], p[1], r, virt)
				x, y := pixelDa(ax, ay, virt)
				vx := float64(r.X) + p[0]*float64(r.W-1)
				vy := float64(r.Y) + p[1]*float64(r.H-1)
				// un passo di 65535 vale al massimo virt/65535 pixel (8320 px: 0,13): entro 1 pixel
				if math.Abs(x-vx) > 1 || math.Abs(y-vy) > 1 {
					t.Errorf("%s, %s %v: arriva a %.1f,%.1f, voglio %.1f,%.1f", c.nome, m.ID, p, x, y, vx, vy)
				}
				// e sempre dentro lo schermo scelto (mai sul vicino)
				if x < float64(r.X)-0.5 || x > float64(r.X+r.W)-0.5 || y < float64(r.Y)-0.5 || y > float64(r.Y+r.H)-0.5 {
					t.Errorf("%s, %s %v: fuori dallo schermo (%.1f,%.1f)", c.nome, m.ID, p, x, y)
				}
			}
		}
	}
	// lo spigolo in alto a sinistra dello schermo più a sinistra è lo 0 di Windows
	virt := Virtuale([]Monitor{monSin, monPrim, monDes})
	if ax, _ := Assoluto(0, 0, monSin.Rett(), virt); ax != 0 {
		t.Errorf("sinistra: %d", ax)
	}
	if ax, ay := Assoluto(1, 1, monDes.Rett(), virt); ax != 65535 || ay != 65535 {
		t.Errorf("destra in basso: %d,%d", ax, ay)
	}
}

func TestSceltaMonitor(t *testing.T) {
	e := &elencoFinto{}
	e.metti(monPrim, monDes, monSin)
	s := &SceltaMonitor{Elenca: e.elenca}

	l, id := s.Stato()
	if len(l) != 3 || id != monPrim.ID {
		t.Fatalf("all'inizio: %d schermi, scelto %q (voglio il principale)", len(l), id)
	}
	if !s.Scegli(monDes.ID) {
		t.Fatal("scelta del terzo rifiutata")
	}
	if m, ok := s.Attuale(); !ok || m.ID != monDes.ID || m.N != 3 {
		t.Errorf("attuale %+v %v", m, ok)
	}
	// un ID che non c'è: rifiutato, la scelta resta
	if s.Scegli(`\\.\DISPLAY9`) {
		t.Error("schermo inesistente accettato")
	}
	if _, id := s.Stato(); id != monDes.ID {
		t.Errorf("dopo un ID sbagliato: %q", id)
	}
	// "" = torna al principale
	if !s.Scegli("") {
		t.Error("principale rifiutato")
	}
	if m, _ := s.Attuale(); m.ID != monPrim.ID {
		t.Errorf("principale: %+v", m)
	}

	// lo schermo scelto sparisce (staccato, spento): si torna al principale senza errori
	s.Scegli(monSin.ID)
	e.metti(monPrim, monDes)
	if m, ok := s.Attuale(); !ok || m.ID != monPrim.ID {
		t.Errorf("schermo sparito: %+v %v", m, ok)
	}
	// e se torna non salta su da solo
	e.metti(monPrim, monDes, monSin)
	if _, id := s.Stato(); id != monPrim.ID {
		t.Errorf("schermo tornato: scelto %q, voglio il principale", id)
	}
	// sparisce anche il principale (cambia la configurazione): il primo che c'è
	e.metti(Monitor{ID: "solo", X: 100, W: 800, H: 600})
	if m, ok := s.Attuale(); !ok || m.ID != "solo" || !m.Principale {
		t.Errorf("solo uno: %+v %v", m, ok)
	}
	// nessuno schermo da Windows: ok falso (Tasso usa GetSystemMetrics)
	e.metti()
	if _, ok := s.Attuale(); ok {
		t.Error("senza schermi: ok vero")
	}
	if l, id := s.Stato(); len(l) != 0 || id != "" {
		t.Errorf("senza schermi: %v %q", l, id)
	}
	if s.Scegli("x") {
		t.Error("senza schermi: scelta accettata")
	}
	// nil e senza Elenca: niente panic
	var zero *SceltaMonitor
	if _, ok := zero.Attuale(); ok || zero.Scegli("") {
		t.Error("nil")
	}
	zero.Dimentica()
	if _, ok := (&SceltaMonitor{}).Attuale(); ok {
		t.Error("senza Elenca")
	}
	// Dimentica: di nuovo il principale
	e.metti(monPrim, monDes)
	s.Scegli(monDes.ID)
	s.Dimentica()
	if _, id := s.Stato(); id != monPrim.ID {
		t.Errorf("dopo Dimentica: %q", id)
	}
}

// più telefoni e la cattura insieme mentre gli schermi cambiano (con -race)
func TestSceltaMonitorInsieme(t *testing.T) {
	e := &elencoFinto{}
	e.metti(monSin, monPrim, monDes)
	s := &SceltaMonitor{Elenca: e.elenca}
	var wg sync.WaitGroup
	for g := 0; g < 6; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 300; i++ {
				switch (g + i) % 4 {
				case 0:
					s.Scegli([]string{monSin.ID, monPrim.ID, monDes.ID, ""}[i%4])
				case 1:
					if m, ok := s.Attuale(); ok && m.W <= 0 {
						t.Error("schermo senza grandezza")
					}
				case 2:
					s.Stato()
				case 3:
					if i%2 == 0 {
						e.metti(monPrim, monDes)
					} else {
						e.metti(monSin, monPrim, monDes)
					}
				}
			}
		}(g)
	}
	wg.Wait()
}

// ---------------------------------------------------------------- rotte del server

func nuovoProvaMonitor(t *testing.T, e *elencoFinto) *prova {
	p := &prova{qr: NuovaChiave()}
	img := image.NewRGBA(image.Rect(0, 0, 32, 18))
	p.s = Nuovo(Ospite{
		Pagina:  func() []byte { return []byte("<html>pagina</html>") },
		Stato:   func() map[string]interface{} { return map[string]interface{}{"cpu": 1.0} },
		Cattura: func(int) (*image.RGBA, bool, error) { return img, true, nil },
		Schermi: &SceltaMonitor{Elenca: e.elenca},
	}, p.qr)
	p.ts = httptest.NewServer(p.s)
	t.Cleanup(p.ts.Close)
	p.chiave, p.id = p.collega(t)
	return p
}

type statoMon struct {
	Monitor struct {
		Elenco []Monitor `json:"elenco"`
		Scelto string    `json:"scelto"`
	} `json:"monitor"`
}

func leggiStatoMon(t *testing.T, p *prova, percorso string) statoMon {
	t.Helper()
	r, b := p.get(t, percorso)
	if r.StatusCode != 200 {
		t.Fatalf("%s: %d", percorso, r.StatusCode)
	}
	var st statoMon
	if strings.HasPrefix(percorso, "/api/schermi") {
		if err := json.Unmarshal(b, &st.Monitor); err != nil {
			t.Fatal(err)
		}
		return st
	}
	if err := json.Unmarshal(b, &st); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestRotteSchermi(t *testing.T) {
	e := &elencoFinto{}
	e.metti(monPrim, monSin, monDes)
	p := nuovoProvaMonitor(t, e)
	k := "?k=" + p.chiave

	// elenco in /api/stato e in GET /api/schermi
	st := leggiStatoMon(t, p, "/api/stato"+k)
	if len(st.Monitor.Elenco) != 3 || st.Monitor.Scelto != monPrim.ID || st.Monitor.Elenco[0].ID != monSin.ID || !st.Monitor.Elenco[1].Principale {
		t.Fatalf("stato: %+v", st.Monitor)
	}
	if st := leggiStatoMon(t, p, "/api/schermi"+k); len(st.Monitor.Elenco) != 3 {
		t.Errorf("/api/schermi: %+v", st.Monitor)
	}
	// senza chiave: niente elenco, niente scelta
	if r, _ := p.get(t, "/api/schermi"); r.StatusCode != http.StatusForbidden {
		t.Errorf("/api/schermi senza chiave: %d", r.StatusCode)
	}
	if r, _ := p.post(t, "/api/schermi/scegli", map[string]string{"id": monDes.ID}); r.StatusCode != http.StatusForbidden {
		t.Errorf("scegli senza chiave: %d", r.StatusCode)
	}
	if r, _ := p.post(t, "/api/schermi/scegli?k="+NuovaChiave(), map[string]string{"id": monDes.ID}); r.StatusCode != http.StatusForbidden {
		t.Errorf("scegli con chiave sbagliata: %d", r.StatusCode)
	}
	// la chiave del QR non vale come chiave del dispositivo
	if r, _ := p.post(t, "/api/schermi/scegli?k="+p.qr, map[string]string{"id": monDes.ID}); r.StatusCode != http.StatusForbidden {
		t.Errorf("scegli con la chiave del QR: %d", r.StatusCode)
	}
	// solo POST per scegliere; solo GET per l'elenco
	if r, _ := p.get(t, "/api/schermi/scegli"+k+"&id="+monDes.ID); r.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("GET su scegli: %d, voglio 405", r.StatusCode)
	}
	if r, _ := p.post(t, "/api/schermi"+k, map[string]string{"id": monDes.ID}); r.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST su elenco: %d, voglio 405", r.StatusCode)
	}
	// da un altro sito (Origin diversa): rifiutato
	b, _ := json.Marshal(map[string]string{"id": monDes.ID})
	req, _ := http.NewRequest("POST", p.ts.URL+"/api/schermi/scegli"+k, bytes.NewReader(b))
	req.Header.Set("Origin", "http://cattivo.example")
	req.Header.Set("Content-Type", "application/json")
	if r, err := http.DefaultClient.Do(req); err != nil || r.StatusCode != http.StatusForbidden {
		t.Errorf("Origin di un altro sito: %v %v", r, err)
	} else {
		r.Body.Close()
	}
	if _, id := p.s.o.Schermi.Stato(); id != monPrim.ID {
		t.Fatalf("le richieste rifiutate hanno cambiato lo schermo: %q", id)
	}
	// Host sbagliato (DNS rebinding)
	p.s.mu.Lock()
	p.s.host = "192.168.1.5:47474"
	p.s.mu.Unlock()
	if r, _ := p.post(t, "/api/schermi/scegli"+k, map[string]string{"id": monDes.ID}); r.StatusCode != http.StatusForbidden {
		t.Errorf("Host sbagliato: %d", r.StatusCode)
	}
	p.s.mu.Lock()
	p.s.host = ""
	p.s.mu.Unlock()

	// con la chiave del dispositivo: scelto
	if r, out := p.post(t, "/api/schermi/scegli"+k, map[string]string{"id": monDes.ID}); r.StatusCode != 200 || out["r"] != "ok" {
		t.Fatalf("scelta: %d %v", r.StatusCode, out)
	}
	if st := leggiStatoMon(t, p, "/api/stato"+k); st.Monitor.Scelto != monDes.ID {
		t.Errorf("dopo la scelta: %q", st.Monitor.Scelto)
	}
	// ID che non c'è o troppo lungo: "no", la scelta resta
	for _, id := range []string{`\\.\DISPLAY7`, strings.Repeat("x", 200)} {
		if r, out := p.post(t, "/api/schermi/scegli"+k, map[string]string{"id": id}); r.StatusCode != 200 || out["r"] != "no" {
			t.Errorf("id %q: %d %v", id[:min(len(id), 12)], r.StatusCode, out)
		}
	}
	// corpo non JSON: 400
	if r, err := http.Post(p.ts.URL+"/api/schermi/scegli"+k, "application/json", strings.NewReader("{")); err != nil || r.StatusCode != http.StatusBadRequest {
		t.Errorf("corpo rotto: %v %v", r, err)
	} else {
		r.Body.Close()
	}
	// lo schermo scelto sparisce: lo stato dice il principale
	e.metti(monPrim, monSin)
	if st := leggiStatoMon(t, p, "/api/stato"+k); st.Monitor.Scelto != monPrim.ID || len(st.Monitor.Elenco) != 2 {
		t.Errorf("schermo sparito: %+v", st.Monitor)
	}
}

// senza Schermi (Tasso che non li dà): niente "monitor" nello stato, la scelta risponde "no"
func TestRotteSchermiSenzaElenco(t *testing.T) {
	p := nuovoProva(t)
	k := "?k=" + p.chiave
	_, b := p.get(t, "/api/stato"+k)
	if strings.Contains(string(b), `"monitor"`) {
		t.Errorf("monitor nello stato senza elenco: %s", b)
	}
	if r, out := p.post(t, "/api/schermi/scegli"+k, map[string]string{"id": "x"}); r.StatusCode != 200 || out["r"] != "no" {
		t.Errorf("scelta senza elenco: %d %v", r.StatusCode, out)
	}
	r, b := p.get(t, "/api/schermi"+k)
	if r.StatusCode != 200 || !strings.Contains(string(b), `"elenco":[]`) {
		t.Errorf("/api/schermi senza elenco: %d %s", r.StatusCode, b)
	}
}
