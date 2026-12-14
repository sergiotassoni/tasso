package i18n

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Giro 11 (G11-02): ogni frase che cita il pulsante "Test Boost" lo chiama come il pulsante nella sua
// lingua (Boost-Test, Test du Boost, Prueba del Boost). La nota del riepilogo prende il nome dalla voce
// stessa del pulsante ({pulsante} = _t('Test Boost')), così non può più andare fuori strada.
func TestG11NomePulsanteTestBoost(t *testing.T) {
	for _, l := range append([]string{"en"}, lingue...) {
		d := leggi(t, l)
		btn := d["ui"]["Test Boost"]
		if btn == "" {
			t.Fatalf("%s.json: manca il pulsante Test Boost", l)
		}
		for sez, m := range d {
			for k, v := range m {
				if k == "Test Boost" {
					continue
				}
				if strings.Contains(k, "Test Boost") && !strings.Contains(v, btn) {
					t.Errorf("%s.json/%s: %q non chiama il pulsante %q: %q", l, sez, k, btn, v)
				}
				if l != "en" && strings.Contains(v, "Test Boost") {
					t.Errorf("%s.json/%s: %q ha il nome italiano/inglese del pulsante: %q", l, sez, k, v)
				}
				if strings.Contains(k, "{pulsante}") != strings.Contains(v, "{pulsante}") {
					t.Errorf("%s.json/%s: segnaposto {pulsante} perso in %q", l, sez, v)
				}
			}
		}
	}
	b, err := os.ReadFile("../ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "usa {pulsante} con il tuo gioco.').replace('{pulsante}', _t('Test Boost'))") {
		t.Error("index.html: la nota del riepilogo non prende il nome dal pulsante")
	}
	if strings.Contains(string(b), "per misurarle usa Test Boost con il tuo gioco") {
		t.Error("index.html: è tornata la frase vecchia")
	}
}

// Giro 11 (G11-01): le frasi del Test Boost fermato da fuori (boostpiu.MsgProvaFermo) sono tradotte
// in tutte le lingue.
func TestG11FrasiTestBoostFermatoTradotte(t *testing.T) {
	b, err := os.ReadFile("../boostpiu/boostpiu.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	i := strings.Index(s, "func MsgProvaFermo(")
	if i < 0 {
		t.Fatal("manca MsgProvaFermo")
	}
	s = s[i:]
	s = s[:strings.Index(s, "\n}\n")]
	n := 0
	for _, q := range regexp.MustCompile(`"(?:[^"\\\n]|\\.)*"`).FindAllString(s, -1) {
		k, err := strconv.Unquote(q)
		if err != nil || !strings.HasPrefix(k, "Test annullato: ") {
			continue
		}
		n++
		for _, l := range append([]string{"en"}, lingue...) {
			if v := leggi(t, l)["go"][k]; v == "" {
				t.Errorf("%s.json/go: manca %q", l, k)
			}
		}
	}
	if n != 4 {
		t.Fatalf("frasi trovate %d, attese 4", n)
	}
}
