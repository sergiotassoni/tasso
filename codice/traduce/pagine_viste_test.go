package traduce

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPagineViste(t *testing.T) {
	img := apriVideo1(t, "0605")
	righe := []RigaOCR{rigaParole(638, 13, "contact", 591.0, 61.0, "you.", 657.0, 32.0)}
	bl := blocchiLetti(img, righe, 1, nil, time.Now())
	if len(bl) == 0 {
		t.Fatal("nessuna scritta")
	}
	bl[0].Tradotto = "contattarti."
	z := Zona{W: img.Bounds().Dx(), H: img.Bounds().Dy()}
	var p pagineViste
	p.ricorda(z, img, calcolaImpronta(img), bl)
	// la stessa schermata, con un po' di rumore (cattura nuova): trovata
	simile := copiaRGBA(img)
	for i := 0; i < len(simile.Pix); i += 4 {
		simile.Pix[i] = uint8(min(255, int(simile.Pix[i])+2))
	}
	if got, ok := p.cerca(z, simile, calcolaImpronta(simile)); !ok || got[0].Tradotto != "contattarti." {
		t.Fatal("schermata uguale non trovata")
	}
	// una lettera cambiata sotto la scritta: non trovata
	diversa := copiaRGBA(img)
	b := bl[0]
	for y := b.Y; y < b.Y+b.H; y++ {
		for x := b.X + b.W/2; x < b.X+b.W/2+6; x++ {
			i := diversa.PixOffset(x, y)
			diversa.Pix[i], diversa.Pix[i+1], diversa.Pix[i+2] = 255-diversa.Pix[i], 255-diversa.Pix[i+1], 255-diversa.Pix[i+2]
		}
	}
	if _, ok := p.cerca(z, diversa, calcolaImpronta(diversa)); ok {
		t.Fatal("scritta cambiata presa per uguale")
	}
	// un'altra zona: niente
	if _, ok := p.cerca(Zona{X: 5, W: z.W, H: z.H}, img, calcolaImpronta(img)); ok {
		t.Fatal("zona diversa")
	}
	p.dimentica()
	if _, ok := p.cerca(z, img, calcolaImpronta(img)); ok {
		t.Fatal("dimentica")
	}
}

func copiaRGBA(a *image.RGBA) *image.RGBA {
	b := image.NewRGBA(a.Bounds())
	copy(b.Pix, a.Pix)
	return b
}

// Banco delle pagine viste. (1) Sui fotogrammi veri (TASSO_FONDI): ogni fotogramma con le sue
// scritte va in memoria, poi si cerca: la stessa immagine deve tornare, le altre mai; e quanto
// costa cercare. (2) Sui report r1–r7 (TASSO_REPORT=cartella): le schermate con le stesse scritte di
// una già vista nello stesso report e il loro tempo di allora (lettura + traduzione).
func TestBancoPagineViste(t *testing.T) {
	if dir := os.Getenv("TASSO_FONDI"); dir != "" {
		files, _ := filepath.Glob(filepath.Join(dir, "*.png"))
		sort.Strings(files)
		var p pagineViste
		var imgs []*image.RGBA
		parziali := 0
		for _, fp := range files {
			img, err := apriImmagineRGBA(fp)
			if err != nil {
				t.Fatal(err)
			}
			bl := blocchiLetti(img, paroleTesseract(t, strings.TrimSuffix(fp, ".png")+".tsv"), 1, nil, time.Now())
			if len(bl) == 0 {
				continue
			}
			z := Zona{W: img.Bounds().Dx(), H: img.Bounds().Dy()}
			var mp pagineViste // memoria con solo questa pagina, per contare i falsi positivi con le altre
			mp.ricorda(z, img, calcolaImpronta(img), bl)
			for _, o := range imgs {
				if got, ok := mp.cerca(z, o, calcolaImpronta(o)); ok {
					// un altro fotogramma con le stesse lettere sotto tutte queste scritte (pagina del
					// diario con un paragrafo in più): le traduzioni tornano solo dove i pixel sono uguali
					if !stesseLettere(img, o, got) {
						t.Errorf("%s trovata in un altro fotogramma con lettere diverse", filepath.Base(fp))
					}
					parziali++
				}
			}
			imgs = append(imgs, img)
			p.ricorda(z, img, calcolaImpronta(img), bl)
		}
		trovate := 0
		t0 := time.Now()
		for _, img := range imgs {
			z := Zona{W: img.Bounds().Dx(), H: img.Bounds().Dy()}
			if _, ok := p.cerca(z, img, calcolaImpronta(img)); ok {
				trovate++
			}
		}
		fmt.Printf("pagine viste: %d fotogrammi, ritrovati %d (memoria di %d), coppie diverse con le stesse scritte %d, %.1f ms a ricerca (impronta compresa)\n",
			len(imgs), trovate, maxPagineViste, parziali, float64(time.Since(t0).Microseconds())/1000/float64(max(1, len(imgs))))
	}
	if dir := os.Getenv("TASSO_REPORT"); dir != "" {
		reF := regexp.MustCompile(`^=== fotogramma-\d+\s+\(lettura (\d+) ms, totale (\d+) ms`)
		reL := regexp.MustCompile(`^  \[\d+,\d+\] letto: "(.*)"$`)
		var tot, viste, msViste, msTutte int
		for k := 1; k <= 7; k++ {
			b, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("r%d.txt", k)))
			if err != nil {
				continue
			}
			gia := map[string]bool{}
			var righe []string
			ms := -1
			chiudi := func() {
				if ms < 0 || len(righe) < 2 {
					return
				}
				sort.Strings(righe)
				key := strings.Join(righe, "\n")
				tot++
				msTutte += ms
				if gia[key] {
					viste++
					msViste += ms
				}
				gia[key] = true
			}
			for _, l := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
				if m := reF.FindStringSubmatch(l); m != nil {
					chiudi()
					ms, _ = strconv.Atoi(m[2])
					righe = nil
				} else if m := reL.FindStringSubmatch(l); m != nil {
					righe = append(righe, m[1])
				}
			}
			chiudi()
		}
		fmt.Printf("report: %d schermate con 2+ scritte; con le stesse scritte di una già vista %d (%.0f%%), tempo di allora %d ms in media (tutte %d ms)\n",
			tot, viste, 100*float64(viste)/float64(max(1, tot)), msViste/max(1, viste), msTutte/max(1, tot))
	}
}

// REVISIONE-33 M7: in memoria solo l'impronta e i pixel sotto le scritte, mai la schermata intera,
// e mai più di maxByteViste in tutto (anche con 12 schermate 4K piene di scritte).
func TestPagineVisteMemoria(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 3840, 2160))
	for i := range img.Pix {
		img.Pix[i] = uint8(i * 7)
	}
	z := Zona{W: 3840, H: 2160}
	var p pagineViste
	// una scritta piccola: pochi KB invece di 33 MB
	p.ricorda(z, img, calcolaImpronta(img), []Blocco{{X: 100, Y: 100, W: 400, H: 30, Tradotto: "ciao"}})
	if m := p.memoria(); m != 402*32*3 {
		t.Fatalf("memoria %d", m)
	}
	if got, ok := p.cerca(z, img, calcolaImpronta(img)); !ok || got[0].Tradotto != "ciao" {
		t.Fatal("schermata non ritrovata dai ritagli")
	}
	// una pagina piena di testo (più di maxBytePagina): non si ricorda
	var p2 pagineViste
	p2.ricorda(z, img, calcolaImpronta(img), []Blocco{{X: 0, Y: 0, W: 3840, H: 1000, Tradotto: "x"}})
	if p2.memoria() != 0 || len(p2.l) != 0 {
		t.Fatal("pagina enorme ricordata")
	}
	// tante schermate diverse con scritte grandi: il tetto in byte tiene
	var p3 pagineViste
	for k := 0; k < 30; k++ {
		im := image.NewRGBA(image.Rect(0, 0, 3840, 2160))
		for i := range im.Pix {
			im.Pix[i] = uint8(k * 37)
		}
		p3.ricorda(z, im, calcolaImpronta(im), []Blocco{{X: 0, Y: 0, W: 3000, H: 600, Tradotto: "y"}})
		if m := p3.memoria(); m > maxByteViste || len(p3.l) > maxPagineViste {
			t.Fatalf("giro %d: %d byte, %d schermate", k, m, len(p3.l))
		}
	}
	if len(p3.l) == 0 {
		t.Fatal("niente in memoria")
	}
	// la memoria contata è quella vera
	tot := 0
	for _, v := range p3.l {
		for _, r := range v.ritagli {
			tot += len(r.pix)
		}
	}
	if tot != p3.memoria() {
		t.Fatalf("contati %d, veri %d", p3.memoria(), tot)
	}
}
