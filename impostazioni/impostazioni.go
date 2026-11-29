// Tasso Cattura - foto e clip dei tuoi giochi.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

// Package impostazioni: le scelte dell'utente, salvate in un file JSON e sempre controllate
// (un file rovinato o un valore strano tornano al valore di base, senza perdere il resto).
package impostazioni

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"tassocattura/temi"
)

// Durate possibili della clip, in secondi (30 è quella di base).
var Durate = []int{15, 30, 45, 60, 120, 300}

// Qualità: "normale" (720p30), "alta" (1080p60, base), "massima" (come lo schermo, 60).
var Qualita = []string{"normale", "alta", "massima"}

// Imp sono le impostazioni.
type Imp struct {
	Lingua        string `json:"lingua,omitempty"` // "" = quella di Windows
	Tema          string `json:"tema"`
	Clip          bool   `json:"clip"`   // clip retroattive: spente al primo avvio, poi come le lascia l'utente
	Durata        int    `json:"durata"` // secondi
	Qualita       string `json:"qualita"`
	SuonoPC       bool   `json:"suonoPC"`
	Microfono     bool   `json:"microfono"`
	MicID         string `json:"micID,omitempty"` // "" = predefinito
	SuonoOK       bool   `json:"suonoOK"`
	Cartella      string `json:"cartella,omitempty"` // "" = Video\Tasso Cattura
	PuliziaGiorni int    `json:"puliziaGiorni"`      // 0 = mai
	TettoGB       int    `json:"tettoGB"`            // 0 = senza tetto
	Riquadro      bool   `json:"riquadro"`           // riquadro dopo foto e clip
	Monitor       int    `json:"monitor"`            // 0 = principale
	Chiusura      string `json:"chiusura,omitempty"` // la X con le clip accese: "" chiedi, "fondo", "chiudi"
}

// Base: i valori di partenza.
func Base() Imp {
	return Imp{Tema: temi.Base, Durata: 30, Qualita: "alta", SuonoPC: true, SuonoOK: true, PuliziaGiorni: 30, Riquadro: true}
}

// Sistema corregge i valori fuori posto.
func (s *Imp) Sistema() {
	b := Base()
	if !temi.Valido(s.Tema) {
		s.Tema = b.Tema
	}
	if !contiene(Durate, s.Durata) {
		s.Durata = b.Durata
	}
	ok := false
	for _, q := range Qualita {
		ok = ok || q == s.Qualita
	}
	if !ok {
		s.Qualita = b.Qualita
	}
	if s.PuliziaGiorni < 0 || s.PuliziaGiorni > 3650 {
		s.PuliziaGiorni = b.PuliziaGiorni
	}
	if s.TettoGB < 0 || s.TettoGB > 100000 {
		s.TettoGB = 0
	}
	if s.Chiusura != "fondo" && s.Chiusura != "chiudi" {
		s.Chiusura = ""
	}
	if s.Monitor < 0 || s.Monitor > 16 {
		s.Monitor = 0
	}
	if s.Cartella != "" && !filepath.IsAbs(s.Cartella) {
		s.Cartella = ""
	}
}

func contiene(v []int, x int) bool {
	for _, y := range v {
		if y == x {
			return true
		}
	}
	return false
}

// DurataClip come time.Duration.
func (s Imp) DurataClip() time.Duration { return time.Duration(s.Durata) * time.Second }

// Leggi carica il file (se manca o è rovinato: valori di base). I campi assenti restano di base.
func Leggi(file string) Imp {
	s := Base()
	if b, err := os.ReadFile(file); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	s.Sistema()
	return s
}

// Scrivi salva il file in modo sicuro (prima un file nuovo, poi lo scambio).
func Scrivi(file string, s Imp) error {
	s.Sistema()
	b, err := json.MarshalIndent(s, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	tmp := file + ".nuovo"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

// MemoriaClip stima la memoria del buffer (e la misura della clip) per durata e qualità,
// con i bitrate che usa l'encoder.
func MemoriaClip(durata int, qualita string) int64 {
	return int64(durata) * int64(Bitrate(qualita)+192_000) / 8
}

// Bitrate video in bit/s per qualità (H.264, contenuto di gioco).
func Bitrate(qualita string) int {
	switch qualita {
	case "normale":
		return 6_000_000
	case "massima":
		return 20_000_000
	}
	return 12_000_000
}
