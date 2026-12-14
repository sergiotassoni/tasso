package installa

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// correzioni-7d: il collegamento di Tasso si chiama solo "Tasso" (l'icona cambia con la modalità).

func lnkIn(t *testing.T, dir string) []string {
	t.Helper()
	ee, _ := os.ReadDir(dir)
	var out []string
	for _, e := range ee {
		if strings.HasPrefix(e.Name(), "Tasso") && !strings.Contains(e.Name(), "Zip") && !strings.Contains(e.Name(), "PDF") {
			out = append(out, e.Name())
		}
	}
	return out
}

// installazione nuova: un solo "Tasso.lnk" nel menu e sul Desktop, con Gaming, Ufficio o tutti e due.
func TestC7dInstallazioneNuovaSoloTasso(t *testing.T) {
	for _, cc := range [][]Componente{{Gaming}, {Ufficio}, {Gaming, Ufficio}, TuttiComponenti} {
		p := nuovaProva(t, "3.3.2")
		o := p.opzioni(cc...)
		o.Desktop = true
		if _, err := p.in.Installa(context.Background(), o); err != nil {
			t.Fatal(err)
		}
		for _, d := range []string{p.menu, p.desk} {
			if n := lnkIn(t, d); len(n) != 1 || n[0] != "Tasso.lnk" {
				t.Fatalf("%v in %s: %v (voluto solo Tasso.lnk)", cc, d, n)
			}
		}
		if !strings.EqualFold(filepath.Base(p.coll[filepath.Join(p.menu, "Tasso.lnk")].Destinazione), "Tasso.exe") {
			t.Fatal("Tasso.lnk non porta a Tasso.exe")
		}
	}
}

// come lo lasciava la 3.3.1: i collegamenti di Tasso col nome vecchio (file e tasso-setup.json).
func comeLa331(t *testing.T, p *prova, nome string) {
	t.Helper()
	for _, d := range []string{p.menu, p.desk} {
		if esiste(filepath.Join(d, "Tasso.lnk")) {
			if err := os.Rename(filepath.Join(d, "Tasso.lnk"), filepath.Join(d, nome)); err != nil {
				t.Fatal(err)
			}
		}
	}
	f := filepath.Join(p.base, FileStato)
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(f, []byte(strings.ReplaceAll(string(b), "Tasso.lnk", nome)), 0o644)
}

// aggiornamento da 3.3.1 con "Tasso Gaming" / "Tasso Ufficio": restano col loro nome, nessun
// "Tasso" in più; Tasso PDF nuovo ha la sua icona (C6-01); un collegamento tolto non torna (F5-INS-01).
func TestC7dAggiornamentoNomeVecchioResta(t *testing.T) {
	for _, nome := range []string{"Tasso Gaming.lnk", "Tasso Ufficio.lnk"} {
		p := nuovaProva(t, "3.3.1")
		o := p.opzioni(Gaming, Ufficio, Zip)
		o.Desktop = true
		if _, err := p.in.Installa(context.Background(), o); err != nil {
			t.Fatal(err)
		}
		comeLa331(t, p, nome)
		src, e := pacchetto(t, "3.3.2")
		p.in.Sorgente, p.in.Elenco = src, e
		o2 := p.opzioni(Gaming, Ufficio, Zip, PDF)
		o2.DesktopNuovi = true
		if _, err := p.in.Installa(context.Background(), o2); err != nil {
			t.Fatal(err)
		}
		for _, d := range []string{p.menu, p.desk} {
			if n := lnkIn(t, d); len(n) != 1 || n[0] != nome {
				t.Fatalf("%s: in %s %v (voluto solo %s)", nome, d, n, nome)
			}
		}
		if !esiste(filepath.Join(p.desk, "Tasso PDF.lnk")) || !esiste(filepath.Join(p.desk, "Tasso Zip.lnk")) {
			t.Fatal("Zip e PDF devono tenere il loro nome e la loro icona")
		}
		st, _ := LeggiStato(p.base)
		n := 0
		for _, c := range st.Collegamenti {
			if c.Programma == ProgTasso {
				n++
				if filepath.Base(c.Percorso) != nome {
					t.Fatalf("tasso-setup.json: %s", c.Percorso)
				}
			}
		}
		if n != 2 {
			t.Fatalf("tasso-setup.json: %d collegamenti di Tasso", n)
		}
	}
	// F5-INS-01: "Tasso Gaming" tolto dal Desktop dalla persona: non torna, e nemmeno "Tasso"
	p := nuovaProva(t, "3.3.1")
	o := p.opzioni(Gaming)
	o.Desktop = true
	if _, err := p.in.Installa(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	comeLa331(t, p, "Tasso Gaming.lnk")
	os.Remove(filepath.Join(p.desk, "Tasso Gaming.lnk"))
	src, e := pacchetto(t, "3.3.2")
	p.in.Sorgente, p.in.Elenco = src, e
	o2 := p.opzioni(Gaming)
	o2.DesktopNuovi = true
	if _, err := p.in.Installa(context.Background(), o2); err != nil {
		t.Fatal(err)
	}
	if n := lnkIn(t, p.desk); len(n) != 0 {
		t.Fatalf("Desktop: %v (il collegamento tolto non doveva tornare)", n)
	}
	if n := lnkIn(t, p.menu); len(n) != 1 || n[0] != "Tasso Gaming.lnk" {
		t.Fatalf("menu: %v", n)
	}
}

// disinstallazione: via "Tasso", "Tasso Gaming" e "Tasso Ufficio" (menu e Desktop) se portano a
// questo Tasso.exe, anche se non sono in tasso-setup.json; uno che porta altrove resta.
func TestC7dDisinstallaTogliTutti(t *testing.T) {
	p := nuovaProva(t, "3.3.2")
	o := p.opzioni(Gaming, Ufficio, Zip)
	o.Desktop = true
	if _, err := p.in.Installa(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(p.base, "Tasso.exe")
	for _, d := range []string{p.menu, p.desk} {
		os.WriteFile(filepath.Join(d, "Tasso Gaming.lnk"), []byte("->"+exe), 0o644)
		os.WriteFile(filepath.Join(d, "Tasso Ufficio.lnk"), []byte("->"+exe), 0o644)
	}
	altro := filepath.Join(p.desk, "Tasso Ufficio.lnk")
	os.WriteFile(altro, []byte(`->D:\altro\Tasso.exe`), 0o644) // non è nostro
	p.in.DestinazioneCollegamento = func(f string) (string, error) {
		b, err := os.ReadFile(f)
		if err != nil {
			return "", err
		}
		if s := string(b); strings.HasPrefix(s, "->") {
			return s[2:], nil
		}
		return p.coll[f].Destinazione, nil
	}
	r, err := p.in.DisinstallaCon(p.base, []Componente{Gaming, Ufficio}, OpzioniDisinstalla{
		TassoGiaPulito: true, CartelleCollegamenti: []string{p.menu, p.desk}})
	if err != nil {
		t.Fatal(err)
	}
	if n := lnkIn(t, p.menu); len(n) != 0 {
		t.Fatalf("menu: restano %v (%v)", n, r.NonTolti)
	}
	if n := lnkIn(t, p.desk); len(n) != 1 || n[0] != "Tasso Ufficio.lnk" || !esiste(altro) {
		t.Fatalf("Desktop: %v (doveva restare solo quello che porta altrove)", n)
	}
	if !esiste(filepath.Join(p.menu, "Tasso Zip.lnk")) {
		t.Fatal("Tasso Zip doveva restare")
	}
}

// disinstallazione di una sola modalità: "Tasso Gaming" diventa "Tasso" solo se va via Gaming.
func TestC7dDisinstallaUnaModalita(t *testing.T) {
	for _, togli := range []Componente{Gaming, Ufficio} {
		p := nuovaProva(t, "3.3.1")
		if _, err := p.in.Installa(context.Background(), p.opzioni(Gaming, Ufficio)); err != nil {
			t.Fatal(err)
		}
		comeLa331(t, p, "Tasso Gaming.lnk")
		if _, err := p.in.Disinstalla(p.base, []Componente{togli}); err != nil {
			t.Fatal(err)
		}
		voluto := "Tasso Gaming.lnk"
		if togli == Gaming {
			voluto = "Tasso.lnk"
		}
		if n := lnkIn(t, p.menu); len(n) != 1 || n[0] != voluto {
			t.Fatalf("tolto %s: menu %v (voluto %s)", togli, n, voluto)
		}
	}
}
