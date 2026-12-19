package telecomando

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func codiceProva() (*CodiceBreve, *time.Time) {
	ora := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	c := NuovoCodiceBreve()
	c.ora = func() time.Time { return ora }
	c.Attiva(true) // la pagina Telecomando di Tasso si vede
	return c, &ora
}

func TestCodiceBreveForma(t *testing.T) {
	visti := map[string]bool{}
	for i := 0; i < 200; i++ {
		s := seiCifre()
		if len(s) != 6 || strings.Trim(s, "0123456789") != "" {
			t.Fatalf("codice %q", s)
		}
		visti[s] = true
	}
	if len(visti) < 190 {
		t.Fatalf("codici poco casuali: %d diversi su 200", len(visti))
	}
}

func TestCodiceBreveUsoSingolo(t *testing.T) {
	c, _ := codiceProva()
	k, _ := c.Attuale()
	if !c.Prova(k[:3] + " " + k[3:]) {
		t.Fatal("il codice giusto (con lo spazio) deve entrare")
	}
	if c.Prova(k) {
		t.Fatal("il codice si usa una volta sola")
	}
	if k2, _ := c.Attuale(); k2 == "" {
		t.Fatal("dopo l'uso ne nasce uno nuovo")
	}
}

func TestCodiceBreveScadenza(t *testing.T) {
	c, ora := codiceProva()
	k, scade := c.Attuale()
	if scade.Sub(*ora) != 5*time.Minute {
		t.Fatalf("durata %v", scade.Sub(*ora))
	}
	if k2, _ := c.Attuale(); k2 != k {
		t.Fatal("prima della scadenza il codice resta lo stesso")
	}
	*ora = ora.Add(5*time.Minute + time.Second)
	c.Attiva(true) // la pagina si vede ancora (lo ripete ogni pochi secondi)
	if c.Prova(k) {
		t.Fatal("codice scaduto accettato")
	}
	k3, s3 := c.Attuale()
	if !s3.After(scade) || k3 == "" {
		t.Fatal("dopo la scadenza deve nascere un codice nuovo")
	}
}

func TestCodiceBreveTentativi(t *testing.T) {
	c, _ := codiceProva()
	k, _ := c.Attuale()
	sbagliato := "000000"
	if k == sbagliato {
		sbagliato = "111111"
	}
	for _, s := range []string{"", "12345", "1234567", "abcdef"} {
		if c.Prova(s) {
			t.Fatalf("%q accettato", s)
		}
	}
	// 4 sbagli finora: il quinto lo brucia
	if c.Prova(sbagliato) {
		t.Fatal("sbagliato accettato")
	}
	if c.Prova(k) {
		t.Fatal("dopo 5 sbagli il codice è bruciato")
	}
	if k2, _ := c.Attuale(); k2 == "" {
		t.Fatal("ne nasce uno nuovo")
	}
}

func TestCodiceDalTelefono(t *testing.T) {
	p := nuovoProva(t)
	p.s.mu.Lock()
	p.s.indirizzo = "127.0.0.1:1" // Codice() vale solo a telecomando acceso
	p.s.mu.Unlock()
	p.s.CodiceVisibile(true)
	cod, resta := p.s.Codice()
	if len(cod) != 6 || resta < 290 || resta > 300 {
		t.Fatalf("codice %q resta %d", cod, resta)
	}
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar}
	r, err := cl.Post(p.ts.URL+"/api/codice", "application/json", strings.NewReader(`{"c":"`+cod+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]string
	_ = jsonDecode(r, &out)
	if r.StatusCode != 200 || !ChiaveValida(out["k"]) || out["k"] == p.qr || out["k"] == p.chiave {
		t.Fatalf("codice giusto: %d %v (deve dare una chiave nuova del dispositivo)", r.StatusCode, out)
	}
	ck := r.Header.Get("Set-Cookie")
	if !strings.Contains(ck, "HttpOnly") || !strings.Contains(ck, "SameSite=Lax") {
		t.Fatalf("cookie %q", ck)
	}
	// col cookie il telefono è collegato anche senza ?k=
	r, err = cl.Get(p.ts.URL + "/api/stato")
	if err != nil || r.StatusCode != 200 {
		t.Fatalf("stato col cookie: %v %v", err, r)
	}
	r.Body.Close()
	// uso singolo
	r, _ = cl.Post(p.ts.URL+"/api/codice", "application/json", strings.NewReader(`{"c":"`+cod+`"}`))
	r.Body.Close()
	if r.StatusCode != 403 {
		t.Fatalf("secondo uso: %d", r.StatusCode)
	}
	// chiave nuova: il cookie vecchio non vale più, e il codice nuovo sì
	p.s.CambiaChiave(NuovaChiave())
	r, _ = cl.Get(p.ts.URL + "/api/stato")
	r.Body.Close()
	if r.StatusCode != 403 {
		t.Fatalf("cookie vecchio: %d", r.StatusCode)
	}
}

func TestCodiceTentativiLimitati(t *testing.T) {
	p := nuovoProva(t)
	p.s.mu.Lock()
	p.s.indirizzo = "127.0.0.1:1"
	p.s.mu.Unlock()
	p.s.CodiceVisibile(true)
	cod, _ := p.s.Codice()
	sb := "000000"
	if cod == sb {
		sb = "111111"
	}
	for i := 0; i < 5; i++ {
		if r, _ := p.post(t, "/api/codice", map[string]string{"c": sb}); r.StatusCode != 403 {
			t.Fatalf("sbaglio %d: %d", i, r.StatusCode)
		}
	}
	// 5 sbagli: l'indirizzo non prova più codici (nemmeno quello giusto)...
	if r, _ := p.post(t, "/api/codice", map[string]string{"c": cod}); r.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("dopo 5 sbagli: %d", r.StatusCode)
	}
	// ...ma un telefono già collegato con la chiave resta dentro (3.3.2)
	if r, _ := p.get(t, "/api/stato?k="+p.chiave); r.StatusCode != http.StatusOK {
		t.Fatalf("dopo 5 sbagli la chiave giusta deve restare dentro: %d", r.StatusCode)
	}
	// e il codice è bruciato: ne nasce uno nuovo
	if c2, _ := p.s.Codice(); c2 == cod {
		t.Fatal("il codice doveva cambiare dopo 5 sbagli")
	}
}

func TestPaginaSenzaChiave(t *testing.T) {
	p := &prova{chiave: NuovaChiave()}
	p.s = Nuovo(Ospite{Pagina: func() []byte { return []byte("<script>" + SegnoStato + "</script>") }, Icona: []byte{0x89, 'P', 'N', 'G'}}, p.chiave)
	p.ts = httptestServer(p.s)
	t.Cleanup(p.ts.Close)
	r, b := p.get(t, "/")
	if r.StatusCode != 200 || !strings.Contains(string(b), "__SENZA_CHIAVE__=1") {
		t.Fatalf("pagina del codice: %d %s", r.StatusCode, b)
	}
	r, b = p.get(t, "/?k=vecchia")
	if r.StatusCode != 403 || !strings.Contains(string(b), "__SENZA_CHIAVE__=2") {
		t.Fatalf("chiave vecchia: %d %s", r.StatusCode, b)
	}
	r, b = p.get(t, "/?k="+p.chiave)
	if r.StatusCode != 200 || strings.Contains(string(b), "__SENZA_CHIAVE__") || !strings.Contains(r.Header.Get("Set-Cookie"), cookieNome+"=") {
		t.Fatalf("con la chiave: %d %s %q", r.StatusCode, b, r.Header.Get("Set-Cookie"))
	}
	// 3.3.3 (C3B-N8): manifest e icona solo col cookie valido (quello appena avuto col QR)
	kDisp := ""
	for _, c := range r.Cookies() {
		if c.Name == cookieNome {
			kDisp = c.Value
		}
	}
	if r, _ := p.get(t, "/manifest.webmanifest"); r.StatusCode != 404 {
		t.Fatalf("manifest senza cookie: %d", r.StatusCode)
	}
	if r, _ := p.get(t, "/icona.png"); r.StatusCode != 404 {
		t.Fatalf("icona senza cookie: %d", r.StatusCode)
	}
	conCookie := func(u string) (*http.Response, []byte) {
		rq, _ := http.NewRequest("GET", p.ts.URL+u, nil)
		rq.AddCookie(&http.Cookie{Name: cookieNome, Value: kDisp})
		r, err := http.DefaultClient.Do(rq)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		return r, b
	}
	r, b = conCookie("/manifest.webmanifest")
	if r.StatusCode != 200 || !strings.Contains(string(b), `"display":"standalone"`) || !strings.Contains(string(b), "Tasso Telecomando") {
		t.Fatalf("manifest: %d %s", r.StatusCode, b)
	}
	if r, _ := conCookie("/icona.png"); r.StatusCode != 200 || r.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("icona: %d", r.StatusCode)
	}
	if !strings.Contains(r.Header.Get("Content-Security-Policy"), "manifest-src 'self'") {
		t.Fatal("CSP senza manifest-src")
	}
}

func jsonDecode(r *http.Response, v interface{}) error {
	defer r.Body.Close()
	return json.NewDecoder(r.Body).Decode(v)
}

func httptestServer(h http.Handler) *httptest.Server { return httptest.NewServer(h) }

// 3.3.2 (controllo): Host diverso da ip:porta (DNS rebinding) e POST da un'altra origine: rifiutati.
func TestHostEOrigine(t *testing.T) {
	p := nuovoProva(t)
	p.s.mu.Lock()
	p.s.host = "192.168.1.10:47474"
	p.s.mu.Unlock()
	prova := func(metodo, host, origin string) int {
		req := httptest.NewRequest(metodo, "http://"+host+"/api/stato?k="+p.chiave, strings.NewReader(`{"c":"000000"}`))
		req.RemoteAddr = "192.168.1.20:5555"
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		rr := httptest.NewRecorder()
		p.s.ServeHTTP(rr, req)
		return rr.Code
	}
	if c := prova("GET", "192.168.1.10:47474", ""); c != 200 {
		t.Fatalf("host giusto: %d", c)
	}
	if c := prova("GET", "cattivo.example:47474", ""); c != 403 {
		t.Fatalf("host sbagliato: %d", c)
	}
	req := httptest.NewRequest("POST", "http://192.168.1.10:47474/api/codice", strings.NewReader(`{"c":"000000"}`))
	req.RemoteAddr = "192.168.1.20:5555"
	req.Header.Set("Origin", "http://cattivo.example")
	rr := httptest.NewRecorder()
	p.s.ServeHTTP(rr, req)
	if rr.Code != 403 || strings.Contains(rr.Body.String(), `"codice"`) {
		t.Fatalf("POST da altra origine: %d %s", rr.Code, rr.Body.String())
	}
	if p.s.lim.TroppiTutti() || p.s.lim.Bloccato("192.168.1.20") {
		t.Fatal("rifiutata prima di contare")
	}
}

// 3.3.2 (controllo): il codice vale solo mentre la pagina Telecomando di Tasso si vede.
func TestCodiceSoloConPaginaVisibile(t *testing.T) {
	c, ora := codiceProva()
	k, _ := c.Attuale()
	c.Attiva(false)
	if k2, _ := c.Attuale(); k2 != "" {
		t.Fatal("pagina nascosta: nessun codice")
	}
	if e := c.Esito(k); e != CodiceSpento {
		t.Fatalf("pagina nascosta: %q", e)
	}
	c.Attiva(true)
	k, _ = c.Attuale()
	*ora = ora.Add(61 * time.Second) // la pagina non lo ripete più (Tasso chiuso, pagina ferma)
	if e := c.Esito(k); e != CodiceSpento {
		t.Fatalf("conferma scaduta: %q", e)
	}
	c.Attiva(true)
	if !c.Prova(k) {
		t.Fatal("pagina di nuovo visibile: il codice (non scaduto) vale")
	}
}

// 3.3.2 (controllo): 3 codici bruciati = 15 minuti senza codici. B-07: per tutti solo se gli sbagli
// vengono da almeno 3 indirizzi diversi (qui uno per codice bruciato).
func TestCodiceSospesoDopoTreBruciati(t *testing.T) {
	c, ora := codiceProva()
	n := 0
	brucia := func() {
		n++
		ip := fmt.Sprintf("10.0.0.%d", n)
		k, _ := c.Attuale()
		if k == "" {
			t.Fatal("manca il codice")
		}
		s := "000000"
		if k == s {
			s = "111111"
		}
		for i := 0; i < 5; i++ {
			c.EsitoDa(ip, s)
		}
	}
	brucia()
	brucia()
	if ok, _ := c.Sospeso(); ok {
		t.Fatal("2 bruciati: non ancora sospeso")
	}
	brucia()
	if ok, _ := c.Sospeso(); !ok {
		t.Fatal("3 bruciati: sospeso")
	}
	if k, _ := c.Attuale(); k != "" {
		t.Fatal("sospeso: nessun codice da mostrare")
	}
	if e := c.Esito("123456"); e != CodiceSospeso {
		t.Fatalf("sospeso: %q", e)
	}
	*ora = ora.Add(15*time.Minute + time.Second)
	c.Attiva(true)
	if ok, _ := c.Sospeso(); ok {
		t.Fatal("dopo 15 minuti la sospensione finisce")
	}
	if k, _ := c.Attuale(); k == "" || !c.Prova(k) {
		t.Fatal("dopo la sospensione il codice torna")
	}
}

// Server: pagina nascosta -> "spento" senza contare; sospeso -> 429 "sospeso"; la chiave (QR) vale sempre.
func TestServerCodiceSpentoESospeso(t *testing.T) {
	p := nuovoProva(t)
	p.s.mu.Lock()
	p.s.indirizzo = "127.0.0.1:1"
	p.s.mu.Unlock()
	if c, _ := p.s.Codice(); c != "" {
		t.Fatal("pagina di Tasso mai vista: nessun codice")
	}
	for i := 0; i < 6; i++ {
		if r, out := p.post(t, "/api/codice", map[string]string{"c": "123456"}); r.StatusCode != 403 || out["r"] != "spento" {
			t.Fatalf("spento: %d %v", r.StatusCode, out)
		}
	}
	if p.s.lim.Bloccato("127.0.0.1") {
		t.Fatal("spento non conta come sbaglio")
	}
	p.s.cod.mu.Lock()
	p.s.cod.sospesoFino = time.Now().Add(time.Minute)
	p.s.cod.mu.Unlock()
	p.s.CodiceVisibile(true)
	if r, out := p.post(t, "/api/codice", map[string]string{"c": "123456"}); r.StatusCode != http.StatusTooManyRequests || out["r"] != "sospeso" {
		t.Fatalf("sospeso: %d %v", r.StatusCode, out)
	}
	if p.s.CodiceSospeso() <= 0 {
		t.Fatal("CodiceSospeso")
	}
	if r, _ := p.get(t, "/api/stato?k="+p.chiave); r.StatusCode != 200 {
		t.Fatalf("il QR resta valido: %d", r.StatusCode)
	}
}

// 3.3.2 (Sergio col Samsung: "non buttarmi fuori a ogni cambio di codice"): collegato una volta col
// codice a 6 cifre, il telefono usa solo la chiave lunga (cookie e ?k=). Il codice che cambia ogni
// 5 minuti, la pagina Telecomando di Tasso chiusa, i codici sospesi dopo troppi errori e una chiave
// vecchia rimasta nell'indirizzo non lo scollegano. Solo "Scollega tutti" e "Stacca" lo fanno.
func TestRestaCollegatoDopoIlCodice(t *testing.T) {
	p := nuovoProva(t)
	ora := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	p.s.cod.mu.Lock()
	p.s.cod.ora = func() time.Time { return ora }
	p.s.cod.mu.Unlock()
	avanti := func(d time.Duration) { p.s.cod.mu.Lock(); ora = ora.Add(d); p.s.cod.mu.Unlock() }
	p.s.mu.Lock()
	p.s.indirizzo = "127.0.0.1:1"
	p.s.mu.Unlock()
	p.s.CodiceVisibile(true)
	cod, _ := p.s.Codice()

	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar}
	r, err := cl.Post(p.ts.URL+"/api/codice", "application/json", strings.NewReader(`{"c":"`+cod+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]string
	_ = jsonDecode(r, &out)
	if r.StatusCode != 200 || !ChiaveValida(out["k"]) || out["k"] == p.qr {
		t.Fatalf("collegamento col codice: %d %v", r.StatusCode, out)
	}
	k := out["k"]
	tutte := func(quando string) {
		t.Helper()
		for _, u := range []string{"/", "/api/stato", "/api/stato?k=" + k, "/schermo.jpg?dopo=0"} {
			r, err := cl.Get(p.ts.URL + u)
			if err != nil {
				t.Fatal(err)
			}
			r.Body.Close()
			if r.StatusCode != 200 {
				t.Fatalf("%s: %s risponde %d, atteso 200", quando, u, r.StatusCode)
			}
		}
		for _, u := range []string{"/api/tocco", "/api/tocco?k=" + k} {
			r, err := cl.Post(p.ts.URL+u, "application/json", strings.NewReader(`{"t":"clic","x":0.5,"y":0.5}`))
			if err != nil {
				t.Fatal(err)
			}
			r.Body.Close()
			if r.StatusCode != 200 {
				t.Fatalf("%s: POST %s risponde %d, atteso 200", quando, u, r.StatusCode)
			}
		}
	}
	tutte("subito dopo il codice")

	// il codice si rinnova (5 minuti) più volte
	for i := 0; i < 3; i++ {
		avanti(5*time.Minute + time.Second)
		p.s.CodiceVisibile(true)
		if c2, _ := p.s.Codice(); c2 == "" || c2 == cod && i == 0 {
			t.Fatalf("il codice doveva rinnovarsi: %q", c2)
		}
		tutte("dopo il rinnovo del codice")
	}
	// la pagina Telecomando di Tasso si chiude: nessun codice, ma il telefono resta
	p.s.CodiceVisibile(false)
	if c, _ := p.s.Codice(); c != "" {
		t.Fatalf("pagina chiusa ma codice %q", c)
	}
	tutte("con la pagina Telecomando chiusa")

	// troppi codici sbagliati da un altro telefono: codici sospesi, chi è collegato resta
	p.s.CodiceVisibile(true)
	for b := 0; b < 3; b++ {
		c, _ := p.s.Codice() // un codice nuovo da bruciare
		sb := "000000"
		if c == sb {
			sb = "111111"
		}
		for i := 0; i < 5; i++ {
			p.s.cod.EsitoDa(fmt.Sprintf("10.0.0.%d", b+1), sb) // B-07: tre indirizzi diversi
		}
	}
	if ok, _ := p.s.cod.Sospeso(); !ok {
		t.Fatal("i codici dovevano essere sospesi")
	}
	tutte("con i codici sospesi")

	// errori dallo stesso indirizzo (codici sbagliati scritti di nuovo): l'indirizzo è bloccato per i
	// tentativi, ma il telefono con la chiave resta collegato
	for i := 0; i < 5; i++ {
		r, _ := http.Post(p.ts.URL+"/api/codice", "application/json", strings.NewReader(`{"c":"999999"}`))
		r.Body.Close()
	}
	for i := 0; i < 5; i++ { // (con i codici sospesi i codici non contano: contano le chiavi sbagliate)
		r, _ := http.Get(p.ts.URL + "/api/stato?k=" + NuovaChiave())
		r.Body.Close()
	}
	if !p.s.lim.Bloccato("127.0.0.1") {
		t.Fatal("l'indirizzo doveva essere bloccato per i tentativi")
	}
	tutte("con l'indirizzo bloccato per i tentativi")

	// una chiave vecchia nell'indirizzo (segnalibro, memoria del telefono) col cookie buono: dentro
	r, _ = cl.Get(p.ts.URL + "/api/stato?k=" + NuovaChiave())
	r.Body.Close()
	if r.StatusCode != 200 {
		t.Fatalf("chiave vecchia nell'indirizzo col cookie buono: %d", r.StatusCode)
	}
	// solo la chiave, senza cookie (cookie non salvato dal browser): dentro, e il cookie torna
	r, _ = http.Get(p.ts.URL + "/api/stato?k=" + k)
	r.Body.Close()
	if r.StatusCode != 200 || !strings.Contains(r.Header.Get("Set-Cookie"), cookieNome+"=") {
		t.Fatalf("solo con la chiave: %d %q", r.StatusCode, r.Header.Get("Set-Cookie"))
	}

	// "Scollega tutti": adesso sì, fuori, col segno che la pagina del telefono riconosce
	p.s.CambiaChiave(NuovaChiave())
	r, _ = cl.Get(p.ts.URL + "/api/stato")
	r.Body.Close()
	if r.StatusCode != 403 || r.Header.Get("X-Tasso") != "chiave" {
		t.Fatalf("dopo Scollega tutti: %d %q", r.StatusCode, r.Header.Get("X-Tasso"))
	}
}

// 3.3.2: "Stacca" scollega il telefono anche se ha la chiave, col segno "staccato".
func TestStaccaSegno(t *testing.T) {
	p := nuovoProva(t)
	p.s.Stacca(p.id, "")
	r, _ := p.get(t, "/api/stato?k="+p.chiave)
	if r.StatusCode != 403 || r.Header.Get("X-Tasso") != "staccato" {
		t.Fatalf("staccato: %d %q", r.StatusCode, r.Header.Get("X-Tasso"))
	}
}
