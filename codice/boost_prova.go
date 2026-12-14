package main

// "Test Boost" (3.3.2): con il gioco aperto misura 60 secondi SENZA Boost e 60 secondi CON il Boost
// (dopo l'accensione scarta i primi 10 secondi: il tempo che priorità e memoria si sistemino),
// con lo stesso misuratore di FPS di sempre (PresentMon, fpsMeasure in boost.go), e mostra il confronto
// onesto (fpsCompare con boostpiu.Giudizio, giro 9: tra -10% e +5% "Nessuna differenza misurabile";
// i numeri veri nei "Dettagli" della finestra). Serve al collaudo sul PC
// vero. Alla fine il Boost resta acceso: si spegne con "Rimetti com'era" o da solo. Se il test si
// annulla, il Boost torna com'era prima del test; il Boost automatico e la scheda video non si toccano.

import (
	"context"
	"strings"
	"sync"
	"time"

	"tasso/aspettagioco"
	"tasso/boostpiu"
)

// Tempi del Test Boost (decisi con Sergio): 60 s per misura, 10 s per tornare nel gioco prima della
// prima misura e 10 s di riscaldamento scartati dopo l'accensione del Boost. In tutto circa 2 minuti e mezzo.
const (
	provaSecondi       = 60
	provaAttesa        = 10
	provaRiscaldamento = 10
)

// provaAnnullata: la frase per un test fermato perché il gioco si è chiuso o non era più davanti.
const provaAnnullata = "Test annullato: il gioco si è chiuso o non è più davanti. Riapri il gioco, tienilo davanti per tutto il test e riprova."

// msgProvaTrovato: il gioco è tornato davanti dopo l'attesa: parte il test (10 s e poi la misura).
const msgProvaTrovato = "Gioco trovato. Test Boost: dura circa 2 minuti e mezzo. Resta in gioco e gioca normalmente, sempre nella stessa zona: fra 10 secondi misuro 60 secondi SENZA Boost. Un bip quando inizio, due quando ho finito."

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
	if attivo {
		boostProvaManda("spengo", "Spengo il Boost per la misura senza Boost. Boost automatico e scheda video scelta restano come li hai messi.", nil)
		msgs := boostOffOpt(false, true)
		emit("onBoost", map[string]interface{}{"msgs": msgs, "state": boostInfo()})
		provaAspetta(ctx, 5*time.Second)
	}
	if fermato() {
		return
	}
	senzaMsg := "Test Boost: dura circa 2 minuti e mezzo. Torna nel gioco entro 10 secondi, resta in gioco e gioca normalmente, sempre nella stessa zona: misuro 60 secondi SENZA Boost. Un bip quando inizio, due quando ho finito."
	if aspettato { // sei già nel gioco: la frase senza il ritorno nel gioco
		senzaMsg = msgProvaTrovato
	}
	boostProvaManda("senza", senzaMsg, map[string]interface{}{"attesa": provaAttesa, "durata": provaSecondi})
	senza, err := fpsMeasureCtx(ctx, provaAttesa, provaSecondi, false, true, gioco)
	if fermato() {
		return
	}
	if err != nil {
		boostProvaManda("errore", provaErrore(err, gioco), nil)
		return
	}
	if provaToccata(false) { // giro 10 (G10-04): la misura SENZA è stata fatta con il Boost acceso
		toccata = true
		boostProvaManda("errore", boostpiu.MsgProvaToccata, nil)
		return
	}
	if !strings.EqualFold(safeName(runningGame()), gioco) {
		boostProvaManda("errore", provaAnnullata, nil)
		return
	}
	// G11-01: prima di accendere, Tasso deve essere acceso, in Gaming e il test non fermato.
	if m, puo := provaPuoAccendere(toccata); !puo {
		boostProvaManda("errore", m, nil)
		return
	}
	boostProvaManda("accendo", "Accendo il Boost: resta nel gioco.", nil)
	msgs, ok := boostOnOK()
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
	if !strings.EqualFold(safeName(runningGame()), gioco) {
		boostProvaManda("errore", provaAnnullata, nil)
		return
	}
	// I primi 10 secondi dopo l'accensione non contano (riscaldamento): fpsMeasure aspetta prima di misurare.
	boostProvaManda("con", "Boost acceso. Aspetto 10 secondi che si sistemi, poi misuro 60 secondi CON il Boost: resta in gioco e continua a giocare nella stessa zona.",
		map[string]interface{}{"attesa": provaRiscaldamento, "durata": provaSecondi})
	con, err := fpsMeasureCtx(ctx, provaRiscaldamento, provaSecondi, true, true, gioco)
	if fermato() {
		return
	}
	if err != nil {
		boostProvaManda("errore", provaErrore(err, gioco), nil)
		return
	}
	if provaToccata(true) { // giro 10 (G10-04): durante la misura CON il Boost è stato spento
		toccata = true
		boostProvaManda("errore", boostpiu.MsgProvaToccata, nil)
		return
	}
	finito = true
	boostProvaManda("fine", "", map[string]interface{}{
		"senza": senza, "con": con, "compare": fpsCompare(senza, con),
		"nota": "Alcune regolazioni del Boost (giochi in finestra, registrazione in background) valgono solo dal prossimo avvio del gioco: per vederle tutte, riapri il gioco e rifai il test. Il Boost resta acceso.",
	})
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
