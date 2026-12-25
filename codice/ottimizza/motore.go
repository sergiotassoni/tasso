package ottimizza

import (
	"errors"
	"time"
)

// Messaggi (in italiano: la finestra li traduce con il dizionario "go").
const (
	MsgAPosto        = "Era già a posto: la lascio così."
	MsgGiaFatta      = "Già sistemata da Tasso."
	MsgNonLeggo      = "Non riesco a leggere questa impostazione su questo PC: la salto."
	MsgNonSalvo      = "Non riesco a salvare com'era: per sicurezza non la cambio."
	MsgNonCambia     = "Windows non mi ha lasciato cambiarla: è rimasta com'era."
	MsgNonResta      = "Il cambio non è rimasto: l'ho lasciata com'era."
	MsgNonC          = "Su questo PC non c'è: la salto."
	MsgClipIsola     = "Serve alla clip dell'isola: resta accesa."
	MsgFatta         = "Fatto."
	MsgFattaRiavvio  = "Fatto: vale dal prossimo riavvio del PC."
	MsgPulita        = "Fatto. I file tolti non servivano più (questa non si rimette com'era)."
	MsgPuliziaErrore = "Pulizia fatta solo in parte: un passaggio non è arrivato alla fine (per esempio perché ci metteva troppo). La puoi rifare da Pulisci."
	MsgRimessa       = "Rimessa com'era."
	MsgLasciata      = "L'avevi già cambiata tu (o un'altra parte di Tasso): la lascio com'è."
	MsgNonRimetto    = "Non sono riuscito a rimetterla com'era: riprova tra poco."
	MsgNienteDa      = "Non c'è niente da rimettere."
	MsgAScelta       = "A scelta, spenta di base: può aiutare o dare piccoli scatti. Provala e, se va peggio, rimettila."
	MsgASceltaGPU    = "A scelta, spenta di base: passerebbe sopra a quello che hai scelto nel pannello NVIDIA o AMD per i tuoi giochi. La scegli tu, gioco per gioco, con \"Regola con Tasso\"."
	MsgAltroUtente   = "Tasso è aperto con un altro account amministratore: questa impostazione è del tuo account e non la cambio. Apri Tasso dal tuo account."
	MsgModoAcceso    = "Una modalità di Tasso (Gaming, FPS, Film o Silenziosa) è accesa e gestisce già questa impostazione: la lascio a lei."
	MsgModoRimetti   = "Una modalità di Tasso (Gaming, FPS, Film o Silenziosa) è accesa: torna alla modalità Normale e poi rimetti com'era."
	MsgBoostAcceso   = "Il Boost di Tasso l'ha già accesa e la gestisce lui: la lascio a lui."
	MsgBoostRimetti  = "Il Boost di Tasso tiene accesa questa impostazione: spegni prima \"giochi in finestra\" nel Boost, poi rimetti com'era."
	MsgNonAccettato  = "Windows su questo PC non tiene questa impostazione (forse la tua versione non ce l'ha): l'ho lasciata com'era e la salto."
)

const (
	// MsgRimessaRiavvio, MsgRimessaGioco: rimessa, ma Windows la usa solo dal prossimo riavvio del PC
	// (o dal prossimo avvio del gioco): fino ad allora resta com'è adesso.
	MsgRimessaRiavvio = "Rimessa com'era: vale dal prossimo riavvio del PC."
	MsgRimessaGioco   = "Rimessa com'era: vale dal prossimo avvio del gioco."
	// MsgPianoTemporaneo: le impostazioni della batteria vanno nel piano energetico dell'utente, non in
	// quello messo per un po' da una modalità di Tasso; se non si sa qual è, la voce si salta.
	MsgPianoTemporaneo = "Una modalità di Tasso ha cambiato per un po' il piano energetico e non trovo il tuo: la salto, se no finirebbe nel piano della modalità. Torna alla modalità Normale e rifai Ottimizza tutto."
)

// motivoFatta: un gestore che, a cambio fatto, ha qualcosa in più da dire (per esempio quale
// modalità di Windows ha messo al posto del piano che il PC non ha).
type motivoFatta interface {
	MotivoFatta(p Precedente) string
}

// Esito: cosa è successo a una modifica (per la finestra).
type Esito struct {
	ID     string `json:"id"`
	Stato  string `json:"stato"`
	Motivo string `json:"motivo"`
}

// Salvatore: scrive il file di stato su disco (deve riuscire PRIMA di ogni cambio).
type Salvatore func(*Stato) error

func adesso() string { return time.Now().Format(time.RFC3339) }

// Esegui fa una modifica: già a posto, salva com'era (su disco), applica, verifica. Se qualcosa
// non va, rimette quello che aveva già scritto e va avanti (non ferma tutto). Il "com'era" vero
// non si perde mai: una voce si chiude solo dopo che i suoi valori sono tornati com'erano (o
// l'utente li ha cambiati); se il rimetti non riesce, la voce resta attiva con il suo com'era.
func Esegui(m Modifica, a *Ambiente, st *Stato, salva Salvatore) Esito {
	fine := func(stato, motivo string, prima Precedente) Esito {
		v := Voce{ID: m.ID, Stato: stato, Motivo: motivo, Quando: adesso(), Prima: prima}
		// una voce già attiva non si perde mai (il suo "com'era" è quello vero di prima di Tasso)
		if old := st.Voce(m.ID); old == nil || !old.Attiva() || stato == VoceFatta || stato == VoceInCorso {
			st.Metti(v)
		}
		_ = salva(st)
		return Esito{ID: m.ID, Stato: stato, Motivo: motivo}
	}
	if m.Utente && a.PC.AltroUtente {
		return fine(VoceSaltata, MsgAltroUtente, Precedente{})
	}
	// 3.3.3: il piano acceso l'ha messo Ottimizza tutto (voce "piano" attiva): il piano dell'utente è
	// quello di prima, così le voci che vanno nel suo piano (usb, batteria) non finiscono in quello di
	// Tasso e restano valide dopo "Rimetti com'era" del piano.
	if v := st.Voce("piano"); a.En != nil && a.PC.PianoUtente == "" && !a.PC.PianoTemporaneo && v != nil && v.Attiva() {
		if x := v.Prima.Extra; (x["modo"] == "piano" || x["modo"] == "x3dpiano") && GUIDValido(x["prima"]) {
			if att, err := a.En.PianoAttivo(); err == nil && att == x["messo"] {
				b := *a
				b.PC.PianoUtente = x["prima"]
				a = &b
			}
		}
	}
	// Già messa da Tasso in un giro di prima e ancora così: è a posto, anche se adesso la voce non
	// si farebbe più (es. la clip dell'isola vuole la registrazione accesa): dire "resta accesa"
	// sarebbe falso, perché è spenta da prima. 3.3.3: anche con una modalità o il Boost accesi (prima
	// diceva "la lascio a lei" per una voce che è già di Ottimizza tutto).
	if old := st.Voce(m.ID); old != nil && old.Attiva() && !m.NonRimette && m.G.Verifica(a, old.Prima) {
		old.Stato = VoceFatta
		_ = salva(st)
		return Esito{ID: m.ID, Stato: VoceAPosto, Motivo: MsgGiaFatta}
	}
	if m.Modo && a.PC.ModoTasso != "" {
		return fine(VoceSaltata, MsgModoAcceso, Precedente{})
	}
	if m.Boost && a.PC.BoostFinestra {
		return fine(VoceSaltata, MsgBoostAcceso, Precedente{})
	}
	if ok, motivo := m.G.Disponibile(a); !ok {
		if motivo == "" {
			motivo = MsgNonC
		}
		return fine(VoceSaltata, motivo, Precedente{})
	}
	// Già cambiata da Tasso in un giro di prima e ancora com'era stata messa: non la riscrivo (il
	// "com'era" salvato allora è quello vero, uno nuovo sarebbe già quello di Tasso).
	if old := st.Voce(m.ID); old != nil && old.Attiva() && !m.NonRimette {
		if m.G.Verifica(a, old.Prima) {
			old.Stato = VoceFatta
			_ = salva(st)
			return Esito{ID: m.ID, Stato: VoceAPosto, Motivo: MsgGiaFatta}
		}
		// Cambiata in parte (da te, o un giro interrotto a metà): prima rimetto com'erano i valori
		// che hanno ancora quello di Tasso, poi riparto da com'è adesso. Se non riesco, la voce
		// resta com'è (con il suo com'era) e questa volta la salto.
		// 3.3.4 (controllo): una voce "a scelta" il giro non la rifà, quindi qui non la disfa nemmeno:
		// chi aveva la scheda video potente per i giochi (3.3.3) e ha cambiato la scelta di UN gioco si
		// vedeva togliere quella degli altri (meno FPS senza averlo chiesto). Resta com'è, attiva con il
		// suo com'era: la rimette "Rimetti com'era", la rifà il suo interruttore.
		if m.AScelta && !a.AScelta {
			return Esito{ID: m.ID, Stato: VoceSaltata, Motivo: MsgLasciata}
		}
		if _, err := m.G.Rimetti(perRimettere(a), old.Prima); err != nil {
			return Esito{ID: m.ID, Stato: VoceErrore, Motivo: MsgNonRimetto}
		}
		old.Stato, old.Motivo, old.Prima = VoceLasciata, MsgLasciata, Precedente{}
		if err := salva(st); err != nil {
			return Esito{ID: m.ID, Stato: VoceSaltata, Motivo: MsgNonSalvo}
		}
	}
	if !m.NonRimette {
		ok, err := m.G.APosto(a)
		if err != nil {
			return fine(VoceSaltata, MsgNonLeggo, Precedente{})
		}
		if ok {
			return fine(VoceAPosto, MsgAPosto, Precedente{})
		}
	}
	p, err := m.G.Prepara(a)
	if err != nil {
		if errors.Is(err, ErrNonDisponibile) {
			return fine(VoceSaltata, MsgNonC, Precedente{})
		}
		return fine(VoceSaltata, MsgNonLeggo, Precedente{})
	}
	if p.Vuoto && !m.NonRimette {
		return fine(VoceAPosto, MsgAPosto, Precedente{})
	}
	// C1A-2 (MAI MENO FPS): una voce "a scelta" la accende solo l'utente (qui sopra: se è già a posto
	// o non si può fare lo si dice lo stesso)
	if m.AScelta && !a.AScelta {
		if m.MotivoScelta != "" {
			return fine(VoceSaltata, m.MotivoScelta, Precedente{})
		}
		return fine(VoceSaltata, MsgAScelta, Precedente{})
	}
	if m.NonRimette {
		if err := m.G.Applica(a, p); err != nil {
			return fine(VocePulita, MsgPuliziaErrore, Precedente{})
		}
		return fine(VocePulita, MsgPulita, Precedente{})
	}
	// prima su disco (ogni valore com'era), poi il cambio: se Tasso o il PC si spengono a metà, al
	// prossimo giro o "Rimetti com'era" si rimette lo stesso (solo dove c'è ancora il valore di Tasso)
	st.Metti(Voce{ID: m.ID, Stato: VoceInCorso, Quando: adesso(), Prima: p})
	if err := salva(st); err != nil {
		st.Metti(Voce{ID: m.ID, Stato: VoceSaltata, Motivo: MsgNonSalvo, Quando: adesso()})
		return Esito{ID: m.ID, Stato: VoceSaltata, Motivo: MsgNonSalvo}
	}
	annulla := func(motivo string) Esito {
		if _, err := m.G.Rimetti(perRimettere(a), p); err != nil {
			// non sono riuscito a rimettere: la voce resta "in corso" con il suo com'era
			st.Metti(Voce{ID: m.ID, Stato: VoceInCorso, Motivo: MsgNonRimetto, Quando: adesso(), Prima: p})
			_ = salva(st)
			// 3.3.3: non "è rimasta com'era" (falso: il valore di Tasso è ancora lì): lo dico e la voce si
			// rimette da "Rimetti com'era"
			return Esito{ID: m.ID, Stato: VoceErrore, Motivo: MsgNonRimetto}
		}
		stato := VoceErrore
		if m.LivelloB && motivo == MsgNonResta {
			// valore non pubblicato da Microsoft che questo Windows non tiene: saltata, e lo dico
			stato, motivo = VoceSaltata, MsgNonAccettato
		}
		st.Metti(Voce{ID: m.ID, Stato: stato, Motivo: motivo, Quando: adesso()})
		_ = salva(st)
		return Esito{ID: m.ID, Stato: stato, Motivo: motivo}
	}
	if err := m.G.Applica(a, p); err != nil {
		return annulla(MsgNonCambia)
	}
	if m.VerificaLenta && a.Attendi != nil {
		a.Attendi(3 * time.Second) // Windows potrebbe rimettere il suo valore subito dopo
	}
	if !m.G.Verifica(a, p) {
		return annulla(MsgNonResta)
	}
	motivo := MsgFatta
	if m.Riavvio {
		motivo = MsgFattaRiavvio
	}
	if mf, ok := m.G.(motivoFatta); ok {
		if x := mf.MotivoFatta(p); x != "" {
			motivo = x
		}
	}
	st.Metti(Voce{ID: m.ID, Stato: VoceFatta, Motivo: motivo, Quando: adesso(), Prima: p})
	_ = salva(st)
	return Esito{ID: m.ID, Stato: VoceFatta, Motivo: motivo}
}

// Rimetti rimette com'era una modifica fatta da Tasso. Se non riesce la voce resta attiva (con il
// suo com'era) e si può riprovare.
func Rimetti(id string, a *Ambiente, st *Stato, salva Salvatore) Esito {
	m, ok := Trova(id)
	if !ok {
		return Esito{ID: id, Stato: VoceRimessa, Motivo: MsgNienteDa}
	}
	return RimettiM(m, a, st, salva)
}

// RimettiM: come Rimetti, con la modifica già trovata.
func RimettiM(m Modifica, a *Ambiente, st *Stato, salva Salvatore) Esito {
	id := m.ID
	v := st.Voce(id)
	if v == nil || !v.Attiva() {
		return Esito{ID: id, Stato: VoceRimessa, Motivo: MsgNienteDa}
	}
	if m.Utente && a.PC.AltroUtente {
		return Esito{ID: id, Stato: VoceErrore, Motivo: MsgAltroUtente}
	}
	if m.Modo && a.PC.ModoTasso != "" {
		return Esito{ID: id, Stato: VoceErrore, Motivo: MsgModoRimetti}
	}
	if m.Boost && a.PC.BoostFinestra {
		return Esito{ID: id, Stato: VoceErrore, Motivo: MsgBoostRimetti}
	}
	r, err := m.G.Rimetti(perRimettere(a), v.Prima)
	if err != nil {
		return Esito{ID: id, Stato: VoceErrore, Motivo: MsgNonRimetto}
	}
	stato, motivo := VoceRimessa, MsgRimessa
	switch {
	case m.Riavvio:
		motivo = MsgRimessaRiavvio
	case m.AlGioco:
		motivo = MsgRimessaGioco
	}
	if r == RimessoLascia {
		stato, motivo = VoceLasciata, MsgLasciata
	}
	v.Stato, v.Motivo, v.Quando, v.Prima = stato, motivo, adesso(), Precedente{}
	_ = salva(st)
	return Esito{ID: id, Stato: stato, Motivo: motivo}
}

// RimettiTutto rimette com'erano tutte le modifiche attive.
// ok=false se qualcuna non è tornata (resta salvata: si può riprovare).
func RimettiTutto(a *Ambiente, st *Stato, salva Salvatore) ([]Esito, bool) {
	ids := st.Attive()
	var out []Esito
	tutto := true
	for i := len(ids) - 1; i >= 0; i-- {
		e := Rimetti(ids[i], a, st, salva)
		if e.Stato == VoceErrore {
			tutto = false
		}
		out = append(out, e)
	}
	return out, tutto
}
