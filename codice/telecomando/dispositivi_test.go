package telecomando

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// 3.3.2: ogni telefono che si collega col QR riceve una chiave sua, diversa da quella del QR e da
// quella degli altri; la pagina la riceve (window.__K__) e la chiave del QR non vale come chiave
// del dispositivo, né prima né dopo lo scambio.
func TestChiaviPerDispositivo(t *testing.T) {
	p := nuovoProva(t)
	k2, id2 := p.collega(t)
	if k2 == p.chiave || id2 == p.id || k2 == p.qr {
		t.Fatal("due collegamenti col QR devono dare due chiavi diverse")
	}
	if d := p.s.Dispositivi(); len(d) != 2 {
		t.Fatalf("dispositivi: %+v", d)
	}
	for _, k := range []string{p.chiave, k2} {
		if r, _ := p.get(t, "/api/stato?k="+k); r.StatusCode != 200 {
			t.Fatalf("chiave del dispositivo: %d", r.StatusCode)
		}
	}
	// la chiave del QR: niente stato, pulsanti, schermo o tocchi (e non conta come sbaglio)
	for _, u := range []string{"/api/stato", "/schermo.jpg", "/api/media"} {
		if r, _ := p.get(t, u+"?k="+p.qr); r.StatusCode != 403 || r.Header.Get("X-Tasso") != "chiave" {
			t.Fatalf("%s con la chiave del QR: %d %q", u, r.StatusCode, r.Header.Get("X-Tasso"))
		}
	}
	if r, _ := p.post(t, "/api/azione?k="+p.qr, map[string]string{"nome": "boost"}); r.StatusCode != 403 {
		t.Fatalf("azione con la chiave del QR: %d", r.StatusCode)
	}
	if r, _ := p.post(t, "/api/tocco?k="+p.qr, Tocco{Tipo: "clic", X: .5, Y: .5}); r.StatusCode != 403 {
		t.Fatalf("tocco con la chiave del QR: %d", r.StatusCode)
	}
	if p.s.lim.Bloccato("127.0.0.1") {
		t.Fatal("la chiave del QR non è un tentativo sbagliato")
	}
	// nemmeno nel cookie (vale solo per aprire "/" e avere la chiave del dispositivo)
	req, _ := http.NewRequest("GET", p.ts.URL+"/api/stato", nil)
	req.AddCookie(&http.Cookie{Name: cookieNome, Value: p.qr})
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != 403 {
		t.Fatalf("cookie con la chiave del QR: %d", r.StatusCode)
	}
	// la pagina riceve la chiave del dispositivo (mai quella del QR)
	p2 := &prova{qr: NuovaChiave()}
	p2.s = Nuovo(Ospite{Pagina: func() []byte { return []byte("<script>" + SegnoStato + "</script>") }}, p2.qr)
	p2.ts = httptestServer(p2.s)
	t.Cleanup(p2.ts.Close)
	r, b := p2.get(t, "/?k="+p2.qr)
	m := regexp.MustCompile(`window\.__K__="([A-Za-z0-9_-]{43})";`).FindSubmatch(b)
	if r.StatusCode != 200 || m == nil || string(m[1]) == p2.qr || strings.Contains(string(b), p2.qr) {
		t.Fatalf("pagina dopo lo scambio: %d %s", r.StatusCode, b)
	}
	if r, _ := p2.get(t, "/api/stato?k="+string(m[1])); r.StatusCode != 200 {
		t.Fatalf("la chiave della pagina vale: %d", r.StatusCode)
	}
	// riaperto col QR da un telefono già collegato (cookie buono): nessun dispositivo in più
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar}
	r, _ = cl.Get(p.ts.URL + "/?k=" + p.qr)
	r.Body.Close()
	n := len(p.s.Dispositivi())
	r, _ = cl.Get(p.ts.URL + "/?k=" + p.qr)
	r.Body.Close()
	if r.StatusCode != 200 || len(p.s.Dispositivi()) != n {
		t.Fatalf("QR riaperto con la chiave del dispositivo nel cookie: %d, %d -> %d dispositivi", r.StatusCode, n, len(p.s.Dispositivi()))
	}
}

// "Stacca" revoca solo la chiave di quel dispositivo, per sempre: anche da un altro indirizzo, anche
// col QR rimasto nel browser, e anche dopo il riavvio di Tasso (elenco salvato e ricaricato).
func TestStaccaRevocaPerSempre(t *testing.T) {
	p := nuovoProva(t)
	k2, _ := p.collega(t)
	// come nella finestra di Tasso: Stacca cambia anche la chiave del QR (B-02); p.qr resta il QR vecchio
	if !p.s.Stacca(p.id, NuovaChiave()) || p.s.Stacca(p.id, "") || p.s.Stacca("0000000000000000", "") {
		t.Fatal("Stacca: solo una volta e solo dispositivi veri")
	}
	if r, _ := p.get(t, "/api/stato?k="+p.chiave); r.StatusCode != 403 || r.Header.Get("X-Tasso") != "staccato" {
		t.Fatalf("staccato: %d %q", r.StatusCode, r.Header.Get("X-Tasso"))
	}
	if r, _ := p.get(t, "/api/stato?k="+k2); r.StatusCode != 200 {
		t.Fatalf("l'altro telefono resta collegato: %d", r.StatusCode)
	}
	// un altro indirizzo non cambia niente: la chiave è revocata, non l'indirizzo
	req, _ := http.NewRequest("GET", "http://x/api/stato?k="+p.chiave, nil)
	rr := registra(p.s, req, "192.168.1.77:4000")
	if rr.Code != 403 || rr.Header().Get("X-Tasso") != "staccato" {
		t.Fatalf("staccato da un altro indirizzo: %d", rr.Code)
	}
	// col QR VECCHIO rimasto nel browser (cookie revocato): non si ricollega da solo. (Col QR attuale
	// invece rientra: TestStaccatoRientraColQRAttuale.)
	req, _ = http.NewRequest("GET", p.ts.URL+"/?k="+p.qr, nil)
	req.AddCookie(&http.Cookie{Name: cookieNome, Value: p.chiave})
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != 403 || r.Header.Get("X-Tasso") != "staccato" {
		t.Fatalf("staccato che riapre il QR: %d", r.StatusCode)
	}
	// 3.3.2: col codice a 6 cifre giusto invece rientra (TestStaccatoRientraColQRAttuale)
	for _, d := range p.s.Dispositivi() {
		if d.ID == p.id {
			t.Fatal("il dispositivo staccato non si mostra più")
		}
	}
	// riavvio: un server nuovo con l'elenco salvato
	time.Sleep(50 * time.Millisecond) // salvataggi dell'ultimo accesso in sottofondo
	b := p.salvato()
	if len(b) == 0 || strings.Contains(string(b), p.chiave) || strings.Contains(string(b), k2) || strings.Contains(string(b), p.qr) {
		t.Fatalf("elenco salvato senza chiavi in chiaro: %s", b)
	}
	s2 := Nuovo(Ospite{}, p.qr)
	s2.CaricaElenco(b)
	req, _ = http.NewRequest("GET", "http://x/api/stato?k="+p.chiave, nil)
	if rr := registra(s2, req, "192.168.1.78:4000"); rr.Code != 403 || rr.Header().Get("X-Tasso") != "staccato" {
		t.Fatalf("dopo il riavvio lo staccato resta fuori: %d", rr.Code)
	}
	req, _ = http.NewRequest("GET", "http://x/api/stato?k="+k2, nil)
	if rr := registra(s2, req, "192.168.1.79:4000"); rr.Code != 200 {
		t.Fatalf("dopo il riavvio l'altro telefono resta collegato: %d", rr.Code)
	}
	if d := s2.Dispositivi(); len(d) != 1 || d[0].Nome == "" || d[0].Ultimo.IsZero() {
		t.Fatalf("elenco dopo il riavvio (nome e ultimo accesso): %+v", d)
	}
}

// "Scollega tutti": chiave del QR nuova e tutte le chiavi dei dispositivi revocate (anche dopo il
// riavvio); col QR nuovo si rientra, anche chi era stato staccato.
func TestScollegaTutti(t *testing.T) {
	p := nuovoProva(t)
	k2, _ := p.collega(t)
	p.s.Stacca(p.id, "")
	vecchioQR := p.qr
	p.s.CambiaChiave(NuovaChiave())
	for _, k := range []string{p.chiave, k2} {
		if r, _ := p.get(t, "/api/stato?k="+k); r.StatusCode != 403 {
			t.Fatalf("dopo Scollega tutti la chiave del dispositivo vale ancora: %d", r.StatusCode)
		}
	}
	if len(p.s.Dispositivi()) != 0 {
		t.Fatal("elenco non vuoto")
	}
	if r, _ := p.get(t, "/?k="+vecchioQR); r.StatusCode != 403 {
		t.Fatalf("il QR vecchio collega ancora: %d", r.StatusCode)
	}
	time.Sleep(50 * time.Millisecond)
	b := p.salvato()
	s2 := Nuovo(Ospite{}, NuovaChiave())
	s2.CaricaElenco(b)
	if len(s2.Dispositivi()) != 0 {
		t.Fatal("dopo il riavvio l'elenco deve restare vuoto")
	}
	p.s.lim.Azzera()
	p.s.mu.Lock()
	p.qr = p.s.chiave
	p.s.mu.Unlock()
	k3, _ := p.collega(t)
	if r, _ := p.get(t, "/api/stato?k="+k3); r.StatusCode != 200 {
		t.Fatalf("col QR nuovo si rientra: %d", r.StatusCode)
	}
}

// L'elenco non cresce per sempre e le voci rovinate si scartano. B-04: oltre MaxDispositivi il nuovo
// viene rifiutato e nessuno di quelli che ci sono viene tolto.
func TestElencoLimitiECaricamento(t *testing.T) {
	s := Nuovo(Ospite{}, NuovaChiave())
	s.mu.Lock()
	var primi []string
	for i := 0; i < MaxDispositivi+5; i++ {
		_, v := s.nuovoDispositivoLocked("Robot", "10.0.0.1")
		if i >= MaxDispositivi {
			if v != nil {
				t.Fatalf("dispositivo %d accettato oltre il limite", i+1)
			}
			continue
		}
		if v == nil {
			t.Fatalf("dispositivo %d rifiutato sotto il limite", i+1)
		}
		primi = append(primi, v.ID)
		if v.Nome != "Telefono" {
			t.Errorf("nome non ammesso: %q", v.Nome)
		}
		v.Ultimo = time.Now().Add(time.Duration(i) * time.Second)
	}
	n := len(s.perID)
	for _, id := range primi {
		if s.perID[id] == nil {
			t.Errorf("il dispositivo %s è stato buttato fuori", id)
		}
	}
	s.mu.Unlock()
	if n != MaxDispositivi || !s.Pieno() {
		t.Fatalf("dispositivi: %d, pieno %v", n, s.Pieno())
	}
	// staccato uno, c'è di nuovo posto
	if !s.Stacca(primi[0], "") || s.Pieno() {
		t.Fatal("dopo Stacca deve esserci posto")
	}
	// un elenco vecchio con più di 8 telefoni (prima il limite era 16): restano tutti
	s3 := Nuovo(Ospite{}, NuovaChiave())
	var voci []string
	for i := 0; i < 12; i++ {
		voci = append(voci, fmt.Sprintf(`{"id":"%016x","h":"%s","nome":"iPhone","da":"2026-12-10T10:00:00Z"}`, i+1, impronta(fmt.Sprint(i))))
	}
	s3.CaricaElenco([]byte(`{"v":1,"disp":[` + strings.Join(voci, ",") + `]}`))
	if d := s3.Dispositivi(); len(d) != 12 || !s3.Pieno() {
		t.Fatalf("elenco vecchio da 12: %d dispositivi, pieno %v", len(d), s3.Pieno())
	}
	s2 := Nuovo(Ospite{}, NuovaChiave())
	s2.CaricaElenco([]byte(`{"v":1,"disp":[{"id":"zz","h":"x"},{"id":"0123456789abcdef","h":"` + impronta("a") + `","nome":"<b>","da":"2026-12-10T10:00:00Z"},null]}`))
	if d := s2.Dispositivi(); len(d) != 1 || d[0].Nome != "Telefono" {
		t.Fatalf("caricamento: %+v", d)
	}
	s2.CaricaElenco([]byte(`rotto`))
	if !IDValido("0123456789abcdef") || IDValido("127.0.0.1") || IDValido("") {
		t.Fatal("IDValido")
	}
}

// ---------------------------------------------------------------- modalità TV

func TestAzioniTVEApri(t *testing.T) {
	p := nuovoProva(t)
	k := "?k=" + p.chiave
	for n := range AzioniTV {
		if r, out := p.post(t, "/api/azione"+k, map[string]string{"nome": n}); r.StatusCode != 200 || out["r"] != "ok" {
			t.Fatalf("%s: %d %v", n, r.StatusCode, out)
		}
		if r, _ := p.post(t, "/api/azione"+k, map[string]string{"nome": n, "arg": "x"}); r.StatusCode != 400 {
			t.Fatalf("%s con argomento: %d", n, r.StatusCode)
		}
	}
	for _, s := range Servizi {
		if r, _ := p.post(t, "/api/azione"+k, map[string]string{"nome": "apri", "arg": s.ID}); r.StatusCode != 200 {
			t.Fatalf("apri %s: %d", s.ID, r.StatusCode)
		}
	}
	for _, no := range []string{"", "https://www.netflix.com/", "https://cattivo.example/", "NETFLIX", "netflix ", "file:///C:/Windows/System32/cmd.exe",
		`shell:AppsFolder\4DF9E0F8.Netflix_mcm4njqhnhss8!Netflix.App`, "spotify:", "javascript:alert(1)", "../netflix", strings.Repeat("a", 80)} {
		if r, _ := p.post(t, "/api/azione"+k, map[string]string{"nome": "apri", "arg": no}); r.StatusCode != 400 {
			t.Fatalf("apri %q: %d, atteso 400", no, r.StatusCode)
		}
	}
	if r, _ := p.get(t, "/api/azione"+k+"&nome=apri&arg=netflix"); r.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET su azione: %d", r.StatusCode)
	}
	if r, _ := p.post(t, "/api/azione", map[string]string{"nome": "tvPlay"}); r.StatusCode != 403 {
		t.Fatalf("TV senza chiave: %d", r.StatusCode)
	}
	if r, _ := p.post(t, "/api/media"+k, map[string]string{}); r.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST su media: %d", r.StatusCode)
	}
	if r, _ := p.get(t, "/api/media"+k); r.StatusCode != 200 {
		t.Fatalf("media: %d", r.StatusCode)
	}
}

func TestServiziFissi(t *testing.T) {
	visti := map[string]bool{}
	reFam := regexp.MustCompile(`^[A-Za-z0-9.\-]+_[a-z0-9]{13}$`)
	for _, s := range Servizi {
		if visti[s.ID] || !regexp.MustCompile(`^[a-z]+$`).MatchString(s.ID) {
			t.Errorf("id %q", s.ID)
		}
		visti[s.ID] = true
		if !strings.HasPrefix(s.URL, "https://") || strings.ContainsAny(s.URL, "\"' \\") || !strings.HasSuffix(s.URL, "/") {
			t.Errorf("%s: indirizzo %q", s.ID, s.URL)
		}
		for _, f := range s.App {
			if !reFam.MatchString(f) {
				t.Errorf("%s: famiglia %q", s.ID, f)
			}
		}
		if s.Exe != "" && (strings.Contains(s.Exe, "..") || strings.HasPrefix(s.Exe, `\`) || strings.Contains(s.Exe, ":")) {
			t.Errorf("%s: exe %q", s.ID, s.Exe)
		}
	}
	for _, id := range []string{"netflix", "primevideo", "disneyplus", "paramountplus", "youtube", "raiplay", "mediaset", "dazn", "spotify"} {
		if _, ok := ServizioDa(id); !ok {
			t.Errorf("manca %s", id)
		}
	}
	// i pulsanti "Apri" della pagina del telefono sono proprio questi
	b, err := os.ReadFile("../ui/telecomando.html")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`const SERVIZI = \[([\s\S]*?)\];`).FindSubmatch(b)
	if m == nil {
		t.Fatal("pagina: manca SERVIZI")
	}
	ids := regexp.MustCompile(`\['([a-z]+)'`).FindAllSubmatch(m[1], -1)
	if len(ids) != len(Servizi) {
		t.Fatalf("pagina: %d servizi, Go %d", len(ids), len(Servizi))
	}
	for i, x := range ids {
		if string(x[1]) != Servizi[i].ID {
			t.Errorf("pagina: servizio %d = %s, Go %s", i, x[1], Servizi[i].ID)
		}
	}
}

func TestRiconosciServizio(t *testing.T) {
	casi := []struct {
		app, da, titolo string
		fin             []string
		id              string
	}{
		{"4DF9E0F8.Netflix_mcm4njqhnhss8!Netflix.App", "", "Stranger Things", nil, "netflix"},
		{"Chrome", "Netflix", "Stranger Things", nil, "netflix"},
		{"Spotify.exe", "Spotify", "Canzone", nil, "spotify"},
		{"MSEdge", "Browser", "Video bello", []string{"Video bello - YouTube - Microsoft Edge"}, "youtube"},
		{"Chrome", "Browser", "Partita", []string{"Altro - RaiPlay", "Partita | DAZN - Google Chrome"}, "dazn"},
		{"Chrome", "Browser", "Video", []string{"Netflix - Google Chrome"}, ""}, // la finestra non ha il titolo che suona
		{"vlc.exe", "VLC", "film.mkv", nil, ""},
		{"Chrome", "Browser", "", []string{"YouTube"}, ""},
	}
	for _, c := range casi {
		if g := RiconosciServizio(c.app, c.da, c.titolo, c.fin); g != c.id {
			t.Errorf("%+v: %q", c, g)
		}
	}
}

func registra(h http.Handler, req *http.Request, da string) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	req.RemoteAddr = da
	h.ServeHTTP(rr, req)
	return rr
}

// 3.3.2 (Sergio): dopo "Stacca" il telefono che inquadra il QR ATTUALE (o scrive il codice giusto)
// rientra con una chiave NUOVA: è la prova di avere davanti lo schermo del PC. Il QR vecchio e la
// chiave revocata da sola restano fuori; la voce revocata resta revocata; il limite di 8 vale.
func TestStaccatoRientraColQRAttuale(t *testing.T) {
	p := nuovoProva(t)
	k2, _ := p.collega(t)
	vecchioQR := p.qr
	nuovoQR := NuovaChiave()
	if !p.s.Stacca(p.id, nuovoQR) {
		t.Fatal("Stacca")
	}
	conCookie := func(u, cookie string) *http.Response {
		t.Helper()
		req, _ := http.NewRequest("GET", p.ts.URL+u, nil)
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: cookieNome, Value: cookie})
		}
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		return r
	}
	// chiave revocata da sola: fuori (anche aprendo "/": pagina del codice, segno "staccato")
	if r := conCookie("/api/stato", p.chiave); r.StatusCode != 403 || r.Header.Get("X-Tasso") != "staccato" {
		t.Fatalf("chiave revocata sola: %d %q", r.StatusCode, r.Header.Get("X-Tasso"))
	}
	if r := conCookie("/", p.chiave); r.StatusCode != 403 || r.Header.Get("X-Tasso") != "staccato" {
		t.Fatalf("chiave revocata sola su /: %d %q", r.StatusCode, r.Header.Get("X-Tasso"))
	}
	// QR vecchio + chiave revocata: fuori, nessun dispositivo nuovo
	n := len(p.s.Dispositivi())
	if r := conCookie("/?k="+vecchioQR, p.chiave); r.StatusCode == 200 || len(p.s.Dispositivi()) != n {
		t.Fatalf("staccato col QR vecchio: %d, dispositivi %d -> %d", r.StatusCode, n, len(p.s.Dispositivi()))
	}
	// QR attuale + chiave revocata nel cookie: dentro, con una chiave nuova (cookie rimesso)
	r := conCookie("/?k="+nuovoQR, p.chiave)
	nuova := ""
	for _, c := range r.Cookies() {
		if c.Name == cookieNome {
			nuova = c.Value
		}
	}
	if r.StatusCode != 200 || !ChiaveValida(nuova) || nuova == p.chiave || nuova == nuovoQR || nuova == k2 {
		t.Fatalf("staccato col QR attuale: %d, chiave %q", r.StatusCode, nuova)
	}
	if r := conCookie("/api/stato", nuova); r.StatusCode != 200 {
		t.Fatalf("la chiave nuova vale: %d", r.StatusCode)
	}
	// la vecchia resta revocata, e resta nell'elenco degli staccati
	if r := conCookie("/api/stato", p.chiave); r.StatusCode != 403 || r.Header.Get("X-Tasso") != "staccato" {
		t.Fatalf("la chiave revocata torna valida: %d", r.StatusCode)
	}
	if st := p.s.Staccati(); len(st) != 1 || st[0].ID != p.id || !st[0].Staccato {
		t.Fatalf("staccati: %+v", st)
	}
	if p.s.lim.Bloccato("127.0.0.1") {
		t.Fatal("rientrare col QR attuale non è un tentativo sbagliato")
	}

	// col codice a 6 cifre giusto (e la chiave revocata nel cookie): dentro con una chiave nuova
	// staccato di nuovo (Stacca cambia ancora il QR), poi rientra col codice giusto
	p.s.mu.Lock()
	vn := p.s.cercaLocked(nuova)
	p.s.mu.Unlock()
	if vn == nil || !p.s.Stacca(vn.ID, NuovaChiave()) {
		t.Fatal("Stacca della chiave nuova")
	}
	p.s.mu.Lock()
	p.s.indirizzo = "127.0.0.1:1"
	p.s.mu.Unlock()
	p.s.CodiceVisibile(true)
	cod, _ := p.s.Codice()
	req, _ := http.NewRequest("POST", p.ts.URL+"/api/codice", strings.NewReader(`{"c":"`+cod+`"}`))
	req.AddCookie(&http.Cookie{Name: cookieNome, Value: nuova})
	rc, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var j map[string]string
	_ = json.NewDecoder(rc.Body).Decode(&j)
	rc.Body.Close()
	if rc.StatusCode != 200 || j["r"] != "ok" || !ChiaveValida(j["k"]) || j["k"] == nuova || j["k"] == p.chiave {
		t.Fatalf("staccato col codice giusto: %d %v", rc.StatusCode, j)
	}
	if r := conCookie("/api/stato", j["k"]); r.StatusCode != 200 {
		t.Fatalf("la chiave del codice vale: %d", r.StatusCode)
	}
	if r := conCookie("/api/stato", nuova); r.StatusCode != 403 {
		t.Fatalf("la chiave staccata la seconda volta torna valida: %d", r.StatusCode)
	}
	// codice sbagliato da staccato: no
	p.s.CodiceVisibile(true)
	req, _ = http.NewRequest("POST", p.ts.URL+"/api/codice", strings.NewReader(`{"c":"000000"}`))
	req.AddCookie(&http.Cookie{Name: cookieNome, Value: p.chiave})
	if c2, _ := p.s.Codice(); c2 == "000000" {
		req, _ = http.NewRequest("POST", p.ts.URL+"/api/codice", strings.NewReader(`{"c":"111111"}`))
		req.AddCookie(&http.Cookie{Name: cookieNome, Value: p.chiave})
	}
	rc, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	rc.Body.Close()
	if rc.StatusCode != 403 {
		t.Fatalf("staccato col codice sbagliato: %d", rc.StatusCode)
	}
}

// 3.3.2: anche per chi era stato staccato il limite di 8 dispositivi vale (col QR attuale resta fuori
// se è pieno, nessuno viene buttato fuori).
func TestStaccatoRientraLimite(t *testing.T) {
	p := nuovoProva(t)
	nuovoQR := NuovaChiave()
	if !p.s.Stacca(p.id, nuovoQR) {
		t.Fatal("Stacca")
	}
	p.qr = nuovoQR
	for len(p.s.Dispositivi()) < MaxDispositivi {
		p.collega(t)
	}
	req, _ := http.NewRequest("GET", p.ts.URL+"/?k="+nuovoQR, nil)
	req.AddCookie(&http.Cookie{Name: cookieNome, Value: p.chiave})
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != 403 || r.Header.Get("X-Tasso") != "pieno" || len(p.s.Dispositivi()) != MaxDispositivi {
		t.Fatalf("staccato col QR attuale ma pieno: %d %q, %d dispositivi", r.StatusCode, r.Header.Get("X-Tasso"), len(p.s.Dispositivi()))
	}
}

// 3.3.2 (Sergio: staccati tutti, la lista diceva 0 e non c'era modo di fare niente): gli staccati si
// vedono (Staccati) e si possono togliere dall'elenco; la loro chiave non torna valida.
func TestStaccatiETogli(t *testing.T) {
	p := nuovoProva(t)
	k2, id2 := p.collega(t)
	if p.s.Togli(p.id) {
		t.Fatal("Togli di un telefono non staccato")
	}
	p.s.Stacca(p.id, NuovaChiave())
	p.s.Stacca(id2, NuovaChiave())
	if len(p.s.Dispositivi()) != 0 || len(p.s.Staccati()) != 2 {
		t.Fatalf("dopo due Stacca: %d validi, %d staccati", len(p.s.Dispositivi()), len(p.s.Staccati()))
	}
	if !p.s.Togli(p.id) || p.s.Togli(p.id) || p.s.Togli("0000000000000000") {
		t.Fatal("Togli: solo una volta e solo staccati veri")
	}
	if st := p.s.Staccati(); len(st) != 1 || st[0].ID != id2 {
		t.Fatalf("staccati dopo Togli: %+v", st)
	}
	// la chiave tolta non torna valida (è solo sconosciuta)
	if r, _ := p.get(t, "/api/stato?k="+p.chiave); r.StatusCode != 403 {
		t.Fatalf("chiave tolta dall'elenco: %d", r.StatusCode)
	}
	if r, _ := p.get(t, "/api/stato?k="+k2); r.StatusCode != 403 || r.Header.Get("X-Tasso") != "staccato" {
		t.Fatalf("l'altro staccato: %d", r.StatusCode)
	}
	// salvato: dopo il riavvio resta solo lo staccato non tolto
	time.Sleep(50 * time.Millisecond)
	s2 := Nuovo(Ospite{}, NuovaChiave())
	s2.CaricaElenco(p.salvato())
	if st := s2.Staccati(); len(st) != 1 || st[0].ID != id2 || len(s2.Dispositivi()) != 0 {
		t.Fatalf("dopo il riavvio: %+v", st)
	}
}
