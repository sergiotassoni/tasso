package i18n

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Assemblaggio 3.3.2: controlli sul codice delle correzioni che non si possono provare senza Windows.
// ASM_RADICE (facoltativa) = un'altra cartella "codice" da controllare (per la prova "prima").
func asmFile(t *testing.T, nome string) string {
	t.Helper()
	r := os.Getenv("ASM_RADICE")
	if r == "" {
		r = ".."
	}
	return leggiFile(t, filepath.Join(r, nome))
}

// Caccia ⚪-6: ogni cambio di lingua aggiungeva all'isola uno script (~1 MB) che restava per sempre.
// Ora dopo dkMaxInitLingua cambi la finestra dell'isola si rifà da capo (senza contare come caduta).
func TestAssIsolaScriptLinguaLimitati(t *testing.T) {
	s := asmFile(t, "dock_finestra.go")
	f := corpoFunz(t, s, "func dockRicaricaLingua(")
	lim, ini := strings.Index(f, "dkMaxInitLingua"), strings.Index(f, "w.Init(js)")
	if lim < 0 || ini < 0 || lim > ini {
		t.Fatal("dockRicaricaLingua: manca il limite degli Init prima di w.Init")
	}
	loop := corpoFunz(t, s, "func dockFinestraLoop(")
	for _, x := range []string{"dkInitLingua.Store(0)", "dkRifaiPerLingua.Swap(false)", "tentativi--"} {
		if !strings.Contains(loop, x) {
			t.Errorf("dockFinestraLoop: manca %s", x)
		}
	}
}

// Caccia ⚪-4: goDockApri non la chiamava nessuna pagina.
func TestAssNienteBindMorti(t *testing.T) {
	d := asmFile(t, "dock_dati.go")
	if strings.Contains(d, `Bind("goDockApri"`) || strings.Contains(d, `"goDockApri",`) {
		t.Fatal("goDockApri ancora collegata")
	}
	for _, p := range []string{"ui/index.html", "ui/dock.html", "ui/telecomando.html"} {
		if regexp.MustCompile(`goDockApri\b`).MatchString(asmFile(t, p)) {
			t.Fatalf("%s usa goDockApri", p)
		}
	}
}

// Sergio 12/12 14:07: nella guida chiara "Come sistemare la periferica" il pulsante principale del tema Tasso
// era scuro su scuro (sfondo = --text, scritta = --bg). La finestra chiara deve ridefinire anche --bg, e il
// passaggio del mouse del tema Tasso (bianco) non deve valere lì.
func TestAssGuidaChiaraPulsanteLeggibile(t *testing.T) {
	s := asmFile(t, "ui/index.html")
	i := strings.Index(s, "#modalBox[data-chiara]{")
	if i < 0 {
		t.Fatal("manca la finestra chiara")
	}
	r := s[i : i+strings.Index(s[i:], "}")]
	if !strings.Contains(r, "--bg:#fbfaf6") || !strings.Contains(r, "--text:#16171b") {
		t.Fatalf("finestra chiara senza --bg chiaro: %s", r)
	}
	if !strings.Contains(s, "body.th-tasso:not(.office) #modalBox[data-chiara] .btn.primary:not(:disabled):hover{background:#33353d;color:#fbfaf6") {
		t.Fatal("manca il passaggio del mouse scuro nella guida chiara")
	}
}

// Richiesta di Sergio 12/12 14:23: "Spegni del tutto il PC" solo dopo la conferma (il primo clic mostra
// soltanto la domanda) e con la parola "conferma" verso Go.
func TestAssSpegniDelTuttoSoloConConferma(t *testing.T) {
	s := asmFile(t, "ui/index.html")
	f := corpoFunz(t, s, "function guidaSpegni(")
	c, si := strings.Index(f, "call('goPerifSpegniDelTutto', 'conferma')"), strings.Index(f, "if (t.dataset.gspegni !== 'si') return;")
	if c < 0 || si < 0 || si > c {
		t.Fatal("guidaSpegni: Go chiamato senza passare dalla conferma")
	}
	if strings.Count(s, "call('goPerifSpegniDelTutto'") != 1 {
		t.Fatal("goPerifSpegniDelTutto chiamata in più punti")
	}
	m := asmFile(t, "main.go")
	if !strings.Contains(m, `w.Bind("goPerifSpegniDelTutto"`) || !strings.Contains(asmFile(t, "fine_logica.go"), `argsSpegniDelTutto = []string{"/s", "/t", "0"}`) { // correzioni-2: senza "/full" (non documentato da Microsoft)
		t.Fatal("manca lo spegnimento completo in Go")
	}
}

// GR-04: nel manuale un titolo non resta solo in fondo alla pagina.
func TestAssManualeTitoliNonSoli(t *testing.T) {
	for _, p := range []string{"manuale/make_manual.py", "manuale/make_manual_en.py"} {
		s := asmFile(t, p)
		if !strings.Contains(s, "keepWithNext=1") || !strings.Contains(s, "S2.append(CondPageBreak(serve))") {
			t.Errorf("%s: titoli h2 senza keepWithNext/CondPageBreak", p)
		}
	}
}
