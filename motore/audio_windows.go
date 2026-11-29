// Tasso Cattura - foto e clip dei tuoi giochi.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

//go:build windows

package motore

// Audio con WASAPI: il suono del PC in "loopback" (quello che senti, gioco e chiamate) e, se
// acceso, il microfono. Stesso metodo dell'ascolto audio di Tasso (traduzione delle voci).

import (
	"errors"
	"fmt"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	clsidMMDeviceEnum = guid(0xBCDE0395, 0xE52F, 0x467C, 0x8E, 0x3D, 0xC4, 0x57, 0x92, 0x91, 0x69, 0x2E)
	iidIMMDeviceEnum  = guid(0xA95664D2, 0x9614, 0x4F35, 0xA7, 0x46, 0xDE, 0x8D, 0xB6, 0x36, 0x17, 0xE6)
	iidIAudioClient   = guid(0x1CB9AD4C, 0xDBFA, 0x4C32, 0xB1, 0x78, 0xC2, 0xF5, 0x68, 0xA7, 0x03, 0xB2)
	iidIAudioCapture  = guid(0xC8ADBD64, 0xE71E, 0x48A0, 0xA4, 0xDE, 0x18, 0x5C, 0x39, 0x5C, 0xD3, 0x17)
	subtipoFloat      = guid(0x00000003, 0x0000, 0x0010, 0x80, 0x00, 0x00, 0xAA, 0x00, 0x38, 0x9B, 0x71)
	ErrAudio          = errors.New("audio non disponibile")
)

type waveFormatEx struct {
	FormatTag      uint16
	Channels       uint16
	SamplesPerSec  uint32
	AvgBytesPerSec uint32
	BlockAlign     uint16
	BitsPerSample  uint16
	CbSize         uint16
}

// ascolta legge l'audio finché ferma non si chiude. pc=true: suono del PC (loopback);
// pc=false: microfono predefinito. consegna riceve campioni interlacciati float.
func ascolta(pc bool, ferma <-chan struct{}, consegna func(s []float32, canali, freq int)) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer conCOM()()
	var enum, dev, client, capt unsafe.Pointer
	if r, _, _ := pCoCreateInstance.Call(p(&clsidMMDeviceEnum), 0, 0x17, p(&iidIMMDeviceEnum), p(&enum)); r != 0 {
		return fmt.Errorf("%w (0x%x)", ErrAudio, r)
	}
	defer lascia(enum)
	flusso := uintptr(0) // eRender
	if !pc {
		flusso = 1 // eCapture
	}
	if r := chiama(enum, 4, flusso, 0, p(&dev)); r != 0 {
		return fmt.Errorf("%w: nessun dispositivo (0x%x)", ErrAudio, r)
	}
	defer lascia(dev)
	if r := chiama(dev, 3, p(&iidIAudioClient), 0x17, 0, p(&client)); r != 0 {
		return fmt.Errorf("%w (0x%x)", ErrAudio, r)
	}
	defer lascia(client)
	var pf unsafe.Pointer
	if r := chiama(client, 8, p(&pf)); r != 0 || pf == nil {
		return fmt.Errorf("%w: formato sconosciuto (0x%x)", ErrAudio, r)
	}
	defer pCoTaskMemFree.Call(uintptr(pf))
	f := *(*waveFormatEx)(pf)
	isFloat := f.FormatTag == 3 || (f.FormatTag == 0xFFFE && f.CbSize >= 22 && *(*windows.GUID)(unsafe.Add(pf, 24)) == subtipoFloat)
	if !(isFloat && f.BitsPerSample == 32) && f.BitsPerSample != 16 {
		return fmt.Errorf("%w: %d bit non gestiti", ErrAudio, f.BitsPerSample)
	}
	flag := uintptr(0)
	if pc {
		flag = 0x00020000 // AUDCLNT_STREAMFLAGS_LOOPBACK
	}
	if r := chiama(client, 3, 0, flag, 10000000, 0, uintptr(pf), 0); r != 0 {
		return fmt.Errorf("%w (0x%x)", ErrAudio, r)
	}
	if r := chiama(client, 14, p(&iidIAudioCapture), p(&capt)); r != 0 {
		return fmt.Errorf("%w (0x%x)", ErrAudio, r)
	}
	defer lascia(capt)
	if r := chiama(client, 10); r != 0 {
		return fmt.Errorf("%w: avvio (0x%x)", ErrAudio, r)
	}
	defer chiama(client, 11)
	canali, freq := int(f.Channels), int(f.SamplesPerSec)
	ultimo := time.Now()
	for {
		select {
		case <-ferma:
			return nil
		default:
		}
		time.Sleep(10 * time.Millisecond)
		var s []float32
		for {
			var n uint32
			if r := chiama(capt, 5, p(&n)); r != 0 {
				return fmt.Errorf("%w: il dispositivo è cambiato (0x%x)", ErrAudio, r)
			}
			if n == 0 {
				break
			}
			var dati unsafe.Pointer
			var frame, flags uint32
			if r := chiama(capt, 3, p(&dati), p(&frame), p(&flags), 0, 0); r != 0 {
				if r == 0x08890001 {
					break
				}
				return fmt.Errorf("%w (0x%x)", ErrAudio, r)
			}
			silenzio := flags&2 != 0 || dati == nil
			for i := 0; i < int(frame)*canali; i++ {
				var v float32
				if !silenzio {
					if isFloat {
						v = *(*float32)(unsafe.Add(dati, i*4))
					} else {
						v = float32(*(*int16)(unsafe.Add(dati, i*2))) / 32768
					}
				}
				s = append(s, v)
			}
			chiama(capt, 4, uintptr(frame))
		}
		if len(s) > 0 {
			ultimo = time.Now()
			consegna(s, canali, freq)
		} else if pc && time.Since(ultimo) > 100*time.Millisecond {
			// in loopback, quando nessuno suona, Windows non manda niente: metto il silenzio
			// così l'audio resta lungo quanto il video
			consegna(make([]float32, freq/10*canali), canali, freq)
			ultimo = ultimo.Add(100 * time.Millisecond)
		}
	}
}
