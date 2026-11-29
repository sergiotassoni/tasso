package i18n

import (
	"os"
	"strings"
	"testing"

	"tasso/tempcpu"
)

// 3.3: la temperatura del processore (HWiNFO, LibreHardwareMonitor, OpenHardwareMonitor, zona
// termica). Le frasi nuove sono uguali nello script di Risolvi, nella finestra e in tempcpu, e
// sono tradotte in tutte le lingue, sia per la finestra (ui) sia per gli script (ps).
func TestTemperaturaProcessoreTradotta(t *testing.T) {
	steps, err := os.ReadFile("../steps_gamefix4.go")
	if err != nil {
		t.Skip("steps_gamefix4.go non trovato")
	}
	html, err := os.ReadFile("../ui/index.html")
	if err != nil {
		t.Skip("index.html non trovato")
	}
	hint := tempcpu.MessaggioNessunaFonte
	for _, f := range []string{"'" + hint + "'", "' (fonte: '", "'" + tempcpu.NomeFonte(tempcpu.FonteZona) + "'", "'HWiNFO'", "'OpenHardwareMonitor'"} {
		if !strings.Contains(string(steps), f) {
			t.Errorf("steps_gamefix4.go: manca %s", f)
		}
	}
	for _, f := range []string{"_t('" + hint + "')", "_t('" + tempcpu.NomeFonte(tempcpu.FonteZona) + "')", "_t('fonte: ')", "_t('Processore adesso')", "_t('processore a ')"} {
		if !strings.Contains(string(html), f) {
			t.Errorf("index.html: manca %s", f)
		}
	}
	// nessun nome di server nelle frasi per l'utente
	for _, no := range []string{"http", "www.", ".com", "server"} {
		if strings.Contains(strings.ToLower(hint), no) {
			t.Errorf("la frase per l'utente contiene %q", no)
		}
	}
	for _, l := range append([]string{"en"}, lingue...) {
		d := leggi(t, l)
		for _, k := range []string{hint, " (fonte: ", "zona termica (stima)"} {
			if strings.TrimSpace(d["ps"][k]) == "" {
				t.Errorf("%s.json/ps: manca %q", l, k)
			}
		}
		for _, k := range []string{hint, "fonte: ", "zona termica (stima)", "Processore adesso", "processore a "} {
			if strings.TrimSpace(d["ui"][k]) == "" {
				t.Errorf("%s.json/ui: manca %q", l, k)
			}
		}
		if d["ui"][hint] != d["ps"][hint] || d["ui"]["zona termica (stima)"] != d["ps"]["zona termica (stima)"] {
			t.Errorf("%s.json: la stessa frase è tradotta in due modi tra finestra e script", l)
		}
		for _, p := range []string{"HWiNFO", "LibreHardwareMonitor"} {
			if !strings.Contains(d["ui"][hint], p) {
				t.Errorf("%s.json: la frase deve nominare %s", l, p)
			}
		}
	}
}
