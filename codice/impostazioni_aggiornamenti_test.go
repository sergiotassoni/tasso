package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"tasso/dock"
)

// Sergio 3/12: "le impostazioni che la gente mette non si devono modificare con gli aggiornamenti".
// settings.json salvato dalla 3.0, dalla 3.2 e dalla 3.3 di prima della notte del 2/12
// (conserva/testdata): letto da questa versione e salvato, ogni scelta resta uguale; un campo di
// una versione più nuova resta nel file.
func TestImpostazioniVecchieRestano(t *testing.T) {
	app, _ := preparaApp(t)
	vecchie, vecchieRO, vecchioG := settings, settingsReadOnly, settingsGrezzo
	t.Cleanup(func() { settings, settingsReadOnly, settingsGrezzo = vecchie, vecchieRO, vecchioG })
	for _, ver := range []string{"3.0", "3.2", "3.3"} {
		orig, err := os.ReadFile(filepath.Join("conserva", "testdata", "settings-"+ver+".json"))
		if err != nil {
			t.Fatal(err)
		}
		// un campo scritto da una versione più nuova di Tasso
		conFuturo := bytes.Replace(orig, []byte("{"), []byte(`{"campoDelFuturo": {"x": [1, 2]},`), 1)
		p := filepath.Join(app, "settings.json")
		if err := os.WriteFile(p, conFuturo, 0o644); err != nil {
			t.Fatal(err)
		}
		settings, settingsReadOnly, settingsGrezzo = Settings{Mode: "normale"}, false, nil
		loadSettings()
		setMu.Lock()
		saveSettings()
		setMu.Unlock()
		if _, err := os.Stat(p + ".bad"); err == nil {
			t.Errorf("%s: file buono messo da parte come rovinato", ver)
		}
		salvato, _ := os.ReadFile(p)
		var prima, dopo map[string]any
		_ = json.Unmarshal(orig, &prima)
		if err := json.Unmarshal(salvato, &dopo); err != nil {
			t.Fatalf("%s: salvato non valido: %v", ver, err)
		}
		if !reflect.DeepEqual(dopo["campoDelFuturo"], map[string]any{"x": []any{1.0, 2.0}}) {
			t.Errorf("%s: campo di una versione più nuova perso: %v", ver, dopo["campoDelFuturo"])
		}
		for k, v := range prima {
			if k == "dock" || k == "novitaDal" || k == "novitaVer" || v == nil {
				continue // novità: la data delle scritte "NUOVO" della versione nuova (non è una scelta)
			}
			if _, c := dopo[k]; !c && (v == 0.0 || v == false || v == "") {
				continue // valore vuoto: omitempty
			}
			if s, ok := v.([]any); ok && len(s) == 0 {
				continue // elenco vuoto: omitempty
			}
			if !reflect.DeepEqual(dopo[k], v) {
				t.Errorf("%s: %q era %v, dopo il salvataggio %v", ver, k, v, dopo[k])
			}
		}
		if ver == "3.3" {
			var d struct {
				Dock dock.Impostazioni `json:"dock"`
			}
			_ = json.Unmarshal(orig, &d)
			if got := dockImp(); !reflect.DeepEqual(got, dock.Normalizza(d.Dock, false)) || got.Gaming.Trasparenza != 0 || !got.Fa("gratis") {
				t.Errorf("3.3: isola cambiata: %+v", got)
			}
		}
		// secondo avvio: niente cambia più
		settings, settingsReadOnly, settingsGrezzo = Settings{Mode: "normale"}, false, nil
		loadSettings()
		setMu.Lock()
		saveSettings()
		setMu.Unlock()
		if di2, _ := os.ReadFile(p); !bytes.Equal(di2, salvato) {
			t.Errorf("%s: al secondo avvio il file è cambiato", ver)
		}
		_ = os.Remove(p + ".bad")
	}
}

// settings.json rovinato o col BOM: niente reset silenzioso. Col BOM si legge tutto; troncato si
// tengono le scelte leggibili e la copia com'era va in settings.json.bad.
func TestImpostazioniRovinateRecuperate(t *testing.T) {
	app, _ := preparaApp(t)
	vecchie, vecchieRO, vecchioG := settings, settingsReadOnly, settingsGrezzo
	t.Cleanup(func() { settings, settingsReadOnly, settingsGrezzo = vecchie, vecchieRO, vecchioG })
	p := filepath.Join(app, "settings.json")
	for _, c := range []struct {
		nome string
		b    string
		bad  bool
	}{
		{"BOM", "\xef\xbb\xbf" + `{"levelsV":5,"theme":"oro","lang":"de","profile":"ufficio","themeOffice":"bosco"}`, false},
		{"troncato", `{"levelsV":5,"theme":"oro","lang":"de","profile":"ufficio","themeOffice":"bosco","dock":{"gaming":{"trasp`, true},
		{"tipo strano", `{"levelsV":5,"theme":"oro","lang":"de","profile":"ufficio","themeOffice":"bosco","weeklyDay":"lunedì"}`, true},
	} {
		_ = os.Remove(p + ".bad")
		_ = os.WriteFile(p, []byte(c.b), 0o644)
		settings, settingsReadOnly, settingsGrezzo = Settings{Mode: "normale"}, false, nil
		loadSettings()
		if settings.Theme != "oro" || settings.Lang != "de" || settings.Profile != "ufficio" || settings.ThemeOffice != "bosco" {
			t.Errorf("%s: scelte perse: %+v", c.nome, settings)
		}
		if _, err := os.Stat(p + ".bad"); (err == nil) != c.bad {
			t.Errorf("%s: copia .bad c'è=%v, voglio %v", c.nome, err == nil, c.bad)
		}
	}
}
