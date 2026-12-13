package dock

import (
	"encoding/json"
	"testing"
)

// correzioni-10: il pacchetto a isola chiusa contiene gpuTemp (e gpu) quando la scheda video è letta.
func TestGPUChiusaConTemperatura(t *testing.T) {
	p := map[string]interface{}{"cpu": 7.0}
	GPUChiusa(p, map[string]interface{}{"name": "Radeon", "temp": 31.0, "util": 4.0})
	if p["gpuTemp"] != 31.0 || p["gpu"] != 4.0 {
		t.Fatalf("pacchetto a isola chiusa senza GPU: %v", p)
	}
	b, _ := json.Marshal(p)
	var q map[string]interface{}
	if json.Unmarshal(b, &q) != nil || q["gpuTemp"] != 31.0 {
		t.Fatalf("gpuTemp non arriva alla pagina: %s", b)
	}
}

// Senza scheda video letta, senza sensore o con numeri strani: nessuna chiave (mai zero inventato).
func TestGPUChiusaSenzaSensore(t *testing.T) {
	casi := []map[string]interface{}{
		nil,
		{},
		{"util": nil, "temp": nil},
		{"util": 3.0}, // contatori di Windows senza sensore di temperatura
		{"temp": 0.0},
		{"temp": -5.0},
		{"temp": "31"},
	}
	for i, g := range casi {
		p := map[string]interface{}{}
		GPUChiusa(p, g)
		if _, c := p["gpuTemp"]; c {
			t.Errorf("caso %d: gpuTemp non doveva esserci: %v", i, p)
		}
		if i == 3 && p["gpu"] != 3.0 {
			t.Errorf("caso 3: la percentuale c'è anche senza temperatura: %v", p)
		}
	}
	GPUChiusa(nil, map[string]interface{}{"temp": 40.0}) // niente panic
}

func TestGPUChiusaServe(t *testing.T) {
	if !GPUChiusaServe(true) || GPUChiusaServe(false) {
		t.Fatal("la scheda video si legge a isola chiusa solo se l'isola si vede")
	}
}
