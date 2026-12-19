package traduce

// 3.3.3: prove della caccia A-Z (AZ11, traduzione dentro il gioco).

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Installazione che si rompe a metà + rimozione che non riesce (antivirus che blocca winhttp.dll):
// prima InstallaModGioco ignorava l'errore di TogliModGioco e la pagina diceva "Il gioco è rimasto
// com'era". 3.3.3: l'errore dice ErrModRimasta, l'elenco dei file aggiunti resta e, quando il file
// non è più bloccato, «Togli la traduzione» rimette il gioco com'era.
func TestInstallaModAMetaNonDiceComEra(t *testing.T) {
	app, gioco := t.TempDir(), t.TempDir()
	os.MkdirAll(filepath.Join(gioco, "Gioco_Data", "il2cpp_data"), 0o755)
	os.WriteFile(filepath.Join(gioco, "Gioco.exe"), []byte("exe"), 0o644)
	os.WriteFile(filepath.Join(gioco, "GameAssembly.dll"), []byte("ga"), 0o644)
	prima := elencoAlbero(t, gioco)
	z1, z2 := filepath.Join(app, "a.zip"), filepath.Join(app, "b.zip")
	zipDiProva(t, z1, map[string]string{"winhttp.dll": "w", "BepInEx/core/x.dll": "x"})
	// secondo zip: un file grande (tempo per "l'antivirus") e poi un file rovinato
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.CreateHeader(&zip.FileHeader{Name: "BepInEx/plugins/XUnity.AutoTranslator/grande.dll", Method: zip.Store})
	w.Write(make([]byte, 200<<20))
	w, _ = zw.CreateHeader(&zip.FileHeader{Name: "BepInEx/plugins/XUnity.AutoTranslator/rotto.dll", Method: zip.Store})
	w.Write([]byte("CONTENUTO-ORIGINALE-1234567890"))
	zw.Close()
	b := buf.Bytes()
	i := bytes.LastIndex(b, []byte("CONTENUTO-ORIGINALE"))
	b[i] = 'X' // CRC sbagliato
	os.WriteFile(z2, b, 0o644)
	winhttp := filepath.Join(gioco, "winhttp.dll")
	fatto := make(chan struct{})
	go func() {
		for {
			select {
			case <-fatto:
				return
			default:
			}
			if _, err := os.Stat(winhttp); err == nil {
				exec.Command("chattr", "+i", winhttp).Run() // l'"antivirus" (serve root: senza, il file si toglie)
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
	_, err := InstallaModGioco(app, "Gioco", gioco, "gioco", []string{z1, z2}, "en", "it")
	close(fatto)
	defer exec.Command("chattr", "-i", winhttp).Run()
	if err == nil {
		t.Fatal("doveva fallire")
	}
	t.Logf("errore restituito: %v", err)
	if strings.Join(elencoAlbero(t, gioco), "|") == strings.Join(prima, "|") {
		if errors.Is(err, ErrModRimasta) {
			t.Errorf("il gioco è com'era ma l'errore dice che sono rimasti dei file: %v", err)
		}
		return // niente "antivirus" (chattr non c'è o non siamo root): tolto tutto, va bene così
	}
	if !errors.Is(err, ErrModRimasta) {
		t.Errorf("il gioco NON è com'era ma l'errore non lo dice (la pagina direbbe \"rimasto com'era\"): %v", err)
	}
	if _, ok := leggiManifesto(app, "gioco"); !ok {
		t.Fatal("l'elenco dei file aggiunti non c'è più: «Togli la traduzione» non saprebbe cosa togliere")
	}
	// l'antivirus lascia il file: «Togli la traduzione» rimette il gioco com'era
	exec.Command("chattr", "-i", winhttp).Run()
	if err := TogliModGioco(app, "gioco"); err != nil {
		t.Fatal(err)
	}
	if dopo := elencoAlbero(t, gioco); strings.Join(dopo, "|") != strings.Join(prima, "|") {
		t.Errorf("dopo Togli il gioco NON è com'era:\nprima %v\ndopo  %v", prima, dopo)
	}
	if g := ModGiaPresenti(gioco); g != "" {
		t.Errorf("dopo Togli restano mod: %s", g)
	}
}

// "Rusty Lake Hotel" (Unity, senza anti-cheat) preso per Rust. 3.3.3: le chiavi corte valgono solo a parola intera.
func TestAntiCheatNonScambiaRustyPerRust(t *testing.T) {
	for _, n := range []string{"Rusty Lake Hotel", "Rusty's Retirement", "Rustler", "Rusted Warfare", "Pubgolf"} {
		d := filepath.Join(t.TempDir(), n)
		os.MkdirAll(d, 0o755)
		if ConAntiCheat(GiocoRiconosciuto{Nome: n, Cartella: d}) {
			t.Errorf("%s: visto con anti-cheat", n)
		}
	}
	// i giochi veri si riconoscono ancora
	for _, n := range []string{"Rust", "DayZ", "PUBG: BATTLEGROUNDS", "Rust Staging Branch"} {
		d := filepath.Join(t.TempDir(), n)
		os.MkdirAll(d, 0o755)
		if !ConAntiCheat(GiocoRiconosciuto{Nome: n, Cartella: d}) {
			t.Errorf("%s: anti-cheat non visto", n)
		}
	}
}
