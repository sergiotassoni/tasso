package tempcpu

import (
	"errors"
	"fmt"
)

// Giro 12 (G12-01, Sergio 11/12 17:21): l'avvio diretto con CreateProcess non poteva mai funzionare.
// Il manifest di HWiNFO64.exe dice requireAdministrator e uiAccess="true": un programma con uiAccess
// non si avvia con CreateProcess, nemmeno da un processo già amministratore (Windows risponde errore
// 740, "serve l'elevazione"). Deve passare dal servizio AppInfo di Windows: ShellExecuteEx, verbo
// "open", chiamato da Tasso che è già amministratore (niente finestra "Consenti?"). AppInfo controlla
// anche lui firma e cartella sicura (Programmi), che Tasso ha già controllato.
// Qui la parte che decide (metodo, ordine dei passi, righe del registro), senza Windows.

// Metodi di avvio (per il registro e per i test).
const (
	MetodoShellAdmin = "ShellExecuteEx da Tasso amministratore" // cartella protetta + firma controllata
	MetodoDoppioClic = "doppio clic (openUser)"                 // Windows chiede "Consenti?"
)

// MetodoAvvio: ShellExecuteEx da amministratore SOLO se ComeAvviare ha detto AvvioDiretto (Tasso
// amministratore, HWiNFO in Programmi con tutta la catena protetta) e la firma di HWiNFO è stata
// controllata adesso; in tutti gli altri casi come un doppio clic.
func MetodoAvvio(come string, firmaOk bool) string {
	if come == AvvioDiretto && firmaOk {
		return MetodoShellAdmin
	}
	return MetodoDoppioClic
}

// ErrAvvio: l'avvio diretto non è riuscito; Num è il numero dell'errore di Windows (0 se non c'è).
type ErrAvvio struct {
	Num uint32
	Err error
}

func (e *ErrAvvio) Error() string {
	if e.Err != nil {
		return e.Err.Error()
	}
	return "errore sconosciuto"
}

func (e *ErrAvvio) Unwrap() error { return e.Err }

// MotivoErrore: il motivo in parole semplici dei numeri d'errore più probabili.
func MotivoErrore(n uint32) string {
	switch n {
	case 740:
		return "Windows vuole la richiesta di permesso (programma con uiAccess)"
	case 1223:
		return "annullato"
	case 2, 3:
		return "file non trovato"
	case 5:
		return "accesso negato"
	case 32:
		return "file in uso da un altro programma"
	case 193:
		return "non è un programma valido"
	case 1155:
		return "nessun programma associato"
	}
	return ""
}

// RigaAvvioRiuscito: la riga del registro quando HWiNFO parte senza la finestra di Windows.
func RigaAvvioRiuscito(percorso string) string {
	return "HWiNFO aperto da Tasso senza richiesta di Windows (ShellExecuteEx da amministratore, cartella protetta, firma valida): " + percorso
}

// RigaAvvioNonRiuscito: la riga del registro con il numero dell'errore e il motivo, es.
// "avvio diretto di HWiNFO non riuscito (errore 740: Windows vuole la richiesta di permesso …): lo apro
// come un doppio clic".
func RigaAvvioNonRiuscito(err error) string {
	var ea *ErrAvvio
	if errors.As(err, &ea) && ea.Num != 0 {
		m := MotivoErrore(ea.Num)
		if m == "" {
			m = ea.Error()
		} else if ea.Err != nil {
			m += ", " + ea.Error()
		}
		return fmt.Sprintf("avvio diretto di HWiNFO non riuscito (errore %d: %s): lo apro come un doppio clic", ea.Num, m)
	}
	if err == nil {
		err = errors.New("errore sconosciuto")
	}
	return "avvio diretto di HWiNFO non riuscito (" + err.Error() + "): lo apro come un doppio clic"
}

// RigaFirmaNonValida: HWiNFO in una cartella protetta ma con la firma sbagliata.
const RigaFirmaNonValida = "HWiNFO in Programmi ma la firma non è quella di HWiNFO: niente avvio diretto"

// PassiAvvio: i passi veri (Windows) dell'apertura di HWiNFO, dati da chi chiama; nei test sono finti.
type PassiAvvio struct {
	Come     string                            // ComeAvviare per quell'exe, adesso
	Nome     string                            // il percorso come va scritto nel registro
	Firma    func() (libera func(), err error) // firma controllata subito prima; il file resta bloccato (sola lettura) finché non si chiama libera
	Diretto  func() (Processo, error)          // ShellExecuteEx da amministratore; errore *ErrAvvio col numero
	Utente   func() bool                       // openUser (come un doppio clic)
	Segna    func(proc Processo, diretto bool) // Tasso ricorda il processo aperto (aperto_da_tasso)
	Registro func(string)                      // il registro dei sensori
}

// AvviaHwinfo: apre HWiNFO senza la finestra di Windows se si può in modo sicuro, se no come un doppio
// clic. Il file resta bloccato dal controllo della firma fino a DOPO l'avvio diretto. modo dice com'è
// stato aperto (AvvioDiretto o AvvioUtente).
func AvviaHwinfo(p PassiAvvio) (ok bool, modo string) {
	reg := p.Registro
	if reg == nil {
		reg = func(string) {}
	}
	if p.Come == AvvioDiretto {
		libera, err := p.Firma()
		firmaOk := err == nil && libera != nil
		if MetodoAvvio(p.Come, firmaOk) == MetodoShellAdmin {
			proc, err := p.Diretto()
			libera() // solo adesso: il file è rimasto bloccato fino a dopo l'avvio
			if err == nil {
				if p.Segna != nil {
					p.Segna(proc, true)
				}
				reg(RigaAvvioRiuscito(p.Nome))
				return true, AvvioDiretto
			}
			reg(RigaAvvioNonRiuscito(err))
		} else {
			if libera != nil {
				libera()
			}
			reg(RigaFirmaNonValida)
		}
	}
	if p.Utente == nil || !p.Utente() {
		return false, AvvioUtente
	}
	if p.Segna != nil {
		p.Segna(Processo{}, false)
	}
	return true, AvvioUtente
}
