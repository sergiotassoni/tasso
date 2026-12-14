// Tasso PDF - Copyright (C) 2026 Sergio Tassoni - GPL-3.0-or-later (vedi LICENSE).

package main

import (
	"regexp"
	"testing"
)

// Giro 12 (G12-07): un'annotazione RichMedia (Flash, video col suo lettore) senza azione né script è
// contenuto attivo: la fascia gialla lo dice (pdfcpu e controllo sui byte) e Ripara la toglie dalla
// pagina; il resto della pagina (un link normale) resta.
func TestG12RichMediaSenzaAzione(t *testing.T) {
	reRM := regexp.MustCompile(`/RichMedia[\s/>\]]`)
	casi := map[string][]byte{
		"diretta": pdfDa("<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
			"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Annots [ << /Type /Annot /Subtype /RichMedia /Rect [0 0 10 10] /RichMediaContent << /Type /RichMediaContent /Assets << /Names [] >> >> >> << /Type /Annot /Subtype /Link /Rect [20 20 30 30] /A << /S /URI /URI (https://example.com) >> >> ] >>"),
		"per riferimento": pdfDa("<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
			"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Annots [4 0 R] >>",
			"<< /Type /Annot /Subtype /RichMedia /Rect [0 0 10 10] /RichMediaContent 5 0 R >>",
			"<< /Type /RichMediaContent /Assets << /Names [] >> >>"),
		"nome con #xx": pdfDa("<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
			"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Annots [ << /Type /Annot /Subtype /RichM#65dia /Rect [0 0 10 10] >> ] >>"),
		"fuori dalle pagine": pdfDa("<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
			"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] >>",
			"<< /Type /Annot /Subtype /RichMedia /Rect [0 0 10 10] >>"),
	}
	for n, b := range casi {
		inf, err := Info(b, "")
		if err != nil {
			t.Fatalf("%s: Info: %v", n, err)
		}
		if !inf.Attivo {
			t.Errorf("%s: niente fascia gialla per l'annotazione RichMedia", n)
		}
		if !attivoNeiByte(b) {
			t.Errorf("%s: il controllo sui byte non vede /RichMedia", n)
		}
		out, err := Ripara(b, "")
		if err != nil {
			t.Fatalf("%s: Ripara: %v", n, err)
		}
		if reRM.MatchString(g4tutto(out)) {
			t.Errorf("%s: dopo Ripara resta /RichMedia", n)
		}
		dopo, err := Info(out, "")
		if err != nil {
			t.Fatalf("%s: Info dopo: %v", n, err)
		}
		if dopo.Attivo || attivoNeiByte(out) {
			t.Errorf("%s: dopo Ripara c'è ancora la fascia gialla (pdfcpu %v, byte %v)", n, dopo.Attivo, segniAttiviNeiByte(out))
		}
		if n == "diretta" && !regexp.MustCompile(`https://example\.com`).MatchString(g4tutto(out)) {
			t.Errorf("%s: Ripara ha tolto anche il link normale", n)
		}
	}
	// controprova: un PDF senza RichMedia non ha la fascia (/RichMediaContent da solo non conta per i byte)
	pulito := pdfDa("<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] >>")
	if inf, err := Info(pulito, ""); err != nil || inf.Attivo || attivoNeiByte(pulito) {
		t.Errorf("PDF pulito con la fascia: %v %v", err, inf)
	}
	if attivoNeiByte([]byte("1 0 obj\n<< /Type /RichMediaContent >>\nendobj\n")) {
		t.Error("/RichMediaContent non è /RichMedia")
	}
}
