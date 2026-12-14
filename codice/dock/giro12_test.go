package dock

import (
	"os"
	"regexp"
	"testing"
)

// Giro 12 (G12-06): l'animazione "sto cambiando modalità" dell'isola cambia solo il colore: con opacity o
// transform Chromium crea un livello grafico in più (misura: 5 livelli invece di 4, prove in
// collaudo/giro12/correzioni-prove/T-G12-06-livelli.txt).
func TestG12ModoVaSoloColore(t *testing.T) {
	b, err := os.ReadFile("../ui/dock.html")
	if err != nil {
		t.Fatal(err)
	}
	k := regexp.MustCompile(`@keyframes modoVa\{(.*?)\}\}`).FindSubmatch(b)
	if k == nil {
		t.Fatal("manca @keyframes modoVa")
	}
	if regexp.MustCompile(`opacity|transform|filter|will-change`).Match(k[1]) {
		t.Errorf("modoVa deve cambiare solo il colore: %s", k[1])
	}
	if !regexp.MustCompile(`color:`).Match(k[1]) {
		t.Errorf("modoVa senza colore: %s", k[1])
	}
	if regexp.MustCompile(`\.modoB\.va \.mi\{animation:none;opacity`).Match(b) {
		t.Error("con meno animazioni il pulsante non deve usare opacity")
	}
}
