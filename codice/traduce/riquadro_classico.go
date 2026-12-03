package traduce

// "Sopra il testo" o riquadro classico (3.4). La traduzione si disegna sopra la scritta inglese,
// con lo sfondo del gioco ricostruito e le lettere simili all'originale (grandezza, colore, peso,
// allineamento): così il gioco sembra nato in italiano. Funziona bene sopra pannelli, cornici e
// sfumature; sopra un fondo pieno di dettagli (erba, nuvole, fumo, folla) o che si muove (video
// sotto i sottotitoli) la toppa si vede come una macchia e le lettere si leggono male. Lì la
// scritta ricade sul riquadro classico: un rettangolo scuro pieno con le lettere chiare, sempre
// leggibile, come i sottotitoli dei giochi.

import (
	"image"
	"image/color"
	"sort"
	"strings"
)

// misuraFondo: com'è lo sfondo attorno a una scritta.
type misuraFondo struct {
	Trama     float64    // quanto cambia la luce da un pixel al vicino (0 = liscio, 10+ = disegno fitto)
	Macchie   float64    // quota di pixel lontani dal colore medio del bordo (0..1): fondo a chiazze
	Contrasto int        // distanza tra il colore delle lettere e il fondo vicino (0..441)
	Medio     color.RGBA // colore medio del fondo vicino
	Pixel     int        // quanti pixel misurati (pochi = misura non valida)
}

// soglie scelte sui fotogrammi veri del banco video (TestBancoFondi, foto in traduttore-34): la
// toppa "sopra il testo" va bene anche sopra fondi disegnati, se le lettere restano ben staccate dal
// fondo (sottotitoli su una fascia scura). Il riquadro classico serve quando le lettere chiare
// finiscono su parti chiare del fondo (nuvole, scia dell'acqua, luci) o il fondo è fittissimo.
const (
	sogliaTrama        = 12.0 // fondo fittissimo: sempre riquadro
	sogliaMacchie      = 0.60 // fondo a chiazze quasi ovunque: sempre riquadro
	sogliaContrasto    = 90   // lettere poco staccate dalle parti del fondo più simili a loro...
	sogliaMacchieBasse = 0.15 // ...su un fondo che non è uniforme
	sogliaTramaBassa   = 4.5
	paroleRiquadro     = 3 // le scritte corte (cartelli, voci, nomi) restano sempre sopra il testo
)

// misuraSfondo: guarda lo sfondo che la toppa dovrebbe ricostruire: il riquadro della scritta
// più un bordino di circa un terzo di lettera, saltando le lettere e il loro alone (1 pixel).
func misuraSfondo(img *image.RGBA, b Blocco) misuraFondo {
	var m misuraFondo
	if img == nil || b.W <= 0 || b.H <= 0 {
		return m
	}
	em := b.Em
	if em <= 0 {
		em = float64(b.H) / float64(max(1, b.Righe))
	}
	pad := max(2, int(em*0.3+0.5))
	r := image.Rect(b.X-pad, b.Y-pad, b.X+b.W+pad, b.Y+b.H+pad).Intersect(img.Bounds())
	if r.Dx() < 4 || r.Dy() < 4 {
		return m
	}
	w, h := r.Dx(), r.Dy()
	passo := 1
	if w*h > 160000 {
		passo = 2 // scritte molto grandi: un pixel su due basta
	}
	lettere := distanza(b.Inchiostro, b.Sfondo) >= 60
	ink := make([]bool, w*h)
	if lettere {
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				gx, gy := r.Min.X+x, r.Min.Y+y
				if gx < b.X || gy < b.Y || gx >= b.X+b.W || gy >= b.Y+b.H {
					continue // fuori dal riquadro della scritta niente lettere: nuvole e neve chiare contano
				}
				c := img.RGBAAt(gx, gy)
				if distanza(c, b.Inchiostro) < distanza(c, b.Sfondo) || (b.HaContorno && distanza(c, b.Contorno) < 40) {
					for dy := -1; dy <= 1; dy++ {
						for dx := -1; dx <= 1; dx++ {
							if xx, yy := x+dx, y+dy; xx >= 0 && yy >= 0 && xx < w && yy < h {
								ink[yy*w+xx] = true
							}
						}
					}
				}
			}
		}
	}
	var lum []int
	var sr, sg, sb int
	var grad float64
	ng := 0
	for y := 0; y < h-1; y += passo {
		for x := 0; x < w-1; x += passo {
			if ink[y*w+x] || ink[y*w+x+1] || ink[(y+1)*w+x] {
				continue
			}
			c := img.RGBAAt(r.Min.X+x, r.Min.Y+y)
			l := luce(c)
			lum = append(lum, l)
			sr, sg, sb = sr+int(c.R), sg+int(c.G), sb+int(c.B)
			grad += float64(abs(luce(img.RGBAAt(r.Min.X+x+1, r.Min.Y+y))-l) + abs(luce(img.RGBAAt(r.Min.X+x, r.Min.Y+y+1))-l))
			ng++
		}
	}
	m.Pixel = ng
	if ng < 12 {
		return m
	}
	m.Trama = grad / float64(ng) / 2
	m.Medio = color.RGBA{uint8(sr / ng), uint8(sg / ng), uint8(sb / ng), 255}
	lontani := 0
	for y := 0; y < h-1; y += passo {
		for x := 0; x < w-1; x += passo {
			if ink[y*w+x] || ink[y*w+x+1] || ink[(y+1)*w+x] {
				continue
			}
			if distanza(img.RGBAAt(r.Min.X+x, r.Min.Y+y), m.Medio) > 48 {
				lontani++
			}
		}
	}
	m.Macchie = float64(lontani) / float64(ng)
	// contrasto con il fondo più vicino al colore delle lettere (il caso peggiore per leggere):
	// il 20° percentile della luce se le lettere sono scure, l'80° se sono chiare
	sort.Ints(lum)
	ref := lum[len(lum)*8/10]
	if luce(b.Inchiostro) < 128 {
		ref = lum[len(lum)*2/10]
	}
	m.Contrasto = abs(luce(b.Inchiostro) - ref)
	return m
}

// fondoDifficile: dalla misura, la scritta va nel riquadro classico invece che sopra il testo.
func fondoDifficile(m misuraFondo, muove bool) bool {
	if m.Pixel < 12 {
		return muove // niente da misurare (scritta al bordo dello schermo)
	}
	if muove && m.Trama > sogliaTramaBassa {
		return true // video sotto ai sottotitoli: la toppa ferma si vedrebbe sopra le immagini che scorrono
	}
	if m.Trama > sogliaTrama || m.Macchie > sogliaMacchie {
		return true
	}
	// lettere chiare su un fondo che ha anche parti chiare (nuvole, neve): sopra il testo si
	// leggerebbero male. Un fondo liscio e uniforme con poco contrasto invece è voluto dal gioco
	// (schede spente di un menu): resta com'è
	return m.Contrasto < sogliaContrasto && (m.Macchie > sogliaMacchieBasse || m.Trama > sogliaTramaBassa)
}

// scrittaDaRiquadro: solo frasi (sottotitoli, dialoghi, suggerimenti) possono andare nel riquadro
// classico; un cartello del mondo o una voce di menu di una o due parole resta disegnata sopra,
// come se il gioco l'avesse scritta in italiano.
func scrittaDaRiquadro(b Blocco) bool {
	return len(strings.Fields(b.Testo)) >= paroleRiquadro || b.Ombra
}

// colori del riquadro classico: come il riquadro della zona (riquadro_colori.go), pieno
var (
	coloreRiquadroClassico      = color.RGBA{16, 18, 22, 255}
	coloreBordoRiquadroClassico = color.RGBA{58, 62, 70, 255}
	coloreTestoRiquadroClassico = color.RGBA{246, 246, 246, 255}
)

// inchiostroNelRiquadro: il colore delle lettere dentro il riquadro classico. Resta quello del gioco
// (giallo dei nomi, azzurro dei suggerimenti) se si legge bene sul fondo scuro, se no bianco.
func inchiostroNelRiquadro(ink color.RGBA) color.RGBA {
	if contrastoWCAG(gdiDa(ink), gdiDa(coloreRiquadroClassico)) >= 7 {
		return ink
	}
	return coloreTestoRiquadroClassico
}

// scegliRiquadri: per ogni scritta pronta decide "sopra il testo" o riquadro classico. Le scritte
// della stessa colonna di menu restano tutte uguali: se metà va nel riquadro, ci vanno tutte
// (un menu mezzo in un modo e mezzo nell'altro sembrerebbe rotto).
func scegliRiquadri(img *image.RGBA, pronti []Blocco) int {
	n := 0
	for i := range pronti {
		m := misuraSfondo(img, pronti[i])
		pronti[i].Riquadro = scrittaDaRiquadro(pronti[i]) && fondoDifficile(m, pronti[i].Ombra)
	}
	for _, gr := range righeDiBlocchiColonna(pronti) {
		si := 0
		for _, i := range gr {
			if pronti[i].Riquadro {
				si++
			}
		}
		tutti := si*2 >= len(gr) && len(gr) > 1
		for _, i := range gr {
			if len(gr) > 1 {
				pronti[i].Riquadro = tutti
			}
		}
	}
	for i := range pronti {
		if pronti[i].Riquadro {
			n++
		}
	}
	return n
}

// righeDiBlocchiColonna: gruppi di scritte una sotto l'altra con la stessa x a sinistra (o lo
// stesso centro) e grandezza simile: le voci di un menu.
func righeDiBlocchiColonna(b []Blocco) [][]int {
	gruppo := make([]int, len(b))
	for i := range gruppo {
		gruppo[i] = i
	}
	var trova func(int) int
	trova = func(i int) int {
		for gruppo[i] != i {
			i = gruppo[i]
		}
		return i
	}
	for i := range b {
		for j := i + 1; j < len(b); j++ {
			hi, hj := float64(b[i].H)/float64(max(1, b[i].Righe)), float64(b[j].H)/float64(max(1, b[j].Righe))
			if hi > hj*1.3 || hj > hi*1.3 {
				continue
			}
			stessaX := abs(b[i].X-b[j].X) <= max(4, int(hi/2))
			stessoC := abs(b[i].X+b[i].W/2-(b[j].X+b[j].W/2)) <= max(4, int(hi/2))
			vicine := abs(b[i].Y-b[j].Y) <= int(hi*4)+max(b[i].H, b[j].H)
			if (stessaX || stessoC) && vicine {
				gruppo[trova(i)] = trova(j)
			}
		}
	}
	per := map[int][]int{}
	for i := range b {
		per[trova(i)] = append(per[trova(i)], i)
	}
	out := make([][]int, 0, len(per))
	for _, v := range per {
		sort.Ints(v)
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i][0] < out[j][0] })
	return out
}

// gdiDa: il colore nel formato di GDI (0x00BBGGRR).
func gdiDa(c color.RGBA) uint32 { return uint32(c.R) | uint32(c.G)<<8 | uint32(c.B)<<16 }

// piastraClassica: il rettangolo del riquadro classico, che copre la scritta inglese b e la
// traduzione (testo), con un margine di un quarto di lettera (4–8 pixel), dentro l'immagine.
func piastraClassica(b Blocco, testo image.Rectangle, px int) image.Rectangle {
	pad := min(8, max(4, px/4))
	r := image.Rect(b.X, b.Y, b.X+b.W, b.Y+b.H).Union(testo).Inset(-pad)
	if b.Img != nil {
		r = r.Intersect(b.Img.Bounds())
	}
	return r
}
