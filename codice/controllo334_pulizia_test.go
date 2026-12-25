//go:build windows

package main

// 3.3.4, lotto pulizia: esiti detti com'è, niente promesse che la pulizia non mantiene, proposta di
// rifare quello che Windows ha fatto saltare.

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestV334StatoPasso(t *testing.T) {
	e := errors.New("x")
	casi := []struct {
		nome      string
		r         psResult
		annullato bool
		voglio    string
	}{
		{"fatto", psResult{Freed: 5}, false, "ok"},
		{"errore dopo aver liberato qualcosa", psResult{Freed: 5, Err: e}, false, "parte"},
		{"errore senza niente", psResult{Err: e}, false, "errore"},
		{"non riuscito", psResult{Failed: true, Freed: 5}, false, "errore"},
		{"saltato", psResult{Skipped: true}, false, "saltato"},
		{"troppo lento, niente", psResult{TooSlow: true}, false, "saltato"},
		{"troppo lento, qualcosa sì", psResult{TooSlow: true, Freed: 9}, false, "parte"},
		{"troppo lento, un aggiornamento installato", psResult{TooSlow: true, WUInst: 1}, false, "parte"},
		{"fermato da te", psResult{Err: e}, true, "saltato"},
		{"deframmentazione che finisce Windows", psResult{InParte: true}, false, "parte"},
	}
	for _, c := range casi {
		if g := statoPasso(c.r, c.annullato); g != c.voglio {
			t.Errorf("%s: %q, volevo %q", c.nome, g, c.voglio)
		}
	}
	if !statoProblema("dism_cleanup", "saltato", psResult{Skipped: true}, "") || statoProblema("dism_cleanup", "saltato", psResult{Skipped: true}, "riavvio") {
		t.Error("componenti: apposta solo se Windows sta aggiornando")
	}
	if statoProblema("app_cache", "saltato", psResult{Skipped: true, Aperti: []string{"Discord"}}, "") {
		t.Error("app aperte saltate: non è un errore")
	}
	if !statoProblema("dns", "saltato", psResult{Skipped: true}, "") || statoProblema("optimize", "parte", psResult{InParte: true}, "") {
		t.Error("dns saltato è un problema, la deframmentazione in parte no")
	}
	if n, p := contaStati([]string{"ok", "parte", "saltato", "errore", ""}); n != 3 || p != 1 {
		t.Errorf("contaStati: %d %d", n, p)
	}
}

func TestV334DaRifare(t *testing.T) {
	d := unisciDaRifare(nil, map[string]bool{"dism_cleanup": true, "wu_cache": true, "fix_net": true}, 1000)
	if d == nil || !reflect.DeepEqual(d.Passi, []string{"wu_cache", "dism_cleanup"}) || d.Quando != 1000 {
		t.Fatalf("lasciati: %+v", d)
	}
	// una Normale (senza quei passaggi) non cancella la proposta
	if x := unisciDaRifare(d, map[string]bool{}, 2000); !reflect.DeepEqual(x, d) {
		t.Errorf("pulizia senza quei passaggi: %+v", x)
	}
	// rifatta la cache: resta solo l'altro, con la data di prima
	if x := unisciDaRifare(d, map[string]bool{"wu_cache": false}, 2000); x == nil || !reflect.DeepEqual(x.Passi, []string{"dism_cleanup"}) || x.Quando != 1000 {
		t.Errorf("rifatta la cache: %+v", x)
	}
	if x := unisciDaRifare(d, map[string]bool{"wu_cache": false, "dism_cleanup": false}, 2000); x != nil {
		t.Errorf("rifatti tutti: %+v", x)
	}
	if v := daRifareValidi(d, 1000+13*24*3600); len(v) != 2 {
		t.Errorf("dopo 13 giorni: %v", v)
	}
	if v := daRifareValidi(d, 1000+15*24*3600); v != nil {
		t.Errorf("dopo 15 giorni: %v", v)
	}
	// un nome messo a mano in settings.json non si propone
	if v := daRifareValidi(&daRifareWU{Passi: []string{"wipe_free", "recycle_all"}, Quando: 1000}, 1001); v != nil {
		t.Errorf("nomi estranei: %v", v)
	}
	// parte solo col sì: chi legge la proposta non avvia mai niente
	b, err := os.ReadFile("da_rifare.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "startSteps(") || strings.Contains(string(b), "startLevel(") {
		t.Error("da_rifare.go non deve far partire passaggi")
	}
}

func TestV334ScriptPulizia(t *testing.T) {
	casi := map[string][]string{
		"dns":            {"salto, non è importante.'; [Console]::Out.WriteLine('SKIPPED')"},
		"disk_health":    {"controllo non fatto, riprova più tardi.'; [Console]::Out.WriteLine('SKIPPED')"},
		"optimize":       {"-InParte", "WriteLine('PARTE')"},
		"downloads_undo": {"if ($nonMossi -eq 0) { [void](Rename-Safe"},
		"recycle":        {"if ($n -eq 1)", "if ($kept -eq 1)"},
		"browser":        {"WriteLine('APERTO ' + $b.Label)", "if ($aperti -gt 0 -and $puliti -eq 0)"},
		"app_cache":      {"if ($aperti -gt 0 -and $puliti -eq 0)"},
		"game_cache":     {"WriteLine('APERTO '", "if ($aperti -gt 0 -and $puliti -eq 0)"},
	}
	for id, voglio := range casi {
		s := g3Script(t, id)
		for _, w := range voglio {
			if !strings.Contains(s, w) {
				t.Errorf("%s: manca %q", id, w)
			}
		}
	}
	for _, w := range []string{"$TassoNomiSempre = @('ebwebview'", "$TassoNomiSempre -contains $s.Name", "Get-SizePulibile $p 0 -InUso:$sotto", `'System32\catroot2.old'`} {
		if !strings.Contains(analyzeScript, w) {
			t.Errorf("analisi: manca %q", w)
		}
	}
	b, err := os.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"rbN === 1 ? _t('Il Cestino ha 1 elemento", "onDaRifare(p){", "p.nonCompleti"} {
		if !strings.Contains(string(b), w) {
			t.Errorf("pagina: manca %q", w)
		}
	}
}

// Una cartella vecchia con dentro un file nuovo resta, ma non è "in uso"; un file tenuto aperto sì.
func TestV334RecenteNonInUso(t *testing.T) {
	base := t.TempDir()
	vecchia := func(p string) {
		t.Helper()
		u, _ := windows.UTF16PtrFromString(p)
		h, err := windows.CreateFile(u, windows.FILE_WRITE_ATTRIBUTES, 7, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer windows.CloseHandle(h)
		ft := windows.NsecToFiletime(time.Now().Add(-240 * time.Hour).UnixNano())
		if err := windows.SetFileTime(h, &ft, &ft, &ft); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(base, "vecchia", "dentro")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"nuovo.tmp", "vecchio.tmp"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("12345"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	vecchia(filepath.Join(dir, "vecchio.tmp"))
	vecchia(dir)
	vecchia(filepath.Dir(dir))
	pulisci := func() *cancellatore {
		h, err := apriCartellaPerNome(base)
		if err != nil {
			t.Fatal(err)
		}
		defer windows.CloseHandle(h)
		c := &cancellatore{limite: time.Now().Add(-24 * time.Hour)}
		c.svuota(h, base, 0)
		return c
	}
	if c := pulisci(); c.inUso != 0 || c.recenti == 0 || c.liberati != 5 {
		t.Errorf("file nuovo in cartella vecchia: inUso %d recenti %d liberati %d", c.inUso, c.recenti, c.liberati)
	}
	if !fileExists(filepath.Join(dir, "nuovo.tmp")) {
		t.Error("il file nuovo doveva restare")
	}
	usato := filepath.Join(base, "usato.tmp")
	if err := os.WriteFile(usato, []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	vecchia(usato)
	u, _ := windows.UTF16PtrFromString(usato)
	h, err := windows.CreateFile(u, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	if c := pulisci(); c.inUso != 1 {
		t.Errorf("file davvero in uso: inUso %d, volevo 1", c.inUso)
	}
}

// 3.3.4 (prova di Sergio): l'anteprima in grande promette solo quello che si toglie adesso; i programmi
// aperti stanno a parte, con il passaggio che li salta. I file in uso di Windows non sembrano un errore.
func TestV334AnteprimaSoloQuelloCheToglie(t *testing.T) {
	for _, p := range []string{"passo = 'browser'", "passo = 'app_cache'", "passo = 'game_cache'", "apertiDett = @($apertiDett)", "ConvertTo-Json -Compress -Depth 4"} {
		if !strings.Contains(analyzeScript, p) {
			t.Errorf("analisi: manca %s", p)
		}
	}
	b, err := os.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	h := string(b)
	i := strings.Index(h, "function anteprimaLivello(")
	h = h[i : i+strings.Index(h[i:], "function confirmLevel(")]
	if strings.Contains(h, "browserOpen") || strings.Contains(h, "tot + ") {
		t.Error("il numero grande non deve comprendere quello che resta")
	}
	for _, id := range []string{"temp_user", "temp_win", "wu_cache", "cleanmgr", "driver_leftovers", "extra_junk"} {
		if !strings.Contains(g3Script(t, id), "Say-Rimasti $f\n") {
			t.Errorf("%s: deve dire quanto ha tolto a Say-Rimasti", id)
		}
	}
	for _, id := range []string{"browser", "app_cache", "game_cache"} {
		if strings.Contains(g3Script(t, id), "Say-Rimasti $") {
			t.Errorf("%s: qui il consiglio di chiudere il programma serve", id)
		}
	}
}

// "Chiudi tutto e pulisci": può chiudere solo i programmi che la pulizia conosce. I browser mai a forza; si spengono del
// tutto solo le app senza finestre della lista corta.
func TestV334ChiudiSoloProgrammiDellaPulizia(t *testing.T) {
	re := regexp.MustCompile(`Label = '([^']+)';\s*Proc = '([^']+)'`)
	visti := map[string]bool{}
	for _, m := range re.FindAllStringSubmatch(psBrowserRoots, -1) {
		visti[m[1]] = true
		if browserChiudibili[m[1]] != m[2]+".exe" {
			t.Errorf("%s: %q, volevo %s.exe", m[1], browserChiudibili[m[1]], m[2])
		}
	}
	if len(visti) != len(browserChiudibili) {
		t.Errorf("browser diversi fra pulizia e pulsante: %d e %d", len(visti), len(browserChiudibili))
	}
	reApp := regexp.MustCompile(`Label = '([^']+)';\s*Proc = (@\([^)]*\)|'[^']*')`)
	app := map[string]bool{}
	resto := analyzeScript[strings.Index(analyzeScript, "$gcApps"):]
	for _, m := range reApp.FindAllStringSubmatch(psAppCaches+resto, -1) {
		app[m[1]] = true
		for _, p := range regexp.MustCompile(`'([^']+)'`).FindAllStringSubmatch(m[2], -1) {
			if !slices.Contains(appChiudibili[m[1]], p[1]+".exe") {
				t.Errorf("%s: il pulsante non chiude %s.exe", m[1], p[1])
			}
		}
	}
	if len(app) != len(appChiudibili) {
		t.Errorf("app diverse fra pulizia e pulsante: %d e %d", len(app), len(appChiudibili))
	}
	if r := chiudiProgrammi([]string{"explorer.exe", "Esplora file", ""}, false, false); len(r) != 0 {
		t.Errorf("nomi fuori elenco: %v", r)
	}
	if r := chiudiProgrammi([]string{"Teams", "Discord", "Spotify"}, false, true); len(r) != 2 {
		t.Errorf("in chiamata Teams e Discord restano aperti: %q", r)
	}
	if r := chiudiProgrammi([]string{"Steam", "Epic Games"}, true, false); len(r) != 2 {
		t.Errorf("con una partita aperta i launcher restano aperti: %v", r)
	}
	b, err := os.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "const CHIUDI_DEL_TUTTO = ['"+strings.Join(chiudiAppSpegni, "', '")+"'];") {
		t.Error("la conferma deve nominare le app che si spengono del tutto")
	}
	for _, n := range chiudiAppSpegni {
		if browserChiudibili[n] != "" {
			t.Errorf("%s: i browser mai a forza", n)
		}
	}
}
