package i18n

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// giro 5 (G5-02): la Novità della 3.3.2 parla di HWiNFO che parte da solo (e di come spegnerlo), del
// pulsante "Sistema HWiNFO" e della scelta degli schermi del Telecomando, anche tradotta; lo dicono
// LEGGIMI, README, INDICE e INDEX.
func TestGiro5NovitaHWiNFOESchermi(t *testing.T) {
	b, err := os.ReadFile("../ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	i := strings.Index(s, `id="novita332"`)
	j := strings.Index(s, `id="novita331"`)
	if i < 0 || j < i {
		t.Fatal("Novità della 3.3.2 non trovata")
	}
	nov := s[i:j]
	re := regexp.MustCompile(`<li><b>([^<]+)</b>([^<]+)</li>`)
	trovate := map[string]string{}
	for _, m := range re.FindAllStringSubmatch(nov, -1) {
		trovate[m[1]] = m[2]
	}
	for _, tit := range []string{"HWiNFO parte da solo", "Sistema HWiNFO", "Telecomando con più schermi"} {
		testo, ok := trovate[tit]
		if !ok {
			t.Errorf("Novità 3.3.2: manca la riga %q", tit)
			continue
		}
		for _, l := range append([]string{"en"}, lingue...) {
			d := leggi(t, l)
			for _, k := range []string{tit, testo} {
				if strings.TrimSpace(d["ui"][k]) == "" {
					t.Errorf("%s: riga della Novità non tradotta: %q", l, k)
				}
			}
		}
	}
	if h := trovate["HWiNFO parte da solo"]; !strings.Contains(h, "acceso di base") || !strings.Contains(h, "Lo spegni") || !strings.Contains(h, "permesso") {
		t.Errorf("la riga di HWiNFO deve dire che è acceso di base, che Windows può chiedere il permesso e come spegnerlo: %q", h)
	}
	for _, f := range []string{"../dist/LEGGIMI.txt", "../dist/INDICE.txt"} {
		b, _ := os.ReadFile(f)
		for _, w := range []string{"HWiNFO parte da solo", "Sistema HWiNFO", "più schermi", "Temperature del"} {
			if !strings.Contains(string(b), w) {
				t.Errorf("%s: manca %q", f, w)
			}
		}
	}
	for _, f := range []string{"../dist/README.txt", "../dist/INDEX.txt"} {
		b, _ := os.ReadFile(f)
		for _, w := range []string{"HWiNFO starts by itself", "Set up HWiNFO", "several screens", "Processor"} {
			if !strings.Contains(string(b), w) {
				t.Errorf("%s: manca %q", f, w)
			}
		}
	}
}

// giro 5 (G5-02, G5-05): i testi nuovi della scheda "Temperature del processore" (anche quelli scritti
// nell'HTML, non solo quelli di _t) sono tradotti; il messaggio vero quando la copia non si toglie (G5-04).
func TestGiro5TestiHWiNFOTradotti(t *testing.T) {
	b, err := os.ReadFile("../ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	m := regexp.MustCompile(`id="chkHwinfoAuto"[^>]*><span><b>[^<]+</b><span>([^<]+)</span>`).FindStringSubmatch(s)
	if m == nil {
		t.Fatal("interruttore di HWiNFO non trovato")
	}
	if !strings.Contains(m[1], "Sistema HWiNFO") {
		t.Errorf("l'interruttore deve dire che la richiesta di Windows finisce con Sistema HWiNFO: %q", m[1])
	}
	ui := []string{m[1], "Aggiorna la copia di HWiNFO"}
	goTesti := []string{"La copia di HWiNFO è già la più nuova che c'è su questo PC."}
	src, err := os.ReadFile("../hwinfo_admin_windows.go")
	if err != nil {
		t.Fatal(err)
	}
	r := regexp.MustCompile(`msgSistemaRimasta = "((?:[^"\\]|\\.)*)"`).FindStringSubmatch(string(src))
	if r == nil {
		t.Fatal("manca msgSistemaRimasta")
	}
	goTesti = append(goTesti, strings.ReplaceAll(r[1], `\\`, `\`))
	for _, l := range append([]string{"en"}, lingue...) {
		d := leggi(t, l)
		for _, k := range ui {
			if strings.TrimSpace(d["ui"][k]) == "" {
				t.Errorf("%s/ui: non tradotto %q", l, k)
			}
		}
		for _, k := range goTesti {
			if strings.TrimSpace(d["go"][k]) == "" {
				t.Errorf("%s/go: non tradotto %q", l, k)
			}
		}
	}
}

// giro 5 (⚪-1): il francese di Tasso usa "vous" (più di 500 testi); niente "tu" né imperativi con il tu.
func TestGiro5FranceseVous(t *testing.T) {
	tu := regexp.MustCompile(`(?:^|[\s\x{00A0}«(])(?i:tu|te|toi|ton|ta|tes|t')(?:[\s\x{00A0}\x{202F},.!?»)]|$)|(?:^|[.!?:]\s+|\x{00A0}:\s)(?:Choisis|Écris|Regarde en|Ouvre la page|réessaie|donne une)\b`)
	for sez, voci := range leggi(t, "fr") {
		if sez == "ps" {
			continue
		}
		for k, v := range voci {
			if tu.MatchString(v) {
				t.Errorf("fr.json/%s: \"tu\" invece di \"vous\" in %q = %q", sez, k, v)
			}
		}
	}
}
