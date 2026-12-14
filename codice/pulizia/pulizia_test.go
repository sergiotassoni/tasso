package pulizia

import (
	"regexp"
	"strings"
	"testing"
)

// I dati personali dei browser e i salvataggi dei giochi non si toccano mai, le cache sì.
func TestPercorsoPersonale(t *testing.T) {
	no := []string{
		`C:\Users\Mario\AppData\Local\Google\Chrome\User Data\Default\Network\Cookies`,
		`C:\Users\Mario\AppData\Local\Google\Chrome\User Data\Default\Login Data`,
		`C:\Users\Mario\AppData\Local\Google\Chrome\User Data\Default\History`,
		`C:\Users\Mario\AppData\Local\Google\Chrome\User Data\Default\Local Storage\leveldb`,
		`C:\Users\Mario\AppData\Local\Google\Chrome\User Data\Local State`,
		`C:\Users\Mario\AppData\Local\Microsoft\Edge\User Data\Profile 1\IndexedDB`,
		`C:\Users\Mario\AppData\Local\BraveSoftware\Brave-Browser\User Data\Default\Bookmarks`,
		`C:\Users\Mario\AppData\Local\Vivaldi\User Data\Default\Web Data`,
		`C:\Users\Mario\AppData\Roaming\Opera Software\Opera GX Stable\Cookies`,
		`C:\Users\Mario\AppData\Roaming\Mozilla\Firefox\Profiles\ab12.default\logins.json`,
		`C:\Users\Mario\AppData\Roaming\Mozilla\Firefox\Profiles\ab12.default\key4.db`,
		`C:\Users\Mario\AppData\Roaming\Mozilla\Firefox\Profiles\ab12.default\places.sqlite`,
		`c:\users\mario\appdata\local\google\chrome\user data\default\COOKIES`,
		`C:\Users\Mario\Saved Games\Elden Ring`,
		`C:\Users\Mario\AppData\Local\Pippo\Saved\SaveGames\slot1.sav`,
		`C:\Users\Mario\AppData\Roaming\Telegram Desktop\tdata\x`,
	}
	for _, p := range no {
		if !PercorsoPersonale(p) {
			t.Errorf("dovrebbe essere personale: %s", p)
		}
	}
	si := []string{
		`C:\Users\Mario\AppData\Local\Google\Chrome\User Data\Default\Cache\Cache_Data`,
		`C:\Users\Mario\AppData\Local\Google\Chrome\User Data\Default\Code Cache\js`,
		`C:\Users\Mario\AppData\Local\Google\Chrome\User Data\GrShaderCache`,
		`C:\Users\Mario\AppData\Local\Google\Chrome\User Data\Default\Service Worker\CacheStorage`,
		`C:\Users\Mario\AppData\Local\Opera Software\Opera GX Stable\Cache`,
		`C:\Users\Mario\AppData\Local\Mozilla\Firefox\Profiles\ab12.default\cache2`,
		// fuori dai browser i nomi dei browser non contano: "Ripristina Teams" svuota apposta IndexedDB
		`C:\Users\Mario\AppData\Roaming\Microsoft\Teams\IndexedDB`,
		`C:\Users\Mario\AppData\Roaming\Microsoft\Teams\Local Storage`,
		`C:\Users\Mario\AppData\Roaming\discord\Cache`,
		`C:\Windows\ServiceProfiles\NetworkService\AppData\Local\Temp`,
		`C:\Windows\Temp`,
		`C:\Users\Mario\AppData\Local\EpicGamesLauncher\Saved\webcache`,
		`C:\Users\Mario\AppData\Local\Microsoft\Windows\WER\ReportArchive`,
	}
	for _, p := range si {
		if PercorsoPersonale(p) {
			t.Errorf("non dovrebbe essere personale: %s", p)
		}
	}
	if !NomeSempre("SaveGames") || NomeSempre("Cookies") || NomeSempre("Cache") {
		t.Error("NomeSempre sbagliato")
	}
}

// Lo script dei browser svuota solo le cartelle di cache dell'elenco (SottoCache, SottoSitiInstallati)
// e non nomina mai cookie, cronologia, password o dati dei siti.
func TestScriptBrowserSoloCache(t *testing.T) {
	low := strings.ToLower(PSBrowserRoots)
	for _, vietato := range []string{"cookies", "login data", "history", "local storage", "indexeddb", "web data", "bookmarks", "logins.json", "key4.db", "places.sqlite", "session storage"} {
		if strings.Contains(low, "'"+vietato) || strings.Contains(low, `\`+vietato) {
			t.Errorf("lo script dei browser nomina %q", vietato)
		}
	}
	// le liste di sottocartelle dentro lo script = SottoCache e SottoSitiInstallati
	re := regexp.MustCompile(`foreach \(\$s in @\(([^)]*)\)\)`)
	m := re.FindAllStringSubmatch(PSBrowserRoots, -1)
	if len(m) != 2 {
		t.Fatalf("attese 2 liste di sottocartelle nello script, trovate %d", len(m))
	}
	q := func(l []string) string {
		var p []string
		for _, s := range l {
			p = append(p, "'"+s+"'")
		}
		return strings.Join(p, ", ")
	}
	if m[0][1] != q(SottoCache) {
		t.Errorf("cache nello script:\n %s\nin Go:\n %s", m[0][1], q(SottoCache))
	}
	if m[1][1] != q(SottoSitiInstallati) {
		t.Errorf("siti installati nello script:\n %s\nin Go:\n %s", m[1][1], q(SottoSitiInstallati))
	}
	for _, s := range append(append([]string{}, SottoCache...), SottoSitiInstallati...) {
		if PercorsoPersonale(`C:\Users\M\AppData\Local\Google\Chrome\User Data\Default\` + s) {
			t.Errorf("una cartella di cache dell'elenco risulta personale: %s", s)
		}
	}
	for _, b := range []string{"'Chrome'", "'Edge'", "'Brave'", "'Vivaldi'", "'Opera'", "'Firefox'"} {
		if !strings.Contains(PSBrowserRoots, b) {
			t.Errorf("manca il browser %s", b)
		}
	}
	// ogni cartella dei browser dello script è anche una radice dei browser in Go (lì valgono i nomi personali)
	for _, r := range []string{`Google\Chrome\User Data`, `Microsoft\Edge\User Data`, `BraveSoftware\Brave-Browser\User Data`, `Vivaldi\User Data`, `Opera Software`, `Mozilla\Firefox\Profiles`} {
		if !strings.Contains(PSBrowserRoots, "'"+r+"'") {
			t.Errorf("lo script non ha %s", r)
		}
		if !PercorsoPersonale(`C:\U\AppData\Local\` + r + `\Default\Cookies`) {
			t.Errorf("%s non è fra le radici dei browser in Go", r)
		}
	}
}

// giro 2 (N-06): la seconda rete protegge anche estensioni, dati dell'account, File System, la
// Database dei Service Worker, altri nomi dei salvataggi e i nomi corti 8.3 dentro i browser.
func TestPercorsoPersonaleGiro2(t *testing.T) {
	ch := `C:\Users\Mario\AppData\Local\Google\Chrome\User Data\Default\`
	for _, p := range []string{
		ch + `Extensions`, ch + `Extensions\abcdef\1.0\manifest.json`, ch + `Extension Rules`, ch + `Extension Scripts\000003.log`,
		ch + `Extension State`, ch + `Account Web Data`, ch + `Account Web Data-journal`, ch + `File System\000\t\00\1`,
		ch + `Service Worker\Database`, ch + `Service Worker\Database\MANIFEST-000001`, ch + `SERVICE WORKER\database`,
		ch + `LOGIND~1`, ch + `EXTENS~1\x`, `C:\Users\Mario\AppData\Local\Microsoft\Edge\User Data\Profile 2\Managed Extension Settings`,
		`C:\Users\Mario\AppData\Roaming\Mozilla\Firefox\Profiles\x.default\extensions\a.xpi`,
		`C:\Users\Mario\AppData\Local\Gioco\SaveData\slot1`, `C:\Users\Mario\Documents\My Games\Skyrim\Saves\a.ess`,
		`C:\Users\Mario\AppData\Local\Gioco\Save Data`,
	} {
		if !PercorsoPersonale(p) {
			t.Errorf("deve essere protetto: %s", p)
		}
	}
	for _, p := range []string{
		ch + `Cache\Cache_Data\f_000001`, ch + `Code Cache\js`, ch + `GPUCache`, ch + `Service Worker\CacheStorage\x`,
		ch + `Service Worker\ScriptCache\y`, `C:\Users\MARIOR~1\AppData\Local\Temp\abc.tmp`, `C:\Users\Mario\AppData\Local\Temp\Database`,
		`C:\Users\Mario\AppData\Local\Temp\Extensions`, `C:\Users\Mario\AppData\Local\Temp\~DF12.tmp`,
	} {
		if PercorsoPersonale(p) {
			t.Errorf("non deve essere protetto: %s", p)
		}
	}
	for n, vuole := range map[string]bool{"LOGIND~1": true, "MARIOR~12": true, "abc~1.tmp": true, "~DF12.tmp": false, "~$doc.docx": false, "a~b": false, "Cache": false, "x~": false} {
		if ForseNomeCorto(n) != vuole {
			t.Errorf("ForseNomeCorto(%q) != %v", n, vuole)
		}
	}
}
