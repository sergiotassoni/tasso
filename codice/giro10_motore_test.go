package main

import (
	"strings"
	"testing"
)

// Giro 10 (controllori a sorpresa 14-20): i punti corretti negli script e nell'attività settimanale.
func TestGiro10Motore(t *testing.T) {
	script := map[string]string{}
	for _, s := range allSteps {
		script[s.ID] = s.Script
	}
	casi := []struct{ id, deve string }{
		// sorpresa-16: Wi-Fi con pagina di accesso, fix_net senza permessi, proxy morto
		{"fix_net", "if (Test-Portale) { Say 'Questo Wi-Fi chiede di accedere"},
		{"fix_net", "if (-not $TassoAdmin) { Say 'Internet non va. Rinnovare"},
		{"of_wifi_conn", "if (Test-Portale) { Say 'Questo Wi-Fi chiede di accedere"},
		{"of_proxy", "if ($proxyMorto) { if (Test-Internet) { Say 'Il PC raggiunge internet senza proxy"},
		// sorpresa-18: criterio dell'ufficio, copia dei soli 3 valori, ora senza copia
		{"of_win_key", "if (Test-PcGestito) { Say 'Il blocco del tasto Windows"},
		{"of_blurry", "Save-Undo 'HKCU\\Control Panel\\Desktop' @('EnablePerProcessSystemDPI', 'FontSmoothing', 'FontSmoothingType')"},
		{"of_time", "if (-not $bk) { Say 'Non sono riuscito a fare la copia di sicurezza, quindi non cambio il server"},
		{"of_time", "$dom = (Test-PcGestito)"},
		// sorpresa-19: SFC che non ha controllato, pausa di Windows Update scelta dall'utente
		{"repair", "elseif (-not $sfcSlow -and $done) { Say 'File di sistema: nessun problema trovato.' }"},
		{"winupdate", "'PauseUpdatesExpiryTime','PauseQualityUpdatesEndTime'"},
		// sorpresa-55: con la pausa il passo si salta davvero (frase e SKIPPED)
		{"winupdate", "if ($wuEx -and $wuEx -ne $wuRiun)"},
		{"winupdate", "Gli aggiornamenti di Windows sono in pausa (l''hai scelto tu"},
		{"winupdate", "[Console]::Out.WriteLine('SKIPPED'); return"},
		// sorpresa-14: cache della scheda video in LocalLow
		{"gpu_cache", "$GpuCaches"},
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
	for _, p := range []string{`'AppData\LocalLow\NVIDIA\PerDriverVersion\DXCache')`, `'AppData\LocalLow\Intel\ShaderCache')`} {
		if !strings.Contains(psPrelude, p) {
			t.Errorf("$GpuCaches: manca %s", p)
		}
	}
	// Test-Internet: niente rimandi seguiti, vale solo la pagina vera
	if !strings.Contains(ofHelpers, "$r.AllowAutoRedirect = $false") || !strings.Contains(ofHelpers, "'Microsoft Connect Test'") {
		t.Error("Test-Internet/Test-Portale: manca il controllo della pagina vera")
	}
	// sorpresa-17: criterio "Non spostare i file eliminati nel Cestino"
	if !strings.Contains(recycleScript, "-Name NoRecycleFiles") || !strings.Contains(recycleScript, "if ($lim -eq 0) { $nobin++") {
		t.Error("recycleScript: manca NoRecycleFiles o la frase del Cestino che non c'è")
	}
	// sorpresa-20: la pulizia programmata non salta con un Tasso rimasto aperto
	if !strings.Contains(weeklyTaskScript, "-MultipleInstances Parallel") {
		t.Error("attività settimanale: serve -MultipleInstances Parallel")
	}
	if !weeklyParallela("<Settings><MultipleInstancesPolicy>Parallel</MultipleInstancesPolicy></Settings>") ||
		weeklyParallela("<Settings><MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy></Settings>") || weeklyParallela("") {
		t.Error("weeklyParallela sbagliata")
	}
}
