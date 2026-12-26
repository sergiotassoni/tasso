package main

import (
	"slices"
	"strings"
	"testing"

	"tasso/autotipo"
)

// Due "Usa e salva" di fila rifiutati dal sito: la password che vale ancora resta copiabile.
func TestV335GiroPasswordDiPrima(t *testing.T) {
	e := vaultEntry{Pw: "VERA"}
	for _, p := range []string{"G1", "G2", "G2", "G3", "G4", "G5", "G6"} {
		e.cambiaPassword(p)
		if p == "G2" && !slices.Equal(e.passate(), []string{"G1", "VERA"}) {
			t.Fatal(e.passate())
		}
	}
	if e.Pw != "G6" || !slices.Equal(e.passate(), []string{"G5", "G4", "G3", "G2", "G1"}) {
		t.Fatal(e.Pw, e.passate())
	}
	n := vaultEntry{}
	if n.cambiaPassword("X"); n.Pw != "X" || len(n.passate()) != 0 {
		t.Fatal("voce nuova:", n.passate())
	}
}

// La password non si scrive se la tastiera non è in un campo password.
func TestV335GiroPasswordNelCampoGiusto(t *testing.T) {
	s := &vtSegreto{pw: vtU16("Segreta"), inCampo: func() bool { return false }}
	m := vtScrivi(vtFg(), []autotipo.Passo{{Tipo: autotipo.Password}}, s)
	if m != msgVtNonPassword {
		t.Fatalf("%q", m)
	}
}

// Il profilo Prestazioni ricorda i due lati (caricatore e batteria) e la modalità di adesso.
func TestV335GiroProfiloDueLati(t *testing.T) {
	for _, on := range []bool{true, false} {
		s := perfProfileScript(on) + perfStateScript
		for _, f := range []string{"function On-Battery", "function Get-OverlayVero", "function Set-OverlayAltroLato", "function Get-PerfLati", "function Get-OverlayAdesso"} {
			if !strings.Contains(psPrelude+s, f) {
				t.Errorf("manca %s", f)
			}
		}
	}
}
