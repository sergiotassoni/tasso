//go:build windows

package main

// 3.3.2 (Sergio): "Dai un voto a Tasso", tipo Discord: 3 faccine e una nota facoltativa (300 caratteri).
// Parte solo la faccina, la nota, la versione di Tasso e la lingua: niente nome, niente dati del PC.
// Va alla cassetta di Scrivici (/v1/messaggio) come "commento" con il testo che comincia con
// "[VOTO 😀]", così arriva già oggi senza cambiare la cassetta (vedi collaudo/giro1/voto.md).
// La finestrella si chiede da sola solo all'apertura della finestra, con le regole di
// promemoria.VotoDovuto; qui sotto anche gioco, Boost, schermo intero, pulizie e caffè.

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	webview2 "github.com/jchv/go-webview2"

	"tasso/promemoria"
)

const votoURL = cassettaURL + "/v1/messaggio"

var votoInvio atomic.Bool

// segnaInstallDal: mette il giorno dell'installazione se manca, è rovinato o è nel futuro
// (orologio spostato). True se l'ha cambiato (da salvare). Le altre impostazioni non si toccano.
func segnaInstallDal(s *Settings, oggi time.Time) bool {
	if d, err := time.Parse("2006-01-02", s.InstallDal); err == nil && !dataNelFuturo(d, oggi) {
		return false
	}
	s.InstallDal = promemoria.Oggi(oggi)
	return true
}

// sistemaDateFuture (giro 6, G6-05): le date di caffè, voto e novità salvate nel futuro (orologio del PC
// avanti quando si sono salvate) diventano oggi (promemoria.NonFutura), così il conto riparte da oggi
// invece di bloccare per mesi. scrivi=false: dice solo se serve. True se c'era da cambiare.
func sistemaDateFuture(s *Settings, oggi time.Time, scrivi bool) bool {
	cambiato := false
	for _, d := range []*string{&s.CaffeUltimo, &s.VotoUltimo, &s.InstallDal, &s.NovitaPatchDal, &s.NovitaDal} {
		if v, ok := promemoria.NonFutura(*d, oggi); ok {
			cambiato = true
			if scrivi {
				*d = v
			}
		}
	}
	return cambiato
}

// dateFutureSistemate: prima di decidere caffè e voto (Tasso resta aperto per giorni: l'orologio può
// essere stato rimesso giusto mentre gira). Salva solo se c'è da cambiare.
func dateFutureSistemate() {
	oggi := time.Now()
	setMu.Lock()
	serve := sistemaDateFuture(&settings, oggi, false)
	setMu.Unlock()
	if serve {
		updateSettings(func(s *Settings) { sistemaDateFuture(s, oggi, true) })
	}
}

// votoStato: le date per promemoria.VotoDovuto, lette dalle impostazioni.
func votoStato() promemoria.VotoStato {
	setMu.Lock()
	defer setMu.Unlock()
	return promemoria.VotoStato{
		Ultimo:       settings.VotoUltimo,
		Versione:     settings.VotoVersione,
		VersioneOra:  appVersion,
		VersioneDal:  settings.NovitaPatchDal,
		Installato:   settings.InstallDal,
		Caffe:        settings.CaffeUltimo,
		PrimaPulizia: settings.FeedbackAskedDay,
		Mai:          settings.VotoMai,
	}
}

// votoDaMostrare: la pagina lo chiede solo quando la finestra di Tasso si vede (aperta dall'utente).
func votoDaMostrare() bool {
	if !strings.HasPrefix(cassettaURL, "https://") {
		return false
	}
	dateFutureSistemate() // G6-05
	if !promemoria.VotoDovuto(votoStato(), time.Now()) {
		return false
	}
	// il caffè ha la precedenza: se oggi tocca a lui, il voto aspetta (mai tutti e due lo stesso giorno)
	if caffeDaMostrare() {
		return false
	}
	// giro 13 (G13-01): boostAccesoAdesso (modi_pc.go) guarda se il Boost è ACCESO; prima qui c'era
	// "bState != nil", sempre vero dopo il primo loadBoost, e la domanda del voto non compariva mai.
	if giocoAperto() || boostAccesoAdesso() || primoPianoSchermoIntero() || ottInCorso.Load() || lavoroCheBlocca() {
		return false
	}
	if st := dkStatoNotifiche(); st == 3 || st == 4 { // gioco a schermo intero, presentazione
		return false
	}
	return true
}

// votoVisto: la finestrella si è vista (o si è votato da Impostazioni): la prossima tra almeno 30
// giorni, e per questa versione non si chiede più.
func votoVisto() string {
	if !updateSettings(func(s *Settings) {
		s.VotoUltimo = promemoria.Oggi(time.Now())
		s.VotoVersione = appVersion
	}) {
		return trGo(msgSalvaImpossibile)
	}
	return "ok"
}

// votoMai: "Non chiedermelo più", per sempre (si può sempre votare da Impostazioni).
func votoMai() string {
	if !updateSettings(func(s *Settings) {
		s.VotoMai = true
		s.VotoUltimo = promemoria.Oggi(time.Now())
		s.VotoVersione = appVersion
	}) {
		return trGo(msgSalvaImpossibile)
	}
	return "ok"
}

// inviaVoto manda il voto alla cassetta. Risponde sempre con onVotoDone. Se la cassetta non
// risponde: un messaggio gentile, niente email.
func inviaVoto(faccia, nota string) {
	done := func(ok bool, msg string) {
		emit("onVotoDone", map[string]interface{}{"ok": ok, "msg": msg})
	}
	defer votoInvio.Store(false)
	body, ct, err := promemoria.VotoCorpo(faccia, nota, appVersion, curLang())
	if err != nil {
		done(false, err.Error())
		return
	}
	if !fbDayOK() {
		done(false, "Oggi hai già mandato 5 messaggi: grazie! Riprova domani.")
		return
	}
	if !strings.HasPrefix(cassettaURL, "https://") {
		done(false, "Adesso non riesco a mandare il voto. Grazie lo stesso: riprova più tardi.")
		return
	}
	req, err := http.NewRequest("POST", votoURL, bytes.NewReader(body))
	if err != nil {
		done(false, "Adesso non riesco a mandare il voto. Grazie lo stesso: riprova più tardi.")
		return
	}
	req.Header.Set("Content-Type", ct)
	req.Header.Set("User-Agent", "Tasso/"+appVersion)
	client := &http.Client{Timeout: 30 * time.Second, Transport: trasportoInternet(), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		done(false, "La cassetta di Tasso adesso non risponde. Grazie lo stesso: riprova più tardi da Impostazioni.")
		return
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode == 429 {
		done(false, "Troppi messaggi in poco tempo: riprova tra qualche minuto.")
		return
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || rispostaPagina(resp) {
		done(false, "La cassetta di Tasso adesso non risponde. Grazie lo stesso: riprova più tardi da Impostazioni.")
		return
	}
	fbCount()
	votoVisto()
	done(true, "Voto mandato. Grazie!")
}

func bindVoto(w webview2.WebView) {
	_ = w.Bind("goVotoPromemoria", func() bool { return votoDaMostrare() })
	_ = w.Bind("goVotoVisto", func() string { return votoVisto() })
	_ = w.Bind("goVotoMai", func() string { return votoMai() })
	_ = w.Bind("goRecensioneNo", func() string { return recensioneNo() })     // P63
	_ = w.Bind("goRecensioneApri", func() string { return recensioneApri() }) // P63
	_ = w.Bind("goVotoInvia", func(faccia, nota string) string {
		if !votoInvio.CompareAndSwap(false, true) {
			return "busy"
		}
		// giro 2 (N-03): come ogni goroutine, con guard (un errore non chiude Tasso); votoInvio torna
		// libero comunque (defer dentro inviaVoto) e la pagina riceve l'esito anche dopo un errore.
		go func() {
			defer guard("voto.go:invia")
			defer func() {
				if r := recover(); r != nil {
					votoInvio.Store(false)
					emit("onVotoDone", map[string]interface{}{"ok": false, "msg": "La cassetta di Tasso adesso non risponde. Grazie lo stesso: riprova più tardi da Impostazioni."})
					panic(r) // lo scrive guard nel registro degli errori
				}
			}()
			inviaVoto(faccia, nota)
		}()
		return "ok"
	})
}
