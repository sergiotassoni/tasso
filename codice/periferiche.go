package main

// 3.3.2: "Una periferica non va" prova a sistemarla da sola e i driver nuovi di Windows Update nel
// riquadro "Aggiornamenti dei programmi". La logica sta in perif/ (provata anche su Linux).

import (
	"time"

	"tasso/perif"
)

// devicesScript: lo script del passaggio "devices" (steps.go).
func devicesScript() string { return perif.DevicesScript() }

// pagineDriver: le pagine che i pulsanti dei driver possono aprire (goOpenWin "driver_..."),
// indirizzi fissi di perif, nella lingua di Tasso dove il sito ce l'ha (sitoInLingua).
func pagineDriver() map[string]string {
	m := perif.Pagine()
	for k, u := range m {
		m[k] = sitoInLingua(u)
	}
	return m
}

// driverAggList: la ricerca dei driver nuovi su Windows Update, solo lettura, al massimo 3 minuti.
// Nomi e produttori vanno alla pagina senza traduzione (emitRaw): sono nomi veri, non frasi di Tasso.
func driverAggList() {
	r := runPS(perif.AggScript, 3*time.Minute, nil)
	emitRaw("onDriverAgg", perif.LeggiAgg(r.JSON))
}

// perifGuida: i dati della mini guida per le periferiche che non vanno (perif/guida.go). id non vuoto =
// "Ricontrolla" di quella periferica: prima Windows cerca i driver (pnputil /scan-devices).
func perifGuida(id string) {
	if id != "" && !devInstRe.MatchString(id) {
		id = ""
	}
	r := runPSArgs(perif.GuidaScript, map[string]interface{}{"id": id}, 2*time.Minute, nil)
	emitRaw("onPerifGuida", map[string]interface{}{"guida": perif.LeggiGuida(r.JSON), "id": id})
}
