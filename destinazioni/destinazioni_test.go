package destinazioni

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// cifratore finto: inverte i byte e aggiunge un'etichetta (come DPAPI, il testo non resta in chiaro)
type finto struct{}

func (finto) Cifra(b []byte) ([]byte, error) {
	o := append([]byte("CIF:"), b...)
	for i := 4; i < len(o); i++ {
		o[i] ^= 0x5A
	}
	return o, nil
}
func (finto) Decifra(b []byte) ([]byte, error) {
	if !bytes.HasPrefix(b, []byte("CIF:")) {
		return nil, errors.New("non cifrato")
	}
	o := append([]byte(nil), b[4:]...)
	for i := range o {
		o[i] ^= 0x5A
	}
	return o, nil
}

const wh = "https://discord.com/api/webhooks/123456789012345678/abcdefghijklmnopqrstuvwxyz_ABC-123"

func TestControllaWebhook(t *testing.T) {
	a := Apri(filepath.Join(t.TempDir(), "d.json"), finto{})
	buoni := []string{wh, " " + wh + "/ ", "https://discordapp.com/api/v10/webhooks/123456789012345678/abcdefghijklmnopqrstuvwxyz",
		"https://canary.discord.com/api/webhooks/123456789012345678/abcdefghijklmnopqrstuvwxyz"}
	for _, u := range buoni {
		if _, _, err := a.ControllaWebhook(u); err != nil {
			t.Errorf("%q: %v", u, err)
		}
	}
	cattivi := []string{"http://discord.com/api/webhooks/123456789012345678/abcdefghijklmnopqrstuvwxyz",
		"https://discord.com.esempio.it/api/webhooks/123456789012345678/abcdefghijklmnopqrstuvwxyz",
		"https://utente@discord.com/api/webhooks/123456789012345678/abcdefghijklmnopqrstuvwxyz",
		"https://discord.com:8443/api/webhooks/123456789012345678/abcdefghijklmnopqrstuvwxyz",
		"https://discord.com/api/webhooks/123/abc", "https://discord.com/channels/1/2", "ciao", ""}
	for _, u := range cattivi {
		if _, _, err := a.ControllaWebhook(u); err != ErrWebhook {
			t.Errorf("%q accettato", u)
		}
	}
}

func TestSalvatoCifrato(t *testing.T) {
	f := filepath.Join(t.TempDir(), "d.json")
	a := Apri(f, finto{})
	d, err := a.Aggiungi("  Server   amici · #clip ", wh)
	if err != nil {
		t.Fatal(err)
	}
	if d.Nome != "Server amici · #clip" || d.Canale != "…5678" {
		t.Fatalf("%+v", d)
	}
	b, _ := os.ReadFile(f)
	if strings.Contains(string(b), "abcdefghijklmnop") || strings.Contains(string(b), "webhooks") {
		t.Fatal("il webhook è in chiaro nel file")
	}
	// la pagina non riceve mai il segreto
	j, _ := json.Marshal(a.Elenco())
	if strings.Contains(string(j), "segreto") || strings.Contains(string(j), "CIF") {
		t.Fatalf("segreto verso la pagina: %s", j)
	}
	// riaperto, c'è ancora
	if l := Apri(f, finto{}).Elenco(); len(l) != 1 || l[0].Nome != d.Nome {
		t.Fatalf("%+v", l)
	}
	if _, err := a.Aggiungi("", wh); err != ErrNome {
		t.Fatal("nome vuoto accettato")
	}
	if _, err := a.Aggiungi(strings.Repeat("x", 41), wh); err != ErrNome {
		t.Fatal("nome lungo accettato")
	}
}

func TestOrdine(t *testing.T) {
	a := Apri(filepath.Join(t.TempDir(), "d.json"), finto{})
	x, _ := a.Aggiungi("Bravi", wh)
	y, _ := a.Aggiungi("Amici", wh)
	z, _ := a.Aggiungi("Canale", wh)
	a.mu.Lock()
	for i := range a.d {
		switch a.d[i].ID {
		case x.ID:
			a.d[i].Usata = 14
		case y.ID:
			a.d[i].Usata = 2
			a.d[i].Ultima = time.Now()
		case z.ID:
			a.d[i].Usata = 6
		}
	}
	a.mu.Unlock()
	l := a.Elenco()
	if l[0].ID != y.ID || l[1].ID != x.ID || l[2].ID != z.ID {
		t.Fatalf("ordine: %s %s %s", l[0].Nome, l[1].Nome, l[2].Nome)
	}
	if err := a.Rinomina(z.ID, "Il mio canale"); err != nil {
		t.Fatal(err)
	}
	if err := a.Togli(x.ID); err != nil || len(a.Elenco()) != 2 {
		t.Fatal("togli")
	}
}

func TestInvia(t *testing.T) {
	var ricevuto struct {
		ct, file, payload string
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/webhooks/") {
			w.WriteHeader(404)
			return
		}
		ricevuto.ct = r.Header.Get("Content-Type")
		r.ParseMultipartForm(1 << 20)
		ricevuto.payload = r.FormValue("payload_json")
		f, h, err := r.FormFile("files[0]")
		if err == nil {
			b, _ := io.ReadAll(f)
			ricevuto.file = h.Filename + ":" + string(b)
		}
		w.WriteHeader(200)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	dir := t.TempDir()
	a := Apri(filepath.Join(dir, "d.json"), finto{})
	a.client = srv.Client()
	a.host[u.Hostname()] = true
	// il server di prova ha una porta: per la prova la tolgo dal controllo usando un trasporto che la aggiunge
	a.client.Transport.(*http.Transport).DialContext = nil
	base := "https://" + u.Hostname() + "/api/webhooks/123456789012345678/abcdefghijklmnopqrstuvwxyz"
	tr := a.client.Transport.(*http.Transport)
	orig := tr.Clone()
	a.client.Transport = rt(func(r *http.Request) (*http.Response, error) {
		r.URL.Host = u.Host
		return orig.RoundTrip(r)
	})
	d, err := a.Aggiungi("Prova", base)
	if err != nil {
		t.Fatal(err)
	}
	clip := filepath.Join(dir, "clip.mp4")
	os.WriteFile(clip, []byte("VIDEO"), 0o644)
	if err := a.Invia(d.ID, clip, "  Che azione! @everyone "); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(ricevuto.ct, "multipart/form-data") || ricevuto.file != "clip.mp4:VIDEO" {
		t.Fatalf("%+v", ricevuto)
	}
	var p map[string]interface{}
	json.Unmarshal([]byte(ricevuto.payload), &p)
	if p["content"] != "Che azione! @everyone" || p["allowed_mentions"] == nil {
		t.Fatalf("payload %s", ricevuto.payload)
	}
	if l := a.Elenco(); l[0].Usata != 1 || l[0].Ultima.IsZero() {
		t.Fatal("contatore non aggiornato")
	}
	// file troppo grande: non parte nulla
	big := filepath.Join(dir, "big.mp4")
	os.WriteFile(big, make([]byte, LimiteFile+1), 0o644)
	if err := a.Invia(d.ID, big, ""); err != ErrTroppo {
		t.Fatalf("atteso ErrTroppo: %v", err)
	}
	if err := a.Invia("nessuna", clip, ""); err != ErrNonTrovata {
		t.Fatal(err)
	}
}

type rt func(*http.Request) (*http.Response, error)

func (f rt) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
