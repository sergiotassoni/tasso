package telecomando

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// 3.3.2 (Sergio): la pagina Telecomando nella finestra di Tasso (ui/index.html). L'indirizzo è solo
// testo (niente campo, niente freccette o barre di scorrimento); "Scollega tutti" si vede sempre col
// telecomando acceso (anche con 0 dispositivi o solo staccati); i telefoni staccati hanno la loro riga
// con "Togli dall'elenco"; l'istruzione lunga di Chrome sta in una riga che si apre.
func TestPaginaFinestraTelecomando(t *testing.T) {
	b, err := os.ReadFile("../ui/index.html")
	if err != nil {
		t.Skip("index.html non trovato")
	}
	s := string(b)
	a := strings.Index(s, "/* TELECOMANDO:")
	if a < 0 {
		t.Fatal("manca lo script del Telecomando")
	}
	js := s[a:]
	if e := strings.Index(js, "</script>"); e > 0 {
		js = js[:e]
	}
	i := strings.Index(js, `id="telIndirizzo"`)
	if i < 0 {
		t.Fatal("manca l'indirizzo (telIndirizzo)")
	}
	tag := js[strings.LastIndex(js[:i], "<"):]
	tag = tag[:strings.Index(tag, ">")]
	if strings.Contains(tag, "<input") || strings.Contains(tag, "overflow") || strings.Contains(tag, "contenteditable") {
		t.Errorf("l'indirizzo deve essere solo testo, senza campo né barre: %s", tag)
	}
	if !regexp.MustCompile(`\.telgrande\{[^}]*overflow:visible`).MatchString(s) {
		t.Error(".telgrande: niente barre di scorrimento (overflow:visible)")
	}
	// "Scollega tutti" non dipende dal numero di dispositivi
	j := strings.Index(js, `id="telScollega"`)
	if j < 0 {
		t.Fatal("manca Scollega tutti")
	}
	riga := js[strings.LastIndex(js[:j], "\n"):j]
	prima := js[strings.LastIndex(js[:strings.LastIndex(js[:j], "\n")], "\n"):j]
	if strings.Contains(prima, "if (disp.length)") || strings.Contains(riga, "if (") {
		t.Error("Scollega tutti deve vedersi sempre, anche con 0 dispositivi")
	}
	for _, x := range []string{"data-teltogli", "goTelTogli", "i.staccati", `class="guide telaiuto"`, "data-telstacca", "telMostraQR", "telCopia", "telCodResta"} {
		if !strings.Contains(js, x) {
			t.Errorf("manca %s", x)
		}
	}
}
