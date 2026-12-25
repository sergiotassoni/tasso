package main

import (
	"strings"
	"testing"
)

// Test del lotto E1 (correzioni 3.3.3: script di pulizia e Ufficio).

// P14-PS: i passaggi dell'Ufficio che leggono o scrivono il profilo dell'utente (HKCU, AppData,
// Documenti, Desktop, credenziali, privacy) sono segnati con Profilo. Fuori apposta: of_static_ip
// (usa il profilo solo per la copia di com'era), of_numlock e of_win_key (SoloAdmin: la parte
// importante è in HKLM).
func TestLottoE1PassiProfilo(t *testing.T) {
	voluti := map[string]bool{
		"of_print_default": true, "of_office_lost": true, "of_office_crash": true, "of_office_login": true,
		"of_office_addins": true, "of_outlook_mail": true, "of_outlook_size": true, "of_outlook_pwd": true,
		"of_outlook_attach": true, "of_teams": true, "of_meet_mic": true, "of_meet_cam": true,
		"of_netdrive": true, "of_netpwd": true, "of_proxy": true, "of_blurry": true,
		"of_keyboard": true, "of_usb": true, "of_explorer": true, "of_taskbar": true,
		"of_hung": true, "of_thumbs": true, "of_ext": true, "of_onedrive": true,
		"of_onedrive_space": true, "of_office_gpu": true, "of_office_cache": true, "of_regional": true,
		"of_adobe": true, "of_open_with": true, "of_deleted": true, "of_hidden_files": true,
		"of_shortcuts": true, "of_folders_slow": true, "of_explorer_home": true, "of_disk_full": true,
		"of_zip": true, "of_context_menu": true, "of_outlook_ost": true, "of_outlook_classic": true,
		"of_links": true, "of_mailto": true, "of_notif": true, "of_cam_busy": true,
		"of_sound_comm": true, "of_rdp": true, "of_screen_off": true, "of_snip": true,
		"of_mouse": true, "of_touchpad": true, "of_sticky": true, "of_clipboard_history": true,
		"of_desktop_icons": true, "of_taskbar_hidden": true, "of_onedrive_conflict": true, "of_temp_profile": true,
		"of_new_call": true, "of_new_meeting": true, "of_new_camlog": true, "of_new_lock": true,
	}
	if len(voluti) != 60 {
		t.Fatalf("elenco: %d", len(voluti))
	}
	trovati := map[string]bool{}
	for _, s := range allSteps {
		if s.Profilo {
			trovati[s.ID] = true
			if !voluti[s.ID] {
				t.Errorf("%s: Profilo non previsto", s.ID)
			}
		}
	}
	for id := range voluti {
		if !trovati[id] {
			t.Errorf("%s: manca Profilo", id)
		}
	}
}

func passoE1(t *testing.T, id string) Step {
	t.Helper()
	for _, s := range allSteps {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("passo %s non trovato", id)
	return Step{}
}

// C2A-1: il passaggio apps non aggiorna più tutto (anche gli esclusi).
func TestLottoE1AppsSenzaUpgradeAll(t *testing.T) {
	// 3.3.4: "upgrade --all" ora è scritto solo nel commento che spiega perché non c'è più: conta il
	// codice vero (le righe che non sono commenti), dove non deve esserci nemmeno winget
	s := ""
	for _, r := range strings.Split(passoE1(t, "apps").Script, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(r), "#") {
			s += r + "\n"
		}
	}
	if strings.Contains(s, "upgrade --all") || strings.Contains(s, "winget") || !strings.Contains(s, "[Console]::Out.WriteLine('SKIPPED')") {
		t.Fatal("apps: niente upgrade --all, e SKIPPED")
	}
}

// Controlli sul testo degli script corretti dal lotto E1 (la prova vera è su Windows).
func TestLottoE1Script(t *testing.T) {
	casi := []struct{ id, deve string }{
		{"defender", "AntivirusEnabled"},
		{"defender", "Get-MpThreatDetection"},
		{"recycle", "Remove-SafeMany"},
		{"disk_health", "'^(USB|SD|MMC|7|12|13)$'"},
		{"fix_store", "Get-AppxPackage Microsoft.WindowsStore -ErrorAction SilentlyContinue"},
		{"fix_print", "$fermo = Stop-ServiceLimited"},
		{"wu_cache", "SoftwareDistribution.old"},
		{"downloads", "'.crdownload'"},
		{"of_outlook_search", "SetupCompletedSuccessfully -ErrorAction Stop"},
		{"of_net_slow", "$TassoWUOccupato -eq 'lavora'"},
		{"of_net_slow", "{ Say ('Sei collegato al Wi-Fi in un modo vecchio"},
		{"of_static_ip", "senza gateway"},
		{"of_excel_locked", "TotalProcessorTime"},
		{"of_new_meeting", "e9a42b02-d5df-448d-aa00-03f14749eb61"},
		{"sec_check", "UEFISecureBootEnabled"},
		{"stability", "Disco-Interno"},
	}
	for _, c := range casi {
		var s string
		for _, st := range allSteps {
			if st.ID == c.id {
				s = st.Script
			}
		}
		if s == "" {
			t.Errorf("%s: passo non trovato", c.id)
			continue
		}
		if !strings.Contains(s, c.deve) {
			t.Errorf("%s: manca %q", c.id, c.deve)
		}
	}
	if strings.Contains(modeScripts["silenzioso"], "else { Set-Toasts 1 }") {
		t.Error("silenzioso: le notifiche tornano come erano, non sempre accese (C2B-9)")
	}
	if !strings.Contains(modeBase, "ActiveOverlayDcPowerScheme") || !strings.Contains(modeBase, "$p.OverlayDc") {
		t.Error("P13-PS: modalità a batteria salvata e rimessa")
	}
}
