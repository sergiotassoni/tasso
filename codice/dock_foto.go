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

// dockFoto: il tasto Foto. Risponde subito; il risultato arriva come evento "foto".
func dockFoto() string {
	f := dockImp().Foto
	if f.Prende == "zona" {
		openURL("ms-screenclip:") // lo strumento di Windows, come utente normale
		return "ok"
	}
	go func() {
		defer guard("dock:foto")
		dockVai(dkNascosto) // l'isola non deve finire nella foto
		time.Sleep(350 * time.Millisecond)
		x, y, w, h, ok := fotoSchermoDock()
		var img *image.RGBA
		err := errors.New("schermo")
		if ok {
			img, err = fotoScatta(x, y, w, h)
		}
		dockVai(dkFilo)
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
			if f.Fa != "salva" {
				if e := fotoAppunti(img, buf.Bytes()); e == nil {
					ev["copiata"] = true
				} else {
					logPanic("dock:foto", "appunti: "+e.Error(), nil)
				}
			}
			if f.Fa != "copia" {
				if d := cartellaFoto(); d != "" && os.MkdirAll(d, 0o755) == nil {
					p := filepath.Join(d, "Tasso "+time.Now().Format("2006-01-02 15.04.05")+".png")
					if e := os.WriteFile(p, buf.Bytes(), 0o644); e == nil {
						ev["salvata"] = true
					} else {
						logPanic("dock:foto", "salva: "+e.Error(), nil)
					}
				}
			}
			ev["ok"] = ev["copiata"] == true || ev["salvata"] == true
			if ev["ok"] != true {
				ev["perche"] = "errore"
			}
		}
		if !dockEventoMostra("foto", ev, 6*time.Second, false) {
			t := "Foto non riuscita."
			if ev["ok"] == true {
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
