package telecomando

import (
	"image"
	"math"
)

// Ridotte: larghezza e altezza dell'immagine per il telefono, con il lato lungo al massimo
// maxLato (mai più grande dello schermo vero, mai sotto 1 pixel).
func Ridotte(w, h, maxLato int) (int, int) {
	if w <= 0 || h <= 0 {
		return 0, 0
	}
	if maxLato <= 0 || (w <= maxLato && h <= maxLato) {
		return w, h
	}
	if w >= h {
		return maxLato, max(1, int(math.Round(float64(h)*float64(maxLato)/float64(w))))
	}
	return max(1, int(math.Round(float64(w)*float64(maxLato)/float64(h)))), maxLato
}

// RiduciBGRA: dallo schermo catturato (pixel BGRA di Windows, una riga ogni pitch byte) a
// un'immagine RGBA più piccola, pronta per il JPEG. Ogni pixel nuovo è la media di 2x2 pixel
// vicini al suo centro: abbastanza nitido per leggere i pulsanti e molto più veloce di una
// riduzione "vera". dst si riusa tra un fotogramma e l'altro (niente memoria nuova ogni volta).
func RiduciBGRA(dst *image.RGBA, src []byte, w, h, pitch int) {
	dw, dh := dst.Rect.Dx(), dst.Rect.Dy()
	if dw <= 0 || dh <= 0 || w <= 0 || h <= 0 || pitch < w*4 || len(src) < pitch*(h-1)+w*4 {
		return
	}
	// passo in virgola fissa (16 bit)
	sx := (w << 16) / dw
	sy := (h << 16) / dh
	uguale := dw == w && dh == h
	for y := 0; y < dh; y++ {
		cy := (y*sy + (sy-1<<16)/2) >> 16 // finestra di 2 pixel al centro del riquadro
		cy = min(max(cy, 0), h-1)
		y0, y1 := cy, cy+1
		if y1 >= h || sy < 1<<16 || uguale {
			y1 = y0
		}
		r0 := src[y0*pitch:]
		r1 := src[y1*pitch:]
		out := dst.Pix[y*dst.Stride : y*dst.Stride+dw*4]
		for x := 0; x < dw; x++ {
			cx := (x*sx + (sx-1<<16)/2) >> 16
			cx = min(max(cx, 0), w-1)
			x0, x1 := cx, cx+1
			if x1 >= w || sx < 1<<16 || uguale {
				x1 = x0
			}
			a, b, c, d := x0*4, x1*4, x0*4, x1*4
			o := out[x*4 : x*4+4 : x*4+4]
			o[0] = byte((uint(r0[a+2]) + uint(r0[b+2]) + uint(r1[c+2]) + uint(r1[d+2]) + 2) >> 2)
			o[1] = byte((uint(r0[a+1]) + uint(r0[b+1]) + uint(r1[c+1]) + uint(r1[d+1]) + 2) >> 2)
			o[2] = byte((uint(r0[a]) + uint(r0[b]) + uint(r1[c]) + uint(r1[d]) + 2) >> 2)
			o[3] = 0xFF
		}
	}
}

// Rett: un rettangolo dello schermo in pixel (posizione e grandezza).
type Rett struct{ X, Y, W, H int }

// Assoluto: dal tocco sul telefono (nx, ny tra 0 e 1 sull'immagine dello schermo che si vede) alle
// coordinate "assolute" del mouse di Windows su tutto il desktop virtuale (0..65535, per
// SendInput con MOUSEEVENTF_ABSOLUTE|MOUSEEVENTF_VIRTUALDESK). prim = lo schermo che si vede (3.3.2:
// quello scelto sul telefono, anche a sinistra o sopra in coordinate negative), virt = desktop
// virtuale (tutti gli schermi insieme), nelle stesse unità.
func Assoluto(nx, ny float64, prim, virt Rett) (int32, int32) {
	nx = limita01(nx)
	ny = limita01(ny)
	px := float64(prim.X) + nx*float64(max(prim.W-1, 0))
	py := float64(prim.Y) + ny*float64(max(prim.H-1, 0))
	vw, vh := float64(max(virt.W-1, 1)), float64(max(virt.H-1, 1))
	ax := math.Round((px - float64(virt.X)) * 65535 / vw)
	ay := math.Round((py - float64(virt.Y)) * 65535 / vh)
	return int32(math.Max(0, math.Min(65535, ax))), int32(math.Max(0, math.Min(65535, ay)))
}

func limita01(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
