package installa

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// Sergio 3/12: "le impostazioni che la gente mette non si devono modificare con gli aggiornamenti".

// Aggiornamento automatico (da Tasso) sopra un'installazione: la lingua che la persona ha scelto
// dopo nelle Impostazioni di Tasso (HKCU\Software\Tasso\Lingua, la seguono Zip e PDF) non torna
// quella dell'installazione, il nome resta, le cartelle dei dati non si toccano.
func TestAggiornamentoNonCambiaLeScelte(t *testing.T) {
	p := nuovaProva(t, "3.1")
	locale := filepath.Join(t.TempDir(), "AppData", "Local")
	p.in.CartellaDatiUtente = func() string { return locale }
	o := p.opzioni(Gaming, Ufficio, Zip, PDF)
	o.Lingua, o.Nome = "it", "Sergio"
	if _, err := p.in.Installa(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	// dopo, nelle Impostazioni di Tasso: tedesco (scriviLinguaEcosistema)
	p.reg.ScriviTesto(HKCU, ChiaveTasso, "Lingua", "de")
	dati := map[string]string{
		filepath.Join(locale, "Tasso", "settings.json"):            `{"theme":"oro"}`,
		filepath.Join(locale, "TassoTraduce", "impostazioni.json"): `{"lingua_a":"it"}`,
		filepath.Join(locale, "Tasso Zip", "impostazioni.json"):    `{"formato":"7z"}`,
		filepath.Join(locale, "Tasso PDF", "impostazioni.json"):    `{"lingua":"fr"}`,
	}
	for f, c := range dati {
		os.MkdirAll(filepath.Dir(f), 0o755)
		os.WriteFile(f, []byte(c), 0o644)
	}
	st, _ := LeggiStato(p.base)
	src, e := pacchetto(t, "3.2")
	piano, err := PreparaAggiornamento(st, e, "3.1", p.menu, p.desk)
	if err != nil {
		t.Fatal(err)
	}
	if !piano.Opzioni.LinguaGiaScelta || piano.Opzioni.Nome != "" {
		t.Fatalf("opzioni dell'aggiornamento automatico: %+v", piano.Opzioni)
	}
	p.in.Sorgente, p.in.Elenco = src, e
	if _, err := p.in.Installa(context.Background(), piano.Opzioni); err != nil {
		t.Fatal(err)
	}
	if v, _ := p.reg.LeggiTesto(HKCU, ChiaveTasso, "Lingua"); v != "de" {
		t.Fatalf("lingua scelta dalla persona cambiata dall'aggiornamento: %q", v)
	}
	if v, _ := p.reg.LeggiTesto(HKCU, ChiaveTasso, ValoreNome); v != "Sergio" {
		t.Fatalf("nome cambiato: %q", v)
	}
	if p.in.LeggiLingua() != "de" {
		t.Fatalf("LeggiLingua = %q", p.in.LeggiLingua())
	}
	for f, c := range dati {
		if b, err := os.ReadFile(f); err != nil || string(b) != c {
			t.Errorf("%s cambiato dall'aggiornamento: %q %v", f, b, err)
		}
	}
	// installazione dalla finestra con la lingua scelta lì: quella si scrive (scelta della persona)
	o2 := p.opzioni(Gaming, Ufficio, Zip, PDF)
	o2.Lingua = "es"
	if _, err := p.in.Installa(context.Background(), o2); err != nil {
		t.Fatal(err)
	}
	if v, _ := p.reg.LeggiTesto(HKCU, ChiaveTasso, "Lingua"); v != "es" {
		t.Fatalf("lingua scelta nella finestra non scritta: %q", v)
	}
}

// Disinstallazione SENZA "Togli anche i miei dati": restano le impostazioni di Tasso, Tasso Traduce,
// Tasso Zip e Tasso PDF (va via solo la firma salvata di PDF), il nome e la lingua. Con "Togli anche
// i miei dati" vanno via.
func TestDisinstallaTieniDati(t *testing.T) {
	for _, togliDati := range []bool{false, true} {
		p := nuovaProva(t, "3.1")
		locale := filepath.Join(t.TempDir(), "AppData", "Local")
		p.in.CartellaDatiUtente = func() string { return locale }
		o := p.opzioni(TuttiComponenti...)
		o.Nome = "Sergio"
		if _, err := p.in.Installa(context.Background(), o); err != nil {
			t.Fatal(err)
		}
		file := []string{
			filepath.Join(locale, "Tasso", "settings.json"),
			filepath.Join(locale, "TassoTraduce", "impostazioni.json"),
			filepath.Join(locale, "Tasso Zip", "impostazioni.json"),
			filepath.Join(locale, "Tasso PDF", "impostazioni.json"),
		}
		firma := filepath.Join(locale, "Tasso PDF", FileFirmaPDF)
		cache := filepath.Join(locale, "Tasso Zip", "WebView2", "cache.bin")
		for _, f := range append(file, firma, cache) {
			os.MkdirAll(filepath.Dir(f), 0o755)
			os.WriteFile(f, []byte(`{"x":1}`), 0o644)
		}
		r, err := p.in.DisinstallaCon(p.base, TuttiComponenti, OpzioniDisinstalla{TogliDati: togliDati})
		if err != nil || !r.TuttoTolto {
			t.Fatal(r, err)
		}
		if esiste(cache) || esiste(filepath.Dir(cache)) {
			t.Errorf("togliDati=%v: la cartella WebView2 di Tasso Zip è rimasta", togliDati)
		}
		if esiste(firma) {
			t.Errorf("togliDati=%v: la firma salvata di Tasso PDF è rimasta", togliDati)
		}
		for _, f := range file {
			if esiste(f) == togliDati {
				t.Errorf("togliDati=%v: %s esiste=%v", togliDati, f, esiste(f))
			}
		}
		_, nome := p.reg.LeggiTesto(HKCU, ChiaveTasso, ValoreNome)
		_, lingua := p.reg.LeggiTesto(HKCU, ChiaveTasso, "Lingua")
		if nome == togliDati || lingua == togliDati {
			t.Errorf("togliDati=%v: nome rimasto %v, lingua rimasta %v", togliDati, nome, lingua)
		}
		if _, ok := p.reg.LeggiTesto(HKLM, ChiaveDisinstalla, "DisplayName"); ok {
			t.Errorf("togliDati=%v: voce di Programmi e funzionalità rimasta", togliDati)
		}
	}
}
