// Package qr: codice QR scritto in Go puro, senza librerie esterne (Tasso Telecomando: l'indirizzo
// con la chiave segreta da inquadrare col telefono).
//
// Fa solo quello che serve a Tasso: modalità "byte" (va bene per un indirizzo web), correzione
// degli errori L o M, versioni da 1 a 10 (fino a 271 byte con L, 213 con M: un indirizzo di Tasso
// ne usa circa 80). La maschera si sceglie come dice la norma (ISO/IEC 18004): si provano tutte e
// otto e si tiene quella con meno "penalità".
package qr

import (
	"errors"
	"image"
	"image/color"
	"strconv"
	"strings"
)

// Livello di correzione degli errori.
type Livello int

const (
	L Livello = iota // circa 7% del codice si può rovinare
	M                // circa 15%
)

// Codice: la griglia di quadratini (vero = nero), senza il bordo bianco.
type Codice struct {
	Versione int
	Livello  Livello
	Maschera int
	Lato     int
	moduli   [][]bool
	funzione [][]bool // i quadratini fissi (mirini, righe di tempo...): la maschera non li tocca
}

// Nero: il quadratino in colonna x, riga y è nero.
func (c *Codice) Nero(x, y int) bool {
	if x < 0 || y < 0 || x >= c.Lato || y >= c.Lato {
		return false
	}
	return c.moduli[y][x]
}

// blocchi: per ogni versione (1..10) e livello, i codici di correzione per blocco e i gruppi di
// blocchi (quanti blocchi, quanti byte di dati ciascuno). Tabella 9 della norma.
type gruppo struct{ n, dati int }

type tabella struct {
	ecc     int
	gruppi  []gruppo
	allinea []int // centri dei quadrati di allineamento
}

var tab = map[Livello][11]tabella{
	L: {
		{},
		{7, []gruppo{{1, 19}}, nil},
		{10, []gruppo{{1, 34}}, []int{6, 18}},
		{15, []gruppo{{1, 55}}, []int{6, 22}},
		{20, []gruppo{{1, 80}}, []int{6, 26}},
		{26, []gruppo{{1, 108}}, []int{6, 30}},
		{18, []gruppo{{2, 68}}, []int{6, 34}},
		{20, []gruppo{{2, 78}}, []int{6, 22, 38}},
		{24, []gruppo{{2, 97}}, []int{6, 24, 42}},
		{30, []gruppo{{2, 116}}, []int{6, 26, 46}},
		{18, []gruppo{{2, 68}, {2, 69}}, []int{6, 28, 50}},
	},
	M: {
		{},
		{10, []gruppo{{1, 16}}, nil},
		{16, []gruppo{{1, 28}}, []int{6, 18}},
		{26, []gruppo{{1, 44}}, []int{6, 22}},
		{18, []gruppo{{2, 32}}, []int{6, 26}},
		{24, []gruppo{{2, 43}}, []int{6, 30}},
		{16, []gruppo{{4, 27}}, []int{6, 34}},
		{18, []gruppo{{4, 31}}, []int{6, 22, 38}},
		{22, []gruppo{{2, 38}, {2, 39}}, []int{6, 24, 42}},
		{22, []gruppo{{3, 36}, {2, 37}}, []int{6, 26, 46}},
		{26, []gruppo{{4, 43}, {1, 44}}, []int{6, 28, 50}},
	},
}

// MaxVersione: la versione più grande che questo pacchetto sa fare.
const MaxVersione = 10

// datiTotali: i byte di dati (senza correzione) di una versione.
func datiTotali(v int, l Livello) int {
	n := 0
	for _, g := range tab[l][v].gruppi {
		n += g.n * g.dati
	}
	return n
}

// Capacita: quanti byte entrano in modalità byte (4 bit di modo + lunghezza a 8 bit fino alla 9,
// a 16 bit dalla 10).
func Capacita(v int, l Livello) int {
	bitLung := 8
	if v >= 10 {
		bitLung = 16
	}
	return (datiTotali(v, l)*8 - 4 - bitLung) / 8
}

// ErrTroppoLungo: il testo non entra nemmeno nella versione più grande.
var ErrTroppoLungo = errors.New("qr: testo troppo lungo")

// Codifica fa il codice QR più piccolo che contiene i byte dati, col livello chiesto.
func Codifica(dati []byte, l Livello) (*Codice, error) {
	if l != L && l != M {
		return nil, errors.New("qr: livello non previsto")
	}
	v := 1
	for ; v <= MaxVersione; v++ {
		if len(dati) <= Capacita(v, l) {
			break
		}
	}
	if v > MaxVersione {
		return nil, ErrTroppoLungo
	}
	cw := paroleDati(dati, v, l)
	tutte := conCorrezione(cw, v, l)
	c := nuovo(v, l)
	c.disegnaFissi()
	c.disegnaDati(tutte)
	// la maschera con meno penalità
	migliore, minPen := 0, -1
	for m := 0; m < 8; m++ {
		c.applicaMaschera(m)
		c.disegnaFormato(m)
		p := c.penalita()
		if minPen < 0 || p < minPen {
			migliore, minPen = m, p
		}
		c.applicaMaschera(m) // XOR: la seconda volta la toglie
	}
	c.Maschera = migliore
	c.applicaMaschera(migliore)
	c.disegnaFormato(migliore)
	return c, nil
}

// ---------------------------------------------------------------- dati e correzione degli errori

type bitBuf struct{ b []bool }

func (bb *bitBuf) metti(val uint32, n int) {
	for i := n - 1; i >= 0; i-- {
		bb.b = append(bb.b, (val>>uint(i))&1 == 1)
	}
}

// paroleDati: modo byte, lunghezza, i byte, fine, poi riempimento con 0xEC 0x11.
func paroleDati(dati []byte, v int, l Livello) []byte {
	capBit := datiTotali(v, l) * 8
	var bb bitBuf
	bb.metti(0x4, 4)
	if v >= 10 {
		bb.metti(uint32(len(dati)), 16)
	} else {
		bb.metti(uint32(len(dati)), 8)
	}
	for _, x := range dati {
		bb.metti(uint32(x), 8)
	}
	// terminatore: fino a 4 zeri
	t := capBit - len(bb.b)
	if t > 4 {
		t = 4
	}
	bb.metti(0, t)
	for len(bb.b)%8 != 0 {
		bb.b = append(bb.b, false)
	}
	out := make([]byte, 0, capBit/8)
	for i := 0; i < len(bb.b); i += 8 {
		var x byte
		for j := 0; j < 8; j++ {
			x <<= 1
			if bb.b[i+j] {
				x |= 1
			}
		}
		out = append(out, x)
	}
	for p := 0; len(out) < capBit/8; p++ {
		if p%2 == 0 {
			out = append(out, 0xEC)
		} else {
			out = append(out, 0x11)
		}
	}
	return out
}

// Campo di Galois GF(256) con il polinomio 0x11D (quello dei codici QR).
var gfExp, gfLog [512]int

func init() {
	x := 1
	for i := 0; i < 255; i++ {
		gfExp[i] = x
		gfLog[x] = i
		x <<= 1
		if x&0x100 != 0 {
			x ^= 0x11D
		}
	}
	for i := 255; i < 512; i++ {
		gfExp[i] = gfExp[i-255]
	}
}

func gfMul(a, b int) int {
	if a == 0 || b == 0 {
		return 0
	}
	return gfExp[gfLog[a]+gfLog[b]]
}

// generatore: il polinomio (x - a^0)(x - a^1)...(x - a^(n-1)), coefficienti dal grado più alto
// (il primo, 1, è sottinteso).
func generatore(n int) []int {
	g := []int{1}
	for i := 0; i < n; i++ {
		ng := make([]int, len(g)+1)
		for j, c := range g {
			ng[j] ^= c
			ng[j+1] ^= gfMul(c, gfExp[i])
		}
		g = ng
	}
	return g[1:]
}

// resto: i byte di correzione Reed-Solomon dei dati.
func resto(dati []byte, n int) []byte {
	g := generatore(n)
	r := make([]int, n)
	for _, d := range dati {
		f := int(d) ^ r[0]
		copy(r, r[1:])
		r[n-1] = 0
		for i := 0; i < n; i++ {
			r[i] ^= gfMul(g[i], f)
		}
	}
	out := make([]byte, n)
	for i, x := range r {
		out[i] = byte(x)
	}
	return out
}

// conCorrezione divide i dati in blocchi, aggiunge la correzione e mescola i blocchi come vuole
// la norma (prima il 1° byte di ogni blocco, poi il 2°...).
func conCorrezione(cw []byte, v int, l Livello) []byte {
	t := tab[l][v]
	var blocchi, ecc [][]byte
	pos := 0
	for _, g := range t.gruppi {
		for i := 0; i < g.n; i++ {
			b := cw[pos : pos+g.dati]
			pos += g.dati
			blocchi = append(blocchi, b)
			ecc = append(ecc, resto(b, t.ecc))
		}
	}
	maxDati := 0
	for _, b := range blocchi {
		if len(b) > maxDati {
			maxDati = len(b)
		}
	}
	var out []byte
	for i := 0; i < maxDati; i++ {
		for _, b := range blocchi {
			if i < len(b) {
				out = append(out, b[i])
			}
		}
	}
	for i := 0; i < t.ecc; i++ {
		for _, e := range ecc {
			out = append(out, e[i])
		}
	}
	return out
}

// ---------------------------------------------------------------- disegno della griglia

func nuovo(v int, l Livello) *Codice {
	lato := 17 + 4*v
	c := &Codice{Versione: v, Livello: l, Lato: lato}
	c.moduli = make([][]bool, lato)
	c.funzione = make([][]bool, lato)
	for i := range c.moduli {
		c.moduli[i] = make([]bool, lato)
		c.funzione[i] = make([]bool, lato)
	}
	return c
}

func (c *Codice) fisso(x, y int, nero bool) {
	c.moduli[y][x] = nero
	c.funzione[y][x] = true
}

func (c *Codice) disegnaFissi() {
	n := c.Lato
	// righe di tempo
	for i := 0; i < n; i++ {
		c.fisso(6, i, i%2 == 0)
		c.fisso(i, 6, i%2 == 0)
	}
	// i tre mirini con il loro bordo bianco
	for _, p := range [][2]int{{3, 3}, {n - 4, 3}, {3, n - 4}} {
		for dy := -4; dy <= 4; dy++ {
			for dx := -4; dx <= 4; dx++ {
				x, y := p[0]+dx, p[1]+dy
				if x < 0 || y < 0 || x >= n || y >= n {
					continue
				}
				d := max(abs(dx), abs(dy))
				c.fisso(x, y, d != 2 && d != 4)
			}
		}
	}
	// quadrati di allineamento (non sopra i mirini)
	al := tab[c.Livello][c.Versione].allinea
	for i, ay := range al {
		for j, ax := range al {
			if (i == 0 && j == 0) || (i == 0 && j == len(al)-1) || (i == len(al)-1 && j == 0) {
				continue
			}
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					c.fisso(ax+dx, ay+dy, max(abs(dx), abs(dy)) != 1)
				}
			}
		}
	}
	// posto del formato (riempito dopo) e quadratino sempre nero
	c.disegnaFormato(0)
	// versione (dalla 7)
	if c.Versione >= 7 {
		r := c.Versione
		for i := 0; i < 12; i++ {
			r = (r << 1) ^ ((r >> 11) * 0x1F25)
		}
		bits := c.Versione<<12 | r
		for i := 0; i < 18; i++ {
			nero := (bits>>uint(i))&1 == 1
			a, b := n-11+i%3, i/3
			c.fisso(a, b, nero)
			c.fisso(b, a, nero)
		}
	}
}

// bitFormato: i 15 bit del formato (livello e maschera, con la loro correzione BCH).
func bitFormato(l Livello, maschera int) int {
	lv := 1 // L = 01
	if l == M {
		lv = 0 // M = 00
	}
	d := lv<<3 | maschera
	r := d
	for i := 0; i < 10; i++ {
		r = (r << 1) ^ ((r >> 9) * 0x537)
	}
	return (d<<10 | r) ^ 0x5412
}

func (c *Codice) disegnaFormato(maschera int) {
	bits := bitFormato(c.Livello, maschera)
	bit := func(i int) bool { return (bits>>uint(i))&1 == 1 }
	n := c.Lato
	for i := 0; i <= 5; i++ {
		c.fisso(8, i, bit(i))
	}
	c.fisso(8, 7, bit(6))
	c.fisso(8, 8, bit(7))
	c.fisso(7, 8, bit(8))
	for i := 9; i < 15; i++ {
		c.fisso(14-i, 8, bit(i))
	}
	for i := 0; i < 8; i++ {
		c.fisso(n-1-i, 8, bit(i))
	}
	for i := 8; i < 15; i++ {
		c.fisso(8, n-15+i, bit(i))
	}
	c.fisso(8, n-8, true)
}

// disegnaDati mette i bit a zig-zag, a coppie di colonne da destra, saltando la colonna 6.
func (c *Codice) disegnaDati(parole []byte) {
	n := c.Lato
	i := 0
	totBit := len(parole) * 8
	for destra := n - 1; destra >= 1; destra -= 2 {
		if destra == 6 {
			destra = 5
		}
		for vert := 0; vert < n; vert++ {
			for j := 0; j < 2; j++ {
				x := destra - j
				suInSu := (destra+1)&2 == 0
				y := vert
				if suInSu {
					y = n - 1 - vert
				}
				if c.funzione[y][x] {
					continue
				}
				if i < totBit {
					c.moduli[y][x] = (parole[i>>3]>>uint(7-(i&7)))&1 == 1
					i++
				}
				// i bit che avanzano (resto) restano bianchi
			}
		}
	}
}

func condMaschera(m, x, y int) bool {
	switch m {
	case 0:
		return (x+y)%2 == 0
	case 1:
		return y%2 == 0
	case 2:
		return x%3 == 0
	case 3:
		return (x+y)%3 == 0
	case 4:
		return (x/3+y/2)%2 == 0
	case 5:
		return x*y%2+x*y%3 == 0
	case 6:
		return (x*y%2+x*y%3)%2 == 0
	default:
		return ((x+y)%2+x*y%3)%2 == 0
	}
}

func (c *Codice) applicaMaschera(m int) {
	for y := 0; y < c.Lato; y++ {
		for x := 0; x < c.Lato; x++ {
			if !c.funzione[y][x] && condMaschera(m, x, y) {
				c.moduli[y][x] = !c.moduli[y][x]
			}
		}
	}
}

// penalita: le quattro regole della norma (file lunghe dello stesso colore, quadrati 2x2,
// sequenze che sembrano un mirino, troppo nero o troppo bianco).
func (c *Codice) penalita() int {
	n := c.Lato
	p := 0
	at := func(x, y int, righe bool) bool {
		if righe {
			return c.moduli[y][x]
		}
		return c.moduli[x][y]
	}
	for _, righe := range []bool{true, false} {
		for y := 0; y < n; y++ {
			corsa := 1
			for x := 1; x < n; x++ {
				if at(x, y, righe) == at(x-1, y, righe) {
					corsa++
					continue
				}
				if corsa >= 5 {
					p += 3 + corsa - 5
				}
				corsa = 1
			}
			if corsa >= 5 {
				p += 3 + corsa - 5
			}
			// 1:1:3:1:1 con 4 bianchi da una parte
			for x := 0; x+6 < n; x++ {
				if at(x, y, righe) && !at(x+1, y, righe) && at(x+2, y, righe) && at(x+3, y, righe) && at(x+4, y, righe) && !at(x+5, y, righe) && at(x+6, y, righe) {
					bianchi := func(da, a int) bool {
						for k := da; k <= a; k++ {
							if k >= 0 && k < n && at(k, y, righe) {
								return false
							}
						}
						return true
					}
					if bianchi(x-4, x-1) || bianchi(x+7, x+10) {
						p += 40
					}
				}
			}
		}
	}
	neri := 0
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if c.moduli[y][x] {
				neri++
			}
			if x+1 < n && y+1 < n {
				v := c.moduli[y][x]
				if c.moduli[y][x+1] == v && c.moduli[y+1][x] == v && c.moduli[y+1][x+1] == v {
					p += 3
				}
			}
		}
	}
	tot := n * n
	k := (abs(neri*20-tot*10) + tot - 1) / tot
	if k > 0 {
		p += (k - 1) * 10
	}
	return p
}

func abs(a int) int {
	if a < 0 {
		return -a
	}
	return a
}

// ---------------------------------------------------------------- immagini

// Immagine: il codice come immagine in bianco e nero, scala pixel per quadratino, con il bordo
// bianco di 4 quadratini che i lettori vogliono.
func (c *Codice) Immagine(scala int) *image.Gray {
	if scala < 1 {
		scala = 1
	}
	bordo := 4
	lato := (c.Lato + 2*bordo) * scala
	img := image.NewGray(image.Rect(0, 0, lato, lato))
	for i := range img.Pix {
		img.Pix[i] = 0xFF
	}
	for y := 0; y < c.Lato; y++ {
		for x := 0; x < c.Lato; x++ {
			if !c.moduli[y][x] {
				continue
			}
			for dy := 0; dy < scala; dy++ {
				for dx := 0; dx < scala; dx++ {
					img.SetGray((x+bordo)*scala+dx, (y+bordo)*scala+dy, color.Gray{Y: 0})
				}
			}
		}
	}
	return img
}

// SVG: il codice come disegno vettoriale (un solo percorso), con il bordo bianco. Si adatta a
// qualsiasi grandezza senza sfocare.
func (c *Codice) SVG() string {
	bordo := 4
	tot := c.Lato + 2*bordo
	var sb strings.Builder
	sb.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 `)
	sb.WriteString(strconv.Itoa(tot) + " " + strconv.Itoa(tot))
	sb.WriteString(`" shape-rendering="crispEdges"><rect width="100%" height="100%" fill="#fff"/><path fill="#000" d="`)
	for y := 0; y < c.Lato; y++ {
		for x := 0; x < c.Lato; x++ {
			if !c.moduli[y][x] {
				continue
			}
			// una striscia orizzontale per ogni fila di quadratini neri vicini
			x0 := x
			for x+1 < c.Lato && c.moduli[y][x+1] {
				x++
			}
			sb.WriteString("M" + strconv.Itoa(x0+bordo) + " " + strconv.Itoa(y+bordo) + "h" + strconv.Itoa(x-x0+1) + "v1h-" + strconv.Itoa(x-x0+1) + "z")
		}
	}
	sb.WriteString(`"/></svg>`)
	return sb.String()
}
