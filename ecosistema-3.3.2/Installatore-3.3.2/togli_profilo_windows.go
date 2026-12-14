package main

// Cartelle dati di un utente tolte da amministratore SENZA impersonarlo (giro 3, vedi
// installa/profilo.go): il profilo viene da HKLM, si cancella solo dentro, e da lì in giù ogni
// cartella si apre partendo da quella sopra già aperta, senza mai seguire giunzioni o collegamenti
// (FILE_OPEN_REPARSE_POINT). Cambiare un pezzo dopo il controllo non serve: si lavora su quello già
// aperto, non su quello che adesso ha quel nome. Lo stesso modo della cancellazione sicura di Tasso
// (codice/cancella_sicura.go).

import (
	"encoding/binary"
	"fmt"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"tassosetup/installa"
)

// profiloDaSID: la cartella del profilo dell'utente sid, scritta da Windows in HKLM (ProfileList),
// che un programma senza permessi non può cambiare. "" se non si sa.
func profiloDaSID(sid string) string {
	if sid == "" || strings.ContainsAny(sid, `\/`) {
		return ""
	}
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion\ProfileList\`+sid,
		registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, err := k.GetStringValue("ProfileImagePath")
	if err != nil {
		return ""
	}
	return installa.ProfiloDaRegistro(v, filepath.VolumeName(cartellaWindows()))
}

// datiLocaliSessione: la %LOCALAPPDATA% dell'utente della sessione secondo il suo HKCU (hku =
// HKEY_USERS\<SID>), con il suo profilo da HKLM. Serve solo a trovare le cartelle: si cancella solo
// dentro il profilo.
func datiLocaliSessione(hku registry.Key, profilo string) string {
	v := ""
	if k, err := registry.OpenKey(hku, `Software\Microsoft\Windows\CurrentVersion\Explorer\User Shell Folders`, registry.QUERY_VALUE); err == nil {
		v, _, _ = k.GetStringValue("Local AppData") // REG_EXPAND_SZ: lo leggo com'è, senza espanderlo
		k.Close()
	}
	return installa.DatiLocaliDaRegistro(v, profilo)
}

// togliInProfilo toglie p (una cartella con tutto quello che c'è dentro, o un file), che deve stare
// dentro profilo. Nessun pezzo da profilo a p può essere una giunzione o un collegamento (allora non
// tocco niente); dentro p una giunzione o un collegamento si toglie lui, mai quello a cui porta.
// Errore se p resta (un file aperto, un pezzo che porta altrove...). Se p non c'è va bene.
func togliInProfilo(p, profilo string) error {
	if profilo == "" {
		return fmt.Errorf("%s: non tolta (non so dov'è il profilo dell'utente)", p)
	}
	pezzi, err := installa.PezziSottoProfilo(filepath.Clean(p), filepath.Clean(profilo))
	if err != nil {
		return fmt.Errorf("%s: non tolta (%v)", p, err)
	}
	// il profilo per nome: i pezzi sopra (C:\Users) li decide l'amministratore; lui stesso non deve
	// essere una giunzione
	u, err := windows.UTF16PtrFromString(filepath.Clean(profilo))
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(u, windows.FILE_LIST_DIRECTORY|windows.FILE_READ_ATTRIBUTES|windows.SYNCHRONIZE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return fmt.Errorf("%s: non tolta (profilo non aperto: %v)", p, err)
	}
	aperte := []windows.Handle{h}
	defer func() {
		for _, x := range aperte {
			_ = windows.CloseHandle(x)
		}
	}()
	if !cartellaVeraAperta(h) {
		return fmt.Errorf("%s: non tolta (il profilo non è una cartella vera)", p)
	}
	cur := h
	for _, n := range pezzi[:len(pezzi)-1] {
		x, err := apriSotto(cur, n, windows.FILE_LIST_DIRECTORY|windows.FILE_READ_ATTRIBUTES, windows.FILE_DIRECTORY_FILE)
		if err != nil {
			if nonTrovato(err) {
				return nil // non c'è la cartella sopra: non c'è nemmeno p
			}
			return fmt.Errorf("%s: non tolta (%s non si apre: %v)", p, n, err)
		}
		aperte = append(aperte, x)
		if !cartellaVeraAperta(x) {
			return fmt.Errorf("%s: non tolta (%s è una giunzione o un collegamento)", p, n)
		}
		cur = x
	}
	nome := pezzi[len(pezzi)-1]
	if !esisteDentro(cur, nome) {
		return nil
	}
	togliSotto(cur, nome, 0)
	if esisteDentro(cur, nome) {
		return fmt.Errorf("%s: non tolta del tutto (un file è aperto?)", p)
	}
	return nil
}

// cartellaVeraAperta: h è una cartella e non una giunzione o un collegamento.
func cartellaVeraAperta(h windows.Handle) bool {
	var fi windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(h, &fi) != nil {
		return false
	}
	return fi.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 && fi.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0
}

// esisteDentro: "nome" esiste ancora dentro la cartella aperta dir (un file che sta per sparire non conta).
func esisteDentro(dir windows.Handle, nome string) bool {
	h, err := apriSotto(dir, nome, windows.FILE_READ_ATTRIBUTES, 0)
	if err != nil {
		return !nonTrovato(err) && err != windows.STATUS_DELETE_PENDING
	}
	_ = windows.CloseHandle(h)
	return true
}

// apriSotto: apre "nome" dentro la cartella già aperta dir, senza mai seguire giunzioni o
// collegamenti. Con nome "" riapre lo stesso oggetto di dir (con altri permessi).
func apriSotto(dir windows.Handle, nome string, accesso, opzioni uint32) (windows.Handle, error) {
	if nome != "" && (nome == "." || nome == ".." || strings.ContainsAny(nome, `\/:*?"<>|`)) {
		return 0, windows.STATUS_OBJECT_NAME_INVALID
	}
	ns, err := windows.NewNTUnicodeString(nome)
	if err != nil {
		return 0, err
	}
	oa := windows.OBJECT_ATTRIBUTES{RootDirectory: dir, ObjectName: ns, Attributes: windows.OBJ_CASE_INSENSITIVE}
	oa.Length = uint32(unsafe.Sizeof(oa))
	var h windows.Handle
	var iosb windows.IO_STATUS_BLOCK
	st := windows.NtCreateFile(&h, accesso|windows.SYNCHRONIZE, &oa, &iosb, nil, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, windows.FILE_OPEN,
		opzioni|windows.FILE_OPEN_REPARSE_POINT|windows.FILE_SYNCHRONOUS_IO_NONALERT, 0, 0)
	if st != nil {
		return 0, st
	}
	return h, nil
}

func nonTrovato(err error) bool {
	return err == windows.STATUS_OBJECT_NAME_NOT_FOUND || err == windows.STATUS_OBJECT_PATH_NOT_FOUND ||
		err == windows.ERROR_FILE_NOT_FOUND || err == windows.ERROR_PATH_NOT_FOUND
}

// elencaAperta: i nomi dentro la cartella aperta (letti tutti prima di cancellare).
func elencaAperta(dir windows.Handle) []string {
	var out []string
	buf := make([]uint64, 8192) // 64 KB, allineati
	b := unsafe.Slice((*byte)(unsafe.Pointer(&buf[0])), len(buf)*8)
	classe := uint32(windows.FileFullDirectoryRestartInfo)
	for len(out) < 1000000 {
		if err := windows.GetFileInformationByHandleEx(dir, classe, &b[0], uint32(len(b))); err != nil {
			break // ERROR_NO_MORE_FILES o un errore: mi fermo
		}
		classe = windows.FileFullDirectoryInfo
		off := 0
		for off+68 <= len(b) {
			next := int(binary.LittleEndian.Uint32(b[off:]))
			ln := int(binary.LittleEndian.Uint32(b[off+60:]))
			if ln > 0 && off+68+ln <= len(b) {
				n := windows.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(&b[off+68])), ln/2))
				if n != "." && n != ".." {
					out = append(out, n)
				}
			}
			if next == 0 {
				break
			}
			off += next
		}
	}
	return out
}

// togliSotto toglie "nome" dentro la cartella aperta dir, con tutto quello che c'è dentro. Le
// decisioni si prendono su quello che è stato aperto davvero (non su quello che diceva l'elenco).
func togliSotto(dir windows.Handle, nome string, prof int) {
	acc := uint32(windows.DELETE | windows.FILE_READ_ATTRIBUTES | windows.FILE_WRITE_ATTRIBUTES)
	h, err := apriSotto(dir, nome, acc, 0)
	if err != nil {
		acc &^= windows.FILE_WRITE_ATTRIBUTES
		if h, err = apriSotto(dir, nome, acc, 0); err != nil {
			return // in uso o senza permesso: resta (chi chiama lo dice)
		}
	}
	defer windows.CloseHandle(h)
	var fi windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(h, &fi) != nil {
		return
	}
	a := fi.FileAttributes
	if a&windows.FILE_ATTRIBUTE_DIRECTORY != 0 && a&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 {
		if prof > 256 {
			return
		}
		// la stessa cartella già aperta (non per nome) per leggerne l'elenco
		if hl, err := apriSotto(h, "", windows.FILE_LIST_DIRECTORY|windows.FILE_READ_ATTRIBUTES, windows.FILE_DIRECTORY_FILE); err == nil {
			for _, n := range elencaAperta(hl) {
				togliSotto(hl, n, prof+1)
			}
			_ = windows.CloseHandle(hl)
		}
	}
	// file, cartella (solo se ormai vuota: Windows rifiuta di cancellare una cartella piena),
	// giunzione o collegamento (si toglie lui, mai quello a cui porta)
	_ = cancellaAperto(h, a, acc)
}

// infoBase: FILE_BASIC_INFO di Windows (per togliere "sola lettura").
type infoBase struct {
	CreationTime, LastAccessTime, LastWriteTime, ChangeTime int64
	FileAttributes                                          uint32
	_                                                       uint32
}

// cancellaAperto: segna da cancellare il file o la cartella aperta (sparisce subito).
func cancellaAperto(h windows.Handle, attr, acc uint32) bool {
	fl := uint32(windows.FILE_DISPOSITION_DELETE | windows.FILE_DISPOSITION_POSIX_SEMANTICS | windows.FILE_DISPOSITION_IGNORE_READONLY_ATTRIBUTE)
	if windows.SetFileInformationByHandle(h, windows.FileDispositionInfoEx, (*byte)(unsafe.Pointer(&fl)), 4) == nil {
		return true
	}
	// Windows più vecchio di 10 1809: tolgo "sola lettura" e uso il modo classico
	const impostabili = windows.FILE_ATTRIBUTE_READONLY | windows.FILE_ATTRIBUTE_HIDDEN | windows.FILE_ATTRIBUTE_SYSTEM |
		windows.FILE_ATTRIBUTE_ARCHIVE | windows.FILE_ATTRIBUTE_TEMPORARY | windows.FILE_ATTRIBUTE_NOT_CONTENT_INDEXED
	tolto := false
	if attr&windows.FILE_ATTRIBUTE_READONLY != 0 && acc&windows.FILE_WRITE_ATTRIBUTES != 0 {
		ib := infoBase{FileAttributes: attr & impostabili &^ windows.FILE_ATTRIBUTE_READONLY}
		if ib.FileAttributes == 0 {
			ib.FileAttributes = windows.FILE_ATTRIBUTE_NORMAL
		}
		tolto = windows.SetFileInformationByHandle(h, windows.FileBasicInfo, (*byte)(unsafe.Pointer(&ib)), uint32(unsafe.Sizeof(ib))) == nil
	}
	del := byte(1)
	if windows.SetFileInformationByHandle(h, windows.FileDispositionInfo, &del, 1) == nil {
		return true
	}
	if tolto { // non cancellato: rimetto "sola lettura"
		ib := infoBase{FileAttributes: attr & impostabili}
		_ = windows.SetFileInformationByHandle(h, windows.FileBasicInfo, (*byte)(unsafe.Pointer(&ib)), uint32(unsafe.Sizeof(ib)))
	}
	return false
}
