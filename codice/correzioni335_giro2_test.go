//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 190: i file della 3.3.4 passano nella cartella dell'account solo se la loro chiave si legge.
func TestTelSpostaVecchi(t *testing.T) {
	chiave := protectString(strings.Repeat("A", 43))
	prepara := func(k string) (string, string) {
		da := t.TempDir()
		a := filepath.Join(da, "S-1-5-21-1")
		if err := os.Mkdir(a, 0o755); err != nil {
			t.Fatal(err)
		}
		for n, c := range map[string]string{telDepChiave: k, telDepElenco: "elenco", telDepAcceso: "1"} {
			if err := os.WriteFile(filepath.Join(da, n), []byte(c), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return da, a
	}
	da, a := prepara(chiave)
	telSpostaVecchi(da, a)
	for _, n := range []string{telDepChiave, telDepElenco, telDepAcceso} {
		if _, err := os.Stat(filepath.Join(a, n)); err != nil {
			t.Errorf("%s non spostato: %v", n, err)
		}
	}
	// elenco occupato: errore, niente "acceso"; la volta dopo finisce da dove era rimasto
	da, a = prepara(chiave)
	libera := tieniChiuso(t, filepath.Join(da, telDepChiave))
	if telSpostaVecchi(da, a) == nil {
		t.Error("con la chiave occupata doveva dare errore")
	}
	libera()
	libera = tieniChiuso(t, filepath.Join(da, telDepAcceso))
	if telSpostaVecchi(da, a) == nil {
		t.Error("con un file occupato doveva dare errore")
	}
	if _, err := os.Stat(filepath.Join(a, telDepAcceso)); err == nil {
		t.Error("acceso spostato prima della fine")
	}
	libera()
	if err := telSpostaVecchi(da, a); err != nil {
		t.Error(err)
	}
	for _, n := range []string{telDepChiave, telDepElenco, telDepAcceso} {
		if _, err := os.Stat(filepath.Join(a, n)); err != nil {
			t.Errorf("secondo giro, %s: %v", n, err)
		}
	}
	da, a = prepara("chiave di un altro account")
	telSpostaVecchi(da, a)
	if _, err := os.Stat(filepath.Join(da, telDepElenco)); err != nil {
		t.Error("i telefoni dell'altro account non si toccano:", err)
	}
	if vv, _ := os.ReadDir(a); len(vv) != 0 {
		t.Error("la cartella nuova doveva restare vuota")
	}
}

// 192: il file di lavoro è intero o non c'è, e non scrive mai sopra uno che esiste.
func TestScriviNuovo(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.ps1")
	if err := scriviNuovo(p, "uno"); err != nil {
		t.Fatal(err)
	}
	if scriviNuovo(p, "due") == nil {
		t.Error("doveva rifiutare un file che c'è già")
	}
	if b, _ := os.ReadFile(p); string(b) != "uno" {
		t.Errorf("contenuto cambiato: %q", b)
	}
}

func TestCopertineNull(t *testing.T) {
	vecchia := coverCache
	t.Cleanup(func() { coverCache = vecchia })
	coverCache = nil
	prima, errPrima := os.ReadFile(coverCacheFile())
	t.Cleanup(func() {
		if errPrima == nil {
			_ = os.WriteFile(coverCacheFile(), prima, 0o644)
		} else {
			_ = os.Remove(coverCacheFile())
		}
	})
	_ = os.MkdirAll(filepath.Dir(coverCacheFile()), 0o755)
	if err := os.WriteFile(coverCacheFile(), []byte("null"), 0o644); err != nil {
		t.Skip(err)
	}
	loadCoverCache()
	if coverCache == nil {
		t.Fatal("coverCache nil: la prima copertina farebbe chiudere Tasso")
	}
}
