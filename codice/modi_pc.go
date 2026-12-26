package main

// Modalità del PC (3.3.2, Sergio: "un po' nascoste"): si cambiano dalla Home della finestra, dalla
// pagina Avvio del PC, da Tasso Island e dal menu dell'icona vicino all'orologio. Tutti passano da
// modoCambia: gli stessi controlli (modipc.Blocco) e la stessa setMode. Finita la modalità, la
// finestra lo sa da onModeDone, l'isola da dockModoAggiorna, il menu dell'icona legge settings.Mode
// ogni volta che si apre: lo stato è lo stesso in tutti i posti.

import (
	"os"
	"strings"
	"sync"
	"time"

	"tasso/modipc"
)

var (
	modoCorsoMu sync.Mutex
	modoCorso   string // la modalità che si sta mettendo adesso (scelta a mano), "" se nessuna
)

// riunioneModo (correzioni-4, Caccia-4 BUG-C4-01 e Ufficio-4 U4-O3): la Modalità riunione che parte o si
// spegne (pulsante, guardia a fine chiamata) e lo script di una modalità (setModeOpt) non lavorano insieme.
var riunioneModo modipc.Guardia

// riunionePrendi: il passaggio della Modalità riunione può partire ("" = sì, e poi riunioneModo.RiunioneFine);
// altrimenti il messaggio già tradotto: una modalità sta cambiando.
func riunionePrendi() string {
	if modoInCorso() != "" || !riunioneModo.RiunioneInizia() {
		return trGo(modipc.MsgInCorso)
	}
	return ""
}

// modoAspettaRiunione: lo script di una modalità aspetta (al massimo max) che la Modalità riunione abbia finito
// di partire o di spegnersi, così vede com'è davvero. true = può partire (poi riunioneModo.ModoFine).
func modoAspettaRiunione(max time.Duration) bool {
	fine := time.Now().Add(max)
	for !riunioneModo.ModoInizia() {
		if time.Now().After(fine) {
			return false
		}
		time.Sleep(100 * time.Millisecond)
	}
	return true
}

// modoLavora (correzioni-5, SB5-01): una modalità del PC si sta mettendo (a mano, dal Boost, dalla modalità
// gioco automatica, Prestazioni, Rimetti com'era) o la Modalità riunione parte/si spegne. Per "Spegni del tutto".
func modoLavora() bool {
	if modoInCorso() != "" || riunioneModo.Occupata() {
		return true
	}
	if !modeMu.TryLock() {
		return true
	}
	modeMu.Unlock()
	return false
}

// occupatoPerSpegnere: "Spegni del tutto il PC" (e spegni/riavvia dal telefono) non partono se è vero.
func occupatoPerSpegnere() bool {
	return lavoroCheBlocca() || occupatoPerRiaprire() || modoLavora()
}

// lavoriSenzaDanno: prove e letture che un riavvio può interrompere senza lasciare niente a metà.
var lavoriSenzaDanno = map[string]bool{"wifi": true, "speed": true, "ping": true, "diskmap": true, "pwned": true,
	"discord": true, "pickfolder": true, "acpick": true, "boostscan": true}

// occupatoPerRiavviare: "Riavvia" e "Riavvia adesso" dalla finestra. Meno severo di occupatoPerSpegnere: la pagina
// Salute legge da sola lo stato del PC, e quello non deve fermare il riavvio.
func occupatoPerRiavviare() bool {
	return lavoroCheBloccaTranne(lavoriSenzaDanno) || modoLavora()
}

// modoInCorso: la modalità scelta a mano che si sta mettendo adesso ("" = nessuna).
func modoInCorso() string {
	modoCorsoMu.Lock()
	defer modoCorsoMu.Unlock()
	return modoCorso
}

// modoCambia: la modalità scelta a mano (finestra, isola, menu dell'icona). "ok" = partita: l'esito
// arriva con onModeDone (finestra), con dockModoAggiorna (isola) e con fine (chi l'ha chiesta; nota =
// la frase in più già tradotta, "" se niente). Altrimenti il motivo, già tradotto, e la modalità NON cambia.
// Giro 12 (G12-02): con il Boost acceso e una modalità che non è per giocare (Normale, Film, Silenziosa)
// prima si spegne il Boost come con "Rimetti com'era" (tutto rimesso a posto), poi si mette la modalità
// scelta, e il messaggio lo dice ("Ho spento il Boost e messo la modalità Silenziosa").
func modoCambia(id string, fine func(ok bool, nota string)) string {
	modoCorsoMu.Lock()
	st := modoStato(modoCorso)
	if m := modipc.Blocco(id, st); m != "" {
		modoCorsoMu.Unlock()
		return trGo(m)
	}
	spegni := modipc.SpegniPrimaIlBoost(id, st)
	modoCorso = id
	modoCorsoMu.Unlock()
	if id != "gaming" && id != "fps" {
		modoScelte.Add(1)
	}
	modoManoSegna() // la modalità gioco automatica non la toglie più da sola in questa partita
	emit("onModeStart", map[string]interface{}{"id": id})
	dockModoAggiorna(false, "")
	go func() {
		defer guard("modi_pc.go:modoCambia")
		ok, nota := false, ""
		defer func() {
			modoCorsoMu.Lock()
			modoCorso = ""
			modoCorsoMu.Unlock()
			fatta := ""
			if ok {
				fatta = id
			}
			dockModoAggiorna(true, fatta, nota)
			if fine != nil {
				fine(ok, nota)
			}
		}()
		if spegni {
			spento, auto, msgs := modoSpegniBoost()
			if !spento {
				nota = trGo(modipc.MsgBoostNonSpento)
				emitRaw("onBoost", map[string]interface{}{"msgs": trGoLista(append(msgs, modipc.MsgBoostNonSpento)), "state": boostInfo()})
				emit("onModeDone", map[string]interface{}{"id": id, "ok": false, "msgs": []string{}, "settings": getSettings()})
				return
			}
			setMu.Lock()
			gia := settings.Mode == id // es. Normale: l'ha già rimessa lo spegnimento del Boost
			setMu.Unlock()
			ok = gia || setMode(id)
			fr := []string{}
			if ok {
				nota = strings.ReplaceAll(trGo(modipc.MsgBoostSpento), "{0}", trGo(modipc.Nome(id)))
				fr = append(fr, nota)
				if auto {
					nota += ". " + trGo(modipc.MsgBoostAutoSpento)
					fr = append(fr, modipc.MsgBoostAutoSpento)
				}
			}
			for _, m := range msgs { // quello che ha fatto lo spegnimento ("Riaperti: …", "Qualcosa non si è potuto rimettere…")
				if m != "Rimessa la modalità di prima." {
					fr = append(fr, m)
				}
			}
			emitRaw("onBoost", map[string]interface{}{"msgs": trGoLista(fr), "state": boostInfo()})
			if ok && gia {
				emit("onModeDone", map[string]interface{}{"id": id, "ok": true, "settings": getSettings()})
			}
			return
		}
		ok = setMode(id)
	}()
	return "ok"
}

// modoSpegniBoost (giro 12, G12-02): spegne il Boost come il pulsante "Rimetti com'era" (boostOff con
// explicit: anche la scheda video per i giochi e il Boost automatico) prima di una modalità che non è
// per giocare. spento = il Boost adesso è spento davvero (se qualcosa non si è potuto rimettere, lo dicono
// i messaggi di boostOff); auto = era acceso anche il Boost automatico (ora spento: il messaggio lo dice).
func modoSpegniBoost() (spento, auto bool, msgs []string) {
	bMu.Lock()
	auto = loadBoost().Auto
	bMu.Unlock()
	msgs = boostOff(true)
	bMu.Lock()
	s := loadBoost()
	spento = !s.On && bGame == ""
	bMu.Unlock()
	return spento, auto, msgs
}

// trGoLista: le frasi tradotte (trGo: anche "Riaperti: …" a pezzi). Le frasi già tradotte restano uguali.
func trGoLista(l []string) []string {
	out := make([]string, 0, len(l))
	for _, m := range l {
		out = append(out, trGo(m))
	}
	return out
}

// boostAccesoAdesso (giro 12, G12-02): il Boost è acceso a mano o c'è una partita col Boost automatico.
func boostAccesoAdesso() bool {
	bMu.Lock()
	defer bMu.Unlock()
	return loadBoost().On || bGame != ""
}

// modoStato: quello che adesso può impedire di cambiare modalità (corso: la modalità che si sta
// già mettendo, letta da chi ha preso modoCorsoMu).
func modoStato(corso string) modipc.Stato {
	setMu.Lock()
	spento, uff := settings.Paused, settings.Profile == "ufficio"
	setMu.Unlock()
	_, err := os.Stat(fileUfficio("riunione"))
	return modipc.Stato{Ufficio: uff, Spento: spento, Riunione: err == nil || riunioneModo.Riunione(), Prova: boostProvaBlocca(), InCorso: corso, Boost: boostAccesoAdesso()}
}

// modoDati: la modalità di adesso per l'isola (anche nei dati di ogni giro).
func modoDati() map[string]interface{} {
	setMu.Lock()
	m := settings.Mode
	setMu.Unlock()
	if m == "" {
		m = "normale"
	}
	return map[string]interface{}{"modo": m, "inCorso": modoInCorso()}
}

// dockModoAggiorna: l'isola ridisegna subito la modalità. finito = la modalità scelta a mano ha
// finito; fatta = quella messa davvero ("" se non è riuscita); nota (giro 12) = la frase da mostrare al
// posto di "Modalità … accesa" (es. "Ho spento il Boost e messo la modalità Silenziosa"), già tradotta.
func dockModoAggiorna(finito bool, fatta string, nota ...string) {
	d := modoDati()
	if finito {
		d["finito"] = true
		d["fatta"] = fatta
		if len(nota) > 0 && nota[0] != "" {
			d["nota"] = nota[0]
		}
	}
	dockManda("modo", d)
}
