package main

import (
	"os"
	"path/filepath"
	"testing"
)

// La versione dell'elenco deve essere quella dentro l'exe; provato anche sulle risorse vere di Zip e PDF.
func TestVersioneDiversa(t *testing.T) {
	for _, c := range []struct{ syso, giusta, sbagliata string }{
		{"../../../TassoZip-1.3.2/rsrc_windows_amd64.syso", "1.3.5", "1.3.4"},
		{"../../../TassoPDF-1.1.2/rsrc_windows_amd64.syso", "1.1.5", "1.1.4"},
	} {
		if _, err := os.Stat(c.syso); err != nil {
			t.Skip("risorse non trovate:", err)
		}
		if p := versioneDiversa(c.syso, c.giusta); p != "" {
			t.Fatalf("%s: %s", c.syso, p)
		}
		if p := versioneDiversa(c.syso, c.sbagliata); p == "" {
			t.Fatalf("%s: versione %s accettata", c.syso, c.sbagliata)
		}
	}
	vuoto := filepath.Join(t.TempDir(), "x.exe")
	os.WriteFile(vuoto, []byte("niente"), 0o644)
	if versioneDiversa(vuoto, "1.0") == "" {
		t.Fatal("exe senza versione accettato")
	}
}

// grande-3: la versione scritta dentro Tasso.exe (TASSO-VERSIONE=x;) deve essere -tasso-versione.
func TestTassoVersioneDiversa(t *testing.T) {
	dir := t.TempDir()
	scrivi := func(nome, dentro string) string {
		p := filepath.Join(dir, nome)
		if err := os.WriteFile(p, []byte("MZ...TASSO-VERSIONE=..."+dentro+"...fine"), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	giusto := scrivi("giusto.exe", "TASSO-VERSIONE=3.3;")
	if p := tassoVersioneDiversa(giusto, "3.3"); p != "" {
		t.Fatalf("versione giusta rifiutata: %s", p)
	}
	for _, ver := range []string{"3.2", "3.3.0", "3.4", ""} {
		if p := tassoVersioneDiversa(giusto, ver); p == "" {
			t.Errorf("-tasso-versione %q accettata con 3.3 dentro", ver)
		} else if ver == "3.2" && p != "nell'exe c'è la versione 3.3, ma -tasso-versione dice 3.2" {
			t.Errorf("motivo: %s", p)
		}
	}
	if tassoVersioneDiversa(scrivi("niente.exe", ""), "3.3") == "" {
		t.Error("exe senza versione di Tasso accettato")
	}
	if tassoVersioneDiversa(scrivi("due.exe", "TASSO-VERSIONE=3.3;TASSO-VERSIONE=3.2;"), "3.3") == "" {
		t.Error("exe con due versioni diverse accettato")
	}
	if tassoVersioneDiversa(filepath.Join(dir, "manca.exe"), "3.3") == "" {
		t.Error("exe che non c'è accettato")
	}
}
