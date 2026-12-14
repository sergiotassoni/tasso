//go:build windows
// +build windows

package edge

import (
	"unsafe"
)

func (e *Chromium) Resize() {
	if e.controller == nil {
		return
	}
	bounds := e.limiti()
	e.controller.vtbl.PutBounds.Call(
		uintptr(unsafe.Pointer(e.controller)),
		uintptr(bounds.Left),
		uintptr(bounds.Top),
		uintptr(bounds.Right),
		uintptr(bounds.Bottom),
	)
}
