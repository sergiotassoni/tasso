package edge

// Modifica di Tasso: ICoreWebView2Controller4 (AllowExternalDrop), per non far aprire nella
// finestra i file e i link trascinati sopra. C'è da WebView2 Runtime 1.0.1185; sui runtime più
// vecchi QueryInterface non lo dà e non si fa niente.

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// Nell'ordine di WebView2.h: ICoreWebView2Controller, poi Controller2, Controller3 e Controller4.
type _ICoreWebView2Controller4Vtbl struct {
	_IUnknownVtbl
	GetIsVisible                      ComProc
	PutIsVisible                      ComProc
	GetBounds                         ComProc
	PutBounds                         ComProc
	GetZoomFactor                     ComProc
	PutZoomFactor                     ComProc
	AddZoomFactorChanged              ComProc
	RemoveZoomFactorChanged           ComProc
	SetBoundsAndZoomFactor            ComProc
	MoveFocus                         ComProc
	AddMoveFocusRequested             ComProc
	RemoveMoveFocusRequested          ComProc
	AddGotFocus                       ComProc
	RemoveGotFocus                    ComProc
	AddLostFocus                      ComProc
	RemoveLostFocus                   ComProc
	AddAcceleratorKeyPressed          ComProc
	RemoveAcceleratorKeyPressed       ComProc
	GetParentWindow                   ComProc
	PutParentWindow                   ComProc
	NotifyParentWindowPositionChanged ComProc
	Close                             ComProc
	GetCoreWebView2                   ComProc
	// Controller2
	GetDefaultBackgroundColor ComProc
	PutDefaultBackgroundColor ComProc
	// Controller3
	GetRasterizationScale              ComProc
	PutRasterizationScale              ComProc
	GetShouldDetectMonitorScaleChanges ComProc
	PutShouldDetectMonitorScaleChanges ComProc
	AddRasterizationScaleChanged       ComProc
	RemoveRasterizationScaleChanged    ComProc
	GetBoundsMode                      ComProc
	PutBoundsMode                      ComProc
	// Controller4
	GetAllowExternalDrop ComProc
	PutAllowExternalDrop ComProc
}

type ICoreWebView2Controller4 struct {
	vtbl *_ICoreWebView2Controller4Vtbl
}

// GetICoreWebView2Controller4: nil se il runtime di WebView2 è troppo vecchio.
func (i *ICoreWebView2Controller) GetICoreWebView2Controller4() *ICoreWebView2Controller4 {
	var result *ICoreWebView2Controller4
	iid := NewGUID("{97d418d5-a426-4e49-a151-e1a10f327d9e}")
	_, _, _ = i.vtbl.QueryInterface.Call(
		uintptr(unsafe.Pointer(i)),
		uintptr(unsafe.Pointer(iid)),
		uintptr(unsafe.Pointer(&result)))
	return result
}

// PutAllowExternalDrop: false = i file e i link trascinati dagli altri programmi non arrivano
// alla pagina (e non la fanno navigare).
func (i *ICoreWebView2Controller4) PutAllowExternalDrop(v bool) error {
	b := uintptr(0)
	if v {
		b = 1
	}
	hr, _, _ := i.vtbl.PutAllowExternalDrop.Call(uintptr(unsafe.Pointer(i)), b)
	if hr != 0 {
		return windows.Errno(hr)
	}
	return nil
}

// Release: lascia il riferimento preso da QueryInterface.
func (i *ICoreWebView2Controller4) Release() {
	_, _, _ = i.vtbl.Release.Call(uintptr(unsafe.Pointer(i)))
}
