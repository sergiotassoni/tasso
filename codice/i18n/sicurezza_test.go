package i18n

import (
	"os"
	"strings"
	"testing"

	"tasso/sicurezza"
)

// giro11 (Sergio 11/12, salute falsa dopo l'accensione): tutti i testi del giudizio su antivirus e
// firewall (sicurezza/) e quelli nuovi degli script sono tradotti nella sezione "ps", con lo stesso
// {0}. Il giudizio si traduce intero (trGoIntero), mai a pezzi.
func TestSicurezzaTradotta(t *testing.T) {
	frasi := append([]string{}, sicurezza.Testi()...)
	frasi = append(frasi, "1 periferica con problemi", "Premi Controlla: Tasso ti spiega come sistemarla.",
		"Premi Controlla: Tasso ti spiega come sistemarle.", "Sicurezza: non riesco a controllarla", "Guarda in Sicurezza di Windows.",
		"INFO  Sicurezza: non riesco a controllarla. Guarda in Sicurezza di Windows.", "ATTENZIONE: 1 periferica con problemi:",
		"Scarico gli aggiornamenti dell'antivirus...", "Antivirus aggiornato.")
	for _, l := range append([]string{"en"}, lingue...) {
		d := leggi(t, l)
		for _, f := range frasi {
			v := strings.TrimSpace(d["ps"][f])
			if v == "" {
				t.Errorf("%s: testo non tradotto: %q", l, f)
				continue
			}
			if strings.Contains(f, "{0}") != strings.Contains(v, "{0}") {
				t.Errorf("%s: {0} perso in %q → %q", l, f, v)
			}
		}
		for _, f := range []string{"Aggiorna l'antivirus", "Scarica gli ultimi aggiornamenti di Microsoft Defender (1-2 minuti)."} {
			if strings.TrimSpace(d["go"][f]) == "" {
				t.Errorf("%s: nome del passaggio non tradotto: %q", l, f)
			}
		}
	}
	// Le frasi degli script ci sono davvero negli script (se cambiano, cambia anche il test).
	var tutto strings.Builder
	for _, f := range []string{"../extras_scripts.go", "../steps_extra.go", "../sicurezza_windows.go", "../perif/perif.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		tutto.Write(b)
	}
	for _, f := range frasi[len(sicurezza.Testi()):] {
		if !strings.Contains(tutto.String(), "'"+strings.ReplaceAll(f, "'", "''")+"'") {
			t.Errorf("frase non trovata negli script: %q", f)
		}
	}
}
