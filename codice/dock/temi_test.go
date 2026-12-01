package dock

import (
	"os"
	"regexp"
	"testing"
)

// I colori dei temi nella barra (ui/dock.html, TEMI) devono restare quelli di Tasso
// (ui/index.html, THEMES), e ogni tema accettato da TemaValido deve esserci in tutte e due.
func TestTemiUgualiATasso(t *testing.T) {
	idx, err := os.ReadFile("../ui/index.html")
	if err != nil {
		t.Fatal("index.html non trovato: ", err)
	}
	dk, err := os.ReadFile("../ui/dock.html")
	if err != nil {
		t.Fatal(err)
	}
	reIdx := regexp.MustCompile(`\{id:'([a-z]+)', name:[^\n]*?v:\{([^}]*)\}`)
	reDk := regexp.MustCompile(`\n  ([a-z]+):\{(bg:[^}]*)\}`)
	reCol := regexp.MustCompile(`(bg|panel|line|text|muted|a1|a2|a3|a4|ink|red):'(#[0-9A-Fa-f]{6})'`)
	colori := func(s string) map[string]string {
		m := map[string]string{}
		for _, c := range reCol.FindAllStringSubmatch(s, -1) {
			m[c[1]] = c[2]
		}
		return m
	}
	tasso := map[string]map[string]string{}
	for _, m := range reIdx.FindAllStringSubmatch(string(idx), -1) {
		tasso[m[1]] = colori(m[2])
	}
	barra := map[string]map[string]string{}
	for _, m := range reDk.FindAllStringSubmatch(string(dk), -1) {
		barra[m[1]] = colori(m[2])
	}
	if len(tasso) < 10 || len(barra) < 10 {
		t.Fatalf("temi non trovati: %d in index.html, %d in dock.html", len(tasso), len(barra))
	}
	for id := range temi {
		if tasso[id] == nil || barra[id] == nil {
			t.Errorf("tema %q: manca in index.html o in dock.html", id)
		}
	}
	for id, v := range tasso {
		b := barra[id]
		if b == nil {
			t.Errorf("tema %q di Tasso manca nella barra", id)
			continue
		}
		for k, c := range v {
			if b[k] != c {
				t.Errorf("tema %q, %s: Tasso %s, barra %s", id, k, c, b[k])
			}
		}
	}
}
