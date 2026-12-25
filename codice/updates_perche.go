package main

// Assemblaggio 3.3.2 – richiesta di Sergio (12/12): in Programmi > Aggiornamenti, accanto a ogni
// programma che non si è potuto aggiornare, il PERCHÉ in parole semplici (prima era solo nel registro
// logs\aggiornamenti.txt) e il pulsante "Escludi dagli aggiornamenti" (le esclusioni ricordate di
// updates_esclusi.go: stesso elenco in settings.json).
// L'esito si ricorda solo finché Tasso resta aperto (niente file nuovi): alla ricerca dopo
// l'aggiornamento il programma rimasto nell'elenco porta con sé il motivo ("perche") e il codice.
// Questa parte non usa Windows: si prova anche su Linux.

import (
	"strings"
	"sync"
)

var (
	esitiAggMu sync.Mutex
	esitiAgg   = map[string]esitoAgg{} // chiave del programma (id in minuscolo, o "n:" + nome esatto) -> ultimo esito
)

type esitoAgg struct {
	Esito, Codice string
}

// esitiDaSpiegare: gli esiti che lasciano il programma da aggiornare (ok, gia e riavvio no: lì è fatto).
var esitiDaSpiegare = map[string]bool{"nonapplicabile": true, "impronta": true, "tecnologia": true, "inuso": true, "nonattivo": true,
	"altra": true, "riavvioprima": true, "disco": true, "rete": true, "admin": true, "lento": true, "no": true}

// chiaveDaSel: dall'argomento passato a winget (--id "X" o --name "N") la chiave della lista
// (come updKey della pagina): l'id in minuscolo, o "n:" + nome esatto.
func chiaveDaSel(sel string) string {
	sel = strings.TrimSpace(sel)
	if v, ok := strings.CutPrefix(sel, `--id "`); ok && strings.HasSuffix(v, `"`) {
		return strings.ToLower(strings.TrimSuffix(v, `"`))
	}
	if v, ok := strings.CutPrefix(sel, `--name "`); ok && strings.HasSuffix(v, `"`) {
		return "n:" + strings.TrimSuffix(v, `"`)
	}
	return ""
}

// ricordaEsitoAgg: dal REGISTRO di un programma appena provato.
func ricordaEsitoAgg(sel, esito, codice, installatore string) {
	k := chiaveDaSel(sel)
	if k == "" {
		return
	}
	if installatore != "" && esito == "no" {
		codice = installatore // l'installatore dice di più del codice generico di winget
	}
	esitiAggMu.Lock()
	defer esitiAggMu.Unlock()
	if esitiDaSpiegare[esito] {
		esitiAgg[k] = esitoAgg{esito, codice}
	} else {
		delete(esitiAgg, k)
	}
	if len(esitiAgg) > 500 { // non succede (un elenco di winget): limite per sicurezza
		esitiAgg = map[string]esitoAgg{}
	}
}

// aggiungiPercheAgg: mette "perche" e "codice" nei programmi dell'elenco nuovo che l'ultima volta non
// si sono aggiornati, e dimentica quelli che non ci sono più (aggiornati in un altro modo, tolti...).
func aggiungiPercheAgg(items []interface{}) {
	esitiAggMu.Lock()
	defer esitiAggMu.Unlock()
	visti := map[string]bool{}
	for _, x := range items {
		v, ok := x.(map[string]interface{})
		if !ok {
			continue
		}
		id, _ := v["id"].(string)
		n, _ := v["name"].(string)
		k := ""
		if id != "" {
			k = strings.ToLower(id)
		} else if n != "" {
			k = "n:" + n
		}
		if k == "" {
			continue
		}
		visti[k] = true
		if e, ok := esitiAgg[k]; ok {
			v["perche"], v["codice"] = e.Esito, e.Codice
		}
	}
	for k := range esitiAgg {
		if !visti[k] {
			delete(esitiAgg, k)
		}
	}
}
