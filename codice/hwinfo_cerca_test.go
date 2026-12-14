package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fileProva(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// 3.3.2: HWiNFO64.exe sul Desktop (chiuso, percorso non ricordato) si trova; la ricerca resta
// piccola: solo i nomi giusti, primo livello e sottocartelle "...hwinfo...", niente collegamenti.
func TestHwinfoCercaIn(t *testing.T) {
	r := t.TempDir()
	desk, down, doc := filepath.Join(r, "Desktop"), filepath.Join(r, "Downloads"), filepath.Join(r, "Documents")
	for _, d := range []string{desk, down, doc} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cartelle := []string{desk, down, doc}
	if p := hwinfoCercaIn(cartelle, hwinfoSenzaLink); p != "" {
		t.Fatalf("niente HWiNFO, trovato %q", p)
	}
	// nomi sbagliati e posti troppo in fondo: no
	fileProva(t, filepath.Join(desk, "HWiNFO64.lnk"))
	fileProva(t, filepath.Join(desk, "hwinfo_setup.exe"))
	fileProva(t, filepath.Join(desk, "Giochi", "HWiNFO64.exe"))           // sottocartella senza "hwinfo"
	fileProva(t, filepath.Join(down, "HWiNFO", "dentro", "HWiNFO64.exe")) // due livelli
	if p := hwinfoCercaIn(cartelle, hwinfoSenzaLink); p != "" {
		t.Fatalf("trovato dove non deve cercare: %q", p)
	}
	// sottocartella di primo livello con "hwinfo" nel nome
	fileProva(t, filepath.Join(down, "HWiNFO_Portable", "HWiNFO32.exe"))
	if p := hwinfoCercaIn(cartelle, hwinfoSenzaLink); !strings.HasSuffix(p, filepath.Join("HWiNFO_Portable", "HWiNFO32.exe")) {
		t.Fatalf("sottocartella hwinfo: %q", p)
	}
	// la cartella dello zip portatile (hwi_812)
	fileProva(t, filepath.Join(doc, "hwi_812", "HWiNFO64.exe"))
	// sul Desktop, primo livello: viene prima (Desktop è la prima cartella)
	fileProva(t, filepath.Join(desk, "HWiNFO64.exe"))
	if p := hwinfoCercaIn(cartelle, hwinfoSenzaLink); p != filepath.Join(desk, "HWiNFO64.exe") {
		t.Fatalf("Desktop: %q", p)
	}
	// cartelle vuote, relative o che non ci sono: ignorate
	if p := hwinfoCercaIn([]string{"", "relativa", filepath.Join(r, "nonc'è"), doc}, hwinfoSenzaLink); p != filepath.Join(doc, "hwi_812", "HWiNFO64.exe") {
		t.Fatalf("hwi_: %q", p)
	}
}

func TestHwinfoCercaNoCollegamenti(t *testing.T) {
	r := t.TempDir()
	vero := filepath.Join(r, "altrove")
	fileProva(t, filepath.Join(vero, "HWiNFO64.exe"))
	desk := filepath.Join(r, "Desktop")
	if err := os.MkdirAll(desk, 0o755); err != nil {
		t.Fatal(err)
	}
	// file collegamento, sottocartella collegamento, cartella collegamento: mai
	if err := os.Symlink(filepath.Join(vero, "HWiNFO64.exe"), filepath.Join(desk, "HWiNFO64.exe")); err != nil {
		t.Skip("collegamenti simbolici non permessi qui:", err)
	}
	if err := os.Symlink(vero, filepath.Join(desk, "HWiNFO")); err != nil {
		t.Fatal(err)
	}
	collegata := filepath.Join(r, "DesktopLink")
	if err := os.Symlink(vero, collegata); err != nil {
		t.Fatal(err)
	}
	if p := hwinfoCercaIn([]string{desk, collegata}, hwinfoSenzaLink); p != "" {
		t.Fatalf("seguito un collegamento: %q", p)
	}
}
