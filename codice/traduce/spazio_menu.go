package traduce

// Menu e impostazioni come se il gioco fosse nato in italiano (prova dei menu del 29/11).
// Prima la traduzione di una voce poteva allargarsi solo del 40% oltre l'inglese (largConsentita),
// anche con mille pixel liberi accanto: "Riconoscimenti" e "Sfocatura di movimento" uscivano al
// 60% della grandezza. Adesso:
//   1. lo spazio libero vero si misura sui pixel, dalla scritta fino alla prima cosa disegnata dal
//      gioco (lettere, frecce, bordi di pulsanti e righe) o alla scritta vicina (misuraSpazio);
//   2. si riconosce come è allineata la scritta: a sinistra, a destra (contro il bordo dello
//      schermo o della colonna dei valori) o al centro (tra le frecce, dentro un pulsante), e
//      l'italiano cresce dal lato giusto (allineaScritte, largLibera, inizioRiga);
//   3. il carattere scende al massimo all'85% della grandezza del gioco; sotto si usa la forma
//      corta del glossario (forme-corte.tsv: "Riconoscimenti" -> "Crediti") o si va a capo;
//      solo se nemmeno così ci sta si scende come prima (scegliRiga, impagina su Windows).

import (
	_ "embed"
	"image"
	"image/color"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// scalaMinimaMenu: sotto questa grandezza (rispetto al gioco) una voce di menu sembra di un altro
// gioco: prima la forma corta o la riga a capo.
const scalaMinimaMenu = 85

// colonnaCosa: nella colonna x, nelle righe della scritta, c'è una cosa disegnata dal gioco?
// Un salto netto di colore rispetto a due pixel prima (lettere, frecce, bordi) o un colore molto
// lontano da quello del punto di partenza della stessa riga. Le sfumature lente (cielo, nebbia)
// non contano.
func colonnaCosa(img *image.RGBA, x, passo int, y0, y1 int, rif []color.RGBA) bool {
	n, colpi := y1-y0, 0
	for y := y0; y < y1; y++ {
		c := img.RGBAAt(x, y)
		if distanza(c, img.RGBAAt(x-2*passo, y)) > 60 || distanza(c, rif[y-y0]) > 120 {
			colpi++
		}
	}
	return colpi >= max(2, n*15/100)
}

// estensioneOmbra: quanti pixel l'ombra del gioco esce dalle lettere (in basso a destra).
func estensioneOmbra(b Blocco) int {
	switch {
	case b.OmbraMorbida:
		return b.OmbraD + 2*b.OmbraSf
	case b.HaOmbraG:
		return max(1, int(b.Em/14+0.5)) + 1
	}
	return 0
}

// scansione: pixel liberi accanto alla scritta (verso +1 a destra, -1 a sinistra), al massimo
// limite. cosa: si è fermata su una cosa disegnata (non solo sul limite).
func scansione(img *image.RGBA, b Blocco, verso, limite int) (libero int, cosa bool) {
	bd := img.Bounds()
	y0, y1 := max(b.Y, bd.Min.Y), min(b.Y+b.H, bd.Max.Y)
	if y1-y0 < 3 || limite <= 0 {
		return max(0, limite), false
	}
	em := b.Em
	if em <= 0 {
		em = float64(b.H) * 1.1
	}
	s0 := max(2, int(em/6))
	if verso > 0 {
		s0 += estensioneOmbra(b) // l'ombra sfumata della scritta non è una cosa del gioco
	}
	gap := max(4, int(em/3))
	bordo := b.X + b.W - 1 // ultimo pixel della scritta
	if verso < 0 {
		bordo = b.X
	}
	x := bordo + verso*s0
	if x-2*verso < bd.Min.X || x-2*verso >= bd.Max.X || x < bd.Min.X || x >= bd.Max.X {
		return 0, false
	}
	rif := make([]color.RGBA, y1-y0)
	for y := y0; y < y1; y++ {
		rif[y-y0] = img.RGBAAt(x, y)
	}
	for ; abs(x-bordo) <= limite; x += verso {
		if x < bd.Min.X+2 || x >= bd.Max.X-2 {
			return max(0, min(limite, abs(x-bordo)-4)), false // bordo dello schermo
		}
		if colonnaCosa(img, x, verso, y0, y1, rif) {
			return max(0, abs(x-bordo)-gap), true
		}
	}
	return limite, false
}

// misuraSpazio: lo spazio libero vero a destra e a sinistra di una scritta su una riga, dentro i
// limiti già noti (LargMax: fino alla scritta vicina o al bordo trovato; SpazioSx).
func misuraSpazio(img *image.RGBA, b *Blocco) {
	if img == nil || max(1, b.Righe) != 1 || b.W <= 0 || b.H <= 0 {
		return
	}
	dx, cdx := scansione(img, *b, 1, max(b.LargMax, b.W)-b.W)
	sx, csx := scansione(img, *b, -1, b.SpazioSx)
	if !cdx && b.Bordo && b.W+dx >= b.LargMax {
		cdx = true // LargMax arriva già al bordo vero trovato (liberoFinoAlBordoB)
	}
	b.LiberoDx, b.CosaDx = b.W+dx, cdx
	b.LiberoSx, b.CosaSx = sx, csx
}

// conIcona: icona del tasto accanto: valgono le regole dell'icona (inizioConIcona).
func conIcona(b Blocco) bool { return b.IconaDx > b.X || b.IconaSx > 0 }

// centrataNelRiquadro: la scritta sta a metà tra due cose disegnate (le frecce < >, i bordi di
// un pulsante): stessa distanza dai due lati.
func centrataNelRiquadro(b Blocco) bool {
	if conIcona(b) || b.LiberoDx <= 0 || !b.CosaSx || !b.CosaDx {
		return false
	}
	em := b.Em
	if em <= 0 {
		em = float64(b.H) * 1.1
	}
	sx, dx := b.LiberoSx, b.LiberoDx-b.W
	toll := max(3, int(em/6))
	if float64(max(sx, dx)) > 8*em {
		toll = 2 // lontane: solo se proprio uguali (scritta centrata nel pannello)
	}
	return abs(sx-dx) <= toll && float64(max(sx, dx)) <= 25*em
}

// stimaLarghezza: quanto sarà larga la traduzione, in proporzione all'inglese.
func stimaLarghezza(b Blocco, t string) int {
	ue := larghezzaLettere(b.Testo)
	if ue <= 0 || b.W <= 0 {
		return b.W
	}
	return int(larghezzaLettere(t) * float64(b.W) / ue)
}

// allineaScritte: come sono allineate le scritte da disegnare (sinistra, destra, centro),
// guardando le altre scritte della schermata (tutte, anche numeri e voci non tradotte) e lo
// spazio misurato. Poi divide lo spazio tra un'etichetta e il suo valore allineato a destra, che
// crescono uno verso l'altro.
func allineaScritte(imgW int, pronti, tutte []Blocco) {
	for i := range pronti {
		b := &pronti[i]
		if max(1, b.Righe) != 1 || conIcona(*b) {
			continue
		}
		em := b.Em
		if em <= 0 {
			em = float64(b.H) * 1.1
		}
		var sx, dx, cen int
		viste := map[[4]int]bool{{b.X, b.Y, b.W, b.H}: true}
		for _, lista := range [][]Blocco{pronti, tutte} {
			for _, o := range lista {
				k := [4]int{o.X, o.Y, o.W, o.H}
				if viste[k] || max(1, o.Righe) != 1 {
					continue
				}
				viste[k] = true
				oem := o.Em
				if oem <= 0 {
					oem = float64(o.H) * 1.1
				}
				if oem/em > 1.4 || em/oem > 1.4 || float64(abs(o.Y-b.Y)) > 8*em {
					continue
				}
				dX, dR, dC := abs(o.X-b.X), abs(o.X+o.W-b.X-b.W), abs(2*o.X+o.W-2*b.X-b.W)/2
				switch {
				case dX <= 3 && dR > 6:
					sx++
				case dR <= 3 && dX > 6:
					dx++
				case dC <= max(2, int(em/8)) && dX > 6 && dR > 6:
					cen++
				}
			}
		}
		switch {
		case centrataNelRiquadro(*b):
			b.Centro, b.AllDestra = true, false
		case sx > 0 && sx >= dx && sx >= cen:
			// allineata a sinistra con le altre della colonna: non è centrata, anche se il suo
			// centro cade a metà schermo (il secondo "Quest Items" della prova)
			b.Centro, b.AllDestra = false, false
		case dx > 0 && dx > cen:
			b.Centro, b.AllDestra = false, true
		case cen > 0 && float64(b.W) <= 20*em:
			b.Centro = true
		case !b.Centro && imgW > 0 && b.X > imgW/2 && imgW-(b.X+b.W) <= max(int(2*em), imgW/20):
			b.AllDestra = true // da sola contro il bordo destro dello schermo
		}
	}
	// etichetta a sinistra e valore allineato a destra sulla stessa riga: ognuno prende lo
	// spazio che gli serve, il resto a metà; mai uno sopra l'altro
	for j := range pronti {
		v := &pronti[j]
		if !v.AllDestra || v.LiberoDx <= 0 {
			continue
		}
		for i := range pronti {
			e := &pronti[i]
			if i == j || e.AllDestra || e.Centro || e.LiberoDx <= 0 || e.X+e.W > v.X ||
				!(e.Y < v.Y+v.H && v.Y < e.Y+e.H) {
				continue
			}
			em := max(e.Em, v.Em, 8)
			g := max(8, int(em/2))
			fine := v.X + v.W
			ce, cv := max(e.W, stimaLarghezza(*e, e.Tradotto)), max(v.W, stimaLarghezza(*v, v.Tradotto))
			var confine int
			if resto := fine - e.X - ce - cv - g; resto >= 0 {
				confine = e.X + ce + resto/2
			} else {
				confine = e.X + max(e.W, (fine-e.X-g)*ce/max(1, ce+cv))
			}
			e.LiberoDx = min(e.LiberoDx, max(e.W, confine-e.X))
			v.LiberoSx = min(v.LiberoSx, max(0, v.X-confine-g))
		}
	}
}

// largLibera: quanto può essere larga la traduzione di una scritta su una riga, secondo come è
// allineata e lo spazio misurato (senza le regole dei suggerimenti dei tasti).
func largLibera(b Blocco) int {
	imgW := 0
	if b.Img != nil {
		imgW = b.Img.Bounds().Dx()
	}
	icona := conIcona(b)
	base := largConIcona(b)
	misurato := b.LiberoDx > 0 && !icona
	switch {
	case b.Centro && !icona && centrataNelRiquadro(b):
		return b.W + 2*min(b.LiberoSx, b.LiberoDx-b.W) // tra le frecce, nel pulsante
	case b.Centro && !icona:
		m := base
		if misurato {
			m = max(m, b.LiberoDx)
		}
		cresce := m - b.W
		if misurato {
			cresce = min(cresce, b.LiberoSx)
		}
		l := b.W + 2*max(0, cresce)
		if imgW > 0 {
			cx := b.X + b.W/2
			l = min(l, 2*min(cx, imgW-cx)-16)
		}
		return max(l, b.W)
	case b.AllDestra && !icona:
		if misurato {
			return b.W + b.LiberoSx
		}
		return b.W + min(b.SpazioSx, max(int(2*b.Em+0.5), b.W*40/100, 8))
	}
	if misurato && b.LiberoDx > base {
		return b.LiberoDx
	}
	if float64(b.W) > 20*b.Em {
		// frase lunga senza spazio misurato: resta quasi nel suo riquadro
		return min(base, b.W*112/100)
	}
	return base
}

// largRiga: la larghezza massima della traduzione di una scritta del gioco su una riga.
func largRiga(b Blocco) int {
	l := largLibera(b)
	if b.Img != nil && etichettaComando(b) {
		l = min(l, limiteComando(b))
	}
	return max(l, 8)
}

// inizioRiga: dove comincia una traduzione larga w su una riga: allineata come l'inglese.
func inizioRiga(b Blocco, w int) int {
	switch {
	case b.Centro && !conIcona(b):
		return b.X + b.W/2 - w/2
	case b.AllDestra && !conIcona(b):
		return b.X + b.W - w
	}
	return inizioConIcona(b, w)
}

// allineamento: per il registro e il banco ("sinistra", "destra", "centro").
func allineamento(b Blocco) string {
	switch {
	case b.Centro && !conIcona(b):
		return "centro"
	case b.AllDestra && !conIcona(b):
		return "destra"
	}
	return "sinistra"
}

//go:embed dati/forme-corte.tsv
var formeCorteTSV string

var formeCorte = sync.OnceValue(func() map[string]string {
	m := map[string]string{}
	for _, l := range strings.Split(formeCorteTSV, "\n") {
		l = strings.TrimRight(l, "\r")
		if strings.HasPrefix(l, "#") || strings.TrimSpace(l) == "" {
			continue
		}
		if lunga, corta, ok := strings.Cut(l, "\t"); ok {
			m[strings.ToLower(strings.TrimSpace(lunga))] = strings.TrimSpace(corta)
		}
	}
	return m
})

// formaCorta: la forma corta di una traduzione di menu (glossario delle forme corte, poi le forme
// corte dei comandi), con le stesse maiuscole. ok=false se non ce n'è una.
func formaCorta(it string) (string, bool) {
	t := strings.TrimSpace(it)
	if c, ok := formeCorte()[strings.ToLower(t)]; ok {
		switch {
		case tuttoMaiuscolo(t):
			c = strings.ToUpper(c)
		case t != "":
			if r, _ := utf8.DecodeRuneInString(t); unicode.IsLower(r) {
				r0, n := utf8.DecodeRuneInString(c)
				c = string(unicode.ToLower(r0)) + c[n:]
			}
		}
		return c, c != t
	}
	return versioneCorta(it)
}

// sceltaRiga: testo, grandezza e famiglia del carattere scelti per una riga.
type sceltaRiga struct {
	testo string
	px    int32
	fam   int
	ok    bool
}

// scegliRiga: la grandezza più vicina a quella del gioco (px) a cui il testo t sta in maxLarg,
// senza scendere sotto giu, provando prima il carattere fam0 e poi quelli più stretti (fino a
// nFam). misura dà la larghezza del testo (GDI su Windows, una stima nei test).
func scegliRiga(t string, px, giu int32, fam0, nFam int, maxLarg int32, misura func(string, int32, int) int32) sceltaRiga {
	for f := fam0; f < nFam; f++ {
		for p := px; p >= giu; p-- {
			if misura(t, p, f) <= maxLarg {
				return sceltaRiga{testo: t, px: p, fam: f, ok: true}
			}
		}
	}
	return sceltaRiga{}
}

// minimoMenu: la grandezza più piccola di una voce su una riga prima della forma corta (85%).
func minimoMenu(px, minPx int32) int32 { return max(minPx, px*scalaMinimaMenu/100) }

// scegliRigaMenu: l'ordine delle prove per una scritta del gioco su una riga: il testo intero
// fino all'85%, poi la forma corta fino all'85%. Se nessuna ci sta ok=false: impagina prova la
// riga a capo e poi, come prima, il testo più piccolo (minPx).
//
// Prima con il carattere scelto (fam0): il testo intero, poi la forma corta; solo dopo le lettere
// più strette (prova del 29/11: "Munizioni" stretta e schiacciata invece di "Colpi").
func scegliRigaMenu(t string, px, minPx int32, fam0, nFam int, maxLarg int32, misura func(string, int32, int) int32) sceltaRiga {
	giu := minimoMenu(px, minPx)
	c, haCorta := formaCorta(t)
	for _, f := range [][2]int{{fam0, fam0 + 1}, {fam0 + 1, nFam}} {
		if f[0] >= f[1] {
			continue
		}
		if s := scegliRiga(t, px, giu, f[0], f[1], maxLarg, misura); s.ok {
			return s
		}
		if haCorta {
			if s := scegliRiga(c, px, giu, f[0], f[1], maxLarg, misura); s.ok {
				return s
			}
		}
	}
	return sceltaRiga{}
}

// scegliRigaUltima: nemmeno all'85% né corta: come prima, fino a minPx (prima intera, poi corta).
func scegliRigaUltima(t string, px, minPx int32, fam0, nFam int, maxLarg int32, misura func(string, int32, int) int32) sceltaRiga {
	if s := scegliRiga(t, px, minPx, fam0, nFam, maxLarg, misura); s.ok {
		return s
	}
	if c, ok := formaCorta(t); ok {
		return scegliRiga(c, px, minPx, fam0, nFam, maxLarg, misura)
	}
	return sceltaRiga{}
}

// ombraMorbida: l'ombra sfumata che molti giochi mettono sotto le lettere chiare (menu principali,
// HUD). Confronto i pixel in basso a destra delle lettere con quelli in alto a sinistra, a 1-6
// pixel: con l'ombra quelli in basso sono più scuri, e restano più scuri anche qualche pixel più
// in là (un'ombra netta finisce subito: quella la trova ombraLettere).
func ombraMorbida(img *image.RGBA, b *Blocco) {
	if b.HaContorno && luce(b.Inchiostro) < luce(b.Sfondo) && luce(b.Contorno) > luce(b.Sfondo)+40 {
		// lettere chiare lette come "bordino" e l'ombra scura come lettere (riga sottile con
		// l'ombra sfumata, prova del 29/11): se a colori scambiati l'ombra sfumata c'è, era così
		c := *b
		c.Inchiostro, c.Contorno, c.HaContorno = b.Contorno, b.Inchiostro, false
		if ombraMorbidaIn(img, &c) {
			*b = c
		}
		return
	}
	ombraMorbidaIn(img, b)
}

func ombraMorbidaIn(img *image.RGBA, b *Blocco) bool {
	in := image.Rect(b.X, b.Y, b.X+b.W, b.Y+b.H).Intersect(img.Bounds())
	if in.Empty() || luce(b.Inchiostro) <= luce(b.Sfondo)+40 {
		return false
	}
	passo := max(1, in.Dx()*in.Dy()/6000)
	const maxK = 6
	var diff [maxK + 1]int
	var colore [maxK + 1][4]int
	for k := 1; k <= maxK; k++ {
		var sLR, nLR, sUL, nUL int
		var r, g, bb int
		i := 0
		for y := in.Min.Y; y < in.Max.Y; y++ {
			for x := in.Min.X; x < in.Max.X; x++ {
				i++
				if i%passo != 0 || distanza(img.RGBAAt(x, y), b.Inchiostro) > 60 {
					continue
				}
				if q := (image.Point{x + k, y + k}); q.In(img.Bounds()) {
					if c := img.RGBAAt(q.X, q.Y); distanza(c, b.Inchiostro) >= 100 {
						sLR, nLR = sLR+luce(c), nLR+1
						r, g, bb = r+int(c.R), g+int(c.G), bb+int(c.B)
					}
				}
				if q := (image.Point{x - k, y - k}); q.In(img.Bounds()) {
					if c := img.RGBAAt(q.X, q.Y); distanza(c, b.Inchiostro) >= 100 {
						sUL, nUL = sUL+luce(c), nUL+1
					}
				}
			}
		}
		if nLR < 20 || nUL < 20 {
			continue
		}
		diff[k] = sUL/nUL - sLR/nLR
		colore[k] = [4]int{r / nLR, g / nLR, bb / nLR, sUL / nUL}
	}
	// a 1-2 pixel conta anche la sfumatura delle lettere (diversa nei due versi): l'ombra sfumata
	// si riconosce più in là, a 3-5 pixel, dove senza ombra i due lati sono uguali (prova dei
	// menu del 29/11: senza ombra la differenza a 4 pixel resta tra -6 e 1, con l'ombra 3-11)
	if min(diff[3], diff[4]) < 3 || diff[3]+diff[4]+diff[5] < 12 {
		return false
	}
	c := colore[3]
	ul := max(1, c[3])
	scala := func(v int) uint8 { return uint8(clamp(v*(ul-diff[3])/ul, 0, 255)) } // il centro dell'ombra è più scuro
	sf := 2
	if diff[5]+diff[6] >= diff[3]+diff[4] {
		sf = 3 // ombra larga
	}
	// un bordino vero è scuro da tutti i lati (i due versi uguali): qui è più scuro solo in basso
	// a destra, quindi il "bordino" letto da contornoLettere era l'ombra
	b.OmbraMorbida, b.HaOmbraG, b.HaContorno = true, true, false
	b.OmbraD, b.OmbraSf = 2, sf
	b.OmbraGioco = color.RGBA{scala(c[0]), scala(c[1]), scala(c[2]), 255}
	return true
}

// alfaOmbraMorbida: la copertura dell'ombra sfumata nel punto (x, y): la media delle lettere
// spostate di d pixel, in un quadrato di lato 2*sf+1.
func alfaOmbraMorbida(at func(x, y int) int, x, y, d, sf int) int {
	s, n := 0, 0
	for v := -sf; v <= sf; v++ {
		for u := -sf; u <= sf; u++ {
			s += at(x-d+u, y-d+v)
			n++
		}
	}
	return s / n
}
