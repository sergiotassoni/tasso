package telecomando

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// richiesta fatta da un indirizzo della rete di casa, con il cookie k (se c'è)
// qrOra: il QR di adesso, come lo mostra la pagina Telecomando (3.3.5: quello già usato vale solo per lo stesso telefono).
func (p *prova) qrOra() string {
	p.s.CodiceVisibile(true)
	p.s.mu.Lock()
	defer p.s.mu.Unlock()
	return p.s.chiave
}

func (p *prova) daIP(t *testing.T, metodo, u, ip, k string) *httptest.ResponseRecorder {
	t.Helper()
	var body *strings.Reader
	if metodo == "POST" {
		body = strings.NewReader(`{}`)
	} else {
		body = strings.NewReader("")
	}
	req := httptest.NewRequest(metodo, u, body)
	req.RemoteAddr = ip + ":5555"
	if k != "" {
		req.AddCookie(&http.Cookie{Name: cookieNome, Value: k})
	}
	w := httptest.NewRecorder()
	p.s.ServeHTTP(w, req)
	return w
}

func cookieDa(w *httptest.ResponseRecorder) string {
	for _, c := range w.Result().Cookies() {
		if c.Name == cookieNome {
			return c.Value
		}
	}
	return ""
}

// P15 (a): con una VPN accesa (preferita da Windows) si ascolta sul Wi-Fi; solo VPN = nessuna rete di casa.
func TestLottoGVPN(t *testing.T) {
	c := []Candidato{{"Tailscale", net.ParseIP("10.44.3.7")}, {"Wi-Fi", net.ParseIP("192.168.1.20")}}
	if ip := ScegliIP(c, net.ParseIP("10.44.3.7")); ip.String() != "192.168.1.20" {
		t.Fatalf("scelto %v, voglio il Wi-Fi", ip)
	}
	if ip := ScegliIP([]Candidato{{"NordLynx", net.ParseIP("10.5.0.2")}}, net.ParseIP("10.5.0.2")); ip != nil {
		t.Fatalf("solo VPN: %v, voglio nil", ip)
	}
	// Hyper-V con switch esterno, unica scheda: resta buona
	if ip := ScegliIP([]Candidato{{"vEthernet (Esterno)", net.ParseIP("192.168.1.30")}}, net.ParseIP("192.168.1.30")); ip.String() != "192.168.1.30" {
		t.Fatalf("Hyper-V esterno: %v", ip)
	}
}

// P15 (b): solo telefoni della stessa rete del PC.
func TestLottoGStessaRete(t *testing.T) {
	p := nuovoProva(t)
	_, n, _ := net.ParseCIDR("192.168.1.0/24")
	p.s.mu.Lock()
	p.s.rete = n
	p.s.mu.Unlock()
	if w := p.daIP(t, "GET", "/?k="+p.qr, "10.9.9.9", ""); w.Code != http.StatusForbidden {
		t.Fatalf("da un'altra rete privata: %d", w.Code)
	}
	if w := p.daIP(t, "GET", "/?k="+p.qrOra(), "192.168.1.50", ""); w.Code != http.StatusOK {
		t.Fatalf("dalla rete di casa: %d", w.Code)
	}
}

// P16: una chiave non usata da più di 30 giorni non vale più (anche se il telefono la tiene), la voce
// diventa "scaduta" e non conta nel limite di 8; il cookie dura 30 giorni.
func TestLottoGScadenza30Giorni(t *testing.T) {
	p := nuovoProva(t)
	w := p.daIP(t, "GET", "/", "192.168.1.50", p.chiave)
	if w.Code != 200 {
		t.Fatalf("appena collegato: %d", w.Code)
	}
	for _, c := range w.Result().Cookies() {
		if c.Name == cookieNome && c.MaxAge != 30*24*3600 {
			t.Fatalf("cookie di %d secondi", c.MaxAge)
		}
	}
	p.s.mu.Lock()
	v := p.s.perID[p.id]
	v.Ultimo = time.Now().Add(-400 * 24 * time.Hour)
	v.Da = v.Ultimo
	p.s.mu.Unlock()
	w = p.daIP(t, "GET", "/api/stato?k="+p.chiave, "192.168.1.50", "")
	if w.Code != http.StatusForbidden || w.Header().Get("X-Tasso") != "scaduto" {
		t.Fatalf("chiave di 400 giorni fa: %d %q", w.Code, w.Header().Get("X-Tasso"))
	}
	w = p.daIP(t, "GET", "/", "192.168.1.50", p.chiave)
	if w.Code != http.StatusForbidden || w.Header().Get("X-Tasso") != "scaduto" {
		t.Fatalf("pagina col cookie scaduto: %d %q %s", w.Code, w.Header().Get("X-Tasso"), w.Body.String())
	}
	st := p.s.Staccati()
	if len(st) != 1 || !st[0].Scaduto || len(p.s.Dispositivi()) != 0 {
		t.Fatalf("staccati %+v dispositivi %d", st, len(p.s.Dispositivi()))
	}
	if !strings.Contains(string(p.salvato()), `"scad":true`) {
		time.Sleep(200 * time.Millisecond)
		if !strings.Contains(string(p.salvato()), `"scad":true`) {
			t.Fatalf("scadenza non salvata: %s", p.salvato())
		}
	}
	// col QR si rientra
	if w := p.daIP(t, "GET", "/?k="+p.qrOra(), "192.168.1.50", ""); w.Code != 200 {
		t.Fatalf("rientro col QR: %d", w.Code)
	}
}

// C3A-N3: lo stesso telefono (nome e indirizzo) che rifà il QR dopo più di un'ora prende il posto
// della voce vecchia: niente 8 "fantasmi".
func TestLottoGFantasmi(t *testing.T) {
	p := nuovoProva(t)
	for i := 0; i < 12; i++ {
		p.s.mu.Lock()
		for _, v := range p.s.elenco {
			v.Ultimo = time.Now().Add(-2 * time.Hour)
		}
		qr := p.s.chiave
		p.s.qrVistoAt = time.Now()
		p.s.mu.Unlock()
		if r, _ := p.get(t, "/?k="+qr); r.StatusCode != 200 {
			t.Fatalf("QR %d: %d", i, r.StatusCode)
		}
	}
	if n := len(p.s.Dispositivi()); n != 1 {
		t.Fatalf("dispositivi: %d, voglio 1", n)
	}
	// la chiave vecchia non è un tentativo (T1-N1)
	if r, _ := p.get(t, "/api/stato?k="+p.chiave); r.StatusCode != http.StatusForbidden || p.s.lim.Bloccato("127.0.0.1") {
		t.Fatalf("chiave del fantasma: %d", r.StatusCode)
	}
}

// T1-N1: dopo "Scollega tutti" le richieste con la chiave vecchia non bruciano i tentativi: il codice
// a 6 cifre giusto entra anche dopo 2 errori di battitura.
func TestLottoGScollegaTuttiPoiCodice(t *testing.T) {
	p := nuovoProva(t)
	p.s.CodiceVisibile(true)
	vecchia := p.chiave
	p.s.CambiaChiave(NuovaChiave())
	for i := 0; i < 5; i++ {
		p.get(t, "/api/stato?k="+vecchia)
	}
	for i := 0; i < 2; i++ {
		p.post(t, "/api/codice", map[string]string{"c": "000000"})
	}
	c, _ := p.s.cod.Attuale()
	if r, j := p.post(t, "/api/codice", map[string]string{"c": c}); r.StatusCode != http.StatusOK {
		t.Fatalf("codice giusto rifiutato: %d %v", r.StatusCode, j)
	}
}

// C3B-N4: il QR vale una volta (dopo un attimo di grazia) e scade con la pagina Telecomando chiusa.
func TestLottoGQRUnaVolta(t *testing.T) {
	p := nuovoProva(t)
	p.s.mu.Lock()
	nuovo := p.s.chiave
	p.s.qrUsataFino = time.Now().Add(-time.Second) // grazia finita
	p.s.mu.Unlock()
	if nuovo == p.qr {
		t.Fatal("dopo il collegamento il QR doveva cambiare")
	}
	if r, _ := p.get(t, "/?k="+p.qr); r.StatusCode == http.StatusOK {
		t.Fatal("il QR già usato apre ancora")
	}
	// pagina chiusa da più di 10 minuti: il QR nuovo non apre
	p.s.mu.Lock()
	p.s.qrVistoAt = time.Now().Add(-11 * time.Minute)
	p.s.mu.Unlock()
	if r, _ := p.get(t, "/?k="+nuovo); r.StatusCode == http.StatusOK {
		t.Fatal("QR scaduto apre ancora")
	}
	// la pagina si riapre: QR nuovo (salvato) e vale
	salvata := make(chan string, 1)
	p.s.o.SalvaChiave = func(k string) error { salvata <- k; return nil }
	p.s.CodiceVisibile(true)
	p.s.mu.Lock()
	terzo := p.s.chiave
	p.s.mu.Unlock()
	if terzo == nuovo {
		t.Fatal("QR scaduto non rinnovato")
	}
	select {
	case k := <-salvata:
		if k != terzo {
			t.Fatal("salvata la chiave sbagliata")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("chiave nuova non salvata")
	}
	if r, _ := p.get(t, "/?k="+terzo); r.StatusCode != http.StatusOK {
		t.Fatalf("QR nuovo: %d", r.StatusCode)
	}
	// i telefoni già collegati restano dentro
	if r, _ := p.get(t, "/api/stato?k="+p.chiave); r.StatusCode != 200 {
		t.Fatalf("telefono collegato: %d", r.StatusCode)
	}
}

// C5B-6: qualità e lato per telefono; vale il più alto fra chi guarda.
func TestLottoGQualitaPerTelefono(t *testing.T) {
	f := &Nuovo(Ospite{}, NuovaChiave()).fl
	f.ultima = map[string]time.Time{"a": time.Now(), "b": time.Now()}
	f.preferenza("a", 76, 1072)
	f.preferenza("b", 45, 640)
	if q, l := f.scelte(); q != 76 || l != 1072 {
		t.Fatalf("scelte %d %d", q, l)
	}
	f.via("a")
	if q, l := f.scelte(); q != 45 || l != 640 {
		t.Fatalf("dopo via: %d %d", q, l)
	}
}

// C3B-N7: troppe connessioni dallo stesso indirizzo si chiudono.
func TestLottoGTroppeConnessioni(t *testing.T) {
	s := Nuovo(Ospite{}, NuovaChiave())
	chiuse := 0
	var conn []net.Conn
	for i := 0; i < maxConnIP+4; i++ {
		a, b := net.Pipe()
		defer b.Close()
		c := &connFinta{Conn: a, ip: "192.168.1.9:1000"}
		conn = append(conn, c)
		s.statoConn(c, http.StateNew)
		if c.chiusa {
			chiuse++
		}
	}
	if chiuse != 4 {
		t.Fatalf("chiuse %d, voglio 4", chiuse)
	}
	for _, c := range conn {
		s.statoConn(c, http.StateClosed)
	}
	if len(s.connIP) != 0 || len(s.connPer) != 0 {
		t.Fatalf("conti rimasti: %d %d", len(s.connIP), len(s.connPer))
	}
}

type connFinta struct {
	net.Conn
	ip     string
	chiusa bool
}

type indFinto string

func (a indFinto) Network() string { return "tcp" }
func (a indFinto) String() string  { return string(a) }

func (c *connFinta) RemoteAddr() net.Addr { return indFinto(c.ip) }
func (c *connFinta) Close() error         { c.chiusa = true; return c.Conn.Close() }

// 3.3.4: per 2 minuti il QR appena usato vale solo per il telefono che l'ha usato; un secondo telefono
// con lo stesso QR resta fuori (senza bruciare i tentativi) ed entra col QR nuovo.
func TestQRUsatoSoloStessoTelefono(t *testing.T) {
	p := nuovoProva(t)
	p.s.mu.Lock()
	qr := p.s.chiave
	p.s.qrVistoAt = time.Now()
	p.s.mu.Unlock()
	if w := p.daIP(t, "GET", "/?k="+qr, "192.168.1.50", ""); w.Code != http.StatusOK {
		t.Fatalf("primo telefono: %d", w.Code)
	}
	if w := p.daIP(t, "GET", "/?k="+qr, "192.168.1.50", ""); w.Code != http.StatusOK {
		t.Fatalf("stesso telefono, seconda apertura: %d", w.Code)
	}
	prima := len(p.s.Dispositivi())
	for i := 0; i < 8; i++ {
		if w := p.daIP(t, "GET", "/?k="+qr, "192.168.1.51", ""); w.Code == http.StatusOK {
			t.Fatal("un secondo telefono entra col QR già usato")
		}
	}
	if n := len(p.s.Dispositivi()); n != prima || p.s.lim.Bloccato("192.168.1.51") {
		t.Fatalf("dispositivi %d (prima %d), bloccato %v", n, prima, p.s.lim.Bloccato("192.168.1.51"))
	}
	p.s.mu.Lock()
	nuovo := p.s.chiave
	p.s.mu.Unlock()
	if w := p.daIP(t, "GET", "/?k="+nuovo, "192.168.1.51", ""); w.Code != http.StatusOK {
		t.Fatalf("secondo telefono col QR nuovo: %d", w.Code)
	}
}
