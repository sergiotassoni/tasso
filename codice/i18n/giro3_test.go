package i18n

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// giro 3 (G3-01): le frasi nuove degli script ("svuotata solo in parte" e il perché) sono tradotte.
func TestGiro3FrasiScriptTradotte(t *testing.T) {
	reSay := regexp.MustCompile(`Say \(?'((?:[^']|'')+)'`)
	var frasi []string
	for _, f := range []string{"../steps.go", "../steps_gamefix2.go", "../steps_gamefix3.go", "../steps_office.go", "../steps_office2.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, riga := range strings.Split(string(b), "\n") {
			if !strings.Contains(riga, "solo in parte") && !strings.Contains(riga, "Say-Rimasti {") && !strings.Contains(riga, "TassoTot") {
				continue
			}
			for _, m := range reSay.FindAllStringSubmatch(riga, -1) {
				frasi = append(frasi, strings.ReplaceAll(m[1], "''", "'"))
			}
		}
	}
	b, _ := os.ReadFile("../steps.go")
	i := strings.Index(string(b), "function Say-Rimasti {")
	if i < 0 {
		t.Fatal("manca Say-Rimasti")
	}
	blocco := string(b)[i:]
	blocco = blocco[:strings.Index(blocco, "\n}\n")]
	for _, m := range reSay.FindAllStringSubmatch(blocco, -1) {
		frasi = append(frasi, strings.ReplaceAll(m[1], "''", "'"))
	}
	if len(frasi) < 10 {
		t.Fatalf("trovate solo %d frasi", len(frasi))
	}
	for _, l := range append([]string{"en"}, lingue...) {
		d := leggi(t, l)
		for _, f := range frasi {
			if d["ps"][f] == "" {
				t.Errorf("%s: frase dello script non tradotta: %q", l, f)
			}
		}
	}
}

// giro 3 (G3-05): in evidenza solo la scheda della 3.3.2; quella della 3.3.1 resta, chiusa sotto.
func TestGiro3NovitaUnaSolaAperta(t *testing.T) {
	b, err := os.ReadFile("../ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	scheda := func(id string) string {
		i := strings.Index(s, `id="`+id+`"`)
		if i < 0 {
			t.Fatalf("manca la scheda %s", id)
		}
		j := strings.Index(s[i:], "</ul>")
		return s[i : i+j]
	}
	// 3.3.4: in evidenza la 3.3.4; la 3.3.3, la 3.3.2 e la 3.3.1 chiuse sotto
	n335, n334, n333, n332, n331 := scheda("novita335"), scheda("novita334"), scheda("novita333"), scheda("novita332"), scheda("novita331")
	if strings.Contains(n335, "<details") {
		t.Error("la 3.3.5 deve essere aperta")
	}
	if !strings.Contains(n334, "<details><summary><b>Novità della 3.3.4</b>") {
		t.Error("la 3.3.4 deve esserci, chiusa")
	}
	if strings.Index(s, `id="novita335"`) > strings.Index(s, `id="novita334"`) {
		t.Error("la 3.3.4 deve stare sotto la 3.3.5")
	}
	if !strings.Contains(n333, "<details><summary><b>Novità della 3.3.3</b>") {
		t.Error("la 3.3.3 deve esserci, chiusa")
	}
	if strings.Index(s, `id="novita334"`) > strings.Index(s, `id="novita333"`) {
		t.Error("la 3.3.3 deve stare sotto la 3.3.4")
	}
	if !strings.Contains(n332, "<details><summary><b>Novità della 3.3.2</b>") {
		t.Error("la 3.3.2 deve esserci, chiusa")
	}
	if strings.Index(s, `id="novita333"`) > strings.Index(s, `id="novita332"`) {
		t.Error("la 3.3.2 deve stare sotto la 3.3.3")
	}
	if !strings.Contains(n331, "<details><summary><b>Novità della 3.3.1</b>") || strings.Contains(n331, "<details open") {
		t.Error("la 3.3.1 deve esserci, chiusa")
	}
	if strings.Index(s, `id="novita332"`) > strings.Index(s, `id="novita331"`) {
		t.Error("la 3.3.1 deve stare sotto la 3.3.2")
	}
	for _, l := range append([]string{"en"}, lingue...) {
		if leggi(t, l)["ui"]["(versione precedente)"] == "" {
			t.Errorf("%s: \"(versione precedente)\" non tradotto", l)
		}
	}
}

// giro 3 (G3-04): "Stacca" non toglie il telefono "per sempre": rientra con il QR nuovo o con il codice.
func TestGiro3StaccaNonPerSempre(t *testing.T) {
	for _, f := range []string{"../dist/LEGGIMI.txt", "../dist/README.txt", "../manuale/make_manual.py", "../manuale/make_manual_en.py"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		s := strings.Join(strings.Fields(string(b)), " ")
		if strings.Contains(s, "lo toglie per sempre") || strings.Contains(s, "removes it for good") {
			t.Errorf("%s: dice ancora che Stacca toglie il telefono per sempre", f)
		}
		if !strings.Contains(s, "codice a 6 cifre") && !strings.Contains(s, "6-digit code") {
			t.Errorf("%s: non dice come rientra il telefono staccato", f)
		}
	}
	for _, l := range append([]string{"en"}, lingue...) {
		for k := range leggi(t, l)["ui"] {
			if strings.Contains(k, "Stacca") && strings.Contains(k, "per sempre") {
				t.Errorf("%s: frase vecchia rimasta: %q", l, k)
			}
		}
	}
}
