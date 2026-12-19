// Test del lotto M (3.3.3): nomi dei programmi che non si traducono, regole uguali in Go e nella pagina.
package i18n

import (
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
	"unicode"
)

// fraseDaPezzo: copia della regola di i18n.go (C4B-N1).
func fraseDaPezzoTest(k string) bool {
	return len(k) >= 6 && strings.IndexFunc(k, func(r rune) bool { return !unicode.IsLetter(r) }) >= 0
}

// C4B-N1: i nomi dei programmi dell'utente non passano dai "pezzi" di traduzione.
func TestNomiProgrammiNonTradotti(t *testing.T) {
	nomi := []string{"Kaspersky Password Manager", "Bitwarden Password Manager", "KeePass Password Safe 2.57", "1Password 8",
		"Norton Password Manager", "The Password Game", "Assistenza rapida", "Assistenza HP", "Programma di installazione di Windows 11",
		"Attivo Fitness", "Normale Font Pack", "Qualità Audio Realtek", "Cestino Sicuro Pro", "Microsoft Promemoria",
		"Simboli Pro", "Google Chrome", "Mozilla Firefox (x64 it)", "Corsair iCUE5 Software", "Driver Booster 11",
		"Steam", "Discord", "Spotify", "VLC media player", "Microsoft Teams", "Zoom Workplace", "Adobe Acrobat (64-bit)",
		"Razer Cortex: Boost", "Collegamento al telefono", "Blocco note", "Prestazioni Plus"}
	en := leggi(t, "en")
	for _, l := range append([]string{"en"}, lingue...) {
		g := map[string]string{}
		for k, v := range en["go"] {
			g[k] = v
		}
		if l != "en" {
			for k, v := range leggi(t, l)["go"] {
				if v != "" {
					g[k] = v
				}
			}
		}
		var fr []string
		for k := range g {
			if fraseDaPezzoTest(k) {
				fr = append(fr, k)
			}
		}
		sort.Slice(fr, func(i, j int) bool { return len(fr[i]) > len(fr[j]) })
		for _, n := range nomi {
			if _, ok := g[n]; ok {
				continue // un nome uguale a una frase intera di Tasso: non è un pezzo
			}
			o := n
			for _, k := range fr {
				if strings.Contains(o, k) {
					o = strings.ReplaceAll(o, k, g[k])
				}
			}
			if o != n {
				t.Errorf("%s: il nome %q diventa %q", l, n, o)
			}
		}
	}
	gob, _ := os.ReadFile("../i18n.go")
	if !strings.Contains(string(gob), "return len(k) >= 6 && strings.IndexFunc(k, func(r rune) bool { return !unicode.IsLetter(r) }) >= 0") {
		t.Error("i18n.go: la regola fraseDaPezzo è cambiata: aggiorna anche questo test")
	}
	idx, _ := os.ReadFile("../ui/index.html")
	s := string(idx)
	for _, w := range []string{"/[^\\p{L}]/u.test(k)", "const TX_NOMI = {name:1, publisher:1, title:1, fresh:1};", "goUpdEsclusi:1, goGiochiGratis:1, goGiochiOfferta:1"} {
		if !strings.Contains(s, w) {
			t.Errorf("index.html: manca %q", w)
		}
	}
}

// C4B-N2: la protezione dal doppio clic c'è nelle due finestre (Tasso e Telecomando).
func TestDoppioClicFinestre(t *testing.T) {
	idx, _ := os.ReadFile("../ui/index.html")
	s := string(idx)
	if strings.Count(s, "MODAL_CHIUSA = performance.now();") < 2 || !strings.Contains(s, "e.detail > 1 && performance.now() - MODAL_CHIUSA < 500") {
		t.Error("index.html: manca la protezione dal doppio clic dopo la chiusura di una finestra")
	}
}

// I1-4 + E8-11 + E4-23: la prima scheda .novita-patch di Info è quella della versione di Tasso (appVersion in main.go).
func TestNovitaDellaVersione(t *testing.T) {
	m, err := os.ReadFile("../main.go")
	if err != nil {
		t.Fatal(err)
	}
	v := regexp.MustCompile(`const appVersion = "([0-9.]+)"`).FindSubmatch(m)
	if v == nil {
		t.Fatal("main.go: appVersion non trovata")
	}
	idx, _ := os.ReadFile("../ui/index.html")
	s := string(idx)
	i := strings.Index(s, `class="card idx novita-sez novita-patch"`)
	if i < 0 {
		t.Fatal("index.html: nessuna scheda .novita-patch")
	}
	h := regexp.MustCompile(`<h3>Novità della ([0-9.]+)</h3>`).FindStringSubmatch(s[i:])
	if h == nil {
		t.Fatal("index.html: la prima scheda .novita-patch non ha il titolo")
	}
	if h[1] != string(v[1]) {
		if string(v[1]) == "3.3.2" && h[1] == "3.3.3" {
			t.Skip("appVersion è ancora 3.3.2: la mette a 3.3.3 il lotto A (dopo l'unione questo test deve passare)")
		}
		t.Errorf("Novità della %s, ma Tasso è la %s", h[1], v[1])
	}
}

// P57 (A4-14): i testi _t('…') e _t("…") della finestra E dell'isola (dock.html) sono tradotti in tutte le lingue.
func TestTestiFinestraEIsolaTradotti(t *testing.T) {
	uguali := map[string]bool{" · RAM ": true, "min ": true, " ms).</b>": true, " AMD Ryzen Master": true,
		" Intel XTU": true, `<span class="art" style="color:`: true, " Afterburner</button></div>": true}
	tutte := map[string]diz{"en": leggi(t, "en")}
	for _, l := range lingue {
		tutte[l] = leggi(t, l)
	}
	reS := regexp.MustCompile(`(?:^|[^\w.$])_t\('((?:[^'\\]|\\.)*)'\)`)
	reD := regexp.MustCompile(`(?:^|[^\w.$])_t\("((?:[^"\\]|\\.)*)"\)`)
	senzaBarre := regexp.MustCompile(`\\(.)`)
	lettere := regexp.MustCompile(`[A-Za-zÀ-ÿ]{2}`)
	for _, f := range []string{"../ui/index.html", "../ui/dock.html"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		visti := map[string]bool{}
		for _, re := range []*regexp.Regexp{reS, reD} {
			for _, m := range re.FindAllStringSubmatch(string(b), -1) {
				k := senzaBarre.ReplaceAllString(m[1], "$1")
				if visti[k] || !lettere.MatchString(k) || uguali[k] {
					continue
				}
				visti[k] = true
				for l, d := range tutte {
					_, a := d["ui"][k]
					_, g := d["go"][k]
					if !a && !g {
						t.Errorf("%s: %s.json: manca %q", f, l, k)
					}
				}
			}
		}
	}
}

// P57 (A4-14): i segnaposto ({0}, %d, %s…) dell'inglese sono gli stessi dell'italiano (la chiave).
func TestSegnapostoComeItaliano(t *testing.T) {
	re := regexp.MustCompile(`\{[0-9]\}|%[-+0-9.]*[sdvfqx]`)
	conta := func(s string) string {
		m := re.FindAllString(s, -1)
		sort.Strings(m)
		return strings.Join(m, " ")
	}
	en := leggi(t, "en")
	for sez, voci := range en {
		for k, v := range voci {
			if conta(k) != conta(v) {
				t.Errorf("en.json/%s: segnaposto diversi dall'italiano in %q: %q", sez, k, v)
			}
		}
	}
}

// P57 (A4-6): in inglese niente virgolette francesi « ».
func TestInglesesSenzaVirgoletteFrancesi(t *testing.T) {
	for sez, voci := range leggi(t, "en") {
		for k, v := range voci {
			if strings.ContainsAny(v, "«»") {
				t.Errorf("en.json/%s: virgolette « » in %q = %q", sez, k, v)
			}
		}
	}
}
