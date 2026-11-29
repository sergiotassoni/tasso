// Tasso Cattura - foto e clip dei tuoi giochi.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

// Package temi: i 6 temi di Tasso Cattura (Tasso è quello di base). Sono gli stessi colori
// delle anteprime (generati da un solo file, temi.json); la pagina li applica come variabili CSS.
package temi

import (
	_ "embed"
	"encoding/json"
)

//go:embed temi.json
var grezzo []byte

// Tema: id, nome e colori (variabili CSS senza "--").
type Tema struct {
	ID     string            `json:"id"`
	Nome   string            `json:"nome"`
	Colori map[string]string `json:"colori"`
}

// Base è il tema di partenza: il classico nero e bianco di Tasso.
const Base = "tasso"

// Tutti restituisce i temi nell'ordine delle impostazioni.
func Tutti() []Tema {
	var t []Tema
	_ = json.Unmarshal(grezzo, &t)
	return t
}

// Valido dice se id è uno dei 6 temi.
func Valido(id string) bool {
	for _, t := range Tutti() {
		if t.ID == id {
			return true
		}
	}
	return false
}
