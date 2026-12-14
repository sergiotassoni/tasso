package perif

import (
	"os"
	"os/exec"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Il caso di Sergio (screenshot del 11/12): "Intel(R) Wireless Bluetooth(R) (codice 10)".
const btID = `USB\VID_8087&PID_0026\5&2D1B4B5C&0&10`

func TestSpiegaCodice(t *testing.T) {
	for c, want := range map[int]string{10: "non riesce ad avviarsi", 28: "manca il driver", 43: "Windows l'ha fermata perché dava errori", 999: CodiceAltro, -1: CodiceAltro} {
		if got := SpiegaCodice(c); got != want {
			t.Errorf("SpiegaCodice(%d) = %q, voglio %q", c, got, want)
		}
	}
	visti := map[int]bool{}
	for _, c := range Codici {
		if visti[c.Codice] || strings.TrimSpace(c.Testo) == "" {
			t.Errorf("codice %d doppio o senza testo", c.Codice)
		}
		visti[c.Codice] = true
		if c.Codice == 22 || c.Codice == 45 {
			t.Errorf("il codice %d non è un problema: non deve essere nell'elenco", c.Codice)
		}
	}
}

func TestPSSpiegaCodice(t *testing.T) {
	ps := PSSpiegaCodice()
	for _, c := range Codici {
		if !strings.Contains(ps, " "+itoa(c.Codice)+" { return "+psQuote(c.Testo)+" }") {
			t.Errorf("Spiega-Codice: manca il codice %d", c.Codice)
		}
	}
	// gli apostrofi raddoppiati (PowerShell): "un'altra" → 'un''altra'
	if !strings.Contains(ps, "un''altra periferica") || strings.Contains(ps, "un'altra periferica") {
		t.Error("Spiega-Codice: apostrofo non raddoppiato")
	}
	if !strings.HasSuffix(strings.TrimSpace(ps), "return '"+CodiceAltro+"'\n}") {
		t.Error("Spiega-Codice: manca il testo per i codici sconosciuti")
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestAiuti(t *testing.T) {
	casi := []struct {
		perif [][3]string
		want  []string
	}{
		{nil, nil},
		{[][3]string{{btID, "Intel(R) Wireless Bluetooth(R)", "Intel Corporation"}}, []string{"wu", "intel"}},
		{[][3]string{{btID, "Periferica sconosciuta", ""}}, []string{"wu", "intel"}}, // dall'ID USB (VID_8087)
		{[][3]string{{`PCI\VEN_8086&DEV_2723&SUBSYS_00848086`, "Wi-Fi", ""}}, []string{"wu", "intel"}},
		{[][3]string{{`PCI\VEN_10DE&DEV_2504`, "Scheda video", ""}}, []string{"wu", "nvidia"}},
		{[][3]string{{`PCI\VEN_1022&DEV_1483`, "PCI Express", ""}}, []string{"wu", "amd"}},
		{[][3]string{{`DISPLAY\X`, "AMD Radeon(TM) Graphics", ""}}, []string{"wu", "amd"}},
		{[][3]string{{`HDAUDIO\FUNC_01&VEN_10EC&DEV_0236`, "Realtek High Definition Audio", "Realtek"}}, []string{"wu"}},
		{[][3]string{{`USB\VID_046D&PID_C52B`, "Logitech", "Logitech"}, {`PCI\VEN_10DE&DEV_1`, "x", ""}, {btID, "y", ""}}, []string{"wu", "intel", "nvidia"}},
		// "Intelligent" non è Intel, "Pamd" non è AMD
		{[][3]string{{`ROOT\X`, "Intelligent Touchpad", "Pamd Inc"}}, []string{"wu"}},
	}
	for _, c := range casi {
		if got := Aiuti(c.perif); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Aiuti(%v) = %v, voglio %v", c.perif, got, c.want)
		}
	}
	// lo script usa la stessa tabella
	ps := PSAiuti()
	for _, p := range Produttori {
		if !strings.Contains(ps, psQuote(p.Id)) || !strings.Contains(ps, psQuote(p.Nome)) || !strings.Contains(ps, "$out += "+psQuote(p.Tag)) {
			t.Errorf("Get-AiutiDriver: manca %s", p.Tag)
		}
	}
}

// Solo pagine fisse e sicure: Windows Update e i siti ufficiali (https) dei produttori.
func TestPagineFisseEUfficiali(t *testing.T) {
	ammessi := regexp.MustCompile(`^https://(www\.intel\.com|www\.amd\.com|www\.nvidia\.com|www\.realtek\.com|support\.hp\.com|pcsupport\.lenovo\.com|www\.dell\.com|www\.asus\.com|it\.msi\.com|www\.acer\.com|www\.gigabyte\.com)/`)
	m := Pagine()
	if m["driver_wu"] != "ms-settings:windowsupdate-optionalupdates" {
		t.Errorf("driver_wu = %q", m["driver_wu"])
	}
	if m["driver_intel"] != "https://www.intel.com/content/www/us/en/support/detect.html" {
		t.Errorf("driver_intel = %q", m["driver_intel"])
	}
	for k, u := range m {
		if !strings.HasPrefix(k, "driver_") || (k != "driver_wu" && !ammessi.MatchString(u)) || strings.ContainsAny(u, "\"' \r\n") {
			t.Errorf("pagina non ammessa: %s = %q", k, u)
		}
	}
	for _, p := range Produttori {
		if m["driver_"+p.Tag] == "" {
			t.Errorf("manca la pagina di %s", p.Tag)
		}
	}
}

func TestDevicesScript(t *testing.T) {
	s := DevicesScript()
	for _, w := range []string{
		"function Spiega-Codice", "function Get-AiutiDriver",
		"Run-Watch 'pnputil.exe' ('/restart-device \"' + $id + '\"') '' 60",
		"Run-Watch 'pnputil.exe' '/scan-devices' '' 60",
		"$build -ge 19041",                    // pnputil /restart-device solo dove c'è
		"$c -eq 1 -or $c -eq 28 -or $n -ge 6", // manca il driver: niente riavvio; al massimo 6
		"$id -match '[\"\\r\\n]'",             // mai un ID strano dentro le virgolette
		"if (-not (Test-PerifSicura $cl $id ([string]$d.Name))) { continue }", // G12-03: filtro per tutti e due i modi
		"Say ('Sistemata: ' + $d.Name + ' (riavviata).')",
		"' [driver:' + ($aiuti -join ',') + ']'",
		"[Console]::Out.WriteLine('REBOOT')",
	} {
		if !strings.Contains(s, w) {
			t.Errorf("script senza %q", w)
		}
	}
	// spegni/riaccendi solo nel ramo dei Windows vecchi
	if i, j := strings.Index(s, "$build -ge 19041"), strings.Index(s, "Disable-PnpDevice"); i < 0 || j < i || !strings.Contains(s[i:j], "} else {") {
		t.Error("Disable-PnpDevice fuori dal ramo dei Windows senza /restart-device")
	}
	// niente download, niente installazioni, niente indirizzi
	for _, no := range []string{"http", "Invoke-WebRequest", "DownloadFile", "Start-BitsTransfer", "/add-driver", "/install", "Microsoft.Update"} {
		if strings.Contains(s, no) {
			t.Errorf("lo script non deve contenere %q", no)
		}
	}
	// il segno dei pulsanti deve essere quello che la pagina legge (solo lettere minuscole e virgole)
	if !regexp.MustCompile(`\[driver:([a-z,]+)\]`).MatchString("x [driver:wu,intel]") {
		t.Error("segno")
	}
}

func TestLeggiAgg(t *testing.T) {
	js := `{"ok":true,"items":[{"title":"Intel - Bluetooth - 23.60.5.10","maker":"Intel","cls":"Bluetooth"},` +
		`{"title":"  Realtek Semiconductor Corp. - Extension\r\n- 6.0.1 ","maker":"Realtek","cls":"Extension"},` +
		`{"title":"Intel - Bluetooth - 23.60.5.10","maker":"Intel","cls":"Bluetooth"},{"title":"","maker":"x","cls":"Net"},` +
		`{"title":"ACME - Gizmo","maker":"ACME","cls":"Strana"},{"title":"AMD - Display","maker":"AMD","cls":"Display"}]}`
	r := LeggiAgg(js)
	want := []Agg{
		{"ACME - Gizmo", "ACME", ""},
		{"AMD - Display", "AMD", "Scheda video"},
		{"Intel - Bluetooth - 23.60.5.10", "Intel", "Bluetooth"},
		{"Realtek Semiconductor Corp. - Extension - 6.0.1", "Realtek", "Componente del driver"},
	}
	if !r.Ok || r.Errore != "" || !reflect.DeepEqual(r.Items, want) {
		t.Errorf("LeggiAgg = %+v", r)
	}
	if r := LeggiAgg(`{"ok":true,"items":[]}`); !r.Ok || len(r.Items) != 0 || r.Items == nil {
		t.Errorf("vuoto: %+v", r)
	}
	// un oggetto solo invece dell'elenco (non dovrebbe succedere, c'è @()): "non ha risposto", mai un errore
	if r := LeggiAgg(`{"ok":true,"items":{"title":"Uno solo","maker":"M","cls":"Net"}}`); r.Ok || r.Errore != "tempo" {
		t.Errorf("oggetto solo: %+v", r)
	}
	if r := LeggiAgg(`{"ok":false,"err":"0x8024402C"}`); r.Ok || r.Errore != "wu" || r.Codice != "0x8024402C" {
		t.Errorf("errore WU: %+v", r)
	}
	if r := LeggiAgg(`{"ok":false,"err":"<b>x</b>"}`); r.Codice != "" {
		t.Errorf("codice strano passato alla pagina: %+v", r)
	}
	for _, js := range []string{"", "   ", "{rotto", "null"} {
		if r := LeggiAgg(js); r.Ok || (r.Errore != "tempo" && js != "null") || r.Items == nil {
			t.Errorf("LeggiAgg(%q) = %+v", js, r)
		}
	}
	// al massimo MaxAgg
	var b strings.Builder
	b.WriteString(`{"ok":true,"items":[`)
	for i := 0; i < MaxAgg+20; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`{"title":"D` + itoa(i%100) + `x` + itoa(i/100) + `","maker":"","cls":""}`)
	}
	b.WriteString("]}")
	if r := LeggiAgg(b.String()); len(r.Items) != MaxAgg {
		t.Errorf("elenco lungo: %d", len(r.Items))
	}
	// lo script: solo lettura
	for _, w := range []string{"Microsoft.Update.Session", "IsInstalled=0 and Type='Driver' and IsHidden=0"} {
		if !strings.Contains(AggScript, w) {
			t.Errorf("AggScript senza %q", w)
		}
	}
	for _, no := range []string{"CreateUpdateDownloader", "CreateUpdateInstaller", ".Download(", ".Install(", "AcceptEula"} {
		if strings.Contains(AggScript, no) {
			t.Errorf("AggScript non deve contenere %q (solo lettura)", no)
		}
	}
}

func TestLeggiGuida(t *testing.T) {
	js := `{"ok":true,"pcMaker":"HP","pcModel":"HP Pavilion Laptop 15-eh1xxx","build":22631,"x64":true,"arm":false,"items":[` +
		`{"id":"USB\\VID_8087&PID_0026\\5&2D1B4B5C&0&10","name":"Intel(R) Wireless Bluetooth(R)","maker":"Intel Corporation","code":10,"hw":"USB\\VID_8087&PID_0026&REV_0002"},` +
		`{"id":"PCI\\VEN_10EC&DEV_8168&SUBSYS_1","name":"Realtek PCIe GbE Family Controller","maker":"Realtek","code":28,"hw":""},` +
		`{"id":"ACPI\\ABC0001\\0","name":"Periferica sconosciuta","maker":"","code":28,"hw":"ACPI\\ABC0001"}]}`
	g := LeggiGuida(js)
	if !g.Ok || g.PC != "HP HP Pavilion Laptop 15-eh1xxx" || g.Windows != "Windows 11" || g.Bit != "64" || len(g.Periferiche) != 3 {
		t.Fatalf("LeggiGuida = %+v", g)
	}
	bt := g.Periferiche[0]
	if bt.Nome != "Intel(R) Wireless Bluetooth(R)" || bt.CodiceHW != "VID_8087&PID_0026" || bt.Codice != 10 || bt.Spiegazione != "non riesce ad avviarsi" {
		t.Errorf("Bluetooth: %+v", bt)
	}
	if len(bt.Siti) != 3 || bt.Siti[0].Chiave != "driver_intel_bt" || bt.Siti[1].Chiave != "driver_intel" || bt.Siti[2].Chiave != "driver_pc_hp" {
		t.Errorf("siti del Bluetooth Intel: %+v", bt.Siti)
	}
	if p := g.Periferiche[1]; p.Nome != "Periferica sconosciuta" || p.CodiceHW != "" || len(p.Siti) != 1 || p.Siti[0].Chiave != "driver_pc_hp" {
		t.Errorf("sconosciuta: %+v", p)
	}
	if p := g.Periferiche[2]; p.CodiceHW != "VEN_10EC&DEV_8168" || p.Siti[0].Chiave != "driver_realtek" || p.Spiegazione != "manca il driver" {
		t.Errorf("Realtek: %+v", p)
	}
	// ogni chiave della guida ha la sua pagina fissa
	for _, p := range g.Periferiche {
		for _, s := range p.Siti {
			if Pagine()[s.Chiave] == "" {
				t.Errorf("chiave senza pagina: %s", s.Chiave)
			}
		}
	}
	// PC montato a mano: niente nome finto, niente sito del produttore del PC
	g = LeggiGuida(`{"ok":true,"pcMaker":"To be filled by O.E.M.","pcModel":"To be filled by O.E.M.","build":19045,"x64":true,"items":[{"id":"X\\Y","name":"Qualcosa","code":1}]}`)
	if g.PC != "" || g.Windows != "Windows 10" || len(g.Periferiche[0].Siti) != 0 {
		t.Errorf("PC montato a mano: %+v", g)
	}
	if g := LeggiGuida("rotto"); g.Ok || g.Periferiche == nil {
		t.Errorf("rotto: %+v", g)
	}
	for _, c := range []struct {
		b        int
		x64, arm bool
		v, bit   string
	}{{22000, true, false, "Windows 11", "64"}, {19045, false, false, "Windows 10", "32"}, {26100, true, true, "Windows 11", "ARM64"}, {0, true, false, "Windows", "64"}} {
		if v, bit := NomeWindows(c.b, c.x64, c.arm); v != c.v || bit != c.bit {
			t.Errorf("NomeWindows(%d) = %s %s", c.b, v, bit)
		}
	}
	for hw, want := range map[string]string{`PCI\VEN_8086&DEV_2723&SUBSYS_00848086&REV_1A`: "VEN_8086&DEV_2723", `usb\vid_8087&pid_0026&rev_0002`: "VID_8087&PID_0026", `ACPI\PNP0A08`: ""} {
		if got := CodiceHW(hw, ""); got != want {
			t.Errorf("CodiceHW(%q) = %q", hw, got)
		}
	}
	if got := CodiceHW("", `PCI\VEN_10DE&DEV_2504\4&1`); got != "VEN_10DE&DEV_2504" {
		t.Errorf("CodiceHW dall'ID = %q", got)
	}
	// La guida legge soltanto (e al massimo fa cercare i driver a Windows)
	for _, no := range []string{"http", "Download", "/add-driver", "/install", "Disable-PnpDevice"} {
		if strings.Contains(GuidaScript, no) {
			t.Errorf("GuidaScript non deve contenere %q", no)
		}
	}
}

// La pagina (ui/index.html): il segno [driver:...] viene tolto dalla riga e dà solo pulsanti conosciuti,
// e le chiavi dei pulsanti sono le stesse delle pagine fisse. Con node, se c'è.
func TestPaginaLeggeIlSegno(t *testing.T) {
	b, err := os.ReadFile("../ui/index.html")
	if err != nil {
		t.Skip("index.html non trovato")
	}
	h := string(b)
	riga := func(inizio string) string {
		i := strings.Index(h, inizio)
		if i < 0 {
			t.Fatalf("index.html: manca %q", inizio)
		}
		return h[i : i+strings.Index(h[i:], "\n")]
	}
	nomi, fn := riga("const DRV_NOMI = {"), riga("function driverAiuti(t){")
	for _, p := range append([]string{"wu"}, "intel", "amd", "nvidia") {
		if !strings.Contains(nomi, p+": () =>") || Pagine()["driver_"+p] == "" {
			t.Errorf("pulsante %s senza nome o senza pagina", p)
		}
	}
	gs := riga("const GSITI = {")
	for k := range pagineGuida {
		if !strings.HasPrefix(k, "driver_pc_") && !strings.Contains(gs, k+": () =>") {
			t.Errorf("GSITI senza %s", k)
		}
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node non c'è")
	}
	js := "const _t = s => s;\n" + nomi + "\n" + fn + `
const casi = [
  ['Per sistemarla: premi qui sotto. [driver:wu,intel]', 'wu,intel', 'Per sistemarla: premi qui sotto.'],
  ['riga normale', '', 'riga normale'],
  ['x [driver:wu,wu,boh,nvidia]', 'wu,nvidia', 'x'],
  ['x [driver:wu,javascript:alert(1)]', '', 'x [driver:wu,javascript:alert(1)]'],
  ['[driver:wu] in mezzo', '', '[driver:wu] in mezzo'],
];
let ko = 0;
for (const [t, a, r] of casi) { const d = driverAiuti(t); if (d.aiuti.join(',') !== a || d.t !== r) { ko++; console.log('NO', JSON.stringify(t), JSON.stringify(d)); } }
process.exit(ko ? 1 : 0);
`
	out, err := exec.Command(node, "-e", js).CombinedOutput()
	if err != nil {
		t.Errorf("driverAiuti nella pagina: %v\n%s", err, out)
	}
}

// Giro 12 (G12-03): mai dischi, controller, sistema, tastiere e mouse, con TUTTI e due i modi di riavvio
// (pnputil /restart-device su Windows 10 2004+ e 11, spegni/riaccendi sui Windows vecchi).
func TestG12RiavvioSicuro(t *testing.T) {
	casi := []struct {
		classe, id, nome string
		vuoi             bool
	}{
		{"DiskDrive", `SCSI\DISK&VEN_SAMSUNG\4&1`, "Samsung SSD 980", false},
		{"SCSIAdapter", `PCI\VEN_8086&DEV_A382\3&1`, "Controller Intel RST", false},
		{"HDC", `PCI\VEN_1022&DEV_7901\3&1`, "Controller SATA AHCI standard", false},
		{"System", `ACPI\PNP0A08\0`, "PCI Express Root Complex", false},
		{"Processor", `ACPI\AUTHENTICAMD\1`, "AMD Ryzen 7", false},
		{"Keyboard", `HID\VID_046D&PID_C52B\7&1`, "Tastiera HID", false},
		{"Mouse", `HID\VID_046D&PID_C52B&MI_01\7&1`, "Mouse compatibile HID", false},
		{"HIDClass", `USB\VID_046D&PID_C52B&MI_00\6&1`, "Periferica di input USB", false},
		{"Volume", `STORAGE\VOLUME\1`, "Volume", false},
		{"keyboard", `X\1`, "minuscole", false}, // Windows non distingue maiuscole e minuscole
		{"", `USB\VID_1234&PID_5678\1`, "classe che non si legge", false},
		{"USB", `PCI\VEN_8086&DEV_A36D\3&1`, "Controller host Intel USB 3.1 eXtensible", false},
		{"USB", `USB\ROOT_HUB30\4&1`, "Hub radice USB (USB 3.0)", false},
		{"USB", `USB\VID_05E3&PID_0610\5&1`, "Hub USB generico", false},
		{"USB", `USB\VID_0000&PID_0002\5&1`, "Periferica USB sconosciuta (Richiesta descrittore dispositivo non riuscita)", true},
		{"Bluetooth", `USB\VID_8087&PID_0029\5&1`, "Intel(R) Wireless Bluetooth(R)", true},
		{"MEDIA", `HDAUDIO\FUNC_01&VEN_10EC\4&1`, "Realtek High Definition Audio", true},
		{"Net", `PCI\VEN_10EC&DEV_8168\4&1`, "Realtek PCIe GbE", true},
		{"Camera", `USB\VID_046D&PID_085B&MI_00\6&1`, "Logitech Webcam", true},
	}
	ps := PSPerifSicura()
	// la stessa regola letta dallo script e provata con le espressioni dello script (PowerShell -match e
	// -eq non distinguono maiuscole e minuscole)
	reClassi := regexp.MustCompile(`\$cl -match '([^']+)'`).FindStringSubmatch(ps)
	reUSB := regexp.MustCompile(`\$id -notmatch '([^']+)' -or \$id -match '([^']+)' -or \$nome -match '([^']+)'`).FindStringSubmatch(ps)
	if reClassi == nil || reUSB == nil {
		t.Fatalf("Test-PerifSicura cambiata:\n%s", ps)
	}
	m := func(re, s string) bool { return regexp.MustCompile("(?i)" + re).MatchString(s) }
	comePS := func(cl, id, nome string) bool {
		if strings.TrimSpace(cl) == "" || m(reClassi[1], cl) {
			return false
		}
		if strings.EqualFold(cl, "USB") && (!m(reUSB[1], id) || m(reUSB[2], id) || m(reUSB[3], nome)) {
			return false
		}
		return true
	}
	for _, c := range casi {
		if g := RiavvioSicuro(c.classe, c.id, c.nome); g != c.vuoi {
			t.Errorf("RiavvioSicuro(%q, %q, %q) = %v, voglio %v", c.classe, c.id, c.nome, g, c.vuoi)
		}
		if g := comePS(c.classe, c.id, c.nome); g != c.vuoi {
			t.Errorf("Test-PerifSicura(%q, %q, %q) = %v, voglio %v", c.classe, c.id, c.nome, g, c.vuoi)
		}
	}
	// nello script: il filtro sta PRIMA di tutti e due i modi di riavvio, dentro lo stesso giro
	s := DevicesScript()
	f := strings.Index(s, "if (-not (Test-PerifSicura $cl $id ([string]$d.Name))) { continue }")
	b := strings.Index(s, "if ($build -ge 19041) {")
	r := strings.Index(s, "Run-Watch 'pnputil.exe' ('/restart-device")
	d := strings.Index(s, "Disable-PnpDevice")
	n := strings.Index(s, "$n++; $provata[$id] = $true")
	if f < 0 || b < 0 || r < 0 || d < 0 || n < 0 || !(f < n && n < b && b < r && r < d) {
		t.Errorf("ordine sbagliato: filtro %d, conta %d, ramo %d, restart-device %d, Disable %d", f, n, b, r, d)
	}
	if strings.Count(s, "'/restart-device") != 1 || strings.Count(s, "Disable-PnpDevice") != 1 || strings.Count(s, "Test-PerifSicura $cl") != 1 {
		t.Error("un altro riavvio fuori dal filtro")
	}
	if strings.Index(s, "function Test-PerifSicura") > f {
		t.Error("Test-PerifSicura va definita prima di usarla")
	}
}
