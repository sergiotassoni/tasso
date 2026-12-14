package tempcpu

import (
	"errors"
	"fmt"
	"testing"
)

// 3.3.2: riserva cpuDaSensore (etichette sconosciute) e motivo per l'isola.

func TestHWiNFOSensoreCPUEtichetteNuove(t *testing.T) {
	b := dump(FirmaHWiNFO, adesso, []string{"CPU [#0]: AMD Ryzen 9 9950X", "GPU [#0]: NVIDIA"}, []finta{
		{tipoTemperatura, 0, "Core Distance to TjMAX", gradiANSI, 99}, // non è una temperatura vera
		{tipoTemperatura, 0, "Core Temperatures", gradiANSI, 61},
		{tipoTemperatura, 0, "CPU SoC", gradiANSI, 55},
		{tipoTemperatura, 1, "Core Hotspot", gradiANSI, 88},        // GPU: mai
		{tipoTemperatura, 0, "Package Power Limit", gradiANSI, 95}, // limite: mai
		{tipoTemperatura, 0, "Motherboard", gradiANSI, 70},         // nome non da processore
	}, dimSensoreMin, dimLetturaMin)
	l, err := LeggiHWiNFO(b, adesso)
	if err != nil || l.Gradi != 61 || l.Nome != "Core Temperatures" || l.Fonte != FonteHWiNFO {
		t.Fatalf("got %+v %v", l, err)
	}
}

func TestHWiNFOSensoreNonCPUNessuna(t *testing.T) {
	b := dump(FirmaHWiNFO, adesso, []string{"GPU [#0]: NVIDIA", "ASUS ROG STRIX (Nuvoton)"}, []finta{
		{tipoTemperatura, 0, "GPU Temperature", gradiANSI, 60},
		{tipoTemperatura, 1, "CPU", gradiANSI, 45}, // la sonda della scheda madre: non è il sensore del processore
	}, dimSensoreMin, dimLetturaMin)
	_, err := LeggiHWiNFO(b, adesso)
	if !errors.Is(err, ErrNessuna) || MotivoHWiNFO(err) != "nessuna" {
		t.Fatalf("err %v", err)
	}
}

func TestHWiNFOSensoreCPUFahrenheitEIndiceFuori(t *testing.T) {
	b := dump(FirmaHWiNFO, adesso, []string{"CPU [#0]: Intel Core Ultra"}, []finta{
		{tipoTemperatura, 0, "P-core 0", "\xb0F", 158},    // 70 °C
		{tipoTemperatura, 7, "Core Max X", gradiANSI, 99}, // sensore che non esiste
	}, dimSensoreMin, dimLetturaMin)
	l, err := LeggiHWiNFO(b, adesso)
	if err != nil || l.Gradi < 69.9 || l.Gradi > 70.1 {
		t.Fatalf("got %+v %v", l, err)
	}
}

func TestMotivoHWiNFO(t *testing.T) {
	casi := []struct {
		err  error
		want string
	}{
		{nil, ""},
		{ErrSpenta, "spenta"},
		{fmt.Errorf("lettura: %w", ErrSpenta), "spenta"},
		{ErrVecchia, "ferma"},
		{ErrNessuna, "nessuna"},
		{ErrCorta, ""},
		{ErrFirma, ""},
	}
	for _, c := range casi {
		if g := MotivoHWiNFO(c.err); g != c.want {
			t.Errorf("%v: %q, voglio %q", c.err, g, c.want)
		}
	}
	// dalla memoria vera: firma DEAD e letture vecchie
	_, err := LeggiHWiNFO(dump(FirmaHWiNFOMorta, adesso, nil, nil, dimSensoreMin, dimLetturaMin), adesso)
	if MotivoHWiNFO(err) != "spenta" {
		t.Errorf("DEAD: %v", err)
	}
	vecchia := dump(FirmaHWiNFO, adesso.Add(-5*60e9), []string{"CPU [#0]"}, []finta{{tipoTemperatura, 0, "CPU Package", gradiANSI, 50}}, dimSensoreMin, dimLetturaMin)
	_, err = LeggiHWiNFO(vecchia, adesso)
	if MotivoHWiNFO(err) != "ferma" {
		t.Errorf("vecchia: %v", err)
	}
}

// 3.3.2: nel registro dei sensori mai più "sconosciuto".
func TestMotivoLeggibile(t *testing.T) {
	casi := []struct {
		presente bool
		err      error
		inizio   string
	}{
		{false, nil, "memoria assente"},
		{true, ErrSpenta, "memoria spenta"},
		{true, fmt.Errorf("x: %w", ErrVecchia), "memoria ferma"},
		{true, ErrNessuna, "nessun sensore"},
		{true, ErrFirma, "memoria non valida"},
		{true, nil, "nessuno"},
	}
	for _, c := range casi {
		if got := MotivoLeggibile(c.presente, c.err); len(got) < len(c.inizio) || got[:len(c.inizio)] != c.inizio {
			t.Errorf("%v %v: %q", c.presente, c.err, got)
		}
	}
}
