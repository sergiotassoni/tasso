package installa

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// giro 4: Tasso copia HWiNFO in <cartella di Tasso>\strumenti\HWiNFO ("Sistema HWiNFO"). Un
// aggiornamento (anche di Tasso stesso, anche ripetuto) NON la tocca; la disinstallazione di Tasso
// la toglie insieme a lavoro, strumenti e driver.
func TestG4AggiornamentoTieneHWiNFO(t *testing.T) {
	p := nuovaProva(t, "3.3.1")
	if _, err := p.in.Installa(context.Background(), p.opzioni(TuttiComponenti...)); err != nil {
		t.Fatal(err)
	}
	hw := filepath.Join(p.base, "strumenti", "HWiNFO", "HWiNFO64.exe")
	ini := filepath.Join(p.base, "strumenti", "HWiNFO", "HWiNFO64.INI")
	for _, f := range []string{hw, ini} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("copia di Tasso"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, ver := range []string{"3.3.2", "3.3.3"} {
		src, e := pacchetto(t, ver)
		p.in.Sorgente, p.in.Elenco = src, e
		if _, err := p.in.Installa(context.Background(), p.opzioni(TuttiComponenti...)); err != nil {
			t.Fatal(err)
		}
		if leggi(t, filepath.Join(p.base, "Tasso.exe")) != "tasso "+ver {
			t.Fatalf("Tasso non aggiornato a %s", ver)
		}
		if leggi(t, hw) != "copia di Tasso" || leggi(t, ini) != "copia di Tasso" {
			t.Fatalf("aggiornamento a %s: strumenti\\HWiNFO cambiata o tolta", ver)
		}
	}
	// solo Zip aggiornato: HWiNFO resta
	if _, err := p.in.Installa(context.Background(), p.opzioni(Zip)); err != nil {
		t.Fatal(err)
	}
	if !esiste(hw) {
		t.Fatal("aggiornamento di Zip: strumenti\\HWiNFO tolta")
	}
	// disinstallazione di Tasso: la copia di HWiNFO va via con strumenti
	if _, err := p.in.Disinstalla(p.base, []Componente{Gaming, Ufficio}); err != nil {
		t.Fatal(err)
	}
	if esiste(hw) || esiste(filepath.Join(p.base, "strumenti")) {
		t.Fatal("disinstallazione: strumenti\\HWiNFO doveva andare via")
	}
}
