//go:build windows
// +build windows

package edge

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/jchv/go-webview2/internal/w32"
	"golang.org/x/sys/windows"
)

type Chromium struct {
	hwnd                  uintptr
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

	environment *ICoreWebView2Environment

	// Settings
	DataPath string

	// Errore: modifica di Tasso, perché la creazione di WebView2 non è riuscita (nil = riuscita).
	Errore error

	// Modifiche di Tasso (fix WebView2 3.3.2): Scadenza = quanto aspettare al massimo che WebView2
	// crei ambiente e controller (0 = senza limite, come prima). Controllo, se c'è, viene chiamata
	// circa ogni mezzo secondo mentre si aspetta: un errore ferma subito l'attesa (per esempio una
	// finestra d'errore di Edge già comparsa). abbandonato: Embed ha rinunciato, le risposte di
	// WebView2 che arrivano dopo si ignorano.
	Scadenza    time.Duration
	Controllo   func() error
	abbandonato int32

	// permissions
	permissions      map[CoreWebView2PermissionKind]CoreWebView2PermissionState
	globalPermission *CoreWebView2PermissionState

	// Callbacks
	MessageCallback              func(string)
	WebResourceRequestedCallback func(request *ICoreWebView2WebResourceRequest, args *ICoreWebView2WebResourceRequestedEventArgs)
	NavigationCompletedCallback  func(sender *ICoreWebView2, args *ICoreWebView2NavigationCompletedEventArgs)
	AcceleratorKeyCallback       func(uint) bool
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
		e.Errore = fmt.Errorf("WebView2Loader: %v", err) // modifica di Tasso: il motivo per il diario
		log.Printf("Error calling Webview2Loader: %v", err)
		return false
	} else if res != 0 {
		e.Errore = fmt.Errorf("CreateCoreWebView2EnvironmentWithOptions: %08x", uint32(res)) // modifica di Tasso
		log.Printf("Result: %08x", res)
		return false
	}
	// Modifica di Tasso (fix WebView2 3.3.2): prima GetMessage senza limite. Se WebView2 non
	// rispondeva mai (cartella dei dati non scrivibile: Edge mostra un errore e non va avanti)
	// la finestra restava nera per sempre. Ora si girano i messaggi con una scadenza.
	var fine time.Time
	if e.Scadenza > 0 {
		fine = time.Now().Add(e.Scadenza)
	}
	prossimoControllo := time.Now().Add(500 * time.Millisecond)
	var msg w32.Msg
	for atomic.LoadUintptr(&e.inited) == 0 {
		if !fine.IsZero() && time.Now().After(fine) {
			e.abbandona(fmt.Errorf("WebView2 non ha risposto entro %v", e.Scadenza))
			return false
		}
		if e.Controllo != nil && time.Now().After(prossimoControllo) {
			prossimoControllo = time.Now().Add(500 * time.Millisecond)
			if err := e.Controllo(); err != nil {
				e.abbandona(err)
				return false
			}
		}
		// QS_ALLINPUT, MWMO_INPUTAVAILABLE, al massimo 100 ms per volta
		_, _, _ = user32MsgWait.Call(0, 0, 100, 0x04FF, 0x4)
		for atomic.LoadUintptr(&e.inited) == 0 {
			r, _, _ := user32Peek.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1) // PM_REMOVE
			if r == 0 {
				break
			}
			if msg.Message == w32.WMQuit {
				// il filo deve finire: rimetto il messaggio per chi gira dopo e mi fermo
				_, _, _ = w32.User32PostQuitMessage.Call(msg.WParam)
				e.abbandona(fmt.Errorf("chiusura durante l'avvio di WebView2"))
				return false
			}
			_, _, _ = w32.User32TranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
			_, _, _ = w32.User32DispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
		}
	}
	if e.Errore != nil || e.webview == nil {
		if e.Errore != nil {
			log.Printf("%v", e.Errore)
		}
		return false // modifica di Tasso: ambiente o controller non creati
	}
	e.Init("window.external={invoke:s=>window.chrome.webview.postMessage(s)}")
	return true
}

// Modifica di Tasso (fix WebView2 3.3.2): funzioni di Windows per l'attesa con scadenza di Embed.
var (
	user32Edge    = windows.NewLazySystemDLL("user32.dll")
	user32MsgWait = user32Edge.NewProc("MsgWaitForMultipleObjectsEx")
	user32Peek    = user32Edge.NewProc("PeekMessageW")
)

// abbandonati: le WebView2 a cui Embed ha rinunciato. WebView2 tiene i loro gestori (handler) e
// potrebbe chiamarli più tardi: restano qui, così Go non libera la memoria che Windows usa ancora.
var (
	abbandonatiMu sync.Mutex
	abbandonati   []*Chromium
)

// abbandona: Embed rinuncia (scadenza, controllo, chiusura). Le risposte che arrivano dopo si
// ignorano e un controller arrivato tardi si chiude (vedi CreateCoreWebView2ControllerCompleted).
func (e *Chromium) abbandona(err error) {
	atomic.StoreInt32(&e.abbandonato, 1)
	e.Errore = err
	log.Printf("%v", err)
	abbandonatiMu.Lock()
	abbandonati = append(abbandonati, e)
	abbandonatiMu.Unlock()
}

func (e *Chromium) Navigate(url string) {
	_, _, _ = e.webview.vtbl.Navigate.Call(
		uintptr(unsafe.Pointer(e.webview)),
		uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(url))),
	)
}

func (e *Chromium) NavigateToString(htmlContent string) {
	_, _, _ = e.webview.vtbl.NavigateToString.Call(
		uintptr(unsafe.Pointer(e.webview)),
		uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(htmlContent))),
	)
}

func (e *Chromium) Init(script string) {
	_, _, _ = e.webview.vtbl.AddScriptToExecuteOnDocumentCreated.Call(
		uintptr(unsafe.Pointer(e.webview)),
		uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(script))),
		0,
	)
}

func (e *Chromium) Eval(script string) {
	_script, err := windows.UTF16PtrFromString(script)
	if err != nil {
		log.Printf("script con un carattere nullo, non eseguito: %v", err) // modifica di Tasso
		return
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
		return 0 // modifica di Tasso: Embed ha già rinunciato, niente controller su una finestra chiusa
	}
	// modifica di Tasso: l'HRESULT è a 32 bit (con int64 un errore come 0x80070005 sembrava positivo)
	if int32(res) < 0 || env == nil {
		// modifica di Tasso: niente log.Fatalf (chiudeva il programma senza dire niente).
		// Embed restituisce false e chi chiama va avanti senza finestra.
		e.Errore = fmt.Errorf("creazione dell'ambiente WebView2 non riuscita: %08x", uint32(res))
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
		// modifica di Tasso: il controller non parte nemmeno, Embed non deve aspettare per niente
		e.Errore = fmt.Errorf("creazione del controller WebView2 non riuscita: %08x", uint32(r))
		atomic.StoreUintptr(&e.inited, 1)
	}
	return 0
}

func (e *Chromium) CreateCoreWebView2ControllerCompleted(res uintptr, controller *ICoreWebView2Controller) uintptr {
	if atomic.LoadInt32(&e.abbandonato) != 0 {
		// modifica di Tasso: arrivato dopo che Embed ha rinunciato: lo chiudo e basta
		if int32(res) >= 0 && controller != nil {
			_, _, _ = controller.vtbl.Close.Call(uintptr(unsafe.Pointer(controller)))
		}
		return 0
	}
	if int32(res) < 0 || controller == nil {
		e.Errore = fmt.Errorf("creazione del controller WebView2 non riuscita: %08x", uint32(res)) // modifica di Tasso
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
		e.Errore = fmt.Errorf("WebView2 non ha dato la pagina") // modifica di Tasso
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
	if e.MessageCallback != nil {
		e.MessageCallback(w32.Utf16PtrToString(message))
	}
	_, _, _ = sender.vtbl.PostWebMessageAsString.Call(
		uintptr(unsafe.Pointer(sender)),
		uintptr(unsafe.Pointer(message)),
	)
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
	_, _, _ = args.vtbl.GetPermissionKind.Call(
		uintptr(unsafe.Pointer(args)),
		uintptr(kind),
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
		log.Printf("richiesta WebView2 non letta: %v", err) // modifica di Tasso
		return 0
	}
	if e.WebResourceRequestedCallback != nil {
		e.WebResourceRequestedCallback(req, args)
	}
	return 0
}

func (e *Chromium) AddWebResourceRequestedFilter(filter string, ctx COREWEBVIEW2_WEB_RESOURCE_CONTEXT) {
	err := e.webview.AddWebResourceRequestedFilter(filter, ctx)
	if err != nil {
		log.Printf("filtro WebView2 non aggiunto: %v", err) // modifica di Tasso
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
		if !status.WasKeyDown {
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
