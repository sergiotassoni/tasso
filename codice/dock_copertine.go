package main

// Le copertine dei giochi recenti per l'isola (Steam, Epic, Xbox...): una sola immagine larga e
// leggera per gioco (al massimo 480 pixel, JPEG), fatta da Go. Prima quella già sul PC; se manca,
// la stessa immagine che la pagina Giochi di Tasso carica già dai negozi (solo Steam ed Epic).
// Si prepara in un filo a parte e si ricorda: il giro di ogni secondo dell'isola non aspetta mai.

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	dkCopGMu   sync.Mutex
	dkCopG     = map[string]string{}    // id del gioco -> copertina pronta ("" = non trovata)
	dkCopGQ    = map[string]time.Time{} // quando l'ho cercata (per riprovare più tardi se non c'era)
	dkCopGCorr = map[string]bool{}      // la sto preparando adesso
)

// dockCopertinaGioco: la copertina pronta per l'isola, oppure "" (e la prepara in un filo a parte:
// quando è pronta l'isola la riceve al giro dopo).
func dockCopertinaGioco(g gameEntry) string {
	dkCopGMu.Lock()
	defer dkCopGMu.Unlock()
	if v, ok := dkCopG[g.ID]; ok && (v != "" || time.Since(dkCopGQ[g.ID]) < 10*time.Minute) {
		return v
	}
	if dkCopGCorr[g.ID] {
		return ""
	}
	dkCopGCorr[g.ID] = true
	go func() {
		defer guard("dock_copertine.go:dockCopertinaGioco")
		v := copertinaPerIsola(g)
		dkCopGMu.Lock()
		dkCopG[g.ID], dkCopGQ[g.ID] = v, time.Now()
		delete(dkCopGCorr, g.ID)
		dkCopGMu.Unlock()
		if v != "" {
			dockCopertineDaRimandare()
		}
	}()
	return ""
}

// copertinaPerIsola: prima le immagini larghe (stanno meglio nel riquadro), poi le altre.
func copertinaPerIsola(g gameEntry) string {
	var locali []string
	if g.Store == "Steam" && g.steamApp != "" {
		if root := steamRoot(); root != "" {
			lc := filepath.Join(root, "appcache", "librarycache")
			for _, n := range []string{"library_hero.jpg", "library_header.jpg", "header.jpg", "library_600x900.jpg", "library_capsule.jpg"} {
				locali = append(locali, filepath.Join(lc, g.steamApp+"_"+n), filepath.Join(lc, g.steamApp, n))
				if m, _ := filepath.Glob(filepath.Join(lc, g.steamApp, "*", n)); len(m) > 0 {
					locali = append(locali, m...)
				}
			}
		}
	}
	for _, p := range locali {
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && st.Size() > 0 && st.Size() < 8<<20 {
			if b, err := os.ReadFile(p); err == nil {
				if v := copertinaPiccola(b); v != "" {
					return v
				}
			}
		}
	}
	for _, s := range []string{g.ImgAlt, g.Img} { // ImgAlt è quella larga (header di Steam, DieselGameBox di Epic)
		if strings.HasPrefix(s, "data:image/") && !strings.HasPrefix(s, "data:image/x-icon") {
			if i := strings.Index(s, ";base64,"); i > 0 {
				if b, err := base64.StdEncoding.DecodeString(s[i+8:]); err == nil {
					if v := copertinaPiccola(b); v != "" {
						return v
					}
				}
			}
		}
	}
	for _, s := range []string{g.ImgAlt, g.Img} {
		if copertinaIndirizzoOK(s) {
			if b := scaricaCopertina(s); b != nil {
				if v := copertinaPiccola(b); v != "" {
					return v
				}
			}
		}
	}
	return ""
}

// copertinaIndirizzoOK: solo le immagini dei negozi (Steam ed Epic), in https.
func copertinaIndirizzoOK(s string) bool {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return strings.HasSuffix(h, ".steamstatic.com") || h == "steamcdn-a.akamaihd.net" || strings.HasSuffix(h, ".epicgames.com") || h == "epicgames.com" || h == "images.gog-statics.com"
}

func scaricaCopertina(s string) []byte {
	c := &http.Client{Timeout: 10 * time.Second, Transport: trasportoInternet(), CheckRedirect: func(r *http.Request, _ []*http.Request) error {
		if !copertinaIndirizzoOK(r.URL.String()) {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	resp, err := c.Get(s)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil
	}
	return b
}

// copertinaPiccola: l'immagine rimpicciolita a 480 pixel di larghezza al massimo, in JPEG.
func copertinaPiccola(b []byte) string {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width < 32 || cfg.Height < 32 || cfg.Width*cfg.Height > 40e6 {
		return ""
	}
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return ""
	}
	dst := rimpicciolisci(src, 480)
	var out bytes.Buffer
	if jpeg.Encode(&out, dst, &jpeg.Options{Quality: 82}) != nil || out.Len() > 110000 {
		return ""
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(out.Bytes())
}

// rimpicciolisci: media dei pixel (niente scalini), fino a lato pixel di larghezza.
func rimpicciolisci(src image.Image, lato int) image.Image {
	r := src.Bounds()
	w, h := r.Dx(), r.Dy()
	if w <= lato {
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.Set(x, y, src.At(r.Min.X+x, r.Min.Y+y))
			}
		}
		return dst
	}
	nw, nh := lato, h*lato/w
	if nh < 1 {
		nh = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		y0, y1 := r.Min.Y+y*h/nh, r.Min.Y+(y+1)*h/nh
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < nw; x++ {
			x0, x1 := r.Min.X+x*w/nw, r.Min.X+(x+1)*w/nw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var sr, sg, sb, n uint64
			for yy := y0; yy < y1; yy++ {
				for xx := x0; xx < x1; xx++ {
					cr, cg, cb, _ := src.At(xx, yy).RGBA()
					sr, sg, sb, n = sr+uint64(cr), sg+uint64(cg), sb+uint64(cb), n+1
				}
			}
			dst.Set(x, y, color.RGBA64{uint16(sr / n), uint16(sg / n), uint16(sb / n), 0xffff})
		}
	}
	return dst
}
