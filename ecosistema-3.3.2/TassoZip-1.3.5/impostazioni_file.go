// Tasso Zip - comprime ed estrae i tuoi file.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

package main

// Le impostazioni scelte non si perdono (Sergio 3/12: "le impostazioni che la gente mette non si
// devono modificare con gli aggiornamenti"). Qui la parte senza Windows, con i test anche su Linux:
//   - un file salvato col Blocco note o con PowerShell (BOM UTF-8) si legge lo stesso;
//   - i campi che questa versione non conosce (scritti da una versione più nuova) restano nel file
//     quando si salva;
//   - un file che non si legge, prima di scriverci sopra, si mette da parte (.bad).

import (
	"bytes"
	"encoding/json"
	"sort"
	"strings"
)

// pulisciImpostazioni: senza BOM e senza zeri o spazi in fondo.
func pulisciImpostazioni(b []byte) []byte {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	return bytes.TrimRight(b, "\x00 \t\r\n")
}

// campiImpostazioni: i nomi dei campi che questa versione conosce (in minuscolo, come li confronta
// encoding/json).
var campiImpostazioni = []string{"lingua", "formato", "livello", "esplora", "nascosti", "menu", "doppioclic"}

// Menu del tasto destro e doppio clic all'avvio (1.3.5, Sergio 5/12 e 3/12): accesi da soli SOLO
// per chi installa Tasso Zip per la prima volta. Chi aggiorna o reinstalla tiene la sua scelta
// ("gli aggiornamenti non devono mai cambiare le impostazioni degli utenti").

// utenteNuovo: Tasso Zip non è mai stato usato su questo PC da questo utente. cartellaEsisteva:
// %LOCALAPPDATA%\Tasso Zip c'era già PRIMA di questo avvio (la crea ogni versione al primo avvio,
// e la disinstallazione senza "Togli anche i miei dati" la lascia con impostazioni.json);
// altriSegni: qualcos'altro di Tasso Zip già nel registro (menu, doppio clic, Software\Tasso\TassoZip).
func utenteNuovo(cartellaEsisteva, altriSegni bool) bool {
	return !cartellaEsisteva && !altriSegni
}

// vocePrimoAvvio decide, per una voce (menu o doppio clic), cosa fare all'avvio dell'exe installato.
//   - scelta: quella salvata in impostazioni.json (nil = mai salvata);
//   - nuovo: utenteNuovo; segno: voci-iniziali.txt c'è già (accensione iniziale già fatta);
//   - attivo: la voce è accesa adesso nel registro.
//
// accendi: accenderla adesso; salva: il valore da scrivere in impostazioni.json (nil = niente).
// Con una scelta salvata si rispetta quella: se era accesa e non c'è più (per esempio dopo una
// disinstallazione e una nuova installazione) si rimette; se era spenta non si accende mai.
func vocePrimoAvvio(scelta *bool, nuovo, segno, attivo bool) (accendi bool, salva *bool) {
	if scelta != nil {
		return *scelta && !attivo, nil
	}
	if nuovo && !segno {
		vero := true
		return !attivo, &vero
	}
	// utente di prima (o accensione iniziale già fatta): resta com'è, e lo segno come sua scelta
	ora := attivo
	return false, &ora
}

// unisciSconosciuti: il JSON nuovo (nuovo, un oggetto) con in più i campi di vecchio che questa
// versione non conosce. Se vecchio non si legge, nuovo così com'è.
func unisciSconosciuti(nuovo, vecchio []byte, conosciuti []string) []byte {
	var v map[string]json.RawMessage
	if json.Unmarshal(pulisciImpostazioni(vecchio), &v) != nil || len(v) == 0 {
		return nuovo
	}
	var extra []string
	for k := range v {
		noto := false
		for _, c := range conosciuti {
			noto = noto || strings.EqualFold(k, c)
		}
		if !noto {
			extra = append(extra, k)
		}
	}
	if len(extra) == 0 {
		return nuovo
	}
	sort.Strings(extra)
	b := bytes.TrimRight(bytes.TrimSpace(nuovo), "}")
	b = bytes.TrimRight(b, " \t\r\n")
	vuoto := bytes.HasSuffix(b, []byte("{"))
	var out bytes.Buffer
	out.Write(b)
	for i, k := range extra {
		if i > 0 || !vuoto {
			out.WriteByte(',')
		}
		kb, _ := json.Marshal(k)
		out.WriteString("\n  ")
		out.Write(kb)
		out.WriteString(": ")
		out.Write(v[k])
	}
	out.WriteString("\n}")
	var prova any
	if json.Unmarshal(out.Bytes(), &prova) != nil {
		return nuovo
	}
	return out.Bytes()
}
