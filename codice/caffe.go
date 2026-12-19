//go:build windows

package main

import (
	"strings"
	"time"

	webview2 "github.com/jchv/go-webview2"

	"tasso/promemoria"
)

// 3.3.2: tasto "Offrimi un caffè ☕" in Info (donazioni: Tasso resta gratis per tutti).
// KOFI_URL è la pagina delle donazioni (es. https://ko-fi.com/...). Vuota: il tasto non si vede.
// Si apre solo questo indirizzo, fisso qui nel programma: la pagina non può chiedere di aprirne altri.
const KOFI_URL = "https://ko-fi.com/tassopc"

// caffeURL: l'indirizzo delle donazioni, solo se è un https:// valido.
func caffeURL() string {
	u := strings.TrimSpace(KOFI_URL)
	if !strings.HasPrefix(u, "https://") || strings.ContainsAny(u, "\"\r\n\\ ") {
		return ""
	}
	return u
}

// caffeDaMostrare (3.3.2, Sergio): il promemoria gentile si può mostrare adesso. La pagina lo chiede
// solo quando la finestra di Tasso si vede (aperta dall'utente). Mai con un gioco aperto, con una
// finestra a schermo intero davanti, durante pulizie, Ottimizza o aggiornamenti; mai nei primi 7
// giorni dopo l'installazione o l'aggiornamento; al massimo ogni 2 mesi; mai dopo "Non mostrarlo più".
func caffeDaMostrare() bool {
	if caffeURL() == "" {
		return false
	}
	dateFutureSistemate() // G6-05: date nel futuro = oggi (voto.go)
	setMu.Lock()
	ultimo, dal, mai, voto := settings.CaffeUltimo, settings.NovitaPatchDal, settings.CaffeMai, settings.VotoUltimo
	setMu.Unlock()
	if !promemoria.Dovuto(ultimo, dal, mai, time.Now()) {
		return false
	}
	if voto == promemoria.Oggi(time.Now()) { // 3.3.2: oggi si è già chiesto il voto (voto.go)
		return false
	}
	// 3.3.3: anche con il Boost acceso (senza partita in corso): stai per giocare, niente promemoria
	if giocoAperto() || boostAccesoAdesso() || primoPianoSchermoIntero() || ottInCorso.Load() || lavoroCheBlocca() {
		return false
	}
	if st := dkStatoNotifiche(); st == 3 || st == 4 { // gioco a schermo intero, presentazione
		return false
	}
	return true
}

// caffeRisposta: la scelta nella finestrella ("offri", "dopo", "mai"). Ogni scelta segna la data
// (il prossimo tra 2 mesi); "mai" lo spegne per sempre; "offri" apre la pagina delle donazioni.
func caffeRisposta(scelta string) string {
	if scelta != "offri" && scelta != "dopo" && scelta != "mai" {
		return "no"
	}
	ok := updateSettings(func(s *Settings) {
		s.CaffeUltimo = promemoria.Oggi(time.Now())
		if scelta == "mai" {
			s.CaffeMai = true
		}
	})
	if scelta == "offri" {
		if u := caffeURL(); u != "" {
			openURL(u)
		}
	}
	if !ok {
		return trGo(msgSalvaImpossibile)
	}
	return "ok"
}

func bindCaffe(w webview2.WebView) {
	_ = w.Bind("goCaffePromemoria", func() bool { return caffeDaMostrare() })
	_ = w.Bind("goCaffeRisposta", func(scelta string) string { return caffeRisposta(scelta) })
	// la pagina chiede se mostrare il tasto
	_ = w.Bind("goCaffeC", func() bool { return caffeURL() != "" })
	// apre la pagina delle donazioni nel browser, come gli altri link (da utente normale)
	_ = w.Bind("goCaffe", func() string {
		if u := caffeURL(); u != "" {
			openURL(u)
			return "ok"
		}
		return "no"
	})
}
