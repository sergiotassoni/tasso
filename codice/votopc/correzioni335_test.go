package votopc

import "testing"

// 3.3.5: integrate Intel nuove e GeForce vecchie da portatile: il voto non si stima più dalla memoria.
func TestV335SchedeInTabella(t *testing.T) {
	for n, atteso := range map[string]int{
		"Intel(R) Arc(TM) B390 GPU": 54, "Intel(R) Arc(TM) B370 GPU": 48, "Intel(R) Graphics": 16,
		"NVIDIA GeForce 940MX": 12, "NVIDIA GeForce 930M": 8, "NVIDIA GeForce 920MX": 7,
		"NVIDIA GeForce GTX 960M": 22, "Intel(R) UHD Graphics 620": 12, "Intel(R) Arc(TM) Graphics": 34, "Intel(R) Arc(TM) 140V GPU": 40,
	} {
		if v, noto := VotoGPU(n, 2048); v != atteso || !noto {
			t.Errorf("%s: %d %v, atteso %d", n, v, noto, atteso)
		}
	}
}
