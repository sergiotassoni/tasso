// Tasso Cattura - foto e clip dei tuoi giochi.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

package motore

import "math"

// Audio delle clip: sempre stereo, 48 kHz, 16 bit (poi AAC quando si salva).
const (
	Freq   = 48000
	Canali = 2
)

// Ricampiona porta audio interlacciato (float, canali qualsiasi, frequenza qualsiasi) a stereo
// 48 kHz. stato tiene la posizione tra un pezzo e l'altro (niente scatti tra i pezzi).
type Ricampionatore struct {
	pos    float64 // posizione nel pezzo in ingresso (frazione), rispetto al pezzo corrente
	ultimo [2]float32
	inizio bool
}

// Converti: in = campioni interlacciati con c canali a freq Hz. Restituisce stereo float 48 kHz.
func (r *Ricampionatore) Converti(in []float32, c, freq int) []float32 {
	if c < 1 || freq <= 0 || len(in) < c {
		return nil
	}
	n := len(in) / c
	st := func(i int) (float32, float32) {
		if i < 0 {
			return r.ultimo[0], r.ultimo[1]
		}
		if c == 1 {
			return in[i], in[i]
		}
		return in[i*c], in[i*c+1]
	}
	if !r.inizio {
		r.ultimo[0], r.ultimo[1] = st(0)
		r.inizio = true
	}
	passo := float64(freq) / Freq
	out := make([]float32, 0, int(float64(n)/passo+2)*2)
	p := r.pos
	for p < float64(n-1) {
		i := int(math.Floor(p))
		f := float32(p - float64(i))
		l0, r0 := st(i)
		l1, r1 := st(i + 1)
		out = append(out, l0+(l1-l0)*f, r0+(r1-r0)*f)
		p += passo
	}
	r.pos = p - float64(n-1) - 1 // il prossimo pezzo riparte dall'ultimo campione di questo
	r.ultimo[0], r.ultimo[1] = st(n - 1)
	return out
}

// A16 converte float [-1,1] in int16 con limite (niente "giri" se il suono satura).
func A16(in []float32) []int16 {
	out := make([]int16, len(in))
	for i, v := range in {
		if v > 1 {
			v = 1
		} else if v < -1 {
			v = -1
		}
		out[i] = int16(math.Round(float64(v) * 32767))
	}
	return out
}

// Mescolatore: l'audio del PC guida il tempo; il microfono (se acceso) si somma a quello che
// trova pronto in coda. Se il microfono è in ritardo si somma il silenzio; se si accumula
// troppo (più di 200 ms) si butta il vecchio, così la voce non va fuori sincrono.
type Mescolatore struct {
	coda   []float32 // stereo 48 kHz del microfono
	Volume float32   // volume del microfono (1 = normale)
}

// Microfono mette in coda audio del microfono (stereo 48 kHz).
func (m *Mescolatore) Microfono(s []float32) {
	m.coda = append(m.coda, s...)
	if max := Freq * Canali / 5; len(m.coda) > max {
		m.coda = append(m.coda[:0], m.coda[len(m.coda)-max:]...)
	}
}

// PC somma al pezzo del PC (stereo 48 kHz) il microfono pronto e restituisce il risultato.
func (m *Mescolatore) PC(s []float32) []float32 {
	out := make([]float32, len(s))
	copy(out, s)
	v := m.Volume
	if v == 0 {
		v = 1
	}
	n := len(m.coda)
	if n > len(out) {
		n = len(out)
	}
	for i := 0; i < n; i++ {
		out[i] += m.coda[i] * v
	}
	m.coda = append(m.coda[:0], m.coda[n:]...)
	return out
}
