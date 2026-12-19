package main

// G1-N10: SPENTO dalla 3.3.1 (vedi selfupdate.go, commento fin331-19: avviaGuardiaAgg non si chiama): serve solo a
// tenere Tasso.old.exe. Il resto di questo commento descrive come funzionava.
//
// fin331-17 (punto 14): aggiornamento solo-Tasso (Tasso.zip) con ritorno da solo alla versione di prima.
// Il Tasso vecchio, finita la sostituzione, apre il nuovo e una piccola guardia: è il file vecchio
// stesso (Tasso.old.exe --guarda-agg=PID), senza finestra. La guardia aspetta che la pagina del
// Tasso nuovo sia pronta (goPronto scrive logs\aggiornamento-pronto.txt con il suo PID).
//   - pagina pronta: la guardia esce, e il Tasso nuovo cancella Tasso.old.exe (prima lo cancellava
//     appena partito: se poi non si apriva, la versione di prima non c'era più);
//   - il Tasso nuovo si chiude prima di essere pronto: la guardia rimette Tasso.old.exe al posto di
//     Tasso.exe (il nuovo resta come Tasso.rotto.exe, per il tecnico), lo riapre e lo scrive in
//     logs\avvio.txt;
//   - dopo 5 minuti senza risposta (il nuovo è aperto ma lento): la guardia esce senza toccare niente.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/sys/windows"
)

const argGuardaAgg = "--guarda-agg="

// fileProntoAgg: il segno "la pagina del Tasso nuovo è pronta" (contiene il PID).
func fileProntoAgg() string { return filepath.Join(appDir, "logs", "aggiornamento-pronto.txt") }

// percorsiRitorno: dal file della guardia (…\Tasso.old.exe) ricava Tasso.exe e Tasso.rotto.exe.
// ok=false se il nome non è quello di una copia vecchia (la guardia allora non fa niente).
func percorsiRitorno(vecchio string) (cur, rotto string, ok bool) {
	if !strings.HasSuffix(strings.ToLower(vecchio), ".old.exe") {
		return "", "", false
	}
	base := vecchio[:len(vecchio)-len(".old.exe")]
	return base + ".exe", base + ".rotto.exe", true
}

// prontoPer: il segno scritto dal Tasso nuovo è proprio del processo pid.
func prontoPer(contenuto []byte, pid int) bool {
	return strings.TrimSpace(string(contenuto)) == strconv.Itoa(pid)
}

// avviaGuardiaAgg: il Tasso vecchio (che ora si chiama Tasso.old.exe) apre la guardia per il nuovo.
func avviaGuardiaAgg(vecchio string, pidNuovo int) {
	_ = togliFileApp(fileProntoAgg())
	g := exec.Command(vecchio, argGuardaAgg+strconv.Itoa(pidNuovo))
	g.Dir = filepath.Dir(vecchio)
	if err := g.Start(); err != nil {
		scriviAvvio("aggiornamento: guardia non partita: " + err.Error())
		return
	}
	_ = g.Process.Release()
}

// guardaAggSeChiesto: in main, prima di tutto il resto. true = questa copia era la guardia (esce).
func guardaAggSeChiesto() bool {
	if len(os.Args) < 2 || !strings.HasPrefix(os.Args[1], argGuardaAgg) {
		return false
	}
	pid, err := strconv.Atoi(strings.TrimPrefix(os.Args[1], argGuardaAgg))
	if err != nil || pid <= 0 {
		return true
	}
	appDir = filepath.Join(os.Getenv("LOCALAPPDATA"), "Tasso")
	vecchio, err := os.Executable()
	if err != nil {
		return true
	}
	cur, rotto, ok := percorsiRitorno(vecchio)
	if !ok {
		return true
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return true // il nuovo non c'è già più o non lo vedo: non tocco niente
	}
	defer windows.CloseHandle(h)
	scadenza := time.Now().Add(5 * time.Minute)
	for time.Now().Before(scadenza) {
		if b, err := leggiFileApp(fileProntoAgg()); err == nil && prontoPer(b, pid) {
			return true // tutto bene: il nuovo cancella Tasso.old.exe
		}
		ev, _ := windows.WaitForSingleObject(h, 1000)
		if ev != windows.WAIT_OBJECT_0 {
			continue
		}
		// il nuovo si è chiuso: un'ultima occhiata al segno (pronto e chiuso subito dalla persona)
		if b, err := leggiFileApp(fileProntoAgg()); err == nil && prontoPer(b, pid) {
			return true
		}
		ritornaAllaVersioneDiPrima(vecchio, cur, rotto)
		return true
	}
	return true
}

// ritornaAllaVersioneDiPrima: Tasso.exe (il nuovo) → Tasso.rotto.exe, Tasso.old.exe → Tasso.exe, e lo riapre.
func ritornaAllaVersioneDiPrima(vecchio, cur, rotto string) {
	_ = os.Remove(rotto)
	spostato := false
	for i := 0; i < 10 && !spostato; i++ { // il file nuovo può restare in uso per un attimo
		spostato = os.Rename(cur, rotto) == nil
		if !spostato {
			time.Sleep(500 * time.Millisecond)
		}
	}
	if !spostato {
		scriviAvvio("aggiornamento: il Tasso nuovo non si è aperto e non riesco a rimettere quello di prima. Per tornare indietro rinomina Tasso.old.exe in Tasso.exe: " + vecchio)
		return
	}
	if err := os.Rename(vecchio, cur); err != nil {
		_ = os.Rename(rotto, cur) // rimetto almeno il nuovo: mai senza Tasso.exe
		scriviAvvio("aggiornamento: il Tasso nuovo non si è aperto e non riesco a rimettere quello di prima. Per tornare indietro rinomina Tasso.old.exe in Tasso.exe: " + vecchio)
		return
	}
	scriviAvvio("aggiornamento: il Tasso nuovo si è chiuso prima di aprire la finestra: rimesso quello di prima (il nuovo è in " + rotto + ")")
	c := exec.Command(cur)
	c.Dir = filepath.Dir(cur)
	if c.Start() == nil {
		_ = c.Process.Release()
	}
}

// prontoDopoAgg: chiamata da goPronto. Solo nel Tasso aperto da un aggiornamento: scrive il segno
// per la guardia e poi cancella Tasso.old.exe (che la guardia usa finché non legge il segno).
var prontoAggFatto atomic.Bool

func prontoDopoAgg() {
	dopoAgg := false
	for _, a := range os.Args[1:] {
		dopoAgg = dopoAgg || a == "--after-update"
	}
	if !dopoAgg || prontoAggFatto.Swap(true) {
		return
	}
	_ = scriviFileApp(fileProntoAgg(), []byte(strconv.Itoa(os.Getpid())), 0o644)
	go func() {
		defer guard("prontoDopoAgg")
		togliOldExe(30) // la guardia si chiude entro un secondo dal segno
		time.Sleep(10 * time.Second)
		_ = togliFileApp(fileProntoAgg())
	}()
}
