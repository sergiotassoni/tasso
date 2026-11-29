package impostazioni

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBaseESistema(t *testing.T) {
	s := Base()
	if s.Tema != "tasso" || s.Durata != 30 || s.Microfono || !s.SuonoPC || s.Clip {
		t.Fatalf("%+v", s)
	}
	s = Imp{Chiusura: "boh", Tema: "lava", Durata: 31, Qualita: "ultra", PuliziaGiorni: -1, Cartella: "relativa"}
	s.Sistema()
	if s.Chiusura != "" || s.Tema != "tasso" || s.Durata != 30 || s.Qualita != "alta" || s.PuliziaGiorni != 30 || s.Cartella != "" {
		t.Fatalf("%+v", s)
	}
}

func TestLeggiScrivi(t *testing.T) {
	f := filepath.Join(t.TempDir(), "x", "imp.json")
	if s := Leggi(f); s != Base() {
		t.Fatal("senza file: valori di base")
	}
	s := Base()
	s.Tema, s.Durata, s.Microfono, s.Clip = "viola", 120, true, true
	if err := Scrivi(f, s); err != nil {
		t.Fatal(err)
	}
	if r := Leggi(f); r != s {
		t.Fatalf("%+v", r)
	}
	os.WriteFile(f, []byte("{rotto"), 0o644)
	if Leggi(f) != Base() {
		t.Fatal("file rovinato")
	}
	os.WriteFile(f, []byte(`{"tema":"grigio"}`), 0o644)
	if r := Leggi(f); r.Tema != "grigio" || r.Durata != 30 {
		t.Fatalf("campi mancanti: %+v", r)
	}
}

func TestMemoria(t *testing.T) {
	// 30 s ad alta qualità: circa 45 MB come dicono le impostazioni
	m := MemoriaClip(30, "alta")
	if m < 44_000_000 || m > 47_000_000 {
		t.Fatalf("%d", m)
	}
}
