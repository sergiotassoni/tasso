// Tasso PDF - Copyright (C) 2026 Sergio Tassoni - GPL-3.0-or-later (vedi LICENSE).

package main

// fin331-13: i file più strani (password con emoji, file vuoto, foto troncata, limite di decodifica).

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

func TestFin13PasswordConEmoji(t *testing.T) {
	b := pdfProva([]pagProva{a4("uno")})
	for _, pw := range []string{"😀", "😀Zażółć"} {
		_, err := Proteggi(b, "", OpzProteggi{Apertura: pw})
		if CodiceErrore(err) != "pw_caratteri" {
			t.Errorf("password %q: codice %q (%v), atteso pw_caratteri", pw, CodiceErrore(err), err)
		}
	}
	// le password normali (accenti, polacco) restano buone
	for _, pw := range []string{"pässwörd", "Zażółć", "日本"} {
		if _, err := Proteggi(b, "", OpzProteggi{Apertura: pw}); err != nil {
			t.Errorf("password %q: %v", pw, err)
		}
	}
}

func TestFin13FileVuoto(t *testing.T) {
	if _, err := Info(nil, ""); CodiceErrore(err) != "file_vuoto" {
		t.Errorf("0 byte: codice %q, atteso file_vuoto", CodiceErrore(err))
	}
	if _, err := Info([]byte("ciao"), ""); CodiceErrore(err) != "non_pdf" {
		t.Errorf("testo: codice %q, atteso non_pdf", CodiceErrore(err))
	}
}

func TestFin13JPGTroncato(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 64, 48))
	for i := range img.Pix {
		img.Pix[i] = byte(i)
	}
	img.Set(1, 1, color.White)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	intero := buf.Bytes()
	if _, err := FotoInPDF(intero); err != nil {
		t.Fatalf("foto intera: %v", err)
	}
	if _, err := FotoInPDF(append(append([]byte{}, intero...), 0, 0, '\r', '\n')); err != nil {
		t.Errorf("foto intera con zeri in fondo: %v", err)
	}
	if _, err := FotoInPDF(intero[:len(intero)/3]); CodiceErrore(err) != "foto" {
		t.Errorf("foto troncata: codice %q, atteso foto", CodiceErrore(err))
	}
}

func TestFin13LimiteDecodifica(t *testing.T) {
	if got := confBase("").Limits.MaxDecodeBytes; got != 128<<20 {
		t.Errorf("MaxDecodeBytes = %d, atteso 128 MB", got)
	}
}
