package perif

// Mini guida "scarica il driver dal sito ufficiale" (3.3.2, Sergio: deve capirla una persona di 80
// anni). Dopo il tentativo automatico e il pulsante di Windows Update, per ogni periferica che non va
// ancora la pagina mostra 5 passi grandi: 1) apri il sito ufficiale (pulsante, indirizzi fissi qui
// sotto), 2) cerca questo nome / questo codice (con "Copia"), 3) scarica la versione per il tuo
// Windows, 4) apri il file e riavvia, 5) "Ricontrolla". Tasso non scarica e non installa niente.

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
)

// GuidaScript legge le periferiche con un problema e il PC (produttore, modello, Windows). Con $A.id
// (Ricontrolla) prima fa cercare a Windows i driver. Solo lettura, a parte /scan-devices.
const GuidaScript = `
$id = ''; try { $id = [string]$A.id } catch {}
if ($id) { [void](Run-Hidden 'pnputil.exe' '/scan-devices'); Start-Sleep -Seconds 3 }
$cs = Get-CimInstance Win32_ComputerSystem -ErrorAction SilentlyContinue | Select-Object -First 1
$build = 0; try { $build = [int][Environment]::OSVersion.Version.Build } catch {}
$arm = ([string]$env:PROCESSOR_ARCHITECTURE -eq 'ARM64' -or [string]$env:PROCESSOR_ARCHITEW6432 -eq 'ARM64')
$out = New-Object System.Collections.ArrayList
foreach ($d in @(Get-CimInstance Win32_PnPEntity -ErrorAction SilentlyContinue | Where-Object { $_.ConfigManagerErrorCode -ne 0 -and $_.ConfigManagerErrorCode -ne 22 -and $_.ConfigManagerErrorCode -ne 45 -and -not ($_.ConfigManagerErrorCode -eq 24 -and $_.Present -eq $false) })) {
  $hw = ''; try { $hw = [string](@($d.HardwareID)[0]) } catch {}
  [void]$out.Add([ordered]@{ id = [string]$d.PNPDeviceID; name = [string]$d.Name; maker = [string]$d.Manufacturer; cls = [string]$d.PNPClass; code = [int]$d.ConfigManagerErrorCode; hw = $hw })
}
[Console]::Out.WriteLine('JSON ' + (ConvertTo-Json -InputObject ([ordered]@{ ok = $true; pcMaker = [string]$cs.Manufacturer; pcModel = [string]$cs.Model; build = $build; x64 = [Environment]::Is64BitOperatingSystem; arm = $arm; items = @($out) }) -Compress -Depth 4))
`

// Sito: un sito ufficiale da aprire (Chiave per goOpenWin, l'indirizzo è in Pagine) e il nome da mostrare.
type Sito struct {
	Chiave string `json:"chiave"`
	Nome   string `json:"nome"`
}

// PassiPeriferica: la guida di una periferica.
type PassiPeriferica struct {
	Id          string `json:"id"`
	Nome        string `json:"nome"`
	Codice      int    `json:"codice"`
	Spiegazione string `json:"spiegazione"`
	CodiceHW    string `json:"codiceHW"` // VEN_8086&DEV_2723, VID_8087&PID_0026, "" se non c'è
	Siti        []Sito `json:"siti"`     // il primo è quello giusto; vuoto = produttore che non conosco
	Produttore  string `json:"produttore"`
}

// Guida: tutto quello che serve alla finestrella.
type Guida struct {
	Ok          bool              `json:"ok"`
	PC          string            `json:"pc"`      // "HP Pavilion 15" (per cercarlo nel sito del produttore del PC)
	Windows     string            `json:"windows"` // "Windows 11"
	Bit         string            `json:"bit"`     // "64", "32", "ARM64"
	Periferiche []PassiPeriferica `json:"periferiche"`
}

// pagineGuida: i siti della guida (chiave → indirizzo), oltre a quelli dei pulsanti del risultato.
var pagineGuida = map[string]string{
	"driver_intel_bt":    "https://www.intel.com/content/www/us/en/download/18649/intel-wireless-bluetooth-drivers-for-windows-10-and-windows-11.html",
	"driver_intel_wifi":  "https://www.intel.com/content/www/us/en/download/19351/intel-wireless-wi-fi-drivers-for-windows-10-and-windows-11.html",
	"driver_realtek":     "https://www.realtek.com/Download/List?cate_id=593",
	"driver_pc_hp":       "https://support.hp.com/it-it/drivers",
	"driver_pc_lenovo":   "https://pcsupport.lenovo.com/it/it",
	"driver_pc_dell":     "https://www.dell.com/support/home/it-it",
	"driver_pc_asus":     "https://www.asus.com/it/support/download-center/",
	"driver_pc_msi":      "https://it.msi.com/support/download",
	"driver_pc_acer":     "https://www.acer.com/it-it/support/drivers-and-manuals",
	"driver_pc_gigabyte": "https://www.gigabyte.com/it/Support",
}

// produttoriPC: il produttore del PC (Win32_ComputerSystem.Manufacturer) → chiave e nome.
var produttoriPC = []struct{ re, chiave, nome string }{
	{`\b(HP|Hewlett)`, "driver_pc_hp", "HP"},
	{`\bLenovo\b`, "driver_pc_lenovo", "Lenovo"},
	{`\bDell\b|Alienware`, "driver_pc_dell", "Dell"},
	{`\bASUS`, "driver_pc_asus", "ASUS"},
	{`Micro-Star|\bMSI\b`, "driver_pc_msi", "MSI"},
	{`\bAcer\b`, "driver_pc_acer", "Acer"},
	{`GIGABYTE|AORUS`, "driver_pc_gigabyte", "GIGABYTE"},
}

var (
	reVenDev = regexp.MustCompile(`(?i)\b(VEN_[0-9A-F]{4}&DEV_[0-9A-F]{4}|VID_[0-9A-F]{4}&PID_[0-9A-F]{4})`)
	reBT     = regexp.MustCompile(`(?i)bluetooth`)
	reWiFi   = regexp.MustCompile(`(?i)wi-?fi|wireless|802\.11|\bWLAN\b`)
	reRealtk = regexp.MustCompile(`(?i)\bRealtek\b|VEN_10EC|VID_0BDA`)
)

// CodiceHW: il pezzo del codice hardware da cercare nel sito (VEN_xxxx&DEV_xxxx o VID_xxxx&PID_xxxx),
// in maiuscolo. Cerca prima nel codice hardware, poi nell'ID della periferica.
func CodiceHW(hw, id string) string {
	for _, s := range []string{hw, id} {
		if m := reVenDev.FindString(s); m != "" {
			return strings.ToUpper(m)
		}
	}
	return ""
}

// sitiPer: i siti ufficiali per una periferica. pc: il sito del produttore del PC (se lo conosco).
func sitiPer(id, nome, maker, hw string, pc Sito) []Sito {
	testo := nome + " " + maker
	var out []Sito
	tag := ""
	for _, p := range Produttori {
		if matchI(p.Id, id+" "+hw) || matchI(p.Nome, testo) {
			tag = p.Tag
			break
		}
	}
	switch {
	case tag == "intel" && reBT.MatchString(testo):
		out = append(out, Sito{"driver_intel_bt", "Intel"}, Sito{"driver_intel", "Intel"})
	case tag == "intel" && reWiFi.MatchString(testo):
		out = append(out, Sito{"driver_intel_wifi", "Intel"}, Sito{"driver_intel", "Intel"})
	case tag == "intel":
		out = append(out, Sito{"driver_intel", "Intel"})
	case tag == "amd":
		out = append(out, Sito{"driver_amd", "AMD"})
	case tag == "nvidia":
		out = append(out, Sito{"driver_nvidia", "NVIDIA"})
	case reRealtk.MatchString(testo + " " + id + " " + hw):
		out = append(out, Sito{"driver_realtek", "Realtek"})
	}
	// Il sito del produttore del PC va sempre bene (ha i driver giusti per quel modello): primo se non
	// conosco il produttore della periferica, altrimenti dopo.
	if pc.Chiave != "" {
		out = append(out, pc)
	}
	return out
}

// LeggiGuida legge la riga JSON di GuidaScript. Le periferiche sono ordinate per nome.
func LeggiGuida(js string) Guida {
	var raw struct {
		Ok      bool   `json:"ok"`
		PcMaker string `json:"pcMaker"`
		PcModel string `json:"pcModel"`
		Build   int    `json:"build"`
		X64     bool   `json:"x64"`
		Arm     bool   `json:"arm"`
		Items   []struct {
			Id    string `json:"id"`
			Name  string `json:"name"`
			Maker string `json:"maker"`
			Code  int    `json:"code"`
			Hw    string `json:"hw"`
		} `json:"items"`
	}
	if strings.TrimSpace(js) == "" || json.Unmarshal([]byte(js), &raw) != nil || !raw.Ok {
		return Guida{Periferiche: []PassiPeriferica{}}
	}
	g := Guida{Ok: true, Periferiche: []PassiPeriferica{}}
	maker, model := pulisci(raw.PcMaker, 60), pulisci(raw.PcModel, 80)
	if strings.Contains(strings.ToLower(maker), "to be filled") || strings.EqualFold(maker, "System manufacturer") {
		maker = "" // PC montato a mano: niente nome vero
	}
	if strings.Contains(strings.ToLower(model), "to be filled") || strings.EqualFold(model, "System Product Name") {
		model = ""
	}
	g.PC = strings.TrimSpace(maker + " " + model)
	g.Windows, g.Bit = NomeWindows(raw.Build, raw.X64, raw.Arm)
	var pc Sito
	for _, p := range produttoriPC {
		if matchI(p.re, maker) {
			pc = Sito{p.chiave, p.nome}
			break
		}
	}
	for _, it := range raw.Items {
		nome := pulisci(it.Name, 160)
		if nome == "" {
			nome = pulisci(it.Id, 160)
		}
		if nome == "" {
			continue
		}
		g.Periferiche = append(g.Periferiche, PassiPeriferica{
			Id: pulisci(it.Id, 300), Nome: nome, Codice: it.Code, Spiegazione: SpiegaCodice(it.Code),
			CodiceHW: CodiceHW(it.Hw, it.Id), Siti: sitiPer(it.Id, it.Name, it.Maker, it.Hw, pc), Produttore: pulisci(it.Maker, 60),
		})
	}
	sort.SliceStable(g.Periferiche, func(i, j int) bool {
		return strings.ToLower(g.Periferiche[i].Nome) < strings.ToLower(g.Periferiche[j].Nome)
	})
	return g
}

// NomeWindows: la versione di Windows ("Windows 11", "Windows 10", "Windows" se non so) e i bit
// ("64", "32", "ARM64"), per il passo 3 della guida.
func NomeWindows(build int, x64, arm bool) (string, string) {
	v := "Windows"
	switch {
	case build >= 22000:
		v = "Windows 11"
	case build >= 10240:
		v = "Windows 10"
	}
	switch {
	case arm:
		return v, "ARM64"
	case x64:
		return v, "64"
	}
	return v, "32"
}
