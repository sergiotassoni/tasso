package traduce

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
)

func TestGenereDaNome(t *testing.T) {
	casi := map[string]string{
		"Forza Horizon 5":                           "corse",
		"Star Wars Episode I Racer":                 "corse",
		"Gears Tactics":                             "strategia",
		"Warcraft III: Reforged":                    "strategia",
		"The Elder Scrolls IV: Oblivion Remastered": "gdr",
		"Call of Duty: Modern Warfare":              "sparatutto",
		"Outriders":                                 "sparatutto",
		"EA SPORTS FC 25":                           "sport",
		"Microsoft Flight Simulator":                "simulazione",
		"Farming Simulator 25":                      "simulazione",
		"Cold Shelter":                              "sopravvivenza",
		"Notepad":                                   "",
		"Laptop Tycoon":                             "", // "lap" non vale dentro un'altra parola
		"":                                          "",
	}
	for nome, atteso := range casi {
		if g := genereDaNome(nome); g != atteso {
			t.Errorf("%q: genere %q, atteso %q", nome, g, atteso)
		}
	}
}

func TestGenereDalTesto(t *testing.T) {
	var s sceltaGenere
	// poche scritte non bastano
	if g := s.osserva("Gioco Senza Nome", []string{"Reload", "Options"}); g != "" {
		t.Fatalf("deciso troppo presto: %q", g)
	}
	g := s.osserva("Gioco Senza Nome", []string{"Press R to reload", "Grenade", "AMMO 30/120", "Assault Rifle", "Headshot!", "Options"})
	if g != "sparatutto" {
		t.Fatalf("HUD da sparatutto: genere %q (punti %v)", g, s.punti)
	}
	// inventario di un gioco di ruolo (prova dei menu del 29/11): Quest, Equip, Consumables bastano
	// anche con Ammo e Craft sullo schermo
	var s4 sceltaGenere
	if g := s4.osserva("Ashen Tide", []string{"Quest Log", "Inventory", "Weapons", "Consumables", "Quest Items", "Equip", "Drop", "Craft", "Health", "Ammo"}); g != "gdr" {
		t.Fatalf("inventario da gioco di ruolo: genere %q (punti %v)", g, s4.punti)
	}
	// due indizi senza rivali bastano; due contro uno no
	var s5 sceltaGenere
	if g := s5.osserva("Y", []string{"Quest Log", "Equip"}); g != "gdr" {
		t.Fatalf("due indizi senza rivali: %q (%v)", g, s5.punti)
	}
	var s6 sceltaGenere
	if g := s6.osserva("Z", []string{"Quest Log", "Equip", "Ammo"}); g != "" {
		t.Fatalf("due contro uno: deciso %q (%v)", g, s6.punti)
	}
	// la stessa scritta vista mille volte conta una volta
	var s2 sceltaGenere
	for i := 0; i < 50; i++ {
		s2.osserva("Altro", []string{"LAP 2/3"})
	}
	if s2.scelto != "" {
		t.Fatalf("una scritta ripetuta ha deciso il genere: %q", s2.scelto)
	}
	// gioco nuovo: si ricomincia
	if g := s.osserva("Forza Horizon 6", nil); g != "corse" {
		t.Fatalf("cambio gioco: %q", g)
	}
	// una volta scelto non salta per un paio di indizi diversi
	var s3 sceltaGenere
	s3.osserva("X", []string{"Best Lap 1:02", "Pit Stop", "Starting Grid", "Qualifying", "Tyres"})
	if s3.scelto != "corse" {
		t.Fatalf("corse non scelto: %v", s3.punti)
	}
	s3.osserva("X", []string{"Quest updated", "Potion", "Spells"})
	if s3.scelto != "corse" {
		t.Fatalf("salto di genere: %q", s3.scelto)
	}
}

func TestTerminiPerGenere(t *testing.T) {
	tr := NuovoTraduttore("", Glossario{Termini: map[string]string{"Pitch": "Intonazione"}})
	ctx := context.Background()
	prova := func(en, atteso string) {
		t.Helper()
		if r := tr.TraduciScritta(ctx, en); r.Tradotto != atteso {
			t.Errorf("genere %q: %q -> %q (%s), atteso %q", tr.Genere(), en, r.Tradotto, r.Motore, atteso)
		}
	}
	prova("Gear", "Equipaggiamento") // senza genere: il glossario da gioco
	tr.OsservaGenere("Forza Horizon 5", nil)
	prova("Gear", "Marcia")
	prova("GEAR", "MARCIA")
	prova("Race", "Gara")
	prova("Pit Stop", "Pit stop")
	prova("Pitch", "Intonazione") // l'utente vince sul genere
	tr.OsservaGenere("Baldur's Gate 3", nil)
	prova("Gear", "Equipaggiamento")
	prova("Race", "Razza")
	tr.OsservaGenere("Call of Duty", nil)
	prova("Charges set.", "Cariche piazzate.")
	tr.OsservaGenere("Notepad", nil)
	if tr.Genere() != "" {
		t.Errorf("genere rimasto: %q", tr.Genere())
	}
}

// Tutti i termini del file hanno un genere conosciuto, e nessun termine è ripetuto nello stesso genere.
func TestFileGeneri(t *testing.T) {
	noti := map[string]bool{}
	for _, g := range generiNoti {
		noti[g] = true
	}
	for _, g := range generiElenco() {
		if !noti[g] {
			t.Errorf("genere sconosciuto nel file: %q", g)
		}
	}
	for _, g := range generiNoti {
		if len(terminiGenere(g)) < 20 || len(generiDati().indizi[g]) < 10 || len(generiDati().titoli[g]) < 5 {
			t.Errorf("genere %s: pochi termini, indizi o titoli", g)
		}
	}
	visti := map[string]bool{}
	for _, l := range strings.Split(glossarioGeneriTSV, "\n") {
		c := strings.Split(strings.TrimRight(l, "\r"), "\t")
		if len(c) == 3 && noti[c[0]] {
			k := c[0] + "\x00" + strings.ToLower(c[1])
			if visti[k] {
				t.Errorf("termine ripetuto: %s %s", c[0], c[1])
			}
			visti[k] = true
		}
	}
}

// Banco dei generi: le righe vere dei report del banco video, a gruppi di 200 righe lette di
// fila (circa un gioco), senza il nome del gioco: quale genere viene scelto dal solo testo.
func TestBancoGeneri(t *testing.T) {
	f := os.Getenv("TASSO_RIGHE")
	if f == "" {
		t.Skip("TASSO_RIGHE non impostato")
	}
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	var righe []struct{ En, File string }
	if err := json.Unmarshal(b, &righe); err != nil {
		t.Fatal(err)
	}
	conta := map[string]int{}
	gruppi := 0
	for i := 0; i < len(righe); i += 200 {
		var s sceltaGenere
		var testi []string
		for _, r := range righe[i:min(i+200, len(righe))] {
			testi = append(testi, r.En)
		}
		g := s.osserva(fmt.Sprint("gruppo", i), testi)
		conta[nomeGenere(g)]++
		gruppi++
		if os.Getenv("TASSO_RIGHE_ESEMPI") != "" && g != "" {
			var pv []string
			for k, v := range s.punti {
				pv = append(pv, fmt.Sprintf("%s=%d", k, v))
			}
			sort.Strings(pv)
			fmt.Printf("righe %d-%d (%s): %s  %v\n", i, i+200, righe[i].File, g, pv)
		}
	}
	fmt.Printf("gruppi di 200 righe: %d; genere scelto: %v\n", gruppi, conta)
}
