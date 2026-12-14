package ottimizza

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// Giro 9 (G9-01): sui Ryzen X3D con due gruppi di core Ottimizza tutto non mette "Prestazioni elevate":
// lascia (o rimette) Bilanciato con "Prestazioni ottimali", con la sua frase, e Rimetti torna identico.
func TestG9RyzenX3D(t *testing.T) {
	for _, cpu := range []string{"AMD Ryzen 9 7950X3D 16-Core Processor", "AMD Ryzen 9 7900X3D 12-Core Processor", "AMD Ryzen 9 9950X3D", "AMD Ryzen 9 9900X3D", "AMD Ryzen 9 7945HX3D"} {
		if !RyzenX3DDoppio(cpu) {
			t.Errorf("%s: non riconosciuto", cpu)
		}
	}
	for _, cpu := range []string{"AMD Ryzen 7 7800X3D 8-Core Processor", "AMD Ryzen 7 9800X3D", "AMD Ryzen 7 5800X3D", "Intel(R) Core(TM) i9-14900K", "AMD Ryzen 9 7950X", ""} {
		if RyzenX3DDoppio(cpu) {
			t.Errorf("%s: preso per X3D a due gruppi", cpu)
		}
	}
	m, _ := Trova("piano")

	// 1) X3D su Bilanciato: modalità "Prestazioni ottimali" con la frase giusta, piano invariato
	a, _, e, _ := ambienteFinto()
	a.PC.CPU = "AMD Ryzen 9 7950X3D 16-Core Processor"
	st, n := &Stato{}, 0
	es := Esegui(m, a, st, salvaFinto(&n))
	if es.Stato != VoceFatta || es.Motivo != msgPianoX3D || e.attivo != PianoBilanciato || e.overlay != OverlayMigliori {
		t.Fatalf("X3D su Bilanciato: %+v piano=%s overlay=%s", es, e.attivo, e.overlay)
	}
	if ok, err := (&pianoGest{}).APosto(a); !ok || err != nil {
		t.Fatalf("dopo: non risulta a posto (%v)", err)
	}
	if es := Rimetti("piano", a, st, salvaFinto(&n)); es.Stato != VoceRimessa || e.overlay != OverlayNessuno || e.attivo != PianoBilanciato {
		t.Fatalf("rimetti: %+v %s %s", es, e.attivo, e.overlay)
	}

	// 2) X3D con Prestazioni elevate (messo da un altro programma): torna Bilanciato, e Rimetti lo rimette
	a, _, e, _ = ambienteFinto()
	a.PC.CPU = "AMD Ryzen 9 9950X3D 16-Core Processor"
	e.attivo = PianoPrestazioni
	st, n = &Stato{}, 0
	es = Esegui(m, a, st, salvaFinto(&n))
	if es.Stato != VoceFatta || es.Motivo != msgPianoX3DBil || e.attivo != PianoBilanciato {
		t.Fatalf("X3D su Prestazioni elevate: %+v piano=%s", es, e.attivo)
	}
	if es := Rimetti("piano", a, st, salvaFinto(&n)); es.Stato != VoceRimessa || e.attivo != PianoPrestazioni {
		t.Fatalf("rimetti: %+v %s", es, e.attivo)
	}

	// 3) controllo: lo stesso PC senza X3D mette Prestazioni elevate come sempre
	a, _, e, _ = ambienteFinto()
	a.PC.CPU = "AMD Ryzen 7 7800X3D 8-Core Processor"
	st, n = &Stato{}, 0
	if es := Esegui(m, a, st, salvaFinto(&n)); es.Stato != VoceFatta || e.attivo != PianoPrestazioni {
		t.Fatalf("7800X3D: %+v %s", es, e.attivo)
	}
}

// Giro 9 (G9-02): le soglie della scena di prova sono quelle del Test Boost (5% medi, 10% più bassi).
// Sul PC di Sergio tre misure dello stesso PC: 1868 / 1827 / 1842 FPS. 1827 -> 1886 (+3,2%) è rumore.
func TestG9SoglieScena(t *testing.T) {
	casi := []struct {
		pm, dm, pb, db float64
		meglioM        bool
		meglioB        bool
	}{
		{1827, 1886, 900, 920, false, false}, // rumore (+3,2% / +2,2%)
		{1827, 1919, 900, 985, true, false},  // +5,0% medi; +9,4% bassi no
		{1827, 1910, 900, 990, false, true},  // +4,5% no; +10% bassi sì
		{100, 104.9, 50, 54.9, false, false}, // appena sotto
		{100, 105, 50, 55, true, true},       // proprio sulle soglie
	}
	for _, c := range casi {
		r := Risultato{Modo: ModoGioco, Prima: Misura{FPSOk: true, FPSMedi: c.pm, FPSBassi: c.pb}, Dopo: &Misura{FPSOk: true, FPSMedi: c.dm, FPSBassi: c.db}}
		righe, _ := Confronta(r)
		if len(righe) != 2 || righe[0].Meglio != c.meglioM || righe[1].Meglio != c.meglioB {
			t.Errorf("%v -> %v / %v -> %v: meglio %v/%v, attesi %v/%v", c.pm, c.dm, c.pb, c.db, righe[0].Meglio, righe[1].Meglio, c.meglioM, c.meglioB)
		}
	}
	if SogliaFPS != 5 || SogliaFPSBassi != 10 {
		t.Fatal("soglie diverse dal Test Boost")
	}
}

// Giro 9 (⚪): il commento in cima a elenco.go dice quante voci ha davvero Gaming; "Solo sui portatili"
// sui fissi non dice più che c'è "Prestazioni elevate" (non è vero sui fissi con il solo Bilanciato).
func TestG9ElencoEFrasi(t *testing.T) {
	n := len(Elenco(ModoGioco))
	b, err := os.ReadFile("elenco.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), fmt.Sprintf("Ottimizza tutto: %d in Gaming", n)) {
		t.Errorf("il commento di elenco.go non dice %d voci in Gaming", n)
	}
	if strings.Contains(msgModoACFisso, "Prestazioni elevate") {
		t.Errorf("msgModoACFisso: %q", msgModoACFisso)
	}
}
