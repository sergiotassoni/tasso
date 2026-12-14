package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// 3.3.1 (fin331-01 n. 7): le regole di Sergio sulla trasparenza dell'isola (settings.go, loadSettings)
// protette da un test:
//   - installazione nuova → 0, salvata nel file;
//   - secondo avvio di un'installazione nuova → resta 0;
//   - 3.3 con l'isola mai toccata (Dock vuoto) → 30, salvata;
//   - arrivo dalla 3.2 → 0.
func TestTrasparenzaIsolaDopoAggiornamento(t *testing.T) {
	app, _ := preparaApp(t)
	vecchie, vecchieRO, vecchioG := settings, settingsReadOnly, settingsGrezzo
	t.Cleanup(func() { settings, settingsReadOnly, settingsGrezzo = vecchie, vecchieRO, vecchioG })
	p := filepath.Join(app, "settings.json")
	avvia := func() {
		settings, settingsReadOnly, settingsGrezzo = Settings{Mode: "normale"}, false, nil
		loadSettings()
	}
	nelFile := func(caso string) (int, bool) {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("%s: settings.json non salvato: %v", caso, err)
		}
		var s struct {
			Dock *struct {
				Gaming struct {
					Trasparenza int `json:"trasparenza"`
				} `json:"gaming"`
			} `json:"dock"`
		}
		if err := json.Unmarshal(b, &s); err != nil {
			t.Fatalf("%s: settings.json non valido: %v", caso, err)
		}
		if s.Dock == nil {
			return 0, false
		}
		return s.Dock.Gaming.Trasparenza, true
	}
	controlla := func(caso string, voluta int, salvata bool) {
		t.Helper()
		if g := dockImp(); g.Gaming.Trasparenza != voluta || g.Ufficio.Trasparenza != voluta {
			t.Errorf("%s: trasparenza %d/%d, voluta %d", caso, g.Gaming.Trasparenza, g.Ufficio.Trasparenza, voluta)
		}
		if !salvata {
			return
		}
		if v, ok := nelFile(caso); !ok || v != voluta {
			t.Errorf("%s: nel file trasparenza %d (isola salvata: %v), voluta %d", caso, v, ok, voluta)
		}
	}

	// installazione nuova: nessun file
	_ = os.Remove(p)
	avvia()
	controlla("installazione nuova", 0, true)
	// secondo avvio della stessa installazione: NovitaVer adesso vale "3.3", ma resta 0
	avvia()
	controlla("secondo avvio", 0, true)

	// 3.3 con l'isola mai toccata: Dock vuoto nel file
	if err := os.WriteFile(p, []byte(`{"mode":"normale","novitaVer":"3.3"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	avvia()
	controlla("3.3 mai toccata", 30, true)
	avvia()
	controlla("3.3 mai toccata, secondo avvio", 30, true)

	// arrivo dalla 3.2
	if err := os.WriteFile(p, []byte(`{"mode":"normale","novitaVer":"3.2"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	avvia()
	controlla("dalla 3.2", 0, false)
}
