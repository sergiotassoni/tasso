// Tasso Cattura - foto e clip dei tuoi giochi.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

// Package motore mette insieme cattura, codifica e file: la parte comune è qui (si prova anche
// su Linux), quella che parla con Windows (schermo, scheda video, audio) è nei file _windows.go.
package motore

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"tassocattura/anello"
	"tassocattura/mp4"
)

// CodificatoreAAC trasforma PCM (stereo 48 kHz, 16 bit) in blocchi AAC grezzi da 1024 campioni.
type CodificatoreAAC interface {
	Codifica(pcm []int16) ([][]byte, error)
	Fine() ([][]byte, error)
	Chiudi()
}

// NuovoAAC crea il codificatore AAC (su Windows: Media Foundation; nei test: uno finto).
var NuovoAAC func() (CodificatoreAAC, error)

// KbpsAudio: qualità dell'audio AAC.
const KbpsAudio = 160

// Clip: i buffer della clip e cosa serve per scriverla.
type Clip struct {
	Video *anello.Anello // fotogrammi H.264 (Annex B)
	Audio *anello.Anello // PCM stereo 48 kHz int16 (little endian) a pezzi
	mu    sync.Mutex
	larg  uint16
	alt   uint16
}

// NuovaClip prepara i buffer per clip di durata d con al massimo maxByte di memoria per il video.
func NuovaClip(d time.Duration, maxByte int64) *Clip {
	return &Clip{Video: anello.Nuovo(d, maxByte), Audio: anello.Nuovo(d, 0)}
}

// Dimensioni del video codificato (cambiano con la qualità o lo schermo).
func (c *Clip) Dimensioni(larg, alt int) {
	c.mu.Lock()
	if int(c.larg) != larg || int(c.alt) != alt {
		c.Video.Svuota()
		c.Audio.Svuota()
	}
	c.larg, c.alt = uint16(larg), uint16(alt)
	c.mu.Unlock()
}

// ErrNienteInMemoria: la cattura non ha ancora niente (appena acceso, o schermo bloccato).
var ErrNienteInMemoria = errors.New("niente in memoria")

// Salva scrive gli ultimi d secondi in un MP4 nella cartella e restituisce il percorso.
func (c *Clip) Salva(cartella, gioco string, d time.Duration, ora time.Time) (string, error) {
	v := c.Video.Ultimi(d)
	if len(v) == 0 {
		return "", ErrNienteInMemoria
	}
	c.mu.Lock()
	larg, alt := c.larg, c.alt
	c.mu.Unlock()
	fr := make([]mp4.FotogrammaH264, len(v))
	for i, p := range v {
		fr[i] = mp4.FotogrammaH264{Tempo: p.Tempo, Durata: p.Durata, Dati: p.Dati, Chiave: p.Chiave}
	}
	vt, err := mp4.VideoH264(fr, larg, alt)
	if err != nil {
		return "", err
	}
	tracce := []mp4.Traccia{vt}
	if at, err := c.tracciaAudio(v[0].Tempo, v[len(v)-1].Tempo+v[len(v)-1].Durata); err == nil && len(at.Campioni) > 0 {
		tracce = append(tracce, at)
	}
	return scriviFile(cartella, NomeFile(gioco, ora, ".mp4"), tracce)
}

// tracciaAudio prende il PCM tra t0 e t1 (allineato al video) e lo codifica in AAC.
func (c *Clip) tracciaAudio(t0, t1 time.Duration) (mp4.Traccia, error) {
	if NuovoAAC == nil {
		return mp4.Traccia{}, errors.New("AAC non disponibile")
	}
	pz := c.Audio.Dal(t0)
	if len(pz) == 0 {
		return mp4.Traccia{}, errors.New("niente audio")
	}
	var pcm []int16
	// il primo pezzo può iniziare prima di t0: taglio il pezzo in più; se inizia dopo, silenzio
	salta := int64(t0-pz[0].Tempo) * Freq / int64(time.Second) * Canali
	if salta < 0 {
		pcm = make([]int16, -salta)
		salta = 0
	}
	totale := int64(t1-t0) * Freq / int64(time.Second) * Canali
	for _, p := range pz {
		for i := 0; i+1 < len(p.Dati); i += 2 {
			if salta > 0 {
				salta--
				continue
			}
			pcm = append(pcm, int16(binary.LittleEndian.Uint16(p.Dati[i:])))
		}
		if int64(len(pcm)) >= totale {
			break
		}
	}
	if int64(len(pcm)) > totale {
		pcm = pcm[:totale]
	}
	enc, err := NuovoAAC()
	if err != nil {
		return mp4.Traccia{}, err
	}
	defer enc.Chiudi()
	bl, err := enc.Codifica(pcm)
	if err != nil {
		return mp4.Traccia{}, err
	}
	resto, err := enc.Fine()
	if err != nil {
		return mp4.Traccia{}, err
	}
	return mp4.AudioAAC(append(bl, resto...), Freq, Canali, KbpsAudio)
}

// PCMInByte prepara un pezzo di audio per il buffer.
func PCMInByte(s []int16) []byte {
	b := make([]byte, len(s)*2)
	for i, v := range s {
		binary.LittleEndian.PutUint16(b[i*2:], uint16(v))
	}
	return b
}

func scriviFile(cartella, nome string, tracce []mp4.Traccia) (string, error) {
	if err := os.MkdirAll(cartella, 0o755); err != nil {
		return "", err
	}
	finale := Libero(filepath.Join(cartella, nome))
	tmp := finale + ".parziale"
	f, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	bw := bufio.NewWriterSize(f, 4<<20)
	err = mp4.Scrivi(bw, tracce)
	if err == nil {
		err = bw.Flush()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return "", err
	}
	return finale, os.Rename(tmp, finale)
}

// Libero: se il nome c'è già aggiunge (2), (3)...
func Libero(p string) string {
	if _, err := os.Stat(p); err != nil {
		return p
	}
	ext := filepath.Ext(p)
	base := strings.TrimSuffix(p, ext)
	for i := 2; i < 1000; i++ {
		q := fmt.Sprintf("%s (%d)%s", base, i, ext)
		if _, err := os.Stat(q); err != nil {
			return q
		}
	}
	return p
}

// NomeFile: "Gioco 2026-11-27 21-42-05.mp4" (senza gioco: "Tasso Cattura ...").
// Il nome del gioco viene dal programma in primo piano: si tengono solo caratteri sicuri.
func NomeFile(gioco string, ora time.Time, ext string) string {
	var b strings.Builder
	for _, r := range gioco {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		}
	}
	g := strings.Trim(strings.TrimSpace(b.String()), ".")
	if len([]rune(g)) > 40 {
		g = string([]rune(g)[:40])
	}
	if g == "" {
		g = "Tasso Cattura"
	}
	return g + " " + ora.Format("2006-01-02 15-04-05") + ext
}
