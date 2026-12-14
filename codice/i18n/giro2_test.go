package i18n

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// giro 2 (N-04): i messaggi che Go manda alla finestra dal Test Boost e dal voto sono tutti tradotti
// (sezione "go" o "ui" di en.json). Prima "Spengo il Boost per la misura senza Boost…" restava in italiano.
func TestMessaggiTestBoostEVotoTradotti(t *testing.T) {
	en := leggi(t, "en")
	reStr := regexp.MustCompile(`"(?:[^"\\\n]|\\.)*"`)
	reFrase := regexp.MustCompile(`[a-zà-ù]{2,} [a-zà-ù]{2,}`)
	for _, f := range []string{"../boost_prova.go", "../voto.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, riga := range strings.Split(string(b), "\n") {
			r := strings.TrimSpace(riga)
			if strings.HasPrefix(r, "//") || strings.HasPrefix(r, "import") {
				continue
			}
			for _, q := range reStr.FindAllString(riga, -1) {
				s, err := strconv.Unquote(q)
				if err != nil || len(s) < 12 || !reFrase.MatchString(s) || strings.Contains(s, "://") {
					continue
				}
				if _, ok := en["go"][s]; ok {
					continue
				}
				if _, ok := en["ui"][s]; ok {
					continue
				}
				t.Errorf("%s:%d: non tradotto: %q", f, i+1, s)
			}
		}
	}
}

// giro 2 (N-13): la conferma di "Aggiorna tutto da solo" dice le cose in modo semplice.
func TestConfermaAggiornaTuttoSemplice(t *testing.T) {
	b, err := os.ReadFile("../ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if strings.Contains(s, "aggiornamenti accettino le licenze") {
		t.Error("frase vecchia e contorta ancora nella pagina")
	}
	nuova := "Accendendo accetti le licenze dei programmi e i termini di winget e del Microsoft Store."
	if !strings.Contains(s, nuova) {
		t.Fatal("frase nuova non trovata nella pagina")
	}
	for _, l := range append([]string{"en"}, lingue...) {
		if v := leggi(t, l)["ui"][nuova]; v == "" {
			t.Errorf("%s: frase nuova non tradotta", l)
		}
	}
}
