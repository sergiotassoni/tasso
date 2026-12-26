package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 174: i file vecchi lasciati da un Tasso Setup chiuso alla fine vanno via, ma mai se
// l'installazione è a metà (servono a Ripara) o appena fatta.
func TestV335TogliVecchiSetup(t *testing.T) {
	prova := func(eta time.Duration, altro string) bool {
		d := t.TempDir()
		v := filepath.Join(d, ".tasso-setup-vecchio")
		_ = os.MkdirAll(filepath.Join(v, "tasso"), 0o755)
		_ = os.WriteFile(filepath.Join(v, "tasso", "Tasso.exe"), []byte("x"), 0o644)
		if altro != "" {
			_ = os.WriteFile(filepath.Join(d, altro), nil, 0o644)
		}
		q := time.Now().Add(-eta)
		_ = os.Chtimes(v, q, q)
		togliVecchiSetup(d)
		_, err := os.Lstat(v)
		return os.IsNotExist(err)
	}
	if !prova(time.Hour, "") {
		t.Error("avanzo non tolto")
	}
	if prova(time.Minute, "") {
		t.Error("tolto troppo presto")
	}
	for _, n := range []string{".tasso-setup-in-corso", ".tasso-setup-nuovo"} {
		if prova(time.Hour, n) {
			t.Error("tolto con l'installazione a metà:", n)
		}
	}
	togliVecchiSetup("")
}
