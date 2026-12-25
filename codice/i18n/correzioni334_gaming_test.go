package i18n

import (
	"strings"
	"testing"
)

// 3.3.4, correzioni della parte Gaming: le frasi nuove ci sono nel codice e in tutte le lingue.
var c334FrasiGaming = map[string]string{
	"• Non riesco a salvare questa regolazione: il disco è pieno. Le modifiche sono fatte, ma se chiudi Tasso non le ricorda: libera spazio e premi di nuovo Applica.":         "../gametune.go",
	"A scelta, spenta di base: passerebbe sopra a quello che hai scelto nel pannello NVIDIA o AMD per i tuoi giochi. La scegli tu, gioco per gioco, con \"Regola con Tasso\".": "../ottimizza/motore.go",
	"La modalità del PC non era più quella del tuo profilo: rimessa.":                                    "../gameprofile.go",
	"La scheda video è molto calda":                                                                      "../fpscheck.go",
	"Non ho visto rallentamenti, ma vicino al suo limite può abbassare la sua velocità per proteggersi.": "../fpscheck.go",
	"Serve a non farla arrivare a rallentare.":                                                           "../fpscheck.go",
}

func TestC334FrasiGamingTradotte(t *testing.T) {
	for f, file := range c334FrasiGaming {
		if !strings.Contains(leggiFile(t, file), `"`+strings.ReplaceAll(f, `"`, `\"`)+`"`) {
			t.Errorf("%s: manca la frase %q", file, f)
		}
	}
	for _, l := range append([]string{"en"}, lingue...) {
		d := leggi(t, l)
		for f := range c334FrasiGaming {
			v := d["go"][f]
			if v == "" || v == f {
				t.Errorf("%s.json/go: manca la traduzione di %q", l, f)
			}
			if l == "fr" && strings.Contains(f, ": ") && !strings.Contains(v, "\u00a0:") {
				t.Errorf("fr.json: spazio non separabile prima dei due punti: %q", v)
			}
			// mai promettere più FPS
			if low := strings.ToLower(v); strings.Contains(low, "fps") {
				t.Errorf("%s.json: la frase parla di FPS: %q", l, v)
			}
		}
	}
}
