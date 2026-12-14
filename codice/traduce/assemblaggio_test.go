package traduce

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// assemblaggio 3.3.2 (Officina SW-05): logs\copie-giochi.txt non cresce senza limite (oltre 256 KB
// diventa .old, come motore.txt).
func TestAssemblaggioCopieGiochiConLimite(t *testing.T) {
	vecchia := dirApp
	dirApp = t.TempDir()
	defer func() { dirApp = vecchia }()
	_ = os.MkdirAll(filepath.Join(dirApp, "logs"), 0o755)
	riga := strings.Repeat("x", 1000)
	for i := 0; i < 600; i++ { // ~600 KB
		scriviLogCopie(riga)
	}
	fi, err := os.Stat(filepath.Join(dirApp, "logs", "copie-giochi.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() > 300<<10 {
		t.Fatalf("copie-giochi.txt è %d byte: cresce senza limite", fi.Size())
	}
	if _, err := os.Stat(filepath.Join(dirApp, "logs", "copie-giochi.txt.old")); err != nil {
		t.Fatal("manca copie-giochi.txt.old: le righe vecchie si perdono invece di girare")
	}
}
