package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// "Togli Tasso dal PC" senza script (3.3): il piano passa alla copia che cancella come argomenti e
// la copia lo ricontrolla con le stesse regole di prima (percorsi strani, nomi di Tasso, Tasso Zip /
// PDF / Studio mai, copie di sicurezza non salvate).

func TestPercorsoStrano(t *testing.T) {
	buoni := []string{`C:\Program Files\Tasso`, `C:\Users\Nicolò\AppData\Local\Tasso`, `D:\Giochi\Tasso\lavoro`,
		`C:\Users\Mario & Anna\AppData\Local\Tasso`, `C:\Ta%PATH%`, `D:\Giochi & App\Tasso`}
	for _, p := range buoni {
		if percorsoStrano(p) {
			t.Errorf("%q non è strano", p)
		}
	}
	strani := []string{``, `C:\`, `Tasso`, `\\server\c$\Tasso`, `\\?\C:\Tasso`, `C:\Tasso\..\Windows`,
		`C:\Tasso"x`, `C:\Tasso:flusso`, "C:\\Tasso\r\nx", `C:\Tasso\`}
	for _, p := range strani {
		if !percorsoStrano(p) {
			t.Errorf("%q doveva essere strano", p)
		}
	}
}

func TestControllaPianoRegole(t *testing.T) {
	base := t.TempDir()
	tasso := filepath.Join(base, "Tasso")
	buono := pianoTogli{intere: []string{filepath.Join(tasso, "lavoro"), filepath.Join(base, "TassoTraduce")},
		file: []string{filepath.Join(tasso, "Tasso.exe"), filepath.Join(tasso, "VERSIONE")}, seVuote: []string{tasso}}
	v, err := controllaPiano(buono, nil)
	if err != nil || len(v.intere) != 2 || len(v.file) != 2 || len(v.seVuote) != 1 {
		t.Fatalf("piano buono rifiutato: %v %+v", err, v)
	}
	// una cartella intera senza un nome di Tasso, un file che non è di Tasso: si ferma tutto
	for _, p := range []pianoTogli{
		{intere: []string{filepath.Join(base, "Documenti")}},
		{file: []string{filepath.Join(tasso, "settings.json")}},
		{intere: []string{`C:\`}},
		{seVuote: []string{`\\server\Tasso`}},
	} {
		if _, err := controllaPiano(p, nil); err == nil {
			t.Errorf("piano %+v doveva essere rifiutato", p)
		}
	}
	// dentro c'è Tasso Zip: la cartella non si cancella mai
	conZip := filepath.Join(base, "TassoZipQui")
	if err := os.MkdirAll(filepath.Join(conZip, "Tasso Zip"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := controllaPiano(pianoTogli{intere: []string{conZip}}, nil); err == nil {
		t.Error("cartella con dentro Tasso Zip accettata")
	}
	// copie di sicurezza non salvate: la cartella che le contiene resta (le altre no)
	tieni := []string{filepath.Join(base, "TassoTraduce", "copie-giochi", "Gioco")}
	v, err = controllaPiano(buono, tieni)
	if err != nil || len(v.intere) != 1 || v.intere[0] != filepath.Join(tasso, "lavoro") {
		t.Fatalf("copie non salvate: %v %q", err, v.intere)
	}
}

// Gli argomenti della copia tornano lo stesso piano (anche con "=" e spazi nei percorsi).
func TestArgomentiTogliAndataRitorno(t *testing.T) {
	v := pianoTogli{intere: []string{`C:\Users\A=B\AppData\Local\Tasso`}, file: []string{`C:\Program Files\Tasso\Tasso.exe`},
		seVuote: []string{`C:\Program Files\Tasso`}}
	a := argomentiTogli(v, 1234, "en")
	if a[0] != argTogliDopo || a[1] != "1234" || a[2] != "lingua=en" {
		t.Fatalf("inizio: %q", a[:3])
	}
	var r pianoTogli
	for _, x := range a[3:] {
		k, val, _ := strings.Cut(x, "=")
		switch k {
		case "intera":
			r.intere = append(r.intere, val)
		case "file":
			r.file = append(r.file, val)
		case "sevuota":
			r.seVuote = append(r.seVuote, val)
		}
	}
	if strings.Join(r.intere, "|") != strings.Join(v.intere, "|") || strings.Join(r.file, "|") != strings.Join(v.file, "|") ||
		strings.Join(r.seVuote, "|") != strings.Join(v.seVuote, "|") {
		t.Fatalf("piano cambiato: %+v", r)
	}
	// argomenti sbagliati: la copia non tocca niente
	if c := togliDopoLaChiusura([]string{"x"}); c != 2 {
		t.Errorf("pid non valido: codice %d", c)
	}
	if c := togliDopoLaChiusura([]string{"1234", "cancella=C:\\Windows"}); c != 2 {
		t.Errorf("argomento sconosciuto: codice %d", c)
	}
	if c := togliDopoLaChiusura([]string{"1234", `intera=C:\Windows`}); c != 2 {
		t.Errorf("cartella non di Tasso: codice %d", c)
	}
	// il padre non è chi dice di essere (il test non è avviato da quel processo): niente
	if c := togliDopoLaChiusura([]string{"4", `intera=C:\Users\Nessuno\AppData\Local\Tasso`}); c != 2 {
		t.Errorf("padre sbagliato: codice %d", c)
	}
}

func TestTocca(t *testing.T) {
	v := pianoTogli{intere: []string{`C:\Program Files\Tasso`}, file: []string{`D:\Scaricati\Tasso (1).exe`}}
	if !tocca(v, `C:\Program Files\Tasso\Tasso.exe`) || !tocca(v, `d:\scaricati\tasso (1).exe`) {
		t.Error("tocca: doveva essere sì")
	}
	if tocca(v, `C:\Program Files\TassoAltro\Tasso.exe`) || tocca(v, `D:\Scaricati\Tasso.exe`) {
		t.Error("tocca: doveva essere no")
	}
}
