//go:build amd64

package main

// Apertura senza la domanda di Windows (attività \Tasso\Apri Tasso <SID>, apri_admin.go): decisione
// di Sergio del 3/12. Non si crea più da sola (né con l'installatore, né all'apertura di Tasso).
// Alla prima apertura la finestra chiede UNA volta: "Vuoi che Tasso si apra subito, senza la domanda
// di Windows ogni volta?" Sì = l'attività si crea (come prima); No = niente attività. Si può cambiare
// dopo dalle Impostazioni (interruttore). La risposta si salva in settings.ApriSenzaUAC.
// Chi aggiorna da una versione che l'aveva: finché non risponde l'attività resta com'è (non la tolgo
// e non la rinnovo in silenzio), e la domanda arriva anche a lui.

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	webview2 "github.com/jchv/go-webview2"

	"tasso/apertura"
)

// motivoNoApertura: "" se su questo PC l'attività si può creare (Tasso installato in Programmi, da
// amministratore, UAC acceso, stesso utente, cartella protetta), altrimenti il motivo.
func motivoNoApertura() string {
	exe, err := os.Executable()
	switch {
	case apertura.BuildCollaudo:
		return "build di prova (collaudo)"
	case err != nil || exe == "":
		return "exe sconosciuto"
	case !elevato():
		return "senza permessi"
	case !elevazioneDivisa():
		return "UAC spento o account senza doppio token: non serve"
	}
	exe = filepath.Clean(exe)
	sid := sidUtente()
	switch {
	case !apertura.SidValido(sid):
		return "utente sconosciuto"
	case !copiaInstallata(exe):
		return "non è il Tasso installato in Programmi"
	case utenteDiverso(sid):
		return "Tasso gira con un altro account"
	}
	return protettoDaAdmin(exe, sid)
}

// attivitaApriPresente: \Tasso\Apri Tasso <sid> di questo utente c'è.
func attivitaApriPresente() bool {
	sid := sidUtente()
	if !apertura.SidValido(sid) {
		return false
	}
	c := false
	conPianificatore(func(s comObj) {
		if t := prendiAttivita(s, sid); t != 0 {
			t.release()
			c = true
		}
	})
	return c
}

// attivitaApriAdmin: \Tasso\Apri Tasso <sid> c'è, è di questo utente, fa partire il Tasso installato
// ed è già registrata con i permessi più alti (RunLevel HighestAvailable). Un programma senza
// permessi da amministratore non può registrare un'attività così: solo questa si rinnova all'avvio.
func attivitaApriAdmin() bool {
	sid := sidUtente()
	exe, err := os.Executable()
	if !apertura.SidValido(sid) || err != nil || exe == "" {
		return false
	}
	exe = filepath.Clean(exe)
	ok := false
	conPianificatore(func(s comObj) {
		if t := prendiAttivita(s, sid); t != 0 {
			a, err := leggiAttivitaWin(t)
			t.release()
			ok = err == nil && a.Usabile(exe, sid) && a.Livello == "HighestAvailable"
		}
	})
	return ok
}

// togliAttivitaApri: toglie \Tasso\Apri Tasso <sid> di questo utente (le altre attività di Tasso
// restano). "" = tolta o non c'era, altrimenti il motivo.
func togliAttivitaApri() string {
	if !elevato() {
		return "senza permessi"
	}
	sid := sidUtente()
	if !apertura.SidValido(sid) {
		return "utente sconosciuto"
	}
	motivo := "Utilità di pianificazione non raggiungibile"
	conPianificatore(func(s comObj) {
		c := prendiCartella(s, apertura.CartellaAttivita)
		if c == 0 {
			motivo = "" // niente cartella \Tasso: niente attività
			return
		}
		defer c.release()
		b := nuovaBSTR(apertura.NomeAttivitaPer(sid))
		if b == 0 {
			motivo = "memoria"
			return
		}
		defer liberaBSTR(b)
		r, _, _ := syscall.SyscallN(metodo(c, 15), uintptr(c), b, 0) // ITaskFolder.DeleteTask
		if hrOK(r) || uint32(r) == 0x80070002 {                      // tolta, o non c'era
			motivo = ""
		} else {
			motivo = fmt.Sprintf("DeleteTask %#x", uint32(r))
		}
	})
	return motivo
}

// aperturaAllAvvio: in refreshScheduledTasks, al posto del vecchio "crea sempre".
func aperturaAllAvvio() {
	setMu.Lock()
	scelta := settings.ApriSenzaUAC
	setMu.Unlock()
	switch {
	case scelta == nil:
		// non ha ancora risposto: niente di nuovo e niente tolto (la domanda la fa la finestra)
	case *scelta:
		if !attivitaApriAdmin() {
			// si crea solo dal Sì nella finestra (goSetApriSenzaUAC), mai leggendo settings.json:
			// quel file lo può cambiare ogni programma dell'utente. E si rinnova solo un'attività
			// che solo un amministratore può aver registrato (vedi attivitaApriAdmin): una finta
			// con lo stesso nome, messa da un programma qualsiasi, non diventa mai quella vera.
			break
		}
		if m := preparaAttivitaApri(); m != "" {
			scriviAvvio("attività Apri Tasso: " + m) // logs\avvio.txt, per capire perché chiede i permessi
		}
	default:
		// V1 (3.3.3): senza permessi non c'è niente da togliere: niente riga in avvio.txt a ogni apertura
		if !elevato() {
			break
		}
		if m := togliAttivitaApri(); m != "" {
			scriviAvvio("attività Apri Tasso non tolta: " + m)
		}
	}
}

func bindApriSenzaUAC(w webview2.WebView) {
	// stato per la finestra: possibile (si può creare su questo PC), motivo se no, attiva (c'è adesso),
	// scelta: nil = non ha ancora risposto alla domanda
	_ = w.Bind("goApriSenzaUAC", func() map[string]interface{} {
		setMu.Lock()
		scelta := settings.ApriSenzaUAC
		setMu.Unlock()
		m := motivoNoApertura()
		out := map[string]interface{}{"possibile": m == "", "motivo": m, "attiva": attivitaApriPresente(), "scelta": nil}
		if scelta != nil {
			out["scelta"] = *scelta
		}
		return out
	})
	// on = Sì (crea l'attività) o No (la toglie). "ok" o il motivo (in italiano: la finestra lo traduce).
	// Sì si salva SOLO se l'attività c'è davvero (grande-2 MEDIO): se qui non si può creare (account
	// normale, UAC spento, Tasso non in Programmi...) la scelta resta com'era e la domanda della prima
	// apertura non risulta "già fatta". No si salva sempre (anche se l'attività non si toglie).
	_ = w.Bind("goSetApriSenzaUAC", func(on bool) string {
		if on {
			if m := preparaAttivitaApri(); m != "" {
				scriviAvvio("attività Apri Tasso: " + m)
				return "Non sono riuscito a preparare l'apertura senza domanda: Windows continuerà a chiedere il permesso."
			}
			// 3.3.3: se settings.json non si salva, in memoria torna com'era; e l'attività appena creata
			// si toglie (se prima non c'era già il Sì): la scelta non è salvata, il PC resta com'era.
			var prima *bool
			if !updateSettings(func(s *Settings) { v := true; prima, s.ApriSenzaUAC = s.ApriSenzaUAC, &v }) {
				rimettiInMemoria(func(s *Settings) { s.ApriSenzaUAC = prima })
				if prima == nil || !*prima {
					if m := togliAttivitaApri(); m != "" {
						scriviAvvio("attività Apri Tasso non tolta: " + m)
					}
				}
				return trGo(msgSalvaImpossibile)
			}
			return "ok"
		}
		var prima *bool
		salvato := updateSettings(func(s *Settings) { v := false; prima, s.ApriSenzaUAC = s.ApriSenzaUAC, &v })
		if !salvato {
			rimettiInMemoria(func(s *Settings) { s.ApriSenzaUAC = prima }) // 3.3.3: come le altre scelte
		}
		// No: l'attività si toglie comunque (meno permessi è sempre la scelta sicura)
		if m := togliAttivitaApri(); m != "" {
			scriviAvvio("attività Apri Tasso non tolta: " + m)
			return "Non sono riuscito a togliere l'attività di Windows: riprova."
		}
		if !salvato {
			return trGo(msgSalvaImpossibile)
		}
		return "ok"
	})
}
