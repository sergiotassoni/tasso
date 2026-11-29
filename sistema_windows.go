// Tasso Cattura - foto e clip dei tuoi giochi.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

//go:build windows

package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32                 = windows.NewLazySystemDLL("user32.dll")
	pMessageBoxW           = user32.NewProc("MessageBoxW")
	pGetDpiForSystem       = user32.NewProc("GetDpiForSystem")
	pRegisterHotKey        = user32.NewProc("RegisterHotKey")
	pUnregisterHotKey      = user32.NewProc("UnregisterHotKey")
	pGetMessageW           = user32.NewProc("GetMessageW")
	pPostThreadMessageW    = user32.NewProc("PostThreadMessageW")
	pOpenClipboard         = user32.NewProc("OpenClipboard")
	pEmptyClipboard        = user32.NewProc("EmptyClipboard")
	pSetClipboardData      = user32.NewProc("SetClipboardData")
	pCloseClipboard        = user32.NewProc("CloseClipboard")
	pGetForegroundWindow   = user32.NewProc("GetForegroundWindow")
	pGetWindowThreadProcID = user32.NewProc("GetWindowThreadProcessId")
	pMessageBeep           = user32.NewProc("MessageBeep")
	pCreatePopupMenu       = user32.NewProc("CreatePopupMenu")
	pDestroyMenu           = user32.NewProc("DestroyMenu")
	pShowWindow            = user32.NewProc("ShowWindow")
	pSetForegroundWindow   = user32.NewProc("SetForegroundWindow")
	pFindWindowW           = user32.NewProc("FindWindowW")
	pSetWindowPos          = user32.NewProc("SetWindowPos")
	pGetSystemMetrics      = user32.NewProc("GetSystemMetrics")
	pSetWindowLongPtrW     = user32.NewProc("SetWindowLongPtrW")
	pGetWindowLongPtrW     = user32.NewProc("GetWindowLongPtrW")
	kernel32               = windows.NewLazySystemDLL("kernel32.dll")
	pGlobalAlloc           = kernel32.NewProc("GlobalAlloc")
	pGlobalLock            = kernel32.NewProc("GlobalLock")
	pGlobalUnlock          = kernel32.NewProc("GlobalUnlock")
	pGlobalFree            = kernel32.NewProc("GlobalFree")
	shell32                = windows.NewLazySystemDLL("shell32.dll")
	pShellExecuteW         = shell32.NewProc("ShellExecuteW")
	pSHFileOperationW      = shell32.NewProc("SHFileOperationW")
	pSHParseDisplayName    = shell32.NewProc("SHParseDisplayName")
	pSHBindToParent        = shell32.NewProc("SHBindToParent")
	pSHOpenFolderAndSelect = shell32.NewProc("SHOpenFolderAndSelectItems")
	pILFree                = shell32.NewProc("ILFree")
)

// ---- DPAPI: i webhook si cifrano per l'utente di Windows (come le chiavi in Tasso) ----

type dpapi struct{}

var entropia = []byte("Tasso Cattura - destinazioni")

func blob(b []byte) *windows.DataBlob {
	if len(b) == 0 {
		return &windows.DataBlob{}
	}
	return &windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
}

func (dpapi) Cifra(b []byte) ([]byte, error) {
	var out windows.DataBlob
	if err := windows.CryptProtectData(blob(b), nil, blob(entropia), 0, nil, 0x1 /*UI_FORBIDDEN*/, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}

func (dpapi) Decifra(b []byte) ([]byte, error) {
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(blob(b), nil, blob(entropia), 0, nil, 0x1, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}

// ---- Appunti: il file come se l'avessi copiato in Esplora (si incolla in Discord, WhatsApp...) ----

func copiaFile(percorso string) error {
	u, err := windows.UTF16FromString(percorso)
	if err != nil {
		return err
	}
	// DROPFILES (20 byte) + percorso UTF-16 + doppio zero
	n := 20 + (len(u)+1)*2
	h, _, _ := pGlobalAlloc.Call(0x0042 /*GHND*/, uintptr(n))
	if h == 0 {
		return errors.New("memoria")
	}
	ptr, _, _ := pGlobalLock.Call(h)
	if ptr == 0 {
		pGlobalFree.Call(h)
		return errors.New("memoria")
	}
	m := unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&ptr))), n) // memoria di Windows, non di Go
	*(*uint32)(unsafe.Pointer(&m[0])) = 20                                  // pFiles
	*(*uint32)(unsafe.Pointer(&m[16])) = 1                                  // fWide
	for i, c := range u {
		*(*uint16)(unsafe.Pointer(&m[20+2*i])) = c
	}
	pGlobalUnlock.Call(h)
	if r, _, _ := pOpenClipboard.Call(0); r == 0 {
		pGlobalFree.Call(h)
		return errors.New("appunti occupati")
	}
	defer pCloseClipboard.Call()
	pEmptyClipboard.Call()
	if r, _, _ := pSetClipboardData.Call(15 /*CF_HDROP*/, h); r == 0 {
		pGlobalFree.Call(h)
		return errors.New("appunti")
	}
	return nil
}

// ---- Condividi di Windows: il comando "Condividi" di Esplora sul file ----

type cmInvoke struct {
	cbSize       uint32
	fMask        uint32
	hwnd         uintptr
	lpVerb       uintptr
	lpParameters uintptr
	lpDirectory  uintptr
	nShow        int32
	dwHotKey     uint32
	hIcon        uintptr
}

var iidIShellFolder = windows.GUID{Data1: 0x000214E6, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
var iidIContextMenu = windows.GUID{Data1: 0x000214E4, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}

func comChiama(obj unsafe.Pointer, i int, a ...uintptr) uint32 {
	vt := *(*unsafe.Pointer)(obj)
	fn := *(*uintptr)(unsafe.Add(vt, uintptr(i)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(obj)}, a...)...)
	return uint32(r)
}

// condividi apre il pannello Condividi di Windows con il file pronto. Da lì l'utente sceglie
// WhatsApp (o altro) e poi la persona. Nessuna automazione dentro WhatsApp. Gira nel filo
// della finestra (COM a thread singolo).
func condividi(percorso string, hwnd uintptr) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	u, err := windows.UTF16PtrFromString(percorso)
	if err != nil {
		return err
	}
	var pidl uintptr
	if r, _, _ := pSHParseDisplayName.Call(uintptr(unsafe.Pointer(u)), 0, uintptr(unsafe.Pointer(&pidl)), 0, 0); r != 0 || pidl == 0 {
		return errors.New("file non trovato")
	}
	defer pILFree.Call(pidl)
	var cartella unsafe.Pointer
	var figlio uintptr
	if r, _, _ := pSHBindToParent.Call(pidl, uintptr(unsafe.Pointer(&iidIShellFolder)), uintptr(unsafe.Pointer(&cartella)), uintptr(unsafe.Pointer(&figlio))); r != 0 || cartella == nil {
		return errors.New("cartella")
	}
	defer comChiama(cartella, 2)
	var menu unsafe.Pointer
	if comChiama(cartella, 10, hwnd, 1, uintptr(unsafe.Pointer(&figlio)), uintptr(unsafe.Pointer(&iidIContextMenu)), 0, uintptr(unsafe.Pointer(&menu))) != 0 || menu == nil {
		return errors.New("menu")
	}
	defer comChiama(menu, 2)
	hm, _, _ := pCreatePopupMenu.Call()
	defer pDestroyMenu.Call(hm)
	comChiama(menu, 3, hm, 0, 1, 0x7FFF, 0x100 /*CMF_EXTENDEDVERBS*/)
	verbo := append([]byte("Windows.ModernShare"), 0)
	ci := cmInvoke{hwnd: hwnd, lpVerb: uintptr(unsafe.Pointer(&verbo[0])), nShow: 1} // verbo ANSI
	ci.cbSize = uint32(unsafe.Sizeof(ci))
	if r := comChiama(menu, 4, uintptr(unsafe.Pointer(&ci))); r != 0 {
		return errors.New("condividi non disponibile")
	}
	runtime.KeepAlive(verbo)
	return nil
}

// ---- Esplora, programmi, cestino ----

func shellExecute(file, param string) {
	f, _ := windows.UTF16PtrFromString(file)
	var pp *uint16
	if param != "" {
		pp, _ = windows.UTF16PtrFromString(param)
	}
	op, _ := windows.UTF16PtrFromString("open")
	pShellExecuteW.Call(0, uintptr(unsafe.Pointer(op)), uintptr(unsafe.Pointer(f)), uintptr(unsafe.Pointer(pp)), 0, 1)
}

// mostraInCartella apre Esplora sulla cartella con il file selezionato.
func mostraInCartella(percorso string) {
	u, err := windows.UTF16PtrFromString(percorso)
	if err != nil {
		return
	}
	var pidl uintptr
	if r, _, _ := pSHParseDisplayName.Call(uintptr(unsafe.Pointer(u)), 0, uintptr(unsafe.Pointer(&pidl)), 0, 0); r == 0 && pidl != 0 {
		pSHOpenFolderAndSelect.Call(pidl, 0, 0, 0)
		pILFree.Call(pidl)
		return
	}
	shellExecute(filepath.Dir(percorso), "")
}

type shFileOp struct {
	hwnd                  uintptr
	wFunc                 uint32
	pFrom                 *uint16
	pTo                   *uint16
	fFlags                uint16
	fAnyOperationsAborted int32
	hNameMappings         uintptr
	lpszProgressTitle     *uint16
}

// cestino manda il file nel Cestino (si può rimettere a posto).
func cestino(percorso string) error {
	u, err := windows.UTF16FromString(filepath.Clean(percorso))
	if err != nil {
		return err
	}
	u = append(u, 0)
	op := shFileOp{wFunc: 3 /*FO_DELETE*/, pFrom: &u[0], fFlags: 0x40 | 0x10 | 0x4000 /*ALLOWUNDO|NOCONFIRMATION|WANTNUKEWARNING*/}
	r, _, _ := pSHFileOperationW.Call(uintptr(unsafe.Pointer(&op)))
	if r != 0 || op.fAnyOperationsAborted != 0 {
		return errors.New("cestino")
	}
	return nil
}

// ---- gioco in primo piano (per il nome del file) ----

func giocoInPrimoPiano() string {
	h, _, _ := pGetForegroundWindow.Call()
	if h == 0 {
		return ""
	}
	var pid uint32
	pGetWindowThreadProcID.Call(h, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 || pid == uint32(os.Getpid()) {
		return ""
	}
	ph, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(ph)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(ph, 0, &buf[0], &n) != nil {
		return ""
	}
	nome := strings.TrimSuffix(filepath.Base(windows.UTF16ToString(buf[:n])), filepath.Ext(windows.UTF16ToString(buf[:n])))
	switch strings.ToLower(nome) {
	case "explorer", "searchhost", "shellexperiencehost", "applicationframehost", "tassocattura":
		return ""
	}
	return nome
}

func bip() { pMessageBeep.Call(0x40) }

func messaggio(testo, titolo string) {
	t, _ := windows.UTF16PtrFromString(testo)
	c, _ := windows.UTF16PtrFromString(titolo)
	pMessageBoxW.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), 0x40)
}

// ---- tasti rapidi: Ctrl+Alt+C, Ctrl+Alt+F, Ctrl+Alt+R, Ctrl+Alt+B (clip retroattive sì/no) ----

type tasto struct {
	id   int
	mod  uintptr
	vk   uintptr
	nome string
}

var tastiRapidi = []tasto{{1, 0x2 | 0x1, 'C', "clip"}, {2, 0x2 | 0x1, 'F', "foto"}, {3, 0x2 | 0x1, 'R', "registra"}, {4, 0x2 | 0x1, 'B', "accendi"}}

// ascoltaTasti registra i tasti in un filo suo e chiama premuto(nome). occupati: quelli che un
// altro programma usa già (la pagina lo dice all'utente).
func ascoltaTasti(premuto func(string), occupati func([]string)) {
	go func() {
		runtime.LockOSThread()
		var no []string
		for _, t := range tastiRapidi {
			if r, _, _ := pRegisterHotKey.Call(0, uintptr(t.id), t.mod|0x4000 /*NOREPEAT*/, t.vk); r == 0 {
				no = append(no, t.nome)
			}
		}
		occupati(no)
		type msg struct {
			hwnd    uintptr
			message uint32
			wParam  uintptr
			lParam  uintptr
			time    uint32
			pt      [2]int32
			_       uint32
		}
		var m msg
		for {
			r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(r) <= 0 {
				return
			}
			if m.message == 0x0312 { // WM_HOTKEY
				for _, t := range tastiRapidi {
					if uintptr(t.id) == m.wParam {
						go premuto(t.nome)
					}
				}
			}
		}
	}()
}
