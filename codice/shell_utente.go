//go:build amd64

package main

// avviaDaUtente: avvia un programma come utente normale (non da amministratore) chiedendolo alla
// shell del desktop (explorer.exe), con IShellDispatch2::ShellExecute. È il modo documentato da
// Microsoft (esempio "Execute In Explorer" di Raymond Chen): niente collegamenti .lnk temporanei e
// niente conhost --headless, che gli antivirus guardano con sospetto.
//
// Catena COM: ShellWindows → FindWindowSW(desktop) → IServiceProvider → IShellBrowser →
// IShellView → IShellFolderViewDual → Application (IShellDispatch2) → ShellExecute.
// Solo amd64: i VARIANT "per valore" si passano come puntatore (convenzione x64).

import (
	"errors"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	clsidShellWindows    = windows.GUID{Data1: 0x9BA05972, Data2: 0xF6A8, Data3: 0x11CF, Data4: [8]byte{0xA4, 0x42, 0x00, 0xA0, 0xC9, 0x0A, 0x8F, 0x39}}
	iidIShellWindows     = windows.GUID{Data1: 0x85CB6900, Data2: 0x4D95, Data3: 0x11CF, Data4: [8]byte{0x96, 0x0C, 0x00, 0x80, 0xC7, 0xF4, 0xEE, 0x85}}
	iidIServiceProvider  = windows.GUID{Data1: 0x6D5140C1, Data2: 0x7436, Data3: 0x11CE, Data4: [8]byte{0x80, 0x34, 0x00, 0xAA, 0x00, 0x60, 0x09, 0xFA}}
	sidSTopLevelBrowser  = windows.GUID{Data1: 0x4C96BE40, Data2: 0x915C, Data3: 0x11CF, Data4: [8]byte{0x99, 0xD3, 0x00, 0xAA, 0x00, 0x4A, 0xE8, 0x37}}
	iidIShellBrowser     = windows.GUID{Data1: 0x000214E2, Data2: 0x0000, Data3: 0x0000, Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
	iidIDispatch         = windows.GUID{Data1: 0x00020400, Data2: 0x0000, Data3: 0x0000, Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
	iidIShellFolderVDual = windows.GUID{Data1: 0xE7A1AF80, Data2: 0x4D96, Data3: 0x11CF, Data4: [8]byte{0x96, 0x0C, 0x00, 0x80, 0xC7, 0xF4, 0xEE, 0x85}}
	iidIShellDispatch2   = windows.GUID{Data1: 0xA4C6892C, Data2: 0x3BA9, Data3: 0x11D2, Data4: [8]byte{0x9D, 0xEA, 0x00, 0xC0, 0x4F, 0xB1, 0x61, 0x62}}
)

var errShellDesktop = errors.New("shell del desktop non raggiungibile")

// Le variabili dove Windows scrive la risposta (out, hwnd, disp…) stanno sullo stack: il loro
// indirizzo va calcolato dentro la chiamata a syscall.SyscallN, che li tiene fermi e vivi. Passati
// a comObj.call (una funzione Go normale) potrebbero spostarsi se lo stack cresce, e Windows
// scriverebbe nella memoria vecchia.

// interfaccia: QueryInterface (0 se l'oggetto non la offre).
func interfaccia(o comObj, iid *windows.GUID) comObj {
	var out comObj
	if r, _, _ := syscall.SyscallN(metodo(o, 0), uintptr(o), uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out))); !hrOK(r) {
		return 0
	}
	return out
}

// shellDispatchDesktop: IShellDispatch2 della shell del desktop (da rilasciare), o 0.
func shellDispatchDesktop() comObj {
	var sw comObj
	r, _, _ := pCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidShellWindows)), 0, 0x4|0x1, // LOCAL_SERVER | INPROC_SERVER
		uintptr(unsafe.Pointer(&iidIShellWindows)), uintptr(unsafe.Pointer(&sw)))
	if !hrOK(r) || sw == 0 {
		return 0
	}
	defer sw.release()
	// FindWindowSW(&loc = CSIDL_DESKTOP (VT_I4 0), &vuoto, SWC_DESKTOP, &hwnd, SWFO_NEEDDISPATCH, &disp)
	loc := variant{vt: 3}
	var vuoto variant
	var hwnd int32
	var disp comObj
	r, _, _ = syscall.SyscallN(metodo(sw, 15), uintptr(sw), uintptr(unsafe.Pointer(&loc)), uintptr(unsafe.Pointer(&vuoto)), 8,
		uintptr(unsafe.Pointer(&hwnd)), 1, uintptr(unsafe.Pointer(&disp)))
	if r != 0 || disp == 0 { // S_FALSE = nessuna finestra del desktop
		return 0
	}
	defer disp.release()
	sp := interfaccia(disp, &iidIServiceProvider)
	if sp == 0 {
		return 0
	}
	defer sp.release()
	var br comObj
	if r, _, _ = syscall.SyscallN(metodo(sp, 3), uintptr(sp), uintptr(unsafe.Pointer(&sidSTopLevelBrowser)), uintptr(unsafe.Pointer(&iidIShellBrowser)), uintptr(unsafe.Pointer(&br))); !hrOK(r) || br == 0 {
		return 0
	}
	defer br.release()
	var vista comObj
	if r, _, _ = syscall.SyscallN(metodo(br, 15), uintptr(br), uintptr(unsafe.Pointer(&vista))); !hrOK(r) || vista == 0 { // QueryActiveShellView
		return 0
	}
	defer vista.release()
	var sfondo comObj
	if r, _, _ = syscall.SyscallN(metodo(vista, 15), uintptr(vista), 0, uintptr(unsafe.Pointer(&iidIDispatch)), uintptr(unsafe.Pointer(&sfondo))); !hrOK(r) || sfondo == 0 { // GetItemObject(SVGIO_BACKGROUND)
		return 0
	}
	defer sfondo.release()
	dual := interfaccia(sfondo, &iidIShellFolderVDual)
	if dual == 0 {
		return 0
	}
	defer dual.release()
	var app comObj
	if r, _, _ = syscall.SyscallN(metodo(dual, 7), uintptr(dual), uintptr(unsafe.Pointer(&app))); !hrOK(r) || app == 0 { // get_Application
		return 0
	}
	defer app.release()
	return interfaccia(app, &iidIShellDispatch2)
}

// avviaDaUtente: file con args nella cartella dir, come utente normale. nascosto = senza finestra
// (SW_HIDE), se no finestra normale. Errore se la shell del desktop non risponde (es. explorer chiuso).
func avviaDaUtente(file, args, dir string, nascosto bool) (err error) {
	defer func() {
		if recover() != nil {
			err = errShellDesktop
		}
	}()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := pCoInitializeEx.Call(0, 2) // COINIT_APARTMENTTHREADED
	if hrOK(hr) {
		defer pCoUninit.Call()
	} else if uint32(hr) != 0x80010106 { // RPC_E_CHANGED_MODE: COM c'è già, va bene lo stesso
		return errShellDesktop
	}
	sd := shellDispatchDesktop()
	if sd == 0 {
		return errShellDesktop
	}
	defer sd.release()
	bFile, bArgs, bDir, bOp := nuovaBSTR(file), nuovaBSTR(args), nuovaBSTR(dir), nuovaBSTR("open")
	defer liberaBSTR(bFile)
	defer liberaBSTR(bArgs)
	defer liberaBSTR(bDir)
	defer liberaBSTR(bOp)
	if bFile == 0 || bOp == 0 || (args != "" && bArgs == 0) || (dir != "" && bDir == 0) {
		return errShellDesktop
	}
	vArgs := variant{vt: 8, val: bArgs} // VT_BSTR
	vDir := variant{vt: 8, val: bDir}
	vOp := variant{vt: 8, val: bOp}
	show := uintptr(1) // SW_SHOWNORMAL
	if nascosto {
		show = 0 // SW_HIDE
	}
	vShow := variant{vt: 3, val: show}                              // VT_I4
	r, _, _ := syscall.SyscallN(metodo(sd, 31), uintptr(sd), bFile, // ShellExecute
		uintptr(unsafe.Pointer(&vArgs)), uintptr(unsafe.Pointer(&vDir)), uintptr(unsafe.Pointer(&vOp)), uintptr(unsafe.Pointer(&vShow)))
	if !hrOK(r) {
		return errShellDesktop
	}
	return nil
}
