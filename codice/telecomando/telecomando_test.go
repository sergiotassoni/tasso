package telecomando

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestIPPrivato(t *testing.T) {
	si := []string{"192.168.1.10", "10.0.0.5", "172.16.0.1", "172.31.255.254"}
	no := []string{"8.8.8.8", "172.15.0.1", "172.32.0.1", "127.0.0.1", "0.0.0.0", "169.254.1.1", "::1", "fe80::1", "100.64.0.1"}
	for _, s := range si {
		if !IPPrivato(net.ParseIP(s)) {
			t.Errorf("%s dovrebbe essere privato", s)
		}
	}
	for _, s := range no {
		if IPPrivato(net.ParseIP(s)) {
			t.Errorf("%s non dovrebbe essere privato", s)
		}
	}
}

func TestScegliIP(t *testing.T) {
	c := []Candidato{
		{"vEthernet (WSL)", net.ParseIP("172.20.0.1")},
		{"Pubblica", net.ParseIP("8.8.4.4")},
		{"Wi-Fi", net.ParseIP("192.168.1.23")},
		{"VirtualBox Host-Only", net.ParseIP("192.168.56.1")},
	}
	if ip := ScegliIP(c, nil); ip.String() != "192.168.1.23" {
		t.Errorf("scelto %v, atteso il Wi-Fi", ip)
	}
	// 3.3.3 (P15): un preferito di una scheda virtuale non vince sulla scheda vera
	if ip := ScegliIP(c, net.ParseIP("172.20.0.1")); ip.String() != "192.168.1.23" {
		t.Errorf("con preferito virtuale: %v", ip)
	}
	if ip := ScegliIP(c, net.ParseIP("192.168.1.23")); ip.String() != "192.168.1.23" {
		t.Errorf("con preferito vero: %v", ip)
	}
	if ip := ScegliIP(c, net.ParseIP("8.8.4.4")); ip.String() != "192.168.1.23" {
		t.Errorf("preferito pubblico non va mai: %v", ip)
	}
	if ip := ScegliIP([]Candidato{{"Ethernet", net.ParseIP("1.2.3.4")}}, nil); ip != nil {
		t.Errorf("nessuna rete di casa: %v", ip)
	}
}

func TestChiave(t *testing.T) {
	a, b := NuovaChiave(), NuovaChiave()
	if a == b || !ChiaveValida(a) || len(a) != 43 {
		t.Fatalf("chiavi %q %q", a, b)
	}
	if !ChiaveUguale(a, a) || ChiaveUguale(b, a) || ChiaveUguale("", "") || ChiaveUguale(a[:42], a) {
		t.Fatal("confronto sbagliato")
	}
	if ChiaveValida("corta") || ChiaveValida(strings.Repeat("!", 43)) {
		t.Fatal("chiave non valida accettata")
	}
}

func TestLimitatore(t *testing.T) {
	l := NuovoLimitatore()
	ora := time.Unix(1000, 0)
	l.ora = func() time.Time { return ora }
	for i := 0; i < 4; i++ {
		l.Sbaglio("10.0.0.2")
	}
	if l.Bloccato("10.0.0.2") {
		t.Fatal("bloccato troppo presto")
	}
	l.Sbaglio("10.0.0.2")
	if !l.Bloccato("10.0.0.2") || l.Bloccato("10.0.0.3") {
		t.Fatal("il quinto sbaglio blocca solo quell'indirizzo")
	}
	ora = ora.Add(11 * time.Minute)
	if l.Bloccato("10.0.0.2") {
		t.Fatal("dopo 10 minuti si riprova")
	}
	// sbagli lenti (uno ogni 20 s) non bloccano
	for i := 0; i < 10; i++ {
		ora = ora.Add(20 * time.Second)
		l.Sbaglio("10.0.0.4")
	}
	if l.Bloccato("10.0.0.4") {
		t.Fatal("sbagli lenti non dovrebbero bloccare")
	}
	for i := 0; i < 40; i++ {
		l.Sbaglio("10.0.1." + string(rune('a'+i)))
	}
	if !l.TroppiTutti() {
		t.Fatal("tetto per tutti non scattato")
	}
	l.Azzera()
	if l.TroppiTutti() {
		t.Fatal("Azzera non azzera")
	}
}

func TestRidotteERiduci(t *testing.T) {
	if w, h := Ridotte(3840, 2160, 1280); w != 1280 || h != 720 {
		t.Errorf("4K -> %dx%d", w, h)
	}
	if w, h := Ridotte(1080, 1920, 1280); w != 720 || h != 1280 {
		t.Errorf("verticale -> %dx%d", w, h)
	}
	if w, h := Ridotte(800, 600, 1280); w != 800 || h != 600 {
		t.Errorf("piccolo -> %dx%d", w, h)
	}
	// 4x2 BGRA: metà sinistra blu, metà destra rossa; riduco a 2x1
	w, h, pitch := 4, 2, 4*4+8 // righe con byte in più alla fine, come le texture
	src := make([]byte, pitch*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			o := y*pitch + x*4
			if x < 2 {
				src[o] = 255 // B
			} else {
				src[o+2] = 255 // R
			}
			src[o+3] = 255
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, 2, 1))
	RiduciBGRA(dst, src, w, h, pitch)
	if c := dst.RGBAAt(0, 0); c != (color.RGBA{0, 0, 255, 255}) {
		t.Errorf("pixel sinistro %v, atteso blu", c)
	}
	if c := dst.RGBAAt(1, 0); c != (color.RGBA{255, 0, 0, 255}) {
		t.Errorf("pixel destro %v, atteso rosso", c)
	}
	// stessa grandezza: copia esatta
	same := image.NewRGBA(image.Rect(0, 0, 4, 2))
	RiduciBGRA(same, src, w, h, pitch)
	if same.RGBAAt(3, 1) != (color.RGBA{255, 0, 0, 255}) || same.RGBAAt(1, 1) != (color.RGBA{0, 0, 255, 255}) {
		t.Error("copia 1:1 sbagliata")
	}
	// buffer troppo corto: non deve andare in panico
	RiduciBGRA(dst, src[:10], w, h, pitch)
}

func TestAssoluto(t *testing.T) {
	prim := Rett{0, 0, 1920, 1080}
	// un solo schermo: angoli e centro
	if x, y := Assoluto(0, 0, prim, prim); x != 0 || y != 0 {
		t.Errorf("angolo: %d,%d", x, y)
	}
	if x, y := Assoluto(1, 1, prim, prim); x != 65535 || y != 65535 {
		t.Errorf("angolo opposto: %d,%d", x, y)
	}
	// due schermi: il secondo a sinistra (desktop virtuale da -1920 a 1920)
	virt := Rett{-1920, 0, 3840, 1080}
	x, _ := Assoluto(0, 0.5, prim, virt)
	if x < 32760 || x > 32780 {
		t.Errorf("schermo principale a destra: x=%d, atteso circa metà", x)
	}
	x, _ = Assoluto(1, 0.5, prim, virt)
	if x != 65535 {
		t.Errorf("bordo destro: %d", x)
	}
	// valori fuori misura arrivati dalla rete
	if x, y := Assoluto(-5, 7, prim, prim); x != 0 || y != 65535 {
		t.Errorf("fuori misura: %d,%d", x, y)
	}
}

func TestToccoValida(t *testing.T) {
	ok := []Tocco{{Tipo: "clic", X: .5, Y: .5}, {Tipo: "destro", X: 0, Y: 1}, {Tipo: "rotella", X: .1, Y: .1, D: -3},
		{Tipo: "testo", Testo: "ciao è"}, {Tipo: "tasto", Tasto: "invio"},
		{Tipo: "rel", DX: 12, DY: -3}, {Tipo: "rel", DX: -MaxRel, DY: MaxRel}, {Tipo: "clic", Qui: true}, {Tipo: "destro", Qui: true},
		{Tipo: "rotella", Qui: true, D: 2}, {Tipo: "tasto", Tasto: "alttab"}, {Tipo: "tasto", Tasto: "start"},
		{Tipo: "tasto", Tasto: "copia"}, {Tipo: "tasto", Tasto: "incolla"}, {Tipo: "tasto", Tasto: "annulla"}}
	no := []Tocco{{Tipo: "clic", X: 1.5, Y: .5}, {Tipo: "rotella", X: .1, Y: .1}, {Tipo: "rotella", D: 99},
		{Tipo: "testo"}, {Tipo: "testo", Testo: strings.Repeat("a", 501)}, {Tipo: "tasto", Tasto: "win"}, {Tipo: "formatta"},
		{Tipo: "rel"}, {Tipo: "rel", DX: MaxRel + 1}, {Tipo: "rel", DY: -MaxRel - 1}, {Tipo: "clic", Qui: true, X: 2},
		{Tipo: "tasto", Tasto: "altf4"}, {Tipo: "tasto", Tasto: "ctrl+alt+canc"}, {Tipo: "tasto", Tasto: "win+r"}}
	for _, x := range ok {
		if !x.Valida() {
			t.Errorf("rifiutato %+v", x)
		}
	}
	for _, x := range no {
		if x.Valida() {
			t.Errorf("accettato %+v", x)
		}
	}
}

// ---------------------------------------------------------------- server

type prova struct {
	s         *Server
	ts        *httptest.Server
	qr        string // chiave del codice QR (serve solo a collegarsi)
	chiave    string // chiave del dispositivo avuta col QR (127.0.0.1)
	id        string // il suo ID
	azioni    []string
	tocchi    []Tocco
	collegati atomic.Int32
	catture   atomic.Int32
	mu        sync.Mutex
	ultimoEl  []byte      // l'ultimo elenco dei dispositivi salvato
	rompi     atomic.Bool // B-05: il salvataggio non riesce
}

func (p *prova) salvato() []byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]byte(nil), p.ultimoEl...)
}

func nuovoProva(t *testing.T) *prova {
	p := &prova{qr: NuovaChiave()}
	img := image.NewRGBA(image.Rect(0, 0, 64, 36))
	for i := range img.Pix {
		img.Pix[i] = byte(i)
	}
	p.s = Nuovo(Ospite{
		Pagina: func() []byte { return []byte("<html>pagina</html>") },
		Stato:  func() map[string]interface{} { return map[string]interface{}{"cpu": 12.5} },
		Azione: func(n, a string) string { p.mu.Lock(); p.azioni = append(p.azioni, n); p.mu.Unlock(); return "ok" },
		Tocco:  func(x Tocco) error { p.mu.Lock(); p.tocchi = append(p.tocchi, x); p.mu.Unlock(); return nil },
		Cattura: func(int) (*image.RGBA, bool, error) {
			n := p.catture.Add(1)
			return img, n%5 == 1, nil // un fotogramma nuovo ogni 5 catture
		},
		Collegato: func(Dispositivo) { p.collegati.Add(1) },
		Salva: func(b []byte) error {
			if p.rompi.Load() {
				return errors.New("disco pieno")
			}
			p.mu.Lock()
			p.ultimoEl = append([]byte(nil), b...)
			p.mu.Unlock()
			return nil
		},
	}, p.qr)
	p.ts = httptest.NewServer(p.s)
	t.Cleanup(p.ts.Close)
	p.chiave, p.id = p.collega(t)
	return p
}

// collega: come il telefono che inquadra il QR: "/?k=<chiave del QR>" dà la chiave del dispositivo
// (cookie e pagina). Restituisce la chiave e l'ID del dispositivo nuovo.
func (p *prova) collega(t *testing.T) (string, string) {
	t.Helper()
	prima := map[string]bool{}
	for _, d := range p.s.Dispositivi() {
		prima[d.ID] = true
	}
	r, _ := p.get(t, "/?k="+p.qr)
	if r.StatusCode != 200 {
		t.Fatalf("collegamento col QR: %d", r.StatusCode)
	}
	k := ""
	for _, c := range r.Cookies() {
		if c.Name == cookieNome {
			k = c.Value
		}
	}
	if !ChiaveValida(k) || k == p.qr {
		t.Fatalf("chiave del dispositivo %q", k)
	}
	for _, d := range p.s.Dispositivi() {
		if !prima[d.ID] {
			return k, d.ID
		}
	}
	t.Fatal("dispositivo nuovo non nell'elenco")
	return "", ""
}

func (p *prova) get(t *testing.T, percorso string) (*http.Response, []byte) {
	t.Helper()
	r, err := http.Get(p.ts.URL + percorso)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	return r, b
}

func (p *prova) post(t *testing.T, percorso string, v interface{}) (*http.Response, map[string]string) {
	t.Helper()
	b, _ := json.Marshal(v)
	r, err := http.Post(p.ts.URL+percorso, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	out := map[string]string{}
	_ = json.NewDecoder(r.Body).Decode(&out)
	return r, out
}

func TestSenzaChiave403(t *testing.T) {
	p := nuovoProva(t)
	// 3.3.2: "/" senza chiave dà la pagina "scrivi il codice" (200), il resto resta 403
	if r, _ := p.get(t, "/"); r.StatusCode != http.StatusOK {
		t.Errorf("/ senza chiave: %d, atteso 200 (pagina del codice)", r.StatusCode)
	}
	for _, u := range []string{"/?k=sbagliata", "/api/stato", "/schermo.jpg?k=" + NuovaChiave()} {
		if r, _ := p.get(t, u); r.StatusCode != http.StatusForbidden {
			t.Errorf("%s: %d, atteso 403", u, r.StatusCode)
		}
	}
	r, b := p.get(t, "/?k="+p.chiave)
	if r.StatusCode != 200 || string(b) != "<html>pagina</html>" {
		t.Fatalf("con la chiave: %d %q", r.StatusCode, b)
	}
	if r.Header.Get("Cache-Control") != "no-store" || r.Header.Get("Referrer-Policy") != "no-referrer" || r.Header.Get("Content-Security-Policy") == "" {
		t.Error("intestazioni di sicurezza mancanti")
	}
}

func TestTroppiTentativi(t *testing.T) {
	p := nuovoProva(t)
	// favicon e simili non contano come tentativi
	for i := 0; i < 10; i++ {
		if r, _ := p.get(t, "/favicon.ico"); r.StatusCode != 404 {
			t.Fatalf("favicon: %d", r.StatusCode)
		}
	}
	if r, _ := p.get(t, "/?k="+p.chiave); r.StatusCode != 200 {
		t.Fatal("la favicon non deve bloccare")
	}
	for i := 0; i < 5; i++ {
		p.get(t, "/?k=no")
	}
	// 3.3.2: chi ha la chiave giusta (telefono già collegato) resta dentro; gli altri aspettano
	if r, _ := p.get(t, "/?k="+p.chiave); r.StatusCode != http.StatusOK {
		t.Fatalf("dopo 5 sbagli la chiave giusta deve restare dentro: %d", r.StatusCode)
	}
	if r, _ := p.get(t, "/?k="+NuovaChiave()); r.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("dopo 5 sbagli una chiave sbagliata aspetta: %d", r.StatusCode)
	}
}

func TestStatoAzioniTocchi(t *testing.T) {
	p := nuovoProva(t)
	k := "?k=" + p.chiave
	r, b := p.get(t, "/api/stato"+k)
	var st map[string]interface{}
	if r.StatusCode != 200 || json.Unmarshal(b, &st) != nil || st["cpu"] != 12.5 || st["schermo"] == nil {
		t.Fatalf("stato: %d %s", r.StatusCode, b)
	}
	if r, out := p.post(t, "/api/azione"+k, map[string]string{"nome": "boost"}); r.StatusCode != 200 || out["r"] != "ok" {
		t.Fatalf("boost: %d %v", r.StatusCode, out)
	}
	if r, _ := p.post(t, "/api/azione"+k, map[string]string{"nome": "formatta"}); r.StatusCode != 400 {
		t.Fatalf("azione sconosciuta: %d", r.StatusCode)
	}
	if r, _ := p.post(t, "/api/azione"+k, map[string]string{"nome": "spegni"}); r.StatusCode != 400 {
		t.Fatalf("spegni senza conferma: %d", r.StatusCode)
	}
	if r, _ := p.post(t, "/api/azione"+k, map[string]string{"nome": "spegni", "arg": "conferma"}); r.StatusCode != 200 {
		t.Fatalf("spegni con conferma: %d", r.StatusCode)
	}
	if r, _ := p.get(t, "/api/azione"+k); r.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET su azione: %d", r.StatusCode)
	}
	if r, _ := p.post(t, "/api/tocco"+k, Tocco{Tipo: "clic", X: .25, Y: .75}); r.StatusCode != 200 {
		t.Fatalf("tocco: %d", r.StatusCode)
	}
	if r, _ := p.post(t, "/api/tocco"+k, Tocco{Tipo: "clic", X: 3}); r.StatusCode != 400 {
		t.Fatalf("tocco fuori: %d", r.StatusCode)
	}
	if r, _ := p.post(t, "/api/tocco", Tocco{Tipo: "clic", X: .5, Y: .5}); r.StatusCode != 403 {
		t.Fatalf("tocco senza chiave: %d", r.StatusCode)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if strings.Join(p.azioni, ",") != "boost,spegni" || len(p.tocchi) != 1 || p.tocchi[0].X != .25 {
		t.Fatalf("azioni %v tocchi %v", p.azioni, p.tocchi)
	}
	if p.collegati.Load() != 1 {
		t.Fatalf("avviso di collegamento: %d volte", p.collegati.Load())
	}
	if d := p.s.Dispositivi(); len(d) != 1 || d[0].IP != "127.0.0.1" {
		t.Fatalf("dispositivi: %+v", d)
	}
}

func TestSchermoDalVivo(t *testing.T) {
	p := nuovoProva(t)
	k := "?k=" + p.chiave
	r, b := p.get(t, "/schermo.jpg"+k)
	if r.StatusCode != 200 || r.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("fotogramma: %d", r.StatusCode)
	}
	img, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil || img.Bounds().Dx() != 64 || img.Bounds().Dy() != 36 {
		t.Fatalf("JPEG: %v %v", err, img)
	}
	seq := r.Header.Get("X-Seq")
	// il successivo arriva quando la cattura dà un'immagine nuova
	r, _ = p.get(t, "/schermo.jpg"+k+"&dopo="+seq)
	if r.StatusCode != 200 || r.Header.Get("X-Seq") == seq {
		t.Fatalf("fotogramma nuovo: %d seq %s", r.StatusCode, r.Header.Get("X-Seq"))
	}
	if d := p.s.Dispositivi(); len(d) != 1 || !d[0].Guarda {
		t.Fatalf("dovrebbe risultare che guarda: %+v", d)
	}
	// nessuno guarda più: la cattura si ferma da sola
	time.Sleep(guardaPer + 300*time.Millisecond)
	n := p.catture.Load()
	time.Sleep(300 * time.Millisecond)
	if p.catture.Load() != n {
		t.Fatal("la cattura continua anche se nessuno guarda")
	}
}

func TestMJPEG(t *testing.T) {
	p := nuovoProva(t)
	r, err := http.Get(p.ts.URL + "/schermo.mjpg?k=" + p.chiave)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/x-mixed-replace") {
		t.Fatalf("tipo %q", r.Header.Get("Content-Type"))
	}
	buf := make([]byte, 64)
	if _, err := io.ReadFull(r.Body, buf); err != nil || !bytes.HasPrefix(buf, []byte("--"+confineMJPEG)) {
		t.Fatalf("inizio flusso %q %v", buf, err)
	}
}

func TestStaccaECambiaChiave(t *testing.T) {
	p := nuovoProva(t)
	k := "?k=" + p.chiave
	p.get(t, "/api/stato"+k)
	// una richiesta dello schermo in attesa si chiude subito con Stacca
	fatto := make(chan int, 1)
	go func() {
		r, err := http.Get(p.ts.URL + "/schermo.jpg" + k + "&dopo=999999")
		if err != nil {
			fatto <- -1
			return
		}
		r.Body.Close()
		fatto <- r.StatusCode
	}()
	time.Sleep(200 * time.Millisecond)
	if !p.s.Stacca(p.id, "") {
		t.Fatal("Stacca")
	}
	select {
	case <-fatto:
	case <-time.After(1200 * time.Millisecond):
		t.Fatal("Stacca non ha chiuso la richiesta aperta")
	}
	if r, _ := p.get(t, "/api/stato"+k); r.StatusCode != 403 {
		t.Fatalf("staccato ma ancora dentro: %d", r.StatusCode)
	}
	nuova := NuovaChiave()
	p.s.CambiaChiave(nuova)
	if r, _ := p.get(t, "/api/stato"+k); r.StatusCode != 403 {
		t.Fatal("la chiave vecchia funziona ancora")
	}
	// la chiave del QR nuova serve solo a collegarsi: dà una chiave nuova del dispositivo
	if r, _ := p.get(t, "/api/stato?k="+nuova); r.StatusCode != 403 {
		t.Fatal("la chiave del QR non vale come chiave del dispositivo")
	}
	p.qr = nuova
	k2, _ := p.collega(t)
	if r, _ := p.get(t, "/api/stato?k="+k2); r.StatusCode != 200 {
		t.Fatal("col codice QR nuovo si rientra")
	}
}

func TestAvviaSoloReteDiCasa(t *testing.T) {
	s := Nuovo(Ospite{}, NuovaChiave())
	for _, ip := range []string{"0.0.0.0", "127.0.0.1", "8.8.8.8"} {
		if err := s.Avvia(net.ParseIP(ip), []int{0}); err == nil {
			s.Ferma()
			t.Fatalf("acceso su %s", ip)
		}
	}
	if s.URL() != "" {
		t.Fatal("URL con il server spento")
	}
	// se il PC di prova ha un indirizzo privato, provo davvero
	ip := ScegliIP(Candidati(), IPDiUscita())
	if ip == nil {
		t.Skip("nessuna rete privata su questo PC")
	}
	if err := s.Avvia(ip, []int{0}); err != nil {
		t.Skipf("non posso ascoltare su %v: %v", ip, err)
	}
	defer s.Ferma()
	if !strings.HasPrefix(s.URL(), "http://"+ip.String()+":") || !strings.Contains(s.URL(), "/?k=") {
		t.Fatalf("URL %q", s.URL())
	}
}

func TestPagina(t *testing.T) {
	html := []byte(`<html lang="it"><script>` + SegnoTesti + `T('Ciao'); T('L\'isola'); T('Ciao'); x.T('no')</script>`)
	if got := TestiDaTradurre(html); strings.Join(got, "|") != "Ciao|L'isola" {
		t.Fatalf("testi %q", got)
	}
	out := string(PreparaPagina(html, "en", map[string]string{"Ciao": "Hi </script>", "L'isola": "The island", "Altro": "x"}))
	if !strings.Contains(out, `lang="en"`) || !strings.Contains(out, "\"Ciao\":\"Hi \\u003c/script\\u003e\"") || strings.Contains(out, "Hi </script>") || strings.Contains(out, "Altro") {
		t.Fatalf("pagina %s", out)
	}
	if out := string(PreparaPagina(html, "it", nil)); !strings.Contains(out, `window.__T__={}`) || !strings.Contains(out, `lang="it"`) {
		t.Fatalf("italiano %s", out)
	}
}

// 3.3.2: il nome del dispositivo dal browser.
func TestNomeDa(t *testing.T) {
	casi := map[string]string{
		"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148":         "iPhone",
		"Mozilla/5.0 (iPad; CPU OS 17_0 like Mac OS X) AppleWebKit/605.1.15":                                "Tablet",
		"Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 Chrome/120.0 Mobile Safari/537.36":     "Telefono Android",
		"Mozilla/5.0 (Linux; Android 13; SM-X200) AppleWebKit/537.36 Chrome/120.0 Safari/537.36":            "Tablet",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/120.0 Safari/537.36":           "PC",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 Version/17.0 Safari/605.1.15": "PC",
		"": "Telefono",
	}
	for ua, n := range casi {
		if g := nomeDa(ua); g != n {
			t.Errorf("%q: %q, voglio %q", ua, g, n)
		}
	}
}

// 3.3.2: touchpad e scorciatoie del telefono: solo POST, solo con la chiave, solo l'elenco chiuso.
func TestTouchpadEScorciatoie(t *testing.T) {
	p := nuovoProva(t)
	k := "?k=" + p.chiave
	for _, x := range []map[string]interface{}{
		{"t": "rel", "dx": 15, "dy": -4},
		{"t": "clic", "qui": true},
		{"t": "rotella", "qui": true, "d": -2},
		{"t": "tasto", "k": "alttab"},
		{"t": "tasto", "k": "copia"},
	} {
		if r, out := p.post(t, "/api/tocco"+k, x); r.StatusCode != 200 || out["r"] != "ok" {
			t.Fatalf("%v: %d %v", x, r.StatusCode, out)
		}
	}
	for _, x := range []map[string]interface{}{
		{"t": "rel", "dx": 5000, "dy": 0},
		{"t": "rel"},
		{"t": "tasto", "k": "altf4"},
		{"t": "tasto", "k": "win+r"},
	} {
		if r, _ := p.post(t, "/api/tocco"+k, x); r.StatusCode != 400 {
			t.Fatalf("%v accettato: %d", x, r.StatusCode)
		}
	}
	if r, _ := p.post(t, "/api/tocco", map[string]interface{}{"t": "rel", "dx": 3}); r.StatusCode != 403 {
		t.Fatalf("rel senza chiave: %d", r.StatusCode)
	}
	if r, _ := p.get(t, "/api/tocco"+k); r.StatusCode == 200 {
		t.Fatalf("GET su tocco: %d", r.StatusCode)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.tocchi) != 5 || p.tocchi[0].DX != 15 || p.tocchi[0].DY != -4 || !p.tocchi[1].Qui || p.tocchi[3].Tasto != "alttab" {
		t.Fatalf("tocchi %+v", p.tocchi)
	}
}
