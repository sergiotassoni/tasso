// Tasso Cattura - foto e clip dei tuoi giochi.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

//go:build windows

package main

// Icona vicino all'orologio (Shell_NotifyIcon) con il menu Apri, Clip retroattive, Foto, Esci,
// e riconoscimento della X della finestra (per distinguerla da Alt+F4 e da "Chiudi finestra"
// della barra delle applicazioni, che chiudono sempre).

import (
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"tassocattura/testi"
)

var (
	pShellNotifyIconW      = shell32.NewProc("Shell_NotifyIconW")
	pRegisterClassExW      = user32.NewProc("RegisterClassExW")
	pCreateWindowExW       = user32.NewProc("CreateWindowExW")
	pDefWindowProcW        = user32.NewProc("DefWindowProcW")
	pCallWindowProcW       = user32.NewProc("CallWindowProcW")
	pTranslateMessage      = user32.NewProc("TranslateMessage")
	pDispatchMessageW      = user32.NewProc("DispatchMessageW")
	pPostMessageW          = user32.NewProc("PostMessageW")
	pAppendMenuW           = user32.NewProc("AppendMenuW")
	pTrackPopupMenu        = user32.NewProc("TrackPopupMenu")
	pGetCursorPos          = user32.NewProc("GetCursorPos")
	pLoadImageW            = user32.NewProc("LoadImageW")
	pRegisterWindowMessage = user32.NewProc("RegisterWindowMessageW")
	pDestroyWindow         = user32.NewProc("DestroyWindow")
	pPostQuitMessage       = user32.NewProc("PostQuitMessage")
)

type notifyIconData struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         windows.GUID
	hBalloonIcon     uintptr
}

const (
	wmIcona   = 0x8000 + 1 // WM_APP+1
	cmdApri   = 1
	cmdClip   = 2
	cmdFoto   = 3
	cmdEsci   = 4
	nimAdd    = 0
	nimModify = 1
	nimDelete = 2
)

var (
	iconaHwnd    uintptr
	iconaNid     notifyIconData
	iconaMu      sync.Mutex
	msgTaskbar   uintptr
	procIcona    = windows.NewCallback(wndprocIcona)
	ultimaX      atomic.Int64 // quando l'utente ha premuto la X della finestra (UnixNano)
	procVecchia  uintptr
	procFinestra = windows.NewCallback(wndprocFinestra)
)

// avviaIcona crea l'icona in un filo suo, con una finestra invisibile per i suoi messaggi.
func avviaIcona() {
	pronta := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		var hinst windows.Handle
		_ = windows.GetModuleHandleEx(0, nil, &hinst)
		cls, _ := windows.UTF16PtrFromString("TassoCatturaIcona")
		type wndClassEx struct {
			cbSize        uint32
			style         uint32
			lpfnWndProc   uintptr
			cbClsExtra    int32
			cbWndExtra    int32
			hInstance     windows.Handle
			hIcon         uintptr
			hCursor       uintptr
			hbrBackground uintptr
			lpszMenuName  *uint16
			lpszClassName *uint16
			hIconSm       uintptr
		}
		wc := wndClassEx{lpfnWndProc: procIcona, hInstance: hinst, lpszClassName: cls}
		wc.cbSize = uint32(unsafe.Sizeof(wc))
		pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		h, _, _ := pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(cls)), 0, 0, 0, 0, 0, 0, 0, 0, uintptr(hinst), 0)
		tb, _ := windows.UTF16PtrFromString("TaskbarCreated")
		msgTaskbar, _, _ = pRegisterWindowMessage.Call(uintptr(unsafe.Pointer(tb)))
		cx, _, _ := pGetSystemMetrics.Call(49) // SM_CXSMICON
		ic, _, _ := pLoadImageW.Call(uintptr(hinst), 2, 1 /*IMAGE_ICON*/, cx, cx, 0x8000 /*LR_SHARED*/)
		iconaMu.Lock()
		iconaHwnd = h
		iconaNid = notifyIconData{hWnd: h, uID: 1, uFlags: 0x1 | 0x2 | 0x4 /*MESSAGE|ICON|TIP*/, uCallbackMessage: wmIcona, hIcon: ic}
		iconaNid.cbSize = uint32(unsafe.Sizeof(iconaNid))
		copy(iconaNid.szTip[:127], windows.StringToUTF16("Tasso Cattura"))
		pShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&iconaNid)))
		iconaMu.Unlock()
		close(pronta)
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
			pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()
	select {
	case <-pronta:
	case <-time.After(3 * time.Second):
	}
}

// togliIcona toglie l'icona dall'area vicino all'orologio (all'uscita).
func togliIcona() {
	iconaMu.Lock()
	defer iconaMu.Unlock()
	if iconaHwnd != 0 {
		pShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&iconaNid)))
		pPostMessageW.Call(iconaHwnd, 0x0010 /*WM_CLOSE*/, 0, 0)
		iconaHwnd = 0
	}
}

func wndprocIcona(h, m, w, l uintptr) uintptr {
	switch {
	case m == wmIcona:
		switch l & 0xFFFF {
		case 0x0203: // doppio clic
			apriFinestra()
		case 0x0205, 0x007B: // tasto destro, menu
			menuIcona(h)
		}
		return 0
	case msgTaskbar != 0 && m == msgTaskbar: // Esplora riavviato: rimetto l'icona
		iconaMu.Lock()
		pShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&iconaNid)))
		iconaMu.Unlock()
		return 0
	case m == 0x0010: // WM_CLOSE
		pDestroyWindow.Call(h)
		return 0
	case m == 0x0002: // WM_DESTROY
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(h, m, w, l)
	return r
}

func menuIcona(h uintptr) {
	l := lingua()
	hm, _, _ := pCreatePopupMenu.Call()
	defer pDestroyMenu.Call(hm)
	voce := func(id int, testo string, flag uintptr) {
		t, _ := windows.UTF16PtrFromString(testo)
		pAppendMenuW.Call(hm, flag, uintptr(id), uintptr(unsafe.Pointer(t)))
	}
	muImp.Lock()
	clip := imp.Clip
	muImp.Unlock()
	voce(cmdApri, testi.T(l, "tray_apri"), 0)
	var f uintptr
	if clip {
		f = 0x8 // MF_CHECKED
	}
	voce(cmdClip, testi.T(l, "tray_clip"), f)
	voce(cmdFoto, testi.T(l, "foto_btn"), 0)
	pAppendMenuW.Call(hm, 0x800 /*MF_SEPARATOR*/, 0, 0)
	voce(cmdEsci, testi.T(l, "tray_esci"), 0)
	var pt [2]int32
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	pSetForegroundWindow.Call(h)
	c, _, _ := pTrackPopupMenu.Call(hm, 0x0100|0x0002 /*RETURNCMD|RIGHTBUTTON*/, uintptr(pt[0]), uintptr(pt[1]), 0, h, 0)
	pPostMessageW.Call(h, 0, 0, 0)
	switch c {
	case cmdApri:
		apriFinestra()
	case cmdClip:
		go impostaClip(!clip)
	case cmdFoto:
		go tastoPremuto("foto")
	case cmdEsci:
		go esci()
	}
}

// apriFinestra mostra la finestra principale (anche se era nascosta vicino all'orologio).
func apriFinestra() {
	if finestra == nil {
		return
	}
	h := uintptr(finestra.Window())
	pShowWindow.Call(h, 5 /*SW_SHOW*/)
	pShowWindow.Call(h, 9 /*SW_RESTORE*/)
	pSetForegroundWindow.Call(h)
}

// guardaX: sostituisce la procedura della finestra principale solo per notare i clic sulla X
// (WM_NCLBUTTONDOWN con HTCLOSE); tutto il resto va alla procedura di prima.
func guardaX(h uintptr) {
	procVecchia, _, _ = pSetWindowLongPtrW.Call(h, ^uintptr(3) /*GWLP_WNDPROC = -4*/, procFinestra)
}

func wndprocFinestra(h, m, w, l uintptr) uintptr {
	if (m == 0x00A1 || m == 0x00A2) && w == 20 { // clic sulla X
		ultimaX.Store(time.Now().UnixNano())
	}
	r, _, _ := pCallWindowProcW.Call(procVecchia, h, m, w, l)
	return r
}

// xAppenaPremuta: la chiusura arriva dalla X (e non da Alt+F4 o dalla barra delle applicazioni).
func xAppenaPremuta() bool {
	return time.Since(time.Unix(0, ultimaX.Load())) < 2*time.Second
}

var uscendo atomic.Bool

// esci: ferma la cattura, libera tutto e chiude il processo. Se dopo 5 secondi è ancora aperto,
// uscita forzata (come in Tasso).
func esci() {
	if !uscendo.CompareAndSwap(false, true) {
		return
	}
	go func() {
		time.Sleep(5 * time.Second)
		registraErrore("uscita forzata dopo 5 secondi")
		windows.Exit(0)
	}()
	togliIcona()
	if finestra != nil {
		finestra.Dispatch(func() { finestra.Destroy() })
	} else {
		windows.Exit(0)
	}
}
