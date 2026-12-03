package ecoagg

import (
	"strings"
	"testing"
)

var sha = strings.Repeat("0f", 32)

func TestLeggiManifesto(t *testing.T) {
	m, err := LeggiManifesto([]byte(strings.ToUpper(sha) + "  TassoSetup.exe  3.2\r\ntasso 3.2\nzip 1.3.0\npdf 1.1.0\nnuova-cosa 1 2\n"))
	if err != nil {
		t.Fatal(err)
	}
	if m.SHA256 != sha || m.Versione != "3.2" || m.Versioni["tasso"] != "3.2" || m.Versioni["zip"] != "1.3.0" || m.Versioni["pdf"] != "1.1.0" {
		t.Fatalf("%+v", m)
	}
	cattivi := []string{
		"",
		"<html>404</html>",
		sha + "  Tasso.zip  3.2\ntasso 3.2",
		sha + "  TassoSetup.exe  3.2-beta\ntasso 3.2",
		"1234  TassoSetup.exe  3.2\ntasso 3.2",
		sha + "  TassoSetup.exe  3.2\n", // nessuna versione dei programmi
		sha + "  TassoSetup.exe  3.2\ntasso <b>",
	}
	for _, c := range cattivi {
		if _, err := LeggiManifesto([]byte(c)); err == nil {
			t.Errorf("accettato: %q", c)
		}
	}
}

func TestPiuNuova(t *testing.T) {
	if !PiuNuova("3.10", "3.9") || !PiuNuova("1.2.1", "1.2") || PiuNuova("1.2", "1.2.0") || PiuNuova("3.1", "3.2") || !PiuNuova("1.0", "") || PiuNuova("x", "1") {
		t.Fatal("PiuNuova")
	}
}

func TestComponenti(t *testing.T) {
	st, err := LeggiStato([]byte(`{"versione":"3.1","lingua":"de","componenti":["ufficio","pdf"],
		"programmi":{"tasso":{"versione":"3.1"},"pdf":{"versione":"1.1.0"},"setup":{"versione":"3.1"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	// senza manifesto: solo le versioni installate (Tasso: quella che gira, se è più nuova)
	cc := Componenti(st, nil, "3.1.1")
	if len(cc) != 2 || cc[0].Nome != "Tasso" || cc[0].Installata != "3.1.1" || cc[1].ID != "pdf" || cc[1].Disponibile != "" || QualcosaDiNuovo(cc) {
		t.Fatalf("%+v", cc)
	}
	m, _ := LeggiManifesto([]byte(sha + "  TassoSetup.exe  3.2\ntasso 3.1.1\nzip 2.0\npdf 1.2.0\n"))
	cc = Componenti(st, &m, "3.1.1")
	if cc[0].Nuova || !cc[1].Nuova || cc[1].Disponibile != "1.2.0" || !QualcosaDiNuovo(cc) {
		t.Fatalf("%+v", cc)
	}
	// Zip non installato: non conta, anche se è nuovo
	m, _ = LeggiManifesto([]byte(sha + "  TassoSetup.exe  3.2\ntasso 3.0\nzip 9.0\npdf 1.0\n"))
	if QualcosaDiNuovo(Componenti(st, &m, "3.1")) {
		t.Fatal("mai indietro, e Zip non c'è")
	}
	if _, err := LeggiStato([]byte("{rotto")); err == nil {
		t.Fatal("json rotto accettato")
	}
}

// 3.3: Tasso Studio nel manifesto ("studio 1.0.4") e in tasso-setup.json, come Zip e PDF.
func TestStudio(t *testing.T) {
	m, err := LeggiManifesto([]byte(sha + "  TassoSetup.exe  3.3\ntasso 3.3\nzip 1.3.2\npdf 1.1.2\nstudio 1.0.4\n"))
	if err != nil || m.Versioni["studio"] != "1.0.4" {
		t.Fatalf("%+v %v", m, err)
	}
	st, err := LeggiStato([]byte(`{"versione":"3.3","programmi":{"tasso":{"versione":"3.3"},"zip":{"versione":"1.3.2"},
		"pdf":{"versione":"1.1.2"},"studio":{"versione":"1.0.3"},"setup":{"versione":"3.3"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	cc := Componenti(st, &m, "3.3")
	if len(cc) != 4 || cc[3].ID != "studio" || cc[3].Nome != "Tasso Studio" || cc[3].Installata != "1.0.3" ||
		cc[3].Disponibile != "1.0.4" || !cc[3].Nuova || cc[1].Nuova || cc[2].Nuova || !QualcosaDiNuovo(cc) {
		t.Fatalf("%+v", cc)
	}
	// Studio non installato (aggiornamento dalla 3.2): non compare e non conta
	st, _ = LeggiStato([]byte(`{"programmi":{"tasso":{"versione":"3.3"}}}`))
	if cc := Componenti(st, &m, "3.3"); len(cc) != 1 || QualcosaDiNuovo(cc) {
		t.Fatalf("%+v", cc)
	}
	// un manifesto della 3.2 (senza studio) va ancora bene
	if m, err := LeggiManifesto([]byte(sha + "  TassoSetup.exe  3.2\ntasso 3.2\nzip 1.3.2\npdf 1.1.2\n")); err != nil || m.Versioni["studio"] != "" {
		t.Fatal("manifesto 3.2", err)
	}
}

// Prima del cambio di nome (Tasso Cattura 1.0.x): la riga "cattura" del manifesto e il programma
// "cattura" di tasso-setup.json valgono come Tasso Studio.
func TestStudioNomeVecchio(t *testing.T) {
	m, err := LeggiManifesto([]byte(sha + "  TassoSetup.exe  3.3\ntasso 3.3\ncattura 1.0.3\n"))
	if err != nil || m.Versioni["studio"] != "1.0.3" || m.Versioni["cattura"] != "" {
		t.Fatalf("%+v %v", m, err)
	}
	// con le due righe vale quella nuova, in qualsiasi ordine
	m, _ = LeggiManifesto([]byte(sha + "  TassoSetup.exe  3.3\ncattura 1.0.3\nstudio 1.0.4\n"))
	if m.Versioni["studio"] != "1.0.4" {
		t.Fatalf("%+v", m)
	}
	m, _ = LeggiManifesto([]byte(sha + "  TassoSetup.exe  3.3\nstudio 1.0.4\ncattura 1.0.3\n"))
	if m.Versioni["studio"] != "1.0.4" {
		t.Fatalf("%+v", m)
	}
	st, err := LeggiStato([]byte(`{"programmi":{"tasso":{"versione":"3.3"},"cattura":{"versione":"1.0.3"}}}`))
	if err != nil || !st.Ha("studio") || st.Ha("cattura") {
		t.Fatalf("%+v %v", st, err)
	}
	cc := Componenti(st, &Manifesto{Versioni: map[string]string{"tasso": "3.3", "studio": "1.0.4"}}, "3.3")
	if len(cc) != 2 || cc[1].ID != "studio" || cc[1].Nome != "Tasso Studio" || cc[1].Installata != "1.0.3" || !cc[1].Nuova {
		t.Fatalf("%+v", cc)
	}
}

func TestProgramma(t *testing.T) {
	for id, want := range map[string][2]string{"zip": {"Tasso Zip", "TassoZip.exe"}, "pdf": {"Tasso PDF", "TassoPDF.exe"}, "studio": {"Tasso Studio", "TassoStudio.exe"}} {
		if d, e, ok := Programma(id); !ok || d != want[0] || e != want[1] {
			t.Errorf("%s: %q %q %v", id, d, e, ok)
		}
	}
	for _, id := range []string{"tasso", "", "setup", "..", `..\Windows`, "cattura"} {
		if _, _, ok := Programma(id); ok {
			t.Errorf("%q accettato", id)
		}
	}
	if d, e := AltriProgrammi(); len(d) != 4 || len(e) != 4 || d[2] != "Tasso Studio" || e[2] != "TassoStudio.exe" ||
		d[3] != "Tasso Cattura" || e[3] != "TassoCattura.exe" {
		t.Fatalf("%v %v", d, e)
	}
}
