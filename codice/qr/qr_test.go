package qr

import (
	"bytes"
	"image/png"
	"os"
	"strings"
	"testing"
)

// leggi è un piccolo lettore di prova: rifà al contrario quello che fa Codifica (formato,
// maschera, zig-zag, blocchi) e controlla la correzione degli errori. Così il test non si fida
// del codice che controlla.
func leggi(t *testing.T, c *Codice) []byte {
	t.Helper()
	n := c.Lato
	// 1) formato: le due copie devono dire la stessa cosa e corrispondere a livello e maschera
	var f1, f2 int
	for i := 0; i <= 5; i++ {
		f1 |= b2i(c.Nero(8, i)) << uint(i)
	}
	f1 |= b2i(c.Nero(8, 7)) << 6
	f1 |= b2i(c.Nero(8, 8)) << 7
	f1 |= b2i(c.Nero(7, 8)) << 8
	for i := 9; i < 15; i++ {
		f1 |= b2i(c.Nero(14-i, 8)) << uint(i)
	}
	for i := 0; i < 8; i++ {
		f2 |= b2i(c.Nero(n-1-i, 8)) << uint(i)
	}
	for i := 8; i < 15; i++ {
		f2 |= b2i(c.Nero(8, n-15+i)) << uint(i)
	}
	if f1 != f2 {
		t.Fatalf("le due copie del formato sono diverse: %015b %015b", f1, f2)
	}
	trovato := false
	for _, l := range []Livello{L, M} {
		for m := 0; m < 8; m++ {
			if bitFormato(l, m) == f1 {
				if l != c.Livello || m != c.Maschera {
					t.Fatalf("formato letto %v/%d, atteso %v/%d", l, m, c.Livello, c.Maschera)
				}
				trovato = true
			}
		}
	}
	if !trovato {
		t.Fatalf("formato non valido: %015b", f1)
	}
	if !c.Nero(8, n-8) {
		t.Fatal("manca il quadratino nero fisso")
	}
	// 2) mirini al loro posto
	for _, p := range [][2]int{{0, 0}, {n - 7, 0}, {0, n - 7}} {
		for dy := 0; dy < 7; dy++ {
			for dx := 0; dx < 7; dx++ {
				d := max(abs(dx-3), abs(dy-3))
				if c.Nero(p[0]+dx, p[1]+dy) != (d != 2) {
					t.Fatalf("mirino rovinato in %d,%d", p[0]+dx, p[1]+dy)
				}
			}
		}
	}
	// 3) bit dei dati a zig-zag, togliendo la maschera
	var bits []bool
	for destra := n - 1; destra >= 1; destra -= 2 {
		if destra == 6 {
			destra = 5
		}
		for vert := 0; vert < n; vert++ {
			for j := 0; j < 2; j++ {
				x := destra - j
				y := vert
				if (destra+1)&2 == 0 {
					y = n - 1 - vert
				}
				if c.funzione[y][x] {
					continue
				}
				bits = append(bits, c.Nero(x, y) != condMaschera(c.Maschera, x, y))
			}
		}
	}
	tb := tab[c.Livello][c.Versione]
	var blocchiN []int
	for _, g := range tb.gruppi {
		for i := 0; i < g.n; i++ {
			blocchiN = append(blocchiN, g.dati)
		}
	}
	tot := 0
	for _, d := range blocchiN {
		tot += d + tb.ecc
	}
	if len(bits)/8 < tot {
		t.Fatalf("troppo pochi bit: %d per %d byte", len(bits), tot)
	}
	parole := make([]byte, tot)
	for i := range parole {
		for j := 0; j < 8; j++ {
			parole[i] <<= 1
			if bits[i*8+j] {
				parole[i] |= 1
			}
		}
	}
	// 4) blocchi mescolati: li rimetto in fila
	blocchi := make([][]byte, len(blocchiN))
	k := 0
	maxD := blocchiN[len(blocchiN)-1]
	for i := 0; i < maxD; i++ {
		for b, d := range blocchiN {
			if i < d {
				blocchi[b] = append(blocchi[b], parole[k])
				k++
			}
		}
	}
	for i := 0; i < tb.ecc; i++ {
		for b := range blocchi {
			blocchi[b] = append(blocchi[b], parole[k])
			k++
		}
	}
	// 5) sindromi: con dati e correzione giusti valgono tutte zero
	var dati []byte
	for b, bl := range blocchi {
		for i := 0; i < tb.ecc; i++ {
			s := 0
			for _, x := range bl {
				s = gfMul(s, gfExp[i]) ^ int(x)
			}
			if s != 0 {
				t.Fatalf("blocco %d: sindrome %d non zero", b, i)
			}
		}
		dati = append(dati, bl[:blocchiN[b]]...)
	}
	// 6) modo byte e lunghezza
	var bb []bool
	for _, x := range dati {
		for j := 7; j >= 0; j-- {
			bb = append(bb, (x>>uint(j))&1 == 1)
		}
	}
	num := func(da, n int) int {
		v := 0
		for i := 0; i < n; i++ {
			v = v<<1 | b2i(bb[da+i])
		}
		return v
	}
	if num(0, 4) != 4 {
		t.Fatalf("modo %d, atteso 4 (byte)", num(0, 4))
	}
	lb := 8
	if c.Versione >= 10 {
		lb = 16
	}
	lun := num(4, lb)
	out := make([]byte, lun)
	for i := range out {
		out[i] = byte(num(4+lb+8*i, 8))
	}
	return out
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestCodificaRilettura(t *testing.T) {
	prove := []string{
		"",
		"A",
		"Tasso",
		"http://192.168.1.23:47474/?k=Qm9zY28gZGVsIHRhc3NvIGNoZSBzaSBhcnJhbXBpY2E",
		"http://172.31.255.254:47479/?k=" + strings.Repeat("x", 43),
		strings.Repeat("0123456789", 21),
	}
	for _, l := range []Livello{L, M} {
		for _, s := range prove {
			c, err := Codifica([]byte(s), l)
			if err != nil {
				t.Fatalf("%q: %v", s, err)
			}
			if c.Lato != 17+4*c.Versione {
				t.Fatalf("lato %d per versione %d", c.Lato, c.Versione)
			}
			if got := leggi(t, c); string(got) != s {
				t.Fatalf("riletto %q, atteso %q (v%d)", got, s, c.Versione)
			}
		}
	}
}

// Ogni versione e ogni maschera, non solo quella scelta.
func TestTutteLeVersioniEMaschere(t *testing.T) {
	for _, l := range []Livello{L, M} {
		for v := 1; v <= MaxVersione; v++ {
			s := bytes.Repeat([]byte{'a' + byte(v)}, Capacita(v, l))
			c, err := Codifica(s, l)
			if err != nil {
				t.Fatal(err)
			}
			if c.Versione != v {
				t.Fatalf("%d byte con %v: versione %d, attesa %d", len(s), l, c.Versione, v)
			}
			for m := 0; m < 8; m++ {
				c.applicaMaschera(c.Maschera)
				c.Maschera = m
				c.applicaMaschera(m)
				c.disegnaFormato(m)
				if got := leggi(t, c); !bytes.Equal(got, s) {
					t.Fatalf("v%d maschera %d: riletto male", v, m)
				}
			}
		}
	}
}

// Valori della norma: capacità in byte (tabella 7) e un formato noto.
func TestCapacitaEFormato(t *testing.T) {
	att := map[Livello][]int{
		L: {0, 17, 32, 53, 78, 106, 134, 154, 192, 230, 271},
		M: {0, 14, 26, 42, 62, 84, 106, 122, 152, 180, 213},
	}
	for l, cap := range att {
		for v := 1; v <= MaxVersione; v++ {
			if Capacita(v, l) != cap[v] {
				t.Errorf("capacità v%d %v = %d, attesa %d", v, l, Capacita(v, l), cap[v])
			}
		}
	}
	// M con maschera 0: 101010000010010 (esempio della norma, allegato C)
	if bitFormato(M, 0) != 0x5412 {
		t.Errorf("formato M/0 = %015b", bitFormato(M, 0))
	}
	if bitFormato(L, 4) != 0b110011000101111 {
		t.Errorf("formato L/4 = %015b", bitFormato(L, 4))
	}
	if _, err := Codifica(make([]byte, 300), M); err != ErrTroppoLungo {
		t.Errorf("300 byte: errore %v, atteso ErrTroppoLungo", err)
	}
}

// Esempio della norma (allegato I): "01234567" in M ha la correzione nota... qui in byte mode il
// controllo delle sindromi copre lo stesso. Un caso noto di Reed-Solomon: "HELLO WORLD" v1-M.
func TestReedSolomonNoto(t *testing.T) {
	dati := []byte{32, 91, 11, 120, 209, 114, 220, 77, 67, 64, 236, 17, 236, 17, 236, 17}
	att := []byte{196, 35, 39, 119, 235, 215, 231, 226, 93, 23}
	if got := resto(dati, 10); !bytes.Equal(got, att) {
		t.Fatalf("Reed-Solomon %v, atteso %v", got, att)
	}
}

func TestImmagineESVG(t *testing.T) {
	c, err := Codifica([]byte("http://192.168.1.2:47474/?k=abc"), M)
	if err != nil {
		t.Fatal(err)
	}
	img := c.Immagine(5)
	if img.Bounds().Dx() != (c.Lato+8)*5 {
		t.Fatalf("immagine larga %d", img.Bounds().Dx())
	}
	if img.GrayAt(0, 0).Y != 255 || img.GrayAt(4*5, 4*5).Y != 0 {
		t.Fatal("bordo bianco o mirino sbagliati")
	}
	svg := c.SVG()
	if !strings.HasPrefix(svg, "<svg") || !strings.Contains(svg, `viewBox="0 0 `) || strings.Count(svg, "M") < 20 {
		t.Fatalf("SVG strano: %.80s", svg)
	}
	// QR_PNG=percorso: salva il PNG per provarlo con un lettore vero (cv2 in Python)
	if p := os.Getenv("QR_PNG"); p != "" {
		testo := os.Getenv("QR_TESTO")
		if testo == "" {
			testo = "http://192.168.1.23:47474/?k=Qm9zY28gZGVsIHRhc3NvIGNoZSBzaSBhcnJhbXBpY2E"
		}
		c, _ := Codifica([]byte(testo), M)
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, c.Immagine(8)); err != nil {
			t.Fatal(err)
		}
	}
}
