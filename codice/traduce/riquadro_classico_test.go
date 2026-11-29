package traduce

import (
	"bufio"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

func fondoProva(w, h int, f func(x, y int) color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, f(x, y))
		}
	}
	return img
}

// scrive finte lettere bianche nel rettangolo (strisce verticali, come i tratti delle lettere)
func lettereFinte(img *image.RGBA, r image.Rectangle) {
	for y := r.Min.Y + 2; y < r.Max.Y-2; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if x%5 < 2 {
				img.SetRGBA(x, y, color.RGBA{250, 250, 250, 255})
			}
		}
	}
}

func TestFondoDifficile(t *testing.T) {
	b := Blocco{Testo: "Back to the options", X: 100, Y: 50, W: 120, H: 20, Righe: 1, Em: 18,
		Inchiostro: color.RGBA{250, 250, 250, 255}, Sfondo: color.RGBA{20, 24, 40, 255}}
	r := image.Rect(b.X, b.Y, b.X+b.W, b.Y+b.H)
	// pannello liscio (anche sfumato): sopra il testo
	liscio := fondoProva(400, 200, func(x, y int) color.RGBA { return color.RGBA{20, 24, uint8(30 + y/10), 255} })
	lettereFinte(liscio, r)
	if m := misuraSfondo(liscio, b); fondoDifficile(m, false) {
		t.Errorf("pannello liscio preso per difficile: %+v", m)
	}
	// fondo a disegno fitto (erba, rumore): riquadro classico
	fitto := fondoProva(400, 200, func(x, y int) color.RGBA {
		v := uint8((x*37 + y*91 + (x*y)%23*11) % 250)
		return color.RGBA{v / 2, v, v / 3, 255}
	})
	lettereFinte(fitto, r)
	if m := misuraSfondo(fitto, b); !fondoDifficile(m, false) {
		t.Errorf("fondo fitto preso per liscio: %+v", m)
	}
	// lettere chiare sopra un cielo con le nuvole (chiazze chiare e azzurre): riquadro classico
	nuvole := fondoProva(400, 200, func(x, y int) color.RGBA {
		if (x/14+y/9)%3 == 0 {
			return color.RGBA{235, 238, 242, 255}
		}
		return color.RGBA{110, 150, 205, 255}
	})
	lettereFinte(nuvole, r)
	bc := b
	bc.Sfondo = color.RGBA{110, 150, 205, 255}
	if m := misuraSfondo(nuvole, bc); !fondoDifficile(m, false) {
		t.Errorf("lettere bianche sulle nuvole: %+v", m)
	}
	// lettere grigie su un fondo grigio uniforme (scheda spenta di un menu): voluto dal gioco
	spento := fondoProva(400, 200, func(x, y int) color.RGBA { return color.RGBA{40, 44, 50, 255} })
	bs := b
	bs.Inchiostro, bs.Sfondo = color.RGBA{105, 110, 118, 255}, color.RGBA{40, 44, 50, 255}
	if m := misuraSfondo(spento, bs); fondoDifficile(m, false) {
		t.Errorf("scheda spenta presa per difficile: %+v", m)
	}
	// sfondo che si muove ma liscio (dissolvenza): basta la trama, non il movimento da solo
	if m := misuraSfondo(liscio, b); fondoDifficile(m, true) {
		t.Errorf("fondo liscio che si muove: %+v", m)
	}
	// colori: il giallo dei nomi resta, il grigio scuro diventa bianco
	if c := inchiostroNelRiquadro(color.RGBA{250, 220, 60, 255}); c != (color.RGBA{250, 220, 60, 255}) {
		t.Errorf("giallo cambiato: %v", c)
	}
	if c := inchiostroNelRiquadro(color.RGBA{90, 90, 90, 255}); c != coloreTestoRiquadroClassico {
		t.Errorf("grigio scuro non schiarito: %v", c)
	}
}

func TestRiquadroColonnaUguale(t *testing.T) {
	img := fondoProva(600, 400, func(x, y int) color.RGBA {
		if y > 200 { // metà sotto a disegno fitto
			v := uint8((x*37 + y*91 + (x*y)%23*11) % 160)
			return color.RGBA{v, v, v, 255}
		}
		return color.RGBA{20, 20, 30, 255}
	})
	var bl []Blocco
	for i, y := range []int{150, 180, 210, 240} {
		b := Blocco{Testo: fmt.Sprint("Voce numero ", i), X: 100, Y: y, W: 90, H: 18, Righe: 1, Em: 16,
			Inchiostro: color.RGBA{250, 250, 250, 255}, Sfondo: color.RGBA{20, 20, 30, 255}}
		lettereFinte(img, image.Rect(b.X, b.Y, b.X+b.W, b.Y+b.H))
		bl = append(bl, b)
	}
	scegliRiquadri(img, bl)
	for i := 1; i < len(bl); i++ {
		if bl[i].Riquadro != bl[0].Riquadro {
			t.Fatalf("voci della stessa colonna in modi diversi: %v %v", bl[0].Riquadro, bl[i].Riquadro)
		}
	}
}

// paroleTesseract: le parole lette da Tesseract (file .tsv), raggruppate in righe come fa l'OCR
// di Windows (per il banco dei fondi: qui Windows non c'è).
func paroleTesseract(t *testing.T, file string) []RigaOCR {
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	type par struct {
		ParolaOCR
		k string
	}
	var ps []par
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		c := strings.Split(sc.Text(), "\t")
		if len(c) < 12 || c[0] != "5" {
			continue
		}
		conf, _ := strconv.ParseFloat(c[10], 64)
		testo := strings.TrimSpace(c[11])
		if conf < 55 || testo == "" || !strings.ContainsFunc(testo, func(r rune) bool { return r >= 'A' && r <= 'z' }) {
			continue
		}
		x, _ := strconv.Atoi(c[6])
		y, _ := strconv.Atoi(c[7])
		w, _ := strconv.Atoi(c[8])
		h, _ := strconv.Atoi(c[9])
		ps = append(ps, par{ParolaOCR{T: testo, X: float64(x), Y: float64(y), W: float64(w), H: float64(h)}, c[2] + "." + c[3] + "." + c[4]})
	}
	per := map[string][]ParolaOCR{}
	var chiavi []string
	for _, p := range ps {
		if _, ok := per[p.k]; !ok {
			chiavi = append(chiavi, p.k)
		}
		per[p.k] = append(per[p.k], p.ParolaOCR)
	}
	var out []RigaOCR
	for _, k := range chiavi {
		out = append(out, RigaOCR{Parole: per[k]})
	}
	return out
}

// Banco dei fondi: i fotogrammi veri del banco video, scritte trovate con Tesseract, misura dello
// sfondo di ogni scritta. TASSO_FONDI=<cartella con .png e .tsv>; con TASSO_FONDI_OUT scrive i
// ritagli e un elenco per guardarli a occhio.
func TestBancoFondi(t *testing.T) {
	dir := os.Getenv("TASSO_FONDI")
	if dir == "" {
		t.Skip("TASSO_FONDI non impostato")
	}
	out := os.Getenv("TASSO_FONDI_OUT")
	files, _ := filepath.Glob(filepath.Join(dir, "*.png"))
	sort.Strings(files)
	var tot, riq int
	var elenco strings.Builder
	var dur time.Duration
	for _, fp := range files {
		img, err := apriImmagineRGBA(fp)
		if err != nil {
			t.Fatal(err)
		}
		righe := paroleTesseract(t, strings.TrimSuffix(fp, ".png")+".tsv")
		bl := blocchiLetti(img, righe, 1, nil, time.Now())
		var pronti []Blocco
		for _, b := range bl {
			if len(strings.Fields(b.Testo)) == 0 || b.W < 20 {
				continue
			}
			if b.Inchiostro == b.Sfondo {
				coloriBlocco(img, &b)
			}
			pronti = append(pronti, b)
		}
		t0 := time.Now()
		scegliRiquadri(img, pronti)
		dur += time.Since(t0)
		type esporta struct {
			X, Y, W, H, Righe int
			Em                float64
			Riquadro          bool
			Testo             string
			Ink               [3]uint8
		}
		var es []esporta
		for _, b := range pronti {
			es = append(es, esporta{b.X, b.Y, b.W, b.H, b.Righe, b.Em, b.Riquadro, b.Testo, [3]uint8{b.Inchiostro.R, b.Inchiostro.G, b.Inchiostro.B}})
		}
		if out != "" {
			j, _ := json.Marshal(es)
			_ = os.WriteFile(filepath.Join(out, strings.TrimSuffix(filepath.Base(fp), ".png")+".json"), j, 0o644)
		}
		for i, b := range pronti {
			m := misuraSfondo(img, b)
			tot++
			if b.Riquadro {
				riq++
			}
			nome := fmt.Sprintf("%s-%02d", strings.TrimSuffix(filepath.Base(fp), ".png"), i)
			fmt.Fprintf(&elenco, "%s\t%v\t%.1f\t%.2f\t%d\t%s\n", nome, b.Riquadro, m.Trama, m.Macchie, m.Contrasto, b.Testo)
			if out != "" {
				pad := max(6, b.H)
				r := image.Rect(b.X-pad, b.Y-pad, b.X+b.W+pad, b.Y+b.H+pad).Intersect(img.Bounds())
				sub := img.SubImage(r)
				if f, err := os.Create(filepath.Join(out, nome+".png")); err == nil {
					_ = png.Encode(f, sub)
					f.Close()
				}
			}
		}
	}
	if out != "" {
		_ = os.WriteFile(filepath.Join(out, "elenco.tsv"), []byte(elenco.String()), 0o644)
	}
	fmt.Printf("fotogrammi %d, scritte %d, nel riquadro classico %d (%.0f%%), decisione %.2f ms a scritta\n",
		len(files), tot, riq, 100*float64(riq)/float64(max(1, tot)), float64(dur.Microseconds())/1000/float64(max(1, tot)))
}

// Anteprima del riquadro classico: blocchi presi dai report del banco (posizione e traduzione
// vere) sopra i fotogrammi veri; scrive per ognuno la decisione, per disegnare la foto dopo.
// TASSO_ANTEPRIMA=<cartella con nome.png e nome.blocchi.json>.
func TestAnteprimaRiquadri(t *testing.T) {
	dir := os.Getenv("TASSO_ANTEPRIMA")
	if dir == "" {
		t.Skip("TASSO_ANTEPRIMA non impostato")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.blocchi.json"))
	for _, fj := range files {
		base := strings.TrimSuffix(fj, ".blocchi.json")
		img, err := apriImmagineRGBA(base + ".png")
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := os.ReadFile(fj)
		var in []struct {
			X, Y, W, H, Righe, Hm int
			Testo, Tradotto       string
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			t.Fatal(err)
		}
		var bl []Blocco
		hm := map[int]int{}
		for k, v := range in {
			hm[k] = v.Hm
			b := Blocco{Testo: v.Testo, Tradotto: v.Tradotto, X: v.X, Y: v.Y, W: v.W, H: v.H, Righe: max(1, v.Righe)}
			b.Em = float64(b.H) / float64(b.Righe) * 1.15
			coloriBlocco(img, &b)
			bl = append(bl, b)
		}
		scegliRiquadri(img, bl)
		type uscita struct {
			X, Y, W, H, Righe, Hm int
			Em                    float64
			Riquadro              bool
			Tradotto              string
			Ink                   [3]uint8
			Trama, Macchie        float64
			Contrasto             int
		}
		var out []uscita
		for k, b := range bl {
			m := misuraSfondo(img, b)
			ink := inchiostroNelRiquadro(b.Inchiostro)
			out = append(out, uscita{b.X, b.Y, b.W, b.H, b.Righe, hm[k], b.Em, b.Riquadro, b.Tradotto, [3]uint8{ink.R, ink.G, ink.B}, m.Trama, m.Macchie, m.Contrasto})
			fmt.Printf("%s: %q riquadro=%v trama=%.1f macchie=%.2f contrasto=%d\n", filepath.Base(base), b.Testo, b.Riquadro, m.Trama, m.Macchie, m.Contrasto)
		}
		j, _ := json.Marshal(out)
		_ = os.WriteFile(base+".decisi.json", j, 0o644)
	}
}
