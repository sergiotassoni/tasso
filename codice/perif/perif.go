// Package perif: "Una periferica non va" (3.3.2) e i driver nuovi di Windows Update nel riquadro
// "Aggiornamenti dei programmi". Qui solo la parte che non dipende da Windows (tabelle, scelte, script
// e lettura dei risultati), così si prova anche su Linux: go test ./perif/
//
// Per ogni periferica con un problema lo script spiega il codice d'errore di Windows in parole
// semplici, prova da solo il rimedio sicuro (riavvio della periferica con pnputil /restart-device; su
// Windows vecchi la spegne e la riaccende; in tutti e due i casi mai dischi, controller, tastiere e
// mouse: ClassiMai, giro 12), fa cercare a
// Windows i driver (pnputil /scan-devices) e ricontrolla. Se non va ancora lo dice con verità e nel
// risultato mette i pulsanti: Windows Update (driver facoltativi) e, solo per Intel, AMD e NVIDIA, la
// pagina ufficiale dei driver. Niente download e niente installazioni da Tasso: i pulsanti aprono solo
// pagine, con indirizzi fissi qui sotto, mai presi dal dispositivo.
package perif

import (
	"regexp"
	"strconv"
	"strings"
)

// Codice: il codice d'errore di Windows (ConfigManagerErrorCode) e cosa vuol dire.
type Codice struct {
	Codice int
	Testo  string
}

// Codici: i codici che si vedono davvero, spiegati per chi non è un tecnico. 22 (spenta da te),
// 45 (non collegata) e 24 di una periferica non presente non arrivano qui (non sono problemi).
var Codici = []Codice{
	{1, "non è configurata: manca il driver giusto"},
	{3, "il driver è rovinato, oppure il PC ha poca memoria libera"},
	{10, "non riesce ad avviarsi"},
	{12, "non trova risorse libere: va in conflitto con un'altra periferica"},
	{14, "serve un riavvio del PC"},
	{18, "il driver va reinstallato"},
	{19, "le impostazioni di Windows per questa periferica sono rovinate"},
	{21, "Windows la sta togliendo"},
	{24, "non la trovo: forse è scollegata o guasta"},
	{28, "manca il driver"},
	{29, "è spenta nel BIOS del PC"},
	{31, "il driver non si carica"},
	{32, "il driver è disattivato"},
	{37, "il driver non è riuscito a partire"},
	{38, "è ancora attivo un pezzo del driver vecchio: serve un riavvio del PC"},
	{39, "il driver è rovinato o manca"},
	{40, "le impostazioni del driver sono rovinate"},
	{41, "il driver è caricato ma non trova la periferica"},
	{43, "Windows l'ha fermata perché dava errori"},
	{47, "è pronta per essere tolta: scollegala e ricollegala"},
	{48, "il driver è bloccato perché non va d'accordo con questo Windows"},
	{52, "Windows non riesce a controllare la firma del driver"},
}

// CodiceAltro: per i codici che non sono nell'elenco.
const CodiceAltro = "problema di driver"

// SpiegaCodice: cosa vuol dire il codice, in parole semplici (in italiano: lo script lo traduce trPS).
func SpiegaCodice(c int) string {
	for _, p := range Codici {
		if p.Codice == c {
			return p.Testo
		}
	}
	return CodiceAltro
}

// Produttore: un produttore con la sua pagina ufficiale dei driver. Id e Nome sono espressioni
// regolari semplici, uguali in PowerShell (-match, senza maiuscole) e in Go ((?i), per i test).
type Produttore struct {
	Tag  string // nel segno [driver:...] e nel pulsante (goOpenWin "driver_"+Tag)
	Id   string // sull'ID della periferica (PCI\VEN_8086..., USB\VID_8087...)
	Nome string // sul nome e sul produttore che Windows mostra
	URL  string // pagina ufficiale, fissa
}

var Produttori = []Produttore{
	// Intel: VEN_8086 sulle schede, VID_8086/8087 sulle USB interne (il Bluetooth Intel è VID_8087)
	{"intel", `(VEN|VID)_808[67]`, `\bIntel\b`, "https://www.intel.com/content/www/us/en/support/detect.html"},
	{"amd", `VEN_(1002|1022)`, `\b(AMD|Radeon|Ryzen)\b`, "https://www.amd.com/it/support/download/drivers.html"},
	{"nvidia", `VEN_10DE`, `\b(NVIDIA|GeForce)\b`, "https://www.nvidia.com/it-it/drivers/"},
}

// PaginaWU: Windows Update, driver facoltativi (dove Windows mostra i driver che ha per il PC).
const PaginaWU = "ms-settings:windowsupdate-optionalupdates"

// Pagine: le pagine che i pulsanti del risultato e della guida possono aprire (goOpenWin). Nient'altro.
func Pagine() map[string]string {
	m := map[string]string{"driver_wu": PaginaWU}
	for _, p := range Produttori {
		m["driver_"+p.Tag] = p.URL
	}
	for k, u := range pagineGuida {
		m[k] = u
	}
	return m
}

// Aiuti: i pulsanti da mostrare per le periferiche che non vanno ancora (id, nome, produttore
// di ognuna). Sempre Windows Update; in più Intel, AMD, NVIDIA se c'è una loro periferica. Stessa
// scelta dello script (PSAiuti, fatto dalla stessa tabella), qui per i test.
func Aiuti(perif [][3]string) []string {
	if len(perif) == 0 {
		return nil
	}
	out := []string{"wu"}
	for _, p := range Produttori {
		for _, d := range perif {
			if matchI(p.Id, d[0]) || matchI(p.Nome, d[1]+" "+d[2]) {
				out = append(out, p.Tag)
				break
			}
		}
	}
	return out
}

// matchI: come -match di PowerShell (senza maiuscole). Un'espressione sbagliata non trova niente.
func matchI(expr, s string) bool {
	re, err := regexp.Compile("(?i)" + expr)
	return err == nil && re.MatchString(s)
}

func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// PSSpiegaCodice: la funzione Spiega-Codice dello script, fatta dalla tabella qui sopra.
func PSSpiegaCodice() string {
	var b strings.Builder
	b.WriteString("function Spiega-Codice([int]$c) {\n  switch ($c) {\n")
	for _, p := range Codici {
		b.WriteString("    " + strconv.Itoa(p.Codice) + " { return " + psQuote(p.Testo) + " }\n")
	}
	b.WriteString("  }\n  return " + psQuote(CodiceAltro) + "\n}\n")
	return b.String()
}

// PSAiuti: la funzione Get-AiutiDriver dello script (stessa scelta di Aiuti).
func PSAiuti() string {
	var b strings.Builder
	b.WriteString("function Get-AiutiDriver($lista) {\n  $out = @('wu')\n")
	for _, p := range Produttori {
		b.WriteString("  if (@($lista | Where-Object { [string]$_.PNPDeviceID -match " + psQuote(p.Id) +
			" -or ([string]$_.Name + ' ' + [string]$_.Manufacturer) -match " + psQuote(p.Nome) + " }).Count) { $out += " + psQuote(p.Tag) + " }\n")
	}
	b.WriteString("  return $out\n}\n")
	return b.String()
}

// ClassiMai (giro 12, G12-03): le classi di periferiche che Tasso non riavvia MAI da solo, né con
// pnputil /restart-device né spegnendole e riaccendendole: dischi, controller dei dischi, sistema,
// processore, volumi, tastiere, mouse e altri dispositivi di input (HIDClass), sicurezza e firmware. Se
// non ripartissero resteresti senza disco, senza tastiera o senza mouse. Una classe che non si legge
// vale come "mai".
var ClassiMai = []string{"DiskDrive", "SCSIAdapter", "HDC", "System", "Processor", "Computer", "Volume", "VolumeSnapshot",
	"Keyboard", "Mouse", "HIDClass", "SecurityDevices", "Firmware"}

// reControllerUSB: i nomi dei controller e degli hub USB (con tastiera e mouse attaccati).
var reControllerUSB = regexp.MustCompile(`(?i)hub|controller|host`)

// RiavvioSicuro (giro 12, G12-03): la periferica (classe di Windows, ID, nome) si può riavviare da sola?
// No per le ClassiMai e per i controller e gli hub USB (classe USB: solo le periferiche USB vere, ID che
// comincia con USB\, mai USB\ROOT_HUB né un nome con hub/controller/host). Stessa regola di
// Test-PerifSicura nello script (PSPerifSicura).
func RiavvioSicuro(classe, id, nome string) bool {
	if strings.TrimSpace(classe) == "" {
		return false
	}
	for _, c := range ClassiMai {
		if strings.EqualFold(classe, c) {
			return false
		}
	}
	if strings.EqualFold(classe, "USB") {
		u := strings.ToUpper(id)
		if !strings.HasPrefix(u, `USB\`) || strings.HasPrefix(u, `USB\ROOT_HUB`) || reControllerUSB.MatchString(nome) {
			return false
		}
	}
	return true
}

// PSPerifSicura: la funzione Test-PerifSicura dello script (stessa regola di RiavvioSicuro).
func PSPerifSicura() string {
	return "function Test-PerifSicura([string]$cl, [string]$id, [string]$nome) {\n" +
		"  if (-not $cl.Trim()) { return $false }\n" +
		"  if ($cl -match " + psQuote("^("+strings.Join(ClassiMai, "|")+")$") + ") { return $false }\n" +
		"  if ($cl -eq 'USB' -and ($id -notmatch '^USB\\\\' -or $id -match '^USB\\\\ROOT_HUB' -or $nome -match " + psQuote(reControllerUSB.String()[4:]) + ")) { return $false }\n" +
		"  return $true\n}\n"
}

// DevicesScript: il passaggio "devices" (Una periferica non va / Controllo periferiche).
func DevicesScript() string {
	return "\n" + PSSpiegaCodice() + PSAiuti() + PSPerifSicura() + devicesCorpo
}

const devicesCorpo = `
$bad = @(Get-CimInstance Win32_PnPEntity -ErrorAction SilentlyContinue | Where-Object { $_.ConfigManagerErrorCode -ne 0 -and $_.ConfigManagerErrorCode -ne 22 -and $_.ConfigManagerErrorCode -ne 45 -and -not ($_.ConfigManagerErrorCode -eq 24 -and $_.Present -eq $false) })
if ($bad.Count -eq 0) { Say 'Tutte le periferiche funzionano correttamente.'; return }
if ($bad.Count -eq 1) { Say 'ATTENZIONE: 1 periferica con problemi:' } else { Say ('ATTENZIONE: ' + $bad.Count + ' periferiche con problemi:') }
foreach ($d in $bad) { Say (' - ' + $d.Name + ' (codice ' + $d.ConfigManagerErrorCode + '): ' + (Spiega-Codice ([int]$d.ConfigManagerErrorCode))) }
# Il rimedio sicuro, da solo: riavvio la periferica. Non quando manca il driver (1, 28: non serve),
# al massimo 6, mai un ID strano. Giro 12 (G12-03): mai dischi, controller, sistema, tastiere e mouse
# (Test-PerifSicura, PRIMA di tutti e due i modi: se non ripartissero resteresti senza).
# pnputil /restart-device c'è da Windows 10 2004 (19041); prima la spengo e la riaccendo.
$build = 0; try { $build = [int][Environment]::OSVersion.Version.Build } catch {}
$provata = @{}; $riavviata = @{}; $n = 0; $serveRiavvio = $false
foreach ($d in $bad) {
  $id = [string]$d.PNPDeviceID; $c = [int]$d.ConfigManagerErrorCode
  if (-not $id -or $id -match '["\r\n]' -or $c -eq 1 -or $c -eq 28 -or $n -ge 6) { continue }
  $cl = [string]$d.PNPClass
  if (-not $cl) { $dev = Get-PnpDevice -InstanceId $id -ErrorAction SilentlyContinue; if ($dev) { $cl = [string]$dev.Class } }
  if (-not (Test-PerifSicura $cl $id ([string]$d.Name))) { continue }
  $n++; $provata[$id] = $true
  if ($build -ge 19041) {
    $r = Run-Watch 'pnputil.exe' ('/restart-device "' + $id + '"') '' 60
    if ($r -eq 0) { $riavviata[$id] = $true } elseif ($r -eq 3010) { $riavviata[$id] = $true; $serveRiavvio = $true }
  } else {
    $ok = $false
    try { Disable-PnpDevice -InstanceId $id -Confirm:$false -ErrorAction Stop; Start-Sleep -Seconds 2 } catch {}
    finally { try { Enable-PnpDevice -InstanceId $id -Confirm:$false -ErrorAction Stop; $ok = $true } catch { $serveRiavvio = $true } }
    if ($ok) { $riavviata[$id] = $true }
  }
}
Say 'Faccio cercare a Windows i driver mancanti...'
[void](Run-Watch 'pnputil.exe' '/scan-devices' '' 60)
Start-Sleep -Seconds 3
$ora = @(Get-CimInstance Win32_PnPEntity -ErrorAction SilentlyContinue)
$restano = @()
$sparite = 0 # G5-N4: le periferiche che Windows non vede più non sono "sistemate"
foreach ($d in $bad) {
  $id = [string]$d.PNPDeviceID
  $e = $ora | Where-Object { [string]$_.PNPDeviceID -eq $id } | Select-Object -First 1
  if ($e -and [int]$e.ConfigManagerErrorCode -eq 0) {
    if ($riavviata[$id]) { Say ('Sistemata: ' + $d.Name + ' (riavviata).') } else { Say ('Sistemata: ' + $d.Name + ' (Windows ha trovato il driver).') }
  } elseif (-not $e) { $sparite++; Say ('Non vedo più ' + $d.Name + ': se va collegata, ricollegala.') }
  else {
    $restano += $e
    $perche = ' (codice ' + $e.ConfigManagerErrorCode + '): ' + (Spiega-Codice ([int]$e.ConfigManagerErrorCode))
    if ($riavviata[$id]) { Say ('Riavviata, ma non va ancora: ' + $e.Name + $perche) }
    elseif ($provata[$id]) { Say ('Non sono riuscito a riavviarla e non va ancora: ' + $e.Name + $perche) }
    else { Say ('Non va ancora: ' + $e.Name + $perche) }
  }
}
if ($restano.Count) {
  $aiuti = @(Get-AiutiDriver $restano)
  Say ('Per sistemarla: premi "Cerca il driver con Windows Update" qui sotto. Nella pagina che si apre guarda in "Aggiornamenti driver": se c''è la periferica, spuntala e premi "Scarica e installa".' + ' [driver:' + ($aiuti -join ',') + ']')
  Say 'Se Windows Update non ha il driver, premi "Guida passo passo": ti spiega con calma come prenderlo dal sito ufficiale.'
} elseif ($bad.Count -and -not $sparite) { Say 'Tutte sistemate.' }
if ($serveRiavvio) { Say 'Per finire serve un riavvio del PC.'; [Console]::Out.WriteLine('REBOOT') }
`

// FixScript (3.3.3): il passaggio "Ripara" di una periferica nel riquadro driver (drivers.go,
// driverFix). Prima riavviava qualsiasi periferica con pnputil e, se non riusciva, la spegneva e
// riaccendeva (anche tastiere e mouse USB in HIDClass, controller e hub). Ora vale la stessa regola di
// "Una periferica non va": Test-PerifSicura prima di tutti e due i modi; pnputil /restart-device da
// Windows 10 2004 (19041), spegni e riaccendi solo sui Windows più vecchi.
func FixScript() string {
	return "\n" + PSPerifSicura() + fixCorpo
}

const fixCorpo = `
$id = [string]$A.id
if ($id -and $id -notmatch '["\r\n]') {
  $cl = ''; $nome = ''
  $e0 = Get-CimInstance Win32_PnPEntity -ErrorAction SilentlyContinue | Where-Object { [string]$_.PNPDeviceID -eq $id } | Select-Object -First 1
  if ($e0) { $cl = [string]$e0.PNPClass; $nome = [string]$e0.Name }
  if (-not $cl) { $dev = Get-PnpDevice -InstanceId $id -ErrorAction SilentlyContinue; if ($dev) { $cl = [string]$dev.Class; if (-not $nome) { $nome = [string]$dev.FriendlyName } } }
  if (-not (Test-PerifSicura $cl $id $nome)) {
    # se non ripartisse resteresti senza disco, tastiera o mouse
    Say 'Questa periferica (disco, controller, tastiera o mouse) Tasso non la riavvia da solo: riavvia il PC.'
  } else {
    Say 'Riavvio la periferica...'
    $build = 0; try { $build = [int][Environment]::OSVersion.Version.Build } catch {}
    if ($build -ge 19041) {
      $code = Run-Hidden 'pnputil.exe' ('/restart-device "' + $id + '"')
      if ($code -eq 3010) { Say 'Windows chiede di riavviare il PC per far ripartire questa periferica.'; [Console]::Out.WriteLine('REBOOT') }
    } else {
      # Windows vecchio senza /restart-device: la spengo e la riaccendo
      try { Disable-PnpDevice -InstanceId $id -Confirm:$false -ErrorAction Stop; Start-Sleep -Seconds 2 } catch {}
      finally { try { Enable-PnpDevice -InstanceId $id -Confirm:$false -ErrorAction Stop } catch { Say 'ATTENZIONE: non sono riuscito a riaccendere la periferica: riavvia il PC e tornerà a posto.'; [Console]::Out.WriteLine('REBOOT') } }
    }
  }
}
Say 'Faccio cercare a Windows i driver mancanti...'
[void](Run-Hidden 'pnputil.exe' '/scan-devices')
Start-Sleep -Seconds 3
if ($id) {
  $e = Get-CimInstance Win32_PnPEntity -ErrorAction SilentlyContinue | Where-Object { $_.PNPDeviceID -eq $id } | Select-Object -First 1
  if ($e -and [int]$e.ConfigManagerErrorCode -eq 0) { Say 'Fatto: ora la periferica funziona.' }
  elseif ($e) { Say ('La periferica ha ancora un problema (codice ' + $e.ConfigManagerErrorCode + '). Prova "Cerca driver nuovi" qui sopra o il sito del produttore.') }
  else { Say 'Fatto. Se la periferica è scollegata, ricollegala.' }
} else { Say 'Fatto.' }
`
