//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTogliCopiaSetup(t *testing.T) {
	base := t.TempDir()
	d := filepath.Join(base, ".tasso-setup-vecchio", "tasso")
	dopo := time.Now().Add(2 * time.Hour)
	scrivi := func(p string) {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	scrivi(filepath.Join(d, "Tasso.exe"))
	if togliCopiaSetupIn(base, dopo) {
		t.Error("senza tasso-setup.json non è la cartella dell'installatore")
	}
	scrivi(filepath.Join(base, "tasso-setup.json"))
	segno := filepath.Join(base, ".tasso-setup-in-corso")
	scrivi(segno)
	if togliCopiaSetupIn(base, dopo) {
		t.Error("installazione a metà: la copia serve per tornare indietro")
	}
	_ = os.Remove(segno)
	if togliCopiaSetupIn(base, time.Now()) {
		t.Error("copia appena fatta: l'installatore può essere ancora al lavoro")
	}
	if !togliCopiaSetupIn(base, dopo) || fileExists(filepath.Join(d, "Tasso.exe")) {
		t.Error("la copia rimasta doveva andare via")
	}
}

// 23: pulsanti ed elenchi di file non sono campi dove scrivere.
func TestVtNonSiScrive(t *testing.T) {
	if vtNonSiScrive[uiaControlEdit] || !vtNonSiScrive[50000] || !vtNonSiScrive[50007] {
		t.Error("campi e pulsanti confusi")
	}
}
