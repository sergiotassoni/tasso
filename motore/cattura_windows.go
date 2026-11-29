// Tasso Cattura - foto e clip dei tuoi giochi.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

//go:build windows

package motore

import (
	"bytes"
	"errors"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"tassocattura/anello"
	"tassocattura/colore"
)

// Config: cosa catturare.
type Config struct {
	Monitor   int
	Qualita   string // normale | alta | massima
	Durata    time.Duration
	MaxByte   int64
	SuonoPC   bool
	Microfono bool
	Bitrate   int
}

// Stato per la pagina.
type Stato struct {
	Acceso   bool    `json:"acceso"`
	Errore   string  `json:"errore,omitempty"`
	Hardware bool    `json:"hardware"`
	Larg     int     `json:"larg"`
	Alt      int     `json:"alt"`
	Fps      int     `json:"fps"`
	Coperto  float64 `json:"coperto"` // secondi in memoria
	MemoriaB int64   `json:"memoria"`
	Registra bool    `json:"registra"`
	RegSec   float64 `json:"regSec"`
	Audio    string  `json:"audio,omitempty"` // errore audio (la clip si salva lo stesso)
}

// Motore: cattura continua in un filo suo.
type Motore struct {
	Clip      *Clip
	cfg       atomic.Pointer[Config]
	ferma     chan struct{}
	fatto     sync.WaitGroup
	richieste chan func(*Schermo)
	t0        time.Time
	mu        sync.Mutex
	stato     Stato
	reg       *Registrazione
	mesc      Mescolatore
	mescMu    sync.Mutex
}

// Avvia accende la cattura.
func Avvia(c Config) *Motore {
	m := &Motore{Clip: NuovaClip(c.Durata, c.MaxByte), ferma: make(chan struct{}), richieste: make(chan func(*Schermo), 4), t0: time.Now()}
	m.cfg.Store(&c)
	m.fatto.Add(1)
	go m.video()
	m.avviaAudio(c)
	return m
}

// Riconfigura cambia durata e memoria al volo; qualità, monitor e audio riavviano la cattura.
func (m *Motore) Riconfigura(c Config) *Motore {
	v := m.cfg.Load()
	if v.Qualita == c.Qualita && v.Monitor == c.Monitor && v.SuonoPC == c.SuonoPC && v.Microfono == c.Microfono {
		m.cfg.Store(&c)
		m.Clip.Video.Imposta(c.Durata, c.MaxByte)
		m.Clip.Audio.Imposta(c.Durata, 0)
		return m
	}
	m.Ferma()
	return Avvia(c)
}

// Ferma spegne tutto (una registrazione in corso viene salvata da chi chiama prima di questo).
func (m *Motore) Ferma() {
	select {
	case <-m.ferma:
	default:
		close(m.ferma)
	}
	m.fatto.Wait()
}

func (m *Motore) errore(e string) {
	m.mu.Lock()
	m.stato.Errore = e
	m.stato.Acceso = e == ""
	m.mu.Unlock()
}

// Stato attuale.
func (m *Motore) Stato() Stato {
	m.mu.Lock()
	s := m.stato
	if m.reg != nil {
		s.Registra, s.RegSec = true, m.reg.Durata().Seconds()
	}
	m.mu.Unlock()
	s.Coperto = m.Clip.Video.Coperto().Seconds()
	s.MemoriaB = m.Clip.Video.Byte() + m.Clip.Audio.Byte()
	return s
}

func (m *Motore) ora() time.Duration { return time.Since(m.t0) }

func (m *Motore) video() {
	defer m.fatto.Done()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer conCOM()()
	attesa := 500 * time.Millisecond
	for {
		select {
		case <-m.ferma:
			return
		default:
		}
		err := m.giro()
		if err == nil {
			return
		}
		m.errore(err.Error())
		// cambio di schermo intero o di risoluzione: riprovo presto, poi sempre più piano
		select {
		case <-m.ferma:
			return
		case <-time.After(attesa):
		}
		if err == errAccessoPerso {
			attesa = 200 * time.Millisecond
		} else if attesa < 10*time.Second {
			attesa *= 2
		}
	}
}

// giro: una sessione di cattura; finisce con errore (da riprovare) o nil quando si spegne.
func (m *Motore) giro() error {
	c := m.cfg.Load()
	s, err := ApriSchermo(c.Monitor)
	if err != nil {
		return err
	}
	defer s.Chiudi()
	fps := 60
	if c.Qualita == "normale" {
		fps = 30
	}
	// il primo fotogramma dice la misura vera dello schermo
	for i := 0; i < 50; i++ {
		if nuovo, err := s.Prendi(100); err != nil {
			return err
		} else if nuovo {
			break
		}
		select {
		case <-m.ferma:
			return nil
		default:
		}
	}
	larg, alt := colore.Misura(s.Larg, s.Alt, c.Qualita)
	enc, err := NuovoVideo(larg, alt, fps, c.Bitrate)
	if err != nil {
		return err
	}
	defer enc.Chiudi()
	m.Clip.Dimensioni(larg, alt)
	m.mu.Lock()
	m.stato = Stato{Acceso: true, Hardware: enc.Hardware(), Larg: larg, Alt: alt, Fps: fps}
	m.mu.Unlock()
	nv := make([]byte, larg*alt*3/2)
	pronto := false
	passo := time.Second / time.Duration(fps)
	prossimo := m.ora()
	for {
		select {
		case <-m.ferma:
			return nil
		case f := <-m.richieste: // foto: legge lo schermo a piena risoluzione in questo filo
			f(s)
		default:
		}
		resta := prossimo - m.ora()
		if resta < 0 {
			resta = 0
		}
		nuovo, err := s.Prendi(uint32(resta / time.Millisecond))
		if err != nil {
			return err
		}
		if nuovo || !pronto {
			if err := s.Leggi(func(px []byte, pa int) { colore.NV12Scala(nv, px, s.Larg&^1, s.Alt&^1, pa, larg, alt) }); err == nil {
				pronto = true
			}
		}
		t := m.ora()
		if t < prossimo || !pronto {
			continue
		}
		prossimo += passo
		if t-prossimo > 4*passo { // troppo indietro (PC sotto sforzo): salto i fotogrammi persi
			prossimo = t + passo
		}
		out, err := enc.Codifica(nv, t)
		if err != nil {
			return err
		}
		for _, u := range out {
			tp := time.Duration(u.tempo) * 100
			m.Clip.Video.Aggiungi(anello.Pacchetto{Tempo: tp, Durata: passo, Dati: u.dati, Chiave: u.chiave})
			m.mu.Lock()
			if m.reg != nil {
				m.reg.Video(tp, passo, u.dati, u.chiave)
			}
			m.mu.Unlock()
		}
	}
}

func (m *Motore) avviaAudio(c Config) {
	if c.Microfono {
		m.fatto.Add(1)
		go func() {
			defer m.fatto.Done()
			var r Ricampionatore
			_ = ascolta(false, m.ferma, func(s []float32, canali, freq int) {
				st := r.Converti(s, canali, freq)
				m.mescMu.Lock()
				m.mesc.Microfono(st)
				m.mescMu.Unlock()
			})
		}()
	}
	m.fatto.Add(1)
	go func() {
		defer m.fatto.Done()
		var r Ricampionatore
		err := ascolta(true, m.ferma, func(s []float32, canali, freq int) {
			st := r.Converti(s, canali, freq)
			if !c.SuonoPC { // solo microfono: il PC dà il ritmo, ma muto
				for i := range st {
					st[i] = 0
				}
			}
			m.mescMu.Lock()
			st = m.mesc.PC(st)
			m.mescMu.Unlock()
			pcm := A16(st)
			d := time.Duration(len(pcm)/Canali) * time.Second / Freq
			t := m.ora() - d
			m.Clip.Audio.Aggiungi(anello.Pacchetto{Tempo: t, Durata: d, Dati: PCMInByte(pcm), Chiave: true})
			m.mu.Lock()
			if m.reg != nil {
				m.reg.Audio(pcm)
			}
			m.mu.Unlock()
		})
		if err != nil {
			m.mu.Lock()
			m.stato.Audio = err.Error()
			m.mu.Unlock()
		}
	}()
}

// SalvaClip scrive gli ultimi d secondi.
func (m *Motore) SalvaClip(cartella, gioco string, d time.Duration) (string, error) {
	return m.Clip.Salva(cartella, gioco, d, time.Now())
}

// copiaSchermo copia i pixel dell'ultimo fotogramma (nel filo della cattura solo la copia).
func (m *Motore) copiaSchermo() ([]byte, int, int, int, error) {
	fatto := make(chan error, 1)
	var copia []byte
	var larg, alt, passo int
	f := func(s *Schermo) {
		fatto <- s.Leggi(func(px []byte, pa int) {
			copia = append([]byte(nil), px...)
			larg, alt, passo = s.Larg, s.Alt, pa
		})
	}
	select {
	case m.richieste <- f:
	case <-time.After(2 * time.Second):
		return nil, 0, 0, 0, ErrSchermo
	}
	select {
	case err := <-fatto:
		return copia, larg, alt, passo, err
	case <-time.After(5 * time.Second):
		return nil, 0, 0, 0, ErrSchermo
	}
}

// Foto salva lo schermo intero in PNG (alla risoluzione vera).
func (m *Motore) Foto(cartella, gioco string) (string, error) {
	copia, larg, alt, passo, err := m.copiaSchermo()
	if err != nil {
		return "", err
	}
	var dati bytes.Buffer
	if err := colore.PNG(&dati, copia, larg, alt, passo); err != nil {
		return "", err
	}
	if err := os.MkdirAll(cartella, 0o755); err != nil {
		return "", err
	}
	pth := Libero(filepath.Join(cartella, NomeFile(gioco, time.Now(), ".png")))
	return pth, os.WriteFile(pth, dati.Bytes(), 0o644)
}

// Istantanea: l'immagine attuale dello schermo (per la miniatura della clip).
func (m *Motore) Istantanea() (*image.RGBA, error) {
	copia, larg, alt, passo, err := m.copiaSchermo()
	if err != nil {
		return nil, err
	}
	return colore.Immagine(copia, larg, alt, passo), nil
}

// ErrSpento: la cattura non sta andando.
var ErrSpento = errors.New("cattura spenta")

// Registra accende o spegne la registrazione. Quando la spegne restituisce il file.
func (m *Motore) Registra(cartella, gioco string) (bool, string, error) {
	m.mu.Lock()
	r := m.reg
	if r == nil {
		st := m.stato
		m.mu.Unlock()
		if !st.Acceso {
			return false, "", ErrSpento
		}
		nr, err := IniziaRegistrazione(cartella, st.Larg, st.Alt)
		if err != nil {
			return false, "", err
		}
		m.mu.Lock()
		m.reg = nr
		m.mu.Unlock()
		return true, "", nil
	}
	m.reg = nil
	m.mu.Unlock()
	pth, err := r.Ferma(cartella, gioco, time.Now())
	return false, pth, err
}
