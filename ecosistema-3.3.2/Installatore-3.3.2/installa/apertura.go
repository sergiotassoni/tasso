package installa

import (
	"path/filepath"
	"strings"
)

// Apertura senza la domanda di Windows (attività \Tasso\Apri Tasso <SID>).
//
// Decisione di Sergio (3/12): l'installatore, anche con /S, NON crea più l'attività da solo. La
// domanda "Vuoi che Tasso si apra subito, senza la domanda di Windows ogni volta?" la fa Tasso alla
// prima apertura. Se l'attività c'è già (scelta prima, o messa da una versione di prima) non si
// toglie in silenzio: l'installatore la fa solo rinnovare da Tasso (--prepara-apertura), così punta
// al Tasso.exe nuovo; poi è Tasso a chiedere o a rispettare la scelta salvata.

// NomeAttivitaApri: il nome dell'attività dell'utente sid, uguale a apertura.NomeAttivitaPer di Tasso.
func NomeAttivitaApri(sid string) string { return "Apri Tasso " + sid }

// FileAttivitaApri: il file dell'attività nell'Utilità di pianificazione
// (%SystemRoot%\System32\Tasks\Tasso\Apri Tasso <SID>). "" se il SID non è valido.
func FileAttivitaApri(sistema32, sid string) string {
	if sistema32 == "" || !sidTesto(sid) {
		return ""
	}
	return filepath.Join(sistema32, "Tasks", "Tasso", NomeAttivitaApri(sid))
}

// AttivitaApriGiaPresente: true solo se l'attività dell'utente sid c'è già. Solo allora
// l'installatore la fa rinnovare; se non c'è (o non si sa) non la crea.
func AttivitaApriGiaPresente(sistema32, sid string, esiste func(string) bool) bool {
	f := FileAttivitaApri(sistema32, sid)
	return f != "" && esiste != nil && esiste(f)
}

// sidTesto: S-1-... con solo cifre e trattini (come apertura.SidValido di Tasso).
func sidTesto(s string) bool {
	if len(s) < 5 || len(s) > 184 || !strings.HasPrefix(s, "S-1-") {
		return false
	}
	for _, c := range s[4:] {
		if (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}
