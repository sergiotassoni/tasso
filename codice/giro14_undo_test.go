package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// sorpresa-57: ogni etichetta dei file per tornare indietro (Save-Undo, Backup-Reg, Save-ServiceStart,
// New-UndoFile, New-UndoCmd negli script) deve avere un titolo in titoliFileUndo (o un prefisso in
// prefissiFileUndo), tradotto nelle 4 lingue. Prima "servizi xbox", "anti cheat vgk"... arrivavano
// in "Torna indietro" minuscoli e in italiano anche in inglese.

// argomentiPS divide gli argomenti di una chiamata PowerShell scritta su una riga: testi '...',
// gruppi @(...) e (...) e variabili. Si ferma a ; | } # o a una parentesi chiusa in più.
func argomentiPS(s string) []string {
	var out []string
	i := 0
	for i < len(s) {
		c := s[i]
		switch {
		case c == ' ' || c == '\t':
			i++
		case c == ';' || c == '|' || c == '}' || c == '#' || c == ')' || c == '\n':
			return out
		case c == '\'':
			j := i + 1
			for j < len(s) {
				if s[j] == '\'' {
					if j+1 < len(s) && s[j+1] == '\'' {
						j += 2
						continue
					}
					break
				}
				j++
			}
			if j >= len(s) {
				return out
			}
			out = append(out, s[i:j+1])
			i = j + 1
		case c == '(' || (c == '@' && i+1 < len(s) && s[i+1] == '('):
			j, liv, inTesto := i, 0, false
			for ; j < len(s); j++ {
				switch {
				case s[j] == '\'':
					inTesto = !inTesto
				case inTesto:
				case s[j] == '(':
					liv++
				case s[j] == ')':
					liv--
				}
				if liv == 0 && s[j] == ')' {
					break
				}
			}
			if j >= len(s) {
				return out
			}
			out = append(out, s[i:j+1])
			i = j + 1
		default:
			j := i
			for j < len(s) && !strings.ContainsRune(" \t;|})#", rune(s[j])) {
				j++
			}
			out = append(out, s[i:j])
			i = j
		}
	}
	return out
}

func TestEtichetteUndoHannoTitolo(t *testing.T) {
	// posizione (da 0) dell'etichetta fra gli argomenti
	posizione := map[string]int{"Save-Undo": 2, "Backup-Reg": 1, "Save-ServiceStart": 1, "New-UndoFile": 1, "New-UndoCmd": 1}
	chiamata := regexp.MustCompile(`(?:^|[\s(=;{])(Save-Undo|Backup-Reg|Save-ServiceStart|New-UndoFile|New-UndoCmd)[ \t]`)
	testo := regexp.MustCompile(`^'([a-z0-9-]+)'$`)
	prefisso := regexp.MustCompile(`^\('([a-z0-9-]+-)'\s*\+`)
	files, _ := filepath.Glob("*.go")
	viste := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for n, riga := range strings.Split(string(b), "\n") {
			if r := strings.TrimSpace(riga); strings.Contains(riga, "function ") || strings.HasPrefix(r, "//") || strings.HasPrefix(r, "#") {
				continue
			}
			for _, m := range chiamata.FindAllStringSubmatchIndex(riga, -1) {
				nome := riga[m[2]:m[3]]
				args := argomentiPS(riga[m[3]:])
				p := posizione[nome]
				if len(args) <= p || strings.HasPrefix(args[p], "$") {
					continue // etichetta in una variabile (dentro le funzioni stesse)
				}
				a := args[p]
				if mm := testo.FindStringSubmatch(a); mm != nil {
					viste++
					chiave := strings.ReplaceAll(mm[1], "-", " ")
					_, ok := titoliFileUndo[chiave]
					for _, q := range prefissiFileUndo {
						ok = ok || strings.HasPrefix(chiave, q[0])
					}
					if !ok {
						t.Errorf("%s:%d: %s con l'etichetta '%s' senza titolo in titoliFileUndo", f, n+1, nome, mm[1])
					}
					continue
				}
				if mm := prefisso.FindStringSubmatch(a); mm != nil {
					viste++
					pre := strings.ReplaceAll(mm[1], "-", " ")
					ok := false
					for _, q := range prefissiFileUndo {
						if q[0] == pre {
							ok = true
						}
					}
					if !ok {
						t.Errorf("%s:%d: %s con il prefisso '%s' senza titolo in prefissiFileUndo", f, n+1, nome, mm[1])
					}
					continue
				}
				t.Errorf("%s:%d: %s: non riconosco l'etichetta %q (usa un testo 'a-b' o ('prefisso-' + ...))", f, n+1, nome, a)
			}
		}
	}
	if viste < 50 {
		t.Fatalf("trovate solo %d etichette: il controllo non legge più gli script", viste)
	}
	// I titoli e i prefissi sono tradotti in tutte le lingue.
	for _, l := range []string{"en", "de", "fr", "es"} {
		b, err := os.ReadFile(filepath.Join("i18n", l+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var d struct {
			Go map[string]string `json:"go"`
		}
		if err := json.Unmarshal(b, &d); err != nil {
			t.Fatal(err)
		}
		for _, v := range titoliFileUndo {
			if d.Go[v] == "" {
				t.Errorf("%s.json: manca la traduzione del titolo %q", l, v)
			}
		}
		for _, q := range prefissiFileUndo {
			if d.Go[q[1]] == "" {
				t.Errorf("%s.json: manca la traduzione del prefisso %q", l, q[1])
			}
		}
	}
}
