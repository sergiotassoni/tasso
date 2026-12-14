package archivio

// Collaudo giro 4 (squadra nuova): test della squadra, tenuti come prove in più.

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func g4zip(t *testing.T, p string, voci [][2]string) {
	t.Helper()
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, v := range voci {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: v[0], Method: zip.Deflate})
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(v[1]))
	}
	zw.Close()
	f.Close()
}

func g4elenco(root string) map[string]string {
	m := map[string]string{}
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root || d.IsDir() {
			return nil
		}
		r, _ := filepath.Rel(root, p)
		b, _ := os.ReadFile(p)
		if d.Type()&fs.ModeSymlink != 0 {
			r += " [SYMLINK]"
		}
		m[r] = string(b)
		return nil
	})
	return m
}

func g4fuori(base, dest string, arch ...string) []string {
	var out []string
	filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == base || d.IsDir() || p == dest || strings.HasPrefix(p, dest+string(filepath.Separator)) {
			return nil
		}
		for _, a := range arch {
			if p == a {
				return nil
			}
		}
		out = append(out, p)
		return nil
	})
	return out
}

// Z7: Estrai qui con tre e con dodici voci dello stesso nome, più un file già presente.
func TestG4EstraiQuiOrdine(t *testing.T) {
	base := t.TempDir()
	arch := filepath.Join(base, "a.zip")
	var voci [][2]string
	for i := 1; i <= 12; i++ {
		voci = append(voci, [2]string{"doc.txt", "v" + string(rune('A'+i-1))})
	}
	voci = append(voci, [2]string{"altro.txt", "x"}, [2]string{"DOC.TXT", "maiuscolo"})
	g4zip(t, arch, voci)
	dest := filepath.Join(base, "out")
	os.MkdirAll(dest, 0o755)
	os.WriteFile(filepath.Join(dest, "doc.txt"), []byte("GIA"), 0o644)
	ris, err := Estrai(context.Background(), arch, OpzioniEstrai{Modo: ModoQui, Destinazione: dest})
	if err != nil {
		t.Fatal(err)
	}
	m := g4elenco(dest)
	var k []string
	for x := range m {
		k = append(k, x+"="+m[x])
	}
	sort.Strings(k)
	t.Logf("file=%d rinominati=%d saltati=%q\n%s", ris.File, ris.Rinominati, ris.Saltati, strings.Join(k, "\n"))
	if m["doc.txt"] != "GIA" {
		t.Errorf("il file che c'era è stato toccato: %q", m["doc.txt"])
	}
	// su Linux DOC.TXT è un nome diverso: deve uscire così
	if m["DOC.TXT"] != "maiuscolo" {
		t.Errorf("DOC.TXT = %q", m["DOC.TXT"])
	}
	// le 12 voci in ordine: (2)=A, (3)=B ... (13)=L
	for i := 0; i < 12; i++ {
		n := "doc (" + g4itoa(i+2) + ").txt"
		if m[n] != "v"+string(rune('A'+i)) {
			t.Errorf("%s = %q, atteso v%c", n, m[n], 'A'+i)
		}
	}
}

func g4itoa(i int) string {
	if i < 10 {
		return string(rune('0' + i))
	}
	return g4itoa(i/10) + string(rune('0'+i%10))
}

// Z8: spazi all'inizio; nessuno deve uscire o diventare ".."
func TestG4SpaziInizialiMalevoli(t *testing.T) {
	base := t.TempDir()
	arch := filepath.Join(base, "s.zip")
	nomi := []string{" ../e1.txt", "  ../e2.txt", " ..", " .", "  /e3.txt", " \t../e4.txt", "\u00a0../e5.txt", " \u3000../e6.txt",
		" con", "  NUL.txt", " com1.log", " nota.txt", "  doppio spazio.txt", " cartella/ dentro.txt", "  ", " ./ok.txt", " ..\\e7.txt", "a/ ../../e8.txt"}
	var voci [][2]string
	for _, n := range nomi {
		voci = append(voci, [2]string{n, "x"})
	}
	g4zip(t, arch, voci)
	for _, modo := range []ModoEstrai{ModoQui, ModoNormale, ModoCartella} {
		b2 := filepath.Join(base, "b"+string(modo))
		os.MkdirAll(b2, 0o755)
		dest := filepath.Join(b2, "out")
		os.MkdirAll(dest, 0o755)
		ris, err := Estrai(context.Background(), arch, OpzioniEstrai{Modo: modo, Destinazione: dest})
		t.Logf("modo %q err=%v file=%d saltati=%d", modo, err, ris.File, len(ris.Saltati))
		for n := range g4elenco(dest) {
			t.Logf("   uscito %q", n)
			for _, p := range strings.Split(n, string(filepath.Separator)) {
				if strings.TrimSpace(p) == ".." || strings.TrimSpace(p) == "." {
					t.Errorf("pezzo pericoloso %q in %q", p, n)
				}
			}
		}
		if o := g4fuori(b2, dest); len(o) > 0 {
			t.Errorf("FUORI: %q", o)
		}
	}
}

// zip-slip, tar con link, bomba: ripetute sui sorgenti 1.3.5
func TestG4Malevoli(t *testing.T) {
	base := t.TempDir()
	arch := filepath.Join(base, "m.zip")
	g4zip(t, arch, [][2]string{{"../../slip1.txt", "x"}, {`..\slip2.txt`, "x"}, {"/abs.txt", "x"}, {`C:\w.txt`, "x"}, {"a/../../slip3.txt", "x"},
		{"..\u2215slip4.txt", "x"}, {"\uff0e\uff0e/slip5.txt", "x"}, {"ok.txt:ads", "x"}, {"CON.txt", "x"}, {"K\u212a.txt", "kelvin"}, {"kk.txt", "kk"}})
	dest := filepath.Join(base, "o1")
	os.MkdirAll(dest, 0o755)
	ris, err := Estrai(context.Background(), arch, OpzioniEstrai{Modo: ModoQui, Destinazione: dest})
	t.Logf("zip: err=%v file=%d saltati=%q", err, ris.File, ris.Saltati)
	for n := range g4elenco(dest) {
		t.Logf("   uscito %q", n)
	}
	if o := g4fuori(base, dest, arch); len(o) > 0 {
		t.Errorf("FUORI: %q", o)
	}
	// tar: symlink fuori e poi file attraverso il symlink; hardlink a /etc/passwd
	tp := filepath.Join(base, "m.tar")
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	tw.WriteHeader(&tar.Header{Name: "l", Typeflag: tar.TypeSymlink, Linkname: base})
	tw.WriteHeader(&tar.Header{Name: "l/pwn.txt", Typeflag: tar.TypeReg, Size: 1, Mode: 0o644})
	tw.Write([]byte("p"))
	tw.WriteHeader(&tar.Header{Name: "h", Typeflag: tar.TypeLink, Linkname: "/etc/passwd"})
	tw.WriteHeader(&tar.Header{Name: "../t-slip.txt", Typeflag: tar.TypeReg, Size: 1, Mode: 0o644})
	tw.Write([]byte("s"))
	tw.Close()
	os.WriteFile(tp, buf.Bytes(), 0o644)
	dest2 := filepath.Join(base, "o2")
	os.MkdirAll(dest2, 0o755)
	ris, err = Estrai(context.Background(), tp, OpzioniEstrai{Modo: ModoQui, Destinazione: dest2})
	t.Logf("tar: err=%v file=%d saltati=%q", err, ris.File, ris.Saltati)
	for n := range g4elenco(dest2) {
		t.Logf("   uscito %q", n)
		if strings.Contains(n, "SYMLINK") {
			t.Errorf("symlink creato %s", n)
		}
	}
	if _, err := os.Stat(filepath.Join(base, "pwn.txt")); err == nil {
		t.Error("scritto attraverso il symlink")
	}
	if o := g4fuori(base, dest2, append([]string{arch, tp}, g4tutti(dest)...)...); len(o) > 0 {
		t.Errorf("FUORI: %q", o)
	}
	// bomba: 1 voce da 3 GB di zeri dichiarati piccoli (deflate) con limite basso
	bp := filepath.Join(base, "b.zip")
	f, _ := os.Create(bp)
	zw := zip.NewWriter(f)
	w, _ := zw.CreateHeader(&zip.FileHeader{Name: "zeri.bin", Method: zip.Deflate})
	zero := make([]byte, 1<<20)
	for i := 0; i < 300; i++ {
		w.Write(zero)
	}
	zw.Close()
	f.Close()
	dest3 := filepath.Join(base, "o3")
	os.MkdirAll(dest3, 0o755)
	lim := Limiti{MaxRapporto: 100, SogliaRapporto: 10 << 20, MaxTotale: 50 << 20, MaxVoci: 1000}
	ris, err = Estrai(context.Background(), bp, OpzioniEstrai{Modo: ModoQui, Destinazione: dest3, Limiti: &lim})
	t.Logf("bomba: err=%v file=%d", err, ris.File)
	if err == nil {
		t.Error("bomba estratta senza errore")
	}
	var tot int64
	filepath.WalkDir(dest3, func(p string, d fs.DirEntry, e error) error {
		if e == nil && !d.IsDir() {
			if fi, e2 := d.Info(); e2 == nil {
				tot += fi.Size()
			}
		}
		return nil
	})
	t.Logf("bomba: byte rimasti nella destinazione=%d", tot)
	if tot > 60<<20 {
		t.Errorf("la bomba ha scritto %d byte", tot)
	}
}

// Z10: chiave come NTFS
func TestG4Chiave(t *testing.T) {
	casi := [][3]string{{"K\u212a", "kk", "diversi"}, {"Foto", "foto", "uguali"}, {"straße", "STRASSE", "diversi"}, {"ÉTÉ", "été", "uguali"}, {"ǅ", "ǆ", "uguali"}}
	for _, c := range casi {
		u := chiaveWindows(c[0]) == chiaveWindows(c[1])
		t.Logf("%q vs %q: uguali=%v (atteso %s)", c[0], c[1], u, c[2])
		if (c[2] == "uguali") != u {
			t.Errorf("chiave %q %q", c[0], c[1])
		}
	}
}

func g4tutti(d string) []string {
	var out []string
	filepath.WalkDir(d, func(p string, _ fs.DirEntry, _ error) error { out = append(out, p); return nil })
	return out
}
