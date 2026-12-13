//go:build windows

package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"tasso/tempcpu"
)

// 3.3.2 (Sergio 9/12: "quando ci clicco sopra deve darmi le temperature, al 100%").
// Al tocco su "Temp. CPU", se HWiNFO non dà la temperatura, Tasso lo sistema da solo:
//   - prima di aprirlo mette nel suo file di impostazioni (HWiNFO64.INI, accanto all'exe) le
//     opzioni che servono: "Solo sensori" (si apre subito la finestra Sensori), "Shared Memory
//     Support" (la memoria da cui Tasso legge) e niente finestra iniziale con "Avvia"/"Run".
//     Tutte le altre impostazioni di HWiNFO restano com'erano;
//   - se HWiNFO è già aperto ma non dà niente (memoria spenta, scaduta dopo 12 ore nella versione
//     gratuita, o finestra Sensori chiusa), lo chiude e lo riapre così: in pochi secondi arriva la temperatura.
// Solo con il tocco dell'utente, mai da solo. Si apre l'HWiNFO installato nei posti sicuri (programmiSensori);
// si riapre l'HWiNFO già acceso dall'utente, anche portatile, dallo stesso percorso (hwinfoDaRiaprire).

// hwinfoIniChiavi: le opzioni di HWiNFO che servono a Tasso, nella sezione [Settings].
// 3.3.2: anche ShowWelcomeAndProgress=0 (niente finestra iniziale con "Avvia"/"Run"): vedi tempcpu.ChiaviINI.
var hwinfoIniChiavi = tempcpu.ChiaviINI

// preparaIniHWiNFO: mette le opzioni nel file di impostazioni di quell'HWiNFO (con HWiNFO chiuso,
// se no alla chiusura lo riscrive lui). Se il file non si può scrivere non fa niente.
//
// Collaudo 3.3.2 (B-09, B-10): la cartella può essere dell'utente (copia portatile) e Tasso gira da
// amministratore, quindi:
//   - la cartella si apre una volta (os.Root, una maniglia): se dopo il controllo qualcuno la cambia
//     in una giunzione, Tasso lavora ancora nella cartella vera e non segue collegamenti che escono;
//   - il file si legge dalla stessa maniglia controllata (file vero, non un collegamento) e si
//     rifiuta se ha più di un collegamento fisico (hard link verso un altro file del PC);
//   - si scrive un file nuovo accanto (mai uno che c'era), scritto fino in fondo, poi messo al posto
//     del vecchio: o il nuovo intero o il vecchio, mai mezzo;
//   - con il BOM UTF-8 il BOM resta; un file UTF-16 non si tocca (tempcpu.PreparaINI).
func preparaIniHWiNFO(exe string) { preparaIniHWiNFOCon(exe, hwinfoIniChiavi) }

// preparaIniHWiNFOCon: come preparaIniHWiNFO, con le chiavi date (giro 4: l'avvio automatico usa
// tempcpu.ChiaviINIAuto, che parte a icona vicino all'orologio).
func preparaIniHWiNFOCon(exe string, chiavi [][2]string) {
	dir := filepath.Dir(exe)
	base := strings.TrimSuffix(filepath.Base(exe), filepath.Ext(exe))
	nome := base + ".INI"
	fd, e := os.Lstat(dir)
	if e != nil || èLink(fd) || !fd.IsDir() {
		return
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		return
	}
	defer r.Close()
	if fr, err := r.Stat("."); err != nil || !os.SameFile(fd, fr) {
		return // la cartella è cambiata tra il controllo e l'apertura
	}
	var b []byte
	if fi, e := r.Lstat(nome); e == nil {
		if èLink(fi) || !fi.Mode().IsRegular() || fi.Size() > 1<<20 {
			return
		}
		f, err := r.Open(nome)
		if err != nil {
			return
		}
		b, err = leggiIniControllato(f, fi)
		f.Close()
		if err != nil {
			return
		}
	} else if !os.IsNotExist(e) {
		return
	}
	nuovo, cambiato, ok := tempcpu.PreparaINI(b, chiavi)
	if !ok || !cambiato {
		return
	}
	tmp := nome + ".tasso"
	_ = r.Remove(tmp)                                                   // un avanzo di prima (un collegamento si toglie lui, non il file a cui punta)
	f, err := r.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) // sempre un file nuovo, mai uno che c'era
	if err != nil {
		return
	}
	_, err = f.Write(nuovo)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		_ = r.Remove(tmp)
		return
	}
	if r.Rename(tmp, nome) != nil {
		_ = r.Remove(tmp)
	}
}

// leggiIniControllato: legge il file aperto solo se è quello controllato (stesso file) e ha un solo
// collegamento fisico (B-09: un hard link farebbe leggere a Tasso un altro file del PC).
func leggiIniControllato(f *os.File, fi os.FileInfo) ([]byte, error) {
	fi2, err := f.Stat()
	if err != nil || !os.SameFile(fi, fi2) {
		return nil, errPercorsoLink
	}
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &info); err != nil || info.NumberOfLinks != 1 {
		return nil, errPercorsoLink
	}
	b, err := io.ReadAll(io.LimitReader(f, 1<<20+1))
	if err != nil || len(b) > 1<<20 {
		return nil, errPercorsoLink
	}
	return b, nil
}

// chiudiHWiNFOPercorso (giro 5, ⚪-4): chiude solo l'HWiNFO che gira da quel percorso (quello che Tasso
// vuole riaprire o sostituire) e aspetta che sia chiuso davvero (al massimo 5 s). Prima chiudeva tutti
// gli HWiNFO aperti, anche uno dell'utente da un'altra cartella.
func chiudiHWiNFOPercorso(p string) bool {
	if p == "" {
		return false
	}
	return chiudiHWiNFOSe(func(q string) bool { return tempcpu.StessoFile(q, p) })
}

// chiudiHWiNFOSe: chiude gli HWiNFO accesi il cui percorso va bene a scegli (un HWiNFO di cui non si
// legge il percorso non si chiude). Vero se alla fine nessuno di quelli scelti è ancora acceso.
func chiudiHWiNFOSe(scegli func(percorso string) bool) bool {
	hwAuto.SegnaChiusoDaTasso(time.Now()) // giro 4: non è l'utente che lo chiude (hwinfo_auto_windows.go)
	ancora := func(chiudi bool) bool {
		snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
		if err != nil {
			return true
		}
		defer windows.CloseHandle(snap)
		trovato := false
		var pe windows.ProcessEntry32
		pe.Size = uint32(unsafe.Sizeof(pe))
		for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
			if !nomiHWiNFO[strings.ToLower(windows.UTF16ToString(pe.ExeFile[:]))] {
				continue
			}
			q := processPath(pe.ProcessID)
			if q == "" || !scegli(q) {
				continue
			}
			trovato = true
			if !chiudi {
				continue
			}
			if h, e := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, pe.ProcessID); e == nil {
				windows.TerminateProcess(h, 0)
				windows.WaitForSingleObject(h, 3000)
				windows.CloseHandle(h)
			}
		}
		return trovato
	}
	if !ancora(true) {
		return true
	}
	for i := 0; i < 10; i++ {
		if !ancora(false) {
			return true
		}
		time.Sleep(500 * time.Millisecond)
	}
	return false
}
