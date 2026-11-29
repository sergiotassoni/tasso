// Tasso Cattura - foto e clip dei tuoi giochi.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

//go:build windows

package motore

// Cattura dello schermo con la duplicazione del desktop (DXGI): legge l'immagine che la scheda
// video ha già pronta per il monitor. Non entra nel gioco (niente iniezione), quindi va bene
// anche con gli anti-cheat. Stesse interfacce e numeri della cattura di Tasso (traduzione live).

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	d3d11              = windows.NewLazySystemDLL("d3d11.dll")
	pD3D11CreateDevice = d3d11.NewProc("D3D11CreateDevice")
	iidIDXGIDevice     = guid(0x54ec77fa, 0x1377, 0x44e6, 0x8c, 0x32, 0x88, 0xfd, 0x5f, 0x44, 0xc8, 0x4c)
	iidIDXGIOutput1    = guid(0x00cddea8, 0x939b, 0x4b83, 0xa3, 0x40, 0xa6, 0x85, 0x22, 0x66, 0x66, 0xcc)
	iidID3D11Texture2D = guid(0x6f15aaf2, 0xd208, 0x4e89, 0x9a, 0xb4, 0x48, 0x95, 0x35, 0xd3, 0x4f, 0x9c)

	ErrSchermo      = errors.New("duplicazione dello schermo non disponibile")
	errAccessoPerso = errors.New("duplicazione persa (cambio di schermo)")
)

const (
	dxgiErrWaitTimeout = 0x887A0027
	dxgiErrAccessLost  = 0x887A0026
)

type texture2DDesc struct {
	Width, Height, MipLevels, ArraySize, Format uint32
	SampleCount, SampleQuality                  uint32
	Usage, BindFlags, CPUAccessFlags, MiscFlags uint32
}

type rettangolo struct{ Left, Top, Right, Bottom int32 }

type outputDesc struct {
	DeviceName [32]uint16
	Coordinate rettangolo
	Attaccato  int32
	Rotazione  uint32
	Monitor    uintptr
}

type mappata struct {
	dati               unsafe.Pointer
	rowPitch, depthPit uint32
}

// Schermo: la duplicazione di un monitor.
type Schermo struct {
	dev, ctx, dup, staging unsafe.Pointer
	Larg, Alt              int
	pronta                 bool
}

// ApriSchermo prepara la duplicazione del monitor n (0 = il primo).
func ApriSchermo(n int) (*Schermo, error) {
	var dev, ctx unsafe.Pointer
	var livello uint32
	// 0x20 = D3D11_CREATE_DEVICE_BGRA_SUPPORT
	r, _, _ := pD3D11CreateDevice.Call(0, 1, 0, 0x20, 0, 0, 7, uintptr(unsafe.Pointer(&dev)), uintptr(unsafe.Pointer(&livello)), uintptr(unsafe.Pointer(&ctx)))
	if uint32(r) != 0 || dev == nil {
		lascia(ctx)
		return nil, ErrSchermo
	}
	s := &Schermo{dev: dev, ctx: ctx}
	var dxdev, adattatore, out, out1 unsafe.Pointer
	if chiama(dev, 0, p(&iidIDXGIDevice), p(&dxdev)) != 0 {
		s.Chiudi()
		return nil, ErrSchermo
	}
	defer lascia(dxdev)
	if chiama(dxdev, 7, p(&adattatore)) != 0 {
		s.Chiudi()
		return nil, ErrSchermo
	}
	defer lascia(adattatore)
	if chiama(adattatore, 7, uintptr(n), p(&out)) != 0 {
		if n == 0 || chiama(adattatore, 7, 0, p(&out)) != 0 {
			s.Chiudi()
			return nil, ErrSchermo
		}
	}
	defer lascia(out)
	var d outputDesc
	chiama(out, 7, uintptr(unsafe.Pointer(&d)))
	if chiama(out, 0, p(&iidIDXGIOutput1), p(&out1)) != 0 {
		s.Chiudi()
		return nil, ErrSchermo
	}
	defer lascia(out1)
	if chiama(out1, 22, uintptr(dev), p(&s.dup)) != 0 || s.dup == nil {
		s.Chiudi()
		return nil, ErrSchermo
	}
	s.Larg, s.Alt = int(d.Coordinate.Right-d.Coordinate.Left), int(d.Coordinate.Bottom-d.Coordinate.Top)
	if d.Rotazione == 2 || d.Rotazione == 4 { // monitor ruotato di 90/270 gradi
		s.Larg, s.Alt = s.Alt, s.Larg
	}
	return s, nil
}

// Chiudi libera tutto.
func (s *Schermo) Chiudi() {
	lascia(s.staging)
	lascia(s.dup)
	lascia(s.ctx)
	lascia(s.dev)
	*s = Schermo{}
}

// Prendi aspetta fino a attesaMs un fotogramma nuovo e lo copia nella memoria leggibile.
// nuovo=false se lo schermo non è cambiato (vale l'immagine di prima).
func (s *Schermo) Prendi(attesaMs uint32) (nuovo bool, err error) {
	var info [64]byte
	var risorsa unsafe.Pointer
	r := chiama(s.dup, 8, uintptr(attesaMs), uintptr(unsafe.Pointer(&info[0])), p(&risorsa))
	if r == dxgiErrWaitTimeout {
		return false, nil
	}
	if r == dxgiErrAccessLost {
		return false, errAccessoPerso
	}
	if r != 0 {
		return false, ErrSchermo
	}
	defer chiama(s.dup, 14) // ReleaseFrame
	defer lascia(risorsa)
	if *(*int64)(unsafe.Pointer(&info[0])) == 0 { // solo il mouse si è mosso
		return false, nil
	}
	var tex unsafe.Pointer
	if chiama(risorsa, 0, p(&iidID3D11Texture2D), p(&tex)) != 0 {
		return false, ErrSchermo
	}
	defer lascia(tex)
	if s.staging == nil {
		var desc texture2DDesc
		chiama(tex, 10, uintptr(unsafe.Pointer(&desc)))
		if desc.Format != 87 && desc.Format != 91 { // B8G8R8A8 (anche _SRGB); HDR a 10 bit no
			return false, errors.New("formato dello schermo non gestito (HDR?)")
		}
		desc.MipLevels, desc.ArraySize = 1, 1
		desc.Usage, desc.BindFlags, desc.CPUAccessFlags, desc.MiscFlags = 3, 0, 0x20000, 0
		desc.SampleCount, desc.SampleQuality = 1, 0
		if chiama(s.dev, 5, uintptr(unsafe.Pointer(&desc)), 0, p(&s.staging)) != 0 {
			s.staging = nil
			return false, ErrSchermo
		}
		s.Larg, s.Alt = int(desc.Width), int(desc.Height)
	}
	chiama(s.ctx, 47, uintptr(tex), uintptr(s.staging)) // CopyResource
	s.pronta = true
	return true, nil
}

// Leggi chiama f con i pixel BGRA dell'ultimo fotogramma (validi solo dentro f).
func (s *Schermo) Leggi(f func(px []byte, passo int)) error {
	if !s.pronta || s.staging == nil {
		return ErrNienteInMemoria
	}
	var m mappata
	if chiama(s.ctx, 14, uintptr(s.staging), 0, 1, 0, uintptr(unsafe.Pointer(&m))) != 0 || m.dati == nil {
		return ErrSchermo
	}
	defer chiama(s.ctx, 15, uintptr(s.staging), 0)
	f(unsafe.Slice((*byte)(m.dati), int(m.rowPitch)*s.Alt), int(m.rowPitch))
	return nil
}
