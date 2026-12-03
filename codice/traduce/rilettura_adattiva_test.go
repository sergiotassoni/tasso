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

// la soglia adattiva tiene le lettere chiare anche dove lo sfondo passa da scuro a chiaro
func TestBinarizzaAdattiva(t *testing.T) {
	g := image.NewGray(image.Rect(0, 0, 200, 40))
	for y := 0; y < 40; y++ {
		for x := 0; x < 200; x++ {
			g.Pix[y*g.Stride+x] = uint8(20 + x*150/200) // sfondo da 20 a 170
		}
	}
	// "lettere": aste chiare (sempre 60 sopra lo sfondo) ogni 10 pixel
	for x := 5; x < 195; x += 10 {
		for y := 10; y < 30; y++ {
			for k := 0; k < 3; k++ {
				g.Pix[y*g.Stride+x+k] += 60
			}
		}
	}
	b := binarizzaAdattiva(g, 41, true)
	nere, sbagliate := 0, 0
	for x := 5; x < 195; x += 10 {
		if b.GrayAt(x+1, 20).Y == 0 {
			nere++
		}
		if b.GrayAt(x+6, 20).Y == 0 { // tra due aste: sfondo
			sbagliate++
		}
	}
	if nere < 18 || sbagliate > 1 {
		t.Errorf("aste nere %d su 19, sfondo preso per lettere %d", nere, sbagliate)
	}
	if b.GrayAt(100, 2).Y != 255 {
		t.Error("lo sfondo liscio sopra le lettere deve restare bianco")
	}
}
