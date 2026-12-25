package main

// 3.3.4: "Cache di Windows Update" e "Pulizia componenti di Windows" si saltano quando Windows sta
// installando aggiornamenti o aspetta un riavvio. Tasso si segna quali ha lasciato e, quando lo riapri
// e Windows ha finito, chiede se vuoi rifarli. Non parte mai niente da solo: serve il tuo sì.

import (
	"time"
)

// daRifareWU: i passaggi lasciati e quando (Unix), in settings.json.
type daRifareWU struct {
	Passi  []string `json:"passi"`
	Quando int64    `json:"quando"`
}

// daRifarePossibili: gli unici passaggi che si possono proporre, nell'ordine della pulizia. Dal file
// delle impostazioni non si accetta nessun altro nome.
var daRifarePossibili = []string{"wu_cache", "dism_cleanup"}

// daRifareGiorni: dopo questi giorni la proposta non serve più.
const daRifareGiorni = 14

// unisciDaRifare: i passaggi da rifare dopo questa pulizia. esito: per i passaggi che ne facevano parte,
// true = lasciato perché Windows aggiornava, false = fatto (o non riuscito per un altro motivo: non si
// ripropone). Quelli che non ne facevano parte restano com'erano.
func unisciDaRifare(prima *daRifareWU, esito map[string]bool, adesso int64) *daRifareWU {
	var passi []string
	nuovo := false
	for _, id := range daRifarePossibili {
		lasciato, provato := esito[id]
		if provato && lasciato {
			passi = append(passi, id)
			nuovo = true
		} else if !provato && prima != nil {
			for _, p := range prima.Passi {
				if p == id {
					passi = append(passi, id)
					break
				}
			}
		}
	}
	if len(passi) == 0 {
		return nil
	}
	quando := adesso
	if !nuovo {
		quando = prima.Quando
	}
	return &daRifareWU{Passi: passi, Quando: quando}
}

// daRifareValidi: i passaggi da proporre adesso (nil = niente, o è passato troppo tempo).
func daRifareValidi(d *daRifareWU, adesso int64) []string {
	if d == nil || d.Quando <= 0 || adesso-d.Quando > daRifareGiorni*24*3600 {
		return nil
	}
	if u := unisciDaRifare(d, nil, adesso); u != nil {
		return u.Passi
	}
	return nil
}

// segnaDaRifare: a fine pulizia aggiorna le impostazioni; restituisce i passaggi lasciati in QUESTA
// pulizia (per la nota nel risultato).
func segnaDaRifare(esito map[string]bool) []string {
	if len(esito) == 0 {
		return nil
	}
	adesso := time.Now().Unix()
	updateSettings(func(s *Settings) { s.DaRifare = unisciDaRifare(s.DaRifare, esito, adesso) })
	if u := unisciDaRifare(nil, esito, adesso); u != nil {
		return u.Passi
	}
	return nil
}

func togliDaRifare() {
	setMu.Lock()
	c := settings.DaRifare != nil
	setMu.Unlock()
	if c {
		updateSettings(func(s *Settings) { s.DaRifare = nil })
	}
}

// chiediDaRifare: la pagina, appena aperta, chiede se c'è qualcosa da riproporre. Risponde con
// l'evento onDaRifare: passi (vuoto = niente) e aspetta (Windows sta ancora aggiornando: la pagina
// richiede più tardi). La misura dura un paio di secondi, quindi mai nel filo della finestra.
func chiediDaRifare() {
	defer guard("da_rifare.go")
	setMu.Lock()
	d := settings.DaRifare
	setMu.Unlock()
	passi := daRifareValidi(d, time.Now().Unix())
	if len(passi) == 0 {
		togliDaRifare() // scaduta o vuota
		return
	}
	if isRunning() || runningGame() != "" || windowsUpdateOccupato() != "" {
		emit("onDaRifare", map[string]interface{}{"aspetta": true})
		return
	}
	emit("onDaRifare", map[string]interface{}{"passi": passi})
}
