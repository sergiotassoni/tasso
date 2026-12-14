// Tasso PDF - Copyright (C) 2026 Sergio Tassoni - GPL-3.0-or-later (vedi LICENSE).

package main

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"strings"
	"testing"
	"time"
)

// Giro 7 (G7-03): l'avviso "contenuto attivo" vede Launch/JavaScript anche dentro elenchi (array), in
// profondità, negli object stream e lungo le catene /Next, e non si blocca con i cicli.

const (
	g7cat = "<< /Type /Catalog /Pages 2 0 R >>"
	g7pag = "<< /Type /Pages /Kids [3 0 R] /Count 1 >>"
	g7pg  = "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] >>"
)

// pdfConObjStm: un PDF 1.5 con gli oggetti 1-3 normali e gli oggetti in compressi dentro un object
// stream (oggetto 4), con la tabella xref in un flusso (oggetto 5 + len(compressi)).
func pdfConObjStm(compressi ...string) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.5\n")
	normali := []string{g7cat, g7pag, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Annots [5 0 R] >>"}
	var off []int
	for i, o := range normali {
		off = append(off, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	// object stream: intestazione "num offset ..." poi gli oggetti
	var corpo, testa strings.Builder
	for i, o := range compressi {
		fmt.Fprintf(&testa, "%d %d ", 5+i, corpo.Len())
		corpo.WriteString(o + "\n")
	}
	dati := testa.String() + corpo.String()
	var z bytes.Buffer
	w := zlib.NewWriter(&z)
	w.Write([]byte(dati))
	w.Close()
	off = append(off, b.Len())
	fmt.Fprintf(&b, "4 0 obj\n<< /Type /ObjStm /N %d /First %d /Length %d /Filter /FlateDecode >>\nstream\n", len(compressi), len(testa.String()), z.Len())
	b.Write(z.Bytes())
	b.WriteString("\nendstream\nendobj\n")
	nx := 5 + len(compressi)
	xoff := b.Len()
	var righe bytes.Buffer
	riga := func(t byte, a uint32, c uint16) {
		righe.WriteByte(t)
		righe.Write([]byte{byte(a >> 24), byte(a >> 16), byte(a >> 8), byte(a)})
		righe.Write([]byte{byte(c >> 8), byte(c)})
	}
	riga(0, 0, 65535)
	for _, o := range off {
		riga(1, uint32(o), 0)
	}
	for i := range compressi {
		riga(2, 4, uint16(i))
	}
	riga(1, uint32(xoff), 0)
	fmt.Fprintf(&b, "%d 0 obj\n<< /Type /XRef /Size %d /W [1 4 2] /Root 1 0 R /Length %d >>\nstream\n", nx, nx+1, righe.Len())
	b.Write(righe.Bytes())
	fmt.Fprintf(&b, "\nendstream\nendobj\nstartxref\n%d\n%%%%EOF\n", xoff)
	return b.Bytes()
}

func annidato(n int, dentro string) string {
	return strings.Repeat("<< /a ", n) + dentro + strings.Repeat(" >>", n)
}

func TestG7PDFAttivoOvunque(t *testing.T) {
	casi := map[string][]byte{
		// i 5 casi della squadra del giro 7 (collaudo/giro7/prove/test-miei/pdf_g7_malevoli_test.go)
		"squadra: launch in Annots diretto": pdfDa(g7cat, g7pag, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Annots [ << /Type /Annot /Subtype /Link /Rect [0 0 10 10] /A << /S /Launch /F (cmd.exe) >> >> ] >>"),
		"squadra: js in Annots diretto":     pdfDa(g7cat, g7pag, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Annots [ << /Type /Annot /Subtype /Link /Rect [0 0 10 10] /A << /S /JavaScript /JS (app.alert(1)) >> >> ] >>"),
		"squadra: js in /Next array":        pdfDa("<< /Type /Catalog /Pages 2 0 R /OpenAction << /S /GoTo /D [3 0 R /Fit] /Next [ << /S /JavaScript /JS (app.alert(1)) >> ] >> >>", g7pag, g7pg),
		"squadra: js a 9 livelli":           pdfDa("<< /Type /Catalog /Pages 2 0 R /X "+annidato(9, "<< /S /JavaScript /JS (x) >>")+" >>", g7pag, g7pg),
		"squadra: launch indiretto":         pdfDa(g7cat, g7pag, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Annots [4 0 R] >>", "<< /Type /Annot /Subtype /Link /Rect [0 0 10 10] /A << /S /Launch /F (cmd.exe) >> >>"),
		// fratelli
		"js a 90 livelli (pdfcpu ne legge al massimo 100)": pdfDa("<< /Type /Catalog /Pages 2 0 R /X "+annidato(90, "<< /S /JavaScript /JS (x) >>")+" >>", g7pag, g7pg),
		"array dentro array dentro array":                  pdfDa("<< /Type /Catalog /Pages 2 0 R /X [ [ [ [ << /k [ << /S /Launch /F (a.exe) >> ] >> ] ] ] ] >>", g7pag, g7pg),
		"oggetto che è un array":                           pdfDa(g7cat, g7pag, g7pg, "[ 1 2 << /S /SubmitForm /F (http://x) >> ]"),
		"catena /Next indiretta":                           pdfDa("<< /Type /Catalog /Pages 2 0 R /OpenAction 4 0 R >>", g7pag, g7pg, "<< /S /GoTo /D [3 0 R /Fit] /Next 5 0 R >>", "<< /S /GoTo /D [3 0 R /Fit] /Next [6 0 R] >>", "<< /S /JavaScript /JS (x) >>"),
		"catena /Next ciclica con js":                      pdfDa("<< /Type /Catalog /Pages 2 0 R /OpenAction 4 0 R >>", g7pag, g7pg, "<< /S /GoTo /D [3 0 R /Fit] /Next 5 0 R >>", "<< /S /GoTo /D [3 0 R /Fit] /Next [4 0 R 6 0 R] >>", "<< /S /JavaScript /JS (x) >>"),
		"js dentro object stream":                          pdfConObjStm("<< /Type /Annot /Subtype /Link /Rect [0 0 10 10] /A 6 0 R >>", "<< /S /JavaScript /JS (app.alert(1)) >>"),
		"launch in array in objstm":                        pdfConObjStm("<< /Type /Annot /Subtype /Link /Rect [0 0 10 10] /A << /S /GoTo /D [3 0 R /Fit] /Next [ << /S /Launch /F (cmd.exe) >> ] >> >>"),
		"/AA nel dizionario di un flusso":                  pdfDa(g7cat, g7pag, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Contents 4 0 R >>", "<< /Length 0 /AA << /O << /S /JavaScript /JS (x) >> >> >>\nstream\n\nendstream"),
	}
	for n, b := range casi {
		inf, err := Info(b, "")
		if err != nil {
			t.Errorf("%s: non si legge: %v", n, err)
			continue
		}
		if !inf.Attivo {
			t.Errorf("%s: contenuto attivo NON segnalato", n)
		}
	}
	// nessun falso allarme: PDF normali, cicli innocui, /Next solo GoTo, object stream innocuo
	puliti := map[string][]byte{
		"pdf semplice":            pdfDa(g7cat, g7pag, g7pg),
		"link normale (URI)":      pdfDa(g7cat, g7pag, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Annots [ << /Type /Annot /Subtype /Link /Rect [0 0 10 10] /A << /S /URI /URI (https://example.org) >> >> ] >>"),
		"ciclo innocuo":           pdfDa(g7cat, g7pag, g7pg, "<< /Io 5 0 R /x [4 0 R] >>", "<< /Tu 4 0 R /y [[5 0 R]] >>"),
		"/Next solo GoTo ciclico": pdfDa("<< /Type /Catalog /Pages 2 0 R /OpenAction 4 0 R >>", g7pag, g7pg, "<< /S /GoTo /D [3 0 R /Fit] /Next 5 0 R >>", "<< /S /GoTo /D [3 0 R /Fit] /Next [4 0 R] >>"),
		"object stream innocuo":   pdfConObjStm("<< /Type /Annot /Subtype /Link /Rect [0 0 10 10] /A << /S /URI /URI (https://example.org) >> >>"),
		"annidato 90 innocuo":     pdfDa("<< /Type /Catalog /Pages 2 0 R /X "+annidato(90, "[ 1 2 3 ]")+" >>", g7pag, g7pg),
	}
	for n, b := range puliti {
		inf, err := Info(b, "")
		if err != nil {
			t.Errorf("%s: non si legge: %v", n, err)
			continue
		}
		if inf.Attivo {
			t.Errorf("%s: falso allarme", n)
		}
	}
}

// PDF malevoli: nessun crash, nessun blocco (cicli, annidamenti enormi, migliaia di riferimenti).
func TestG7PDFAttivoMalevoliNonBloccano(t *testing.T) {
	var molti strings.Builder
	molti.WriteString("[")
	for i := 0; i < 20000; i++ {
		molti.WriteString("4 0 R ")
	}
	molti.WriteString("]")
	var catena []string
	catena = append(catena, "<< /Type /Catalog /Pages 2 0 R /OpenAction 4 0 R >>", g7pag, g7pg)
	for i := 0; i < 3000; i++ {
		catena = append(catena, fmt.Sprintf("<< /S /GoTo /D [3 0 R /Fit] /Next %d 0 R >>", 5+i))
	}
	catena = append(catena, "<< /S /GoTo /D [3 0 R /Fit] /Next 4 0 R >>") // torna al primo
	casi := map[string][]byte{
		"autoriferimento":         pdfDa(g7cat, g7pag, g7pg, "<< /Me 4 0 R /Lista [4 0 R 4 0 R] >>"),
		"20000 riferimenti":       pdfDa(g7cat, g7pag, g7pg, "<< /L "+molti.String()+" >>"),
		"catena di 3000 /Next":    pdfDa(catena...),
		"annidato 100000 array":   pdfDa("<< /Type /Catalog /Pages 2 0 R /X "+strings.Repeat("[", 100000)+strings.Repeat("]", 100000)+" >>", g7pag, g7pg),
		"annidato 50000 diz":      pdfDa("<< /Type /Catalog /Pages 2 0 R /X "+annidato(50000, "1")+" >>", g7pag, g7pg),
		"riferimento inesistente": pdfDa("<< /Type /Catalog /Pages 2 0 R /OpenAction 99 0 R /X [ 77 0 R ] >>", g7pag, g7pg),
		"objstm rotto":            bytes.Replace(pdfConObjStm("<< /S /JavaScript /JS (x) >>"), []byte("/N 1"), []byte("/N 9"), 1),
	}
	for n, b := range casi {
		fatto := make(chan string, 1)
		go func() {
			defer func() {
				if r := recover(); r != nil {
					fatto <- fmt.Sprint("PANIC ", r)
				}
			}()
			inf, err := Info(b, "")
			fatto <- fmt.Sprintf("attivo=%v err=%v", inf.Attivo, err)
		}()
		select {
		case r := <-fatto:
			t.Logf("%-24s %s", n, r)
			if strings.HasPrefix(r, "PANIC") {
				t.Errorf("%s: %s", n, r)
			}
		case <-time.After(60 * time.Second):
			t.Errorf("%s: bloccato oltre 60 s", n)
		}
	}
}
