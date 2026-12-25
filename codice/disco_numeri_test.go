package main

import (
	"regexp"
	"strings"
	"testing"
)

// 3.3.4: Windows può dare lo stato dei dischi in numeri (0, 1, 2) invece che a parole. Sul PC di Sergio si leggeva
// "Sabrent Rocket 4.0 Plus: 0", e un disco a rischio (2) sarebbe passato senza avviso.
func TestDischiAncheInNumeri(t *testing.T) {
	var disco string
	for _, s := range allSteps {
		if s.ID == "disk_health" {
			disco = s.Script
		}
	}
	for _, v := range []string{"@('Healthy', '0')", "@('Warning', '1')", "@('Unhealthy', '2')", "@('SSD', '4')", "@('HDD', '3')"} {
		if !strings.Contains(disco, v) {
			t.Errorf("Salute dei dischi non riconosce %s", v)
		}
	}
	solo := regexp.MustCompile(`(HealthStatus|MediaType|BusType)\)? -eq '(Healthy|Warning|Unhealthy|SSD|HDD|USB)'`)
	for _, s := range allSteps {
		if m := solo.FindString(s.Script); m != "" {
			t.Errorf("%s: legge solo le parole: %s", s.ID, m)
		}
	}
	if m := solo.FindString(analyzeScript); m != "" {
		t.Errorf("analisi: %s", m)
	}
}
