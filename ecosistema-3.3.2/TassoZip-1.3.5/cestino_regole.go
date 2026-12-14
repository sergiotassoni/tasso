// Tasso Zip - comprime ed estrae i tuoi file.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

package main

import "strings"

// protettoTra: il percorso p (di Windows) è una delle cartelle vietate, o una cartella che ne
// CONTIENE una (giro 3, Z9): per esempio la cartella OneDrive quando Desktop e Documenti sono
// spostati dentro OneDrive, o la cartella dell'utente. Senza badare a maiuscole e a "\" finali.
// Tasso Zip non manda mai nel Cestino queste cartelle: OneDrive sincronizzerebbe la
// cancellazione anche nel cloud.
func protettoTra(p string, vietate []string) bool {
	norm := func(s string) string {
		s = strings.ReplaceAll(strings.TrimSpace(s), "/", `\`)
		for len(s) > 3 && strings.HasSuffix(s, `\`) {
			s = s[:len(s)-1]
		}
		return strings.ToLower(s)
	}
	p = norm(p)
	if p == "" {
		return true
	}
	for _, v := range vietate {
		v = norm(v)
		if v == "" {
			continue
		}
		if v == p || strings.HasPrefix(v, strings.TrimSuffix(p, `\`)+`\`) {
			return true
		}
	}
	return false
}
