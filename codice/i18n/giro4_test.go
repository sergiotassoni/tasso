package i18n

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// giro 4 (G4-01, G4-02 e fratelli): le frasi nuove degli script che dicono la verità ("solo in parte",
// "non ho trovato") sono tradotte in tutte le lingue.
func TestGiro4FrasiScriptTradotte(t *testing.T) {
	reSay := regexp.MustCompile(`Say \(?'((?:[^']|'')+)'`)
	cerca := []string{"Coda di stampa svuotata solo in parte", "Internet funziona già: non tocco", "Non sono riuscito a svuotare l''accesso salvato",
		"Memoria dei caratteri svuotata solo in parte", "Non ho trovato pagine salvate dei launcher", "Non ho trovato la cache di Discord",
		"cancellata solo in parte (Windows"}
	var frasi []string
	for _, f := range []string{"../steps.go", "../steps_extra.go", "../steps_gamefix2.go", "../steps_office.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range reSay.FindAllStringSubmatch(string(b), -1) {
			for _, c := range cerca {
				if strings.Contains(m[1], c) {
					frasi = append(frasi, strings.ReplaceAll(m[1], "''", "'"))
				}
			}
		}
	}
	if len(frasi) != len(cerca) {
		t.Fatalf("trovate %d frasi su %d: %q", len(frasi), len(cerca), frasi)
	}
	// i motivi che Clear-FolderIntera scrive quando non tocca la cartella (G4-01)
	frasi = append(frasi, "non so dove si trova davvero la cartella (in rete?)", "la cartella non è dove dovrebbe")
	for _, l := range append([]string{"en"}, lingue...) {
		d := leggi(t, l)
		for _, f := range frasi {
			if strings.TrimSpace(d["ps"][f]) == "" {
				t.Errorf("%s: frase dello script non tradotta: %q", l, f)
			}
		}
	}
}

// giro 4 (G4-05): la Novità della 3.3.2 dice che arrivano Tasso Zip 1.3.5 e Tasso PDF 1.1.5, anche
// tradotta, e lo dicono LEGGIMI, README, INDICE e INDEX.
func TestGiro4NovitaZipPDF(t *testing.T) {
	b, err := os.ReadFile("../ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	i := strings.Index(s, `id="novita332"`)
	j := strings.Index(s, `id="novita331"`)
	if i < 0 || j < i || !strings.Contains(s[i:j], "<b>Tasso Zip 1.3.5 e Tasso PDF 1.1.5</b>") {
		t.Fatal("la Novità della 3.3.2 non parla di Tasso Zip 1.3.5 e Tasso PDF 1.1.5")
	}
	re := regexp.MustCompile(`<li><b>Tasso Zip 1\.3\.5 e Tasso PDF 1\.1\.5</b>([^<]+)</li>`)
	m := re.FindStringSubmatch(s[i:j])
	if m == nil {
		t.Fatal("riga della Novità non trovata")
	}
	for _, l := range append([]string{"en"}, lingue...) {
		d := leggi(t, l)
		for _, k := range []string{"Tasso Zip 1.3.5 e Tasso PDF 1.1.5", m[1]} {
			if v := d["ui"][k]; !strings.Contains(v, "1.") && !strings.Contains(v, "Tasso") {
				t.Errorf("%s: non tradotta: %q", l, k)
			}
		}
	}
	for _, f := range []string{"../dist/LEGGIMI.txt", "../dist/README.txt", "../dist/INDICE.txt", "../dist/INDEX.txt"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), "Tasso Zip 1.3.5") || !strings.Contains(string(b), "Tasso PDF 1.1.5") {
			t.Errorf("%s: mancano Tasso Zip 1.3.5 e Tasso PDF 1.1.5", f)
		}
	}
}
