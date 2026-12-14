package main

import (
	"bytes"
	"os"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
)

func TestOscuraSegnalibriTenuti(t *testing.T) {
	orig, err := os.ReadFile("testdata/segnalibri.pdf")
	if err != nil {
		t.Skip()
	}
	ctx := leggiCtxProva(t, orig)
	t.Logf("pagine %d", ctx.PageCount)
	prima, _ := api.Bookmarks(bg, bytes.NewReader(orig), nil)
	t.Logf("prima: %+v", prima)
	img := pngProva(t, 120, 170, false)
	out, err := Oscura(orig, "", []PaginaOscurata{{Pagina: 1, Img: img}})
	if err != nil {
		t.Fatal(err)
	}
	dopo, err := api.Bookmarks(bg, bytes.NewReader(out), nil)
	t.Logf("dopo: %+v err=%v", dopo, err)
	if len(dopo) == 0 {
		t.Fatal("segnalibri spariti")
	}
	if len(dopo) != 5 || dopo[0].Title != "1" || dopo[1].Title != "Capitolo 2" || dopo[4].Title != "Capitolo 5" {
		t.Fatalf("segnalibri sbagliati: %+v", dopo)
	}
}
