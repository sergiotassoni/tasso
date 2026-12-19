package main

import (
	"strings"
	"testing"
)

// ricontrollo4-03 e ricontrollo4-11: con l'account normale i passi che senza permessi non possono
// fare niente non partono (niente "Fatto" falso, niente file .reg) e risultano "saltati".
func TestPassiSoloAdmin(t *testing.T) {
	voluti := map[string]bool{"of_outlook_search": true, "of_fast_startup": true, "of_longpath": true, "of_numlock": true,
		"of_win_key": true, "of_static_ip": true, "of_vpn": true, "of_time": true,
		// C2B-5 (lotto E1): senza permessi non possono fermare servizi né toccare le loro cartelle
		"fix_print": true, "fix_wu": true}
	trovati := map[string]bool{}
	for _, s := range allSteps {
		if s.SoloAdmin {
			trovati[s.ID] = true
			if !voluti[s.ID] {
				t.Errorf("%s: SoloAdmin non previsto", s.ID)
			}
		}
	}
	for id := range voluti {
		if !trovati[id] {
			t.Errorf("%s: manca SoloAdmin", id)
		}
	}

	var msg []string
	r, saltato := saltaSenzaAdmin(Step{ID: "x", SoloAdmin: true}, func(m string) { msg = append(msg, m) })
	if !saltato || !r.Skipped || r.Failed || r.Err != nil {
		t.Fatalf("passo SoloAdmin senza permessi: %+v saltato=%v, voglio solo Skipped", r, saltato)
	}
	if len(msg) != 1 || msg[0] != errServeAmministratore.Error() || !strings.Contains(msg[0], "(IT)") {
		t.Fatalf("frase dei permessi: %q", msg)
	}
	if _, saltato := saltaSenzaAdmin(Step{ID: "y"}, nil); saltato {
		t.Fatal("un passo normale non si salta")
	}
}

// Le frasi "riacceso/riavviato/ripartito" dopo un comando che vuole i permessi devono essere
// dentro if ($TassoAdmin) o dopo una rilettura: controllo i punti corretti nel giro 7.
func TestFrasiFatteSoloConPermessi(t *testing.T) {
	script := map[string]string{}
	for _, s := range allSteps {
		script[s.ID] = s.Script
	}
	casi := []struct{ id, deve string }{
		{"of_meet_cam", "la può riaccendere solo un amministratore"},
		{"of_meet_mic", "L''audio di Windows lo può riavviare solo un amministratore"},
		{"of_meet_speaker", "L''audio di Windows lo può riavviare solo un amministratore"},
		{"of_wifi_conn", "(Get-NetAdapter -Name $a.Name -ErrorAction SilentlyContinue).Status -ne 'Disabled'"},
		{"of_ethernet", "(Get-NetAdapter -Name $a.Name -ErrorAction SilentlyContinue).Status -ne 'Disabled'"},
		{"of_usb", "(Get-Disk -Number $d.Number -ErrorAction SilentlyContinue).IsOffline -eq $false"},
		{"of_vpn", "(Get-Service -Name $sv.Name -ErrorAction SilentlyContinue).Status -eq 'Running'"},
		{"of_touchpad", "lo può riaccendere solo un amministratore"},
		{"of_scan", "Il servizio degli scanner lo può riavviare solo un amministratore"},
		{"of_clipboard", "-ErrorAction Stop; $n++"},
		{"of_zip", "if (Set-RegValue 'HKLM"},
		{"of_mailto", "if (Set-RegValue 'HKLM"},
		{"of_fonts", "[Console]::Out.WriteLine('SKIPPED')"},
		{"of_print_find", "$still = @(Get-NetFirewallRule"},
		// sorpresa-15: le riparazioni audio dei Giochi senza permessi non dicono "Riavvio" né "Fatto".
		{"fix_game_pads", "if (-not $TassoAdmin) { Say ('Windows segnala un problema con '"},
		{"fix_game_pads", "} else { Say 'L''audio di Windows lo può riavviare solo un amministratore"},
		{"fix_game_pads", "elseif ($TassoAdmin) { Say 'Fatto."},
		{"fix_game_crackle", "} else { Say 'L''audio di Windows lo può riavviare solo un amministratore"},
		{"fix_game_pads", "$TassoAdmin = $false"},
		{"fix_audio", "$TassoAdmin = $false"},
		{"fix_audio", "} else { Say 'L''audio di Windows lo può riavviare solo un amministratore"},
	}
	for _, c := range casi {
		s, ok := script[c.id]
		if !ok {
			t.Errorf("%s: passo non trovato", c.id)
			continue
		}
		if !strings.Contains(s, c.deve) {
			t.Errorf("%s: manca %q", c.id, c.deve)
		}
	}
	// Restart-BadDevices (in ofHelpers) senza permessi non dice "Riavvio"
	if !strings.Contains(ofHelpers, "if (-not $TassoAdmin) { Say ('Windows segnala un problema con '") {
		t.Error("Restart-BadDevices: manca il controllo dei permessi")
	}
	// Set-RegValue rilegge il valore
	if !strings.Contains(ofHelpers2, "$now = Get-RegValue $key $name") {
		t.Error("Set-RegValue: manca la rilettura")
	}
}
