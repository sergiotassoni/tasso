// Tasso PDF - Copyright (C) 2026 Sergio Tassoni - GPL-3.0-or-later (vedi LICENSE).

package main

import "testing"

// giro 4 (G4-07, G4-08): il firmatario di Tasso.exe è esattamente il soggetto del certificato vero
// ("Open Source Developer Sergio Tassoni", letto dalla firma della 3.3.1 pubblicata), l'emittente è
// Certum (come in Tasso, selfupdate.go) e la catena arriva a una radice Certum senza errori veri.
func TestG4FirmaDiTassoEsatta(t *testing.T) {
	const vero = "Open Source Developer Sergio Tassoni"
	const emit = "Certum Code Signing 2021 CA"
	const rad = "Certum Trusted Network CA 2"
	if !firmaDiTassoDa(vero, emit, rad, 0) {
		t.Fatal("il certificato vero deve andare bene")
	}
	// scaduto dopo la firma (c'è la marca temporale) o revoca non controllabile senza rete: va bene
	for _, e := range []uint32{0x1, 0x2, 0x40, 0x01000000, 0x1 | 0x40 | 0x01000000} {
		if !firmaDiTassoDa(vero, emit, rad, e) {
			t.Errorf("errore di catena 0x%x accettabile rifiutato", e)
		}
	}
	// nomi che prima passavano (bastava "Sergio Tassoni" come parole intere)
	for _, n := range []string{"Sergio Tassoni", "Sergio Tassoni Fake", "Open Source Developer, Sergio Tassoni",
		"open source developer sergio tassoni", "Open Source Developer Sergio Tassoni Fake", "Open  Source Developer Sergio Tassoni",
		"Fake Open Source Developer Sergio Tassoni", ""} {
		if firmaDiTassoDa(n, emit, rad, 0) {
			t.Errorf("firmatario %q accettato", n)
		}
	}
	// emittente o radice che non sono Certum
	for _, e := range []string{"", "Evil CA", "Certumx CA", "Not Certum Code Signing", "DigiCert Trusted G4 Code Signing"} {
		if firmaDiTassoDa(vero, e, rad, 0) {
			t.Errorf("emittente %q accettato", e)
		}
		if firmaDiTassoDa(vero, emit, e, 0) {
			t.Errorf("radice %q accettata", e)
		}
	}
	// catena con errori veri: radice non fidata, firma rovinata, revocato, uso sbagliato, catena a metà
	for _, e := range []uint32{0x4, 0x8, 0x10, 0x20, 0x10000, 0x20 | 0x1} {
		if firmaDiTassoDa(vero, emit, rad, e) {
			t.Errorf("errore di catena 0x%x accettato", e)
		}
	}
	if tassoDaAvviare(`C:\Program Files\Tasso\Tasso.exe`, func(string) bool { return false }) != "" || tassoDaAvviare("", func(string) bool { return true }) != "" || tassoDaAvviare("x", nil) != "" {
		t.Error("tassoDaAvviare")
	}
}
