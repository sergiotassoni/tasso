package main

import "testing"

// assemblaggio 3.3.2 (Caccia BUG-02): l'aggiornamento accetta un certificato RINNOVATO di Sergio (stesso
// nome esatto, emittente Certum, firma valida per Windows) anche se città, provincia o altri campi del
// soggetto cambiano. Tutto il resto resta rifiutato. Le stesse prove girano anche su Linux
// (collaudo/assemblaggio-1/strumenti/prova_firma.sh), con le funzioni vere copiate dal codice.
func TestAssemblaggioFirmaCertificatoRinnovato(t *testing.T) {
	certum := []string{"CN=Certum Code Signing 2021 CA", "O=Asseco Data Systems S.A.", "C=PL"}
	altraCA := []string{"CN=Sectigo Public Code Signing CA R36", "O=Sectigo Limited", "C=GB"}
	finta := []string{"CN=Certum Code Signing 2021 CA", "O=Asseco Data Systems S.A.", "C=PL"} // nome uguale, ma la firma non è valida (sotto)
	vero := "CN=Open Source Developer Sergio Tassoni, O=Open Source Developer, L=Arcola, S=Liguria, C=IT"
	cur := sigFull{sigInfo{Status: "Valid", Subject: vero}, certum}
	f := func(stato, soggetto string, emittente []string) sigFull {
		return sigFull{sigInfo{Status: stato, Subject: soggetto}, emittente}
	}
	casi := []struct {
		nome string
		nw   sigFull
		ok   bool
	}{
		{"stesso certificato", f("Valid", vero, certum), true},
		{"rinnovato: altra città e provincia", f("Valid", "CN=Open Source Developer Sergio Tassoni, O=Open Source Developer, L=Genova, S=Liguria, C=IT", certum), true},
		{"rinnovato: un campo in più", f("Valid", "E=x@y.it, CN=Open Source Developer Sergio Tassoni, O=Open Source Developer, L=Arcola, S=Liguria, C=IT", certum), true},
		{"…Tassoni Fake", f("Valid", "CN=Open Source Developer Sergio Tassoni Fake, O=Open Source Developer, L=Arcola, S=Liguria, C=IT", certum), false},
		{"maiuscole diverse", f("Valid", "CN=OPEN SOURCE DEVELOPER SERGIO TASSONI, O=Open Source Developer, L=Arcola, S=Liguria, C=IT", certum), false},
		{"nome con virgola tra virgolette", f("Valid", `CN="Open Source Developer Sergio Tassoni, Fake", O=Open Source Developer, C=IT`, certum), false},
		{"due CN", f("Valid", "CN=Open Source Developer Sergio Tassoni, CN=Altro, C=IT", certum), false},
		{"CN con un altro attributo (+)", f("Valid", "CN=Open Source Developer Sergio Tassoni + OU=Altro, C=IT", certum), false},
		{"senza CN", f("Valid", "O=Open Source Developer Sergio Tassoni, C=IT", certum), false},
		{"CN uguale, emittente diverso (soggetto rinnovato)", f("Valid", "CN=Open Source Developer Sergio Tassoni, O=Open Source Developer, L=Genova, C=IT", altraCA), false},
		{"soggetto identico, emittente diverso", f("Valid", vero, altraCA), false},
		{"firma non valida", f("HashMismatch", vero, finta), false},
		{"firma non valida (certificato rinnovato)", f("NotTrusted", "CN=Open Source Developer Sergio Tassoni, L=Genova, C=IT", certum), false},
		{"non firmato", f("NotSigned", "", nil), false},
	}
	for _, c := range casi {
		if got := firmaAggDecisione(cur, c.nw) == ""; got != c.ok {
			t.Errorf("%s: accettato=%v, voglio %v (%s)", c.nome, got, c.ok, firmaAggDecisione(cur, c.nw))
		}
	}
	// questo Tasso non firmato (prova) o con firma che Windows ora non verifica: mai
	if firmaAggDecisione(f("", "", nil), f("Valid", vero, certum)) == "" {
		t.Error("prova non firmata aggiornata")
	}
	if firmaAggDecisione(f("UnknownError", vero, certum), f("Valid", vero, certum)) == "" {
		t.Error("firma attuale non verificabile: aggiornata lo stesso")
	}
	// un Tasso firmato da qualcun altro (non Sergio) resta con la regola di prima: soggetto identico
	altro := f("Valid", "CN=Mario Rossi, L=Roma, C=IT", certum)
	if firmaAggDecisione(altro, f("Valid", "CN=Mario Rossi, L=Milano, C=IT", certum)) == "" {
		t.Error("soggetto diverso accettato per un firmatario che non è Sergio")
	}
	// la copia in Programmi (copiaFirmata) usa soggettoDiTasso: stesse regole del CN
	for s, voglio := range map[string]bool{
		vero: true,
		`CN="Open Source Developer Sergio Tassoni, Fake", C=IT`: false,
		"CN=Open Source Developer Sergio Tassoni, CN=Altro":     false,
		"CN=Open Source Developer Sergio Tassoni Fake":          false,
		"": false,
	} {
		if soggettoDiTasso(s) != voglio {
			t.Errorf("soggettoDiTasso(%q) = %v", s, !voglio)
		}
	}
}
