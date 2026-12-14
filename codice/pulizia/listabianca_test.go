package pulizia

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// sorpresa S-03: la lista bianca vale per tutte le varianti dei browser (canali Dev/Beta/Canary, Yandex,
// Brave Beta/Nightly, Opera/GX, Vivaldi, famiglia di Firefox), anche con "User Data" in nome corto.
func TestListaBiancaTuttiIBrowser(t *testing.T) {
	L, R := `C:\Users\a\AppData\Local\`, `C:\Users\a\AppData\Roaming\`
	radiciChromium := []string{
		L + `Google\Chrome\User Data`, L + `Google\Chrome Beta\User Data`, L + `Google\Chrome Dev\User Data`, L + `Google\Chrome SxS\User Data`,
		L + `Microsoft\Edge\User Data`, L + `Microsoft\Edge Beta\User Data`, L + `Microsoft\Edge Dev\User Data`, L + `Microsoft\Edge SxS\User Data`,
		L + `BraveSoftware\Brave-Browser\User Data`, L + `BraveSoftware\Brave-Browser-Beta\User Data`, L + `BraveSoftware\Brave-Browser-Nightly\User Data`,
		L + `Yandex\YandexBrowser\User Data`, L + `Vivaldi\User Data`, L + `Chromium\User Data`, L + `Thorium\User Data`,
		L + `Google\CHROME\USER DATA`, L + `Google\Chrome\USERDA~1`, L + `Microsoft\Edge Dev\USERDA~1`,
		L + `Packages\MSTeams_8wekyb3d8bbwe\LocalCache\Microsoft\MSTeams\EBWebView`, L + `Steam\htmlcache`,
	}
	personali := []string{`Default\Login Data`, `Default\Network\Cookies`, `Default\History`, `Default\Web Data`, `Local State`,
		`Profile 1\Local Storage\leveldb\000003.log`, `Default\IndexedDB\x`, `Default\Extensions\abc\1.0\cache\x.js`,
		`Default\Service Worker\Database\x`, `Default\LOGIND~1`, `Default`, `Profile 3`, `Default\Wallet\x`, `Default\Sync Data`,
		`Default\Cache.`, `Default\Cookies::$DATA`, `Default\Local Extension Settings\id\Cache`, ``}
	cache := []string{`Default\Cache`, `Default\Cache\Cache_Data\f_000001`, `Default\Code Cache\js\x`, `Default\GPUCache`, `GrShaderCache`,
		`ShaderCache\x`, `Profile 2\DawnWebGPUCache`, `Default\Service Worker\CacheStorage\abc`, `Default\Service Worker\ScriptCache\x`}
	for _, r := range radiciChromium {
		for _, p := range personali {
			if !PercorsoPersonale(strings.TrimSuffix(r+`\`+p, `\`)) {
				t.Errorf("deve essere protetto: %s\\%s", r, p)
			}
		}
		if strings.Contains(r, "~") {
			continue // con "User Data" in nome corto: protetto tutto, anche la cache (Tasso chiede prima il nome lungo)
		}
		for _, p := range cache {
			if PercorsoPersonale(r + `\` + p) {
				t.Errorf("cache, si deve poter togliere: %s\\%s", r, p)
			}
		}
	}
	// Opera e Opera GX: <radice>\<profilo>\<cache> e <radice>\<profilo>\Default\<cache>
	for _, base := range []string{R + `Opera Software`, L + `Opera Software`} {
		for _, p := range []string{`Opera Stable\Default\Login Data`, `Opera GX Stable\Cookies`, `Opera GX Stable\Default\Network\Cookies`, `Opera Stable`, `Opera Stable\Default`} {
			if !PercorsoPersonale(base + `\` + p) {
				t.Errorf("Opera: deve essere protetto: %s", p)
			}
		}
		for _, p := range []string{`Opera Stable\Default\Cache\x`, `Opera GX Stable\Cache`, `Opera GX Stable\GPUCache`, `Opera Stable\Default\Service Worker\CacheStorage`} {
			if PercorsoPersonale(base + `\` + p) {
				t.Errorf("Opera: cache da poter togliere: %s", p)
			}
		}
	}
	// famiglia di Firefox: cache solo dentro Profiles\<profilo>\
	fox := []string{L + `Mozilla\Firefox`, R + `Mozilla\Firefox`, R + `Waterfox`, L + `Waterfox`, R + `librewolf`, R + `Floorp`,
		R + `Moonchild Productions\Pale Moon`, R + `Thunderbird`}
	for _, r := range fox {
		for _, p := range []string{`Profiles\x.default\logins.json`, `Profiles\x.default\key4.db`, `Profiles\x.default\places.sqlite`,
			`Profiles\x.default\storage\default\x`, `Profiles\x.default`, `Profiles`, `profiles.ini`, `Profiles\x.default\extensions\a.xpi`} {
			if !PercorsoPersonale(r + `\` + p) {
				t.Errorf("deve essere protetto: %s\\%s", r, p)
			}
		}
		for _, p := range []string{`Profiles\x.default\cache2\entries\A`, `Profiles\x.default\startupCache`, `Profiles\x.default-release\cache2`} {
			if PercorsoPersonale(r + `\` + p) {
				t.Errorf("cache, si deve poter togliere: %s\\%s", r, p)
			}
		}
	}
	// una "User Data" in fondo a un profilo non apre una radice nuova (niente scorciatoie per la lista bianca)
	if !PercorsoPersonale(L + `Google\Chrome\User Data\Default\Extensions\x\User Data\Cache`) {
		t.Error("una User Data dentro un'estensione non deve diventare una radice nuova")
	}
	// fuori dai browser niente cambia: Edge Update, Teams classico (Ripristina Teams), Discord, Temp
	for _, p := range []string{L + `Microsoft\EdgeUpdate\Log`, R + `Microsoft\Teams\IndexedDB`, R + `Microsoft\Teams\Local Storage`,
		R + `discord\Cache`, L + `Temp\Login Data`, L + `Temp\cookies`, L + `Google\DriveFS\Logs`, L + `Mozilla\updates\x`} {
		if PercorsoPersonale(p) {
			t.Errorf("fuori dai browser, non deve essere protetto: %s", p)
		}
	}
}

// La cartella delle chat di Telegram Desktop è protetta dovunque, ma il suo nome non è scritto nel programma.
func TestImpronteSempre(t *testing.T) {
	if !NomeSempre("tdata") || !NomeSempre("TDATA ") || !PercorsoPersonale(`C:\Users\a\AppData\Roaming\Telegram Desktop\tdata\x`) {
		t.Error("tdata non protetta")
	}
	if NomeSempre("tdat") || NomeSempre("data") {
		t.Error("impronta troppo larga")
	}
}

// sorpresa S-01: nei file che finiscono dentro Tasso.exe (stringhe del codice Go, pagine e traduzioni)
// non ci sono nomi di file personali dei browser, di portafogli di criptovalute o della cartella di
// Telegram: sono quello che cercano gli antivirus per riconoscere i programmi che rubano dati.
// I commenti Go non finiscono nell'exe e non contano; i commenti PowerShell sì (stanno nelle stringhe).
func TestNienteNomiDaAntivirus(t *testing.T) {
	vietati := []string{"login data", "key4.db", "key3.db", "logins.json", "signons.sqlite", "cookies.sqlite", "formhistory",
		"places.sqlite", "web data", "local state", "wallet", "tdata", "leveldb", "cert9.db", "secure preferences", "sessionstore",
		"extension cookies", "metamask", "electrum", "bitcoin", "ethereum", "monero", "seed phrase", "mnemonic"}
	// già nella 3.3.1 pubblicata, fuori dai browser: Ripristina Teams (steps_office.go) svuota apposta IndexedDB e
	// Local Storage di Teams; dock_negozi.go legge loginusers.vdf di Steam (non vietati qui).
	re := regexp.MustCompile(`(^|[^a-z])(` + strings.ReplaceAll(strings.Join(vietati, "|"), ".", `\.`) + `)`)
	controlla := func(nome, testo string) {
		if m := re.FindStringSubmatch(strings.ToLower(testo)); m != nil {
			t.Errorf("%s: contiene %q", nome, m[2])
		}
	}
	radice := ".."
	gos, _ := filepath.Glob(filepath.Join(radice, "*.go"))
	sub, _ := filepath.Glob(filepath.Join(radice, "*", "*.go"))
	gos = append(gos, sub...)
	if len(gos) < 50 {
		t.Fatalf("trovati solo %d file .go", len(gos))
	}
	fs := token.NewFileSet()
	for _, f := range gos {
		if strings.HasSuffix(f, "_test.go") || strings.Contains(f, "third_party") {
			continue
		}
		af, err := parser.ParseFile(fs, f, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		ast.Inspect(af, func(n ast.Node) bool {
			if b, ok := n.(*ast.BasicLit); ok && b.Kind == token.STRING {
				if v, err := strconv.Unquote(b.Value); err == nil {
					controlla(fs.Position(b.Pos()).String(), v)
				}
			}
			return true
		})
	}
	altri, _ := filepath.Glob(filepath.Join(radice, "ui", "*.html"))
	j, _ := filepath.Glob(filepath.Join(radice, "i18n", "*.json"))
	for _, f := range append(altri, j...) {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		controlla(f, string(b))
	}
}
