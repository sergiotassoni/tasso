// Tasso Zip - comprime ed estrae i tuoi file.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

package main

import (
	"encoding/json"
	"testing"
)

// Le impostazioni scelte non si perdono: BOM accettato, campi sconosciuti (di una versione più
// nuova) rimessi nel file, quelli conosciuti mai presi dal file vecchio.
func TestImpostazioniConservate(t *testing.T) {
	type imp struct {
		Lingua  string `json:"lingua,omitempty"`
		Formato string `json:"formato,omitempty"`
	}
	vecchio := []byte("\xef\xbb\xbf{\"lingua\":\"de\",\"formato\":\"7z\",\"tema\":\"scuro\",\"Esplora\":\"C:\\\\vecchia\",\"futuro\":{\"a\":[1,2]}}\r\n")
	var s imp
	if err := json.Unmarshal(pulisciImpostazioni(vecchio), &s); err != nil || s.Lingua != "de" || s.Formato != "7z" {
		t.Fatalf("file con BOM: %+v %v", s, err)
	}
	s.Formato = "zip"
	nuovo, _ := json.MarshalIndent(s, "", "  ")
	out := unisciSconosciuti(nuovo, vecchio, campiImpostazioni)
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("JSON non valido: %v\n%s", err, out)
	}
	if m["lingua"] != "de" || m["formato"] != "zip" || m["tema"] != "scuro" || m["futuro"] == nil {
		t.Fatalf("campi: %v", m)
	}
	if _, ok := m["Esplora"]; ok {
		t.Fatalf("un campo conosciuto (Esplora, maiuscole diverse) è tornato dal file vecchio: %s", out)
	}
	// file vecchio rovinato o vuoto: niente da aggiungere
	for _, v := range []string{"", "{rotto", "[]", "{}"} {
		if got := unisciSconosciuti(nuovo, []byte(v), campiImpostazioni); string(got) != string(nuovo) {
			t.Errorf("%q: %s", v, got)
		}
	}
	// oggetto nuovo vuoto
	if got := unisciSconosciuti([]byte("{}"), []byte(`{"x":1}`), campiImpostazioni); !json.Valid(got) {
		t.Errorf("oggetto vuoto: %s", got)
	}
}
