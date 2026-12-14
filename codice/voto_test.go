//go:build windows

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 3.3.2: il giorno dell'installazione si mette solo se manca (o è rovinato / nel futuro):
// chi aggiorna non perde le sue impostazioni e la data, una volta scritta, non cambia più.
func TestSegnaInstallDal(t *testing.T) {
	oggi := time.Date(2027, 2, 10, 9, 0, 0, 0, time.Local)
	s := Settings{Mode: "gioco", CaffeUltimo: "2027-01-01", Theme: "lava"}
	if !segnaInstallDal(&s, oggi) || s.InstallDal != "2027-02-10" {
		t.Fatalf("data non messa: %q", s.InstallDal)
	}
	if s.Mode != "gioco" || s.CaffeUltimo != "2027-01-01" || s.Theme != "lava" {
		t.Fatal("altre impostazioni cambiate")
	}
	if segnaInstallDal(&s, oggi.AddDate(0, 3, 0)) || s.InstallDal != "2027-02-10" {
		t.Fatal("la data di installazione non deve cambiare")
	}
	s.InstallDal = "2030-01-01" // orologio spostato
	if !segnaInstallDal(&s, oggi) || s.InstallDal != "2027-02-10" {
		t.Fatal("data nel futuro: va rimessa a oggi")
	}
	s.InstallDal = "rotta"
	if !segnaInstallDal(&s, oggi) {
		t.Fatal("data rovinata: va rimessa")
	}
}

// I campi nuovi sono omitempty: un settings.json di prima resta uguale finché non si usa il voto.
func TestVotoCampiOmitempty(t *testing.T) {
	b, _ := json.Marshal(Settings{Mode: "normale"})
	for _, k := range []string{"votoUltimo", "votoVersione", "votoMai", "feedbackAskedDay"} {
		if strings.Contains(string(b), `"`+k+`"`) {
			t.Errorf("%s nel file anche se vuoto", k)
		}
	}
}

// votoVisto e votoMai salvano in settings.json (non nel localStorage della pagina).
func TestVotoSalvato(t *testing.T) {
	app, _ := preparaApp(t)
	vecchie, vecchieRO, vecchioG := settings, settingsReadOnly, settingsGrezzo
	t.Cleanup(func() { settings, settingsReadOnly, settingsGrezzo = vecchie, vecchieRO, vecchioG })
	settings, settingsReadOnly, settingsGrezzo = Settings{Mode: "normale", Theme: "tasso"}, false, nil
	if votoVisto() != "ok" || settings.VotoUltimo != time.Now().Format("2006-01-02") || settings.VotoVersione != appVersion || settings.VotoMai {
		t.Fatalf("votoVisto: %+v", settings)
	}
	if votoMai() != "ok" || !settings.VotoMai {
		t.Fatal("votoMai non salvato")
	}
	b, err := os.ReadFile(filepath.Join(app, "settings.json"))
	if err != nil || !strings.Contains(string(b), `"votoMai": true`) && !strings.Contains(string(b), `"votoMai":true`) {
		t.Fatalf("non nel file: %v %s", err, b)
	}
	if settings.Theme != "tasso" {
		t.Error("altre impostazioni cambiate")
	}
}
