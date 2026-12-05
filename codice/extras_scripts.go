package main

// Script PowerShell delle funzioni nuove della 2.1. Restituiscono una riga "JSON ...".

const healthScript = `
$items = New-Object System.Collections.ArrayList
$good = New-Object System.Collections.ArrayList
$score = 100
function Bad([int]$pts, [string]$title, [string]$tip, [string]$action) { $script:score -= $pts; [void]$items.Add([pscustomobject]@{ pts = $pts; title = $title; tip = $tip; action = $action }) }
function Good([string]$title) { [void]$good.Add($title) }

# Spazio libero sul disco di sistema
try {
  $d = Get-CimInstance Win32_LogicalDisk -Filter ("DeviceID='" + $env:SystemDrive + "'") -ErrorAction Stop
  $pct = [math]::Round(100 * $d.FreeSpace / $d.Size)
  $gb = $d.FreeSpace / 1GB
  # 3.1: su un disco grande una percentuale bassa può essere ancora tanto spazio (es. 150 GB su 2 TB).
  if ($pct -lt 10 -and $gb -lt 40) { Bad 25 ('Disco quasi pieno: libero solo il ' + $pct + '%') 'Fai la pulizia Media e guarda la Mappa del disco per trovare cosa occupa spazio.' 'diskmap' }
  elseif ($pct -lt 20 -and $gb -lt 60) { Bad 10 ('Spazio libero basso: ' + $pct + '%') 'Una pulizia Normale o Media libera spazio subito.' 'clean' }
  else { Good ('Spazio libero: ' + $pct + '%') }
} catch { Bad 0 'Spazio libero: non riesco a controllarlo' 'Riprova tra poco.' '' }

# Programmi all'avvio
try {
  $n = @(Get-TassoStartup | Where-Object { $_.enabled }).Count
  if ($n -gt 10) { Bad 15 ($n.ToString() + ' programmi partono all''accensione') 'Spegni quelli che non usi: il PC si accende molto prima.' 'startup' }
  elseif ($n -gt 6) { Bad 7 ($n.ToString() + ' programmi partono all''accensione') 'Togline qualcuno per un avvio più rapido.' 'startup' }
  else { Good ('Programmi all''avvio: ' + $n) }
} catch { Bad 0 'Programmi all''avvio: non riesco a controllarli' 'Riprova tra poco.' '' }

# File temporanei
# fin331-11: con la stessa regola della pulizia (Clear-Folder ... 24): solo i file con modifica E
# creazione più vecchie di 24 ore. Così "Una pulizia Normale li toglie" è vero (quelli di oggi restano).
function Get-OldTempSizeSalute([string]$p) {
  if (-not $p -or -not (Test-Path -LiteralPath $p)) { return [long]0 }
  $lim = (Get-Date).AddHours(-24); $n = [long]0
  foreach ($f in @(Get-ChildItem -LiteralPath $p -Recurse -Force -File -ErrorAction SilentlyContinue)) {
    if ($f.LastWriteTime -lt $lim -and $f.CreationTime -lt $lim) { $n += [long]$f.Length }
  }
  return $n
}
$t = [long](Get-OldTempSizeSalute $TassoTempUtente) + [long](Get-OldTempSizeSalute (Join-Path $TassoWin 'Temp'))
if ($TassoTempOriginale) { $t += [long](Get-OldTempSizeSalute $TassoTempOriginale) }  # i temporanei spostati altrove (es. D:\Temp)
if ($t -gt 2GB) { Bad 10 ('File temporanei: ' + (Fmt $t)) 'La pulizia Normale li toglie in un paio di minuti.' 'clean' }
elseif ($t -gt 500MB) { Bad 5 ('File temporanei: ' + (Fmt $t)) 'Una pulizia Normale li toglie.' 'clean' }
else { Good 'File temporanei: pochi' }

# Cestino
# Conto solo quello buttato da più di 7 giorni: è quello che toglie il pulsante (come la pulizia).
try {
  $lim = (Get-Date).AddDays(-7); $s = [long]0
  foreach ($it in @((New-Object -ComObject Shell.Application).Namespace(0xA).Items())) {
    $d = $null; try { $d = [datetime]$it.ExtendedProperty('System.Recycle.DateDeleted') } catch {}
    if ($d -and $d -le $lim) { $s += Get-BinItemSize $it }
  }
  if ($s -gt 1GB) { Bad 5 ('Cestino pieno: ' + (Fmt $s) + ' buttati più di 7 giorni fa') 'Se non ti servono più, toglili.' 'recycle' }
} catch { Bad 0 'Cestino: non riesco a controllarlo' 'Riprova tra poco.' '' }

# Antivirus: lo stato lo legge Tasso da Centro sicurezza di Windows ($TassoAV, salute_wsc.go), senza
# elencare i prodotti antivirus installati. Solo se Windows non risponde guardo Defender.
if ($TassoAV -eq 'ok') { Good 'Antivirus attivo e aggiornato' }
elseif ($TassoAV -eq 'off') { Bad 20 'Nessun antivirus attivo' 'Riaccendi Microsoft Defender da Sicurezza di Windows, oppure controlla che il tuo antivirus funzioni.' 'defender' }
else {
  # 'poor' (spento o non aggiornato) o '' (Windows non ha risposto): il dettaglio lo so dare solo se
  # l'antivirus è Defender (AMRunningMode Normal); con un altro antivirus non tiro a indovinare.
  $mp = $null; try { $mp = Get-MpComputerStatus -ErrorAction Stop } catch {}
  if ($mp -and [string]$mp.AMRunningMode -eq 'Normal') {
    if (-not $mp.RealTimeProtectionEnabled) { Bad 20 'Antivirus in tempo reale spento' 'Riaccendilo da Sicurezza di Windows, oppure controlla che il tuo antivirus funzioni.' 'defender' }
    elseif ($mp.AntivirusSignatureAge -gt 7) { Bad 8 ('Antivirus non aggiornato da ' + $mp.AntivirusSignatureAge + ' giorni') 'Fai gli aggiornamenti di Windows.' 'winupdate' }
    elseif ($TassoAV -eq 'poor') { Bad 20 'Antivirus spento o non aggiornato' 'Apri Sicurezza di Windows > Protezione da virus e minacce e segui quello che dice.' 'defender' }
    else { Good 'Antivirus attivo e aggiornato' }
  }
  elseif ($TassoAV -eq 'poor') { Bad 20 'Antivirus spento o non aggiornato' 'Apri Sicurezza di Windows > Protezione da virus e minacce e segui quello che dice.' 'defender' }
  else { Bad 0 'Antivirus: non riesco a controllarlo' 'Guarda in Sicurezza di Windows > Protezione da virus e minacce.' 'defender' }
}

# Aggiornamenti di Windows
try {
  $last = (New-Object -ComObject Microsoft.Update.AutoUpdate).Results.LastInstallationSuccessDate
  if ($last) {
    $days = [int]((Get-Date) - [datetime]$last).TotalDays
    if ($days -gt 45) { Bad 10 ('Windows non si aggiorna da ' + $days + ' giorni') 'Gli aggiornamenti chiudono falle di sicurezza: premi Aggiorna.' 'winupdate' }
    else { Good 'Windows aggiornato' }
  }
} catch { Bad 0 'Aggiornamenti di Windows: non riesco a controllarli' 'Guarda in Impostazioni > Windows Update.' 'winupdate' }

# Riavvio in sospeso
if ((Test-Path 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Component Based Servicing\RebootPending') -or (Test-Path 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\WindowsUpdate\Auto Update\RebootRequired')) {
  Bad 5 'Un riavvio è in sospeso' 'Riavvia il PC per finire gli aggiornamenti.' 'reboot'
} else { Good 'Nessun riavvio in sospeso' }

# Acceso da troppi giorni
try {
  $up = (Get-Date) - (Get-CimInstance Win32_OperatingSystem -ErrorAction Stop).LastBootUpTime
  if ($up.TotalDays -gt 7) { Bad 5 ('Acceso senza riavvio da ' + [int]$up.TotalDays + ' giorni') 'Un riavvio ogni tanto libera la memoria e applica gli aggiornamenti.' 'reboot' }
  else { Good 'Riavviato di recente' }
} catch { Bad 0 'Ultimo riavvio: non riesco a controllarlo' 'Riprova tra poco.' '' }

# Firewall: anche questo da Centro sicurezza di Windows ($TassoFW), che conta anche i firewall non Microsoft.
if ($TassoFW -eq 'ok') { Good 'Firewall acceso' }
elseif ($TassoFW -eq 'poor' -or $TassoFW -eq 'off') { Bad 10 'Firewall spento' 'Riaccendilo da Sicurezza di Windows > Firewall e protezione rete.' 'security' }
else {
  try {
    $off = @(Get-NetFirewallProfile -ErrorAction Stop | Where-Object { -not $_.Enabled })
    # Acceso nelle impostazioni ma con il servizio Windows Firewall fermo non protegge niente.
    $svc = $null; try { $svc = Get-Service -Name mpssvc -ErrorAction Stop } catch {}
    if ($svc -and [string]$svc.Status -ne 'Running') { Bad 10 'Firewall spento (il servizio Windows Firewall è fermo)' 'Riaccendilo da Sicurezza di Windows > Firewall e protezione rete.' 'security' }
    elseif ($off.Count -gt 0) { Bad 10 ('Firewall spento (' + (($off | ForEach-Object { $_.Name }) -join ', ') + ')') 'Riaccendilo da Sicurezza di Windows > Firewall e protezione rete.' 'security' }
    else { Good 'Firewall acceso' }
  } catch { Bad 0 'Firewall: non riesco a controllarlo' 'Guarda in Sicurezza di Windows > Firewall e protezione rete.' 'security' }
}

# Periferiche
try {
  $bd = @(Get-CimInstance Win32_PnPEntity -ErrorAction Stop | Where-Object { $_.ConfigManagerErrorCode -ne 0 -and $_.ConfigManagerErrorCode -ne 22 -and $_.ConfigManagerErrorCode -ne 45 -and -not ($_.ConfigManagerErrorCode -eq 24 -and $_.Present -eq $false) })
  if ($bd.Count -gt 0) { Bad 6 ($bd.Count.ToString() + ' periferiche con problemi') ('Ad esempio: ' + $bd[0].Name + '. Il controllo periferiche ti dice quali.') 'devices' }
  else { Good 'Periferiche funzionanti' }
} catch { Bad 0 'Periferiche: non riesco a controllarle' 'Il controllo periferiche ti dice di più.' 'devices' }

# Memoria
try {
  $os = Get-CimInstance Win32_OperatingSystem -ErrorAction Stop
  $used = 100 - [math]::Round(100 * $os.FreePhysicalMemory / $os.TotalVisibleMemorySize)
  if ($used -gt 85) { Bad 5 ('Memoria quasi piena: ' + $used + '%') 'Chiudi i programmi che non usi, o usa il Boost prima di giocare.' 'turbo' }
  else { Good ('Memoria usata: ' + $used + '%') }
} catch { Bad 0 'Memoria: non riesco a controllarla' 'Riprova tra poco.' '' }

# Salute dei dischi
try {
  $bad = @(Get-PhysicalDisk -ErrorAction Stop | Where-Object { [string]$_.HealthStatus -in @('Warning','Unhealthy') })
  if ($bad.Count -gt 0) { Bad 25 'Un disco ha problemi di salute' 'Fai subito un backup di foto e documenti.' 'disks' }
  else { Good 'Dischi in salute' }
} catch { Bad 0 'Salute dei dischi: non riesco a controllarla' 'Riprova tra poco.' '' }

if ($score -lt 0) { $score = 0 }
$sorted = @($items | Sort-Object -Property pts -Descending)
$o = [pscustomobject]@{ score = $score; issues = $sorted; good = @($good) }
[Console]::Out.WriteLine('JSON ' + (ConvertTo-Json -InputObject $o -Compress -Depth 4))
`

const netUsageScript = `
$up = (Get-Date) - (Get-CimInstance Win32_OperatingSystem).LastBootUpTime
$list = New-Object System.Collections.ArrayList
foreach ($a in @(Get-NetAdapter -ErrorAction SilentlyContinue | Where-Object { $_.Status -eq 'Up' })) {
  $st = Get-NetAdapterStatistics -Name $a.Name -ErrorAction SilentlyContinue
  if (-not $st) { continue }
  # Niente schede virtuali (VirtualBox, VMware, Hyper-V, VPN) senza traffico.
  if ($st.ReceivedBytes -eq 0 -and $st.SentBytes -eq 0) { continue }
  if ($a.InterfaceDescription -match 'VirtualBox|VMware|Hyper-V|Virtual Ethernet' -and $st.ReceivedBytes -lt 1MB) { continue }
  # Schede virtuali (WSL, Docker, "Default Switch" di Hyper-V) senza uscita verso internet: non sono
  # un "Cavo". Resta quella del commutatore esterno, che ha il gateway.
  if ($a.InterfaceDescription -match 'VirtualBox|VMware|Hyper-V|Virtual Ethernet') { $gw = $null; try { $gw = (Get-NetIPConfiguration -InterfaceIndex $a.ifIndex -ErrorAction Stop).IPv4DefaultGateway } catch {}; if (-not $gw) { continue } }
  $kind = 'Cavo'
  if ($a.PhysicalMediaType -match '802\.11|Wireless' -or $a.InterfaceDescription -match 'Wi-?Fi|Wireless') { $kind = 'Wi-Fi' }
  elseif (($a.Name + ' ' + $a.InterfaceDescription) -match 'VPN|WireGuard|Wintun|TAP-|OpenVPN|Tunnel|TUN\b') { $kind = 'VPN' }
  [void]$list.Add([pscustomobject]@{ name = $a.Name; kind = $kind; speed = [string]$a.LinkSpeed; down = [long]$st.ReceivedBytes; up = [long]$st.SentBytes })
}
$ssid = ''; $band = ''; $signal = $null; $locOff = $false
try {
  $iw = netsh wlan show interfaces
  # Windows 11 24H2: senza "Posizione" accesa netsh non dà più i dati del Wi-Fi. La parola cambia
  # con la lingua di Windows (it/en/es/fr/de); senza parole vale anche il Wi-Fi collegato senza
  # nessuna riga SSID (vedi sotto).
  if (($iw -join ' ') -match '(?i)location|posizione|standort|localisation|emplacement|ubicaci') { $locOff = $true }
  $l = $iw | Select-String -Pattern '^\s*SSID\s*:\s*(.+)$' | Select-Object -First 1; if ($l) { $ssid = $l.Matches[0].Groups[1].Value.Trim() }
  # banda: la riga che ha come valore solo "2,4 GHz", "5 GHz" o "6 GHz" (uguale in ogni lingua)
  $b = $iw | Select-String -Pattern '^\s*[^:]+?\s*:\s*(\d+(?:[.,]\d+)?\s*GHz)\s*$' | Select-Object -First 1; if ($b) { $band = $b.Matches[0].Groups[1].Value.Trim() }
  if (-not $band) { $b = $iw | Select-String -Pattern '^\s*(Band|Banda|Bande)\s*:\s*(.+)$' | Select-Object -First 1; if ($b) { $band = $b.Matches[0].Groups[2].Value.Trim() } }
  if (-not $band) { $r = $iw | Select-String -Pattern '^\s*(Radio type|Tipo radio|Tipo de radio|Type de radio|Funktyp)\s*:\s*(.+)$' | Select-Object -First 1; if ($r) { $band = $r.Matches[0].Groups[2].Value.Trim() } }
  if (-not $band -or $band -match '802') { $c = $iw | Select-String -Pattern '^\s*(Channel|Canale|Kanal|Canal)\s*:\s*(\d+)' | Select-Object -First 1; if ($c) { $band = $(if ([int]$c.Matches[0].Groups[2].Value -le 14) { '2.4 GHz' } else { '5 GHz' }) } }
  # segnale: la riga che ha come valore solo un numero e "%" (in ogni lingua), mai SSID/BSSID (il nome della rete)
  foreach ($ln in @($iw)) { if ([string]$ln -match '^\s*([^:]+?)\s*:\s*(\d+)\s*%\s*$' -and $Matches[1] -notmatch 'SSID') { $signal = [int]$Matches[2]; break } }
} catch {}
if ($ssid) { $locOff = $false }
elseif (@($list | Where-Object { $_.kind -eq 'Wi-Fi' }).Count -gt 0) { $locOff = $true } # Wi-Fi collegato ma netsh non dà il nome: dati nascosti
# Reti a 5 GHz visibili adesso (solo i nomi, per consigliare quella più veloce).
$five = @()
try {
  $cur = ''
  foreach ($ln in @(netsh wlan show networks mode=bssid 2>$null)) {
    if ($ln -match '^SSID\s+\d+\s*:\s*(.*)$') { $cur = $Matches[1].Trim() }
    elseif ($ln -match '^\s*[^:]+?\s*:\s*[56]\s*GHz\s*$') { if ($cur -and $five -notcontains $cur) { $five += $cur } } # "5 GHz"/"6 GHz": uguale in ogni lingua
    elseif ($ln -match '^\s*(Channel|Canale|Kanal|Canal)\s*:\s*(\d+)') { if ([int]$Matches[2] -ge 32 -and $cur -and $five -notcontains $cur) { $five += $cur } }
  }
} catch {}
# Una presa di rete libera: con il cavo si va quasi sempre più veloce e stabili.
$cable = [bool](@(Get-NetAdapter -Physical -ErrorAction SilentlyContinue | Where-Object { $_.Status -ne 'Up' -and $_.Status -ne 'Disabled' -and $_.PhysicalMediaType -match '802\.3' }).Count)
$o = [pscustomobject]@{ hours = [math]::Round($up.TotalHours, 1); adapters = @($list); ssid = $ssid; band = $band; signal = $signal; five = @($five); cable = $cable; locOff = $locOff }
[Console]::Out.WriteLine('JSON ' + (ConvertTo-Json -InputObject $o -Compress -Depth 4))
`

// Le reti Wi-Fi salvate con la loro password: si esportano in una cartella temporanea
// (formato XML, uguale in tutte le lingue di Windows), si leggono e si cancellano subito.
// 3.1: la cartella sta in Programmi\Tasso\lavoro ($A.base), dove i programmi normali non possono
// preparare trappole, e nasce già con permessi solo per SYSTEM e amministratori (lavoro eredita la
// lettura per tutti da Programmi); si cancella con Remove-Safe (non segue i collegamenti).

// Mappa del disco: dimensione delle cartelle principali con robocopy in modalità "solo elenco"
// (veloce, non copia niente, salta le cartelle protette). /XA:O salta i file "solo online" di
// OneDrive e degli altri servizi cloud: sono sul server, non occupano il disco. Oltre al disco di
// sistema misura le cartelle principali degli altri dischi interni (D:, E:...), finché c'è tempo.
const diskMapScript = `
function Measure-Dir([string]$p) {
  try {
    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = 'robocopy.exe'
    $psi.Arguments = '"' + $p.TrimEnd('\') + '" "' + (Join-Path $env:TEMP 'tasso_nul') + '" /L /E /XJ /XA:O /NFL /NDL /NJH /BYTES /R:0 /W:0 /NP'
    $psi.UseShellExecute = $false; $psi.CreateNoWindow = $true; $psi.RedirectStandardOutput = $true; $psi.RedirectStandardError = $true
    $pr = [System.Diagnostics.Process]::Start($psi)
    $err = $pr.StandardError.ReadToEndAsync()
    $out = $pr.StandardOutput.ReadToEnd(); $pr.WaitForExit()
    foreach ($line in ($out -split "\r?\n")) {
      $parts = @($line.Trim() -split '\s+')
      if ($parts.Count -ge 7 -and $line -match ':\s+\d+\s+\d+') {
        if ($line -match '^\s*(Bytes|Byte)\s*:') { return [long]$parts[2] }
      }
    }
    # Riga dei byte in altre lingue: è la terza riga di riepilogo con numeri.
    $nums = @($out -split "\r?\n" | Where-Object { $_ -match ':\s+\d+\s+\d+\s+\d+' })
    if ($nums.Count -ge 3) { return [long](@($nums[2].Split(':')[1].Trim() -split '\s+')[0]) }
  } catch {}
  return [long]0
}
function Test-Collegamento($d) {
  # Solo i collegamenti veri (giunzioni e collegamenti simbolici) si saltano: portano altrove e si
  # conterebbero due volte. Le cartelle di OneDrive ("File su richiesta") hanno anche loro il segno
  # ReparsePoint, ma sono cartelle vere: prima la Mappa non contava mai OneDrive.
  return ([string]$d.LinkType -in @('Junction', 'SymbolicLink'))
}
function Measure-Cloud([string]$p) {
  # Cartelle di OneDrive: robocopy /XJ le salterebbe. Conto solo i file scaricati davvero sul PC
  # (niente OFFLINE / RECALL_ON_OPEN / RECALL_ON_DATA_ACCESS = 0x441000, cioè "solo online"),
  # senza entrare nei collegamenti veri.
  $tot = [long]0
  $pila = New-Object System.Collections.Stack
  $pila.Push($p)
  while ($pila.Count) {
    $c = [string]$pila.Pop()
    foreach ($it in @(Get-ChildItem -LiteralPath $c -Force -ErrorAction SilentlyContinue)) {
      if ($it.PSIsContainer) { if (-not (Test-Collegamento $it)) { $pila.Push($it.FullName) }; continue }
      if (-not ([int64]$it.Attributes -band 0x441000)) { $tot += [long]$it.Length }
    }
  }
  return $tot
}
$roots = New-Object System.Collections.ArrayList
$sys = $env:SystemDrive + '\'
$skip = @('$Recycle.Bin', 'System Volume Information', 'Recovery', 'Config.Msi', 'Documents and Settings')
$targets = New-Object System.Collections.ArrayList
foreach ($d in @(Get-ChildItem -LiteralPath $sys -Directory -Force -ErrorAction SilentlyContinue)) {
  if ($skip -contains $d.Name -or (Test-Collegamento $d)) { continue }
  if ($d.FullName -ieq (Split-Path $env:USERPROFILE -Parent)) { continue }
  [void]$targets.Add(@{ path = $d.FullName; group = 'Disco ' + $env:SystemDrive; cloud = [bool]($d.Attributes -band [IO.FileAttributes]::ReparsePoint) })
}
foreach ($d in @(Get-ChildItem -LiteralPath $env:USERPROFILE -Directory -Force -ErrorAction SilentlyContinue)) {
  if (Test-Collegamento $d) { continue }
  [void]$targets.Add(@{ path = $d.FullName; group = 'Cartella utente'; cloud = [bool]($d.Attributes -band [IO.FileAttributes]::ReparsePoint) })
}
$altri = @()
try { $altri = @(Get-CimInstance Win32_LogicalDisk -Filter 'DriveType=3' -ErrorAction Stop | Where-Object { $_.DeviceID -and $_.DeviceID -ne $env:SystemDrive } | ForEach-Object { [string]$_.DeviceID }) } catch {}
foreach ($dl in $altri) {
  foreach ($d in @(Get-ChildItem -LiteralPath ($dl + '\') -Directory -Force -ErrorAction SilentlyContinue)) {
    if ($skip -contains $d.Name -or (Test-Collegamento $d)) { continue }
    [void]$targets.Add(@{ path = $d.FullName; group = 'Disco ' + $dl; altro = $true; dl = $dl; cloud = [bool]($d.Attributes -band [IO.FileAttributes]::ReparsePoint) })
  }
}
$t0 = [DateTime]::UtcNow
$i = 0
$saltati = @() # dischi con cartelle non misurate per il limite di tempo: la pagina lo dice
foreach ($t in $targets) {
  $i++
  # gli altri dischi solo se c'è ancora tempo (il disco di sistema viene sempre per primo).
  # Il segno "altro" non è un testo: i testi tra apici li traduce trPS e un confronto con 'Disco *' in inglese non scatterebbe mai.
  if ($t.altro -and ([DateTime]::UtcNow - $t0).TotalMinutes -gt 12) { if ($saltati -notcontains $t.dl) { $saltati += $t.dl }; continue }
  Say ('Misuro ' + $i + ' di ' + $targets.Count + ': ' + (Split-Path $t.path -Leaf))
  if ($t.cloud) { $size = Measure-Cloud $t.path } else { $size = Measure-Dir $t.path }
  if ($size -gt 50MB) { [void]$roots.Add([pscustomobject]@{ path = $t.path; name = (Split-Path $t.path -Leaf); group = $t.group; size = $size }) }
}
$d = Get-CimInstance Win32_LogicalDisk -Filter ("DeviceID='" + $env:SystemDrive + "'")
$sorted = @($roots | Sort-Object -Property size -Descending)
$dischi = @(Get-CimInstance Win32_LogicalDisk -Filter 'DriveType=3' -ErrorAction SilentlyContinue | ForEach-Object { [pscustomobject]@{ id = [string]$_.DeviceID; total = [long]$_.Size; free = [long]$_.FreeSpace } })
$o = [pscustomobject]@{ total = [long]$d.Size; free = [long]$d.FreeSpace; items = $sorted; disks = $dischi; sys = [string]$env:SystemDrive; saltati = @($saltati) }
[Console]::Out.WriteLine('JSON ' + (ConvertTo-Json -InputObject $o -Compress -Depth 4))
`
