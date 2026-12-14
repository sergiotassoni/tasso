// Tasso Zip - comprime ed estrae i tuoi file.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

package testi

import (
	"regexp"
	"strings"
)

// Motivi traduce le voci "nome (codice)" degli elenchi di file saltati o rovinati: il codice
// (es. "collegamento", "percorso_non_sicuro") diventa il testo "motivo_<codice>" nella lingua.
// Le voci senza un codice conosciuto restano come sono.
func Motivi(lingua string, voci []string) []string {
	if len(voci) == 0 {
		return voci
	}
	out := make([]string, len(voci))
	for i, v := range voci {
		out[i] = v
		j := strings.LastIndex(v, " (")
		if j < 0 || !strings.HasSuffix(v, ")") {
			continue
		}
		codice := v[j+2 : len(v)-1]
		if k := "motivo_" + codice; T(lingua, k) != k {
			out[i] = v[:j] + " (" + T(lingua, k) + ")"
		}
	}
	return out
}

// ConMotivo conta le voci "nome (codice)" con uno dei codici dati (prima di Motivi, che li
// traduce): per esempio i file non estratti perché hanno una password ("con_password").
func ConMotivo(voci []string, codici ...string) int {
	n := 0
	for _, v := range voci {
		for _, c := range codici {
			if strings.HasSuffix(v, " ("+c+")") {
				n++
				break
			}
		}
	}
	return n
}

// frasiErrori: i messaggi degli errori di Tasso Zip (in italiano nel programma) e il testo
// che li spiega nella lingua scelta.
var frasiErrori = []struct{ frase, chiave string }{
	{"serve troppa memoria per aprire questo archivio", "err_memoria"},
	{"l'archivio si espanderebbe troppo (possibile zip bomb)", "err_bomba"},
	{"zip diviso in parti .z01: non supportato", "err_zip_diviso"},
	{"zip con password: non supportato", "err_zip_cifrato"},
	{"archivio rovinato o incompleto", "err_rovinato"},
	{"manca una parte dell'archivio", "err_parte_mancante"},
	{"l'archivio contiene troppi file", "err_troppe_voci"},
	{"spazio su disco insufficiente", "err_spazio"},
	{"formato non riconosciuto", "err_formato"},
	{"nessun file da comprimere", "err_niente"},
	{"non posso scrivere nella cartella", "err_permessi"},
	{"password sbagliata", "err_password_sbagliata"},
	{"serve la password", "err_password"},
	{"dati non corretti", "motivo_rovinato"},
	// Revisione 3.3: queste frasi restavano in italiano nei dettagli anche nelle altre lingue.
	{"metodo di compressione non supportato", "det_metodo"},
	{"estrazione non finita: qualche file è rimasto nella cartella", "det_meta_rimasta"},
	{"un file è cambiato mentre lo comprimevo", "det_cambiato_uno"},
	{"il file è cambiato mentre lo comprimevo", "det_cambiato"},
	{"non riesco a creare la cartella di lavoro", "det_cartella_lavoro"},
	{"non riesco a creare il file di lavoro", "det_file_lavoro"},
	{"troppi file con lo stesso nome", "det_troppi_nomi"},
	{"troppi nomi uguali", "det_troppi_nomi"},
	{"errore interno del compressore 7z", "det_interno_7z"},
	{"lettura dell'archivio", "det_lettura"},
	{"non è un file", "det_non_file"},
	{"voce diversa da quella scelta", "det_voce_diversa"},
	{": servono ", "det_servono"}, // "spazio su disco insufficiente: servono 12 MB"
}

// Dettagli traduce le parti in italiano dei dettagli di un errore (quello che resta, scritto
// dalle librerie, è tecnico e resta com'è).
func Dettagli(lingua, d string) string {
	if lingua == "it" || d == "" {
		return d
	}
	for _, f := range frasiErrori {
		if strings.Contains(d, f.frase) {
			t := strings.TrimRight(T(lingua, f.chiave), ".")
			if strings.HasPrefix(f.frase, ": ") {
				t = ": " + t + " " // la frase è un pezzo in mezzo: tengo i due punti e lo spazio
			}
			d = strings.ReplaceAll(d, f.frase, t)
		}
	}
	if lingua == "fr" {
		d = mbFrancese.ReplaceAllString(d, "$1 Mo") // in francese: Mo (mégaoctet), come in Tasso
	}
	return d
}

// mbFrancese: "12 MB" scritto dal motore (archivio/sicuro.go, archivio/memoria.go).
var mbFrancese = regexp.MustCompile(`(\d) MB\b`)
