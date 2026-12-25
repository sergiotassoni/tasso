package main

import (
	"encoding/json"
	"strings"
	"testing"

	"tasso/boostpiu"
)

// 3.3.2: lo stato del Boost più potente si salva in boost.json e dice "c'è da rimettere".
func TestBoostPiuStatoSalvato(t *testing.T) {
	s := &boostState{Piu: &boostpiu.Stato{
		Priorita: []boostpiu.Priorita{{Pid: 9, Creato: 1, Exe: "OneDrive.exe", Prima: boostpiu.Normale, Messa: boostpiu.Inferiore}},
		Servizi:  []string{"WSearch"},
	}}
	if !boostPiuDaRimettere(s) {
		t.Fatal("con priorità e servizi da rimettere, boostPiuDaRimettere deve dire sì")
	}
	b, err := json.Marshal(s)
	if err != nil || !strings.Contains(string(b), `"piu":`) {
		t.Fatalf("boost.json senza il campo piu: %s %v", b, err)
	}
	var r boostState
	if json.Unmarshal(b, &r) != nil || boostpiu.Pulisci(r.Piu) == nil {
		t.Fatal("riletto senza lo stato del Boost più potente")
	}
	if boostPiuDaRimettere(&boostState{}) || boostPiuDaRimettere(nil) {
		t.Error("senza stato non c'è niente da rimettere")
	}
	if b, _ := json.Marshal(&boostState{}); strings.Contains(string(b), `"piu"`) {
		t.Error("boost.json vecchio: il campo piu deve mancare (omitempty)")
	}
}

// 3.3.2: le pulizie nuove svuotano solo cache e saltano i programmi aperti.
func TestPulizia332Script(t *testing.T) {
	script := map[string]string{}
	for _, s := range allSteps {
		script[s.ID] = s.Script
	}
	casi := []struct{ id, deve string }{
		{"browser", "Get-BrowserCacheDirs $b"},
		{"browser", "Where-Object { $_.MainWindowHandle -ne 0 }).Count -gt 0) { Say ($b.Label + ' è aperto: lo salto."},
		{"browser", "if (@(Get-MyProcess $b.Proc).Count -eq 0) { foreach ($p in $sw) { $f += Clear-Folder $p 168 } }"},
		{"app_cache", "$AppCaches"},
		{"app_cache", "if (Get-Process -Name $a.Proc -ErrorAction SilentlyContinue) { Say ($a.Label + ' è aperto: lo salto.'); $aperti++; [Console]::Out.WriteLine('APERTO ' + $a.Label); continue }"},
		{"game_cache", `SpotifyAB.SpotifyMusic_zpdnekdrzrea0\LocalCache\Spotify\Data`},
		{"extra_junk", `DiagOutputDir'); Age = 168`},
		{"cleanmgr", `'Logs\MoSetup'`},
	}
	for _, c := range casi {
		if !strings.Contains(script[c.id], c.deve) {
			t.Errorf("%s: manca %q", c.id, c.deve)
		}
	}
	for _, id := range []string{"browser", "app_cache"} {
		low := strings.ToLower(script[id])
		for _, v := range []string{`\cookies`, `'cookies`, `login data`, `\history`, `'history`, `local storage`, `indexeddb`, `logins.json`} {
			if strings.Contains(low, v) {
				t.Errorf("%s: lo script nomina %q", id, v)
			}
		}
	}
	if !strings.Contains(analyzeScript, "Get-BrowserCacheDirs $b") || !strings.Contains(analyzeScript, "foreach ($a in $AppCaches)") {
		t.Error("l'anteprima \"Da liberare\" non usa le stesse liste della pulizia")
	}
}

// Test Boost: 3.3.3 (P24, E7 M1, test aggiornato apposta dal lotto B): 4 giri da 45 s (senza, con,
// senza, con), 15 s scartati dopo l'accensione, 30 s dopo lo spegnimento, 10 s per tornare nel gioco
// (45 s se il Boost era acceso); in tutto circa 4 minuti.
func TestProvaBoostTempi(t *testing.T) {
	if provaSecondi != 45 || provaRiscaldamento != 15 || provaAttesa != 10 || provaCalmaGiro != 30 || provaCalma != 45 {
		t.Errorf("tempi del Test Boost: misura %d s, riscaldamento %d s, attesa %d s", provaSecondi, provaRiscaldamento, provaAttesa)
	}
	if m := provaMinuti(provaAttesa); m != 4 {
		t.Errorf("durata %d minuti: i testi dicono circa 4 minuti", m)
	}
	if !strings.HasPrefix(provaAnnullata, "Test annullato: ") {
		t.Error("la frase del test annullato deve iniziare con \"Test annullato: \"")
	}
}
