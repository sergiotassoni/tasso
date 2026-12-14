// Tasso PDF - Copyright (C) 2026 Sergio Tassoni - GPL-3.0-or-later (vedi LICENSE).

package main

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"image"
	"image/png"
	"io"
	"regexp"
	"testing"
)

// giro3Contiene: il testo c'è nel file, anche dentro i flussi compressi (Flate).
func giro3Contiene(b []byte, s string) bool {
	if bytes.Contains(b, []byte(s)) {
		return true
	}
	re := regexp.MustCompile(`(?s)stream\r?\n(.*?)endstream`)
	for _, m := range re.FindAllSubmatch(b, -1) {
		r, err := zlib.NewReader(bytes.NewReader(m[1]))
		if err != nil {
			continue
		}
		d, _ := io.ReadAll(r)
		if bytes.Contains(d, []byte(s)) {
			return true
		}
	}
	return false
}

func giro3Png() []byte {
	var b bytes.Buffer
	png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 20, 10)))
	return b.Bytes()
}

// Giro 3, P1: dopo Oscura nel file non resta nessuna delle stringhe segrete: testo, note,
// XMP, allegati, Proprietà (anche personalizzate), JavaScript (OpenAction, AA, Names, link,
// campi), etichette delle pagine, XFA, nomi dei livelli, dati privati. Restano solo i nomi
// interni delle destinazioni (servono ai link; lo dice l'avviso).
func TestGiro3OscuraNonLasciaTesto(t *testing.T) {
	cont := "BT /F1 12 Tf 10 100 Td (SEGRETO_PAGINA) Tj ET"
	xmp := "<x:xmpmeta><dc:title>SEGRETO_XMP</dc:title></x:xmpmeta>"
	ef := "SEGRETO_ALLEGATO"
	xfa := "<xdp><datasets><nome>SEGRETO_XFA</nome></datasets></xdp>"
	cont2 := "BT /F1 12 Tf 10 100 Td (pagina due visibile) Tj ET"
	xmp2 := "<x:xmpmeta>SEGRETO_XMP_PAGINA2</x:xmpmeta>"
	dati := pdfDa(
		"<< /Type /Catalog /Pages 2 0 R /Outlines 5 0 R /OpenAction << /S /JavaScript /JS (var s='SEGRETO_JS';) /Next << /S /JavaScript /JS (SEGRETO_NEXT) >> >> "+
			"/AA << /WC << /S /JavaScript /JS (SEGRETO_AA_CAT) >> >> /Metadata 7 0 R "+
			"/Names << /EmbeddedFiles << /Names [(a.txt) 8 0 R] >> /Dests << /Names [(destinazione) [3 0 R /Fit]] >> /JavaScript << /Names [(x) << /S /JavaScript /JS (SEGRETO_NAMEJS) >>] >> /Templates << /Names [(SEGRETO_TEMPLATE) 3 0 R] >> >> "+
			"/PageLabels << /Nums [0 << /P (SEGRETO_LABEL) >>] >> "+
			"/AcroForm << /Fields [14 0 R 15 0 R] /XFA 16 0 R >> "+
			"/OCProperties << /OCGs [17 0 R] /D << /Name (SEGRETO_OCCONF) /Order [17 0 R] >> >> >>",
		"<< /Type /Pages /Kids [3 0 R 12 0 R] /Count 2 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Resources << /Font << /F1 << /Type /Font /Subtype /Type1 /BaseFont /Helvetica >> >> >> /Contents 4 0 R /Annots [10 0 R 14 0 R] /PieceInfo << /X << /Private (SEGRETO_PIECE) >> >> /Thumb 11 0 R /AA << /O << /S /JavaScript /JS (SEGRETO_AA_PAG) >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(cont), cont),
		"<< /Type /Outlines /First 6 0 R /Last 6 0 R /Count 1 >>",
		"<< /Title (SEGRETO_SEGNALIBRO) /Parent 5 0 R /Dest [3 0 R /Fit] /A << /S /JavaScript /JS (SEGRETO_JS_SEGNALIBRO) >> >>",
		fmt.Sprintf("<< /Type /Metadata /Subtype /XML /Length %d >>\nstream\n%s\nendstream", len(xmp), xmp),
		"<< /Type /Filespec /F (a.txt) /EF << /F 9 0 R >> >>",
		fmt.Sprintf("<< /Type /EmbeddedFile /Length %d >>\nstream\n%s\nendstream", len(ef), ef),
		"<< /Type /Annot /Subtype /Text /Rect [0 0 10 10] /Contents (SEGRETO_NOTA) >>",
		"<< /Length 13 >>\nstream\nSEGRETO_THUMB\nendstream",
		// pagina 2, NON oscurata: tiene il suo testo, ma non script, XMP e dati privati
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Resources << /Font << /F1 << /Type /Font /Subtype /Type1 /BaseFont /Helvetica >> >> >> /Contents 13 0 R /Annots [18 0 R 15 0 R] /Metadata 19 0 R /PieceInfo << /Y << /Private (SEGRETO_PIECE2) >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(cont2), cont2),
		"<< /FT /Tx /T (nome) /V (SEGRETO_CAMPO) /Subtype /Widget /Rect [0 0 50 20] /P 3 0 R /AA << /K << /S /JavaScript /JS (SEGRETO_AA_CAMPO) >> >> >>",
		"<< /FT /Tx /T (altro) /V (visibile) /Subtype /Widget /Rect [0 0 50 20] /P 12 0 R /AA << /C << /S /JavaScript /JS (SEGRETO_CALCOLO) >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(xfa), xfa),
		"<< /Type /OCG /Name (SEGRETO_LIVELLO) >>",
		"<< /Type /Annot /Subtype /Link /Rect [0 0 10 10] /A << /S /JavaScript /JS (SEGRETO_LINKJS) >> >>",
		fmt.Sprintf("<< /Type /Metadata /Subtype /XML /Length %d >>\nstream\n%s\nendstream", len(xmp2), xmp2),
	)
	dati = bytes.Replace(dati, []byte("/Root 1 0 R"), []byte("/Root 1 0 R /Info << /Title (SEGRETO_INFO) /Subject (SEGRETO_SUBJ) /Cliente (SEGRETO_CLIENTE) /Producer (Tasso) >>"), 1)
	out, err := Oscura(dati, "", []PaginaOscurata{{Pagina: 1, Img: giro3Png()}})
	if err != nil {
		t.Fatalf("Oscura: %v", err)
	}
	for _, s := range []string{"SEGRETO_PAGINA", "SEGRETO_NOTA", "SEGRETO_PIECE", "SEGRETO_THUMB", "SEGRETO_SEGNALIBRO",
		"SEGRETO_JS", "SEGRETO_NEXT", "SEGRETO_AA_CAT", "SEGRETO_AA_PAG", "SEGRETO_XMP", "SEGRETO_ALLEGATO", "SEGRETO_LABEL",
		"SEGRETO_INFO", "SEGRETO_SUBJ", "SEGRETO_CLIENTE", "SEGRETO_NAMEJS", "SEGRETO_TEMPLATE", "SEGRETO_CAMPO", "SEGRETO_AA_CAMPO",
		"SEGRETO_CALCOLO", "SEGRETO_XFA", "SEGRETO_LIVELLO", "SEGRETO_OCCONF", "SEGRETO_LINKJS", "SEGRETO_XMP_PAGINA2",
		"SEGRETO_PIECE2", "SEGRETO_JS_SEGNALIBRO"} {
		if giro3Contiene(out, s) {
			t.Errorf("dopo Oscura resta nel file: %s", s)
		}
	}
	// quello che deve restare: la pagina 2, il campo della pagina 2, la destinazione, il livello rinominato
	for _, s := range []string{"pagina due visibile", "visibile", "destinazione", "Livello 1"} {
		if !giro3Contiene(out, s) {
			t.Errorf("dopo Oscura manca %q (non doveva sparire)", s)
		}
	}
	if _, err := Info(out, ""); err != nil {
		t.Fatalf("il PDF oscurato non si apre: %v", err)
	}
}

// L'OpenAction "vai a pagina" (senza script) resta.
func TestGiro3OscuraTieneVaiAPagina(t *testing.T) {
	dati := pdfDa(
		"<< /Type /Catalog /Pages 2 0 R /OpenAction [3 0 R /Fit] >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] >>",
	)
	out, err := Oscura(dati, "", []PaginaOscurata{{Pagina: 1, Img: giro3Png()}})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(out, []byte("/OpenAction")) {
		t.Error("l'OpenAction senza script deve restare")
	}
}

// Giro 3, P7: "Ripara" toglie gli script che partono da soli e le azioni Launch, ma tiene i link
// (giro 4: gli script dei campi del modulo vanno via anche loro, il campo resta).
func TestGiro3RiparaTogliAzioniAutomatiche(t *testing.T) {
	dati := pdfDa(
		"<< /Type /Catalog /Pages 2 0 R /OpenAction << /S /JavaScript /JS (SEGRETO_APERTURA) >> /AA << /WC << /S /JavaScript /JS (SEGRETO_AA) >> >> "+
			"/Names << /JavaScript << /Names [(x) << /S /JavaScript /JS (SEGRETO_NAMES) >>] >> >> /AcroForm << /Fields [5 0 R] >> >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Annots [4 0 R 5 0 R] /AA << /O << /S /JavaScript /JS (SEGRETO_PAGINA) >> >> >>",
		"<< /Type /Annot /Subtype /Link /Rect [0 0 10 10] /A << /S /Launch /F (cmd.exe) /Win << /F (calc.exe) >> >> >>",
		"<< /FT /Tx /T (importo) /Subtype /Widget /Rect [20 20 80 40] /P 3 0 R /AA << /F << /S /JavaScript /JS (FORMATO_CAMPO) >> >> >>",
	)
	out, err := Ripara(dati, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"SEGRETO_APERTURA", "SEGRETO_AA", "SEGRETO_NAMES", "SEGRETO_PAGINA", "cmd.exe", "calc.exe", "/Launch"} {
		if giro3Contiene(out, s) {
			t.Errorf("dopo Ripara resta %s", s)
		}
	}
	// giro 4 (G4-04): via anche gli script dei campi del modulo (tutte le azioni pericolose, ovunque);
	// il campo resta
	if giro3Contiene(out, "FORMATO_CAMPO") {
		t.Error("dopo Ripara resta lo script del campo del modulo")
	}
	if !giro3Contiene(out, "importo") {
		t.Error("il campo del modulo deve restare")
	}
}
