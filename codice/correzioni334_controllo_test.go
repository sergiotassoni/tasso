package main

import (
	"strings"
	"testing"
)

// 3.3.4 (controllo finale): Run-WingetVivo guarda il limite di tempo a ogni giro, anche mentre winget
// scrive. Prima lo guardava solo nei giri senza niente da leggere: con la rotellina dell'installazione
// (che arriva di continuo) un installatore fermo non veniva mai chiuso dallo script.
func TestC334WingetVivoLimiteAncheMentreScrive(t *testing.T) {
	i := strings.Index(updatesApplyScript, "function Run-WingetVivo")
	if i < 0 {
		t.Fatal("manca Run-WingetVivo")
	}
	f := updatesApplyScript[i:]
	if j := strings.Index(f, "\nfunction "); j > 0 {
		f = f[:j]
	}
	limite := strings.Index(f, "if ((Get-Date) -gt $fine -and -not $p.HasExited) { Stop-Tree $p.Id; $script:TassoLento = $true; $script:RunHiddenOut = $sb.ToString(); return -2 }")
	uscito := strings.Index(f, "if ($p.HasExited) { if (-not $uscito) { $uscito = Get-Date }")
	if limite < 0 || uscito < limite || strings.Contains(f, "{ continue }\n      if ($p.HasExited)") {
		t.Error("limite di tempo e uscita di winget vanno guardati a ogni giro, anche mentre arriva testo")
	}
}

// 3.3.4 (controllo finale): "C:\Windows.\x\HWiNFO64.exe" per Windows è dentro C:\Windows: la voce si scarta.
func TestC334IniComEraPuntoInFondo(t *testing.T) {
	prima := map[string]string{}
	for k := range iniComEraChiavi() {
		prima[k] = "0"
	}
	sempre := func(string) bool { return true }
	if _, motivo := iniComEraVoceValida(`d:\strumenti\hwinfo\hwinfo64.exe`, prima, sempre); motivo != "" {
		t.Fatalf("una voce vera non deve essere scartata: %s", motivo)
	}
	for _, exe := range []string{`c:\windows.\temp\hwinfo64.exe`, `c:\windows \temp\hwinfo64.exe`, `d:\strumenti\hwinfo.\hwinfo64.exe`, `d:\strumenti\hwinfo\hwinfo64.exe.`} {
		if _, motivo := iniComEraVoceValida(exe, prima, sempre); motivo == "" {
			t.Errorf("%q deve essere scartata", exe)
		}
	}
}
