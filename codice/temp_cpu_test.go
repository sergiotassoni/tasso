package main

import (
	"fmt"
	"strings"
	"testing"

	"tasso/tempcpu"
)

// La riga di cpuTempScript: lettera della fonte e gradi; la zona termica solo tra 20 e 110 °C.
func TestCpuTempDaScript(t *testing.T) {
	casi := []struct {
		in  string
		v   float64
		src string
	}{
		{"L63.5", 63.5, tempcpu.FonteLHM},
		{"O71", 71, tempcpu.FonteOHM},
		{"A45.2", 45.2, tempcpu.FonteZona},
		{"A16.8", -1, ""}, // zona termica finta
		{"A112", -1, ""},  // zona termica assurda
		{"L300", -1, ""},  // sensore assurdo
		{"H70", -1, ""},   // HWiNFO non passa da PowerShell
		{"", -1, ""},
		{"Lxx", -1, ""},
	}
	for _, c := range casi {
		v, s := cpuTempDaScript(c.in)
		if v != c.v || s != c.src {
			t.Errorf("cpuTempDaScript(%q) = %v %q, volevo %v %q", c.in, v, s, c.v, c.src)
		}
	}
}

// "Il PC si scalda" usa la temperatura letta da Tasso, prova anche OpenHardwareMonitor, accetta la
// zona termica solo se plausibile e, senza nessuna fonte, dice come vederla.
func TestCaldoProcessore(t *testing.T) {
	s, ok := passoPerID("fix_game_heat")
	if !ok {
		t.Fatal("manca fix_game_heat")
	}
	for _, f := range []string{"$TassoCpuTemp", "root/OpenHardwareMonitor", "root/LibreHardwareMonitor", "$c -ge 20 -and $c -le 110",
		// 3.3.3 (C1A-15): le soglie del caldo sono le stesse del controllo FPS (cpuLimiteC, cpuCaldoC)
		fmt.Sprintf("$ct -ge %d", cpuLimiteC), fmt.Sprintf("$ct -ge %d", cpuCaldoC), "$ct -gt 80", tempcpu.MessaggioNessunaFonte} {
		if !strings.Contains(s.Script, f) {
			t.Errorf("fix_game_heat: manca %q", f)
		}
	}
	for _, f := range []string{"root/OpenHardwareMonitor", "$c -ge 20 -and $c -le 110"} {
		if !strings.Contains(cpuTempScript, f) {
			t.Errorf("cpuTempScript: manca %q", f)
		}
	}
	r := leggiFile(t, "runner.go")
	if !strings.Contains(r, `if strings.Contains(script, "$TassoCpuTemp") {`) {
		t.Error("writeScript deve passare $TassoCpuTemp agli script che lo usano")
	}
}
