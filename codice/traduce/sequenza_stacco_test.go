package traduce

// Sequenza di prova dello "stacco" (priorità di Sergio, 29/11): 5 secondi a 30 fotogrammi al
// secondo, SINTETICI (nessun gioco vero): una visuale che gira dietro due scritte dell'HUD, un
// menu che scorre (con voci nuove che entrano dal basso) e il ritorno all'HUD già visto. Il ciclo
// della traduzione dello schermo è simulato a fotogrammi con le funzioni vere del pacchetto:
//   - lettura del testo (OCR di Windows) FINTA: le scritte arrivano perfette dopo 170 ms (5
//     fotogrammi; media del banco video), più 250 ms (8 fotogrammi) se il testo è nuovo e serve il
//     traduttore; la lettura parte solo quando le scritte sono ferme (controllo degli 80 ms);
//   - prima (come il ciclo fino a f33-unione): togliVecchie con seguiScritte sui pixel di tutto il
//     riquadro, la pagina scorsa nasconde tutto, mentre la pagina si muove niente scritte;
//   - dopo: inseguimento sulle lettere (inseguiPagina.aggiorna) e memoria delle scritte del gioco
//     (memoriaScritte.cerca) a ogni cambio, prima della lettura.
// Misure: fotogrammi con una scritta inglese scoperta, sfarfallii (l'italiano sparisce e torna
// mentre la scritta c'è), ritardo tra la comparsa della scritta e l'italiano (già vista / nuova),
// fotogrammi con il fondo vecchio sotto l'italiano (toppa ferma sul mondo che si muove).

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const (
	seqW, seqH   = 640, 360
	seqFotogr    = 150
	seqLettura   = 5 // fotogrammi della lettura (170 ms)
	seqTraduttor = 8 // fotogrammi in più per un testo nuovo (250 ms)
)

type scrittaSeq struct {
	testo, tradotto string
	x, y, w, h      int
}

type fotogrammaSeq struct {
	img     *image.RGBA
	scritte []scrittaSeq
	scorre  bool // le scritte si muovono rispetto al fotogramma prima (menu che scorre)
}

// mondoSeq: un mondo scuro con una trama, spostato di ox (la visuale che gira).
func mondoSeq(ox int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, seqW, seqH))
	for y := 0; y < seqH; y++ {
		for x := 0; x < seqW; x++ {
			v := uint8(40 + (tramaMondo(x-ox, y, 7) % 70))
			img.SetRGBA(x, y, color.RGBA{v / 2, v, v / 2, 255})
		}
	}
	return img
}

// lettereSeq: "lettere" chiare con larghezze e altezze diverse per ogni testo (seme), alte h.
func lettereSeq(img *image.RGBA, x, y, h int, seme int64) int {
	r := rand.New(rand.NewSource(seme))
	ink := color.RGBA{236, 232, 220, 255}
	for k := 0; k < 9+int(seme%5); k++ {
		l, alto := 3+r.Intn(8), 0
		if r.Intn(3) == 0 {
			alto = 2 + r.Intn(h/3)
		}
		for yy := y + alto; yy < y+h; yy++ {
			for xx := x; xx < x+l; xx++ {
				if image.Pt(xx, yy).In(img.Bounds()) {
					img.SetRGBA(xx, yy, ink)
				}
			}
		}
		x += l + 3 + r.Intn(3)
	}
	return x
}

func semeTesto(t string) int64 {
	var s int64 = 7
	for _, c := range t {
		s = s*31 + int64(c)
	}
	if s < 0 {
		s = -s
	}
	return s
}

// sequenzaStacco: i fotogrammi della prova.
func sequenzaStacco() []fotogrammaSeq {
	hud := []scrittaSeq{{testo: "Press E to interact", tradotto: "Premi E per interagire", x: 40, y: 30, h: 16},
		{testo: "Objective: Reach the lighthouse", tradotto: "Obiettivo: raggiungi il faro", x: 40, y: 64, h: 16}}
	var voci []scrittaSeq
	for i, v := range []string{"Continue", "New Game", "Load Game", "Settings", "Achievements", "Credits", "Extras", "Mods", "Statistics", "Quit"} {
		voci = append(voci, scrittaSeq{testo: v, tradotto: "IT " + v, x: 220, y: 60 + i*40, h: 18})
	}
	var out []fotogrammaSeq
	scorri := 0
	for f := 0; f < seqFotogr; f++ {
		var fr fotogrammaSeq
		switch {
		case f < 40 || f >= 110: // HUD, la visuale gira (5 pixel a fotogramma)
			fr.img = mondoSeq(f * 5)
			for _, s := range hud {
				s.w = lettereSeq(fr.img, s.x, s.y, s.h, semeTesto(s.testo)) - s.x
				fr.scritte = append(fr.scritte, s)
			}
		default: // menu su un pannello: fermo, poi scorre di 3 pixel a fotogramma tra 71 e 83
			fr.img = mondoSeq(200)
			pan := image.Rect(180, 20, 460, 340)
			for y := pan.Min.Y; y < pan.Max.Y; y++ {
				for x := pan.Min.X; x < pan.Max.X; x++ {
					fr.img.SetRGBA(x, y, color.RGBA{18, 20, 26, 255})
				}
			}
			if f > 70 && f <= 83 {
				scorri += 3
				fr.scorre = true
			}
			for _, s := range voci {
				s.y -= scorri
				if s.y < pan.Min.Y+4 || s.y+s.h > pan.Max.Y-4 {
					continue // fuori dal pannello
				}
				s.w = lettereSeq(fr.img, s.x, s.y, s.h, semeTesto(s.testo)) - s.x
				fr.scritte = append(fr.scritte, s)
			}
		}
		out = append(out, fr)
	}
	return out
}

// togliVecchiePrima: togliVecchie com'era prima (seguiScritte sui pixel di tutto il riquadro,
// pagina scorsa = via tutto, poi togliCambiate).
func togliVecchiePrima(img *image.RGBA, bl []Blocco) []Blocco {
	out := append([]Blocco(nil), bl...)
	var mosse []int
	for i, b := range out {
		if b.Img == nil || !zonaCambiata(b.Img, img, b) {
			continue
		}
		dx, dy, ok := spostamento2D(b.Img, img, b)
		if !ok {
			continue
		}
		n := spostaBlocco(b, dx, dy)
		if !rettBlocco(n).In(img.Bounds()) {
			continue
		}
		out[i] = n
		mosse = append(mosse, i)
	}
	rifondi(img, out, mosse)
	if paginaSpostata(img, out) {
		return nil
	}
	resto, _ := togliCambiate(img, out)
	return resto
}

type esitoSeq struct {
	Inglesi, Sfarfallii, FondoVecchio int
	IngFase                           [3]int  // inglese scoperto: HUD, menu, ritorno all'HUD
	MsMedi, MsMax                     float64 // tempo di inseguimento e memoria per fotogramma (dopo)
	RitVista, RitNuova                []int   // fotogrammi tra la comparsa e l'italiano
	Mostrate                          [][]bloccoSeq
}

type bloccoSeq struct {
	Testo, Tradotto string
	X, Y, W, H      int
	Da              int  // fotogramma da cui viene il fondo della toppa
	Vecchio         bool // il fondo sotto è cambiato da allora
}

func simulaStacco(fr []fotogrammaSeq, dopo bool) esitoSeq {
	var e esitoSeq
	noti := map[string]bool{}  // testi già nella memoria delle traduzioni
	visti := map[string]bool{} // testi già mostrati in italiano almeno una volta
	coperta := map[string]bool{}
	attesa := map[string]bool{}
	comparsa := map[string]int{}
	presente := map[string]bool{}
	ins := &inseguimento{}
	mem := &memoriaScritte{}
	mem.apri("prova", "")
	indice := map[*image.RGBA]int{}
	for i, f := range fr {
		indice[f.img] = i
	}
	var mostrate []Blocco
	lettura, pronta := -1, -1 // fotogramma letto e fotogramma in cui la lettura finisce
	t0 := time.Unix(1000, 0)
	for f, cur := range fr {
		img := cur.img
		adesso := t0.Add(time.Duration(f) * time.Second / 30)
		// lettura finita: le scritte lette (al posto di allora) sostituiscono quelle mostrate
		if lettura >= 0 && f >= pronta {
			var nuove []Blocco
			for _, s := range fr[lettura].scritte {
				b := bloccoMostrato(fr[lettura].img, s.testo, s.tradotto, s.x, s.y, s.w, s.h)
				nuove = append(nuove, b)
				noti[s.testo] = true
			}
			mostrate = nuove
			if dopo {
				mem.ricorda(fr[lettura].img, nuove)
			}
			lettura = -1
		}
		// a ogni fotogramma cambiato: le scritte mostrate si aggiornano
		if f > 0 {
			if dopo {
				t1 := time.Now()
				mostrate, _ = ins.aggiorna(img, mostrate, adesso)
				mostrate = unisciScritte(mostrate, mem.cerca(img, mostrate))
				ms := float64(time.Since(t1).Microseconds()) / 1000
				e.MsMedi += ms / float64(len(fr)-1)
				e.MsMax = max(e.MsMax, ms)
			} else {
				mostrate = togliVecchiePrima(img, mostrate)
				if cur.scorre {
					mostrate = nil // "si muove ancora": niente scritte finché non si ferma
				}
			}
		}
		// la lettura parte se non ce n'è una in corso e le scritte sono ferme (80 ms)
		fermo := !cur.scorre && (f+2 >= len(fr) || (!fr[f+1].scorre && !fr[f+2].scorre))
		if lettura < 0 && fermo && len(cur.scritte) > 0 {
			lat := seqLettura + 2
			for _, s := range cur.scritte {
				if !noti[s.testo] {
					lat += seqTraduttor
					break
				}
			}
			lettura, pronta = f, f+lat
		}
		// misure
		var foto []bloccoSeq
		for _, b := range mostrate {
			bs := bloccoSeq{Testo: b.Testo, Tradotto: b.Tradotto, X: b.X, Y: b.Y, W: b.W, H: b.H, Da: indice[b.Img]}
			if b.Img != nil && b.Img != img && fondoCambiato(b.Img, img, b) {
				bs.Vecchio = true
			}
			foto = append(foto, bs)
		}
		e.Mostrate = append(e.Mostrate, foto)
		ora := map[string]bool{}
		for _, s := range cur.scritte {
			ora[s.testo] = true
			if !presente[s.testo] { // appena comparsa (o tornata)
				comparsa[s.testo] = f
				attesa[s.testo] = true
				coperta[s.testo] = false
			}
			cop, vecchio := false, false
			for _, b := range foto {
				if b.Testo == s.testo && abs(b.X-s.x) <= 2 && abs(b.Y-s.y) <= 2 {
					cop, vecchio = true, b.Vecchio
				}
			}
			if !cop {
				e.Inglesi++
				e.IngFase[map[bool]int{true: 0, false: 1}[f < 40]+boolInt(f >= 110)]++
				if coperta[s.testo] {
					e.Sfarfallii++ // c'era l'italiano e torna l'inglese
				}
			}
			if cop && attesa[s.testo] {
				r := f - comparsa[s.testo]
				if visti[s.testo] {
					e.RitVista = append(e.RitVista, r)
				} else {
					e.RitNuova = append(e.RitNuova, r)
				}
				attesa[s.testo] = false
			}
			if cop && vecchio {
				e.FondoVecchio++
			}
			coperta[s.testo] = cop
		}
		for _, s := range cur.scritte {
			if coperta[s.testo] {
				visti[s.testo] = true
			}
		}
		for k := range presente {
			if !ora[k] {
				delete(presente, k)
			}
		}
		for k := range ora {
			presente[k] = true
		}
	}
	return e
}

func mediaFotogrammi(v []int) string {
	if len(v) == 0 {
		return "-"
	}
	s := 0
	for _, x := range v {
		s += x
	}
	return fmt.Sprintf("%.0f ms (%d casi)", float64(s)/float64(len(v))*1000/30, len(v))
}

func TestSequenzaStacco(t *testing.T) {
	budget := budgetSegui
	budgetSegui = time.Second // nella prova non conta il tempo della macchina
	defer func() { budgetSegui = budget }()
	fr := sequenzaStacco()
	prima := simulaStacco(fr, false)
	dopo := simulaStacco(fr, true)
	durata := float64(len(fr)) / 30 / 60 // minuti
	riga := func(n string, e esitoSeq) string {
		return fmt.Sprintf("%-6s inglese scoperto: %3d scritte-fotogramma (HUD %d, menu %d, ritorno %d) | sfarfallii: %2d (%.0f al minuto) | fondo vecchio sotto l'italiano: %3d | ritardo già vista: %s | nuova: %s",
			n, e.Inglesi, e.IngFase[0], e.IngFase[1], e.IngFase[2], e.Sfarfallii, float64(e.Sfarfallii)/durata, e.FondoVecchio, mediaFotogrammi(e.RitVista), mediaFotogrammi(e.RitNuova))
	}
	t.Log(riga("prima", prima))
	t.Log(riga("dopo", dopo))
	t.Logf("tempo di inseguimento + memoria per fotogramma (640x360, questa macchina): medio %.1f ms, massimo %.1f ms", dopo.MsMedi, dopo.MsMax)
	if dopo.Inglesi >= prima.Inglesi || dopo.Sfarfallii > prima.Sfarfallii {
		t.Errorf("l'inseguimento non migliora: prima %d/%d, dopo %d/%d", prima.Inglesi, prima.Sfarfallii, dopo.Inglesi, dopo.Sfarfallii)
	}
	if dopo.Sfarfallii != 0 {
		t.Errorf("dopo: %d sfarfallii", dopo.Sfarfallii)
	}
	if dir := os.Getenv("TASSO_SEQUENZA"); dir != "" { // fotogrammi e scritte per la GIF
		_ = os.MkdirAll(dir, 0o755)
		for i, f := range fr {
			if out, err := os.Create(filepath.Join(dir, fmt.Sprintf("f%03d.png", i))); err == nil {
				_ = png.Encode(out, f.img)
				out.Close()
			}
		}
		b, _ := json.Marshal(map[string]any{"prima": prima, "dopo": dopo, "righe": []string{riga("prima", prima), riga("dopo", dopo)}})
		_ = os.WriteFile(filepath.Join(dir, "esito.json"), b, 0o644)
	}
}

// La memoria delle scritte ritrova al suo posto (o poco più in là) una scritta già tradotta,
// senza lettura; non confonde una scritta quasi uguale ("150" e "151") e resta tra le sessioni.
func TestMemoriaScritte(t *testing.T) {
	img := mondoSeq(0)
	f := lettereSeq(img, 100, 100, 18, 42)
	b := bloccoMostrato(img, "Gold 150", "Oro 150", 100, 100, f-100, 18)
	dir := t.TempDir()
	m := &memoriaScritte{}
	m.apri("Gioco Prova", dir)
	m.ricorda(img, []Blocco{b})
	if err := m.salva(0); err != nil {
		t.Fatal(err)
	}
	// sessione nuova, visuale spostata dietro, scritta scesa di 6 pixel
	m2 := &memoriaScritte{}
	m2.apri("Gioco Prova", dir)
	if m2.quante() != 1 {
		t.Fatalf("memoria non riaperta: %d", m2.quante())
	}
	img2 := mondoSeq(37)
	lettereSeq(img2, 100, 106, 18, 42)
	tr := m2.cerca(img2, nil)
	if len(tr) != 1 || tr[0].Tradotto != "Oro 150" || tr[0].Y != 106 || tr[0].X != 100 || tr[0].Pulita == nil {
		t.Fatalf("scritta non ritrovata: %+v", tr)
	}
	// un'altra scritta allo stesso posto: niente
	img3 := mondoSeq(37)
	lettereSeq(img3, 100, 100, 18, 43)
	if tr := m2.cerca(img3, nil); len(tr) != 0 {
		t.Fatalf("scritta diversa presa per quella ricordata: %+v", tr)
	}
	// quasi uguale: una lettera in più accanto ("15" -> "150")
	img4 := mondoSeq(0)
	lettereSeq(img4, 100, 100, 18, 42)
	for y := 100; y < 118; y++ {
		for x := f + 1; x < f+7; x++ {
			img4.SetRGBA(x, y, color.RGBA{236, 232, 220, 255})
		}
	}
	if tr := m2.cerca(img4, nil); len(tr) != 0 {
		t.Fatalf("scritta con una lettera in più presa per quella ricordata: %+v", tr)
	}
	// una "cifra" cambiata in mezzo (un pezzo di lettere sparito)
	img5 := mondoSeq(0)
	lettereSeq(img5, 100, 100, 18, 42)
	for y := 100; y < 118; y++ {
		for x := 100 + (f-100)/2; x < 100+(f-100)/2+14; x++ {
			img5.SetRGBA(x, y, color.RGBA{30, 60, 30, 255})
		}
	}
	if tr := m2.cerca(img5, nil); len(tr) != 0 {
		t.Fatalf("scritta cambiata presa per quella ricordata: %+v", tr)
	}
}

// L'inseguimento sulle lettere: la scritta ferma con il mondo che gira dietro resta (con il fondo
// nuovo); la scritta scorsa la segue la traduzione; quella sparita in una zona vuota va via dopo
// il piccolo ritardo.
func TestInseguimentoLettere(t *testing.T) {
	img1 := mondoSeq(0)
	f := lettereSeq(img1, 50, 50, 16, 5)
	b := bloccoMostrato(img1, "Press E to interact", "Premi E per interagire", 50, 50, f-50, 16)
	ins := &inseguimento{}
	t0 := time.Unix(10, 0)
	img2 := mondoSeq(25) // la visuale gira
	lettereSeq(img2, 50, 50, 16, 5)
	out, _ := ins.aggiorna(img2, []Blocco{b}, t0)
	if len(out) != 1 || out[0].X != 50 || out[0].Y != 50 || out[0].Img != img2 {
		t.Fatalf("scritta ferma sul mondo che gira: %+v", out)
	}
	img3 := mondoSeq(25)
	lettereSeq(img3, 50, 41, 16, 5) // scorsa di 9 in su
	out, _ = ins.aggiorna(img3, out, t0.Add(33*time.Millisecond))
	if len(out) != 1 || out[0].Y != 41 {
		t.Fatalf("scritta scorsa non seguita: %+v", out)
	}
	// zona vuota (dissolvenza su fondo piatto): resta ancora un attimo, poi via
	vuota := image.NewRGBA(image.Rect(0, 0, seqW, seqH))
	for i := range vuota.Pix {
		vuota.Pix[i] = 30
	}
	o2, _ := ins.aggiorna(vuota, out, t0.Add(66*time.Millisecond))
	if len(o2) != 1 {
		t.Fatal("sparita subito: lampeggia")
	}
	o3, _ := ins.aggiorna(vuota, o2, t0.Add(66*time.Millisecond+ritardoSparizione+time.Millisecond))
	if len(o3) != 0 {
		t.Fatal("non sparisce dopo il ritardo")
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
