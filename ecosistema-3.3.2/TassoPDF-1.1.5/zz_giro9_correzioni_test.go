// Tasso PDF - Copyright (C) 2026 Sergio Tassoni - GPL-3.0-or-later (vedi LICENSE).

package main

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

// Giro 9 (G9-01, G9-02). Test di COMPORTAMENTO: la fascia gialla (Info.Attivo), i due controlli che la
// decidono (pdfcpu e byte grezzi) e le copie di Ripara e Oscura, rilette con un conteggio indipendente
// fatto qui (g9Conta), che non usa il codice di Tasso PDF.

// I 33 PDF trappola della squadra del giro 9 (testdata/giro9). Solo 22 e 23 sono puliti.
var g9Puliti = map[string]bool{"22-controllo-pulito.pdf": true, "23-controllo-oa-dest.pdf": true}

// Dove il controllo sui byte grezzi da solo NON può vedere niente (lo vede pdfcpu): un riferimento a
// un oggetto che non c'è (nessun nome pericoloso nel file), un allegato (non è un'azione) e un PDF
// cifrato con le azioni dentro un object stream (i flussi cifrati non si aprono senza chiave).
var g9CiecoGrezzo = map[string]bool{"19-S-mancante.pdf": true, "21-allegato-subtype-objstm.pdf": true, "26-cifrato-aes128-objstm.pdf": true}

func g9Password(nome string) string {
	if strings.Contains(nome, "pw-abc") {
		return "abc"
	}
	return ""
}

func g9File(t *testing.T) []string {
	t.Helper()
	fs, err := filepath.Glob(filepath.Join("testdata", "giro9", "*.pdf"))
	if err != nil || len(fs) != 33 {
		t.Fatalf("servono i 33 PDF trappola in testdata/giro9 (trovati %d, %v)", len(fs), err)
	}
	sort.Strings(fs)
	return fs
}

// TestG9FasciaSuTutteLeTrappole: la fascia compare in tutti i 31 PDF con contenuto attivo e in nessuno
// dei 2 puliti; ognuno dei due controlli, da solo, la accende dove può vedere.
func TestG9FasciaSuTutteLeTrappole(t *testing.T) {
	for _, f := range g9File(t) {
		nome := filepath.Base(f)
		b, _ := os.ReadFile(f)
		atteso := !g9Puliti[nome]
		inf, err := Info(b, g9Password(nome))
		if err != nil {
			t.Errorf("%s: Info: %v", nome, err)
			continue
		}
		if inf.Attivo != atteso {
			t.Errorf("%s: fascia gialla=%v, attesa %v", nome, inf.Attivo, atteso)
		}
		ctx, _, err := leggi(b, g9Password(nome))
		if err != nil {
			t.Errorf("%s: leggi: %v", nome, err)
			continue
		}
		if got := haContenutoAttivo(ctx); got != atteso {
			t.Errorf("%s: controllo pdfcpu=%v, atteso %v", nome, got, atteso)
		}
		grezzo := segniAttiviNeiByte(b)
		switch {
		case !atteso && len(grezzo) > 0:
			t.Errorf("%s: falso allarme del controllo sui byte: %v", nome, grezzo)
		case atteso && !g9CiecoGrezzo[nome] && len(grezzo) == 0:
			t.Errorf("%s: il controllo sui byte non vede niente", nome)
		}
	}
}

// TestG9OggettoIlleggibile (G9-01): un oggetto che pdfcpu lascia vuoto (nome rovinato /a#zz nello stesso
// oggetto) vale "nel dubbio attivo" anche per il solo controllo pdfcpu, e le copie di Ripara e Oscura
// non tengono il link al programma. Un oggetto scritto proprio "null" invece non accende niente.
func TestG9OggettoIlleggibile(t *testing.T) {
	var img bytes.Buffer
	png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 8, 8)))
	for _, n := range []string{"14-nome-rovinato.pdf", "30-oa-nome-rovinato.pdf", "31-next-nome-rovinato.pdf", "32-AA-pagina-rovinato.pdf", "33-incr-rovinato.pdf"} {
		b, err := os.ReadFile(filepath.Join("testdata", "giro9", n))
		if err != nil {
			t.Fatal(err)
		}
		ctx, _, err := leggi(b, "")
		if err != nil {
			t.Fatalf("%s: %v", n, err)
		}
		if !haContenutoAttivo(ctx) {
			t.Errorf("%s: il controllo pdfcpu non accende la fascia", n)
		}
		r, err := Ripara(b, "")
		if err != nil {
			t.Fatalf("%s: Ripara: %v", n, err)
		}
		o, err := Oscura(b, "", []PaginaOscurata{{Pagina: 1, Img: img.Bytes()}})
		if err != nil {
			t.Fatalf("%s: Oscura: %v", n, err)
		}
		for tipo, copia := range map[string][]byte{"Ripara": r, "Oscura": o} {
			c := g9Conta(copia)
			for _, k := range []string{"/Launch", "/JavaScript", "/JS", "cmd.exe", "app.alert"} {
				if c[k] > 0 {
					t.Errorf("%s: la copia di %s tiene %s", n, tipo, k)
				}
			}
			if inf, err := Info(copia, ""); err != nil || inf.Attivo {
				t.Errorf("%s: copia di %s: attivo=%v err=%v", n, tipo, inf.Attivo, err)
			}
		}
	}
	// controllo: "9 0 obj null endobj" è null davvero (un link senza azione): niente fascia
	pulito := pdfDa("<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Annots [4 0 R] >>",
		"<< /Type /Annot /Subtype /Link /Rect [0 0 10 10] /A 5 0 R >>", "null")
	if inf, err := Info(pulito, ""); err != nil || inf.Attivo {
		t.Errorf("oggetto null scritto a mano: attivo=%v err=%v", inf.Attivo, err)
	}
	// ma lo stesso link verso un oggetto che pdfcpu non legge: fascia
	rovinato := pdfDa("<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Annots [4 0 R] >>",
		"<< /Type /Annot /Subtype /Link /Rect [0 0 10 10] /A 5 0 R >>", "<< /X /a#zz /S /Launc#68 /F (calc.exe) >>")
	ctx, _, err := leggi(rovinato, "")
	if err != nil {
		t.Fatal(err)
	}
	if !haContenutoAttivo(ctx) || !attivoNeiByte(rovinato) {
		t.Errorf("azione illeggibile: pdfcpu=%v byte=%v, attesi tutti e due true", haContenutoAttivo(ctx), attivoNeiByte(rovinato))
	}
}

// TestG9ControlloSuiByte: il controllo indipendente sui byte grezzi.
func TestG9ControlloSuiByte(t *testing.T) {
	flate := func(s string) string {
		var z bytes.Buffer
		w := zlib.NewWriter(&z)
		w.Write([]byte(s))
		w.Close()
		return fmt.Sprintf("<< /Length %d /Filter /FlateDecode >>\nstream\n%s\nendstream", z.Len(), z.String())
	}
	objStm := func(oggetti ...string) string {
		var testa, corpo strings.Builder
		for i, o := range oggetti {
			fmt.Fprintf(&testa, "%d %d ", 10+i, corpo.Len())
			corpo.WriteString(o + "\n")
		}
		var z bytes.Buffer
		w := zlib.NewWriter(&z)
		w.Write([]byte(testa.String() + corpo.String()))
		w.Close()
		return fmt.Sprintf("<< /Type /ObjStm /N %d /First %d /Length %d /Filter /FlateDecode >>\nstream\n%s\nendstream", len(oggetti), testa.Len(), z.Len(), z.String())
	}
	casi := []struct {
		nome   string
		corpo  string
		attivo bool
	}{
		{"Launch diretto", "<< /S /Launch /F (cmd.exe) >>", true},
		{"nome esadecimale", "<< /S /L#61unch /F (cmd.exe) >>", true},
		{"JavaScript esadecimale tutto", "<< /S /#4A#61#76#61#53#63#72#69#70#74 >>", true},
		{"/JS da solo", "<< /JS (x) >>", true},
		{"GoToE", "<< /S /GoToE >>", true},
		{"ImportData", "<< /S /ImportData /F (a.fdf) >>", true},
		{"SubmitForm", "<< /S /SubmitForm >>", true},
		{"RichMediaExecute", "<< /S /RichMediaExecute >>", true},
		{"URI javascript:", "<< /S /URI /URI (javascript:alert(1)) >>", true},
		{"URI java<tab>script: con escape ottale", "<< /S /URI /URI (java\\011script:alert\\(1\\)) >>", true},
		{"URI esadecimale", "<< /S /URI /URI <6a617661736372697074 3a616c657274> >>", true},
		{"URI nome esadecimale", "<< /S /URI /U#52I (vbscript:x) >>", true},
		{"URI file: verso exe", "<< /S /URI /URI (file:///C:/Windows/System32/calc.exe) >>", true},
		{"GoToR verso exe", "<< /S /GoToR /F (calc.exe) >>", true},
		{"GoToR verso exe in un Filespec", "<< /S /GoToR /F << /Type /Filespec /F (ok.pdf) /UF (x.cmd) >> >>", true},
		{"Launch in un flusso Flate", flate("<< /S /Launch >>"), true},
		{"Launch in un object stream", objStm("<< /Type /Annot >>", "<< /S /Launch /F (cmd.exe) >>"), true},
		{"Launch dopo una stringa lasciata aperta", "<< /T (aperta /S /Launch /F (cmd.exe) >>", true},
		// puliti: nessun falso allarme
		{"link https", "<< /S /URI /URI (https://example.com/javascript:/Launch) >>", false},
		{"file: verso un PDF", "<< /S /URI /URI (file:///C:/doc/altro.pdf) >>", false},
		{"GoToR verso un PDF", "<< /S /GoToR /F (altro.pdf) /D (cap1) >>", false},
		{"vai a pagina", "<< /S /GoTo /D [3 0 R /Fit] >>", false},
		{"testo con le parole pericolose", flate("BT /F1 12 Tf (/Launch /JavaScript javascript:x) Tj ET"), false},
		{"titolo con le parole pericolose", "<< /Title (/JS /Launch file:///calc.exe) >>", false},
		{"commento", "<< /Type /Annot >> % /Launch /JavaScript", false},
		{"nomi simili", "<< /Launcher 1 /JSON 2 /JavaScriptX 3 /SubmitFormX 4 >>", false},
		{"flusso non Flate", "<< /Length 12 >>\nstream\n/Launch /JS x\nendstream", false},
	}
	for _, c := range casi {
		b := pdfDa("<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [] /Count 0 >>", c.corpo)
		if got := segniAttiviNeiByte(b); (len(got) > 0) != c.attivo {
			t.Errorf("%s: segni=%v, attivo atteso %v", c.nome, got, c.attivo)
		}
	}
	// "bomba": un flusso che decompresso fa 400 MB si legge solo fino al limite, e in fretta
	var z bytes.Buffer
	w, _ := zlib.NewWriterLevel(&z, zlib.BestCompression)
	zero := make([]byte, 1<<20)
	for range 400 {
		w.Write(zero)
	}
	w.Close()
	bomba := pdfDa("<< /Type /Catalog >>", fmt.Sprintf("<< /Length %d /Filter /FlateDecode >>\nstream\n%s\nendstream", z.Len(), z.String()))
	t0 := time.Now()
	if attivoNeiByte(bomba) {
		t.Error("bomba: falso allarme")
	}
	if d := time.Since(t0); d > 10*time.Second {
		t.Errorf("bomba: %v", d)
	}
	for _, b := range [][]byte{nil, []byte("("), []byte("<<"), []byte(">>"), []byte("/"), []byte("<"), []byte("stream"), []byte("1 0 obj"), []byte("/#"), []byte("/#4")} {
		_ = segniAttiviNeiByte(b) // nessun panico
	}
}

// g9Conta: conteggio INDIPENDENTE (niente codice di Tasso PDF) di quello che c'è di attivo nei byte di
// un PDF: apre i flussi zlib, scioglie i #xx dei nomi e conta nomi interi e parole.
func g9Conta(b []byte) map[string]int {
	tutto := append([]byte{}, b...)
	reFlusso := regexp.MustCompile(`stream\r?\n`)
	for _, m := range reFlusso.FindAllIndex(b, -1) {
		if r, err := zlib.NewReader(bytes.NewReader(b[m[1]:])); err == nil {
			var out bytes.Buffer
			out.ReadFrom(&limitato{r: r, n: 64 << 20})
			tutto = append(tutto, '\n')
			tutto = append(tutto, out.Bytes()...)
		}
	}
	reNome := regexp.MustCompile(`/[^\s/()<>\[\]{}%]+`)
	reHash := regexp.MustCompile(`#[0-9A-Fa-f]{2}`)
	tutto = reNome.ReplaceAllFunc(tutto, func(n []byte) []byte {
		return reHash.ReplaceAllFunc(n, func(h []byte) []byte {
			var v byte
			fmt.Sscanf(string(h[1:]), "%02x", &v)
			return []byte{v}
		})
	})
	c := map[string]int{}
	for _, k := range []string{"Launch", "JavaScript", "JS", "SubmitForm", "ImportData", "Rendition", "ResetForm", "GoToE",
		"RichMediaExecute", "RichMedia", "GoToR", "URI", "AA", "XFA", "OnInstantiate", "Scripts", "EmbeddedFile", "EmbeddedFiles", "FileAttachment", "EF"} {
		n, nome := 0, []byte("/"+k)
		for i := 0; ; {
			j := bytes.Index(tutto[i:], nome)
			if j < 0 {
				break
			}
			i += j + len(nome)
			if i == len(tutto) || bytes.IndexByte([]byte(" \t\r\n\f\x00/()<>[]{}%"), tutto[i]) >= 0 {
				n++ // nome intero (non /JSON per /JS)
			}
		}
		c["/"+k] = n
	}
	low := strings.ToLower(string(tutto))
	for _, k := range []string{"cmd.exe", "calc.exe", "app.alert"} {
		c[k] = strings.Count(low, k)
	}
	return c
}

type limitato struct {
	r interface{ Read([]byte) (int, error) }
	n int
}

func (l *limitato) Read(p []byte) (int, error) {
	if l.n <= 0 {
		return 0, fmt.Errorf("limite")
	}
	if len(p) > l.n {
		p = p[:l.n]
	}
	k, err := l.r.Read(p)
	l.n -= k
	return k, err
}

// g9CasiInPiu: PDF piccoli per i casi al confine tra "avviso" e "pulizia".
func g9CasiInPiu() map[string][]byte {
	pag := func(extra string) []string {
		return []string{"<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
			"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] " + extra + " >>"}
	}
	link := func(a string) []string {
		return pag("/Annots [ << /Type /Annot /Subtype /Link /Rect [0 0 10 10] /A " + a + " >> ]")
	}
	return map[string][]byte{
		"link javascript: esadecimale":    pdfDa(link("<< /S /URI /URI <6a6176610973637269707 43a782829> >>")...),
		"link https":                      pdfDa(link("<< /S /URI /URI (https://example.com) >>")...),
		"GoToR verso exe":                 pdfDa(link("<< /S /GoToR /F (calc.exe) /D [0 /Fit] >>")...),
		"GoToR verso pdf":                 pdfDa(link("<< /S /GoToR /F (altro.pdf) /D [0 /Fit] >>")...),
		"file: verso exe":                 pdfDa(link("<< /S /URI /URI (file:///C:/x/calc.exe) >>")...),
		"RichMediaExecute":                pdfDa(link("<< /S /RichMediaExecute /TA 3 0 R >>")...),
		"RichMedia senza azione (G12-07)": pdfDa(pag("/Annots [ << /Type /Annot /Subtype /RichMedia /Rect [0 0 10 10] /RichMediaContent << /Type /RichMediaContent /Assets << /Names [] >> >> >> ]")...),
		"ResetForm":                       pdfDa(link("<< /S /ResetForm >>")...),
		"Named NextPage":                  pdfDa(link("<< /S /Named /N /NextPage >>")...),
		"AA della pagina con GoTo":        pdfDa(pag("/AA << /O << /S /GoTo /D [3 0 R /Fit] >> >>")...),
		"AA di un widget con GoTo":        pdfDa(pag("/Annots [ << /Type /Annot /Subtype /Widget /Rect [0 0 10 10] /AA << /E << /S /GoTo /D [3 0 R /Fit] >> >> >> ]")...),
		"AA di un widget con JavaScript":  pdfDa(pag("/Annots [ << /Type /Annot /Subtype /Widget /Rect [0 0 10 10] /AA << /E << /S /JavaScript /JS (app.alert(1)) >> >> >> ]")...),
		"OpenAction Named": pdfDa("<< /Type /Catalog /Pages 2 0 R /OpenAction << /S /Named /N /LastPage >> >>",
			"<< /Type /Pages /Kids [3 0 R] /Count 1 >>", "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] >>"),
		"OpenAction URI javascript:": pdfDa("<< /Type /Catalog /Pages 2 0 R /OpenAction << /S /URI /URI (javascript:app.alert(1)) >> >>",
			"<< /Type /Pages /Kids [3 0 R] /Count 1 >>", "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] >>"),
		"AA del catalogo": pdfDa("<< /Type /Catalog /Pages 2 0 R /AA << /WC << /S /GoTo /D [3 0 R /Fit] >> >> >>",
			"<< /Type /Pages /Kids [3 0 R] /Count 1 >>", "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] >>"),
		"XFA": pdfDa("<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [] /XFA 4 0 R >> >>",
			"<< /Type /Pages /Kids [3 0 R] /Count 1 >>", "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] >>",
			"<< /Length 8 >>\nstream\n<xdp:x/>\nendstream"),
	}
}

// TestG9AvvisoUgualeARipara (G9-02): per OGNI PDF di prova "fascia gialla sì" se e solo se "Ripara toglie
// qualcosa" (conteggio indipendente g9Conta: prima > dopo). L'unica eccezione voluta: gli allegati, che
// Ripara lascia e la fascia dice ("allegati"); lì la fascia c'è anche se Ripara non toglie niente.
func TestG9AvvisoUgualeARipara(t *testing.T) {
	casi := map[string][]byte{}
	fs, _ := filepath.Glob(filepath.Join("testdata", "*.pdf"))
	f8, _ := filepath.Glob(filepath.Join("testdata", "giro8", "*.pdf"))
	f9, _ := filepath.Glob(filepath.Join("testdata", "giro9", "*.pdf"))
	for _, f := range append(append(fs, f8...), f9...) {
		if strings.Contains(f, "password-accentata") {
			continue // serve una password con accenti: c'è il suo test
		}
		b, _ := os.ReadFile(f)
		casi[f] = b
	}
	for _, c := range casiG8() {
		casi["casiG8: "+c.nome] = c.pdf
	}
	for n, b := range g9CasiInPiu() {
		casi["giro9: "+n] = b
	}
	nomi := make([]string, 0, len(casi))
	for n := range casi {
		nomi = append(nomi, n)
	}
	sort.Strings(nomi)
	conAvviso, conPulizia := 0, 0
	for _, n := range nomi {
		b := casi[n]
		pw := g9Password(n)
		inf, err := Info(b, pw)
		if err != nil {
			t.Errorf("%s: Info: %v", n, err)
			continue
		}
		out, err := Ripara(b, pw)
		if err != nil {
			t.Logf("%s: Ripara non lo copia (%v): si guarda solo l'avviso", n, err)
			continue
		}
		prima := b
		if inf.Cifrato {
			// cifrato: i flussi si contano dopo averlo solo decifrato (niente pulizia)
			if chiaro, err := inChiaro(b, pw); err == nil {
				prima = g9Unisci(b, chiaro)
			}
		}
		cp, cd := g9Conta(prima), g9Conta(out)
		var tolto []string
		for k, v := range cp {
			if cd[k] < v {
				tolto = append(tolto, fmt.Sprintf("%s %d->%d", k, v, cd[k]))
			}
		}
		sort.Strings(tolto)
		allegato := cd["/EmbeddedFile"]+cd["/EmbeddedFiles"]+cd["/FileAttachment"]+cd["/EF"] > 0
		if inf.Attivo {
			conAvviso++
		}
		if len(tolto) > 0 {
			conPulizia++
		}
		switch {
		case inf.Attivo && len(tolto) == 0 && !allegato:
			t.Errorf("%s: fascia gialla, ma Ripara non toglie niente", n)
		case !inf.Attivo && len(tolto) > 0:
			t.Errorf("%s: niente fascia, ma Ripara toglie %v", n, tolto)
		}
	}
	t.Logf("%d PDF: %d con la fascia, %d che Ripara pulisce", len(nomi), conAvviso, conPulizia)
}

// g9Unisci: per contare un PDF cifrato servono i byte originali (i nomi) e quelli decifrati (i flussi);
// si prende per ogni voce il conteggio più alto.
func g9Unisci(a, b []byte) []byte {
	ca, cb := g9Conta(a), g9Conta(b)
	if len(ca) == 0 {
		return b
	}
	var out bytes.Buffer
	out.Write(b)
	for k, v := range ca {
		for i := cb[k]; i < v; i++ {
			out.WriteString("\n" + k + " ")
		}
	}
	return out.Bytes()
}
