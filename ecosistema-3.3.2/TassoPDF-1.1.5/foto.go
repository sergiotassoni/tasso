// Tasso PDF - Copyright (C) 2026 Sergio Tassoni - GPL-3.0-or-later (vedi LICENSE).

package main

// foto.go: le foto del telefono (JPG, PNG; HEIC su Windows se il PC sa leggerlo) diventano
// pagine A4, girate per il verso giusto (l'orientamento scritto dal telefono nei dati EXIF).

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"io"
	"math"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// TipoFile: "pdf", "jpg", "png", "heic" o "" (sconosciuto), guardando i primi byte.
func TipoFile(b []byte) string {
	switch {
	case sembraPDF(b):
		return "pdf"
	case len(b) > 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		return "jpg"
	case len(b) > 8 && bytes.Equal(b[:8], []byte("\x89PNG\r\n\x1a\n")):
		return "png"
	case len(b) > 12 && string(b[4:8]) == "ftyp":
		marca := string(b[8:12])
		for _, m := range []string{"heic", "heix", "hevc", "hevx", "heim", "heis", "mif1", "msf1", "avif"} {
			if marca == m {
				return "heic"
			}
		}
	}
	return ""
}

// jpgCompleto: il JPEG finisce con il segno di fine immagine FF D9 (si accettano zeri, spazi o
// "a capo" dopo, che alcuni telefoni e programmi aggiungono).
func jpgCompleto(b []byte) bool {
	n := len(b)
	for n > 0 && (b[n-1] == 0 || b[n-1] == ' ' || b[n-1] == '\r' || b[n-1] == '\n') {
		n--
	}
	return n >= 4 && b[n-2] == 0xFF && b[n-1] == 0xD9
}

// orientamentoEXIF: il valore 1..8 del tag Orientation (0x0112) di un JPEG, 1 se non c'è.
func orientamentoEXIF(b []byte) int {
	if len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		return 1
	}
	i := 2
	for i+4 <= len(b) {
		if b[i] != 0xFF {
			return 1
		}
		marker := b[i+1]
		if marker == 0xD8 || (marker >= 0xD0 && marker <= 0xD7) || marker == 0x01 {
			i += 2
			continue
		}
		if marker == 0xDA || marker == 0xD9 { // inizio dell'immagine vera: niente EXIF
			return 1
		}
		l := int(binary.BigEndian.Uint16(b[i+2:]))
		if l < 2 || i+2+l > len(b) {
			return 1
		}
		seg := b[i+4 : i+2+l]
		if marker == 0xE1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			return leggiTIFFOrientamento(seg[6:])
		}
		i += 2 + l
	}
	return 1
}

func leggiTIFFOrientamento(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	off := int(bo.Uint32(t[4:]))
	if off < 8 || off+2 > len(t) {
		return 1
	}
	n := int(bo.Uint16(t[off:]))
	for k := 0; k < n && k < 512; k++ {
		e := off + 2 + k*12
		if e+12 > len(t) {
			return 1
		}
		if bo.Uint16(t[e:]) == 0x0112 {
			v := int(bo.Uint16(t[e+8:]))
			if v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}

// specchia: applica all'immagine le trasformazioni EXIF con lo specchio (2, 4, 5, 7), rare.
func specchia(src image.Image, o int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	var dst *image.RGBA
	if o == 5 || o == 7 {
		dst = image.NewRGBA(image.Rect(0, 0, h, w))
	} else {
		dst = image.NewRGBA(image.Rect(0, 0, w, h))
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := src.At(b.Min.X+x, b.Min.Y+y)
			switch o {
			case 2: // specchio orizzontale
				dst.Set(w-1-x, y, c)
			case 4: // specchio verticale
				dst.Set(x, h-1-y, c)
			case 5: // trasposta
				dst.Set(y, x, c)
			case 7: // trasversa
				dst.Set(h-1-y, w-1-x, c)
			default:
				dst.Set(x, y, c)
			}
		}
	}
	return dst
}

// maxLatoFoto, maxPuntiFoto: le foto più grandi che Tasso PDF accetta: 20000 punti per lato
// e in tutto 250 milioni di punti (le foto da 200 megapixel dei telefoni ci stanno). Oltre,
// il messaggio dice "troppo grande" (e non "non riesco a leggerla").
// maxPuntiPDF: pdfcpu non mette nel PDF foto oltre i 100 milioni di punti (MaxImagePixels).
// Le foto più grandi si rimpiccioliscono prima (puntiRidotta: circa 50 milioni, per una
// pagina A4 sono più di 700 punti per pollice), così diventano PDF lo stesso.
const (
	maxLatoFoto  = 20000
	maxPuntiFoto = 250_000_000
	maxPuntiPDF  = 100_000_000
	puntiRidotta = 50_000_000
)

// maxByteFoto (giro 3, P6): la memoria che una foto può prendere una volta aperta (decodificata).
// Su un PC con 4 GB, con Windows e la finestra aperti, restano circa 1,5 GB: una foto ne può usare
// al massimo 800 MB (poi c'è anche la copia rimpicciolita). Le foto da 200 megapixel dei telefoni
// (JPEG, 3 byte per punto al massimo) ci stanno; un PNG a 16 bit da 20000 x 12500 (2 GB) no:
// "troppo grande" invece di chiudere il programma.
const maxByteFoto = 800 << 20

// bytePerPunto: quanta memoria prende un punto della foto aperta, secondo i suoi colori.
func bytePerPunto(m color.Model) int64 {
	switch m {
	case color.GrayModel, color.AlphaModel:
		return 1
	case color.Gray16Model, color.Alpha16Model:
		return 2
	case color.YCbCrModel:
		return 3 // JPEG: al massimo 3 (4:4:4), di solito meno
	case color.RGBAModel, color.NRGBAModel, color.CMYKModel, color.NYCbCrAModel:
		return 4
	case color.RGBA64Model, color.NRGBA64Model:
		return 8
	}
	if _, ok := m.(color.Palette); ok {
		return 1
	}
	return 8 // sconosciuto: il caso peggiore
}

// misureFotoValide: misure accettate per una foto aperta come RGBA (4 byte per punto, come la
// apre Windows per le HEIC e come la rifà Tasso PDF).
func misureFotoValide(w, h int) bool {
	return w > 0 && h > 0 && w <= maxLatoFoto && h <= maxLatoFoto && int64(w)*int64(h) <= maxPuntiFoto &&
		int64(w)*int64(h)*4 <= maxByteFoto
}

// configFotoValida: come misureFotoValide, ma con la memoria vera secondo i colori della foto
// (un PNG a 16 bit prende il doppio).
func configFotoValida(cfg image.Config) bool {
	return misureFotoValide(cfg.Width, cfg.Height) && int64(cfg.Width)*int64(cfg.Height)*bytePerPunto(cfg.ColorModel) <= maxByteFoto
}

// troppiPuntiPerPDF: la foto supera il limite di pdfcpu e va rimpicciolita prima.
func troppiPuntiPerPDF(w, h int) bool {
	return int64(w)*int64(h) > maxPuntiPDF
}

// riduciFoto: la foto rimpicciolita (stesse proporzioni) a circa puntiRidotta punti, su fondo
// bianco (le parti trasparenti di un PNG diventano bianche, come sulla carta). Legge la foto
// riga per riga senza farne una copia intera: serve solo la memoria della foto piccola.
func riduciFoto(src image.Image) *image.RGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	f := math.Sqrt(float64(puntiRidotta) / (float64(sw) * float64(sh)))
	if f > 1 {
		f = 1
	}
	nw, nh := max(1, int(float64(sw)*f)), max(1, int(float64(sh)*f))
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	somme := make([]uint64, nw*4) // r, g, b, quanti, per ogni colonna della riga piccola
	// I tipi più comuni (JPEG, PNG a colori o grigi) si leggono direttamente, senza At():
	// su 200 milioni di punti la differenza è di molti secondi.
	yc, _ := src.(*image.YCbCr)
	rg, _ := src.(*image.RGBA)
	nr, _ := src.(*image.NRGBA)
	gr, _ := src.(*image.Gray)
	for y := 0; y < nh; y++ {
		clear(somme)
		y0, y1 := y*sh/nh, max((y+1)*sh/nh, y*sh/nh+1)
		for yy := y0; yy < y1; yy++ {
			x := 0
			for xx := 0; xx < sw; xx++ {
				for x+1 < nw && (x+1)*sw/nw <= xx {
					x++
				}
				var r, g, bl uint32
				px, py := b.Min.X+xx, b.Min.Y+yy
				switch {
				case yc != nil:
					c := yc.YCbCrAt(px, py)
					r8, g8, b8 := color.YCbCrToRGB(c.Y, c.Cb, c.Cr)
					r, g, bl = uint32(r8), uint32(g8), uint32(b8)
				case gr != nil:
					v := uint32(gr.Pix[gr.PixOffset(px, py)])
					r, g, bl = v, v, v
				case rg != nil: // premoltiplicati: si aggiunge il bianco dove è trasparente
					i := rg.PixOffset(px, py)
					bianco := 255 - uint32(rg.Pix[i+3])
					r, g, bl = uint32(rg.Pix[i])+bianco, uint32(rg.Pix[i+1])+bianco, uint32(rg.Pix[i+2])+bianco
				case nr != nil:
					i := nr.PixOffset(px, py)
					a := uint32(nr.Pix[i+3])
					bianco := 255 - a
					r, g, bl = uint32(nr.Pix[i])*a/255+bianco, uint32(nr.Pix[i+1])*a/255+bianco, uint32(nr.Pix[i+2])*a/255+bianco
				default:
					rr, gg, bb, aa := src.At(px, py).RGBA() // premoltiplicati
					bianco := 0xffff - aa
					r, g, bl = (rr+bianco)>>8, (gg+bianco)>>8, (bb+bianco)>>8
				}
				k := x * 4
				somme[k] += uint64(r)
				somme[k+1] += uint64(g)
				somme[k+2] += uint64(bl)
				somme[k+3]++
			}
		}
		for x := 0; x < nw; x++ {
			k, j := x*4, y*dst.Stride+x*4
			n := max(somme[k+3], 1)
			dst.Pix[j], dst.Pix[j+1], dst.Pix[j+2], dst.Pix[j+3] = uint8(somme[k]/n), uint8(somme[k+1]/n), uint8(somme[k+2]/n), 255
		}
	}
	return dst
}

// decodificaHEIC è impostata su Windows (heic_windows.go): usa i componenti di Windows.
var decodificaHEIC func([]byte) (image.Image, error)

// FotoInPDF: una foto diventa un PDF di una pagina A4 (verticale o orizzontale come la foto).
func FotoInPDF(data []byte) ([]byte, error) {
	tipo := TipoFile(data)
	rot := 0
	grande := false
	if tipo == "jpg" || tipo == "png" {
		// Le misure prima di tutto: una foto che dichiara 60000 x 60000 punti, decodificata
		// (specchio EXIF qui sotto, o pdfcpu dopo), chiederebbe gigabyte di memoria e il
		// programma si chiuderebbe. Prima il controllo c'era solo dopo la decodifica.
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return nil, errc("foto", err)
		}
		if !configFotoValida(cfg) {
			return nil, errc("foto_grande", nil)
		}
		grande = troppiPuntiPerPDF(cfg.Width, cfg.Height)
	}
	// rifai: la foto (già decodificata) diventa un JPEG, rimpicciolita se è troppo grande per pdfcpu.
	rifai := func(img image.Image) error {
		if b := img.Bounds(); troppiPuntiPerPDF(b.Dx(), b.Dy()) {
			img = riduciFoto(img)
		}
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92}); err != nil {
			return errc("foto", err)
		}
		data = buf.Bytes()
		return nil
	}
	switch tipo {
	case "jpg":
		// fin331-13: una foto copiata a metà (manca il segno di fine FF D9) diventerebbe una pagina
		// con l'immagine rotta senza nessun avviso.
		if !jpgCompleto(data) {
			return nil, errc("foto", errors.New("jpg troncato: manca FF D9"))
		}
		o := orientamentoEXIF(data)
		switch o {
		case 3:
			rot = 180
		case 6:
			rot = 90
		case 8:
			rot = 270
		}
		specchio := o == 2 || o == 4 || o == 5 || o == 7
		if specchio || grande {
			img, _, err := image.Decode(bytes.NewReader(data))
			if err != nil {
				return nil, errc("foto", err)
			}
			if grande {
				img = riduciFoto(img) // prima di specchiare: lo specchio lavora sulla foto piccola
			}
			if specchio {
				img = specchia(img, o)
			}
			if err := rifai(img); err != nil {
				return nil, err
			}
		}
	case "png":
		if grande {
			img, _, err := image.Decode(bytes.NewReader(data))
			if err != nil {
				return nil, errc("foto", err)
			}
			if err := rifai(img); err != nil {
				return nil, err
			}
		}
	case "heic":
		if decodificaHEIC == nil {
			return nil, errc("heic", nil)
		}
		img, err := decodificaHEIC(data)
		if CodiceErrore(err) == "foto_grande" {
			return nil, err
		}
		if err != nil {
			return nil, errc("heic", err)
		}
		if b := img.Bounds(); !misureFotoValide(b.Dx(), b.Dy()) {
			return nil, errc("foto_grande", nil)
		}
		if err := rifai(img); err != nil {
			return nil, err
		}
	default:
		return nil, errc("formato", nil)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, errc("foto", err)
	}
	if !configFotoValida(cfg) || troppiPuntiPerPDF(cfg.Width, cfg.Height) {
		return nil, errc("foto_grande", nil)
	}
	a4 := types.PaperSize["A4"]
	dim := &types.Dim{Width: a4.Width, Height: a4.Height}
	if cfg.Width > cfg.Height { // foto orizzontale: pagina orizzontale
		dim.Width, dim.Height = a4.Height, a4.Width
	}
	imp := &pdfcpu.Import{
		PageDim:  dim,
		PageSize: "A4",
		UserDim:  true,
		Pos:      types.Center,
		Scale:    0.95,
		InpUnit:  types.POINTS,
	}
	var out bytes.Buffer
	conf := confBase("")
	if err := api.ImportImages(context.Background(), nil, &out, []io.Reader{bytes.NewReader(data)}, imp, conf); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "image") {
			return nil, errc("foto", err)
		}
		return nil, classifica(err)
	}
	return ruota(out.Bytes(), rot)
}

// ---------------------------------------------------------------- HEIC: verso della foto

// Le foto HEIC (iPhone) salvano il verso nelle proprietà "irot" (rotazione in senso antiorario,
// a passi di 90°) e "imir" (specchio) dell'immagine principale. Il decodificatore di Windows
// dà i pixel così come sono, senza girarli: lo facciamo noi, nell'ordine in cui le proprietà
// sono elencate (come chiede lo standard HEIF).

// opHEIC: una trasformazione: rot = passi di 90° in senso antiorario; specchio = 0 (asse
// verticale: destra<->sinistra) o 1 (asse orizzontale: alto<->basso); -1 = nessuno.
type opHEIC struct {
	rot      int
	specchio int
}

// scatola: un "box" ISOBMFF (tipo, contenuto).
type scatola struct {
	tipo string
	dati []byte
}

// scatole: i box uno dopo l'altro in b (si ferma al primo rovinato).
func scatole(b []byte) []scatola {
	var out []scatola
	for len(b) >= 8 && len(out) < 10000 {
		dim := uint64(binary.BigEndian.Uint32(b[0:4]))
		tipo := string(b[4:8])
		testa := uint64(8)
		switch dim {
		case 1:
			if len(b) < 16 {
				return out
			}
			dim, testa = binary.BigEndian.Uint64(b[8:16]), 16
		case 0:
			dim = uint64(len(b))
		}
		if dim < testa || dim > uint64(len(b)) {
			return out
		}
		out = append(out, scatola{tipo, b[testa:dim]})
		b = b[dim:]
	}
	return out
}

func trova(bb []scatola, tipo string) []byte {
	for _, s := range bb {
		if s.tipo == tipo {
			return s.dati
		}
	}
	return nil
}

// trasformazioniHEIC: le trasformazioni (irot, imir) dell'immagine principale di un file HEIC.
func trasformazioniHEIC(data []byte) []opHEIC {
	meta := trova(scatole(data), "meta")
	if len(meta) < 4 {
		return nil
	}
	mb := scatole(meta[4:]) // meta è un "full box": 4 byte di versione e flag
	pitm := trova(mb, "pitm")
	if len(pitm) < 6 {
		return nil
	}
	var primario uint32
	if pitm[0] == 0 {
		primario = uint32(binary.BigEndian.Uint16(pitm[4:6]))
	} else if len(pitm) >= 8 {
		primario = binary.BigEndian.Uint32(pitm[4:8])
	}
	iprp := scatole(trova(mb, "iprp"))
	proprieta := scatole(trova(iprp, "ipco"))
	ipma := trova(iprp, "ipma")
	if len(ipma) < 8 {
		return nil
	}
	ver, flag := ipma[0], ipma[3]
	n := binary.BigEndian.Uint32(ipma[4:8])
	p := ipma[8:]
	for i := uint32(0); i < n && i < 100000; i++ {
		var id uint32
		if ver < 1 {
			if len(p) < 3 {
				return nil
			}
			id, p = uint32(binary.BigEndian.Uint16(p[0:2])), p[2:]
		} else {
			if len(p) < 5 {
				return nil
			}
			id, p = binary.BigEndian.Uint32(p[0:4]), p[4:]
		}
		quante := int(p[0])
		p = p[1:]
		var indici []int
		for k := 0; k < quante; k++ {
			if flag&1 != 0 {
				if len(p) < 2 {
					return nil
				}
				indici = append(indici, int(binary.BigEndian.Uint16(p[0:2])&0x7fff))
				p = p[2:]
			} else {
				if len(p) < 1 {
					return nil
				}
				indici = append(indici, int(p[0]&0x7f))
				p = p[1:]
			}
		}
		if id != primario {
			continue
		}
		var ops []opHEIC
		for _, ix := range indici {
			if ix < 1 || ix > len(proprieta) {
				continue
			}
			pr := proprieta[ix-1]
			switch {
			case pr.tipo == "irot" && len(pr.dati) >= 1:
				if r := int(pr.dati[0] & 3); r != 0 {
					ops = append(ops, opHEIC{rot: r, specchio: -1})
				}
			case pr.tipo == "imir" && len(pr.dati) >= 1:
				ops = append(ops, opHEIC{specchio: int(pr.dati[0] & 1)})
			}
		}
		return ops
	}
	return nil
}

// applicaHEIC: gira e specchia i pixel come dicono le trasformazioni.
func applicaHEIC(img image.Image, ops []opHEIC) image.Image {
	for _, op := range ops {
		b := img.Bounds()
		w, h := b.Dx(), b.Dy()
		var dst *image.RGBA
		if op.specchio >= 0 {
			dst = image.NewRGBA(image.Rect(0, 0, w, h))
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					c := img.At(b.Min.X+x, b.Min.Y+y)
					if op.specchio == 0 {
						dst.Set(w-1-x, y, c)
					} else {
						dst.Set(x, h-1-y, c)
					}
				}
			}
			img = dst
			continue
		}
		for r := 0; r < op.rot; r++ { // 90° in senso antiorario, op.rot volte
			b = img.Bounds()
			w, h = b.Dx(), b.Dy()
			dst = image.NewRGBA(image.Rect(0, 0, h, w))
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					dst.Set(y, w-1-x, img.At(b.Min.X+x, b.Min.Y+y))
				}
			}
			img = dst
		}
	}
	return img
}

// conVersoHEIC: un decodificatore HEIC che restituisce la foto già nel verso giusto.
func conVersoHEIC(dec func([]byte) (image.Image, error)) func([]byte) (image.Image, error) {
	return func(b []byte) (image.Image, error) {
		img, err := dec(b)
		if err != nil {
			return nil, err
		}
		if ops := trasformazioniHEIC(b); len(ops) > 0 {
			img = applicaHEIC(img, ops)
		}
		return img, nil
	}
}
