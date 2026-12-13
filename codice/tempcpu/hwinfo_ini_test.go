package tempcpu

import (
	"strings"
	"testing"
)

var chiaviProva = [][2]string{{"SensorsOnly", "1"}, {"SensorsSM", "1"}}

func TestIniConChiaviFileVuoto(t *testing.T) {
	got, cambiato := IniConChiavi("", chiaviProva)
	if !cambiato || got != "[Settings]\r\nSensorsOnly=1\r\nSensorsSM=1\r\n" {
		t.Fatalf("file vuoto: %q %v", got, cambiato)
	}
}

func TestIniConChiaviGiaGiusto(t *testing.T) {
	in := "[Settings]\r\nTheme=2\r\nSensorsOnly=1\r\nSensorsSM = 1\r\n"
	got, cambiato := IniConChiavi(in, chiaviProva)
	if cambiato || got != in {
		t.Fatalf("niente da cambiare: %q %v", got, cambiato)
	}
}

func TestIniConChiaviCambiaSoloLeSue(t *testing.T) {
	in := "[Settings]\r\nTheme=2\r\nsensorsonly = 0\r\nAutoUpdate=1\r\n[LogfileSettings]\r\nSensorsSM=0\r\n"
	got, cambiato := IniConChiavi(in, chiaviProva)
	want := "[Settings]\r\nTheme=2\r\nSensorsOnly=1\r\nAutoUpdate=1\r\nSensorsSM=1\r\n[LogfileSettings]\r\nSensorsSM=0\r\n"
	if !cambiato || got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestIniConChiaviSezioneMancanteEFineRigaUnix(t *testing.T) {
	in := "[Altro]\nA=1"
	got, cambiato := IniConChiavi(in, chiaviProva)
	want := "[Altro]\nA=1\n\n[Settings]\nSensorsOnly=1\nSensorsSM=1\n"
	if !cambiato || got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	// seconda volta: niente da fare
	if g2, c2 := IniConChiavi(got, chiaviProva); c2 || g2 != got {
		t.Fatalf("seconda passata: %q %v", g2, c2)
	}
}

func TestIniConChiaviDoppioni(t *testing.T) {
	in := "[SETTINGS]\r\nSensorsSM=0\r\nSensorsSM=0\r\n"
	got, _ := IniConChiavi(in, chiaviProva)
	want := "[SETTINGS]\r\nSensorsSM=1\r\nSensorsSM=1\r\nSensorsOnly=1\r\n"
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

// 3.3.2: la chiave che salta la finestra iniziale ("Avvia"/"Run") è fra quelle che Tasso scrive.
func TestChiaviINISaltaFinestraIniziale(t *testing.T) {
	got, cambiato := IniConChiavi("[Settings]\r\nShowWelcomeAndProgress=1\r\n", ChiaviINI)
	want := "[Settings]\r\nShowWelcomeAndProgress=0\r\nSensorsOnly=1\r\nSensorsSM=1\r\n"
	if !cambiato || got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestPulsanteAvvio(t *testing.T) {
	for _, s := range []string{"&Run", "Run", " Avvia ", "&Esegui"} {
		if !PulsanteAvvio(s) {
			t.Errorf("%q: è il tasto di avvio", s)
		}
	}
	for _, s := range []string{"Settings", "&Impostazioni", "Info", "Quit", ""} {
		if PulsanteAvvio(s) {
			t.Errorf("%q: non è il tasto di avvio", s)
		}
	}
}

// Collaudo 3.3.2 (B-10): BOM UTF-8 tolto per cercare la sezione e rimesso; UTF-16 mai toccato.
func TestPreparaINICodifiche(t *testing.T) {
	bom := "\ufeff"
	in := []byte(bom + "[Settings]\r\nSensorsOnly=0\r\nAltro=5\r\n")
	out, cambiato, ok := PreparaINI(in, ChiaviINI)
	if !ok || !cambiato {
		t.Fatalf("BOM: ok=%v cambiato=%v", ok, cambiato)
	}
	s := string(out)
	if !strings.HasPrefix(s, bom+"[Settings]\r\n") || strings.Count(s, "[Settings]") != 1 || !strings.Contains(s, "SensorsOnly=1\r\n") || strings.Contains(s, "SensorsOnly=0") || !strings.Contains(s, "Altro=5") {
		t.Fatalf("BOM: %q", s)
	}
	// seconda passata: niente da cambiare
	if _, c, ok := PreparaINI(out, ChiaviINI); !ok || c {
		t.Fatalf("seconda passata con BOM: ok=%v cambiato=%v", ok, c)
	}
	// UTF-16 (con e senza BOM): non si tocca
	for _, b := range [][]byte{
		{0xFF, 0xFE, '[', 0, 'S', 0},
		{0xFE, 0xFF, 0, '[', 0, 'S'},
		{'[', 0, 'S', 0, 'e', 0},
	} {
		if _, _, ok := PreparaINI(b, ChiaviINI); ok {
			t.Fatalf("UTF-16 %v: deve restare com'è", b)
		}
	}
	// file vuoto o senza BOM: come IniConChiavi
	if out, c, ok := PreparaINI(nil, ChiaviINI); !ok || !c || !strings.HasPrefix(string(out), "[Settings]") {
		t.Fatalf("vuoto: %q %v %v", out, c, ok)
	}
	// ANSI (byte non UTF-8): restano uguali
	ansi := []byte("[Settings]\r\nNome=Caff\xe8\r\nSensorsOnly=1\r\nSensorsSM=1\r\nShowWelcomeAndProgress=0\r\n")
	if _, c, ok := PreparaINI(ansi, ChiaviINI); !ok || c {
		t.Fatalf("ANSI già a posto: cambiato=%v ok=%v", c, ok)
	}
	ansi2 := []byte("[Settings]\r\nNome=Caff\xe8\r\n")
	if out, _, _ := PreparaINI(ansi2, ChiaviINI); !strings.Contains(string(out), "Nome=Caff\xe8\r\n") {
		t.Fatalf("ANSI cambiato: %q", out)
	}
}
