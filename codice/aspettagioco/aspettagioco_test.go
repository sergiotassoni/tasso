package aspettagioco

import (
	"testing"
	"time"
)

// orologio finto: conta i secondi "dormiti" senza aspettare davvero.
type finto struct{ dormito time.Duration }

func (f *finto) dorme(d time.Duration) { f.dormito += d }

func TestAspettaTrovatoSubito(t *testing.T) {
	f := &finto{}
	n := 0
	ok := Aspetta(20*time.Second, time.Second, func() bool { n++; return true }, nil, f.dorme)
	if !ok || n != 1 || f.dormito != 0 {
		t.Fatalf("trovato subito: ok=%v controlli=%d dormito=%v", ok, n, f.dormito)
	}
}

func TestAspettaTrovatoDopo(t *testing.T) {
	f := &finto{}
	n := 0
	// torni nel gioco dopo 7 secondi: al controllo numero 8 (0,1,...,7 s)
	ok := Aspetta(20*time.Second, time.Second, func() bool { n++; return f.dormito >= 7*time.Second }, nil, f.dorme)
	if !ok || n != 8 || f.dormito != 7*time.Second {
		t.Fatalf("trovato dopo 7 s: ok=%v controlli=%d dormito=%v", ok, n, f.dormito)
	}
}

func TestAspettaTrovatoAllUltimo(t *testing.T) {
	f := &finto{}
	ok := Aspetta(20*time.Second, time.Second, func() bool { return f.dormito == 20*time.Second }, nil, f.dorme)
	if !ok {
		t.Fatal("il controllo alla fine dei 20 secondi deve contare")
	}
}

func TestAspettaNonTrovato(t *testing.T) {
	f := &finto{}
	n := 0
	ok := Aspetta(Secondi*time.Second, Passo, func() bool { n++; return false }, nil, f.dorme)
	if ok || n != 21 || f.dormito != 20*time.Second {
		t.Fatalf("mai trovato: ok=%v controlli=%d dormito=%v (attesi 21 controlli in 20 s)", ok, n, f.dormito)
	}
}

func TestAspettaFermo(t *testing.T) {
	f := &finto{}
	n := 0
	ok := Aspetta(20*time.Second, time.Second, func() bool { n++; return false }, func() bool { return f.dormito >= 3*time.Second }, f.dorme)
	if ok || f.dormito != 3*time.Second || n != 4 {
		t.Fatalf("fermato dopo 3 s: ok=%v controlli=%d dormito=%v", ok, n, f.dormito)
	}
}

func TestAspettaPassoZero(t *testing.T) {
	f := &finto{}
	if Aspetta(3*time.Second, 0, func() bool { return false }, nil, f.dorme) || f.dormito != 3*time.Second {
		t.Fatalf("passo 0 = 1 secondo: dormito %v", f.dormito)
	}
}

func TestConta(t *testing.T) {
	casi := []struct {
		nome           string
		f              Finestra
		grande, ridott bool
	}{
		{"visibile grande (gioco davanti o dietro)", Finestra{Visibile: true, W: 1920, H: 1080}, true, false},
		{"visibile ridotta a icona (regola di sempre)", Finestra{Visibile: true, Icona: true, W: 160, H: 28}, true, false},
		{"visibile piccola (helper, tray)", Finestra{Visibile: true, W: 200, H: 100}, false, false},
		{"nascosta grande (schermo intero esclusivo dopo Alt+Tab)", Finestra{W: 1920, H: 1080}, false, true},
		{"nascosta a icona", Finestra{Icona: true}, false, true},
		{"nascosta piccola (finestre di servizio)", Finestra{W: 1, H: 1}, false, false},
		{"nascosta vuota", Finestra{}, false, false},
	}
	for _, c := range casi {
		g, r := Conta(c.f, 640, 400)
		if g != c.grande || r != c.ridott {
			t.Errorf("%s: grande=%v ridotta=%v, attesi %v %v", c.nome, g, r, c.grande, c.ridott)
		}
	}
}

func TestAlClic(t *testing.T) {
	if AlClic("League of Legends", "Altro") != "League of Legends" {
		t.Error("vince il gioco con la finestra grande")
	}
	if AlClic("", "League of Legends") != "League of Legends" {
		t.Error("gioco ridotto a icona: va riconosciuto al clic")
	}
	if AlClic("", "") != "" {
		t.Error("nessun gioco")
	}
}

func TestDaAspettare(t *testing.T) {
	if DaAspettare("League of Legends") || !DaAspettare("") {
		t.Error("si aspetta solo se davanti non c'è un gioco")
	}
}
