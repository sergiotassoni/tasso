package autotipo

import "testing"

// Lotto C (3.3.3): C3A-N1 + C3B-N3, C3A-N6, G1-N8.

func TestLottoCOspitiDiTutti(t *testing.T) {
	google := Voce{Site: "Google"}
	no := []string{
		"https://sites.google.com/view/truffa", "https://script.google.com/macros/s/abc/exec",
		"https://docs.google.com/forms/d/e/abc/viewform", "https://drive.google.com/x",
		"https://storage.googleapis.com/x/login.html",
	}
	for _, u := range no {
		if Corrisponde(google, Contesto{Host: u, Exe: "chrome.exe"}) {
			t.Errorf("voce Google proposta su %s", u)
		}
	}
	if !Corrisponde(google, Contesto{Host: "https://accounts.google.com/signin", Exe: "chrome.exe"}) {
		t.Error("voce Google non proposta su accounts.google.com")
	}
	libero := Voce{Site: "Libero"}
	if Corrisponde(libero, Contesto{Host: "digilander.libero.it/chiunque", Exe: "chrome.exe"}) {
		t.Error("voce Libero proposta su digilander.libero.it")
	}
	if !Corrisponde(libero, Contesto{Host: "login.libero.it", Exe: "chrome.exe"}) {
		t.Error("voce Libero non proposta su login.libero.it")
	}
	// l'indirizzo esatto scritto nella voce vale
	mia := Voce{Site: "Il mio sito", Web: "sites.google.com"}
	if !Corrisponde(mia, Contesto{Host: "https://sites.google.com/view/mio", Exe: "msedge.exe"}) {
		t.Error("voce con l'indirizzo esatto sites.google.com non proposta")
	}
}

func TestLottoCSuffissiPubblici(t *testing.T) {
	diversi := [][2]string{
		{"vittima.synology.me", "truffa.synology.me"},
		{"vittima.myfritz.net", "truffa.myfritz.net"},
		{"vittima.ddns.net", "truffa.ddns.net"},
		{"vittima.hopto.org", "truffa.hopto.org"},
		{"vittima.dyndns.org", "truffa.dyndns.org"},
		{"vittima.blogspot.it", "truffa.blogspot.it"},
		{"vittima.tumblr.com", "truffa.tumblr.com"},
		{"vittima.itch.io", "truffa.itch.io"},
		{"vittima.co.it", "truffa.co.it"},
		{"vittima.github.io", "truffa.github.io"},
		{"a.eu.org", "b.eu.org"},
	}
	for _, c := range diversi {
		if StessoSito(c[0], c[1]) {
			t.Errorf("%s e %s valgono come lo stesso sito", c[0], c[1])
		}
	}
	uguali := [][2]string{
		{"accounts.google.com", "mail.google.com"},
		{"www.bbc.co.uk", "news.bbc.co.uk"},
		{"login.libero.it", "mail.libero.it"},
		{"store.steampowered.com", "help.steampowered.com"},
		{"signin.aws.amazon.com", "www.amazon.com"},
		{"login.microsoftonline.com", "microsoftonline.com"},
		{"secure.poste.it", "www.poste.it"},
	}
	for _, c := range uguali {
		if !StessoSito(c[0], c[1]) {
			t.Errorf("%s e %s non valgono più come lo stesso sito (%s / %s)", c[0], c[1], Registrabile(c[0]), Registrabile(c[1]))
		}
	}
	casi := map[string]string{
		"accounts.google.com":       "google.com",
		"www.bbc.co.uk":             "bbc.co.uk",
		"google.com":                "google.com",
		"co.uk":                     "co.uk",
		"a.b.c.blogspot.com":        "c.blogspot.com",
		"x.compute.amazonaws.com":   "x.compute.amazonaws.com",
		"y.x.compute.amazonaws.com": "y.x.compute.amazonaws.com",
	}
	for h, w := range casi {
		if g := Registrabile(h); g != w {
			t.Errorf("Registrabile(%s) = %s, voglio %s", h, g, w)
		}
	}
}

func TestLottoCBrowserNuovi(t *testing.T) {
	for _, b := range []string{"avastbrowser.exe", "avgbrowser.exe", "ccleanerbrowser.exe", "nortonbrowser.exe", "whale.exe",
		"comet.exe", "mullvadbrowser.exe", "palemoon.exe", "tor.exe", "iridium.exe", "maxthon.exe", "sidekick.exe"} {
		if !Browser[b] {
			t.Errorf("%s non è tra i browser", b)
		}
		// in un browser senza indirizzo leggibile la voce non si propone, anche se il titolo corrisponde
		if Corrisponde(Voce{Site: "Steam", Win: "Steam*"}, Contesto{Exe: b, Title: "Steam - accedi"}) {
			t.Errorf("%s: voce proposta dal titolo", b)
		}
	}
}

func TestLottoCAttesaStrana(t *testing.T) {
	for _, a := range []string{"1e30", "inf", "+Inf", "NaN", "1e30s", "4000"} {
		if _, err := leggiDurata(a); err == nil {
			t.Errorf("{ATTESA %s} accettata", a)
		}
	}
	if d, err := leggiDurata("2s"); err != nil || d.Seconds() != 2 {
		t.Errorf("{ATTESA 2s}: %v %v", d, err)
	}
}

func TestLottoCSchemiEHttp(t *testing.T) {
	for _, a := range []string{"view-source:https://google.com", "blob:https://google.com/x", "ftp://google.com", "javascript://google.com"} {
		if h := NormHost(a); h != "" {
			t.Errorf("NormHost(%q) = %q, voglio vuoto", a, h)
		}
	}
	for _, a := range []string{"https://google.com", "google.com/login", "http://google.com", "accounts.google.com"} {
		if NormHost(a) == "" {
			t.Errorf("NormHost(%q) vuoto", a)
		}
	}
	si := []string{"http://banca-esempio.it/login", "HTTP://google.com", "http://8.8.8.8/"}
	no := []string{"https://banca-esempio.it", "banca-esempio.it", "http://192.168.1.1", "http://localhost:8080", "http://fritz.box", "http://nas.local/"}
	for _, a := range si {
		if !NonProtetta(a) {
			t.Errorf("NonProtetta(%q) = false", a)
		}
	}
	for _, a := range no {
		if NonProtetta(a) {
			t.Errorf("NonProtetta(%q) = true", a)
		}
	}
}
