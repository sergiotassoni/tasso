//go:build windows

// Tasso: le opzioni dell'ambiente WebView2 come oggetto COM. EmbeddedBrowserWebView.dll (a
// differenza di WebView2Loader.dll) non accetta opzioni vuote: serve sempre un oggetto
// ICoreWebView2EnvironmentOptions. Da github.com/wailsapp/go-webview2 v1.0.23
// (webviewloader/env_create_options.go, licenza MIT, vedi LICENSE-wails.txt).

package webviewloader

import (
	"unicode/utf16"
	"unsafe"

	"github.com/jchv/go-webview2/pkg/combridge"
	"golang.org/x/sys/windows"
)

type opzioniAmbiente struct{}

// 3.3.3 (Sergio 18/12, Home "sgranata" scorrendo con la rotella, in Gaming e in Ufficio): con il disegno
// dei pezzi di pagina fatto dalla scheda video, WebView2 lasciava sullo schermo pezzi vecchi o neri
// (schede doppie, titoli tagliati a metà). Le correzioni solo CSS dei giri 11 e correzioni-6 non bastavano.
// Il disegno dei pezzi lo fa il processore; la composizione e lo scorrimento restano alla scheda video.
// Stesso valore per tutte le finestre di Tasso (finestra, isola, motore del traduttore): usano la stessa
// cartella dati e WebView2 rifiuta argomenti diversi sulla stessa cartella.
//
// 3.3.4 (Sergio 25/12): visto in una sola sessione, e mai più ricomparso, che con la rotella la pagina si fermava prima
// del fondo e restavano pezzi vecchi. Causa NON trovata. RasterInducingScroll (scorrere senza passare dal filo della
// pagina) è spenta solo per precauzione: se dà fastidio basta togliere il secondo argomento.
const argomentiBrowser = "--disable-gpu-rasterization --disable-features=RasterInducingScroll"

func (o *opzioniAmbiente) AdditionalBrowserArguments() string     { return argomentiBrowser }
func (o *opzioniAmbiente) Language() string                       { return "" }
func (o *opzioniAmbiente) TargetCompatibleBrowserVersion() string { return kMinimumCompatibleVersion }
func (o *opzioniAmbiente) AllowSingleSignOnUsingOSPrimaryAccount() bool {
	return false
}
func (o *opzioniAmbiente) ExclusiveUserDataFolderAccess() bool { return false }

type iCoreWebView2EnvironmentOptions interface {
	combridge.IUnknown
	AdditionalBrowserArguments() string
	Language() string
	TargetCompatibleBrowserVersion() string
	AllowSingleSignOnUsingOSPrimaryAccount() bool
}

type iCoreWebView2EnvironmentOptions2 interface {
	combridge.IUnknown
	ExclusiveUserDataFolderAccess() bool
}

func init() {
	combridge.RegisterVTable[combridge.IUnknown, iCoreWebView2EnvironmentOptions](
		"{2fde08a8-1e9a-4766-8c05-95a9ceb9d1c5}",
		_opzAdditionalBrowserArguments,
		_opzNOP,
		_opzLanguage,
		_opzNOP,
		_opzTargetCompatibleBrowserVersion,
		_opzNOP,
		_opzAllowSingleSignOn,
		_opzNOP,
	)
	combridge.RegisterVTable[combridge.IUnknown, iCoreWebView2EnvironmentOptions2](
		"{ff85c98a-1ba7-4a6b-90c8-2b752c89e9e2}",
		_opzExclusiveUserDataFolderAccess,
		_opzNOP,
	)
}

func _opzNOP(this uintptr) uintptr { return uintptr(windows.S_FALSE) }

func _opzAdditionalBrowserArguments(this uintptr, value **uint16) uintptr {
	*value = oleString(combridge.Resolve[iCoreWebView2EnvironmentOptions](this).AdditionalBrowserArguments())
	return uintptr(windows.S_OK)
}

func _opzLanguage(this uintptr, value **uint16) uintptr {
	*value = oleString(combridge.Resolve[iCoreWebView2EnvironmentOptions](this).Language())
	return uintptr(windows.S_OK)
}

func _opzTargetCompatibleBrowserVersion(this uintptr, value **uint16) uintptr {
	*value = oleString(combridge.Resolve[iCoreWebView2EnvironmentOptions](this).TargetCompatibleBrowserVersion())
	return uintptr(windows.S_OK)
}

func _opzAllowSingleSignOn(this uintptr, value *int32) uintptr {
	*value = boolInt(combridge.Resolve[iCoreWebView2EnvironmentOptions](this).AllowSingleSignOnUsingOSPrimaryAccount())
	return uintptr(windows.S_OK)
}

func _opzExclusiveUserDataFolderAccess(this uintptr, value *int32) uintptr {
	*value = boolInt(combridge.Resolve[iCoreWebView2EnvironmentOptions2](this).ExclusiveUserDataFolderAccess())
	return uintptr(windows.S_OK)
}

var (
	modole32           = windows.NewLazySystemDLL("ole32.dll")
	procCoTaskMemAlloc = modole32.NewProc("CoTaskMemAlloc")
)

// oleString: una stringa allocata con CoTaskMemAlloc (la libera chi la riceve, come vuole COM).
func oleString(v string) *uint16 {
	w := utf16.Encode([]rune(v + "\x00"))
	r, _, _ := procCoTaskMemAlloc.Call(uintptr(2 * len(w)))
	if r == 0 {
		return nil
	}
	p := (*uint16)(unsafe.Pointer(r))
	copy(unsafe.Slice(p, len(w)), w)
	return p
}

func boolInt(v bool) int32 {
	if v {
		return 1
	}
	return 0
}
