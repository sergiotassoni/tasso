//go:build windows
// +build windows

package edge

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/jchv/go-webview2/internal/w32"
	"golang.org/x/sys/windows"
)

type Chromium struct {
	hwnd                  uintptr
	// Modifica di Tasso (isola): la pagina ha un posto fisso sullo schermo, più grande della
	// finestra; la finestra ne mostra solo un pezzo (vedi limiti e VistaBarra in webview.go).
	VistaSu bool
	Vista   w32.Rect
	focusOnInit           bool
	controller            *ICoreWebView2Controller
	webview               *ICoreWebView2
	inited                uintptr
	envCompleted          *iCoreWebView2CreateCoreWebView2EnvironmentCompletedHandler
	controllerCompleted   *iCoreWebView2CreateCoreWebView2ControllerCompletedHandler
	webMessageReceived    *iCoreWebView2WebMessageReceivedEventHandler
	permissionRequested   *iCoreWebView2PermissionRequestedEventHandler
	webResourceRequested  *iCoreWebView2WebResourceRequestedEventHandler
	acceleratorKeyPressed *ICoreWebView2AcceleratorKeyPressedEventHandler
	navigationCompleted   *ICoreWebView2NavigationCompletedEventHandler
	processFailed         *ICoreWebView2ProcessFailedEventHandler
	navigationStarting    *ICoreWebView2NavigationStartingEventHandler

	// Modifiche di Tasso: niente log.Fatal (chiudeva TUTTO Tasso se WebView2 non partiva).
	// Errore: perché l'avvio non è riuscito (vuoto = riuscito). Scadenza: quanto aspettare al
	// massimo che WebView2 crei ambiente e controller (0 = senza limite, come prima).
	Errore      string
	Scadenza    time.Duration
	abbandonato int32 // Embed è tornato con un errore: le risposte che arrivano dopo si ignorano

	environment *ICoreWebView2Environment

	// Settings
	DataPath string

	// permissions
	permissions      map[CoreWebView2PermissionKind]CoreWebView2PermissionState
	globalPermission *CoreWebView2PermissionState

	// Callbacks
	MessageCallback              func(string)
	WebResourceRequestedCallback func(request *ICoreWebView2WebResourceRequest, args *ICoreWebView2WebResourceRequestedEventArgs)
	NavigationCompletedCallback  func(sender *ICoreWebView2, args *ICoreWebView2NavigationCompletedEventArgs)
	AcceleratorKeyCallback       func(uint) bool
	// ProcessFailedCallback (Tasso): un processo di WebView2 è caduto (tipo: 0 browser, 1 pagina,
	// 2 pagina bloccata, altri: processi secondari). Gira nel filo della finestra.
	ProcessFailedCallback func(tipo uint32)
	// NavigationStartingCallback (Tasso): la pagina sta per andare a uri; false = annulla la
	// navigazione. nil = tutte permesse (come prima). Gira nel filo della finestra.
	NavigationStartingCallback func(uri string) bool
}

func NewChromium() *Chromium {
	e := &Chromium{}
	/*
	 All these handlers are passed to native code through syscalls with 'uintptr(unsafe.Pointer(handler))' and we know
	 that a pointer to those will be kept in the native code. Furthermore these handlers als contain pointer to other Go
	 structs like the vtable.
	 This violates the unsafe.Pointer rule '(4) Conversion of a Pointer to a uintptr when calling syscall.Syscall.' because
	 theres no guarantee that Go doesn't move these objects.
	 AFAIK currently the Go runtime doesn't move HEAP objects, so we should be safe with these handlers. But they don't
	 guarantee it, because in the future Go might use a compacting GC.
	 There's a proposal to add a runtime.Pin function, to prevent moving pinned objects, which would allow to easily fix
	 this issue by just pinning the handlers. The https://go-review.googlesource.com/c/go/+/367296/ should land in Go 1.19.
	*/
	e.envCompleted = newICoreWebView2CreateCoreWebView2EnvironmentCompletedHandler(e)
	e.controllerCompleted = newICoreWebView2CreateCoreWebView2ControllerCompletedHandler(e)
	e.webMessageReceived = newICoreWebView2WebMessageReceivedEventHandler(e)
	e.permissionRequested = newICoreWebView2PermissionRequestedEventHandler(e)
	e.webResourceRequested = newICoreWebView2WebResourceRequestedEventHandler(e)
	e.acceleratorKeyPressed = newICoreWebView2AcceleratorKeyPressedEventHandler(e)
	e.navigationCompleted = newICoreWebView2NavigationCompletedEventHandler(e)
	e.processFailed = newICoreWebView2ProcessFailedEventHandler(e)
	e.navigationStarting = newICoreWebView2NavigationStartingEventHandler(e)
	e.permissions = make(map[CoreWebView2PermissionKind]CoreWebView2PermissionState)

	return e
}

func (e *Chromium) Embed(hwnd uintptr) bool {
	e.hwnd = hwnd

	dataPath := e.DataPath
	if dataPath == "" {
		currentExePath := make([]uint16, windows.MAX_PATH)
		_, err := windows.GetModuleFileName(windows.Handle(0), &currentExePath[0], windows.MAX_PATH)
		if err != nil {
			// What to do here?
			return false
		}
		currentExeName := filepath.Base(windows.UTF16ToString(currentExePath))
		dataPath = filepath.Join(os.Getenv("AppData"), currentExeName)
	}

	res, err := createCoreWebView2EnvironmentWithOptions(nil, windows.StringToUTF16Ptr(dataPath), 0, e.envCompleted)
	if err != nil {
		e.Errore = fmt.Sprintf("WebView2Loader: %v", err)
		log.Printf("Error calling Webview2Loader: %v", err)
		return false
	} else if res != 0 {
		e.Errore = fmt.Sprintf("CreateCoreWebView2EnvironmentWithOptions: %08x", res)
		log.Printf("Result: %08x", res)
		return false
	}
	// Tasso: si aspetta la risposta di WebView2 girando i messaggi, ma con una scadenza (prima
	// GetMessage senza limite: se WebView2 non rispondeva mai, Tasso Traduce restava bloccato).
	var fine time.Time
	if e.Scadenza > 0 {
		fine = time.Now().Add(e.Scadenza)
	}
	var msg w32.Msg
	for atomic.LoadUintptr(&e.inited) == 0 {
		if !fine.IsZero() && time.Now().After(fine) {
			atomic.StoreInt32(&e.abbandonato, 1)
			e.Errore = fmt.Sprintf("WebView2 non ha risposto entro %v", e.Scadenza)
			return false
		}
		// MWMO_INPUTAVAILABLE, QS_ALLINPUT, al massimo 100 ms per volta
		_, _, _ = w32.User32MsgWaitForMultipleObjectsEx.Call(0, 0, 100, 0x04FF, 0x4)
		for atomic.LoadUintptr(&e.inited) == 0 {
			r, _, _ := w32.User32PeekMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1) // PM_REMOVE
			if r == 0 {
				break
			}
			if msg.Message == w32.WMQuit {
				// il filo deve finire: rimetto il messaggio per il giro di Run e mi fermo
				_, _, _ = w32.User32PostQuitMessage.Call(msg.WParam)
				atomic.StoreInt32(&e.abbandonato, 1)
				e.Errore = "chiusura durante l'avvio di WebView2"
				return false
			}
			_, _, _ = w32.User32TranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
			_, _, _ = w32.User32DispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
		}
	}
	if e.Errore != "" || e.webview == nil {
		if e.Errore == "" {
			e.Errore = "WebView2 non ha creato la pagina"
		}
		return false
	}
	e.Init("window.external={invoke:s=>window.chrome.webview.postMessage(s)}")
	return true
}

func (e *Chromium) Navigate(url string) {
	u, err := windows.UTF16PtrFromString(url) // Tasso (G7-17): niente panic con un carattere NUL
	if err != nil || e.webview == nil {
		return
	}
	_, _, _ = e.webview.vtbl.Navigate.Call(
		uintptr(unsafe.Pointer(e.webview)),
		uintptr(unsafe.Pointer(u)),
	)
}

// ErroreNavigazione (Tasso, G7-1): l'HRESULT dell'ultima NavigateToString non riuscita (0 = bene).
// Il chiamante lo legge e lo scrive nel registro.
var ErroreNavigazione func(hr uint32)

func (e *Chromium) NavigateToString(htmlContent string) {
	h, err := windows.UTF16PtrFromString(htmlContent) // Tasso (G7-17)
	if err != nil || e.webview == nil {
		if ErroreNavigazione != nil {
			ErroreNavigazione(0x80070057) // E_INVALIDARG: la pagina non si è potuta mandare
		}
		return
	}
	hr, _, _ := e.webview.vtbl.NavigateToString.Call(
		uintptr(unsafe.Pointer(e.webview)),
		uintptr(unsafe.Pointer(h)),
	)
	// Tasso (G7-1): prima l'esito si buttava via (pagina troppo grande per WebView2 = finestra bianca muta)
	if int32(hr) < 0 && ErroreNavigazione != nil {
		ErroreNavigazione(uint32(hr))
	}
}

func (e *Chromium) Init(script string) {
	s, err := windows.UTF16PtrFromString(script) // Tasso (G7-17)
	if err != nil || e.webview == nil {
		return
	}
	_, _, _ = e.webview.vtbl.AddScriptToExecuteOnDocumentCreated.Call(
		uintptr(unsafe.Pointer(e.webview)),
		uintptr(unsafe.Pointer(s)),
		0,
	)
}

func (e *Chromium) Eval(script string) {
	_script, err := windows.UTF16PtrFromString(script)
	if err != nil || e.webview == nil {
		return // Tasso: uno script con un carattere NUL si scarta (prima log.Fatal chiudeva Tasso)
	}

	_, _, _ = e.webview.vtbl.ExecuteScript.Call(
		uintptr(unsafe.Pointer(e.webview)),
		uintptr(unsafe.Pointer(_script)),
		0,
	)
}

func (e *Chromium) Show() error {
	return e.controller.PutIsVisible(true)
}

func (e *Chromium) Hide() error {
	return e.controller.PutIsVisible(false)
}

// MettiVisibile (modifica di Tasso): dice a WebView2 se la pagina si vede. Con false (finestra
// ridotta a icona o nascosta vicino all'orologio) Chromium rallenta timer e animazioni, libera
// memoria e la pagina vede document.hidden = true. Prima che WebView2 sia pronto non fa niente.
func (e *Chromium) MettiVisibile(v bool) {
	if e == nil || e.controller == nil {
		return
	}
	_ = e.controller.PutIsVisible(v)
}

func (e *Chromium) QueryInterface(_, _ uintptr) uintptr {
	return 0
}

func (e *Chromium) AddRef() uintptr {
	return 1
}

func (e *Chromium) Release() uintptr {
	return 1
}

func (e *Chromium) EnvironmentCompleted(res uintptr, env *ICoreWebView2Environment) uintptr {
	if atomic.LoadInt32(&e.abbandonato) != 0 {
		return 0 // Embed ha già rinunciato (scadenza): niente controller su una finestra chiusa
	}
	// Tasso: l'HRESULT è a 32 bit (con int64 un errore come 0x8007139F sembrava positivo) e un
	// errore non chiude più tutto il programma: Embed restituisce false con il motivo.
	if int32(res) < 0 || env == nil {
		e.Errore = fmt.Sprintf("ambiente WebView2 non creato (%08x)", uint32(res))
		atomic.StoreUintptr(&e.inited, 1)
		return 0
	}
	_, _, _ = env.vtbl.AddRef.Call(uintptr(unsafe.Pointer(env)))
	e.environment = env

	r, _, _ := env.vtbl.CreateCoreWebView2Controller.Call(
		uintptr(unsafe.Pointer(env)),
		e.hwnd,
		uintptr(unsafe.Pointer(e.controllerCompleted)),
	)
	if int32(r) < 0 {
		e.Errore = fmt.Sprintf("controller WebView2 non creato (%08x)", uint32(r))
		atomic.StoreUintptr(&e.inited, 1)
	}
	return 0
}

func (e *Chromium) CreateCoreWebView2ControllerCompleted(res uintptr, controller *ICoreWebView2Controller) uintptr {
	if atomic.LoadInt32(&e.abbandonato) != 0 {
		return 0
	}
	if int32(res) < 0 || controller == nil {
		e.Errore = fmt.Sprintf("controller WebView2 non creato (%08x)", uint32(res))
		atomic.StoreUintptr(&e.inited, 1)
		return 0
	}
	_, _, _ = controller.vtbl.AddRef.Call(uintptr(unsafe.Pointer(controller)))
	e.controller = controller

	var token _EventRegistrationToken
	_, _, _ = controller.vtbl.GetCoreWebView2.Call(
		uintptr(unsafe.Pointer(controller)),
		uintptr(unsafe.Pointer(&e.webview)),
	)
	if e.webview == nil {
		e.Errore = "WebView2 non ha dato la pagina"
		atomic.StoreUintptr(&e.inited, 1)
		return 0
	}
	_, _, _ = e.webview.vtbl.AddRef.Call(
		uintptr(unsafe.Pointer(e.webview)),
	)
	_, _, _ = e.webview.vtbl.AddWebMessageReceived.Call(
		uintptr(unsafe.Pointer(e.webview)),
		uintptr(unsafe.Pointer(e.webMessageReceived)),
		uintptr(unsafe.Pointer(&token)),
	)
	_, _, _ = e.webview.vtbl.AddPermissionRequested.Call(
		uintptr(unsafe.Pointer(e.webview)),
		uintptr(unsafe.Pointer(e.permissionRequested)),
		uintptr(unsafe.Pointer(&token)),
	)
	_, _, _ = e.webview.vtbl.AddWebResourceRequested.Call(
		uintptr(unsafe.Pointer(e.webview)),
		uintptr(unsafe.Pointer(e.webResourceRequested)),
		uintptr(unsafe.Pointer(&token)),
	)
	_, _, _ = e.webview.vtbl.AddNavigationCompleted.Call(
		uintptr(unsafe.Pointer(e.webview)),
		uintptr(unsafe.Pointer(e.navigationCompleted)),
		uintptr(unsafe.Pointer(&token)),
	)

	_ = e.controller.AddAcceleratorKeyPressed(e.acceleratorKeyPressed, &token)
	_, _, _ = e.webview.vtbl.AddProcessFailed.Call( // Tasso: sapere se la pagina o il browser cadono
		uintptr(unsafe.Pointer(e.webview)),
		uintptr(unsafe.Pointer(e.processFailed)),
		uintptr(unsafe.Pointer(&token)),
	)
	_, _, _ = e.webview.vtbl.AddNavigationStarting.Call( // Tasso: annullare le navigazioni non volute
		uintptr(unsafe.Pointer(e.webview)),
		uintptr(unsafe.Pointer(e.navigationStarting)),
		uintptr(unsafe.Pointer(&token)),
	)

	atomic.StoreUintptr(&e.inited, 1)

	if e.focusOnInit {
		e.Focus()
	}

	return 0
}

func (e *Chromium) MessageReceived(sender *ICoreWebView2, args *iCoreWebView2WebMessageReceivedEventArgs) uintptr {
	var message *uint16
	_, _, _ = args.vtbl.TryGetWebMessageAsString.Call(
		uintptr(unsafe.Pointer(args)),
		uintptr(unsafe.Pointer(&message)),
	)
	if message == nil {
		return 0
	}
	if e.MessageCallback != nil {
		e.MessageCallback(w32.Utf16PtrToString(message))
	}
	// Tasso (G7-4): niente più PostWebMessageAsString che rimandava ogni messaggio alla pagina
	// (nessuna pagina lo ascolta): un passaggio in meno a ogni chiamata, anche in partita.
	windows.CoTaskMemFree(unsafe.Pointer(message))
	return 0
}

func (e *Chromium) SetPermission(kind CoreWebView2PermissionKind, state CoreWebView2PermissionState) {
	e.permissions[kind] = state
}

func (e *Chromium) SetGlobalPermission(state CoreWebView2PermissionState) {
	e.globalPermission = &state
}

func (e *Chromium) PermissionRequested(_ *ICoreWebView2, args *iCoreWebView2PermissionRequestedEventArgs) uintptr {
	var kind CoreWebView2PermissionKind
	_, _, _ = args.vtbl.GetPermissionKind.Call( // Tasso (G7-3): il puntatore, non il valore (prima il divieto non valeva mai)
		uintptr(unsafe.Pointer(args)),
		uintptr(unsafe.Pointer(&kind)),
	)
	var result CoreWebView2PermissionState
	if e.globalPermission != nil {
		result = *e.globalPermission
	} else {
		var ok bool
		result, ok = e.permissions[kind]
		if !ok {
			result = CoreWebView2PermissionStateDefault
		}
	}
	_, _, _ = args.vtbl.PutState.Call(
		uintptr(unsafe.Pointer(args)),
		uintptr(result),
	)
	return 0
}

func (e *Chromium) WebResourceRequested(sender *ICoreWebView2, args *ICoreWebView2WebResourceRequestedEventArgs) uintptr {
	req, err := args.GetRequest()
	if err != nil {
		log.Printf("WebResourceRequested: %v", err) // Tasso: niente log.Fatal
		return 0
	}
	if e.WebResourceRequestedCallback != nil {
		e.WebResourceRequestedCallback(req, args)
	}
	return 0
}

func (e *Chromium) AddWebResourceRequestedFilter(filter string, ctx COREWEBVIEW2_WEB_RESOURCE_CONTEXT) {
	if e.webview == nil {
		return
	}
	err := e.webview.AddWebResourceRequestedFilter(filter, ctx)
	if err != nil {
		log.Printf("AddWebResourceRequestedFilter: %v", err) // Tasso: niente log.Fatal
	}
}

func (e *Chromium) Environment() *ICoreWebView2Environment {
	return e.environment
}

// AcceleratorKeyPressed is called when an accelerator key is pressed.
// If the AcceleratorKeyCallback method has been set, it will defer handling of the keypress
// to the callback. That callback returns a bool indicating if the event was handled.
func (e *Chromium) AcceleratorKeyPressed(sender *ICoreWebView2Controller, args *ICoreWebView2AcceleratorKeyPressedEventArgs) uintptr {
	if e.AcceleratorKeyCallback == nil {
		return 0
	}
	eventKind, _ := args.GetKeyEventKind()
	if eventKind == COREWEBVIEW2_KEY_EVENT_KIND_KEY_DOWN ||
		eventKind == COREWEBVIEW2_KEY_EVENT_KIND_SYSTEM_KEY_DOWN {
		virtualKey, _ := args.GetVirtualKey()
		status, _ := args.GetPhysicalKeyStatus()
		if status.WasKeyDown == 0 {
			_ = args.PutHandled(e.AcceleratorKeyCallback(virtualKey))
			return 0
		}
	}
	_ = args.PutHandled(false)
	return 0
}

func (e *Chromium) GetSettings() (*ICoreWebViewSettings, error) {
	return e.webview.GetSettings()
}

func (e *Chromium) GetController() *ICoreWebView2Controller {
	return e.controller
}

func boolToInt(input bool) int {
	if input {
		return 1
	}
	return 0
}

func (e *Chromium) NavigationCompleted(sender *ICoreWebView2, args *ICoreWebView2NavigationCompletedEventArgs) uintptr {
	if e.NavigationCompletedCallback != nil {
		e.NavigationCompletedCallback(sender, args)
	}
	return 0
}

func (e *Chromium) NotifyParentWindowPositionChanged() error {
	//It looks like the wndproc function is called before the controller initialization is complete.
	//Because of this the controller is nil
	if e.controller == nil {
		return nil
	}
	return e.controller.NotifyParentWindowPositionChanged()
}

func (e *Chromium) Focus() {
	if e.controller == nil {
		e.focusOnInit = true
		return
	}
	_ = e.controller.MoveFocus(COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC)
}

// ProcessFailed (Tasso): un processo di WebView2 è caduto.
// NavigationStarting (Tasso): chiede a NavigationStartingCallback se la navigazione si fa.
func (e *Chromium) NavigationStarting(sender *ICoreWebView2, args *ICoreWebView2NavigationStartingEventArgs) uintptr {
	if args == nil || e.NavigationStartingCallback == nil {
		return 0
	}
	if !e.NavigationStartingCallback(args.Uri()) {
		args.Annulla()
	}
	return 0
}

func (e *Chromium) ProcessFailed(sender *ICoreWebView2, args *ICoreWebView2ProcessFailedEventArgs) uintptr {
	var tipo uint32
	if args != nil {
		_, _, _ = args.vtbl.GetProcessFailedKind.Call(uintptr(unsafe.Pointer(args)), uintptr(unsafe.Pointer(&tipo)))
	}
	if e.ProcessFailedCallback != nil {
		e.ProcessFailedCallback(tipo)
	}
	return 0
}

// limiti (modifica di Tasso): dove sta la pagina dentro la finestra. Di solito tutta la finestra;
// per l'isola il rettangolo fisso scelto dal programma (anche fuori dalla finestra: si vede solo
// la parte dentro).
func (e *Chromium) limiti() w32.Rect {
	if e.VistaSu {
		return e.Vista
	}
	var bounds w32.Rect
	_, _, _ = w32.User32GetClientRect.Call(e.hwnd, uintptr(unsafe.Pointer(&bounds)))
	return bounds
}
