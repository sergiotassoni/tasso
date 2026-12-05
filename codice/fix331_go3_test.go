package main

import (
	"testing"
	"time"
)

// 3.3.1 (fix331-go3): clip e anti-cheat, giochi riconosciuti, FPS solo se servono, HWiNFO che parte.

func TestClipAntiCheatSoloPartita(t *testing.T) {
	sempreAccesi := map[string]bool{"vgtray.exe": true, "vgc.exe": true, "faceit.exe": true, "faceitservice.exe": true, "faceitclient.exe": true, "explorer.exe": true}
	if antiCheatPartitaDa("javaw.exe", sempreAccesi) || antiCheatPartitaDa("Minecraft.Windows.exe", sempreAccesi) || antiCheatPartitaDa("", sempreAccesi) {
		t.Error("Vanguard nel vassoio o FACEIT acceso bloccano la clip anche in Minecraft")
	}
	for _, davanti := range []string{"VALORANT-Win64-Shipping.exe", "cs2.exe", "FortniteClient-Win64-Shipping.exe", "r5apex.exe"} {
		if !antiCheatPartitaDa(davanti, nil) {
			t.Errorf("%s davanti: la clip deve restare bloccata", davanti)
		}
	}
	for _, servizio := range []string{"easyanticheat_eos.exe", "beservice_x64.exe", "eaanticheat.gameservice.exe", "valorant-win64-shipping.exe"} {
		if !antiCheatPartitaDa("discord.exe", map[string]bool{servizio: true}) {
			t.Errorf("con %s acceso (partita in corso) la clip deve restare bloccata", servizio)
		}
	}
}

func TestProgrammiNelleCartelleDeiGiochi(t *testing.T) {
	for _, exe := range []string{"riot client.exe", "losslessscaling.exe", "soundpad.exe", "vrmonitor.exe", "vrserver.exe", "vrcompositor.exe", "vrdashboard.exe"} {
		if !notGameExe[exe] {
			t.Errorf("%s preso per un gioco", exe)
		}
	}
	for _, exe := range []string{"valorant-win64-shipping.exe", "fortniteclient-win64-shipping.exe", "cs2.exe"} {
		if notGameExe[exe] {
			t.Errorf("%s non è più riconosciuto come gioco", exe)
		}
	}
}

func TestSceltaGiocoDavanti(t *testing.T) {
	for _, c := range []struct {
		pids           []uint32
		davanti, prima uint32
		want           int
	}{
		{nil, 5, 5, -1},
		{[]uint32{10, 20, 30}, 20, 10, 1}, // quello davanti vince
		{[]uint32{10, 20, 30}, 99, 30, 2}, // nessuno davanti: resta quello di prima
		{[]uint32{10, 20, 30}, 0, 0, 0},   // se no il primo
		{[]uint32{10, 20}, 0, 99, 0},      // quello di prima non c'è più
	} {
		if g := sceltaGioco(c.pids, c.davanti, c.prima); g != c.want {
			t.Errorf("sceltaGioco(%v, %d, %d) = %d, voluto %d", c.pids, c.davanti, c.prima, g, c.want)
		}
	}
}

func TestFpsFraScelti(t *testing.T) {
	if fpsFraScelti([]string{"ping", "gpuTemp"}) || fpsFraScelti(nil) {
		t.Error("FPS non scelti per l'isola chiusa: PresentMon non deve girare")
	}
	if !fpsFraScelti([]string{"ping", "fps"}) {
		t.Error("FPS scelti: PresentMon deve girare")
	}
}

func TestAttesaHWiNFO(t *testing.T) {
	dorme := func(time.Duration) {}
	n := 0
	if !attesaHWiNFO(func() bool { n++; return n > 5 }, func() bool { return false }, dorme) {
		t.Error("HWiNFO partito dopo 5 s: deve dire sì")
	}
	n = 0
	if attesaHWiNFO(func() bool { n++; return false }, func() bool { return false }, dorme) || n > 22 {
		t.Errorf("HWiNFO mai partito: deve dire no dopo circa 20 s (controlli: %d)", n)
	}
	// Windows chiede il permesso: si aspetta l'utente (risponde dopo 60 s)
	n = 0
	if !attesaHWiNFO(func() bool { n++; return n > 60 }, func() bool { return true }, dorme) {
		t.Error("permesso dato dopo 60 s: HWiNFO partito, niente messaggio di errore")
	}
}
