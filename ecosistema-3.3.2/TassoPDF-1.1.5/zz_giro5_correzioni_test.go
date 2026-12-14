package main

// Giro 5 (G5-01): Ripara toglie anche gli script XFA del modulo e le altre forme di script che un
// lettore PDF esegue da solo (3D /OnInstantiate, RichMedia /Scripts). Prove della squadra del giro 5
// (TestG5RiparaXFA e controprova) + fratelli.

import (
	"regexp"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

func g5vuoti(n int) []string {
	v := make([]string, n)
	for i := range v {
		v[i] = `<< >>`
	}
	return v
}

// la prova della squadra: modulo con un campo vero e XFA con <script> nell'evento initialize
func TestG5RiparaXFA(t *testing.T) {
	objs := []string{
		/*1*/ `<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [5 0 R] /XFA [(template) 4 0 R] >> >>`,
		/*2*/ `<< /Type /Pages /Kids [3 0 R] /Count 1 >>`,
		/*3*/ `<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 300] /Annots [5 0 R] >>`,
		/*4*/ g4stream("", `<xdp:xdp xmlns:xdp="http://ns.adobe.com/xdp/"><template><subform><event activity="initialize"><script contentType="application/x-javascript">app.launchURL("http://x");G5_XFA_SCRIPT</script></event></subform></template></xdp:xdp>`),
		/*5*/ `<< /FT /Tx /T (campo) /Type /Annot /Subtype /Widget /Rect [0 0 50 20] /P 3 0 R >>`,
	}
	objs = append(objs, g5vuoti(14)...)
	objs = append(objs, `<< /Producer (prova) >>`)
	in := g4pdf(objs)
	if !strings.Contains(g4tutto(in), "G5_XFA_SCRIPT") {
		t.Fatal("controprova: lo script non c'è nel file di partenza")
	}
	out, err := Ripara(in, "")
	if err != nil {
		t.Fatal(err)
	}
	tutto := g4tutto(out)
	if strings.Contains(tutto, "G5_XFA_SCRIPT") || strings.Contains(tutto, "/XFA") {
		t.Errorf("Ripara: resta lo script XFA del modulo (AcroForm presente: %v)", strings.Contains(tutto, "AcroForm"))
	}
	// il modulo AcroForm (il campo) resta
	if !strings.Contains(tutto, "/AcroForm") || !strings.Contains(tutto, "(campo)") {
		t.Error("Ripara: il modulo con il suo campo deve restare")
	}
}

// la controprova della squadra: /Fields vuoto
func TestG5RiparaXFASenzaCampi(t *testing.T) {
	objs := []string{`<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [] /XFA 4 0 R >> >>`, `<< /Type /Pages /Kids [3 0 R] /Count 1 >>`, `<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 300] >>`, g4stream("", "<xdp><script>G5_XFA_SCRIPT</script></xdp>")}
	objs = append(objs, g5vuoti(15)...)
	objs = append(objs, `<< /Producer (prova) >>`)
	out, err := Ripara(g4pdf(objs), "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(g4tutto(out), "G5_XFA_SCRIPT") {
		t.Error("Ripara: resta lo script XFA (modulo senza campi)")
	}
}

// fratelli: script dei contenuti 3D (/OnInstantiate) e dell'attivazione RichMedia (/Scripts)
func g5ScriptNascosti() []byte {
	objs := []string{
		/*1*/ `<< /Type /Catalog /Pages 2 0 R >>`,
		/*2*/ `<< /Type /Pages /Kids [3 0 R] /Count 1 >>`,
		/*3*/ `<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 300] /Annots [4 0 R 6 0 R] >>`,
		/*4*/ `<< /Type /Annot /Subtype /3D /Rect [0 0 100 100] /3DD 5 0 R >>`,
		/*5*/ g4stream("/Type /3D /Subtype /U3D /OnInstantiate 8 0 R", "U3D-finto"),
		/*6*/ `<< /Type /Annot /Subtype /RichMedia /Rect [0 0 100 100] /RichMediaSettings << /Type /RichMediaSettings /Activation << /Type /RichMediaActivation /Condition /PO /Scripts [9 0 R] >> >> /RichMediaContent 7 0 R >>`,
		/*7*/ `<< /Type /RichMediaContent /Assets << /Names [] >> >>`,
		/*8*/ g4stream("", "app.alert('G5_JS_3D')"),
		/*9*/ `<< /Type /Filespec /F (x.js) /EF << /F 10 0 R >> >>`,
		/*10*/ g4stream("/Type /EmbeddedFile", "G5_JS_RICHMEDIA"),
		/*11*/ `<< /Scripts (dato privato, resta) >>`,
	}
	objs = append(objs, g5vuoti(8)...)
	objs = append(objs, `<< /Producer (prova) >>`)
	return g4pdf(objs)
}

func TestG5RiparaScriptNascosti(t *testing.T) {
	in := g5ScriptNascosti()
	tin := g4tutto(in)
	if !strings.Contains(tin, "G5_JS_3D") || !strings.Contains(tin, "G5_JS_RICHMEDIA") {
		t.Fatal("controprova: gli script non ci sono nel file di partenza")
	}
	out, err := Ripara(in, "")
	if err != nil {
		t.Fatal(err)
	}
	tutto := g4tutto(out)
	for _, p := range []string{"G5_JS_3D", "G5_JS_RICHMEDIA", "/OnInstantiate"} {
		if strings.Contains(tutto, p) {
			t.Errorf("Ripara: resta %q", p)
		}
	}
	if strings.Contains(tutto, "/RichMediaActivation") && strings.Contains(tutto, "/Scripts [") {
		t.Error("Ripara: restano gli /Scripts dell'attivazione RichMedia")
	}
	// l'annotazione 3D resta (si toglie solo lo script); giro 12 (G12-07): la RichMedia va via tutta
	if !strings.Contains(tutto, "/3D") {
		t.Error("Ripara: l'annotazione 3D deve restare")
	}
	if regexp.MustCompile(`/RichMedia[\s/>\]]`).MatchString(tutto) {
		t.Error("Ripara: l'annotazione RichMedia deve andare via")
	}
}

func TestG5ScriptNascostoIn(t *testing.T) {
	casi := []struct {
		d    string
		k    string
		vuoi bool
	}{
		{"OnInstantiate", "OnInstantiate", true},
		{"XFA", "XFA", true},
		{"attivazione", "Scripts", true},
		{"condizione", "Scripts", true},
		{"altro", "Scripts", false},
	}
	for _, c := range casi {
		d := g5dict(c.d)
		if got := scriptNascostoIn(nil, d, c.k); got != c.vuoi {
			t.Errorf("%s/%s: %v, volevo %v", c.d, c.k, got, c.vuoi)
		}
	}
}

func TestG5OscuraScriptNascosti(t *testing.T) {
	out, err := Oscura(g5ScriptNascosti(), "", []PaginaOscurata{{Pagina: 1, Img: g4png()}})
	if err != nil {
		t.Fatal(err)
	}
	tutto := g4tutto(out)
	for _, p := range []string{"G5_JS_3D", "G5_JS_RICHMEDIA", "/OnInstantiate"} {
		if strings.Contains(tutto, p) {
			t.Errorf("Oscura: resta %q", p)
		}
	}
}

func g5dict(tipo string) types.Dict {
	d := types.Dict{}
	switch tipo {
	case "attivazione":
		d["Type"] = types.Name("RichMediaActivation")
	case "condizione":
		d["Condition"] = types.Name("PO")
	}
	return d
}
