//go:build windows

// Tasso (antivirus): niente più WebView2Loader.dll dentro l'exe caricata "dalla memoria"
// (go-winloader). Caricare una DLL dalla memoria è proprio quello che fanno i virus, e gli antivirus
// lo segnalano. Qui faccio quello che fa WebView2Loader.dll, in Go: trovo il WebView2 installato in
// Windows (registro di EdgeUpdate), carico la sua EmbeddedBrowserWebView.dll (firmata da Microsoft)
// dal suo percorso completo, e chiamo CreateWebViewEnvironmentWithOptionsInternal.
// Ricavato da github.com/wailsapp/go-webview2 v1.0.23 (webviewloader, licenza MIT, LICENSE-wails.txt),
// che è un porting di OpenWebView2Loader di John Chadwick.

package webviewloader

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"unsafe"

	"github.com/jchv/go-webview2/pkg/combridge"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var errNoClientDLLFound = errors.New("no webview2 found")

const (
	kInstallKeyPath           = `Software\Microsoft\EdgeUpdate\ClientState\`
	kMinimumCompatibleVersion = "100.0.1185.0" // Tasso (G7-15): le funzioni usate da Tasso ci sono dalla 90; prima la 86

	runtimeTypeInstalled       = 0
	runtimeTypeRedistributable = 1
)

// stabile, beta, dev, canary: come WebView2Loader, prima la stabile
var kChannelUuid = [...]string{
	"{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}",
	"{2CD8A007-E189-409D-A2C8-9AF4EF3C72AA}",
	"{0D50BFEC-CD6A-4F9A-964C-C7416E3ACB10}",
	"{65C35B14-6C1D-4122-AC46-7148CC9D6497}",
}
var kChannelName = [...]string{"", "beta", "dev", "canary"}

func init() { preventEnvAndRegistryOverrides() }

// preventEnvAndRegistryOverrides: nessuno può cambiare il WebView2 di Tasso con variabili
// d'ambiente o chiavi di registro (debugger, argomenti del browser, canale). Vuote = ignorate.
func preventEnvAndRegistryOverrides() {
	os.Setenv("WEBVIEW2_PIPE_FOR_SCRIPT_DEBUGGER", "")
	os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "")
	os.Setenv("WEBVIEW2_RELEASE_CHANNEL_PREFERENCE", "0")
	os.Setenv("WEBVIEW2_BROWSER_EXECUTABLE_FOLDER", "")
	os.Setenv("WEBVIEW2_USER_DATA_FOLDER", "")
}

func archDir() (string, error) {
	switch runtime.GOARCH {
	case "arm64":
		return "arm64", nil
	case "amd64":
		return "x64", nil
	case "386":
		return "x86", nil
	}
	return "", fmt.Errorf("unsupported architecture")
}

func findClientDllInFolder(folder string) (string, error) {
	arch, err := archDir()
	if err != nil {
		return "", err
	}
	dllPath := filepath.Join(folder, "EBWebView", arch, "EmbeddedBrowserWebView.dll")
	if _, err := os.Stat(dllPath); err != nil {
		return "", mapFindErr(err)
	}
	return dllPath, nil
}

func mapFindErr(err error) error {
	if errors.Is(err, registry.ErrNotExist) || errors.Is(err, os.ErrNotExist) {
		return errNoClientDLLFound
	}
	return err
}

func findInstalledClientDll() (string, *version, error) {
	minimo, _ := parseVersion(kMinimumCompatibleVersion)
	// Da amministratore solo l'installazione per tutto il PC (HKLM, in Programmi): quella per
	// utente sta in una chiave e in una cartella che ogni programma dell'utente può cambiare, e
	// Tasso caricherebbe da amministratore una DLL scelta da lui.
	elevato := windows.GetCurrentProcessToken().IsElevated()
	for ch := range kChannelUuid {
		for _, system := range []bool{true, false} {
			if !system && elevato {
				continue
			}
			p, v, err := findInstalledClientDllForChannel(kInstallKeyPath+kChannelUuid[ch], system, minimo)
			if err == errNoClientDLLFound {
				continue
			}
			if err != nil {
				return "", nil, err
			}
			v.channel = kChannelName[ch]
			return p, v, nil
		}
	}
	return "", nil, errNoClientDLLFound
}

func findInstalledClientDllForChannel(subKey string, system bool, minimo version) (string, *version, error) {
	root := registry.LOCAL_MACHINE
	if !system {
		root = registry.CURRENT_USER
	}
	k, err := registry.OpenKey(root, subKey, registry.READ|registry.WOW64_32KEY)
	if err != nil {
		return "", nil, mapFindErr(err)
	}
	defer k.Close()
	sub, _, err := k.GetStringValue("EBWebView")
	if err != nil {
		return "", nil, mapFindErr(err)
	}
	if sub == "" || !filepath.IsAbs(sub) {
		return "", nil, errNoClientDLLFound
	}
	v, err := parseVersion(filepath.Base(sub))
	if err != nil || v.compare(minimo) < 0 {
		return "", nil, errNoClientDLLFound
	}
	p, err := findClientDllInFolder(sub)
	if err != nil {
		return "", nil, err
	}
	return p, &v, nil
}

// GetInstalledVersion: la versione del WebView2 installato ("" se non c'è).
func GetInstalledVersion() (string, error) {
	_, v, err := findInstalledClientDll()
	if errors.Is(err, errNoClientDLLFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return v.String(), nil
}

// CreateCoreWebView2EnvironmentWithOptions: stessa firma di prima (pkg/edge non cambia).
// environmentOptions e environmentCompletedHandle sono già oggetti COM preparati da pkg/edge.
func CreateCoreWebView2EnvironmentWithOptions(browserExecutableFolder, userDataFolder *uint16, environmentOptions uintptr, environmentCompletedHandle uintptr) (uintptr, error) {
	var dllPath string
	var err error
	runtimeType := runtimeTypeInstalled
	if f := windows.UTF16PtrToString(browserExecutableFolder); f != "" {
		runtimeType = runtimeTypeRedistributable
		if !filepath.IsAbs(f) {
			return 0, fmt.Errorf("browserExecutableFolder must be absolute")
		}
		dllPath, err = findClientDllInFolder(f)
	} else {
		dllPath, _, err = findInstalledClientDll()
	}
	if err != nil {
		return 0, fmt.Errorf("WebView2 non trovato: %w", err)
	}
	// percorso completo: Windows carica proprio quel file, mai uno con lo stesso nome altrove; le
	// DLL che servono a lei si cercano solo nella sua cartella e in System32 (Tasso all'avvio
	// limita la ricerca a System32, che da sola non basterebbe).
	h, err := windows.LoadLibraryEx(dllPath, 0, windows.LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR|windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
	if err != nil {
		return 0, fmt.Errorf("Loading DLL failed: %w", err)
	}
	dll := &windows.DLL{Name: dllPath, Handle: h}
	// La DLL resta caricata: la usa il WebView2 finché Tasso è aperto.
	proc, err := dll.FindProc("CreateWebViewEnvironmentWithOptionsInternal")
	if err != nil {
		return 0, fmt.Errorf("Unable to find CreateWebViewEnvironmentWithOptionsInternal entrypoint: %w", err)
	}
	// senza opzioni EmbeddedBrowserWebView.dll non crea l'ambiente (WebView2Loader.dll ne metteva
	// uno suo): ne preparo uno con i valori di base, come fa wails
	if environmentOptions == 0 {
		var o opzioniAmbiente
		com := combridge.New2[iCoreWebView2EnvironmentOptions, iCoreWebView2EnvironmentOptions2](&o, &o)
		defer com.Close()
		environmentOptions = com.Ref()
	}
	if environmentCompletedHandle != 0 {
		pronto := combridge.New[iCoreWebView2CreateCoreWebView2EnvironmentCompletedHandler](&ambientePronto{environmentCompletedHandle})
		defer pronto.Close()
		environmentCompletedHandle = pronto.Ref()
	}
	preventEnvAndRegistryOverrides()
	const unknown = 1 // come WebView2Loader e OpenWebView2Loader
	hr, _, _ := proc.Call(
		uintptr(unknown),
		uintptr(runtimeType),
		uintptr(unsafe.Pointer(userDataFolder)),
		environmentOptions,
		environmentCompletedHandle)
	return hr, nil // come prima: chi chiama guarda il risultato (0 = tutto bene)
}
