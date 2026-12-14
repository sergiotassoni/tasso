// Tasso Zip - comprime ed estrae i tuoi file.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

//go:build windows

package archivio

import "testing"

// Su Windows la codifica del PC la decodifica Windows: Shift-JIS (932) e CP949 escono giusti,
// i byte non validi danno ok=false (sorpresa-37).
func TestDecodificaCodePageWindows(t *testing.T) {
	if s, ok := decodificaCodePage(nomeSJIS, 932); !ok || s != "ソフト/表示.txt" {
		t.Errorf("932: %q %v", s, ok)
	}
	if s, ok := decodificaCodePage(nomeCP949, 949); !ok || s != "사진.jpg" {
		t.Errorf("949: %q %v", s, ok)
	}
	if _, ok := decodificaCodePage(string([]byte{0x83}), 932); ok {
		t.Error("932: byte a metà accettato")
	}
	if _, ok := decodificaCodePage("", 932); ok {
		t.Error("nome vuoto accettato")
	}
}
