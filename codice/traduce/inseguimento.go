package traduce

// Niente stacco (priorità di Sergio, 29/11): girando nel gioco o scorrendo un menu le scritte
// tornavano per un attimo in inglese, sfarfallavano e venivano rilette e ritradotte. Tre cose:
//
//  1. inseguimento sulle LETTERE: la firma di una scritta sono i pixel delle sue lettere (colore
//     dell'inchiostro) e i buchi tra le lettere (che non devono essere inchiostro). Si cerca la
//     firma nell'immagine nuova: così la traduzione segue la scritta anche quando dietro la scena
//     si muove (prima si confrontavano tutti i pixel, sfondo compreso, e con la visuale che gira
//     la scritta "non si ritrovava" e spariva);
//  2. una scritta ferma con lo sfondo che cambia resta, con il fondo ricostruito di nuovo; una
//     scritta scorsa la segue la traduzione (nel ciclo di Windows non si nasconde più tutto
//     mentre la pagina si muove); sparisce solo quella che non c'è più, e se la zona è rimasta
//     vuota (dissolvenza) dopo un piccolo ritardo, per non lampeggiare;
//  3. memoria delle scritte del gioco (memoriaScritte): le scritte già tradotte, con la firma
//     delle lettere, lo stile e la traduzione, si ritrovano nella schermata nuova SENZA aspettare
//     la lettura del testo e il traduttore, e restano da una sessione all'altra.

import (
	"encoding/json"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// puntoFirma: un punto della firma, relativo all'angolo della scritta.
type puntoFirma struct{ X, Y int16 }

// firmaLettere: i punti delle lettere e dei buchi tra le lettere di una scritta.
type firmaLettere struct {
	W, H       int
	Inchiostro color.RGBA
	Ink, Buchi []puntoFirma
}

func (f firmaLettere) valida() bool { return len(f.Ink) >= 12 && len(f.Buchi) >= 8 }

// firmaScritta: la firma della scritta b nell'immagine img (al massimo maxPunti punti di lettera e
// altrettanti di buco, sparsi su tutta la scritta).
func firmaScritta(img *image.RGBA, b Blocco, maxPunti int) firmaLettere {
	f := firmaLettere{W: b.W, H: b.H, Inchiostro: b.Inchiostro}
	if img == nil {
		return f
	}
	r := rettBlocco(b).Intersect(img.Bounds())
	if r.Dx() < 6 || r.Dy() < 4 || distanza(b.Inchiostro, b.Sfondo) < 120 {
		return f
	}
	w, h := r.Dx(), r.Dy()
	ink := make([]bool, w*h)
	vicino := make([]bool, w*h) // somiglia all'inchiostro (anche i bordi sfumati)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := img.RGBAAt(r.Min.X+x, r.Min.Y+y)
			di := distanza(c, b.Inchiostro)
			ink[y*w+x] = di < 60 && distanza(c, b.Sfondo) > 90
			vicino[y*w+x] = di < 150
		}
	}
	var pi, pb []puntoFirma
	// anche un anello di 3 pixel attorno (a destra e a sinistra): una lettera in più accanto
	// ("15" -> "150") cade lì
	bd := img.Bounds()
	for y := r.Min.Y; y < r.Max.Y; y += 2 {
		for _, x := range []int{r.Min.X - 3, r.Min.X - 2, r.Max.X + 1, r.Max.X + 2} {
			if image.Pt(x, y).In(bd) && distanza(img.RGBAAt(x, y), b.Inchiostro) >= 150 {
				pb = append(pb, puntoFirma{int16(x - b.X), int16(y - b.Y)})
			}
		}
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			if ink[i] {
				pi = append(pi, puntoFirma{int16(r.Min.X + x - b.X), int16(r.Min.Y + y - b.Y)})
				continue
			}
			buco := !vicino[i]
			for dy := -2; dy <= 2 && buco; dy++ {
				for dx := -2; dx <= 2; dx++ {
					if xx, yy := x+dx, y+dy; xx >= 0 && yy >= 0 && xx < w && yy < h && vicino[yy*w+xx] {
						buco = false
						break
					}
				}
			}
			if buco {
				pb = append(pb, puntoFirma{int16(r.Min.X + x - b.X), int16(r.Min.Y + y - b.Y)})
			}
		}
	}
	dirada := func(p []puntoFirma) []puntoFirma {
		if maxPunti <= 0 || len(p) <= maxPunti {
			return p
		}
		out := make([]puntoFirma, 0, maxPunti)
		for k := 0; k < maxPunti; k++ {
			out = append(out, p[k*len(p)/maxPunti])
		}
		return out
	}
	f.Ink, f.Buchi = dirada(pi), dirada(pb)
	return f
}

// provaFirma: in img, con la scritta all'angolo (x0, y0), quanta parte dei punti delle lettere è
// inchiostro e quanta parte dei buchi non lo è (0..1). Smette appena non può superare minimo.
func provaFirma(img *image.RGBA, f firmaLettere, x0, y0 int, minimo float64) (float64, float64) {
	bd := img.Bounds()
	if x0-3 < bd.Min.X || y0 < bd.Min.Y || x0+f.W+3 > bd.Max.X || y0+f.H > bd.Max.Y {
		return 0, 0
	}
	sbagliI := int(float64(len(f.Ink))*(1-minimo)) + 1
	ok, no := 0, 0
	for _, p := range f.Ink {
		if distanza(img.RGBAAt(x0+int(p.X), y0+int(p.Y)), f.Inchiostro) < 75 {
			ok++
		} else if no++; no >= sbagliI {
			return 0, 0
		}
	}
	sbagliB := int(float64(len(f.Buchi))*(1-minimo)) + 1
	okB, noB := 0, 0
	for _, p := range f.Buchi {
		if distanza(img.RGBAAt(x0+int(p.X), y0+int(p.Y)), f.Inchiostro) >= 60 {
			okB++
		} else if noB++; noB >= sbagliB {
			return 0, 0
		}
	}
	return float64(ok) / float64(len(f.Ink)), float64(okB) / float64(len(f.Buchi))
}

// pezziUguali: ogni pezzo della scritta (largo quanto è alta) ha quasi tutte le sue lettere al
// posto giusto: una cifra cambiata ("Gold 150" / "Gold 151") cambia un pezzo solo, poco in media.
func pezziUguali(img *image.RGBA, f firmaLettere, x0, y0 int, minimo float64) bool {
	pezzo := max(8, f.H)
	n := f.W/pezzo + 1
	ok, tot := make([]int, n), make([]int, n)
	for _, p := range f.Ink {
		k := min(n-1, max(0, int(p.X)/pezzo))
		tot[k]++
		if distanza(img.RGBAAt(x0+int(p.X), y0+int(p.Y)), f.Inchiostro) < 75 {
			ok[k]++
		}
	}
	for k := range tot {
		if tot[k] >= 6 && float64(ok[k]) < minimo*float64(tot[k]) {
			return false
		}
	}
	return true
}

// fondoCambiato: lo sfondo attorno alle lettere è cambiato tra a e b (la visuale gira dietro una
// scritta ferma): la toppa va rifatta, se no sotto l'italiano resta il mondo di prima.
func fondoCambiato(a, b *image.RGBA, bl Blocco) bool {
	r := rettBlocco(bl).Inset(-max(2, bl.Marg)).Intersect(a.Bounds()).Intersect(b.Bounds())
	tot, n := 0, 0
	for y := r.Min.Y; y < r.Max.Y; y += 2 {
		for x := r.Min.X; x < r.Max.X; x += 2 {
			c := a.RGBAAt(x, y)
			if distanza(c, bl.Inchiostro) < 100 {
				continue // lettera
			}
			tot += distanza(c, b.RGBAAt(x, y))
			n++
		}
	}
	return n > 0 && tot/n > 10
}

// soglie dell'inseguimento: lettere ritrovate e buchi ancora vuoti
const (
	sogliaInseguiInk   = 0.85
	sogliaInseguiBuchi = 0.80
	sogliaMemoriaInk   = 0.95 // memoria: più severa ("Gold 150" non è "Gold 151")
	sogliaMemoriaBuchi = 0.93
)

// trovaFirma: dove sono adesso, in img, le lettere con la firma f che erano all'angolo (x0, y0):
// lo spostamento (dx, dy) entro limX/limY, e ok. Prima prova lo stesso posto; poi cerca a passi
// di 2 e rifinisce. A parità di somiglianza vince lo spostamento più piccolo (righe uguali in
// un elenco: "ON" sotto "ON").
func trovaFirma(img *image.RGBA, f firmaLettere, x0, y0, limX, limY int, minInk, minBuchi float64) (int, int, bool) {
	if !f.valida() {
		return 0, 0, false
	}
	if a, b := provaFirma(img, f, x0, y0, minInk); a >= minInk+0.05 && b >= minBuchi {
		return 0, 0, true
	}
	minimo := min(minInk, minBuchi)
	meglio, mx, my := -1.0, 0, 0
	prova := func(dx, dy int) {
		a, b := provaFirma(img, f, x0+dx, y0+dy, minimo)
		if a < minInk || b < minBuchi {
			return
		}
		s := a + b
		if s > meglio+1e-9 || (s > meglio-1e-9 && abs(dx)+abs(dy) < abs(mx)+abs(my)) {
			meglio, mx, my = s, dx, dy
		}
	}
	for dy := -limY; dy <= limY; dy += 2 {
		for dx := -limX; dx <= limX; dx += 2 {
			prova(dx, dy)
		}
	}
	if meglio < 0 {
		return 0, 0, false
	}
	cx, cy := mx, my
	for dy := cy - 1; dy <= cy+1; dy++ {
		for dx := cx - 1; dx <= cx+1; dx++ {
			prova(dx, dy)
		}
	}
	return mx, my, true
}

// spostamentoLettere: come spostamento2D, ma sulle lettere (lo sfondo può cambiare). ferma: le
// lettere sono ancora allo stesso posto. ok=false se la firma non c'è (lettere poco distinte
// dallo sfondo): allora decide spostamento2D.
func spostamentoLettere(vecchia, nuova *image.RGBA, b Blocco) (dx, dy int, trovata, ok bool) {
	f := firmaScritta(vecchia, b, 160)
	if !f.valida() {
		return 0, 0, false, false
	}
	h := max(1, b.H/max(1, b.Righe))
	limY := min(max(4*h, 24), limiteSpostY)
	limX := min(max(3*h, 32), limiteSpostX)
	dx, dy, trovata = trovaFirma(nuova, f, b.X, b.Y, limX, limY, sogliaInseguiInk, sogliaInseguiBuchi)
	return dx, dy, trovata, true
}

// spostaBlocco: la scritta b spostata di (dx, dy), con le parole e le icone.
func spostaBlocco(b Blocco, dx, dy int) Blocco {
	n := b
	n.X, n.Y = b.X+dx, b.Y+dy
	if p := b.parole(); p != nil {
		sp := make([]ParolaOCR, len(p))
		for k, w := range p {
			w.X += float64(dx)
			w.Y += float64(dy)
			sp[k] = w
		}
		n.Pos = &sp
	}
	if n.IconaDx > 0 {
		n.IconaDx += dx
	}
	if n.IconaSx > 0 {
		n.IconaSx += dx
	}
	return n
}

// rifondi: le scritte (spostate, o ferme con lo sfondo cambiato) prendono l'immagine nuova, con
// le loro lettere inglesi cancellate lì e il fondo ricostruito di nuovo.
func rifondi(img *image.RGBA, bl []Blocco, quali []int) {
	if len(quali) == 0 {
		return
	}
	var sp []Blocco
	for _, i := range quali {
		bl[i].Img = img
		sp = append(sp, bl[i])
	}
	pul := pulisciPagina(img, sp)
	for _, i := range quali {
		bl[i].FondoX, _ = margineFondo(bl[i])
		bl[i].Fondo = fondoRicostruito(img, bl[i])
		bl[i].Pulita = pul
		bl[i].Tinta = tintaBlocco(img, bl[i])
	}
}

// ritardoSparizione: una scritta la cui zona è rimasta vuota (dissolvenza, finestrella chiusa)
// sparisce dopo questo ritardo, non al primo fotogramma: niente lampeggi.
const ritardoSparizione = 150 * time.Millisecond

// inseguimento: le scritte mostrate, fotogramma dopo fotogramma, senza aspettare la lettura.
type inseguimento struct {
	mu    sync.Mutex
	perse map[string]time.Time // scritta (testo e posto) -> quando la sua zona è rimasta vuota
}

func chiavePersa(b Blocco) string {
	return b.Testo + "\x00" + rettBlocco(b).String()
}

// aggiorna: le scritte mostrate bl nell'immagine nuova img. Restano quelle ferme, seguono quelle
// spostate, spariscono quelle cambiate o andate via (quelle sparite in una zona vuota dopo
// ritardoSparizione). cambiato: il disegno va rifatto.
func (s *inseguimento) aggiorna(img *image.RGBA, bl []Blocco, adesso time.Time) (out []Blocco, cambiato bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.perse == nil {
		s.perse = map[string]time.Time{}
	}
	out = make([]Blocco, 0, len(bl))
	var rifare []int
	inizio := time.Now()
	for _, b := range bl {
		fascia := b.Inchiostro == coloreTestoFascia && b.Sfondo == coloreFascia
		if b.Img == nil || fascia || b.Tradotto == "" {
			out = append(out, b)
			continue
		}
		if b.Img.Bounds() != img.Bounds() {
			cambiato = true
			continue
		}
		if !zonaCambiata(b.Img, img, b) {
			delete(s.perse, chiavePersa(b))
			out = append(out, b)
			if fondoCambiato(b.Img, img, b) && time.Since(inizio) <= 4*budgetSegui {
				rifare = append(rifare, len(out)-1) // ferma, ma dietro la visuale gira
				cambiato = true
			}
			continue
		}
		if time.Since(inizio) > 4*budgetSegui {
			// tempo finito: le altre restano com'erano, le sistema il fotogramma dopo
			out = append(out, b)
			continue
		}
		dx, dy, trovata, ok := spostamentoLettere(b.Img, img, b)
		if !ok { // lettere poco distinte: il confronto di prima, su tutti i pixel
			if dx, dy, ok = spostamento2D(b.Img, img, b); ok {
				trovata = true
			} else if !formaCambiata(b.Img, img, b) {
				trovata, dx, dy = true, 0, 0
			}
		}
		if trovata {
			n := spostaBlocco(b, dx, dy)
			if !rettBlocco(n).In(img.Bounds()) {
				cambiato = true
				continue
			}
			delete(s.perse, chiavePersa(b))
			out = append(out, n)
			rifare = append(rifare, len(out)-1)
			cambiato = true
			continue
		}
		// non c'è più. Se la zona è vuota (dissolvenza) resta ancora un attimo
		k := chiavePersa(b)
		if zonaVuota(img, b) {
			if t, visto := s.perse[k]; !visto {
				s.perse[k] = adesso
				out = append(out, b)
				continue
			} else if adesso.Sub(t) < ritardoSparizione {
				out = append(out, b)
				continue
			}
		}
		delete(s.perse, k)
		cambiato = true
	}
	rifondi(img, out, rifare)
	if len(s.perse) > 500 {
		clear(s.perse)
	}
	return out, cambiato
}

// inseguiPagina e memoriaPagina: quelli della traduzione dello schermo.
var (
	inseguiPagina = &inseguimento{}
	memoriaPagina = &memoriaScritte{}
)

// unisciScritte: le scritte mostrate più quelle ritrovate in memoria che non si sovrappongono.
func unisciScritte(mostrate, ritrovate []Blocco) []Blocco {
	out := append([]Blocco(nil), mostrate...)
	for _, r := range ritrovate {
		sopra := false
		for _, m := range mostrate {
			if rettBlocco(m).Overlaps(rettBlocco(r)) {
				sopra = true
				break
			}
		}
		if !sopra {
			out = append(out, r)
		}
	}
	return out
}

// --- memoria delle scritte del gioco ---

// maxMemoriaScritte: scritte ricordate per gioco.
const maxMemoriaScritte = 600

type scrittaRicordata struct {
	B     Blocco // senza immagini (Img, Pulita, Fondo, Pos)
	Firma firmaLettere
	Uso   int64
}

// memoriaScritte: le scritte tradotte di un gioco, con la firma delle lettere, ritrovabili nella
// schermata nuova prima della lettura. Si salva in un file per gioco.
type memoriaScritte struct {
	mu      sync.Mutex
	gioco   string
	file    string
	l       []scrittaRicordata
	giro    int64
	cambi   int
	salvata time.Time
}

// soloStile: la scritta senza le immagini (non si ricordano e non si salvano).
func soloStile(b Blocco) Blocco {
	b.Img, b.Pulita, b.Fondo, b.Pos = nil, nil, nil, nil
	b.GiaMostrata, b.Tenuta = false, false
	return b
}

// nomeFileGioco: un nome di file sicuro per il gioco.
func nomeFileGioco(g string) string {
	var sb strings.Builder
	for _, r := range strings.ToLower(g) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			sb.WriteRune(r)
		case sb.Len() > 0 && !strings.HasSuffix(sb.String(), "-"):
			sb.WriteByte('-')
		}
	}
	n := strings.Trim(sb.String(), "-")
	if n == "" {
		n = "gioco"
	}
	return n
}

// apri: la memoria del gioco (dal file in cartella, se c'è). Cambiando gioco si ricomincia.
func (m *memoriaScritte) apri(gioco, cartella string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if gioco == m.gioco && m.l != nil {
		return
	}
	m.gioco, m.l, m.cambi = gioco, []scrittaRicordata{}, 0
	m.file = ""
	if cartella == "" || gioco == "" {
		return
	}
	m.file = filepath.Join(cartella, nomeFileGioco(gioco)+".json")
	if b, err := os.ReadFile(m.file); err == nil {
		var l []scrittaRicordata
		if json.Unmarshal(b, &l) == nil {
			for _, s := range l {
				if s.Firma.valida() && s.B.Tradotto != "" && len(m.l) < maxMemoriaScritte {
					m.l = append(m.l, s)
					m.giro = max(m.giro, s.Uso)
				}
			}
		}
	}
}

// ricorda: le scritte mostrate (tradotte e disegnate) entrano nella memoria del gioco.
func (m *memoriaScritte) ricorda(img *image.RGBA, bl []Blocco) {
	if img == nil {
		return
	}
	var nuove []scrittaRicordata
	for _, b := range bl {
		if b.Tradotto == "" || (b.Inchiostro == coloreTestoFascia && b.Sfondo == coloreFascia) || b.Riquadro {
			continue
		}
		f := firmaScritta(img, b, 0) // tutti i punti: la memoria deve distinguere "150" da "151"
		if !f.valida() {
			continue
		}
		nuove = append(nuove, scrittaRicordata{B: soloStile(b), Firma: f})
	}
	if len(nuove) == 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, n := range nuove {
		m.giro++
		n.Uso = m.giro
		sost := false
		for i := range m.l {
			if m.l[i].B.Testo == n.B.Testo && rettBlocco(m.l[i].B) == rettBlocco(n.B) {
				m.l[i], sost = n, true
				break
			}
		}
		if !sost {
			m.l = append(m.l, n)
		}
		m.cambi++
	}
	if len(m.l) > maxMemoriaScritte { // via le meno usate
		sort.Slice(m.l, func(i, j int) bool { return m.l[i].Uso > m.l[j].Uso })
		m.l = m.l[:maxMemoriaScritte]
	}
}

// cerca: le scritte ricordate che si ritrovano in img, al loro posto o poco più in là (la
// pagina scorsa), pronte da disegnare: nessuna lettura, nessun traduttore. Le scritte che si
// sovrappongono a una già trovata, o a una già mostrata (gia), non si cercano nemmeno.
func (m *memoriaScritte) cerca(img *image.RGBA, gia []Blocco) []Blocco {
	if img == nil {
		return nil
	}
	m.mu.Lock()
	cand := append([]scrittaRicordata(nil), m.l...)
	m.mu.Unlock()
	sort.SliceStable(cand, func(i, j int) bool { return cand[i].Uso > cand[j].Uso })
	var trovate []Blocco
	var usate []int
	inizio := time.Now()
	for k, s := range cand {
		if time.Since(inizio) > 4*budgetSegui {
			break
		}
		mostrata := false
		for _, g := range gia {
			if rettBlocco(g).Overlaps(rettBlocco(s.B)) {
				mostrata = true
				break
			}
		}
		if mostrata {
			continue
		}
		h := max(1, s.B.H/max(1, s.B.Righe))
		dx, dy, ok := trovaFirma(img, s.Firma, s.B.X, s.B.Y, min(2*h, 24), min(3*h, limiteSpostY), sogliaMemoriaInk, sogliaMemoriaBuchi)
		if !ok || !pezziUguali(img, s.Firma, s.B.X+dx, s.B.Y+dy, 0.9) {
			continue
		}
		n := spostaBlocco(s.B, dx, dy)
		sopra := false
		for _, t := range trovate {
			if rettBlocco(t).Overlaps(rettBlocco(n)) {
				sopra = true
				break
			}
		}
		if sopra {
			continue
		}
		trovate = append(trovate, n)
		usate = append(usate, k)
	}
	if len(trovate) == 0 {
		return nil
	}
	idx := make([]int, len(trovate))
	for i := range trovate {
		idx[i] = i
	}
	rifondi(img, trovate, idx)
	m.mu.Lock()
	for _, k := range usate {
		m.giro++
		for i := range m.l {
			if m.l[i].B.Testo == cand[k].B.Testo && rettBlocco(m.l[i].B) == rettBlocco(cand[k].B) {
				m.l[i].Uso = m.giro
			}
		}
	}
	m.mu.Unlock()
	return trovate
}

// salva: la memoria nel file del gioco (al massimo ogni ogni, e solo se è cambiata).
func (m *memoriaScritte) salva(ogni time.Duration) error {
	m.mu.Lock()
	if m.file == "" || m.cambi == 0 || time.Since(m.salvata) < ogni {
		m.mu.Unlock()
		return nil
	}
	l := append([]scrittaRicordata(nil), m.l...)
	file := m.file
	m.cambi, m.salvata = 0, time.Now()
	m.mu.Unlock()
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

// dimentica: via tutto (lingua o glossario cambiati: le traduzioni ricordate non valgono più).
func (m *memoriaScritte) dimentica() {
	m.mu.Lock()
	m.l, m.cambi = []scrittaRicordata{}, m.cambi+1
	m.mu.Unlock()
}

// quante: scritte ricordate (per i test e il registro).
func (m *memoriaScritte) quante() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.l)
}
