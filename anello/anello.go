// Tasso Cattura - foto e clip dei tuoi giochi.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

// Package anello è il buffer circolare in memoria della clip: tiene gli ultimi N secondi di
// video già codificato (H.264) e di audio, così "Salva la clip" non deve ricodificare nulla.
// Si buttano sempre gruppi interi che iniziano con un fotogramma chiave, così la clip salvata
// parte sempre da un'immagine completa.
package anello

import (
	"sync"
	"time"
)

// Pacchetto: un fotogramma codificato (o un pezzo di audio) con il suo tempo.
type Pacchetto struct {
	Tempo  time.Duration // dall'avvio della cattura
	Durata time.Duration // durata del pacchetto (per l'audio e l'ultimo fotogramma)
	Dati   []byte        // non va modificato dopo Aggiungi (viene condiviso con le copie)
	Chiave bool          // fotogramma chiave (l'audio è sempre "chiave")
}

// Anello tiene i pacchetti degli ultimi Durata (più un margine) senza superare MaxByte.
type Anello struct {
	mu      sync.Mutex
	p       []Pacchetto
	inizio  int // primo pacchetto valido in p (si compatta ogni tanto)
	byte    int64
	durata  time.Duration
	maxByte int64
}

// Nuovo crea un anello per clip di durata d, con al massimo maxByte di memoria (0 = senza limite).
func Nuovo(d time.Duration, maxByte int64) *Anello {
	return &Anello{durata: d, maxByte: maxByte}
}

// Imposta cambia durata e limite (per esempio quando l'utente sceglie 2 minuti invece di 30 s).
func (a *Anello) Imposta(d time.Duration, maxByte int64) {
	a.mu.Lock()
	a.durata, a.maxByte = d, maxByte
	a.pota()
	a.mu.Unlock()
}

// Aggiungi mette in coda un pacchetto (i tempi devono crescere).
func (a *Anello) Aggiungi(p Pacchetto) {
	a.mu.Lock()
	a.p = append(a.p, p)
	a.byte += int64(len(p.Dati))
	a.pota()
	a.mu.Unlock()
}

// margine: si tiene un po' più della durata, perché il fotogramma chiave da cui partire
// di solito è qualche istante prima del punto esatto.
const margine = 3 * time.Second

func (a *Anello) pota() {
	n := len(a.p)
	if n == a.inizio {
		return
	}
	ultimo := a.p[n-1].Tempo
	troppo := func() bool {
		if a.maxByte > 0 && a.byte > a.maxByte {
			return true
		}
		return ultimo-a.p[a.inizio].Tempo > a.durata+margine
	}
	for a.inizio < n-1 && troppo() {
		// butto un gruppo intero: il primo pacchetto e tutti quelli fino al prossimo chiave
		a.togli()
		for a.inizio < n-1 && !a.p[a.inizio].Chiave {
			a.togli()
		}
	}
	// compatto quando metà della fetta è vuota (niente copie a ogni fotogramma)
	if a.inizio > 1024 && a.inizio > n/2 {
		resto := make([]Pacchetto, n-a.inizio, (n-a.inizio)*2)
		copy(resto, a.p[a.inizio:])
		a.p, a.inizio = resto, 0
	}
}

func (a *Anello) togli() {
	a.byte -= int64(len(a.p[a.inizio].Dati))
	a.p[a.inizio] = Pacchetto{}
	a.inizio++
}

// Ultimi restituisce una copia dei pacchetti degli ultimi d (d<=0: tutti), a partire dal
// fotogramma chiave giusto: l'ultimo chiave che non è dopo l'inizio voluto, così la clip
// dura almeno d quando c'è abbastanza materiale.
func (a *Anello) Ultimi(d time.Duration) []Pacchetto {
	a.mu.Lock()
	defer a.mu.Unlock()
	v := a.p[a.inizio:]
	if len(v) == 0 {
		return nil
	}
	da := 0
	if d > 0 {
		voluto := v[len(v)-1].Tempo - d
		da = -1
		for i, p := range v {
			if p.Tempo > voluto {
				break
			}
			if p.Chiave {
				da = i
			}
		}
		if da < 0 { // c'è meno di d: parto dal primo chiave
			for i, p := range v {
				if p.Chiave {
					da = i
					break
				}
			}
			if da < 0 {
				return nil
			}
		}
	}
	out := make([]Pacchetto, len(v)-da)
	copy(out, v[da:])
	return out
}

// Dal restituisce i pacchetti con tempo >= t (per l'audio, allineato all'inizio del video).
func (a *Anello) Dal(t time.Duration) []Pacchetto {
	a.mu.Lock()
	defer a.mu.Unlock()
	v := a.p[a.inizio:]
	i := 0
	for i < len(v) && v[i].Tempo+v[i].Durata <= t {
		i++
	}
	out := make([]Pacchetto, len(v)-i)
	copy(out, v[i:])
	return out
}

// Byte è la memoria usata ora dai dati.
func (a *Anello) Byte() int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.byte
}

// Coperto è quanto tempo c'è ora in memoria.
func (a *Anello) Coperto() time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.p) == a.inizio {
		return 0
	}
	return a.p[len(a.p)-1].Tempo - a.p[a.inizio].Tempo
}

// Svuota toglie tutto (per esempio quando cambia la risoluzione).
func (a *Anello) Svuota() {
	a.mu.Lock()
	a.p, a.inizio, a.byte = nil, 0, 0
	a.mu.Unlock()
}
