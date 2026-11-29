// Tasso Cattura - foto e clip dei tuoi giochi.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

package mp4

import (
	"encoding/binary"
	"errors"
	"time"
)

// NAL divide un flusso H.264 "Annex B" (00 00 01 / 00 00 00 01) nelle sue unità.
func NAL(b []byte) [][]byte {
	var out [][]byte
	i, inizio := 0, -1
	for i+2 < len(b) {
		if b[i] == 0 && b[i+1] == 0 && b[i+2] == 1 {
			if inizio >= 0 {
				fine := i
				for fine > inizio && b[fine-1] == 0 { // zeri del codice di inizio successivo
					fine--
				}
				out = append(out, b[inizio:fine])
			}
			i += 3
			inizio = i
			continue
		}
		i++
	}
	if inizio >= 0 && inizio < len(b) {
		out = append(out, b[inizio:])
	}
	return out
}

// ErrSenzaSPS: nel video manca la descrizione (SPS/PPS) che l'encoder mette nei chiave.
var ErrSenzaSPS = errors.New("mp4: SPS/PPS non trovati")

// AVCC converte un fotogramma Annex B nel formato del file (lunghezze a 4 byte), togliendo
// SPS, PPS, delimitatori e riempimento. chiave è vero se c'è una fetta IDR.
func AVCC(annexB []byte) (dati []byte, chiave bool) {
	for _, n := range NAL(annexB) {
		if len(n) == 0 {
			continue
		}
		switch n[0] & 0x1F {
		case 7, 8, 9, 12:
			continue
		case 5:
			chiave = true
		}
		var l [4]byte
		binary.BigEndian.PutUint32(l[:], uint32(len(n)))
		dati = append(dati, l[:]...)
		dati = append(dati, n...)
	}
	return dati, chiave
}

// FotogrammaH264 è un fotogramma del buffer: dati Annex B e tempo.
type FotogrammaH264 struct {
	Tempo  time.Duration
	Durata time.Duration
	Dati   []byte
	Chiave bool
}

// VideoH264 prepara la traccia video dai fotogrammi dell'encoder (Annex B). I tempi diventano
// relativi al primo fotogramma, in scala 90 kHz. SPS e PPS vanno nella descrizione (avcC) e si
// tolgono dai campioni, insieme ai delimitatori (AUD).
func VideoH264(f []FotogrammaH264, larg, alt uint16) (Traccia, error) {
	var sps, pps []byte
	t := Traccia{Tipo: "vide", Scala: 90000, Larg: larg, Alt: alt}
	if len(f) == 0 {
		return t, ErrVuoto
	}
	t0 := f[0].Tempo
	for _, fr := range f {
		var dati []byte
		chiave := fr.Chiave
		for _, n := range NAL(fr.Dati) {
			if len(n) == 0 {
				continue
			}
			switch n[0] & 0x1F {
			case 7:
				if sps == nil {
					sps = append([]byte(nil), n...)
				}
				continue
			case 8:
				if pps == nil {
					pps = append([]byte(nil), n...)
				}
				continue
			case 9, 12: // delimitatore, riempimento
				continue
			case 5:
				chiave = true
			}
			var l [4]byte
			binary.BigEndian.PutUint32(l[:], uint32(len(n)))
			dati = append(dati, l[:]...)
			dati = append(dati, n...)
		}
		if len(dati) == 0 {
			continue
		}
		t.Campioni = append(t.Campioni, Campione{
			Tempo: int64((fr.Tempo - t0) * 90000 / time.Second), Durata: int64(fr.Durata * 90000 / time.Second),
			Chiave: chiave, Dati: dati,
		})
	}
	if sps == nil || pps == nil || len(sps) < 4 {
		return t, ErrSenzaSPS
	}
	t.Voce = VoceAVC1(sps, pps, larg, alt)
	return t, nil
}

// VoceAVC1 costruisce il box avc1 con dentro avcC.
func VoceAVC1(sps, pps []byte, larg, alt uint16) []byte {
	var c scrittore
	c.u8(1)
	c.u8(sps[1])
	c.u8(sps[2])
	c.u8(sps[3])
	c.u8(0xFF) // lunghezze a 4 byte
	c.u8(0xE1)
	c.u16(uint16(len(sps)))
	c.Write(sps)
	c.u8(1)
	c.u16(uint16(len(pps)))
	c.Write(pps)
	var v scrittore
	v.Write(make([]byte, 6))
	v.u16(1) // indice dref
	v.Write(make([]byte, 16))
	v.u16(larg)
	v.u16(alt)
	v.u32(0x480000)
	v.u32(0x480000)
	v.u32(0)
	v.u16(1)
	nome := make([]byte, 32)
	copy(nome[1:], "Tasso Cattura")
	nome[0] = 13
	v.Write(nome)
	v.u16(0x18)
	v.u16(0xFFFF)
	v.Write(box("avcC", c.Bytes()))
	return box("avc1", v.Bytes())
}

var frequenzeAAC = []int{96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350}

// AudioAAC prepara la traccia audio da blocchi AAC-LC grezzi (senza intestazione ADTS), 1024
// campioni l'uno, che iniziano a "inizio" rispetto al primo fotogramma video (può essere 0).
func AudioAAC(blocchi [][]byte, freq, canali int, kbps int) (Traccia, error) {
	t := Traccia{Tipo: "soun", Scala: uint32(freq)}
	fi := -1
	for i, f := range frequenzeAAC {
		if f == freq {
			fi = i
		}
	}
	if fi < 0 || canali < 1 || canali > 7 {
		return t, errors.New("mp4: formato audio non adatto ad AAC")
	}
	for i, b := range blocchi {
		t.Campioni = append(t.Campioni, Campione{Tempo: int64(i) * 1024, Durata: 1024, Chiave: true, Dati: b})
	}
	asc := []byte{byte(2<<3 | fi>>1), byte((fi&1)<<7 | canali<<3)}
	t.Voce = VoceMP4A(asc, freq, canali, kbps)
	return t, nil
}

// VoceMP4A costruisce il box mp4a con dentro esds.
func VoceMP4A(asc []byte, freq, canali, kbps int) []byte {
	desc := func(tag byte, corpo []byte) []byte {
		return append([]byte{tag, 0x80, 0x80, 0x80, byte(len(corpo))}, corpo...)
	}
	var dc scrittore
	dc.u8(0x40) // MPEG-4 audio
	dc.u8(0x15) // flusso audio
	dc.Write([]byte{0, 0, 0})
	dc.u32(uint32(kbps * 1000))
	dc.u32(uint32(kbps * 1000))
	dc.Write(desc(0x05, asc))
	var es scrittore
	es.u16(1)
	es.u8(0)
	es.Write(desc(0x04, dc.Bytes()))
	es.Write(desc(0x06, []byte{2}))
	esds := pieno("esds", 0, 0, desc(0x03, es.Bytes()))
	var v scrittore
	v.Write(make([]byte, 6))
	v.u16(1)
	v.Write(make([]byte, 8))
	v.u16(uint16(canali))
	v.u16(16)
	v.u32(0)
	v.u32(uint32(freq) << 16)
	v.Write(esds)
	return box("mp4a", v.Bytes())
}
