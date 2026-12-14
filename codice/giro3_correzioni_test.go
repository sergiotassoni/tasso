package main

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"tasso/pulizia"
)

// giro 3: tutti i passaggi (pulizia, riparazioni di giochi e ufficio, extra).
func g3TuttiIPassi() []Step {
	var out []Step
	for _, l := range [][]Step{allSteps, extraSteps, gameFixSteps, gameFixSteps2, gameFixSteps3, gameFixSteps4, officeSteps, officeSteps2, officeSteps3} {
		out = append(out, l...)
	}
	return out
}

func g3Script(t *testing.T, id string) string {
	t.Helper()
	for _, s := range g3TuttiIPassi() {
		if s.ID == id {
			return s.Script
		}
	}
	t.Fatalf("passaggio %s non trovato", id)
	return ""
}

// G3-01: solo le cartelle precise delle riparazioni, solo uguali (mai sopra o sotto).
func TestG3RiparazioneAmmessa(t *testing.T) {
	el := []string{`C:\Users\Mario\AppData\Local\Steam\htmlcache`, `D:\Steam\config\htmlcache\`}
	si := []string{`C:\Users\Mario\AppData\Local\Steam\htmlcache`, `c:\users\mario\appdata\local\steam\HTMLCACHE\`, `D:\Steam\config\htmlcache`}
	no := []string{`C:\Users\Mario\AppData\Local\Steam`, `C:\Users\Mario\AppData\Local\Steam\htmlcache\Default`,
		`C:\Users\Mario\AppData\Local`, `C:\`, ``, `C:\Users\Mario\AppData\Local\Steam\htmlcache\..`, `D:\Steam\config`}
	for _, p := range si {
		if !riparazioneAmmessa(p, el) {
			t.Errorf("deve essere ammessa: %s", p)
		}
	}
	for _, p := range no {
		if riparazioneAmmessa(p, el) {
			t.Errorf("non deve essere ammessa: %s", p)
		}
	}
	if riparazioneAmmessa(`C:\x\y`, nil) {
		t.Error("elenco vuoto: niente")
	}
}

// G3-01: "Steam, Epic o altri launcher non si aprono" e "Teams lento" svuotano di nuovo TUTTA la cartella
// del browser interno (come nella 3.3.1), con il comando che Tasso.exe accetta solo per quelle cartelle.
func TestG3RiparazioniSvuotanoDavvero(t *testing.T) {
	l := g3Script(t, "fix_game_launcher")
	if !strings.Contains(l, `$intere = @((Join-Path $env:LOCALAPPDATA 'Steam\htmlcache'))`) || !strings.Contains(l, "Clear-FolderIntera $d") {
		t.Error("fix_game_launcher: htmlcache di Steam non svuotata per intero")
	}
	if strings.Contains(l, `$dirs += (Join-Path $env:LOCALAPPDATA 'Steam\htmlcache')`) {
		t.Error("fix_game_launcher: htmlcache ancora con Clear-Folder (la lista bianca la rifiuta)")
	}
	for _, r := range pulizia.RiparazioniSteam {
		if !strings.Contains(l, "(Join-Path $TassoSteam '"+r+"')") {
			t.Errorf("fix_game_launcher: manca la cartella di Steam %s", r)
		}
	}
	tm := g3Script(t, "of_teams")
	if !strings.Contains(tm, "$x = Clear-FolderIntera $new") {
		t.Error("of_teams: il nuovo Teams non si svuota per intero")
	}
	// le cartelle degli script sono proprio quelle che Tasso.exe accetta
	if !strings.Contains(tm, `'`+pulizia.RiparazioniIntere[1]+`'`) || !strings.Contains(l, `'`+pulizia.RiparazioniIntere[0]+`'`) {
		t.Error("le cartelle degli script non sono quelle di pulizia.RiparazioniIntere")
	}
	if !strings.Contains(psPrelude, "function Clear-FolderIntera") || !strings.Contains(psPrelude, "@('svuota-intera', $full)") {
		t.Error("manca Clear-FolderIntera nel preludio")
	}
	src, err := os.ReadFile("cancella_sicura.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	for _, w := range []string{`case "svuota-intera":`, "riparazioneAmmessa(fin, riparazioniIntere())", "c.soloNomi = true",
		`fmt.Println("SALTATI " + strconv.Itoa(c.inUso) + " " + strconv.Itoa(c.protetti) + " " + strconv.Itoa(fermato))`} {
		if !strings.Contains(s, w) {
			t.Errorf("cancella_sicura.go: manca %q", w)
		}
	}
	// la riga SALTATI viene prima di LIBERATI (lo script si ferma a LIBERATI)
	if strings.Index(s, `fmt.Println("SALTATI `) > strings.Index(s, `fmt.Println("LIBERATI `) {
		t.Error("SALTATI deve venire prima di LIBERATI")
	}
	if !strings.Contains(psPrelude, `'^SALTATI (\d+) (\d+) (\d+)\s*$'`) {
		t.Error("lo script non legge la riga SALTATI")
	}
}

// G3-01 (fratelli): ogni riparazione che dice "svuotata/svuotate" dopo Clear-Folder dice la verità:
// guarda cosa è rimasto (Test-Rimasti) e lo spiega (Say-Rimasti o un messaggio apposta).
func TestG3SvuotataSoloSeVero(t *testing.T) {
	reSvuot := regexp.MustCompile(`(?i)Say[^\n]*'[^'\n]*svuotat[ae][^'\n]*'`)
	visti := map[string]bool{}
	for _, st := range g3TuttiIPassi() {
		sc := st.Script
		if visti[st.ID] || !strings.Contains(sc, "Clear-Folder") || !reSvuot.MatchString(sc) {
			continue
		}
		visti[st.ID] = true
		if !strings.Contains(sc, "Reset-Rimasti") || !strings.Contains(sc, "Test-Rimasti") {
			t.Errorf("%s: dice \"svuotata\" senza guardare cosa è rimasto", st.ID)
		}
	}
	for _, id := range []string{"fix_game_launcher", "fix_game_download", "fix_discord", "of_office_addins", "of_teams", "of_rdp"} {
		if !visti[id] {
			t.Errorf("%s: non trovata fra le riparazioni che svuotano cartelle", id)
		}
	}
	// giro 4 (G4-01): Clear-FolderIntera, quando non tocca la cartella (in rete, percorso che non si
	// legge), lo dice sempre in $TassoTotRifiuto: allora Test-Rimasti è vero e non si dice "svuotata".
	g4ClearFolderInteraDiceIlMotivo(t, psPrelude)
}
