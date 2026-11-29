// Tasso Cattura - foto e clip dei tuoi giochi.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

// Package galleria: l'elenco di foto e clip nella cartella, le preferite, le miniature e la
// pulizia automatica. Tutto resta sul PC: nessun file esce da qui.
package galleria

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"tassocattura/mp4"
)

// Voce: un file della galleria.
type Voce struct {
	Percorso string  `json:"percorso"`
	Nome     string  `json:"nome"`
	Tipo     string  `json:"tipo"` // clip | foto
	Dim      int64   `json:"dim"`
	Ora      int64   `json:"ora"` // secondi Unix
	Dur      float64 `json:"dur,omitempty"`
	Gioco    string  `json:"gioco"`
	Pref     bool    `json:"pref"`
}

// Nascosta: la cartella di servizio dentro quella delle clip (preferite e miniature).
const Nascosta = ".tasso"

var reData = regexp.MustCompile(` \d{4}-\d{2}-\d{2} \d{2}-\d{2}-\d{2}( \(\d+\))?$`)

var (
	muDur  sync.Mutex
	durate = map[string]struct {
		mod time.Time
		d   float64
	}{}
)

// Elenco restituisce foto e clip, dalla più nuova.
func Elenco(cartella string) []Voce {
	pref := preferite(cartella)
	es, _ := os.ReadDir(cartella)
	var out []Voce
	for _, e := range es {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		tipo := ""
		switch ext {
		case ".mp4":
			tipo = "clip"
		case ".png", ".jpg":
			tipo = "foto"
		default:
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		p := filepath.Join(cartella, e.Name())
		base := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
		v := Voce{Percorso: p, Nome: e.Name(), Tipo: tipo, Dim: fi.Size(), Ora: fi.ModTime().Unix(), Pref: pref[e.Name()],
			Gioco: strings.TrimSpace(reData.ReplaceAllString(base, ""))}
		if v.Gioco == base {
			v.Gioco = ""
		}
		if tipo == "clip" {
			v.Dur = Durata(p, fi.ModTime())
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Ora > out[j].Ora })
	return out
}

// Durata di un MP4 in secondi (ricordata finché il file non cambia).
func Durata(p string, mod time.Time) float64 {
	muDur.Lock()
	if d, ok := durate[p]; ok && d.mod.Equal(mod) {
		muDur.Unlock()
		return d.d
	}
	muDur.Unlock()
	f, err := os.Open(p)
	if err != nil {
		return 0
	}
	defer f.Close()
	fi, _ := f.Stat()
	tr, err := mp4.Leggi(f, fi.Size())
	if err != nil {
		return 0
	}
	d := mp4.Durata(tr).Seconds()
	muDur.Lock()
	durate[p] = struct {
		mod time.Time
		d   float64
	}{mod, d}
	muDur.Unlock()
	return d
}

func filePref(cartella string) string { return filepath.Join(cartella, Nascosta, "preferite.json") }

func preferite(cartella string) map[string]bool {
	m := map[string]bool{}
	if b, err := os.ReadFile(filePref(cartella)); err == nil {
		var l []string
		if json.Unmarshal(b, &l) == nil {
			for _, n := range l {
				m[n] = true
			}
		}
	}
	return m
}

// Preferita segna o toglie la stella (le preferite non vengono mai pulite).
func Preferita(percorso string, si bool) error {
	cartella, nome := filepath.Dir(percorso), filepath.Base(percorso)
	m := preferite(cartella)
	if si {
		m[nome] = true
	} else {
		delete(m, nome)
	}
	var l []string
	for n := range m {
		l = append(l, n)
	}
	sort.Strings(l)
	b, _ := json.Marshal(l)
	if err := os.MkdirAll(filepath.Join(cartella, Nascosta), 0o755); err != nil {
		return err
	}
	return os.WriteFile(filePref(cartella), b, 0o644)
}

// FileMiniatura: dove sta la miniatura di una clip.
func FileMiniatura(percorso string) string {
	return filepath.Join(filepath.Dir(percorso), Nascosta, "miniature", filepath.Base(percorso)+".png")
}

// SalvaMiniatura scrive la miniatura di una clip.
func SalvaMiniatura(percorso string, im image.Image) error {
	f := FileMiniatura(percorso)
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		return err
	}
	var b bytes.Buffer
	if err := png.Encode(&b, Riduci(im, 480)); err != nil {
		return err
	}
	return os.WriteFile(f, b.Bytes(), 0o644)
}

// Riduci rimpicciolisce l'immagine a larghezza massima l (media dei punti).
func Riduci(im image.Image, l int) image.Image {
	r := im.Bounds()
	if r.Dx() <= l {
		return im
	}
	a := r.Dy() * l / r.Dx()
	out := image.NewRGBA(image.Rect(0, 0, l, a))
	for y := 0; y < a; y++ {
		y0, y1 := r.Min.Y+y*r.Dy()/a, r.Min.Y+(y+1)*r.Dy()/a
		for x := 0; x < l; x++ {
			x0, x1 := r.Min.X+x*r.Dx()/l, r.Min.X+(x+1)*r.Dx()/l
			var sr, sg, sb, n uint32
			for yy := y0; yy < y1; yy += 2 {
				for xx := x0; xx < x1; xx += 2 {
					cr, cg, cb, _ := im.At(xx, yy).RGBA()
					sr, sg, sb, n = sr+cr, sg+cg, sb+cb, n+1
				}
			}
			if n == 0 {
				n = 1
			}
			i := out.PixOffset(x, y)
			out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = uint8(sr/n>>8), uint8(sg/n>>8), uint8(sb/n>>8), 255
		}
	}
	return out
}

var (
	muMini sync.Mutex
	mini   = map[string]string{}
)

// Miniatura restituisce la miniatura come indirizzo data: per la pagina ("" se non c'è).
func Miniatura(percorso string) string {
	muMini.Lock()
	if u, ok := mini[percorso]; ok {
		muMini.Unlock()
		return u
	}
	muMini.Unlock()
	var u string
	if strings.EqualFold(filepath.Ext(percorso), ".mp4") {
		if b, err := os.ReadFile(FileMiniatura(percorso)); err == nil {
			u = "data:image/png;base64," + base64.StdEncoding.EncodeToString(b)
		}
	} else if f, err := os.Open(percorso); err == nil {
		im, _, err := image.Decode(f)
		f.Close()
		if err == nil {
			var b bytes.Buffer
			if png.Encode(&b, Riduci(im, 480)) == nil {
				u = "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
			}
		}
	}
	muMini.Lock()
	if len(mini) > 500 {
		mini = map[string]string{}
	}
	mini[percorso] = u
	muMini.Unlock()
	return u
}

// DaPulire: foto e clip più vecchie di giorni (non preferite), da mandare nel Cestino.
func DaPulire(cartella string, giorni int, ora time.Time) []string {
	if giorni <= 0 {
		return nil
	}
	limite := ora.Add(-time.Duration(giorni) * 24 * time.Hour).Unix()
	var out []string
	for _, v := range Elenco(cartella) {
		if !v.Pref && v.Ora < limite {
			out = append(out, v.Percorso)
		}
	}
	return out
}
