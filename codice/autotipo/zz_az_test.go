package autotipo

import "testing"

// 3.3.3: la voce Rockstar non deve andare bene per un launcher.exe qualsiasi.
func TestAZRockstarLauncherQualsiasi(t *testing.T) {
	v := Voce{Site: "Rockstar"}
	c := Contesto{Exe: "launcher.exe", Title: "Genshin Impact"}
	if Corrisponde(v, c) {
		t.Errorf("la voce Rockstar va bene per un launcher.exe qualsiasi (%q)", c.Title)
	}
	if !Corrisponde(v, Contesto{Exe: "chrome.exe", Host: "socialclub.rockstargames.com"}) {
		t.Errorf("la voce Rockstar non va più bene per il sito")
	}
}
