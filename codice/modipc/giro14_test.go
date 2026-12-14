package modipc

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Giro 14 (G14-01): goSetMode non dice più sempre "ok" (passa da modoCambia, che può dire di no:
// Tasso spento, Modalità riunione, Test Boost, un'altra modalità in corso). Il pulsante "Metti
// Normale" dell'avviso del passaggio a Ufficio diceva "Metto la modalità Normale…" senza guardare la
// risposta. Prima i casi in cui Normale in Ufficio si può rifiutare, poi ogni chiamata della pagina.
func TestG14NormaleInUfficioPuoEssereRifiutata(t *testing.T) {
	for _, s := range []Stato{
		{Ufficio: true, Spento: true},
		{Ufficio: true, Riunione: true},
		{Ufficio: true, Prova: "Test Boost in corso"},
		{Ufficio: true, InCorso: "silenzioso"},
	} {
		if Blocco("normale", s) == "" {
			t.Errorf("%+v: Normale dovrebbe essere rifiutata (la pagina deve dirlo)", s)
		}
	}
	if Blocco("normale", Stato{Ufficio: true}) != "" {
		t.Error("in Ufficio, senza altro, Normale si può mettere")
	}
}

// Ogni call('goSetMode', …) della finestra guarda la risposta: "ok" o il motivo (mai un messaggio di
// riuscita senza la risposta di Go). Anche le altre pagine (isola) e le chiamate Go di modoCambia.
func TestG14OgniGoSetModeGuardaLaRisposta(t *testing.T) {
	b, err := os.ReadFile("../ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	html := string(b)
	re := regexp.MustCompile(`call\('goSetMode',[^)]*\)`)
	idx := re.FindAllStringIndex(html, -1)
	if len(idx) < 3 {
		t.Fatalf("trovate solo %d chiamate a goSetMode: il test non guarda più quelle giuste", len(idx))
	}
	for _, p := range idx {
		dopo := html[p[1]:min(len(html), p[1]+220)]
		prima := html[max(0, p[0]-40):p[0]]
		attesa := strings.Contains(prima, "await ") // const r = await call(...); if (r !== 'ok') ...
		then := strings.HasPrefix(dopo, ".then(")
		if !attesa && !then {
			t.Errorf("chiamata a goSetMode senza guardare la risposta: …%s…", html[p[0]:min(len(html), p[1]+60)])
			continue
		}
		if !strings.Contains(dopo, "'ok'") {
			t.Errorf("chiamata a goSetMode che non controlla \"ok\": …%s…", html[p[0]:min(len(html), p[1]+120)])
		}
	}
	// l'isola: la risposta di goDockAzione 'modo' si guarda
	d, err := os.ReadFile("../ui/dock.html")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`call\('goDockAzione', 'modo', id\)\.then\(r => \{\s*if \(r === 'ok'\) return;`).Match(d) {
		t.Error("isola: la risposta di goDockAzione 'modo' non si guarda più")
	}
	// Go: il menu dell'icona guarda il motivo di modoCambia
	tr, err := os.ReadFile("../tray.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(tr), `}); r != "ok" {`) {
		t.Error("tray.go: il motivo di modoCambia non si mostra più")
	}
}
