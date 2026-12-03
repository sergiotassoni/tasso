package conserva

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"tasso/dock"
)

// vecchia: una versione "più vecchia" delle impostazioni (conosce meno campi), con dentro il Dock vero.
type vecchia struct {
	Theme string             `json:"theme"`
	Lang  string             `json:"lang,omitempty"`
	Mode  string             `json:"mode"`
	Dock  *dock.Impostazioni `json:"dock,omitempty"`
	Segr  string             `json:"-"`
	Tolto []string           `json:"tolto,omitempty"`
}

func TestBOMeUTF16(t *testing.T) {
	js := `{"theme":"oro","lang":"de"}`
	u := utf16.Encode([]rune(js))
	le := []byte{0xFF, 0xFE}
	be := []byte{0xFE, 0xFF}
	for _, x := range u {
		le = append(le, byte(x), byte(x>>8))
		be = append(be, byte(x>>8), byte(x))
	}
	for nome, b := range map[string][]byte{
		"utf8":      []byte(js),
		"bom":       append([]byte("\xef\xbb\xbf"), js...),
		"utf16le":   le,
		"utf16be":   be,
		"zeri":      append([]byte(js), 0, 0, 0, '\r', '\n'),
		"spazi bom": append([]byte("\xef\xbb\xbf"), "\r\n"+js+"\r\n"...),
	} {
		var v vecchia
		g, e := Leggi(b, &v)
		if e != Intero || v.Theme != "oro" || v.Lang != "de" || len(g) != 2 {
			t.Errorf("%s: esito %v, %+v", nome, e, v)
		}
	}
}

// File rovinato: niente reset silenzioso, si tiene tutto quello che si legge.
func TestRovinato(t *testing.T) {
	casi := []struct {
		nome  string
		b     string
		esito Esito
		tema  string
		lang  string
		trasp int // trasparenza Gaming del Dock, -1 = Dock assente
	}{
		{"troncato a metà", `{"theme":"oro","lang":"de","mode":"gioco","dock":{"gaming":{"trasparenza":55,"tema":"ne`, Recuperato, "oro", "de", 55},
		{"roba in fondo", `{"theme":"oro","lang":"de"}` + "}\x00garbage", Recuperato, "oro", "de", -1},
		{"due file attaccati", `{"theme":"oro","lang":"de"}{"theme":"lava"}`, Recuperato, "oro", "de", -1},
		{"tipo sbagliato in un campo", `{"theme":"oro","lang":42,"mode":"gioco"}`, Recuperato, "oro", "", -1},
		{"vuoto", ``, Illeggibile, "", "", -1},
		{"solo zeri", "\x00\x00\x00\x00", Illeggibile, "", "", -1},
		{"non è json", `ciao`, Illeggibile, "", "", -1},
		{"null", `null`, Illeggibile, "", "", -1},
	}
	for _, c := range casi {
		var v vecchia
		_, e := Leggi([]byte(c.b), &v)
		tr := -1
		if v.Dock != nil {
			tr = v.Dock.Gaming.Trasparenza
		}
		if e != c.esito || v.Theme != c.tema || v.Lang != c.lang || tr != c.trasp {
			t.Errorf("%s: esito %v tema %q lingua %q trasparenza %d", c.nome, e, v.Theme, v.Lang, tr)
		}
	}
}

// I campi di una versione più nuova (anche dentro "dock" e le sue barre) restano nel file quando la
// versione vecchia salva; quelli conosciuti vengono sempre dal valore di adesso.
func TestCampiSconosciutiRestano(t *testing.T) {
	nuovo := `{
	  "theme": "oro", "mode": "gioco", "Lang": "de",
	  "funzioneFutura": {"a": [1, 2, 3]}, "numeroFuturo": 12,
	  "Segr": "non deve tornare", "tolto": ["x"],
	  "dock": {"stile": "pallino", "chiaveFutura": true,
	    "gaming": {"trasparenza": 40, "ombraFutura": "morbida"},
	    "mirino": {"forma": "cerchio", "spessoreFuturo": 3}}
	}`
	var v vecchia
	g, e := Leggi([]byte(nuovo), &v)
	if e != Intero || v.Lang != "de" {
		t.Fatalf("lettura: %v %+v", e, v)
	}
	v.Theme = "lava" // la persona cambia il tema
	v.Tolto = nil    // e svuota un elenco: deve restare vuoto
	v.Dock.Gaming.Trasparenza = 10
	b, err := Scrivi(v, g)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("JSON non valido: %v\n%s", err, b)
	}
	if m["theme"] != "lava" || m["lang"] != "de" || m["funzioneFutura"] == nil || m["numeroFuturo"] != float64(12) {
		t.Fatalf("campi in cima: %s", b)
	}
	for _, k := range []string{"Lang", "Segr", "tolto"} {
		if _, ok := m[k]; ok {
			t.Errorf("il campo conosciuto %q è tornato dal file vecchio: %s", k, b)
		}
	}
	d := m["dock"].(map[string]any)
	if d["chiaveFutura"] != true || d["stile"] != "pallino" {
		t.Errorf("dock: %v", d)
	}
	if gm := d["gaming"].(map[string]any); gm["ombraFutura"] != "morbida" || gm["trasparenza"] != float64(10) {
		t.Errorf("barra gaming: %v", gm)
	}
	if mi := d["mirino"].(map[string]any); mi["spessoreFuturo"] != float64(3) || mi["forma"] != "cerchio" {
		t.Errorf("mirino: %v", mi)
	}
	// rileggendo il file salvato: uguale (e sempre gli stessi byte)
	var v2 vecchia
	g2, _ := Leggi(b, &v2)
	b2, _ := Scrivi(v2, g2)
	if !bytes.Equal(b, b2) {
		t.Errorf("secondo giro diverso:\n%s\n---\n%s", b, b2)
	}
	// l'ordine dei campi conosciuti resta quello della struttura
	if strings.Index(string(b), `"theme"`) > strings.Index(string(b), `"mode"`) {
		t.Errorf("ordine dei campi cambiato: %s", b)
	}
	// senza campi sconosciuti: come json.MarshalIndent
	w, _ := json.MarshalIndent(v2, "", "  ")
	s, _ := Scrivi(v2, nil)
	if !bytes.Equal(w, s) {
		t.Errorf("senza grezzo diverso da MarshalIndent")
	}
}

// Le impostazioni dell'isola salvate dalla 3.3 di prima della notte del 2/12: ogni scelta resta
// uguale (o, se il valore non c'è più, diventa quello che lo sostituisce), dopo lettura,
// Normalizza e salvataggio.
func TestIsolaDella33(t *testing.T) {
	b, err := os.ReadFile("testdata/settings-3.3.json")
	if err != nil {
		t.Fatal(err)
	}
	var v vecchia
	g, e := Leggi(b, &v)
	if e != Intero || v.Dock == nil {
		t.Fatalf("lettura: %v", e)
	}
	im := dock.Normalizza(*v.Dock, false)
	gm, uf := im.Gaming, im.Ufficio
	ok := func(cosa string, got, want any) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, voglio %v", cosa, got, want)
		}
	}
	ok("stile", im.Stile, "pallino")
	ok("pallino", []any{im.PallinoLato, im.PallinoY}, []any{"sx", 0.35})
	ok("trasparenza gaming (0 = scelta, non valore di base)", gm.Trasparenza, 0)
	ok("trasparenza ufficio", uf.Trasparenza, 55)
	ok("tema", []string{gm.Tema, uf.Tema}, []string{"nero", "carta"})
	ok("lato", gm.Lato, "sx")
	ok("posto", []string{gm.Posto, uf.Posto}, []string{"giu-dx", "su-sx"})
	ok("colore", []string{gm.Colore, uf.Colore}, []string{"#aa00ff", "bosco"})
	ok("schermo", gm.Schermo, 2)
	ok("strumenti (amici non esiste più)", gm.Strumenti, []string{"live", "stato", "musica"})
	// libreria -> steam, portatile -> energia; doppioni tolti, mai persi
	ok("pannelli", gm.Pannelli, []string{"steam", "partita", "energia", "widget", "mio:abc", "boost"})
	ok("pannelli tuoi", gm.MieiPannelli, []dock.PannelloMio{{ID: "abc", Nome: "Il mio", Pezzi: []string{"micro", "volume", "w:timer"}}})
	ok("solo tasto", gm.SoloTasto, true)
	ok("grandezze", []string{gm.Grandezza, uf.Grandezza}, []string{"moltoGrande", "piccola"})
	ok("isola chiusa", [][]string{gm.Chiusa, uf.Chiusa}, [][]string{{"fps", "cpuTemp", "ora"}, {"batteria"}})
	ok("avvisi", im.AvvisiSi, true)
	ok("app spente", im.AppSpente, []string{"whatsapp"})
	ok("concentrazione", im.Concentrazione, true)
	ok("app aggiunte", len(im.MieApp), 2)
	ok("mirino", im.Mirino, dock.Mirino{Forma: "cerchio", Colore: "#ff0000", Misura: 30})
	ok("foto", im.Foto, dock.Foto{Prende: "zona", Fa: "copia"})
	ok("colore per gioco", im.Profili, map[string]dock.Profilo{"counter-strike 2": {Colore: "vino"}})
	ok("promemoria", im.Promemoria, []dock.Promemoria{{ID: 7, Testo: "Chiama Luca", Ora: 1764770000}})
	ok("widget", len(im.Widget), 2)
	ok("tasso tolti", im.TassoTolti, []string{"pdf"})
	ok("note", im.Note, "lista della spesa")
	ok("livello pulizia", im.LivelloPulizia, 5)
	// "gratis" era acceso di base nella 3.3 di prima ed è spento di base adesso: chi l'aveva acceso
	// apposta (scelta salvata) lo tiene acceso; "caldo" spento apposta resta spento.
	ok("funzioni salvate", im.Funzioni, map[string]bool{"gratis": true, "caldo": false, "mirino": true, "ping": true})
	ok("gratis", im.Fa("gratis"), true)
	ok("caldo", im.Fa("caldo"), false)
	ok("sconti (mai toccato: valore di base)", im.Fa("sconti"), false)
	// Normalizza una seconda volta: non cambia più niente
	ok("seconda normalizzazione", dock.Normalizza(im, false), im)
	// salvataggio e rilettura: uguale
	v.Dock = &im
	out, err := Scrivi(v, g)
	if err != nil {
		t.Fatal(err)
	}
	var v2 vecchia
	if _, e := Leggi(out, &v2); e != Intero || !reflect.DeepEqual(dock.Normalizza(*v2.Dock, false), im) {
		t.Fatalf("dopo il salvataggio l'isola è cambiata")
	}
}

// Una scelta esplicita di una funzione dell'isola si salva sempre, anche se è uguale al valore di
// base: se il valore di base cambia in un aggiornamento, la scelta resta la stessa.
func TestFunzioniSceltaEsplicita(t *testing.T) {
	im := dock.Normalizza(dock.Impostazioni{Funzioni: map[string]bool{"caldo": true, "mirino": false}}, false)
	b, _ := json.Marshal(im)
	var back dock.Impostazioni
	_ = json.Unmarshal(b, &back)
	if v, ok := back.Funzioni["caldo"]; !ok || !v {
		t.Fatalf("la scelta uguale al valore di base non è salvata: %s", b)
	}
	if v, ok := back.Funzioni["mirino"]; !ok || v {
		t.Fatalf("la scelta \"spento\" uguale al valore di base non è salvata: %s", b)
	}
	vecchio := dock.FunzioniBase["caldo"]
	dock.FunzioniBase["caldo"] = false // un aggiornamento cambia il valore di base
	defer func() { dock.FunzioniBase["caldo"] = vecchio }()
	if !dock.Normalizza(back, false).Fa("caldo") {
		t.Fatal("cambiando il valore di base è cambiata la scelta della persona")
	}
}

// Un file annidato tantissimo e troncato non deve far aspettare Tasso all'avvio (ricontrollo-07):
// recupera scende al massimo 16 livelli.
func TestAnnidatoTroncatoVeloce(t *testing.T) {
	b := []byte(`{"tema":"carta",` + strings.Repeat(`"a":{`, 50000))
	var dst struct {
		Tema string `json:"tema"`
	}
	inizio := time.Now()
	_, es := Leggi(b, &dst)
	if d := time.Since(inizio); d > 2*time.Second {
		t.Fatalf("troppo lento: %v", d)
	}
	if es != Recuperato || dst.Tema != "carta" {
		t.Fatalf("esito %v, tema %q", es, dst.Tema)
	}
}
