package galleria

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func scrivi(t *testing.T, p string, eta time.Duration) {
	os.WriteFile(p, []byte("x"), 0o644)
	m := time.Now().Add(-eta)
	os.Chtimes(p, m, m)
}

func TestElencoPreferitePulizia(t *testing.T) {
	d := t.TempDir()
	scrivi(t, filepath.Join(d, "witcher3 2026-11-27 21-42-05.mp4"), time.Hour)
	scrivi(t, filepath.Join(d, "Tasso Cattura 2026-11-27 21-40-00.png"), 2*time.Hour)
	scrivi(t, filepath.Join(d, "vecchia 2026-10-01 10-00-00 (2).mp4"), 40*24*time.Hour)
	scrivi(t, filepath.Join(d, "tenuta 2026-10-01 10-00-00.png"), 40*24*time.Hour)
	scrivi(t, filepath.Join(d, "note.txt"), 0)
	os.MkdirAll(filepath.Join(d, Nascosta), 0o755)
	l := Elenco(d)
	if len(l) != 4 || l[0].Gioco != "witcher3" || l[0].Tipo != "clip" || l[1].Tipo != "foto" || l[1].Gioco != "Tasso Cattura" || l[2].Gioco == "" {
		t.Fatalf("%+v", l)
	}
	if err := Preferita(filepath.Join(d, "tenuta 2026-10-01 10-00-00.png"), true); err != nil {
		t.Fatal(err)
	}
	p := DaPulire(d, 30, time.Now())
	if len(p) != 1 || !strings.Contains(p[0], "vecchia") {
		t.Fatalf("da pulire: %v", p)
	}
	if DaPulire(d, 0, time.Now()) != nil {
		t.Fatal("pulizia spenta")
	}
	Preferita(filepath.Join(d, "tenuta 2026-10-01 10-00-00.png"), false)
	if len(DaPulire(d, 30, time.Now())) != 2 {
		t.Fatal("tolta la stella")
	}
}

func TestMiniature(t *testing.T) {
	d := t.TempDir()
	im := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	for i := range im.Pix {
		im.Pix[i] = 200
	}
	im.Set(0, 0, color.RGBA{1, 2, 3, 255})
	f, _ := os.Create(filepath.Join(d, "a.png"))
	png.Encode(f, im)
	f.Close()
	u := Miniatura(filepath.Join(d, "a.png"))
	if !strings.HasPrefix(u, "data:image/png;base64,") {
		t.Fatal("miniatura foto")
	}
	clip := filepath.Join(d, "c.mp4")
	os.WriteFile(clip, []byte("x"), 0o644)
	if Miniatura(clip) != "" {
		t.Fatal("senza miniatura salvata deve essere vuota")
	}
	if err := SalvaMiniatura(filepath.Join(d, "c2.mp4"), im); err != nil {
		t.Fatal(err)
	}
	if Miniatura(filepath.Join(d, "c2.mp4")) == "" {
		t.Fatal("miniatura clip")
	}
	if r := Riduci(im, 480).Bounds(); r.Dx() != 480 || r.Dy() != 270 {
		t.Fatal(r)
	}
}
