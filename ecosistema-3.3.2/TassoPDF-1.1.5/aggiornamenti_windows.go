//go:build windows

// Tasso PDF - Copyright (C) 2026 Sergio Tassoni - GPL-3.0-or-later (vedi LICENSE).

package main

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// trovaTasso: Tasso.exe dell'ecosistema, SOLO dalla cartella scritta dall'installatore
// (HKLM\Software\Tasso\Cartella: solo gli amministratori la cambiano) e solo con la firma di
// Sergio Tassoni (giro 3, P3, come Tasso Zip). Niente più "la cartella sopra quella di Tasso
// PDF": con Tasso PDF portatile (per esempio in Download) un Tasso.exe qualsiasi scaricato lì
// sarebbe stato avviato premendo "Controlla aggiornamenti".
func trovaTasso() string {
	installato := ""
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `Software\Tasso`, registry.QUERY_VALUE|registry.WOW64_64KEY); err == nil {
		if v, _, err := k.GetStringValue("Cartella"); err == nil && strings.TrimSpace(v) != "" {
			c := filepath.Join(strings.TrimSpace(v), "Tasso.exe")
			if filepath.IsAbs(c) && !strings.HasPrefix(c, `\\`) && !strings.ContainsAny(c, "\"%&|<>^\r\n") {
				if fi, err := os.Lstat(c); err == nil && fi.Mode().IsRegular() {
					installato = filepath.Clean(c)
				}
			}
		}
		k.Close()
	}
	return tassoDaAvviare(installato, firmaDiTasso)
}

// apriTassoAggWin: "open" su Tasso.exe (Tasso chiede l'amministratore: Windows mostra la richiesta).
func apriTassoAggWin() string {
	exe := trovaTasso()
	if exe == "" {
		return "nessuno"
	}
	if shellApri("open", exe, "--controlla-aggiornamenti") != nil {
		return "errore"
	}
	return "tasso"
}

func init() { piattaforma.apriTassoAgg = apriTassoAggWin }
