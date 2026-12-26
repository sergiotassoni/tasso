package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"tasso/ottimizza"
)

func TestV335LayersSenzaTasso(t *testing.T) {
	for _, c := range []struct {
		ora   string
		avevi bool
		prima string
		vuoi  string
	}{
		{"~ DISABLEDXMAXIMIZEDWINDOWEDMODE", false, "", ""},
		{"~ DISABLEDXMAXIMIZEDWINDOWEDMODE RUNASADMIN", false, "", "~ RUNASADMIN"},
		{"~ RUNASADMIN DISABLEDXMAXIMIZEDWINDOWEDMODE", true, "~ RUNASADMIN", "~ RUNASADMIN"},
		{"~ HIGHDPIAWARE DISABLEDXMAXIMIZEDWINDOWEDMODE", true, "~ RUNASADMIN", "~ HIGHDPIAWARE"},
		{"~ DISABLEDXMAXIMIZEDWINDOWEDMODE", true, "~ DISABLEDXMAXIMIZEDWINDOWEDMODE", "~ DISABLEDXMAXIMIZEDWINDOWEDMODE"},
		{"~ RUNASADMIN", false, "", "~ RUNASADMIN"},
	} {
		if g := layersSenzaTasso(c.ora, c.avevi, c.prima); g != c.vuoi {
			t.Errorf("%+v: %q", c, g)
		}
	}
}

func TestV335AlimentazioneSospesa(t *testing.T) {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, chiaveAlimSospesa, registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	g := "961cc777-2547-4f9d-8174-7d86181b8a7a"
	defer k.DeleteValue("AlimentazioneDaRimettereAC")
	k.SetStringValue("AlimentazioneDaRimettereAC", g)
	ora := g
	vista := func(string) string { return ora }
	defer k.DeleteValue("AlimentazioneVistaAC")
	var messi []string
	metti := func(ok bool) func(string) bool { return func(x string) bool { messi = append(messi, x); return ok } }
	c := func(bat, ok bool, n int, resta bool) {
		t.Helper()
		alimentazioneSospesa(func() bool { return bat }, vista, metti(ok))
		_, r := regString(registry.CURRENT_USER, chiaveAlimSospesa, "AlimentazioneDaRimettereAC")
		if len(messi) != n || r != resta {
			t.Fatalf("messi %v, resta %v", messi, r)
		}
	}
	c(true, true, 0, true)   // a batteria: aspetta
	c(false, false, 1, true) // non riuscito: si riprova
	c(false, true, 2, false)
	c(false, true, 2, false)
	k.SetStringValue("AlimentazioneDaRimettereAC", "x & calc")
	c(false, true, 2, false) // valore strano: mai passato a powercfg
	k.SetStringValue("AlimentazioneDaRimettereAC", g)
	k.SetStringValue("AlimentazioneVistaAC", strings.ToUpper(g))
	c(false, true, 3, false) // ancora com'era quando l'ho segnata
	k.SetStringValue("AlimentazioneDaRimettereAC", g)
	k.SetStringValue("AlimentazioneVistaAC", g)
	ora = "ded574b5-45a0-4f42-8737-46345c09c238"
	c(false, true, 3, false) // cambiata da te nel frattempo: resta la tua
}

// tieniChiuso apre il file senza condivisione, come un antivirus.
func tieniChiuso(t *testing.T, p string) func() {
	t.Helper()
	u, _ := windows.UTF16PtrFromString(p)
	h, err := windows.CreateFile(u, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	return func() { windows.CloseHandle(h) }
}

func TestV335BoostOccupato(t *testing.T) {
	appPrima, sPrima := appDir, bState
	appDir = t.TempDir()
	bState = nil
	defer func() {
		appDir, bState = appPrima, sPrima
		boostSolaLettura.Store(false)
		boostOccupato.Store(false)
	}()
	p := boostFile()
	os.WriteFile(p, []byte(`{"on":true,"prevMode":"silenzioso"}`), 0o644)
	os.WriteFile(p+".bak", []byte(`{"on":false}`), 0o644)
	libera := tieniChiuso(t, p)
	s := loadBoost()
	if s.On || !boostSolaLettura.Load() || saveBoost() {
		t.Fatalf("occupato: %+v sola lettura %v", s, boostSolaLettura.Load())
	}
	libera()
	boostRiletto = boostRiletto.Add(-10e9)
	if s = loadBoost(); !s.On || s.PrevMode != "silenzioso" || boostSolaLettura.Load() {
		t.Fatalf("dopo: %+v", s)
	}
	if !saveBoost() {
		t.Fatal("adesso deve salvare")
	}
}

func TestV335OttimizzaOccupato(t *testing.T) {
	appPrima := appDir
	appDir = t.TempDir()
	defer func() { appDir = appPrima; ottNonLetto.Store(false); ottRovinato.Store(false) }()
	p, protetto := fileStatoOtt()
	if protetto && windows.NewLazySystemDLL("ntdll.dll").NewProc("wine_get_version").Find() != nil {
		t.Skip("cartella protetta: non la tocco nel test")
	}
	os.MkdirAll(filepath.Dir(p), 0o755)
	if _, err := os.Stat(p); err == nil {
		t.Skip("c'è già un file vero")
	}
	defer os.Remove(p)
	defer os.Remove(p + ".prima")
	st := caricaOtt()
	if err := salvaOtt(st); err != nil {
		t.Fatal(err)
	}
	prima, _ := os.ReadFile(p)
	libera := tieniChiuso(t, p)
	_ = caricaOtt()
	if err := salvaOtt(&ottimizza.Stato{Versione: ottimizza.VersioneStato}); err != errOttNonLetto {
		t.Fatalf("salvato sopra un file non letto: %v", err)
	}
	libera()
	if dopo, _ := os.ReadFile(p); string(dopo) != string(prima) {
		t.Fatal("file cambiato")
	}
	st = caricaOtt()
	if err := salvaOtt(st); err != nil {
		t.Fatal(err)
	}
}

func TestV335ProfiloTiene(t *testing.T) {
	appPrima := appDir
	appDir = t.TempDir()
	setMu.Lock()
	vecchie := settings
	settings.GameProfile = &gameProfile{On: true, Mode: "fps", Cmds: []string{"gamedvr"}, PrevMode: "gaming"}
	settings.Paused, settings.Profile = false, ""
	setMu.Unlock()
	defer func() { setMu.Lock(); settings = vecchie; setMu.Unlock(); appDir = appPrima }()
	if !profiloTiene("gamedvr") || profiloTiene("mouse") {
		t.Fatal("tiene solo le sue scelte")
	}
	if m := profiloTieneModo("silenzioso"); m != "fps" {
		t.Fatal(m)
	}
	p := profileCopy()
	if p.PrevMode != "silenzioso" || len(p.Added) != 1 {
		t.Fatalf("%+v", p)
	}
	updateSettings(func(s *Settings) { s.Profile = "ufficio" })
	if profiloTiene("gamedvr") || profiloTieneModo("normale") != "normale" {
		t.Fatal("in Ufficio il profilo non vale")
	}
}

// 117: le schede integrate AMD senza "Graphics" non sono la scheda dedicata.
func TestV335SchedeIntegrate(t *testing.T) {
	var ps string
	for _, s := range g3TuttiIPassi() {
		if strings.Contains(s.Script, "$integrated = @(") {
			ps = s.Script
		}
	}
	m := regexp.MustCompile(`\$integrated = @\(\$v \| Where-Object \{ \$_\.Name -match '([^']+)'`).FindStringSubmatch(ps)
	if m == nil {
		t.Fatal("non trovo la riga")
	}
	re := regexp.MustCompile("(?i)" + m[1])
	for n, v := range map[string]bool{"AMD Radeon 780M Graphics": true, "AMD Radeon(TM) 610M": true, "AMD Radeon 890M": true, "AMD Radeon(TM) Vega 8 Graphics": true,
		"AMD Radeon(TM) RX Vega 11 Graphics": true, "Intel(R) UHD Graphics 770": true, "AMD Radeon RX 6600M": false, "AMD Radeon RX 7800 XT": false, "AMD Radeon RX Vega 64": false, "NVIDIA GeForce RTX 4060": false} {
		if re.MatchString(n) != v {
			t.Errorf("%s: %v", n, !v)
		}
	}
}
