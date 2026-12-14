package installa

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Giro 3, c): un file occupato alla disinstallazione si rinomina accanto con un nome da buttare
// (.vecchio-N) PRIMA di farlo cancellare a Windows al riavvio. Il nome vero resta libero: una
// reinstallazione prima del riavvio non trova cancellazioni sui file nuovi, e
// TogliCancellazioniPendenti (che lascia stare i .vecchio-N) non deve togliere niente.
func TestOccupatoRinominatoPrimaDelRiavvio(t *testing.T) {
	p := nuovaProva(t, "3.1")
	if _, err := p.in.Installa(context.Background(), p.opzioni(TuttiComponenti...)); err != nil {
		t.Fatal(err)
	}
	occupato := errors.New("occupato")
	p.in.TogliFile = func(f string) error {
		if strings.HasSuffix(f, "TassoPDF.exe") {
			return occupato
		}
		return os.Remove(f)
	}
	p.in.Bloccato = func(err error) bool { return errors.Is(err, occupato) }
	p.in.Dormi = func(time.Duration) {}
	var alRiavvio []string
	p.in.CancellaAlRiavvio = func(f string) error { alRiavvio = append(alRiavvio, f); return nil }
	r, err := p.in.Disinstalla(p.base, TuttiComponenti)
	if err != nil {
		t.Fatal(err)
	}
	vero := filepath.Join(CartellaDi(p.base, ProgPDF), "TassoPDF.exe")
	if len(r.AlRiavvio) != 1 || r.AlRiavvio[0] != vero {
		t.Fatalf("la pagina deve dire il file vero: %q", r.AlRiavvio)
	}
	if len(alRiavvio) != 1 || alRiavvio[0] != vero+".vecchio-1" {
		t.Fatalf("a Windows va il nome da buttare: %q", alRiavvio)
	}
	if esiste(vero) || !esiste(vero+".vecchio-1") {
		t.Fatal("il file occupato non è stato rinominato accanto")
	}
	// reinstallo prima di riavviare: niente da annullare
	voci := []string{`\??\` + alRiavvio[0], ""}
	if _, n := TogliCancellazioniPendenti(voci, p.base, []Programma{ProgPDF, ProgSetup}); n != 0 {
		t.Fatalf("cancellazioni da annullare: %d", n)
	}
}

// Se la rinomina non riesce (file aperto senza permesso di rinominarlo), al riavvio si cancella
// con il suo nome, come prima (allora serve annullaCancellazioniPendenti reinstallando).
func TestOccupatoSenzaRinominaAlRiavvioColNome(t *testing.T) {
	p := nuovaProva(t, "3.1")
	if _, err := p.in.Installa(context.Background(), p.opzioni(TuttiComponenti...)); err != nil {
		t.Fatal(err)
	}
	occupato := errors.New("occupato")
	p.in.TogliFile = func(f string) error {
		if strings.HasSuffix(f, "TassoZip.exe") {
			return occupato
		}
		return os.Remove(f)
	}
	p.in.Rinomina = func(a, b string) error {
		if strings.HasSuffix(a, "TassoZip.exe") {
			return occupato
		}
		return os.Rename(a, b)
	}
	p.in.Bloccato = func(err error) bool { return errors.Is(err, occupato) }
	p.in.Dormi = func(time.Duration) {}
	var alRiavvio []string
	p.in.CancellaAlRiavvio = func(f string) error { alRiavvio = append(alRiavvio, f); return nil }
	r, err := p.in.Disinstalla(p.base, TuttiComponenti)
	if err != nil {
		t.Fatal(err)
	}
	vero := filepath.Join(CartellaDi(p.base, ProgZip), "TassoZip.exe")
	if len(alRiavvio) != 1 || alRiavvio[0] != vero || len(r.AlRiavvio) != 1 {
		t.Fatalf("al riavvio: %q / %q", alRiavvio, r.AlRiavvio)
	}
}

// Windows non accetta la cancellazione al riavvio: il file torna al suo nome e resta tra i non
// tolti (mai "si cancella al riavvio" se non è vero).
func TestRiavvioRifiutatoTornaAlNome(t *testing.T) {
	p := nuovaProva(t, "3.1")
	if _, err := p.in.Installa(context.Background(), p.opzioni(TuttiComponenti...)); err != nil {
		t.Fatal(err)
	}
	occupato := errors.New("occupato")
	p.in.TogliFile = func(f string) error {
		if strings.HasSuffix(f, "TassoPDF.exe") {
			return occupato
		}
		return os.Remove(f)
	}
	p.in.Bloccato = func(err error) bool { return errors.Is(err, occupato) }
	p.in.Dormi = func(time.Duration) {}
	p.in.CancellaAlRiavvio = func(string) error { return os.ErrPermission }
	r, err := p.in.Disinstalla(p.base, TuttiComponenti)
	if err != nil {
		t.Fatal(err)
	}
	vero := filepath.Join(CartellaDi(p.base, ProgPDF), "TassoPDF.exe")
	if len(r.AlRiavvio) != 0 || len(r.NonTolti) != 1 || r.NonTolti[0] != vero {
		t.Fatalf("al riavvio %q, non tolti %q", r.AlRiavvio, r.NonTolti)
	}
	if !esiste(vero) || esiste(vero+".vecchio-1") {
		t.Fatal("il file doveva tornare al suo nome")
	}
}

// Una cartella di lavoro di Tasso con un file occupato: il file va al riavvio con un nome da
// buttare, le cartelle col loro nome (dopo i file, dalla più interna).
func TestCartellaLavoroOccupataRinomina(t *testing.T) {
	p := nuovaProva(t, "3.1")
	in := p.in
	var alRiavvio []string
	in.CancellaAlRiavvio = func(f string) error { alRiavvio = append(alRiavvio, f); return nil }
	d := filepath.Join(t.TempDir(), "lavoro")
	sotto := filepath.Join(d, "modelli")
	if err := os.MkdirAll(sotto, 0o755); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(sotto, "llama.dll")
	os.WriteFile(f, []byte("x"), 0o644)
	in.cancellaAlRiavvioCon(d, true)
	want := []string{f + ".vecchio-1", sotto, d}
	if strings.Join(alRiavvio, "|") != strings.Join(want, "|") {
		t.Fatalf("al riavvio %q, attesi %q", alRiavvio, want)
	}
	if esiste(f) {
		t.Fatal("nome vero ancora occupato")
	}
}

// e) Modo silenzioso (Microsoft Store): gli argomenti accettati.
func TestArgSilenzioso(t *testing.T) {
	for _, a := range []string{"/S", "/s", "/silent", "/SILENT", "--silenzioso"} {
		if !ArgSilenzioso(a) {
			t.Errorf("%q non riconosciuto", a)
		}
	}
	for _, a := range []string{"", "S", "-s", "/q", "--silent-x", "--disinstalla", "/S=1"} {
		if ArgSilenzioso(a) {
			t.Errorf("%q riconosciuto per sbaglio", a)
		}
	}
}

// e) Il modo silenzioso sceglie come la pagina: installazione nuova = tutti i programmi dentro
// l'installatore; aggiornamento = solo quelli installati e mai una versione più vecchia; poi
// installa con lo stesso motore (stesso registro, voce per disinstallare senza finestre).
func TestScelteSilenziose(t *testing.T) {
	p := nuovaProva(t, "3.1")
	e := p.in.Elenco
	scelti, tieni, err := ScelteSilenziose(nil, nil, e, "")
	if err != nil || tieni || TestoComponenti(scelti) != "gaming,ufficio,zip,pdf" {
		t.Fatalf("nuova: %v %v %v", scelti, tieni, err)
	}
	o := p.opzioni(scelti...)
	st, err := p.in.Installa(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := p.reg.LeggiTesto(HKLM, ChiaveDisinstalla, "QuietUninstallString"); v != `"`+filepath.Join(p.base, NomeDisinstalla)+`" /S` {
		t.Fatalf("QuietUninstallString = %q", v)
	}
	// aggiornamento: installati solo Zip e Ufficio -> solo quelli
	st.Componenti = []Componente{Ufficio, Zip}
	scelti, _, err = ScelteSilenziose(st, st, e, "")
	if err != nil || TestoComponenti(scelti) != "ufficio,zip" {
		t.Fatalf("aggiornamento: %v %v", scelti, err)
	}
	// Tasso già più nuovo (Tasso si è aggiornato da solo: VERSIONE 9.0): resta com'è
	scelti, _, err = ScelteSilenziose(st, st, e, "9.0")
	if err != nil || TestoComponenti(scelti) != "zip" {
		t.Fatalf("Tasso più nuovo: %v %v", scelti, err)
	}
	// tutto già più nuovo: niente da fare (non è un errore: i programmi ci sono)
	vecchia := *st
	vecchia.Componenti = []Componente{Gaming}
	if _, _, err := ScelteSilenziose(&vecchia, &vecchia, e, "9.0"); !errors.Is(err, ErrNienteDaInstallare) {
		t.Fatalf("niente da fare: %v", err)
	}
	// ecosistema installato più nuovo: il disinstallatore resta
	nuova := *st
	nuova.Versione = "9.0"
	if _, tieni, _ := ScelteSilenziose(&nuova, &nuova, e, ""); !tieni {
		t.Fatal("disinstallatore più nuovo sostituito")
	}
	// il registro non sa niente, ma nella cartella c'è già un'installazione: come la pagina, tutti
	// spuntati e poi mai indietro con quello che c'è lì
	scelti, _, err = ScelteSilenziose(nil, &vecchia, e, "9.0")
	if err != nil || TestoComponenti(scelti) != "zip,pdf" {
		t.Fatalf("registro vuoto: %v %v", scelti, err)
	}
	if _, _, err := ScelteSilenziose(nil, nil, nil, ""); err == nil {
		t.Fatal("senza elenco")
	}
}

// e) Disinstallazione silenziosa: di base tutto quello che c'è; con --scegli= solo quello (se
// installato). Il codice d'uscita dice sempre il vero.
func TestDisinstallaSilenziosaScelteEsito(t *testing.T) {
	st := &Stato{Componenti: []Componente{Gaming, Ufficio, Zip}}
	if g := ScelteDisinstallaSilenziosa(st, nil); TestoComponenti(g) != "gaming,ufficio,zip" {
		t.Fatalf("tutto: %v", g)
	}
	if g := ScelteDisinstallaSilenziosa(st, []Componente{Gaming, Ufficio, PDF}); TestoComponenti(g) != "gaming,ufficio" {
		t.Fatalf("scelti: %v", g)
	}
	if g := ScelteDisinstallaSilenziosa(nil, nil); g != nil {
		t.Fatal("niente installato")
	}
	casi := []struct {
		r    *Risultato
		err  error
		vale int
	}{
		{&Risultato{TuttoTolto: true}, nil, UscitaFatto},
		{&Risultato{AlRiavvio: []string{"x"}}, nil, UscitaRiavvio},
		{&Risultato{NonTolti: []string{"x"}, AlRiavvio: []string{"y"}}, nil, UscitaErrore},
		{&Risultato{}, errors.New("no"), UscitaErrore},
		{nil, nil, UscitaErrore},
	}
	for i, c := range casi {
		if g := EsitoDisinstallaSilenziosa(c.r, c.err); g != c.vale {
			t.Errorf("caso %d: %d invece di %d", i, g, c.vale)
		}
	}
}
