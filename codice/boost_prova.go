package main

// "Test Boost" (3.3.2, rifatto nella 3.3.3 per P24 e P91): con il gioco aperto misura 4 giri da 45 secondi,
// SENZA, CON, SENZA, CON il Boost (dopo ogni cambio un'attesa scartata), con lo stesso misuratore di FPS di
// sempre (PresentMon, fpsMeasureCtx in boost.go), e dà un giudizio onesto (boostpiu.GiudizioGiri): stima che
// annulla la deriva, soglia uguale nei due sensi legata al rumore, prima i cali e gli scatti, "rifallo" se
// il gioco è cambiato troppo; i numeri veri nei "Dettagli" della finestra. Durante i giri il Boost tocca
// solo le parti che valgono subito. MAI MENO FPS (P91): se con il Boost va peggio, Tasso lo spegne e non
// lo accende più con quel gioco (finché non rifai il test). Se no il Boost resta acceso: si spegne con
// "Rimetti com'era" o da solo. Se il test si annulla, il Boost torna com'era prima del test; il Boost
// automatico e la scheda video non si toccano.

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"tasso/aspettagioco"
	"tasso/boostpiu"
)

// Tempi del Test Boost. 3.3.3 (P24, E7 M1): 4 giri da 45 s (senza, con, senza, con) e un'attesa scartata
// dopo ogni cambio: 15 s dopo l'accensione, 30 s dopo uno spegnimento (riapre programmi, riaccende la
// ricerca), 45 s se all'inizio il Boost era acceso. 10 s per tornare nel gioco prima del primo giro.
// In tutto circa 4 minuti.
const (
	provaSecondi       = 45
	provaAttesa        = 10
	provaRiscaldamento = 15
	provaCalmaGiro     = 30
	provaCalma         = 45
	provaFotogrammiMin = 1000 // un giro vale solo con almeno 1000 fotogrammi
)

// provaAnnullata: la frase per un test fermato perché il gioco si è chiuso o non era più davanti.
const provaAnnullata = "Test annullato: il gioco si è chiuso o non è più davanti. Riapri il gioco, tienilo davanti per tutto il test e riprova."

// msgProvaTrovato: il gioco è tornato davanti dopo l'attesa: parte il test (minuti, attesa, secondi di misura).
const msgProvaTrovato = "Gioco trovato. Test Boost: dura circa %d minuti. Resta in gioco e gioca normalmente, sempre nella stessa zona: fra %d secondi misuro %d secondi SENZA Boost (giro 1 di 4). Un bip quando inizia ogni misura, due quando finisce."

// provaFerma: durante l'attesa del gioco Tasso è stato spento o messo in Ufficio: niente test.
func provaFerma() bool {
	setMu.Lock()
	defer setMu.Unlock()
	return settings.Paused || settings.Profile == "ufficio"
}

// Giro 11 (G11-01): "Rimetti tutto com'era", Togli Tasso, il passaggio a Ufficio e lo spegnimento di Tasso
// fermano SUBITO il Test Boost (anche a metà misura: PresentMon si chiude), e il test non riaccende più il
// Boost. provaFermoAttivo è il motivo (il primo che arriva); provaFermaCtx ferma attese e misure.
var (
	provaStatoMu     sync.Mutex
	provaFermoAttivo boostpiu.ProvaFermo
	provaFermaCtx    context.CancelFunc // nil = nessun Test Boost in corso
)

// provaInterrompi: ferma il Test Boost in corso (se non c'è, non fa niente).
func provaInterrompi(f boostpiu.ProvaFermo) {
	provaStatoMu.Lock()
	defer provaStatoMu.Unlock()
	if provaFermaCtx == nil || f == boostpiu.ProvaLibera {
		return
	}
	if provaFermoAttivo == boostpiu.ProvaLibera {
		provaFermoAttivo = f
	}
	provaFermaCtx()
}

// Chi ferma il Test Boost da fuori (restore.go, uninstall.go, main.go lookChanged, settings.go setPaused).
func provaFermaPerRimettiTutto() { provaInterrompi(boostpiu.FermoRimettiTutto) }
func provaFermaPerTogliTasso()   { provaInterrompi(boostpiu.FermoTogliTasso) }
func provaFermaPerUfficio()      { provaInterrompi(boostpiu.FermoUfficio) }
func provaFermaPerSpento()       { provaInterrompi(boostpiu.FermoSpento) }

// provaFermoOra: il motivo per cui il test è fermo (ProvaLibera = può andare avanti). Guarda anche le
// impostazioni: Tasso spento o in Ufficio fermano il test anche se ci si è arrivati da una strada che
// non chiama provaInterrompi.
func provaFermoOra() boostpiu.ProvaFermo {
	setMu.Lock()
	paused, ufficio := settings.Paused, settings.Profile == "ufficio"
	setMu.Unlock()
	switch {
	case ufficio:
		provaInterrompi(boostpiu.FermoUfficio)
	case paused:
		provaInterrompi(boostpiu.FermoSpento)
	}
	provaStatoMu.Lock()
	defer provaStatoMu.Unlock()
	return provaFermoAttivo
}

// provaPuoAccendere (G11-01): da chiamare prima di OGNI accensione del Boost fatta dal test. Sì solo
// se nessuno ha fermato il test, Tasso è acceso e in Gaming e (toccata=false) nessuno ha toccato il
// Boost. Altrimenti la frase da mostrare.
func provaPuoAccendere(toccata bool) (string, bool) {
	f := provaFermoOra()
	setMu.Lock()
	paused, ufficio := settings.Paused, settings.Profile == "ufficio"
	setMu.Unlock()
	if boostpiu.ProvaPuoAccendere(f, paused, ufficio, toccata) {
		return "", true
	}
	if m := boostpiu.MsgProvaFermo(f); m != "" {
		return m, false
	}
	if toccata {
		return boostpiu.MsgProvaToccata, false
	}
	return provaNonTornato("", true), false
}

// provaAspetta: aspetta d secondi, o meno se il test viene fermato (false = fermato).
func provaAspetta(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// provaNonTornato: la frase quando il gioco non è tornato davanti nei 20 secondi.
func provaNonTornato(alClic string, fermo bool) string {
	switch {
	case fermo:
		return "Test annullato: Tasso è spento o in modalità Ufficio."
	case alClic != "":
		return "Non ti ho visto tornare nel gioco in 20 secondi. Premi di nuovo Test Boost e torna subito nel gioco."
	}
	return "Non ho trovato il gioco in 20 secondi. Apri il gioco, poi premi di nuovo Test Boost e torna subito nel gioco."
}

// provaErrore: l'errore di una misura detto come test annullato (gioco chiuso, in secondo piano...).
func provaErrore(err error, gioco string) string {
	if safeName(runningGame()) == "" || !strings.EqualFold(safeName(runningGame()), gioco) {
		return provaAnnullata
	}
	return "Test annullato: " + err.Error()
}

// boostProvaBlocca (giro 10, G10-04): la frase per i pulsanti Boost e "Rimetti com'era" (finestra,
// isola, menu dell'icona, telefono) mentre il Test Boost è in corso; "" = si può.
func boostProvaBlocca() string { return boostpiu.ProvaBlocca(boostTestInCorso.Load()) }

// provaToccata (G10-04): dopo una misura il Boost non è più come lo vuole il test (qualcosa l'ha
// acceso o spento: per esempio "Rimetti tutto com'era" o il passaggio a Ufficio).
func provaToccata(con bool) bool {
	bMu.Lock()
	mano, partita := loadBoost().On, bGame != ""
	bMu.Unlock()
	return boostpiu.ProvaToccata(con, mano, partita)
}

// boostProvaManda: un passo del test per la finestra (fase, frase e dati).
func boostProvaManda(fase, msg string, extra map[string]interface{}) {
	m := map[string]interface{}{"fase": fase, "msg": msg}
	for k, v := range extra {
		m[k] = v
	}
	emit("onBoostTest", m)
}

// boostProva: il test vero (parte da goBoostTest, un test alla volta).
func boostProva() {
	if !boostTestInCorso.CompareAndSwap(false, true) {
		boostProvaManda("errore", "C'è già una misura in corso.", nil)
		return
	}
	defer boostTestInCorso.Store(false)
	// G11-01: da qui "Rimetti tutto com'era", Togli Tasso, Ufficio e Tasso spento fermano subito il test.
	ctx, fermaTutto := context.WithCancel(context.Background())
	provaStatoMu.Lock()
	provaFermoAttivo, provaFermaCtx = boostpiu.ProvaLibera, fermaTutto
	provaStatoMu.Unlock()
	defer func() {
		provaStatoMu.Lock()
		provaFermaCtx = nil
		provaStatoMu.Unlock()
		fermaTutto()
	}()
	// guardia: Ufficio o Tasso spento arrivati da qualunque strada (anche senza provaInterrompi)
	go func() {
		defer guard("boost_prova.go:guardia")
		for provaAspetta(ctx, 500*time.Millisecond) {
			provaFermoOra()
		}
	}()
	setMu.Lock()
	paused, ufficio := settings.Paused, settings.Profile == "ufficio"
	setMu.Unlock()
	switch {
	case paused:
		boostProvaManda("errore", "Tasso è spento: riaccendilo per usare il Boost.", nil)
		return
	case ufficio:
		boostProvaManda("errore", "In modalità Ufficio il Boost è spento.", nil)
		return
	}
	// 3.3.2 (giro 9, LoL di Sergio): premi Test Boost in Tasso, quindi davanti c'è Tasso e un gioco a
	// schermo intero lasciato con Alt+Tab è ridotto a icona (o nascosto). Prima Tasso diceva "Apri prima
	// il gioco"; adesso lo riconosce anche così (giocoAlClic) e, se il gioco non è davanti, aspetta 20
	// secondi che torni nel gioco (aspettaGiocoDavanti). La misura parte solo con il gioco davanti.
	alClic := safeName(giocoAlClic())
	aspettato := false
	davanti := aspettaGiocoDavanti(func(m string) {
		aspettato = true
		boostProvaManda("aspetto", m, map[string]interface{}{"aspetta": aspettagioco.Secondi})
	}, func() bool { return provaFermoOra() != boostpiu.ProvaLibera })
	gioco := safeName(davanti)
	if m := boostpiu.MsgProvaFermo(provaFermoOra()); m != "" { // fermato durante l'attesa del gioco
		boostProvaManda("errore", m, nil)
		return
	}
	if gioco == "" && strings.TrimSpace(davanti) != "" { // 3.3.5: nome tutto cinese o giapponese: safeName dà ""
		boostProvaManda("errore", "Il programma di questo gioco ha un nome che il Test Boost non sa misurare. Il Boost funziona lo stesso.", nil)
		return
	}
	if gioco == "" {
		boostProvaManda("errore", provaNonTornato(alClic, provaFerma()), nil)
		return
	}
	// La misura senza Boost deve essere davvero senza: se il Boost è acceso lo spengo prima.
	// giro 2 (N-01): NON come "Rimetti com'era" (spegneva per sempre il Boost automatico e rimetteva la
	// scheda video scelta con "Sistemalo"), ma come passando a Ufficio: Boost automatico, scheda video e
	// regolazioni restano come le hai messe. Durante il test il Boost automatico salta questo gioco (bSkip);
	// alla fine Tasso torna a guardarlo. Se il test si annulla, il Boost torna com'era prima del test (N-09).
	bMu.Lock()
	st0 := loadBoost()
	prima := boostpiu.ProvaPrima{Mano: st0.On, Partita: bGame != ""}
	attivo := st0.On || bGame != "" || len(bClosed) > 0 || st0.PrevMode != "" || st0.Mouse != nil || boostPiuDaRimettere(st0)
	saltoPrima := bSkip
	bSkip = gioco
	bMu.Unlock()
	finito := false
	toccata := false // G11-01: qualcuno ha toccato il Boost durante il test: il test non lo riaccende più
	defer func() {
		bMu.Lock()
		if strings.EqualFold(bSkip, gioco) {
			bSkip = saltoPrima
		}
		bMu.Unlock()
		if !finito {
			provaRimetti(prima, toccata)
		}
	}()
	// fermato: la frase del motivo (il defer sopra lascia il Boost spento, mai riacceso)
	fermato := func() bool {
		m := boostpiu.MsgProvaFermo(provaFermoOra())
		if m != "" {
			boostProvaManda("errore", m, nil)
		}
		return m != ""
	}
	// P24 (E7-3): una misura automatica del Boost in corso si ferma (e non entra nella cronologia)
	fermaMisuraAuto()
	attesa0 := provaAttesa
	if attivo {
		// P24 (E7-1): spegnere il Boost riapre programmi e riaccende la ricerca: il PC lavora di più per un
		// po'. Aspetto che si calmi, se no la misura "senza" pende a favore del Boost.
		attesa0 = provaCalma
		boostProvaManda("spengo", "Spengo il Boost per la misura senza Boost. Boost automatico e scheda video scelta restano come li hai messi.", nil)
		msgs := boostOffProva()
		emit("onBoost", map[string]interface{}{"msgs": msgs, "state": boostInfo()})
	}
	// la misura automatica fermata libera il misuratore in un attimo: la aspetto (al massimo 5 s)
	for n := 0; n < 50; n++ {
		if fpsMu.TryLock() {
			fpsMu.Unlock()
			break
		}
		if !provaAspetta(ctx, 100*time.Millisecond) {
			break
		}
	}
	if fermato() {
		return
	}
	// P24 (E7 M1): 4 giri alternati S1 C1 S2 C2, con un'attesa scartata dopo ogni cambio.
	giri := []struct {
		con    bool
		attesa int
		msg    string
	}{
		{false, attesa0, ""},
		{true, provaRiscaldamento, "Boost acceso. Aspetto %d secondi che si sistemi, poi misuro %d secondi CON il Boost (giro 2 di 4): resta in gioco, sempre nella stessa zona."},
		{false, provaCalmaGiro, "Boost spento. Aspetto %d secondi che il PC si calmi, poi misuro %d secondi SENZA Boost (giro 3 di 4): resta in gioco, sempre nella stessa zona."},
		{true, provaRiscaldamento, "Boost acceso. Aspetto %d secondi che si sistemi, poi misuro %d secondi CON il Boost (giro 4 di 4): resta in gioco, sempre nella stessa zona."},
	}
	var misure [4]*fpsResult
	for n, g := range giri {
		msg := fmt.Sprintf(g.msg, g.attesa, provaSecondi)
		switch {
		case n == 0:
			msg = fmt.Sprintf("Test Boost: dura circa %d minuti. Torna nel gioco, resta in gioco e gioca normalmente, sempre nella stessa zona. Fra %d secondi misuro %d secondi SENZA Boost (giro 1 di 4). Un bip quando inizia ogni misura, due quando finisce.", provaMinuti(attesa0), g.attesa, provaSecondi)
			if aspettato { // sei già nel gioco: la frase senza il ritorno nel gioco
				msg = fmt.Sprintf(msgProvaTrovato, provaMinuti(attesa0), g.attesa, provaSecondi)
			}
		case g.con:
			// G11-01: prima di accendere, Tasso deve essere acceso, in Gaming e il test non fermato.
			if m, puo := provaPuoAccendere(toccata); !puo {
				boostProvaManda("errore", m, nil)
				return
			}
			boostProvaManda("accendo", "Accendo il Boost: resta nel gioco.", nil)
			msgs, ok := boostOnProva()
			emit("onBoost", map[string]interface{}{"msgs": msgs, "state": boostInfo()})
			if fermato() { // fermato proprio mentre si accendeva: il defer lo rispegne
				return
			}
			if !ok {
				m := "Non sono riuscito ad accendere il Boost."
				if len(msgs) > 0 {
					m = msgs[0]
				}
				boostProvaManda("errore", m, nil)
				return
			}
		default:
			boostProvaManda("spengo", "Spengo il Boost per la misura senza Boost: resta nel gioco.", nil)
			msgs := boostOffProva()
			emit("onBoost", map[string]interface{}{"msgs": msgs, "state": boostInfo()})
			if fermato() {
				return
			}
		}
		if !strings.EqualFold(safeName(runningGame()), gioco) {
			boostProvaManda("errore", provaAnnullata, nil)
			return
		}
		fase := "senza"
		if g.con {
			fase = "con"
		}
		boostProvaManda(fase, msg, map[string]interface{}{"attesa": g.attesa, "durata": provaSecondi, "giro": n + 1, "giri": len(giri)})
		r, err := fpsMeasureCtx(ctx, g.attesa, provaSecondi, g.con, true, gioco)
		if fermato() {
			return
		}
		if err != nil {
			boostProvaManda("errore", provaErrore(err, gioco), nil)
			return
		}
		if provaToccata(g.con) { // giro 10 (G10-04): durante la misura qualcuno ha acceso o spento il Boost
			toccata = true
			boostProvaManda("errore", boostpiu.MsgProvaToccata, nil)
			return
		}
		if r.Frames < provaFotogrammiMin { // E7 M1: un giro vale solo con abbastanza fotogrammi
			boostProvaManda("errore", "Test annullato: il gioco ha dato troppo pochi fotogrammi per una misura sicura. Riprova restando in partita (non nei menu o nei caricamenti).", nil)
			return
		}
		misure[n] = r
	}
	hz := misure[3].Hz
	if hz <= 0 {
		hz = misure[1].Hz
	}
	esito := boostpiu.GiudizioGiri(misuraBoost(misure[0]), misuraBoost(misure[1]), misuraBoost(misure[2]), misuraBoost(misure[3]), hz)
	finito = true
	nota := "Il Boost resta acceso. Alcune regolazioni del Boost (giochi in finestra, registrazione in background) valgono solo dal prossimo avvio del gioco."
	spento := false
	if esito.Tipo == "" { // F2-7: una misura non valida: niente giudizio vuoto, si rifà (e non si toglie il "no Boost")
		esito.Tipo, esito.Frase = boostpiu.GiudizioRifai, boostpiu.FraseRifai
	}
	switch esito.Tipo {
	case boostpiu.GiudizioNonAiuta:
		// P91 (MAI MENO FPS): con questo gioco il Boost fa andare peggio: lo spengo (rimette tutto com'era,
		// come lo spegnimento del test: Boost automatico e scheda video scelta restano) e lo ricordo per
		// questo gioco. Rifacendo il Test Boost si riprova.
		boostSegnaNoGioco(gioco, true)
		msgs := boostOffOpt(false, true)
		emit("onBoost", map[string]interface{}{"msgs": msgs, "state": boostInfo()})
		nota, spento = "", true
	case boostpiu.GiudizioRifai:
		if boostNoGioco(gioco) {
			// 3.3.5: un test di prima ha detto che qui il Boost non aiuta e questo non lo smentisce: lo spengo
			// adesso e lo dico (prima diceva "resta acceso" e dopo 10 secondi si spegneva da solo)
			msgs := boostOffOpt(false, true)
			emit("onBoost", map[string]interface{}{"msgs": msgs, "state": boostInfo()})
			nota, spento = "Con questo gioco il Boost resta spento, come aveva detto il test di prima.", true
		}
		boostProvaCompleta(gioco) // risposta onesta: non so; il Boost resta com'era prima del giudizio
	default:
		boostSegnaNoGioco(gioco, false) // il Boost non fa andare peggio: si può usare di nuovo con questo gioco
		boostProvaCompleta(gioco)
	}
	senza, con := mediaMisure(misure[0], misure[2]), mediaMisure(misure[1], misure[3])
	compare := map[string]interface{}{
		"sameGame": true, "esito": esito.Tipo, "tipo": esito.Tipo, "verdict": esito.Frase, "hz": hz, "rumore": math.Round(esito.RumoreMedia*10) / 10,
		"sopraHz":      hz > 0 && con.Avg > float64(hz),
		"effettoMedia": math.Round(esito.EffettoMedia*10) / 10, "effettoCali": math.Round(esito.EffettoCali*10) / 10,
		"rumoreMedia": math.Round(esito.RumoreMedia*10) / 10, "rumoreCali": math.Round(esito.RumoreCali*10) / 10,
		"scattiSenza": esito.ScattiSenza, "scattiCon": esito.ScattiCon,
		"dettagli": boostpiu.Dettagli(senza.Avg, con.Avg), "spento": spento,
	}
	boostProvaManda("fine", "", map[string]interface{}{
		"senza": senza, "con": con, "giri": misure, "compare": compare, "nota": nota,
	})
}

// provaMinuti: quanto dura il test, in minuti interi arrotondati (per la frase iniziale).
func provaMinuti(attesa0 int) int {
	sec := attesa0 + 2*provaRiscaldamento + provaCalmaGiro + 4*provaSecondi
	return (sec + 30) / 60
}

// mediaMisure: la media di due giri (per la riga "Senza Boost" / "Con Boost" della finestra).
func mediaMisure(a, b *fpsResult) *fpsResult {
	m := *a
	m.pid, m.path = "", ""
	m.Seconds = a.Seconds + b.Seconds
	m.Frames = a.Frames + b.Frames
	m.Avg = math.Round((a.Avg+b.Avg)/2*10) / 10
	m.Low1 = math.Round((a.Low1+b.Low1)/2*10) / 10
	m.Stutter = a.Stutter + b.Stutter
	m.StutterPM = math.Round((a.StutterPM+b.StutterPM)/2*10) / 10
	m.GpuBusy = math.Round((a.GpuBusy+b.GpuBusy)/2*10) / 10
	m.Spread = math.Round((a.Spread+b.Spread)/2*10) / 10
	return &m
}

// boostProvaCompleta: a fine test, con il Boost acceso, mette anche le parti lasciate fuori durante i
// giri (regolazioni che valgono dal prossimo avvio del gioco, mouse), così il Boost è quello di sempre.
func boostProvaCompleta(gioco string) {
	bMu.Lock()
	acceso := loadBoost().On
	bMu.Unlock()
	if !acceso {
		return
	}
	var msgs []string
	conBoostOp(func() {
		if ids := boostCmdsOn(); len(ids) > 0 {
			msgs = append(msgs, boostCmdsText(ids))
			boostSessione(func(r *boostpiu.Sessione) { r.Regolazioni = boostpiu.AggiungiNomi(r.Regolazioni, ids...) })
		}
		if m := mouseAccelOff(gioco); m != "" {
			msgs = append(msgs, m)
			boostSessione(func(r *boostpiu.Sessione) { r.Mouse = true })
		}
	})
	if len(msgs) > 0 {
		emit("onBoost", map[string]interface{}{"msgs": msgs, "state": boostInfo()})
	}
}

// provaRimetti: il Test Boost si è fermato prima della fine. Il Boost torna com'era prima del test:
// riacceso se era acceso a mano, spento se l'aveva acceso il test (il Boost automatico riprende da solo).
// Giro 11 (G11-01): MAI riacceso se qualcuno ha toccato il Boost (toccata) o ha fermato il test
// ("Rimetti tutto com'era", Togli Tasso, Ufficio, Tasso spento), e prima di riaccendere si ricontrolla
// che Tasso sia acceso e in Gaming.
func provaRimetti(prima boostpiu.ProvaPrima, toccata bool) {
	fermo := provaFermoOra()
	bMu.Lock()
	acceso := loadBoost().On
	bMu.Unlock()
	accendi, spegni := boostpiu.ProvaRimetti(prima, acceso, toccata, fermo)
	if accendi {
		if _, puo := provaPuoAccendere(toccata); !puo {
			accendi = false
		}
	}
	var msgs []string
	switch {
	case accendi:
		msgs, _ = boostOnOK()
	case spegni:
		msgs = boostOffOpt(false, true)
	default:
		return
	}
	if fermo == boostpiu.ProvaLibera { // fermato da fuori: la frase del motivo l'ha già data il test
		msgs = append([]string{"Test annullato: rimetto il Boost com'era prima del test."}, msgs...)
	}
	emit("onBoost", map[string]interface{}{"msgs": msgs, "state": boostInfo()})
}
