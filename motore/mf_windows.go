// Tasso Cattura - foto e clip dei tuoi giochi.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

//go:build windows

package motore

// Codifica con Media Foundation di Windows: H.264 con la scheda video (NVIDIA, AMD o Intel) se
// c'è, altrimenti con il codificatore di Windows sul processore; AAC per l'audio.
// Gli encoder della scheda video sono "asincroni" (si parlano con eventi): sono gestiti tutti e due.

import (
	"errors"
	"fmt"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	mfplat               = windows.NewLazySystemDLL("mfplat.dll")
	pMFStartup           = mfplat.NewProc("MFStartup")
	pMFCreateMediaType   = mfplat.NewProc("MFCreateMediaType")
	pMFCreateSample      = mfplat.NewProc("MFCreateSample")
	pMFCreateMemoryBuffr = mfplat.NewProc("MFCreateMemoryBuffer")
	pMFTEnumEx           = mfplat.NewProc("MFTEnumEx")

	catVideoEncoder = guid(0xf79eac7d, 0xe545, 0x4387, 0xbd, 0xee, 0xd6, 0x47, 0xd7, 0xbd, 0xe4, 0x2a)
	mtVideo         = guid(0x73646976, 0x0000, 0x0010, 0x80, 0x00, 0x00, 0xAA, 0x00, 0x38, 0x9B, 0x71)
	mtAudio         = guid(0x73647561, 0x0000, 0x0010, 0x80, 0x00, 0x00, 0xAA, 0x00, 0x38, 0x9B, 0x71)
	fmtNV12         = guid(0x3231564E, 0x0000, 0x0010, 0x80, 0x00, 0x00, 0xAA, 0x00, 0x38, 0x9B, 0x71)
	fmtH264         = guid(0x34363248, 0x0000, 0x0010, 0x80, 0x00, 0x00, 0xAA, 0x00, 0x38, 0x9B, 0x71)
	fmtPCM          = guid(0x00000001, 0x0000, 0x0010, 0x80, 0x00, 0x00, 0xAA, 0x00, 0x38, 0x9B, 0x71)
	fmtAAC          = guid(0x00001610, 0x0000, 0x0010, 0x80, 0x00, 0x00, 0xAA, 0x00, 0x38, 0x9B, 0x71)

	mtMajor        = guid(0x48eba18e, 0xf8c9, 0x4687, 0xbf, 0x11, 0x0a, 0x74, 0xc9, 0xf9, 0x6a, 0x8f)
	mtSub          = guid(0xf7e34c9a, 0x42e8, 0x4714, 0xb7, 0x4b, 0xcb, 0x29, 0xd7, 0x2c, 0x35, 0xe5)
	mtBitrate      = guid(0x20332624, 0xfb0d, 0x4d9e, 0xbd, 0x0d, 0xcb, 0xf6, 0x78, 0x6c, 0x10, 0x2e)
	mtFrameSize    = guid(0x1652c33d, 0xd6b2, 0x4012, 0xb8, 0x34, 0x72, 0x03, 0x08, 0x49, 0xa3, 0x7d)
	mtFrameRate    = guid(0xc459a2e8, 0x3d2c, 0x4e44, 0xb1, 0x32, 0xfe, 0xe5, 0x15, 0x6c, 0x7b, 0xb0)
	mtInterlace    = guid(0xe2724bb8, 0xe676, 0x4806, 0xb4, 0xb2, 0xa8, 0xd6, 0xef, 0xb4, 0x4c, 0xcd)
	mtPixelAspect  = guid(0xc6376a1e, 0x8d0a, 0x4027, 0xbe, 0x45, 0x6d, 0x9a, 0x0a, 0xd3, 0x9b, 0xb6)
	mtProfile      = guid(0xad76a80b, 0x2d5c, 0x4e0b, 0xb3, 0x75, 0x64, 0xe5, 0x20, 0x13, 0x70, 0x36)
	mtChannels     = guid(0x37e48bf5, 0x645e, 0x4c5b, 0x89, 0xde, 0xad, 0xa9, 0xe2, 0x9b, 0x69, 0x6a)
	mtSampleRate   = guid(0x5faeeae7, 0x0290, 0x4c31, 0x9e, 0x8a, 0xc5, 0x34, 0xf6, 0x8d, 0x9d, 0xba)
	mtBits         = guid(0xf2deb57f, 0x40fa, 0x4764, 0xaa, 0x33, 0xed, 0x4f, 0x2d, 0x1f, 0xf6, 0x69)
	mtBytesPerSec  = guid(0x1aab75c8, 0xcfef, 0x451c, 0xab, 0x95, 0xac, 0x03, 0x4b, 0x8e, 0x17, 0x31)
	mtBlockAlign   = guid(0x322de230, 0x9eeb, 0x43bd, 0xab, 0x7a, 0xff, 0x41, 0x22, 0x51, 0x54, 0x1d)
	mtAACPayload   = guid(0xbfbabe79, 0x7434, 0x4d1c, 0x94, 0xf0, 0x72, 0xa3, 0xb9, 0xe1, 0x71, 0x88)
	asyncUnlock    = guid(0xe5666d6b, 0x3422, 0x4eb6, 0xa4, 0x21, 0xda, 0x7d, 0xb1, 0xf8, 0xe2, 0x07)
	cleanPoint     = guid(0x9cdf01d8, 0xa0f0, 0x43ba, 0xb0, 0x77, 0xea, 0xa0, 0x6c, 0xbd, 0x72, 0x8a)
	capiLowLatency = guid(0x9c27891a, 0xed7a, 0x40e1, 0x88, 0xe8, 0xb2, 0x27, 0x27, 0xa0, 0x24, 0xee)
	capiGOP        = guid(0x95f31b26, 0x95a4, 0x41aa, 0x93, 0x03, 0x24, 0x6a, 0x7f, 0xc6, 0xee, 0xf1)
	capiRateCtl    = guid(0x1c0608e9, 0x370c, 0x4710, 0x8a, 0x58, 0xcb, 0x61, 0x81, 0xc4, 0x24, 0x23)
	capiMeanBR     = guid(0xf7222374, 0x2144, 0x4815, 0xb5, 0x50, 0xa3, 0x7f, 0x8e, 0x12, 0xee, 0x52)
	iidICodecAPI   = guid(0x901db4c7, 0x31ce, 0x41a2, 0x85, 0xdc, 0x8f, 0xa0, 0xbf, 0x41, 0xb8, 0xda)
	iidIMFTransf   = guid(0xbf94c121, 0x5b05, 0x4e6f, 0x80, 0x00, 0xba, 0x59, 0x89, 0x61, 0x41, 0x4d)
	iidIMFEventGen = guid(0x2cd0bd52, 0xbcd5, 0x4b89, 0xb6, 0x2c, 0xea, 0xdc, 0x0c, 0x03, 0x1e, 0x7d)
	clsidH264Sw    = guid(0x6ca50344, 0x051a, 0x4ded, 0x97, 0x79, 0xa4, 0x33, 0x05, 0x16, 0x5e, 0x35)
	clsidAACEnc    = guid(0x93af0c51, 0x2275, 0x45d2, 0xa3, 0x5b, 0xf2, 0xba, 0x21, 0xca, 0xed, 0x00)
)

const (
	mfVersion         = 0x00020070
	mftEnumHardware   = 0x04
	mftEnumSortFilter = 0x40
	mftMsgBegin       = 0x10000000
	mftMsgStart       = 0x10000003
	mftMsgEndStream   = 0x10000002
	mftMsgDrain       = 0x00000001
	errNeedMoreInput  = 0xC00D6D72
	errStreamChange   = 0xC00D6D61
	meNeedInput       = 601
	meHaveOutput      = 602
	meDrainComplete   = 603
	mftProvidesSample = 0x100
)

var mfAvviato bool

func avviaMF() error {
	if mfAvviato {
		return nil
	}
	if err := mfplat.Load(); err != nil {
		return errors.New("Media Foundation non c'è (Windows N senza Media Feature Pack?)")
	}
	if r, _, _ := pMFStartup.Call(mfVersion, 0); r != 0 {
		return fmt.Errorf("Media Foundation non parte (0x%x)", r)
	}
	mfAvviato = true
	return nil
}

// ---- attributi (IMFAttributes: 21 SetUINT32, 22 SetUINT64, 24 SetGUID, 7 GetUINT32) ----

func setU32(o unsafe.Pointer, k *windows.GUID, v uint32) { chiama(o, 21, p(k), uintptr(v)) }
func setU64(o unsafe.Pointer, k *windows.GUID, v uint64) { chiama(o, 22, p(k), uintptr(v)) }
func setGUID(o unsafe.Pointer, k, v *windows.GUID)       { chiama(o, 24, p(k), p(v)) }
func dueU32(a, b uint32) uint64                          { return uint64(a)<<32 | uint64(b) }

func nuovoTipo() (unsafe.Pointer, error) {
	var t unsafe.Pointer
	if r, _, _ := pMFCreateMediaType.Call(uintptr(unsafe.Pointer(&t))); r != 0 || t == nil {
		return nil, fmt.Errorf("MFCreateMediaType 0x%x", r)
	}
	return t, nil
}

// variant per ICodecAPI::SetValue (VT_UI4 = 19, VT_BOOL = 11)
type variant struct {
	vt     uint16
	r1, r2 uint16
	r3     uint16
	val    uint64
	_      uint64
}

func codecAPI(mft unsafe.Pointer, k *windows.GUID, vt uint16, v uint64) {
	var api unsafe.Pointer
	if chiama(mft, 0, p(&iidICodecAPI), p(&api)) != 0 || api == nil {
		return
	}
	defer lascia(api)
	va := variant{vt: vt, val: v}
	chiama(api, 9, p(k), uintptr(unsafe.Pointer(&va)))
}

// ---- trasformazione generica (sincrona o asincrona) ----

type trasformazione struct {
	mft      unsafe.Pointer
	eventi   unsafe.Pointer // non nil = asincrona
	daiCamp  bool           // la trasformazione dà i suoi campioni
	cbOut    uint32
	chiedeIn int // richieste di input in attesa (asincrona)
	Hardware bool
	Nome     string
}

func (t *trasformazione) chiudi() {
	if t.mft != nil {
		chiama(t.mft, 23, mftMsgEndStream, 0)
	}
	lascia(t.eventi)
	lascia(t.mft)
	t.mft, t.eventi = nil, nil
}

func (t *trasformazione) inizia() {
	type info struct{ flags, cb, align uint32 }
	var i info
	chiama(t.mft, 7, 0, uintptr(unsafe.Pointer(&i))) // GetOutputStreamInfo
	t.daiCamp = i.flags&mftProvidesSample != 0
	t.cbOut = i.cb
	if t.cbOut < 1<<20 {
		t.cbOut = 4 << 20
	}
	chiama(t.mft, 23, mftMsgBegin, 0)
	chiama(t.mft, 23, mftMsgStart, 0)
}

type mftOutput struct {
	stream uint32
	_      uint32
	sample unsafe.Pointer
	status uint32
	_      uint32
	events unsafe.Pointer
}

// uscita: un campione codificato (nil = niente pronto).
type uscita struct {
	dati   []byte
	tempo  int64 // 100 ns
	chiave bool
}

func (t *trasformazione) prendiUscita() (*uscita, uint32) {
	var o mftOutput
	if !t.daiCamp {
		var s, b unsafe.Pointer
		pMFCreateSample.Call(uintptr(unsafe.Pointer(&s)))
		pMFCreateMemoryBuffr.Call(uintptr(t.cbOut), uintptr(unsafe.Pointer(&b)))
		if s == nil || b == nil {
			lascia(s)
			lascia(b)
			return nil, 0x80004005
		}
		chiama(s, 42, uintptr(b))
		lascia(b)
		o.sample = s
	}
	var stato uint32
	r := chiama(t.mft, 25, 0, 1, uintptr(unsafe.Pointer(&o)), p(&stato))
	defer lascia(o.sample)
	if o.events != nil {
		lascia(o.events)
	}
	if r != 0 {
		return nil, r
	}
	u := &uscita{}
	var buf unsafe.Pointer
	if chiama(o.sample, 41, p(&buf)) == 0 && buf != nil { // ConvertToContiguousBuffer
		var dati unsafe.Pointer
		var max, cur uint32
		if chiama(buf, 3, p(&dati), p(&max), p(&cur)) == 0 {
			u.dati = append([]byte(nil), unsafe.Slice((*byte)(dati), cur)...)
			chiama(buf, 4)
		}
		lascia(buf)
	}
	chiama(o.sample, 35, p(&u.tempo))
	var cp uint32
	if chiama(o.sample, 7, p(&cleanPoint), p(&cp)) == 0 && cp != 0 {
		u.chiave = true
	}
	return u, 0
}

func campione(dati []byte, tempo, durata int64) (unsafe.Pointer, error) {
	var s, b unsafe.Pointer
	pMFCreateSample.Call(uintptr(unsafe.Pointer(&s)))
	pMFCreateMemoryBuffr.Call(uintptr(len(dati)), uintptr(unsafe.Pointer(&b)))
	if s == nil || b == nil {
		lascia(s)
		lascia(b)
		return nil, errors.New("memoria per Media Foundation")
	}
	var dst unsafe.Pointer
	var max, cur uint32
	if chiama(b, 3, p(&dst), p(&max), p(&cur)) == 0 {
		copy(unsafe.Slice((*byte)(dst), len(dati)), dati)
		chiama(b, 4)
	}
	chiama(b, 6, uintptr(len(dati))) // SetCurrentLength
	chiama(s, 42, uintptr(b))
	lascia(b)
	chiama(s, 36, uintptr(tempo))
	chiama(s, 38, uintptr(durata))
	return s, nil
}

// passa: dà un input e raccoglie tutte le uscite pronte.
func (t *trasformazione) passa(dati []byte, tempo, durata int64) ([]*uscita, error) {
	s, err := campione(dati, tempo, durata)
	if err != nil {
		return nil, err
	}
	defer lascia(s)
	if t.eventi == nil {
		if r := chiama(t.mft, 24, 0, uintptr(s), 0); r != 0 {
			return nil, fmt.Errorf("ProcessInput 0x%x", r)
		}
		return t.svuotaSincrona()
	}
	// asincrona: aspetto la richiesta di input, intanto raccolgo le uscite
	var out []*uscita
	for t.chiedeIn == 0 {
		ev, err := t.evento()
		if err != nil {
			return out, err
		}
		switch ev {
		case meNeedInput:
			t.chiedeIn++
		case meHaveOutput:
			if u, r := t.prendiUscita(); r == 0 && u != nil {
				out = append(out, u)
			}
		}
	}
	if r := chiama(t.mft, 24, 0, uintptr(s), 0); r != 0 {
		return out, fmt.Errorf("ProcessInput 0x%x", r)
	}
	t.chiedeIn--
	// uscite già pronte senza bloccare: le prende il prossimo giro
	return out, nil
}

func (t *trasformazione) svuotaSincrona() ([]*uscita, error) {
	var out []*uscita
	for {
		u, r := t.prendiUscita()
		if r == errNeedMoreInput {
			return out, nil
		}
		if r == errStreamChange {
			return out, errors.New("l'encoder ha cambiato formato")
		}
		if r != 0 {
			return out, fmt.Errorf("ProcessOutput 0x%x", r)
		}
		out = append(out, u)
	}
}

func (t *trasformazione) evento() (uint32, error) {
	var ev unsafe.Pointer
	if r := chiama(t.eventi, 3, 0, p(&ev)); r != 0 || ev == nil {
		return 0, fmt.Errorf("GetEvent 0x%x", r)
	}
	defer lascia(ev)
	var tipo uint32
	chiama(ev, 33, p(&tipo))
	return tipo, nil
}

// svuota: fine del flusso, restituisce le ultime uscite.
func (t *trasformazione) svuota() []*uscita {
	chiama(t.mft, 23, mftMsgEndStream, 0)
	chiama(t.mft, 23, mftMsgDrain, 0)
	if t.eventi == nil {
		out, _ := t.svuotaSincrona()
		return out
	}
	var out []*uscita
	for i := 0; i < 1000; i++ {
		ev, err := t.evento()
		if err != nil || ev == meDrainComplete {
			break
		}
		if ev == meHaveOutput {
			if u, r := t.prendiUscita(); r == 0 && u != nil {
				out = append(out, u)
			}
		}
	}
	return out
}

// ---- H.264 ----

// CodificatoreVideo: H.264 da NV12.
type CodificatoreVideo struct {
	t         trasformazione
	larg, alt int
	fps       int
	br        int
}

// NuovoVideo apre l'encoder H.264: prima quelli della scheda video, poi quello di Windows.
func NuovoVideo(larg, alt, fps, bitrate int) (*CodificatoreVideo, error) {
	if err := avviaMF(); err != nil {
		return nil, err
	}
	c := &CodificatoreVideo{larg: larg, alt: alt, fps: fps, br: bitrate}
	in := [2]windows.GUID{mtVideo, fmtNV12}
	out := [2]windows.GUID{mtVideo, fmtH264}
	var att unsafe.Pointer
	var n uint32
	pMFTEnumEx.Call(p(&catVideoEncoder), mftEnumHardware|mftEnumSortFilter, uintptr(unsafe.Pointer(&in)), uintptr(unsafe.Pointer(&out)), uintptr(unsafe.Pointer(&att)), uintptr(unsafe.Pointer(&n)))
	if att != nil {
		lista := unsafe.Slice((*unsafe.Pointer)(att), n)
		for _, a := range lista {
			if c.t.mft == nil {
				var mft unsafe.Pointer
				if chiama(a, 33, p(&iidIMFTransf), p(&mft)) == 0 && mft != nil {
					if err := c.prepara(mft, true); err == nil {
						c.t.mft, c.t.Hardware = mft, true
					} else {
						lascia(mft)
					}
				}
			}
			lascia(a)
		}
		pCoTaskMemFree.Call(uintptr(att))
	}
	if c.t.mft == nil {
		var mft unsafe.Pointer
		if r, _, _ := pCoCreateInstance.Call(p(&clsidH264Sw), 0, 1 /*INPROC*/, p(&iidIMFTransf), p(&mft)); r != 0 || mft == nil {
			return nil, fmt.Errorf("nessun encoder H.264 (0x%x)", r)
		}
		if err := c.prepara(mft, false); err != nil {
			lascia(mft)
			return nil, err
		}
		c.t.mft = mft
	}
	c.t.inizia()
	return c, nil
}

func (c *CodificatoreVideo) prepara(mft unsafe.Pointer, hw bool) error {
	if hw {
		var attr unsafe.Pointer
		if chiama(mft, 8, p(&attr)) == 0 && attr != nil {
			setU32(attr, &asyncUnlock, 1)
			lascia(attr)
		}
		var ev unsafe.Pointer
		if chiama(mft, 0, p(&iidIMFEventGen), p(&ev)) == 0 && ev != nil {
			c.t.eventi = ev
		}
	}
	o, err := nuovoTipo()
	if err != nil {
		return err
	}
	defer lascia(o)
	setGUID(o, &mtMajor, &mtVideo)
	setGUID(o, &mtSub, &fmtH264)
	setU32(o, &mtBitrate, uint32(c.bitrate()))
	setU64(o, &mtFrameSize, dueU32(uint32(c.larg), uint32(c.alt)))
	setU64(o, &mtFrameRate, dueU32(uint32(c.fps), 1))
	setU64(o, &mtPixelAspect, dueU32(1, 1))
	setU32(o, &mtInterlace, 2)
	setU32(o, &mtProfile, 100) // High
	if r := chiama(mft, 16, 0, uintptr(o), 0); r != 0 {
		lascia(c.t.eventi)
		c.t.eventi = nil
		return fmt.Errorf("SetOutputType 0x%x", r)
	}
	i, err := nuovoTipo()
	if err != nil {
		return err
	}
	defer lascia(i)
	setGUID(i, &mtMajor, &mtVideo)
	setGUID(i, &mtSub, &fmtNV12)
	setU64(i, &mtFrameSize, dueU32(uint32(c.larg), uint32(c.alt)))
	setU64(i, &mtFrameRate, dueU32(uint32(c.fps), 1))
	setU64(i, &mtPixelAspect, dueU32(1, 1))
	setU32(i, &mtInterlace, 2)
	if r := chiama(mft, 15, 0, uintptr(i), 0); r != 0 {
		lascia(c.t.eventi)
		c.t.eventi = nil
		return fmt.Errorf("SetInputType 0x%x", r)
	}
	codecAPI(mft, &capiLowLatency, 11, 0xFFFF) // niente fotogrammi B: tempi semplici, poca latenza
	codecAPI(mft, &capiGOP, 19, uint64(c.fps)) // un fotogramma chiave al secondo
	codecAPI(mft, &capiRateCtl, 19, 0)         // CBR
	codecAPI(mft, &capiMeanBR, 19, uint64(c.bitrate()))
	return nil
}

func (c *CodificatoreVideo) bitrate() int {
	if c.br > 0 {
		return c.br
	}
	// circa 0,1 bit per punto a 60 fps per i giochi
	b := c.larg * c.alt * c.fps / 10
	if b < 3_000_000 {
		b = 3_000_000
	}
	if b > 40_000_000 {
		b = 40_000_000
	}
	return b
}

// Hardware: se codifica con la scheda video.
func (c *CodificatoreVideo) Hardware() bool { return c.t.Hardware }

// Codifica un fotogramma NV12 al tempo t; restituisce i pacchetti pronti (Annex B).
func (c *CodificatoreVideo) Codifica(nv12 []byte, t time.Duration) ([]*uscita, error) {
	return c.t.passa(nv12, int64(t/100), int64(time.Second/100)/int64(c.fps))
}

// Chiudi ferma l'encoder.
func (c *CodificatoreVideo) Chiudi() {
	c.t.chiudi()
}

// ---- AAC ----

type aacMF struct {
	t     trasformazione
	tempo int64
}

func init() {
	NuovoAAC = func() (CodificatoreAAC, error) {
		if err := avviaMF(); err != nil {
			return nil, err
		}
		var mft unsafe.Pointer
		if r, _, _ := pCoCreateInstance.Call(p(&clsidAACEnc), 0, 1, p(&iidIMFTransf), p(&mft)); r != 0 || mft == nil {
			return nil, fmt.Errorf("encoder AAC non disponibile (0x%x)", r)
		}
		a := &aacMF{t: trasformazione{mft: mft}}
		in, _ := nuovoTipo()
		setGUID(in, &mtMajor, &mtAudio)
		setGUID(in, &mtSub, &fmtPCM)
		setU32(in, &mtBits, 16)
		setU32(in, &mtSampleRate, Freq)
		setU32(in, &mtChannels, Canali)
		setU32(in, &mtBlockAlign, 4)
		setU32(in, &mtBytesPerSec, Freq*4)
		r1 := chiama(mft, 15, 0, uintptr(in), 0)
		lascia(in)
		out, _ := nuovoTipo()
		setGUID(out, &mtMajor, &mtAudio)
		setGUID(out, &mtSub, &fmtAAC)
		setU32(out, &mtBits, 16)
		setU32(out, &mtSampleRate, Freq)
		setU32(out, &mtChannels, Canali)
		setU32(out, &mtBytesPerSec, KbpsAudio*1000/8) // 20000 = 160 kbit/s
		setU32(out, &mtAACPayload, 0)                 // blocchi grezzi
		r2 := chiama(mft, 16, 0, uintptr(out), 0)
		lascia(out)
		if r1 != 0 || r2 != 0 {
			lascia(mft)
			return nil, fmt.Errorf("formato AAC rifiutato (0x%x 0x%x)", r1, r2)
		}
		a.t.inizia()
		return a, nil
	}
}

func (a *aacMF) Codifica(pcm []int16) ([][]byte, error) {
	if len(pcm) == 0 {
		return nil, nil
	}
	b := unsafe.Slice((*byte)(unsafe.Pointer(&pcm[0])), len(pcm)*2)
	n := int64(len(pcm) / Canali)
	out, err := a.t.passa(b, a.tempo*10_000_000/Freq, n*10_000_000/Freq)
	a.tempo += n
	return blocchi(out), err
}

func (a *aacMF) Fine() ([][]byte, error) { return blocchi(a.t.svuota()), nil }
func (a *aacMF) Chiudi()                 { a.t.chiudi() }

func blocchi(u []*uscita) [][]byte {
	var b [][]byte
	for _, x := range u {
		if len(x.dati) > 0 {
			b = append(b, x.dati)
		}
	}
	return b
}
