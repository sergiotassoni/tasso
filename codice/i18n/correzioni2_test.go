package i18n

import (
	"encoding/json"
	"html"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Correzioni-2 (BUG-C2-01): i testi fissi delle pagine si traducono cercando il testo senza spazi ai bordi
// (translateStatic fa trim). Una chiave che c'è SOLO con uno spazio davanti o dietro non si trova e la riga
// resta in italiano (succedeva a due righe di "Novità della 3.3.2" in en/de/fr/es). Controllo tutte le chiavi.
func TestCorrezioni2ChiaviConSpaziNeiTestiFissi(t *testing.T) {
	var pagine []string
	for _, p := range []string{"ui/index.html", "ui/dock.html", "ui/telecomando.html"} {
		s := asmFile(t, p)
		// solo il testo fuori dagli script e dagli stili
		s = regexp.MustCompile(`(?s)<script.*?</script>|<style.*?</style>`).ReplaceAllString(s, "")
		pagine = append(pagine, html.UnescapeString(s))
	}
	for _, l := range []string{"en", "de", "fr", "es"} {
		var d struct {
			UI map[string]string `json:"ui"`
		}
		if err := json.Unmarshal([]byte(asmFile(t, filepath.Join("i18n", l+".json"))), &d); err != nil {
			t.Fatal(err)
		}
		for k := range d.UI {
			ks := strings.TrimSpace(k)
			if ks == k || ks == "" {
				continue
			}
			if _, ok := d.UI[ks]; ok {
				continue
			}
			re := regexp.MustCompile(`>\s*` + regexp.QuoteMeta(ks) + `\s*<`)
			for i, p := range pagine {
				if re.MatchString(p) {
					t.Errorf("%s: testo fisso della pagina %d con chiave solo con spazi ai bordi: %.60q", l, i, k)
				}
			}
		}
	}
}

// Correzioni-2, Ufficio-2 O2: a fine Modalità riunione il piano di alimentazione di prima torna solo se adesso
// c'è ancora quello messo da Tasso (planTasso, salvato su disco PRIMA di cambiarlo). Se Tasso non l'aveva
// cambiato o se durante la riunione l'ha cambiato l'utente, resta. File vecchi (senza planTasso): come prima.
// (PowerShell non c'è su questo server: si controlla lo script vero, nell'ordine giusto.)
func TestCorrezioni2RiunionePianoDellUtente(t *testing.T) {
	s := asmFile(t, "steps_office3.go")
	i := strings.Index(s, "function Fine-Riunione(")
	if i < 0 {
		t.Fatal("Fine-Riunione non trovata")
	}
	fine := s[i:]
	set := strings.Index(fine, "/setactive ([string]$s.plan)")
	pt := strings.Index(fine, "PSObject.Properties['planTasso']")
	if set < 0 || pt < 0 || pt > set {
		t.Fatal("Fine-Riunione: il piano di prima si rimette senza guardare planTasso")
	}
	riga := fine[strings.LastIndex(fine[:set], "\n"):set]
	if !strings.Contains(riga, "$rimettiPiano") {
		t.Fatalf("Fine-Riunione: setactive non dipende da $rimettiPiano: %q", riga)
	}
	if !strings.Contains(fine[pt:set], "-ieq [string]$pt.Value") || !strings.Contains(fine[:pt], "$rimettiPiano = $true") {
		t.Fatal("Fine-Riunione: manca il confronto con il piano di adesso o il caso dei file vecchi")
	}
	j := strings.Index(s, "$s.planTasso = $hp; $s | ConvertTo-Json | Set-Content")
	k := strings.Index(s, "& powercfg.exe /setactive $hp")
	if j < 0 || k < 0 || j > k {
		t.Fatal("inizio riunione: planTasso va scritto su disco prima di cambiare il piano")
	}
}

// Correzioni-2, Officina-2 O2-1: dopo una caduta di WebView2 avvio.txt non deve scrivere "cambio lingua".
func TestCorrezioni2RegistroDopoCaduta(t *testing.T) {
	s := asmFile(t, "i18n.go")
	f := corpoFunz(t, s, "func riapriDopoCaduta(")
	if strings.Contains(f, "riapriInLingua()") || !strings.Contains(f, `riapriInLingua("")`) {
		t.Fatal("riapriDopoCaduta: la riapertura scrive ancora la riga del cambio lingua")
	}
	r := corpoFunz(t, s, "func riapriInLingua(")
	if strings.Contains(r, `scriviAvvio("cambio lingua`) {
		t.Fatal("riapriInLingua: riga del cambio lingua fissa")
	}
}
