package traduce

// Banco della quarta preparazione della seconda lettura (0.17): per ogni ritaglio PNG della
// cartella TASSO_RITAGLI scrive le preparazioni (v0 grigio con contrasto, v1 rovesciato, v2 solo
// le lettere, v3 soglia adattiva) in TASSO_RITAGLI_OUT, da far leggere a un OCR fuori dal test.

import (
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBancoPreparazioniRiga(t *testing.T) {
	dir, out := os.Getenv("TASSO_RITAGLI"), os.Getenv("TASSO_RITAGLI_OUT")
	if dir == "" || out == "" {
		t.Skip("TASSO_RITAGLI non impostato")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.png"))
	for _, f := range files {
		rit, err := apriImmagineRGBA(f)
		if err != nil {
			t.Fatal(err)
		}
		h := rit.Bounds().Dy()
		k := clamp(int(48/float64(h)*1.6+0.99), 2, 4) // il ritaglio ha il margine: lettere ~ h/1.6
		vv := variantiRiga(rit, k)
		vv = append(vv, varianteAdattiva(rit, k))
		nome := strings.TrimSuffix(filepath.Base(f), ".png")
		for i, v := range vv {
			fo, err := os.Create(filepath.Join(out, nome+"-v"+string(rune('0'+i))+".png"))
			if err != nil {
				t.Fatal(err)
			}
			png.Encode(fo, v)
			fo.Close()
		}
	}
}

var _ image.Image

// TestBancoSceltaLettura: con le letture dell'OCR esterno (TASSO_LETTURE: {"ritaglio": {"0": "...",
// ...}}) sceglie la lettura migliore come fa la seconda lettura, con 3 e con 4 preparazioni, e
// scrive le scelte in TASSO_SCELTE.
func TestBancoSceltaLettura(t *testing.T) {
	in, out := os.Getenv("TASSO_LETTURE"), os.Getenv("TASSO_SCELTE")
	if in == "" || out == "" {
		t.Skip("TASSO_LETTURE non impostato")
	}
	b, err := os.ReadFile(in)
	if err != nil {
		t.Fatal(err)
	}
	var letture map[string]map[string]string
	if err := json.Unmarshal(b, &letture); err != nil {
		t.Fatal(err)
	}
	scelte := map[string][2]string{}
	for nome, v := range letture {
		tre := []string{v["0"], v["1"], v["2"]}
		quattro := append(append([]string(nil), tre...), v["3"])
		scelte[nome] = [2]string{tre[migliorLettura(tre)], quattro[migliorLettura(quattro)]}
	}
	j, _ := json.Marshal(scelte)
	os.WriteFile(out, j, 0o644)
}
