package main

// Fix WebView2 (3.3.2): la finestra dell'installatore non resta più nera per sempre.
// Vedi installa/webview2.go per il perché e per la logica (provata con go test).
//  1. La cartella dei dati WebView2-* dentro %ProgramData%\TassoSetup dà "modifica" SOLO
//     all'utente collegato (msedgewebview2.exe gira con i suoi diritti normali, non da
//     amministratore). TassoSetup e il diario restano come prima (utenti: solo lettura).
//  2. Se la finestra non è pronta entro 25 secondi (o Edge mostra un errore), si riprova UNA volta
//     con una cartella in %TEMP%. Se non va nemmeno così: un messaggio semplice con il comando /S
//     e uscita con errore, senza restare appesi.
//  3. Le finestre d'errore di Edge del tentativo in corso si chiudono da sole (non aspettano
//     l'utente), e il tentativo finisce subito.

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unsafe"

	"github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"

	"tassosetup/installa"
	"tassosetup/pacco"
	"tassosetup/testi"
)

var procFindWindowExW = user32.NewProc("FindWindowExW")

// buildInterna: segno della correzione nel diario (l'installatore resta "3.3.2" per tutti: nome,
// versione nelle Proprietà, TassoSetup.sha256). Serve solo per sapere, leggendo il diario, quale
// copia della 3.3.2 è stata usata.
const buildInterna = "3.3.2 (correzione WebView2, build 3.3.2.1)"

// apriWebView2 apre la finestra provando le cartelle dei dati di installa.PostiWebView2
// (riserva = anche %TEMP% se la prima non va). Restituisce la finestra (nil se nessun tentativo è
// riuscito), tutte le cartelle create (da togliere all'uscita) e l'ultimo errore.
func apriWebView2(opz webview2.WebViewOptions, riserva bool) (webview2.WebView, []string, error) {
	posti := installa.PostiWebView2(cartellaLav, riserva)
	w, _, create, err := installa.ProvaWebView2(posti, creaDatiWebView2, func(dati string) (webview2.WebView, error) {
		o := opz
		o.DataPath = dati
		o.ScadenzaAvvio = installa.ScadenzaWebView2
		inizio := time.Now().UnixNano()
		o.ControlloAvvio = func() error {
			if n := chiudiErroriEdge(inizio); n > 0 {
				return fmt.Errorf("Edge ha mostrato un messaggio d'errore (chiuso da Tasso Setup: %d)", n)
			}
			return nil
		}
		w := webview2.NewWithOptions(o)
		if w == nil {
			// un messaggio d'errore comparso proprio alla fine non deve restare ad aspettare
			if n := chiudiErroriEdge(inizio); n > 0 {
				installa.Diario("chiusi %d messaggi d'errore di Edge rimasti", n)
			}
			motivo := webview2.UltimoErrore()
			if motivo == "" {
				motivo = "WebView2 non è partito"
			}
			return nil, errors.New(motivo)
		}
		return w, nil
	}, installa.Diario)
	return w, create, err
}

// creaDatiWebView2: una cartella nuova per i dati della WebView2. Nella cartella protetta le si
// danno i permessi di installa.SDDLDatiWebView2 (modifica SOLO all'utente collegato); se non si
// può, la cartella si toglie e si passa a %TEMP% (errore).
func creaDatiWebView2(p installa.PostoWebView2) (string, error) {
	d, err := os.MkdirTemp(p.Base, p.Prefisso)
	if err != nil {
		return "", err
	}
	if !p.Protetta {
		return d, nil
	}
	sessione, mio := sidSessione(), sidMio()
	sid := installa.ScegliSIDWebView2(sessione, mio)
	chi := "utente della sessione (Esplora file)"
	if sid != sessione {
		chi = "chi fa girare l'installatore"
	}
	if err := permessiDatiWebView2(d, sid); err != nil {
		_ = os.Remove(d)
		return "", fmt.Errorf("permessi per %s (%s) non dati: %w", sid, chi, err)
	}
	installa.Diario("permessi di %s: modifica solo a %s (%s), SYSTEM e Amministratori tutto", d, sid, chi)
	return d, nil
}

// permessiDatiWebView2: proprietario Amministratori e i permessi (protetti) di
// installa.SDDLDatiWebView2 sulla sola cartella d (vuota, appena creata).
func permessiDatiWebView2(d, sid string) error {
	sddl, err := installa.SDDLDatiWebView2(sid)
	if err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(d, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		owner, nil, dacl, nil)
}

// chiudiErroriEdge chiude (WM_CLOSE, come premere OK) i messaggi d'errore di Edge del tentativo
// partito a inizio (installa.ErroreEdge): finestre di dialogo di msedgewebview2.exe partito dopo
// inizio. Restituisce quante ne ha chiuse.
func chiudiErroriEdge(inizio int64) int {
	cl, _ := windows.UTF16PtrFromString("#32770")
	n := 0
	var dopo uintptr
	for i := 0; i < 500; i++ { // un limite: mai un giro senza fine
		hw, _, _ := procFindWindowExW.Call(0, dopo, uintptr(unsafe.Pointer(cl)), 0)
		if hw == 0 {
			break
		}
		dopo = hw
		if !windows.IsWindowVisible(windows.HWND(hw)) {
			continue
		}
		var pid uint32
		if _, err := windows.GetWindowThreadProcessId(windows.HWND(hw), &pid); err != nil || pid == 0 {
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
		if err != nil {
			continue
		}
		exe, _ := percorsoExe(h)
		nato := natoIl(h)
		windows.CloseHandle(h)
		if !installa.ErroreEdge(exe, "#32770", nato, inizio) {
			continue
		}
		const wmClose = 0x0010
		if r, _, _ := procPostMessageW.Call(hw, wmClose, 0, 0); r != 0 {
			installa.Diario("messaggio d'errore di Edge (%s, pid %d) chiuso: non resta ad aspettare", exe, pid)
			n++
		}
	}
	return n
}

// finestraNonParte: nessun tentativo è riuscito. Lo dico con parole semplici e il comando per
// installare (o togliere) Tasso senza finestra. Poi main esce con un codice d'errore.
func finestraNonParte() {
	me, _ := os.Executable()
	cmd := `"` + me + `"`
	chiave := "wv2_non_parte"
	if modoDisins {
		chiave = "wv2_non_parte_dis"
		if pacco.Pieno {
			cmd += " --disinstalla" // TassoSetup.exe --disinstalla
		}
	}
	cmd += " /S"
	diario := installa.PercorsoDiario()
	if diario == "" {
		diario = "-"
	}
	testo := strings.Replace(testi.T(L(), chiave), "%s", cmd, 1)
	testo = strings.Replace(testo, "%s", diario, 1)
	tit, _ := windows.UTF16PtrFromString(testi.T(L(), "titolo"))
	txt, _ := windows.UTF16PtrFromString(testo)
	const mbOK, mbIconError, mbSetForeground = 0x0, 0x10, 0x10000
	_, _ = windows.MessageBox(0, txt, tit, mbOK|mbIconError|mbSetForeground)
}
