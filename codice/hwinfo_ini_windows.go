//go:build windows

package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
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
// 3.3.3 (C1A-13): se l'HWiNFO è dell'utente (non la copia di Tasso), prima di scrivere si segna i
// valori di prima di quelle chiavi (hwinfo-ini-com-era.json nella cartella di Tasso): "Rimetti tutto
// com'era" e "Togli Tasso" li rimettono (rimettiIniHWiNFOUtente). Se non riesce a segnarli, non scrive.
func preparaIniHWiNFOCon(exe string, chiavi [][2]string) {
	utente := !èCopiaTasso(exe)
	cambiaIniHWiNFO(exe, func(b []byte) ([]byte, bool, bool) {
		nuovo, cambiato, ok := tempcpu.PreparaINI(b, chiavi)
		if !ok || !cambiato {
			return nil, false, ok
		}
		if utente && !ricordaIniHWiNFOUtente(exe, tempcpu.ValoriPrima(string(b), chiavi)) {
			return nil, false, false // com'era non salvato: non cambio niente
		}
		return nuovo, true, true
	})
}

// cambiaIniHWiNFO: legge il file di impostazioni di quell'HWiNFO (HWiNFO64.INI accanto all'exe) con
// tutte le protezioni (cartella aperta una volta, niente collegamenti, un solo collegamento fisico), lo
// passa a cambia e scrive il risultato in modo sicuro (file nuovo, poi al posto del vecchio).
// Vero se il file alla fine è come lo vuole cambia (scritto, o niente da cambiare).
func cambiaIniHWiNFO(exe string, cambia func(b []byte) (nuovo []byte, cambiato, ok bool)) bool {
	dir := filepath.Dir(exe)
	base := strings.TrimSuffix(filepath.Base(exe), filepath.Ext(exe))
	nome := base + ".INI"
	fd, e := os.Lstat(dir)
	if e != nil || èLink(fd) || !fd.IsDir() {
		return false
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		return false
	}
	defer r.Close()
	if fr, err := r.Stat("."); err != nil || !os.SameFile(fd, fr) {
		return false // la cartella è cambiata tra il controllo e l'apertura
	}
	var b []byte
	if fi, e := r.Lstat(nome); e == nil {
		if èLink(fi) || !fi.Mode().IsRegular() || fi.Size() > 1<<20 {
			return false
		}
		f, err := r.Open(nome)
		if err != nil {
			return false
		}
		b, err = leggiIniControllato(f, fi)
		f.Close()
		if err != nil {
			return false
		}
	} else if !os.IsNotExist(e) {
		return false
	}
	nuovo, cambiato, ok := cambia(b)
	if !ok {
		return false
	}
	if !cambiato {
		return true
	}
	tmp := nome + ".tasso"
	_ = r.Remove(tmp)                                                   // un avanzo di prima (un collegamento si toglie lui, non il file a cui punta)
	f, err := r.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) // sempre un file nuovo, mai uno che c'era
	if err != nil {
		return false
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
		return false
	}
	if r.Rename(tmp, nome) != nil {
		_ = r.Remove(tmp)
		return false
	}
	return true
}

var hwIniComEraMu sync.Mutex

func hwIniComEraFile() string { return filepath.Join(appDir, "hwinfo-ini-com-era.json") }

func caricaIniComEra() map[string]map[string]string {
	m, _ := caricaIniComEraOk()
	return m
}

// caricaIniComEraOk (V1, 3.3.3): false se il file c'è ma non si legge (rotto, troppo grande): allora
// non si salva niente sopra, se no il "com'era" vero dell'utente si perderebbe senza avviso.
func caricaIniComEraOk() (map[string]map[string]string, bool) {
	// 3.3.5: se il file è rovinato o manca (corrente saltata mentre si scriveva) vale la copia di prima
	m, err := leggiIniComEra(hwIniComEraFile())
	if err != nil {
		if c, e := leggiIniComEra(hwIniComEraFile() + ".bak"); e == nil {
			return c, true
		}
	}
	return m, err == nil || os.IsNotExist(err)
}

var errIniComEraRotto = errors.New("com'era di HWiNFO rovinato")

func leggiIniComEra(p string) (map[string]map[string]string, error) {
	m := map[string]map[string]string{}
	// 3.3.4: lettura sicura (niente collegamenti, file vero dentro la cartella di Tasso): il file sta in
	// una cartella che ogni programma dell'utente può scrivere e Tasso lo legge da amministratore.
	b, err := leggiFileApp(p)
	if err != nil {
		return m, err
	}
	if len(b) >= 1<<20 || json.Unmarshal(b, &m) != nil || m == nil {
		return map[string]map[string]string{}, errIniComEraRotto
	}
	return m, nil
}

// hwIniRotto: l'ultima volta che si dovevano rimettere, i valori di prima erano rovinati.
var hwIniRotto atomic.Bool

// ricordaIniHWiNFOUtente: segna i valori di prima (solo le chiavi non ancora segnate: conta il primo
// "com'era", quello di prima di Tasso). Vero se sono salvati.
func ricordaIniHWiNFOUtente(exe string, prima map[string]string) bool {
	if appDir == "" {
		return false
	}
	hwIniComEraMu.Lock()
	defer hwIniComEraMu.Unlock()
	m, ok := caricaIniComEraOk()
	if !ok {
		return false // il file di prima non si legge: non lo riscrivo (il chiamante non cambia l'.ini)
	}
	k := strings.ToLower(filepath.Clean(exe))
	if m[k] == nil {
		m[k] = map[string]string{}
	}
	nuove := false
	for c, v := range prima {
		if _, gia := m[k][c]; !gia {
			m[k][c] = v
			nuove = true
		}
	}
	if !nuove {
		return true
	}
	b, err := json.Marshal(m)
	if err != nil {
		return false
	}
	return scriviBoostSicuro(hwIniComEraFile(), b) == nil // file a parte, copia .bak e scambio
}

// rimettiIniHWiNFOUtente (3.3.3, C1A-13): rimette com'erano le impostazioni degli HWiNFO dell'utente che
// Tasso aveva cambiato. Da chiamare in "Rimetti tutto com'era" e in "Togli Tasso". Con HWiNFO aperto
// non tocca niente (alla chiusura HWiNFO riscrive il suo file): resta segnato e si riprova la volta dopo.
// Restituisce quanti file ha rimesso e quanti restano da rimettere.
func rimettiIniHWiNFOUtente() (rimessi, rimasti int) {
	hwIniComEraMu.Lock()
	defer hwIniComEraMu.Unlock()
	m, ok := caricaIniComEraOk()
	for i := 0; i < 5 && !ok; i++ { // 3.3.5: file occupato in quel momento: riprovo
		time.Sleep(200 * time.Millisecond)
		m, ok = caricaIniComEraOk()
	}
	hwIniRotto.Store(false)
	if !ok {
		if _, err := leggiIniComEra(hwIniComEraFile()); errors.Is(err, errIniComEraRotto) {
			hwIniRotto.Store(true)
			_ = rinominaApp(hwIniComEraFile(), hwIniComEraFile()+".rotto")
		}
		return 0, 1 // c'è ma non si legge: qualcosa resta da rimettere, e chi chiama lo dice
	}
	if len(m) == 0 {
		return 0, 0
	}
	// F2-1: "aperto" si guarda per ogni HWiNFO segnato (quel percorso), non uno qualsiasi
	accesi, ignoti := hwinfoPercorsiAccesi()
	for exe, prima := range m {
		// 3.3.4 (sicurezza): il file lo può scrivere qualunque programma dell'utente e qui Tasso scrive da
		// amministratore: una voce che Tasso non avrebbe mai scritto si scarta, le altre si rimettono.
		prima, motivo := iniComEraVoceValida(exe, prima, hwIniDiscoLocale)
		if motivo != "" {
			delete(m, exe)
			sensoriRegistro("com'era di HWiNFO: voce scartata (" + motivo + ")")
			continue
		}
		if !hwinfoSenzaLink(exe) {
			delete(m, exe) // l'HWiNFO non c'è più (o è diventato un collegamento): niente da rimettere, niente da scrivere
			continue
		}
		if ignoti || hwinfoTraAccesi(accesi, exe) {
			rimasti++
			continue
		}
		if cambiaIniHWiNFO(exe, func(b []byte) ([]byte, bool, bool) { return tempcpu.RimettiINI(b, prima) }) || !fileVero(exe) {
			delete(m, exe) // rimesso (o l'HWiNFO non c'è più: niente da rimettere)
			rimessi++
		} else {
			rimasti++
		}
	}
	if len(m) == 0 {
		_ = os.Remove(hwIniComEraFile() + ".bak") // prima la copia: da sola tornerebbe buona
		_ = os.Remove(hwIniComEraFile())
	} else if b, err := json.Marshal(m); err == nil {
		_ = scriviBoostSicuro(hwIniComEraFile(), b)
	}
	return rimessi, rimasti
}

// iniComEraChiavi: le sole chiavi che Tasso scrive in un HWiNFO64.INI (tempcpu.ChiaviPer: quelle di
// base e quelle dell'avvio a icona).
func iniComEraChiavi() map[string]bool {
	out := map[string]bool{}
	for _, copia := range []bool{true, false} {
		for _, kv := range tempcpu.ChiaviPer(copia) {
			out[kv[0]] = true
		}
	}
	return out
}

// hwIniDiscoLocale: la lettera di quel percorso è un disco del PC (fisso o chiavetta), non di rete.
// (variabile: i test la sostituiscono, in Wine le lettere dei dischi non sono quelle di Windows)
var hwIniDiscoLocale = func(exe string) bool {
	vol := filepath.VolumeName(exe)
	if len(vol) != 2 || vol[1] != ':' {
		return false
	}
	r, err := windows.UTF16PtrFromString(vol + `\`)
	if err != nil {
		return false
	}
	t := windows.GetDriveType(r)
	return t == windows.DRIVE_FIXED || t == windows.DRIVE_REMOVABLE
}

// iniComEraVoceValida (3.3.4, sicurezza): una voce di hwinfo-ini-com-era.json si usa solo se è una di
// quelle che Tasso scrive davvero (ricordaIniHWiNFOUtente). motivo "" = va bene; pulita = la voce da usare.
//   - exe: percorso assoluto e già "pulito" su una lettera di disco (mai \\server, mai \\?\), su un disco
//     del PC, con il nome di un HWiNFO (HWiNFO64.exe, HWiNFO32.exe, HWiNFO.exe): il file toccato è solo
//     HWiNFO*.INI accanto;
//   - mai dentro la cartella di Windows; dentro Programmi sì (l'HWiNFO installato dall'utente è lì e
//     Tasso lo segna davvero: sensori_avvio_windows.go), ma chi chiama scrive solo se l'exe c'è davvero,
//     e in Programmi un file lo può mettere solo un amministratore;
//   - chiavi: solo quelle di tempcpu.ChiaviINI / ChiaviINIAuto;
//   - valori: "0" (non c'era) oppure "1"+valore corto, senza a capo né caratteri di controllo
//     (se no dentro l'.INI finirebbero righe e sezioni scelte da fuori).
//
// Una chiave o un valore non valido si salta da solo (pulita tiene le chiavi buone).
func iniComEraVoceValida(exe string, prima map[string]string, discoLocale func(string) bool) (pulita map[string]string, motivo string) {
	if exe == "" || utf8.RuneCountInString(exe) > 260 || !filepath.IsAbs(exe) || filepath.Clean(exe) != exe {
		return nil, "percorso non valido"
	}
	if vol := filepath.VolumeName(exe); len(vol) != 2 || vol[1] != ':' {
		return nil, "percorso senza lettera di disco"
	}
	for _, c := range exe {
		if c < 0x20 || c == 0x7f || strings.ContainsRune(`<>"|?*`, c) {
			return nil, "percorso con caratteri non ammessi"
		}
	}
	if strings.Contains(exe[2:], ":") { // flussi alternativi (file.exe:altro)
		return nil, "percorso con caratteri non ammessi"
	}
	// (controllo finale) un pezzo del percorso che finisce con un punto o uno spazio Windows lo legge
	// senza ("C:\Windows.\x" è C:\Windows\x): il confronto con la cartella di Windows qui sotto non lo vedrebbe
	for _, pezzo := range strings.Split(exe[2:], `\`) {
		if strings.HasSuffix(pezzo, ".") || strings.HasSuffix(pezzo, " ") {
			return nil, "percorso con caratteri non ammessi"
		}
	}
	if !nomiHWiNFO[strings.ToLower(filepath.Base(exe))] {
		return nil, "il nome non è quello di HWiNFO"
	}
	if discoLocale != nil && !discoLocale(exe) {
		return nil, "non è un disco del PC"
	}
	if win, err := windows.GetSystemWindowsDirectory(); err != nil || win == "" || dentroDi(exe, win) {
		return nil, "dentro la cartella di Windows"
	}
	if len(prima) == 0 || len(prima) > 16 {
		return nil, "niente da rimettere"
	}
	ammesse := iniComEraChiavi()
	pulita = map[string]string{}
	for k, v := range prima { // una chiave o un valore strano si salta: le altre chiavi si rimettono
		if !ammesse[k] || (v != "0" && !strings.HasPrefix(v, "1")) || len(v) > 65 {
			continue
		}
		strano := false
		for _, c := range v {
			if c < 0x20 || c == 0x7f || c == 0x85 || c == 0x2028 || c == 0x2029 || c == utf8.RuneError {
				strano = true
			}
		}
		if !strano {
			pulita[k] = v
		}
	}
	if len(pulita) == 0 {
		return nil, "nessuna chiave valida"
	}
	return pulita, ""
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
				// 3.3.3 (G4-10): segnato solo subito prima di chiuderlo davvero (giro 4: non è l'utente che lo chiude)
				hwAuto.SegnaChiusoDaTasso(time.Now())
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

// hwinfoPercorsiAccesi: i percorsi degli HWiNFO accesi adesso. ignoti = c'è un HWiNFO acceso di cui
// Windows non dice il percorso (o l'elenco dei programmi non si legge): nel dubbio "aperto".
func hwinfoPercorsiAccesi() (percorsi []string, ignoti bool) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, true
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		if !nomiHWiNFO[strings.ToLower(windows.UTF16ToString(pe.ExeFile[:]))] {
			continue
		}
		if q := processPath(pe.ProcessID); q != "" {
			percorsi = append(percorsi, q)
		} else {
			ignoti = true
		}
	}
	return percorsi, ignoti
}

// hwinfoTraAccesi: l'HWiNFO exe è tra quelli accesi.
func hwinfoTraAccesi(accesi []string, exe string) bool {
	for _, q := range accesi {
		if tempcpu.StessoFile(q, exe) {
			return true
		}
	}
	return false
}

// Unione dei lotti F e L: "Togli Tasso" rimette le impostazioni degli HWiNFO dell'utente prima di cancellare.
// F2-1: prima chiude gli HWiNFO segnati ancora aperti (se no il file non si tocca e, cancellata la
// cartella di Tasso, "com'era" sarebbe perso per sempre). Chiusi di forza: HWiNFO non riscrive il file.
func init() {
	rimettiIniPrimaDiTogli = func() {
		hwIniComEraMu.Lock()
		m := caricaIniComEra()
		hwIniComEraMu.Unlock()
		if len(m) == 0 {
			return
		}
		_ = chiudiHWiNFOSe(func(q string) bool {
			for exe := range m {
				if tempcpu.StessoFile(q, exe) {
					return true
				}
			}
			return false
		})
		_, _ = rimettiIniHWiNFOUtente()
	}
}

// Unione dei lotti B e F (C1A-13): "Rimetti tutto com'era" rimette anche le impostazioni di HWiNFO.
func init() { rimettiIniHWiNFOHook = rimettiIniHWiNFOUtente }
