package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// V7 (G1-2): i giochi Xbox/Game Pass (shell:AppsFolder\...) e gli schemi interni di Windows non si
// cercano in HKCR; si controllano solo i launcher esterni.
func TestSchemaDaControllareV7(t *testing.T) {
	for u, want := range map[string]string{
		`shell:AppsFolder\Microsoft.Forza_8wekyb3d8bbwe!App`:                         "",
		`SHELL:AppsFolder\x!y`:                                                       "",
		"ms-settings:display":                                                        "",
		"ms-windows-store://pdp/?productid=9MZ95KL8MR0L":                             "",
		`C:\Giochi\gioco.exe`:                                                        "",
		"https://store.steampowered.com":                                             "",
		"steam://rungameid/570":                                                      "steam",
		"com.epicgames.launcher://apps/x?action=launch&silent=true":                  "com.epicgames.launcher",
		"uplay://launch/635/0":                                                       "uplay",
		"amazon-games://play/amzn1.adg.product.00000000-0000-0000-0000-000000000000": "amazon-games",
		"senzadue": "",
	} {
		if got := schemaDaControllare(u); got != want {
			t.Errorf("%q -> %q, atteso %q", u, got, want)
		}
	}
}

// V7 (G1-3): un gioco Steam in aggiornamento resta; sparisce solo se non è mai stato installato.
func TestSteamMaiInstallatoV7(t *testing.T) {
	casi := []struct {
		sf, bid string
		file    bool
		via     bool
	}{
		{"4", "123", true, false},    // installato
		{"6", "123", true, false},    // installato, aggiornamento richiesto
		{"1026", "123", true, false}, // aggiornamento in corso (senza il 4)
		{"1030", "123", true, false}, // aggiornamento in corso
		{"1026", "0", true, true},    // primo download con file già scritti
		{"1026", "", true, true},     // primo download, senza buildid
		{"1026", "123", false, true}, // cartella vuota
		{"2", "0", false, true},      // in coda, mai scaricato
		{"", "", false, false},       // StateFlags che non si legge: decide la cartella (già controllata prima)
		{"abc", "0", false, false},
	}
	for _, c := range casi {
		if got := steamMaiInstallato(c.sf, c.bid, c.file); got != c.via {
			t.Errorf("StateFlags %q buildid %q file %v -> %v, atteso %v", c.sf, c.bid, c.file, got, c.via)
		}
	}
	d := t.TempDir()
	if dirConFile(d) || dirConFile(filepath.Join(d, "non-c-e")) {
		t.Fatal("cartella vuota o mancante contata come piena")
	}
	if err := os.WriteFile(filepath.Join(d, "gioco.exe"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !dirConFile(d) {
		t.Fatal("cartella con un file contata come vuota")
	}
}

// V7 (G1-4): cliccare un'uscita audio che non c'è più dà un messaggio chiaro, tradotto nella sezione ui.
func TestUscitaScollegataMessaggioV7(t *testing.T) {
	b, err := os.ReadFile("dock_audio.go")
	if err != nil {
		t.Fatal(err)
	}
	const frase = "Questa uscita audio adesso non è collegata: ricollegala (o accendi il monitor) e riprova."
	if !strings.Contains(string(b), "errors.Is(err, errUscitaScollegata)") || !strings.Contains(string(b), `"`+frase+`"`) {
		t.Fatal("dockScegliUscita non distingue l'uscita scollegata")
	}
	for _, l := range []string{"en", "es", "fr", "de"} {
		j, err := os.ReadFile(filepath.Join("i18n", l+".json"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(j), `"`+frase+`": "`) {
			t.Errorf("%s.json: manca la traduzione dell'uscita scollegata", l)
		}
	}
}
