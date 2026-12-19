//go:build windows

package main

// Tasso Telecomando: cattura dello schermo per il telefono (3.3.2: quello scelto sul telefono, di
// base il principale; elenco degli schermi qui sotto, telElencaMonitor).
//
// Prima scelta: DXGI Desktop Duplication (la "copia del desktop" della scheda video, la stessa che
// usano i programmi per registrare lo schermo): veloce, funziona anche con i giochi a schermo
// intero e dice quando lo schermo non è cambiato (niente da mandare). Scritta in Go puro con le
// chiamate COM fatte a mano (tabella dei metodi), senza librerie esterne.
// Se non va (PC vecchi, schermo ruotato, portatili con due schede video dove lo schermo è
// sull'altra, schermata di sicurezza di Windows), si usa GDI (BitBlt), più lenta ma ovunque.
// Ogni 5 secondi si riprova DXGI.
//
// L'immagine esce già ridotta (lato lungo al massimo maxLato) per il JPEG.

import (
	"bytes"
	"errors"
	"image"
	"runtime/debug"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"tasso/telecomando"
)

var (
	telD3D11              = windows.NewLazySystemDLL("d3d11.dll")
	telDXGI               = windows.NewLazySystemDLL("dxgi.dll")
	telD3D11CreateDevice  = telD3D11.NewProc("D3D11CreateDevice")
	telCreateDXGIFactory1 = telDXGI.NewProc("CreateDXGIFactory1")

	telGdi32           = windows.NewLazySystemDLL("gdi32.dll")
	telGetDC           = user32.NewProc("GetDC")
	telReleaseDC       = user32.NewProc("ReleaseDC")
	telCreateCompatDC  = telGdi32.NewProc("CreateCompatibleDC")
	telDeleteDC        = telGdi32.NewProc("DeleteDC")
	telCreateDIBSect   = telGdi32.NewProc("CreateDIBSection")
	telSelectObject    = telGdi32.NewProc("SelectObject")
	telDeleteObject    = telGdi32.NewProc("DeleteObject")
	telBitBlt          = telGdi32.NewProc("BitBlt")
	telGdiFlush        = telGdi32.NewProc("GdiFlush")
	iidIDXGIFactory1   = windows.GUID{Data1: 0x770aae78, Data2: 0xf26f, Data3: 0x4dba, Data4: [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}}
	iidIDXGIOutput1    = windows.GUID{Data1: 0x00cddea8, Data2: 0x939b, Data3: 0x4b83, Data4: [8]byte{0xa3, 0x40, 0xa6, 0x85, 0x22, 0x66, 0x66, 0xcc}}
	iidID3D11Texture2D = windows.GUID{Data1: 0x6f15aaf2, Data2: 0xd208, Data3: 0x4e89, Data4: [8]byte{0x9a, 0xb4, 0x48, 0x95, 0x35, 0xd3, 0x4f, 0x9c}}
)

const (
	dxgiErrNotFound    = 0x887A0002
	dxgiErrWaitTimeout = 0x887A0027
	dxgiErrAccessLost  = 0x887A0026
)

// telCom: il metodo numero n della tabella dei metodi di un oggetto COM.
func telCom(obj uintptr, n int, args ...uintptr) uintptr {
	p := *(*unsafe.Pointer)(unsafe.Pointer(&obj))
	tab := *(*unsafe.Pointer)(p)
	fn := *(*uintptr)(unsafe.Add(tab, n*int(unsafe.Sizeof(uintptr(0)))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return r
}

func telComLibera(obj *uintptr) {
	if *obj != 0 {
		telCom(*obj, 2) // IUnknown::Release
		*obj = 0
	}
}

func telHrErr(cosa string, hr uintptr) error {
	return errors.New(cosa + ": 0x" + string(telHex(uint32(hr))))
}

func telHex(v uint32) []byte {
	const c = "0123456789ABCDEF"
	b := make([]byte, 8)
	for i := 7; i >= 0; i-- {
		b[i] = c[v&0xF]
		v >>= 4
	}
	return b
}

func telFallito(hr uintptr) bool { return int32(uint32(hr)) < 0 }

// strutture di DXGI e Direct3D 11 (solo i campi che servono, con la loro disposizione vera)
type dxgiOutputDesc struct {
	nome      [32]uint16
	sx, su    int32 // DesktopCoordinates
	dx, giu   int32
	attaccato int32
	rotazione uint32
	monitor   uintptr
}

type dxgiDuplDesc struct {
	w, h, refNum, refDen, formato, scansione, scala uint32
	rotazione                                       uint32
	inMemoria                                       int32
}

type d3dTex2DDesc struct {
	w, h, mip, array, formato, campioni, qualita, uso, bind, cpu, misc uint32
}

type d3dMappato struct {
	dati   uintptr
	riga   uint32
	strato uint32
}

// telElencaMonitor (3.3.2): gli schermi attaccati, da tutte le schede video (DXGI EnumOutputs),
// con nome di Windows, posizione nel desktop virtuale e grandezza in pixel veri. nil se DXGI non va
// (allora si usa solo lo schermo principale, come prima).
func telElencaMonitor() (l []telecomando.Monitor) {
	defer func() {
		if r := recover(); r != nil {
			l = nil
		}
	}()
	if telCreateDXGIFactory1.Find() != nil {
		return nil
	}
	var fab uintptr
	if hr, _, _ := telCreateDXGIFactory1.Call(uintptr(unsafe.Pointer(&iidIDXGIFactory1)), uintptr(unsafe.Pointer(&fab))); telFallito(hr) {
		return nil
	}
	defer telComLibera(&fab)
	for i := 0; i < 8; i++ {
		var a uintptr
		hr := telCom(fab, 7, uintptr(i), uintptr(unsafe.Pointer(&a))) // IDXGIFactory::EnumAdapters
		if uint32(hr) == dxgiErrNotFound || telFallito(hr) {
			break
		}
		for j := 0; j < 16; j++ {
			var o uintptr
			hr := telCom(a, 7, uintptr(j), uintptr(unsafe.Pointer(&o))) // IDXGIAdapter::EnumOutputs
			if uint32(hr) == dxgiErrNotFound || telFallito(hr) {
				break
			}
			var od dxgiOutputDesc
			if hr := telCom(o, 7, uintptr(unsafe.Pointer(&od))); !telFallito(hr) && od.attaccato != 0 { // GetDesc
				l = append(l, telecomando.Monitor{ID: windows.UTF16ToString(od.nome[:]), X: int(od.sx), Y: int(od.su),
					W: int(od.dx - od.sx), H: int(od.giu - od.su), Principale: od.sx == 0 && od.su == 0, Ruotato: od.rotazione > 1})
			}
			telComLibera(&o)
		}
		telComLibera(&a)
	}
	return l
}

// telMonElenco: l'elenco degli schermi riletto al massimo ogni 2 secondi (la cattura lo chiede a
// ogni fotogramma, la pagina del telefono ogni 2 secondi).
var telMonElenco struct {
	mu sync.Mutex
	l  []telecomando.Monitor
	at time.Time
}

func telMonitorAdesso() []telecomando.Monitor {
	c := &telMonElenco
	c.mu.Lock()
	defer c.mu.Unlock()
	// 3.3.3 (T1-N7): memoria di 15 s (prima 2): niente DXGI rifatto ogni 2 s in partita. Uno schermo
	// staccato si nota lo stesso subito: la cattura dà errore e azzera la memoria (telMonitorRileggi).
	if c.at.IsZero() || time.Since(c.at) > 15*time.Second {
		c.l = telElencaMonitor()
		c.at = time.Now()
	}
	return append([]telecomando.Monitor(nil), c.l...)
}

// telMonitorRileggi (T1-N7): al prossimo giro l'elenco degli schermi si rilegge.
func telMonitorRileggi() {
	telMonElenco.mu.Lock()
	telMonElenco.at = time.Time{}
	telMonElenco.mu.Unlock()
}

// telMonitor: lo schermo scelto dal telefono (in memoria, per tutti i telefoni: una sola cattura).
var telMonitor = &telecomando.SceltaMonitor{Elenca: telMonitorAdesso}

// telBersaglio: lo schermo da catturare e su cui vanno i tocchi. Se Windows non dà l'elenco, lo
// schermo principale (0,0 con la grandezza di GetSystemMetrics), come prima della 3.3.2.
func telBersaglio() telecomando.Monitor {
	if m, ok := telMonitor.Attuale(); ok {
		return m
	}
	return telecomando.Monitor{X: 0, Y: 0, W: telMetrica(0), H: telMetrica(1), Principale: true}
}

// telDxgi: la copia del desktop di uno schermo.
type telDxgi struct {
	dev, ctx, dupl, staging uintptr
	w, h                    int
	pronta                  bool // c'è già un fotogramma copiato in staging
}

func (d *telDxgi) chiudi() {
	telComLibera(&d.staging)
	telComLibera(&d.dupl)
	telComLibera(&d.ctx)
	telComLibera(&d.dev)
	d.pronta = false
}

// apri trova la scheda video che mostra lo schermo id (nome di Windows; "" = il principale, quello
// in 0,0) e ne chiede la copia.
func (d *telDxgi) apri(id string) error {
	if err := telCreateDXGIFactory1.Find(); err != nil {
		return err
	}
	var fab uintptr
	if hr, _, _ := telCreateDXGIFactory1.Call(uintptr(unsafe.Pointer(&iidIDXGIFactory1)), uintptr(unsafe.Pointer(&fab))); telFallito(hr) {
		return telHrErr("CreateDXGIFactory1", hr)
	}
	defer telComLibera(&fab)
	var scheda, uscita uintptr
	for i := 0; scheda == 0 && i < 8; i++ {
		var a uintptr
		hr := telCom(fab, 7, uintptr(i), uintptr(unsafe.Pointer(&a))) // IDXGIFactory::EnumAdapters
		if uint32(hr) == dxgiErrNotFound || telFallito(hr) {
			break
		}
		for j := 0; j < 16; j++ {
			var o uintptr
			hr := telCom(a, 7, uintptr(j), uintptr(unsafe.Pointer(&o))) // IDXGIAdapter::EnumOutputs
			if uint32(hr) == dxgiErrNotFound || telFallito(hr) {
				break
			}
			var od dxgiOutputDesc
			telCom(o, 7, uintptr(unsafe.Pointer(&od))) // IDXGIOutput::GetDesc
			questo := od.sx == 0 && od.su == 0
			if id != "" {
				questo = windows.UTF16ToString(od.nome[:]) == id
			}
			if od.attaccato != 0 && questo {
				if od.rotazione > 1 {
					telComLibera(&o)
					telComLibera(&a)
					return errors.New("schermo ruotato")
				}
				scheda, uscita = a, o
				break
			}
			telComLibera(&o)
		}
		if scheda == 0 {
			telComLibera(&a)
		}
	}
	if scheda == 0 {
		return errors.New("schermo non trovato")
	}
	defer telComLibera(&scheda)
	defer telComLibera(&uscita)
	var livello uint32
	// D3D_DRIVER_TYPE_UNKNOWN (0) con una scheda scelta; 0x20 = BGRA_SUPPORT; 7 = D3D11_SDK_VERSION
	hr, _, _ := telD3D11CreateDevice.Call(scheda, 0, 0, 0x20, 0, 0, 7,
		uintptr(unsafe.Pointer(&d.dev)), uintptr(unsafe.Pointer(&livello)), uintptr(unsafe.Pointer(&d.ctx)))
	if telFallito(hr) {
		d.chiudi()
		return telHrErr("D3D11CreateDevice", hr)
	}
	var u1 uintptr
	if hr := telCom(uscita, 0, uintptr(unsafe.Pointer(&iidIDXGIOutput1)), uintptr(unsafe.Pointer(&u1))); telFallito(hr) {
		d.chiudi()
		return telHrErr("IDXGIOutput1", hr)
	}
	defer telComLibera(&u1)
	if hr := telCom(u1, 22, d.dev, uintptr(unsafe.Pointer(&d.dupl))); telFallito(hr) { // DuplicateOutput
		d.chiudi()
		return telHrErr("DuplicateOutput", hr)
	}
	var dd dxgiDuplDesc
	telCom(d.dupl, 7, uintptr(unsafe.Pointer(&dd))) // IDXGIOutputDuplication::GetDesc
	if dd.rotazione > 1 {
		d.chiudi()
		return errors.New("schermo ruotato")
	}
	d.w, d.h = int(dd.w), int(dd.h)
	if d.w <= 0 || d.h <= 0 {
		d.chiudi()
		return errors.New("grandezza dello schermo sconosciuta")
	}
	return nil
}

// prendi copia il fotogramma nuovo (se c'è) e lo riduce in dst. nuova = falso: niente di nuovo.
func (d *telDxgi) prendi(dst *image.RGBA) (nuova bool, err error) {
	var info [64]byte // DXGI_OUTDUPL_FRAME_INFO (48 byte) con margine
	var ris uintptr
	hr := telCom(d.dupl, 8, 16, uintptr(unsafe.Pointer(&info[0])), uintptr(unsafe.Pointer(&ris))) // AcquireNextFrame, 16 ms
	if uint32(hr) == dxgiErrWaitTimeout {
		return false, nil // niente di nuovo sullo schermo
	}
	if telFallito(hr) {
		return false, telHrErr("AcquireNextFrame", hr)
	}
	ultimaFoto := *(*int64)(unsafe.Pointer(&info[0])) // LastPresentTime: 0 = si è mosso solo il mouse
	if ultimaFoto != 0 || !d.pronta {
		var tex uintptr
		if hr := telCom(ris, 0, uintptr(unsafe.Pointer(&iidID3D11Texture2D)), uintptr(unsafe.Pointer(&tex))); !telFallito(hr) {
			if d.staging == 0 {
				var td d3dTex2DDesc
				telCom(tex, 10, uintptr(unsafe.Pointer(&td))) // ID3D11Texture2D::GetDesc
				td.mip, td.array, td.campioni, td.qualita = 1, 1, 1, 0
				td.uso, td.bind, td.cpu, td.misc = 3, 0, 0x20000, 0 // STAGING, lettura dalla CPU
				if hr := telCom(d.dev, 5, uintptr(unsafe.Pointer(&td)), 0, uintptr(unsafe.Pointer(&d.staging))); telFallito(hr) {
					d.staging = 0
					telComLibera(&tex)
					telComLibera(&ris)
					telCom(d.dupl, 14) // ReleaseFrame
					return false, telHrErr("CreateTexture2D", hr)
				}
			}
			telCom(d.ctx, 47, d.staging, tex) // CopyResource
			telComLibera(&tex)
			d.pronta = true
			// 3.3.2: il primo fotogramma senza un disegno vero (LastPresentTime 0) può essere vuoto (grigio
			// sul telefono per secondi, finché qualcosa cambia sullo schermo): non conta come immagine nuova,
			// la prima immagine la fa GDI (telCattura)
			nuova = ultimaFoto != 0
		}
	}
	telComLibera(&ris)
	telCom(d.dupl, 14) // ReleaseFrame
	if !nuova {
		return false, nil
	}
	return true, d.rileggi(dst)
}

// rileggi riduce in dst l'ultimo fotogramma copiato (anche quando lo schermo è fermo e serve
// un'immagine di grandezza diversa).
func (d *telDxgi) rileggi(dst *image.RGBA) error {
	if !d.pronta || d.staging == 0 {
		return errors.New("nessun fotogramma")
	}
	var m d3dMappato
	if hr := telCom(d.ctx, 14, d.staging, 0, 1, 0, uintptr(unsafe.Pointer(&m))); telFallito(hr) { // Map, READ
		return telHrErr("Map", hr)
	}
	defer telCom(d.ctx, 15, d.staging, 0) // Unmap
	if m.dati == 0 || int(m.riga) < d.w*4 {
		return errors.New("Map vuota")
	}
	telLeggiPixel(dst, m.dati, d.w, d.h, int(m.riga))
	return nil
}

// telLeggiPixel riduce i pixel di Windows (memoria fuori da Go) in dst. Con SetPanicOnFault un
// errore di accesso diventa un panic che recover prende, invece di chiudere Tasso.
func telLeggiPixel(dst *image.RGBA, indirizzo uintptr, w, h, riga int) {
	vecchio := debug.SetPanicOnFault(true)
	defer debug.SetPanicOnFault(vecchio)
	p := *(*unsafe.Pointer)(unsafe.Pointer(&indirizzo))
	telecomando.RiduciBGRA(dst, unsafe.Slice((*byte)(p), riga*(h-1)+w*4), w, h, riga)
}

// telGdi: BitBlt di uno schermo in una bitmap di Tasso (DIB a 32 bit).
type telGdi struct {
	dc, bmp, vecchio uintptr
	bits             uintptr
	w, h             int
}

func (g *telGdi) chiudi() {
	if g.dc != 0 {
		if g.vecchio != 0 {
			telSelectObject.Call(g.dc, g.vecchio)
		}
		telDeleteDC.Call(g.dc)
	}
	if g.bmp != 0 {
		telDeleteObject.Call(g.bmp)
	}
	*g = telGdi{}
}

// prendi copia lo schermo r (coordinate del desktop virtuale: negative a sinistra o sopra del
// principale; il DC di GetDC(0) copre tutto il desktop virtuale).
func (g *telGdi) prendi(dst *image.RGBA, r telecomando.Rett) error {
	w, h := r.W, r.H
	if w <= 0 || h <= 0 {
		return errors.New("schermo non trovato")
	}
	schermo, _, _ := telGetDC.Call(0)
	if schermo == 0 {
		return errors.New("GetDC")
	}
	defer telReleaseDC.Call(0, schermo)
	if g.dc == 0 || g.w != w || g.h != h {
		g.chiudi()
		g.dc, _, _ = telCreateCompatDC.Call(schermo)
		if g.dc == 0 {
			return errors.New("CreateCompatibleDC")
		}
		// BITMAPINFOHEADER: altezza negativa = righe dall'alto in basso, 32 bit, BI_RGB
		bi := struct {
			size              uint32
			w, h              int32
			piani, bit        uint16
			comp, dim         uint32
			xppm, yppm        int32
			usati, importanti uint32
		}{size: 40, w: int32(w), h: -int32(h), piani: 1, bit: 32}
		g.bmp, _, _ = telCreateDIBSect.Call(schermo, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&g.bits)), 0, 0)
		if g.bmp == 0 || g.bits == 0 {
			g.chiudi()
			return errors.New("CreateDIBSection")
		}
		g.vecchio, _, _ = telSelectObject.Call(g.dc, g.bmp)
		g.w, g.h = w, h
	}
	// SRCCOPY | CAPTUREBLT (anche le finestre trasparenti)
	if ok, _, _ := telBitBlt.Call(g.dc, 0, 0, uintptr(w), uintptr(h), schermo, uintptr(r.X), uintptr(r.Y), 0x00CC0020|0x40000000); ok == 0 {
		return errors.New("BitBlt")
	}
	telGdiFlush.Call()
	telLeggiPixel(dst, g.bits, w, h, w*4)
	return nil
}

// telCatturaStato: una sola cattura alla volta (la chiama solo il giro del server).
var telCat struct {
	mu     sync.Mutex
	dxgi   telDxgi
	dxgiOK bool
	dxgiNo time.Time // DXGI non è partita: GDI fino a 5 s dopo
	// 3.3.3 (T1-N8): errori di fila di DXGI aperta: dal terzo, GDI per 5 s (niente riaperture a ogni fotogramma)
	dxgiErr int
	gdi     telGdi
	dst     *image.RGBA
	prima   []byte              // l'ultima immagine mandata, per non rimandare uno schermo uguale
	modo    string              // "dxgi" o "gdi", per i registri
	bers    telecomando.Monitor // 3.3.2: lo schermo aperto adesso (scelto sul telefono)
}

// telCattura: lo schermo scelto sul telefono (di base il principale) ridotto (lato lungo al massimo maxLato).
func telCattura(maxLato int) (img *image.RGBA, nuova bool, err error) {
	c := &telCat
	c.mu.Lock()
	defer c.mu.Unlock()
	defer func() {
		if r := recover(); r != nil {
			c.dxgi.chiudi()
			c.dxgiOK = false
			c.dxgiNo = time.Now()
			img, nuova, err = nil, false, errors.New("errore nella cattura")
		}
	}()
	// 3.3.2: schermo scelto cambiato (o sparito: si torna al principale): si riapre tutto su quello
	b := telBersaglio()
	if b != c.bers {
		if c.bers.W > 0 && b.ID != c.bers.ID {
			scriviAvvio("Telecomando: schermo " + b.ID)
		}
		c.bers = b
		c.dxgi.chiudi()
		c.dxgiOK = false
		c.dxgiNo = time.Time{}
		c.gdi.chiudi()
		c.prima = nil
	}
	// la grandezza dello schermo vero (per ridurre): da DXGI se aperta, se no da Windows
	if !c.dxgiOK && time.Since(c.dxgiNo) > 5*time.Second {
		if e := c.dxgi.apri(b.ID); e == nil {
			c.dxgiOK = true
			c.gdi.chiudi()
			if c.modo != "dxgi" {
				scriviAvvio("Telecomando: cattura dello schermo con DXGI")
			}
			c.modo = "dxgi"
		} else {
			c.dxgiNo = time.Now()
			telMonitorRileggi() // T1-N7: forse lo schermo non c'è più
			if c.modo != "gdi" {
				scriviAvvio("Telecomando: DXGI non disponibile (" + e.Error() + "), uso GDI")
			}
			c.modo = "gdi"
		}
	}
	w, h := b.W, b.H
	if c.dxgiOK {
		w, h = c.dxgi.w, c.dxgi.h
	}
	rw, rh := telecomando.Ridotte(w, h, maxLato)
	if rw <= 0 || rh <= 0 {
		return nil, false, errors.New("schermo non trovato")
	}
	if c.dst == nil || c.dst.Rect.Dx() != rw || c.dst.Rect.Dy() != rh {
		c.dst = image.NewRGBA(image.Rect(0, 0, rw, rh))
		c.prima = nil
	}
	if c.dxgiOK {
		n, e := c.dxgi.prendi(c.dst)
		if e != nil {
			// schermo cambiato, schermata di sicurezza, gioco che cambia modalità: si riapre
			c.dxgi.chiudi()
			c.dxgiOK = false
			c.dxgiErr++
			if c.dxgiErr >= 3 {
				c.dxgiNo = time.Now() // T1-N8: GDI per 5 s
				c.dxgiErr = 0
			} else {
				c.dxgiNo = time.Time{}
			}
			telMonitorRileggi() // T1-N7
			if c.prima == nil {
				return nil, false, e
			}
			return c.dst, false, nil
		}
		c.dxgiErr = 0
		if !n {
			if c.prima != nil {
				return c.dst, false, nil
			}
			// 3.3.2: prima immagine (telecomando appena acceso) o di un'altra grandezza con lo schermo fermo:
			// subito con GDI, così il telefono vede lo schermo vero in un attimo; se GDI non va, l'ultimo
			// fotogramma di DXGI
			eg := c.gdi.prendi(c.dst, b.Rett())
			c.gdi.chiudi() // con DXGI la bitmap di GDI (grande come lo schermo) non serve più
			if eg != nil && c.dxgi.rileggi(c.dst) != nil {
				return nil, false, nil
			}
		}
	} else if e := c.gdi.prendi(c.dst, b.Rett()); e != nil {
		return nil, false, e
	}
	// uguale all'ultima mandata: niente di nuovo (schermo fermo, solo il mouse che si muove)
	if c.prima != nil && bytes.Equal(c.prima, c.dst.Pix) {
		return c.dst, false, nil
	}
	c.prima = append(c.prima[:0], c.dst.Pix...)
	return c.dst, true, nil
}

// telCatturaChiudi libera la scheda video e la bitmap (telecomando spento).
func telCatturaChiudi() {
	telCat.mu.Lock()
	defer telCat.mu.Unlock()
	telCat.dxgi.chiudi()
	telCat.dxgiOK = false
	telCat.gdi.chiudi()
	telCat.dst, telCat.prima = nil, nil
	telCat.bers = telecomando.Monitor{}
}
