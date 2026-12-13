package main

import (
	"os"
	"strings"
	"testing"

	"tasso/modipc"
)

// 3.3.2: le modalità sono le stesse dappertutto (script, menu dell'icona, finestra e isola) e la
// finestra, l'isola e il menu dell'icona le cambiano tutti con modoCambia (stessi controlli).
func TestModiPCUgualiDappertutto(t *testing.T) {
	if len(modeScripts) != len(modipc.Tutti) || len(trayModi) != len(modipc.Tutti) {
		t.Fatalf("modalità: script %d, menu %d, modipc %d", len(modeScripts), len(trayModi), len(modipc.Tutti))
	}
	for i, m := range modipc.Tutti {
		if _, ok := modeScripts[m.ID]; !ok {
			t.Errorf("manca lo script di %s", m.ID)
		}
		if trayModi[i].id != m.ID || trayModi[i].nome != m.Nome {
			t.Errorf("menu dell'icona: %v invece di %v", trayModi[i], m)
		}
	}
	leggi := func(f string) string {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if s := leggi("main.go"); !strings.Contains(s, `w.Bind("goSetMode", func(id string) string { return modoCambia(id, nil) })`) {
		t.Error("goSetMode non passa da modoCambia")
	}
	if s := leggi("dock_dati.go"); !strings.Contains(s, "return modoCambia(arg, nil)") || !strings.Contains(s, `"modo": modoDati()`) {
		t.Error("l'isola non passa da modoCambia o non riceve la modalità")
	}
	if s := leggi("tray.go"); !strings.Contains(s, "modoCambia(md.id,") || strings.Contains(s, "setMode(md.id)") {
		t.Error("il menu dell'icona non passa da modoCambia")
	}
	ui, dk := leggi("ui/index.html"), leggi("ui/dock.html")
	if !strings.Contains(ui, "data-mh") || !strings.Contains(ui, "onModeStart(p)") {
		t.Error("index.html: manca la riga delle modalità in Home")
	}
	if !strings.Contains(dk, "'ventole', 'modi', 'live'") || !strings.Contains(dk, "call('goDockAzione', 'modo', id)") {
		t.Error("dock.html: mancano le modalità nel pannello Salute")
	}
	// nessuna rotta di rete nuova: le parti nuove non chiamano niente fuori dal PC
	for _, f := range []string{"modi_pc.go", "modipc/modipc.go"} {
		s := leggi(f)
		for _, x := range []string{"http", "net.", "fetch(", "Dial"} {
			if strings.Contains(s, x) {
				t.Errorf("%s contiene %q", f, x)
			}
		}
	}
}
