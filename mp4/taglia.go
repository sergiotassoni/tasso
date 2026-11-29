// Tasso Cattura - foto e clip dei tuoi giochi.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

package mp4

import (
	"errors"
	"io"
	"time"
)

// ErrTaglioVuoto: inizio e fine non lasciano nulla.
var ErrTaglioVuoto = errors.New("mp4: il pezzo scelto è vuoto")

// Taglia tiene il pezzo tra inizio e fine senza ricodificare. Il video parte dall'ultimo
// fotogramma chiave che non è dopo "inizio" (quindi può iniziare un attimo prima); l'audio
// segue il video. Restituisce i tempi veri del pezzo tenuto.
func Taglia(r io.ReaderAt, dim int64, w io.Writer, inizio, fine time.Duration) (time.Duration, time.Duration, error) {
	tr, err := Leggi(r, dim)
	if err != nil {
		return 0, 0, err
	}
	if fine <= inizio {
		return 0, 0, ErrTaglioVuoto
	}
	// la traccia guida è il video (se non c'è, la prima)
	g := 0
	for i, t := range tr {
		if t.Tipo == "vide" {
			g = i
			break
		}
	}
	gt := &tr[g]
	sc := int64(gt.Scala)
	da, a := -1, -1
	in, fi := int64(inizio)*sc/int64(time.Second), int64(fine)*sc/int64(time.Second)
	for i, c := range gt.Campioni {
		if c.Tempo <= in && c.Chiave {
			da = i
		}
		if c.Tempo < fi {
			a = i
		}
	}
	if da < 0 {
		for i, c := range gt.Campioni {
			if c.Chiave {
				da = i
				break
			}
		}
	}
	if da < 0 || a < da {
		return 0, 0, ErrTaglioVuoto
	}
	t0 := gt.Campioni[da].Tempo
	ultimo := gt.Campioni[a]
	t1 := ultimo.Tempo + ultimo.Durata
	veroIn := time.Duration(t0) * time.Second / time.Duration(sc)
	veroFi := time.Duration(t1) * time.Second / time.Duration(sc)
	out := make([]Traccia, 0, len(tr))
	for i := range tr {
		t := tr[i]
		var cc []Campione
		if i == g {
			cc = append(cc, t.Campioni[da:a+1]...)
		} else {
			s := int64(t.Scala)
			ta, tb := int64(veroIn)*s/int64(time.Second), int64(veroFi)*s/int64(time.Second)
			for _, c := range t.Campioni {
				if c.Tempo+c.Durata > ta && c.Tempo < tb {
					cc = append(cc, c)
				}
			}
		}
		if len(cc) == 0 {
			continue
		}
		base := cc[0].Tempo
		for k := range cc {
			cc[k].Tempo -= base
		}
		t.Campioni = cc
		out = append(out, t)
	}
	return veroIn, veroFi, Scrivi(w, out)
}

// Durata del file (traccia più lunga).
func Durata(tr []Traccia) time.Duration {
	var m time.Duration
	for i := range tr {
		if tr[i].Scala == 0 {
			continue
		}
		d := time.Duration(tr[i].durata()) * time.Second / time.Duration(tr[i].Scala)
		if d > m {
			m = d
		}
	}
	return m
}
