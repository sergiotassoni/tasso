package installa

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// correzioni-5 (F5-INS-01): quello che la pagina manda adesso aggiornando dalla finestra con la casella del
// Desktop com'era (desktop e desktopTogli falsi): il collegamento tolto dalla persona non torna, gli altri restano.
func TestC5DesktopFinestraComEra(t *testing.T) {
	p := nuovaProva(t, "3.3.1")
	o := p.opzioni(Gaming, Zip, PDF)
	o.Desktop = true
	if _, err := p.in.Installa(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(p.desk, "Tasso Zip.lnk")) // tolto dalla persona
	src, e := pacchetto(t, "3.3.2")
	p.in.Sorgente, p.in.Elenco = src, e
	o2 := p.opzioni(Gaming, Zip, PDF) // casella com'era: Desktop e DesktopTogli falsi
	if _, err := p.in.Installa(context.Background(), o2); err != nil {
		t.Fatal(err)
	}
	if esiste(filepath.Join(p.desk, "Tasso Zip.lnk")) {
		t.Error("il collegamento di Tasso Zip tolto dalla persona è tornato sul Desktop")
	}
	if !esiste(filepath.Join(p.desk, "Tasso.lnk")) || !esiste(filepath.Join(p.desk, "Tasso PDF.lnk")) {
		t.Error("gli altri collegamenti sul Desktop dovevano restare")
	}
}
