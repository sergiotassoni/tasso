// Tasso Zip - comprime ed estrae i tuoi file.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

package archivio

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func tarDi(t *testing.T, p string, voci [][2]string) {
	t.Helper()
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for _, v := range voci {
		if err := tw.WriteHeader(&tar.Header{Name: v[0], Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(v[1])), ModTime: time.Now()}); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(v[1]))
	}
	tw.Close()
	if err := os.WriteFile(p, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func leggi(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("%s: %v", p, err)
	}
	return string(b)
}

// Giro 3, Z7: "Estrai qui" con nomi doppi nell'archivio: il primo tiene il nome, il secondo
// prende "(2)", il terzo "(3)"… come in ModoNormale. Anche con un file già presente.
func TestGiro3EstraiQuiNomiDoppi(t *testing.T) {
	dir := t.TempDir()
	arch := filepath.Join(dir, "d.tar")
	tarDi(t, arch, [][2]string{{"ok.txt", "primo"}, {"ok.txt", "secondo"}, {"ok.txt", "terzo"}, {"altro.txt", "x"}})
	dest := filepath.Join(dir, "qui")
	os.MkdirAll(dest, 0o755)
	if _, err := Estrai(context.Background(), arch, OpzioniEstrai{Modo: ModoQui, Destinazione: dest}); err != nil {
		t.Fatal(err)
	}
	if g := leggi(t, filepath.Join(dest, "ok.txt")); g != "primo" {
		t.Errorf("ok.txt = %q, atteso il primo", g)
	}
	if g := leggi(t, filepath.Join(dest, "ok (2).txt")); g != "secondo" {
		t.Errorf("ok (2).txt = %q, atteso il secondo", g)
	}
	if g := leggi(t, filepath.Join(dest, "ok (3).txt")); g != "terzo" {
		t.Errorf("ok (3).txt = %q, atteso il terzo", g)
	}
	// ModoNormale: lo stesso ordine
	ris, err := Estrai(context.Background(), arch, OpzioniEstrai{Modo: ModoNormale})
	if err != nil {
		t.Fatal(err)
	}
	if g := leggi(t, filepath.Join(ris.Cartella, "ok.txt")); g != "primo" {
		t.Errorf("normale: ok.txt = %q", g)
	}
	// Con "ok.txt" già nella cartella: quello vecchio non si tocca, poi (2) e (3) in ordine
	dest2 := filepath.Join(dir, "qui2")
	os.MkdirAll(dest2, 0o755)
	os.WriteFile(filepath.Join(dest2, "ok.txt"), []byte("mio"), 0o644)
	if _, err := Estrai(context.Background(), arch, OpzioniEstrai{Modo: ModoQui, Destinazione: dest2}); err != nil {
		t.Fatal(err)
	}
	for n, atteso := range map[string]string{"ok.txt": "mio", "ok (2).txt": "primo", "ok (3).txt": "secondo", "ok (4).txt": "terzo"} {
		if g := leggi(t, filepath.Join(dest2, n)); g != atteso {
			t.Errorf("con file già presente: %s = %q, atteso %q", n, g, atteso)
		}
	}
}

// Giro 3, Z7: con più di 9 doppioni "(10)" va dopo "(9)".
func TestGiro3EstraiQuiDieciDoppi(t *testing.T) {
	dir := t.TempDir()
	arch := filepath.Join(dir, "d.tar")
	var voci [][2]string
	for i := 1; i <= 11; i++ {
		voci = append(voci, [2]string{"a.txt", string(rune('A' + i - 1))})
	}
	tarDi(t, arch, voci)
	dest := filepath.Join(dir, "qui")
	os.MkdirAll(dest, 0o755)
	if _, err := Estrai(context.Background(), arch, OpzioniEstrai{Modo: ModoQui, Destinazione: dest}); err != nil {
		t.Fatal(err)
	}
	if g := leggi(t, filepath.Join(dest, "a.txt")); g != "A" {
		t.Errorf("a.txt = %q", g)
	}
	if g := leggi(t, filepath.Join(dest, "a (11).txt")); g != "K" {
		t.Errorf("a (11).txt = %q", g)
	}
}

// Giro 3, Z8: gli spazi normali all'inizio del nome restano; quelli speciali (invisibili) no;
// un nome di soli spazi (o spazi e punti) si scarta; " con.txt" resta un nome riservato.
func TestGiro3SpaziIniziali(t *testing.T) {
	casi := map[string]string{
		" spazio davanti.txt": " spazio davanti.txt",
		"  due.txt":           "  due.txt",
		"　ideografico.txt":    "ideografico.txt",
		" nbsp.txt":           "nbsp.txt",
		"   ":                 "",
		" .":                  "",
		" ..":                 "",
		"　..":                 "",
		" con.txt":            "_ con.txt",
		" fattura.pdf ":       " fattura.pdf",
	}
	for in, atteso := range casi {
		if g := PulisciNome(in); g != atteso {
			t.Errorf("PulisciNome(%q) = %q, atteso %q", in, g, atteso)
		}
	}
	// e dall'archivio vero: esce con lo spazio, dentro la cartella
	dir := t.TempDir()
	arch := filepath.Join(dir, "s.zip")
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	w, _ := zw.Create(" spazio davanti.txt")
	w.Write([]byte("ciao"))
	w, _ = zw.Create(" ../ fuori.txt")
	w.Write([]byte("no"))
	zw.Close()
	os.WriteFile(arch, b.Bytes(), 0o644)
	dest := filepath.Join(dir, "qui")
	os.MkdirAll(dest, 0o755)
	if _, err := Estrai(context.Background(), arch, OpzioniEstrai{Modo: ModoQui, Destinazione: dest}); err != nil {
		t.Fatal(err)
	}
	if g := leggi(t, filepath.Join(dest, " spazio davanti.txt")); g != "ciao" {
		t.Errorf("contenuto %q", g)
	}
	if _, err := os.Stat(filepath.Join(dir, " fuori.txt")); err == nil {
		t.Error("\" ../\" è uscito dalla cartella")
	}
}

// Giro 3, Z10: chiave dei nomi come NTFS (maiuscolo): Kelvin e "k" diversi, "Foto" e "foto" uguali.
func TestGiro3ChiaveWindows(t *testing.T) {
	if chiaveWindows("Foto") != chiaveWindows("foto") || chiaveWindows("ÀÈ") != chiaveWindows("àè") {
		t.Error("maiuscole e minuscole devono essere lo stesso nome")
	}
	if chiaveWindows("K") == chiaveWindows("k") {
		t.Error("il segno del Kelvin e k sono due nomi diversi per Windows")
	}
}
