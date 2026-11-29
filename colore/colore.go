// Tasso Cattura - foto e clip dei tuoi giochi.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

// Package colore converte le immagini dello schermo (BGRA, come le dà Windows) nel formato
// che vuole l'encoder H.264 (NV12) e in PNG per le foto.
package colore

import (
	"bufio"
	"image"
	"image/png"
	"io"
	"runtime"
	"sync"
)

// NV12 converte BGRA (passo = byte per riga) in NV12 (Y pieno + UV a metà), BT.709 a gamma
// limitata (16-235), come si aspettano i lettori video per l'HD. larg e alt devono essere pari.
// dst deve avere almeno larg*alt*3/2 byte. Lavora su più core.
func NV12(dst, src []byte, larg, alt, passo int) {
	y := dst[:larg*alt]
	uv := dst[larg*alt : larg*alt*3/2]
	parti := runtime.GOMAXPROCS(0)
	if parti > 8 {
		parti = 8
	}
	righe := alt / 2 // lavoro a coppie di righe
	var wg sync.WaitGroup
	for p := 0; p < parti; p++ {
		da, a := righe*p/parti, righe*(p+1)/parti
		wg.Add(1)
		go func(da, a int) {
			defer wg.Done()
			for r := da; r < a; r++ {
				r0, r1 := 2*r, 2*r+1
				s0, s1 := src[r0*passo:], src[r1*passo:]
				y0, y1 := y[r0*larg:], y[r1*larg:]
				u := uv[r*larg:]
				for x := 0; x < larg; x += 2 {
					i, j := x*4, x*4+4
					b00, g00, r00 := int(s0[i]), int(s0[i+1]), int(s0[i+2])
					b01, g01, r01 := int(s0[j]), int(s0[j+1]), int(s0[j+2])
					b10, g10, r10 := int(s1[i]), int(s1[i+1]), int(s1[i+2])
					b11, g11, r11 := int(s1[j]), int(s1[j+1]), int(s1[j+2])
					y0[x] = luma(r00, g00, b00)
					y0[x+1] = luma(r01, g01, b01)
					y1[x] = luma(r10, g10, b10)
					y1[x+1] = luma(r11, g11, b11)
					rm, gm, bm := (r00+r01+r10+r11+2)>>2, (g00+g01+g10+g11+2)>>2, (b00+b01+b10+b11+2)>>2
					u[x] = uint8((-26*rm - 87*gm + 112*bm + 128*256 + 128) >> 8)
					u[x+1] = uint8((112*rm - 102*gm - 10*bm + 128*256 + 128) >> 8)
				}
			}
		}(da, a)
	}
	wg.Wait()
}

func luma(r, g, b int) uint8 {
	return uint8((47*r + 157*g + 16*b + 16*256 + 128) >> 8)
}

// Immagine trasforma BGRA in un'immagine RGBA (alfa pieno) per il PNG.
func Immagine(src []byte, larg, alt, passo int) *image.RGBA {
	im := image.NewRGBA(image.Rect(0, 0, larg, alt))
	for r := 0; r < alt; r++ {
		s := src[r*passo : r*passo+larg*4]
		d := im.Pix[r*im.Stride : r*im.Stride+larg*4]
		for x := 0; x < larg*4; x += 4 {
			d[x], d[x+1], d[x+2], d[x+3] = s[x+2], s[x+1], s[x], 255
		}
	}
	return im
}

// PNG scrive la foto (compressione veloce: la foto deve essere pronta subito).
func PNG(w io.Writer, src []byte, larg, alt, passo int) error {
	bw := bufio.NewWriterSize(w, 1<<20)
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(bw, Immagine(src, larg, alt, passo)); err != nil {
		return err
	}
	return bw.Flush()
}

// NV12Scala è come NV12 ma ridimensiona (da sl x sa a dl x da, tutti pari), prendendo per ogni
// punto la media di 2x2 punti vicini dell'originale: serve per "Alta" (1080p) su schermi più grandi.
func NV12Scala(dst, src []byte, sl, sa, passo, dl, da int) {
	if sl == dl && sa == da {
		NV12(dst, src, sl, sa, passo)
		return
	}
	xs := make([]int, dl)
	for x := range xs {
		v := (2*x+1)*sl/(2*dl) - 0
		if v > sl-2 {
			v = sl - 2
		}
		xs[x] = v * 4
	}
	y := dst[:dl*da]
	uv := dst[dl*da : dl*da*3/2]
	parti := runtime.GOMAXPROCS(0)
	if parti > 8 {
		parti = 8
	}
	righe := da / 2
	var wg sync.WaitGroup
	for pp := 0; pp < parti; pp++ {
		a0, a1 := righe*pp/parti, righe*(pp+1)/parti
		wg.Add(1)
		go func(a0, a1 int) {
			defer wg.Done()
			for r := a0; r < a1; r++ {
				for k := 0; k < 2; k++ {
					dr := 2*r + k
					sr := (2*dr + 1) * sa / (2 * da)
					if sr > sa-2 {
						sr = sa - 2
					}
					s0, s1 := src[sr*passo:], src[(sr+1)*passo:]
					yy := y[dr*dl:]
					for x := 0; x < dl; x++ {
						i := xs[x]
						b := (int(s0[i]) + int(s0[i+4]) + int(s1[i]) + int(s1[i+4]) + 2) >> 2
						g := (int(s0[i+1]) + int(s0[i+5]) + int(s1[i+1]) + int(s1[i+5]) + 2) >> 2
						rr := (int(s0[i+2]) + int(s0[i+6]) + int(s1[i+2]) + int(s1[i+6]) + 2) >> 2
						yy[x] = luma(rr, g, b)
						if k == 0 && x%2 == 0 {
							u := uv[r*dl:]
							u[x] = uint8((-26*rr - 87*g + 112*b + 128*256 + 128) >> 8)
							u[x+1] = uint8((112*rr - 102*g - 10*b + 128*256 + 128) >> 8)
						}
					}
				}
			}
		}(a0, a1)
	}
	wg.Wait()
}

// Misura sceglie la misura del video per la qualità: "normale" 720p, "alta" 1080p, "massima"
// come lo schermo. Mai più grande dello schermo; sempre pari.
func Misura(larg, alt int, qualita string) (int, int) {
	max := 0
	switch qualita {
	case "normale":
		max = 720
	case "alta":
		max = 1080
	}
	l, a := larg, alt
	if max > 0 && alt > max {
		l, a = larg*max/alt, max
	}
	return l &^ 1, a &^ 1
}
