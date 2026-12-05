package icotema

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// pacco-02 A1: il piccolo script all'inizio di <body> in ui/index.html mette i colori del tema prima
// che arrivi lo script grande (TEMI_PRIMA). I colori e gli elenchi dei temi devono essere quelli di
// THEMES, OFFICE_THEMES, GAME_THEMES e dei temi chiari di applyTheme: se no all'apertura si vedrebbe
// per un attimo un colore diverso.
func TestTemiPrimaUgualiATHEMES(t *testing.T) {
	ui, err := os.ReadFile("../ui/index.html")
	if err != nil {
		t.Skip("ui/index.html non trovato:", err)
	}
	s := string(ui)
	m := regexp.MustCompile(`var TEMI_PRIMA = \{([^}]*)\};`).FindStringSubmatch(s)
	if m == nil {
		t.Fatal("TEMI_PRIMA non trovato in ui/index.html")
	}
	prima := map[string]string{}
	for _, c := range regexp.MustCompile(`([a-z0-9]+):'([0-9A-Fa-f,]+)'`).FindAllStringSubmatch(m[1], -1) {
		prima[c[1]] = strings.ToUpper(c[2])
	}
	chiavi := []string{"bg", "side", "panel", "line", "text", "muted", "a1", "a2"}
	riga := regexp.MustCompile(`\{id:'([a-z0-9]+)',[^\n]*?v:\{([^}]*)\}`)
	coppia := regexp.MustCompile(`([a-z0-9]+):'#([0-9A-Fa-f]{6})'`)
	n := 0
	for _, r := range riga.FindAllStringSubmatch(s, -1) {
		v := map[string]string{}
		for _, c := range coppia.FindAllStringSubmatch(r[2], -1) {
			v[c[1]] = strings.ToUpper(c[2])
		}
		voluto := []string{}
		for _, k := range chiavi {
			voluto = append(voluto, v[k])
		}
		if got := prima[r[1]]; got != strings.Join(voluto, ",") {
			t.Errorf("tema %s: TEMI_PRIMA %q, THEMES %q", r[1], got, strings.Join(voluto, ","))
		}
		n++
	}
	if n == 0 || n != len(prima) {
		t.Errorf("THEMES ha %d temi, TEMI_PRIMA %d", n, len(prima))
	}
	// gli elenchi copiati nello script dell'inizio
	elenco := func(re string) string {
		x := regexp.MustCompile(re).FindStringSubmatch(s)
		if x == nil {
			t.Fatalf("non trovato: %s", re)
		}
		return x[1]
	}
	for _, c := range [][2]string{
		{`const OFFICE_THEMES = (\[[^\]]*\])`, `uff = (\[[^\]]*\])\.concat`},
		{`const OFFICE_TENUTI = (\[[^\]]*\])`, `uff = \[[^\]]*\]\.concat\((\[[^\]]*\])\)`},
		{`const GAME_THEMES = (\[[^\]]*\])`, `gio = (\[[^\]]*\])\.concat`},
		{`const GAME_TENUTI = (\[[^\]]*\])`, `gio = \[[^\]]*\]\.concat\((\[[^\]]*\])\)`},
		{`const light = (\[[^\]]*\])`, `r\.colorScheme = (\[[^\]]*\])`},
	} {
		if a, b := elenco(c[0]), elenco(c[1]); a != b {
			t.Errorf("elenco diverso: %s = %s, nello script dell'inizio %s", c[0], a, b)
		}
	}
}
