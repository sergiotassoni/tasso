package main

import (
	"os"
	"strings"
	"testing"
)

// 3.3.3 (caccia C4): i servizi si fermano e ripartono con un tempo massimo; i passaggi che svuotano
// cartelle dicono cosa è rimasto e non riescono se la cartella è stata rifiutata.
func TestC333ServiziConTempoMassimo(t *testing.T) {
	for _, id := range []string{"fix_wu", "fix_print", "fix_search", "fix_audio", "of_outlook_search"} {
		sc := g3Script(t, id)
		for _, vietato := range []string{"Stop-Service -Name", "Start-Service -Name", "Restart-Service -Name"} {
			if strings.Contains(sc, vietato) {
				t.Errorf("%s: usa ancora %q (può restare appeso)", id, vietato)
			}
		}
		if !strings.Contains(sc, "Stop-ServiceLimited") || !strings.Contains(sc, "Start-ServiceQuick") {
			t.Errorf("%s: manca Stop-ServiceLimited/Start-ServiceQuick", id)
		}
	}
	if sc := g3Script(t, "fix_wu"); !strings.Contains(sc, "$fermi.Count") || strings.Count(sc, "WriteLine('FAILED')") < 2 {
		t.Error("fix_wu: deve controllare tutti i servizi e dire FAILED se non riesce")
	}
}

func TestC333PuliziaDiceCosaERimasto(t *testing.T) {
	for _, id := range []string{"temp_user", "temp_win", "gpu_cache", "wu_cache", "cleanmgr", "driver_leftovers", "extra_junk"} {
		sc := g3Script(t, id)
		r, s := strings.Index(sc, "Reset-Rimasti"), strings.Index(sc, "Say-Rimasti")
		if r < 0 || s < r || !strings.Contains(sc, "if ($TassoTotRifiuto -and $f -eq 0) { [Console]::Out.WriteLine('FAILED') }") {
			t.Errorf("%s: manca Reset-Rimasti / Say-Rimasti / FAILED con cartella rifiutata", id)
		}
		if i := strings.Index(sc, "Clear-Folder"); i >= 0 && i < r {
			t.Errorf("%s: Reset-Rimasti dopo Clear-Folder", id)
		}
	}
}

func TestC333CestinoESteam(t *testing.T) {
	i := strings.Index(psPrelude, "function Get-BinItemSize")
	if i < 0 {
		t.Fatal("Get-BinItemSize non trovata")
	}
	corpo := psPrelude[i : i+strings.Index(psPrelude[i:], "\n}\n")]
	if !strings.Contains(corpo, "Get-FolderSizeQuick $p 60") || strings.Contains(corpo, "Get-FolderSize $p") {
		t.Error("Get-BinItemSize: misura veloce con tempo massimo")
	}
	if !strings.Contains(psPrelude, "'HKLM:\\SOFTWARE\\Valve\\Steam'") {
		t.Error("Get-SafeRoot: manca la chiave a 64 bit di Steam")
	}
}

func TestC333UltimaPuliziaNonSeFermata(t *testing.T) {
	b, err := os.ReadFile("runner.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "done == len(sel) && errori == 0 && !cancelReq.Load()") {
		t.Error("runner: l'ultima pulizia si segna anche se l'hai fermata")
	}
}

// C10 (4): nelle riparazioni dell'Ufficio "fatto" solo dopo aver ricontrollato.
func TestC333UfficioRiletto(t *testing.T) {
	for id, serve := range map[string]string{
		"of_meet_mic":       "$fixOk = [TassoAudio]::Fix(1, 2",
		"of_meet_speaker":   "$fixOk = [TassoAudio]::Fix(0, 0",
		"of_meet_cam":       "$ri = Get-PnpDevice -InstanceId $id",
		"of_touchpad":       "$ri = Get-PnpDevice -InstanceId $id",
		"of_outlook_search": "[string]$sv.StartType -eq 'Disabled') { Say 'La ricerca di Windows è spenta del tutto e Windows non mi lascia",
	} {
		if !strings.Contains(g3Script(t, id), serve) {
			t.Errorf("%s: manca il controllo %q", id, serve)
		}
	}
}
