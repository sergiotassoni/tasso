// Package wuocc decide se Windows Update sta lavorando davvero (3.3.2).
//
// Prima bastava che TrustedInstaller, TiWorker o MoUsoCoreWorker fossero accesi per saltare la
// cache di Windows Update: ma TrustedInstaller resta acceso anche quando non fa niente, e la cache
// non si puliva quasi mai. Adesso Windows è "occupato" solo se:
//   - c'è un riavvio in attesa (chiavi RebootRequired / RebootPending), oppure
//   - TiWorker.exe o MoUsoCoreWorker.exe consumano processore davvero in un breve campione.
//
// Qui c'è la parte che non dipende da Windows (gira anche su Linux: go test ./wuocc/); la misura
// vera è in wu_occupato_windows.go (pacchetto principale, dentro Tasso.exe, niente PowerShell).
package wuocc

import "time"

// Motivi: "" = libero, si può pulire.
const (
	Libero  = ""
	Lavora  = "lavora"  // TiWorker / MoUsoCoreWorker stanno lavorando
	Riavvio = "riavvio" // Windows aspetta un riavvio per finire un aggiornamento
)

// Processi di Windows Update che si misurano (TrustedInstaller da solo NON basta: è il servizio
// che li fa partire e resta acceso anche fermo).
var Processi = []string{"tiworker.exe", "mousocoreworker.exe"}

// Soglia: uso del processore (in frazione di un core) sopra il quale il processo lavora davvero.
// Fermi stanno a 0-1%; quando installano o preparano un aggiornamento salgono ben sopra il 5%.
const Soglia = 0.05

// Campione: quanto processore hanno usato fino a quel momento i processi misurati (per numero
// di processo). Misurabile = false: un processo c'è ma Tasso non può leggerlo.
type Campione struct {
	CPU        map[uint32]time.Duration
	Misurabile bool
}

// Occupato: il motivo per non toccare Windows Update, da due campioni presi a distanza durata.
// Un processo nato tra i due campioni conta per tutto il processore che ha usato. Se non si può
// misurare, per prudenza è "lavora" (come prima della 3.3.2).
func Occupato(prima, dopo Campione, durata time.Duration, riavvio bool) string {
	if riavvio {
		return Riavvio
	}
	if len(dopo.CPU) == 0 {
		return Libero // nessun processo di Windows Update acceso
	}
	if !prima.Misurabile || !dopo.Misurabile || durata <= 0 {
		return Lavora
	}
	var usato time.Duration
	for pid, t := range dopo.CPU {
		d := t - prima.CPU[pid]
		if d > 0 {
			usato += d
		}
	}
	if float64(usato)/float64(durata) >= Soglia {
		return Lavora
	}
	return Libero
}

// PassoMinimo: il passo più piccolo tra due controlli di AspettaLibero (D5).
const PassoMinimo = time.Second

// AspettaLibero: a fine pulizia, se Windows Update lavorava, aspetta che finisca guardando ogni
// passo, al massimo max. Restituisce l'ultimo motivo ("" = libero, si può riprovare).
// Un riavvio in attesa non si risolve aspettando: smette subito. stop vero = fermato dall'utente.
func AspettaLibero(controlla func() string, dorme func(time.Duration), stop func() bool, max, passo time.Duration) string {
	if passo < PassoMinimo { // collaudo 3.3.2 (D5): con passo 0 (o negativo) girava per sempre
		passo = PassoMinimo
	}
	m := controlla()
	for atteso := time.Duration(0); m == Lavora && atteso < max; atteso += passo {
		if stop != nil && stop() {
			return m
		}
		dorme(passo)
		m = controlla()
	}
	return m
}
