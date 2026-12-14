package ui

import (
	"os"
	"strings"
	"testing"
)

// correzioni-5 (finale-5 installatore F5-INS-01): aggiornando dalla finestra con la casella del Desktop com'era,
// la pagina mandava desktop:true e tornavano TUTTI i collegamenti sul Desktop (anche quello tolto dalla persona).
// Ora con la casella come all'inizio manda desktop:false e desktopTogli:false (Go tiene quelli che ci sono).
func TestC5DesktopAggiornamentoComEra(t *testing.T) {
	b, err := os.ReadFile("index.html")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	i := strings.Index(s, "async function installa(ripeti){")
	if i < 0 {
		t.Fatal("non trovo installa()")
	}
	c := s[i : i+strings.Index(s[i:], "ultimaOpz = opz;")]
	if !strings.Contains(c, "const dkPrima = !!(A.installata && A.installata.desktop), dk = $('#desktop').checked;") ||
		!strings.Contains(c, "desktop: dk && !dkPrima,") || !strings.Contains(c, "desktopTogli: dkPrima && !dk,") {
		t.Error("aggiornando con la casella del Desktop com'era il Desktop deve restare com'era (desktop e desktopTogli falsi)")
	}
}
