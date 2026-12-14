// Tasso Zip - comprime ed estrae i tuoi file.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

package archivio

import (
	"archive/zip"
	"context"
	"encoding/binary"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"
)

// nomi nella codifica di un PC giapponese (Shift-JIS, 932) e coreano (CP949): il secondo byte
// di ソ e di 表 è 0x5C, cioè "\" (sorpresa-37).
var (
	nomeSJIS  = string([]byte{0x83, 0x5C, 0x83, 0x74, 0x83, 0x67, '/', 0x95, 0x5C, 0x8E, 0xA6, '.', 't', 'x', 't'}) // ソフト/表示.txt
	nomeCP949 = string([]byte{0xBB, 0xE7, 0xC1, 0xF8, '.', 'j', 'p', 'g'})                                          // 사진.jpg
)

// extra7075: il campo extra Info-ZIP "Unicode Path" (versione 1, CRC32 del nome grezzo, nome UTF-8).
func extra7075(grezzo, utf string, crc uint32) []byte {
	d := []byte{1, 0, 0, 0, 0}
	binary.LittleEndian.PutUint32(d[1:], crc)
	d = append(d, utf...)
	e := []byte{0x75, 0x70, 0, 0}
	binary.LittleEndian.PutUint16(e[2:], uint16(len(d)))
	return append(e, d...)
}

func zipNomiGrezzi(t *testing.T, arch string, voci []zip.FileHeader) {
	t.Helper()
	f, err := os.Create(arch)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for i := range voci {
		h := voci[i]
		h.NonUTF8 = true
		h.Method = zip.Deflate
		w, err := zw.CreateHeader(&h)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte("dati"))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
}

func TestNomeUnicodeExtra7075(t *testing.T) {
	giusto := extra7075(nomeSJIS, "ソフト/表示.txt", crc32.ChecksumIEEE([]byte(nomeSJIS)))
	if u, ok := nomeUnicodeExtra(nomeSJIS, giusto); !ok || u != "ソフト/表示.txt" {
		t.Fatalf("0x7075 giusto non letto: %q %v", u, ok)
	}
	// CRC sbagliato (il nome è stato cambiato dopo): non si usa
	if _, ok := nomeUnicodeExtra(nomeSJIS, extra7075(nomeSJIS, "altro.txt", 12345)); ok {
		t.Fatal("0x7075 con CRC sbagliato usato")
	}
	// versione sconosciuta, campo troncato, nome non UTF-8: non si usa e non si cade
	v2 := extra7075(nomeSJIS, "x.txt", crc32.ChecksumIEEE([]byte(nomeSJIS)))
	v2[4] = 2
	for _, e := range [][]byte{v2, giusto[:7], {0x75, 0x70, 0xff, 0xff, 1}, extra7075(nomeSJIS, nomeCP949, crc32.ChecksumIEEE([]byte(nomeSJIS))), nil} {
		if u, ok := nomeUnicodeExtra(nomeSJIS, e); ok {
			t.Errorf("extra %x accettato: %q", e, u)
		}
	}
}

// Zip giapponese e coreano con il campo 0x7075 (come li fanno 7-Zip e WinRAR): elenco ed
// estrazione danno i nomi veri, anche su un PC con un'altra codifica; niente cartelle in più.
func TestZipNomiAsiaticiCon7075(t *testing.T) {
	dir := t.TempDir()
	arch := filepath.Join(dir, "asia.zip")
	zipNomiGrezzi(t, arch, []zip.FileHeader{
		{Name: nomeSJIS, Extra: extra7075(nomeSJIS, "ソフト/表示.txt", crc32.ChecksumIEEE([]byte(nomeSJIS)))},
		{Name: nomeCP949, Extra: extra7075(nomeCP949, "사진.jpg", crc32.ChecksumIEEE([]byte(nomeCP949)))},
	})
	el, err := Elenca(context.Background(), arch, "")
	if err != nil {
		t.Fatal(err)
	}
	visti := map[string]bool{}
	for _, v := range el.Voci {
		visti[v.Nome] = true
	}
	if !visti["ソフト/表示.txt"] || !visti["사진.jpg"] {
		t.Fatalf("elenco sbagliato: %v", visti)
	}
	dest := filepath.Join(dir, "fuori")
	os.MkdirAll(dest, 0o755)
	ris, err := Estrai(context.Background(), arch, OpzioniEstrai{Modo: ModoQui, Destinazione: dest})
	if err != nil {
		t.Fatal(err)
	}
	if ris.File != 2 {
		t.Fatalf("%d file", ris.File)
	}
	for _, p := range []string{filepath.Join(dest, "ソフト", "表示.txt"), filepath.Join(dest, "사진.jpg")} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("manca %s: %v", p, err)
		}
	}
	// la selezione con i nomi dell'elenco prende il file giusto
	dest2 := filepath.Join(dir, "scelto")
	os.MkdirAll(dest2, 0o755)
	if ris, err := Estrai(context.Background(), arch, OpzioniEstrai{Modo: ModoQui, Destinazione: dest2, Selezione: []string{"사진.jpg"}}); err != nil || ris.File != 1 {
		t.Fatalf("selezione: %v %d", err, ris.File)
	}
}

// Senza 0x7075 su Linux resta il ripiego (charmap): niente cadute, il nome resta dentro la
// cartella. La decodifica vera 932/949 la fa Windows (TestDecodificaCodePageWindows).
func TestZipNomiAsiaticiSenza7075NonCade(t *testing.T) {
	dir := t.TempDir()
	arch := filepath.Join(dir, "vecchio.zip")
	zipNomiGrezzi(t, arch, []zip.FileHeader{{Name: nomeCP949}})
	dest := filepath.Join(dir, "fuori")
	os.MkdirAll(dest, 0o755)
	ris, err := Estrai(context.Background(), arch, OpzioniEstrai{Modo: ModoQui, Destinazione: dest})
	if err != nil || ris.File != 1 {
		t.Fatalf("%v %d", err, ris.File)
	}
}
