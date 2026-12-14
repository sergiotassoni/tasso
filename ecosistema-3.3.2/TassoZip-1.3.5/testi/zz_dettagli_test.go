package testi

import (
	"strings"
	"testing"
)

// Revisione 3.3: nessun pezzo italiano conosciuto resta nei dettagli degli errori nelle
// altre lingue.
func TestDettagliSenzaItaliano(t *testing.T) {
	esempi := []string{
		"metodo di compressione non supportato: LZMA",
		"estrazione non finita: qualche file è rimasto nella cartella (2; accesso negato)",
		"foto.jpg: il file è cambiato mentre lo comprimevo",
		"foto.jpg: un file è cambiato mentre lo comprimevo",
		"non riesco a creare la cartella di lavoro",
		"non riesco a creare il file di lavoro",
		"troppi file con lo stesso nome",
		"troppi nomi uguali",
		"errore interno del compressore 7z: x",
		"lettura dell'archivio: EOF",
		"a.zip: non è un file",
		"spazio su disco insufficiente: servono 12 MB",
		"voce diversa da quella scelta",
	}
	for _, l := range Lingue {
		if l == "it" {
			continue
		}
		for _, e := range esempi {
			d := Dettagli(l, e)
			for _, f := range frasiErrori {
				if strings.Contains(d, f.frase) {
					t.Errorf("%s: %q resta in italiano (%q)", l, d, f.frase)
				}
			}
		}
	}
	if d := Dettagli("en", "spazio su disco insufficiente: servono 12 MB"); d != "There isn't enough space on the disk: needed 12 MB" {
		t.Errorf("en: %q", d)
	}
	// in francese i megabyte sono Mo (come in Tasso), con lo spazio prima dei due punti
	if d := Dettagli("fr", "spazio su disco insufficiente: servono 12 MB"); !strings.Contains(d, "12 Mo") || strings.Contains(d, "MB") {
		t.Errorf("fr: %q", d)
	}
	if d := Dettagli("it", "troppi nomi uguali"); d != "troppi nomi uguali" {
		t.Errorf("it cambiato: %q", d)
	}
}
