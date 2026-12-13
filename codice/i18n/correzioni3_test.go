package i18n

import (
	"strings"
	"testing"
)

// Correzioni-3, Ufficio-3 UFF3-01: la regola del piano dopo la Modalità riunione (planTasso, correzioni-2)
// valeva solo dentro Fine-Riunione. Le modalità di Tasso e Ottimizza tutto non la conoscevano:
//   - Gaming acceso durante la riunione (stesso piano, Prestazioni elevate): a fine riunione tornava il
//     Bilanciato con Gaming ancora acceso;
//   - Save-Prev salvava sempre il piano di prima della riunione, anche se l'utente l'aveva cambiato;
//   - Ottimizza tutto scriveva la batteria nel piano di prima anche quando a fine riunione resta un altro.
//
// (PowerShell non c'è su questo server: si controlla lo script vero; la regola Go è in ottimizza.)
func TestCorrezioni3RiunionePianoEModalita(t *testing.T) {
	s := asmFile(t, "steps.go")
	i := strings.Index(s, "function Save-Prev(")
	if i < 0 {
		t.Fatal("Save-Prev non trovata")
	}
	sp := s[i:]
	sp = sp[:strings.Index(sp, "\n}\n")]
	ret := strings.Index(sp, "if (-not $TassoCanSave) { return }")
	tog := strings.Index(sp, "-NotePropertyName 'planTasso' -NotePropertyValue ''")
	if ret < 0 || tog < 0 || tog > ret || !strings.Contains(sp[:tog], "$TassoMeetFile") {
		t.Error("Save-Prev: una modalità accesa durante la riunione deve togliere planTasso (anche se non salva, prima del return)")
	}
	if !strings.Contains(sp, "$g -ieq $TassoMeetPlanTasso") {
		t.Error("Save-Prev: il piano di prima della riunione va salvato solo se adesso c'è ancora quello messo dalla riunione")
	}
	r := asmFile(t, "runner.go")
	j := strings.Index(r, "func riunionePrima(")
	if j < 0 {
		t.Fatal("riunionePrima non trovata")
	}
	rp := r[j:]
	rp = rp[:strings.Index(rp, "\n}\n")]
	if strings.Count(rp, "$TassoMeetPlanTasso = ") != 3 {
		t.Error("riunionePrima: $TassoMeetPlanTasso va dato allo script in tutti e 3 i casi")
	}
	o := asmFile(t, "ottimizza_win.go")
	k := strings.Index(o, "func pianoUtenteOtt(")
	if k < 0 || !strings.Contains(o[k:], "ottimizza.PianoUtenteRiunione(") || !strings.Contains(o[k:], "`json:\"planTasso\"`") {
		t.Error("Ottimizza tutto (pianoUtenteOtt) non usa la regola di fine riunione (planTasso)")
	}
	// "Togli Tasso" con la riunione accesa in un altro account: stessa regola
	u := asmFile(t, "ufficio_togli.go")
	if !strings.Contains(u, "rimettiPianoUff(s.Plan, s.PlanTasso)") || !strings.Contains(u, "`json:\"planTasso\"`") {
		t.Error("Togli Tasso (rimettiPianoUff) non usa la regola di fine riunione (planTasso)")
	}
}

// Correzioni-3, Caccia-3 BUG-C3-01 e BUG-C3-02: due fratelli di UFF-01 (correzioni-2) che dicevano "fatto" anche
// con settings.json non salvato: "Suggerisci gli account" del Portachiavi e il profilo gioco.
func TestCorrezioni3SceltaNonSalvataFratelli(t *testing.T) {
	v := asmFile(t, "vault_compila.go")
	i := strings.Index(v, "func vaultFillSuggest(")
	if i < 0 {
		t.Fatal("vaultFillSuggest non trovata")
	}
	f := v[i:]
	f = f[:strings.Index(f, "\n}\n")]
	if !strings.Contains(f, "if !updateSettings(") || !strings.Contains(f, "rimettiInMemoria(") || !strings.Contains(f, "trGo(msgSalvaImpossibile)") {
		t.Error("vaultFillSuggest: con settings.json non salvato deve rimettere la scelta di prima e dirlo")
	}
	p := asmFile(t, "ui/index.html")
	if !strings.Contains(p, "_t('Finestrella degli account spenta.')); } else toast(r || _t('Errore'), 'var(--red)'); };") {
		t.Error("pagina: \"Suggerisci gli account\" non mostra il messaggio quando la scelta non si salva")
	}
	g := asmFile(t, "gameprofile.go")
	if !strings.Contains(g, "func saveProfile(p *gameProfile) bool {") || strings.Count(g, "if !saveProfile(p) {")+strings.Count(g, "if saveProfile(p) {")+strings.Count(g, "ok := saveProfile(p)") != 3 {
		t.Error("profilo gioco: saveProfile deve dire se si è salvato e i 3 punti che lo chiamano devono guardarlo")
	}
}

// Correzioni-3, Ufficio-3 UFF3-02 e ⚪: isola, tasto "▶ Timer 25 + 5" che andava a capo male; "Modo reunión" /
// "Meeting mode" scritti come nel resto; "Alimentazione: già al massimo." solo se Windows ha detto il piano.
func TestCorrezioni3IsolaTastoERiunioneTesti(t *testing.T) {
	d := asmFile(t, "ui/dock.html")
	if !strings.Contains(d, "body.vert .ultimo .btn.gioca{max-width:none}") {
		t.Error("isola di lato: il tasto grande sta da solo sulla sua riga, non va stretto al 44%")
	}
	if !strings.Contains(d, `'▶\u00a0' + _t('Timer 25 + 5').replace(/(\d) \+ (\d)/g, '$1\u00a0+\u00a0$2')`) {
		t.Error("isola: \"▶\" e \"25 + 5\" del tasto del timer devono restare insieme (spazi non separabili)")
	}
	for _, c := range []struct{ l, no string }{{"es", "el modo reunión"}, {"es", "El modo reunión"}, {"en", "Meeting Mode"}} {
		if strings.Contains(asmFile(t, "i18n/"+c.l+".json"), c.no) {
			t.Errorf("%s: %q scritto diverso dal resto", c.l, c.no)
		}
	}
	o := asmFile(t, "steps_office3.go")
	if strings.Contains(o, "} else { Say 'Alimentazione: già al massimo.' }") || !strings.Contains(o, "} elseif ($s.plan) { Say 'Alimentazione: già al massimo.' }") {
		t.Error("inizio riunione: \"già al massimo\" anche quando powercfg non ha risposto")
	}
}

// Correzioni-3, Grafica-3 GR3-01 (iniziali delle copertine di riserva senza lettere accentate) e GR3-03
// ("PRIMA CONFIGURAZIONE" del benvenuto sotto 4,5:1 in Ghiaccio e Sabbia).
func TestCorrezioni3GraficaIndex(t *testing.T) {
	p := asmFile(t, "ui/index.html")
	if !strings.Contains(p, "const ini = esc(g.name.replace(/[^\\p{L}\\p{N} ]/gu, '')") {
		t.Error("copertine di riserva: le iniziali devono tenere le lettere di ogni lingua (Ö, Ō, É...)")
	}
	if !strings.Contains(p, "color:var(--a2x,var(--a2))\">PRIMA CONFIGURAZIONE") {
		t.Error("benvenuto: \"PRIMA CONFIGURAZIONE\" con il colore leggibile (--a2x)")
	}
}
