package main

import (
	"strings"
	"testing"
	"unicode/utf16"
)

// correzioni-5 (finale-5 island-A ⚪): l'avviso tedesco "isola nascosta + disco pieno" era 256 unità, Windows ne
// tiene 255: si perdeva l'ultima lettera. Ora un testo troppo lungo finisce a parola intera con "…".
func TestTagliaUTF16(t *testing.T) {
	if g := string(utf16.Decode(tagliaUTF16("corto", 255))); g != "corto" {
		t.Fatalf("corto: %q", g)
	}
	lungo := strings.Repeat("Wort ", 60) + "Ende."
	u := tagliaUTF16(lungo, 255)
	g := string(utf16.Decode(u))
	if len(u) > 255 || !strings.HasSuffix(g, "Wort…") {
		t.Fatalf("lungo: %d %q", len(u), g[len(g)-20:])
	}
	// mai a metà di una lettera fuori dal BMP
	e := strings.Repeat("😀", 200)
	u = tagliaUTF16(e, 255)
	if len(u) > 255 || strings.ContainsRune(string(utf16.Decode(u)), '�') {
		t.Fatal("emoji spezzata")
	}
}
