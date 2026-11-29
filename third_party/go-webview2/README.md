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
Copia locale usata da Tasso (versione v0.0.0-20260205173254-56598839c808), con due modifiche:
webviewloader/module.go carica WebView2Loader.dll solo da System32 (NewLazySystemDLL) invece che
dalla cartella del programma, per evitare il caricamento di una DLL falsa messa accanto a Tasso.exe.
In più webview.go (NewWithOptions) spegne i tasti da browser (F5, Ctrl+R, Ctrl+F, Ctrl+P, Alt+Freccia
sinistra), lo zoom e il gesto Indietro, come già faceva con menu del tasto destro e DevTools.
Modifica di Tasso (3.1): ChiusuraHook in webview.go. Se impostato e risponde true, WM_CLOSE (la X,
Alt+F4) non distrugge la finestra: Tasso la nasconde nell'icona vicino all'orologio. Destroy() chiude
sempre davvero.

---
Modifica in più per Tasso Zip (Ecosistema Tasso): pkg/edge/drop_tassozip.go e una riga in
pkg/edge/chromium.go (MessageReceived). Quando trascini dei file nella finestra, la pagina manda
il messaggio "tassozip:drop" con postMessageWithAdditionalObjects e qui si leggono i percorsi veri
dei file (ICoreWebView2File) per passarli a edge.DropHook. Serve WebView2 Runtime 113 o più nuovo.

---
Modifica in più per Tasso Cattura (Ecosistema Tasso): in webview.go, WindowOptions.Nascosta (la
finestra si crea senza mostrarla: il riquadro sopra il gioco compare solo quando serve) e
WindowOptions.Sfondo (colore della pagina prima del caricamento, con PutDefaultBackgroundColor:
niente riquadro bianco all'avvio).
