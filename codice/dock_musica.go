// Tasso Dock: la musica che suona, da Windows (i "controlli multimediali" che Windows mostra
// anche vicino al volume): Spotify, YouTube nel browser, Apple Music, VLC e gli altri lettori
// che li usano. Titolo, artista, copertina, play/pausa e a che punto è il brano.
// Tasso li chiede direttamente a Windows (WinRT, Windows.Media.Control) da un suo filo, finché
// l'isola è sullo schermo. Fino al 2 dicembre 2026 lo faceva un PowerShell nascosto che partiva da
// solo appena l'isola compariva (anche alla prima apertura su un PC nuovo): gli antivirus lo
// guardano con sospetto, e adesso non c'è più. Se Windows non lo permette (Windows 10 vecchio)
// resta il vecchio modo (il titolo della finestra).

package main

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"tasso/dock"
)

// GUID e numeri delle funzioni presi dai metadati di Windows (Windows.Media.Control.winmd,
// Windows.Foundation, Windows.Storage.Streams), controllati su due raccolte generate da quei
// metadati: microsoft/windows-rs e saltosystems/winrt-go. Ogni oggetto viene chiesto con
// QueryInterface al suo GUID prima di usarlo: se Windows non lo riconosce, niente musica da
// Windows (resta il titolo della finestra), mai una chiamata al posto sbagliato.
var (
	iidSmtcManagerStatics = windows.GUID{Data1: 0x2050C4EE, Data2: 0x11A0, Data3: 0x57DE, Data4: [8]byte{0xAE, 0xD7, 0xC9, 0x7C, 0x70, 0x33, 0x82, 0x45}}
	iidSmtcManager        = windows.GUID{Data1: 0xCACE8EAC, Data2: 0xE86E, Data3: 0x504A, Data4: [8]byte{0xAB, 0x31, 0x5F, 0xF8, 0xFF, 0x1B, 0xCE, 0x49}}
	iidSmtcSession        = windows.GUID{Data1: 0x7148C835, Data2: 0x9B14, Data3: 0x5AE2, Data4: [8]byte{0xAB, 0x85, 0xDC, 0x9B, 0x1C, 0x14, 0xE1, 0xA8}}
	iidSmtcMediaProps     = windows.GUID{Data1: 0x68856CF6, Data2: 0xADB4, Data3: 0x54B2, Data4: [8]byte{0xAC, 0x16, 0x05, 0x83, 0x79, 0x07, 0xAC, 0xB6}}
	iidSmtcPlaybackInfo   = windows.GUID{Data1: 0x94B4B6CF, Data2: 0xE8BA, Data3: 0x51AD, Data4: [8]byte{0x87, 0xA7, 0xC1, 0x0A, 0xDE, 0x10, 0x61, 0x27}}
	iidSmtcTimeline       = windows.GUID{Data1: 0xEDE34136, Data2: 0x6F25, Data3: 0x588D, Data4: [8]byte{0x8E, 0xCF, 0xEA, 0x5B, 0x67, 0x35, 0xAA, 0xA5}}
	iidIAsyncInfo         = windows.GUID{Data1: 0x00000036, Data2: 0x0000, Data3: 0x0000, Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
	iidRAStreamReference  = windows.GUID{Data1: 0x33EE3134, Data2: 0x1DD6, Data3: 0x4E3A, Data4: [8]byte{0x80, 0x67, 0xD1, 0xC1, 0x62, 0xE8, 0x64, 0x2B}}
	iidContentTypeProv    = windows.GUID{Data1: 0x97D098A5, Data2: 0x3B99, Data3: 0x4DE9, Data4: [8]byte{0x88, 0xA5, 0xE1, 0x1D, 0x2F, 0x50, 0xC7, 0x95}}
	iidIStream            = windows.GUID{Data1: 0x0000000C, Data2: 0x0000, Data3: 0x0000, Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}

	dkCombase               = windows.NewLazySystemDLL("combase.dll")
	pRoInitialize           = dkCombase.NewProc("RoInitialize")
	pRoUninitialize         = dkCombase.NewProc("RoUninitialize")
	pRoGetActivationFactory = dkCombase.NewProc("RoGetActivationFactory")
	pWindowsCreateString    = dkCombase.NewProc("WindowsCreateString")
	pWindowsDeleteString    = dkCombase.NewProc("WindowsDeleteString")
	pWindowsGetStringRaw    = dkCombase.NewProc("WindowsGetStringRawBuffer")
	pStreamSuRAStream       = dkShcore.NewProc("CreateStreamOverRandomAccessStream")
)

// Numeri delle funzioni (0-2 IUnknown, 3-5 IInspectable):
//
//	IGlobalSystemMediaTransportControlsSessionManagerStatics: 6 RequestAsync
//	IGlobalSystemMediaTransportControlsSessionManager:        6 GetCurrentSession
//	IGlobalSystemMediaTransportControlsSession:               6 get_SourceAppUserModelId,
//	                       7 TryGetMediaPropertiesAsync, 8 GetTimelineProperties, 9 GetPlaybackInfo
//	...SessionMediaProperties:    6 Title, 7 Subtitle, 8 AlbumArtist, 9 Artist, ..., 15 Thumbnail
//	...SessionPlaybackInfo:       6 Controls, 7 PlaybackStatus (int32)
//	...SessionTimelineProperties: 6 StartTime, 7 EndTime, 8 MinSeekTime, 9 MaxSeekTime, 10 Position
//	                              (TimeSpan = int64 in centinaia di nanosecondi)
//	IAsyncInfo:                   6 Id, 7 Status, 8 ErrorCode, 9 Cancel, 10 Close
//	IAsyncOperation<T>:           6 put_Completed, 7 get_Completed, 8 GetResults
//	IRandomAccessStreamReference: 6 OpenReadAsync
//	IContentTypeProvider:         6 ContentType
//	IStream (COM classico):       3 Read
const (
	smtcMaxCopertina = 600000
	rpcCambioModo    = 0x80010106 // RPC_E_CHANGED_MODE: il filo era già acceso in un altro modo
	asyncAvviata     = 0
	asyncCompletata  = 1
)

var smtcStati = map[int32]string{0: "Closed", 1: "Opened", 2: "Changing", 3: "Stopped", 4: "Playing", 5: "Paused"}

// hstringDa: una HSTRING data da Windows, letta e liberata.
func hstringDa(h uintptr) string {
	if h == 0 {
		return ""
	}
	defer pWindowsDeleteString.Call(h)
	var n uint32
	p, _, _ := pWindowsGetStringRaw.Call(h, uintptr(unsafe.Pointer(&n)))
	if p == 0 || n == 0 {
		return ""
	}
	if n > 1<<16 {
		n = 1 << 16
	}
	return windows.UTF16ToString(unsafe.Slice((*uint16)(puntatore(p)), n))
}

// winrtTesto chiama una funzione "get_" che dà una HSTRING.
func winrtTesto(o comObj, idx int) string {
	var h uintptr
	if hr, _, _ := syscall.SyscallN(metodo(o, idx), uintptr(o), uintptr(unsafe.Pointer(&h))); !hrOK(hr) {
		return ""
	}
	return hstringDa(h)
}

// winrtOggetto chiama una funzione che dà un oggetto e lo chiede col suo GUID (da rilasciare), o 0.
func winrtOggetto(o comObj, idx int, iid *windows.GUID) comObj {
	var r comObj
	if hr, _, _ := syscall.SyscallN(metodo(o, idx), uintptr(o), uintptr(unsafe.Pointer(&r))); !hrOK(hr) || r == 0 {
		return 0
	}
	defer r.release()
	if iid == nil {
		r.addRef()
		return r
	}
	return interfaccia(r, iid)
}

// winrtAspetta: aspetta un IAsyncOperation<T> (op, che rilascia) al massimo "attesa" e dà il
// risultato chiesto col GUID iid (da rilasciare), o 0. Niente richiamate: guarda lo stato ogni
// 20 ms, che per questo basta.
func winrtAspetta(ctx context.Context, op comObj, attesa time.Duration, iid *windows.GUID) comObj {
	if op == 0 {
		return 0
	}
	defer op.release()
	info := interfaccia(op, &iidIAsyncInfo)
	if info == 0 {
		return 0
	}
	defer info.release()
	scade := time.Now().Add(attesa)
	var st int32
	for {
		if hr, _, _ := syscall.SyscallN(metodo(info, 7), uintptr(info), uintptr(unsafe.Pointer(&st))); !hrOK(hr) {
			return 0
		}
		if st != asyncAvviata {
			break
		}
		if time.Now().After(scade) || ctx.Err() != nil {
			syscall.SyscallN(metodo(info, 9), uintptr(info))  // Cancel
			syscall.SyscallN(metodo(info, 10), uintptr(info)) // Close
			return 0
		}
		time.Sleep(20 * time.Millisecond)
	}
	var r comObj
	if st == asyncCompletata {
		if hr, _, _ := syscall.SyscallN(metodo(op, 8), uintptr(op), uintptr(unsafe.Pointer(&r))); !hrOK(hr) {
			r = 0
		}
	}
	syscall.SyscallN(metodo(info, 10), uintptr(info)) // Close
	if r == 0 {
		return 0
	}
	defer r.release()
	return interfaccia(r, iid)
}

// smtcGestore: il gestore dei controlli multimediali di Windows (da rilasciare).
func smtcGestore(ctx context.Context) (comObj, error) {
	nome, err := windows.UTF16FromString("Windows.Media.Control.GlobalSystemMediaTransportControlsSessionManager")
	if err != nil {
		return 0, err
	}
	var h uintptr
	if hr, _, _ := pWindowsCreateString.Call(uintptr(unsafe.Pointer(&nome[0])), uintptr(len(nome)-1), uintptr(unsafe.Pointer(&h))); !hrOK(hr) {
		return 0, fmt.Errorf("WindowsCreateString 0x%08X", uint32(hr))
	}
	defer pWindowsDeleteString.Call(h)
	var st comObj
	if hr, _, _ := pRoGetActivationFactory.Call(h, uintptr(unsafe.Pointer(&iidSmtcManagerStatics)), uintptr(unsafe.Pointer(&st))); !hrOK(hr) || st == 0 {
		return 0, fmt.Errorf("controlli multimediali non disponibili (0x%08X)", uint32(hr))
	}
	defer st.release()
	var op comObj
	if hr, _, _ := syscall.SyscallN(metodo(st, 6), uintptr(st), uintptr(unsafe.Pointer(&op))); !hrOK(hr) || op == 0 {
		return 0, fmt.Errorf("RequestAsync 0x%08X", uint32(hr))
	}
	g := winrtAspetta(ctx, op, 8*time.Second, &iidSmtcManager)
	if g == 0 {
		return 0, errors.New("Windows non ha dato i controlli multimediali")
	}
	return g, nil
}

// smtcCopertina: la copertina del brano come "data:image/...;base64,...", o "".
func smtcCopertina(ctx context.Context, prop comObj) string {
	ref := winrtOggetto(prop, 15, &iidRAStreamReference)
	if ref == 0 {
		return ""
	}
	defer ref.release()
	var op comObj
	if hr, _, _ := syscall.SyscallN(metodo(ref, 6), uintptr(ref), uintptr(unsafe.Pointer(&op))); !hrOK(hr) || op == 0 {
		return ""
	}
	// IRandomAccessStreamWithContentType: lo prendo come IContentTypeProvider (per il tipo)
	flusso := winrtAspetta(ctx, op, 4*time.Second, &iidContentTypeProv)
	if flusso == 0 {
		return ""
	}
	defer flusso.release()
	tipo := winrtTesto(flusso, 6)
	var is comObj
	if hr, _, _ := pStreamSuRAStream.Call(uintptr(flusso), uintptr(unsafe.Pointer(&iidIStream)), uintptr(unsafe.Pointer(&is))); !hrOK(hr) || is == 0 {
		return ""
	}
	defer is.release()
	var dati []byte
	buf := make([]byte, 64*1024)
	for {
		var letti uint32
		hr, _, _ := syscall.SyscallN(metodo(is, 3), uintptr(is), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&letti)))
		if !hrOK(hr) {
			return ""
		}
		dati = append(dati, buf[:letti]...)
		if len(dati) > smtcMaxCopertina {
			return "" // troppo grande per la pagina
		}
		if letti == 0 || hr == 1 { // S_FALSE: finito
			break
		}
	}
	if len(dati) == 0 {
		return ""
	}
	if !strings.HasPrefix(tipo, "image/") {
		tipo = http.DetectContentType(dati)
		if !strings.HasPrefix(tipo, "image/") {
			tipo = "image/png"
		}
	}
	return "data:" + tipo + ";base64," + base64.StdEncoding.EncodeToString(dati)
}

// smtcStato legge una volta cosa suona. copChiave/cop/copProve tengono la copertina tra un giro e
// l'altro: si rilegge solo quando cambia il brano (e qualche volta in più se non era ancora pronta).
func smtcStato(ctx context.Context, g comObj, copChiave, cop, copID *string, copProve *int) dkSmtc {
	o := dkSmtc{Ok: true}
	s := winrtOggetto(g, 6, &iidSmtcSession)
	if s == 0 {
		return o // niente suona
	}
	defer s.release()
	o.App = winrtTesto(s, 6)
	var prop comObj
	var op comObj
	if hr, _, _ := syscall.SyscallN(metodo(s, 7), uintptr(s), uintptr(unsafe.Pointer(&op))); hrOK(hr) && op != 0 {
		prop = winrtAspetta(ctx, op, 4*time.Second, &iidSmtcMediaProps)
	}
	if prop != 0 {
		defer prop.release()
		o.Titolo = winrtTesto(prop, 6)
		o.Artista = winrtTesto(prop, 9)
		if o.Artista == "" {
			o.Artista = winrtTesto(prop, 8)
		}
	}
	if pi := winrtOggetto(s, 9, &iidSmtcPlaybackInfo); pi != 0 {
		var st int32
		if hr, _, _ := syscall.SyscallN(metodo(pi, 7), uintptr(pi), uintptr(unsafe.Pointer(&st))); hrOK(hr) {
			o.Stato = smtcStati[st]
		}
		pi.release()
	}
	if tl := winrtOggetto(s, 8, &iidSmtcTimeline); tl != 0 {
		var fine, pos int64
		if hr, _, _ := syscall.SyscallN(metodo(tl, 7), uintptr(tl), uintptr(unsafe.Pointer(&fine))); hrOK(hr) {
			o.Dur = math.Round(float64(fine) / 1e7)
		}
		if hr, _, _ := syscall.SyscallN(metodo(tl, 10), uintptr(tl), uintptr(unsafe.Pointer(&pos))); hrOK(hr) {
			// Position è "com'era all'ora LastUpdatedTime" (11): Spotify, Chrome ed Edge la aggiornano solo
			// quando cambia qualcosa. Mentre suona si aggiunge il tempo passato: la barra è viva.
			var agg int64 // DateTime: centinaia di ns dal 1601 (come FILETIME)
			if o.Stato == "Playing" {
				if hr, _, _ := syscall.SyscallN(metodo(tl, 11), uintptr(tl), uintptr(unsafe.Pointer(&agg))); hrOK(hr) && agg > 0 {
					ora := time.Now().UnixNano()/100 + 116444736000000000
					if d := ora - agg; d > 0 && d < 24*3600*1e7 {
						pos += d
					}
				}
			}
			o.Pos = math.Round(float64(pos) / 1e7)
			if o.Dur > 0 && o.Pos > o.Dur {
				o.Pos = o.Dur
			}
		}
		tl.release()
	}
	k := o.App + "|" + o.Titolo + "|" + o.Artista
	if k != *copChiave {
		*copChiave, *cop, *copID, *copProve = k, "", "", 0
	}
	// la copertina a volte arriva un attimo dopo il titolo: qualche altro tentativo, poi basta
	if *cop == "" && *copProve < 4 && prop != 0 {
		*copProve++
		*cop = smtcCopertina(ctx, prop)
		if *cop != "" { // l'id si calcola una volta sola, quando arriva la copertina (non a ogni giro)
			h := sha1.Sum([]byte(*cop))
			*copID = hex.EncodeToString(h[:6])
		}
	}
	o.Img, o.CopID = *cop, *copID
	return o
}

// smtcLeggi: il filo che chiede a Windows cosa suona ogni 0,9 s, finché ctx non si chiude.
// Errore = Windows non lo permette (o non risponde) già all'inizio.
func smtcLeggi(ctx context.Context, manda func(dkSmtc)) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := pRoInitialize.Call(1) // RO_INIT_MULTITHREADED
	if hrOK(hr) {
		defer pRoUninitialize.Call()
	} else if uint32(hr) != rpcCambioModo {
		return fmt.Errorf("RoInitialize 0x%08X", uint32(hr))
	}
	g, err := smtcGestore(ctx)
	if err != nil {
		return err
	}
	defer g.release()
	copChiave, cop, copID, copProve := "\x00", "", "", 0
	t := time.NewTicker(900 * time.Millisecond)
	defer t.Stop()
	for n := 0; ; n++ {
		// 3.3.1 (fin331-07 C4): col gioco davanti ogni ~2,7 s invece di 0,9 (le onde sono ferme e il
		// titolo non si vede)
		if n%3 == 0 || !gameInFront() {
			manda(smtcStato(ctx, g, &copChiave, &cop, &copID, &copProve))
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}

// dkSmtc: l'ultima cosa che Windows ha detto sulla musica.
type dkSmtc struct {
	Ok      bool    `json:"ok"`
	Titolo  string  `json:"titolo"`
	Artista string  `json:"artista"`
	App     string  `json:"app"`
	Stato   string  `json:"stato"` // Playing, Paused, Stopped...
	Img     string  `json:"img"`
	CopID   string  `json:"-"` // id breve della copertina (calcolato una volta in smtcStato)
	Pos     float64 `json:"pos"`
	Dur     float64 `json:"dur"`
}

var (
	dkSmMu    sync.Mutex
	dkSm      dkSmtc
	dkSmAt    time.Time // quando è arrivata l'ultima riga
	dkSmStop  context.CancelFunc
	dkSmGen   int       // cambia a ogni fermata: un filo vecchio che finisce tardi non tocca quello nuovo
	dkSmNo    int       // quante volte non è partito: dopo 3 resta il modo vecchio
	dkSmFili  int       // fili lettori ancora vivi (uno fermato può metterci un attimo a finire)
	dkSmCop   string    // l'id della copertina già mandata alla pagina
	dkSmBrano string    // per allargare l'isola quando cambia brano
	dkSmAllA  time.Time // fix331-balla: ultimo allargamento per un brano nuovo
	dkSmFilm  string    // 3.3.2: il servizio di film e serie che suona ("" = musica)
	dkSmDiaA  time.Time // 3.3.2: ultima riga di diagnosi dei film in avvio.txt (al massimo una ogni 5 minuti)
	dkSmDiaR  string    // B-03: l'ultima riga scritta (si scrive solo se cambia)
	dkSmIsola bool      // 3.3.2: l'isola è sullo schermo (e vuole la musica)
	dkSmTel   time.Time // 3.3.2: la modalità TV del Telecomando vuole la musica fino a quest'ora
	dkSmTelT  *time.Timer

	dkBrAt     time.Time // dockTitoliBrowser: ultima lettura (sotto dkMusMu)
	dkBrTitoli []string
)

// dockMusicaAvvia: accende il lettore di Windows (se non c'è già). Lo chiama dockVai quando
// l'isola è sullo schermo.
func dockMusicaAvvia() {
	dkSmMu.Lock()
	// dkSmFili: se Windows si fosse bloccato in una chiamata, non accumulo fili ad ogni apertura
	if dkSmStop != nil || dkSmNo >= 3 || dkSmFili >= 2 {
		dkSmMu.Unlock()
		return
	}
	dkSmFili++
	ctx, cancel := context.WithCancel(context.Background())
	dkSmStop = cancel
	gen := dkSmGen
	dkSmMu.Unlock()
	go func() {
		defer guard("dock:musica")
		// anche dopo un errore interno (panic preso da guard) il lettore risulta spento: la prossima
		// apertura dell'isola lo fa ripartire (prima restava "acceso" sulla carta)
		defer func() {
			dkSmMu.Lock()
			dkSmFili--
			if dkSmGen == gen { // fermato da me o finito da solo: se no c'è già un filo nuovo
				dkSmStop = nil
				dkSm, dkSmAt = dkSmtc{}, time.Time{}
			}
			dkSmMu.Unlock()
		}()
		for ctx.Err() == nil {
			inizio := time.Now()
			if err := smtcLeggi(ctx, func(m dkSmtc) {
				dockMusicaNuova(m, gen) // controlla sotto il lucchetto che il filo non sia stato fermato

			}); err != nil {
				scriviAvvio("Tasso Dock, musica da Windows: " + err.Error())
			}
			if ctx.Err() != nil {
				break
			}
			dkSmMu.Lock()
			if time.Since(inizio) < 20*time.Second {
				dkSmNo++
			} else {
				dkSmNo = 0 // ha funzionato almeno 20 s: gli intoppi di prima non contano più
			}
			no := dkSmNo
			dkSmMu.Unlock()
			if no >= 3 {
				break
			}
			select {
			case <-ctx.Done():
			case <-time.After(10 * time.Second):
			}
		}
	}()
}

// dockMusicaFerma: l'isola non c'è più, il lettore si spegne.
func dockMusicaFerma() {
	dkSmMu.Lock()
	if dkSmStop != nil {
		dkSmStop()
		dkSmStop = nil // dockMusicaAvvia può ripartire subito, senza aspettare il filo vecchio
		dkSm, dkSmAt = dkSmtc{}, time.Time{}
	}
	dkSmGen++
	dkSmMu.Unlock()
}

// dockMusicaIsola (3.3.2): l'isola compare (on) o sparisce. Il lettore resta acceso finché lo vuole
// l'isola o la modalità TV del Telecomando (dockMusicaTel).
func dockMusicaIsola(on bool) {
	dkSmMu.Lock()
	dkSmIsola = on
	tv := time.Now().Before(dkSmTel)
	dkSmMu.Unlock()
	if on || tv {
		dockMusicaAvvia()
	} else {
		dockMusicaFerma()
	}
}

// dockMusicaTel (3.3.2): la modalità TV del telefono chiede cosa suona (ogni pochi secondi). Il
// lettore si accende anche con l'isola nascosta e si spegne 20 secondi dopo l'ultima richiesta
// (se intanto l'isola non è comparsa).
func dockMusicaTel() {
	const per = 20 * time.Second
	dkSmMu.Lock()
	dkSmTel = time.Now().Add(per)
	if dkSmTelT == nil {
		var controlla func()
		controlla = func() {
			defer guard("isola:musica-telecomando") // collaudo 3.3.2 (D3): un panic qui non chiude Tasso
			dkSmMu.Lock()
			if resta := time.Until(dkSmTel); resta > 0 {
				dkSmTelT = time.AfterFunc(resta+time.Second, controlla)
				dkSmMu.Unlock()
				return
			}
			dkSmTelT = nil
			isola := dkSmIsola
			dkSmMu.Unlock()
			if !isola {
				dockMusicaFerma()
			}
		}
		dkSmTelT = time.AfterFunc(per+time.Second, controlla)
	}
	dkSmMu.Unlock()
	dockMusicaAvvia()
}

// dockMusicaNuova: quello che Windows ha appena detto sulla musica. gen = la generazione del filo
// che legge: se nel frattempo dockMusicaFerma l'ha fermato, la riga non conta più (controllato
// sotto lo stesso lucchetto, così non può riscrivere un brano appena cancellato).
func dockMusicaNuova(m dkSmtc, gen int) {
	if !m.Ok {
		return
	}
	// 3.3.2: è un film anche quando lo dice solo il titolo della finestra del browser (Netflix in
	// Chrome passa a Windows il titolo della puntata, senza il nome del servizio)
	filmOra := dock.ServizioFilm(m.App, m.Titolo, m.Artista, nil) != ""
	if !filmOra && m.Stato == "Playing" && m.Titolo != "" && dock.FamigliaBrowser(m.App) != "" {
		f, _, _ := dockFilmDi(m)
		filmOra = f != ""
	}
	dkSmMu.Lock()
	if dkSmGen != gen {
		dkSmMu.Unlock()
		return
	}
	dkSm, dkSmAt = m, time.Now()
	brano := ""
	if m.Stato == "Playing" && m.Titolo != "" {
		brano = m.App + "|" + m.Titolo + "|" + m.Artista
	}
	nuovo := brano != "" && brano != dkSmBrano && dkSmBrano != ""
	if brano != "" {
		dkSmBrano = brano
	}
	// fix331-balla: due programmi che suonano (browser e un'altra app) si danno il cambio: al massimo
	// un allargamento ogni 10 secondi, se no l'isola chiusa si allarga e si stringe di continuo.
	// 3.3.2: ogni 60 secondi (anti-spam), e mai per un film o una serie (Netflix e gli altri), né
	// quando quello che suonava prima era un film (finestre dei browser lette da dockMusicaSmtc).
	if nuovo && (filmOra || dkSmFilm != "") {
		nuovo = false
	}
	// 3.3.2: lettore acceso solo per la modalità TV del Telecomando (isola nascosta): niente avvisi
	if !dkSmIsola {
		nuovo = false
	}
	if nuovo {
		if time.Since(dkSmAllA) < 60*time.Second {
			nuovo = false
		} else {
			dkSmAllA = time.Now()
		}
	}
	dkSmMu.Unlock()
	if nuovo {
		dk.mu.Lock()
		film := dk.filmDav
		dk.mu.Unlock()
		nuovo = !film // sopra un film (Netflix a schermo intero) niente avviso del brano
	}
	if nuovo {
		go dockMostraAvvisoMusica()
	}
}

// dockMusicaSmtc: la musica secondo Windows, se il lettore è acceso e ha parlato da poco.
// La copertina va alla pagina solo quando cambia (window.dock.copertina), qui c'è solo il suo id.
func dockMusicaSmtc() (map[string]interface{}, bool) {
	dkSmMu.Lock()
	m, at := dkSm, dkSmAt
	dkSmMu.Unlock()
	if at.IsZero() || time.Since(at) > 15*time.Second {
		return nil, false
	}
	// 3.3.2: film e serie (Netflix, Prime Video, Disney+, Paramount+): il nome del servizio al posto
	// del lettore; la pagina mette il colore e il segno del servizio (film: true). Dai dati della
	// sessione o, se non bastano, dal titolo delle finestre visibili (dock/film.go).
	film, nomeFilm, daSessione := dockFilmDi(m)
	dockFilmDiagnosi(m, film)
	dkSmMu.Lock()
	dkSmFilm = film
	dkSmMu.Unlock()
	if film != "" && !daSessione {
		return dockFilmSoloFinestra(film, nomeFilm), true
	}
	if m.Titolo == "" || (m.Stato != "Playing" && m.Stato != "Paused") {
		return map[string]interface{}{"titolo": "", "artista": "", "da": ""}, true
	}
	cop := ""
	if m.Img != "" && m.CopID != "" {
		cop = m.CopID
		dkSmMu.Lock()
		manda := cop != dkSmCop
		dkSmCop = cop
		dkSmMu.Unlock()
		if manda {
			dockManda("copertina", map[string]string{"id": cop, "img": m.Img})
		}
	}
	da := dockNomeLettore(m.App, m.Titolo)
	if film != "" {
		da = film
	}
	return map[string]interface{}{
		"titolo": m.Titolo, "artista": m.Artista, "da": da, "loghi": dockChiaviLogo(dock.Riconosci(da, m.App, "").ID, m.App),
		"suona": m.Stato == "Playing", "cop": cop, "pos": m.Pos, "dur": m.Dur, "film": film != "",
	}, true
}

// dockFilmSoloFinestra (3.3.2): un film visto solo dal titolo della finestra (Netflix nel browser
// senza sessione multimediale, o l'app dello Store): il servizio, e il titolo se la finestra lo dice.
// Senza titolo l'isola mostra il nome del servizio.
func dockFilmSoloFinestra(film, nome string) map[string]interface{} {
	tit := nome
	if tit == "" {
		tit = film
	}
	if r := []rune(tit); len(r) > 120 {
		tit = string(r[:120])
	}
	return map[string]interface{}{
		"titolo": tit, "artista": "", "da": film, "loghi": dockChiaviLogo(dock.Riconosci(film, "", "").ID, ""),
		// 3.3.3: senza titolo è solo la finestra del servizio aperta (catalogo, menu): non dico "suona"
		"suona": nome != "", "cop": "", "pos": 0, "dur": 0, "film": true,
	}
}

// dockFilmDi (3.3.2): il servizio di film e serie per quello che dice Windows (m), "" se non è un
// film. nome = il titolo del film o della serie ("" se non si sa). daSessione = i dati di m (titolo,
// copertina, tempo) sono del film; se no il film si vede solo dalla finestra.
func dockFilmDi(m dkSmtc) (servizio, nome string, daSessione bool) {
	sessione := m.Titolo != "" && (m.Stato == "Playing" || m.Stato == "Paused")
	if sessione {
		if s := dock.ServizioFilm(m.App, m.Titolo, m.Artista, nil); s != "" {
			return s, m.Titolo, true
		}
	}
	ff := dockFinestreFilm()
	if !sessione {
		s, n := dock.FilmDalleFinestre("", "", "", "", ff)
		return s, n, false
	}
	s, n := dock.FilmDalleFinestre(m.App, m.Titolo, m.Artista, m.Stato, ff)
	return s, n, s != "" && dock.FamigliaBrowser(m.App) != "" && n == m.Titolo
}

// dockFilmDiagnosi (3.3.2): una riga in avvio.txt per capire sul PC vero perché Netflix non compare.
// Collaudo 3.3.2 (B-03): mai titolo, artista o album (dicono cosa guardi e ascolti: sono dati
// personali). Solo il programma, lo stato e se un servizio è stato riconosciuto (sì/no). E poche
// righe: solo quando una di queste cose cambia, e al massimo una ogni 5 minuti (avvio.txt gira a
// 64 KB e le righe vere dell'avvio non devono sparire).
func dockFilmDiagnosi(m dkSmtc, film string) {
	browser := dock.FamigliaBrowser(m.App) != ""
	if !browser && film == "" {
		return
	}
	riga := dockFilmRiga(m.App, m.Stato, film)
	dkSmMu.Lock()
	scrivi := riga != dkSmDiaR && time.Since(dkSmDiaA) >= 5*time.Minute
	if scrivi {
		dkSmDiaA, dkSmDiaR = time.Now(), riga
	}
	dkSmMu.Unlock()
	if scrivi {
		scriviAvvio(riga)
	}
}

// dockFilmRiga: la riga di diagnosi, senza dati personali (solo il nome del programma: msedge.exe,
// chrome.exe...; mai titoli).
func dockFilmRiga(app, stato, film string) string {
	riconosciuto := "no"
	if film != "" {
		riconosciuto = "sì"
	}
	if app == "" {
		return "Isola, film: nessuna sessione multimediale; servizio riconosciuto dalla finestra: " + riconosciuto
	}
	if r := []rune(app); len(r) > 60 {
		app = string(r[:60])
	}
	return fmt.Sprintf("Isola, film: app=%q stato=%q; servizio riconosciuto: %s", app, stato, riconosciuto)
}

// dockFinestreFilm (3.3.2): le finestre visibili dei browser e quelle col nome di un servizio (app
// dello Store), al massimo ogni 2 secondi. Le finestre nascoste da Windows (cloaked) non ci sono;
// quelle ridotte a icona sì, segnate (contano solo per la sessione del browser che suona).
func dockFinestreFilm() []dock.FinestraFilm {
	dkFfMu.Lock()
	defer dkFfMu.Unlock()
	if time.Since(dkFfAt) < 2*time.Second {
		return dkFf
	}
	dkFfAt = time.Now()
	dkFfDav, _, _ = pForegroundWin.Call()
	dkFfRac = nil
	dkEnumWindows.Call(dkFfB, 0)
	// slice nuova ogni volta: quella di prima può essere ancora in mano a chi l'ha chiesta
	dkFf, dkFfRac = dkFfRac, nil
	return dkFf
}

var (
	dkFfMu  sync.Mutex
	dkFfAt  time.Time
	dkFf    []dock.FinestraFilm
	dkFfRac []dock.FinestraFilm // raccolta durante EnumWindows (sotto dkFfMu)
	dkFfDav uintptr             // la finestra in primo piano
	dkFfB   = windows.NewCallback(func(h, lp uintptr) uintptr {
		if v, _, _ := dkIsVisible.Call(h); v == 0 || len(dkFfRac) >= 60 {
			return 1
		}
		var cloaked uint32
		if r, _, _ := vtpDwmAttr.Call(h, 14, uintptr(unsafe.Pointer(&cloaked)), 4); r == 0 && cloaked != 0 {
			return 1 // DWMWA_CLOAKED: app dello Store chiusa o su un altro desktop
		}
		n, _, _ := dkGetWindowTextLen.Call(h)
		if n == 0 || n > 400 {
			return 1
		}
		b := make([]uint16, n+1)
		dkGetWindowText.Call(h, uintptr(unsafe.Pointer(&b[0])), n+1)
		t := windows.UTF16ToString(b)
		// il programma si chiede solo per le finestre che possono essere un browser o un servizio
		cl := dkClasse(h)
		if !strings.HasPrefix(cl, "Chrome_WidgetWin_") && cl != "MozillaWindowClass" && cl != "ApplicationFrameWindow" &&
			!dock.TitoloHaServizio(t) {
			return 1
		}
		exe := strings.ToLower(filepath.Base(processPath(dkPid(h))))
		if dock.FamigliaBrowser(exe) == "" && !dock.TitoloHaServizio(t) {
			return 1 // Discord, VS Code e le altre app fatte come Chrome
		}
		ic, _, _ := vtpIsIconic.Call(h)
		dkFfRac = append(dkFfRac, dock.FinestraFilm{Exe: exe, Titolo: t, Davanti: h == dkFfDav, Ridotta: ic != 0})
		return 1
	})
)

// dockTitoliBrowser: i titoli delle finestre dei browser (la scheda attiva di ognuna), al massimo
// ogni 3 secondi.
func dockTitoliBrowser() []string {
	dkMusMu.Lock()
	defer dkMusMu.Unlock()
	if time.Since(dkBrAt) < 3*time.Second {
		return dkBrTitoli
	}
	dkBrAt = time.Now()
	dkTitoli = nil
	dkEnumWindows.Call(dkTitoliB, 0)
	titoli := dkTitoli
	dkTitoli = nil
	// slice nuova ogni volta: quella di prima può essere ancora in mano a chi l'ha chiesta (fuori dal lock)
	nuovi := make([]string, 0, len(titoli))
	for _, x := range titoli {
		exe, t, _ := strings.Cut(x, "\x00")
		if dockNomeLettore(exe, "") == "Browser" {
			nuovi = append(nuovi, t)
		}
	}
	dkBrTitoli = nuovi
	return dkBrTitoli
}

// dockNomeLettore: il nome da mostrare per il programma che suona.
func dockNomeLettore(app, titolo string) string {
	a := strings.ToLower(app)
	switch {
	case strings.Contains(a, "spotify"):
		return "Spotify"
	case strings.Contains(a, "applemusic") || strings.Contains(a, "itunes"):
		return "Apple Music"
	case strings.Contains(a, "zune") || strings.Contains(a, "media player"):
		return "Lettore multimediale"
	case strings.Contains(a, "vlc"):
		return "VLC"
	case strings.Contains(a, "deezer"):
		return "Deezer"
	case strings.Contains(a, "tidal"):
		return "TIDAL"
	case strings.Contains(a, "amazon"):
		return "Amazon Music"
	case strings.Contains(a, "chrome"), strings.Contains(a, "msedge"), strings.Contains(a, "firefox"),
		strings.Contains(a, "opera"), strings.Contains(a, "brave"):
		return "Browser"
	}
	if i := strings.LastIndexAny(app, `\/!`); i >= 0 {
		app = app[i+1:]
	}
	return strings.TrimSuffix(strings.TrimSuffix(app, ".exe"), ".EXE")
}
