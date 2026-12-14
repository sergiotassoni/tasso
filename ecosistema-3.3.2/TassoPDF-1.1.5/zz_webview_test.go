// Tasso PDF - Copyright (C) 2026 Sergio Tassoni - GPL-3.0-or-later (vedi LICENSE).

package main

import (
	"strings"
	"testing"
)

// Il messaggio "manca WebView2" c'è in tutte le lingue del programma (prima solo it/en),
// e una lingua sconosciuta prende l'inglese.
func TestMancaWebViewTutteLeLingue(t *testing.T) {
	for l := range lingueNote {
		s := testiMancaWebView[l]
		if s == "" {
			t.Errorf("manca il messaggio WebView2 in %q", l)
			continue
		}
		if !strings.Contains(s, "Tasso PDF") || !strings.Contains(s, "WebView2") {
			t.Errorf("%s: testo strano: %q", l, s)
		}
		if l != "en" && s == testiMancaWebView["en"] {
			t.Errorf("%s: non tradotto", l)
		}
	}
	for l := range testiMancaWebView {
		if !lingueNote[l] {
			t.Errorf("lingua in più: %q", l)
		}
	}
	if testoMancaWebView("xx") != testiMancaWebView["en"] {
		t.Error("lingua sconosciuta: deve essere inglese")
	}
}
