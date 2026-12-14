package installa

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// correzioni-6 (C6-01): aggiornando con la casella del Desktop spuntata com'era e un programma nuovo (Tasso PDF),
// il programma nuovo ha la sua icona sul Desktop; un collegamento tolto dalla persona non torna (F5-INS-01).
func TestC6DesktopProgrammaNuovo(t *testing.T) {
	for _, togliZip := range []bool{false, true} {
		p := nuovaProva(t, "3.3.1")
		o := p.opzioni(Gaming, Zip)
		o.Desktop = true
		if _, err := p.in.Installa(context.Background(), o); err != nil {
			t.Fatal(err)
		}
		if togliZip {
			os.Remove(filepath.Join(p.desk, "Tasso Zip.lnk")) // tolto dalla persona
		}
		src, e := pacchetto(t, "3.3.2")
		p.in.Sorgente, p.in.Elenco = src, e
		o2 := p.opzioni(Gaming, Zip, PDF) // la pagina: desktop e desktopTogli falsi, desktopNuovi = casella spuntata
		o2.DesktopNuovi = true
		if _, err := p.in.Installa(context.Background(), o2); err != nil {
			t.Fatal(err)
		}
		if !esiste(filepath.Join(p.desk, "Tasso PDF.lnk")) {
			t.Errorf("togliZip=%v: Tasso PDF aggiunto adesso senza icona sul Desktop", togliZip)
		}
		if esiste(filepath.Join(p.desk, "Tasso Zip.lnk")) == togliZip {
			t.Errorf("togliZip=%v: Tasso Zip sul Desktop = %v", togliZip, !togliZip)
		}
		if !esiste(filepath.Join(p.desk, "Tasso.lnk")) {
			t.Errorf("togliZip=%v: Tasso Gaming doveva restare", togliZip)
		}
	}
	// casella tolta (non spuntata, prima non c'era): il programma nuovo non va sul Desktop
	p := nuovaProva(t, "3.3.1")
	if _, err := p.in.Installa(context.Background(), p.opzioni(Gaming, Zip)); err != nil {
		t.Fatal(err)
	}
	src, e := pacchetto(t, "3.3.2")
	p.in.Sorgente, p.in.Elenco = src, e
	if _, err := p.in.Installa(context.Background(), p.opzioni(Gaming, Zip, PDF)); err != nil {
		t.Fatal(err)
	}
	if esiste(filepath.Join(p.desk, "Tasso PDF.lnk")) {
		t.Error("casella non spuntata: Tasso PDF non doveva andare sul Desktop")
	}
}
