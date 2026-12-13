package ottimizza

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Giro 10 (G10-01): dopo "X3D" (o "HX3D") il nome del modello deve finire. "9950X3D2" ha la cache 3D su
// tutti e due i gruppi di core: lì "Prestazioni elevate" va bene come su ogni altro PC fisso.
// Nomi come li scrive Windows (Win32_Processor.Name), compresi quelli della squadra del giro 10.
func TestG10RyzenX3DFineParola(t *testing.T) {
	si := []string{
		// i 7 "sì" della squadra del giro 10
		"AMD Ryzen 9 7900X3D 12-Core Processor",
		"AMD Ryzen 9 7950X3D 16-Core Processor",
		"AMD Ryzen 9 9900X3D 12-Core Processor",
		"AMD Ryzen 9 9950X3D 16-Core Processor",
		"AMD Ryzen 9 7945HX3D with Radeon Graphics",
		"AMD Ryzen 9 9955HX3D with Radeon Graphics",
		"amd ryzen 9 7950x3d",
		// altri: nomi corti, spazi doppi, marchi, segni subito dopo, fine riga
		"AMD Ryzen 9 9945HX3D",
		"AMD Ryzen 9 9950X3D",
		"AMD Ryzen 9 9900X3D",
		"7950X3D",
		"AMD Ryzen™ 9 7950X3D Processor",
		"AMD Ryzen(TM) 9 9950X3D 16-Core Processor",
		"AMD Ryzen® 9 9950X3D®",
		"AMD Ryzen 9 9950X3D™",
		"  AMD   Ryzen 9   7900X3D   12-Core Processor  ",
		"AMD Ryzen 9 7950X3D, 16 core",
		"AMD Ryzen 9 7950X3D (ES)",
		"AMD Ryzen 9 7950X3D-ES",
		"AMD Ryzen 9 7950X3D\t16-Core",
		"AMD Ryzen 9 7950X3D/16C",
		"AMD RYZEN 9 9950X3D 16-CORE PROCESSOR",
		"Ryzen9-7950X3D",
	}
	no := []string{
		// i 15 "no" della squadra del giro 10 (con i due X3D2 che erano il difetto)
		"AMD Ryzen 7 7800X3D 8-Core Processor",
		"AMD Ryzen 7 9800X3D 8-Core Processor",
		"AMD Ryzen 7 9850X3D 8-Core Processor",
		"AMD Ryzen 7 5800X3D 8-Core Processor",
		"AMD Ryzen 7 5700X3D 8-Core Processor",
		"AMD Ryzen 5 7600X3D 6-Core Processor",
		"AMD Ryzen 5 5600X3D 6-Core Processor",
		"AMD Ryzen 9 7950X 16-Core Processor",
		"AMD Ryzen 9 7945HX with Radeon Graphics",
		"Intel(R) Core(TM) i9-14900K",
		"Intel(R) Core(TM) Ultra 9 285K",
		"AMD Ryzen 9 9950X3D2 Dual Edition",
		"AMD Ryzen 9 9950X3D2 16-Core Processor",
		"",
		// altri: X3D2 scritti in altri modi, lettere o cifre attaccate, EPYC con la cache 3D
		"AMD Ryzen 9 9950X3D2",
		"amd ryzen 9 9950x3d2",
		"AMD Ryzen™ 9 9950X3D2 Dual Edition",
		"AMD Ryzen 9 9900X3D2 12-Core Processor",
		"AMD Ryzen 9 9955HX3D2",
		"AMD Ryzen 9 7950X3DX",
		"AMD Ryzen 9 7950X3Da",
		"AMD Ryzen 9 17950X3D",
		"AMD Ryzen 9 A7950X3D",
		"AMD Ryzen 9 9950X",
		"AMD Ryzen 9 9950X3",
		"AMD Ryzen 7 5800X3D",
		"AMD Ryzen 7 5700X3D 8-Core Processor   ",
		"AMD EPYC 9684X 96-Core Processor",
		"AMD EPYC 7773X 64-Core Processor",
		"AMD EPYC 7573X 32-Core Processor",
		"AMD EPYC 9184X 16-Core Processor",
		"AMD EPYC 4584PX 16-Core Processor",
		"AMD EPYC 4484PX 12-Core Processor",
		"AMD Ryzen Threadripper PRO 7995WX 96-Cores",
		"Intel(R) Xeon(R) w9-3595X",
	}
	for _, c := range si {
		if !RyzenX3DDoppio(c) {
			t.Errorf("NON riconosciuto: %q", c)
		}
	}
	for _, c := range no {
		if RyzenX3DDoppio(c) {
			t.Errorf("FALSO POSITIVO: %q", c)
		}
	}
}

// G10-01, comportamento: su un 9950X3D2 Ottimizza tutto mette "Prestazioni elevate" (come su ogni fisso)
// e non dice la frase dei core senza cache; su un 9950X3D con Prestazioni elevate la rimette Bilanciato.
func TestG10OttimizzaSu9950X3D2(t *testing.T) {
	m, _ := Trova("piano")
	for _, cpu := range []string{"AMD Ryzen 9 9950X3D2 Dual Edition", "AMD Ryzen 9 9950X3D2 16-Core Processor"} {
		a, _, e, _ := ambienteFinto()
		a.PC.CPU = cpu
		st, n := &Stato{}, 0
		es := Esegui(m, a, st, salvaFinto(&n))
		if es.Stato != VoceFatta || e.attivo != PianoPrestazioni || es.Motivo == msgPianoX3D || es.Motivo == msgPianoX3DBil {
			t.Fatalf("%s: %+v piano=%s", cpu, es, e.attivo)
		}
		// già su Prestazioni elevate: è a posto, non torna a Bilanciato
		a, _, e, _ = ambienteFinto()
		a.PC.CPU = cpu
		e.attivo = PianoPrestazioni
		if ok, err := (&pianoGest{}).APosto(a); !ok || err != nil {
			t.Fatalf("%s su Prestazioni elevate: non a posto (%v)", cpu, err)
		}
	}
	// controprova: il 9950X3D (un solo gruppo con la cache) continua a tornare su Bilanciato
	a, _, e, _ := ambienteFinto()
	a.PC.CPU = "AMD Ryzen 9 9950X3D 16-Core Processor"
	e.attivo = PianoPrestazioni
	st, n := &Stato{}, 0
	if es := Esegui(m, a, st, salvaFinto(&n)); es.Stato != VoceFatta || es.Motivo != msgPianoX3DBil || e.attivo != PianoBilanciato {
		t.Fatalf("9950X3D: %+v %s", es, e.attivo)
	}
}

// G10-01, una regola in un posto solo: lo script Use-HighPerf (steps.go) usa la costante di Go, e in
// tutto il codice non c'è un'altra espressione che riconosce i Ryzen X3D per il piano energetico.
// La regola usa solo pezzi che Go (RE2) e .NET leggono allo stesso modo e non contiene l'apice.
func TestG10RegolaX3DUnaSola(t *testing.T) {
	if strings.Contains(RegolaRyzenX3DDoppio, "'") || strings.Contains(RegolaRyzenX3DDoppio, `\b`) ||
		strings.Contains(RegolaRyzenX3DDoppio, "(?=") || strings.Contains(RegolaRyzenX3DDoppio, "(?!") || strings.Contains(RegolaRyzenX3DDoppio, "`") {
		t.Fatalf("regola con pezzi non uguali in Go e .NET: %s", RegolaRyzenX3DDoppio)
	}
	b, err := os.ReadFile(filepath.Join("..", "steps.go"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if strings.Count(s, "-match '` + ottimizza.RegolaRyzenX3DDoppio + `'") != 1 {
		t.Fatal("Use-HighPerf non usa ottimizza.RegolaRyzenX3DDoppio")
	}
	// caccia ai fratelli: nessun altro file Go (script compresi) con una regola sui modelli X3D
	reModello := regexp.MustCompile(`(7900|7950|9900|9950)X3D\b|\(7900\|`)
	for _, dir := range []string{".", ".."} {
		files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			c, _ := os.ReadFile(f)
			for i, riga := range strings.Split(string(c), "\n") {
				t1 := strings.TrimSpace(riga)
				if strings.HasPrefix(t1, "//") || strings.HasPrefix(t1, "#") {
					continue // commenti
				}
				if reModello.MatchString(riga) && !strings.Contains(riga, "const RegolaRyzenX3DDoppio") {
					t.Errorf("%s:%d: un'altra regola sui Ryzen X3D: %s", f, i+1, t1)
				}
			}
		}
	}
}
