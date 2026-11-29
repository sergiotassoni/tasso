package traduce

// Pagine già viste (3.4): tornando a un menu già tradotto (Esc sulla pausa, inventario, mappa) la
// traduzione si vede subito, senza aspettare la lettura del testo di Windows (in media 170 ms nel
// banco video) né il controllo che la schermata sia ferma (80 ms). Le ultime schermate tradotte
// restano in memoria con la loro immagine; se quella nuova è quasi uguale e i pixel sotto ogni
// scritta sono identici, le traduzioni di allora tornano sullo schermo. La lettura normale parte lo
// stesso subito dopo e corregge, se qualcosa è cambiato.

import (
	"image"
	"sync"
)

const (
	maxPagineViste   = 12
	sogliaImpronta   = 6.0  // differenza media dell'impronta (0..255): la stessa schermata
	sogliaCelleViste = 12   // celle dell'impronta molto diverse (animazioni attorno): non troppe
	sogliaPixelRiga  = 6    // differenza media della luce sotto una scritta: lettere identiche
	maxPixelDiversi  = 0.01 // pixel molto diversi sotto una scritta: al massimo l'1%
)

type paginaVista struct {
	img    *image.RGBA
	imp    Impronta
	area   Zona
	pronti []Blocco
	uso    int64
}

type pagineViste struct {
	mu   sync.Mutex
	l    []paginaVista
	giro int64
}

// ricorda: una schermata tradotta e mostrata davvero (con tutte le sue scritte pronte).
func (p *pagineViste) ricorda(area Zona, img *image.RGBA, imp Impronta, pronti []Blocco) {
	if img == nil || len(pronti) == 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.giro++
	for i := range p.l { // la stessa schermata già in memoria: la rinnovo
		if p.l[i].area == area && p.l[i].img.Bounds() == img.Bounds() && p.l[i].imp.differenza(imp) < 1 {
			p.l[i] = paginaVista{img, imp, area, append([]Blocco(nil), pronti...), p.giro}
			return
		}
	}
	if len(p.l) >= maxPagineViste {
		vecchia := 0
		for i := range p.l {
			if p.l[i].uso < p.l[vecchia].uso {
				vecchia = i
			}
		}
		p.l = append(p.l[:vecchia], p.l[vecchia+1:]...)
	}
	p.l = append(p.l, paginaVista{img, imp, area, append([]Blocco(nil), pronti...), p.giro})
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
		if v.area == area && v.img.Bounds() == img.Bounds() && v.imp.differenza(imp) <= sogliaImpronta &&
			v.imp.celleCambiate(imp, 24) <= sogliaCelleViste {
			cand = append(cand, v)
		}
	}
	p.mu.Unlock()
	for _, v := range cand {
		if !stesseLettere(v.img, img, v.pronti) {
			continue
		}
		p.mu.Lock()
		p.giro++
		for i := range p.l {
			if p.l[i].img == v.img {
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
	p.mu.Unlock()
}

// stesseLettere: sotto ogni scritta (più un pixel di bordo) le due immagini sono uguali: stessa
// luce in media e quasi nessun pixel davvero diverso. "Gold 150" e "Gold 151" non passano.
func stesseLettere(a, b *image.RGBA, bl []Blocco) bool {
	for _, s := range bl {
		r := image.Rect(s.X-1, s.Y-1, s.X+s.W+1, s.Y+s.H+1).Intersect(a.Bounds()).Intersect(b.Bounds())
		if r.Empty() {
			return false
		}
		tot, molto, n := 0, 0, 0
		for y := r.Min.Y; y < r.Max.Y; y++ {
			ia, ib := a.PixOffset(r.Min.X, y), b.PixOffset(r.Min.X, y)
			for x := r.Min.X; x < r.Max.X; x++ {
				d := abs(int(a.Pix[ia])-int(b.Pix[ib])) + abs(int(a.Pix[ia+1])-int(b.Pix[ib+1])) + abs(int(a.Pix[ia+2])-int(b.Pix[ib+2]))
				tot += d
				if d > 120 {
					molto++
				}
				n++
				ia += 4
				ib += 4
			}
		}
		if n == 0 || tot/n/3 > sogliaPixelRiga || float64(molto) > maxPixelDiversi*float64(n) {
			return false
		}
	}
	return true
}
