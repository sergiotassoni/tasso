// Tasso PDF - Copyright (C) 2026 Sergio Tassoni - GPL-3.0-or-later (vedi LICENSE).

package main

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// jpegFalso: un JPEG vero di 16x16 con le misure del SOF0 cambiate in larg x alt.
func jpegFalso(t *testing.T, larg, alt int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	j := buf.Bytes()
	i := bytes.Index(j, []byte{0xFF, 0xC0})
	if i < 0 {
		t.Fatal("SOF0 non trovato")
	}
	j[i+5], j[i+6], j[i+7], j[i+8] = byte(alt>>8), byte(alt), byte(larg>>8), byte(larg)
	return j
}

// Comprimi con foto più leggere: un PDF di 1 KB con un'immagine 100x100 nel dizionario ma un
// JPEG che dichiara 60000x60000 non deve decodificare gigabyte (prima il programma si chiudeva).
func TestComprimiJPEGConMisureFalse(t *testing.T) {
	j := jpegFalso(t, 60000, 60000)
	pdf := pdfDa(
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Resources << /XObject << /Im1 4 0 R >> >> /Contents 5 0 R >>",
		fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width 100 /Height 100 /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode /Length %d >>\nstream\n%s\nendstream", len(j), j),
		"<< /Length 30 >>\nstream\nq 100 0 0 100 0 0 cm /Im1 Do Q\nendstream")
	var prima, dopo runtime.MemStats
	runtime.ReadMemStats(&prima)
	if _, err := Comprimi(pdf, "", true); err != nil {
		t.Logf("errore (accettabile): %v", err)
	}
	runtime.ReadMemStats(&dopo)
	if d := dopo.TotalAlloc - prima.TotalAlloc; d > 256<<20 {
		t.Fatalf("usati %d MB per un PDF di %d byte", d>>20, len(pdf))
	}
}

// pdfConImmagine: una pagina con una sola immagine (dizionario e dati dati).
func pdfConImmagine(diz string, dati []byte) []byte {
	return pdfDa(
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Resources << /XObject << /Im1 4 0 R >> >> /Contents 5 0 R >>",
		fmt.Sprintf("<< /Type /XObject /Subtype /Image %s /Length %d >>\nstream\n%s\nendstream", diz, len(dati), dati),
		"<< /Length 30 >>\nstream\nq 100 0 0 100 0 0 cm /Im1 Do Q\nendstream")
}

func immagineDelPDF(t *testing.T, pdf []byte) types.StreamDict {
	t.Helper()
	ctx, _, err := leggi(pdf, "")
	if err != nil {
		t.Fatal(err)
	}
	return immagine4(t, ctx)
}

func immagine4(t *testing.T, ctx *model.Context) types.StreamDict {
	t.Helper()
	e := ctx.XRefTable.Table[4]
	sd, ok := e.Object.(types.StreamDict)
	if !ok {
		t.Fatalf("oggetto 4 non è un'immagine: %T", e.Object)
	}
	return sd
}

// Le foto normali vengono ancora alleggerite (JPEG con misure giuste e foto Flate),
// e un flusso Flate "bomba" non viene gonfiato tutto.
func TestComprimiFotoNormaliAncoraLeggere(t *testing.T) {
	const lato = 2400
	img := image.NewRGBA(image.Rect(0, 0, lato, lato))
	for y := 0; y < lato; y++ {
		for x := 0; x < lato; x++ {
			img.Set(x, y, color.RGBA{uint8(x*7 ^ y*3), uint8(y), uint8(x), 255})
		}
	}
	var j bytes.Buffer
	if err := jpeg.Encode(&j, img, &jpeg.Options{Quality: 100}); err != nil {
		t.Fatal(err)
	}
	diz := fmt.Sprintf("/Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode", lato, lato)
	out, err := Comprimi(pdfConImmagine(diz, j.Bytes()), "", true)
	if err != nil {
		t.Fatal(err)
	}
	if w := immagineDelPDF(t, out).IntEntry("Width"); w == nil || *w != 1600 {
		t.Fatalf("JPEG giusto non rimpicciolito: larghezza %v", w)
	}

	// foto Flate RGB 8 bit
	const lf = 600
	raw := make([]byte, lf*lf*3)
	seme := uint32(1)
	for i := range raw {
		seme = seme*1664525 + 1013904223
		x, y := i/3%lf, i/3/lf
		raw[i] = byte((x+y)/5) + byte(seme>>29) // sfumatura con un po' di grana, come una foto
	}
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	zw.Write(raw)
	zw.Close()
	diz = fmt.Sprintf("/Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /FlateDecode", lf, lf)
	ctx, _, err := leggi(pdfConImmagine(diz, z.Bytes()), "")
	if err != nil {
		t.Fatal(err)
	}
	if n := alleggerisciImmagini(ctx, 1600, 65); n != 1 {
		t.Fatalf("foto Flate non alleggerita (%d)", n)
	}
	if f := immagine4(t, ctx).FilterPipeline; len(f) != 1 || f[0].Name != "DCTDecode" {
		t.Fatalf("foto Flate non riscritta in JPEG: %v", f)
	}

	// bomba: 100x100 dichiarati, 400 MB di zeri compressi
	var b bytes.Buffer
	zw = zlib.NewWriter(&b)
	zero := make([]byte, 1<<20)
	for i := 0; i < 400; i++ {
		zw.Write(zero)
	}
	zw.Close()
	diz = "/Width 100 /Height 100 /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /FlateDecode"
	ctx, _, err = leggi(pdfConImmagine(diz, b.Bytes()), "")
	if err != nil {
		t.Fatal(err)
	}
	var prima, dopo runtime.MemStats
	runtime.ReadMemStats(&prima)
	alleggerisciImmagini(ctx, 1600, 65)
	runtime.ReadMemStats(&dopo)
	if d := dopo.TotalAlloc - prima.TotalAlloc; d > 64<<20 {
		t.Fatalf("bomba Flate: usati %d MB", d>>20)
	}
}

// Le foto da 200 megapixel (Samsung: 16320 x 12240) diventano PDF: pdfcpu ne accetta al massimo
// 100 milioni di punti, quindi Tasso PDF prima le rimpicciolisce. Prima: "Non riesco a leggere".
func TestFoto200MegapixelDiventaPDF(t *testing.T) {
	if testing.Short() {
		t.Skip("prova lunga")
	}
	g := image.NewGray(image.Rect(0, 0, 16320, 12240))
	for i := range g.Pix {
		g.Pix[i] = byte(i % 13 * 9)
	}
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&buf, g); err != nil {
		t.Fatal(err)
	}
	g = nil
	runtime.GC()
	out, err := FotoInPDF(buf.Bytes())
	if err != nil {
		t.Fatalf("foto da 200 MP rifiutata: %v (%s)", err, CodiceErrore(err))
	}
	if n, err := Info(out, ""); err != nil || n.Pagine != 1 {
		t.Fatalf("PDF della foto non valido: %v %+v", err, n)
	}

	// JPEG da 110 MP: anche lui rimpicciolito e messo nel PDF
	buf.Reset()
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 11000, 10000)), &jpeg.Options{Quality: 50}); err != nil {
		t.Fatal(err)
	}
	if _, err := FotoInPDF(buf.Bytes()); err != nil {
		t.Fatalf("JPEG da 110 MP rifiutato: %v", err)
	}
}

// riduciFoto: proporzioni giuste, colori medi giusti, trasparente = bianco.
func TestRiduciFoto(t *testing.T) {
	n := image.NewNRGBA(image.Rect(0, 0, 20000, 5000)) // 100 MP, tutto trasparente
	r := riduciFoto(n)
	w, h := r.Bounds().Dx(), r.Bounds().Dy()
	if int64(w)*int64(h) > puntiRidotta || w < 4*h-4 || w > 4*h+4 {
		t.Fatalf("misure sbagliate %dx%d", w, h)
	}
	if c := r.RGBAAt(w/2, h/2); c != (color.RGBA{255, 255, 255, 255}) {
		t.Fatalf("trasparente non bianco: %v", c)
	}
	y := image.NewYCbCr(image.Rect(0, 0, 12000, 9000), image.YCbCrSubsampleRatio420)
	for i := range y.Y {
		y.Y[i] = 76
	}
	for i := range y.Cb {
		y.Cb[i], y.Cr[i] = 85, 255 // rosso
	}
	r = riduciFoto(y)
	if c := r.RGBAAt(10, 10); c.R < 240 || c.G > 15 || c.B > 15 {
		t.Fatalf("rosso diventato %v", c)
	}
	piccola := image.NewGray(image.Rect(0, 0, 100, 100))
	if r := riduciFoto(piccola); r.Bounds().Dx() != 100 {
		t.Fatal("una foto piccola non va ingrandita né rimpicciolita")
	}
	if !misureFotoValide(16320, 12240) || !troppiPuntiPerPDF(16320, 12240) || troppiPuntiPerPDF(10000, 10000) {
		t.Fatal("limiti sbagliati")
	}
}

// Nessun pacchetto copiato in third_party (non di prova) importa net/http: Tasso PDF lavora
// sempre offline e l'exe non deve contenere un client internet (meno sospetti per gli antivirus).
func TestNienteNetHTTPInThirdParty(t *testing.T) {
	err := filepath.WalkDir("third_party", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if bytes.Contains(b, []byte(`"net/http"`)) || bytes.Contains(b, []byte(`"crypto/tls"`)) {
			t.Errorf("%s importa net/http o crypto/tls", p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// pdfOscuraSegreti: due pagine; la parola SEGRETO compare nel titolo/autore/oggetto/parole
// chiave, nei metadati XMP, in un file allegato (albero /EmbeddedFiles e nota "graffetta" sulla
// pagina 2, che NON si oscura) e nel nome di una destinazione.
func pdfOscuraSegreti() []byte {
	xmp := `<x:xmpmeta xmlns:x="adobe:ns:meta/"><dc:title>SEGRETO-XMP</dc:title></x:xmpmeta>`
	all := "SEGRETO-ALLEGATO contenuto del file"
	all2 := "SEGRETO-GRAFFETTA contenuto"
	c := "BT /F1 12 Tf 50 700 Td (SEGRETO-PAGINA) Tj ET"
	return pdfConInfo(9,
		"<< /Type /Catalog /Pages 2 0 R /Metadata 6 0 R /Names << /EmbeddedFiles << /Names [(SEGRETO-NOMEFILE.txt) 7 0 R] >> /Dests << /Names [(capitolo1) [3 0 R /Fit]] >> >> /AF [7 0 R] >>",
		"<< /Type /Pages /Kids [3 0 R 10 0 R] /Count 2 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(c), c),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		fmt.Sprintf("<< /Type /Metadata /Subtype /XML /Length %d >>\nstream\n%s\nendstream", len(xmp), xmp),
		"<< /Type /Filespec /F (SEGRETO-NOMEFILE.txt) /UF (SEGRETO-NOMEFILE.txt) /EF << /F 8 0 R >> >>",
		fmt.Sprintf("<< /Type /EmbeddedFile /Length %d >>\nstream\n%s\nendstream", len(all), all),
		"<< /Title (SEGRETO-TITOLO) /Author (SEGRETO-AUTORE) /Subject (SEGRETO-OGGETTO) /Keywords (SEGRETO-PAROLE) /Creator (Word) >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Contents 13 0 R /Annots [11 0 R 14 0 R] >>",
		"<< /Type /Annot /Subtype /FileAttachment /Rect [10 10 30 30] /FS 12 0 R /Contents (SEGRETO-NOTAGRAFFETTA) >>",
		fmt.Sprintf("<< /Type /Filespec /F (x.txt) /EF << /F 15 0 R >> >>"),
		"<< /Length 14 >>\nstream\nBT ET q Q 0 g\nendstream",
		"<< /Type /Annot /Subtype /Link /Rect [100 100 200 120] /A << /S /URI /URI (https://example.com) >> >>",
		fmt.Sprintf("<< /Type /EmbeddedFile /Length %d >>\nstream\n%s\nendstream", len(all2), all2),
	)
}

// pdfConInfo: come pdfDa, con /Info = oggetto info nel trailer.
func pdfConInfo(info int, oggetti ...string) []byte {
	b := pdfDa(oggetti...)
	return bytes.Replace(b, []byte("/Root 1 0 R >>"), []byte(fmt.Sprintf("/Root 1 0 R /Info %d 0 R >>", info)), 1)
}

// Oscura toglie anche titolo, autore, oggetto, parole chiave, metadati XMP e file allegati
// (prima restavano). Il nome di una destinazione resta: lo dice l'avviso.
func TestOscuraToglieMetadatiEAllegati(t *testing.T) {
	orig := pdfOscuraSegreti()
	if _, err := Info(orig, ""); err != nil {
		t.Fatalf("PDF di prova non valido: %v", err)
	}
	out, err := Oscura(orig, "", []PaginaOscurata{{Pagina: 1, Img: pngProva(t, 60, 85, false)}})
	if err != nil {
		t.Fatal(err)
	}
	tutto := tuttiGliStream(t, out)
	for _, s := range []string{"SEGRETO-PAGINA", "SEGRETO-TITOLO", "SEGRETO-AUTORE", "SEGRETO-OGGETTO", "SEGRETO-PAROLE",
		"SEGRETO-XMP", "SEGRETO-NOMEFILE", "SEGRETO-ALLEGATO", "SEGRETO-GRAFFETTA", "SEGRETO-NOTAGRAFFETTA"} {
		if strings.Contains(tutto, s) {
			t.Errorf("%s è ancora nel file oscurato", s)
		}
	}
	ctx := leggiCtxProva(t, out)
	if ctx.PageCount != 2 {
		t.Fatal("pagine")
	}
	// la pagina 2 (non oscurata) tiene il suo link
	d, _, _, err := ctx.PageDict(bg, 2, false)
	if err != nil {
		t.Fatal(err)
	}
	a, err := ctx.DereferenceArray(d["Annots"])
	if err != nil || len(a) != 1 {
		t.Fatalf("pagina 2: doveva restare solo il link, annotazioni %v (%v)", a, err)
	}
	if !strings.Contains(tutto, "Word") {
		t.Error("le voci innocue delle proprietà (programma) non andavano tolte")
	}
}
