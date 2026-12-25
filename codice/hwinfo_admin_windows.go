//go:build amd64

package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"tasso/tempcpu"
)

// Giro 4 bis (3.3.2, Sergio: "niente richiesta di Windows a ogni avvio automatico").
// HWiNFO64 chiede i permessi da amministratore: aperto come un doppio clic (openUser) Windows mostra
// la sua finestra (UAC) ogni volta. Tasso è già amministratore e lo può aprire lui, senza finestra,
// solo in modo sicuro (tempcpu.ComeAvviare):
//  1. HWiNFO dentro la cartella Programmi vera (chiesta a Windows), con il file, la sua cartella e
//     tutte quelle sopra fino a Programmi compresa protette (controllaPermessi: proprietario
//     Amministratori/SYSTEM/TrustedInstaller, nessun altro può scrivere, cancellare, rinominare o
//     cambiare i permessi), Tasso amministratore e firma di HWiNFO valida controllata subito prima,
//     con il file bloccato (solo lettura per tutti) fino a dopo l'avvio → ShellExecuteEx da Tasso
//     amministratore, niente UAC (giro 12, G12-01: NON CreateProcess: HWiNFO64 ha uiAccess="true" e
//     CreateProcess risponde sempre errore 740; serve il servizio AppInfo di Windows);
//  2. HWiNFO solo nelle cartelle dell'utente (portatile sul Desktop): pulsante una tantum
//     "Sistema HWiNFO" nelle Impostazioni. Tasso, dopo la conferma, copia HWiNFO64.exe in
//     Programmi\Tasso\strumenti\HWiNFO (cartella con permessi propri: Amministratori e SYSTEM
//     scrivono, Users solo lettura), controlla la firma e i permessi della COPIA e da lì lo apre come
//     al punto 1. L'originale resta dov'è. "strumenti" si toglie con "Togli Tasso dal PC";
//  3. in tutti gli altri casi openUser come prima: mai con i permessi di Tasso un file in una
//     cartella che l'utente può cambiare.
// Non si copiano l'INI dell'utente (potrebbe far scrivere a HWiNFO, da amministratore, i registri dove
// vuole un altro programma) né file .SYS (HWiNFO ha il suo driver dentro l'exe firmato e lo prepara da
// solo): accanto alla copia Tasso scrive un INI nuovo con le sue chiavi.

// hwAutoFermo: "Togli Tasso dal PC" è partito: l'avvio automatico non riapre più HWiNFO.
var hwAutoFermo atomic.Bool

// basiProgrammi: le cartelle Programmi vere (chieste a Windows).
func basiProgrammi() []string {
	var out []string
	for _, b := range []string{programFilesDir(), cartellaNota(windows.FOLDERID_ProgramFilesX86)} {
		if b != "" {
			out = append(out, b)
		}
	}
	return out
}

// protettoAdmin: p esiste, non è un collegamento e lo possono cambiare solo gli amministratori.
func protettoAdmin(p string) bool {
	fi, err := os.Lstat(p)
	if err != nil || èLink(fi) {
		return false
	}
	return controllaPermessi(p) == "" // apri_admin.go
}

// comeAvviareHwinfo: tempcpu.AvvioDiretto o tempcpu.AvvioUtente per quell'exe, adesso.
func comeAvviareHwinfo(p string) string {
	return tempcpu.ComeAvviare(p, basiProgrammi(), elevato(), protettoAdmin)
}

// avviaHwinfoMeglio: apre HWiNFO senza la finestra di Windows se si può in modo sicuro (punto 1),
// se no come un doppio clic dell'utente (openUser). modo dice com'è stato aperto. La logica (ordine dei
// passi, righe del registro) è in tempcpu.AvviaHwinfo, provata dai test.
func avviaHwinfoMeglio(p string) (ok bool, modo string) {
	var chiesto time.Time // subito prima dell'avvio diretto
	return tempcpu.AvviaHwinfo(tempcpu.PassiAvvio{
		Come:  comeAvviareHwinfo(p),
		Nome:  percorsoORegistro(p),
		Firma: func() (func(), error) { return hwinfoFirmato(p) }, // file bloccato in sola lettura fino all'avvio
		Diretto: func() (tempcpu.Processo, error) {
			chiesto = time.Now()
			return avviaDirettoHwinfo(p)
		},
		Utente: func() bool { return apriHwinfoComeUtente(p) }, // openUser; ricorda e riconosce il processo
		Segna: func(proc tempcpu.Processo, diretto bool) {
			if !diretto {
				return // già fatto da apriHwinfoComeUtente
			}
			if proc.PID == 0 { // Windows non ha dato il processo: si riconosce appena c'è
				segnaHwinfoAperto(p, chiesto, tempcpu.Processo{})
				go riconosciHwinfoAperto()
				return
			}
			segnaHwinfoAperto(p, chiesto, proc) // G6-02: il processo (PID + ora di avvio + percorso)
		},
		Registro: sensoriRegistro,
	})
}

// apriHwinfoComeUtente: openUser (come un doppio clic) e, se parte, Tasso ricorda di averlo avviato lui:
// il processo si riconosce appena c'è (G6-02: il primo HWiNFO da quel percorso partito dopo adesso).
func apriHwinfoComeUtente(p string) bool {
	chiesto := time.Now()
	if !openUser(p, "") {
		return false
	}
	segnaHwinfoAperto(p, chiesto, tempcpu.Processo{})
	go riconosciHwinfoAperto()
	return true
}

// Giro 12 (G12-01): ShellExecuteEx (shell32), che x/sys v0.30 non ha.
var procShellExecuteExW = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

// shellExecuteInfo: SHELLEXECUTEINFOW (112 byte a 64 bit, allineamento naturale come in C).
type shellExecuteInfo struct {
	cbSize       uint32
	fMask        uint32
	hwnd         windows.Handle
	lpVerb       *uint16
	lpFile       *uint16
	lpParameters *uint16
	lpDirectory  *uint16
	nShow        int32
	hInstApp     windows.Handle
	lpIDList     uintptr
	lpClass      *uint16
	hkeyClass    windows.Handle
	dwHotKey     uint32
	hIconMonitor windows.Handle
	hProcess     windows.Handle
}

const (
	seeMaskNoCloseProcess = 0x00000040
	seeMaskNoAsync        = 0x00000100
	seeMaskFlagNoUI       = 0x00000400
	swShowMinNoActive     = 7
)

// avviaDirettoHwinfo (giro 12, G12-01): ShellExecuteEx, verbo "open", dal processo di Tasso già
// amministratore (solo da avviaHwinfoMeglio, dopo tutti i controlli: catena protetta e firma con il file
// bloccato). HWiNFO64 ha requireAdministrator e uiAccess="true": CreateProcess risponde sempre errore 740;
// ShellExecuteEx passa dal servizio AppInfo, che con un chiamante amministratore non mostra "Consenti?".
// Cartella di lavoro = quella protetta di HWiNFO, finestra a icona senza rubare lo schermo. Torna il
// processo avviato (PID da GetProcessId e ora di avvio, G6-02) o l'errore col suo numero.
func avviaDirettoHwinfo(p string) (tempcpu.Processo, error) {
	var nessuno tempcpu.Processo
	if strings.ContainsAny(p, "\"\r\n") {
		return nessuno, &tempcpu.ErrAvvio{Err: errors.New("percorso non valido")}
	}
	verbo, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return nessuno, &tempcpu.ErrAvvio{Err: err}
	}
	file, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return nessuno, &tempcpu.ErrAvvio{Err: err}
	}
	dir, err := windows.UTF16PtrFromString(filepath.Dir(p))
	if err != nil {
		return nessuno, &tempcpu.ErrAvvio{Err: err}
	}
	if err := procShellExecuteExW.Find(); err != nil {
		return nessuno, &tempcpu.ErrAvvio{Err: err}
	}
	// ShellExecuteEx vuole COM inizializzato sul thread che lo chiama (documentazione Microsoft)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE); err == nil || err == windows.Errno(1) { // S_OK o S_FALSE
		defer windows.CoUninitialize()
	}
	sei := shellExecuteInfo{
		fMask:       seeMaskNoCloseProcess | seeMaskNoAsync | seeMaskFlagNoUI,
		lpVerb:      verbo,
		lpFile:      file,
		lpDirectory: dir,
		nShow:       swShowMinNoActive,
	}
	sei.cbSize = uint32(unsafe.Sizeof(sei))
	r, _, e := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei)))
	if r == 0 {
		num := uint32(0)
		var en windows.Errno
		if errors.As(e, &en) {
			num = uint32(en)
		}
		if num == 0 && sei.hInstApp <= 32 { // SE_ERR_*: il numero vecchio di ShellExecute
			num = uint32(sei.hInstApp)
		}
		if sei.hProcess != 0 {
			windows.CloseHandle(sei.hProcess)
		}
		if num == 0 {
			e = errors.New("ShellExecuteEx non riuscito senza un numero d'errore")
		}
		return nessuno, &tempcpu.ErrAvvio{Num: num, Err: e}
	}
	proc := tempcpu.Processo{Percorso: p}
	if sei.hProcess != 0 {
		if pid, err := windows.GetProcessId(sei.hProcess); err == nil {
			proc.PID = pid
			proc.Creato = oraAvvioProcesso(sei.hProcess)
		}
		windows.CloseHandle(sei.hProcess)
	}
	return proc, nil
}

// oraAvvioProcesso: l'ora di avvio del processo (GetProcessTimes), zero se non si legge.
func oraAvvioProcesso(h windows.Handle) time.Time {
	var c, e, k, u windows.Filetime
	if windows.GetProcessTimes(h, &c, &e, &k, &u) != nil || c.Nanoseconds() <= 0 {
		return time.Time{}
	}
	return time.Unix(0, c.Nanoseconds())
}

// cartellaHwinfoTasso: Programmi\Tasso\strumenti\HWiNFO (la cartella di Tasso chiesta a Windows).
func cartellaHwinfoTasso() string {
	b := cartellaTasso()
	if b == "" {
		return ""
	}
	return filepath.Join(b, "strumenti", "HWiNFO")
}

// hwinfoTassoExe: l'HWiNFO sistemato da Tasso ("" se la cartella di Tasso non si sa).
func hwinfoTassoExe() string {
	if d := cartellaHwinfoTasso(); d != "" {
		return filepath.Join(d, "HWiNFO64.exe")
	}
	return ""
}

// hwinfoSistemato: c'è un HWiNFO che Tasso può aprire senza la finestra di Windows (installato in
// Programmi o sistemato da Tasso). Senza firma: per la riga delle Impostazioni.
func hwinfoSistemato() bool {
	for _, p := range programmiSensori() {
		if hwinfoDaRiaprire(p, fileVero) != "" && comeAvviareHwinfo(p) == tempcpu.AvvioDiretto {
			return true
		}
	}
	return false
}

// hwinfoDaSistemare: l'HWiNFO64.exe dell'utente (ricordato o nelle sue cartelle) da copiare, "" se
// non c'è. Solo la versione a 64 bit (Tasso è a 64 bit) e mai uno già in un posto protetto.
func hwinfoDaSistemare() string {
	for _, p := range []string{hwinfoRicordato(), hwinfoCercaIn(cartelleUtenteHwinfo(), hwinfoSenzaLink)} {
		if p != "" && strings.EqualFold(filepath.Base(p), "HWiNFO64.exe") && comeAvviareHwinfo(p) != tempcpu.AvvioDiretto {
			return p
		}
	}
	return ""
}

// sdHwinfoTasso: proprietario Amministratori; Amministratori e SYSTEM tutto, Users solo lettura ed
// esecuzione; permessi propri (non presi dalla cartella sopra), che passano ai file dentro.
const sdHwinfoTasso = "O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1200a9;;;BU)"

var errHwinfoCartella = errors.New("cartella di HWiNFO non protetta")

// preparaCartellaHwinfo: crea (se manca) la cartella protetta e le dà i permessi giusti. La cartella
// di Tasso e quelle sopra fino a Programmi devono essere già protette (controllate prima di creare).
func preparaCartellaHwinfo(dir string) error {
	strumenti := filepath.Dir(dir)
	catena := tempcpu.CatenaDaControllare(filepath.Join(dir, "HWiNFO64.exe"), basiProgrammi())
	if len(catena) < 4 { // exe, HWiNFO, strumenti, ... fino a Programmi
		return errHwinfoCartella
	}
	for _, p := range catena[3:] { // dalla cartella di Tasso a Programmi: devono esserci e essere protette
		if !protettoAdmin(p) {
			return errHwinfoCartella
		}
	}
	// giro 5 (⚪-5): se "strumenti" c'è già, i suoi permessi si controllano PRIMA di creare o cambiare
	// qualcosa dentro (prima solo dopo); se c'è già la cartella di HWiNFO, non deve essere un collegamento.
	if fi, err := os.Lstat(strumenti); err == nil {
		if èLink(fi) || !fi.IsDir() || !protettoAdmin(strumenti) {
			return errHwinfoCartella
		}
	} else if !os.IsNotExist(err) {
		return errHwinfoCartella
	}
	if fi, err := os.Lstat(dir); err == nil && (èLink(fi) || !fi.IsDir()) {
		return errHwinfoCartella
	}
	sd, err := windows.SecurityDescriptorFromString(sdHwinfoTasso)
	if err != nil {
		return err
	}
	for _, d := range []string{strumenti, dir} {
		if err := os.Mkdir(d, 0o755); err != nil && !os.IsExist(err) {
			return err
		}
		fi, err := os.Lstat(d)
		if err != nil || èLink(fi) || !fi.IsDir() {
			return errHwinfoCartella
		}
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	if err := windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		owner, nil, dacl, nil); err != nil {
		return err
	}
	for _, p := range []string{dir, strumenti} {
		if !protettoAdmin(p) {
			return errHwinfoCartella
		}
	}
	return nil
}

const hwinfoCopiaMax = 256 << 20 // HWiNFO64.exe è di pochi MB: un file enorme non si copia

// hwinfoCopiaNuova: il nome della copia nuova, accanto a HWiNFO64.exe, finché non è controllata. Non
// si apre mai da qui (il nome non è quello di HWiNFO).
const hwinfoCopiaNuova = "HWiNFO64.exe.tasso"

// copiaExeHwinfo: HWiNFO64.exe in dir come file NUOVO accanto (hwinfoCopiaNuova, mai uno che c'era),
// scritto fino in fondo; proprietario Amministratori. Giro 5 (G5-05): non va ancora al posto di
// HWiNFO64.exe: ci va solo dopo i controlli della firma e dei permessi (mettiCopiaHwinfo).
func copiaExeHwinfo(src, dir string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || fi.Size() <= 0 || fi.Size() > hwinfoCopiaMax {
		return errors.New("file non valido")
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer r.Close()
	_ = r.Remove(hwinfoCopiaNuova) // un avanzo di prima
	w, err := r.OpenFile(hwinfoCopiaNuova, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
	if err != nil {
		return err
	}
	n, err := io.Copy(w, io.LimitReader(f, hwinfoCopiaMax+1))
	if err == nil && n != fi.Size() {
		err = errors.New("copia incompleta")
	}
	if err == nil {
		err = w.Sync()
	}
	if e := w.Close(); err == nil {
		err = e
	}
	if err != nil {
		_ = r.Remove(hwinfoCopiaNuova)
		return err
	}
	ba, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(filepath.Join(dir, hwinfoCopiaNuova), windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION, ba, nil, nil, nil)
}

// mettiCopiaHwinfo: la copia nuova (controllata) al posto di HWiNFO64.exe; quella di prima, se c'era,
// è sostituita solo adesso. Fallisce se HWiNFO gira dalla copia di prima (Windows non lo permette).
func mettiCopiaHwinfo(dir string) error {
	r, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer r.Close()
	return r.Rename(hwinfoCopiaNuova, "HWiNFO64.exe")
}

// togliCopiaHwinfo: toglie la copia NUOVA (non controllata o non andata bene). La copia di prima resta.
// Errore se il file c'è ancora (G5-04: il messaggio lo deve dire).
func togliCopiaHwinfo(dir string) error {
	r, err := os.OpenRoot(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer r.Close()
	if err := r.Remove(hwinfoCopiaNuova); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// hwCopiaMu: una sola copia alla volta ("Sistema", "Aggiorna la copia" e l'aggiornamento da solo).
var hwCopiaMu sync.Mutex

// copiaSicuraHwinfo: i passi di tempcpu.CopiaVerificata con quelli veri di Windows.
func copiaSicuraHwinfo(src, dest string) error {
	hwCopiaMu.Lock()
	defer hwCopiaMu.Unlock()
	dir := filepath.Dir(dest)
	nuova := filepath.Join(dir, hwinfoCopiaNuova)
	return tempcpu.CopiaVerificata(tempcpu.PassiCopia{
		FirmaSorgente:   func() (func(), error) { return hwinfoFirmato(src) },
		PreparaCartella: func() error { return preparaCartellaHwinfo(dir) },
		Copia:           func() error { return copiaExeHwinfo(src, dir) },
		FirmaCopia:      func() (func(), error) { return hwinfoFirmatoChiudi(nuova) },
		PermessiCopia: func() error {
			if comeAvviareHwinfo(nuova) != tempcpu.AvvioDiretto {
				return errHwinfoCartella
			}
			return nil
		},
		Metti:      func() error { return mettiCopiaHwinfo(dir) },
		TogliCopia: func() error { return togliCopiaHwinfo(dir) },
	})
}

// msgCopiaErrore: il messaggio vero per l'utente.
func msgCopiaErrore(err error) string {
	switch {
	case errors.Is(err, tempcpu.ErrFirmaSorgente):
		return trGo(msgSistemaFirma)
	case errors.Is(err, tempcpu.ErrCopiaRimasta):
		return trGo(msgSistemaRimasta)
	}
	return trGo(msgSistemaNonRiuscito)
}

// sistemaHwinfo: il pulsante "Sistema HWiNFO" (la pagina ha già chiesto la conferma). "ok" o il
// messaggio per l'utente. Se la copia c'è già e sul PC c'è un HWiNFO più nuovo con la firma giusta,
// copia quello (come "Aggiorna la copia di HWiNFO").
func sistemaHwinfo() string {
	defer guard("hwinfo_admin_windows.go:sistemaHwinfo")
	if !elevato() {
		return trGo(msgSistemaSenzaPermessi)
	}
	src := hwinfoDaSistemare()
	if a := hwinfoAggiornamento(true); a.mostra {
		src = a.src
	}
	return copiaHwinfoDaPulsante(src, "Sistema HWiNFO")
}

// aggiornaHwinfo (giro 5, G5-05): il pulsante "Aggiorna la copia di HWiNFO".
func aggiornaHwinfo() string {
	defer guard("hwinfo_admin_windows.go:aggiornaHwinfo")
	if !elevato() {
		return trGo(msgSistemaSenzaPermessi)
	}
	a := hwinfoAggiornamento(true)
	if !a.mostra {
		return trGo(msgAggiornaNiente)
	}
	return copiaHwinfoDaPulsante(a.src, "Aggiorna la copia di HWiNFO")
}

// copiaHwinfoDaPulsante: la parte comune dei due pulsanti.
func copiaHwinfoDaPulsante(src, cosa string) string {
	dest := hwinfoTassoExe()
	if src == "" || dest == "" {
		return trGo(msgSistemaNonTrovato)
	}
	// la copia di prima è aperta: si chiude (solo quella: è di Tasso e la finestra di conferma lo dice),
	// se no non si può sostituire
	chiusa := false
	if q := hwinfoInEsecuzione(); q != "" && tempcpu.StessoFile(q, dest) {
		chiusa = chiudiHWiNFOPercorso(dest)
	}
	if err := copiaSicuraHwinfo(src, dest); err != nil {
		sensoriRegistro(cosa + " non riuscito (" + err.Error() + "), da " + percorsoORegistro(src))
		hwAuto.Riparti()
		// G6-01: la copia di prima resta: Tasso l'aveva chiusa, la riapre SUBITO (anche con
		// "Avvia HWiNFO da solo" spento)
		riapriCopiaDopoPulsante(dest, cosa, chiusa)
		return msgCopiaErrore(err)
	}
	dopoCopiaHwinfo(src, dest, cosa, chiusa)
	return "ok"
}

// dopoCopiaHwinfo: INI di Tasso accanto alla copia, limiti azzerati e (G5-06) se l'HWiNFO acceso è
// QUEL processo che Tasso aveva avviato lui (G6-02: PID + ora di avvio + percorso, non solo il percorso)
// dalle cartelle dell'utente, si chiude. Un HWiNFO aperto dall'utente resta aperto, anche se viene dallo
// stesso Desktop. G6-01: se Tasso ha chiuso un HWiNFO (questo o la copia di prima, chiusa) riapre SUBITO
// la copia sistemata, qualunque sia l'interruttore "Avvia HWiNFO da solo".
func dopoCopiaHwinfo(src, dest, cosa string, chiusa bool) {
	preparaIniHWiNFOCon(dest, tempcpu.ChiaviPer(true)) // un INI nuovo con le chiavi di Tasso (mai quello dell'utente)
	sensoriRegistro(cosa + ": copiato da " + percorsoORegistro(src) + " in " + dest + " (firma e permessi della copia controllati); l'originale resta dov'è")
	if q, ok := hwinfoDiTasso(); ok && !tempcpu.StessoFile(q.Percorso, dest) {
		if chiudiProcessoHwinfoDiTasso(q) {
			sensoriRegistro("chiuso l'HWiNFO aperto da Tasso da " + percorsoORegistro(q.Percorso) + ": da ora si apre la copia sistemata")
			chiusa = true
		}
	}
	hwAuto.Riparti() // limiti di prima azzerati, anche i 10 minuti
	riapriCopiaDopoPulsante(dest, cosa, chiusa)
}

// riapriCopiaDopoPulsante (giro 6, G6-01): dopo "Sistema HWiNFO" o "Aggiorna la copia di HWiNFO". Se Tasso
// ha chiuso HWiNFO, riapre subito e direttamente la copia protetta (tempcpu.RiapriDopoCopia: anche con
// l'avvio automatico spento, in pausa o con un tocco recente: è la conseguenza del pulsante). Se non ha
// chiuso niente, decide il solito giro dell'avvio automatico (che rispetta l'interruttore).
func riapriCopiaDopoPulsante(dest, cosa string, chiusa bool) {
	if !tempcpu.RiapriDopoCopia(chiusa, fileVero(dest), hwAutoFermo.Load()) {
		go giroHwinfoDopo()
		return
	}
	// 3.3.3 (G4-9): il lucchetto si libera anche se l'avvio va in errore (defer, in una funzione)
	ok, modo := func() (bool, string) {
		sensoriMu.Lock()
		defer sensoriMu.Unlock()
		preparaIniHWiNFOCon(dest, tempcpu.ChiaviPer(true)) // con HWiNFO chiuso: alla chiusura non lo riscrive lui
		ok, modo := avviaHwinfoMeglio(dest)
		if ok {
			sensoriDa = time.Now() // un tocco adesso risponde "Sto aprendo HWiNFO"
		}
		return ok, modo
	}()
	if ok {
		sensoriRegistro(cosa + ": HWiNFO chiuso da Tasso, riaperto subito dalla copia (" + modo + "): " + percorsoORegistro(dest))
		return
	}
	sensoriRegistro(cosa + ": HWiNFO chiuso da Tasso, riapertura della copia non riuscita: ci riprova il giro dopo")
	go giroHwinfoDopo()
}

// giroHwinfoDopo: un giro dell'avvio automatico 2 secondi dopo.
func giroHwinfoDopo() {
	defer guard("hwinfo_admin_windows.go:giroHwinfoDopo")
	time.Sleep(2 * time.Second)
	giroHwinfoAuto()
}

// ---------------------------------------------------------------- giro 5 (G5-05): la copia si aggiorna

// versioneExe: la versione di un exe (VS_FIXEDFILEINFO), tutta a zero se non si legge.
func versioneExe(p string) tempcpu.Versione {
	var zero windows.Handle
	n, err := windows.GetFileVersionInfoSize(p, &zero)
	if err != nil || n == 0 || n > 1<<20 {
		return tempcpu.Versione{}
	}
	buf := make([]byte, n)
	if windows.GetFileVersionInfo(p, 0, n, unsafe.Pointer(&buf[0])) != nil {
		return tempcpu.Versione{}
	}
	var fi *windows.VS_FIXEDFILEINFO
	var l uint32
	if windows.VerQueryValue(unsafe.Pointer(&buf[0]), `\`, unsafe.Pointer(&fi), &l) != nil || fi == nil || l < uint32(unsafe.Sizeof(*fi)) {
		return tempcpu.Versione{}
	}
	return tempcpu.Versione{uint16(fi.FileVersionMS >> 16), uint16(fi.FileVersionMS), uint16(fi.FileVersionLS >> 16), uint16(fi.FileVersionLS)}
}

// candidatiAggiornamento: gli HWiNFO64.exe dell'utente (ricordato, Desktop/Download/Documenti) e quelli
// installati in Programmi, mai la copia di Tasso.
func candidatiAggiornamento(copia string) []string {
	var out []string
	visti := map[string]bool{}
	agg := func(p string) {
		k := strings.ToLower(filepath.Clean(p))
		if p == "" || visti[k] || tempcpu.StessoFile(p, copia) || !strings.EqualFold(filepath.Base(p), "HWiNFO64.exe") {
			return
		}
		visti[k] = true
		out = append(out, p)
	}
	agg(hwinfoRicordato())
	agg(hwinfoCercaIn(cartelleUtenteHwinfo(), hwinfoSenzaLink))
	for _, p := range programmiSensori() {
		agg(hwinfoDaRiaprire(p, fileVero))
	}
	return out
}

type aggHwinfo struct {
	src           string
	mostra, solo  bool
	quando        time.Time
	vecchia, nuov tempcpu.Versione
}

var (
	hwAggMu sync.Mutex
	hwAgg   aggHwinfo
)

// hwinfoAggiornamento: c'è un HWiNFO più nuovo della copia sistemata, con la firma valida? Il risultato
// vale 5 minuti (la riga delle Impostazioni lo chiede spesso); adesso=true lo ricalcola.
func hwinfoAggiornamento(adesso bool) aggHwinfo {
	hwAggMu.Lock()
	if !adesso && !hwAgg.quando.IsZero() && time.Since(hwAgg.quando) < 5*time.Minute {
		a := hwAgg
		hwAggMu.Unlock()
		return a
	}
	hwAggMu.Unlock()
	a := aggHwinfo{quando: time.Now()}
	copia := hwinfoTassoExe()
	if copia != "" && fileVero(copia) && elevato() {
		a.vecchia = versioneExe(copia)
		for _, p := range candidatiAggiornamento(copia) {
			if v := versioneExe(p); tempcpu.PiuNuova(v, a.vecchia) && (a.src == "" || tempcpu.PiuNuova(v, a.nuov)) {
				a.src, a.nuov = p, v
			}
		}
		firma := false
		if a.src != "" {
			if chiudi, err := hwinfoFirmatoChiudi(a.src); err == nil {
				chiudi() // solo il controllo: il file dell'utente non resta bloccato
				firma = true
			}
		}
		a.mostra, a.solo = tempcpu.AggiornaCopia(true, a.vecchia, a.nuov, firma, true, hwinfoAcceso())
		if !a.mostra {
			a.src = ""
		}
	}
	hwAggMu.Lock()
	hwAgg = a
	hwAggMu.Unlock()
	return a
}

var (
	hwAggSoloMu sync.Mutex
	hwAggSoloAt time.Time
)

// aggiornaCopiaDaSolo: dal giro dell'avvio automatico, con HWiNFO chiuso: se c'è una versione più nuova
// con la firma giusta, la copia si aggiorna con la stessa procedura sicura. Al massimo ogni 6 ore.
func aggiornaCopiaDaSolo() {
	if !elevato() || hwinfoAcceso() {
		return
	}
	dest := hwinfoTassoExe()
	if dest == "" || !fileVero(dest) {
		return
	}
	hwAggSoloMu.Lock()
	presto := !hwAggSoloAt.IsZero() && time.Since(hwAggSoloAt) < 6*time.Hour
	if !presto {
		hwAggSoloAt = time.Now()
	}
	hwAggSoloMu.Unlock()
	if presto {
		return
	}
	a := hwinfoAggiornamento(true)
	if !a.solo || hwinfoAcceso() {
		return
	}
	if err := copiaSicuraHwinfo(a.src, dest); err != nil {
		sensoriRegistro("aggiornamento della copia di HWiNFO non riuscito (" + err.Error() + "): resta quella di prima")
		return
	}
	preparaIniHWiNFOCon(dest, tempcpu.ChiaviPer(true))
	sensoriRegistro(fmt.Sprintf("copia di HWiNFO aggiornata da sola: %d.%d.%d.%d → %d.%d.%d.%d, da %s (firma e permessi controllati)",
		a.vecchia[0], a.vecchia[1], a.vecchia[2], a.vecchia[3], a.nuov[0], a.nuov[1], a.nuov[2], a.nuov[3], percorsoORegistro(a.src)))
	hwAggMu.Lock()
	hwAgg = aggHwinfo{}
	hwAggMu.Unlock()
}

// ---------------------------------------------------------------- giro 5 (⚪-4) e giro 6 (G6-02): HWiNFO aperto da Tasso

var (
	hwApertoMu sync.Mutex
	hwAperto   tempcpu.ApertoDaTasso // l'ultimo HWiNFO avviato da Tasso (avvio automatico, tocco, pulsanti)
)

// segnaHwinfoAperto: Tasso ha appena avviato HWiNFO da p. proc: il processo, se si sa (avvio diretto);
// vuoto con openUser (si riconosce dopo, riconosciHwinfoAperto).
func segnaHwinfoAperto(p string, chiesto time.Time, proc tempcpu.Processo) {
	hwApertoMu.Lock()
	hwAperto = tempcpu.ApertoDaTasso{Percorso: p, Chiesto: chiesto, Proc: proc}
	hwApertoMu.Unlock()
	salvaHwinfoAperto(proc)
}

// hwinfoSalvato: il processo HWiNFO avviato da Tasso come sta nelle impostazioni (3.3.4).
type hwinfoSalvato struct {
	PID      uint32 `json:"pid"`
	Creato   int64  `json:"creato"` // ora di avvio, nanosecondi Unix
	Percorso string `json:"percorso"`
}

// salvaHwinfoAperto: ricorda il processo anche dopo la chiusura di Tasso. PID 0 = non ancora riconosciuto.
func salvaHwinfoAperto(q tempcpu.Processo) {
	if q.PID == 0 || q.Creato.IsZero() {
		return
	}
	v := hwinfoSalvato{PID: q.PID, Creato: q.Creato.UnixNano(), Percorso: q.Percorso}
	setMu.Lock()
	uguale := settings.HwinfoAperto != nil && *settings.HwinfoAperto == v
	setMu.Unlock()
	if !uguale {
		updateSettings(func(s *Settings) { s.HwinfoAperto = &v })
	}
}

// riprendiHwinfoAperto: all'avvio di Tasso. Vale solo se è ancora proprio quel processo (PID, ora di avvio e
// percorso): lo ricontrolla Aggiorna a ogni occhiata, come sempre.
func riprendiHwinfoAperto() {
	setMu.Lock()
	v := settings.HwinfoAperto
	setMu.Unlock()
	if v == nil || v.PID == 0 || v.Creato <= 0 || v.Percorso == "" {
		return
	}
	da := time.Unix(0, v.Creato)
	hwApertoMu.Lock()
	if hwAperto.Percorso == "" {
		hwAperto = tempcpu.ApertoDaTasso{Percorso: v.Percorso, Chiesto: da, Proc: tempcpu.Processo{PID: v.PID, Creato: da, Percorso: v.Percorso}}
	}
	hwApertoMu.Unlock()
}

// adottaHwinfo: memoria scaduta e Tasso non ricorda di aver aperto quell'HWiNFO (tempcpu.Adottabile).
func adottaHwinfo() {
	if _, ok := hwinfoDiTasso(); ok {
		return
	}
	setMu.Lock()
	riapri, toccato, visto := settings.HwinfoRiapri, settings.TempCPUSi, settings.HwinfoVisto
	setMu.Unlock()
	// chi aveva già toccato "Temp. CPU" prima della 3.3.4 non deve rifarlo: vale per l'HWiNFO che Tasso conosce.
	// Sempre solo quando la memoria è davvero scaduta (acceso da 12 ore): se è spenta e basta, quell'HWiNFO l'ha
	// aperto l'utente così e non si tocca (controllo di Fable, 25/12)
	consenso := func(q tempcpu.Processo) bool {
		return time.Since(q.Creato) >= tempcpu.MemoriaDura && (riapri || (toccato && tempcpu.StessoFile(q.Percorso, visto)))
	}
	if q, ok := tempcpu.Adottabile(processiHwinfo(), èCopiaTasso, consenso); ok {
		segnaHwinfoAperto(q.Percorso, q.Creato, q)
	}
}

// ricordaTocco: il tocco su "Temp. CPU" ha funzionato: da adesso ci pensa Tasso (HwinfoRiapri).
func ricordaTocco() {
	setMu.Lock()
	gia := settings.HwinfoRiapri
	setMu.Unlock()
	if !gia {
		updateSettings(func(s *Settings) { s.HwinfoRiapri = true })
	}
}

// processiHwinfo: gli HWiNFO accesi adesso, con PID, ora di avvio e percorso (aperti con i diritti
// minimi: PROCESS_QUERY_LIMITED_INFORMATION).
func processiHwinfo() []tempcpu.Processo {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	var out []tempcpu.Processo
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		if !nomiHWiNFO[strings.ToLower(windows.UTF16ToString(pe.ExeFile[:]))] {
			continue
		}
		h, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pe.ProcessID)
		if e != nil {
			continue
		}
		q := tempcpu.Processo{PID: pe.ProcessID, Creato: oraAvvioProcesso(h), Percorso: percorsoDaManiglia(h)}
		windows.CloseHandle(h)
		if q.Percorso != "" {
			out = append(out, q)
		}
	}
	return out
}

// percorsoDaManiglia: il percorso dell'exe di un processo già aperto, "" se non si legge.
func percorsoDaManiglia(h windows.Handle) string {
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

// aggiornaHwinfoAperto: il ricordo guardando gli HWiNFO accesi (si azzera se il processo di Tasso è
// finito). Torna il ricordo e gli HWiNFO accesi.
func aggiornaHwinfoAperto() (tempcpu.ApertoDaTasso, []tempcpu.Processo) {
	hwApertoMu.Lock()
	defer hwApertoMu.Unlock()
	if hwAperto.Percorso == "" {
		return hwAperto, nil
	}
	accesi := processiHwinfo()
	hwAperto = hwAperto.Aggiorna(accesi, time.Now())
	return hwAperto, accesi
}

// riconosciHwinfoAperto: dopo un avvio con openUser, guarda ogni 2 secondi (fino a
// tempcpu.AttesaRiconosci) quale processo è partito, così il ricordo è quello giusto anche se il giro
// automatico è spento.
func riconosciHwinfoAperto() {
	defer guard("hwinfo_admin_windows.go:riconosciHwinfoAperto")
	for fine := time.Now().Add(tempcpu.AttesaRiconosci + 5*time.Second); time.Now().Before(fine); {
		time.Sleep(2 * time.Second)
		if a, _ := aggiornaHwinfoAperto(); a.Percorso == "" || a.Riconosciuto() {
			salvaHwinfoAperto(a.Proc)
			return
		}
	}
}

// hwinfoDiTasso: l'HWiNFO acceso che Tasso ha avviato lui (riconosciuto per PID, ora di avvio e percorso).
func hwinfoDiTasso() (tempcpu.Processo, bool) {
	a, accesi := aggiornaHwinfoAperto()
	return a.Acceso(accesi)
}

// chiudiProcessoHwinfoDiTasso: chiude SOLO quel processo, ricontrollando sulla stessa maniglia ora di
// avvio e percorso (un PID riusato da Windows non si chiude). Vero se è chiuso davvero.
func chiudiProcessoHwinfoDiTasso(q tempcpu.Processo) bool {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, q.PID)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	ora := tempcpu.Processo{PID: q.PID, Creato: oraAvvioProcesso(h), Percorso: percorsoDaManiglia(h)}
	hwApertoMu.Lock()
	suo := hwAperto.DiTasso(ora) && hwAperto.DiTasso(q)
	hwApertoMu.Unlock()
	if !suo {
		return false
	}
	// 3.3.3 (G4-10): "chiuso da Tasso" solo adesso, subito prima di chiuderlo davvero (prima era segnato
	// anche quando poi non chiudeva niente, e una chiusura a mano dell'utente non contava)
	hwAuto.SegnaChiusoDaTasso(time.Now()) // non è l'utente che lo chiude (hwinfo_auto_windows.go)
	if windows.TerminateProcess(h, 0) != nil {
		return false
	}
	if ev, _ := windows.WaitForSingleObject(h, 5000); ev != windows.WAIT_OBJECT_0 {
		return false
	}
	hwApertoMu.Lock()
	hwAperto = tempcpu.ApertoDaTasso{} // finito: il ricordo si azzera
	hwApertoMu.Unlock()
	return true
}

// chiudiHwinfoDiTassoDa (giro 6, fratello di G6-02): la riapertura automatica (memoria scaduta) chiude solo
// il processo che Tasso ha avviato lui e che gira da p. Il Guardiano sa "aperto da Tasso" solo finché il giro
// automatico vede HWiNFO chiudersi (ogni 2 minuti): un HWiNFO chiuso e riaperto dall'utente in mezzo non si
// chiude più. Se il processo non è riconosciuto non chiude niente (AutoNonChiuso: resta il tocco).
func chiudiHwinfoDiTassoDa(p string) bool {
	q, ok := hwinfoDiTasso()
	if !ok || p == "" || !tempcpu.StessoFile(q.Percorso, p) {
		return false
	}
	return chiudiProcessoHwinfoDiTasso(q)
}

// togliCopiaRimasta (giro 6, G6-04): all'avvio di Tasso (da amministratore) toglie il file di prova
// HWiNFO64.exe.tasso rimasto da una copia non riuscita (msgSistemaRimasta). Solo quel nome, solo nella
// cartella protetta di Tasso (non un collegamento), con la stessa procedura di togliCopiaHwinfo.
func togliCopiaRimasta() {
	defer guard("hwinfo_admin_windows.go:togliCopiaRimasta")
	if !elevato() {
		return
	}
	dir := cartellaHwinfoTasso()
	if dir == "" {
		return
	}
	if _, err := os.Lstat(filepath.Join(dir, hwinfoCopiaNuova)); err != nil {
		return // niente da togliere (o la cartella non c'è)
	}
	if fi, err := os.Lstat(dir); err != nil || èLink(fi) || !fi.IsDir() || !protettoAdmin(dir) {
		return
	}
	hwCopiaMu.Lock()
	defer hwCopiaMu.Unlock()
	if err := togliCopiaHwinfo(dir); err != nil {
		sensoriRegistro("file di prova " + hwinfoCopiaNuova + " rimasto in strumenti\\HWiNFO: ancora non si toglie (" + err.Error() + ")")
		return
	}
	sensoriRegistro("tolto il file di prova " + hwinfoCopiaNuova + " rimasto in strumenti\\HWiNFO da una copia non riuscita")
}

// chiudiHwinfoDiTasso: "Togli Tasso dal PC": l'avvio automatico si ferma e, se HWiNFO gira dalla
// cartella di Tasso, si chiude (se no la cartella non si può cancellare). Un HWiNFO aperto da un
// altro posto resta aperto.
func chiudiHwinfoDiTasso() {
	hwAutoFermo.Store(true)
	if d := cartellaHwinfoTasso(); d != "" {
		chiudiHWiNFOSe(func(q string) bool { return tempcpu.DentroCartella(q, d) }) // solo quelli della cartella di Tasso
	}
}

// messaggi di "Sistema HWiNFO"
const (
	msgSistemaSenzaPermessi = "Per sistemare HWiNFO Tasso deve essere aperto con i permessi da amministratore."
	msgSistemaNonTrovato    = "Non trovo un HWiNFO da sistemare nelle tue cartelle (Desktop, Download, Documenti)."
	msgSistemaFirma         = "Non copio HWiNFO: la sua firma digitale non è quella di HWiNFO. Scaricalo di nuovo dalla pagina ufficiale."
	msgSistemaNonRiuscito   = "Non sono riuscito a sistemare HWiNFO: tutto è rimasto com'era. Riprova più tardi."
	// giro 5 (G5-04): la copia nuova non andava bene e non si è potuta togliere (non si apre mai: ha un altro nome).
	// Giro 6 (G6-04): si toglie anche al prossimo avvio di Tasso (togliCopiaRimasta), non solo alla copia dopo.
	msgSistemaRimasta = "Non sono riuscito a sistemare HWiNFO. Nella cartella di Tasso (strumenti\\HWiNFO) è rimasto un file di prova che non si è potuto togliere: Tasso non lo apre e prova a toglierlo al prossimo avvio di Tasso o quando sistemi o aggiorni di nuovo HWiNFO. Riprova più tardi."
	// giro 5 (G5-05)
	msgAggiornaNiente = "La copia di HWiNFO è già la più nuova che c'è su questo PC."
)
