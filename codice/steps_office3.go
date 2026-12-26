package main

// Modalità Ufficio, novità 3.1 (approvate da Sergio il 22/11): Pronto per la videochiamata?,
// Modalità riunione, Chi ha usato webcam e microfono, Blocca il PC quando ti alzi.
// Stanno in Pulisci e ripara → Risolvi un problema, in cima, nel gruppo "Novità" (per 14 giorni, poi nei
// gruppi Teams e riunioni e sicurezza: index.html, nadd).
// Regole di sempre: niente documenti toccati, ogni impostazione cambiata si salva prima e si
// rimette com'era premendo di nuovo lo stesso pulsante.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// ofHelpers3: stato delle novità e "chi usa adesso". Lo stato sta in Programmi\Tasso\lavoro\ufficio,
// dove scrivono solo gli amministratori (in AppData un programma qualsiasi potrebbe cambiarlo
// o sostituire la cartella, e Tasso ci lavora da amministratore).
const ofHelpers3 = `
$OfState = if ($TassoCartella) { Join-Path $TassoCartella 'lavoro\ufficio' } else { Join-Path ([Environment]::GetFolderPath('ProgramFiles')) 'Tasso\lavoro\ufficio' }
# lo stato è di chi usa Tasso (le notifiche e lo schermo sono suoi): un file per utente
$OfSid = [Security.Principal.WindowsIdentity]::GetCurrent().User.Value
if (-not (Test-Path -LiteralPath $OfState)) { New-Item -ItemType Directory -Path $OfState -Force | Out-Null }
function Get-CapUse([string]$what) {
  # Programmi che hanno usato webcam o microfono (dato di Windows: Impostazioni > Privacy).
  $out = @()
  $b = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\' + $what
  $keys = @(Get-ChildItem -LiteralPath $b -ErrorAction SilentlyContinue | Where-Object { $_.PSChildName -ne 'NonPackaged' }) + @(Get-ChildItem -LiteralPath ($b + '\NonPackaged') -ErrorAction SilentlyContinue)
  # Windows lascia voci "mai finite" quando un programma si chiude di colpo: come micInUso in Go,
  # "adesso" vale solo per un uso iniziato dopo l'accensione del PC e, per i programmi normali,
  # con il programma ancora aperto.
  $boot = [long]0; try { $boot = (Get-CimInstance Win32_OperatingSystem -ErrorAction Stop).LastBootUpTime.ToFileTime() } catch {}
  $open = $null
  foreach ($k in $keys) {
    $p = Get-ItemProperty -LiteralPath $k.PSPath -ErrorAction SilentlyContinue
    if (-not $p -or -not $p.LastUsedTimeStart) { continue }
    $start = [long]$p.LastUsedTimeStart; if ($start -le 0) { continue }
    $nm = [string]$k.PSChildName; $full = ''
    if ($nm -match '#') { $full = $nm -replace '#', '\'; $nm = Split-Path $full -Leaf } else { $nm = ($nm -split '_')[0] }
    $pretty = $nm
    if ($full -and (Test-Path -LiteralPath $full)) { try { $d = (Get-Item -LiteralPath $full).VersionInfo.FileDescription; if ($d) { $pretty = $d.Trim() } } catch {} }
    elseif (-not $full -and $nm -match '\.') { $pretty = ($nm -split '\.')[-1] }
    $now = ([long]$p.LastUsedTimeStop -eq 0) -and ($start -ge $boot)
    if ($now -and $full) {
      if ($null -eq $open) { $open = @(Get-Process -ErrorAction SilentlyContinue | ForEach-Object { try { [string]$_.Path } catch {} } | Where-Object { $_ }) }
      $now = [bool](@($open | Where-Object { $_ -ieq $full }).Count)
    }
    try { $when = [DateTime]::FromFileTime($start) } catch { continue }
    $out += [pscustomobject]@{ Name = $pretty; When = $when; Now = $now; Voce = [string]$k.PSChildName }
  }
  return $out
}
function Fmt-When([DateTime]$t) {
  $d = (Get-Date).Date
  if ($t.Date -eq $d) { return 'oggi alle ' + $t.ToString('HH:mm') }
  if ($t.Date -eq $d.AddDays(-1)) { return 'ieri alle ' + $t.ToString('HH:mm') }
  return $t.ToString('dd/MM') + ' alle ' + $t.ToString('HH:mm')
}
`

func ofs3(s string) string { return ofHelpers + ofHelpers3 + s }

// Fine della Modalità riunione: la usano il pulsante (spegni) e la guardia di Tasso (officeGuardia)
// che la spegne da sola a fine chiamata. Su disco c'è solo riunione.json, e ogni valore si controlla.
const ofRiunioneFine = `
function Fine-Riunione([string]$perche) {
  $OfState = if ($TassoCartella) { Join-Path $TassoCartella 'lavoro\ufficio' } else { Join-Path ([Environment]::GetFolderPath('ProgramFiles')) 'Tasso\lavoro\ufficio' }
  $OfSid = [Security.Principal.WindowsIdentity]::GetCurrent().User.Value
  $f = Join-Path $OfState ('riunione-' + $OfSid + '.json')
  if (-not (Test-Path -LiteralPath $f)) { return $false }
  try { $s = Get-Content -LiteralPath $f -Raw | ConvertFrom-Json } catch {
    # illeggibile: non so cosa rimettere. Non lo cancello: lo metto da parte (per capire cosa è successo)
    Move-Item -LiteralPath $f -Destination (Join-Path $OfState ('riunione-illeggibile-' + (Get-Date).ToString('yyyyMMdd-HHmmss') + '.json')) -Force -ErrorAction SilentlyContinue
    # 3.3.5: le notifiche le aveva spente Tasso: tornano accese (valore mancante = accese)
    foreach ($kv in @(@('HKCU:\Software\Microsoft\Windows\CurrentVersion\Notifications\Settings', 'NOC_GLOBAL_SETTING_TOASTS_ENABLED'), @('HKCU:\Software\Microsoft\Windows\CurrentVersion\PushNotifications', 'ToastEnabled'))) { Remove-ItemProperty -LiteralPath $kv[0] -Name $kv[1] -ErrorAction SilentlyContinue }
    return $false
  }
  $n = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Notifications\Settings'
  $t = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\PushNotifications'
  if ([string]$s.noc -match '^[01]$') { Set-ItemProperty -LiteralPath $n -Name 'NOC_GLOBAL_SETTING_TOASTS_ENABLED' -Value ([int]$s.noc) -Type DWord -ErrorAction SilentlyContinue } else { Remove-ItemProperty -LiteralPath $n -Name 'NOC_GLOBAL_SETTING_TOASTS_ENABLED' -ErrorAction SilentlyContinue }
  if ([string]$s.toast -match '^[01]$') { Set-ItemProperty -LiteralPath $t -Name 'ToastEnabled' -Value ([int]$s.toast) -Type DWord -ErrorAction SilentlyContinue } else { Remove-ItemProperty -LiteralPath $t -Name 'ToastEnabled' -ErrorAction SilentlyContinue }
  # F20-9: rileggo, e "tornati come prima" lo dice solo chi è tornato davvero (2 = non tutto)
  $parz = $false
  $wuResta = $false
  foreach ($kv in @(@($n, 'NOC_GLOBAL_SETTING_TOASTS_ENABLED', [string]$s.noc), @($t, 'ToastEnabled', [string]$s.toast))) {
    $ora = $null; try { $ora = (Get-Item -LiteralPath $kv[0] -ErrorAction Stop).GetValue($kv[1], $null) } catch {}
    if ($kv[2] -match '^[01]$') { if ($ora -eq $null -or [string]$ora -ne $kv[2]) { $parz = $true } } elseif ($ora -ne $null) { $parz = $true }
  }
  # 3.3.5: con la modalità Gaming, FPS o Film accesa le notifiche restano in pausa: le rimette lei quando finisce
  # (il suo "com'era" è già quello di prima della riunione)
  if ($TassoNotifPausa) { Set-ItemProperty -LiteralPath $t -Name 'ToastEnabled' -Value 0 -Type DWord -ErrorAction SilentlyContinue }
  # correzioni-2 (Ufficio-2 O2): il piano di prima torna solo se adesso c'è ancora quello messo da Tasso
  # (planTasso). Se Tasso non l'aveva cambiato (a batteria, deciso dall'ufficio, già al massimo) o se
  # durante la riunione l'hai cambiato tu, resta quello di adesso. File di una versione di prima (senza
  # planTasso): come prima, il piano torna sempre.
  $guid = '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$'
  $rimettiPiano = $true
  $pt = $s.PSObject.Properties['planTasso']
  if ($pt) {
    $rimettiPiano = $false
    if ([string]$pt.Value -match $guid) {
      $pOra = [regex]::Match((& (Join-Path $TassoSys32 'powercfg.exe') /getactivescheme | Out-String), '[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}').Value
      $rimettiPiano = ($pOra -and $pOra -ieq [string]$pt.Value)
    }
  }
  if ($rimettiPiano -and [string]$s.plan -match $guid) { & (Join-Path $TassoSys32 'powercfg.exe') /setactive ([string]$s.plan) | Out-Null }
  if ($s.wu -eq $true) {
    # tolgo la pausa solo se è ancora quella messa da Tasso (se nel frattempo l'hai cambiata tu, resta)
    $u = 'HKLM:\SOFTWARE\Microsoft\WindowsUpdate\UX\Settings'
    $ex = ''; try { $ex = [string](Get-ItemProperty -LiteralPath $u -Name 'PauseUpdatesExpiryTime' -ErrorAction Stop).PauseUpdatesExpiryTime } catch {}
    if ($ex -and $ex -eq [string]$s.wufine) {
      foreach ($v in 'PauseUpdatesStartTime','PauseUpdatesExpiryTime','PauseFeatureUpdatesStartTime','PauseFeatureUpdatesEndTime','PauseQualityUpdatesStartTime','PauseQualityUpdatesEndTime') { Remove-ItemProperty -LiteralPath $u -Name $v -ErrorAction SilentlyContinue }
      # V1 (3.3.3): rileggo: se la pausa è rimasta (senza permessi) lo dico, invece di cancellare il file in silenzio
      $ex2 = ''; try { $ex2 = [string](Get-ItemProperty -LiteralPath $u -Name 'PauseUpdatesExpiryTime' -ErrorAction Stop).PauseUpdatesExpiryTime } catch {}
      # H04 (3.3.3): la pausa rimasta ha il suo avviso (3), non "aggiornamenti tornati come prima". Il file
      # si cancella lo stesso: tenendolo, la guardia (dopo 4 ore) riproverebbe ogni 30 secondi. La pausa
      # comunque finisce da sola alla sua scadenza (wufine).
      if ($ex2) { $wuResta = $true }
    }
  }
  $od = [string]$s.od
  if ($od -and (Split-Path $od -Leaf) -ieq 'OneDrive.exe' -and (Test-Path -LiteralPath $od) -and -not (Get-MyProcess OneDrive).Count) {
    # Esplora file lo fa partire come utente normale (OneDrive non va mai da amministratore)
    Start-Process -FilePath (Join-Path $TassoWin 'explorer.exe') -ArgumentList ('"' + $od + '"')
  }
  Add-Content -LiteralPath (Join-Path $OfState 'riunione.log') -Value ((Get-Date).ToString('yyyy-MM-dd HH:mm') + ' spenta (' + $perche + ')') -ErrorAction SilentlyContinue
  # per ultimo: se qualcosa si interrompe a metà, al prossimo giro si rimette tutto di nuovo
  Remove-Item -LiteralPath $f -Force -ErrorAction SilentlyContinue
  if ($wuResta) { return 3 }
  if ($parz) { return 2 }
  return $true
}
`

var officeSteps3 = []Step{
	{ID: "of_new_call", Profilo: true, Name: "Tutto pronto per la videochiamata?", Desc: "Prova in pochi secondi webcam, microfono, casse o cuffie e internet. Ti dice cosa va e cosa no e, se serve, ti propone la riparazione con un pulsante. Controlla e spiega.", Level: 0, Minutes: 0.2, Timeout: 90 * time.Second, Script: ofs3(`
Say 'Provo webcam, microfono, casse e internet...'
$fix = @(); $bad = 0
# Internet: Teams/Zoom/Meet usano la porta 443; il ping misura quanto è pronta la linea. In Gaming niente Teams:
# basta sapere se internet c'è (Test-Internet).
$tcp = $false
if ($TassoUfficio) { try { $c = New-Object System.Net.Sockets.TcpClient; $a = $c.BeginConnect('teams.microsoft.com', 443, $null, $null); if ($a.AsyncWaitHandle.WaitOne(4000) -and $c.Connected) { $tcp = $true }; $c.Close() } catch {} }
$ms = @(); $lost = 0
$pg = New-Object System.Net.NetworkInformation.Ping
foreach ($i in 1..5) { try { $r = $pg.Send('1.1.1.1', 1500); if ($r.Status -eq 'Success') { $ms += [int]$r.RoundtripTime } else { $lost++ } } catch { $lost++ } }
if (-not $tcp) { $tcp = Test-Internet }
if (-not $tcp -and -not $ms.Count) { Say 'NO  Internet: non raggiungo internet. Senza rete la chiamata non parte.'; $fix += 'of_wifi_conn'; $bad++ }
elseif ($ms.Count) {
  $avg = [int](($ms | Measure-Object -Average).Average)
  if ($avg -gt 150 -or $lost -ge 2) { Say ('ATTENZIONE  Internet: lento o a singhiozzo (' + $avg + ' ms, ' + $lost + ' risposte perse su 5). La chiamata può bloccarsi: avvicinati al Wi-Fi o usa il cavo.'); $bad++ }
  else { Say ('OK  Internet: va bene (' + $avg + ' ms).') }
} elseif ($TassoUfficio) { Say 'OK  Internet: raggiungo Teams (il ping è bloccato da questa rete, ma la chiamata funziona).' }
else { Say 'OK  Internet: raggiungo internet (il ping è bloccato da questa rete, ma la chiamata funziona).' }
# Webcam
$cams = @(Get-PnpDevice -PresentOnly -ErrorAction SilentlyContinue | Where-Object { ([string]$_.Class -eq 'Camera' -or ([string]$_.Class -eq 'Image' -and $_.FriendlyName -match 'cam')) -and $_.FriendlyName -notmatch 'Scanner|\bIR\b' })
$pvc = Get-Privacy 'webcam'
if (-not $cams.Count -and -not $TassoUfficio) { Say 'INFO  Webcam: non c''è (per la chat vocale non serve).' }
elseif (-not $cams.Count) { Say 'NO  Webcam: Windows non la vede. Sul portatile cerca la tendina sopra lo schermo o il tasto con la telecamera barrata.'; $fix += 'of_meet_cam'; $bad++ }
elseif (@($cams | Where-Object { $_.Status -ne 'OK' }).Count -eq $cams.Count) { Say ('NO  Webcam: c''è (' + $cams[0].FriendlyName + ') ma è spenta o ha un problema.'); $fix += 'of_meet_cam'; $bad++ }
elseif ($pvc.pc -eq 'Deny' -or $pvc.all -eq 'Deny' -or $pvc.desk -eq 'Deny') { Say 'NO  Webcam: Windows la blocca ai programmi (privacy).'; $fix += 'of_meet_cam'; $bad++ }
else {
  $busy = @(Get-CapUse 'webcam' | Where-Object { $_.Now } | ForEach-Object { $_.Name } | Select-Object -Unique)
  if ($busy.Count) { Say ('ATTENZIONE  Webcam: la sta già usando ' + ($busy -join ', ') + '. Se non è il programma della chiamata chiudilo: una sola app alla volta può usarla.') }
  else { Say ('OK  Webcam: pronta (' + $cams[0].FriendlyName + ').') }
}
# Microfono e casse (quelli scelti per le chiamate)
if (Use-Audio) {
  $mic = [TassoAudio]::State(1, 2)
  if (-not $mic) { Say 'NO  Microfono: Windows non vede nessun microfono. Collega le cuffie.'; $fix += 'of_meet_mic'; $bad++ }
  else { $pa = $mic.Split('|'); if ($pa[0] -eq '1') { Say 'NO  Microfono: è IN MUTO in Windows.'; $fix += 'of_meet_mic'; $bad++ } elseif ([int]$pa[1] -lt 30) { Say ('NO  Microfono: volume troppo basso (' + $pa[1] + '%).'); $fix += 'of_meet_mic'; $bad++ } else { Say ('OK  Microfono: acceso, volume ' + $pa[1] + '%.') } }
  $spk = [TassoAudio]::State(0, 2)
  if (-not $spk) { Say 'NO  Casse/cuffie: Windows non vede niente per sentire.'; $fix += 'of_meet_speaker'; $bad++ }
  else { $pa = $spk.Split('|'); if ($pa[0] -eq '1') { Say 'NO  Casse/cuffie: sono IN MUTO.'; $fix += 'of_meet_speaker'; $bad++ } elseif ([int]$pa[1] -lt 15) { Say ('NO  Casse/cuffie: volume troppo basso (' + $pa[1] + '%).'); $fix += 'of_meet_speaker'; $bad++ } else { Say ('OK  Casse/cuffie: accese, volume ' + $pa[1] + '%.') } }
} else { Say 'ATTENZIONE  Audio: non riesco a leggere microfono e casse su questo PC.' }
$pvm = Get-Privacy 'microphone'
if ($pvm.pc -eq 'Deny' -or $pvm.all -eq 'Deny' -or $pvm.desk -eq 'Deny') { Say 'NO  Microfono: Windows lo blocca ai programmi (privacy).'; if ($fix -notcontains 'of_meet_mic') { $fix += 'of_meet_mic' }; $bad++ }
if (-not $bad -and -not $TassoUfficio) { Say 'Tutto pronto per la chat vocale.' }
elseif (-not $bad) { Say 'Tutto pronto per la videochiamata.' }
elseif ($fix.Count) { Say ('Da sistemare: ' + $bad + '. Premi "Ripara adesso" qui sotto. [ripara:' + (($fix | Select-Object -Unique) -join ',') + ']') }
else { Say 'Niente da riparare in automatico: segui il consiglio qui sopra.' }
`)},
	{ID: "of_new_meeting", Profilo: true, Name: "Modalità riunione", Desc: "Premi prima di una chiamata: niente notifiche, OneDrive e aggiornamenti di Windows in pausa, alimentazione al massimo se il PC lo permette. A fine chiamata (con Tasso aperto) si spegne da sola e rimette tutto com'era. Premi di nuovo per spegnerla subito.", Level: 0, Minutes: 0.4, Timeout: 2 * time.Minute, Script: ofs3(`
$f = Join-Path $OfState ('riunione-' + $OfSid + '.json')
` + ofRiunioneFine + `
if (Test-Path -LiteralPath $f) {
  $fine = Fine-Riunione 'pulsante'
  if (3 -eq $fine) {
    Say 'ATTENZIONE  Modalità riunione spenta, ma Windows non mi ha lasciato togliere la pausa degli aggiornamenti: finisce da sola alla scadenza, oppure toglila tu in Impostazioni > Windows Update > Riprendi aggiornamenti. Controlla anche le notifiche in Impostazioni > Sistema > Notifiche.'
  } elseif (2 -eq $fine) { # ($true -eq 2 sarebbe vero: il numero a sinistra)
    Say 'ATTENZIONE  Modalità riunione spenta: OneDrive, aggiornamenti e alimentazione sono tornati come prima, ma Windows non mi ha lasciato rimettere le notifiche. Controllale tu in Impostazioni > Sistema > Notifiche.'
  } elseif ($fine) {
    Say 'Modalità riunione SPENTA: notifiche, OneDrive, aggiornamenti e alimentazione sono tornati come prima.'
    if ($TassoNotifPausa) { Say 'Le notifiche restano in pausa finché è accesa la modalità Gaming, FPS o Film.' }
  } else {
    Say 'ATTENZIONE  Modalità riunione spenta, ma il file con le impostazioni di prima era rovinato: non ho potuto rimetterle. Controlla tu notifiche (Impostazioni > Sistema > Notifiche), OneDrive e il piano di alimentazione.'
  }
  return
}
$n = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Notifications\Settings'
$t = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\PushNotifications'
$s = @{ noc = ''; toast = ''; plan = ''; planTasso = ''; wu = $false; wufine = ''; od = ''; at = (Get-Date).ToUniversalTime().ToString('o'); id = [guid]::NewGuid().ToString('N') }
try { $s.noc = [string](Get-ItemProperty -LiteralPath $n -Name 'NOC_GLOBAL_SETTING_TOASTS_ENABLED' -ErrorAction Stop).NOC_GLOBAL_SETTING_TOASTS_ENABLED } catch {}
try { $s.toast = [string](Get-ItemProperty -LiteralPath $t -Name 'ToastEnabled' -ErrorAction Stop).ToastEnabled } catch {}
$m = [regex]::Match((& powercfg.exe /getactivescheme | Out-String), '[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}')
if ($m.Success) { $s.plan = $m.Value }
# Prima salvo com'era, poi cambio: se Tasso o il PC si spengono, premendo di nuovo torna tutto.
$s | ConvertTo-Json | Set-Content -LiteralPath $f -Encoding UTF8
# 3.3.3: se il file non si è scritto, premendo di nuovo non potrei rimettere com'era: non cambio niente
if (-not (Test-Path -LiteralPath $f)) { Say 'Non riesco a salvare com''era: non cambio niente.'; return }
foreach ($c in @($n, $t)) { if (-not (Test-Path -LiteralPath $c)) { New-Item -Path $c -Force -ErrorAction SilentlyContinue | Out-Null } }
Set-ItemProperty -LiteralPath $n -Name 'NOC_GLOBAL_SETTING_TOASTS_ENABLED' -Value 0 -Type DWord
Set-ItemProperty -LiteralPath $t -Name 'ToastEnabled' -Value 0 -Type DWord
# 3.3.4: "spente" solo se rileggendo Windows le ha spente davvero
$nOff = $true
foreach ($kv in @(@($n, 'NOC_GLOBAL_SETTING_TOASTS_ENABLED'), @($t, 'ToastEnabled'))) { $ora = $null; try { $ora = (Get-Item -LiteralPath $kv[0] -ErrorAction Stop).GetValue($kv[1], $null) } catch {}; if ($null -eq $ora -or [string]$ora -ne '0') { $nOff = $false } }
if ($nOff) { Say 'Notifiche di Windows: spente (niente fumetti che coprono lo schermo condiviso).' }
else { Say 'ATTENZIONE  Notifiche: Windows non me le ha lasciate spegnere. Spegnile tu in Impostazioni > Sistema > Notifiche.' }
$hp = '8c5e7fda-e8bf-4a96-9a85-a6e23a8c635c'
# Piano energetico deciso dall'azienda (criterio ActivePowerScheme): non provo, e dico il motivo vero.
$polPlan = [string](Get-ItemProperty -LiteralPath 'HKLM:\SOFTWARE\Policies\Microsoft\Power\PowerSettings' -Name ActivePowerScheme -ErrorAction SilentlyContinue).ActivePowerScheme
# fin331-10: a batteria (BatteryStatus 1 = si sta scaricando) il piano al massimo non si mette
$aBatt = $false; try { $aBatt = @(Get-CimInstance Win32_Battery -ErrorAction Stop | Where-Object { $_.BatteryStatus -eq 1 }).Count -gt 0 } catch {}
if ($polPlan) { Say 'Alimentazione: la decide l''ufficio, resta com''è.' }
elseif ($aBatt) { Say 'Alimentazione: sei a batteria, la lascio com''è (il piano al massimo scarica il portatile e fa girare la ventola).' }
elseif ($s.plan -and @($hp, 'e9a42b02-d5df-448d-aa00-03f14749eb61') -contains ([string]$s.plan).ToLower()) { Say 'Alimentazione: già al massimo.' }  # G7-8: "Prestazioni ottimali/eccellenti" non si abbassa
elseif ($s.plan -and $s.plan -ne $hp) {
  # prima su disco (planTasso = il piano che mette Tasso), poi lo cambio: a fine riunione il piano di prima
  # torna solo se c'è ancora questo (se lo cambi tu durante la riunione, resta il tuo)
  $s.planTasso = $hp; $s | ConvertTo-Json | Set-Content -LiteralPath $f -Encoding UTF8
  & powercfg.exe /setactive $hp 2>$null | Out-Null
  $now = [regex]::Match((& powercfg.exe /getactivescheme | Out-String), '[0-9a-fA-F-]{36}').Value
  if ($now -eq $hp) { Say 'Alimentazione: al massimo (prestazioni elevate).' } else { $s.planTasso = ''; $s | ConvertTo-Json | Set-Content -LiteralPath $f -Encoding UTF8; Say 'Alimentazione: questo PC non ha il piano "Prestazioni elevate", resta com''è.' }
} elseif ($s.plan) { Say 'Alimentazione: già al massimo.' } # correzioni-3 (Ufficio-3 O2): Windows non ha detto il piano: non so com'è, non dico niente
$u = 'HKLM:\SOFTWARE\Microsoft\WindowsUpdate\UX\Settings'
# una pausa qualsiasi già messa (tutti gli aggiornamenti, solo le funzionalità o solo i mensili): non la tocco
$already = $false
foreach ($nm in 'PauseUpdatesExpiryTime','PauseFeatureUpdatesEndTime','PauseQualityUpdatesEndTime') {
  try { $ex = [string](Get-ItemProperty -LiteralPath $u -Name $nm -ErrorAction Stop).$nm; if ($ex -and ([DateTime]::Parse($ex).ToUniversalTime() -gt (Get-Date).ToUniversalTime())) { $already = $true } } catch {}
}
# PC gestito dall'azienda (WSUS, Windows Update for Business, Intune): la pausa non la metto (Windows
# potrebbe non rispettarla, e Tasso direbbe "in pausa" senza saperlo). Come Ottimizza tutto.
# Si guardano i valori veri dei criteri (la chiave da sola c'è anche su tanti PC di casa).
$wuGestito = $false
$wp = Get-ItemProperty -LiteralPath 'HKLM:\SOFTWARE\Policies\Microsoft\Windows\WindowsUpdate' -ErrorAction SilentlyContinue
$wa = Get-ItemProperty -LiteralPath 'HKLM:\SOFTWARE\Policies\Microsoft\Windows\WindowsUpdate\AU' -ErrorAction SilentlyContinue
$wm = Get-ItemProperty -LiteralPath 'HKLM:\SOFTWARE\Microsoft\PolicyManager\current\device\Update' -ErrorAction SilentlyContinue
if (($wa -and $wa.UseWUServer -eq 1) -or ($wp -and ($wp.SetDisablePauseUXAccess -eq 1 -or $null -ne $wp.DeferQualityUpdates -or $null -ne $wp.DeferFeatureUpdates -or $null -ne $wp.WUServer)) -or ($wm -and ($wm.SetDisablePauseUXAccess -eq 1 -or $null -ne $wm.DeferQualityUpdatesPeriodInDays -or $null -ne $wm.DeferFeatureUpdatesPeriodInDays))) { $wuGestito = $true }
if ($already) { Say 'Aggiornamenti di Windows: erano già in pausa, li lascio come sono.' }
elseif ($wuGestito) { Say 'Aggiornamenti di Windows: su questo PC li gestisce l''ufficio, non li metto in pausa.' }
else {
  $a = (Get-Date).ToUniversalTime(); $b = $a.AddDays(1)
  $sa = $a.ToString('yyyy-MM-ddTHH:mm:ssZ'); $sb = $b.ToString('yyyy-MM-ddTHH:mm:ssZ')
  # prima su disco, poi nel registro: se qualcosa si interrompe, a fine riunione la pausa si toglie
  $s.wu = $true; $s.wufine = $sb
  $s | ConvertTo-Json | Set-Content -LiteralPath $f -Encoding UTF8
  if (-not (Test-Path -LiteralPath $u)) { New-Item -Path $u -ErrorAction SilentlyContinue | Out-Null }
  foreach ($kv in @(@('PauseUpdatesStartTime', $sa), @('PauseUpdatesExpiryTime', $sb), @('PauseFeatureUpdatesStartTime', $sa), @('PauseFeatureUpdatesEndTime', $sb), @('PauseQualityUpdatesStartTime', $sa), @('PauseQualityUpdatesEndTime', $sb))) { Set-ItemProperty -LiteralPath $u -Name $kv[0] -Value $kv[1] -Type String }
  # rileggo: senza permessi da amministratore Set-ItemProperty fallisce senza dire niente (HKLM)
  $ora = ''; try { $ora = [string](Get-ItemProperty -LiteralPath $u -Name 'PauseUpdatesExpiryTime' -ErrorAction Stop).PauseUpdatesExpiryTime } catch {}
  if ($ora -ne $sb) {
    $s.wu = $false; $s.wufine = ''; $s | ConvertTo-Json | Set-Content -LiteralPath $f -Encoding UTF8
    Say 'Aggiornamenti di Windows: per metterli in pausa servono i permessi da amministratore, restano come sono.'
  } else { Say 'Aggiornamenti di Windows: in pausa (al massimo 1 giorno, poi ripartono da soli).' }
}
$od = Get-MyProcess OneDrive | Select-Object -First 1
if ($od -and $od.Path) {
  $s.od = $od.Path
  $s | ConvertTo-Json | Set-Content -LiteralPath $f -Encoding UTF8
  # OneDrive non parte da amministratore: il comando di chiusura lo lancio come utente normale.
  [void](Start-AsUser $od.Path '/shutdown')
  Get-MyProcess OneDrive | Stop-Process -ErrorAction SilentlyContinue
  Say 'OneDrive: in pausa (riparte da solo a fine riunione; i file restano tutti).'
} else { Say 'OneDrive: non era acceso.' }
$s | ConvertTo-Json | Set-Content -LiteralPath $f -Encoding UTF8
Say 'Modalità riunione ACCESA. Con Tasso aperto si spegne da sola 10 minuti dopo la fine della chiamata (quando nessun programma usa più il microfono), al massimo dopo 4 ore; se chiudi Tasso o riavvii il PC, la spegne Tasso alla prossima apertura se la chiamata è finita. Per spegnerla prima premi di nuovo il pulsante.'
`)},
	{ID: "of_new_camlog", Profilo: true, Name: "Chi ha usato webcam e microfono", Desc: "Ti fa vedere quali programmi hanno usato la webcam e il microfono negli ultimi 30 giorni (con l'ultima volta di ciascuno) e chi li sta usando adesso. Così scopri se qualcuno ti guarda o ascolta. Controlla e spiega.", Level: 0, Minutes: 0.1, Timeout: time.Minute, Script: ofs3(`
$lim = (Get-Date).AddDays(-30); $tot = 0
foreach ($w in @(@('webcam', 'Webcam'), @('microphone', 'Microfono'))) {
  $l = @(Get-CapUse $w[0] | Where-Object { $_.When -ge $lim } | Sort-Object When -Descending)
  if (-not $l.Count) { Say ($w[1] + ': nessun programma negli ultimi 30 giorni.'); continue }
  Say ($w[1] + ' (' + $l.Count + ' programmi):')
  foreach ($x in ($l | Select-Object -First 15)) { $tot++; Say ('  - ' + $x.Name + ': ' + (Fmt-When $x.When) + ($(if ($x.Now) { '  <- LA STA USANDO ADESSO' } else { '' }))) }
}
if ($tot) { Say 'Se vedi un programma che non conosci, puoi togliergli il permesso in Impostazioni > Privacy e sicurezza > Fotocamera (o Microfono), oppure usa "Controllo dei programmi sospetti" in Risolvi un problema.' }
`)},
	{ID: "of_new_lock", Profilo: true, Name: "Blocca il PC quando ti alzi", Desc: "Accende il blocco automatico: dopo 5 minuti senza toccare mouse e tastiera lo schermo si blocca e per rientrare serve il PIN o la password (se il tuo account ne ha uno). Premi di nuovo per rimettere com'era.", Level: 0, Minutes: 0.1, Timeout: time.Minute, Script: ofs3(`
if (-not ('TassoSpi' -as [type])) { Add-Type -TypeDefinition 'using System; using System.Runtime.InteropServices; public static class TassoSpi { [DllImport("user32.dll")] public static extern bool SystemParametersInfo(uint a, uint b, IntPtr c, uint d); }' }
$k = 'HKCU:\Control Panel\Desktop'
$f = Join-Path $OfState ('blocco-' + $OfSid + '.json')
function G([string]$nm) { try { return [string](Get-ItemProperty -LiteralPath $k -Name $nm -ErrorAction Stop).$nm } catch { return '' } }
function Apply([int]$to, [int]$act, [int]$sec) { [void][TassoSpi]::SystemParametersInfo(15, [uint32]$to, [IntPtr]::Zero, 3); [void][TassoSpi]::SystemParametersInfo(17, [uint32]$act, [IntPtr]::Zero, 3); [void][TassoSpi]::SystemParametersInfo(119, [uint32]$sec, [IntPtr]::Zero, 3) }
$pol = 'HKCU:\Software\Policies\Microsoft\Windows\Control Panel\Desktop'
# Se dopo Tasso hai cambiato lo screensaver da Windows, i valori non sono più quelli di Tasso:
# non rimetto quelli vecchi sopra la tua scelta, tolgo solo il ricordo e riaccendo il blocco.
if ((Test-Path -LiteralPath $f) -and -not ((G 'ScreenSaveActive') -eq '1' -and (G 'ScreenSaverIsSecure') -eq '1' -and (G 'ScreenSaveTimeOut') -eq '300')) {
  Remove-Item -LiteralPath $f -Force -ErrorAction SilentlyContinue
  Say 'Lo screensaver era stato cambiato da Windows dopo Tasso: tengo la tua scelta come punto di partenza.'
  # 3.3.3: e mi fermo qui. Prima riaccendevo il blocco: anche da "Togli Tasso dal PC" (officeSpegniTutto),
  # che restava acceso dopo aver tolto Tasso. Premendo di nuovo il pulsante si accende.
  return
}
if (Test-Path -LiteralPath $f) {
  $p = $null; try { $p = Get-Content -LiteralPath $f -Raw | ConvertFrom-Json } catch {}
  if (-not $p -or [string]$p.to -notmatch '^\d{0,6}$' -or [string]$p.act -notmatch '^[01]?$' -or [string]$p.sec -notmatch '^[01]?$' -or ([string]$p.exe -and [string]$p.exe -notmatch '\.scr$')) {
    Remove-Item -LiteralPath $f -Force -ErrorAction SilentlyContinue
    Say 'Non riesco a leggere com''era prima: non tocco lo screensaver. Controllalo in Impostazioni > Personalizzazione > Schermata di blocco > Screensaver.'
    return
  }
  Apply ([int]('0' + $p.to)) ([int]('0' + $p.act)) ([int]('0' + $p.sec))
  foreach ($kv in @(@('ScreenSaveTimeOut', $p.to), @('ScreenSaveActive', $p.act), @('ScreenSaverIsSecure', $p.sec), @('SCRNSAVE.EXE', $p.exe))) { if ([string]$kv[1] -eq '') { Remove-ItemProperty -LiteralPath $k -Name $kv[0] -ErrorAction SilentlyContinue } else { Set-ItemProperty -LiteralPath $k -Name $kv[0] -Value ([string]$kv[1]) } }
  Remove-Item -LiteralPath $f -Force
  Say 'Blocco automatico SPENTO: rimesso come prima.'
  return
}
if (Test-Path -LiteralPath $pol) { Say 'Su questo PC il blocco dello schermo lo decide l''ufficio (criteri di gruppo): Tasso non lo cambia. Puoi sempre bloccare al volo con Windows + L.'; return }
@{ to = (G 'ScreenSaveTimeOut'); act = (G 'ScreenSaveActive'); sec = (G 'ScreenSaverIsSecure'); exe = (G 'SCRNSAVE.EXE') } | ConvertTo-Json | Set-Content -LiteralPath $f -Encoding UTF8
# 3.3.3: se il file non si è scritto, premendo di nuovo non potrei rimettere com'era: non cambio niente
if (-not (Test-Path -LiteralPath $f)) { Say 'Non riesco a salvare com''era: non cambio niente.'; return }
$exe = G 'SCRNSAVE.EXE'
if (-not $exe -or -not (Test-Path -LiteralPath $exe)) { Set-ItemProperty -LiteralPath $k -Name 'SCRNSAVE.EXE' -Value (Join-Path $TassoSys32 'scrnsave.scr') }
Apply 300 1 1
Set-ItemProperty -LiteralPath $k -Name 'ScreenSaveTimeOut' -Value '300'; Set-ItemProperty -LiteralPath $k -Name 'ScreenSaveActive' -Value '1'; Set-ItemProperty -LiteralPath $k -Name 'ScreenSaverIsSecure' -Value '1'
# lo schermo nero è scrnsave.scr: se avevi già uno screensaver tuo, parte quello
if ([string](G 'SCRNSAVE.EXE') -match '(?i)(^|\\)scrnsave\.scr$') { Say 'Blocco automatico ACCESO: dopo 5 minuti senza toccare niente lo schermo diventa nero e per rientrare serve il PIN o la password (se il tuo account ne ha uno). Nessun documento si chiude.' }
else { Say 'Blocco automatico ACCESO: dopo 5 minuti senza toccare niente parte il tuo screensaver e per rientrare serve il PIN o la password (se il tuo account ne ha uno). Nessun documento si chiude.' }
Say 'Quando ti alzi puoi bloccare subito con Windows + L. Se il telefono è abbinato via Bluetooth, in Impostazioni > Account > Opzioni di accesso c''è anche "Blocco dinamico": il PC si blocca quando ti allontani col telefono.'
`)},
}

func init() {
	insertStepAfter("of_bitlocker", officeSteps3...)
}

// officeStati: dice alla finestra se Modalità riunione e Blocco automatico sono accesi
// (così il pulsante scrive Accendi o Spegni).
func officeStati() map[string]bool {
	ex := func(p string) bool { _, err := os.Stat(p); return err == nil }
	return map[string]bool{"of_new_meeting": ex(fileUfficio("riunione")), "of_new_lock": ex(fileUfficio("blocco")) && bloccoDiTassoAttivo()}
}

// bloccoDiTassoAttivo: il blocco automatico messo da Tasso c'è ancora davvero in Windows
// (screensaver acceso, con password, dopo 5 minuti). Se l'hai cambiato da Impostazioni, il
// pulsante non dice più "Spegni" solo perché il file di Tasso c'è.
func bloccoDiTassoAttivo() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Control Panel\Desktop`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	g := func(n string) string {
		v, _, e := k.GetStringValue(n)
		if e != nil {
			return ""
		}
		return strings.TrimSpace(v)
	}
	return g("ScreenSaveActive") == "1" && g("ScreenSaverIsSecure") == "1" && g("ScreenSaveTimeOut") == "300"
}

// officeDir: la cartella dei file della riunione e del blocco, la stessa che usano gli script
// ($TassoCartella\lavoro\ufficio): senza permessi è quella dell'utente (lavoro-utente).
func officeDir() string { return filepath.Join(cartellaTassoScript(), "lavoro", "ufficio") }

// fileUfficio: lo stato di riunione e blocco è di un utente (le sue notifiche, il suo schermo):
// con due account sul PC ognuno ha il suo file, e nessuno rimette i valori dell'altro.
func fileUfficio(nome string) string {
	sid := "utente"
	if u, err := windows.GetCurrentProcessToken().GetTokenUser(); err == nil {
		sid = u.User.Sid.String()
	}
	return filepath.Join(officeDir(), nome+"-"+sid+".json")
}

// spostaStatoVecchio: il file unico della 3.1.1 (riunione.json, blocco.json, uno per tutto il PC)
// diventa quello dell'utente di adesso, così una riunione accesa prima si spegne lo stesso.
// Solo dalla cartella protetta dell'Ufficio: mai da AppData, dove scrive qualsiasi programma.
func spostaStatoVecchio() {
	for _, n := range []string{"riunione", "blocco"} {
		nuovo := fileUfficio(n)
		if _, err := os.Stat(nuovo); err == nil {
			continue
		}
		vecchio := filepath.Join(officeDir(), n+".json")
		if b, err := os.ReadFile(vecchio); err == nil {
			if os.WriteFile(nuovo, b, 0o644) == nil {
				_ = os.Remove(vecchio)
			}
		}
	}
}

// officeGuardia: gira dentro Tasso per tutta la sua vita. Se la Modalità riunione è accesa la
// spegne da sola 10 minuti dopo che nessun programma usa più il microfono (dopo averlo usato),
// oppure dopo 4 ore. Fatta in Go e non con un PowerShell nascosto: gli antivirus d'ufficio
// bloccano volentieri i PowerShell nascosti da amministratore.
func officeGuardia() {
	defer guard("ufficio-guardia")
	// file della versione di prova (24/11): script in AppData che nessuno deve più eseguire
	// (dentro appDir senza seguire giunzioni: togliFileApp, file_sicuro.go)
	if appDir != "" {
		vecchia := filepath.Join(appDir, "ufficio")
		for _, n := range []string{"riunione-fine.ps1", "riunione-guardia.ps1"} {
			_ = togliFileApp(filepath.Join(vecchia, n))
		}
	}
	spostaStatoVecchio()
	f := fileUfficio("riunione")
	id, seen, quiet := "", false, 0
	rotto := 0
	for {
		b, err := os.ReadFile(f)
		if err != nil {
			rotto = 0
			id, seen, quiet = "", false, 0
			time.Sleep(30 * time.Second)
			continue
		}
		var st struct {
			ID string `json:"id"`
			At string `json:"at"`
		}
		if json.Unmarshal(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), &st) != nil {
			// 3.3.5: letto mentre si scrive (vuoto o a metà): non è una riunione nuova. Dopo un minuto è proprio
			// rovinato: senza saperlo spegnere, le notifiche resterebbero spente per sempre.
			if rotto++; rotto >= 12 {
				rotto = 0
				fineRiunione("file rovinato")
				if _, err := os.Stat(f); err != nil {
					trayAvviso("Modalità riunione", "La Modalità riunione si è spenta, ma il file con le impostazioni di prima era rovinato. Ho riacceso le notifiche: controlla tu OneDrive e il piano di alimentazione.", false)
				}
			}
			time.Sleep(5 * time.Second)
			continue
		}
		rotto = 0
		at, errAt := time.Parse(time.RFC3339Nano, st.At)
		if st.ID != id {
			// riunione nuova: ricomincio a contare. Se era già accesa da più di 5 minuti (Tasso
			// riaperto, PC riavviato) conto come se la chiamata ci fosse stata: se il microfono resta
			// libero per 10 minuti la spengo, invece di aspettare le 4 ore
			id, seen, quiet = st.ID, errAt == nil && time.Since(at) > 5*time.Minute, 0
		}
		if micInUso() {
			seen, quiet = true, 0
		} else if seen {
			quiet++
		}
		perche := ""
		if quiet >= 20 { // fin331-10: 10 minuti (20 giri da 30 s), così regge due riunioni una dopo l'altra
			perche = "fine chiamata"
		} else if errAt != nil || time.Since(at) > 4*time.Hour {
			perche = "4 ore"
		}
		if perche != "" {
			fineRiunione(perche)
			id, seen, quiet = "", false, 0
		}
		time.Sleep(30 * time.Second)
	}
}

// fineRiunione spegne la Modalità riunione e rimette tutto com'era.
func fineRiunione(perche string) {
	// correzioni-4 (U4-O3): non mentre lo script di una modalità usa (e riscrive) il file della riunione
	for !riunioneModo.RiunioneInizia() {
		time.Sleep(200 * time.Millisecond)
	}
	func() {
		defer riunioneModo.RiunioneFine() // correzioni-5: anche se runPS va in errore grave
		runPS(ofRiunioneFine+"\n[void](Fine-Riunione '"+perche+"')\n", time.Minute, nil)
	}()
	emit("onOfficeStati", officeStati())
}

// micInUso: un programma sta usando il microfono adesso (dato di Windows: Privacy > Microfono).
// Windows a volte lascia voci "mai finite" (programma chiuso di colpo o aggiornato mentre usava il
// microfono: due vecchi Discord di settembre sul PC di Sergio, 24/11). Conta solo una voce iniziata
// dopo l'ultima accensione del PC e, per i programmi normali, con il programma ancora aperto.
func micInUso() bool {
	base := `Software\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\microphone`
	// avvio del PC in FILETIME (100 ns dal 1601), come LastUsedTimeStart
	avvio := uint64(time.Now().Add(-time.Duration(windows.DurationSinceBoot())).UnixNano()/100) + 116444736000000000
	var aperti map[string]bool
	aperto := func(exe string) bool {
		if aperti == nil {
			aperti = map[string]bool{}
			if snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0); err == nil {
				var pe windows.ProcessEntry32
				pe.Size = uint32(unsafe.Sizeof(pe))
				for e := windows.Process32First(snap, &pe); e == nil; e = windows.Process32Next(snap, &pe) {
					if pp := processPath(pe.ProcessID); pp != "" {
						aperti[strings.ToLower(pp)] = true
					}
				}
				windows.CloseHandle(snap)
			}
		}
		return aperti[strings.ToLower(exe)]
	}
	inUso := func(path string) bool {
		normali := strings.HasSuffix(path, "NonPackaged")
		k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.READ)
		if err != nil {
			return false
		}
		defer k.Close()
		nomi, _ := k.ReadSubKeyNames(-1)
		for _, n := range nomi {
			if n == "NonPackaged" {
				continue
			}
			sk, err := registry.OpenKey(k, n, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			start, _, e1 := sk.GetIntegerValue("LastUsedTimeStart")
			stop, _, e2 := sk.GetIntegerValue("LastUsedTimeStop")
			sk.Close()
			if e1 != nil || e2 != nil || start == 0 || stop != 0 || start < avvio {
				continue
			}
			if normali && !aperto(strings.ReplaceAll(n, "#", `\`)) {
				continue
			}
			return true
		}
		return false
	}
	return inUso(base) || inUso(base+`\NonPackaged`)
}

// riunioneSpegniSeAccesa: se la Modalità riunione è accesa la spegne (Fine-Riunione rimette com'era prima
// della riunione). Come la guardia a fine chiamata, mai insieme al pulsante o allo script di una modalità.
// 3.3.3: la usano anche "Rimetti tutto com'era" e Torna indietro > Impostazioni di Windows (restore.go,
// undo.go), prima di rimettere la foto: se no a fine chiamata Fine-Riunione rimetteva le notifiche e il piano
// di una modalità di Tasso già tolta. Si può chiamare con modeMu preso (gli script di modalità prendono
// riunioneModo solo dentro modeMu, quindi qui si aspetta al massimo un pulsante della riunione).
// 3.3.3 (RIC1): dice com'è andata. accesa = c'era da spegnerla; spenta = il file della riunione non c'è più
// (rimessa com'era, o file rovinato messo da parte); nota = l'avviso dello script se non è tornato tutto
// (in italiano, è nel dizionario "ps": chi la mostra la traduce).
func riunioneSpegniSeAccesa(perche string) (accesa, spenta bool, nota string) {
	f := fileUfficio("riunione")
	if _, err := os.Stat(f); err != nil {
		return false, true, ""
	}
	// correzioni-5: come la guardia a fine chiamata, mai insieme al pulsante o allo script di una modalità
	for !riunioneModo.RiunioneInizia() {
		time.Sleep(200 * time.Millisecond)
	}
	defer riunioneModo.RiunioneFine()
	// 3.3.3: intanto la guardia a fine chiamata può averla già spenta
	if _, err := os.Stat(f); err != nil {
		return false, true, ""
	}
	// 3.3.3: come il pulsante, l'avviso se le notifiche non sono tornate o se il file era rovinato
	// $TassoNotifPausa: qui la modalità di Tasso si sta togliendo: le notifiche tornano davvero com'erano
	runPS(ofRiunioneFine+"\n$TassoNotifPausa = $false\n$fine = Fine-Riunione '"+perche+"'\n"+
		"if (3 -eq $fine) { Say 'ATTENZIONE  Modalità riunione spenta, ma Windows non mi ha lasciato togliere la pausa degli aggiornamenti: finisce da sola alla scadenza, oppure toglila tu in Impostazioni > Windows Update > Riprendi aggiornamenti. Controlla anche le notifiche in Impostazioni > Sistema > Notifiche.' } "+
		"elseif (2 -eq $fine) { Say 'ATTENZIONE  Modalità riunione spenta: OneDrive, aggiornamenti e alimentazione sono tornati come prima, ma Windows non mi ha lasciato rimettere le notifiche. Controllale tu in Impostazioni > Sistema > Notifiche.' } "+
		"elseif (-not $fine) { Say 'ATTENZIONE  Modalità riunione spenta, ma il file con le impostazioni di prima era rovinato: non ho potuto rimetterle. Controlla tu notifiche (Impostazioni > Sistema > Notifiche), OneDrive e il piano di alimentazione.' }\n",
		time.Minute, func(m string) {
			if nota == "" {
				nota = m
			}
		})
	emit("onOfficeStati", officeStati())
	_, err := os.Stat(f)
	return true, err != nil, nota
}

// officeSpegniTutto ("Togli Tasso dal PC"): spegne la Modalità riunione e il blocco automatico se
// li aveva accesi Tasso, rimettendo com'era.
func officeSpegniTutto() {
	spostaStatoVecchio() // riunione.json / blocco.json della 3.1.1: diventano quelli di questo utente
	riunioneSpegniSeAccesa("Tasso tolto dal PC")
	if _, err := os.Stat(fileUfficio("blocco")); err == nil {
		for _, st := range allSteps {
			if st.ID == "of_new_lock" { // il pulsante con blocco.json presente lo spegne e rimette com'era
				runPS(st.Script, st.Timeout, nil)
			}
		}
	}
}
