package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// I registri delle pulizie si tengono solo gli ultimi n; avvio.txt, crash.txt e le cartelle restano.
func TestRegistriVecchi(t *testing.T) {
	d := t.TempDir()
	for _, n := range []string{"tasso_20261201_100000.txt", "tasso_20261203_090000.txt", "tasso_20261202_120000.txt", "avvio.txt", "crash.txt",
		"ottimizza_20261201_100000.txt", "ottimizza_20261202_100000.txt"} {
		if err := os.WriteFile(filepath.Join(d, n), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.Mkdir(filepath.Join(d, "tasso_cartella.txt"), 0o755)
	voci, err := os.ReadDir(d)
	if err != nil {
		t.Fatal(err)
	}
	got := registriVecchi(voci, 2)
	if len(got) != 1 || got[0] != "tasso_20261201_100000.txt" {
		t.Fatalf("registriVecchi = %v", got)
	}
	if registriVecchi(voci, 3) != nil {
		t.Fatal("con 3 registri e n=3 non si toglie niente")
	}
	// gli ottimizza_ si contano per conto loro
	if got := registriVecchi(voci, 1); len(got) != 3 || got[2] != "ottimizza_20261201_100000.txt" {
		t.Fatalf("registriVecchi(1) = %v", got)
	}
	var _ fs.DirEntry = voci[0]
}
