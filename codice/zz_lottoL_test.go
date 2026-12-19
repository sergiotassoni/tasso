package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// Lotto L (C2B-12): copiaCartellaSemplice copia a pezzi (io.Copy) e il contenuto resta uguale.
func TestLottoLCopiaCartellaSemplice(t *testing.T) {
	da, a := t.TempDir(), filepath.Join(t.TempDir(), "copia")
	grande := bytes.Repeat([]byte("tasso"), 3<<20) // 15 MB
	if err := os.MkdirAll(filepath.Join(da, "sotto"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(da, "sotto", "grande.bin"), grande, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(da, "piccolo.txt"), []byte("ciao"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := copiaCartellaSemplice(da, a); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(a, "sotto", "grande.bin")); err != nil || !bytes.Equal(b, grande) {
		t.Fatalf("file grande copiato male: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(a, "piccolo.txt")); string(b) != "ciao" {
		t.Fatal("file piccolo copiato male")
	}
}
