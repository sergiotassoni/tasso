// Tasso Cattura - foto e clip dei tuoi giochi.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

package motore

import (
	"bufio"
	"errors"
	"os"
	"sync"
	"time"

	"tassocattura/mp4"
)

// Registrazione (Ctrl+Alt+R): i fotogrammi vanno su un file temporaneo mentre si registra (non
// in memoria: una registrazione può durare ore), l'audio va subito in AAC. Alla fine si scrive
// l'MP4 leggendo i fotogrammi dal file temporaneo.
type Registrazione struct {
	mu      sync.Mutex
	tmp     *os.File
	bw      *bufio.Writer
	pos     int64
	camp    []mp4.Campione
	t0      time.Duration
	inizio  bool
	aac     CodificatoreAAC
	blocchi [][]byte
	errAud  error
	sps     []byte // il primo fotogramma chiave intero (con SPS/PPS), per la descrizione
	larg    uint16
	alt     uint16
	err     error
	Avviata time.Time
}

// IniziaRegistrazione apre il file temporaneo nella cartella delle clip.
func IniziaRegistrazione(cartella string, larg, alt int) (*Registrazione, error) {
	if err := os.MkdirAll(cartella, 0o755); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(cartella, ".tasso-registrazione-*.tmp")
	if err != nil {
		return nil, err
	}
	r := &Registrazione{tmp: f, bw: bufio.NewWriterSize(f, 4<<20), larg: uint16(larg), alt: uint16(alt), Avviata: time.Now()}
	if NuovoAAC != nil {
		r.aac, r.errAud = NuovoAAC()
	}
	return r, nil
}

// Video aggiunge un fotogramma (si comincia dal primo chiave).
func (r *Registrazione) Video(t, d time.Duration, dati []byte, chiave bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err != nil || (!r.inizio && !chiave) {
		return
	}
	if !r.inizio {
		r.inizio, r.t0 = true, t
		r.sps = append([]byte(nil), dati...)
	}
	dati, k := mp4.AVCC(dati)
	if len(dati) == 0 {
		return
	}
	if _, err := r.bw.Write(dati); err != nil {
		r.err = err
		return
	}
	c := mp4.Campione{Chiave: chiave || k, Dati: dati}
	r.camp = append(r.camp, mp4.Campione{Tempo: int64((t - r.t0) * 90000 / time.Second), Durata: int64(d * 90000 / time.Second), Chiave: c.Chiave, Pos: r.pos, Lung: uint32(len(c.Dati))})
	r.pos += int64(len(c.Dati))
}

// Audio aggiunge PCM stereo 48 kHz (solo dopo il primo fotogramma, per restare in sincrono).
func (r *Registrazione) Audio(pcm []int16) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.inizio || r.aac == nil || r.errAud != nil {
		return
	}
	b, err := r.aac.Codifica(pcm)
	if err != nil {
		r.errAud = err
		return
	}
	r.blocchi = append(r.blocchi, b...)
}

// Durata registrata finora.
func (r *Registrazione) Durata() time.Duration { return time.Since(r.Avviata) }

// ErrRegistrazioneVuota: fermata prima del primo fotogramma.
var ErrRegistrazioneVuota = errors.New("registrazione vuota")

// Ferma chiude e scrive l'MP4 (restituisce il percorso).
func (r *Registrazione) Ferma(cartella, gioco string, ora time.Time) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	defer func() {
		r.tmp.Close()
		os.Remove(r.tmp.Name())
		if r.aac != nil {
			r.aac.Chiudi()
		}
	}()
	if r.err != nil {
		return "", r.err
	}
	if len(r.camp) == 0 {
		return "", ErrRegistrazioneVuota
	}
	if err := r.bw.Flush(); err != nil {
		return "", err
	}
	// descrizione dal primo chiave
	var sps, pps []byte
	for _, n := range mp4.NAL(r.sps) {
		if len(n) > 0 && n[0]&0x1F == 7 && sps == nil {
			sps = n
		}
		if len(n) > 0 && n[0]&0x1F == 8 && pps == nil {
			pps = n
		}
	}
	if len(sps) < 4 || pps == nil {
		return "", mp4.ErrSenzaSPS
	}
	vt := mp4.Traccia{Tipo: "vide", Scala: 90000, Larg: r.larg, Alt: r.alt, Campioni: r.camp, Fonte: r.tmp, Voce: mp4.VoceAVC1(sps, pps, r.larg, r.alt)}
	tracce := []mp4.Traccia{vt}
	if r.aac != nil && r.errAud == nil {
		if resto, err := r.aac.Fine(); err == nil {
			r.blocchi = append(r.blocchi, resto...)
		}
		if at, err := mp4.AudioAAC(r.blocchi, Freq, Canali, KbpsAudio); err == nil && len(at.Campioni) > 0 {
			tracce = append(tracce, at)
		}
	}
	return scriviFile(cartella, NomeFile(gioco, ora, ".mp4"), tracce)
}

// Annulla butta la registrazione (per esempio alla chiusura con errore).
func (r *Registrazione) Annulla() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tmp.Close()
	os.Remove(r.tmp.Name())
}
