// Tasso Cattura - foto e clip dei tuoi giochi.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

package mp4

import (
	"encoding/binary"
	"errors"
	"io"
)

// ErrFormato: il file non è un MP4 che Tasso Cattura sa rileggere.
var ErrFormato = errors.New("mp4: formato non riconosciuto")

type nodo struct {
	tipo  string
	corpo []byte
}

func figli(b []byte) []nodo {
	var out []nodo
	for len(b) >= 8 {
		n := int(binary.BigEndian.Uint32(b))
		h := 8
		if n == 1 && len(b) >= 16 {
			n = int(binary.BigEndian.Uint64(b[8:]))
			h = 16
		}
		if n < h || n > len(b) {
			break
		}
		out = append(out, nodo{string(b[4:8]), b[h:n]})
		b = b[n:]
	}
	return out
}

func trova(b []byte, tipo string) []byte {
	for _, n := range figli(b) {
		if n.tipo == tipo {
			return n.corpo
		}
	}
	return nil
}

func percorso(b []byte, tipi ...string) []byte {
	for _, t := range tipi {
		if b = trova(b, t); b == nil {
			return nil
		}
	}
	return b
}

func u32(b []byte, i int) uint32 {
	if i+4 > len(b) {
		return 0
	}
	return binary.BigEndian.Uint32(b[i:])
}

// Leggi rilegge l'indice di un MP4 (i dati restano nel file: si leggono quando servono).
func Leggi(r io.ReaderAt, dim int64) ([]Traccia, error) {
	// cerco moov tra i box di primo livello senza caricare mdat
	var pos int64
	var moov []byte
	for pos+8 <= dim {
		var h [16]byte
		if _, err := r.ReadAt(h[:8], pos); err != nil {
			return nil, err
		}
		n := int64(binary.BigEndian.Uint32(h[:]))
		tipo := string(h[4:8])
		hl := int64(8)
		if n == 1 {
			if _, err := r.ReadAt(h[8:16], pos+8); err != nil {
				return nil, err
			}
			n = int64(binary.BigEndian.Uint64(h[8:]))
			hl = 16
		} else if n == 0 {
			n = dim - pos
		}
		if n < hl || pos+n > dim {
			return nil, ErrFormato
		}
		if tipo == "moov" {
			if n > 256<<20 {
				return nil, ErrFormato
			}
			moov = make([]byte, n-hl)
			if _, err := r.ReadAt(moov, pos+hl); err != nil {
				return nil, err
			}
			break
		}
		pos += n
	}
	if moov == nil {
		return nil, ErrFormato
	}
	var out []Traccia
	for _, n := range figli(moov) {
		if n.tipo != "trak" {
			continue
		}
		t, err := leggiTrak(n.corpo, r)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	if len(out) == 0 {
		return nil, ErrFormato
	}
	return out, nil
}

func leggiTrak(b []byte, r io.ReaderAt) (Traccia, error) {
	t := Traccia{Fonte: r}
	tk := trova(b, "tkhd")
	if len(tk) >= 84 {
		t.Larg = uint16(u32(tk, 76) >> 16)
		t.Alt = uint16(u32(tk, 80) >> 16)
	}
	mdia := trova(b, "mdia")
	md := trova(mdia, "mdhd")
	hd := trova(mdia, "hdlr")
	if len(md) < 20 || len(hd) < 12 || md[0] != 0 {
		return t, ErrFormato
	}
	t.Scala = u32(md, 12)
	t.Tipo = string(hd[8:12])
	stbl := percorso(mdia, "minf", "stbl")
	stsd := trova(stbl, "stsd")
	if len(stsd) < 16 || u32(stsd, 4) != 1 {
		return t, ErrFormato
	}
	vn := int(u32(stsd, 8))
	if vn < 8 || 8+vn > len(stsd) {
		return t, ErrFormato
	}
	t.Voce = append([]byte(nil), stsd[8:8+vn]...)
	stsz := trova(stbl, "stsz")
	n := int(u32(stsz, 8))
	if n <= 0 || n > 10_000_000 {
		return t, ErrFormato
	}
	unico := u32(stsz, 4)
	t.Campioni = make([]Campione, n)
	for i := range t.Campioni {
		if unico != 0 {
			t.Campioni[i].Lung = unico
		} else {
			t.Campioni[i].Lung = u32(stsz, 12+4*i)
		}
	}
	// tempi
	stts := trova(stbl, "stts")
	var tempo int64
	k := 0
	for e := 0; e < int(u32(stts, 4)); e++ {
		cnt, d := int(u32(stts, 8+8*e)), int64(u32(stts, 12+8*e))
		for j := 0; j < cnt && k < n; j++ {
			t.Campioni[k].Tempo, t.Campioni[k].Durata = tempo, d
			tempo += d
			k++
		}
	}
	// chiave (senza stss: tutti chiave, come l'audio)
	if ss := trova(stbl, "stss"); ss != nil {
		for e := 0; e < int(u32(ss, 4)); e++ {
			if i := int(u32(ss, 8+4*e)) - 1; i >= 0 && i < n {
				t.Campioni[i].Chiave = true
			}
		}
	} else {
		for i := range t.Campioni {
			t.Campioni[i].Chiave = true
		}
	}
	// posizioni da stsc + stco/co64
	var off []int64
	if co := trova(stbl, "stco"); co != nil {
		for e := 0; e < int(u32(co, 4)); e++ {
			off = append(off, int64(u32(co, 8+4*e)))
		}
	} else if co := trova(stbl, "co64"); co != nil {
		for e := 0; e < int(u32(co, 4)); e++ {
			if 16+8*e > len(co) {
				break
			}
			off = append(off, int64(binary.BigEndian.Uint64(co[8+8*e:])))
		}
	}
	sc := trova(stbl, "stsc")
	ne := int(u32(sc, 4))
	k = 0
	for e := 0; e < ne; e++ {
		primo := int(u32(sc, 8+12*e)) - 1
		per := int(u32(sc, 12+12*e))
		ultimo := len(off)
		if e+1 < ne {
			ultimo = int(u32(sc, 8+12*(e+1))) - 1
		}
		for c := primo; c < ultimo && c < len(off); c++ {
			p := off[c]
			for j := 0; j < per && k < n; j++ {
				t.Campioni[k].Pos = p
				p += int64(t.Campioni[k].Lung)
				k++
			}
		}
	}
	if k != n {
		return t, ErrFormato
	}
	return t, nil
}
