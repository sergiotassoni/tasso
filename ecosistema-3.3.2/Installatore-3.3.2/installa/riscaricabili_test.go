package installa

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// Disinstallazione silenziosa (/S): via i file riscaricabili di TassoTraduce (modelli, llama-server,
// DLL, file di lavoro), ma impostazioni, memoria e librerie delle traduzioni, copie dei giochi e
// Portachiavi restano. Senza TogliRiscaricabili (finestra senza "togli anche i miei dati") resta tutto.
func TestDisinstallaSilenziosaTogliRiscaricabili(t *testing.T) {
	for _, togli := range []bool{false, true} {
		p := nuovaProva(t, "3.1")
		if _, err := p.in.Installa(context.Background(), p.opzioni(Gaming, Ufficio)); err != nil {
			t.Fatal(err)
		}
		dati := t.TempDir()
		scrivi := func(rel string) {
			f := filepath.Join(dati, rel)
			os.MkdirAll(filepath.Dir(f), 0o755)
			os.WriteFile(f, []byte("x"), 0o644)
		}
		via := []string{`TassoTraduce/modelli/ia/llama/llama-server.exe`, `TassoTraduce/modelli/ia/llama/ggml.dll`,
			`TassoTraduce/modelli/ia/modello.gguf`, `TassoTraduce/modelli/lingue/iten/model.bin`, `TassoTraduce/lavoro/cattura.png`}
		restano := []string{`TassoTraduce/impostazioni.json`, `TassoTraduce/memoria-traduzioni-2.json`,
			`TassoTraduce/librerie/gioco.json`, `TassoTraduce/copie-giochi/k/originali/a.txt`,
			`Tasso/settings.json`, `Tasso/vault.dat`}
		for _, f := range append(append([]string{}, via...), restano...) {
			scrivi(f)
		}
		p.in.CartellaDatiUtente = func() string { return dati }
		r, err := p.in.DisinstallaCon(p.base, []Componente{Gaming, Ufficio},
			OpzioniDisinstalla{TassoGiaPulito: true, TogliRiscaricabili: togli})
		if err != nil || len(r.NonTolti) != 0 {
			t.Fatal(r, err)
		}
		for _, f := range restano {
			if !esiste(filepath.Join(dati, f)) {
				t.Fatalf("togli=%v: tolto %s, doveva restare", togli, f)
			}
		}
		for _, f := range via {
			if esiste(filepath.Join(dati, f)) == togli {
				t.Fatalf("togli=%v: %s esiste=%v", togli, f, !togli)
			}
		}
		if togli && (esiste(filepath.Join(dati, "TassoTraduce", "modelli")) || esiste(filepath.Join(dati, "TassoTraduce", "lavoro"))) {
			t.Fatal("cartelle riscaricabili rimaste")
		}
	}
}

// Codici d'uscita del modo silenzioso come li chiede il Microsoft Store.
func TestUscitaStore(t *testing.T) {
	casi := []struct {
		codice int
		inUso  bool
		atteso int
	}{
		{UscitaFatto, false, 0}, {UscitaRiavvio, false, 3010}, {UscitaErrore, false, 1603},
		{UscitaErrore, true, 1}, {UscitaGiaAperto, false, 1618},
	}
	for _, c := range casi {
		if g := UscitaStore(c.codice, c.inUso); g != c.atteso {
			t.Fatalf("UscitaStore(%d, %v) = %d, atteso %d", c.codice, c.inUso, g, c.atteso)
		}
	}
}

func TestComeSistema(t *testing.T) {
	if !ComeSistema("S-1-5-18") || ComeSistema("S-1-5-21-1-2-3-1001") || ComeSistema("") || ComeSistema("S-1-5-18-1") {
		t.Fatal("ComeSistema")
	}
}
