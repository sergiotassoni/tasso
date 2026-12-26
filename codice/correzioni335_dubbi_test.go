package main

import (
	"os"
	"strings"
	"testing"
)

// Se il file delle impostazioni è rovinato e la copia di prima è buona, la copia non si perde.
func TestV335CopiaBuonaResta(t *testing.T) {
	p := settingsPath()
	for _, f := range []string{p, p + ".prima", p + ".rovinato"} {
		f := f
		vecchio, err := os.ReadFile(f)
		t.Cleanup(func() {
			if err == nil {
				_ = os.WriteFile(f, vecchio, 0o644)
			} else {
				_ = os.Remove(f)
			}
		})
	}
	prima, sola := settings, settingsReadOnly
	t.Cleanup(func() { settings, settingsReadOnly = prima, sola })
	buona := `{"mode":"gaming"}`
	if err := os.WriteFile(p+".prima", []byte(buona), 0o644); err != nil {
		t.Skip(err)
	}
	if err := os.WriteFile(p, []byte("{rotto"), 0o644); err != nil {
		t.Fatal(err)
	}
	settingsReadOnly = true
	saveSettings()
	if b, _ := os.ReadFile(p + ".prima"); string(b) != buona {
		t.Fatalf("copia buona persa: %s", b)
	}
	if b, _ := os.ReadFile(p + ".rovinato"); !strings.Contains(string(b), "rotto") {
		t.Fatalf("il file rovinato non è stato messo da parte: %q", b)
	}
}
