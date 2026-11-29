package traduce

import (
	"context"
	"image"
	"image/color"
	"strings"
	"testing"
	"unicode/utf8"
)

// Prova dei menu del 29/11 (spazio_menu.go): spazio vero, allineamento, forme corte, ombra sfumata.

func TestFormeCorteFile(t *testing.T) {
	if !utf8.ValidString(formeCorteTSV) || strings.Contains(formeCorteTSV, "\r") {
		t.Fatal("forme-corte.tsv: UTF-8 senza ritorni a capo di Windows")
	}
	n := 0
	for i, l := range strings.Split(strings.TrimSuffix(formeCorteTSV, "\n"), "\n") {
		if strings.HasPrefix(l, "#") || l == "" {
			continue
		}
		lunga, corta, ok := strings.Cut(l, "\t")
		if !ok || strings.Contains(corta, "\t") || lunga == "" || corta == "" || strings.TrimSpace(corta) != corta {
			t.Errorf("riga %d malformata: %q", i+1, l)
			continue
		}
		if utf8.RuneCountInString(corta) >= utf8.RuneCountInString(lunga) {
			t.Errorf("riga %d: la forma corta %q non è più corta di %q", i+1, corta, lunga)
		}
		n++
	}
	if n < 20 {
		t.Fatalf("forme corte: %d", n)
	}
}

func TestFormaCorta(t *testing.T) {
	for in, atteso := range map[string]string{
		"Riconoscimenti":             "Crediti",
		"RICONOSCIMENTI":             "CREDITI",
		"Diario delle missioni":      "Missioni",
		"Sfocatura di movimento":     "Sfocatura movimento",
		"DIMENSIONE SOTTOTITOLI":     "DIM. SOTTOTITOLI",
		"Munizioni":                  "Colpi",
		"Tieni premuto per scattare": "Tieni per scattare", // forme corte dei comandi
	} {
		if got, ok := formaCorta(in); !ok || got != atteso {
			t.Errorf("formaCorta(%q) = %q %v, atteso %q", in, got, ok, atteso)
		}
	}
	if got, ok := formaCorta("Continua"); ok {
		t.Errorf("Continua non ha una forma corta: %q", got)
	}
}

// misura finta: ogni lettera larga mezzo px, le famiglie strette il 12% in meno ciascuna.
func misuraFinta(s string, px int32, fam int) int32 {
	return int32(float64(utf8.RuneCountInString(s)) * float64(px) * 0.5 * (1 - 0.12*float64(fam)))
}

func TestScegliRigaMenu(t *testing.T) {
	// ci sta intera all'85%: niente forma corta
	s := scegliRigaMenu("Riconoscimenti", 40, 25, 0, 3, 14*17, misuraFinta)
	if !s.ok || s.testo != "Riconoscimenti" || s.px < 34 || s.fam != 0 {
		t.Fatalf("intera all'85%%: %+v", s)
	}
	// non ci sta all'85%: la forma corta con lo stesso carattere, prima di quello stretto
	s = scegliRigaMenu("Munizioni", 22, 14, 0, 3, 71, misuraFinta)
	if !s.ok || s.testo != "Colpi" || s.fam != 0 || s.px != 22 {
		t.Fatalf("Munizioni nello spazio di Ammo: %+v", s)
	}
	// mai sotto l'85% nel primo giro
	if s := scegliRigaMenu("Continua", 40, 25, 0, 1, 120, misuraFinta); s.ok {
		t.Fatalf("sotto l'85%%: %+v", s)
	}
	// l'ultimo giro scende come prima
	if s := scegliRigaUltima("Continua", 40, 25, 0, 1, 120, misuraFinta); !s.ok || s.px >= 34 {
		t.Fatalf("ultimo giro: %+v", s)
	}
}

func TestLargLiberaEAllineamento(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	// allineata a sinistra con spazio misurato: tutto lo spazio libero, non solo il 40%
	b := Blocco{X: 160, Y: 764, W: 136, H: 33, Righe: 1, Em: 44, LargMax: 1756, LiberoDx: 1000, LiberoSx: 150, Img: img}
	if l := largLibera(b); l != 1000 {
		t.Errorf("Credits: %d, atteso 1000", l)
	}
	if x := inizioRiga(b, 300); x != 160 {
		t.Errorf("a sinistra parte da X: %d", x)
	}
	// non misurata: come prima (largConsentita)
	b.LiberoDx = 0
	if l := largLibera(b); l != largConsentita(b) {
		t.Errorf("non misurata: %d, atteso %d", l, largConsentita(b))
	}
	// allineata a destra: cresce verso sinistra, mai oltre il bordo destro
	v := Blocco{X: 1721, Y: 374, W: 39, H: 18, Righe: 1, Em: 24, LargMax: 195, LiberoDx: 195, LiberoSx: 287, AllDestra: true, Img: img}
	if l := largLibera(v); l != 39+287 {
		t.Errorf("OFF a destra: %d", l)
	}
	if x := inizioRiga(v, 120); x+120 != v.X+v.W {
		t.Errorf("OFF: finisce a %d, non al bordo %d", x+120, v.X+v.W)
	}
	// centrata tra le frecce (cose disegnate ai due lati alla stessa distanza)
	c := Blocco{X: 1345, Y: 657, W: 89, H: 18, Righe: 1, Em: 24, LargMax: 270, LiberoDx: 89 + 170, LiberoSx: 170, CosaDx: true, CosaSx: true, Centro: true, Img: img}
	if !centrataNelRiquadro(c) || largLibera(c) != 89+2*170 {
		t.Errorf("Medium tra le frecce: %v %d", centrataNelRiquadro(c), largLibera(c))
	}
	if x := inizioRiga(c, 200); x != 1345+44-100 {
		t.Errorf("centrata: parte da %d", x)
	}
	// suggerimento di un tasto con lo spazio misurato: non più solo l'inglese + 10%
	k := Blocco{Testo: "TOGGLE CROUCH", X: 1060, Y: 518, W: 175, H: 18, Righe: 1, Em: 24, LargMax: 600, LiberoDx: 439, Img: img}
	if !etichettaComando(k) || largRiga(k) != 439 {
		t.Errorf("TOGGLE CROUCH: comando %v, larghezza %d", etichettaComando(k), largRiga(k))
	}
}

func TestAllineaScritte(t *testing.T) {
	bl := func(testo, it string, x, y, w int) Blocco {
		return Blocco{Testo: testo, Tradotto: it, X: x, Y: y, W: w, H: 18, Righe: 1, Em: 22, LiberoDx: 300, LiberoSx: 300}
	}
	pronti := []Blocco{
		bl("Rusty Lantern", "Lanterna arrugginita", 890, 387, 234),
		bl("Quest Items", "Oggetti della missione", 890, 434, 106), // centro a 943: quasi metà schermo
		bl("Weight", "Peso", 890, 564, 66),
		bl("Quest Log", "Diario delle missioni", 1751, 75, 110),
		bl("Objective: Reach the old lighthouse", "Obiettivo: Raggiungi il vecchio faro", 1441, 113, 419),
		bl("MOUSE SENSITIVITY", "SENSIBILITÀ DEL MOUSE", 1060, 302, 210),
		bl("OFF", "DISATTIVATO", 1721, 302, 39),
	}
	pronti[1].Centro = true // come la regola "titolo a metà schermo"
	tutte := []Blocco{bl("5.0", "", 1730, 340, 30)}
	allineaScritte(1920, pronti, tutte)
	if pronti[1].Centro || pronti[1].AllDestra {
		t.Errorf("il secondo Quest Items è allineato a sinistra con la colonna: %+v", pronti[1])
	}
	if !pronti[3].AllDestra || !pronti[4].AllDestra {
		t.Errorf("missione allineata a destra: %v %v", pronti[3].AllDestra, pronti[4].AllDestra)
	}
	if !pronti[6].AllDestra {
		t.Error("OFF allineato a destra con 5.0")
	}
	// etichetta e valore non si sovrappongono
	e, v := pronti[5], pronti[6]
	if e.X+e.LiberoDx > v.X-v.LiberoSx {
		t.Errorf("etichetta fino a %d, valore da %d: si coprono", e.X+e.LiberoDx, v.X-v.LiberoSx)
	}
}

// pulsante: fondo scuro, bordo chiaro, scritta chiara (rettangoli al posto delle lettere).
func TestMisuraSpazioPulsante(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 800, 200))
	sfondo, bordo, lettera := color.RGBA{20, 22, 28, 255}, color.RGBA{150, 120, 80, 255}, color.RGBA{240, 228, 204, 255}
	riempi := func(r image.Rectangle, c color.RGBA) {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				img.SetRGBA(x, y, c)
			}
		}
	}
	riempi(img.Bounds(), sfondo)
	riempi(image.Rect(200, 50, 560, 98), bordo)
	riempi(image.Rect(201, 51, 559, 97), sfondo)
	for x := 340; x < 420; x += 10 {
		riempi(image.Rect(x, 64, x+6, 84), lettera)
	}
	b := Blocco{Testo: "Equip", X: 340, Y: 64, W: 76, H: 20, Righe: 1, Em: 24, Sfondo: sfondo, Inchiostro: lettera, LargMax: 400, SpazioSx: 300}
	misuraSpazio(img, &b)
	if !b.CosaDx || !b.CosaSx {
		t.Fatalf("bordi del pulsante non trovati: %+v", b)
	}
	if !centrataNelRiquadro(b) {
		t.Fatalf("scritta centrata nel pulsante non riconosciuta: sx %d dx %d", b.LiberoSx, b.LiberoDx-b.W)
	}
	if b.X+b.LiberoDx >= 559 || b.X-b.LiberoSx <= 201 {
		t.Fatalf("lo spazio supera il bordo: %d..%d", b.X-b.LiberoSx, b.X+b.LiberoDx)
	}
}

func TestOmbraMorbida(t *testing.T) {
	disegna := func(ombra, contorno bool) (*image.RGBA, Blocco) {
		img := image.NewRGBA(image.Rect(0, 0, 300, 100))
		sf := color.RGBA{60, 70, 90, 255}
		for i := 0; i < len(img.Pix); i += 4 {
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = sf.R, sf.G, sf.B, 255
		}
		lettere := func(x, y int) bool { return y >= 30 && y < 60 && x >= 40 && x < 240 && (x-40)%14 < 5 }
		if ombra { // ombra sfumata: 2 pixel in basso a destra, sfumata di 2
			for y := 0; y < 100; y++ {
				for x := 0; x < 300; x++ {
					n, s := 0, 0
					for v := -2; v <= 2; v++ {
						for u := -2; u <= 2; u++ {
							n++
							if lettere(x-2+u, y-2+v) {
								s++
							}
						}
					}
					if s > 0 {
						k := 255 - 180*s/n
						c := img.RGBAAt(x, y)
						img.SetRGBA(x, y, color.RGBA{uint8(int(c.R) * k / 255), uint8(int(c.G) * k / 255), uint8(int(c.B) * k / 255), 255})
					}
				}
			}
		}
		for y := 0; y < 100; y++ {
			for x := 0; x < 300; x++ {
				if contorno && !lettere(x, y) && (lettere(x-1, y) || lettere(x+1, y) || lettere(x, y-1) || lettere(x, y+1)) {
					img.SetRGBA(x, y, color.RGBA{0, 0, 0, 255})
				}
				if lettere(x, y) {
					img.SetRGBA(x, y, color.RGBA{230, 230, 220, 255})
				}
			}
		}
		return img, Blocco{X: 40, Y: 30, W: 200, H: 30, Righe: 1, Em: 40, Sfondo: sf, Inchiostro: color.RGBA{230, 230, 220, 255}}
	}
	img, b := disegna(true, false)
	ombraMorbida(img, &b)
	if !b.OmbraMorbida || !b.HaOmbraG || luce(b.OmbraGioco) >= luce(b.Sfondo) {
		t.Fatalf("ombra sfumata non trovata: %+v", b)
	}
	img, b = disegna(false, false)
	if ombraMorbida(img, &b); b.OmbraMorbida {
		t.Fatal("ombra trovata dove non c'è")
	}
	img, b = disegna(false, true)
	b.HaContorno, b.Contorno = true, color.RGBA{0, 0, 0, 255}
	if ombraMorbida(img, &b); b.OmbraMorbida || !b.HaContorno {
		t.Fatal("un bordino tutto attorno non è un'ombra")
	}
}

func TestVociMenuProva29(t *testing.T) {
	tr := NuovoTraduttore("", glossarioBase())
	for en, it := range map[string]string{
		"On": "Attivo", "ON": "ATTIVO", "Off": "Disattivato", "OFF": "DISATTIVATO",
		"TOGGLE CROUCH": "ACCOVACCIATI (ALTERNA)", "Toggle Sprint": "Scatto (alterna)",
		"Drop": "Lascia", "Hold to Sprint": "Tieni premuto per scattare",
	} {
		// (le maiuscole dell'inglese le rimette la pagina: qui conta la parola)
		if r := tr.TraduciScritta(context.Background(), en); !strings.EqualFold(r.Tradotto, it) {
			t.Errorf("%q -> %q (%s), atteso %q", en, r.Tradotto, r.Motore, it)
		}
	}
	if motivoNonTradurre(Blocco{Testo: "On", Righe: 1, Affid: letturaBuona}) == "non è testo da tradurre" {
		t.Error("On scartata come parola vuota")
	}
}

// tasti e pulsanti non si traducono mai (regola di Sergio): E, Tab e 5 restano come sono.
func TestTastiIntattiMissione(t *testing.T) {
	moz := motoreVarianti{map[string]string{
		"Press Qzva to interact, Tab for map, 5 to use medkit": "Premere Qzva per interagire, Tab per la mappa, 5 per usare il kit medico",
	}}
	tr := NuovoTraduttore("", glossarioBase(), moz)
	r := tr.TraduciScritta(context.Background(), "Press E to interact, Tab for map, 5 to use medkit")
	if r.Tradotto != "Premi E per interagire, Tab per la mappa, 5 per usare il kit medico" {
		t.Fatalf("missione con i tasti: %q (%s %s)", r.Tradotto, r.Motore, r.Errore)
	}
}
