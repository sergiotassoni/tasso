package traduce

// Pagine già viste (3.4): tornando a un menu già tradotto (Esc sulla pausa, inventario, mappa) la
// traduzione si vede subito, senza aspettare la lettura del testo di Windows (in media 170 ms nel
// banco video) né il controllo che la schermata sia ferma (80 ms). Le ultime schermate tradotte
// restano in memoria con la loro impronta e i pixel sotto le scritte; se quella nuova è quasi uguale e i pixel sotto ogni
// scritta sono identici, le traduzioni di allora tornano sullo schermo. La lettura normale parte lo
// stesso subito dopo e corregge, se qualcosa è cambiato.

import (
	"image"
	"sync"
)

const (
	maxPagineViste   = 12
	maxByteViste     = 24 << 20 // tetto della memoria per tutti i ritagli insieme (24 MB, anche in 4K)
	maxBytePagina    = 6 << 20  // una schermata con ritagli più grandi (pagina piena di testo) non si ricorda
	sogliaImpronta   = 6.0      // differenza media dell'impronta (0..255): la stessa schermata
	sogliaCelleViste = 12       // celle dell'impronta molto diverse (animazioni attorno): non troppe
	sogliaPixelRiga  = 6        // differenza media della luce sotto una scritta: lettere identiche
	maxPixelDiversi  = 0.01     // pixel molto diversi sotto una scritta: al massimo l'1%
)

// 3.3 (REVISIONE-33 M7): niente più schermate intere in memoria (8 MB l'una in 1080p, 33 MB in
// 4K: fino a 400 MB per 12 schermate). Di ogni schermata restano l'impronta (la miniatura 64x16,
// 1 KB) e i ritagli dei pixel sotto le scritte (RGB, 3 byte a pixel): sono gli unici che
// stesseLettere confronta. In tutto mai più di maxByteViste.

// ritaglio: i pixel RGB sotto una scritta (più un pixel di bordo), riga per riga.
type ritaglio struct {
	r   image.Rectangle
	pix []byte
}

type paginaVista struct {
	id      int64
	bounds  image.Rectangle
	ritagli []ritaglio
	byte    int
	imp     Impronta
	area    Zona
	pronti  []Blocco
	uso     int64
}

type pagineViste struct {
	mu   sync.Mutex
	l    []paginaVista
	giro int64
	tot  int // byte dei ritagli in memoria
}

// rettangoloScritta: la zona sotto una scritta che si confronta, dentro i limiti b.
func rettangoloScritta(s Blocco, b image.Rectangle) image.Rectangle {
	return image.Rect(s.X-1, s.Y-1, s.X+s.W+1, s.Y+s.H+1).Intersect(b)
}

// ritagliDi: i ritagli di img sotto le scritte bl, dentro i limiti b (che stanno dentro img).
// ok=false se una scritta è fuori dall'immagine (allora la schermata non si ricorda) o se i
// ritagli insieme superano maxB byte.
func ritagliDi(img *image.RGBA, bl []Blocco, b image.Rectangle, maxB int) ([]ritaglio, int, bool) {
	out := make([]ritaglio, 0, len(bl))
	tot := 0
	for _, s := range bl {
		r := rettangoloScritta(s, b)
		if r.Empty() {
			return nil, 0, false
		}
		n := r.Dx() * r.Dy() * 3
		if tot+n > maxB {
			return nil, 0, false
		}
		pix := make([]byte, 0, n)
		for y := r.Min.Y; y < r.Max.Y; y++ {
			i := img.PixOffset(r.Min.X, y)
			for x := r.Min.X; x < r.Max.X; x++ {
				pix = append(pix, img.Pix[i], img.Pix[i+1], img.Pix[i+2])
				i += 4
			}
		}
		tot += n
		out = append(out, ritaglio{r, pix})
	}
	return out, tot, true
}

// ricorda: una schermata tradotta e mostrata davvero (con tutte le sue scritte pronte).
func (p *pagineViste) ricorda(area Zona, img *image.RGBA, imp Impronta, pronti []Blocco) {
	if img == nil || len(pronti) == 0 {
		return
	}
	rit, nb, ok := ritagliDi(img, pronti, img.Bounds(), maxBytePagina)
	if !ok {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.giro++
	v := paginaVista{p.giro, img.Bounds(), rit, nb, imp, area, append([]Blocco(nil), pronti...), p.giro}
	for i := range p.l { // la stessa schermata già in memoria: la rinnovo
		if p.l[i].area == area && p.l[i].bounds == img.Bounds() && p.l[i].imp.differenza(imp) < 1 {
			p.tot += nb - p.l[i].byte
			p.l[i] = v
			p.togliVecchie()
			return
		}
	}
	p.l = append(p.l, v)
	p.tot += nb
	p.togliVecchie()
}

// togliVecchie: via le schermate usate meno di recente finché si sta nei limiti (numero e byte).
// Con p.mu preso. L'ultima arrivata ha l'uso più alto, quindi resta.
func (p *pagineViste) togliVecchie() {
	for len(p.l) > 1 && (len(p.l) > maxPagineViste || p.tot > maxByteViste) {
		vecchia := 0
		for i := range p.l {
			if p.l[i].uso < p.l[vecchia].uso {
				vecchia = i
			}
		}
		p.tot -= p.l[vecchia].byte
		p.l = append(p.l[:vecchia], p.l[vecchia+1:]...)
	}
}

// memoria: byte dei ritagli in memoria (per i test).
func (p *pagineViste) memoria() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.tot
}

// cerca: le traduzioni di una schermata già vista uguale a img (stessa zona, stessa grandezza,
// impronta quasi uguale, pixel identici sotto ogni scritta). ok=false se non c'è.
func (p *pagineViste) cerca(area Zona, img *image.RGBA, imp Impronta) ([]Blocco, bool) {
	if img == nil {
		return nil, false
	}
	p.mu.Lock()
	cand := make([]paginaVista, 0, len(p.l))
	for _, v := range p.l {
		if v.area == area && v.bounds == img.Bounds() && v.imp.differenza(imp) <= sogliaImpronta &&
			v.imp.celleCambiate(imp, 24) <= sogliaCelleViste {
			cand = append(cand, v)
		}
	}
	p.mu.Unlock()
	for _, v := range cand {
		if !ritagliUguali(v.ritagli, img) {
			continue
		}
		p.mu.Lock()
		p.giro++
		for i := range p.l {
			if p.l[i].id == v.id {
				p.l[i].uso = p.giro
			}
		}
		p.mu.Unlock()
		return append([]Blocco(nil), v.pronti...), true
	}
	return nil, false
}

// dimentica: via tutto (gioco cambiato, lingua cambiata, glossario cambiato).
func (p *pagineViste) dimentica() {
	p.mu.Lock()
	p.l = nil
	p.tot = 0
	p.mu.Unlock()
}

// ritagliUguali: sotto ogni scritta i pixel di b sono quelli dei ritagli: stessa luce in media e
// quasi nessun pixel davvero diverso. "Gold 150" e "Gold 151" non passano.
func ritagliUguali(rit []ritaglio, b *image.RGBA) bool {
	for _, rr := range rit {
		r := rr.r
		if !r.In(b.Bounds()) || r.Empty() {
			return false
		}
		tot, molto, n := 0, 0, 0
		ia := 0
		for y := r.Min.Y; y < r.Max.Y; y++ {
			ib := b.PixOffset(r.Min.X, y)
			for x := r.Min.X; x < r.Max.X; x++ {
				d := abs(int(rr.pix[ia])-int(b.Pix[ib])) + abs(int(rr.pix[ia+1])-int(b.Pix[ib+1])) + abs(int(rr.pix[ia+2])-int(b.Pix[ib+2]))
				tot += d
				if d > 120 {
					molto++
				}
				n++
				ia += 3
				ib += 4
			}
		}
		if n == 0 || tot/n/3 > sogliaPixelRiga || float64(molto) > maxPixelDiversi*float64(n) {
			return false
		}
	}
	return true
}

// stesseLettere: sotto ogni scritta (più un pixel di bordo) le due immagini sono uguali (vedi
// ritagliUguali). Lo usano i test, che hanno le due immagini intere.
func stesseLettere(a, b *image.RGBA, bl []Blocco) bool {
	rit, _, ok := ritagliDi(a, bl, a.Bounds().Intersect(b.Bounds()), int(^uint(0)>>1))
	return ok && ritagliUguali(rit, b)
}
