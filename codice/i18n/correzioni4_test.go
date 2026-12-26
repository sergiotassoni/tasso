package i18n

import (
	"strings"
	"testing"
)

// corpoFunz: il corpo di una funzione (Go o PowerShell) dalla firma fino a "\n}\n".
func corpo4(t *testing.T, s, firma string) string {
	t.Helper()
	i := strings.Index(s, firma)
	if i < 0 {
		t.Fatalf("non trovo %q", firma)
	}
	c := s[i:]
	if j := strings.Index(c, "\n}\n"); j >= 0 {
		c = c[:j]
	}
	return c
}

// Correzioni-4, Officina-4 O4-01 e Ufficio-4 U4-O1: Save-Prev toglieva planTasso dal file della riunione anche
// quando la modalità NON cambia il piano (modalità gioco automatica a batteria, $TassoNoPiano): a fine
// riunione restava "Prestazioni elevate" a batteria. Ora lo toglie solo se la modalità prende il piano.
func TestCorrezioni4PianoRiunioneSenzaPiano(t *testing.T) {
	s := asmFile(t, "steps.go")
	sp := corpo4(t, s, "function Save-Prev(")
	if !strings.HasPrefix(sp, "function Save-Prev([bool]$PrendePiano = $true) {") {
		t.Fatal("Save-Prev deve sapere se la modalità prende il piano ($PrendePiano, di base sì)")
	}
	tog := strings.Index(sp, "-NotePropertyName 'planTasso' -NotePropertyValue ''")
	cond := strings.Index(sp, "if ($PrendePiano -and $TassoInMeeting -and $TassoMeetFile")
	if tog < 0 || cond < 0 || cond > tog {
		t.Error("Save-Prev: planTasso si toglie solo se la modalità prende il piano")
	}
	for _, m := range []string{"gaming", "fps"} {
		pre := "\"" + m + "\": modeBase + `\n"
		k := strings.Index(s, pre)
		if k < 0 || !strings.HasPrefix(s[k+len(pre):], "Save-Prev (-not $TassoNoPiano)\n") {
			t.Errorf("modalità %s: a batteria con la modalità gioco automatica il piano non cambia: Save-Prev (-not $TassoNoPiano)", m)
		}
	}
	for _, m := range []string{"film", "silenzioso"} {
		pre := "\"" + m + "\": modeBase + `\n"
		k := strings.Index(s, pre)
		if k < 0 || !strings.HasPrefix(s[k+len(pre):], "Save-Prev\n") {
			t.Errorf("modalità %s: cambia sempre il piano, Save-Prev senza condizioni", m)
		}
	}
}

// Correzioni-4, Caccia-4 BUG-C4-01 (+ Ufficio-4 U4-O3): nessuna guardia tra "modalità che cambia" e
// "Modalità riunione che parte/si spegne". Ora: la riunione non parte mentre una modalità cambia (messaggio
// già esistente "Sto già cambiando modalità"), una modalità scelta a mano mentre la riunione parte dice
// "La Modalità riunione è accesa", Boost e modalità gioco automatica aspettano, la guardia a fine chiamata
// aspetta lo script della modalità.
func TestCorrezioni4GuardiaRiunioneModalita(t *testing.T) {
	r := asmFile(t, "runner.go")
	ss := corpo4(t, r, "func startSteps(")
	a, b := strings.Index(ss, "running = true"), strings.Index(ss, "riunionePrendi()")
	if a < 0 || b < a || !strings.Contains(ss, `s.ID == "of_new_meeting"`) || !strings.Contains(ss, "defer riunioneModo.RiunioneFine()") {
		t.Error("startSteps: la Modalità riunione deve prendere la guardia (e lasciarla alla fine)")
	}
	if c := strings.Index(ss[max(b, 0):], "running = false"); b < 0 || c < 0 || c > 200 {
		t.Error("startSteps: se la riunione non può partire, la pulizia non resta 'in corso'")
	}
	sm := corpo4(t, r, "func setModeOpt(")
	m1, m2 := strings.Index(sm, "modeMu.Lock()"), strings.Index(sm, "modoAspettaRiunione(")
	m3 := strings.Index(sm, "runPS(")
	if m1 < 0 || m2 < m1 || m3 < m2 || !strings.Contains(sm, "defer riunioneModo.ModoFine()") {
		t.Error("setModeOpt: lo script della modalità aspetta che la riunione abbia finito di cambiare")
	}
	mp := asmFile(t, "modi_pc.go")
	st := corpo4(t, mp, "func modoStato(")
	if !strings.Contains(st, "Riunione: err == nil || riunioneModo.Riunione()") {
		t.Error("modoStato: la riunione che sta partendo conta come accesa")
	}
	pr := corpo4(t, mp, "func riunionePrendi(")
	if !strings.Contains(pr, "modoInCorso() != \"\"") || !strings.Contains(pr, "modipc.MsgInCorso") {
		t.Error("riunionePrendi: con una modalità scelta a mano in corso la riunione non parte")
	}
	o := asmFile(t, "steps_office3.go")
	if !strings.Contains(corpo4(t, o, "func officeGuardia("), "fineRiunione(perche)") {
		t.Error("la guardia spegne la riunione con fineRiunione")
	}
	g := corpo4(t, o, "func fineRiunione(")
	i, j, k := strings.Index(g, "riunioneModo.RiunioneInizia()"), strings.Index(g, "Fine-Riunione '\"+perche"), strings.Index(g, "riunioneModo.RiunioneFine()")
	// correzioni-5: RiunioneFine in defer (prima dello script nel testo, dopo nell'esecuzione)
	if d := strings.Index(g, "defer riunioneModo.RiunioneFine()"); d > i && d < j {
		k = j + 1
	}
	if i < 0 || j < i || k < j {
		t.Error("guardia della riunione: spegne la riunione solo quando nessuna modalità sta cambiando")
	}
	h := asmFile(t, "ui/index.html")
	if !strings.Contains(h, "call('goStartSteps', ['of_new_meeting'], 'acceso', true).then(r => { if (r === 'busy') toast(_t('Attendi la fine dell\\'operazione in corso.'), 'var(--a4)'); else if (r !== 'ok') toast(") {
		t.Error("index.html: spegnendo la riunione dalla pagina Giochi il messaggio di Go si deve vedere")
	}
}

// Correzioni-4, Caccia-4 ⚪: "nascondi" dell'isola con il disco pieno: l'isola si nasconde e la sua risposta
// non si vede. Ora "non salvato" va anche nell'avviso vicino all'orologio.
func TestCorrezioni4IsolaNascondiDiscoPieno(t *testing.T) {
	s := asmFile(t, "dock_dati.go")
	i := strings.Index(s, "\tcase \"nascondi\":")
	if i < 0 {
		t.Fatal("nascondi non trovato")
	}
	c := s[i:]
	c = c[:strings.Index(c, "\tcase \"stile\":")]
	if !strings.Contains(c, "if salvato {") || !strings.Contains(c, "trayAvvisoTesto(\"Tasso Island\", trGo(avv)+\" \"+trGo(msgSalvaImpossibile))") {
		t.Error("isola nascosta con il disco pieno: l'avviso vicino all'orologio deve dire che la scelta non è salvata")
	}
}
