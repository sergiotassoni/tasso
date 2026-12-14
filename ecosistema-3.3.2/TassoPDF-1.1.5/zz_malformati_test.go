// Tasso PDF - Copyright (C) 2026 Sergio Tassoni - GPL-3.0-or-later (vedi LICENSE).

package main

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"runtime"
	"strings"
	"testing"
	"time"
)

// pdfDa: un PDF con questi oggetti (numerati da 1) e una tabella xref giusta.
func pdfDa(oggetti ...string) []byte {
	var b strings.Builder
	b.WriteString("%PDF-1.7\n")
	off := []int{}
	for i, o := range oggetti {
		off = append(off, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(oggetti)+1)
	for _, o := range off {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(oggetti)+1, x)
	return []byte(b.String())
}

// PDF costruiti male apposta: nessuno deve bloccare il programma o farlo cadere.
func TestPDFMalformatiNonBloccano(t *testing.T) {
	profondo := strings.Repeat("[", 200000) + strings.Repeat("]", 200000)
	casi := map[string][]byte{
		"albero_pagine_ciclico": pdfDa(
			"<< /Type /Catalog /Pages 2 0 R >>",
			"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
			"<< /Type /Pages /Parent 2 0 R /Kids [2 0 R] /Count 1 >>"),
		"pagina_figlia_di_se_stessa": pdfDa(
			"<< /Type /Catalog /Pages 2 0 R >>",
			"<< /Type /Pages /Kids [2 0 R] /Count 1 >>"),
		"count_enorme": pdfDa(
			"<< /Type /Catalog /Pages 2 0 R >>",
			"<< /Type /Pages /Kids [3 0 R] /Count 2147483647 >>",
			"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] >>"),
		"riferimento_a_se_stesso": pdfDa(
			"<< /Type /Catalog /Pages 2 0 R >>",
			"2 0 R"),
		"array_profondissimo": pdfDa(
			"<< /Type /Catalog /Pages 2 0 R /X "+profondo+" >>",
			"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
			"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] >>"),
		"stream_lunghezza_enorme": pdfDa(
			"<< /Type /Catalog /Pages 2 0 R >>",
			"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
			"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Contents 4 0 R >>",
			"<< /Length 99999999999 >>\nstream\nBT ET\nendstream"),
		"mediabox_vuota": pdfDa(
			"<< /Type /Catalog /Pages 2 0 R >>",
			"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
			"<< /Type /Page /Parent 2 0 R /MediaBox [ ] >>"),
		"solo_intestazione": []byte("%PDF-1.7\n"),
		"xref_ciclica":      []byte("%PDF-1.7\n1 0 obj\n<< /Type /Catalog >>\nendobj\nxref\n0 1\n0000000000 65535 f \ntrailer\n<< /Size 2 /Root 1 0 R /Prev 26 >>\nstartxref\n26\n%%EOF\n"),
	}
	for nome, dati := range casi {
		t.Run(nome, func(t *testing.T) {
			fatto := make(chan struct{})
			go func() {
				defer close(fatto)
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("panico: %v", r)
					}
				}()
				_, _ = Info(dati, "")
				_, _ = Ripara(dati, "")
				_, _ = ruota(dati, 90)
			}()
			select {
			case <-fatto:
			case <-time.After(20 * time.Second):
				t.Fatalf("%s: bloccato oltre 20 secondi", nome)
			}
		})
	}
}

// Una foto JPEG con lo specchio EXIF (orientamento 2) che dichiara 60000 x 60000 punti: prima
// veniva decodificata PRIMA del controllo delle misure (gigabyte di memoria, programma chiuso).
func TestFotoEnormeConSpecchioRifiutataSubito(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 16, 16))
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	j := buf.Bytes()
	// APP1 Exif con Orientation = 2, subito dopo SOI
	tiff := []byte{'M', 'M', 0, 42, 0, 0, 0, 8, 0, 1, 0x01, 0x12, 0, 3, 0, 0, 0, 1, 0, 2, 0, 0, 0, 0, 0, 0, 0, 0}
	seg := append([]byte("Exif\x00\x00"), tiff...)
	app1 := []byte{0xFF, 0xE1, byte((len(seg) + 2) >> 8), byte(len(seg) + 2)}
	app1 = append(app1, seg...)
	j = append(append(append([]byte{}, j[:2]...), app1...), j[2:]...)
	if orientamentoEXIF(j) != 2 {
		t.Fatal("la prova non ha l'orientamento 2")
	}
	// misure nel SOF0 (FF C0 len(2) prec(1) altezza(2) larghezza(2))
	i := bytes.Index(j, []byte{0xFF, 0xC0})
	if i < 0 {
		t.Fatal("SOF0 non trovato")
	}
	j[i+5], j[i+6], j[i+7], j[i+8] = 0xEA, 0x60, 0xEA, 0x60 // 60000 x 60000
	var prima, dopo runtime.MemStats
	runtime.ReadMemStats(&prima)
	if _, err := FotoInPDF(j); CodiceErrore(err) != "foto_grande" {
		t.Fatalf("doveva essere rifiutata come foto troppo grande: %v", err)
	}
	runtime.ReadMemStats(&dopo)
	if d := dopo.TotalAlloc - prima.TotalAlloc; d > 64<<20 {
		t.Fatalf("usati %d MB per rifiutarla", d>>20)
	}
	if misureFotoValide(20000, 20000) || !misureFotoValide(16320, 12240) || misureFotoValide(0, 10) {
		t.Fatal("limiti delle misure sbagliati")
	}
}
