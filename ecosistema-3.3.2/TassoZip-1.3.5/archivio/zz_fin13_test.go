// Tasso Zip - Copyright (C) 2026 Sergio Tassoni - GPL-3.0-or-later (vedi LICENSE).

package archivio

// fin331-13: file da 0 byte e "Estrai qui" con file e cartella dello stesso nome.

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

func TestFin13ArchivioVuoto(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"vuoto.zip", "vuoto.7z", "vuoto.rar", "vuoto.tar.gz"} {
		p := filepath.Join(dir, n)
		os.WriteFile(p, nil, 0o644)
		if _, err := Estrai(context.Background(), p, OpzioniEstrai{}); Codice(err) != Codice(ErrRovinato) {
			t.Errorf("%s estrai: codice %q, atteso %q", n, Codice(err), Codice(ErrRovinato))
		}
		if _, err := Elenca(context.Background(), p, ""); Codice(err) != Codice(ErrRovinato) {
			t.Errorf("%s elenca: codice %q, atteso %q", n, Codice(err), Codice(ErrRovinato))
		}
	}
	// un file con dentro testo resta "formato non riconosciuto"
	p := filepath.Join(dir, "testo.zip")
	os.WriteFile(p, []byte("non sono uno zip, sono un testo un po' lungo"), 0o644)
	if _, err := Estrai(context.Background(), p, OpzioniEstrai{}); Codice(err) != Codice(ErrFormato) {
		t.Errorf("testo: codice %q, atteso %q", Codice(err), Codice(ErrFormato))
	}
}

func TestFin13QuiFileECartellaOmonimi(t *testing.T) {
	for _, ordine := range [][]string{{"dir/x", "dir"}, {"dir", "dir/x"}} {
		dir := t.TempDir()
		p := filepath.Join(dir, "a.zip")
		zipConNomi(t, p, ordine)
		dest := filepath.Join(dir, "qui")
		os.MkdirAll(filepath.Join(dest, "dir"), 0o755)
		os.WriteFile(filepath.Join(dest, "dir", "mio.txt"), []byte("mio"), 0o644)
		if _, err := Estrai(context.Background(), p, OpzioniEstrai{Modo: ModoQui, Destinazione: dest}); err != nil {
			t.Fatal(err)
		}
		voci, _ := os.ReadDir(dest)
		var nomi []string
		for _, v := range voci {
			nomi = append(nomi, v.Name())
		}
		sort.Strings(nomi)
		if len(nomi) != 3 || nomi[0] != "dir" || nomi[1] != "dir (2)" || nomi[2] != "dir (3)" {
			t.Errorf("ordine %v: nomi %v, attesi [dir, dir (2), dir (3)]", ordine, nomi)
		}
		if x, _ := os.ReadFile(filepath.Join(dest, "dir", "mio.txt")); string(x) != "mio" {
			t.Errorf("ordine %v: toccata la cartella dell'utente", ordine)
		}
	}
}
