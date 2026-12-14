// Tasso PDF - Copyright (C) 2026 Sergio Tassoni - GPL-3.0-or-later (vedi LICENSE).

package main

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Giro 3, P2: l'ascolto della coda non gira a vuoto (aspetta l'evento o pausaCoda, mai meno di
// qualche secondo), legge subito una volta, finisce quando il programma si chiude, e una panic
// in un giro non chiude Tasso PDF: si scrive e l'ascolto continua.
func TestGiro3AscoltaCoda(t *testing.T) {
	if pausaCoda < 5*time.Second {
		t.Fatalf("pausaCoda %v: troppo corta (il disco non riposa mai)", pausaCoda)
	}
	giri, letture, errori := 0, 0, 0
	var arrivati []voceCoda
	aspetta := func(d time.Duration) bool {
		if d != pausaCoda {
			t.Errorf("attesa %v invece di %v", d, pausaCoda)
		}
		giri++
		return giri < 4 // al quarto risveglio: programma chiuso
	}
	leggi := func() []voceCoda {
		letture++
		if letture == 2 {
			panic("riga strana")
		}
		return []voceCoda{{modo: "apri", percorso: "a.pdf"}}
	}
	finito := make(chan struct{})
	go func() {
		defer close(finito)
		ascoltaCodaCon(aspetta, leggi, func(v []voceCoda) { arrivati = append(arrivati, v...) }, func(interface{}, []byte) { errori++ })
	}()
	select {
	case <-finito:
	case <-time.After(5 * time.Second):
		t.Fatal("ascoltaCodaCon non finisce")
	}
	if letture != 4 || errori != 1 || len(arrivati) != 3 {
		t.Fatalf("letture %d errori %d arrivati %d", letture, errori, len(arrivati))
	}
}

// Giro 3, P3: Tasso.exe si avvia solo se è quello installato e firmato da Sergio Tassoni.
func TestGiro3FirmaDiTasso(t *testing.T) {
	// giro 4 (G4-07): solo il soggetto esatto del certificato vero
	for _, n := range []string{"Open Source Developer Sergio Tassoni", " Open Source Developer Sergio Tassoni "} {
		if !firmatarioDiTasso(n) {
			t.Errorf("%q deve essere il firmatario di Tasso", n)
		}
	}
	for _, n := range []string{"", "Sergio", "Sergio Tassoni", "Open Source Developer, Sergio Tassoni", "  sergio   TASSONI ", "Sergio Tassoni, Ecosistema",
		"Sergio Tassonix", "XSergio Tassoni", "Microsoft Corporation", "Tassoni Sergio"} {
		if firmatarioDiTasso(n) {
			t.Errorf("%q non è il firmatario di Tasso", n)
		}
	}
	sì := func(string) bool { return true }
	no := func(string) bool { return false }
	if tassoDaAvviare(`C:\Program Files\Tasso\Tasso.exe`, sì) != `C:\Program Files\Tasso\Tasso.exe` {
		t.Error("installato e firmato: si avvia")
	}
	if tassoDaAvviare(`C:\Program Files\Tasso\Tasso.exe`, no) != "" {
		t.Error("firma non valida: non si avvia (si apre la pagina per scaricarlo)")
	}
	if tassoDaAvviare("", sì) != "" || tassoDaAvviare(`C:\x\Tasso.exe`, nil) != "" {
		t.Error("senza installazione o senza controllo della firma: niente")
	}
}

// pngSoloTesta: un PNG con la sola intestazione (misure e colori), senza i punti: basta per
// DecodeConfig e per provare che la foto si rifiuta PRIMA di aprirla.
func pngSoloTesta(w, h int, profondita, tipoColore byte) []byte {
	var b bytes.Buffer
	b.Write([]byte("\x89PNG\r\n\x1a\n"))
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], uint32(w))
	binary.BigEndian.PutUint32(ihdr[4:], uint32(h))
	ihdr[8], ihdr[9] = profondita, tipoColore
	var l [4]byte
	binary.BigEndian.PutUint32(l[:], 13)
	b.Write(l[:])
	c := append([]byte("IHDR"), ihdr...)
	b.Write(c)
	binary.BigEndian.PutUint32(l[:], crc32.ChecksumIEEE(c))
	b.Write(l[:])
	return b.Bytes()
}

// Giro 3, P6: le foto che aperte prenderebbero troppa memoria per un PC da 4 GB si rifiutano
// ("troppo grande") prima di aprirle; le foto da 200 megapixel dei telefoni passano.
func TestGiro3FotoMemoria(t *testing.T) {
	// PNG RGBA a 16 bit 20000 x 12500: 2 GB una volta aperta
	if _, err := FotoInPDF(pngSoloTesta(20000, 12500, 16, 6)); CodiceErrore(err) != "foto_grande" {
		t.Fatalf("PNG 16 bit da 2 GB: %v, atteso foto_grande", err)
	}
	// PNG RGBA a 16 bit 12000 x 10000: 960 MB
	if _, err := FotoInPDF(pngSoloTesta(12000, 10000, 16, 6)); CodiceErrore(err) != "foto_grande" {
		t.Fatalf("PNG 16 bit da 960 MB: %v, atteso foto_grande", err)
	}
	cfg := func(w, h int, m color.Model) image.Config { return image.Config{Width: w, Height: h, ColorModel: m} }
	if !configFotoValida(cfg(16320, 12240, color.YCbCrModel)) {
		t.Error("foto JPEG da 200 megapixel: deve passare")
	}
	if !configFotoValida(cfg(12000, 10000, color.NRGBAModel)) {
		t.Error("PNG a 8 bit da 120 megapixel (480 MB): deve passare")
	}
	if configFotoValida(cfg(12000, 10000, color.NRGBA64Model)) {
		t.Error("PNG a 16 bit da 120 megapixel (960 MB): troppo")
	}
	// grigio 20000 x 12500: 250 MB aperta, ma Tasso PDF la rifà a colori (4 byte per punto, 1 GB)
	if configFotoValida(cfg(20000, 12500, color.GrayModel)) {
		t.Error("PNG grigio da 250 megapixel: rifatta a colori prende 1 GB, troppo")
	}
}

// Giro 3, P4 e P5: zona "status" per l'Assistente vocale, nome sui pulsanti con la sola icona,
// contrasto elevato; il visualizzatore non può collegarsi a nessun sito (niente connect-src *).
func TestGiro3PaginaAccessibileECSP(t *testing.T) {
	b, err := os.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	h := string(b)
	for _, s := range []string{`id="annuncio" role="status" aria-live="polite"`, `id="toastX" data-tt="chiudi"`, "@media (forced-colors:active)"} {
		if !strings.Contains(h, s) {
			t.Errorf("ui/index.html: manca %s", s)
		}
	}
	js, _ := os.ReadFile("ui/app.js")
	if !strings.Contains(string(js), `annuncia($("#toastT").textContent)`) || !strings.Contains(string(js), `annuncia(testo)`) {
		t.Error("toast e avvisoBreve devono annunciare il testo")
	}
	doc, _ := os.ReadFile("ui/documento.js")
	if n := strings.Count(string(doc), `x.textContent = "✕"`); n != strings.Count(string(doc), `x.textContent = "✕"; x.title = t("elimina"); x.setAttribute("aria-label"`) {
		t.Error("ogni pulsante ✕ deve avere aria-label")
	}
	v, err := os.ReadFile("ui/pdfjs/web/viewer.html")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`connect-src([^;]*);`).FindStringSubmatch(string(v))
	if m == nil || strings.Contains(m[1], "*") || !strings.Contains(m[1], "'self'") {
		t.Errorf("viewer.html: connect-src %q", m)
	}
}
