package ecoagg

import (
	"sync/atomic"
	"testing"
	"time"
)

// orologio finto: Dormi fa avanzare l'ora; gli eventi scattano a certi minuti.
type finto struct {
	t                     time.Duration
	fineReg, fineGioco    time.Duration // quando finiscono registrazione e gioco
	annullaA              time.Duration // quando premi Annulla (0 = mai)
	fasi                  []Fase
}

func (f *finto) attesa() Attesa {
	t0 := time.Date(2026, 11, 29, 20, 0, 0, 0, time.UTC)
	return Attesa{
		Registra:  func() bool { return f.t < f.fineReg },
		Gioco:     func() bool { return f.t < f.fineGioco },
		Annullata: func() bool { return f.annullaA > 0 && f.t >= f.annullaA },
		Fase:      func(x Fase) { f.fasi = append(f.fasi, x) },
		Ora:       func() time.Time { return t0.Add(f.t) },
		Dormi:     func(d time.Duration) { f.t += d },
		Massimo:   4 * time.Hour, SenzaConferma: 15 * time.Minute, Passo: 5 * time.Second, Pausa: 3 * time.Second,
	}
}

func TestAttesaBreveAggiorna(t *testing.T) {
	f := &finto{fineReg: 2 * time.Minute, fineGioco: 5 * time.Minute}
	if e := f.attesa().Aspetta(); e != AttesaFinita {
		t.Fatalf("esito %v", e)
	}
	if len(f.fasi) != 2 || f.fasi[0] != FaseRegistra || f.fasi[1] != FaseGioco {
		t.Fatalf("fasi %v", f.fasi)
	}
	if f.t < 5*time.Minute || f.t > 5*time.Minute+10*time.Second {
		t.Fatalf("finita a %v", f.t)
	}
}

// Dopo ore l'aggiornamento non parte da solo.
func TestAttesaLungaChiedeConferma(t *testing.T) {
	f := &finto{fineReg: 2 * time.Hour, fineGioco: 3 * time.Hour}
	if e := f.attesa().Aspetta(); e != AttesaDaConfermare {
		t.Fatalf("esito %v", e)
	}
}

// Il messaggio finale dice il motivo vero.
func TestAttesaMotivo(t *testing.T) {
	if e := (&finto{fineReg: 5 * time.Hour, fineGioco: 6 * time.Hour}).attesa().Aspetta(); e != AttesaRegistra {
		t.Fatalf("registra: %v", e)
	}
	f := &finto{fineReg: time.Hour, fineGioco: 6 * time.Hour}
	if e := f.attesa().Aspetta(); e != AttesaGioco {
		t.Fatalf("gioco: %v", e)
	}
	if f.fasi[len(f.fasi)-1] != FaseGioco {
		t.Fatalf("fasi %v", f.fasi)
	}
}

// Annulla ferma l'attesa entro mezzo secondo, anche durante la pausa e durante il gioco.
func TestAttesaAnnulla(t *testing.T) {
	for _, a := range []time.Duration{time.Second, 2*time.Minute + 6*time.Second, 7 * time.Minute} {
		f := &finto{fineReg: 2 * time.Minute, fineGioco: time.Hour, annullaA: a}
		if e := f.attesa().Aspetta(); e != AttesaAnnullata {
			t.Fatalf("annulla a %v: %v", a, e)
		}
		if f.t > a+500*time.Millisecond {
			t.Fatalf("annulla a %v: fermata a %v", a, f.t)
		}
	}
}

// Con l'orologio vero e Annulla da un altro filo (go test -race).
func TestAttesaAnnullaDaAltroFilo(t *testing.T) {
	var ann atomic.Bool
	a := Attesa{Registra: func() bool { return true }, Gioco: func() bool { return false }, Annullata: ann.Load,
		Ora: time.Now, Dormi: time.Sleep, Massimo: time.Minute, SenzaConferma: time.Minute, Passo: 50 * time.Millisecond, Pausa: 10 * time.Millisecond}
	fatto := make(chan EsitoAttesa)
	go func() { fatto <- a.Aspetta() }()
	time.Sleep(120 * time.Millisecond)
	ann.Store(true)
	select {
	case e := <-fatto:
		if e != AttesaAnnullata {
			t.Fatalf("esito %v", e)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Annulla non ferma l'attesa")
	}
}
