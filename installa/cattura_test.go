package installa

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 3.3: Tasso Cattura nell'installatore unico, come Tasso Zip e Tasso PDF.

func TestCatturaComponente(t *testing.T) {
	if ProgrammaDi(Cattura) != ProgCattura || CartellaCattura != "Tasso Cattura" {
		t.Fatal("Cattura: programma o cartella sbagliati")
	}
	if TuttiComponenti[len(TuttiComponenti)-1] != Cattura {
		t.Fatalf("Cattura deve essere l'ultima casella: %v", TuttiComponenti)
	}
	c, err := Normalizza([]Componente{"Cattura", "gaming", "cattura"})
	if err != nil || TestoComponenti(c) != "gaming,cattura" {
		t.Fatalf("Normalizza: %v %v", c, err)
	}
	// il valore Componenti scritto da un installatore 3.3 (un 3.2 legge solo quello che conosce)
	if got := TestoComponenti(LeggiComponenti("gaming,ufficio,zip,pdf,cattura")); got != "gaming,ufficio,zip,pdf,cattura" {
		t.Fatalf("LeggiComponenti: %s", got)
	}
	pp := ProgrammiPer([]Componente{Cattura, Ufficio})
	if len(pp) != 2 || pp[0] != ProgTasso || pp[1] != ProgCattura {
		t.Fatalf("ProgrammiPer: %v", pp)
	}
	b := filepath.Join("C:", "Programmi", "Tasso")
	if CartellaDi(b, ProgCattura) != filepath.Join(b, "Tasso Cattura") {
		t.Fatal("CartellaDi(cattura)")
	}
	if NomiCollegamento[ProgCattura] != "Tasso Cattura.lnk" {
		t.Fatal("nome del collegamento")
	}
	if cartellaDatiProgramma(ProgCattura) != "Tasso Cattura" || tracceDi(ProgCattura) != nil {
		t.Fatal("Cattura: la cartella dei dati è Tasso Cattura e nel registro non scrive niente")
	}
}

// Solo Cattura: file nella sua cartella, collegamento nel menu Start; sul Desktop solo se scelto.
func TestCatturaSolaEDesktopFacoltativo(t *testing.T) {
	p := nuovaProva(t, "3.3")
	st, err := p.in.Installa(context.Background(), p.opzioni(Cattura))
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(p.base, "Tasso Cattura", "TassoCattura.exe")
	if leggi(t, exe) != "cattura 3.3" || esiste(filepath.Join(p.base, "Tasso.exe")) || esiste(filepath.Join(p.base, "Tasso PDF")) {
		t.Fatal("file sbagliati")
	}
	if !esiste(filepath.Join(p.base, NomeDisinstalla)) {
		t.Fatal("manca il disinstallatore")
	}
	if len(p.coll) != 1 || !esiste(filepath.Join(p.menu, "Tasso Cattura.lnk")) || esiste(filepath.Join(p.desk, "Tasso Cattura.lnk")) {
		t.Fatalf("collegamenti senza Desktop: %v", p.coll)
	}
	if v, _ := p.reg.LeggiTesto(HKLM, ChiaveTasso, "Componenti"); v != "cattura" {
		t.Fatalf("Componenti = %q", v)
	}
	if _, ok := p.reg.LeggiTesto(HKLM, ChiaveTasso, "Modalita"); ok {
		t.Fatal("Modalita senza Tasso")
	}
	if st.Programmi[ProgCattura].Versione != "3.3" {
		t.Fatalf("versione di Cattura in tasso-setup.json: %+v", st.Programmi[ProgCattura])
	}
	// reinstallo con il Desktop: adesso c'è anche lì
	o := p.opzioni(Cattura)
	o.Desktop = true
	if _, err := p.in.Installa(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if c := p.coll[filepath.Join(p.desk, "Tasso Cattura.lnk")]; c.Destinazione != exe || c.Descrizione != "Tasso Cattura" {
		t.Fatalf("collegamento sul Desktop: %+v", c)
	}
}

// Disinstallando Cattura va via la sua cartella in %LOCALAPPDATA% (impostazioni e webhook di
// Discord cifrati), tolta con il token dell'utente; foto e clip in Video\Tasso Cattura restano.
func TestDisinstallaCatturaTieneFotoEClip(t *testing.T) {
	p := nuovaProva(t, "3.3")
	utente := t.TempDir()
	locale := filepath.Join(utente, "AppData", "Local")
	video := filepath.Join(utente, "Videos", "Tasso Cattura")
	p.in.CartellaDatiUtente = func() string { return locale }
	var conToken []string
	p.in.TogliCartellaUtente = func(d string) error { conToken = append(conToken, d); return os.RemoveAll(d) }
	o := p.opzioni(Zip, Cattura)
	o.Desktop = true
	if _, err := p.in.Installa(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{filepath.Join(locale, "Tasso Cattura", "impostazioni.json"), filepath.Join(locale, "Tasso Cattura", "destinazioni.dat"),
		filepath.Join(locale, "Tasso Zip", "impostazioni.json"), filepath.Join(video, "Gioco 2026-11-29 21-00-00.mp4"), filepath.Join(video, "Gioco 2026-11-29 21-00-05.png")} {
		os.MkdirAll(filepath.Dir(f), 0o755)
		os.WriteFile(f, []byte("x"), 0o644)
	}
	// nella cartella di Cattura un file non dell'installatore: resta, e con lui la cartella
	mio := filepath.Join(p.base, "Tasso Cattura", "mio.txt")
	os.WriteFile(mio, []byte("mio"), 0o644)
	r, err := p.in.Disinstalla(p.base, []Componente{Cattura})
	if err != nil || r.TuttoTolto {
		t.Fatal(err)
	}
	if esiste(filepath.Join(p.base, "Tasso Cattura", "TassoCattura.exe")) || esiste(filepath.Join(p.base, "Tasso Cattura", "LEGGIMI.txt")) ||
		esiste(filepath.Join(p.menu, "Tasso Cattura.lnk")) || esiste(filepath.Join(p.desk, "Tasso Cattura.lnk")) {
		t.Fatal("Cattura non tolto del tutto")
	}
	if !esiste(mio) {
		t.Fatal("tolto un file non dell'installatore")
	}
	if esiste(filepath.Join(locale, "Tasso Cattura")) {
		t.Fatal("resta la cartella dei dati di Tasso Cattura")
	}
	if len(conToken) != 1 || conToken[0] != filepath.Join(locale, "Tasso Cattura") {
		t.Fatalf("cartella dei dati non tolta con il token dell'utente: %v", conToken)
	}
	if !esiste(filepath.Join(locale, "Tasso Zip", "impostazioni.json")) || !esiste(filepath.Join(p.base, "Tasso Zip", "TassoZip.exe")) ||
		!esiste(filepath.Join(p.menu, "Tasso Zip.lnk")) {
		t.Fatal("togliendo Cattura è andato via qualcosa di Zip")
	}
	for _, f := range []string{"Gioco 2026-11-29 21-00-00.mp4", "Gioco 2026-11-29 21-00-05.png"} {
		if !esiste(filepath.Join(video, f)) {
			t.Fatalf("la disinstallazione ha toccato foto e clip: manca %s", f)
		}
	}
	// via anche l'ultimo: foto e clip restano lo stesso
	if r, err := p.in.Disinstalla(p.base, []Componente{Zip}); err != nil || !r.TuttoTolto {
		t.Fatal("doveva togliere tutto", err)
	}
	if !esiste(filepath.Join(video, "Gioco 2026-11-29 21-00-00.mp4")) {
		t.Fatal("foto e clip tolte con l'ultimo programma")
	}
}

// Aggiornando solo Tasso, TassoCattura.exe aperto non si chiude (la sua cartella è esclusa);
// aggiornando Cattura sì.
func TestCriteriChiusuraCattura(t *testing.T) {
	_, e := pacchetto(t, "3.3")
	base := `C:\Program Files\Tasso`
	c := CriteriPer(base, []Componente{Gaming}, nil, e, nil, 0, "")
	escl := strings.Join(c.Escluse, "|")
	if !strings.Contains(escl, "Tasso Cattura") || !strings.Contains(escl, "Tasso Zip") || !strings.Contains(escl, "Tasso PDF") {
		t.Fatalf("Escluse: %v", c.Escluse)
	}
	exe := filepath.Join(base, "Tasso Cattura", "TassoCattura.exe")
	lista := []Processo{{PID: 10, Padre: 1, Nome: "TassoCattura.exe", Percorso: exe}}
	if len(DaChiudere(lista, c)) != 0 {
		t.Fatal("aggiornando solo Tasso si chiuderebbe Tasso Cattura")
	}
	c = CriteriPer(base, []Componente{Cattura}, nil, e, nil, 0, "")
	if d := DaChiudere(lista, c); len(d) != 1 || d[0].PID != 10 {
		t.Fatalf("aggiornando Cattura il suo exe aperto va chiuso: %v", d)
	}
}

// Cancellazioni al riavvio rimaste da una disinstallazione: reinstallando Cattura si annullano
// quelle dei suoi file, reinstallando solo Tasso restano.
func TestCancellazioniPendentiCattura(t *testing.T) {
	base := `C:\Program Files\Tasso`
	voci := []string{`\??\C:\Program Files\Tasso\Tasso Cattura\TassoCattura.exe`, ""}
	if _, n := TogliCancellazioniPendenti(voci, base, []Programma{ProgTasso}); n != 0 {
		t.Fatal("reinstallando solo Tasso è stata annullata la cancellazione di un file di Cattura")
	}
	if out, n := TogliCancellazioniPendenti(voci, base, []Programma{ProgCattura}); n != 1 || len(out) != 0 {
		t.Fatalf("reinstallando Cattura: %v %d", out, n)
	}
}

// La cartella "Tasso Cattura" rimasta da sola dopo una disinstallazione è un resto di Tasso.
func TestRestiConCartellaCattura(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(filepath.Join(d, "Tasso Cattura"), 0o755)
	voci, _ := os.ReadDir(d)
	if !SoloRestiTasso(voci) {
		t.Fatal("Tasso Cattura non riconosciuta come resto")
	}
}
