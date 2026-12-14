// Tasso PDF - Copyright (C) 2026 Sergio Tassoni - GPL-3.0-or-later (vedi LICENSE).

package main

import (
	"bytes"
	"compress/zlib"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// Giro 8 (G8-02): un nome che decide la sicurezza può essere scritto per riferimento (/S 4 0 R con
// 4 0 obj /Launch endobj): per i lettori PDF (pdf.js, Acrobat) è un Launch. Questi test guardano il
// COMPORTAMENTO: l'avviso (Info.Attivo) e le copie di Ripara e Oscura rilette con un controllo
// indipendente (g8Rimaste), non il testo del sorgente.

// pdfG8: un PDF 1.5 con gli oggetti normali numerati da 1, poi (se ci sono) un object stream con gli
// oggetti compressi (numerati dopo l'object stream) e la tabella xref in un flusso.
func pdfG8(normali []string, compressi []string) []byte {
	if len(compressi) == 0 {
		return pdfDa(normali...)
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.5\n")
	var off []int
	for i, o := range normali {
		off = append(off, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	nStm := len(normali) + 1
	var corpo, testa strings.Builder
	for i, o := range compressi {
		fmt.Fprintf(&testa, "%d %d ", nStm+1+i, corpo.Len())
		corpo.WriteString(o + "\n")
	}
	var z bytes.Buffer
	w := zlib.NewWriter(&z)
	w.Write([]byte(testa.String() + corpo.String()))
	w.Close()
	off = append(off, b.Len())
	fmt.Fprintf(&b, "%d 0 obj\n<< /Type /ObjStm /N %d /First %d /Length %d /Filter /FlateDecode >>\nstream\n", nStm, len(compressi), len(testa.String()), z.Len())
	b.Write(z.Bytes())
	b.WriteString("\nendstream\nendobj\n")
	nx := nStm + 1 + len(compressi)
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
		riga(2, uint32(nStm), uint16(i))
	}
	riga(1, uint32(xoff), 0)
	fmt.Fprintf(&b, "%d 0 obj\n<< /Type /XRef /Size %d /W [1 4 2] /Root 1 0 R /Length %d >>\nstream\n", nx, nx+1, righe.Len())
	b.Write(righe.Bytes())
	fmt.Fprintf(&b, "\nendstream\nendobj\nstartxref\n%d\n%%%%EOF\n", xoff)
	return b.Bytes()
}

// Due pagine: la 1 si oscura, la 2 (oggetto 4) porta l'attacco e resta. Gli oggetti in più partono da 5.
const (
	g8catalogo = "<< /Type /Catalog /Pages 2 0 R >>"
	g8pagine2  = "<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>"
	g8pagina1  = "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] >>"
)

func g8pagina2(annots string) string {
	return "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Annots [ " + annots + " ] >>"
}

func g8link(azione string) string {
	return "<< /Type /Annot /Subtype /Link /Rect [0 0 10 10] /A " + azione + " >>"
}

type casoG8 struct {
	nome      string
	pdf       []byte
	allegato  bool // un allegato: Ripara lo lascia (lo dice l'avviso), Oscura lo toglie
	nelloStm  bool // gli oggetti dell'attacco sono in un object stream
	soloInfo  bool // file che non regge Ripara/Oscura (si guarda solo l'avviso)
	nonAttivo bool // controllo: NON deve dare l'avviso e la copia deve tenere tutto
}

func casiG8() []casoG8 {
	norm := func(extra ...string) []string {
		return append([]string{g8catalogo, g8pagine2, g8pagina1}, extra...)
	}
	return []casoG8{
		{nome: "/S indiretto -> /Launch nel link", pdf: pdfDa(norm(g8pagina2(g8link("<< /S 5 0 R /F (cmd.exe) >>")), "/Launch")...)},
		{nome: "/S indiretto -> /JavaScript nel link", pdf: pdfDa(norm(g8pagina2(g8link("<< /S 5 0 R /JS (app.alert(1)) >>")), "/JavaScript")...)},
		{nome: "/S a catena 5 -> 6 -> /Launch", pdf: pdfDa(norm(g8pagina2(g8link("<< /S 5 0 R /F (cmd.exe) >>")), "6 0 R", "/Launch")...)},
		{nome: "/S in ciclo 5 -> 6 -> 5", pdf: pdfDa(norm(g8pagina2(g8link("<< /S 5 0 R /F (cmd.exe) >>")), "6 0 R", "5 0 R")...)},
		{nome: "/S verso oggetto che non c'è", pdf: pdfDa(norm(g8pagina2(g8link("<< /S 40 0 R /F (cmd.exe) >>")))...)},
		{nome: "/A a catena 5 -> 6 -> azione Launch", pdf: pdfDa(norm(g8pagina2(g8link("5 0 R")), "6 0 R", "<< /S /Launch /F (cmd.exe) >>")...)},
		{nome: "/Next con /S indiretto", pdf: pdfDa(norm(g8pagina2(g8link("<< /S /GoTo /D [3 0 R /Fit] /Next << /S 5 0 R /F (cmd.exe) >> >>")), "/Launch")...)},
		{nome: "OpenAction con /S indiretto -> /Launch", pdf: pdfDa("<< /Type /Catalog /Pages 2 0 R /OpenAction << /S 5 0 R /F (cmd.exe) >> >>", g8pagine2, g8pagina1, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] >>", "/Launch")},
		{nome: "OpenAction per riferimento con /S a catena", pdf: pdfDa("<< /Type /Catalog /Pages 2 0 R /OpenAction 5 0 R >>", g8pagine2, g8pagina1, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] >>", "<< /S 6 0 R /F (cmd.exe) >>", "7 0 R", "/Launch")},
		{nome: "/AA della pagina con /S indiretto", pdf: pdfDa(g8catalogo, g8pagine2, g8pagina1, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /AA << /O << /S 5 0 R /F (cmd.exe) >> >> >>", "/Launch")},
		{nome: "/AA di un'annotazione con /S indiretto", pdf: pdfDa(norm(g8pagina2("<< /Type /Annot /Subtype /Widget /Rect [0 0 10 10] /AA << /E << /S 5 0 R /F (cmd.exe) >> >> >>"), "/Launch")...)},
		{nome: "allegato con /Subtype indiretto", allegato: true, pdf: pdfDa(norm(g8pagina2("<< /Type /Annot /Subtype 5 0 R /Rect [0 0 10 10] /FS << /F (a.exe) /EF << /F 6 0 R >> >> >>"), "/FileAttachment", "<< /Length 2 >>\nstream\nMZ\nendstream")...)},
		{nome: "allegato con /Subtype a catena", allegato: true, pdf: pdfDa(norm(g8pagina2("<< /Type /Annot /Subtype 5 0 R /Rect [0 0 10 10] /FS << /F (a.exe) /EF << /F 7 0 R >> >> >>"), "6 0 R", "/FileAttachment", "<< /Length 2 >>\nstream\nMZ\nendstream")...)},
		{nome: "Filespec con /Type indiretto (allegato a parte)", allegato: true, soloInfo: true, pdf: pdfDa(norm(g8pagina2(g8link("<< /S /URI /URI (http://example.com) >>")), "<< /Type 6 0 R /F (a.exe) /EF << /F 7 0 R >> >>", "/Filespec", "<< /Length 2 >>\nstream\nMZ\nendstream")...)},
		{nome: "object stream: link e /Launch compressi", nelloStm: true, pdf: pdfG8(norm(g8pagina2("6 0 R")), []string{g8link("<< /S 7 0 R /F (cmd.exe) >>"), "/Launch"})},
		{nome: "object stream: solo il nome /Launch compresso", nelloStm: true, pdf: pdfG8(norm(g8pagina2(g8link("<< /S 6 0 R /F (cmd.exe) >>"))), []string{"/Launch"})},
		{nome: "object stream: catena e ciclo compressi", nelloStm: true, pdf: pdfG8(norm(g8pagina2(g8link("<< /S 6 0 R /F (cmd.exe) >>")+" "+g8link("<< /S 8 0 R /F (cmd.exe) >>"))), []string{"7 0 R", "/Launch", "9 0 R", "8 0 R"})},
		{nome: "object stream: segnalibro con /S indiretto, tutto compresso", nelloStm: true, pdf: pdfG8([]string{"<< /Type /Catalog /Pages 2 0 R /Outlines 6 0 R >>", g8pagine2, g8pagina1, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] >>"}, []string{"<< /Type /Outlines /First 7 0 R /Last 7 0 R /Count 1 >>", "<< /Title (x) /Parent 6 0 R /A << /S 8 0 R /F (cmd.exe) >> >>", "/Launch"})},
		{nome: "object stream: azione a parte compressa, raggiunta solo da /Next", nelloStm: true, pdf: pdfG8(norm(g8pagina2(g8link("<< /S /GoTo /D [3 0 R /Fit] /Next 6 0 R >>"))), []string{"<< /Type /Action /S 7 0 R /F (cmd.exe) >>", "/Launch"})},
		{nome: "object stream: segnalibro con /S /Launch DIRETTO (fratello: Oscura non caricava gli oggetti compressi)", nelloStm: true, pdf: pdfG8([]string{"<< /Type /Catalog /Pages 2 0 R /Outlines 6 0 R >>", g8pagine2, g8pagina1, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] >>"}, []string{"<< /Type /Outlines /First 7 0 R /Last 7 0 R /Count 1 >>", "<< /Title (x) /Parent 6 0 R /A << /S /Launch /F (cmd.exe) >> >>"})},
		// controlli: niente avviso, e la copia tiene le azioni innocue
		{nome: "controllo: OpenAction GoTo con /S indiretto", nonAttivo: true, pdf: pdfDa("<< /Type /Catalog /Pages 2 0 R /OpenAction << /S 5 0 R /D [3 0 R /Fit] >> >>", g8pagine2, g8pagina1, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] >>", "/GoTo")},
		{nome: "controllo: link URI con /S indiretto", nonAttivo: true, pdf: pdfDa(norm(g8pagina2(g8link("<< /S 5 0 R /URI (https://example.com) >>")), "/URI")...)},
		{nome: "controllo: PDF semplice", nonAttivo: true, pdf: pdfDa(norm("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] >>")...)},
	}
}

// g8Rimaste: controllo indipendente dal codice di Tasso PDF. Rilegge la copia, carica TUTTI gli
// oggetti (anche quelli negli object stream), segue i riferimenti a catena e dice cosa resta di
// pericoloso: azioni Launch/JavaScript/..., /JS, allegati, i nomi dei programmi.
func g8Rimaste(t *testing.T, out []byte) []string {
	t.Helper()
	r, _ := g8Guarda(t, out)
	return r
}

// g8Guarda: come g8Rimaste, e in più tutti i testi (stringhe) che la copia contiene.
func g8Guarda(t *testing.T, out []byte) ([]string, map[string]bool) {
	t.Helper()
	testi := map[string]bool{}
	ctx, err := api.ReadContext(context.Background(), bytes.NewReader(out), confBase(""))
	if err != nil {
		t.Fatalf("la copia non si rilegge: %v", err)
	}
	ris := func(o types.Object) types.Object {
		for i := 0; i < 64; i++ {
			r, ok := o.(types.IndirectRef)
			if !ok {
				return o
			}
			x, err := ctx.Dereference(r)
			if err != nil || x == nil {
				return nil
			}
			o = x
		}
		return nil
	}
	pericolose := map[string]bool{"Launch": true, "JavaScript": true, "SubmitForm": true, "ImportData": true, "GoToE": true, "Rendition": true}
	trovate := map[string]bool{}
	var guarda func(o types.Object, prof int)
	guarda = func(o types.Object, prof int) {
		if prof > 100 {
			return
		}
		var d types.Dict
		switch v := o.(type) {
		case types.Dict:
			d = v
		case types.StreamDict:
			d = v.Dict
		case types.Array:
			for _, x := range v {
				guarda(x, prof+1)
			}
			return
		case types.StringLiteral:
			testi[v.Value()] = true
			if s := strings.ToLower(v.Value()); strings.Contains(s, "cmd.exe") || strings.Contains(s, "a.exe") {
				trovate["testo "+s] = true
			}
			return
		default:
			return
		}
		if n, ok := ris(d["S"]).(types.Name); ok && pericolose[string(n)] {
			trovate["azione /"+string(n)] = true
		}
		if _, ok := d["JS"]; ok {
			trovate["/JS"] = true
		}
		if n, ok := ris(d["Subtype"]).(types.Name); ok && n == "FileAttachment" {
			trovate["allegato"] = true
		}
		for _, x := range d {
			guarda(x, prof+1)
		}
	}
	var numeri []int
	for n := range ctx.Table {
		numeri = append(numeri, n)
	}
	sort.Ints(numeri)
	for _, n := range numeri {
		e := ctx.Table[n]
		if e == nil || e.Free {
			continue
		}
		gen := 0
		if e.Generation != nil {
			gen = *e.Generation
		}
		o, err := ctx.Dereference(types.IndirectRef{ObjectNumber: types.Integer(n), GenerationNumber: types.Integer(gen)})
		if err == nil && o != nil {
			guarda(o, 0)
		}
	}
	var lista []string
	for k := range trovate {
		lista = append(lista, k)
	}
	sort.Strings(lista)
	return lista, testi
}

// TestG8AvvisoRiferimenti: la fascia gialla compare con ogni nome per riferimento, a catena, nello
// object stream e con i riferimenti rotti o in ciclo; non compare per le azioni innocue.
func TestG8AvvisoRiferimenti(t *testing.T) {
	for _, c := range casiG8() {
		inf, err := Info(c.pdf, "")
		if err != nil {
			t.Errorf("%s: non si legge: %v", c.nome, err)
			continue
		}
		if inf.Attivo == c.nonAttivo {
			t.Errorf("%s: attivo=%v, atteso %v", c.nome, inf.Attivo, !c.nonAttivo)
		}
	}
}

// TestG8RiparaRiferimenti: la copia di Ripara non tiene nessuna azione pericolosa, comunque sia
// scritto il nome (gli allegati Ripara li lascia: l'avviso continua a dirlo).
func TestG8RiparaRiferimenti(t *testing.T) {
	for _, c := range casiG8() {
		if c.soloInfo {
			continue
		}
		out, err := Ripara(c.pdf, "")
		if err != nil {
			t.Errorf("%s: Ripara: %v", c.nome, err)
			continue
		}
		var cattive []string
		for _, r := range g8Rimaste(t, out) {
			if c.allegato && (r == "allegato" || strings.HasPrefix(r, "testo ")) {
				continue
			}
			cattive = append(cattive, r)
		}
		if len(cattive) > 0 {
			t.Errorf("%s: Ripara lascia %v", c.nome, cattive)
		}
		inf, err := Info(out, "")
		if err != nil {
			t.Errorf("%s: la copia riparata non si apre: %v", c.nome, err)
			continue
		}
		if inf.Attivo != c.allegato {
			t.Errorf("%s: copia riparata attivo=%v, atteso %v", c.nome, inf.Attivo, c.allegato)
		}
		if c.nonAttivo && strings.Contains(c.nome, "GoTo") {
			ctx, err := api.ReadContext(context.Background(), bytes.NewReader(out), confBase(""))
			if err != nil || ctx.RootDict["OpenAction"] == nil {
				t.Errorf("%s: Ripara ha tolto l'OpenAction innocua (vai a pagina)", c.nome)
			}
		}
		if _, testi := g8Guarda(t, out); c.nonAttivo && strings.Contains(c.nome, "URI") && !testi["https://example.com"] {
			t.Errorf("%s: Ripara ha tolto il link innocuo", c.nome)
		}
	}
}

// TestG8OscuraRiferimenti: Oscura (pagina 1) toglie dalla pagina 2, che resta, ogni azione pericolosa
// e ogni allegato, anche con i nomi per riferimento.
func TestG8OscuraRiferimenti(t *testing.T) {
	for _, c := range casiG8() {
		if c.soloInfo || c.nonAttivo {
			continue
		}
		out, err := Oscura(c.pdf, "", []PaginaOscurata{{Pagina: 1, Img: g4png()}})
		if err != nil {
			t.Errorf("%s: Oscura: %v", c.nome, err)
			continue
		}
		if r := g8Rimaste(t, out); len(r) > 0 {
			t.Errorf("%s: Oscura lascia %v", c.nome, r)
		}
		if inf, err := Info(out, ""); err != nil || inf.Attivo {
			t.Errorf("%s: copia oscurata attivo=%v err=%v", c.nome, inf.Attivo, err)
		}
	}
}

// TestG8PDFDellaSquadra: i PDF d'attacco della squadra del giro 8 (testdata/giro8, anche le uscite di
// Ripara della 1.1.5 che tenevano il Launch): avviso sì, e Ripara di nuovo li pulisce davvero.
func TestG8PDFDellaSquadra(t *testing.T) {
	file, _ := filepath.Glob("testdata/giro8/*.pdf")
	if len(file) < 9 {
		t.Fatalf("mancano i PDF della squadra: %d", len(file))
	}
	for _, f := range file {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		nome := filepath.Base(f)
		allegato := strings.Contains(nome, "allegato")
		riparatoDiretto := strings.HasPrefix(nome, "diretto-riparato") || strings.HasPrefix(nome, "oa-diretto-riparato")
		inf, err := Info(b, "")
		if err != nil {
			t.Errorf("%s: %v", nome, err)
			continue
		}
		// le uscite di Ripara dai file con il nome DIRETTO erano già pulite: niente avviso
		if inf.Attivo == riparatoDiretto {
			t.Errorf("%s: attivo=%v", nome, inf.Attivo)
		}
		out, err := Ripara(b, "")
		if err != nil {
			t.Errorf("%s: Ripara: %v", nome, err)
			continue
		}
		for _, r := range g8Rimaste(t, out) {
			if allegato && (r == "allegato" || strings.HasPrefix(r, "testo ")) {
				continue
			}
			t.Errorf("%s: Ripara lascia %s", nome, r)
		}
		outO, err := Oscura(b, "", []PaginaOscurata{{Pagina: 1, Img: g4png()}})
		if err != nil {
			t.Errorf("%s: Oscura: %v", nome, err)
			continue
		}
		if r := g8Rimaste(t, outO); len(r) > 0 {
			t.Errorf("%s: Oscura lascia %v", nome, r)
		}
	}
}

// TestG8NomeDi: la funzione che legge i nomi, su ogni forma (diretto, #xx, riferimento, catena,
// ciclo, oggetto mancante, non-nome, catena oltre il limite).
func TestG8NomeDi(t *testing.T) {
	var ogg []string
	ogg = append(ogg, g7cat, g7pag, g7pg, "/Launch", "4 0 R", "7 0 R", "6 0 R", "(stringa)")
	// catena lunga: 9 -> 10 -> ... -> 9+limiteCatena+1 -> /Launch
	for i := 0; i <= limiteCatena; i++ {
		ogg = append(ogg, fmt.Sprintf("%d 0 R", 10+i))
	}
	ogg = append(ogg, "/Launch")
	ctx, _, err := leggi(pdfDa(ogg...), "")
	if err != nil {
		t.Fatal(err)
	}
	ref := func(n int) types.IndirectRef {
		return types.IndirectRef{ObjectNumber: types.Integer(n), GenerationNumber: 0}
	}
	casi := []struct {
		v     types.Object
		nome  string
		stato statoNome
	}{
		{types.Name("Launch"), "Launch", nomeLetto},
		{types.Name("Launc#68"), "Launch", nomeLetto},
		{ref(4), "Launch", nomeLetto},
		{ref(5), "Launch", nomeLetto}, // catena 5 -> 4
		{ref(6), "", nomeDubbio},      // ciclo 6 -> 7 -> 6
		{ref(99), "", nomeDubbio},     // oggetto che non c'è (null)
		{ref(8), "", nomeAssente},     // una stringa, non un nome
		{types.Integer(3), "", nomeAssente},
		{ref(9), "", nomeDubbio}, // catena più lunga del limite
		{ref(10 + 2), "Launch", nomeLetto},
	}
	for i, c := range casi {
		n, st := nomeDi(ctx, types.Dict{"S": c.v}, "S")
		if n != c.nome || st != c.stato {
			t.Errorf("caso %d (%v): %q/%d, atteso %q/%d", i, c.v, n, st, c.nome, c.stato)
		}
	}
	if n, st := nomeDi(ctx, types.Dict{}, "S"); n != "" || st != nomeAssente {
		t.Error("chiave mancante")
	}
	if n, st := nomeDi(nil, types.Dict{"S": ref(4)}, "S"); n != "" || st != nomeDubbio {
		t.Error("senza contesto un riferimento non si può leggere: dubbio")
	}
}

// TestG8OscuraTitoloSegnalibro: il segnalibro che porta alla pagina oscurata perde il titolo anche se
// la sua azione "vai a" ha /S per riferimento (prima il titolo, che può ripetere il testo coperto,
// restava).
func TestG8OscuraTitoloSegnalibro(t *testing.T) {
	for _, s := range []string{"/GoTo", "6 0 R"} {
		pdf := pdfDa("<< /Type /Catalog /Pages 2 0 R /Outlines 5 0 R >>", g8pagine2, g8pagina1,
			"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] >>",
			"<< /Type /Outlines /First 7 0 R /Last 7 0 R /Count 1 >>", "/GoTo",
			"<< /Title (SEGRETO_TITOLO) /Parent 5 0 R /A << /S "+s+" /D [3 0 R /Fit] >> >>")
		out, err := Oscura(pdf, "", []PaginaOscurata{{Pagina: 1, Img: g4png()}})
		if err != nil {
			t.Fatalf("/S %s: Oscura: %v", s, err)
		}
		if _, testi := g8Guarda(t, out); testi["SEGRETO_TITOLO"] {
			t.Errorf("/S %s: il titolo del segnalibro della pagina oscurata resta", s)
		}
	}
}
