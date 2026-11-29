// Tasso Cattura - foto e clip dei tuoi giochi.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

// Package mp4 scrive e rilegge i file MP4 di Tasso Cattura (video H.264 + audio AAC) senza
// ricodificare: serve per salvare la clip dal buffer e per il taglio veloce.
// Il file è "faststart" (indice in testa): si vede subito anche in anteprima nelle chat.
package mp4

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"sort"
)

// Campione: un fotogramma o un blocco audio, con tempi nella scala della traccia.
type Campione struct {
	Tempo  int64
	Durata int64
	Chiave bool
	Dati   []byte // se nil si leggono Lung byte da Fonte a Pos (file riletto)
	Pos    int64
	Lung   uint32
}

// Traccia: video ("vide") o audio ("soun").
type Traccia struct {
	Tipo     string // "vide" o "soun"
	Scala    uint32 // unità di tempo al secondo
	Voce     []byte // la voce di stsd già pronta (box avc1 o mp4a)
	Larg     uint16
	Alt      uint16
	Campioni []Campione
	Fonte    io.ReaderAt
}

func (t *Traccia) durata() int64 {
	if len(t.Campioni) == 0 {
		return 0
	}
	u := t.Campioni[len(t.Campioni)-1]
	return u.Tempo + u.Durata - t.Campioni[0].Tempo
}

func (c *Campione) lung() uint32 {
	if c.Dati != nil {
		return uint32(len(c.Dati))
	}
	return c.Lung
}

// ---- box ----

type scrittore struct{ bytes.Buffer }

func (s *scrittore) u8(v uint8)   { s.WriteByte(v) }
func (s *scrittore) u16(v uint16) { var b [2]byte; binary.BigEndian.PutUint16(b[:], v); s.Write(b[:]) }
func (s *scrittore) u32(v uint32) { var b [4]byte; binary.BigEndian.PutUint32(b[:], v); s.Write(b[:]) }
func (s *scrittore) u64(v uint64) { var b [8]byte; binary.BigEndian.PutUint64(b[:], v); s.Write(b[:]) }

func box(tipo string, figli ...[]byte) []byte {
	n := 8
	for _, f := range figli {
		n += len(f)
	}
	out := make([]byte, 8, n)
	binary.BigEndian.PutUint32(out, uint32(n))
	copy(out[4:], tipo)
	for _, f := range figli {
		out = append(out, f...)
	}
	return out
}

func pieno(tipo string, ver uint8, flag uint32, corpo []byte) []byte {
	h := []byte{ver, byte(flag >> 16), byte(flag >> 8), byte(flag)}
	return box(tipo, h, corpo)
}

var matrice = []uint32{0x10000, 0, 0, 0, 0x10000, 0, 0, 0, 0x40000000}

// ---- pezzi (chunk): circa mezzo secondo per traccia, alternati nel tempo ----

type pezzo struct {
	traccia int
	primo   int
	n       int
	inizio  float64 // secondi
}

func dividi(tracce []Traccia) []pezzo {
	var pz []pezzo
	for ti, t := range tracce {
		if len(t.Campioni) == 0 {
			continue
		}
		passo := int64(t.Scala) / 2
		i := 0
		for i < len(t.Campioni) {
			j := i + 1
			for j < len(t.Campioni) && t.Campioni[j].Tempo-t.Campioni[i].Tempo < passo {
				j++
			}
			pz = append(pz, pezzo{ti, i, j - i, float64(t.Campioni[i].Tempo-t.Campioni[0].Tempo) / float64(t.Scala)})
			i = j
		}
	}
	sort.SliceStable(pz, func(a, b int) bool { return pz[a].inizio < pz[b].inizio })
	return pz
}

// ErrTroppoGrande: oltre 4 GB (non succede con clip fino a qualche minuto).
var ErrTroppoGrande = errors.New("mp4: file troppo grande")

// ErrVuoto: niente da scrivere.
var ErrVuoto = errors.New("mp4: nessun campione")

// Scrivi scrive il file completo su w.
func Scrivi(w io.Writer, tracce []Traccia) error {
	tot := 0
	for _, t := range tracce {
		tot += len(t.Campioni)
	}
	if tot == 0 {
		return ErrVuoto
	}
	ftyp := box("ftyp", []byte("isom"), []byte{0, 0, 2, 0}, []byte("isomiso2avc1mp41"))
	pz := dividi(tracce)
	// posizioni dei pezzi dentro mdat
	pos := make([]int64, len(pz))
	var dati int64
	for i, p := range pz {
		pos[i] = dati
		for k := p.primo; k < p.primo+p.n; k++ {
			dati += int64(tracce[p.traccia].Campioni[k].lung())
		}
	}
	// moov con gli scostamenti veri: la dimensione di moov non dipende dai loro valori
	moov0 := costruisciMoov(tracce, pz, pos, 0)
	base := int64(len(ftyp)) + int64(len(moov0)) + 8
	if base+dati > 0xFFFFFFFF {
		return ErrTroppoGrande
	}
	moov := costruisciMoov(tracce, pz, pos, base)
	if _, err := w.Write(ftyp); err != nil {
		return err
	}
	if _, err := w.Write(moov); err != nil {
		return err
	}
	var h [8]byte
	binary.BigEndian.PutUint32(h[:], uint32(8+dati))
	copy(h[4:], "mdat")
	if _, err := w.Write(h[:]); err != nil {
		return err
	}
	var buf []byte
	for _, p := range pz {
		t := &tracce[p.traccia]
		for k := p.primo; k < p.primo+p.n; k++ {
			c := &t.Campioni[k]
			d := c.Dati
			if d == nil {
				if t.Fonte == nil {
					return errors.New("mp4: campione senza dati")
				}
				if cap(buf) < int(c.Lung) {
					buf = make([]byte, c.Lung)
				}
				d = buf[:c.Lung]
				if _, err := t.Fonte.ReadAt(d, c.Pos); err != nil {
					return err
				}
			}
			if _, err := w.Write(d); err != nil {
				return err
			}
		}
	}
	return nil
}

func costruisciMoov(tracce []Traccia, pz []pezzo, pos []int64, base int64) []byte {
	var durMax int64 // in millesimi
	var trak [][]byte
	id := uint32(0)
	for ti := range tracce {
		t := &tracce[ti]
		if len(t.Campioni) == 0 {
			continue
		}
		id++
		dms := t.durata() * 1000 / int64(t.Scala)
		if dms > durMax {
			durMax = dms
		}
		trak = append(trak, costruisciTrak(t, ti, id, dms, pz, pos, base))
	}
	var mv scrittore
	mv.u32(0)
	mv.u32(0)
	mv.u32(1000)
	mv.u32(uint32(durMax))
	mv.u32(0x10000)
	mv.u16(0x100)
	mv.Write(make([]byte, 10))
	for _, m := range matrice {
		mv.u32(m)
	}
	mv.Write(make([]byte, 24))
	mv.u32(id + 1)
	figli := append([][]byte{pieno("mvhd", 0, 0, mv.Bytes())}, trak...)
	return box("moov", figli...)
}

func costruisciTrak(t *Traccia, ti int, id uint32, dms int64, pz []pezzo, pos []int64, base int64) []byte {
	video := t.Tipo == "vide"
	var th scrittore
	th.u32(0)
	th.u32(0)
	th.u32(id)
	th.u32(0)
	th.u32(uint32(dms))
	th.Write(make([]byte, 8))
	th.u16(0)
	th.u16(0)
	if video {
		th.u16(0)
	} else {
		th.u16(0x100)
	}
	th.u16(0)
	for _, m := range matrice {
		th.u32(m)
	}
	th.u32(uint32(t.Larg) << 16)
	th.u32(uint32(t.Alt) << 16)
	tkhd := pieno("tkhd", 0, 3, th.Bytes())

	var md scrittore
	md.u32(0)
	md.u32(0)
	md.u32(t.Scala)
	md.u32(uint32(t.durata()))
	md.u16(0x55C4) // "und"
	md.u16(0)
	mdhd := pieno("mdhd", 0, 0, md.Bytes())

	var hd scrittore
	hd.u32(0)
	hd.WriteString(t.Tipo)
	hd.Write(make([]byte, 12))
	if video {
		hd.WriteString("Tasso Cattura video\x00")
	} else {
		hd.WriteString("Tasso Cattura audio\x00")
	}
	hdlr := pieno("hdlr", 0, 0, hd.Bytes())

	var mh []byte
	if video {
		mh = pieno("vmhd", 0, 1, make([]byte, 8))
	} else {
		mh = pieno("smhd", 0, 0, make([]byte, 4))
	}
	var dr scrittore
	dr.u32(1)
	dr.Write(pieno("url ", 0, 1, nil))
	dinf := box("dinf", pieno("dref", 0, 0, dr.Bytes()))

	// stsd
	var sd scrittore
	sd.u32(1)
	sd.Write(t.Voce)
	stsd := pieno("stsd", 0, 0, sd.Bytes())
	// stts (tempi tra un campione e il successivo)
	type voce struct{ n, d uint32 }
	var vv []voce
	for i := range t.Campioni {
		d := t.Campioni[i].Durata
		if i+1 < len(t.Campioni) {
			d = t.Campioni[i+1].Tempo - t.Campioni[i].Tempo
		}
		if d < 0 {
			d = 0
		}
		if len(vv) > 0 && vv[len(vv)-1].d == uint32(d) {
			vv[len(vv)-1].n++
		} else {
			vv = append(vv, voce{1, uint32(d)})
		}
	}
	var st scrittore
	st.u32(uint32(len(vv)))
	for _, v := range vv {
		st.u32(v.n)
		st.u32(v.d)
	}
	figli := [][]byte{stsd, pieno("stts", 0, 0, st.Bytes())}
	if video {
		var ss scrittore
		var k []uint32
		for i, c := range t.Campioni {
			if c.Chiave {
				k = append(k, uint32(i+1))
			}
		}
		ss.u32(uint32(len(k)))
		for _, x := range k {
			ss.u32(x)
		}
		figli = append(figli, pieno("stss", 0, 0, ss.Bytes()))
	}
	// stsc e stco dai pezzi di questa traccia
	var sc, co scrittore
	var ns []uint32
	var off []uint32
	for i, p := range pz {
		if p.traccia == ti {
			ns = append(ns, uint32(p.n))
			off = append(off, uint32(base+pos[i]))
		}
	}
	type sv struct{ primo, n uint32 }
	var scv []sv
	for i, n := range ns {
		if len(scv) == 0 || scv[len(scv)-1].n != n {
			scv = append(scv, sv{uint32(i + 1), n})
		}
	}
	sc.u32(uint32(len(scv)))
	for _, v := range scv {
		sc.u32(v.primo)
		sc.u32(v.n)
		sc.u32(1)
	}
	co.u32(uint32(len(off)))
	for _, o := range off {
		co.u32(o)
	}
	var sz scrittore
	sz.u32(0)
	sz.u32(uint32(len(t.Campioni)))
	for i := range t.Campioni {
		sz.u32(t.Campioni[i].lung())
	}
	figli = append(figli, pieno("stsc", 0, 0, sc.Bytes()), pieno("stsz", 0, 0, sz.Bytes()), pieno("stco", 0, 0, co.Bytes()))
	stbl := box("stbl", figli...)
	return box("trak", tkhd, box("mdia", mdhd, hdlr, box("minf", mh, dinf, stbl)))
}
