package main

// 3.3.3 (caccia A-Z, AZ1 e AZ7): prove delle correzioni del gruppo G2 (girano su Windows).

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// AZ1 🔴1: il file di prova del disco non deve mai seguire un collegamento messo al suo posto.
func TestAZ1DiscoProvaNonSegueCollegamento(t *testing.T) {
	app, fuori := preparaApp(t)
	prova := filepath.Join(app, "voto-disco.tmp")
	link(t, fuori, prova)
	_, _, ok := diskScoreMB()
	restaOriginale(t, fuori)
	if _, err := os.Lstat(prova); ok && err == nil {
		t.Fatal("voto-disco.tmp è rimasto nella cartella dati")
	}
}

// AZ1 🔴1: appDir trasformata in giunzione verso un'altra cartella: niente prova, niente file là.
func TestAZ1DiscoProvaAppDirGiunzione(t *testing.T) {
	radice := t.TempDir()
	altrove := filepath.Join(radice, "altrove")
	if err := os.MkdirAll(altrove, 0o755); err != nil {
		t.Fatal(err)
	}
	vecchio := appDir
	appDir = filepath.Join(radice, "Tasso")
	t.Cleanup(func() { appDir = vecchio })
	if out, err := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"), "/c", "mklink", "/J", appDir, altrove).CombinedOutput(); err != nil {
		t.Skip("giunzione non creata:", err, string(out))
	}
	if _, _, ok := diskScoreMB(); ok {
		t.Fatal("con appDir giunzione la prova del disco non deve partire")
	}
	if voci, _ := os.ReadDir(altrove); len(voci) != 0 {
		t.Fatalf("file scritti fuori dalla cartella dati: %v", voci)
	}
}

// AZ1 🔴1: una prova normale non lascia file (DELETE_ON_CLOSE) e non usa più os.Remove.
func TestAZ1DiscoProvaNonLasciaFile(t *testing.T) {
	app, _ := preparaApp(t)
	_, _, _ = diskScoreMB()
	if _, err := os.Lstat(filepath.Join(app, "voto-disco.tmp")); err == nil {
		t.Fatal("voto-disco.tmp è rimasto")
	}
	f := g5funzione(t, g5leggi(t, "bench.go"), "diskScoreMB")
	for _, x := range []string{"os.Remove(", "windows.CREATE_ALWAYS", "windows.OPEN_EXISTING"} {
		if strings.Contains(f, x) {
			t.Errorf("diskScoreMB usa ancora %s", x)
		}
	}
	for _, x := range []string{"controllaPercorsoApp(", "togliFileApp(", "CREATE_NEW", "FILE_FLAG_OPEN_REPARSE_POINT", "FILE_FLAG_DELETE_ON_CLOSE", "percorsoFinale(h)"} {
		if !strings.Contains(f, x) {
			t.Errorf("diskScoreMB: manca %s", x)
		}
	}
}

// AZ1 🟡3: le righe "Misuro…" solo per il Voto al PC, non per la misura prima/dopo la pulizia.
func TestAZ1BenchProgressSoloSenzaEtichetta(t *testing.T) {
	f := g5funzione(t, g5leggi(t, "bench.go"), "runBenchPassi")
	if strings.Count(f, `emit("onBenchProgress"`) != 1 || !strings.Contains(f, `if label == "" {`) {
		t.Error("runBenchPassi: onBenchProgress deve passare da progresso (solo con label vuota)")
	}
}

// AZ1 🟠2: raffreddamento e riepilogo anche con HWiNFO; niente zona termica nel voto.
func TestAZ1TempConHWiNFO(t *testing.T) {
	f := g5funzione(t, g5leggi(t, "bench_gpu.go"), "tempSottoCarico")
	if !strings.Contains(f, "leggiHWiNFO()") || !strings.Contains(f, "tempcpu.FonteLHM || src == tempcpu.FonteOHM") {
		t.Error("tempSottoCarico: HWiNFO e solo fonti L/O")
	}
	if !strings.Contains(g5funzione(t, g5leggi(t, "fpscheck.go"), "readTemps"), "leggiHWiNFO()") {
		t.Error("readTemps: HWiNFO")
	}
}

// AZ7 🟡3: mailto con "&", "+" e spazi.
func TestAZ7MailtoCodifica(t *testing.T) {
	// 3.3.4: la codifica è passata da feedbackMailOpen a mailtoFeedback (G3-8, limite di 1.800 caratteri):
	// il controllo sul testo la segue, e in più si prova l'indirizzo vero.
	src := g5leggi(t, "feedback.go")
	f := g5funzione(t, src, "mailtoFeedback")
	if strings.Contains(src, "url.PathEscape(") || !strings.Contains(f, `strings.ReplaceAll(url.QueryEscape(x), "+", "%20")`) {
		t.Error("mailtoFeedback: QueryEscape con %20")
	}
	if !strings.Contains(g5funzione(t, src, "feedbackMailOpen"), "mailtoFeedback(kind, text, pc)") {
		t.Error("feedbackMailOpen deve aprire l'indirizzo fatto da mailtoFeedback")
	}
	u := mailtoFeedback("idea", "Tom & Jerry 1+1=2 ok", "")
	_, corpo, ok := strings.Cut(u, "&body=")
	if !ok || !strings.Contains(corpo, "Tom%20%26%20Jerry%201%2B1%3D2%20ok") || strings.ContainsAny(corpo, "&+ ") {
		t.Errorf("mailto non codificato bene: %s", u)
	}
}

// AZ7 🟡2: togliere l'avvio con Windows che non riesce non diventa "ok".
func TestAZ7AutostartErrore(t *testing.T) {
	f := g5funzione(t, g5leggi(t, "settings.go"), "setAutostart")
	if !strings.Contains(f, "!togliAttivita(taskAvvio())") || !strings.Contains(f, "rimettiInMemoria(") || !strings.Contains(f, "togliAttivitaVecchieMie(false)") {
		t.Error("setAutostart: errore, rimettiInMemoria e attività vecchia")
	}
}
