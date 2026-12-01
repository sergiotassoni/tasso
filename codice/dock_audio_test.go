package main

import (
	"regexp"
	"strings"
	"testing"
)

// Ogni comando del PowerShell dell'audio deve aspettare la parola con cui il PowerShell risponde
// davvero: se no la risposta giusta si scarta e l'isola dice "Windows non ha dato le uscite audio".
func TestAudioRispostaCombacia(t *testing.T) {
	re := regexp.MustCompile(`'([A-Z]+)' \{\s*\n((?:.|\n)*?)\n      \}`)
	trovati := 0
	for _, m := range re.FindAllStringSubmatch(psAudio, -1) {
		cmd, corpo := m[1], m[2]
		w := regexp.MustCompile(`WriteLine\('([A-Z]+) `).FindStringSubmatch(corpo)
		if w == nil {
			t.Fatalf("%s: nessuna risposta trovata", cmd)
		}
		if got := audioRisposta(cmd); got != w[1] {
			t.Errorf("%s: aspetto %q ma PowerShell risponde %q", cmd, got, w[1])
		}
		trovati++
	}
	if trovati < 6 || !strings.Contains(psAudio, "'USCITE'") {
		t.Fatalf("comandi trovati: %d", trovati)
	}
}
