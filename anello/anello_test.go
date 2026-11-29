package anello

import (
	"testing"
	"time"
)

// video finto: 60 fps, un chiave ogni secondo, 1000 byte a fotogramma
func riempi(a *Anello, secondi int) {
	for i := 0; i < secondi*60; i++ {
		a.Aggiungi(Pacchetto{Tempo: time.Duration(i) * time.Second / 60, Durata: time.Second / 60, Dati: make([]byte, 1000), Chiave: i%60 == 0})
	}
}

func TestTieneSoloLaDurata(t *testing.T) {
	a := Nuovo(30*time.Second, 0)
	riempi(a, 120)
	c := a.Coperto()
	if c < 30*time.Second || c > 30*time.Second+margine+time.Second {
		t.Fatalf("coperto %v", c)
	}
	v := a.Ultimi(0)
	if !v[0].Chiave {
		t.Fatal("il primo pacchetto deve essere chiave")
	}
}

func TestUltimiPartonoDaUnChiave(t *testing.T) {
	a := Nuovo(30*time.Second, 0)
	riempi(a, 100)
	for _, d := range []time.Duration{15 * time.Second, 30 * time.Second, 7500 * time.Millisecond} {
		v := a.Ultimi(d)
		if !v[0].Chiave {
			t.Fatalf("%v: primo non chiave", d)
		}
		dur := v[len(v)-1].Tempo - v[0].Tempo
		if dur < d || dur > d+time.Second {
			t.Fatalf("%v: durata %v", d, dur)
		}
	}
}

func TestPocoMateriale(t *testing.T) {
	a := Nuovo(30*time.Second, 0)
	riempi(a, 5)
	v := a.Ultimi(30 * time.Second)
	if len(v) != 300 || !v[0].Chiave {
		t.Fatalf("attesi 300 pacchetti, %d", len(v))
	}
	if Nuovo(time.Second, 0).Ultimi(time.Second) != nil {
		t.Fatal("anello vuoto")
	}
}

func TestLimiteMemoria(t *testing.T) {
	a := Nuovo(5*time.Minute, 2_000_000) // 2 MB: circa 33 s di questo video finto
	riempi(a, 120)
	if a.Byte() > 2_000_000 {
		t.Fatalf("troppa memoria: %d", a.Byte())
	}
	if !a.Ultimi(0)[0].Chiave {
		t.Fatal("dopo il taglio per memoria il primo deve essere chiave")
	}
}

func TestCambioDurata(t *testing.T) {
	a := Nuovo(time.Minute, 0)
	riempi(a, 90)
	a.Imposta(15*time.Second, 0)
	if a.Coperto() > 15*time.Second+margine+time.Second {
		t.Fatalf("coperto %v", a.Coperto())
	}
}

func TestDal(t *testing.T) {
	a := Nuovo(time.Minute, 0)
	for i := 0; i < 100; i++ { // audio a pezzi di 10 ms
		a.Aggiungi(Pacchetto{Tempo: time.Duration(i) * 10 * time.Millisecond, Durata: 10 * time.Millisecond, Dati: []byte{1}, Chiave: true})
	}
	v := a.Dal(505 * time.Millisecond)
	if v[0].Tempo != 500*time.Millisecond || len(v) != 50 {
		t.Fatalf("primo %v, n %d", v[0].Tempo, len(v))
	}
}

func TestCompattaSenzaPerdere(t *testing.T) {
	a := Nuovo(2*time.Second, 0)
	riempi(a, 200) // 12000 pacchetti: compatta più volte
	v := a.Ultimi(0)
	for i := 1; i < len(v); i++ {
		if v[i].Tempo <= v[i-1].Tempo {
			t.Fatal("ordine perso")
		}
	}
}
