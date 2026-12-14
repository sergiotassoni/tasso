package i18n

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Tasso Telecomando: ogni testo della pagina del telefono (ui/telecomando.html), della pagina
// "Telecomando" della finestra (sezione v-tel e il suo script in ui/index.html) e dei messaggi di Go
// (telecomando_*.go, telecomando/server.go) ha la sua traduzione in tutte le lingue.
func TestTelecomandoTradotto(t *testing.T) {
	tutte := map[string]diz{"en": leggi(t, "en")}
	for _, l := range lingue {
		tutte[l] = leggi(t, l)
	}
	reT := regexp.MustCompile(`(?:^|[^\w.$])T\('((?:[^'\\]|\\.)*)'\)`)
	senzaBarre := regexp.MustCompile(`\\(.)`)
	lettere := regexp.MustCompile(`[A-Za-zÀ-ÿ]`)
	ui := map[string]bool{}

	tel, err := os.ReadFile("../ui/telecomando.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range reT.FindAllStringSubmatch(string(tel), -1) {
		ui[senzaBarre.ReplaceAllString(m[1], "$1")] = true
	}
	if len(ui) < 30 {
		t.Fatalf("pagina del telefono: solo %d testi trovati", len(ui))
	}

	idx, err := os.ReadFile("../ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	s := string(idx)
	a := strings.Index(s, "/* TELECOMANDO:")
	if a < 0 {
		t.Fatal("index.html: manca lo script del Telecomando")
	}
	b := strings.Index(s[a:], "</script>")
	for _, m := range reT.FindAllStringSubmatch(s[a:a+b], -1) {
		ui[senzaBarre.ReplaceAllString(m[1], "$1")] = true
	}
	a = strings.Index(s, `<section class="view" id="v-tel">`)
	if a < 0 {
		t.Fatal("index.html: manca la pagina v-tel")
	}
	b = strings.Index(s[a:], "</section>")
	for _, pezzo := range regexp.MustCompile(`<[^>]*>`).Split(s[a:a+b], -1) {
		if k := strings.TrimSpace(pezzo); k != "" && lettere.MatchString(k) {
			ui[k] = true
		}
	}
	ui["Telecomando"] = true // la voce del menu
	for k := range ui {
		for l, d := range tutte {
			if strings.TrimSpace(d["ui"][k]) == "" {
				t.Errorf("%s.json/ui: manca %q (Telecomando)", l, k)
			}
		}
	}

	// messaggi di Go
	goTesti := map[string]bool{}
	reGo := regexp.MustCompile(`(?:trGo\(|errors\.New\(|s\.rifiuta\(w, [^,]+, )"((?:[^"\\]|\\.)*)"`)
	for _, f := range []string{"../telecomando_windows.go", "../telecomando_input_windows.go", "../telecomando/server.go"} {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range reGo.FindAllStringSubmatch(string(src), -1) {
			if k, err := strconv.Unquote(`"` + m[1] + `"`); err == nil && strings.Contains(k, " ") && k[:1] == strings.ToUpper(k[:1]) {
				// solo i messaggi per l'utente (con la maiuscola); "nessuna porta" & c. vanno nei registri
				goTesti[k] = true
			}
		}
	}
	if len(goTesti) < 6 {
		t.Fatalf("messaggi di Go: solo %d trovati", len(goTesti))
	}
	for k := range goTesti {
		for l, d := range tutte {
			if strings.TrimSpace(d["go"][k]) == "" {
				t.Errorf("%s.json/go: manca %q (Telecomando)", l, k)
			}
		}
	}
}
