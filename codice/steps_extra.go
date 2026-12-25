package main

import "time"

// Passaggi nuovi della 2.5: più cose da pulire e da controllare, fatte
// in modo sicuro: solo cache e resti che si ricreano, mai documenti o impostazioni.

func init() {
	insertStepAfter("cleanmgr", extraSteps[0], extraSteps[1], extraSteps[2])
	insertStepAfter("dism_cleanup", extraSteps[3])
	insertStepAfter("browser_ext", extraSteps[4])
	insertStepAfter("chkdsk", extraSteps[5])
	insertStepAfter("privacy_undo", extraSteps[6])
	// 2.5: cinque livelli. I passaggi salgono di un livello e nasce "Classica" (1): la passata
	// velocissima con temporanei tuoi, Cestino e miniature.
	for i := range allSteps {
		if allSteps[i].Level > 0 {
			allSteps[i].Level++
		}
		switch allSteps[i].ID {
		case "temp_user", "recycle", "thumbs":
			allSteps[i].Level = 1
		}
	}
}

// insertStepAfter mette i passaggi subito dopo quello indicato (l'ordine conta: è l'ordine delle pulizie).
func insertStepAfter(id string, steps ...Step) {
	for i, s := range allSteps {
		if s.ID == id {
			rest := append([]Step{}, allSteps[i+1:]...)
			allSteps = append(append(allSteps[:i+1], steps...), rest...)
			return
		}
	}
	allSteps = append(allSteps, steps...)
}

var extraSteps = []Step{
	{ID: "driver_leftovers", Name: "Resti dei driver video", Desc: "Cartelle che AMD, NVIDIA e Intel lasciano dopo aver installato i driver (C:\\AMD, C:\\NVIDIA...). Spesso sono vari GB.", Level: 2, Minutes: 0.4, Timeout: 8 * time.Minute, Script: `
$drvRoots = @((Join-Path ($TassoSysDrive + '\') 'AMD\'), (Join-Path ($TassoSysDrive + '\') 'NVIDIA\'))
$busy = $false
foreach ($pr in @(Get-Process -ErrorAction SilentlyContinue)) {
  if ($pr.ProcessName -match 'AMDSoftwareInstaller|AMDInstallManager|AMDCleanupUtility|NVIDIA.*Install|Intel.*Install|igxpin') { $busy = $true; break }
  $pp = [string]$pr.Path
  foreach ($r in $drvRoots) { if ($pp -and $pp.StartsWith($r, [StringComparison]::OrdinalIgnoreCase)) { $busy = $true } }
  if ($busy) { break }
}
if ($busy) { Say 'Un programma di installazione dei driver è aperto: salto questo passaggio.'; [Console]::Out.WriteLine('SKIPPED'); return }
Reset-Rimasti  # 3.3.3: per Say-Rimasti alla fine
$sd = $TassoSysDrive + '\'
$f = [long]0
$list = @(
  @{ Label = 'AMD (C:\AMD)';               Path = (Join-Path $sd 'AMD') },
  @{ Label = 'NVIDIA (C:\NVIDIA)';         Path = (Join-Path $sd 'NVIDIA') },
  @{ Label = 'Intel (registri)';           Path = (Join-Path $sd 'Intel\Logs') },
  @{ Label = 'Intel (installazione)';      Path = (Join-Path $sd 'Intel\ExtremeGraphics') },
  @{ Label = 'NVIDIA (driver scaricati)';  Path = (Join-Path $env:ProgramData 'NVIDIA Corporation\Downloader') }
)
$any = $false
foreach ($it in $list) {
  if (-not (Test-Path -LiteralPath $it.Path)) { continue }
  $any = $true
  $x = Clear-Folder $it.Path
  $f += $x
  if ($x -gt 0) { Say ($it.Label + ': ' + (Fmt $x)) }
}
if (-not $any) { Say 'Nessun resto di installazione dei driver trovato.' }
Freed $f; Say ('Liberati ' + (Fmt $f))
# 3.3.3: se qualcosa è rimasto lo dico; cartella rifiutata e niente liberato = passaggio non riuscito
Say-Rimasti $f
if ($TassoTotRifiuto -and $f -eq 0) { [Console]::Out.WriteLine('FAILED') }
`},
	{ID: "game_cache", Name: "Cache di launcher e app", Desc: "Battle.net, EA app, Ubisoft Connect, GOG, Riot, Steam (registri e dump) e Spotify: solo cache e registri vecchi. Giochi, salvataggi e accessi restano.", Level: 2, Minutes: 0.5, Timeout: 8 * time.Minute, Script: `
$steam = $TassoSteam # la cartella di Steam che la cancellazione ammette (HKLM), la stessa dell'analisi
$pf86 = ${env:ProgramFiles(x86)}
$apps = @(
  @{ Label = 'Battle.net';      Proc = 'Battle.net';     Age = 0;   Paths = @((Join-Path $env:LOCALAPPDATA 'Battle.net\Cache'), (Join-Path $env:LOCALAPPDATA 'Battle.net\BrowserCaches')) },
  @{ Label = 'EA app';          Proc = 'EADesktop';      Age = 0;   Paths = @((Join-Path $env:LOCALAPPDATA 'Electronic Arts\EA Desktop\CEF\BrowserCache')) },
  @{ Label = 'Ubisoft Connect'; Proc = @('UbisoftConnect', 'upc'); Age = 0;   Paths = @((Join-Path $pf86 'Ubisoft\Ubisoft Game Launcher\cache\http'), (Join-Path $pf86 'Ubisoft\Ubisoft Game Launcher\cache\assets')) },
  @{ Label = 'GOG Galaxy';      Proc = 'GalaxyClient';   Age = 0;   Paths = @((Join-Path $env:ProgramData 'GOG.com\Galaxy\webcache')) },
  @{ Label = 'Riot (registri)'; Proc = '';               Age = 48;  Paths = @((Join-Path $env:LOCALAPPDATA 'Riot Games\Riot Client\Logs')) },
  @{ Label = 'Spotify';         Proc = 'Spotify';        Age = 0;   Paths = @((Join-Path $env:LOCALAPPDATA 'Spotify\Data'), (Join-Path $env:LOCALAPPDATA 'Packages\SpotifyAB.SpotifyMusic_zpdnekdrzrea0\LocalCache\Spotify\Data')) }
)
if ($steam) {
  $apps += @{ Label = 'Steam (registri e dump)'; Proc = ''; Age = 168; Paths = @((Join-Path $steam 'dumps'), (Join-Path $steam 'logs')) }
  $apps += @{ Label = 'Steam (immagini del negozio)'; Proc = 'steam'; Age = 0; Paths = @((Join-Path $steam 'appcache\httpcache')) }
}
$f = [long]0
$any = $false; $aperti = 0; $puliti = 0
foreach ($a in $apps) {
  $exist = @($a.Paths | Where-Object { $_ -and (Test-Path -LiteralPath $_) })
  if ($exist.Count -eq 0) { continue }
  $any = $true
  if ($a.Proc -and (Get-Process -Name $a.Proc -ErrorAction SilentlyContinue)) { Say ($a.Label + ' è aperto: lo salto.'); $aperti++; [Console]::Out.WriteLine('APERTO ' + ($a.Label -replace ' \(.*$', '')); continue }
  $puliti++
  $x = [long]0
  Reset-Rimasti
  foreach ($p in $exist) { $x += Clear-Folder $p $a.Age }
  $f += $x
  Say ($a.Label + ': ' + (Fmt $x))
  Say-Rimasti  # giro 3: se qualcosa è rimasto (in uso, cartella rifiutata) lo dico
}
if (-not $any) { Say 'Nessuno di questi launcher trovato.' }
# 3.3.4: tutto aperto e niente pulito = passaggio saltato, non "fatto"
if ($aperti -gt 0 -and $puliti -eq 0) { [Console]::Out.WriteLine('SKIPPED') }
Freed $f; Say ('Liberati ' + (Fmt $f))
`},
	{ID: "extra_junk", Name: "Altri file inutili di Windows", Desc: "Rapporti di blocco del kernel, temporanei dei servizi di Windows, vecchia cache internet e registri vecchi degli aggiornamenti e di winget.", Level: 2, Minutes: 0.5, Timeout: 8 * time.Minute, Script: `
Reset-Rimasti  # 3.3.3: per Say-Rimasti alla fine
$f = [long]0
$list = @(
  @{ Label = 'Rapporti di blocco (LiveKernelReports)'; Path = (Join-Path $TassoWin 'LiveKernelReports'); Age = 72 },
  @{ Label = 'Temporanei dei servizi (LocalService)';  Path = (Join-Path $TassoWin 'ServiceProfiles\LocalService\AppData\Local\Temp'); Age = 24 },
  @{ Label = 'Temporanei dei servizi (NetworkService)'; Path = (Join-Path $TassoWin 'ServiceProfiles\NetworkService\AppData\Local\Temp'); Age = 24 },
  # Solo IE e Low: in Content.Outlook, Content.MSO e Content.Word ci sono allegati e documenti di Office
  # aperti e modificati, che a volte sono l'unica copia. Quelli non li tocco mai.
  @{ Label = 'Vecchia cache internet (INetCache)';     Path = (Join-Path $env:LOCALAPPDATA 'Microsoft\Windows\INetCache\IE'); Age = 24 },
  @{ Label = 'Vecchia cache internet (INetCache Low)'; Path = (Join-Path $env:LOCALAPPDATA 'Microsoft\Windows\INetCache\Low'); Age = 24 },
  # 3.3.2: i registri di winget (lo strumento degli aggiornamenti dei programmi) di più di 7 giorni
  @{ Label = 'Registri vecchi di winget';             Path = (Join-Path $env:LOCALAPPDATA 'Packages\Microsoft.DesktopAppInstaller_8wekyb3d8bbwe\LocalState\DiagOutputDir'); Age = 168 }
)
foreach ($it in $list) {
  if (-not (Test-Path -LiteralPath $it.Path)) { continue }
  $x = Clear-Folder $it.Path $it.Age
  $f += $x
  if ($x -gt 0) { Say ($it.Label + ': ' + (Fmt $x)) }
}
# Installazione precedente di Windows: è protetta e serve per tornare indietro, quindi la segnalo e basta.
$old = Join-Path $TassoSysDrive 'Windows.old'
if (Test-Path -LiteralPath $old) {
  # Windows.old ha centinaia di migliaia di file: la misuro al massimo per 30 secondi.
  $s = Get-FolderSizeQuick $old 30
  if ($s -lt 0) { Say 'C''è una copia della versione precedente di Windows (Windows.old, molto grande). Se Windows funziona bene da più di 10 giorni puoi toglierla da Impostazioni > Sistema > Archiviazione > File temporanei > "Installazione precedente di Windows".' }
  else { Say ('C''è una copia della versione precedente di Windows (Windows.old, ' + (Fmt $s) + '). Se Windows funziona bene da più di 10 giorni puoi toglierla da Impostazioni > Sistema > Archiviazione > File temporanei > "Installazione precedente di Windows".') }
}
Freed $f; Say ('Liberati ' + (Fmt $f))
# 3.3.3: se qualcosa è rimasto lo dico; cartella rifiutata e niente liberato = passaggio non riuscito
Say-Rimasti $f
if ($TassoTotRifiuto -and $f -eq 0) { [Console]::Out.WriteLine('FAILED') }
`},
	{ID: "old_drivers", Name: "Driver video vecchi", Desc: "Toglie dall'archivio di Windows le versioni vecchie dei driver della scheda video che non sono più in uso (spesso 1-3 GB). Restano sempre quello in uso e le due versioni più nuove.", Level: 3, Minutes: 1.5, Timeout: 15 * time.Minute, Script: `
if ((Test-Path 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Component Based Servicing\RebootPending') -or (Test-Path 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\WindowsUpdate\Auto Update\RebootRequired')) { Say 'Windows aspetta un riavvio (forse per un driver nuovo): salto, così non tolgo niente che serve. Rifallo dopo il riavvio.'; [Console]::Out.WriteLine('SKIPPED'); return }
Say 'Leggo i driver salvati in Windows...'
# Su alcuni PC la lettura dei driver resta appesa: al massimo 4 minuti, poi salto (senza togliere niente).
$drv = Invoke-Limited { try { @(Get-WindowsDriver -Online -ErrorAction Stop | Where-Object { [string]$_.ClassName -eq 'Display' }) } catch { 'ERR' } } 240 'Lettura dei driver'
if ($TassoLento -or $null -eq $drv -or (@($drv) -contains 'ERR')) { Say 'Non riesco a leggere i driver: salto.'; [Console]::Out.WriteLine('SKIPPED'); return }
$drv = @($drv | Where-Object { $_ })
$used = Invoke-Limited { @(Get-CimInstance Win32_PnPSignedDriver -ErrorAction SilentlyContinue | ForEach-Object { [string]$_.InfName }) } 120
# Senza l'elenco dei driver in uso non so cosa è sicuro togliere: salto.
if ($TassoLento -or $null -eq $used -or @($used | Where-Object { $_ }).Count -eq 0) { Say 'Non riesco a leggere i driver in uso: salto, senza togliere niente.'; [Console]::Out.WriteLine('SKIPPED'); return }
$inUse = @{}
foreach ($d in @($used)) { if ($d) { $inUse[([string]$d).ToLower()] = $true } }
# Per ogni marca (AMD, NVIDIA, Intel) restano sempre le 2 versioni più nuove (per poter tornare indietro), più tutte quelle in uso.
$groups = $drv | Group-Object { ([string]$_.ProviderName).ToLower() }
$f = [long]0; $n = 0; $stop = $false
foreach ($g in $groups) {
  if ($stop) { break }
  if ($g.Count -lt 3) { continue }
  $sorted = @($g.Group | Sort-Object { try { [version]([string]$_.Version) } catch { [version]'0.0' } } -Descending)
  for ($i = 2; $i -lt $sorted.Count; $i++) {
    $d = $sorted[$i]
    $inf = ([string]$d.Driver).ToLower()
    if (-not $inf -or $inUse.ContainsKey($inf)) { continue }
    $dir = Split-Path -Parent ([string]$d.OriginalFileName)
    $size = Get-FolderSize $dir
    $code = Run-Watch 'pnputil.exe' ('/delete-driver ' + $inf) '' 120
    if ($TassoLento) { Say 'Windows ci metteva troppo a togliere un driver vecchio: mi fermo qui.'; $stop = $true; break }
    if (($code -eq 0 -or $code -eq 3010) -and -not (Test-Path -LiteralPath $dir)) { $f += $size; $n++; Say ('Tolto: ' + $d.ProviderName + ' versione ' + $d.Version + ' (' + (Fmt $size) + ')') }
  }
}
if ($n -eq 0) { Say 'Nessun driver video vecchio da togliere.' }
Freed $f; Say ('Liberati ' + (Fmt $f))
`},
	{ID: "sec_check", Name: "Controllo sicurezza", Desc: "Firewall, antivirus, controllo account, SmartScreen, Avvio protetto, TPM, Desktop remoto, SMBv1 e account Guest. Tasso controlla e ti dice cosa sistemare, senza cambiare niente.", Level: 3, Minutes: 0.4, Timeout: 4 * time.Minute, Script: `
$ok = 0; $warn = 0
function Ok([string]$m) { $script:ok++; Say ('OK  ' + $m) }
function Warn([string]$m) { $script:warn++; Say ('DA SISTEMARE  ' + $m) }
# Antivirus e firewall: lo stesso giudizio della Salute del PC ($TassoSicAV/$TassoSicFW, sicurezza_windows.go).
function Sicurezza-Riga([string]$stato, [string]$title, [string]$tip) {
  if (-not $stato -or -not $title) { Say 'INFO  Sicurezza: non riesco a controllarla. Guarda in Sicurezza di Windows.'; return }
  if ($stato -eq 'ok') { Ok $title }
  elseif ($stato -eq 'problema') { Warn ($title + '. ' + $tip) }
  else { Say ('INFO  ' + $title + '. ' + $tip) }
}
Sicurezza-Riga $TassoSicFW $TassoSicFWTitolo $TassoSicFWConsiglio
Sicurezza-Riga $TassoSicAV $TassoSicAVTitolo $TassoSicAVConsiglio
try {
  $pol = Get-ItemProperty -LiteralPath 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System' -ErrorAction Stop
  if ($pol.EnableLUA -eq 0) { Warn 'Controllo account utente (UAC) spento: i programmi possono cambiare il PC senza chiedere.' }
  elseif ($pol.ConsentPromptBehaviorAdmin -eq 0) { Warn 'Il controllo account utente non chiede mai conferma: alzalo da "Modifica impostazioni di Controllo dell''account utente".' }
  else { Ok 'Controllo account utente attivo' }
} catch {}
try { $ss = [string](Get-ItemProperty -LiteralPath 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Explorer' -ErrorAction Stop).SmartScreenEnabled; if ($ss -eq 'Off') { Warn 'SmartScreen spento: Windows non ti avvisa dei programmi pericolosi scaricati.' } else { Ok 'SmartScreen attivo' } } catch { Ok 'SmartScreen attivo' }
# C2B-7: Confirm-SecureBootUEFI e Get-Tpm vogliono i permessi da amministratore: senza, l'errore faceva
# dire "BIOS vecchio stile". Il Secure Boot lo leggo dal registro (si legge anche senza permessi).
$sbv = $null; $sbKey = $false
try { $sbs = Get-ItemProperty -LiteralPath 'HKLM:\SYSTEM\CurrentControlSet\Control\SecureBoot\State' -ErrorAction Stop; $sbKey = $true; $sbv = $sbs.UEFISecureBootEnabled } catch {}
if ($null -ne $sbv -and [int]$sbv -eq 1) { Ok 'Avvio protetto (Secure Boot) acceso' }
elseif ($null -ne $sbv) { Warn 'Avvio protetto (Secure Boot) spento: si accende dal BIOS. Alcuni giochi con anti-cheat (Valorant, Battlefield 6) lo richiedono.' }
elseif (-not $sbKey) { Say 'INFO  Avvio protetto: non disponibile su questo PC (BIOS vecchio stile).' }
else { Say 'INFO  Avvio protetto: Windows non dice se è acceso.' }
$isAdm = $false; try { $isAdm = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator) } catch {}
try { $t = Get-Tpm -ErrorAction Stop; if ($t.TpmPresent -and $t.TpmReady) { Ok 'Chip di sicurezza TPM pronto' } elseif ($t.TpmPresent) { Warn 'Il chip TPM c''è ma non è pronto: attivalo dal BIOS (fTPM per AMD, PTT per Intel).' } else { Warn 'Chip TPM non trovato o spento nel BIOS.' } } catch { if (-not $isAdm) { Say 'INFO  TPM: lo può controllare solo un amministratore.' } else { Say 'INFO  TPM: Windows non risponde, non riesco a controllarlo.' } }
try { $rd = (Get-ItemProperty -LiteralPath 'HKLM:\SYSTEM\CurrentControlSet\Control\Terminal Server' -ErrorAction Stop).fDenyTSConnections; if ($rd -eq 0) { Warn 'Desktop remoto acceso: se non lo usi spegnilo da Impostazioni > Sistema > Desktop remoto.' } else { Ok 'Desktop remoto spento' } } catch {}
try { $smb = @(Invoke-Limited { Get-WindowsOptionalFeature -Online -FeatureName SMB1Protocol -ErrorAction Stop } 90)[0]; if (-not $smb) { throw 'lento' }; if ([string]$smb.State -eq 'Enabled') { Warn 'Il vecchio protocollo di rete SMBv1 è acceso: è insicuro (lo usava WannaCry). Spegnilo da "Attiva o disattiva funzionalità di Windows".' } else { Ok 'Protocollo insicuro SMBv1 spento' } } catch {}
try { $g = Get-LocalUser -ErrorAction Stop | Where-Object { [string]$_.SID -match '-501$' } | Select-Object -First 1; if ($g -and $g.Enabled) { Warn 'L''account Guest (ospite) è attivo: chiunque può entrare senza password.' } else { Ok 'Account Guest spento' } } catch {}
try { $hv = (Get-ItemProperty -LiteralPath 'HKLM:\SYSTEM\CurrentControlSet\Control\DeviceGuard\Scenarios\HypervisorEnforcedCodeIntegrity' -ErrorAction Stop).Enabled; if ($hv -eq 1) { Say 'INFO  Isolamento core (integrità della memoria) acceso: più sicuro, nei giochi costa pochissimi FPS.' } else { Say 'INFO  Isolamento core (integrità della memoria) spento.' } } catch {}
if ($ok -eq 1) { Say ('Risultato: 1 cosa a posto, ' + $warn + ' da sistemare.') } else { Say ('Risultato: ' + $ok + ' cose a posto, ' + $warn + ' da sistemare.') }
`},
	{ID: "stability", Name: "Controllo stabilità", Desc: "Guarda gli ultimi 30 giorni: spegnimenti improvvisi, schermate blu, errori hardware (spesso RAM o overclock), errori del disco, driver video che si bloccano e programmi che si chiudono da soli.", Level: 4, Minutes: 0.5, Timeout: 4 * time.Minute, Script: `
$since = (Get-Date).AddDays(-30)
function Count-Ev([string]$log, [string]$prov, [int[]]$ids) {
  $h = @{ LogName = $log; ProviderName = $prov; StartTime = $since }
  if ($ids) { $h.Id = $ids }
  try { return @(Get-WinEvent -FilterHashtable $h -ErrorAction Stop) } catch { return @() }
}
$bad = 0
$e = Count-Ev 'System' 'Microsoft-Windows-Kernel-Power' @(41)
if ($e.Count -gt 0) { $bad++; Say ('DA GUARDARE  Spegnimenti improvvisi: ' + $e.Count + ' (ultimo ' + $e[0].TimeCreated.ToString('dd/MM HH:mm') + '). Se non hai tolto tu la corrente: alimentatore, temperature o overclock.') } else { Say 'OK  Nessuno spegnimento improvviso' }
$e = Count-Ev 'System' 'Microsoft-Windows-WER-SystemErrorReporting' @(1001)
if ($e.Count -gt 0) { $bad++; Say ('DA GUARDARE  Schermate blu: ' + $e.Count + ' (ultima ' + $e[0].TimeCreated.ToString('dd/MM HH:mm') + '). Aggiorna driver video e chipset; se hai attivato EXPO/XMP o un undervolt, prova a toglierli.') } else { Say 'OK  Nessuna schermata blu' }
# Solo gli errori veri: gli avvisi "corretti" (es. PCIe, evento 17) sono comuni e innocui.
$e = @(Count-Ev 'System' 'Microsoft-Windows-WHEA-Logger' $null | Where-Object { $_.Level -le 2 })
if ($e.Count -gt 0) { $bad++; Say ('DA GUARDARE  Errori hardware segnalati dal processore: ' + $e.Count + '. Di solito è RAM o overclock/undervolt troppo spinto: riporta le impostazioni del BIOS a un passo più tranquillo.') } else { Say 'OK  Nessun errore hardware' }
# G6-9: gli errori "disk" contano solo per i dischi interni: chiavette e schede SD tolte male (o
# difettose) scrivono gli stessi eventi, ma il disco del PC è sano.
$busDisco = @{}
function Disco-Interno($ev) {
  $m = [regex]::Match([string]$ev.Message, 'Harddisk(\d+)')
  if (-not $m.Success) { return $true }
  $nd = [int]$m.Groups[1].Value
  if (-not $busDisco.ContainsKey($nd)) { $bt = ''; try { $bt = [string](Get-Disk -Number $nd -ErrorAction Stop).BusType } catch { $bt = '?' }; $busDisco[$nd] = $bt }
  # disco che adesso non c'è (una chiavetta staccata) o esterno: non conta
  return ($busDisco[$nd] -ne '?' -and $busDisco[$nd] -notmatch '^(USB|SD|MMC|7|12|13)$')
}
$e = @(Count-Ev 'System' 'disk' @(7, 51, 153) | Where-Object { Disco-Interno $_ }) + @(Count-Ev 'System' 'Ntfs' @(55))
if ($e.Count -gt 0) { $bad++; Say ('DA GUARDARE  Errori del disco: ' + $e.Count + '. Fai un backup e lancia "Controllo errori del disco".') } else { Say 'OK  Nessun errore del disco' }
$e = Count-Ev 'System' 'Display' @(4101)
if ($e.Count -gt 0) { $bad++; Say ('DA GUARDARE  Il driver video si è bloccato e ripreso ' + $e.Count + ' volte. Aggiorna il driver dal sito AMD/NVIDIA; se hai fatto overclock della scheda video, abbassalo.') } else { Say 'OK  Driver video stabile' }
$e = Count-Ev 'Application' 'Application Error' @(1000)
if ($e.Count -gt 0) {
  $top = $e | Group-Object { [string]$_.Properties[0].Value } | Sort-Object Count -Descending | Select-Object -First 3
  Say ('INFO  Programmi che si sono chiusi da soli: ' + (($top | ForEach-Object { $_.Name + ' (' + $_.Count + ')' }) -join ', '))
} else { Say 'OK  Nessun programma si è chiuso da solo' }
if ($bad -eq 0) { Say 'Il PC è stabile negli ultimi 30 giorni.' }
`},
	{ID: "privacy_traces", Name: "Tracce di attività", Desc: "Cancella l'elenco dei file aperti di recente, la cronologia di Esegui e della barra degli indirizzi di Esplora file e gli appunti. I file veri e i collegamenti fissati restano.", Level: 0, Minutes: 0.2, Timeout: 3 * time.Minute, Script: `
$rec = Join-Path $env:APPDATA 'Microsoft\Windows\Recent'
$n = 0
if (Test-Path -LiteralPath $rec) {
  # La cartella è dell'utente: i collegamenti li toglie Tasso senza seguire giunzioni (Remove-SafeMany).
  $rl = @(Get-ChildItem -LiteralPath $rec -File -Filter '*.lnk' -Force -ErrorAction SilentlyContinue | ForEach-Object { $_.FullName })
  if ($rl.Count) { [void](Remove-SafeMany $rl); $n = @($rl | Where-Object { -not (Test-Path -LiteralPath $_) }).Count }
}
Say ('File recenti: tolti ' + $n + ' collegamenti dall''elenco.')
$restoMru = 0
foreach ($k in @('HKCU:\Software\Microsoft\Windows\CurrentVersion\Explorer\RunMRU', 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Explorer\TypedPaths')) {
  $it = Get-Item -LiteralPath $k -ErrorAction SilentlyContinue
  if ($it) { foreach ($v in $it.GetValueNames()) { if ($v) { Remove-ItemProperty -LiteralPath $k -Name $v -ErrorAction SilentlyContinue } } }
  # giro 4: "cancellata" solo se non è rimasto niente
  $it = Get-Item -LiteralPath $k -ErrorAction SilentlyContinue
  if ($it) { $restoMru += @($it.GetValueNames() | Where-Object { $_ }).Count }
}
if ($restoMru -gt 0) { Say 'Cronologia di Esegui e della barra di Esplora file: cancellata solo in parte (Windows non mi ha lasciato togliere tutto).' }
else { Say 'Cronologia di Esegui e della barra di Esplora file: cancellata.' }
try { Add-Type -AssemblyName System.Windows.Forms; [System.Windows.Forms.Clipboard]::Clear(); Say 'Appunti: svuotati.' } catch {}
try {
  $null = [Windows.ApplicationModel.DataTransfer.Clipboard, Windows.ApplicationModel.DataTransfer, ContentType = WindowsRuntime]
  if ([Windows.ApplicationModel.DataTransfer.Clipboard]::ClearHistory()) { Say 'Cronologia degli appunti (Win+V): cancellata.' }
} catch {}
`},
}
