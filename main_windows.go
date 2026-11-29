// Tasso Cattura - foto e clip dei tuoi giochi.
// Copyright (C) 2026 Sergio Tassoni.
//
// Questo programma è software libero: puoi ridistribuirlo e/o modificarlo secondo i termini
// della GNU General Public License versione 3, come pubblicata dalla Free Software Foundation.
// Questo programma è distribuito nella speranza che sia utile, ma SENZA ALCUNA GARANZIA.
// Vedi il file LICENSE per i dettagli.

//go:build windows

package main

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"

	"tassocattura/destinazioni"
	"tassocattura/galleria"
	"tassocattura/impostazioni"
	"tassocattura/motore"
	"tassocattura/mp4"
	"tassocattura/temi"
	"tassocattura/testi"
)

// Versione di Tasso Cattura.
const Versione = "1.0.2"

//go:embed ui/index.html
var paginaHTML string

//go:embed ui/caratteri.css
var caratteriCSS string

//go:embed ui/stile.css
var stileCSS string

//go:embed assets/logo-64.png
var logoPNG []byte

var (
	finestra  webview2.WebView // finestra principale
	riquadroW webview2.WebView // riquadro sopra il gioco (sempre in primo piano, non ruba il fuoco)
	dati      string           // %LOCALAPPDATA%\Tasso Cattura
	muImp     sync.Mutex
	imp       impostazioni.Imp
	mot       *motore.Motore
	muMot     sync.Mutex
	dest      *destinazioni.Archivio
	occupati  []string
)

func fileImp() string { return filepath.Join(dati, "impostazioni.json") }

func registraErrore(f string, a ...interface{}) {
	fh, err := os.OpenFile(filepath.Join(dati, "errori.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer fh.Close()
	fmt.Fprintf(fh, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(f, a...))
}

func lingua() string {
	muImp.Lock()
	l := imp.Lingua
	muImp.Unlock()
	if l != "" {
		return l
	}
	return testi.Scegli(linguaWindows())
}

func linguaWindows() string {
	buf := make([]uint16, 85)
	if r, _, _ := kernel32.NewProc("GetUserDefaultLocaleName").Call(uintptr(unsafe.Pointer(&buf[0])), 85); r > 0 {
		return windows.UTF16ToString(buf)
	}
	return "en"
}

// cartellaClip: quella scelta, oppure Video\Tasso Cattura.
func cartellaClip() string {
	muImp.Lock()
	c := imp.Cartella
	muImp.Unlock()
	if c != "" {
		return c
	}
	v, err := windows.KnownFolderPath(windows.FOLDERID_Videos, 0)
	if err != nil || v == "" {
		v = filepath.Join(os.Getenv("USERPROFILE"), "Videos")
	}
	return filepath.Join(v, "Tasso Cattura")
}

func config() motore.Config {
	muImp.Lock()
	s := imp
	muImp.Unlock()
	return motore.Config{Clip: s.Clip, Monitor: s.Monitor, Qualita: s.Qualita, Durata: s.DurataClip(), SuonoPC: s.SuonoPC, Microfono: s.Microfono,
		MaxByte: impostazioni.MemoriaClip(s.Durata, s.Qualita) * 2, Bitrate: impostazioni.Bitrate(s.Qualita)}
}

func main() {
	_ = windows.SetDefaultDllDirectories(windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
	dati = filepath.Join(os.Getenv("LOCALAPPDATA"), "Tasso Cattura")
	if os.Getenv("LOCALAPPDATA") == "" {
		dati = filepath.Join(os.TempDir(), "Tasso Cattura")
	}
	_ = os.MkdirAll(dati, 0o755)
	defer func() {
		if r := recover(); r != nil {
			registraErrore("errore grave: %v\n%s", r, debug.Stack())
		}
	}()
	// una sola copia: se c'è già, la porto davanti e chiudo questa
	nome, _ := windows.UTF16PtrFromString("Local\\TassoCattura")
	h, err := windows.CreateMutex(nil, false, nome)
	if err == windows.ERROR_ALREADY_EXISTS {
		t, _ := windows.UTF16PtrFromString("Tasso Cattura")
		if w, _, _ := pFindWindowW.Call(0, uintptr(unsafe.Pointer(t))); w != 0 {
			pShowWindow.Call(w, 5 /*SW_SHOW: anche se era vicino all'orologio*/)
			pShowWindow.Call(w, 9 /*SW_RESTORE*/)
			pSetForegroundWindow.Call(w)
		}
		return
	}
	defer windows.CloseHandle(h)

	imp = impostazioni.Leggi(fileImp())
	dest = destinazioni.Apri(filepath.Join(dati, "destinazioni.json"), dpapi{})
	mot = motore.Avvia(config())
	go pulizia()

	w := nuovaFinestra("Tasso Cattura", 1180, 800, false)
	if w == nil {
		_ = windows.SetDefaultDllDirectories(windows.LOAD_LIBRARY_SEARCH_DEFAULT_DIRS)
		w = nuovaFinestra("Tasso Cattura", 1180, 800, false)
	}
	if w == nil {
		messaggio(testi.T(lingua(), "webview_manca"), "Tasso Cattura")
		shellExecute("https://go.microsoft.com/fwlink/p/?LinkId=2124703", "")
		return
	}
	finestra = w
	defer w.Destroy()
	webview2.PanicHook = func(m string, r interface{}, st []byte) { registraErrore("errore in %s: %v\n%s", m, r, st) }
	webview2.SuFinestra["goScegliCartella"] = true
	webview2.SuFinestra["goWhatsApp"] = true
	webview2.Subito["goStato"] = true
	// la X riduce a icona: i tasti rapidi restano accesi (si spegne da Impostazioni > Esci)
	// Alt+F4 e "Chiudi finestra" della barra delle applicazioni chiudono sempre. La X chiude se
	// le clip retroattive sono spente; se sono accese chiede (una volta, si può ricordare) se
	// continuare vicino all'orologio o chiudere.
	webview2.ChiusuraHook = func() bool {
		if uscendo.Load() {
			return false
		}
		if f, _, _ := pGetForegroundWindow.Call(); riquadroW != nil && f == uintptr(riquadroW.Window()) {
			nascondiRiquadro() // Alt+F4 sul riquadro: sparisce solo il riquadro
			return true
		}
		muImp.Lock()
		clip, scelta := imp.Clip, imp.Chiusura
		muImp.Unlock()
		if !xAppenaPremuta() || !clip || scelta == "chiudi" {
			go esci()
			return true
		}
		if scelta == "fondo" {
			inFondo()
			return true
		}
		manda(finestra, "chiediChiusura")
		return true
	}
	collega(w, false)
	w.SetHtml(pagina())
	creaRiquadro()
	guardaX(uintptr(w.Window()))
	avviaIcona()

	ascoltaTasti(tastoPremuto, func(no []string) {
		occupati = no
		if len(no) > 0 {
			registraErrore("tasti rapidi già usati da un altro programma: %v", no)
		}
	})
	w.Run()

	// chiusura vera: se stava registrando salvo, poi spengo la cattura (al massimo 2 secondi;
	// se qualcosa resta appeso, il controllo di esci() chiude il processo dopo 5 secondi)
	uscendo.Store(true)
	togliIcona()
	fatto := make(chan struct{})
	go func() {
		muMot.Lock()
		m := mot
		muMot.Unlock()
		if st := m.Stato(); st.Registra {
			_, _, _ = m.Registra(cartellaClip(), "")
		}
		m.Ferma()
		close(fatto)
	}()
	select {
	case <-fatto:
	case <-time.After(2 * time.Second):
		registraErrore("la cattura non si è fermata in 2 secondi")
	}
	windows.Exit(0)
}

// inFondo: la finestra sparisce, Tasso Cattura resta vicino all'orologio con i tasti attivi.
func inFondo() {
	if finestra != nil {
		pShowWindow.Call(uintptr(finestra.Window()), 0 /*SW_HIDE*/)
	}
	nascondiRiquadro()
}

// sfondoTema: il colore di fondo del tema scelto, per la pagina prima che si carichi.
func sfondoTema() *[3]uint8 {
	muImp.Lock()
	id := imp.Tema
	muImp.Unlock()
	for _, t := range temi.Tutti() {
		if t.ID == id {
			var c [3]uint8
			if _, err := fmt.Sscanf(t.Colori["bg"], "#%02x%02x%02x", &c[0], &c[1], &c[2]); err == nil {
				return &c
			}
		}
	}
	return &[3]uint8{5, 5, 6}
}

func pagina() string {
	p := strings.Replace(paginaHTML, "/*CARATTERI*/", caratteriCSS, 1)
	return strings.Replace(p, "/*STILE*/", stileCSS, 1)
}

func nuovaFinestra(titolo string, larg, alt float64, nascosta bool) webview2.WebView {
	scala := 1.0
	if pGetDpiForSystem.Find() == nil {
		if dpi, _, _ := pGetDpiForSystem.Call(); dpi >= 96 {
			scala = float64(dpi) / 96
		}
	}
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		DataPath:            filepath.Join(dati, "WebView2"),
		AutoFocus:           true,
		NavigazionePermessa: func(u string) bool { return u == "about:blank" || strings.HasPrefix(u, "data:") },
		PopupRichiesto:      func(string) {},
		FontePermessa:       func(u string) bool { return u == "about:blank" || strings.HasPrefix(u, "data:") },
		WindowOptions: webview2.WindowOptions{Title: titolo, Width: uint(larg * scala), Height: uint(alt * scala), IconId: 2, Center: true,
			Nascosta: nascosta, Sfondo: sfondoTema()},
	})
	if w != nil {
		w.SetSize(int(800*scala), int(600*scala), webview2.HintMin)
	}
	return w
}

// ---- riquadro sopra il gioco ----

const larghRiquadro, altRiquadro = 540, 600

func creaRiquadro() {
	w := nuovaFinestra("Tasso Cattura · riquadro", larghRiquadro, altRiquadro, true)
	if w == nil {
		return
	}
	riquadroW = w
	hw := uintptr(w.Window())
	// finestra senza bordi, sempre in primo piano, non nella barra, non prende il fuoco al comparire
	pSetWindowLongPtrW.Call(hw, ^uintptr(15) /*GWL_STYLE = -16*/, 0x80000000 /*WS_POPUP*/)
	pSetWindowLongPtrW.Call(hw, ^uintptr(19) /*GWL_EXSTYLE = -20*/, 0x00000008|0x00000080|0x08000000 /*TOPMOST|TOOLWINDOW|NOACTIVATE*/)
	// creata nascosta: applico il nuovo stile senza mostrarla (SWP_FRAMECHANGED|NOMOVE|NOSIZE|NOZORDER|NOACTIVATE|HIDEWINDOW)
	pSetWindowPos.Call(hw, 0, 0, 0, 0, 0, 0x0020|0x0002|0x0001|0x0004|0x0010|0x0080)
	collega(w, true)
	w.Init("window.__TC_RIQUADRO__ = true;")
	w.SetHtml(pagina())
}

func mostraRiquadro() {
	if riquadroW == nil {
		return
	}
	scala := 1.0
	if dpi, _, _ := pGetDpiForSystem.Call(); dpi >= 96 {
		scala = float64(dpi) / 96
	}
	sl, _, _ := pGetSystemMetrics.Call(16 /*SM_CXFULLSCREEN*/)
	sa, _, _ := pGetSystemMetrics.Call(17)
	l, a := int(larghRiquadro*scala), int(altRiquadro*scala)
	// HWND_TOPMOST, SWP_NOACTIVATE|SWP_SHOWWINDOW
	pSetWindowPos.Call(uintptr(riquadroW.Window()), ^uintptr(0), uintptr(int(sl)-l-16), uintptr(int(sa)-a-16), uintptr(l), uintptr(a), 0x0010|0x0040)
}

func nascondiRiquadro() {
	if riquadroW != nil {
		pShowWindow.Call(uintptr(riquadroW.Window()), 0)
	}
}

// ---- messaggi alla pagina ----

func manda(w webview2.WebView, nome string, d ...interface{}) {
	if w == nil {
		return
	}
	var parti []string
	for _, x := range d {
		b, _ := json.Marshal(x)
		parti = append(parti, string(b))
	}
	js := "window.tc && tc." + nome + " && tc." + nome + "(" + strings.Join(parti, ",") + ")"
	w.Dispatch(func() { w.Eval(js) })
}

// finestraDavanti: la finestra principale è quella attiva (allora il riquadro va dentro di lei).
func finestraDavanti() bool {
	f, _, _ := pGetForegroundWindow.Call()
	return finestra != nil && f == uintptr(finestra.Window())
}

func salvato(tipo, percorso, gioco string) {
	fi, err := os.Stat(percorso)
	if err != nil {
		return
	}
	r := map[string]interface{}{"tipo": tipo, "percorso": percorso, "gioco": gioco, "dim": fi.Size()}
	if tipo != "foto" {
		r["dur"] = galleria.Durata(percorso, fi.ModTime())
	}
	muImp.Lock()
	suono, rq := imp.SuonoOK, imp.Riquadro
	muImp.Unlock()
	if suono {
		bip()
	}
	if finestraDavanti() || !rq {
		manda(finestra, "salvato", r)
		return
	}
	manda(finestra, "ricarica")
	manda(riquadroW, "salvato", r)
	if riquadroW != nil {
		riquadroW.Dispatch(mostraRiquadro)
	}
}

func motoreOra() *motore.Motore {
	muMot.Lock()
	defer muMot.Unlock()
	return mot
}

var muAzione sync.Mutex

func tastoPremuto(n string) {
	muAzione.Lock()
	defer muAzione.Unlock()
	gioco := giocoInPrimoPiano()
	m := motoreOra()
	c := cartellaClip()
	switch n {
	case "accendi":
		muImp.Lock()
		on := !imp.Clip
		muImp.Unlock()
		impostaClip(on)
		if on {
			bip()
		}
	case "clip":
		muImp.Lock()
		d, on := imp.DurataClip(), imp.Clip
		muImp.Unlock()
		if !on {
			// clip spente: avviso con il pulsante per accenderle (nella finestra o sopra il gioco)
			if finestraDavanti() {
				manda(finestra, "clipSpente")
			} else {
				manda(riquadroW, "clipSpente")
				if riquadroW != nil {
					riquadroW.Dispatch(mostraRiquadro)
				}
			}
			return
		}
		p, err := m.SalvaClip(c, gioco, d)
		if err != nil {
			registraErrore("clip: %v", err)
			codice := "generico"
			if errors.Is(err, motore.ErrNienteInMemoria) {
				codice = "niente"
			}
			manda(finestra, "errore", codice)
			return
		}
		if im, err := m.Istantanea(); err == nil {
			_ = galleria.SalvaMiniatura(p, im)
		}
		salvato("clip", p, gioco)
	case "foto":
		p, err := m.Foto(c, gioco)
		if err != nil {
			registraErrore("foto: %v", err)
			manda(finestra, "errore", "generico")
			return
		}
		salvato("foto", p, gioco)
	case "registra":
		on, p, err := m.Registra(c, gioco)
		if err != nil {
			registraErrore("registra: %v", err)
			manda(finestra, "errore", "generico")
			return
		}
		if !on && p != "" {
			if im, err := m.Istantanea(); err == nil {
				_ = galleria.SalvaMiniatura(p, im)
			}
			salvato("reg", p, gioco)
		}
		if on && imp.SuonoOK {
			bip()
		}
	}
}

// impostaClip accende o spegne le clip retroattive, ricorda la scelta e avvisa le due pagine.
func impostaClip(on bool) {
	muImp.Lock()
	imp.Clip = on
	s := imp
	muImp.Unlock()
	if err := impostazioni.Scrivi(fileImp(), s); err != nil {
		registraErrore("impostazioni: %v", err)
	}
	muMot.Lock()
	mot = mot.Riconfigura(config())
	muMot.Unlock()
	manda(finestra, "ricarica")
	manda(riquadroW, "ricarica")
}

// pulizia automatica: all'avvio e poi ogni 6 ore
func pulizia() {
	for {
		muImp.Lock()
		g := imp.PuliziaGiorni
		muImp.Unlock()
		for _, p := range galleria.DaPulire(cartellaClip(), g, time.Now()) {
			if cestino(p) == nil {
				_ = os.Remove(galleria.FileMiniatura(p))
			}
		}
		time.Sleep(6 * time.Hour)
	}
}

// percorsoNostro: la pagina può chiedere solo file dentro la cartella delle clip.
func percorsoNostro(p string) bool {
	p = filepath.Clean(p)
	c := filepath.Clean(cartellaClip())
	rel, err := filepath.Rel(c, p)
	return err == nil && filepath.IsAbs(p) && !strings.HasPrefix(rel, "..") && !strings.Contains(rel, string(filepath.Separator)) && rel != "."
}

func codiceErrore(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, destinazioni.ErrTroppo):
		return "troppogrande"
	case errors.Is(err, destinazioni.ErrRifiutato):
		return "rifiutato"
	case errors.Is(err, destinazioni.ErrRete):
		return "rete"
	case errors.Is(err, destinazioni.ErrLimite):
		return "limite"
	case errors.Is(err, destinazioni.ErrWebhook):
		return "webhook"
	case errors.Is(err, destinazioni.ErrNome):
		return "nome"
	}
	return "generico"
}

func collega(w webview2.WebView, soloRiquadro bool) {
	_ = w.Bind("goAvvio", func() map[string]interface{} {
		muImp.Lock()
		s := imp
		muImp.Unlock()
		mem := map[int]int64{}
		for _, d := range impostazioni.Durate {
			mem[d] = impostazioni.MemoriaClip(d, s.Qualita)
		}
		return map[string]interface{}{
			"lingua": lingua(), "lingue": testi.Lingue, "testi": testi.Tutti(), "versione": Versione,
			"imp": s, "temi": temi.Tutti(), "durate": impostazioni.Durate, "memoria": mem,
			"cartella": cartellaClip(), "dest": dest.Elenco(), "stato": motoreOra().Stato(),
			"tastiOccupati": occupati, "logo": "data:image/png;base64," + base64.StdEncoding.EncodeToString(logoPNG),
		}
	})
	_ = w.Bind("goStato", func() motore.Stato { return motoreOra().Stato() })
	_ = w.Bind("goImp", func(n impostazioni.Imp) impostazioni.Imp {
		n.Sistema()
		muImp.Lock()
		imp = n
		muImp.Unlock()
		if err := impostazioni.Scrivi(fileImp(), n); err != nil {
			registraErrore("impostazioni: %v", err)
		}
		muMot.Lock()
		mot = mot.Riconfigura(config())
		muMot.Unlock()
		if w == finestra {
			manda(riquadroW, "ricarica")
		}
		return n
	})
	_ = w.Bind("goLingua", func(l string) string {
		l = testi.Normalizza(l)
		if l == "" {
			return lingua()
		}
		muImp.Lock()
		imp.Lingua = l
		s := imp
		muImp.Unlock()
		_ = impostazioni.Scrivi(fileImp(), s)
		manda(riquadroW, "ricarica")
		return l
	})
	_ = w.Bind("goClip", func() string { go tastoPremuto("clip"); return "ok" })
	_ = w.Bind("goClipRetro", func(on bool) string { go impostaClip(on); return "ok" })
	_ = w.Bind("goFoto", func() string { go tastoPremuto("foto"); return "ok" })
	_ = w.Bind("goRegistra", func() string { go tastoPremuto("registra"); return "ok" })
	_ = w.Bind("goGalleria", func() map[string]interface{} {
		c := cartellaClip()
		out := map[string]interface{}{"voci": galleria.Elenco(c)}
		var libero, tot, liberoUt uint64
		radice := filepath.VolumeName(c) + `\`
		if r, err := windows.UTF16PtrFromString(radice); err == nil && windows.GetDiskFreeSpaceEx(r, &liberoUt, &tot, &libero) == nil {
			out["disco"] = map[string]interface{}{"nome": strings.TrimSuffix(radice, `\`), "tot": tot, "libero": liberoUt}
		}
		return out
	})
	_ = w.Bind("goMiniatura", func(p string) string {
		if !percorsoNostro(p) {
			return ""
		}
		return galleria.Miniatura(p)
	})
	_ = w.Bind("goInfo", func(p string) map[string]interface{} {
		if !percorsoNostro(p) {
			return nil
		}
		fi, err := os.Stat(p)
		if err != nil {
			return nil
		}
		return map[string]interface{}{"dur": galleria.Durata(p, fi.ModTime()), "dim": fi.Size()}
	})
	_ = w.Bind("goApri", func(p string) string {
		if p == cartellaClip() {
			_ = os.MkdirAll(p, 0o755)
			shellExecute(p, "")
		} else if percorsoNostro(p) {
			shellExecute(p, "")
		}
		return "ok"
	})
	_ = w.Bind("goCartella", func(p string) string {
		if percorsoNostro(p) {
			mostraInCartella(p)
		}
		return "ok"
	})
	_ = w.Bind("goCopia", func(p string) string {
		if !percorsoNostro(p) {
			return "generico"
		}
		return codiceErrore(copiaFile(p))
	})
	_ = w.Bind("goWhatsApp", func(p string) string {
		if !percorsoNostro(p) {
			return "generico"
		}
		if err := condividi(p, uintptr(w.Window())); err != nil {
			registraErrore("condividi: %v", err)
			_ = copiaFile(p)
			mostraInCartella(p)
			return "ripiego"
		}
		return "ok"
	})
	_ = w.Bind("goPrivato", func(p string) string {
		if !percorsoNostro(p) {
			return "generico"
		}
		_ = copiaFile(p)
		mostraInCartella(p)
		shellExecute("discord://-/channels/@me", "")
		return "ok"
	})
	_ = w.Bind("goDiscord", func(id, p, scritta string) string {
		if !percorsoNostro(p) {
			return "generico"
		}
		err := dest.Invia(id, p, scritta)
		if err != nil {
			registraErrore("discord: %v", err)
		}
		return codiceErrore(err)
	})
	_ = w.Bind("goDestinazioni", func() []destinazioni.Destinazione { return dest.Elenco() })
	_ = w.Bind("goDestAggiungi", func(nome, wh string) string { _, err := dest.Aggiungi(nome, wh); return codiceErrore(err) })
	_ = w.Bind("goDestRinomina", func(id, nome string) string { return codiceErrore(dest.Rinomina(id, nome)) })
	_ = w.Bind("goDestTogli", func(id string) string { return codiceErrore(dest.Togli(id)) })
	_ = w.Bind("goDestProva", func(id string) string {
		// una piccola immagine del logo come prova
		f := filepath.Join(os.TempDir(), "Tasso Cattura - prova.png")
		if err := os.WriteFile(f, logoPNG, 0o644); err != nil {
			return "generico"
		}
		defer os.Remove(f)
		return codiceErrore(dest.Invia(id, f, "Tasso Cattura ✓"))
	})
	_ = w.Bind("goPreferita", func(p string, si bool) bool {
		if !percorsoNostro(p) {
			return false
		}
		return galleria.Preferita(p, si) == nil && si
	})
	_ = w.Bind("goCestino", func(p string) bool {
		if !percorsoNostro(p) {
			return false
		}
		if cestino(p) != nil {
			return false
		}
		_ = os.Remove(galleria.FileMiniatura(p))
		return true
	})
	_ = w.Bind("goTaglia", func(p string, in, fi float64, tieni bool) map[string]interface{} {
		if !percorsoNostro(p) {
			return map[string]interface{}{"errore": "generico"}
		}
		nuovo, err := taglia(p, in, fi, tieni)
		if err != nil {
			registraErrore("taglio: %v", err)
			return map[string]interface{}{"errore": "generico"}
		}
		return map[string]interface{}{"percorso": nuovo}
	})
	_ = w.Bind("goScegliCartella", func() string {
		l := scegli(testi.T(lingua(), "imp_cartella"), true, false, nil)
		if len(l) == 0 {
			return ""
		}
		return l[0]
	})
	_ = w.Bind("goMostra", func(pag, p string) string {
		if finestra != nil {
			finestra.Dispatch(func() {
				pShowWindow.Call(uintptr(finestra.Window()), 9)
				pSetForegroundWindow.Call(uintptr(finestra.Window()))
			})
		}
		manda(finestra, "mostra", pag, p)
		return "ok"
	})
	_ = w.Bind("goNascondiRiquadro", func() string {
		if riquadroW != nil {
			riquadroW.Dispatch(nascondiRiquadro)
		}
		return "ok"
	})
	_ = w.Bind("goEsci", func() string { go esci(); return "ok" })
	_ = w.Bind("goChiusura", func(scelta string, ricorda bool) string {
		if scelta != "fondo" && scelta != "chiudi" {
			return "no"
		}
		if ricorda {
			muImp.Lock()
			imp.Chiusura = scelta
			s := imp
			muImp.Unlock()
			_ = impostazioni.Scrivi(fileImp(), s)
		}
		if scelta == "fondo" {
			finestra.Dispatch(inFondo)
		} else {
			go esci()
		}
		return "ok"
	})
}

// taglia scrive il pezzo scelto in un file nuovo accanto all'originale; se non si tiene
// l'originale, quello va nel Cestino.
func taglia(p string, in, fi float64, tieni bool) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, _ := f.Stat()
	base := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
	nuovo := motore.Libero(filepath.Join(filepath.Dir(p), base+" - taglio.mp4"))
	out, err := os.Create(nuovo + ".parziale")
	if err != nil {
		return "", err
	}
	_, _, err = mp4.Taglia(f, st.Size(), out, time.Duration(in*float64(time.Second)), time.Duration(fi*float64(time.Second)))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(nuovo + ".parziale")
		return "", err
	}
	if err := os.Rename(nuovo+".parziale", nuovo); err != nil {
		return "", err
	}
	if b, err := os.ReadFile(galleria.FileMiniatura(p)); err == nil {
		_ = os.WriteFile(galleria.FileMiniatura(nuovo), b, 0o644)
	}
	if !tieni {
		f.Close()
		if cestino(p) == nil {
			_ = os.Remove(galleria.FileMiniatura(p))
		}
	}
	return nuovo, nil
}
