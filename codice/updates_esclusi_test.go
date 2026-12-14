package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// 3.3.2, prova sul PC di Sergio: la spunta tolta a proCertum SmartSign tornava dopo "Cerca
// aggiornamenti" (il localStorage della pagina SetHtml non c'è). Ora l'elenco è in settings.json.
func TestUpdEsclusiCambia(t *testing.T) {
	l := updEsclusiCambia(nil, []string{"certum.procertumsmartsign", "n:procertum smartsign"}, true)
	if len(l) != 2 {
		t.Fatalf("esclusi: %v", l)
	}
	// stessa chiave con maiuscole diverse: niente doppioni
	l = updEsclusiCambia(l, []string{"Certum.proCertumSmartSign"}, true)
	if len(l) != 2 {
		t.Errorf("doppione: %v", l)
	}
	// chiavi non valide: ignorate
	l = updEsclusiCambia(l, []string{"", "n:", "a\nb", "Nome…", strings.Repeat("x", 300)}, true)
	if len(l) != 2 {
		t.Errorf("chiavi non valide entrate: %v", l)
	}
	// rimessa la spunta: tolte tutte e due
	l = updEsclusiCambia(l, []string{"certum.procertumsmartsign", "n:procertum smartsign"}, false)
	if len(l) != 0 {
		t.Errorf("rimessa la spunta, resta: %v", l)
	}
	// al massimo updEsclusiMax: restano le più recenti
	var molte []string
	for i := 0; i < updEsclusiMax+20; i++ {
		molte = updEsclusiCambia(molte, []string{"id.n" + strings.Repeat("a", i%5) + string(rune('a'+i%26)) + itoaTest(i)}, true)
	}
	if len(molte) != updEsclusiMax || molte[len(molte)-1] != "id.n"+strings.Repeat("a", (updEsclusiMax+19)%5)+string(rune('a'+(updEsclusiMax+19)%26))+itoaTest(updEsclusiMax+19) {
		t.Errorf("limite: %d", len(molte))
	}
}

func itoaTest(i int) string { b, _ := json.Marshal(i); return string(b) }

// La scelta resta su disco: salvata, riletta da settings.json dopo un riavvio di Tasso.
func TestUpdEsclusiSalvatiSuDisco(t *testing.T) {
	app, _ := preparaApp(t)
	vecchie, vecchieRO, vecchioG := settings, settingsReadOnly, settingsGrezzo
	t.Cleanup(func() { settings, settingsReadOnly, settingsGrezzo = vecchie, vecchieRO, vecchioG })
	settings, settingsReadOnly, settingsGrezzo = Settings{Mode: "normale"}, false, nil
	if r := updEscludi([]string{"certum.procertumsmartsign", "n:procertum smartsign"}); r != "ok" {
		t.Fatalf("updEscludi: %q", r)
	}
	b, err := os.ReadFile(filepath.Join(app, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if a, _ := m["updEsclusi"].([]any); len(a) != 2 {
		t.Fatalf("su disco: %v", m["updEsclusi"])
	}
	// "riavvio": impostazioni vuote, rilette dal file
	settings, settingsGrezzo = Settings{}, nil
	loadSettings()
	if l := updEsclusiElenco(); len(l) != 2 || l[0] != "certum.procertumsmartsign" {
		t.Fatalf("dopo il riavvio: %v", l)
	}
	if v, _ := getSettings()["updEsclusi"].([]any); len(v) != 2 {
		t.Errorf("la pagina non li vede: %v", getSettings()["updEsclusi"])
	}
	if r := updIncludi([]string{"Certum.proCertumSmartSign", "n:procertum smartsign"}); r != "ok" {
		t.Fatalf("updIncludi: %q", r)
	}
	if l := updEsclusiElenco(); len(l) != 0 {
		t.Errorf("rimessa la spunta, resta: %v", l)
	}
}

// La parte della pagina: le funzioni di ui/index.html provate con node (se c'è). giro 4 (G4-03): la
// spunta tolta (con o senza id) riguarda un solo programma: nome esatto + versione + fonte, o l'id.
// Mai una famiglia (Python 3.11 / 3.12, .NET 6 / 8).
func TestUpdEsclusiPagina(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node non c'è")
	}
	b, err := os.ReadFile(filepath.Join("ui", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, "-e", updPaginaJS(t, b)).CombinedOutput()
	if err != nil || len(strings.TrimSpace(string(out))) > 0 {
		t.Fatalf("node: %v\n%s", err, out)
	}
}

// updPaginaJS: le funzioni della pagina con le prove (updPaginaProve).
func updPaginaJS(t *testing.T, b []byte) string {
	var js []string
	for _, f := range []string{"updNomeBase", "updEsatta", "updChiaviNo", "updEsclusa", "updLega"} {
		m := regexp.MustCompile(`(?m)^function ` + f + `\(.*$`).Find(b)
		if m == nil {
			t.Fatalf("manca %s in index.html", f)
		}
		js = append(js, string(m))
	}
	if !strings.Contains(string(b), "goUpdEscludi") || !strings.Contains(string(b), "goUpdIncludi") || strings.Contains(string(b), "tassoUpdNo") {
		t.Fatal("la pagina non salva le esclusioni in Tasso")
	}
	return strings.Join(js, "\n") + updPaginaProve
}

const updPaginaProve = `
let UPD_NO = new Set(['Certum.proCertumSmartSign'].map(x => x.toLowerCase()));
const ok = (c, m) => { if (!c) { console.log('FALLITO: ' + m); process.exitCode = 1; } };
const togli = (id, n, v, s) => updChiaviNo(id, n, v, s).forEach(k => UPD_NO.add(k));
const rimetti = (id, n, v, s) => updChiaviNo(id, n, v, s).forEach(k => UPD_NO.delete(k));
ok(updEsclusa('Certum.proCertumSmartSign', 'proCertum SmartSign', '10.1', 'winget'), 'id uguale');
ok(updEsclusa('certum.procertumsmartsign', 'proCertum SmartSign 10.2', '10.2', 'winget'), 'id con maiuscole diverse');
ok(!updEsclusa('Mozilla.Firefox', 'Mozilla Firefox', '120', 'winget'), 'un altro programma');
ok(updChiaviNo('Igor.7zip', '7-Zip 23.01 (x64)', '23.01', 'winget').length === 2 && updChiaviNo('Igor.7zip', '7-Zip 23.01 (x64)', '23.01', 'winget')[1].indexOf('f:') === 0, 'con id: id e nome esatto f:');
ok(updChiaviNo('n:Foo', 'Foo', '1.0', '').length === 1 && updChiaviNo('n:Foo', 'Foo', '1.0', '')[0] === 'e:foo|1.0|', 'senza id: solo nome esatto');
ok(updChiaviNo('', '', '', '').length === 0, 'niente nome, niente chiave');
ok(updChiaviNo('', 'x'.repeat(400), 'v'.repeat(100), 's'.repeat(100))[0].length <= 260, 'chiave non troppo lunga');
ok(new TextEncoder().encode(updChiaviNo('', '程序'.repeat(150), '1.0', 'winget')[0]).length <= 250, 'G5-03: chiave non troppo lunga in byte (lettere non latine)');
ok(new TextEncoder().encode(updChiaviNo('', '|'.repeat(150), '1.0', 'winget')[0]).length <= 250, 'G5-03: chiave con tanti | non troppo lunga');
// G4-03: Python 3.11 tolto quando winget NON dava l'id
UPD_NO = new Set();
togli('n:Python 3.11.5 (64-bit)', 'Python 3.11.5 (64-bit)', '3.11.5', 'winget');
ok(!updEsclusa('Python.Python.3.12', 'Python 3.12.1 (64-bit)', '3.12.1', 'winget'), 'python 3.12 con id NON va tolto');
ok(!updEsclusa('', 'Python 3.12.1 (64-bit)', '3.12.1', 'winget'), 'python 3.12 senza id NON va tolto');
ok(updEsclusa('', 'Python 3.11.5 (64-bit)', '3.11.5', 'winget'), 'python 3.11 ancora senza id: tolto');
ok(!updEsclusa('', 'Python 3.11.5 (64-bit)', '3.11.5', 'msstore'), 'stesso nome ma altra fonte: non tolto');
// poi winget dà l'id dello stesso programma: resta tolto e la scelta si lega al suo id
ok(updEsclusa('Python.Python.3.11', 'Python 3.11.5 (64-bit)', '3.11.5', 'winget'), 'tolto senza id, poi con id: resta tolto');
{ const l = updLega('Python.Python.3.11', 'Python 3.11.5 (64-bit)', '3.11.5', 'winget'); ok(l && l.su[0] === 'python.python.3.11' && l.su[1].indexOf('f:') === 0 && l.giu[0].indexOf('e:') === 0, 'si lega all id (e: diventa f:)'); }
ok(updLega('Python.Python.3.11', 'Python 3.11.5 (64-bit)', '3.11.5', 'winget') === null, 'legato una volta sola');
ok(updLega('Python.Python.3.12', 'Python 3.12.1 (64-bit)', '3.12.1', 'winget') === null, 'il 3.12 non si lega');
ok(updEsclusa('', 'Python 3.11.5 (64-bit)', '3.11.5', 'winget'), 'legato: senza id resta tolto');
ok(!updEsclusa('Altro.Python', 'Python 3.11.5 (64-bit)', '3.11.5', 'winget'), 'G5-03: legato a un id, un altro id con lo stesso nome NON è tolto');
ok(updLega('Altro.Python', 'Python 3.11.5 (64-bit)', '3.11.5', 'winget') === null, 'G5-03: ...e non si lega');
ok(updEsclusa('Python.Python.3.11', 'Python 3.11.9 (64-bit)', '3.11.9', 'winget'), 'legato: resta tolto anche con versione nuova');
ok(!updEsclusa('Python.Python.3.12', 'Python 3.12.1 (64-bit)', '3.12.1', 'winget'), 'python 3.12 ancora spuntato');
// rimettere la spunta al 3.12 non tocca il 3.11
rimetti('Python.Python.3.12', 'Python 3.12.1 (64-bit)', '3.12.1', 'winget');
ok(updEsclusa('Python.Python.3.11', 'Python 3.11.9 (64-bit)', '3.11.9', 'winget'), 'spunta al 3.12: il 3.11 resta tolto');
// G4-03: .NET 6 senza id non toglie .NET 8
UPD_NO = new Set();
togli('n:Microsoft .NET Runtime - 6.0.25 (x64)', 'Microsoft .NET Runtime - 6.0.25 (x64)', '6.0.25', 'winget');
ok(!updEsclusa('Microsoft.DotNet.Runtime.8', 'Microsoft .NET Runtime - 8.0.1 (x64)', '8.0.1', 'winget'), '.NET 8 con id NON va tolto');
ok(!updEsclusa('', 'Microsoft .NET Runtime - 8.0.1 (x64)', '8.0.1', 'winget'), '.NET 8 senza id NON va tolto');
// con l'id: Python 3.11 tolto non toglie il 3.12 (con o senza id)
UPD_NO = new Set();
togli('Python.Python.3.11', 'Python 3.11.5 (64-bit)', '3.11.5', 'winget');
ok(updEsclusa('Python.Python.3.11', 'Python 3.11.9 (64-bit)', '3.11.9', 'winget'), 'python 3.11 tolto');
ok(!updEsclusa('Python.Python.3.12', 'Python 3.12.1 (64-bit)', '3.12.1', 'winget'), 'python 3.12 non va tolto');
ok(!updEsclusa('', 'Python 3.12.1 (64-bit)', '3.12.1', 'winget'), 'python 3.12 senza id non va tolto');
ok(updEsclusa('', 'Python 3.11.5 (64-bit)', '3.11.5', 'winget'), 'stesso programma senza id (tabella accorciata): resta tolto');
// G5-03: tolto con l'id, un altro programma con stesso nome, versione e fonte ma un altro id NON è tolto
UPD_NO = new Set();
togli('Vendor.AppA', 'Strumento', '1.0', 'winget');
ok(updEsclusa('Vendor.AppA', 'Strumento', '1.0', 'winget'), 'AppA tolto');
ok(!updEsclusa('Vendor.AppB', 'Strumento', '1.0', 'winget'), 'G5-03: AppB (altro id) non tolto');
ok(updLega('Vendor.AppB', 'Strumento', '1.0', 'winget') === null && !UPD_NO.has('vendor.appb'), 'G5-03: AppB non legato');
ok(updEsclusa('', 'Strumento', '1.0', 'winget'), 'senza id (tabella accorciata): resta tolto');
ok(!updEsclusa('', 'Strumento', '1.0', 'msstore'), 'altra fonte non tolta');
ok(updEsclusa('', '  STRUMENTO ', '1.0', 'WinGet'), 'maiuscole e spazi non contano');
// G5-03: tolto senza id, poi arriva con id A (si lega); poi un altro con id B: non tolto, non legato
UPD_NO = new Set();
togli('', 'Strumento', '1.0', 'winget');
ok(updEsclusa('Vendor.AppA', 'Strumento', '1.0', 'winget') && updLega('Vendor.AppA', 'Strumento', '1.0', 'winget') !== null, 'A si lega');
ok(!updEsclusa('Vendor.AppB', 'Strumento', '1.0', 'winget') && updLega('Vendor.AppB', 'Strumento', '1.0', 'winget') === null, 'G5-03: B non tolto e non legato');
ok(updEsclusa('Vendor.AppA', 'Strumento', '2.0', 'winget'), 'A tolto anche con versione nuova');
// G5-03: "|" dentro il nome non fa coincidere due chiavi
UPD_NO = new Set();
togli('', 'A|1', '', 'winget');
ok(!updEsclusa('', 'A', '1|', 'winget'), 'G5-03: "A|1"+"" diverso da "A"+"1|"');
ok(updEsclusa('', 'A|1', '', 'winget'), 'A|1 tolto');
togli('', '50%7c', '1', 'winget');
ok(!updEsclusa('', '50|', '1', 'winget'), 'G5-03: "%7c" scritto nel nome diverso da "|"');
// le chiavi vecchie della 3.3.2 di prova (nome senza numeri) non tolgono più niente
UPD_NO = new Set(['x:python (64-bit)', 'n:python (64-bit)']);
ok(!updEsclusa('Python.Python.3.12', 'Python 3.12.1 (64-bit)', '3.12.1', 'winget'), 'chiave vecchia x: ignorata');
ok(!updEsclusa('', 'Python 3.11.5 (64-bit)', '3.11.5', 'winget'), 'chiave vecchia n: ignorata');
`

// 3.3.2: anche "Aggiorna tutto da solo", il riquadro "Altro" e il giorno del "Buongiorno" dell'isola
// stanno in settings.json (il localStorage delle pagine SetHtml non c'è). Valori di base invariati.
func TestScelteDellaPaginaSalvate(t *testing.T) {
	app, _ := preparaApp(t)
	vecchie, vecchieRO, vecchioG := settings, settingsReadOnly, settingsGrezzo
	t.Cleanup(func() { settings, settingsReadOnly, settingsGrezzo = vecchie, vecchieRO, vecchioG })
	settings, settingsReadOnly, settingsGrezzo = Settings{Mode: "normale"}, false, nil
	if settings.UpdAuto || settings.HomeAltro || settings.TvGiorno != "" {
		t.Fatal("valori di base cambiati")
	}
	if setUpdAuto(true) != "ok" || setHomeAltro(true) != "ok" || setTvGiorno("Thu Dec 10 2026") != "ok" {
		t.Fatal("non salvate")
	}
	if setTvGiorno("<script>") != "no" || setTvGiorno(strings.Repeat("a", 50)) != "no" {
		t.Error("giorno non valido accettato")
	}
	settings, settingsGrezzo = Settings{}, nil
	_ = app
	loadSettings()
	if !settings.UpdAuto || !settings.HomeAltro || settings.TvGiorno != "Thu Dec 10 2026" {
		t.Fatalf("dopo il riavvio: %v %v %q", settings.UpdAuto, settings.HomeAltro, settings.TvGiorno)
	}
	m := getSettings()
	if m["updAuto"] != true || m["homeAltro"] != true {
		t.Errorf("la pagina non le vede: %v %v", m["updAuto"], m["homeAltro"])
	}
	if setUpdAuto(false) != "ok" {
		t.Fatal("spegnere")
	}
	b, _ := os.ReadFile(filepath.Join(app, "settings.json"))
	if strings.Contains(string(b), `"updAuto"`) {
		t.Error("spento ma ancora nel file (omitempty)")
	}
	// le pagine non usano più localStorage/sessionStorage per le scelte
	for _, f := range []string{"index.html", "dock.html"} {
		h, _ := os.ReadFile(filepath.Join("ui", f))
		if regexp.MustCompile(`(local|session)Storage\.`).Match(h) {
			t.Errorf("%s usa ancora localStorage/sessionStorage", f)
		}
	}
}

// correzioni-5 (PC di Sergio): la fonte arrivava alla pagina come oggetto e la chiave finiva con "[object object]".
func TestSrcTesto(t *testing.T) {
	casi := []struct {
		v    interface{}
		want string
	}{
		{"winget", "winget"}, {"msstore", "msstore"}, {"", ""}, {nil, ""},
		{map[string]interface{}{"value": "winget", "Length": 6.0}, "winget"},
		{map[string]interface{}{"Length": 6.0}, ""}, {6.0, ""}, {[]interface{}{"winget"}, ""},
	}
	for _, c := range casi {
		if g := srcTesto(c.v); g != c.want {
			t.Errorf("%#v: %q, voglio %q", c.v, g, c.want)
		}
	}
}
