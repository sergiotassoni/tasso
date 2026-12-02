package dock

import (
	"reflect"
	"testing"
)

func TestChiusaNormalizza(t *testing.T) {
	b := normalizzaBarra(Barra{Chiusa: []string{"ping", "nonEsiste", "ping", "ram", "fps", "ora"}}, false)
	if !reflect.DeepEqual(b.Chiusa, []string{"ping", "ram", "fps"}) {
		t.Fatalf("chiusa = %v", b.Chiusa)
	}
	if v := (Barra{}).ValoriChiusi(false); !reflect.DeepEqual(v, ChiusaGaming) || len(v) != 2 {
		t.Fatalf("base gaming = %v", v)
	}
	if v := (Barra{}).ValoriChiusi(true); !reflect.DeepEqual(v, ChiusaUfficio) {
		t.Fatalf("base ufficio = %v", v)
	}
	if len(ValoriChiusa) != 10 {
		t.Fatalf("valori = %d", len(ValoriChiusa))
	}
}
