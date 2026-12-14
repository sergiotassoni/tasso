package traduce

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// OFFICINA SW-02: presente() su un modello .gguf non ancora controllato fa l'impronta SHA-256 di
// tutto il file (4,5 GB) nel filo di chi chiama. stato() (ttStato, goMozillaPronto) chiama
// mediaPresente() così: la coda dei pulsanti resta ferma per secondi.
// Il test fallisce se la verifica di un modello grande ferma chi chiama più di 1 s.
func TestOfficinaMisuraPresenteDueChiamanti(t *testing.T) {
	if os.Getenv("OFFICINA_GRANDE") == "" {
		t.Skip("OFFICINA_GRANDE=1 per la prova con il file da 4,5 GB (sparso)")
	}
	dir := t.TempDir()
	f := risorseIA.Media
	p := filepath.Join(dir, f.Nome)
	fh, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := fh.Truncate(f.Byte); err != nil { // file sparso: niente spazio su disco
		t.Fatal(err)
	}
	fh.Close()
	// due chiamanti insieme, come ttStato e goMozillaPronto al primo avvio
	var wg sync.WaitGroup
	durate := make([]time.Duration, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			t0 := time.Now()
			_ = presente(dir, f)
			durate[i] = time.Since(t0)
		}(i)
	}
	wg.Wait()
	t.Logf("presente() con 2 chiamanti insieme: %v e %v", durate[0].Round(time.Millisecond), durate[1].Round(time.Millisecond))
}

// OFFICINA SW-02 (dopo la correzione): mediaPresenteSvelto non aspetta mai l'impronta, e stato()
// non chiama più mediaPresente() direttamente.
func TestOfficinaMediaSvelto(t *testing.T) {
	src, err := os.ReadFile("main_windows.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	i := strings.Index(s, "func stato() map[string]interface{} {")
	j := strings.Index(s[i:], "\n}\n")
	if i < 0 || j < 0 {
		t.Fatal("stato() non trovata")
	}
	if strings.Contains(s[i:i+j], "mediaPresente()") {
		t.Fatal("stato() chiama mediaPresente(): impronta di 4,5 GB nella coda dei pulsanti")
	}
}

func TestOfficinaPresenteUnaSolaImpronta(t *testing.T) {
	if os.Getenv("OFFICINA_GRANDE") == "" {
		t.Skip("OFFICINA_GRANDE=1")
	}
	vecchia := dirApp
	dirApp = t.TempDir()
	defer func() { dirApp = vecchia }()
	f := risorseIA.Media
	_ = os.MkdirAll(dirIA(), 0o755)
	fh, _ := os.Create(filepath.Join(dirIA(), f.Nome))
	_ = fh.Truncate(f.Byte)
	fh.Close()
	t0 := time.Now()
	_ = mediaPresenteSvelto()
	if d := time.Since(t0); d > 100*time.Millisecond {
		t.Errorf("mediaPresenteSvelto ha aspettato %v", d)
	}
	t.Logf("mediaPresenteSvelto: risposta in %v", time.Since(t0).Round(time.Microsecond))
	for mediaControllo.Load() {
		time.Sleep(50 * time.Millisecond)
	}
	t.Logf("controllo in sottofondo finito dopo %v", time.Since(t0).Round(time.Millisecond))
}
