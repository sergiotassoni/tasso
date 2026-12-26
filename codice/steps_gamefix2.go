package main

// Altri problemi da giocatore risolvibili con un pulsante: ping, launcher, schermo, FPS,
// Xbox/Game Pass, anti-cheat e Discord.

import "time"

var gameFixSteps2 = []Step{
	{ID: "fix_game_ping", Name: "Ping alto o lag nei giochi online", Desc: "Svuota la memoria degli indirizzi internet, rimette la rete di Windows come deve essere e ferma la condivisione nascosta degli aggiornamenti.", Level: 0, Minutes: 0.4, Timeout: 5 * time.Minute, Script: undoCmdPS + `
Say 'Svuoto la memoria degli indirizzi internet (DNS)...'
ipconfig /flushdns | Out-Null
# Regolazione automatica della rete e Ottimizzazione recapito: prima di cambiarle salvo com'erano in un
# file (doppio clic e tornano così). Se non riesco a leggerle o a salvarle, non le cambio.
$at = ''; try { $at = [string](Get-NetTCPSetting -SettingName Internet -ErrorAction Stop).AutoTuningLevelLocal } catch {}
$atNet = @{ 'Disabled' = 'disabled'; 'HighlyRestricted' = 'highlyrestricted'; 'Restricted' = 'restricted'; 'Experimental' = 'experimental' }[$at]
# Ottimizzazione recapito: Windows può mandare pezzi di aggiornamenti ad altri PC su internet usando la tua connessione.
# La scelta fatta nelle Impostazioni sta qui (Windows 10 1709 e dopo); quella vecchia in Config.
$doSet = 'Registry::HKEY_USERS\S-1-5-20\Software\Microsoft\Windows\CurrentVersion\DeliveryOptimization\Settings'
$doOld = 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\DeliveryOptimization\Config'
$doFix = @()
foreach ($kv in @(@($doSet, 'DownloadMode', 'HKU\S-1-5-20\Software\Microsoft\Windows\CurrentVersion\DeliveryOptimization\Settings'), @($doOld, 'DODownloadMode', 'HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\DeliveryOptimization\Config'))) {
  $m = $null; try { $m = (Get-ItemProperty -LiteralPath $kv[0] -Name $kv[1] -ErrorAction Stop).($kv[1]) } catch {}
  if ($m -eq 3) { $doFix += ,$kv }
}
$cmds = @()
if ($atNet) { $cmds += ('netsh.exe int tcp set global autotuninglevel=' + $atNet) }
foreach ($kv in $doFix) { $cmds += ('reg.exe add "' + $kv[2] + '" /v ' + $kv[1] + ' /t REG_DWORD /d 3 /f') }
$u = ''
if ($cmds.Count) {
  $u = New-UndoCmd $cmds 'rete-giochi' 'Impostazioni di rete rimesse come prima.'
  if (-not $u) { Say 'Non sono riuscito a salvare com''erano le impostazioni di rete, quindi non le cambio.'; $atNet = $null; $doFix = @() }
}
if ($atNet) {
  Say 'Rimetto la regolazione automatica della rete come la vuole Windows...'
  netsh int tcp set global autotuninglevel=normal | Out-Null
}
$done = $false
foreach ($kv in $doFix) { try { Set-ItemProperty -LiteralPath $kv[0] -Name $kv[1] -Value 1 -Type DWord -ErrorAction Stop; $done = $true } catch {} }
if ($done) { Say 'Windows mandava pezzi di aggiornamenti ad altri PC su internet: ora li condivide solo dentro casa tua.' }
Say-UndoCmd $u
$bits = @(Get-BitsTransfer -AllUsers -ErrorAction SilentlyContinue | Where-Object { [string]$_.JobState -match 'Transferring|Queued' })
if ($bits.Count) { Say ('Ci sono ' + $bits.Count + ' download di Windows in corso: rallentano il gioco online. Lasciali finire o mettili in pausa da Windows Update.') }
$up = @(Get-NetAdapter -ErrorAction SilentlyContinue | Where-Object { $_.Status -eq 'Up' })
$wifi = @($up | Where-Object { $_.PhysicalMediaType -match '802\.11|Wireless' -or $_.InterfaceDescription -match 'Wi-?Fi|Wireless' }).Count -gt 0
$wired = @($up | Where-Object { $_.PhysicalMediaType -match '802\.3' }).Count -gt 0
if ($wifi -and -not $wired) { Say 'Sei collegato in Wi-Fi: per giocare online il cavo di rete è molto meglio (ping più basso e senza salti). Se non puoi, avvicinati al router e usa la rete da 5 GHz.' }
Say 'Fatto. Per vedere quale server di gioco ti risponde più veloce usa Internet > Ping ai server dei giochi. Se il ping resta alto anche con il cavo, spegni il modem, aspetta 30 secondi e riaccendilo.'
`},
	{ID: "fix_game_launcher", Name: "Steam, Epic o altri launcher non si aprono", Desc: "Chiude i launcher bloccati (Steam, Epic, EA, Battle.net, Riot, Ubisoft, GOG) e svuota le loro pagine salvate, la causa più comune delle schermate bianche o nere. Giochi, account e salvataggi non vengono toccati.", Level: 0, Minutes: 0.4, Timeout: 5 * time.Minute, Script: `
# 3.3.3: chiudere Steam o Epic con il gioco aperto chiude (o blocca) anche il gioco: prima lo chiudi tu.
if ($TassoGiocoAperto) { Say 'C''è un gioco aperto: chiudi prima il gioco, poi rifai questo passaggio (chiudendo il launcher si chiuderebbe anche lui).'; [Console]::Out.WriteLine('SKIPPED'); return }
$names = 'steam','steamwebhelper','EpicGamesLauncher','EpicWebHelper','EADesktop','EABackgroundService','Battle.net','RiotClientServices','RiotClientUx','UbisoftConnect','upc','GalaxyClient'
$open = @(Get-MyProcess $names)
if ($open.Count) { Say 'Chiudo i launcher aperti o bloccati...'; $open | Stop-Process -Force -ErrorAction SilentlyContinue; Start-Sleep -Seconds 2 }
$steam = ''; try { $steam = [string](Get-ItemProperty -LiteralPath 'HKCU:\Software\Valve\Steam' -Name SteamPath -ErrorAction Stop).SteamPath } catch {}
$dirs = @()
if ($steam) { $steam = $steam -replace '/', '\'; $dirs += (Join-Path $steam 'appcache\httpcache') }
# giro 3 (G3-01): il browser interno di Steam si svuota TUTTO (come nella 3.3.1: è la cura di "Steam
# bianco"), con Clear-FolderIntera: Tasso.exe lo fa solo per queste cartelle precise.
$intere = @((Join-Path $env:LOCALAPPDATA 'Steam\htmlcache'))
if ($TassoSteam) { $intere += (Join-Path $TassoSteam 'config\htmlcache'); $intere += (Join-Path $TassoSteam 'htmlcache') }
$dirs += @(Get-ChildItem -LiteralPath (Join-Path $env:LOCALAPPDATA 'EpicGamesLauncher\Saved') -Directory -Filter 'webcache*' -ErrorAction SilentlyContinue | ForEach-Object { $_.FullName })
$dirs += (Join-Path $env:LOCALAPPDATA 'Electronic Arts\EA Desktop\CEF\BrowserCache')
$dirs += (Join-Path $env:LOCALAPPDATA 'Battle.net\BrowserCaches')
$dirs += (Join-Path $env:LOCALAPPDATA 'Riot Games\Riot Client\Cache')
$f = [long]0; $trovate = 0
Reset-Rimasti
foreach ($d in $dirs) { if ($d -and (Test-Path -LiteralPath $d)) { $trovate++; $f += Clear-Folder $d } }
foreach ($d in ($intere | Select-Object -Unique)) { if ($d -and (Test-Path -LiteralPath $d)) { $trovate++; $f += Clear-FolderIntera $d } }
Freed $f
# "svuotate" solo se è vero: se Tasso ha lasciato qualcosa (in uso, protetto, cartella rifiutata) lo dico
# giro 4: e se non c'era nessuna cartella da svuotare, lo dico
if ($trovate -eq 0) { Say 'Non ho trovato pagine salvate dei launcher da svuotare.' }
elseif (Test-Rimasti) { Say ('Pagine salvate dei launcher svuotate solo in parte: ' + (Fmt $f) + '. Giochi, account e salvataggi non sono stati toccati.'); Say-Rimasti }
else { Say ('Pagine salvate dei launcher svuotate: ' + (Fmt $f) + '. Giochi, account e salvataggi non sono stati toccati.') }
Say 'Ora riapri il launcher: il primo avvio può essere un po'' più lento. Se Steam resta bianco, riavvia il PC.'
`},
	{ID: "fix_game_screen", Name: "Schermo nero, gioco bloccato o risoluzione sbagliata", Desc: "Prova a far ripartire la scheda video senza riavviare il PC (come Win + Ctrl + Maiusc + B: lo schermo lampeggia) e ti dice i tasti per rimettere a posto lo schermo.", Level: 0, Minutes: 0.3, Timeout: 3 * time.Minute, Script: `
Say 'Faccio ripartire la scheda video: lo schermo diventa nero per un paio di secondi, è normale...'
# Uso la stessa combinazione di Windows (Win + Ctrl + Maiusc + B): riavvia solo il driver video,
# in modo sicuro, senza spegnere le altre schede video del PC.
$ok = $false
try {
  $sig = '[DllImport("user32.dll")] public static extern void keybd_event(byte k, byte s, uint f, System.UIntPtr e);'
  Add-Type -MemberDefinition $sig -Name KB -Namespace TassoKeys -ErrorAction SilentlyContinue | Out-Null
  foreach ($k in @(0x5B, 0x11, 0x10, 0x42)) { [TassoKeys.KB]::keybd_event([byte]$k, 0, 0, [System.UIntPtr]::Zero) }
  Start-Sleep -Milliseconds 80
  foreach ($k in @(0x42, 0x10, 0x11, 0x5B)) { [TassoKeys.KB]::keybd_event([byte]$k, 0, 2, [System.UIntPtr]::Zero) }
  $ok = $true
} catch {}
if ($ok) { Say 'Fatto. Se lo schermo non ha lampeggiato, premi tu insieme Win + Ctrl + Maiusc + B (fa la stessa cosa).' }
else { Say 'Da qui non sono riuscito a far ripartire la scheda video: premi insieme Win + Ctrl + Maiusc + B (fa la stessa cosa).' }
if ($TassoUfficio) { Say 'Consigli: se lo schermo giusto resta nero premi Win + P e scegli "Solo schermo PC", "Duplica" o "Estendi". Se la risoluzione è strana: tasto destro sul desktop > Impostazioni schermo > Risoluzione consigliata.' }
else { Say 'Consigli: se il gioco è piccolo o tagliato premi Alt + Invio (passa da finestra a schermo intero). Se lo schermo giusto resta nero premi Win + P e scegli "Solo schermo PC" o "Duplica". Se la risoluzione è strana: tasto destro sul desktop > Impostazioni schermo > Risoluzione consigliata.' }
`},
	{ID: "fix_game_fps", Name: "Pochi FPS (il gioco va lento)", Desc: "Sui PC fissi sceglie il piano energetico più veloce (sui portatili non lo cambia), accende la Modalità Gioco di Windows e ti dice cosa sta rubando potenza.", Level: 0, Minutes: 0.4, Timeout: 5 * time.Minute, Script: modeBase + `
# giro 9 (G9-06): sui portatili il piano energetico non si cambia (come Ottimizza tutto): a batteria
# "Prestazioni elevate" e il processore al 100% scaricherebbero il portatile in fretta.
# giro 10 (G10-02): "portatile" è la decisione di Ottimizza tutto ($TassoPortatile, da Go): un PC fisso
# con un gruppo di continuità (UPS) in USB ha una "batteria" ma non è un portatile.
if ($TassoPortatile -and $TassoPortatileDubbio) { Say 'Non sono riuscito a capire se questo PC è un portatile: per sicurezza non cambio il piano energetico.' }
elseif ($TassoPortatile) { Say 'Sui portatili non cambio il piano energetico: a batteria si scaricherebbe in fretta. Quando giochi tieni attaccato il caricatore.' }
else {
  Use-HighPerf
  Set-CpuMax 100
}
# La Modalità Gioco è nella foto di "com'era" (passoConFoto): Torna indietro la rimette.
$gmv = $null; try { $gmv = (Get-ItemProperty -LiteralPath 'HKCU:\Software\Microsoft\GameBar' -Name AutoGameModeEnabled -ErrorAction Stop).AutoGameModeEnabled } catch {}
if ($gmv -eq 0) { SetDw 'HKCU:\Software\Microsoft\GameBar' 'AutoGameModeEnabled' 1; Say 'Accesa la Modalità Gioco di Windows: mentre giochi Windows non fa partire aggiornamenti e lavori in sottofondo.' }
else { Say 'La Modalità Gioco di Windows è accesa.' }
Say 'Per tornare come prima: Impostazioni > Torna indietro > "Impostazioni di Windows" (rimette il piano energetico, il processore e la Modalità Gioco com''erano).'
$bat = $null; if ($TassoPortatile) { $bat = Get-CimInstance Win32_Battery -ErrorAction SilentlyContinue | Select-Object -First 1 }
if ($bat -and $bat.BatteryStatus -eq 1) { Say 'ATTENZIONE: il portatile va a batteria. A batteria la scheda video va molto più piano: attaccalo alla corrente per giocare.' }
$os = Get-CimInstance Win32_OperatingSystem -ErrorAction SilentlyContinue
if ($os -and $os.TotalVisibleMemorySize) {
  $pct = [math]::Round(100 - ($os.FreePhysicalMemory / $os.TotalVisibleMemorySize * 100))
  if ($pct -ge 80) { Say ('La memoria (RAM) è piena al ' + $pct + ' per cento: chiudi i programmi che non usi (per esempio il browser con tante schede) o usa "Ottimizza prima di giocare" in Giochi.') }
}
$top = @(Get-Process -ErrorAction SilentlyContinue | Where-Object { $_.ProcessName -notmatch '^(Idle|System|Tasso|dwm|csrss|explorer|Registry|MemCompression|svchost)$' } | Sort-Object WorkingSet64 -Descending | Select-Object -First 3)
if ($top.Count) { Say ('I programmi che usano più memoria adesso: ' + (($top | ForEach-Object { $_.ProcessName + ' (' + [math]::Round($_.WorkingSet64 / 1MB) + ' MB)' }) -join ', ') + '.') }
Say 'Fatto. Altri consigli: nel gioco abbassa "Ombre" e "Risoluzione di rendering" (sono le opzioni che pesano di più) e usa "Prepara a passi" nella pagina del gioco in Giochi. Per avere la potenza massima solo mentre giochi, usa il BOOST nella Home.'
`},
	{ID: "fix_game_xbox", Name: "App Xbox e Game Pass non funzionano", Desc: "Riavvia i servizi Xbox di Windows e ripara l'app Xbox e lo Store. Utile quando i giochi Game Pass non si installano, non partono o chiedono sempre l'accesso.", Level: 0, Minutes: 1, Timeout: 10 * time.Minute, Script: undoCmdPS + `
Say 'Chiudo l''app Xbox e lo Store...'
Get-MyProcess XboxPcApp,XboxApp,WinStore.App | Stop-Process -Force -ErrorAction SilentlyContinue
Say 'Riavvio i servizi Xbox di Windows (accesso, rete e Gaming Services)...'
$xs = 'XblAuthManager','XblGameSave','XboxNetApiSvc','XboxGipSvc','GamingServices','GamingServicesNet','InstallService'
# Prima di riaccendere i servizi spenti del tutto salvo com'erano: con un doppio clic si rispengono.
$spenti = @($xs | Where-Object { $v = Get-Service -Name $_ -ErrorAction SilentlyContinue; $v -and [string]$v.StartType -eq 'Disabled' })
if ($spenti.Count -and (Test-PcGestito)) {
  foreach ($x in $spenti) { Say ('Il servizio ' + $x + ' è spento: su un PC dell''azienda lo decide l''assistenza (IT), chiedi a loro.') }
  $spenti = @()
}
$u = ''
if ($spenti.Count) {
  $u = New-UndoCmd @($spenti | ForEach-Object { 'sc.exe config ' + $_ + ' start= disabled' }) 'servizi-xbox' 'Servizi Xbox rimessi come prima.'
  if (-not $u) { Say 'Non sono riuscito a salvare com''erano i servizi Xbox spenti, quindi non li riaccendo: li riavvio soltanto.' }
}
foreach ($s in $xs) {
  $svc = Get-Service -Name $s -ErrorAction SilentlyContinue
  if (-not $svc) { continue }
  if ([string]$svc.StartType -eq 'Disabled' -and $u) {
    $want = 'Manual'; if ($s -like 'GamingServices*') { $want = 'Automatic' }
    Set-Service -Name $s -StartupType $want -ErrorAction SilentlyContinue
    $now = [string](Get-Service -Name $s -ErrorAction SilentlyContinue).StartType
    if ($now -ne 'Disabled') { Say ('Il servizio ' + $s + ' era spento del tutto: l''ho rimesso come lo vuole Windows.') }
    elseif ($s -like 'GamingServices*') { Say 'Gaming Services è spento e Windows non mi lascia riaccenderlo: reinstallalo dallo Store (ti apro la pagina).'; Start-Process -FilePath (Join-Path $env:SystemRoot 'explorer.exe') -ArgumentList '"ms-windows-store://pdp/?ProductId=9MWPM2CQNLHN"' }
    else { Say ('Non sono riuscito a riaccendere il servizio ' + $s + '.') }
  }
  # 3.3.3 (G6-7): con un tempo massimo (Restart-Service può restare appeso su un servizio bloccato);
  # un servizio disattivato apposta non si riaccende
  [void](Stop-ServiceLimited @($s) 30)
  if ([string](Get-Service -Name $s -ErrorAction SilentlyContinue).StartType -ne 'Disabled') { Start-ServiceQuick @($s) }
}
Say-UndoCmd $u
if (-not (Get-Service -Name GamingServices -ErrorAction SilentlyContinue)) {
  Say 'Manca "Gaming Services", il pezzo di Windows che installa i giochi Game Pass: ti apro la sua pagina ufficiale nello Store, premi Installa.'
  Start-Process -FilePath (Join-Path $env:SystemRoot 'explorer.exe') -ArgumentList '"ms-windows-store://pdp/?ProductId=9MWPM2CQNLHN"'
}
Say 'Ripasso l''app Xbox e i suoi componenti...'
foreach ($n in 'Microsoft.GamingApp','Microsoft.XboxIdentityProvider','Microsoft.Xbox.TCUI','Microsoft.XboxGamingOverlay','Microsoft.WindowsStore') {
  Get-AppxPackage -Name $n -ErrorAction SilentlyContinue | ForEach-Object { Add-AppxPackage -DisableDevelopmentMode -Register (Join-Path $_.InstallLocation 'AppXManifest.xml') -ErrorAction SilentlyContinue }
}
try { Start-Process -FilePath 'wsreset.exe' -WindowStyle Hidden -ErrorAction Stop; Start-Sleep -Seconds 4; Get-MyProcess WinStore.App | Stop-Process -Force -ErrorAction SilentlyContinue } catch {}
Say ('Controlla anche data e ora del PC (ora segna ' + (Get-Date).ToString('dd/MM/yyyy HH:mm') + '): se sono sbagliate l''accesso a Xbox non funziona.')
Say 'Fatto. Riapri l''app Xbox e rifai l''accesso se te lo chiede. Se un gioco non si installa ancora, riavvia il PC.'
`},
	{ID: "fix_game_anticheat", Name: "Errore dell'anti-cheat (Vanguard, Easy Anti-Cheat, BattlEye)", Desc: "Controlla i programmi anti-trucchi dei giochi online (LoL, Valorant, Fortnite, Apex, Rainbow Six…) e riaccende i loro servizi se un altro programma li ha spenti. I loro file non vengono mai toccati.", Level: 0, Minutes: 0.3, Timeout: 3 * time.Minute, Script: undoCmdPS + `
$found = 0
$list = @(
  @('vgc', 'Riot Vanguard (League of Legends, Valorant)'),
  @('EasyAntiCheat', 'Easy Anti-Cheat'),
  @('EasyAntiCheat_EOS', 'Easy Anti-Cheat (giochi Epic, es. Fortnite)'),
  @('BEService', 'BattlEye'),
  @('FACEIT', 'FACEIT')
)
foreach ($a in $list) {
  $s = Get-Service -Name $a[0] -ErrorAction SilentlyContinue
  if (-not $s) { continue }
  $found++
  # V1 (3.3.3): solo "Disattivato" è rotto. Vanguard (vgc): se è spento lo rimetto in automatico come dice
  # la guida di Riot; "Manuale" è normale con Vanguard Pre-Check (parte quando serve) e non lo cambio.
  # Gli altri partono quando il gioco li chiama (Manuale).
  $want = 'Manual'; if ($a[0] -eq 'vgc') { $want = 'Automatic' }
  $st = [string]$s.StartType
  $bad = ($st -eq 'Disabled')
  if ($a[0] -eq 'vgc' -and $st -eq 'Manual') { Say ($a[1] + ': parte quando serve ("Manuale"). Con Vanguard Pre-Check è normale: non lo cambio.'); continue }
  # Prima di cambiarlo salvo com'era (c'è chi spegne Vanguard apposta quando non gioca): doppio clic e torna così.
  $u = ''; if ($bad) { $sc = Get-ScStart $st; if ($sc) { $u = New-UndoCmd @('sc.exe config ' + $a[0] + ' start= ' + $sc) ('anti-cheat-' + $a[0]) ($a[1] + ': rimesso come prima. Riavvia il PC.') } }
  if ($bad -and -not $u) { Say ($a[1] + ': non parte come deve, ma non sono riuscito a salvare com''era, quindi non lo cambio. Reinstallalo dal launcher del gioco.') }
  elseif ($bad) {
    Set-Service -Name $a[0] -StartupType $want -ErrorAction SilentlyContinue
    $now = [string](Get-Service -Name $a[0] -ErrorAction SilentlyContinue).StartType
    if ($now -eq $want) { Say ($a[1] + ': non partiva come deve (lo fanno alcuni programmi "ottimizzatori"). Sistemato: riavvia il PC.'); Say-UndoCmd $u; [Console]::Out.WriteLine('REBOOT') }
    else { Remove-Safe $u; Say ($a[1] + ': non riesco a sistemarlo da qui. Reinstallalo dal launcher del gioco.') }
  } else { Say ($a[1] + ': a posto.') }
}
if (Get-Service -Name vgc -ErrorAction SilentlyContinue) {
  $vk = 'HKLM:\SYSTEM\CurrentControlSet\Services\vgk'
  if (-not (Test-Path -LiteralPath $vk)) { Say 'Vanguard è installato a metà: apri il Riot Client, ti chiederà di reinstallarlo, poi riavvia il PC.' }
  else {
    $ks = $null; try { $ks = (Get-ItemProperty -LiteralPath $vk -Name Start -ErrorAction Stop).Start } catch {}
    if ($ks -eq 4) {
      $u = New-UndoCmd @('sc.exe config vgk start= disabled') 'anti-cheat-vgk' 'Vanguard rimesso come prima. Riavvia il PC.'
      if (-not $u) { Say 'Il pezzo di Vanguard che parte con Windows (vgk) è spento, ma non sono riuscito a salvare com''era, quindi non lo cambio. Se Valorant o LoL danno errore VAN, reinstalla Vanguard dal Riot Client.' }
      elseif ((Run-Hidden 'sc.exe' 'config vgk start= system') -eq 0) { Say 'Il pezzo di Vanguard che parte con Windows (vgk) era spento: l''ho riacceso. Riavvia il PC, altrimenti Valorant e LoL danno errore VAN.'; Say-UndoCmd $u; [Console]::Out.WriteLine('REBOOT') }
      else { Remove-Safe $u; Say 'Il pezzo di Vanguard che parte con Windows (vgk) è spento e Windows non mi lascia riaccenderlo: reinstalla Vanguard dal Riot Client.' }
    } else { Say 'Vanguard parte insieme a Windows: dopo un errore VAN riavvia sempre il PC.' }
  }
}
if ($found -eq 0) { Say 'Su questo PC non ho trovato anti-cheat installati: il gioco lo installa da solo al primo avvio.' }
Say 'Se l''errore resta: ripara il gioco dal suo launcher (Steam: Verifica integrità dei file; Epic: Verifica; Riot: reinstalla Vanguard). Tasso non tocca mai i file dell''anti-cheat, per non rischiare il ban.'
`},
	{ID: "fix_discord", Name: "Discord non si apre, non si aggiorna o non ti sentono", Desc: "Chiude Discord bloccato, svuota la sua cache (non i messaggi né l'accesso) e controlla che il microfono non sia bloccato da Windows.", Level: 0, Minutes: 0.3, Timeout: 3 * time.Minute, Script: `
$p = @(Get-MyProcess Discord,DiscordPTB,DiscordCanary,Update | Where-Object { $_.Path -match 'Discord' })
# 3.3.5: in chiamata non si chiude (come Teams): usa il microfono adesso se l'uso è iniziato dopo l'accensione e non è finito
if ($p.Count) {
  $boot = [long]0; try { $boot = (Get-CimInstance Win32_OperatingSystem -ErrorAction Stop).LastBootUpTime.ToFileTime() } catch {}
  $mb = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\microphone'
  foreach ($k in @(Get-ChildItem -LiteralPath $mb -ErrorAction SilentlyContinue) + @(Get-ChildItem -LiteralPath ($mb + '\NonPackaged') -ErrorAction SilentlyContinue)) {
    if ([string]$k.PSChildName -notmatch 'discord') { continue }
    $q = Get-ItemProperty -LiteralPath $k.PSPath -ErrorAction SilentlyContinue
    if ($q -and [long]$q.LastUsedTimeStart -gt 0 -and [long]$q.LastUsedTimeStop -eq 0 -and [long]$q.LastUsedTimeStart -ge $boot) {
      # bloccato davvero (non risponde per più di 20 secondi): lì "Esci" non funziona, si chiude
      $h = @($p | Where-Object { $_.MainWindowHandle -ne 0 -and -not $_.Responding } | ForEach-Object { $_.Id })
      foreach ($i in 1..3) { if (-not $h.Count) { break }; Start-Sleep -Seconds 7; $h = @(Get-Process -Id $h -ErrorAction SilentlyContinue | Where-Object { $_.MainWindowHandle -ne 0 -and -not $_.Responding } | ForEach-Object { $_.Id }) }
      if ($h.Count) { Say 'Discord usa il microfono ma non risponde da più di 20 secondi: è bloccato, quindi lo chiudo.'; break }
      Say 'Discord sta usando il microfono: sembra che tu sia in una chiamata, e chiudendolo la perderesti. Non lo chiudo: finisci la chiamata e premi di nuovo. Se non sei in chiamata, esci tu da Discord (tasto destro sulla sua icona vicino all''orologio > Esci) e premi di nuovo.'; return }
  }
}
if ($p.Count) { Say 'Chiudo Discord...'; $p | Stop-Process -Force -ErrorAction SilentlyContinue; Start-Sleep -Seconds 2 }
$f = [long]0; $trovate = 0
Reset-Rimasti
foreach ($v in 'discord','discordptb','discordcanary') {
  $base = Join-Path $env:APPDATA $v
  foreach ($c in 'Cache','Code Cache','GPUCache','DawnCache','DawnWebGPUCache') { $d = Join-Path $base $c; if (Test-Path -LiteralPath $d) { $trovate++; $f += Clear-Folder $d } }
}
Freed $f
# giro 3: "svuotata" solo se è vero (giro 4: e solo se c'era una cache)
if ($trovate -eq 0) { Say 'Non ho trovato la cache di Discord su questo PC.' }
elseif (Test-Rimasti) { Say ('Cache di Discord svuotata solo in parte: ' + (Fmt $f) + '. Messaggi, server e accesso restano.'); Say-Rimasti }
else { Say ('Cache di Discord svuotata: ' + (Fmt $f) + '. Messaggi, server e accesso restano.') }
$mk = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\microphone'
$v = ''; try { $v = [string](Get-ItemProperty -LiteralPath $mk -Name Value -ErrorAction Stop).Value } catch {}
$nd = ''; try { $nd = [string](Get-ItemProperty -LiteralPath ($mk + '\NonPackaged') -Name Value -ErrorAction Stop).Value } catch {}
if ($v -eq 'Deny' -or $nd -eq 'Deny') { Say 'ATTENZIONE: Windows blocca il microfono ai programmi come Discord. Ti apro l''impostazione: accendi "Accesso al microfono" e "Consenti alle app desktop di accedere al microfono".'; Start-Process -FilePath (Join-Path $env:SystemRoot 'explorer.exe') -ArgumentList '"ms-settings:privacy-microphone"' }
Say 'Ora riapri Discord dal menu Start: al primo avvio controlla gli aggiornamenti, aspetta qualche secondo.'
Say 'Se resta bloccato su "Aggiornamento": disinstallalo da Programmi e riscaricalo da discord.com (il sito ufficiale). Se non ti sentono: in Discord > Impostazioni > Voce e video scegli il microfono giusto.'
`},
}

func init() {
	insertStepAfter("fix_game_pads", gameFixSteps2...)
}
