package colore

import (
	"bytes"
	"image/png"
	"testing"
)

func bgra(larg, alt int, b, g, r byte) []byte {
	s := make([]byte, larg*alt*4)
	for i := 0; i < len(s); i += 4 {
		s[i], s[i+1], s[i+2], s[i+3] = b, g, r, 255
	}
	return s
}

func TestNV12Colori(t *testing.T) {
	casi := []struct {
		nome    string
		b, g, r byte
		y, u, v int
	}{
		{"nero", 0, 0, 0, 16, 128, 128},
		{"bianco", 255, 255, 255, 235, 128, 128},
		{"rosso", 0, 0, 255, 63, 102, 240},
		{"verde", 0, 255, 0, 173, 42, 26},
		{"blu", 255, 0, 0, 32, 240, 118},
	}
	for _, c := range casi {
		d := make([]byte, 16*8*3/2)
		NV12(d, bgra(16, 8, c.b, c.g, c.r), 16, 8, 64)
		vic := func(a, b int) bool { return a-b <= 2 && b-a <= 2 }
		if !vic(int(d[0]), c.y) || !vic(int(d[16*8]), c.u) || !vic(int(d[16*8+1]), c.v) {
			t.Errorf("%s: Y=%d U=%d V=%d (attesi %d %d %d)", c.nome, d[0], d[128], d[129], c.y, c.u, c.v)
		}
	}
}

func TestNV12PassoEParti(t *testing.T) {
	// righe con passo più largo dell'immagine (come le dà la GPU) e altezza dispari tra le parti
	larg, alt, passo := 34, 22, 34*4+24
	s := make([]byte, passo*alt)
	for r := 0; r < alt; r++ {
		for x := 0; x < larg; x++ {
			s[r*passo+x*4+1] = byte(r * 10)
		}
	}
	d := make([]byte, larg*alt*3/2)
	NV12(d, s, larg, alt, passo)
	for r := 0; r < alt; r++ {
		if want := luma(0, r*10, 0); d[r*larg+5] != want {
			t.Fatalf("riga %d: %d invece di %d", r, d[r*larg+5], want)
		}
	}
}

func TestPNG(t *testing.T) {
	var b bytes.Buffer
	if err := PNG(&b, bgra(10, 6, 10, 20, 30), 10, 6, 40); err != nil {
		t.Fatal(err)
	}
	im, err := png.Decode(&b)
	if err != nil {
		t.Fatal(err)
	}
	r, g, bl, _ := im.At(3, 3).RGBA()
	if r>>8 != 30 || g>>8 != 20 || bl>>8 != 10 {
		t.Fatalf("colore %d %d %d", r>>8, g>>8, bl>>8)
	}
}

func BenchmarkNV12_1080p(b *testing.B) {
	s := bgra(1920, 1080, 1, 2, 3)
	d := make([]byte, 1920*1080*3/2)
	for i := 0; i < b.N; i++ {
		NV12(d, s, 1920, 1080, 1920*4)
	}
}

func TestScalaEMisura(t *testing.T) {
	if l, a := Misura(2560, 1440, "alta"); l != 1920 || a != 1080 {
		t.Fatal(l, a)
	}
	if l, a := Misura(1920, 1080, "massima"); l != 1920 || a != 1080 {
		t.Fatal(l, a)
	}
	if l, a := Misura(1366, 768, "normale"); l != 1280 || a != 720 {
		t.Fatal(l, a)
	}
	if l, a := Misura(1280, 720, "alta"); l != 1280 || a != 720 {
		t.Fatal(l, a)
	}
	// schermo 64x32 bianco con metà sinistra nera -> 32x16: la metà sinistra resta nera
	sl, sa := 64, 32
	s := bgra(sl, sa, 255, 255, 255)
	for r := 0; r < sa; r++ {
		for x := 0; x < sl/2; x++ {
			copy(s[(r*sl+x)*4:], []byte{0, 0, 0, 255})
		}
	}
	d := make([]byte, 32*16*3/2)
	NV12Scala(d, s, sl, sa, sl*4, 32, 16)
	if d[5*32+2] != 16 || d[5*32+29] != 235 {
		t.Fatalf("sinistra %d destra %d", d[5*32+2], d[5*32+29])
	}
}
