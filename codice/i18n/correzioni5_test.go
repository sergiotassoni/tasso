package i18n

import (
	"strings"
	"testing"

	"tasso/ottimizza"
)

// Correzioni-5, finale-5 ufficio-B F5-UB-01: con "Notifiche in pausa durante il gioco" e un gioco aperto (o appena
// chiuso) la Modalità riunione salvava "notifiche spente" come se fossero tue: a fine riunione restavano spente
// per sempre. Modello di ufficio-B (prove/modello_notifiche_test.go) con la regola vera e, per la riunione,
// quello che fa adesso startSteps (letto dal codice): prima FAIL, dopo PASS.
type pc5 struct {
	toast    uint32
	ottFile  string // "" = nessuna pausa; altrimenti "prima"
	meet     string // "" = riunione spenta; altrimenti il toast salvato
	cambiano bool   // la riunione sta cambiando (guardia)
}

func (p *pc5) ottInizio(guardaRiunione bool) { // ottimizza_win.go ottNotificheInizio
	if guardaRiunione && p.cambiano {
		return
	}
	if p.ottFile != "" || p.toast == 0 {
		return
	}
	p.ottFile = "1"
	p.toast = 0
}
func (p *pc5) ottFine() { // ottimizza_win.go ottNotificheFine
	if p.ottFile == "" {
		return
	}
	if ottimizza.NotificheDaRimettere(p.ottFile, p.toast, true) == "accendi" {
		p.toast = 1
	}
	p.ottFile = ""
}

func TestPartitaPoiRiunione(t *testing.T) {
	r := asmFile(t, "runner.go")
	ss := corpo4(t, r, "func startSteps(")
	i := strings.Index(ss, "if riunione {\n\t\t\tif _, err := os.Stat(fileUfficio(\"riunione\")); os.IsNotExist(err) {\n\t\t\t\tottNotificheFine()")
	fineAllAccensione := i >= 0 && i < strings.Index(ss, "logPath :=")
	o := asmFile(t, "ottimizza_win.go")
	guarda := strings.Contains(corpo4(t, o, "func ottNotificheInizio("), "if riunioneModo.Riunione() {\n\t\treturn")
	if !fineAllAccensione || !guarda {
		t.Error("startSteps deve rimettere i fumetti in pausa prima di accendere la riunione, e la pausa non deve ripartire mentre la riunione cambia")
	}
	p := &pc5{toast: 1}
	p.ottInizio(guarda) // gioco aperto: fumetti in pausa
	// Modalità riunione premuta con la pausa ancora attiva
	p.cambiano = true
	if fineAllAccensione && p.meet == "" {
		p.ottFine()
	}
	p.ottInizio(guarda) // la guardia dei giochi gira proprio adesso (10 s)
	p.meet = map[uint32]string{0: "0", 1: "1"}[p.toast]
	p.toast = 0
	p.cambiano = false
	p.ottInizio(guarda) // gioco ancora aperto: fumetti già spenti, non li tocca
	p.ottFine()         // gioco chiuso da 1 minuto
	durante := p.toast
	if p.meet == "0" { // Fine-Riunione
		p.toast = 0
	} else {
		p.toast = 1
	}
	p.meet = ""
	if durante != 0 {
		t.Errorf("le notifiche tornano accese in piena riunione")
	}
	if p.toast != 1 {
		t.Errorf("finito tutto le notifiche restano SPENTE per sempre (ToastEnabled=%d, prima era 1)", p.toast)
	}
}

// Correzioni-5, ⚪ ufficio-B: la guardia a fine chiamata lascia la guardia anche se runPS va in errore grave;
// "Togli Tasso" spegne la riunione passando dalla guardia (mai insieme al pulsante o a una modalità).
func TestCorrezioni5GuardiaRiunioneFine(t *testing.T) {
	s := asmFile(t, "steps_office3.go")
	if !strings.Contains(s, "func() {\n\t\t\t\tdefer riunioneModo.RiunioneFine()") {
		t.Error("guardia a fine chiamata: RiunioneFine in defer")
	}
	// 3.3.3: lo spegnimento con la guardia è in riunioneSpegniSeAccesa (lo usano anche "Rimetti tutto
	// com'era" e Torna indietro); officeSpegniTutto la chiama con il motivo "Tasso tolto dal PC".
	rs := corpo4(t, s, "func riunioneSpegniSeAccesa(")
	a, b := strings.Index(rs, "riunioneModo.RiunioneInizia()"), strings.Index(rs, "Fine-Riunione '")
	if a < 0 || b < a || !strings.Contains(rs, "defer riunioneModo.RiunioneFine()") {
		t.Error("Togli Tasso: Fine-Riunione solo con la guardia presa")
	}
	if ot := corpo4(t, s, "func officeSpegniTutto("); !strings.Contains(ot, `riunioneSpegniSeAccesa("Tasso tolto dal PC")`) {
		t.Error("Togli Tasso: deve spegnere la riunione con riunioneSpegniSeAccesa")
	}
}

// Correzioni-5, finale-5 sicurezza-B SB5-01: "Spegni del tutto il PC" partiva anche mentre una modalità cambiava
// o la Modalità riunione partiva/si spegneva. ⚪: lo stesso per spegni/riavvia dal telefono.
func TestCorrezioni5SpegniNonAMetaModalita(t *testing.T) {
	m := asmFile(t, "main.go")
	if !strings.Contains(m, "spegniDelTuttoCon(conferma, occupatoPerSpegnere,") {
		t.Error("Spegni del tutto: deve usare occupatoPerSpegnere")
	}
	mp := asmFile(t, "modi_pc.go")
	ml := corpo4(t, mp, "func modoLavora(")
	for _, x := range []string{"modoInCorso() != \"\"", "riunioneModo.Occupata()", "modeMu.TryLock()", "modeMu.Unlock()"} {
		if !strings.Contains(ml, x) {
			t.Errorf("modoLavora: manca %s", x)
		}
	}
	if !strings.Contains(corpo4(t, mp, "func occupatoPerSpegnere("), "lavoroCheBlocca() || occupatoPerRiaprire() || modoLavora()") {
		t.Error("occupatoPerSpegnere: pulizia, aggiornamenti, lavori e modalità")
	}
	tw := asmFile(t, "telecomando_windows.go")
	k := strings.Index(tw, "case \"spegni\", \"riavvia\":")
	if k < 0 {
		t.Fatal("non trovo spegni/riavvia del telecomando")
	}
	c := tw[k:]
	a, b := strings.Index(c, "if occupatoPerSpegnere() {"), strings.Index(c, "adessoFine(")
	if a < 0 || b < a {
		t.Error("telefono: spegni/riavvia mai mentre Tasso lavora")
	}
}

// Correzioni-5, ⚪ telecomando-A: spegnendo il telecomando si torna allo schermo principale.
func TestCorrezioni5TelecomandoDimentica(t *testing.T) {
	tw := asmFile(t, "telecomando_windows.go")
	if !strings.Contains(corpo4(t, tw, "func telSpegni("), "telMonitor.Dimentica()") {
		t.Error("telSpegni deve dimenticare lo schermo scelto")
	}
}

// Correzioni-5, ⚪ gaming-B G5B-01: Gaming e FPS mettono il processore al 100% nel piano Prestazioni elevate anche
// se non era il piano di prima: Save-Prev32 lo salva e Restore-Prev (Normale) lo rimette.
func TestCorrezioni5ProcessorePianoAlto(t *testing.T) {
	s := asmFile(t, "steps.go")
	sp := corpo4(t, s, "function Save-Prev32(")
	if !strings.Contains(sp, "@('High', $HIGH)") {
		t.Error("Save-Prev32: salva anche il processore di Prestazioni elevate")
	}
	rp := corpo4(t, s, "function Restore-Prev {")
	h, u := strings.Index(rp, "$p.HighCpuAc"), strings.Index(rp, "Use-Plan $p.Plan")
	if h < 0 || u < h || !strings.Contains(rp, "setdcvalueindex $HIGH SUB_PROCESSOR PROCTHROTTLEMAX $p.HighCpuDc") {
		t.Error("Restore-Prev: rimette il processore di Prestazioni elevate prima del piano di prima")
	}
}

// Correzioni-5, ⚪ gaming-B: profilo gioco "ho rimesso le cose com'erano" solo se è vero; attesa alla chiusura
// coerente con setModeOpt; messaggio dell'attesa scaduta che non dice "accesa".
func TestCorrezioni5GamingPiccoli(t *testing.T) {
	g := asmFile(t, "gameprofile.go")
	po := corpo4(t, g, "func profileOffEsito(")
	if !strings.Contains(po, "!strings.HasPrefix(r, \"ok:\")") || !strings.Contains(po, "!setModeBoost(back)") || !strings.Contains(po, "if len(falliti) > 0 {\n\t\tmsgs = falliti") {
		t.Error("profilo gioco spento: la frase 'ho rimesso' solo se è tornato tutto")
	}
	if !strings.Contains(asmFile(t, "undo.go"), "msg, riuscito = profileOffNowStato()") {
		t.Error("Torna indietro: il profilo non rimesso del tutto si mostra come avviso")
	}
	if !strings.Contains(corpo4(t, asmFile(t, "extras.go"), "func modalitaGiocoPerUscita("), "aspettaModoGioco(5*time.Minute + 30*time.Second)") {
		t.Error("chiusura: l'attesa della modalità comprende anche quella della riunione")
	}
	sm := corpo4(t, asmFile(t, "runner.go"), "func setModeOpt(")
	if strings.Contains(sm, "modipc.MsgRiunione") || !strings.Contains(sm, "modipc.MsgInCorso") {
		t.Error("setModeOpt: attesa scaduta = 'Sto già cambiando modalità'")
	}
}
