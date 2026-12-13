package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"
)

// Giro 14 (G14-02): i valori di com'era della Silenziosa (SilenziosaPrima: turbo del processore e ricerca
// di Windows) vanno nel file per le copie di sicurezza come quelli delle altre modalità, prima che
// "Togli Tasso" cancelli la chiave. Prova con una chiave di prova al posto di quella vera.
func TestG14SalvaNonRimesseConSilenziosa(t *testing.T) {
	if !strings.Contains(strings.Join(chiaviValoriDiPrima, "|"), chiaveSilenziosa) {
		t.Fatal("chiaviValoriDiPrima senza SilenziosaPrima")
	}
	const prova = `Software\Tasso\ProvaG14SilenziosaPrima`
	k, _, err := registry.CreateKey(registry.CURRENT_USER, prova, registry.SET_VALUE)
	if err != nil {
		t.Skip("registro non scrivibile:", err)
	}
	_ = k.SetStringValue("TurboPlan", "381b4222-f694-41f0-9685-ff5bb260df2e")
	_ = k.SetDWordValue("TurboAc", 2)
	k.Close()
	defer registry.DeleteKey(registry.CURRENT_USER, prova)
	vecchie := chiaviValoriDiPrima
	chiaviValoriDiPrima = []string{prova}
	defer func() { chiaviValoriDiPrima = vecchie }()

	app, _ := preparaApp(t)
	impostazioniPulite(t)
	if !ciSonoValoriDiPrima() {
		t.Fatal("ciSonoValoriDiPrima non vede i valori della Silenziosa")
	}
	if !salvaNonRimesse([]string{msgSilenziosaTurboRimasto}) {
		t.Fatal("file non scritto")
	}
	l, _ := filepath.Glob(filepath.Join(app, "impostazioni-non-rimesse", "impostazioni-di-prima_*.json"))
	if len(l) != 1 {
		t.Fatalf("%v", l)
	}
	b, _ := os.ReadFile(l[0])
	for _, c := range []string{"ProvaG14SilenziosaPrima", "TurboPlan", "381b4222", "TurboAc"} {
		if !strings.Contains(string(b), c) {
			t.Fatalf("manca %q: %s", c, b)
		}
	}
}

// La frase della Silenziosa quando il turbo non torna è la stessa in Go e nello script, ed è nel dizionario.
func TestG14FraseTurboRimasto(t *testing.T) {
	if !strings.Contains(silenziosaRimettiScript, strings.ReplaceAll(msgSilenziosaTurboRimasto, "'", "''")) {
		t.Fatal("frase diversa tra Go e silenziosaRimettiScript")
	}
}
