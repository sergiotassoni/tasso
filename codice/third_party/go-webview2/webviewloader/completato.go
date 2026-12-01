//go:build windows

// Tasso: chi riceve l'ambiente WebView2 pronto. EmbeddedBrowserWebView.dll usa il gestore come
// un vero oggetto COM (QueryInterface, AddRef, Release), mentre quello di pkg/edge risponde "sì"
// a ogni QueryInterface senza dare il puntatore. Come wails e WebView2Loader.dll gli metto davanti
// un oggetto COM completo (combridge) che poi chiama il gestore di pkg/edge. Da
// github.com/wailsapp/go-webview2 v1.0.23 (webviewloader/env_create*.go, licenza MIT).

package webviewloader

import (
	"syscall"
	"unsafe"

	"github.com/jchv/go-webview2/pkg/combridge"
	"golang.org/x/sys/windows"
)

type iCoreWebView2CreateCoreWebView2EnvironmentCompletedHandler interface {
	combridge.IUnknown
	EnvironmentCompleted(errorCode uintptr, env *combridge.IUnknownImpl) uintptr
}

func init() {
	combridge.RegisterVTable[combridge.IUnknown, iCoreWebView2CreateCoreWebView2EnvironmentCompletedHandler](
		"{4e8a3389-c9d8-4bd2-b6b5-124fee6cc14d}",
		_ambienteProntoInvoke,
	)
}

func _ambienteProntoInvoke(this uintptr, errorCode uintptr, env *combridge.IUnknownImpl) uintptr {
	return combridge.Resolve[iCoreWebView2CreateCoreWebView2EnvironmentCompletedHandler](this).EnvironmentCompleted(errorCode, env)
}

// ambientePronto gira la risposta al gestore originale (oggetto COM di pkg/edge, Invoke = 4° posto).
type ambientePronto struct{ originale uintptr }

func (a *ambientePronto) EnvironmentCompleted(errorCode uintptr, env *combridge.IUnknownImpl) uintptr {
	if env != nil {
		// come WebView2Loader.dll: chiedo all'ambiente la sua interfaccia ICoreWebView2Environment
		iid := windows.GUID{Data1: 0xb96d755e, Data2: 0x0319, Data3: 0x4e92,
			Data4: [8]byte{0xa2, 0x96, 0x23, 0x43, 0x6f, 0x46, 0xa1, 0xfc}}
		if err := env.QueryInterface(&iid, &env); err != nil {
			env = nil
			if e, ok := err.(syscall.Errno); ok {
				errorCode = uintptr(e)
			} else {
				errorCode = uintptr(windows.E_FAIL)
			}
		}
	}
	vtbl := *(**[4]uintptr)(unsafe.Pointer(a.originale))
	syscall.SyscallN(vtbl[3], a.originale, errorCode, uintptr(unsafe.Pointer(env)))
	if env != nil {
		env.Release()
	}
	return uintptr(windows.S_OK)
}
