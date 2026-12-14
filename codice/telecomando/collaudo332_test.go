package telecomando

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// I test parlano al server da 127.0.0.1: di base lo lasciano passare. TestDalPCStesso rimette la
// regola vera (B-01).
func TestMain(m *testing.M) {
	ipDelPC = func(net.IP) bool { return false }
	os.Exit(m.Run())
}

// B-01: le richieste dal PC stesso (loopback, indirizzi delle schede del PC) si rifiutano sempre,
// anche con la chiave giusta. Quelle dagli altri indirizzi della rete di casa no.
func TestDalPCStesso(t *testing.T) {
	p := nuovoProva(t)
	p.s.daPC = indirizzoDelPC
	for _, u := range []string{"/?k=" + p.qr, "/api/stato?k=" + p.chiave, "/"} {
		if r, _ := p.get(t, u); r.StatusCode != http.StatusForbidden {
			t.Errorf("%s da 127.0.0.1: %d, voglio 403", u, r.StatusCode)
		}
	}
	if r, _ := p.post(t, "/api/tocco?k="+p.chiave, Tocco{Tipo: "tasto", Tasto: "start"}); r.StatusCode != http.StatusForbidden {
		t.Errorf("tocco da 127.0.0.1: %d", r.StatusCode)
	}
	// un indirizzo di una scheda del PC (come se arrivasse dalla rete): rifiutato
	locali := []net.IP{net.ParseIP("192.168.1.10")}
	p.s.daPC = func(ip net.IP) bool {
		for _, l := range locali {
			if l.Equal(ip) {
				return true
			}
		}
		return ip.IsLoopback()
	}
	for _, da := range []string{"192.168.1.10:5000", "127.0.0.1:5000", "[::1]:5000"} {
		req := httptest.NewRequest("GET", "/api/stato?k="+p.chiave, nil)
		if rr := registra(p.s, req, da); rr.Code != http.StatusForbidden {
			t.Errorf("da %s: %d", da, rr.Code)
		}
	}
	req := httptest.NewRequest("GET", "/api/stato?k="+p.chiave, nil)
	if rr := registra(p.s, req, "192.168.1.20:5000"); rr.Code != http.StatusOK {
		t.Errorf("da un telefono della rete: %d", rr.Code)
	}
	// la funzione vera: loopback e non specificato sono del PC; un indirizzo di documentazione no
	if !indirizzoDelPC(net.ParseIP("127.0.0.5")) || !indirizzoDelPC(net.ParseIP("::1")) || !indirizzoDelPC(net.IPv4zero) || !indirizzoDelPC(nil) {
		t.Error("loopback non riconosciuto")
	}
	if indirizzoDelPC(net.ParseIP("198.51.100.77")) {
		t.Error("indirizzo esterno visto come del PC")
	}
	// ogni indirizzo delle schede vere del PC è "del PC"
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && !indirizzoDelPC(n.IP) {
				t.Errorf("%s (scheda del PC) non riconosciuto", n.IP)
			}
		}
	}
}

// B-02: dopo "Stacca" il vecchio QR non collega più (neanche in incognito, senza cookie); gli altri
// telefoni restano dentro con la loro chiave e il QR nuovo funziona.
func TestStaccaCambiaIlQR(t *testing.T) {
	p := nuovoProva(t)
	k2, _ := p.collega(t)
	vecchio := p.qr
	nuova := NuovaChiave()
	if !p.s.Stacca(p.id, nuova) {
		t.Fatal("Stacca")
	}
	// "incognito": nessun cookie, solo il vecchio link del QR
	if r, _ := p.get(t, "/?k="+vecchio); r.StatusCode == http.StatusOK {
		t.Fatal("il telefono staccato rientra col vecchio QR")
	}
	if n := len(p.s.Dispositivi()); n != 1 {
		t.Fatalf("dispositivi dopo Stacca e vecchio QR: %d (voglio 1)", n)
	}
	if r, _ := p.get(t, "/api/stato?k="+k2); r.StatusCode != 200 {
		t.Fatalf("l'altro telefono deve restare collegato: %d", r.StatusCode)
	}
	p.s.mu.Lock()
	cambiata := p.s.chiave == nuova
	p.s.mu.Unlock()
	if !cambiata {
		t.Fatal("chiave del QR non cambiata")
	}
	p.s.lim.Azzera()
	p.qr = nuova
	if k3, _ := p.collega(t); k3 == "" {
		t.Fatal("col QR nuovo si collega")
	}
	// CambiaChiaveQR: solo il QR cambia
	altro := NuovaChiave()
	p.s.CambiaChiaveQR(altro)
	if r, _ := p.get(t, "/api/stato?k="+k2); r.StatusCode != 200 {
		t.Fatal("CambiaChiaveQR non deve scollegare i telefoni")
	}
	p.s.CambiaChiaveQR("corta") // chiave non valida: ignorata
	p.s.mu.Lock()
	ora := p.s.chiave
	p.s.mu.Unlock()
	if ora != altro {
		t.Fatal("chiave non valida accettata")
	}
}

// B-04: oltre MaxDispositivi il QR e il codice rifiutano il nuovo con un messaggio chiaro, e nessuno
// dei telefoni collegati esce.
func TestTroppiDispositivi(t *testing.T) {
	p := nuovoProva(t)
	chiavi := []string{p.chiave}
	for len(p.s.Dispositivi()) < MaxDispositivi {
		k, _ := p.collega(t)
		chiavi = append(chiavi, k)
	}
	r, b := p.get(t, "/?k="+p.qr)
	if r.StatusCode != http.StatusForbidden || r.Header.Get("X-Tasso") != "pieno" || !strings.Contains(string(b), "8") {
		t.Fatalf("nono dispositivo: %d %q %q", r.StatusCode, r.Header.Get("X-Tasso"), b)
	}
	if n := len(p.s.Dispositivi()); n != MaxDispositivi {
		t.Fatalf("dispositivi: %d", n)
	}
	for _, k := range chiavi {
		if r, _ := p.get(t, "/api/stato?k="+k); r.StatusCode != 200 {
			t.Fatalf("un telefono collegato è stato buttato fuori: %d", r.StatusCode)
		}
	}
	p.s.mu.Lock()
	p.s.indirizzo = "127.0.0.1:1"
	p.s.mu.Unlock()
	p.s.CodiceVisibile(true)
	c, _ := p.s.Codice()
	if r, out := p.post(t, "/api/codice", map[string]string{"c": c}); r.StatusCode != http.StatusForbidden || out["r"] != "pieno" {
		t.Fatalf("codice con 8 dispositivi: %d %v", r.StatusCode, out)
	}
	if p.s.lim.Bloccato("127.0.0.1") {
		t.Fatal("pieno non è un tentativo sbagliato")
	}
}

// B-05: se il salvataggio non riesce, il server rifiuta tutto (anche chi ha la chiave) finché un
// salvataggio non riesce; SegnaGuasto fa lo stesso per la chiave del QR.
func TestGuastoNienteCollegamenti(t *testing.T) {
	p := nuovoProva(t)
	rompi := &p.rompi
	rompi.Store(true)
	if !p.s.Stacca(p.id, NuovaChiave()) {
		t.Fatal("Stacca")
	}
	if !p.s.Guasto() {
		t.Fatal("salvataggio fallito ma nessun guasto")
	}
	p.s.mu.Lock()
	qr := p.s.chiave
	p.s.mu.Unlock()
	for _, u := range []string{"/?k=" + qr, "/api/stato?k=" + p.chiave, "/"} {
		if r, _ := p.get(t, u); r.StatusCode != http.StatusServiceUnavailable || r.Header.Get("X-Tasso") != "guasto" {
			t.Fatalf("%s con il guasto: %d", u, r.StatusCode)
		}
	}
	p.s.RiprovaSalva() // ancora rotto
	if !p.s.Guasto() {
		t.Fatal("guasto sparito senza salvataggio")
	}
	rompi.Store(false)
	p.s.RiprovaSalva()
	if p.s.Guasto() {
		t.Fatal("salvato di nuovo: il guasto deve finire")
	}
	p.qr = qr
	p.collega(t)
	p.s.SegnaGuasto(true)
	if r, _ := p.get(t, "/?k="+qr); r.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("guasto della chiave: %d", r.StatusCode)
	}
	p.s.SegnaGuasto(false)
	if p.s.Guasto() {
		t.Fatal("SegnaGuasto(false)")
	}
}

// B-07: un solo indirizzo non può sospendere il codice per tutti: sospende solo sé stesso. Con
// tanti indirizzi diversi che bruciano codici si ferma tutto; il QR resta valido.
func TestSospensionePerIndirizzo(t *testing.T) {
	c, ora := codiceProva()
	sbaglia := func(ip string, n int) {
		for i := 0; i < n; i++ {
			k, _ := c.Attuale()
			s := "000000"
			if k == s {
				s = "111111"
			}
			c.EsitoDa(ip, s)
		}
	}
	sbaglia("192.168.1.66", 40)
	if ok, _ := c.Sospeso(); ok {
		t.Fatal("un solo indirizzo ha sospeso il codice per tutti")
	}
	if e := c.EsitoDa("192.168.1.66", "123456"); e != CodiceSospeso {
		t.Fatalf("chi sbaglia tanto deve restare sospeso lui: %q", e)
	}
	if ok, fino := c.SospesoPer("192.168.1.66"); !ok || fino.Sub(*ora) != 15*time.Minute {
		t.Fatalf("sospeso per: %v %v", ok, fino.Sub(*ora))
	}
	k, _ := c.Attuale()
	if k == "" || c.EsitoDa("192.168.1.20", k) != CodiceOk {
		t.Fatal("un altro telefono deve poter usare il codice")
	}
	// tre indirizzi diversi che bruciano codici: sospeso per tutti
	sbaglia("10.0.0.1", 5)
	sbaglia("10.0.0.2", 5)
	sbaglia("10.0.0.3", 5)
	if ok, _ := c.Sospeso(); !ok {
		t.Fatal("tanti indirizzi: deve sospendere per tutti")
	}
	*ora = ora.Add(15*time.Minute + time.Second)
	c.Attiva(true)
	if ok, _ := c.SospesoPer("192.168.1.66"); ok {
		t.Fatal("dopo 15 minuti la sospensione finisce")
	}
}

// D3: un panic in una goroutine del telecomando (qui Cambiato) non chiude il programma.
func TestGoroutineConRecover(t *testing.T) {
	righe := make(chan string, 4)
	s := Nuovo(Ospite{Cambiato: func() { panic("prova") }, Registro: func(r string) { righe <- r }}, NuovaChiave())
	s.cambiato()
	select {
	case r := <-righe:
		if !strings.Contains(r, "Cambiato") {
			t.Fatalf("riga: %q", r)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("il panic non è stato preso")
	}
}

// B-11: titoli troppo corti o generici non bastano per scegliere la finestra dei tasti TV.
func TestTitoloBastaPerFinestra(t *testing.T) {
	for _, s := range []string{"", "A", "Live", " Home ", "YouTube", "Ⱥⱥⱥⱥ", "Video"} {
		if TitoloBastaPerFinestra(s) {
			t.Errorf("%q non deve bastare", s)
		}
	}
	for _, s := range []string{"Stranger Things", "Halo 2", "Lofi beats to study", "Ⱥⱥⱥⱥⱥ"} {
		if !TitoloBastaPerFinestra(s) {
			t.Errorf("%q deve bastare", s)
		}
	}
}

// giro 2 (N-03): ogni goroutine del programma (cartella principale) parte con guard o recover: un
// errore dentro non deve chiudere Tasso. Prima "go inviaVoto(...)" (voto.go) non l'aveva.
// Per "go nome(...)" guardo l'inizio della funzione nome; "go func" deve avere guard nelle prime righe.
func TestGoroutineDelProgrammaConGuard(t *testing.T) {
	file, _ := filepath.Glob("../*.go")
	sorgenti := map[string][]string{}
	for _, f := range file {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		sorgenti[f] = strings.Split(string(b), "\n")
	}
	protetto := func(righe []string) bool {
		s := strings.Join(righe, "\n")
		return strings.Contains(s, "guard(") || strings.Contains(s, "recover()")
	}
	// inizio della funzione (o del metodo) con quel nome, in qualunque file
	reFunc := func(nome string) *regexp.Regexp {
		return regexp.MustCompile(`^func (\([^)]*\) )?` + regexp.QuoteMeta(nome) + `\(`)
	}
	inizioFunzione := func(nome string) []string {
		re := reFunc(nome)
		for _, righe := range sorgenti {
			for i, r := range righe {
				if re.MatchString(r) {
					return righe[i:min(i+4, len(righe))]
				}
			}
		}
		return nil
	}
	reGo := regexp.MustCompile(`^\s*go\s+([A-Za-z_][A-Za-z0-9_.]*)\(`)
	for f, righe := range sorgenti {
		for i, r := range righe {
			m := reGo.FindStringSubmatch(r)
			if m == nil {
				continue
			}
			nome := m[1]
			if nome == "func" {
				corpo := righe[i:min(i+15, len(righe))]
				if !protetto(corpo) && !regexp.MustCompile(`go func\(\) \{ [^}]*(<-|close\()`).MatchString(r) { // solo attesa su un canale: ammessa
					t.Errorf("%s:%d: goroutine senza guard: %s", f, i+1, strings.TrimSpace(r))
				}
				continue
			}
			if j := strings.LastIndexByte(nome, '.'); j >= 0 {
				nome = nome[j+1:]
			}
			inizio := inizioFunzione(nome)
			if inizio == nil {
				continue // funzione di un altro pacchetto (controllata lì)
			}
			if !protetto(inizio) {
				t.Errorf("%s:%d: go %s(...) senza guard all'inizio della funzione", f, i+1, nome)
			}
		}
	}
}
