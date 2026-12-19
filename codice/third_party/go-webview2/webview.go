//go:build windows
// +build windows

package webview2

import (
	"encoding/json"
	"errors"
	"log"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/jchv/go-webview2/internal/w32"
	"github.com/jchv/go-webview2/pkg/edge"

	"fmt"
	"golang.org/x/sys/windows"
	"runtime/debug"
)

var (
	windowContext     = map[uintptr]interface{}{}
	windowContextSync sync.RWMutex
)

func getWindowContext(wnd uintptr) interface{} {
	windowContextSync.RLock()
	defer windowContextSync.RUnlock()
	return windowContext[wnd]
}

func setWindowContext(wnd uintptr, data interface{}) {
	windowContextSync.Lock()
	defer windowContextSync.Unlock()
	windowContext[wnd] = data
}

type browser interface {
	Embed(hwnd uintptr) bool
	Resize()
	Navigate(url string)
	NavigateToString(htmlContent string)
	Init(script string)
	Eval(script string)
	NotifyParentWindowPositionChanged() error
	Focus()
}

type webview struct {
	hwnd       uintptr
	mainthread uintptr
	browser    browser
	autofocus  bool
	maxsz      w32.Point
	minsz      w32.Point
	m          sync.Mutex
	bindings   map[string]interface{}
	dispatchq  []func()
	// La coda delle chiamate dei pulsanti (modifica di Tasso, vedi msgcb e lavoraCoda).
	codaMu     sync.Mutex
	codaLista  []rpcMessage
	codaEvento windows.Handle // segnala al filo della coda che è arrivata una chiamata (o che deve chiudere)
	codaAvvio  bool           // il filo della coda è partito
	codaChiusa bool           // la WebView è stata chiusa: niente più chiamate, il filo esce
	// Modifica di Tasso: 1 dopo Destroy(), così la chiusura chiesta dal programma non passa da ChiusuraHook.
	chiusuraVera int32
	fuori        bool // modifica di Tasso: finestra di lavoro fuori dallo schermo (vedi FuoriSchermo)
	barra        bool // modifica di Tasso: finestra della barra laterale (vedi Barra)
	attivabile   int32 // modifica di Tasso: 1 = la barra può prendere la tastiera (vedi PermettiFuoco)
	// Modifica di Tasso (blocco al primo avvio): le risposte per la pagina (Dispatch) vanno alla
	// finestra, non al filo, e un timer le svuota comunque ogni 250 ms (vedi svuotaDispatch).
	dispatchPronto int32 // 1 = finestra e WebView pronte: Dispatch usa PostMessage alla finestra
	svuotando      int32 // 1 = svuotaDispatch sta già girando (niente rientri)
	nascostaPagina int32 // modifica di Tasso: 1 = WebView2 sa che la pagina non si vede (finestra_tasso.go)
	erroreBarra    atomic.Value // P95: esito dell'ultimo vetro/fondo trasparente della barra ("" = bene)
}

// idTimerDispatch: il timer della finestra che svuota la coda di Dispatch (modifica di Tasso).
const idTimerDispatch = 0x7A55

// LentaHook (modifica di Tasso): se c'è, riceve il nome delle chiamate in coda che durano più di
// 5 secondi (finita=false mentre è ancora ferma, finita=true quando ha finito, con la durata).
// Una coda ferma lascia così una traccia nei registri.
var LentaHook func(method string, durata time.Duration, finita bool)

// Funzioni di Windows per far girare i messaggi nel filo della coda (non sono in internal/w32).
var (
	user32Coda                      = windows.NewLazySystemDLL("user32.dll")
	user32MsgWaitForMultipleObjects = user32Coda.NewProc("MsgWaitForMultipleObjectsEx")
	user32PeekMessageW              = user32Coda.NewProc("PeekMessageW")
	user32SetTimer                  = user32Coda.NewProc("SetTimer")
	user32KillTimer                 = user32Coda.NewProc("KillTimer")
)

// SuFinestra: funzioni legate con Bind che devono girare nel filo della finestra (aprono
// finestre di Windows come "Scegli un file", che vogliono quel filo). Modifica di Tasso.
var SuFinestra = map[string]bool{}

// Subito: funzioni veloci e di sola lettura (es. "Ferma", "sta lavorando?", i numeri dal vivo) che
// girano subito in un filo tutto loro, senza aspettare in coda dietro un lavoro lento.
// Modifica di Tasso: si impostano prima di aprire la pagina, come SuFinestra.
var Subito = map[string]bool{}

var _ = 0 // (SetLayeredWindowAttributes non serve più: WebView2 non funziona in una finestra LAYERED)

type WindowOptions struct {
	Title  string
	Width  uint
	Height uint
	IconId uint
	Center bool
	// FuoriSchermo (modifica di Tasso): finestra di lavoro che non si vede e non si tocca. Nasce
	// già fuori dallo schermo, con lo stile normale (WS_OVERLAPPEDWINDOW: con WS_POPUP o LAYERED
	// WebView2 non partiva), senza pulsante nella barra (TOOLWINDOW), senza prendere il fuoco
	// (NOACTIVATE, SW_SHOWNOACTIVATE, niente SetFocus), esclusa dalle catture, e si rimette fuori
	// se Windows la riporta su uno schermo (monitor aggiunto, risoluzione o DPI cambiati).
	// Classe di finestra a parte: la X e la chiusura della finestra principale non la riguardano.
	FuoriSchermo bool
	// Barra (modifica di Tasso, 3.3, Tasso Dock): finestra della barra laterale. Senza bordi
	// (WS_POPUP dopo la nascita, così WebView2 parte come nelle finestre normali), sempre in primo
	// piano (TOPMOST), senza pulsante nella barra e in Alt+Tab (TOOLWINDOW), non prende mai il fuoco
	// (NOACTIVATE e MA_NOACTIVATE al clic: il gioco resta attivo), NON esclusa dalle catture (è il
	// segno che gli anti-cheat cercano negli overlay dei trucchi), con lo sfondo trasparente (pagina senza colore di fondo + vetro di DWM su tutta
	// la finestra): si vede solo quello che la pagina disegna. Classe di finestra a parte.
	Barra bool
	// Ridotta (modifica di Tasso): nasce già ridotta a icona e senza prendere il fuoco (avvio con
	// --min: Avvio con Windows, pulizia programmata). Prima si mostrava vuota e attiva per tutto
	// l'avvio di WebView2 e solo dopo si riduceva: i tasti premuti intanto finivano lì.
	Ridotta bool
}

type WebViewOptions struct {
	Window unsafe.Pointer
	Debug  bool

	// DataPath specifies the datapath for the WebView2 runtime to use for the
	// browser instance.
	DataPath string

	// AutoFocus will try to keep the WebView2 widget focused when the window
	// is focused.
	AutoFocus bool

	// WindowOptions customizes the window that is created to embed the
	// WebView2 widget.
	WindowOptions WindowOptions

	// ScadenzaAvvio (modifica di Tasso): quanto aspettare al massimo che WebView2 crei ambiente
	// e controller. 0 = senza limite (come la libreria originale).
	ScadenzaAvvio time.Duration
}

// ultimoErrore (modifica di Tasso): perché l'ultima NewWithOptions ha restituito nil.
var ultimoErrore atomic.Value

// SuErroreNavigazione (Tasso, G7-1): f riceve l'HRESULT quando WebView2 rifiuta la pagina data con
// SetHtml (per esempio una pagina oltre i 2 MB): prima la finestra restava bianca senza una riga.
func SuErroreNavigazione(f func(hr uint32)) { edge.ErroreNavigazione = f }

// UltimoErrore: il motivo dell'ultima WebView non creata ("" se nessuno).
func UltimoErrore() string { s, _ := ultimoErrore.Load().(string); return s }

// SuProcessoCaduto (modifica di Tasso): f viene chiamata nel filo della finestra quando un
// processo di WebView2 cade (tipo 0: browser; 1: pagina; 2: pagina bloccata; altri: secondari).
func SuProcessoCaduto(v WebView, f func(tipo uint32)) {
	if w, ok := v.(*webview); ok {
		if c, ok := w.browser.(*edge.Chromium); ok {
			c.ProcessFailedCallback = f
		}
	}
}

// New creates a new webview in a new window.
func New(debug bool) WebView { return NewWithOptions(WebViewOptions{Debug: debug}) }

// NewWindow creates a new webview using an existing window.
//
// Deprecated: Use NewWithOptions.
func NewWindow(debug bool, window unsafe.Pointer) WebView {
	return NewWithOptions(WebViewOptions{Debug: debug, Window: window})
}

// NewWithOptions creates a new webview using the provided options.
func NewWithOptions(options WebViewOptions) WebView {
	w := &webview{}
	w.bindings = map[string]interface{}{}
	w.autofocus = options.AutoFocus

	chromium := edge.NewChromium()
	chromium.MessageCallback = w.msgcb
	chromium.DataPath = options.DataPath
	chromium.Scadenza = options.ScadenzaAvvio
	// Tasso (G7-3/G8-N3): le pagine di Tasso non usano appunti in lettura, microfono, webcam, posizione,
	// notifiche del browser né sensori: si negano tutti (prima il divieto non funzionava mai).
	for _, k := range []edge.CoreWebView2PermissionKind{edge.CoreWebView2PermissionKindClipboardRead,
		edge.CoreWebView2PermissionKindMicrophone, edge.CoreWebView2PermissionKindCamera,
		edge.CoreWebView2PermissionKindGeolocation, edge.CoreWebView2PermissionKindNotifications,
		edge.CoreWebView2PermissionKindOtherSensors} {
		chromium.SetPermission(k, edge.CoreWebView2PermissionStateDeny)
	}

	w.browser = chromium
	w.mainthread, _, _ = w32.Kernel32GetCurrentThreadID.Call()
	ultimoErrore.Store("")
	if !w.CreateWithOptions(options.WindowOptions) {
		e := chromium.Errore
		if e == "" {
			e = "WebView2 non è partito"
		}
		ultimoErrore.Store(e)
		w.chiudiFinestraFallita()
		return nil
	}

	// Tasso: niente log.Fatal (chiudeva tutto il programma): senza impostazioni la WebView non
	// si usa e si restituisce nil con il motivo.
	settings, err := chromium.GetSettings()
	if err != nil || settings == nil {
		ultimoErrore.Store(fmt.Sprintf("impostazioni di WebView2: %v", err))
		w.chiudiFinestraFallita()
		return nil
	}
	// disable context menu
	_ = settings.PutAreDefaultContextMenusEnabled(options.Debug)
	// disable developer tools
	_ = settings.PutAreDevToolsEnabled(options.Debug)
	// Tasso: niente tasti da browser (F5/Ctrl+R ricarica e lascia la pagina bianca, Ctrl+F, Ctrl+P,
	// Alt+Freccia sinistra, zoom da tastiera). Secondo Microsoft restano attivi i tasti di modifica
	// del testo (Ctrl+C, Ctrl+V, Ctrl+X, Ctrl+A, Ctrl+Z) e di movimento (Home, Fine, Pagina su/giù).
	// Niente zoom con Ctrl+rotellina (Indietro bloccato in JS con popstate). Senza log.Fatal:
	// una versione vecchia di WebView2 che non li conosce non deve impedire a Tasso di aprirsi.
	if !options.Debug {
		_ = settings.PutAreBrowserAcceleratorKeysEnabled(false)
		_ = settings.PutIsZoomControlEnabled(false)
	}
	// Tasso (contrario-09): niente compilazione automatica né password salvate da WebView2
	settings.SpegniCompilazioneAutomatica()

	return w
}

type rpcMessage struct {
	ID     int               `json:"id"`
	Method string            `json:"method"`
	Params []json.RawMessage `json:"params"`
}

func jsString(v interface{}) string { b, _ := json.Marshal(v); return string(b) }

// msgcb: modifica di Tasso. Prima ogni pulsante girava nel filo della finestra: se il lavoro
// durava (leggere un file, chiedere qualcosa a Windows) la finestra restava ferma e Tasso
// sembrava lento ad aprirsi o bloccato. Ora le chiamate girano in un filo a parte, una alla
// volta e nell'ordine in cui arrivano (come prima), e la finestra resta sempre libera.
// Le risposte tornano alla pagina con Dispatch, come prima.
func (w *webview) msgcb(msg string) {
	d := rpcMessage{}
	if err := json.Unmarshal([]byte(msg), &d); err != nil {
		log.Printf("invalid RPC message: %v", err)
		return
	}
	if SuFinestra[d.Method] {
		w.rispondi(d)
		return
	}
	if Subito[d.Method] {
		go w.rispondiSicuro(d)
		return
	}
	w.codaMu.Lock()
	defer w.codaMu.Unlock()
	if w.codaChiusa {
		return // la finestra è chiusa: nessuno aspetta più la risposta
	}
	if !w.codaAvvio {
		ev, err := windows.CreateEvent(nil, 0, 0, nil) // si azzera da solo quando il filo si sveglia
		if err != nil {
			// Caso rarissimo: senza evento non posso svegliare il filo. Rispondo in un filo a parte,
			// meglio che lasciare il pulsante senza risposta.
			go w.rispondiSicuro(d)
			return
		}
		w.codaEvento = ev
		w.codaAvvio = true
		go w.lavoraCoda()
	}
	w.codaLista = append(w.codaLista, d)
	_ = windows.SetEvent(w.codaEvento)
}

// chiudiCoda: la WebView è stata chiusa: la coda non accetta più chiamate e il suo filo esce.
func (w *webview) chiudiCoda() {
	w.codaMu.Lock()
	defer w.codaMu.Unlock()
	if w.codaChiusa {
		return
	}
	w.codaChiusa = true
	w.codaLista = nil
	if w.codaAvvio {
		_ = windows.SetEvent(w.codaEvento) // sveglio il filo, che vede la coda chiusa ed esce
	}
}

// prossimaChiamata: la prima chiamata in coda. fine = la coda è chiusa e il filo deve uscire.
func (w *webview) prossimaChiamata() (d rpcMessage, ok, fine bool) {
	w.codaMu.Lock()
	defer w.codaMu.Unlock()
	if w.codaChiusa {
		return d, false, true
	}
	if len(w.codaLista) == 0 {
		return d, false, false
	}
	d = w.codaLista[0]
	w.codaLista[0] = rpcMessage{}
	w.codaLista = w.codaLista[1:]
	if len(w.codaLista) == 0 {
		w.codaLista = nil // libero la memoria della lista vecchia
	}
	return d, true, false
}

// lavoraCoda: il filo dove girano, una alla volta e nell'ordine di arrivo, le chiamate dei pulsanti.
// Molte usano COM (WMI, Esplora file, collegamenti), che va preparato per il filo: il filo resta
// sempre lo stesso (LockOSThread) e COM si prepara una volta sola, come nel filo della finestra.
// Un filo con COM "a filo singolo" deve far girare i messaggi di Windows (COM li usa per le sue
// chiamate e per le finestre nascoste che crea): quando non c'è niente da fare aspetto con
// MsgWaitForMultipleObjectsEx sia una nuova chiamata sia un messaggio, e servo i messaggi.
func (w *webview) lavoraCoda() {
	runtime.LockOSThread()
	comOK := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED) == nil
	defer func() {
		if comOK {
			windows.CoUninitialize()
		}
		w.codaMu.Lock()
		_ = windows.CloseHandle(w.codaEvento)
		w.codaEvento = 0
		w.codaMu.Unlock()
		runtime.UnlockOSThread()
	}()
	const (
		qsAllInput         = 0x04FF // QS_ALLINPUT
		mwmoInputAvailable = 0x0004 // MWMO_INPUTAVAILABLE: si sveglia anche per messaggi già visti ma non ancora tolti
		attesaInfinita     = 0xFFFFFFFF
	)
	for {
		pompaMessaggi()
		d, ok, fine := w.prossimaChiamata()
		if fine {
			return
		}
		if ok {
			w.rispondiSegnata(d)
			continue
		}
		ev := w.codaEvento
		_, _, _ = user32MsgWaitForMultipleObjects.Call(1, uintptr(unsafe.Pointer(&ev)), attesaInfinita, qsAllInput, mwmoInputAvailable)
	}
}

// pompaMessaggi: serve i messaggi di Windows arrivati al filo della coda, senza aspettare.
func pompaMessaggi() {
	const pmRemove = 0x0001
	var msg w32.Msg
	for i := 0; i < 1000; i++ { // un limite, per non restare qui se arrivano messaggi senza sosta
		r, _, _ := user32PeekMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, pmRemove)
		if r == 0 {
			return
		}
		if msg.Message == w32.WMQuit {
			continue // la chiusura di Tasso passa dal filo della finestra, non da qui
		}
		_, _, _ = w32.User32TranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		_, _, _ = w32.User32DispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

// rispondiSegnata: come rispondiSicuro, ma una chiamata che dura più di 5 secondi finisce nei
// registri con il suo nome (LentaHook), anche se non finisce mai (modifica di Tasso).
func (w *webview) rispondiSegnata(d rpcMessage) {
	if LentaHook == nil {
		w.rispondiSicuro(d)
		return
	}
	t0 := time.Now()
	var lenta atomic.Bool
	t := time.AfterFunc(5*time.Second, func() {
		lenta.Store(true)
		LentaHook(d.Method, time.Since(t0), false)
	})
	w.rispondiSicuro(d)
	t.Stop()
	if lenta.Load() {
		LentaHook(d.Method, time.Since(t0), true)
	}
}

// rispondiSicuro: come rispondi, ma un errore grave non ferma la coda (le altre chiamate continuano).
func (w *webview) rispondiSicuro(d rpcMessage) {
	defer func() {
		if r := recover(); r != nil {
			if PanicHook != nil {
				PanicHook(d.Method, r, debug.Stack())
			}
			// la pagina aspetta ancora la risposta: la chiamata si chiude con un errore, così niente
			// resta "in caricamento" per sempre (modifica di Tasso). Se il panic è nato dentro Dispatch
			// o Eval, rispondere qui non deve causarne un altro.
			id := strconv.Itoa(d.ID)
			func() {
				defer func() { _ = recover() }()
				w.Dispatch(func() {
					w.Eval("window._rpc[" + id + "] && (window._rpc[" + id + "].reject('errore interno'), delete window._rpc[" + id + "])")
				})
			}()
		}
	}()
	w.rispondi(d)
}

func (w *webview) rispondi(d rpcMessage) {
	id := strconv.Itoa(d.ID)
	if res, err := w.callbinding(d); err != nil {
		w.Dispatch(func() {
			w.Eval("window._rpc[" + id + "].reject(" + jsString(err.Error()) + "); delete window._rpc[" + id + "]")
		})
	} else if b, err := json.Marshal(res); err != nil {
		w.Dispatch(func() {
			w.Eval("window._rpc[" + id + "].reject(" + jsString(err.Error()) + "); delete window._rpc[" + id + "]")
		})
	} else {
		w.Dispatch(func() {
			w.Eval("window._rpc[" + id + "].resolve(" + string(b) + "); delete window._rpc[" + id + "]")
		})
	}
}

// PanicHook, se impostato, riceve gli errori gravi (panic) di una funzione legata con Bind.
// Modifica di Tasso: un errore in un solo pulsante non deve chiudere tutto il programma.
var PanicHook func(method string, r interface{}, stack []byte)

// ChiusuraHook: modifica di Tasso. Se c'è e risponde true, la X della finestra (WM_CLOSE: X, Alt+F4,
// "Chiudi finestra" della barra) non chiude il programma: ci pensa la funzione (Tasso nasconde la
// finestra nell'icona vicino all'orologio). Gira nel filo della finestra: deve essere veloce.
// Destroy() chiude sempre davvero, senza chiedere.
var ChiusuraHook func() bool

func (w *webview) callbinding(d rpcMessage) (res0 interface{}, err0 error) {
	defer func() {
		if r := recover(); r != nil {
			if PanicHook != nil {
				PanicHook(d.Method, r, debug.Stack())
			}
			res0, err0 = nil, fmt.Errorf("errore interno in %s", d.Method)
		}
	}()
	w.m.Lock()
	f, ok := w.bindings[d.Method]
	w.m.Unlock()
	if !ok {
		return nil, nil
	}

	v := reflect.ValueOf(f)
	isVariadic := v.Type().IsVariadic()
	numIn := v.Type().NumIn()
	if (isVariadic && len(d.Params) < numIn-1) || (!isVariadic && len(d.Params) != numIn) {
		return nil, errors.New("function arguments mismatch")
	}
	args := []reflect.Value{}
	for i := range d.Params {
		var arg reflect.Value
		if isVariadic && i >= numIn-1 {
			arg = reflect.New(v.Type().In(numIn - 1).Elem())
		} else {
			arg = reflect.New(v.Type().In(i))
		}
		if err := json.Unmarshal(d.Params[i], arg.Interface()); err != nil {
			return nil, err
		}
		args = append(args, arg.Elem())
	}

	errorType := reflect.TypeOf((*error)(nil)).Elem()
	res := v.Call(args)
	switch len(res) {
	case 0:
		// No results from the function, just return nil
		return nil, nil

	case 1:
		// One result may be a value, or an error
		if res[0].Type().Implements(errorType) {
			if res[0].Interface() != nil {
				return nil, res[0].Interface().(error)
			}
			return nil, nil
		}
		return res[0].Interface(), nil

	case 2:
		// Two results: first one is value, second is error
		if !res[1].Type().Implements(errorType) {
			return nil, errors.New("second return value must be an error")
		}
		if res[1].Interface() == nil {
			return res[0].Interface(), nil
		}
		return res[0].Interface(), res[1].Interface().(error)

	default:
		return nil, errors.New("unexpected number of return values")
	}
}

func wndproc(hwnd, msg, wp, lp uintptr) uintptr {
	if w, ok := getWindowContext(hwnd).(*webview); ok {
		switch msg {
		case w32.WMMove, w32.WMMoving:
			_ = w.browser.NotifyParentWindowPositionChanged()
			if w.barra && msg == w32.WMMove {
				// Modifica di Tasso (isola): la finestra si è spostata; la pagina resta ferma sullo
				// schermo (VistaBarra), nello stesso giro in cui la finestra si muove
				w.browser.Resize()
			}
		case w32.WMNCLButtonDown:
			_, _, _ = w32.User32SetFocus.Call(w.hwnd)
			r, _, _ := w32.User32DefWindowProcW.Call(hwnd, msg, wp, lp)
			return r
		case w32.WMSize:
			// Modifica di Tasso: ridotta a icona la pagina non si vede (SIZE_MINIMIZED = 1); ripristinata
			// o ingrandita (0, 2) si vede di nuovo (finestra_tasso.go)
			if wp == 1 {
				w.paginaVisibile(false)
			} else if wp == 0 || wp == 2 {
				w.paginaVisibile(true)
			}
			w.browser.Resize()
		case 0x0018: // WM_SHOWWINDOW
			// Modifica di Tasso: nascosta (la X con l'icona vicino all'orologio) la pagina non si vede;
			// mostrata di nuovo si vede, se non è ancora ridotta a icona. lp != 0: messaggi di Windows
			// per le finestre sopra/sotto, non un ShowWindow del programma.
			if lp == 0 {
				if wp == 0 {
					w.paginaVisibile(false)
				} else if !finestraAIcona(hwnd) {
					w.paginaVisibile(true)
				}
			}
			r, _, _ := w32.User32DefWindowProcW.Call(hwnd, msg, wp, lp)
			return r
		case w32.WMActivate:
			if wp == w32.WAInactive {
				break
			}
			if w.autofocus || (w.barra && atomic.LoadInt32(&w.attivabile) != 0) {
				w.browser.Focus()
			}
		case 0x031E: // WM_DWMCOMPOSITIONCHANGED (P95): Microsoft chiede di rimettere il vetro
			if w.barra {
				w.rimettiTrasparenza()
			}
			r, _, _ := w32.User32DefWindowProcW.Call(hwnd, msg, wp, lp)
			return r
		case 0x007E, 0x02E0, 0x0047: // WM_DISPLAYCHANGE, WM_DPICHANGED, WM_WINDOWPOSCHANGED
			if msg == 0x007E && w.barra {
				w.rimettiTrasparenza() // P95: driver video riavviato o schermo cambiato
			}
			if msg == 0x02E0 && !w.fuori && !w.barra && lp != 0 && !finestraIngrandita(hwnd) {
				// Modifica di Tasso: la finestra principale passata su uno schermo con un'altra scala
				// prende la misura che Windows suggerisce (stessa grandezza a vista, niente pagina
				// piccola o enorme). SWP_NOZORDER|SWP_NOACTIVATE
				// fix331 (gra331-27): stretta all'area di lavoro dello schermo nuovo (finestra_tasso.go)
				r := dentroLavoro(*(*[4]int32)(unsafe.Pointer(lp)))
				_, _, _ = w32.User32SetWindowPos.Call(hwnd, 0, uintptr(r[0]), uintptr(r[1]), uintptr(r[2]-r[0]), uintptr(r[3]-r[1]), 0x4|0x10)
				return 0
			}
			if msg == 0x0047 && !w.fuori && !w.barra && lp != 0 {
				// Modifica di Tasso: anche un SetWindowPos con SWP_HIDEWINDOW / SWP_SHOWWINDOW cambia
				// se la pagina si vede
				fl := (*windowPosTasso)(unsafe.Pointer(lp)).flags
				if fl&0x80 != 0 {
					w.paginaVisibile(false)
				} else if fl&0x40 != 0 && !finestraAIcona(hwnd) {
					w.paginaVisibile(true)
				}
			}
			// Modifica di Tasso: la finestra di lavoro torna fuori se Windows la riporta su uno schermo
			r, _, _ := w32.User32DefWindowProcW.Call(hwnd, msg, wp, lp)
			if w.fuori {
				rimettiFuori(hwnd)
			}
			return r
		case 0x0021: // WM_MOUSEACTIVATE
			// Modifica di Tasso: un clic sulla barra non la attiva, il gioco o il programma davanti resta attivo.
			if w.barra && atomic.LoadInt32(&w.attivabile) == 0 {
				return 3 // MA_NOACTIVATE
			}
			r, _, _ := w32.User32DefWindowProcW.Call(hwnd, msg, wp, lp)
			return r
		case w32.WMClose:
			// Modifica di Tasso: la X può nascondere la finestra invece di chiuderla (vedi ChiusuraHook).
			// Solo per la finestra principale, mai per quella di lavoro fuori dallo schermo né per la barra.
			if !w.fuori && !w.barra && atomic.LoadInt32(&w.chiusuraVera) == 0 && ChiusuraHook != nil && ChiusuraHook() {
				break
			}
			// Modifica di Tasso: Alt+F4 mentre si scrive nell'isola non la distrugge (si chiude con Esc);
			// la barra si chiude davvero solo con Destroy (chiusura di Tasso)
			if w.barra && atomic.LoadInt32(&w.chiusuraVera) == 0 {
				break
			}
			_, _, _ = w32.User32DestroyWindow.Call(hwnd)
		case w32.WMApp:
			// Modifica di Tasso: le risposte per la pagina arrivano anche come messaggio alla finestra,
			// che Windows consegna anche dentro un ciclo di messaggi interno (menu, spostamento,
			// finestra modale), dove i messaggi al filo si perdono.
			w.svuotaDispatch()
		case 0x0113: // WM_TIMER
			if wp == idTimerDispatch {
				w.svuotaDispatch() // per sicurezza: niente risposta resta ferma più di 250 ms
				break
			}
			r, _, _ := w32.User32DefWindowProcW.Call(hwnd, msg, wp, lp)
			return r
		case w32.WMDestroy:
			atomic.StoreInt32(&w.dispatchPronto, 0)
			_, _, _ = user32KillTimer.Call(hwnd, idTimerDispatch)
			// Tasso (G7-13): la finestra distrutta esce dall'elenco (prima ogni isola rifatta restava in memoria)
			windowContextSync.Lock()
			delete(windowContext, hwnd)
			windowContextSync.Unlock()
			w.Terminate()
		case w32.WMGetMinMaxInfo:
			lpmmi := (*w32.MinMaxInfo)(unsafe.Pointer(lp))
			if w.maxsz.X > 0 && w.maxsz.Y > 0 {
				lpmmi.PtMaxSize = w.maxsz
				lpmmi.PtMaxTrackSize = w.maxsz
			}
			if w.minsz.X > 0 && w.minsz.Y > 0 {
				// pacco-14: minsz è in punti a 100%: si moltiplica per la scala dello schermo della finestra
				// (a 175% senza la moltiplicazione il minimo sarebbe troppo piccolo).
				s := int32(96)
				if user32GetDpiForWindow.Find() == nil {
					if d, _, _ := user32GetDpiForWindow.Call(hwnd); int32(d) >= 96 {
						s = int32(d)
					}
				}
				mx, my := w.minsz.X*s/96, w.minsz.Y*s/96
				// fix331 (sw331-16): mai più grande dell'area di lavoro dello schermo della finestra
				// (1280x720 al 150%: il minimo 660 era più alto dell'area, 648)
				if a, ok := lavoroFinestra(hwnd); ok {
					mx, my = stringiMinimo(mx, my, a, s)
				}
				lpmmi.PtMinTrackSize = w32.Point{X: mx, Y: my}
			}
		default:
			r, _, _ := w32.User32DefWindowProcW.Call(hwnd, msg, wp, lp)
			return r
		}
		return 0
	}
	r, _, _ := w32.User32DefWindowProcW.Call(hwnd, msg, wp, lp)
	return r
}

func (w *webview) Create(debug bool, window unsafe.Pointer) bool {
	// This function signature stopped making sense a long time ago.
	// It is but legacy cruft at this point.
	return w.CreateWithOptions(WindowOptions{})
}

func (w *webview) CreateWithOptions(opts WindowOptions) bool {
	var hinstance windows.Handle
	_ = windows.GetModuleHandleEx(0, nil, &hinstance)

	var icon uintptr
	if opts.IconId == 0 {
		// load default icon
		icow, _, _ := w32.User32GetSystemMetrics.Call(w32.SystemMetricsCxIcon)
		icoh, _, _ := w32.User32GetSystemMetrics.Call(w32.SystemMetricsCyIcon)
		icon, _, _ = w32.User32LoadImageW.Call(uintptr(hinstance), 32512, icow, icoh, 0)
	} else {
		// load icon from resource
		icon, _, _ = w32.User32LoadImageW.Call(uintptr(hinstance), uintptr(opts.IconId), 1, 0, 0, w32.LR_DEFAULTSIZE|w32.LR_SHARED)
	}

	nomeClasse := "webview"
	if opts.FuoriSchermo {
		nomeClasse = "webview-tasso-lavoro" // modifica di Tasso: classe a parte per la finestra di lavoro
	} else if opts.Barra {
		nomeClasse = "webview-tasso-dock" // modifica di Tasso: classe a parte per la barra laterale
	}
	className, _ := windows.UTF16PtrFromString(nomeClasse)
	wc := w32.WndClassExW{
		CbSize:        uint32(unsafe.Sizeof(w32.WndClassExW{})),
		HInstance:     hinstance,
		LpszClassName: className,
		HIcon:         windows.Handle(icon),
		HIconSm:       windows.Handle(icon),
		LpfnWndProc:   windows.NewCallback(wndproc),
	}
	if opts.Barra {
		// fondo nero: con il vetro di DWM su tutta la finestra il nero diventa trasparente
		nero, _, _ := gdi32GetStockObject.Call(4) // BLACK_BRUSH
		wc.HbrBackground = windows.Handle(nero)
	}
	_, _, _ = w32.User32RegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	windowName, _ := windows.UTF16PtrFromString(opts.Title)

	windowWidth := opts.Width
	if windowWidth == 0 {
		windowWidth = 640
	}
	windowHeight := opts.Height
	if windowHeight == 0 {
		windowHeight = 480
	}

	var posX, posY int32
	if opts.Center && !opts.FuoriSchermo && !opts.Barra {
		// Modifica di Tasso (finestra_tasso.go): Width e Height sono punti come a 100%. Diventano
		// pixel veri con la scala dello schermo, stretti all'area di lavoro e centrati con numeri con
		// segno (prima 1366x768: (768-800)/2 senza segno metteva la finestra sopra lo schermo).
		if x, y, ww, hh, ok := misuraCentrata(windowWidth, windowHeight); ok {
			posX, posY, windowWidth, windowHeight = x, y, uint(ww), uint(hh)
		} else {
			sw, _, _ := w32.User32GetSystemMetrics.Call(w32.SM_CXSCREEN)
			sh, _, _ := w32.User32GetSystemMetrics.Call(w32.SM_CYSCREEN)
			x, y, ww, hh := misuraFinestra([4]int32{0, 0, int32(sw), int32(sh) - 48}, 1, windowWidth, windowHeight)
			posX, posY, windowWidth, windowHeight = x, y, uint(ww), uint(hh)
		}
	} else if opts.Center {
		sw, _, _ := w32.User32GetSystemMetrics.Call(w32.SM_CXSCREEN)
		sh, _, _ := w32.User32GetSystemMetrics.Call(w32.SM_CYSCREEN)
		posX = (int32(sw) - int32(windowWidth)) / 2
		posY = (int32(sh) - int32(windowHeight)) / 2
	} else {
		// use default position
		posX = -0x80000000 // CW_USEDEFAULT (0x80000000 come int32)
		posY = -0x80000000
	}

	exStyle, style := uintptr(0), uintptr(0xCF0000) // WS_OVERLAPPEDWINDOW
	if opts.FuoriSchermo {
		// modifica di Tasso: stile normale (WebView2 parte), ma TOOLWINDOW|NOACTIVATE e già fuori
		// dallo schermo (non a -32000: è il posto delle finestre ridotte a icona)
		exStyle = 0x80 | 0x08000000
		fx, fy := posizioneFuori()
		posX, posY = fx, fy
		w.fuori = true
	} else if opts.Barra {
		// modifica di Tasso: TOPMOST|TOOLWINDOW|NOACTIVATE; nasce in alto a sinistra dello schermo
		// principale, piccola, e il programma la mette subito al suo posto.
		exStyle = 0x8 | 0x80 | 0x08000000
		posX, posY = 0, 0
		w.barra = true
	}
	w.hwnd, _, _ = w32.User32CreateWindowExW.Call(
		exStyle,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(windowName)),
		style,
		uintptr(posX),
		uintptr(posY),
		uintptr(windowWidth),
		uintptr(windowHeight),
		0,
		0,
		uintptr(hinstance),
		0,
	)
	if w.hwnd == 0 {
		if c, ok := w.browser.(*edge.Chromium); ok {
			c.Errore = "CreateWindowEx non riuscita"
		}
		return false
	}
	setWindowContext(w.hwnd, w)

	if opts.FuoriSchermo || opts.Barra {
		if opts.FuoriSchermo {
			// Solo la finestra di lavoro invisibile. La Barra (l'isola, sempre sopra i giochi) no:
			// "esclusa dalle catture" è il segno che gli anti-cheat cercano negli overlay dei trucchi.
			_, _, _ = w32.User32SetWindowDisplayAffinity.Call(w.hwnd, 0x11) // WDA_EXCLUDEFROMCAPTURE
		}
		_, _, _ = w32.User32ShowWindow.Call(w.hwnd, 4) // SW_SHOWNOACTIVATE: "visibile" per WebView2, senza fuoco
	} else if opts.Ridotta {
		_, _, _ = w32.User32ShowWindow.Call(w.hwnd, 7) // SW_SHOWMINNOACTIVE: ridotta a icona, senza fuoco
	} else {
		_, _, _ = w32.User32ShowWindow.Call(w.hwnd, w32.SWShow)
		_, _, _ = w32.User32UpdateWindow.Call(w.hwnd)
		_, _, _ = w32.User32SetFocus.Call(w.hwnd)
	}

	if !w.browser.Embed(w.hwnd) {
		return false
	}
	if opts.Barra {
		w.preparaBarra()
	}
	w.browser.Resize()
	// Modifica di Tasso: da qui Dispatch manda le risposte alla finestra e il timer le svuota comunque.
	atomic.StoreInt32(&w.dispatchPronto, 1)
	_, _, _ = user32SetTimer.Call(w.hwnd, idTimerDispatch, 250, 0)
	return true
}

// chiudiFinestraFallita (Tasso): la finestra di una WebView che non è partita non resta in giro.
func (w *webview) chiudiFinestraFallita() {
	if w.hwnd != 0 {
		atomic.StoreInt32(&w.chiusuraVera, 1)
		windowContextSync.Lock()
		delete(windowContext, w.hwnd)
		windowContextSync.Unlock()
		_, _, _ = w32.User32DestroyWindow.Call(w.hwnd)
		w.hwnd = 0
	}
}

// posizioneFuori (Tasso): un punto ben fuori da tutti gli schermi (4000 px prima dell'angolo in
// alto a sinistra del desktop virtuale, che con monitor a sinistra o sopra è negativo).
func posizioneFuori() (int32, int32) {
	vx, _, _ := w32.User32GetSystemMetrics.Call(76) // SM_XVIRTUALSCREEN
	vy, _, _ := w32.User32GetSystemMetrics.Call(77) // SM_YVIRTUALSCREEN
	return int32(vx) - 4000, int32(vy) - 4000
}

// suUnoSchermo (Tasso): la finestra tocca almeno un monitor.
func suUnoSchermo(hwnd uintptr) bool {
	var r [4]int32
	if ok, _, _ := w32.User32GetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return false
	}
	m, _, _ := w32.User32MonitorFromRect.Call(uintptr(unsafe.Pointer(&r)), 0) // MONITOR_DEFAULTTONULL
	return m != 0
}

// rimettiFuori (Tasso): se Windows ha riportato la finestra di lavoro su uno schermo, la rimette
// fuori (senza attivarla e senza cambiarne la misura).
func rimettiFuori(hwnd uintptr) {
	if !suUnoSchermo(hwnd) {
		return
	}
	fx, fy := posizioneFuori()
	// SWP_NOSIZE|SWP_NOZORDER|SWP_NOACTIVATE
	_, _, _ = w32.User32SetWindowPos.Call(hwnd, 0, uintptr(fx), uintptr(fy), 0, 0, 0x1|0x4|0x10)
}

func (w *webview) Destroy() {
	w.chiudiCoda()                        // modifica di Tasso: la coda dei pulsanti si chiude con la WebView
	atomic.StoreInt32(&w.chiusuraVera, 1) // modifica di Tasso: chiusura vera, non passa da ChiusuraHook
	_, _, _ = w32.User32PostMessageW.Call(w.hwnd, w32.WMClose, 0, 0)
}

func (w *webview) Run() {
	var msg w32.Msg
	for {
		_, _, _ = w32.User32GetMessageW.Call(
			uintptr(unsafe.Pointer(&msg)),
			0,
			0,
			0,
		)
		if msg.Message == w32.WMApp && msg.Hwnd == 0 {
			w.svuotaDispatch()
			continue
		} else if msg.Message == w32.WMQuit {
			return
		}
		r, _, _ := w32.User32GetAncestor.Call(uintptr(msg.Hwnd), w32.GARoot)
		r, _, _ = w32.User32IsDialogMessage.Call(r, uintptr(unsafe.Pointer(&msg)))
		if r != 0 {
			continue
		}
		_, _, _ = w32.User32TranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		_, _, _ = w32.User32DispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func (w *webview) Terminate() {
	w.chiudiCoda() // modifica di Tasso: la coda dei pulsanti si chiude con la WebView
	_, _, _ = w32.User32PostQuitMessage.Call(0)
}

func (w *webview) Window() unsafe.Pointer {
	return unsafe.Pointer(w.hwnd)
}

func (w *webview) Navigate(url string) {
	w.browser.Navigate(url)
}

func (w *webview) SetHtml(html string) {
	w.browser.NavigateToString(html)
}

func (w *webview) SetTitle(title string) {
	_title, err := windows.UTF16FromString(title)
	if err != nil {
		_title, _ = windows.UTF16FromString("")
	}
	_, _, _ = w32.User32SetWindowTextW.Call(w.hwnd, uintptr(unsafe.Pointer(&_title[0])))
}

func (w *webview) SetSize(width int, height int, hints Hint) {
	index := w32.GWLStyle
	style := w32.GetWindowLong(w.hwnd, index)
	if hints == HintFixed {
		style &^= (w32.WSThickFrame | w32.WSMaximizeBox)
	} else {
		style |= (w32.WSThickFrame | w32.WSMaximizeBox)
	}
	w32.SetWindowLong(w.hwnd, index, style)

	if hints == HintMax {
		w.maxsz.X = int32(width)
		w.maxsz.Y = int32(height)
	} else if hints == HintMin {
		w.minsz.X = int32(width)
		w.minsz.Y = int32(height)
	} else {
		r := w32.Rect{}
		r.Left = 0
		r.Top = 0
		r.Right = int32(width)
		r.Bottom = int32(height)
		_, _, _ = w32.User32AdjustWindowRect.Call(uintptr(unsafe.Pointer(&r)), w32.WSOverlappedWindow, 0)
		_, _, _ = w32.User32SetWindowPos.Call(
			w.hwnd, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top),
			w32.SWPNoZOrder|w32.SWPNoActivate|w32.SWPNoMove|w32.SWPFrameChanged)
		w.browser.Resize()
	}
}

func (w *webview) Init(js string) {
	w.browser.Init(js)
}

func (w *webview) Eval(js string) {
	w.browser.Eval(js)
}

// Dispatch: f gira nel filo della finestra. Modifica di Tasso (blocco al primo avvio): quando la
// finestra è pronta il segnale va alla finestra (PostMessage), non al filo (PostThreadMessage).
// Un messaggio al filo si perde se il filo è in un ciclo di messaggi interno (menu, spostamento della
// finestra, finestra modale, alcune chiamate COM): le risposte di Go non arrivavano più alla pagina.
// Il timer della finestra (250 ms) svuota comunque la coda.
func (w *webview) Dispatch(f func()) {
	w.m.Lock()
	w.dispatchq = append(w.dispatchq, f)
	w.m.Unlock()
	if atomic.LoadInt32(&w.dispatchPronto) == 1 && w.hwnd != 0 {
		if r, _, _ := w32.User32PostMessageW.Call(w.hwnd, w32.WMApp, 0, 0); r != 0 {
			return
		}
	}
	_, _, _ = w32.User32PostThreadMessageW.Call(w.mainthread, w32.WMApp, 0, 0)
}

// svuotaDispatch (modifica di Tasso): fa girare, nel filo della finestra, le funzioni in attesa.
// Niente rientri: se una di queste fa girare i messaggi (e arriva un altro WM_APP o il timer),
// la chiamata interna esce subito e le funzioni nuove le prende il giro di fuori, nell'ordine.
func (w *webview) svuotaDispatch() {
	if !atomic.CompareAndSwapInt32(&w.svuotando, 0, 1) {
		return
	}
	defer atomic.StoreInt32(&w.svuotando, 0)
	for giro := 0; giro < 100; giro++ { // un limite: se ne arrivano senza sosta, il resto al prossimo messaggio
		w.m.Lock()
		q := w.dispatchq
		w.dispatchq = nil
		w.m.Unlock()
		if len(q) == 0 {
			return
		}
		for _, v := range q {
			v()
		}
	}
}

func (w *webview) Bind(name string, f interface{}) error {
	v := reflect.ValueOf(f)
	if v.Kind() != reflect.Func {
		return errors.New("only functions can be bound")
	}
	if n := v.Type().NumOut(); n > 2 {
		return errors.New("function may only return a value or a value+error")
	}
	w.m.Lock()
	w.bindings[name] = f
	w.m.Unlock()

	w.Init("(function() { var name = " + jsString(name) + ";" + `
		var RPC = window._rpc = (window._rpc || {nextSeq: 1});
		window[name] = function() {
		  var seq = RPC.nextSeq++;
		  var promise = new Promise(function(resolve, reject) {
			RPC[seq] = {
			  resolve: resolve,
			  reject: reject,
			};
		  });
		  window.external.invoke(JSON.stringify({
			id: seq,
			method: name,
			params: Array.prototype.slice.call(arguments),
		  }));
		  return promise;
		}
	})()`)

	return nil
}

// Funzioni di Windows per la barra laterale (modifica di Tasso, non sono in internal/w32).
var (
	gdi32GetStockObject          = windows.NewLazySystemDLL("gdi32.dll").NewProc("GetStockObject")
	dwmExtendFrameIntoClientArea = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmExtendFrameIntoClientArea")
	user32SetWindowLongPtrBarra  = user32Coda.NewProc("SetWindowLongPtrW")
)

// preparaBarra (modifica di Tasso): toglie i bordi (WS_POPUP), mette il vetro di DWM su tutta la
// finestra e lo sfondo trasparente alla pagina. Se il vetro o lo sfondo trasparente non vanno
// (Windows molto vecchio), la barra resta comunque usabile, con il fondo scuro.
func (w *webview) preparaBarra() {
	const gwlStyle = ^uintptr(15)         // GWL_STYLE = -16
	const stile = 0x80000000 | 0x10000000 // WS_POPUP | WS_VISIBLE
	_, _, _ = user32SetWindowLongPtrBarra.Call(w.hwnd, gwlStyle, stile)
	// SWP_NOMOVE|SWP_NOSIZE|SWP_NOZORDER|SWP_NOACTIVATE|SWP_FRAMECHANGED
	_, _, _ = w32.User32SetWindowPos.Call(w.hwnd, 0, 0, 0, 0, 0, 0x2|0x1|0x4|0x10|0x20)
	// P95: vetro e fondo trasparente in una funzione sola che dice com'è andata; si rifà quando
	// Windows cambia la composizione, quando l'isola torna visibile e dopo una caduta del processo
	// grafico di WebView2 (prima si mettevano una volta sola: dopo la caduta restava il rettangolo nero).
	w.rimettiTrasparenza()
	if c, ok := w.browser.(*edge.Chromium); ok {
		if ctl := c.GetController(); ctl != nil {
			// La barra sta sempre sopra a tutto: un file o un link lasciato sopra non deve arrivare
			// alla pagina (WebView2 ci navigherebbe, e la pagina nuova avrebbe ancora i bind di Tasso).
			if c4 := ctl.GetICoreWebView2Controller4(); c4 != nil {
				_ = c4.PutAllowExternalDrop(false)
				c4.Release()
			}
		}
		// Seconda difesa (anche sui runtime senza AllowExternalDrop): la barra mostra solo la sua
		// pagina, che arriva con SetHtml (NavigateToString: "data:" o "about:"). Ogni altra
		// navigazione (file://, http://, https://…) si annulla.
		c.NavigationStartingCallback = func(uri string) bool {
			u := strings.ToLower(strings.TrimSpace(uri))
			return strings.HasPrefix(u, "data:") || strings.HasPrefix(u, "about:")
		}
	}
}

// vetroBarra (P95): il vetro di DWM su tutta la finestra della barra. Restituisce l'HRESULT
// (0 = bene, 1 = dwmapi non c'è).
func (w *webview) vetroBarra() uintptr {
	if w.hwnd == 0 || dwmExtendFrameIntoClientArea.Find() != nil {
		return 1
	}
	margini := [4]int32{-1, -1, -1, -1}
	hr, _, _ := dwmExtendFrameIntoClientArea.Call(w.hwnd, uintptr(unsafe.Pointer(&margini)))
	return hr
}

// fondoTrasparente (P95): il fondo della pagina trasparente (COREWEBVIEW2_COLOR con A = 0).
// Restituisce l'HRESULT (0 = bene, 1 = WebView2 senza Controller2).
func (w *webview) fondoTrasparente() uintptr {
	c, ok := w.browser.(*edge.Chromium)
	if !ok {
		return 1
	}
	ctl := c.GetController()
	if ctl == nil {
		return 1
	}
	c2 := ctl.GetICoreWebView2Controller2()
	if c2 == nil {
		return 1
	}
	defer c2.Release()
	return c2.MettiFondo(edge.COREWEBVIEW2_COLOR{A: 0, R: 0, G: 0, B: 0})
}

// rimettiTrasparenza (P95): vetro e fondo trasparente; l'esito si legge con ErroreBarra.
func (w *webview) rimettiTrasparenza() {
	e := ""
	if hr := w.vetroBarra(); hr != 0 {
		e = fmt.Sprintf("vetro %08x", uint32(hr))
	}
	if hr := w.fondoTrasparente(); hr != 0 {
		if e != "" {
			e += ", "
		}
		e += fmt.Sprintf("fondo %08x", uint32(hr))
	}
	w.erroreBarra.Store(e)
}

// VetroBarra (P95, modifica di Tasso): rimette vetro e fondo trasparente alla barra. Va chiamata
// sul filo della finestra. Restituisce "" se è andata bene, altrimenti cosa non è riuscito.
func VetroBarra(v WebView) string {
	w, ok := v.(*webview)
	if !ok || !w.barra {
		return ""
	}
	w.rimettiTrasparenza()
	return ErroreBarra(v)
}

// ErroreBarra (P95): l'esito dell'ultima volta che vetro e fondo trasparente sono stati messi
// ("" = bene).
func ErroreBarra(v WebView) string {
	w, ok := v.(*webview)
	if !ok {
		return ""
	}
	s, _ := w.erroreBarra.Load().(string)
	return s
}

// SoloPaginaInterna (modifica di Tasso): la finestra mostra solo la pagina data con SetHtml
// ("data:" o "about:"), come l'isola. Un link o un file trascinato sulla finestra (anche mentre la
// pagina sta ancora caricando, prima che il suo script blocchi il trascinamento) non deve far
// navigare WebView2: la pagina nuova avrebbe ancora tutti i bind di Tasso, che gira da amministratore.
func SoloPaginaInterna(v WebView) {
	w, ok := v.(*webview)
	if !ok {
		return
	}
	c, ok := w.browser.(*edge.Chromium)
	if !ok {
		return
	}
	if ctl := c.GetController(); ctl != nil {
		if c4 := ctl.GetICoreWebView2Controller4(); c4 != nil {
			_ = c4.PutAllowExternalDrop(false)
			c4.Release()
		}
	}
	c.NavigationStartingCallback = func(uri string) bool {
		u := strings.ToLower(strings.TrimSpace(uri))
		return strings.HasPrefix(u, "data:") || strings.HasPrefix(u, "about:")
	}
}

// PermettiFuoco (modifica di Tasso): la barra di solito non prende mai la tastiera (il gioco davanti
// resta attivo). Quando nella barra si scrive in un campo (promemoria, note, città, indirizzo) serve
// la tastiera: on=true la lascia attivare, on=false torna come prima.
func PermettiFuoco(v WebView, on bool) {
	w, ok := v.(*webview)
	if !ok || !w.barra {
		return
	}
	var n int32
	if on {
		n = 1
	}
	atomic.StoreInt32(&w.attivabile, n)
}

// VistaBarra (modifica di Tasso, isola): la pagina dell'isola ha un posto FISSO sullo schermo
// (x, y, larg, alt: pixel veri, rispetto all'angolo della finestra; può uscire dalla finestra) e
// la finestra ne mostra solo il pezzo dell'isola. Quando l'isola si apre la finestra si allarga
// e si sposta, ma la pagina non si muove e non cambia misura: Windows non mostra mai, nemmeno per
// un fotogramma, il disegno vecchio nel punto sbagliato. Va chiamata sul filo della finestra
// prima di SetWindowPos: la pagina si sposta dentro la stessa chiamata (WM_SIZE / WM_MOVE).
// applica=true la mette subito (quando la finestra non cambia né posto né misura).
func VistaBarra(v WebView, x, y, larg, alt int32, applica bool) {
	w, ok := v.(*webview)
	if !ok || !w.barra {
		return
	}
	c, ok := w.browser.(*edge.Chromium)
	if !ok {
		return
	}
	c.Vista = w32.Rect{Left: x, Top: y, Right: x + larg, Bottom: y + alt}
	c.VistaSu = true
	if applica {
		c.Resize()
	}
}
