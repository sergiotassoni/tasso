package telecomando

import (
	"context"
	"image"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// 3.3.3 (caccia C5-1): con 1 o 2 indirizzi la sospensione per tutti non scattava mai: 15 codici ogni
// 15 minuti per sempre. Ora dopo MaxSbagli*MaxBruciati*4 sbagli con la pagina aperta il codice si
// ferma, e riparte solo quando la pagina Telecomando si chiude e si riapre.
func TestCaccia333CodiceFermoConDueIndirizzi(t *testing.T) {
	ora := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	c := NuovoCodiceBreve()
	c.ora = func() time.Time { return ora }
	prove := 0
	for sec := 0; sec < 10*3600; sec++ {
		ora = ora.Add(time.Second)
		c.Attiva(true)
		c.Attuale()
		ip := []string{"192.168.1.50", "192.168.1.51"}[sec%2]
		if c.EsitoDa(ip, "999999") == CodiceSbagliato {
			prove++
		}
	}
	if max := c.MaxSbagli * c.MaxBruciati * 4; prove > max+1 || !c.Fermo() {
		t.Fatalf("codici provati in 10 ore con 2 indirizzi: %d (massimo %d), fermo=%v", prove, max, c.Fermo())
	}
	// la pagina si chiude e si riapre: il codice riparte
	c.Attiva(false)
	c.Attiva(true)
	if k, _ := c.Attuale(); k == "" || c.Fermo() {
		t.Fatal("riaperta la pagina il codice non riparte")
	}
}

// 3.3.3 (caccia C5-3): le richieste di un altro sito (Sec-Fetch-Site: cross-site) si rifiutano senza
// contare come tentativi. Il telefono vero passa sempre: QR aperto dalla fotocamera o da un'altra app
// (navigate su "/", none, cross-site o senza intestazione) e la pagina già aperta (same-origin).
func TestCaccia333SecFetchSite(t *testing.T) {
	p := nuovoProva(t)
	const da = "192.168.1.20:5000"
	richiesta := func(metodo, url, sito, modo, dest string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(metodo, url, nil)
		if sito != "" {
			req.Header.Set("Sec-Fetch-Site", sito)
		}
		if modo != "" {
			req.Header.Set("Sec-Fetch-Mode", modo)
		}
		if dest != "" {
			req.Header.Set("Sec-Fetch-Dest", dest)
		}
		return registra(p.s, req, da)
	}
	// un sito qualsiasi aperto sul telefono prova chiavi a caso: rifiutato, e l'indirizzo non si blocca
	for i := 0; i < 50; i++ {
		if rr := richiesta("GET", "/api/stato?k=sbagliata", "cross-site", "no-cors", "image"); rr.Code != http.StatusForbidden {
			t.Fatalf("cross-site img: %d", rr.Code)
		}
		if rr := richiesta("GET", "/?k=sbagliata", "cross-site", "navigate", "iframe"); rr.Code != http.StatusForbidden {
			t.Fatalf("cross-site iframe: %d", rr.Code)
		}
		if rr := richiesta("POST", "/api/codice", "cross-site", "no-cors", "empty"); rr.Code != http.StatusForbidden {
			t.Fatalf("cross-site codice: %d", rr.Code)
		}
	}
	if p.s.lim.Bloccato("192.168.1.20") || p.s.lim.TroppiTutti() {
		t.Fatal("le richieste di un altro sito hanno contato come tentativi")
	}
	// il telefono vero
	for _, c := range []struct{ sito, modo, dest string }{
		{"", "", ""}, {"none", "navigate", "document"}, {"cross-site", "navigate", "document"}, {"cross-site", "navigate", ""},
	} {
		if rr := richiesta("GET", "/?k="+p.qrOra(), c.sito, c.modo, c.dest); rr.Code != http.StatusOK {
			t.Errorf("QR aperto (%q %q %q): %d", c.sito, c.modo, c.dest, rr.Code)
		}
		if rr := richiesta("GET", "/", c.sito, c.modo, c.dest); rr.Code != http.StatusOK {
			t.Errorf("indirizzo corto (%q %q %q): %d", c.sito, c.modo, c.dest, rr.Code)
		}
	}
	if rr := richiesta("GET", "/api/stato?k="+p.chiave, "same-origin", "cors", "empty"); rr.Code != http.StatusOK {
		t.Errorf("pagina aperta (same-origin): %d", rr.Code)
	}
	if rr := richiesta("GET", "/api/stato?k="+p.chiave, "", "", ""); rr.Code != http.StatusOK {
		t.Errorf("browser senza Sec-Fetch: %d", rr.Code)
	}
}

// 3.3.3 (caccia C5-5): la cattura si ferma mentre una richiesta dello schermo aspetta: la richiesta la
// riaccende e riceve il fotogramma (prima aspettava fino alla scadenza a mani vuote).
func TestCaccia333CatturaRiaccesa(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	s := Nuovo(Ospite{Cattura: func(int) (*image.RGBA, bool, error) { return img, true, nil }}, NuovaChiave())
	s.fl.mu.Lock()
	s.fl.attivo = true // come un giro che sta per uscire
	s.fl.mu.Unlock()
	fatto := make(chan []byte, 1)
	go func() {
		jpg, _, _, _ := s.fl.aspetta(context.Background(), "tel", 0, 3*time.Second)
		fatto <- jpg
	}()
	time.Sleep(100 * time.Millisecond)
	s.fl.mu.Lock()
	s.fl.attivo = false // il giro è uscito
	s.fl.cond.Broadcast()
	s.fl.mu.Unlock()
	select {
	case jpg := <-fatto:
		if jpg == nil {
			t.Fatal("nessun fotogramma: la cattura non si è riaccesa")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("la richiesta aspetta ancora: la cattura non si è riaccesa")
	}
	s.fl.via("tel")
	time.Sleep(guardaPer + 200*time.Millisecond) // il giro si ferma da solo
}
