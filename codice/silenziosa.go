package main

// Modalità Silenziosa (3.3.2): oltre al piano a risparmio e al processore al 70%, spegne il turbo del
// processore (PERFBOOSTMODE) e mette in pausa la ricerca di Windows (WSearch, mai il tipo di avvio).
// Lo fanno gli script in steps.go (Set-TurboOff, Pause-Ricerca), che salvano com'era in
// HKCU\Software\Tasso\SilenziosaPrima PRIMA di cambiarlo. Ogni altra modalità lo rimette
// (Exit-Silenziosa), e anche "Rimetti com'era" e "Togli Tasso" (silenziosaRimetti).

import (
	"time"

	"golang.org/x/sys/windows/registry"

	"tasso/boostpiu"
)

const chiaveSilenziosa = `Software\Tasso\SilenziosaPrima`

// silenziosaRimettiScript: solo il ripristino della Silenziosa (turbo e ricerca), senza cambiare
// piano, notifiche o modalità.
// Giro 14 (G14-02): "rimessi com'erano" solo se turbo e ricerca sono tornati davvero (Undo-Turbo lascia
// TurboPlan e Resume-Ricerca lascia Ricerca solo se non ci sono riusciti); se il turbo non è tornato lo
// dice, invece di tacere ("Rimetti tutto com'era" e "Togli Tasso" non devono far credere che sia a posto).
var silenziosaRimettiScript = modeBase + `
$silPrima = Get-ItemProperty -Path $SilKey -ErrorAction SilentlyContinue
[void](Exit-Silenziosa)
$silDopo = Get-ItemProperty -Path $SilKey -ErrorAction SilentlyContinue
$restaTurbo = $silDopo -and $null -ne $silDopo.TurboPlan
$restaRicerca = $silDopo -and [bool]$silDopo.Ricerca
if ($restaTurbo) { Say 'Modalità Silenziosa: Windows non ha lasciato rimettere com''era il turbo del processore.' }
elseif ($silPrima -and ($null -ne $silPrima.TurboPlan -or [bool]$silPrima.Ricerca) -and -not $restaRicerca) { Say 'Modalità Silenziosa: turbo del processore e ricerca di Windows rimessi com''erano.' }
`

// silenziosaPrendeRicerca: la Silenziosa ha preso la ricerca fermata dal Boost (segnata in
// SilenziosaPrima): il Boost non deve più riaccenderla spegnendosi, la riprende la Silenziosa uscendo.
func silenziosaPrendeRicerca() {
	if v, ok := regDword(registry.CURRENT_USER, chiaveSilenziosa, "Ricerca"); !ok || v != 1 {
		return
	}
	bMu.Lock()
	defer bMu.Unlock()
	s := loadBoost()
	if s.Piu == nil || !hasStr(s.Piu.Servizi, "WSearch") {
		return
	}
	var resto []string
	for _, x := range s.Piu.Servizi {
		if x != "WSearch" {
			resto = append(resto, x)
		}
	}
	s.Piu = boostpiu.Pulisci(&boostpiu.Stato{Priorita: s.Piu.Priorita, Servizi: resto})
	saveBoost()
}

// silenziosaRimetti: "Rimetti com'era" (anche da "Togli Tasso"): turbo e ricerca come prima della
// Silenziosa, se c'è qualcosa da rimettere. Chiamare con modeMu preso.
func silenziosaRimetti() []string {
	k, err := registry.OpenKey(registry.CURRENT_USER, chiaveSilenziosa, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	k.Close()
	var msgs []string
	runPS(silenziosaRimettiScript, 2*time.Minute, func(m string) { msgs = append(msgs, m) })
	return msgs
}
