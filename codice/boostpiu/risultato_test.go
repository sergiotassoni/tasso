package boostpiu

import (
	"os"
	"strings"
	"testing"
)

// Giro 9: la scelta della frase del risultato con i limiti decisi con Sergio (rumore tra -10% e +5%,
// "meglio senza" solo con un calo oltre il 10% E sotto la frequenza dello schermo).
func TestGiudizioBoost(t *testing.T) {
	casi := []struct {
		nome       string
		senza, con float64
		hz         int
		tipo       string
		contiene   []string
		nonContien []string
	}{
		// le misure vere di Sergio (League of Legends, 144 Hz): calo, ma sempre sopra lo schermo
		{"LoL 188→160", 188, 160, 144, GiudizioMassimo, []string{"Nessuna differenza visibile", "va già al massimo", "Lo schermo mostra al massimo 144 immagini al secondo e tu ne hai di più."}, []string{"non aiuta", "meglio giocare senza"}},
		{"LoL 188→168", 188, 168, 144, GiudizioMassimo, []string{"va già al massimo", "144 immagini"}, []string{"non aiuta"}},
		// guadagno vero: sempre "aiuta" da +5%
		{"+5% esatto", 100, 105, 144, GiudizioAiuta, []string{"Il Boost aiuta: +5% FPS."}, nil},
		{"+4,6% arrotondato a +5%", 100, 104.6, 0, GiudizioAiuta, []string{"+5%"}, nil},
		{"+7%", 150, 160.5, 144, GiudizioAiuta, []string{"Il Boost aiuta: +7% FPS."}, []string{"immagini"}},
		{"+20% senza hz", 50, 60, 0, GiudizioAiuta, []string{"+20%"}, nil},
		{"+20% che supera lo schermo", 130, 156, 144, GiudizioAiuta, []string{"+20%"}, nil},
		// rumore: tra -10% e +5%
		{"+4%", 100, 104, 144, GiudizioUguale, []string{"Nessuna differenza misurabile: il tuo PC va già al massimo con questo gioco."}, []string{"immagini"}},
		{"0%", 100, 100, 144, GiudizioUguale, []string{"Nessuna differenza misurabile"}, nil},
		{"-10% esatto", 100, 90, 144, GiudizioUguale, []string{"Nessuna differenza misurabile"}, []string{"non aiuta"}},
		{"-8% sopra lo schermo", 200, 184, 144, GiudizioUguale, []string{"Nessuna differenza misurabile", "al massimo 144 immagini"}, nil},
		{"-3% senza hz", 60, 58.2, 0, GiudizioUguale, []string{"Nessuna differenza misurabile"}, []string{"immagini"}},
		{"+2% proprio sugli hz", 141, 144, 144, GiudizioUguale, []string{"Nessuna differenza misurabile"}, []string{"immagini"}},
		// calo vero sotto lo schermo
		{"-11% sotto lo schermo", 100, 89, 144, GiudizioNonAiuta, []string{"Con questo gioco il Boost non aiuta: meglio giocare senza. Premi «Rimetti com'era»."}, nil},
		{"-30% senza hz", 100, 70, 0, GiudizioNonAiuta, []string{"meglio giocare senza"}, nil},
		{"-11% con Boost proprio sugli hz", 162, 144, 144, GiudizioMassimo, []string{"va già al massimo"}, []string{"meglio giocare senza", "immagini"}},
		{"-20% ma sopra lo schermo", 250, 200, 144, GiudizioMassimo, []string{"va già al massimo", "144 immagini"}, []string{"meglio giocare senza"}},
	}
	for _, c := range casi {
		tipo, frase := Giudizio(c.senza, c.con, c.hz)
		if tipo != c.tipo {
			t.Errorf("%s: tipo %q, atteso %q (%q)", c.nome, tipo, c.tipo, frase)
		}
		for _, s := range c.contiene {
			if !strings.Contains(frase, s) {
				t.Errorf("%s: %q non contiene %q", c.nome, frase, s)
			}
		}
		for _, s := range c.nonContien {
			if strings.Contains(frase, s) {
				t.Errorf("%s: %q contiene %q", c.nome, frase, s)
			}
		}
		// mai numeri negativi, mai "FPS in più" fuori da un guadagno misurato
		if strings.Contains(frase, "-") || (tipo != GiudizioAiuta && strings.Contains(frase, "%")) {
			t.Errorf("%s: frase con un numero che non serve: %q", c.nome, frase)
		}
	}
	if tipo, frase := Giudizio(0, 100, 144); tipo != "" || frase != "" {
		t.Errorf("misura vuota: %q %q", tipo, frase)
	}
}

func TestDettagliBoost(t *testing.T) {
	if got := Dettagli(188, 168); got != "Senza Boost: 188 FPS · Con Boost: 168 FPS" {
		t.Errorf("Dettagli = %q", got)
	}
	if got := Dettagli(187.6, 159.5); got != "Senza Boost: 188 FPS · Con Boost: 160 FPS" {
		t.Errorf("Dettagli arrotondati = %q", got)
	}
}

func TestRigheRiepilogo(t *testing.T) {
	casi := []struct {
		s    Sessione
		vuoi []string
	}{
		{Sessione{}, []string{"✓ Boost attivo: il PC era già sistemato"}},
		{Sessione{Da: 5}, []string{"✓ Boost attivo: il PC era già sistemato"}},
		{Sessione{MemoriaMB: 312, Rallentati: []string{"OneDrive", "EpicGamesLauncher", "Widgets"}, Ricerca: true, ModoGioco: true, Piano: true},
			[]string{"✓ Memoria liberata: 312 MB", "✓ 3 programmi in sottofondo rallentati", "✓ Ricerca di Windows in pausa", "✓ Modalità Gioco di Windows accesa", "✓ Piano Prestazioni elevate"}},
		{Sessione{Rallentati: []string{"OneDrive"}, Chiusi: []string{"Teams"}}, []string{"✓ 1 programma in sottofondo rallentato", "✓ 1 programma in sottofondo chiuso"}},
		{Sessione{Chiusi: []string{"a", "b"}, Gaming: true, Regolazioni: []string{"gamedvr", "winopt", "strano"}, Mouse: true, Timer: true},
			[]string{"✓ 2 programmi in sottofondo chiusi", "✓ Modalità Gaming accesa: notifiche in pausa", "✓ Registrazione in background spenta", "✓ Ottimizzazioni per i giochi in finestra accese", "✓ Accelerazione del mouse tolta", "✓ Timer di Windows più preciso"}},
	}
	for _, c := range casi {
		got := Righe(c.s)
		if strings.Join(got, "|") != strings.Join(c.vuoi, "|") {
			t.Errorf("Righe(%+v) = %q, atteso %q", c.s, got, c.vuoi)
		}
		// mai la priorità del gioco, mai FPS promessi
		for _, r := range got {
			if strings.Contains(strings.ToLower(r), "priorità") || strings.Contains(r, "FPS") {
				t.Errorf("riga vietata: %q", r)
			}
		}
	}
	// "Mai cose non fatte": ogni riga corrisponde a un campo pieno. Con un campo solo, una riga sola.
	uno := []Sessione{{MemoriaMB: 1}, {Rallentati: []string{"x"}}, {Chiusi: []string{"x"}}, {Ricerca: true}, {Gaming: true}, {ModoGioco: true}, {Piano: true}, {Regolazioni: []string{"gamedvr"}}, {Mouse: true}, {Timer: true}}
	for _, s := range uno {
		if r := Righe(s); len(r) != 1 || strings.Contains(r[0], "già sistemato") {
			t.Errorf("Righe(%+v) = %q: attesa una sola riga dell'azione fatta", s, r)
		}
	}
}

func TestAttivoDaEAggiungiNomi(t *testing.T) {
	if AttivoDa(1000, 1000+12*60+59) != 12 || AttivoDa(1000, 1030) != 0 || AttivoDa(0, 5000) != 0 || AttivoDa(2000, 1000) != 0 {
		t.Error("AttivoDa sbagliato")
	}
	l := AggiungiNomi(nil, "OneDrive", "", "OneDrive", "Widgets")
	if strings.Join(l, ",") != "OneDrive,Widgets" {
		t.Errorf("AggiungiNomi = %q", l)
	}
}

// Giro 9: il Boost non alza più la priorità del gioco (boost_piu.go). Il ripristino delle priorità
// alte di una versione di prima resta (DaRimettere con Messa Alta, TestRimettere).
func TestBoostNonAlzaIlGioco(t *testing.T) {
	b, err := os.ReadFile("../boost_piu.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, vietato := range []string{"boostpiu.Alta)", "boostPiuGioco", "Priorità alta per il gioco"} {
		if strings.Contains(s, vietato) {
			t.Errorf("boost_piu.go contiene ancora %q", vietato)
		}
	}
	if !strings.Contains(s, "SetPriorityClass(h, boostpiu.Inferiore)") || !strings.Contains(s, "SetPriorityClass(h, p.Prima)") {
		t.Error("boost_piu.go: devono restare la priorità più bassa per il sottofondo e il ripristino")
	}
}

// Giro 9: la finestra (index.html, boostRighe e boostGiudizioTesto) e l'isola (dock.html) scrivono le
// stesse frasi di Righe e Giudizio, tradotte: ogni frase di Go (con {0} al posto dei numeri) deve
// esserci, scritta uguale, nei due file.
func TestFrasiUgualiNellaFinestra(t *testing.T) {
	idx, err := os.ReadFile("../ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	dock, err := os.ReadFile("../ui/dock.html")
	if err != nil {
		t.Fatal(err)
	}
	tutto := Sessione{MemoriaMB: 7, Rallentati: []string{"a", "b"}, Chiusi: []string{"c", "d"}, Ricerca: true, Gaming: true, ModoGioco: true, Piano: true, Regolazioni: []string{"gamedvr", "winopt"}, Mouse: true, Timer: true}
	righe := append(Righe(tutto), Righe(Sessione{})...)
	righe = append(righe, Righe(Sessione{Rallentati: []string{"a"}, Chiusi: []string{"c"}})...)
	num := strings.NewReplacer("7 MB", "{0} MB", "2 programmi", "{0} programmi")
	for _, r := range righe {
		k := num.Replace(r)
		for nome, f := range map[string][]byte{"index.html": idx, "dock.html": dock} {
			if !strings.Contains(string(f), "_t('"+strings.ReplaceAll(k, "'", "\\'")+"')") {
				t.Errorf("%s: manca la riga %q", nome, k)
			}
		}
	}
	for _, c := range [][3]float64{{100, 110, 0}, {100, 100, 90}, {188, 160, 144}, {100, 80, 144}} {
		_, f := Giudizio(c[0], c[1], int(c[2]))
		f = strings.NewReplacer("+10%", "+{0}%", " 90 immagini", " {0} immagini", " 144 immagini", " {0} immagini").Replace(f)
		for _, pezzo := range strings.SplitAfter(f, ". ") {
			pezzo = strings.TrimSpace(pezzo)
			if pezzo != "" && !strings.Contains(string(idx), strings.ReplaceAll(pezzo, "'", "\\'")) {
				t.Errorf("index.html: manca la frase %q", pezzo)
			}
		}
	}
}
