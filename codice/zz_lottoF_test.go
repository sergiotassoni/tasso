package main

// Test del lotto F (giochi) della 3.3.3. Il pacchetto principale è solo per Windows: questi test si
// compilano con GOOS=windows; le stesse regole (funzioni pure) sono provate anche su Linux con una
// copia (vedi correzioni/F.md).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// C1A-1: "Sistemalo" guarda solo lo schermo del gioco (o il principale), mai tutti.
func TestLottoF_HzSoloSchermoDelGioco(t *testing.T) {
	scr := []screenInfo{
		{Dev: "A", Hz: 144, MaxHz: 144, Primary: true},
		{Dev: "B", Hz: 60, MaxHz: 120},
		{Dev: "C", Hz: 60, MaxHz: 60},
	}
	if got := hzSchermiDaGuardare(scr, nil); len(got) != 1 || got[0].Dev != "A" {
		t.Fatalf("senza misura: solo il principale, avuto %+v", got)
	}
	// il gioco girava a 60 Hz: due schermi a 60, nessuno principale -> il primo
	if got := hzSchermiDaGuardare(scr, &fpsResult{Hz: 60}); len(got) != 1 || got[0].Dev != "B" {
		t.Fatalf("misura a 60 Hz: un solo schermo, avuto %+v", got)
	}
	for _, f := range fpsFindings(pcFacts{}, scr, nil, false, false, time.Now()) {
		if f.ID == "hz" {
			t.Fatalf("lo schermo principale va già al massimo: niente consiglio hz, avuto %q", f.Title)
		}
	}
	src, _ := os.ReadFile("fpscheck.go")
	if strings.Contains(string(src), `case f.Action == "hz" && interactive`) {
		t.Fatal("il Boost non deve più cambiare da solo la frequenza dello schermo")
	}
}

// C1B-3 + C1A-10: limite FPS dallo schermo più veloce, 3 sotto gli Hz; mai Fast Sync / Enhanced Sync.
func TestLottoF_LimiteFPS(t *testing.T) {
	if hzPerLimite(60, 144) != 144 || hzPerLimite(165, 144) != 165 {
		t.Fatal("hzPerLimite deve prendere il più alto")
	}
	if limiteFPS(144) != 141 || limiteFPS(60) != 60 {
		t.Fatal("limiteFPS: 3 sotto gli Hz oltre 60")
	}
	for _, p := range []string{"grafico", "prestazionale"} {
		r := recommend(p, 2, 144, "nvidia")
		if r.Opts.FPSCap != 141 {
			t.Fatalf("%s: FPSCap %d, voluto 141", p, r.Opts.FPSCap)
		}
		for _, d := range append(recommend(p, 2, 144, "amd").Driver, r.Driver...) {
			if strings.Contains(d[0]+d[1], "Fast Sync") || strings.Contains(d[0]+d[1], "Enhanced Sync") {
				t.Fatalf("%s: consiglio vecchio %v", p, d)
			}
		}
	}
	if recommend("competitivo", 2, 144, "nvidia").Opts.FPSCap != 0 {
		t.Fatal("competitivo: nessun limite")
	}
}

// C1A-11: la risoluzione dinamica non si tocca.
func TestLottoF_NienteRisoluzioneDinamica(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "GameUserSettings.ini")
	orig := "[/Script/Engine.GameUserSettings]\r\nbUseDynamicResolution=True\r\nbUseVSync=True\r\n"
	if err := os.WriteFile(p, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeUnrealIni(p, tuneOpts{Quality: 2, FPSCap: 141}); err != nil {
		t.Skip("writeUnrealIni non scrive fuori dal profilo: ", err)
	}
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), "bUseDynamicResolution=True") {
		t.Fatalf("bUseDynamicResolution cambiata:\n%s", b)
	}
}

// G3-5: tipo di gioco con la parola intera.
func TestLottoF_TipoGiocoParolaIntera(t *testing.T) {
	no := []string{"trust no one", "rusty's retirement", "doomsday paradise", "anecdota"}
	for _, n := range no {
		if k, why := gameKind(gameEntry{Name: n}); why == "Tasso conosce questo gioco" {
			t.Errorf("%q non è un gioco conosciuto (avuto %s)", n, k)
		}
	}
	si := map[string]string{"Counter-Strike 2": "competitivo", "The Sims™ 4": "prestazionale", "Baldur's Gate 3": "grafico", "DOOM Eternal": "grafico", "Forza Horizon 5": "grafico", "Rust": "competitivo", "Dota 2": "competitivo"}
	for n, want := range si {
		if k, _ := gameKind(gameEntry{Name: n}); k != want {
			t.Errorf("%q: tipo %q, voluto %q", n, k, want)
		}
	}
}

// G3-1: i giochi con "crash", "patch", "server" nel nome entrano in libreria; gli installatori no.
func TestLottoF_BestExe(t *testing.T) {
	scrivi := func(dir, nome string, n int) {
		_ = os.MkdirAll(dir, 0o755)
		_ = os.WriteFile(filepath.Join(dir, nome), make([]byte, n), 0o644)
	}
	d := t.TempDir()
	for _, c := range []struct{ cartella, exe string }{{"Crash Bandicoot 4", "CrashBandicoot4.exe"}, {"Dispatch", "Dispatch.exe"}, {"Observer", "Observer.exe"}} {
		scrivi(filepath.Join(d, c.cartella), c.exe, 100)
		scrivi(filepath.Join(d, c.cartella), "unins000.exe", 1000)
		if got := filepath.Base(gameDirExe(filepath.Join(d, c.cartella))); got != c.exe {
			t.Errorf("%s: avuto %q", c.cartella, got)
		}
	}
	solo := filepath.Join(d, "Solo")
	scrivi(solo, "setup.exe", 100)
	if got := gameDirExe(solo); got != "" {
		t.Errorf("solo setup.exe: avuto %q", got)
	}
	// programma d'appoggio nella cartella, gioco vero in Binaries\Win64: vince il gioco
	ue := filepath.Join(d, "Unreal")
	scrivi(ue, "Config.exe", 100)
	scrivi(filepath.Join(ue, "Game", "Binaries", "Win64"), "Unreal-Win64-Shipping.exe", 100)
	if got := filepath.Base(gameDirExe(ue)); got != "Unreal-Win64-Shipping.exe" {
		t.Errorf("Unreal: avuto %q", got)
	}
}

// P25 + P26: giochi nascosti non contano; Roblox solo con il nome del gioco; HoYoPlay riconosciuto.
func TestLottoF_IsGamePath(t *testing.T) {
	dirs := []string{`!c:\steam\steamapps\common\blender\`, `c:\giochi\mio\`}
	exes := map[string]bool{`c:\x\krita.exe`: false, `c:\y\gioco.exe`: true}
	casi := []struct {
		path, exe string
		want      bool
	}{
		{`c:\steam\steamapps\common\blender\blender.exe`, "blender.exe", false},
		{`c:\steam\steamapps\common\altro\altro.exe`, "altro.exe", true},
		{`c:\x\krita.exe`, "krita.exe", false},
		{`c:\y\gioco.exe`, "gioco.exe", true},
		{`c:\giochi\mio\mio.exe`, "mio.exe", true},
		{`c:\users\a\appdata\local\roblox\versions\version-1\robloxplayerbeta.exe`, "robloxplayerbeta.exe", true},
		{`c:\users\a\appdata\local\roblox\versions\version-1\robloxstudiobeta.exe`, "robloxstudiobeta.exe", false},
		{`c:\program files\hoyoplay\games\genshin impact game\genshinimpact.exe`, "genshinimpact.exe", true},
	}
	for _, c := range casi {
		if got := isGamePath(c.path, c.exe, dirs, exes); got != c.want {
			t.Errorf("%s: %v, voluto %v", c.path, got, c.want)
		}
	}
}

// P81: niente doppioni "Trovato sul PC" di un gioco di un negozio.
func TestLottoF_DoppioniTrovati(t *testing.T) {
	l := togliDoppioniTrovati([]gameEntry{
		{ID: "xbox:1", Name: "Schedule I", Store: "Xbox"},
		{ID: "dir:1", Name: "Schedule I", Store: "Altro"},
		{ID: "dir:2", Name: "Un altro", Store: "Altro"},
		{ID: "man:1", Name: "Schedule I", Store: "Mano"},
	})
	if len(l) != 3 {
		t.Fatalf("voluti 3 giochi, avuti %+v", l)
	}
	for _, g := range l {
		if g.ID == "dir:1" {
			t.Fatal("il doppione Altro doveva sparire")
		}
	}
}

// P27-F: un programma in chiamata non si spunta né si chiude.
func TestLottoF_InChiamata(t *testing.T) {
	ch := map[string]bool{"msteams": true, "zoom": true}
	if !inChiamata("ms-teams.exe", ch) || !inChiamata("Zoom.exe", ch) || inChiamata("onedrive.exe", ch) {
		t.Fatal("inChiamata sbagliata")
	}
	for _, e := range []string{"steelseriesgg.exe", "wavelink.exe", "voicemod.exe", "ds4windows.exe", "losslessscaling.exe", "hwinfo64.exe", "armourycrate.exe"} {
		if !neverClose[e] {
			t.Errorf("%s deve essere in neverClose (P28)", e)
		}
	}
}

// C1A-15: stessa frase del caldo del processore nel Controllo FPS e in "Il PC si scalda troppo".
func TestLottoF_CaldoCPUUnaRegola(t *testing.T) {
	var heat string
	for _, s := range gameFixSteps4 {
		if s.ID == "fix_game_heat" {
			heat = s.Script
		}
	}
	if heat == "" {
		t.Skip("passaggio fix_game_heat non trovato")
	}
	for _, f := range []string{fraseCpuCaldo, fraseCpuLimite} {
		if !strings.Contains(heat, strings.ReplaceAll(f, "'", "''")) {
			t.Errorf("frase non uguale nello script: %q", f)
		}
	}
	if !strings.Contains(heat, "-ge 98") || !strings.Contains(heat, "-ge 95") || cpuLimiteC != 98 || cpuCaldoC != 95 {
		t.Error("soglie diverse tra Go e script")
	}
}

// P46: niente percentuali promesse nel Controllo FPS.
func TestLottoF_NienteNumeriPromessi(t *testing.T) {
	src, _ := os.ReadFile("fpscheck.go")
	for _, l := range strings.Split(string(src), "\n") {
		if strings.Contains(l, "Gain:") && (strings.Contains(l, "%") || strings.Contains(l, "doppio")) {
			t.Errorf("numero promesso: %s", strings.TrimSpace(l))
		}
	}
}

// G1-N1: l'autoclick usa la regola della clip (gioco davanti con anti-cheat), non Vanguard nel vassoio.
func TestLottoF_AutoclickVanguard(t *testing.T) {
	if antiCheatPartitaDa("minecraft.exe", map[string]bool{"vgc.exe": true, "vgtray.exe": true, "faceit.exe": true}) {
		t.Fatal("Vanguard nel vassoio non deve bloccare l'autoclick in Minecraft")
	}
	if !antiCheatPartitaDa("League of Legends.exe", nil) {
		t.Fatal("dentro League l'autoclick resta bloccato")
	}
}

// G3-13: titoli nella lingua di Tasso.
func TestLottoF_LinguaNegozi(t *testing.T) {
	if steamLingua("en") != "english" || steamLingua("xx") != "italian" || gogLocale("de") != "de-DE" || gogLocale("") != "it-IT" {
		t.Fatal("lingua dei negozi sbagliata")
	}
}
