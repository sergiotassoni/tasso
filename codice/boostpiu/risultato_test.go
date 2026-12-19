package boostpiu

import (
	"math"
	"os"
	"strings"
	"testing"
)

// 3.3.3 (P24, P91, C1A-6; test riscritto apposta dal lotto B): confronto di UNA misura senza e UNA con
// (cronologia). Soglie uguali nei due sensi (FPS medi ±10%, cali ±15%), valori non arrotondati, niente
// più "massimo": un calo è sempre "non aiuta"; la frase positiva parla di stabilità, mai di "+X FPS".
func TestGiudizioBoost(t *testing.T) {
	casi := []struct {
		nome       string
		senza, con Misura
		hz         int
		tipo       string
		contiene   []string
	}{
		// le misure vere di Sergio (League of Legends, 144 Hz): calo, anche se sopra lo schermo = non aiuta
		{"LoL 188→160", Misura{Avg: 188, Low1: 90}, Misura{Avg: 160, Low1: 88}, 144, GiudizioNonAiuta, []string{FraseNonAiuta}},
		{"FPS dimezzati sopra lo schermo", Misura{Avg: 300, Low1: 150}, Misura{Avg: 150, Low1: 100}, 144, GiudizioNonAiuta, []string{"non aiuta"}},
		{"-10,4% non arrotondato", Misura{Avg: 100, Low1: 50}, Misura{Avg: 89.6, Low1: 50}, 144, GiudizioNonAiuta, nil},
		{"cali giù del 20%", Misura{Avg: 100, Low1: 50}, Misura{Avg: 100, Low1: 40}, 144, GiudizioNonAiuta, nil},
		{"+10%", Misura{Avg: 100, Low1: 50}, Misura{Avg: 110, Low1: 50}, 144, GiudizioAiuta, []string{FraseAiuta}},
		{"cali su del 20% (V-Sync)", Misura{Avg: 60, Low1: 40}, Misura{Avg: 60, Low1: 48}, 60, GiudizioAiuta, []string{"meno cali"}},
		{"+9,6% non arrotondato", Misura{Avg: 100, Low1: 50}, Misura{Avg: 109.6, Low1: 50}, 0, GiudizioUguale, nil},
		{"0%", Misura{Avg: 100, Low1: 50}, Misura{Avg: 100, Low1: 50}, 144, GiudizioUguale, []string{FraseUguale}},
		{"-8% sopra lo schermo", Misura{Avg: 200, Low1: 100}, Misura{Avg: 184, Low1: 100}, 144, GiudizioUguale, []string{"Nessuna differenza misurabile", "al massimo 144 immagini"}},
		{"senza cali", Misura{Avg: 100}, Misura{Avg: 103}, 0, GiudizioUguale, nil},
	}
	for _, c := range casi {
		tipo, frase := Giudizio(c.senza, c.con, c.hz)
		if tipo != c.tipo {
			t.Errorf("%s: tipo %q, atteso %q (%q)", c.nome, tipo, c.tipo, frase)
		}
		for _, x := range c.contiene {
			if !strings.Contains(frase, x) {
				t.Errorf("%s: %q non contiene %q", c.nome, frase, x)
			}
		}
		// mai numeri di FPS nelle frasi (P91)
		if strings.Contains(frase, "%") || strings.Contains(frase, "FPS") {
			t.Errorf("%s: frase con numeri di FPS: %q", c.nome, frase)
		}
	}
	if tipo, frase := Giudizio(Misura{}, Misura{Avg: 100}, 144); tipo != "" || frase != "" {
		t.Errorf("misura vuota: %q %q", tipo, frase)
	}
}

// P24 (E7 M1): Test Boost a 4 giri S1 C1 S2 C2.
func TestGiudizioGiri(t *testing.T) {
	m := func(avg, low, sc float64) Misura { return Misura{Avg: avg, Low1: low, StutterPM: sc} }
	casi := []struct {
		nome           string
		s1, c1, s2, c2 Misura
		tipo           string
	}{
		{"Boost neutro, gioco fermo", m(100, 60, 1), m(101, 60, 1), m(100, 61, 1), m(99, 60, 1), GiudizioUguale},
		// deriva lineare (PC che si scalda: -2 FPS a giro) senza effetto vero: niente giudizio falso
		{"deriva lineare", m(100, 60, 1), m(98, 58.8, 1), m(96, 57.6, 1), m(94, 56.4, 1), GiudizioUguale},
		// la stessa deriva con un Boost che alza i cali del 10%
		{"deriva + cali meglio", m(100, 60, 1), m(98, 64.7, 1), m(96, 57.6, 1), m(94, 62, 1), GiudizioAiuta},
		{"gioco che cambia troppo", m(100, 60, 1), m(130, 60, 1), m(70, 60, 1), m(100, 60, 1), GiudizioRifai},
		{"coppie opposte", m(100, 60, 1), m(110, 60, 1), m(100, 60, 1), m(80, 60, 1), GiudizioRifai},
		{"V-Sync: medi fermi, cali meglio", m(60, 40, 6), m(60, 47, 3), m(60, 40, 6), m(60, 47, 3), GiudizioAiuta},
		{"peggio sui medi", m(150, 90, 1), m(135, 90, 1), m(150, 90, 1), m(136, 90, 1), GiudizioNonAiuta},
		{"peggio sui cali (sopra lo schermo)", m(200, 120, 1), m(200, 100, 1), m(200, 121, 1), m(200, 101, 1), GiudizioNonAiuta},
		{"più scatti", m(100, 60, 2), m(100, 60, 8), m(100, 60, 2), m(100, 60, 8), GiudizioNonAiuta},
		{"meno scatti", m(100, 60, 9), m(100, 60, 3), m(100, 60, 9), m(100, 60, 3), GiudizioAiuta},
		// F2-4: pochi scatti a caso non bastano per dire "non aiuta"
		{"2 scatti al minuto in più (rumore)", m(100, 60, 0), m(100, 60, 2), m(100, 60, 0), m(100, 60, 2), GiudizioUguale},
		{"scatti solo in una coppia", m(100, 60, 0), m(100, 60, 8), m(100, 60, 0), m(100, 60, 0), GiudizioUguale},
	}
	for _, c := range casi {
		e := GiudizioGiri(c.s1, c.c1, c.s2, c.c2, 144)
		if e.Tipo != c.tipo {
			t.Errorf("%s: %q (effetto medi %.1f%%, cali %.1f%%, rumore %.1f%%/%.1f%%), atteso %q", c.nome, e.Tipo, e.EffettoMedia, e.EffettoCali, e.RumoreMedia, e.RumoreCali, c.tipo)
		}
		if strings.Contains(e.Frase, "%") || strings.Contains(e.Frase, "FPS") {
			t.Errorf("%s: frase con numeri di FPS: %q", c.nome, e.Frase)
		}
	}
	// la stima annulla una deriva lineare: effetto zero
	e := GiudizioGiri(m(100, 60, 1), m(97, 58, 1), m(94, 56, 1), m(91, 54, 1), 144)
	if math.Abs(e.EffettoMedia) > 0.2 || math.Abs(e.EffettoCali) > 0.2 {
		t.Errorf("deriva non annullata: %+v", e)
	}
	// soglia uguale nei due sensi: +6% aiuta, -6% non aiuta (stesso rumore)
	su := GiudizioGiri(m(100, 60, 1), m(106, 63.6, 1), m(100, 60, 1), m(106, 63.6, 1), 144)
	giu := GiudizioGiri(m(100, 60, 1), m(94, 56.4, 1), m(100, 60, 1), m(94, 56.4, 1), 144)
	if su.Tipo != GiudizioAiuta || giu.Tipo != GiudizioNonAiuta {
		t.Errorf("soglie non simmetriche: %q %q", su.Tipo, giu.Tipo)
	}
	if GiudizioGiri(Misura{}, m(1, 1, 0), m(1, 1, 0), m(1, 1, 0), 0).Tipo != "" {
		t.Error("misura vuota con un giudizio")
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
	// 3.3.3 (P24-UI, lotto M): le frasi nuove del giudizio si controllano in TestFrasiGiudizioNellaFinestra.
}

// 3.3.3 (P24, P91): le frasi del giudizio devono essere nella finestra (tradotte con _t). La pagina la
// aggiorna il lotto M (P24-UI): finché non c'è, la pagina mostra "verdict" in italiano e questo test si
// salta; dopo l'unione vale per tutte.
func TestFrasiGiudizioNellaFinestra(t *testing.T) {
	idx, err := os.ReadFile("../ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(idx), "_t('"+FraseAiuta+"')") {
		t.Skip("P24-UI (lotto M) non ancora unito: la pagina mostra verdict")
	}
	for _, f := range []string{FraseAiuta, FraseUguale, FraseNonAiuta, FraseSpentoPerGioco, FraseRifai, strings.Replace(FraseHz, "%d", "{0}", 1)} {
		if !strings.Contains(string(idx), strings.ReplaceAll(f, "'", "\\'")) {
			t.Errorf("index.html: manca la frase %q", f)
		}
	}
}
