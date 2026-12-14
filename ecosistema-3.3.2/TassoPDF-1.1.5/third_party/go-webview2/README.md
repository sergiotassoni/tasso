[![Go](https://github.com/jchv/go-webview2/actions/workflows/go.yml/badge.svg)](https://github.com/jchv/go-webview2/actions/workflows/go.yml) [![Go Report Card](https://goreportcard.com/badge/github.com/jchv/go-webview2)](https://goreportcard.com/report/github.com/jchv/go-webview2) [![Go Reference](https://pkg.go.dev/badge/github.com/jchv/go-webview2.svg)](https://pkg.go.dev/github.com/jchv/go-webview2)

# go-webview2
This package provides an interface for using the Microsoft Edge WebView2 component with Go. It is based on [webview/webview](https://github.com/webview/webview) and provides a compatible API.

Please note that this package only supports Windows, since it provides functionality specific to WebView2. If you wish to use this library for Windows, but use webview/webview for all other operating systems, you could use the [go-webview-selector](https://github.com/jchv/go-webview-selector) package instead. However, you will not be able to use WebView2-specific functionality.

If you wish to build desktop applications in Go using web technologies, please consider [Wails](https://wails.io/). It uses go-webview2 internally on Windows.

## Demo
If you are using Windows 10+, the WebView2 runtime should already be installed. If you don't have it installed, you can download and install a copy from Microsoft's website:

[WebView2 runtime](https://developer.microsoft.com/en-us/microsoft-edge/webview2/)

After that, you should be able to run go-webview2 directly:

```
go run ./cmd/demo
```

This will use go-winloader to load an embedded copy of WebView2Loader.dll. If you want, you can also provide a newer version of WebView2Loader.dll in the DLL search path and it should be picked up instead. It can be acquired from the WebView2 SDK (which is permissively licensed.)

---
Copia locale usata da Tasso (versione v0.0.0-20260205173254-56598839c808), con queste modifiche:
webviewloader (3.3, antivirus): niente più WebView2Loader.dll dentro l'exe caricata dalla memoria
con go-winloader (gli antivirus lo scambiano per un virus). webviewloader/loader.go, preso da
github.com/wailsapp/go-webview2 v1.0.23 (MIT), trova il WebView2 installato in Windows e carica la sua
EmbeddedBrowserWebView.dll, firmata da Microsoft, dal percorso completo: nessuna DLL falsa accanto
all'exe può essere caricata al suo posto.
In più webview.go (NewWithOptions) spegne i tasti da browser (F5, Ctrl+R, Ctrl+F, Ctrl+P, Alt+Freccia
sinistra), lo zoom e il gesto Indietro, come già faceva con menu del tasto destro e DevTools.
Modifica di Tasso (3.1): ChiusuraHook in webview.go. Se impostato e risponde true, WM_CLOSE (la X,
Alt+F4) non distrugge la finestra: Tasso la nasconde nell'icona vicino all'orologio. Destroy() chiude
sempre davvero.

---
Modifiche di Tasso PDF (oltre a quelle di Tasso descritte sopra):
- WebViewOptions.Risorse: tutte le richieste della pagina (filtro "*") ricevono la risposta dal
  programma (pagine interne su https://tassopdf.localhost/); tutto il resto riceve 404, quindi
  la finestra non usa internet.
- WebViewOptions.NavigazionePermessa + pkg/edge/guardiano.go: NavigationStarting e
  FrameNavigationStarting annullano ogni navigazione fuori dalle pagine interne;
  NewWindowRequested non apre mai finestre nuove.
- WebResourceRequested e AddWebResourceRequestedFilter non chiudono più il programma in caso di errore.
