package main

// Copie e spostamenti sicuri per gli script che girano da amministratore.
//
// Il problema (come in cancella_sicura.go): gli script scrivono, copiano e rinominano file nelle
// cartelle dell'utente (copie di sicurezza in %LOCALAPPDATA%\Tasso\backup-registro, Documenti,
// AppData). Un programma qualsiasi dell'utente può cambiare una di quelle cartelle in una giunzione
// proprio mentre lo script lavora: un PowerShell che scrive o rinomina per nome la seguirebbe e
// scriverebbe (o sposterebbe) file di Windows da amministratore.
//
// La soluzione: il lavoro lo fa Tasso.exe. Parte da una cartella fidata (il profilo vero dell'utente,
// preso da HKLM; la cartella Pubblica; per le sole sorgenti la cartella temporanea di Tasso in
// Programmi) aperta con os.Root, che non segue mai giunzioni o collegamenti che portano fuori.
// Lo spostamento lavora a maniglie: il file si apre dalla cartella già aperta, senza seguire
// collegamenti, e si sposta nella cartella di arrivo già aperta.
//
// Gli script la usano così (Copy-Safe, Move-Safe, Rename-Safe, Save-TassoText in steps.go):
//
//	Tasso.exe --file-sicuro copia  <da> <a> [<da> <a> ...]   (file o cartella con tutto dentro)
//	Tasso.exe --file-sicuro sposta <da> <a> [<da> <a> ...]   (mai sopra un file che c'è già)
//	Tasso.exe --file-sicuro togli <file o cartella vuota> ...  (un collegamento si toglie lui)
//
// Per ogni coppia risponde "OK <a>" o "NO <a> <motivo>". Un utente normale che lo lancia da solo non
// ottiene niente: gira con i suoi permessi.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const argFileSicuro = "--file-sicuro"

var errFS = errors.New("percorso non ammesso")

// basiArrivo: dove si può scrivere o spostare (sempre cartelle dell'utente, mai di Windows).
func basiArrivo() []string {
	var b []string
	if p := profiloVero(); p != "" {
		b = append(b, p)
	}
	if p := cartellaNota(windows.FOLDERID_Public); p != "" {
		b = append(b, p)
	}
	return b
}

// basiSorgente: da dove si può copiare: le cartelle di arrivo più quelle temporanee di Tasso
// (Programmi\Tasso\lavoro\tmp, o Windows\Temp se Programmi non è scrivibile: vedi ambiente.go).
func basiSorgente() []string {
	b := basiArrivo()
	b = append(b, filepath.Join(cartellaTasso(), "lavoro", "tmp"))
	if w := winDir(); w != "" {
		b = append(b, filepath.Join(w, "Temp"))
	}
	return b
}

// dentroBase: la base che contiene p e il percorso relativo (mai la base stessa, mai "..").
func dentroBase(p string, basi []string) (string, string, error) {
	p, ok := percorsoLocale(p)
	if !ok {
		return "", "", errFS
	}
	for _, b := range basi {
		b = strings.TrimRight(filepath.Clean(b), `\`)
		if len(b) <= 3 || !dentroDi(p, b) || strings.EqualFold(p, b) {
			continue
		}
		rel := p[len(b)+1:]
		for _, n := range strings.Split(rel, `\`) {
			if !nomeValido(n) {
				return "", "", errFS
			}
		}
		return b, rel, nil
	}
	return "", "", errFS
}

// èCollegamento: giunzione, collegamento simbolico o altro punto di analisi che porta altrove.
func èCollegamento(fi os.FileInfo) bool {
	return fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0
}

// fileSicuroDaRiga: il lavoro chiesto dallo script. Codice di uscita 0 (le risposte sono riga per riga).
func fileSicuroDaRiga(args []string) (codice int) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println("NO - errore interno")
			codice = 3
		}
	}()
	if len(args) >= 2 && args[0] == "togli" {
		for _, p := range args[1:] {
			if err := togliSenzaSeguire(strings.TrimSpace(p)); err != nil {
				fmt.Println("NO " + p + " " + err.Error())
			} else {
				fmt.Println("OK " + p)
			}
		}
		return 0
	}
	if len(args) < 3 || len(args)%2 != 1 || (args[0] != "copia" && args[0] != "sposta") {
		fmt.Println("NO - argomenti sbagliati")
		return 3
	}
	for i := 1; i+1 < len(args); i += 2 {
		da, a := strings.TrimSpace(args[i]), strings.TrimSpace(args[i+1])
		var err error
		if args[0] == "copia" {
			err = copiaSicura(da, a)
		} else {
			err = spostaSicuro(da, a)
		}
		if err != nil {
			fmt.Println("NO " + a + " " + err.Error())
		} else {
			fmt.Println("OK " + a)
		}
	}
	return 0
}

// copiaSicura: copia da (file o cartella) in a. Se a è un file che c'è già lo sostituisce (toglie il
// nome, mai il file a cui porterebbe un collegamento) e lo crea nuovo.
func copiaSicura(da, a string) error {
	bd, rd, err := dentroBase(da, basiSorgente())
	if err != nil {
		return err
	}
	ba, ra, err := dentroBase(a, basiArrivo())
	if err != nil {
		return err
	}
	rootD, err := os.OpenRoot(bd)
	if err != nil {
		return err
	}
	defer rootD.Close()
	rootA, err := os.OpenRoot(ba)
	if err != nil {
		return err
	}
	defer rootA.Close()
	conta := 0
	return copiaIn(rootD, rd, rootA, ra, 0, &conta)
}

func copiaIn(rootD *os.Root, rd string, rootA *os.Root, ra string, prof int, conta *int) error {
	if prof > 32 || *conta > 20000 {
		return errors.New("troppi file")
	}
	fi, err := rootD.Lstat(rd)
	if err != nil {
		return err
	}
	if èCollegamento(fi) {
		return errors.New("collegamento")
	}
	if fi.IsDir() {
		if err := rootA.MkdirAll(ra, 0o755); err != nil {
			return err
		}
		if fa, err := rootA.Lstat(ra); err != nil || !fa.IsDir() || èCollegamento(fa) {
			return errors.New("cartella di arrivo non valida")
		}
		d, err := rootD.Open(rd)
		if err != nil {
			return err
		}
		nomi, err := d.Readdirnames(-1)
		_ = d.Close()
		if err != nil {
			return err
		}
		var primo error
		for _, n := range nomi {
			if !nomeValido(n) {
				continue
			}
			if e := copiaIn(rootD, filepath.Join(rd, n), rootA, filepath.Join(ra, n), prof+1, conta); e != nil && primo == nil && e.Error() != "collegamento" {
				primo = e
			}
		}
		return primo
	}
	if !fi.Mode().IsRegular() {
		return errors.New("non è un file")
	}
	*conta++
	src, err := rootD.Open(rd)
	if err != nil {
		return err
	}
	defer src.Close()
	// Deve essere lo stesso file controllato sopra, e non un collegamento fisico a un altro file.
	var info windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(windows.Handle(src.Fd()), &info) != nil || info.NumberOfLinks > 1 ||
		info.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) != 0 {
		return errors.New("file non valido")
	}
	if dir := filepath.Dir(ra); dir != "." {
		if err := rootA.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	if fa, err := rootA.Lstat(ra); err == nil {
		if fa.IsDir() && !èCollegamento(fa) {
			return errors.New("al suo posto c'è una cartella")
		}
		if err := rootA.Remove(ra); err != nil {
			return err
		}
	}
	dst, err := rootA.OpenFile(ra, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	if e := dst.Close(); err == nil {
		err = e
	}
	if err != nil {
		_ = rootA.Remove(ra)
	}
	return err
}

// spostaSicuro: sposta (o rinomina) da in a, tutte e due nelle cartelle dell'utente. Il file (o la
// cartella) si apre dalla cartella che lo contiene senza seguire collegamenti, e va nella cartella di
// arrivo già aperta: nessun nome viene riletto in mezzo. Mai sopra qualcosa che c'è già.
func spostaSicuro(da, a string) error {
	bd, rd, err := dentroBase(da, basiArrivo())
	if err != nil {
		return err
	}
	ba, ra, err := dentroBase(a, basiArrivo())
	if err != nil {
		return err
	}
	rootD, err := os.OpenRoot(bd)
	if err != nil {
		return err
	}
	defer rootD.Close()
	rootA, err := os.OpenRoot(ba)
	if err != nil {
		return err
	}
	defer rootA.Close()
	padre, err := rootD.Open(filepath.Dir(rd))
	if err != nil {
		return err
	}
	defer padre.Close()
	h, err := apriSotto(windows.Handle(padre.Fd()), filepath.Base(rd), windows.DELETE|windows.FILE_READ_ATTRIBUTES, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	if dir := filepath.Dir(ra); dir != "." {
		if err := rootA.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	arrivo, err := rootA.Open(filepath.Dir(ra))
	if err != nil {
		return err
	}
	defer arrivo.Close()
	if st, err := arrivo.Stat(); err != nil || !st.IsDir() {
		return errors.New("cartella di arrivo non valida")
	}
	if _, err := rootA.Lstat(ra); err == nil {
		return errors.New("c'è già")
	}
	return rinominaAperto(h, windows.Handle(arrivo.Fd()), filepath.Base(ra))
}

// rinominaAperto: FILE_RENAME_INFORMATION (senza sostituire) con la cartella di arrivo già aperta.
func rinominaAperto(h, cartella windows.Handle, nome string) error {
	u, err := windows.UTF16FromString(nome)
	if err != nil {
		return err
	}
	u = u[:len(u)-1] // senza lo zero finale
	ps := int(unsafe.Sizeof(uintptr(0)))
	offH := ps // dopo Flags (ULONG), allineato come un puntatore
	offL := offH + ps
	offN := offL + 4
	buf := make([]byte, offN+2*len(u)+2)
	if ps == 8 {
		binary.LittleEndian.PutUint64(buf[offH:], uint64(cartella))
	} else {
		binary.LittleEndian.PutUint32(buf[offH:], uint32(cartella))
	}
	binary.LittleEndian.PutUint32(buf[offL:], uint32(2*len(u)))
	for i, c := range u {
		binary.LittleEndian.PutUint16(buf[offN+2*i:], c)
	}
	var iosb windows.IO_STATUS_BLOCK
	if st := windows.NtSetInformationFile(h, &iosb, &buf[0], uint32(len(buf)), windows.FileRenameInformation); st != nil {
		return st
	}
	return nil
}

// togliSenzaSeguire: toglie il file p, o la cartella p se è vuota (Windows rifiuta di cancellare una
// cartella piena). Si apre dalla cartella sopra senza seguire collegamenti: un collegamento o una
// giunzione al suo posto si toglie lui, mai quello a cui porta.
func togliSenzaSeguire(p string) error {
	b, r, err := dentroBase(p, basiArrivo())
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(b)
	if err != nil {
		return err
	}
	defer root.Close()
	padre, err := root.Open(filepath.Dir(r))
	if err != nil {
		return err
	}
	defer padre.Close()
	acc := uint32(windows.DELETE | windows.FILE_READ_ATTRIBUTES)
	h, err := apriSotto(windows.Handle(padre.Fd()), filepath.Base(r), acc, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	var fi windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &fi); err != nil {
		return err
	}
	if !cancellaAperto(h, fi.FileAttributes, acc) {
		return errors.New("non vuota o in uso")
	}
	return nil
}

// ---- Aiuti per il Go di Tasso (stesse regole, senza passare dalla riga di comando) ----

// togliFileApp: come os.Remove, ma dentro la cartella dati di Tasso (appDir) lavora dalla radice
// aperta (os.Root): una giunzione messa al posto di una cartella non si segue. Fuori da appDir è os.Remove.
func togliFileApp(p string) error {
	if rel, ok := relApp(p); ok {
		r, err := radiceApp()
		if err != nil {
			return err
		}
		defer r.Close()
		return r.Remove(rel)
	}
	return os.Remove(p)
}

// radiceUtente: il profilo vero (o la cartella Pubblica) aperto con os.Root e il percorso relativo di p.
func radiceUtente(p string) (*os.Root, string, error) {
	b, rel, err := dentroBase(p, basiArrivo())
	if err != nil {
		return nil, "", err
	}
	r, err := os.OpenRoot(b)
	if err != nil {
		return nil, "", err
	}
	return r, rel, nil
}

// leggiInProfilo: legge un file nelle cartelle dell'utente senza seguire giunzioni o collegamenti
// che portano fuori dal profilo (un file di Windows non si legge mai così).
func leggiInProfilo(p string) ([]byte, error) {
	r, rel, err := radiceUtente(p)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	if fi, err := r.Lstat(rel); err != nil {
		return nil, err
	} else if èCollegamento(fi) || !fi.Mode().IsRegular() {
		return nil, errPercorsoLink
	}
	return r.ReadFile(rel)
}

// scriviInProfilo: scrive p (nelle cartelle dell'utente) senza mai seguire giunzioni: prima un file
// nuovo accanto (O_EXCL), poi lo scambio. La cartella deve esserci già.
func scriviInProfilo(p string, b []byte) error {
	r, rel, err := radiceUtente(p)
	if err != nil {
		return err
	}
	defer r.Close()
	tmp := rel + ".tasso-nuovo"
	if fi, err := r.Lstat(tmp); err == nil {
		if fi.IsDir() && !èCollegamento(fi) {
			return errPercorsoLink
		}
		_ = r.Remove(tmp)
	}
	f, err := r.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = r.Rename(tmp, rel)
	}
	if err != nil {
		_ = r.Remove(tmp)
	}
	return err
}

// togliInProfilo: toglie il file p nelle cartelle dell'utente (un collegamento si toglie lui).
func togliInProfilo(p string) error {
	r, rel, err := radiceUtente(p)
	if err != nil {
		return err
	}
	defer r.Close()
	return r.Remove(rel)
}

// scriviNuovoUtente: un file NUOVO (mai sopra uno che c'è) in una cartella dell'utente scelta da
// Windows (Immagini...). Nel profilo vero si lavora dalla radice aperta; fuori (Immagini su D:) solo
// dopo i controlli delle foto (fotoCartellaSicura) e sempre con O_EXCL.
func scriviNuovoUtente(p string, b []byte) error {
	var f *os.File
	if r, rel, err := radiceUtente(p); err == nil {
		defer r.Close()
		if dir := filepath.Dir(rel); dir != "." {
			if err := r.MkdirAll(dir, 0o755); err != nil {
				return err
			}
		}
		if f, err = r.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644); err != nil {
			return err
		}
	} else {
		if err := fotoCartellaSicura(filepath.Dir(p)); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if f, err = os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644); err != nil {
			return err
		}
	}
	_, err := f.Write(b)
	if e := f.Close(); err == nil {
		err = e
	}
	return err
}

// creaNuovoApp: come os.OpenFile(p, O_WRONLY|O_CREATE|O_EXCL), ma dentro appDir dalla radice aperta
// (os.Root): il file nuovo non può finire fuori dalla cartella dati attraverso una giunzione.
func creaNuovoApp(p string, perm os.FileMode) (*os.File, error) {
	if rel, ok := relApp(p); ok {
		r, err := radiceApp()
		if err != nil {
			return nil, err
		}
		defer r.Close()
		return r.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	}
	return os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
}
