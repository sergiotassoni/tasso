package main

// Il tasto Foto dell'isola: una foto dello schermo dove sta l'isola, copiata negli appunti (pronta
// da incollare con Ctrl+V) e/o salvata in Immagini\Screenshot, come scelto nelle impostazioni.
// "Zona" apre lo strumento di cattura di Windows (lo stesso di Win+Maiusc+S): la zona la scegli
// col mouse e Windows la copia negli appunti.
// Prima di scattare l'isola sparisce, così nella foto non c'è.

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	fotoGdi32       = windows.NewLazySystemDLL("gdi32.dll")
	fotoUser32      = windows.NewLazySystemDLL("user32.dll")
	pFotoGetDC      = fotoUser32.NewProc("GetDC")
	pFotoReleaseDC  = fotoUser32.NewProc("ReleaseDC")
	pFotoCursorPos  = fotoUser32.NewProc("GetCursorPos")
	pFotoMonDaPunto = fotoUser32.NewProc("MonitorFromPoint")
	pFotoCreaDC     = fotoGdi32.NewProc("CreateCompatibleDC")
	pFotoCreaBmp    = fotoGdi32.NewProc("CreateCompatibleBitmap")
	pFotoSelect     = fotoGdi32.NewProc("SelectObject")
	pFotoBitBlt     = fotoGdi32.NewProc("BitBlt")
	pFotoDIBits     = fotoGdi32.NewProc("GetDIBits")
	pFotoDelObj     = fotoGdi32.NewProc("DeleteObject")
	pFotoDelDC      = fotoGdi32.NewProc("DeleteDC")
)

type fotoBIH struct {
	size          uint32
	width, height int32
	planes, bits  uint16
	compression   uint32
	sizeImage     uint32
	xppm, yppm    int32
	clrUsed       uint32
	clrImportant  uint32
}

var errFotoNera = errors.New("nera")

// fotoSchermoDock: il rettangolo dello schermo dove sta l'isola (o, se non c'è, quello del mouse).
func fotoSchermoDock() (x, y, w, h int32, ok bool) {
	dk.mu.Lock()
	hw := dk.hwnd
	dk.mu.Unlock()
	var mon uintptr
	if hw != 0 {
		mon, _, _ = dkMonitorFromWnd.Call(hw, 2) // MONITOR_DEFAULTTONEAREST
	}
	if mon == 0 {
		var p struct{ X, Y int32 }
		pFotoCursorPos.Call(uintptr(unsafe.Pointer(&p)))
		mon, _, _ = pFotoMonDaPunto.Call(uintptr(uint32(p.X))|uintptr(uint32(p.Y))<<32, 2)
	}
	s, okS := dkInfoSchermo(mon)
	if !okS {
		return 0, 0, 0, 0, false
	}
	return s.tutto.L, s.tutto.T, s.tutto.Larg(), s.tutto.B - s.tutto.T, true
}

// fotoScatta: lo schermo come immagine (BGRA dall'alto in basso).
func fotoScatta(x, y, w, h int32) (*image.RGBA, error) {
	if w <= 0 || h <= 0 {
		return nil, errors.New("schermo")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	scr, _, _ := pFotoGetDC.Call(0)
	if scr == 0 {
		return nil, errors.New("schermo")
	}
	defer pFotoReleaseDC.Call(0, scr)
	mem, _, _ := pFotoCreaDC.Call(scr)
	if mem == 0 {
		return nil, errors.New("memoria")
	}
	defer pFotoDelDC.Call(mem)
	bmp, _, _ := pFotoCreaBmp.Call(scr, uintptr(w), uintptr(h))
	if bmp == 0 {
		return nil, errors.New("memoria")
	}
	defer pFotoDelObj.Call(bmp)
	vecchio, _, _ := pFotoSelect.Call(mem, bmp)
	const srcCopy, captureBlt = 0x00CC0020, 0x40000000
	r, _, _ := pFotoBitBlt.Call(mem, 0, 0, uintptr(w), uintptr(h), scr, uintptr(x), uintptr(y), srcCopy|captureBlt)
	pFotoSelect.Call(mem, vecchio)
	if r == 0 {
		return nil, errors.New("schermo")
	}
	bi := fotoBIH{size: 40, width: w, height: -h, planes: 1, bits: 32}
	img := image.NewRGBA(image.Rect(0, 0, int(w), int(h)))
	if r, _, _ := pFotoDIBits.Call(mem, bmp, 0, uintptr(h), uintptr(unsafe.Pointer(&img.Pix[0])), uintptr(unsafe.Pointer(&bi)), 0); r == 0 {
		return nil, errors.New("schermo")
	}
	nera := true
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+2] = img.Pix[i+2], img.Pix[i] // BGRA -> RGBA
		img.Pix[i+3] = 255
		if nera && (img.Pix[i]|img.Pix[i+1]|img.Pix[i+2]) != 0 {
			nera = false
		}
	}
	if nera {
		return nil, errFotoNera
	}
	return img, nil
}

// fotoAppunti: mette l'immagine negli appunti (CF_DIB, che tutti i programmi sanno incollare, più
// "PNG" per quelli che lo preferiscono).
func fotoAppunti(img *image.RGBA, pngDati []byte) error {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	righe := w * 4
	dib := make([]byte, 40+righe*h)
	bi := fotoBIH{size: 40, width: int32(w), height: int32(h), planes: 1, bits: 32, sizeImage: uint32(righe * h)}
	copy(dib, unsafe.Slice((*byte)(unsafe.Pointer(&bi)), 40))
	for yy := 0; yy < h; yy++ { // dal basso in alto, BGRA
		src := img.Pix[yy*img.Stride : yy*img.Stride+righe]
		dst := dib[40+(h-1-yy)*righe:]
		for i := 0; i < righe; i += 4 {
			dst[i], dst[i+1], dst[i+2], dst[i+3] = src[i+2], src[i+1], src[i], 255
		}
	}
	globale := func(b []byte) uintptr {
		g, _, _ := pGlobalAllocK.Call(0x0002, uintptr(len(b)))
		if g == 0 {
			return 0
		}
		p, _, _ := pGlobalLockK.Call(g)
		if p == 0 {
			pGlobalFreeK.Call(g)
			return 0
		}
		copy(unsafe.Slice((*byte)(puntatore(p)), len(b)), b)
		pGlobalUnlockK.Call(g)
		return g
	}
	fzAppuntiMu.Lock()
	defer fzAppuntiMu.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	gDib := globale(dib)
	if gDib == 0 {
		return errors.New("memoria")
	}
	if !apriAppuntiFz() {
		pGlobalFreeK.Call(gDib)
		return errors.New("appunti occupati")
	}
	defer pCloseClipFz.Call()
	pEmptyClipFz.Call()
	if r, _, _ := pSetClipDataFz.Call(8, gDib); r == 0 { // CF_DIB
		pGlobalFreeK.Call(gDib)
		return errors.New("appunti")
	}
	if len(pngDati) > 0 {
		nome, _ := windows.UTF16PtrFromString("PNG")
		if f, _, _ := pRegClipFormat.Call(uintptr(unsafe.Pointer(nome))); f != 0 {
			if g := globale(pngDati); g != 0 {
				if r, _, _ := pSetClipDataFz.Call(f, g); r == 0 {
					pGlobalFreeK.Call(g)
				}
			}
		}
	}
	return nil
}

// cartellaFoto: Immagini\Screenshot (la stessa di Win+Stamp).
func cartellaFoto() string {
	if p := cartellaNota(windows.FOLDERID_Screenshots); p != "" {
		return p
	}
	if p := cartellaNota(windows.FOLDERID_Pictures); p != "" {
		return filepath.Join(p, "Screenshots")
	}
	return ""
}

// dkFotoInCorso: vero mentre il tasto Foto tiene nascosta l'isola per scattare (dockGuardaDavanti
// non la deve rimostrare in quei momenti).
var dkFotoInCorso atomic.Bool

// fotoIsolaVisibile: la finestra dell'isola è sullo schermo (allora può essere finita nella foto).
func fotoIsolaVisibile() bool {
	dk.mu.Lock()
	hw := dk.hwnd
	dk.mu.Unlock()
	if hw == 0 {
		return false
	}
	v, _, _ := dkIsVisible.Call(hw)
	return v != 0
}

// fotoCartellaSicura: Tasso gira da amministratore e la cartella delle foto la decide l'utente
// (HKCU). Prima di scriverci controllo che nessun pezzo del percorso sia un collegamento o una
// giunzione e che non sia una cartella di sistema: così Tasso scrive solo dove l'utente stesso
// potrebbe scrivere. Niente token di altri programmi (gli antivirus lo guardano con sospetto).
func fotoCartellaSicura(d string) error {
	d = filepath.Clean(d)
	if !filepath.IsAbs(d) || strings.HasPrefix(d, `\`) {
		return errors.New("cartella delle foto strana")
	}
	low := strings.ToLower(d) + `\`
	for _, env := range []string{"SystemRoot", "ProgramFiles", "ProgramFiles(x86)", "ProgramData"} {
		if v := os.Getenv(env); v != "" && strings.HasPrefix(low, strings.ToLower(filepath.Clean(v))+`\`) {
			return errors.New("cartella delle foto di sistema")
		}
	}
	if len(d) <= 3 {
		return errors.New("cartella delle foto: la radice del disco") // mai le foto in C:\
	}
	// il profilo di un altro utente no: solo il proprio
	if pr := cartelleVere.Profilo; pr != "" {
		prl := strings.ToLower(filepath.Clean(pr)) + `\`
		utenti := strings.ToLower(filepath.Dir(filepath.Clean(pr))) + `\`
		if strings.HasPrefix(low, utenti) && !strings.HasPrefix(low, prl) {
			return errors.New("cartella delle foto di un altro utente")
		}
	}
	vol := filepath.VolumeName(d)
	cur := vol + `\`
	for _, pz := range strings.Split(strings.TrimPrefix(d[len(vol):], `\`), `\`) {
		if pz == "" {
			continue
		}
		cur = filepath.Join(cur, pz)
		pp, err := windows.UTF16PtrFromString(cur)
		if err != nil {
			return err
		}
		att, err := windows.GetFileAttributes(pp)
		if err == windows.ERROR_FILE_NOT_FOUND || err == windows.ERROR_PATH_NOT_FOUND {
			return nil // il resto lo creo io: cartelle nuove, vere
		}
		if err != nil {
			return err
		}
		if att&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
			return errors.New("cartella delle foto strana")
		}
		if att&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			// le cartelle di OneDrive sono reparse point "cloud" e vanno bene; collegamenti e
			// giunzioni (i tag "surrogato di nome", bit 0x20000000) no
			var fd windows.Win32finddata
			h, err := windows.FindFirstFile(pp, &fd)
			if err != nil {
				return err
			}
			windows.FindClose(h)
			if fd.Reserved0&0x20000000 != 0 {
				return errors.New("cartella delle foto con un collegamento")
			}
		}
	}
	return nil
}

// fotoSalva: salva il PNG in Immagini\Screenshot. Il file è sempre nuovo (O_EXCL): un file che
// c'è già, o un collegamento con quel nome, non si apre e non si svuota mai.
func fotoSalva(dati []byte) error {
	d := cartellaFoto()
	if d == "" {
		return errors.New("cartella delle foto sconosciuta")
	}
	if err := fotoCartellaSicura(d); err != nil {
		return err
	}
	if err := os.MkdirAll(d, 0o755); err != nil {
		return err
	}
	nome := "Tasso " + time.Now().Format("2006-01-02 15.04.05")
	for i := 1; i <= 5; i++ {
		p := filepath.Join(d, nome+".png")
		if i > 1 {
			p = filepath.Join(d, nome+" ("+string(rune('0'+i))+").png")
		}
		fh, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return err
		}
		_, err = fh.Write(dati)
		if e := fh.Close(); err == nil {
			err = e
		}
		if err != nil {
			os.Remove(p)
		}
		return err
	}
	return os.ErrExist
}

// dockFoto: il tasto Foto. Risponde subito; il risultato arriva come evento "foto".
func dockFoto() string {
	f := dockImp().Foto
	if f.Prende == "zona" {
		openURL("ms-screenclip:") // lo strumento di Windows, come utente normale
		return "ok"
	}
	// doppio clic sul tasto Foto: una foto sola
	if !dkFotoInCorso.CompareAndSwap(false, true) { // dockGuardaDavanti non rimostra l'isola mentre scatto
		return "ok"
	}
	go func() {
		defer guard("dock:foto")
		defer dkFotoInCorso.Store(false)
		var img *image.RGBA
		err := errors.New("schermo")
		// l'isola non deve finire nella foto: se un altro giro l'ha rimostrata, la rinascondo e riscatto
		for prova := 0; prova < 3; prova++ {
			dockVai(dkNascosto)
			time.Sleep(350 * time.Millisecond)
			x, y, w, h, ok := fotoSchermoDock()
			if !ok {
				img, err = nil, errors.New("schermo")
				break
			}
			img, err = fotoScatta(x, y, w, h)
			if !fotoIsolaVisibile() {
				break
			}
			img, err = nil, errors.New("schermo") // l'isola era sullo schermo: questa foto non va
		}
		dkFotoInCorso.Store(false)
		dockChiudi() // G2-N9: con "solo tasto" o sopra un film resta nascosta (prima tornava visibile per 1 s)
		ev := map[string]interface{}{"ok": false}
		switch {
		case errors.Is(err, errFotoNera):
			ev["perche"] = "nera"
		case err != nil:
			ev["perche"] = "errore"
		default:
			var buf bytes.Buffer
			if e := png.Encode(&buf, img); e != nil {
				ev["perche"] = "errore"
				break
			}
			copiaKo := false
			if f.Fa != "salva" {
				if e := fotoAppunti(img, buf.Bytes()); e == nil {
					ev["copiata"] = true
				} else {
					copiaKo = true
					logPanic("dock:foto", "appunti: "+e.Error(), nil)
				}
			}
			if f.Fa != "copia" {
				if e := fotoSalva(buf.Bytes()); e == nil {
					ev["salvata"] = true
				} else {
					logPanic("dock:foto", "salva: "+e.Error(), nil)
				}
			}
			ev["ok"] = ev["copiata"] == true || ev["salvata"] == true
			ev["fa"] = f.Fa
			if ev["ok"] != true && copiaKo && f.Fa != "copia" {
				ev["perche"] = "entrambe" // né copiata né salvata
			} else if ev["ok"] != true {
				// la foto c'era: dico cosa non è andato (gli appunti o la cartella), non "Windows"
				if copiaKo {
					ev["perche"] = "appunti"
				} else {
					ev["perche"] = "salva"
				}
			}
		}
		if !dockEventoMostra("foto", ev, 5*time.Second, false) {
			// come l'isola: se è riuscita solo a metà lo dico
			t := "Foto non riuscita."
			cp, sv := ev["copiata"] == true, ev["salvata"] == true
			switch {
			case cp && sv:
				t = "Foto copiata e salvata."
			case cp && f.Fa != "copia":
				t = "Foto copiata, ma non salvata nella cartella Screenshot."
			case sv && f.Fa != "salva":
				t = "Foto salvata, ma non copiata negli appunti."
			case ev["ok"] == true:
				t = "Foto fatta."
			}
			trayAvviso("Foto", t, false)
		}
	}()
	return "ok"
}

// dockApriFoto: apre Immagini\Screenshot.
func dockApriFoto() string {
	d := cartellaFoto()
	if d == "" || !dirExists(d) {
		return "La cartella delle foto non c'è ancora."
	}
	if !openUser(d, "") {
		return "Non riesco ad aprire la cartella."
	}
	return "ok"
}
