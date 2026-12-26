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

# Antivirus e firewall: il giudizio lo dà Tasso, uguale in tutta Tasso (sicurezza/, sicurezza_windows.go).
# Il Centro sicurezza di Windows è solo il primo indizio: con "poor" (succede per qualche minuto dopo
# l'accensione) Tasso guarda Defender, i profili del firewall e il servizio. Problema = punti tolti;
# incerto (Windows sta ancora partendo) o non letto = 0 punti.
function Sicurezza-Voce([string]$stato, [int]$pts, [string]$title, [string]$tip, [string]$action) {
  if (-not $stato -or -not $title) { Bad 0 'Sicurezza: non riesco a controllarla' 'Guarda in Sicurezza di Windows.' 'avopen'; return }
  if ($stato -eq 'ok') { Good $title }
  elseif ($stato -eq 'problema') { Bad $pts $title $tip $action }
  else { Bad 0 $title $tip $action }
}
Sicurezza-Voce $TassoSicAV $TassoSicAVPunti $TassoSicAVTitolo $TassoSicAVConsiglio $TassoSicAVAzione

# Aggiornamenti di Windows
# C2A-6: la cronologia vera di Windows Update (installazioni riuscite: Operation 1, ResultCode 2), senza
# le definizioni dell'antivirus (KB2267602, arrivano ogni giorno). LastInstallationSuccessDate spesso è
# vuota (la voce spariva) o la data "zero" del 1899 ("46.000 giorni"): solo come riserva, e mai prima del 2001.
try {
  $last = $null
  try {
    $se = (New-Object -ComObject Microsoft.Update.Session).CreateUpdateSearcher()
    $nh = [int]$se.GetTotalHistoryCount()
    if ($nh -gt 0) {
      foreach ($h in @($se.QueryHistory(0, [math]::Min($nh, 200)))) {
        if ([int]$h.Operation -ne 1 -or [int]$h.ResultCode -ne 2 -or [string]$h.Title -match 'KB2267602') { continue }
        $d = [datetime]$h.Date
        if ($d.Year -gt 2000 -and (-not $last -or $d -gt $last)) { $last = $d }
      }
    }
  } catch {}
  if (-not $last) {
    $r = (New-Object -ComObject Microsoft.Update.AutoUpdate).Results.LastInstallationSuccessDate
    if ($r -and ([datetime]$r).Year -gt 2000) { $last = [datetime]$r }
  }
  if ($last) {
    $days = [int]((Get-Date) - $last).TotalDays
    if ($days -gt 45) { Bad 10 ('Windows non si aggiorna da ' + $days + ' giorni') 'Gli aggiornamenti chiudono falle di sicurezza: premi Aggiorna adesso.' 'winupdate' }
    else { Good 'Windows aggiornato' }
  } else { Bad 0 'Aggiornamenti di Windows: non riesco a controllarli' 'Guarda in Impostazioni > Windows Update.' 'winupdate' }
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

# Firewall: stesso giudizio di tutta Tasso (vedi Antivirus sopra).
Sicurezza-Voce $TassoSicFW $TassoSicFWPunti $TassoSicFWTitolo $TassoSicFWConsiglio $TassoSicFWAzione

# Periferiche
try {
  $bd = @(Get-CimInstance Win32_PnPEntity -ErrorAction Stop | Where-Object { $_.ConfigManagerErrorCode -ne 0 -and $_.ConfigManagerErrorCode -ne 22 -and $_.ConfigManagerErrorCode -ne 45 -and -not ($_.ConfigManagerErrorCode -eq 24 -and $_.Present -eq $false) })
  # Singolare e plurale giusti; Controlla apre la guida delle periferiche (perif/guida.go).
  if ($bd.Count -eq 1) { Bad 6 '1 periferica con problemi' ([string]$bd[0].Name + '. ' + 'Premi Controlla: Tasso ti spiega come sistemarla.') 'devices' }
  elseif ($bd.Count -gt 1) { Bad 6 ($bd.Count.ToString() + ' periferiche con problemi') ('Ad esempio: ' + $bd[0].Name + '. ' + 'Premi Controlla: Tasso ti spiega come sistemarle.') 'devices' }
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
  $bad = @(Get-PhysicalDisk -ErrorAction Stop | Where-Object { [string]$_.HealthStatus -in @('Warning','Unhealthy','1','2') })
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
  # P66-GO: le schede virtuali (Tailscale, VPN, Hyper-V, WSL) dicono una velocità finta ("100 Gbps"):
  # niente velocità, e la pagina scrive "virtuale".
  $virt = ($kind -eq 'VPN') -or [bool]$a.Virtual -or (($a.Name + ' ' + $a.InterfaceDescription) -match '(?i)Tailscale|ZeroTier|Hamachi|VirtualBox|VMware|Hyper-V|Virtual Ethernet|vEthernet|WSL|Docker')
  $spd = [string]$a.LinkSpeed; if ($virt) { $spd = '' }
  [void]$list.Add([pscustomobject]@{ name = $a.Name; kind = $kind; speed = $spd; virtuale = $virt; down = [long]$st.ReceivedBytes; up = [long]$st.SentBytes })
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
# V1 (3.3.3): ogni misura ha un tempo massimo (runPS ferma tutto a 20 minuti e la pagina perdeva quello
# che era già misurato). $script:fine è il limite di tutto il controllo; -1 = cartella non misurata in tempo.
$script:fine = [DateTime]::UtcNow.AddMinutes(15)
function Get-Attesa {
  $ms = [int](($script:fine - [DateTime]::UtcNow).TotalMilliseconds)
  return [Math]::Min($ms, 8 * 60 * 1000) # al massimo 8 minuti per una cartella sola
}
function Measure-Dir([string]$p) {
  $pr = $null
  try {
    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = 'robocopy.exe'
    $psi.Arguments = '"' + $p.TrimEnd('\') + '" "' + (Join-Path $env:TEMP 'tasso_nul') + '" /L /E /XJ /XA:O /NFL /NDL /NJH /BYTES /R:0 /W:0 /NP'
    $psi.UseShellExecute = $false; $psi.CreateNoWindow = $true; $psi.RedirectStandardOutput = $true; $psi.RedirectStandardError = $true
    $pr = [System.Diagnostics.Process]::Start($psi)
    $err = $pr.StandardError.ReadToEndAsync()
    $outT = $pr.StandardOutput.ReadToEndAsync()
    $ms = Get-Attesa
    if ($ms -le 0 -or -not $pr.WaitForExit($ms)) { try { $pr.Kill() } catch {}; return [long]-1 }
    $out = $outT.Result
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
  $lim = [DateTime]::UtcNow.AddMilliseconds([Math]::Max(0, (Get-Attesa)))
  while ($pila.Count) {
    if ([DateTime]::UtcNow -gt $lim) { return [long]-1 }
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
  [void]$targets.Add(@{ path = $d.FullName; group = 'Disco ' + $env:SystemDrive; dl = $env:SystemDrive; cloud = [bool]($d.Attributes -band [IO.FileAttributes]::ReparsePoint) })
}
foreach ($d in @(Get-ChildItem -LiteralPath $env:USERPROFILE -Directory -Force -ErrorAction SilentlyContinue)) {
  if (Test-Collegamento $d) { continue }
  [void]$targets.Add(@{ path = $d.FullName; group = 'Cartella utente'; dl = (Split-Path -Qualifier $env:USERPROFILE); cloud = [bool]($d.Attributes -band [IO.FileAttributes]::ReparsePoint) })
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
  if (($t.altro -and ([DateTime]::UtcNow - $t0).TotalMinutes -gt 12) -or [DateTime]::UtcNow -gt $script:fine) { if ($saltati -notcontains $t.dl) { $saltati += $t.dl }; continue }
  Say ('Misuro ' + $i + ' di ' + $targets.Count + ': ' + (Split-Path $t.path -Leaf))
  if ($t.cloud) { $size = Measure-Cloud $t.path } else { $size = Measure-Dir $t.path }
  if ($size -lt 0) { if ($saltati -notcontains $t.dl) { $saltati += $t.dl }; continue }
  if ($size -gt 50MB) { [void]$roots.Add([pscustomobject]@{ path = $t.path; name = (Split-Path $t.path -Leaf); group = $t.group; size = $size }) }
}
# C2B-13: lo spazio degli altri account del PC (C:\Users senza il tuo profilo) e i file di Windows sciolti
# in C:\ (ibernazione e memoria virtuale, spesso 10-40 GB): prima mancavano e la somma non tornava.
$uDir = Split-Path $env:USERPROFILE -Parent
if ($uDir -and ([DateTime]::UtcNow - $t0).TotalMinutes -lt 12) {
  Say 'Misuro gli altri account del PC'
  $altriU = [long]0
  foreach ($u in @(Get-ChildItem -LiteralPath $uDir -Directory -Force -ErrorAction SilentlyContinue)) {
    if ($u.FullName -ieq $env:USERPROFILE -or (Test-Collegamento $u) -or $u.Name -in @('Default', 'Default User', 'All Users')) { continue }
    $m = [long](Measure-Dir $u.FullName)
    if ($m -lt 0) { if ($saltati -notcontains $env:SystemDrive) { $saltati += $env:SystemDrive }; break }
    $altriU += $m
  }
  if ($altriU -gt 50MB) { [void]$roots.Add([pscustomobject]@{ path = $uDir; name = 'Altri account'; group = 'Disco ' + $env:SystemDrive; size = $altriU }) }
}
$fw = [long]0
foreach ($n in @('hiberfil.sys', 'pagefile.sys', 'swapfile.sys')) {
  try { $fi = New-Object IO.FileInfo (Join-Path $sys $n); if ($fi.Exists) { $fw += [long]$fi.Length } } catch {}
}
if ($fw -gt 50MB) { [void]$roots.Add([pscustomobject]@{ path = $sys; name = 'File di Windows (ibernazione, memoria virtuale)'; group = 'Disco ' + $env:SystemDrive; size = $fw }) }
$d = Get-CimInstance Win32_LogicalDisk -Filter ("DeviceID='" + $env:SystemDrive + "'")
$sorted = @($roots | Sort-Object -Property size -Descending)
$dischi = @(Get-CimInstance Win32_LogicalDisk -Filter 'DriveType=3' -ErrorAction SilentlyContinue | ForEach-Object { [pscustomobject]@{ id = [string]$_.DeviceID; total = [long]$_.Size; free = [long]$_.FreeSpace } })
$o = [pscustomobject]@{ total = [long]$d.Size; free = [long]$d.FreeSpace; items = $sorted; disks = $dischi; sys = [string]$env:SystemDrive; saltati = @($saltati) }
[Console]::Out.WriteLine('JSON ' + (ConvertTo-Json -InputObject $o -Compress -Depth 4))
`
