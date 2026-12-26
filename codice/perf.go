package main

// Sezione "Prestazioni+" (overclock sicuro): legge i componenti del PC e dà consigli
// su misura, SENZA toccare da solo frequenze o voltaggi. Apre gli strumenti ufficiali
// e spiega come fare restando sotto i limiti del produttore.

import (
	"encoding/json"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
)

func perfScan() {
	r := runPS(perfScript, 2*time.Minute, nil)
	emit("onPerf", decodeJSON(r.JSON))
}

// setPerfProfile attiva il piano energetico "Prestazioni elevate" (on) o "Bilanciato" (off).
// È reversibile e non modifica l'hardware: cambia solo come Windows gestisce la CPU.
// Dopo rilegge il piano attivo: risponde "ok1" (Prestazioni elevate attivo) o "ok0" (no) e manda prima
// i messaggi dello script (onPerfMsgs), così la finestra dice cosa è successo davvero (per esempio sui Ryzen X3D
// resta Bilanciato di proposito, o il PC ha solo il piano Bilanciato).
func setPerfProfile(on bool) string {
	modeMu.Lock()
	defer modeMu.Unlock()
	if !ensureSnapshot() {
		return "Non riesco a salvare com'era Windows, quindi per sicurezza non cambio niente. Riprova tra poco."
	}
	var msgs []string
	r := runPS(perfProfileScript(on)+perfStateScript, time.Minute, func(m string) { msgs = append(msgs, m) })
	var st struct {
		High *bool `json:"high"`
	}
	if r.JSON == "" || json.Unmarshal([]byte(r.JSON), &st) != nil || st.High == nil {
		return "Non riesco a rileggere il piano energetico di Windows: controlla in Impostazioni → Sistema → Alimentazione."
	}
	// i messaggi vanno a parte (ognuno si traduce da solo), prima della risposta
	emit("onPerfMsgs", map[string]interface{}{"msgs": msgs})
	if *st.High {
		return "ok1"
	}
	return "ok0"
}

// psOverlayAdesso (3.3.5): Windows tiene una modalità energetica per il caricatore e una per la batteria, e
// "powercfg /overlaysetactive" cambia solo quella di adesso: leggo la stessa.
const psOverlayAdesso = `
function Get-OverlayAdesso {
  $n = 'ActiveOverlayAcPowerScheme'
  if (On-Battery) { $n = 'ActiveOverlayDcPowerScheme' }
  return [string](Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control\Power\User\PowerSchemes' -Name $n -ErrorAction SilentlyContinue).$n
}
`

// perfStateScript rilegge il piano energetico attivo (stesso controllo di perfScript).
const perfStateScript = psOverlayAdesso + `
$scheme = ''
try { $scheme = (powercfg /getactivescheme) | Out-String } catch {}
$highOn = ($scheme -match $TassoPianoMax)
# Su PC con il solo Bilanciato (o Ryzen X3D) Use-HighPerf mette la modalità "Prestazioni ottimali":
# conta come accesa, così il pulsante permette di tornare indietro.
$ov = (Get-OverlayAdesso)
if ([string]$ov -match 'ded574b5-45a0-4f42-8737-46345c09c238') { $highOn = $true }
[Console]::Out.WriteLine('JSON ' + (ConvertTo-Json -InputObject ([ordered]@{ high = [bool]$highOn }) -Compress))
`

// perfToolPaths: dove si installano gli strumenti ufficiali (le stesse cartelle che controlla perfScript).
func perfToolPaths(id string) []string {
	var pf, pf86 string
	if p, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0); err == nil {
		pf = p
	}
	if p, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFilesX86, 0); err == nil {
		pf86 = p
	}
	var out []string
	add := func(base string, rel ...string) {
		if base != "" {
			out = append(out, filepath.Join(append([]string{base}, rel...)...))
		}
	}
	switch id {
	case "afterburner":
		add(pf86, "MSI Afterburner", "MSIAfterburner.exe")
		add(pf, "MSI Afterburner", "MSIAfterburner.exe")
	case "ryzen":
		add(pf, "AMD", "RyzenMaster", "bin", "AMDRyzenMasterx64.exe")
		add(pf, "AMD", "RyzenMasterMonitoringSDK", "bin", "AMDRyzenMasterx64.exe")
	case "xtu":
		add(pf, "Intel", "Intel(R) Extreme Tuning Utility", "Client", "PerfTune.exe")
		add(pf86, "Intel", "Intel(R) Extreme Tuning Utility", "Client", "PerfTune.exe")
	}
	return out
}

// openPerfTool apre lo strumento ufficiale se installato ("app"), altrimenti la sua pagina ufficiale ("web").
func openPerfTool(id string) string {
	urls := map[string]string{
		"afterburner": "https://www.msi.com/Landing/afterburner/graphics-cards",
		"ryzen":       "https://www.amd.com/en/products/software/ryzen-master.html",
		"xtu":         "https://www.intel.com/content/www/us/en/download/17881/intel-extreme-tuning-utility-intel-xtu.html",
	}
	u, ok := urls[id]
	if !ok {
		return "no"
	}
	for _, p := range perfToolPaths(id) {
		if fileExists(p) && openPath(p, "") {
			return "app"
		}
	}
	openURL(u)
	return "web"
}

func perfProfileScript(on bool) string {
	// Molti PC (soprattutto portatili nuovi) hanno solo il piano "Bilanciato": Use-HighPerf lo crea o,
	// se non si può, mette la modalità "Prestazioni ottimali".
	if on {
		return modeBase + perfPrimaScript + "\nSave-PerfPrima\nUse-HighPerf\n"
	}
	return modeBase + perfPrimaScript + "\nRestore-PerfPrima\nRemove-HighAdded\n"
}

// perfPrimaScript (3.2): prima di accendere il profilo salvo il piano energetico e la modalità di
// risparmio energia di adesso; spegnendolo rimetto quelli (prima tornava sempre a Bilanciato, anche
// con il piano del produttore del PC o con Risparmio energia). Senza niente di salvato: Bilanciato.
const perfPrimaScript = psOverlayAdesso + `
$PerfKey = 'HKCU:\Software\Tasso\PrimaDelProfilo'
$GuidRe = '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$'
$PerfOttimali = 'ded574b5-45a0-4f42-8737-46345c09c238'
function Get-PerfLati {
  # la modalità scelta con il caricatore (AC) e a batteria (DC)
  $k = Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control\Power\User\PowerSchemes' -ErrorAction SilentlyContinue
  return @{ AC = [string](Get-OverlayVero 'AC' ([string]$k.ActiveOverlayAcPowerScheme)); DC = [string](Get-OverlayVero 'DC' ([string]$k.ActiveOverlayDcPowerScheme)) }
}
function Save-PerfPrima {
  $sch = (@(powercfg /getactivescheme 2>$null) -join ' ')
  $g = [regex]::Match($sch, '[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}').Value
  $ov = [string](Get-OverlayAdesso)
  # già al massimo (profilo acceso, o messo da una modalità): tengo quello salvato prima
  $alto = ($sch -match $TassoPianoMax) -or ($ov -match 'ded574b5-45a0-4f42-8737-46345c09c238')
  if (-not $g -or $alto) { return }
  $lati = Get-PerfLati
  # l'altro lato è al massimo per il profilo acceso prima di staccare (o attaccare) la spina: vale quello salvato allora
  $gia = Get-ItemProperty -Path $PerfKey -ErrorAction SilentlyContinue
  if ($gia -and [string]$gia.Plan -match $GuidRe -and ($lati.AC -match $PerfOttimali -or $lati.DC -match $PerfOttimali)) { return }
  try {
    Remove-Item -Path $PerfKey -Recurse -Force -ErrorAction SilentlyContinue
    New-Item -Path $PerfKey -Force -ErrorAction Stop | Out-Null
    New-ItemProperty -Path $PerfKey -Name 'Plan' -Value $g -PropertyType String -Force -ErrorAction Stop | Out-Null
    foreach ($l in @('AC', 'DC')) { if ($lati[$l] -match $GuidRe) { New-ItemProperty -Path $PerfKey -Name ('Overlay' + $l) -Value $lati[$l] -PropertyType String -Force | Out-Null } }
  } catch {}
}
function Restore-PerfPrima {
  $p = Get-ItemProperty -Path $PerfKey -ErrorAction SilentlyContinue
  $ok = $false
  if ($p -and [string]$p.Plan -match $GuidRe) { $ok = Use-Plan ([string]$p.Plan) }
  if (-not $ok) { [void](Use-Plan $BAL) }
  $ov = '00000000-0000-0000-0000-000000000000'
  $qui = 'AC'; $altro = 'DC'; if (On-Battery) { $qui = 'DC'; $altro = 'AC' }
  $sv = [string]$p.('Overlay' + $qui); if (-not $sv) { $sv = [string]$p.Overlay }  # Overlay: salvato da una versione vecchia
  if ($ok -and $sv -match $GuidRe -and $sv -notmatch $PerfOttimali) { $ov = $sv }
  # acceso con la spina e spento a batteria (o al contrario): anche l'altro lato torna com'era
  $sa = [string]$p.('Overlay' + $altro); if (-not $sa -and $altro -eq 'AC') { $sa = [string]$p.Overlay }
  if ($p -and (Get-PerfLati)[$altro] -match $PerfOttimali -and $sa -notmatch $PerfOttimali) { if ($sa -notmatch $GuidRe) { $sa = '00000000-0000-0000-0000-000000000000' }; Set-OverlayAltroLato $altro $sa }
  powercfg /overlaysetactive $ov 2>$null | Out-Null
  Remove-Item -Path $PerfKey -Recurse -Force -ErrorAction SilentlyContinue
}
`

const perfScript = psOverlayAdesso + `
$cpu = Get-CimInstance Win32_Processor -ErrorAction SilentlyContinue | Select-Object -First 1
# Portatile: la decisione di Ottimizza tutto (giro 10, G10-02: votopc.Portatile da Go; tipo di PC, telaio e
# la batteria solo se non è un UPS USB). Nel dubbio non lo dico (come prima).
$isLaptop = [bool]($TassoPortatile -and -not $TassoPortatileDubbio)
# Prima la scheda video vera (NVIDIA, Radeon, Arc), poi quella dentro il processore.
$gpu = @(Get-CimInstance Win32_VideoController -ErrorAction SilentlyContinue | Where-Object { $_.Name -match 'NVIDIA|AMD|Radeon|GeForce|RTX|GTX|Arc|Intel' } | Sort-Object { if ($_.Name -match 'NVIDIA|GeForce|RTX|GTX|Radeon RX|Radeon Pro|Arc\(TM\) [AB]|Arc [AB]') { 0 } else { 1 } }) | Select-Object -First 1
$bb = Get-CimInstance Win32_BaseBoard -ErrorAction SilentlyContinue | Select-Object -First 1
$mem = @(Get-CimInstance Win32_PhysicalMemory -ErrorAction SilentlyContinue)
$cur = 0; $rated = 0; $tot = [long]0
$ddr = 0; $pnRated = 0
foreach ($m in $mem) {
  $t = [int]$m.SMBIOSMemoryType; if ($t -eq 26) { $ddr = 4 } elseif ($t -eq 34) { $ddr = 5 }
  # La velocità vera del kit è spesso scritta nel codice del modulo (es. F4-3600C16, CMK16GX4M2B3200C16, KF436C17).
  $pn = ([string]$m.PartNumber).Trim()
  $mm = [regex]::Match($pn, '(?i)(?:F[45]-|X[45]M\d[A-Z]?|-)(\d{4})[CJ]\d{2}')
  if ($mm.Success) { $v = [int]$mm.Groups[1].Value; if ($v -gt $pnRated -and $v -lt 9000) { $pnRated = $v } }
  else { $mk = [regex]::Match($pn, '(?i)^KF[45](\d{2})C'); if ($mk.Success) { $v = [int]$mk.Groups[1].Value * 100; if ($v -gt $pnRated) { $pnRated = $v } } }
  if ($m.ConfiguredClockSpeed -and [int]$m.ConfiguredClockSpeed -gt $cur) { $cur = [int]$m.ConfiguredClockSpeed }
  if ($m.Speed -and [int]$m.Speed -gt $rated) { $rated = [int]$m.Speed }
  if ($m.Capacity) { $tot += [long]$m.Capacity }
}
$cpuName = ([string]$cpu.Name).Trim()
$cpuVendor = 'altro'; if ($cpuName -match 'AMD|Ryzen|Threadripper') { $cpuVendor = 'amd' } elseif ($cpuName -match 'Intel|Core|Pentium|Celeron') { $cpuVendor = 'intel' }
$gpuName = ([string]$gpu.Name).Trim()
$gpuVendor = 'altro'; if ($gpuName -match 'NVIDIA|GeForce|RTX|GTX') { $gpuVendor = 'nvidia' } elseif ($gpuName -match 'AMD|Radeon') { $gpuVendor = 'amd' } elseif ($gpuName -match 'Intel|Arc') { $gpuVendor = 'intel' }
function Find-Tool($paths) { foreach ($p in $paths) { if ($p -and (Test-Path -LiteralPath $p)) { return $true } }; return $false }
$pf = $env:ProgramFiles; $pf86 = ${env:ProgramFiles(x86)}
$afterburner = Find-Tool @((Join-Path $pf86 'MSI Afterburner\MSIAfterburner.exe'), (Join-Path $pf 'MSI Afterburner\MSIAfterburner.exe'))
$ryzen = Find-Tool @((Join-Path $pf 'AMD\RyzenMaster\bin\AMDRyzenMasterx64.exe'), (Join-Path $pf 'AMD\RyzenMasterMonitoringSDK\bin\AMDRyzenMasterx64.exe'))
$xtu = Find-Tool @((Join-Path $pf 'Intel\Intel(R) Extreme Tuning Utility\Client\PerfTune.exe'), (Join-Path $pf86 'Intel\Intel(R) Extreme Tuning Utility\Client\PerfTune.exe'))
$scheme = ''
try { $scheme = (powercfg /getactivescheme) | Out-String } catch {}
$highOn = ($scheme -match $TassoPianoMax)
$ov = (Get-OverlayAdesso)
if ([string]$ov -match 'ded574b5-45a0-4f42-8737-46345c09c238') { $highOn = $true }
$o = [ordered]@{
  cpu = $cpuName; cpuVendor = $cpuVendor; gpu = $gpuName; gpuVendor = $gpuVendor;
  board = ((([string]$bb.Manufacturer).Trim() + ' ' + ([string]$bb.Product).Trim()).Trim());
  ramCur = $cur; ramRated = $rated; ramDdr = $ddr; ramKit = $pnRated; laptop = $isLaptop; ramCount = $mem.Count; ramGB = [math]::Round($tot / 1GB, 0);
  afterburner = $afterburner; ryzen = $ryzen; xtu = $xtu; highPerf = [bool]$highOn
}
[Console]::Out.WriteLine('JSON ' + (ConvertTo-Json -InputObject $o -Compress -Depth 3))
`
