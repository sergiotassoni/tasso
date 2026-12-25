package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// 3.3.2 Silenziosa più silenziosa: turbo del processore spento e ricerca di Windows in pausa, con
// com'era salvato PRIMA di cambiarlo e rimesso da ogni altra modalità e da "Rimetti com'era".
func TestSilenziosaTurboERicerca(t *testing.T) {
	sil := strings.TrimPrefix(modeScripts["silenzioso"], modeBase)
	// ordine: piano della Silenziosa, poi limite 70%, poi turbo e ricerca
	ord := []string{"Use-Plan $SAVER", "Set-CpuMax 70", "$turbo = Set-TurboOff", "$ricerca = Pause-Ricerca"}
	at := -1
	for _, s := range ord {
		i := strings.Index(sil, s)
		if i < 0 || i < at {
			t.Fatalf("Silenziosa: %q manca o è fuori posto", s)
		}
		at = i
	}
	if strings.Contains(sil, "Exit-Silenziosa") {
		t.Error("la Silenziosa non deve rimettere sé stessa")
	}
	// ogni altra modalità rimette turbo e ricerca, prima di cambiare piano
	for _, m := range []string{"normale", "gaming", "fps", "film"} {
		s := strings.TrimPrefix(modeScripts[m], modeBase)
		i := strings.Index(s, "[void](Exit-Silenziosa)")
		if i < 0 {
			t.Errorf("%s non rimette turbo e ricerca della Silenziosa", m)
			continue
		}
		for _, dopo := range []string{"Restore-Prev", "Use-PianoGioco", "Use-Plan"} {
			if j := strings.Index(s, dopo); j >= 0 && j < i {
				t.Errorf("%s: Exit-Silenziosa deve venire prima di %s", m, dopo)
			}
		}
	}
}

func funzionePS(t *testing.T, nome string) string {
	t.Helper()
	i := strings.Index(modeBase, "\nfunction "+nome+" ")
	if i < 0 {
		t.Fatalf("manca la funzione %s", nome)
	}
	s := modeBase[i+1:]
	if j := strings.Index(s, "\n}\n"); j >= 0 {
		s = s[:j+2]
	}
	return s
}

func TestSilenziosaSalvaPrima(t *testing.T) {
	on := funzionePS(t, "Set-TurboOff")
	salva := strings.Index(on, "-Name 'TurboPlan'")
	metti := strings.Index(on, "PERFBOOSTMODE 0")
	if salva < 0 || metti < 0 || salva > metti {
		t.Error("Set-TurboOff deve salvare il turbo di prima PRIMA di spegnerlo")
	}
	if !strings.Contains(on, "if (-not $v) { return $false }") {
		t.Error("Set-TurboOff: se non legge il valore di prima non deve cambiare niente")
	}
	if !strings.Contains(on, "if (-not (Undo-Turbo)) { return $false }") {
		t.Error("Set-TurboOff: turbo salvato di un altro piano non rimesso = non toccare niente")
	}
	// mai salvare lo 0 messo da Tasso come "tuo": con un valore già salvato non si rilegge
	if !strings.Contains(on, "if (-not ($p -and $null -ne $p.TurboPlan)) {") {
		t.Error("Set-TurboOff deve rileggere il valore solo se non ce n'è già uno salvato")
	}
	undo := funzionePS(t, "Undo-Turbo")
	for _, s := range []string{"powercfg /setacvalueindex $g SUB_PROCESSOR PERFBOOSTMODE $a", "powercfg /setdcvalueindex $g SUB_PROCESSOR PERFBOOSTMODE $d", "$a -ge 0 -and $a -le 6", "$d -ge 0 -and $d -le 6", "if ($LASTEXITCODE -ne 0) { return $false }"} {
		if !strings.Contains(undo, s) {
			t.Errorf("Undo-Turbo senza %q", s)
		}
	}
	if strings.Index(undo, "Remove-ItemProperty") < strings.Index(undo, "setdcvalueindex") {
		t.Error("Undo-Turbo: il valore salvato si toglie solo dopo averlo rimesso")
	}
	p := funzionePS(t, "Pause-Ricerca")
	if strings.Index(p, "-Name 'Ricerca' -Value 1") > strings.Index(p, "$sv.Stop()") {
		t.Error("Pause-Ricerca deve segnare la pausa PRIMA di fermare la ricerca")
	}
	for _, s := range []string{"[string]$sv.StartType -ne 'Automatic'", "DependentServices"} {
		if !strings.Contains(p, s) {
			t.Errorf("Pause-Ricerca senza %q", s)
		}
	}
	r := funzionePS(t, "Resume-Ricerca")
	if !strings.Contains(r, "[string]$sv.StartType -ne 'Disabled'") || !strings.Contains(r, "$sv.Start()") {
		t.Error("Resume-Ricerca deve riprendere la ricerca solo se non l'hai disattivata tu")
	}
}

// Regole di sicurezza: niente tipo di avvio dei servizi, niente Windows Update, niente attributi
// nascosti cambiati, niente servizi fermati insieme a quelli che dipendono da loro.
func TestSilenziosaSicura(t *testing.T) {
	i := strings.Index(modeBase, "$SilKey = ")
	if i < 0 {
		t.Fatal("manca $SilKey")
	}
	blocco := modeBase[i:]
	for _, no := range []string{"Set-Service", "sc.exe", "StartupType", "wuauserv", "UsoSvc", "-attributes", "Stop-Service", "WinDefend", "SecurityHealth"} {
		if strings.Contains(blocco, no) {
			t.Errorf("la Silenziosa non deve usare %q", no)
		}
	}
	if n := strings.Count(blocco, "$sv.Stop()"); n != 1 {
		t.Errorf("un solo servizio fermato (WSearch), trovati %d Stop()", n)
	}
	if !regexp.MustCompile(`Get-Service -Name WSearch `).MatchString(blocco) {
		t.Error("la Silenziosa ferma solo WSearch")
	}
}

// "Rimetti com'era" e "Togli Tasso" rimettono anche turbo e ricerca; il Boost lascia la ricerca alla
// Silenziosa.
func TestSilenziosaRimettiETogli(t *testing.T) {
	leggi := func(f string) string {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	r := leggi("restore.go")
	// 3.3.4: fra il lucchetto e la Silenziosa ora c'è lo spegnimento della Modalità riunione (3.3.3):
	// l'ordine che conta è lucchetto, poi Silenziosa, poi la foto
	l := strings.Index(r, "modeMu.Lock()\n\tdefer modeMu.Unlock()\n")
	a, b := strings.Index(r, "msgs = append(msgs, silenziosaRimetti()...)"), strings.Index(r, "runRestoreScript(snap")
	if l < 0 || a < 0 || b < 0 || l > a || a > b || strings.Count(r, "silenziosaRimetti()") != 1 {
		t.Error("restoreOriginal deve rimettere la Silenziosa (con modeMu preso, prima della foto)")
	}
	if !strings.Contains(leggi("uninstall.go"), "registry.DeleteKey(registry.CURRENT_USER, chiaveSilenziosa)") {
		t.Error("Togli Tasso deve togliere SilenziosaPrima")
	}
	// giro 14 (G14-02): l'esito non si legge più dal valore di ritorno ma da quello che resta nel registro
	if !strings.Contains(silenziosaRimettiScript, "[void](Exit-Silenziosa)") || !strings.Contains(silenziosaRimettiScript, "$restaTurbo = $silDopo -and $null -ne $silDopo.TurboPlan") {
		t.Error("silenziosaRimettiScript deve chiamare Exit-Silenziosa")
	}
	if !strings.Contains(chiaveSilenziosa, `Tasso\SilenziosaPrima`) || !strings.Contains(modeBase, `$SilKey = 'HKCU:\Software\Tasso\SilenziosaPrima'`) {
		t.Error("la chiave della Silenziosa deve essere la stessa in Go e negli script")
	}
	run := leggi("runner.go")
	if !strings.Contains(run, `if id == "silenzioso" {`) || !strings.Contains(run, "silenziosaPrendeRicerca()") {
		t.Error("setMode deve passare alla Silenziosa la ricerca fermata dal Boost")
	}
}

// Le frasi nuove della Silenziosa sono tradotte (sezione ps) e non rompono gli script tradotti.
func TestSilenziosaTradotta(t *testing.T) {
	sil := modeScripts["silenzioso"] + silenziosaRimettiScript
	re := regexp.MustCompile(`Say '((?:[^']|'')*)'`)
	for _, l := range []string{"en", "es", "fr", "de"} {
		b, err := os.ReadFile("i18n/" + l + ".json")
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(sil, -1) {
			k := strings.ReplaceAll(m[1], "''", "'")
			if !strings.Contains(k, "Silenzios") && !strings.Contains(k, "ventole della scheda video") {
				continue
			}
			j, _ := jsonQuote(k)
			if !strings.Contains(string(b), j+": ") {
				t.Errorf("%s.json: manca %q", l, k)
			}
		}
	}
}

func jsonQuote(s string) (string, error) {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String(), nil
}
