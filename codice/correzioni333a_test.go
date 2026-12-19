package main

import "testing"

// 3.3.3 (C3-7): l'isola dice "Modalità Gaming accesa" solo se la modalità di adesso è ancora Gaming. Se
// dopo il Boost hai scelto un'altra modalità a mano, PrevMode resta ma Gaming non è più accesa.
func TestC333BoostCambiAttiviGaming(t *testing.T) {
	impostazioniPulite(t)
	bMu.Lock()
	vecchio := bState
	bState = &boostState{History: map[string][]*fpsResult{}, PrevMode: "normale"}
	bMu.Unlock()
	t.Cleanup(func() {
		bMu.Lock()
		bState = vecchio
		bMu.Unlock()
	})
	settings.Mode = "gaming"
	if !hasStr(boostCambiAttivi(), "Modalità Gaming accesa") {
		t.Fatal("con Gaming accesa dal Boost deve dirlo")
	}
	settings.Mode = "silenzioso"
	if hasStr(boostCambiAttivi(), "Modalità Gaming accesa") {
		t.Fatal("con la Silenziosa scelta a mano non deve dire Gaming accesa")
	}
	settings.Mode = "gaming"
	bMu.Lock()
	bState.PrevSempre = true // Gaming non riuscita (o a metà)
	bMu.Unlock()
	if hasStr(boostCambiAttivi(), "Modalità Gaming accesa") {
		t.Fatal("con PrevSempre la Gaming del Boost non è riuscita: non deve dirlo")
	}
}

// 3.3.3 (C10-2): una regolazione per giocare che gamingResetAll non ha spento (anche senza copia di
// com'era, quindi non contata da valoriDiPrimaRimasti) conta come "non tornata", una volta sola.
func TestC333RestoGiocoSenzaCopia(t *testing.T) {
	impostazioniPulite(t)
	r := restoQualcosaDaRimettere([]string{msgGiocoRimasto})
	if len(r) != 1 || r[0] != msgGiocoRimasto {
		t.Fatalf("restoQualcosaDaRimettere = %v", r)
	}
	if r := restoQualcosaDaRimettere([]string{"Rete: rimessa com'era prima di Tasso."}); hasStr(r, msgGiocoRimasto) {
		t.Fatalf("niente rimasto, invece: %v", r)
	}
}
