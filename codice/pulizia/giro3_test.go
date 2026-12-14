package pulizia

import "testing"

// giro 3 (G3-02): il nome della cartella dell'utente (o di una cartella sopra il profilo) non conta:
// si guarda solo la parte dentro AppData (o dentro il profilo). Un utente "Vivaldi" deve poter pulire
// il suo Temp, ma i cookie del suo Chrome restano protetti.
func TestG3NomeUtenteNonConta(t *testing.T) {
	utenti := []string{"Vivaldi", "Yandex", "Chromium", "Floorp", "Waterfox", "LibreWolf", "Thunderbird", "Saves",
		"Save Data", "SaveData", "SaveGames", "Saved Games", "My Games", "Telegram", "tdata", "User Data", "EBWebView",
		"htmlcache", "Opera Software", "BraveSoftware", "Profiles", "Mozilla", "Google", "AppData", "VIVALDI"}
	for _, u := range utenti {
		pulibili := []string{
			`C:\Users\` + u + `\AppData\Local\Temp\abc.tmp`,
			`C:\Users\` + u + `\AppData\Local\Temp`,
			`C:\Users\` + u + `\AppData\Roaming\discord\Cache\x`,
			`C:\Users\` + u + `\AppData\Local\Google\Chrome\User Data\Default\Cache\Cache_Data\f_1`,
			`C:\Users\` + u + `\AppData\Local\Microsoft\Windows\INetCache\IE\x`,
			`D:\Profili\` + u + `\AppData\Local\Temp\x`,      // profilo spostato
			`D:\` + u + `\Utenti\Mario\AppData\Local\Temp\x`, // cartella sopra il profilo
			`\\?\C:\Users\` + u + `\AppData\Local\Temp\x`,
			`C:\Users\` + u + `\AppData\LocalLow\Intel\ShaderCache\x`,
		}
		for _, p := range pulibili {
			if PercorsoPersonale(p) {
				t.Errorf("utente %q: non deve essere protetto: %s", u, p)
			}
		}
		protetti := []string{
			`C:\Users\` + u + `\AppData\Local\Google\Chrome\User Data\Default\Network\Cookies`,
			`C:\Users\` + u + `\AppData\Roaming\Mozilla\Firefox\Profiles\x.default\places.sqlite`,
			`C:\Users\` + u + `\AppData\Local\Vivaldi\User Data\Default\History`,
			`C:\Users\` + u + `\AppData\Local\Pippo\Saved\SaveGames\slot1.sav`,
			`C:\Users\` + u + `\Saved Games\Elden Ring`,
			`C:\Users\` + u + `\AppData\Roaming\Telegram Desktop\tdata\x`,
			`C:\Users\` + u + `\AppData\Local\Steam\htmlcache\Cookies`,
		}
		for _, p := range protetti {
			if !PercorsoPersonale(p) {
				t.Errorf("utente %q: deve restare protetto: %s", u, p)
			}
		}
	}
	// fuori dal profilo si guarda tutto il percorso (salvataggi su un altro disco, Steam in Programmi)
	for _, p := range []string{`D:\Giochi\Saves\slot1`, `C:\Program Files (x86)\Steam\config\htmlcache\Cookies`, `E:\My Games\x`,
		`C:\Users\a\AppData\Local\Google\Chrome\User Data\Default\Cache\..\Login Data`} {
		if !PercorsoPersonale(p) {
			t.Errorf("deve restare protetto: %s", p)
		}
	}
	for _, p := range []string{`C:\Program Files (x86)\Steam\config\htmlcache\Cache\x`, `C:\Windows\ServiceProfiles\LocalService\AppData\Local\Temp\x`} {
		if PercorsoPersonale(p) {
			t.Errorf("non deve essere protetto: %s", p)
		}
	}
}
