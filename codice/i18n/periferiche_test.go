package i18n

import (
	"regexp"
	"strings"
	"testing"

	"tasso/perif"
)

// 3.3.2 "Una periferica non va" (perif/): ogni frase dello script (anche le spiegazioni dei codici
// d'errore) e ogni classe di driver del riquadro Programmi è tradotta in tutte le lingue.
func TestPerifericheTradotte(t *testing.T) {
	var righe []string
	for _, r := range strings.Split(perif.DevicesScript(), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(r), "#") { // i commenti non arrivano mai a schermo
			righe = append(righe, r)
		}
	}
	lettere := regexp.MustCompile(`[a-zà-ù]{3} `)
	var frasi []string
	for _, m := range regexp.MustCompile(`'((?:[^']|'')*)'`).FindAllStringSubmatch(strings.Join(righe, "\n"), -1) {
		if k := strings.ReplaceAll(m[1], "''", "'"); lettere.MatchString(k) && !strings.ContainsAny(k, `\$|/`) {
			frasi = append(frasi, k)
		}
	}
	for _, c := range perif.Codici {
		frasi = append(frasi, c.Testo)
	}
	if len(frasi) < 35 {
		t.Fatalf("trovate solo %d frasi: %q", len(frasi), frasi)
	}
	for _, l := range append([]string{"en"}, lingue...) {
		d := leggi(t, l)
		for _, f := range frasi {
			if strings.TrimSpace(d["ps"][f]) == "" {
				t.Errorf("%s.json/ps: manca %q", l, f)
			}
		}
		for _, c := range perif.ClassiNomi() {
			if d["ui"][c] == "" && c != "USB" && c != "Bluetooth" && c != "Monitor" { // uguali in tutte le lingue
				t.Errorf("%s.json/ui: manca la classe %q", l, c)
			}
		}
	}
}
