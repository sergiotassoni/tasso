package i18n

import (
	"strings"
	"testing"
)

// fin331-04: in tedesco le virgolette sono „…“ (come negli altri 228 testi), mai quelle francesi « ».
func TestTedescoSenzaVirgoletteFrancesi(t *testing.T) {
	for sez, testi := range leggi(t, "de") {
		for k, v := range testi {
			if strings.ContainsAny(v, "«»") {
				t.Errorf("de.json, %s %q: usa „…“ invece di « »: %q", sez, k, v)
			}
		}
	}
}
