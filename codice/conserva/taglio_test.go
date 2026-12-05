package conserva

import (
	"encoding/json"
	"reflect"
	"sort"
	"testing"
)

type tSotto struct {
	X int    `json:"x"`
	Y string `json:"y,omitempty"`
	Z bool   `json:"z,omitempty"`
}

type tImp struct {
	Tema     string          `json:"theme"`
	Avvio    map[string]bool `json:"startupOrig,omitempty"`
	Isola    *tSotto         `json:"dock,omitempty"`
	NoAgg    bool            `json:"noAutoUpdate,omitempty"`
	Avvisi   map[string]bool `json:"alerts,omitempty"`
	Novita   string          `json:"novitaDal,omitempty"`
	Ignorato string          `json:"-"`
}

// fin331-15: file tagliato a metà, .prima intera: tornano solo i campi dopo il taglio.
func TestRiempiTaglio(t *testing.T) {
	prima := tImp{Tema: "vecchio", Avvio: map[string]bool{"HKCU|Spotify": true}, Isola: &tSotto{X: 30, Y: "su", Z: true}, NoAgg: true, Avvisi: map[string]bool{"temp": false}, Novita: "2026-12-04"}
	bp, _ := Scrivi(prima, nil)
	// il file nuovo: tema cambiato, Avvio rimesso (mappa vuota: con omitempty sparisce), poi tagliato dentro "dock"
	nuovo := prima
	nuovo.Tema, nuovo.Avvio = "oro", nil
	nuovo.Isola = &tSotto{X: 0, Y: "giu", Z: true}
	bn, _ := Scrivi(nuovo, nil)
	taglio := len(bn) * 6 / 10
	for taglio > 0 && string(bn[taglio-6:taglio]) != `"giu",` {
		taglio--
	}
	if taglio == 0 {
		t.Fatalf("non trovo il punto del taglio in %s", bn)
	}
	var s tImp
	g, es := Leggi(bn[:taglio], &s)
	if es != Recuperato {
		t.Fatalf("esito %v", es)
	}
	var sp tImp
	gp, esp := Leggi(bp, &sp)
	if esp != Intero {
		t.Fatal("prima non intera")
	}
	fatti := RiempiTaglio(reflect.TypeOf(tImp{}), g, gp)
	sort.Strings(fatti)
	var out tImp
	b2, _ := json.Marshal(g)
	if _, es := Leggi(b2, &out); es != Intero {
		t.Fatalf("dopo il riempimento non si legge: %s", b2)
	}
	if out.Tema != "oro" {
		t.Errorf("il tema nuovo deve restare: %q", out.Tema)
	}
	if out.Avvio != nil {
		t.Errorf("la mappa tolta apposta prima del taglio non deve tornare: %v", out.Avvio)
	}
	if out.Isola == nil || out.Isola.X != 0 || out.Isola.Y != "giu" || !out.Isola.Z {
		t.Errorf("dock: tenuto il nuovo, riempito solo dopo il taglio: %+v", out.Isola)
	}
	if !out.NoAgg || out.Avvisi == nil || out.Avvisi["temp"] || out.Novita != "2026-12-04" {
		t.Errorf("le scelte dopo il taglio devono tornare da .prima: %+v", out)
	}
	if want := []string{"alerts", "dock.z", "noAutoUpdate", "novitaDal"}; !reflect.DeepEqual(fatti, want) {
		t.Errorf("campi riempiti %v, attesi %v", fatti, want)
	}
	// file intero o niente .prima: non cambia niente
	if f := RiempiTaglio(reflect.TypeOf(tImp{}), g, nil); f != nil {
		t.Errorf("senza prima: %v", f)
	}
}
