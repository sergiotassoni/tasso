package testi

import (
	"regexp"
	"strings"
	"testing"
)

func TestTutteLeLingueComplete(t *testing.T) {
	d := Tutti()
	it := d["it"]
	if len(it) < 100 {
		t.Fatalf("poche chiavi: %d", len(it))
	}
	segnaposto := regexp.MustCompile(`\{[a-z]\}`)
	for _, l := range Lingue {
		for k, v := range it {
			x, ok := d[l][k]
			if !ok || strings.TrimSpace(x) == "" {
				t.Errorf("%s: manca %s", l, k)
				continue
			}
			// gli stessi segnaposto ({s}, {k}, {d}, {n}...) in ogni lingua
			if a, b := segnaposto.FindAllString(v, -1), segnaposto.FindAllString(x, -1); strings.Join(a, "") != strings.Join(b, "") {
				t.Errorf("%s/%s: segnaposto %v invece di %v", l, k, b, a)
			}
		}
		if len(d[l]) != len(it) {
			t.Errorf("%s: %d chiavi invece di %d", l, len(d[l]), len(it))
		}
	}
}

func TestNomiSoloTasso(t *testing.T) {
	// nessun nome di server o di altri programmi di cattura nei testi
	vietati := []string{"OBS", "ShadowPlay", "Medal", "Outplayed", "Xbox Game Bar", "NVIDIA", "AMD ", "Intel", "SergioServer", ".it/", "http"}
	for l, m := range Tutti() {
		for k, v := range m {
			for _, x := range vietati {
				if strings.Contains(v, x) {
					t.Errorf("%s/%s contiene %q", l, k, x)
				}
			}
		}
	}
}

func TestScegli(t *testing.T) {
	if Scegli("pt-BR") != "pt" || Scegli("ja", "de-DE") != "de" || Scegli("xx") != "en" {
		t.Fatal("Scegli")
	}
	if T("fr", "salva") != "Enregistrer" || T("zz", "salva") != "Save" || T("it", "nessuna") != "nessuna" {
		t.Fatal("T")
	}
}
