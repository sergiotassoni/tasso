// Tasso Zip - comprime ed estrae i tuoi file.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

package main

import (
	"os"
	"strings"
	"testing"
)

// Correzioni-5 (finale-5 avvio-B AVB-01): un file arrivato dal tasto destro mentre la pagina si carica andava
// perso (ascoltaCoda partiva subito dopo SetHtml, lo toglieva dalla coda e lo mandava a una pagina senza
// window.tz). Ora ascoltaCoda parte solo quando la pagina è pronta (goCodaPronta, chiamata alla fine
// dell'avvio della pagina, dopo i file iniziali): fino ad allora i file restano nella coda.
func TestC5CodaSoloAPaginaPronta(t *testing.T) {
	leggi := func(n string) string {
		b, err := os.ReadFile(n)
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(string(b), "\r\n", "\n")
	}
	m := leggi("main_windows.go")
	sh := strings.Index(m, "w.SetHtml(")
	run := strings.Index(m, "w.Run()")
	if sh < 0 || run < sh {
		t.Fatal("non trovo SetHtml e Run")
	}
	if strings.Contains(m[sh:run], "ascoltaCoda(") {
		t.Error("ascoltaCoda parte prima che la pagina sia pronta: i file arrivati mentre carica si perdono")
	}
	b := strings.Index(m, `w.Bind("goCodaPronta"`)
	if b < 0 || !strings.Contains(m[b:b+300], "codaAvvio.Do(func() { go ascoltaCoda(codaModo) })") {
		t.Error("goCodaPronta deve far partire ascoltaCoda (una volta sola)")
	}
	h := leggi("ui/index.html")
	i := strings.Index(h, "(async function avvio() {")
	if i < 0 {
		t.Fatal("non trovo l'avvio della pagina")
	}
	a := h[i:]
	ini, pr := strings.Index(a, "if (p.length) arrivati(p,"), strings.Index(a, "goCodaPronta();")
	if ini < 0 || pr < ini {
		t.Error("la pagina chiama goCodaPronta dopo aver preso i file iniziali")
	}
	if tz := strings.Index(h, "const tz = window.tz = {"); tz < 0 || tz > i {
		t.Error("window.tz deve esistere prima dell'avvio")
	}
}
