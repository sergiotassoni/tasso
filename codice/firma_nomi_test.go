package main

import "testing"

// giro 3 (G3-07): il firmatario di HWiNFO si confronta per intero, non "contiene martin malik".
func TestFirmatarioHWiNFO(t *testing.T) {
	si := [][2]string{{"Martin Malik", ""}, {"Martin Malik - REALiX", ""}, {"MARTIN MALIK - REALIX", "Martin Malik - REALiX"},
		{"REALiX, s.r.o.", "REALiX, s.r.o."}, {"REALiX s.r.o.", ""}, {"Martin Malik, REALiX s.r.o.", ""},
		{"  Martin  Malik  ", ""}, {"Martin Malik – REALiX", ""}, {"Martin Malik - REALiX s.r.o.", "REALiX, s.r.o."}}
	no := [][2]string{{"Martin Malikov s.r.o.", ""}, {"Martin Malikov", ""}, {"Malware Martin Malik", ""}, {"Martin Malik Ltd", ""},
		{"Martin Malik - REALiXX", ""}, {"Martin Malik", "Evil Corp"}, {"REALiX, s.r.o.", "Altra Ditta"}, {"", ""},
		{"Martin", ""}, {"RealixSoft", ""}, {"Martin Malik - Fake", ""}, {"Martin Maliks REALiX", ""}}
	for _, c := range si {
		if !firmatarioHWiNFO(c[0], c[1]) {
			t.Errorf("deve valere: CN=%q O=%q", c[0], c[1])
		}
	}
	for _, c := range no {
		if firmatarioHWiNFO(c[0], c[1]) {
			t.Errorf("non deve valere: CN=%q O=%q", c[0], c[1])
		}
	}
	if !firmatarioSpotify("Spotify AB", "Spotify AB") || firmatarioSpotify("Spotify Fake Ltd", "") || firmatarioSpotify("Spotifyx", "") ||
		firmatarioSpotify("Spotify AB", "Altro") {
		t.Error("firmatarioSpotify sbagliato")
	}
	if firmatarioPer("Spotify") == nil || firmatarioPer("Netflix") != nil {
		t.Error("firmatarioPer sbagliato")
	}
	// catena: la data la guarda WinVerifyTrust (marca temporale); radice non fidata, catena a metà,
	// uso sbagliato, revocato: no
	if !catenaFirmaBuona(0) || !catenaFirmaBuona(0x1) || !catenaFirmaBuona(0x40|0x01000000) {
		t.Error("catena buona rifiutata")
	}
	for _, e := range []uint32{0x20, 0x10000, 0x10, 0x4, 0x8, 0x04000000, 0x20 | 0x1} {
		if catenaFirmaBuona(e) {
			t.Errorf("catena con errore %#x accettata", e)
		}
	}
}
