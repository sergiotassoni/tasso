// Tasso Zip - comprime ed estrae i tuoi file.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

package main

import "strings"

// variabiliWebView2 (giro 3, Z4, come rendiSicuro di Tasso PDF): i nomi delle variabili
// d'ambiente WEBVIEW2_* (per esempio WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS con
// --remote-debugging-port, o WEBVIEW2_BROWSER_EXECUTABLE_FOLDER): all'avvio si tolgono, così
// nessuno può cambiare da fuori la finestra di Tasso Zip, che ha le funzioni del programma
// collegate. Il nome si confronta senza badare a maiuscole (in Windows sono uguali).
func variabiliWebView2(ambiente []string) []string {
	var out []string
	for _, kv := range ambiente {
		if i := strings.IndexByte(kv, '='); i > 0 && strings.HasPrefix(strings.ToUpper(kv[:i]), "WEBVIEW2_") {
			out = append(out, kv[:i])
		}
	}
	return out
}
