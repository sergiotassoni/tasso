package ottimizza

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"tasso/votopc"
)

// Giro 10 (G10-02): "è un portatile?" ha una sola risposta in Tasso, quella di Ottimizza tutto:
// votopc.Portatile (tipo di PC, telaio, batteria solo se non è un gruppo di continuità) e, se Windows
// non risponde, DecidiPortatile. Gli script la ricevono da Go come $TassoPortatile / $TassoPortatileDubbio
// (psPortatile in ottimizza_win.go, aggiunta da corpoScript in runner.go).

// La decisione che arriva agli script ($TassoPortatile, $TassoPortatileDubbio) nei casi veri.
func TestG10PortatileUPS(t *testing.T) {
	casi := []struct {
		nome          string
		letto         bool
		tipo          int
		telai         []int
		batterie      []string
		flag          uint8 // GetSystemPowerStatus.BatteryFlag
		port, dubbio  bool
		nonDireDubbio bool
	}{
		// il caso del giro 10: PC fisso (tipo 1, telaio 3) con un UPS APC o Eaton in USB
		{"fisso con UPS APC", true, 1, []int{3}, []string{"Back-UPS ES 700 FW:871.O1.I USB FW:O1 APC"}, 8, false, false, false},
		{"fisso con UPS Eaton", true, 1, []int{3}, []string{"Eaton 5E UPS"}, 8, false, false, false},
		// anche se Windows non dice né tipo né telaio, un UPS non fa un portatile
		{"fisso ignoto con UPS", true, 0, []int{2}, []string{"Uninterruptible Power Supply"}, 8, false, false, false},
		{"fisso senza batteria", true, 1, []int{3}, nil, 128, false, false, false},
		{"portatile (tipo 2)", true, 2, []int{10}, []string{"DELL 7FHHV"}, 0, true, false, false},
		{"portatile (solo telaio)", true, 0, []int{9}, nil, 0, true, false, false},
		{"tipo e telaio ignoti, batteria vera", true, 0, []int{2}, []string{"Primary Battery"}, 0, true, false, false},
		// Windows non ha risposto: nel dubbio portatile (il piano non si cambia), ma non si dice "è un portatile"
		{"lettura non riuscita, batteria", false, 0, nil, nil, 1, true, true, true},
		{"lettura non riuscita, nessuna batteria", false, 0, nil, nil, 128, false, false, false},
	}
	for _, c := range casi {
		p, d := DecidiPortatile(c.letto, votopc.Portatile(c.tipo, c.telai, c.batterie), c.flag)
		if p != c.port || d != c.dubbio {
			t.Errorf("%s: portatile=%v dubbio=%v, attesi %v %v", c.nome, p, d, c.port, c.dubbio)
		}
		// le due regole degli script: piano energetico ($TassoPortatile) e frase "è un portatile"
		cambiaPiano := !p
		dice := p && !d
		if cambiaPiano != (!c.port) || dice != (c.port && !c.nonDireDubbio) {
			t.Errorf("%s: cambia piano=%v, dice portatile=%v", c.nome, cambiaPiano, dice)
		}
	}
}

// Caccia ai fratelli: nessuno script di Tasso decide "portatile" da solo guardando se c'è una batteria
// (Win32_Battery) o il telaio. Ammessi solo: la lettura dei dati grezzi per votopc.Portatile
// (infoPCScript), i controlli "sta andando a batteria adesso" (BatteryStatus 1, vero anche con un UPS
// durante un blackout), il passaggio "La batteria del portatile dura poco" (rapporto della batteria,
// chiesto da te) e le righe già sotto $TassoPortatile.
func TestG10PortatileUnaRegola(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "runner.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "psWUOccupato(resto)+psPortatile(resto)") {
		t.Fatal("corpoScript non passa $TassoPortatile agli script (psPortatile)")
	}
	ow, _ := os.ReadFile(filepath.Join("..", "ottimizza_win.go"))
	if !strings.Contains(string(ow), "pc.Portatile, pc.PortatileDubbio = portatileDa(in)") ||
		!strings.Contains(string(ow), "p, d := portatileDa(leggiInfoPC())") {
		t.Fatal("Ottimizza tutto e gli script non usano la stessa portatileDa")
	}
	// leggiInfoPC tiene infoMu mentre fa girare infoPCScript: se quello script usasse $TassoPortatile,
	// psPortatile richiamerebbe leggiInfoPC e Tasso si bloccherebbe.
	bg, _ := os.ReadFile(filepath.Join("..", "bench_gpu.go"))
	i := strings.Index(string(bg), "const infoPCScript = `")
	j := strings.Index(string(bg)[i+22:], "`")
	if i < 0 || j < 0 || strings.Contains(string(bg)[i:i+22+j], "$TassoPortatile") {
		t.Fatal("infoPCScript non trovato o usa $TassoPortatile (si richiamerebbe da solo)")
	}
	reBat := regexp.MustCompile(`Win32_Battery|ChassisTypes|PCSystemType`)
	files, _ := filepath.Glob(filepath.Join("..", "*.go"))
	trovati := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		c, _ := os.ReadFile(f)
		for i, riga := range strings.Split(string(c), "\n") {
			if !reBat.MatchString(riga) {
				continue
			}
			trovati++
			base := filepath.Base(f)
			switch {
			case base == "bench_gpu.go" && strings.Contains(riga, "try { $"): // infoPCScript: dati grezzi per votopc
			case strings.Contains(riga, "$TassoPortatile"):
			case strings.Contains(riga, "BatteryStatus -eq 1") && !strings.Contains(riga, "portatil"):
			case base == "steps_office2.go" && strings.Contains(riga, "Questo PC non ha una batteria"):
			default:
				t.Errorf("%s:%d: decide da solo se è un portatile: %s", base, i+1, strings.TrimSpace(riga))
			}
		}
	}
	if trovati == 0 {
		t.Fatal("nessuna riga trovata: il test non guarda i file giusti")
	}
	// i punti corretti nel giro 10 usano davvero la decisione di Go
	for f, pezzo := range map[string]string{
		"steps_gamefix2.go": "elseif ($TassoPortatile) { Say 'Sui portatili non cambio il piano energetico",
		"fpscheck.go":       "laptop = [bool]($TassoPortatile -and -not $TassoPortatileDubbio)",
		"steps.go":          "laptop = [bool]($TassoPortatile -and -not $TassoPortatileDubbio) }",
		"steps_gamefix4.go": "$lap = [bool]($TassoPortatile -and -not $TassoPortatileDubbio)",
		"perf.go":           "$isLaptop = [bool]($TassoPortatile -and -not $TassoPortatileDubbio)",
		"gpudriver.go":      "$lap = [bool]($TassoPortatile -and -not $TassoPortatileDubbio)",
		"detect.go":         "if ($TassoPortatile -and (Get-CimInstance Win32_Battery",
	} {
		c, _ := os.ReadFile(filepath.Join("..", f))
		if !strings.Contains(string(c), pezzo) {
			t.Errorf("%s: manca %q", f, pezzo)
		}
	}
	// "Pochi FPS": nel dubbio non cambia il piano e dice la frase del dubbio (la stessa di Ottimizza tutto)
	c, _ := os.ReadFile(filepath.Join("..", "steps_gamefix2.go"))
	if !strings.Contains(string(c), "if ($TassoPortatile -and $TassoPortatileDubbio) { Say '"+msgPianoDubbio+"' }") {
		t.Error("Pochi FPS: manca la frase del dubbio di Ottimizza tutto")
	}
}
