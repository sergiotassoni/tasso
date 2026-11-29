// Tasso Cattura - foto e clip dei tuoi giochi.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

//go:build windows

package motore

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Chiamate COM con la tabella dei metodi (stesso metodo della cattura DXGI di Tasso).
func chiama(obj unsafe.Pointer, indice int, args ...uintptr) uint32 {
	vtbl := *(*unsafe.Pointer)(obj)
	fn := *(*uintptr)(unsafe.Add(vtbl, uintptr(indice)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(obj)}, args...)...)
	return uint32(r)
}

func lascia(obj unsafe.Pointer) {
	if obj != nil {
		chiama(obj, 2)
	}
}

func p(v interface{}) uintptr {
	switch x := v.(type) {
	case *windows.GUID:
		return uintptr(unsafe.Pointer(x))
	case *unsafe.Pointer:
		return uintptr(unsafe.Pointer(x))
	case *uint32:
		return uintptr(unsafe.Pointer(x))
	case *uint64:
		return uintptr(unsafe.Pointer(x))
	case *int64:
		return uintptr(unsafe.Pointer(x))
	}
	panic("p: tipo")
}

func guid(d1 uint32, d2, d3 uint16, d4 ...byte) windows.GUID {
	g := windows.GUID{Data1: d1, Data2: d2, Data3: d3}
	copy(g.Data4[:], d4)
	return g
}

var (
	ole32             = windows.NewLazySystemDLL("ole32.dll")
	pCoInitializeEx   = ole32.NewProc("CoInitializeEx")
	pCoUninitialize   = ole32.NewProc("CoUninitialize")
	pCoCreateInstance = ole32.NewProc("CoCreateInstance")
	pCoTaskMemFree    = ole32.NewProc("CoTaskMemFree")
)

// conCOM: il filo corrente entra in COM (multithread) finché non chiama la funzione restituita.
func conCOM() func() {
	pCoInitializeEx.Call(0, 0)
	return func() { pCoUninitialize.Call() }
}
