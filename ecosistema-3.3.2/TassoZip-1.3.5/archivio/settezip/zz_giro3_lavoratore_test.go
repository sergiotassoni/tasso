package settezip

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Giro 3, Z3: una panic nel lavoratore in parallelo FUORI dal compressore (dopo aver creato il
// file temporaneo) diventa ErrInterno, non chiude il programma, e non lascia file temporanei.
func TestGiro3PanicoFuoriDalCompressore(t *testing.T) {
	provaLavoratore = func() { panic("guasto fuori") }
	defer func() { provaLavoratore = nil }()
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, "prova.7z"))
	if err != nil {
		t.Fatal(err)
	}
	var voci []Voce
	for i, n := range []string{"a.txt", "b.txt"} {
		d := generaTesto(2<<20, int64(i+1))
		voci = append(voci, Voce{Nome: n, Dim: int64(len(d)), Quando: time.Now(),
			Apri: func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(d)), nil }})
	}
	_, err = Scrivi(context.Background(), f, voci, Opzioni{Livello: Veloce, Thread: 4, Segmento: 1 << 20, DirTemp: dir})
	f.Close()
	if !errors.Is(err, ErrInterno) || !strings.Contains(err.Error(), "guasto fuori") {
		t.Fatalf("errore %v, atteso ErrInterno", err)
	}
	if l, _ := os.ReadDir(dir); len(l) != 1 {
		t.Fatalf("file temporanei rimasti: %d voci", len(l))
	}
}
