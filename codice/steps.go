package main

// I passaggi di pulizia e regolazione: l'elenco con nome, descrizione e script di ognuno.

import (
	"time"

	"tasso/ottimizza"
	"tasso/pulizia"
)

type Step struct {
	ID      string
	Name    string
	Desc    string
	Level   int // nei sorgenti: 1 Normale, 2 Media, 3 Profonda, 4 Eccezionale (0 = solo strumento); all'avvio diventano 2-5 e nasce 1 Classica (steps_extra.go)
	Minutes float64
	Timeout time.Duration
	Script  string
	// Go: il passaggio è fatto in Go invece che con uno script (Script vuoto). log: i messaggi.
	// Il risultato dice se si è saltato o non è riuscito (come quello degli script).
	Go func(log func(string)) psResult
	// SoloAdmin: senza i permessi da amministratore il passaggio non può fare niente di utile
	// (scrive solo in HKLM, riavvia servizi o schede di rete): con Tasso aperto senza permessi
	// eseguiPasso lo salta con la frase dei permessi, senza farlo partire (niente "Fatto" falso,
	// niente file .reg per tornare indietro da una modifica mai fatta).
	SoloAdmin bool
	// Profilo (P14-PS): il passaggio legge o scrive il profilo dell'utente (HKCU, AppData, Documenti,
	// Desktop, credenziali, privacy). Con Tasso aperto con la password di un altro amministratore
	// toccherebbe l'account sbagliato: eseguiPasso lo salta (la logica è P14, lotto B).
	Profilo bool
}

func stepList() []map[string]interface{} {
	out := []map[string]interface{}{}
	for _, s := range allSteps {
		out = append(out, map[string]interface{}{"id": s.ID, "name": s.Name, "desc": s.Desc, "level": s.Level, "minutes": s.Minutes})
	}
	return out
}

const psPrelude = `
$env:PSModulePath = (Join-Path ([Environment]::SystemDirectory) 'WindowsPowerShell\v1.0\Modules') + ';' + (Join-Path ([Environment]::GetFolderPath('ProgramFiles')) 'WindowsPowerShell\Modules')
$ErrorActionPreference = 'SilentlyContinue'
$ProgressPreference = 'SilentlyContinue'
[Console]::OutputEncoding = New-Object System.Text.UTF8Encoding($false)
function Say([string]$m) { [Console]::Out.WriteLine('MSG ' + $m); [Console]::Out.Flush() }
function Freed([long]$b) { [Console]::Out.WriteLine('FREED ' + $b); [Console]::Out.Flush() }
function Fmt([double]$b) {
  # Uguale a fmtBytes di Go (runner.go) e a quello della pagina: KB e MB interi, GB e TB con 1 decimale,
  # Ko/Mo/Go/To in francese, il punto solo in inglese (lingua di Tasso, non il formato di Windows).
  $u = @('KB', 'MB', 'GB', 'TB'); if ($TassoLang -eq 'fr') { $u = @('Ko', 'Mo', 'Go', 'To') }
  $dec = { param([double]$x) $t = ([math]::Floor($x * 10 + 0.5) / 10).ToString('0.0', [Globalization.CultureInfo]::InvariantCulture); if ($TassoLang -ne 'en') { $t = $t.Replace('.', ',') }; return $t }
  if ($b -gt 0 -and $b -lt 1024) { return ('< 1 ' + $u[0]) }
  $k = [math]::Round($b / 1KB, [MidpointRounding]::AwayFromZero); if ($k -lt 1024) { return ([string][long]$k + ' ' + $u[0]) }
  $m = [math]::Round($b / 1MB, [MidpointRounding]::AwayFromZero); if ($m -lt 1024) { return ([string][long]$m + ' ' + $u[1]) }
  if (([math]::Floor($b / 1GB * 10 + 0.5) / 10) -lt 1024) { return ((& $dec ($b / 1GB)) + ' ' + $u[2]) }
  return ((& $dec ($b / 1TB)) + ' ' + $u[3])
}
# Solo i programmi della TUA sessione: con più utenti collegati Tasso non chiude mai quelli degli altri.
$TassoSess = -1; try { $TassoSess = (Get-Process -Id $PID).SessionId } catch {}
function Get-MyProcess([string[]]$Name) { return @(Get-Process -Name $Name -ErrorAction SilentlyContinue | Where-Object { $TassoSess -lt 0 -or $_.SessionId -eq $TassoSess }) }
$TassoInizio = [DateTime]::UtcNow
$TassoLento = $false
function Time-Left {
  # Secondi che restano a questo passaggio prima che Tasso lo fermi ($TassoSecondi lo scrive Tasso).
  if (-not $TassoSecondi) { return 86400 }
  return [math]::Max(0, [double]$TassoSecondi - ([DateTime]::UtcNow - $TassoInizio).TotalSeconds)
}
function Get-Limit([int]$maxSec) {
  # Il tempo massimo per un comando: quello chiesto, ma sempre un po' prima della fine del passaggio.
  $lim = [int](Time-Left) - 20
  if ($maxSec -gt 0 -and $maxSec -lt $lim) { $lim = $maxSec }
  if ($lim -lt 10) { $lim = 10 }
  return $lim
}
function Stop-Tree([int]$id) {
  # Chiude il programma $id e quelli che ha aperto lui (solo il suo albero, niente altro).
  $tk = ''
  if ($TassoSys32) { $tk = Join-Path $TassoSys32 'taskkill.exe' }
  if (-not $tk -or -not [IO.File]::Exists($tk)) { $tk = 'taskkill.exe' }
  try {
    $k = New-Object System.Diagnostics.ProcessStartInfo
    $k.FileName = $tk; $k.Arguments = '/T /F /PID ' + $id; $k.UseShellExecute = $false; $k.CreateNoWindow = $true
    $kp = [System.Diagnostics.Process]::Start($k); [void]$kp.WaitForExit(15000)
  } catch {}
  try { Stop-Process -Id $id -Force -ErrorAction SilentlyContinue } catch {}
}
function Run-Watch([string]$file, [string]$argline, [string]$label = '', [int]$maxSec = 0, [double]$progFrom = 0, [double]$progTo = 1, [switch]$InParte) {
  # Come Run-Hidden, ma legge l'uscita mentre il programma lavora: la percentuale (DISM 37%, SFC,
  # defrag) va nella barra di Tasso e ogni tanto nel registro; se passa il tempo massimo chiude il
  # programma con tutti i suoi figli e restituisce -2 ($TassoLento = $true). -1 = non partito.
  # -InParte (3.3.4): fermarsi per il tempo non è un problema (il resto lo finisce Windows da solo): lo dice chi mi chiama.
  $script:TassoLento = $false
  $lim = Get-Limit $maxSec
  if (-not [IO.Path]::IsPathRooted($file) -and $TassoSys32) { $c = Join-Path $TassoSys32 $file; if ([IO.File]::Exists($c)) { $file = $c } }
  try {
    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = $file
    $psi.Arguments = $argline
    $psi.UseShellExecute = $false
    $psi.CreateNoWindow = $true
    $psi.WindowStyle = [System.Diagnostics.ProcessWindowStyle]::Hidden
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    $psi.RedirectStandardInput = $true
    $p = [System.Diagnostics.Process]::Start($psi)
  } catch { return -1 }
  try { $p.StandardInput.Close() } catch {}  # niente domande: chi chiede una risposta la trova vuota
  $er = $p.StandardError.ReadToEndAsync()
  $sr = $p.StandardOutput
  $buf = New-Object char[] 4096
  $t0 = [DateTime]::UtcNow; $lastSay = $t0; $lastPc = -1; $tail = ''; $eof = $false; $exitAt = $null
  $rd = $sr.ReadAsync($buf, 0, $buf.Length)
  while ($true) {
    if (-not $eof) {
      $got = $false
      try { $got = $rd.Wait(1000) } catch { $eof = $true }
      if ($got) {
        $n = 0; try { $n = [int]$rd.Result } catch { $n = 0 }
        if ($n -le 0) { $eof = $true }
        else {
          # SFC scrive in UTF-16: tolgo gli zeri, restano le cifre.
          $tail = ($tail + [string]::new($buf, 0, $n)).Replace([string][char]0, '')
          if ($tail.Length -gt 600) { $tail = $tail.Substring($tail.Length - 600) }
          $ms = [regex]::Matches($tail, '(\d{1,3})(?:[.,]\d+)?\s?%')
          if ($ms.Count) {
            $pc = [int]$ms[$ms.Count - 1].Groups[1].Value
            if ($pc -ge 0 -and $pc -le 100 -and $pc -ne $lastPc) {
              $lastPc = $pc
              $fr = $progFrom + ($progTo - $progFrom) * $pc / 100
              [Console]::Out.WriteLine('PROG ' + $fr.ToString('0.000', [Globalization.CultureInfo]::InvariantCulture)); [Console]::Out.Flush()
              if ($label -and ([DateTime]::UtcNow - $lastSay).TotalSeconds -ge 60) { $lastSay = [DateTime]::UtcNow; Say ($label + ': ' + $pc + '%') }
            }
          }
          $rd = $sr.ReadAsync($buf, 0, $buf.Length)
        }
      }
    } else { if ($p.WaitForExit(1000)) { break } }
    if (-not $eof -and $p.HasExited) {
      # Finito, ma un programma aperto da lui tiene ancora aperta l'uscita: non lo aspetto.
      if (-not $exitAt) { $exitAt = [DateTime]::UtcNow } elseif (([DateTime]::UtcNow - $exitAt).TotalSeconds -ge 5) { break }
    }
    $el = ([DateTime]::UtcNow - $t0).TotalSeconds
    if ($el -ge $lim) {
      Stop-Tree $p.Id
      $script:TassoLento = $true
      if ($label -and -not $InParte) { Say ('{0}: troppo lento, l''ho fermato dopo {1} minuti e vado avanti.' -f $label, [int][math]::Round($el / 60)); [Console]::Out.WriteLine('SLOW') }
      return -2
    }
    if ($label -and ([DateTime]::UtcNow - $lastSay).TotalSeconds -ge 90) { $lastSay = [DateTime]::UtcNow; Say ('{0}: ancora al lavoro ({1} min, al massimo {2}).' -f $label, [int][math]::Floor($el / 60), [int][math]::Ceiling($lim / 60)) }
  }
  try { return $p.ExitCode } catch { return -1 }
}
function Invoke-Limited([scriptblock]$sb, [int]$maxSec, [string]$label = '', $arg = $null) {
  # Esegue $sb (comandi di Windows che a volte restano appesi: dischi, servizi, punti di ripristino)
  # a parte, con un tempo massimo. Dentro, il valore passato è $A. Restituisce quello che $sb
  # produce, oppure $null se ci metteva troppo ($TassoLento = $true: l'ho lasciato perdere).
  $script:TassoLento = $false
  $lim = Get-Limit $maxSec
  $ps = $null
  try {
    $rs = [runspacefactory]::CreateRunspace()
    $rs.Open()
    $rs.SessionStateProxy.SetVariable('A', $arg)
    $rs.SessionStateProxy.SetVariable('ErrorActionPreference', 'SilentlyContinue')
    $rs.SessionStateProxy.SetVariable('ProgressPreference', 'SilentlyContinue')
    $rs.SessionStateProxy.SetVariable('ConfirmPreference', 'None')
    $ps = [powershell]::Create()
    $ps.Runspace = $rs
    [void]$ps.AddScript($sb.ToString())
    $h = $ps.BeginInvoke()
  } catch { return $null }
  $t0 = [DateTime]::UtcNow; $last = $t0
  while (-not $h.AsyncWaitHandle.WaitOne(1000)) {
    $el = ([DateTime]::UtcNow - $t0).TotalSeconds
    if ($el -ge $lim) {
      $script:TassoLento = $true
      try { [void]$ps.BeginStop($null, $null) } catch {}
      if ($label) { Say ('{0}: troppo lento, l''ho fermato dopo {1} minuti e vado avanti.' -f $label, [int][math]::Round($el / 60)); [Console]::Out.WriteLine('SLOW') }
      return $null
    }
    if ($label -and ([DateTime]::UtcNow - $last).TotalSeconds -ge 90) { $last = [DateTime]::UtcNow; Say ('{0}: ancora al lavoro ({1} min, al massimo {2}).' -f $label, [int][math]::Floor($el / 60), [int][math]::Ceiling($lim / 60)) }
  }
  $r = $null
  try { $r = $ps.EndInvoke($h) } catch {}
  try { $ps.Dispose(); $rs.Dispose() } catch {}
  return ,@($r)
}
function Stop-ServiceLimited([string[]]$names, [int]$sec = 45) {
  # Ferma i servizi aspettando al massimo $sec secondi ciascuno (Stop-Service aspetterebbe per
  # sempre un servizio bloccato). $true = tutti fermi.
  $ok = $true
  foreach ($n in $names) {
    $s = Get-Service -Name $n -ErrorAction SilentlyContinue
    if (-not $s) { continue }
    try {
      if ([string]$s.Status -ne 'Stopped') {
        if ([string]$s.Status -ne 'StopPending') { $s.Stop() }
        $s.WaitForStatus('Stopped', [TimeSpan]::FromSeconds($sec))
      }
    } catch { $ok = $false }
  }
  return $ok
}
function Start-ServiceQuick([string[]]$names, [int]$sec = 20) {
  # Riaccende i servizi senza restare appeso: aspetta al massimo $sec secondi ciascuno.
  foreach ($n in $names) {
    $s = Get-Service -Name $n -ErrorAction SilentlyContinue
    if (-not $s) { continue }
    try { if ([string]$s.Status -eq 'Stopped') { $s.Start() }; $s.WaitForStatus('Running', [TimeSpan]::FromSeconds($sec)) } catch {}
  }
}
function Get-FolderSizeQuick([string]$p, [int]$maxSec = 30) {
  # Come Get-FolderSize ma senza seguire giunzioni e al massimo per $maxSec secondi: -1 = non ha finito.
  if (-not (Test-Path -LiteralPath $p)) { return [long]0 }
  $t0 = [DateTime]::UtcNow; $tot = [long]0
  $st = New-Object System.Collections.Stack
  try { $st.Push((New-Object IO.DirectoryInfo($p))) } catch { return [long]0 }
  while ($st.Count) {
    if (([DateTime]::UtcNow - $t0).TotalSeconds -ge $maxSec) { return [long]-1 }
    $d = $st.Pop()
    try { foreach ($f in $d.EnumerateFiles()) { $tot += $f.Length } } catch {}
    try { foreach ($s in $d.EnumerateDirectories()) { if (-not ($s.Attributes -band [IO.FileAttributes]::ReparsePoint)) { $st.Push($s) } } } catch {}
  }
  return $tot
}
function Wait-Servicing([int]$maxSec = 120) {
  # Se Windows sta installando aggiornamenti (TiWorker), DISM resterebbe ad aspettarlo: aspetto al
  # massimo $maxSec secondi. $true = libero, si può partire.
  # 3.3.4: TiWorker resta acceso qualche minuto anche quando ha finito: conta solo se usa il processore (come wuocc).
  $t0 = [DateTime]::UtcNow; $said = $false
  while ($true) {
    $p1 = @(Get-Process -Name TiWorker -ErrorAction SilentlyContinue)
    if (-not $p1.Count) { return $true }
    $c1 = ($p1 | ForEach-Object { $_.TotalProcessorTime.TotalSeconds } | Measure-Object -Sum).Sum
    Start-Sleep -Seconds 3
    $p2 = @(Get-Process -Name TiWorker -ErrorAction SilentlyContinue)
    if (-not $p2.Count) { return $true }
    $c2 = ($p2 | ForEach-Object { $_.TotalProcessorTime.TotalSeconds } | Measure-Object -Sum).Sum
    if ($c1 -gt 0 -and $c2 -ge $c1 -and ($c2 - $c1) -lt 0.15) { return $true }
    if (([DateTime]::UtcNow - $t0).TotalSeconds -ge $maxSec) { return $false }
    if (-not $said) { Say 'Windows sta installando aggiornamenti: aspetto che finisca (al massimo 2 minuti)...'; $said = $true }
    Start-Sleep -Seconds 2
  }
}
function SteamHtmlCache {
  # La cache del negozio e della comunità di Steam (browser interno): le versioni vecchie la tengono
  # in %LOCALAPPDATA%\Steam\htmlcache, quelle nuove nella cartella di Steam (config\htmlcache).
  # Solo le cartelle di cache: accessi e impostazioni restano.
  $roots = @((Join-Path $env:LOCALAPPDATA 'Steam\htmlcache'))
  # la cartella di Steam che la cancellazione ammette (HKLM): così il conto e la pulizia guardano la stessa
  $sp = $TassoSteam
  if ($sp) { $roots += (Join-Path $sp 'config\htmlcache'); $roots += (Join-Path $sp 'htmlcache') }
  $l = @()
  foreach ($r in $roots) {
    foreach ($b in @($r, (Join-Path $r 'Default'))) {
      foreach ($n in @('Cache', 'Code Cache', 'GPUCache', 'GrShaderCache', 'DawnCache', 'DawnGraphiteCache', 'DawnWebGPUCache')) { $l += (Join-Path $b $n) }
    }
  }
  return @($l | Select-Object -Unique)
}
function Get-FolderSize([string]$p) {
  if (-not (Test-Path -LiteralPath $p)) { return [long]0 }
  $s = (Get-ChildItem -LiteralPath $p -Recurse -Force -File -ErrorAction SilentlyContinue | Measure-Object -Property Length -Sum).Sum
  if ($s) { return [long]$s } else { return [long]0 }
}
function Get-BinItemSize($it) {
  # Peso vero di una voce del Cestino. Per una CARTELLA buttata via lo Shell dice 0 (Size vale solo
  # per i file): allora misuro la cartella $R... dentro $Recycle.Bin. Era il "1 KB" con 381 MB nel Cestino.
  $len = [long]0
  try { $len = [long]$it.Size } catch {}
  # 3.3.5: lo Shell dice il peso in 32 bit: con un file oltre 2 GB viene sbagliato (anche 0 o negativo). Per i
  # file veri lo chiedo a Windows.
  try { $fi = [IO.FileInfo]::new([string]$it.Path); if ($fi.Exists) { $len = [long]$fi.Length } } catch {}
  if ($len -lt 0) { $len = [long]0 }
  # 3.3.3: misura veloce (senza seguire giunzioni, al massimo 60 secondi); -1 = non misurata: resta il valore dello Shell
  # V1 (3.3.3): solo se è una cartella vera (per lo Shell anche uno .zip o un .cab è una "cartella": prima
  # diventava 0 e il Cestino risultava più leggero del vero)
  try { if ($it.IsFolder) { $p = [string]$it.Path; if ($p -and [IO.Directory]::Exists($p)) { $q = Get-FolderSizeQuick $p 60; if ($q -ge 0) { $len = $q } } } } catch {}
  return $len
}
function In-Dir([string]$p, [string]$base) {
  # $p è $base o sta dentro $base (senza badare a maiuscole e minuscole né alla \ finale).
  if (-not $p -or -not $base) { return $false }
  $p = $p.TrimEnd('\'); $base = $base.TrimEnd('\')
  if (-not $p -or -not $base) { return $false }
  return ($p -ieq $base -or $p.StartsWith($base + '\', [StringComparison]::OrdinalIgnoreCase))
}
function Get-SafeRoot([string]$p) {
  # Si svuotano solo cartelle DENTRO quelle che Tasso pulisce davvero (AppData, temporanei, cache di
  # Windows Update, Programmi e ProgramData per le cache dei launcher, C:\AMD, C:\NVIDIA...).
  # Le cartelle vere arrivano da Tasso ($TassoWin, $TassoLocal...), non dalle variabili d'ambiente.
  # Restituisce la "radice fidata" più vicina che contiene $p ('' = non si tocca): sotto la radice
  # niente giunzioni; la radice stessa la controlla Tasso (cancella_sicura.go).
  if ([string]::IsNullOrWhiteSpace($p) -or $p.StartsWith('\\')) { return '' }  # niente \\?\ né cartelle di rete
  try { $full = [IO.Path]::GetFullPath($p).TrimEnd('\') } catch { return '' }
  if ($full.Length -le 3) { return '' }  # mai una radice come C:\
  $deny = @($TassoWin, $TassoProfilo, $TassoPF, $TassoPF86, $TassoPD, $TassoRoaming, $TassoLocal) | Where-Object { $_ } | ForEach-Object { $_.TrimEnd('\') }
  foreach ($d in $deny) { if ($full -ieq $d) { return '' } }
  # "Foglie": si possono svuotare loro stesse (es. la cartella dei temporanei).
  $leaf = @($TassoTempUtente, $TassoTempOriginale)
  if ($TassoWin) { $leaf += @(($TassoWin + '\Temp'), ($TassoWin + '\SoftwareDistribution\Download'), ($TassoWin + '\Minidump'), ($TassoWin + '\LiveKernelReports'), ($TassoWin + '\ServiceProfiles\LocalService\AppData\Local\Temp'), ($TassoWin + '\ServiceProfiles\NetworkService\AppData\Local\Temp')) }
  if ($TassoSysDrive) { $leaf += @(($TassoSysDrive + '\AMD'), ($TassoSysDrive + '\NVIDIA')) }
  # fin331-11: le cache della scheda video dei driver di oggi in AppData\LocalLow (solo queste due, come cancella_sicura.go)
  if ($TassoProfiloVero) { $leaf += @(($TassoProfiloVero + '\AppData\LocalLow\NVIDIA\PerDriverVersion\DXCache'), ($TassoProfiloVero + '\AppData\LocalLow\Intel\ShaderCache')) }
  # "Contenitori": solo le cartelle che ci sono dentro, mai loro.
  $cont = @($TassoLocal, $TassoRoaming, $TassoPD, $TassoPF, $TassoPF86)
  if ($TassoSysDrive) { $cont += ($TassoSysDrive + '\Intel') }
  # Steam può stare su un altro disco (es. D:\Steam): la sua cartella vale come contenitore, mai dentro
  # Windows. Il percorso viene da HKLM (lo scrive l'installatore di Steam da amministratore), non da
  # HKCU che qualunque programma può cambiare, e lì dentro deve esserci steam.exe.
  # 3.3.3: anche la chiave a 64 bit (SOFTWARE\Valve\Steam), nello stesso ordine di steamVero (cancella_sicura.go)
  $st = ''
  foreach ($k in @('HKLM:\SOFTWARE\WOW6432Node\Valve\Steam', 'HKLM:\SOFTWARE\Valve\Steam')) {
    $c = ''; try { $c = [string](Get-ItemProperty -LiteralPath $k -Name InstallPath -ErrorAction Stop).InstallPath } catch {}
    if ($c) { try { $c = [IO.Path]::GetFullPath(($c -replace '/', '\')).TrimEnd('\') } catch { $c = '' } }
    if ($c -and $c.Length -gt 3 -and (Test-Path -LiteralPath (Join-Path $c 'steam.exe') -PathType Leaf)) { $st = $c; break }
  }
  if ($st -and $TassoWin -and (In-Dir $st $TassoWin)) { $st = '' }
  # Mai una cartella che contiene quelle dell'utente o di sistema (es. C:\Users), mai il profilo di un altro utente.
  foreach ($d in $deny) { if ($st -and (In-Dir $d $st)) { $st = '' } }
  if ($st -and $TassoProfilo) { $u = Split-Path $TassoProfilo -Parent; if ((In-Dir $st $u) -and -not (In-Dir $st $TassoProfilo)) { $st = '' } }
  if ($st) { $cont += $st }
  $best = ''
  foreach ($r in $leaf) {
    if (-not $r) { continue }
    $r = ([string]$r).TrimEnd('\'); if ($r.Length -le 3) { continue }
    if ((In-Dir $full $r) -and $r.Length -gt $best.Length) { $best = $r }
  }
  foreach ($r in $cont) {
    if (-not $r) { continue }
    $r = ([string]$r).TrimEnd('\'); if ($r.Length -le 3) { continue }
    if ($full.StartsWith($r + '\', [StringComparison]::OrdinalIgnoreCase) -and $r.Length -gt $best.Length) { $best = $r }
  }
  return $best
}
function Test-SafeTarget([string]$p) { return [bool](Get-SafeRoot $p) }
function Test-NoReparse([string]$p, [string]$root = '') {
  # Le cartelle fra la radice fidata $root (esclusa) e $p (compresa) non devono essere giunzioni o
  # collegamenti: C:\NVIDIA potrebbe puntare a System32, o una cartella in AppData a un'altra cartella
  # del PC. SOPRA la radice invece una giunzione va bene (C:\Users spostato su D:, Steam su un altro
  # disco): lì decide Tasso, che guarda dove porta davvero la radice. Senza $root guarda solo $p.
  # È solo un primo controllo veloce: quello che conta lo rifà Tasso un attimo prima di cancellare.
  try { $cur = [IO.Path]::GetFullPath($p).TrimEnd('\') } catch { return $false }
  $r = ''
  if ($root) { try { $r = [IO.Path]::GetFullPath($root).TrimEnd('\') } catch { return $false } }
  if ($r -and -not (In-Dir $cur $r)) { return $false }
  while ($cur -and -not ($r -and $cur -ieq $r)) {
    try { $a = [IO.File]::GetAttributes($cur) } catch { return $false }
    if ($a -band [IO.FileAttributes]::ReparsePoint) { return $false }
    if (-not $r) { break }
    $up = [IO.Path]::GetDirectoryName($cur)
    if (-not $up -or $up -eq $cur) { break }
    $cur = $up.TrimEnd('\')
  }
  return $true
}
$TassoRifiuto = ''
# giro 3 (G3-01): quello che Tasso.exe ha lasciato (riga "SALTATI a b c"): per l'ultima chiamata e in
# totale da Reset-Rimasti, così una riparazione dice "svuotata" solo se è vero.
$TassoInUso = 0; $TassoProtetti = 0
$TassoTotInUso = 0; $TassoTotProtetti = 0; $TassoTotFermato = $false; $TassoTotRifiuto = ''
function Reset-Rimasti { $script:TassoTotInUso = 0; $script:TassoTotProtetti = 0; $script:TassoTotFermato = $false; $script:TassoTotRifiuto = '' }
function Test-Rimasti { return ($TassoTotInUso -gt 0 -or $TassoTotProtetti -gt 0 -or $TassoTotFermato -or [bool]$TassoTotRifiuto) }
function Say-Rimasti {
  # Il perché di "solo in parte", con parole semplici (una frase per motivo).
  # $tolti: i byte tolti da un passaggio della pulizia sui file di Windows e temporanei. Lì qualche file in uso
  # c'è sempre ed è normale: lo dico così, senza far chiudere programmi o riavviare. Senza (riparazioni,
  # browser, app) resta il consiglio di chiudere il programma e riprovare.
  param([long]$tolti = -1)
  if ($TassoTotRifiuto) { Say ('Una cartella non l''ho toccata (' + $TassoTotRifiuto + ').') }
  if ($TassoTotInUso -gt 0 -and $tolti -ge 0) {
    if ($tolti -lt 1024 -and -not $TassoTotFermato -and -not $TassoTotRifiuto) { Say 'Niente altro da togliere: i file rimasti sono in uso o bloccati da Windows. È normale.' }
    else { Say 'Qualche file è rimasto perché in uso o bloccato da Windows. È normale.' }
  }
  elseif ($TassoTotInUso -gt 0) { Say 'Qualche file era in uso o bloccato da Windows ed è rimasto: chiudi il programma (o riavvia il PC) e riprova.' }
  if ($TassoTotProtetti -gt 0) { Say 'Alcuni file sono rimasti apposta perché protetti (dati personali o salvataggi).' }
  if ($TassoTotFermato) { Say 'Mi sono fermato prima di finire perché ci voleva troppo tempo: riprova per togliere il resto.' }
}
function Invoke-TassoCancella([string[]]$a) {
  # La cancellazione vera la fa Tasso (cancella_sicura.go): apre ogni cartella partendo da quella
  # sopra, già aperta, senza mai seguire giunzioni o collegamenti, e controlla dove si trova davvero.
  # Così un programma che sostituisce una cartella con una giunzione mentre pulisco non mi porta in
  # System32. Restituisce i byte liberati, o $null se Tasso ha rifiutato (non ha toccato niente).
  $script:TassoRifiuto = ''; $script:TassoInUso = 0; $script:TassoProtetti = 0
  if (-not $TassoExe -or -not [IO.File]::Exists($TassoExe)) { $script:TassoRifiuto = 'non trovo Tasso.exe'; $script:TassoTotRifiuto = $script:TassoRifiuto; return $null }
  $out = ''
  try {
    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = $TassoExe
    $psi.Arguments = '--cancella-sicura ' + ((@($a) | ForEach-Object { '"' + ([string]$_).Replace('"', '').TrimEnd('\') + '"' }) -join ' ')
    $psi.UseShellExecute = $false
    $psi.CreateNoWindow = $true
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    # Tasso si ferma da solo un po' prima della fine del passaggio (cartelle con milioni di file) e
    # dice quanto ha liberato fin lì: così il passaggio finisce e lo spazio viene contato.
    $psi.EnvironmentVariables['TASSO_FINE'] = [string][long]([DateTimeOffset]::UtcNow.ToUnixTimeSeconds() + [math]::Max(5, (Time-Left) - 30))
    # La lingua di Tasso: il motivo di un rifiuto finisce dentro un messaggio già tradotto.
    $psi.EnvironmentVariables['TASSO_LINGUA'] = [string]$TassoLang
    $pr = [System.Diagnostics.Process]::Start($psi)
    $er = $pr.StandardError.ReadToEndAsync()
    $out = $pr.StandardOutput.ReadToEnd()
    $pr.WaitForExit()
  } catch { $script:TassoRifiuto = $_.Exception.Message; $script:TassoTotRifiuto = $script:TassoRifiuto; return $null }
  foreach ($l in @($out -split "\r?\n")) {
    if ($l -match '^SALTATI (\d+) (\d+) (\d+)\s*$') {
      $script:TassoInUso = [int]$Matches[1]; $script:TassoProtetti = [int]$Matches[2]
      $script:TassoTotInUso += [int]$Matches[1]; $script:TassoTotProtetti += [int]$Matches[2]
      if ($Matches[3] -ne '0') { $script:TassoTotFermato = $true }
      continue
    }
    if ($l -match '^LIBERATI (\d+)\s*$') { return [long]$Matches[1] }
    if ($l -match '^RIFIUTO (.*)$') { $script:TassoRifiuto = Tr-Rifiuto $Matches[1].Trim(); $script:TassoTotRifiuto = $script:TassoRifiuto; return $null }
  }
  $script:TassoRifiuto = 'nessuna risposta'; $script:TassoTotRifiuto = $script:TassoRifiuto
  return $null
}
function Tr-Rifiuto([string]$m) {
  # F10-3: Tasso.exe dice il motivo in italiano. Qui diventa una frase dello script, che Tasso traduce
  # nella lingua scelta. I modelli sono tra virgolette doppie (così non si traducono) e senza accenti.
  if ($m -match "giunzione") { return 'c''è una giunzione o un collegamento' }
  if ($m -match "fra le cartelle che Tasso pulisce") { return 'non è fra le cartelle che Tasso pulisce' }
  if ($m -match "cartella di sistema") { return 'porta in una cartella di sistema' }
  if ($m -match "altro utente") { return 'porta nella cartella di un altro utente' }
  if ($m -match "disco intero") { return 'porta a un disco intero' }
  if ($m -match "dove si trova davvero") { return 'non so dove si trova davvero la cartella (in rete?)' }
  if ($m -match "dove dovrebbe|dentro la radice|una cartella$") { return 'la cartella non è dove dovrebbe' }
  if ($m -match "^non riesco a") { return 'non riesco ad aprire o leggere una cartella' }
  if ($m -match "percorso non valido|argomenti sbagliati|comando|errore interno") { return 'errore interno di Tasso' }
  return $m
}
function Remove-Safe([string]$p) {
  # Toglie $p (un file, o una cartella con tutto dentro) senza mai seguire collegamenti o giunzioni:
  # un collegamento si toglie lui, mai i file a cui punta. Il lavoro lo fa Tasso (Invoke-TassoCancella).
  if ([string]::IsNullOrWhiteSpace($p)) { return }
  try { $full = [IO.Path]::GetFullPath($p) } catch { return }
  [void](Invoke-TassoCancella @('togli', $full, '0'))
}
function Remove-SafeMany([string[]]$paths) {
  # Come Remove-Safe per tanti file (cache delle icone, file recenti...): restituisce i byte liberati.
  # Pochi alla volta, così la riga di comando di Tasso.exe non diventa troppo lunga.
  $tot = [long]0
  $lista = @($paths | Where-Object { -not [string]::IsNullOrWhiteSpace($_) } | ForEach-Object { try { [IO.Path]::GetFullPath([string]$_) } catch {} })
  $i = 0
  while ($i -lt $lista.Count) {
    $parte = @(); $len = 0
    while ($i -lt $lista.Count -and ($parte.Count -eq 0 -or $len -lt 20000)) { $parte += $lista[$i]; $len += $lista[$i].Length + 3; $i++ }
    $r = Invoke-TassoCancella (@('togli-tanti', '0') + $parte)
    if ($null -ne $r) { $tot += [long]$r }
  }
  return $tot
}
function Invoke-TassoFile([string]$cmd, [string[]]$coppie) {
  # Copie e spostamenti nelle cartelle dell'utente li fa Tasso (file_sicuro.go): parte dal profilo vero
  # e non segue mai giunzioni o collegamenti, anche se un programma cambia una cartella mentre lavoro.
  # $coppie = da, a, da, a... (per 'togli' solo i percorsi). Restituisce i percorsi riusciti.
  $ok = New-Object System.Collections.ArrayList
  $script:TassoFileFuori = $false  # un percorso rifiutato perché in rete o fuori dal profilo (Msg-Fuori)
  if (-not $TassoExe -or -not [IO.File]::Exists($TassoExe)) { return @() }
  $passo = 2; if ($cmd -eq 'togli') { $passo = 1 }
  $i = 0
  while ($i + $passo - 1 -lt $coppie.Count) {
    $parte = @(); $len = 0
    while ($i + $passo - 1 -lt $coppie.Count -and ($parte.Count -eq 0 -or $len -lt 20000)) { for ($k = 0; $k -lt $passo; $k++) { $parte += [string]$coppie[$i + $k]; $len += ([string]$coppie[$i + $k]).Length + 3 }; $i += $passo }
    try {
      $psi = New-Object System.Diagnostics.ProcessStartInfo
      $psi.FileName = $TassoExe
      $psi.Arguments = '--file-sicuro ' + $cmd + ' ' + ((@($parte) | ForEach-Object { '"' + ([string]$_).Replace('"', '').TrimEnd([char]92) + '"' }) -join ' ')
      $psi.UseShellExecute = $false
      $psi.CreateNoWindow = $true
      $psi.RedirectStandardOutput = $true
      $psi.RedirectStandardError = $true
      $pr = [System.Diagnostics.Process]::Start($psi)
      $er = $pr.StandardError.ReadToEndAsync()
      $out = $pr.StandardOutput.ReadToEnd()
      $pr.WaitForExit()
      foreach ($l in @($out -split "\r?\n")) { if ($l -match '^OK (.+)$') { [void]$ok.Add($Matches[1].Trim()) } elseif ($l -match '^NO .+ percorso non ammesso\s*$') { $script:TassoFileFuori = $true } }
    } catch {}
  }
  return @($ok)
}
function Msg-Fuori([string]$p) {
  # Il motivo vero quando Tasso non sposta per sicurezza (AppData in rete con il reindirizzamento delle cartelle).
  return ('Questo elemento è in una cartella di rete o fuori dal tuo profilo (cartelle gestite dall''ufficio): per sicurezza Tasso non lo sposta. Chiedi al tuo tecnico, oppure rinominalo tu: ' + $p)
}
function Copy-Safe([string]$from, [string]$to) { return [bool]@(Invoke-TassoFile 'copia' @($from, $to)).Count }
function Move-Safe([string]$from, [string]$to) { return [bool]@(Invoke-TassoFile 'sposta' @($from, $to)).Count }
function Rename-Safe([string]$p, [string]$newName) {
  # Come Rename-Item, ma senza seguire giunzioni (la cartella che lo contiene si apre una volta sola).
  if (-not $newName -or $newName -match '[\\/:]') { return $false }
  try { $full = [IO.Path]::GetFullPath($p).TrimEnd('\') } catch { return $false }
  return (Move-Safe $full (Join-Path (Split-Path $full -Parent) $newName))
}
function New-TassoTmp([string]$ext) {
  # Un file temporaneo nella cartella di Tasso in Programmi (scrivono solo gli amministratori).
  if (-not $TassoTmp -or -not [IO.Directory]::Exists($TassoTmp)) { return '' }
  return (Join-Path $TassoTmp ('copia-' + [guid]::NewGuid().ToString('N') + $ext))
}
function Save-TassoText([string]$to, [string[]]$lines, $enc) {
  # Scrive un file di testo nelle cartelle dell'utente: prima nella cartella temporanea di Tasso, poi lo
  # copia Tasso (Copy-Safe). $true se c'è.
  $s = New-TassoTmp '.tmp'
  if (-not $s) { return $false }
  if (-not $enc) { $enc = New-Object System.Text.UTF8Encoding($true) }
  $ok = $false
  try { [IO.File]::WriteAllLines($s, [string[]]$lines, $enc); $ok = Copy-Safe $s $to } catch {}
  Remove-Item -LiteralPath $s -Force -ErrorAction SilentlyContinue
  return $ok
}
function Save-TassoCopy([string]$staged, [string]$name, [string]$sub = 'backup-registro') {
  # Mette nella cartella di Tasso in AppData ($sub) il file preparato nella cartella temporanea di
  # Tasso. Restituisce il percorso finale, o '' se non è riuscito.
  if (-not $TassoLocal -or -not $name -or $name -match '[\\/:]') { return '' }
  $to = Join-Path $TassoLocal ('Tasso\' + $sub + '\' + $name)
  if (Copy-Safe $staged $to) { return $to }
  return ''
}
function Get-Winget {
  # winget vero: quello del pacchetto Microsoft "Programma di installazione app", in
  # Programmi\WindowsApps (scrivibile solo da Windows). Mai quello trovato nel PATH: il suo alias
  # sta in AppData\Local\Microsoft\WindowsApps, dove può scrivere qualunque programma dell'utente,
  # e Tasso lo farebbe partire da amministratore. '' se non c'è.
  if (-not $TassoPF) { return '' }
  $base = (Join-Path $TassoPF 'WindowsApps').TrimEnd('\') + '\'
  $pk = @(Get-AppxPackage -Name 'Microsoft.DesktopAppInstaller' -ErrorAction SilentlyContinue)
  if (-not $pk.Count) { $pk = @(Get-AppxPackage -AllUsers -Name 'Microsoft.DesktopAppInstaller' -ErrorAction SilentlyContinue) }
  foreach ($x in @($pk | Where-Object { $_.PublisherId -eq '8wekyb3d8bbwe' -and $_.InstallLocation } | Sort-Object { try { [version]$_.Version } catch { [version]'0.0' } } -Descending)) {
    try { $exe = [IO.Path]::GetFullPath((Join-Path ([string]$x.InstallLocation) 'winget.exe')) } catch { continue }
    if (-not $exe.StartsWith($base, [StringComparison]::OrdinalIgnoreCase)) { continue }
    if ([IO.File]::Exists($exe)) { return $exe }
  }
  return ''
}
function On-Battery {
  # Chiedo a Windows se il caricatore è attaccato (Offline = a batteria). Un PC fisso risponde Online.
  try { Add-Type -AssemblyName System.Windows.Forms -ErrorAction Stop; return ([string][System.Windows.Forms.SystemInformation]::PowerStatus.PowerLineStatus -eq 'Offline') } catch { return $false }
}
function Set-OverlayAltroLato([string]$lato, [string]$g) {
  # 3.3.5: Windows ricorda la modalità di alimentazione separata per caricatore (AC) e batteria (DC), ma powercfg
  # cambia solo quella di adesso: tolta la spina prima di tornare a Normale, a corrente restava il massimo.
  # Su Windows 11 rimetto anche l'altro lato; dove non si può lo segno, e lo rimette Tasso quando la corrente
  # cambia (alimentazione_sospesa.go).
  if ($g -notmatch '^[0-9a-fA-F-]{36}$' -or $lato -notin @('AC', 'DC')) { return }
  $k = 'HKCU:\Software\Tasso'; $n = 'AlimentazioneDaRimettere' + $lato
  # quel lato è già com'era (valore mancante = Bilanciata): niente da fare e niente segno
  $vn = 'ActiveOverlay' + $(if ($lato -eq 'AC') { 'Ac' } else { 'Dc' }) + 'PowerScheme'
  $ora = [string](Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control\Power\User\PowerSchemes' -Name $vn -ErrorAction SilentlyContinue).$vn
  if (-not $ora) { $ora = '00000000-0000-0000-0000-000000000000' }
  if ($ora -ieq $g) { Remove-ItemProperty -Path $k -Name $n -ErrorAction SilentlyContinue; return }
  try {
    if (-not ('TassoAlim.Lato' -as [type])) {
      Add-Type -Namespace TassoAlim -Name Lato -ErrorAction Stop -MemberDefinition '[DllImport("powrprof.dll")] public static extern uint PowerSetUserConfiguredACPowerMode(ref Guid g); [DllImport("powrprof.dll")] public static extern uint PowerSetUserConfiguredDCPowerMode(ref Guid g);' | Out-Null
    }
    $x = [Guid]$g; $r = 1
    if ($lato -eq 'AC') { $r = [TassoAlim.Lato]::PowerSetUserConfiguredACPowerMode([ref]$x) } else { $r = [TassoAlim.Lato]::PowerSetUserConfiguredDCPowerMode([ref]$x) }
    if ($r -eq 0) { Remove-ItemProperty -Path $k -Name $n -ErrorAction SilentlyContinue; return }
  } catch {}
  # insieme segno il valore di adesso: se poi è cambiato l'hai scelto tu, e non lo tocco
  try { if (-not (Test-Path -LiteralPath $k)) { New-Item -Path $k -Force | Out-Null }; New-ItemProperty -Path $k -Name ('AlimentazioneVista' + $lato) -Value $ora -PropertyType String -Force -ErrorAction Stop | Out-Null; New-ItemProperty -Path $k -Name $n -Value $g -PropertyType String -Force -ErrorAction Stop | Out-Null } catch {}
}
function Get-OverlayVero([string]$lato, [string]$letto) {
  # Il valore di quel lato: se è ancora da rimettere (vedi sopra) vale quello, non il massimo lasciato lì.
  try { $s = [string](Get-ItemProperty -Path 'HKCU:\Software\Tasso' -Name ('AlimentazioneDaRimettere' + $lato) -ErrorAction Stop).('AlimentazioneDaRimettere' + $lato); if ($s -match '^[0-9a-fA-F-]{36}$') {
    # 3.3.5: se quel lato non è più come l'aveva lasciato Tasso, l'hai scelto tu: vale quello di adesso
    $v = [string](Get-ItemProperty -Path 'HKCU:\Software\Tasso' -Name ('AlimentazioneVista' + $lato) -ErrorAction SilentlyContinue).('AlimentazioneVista' + $lato)
    $l = $letto; if (-not $l) { $l = '00000000-0000-0000-0000-000000000000' }
    if ($v -and $v -ine $l) { return $letto }
    return $s
  } } catch {}
  return $letto
}
function Skip-AutoOnBattery {
  # Nella pulizia programmata i lavori lunghi non partono a batteria: meglio non scaricare il portatile.
  if ($TassoAuto -and (On-Battery)) { Say 'Il portatile va a batteria: questo lavoro lungo lo salto, lo faccio la prossima volta con il caricatore attaccato.'; [Console]::Out.WriteLine('SKIPPED'); return $true }  # G6-3: niente spunta verde
  return $false
}
function Remove-Old([string]$p, [datetime]$limit) {
  # Come Remove-Safe, ma dentro le cartelle toglie solo i file vecchi (modificati e creati prima di
  # $limit): una cartella con file nuovi resta, una cartella vuota va via solo se creata da tempo.
  if ([string]::IsNullOrWhiteSpace($p)) { return }
  try { $full = [IO.Path]::GetFullPath($p) } catch { return }
  $h = [math]::Max(0.001, ((Get-Date) - $limit).TotalHours)
  [void](Invoke-TassoCancella @('togli', $full, ([string]$h)))
}
function Clear-Folder([string]$p, [double]$minAgeHours = 0) {
  # Svuota la cartella $p (lei resta). Restituisce i byte liberati. Se non la tocco, in $TassoRifiuto
  # c'è il perché (vuoto = tutto normale, anche se non c'era niente da togliere).
  $script:TassoRifiuto = ''
  $root = Get-SafeRoot $p
  if (-not $root) { $script:TassoRifiuto = 'non è fra le cartelle che Tasso pulisce'; $script:TassoTotRifiuto = $script:TassoRifiuto; return [long]0 }
  $full = [IO.Path]::GetFullPath($p).TrimEnd('\')
  if (-not (Test-Path -LiteralPath $full)) { return [long]0 }
  if (-not (Test-NoReparse $full $root)) { $script:TassoRifiuto = 'c''è una giunzione o un collegamento'; $script:TassoTotRifiuto = $script:TassoRifiuto; return [long]0 }  # finirei nella cartella a cui punta
  if ($minAgeHours -lt 0) { $minAgeHours = 0 }
  $r = Invoke-TassoCancella @('svuota', $root, $full, ([string]$minAgeHours))
  if ($null -eq $r) { return [long]0 }
  return [long]$r
}
function Clear-FolderIntera([string]$p) {
  # giro 3 (G3-01): solo per le riparazioni esplicite. Svuota TUTTA la cartella del browser interno di
  # un'app (Steam, nuovo Teams), come nella 3.3.1. Tasso.exe accetta solo le sue cartelle precise
  # (pulizia.RiparazioniIntere e RiparazioniSteam) e rifiuta tutto il resto.
  # giro 4 (G4-01): se non la tocco lo dico sempre (motivo in $TassoRifiuto e $TassoTotRifiuto), così
  # Test-Rimasti è vero e il passo non dice "svuotata" (cartella in rete, percorso che non si legge).
  $script:TassoRifiuto = ''
  if ([string]::IsNullOrWhiteSpace($p)) { return [long]0 }
  if ($p.StartsWith('\\')) { $script:TassoRifiuto = 'non so dove si trova davvero la cartella (in rete?)'; $script:TassoTotRifiuto = $script:TassoRifiuto; return [long]0 }
  try { $full = [IO.Path]::GetFullPath($p).TrimEnd('\') } catch { $script:TassoRifiuto = 'la cartella non è dove dovrebbe'; $script:TassoTotRifiuto = $script:TassoRifiuto; return [long]0 }
  if ($full.StartsWith('\\')) { $script:TassoRifiuto = 'non so dove si trova davvero la cartella (in rete?)'; $script:TassoTotRifiuto = $script:TassoRifiuto; return [long]0 }
  if (-not (Test-Path -LiteralPath $full -PathType Container)) { return [long]0 }
  $r = Invoke-TassoCancella @('svuota-intera', $full)
  if ($null -eq $r) { return [long]0 }
  return [long]$r
}
function Run-Hidden([string]$file, [string]$argline) {
  # Nessuna finestra: processo senza console, output letto in background per non bloccarsi.
  try {
    if ($file -notmatch '[\\/:]') {
      # nome nudo (dism, sfc…): sempre quello di System32, mai uno messo nella cartella di lavoro
      $c = Join-Path ([Environment]::SystemDirectory) $file
      if ($c -notmatch '\.[A-Za-z]{3}$') { $c += '.exe' }
      if (Test-Path -LiteralPath $c) { $file = $c }
    }
    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = $file
    $psi.Arguments = $argline
    $psi.UseShellExecute = $false
    $psi.CreateNoWindow = $true
    $psi.WindowStyle = [System.Diagnostics.ProcessWindowStyle]::Hidden
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    $script:RunHiddenOut = ''
    $p = [System.Diagnostics.Process]::Start($psi)
    $o = $p.StandardOutput.ReadToEndAsync()
    $e = $p.StandardError.ReadToEndAsync()
    # Mai per sempre: al massimo fino a poco prima della fine del passaggio, poi chiudo lui e i suoi figli.
    $script:TassoLento = $false
    if (-not $p.WaitForExit((Get-Limit 0) * 1000)) { Stop-Tree $p.Id; $script:TassoLento = $true; return -2 }
    # 3.3.2: l'uscita del programma resta a disposizione dello script (le ultime righe di winget vanno nel registro)
    try { if ($o.Wait(3000)) { $script:RunHiddenOut = [string]$o.Result }; if ($e.Wait(1000)) { $script:RunHiddenOut += [Environment]::NewLine + [string]$e.Result } } catch {}
    return $p.ExitCode
  } catch { return -1 }
}
function Get-DownloadsPath {
  try { $p = (New-Object -ComObject Shell.Application).Namespace('shell:Downloads').Self.Path; if ($p -and (Test-Path -LiteralPath $p)) { return $p } } catch {}
  return (Join-Path $env:USERPROFILE 'Downloads')
}
function Get-DownloadsSicura {
  # Download per gli script che SPOSTANO file da amministratore: solo dentro il profilo vero
  # (preso da HKLM, non cambiabile da un programma normale) e senza collegamenti fino al profilo.
  # '' = non si tocca.
  $prof = [string]$TassoProfiloVero
  if (-not $prof) { return '' }
  try { $dl = [IO.Path]::GetFullPath([string](Get-DownloadsPath)).TrimEnd('\'); $prof = [IO.Path]::GetFullPath($prof).TrimEnd('\') } catch { return '' }
  if (-not (In-Dir $dl $prof) -or ($dl -ieq $prof)) { return '' }
  if (-not (Test-Path -LiteralPath $dl -PathType Container)) { return '' }
  if (-not (Test-NoReparse $dl $prof)) { return '' }
  return $dl
}
function Test-DownloadsSposta([string]$from, [string]$destDir, [string]$dl) {
  # Il file da spostare e la cartella di arrivo sono veri (niente giunzioni né collegamenti) e stanno
  # dentro Download: il file direttamente in Download, la cartella subito sotto.
  try { $f = [IO.Path]::GetFullPath($from); $d = [IO.Path]::GetFullPath($destDir).TrimEnd('\') } catch { return $false }
  if (-not ([IO.Path]::GetDirectoryName($f) -ieq $dl) -or -not ([IO.Path]::GetDirectoryName($d) -ieq $dl)) { return $false }
  return (Test-NoReparse $f $dl) -and (Test-NoReparse $d $dl)
}
function Test-NoLink([string]$p, [string]$root) {
  # Come Test-NoReparse (da $root esclusa fino a $p), ma accetta i segnaposto di OneDrive (cartelle e
  # file "solo online", che hanno un punto di analisi ma non portano altrove): Documenti spostato in
  # OneDrive è normale. Rifiuta giunzioni, collegamenti simbolici e punti di montaggio.
  try { $cur = [IO.Path]::GetFullPath($p).TrimEnd('\'); $r = [IO.Path]::GetFullPath($root).TrimEnd('\') } catch { return $false }
  if (-not $r -or -not (In-Dir $cur $r)) { return $false }
  while ($cur -and -not ($cur -ieq $r)) {
    try { $a = [IO.File]::GetAttributes($cur) } catch { return $false }
    if ($a -band [IO.FileAttributes]::ReparsePoint) {
      $lt = 'sconosciuto'; try { $lt = [string](Get-Item -LiteralPath $cur -Force -ErrorAction Stop).LinkType } catch {}
      if ($lt) { return $false }
    }
    $up = [IO.Path]::GetDirectoryName($cur)
    if (-not $up -or $up -eq $cur) { return $false }
    $cur = $up.TrimEnd('\')
  }
  return $true
}
function Get-DocumentiSicura {
  # Documenti come cartella di ARRIVO per gli script che spostano file da amministratore (allegati di
  # Outlook, collegamenti rotti): come per Download, solo dentro il profilo vero (preso da HKLM; da HKCU
  # un programma qualsiasi la può far puntare a una cartella di Windows) e senza collegamenti fino al
  # profilo. '' = non si sposta niente.
  $prof = [string]$TassoProfiloVero
  if (-not $prof) { return '' }
  try { $doc = [IO.Path]::GetFullPath([string][Environment]::GetFolderPath('MyDocuments')).TrimEnd('\'); $prof = [IO.Path]::GetFullPath($prof).TrimEnd('\') } catch { return '' }
  if (-not (In-Dir $doc $prof) -or ($doc -ieq $prof)) { return '' }
  if (-not (Test-Path -LiteralPath $doc -PathType Container)) { return '' }
  if (-not (Test-NoLink $doc $prof)) { return '' }
  return $doc
}
function New-CartellaSicura([string]$base, [string]$rel) {
  # Crea $base\$rel un pezzo alla volta: ogni pezzo che c'è già deve essere una cartella vera (niente
  # giunzioni o collegamenti), così non creo niente fuori da $base. Restituisce il percorso, o ''.
  $cur = $base
  foreach ($n in @($rel -split '\\' | Where-Object { $_ })) {
    if ($n -eq '.' -or $n -eq '..') { return '' }
    $cur = Join-Path $cur $n
    if (Test-Path -LiteralPath $cur) {
      if (-not (Test-Path -LiteralPath $cur -PathType Container) -or -not (Test-NoLink $cur $base)) { return '' }
    } else {
      try { [void][IO.Directory]::CreateDirectory($cur) } catch { return '' }
      if (-not (Test-NoLink $cur $base)) { return '' }
    }
  }
  return $cur
}
function Test-StartupOn([string]$key, [string]$name) {
  # StartupApproved: primo byte dispari = disattivato (come in Gestione attività).
  try {
    $v = (Get-ItemProperty -LiteralPath $key -Name $name -ErrorAction Stop).$name
    if ($v -and $v.Length -gt 0 -and (([int]$v[0]) -band 1) -eq 1) { return $false }
  } catch {}
  return $true
}
function Get-TassoStartup {
  # Le stesse fonti di Gestione attività > App di avvio: chiavi Run, cartelle Esecuzione automatica
  # e app dello Store con avvio automatico (ChatGPT, Teams, Xbox, Collegamento al telefono...).
  $out = New-Object System.Collections.ArrayList
  $src = @(
    @{ scope = 'hkcu';   run = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run';             ap = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run' },
    @{ scope = 'hklm';   run = 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Run';             ap = 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run' },
    @{ scope = 'hklm32'; run = 'HKLM:\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Run'; ap = 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run32' }
  )
  foreach ($s in $src) {
    $k = Get-Item -LiteralPath $s.run -ErrorAction SilentlyContinue
    if (-not $k) { continue }
    foreach ($n in $k.GetValueNames()) {
      if (-not $n) { continue }
      $cmd = [string]$k.GetValue($n)
      if (-not $cmd.Trim()) { continue }
      [void]$out.Add([ordered]@{ scope = $s.scope; name = $n; key = $n; cmd = $cmd; enabled = (Test-StartupOn $s.ap $n) })
    }
  }
  $folders = @(
    @{ scope = 'fu'; p = [Environment]::GetFolderPath('Startup');       ap = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\StartupFolder' },
    @{ scope = 'fc'; p = [Environment]::GetFolderPath('CommonStartup'); ap = 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\StartupFolder' }
  )
  foreach ($f in $folders) {
    if (-not $f.p -or -not (Test-Path -LiteralPath $f.p)) { continue }
    Get-ChildItem -LiteralPath $f.p -File -ErrorAction SilentlyContinue | Where-Object { $_.Name -ne 'desktop.ini' } | ForEach-Object {
      [void]$out.Add([ordered]@{ scope = $f.scope; name = $_.BaseName; key = $_.Name; cmd = $_.FullName; enabled = (Test-StartupOn $f.ap $_.Name) })
    }
  }
  # App dello Store: l'avvio automatico è dichiarato nel manifesto (StartupTask), lo stato è nel registro.
  $sad = 'HKCU:\Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppModel\SystemAppData'
  $names = @{}
  try { foreach ($a in @(Get-StartApps)) { $id = [string]$a.AppID; if ($id -match '^([^!]+)!(.+)$' -and -not $names.ContainsKey($id)) { $names[$id] = [string]$a.Name } } } catch {}
  foreach ($p in @(Get-AppxPackage -ErrorAction SilentlyContinue)) {
    if ($p.IsFramework -or -not $p.InstallLocation) { continue }
    $man = Join-Path $p.InstallLocation 'AppxManifest.xml'
    try { $raw = [IO.File]::ReadAllText($man) } catch { continue }
    if ($raw.IndexOf('StartupTask', [StringComparison]::OrdinalIgnoreCase) -lt 0) { continue }
    try { $x = [xml]$raw } catch { continue }
    foreach ($t in @($x.SelectNodes("//*[local-name()='StartupTask']"))) {
      $tid = [string]$t.GetAttribute('TaskId')
      if (-not $tid) { continue }
      $app = $t; while ($app -and $app.LocalName -ne 'Application') { $app = $app.ParentNode }
      $appId = ''; if ($app) { $appId = [string]$app.GetAttribute('Id') }
      $disp = $names[$p.PackageFamilyName + '!' + $appId]
      if (-not $disp) { $dn = [string]$t.GetAttribute('DisplayName'); if ($dn -and $dn -notmatch '^ms-resource:') { $disp = $dn } }
      if (-not $disp) { $disp = ($p.Name -split '\.')[-1] }
      $on = ([string]$t.GetAttribute('Enabled') -eq 'true')
      try { $st = (Get-ItemProperty -LiteralPath (Join-Path (Join-Path $sad $p.PackageFamilyName) $tid) -Name State -ErrorAction Stop).State; $on = ($st -eq 2 -or $st -eq 4) } catch {}
      # Logo dell'app: il file vero ha un suffisso di grandezza (es. .targetsize-48.png o .scale-200.png).
      $logo = ''
      try {
        $ve = @($app.SelectNodes("*[local-name()='VisualElements']"))[0]
        $rel = [string]$ve.GetAttribute('Square44x44Logo'); if (-not $rel) { $rel = [string]$ve.GetAttribute('Square150x150Logo') }
        if ($rel) {
          $full = Join-Path $p.InstallLocation $rel
          if (Test-Path -LiteralPath $full) { $logo = $full } else {
            $dir = Split-Path $full -Parent; $bn = [IO.Path]::GetFileNameWithoutExtension($full)
            $c = @(Get-ChildItem -LiteralPath $dir -Filter ($bn + '*.png') -ErrorAction SilentlyContinue | Sort-Object { if ($_.Name -match 'targetsize-48(_|\.)') { 0 } elseif ($_.Name -match 'scale-200') { 1 } elseif ($_.Name -match 'targetsize-32') { 2 } else { 3 } }, Length)
            if ($c.Count) { $logo = $c[0].FullName }
          }
        }
      } catch {}
      [void]$out.Add([ordered]@{ scope = 'appx'; name = $disp; key = ($p.PackageFamilyName + '\' + $tid); cmd = ('App di Windows: ' + $p.Name); enabled = $on; icon = $logo })
    }
  }
  return $out.ToArray()
}
function Test-PcGestito {
  # PC dell'azienda (in un dominio o iscritto a Intune/MDM): i servizi spenti li ha spenti l'assistenza
  # apposta (regole di sicurezza), quindi Tasso non li riaccende.
  try { if ((Get-CimInstance Win32_ComputerSystem -ErrorAction Stop).PartOfDomain) { return $true } } catch {}
  return [bool](@(Get-ChildItem -LiteralPath 'HKLM:\SOFTWARE\Microsoft\Enrollments' -ErrorAction SilentlyContinue | Where-Object { [string](Get-ItemProperty -LiteralPath $_.PSPath -Name ProviderID -ErrorAction SilentlyContinue).ProviderID -eq 'MS DM Server' }).Count)
}
function Ensure-RestorePoint([string]$desc) {
  # $true se c'è un punto di ripristino di meno di 24 ore fa (Windows non ne fa due nello stesso giorno),
  # altrimenti provo a crearlo (al massimo 5 minuti). Non accende "Protezione sistema" da solo.
  $recent = {
    $last = @(Get-ComputerRestorePoint -ErrorAction SilentlyContinue | Sort-Object SequenceNumber)
    if (-not $last.Count) { return $null }
    try { return [Management.ManagementDateTimeConverter]::ToDateTime([string]$last[-1].CreationTime) } catch { return $null }
  }
  $w = & $recent
  if ($w -and $w -gt (Get-Date).AddHours(-24)) { Say ('Punto di ripristino: uso quello del ' + $w.ToString('dd/MM HH:mm') + '.'); return $true }
  $cp = Invoke-Limited { try { Checkpoint-Computer -Description $A -RestorePointType MODIFY_SETTINGS -ErrorAction Stop; 'ok' } catch { 'ERR' } } 300 'Punto di ripristino' $desc
  $w = & $recent
  if ($w -and $w -gt (Get-Date).AddHours(-1)) { Say 'Punto di ripristino creato.'; return $true }
  return $false
}
$GpuCaches = @(
  (Join-Path $env:LOCALAPPDATA 'D3DSCache'),
  (Join-Path $env:LOCALAPPDATA 'NVIDIA\DXCache'),
  (Join-Path $env:LOCALAPPDATA 'NVIDIA\GLCache'),
  (Join-Path $env:ProgramData 'NVIDIA Corporation\NV_Cache'),
  (Join-Path $env:LOCALAPPDATA 'AMD\DxCache'),
  (Join-Path $env:LOCALAPPDATA 'AMD\DxcCache'),
  (Join-Path $env:LOCALAPPDATA 'AMD\GLCache'),
  (Join-Path $env:LOCALAPPDATA 'AMD\VkCache'),
  (Join-Path $env:LOCALAPPDATA 'Intel\ShaderCache'),
  # driver di oggi: NVIDIA e Intel tengono la cache in AppData\LocalLow (le cartelle in Local restano per i driver vecchi)
  # (dal profilo vero, come Get-SafeRoot e cancella_sicura.go: fin331-11)
  (Join-Path $(if ($TassoProfiloVero) { $TassoProfiloVero } else { Split-Path (Split-Path $env:LOCALAPPDATA) }) 'AppData\LocalLow\NVIDIA\PerDriverVersion\DXCache'),
  (Join-Path $(if ($TassoProfiloVero) { $TassoProfiloVero } else { Split-Path (Split-Path $env:LOCALAPPDATA) }) 'AppData\LocalLow\Intel\ShaderCache')
)
`

// psBrowserRoots: le cartelle dei browser e le sole sottocartelle di cache che si svuotano (in
// pulizia/pulizia.go, così i test che le controllano girano anche su Linux).
const psBrowserRoots = pulizia.PSBrowserRoots

// psAppCaches: le cache delle app (passaggio app_cache e anteprima "Da liberare": la stessa lista).
// Solo cartelle di cache: accessi, chat e impostazioni restano.
const psAppCaches = `
function Get-WebViewCaches([string]$ebw) {
  # Le app fatte con WebView2 (il nuovo Teams): solo Cache, Code Cache e GPUCache di ogni profilo.
  $l = @()
  if (-not (Test-Path -LiteralPath $ebw)) { return $l }
  foreach ($d in @(Get-ChildItem -LiteralPath $ebw -Directory -Force -ErrorAction SilentlyContinue)) {
    if ($d.Attributes -band [IO.FileAttributes]::ReparsePoint) { continue }
    foreach ($n in @('Cache', 'Code Cache', 'GPUCache')) { $l += (Join-Path $d.FullName $n) }
  }
  return $l
}
$AppCaches = @(
  @{ Label = 'Discord';    Proc = 'Discord';           Paths = @((Join-Path $env:APPDATA 'discord\Cache'), (Join-Path $env:APPDATA 'discord\Code Cache'), (Join-Path $env:APPDATA 'discord\GPUCache')) },
  @{ Label = 'Discord PTB'; Proc = 'DiscordPTB';       Paths = @((Join-Path $env:APPDATA 'discordptb\Cache'), (Join-Path $env:APPDATA 'discordptb\Code Cache'), (Join-Path $env:APPDATA 'discordptb\GPUCache')) },
  @{ Label = 'Discord Canary'; Proc = 'DiscordCanary'; Paths = @((Join-Path $env:APPDATA 'discordcanary\Cache'), (Join-Path $env:APPDATA 'discordcanary\Code Cache'), (Join-Path $env:APPDATA 'discordcanary\GPUCache')) },
  @{ Label = 'Steam';      Proc = @('steam', 'steamwebhelper'); Paths = @(SteamHtmlCache) },
  @{ Label = 'Teams';      Proc = 'Teams';             Paths = @((Join-Path $env:APPDATA 'Microsoft\Teams\Cache'), (Join-Path $env:APPDATA 'Microsoft\Teams\Code Cache'), (Join-Path $env:APPDATA 'Microsoft\Teams\GPUCache')) },
  @{ Label = 'Teams';      Proc = @('ms-teams', 'msteams'); Paths = @(Get-WebViewCaches (Join-Path $env:LOCALAPPDATA 'Packages\MSTeams_8wekyb3d8bbwe\LocalCache\Microsoft\MSTeams\EBWebView')) },
  @{ Label = 'Slack';      Proc = 'slack';             Paths = @((Join-Path $env:APPDATA 'Slack\Cache'), (Join-Path $env:APPDATA 'Slack\Code Cache'), (Join-Path $env:APPDATA 'Slack\GPUCache')) },
  @{ Label = 'Epic Games'; Proc = 'EpicGamesLauncher'; Paths = @((Join-Path $env:LOCALAPPDATA 'EpicGamesLauncher\Saved\webcache'), (Join-Path $env:LOCALAPPDATA 'EpicGamesLauncher\Saved\webcache_4147'), (Join-Path $env:LOCALAPPDATA 'EpicGamesLauncher\Saved\webcache_4430')) }
)
`

const windowsUpdateScript = `
# Windows Update a volte resta appeso per ore (ricerca che non finisce, download fermo). Lo faccio
# lavorare a parte e guardo da qui: ogni fase ha un tempo massimo; se lo supera la lascio perdere
# (Windows Update la può finire da solo più tardi) e la pulizia va avanti.
$wuSt = [hashtable]::Synchronized(@{ Fase = 'cerca'; Da = [DateTime]::UtcNow; Fine = $false; Fatti = 0; Rb = $false })
$wuLim = @{ cerca = 900; scarica = 1500; installa = 2100 }
$wuNomi = @{ cerca = 'ricerca degli aggiornamenti'; scarica = 'download'; installa = 'installazione' }
$wuProg = @{ cerca = 0.02; scarica = 0.05; installa = 0.4 }
$wuRs = $null; $wuPs = $null; $wuH = $null
try {
  $wuRs = [runspacefactory]::CreateRunspace()
  $wuRs.ApartmentState = [Threading.ApartmentState]::STA
  $wuRs.Open()
  $wuRs.SessionStateProxy.SetVariable('A', @{ St = $wuSt; Criteria = $Criteria; NothingMsg = $NothingMsg; SkipDisplay = [bool]$SkipDisplay })
  $wuRs.SessionStateProxy.SetVariable('ErrorActionPreference', 'SilentlyContinue')
  $wuPs = [powershell]::Create(); $wuPs.Runspace = $wuRs
  [void]$wuPs.AddScript({
    function Say([string]$m) { [Console]::Out.WriteLine('MSG ' + $m); [Console]::Out.Flush() }
    # 3.1.1: la riga sotto il passaggio in corso (INFO) e la percentuale vera (PROG), un aggiornamento alla volta.
    function Info([string]$m) { [Console]::Out.WriteLine('INFO ' + $m); [Console]::Out.Flush() }
    function Prog([double]$f) { [Console]::Out.WriteLine('PROG ' + $f.ToString('0.000', [Globalization.CultureInfo]::InvariantCulture)); [Console]::Out.Flush() }
    $St = $A.St
    try {
      $session = New-Object -ComObject Microsoft.Update.Session
      $searcher = $session.CreateUpdateSearcher()
      Say 'Cerco su Windows Update...'
      Info 'Cerco gli aggiornamenti...'
      $res = $searcher.Search($A.Criteria)
      $coll = New-Object -ComObject Microsoft.Update.UpdateColl
      foreach ($u in $res.Updates) {
        # I driver della scheda video non passano da qui (come in "Driver di tutto il PC"): Windows Update
        # metterebbe un driver diverso da quello di AMD Software/NVIDIA. Si aggiornano dal riquadro Schede video.
        if ($A.SkipDisplay -and [string]$u.DriverClass -eq 'Display') { Say ('Salto il driver della scheda video: ' + $u.Title + ' (si aggiorna dal riquadro Schede video).'); continue }
        # Nessuna domanda dopo "Avvia": un aggiornamento che può chiedere qualcosa a chi è davanti al PC lo salto.
        if ($u.InstallationBehavior.CanRequestUserInput) { Say ('Salto un aggiornamento che potrebbe farti delle domande: ' + $u.Title + ' (lo puoi fare da Impostazioni > Windows Update).'); continue }
        if (-not $u.EulaAccepted) { $u.AcceptEula() }
        [void]$coll.Add($u)
        Say ('Trovato: ' + $u.Title)
      }
      if ($coll.Count -eq 0) { Say $A.NothingMsg; $St.Fine = $true; return }
      # Uno alla volta (come fa PSWindowsUpdate): così so a che punto sono ("2 di 3") e il tempo
      # massimo vale per ogni aggiornamento, non per tutti insieme.
      $n = $coll.Count
      Say ('Scarico ' + $n + ' aggiornamenti...')
      $St.Fase = 'scarica'; $St.Da = [DateTime]::UtcNow
      for ($i = 0; $i -lt $n; $i++) {
        $u = $coll.Item($i)
        Info ('Scarico gli aggiornamenti: {0} di {1}' -f ($i + 1), $n)
        Prog (0.05 + 0.35 * $i / $n)
        $St.Da = [DateTime]::UtcNow
        if (-not $u.IsDownloaded) {
          $one = New-Object -ComObject Microsoft.Update.UpdateColl; [void]$one.Add($u)
          try { $dl = $session.CreateUpdateDownloader(); $dl.Updates = $one; [void]$dl.Download() } catch { Say ('Download non riuscito: ' + $u.Title) }
        }
      }
      $ok = New-Object -ComObject Microsoft.Update.UpdateColl
      foreach ($u in $coll) { if ($u.IsDownloaded) { [void]$ok.Add($u) } }
      if ($ok.Count -eq 0) { Say 'Non sono riuscito a scaricare gli aggiornamenti: Windows ci riprova da solo più tardi.'; [Console]::Out.WriteLine('FAILED'); [Console]::Out.Flush(); $St.Fine = $true; return }
      Say 'Installo...'
      $St.Fase = 'installa'; $St.Da = [DateTime]::UtcNow
      $names = @{ 2 = 'installato'; 3 = 'installato con avvisi'; 4 = 'NON riuscito'; 5 = 'annullato' }
      $m = $ok.Count; $fatti = 0; $rb = $false
      for ($i = 0; $i -lt $m; $i++) {
        $u = $ok.Item($i)
        Info ('Installo {0} aggiornamenti: {1} di {2} fatti' -f $m, $i, $m)
        Prog (0.4 + 0.6 * $i / $m)
        $St.Da = [DateTime]::UtcNow
        $one = New-Object -ComObject Microsoft.Update.UpdateColl; [void]$one.Add($u)
        $c = 4
        try { $inst = $session.CreateUpdateInstaller(); $inst.Updates = $one; $r = $inst.Install(); $c = [int]$r.ResultCode; if ($r.RebootRequired) { $rb = $true } } catch {}
        if ($c -eq 2 -or $c -eq 3) { $fatti++; $St.Fatti = $fatti }
        if ($rb) { $St.Rb = $true }
        $t = $names[$c]; if (-not $t) { $t = 'esito ' + $c }
        Say ($u.Title + ' -> ' + $t)
      }
      Info ('Installo {0} aggiornamenti: {1} di {2} fatti' -f $m, $m, $m)
      Prog 1
      [Console]::Out.WriteLine('WUINST ' + $fatti); [Console]::Out.Flush()
      if ($fatti -eq 0) { [Console]::Out.WriteLine('FAILED'); [Console]::Out.Flush() } # nessuno installato: il passaggio non è riuscito
      if ($rb) { Say 'Serve un riavvio per completare.'; [Console]::Out.WriteLine('REBOOT') }
    } catch { Say ('Windows Update non ha risposto: ' + $_.Exception.Message); [Console]::Out.WriteLine('FAILED'); [Console]::Out.Flush() }
    $St.Fine = $true
  }.ToString())
  $wuH = $wuPs.BeginInvoke()
} catch { Say ('Windows Update non ha risposto: ' + $_.Exception.Message); [Console]::Out.WriteLine('FAILED'); return }
$wuFase = ''; $wuLast = [DateTime]::UtcNow
while (-not $wuH.AsyncWaitHandle.WaitOne(1000)) {
  $f = [string]$wuSt.Fase
  if ($f -ne $wuFase) { $wuFase = $f; [Console]::Out.WriteLine('PROG ' + ([double]$wuProg[$f]).ToString('0.000', [Globalization.CultureInfo]::InvariantCulture)); [Console]::Out.Flush() }
  $el = ([DateTime]::UtcNow - [datetime]$wuSt.Da).TotalSeconds
  $lim = [math]::Min([double]$wuLim[$f], (Time-Left) - 20)
  if ($el -ge $lim) {
    try { [void]$wuPs.BeginStop($null, $null) } catch {}
    Say ('Windows Update ({0}) ci mette troppo: lo lascio perdere dopo {1} minuti e vado avanti. Windows può finire da solo più tardi.' -f $wuNomi[$f], [int][math]::Round($el / 60))
    # Quelli già installati prima di fermarmi contano (Bentornato, riavvio per finirli).
    if ([int]$wuSt.Fatti -gt 0) { [Console]::Out.WriteLine('WUINST ' + [int]$wuSt.Fatti) }
    if ($wuSt.Rb) { [Console]::Out.WriteLine('REBOOT') }
    # Windows Update resta appeso dentro Windows: chiudo subito questo PowerShell, senza aspettarlo.
    [Console]::Out.WriteLine('SLOW'); [Console]::Out.Flush()
    [Environment]::Exit(0)
  }
  if (([DateTime]::UtcNow - $wuLast).TotalSeconds -ge 90) { $wuLast = [DateTime]::UtcNow; Say ('Windows Update ({0}): ancora al lavoro ({1} min, al massimo {2}).' -f $wuNomi[$f], [int][math]::Floor($el / 60), [int][math]::Ceiling($lim / 60)) }
}
try { [void]$wuPs.EndInvoke($wuH); $wuPs.Dispose(); $wuRs.Dispose() } catch {}
`

var allSteps = []Step{
	{ID: "backup", Name: "Punto di ripristino di Windows", Desc: "Crea un punto di ripristino: se qualcosa non va torni indietro.", Level: 2, Minutes: 1.5, Timeout: 8 * time.Minute, Script: `
Say 'Creo il backup di Windows (punto di ripristino)...'
# 3.1.1: con un riavvio in attesa il punto di ripristino spesso ci mette molto o non riesce: lo dico subito.
if ((Test-Path -LiteralPath 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Component Based Servicing\RebootPending') -or (Test-Path -LiteralPath 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\WindowsUpdate\Auto Update\RebootRequired')) { Say 'Windows aspetta un riavvio per finire un aggiornamento: il punto di ripristino può metterci di più o non riuscire. Ci provo per al massimo 5 minuti, poi vado avanti.' }
$key = 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion\SystemRestore'
# "Protezione sistema" spenta (RPSessionInterval = 0): per fare il backup la devo accendere, ma lo dico
# chiaramente e spiego come rispegnerla (occupa un po' di spazio del disco). Niente più accensione muta.
$srOff = $false
try { $ri = (Get-ItemProperty -LiteralPath $key -Name 'RPSessionInterval' -ErrorAction Stop).RPSessionInterval; if ([int]$ri -eq 0) { $srOff = $true } } catch {}
try { Enable-ComputerRestore -Drive ($TassoSysDrive + '\') -ErrorAction Stop } catch {}
# "L'ho accesa" solo se adesso è accesa davvero (un criterio dell'azienda può impedirlo).
if ($srOff) { try { $ri = (Get-ItemProperty -LiteralPath $key -Name 'RPSessionInterval' -ErrorAction Stop).RPSessionInterval; if ([int]$ri -eq 0) { $srOff = $false } } catch { $srOff = $false } }
if ($srOff) { Say 'Protezione sistema era spenta su questo PC: l''ho accesa per poter fare il backup (usa un po'' di spazio del disco). Se la vuoi spenta: Pannello di controllo > Sistema > Protezione sistema > Configura > Disattiva.' }
# Un punto di ripristino di meno di 24 ore fa basta (come fa Windows): non ne creo uno nuovo a ogni
# pulizia, ognuno occupa spazio sul disco.
$ult = @(Get-ComputerRestorePoint -ErrorAction SilentlyContinue | Sort-Object SequenceNumber)
if ($ult.Count) {
  $quando = $null; try { $quando = [Management.ManagementDateTimeConverter]::ToDateTime([string]$ult[-1].CreationTime) } catch {}
  if ($quando -and $quando -gt (Get-Date).AddHours(-24) -and $quando -le (Get-Date).AddMinutes(5)) { Say ('Uso il backup di poco fa (' + $quando.ToString('dd/MM HH:mm') + ').'); return }
}
$oldFreq = (Get-ItemProperty -Path $key -Name 'SystemRestorePointCreationFrequency' -ErrorAction SilentlyContinue).SystemRestorePointCreationFrequency
# Mi segno il valore di prima: se il passaggio viene interrotto, Tasso lo rimette al prossimo avvio.
# Se il segno c'è già (un backup di prima interrotto e non ancora rimesso), il valore vero è quello
# segnato allora: adesso c'è lo 0 messo da Tasso. Non lo riscrivo e non ricreo mai la chiave
# (New-Item -Force su una chiave che c'è la svuota).
$mark = 'HKLM:\SOFTWARE\Tasso\PuntoRipristino'
try {
  $prev = ''
  if (Test-Path -LiteralPath $mark) { $prev = [string](Get-ItemProperty -LiteralPath $mark -Name 'Old' -ErrorAction SilentlyContinue).Old }
  if ($prev -eq 'none') { $oldFreq = $null }
  elseif ($prev -match '^\d{1,10}$') { $oldFreq = [int]$prev }
  else {
    if (-not (Test-Path -LiteralPath 'HKLM:\SOFTWARE\Tasso')) { New-Item -Path 'HKLM:\SOFTWARE\Tasso' -ErrorAction Stop | Out-Null }
    if (-not (Test-Path -LiteralPath $mark)) { New-Item -Path $mark -ErrorAction Stop | Out-Null }
    New-ItemProperty -LiteralPath $mark -Name 'Old' -Value $(if ($null -ne $oldFreq) { [string][int]$oldFreq } else { 'none' }) -PropertyType String -Force | Out-Null
  }
} catch {}
New-ItemProperty -Path $key -Name 'SystemRestorePointCreationFrequency' -Value 0 -PropertyType DWord -Force | Out-Null
$before = @(Get-ComputerRestorePoint).Count
# Prova sul PC vero: "creato" solo se c'è davvero un punto nuovo fatto adesso da Tasso (numero più alto
# di quelli di prima e con la nostra descrizione), non solo perché il conto è salito.
$maxSeq = 0; foreach ($p in @(Get-ComputerRestorePoint)) { if ([long]$p.SequenceNumber -gt $maxSeq) { $maxSeq = [long]$p.SequenceNumber } }
# Windows a volte resta appeso a creare il punto (copie shadow): al massimo 5 minuti, poi vado avanti.
$cp = Invoke-Limited { try { Checkpoint-Computer -Description 'Tasso - prima della manutenzione' -RestorePointType MODIFY_SETTINGS -ErrorAction Stop; 'ok' } catch { 'ERR ' + ('0x{0:X8}' -f $_.Exception.HResult) } } 300 'Backup'
if ($TassoLento) { Say 'Il punto di ripristino ci metteva troppo: non lo aspetto (Windows lo può finire da solo).' }
elseif ($cp -and ([string]@($cp)[0]).StartsWith('ERR ')) { Say ('Punto di ripristino non creato (codice ' + ([string]@($cp)[0]).Substring(4) + '): di solito "Protezione sistema" è spenta o il disco è quasi pieno.') }
$after = @(Get-ComputerRestorePoint).Count
if ($null -ne $oldFreq) { New-ItemProperty -Path $key -Name 'SystemRestorePointCreationFrequency' -Value ([int]$oldFreq) -PropertyType DWord -Force | Out-Null } else { Remove-ItemProperty -Path $key -Name 'SystemRestorePointCreationFrequency' -ErrorAction SilentlyContinue }
Remove-Item -Path $mark -Recurse -Force -ErrorAction SilentlyContinue
$nuovo = @(Get-ComputerRestorePoint | Where-Object { [long]$_.SequenceNumber -gt $maxSeq -and [string]$_.Description -eq 'Tasso - prima della manutenzione' })
if ($nuovo.Count -gt 0) { Say 'Backup creato. Se qualcosa non ti piace puoi tornare indietro da Ripristino configurazione di sistema.' }
elseif ($after -gt 0) {
  $last = @(Get-ComputerRestorePoint | Sort-Object SequenceNumber)[-1]
  $when = $null; try { $when = [Management.ManagementDateTimeConverter]::ToDateTime([string]$last.CreationTime) } catch {}
  if ($when -and $when -gt (Get-Date).AddDays(-1)) { Say ('Uso il backup di poco fa (' + $when.ToString('dd/MM HH:mm') + ').') }
  elseif ($when) { Say ('ATTENZIONE: non sono riuscito a fare un punto di ripristino nuovo. L''ultimo è del ' + $when.ToString('dd/MM/yyyy') + ': se qualcosa va storto si torna a quel giorno.'); [Console]::Out.WriteLine('FAILED') }
  else { Say 'ATTENZIONE: non sono riuscito a fare un punto di ripristino nuovo; c''è solo uno vecchio.'; [Console]::Out.WriteLine('FAILED') }
}
else { Say 'ATTENZIONE: il Ripristino configurazione di sistema sembra disattivato su questo PC.'; [Console]::Out.WriteLine('FAILED') }
`},
	{ID: "temp_user", Name: "File temporanei", Desc: "Svuota i file temporanei del tuo account più vecchi di un giorno (quelli in uso restano).", Level: 1, Minutes: 0.5, Timeout: 8 * time.Minute, Script: `
Reset-Rimasti  # 3.3.3: per Say-Rimasti alla fine
# La cartella temporanea vera dell'utente (AppData\Local\Temp, passata da Tasso): $env:TEMP qui
# è quella di Tasso in Programmi, e una variabile d'ambiente non decide mai cosa si svuota.
$f = Clear-Folder $TassoTempUtente 24
# Se avevi spostato i temporanei altrove (es. D:\Temp), Tasso passa anche quella ($TassoTempOriginale).
if ($TassoTempOriginale) { $f += Clear-Folder $TassoTempOriginale 24 }
Freed $f; Say ('Liberati ' + (Fmt $f))
# 3.3.3: se qualcosa è rimasto lo dico; cartella rifiutata e niente liberato = passaggio non riuscito
Say-Rimasti $f
if ($TassoTotRifiuto -and $f -eq 0) { [Console]::Out.WriteLine('FAILED') }
`},
	{ID: "temp_win", Name: "File temporanei di Windows", Desc: "Svuota C:\\Windows\\Temp (solo i file più vecchi di un giorno).", Level: 1, Minutes: 0.5, Timeout: 8 * time.Minute, Script: `
Reset-Rimasti  # 3.3.3: per Say-Rimasti alla fine
$f = Clear-Folder ($TassoWin + '\Temp') 24
Freed $f; Say ('Liberati ' + (Fmt $f))
# 3.3.3: se qualcosa è rimasto lo dico; cartella rifiutata e niente liberato = passaggio non riuscito
Say-Rimasti $f
if ($TassoTotRifiuto -and $f -eq 0) { [Console]::Out.WriteLine('FAILED') }
`},
	{ID: "recycle", Name: "Cestino", Desc: "Toglie dal Cestino solo quello che è lì da più di 7 giorni: le cose buttate di recente restano, nel caso ti servano.", Level: 1, Minutes: 0.3, Timeout: 5 * time.Minute, Script: `
# Anche a mano lascio le cose buttate di recente (come nella pulizia programmata): una foto buttata
# per sbaglio ieri, o i doppioni e i resti che Tasso ha appena spostato lì, si devono poter recuperare.
# Il Cestino intero si svuota solo con il passaggio a parte "Svuota tutto il Cestino" (recycle_all).
# C2B-4: non più due Tasso.exe per ogni elemento (con migliaia di elementi superava i 5 minuti e il
# conto andava perso): li tolgo a gruppi di 200 con Remove-SafeMany e dico lo spazio a ogni gruppo.
& {
  Reset-Rimasti  # 3.3.4: per Say-Rimasti alla fine
  $limit = (Get-Date).AddDays(-7); $script:binF = [long]0; $script:binN = 0; $kept = 0
  $gruppo = New-Object System.Collections.ArrayList
  function Flush-Bin {
    if (-not $gruppo.Count) { return }
    [void](Remove-SafeMany @($gruppo | ForEach-Object { $_.P }))
    $info = @(); $g = [long]0
    foreach ($x in $gruppo) {
      if (-not (Test-Path -LiteralPath $x.P)) {
        $g += $x.L; $script:binN++
        $info += (Join-Path (Split-Path $x.P -Parent) ((Split-Path $x.P -Leaf) -replace '^\$R', '$I'))
      }
    }
    if ($info.Count) { [void](Remove-SafeMany $info) }
    $gruppo.Clear()
    $script:binF += $g
    Freed $g
  }
  try {
    foreach ($it in @((New-Object -ComObject Shell.Application).Namespace(0xA).Items())) {
      $d = $null; try { $d = [datetime]$it.ExtendedProperty('System.Recycle.DateDeleted') } catch {}
      if (-not $d -or $d -gt $limit) { $kept++; continue }
      $p = [string]$it.Path
      if (-not $p -or -not (Test-Path -LiteralPath $p)) { continue }
      [void]$gruppo.Add(@{ P = $p; L = (Get-BinItemSize $it) })
      if ($gruppo.Count -ge 200) { Flush-Bin }
    }
  } catch {}
  try { Flush-Bin } catch {}
  $f = $script:binF; $n = $script:binN
  # 3.3.4: "1 elemento", non "1 elementi"; quelli recenti si nominano solo se ci sono
  $m = 'Cestino: tolti ' + $n + ' elementi buttati più di 7 giorni fa ('
  if ($n -eq 1) { $m = 'Cestino: tolto 1 elemento buttato più di 7 giorni fa (' }
  $m += (Fmt $f) + ').'
  if ($kept -eq 1) { $m += ' Quello più recente resta, nel caso ti serva.' }
  elseif ($kept -gt 1) { $m += ' Quelli più recenti (' + $kept + ') restano, nel caso ti servano.' }
  Say $m
  Say-Rimasti
}
`},
	{ID: "recycle_all", Name: "Svuota tutto il Cestino", Desc: "Svuota il Cestino di tutte le unità, comprese le cose buttate oggi: quello che c'è dentro non si potrà più recuperare. Non fa parte di nessuna pulizia: parte solo se lo scegli tu.", Level: 0, Minutes: 0.3, Timeout: 5 * time.Minute, Script: `
function Get-BinSize { $s = [long]0; try { foreach ($it in @((New-Object -ComObject Shell.Application).Namespace(0xA).Items())) { $s += Get-BinItemSize $it } } catch {}; return $s }
$before = Get-BinSize
[void](Invoke-Limited { Clear-RecycleBin -Force -ErrorAction SilentlyContinue } 120 'Cestino')
$after = Get-BinSize
# Conto solo quello che è sparito davvero (se Windows non ha svuotato, non dico di aver liberato niente).
$f = [math]::Max([long]0, $before - $after)
Freed $f
if ($after -gt 0) { Say ('Cestino svuotato solo in parte: liberati ' + (Fmt $f) + ', restano ' + (Fmt $after) + ' (file in uso o su dischi non collegati).') }
else { Say ('Cestino svuotato: ' + (Fmt $f)) }
`},
	{ID: "thumbs", Name: "Cache delle anteprime", Desc: "Elimina le miniature di Esplora file (si ricreano da sole).", Level: 1, Minutes: 0.2, Timeout: 3 * time.Minute, Script: `
$dir = Join-Path $env:LOCALAPPDATA 'Microsoft\Windows\Explorer'
$f = [long]0
# La cartella è dell'utente: i file li toglie Tasso senza seguire giunzioni (Remove-SafeMany).
$tc = @(Get-ChildItem -LiteralPath $dir -Filter 'thumbcache_*.db' -Force -File -ErrorAction SilentlyContinue | ForEach-Object { $_.FullName })
if ($tc.Count) { $f += Remove-SafeMany $tc }
Freed $f; Say ('Liberati ' + (Fmt $f))
`},
	{ID: "browser", Name: "Cache dei browser", Desc: "Chrome, Edge, Brave, Vivaldi, Opera, Opera GX e Firefox: solo la cache (pagine, immagini e grafica salvate). Password, cookie, cronologia e preferiti restano.", Level: 1, Minutes: 0.8, Timeout: 10 * time.Minute, Script: psBrowserRoots + `
$aperti = 0; $puliti = 0
foreach ($b in $BrowserRoots) {
  if (-not (Test-Path -LiteralPath $b.Root)) { continue }
  # Conta solo se ha una finestra aperta: Edge e Chrome spesso restano accesi in background senza finestre.
  if (@(Get-MyProcess $b.Proc | Where-Object { $_.MainWindowHandle -ne 0 }).Count -gt 0) { Say ($b.Label + ' è aperto: lo salto. Chiudilo e ripeti per pulirlo.'); $aperti++; [Console]::Out.WriteLine('APERTO ' + $b.Label); continue }
  $puliti++
  $f = [long]0
  Reset-Rimasti
  foreach ($p in @(Get-BrowserCacheDirs $b)) { $f += Clear-Folder $p }
  # 3.3.2: la cache dei siti installati (Service Worker) solo con il browser chiuso del tutto, anche in
  # sottofondo, e solo i file di più di 7 giorni: i siti la rifanno da soli.
  $sw = @(Get-BrowserSwDirs $b)
  if ($sw.Count) {
    if (@(Get-MyProcess $b.Proc).Count -eq 0) { foreach ($p in $sw) { $f += Clear-Folder $p 168 } }
    else { Say ($b.Label + ' è ancora acceso in sottofondo: la cache dei siti installati la lascio.') }
  }
  Freed $f; Say ('Cache ' + $b.Label + ': ' + (Fmt $f))
  Say-Rimasti  # giro 3: se qualcosa è rimasto (in uso, cartella rifiutata) lo dico
}
# 3.3.4: tutto aperto e niente pulito = passaggio saltato, non "fatto"
if ($aperti -gt 0 -and $puliti -eq 0) { [Console]::Out.WriteLine('SKIPPED') }
`},
	{ID: "dns", Name: "Cache DNS", Desc: "Svuota la memoria degli indirizzi dei siti (cache DNS): aiuta se qualche sito non si apre bene.", Level: 1, Minutes: 0.1, Timeout: 2 * time.Minute, Script: `
# giro 4: "svuotata" solo se Windows l'ha fatto davvero (errore o troppo lento = non svuotata)
$dnsR = Invoke-Limited { try { Clear-DnsClientCache -ErrorAction Stop; 'ok' } catch { 'no' } } 60
if ($TassoLento -or [string]$dnsR -notmatch 'ok') { Say 'Il servizio DNS non risponde: salto, non è importante.'; [Console]::Out.WriteLine('SKIPPED') } else { Say 'Cache DNS svuotata.' }
`},
	{ID: "app_cache", Name: "Cache delle app", Desc: "Discord, Steam, Teams (anche il nuovo), Slack ed Epic Games: solo la cache; accessi, chat e impostazioni restano. Un'app aperta si salta.", Level: 2, Minutes: 0.5, Timeout: 8 * time.Minute, Script: psAppCaches + `
$any = $false; $aperti = 0; $puliti = 0
foreach ($a in $AppCaches) {
  $exist = @($a.Paths | Where-Object { $_ -and (Test-Path -LiteralPath $_) })
  if ($exist.Count -eq 0) { continue }
  $any = $true
  if (Get-Process -Name $a.Proc -ErrorAction SilentlyContinue) { Say ($a.Label + ' è aperto: lo salto.'); $aperti++; [Console]::Out.WriteLine('APERTO ' + $a.Label); continue }
  $puliti++
  $f = [long]0
  Reset-Rimasti
  foreach ($p in $exist) { $f += Clear-Folder $p }
  Freed $f; Say ('Cache ' + $a.Label + ': ' + (Fmt $f))
  Say-Rimasti  # giro 3: se qualcosa è rimasto (in uso, cartella rifiutata) lo dico
}
if (-not $any) { Say 'Nessuna di queste app trovata.' }
# 3.3.4: tutto aperto e niente pulito = passaggio saltato, non "fatto"
if ($aperti -gt 0 -and $puliti -eq 0) { [Console]::Out.WriteLine('SKIPPED') }
`},
	{ID: "gpu_cache", Name: "Cache della scheda video", Desc: "File temporanei della grafica dei giochi (DirectX, NVIDIA, AMD e Intel). Usala solo se i giochi danno errori grafici dopo un aggiornamento del driver: dopo, le prime partite scattano un po' finché le cache si rifanno.", Level: 0, Minutes: 0.5, Timeout: 10 * time.Minute, Script: `
Reset-Rimasti  # 3.3.3: per Say-Rimasti alla fine
$f = [long]0
foreach ($p in $GpuCaches) { if (Test-Path -LiteralPath $p) { $f += Clear-Folder $p } }
Freed $f; Say ('Liberati ' + (Fmt $f))
# 3.3.3: se qualcosa è rimasto lo dico; cartella rifiutata e niente liberato = passaggio non riuscito
Say-Rimasti
if ($TassoTotRifiuto -and $f -eq 0) { [Console]::Out.WriteLine('FAILED') }
`},
	{ID: "wu_cache", Name: "Cache di Windows Update", Desc: "File degli aggiornamenti già scaricati. Se ne serve ancora uno, Windows lo riscarica da solo.", Level: 2, Minutes: 1, Timeout: 8 * time.Minute, Script: `
# 3.3.2: $TassoWUOccupato lo decide Tasso (wu_occupato_windows.go): riavvio in attesa, o TiWorker /
# MoUsoCoreWorker che lavorano davvero. TrustedInstaller acceso da solo non basta più.
if ($TassoWUOccupato -eq 'riavvio') { Say 'Windows aspetta un riavvio per finire un aggiornamento: salto, per non disturbarlo. Rifallo dopo il riavvio.'; [Console]::Out.WriteLine('SKIPPED'); return }
if ($TassoWUOccupato) { Say 'Windows sta ancora lavorando ai suoi aggiornamenti: adesso non tocco la sua cache.'; [Console]::Out.WriteLine('SKIPPED'); return }
# Stop-Service aspetterebbe per sempre un servizio bloccato: al massimo 45 secondi ciascuno.
if (-not (Stop-ServiceLimited @('wuauserv', 'bits') 45)) { Start-ServiceQuick @('wuauserv', 'bits'); Say 'Windows Update non si ferma (forse sta lavorando): salto, rifallo più tardi.'; [Console]::Out.WriteLine('SKIPPED'); return }
Reset-Rimasti  # 3.3.3: per Say-Rimasti alla fine
$f = Clear-Folder (Join-Path $TassoWin 'SoftwareDistribution\Download')
Start-ServiceQuick @('wuauserv', 'bits')
Freed $f; Say ('Liberati ' + (Fmt $f))
# 3.3.3: se qualcosa è rimasto lo dico; cartella rifiutata e niente liberato = passaggio non riuscito
Say-Rimasti $f
if ($TassoTotRifiuto -and $f -eq 0) { [Console]::Out.WriteLine('FAILED') }
# C2B-6: le copie vecchie lasciate da "Risolvi problemi di Windows Update" (spesso alcuni GB): le tolgo
# dopo 7 giorni, quando è chiaro che Windows Update va senza. Le toglie Tasso (Remove-Safe), e lo dico
# solo se sono sparite davvero.
foreach ($o in @((Join-Path $TassoWin 'SoftwareDistribution.old'), (Join-Path $TassoWin 'System32\catroot2.old'))) {
  $di = Get-Item -LiteralPath $o -Force -ErrorAction SilentlyContinue
  if (-not $di -or -not $di.PSIsContainer -or $di.LastWriteTime -gt (Get-Date).AddDays(-7)) { continue }
  $q = Get-FolderSizeQuick $o 60
  Remove-Safe $o
  if (-not (Test-Path -LiteralPath $o)) { if ($q -gt 0) { Freed $q }; Say ('Tolta la copia vecchia lasciata dalla riparazione di Windows Update: ' + (Split-Path $o -Leaf) + '.') }
}
`},
	{ID: "cleanmgr", Name: "Pulizia file di sistema", Desc: "Rapporti degli errori, file lasciati dai blocchi di Windows, registri vecchi e pezzi di aggiornamenti già usati. Senza finestre.", Level: 2, Minutes: 1, Timeout: 10 * time.Minute, Script: `
Reset-Rimasti  # 3.3.3: per Say-Rimasti alla fine
$f = [long]0
$pd = $env:ProgramData
foreach ($d in @((Join-Path $pd 'Microsoft\Windows\WER\ReportArchive'), (Join-Path $pd 'Microsoft\Windows\WER\ReportQueue'), (Join-Path $pd 'Microsoft\Windows\WER\Temp'), (Join-Path $env:LOCALAPPDATA 'Microsoft\Windows\WER'), (Join-Path $env:LOCALAPPDATA 'CrashDumps'))) {
  if (Test-Path -LiteralPath $d) { $f += Clear-Folder $d }
}
# I rapporti delle schermate blu degli ultimi 14 giorni restano: servono per capire cosa non va.
$md = Join-Path $TassoWin 'Minidump'
if (Test-Path -LiteralPath $md) { $f += Clear-Folder $md 336 }
$dmp = Join-Path $TassoWin 'MEMORY.DMP'
if ((Test-Path -LiteralPath $dmp) -and (Get-Item -LiteralPath $dmp -Force).LastWriteTime -lt (Get-Date).AddDays(-14)) { $len = (Get-Item -LiteralPath $dmp -Force).Length; Remove-Item -LiteralPath $dmp -Force -ErrorAction SilentlyContinue; if (-not (Test-Path -LiteralPath $dmp)) { $f += $len } }
$old = (Get-Date).AddDays(-14)
foreach ($d in @((Join-Path $TassoWin 'Logs\CBS'), (Join-Path $TassoWin 'Logs\DISM'), (Join-Path $TassoWin 'Logs\WindowsUpdate'), (Join-Path $TassoWin 'Panther'), (Join-Path $TassoWin 'Logs\MoSetup'), (Join-Path $TassoWin 'Logs\SIH'), (Join-Path $TassoWin 'Logs\waasmedic'), (Join-Path $TassoWin 'Logs\NetSetup'))) {
  if (-not (Test-Path -LiteralPath $d)) { continue }
  Get-ChildItem -LiteralPath $d -File -Force -ErrorAction SilentlyContinue | Where-Object { $_.LastWriteTime -lt $old -and $_.Extension -in @('.log','.cab','.etl','.txt') } | ForEach-Object {
    $len = $_.Length; Remove-Item -LiteralPath $_.FullName -Force -ErrorAction SilentlyContinue; if (-not (Test-Path -LiteralPath $_.FullName)) { $f += $len }
  }
}
# Cache di Ottimizzazione recapito: conto quanto pesava la cache prima e dopo (la stessa cifra che usa
# "Da liberare"), non lo spazio libero del disco, che cambia anche per altri programmi che scrivono.
try {
  $doPrima = [long](Get-DeliveryOptimizationPerfSnap -ErrorAction Stop).CacheSizeBytes
  if ($doPrima -gt 0) {
    [void](Invoke-Limited { Delete-DeliveryOptimizationCache -Force -ErrorAction Stop | Out-Null } 120 'Ottimizzazione recapito')
    $doDopo = [long](Get-DeliveryOptimizationPerfSnap -ErrorAction Stop).CacheSizeBytes
    $f += [math]::Max(0, $doPrima - $doDopo)
  }
} catch {}
Freed $f; Say ('Liberati ' + (Fmt $f))
# 3.3.3: se qualcosa è rimasto lo dico; cartella rifiutata e niente liberato = passaggio non riuscito
Say-Rimasti $f
if ($TassoTotRifiuto -and $f -eq 0) { [Console]::Out.WriteLine('FAILED') }
`},
	{ID: "downloads", Name: "Riordino della cartella Download", Desc: "Mette i file sciolti in sottocartelle di Download (Immagini, Documenti, Video, Musica, Programmi, Archivi). Si può annullare.", Level: 0, Minutes: 0.5, Timeout: 10 * time.Minute, Script: `
# Lo script gira da amministratore: la cartella Download (si può spostare da HKCU senza permessi) deve
# stare nel profilo vero dell'utente, e né lei né le cartelle dove sposto i file possono essere
# giunzioni o collegamenti (porterebbero i file in System32 o in Programmi).
$dl = Get-DownloadsSicura
if (-not $dl) { Say 'La cartella Download non è nel tuo profilo di Windows (o è un collegamento): per sicurezza non la riordino.'; [Console]::Out.WriteLine('SKIPPED'); return }
$cats = [ordered]@{
  'Immagini'  = @('.jpg','.jpeg','.png','.gif','.bmp','.webp','.heic','.tif','.tiff','.svg')
  'Documenti' = @('.pdf','.doc','.docx','.odt','.txt','.rtf','.xls','.xlsx','.ods','.csv','.ppt','.pptx','.odp')
  'Video'     = @('.mp4','.mkv','.avi','.mov','.wmv','.webm','.m4v')
  'Musica'    = @('.mp3','.wav','.flac','.aac','.m4a','.ogg','.wma')
  'Programmi' = @('.exe','.msi','.msix','.appx','.msixbundle')
  'Archivi'   = @('.zip','.rar','.7z','.tar','.gz','.iso')
}
$limit = (Get-Date).AddMinutes(-15)
$moved = 0; $saltati = 0
# Elenco di ogni spostamento (da -> a): con "Annulla il riordino dei Download" tutto torna dov'era.
$logDir = Join-Path $dl 'Tasso - riordini'
$log = Join-Path $logDir ('riordino-' + (Get-Date -Format 'yyyyMMdd-HHmmss') + '.tsv')
$righe = New-Object System.Collections.ArrayList
# Prima raccolgo tutte le coppie (da, a), poi le sposta Tasso tutte insieme (Invoke-TassoFile le divide
# in pezzi): un Tasso.exe per file era troppo lento con migliaia di file e superava il tempo massimo.
$coppie = New-Object System.Collections.ArrayList
$previsti = New-Object 'System.Collections.Generic.HashSet[string]' ([StringComparer]::OrdinalIgnoreCase)
Get-ChildItem -LiteralPath $dl -File -ErrorAction SilentlyContinue | ForEach-Object {
  if ($_.LastWriteTime -gt $limit) { return }
  if ($_.Name -like 'Tasso*.exe') { return }
  if ($_.Attributes -band [IO.FileAttributes]::ReparsePoint) { $saltati++; return }
  # C2B-10: un file vuoto, o con accanto il pezzo di un download in corso (.part, .crdownload, .partial),
  # è il segnaposto di un download non finito: lo lascio dov'è.
  if ($_.Length -eq 0) { return }
  $fn = $_.FullName
  if (@('.part', '.crdownload', '.partial') | Where-Object { [IO.File]::Exists($fn + $_) }) { return }
  $ext = $_.Extension.ToLower()
  foreach ($c in $cats.Keys) {
    if ($cats[$c] -contains $ext) {
      $destDir = Join-Path $dl $c
      if (-not (Test-Path -LiteralPath $destDir)) { [void](New-CartellaSicura $dl $c) }  # mai attraverso una giunzione
      $target = Join-Path $destDir $_.Name
      $n = 2
      while ((Test-Path -LiteralPath $target) -or $previsti.Contains($target)) { $target = Join-Path $destDir ($_.BaseName + ' (' + $n + ')' + $_.Extension); $n++ }
      $from = $_.FullName
      # Controllo prima di spostare: file e cartella di arrivo veri, dentro Download (Tasso ricontrolla
      # tutto da solo, senza seguire giunzioni, quando sposta: file_sicuro.go).
      if (-not (Test-DownloadsSposta $from $destDir $dl)) { $saltati++; break }
      [void]$previsti.Add($target)
      [void]$coppie.Add($from); [void]$coppie.Add($target)
      break
    }
  }
}
if ($coppie.Count) {
  $okA = New-Object 'System.Collections.Generic.HashSet[string]' ([StringComparer]::OrdinalIgnoreCase)
  # 3.3.5: l'elenco si scrive PRIMA di spostare: se premi "Interrompi" a metà, i file già spostati si
  # rimettono lo stesso. L'annullamento salta da solo le righe dei file mai spostati.
  $okLog = $false
  try {
    # L'elenco si scrive solo dentro Download, mai sopra un file che c'è già; lo scrive Tasso senza
    # seguire giunzioni (Save-TassoText).
    if (-not (Test-Path -LiteralPath $log) -and (-not (Test-Path -LiteralPath $logDir) -or (Test-NoReparse $logDir $dl))) {
      # Prima riga: i nomi veri delle cartelle usate (dipendono dalla lingua di Tasso), così l'annullamento
      # le ritrova anche se nel frattempo hai cambiato lingua.
      $testa = '#cartelle' + [string][char]9 + (@($cats.Keys) -join [string][char]9)
      $tutte = @($testa); for ($i = 0; $i + 1 -lt $coppie.Count; $i += 2) { $tutte += ($coppie[$i] + [string][char]9 + $coppie[$i + 1]) }
      $okLog = Save-TassoText $log ([string[]]$tutte) (New-Object System.Text.UTF8Encoding($false))
    }
  } catch {}
  foreach ($o in @(Invoke-TassoFile 'sposta' ([string[]]$coppie.ToArray()))) { [void]$okA.Add([string]$o) }
  for ($i = 0; $i + 1 -lt $coppie.Count; $i += 2) {
    if ($okA.Contains([string]$coppie[$i + 1])) { $moved++; [void]$righe.Add($coppie[$i] + [string][char]9 + $coppie[$i + 1]) } else { $saltati++ }
  }
}
if (-not $righe.Count -and $okLog) { [void](Rename-Safe $log ([IO.Path]::GetFileNameWithoutExtension($log) + '-annullato.tsv')) }  # non ho spostato niente
if ($righe.Count) {
  if (-not $okLog) { Say 'Non sono riuscito a scrivere l''elenco degli spostamenti: il riordino non si potrà annullare da Tasso.' }
}
Say ('Riordinati ' + $moved + ' file nella cartella Download.')
if ($saltati) { Say ('Lasciati dove sono: ' + $saltati + ' (collegamenti, file aperti in un altro programma o cartelle di arrivo che sono collegamenti).') }
if ($righe.Count) { Say 'Se vuoi rimettere tutto com''era: Pulisci › Un passaggio alla volta › "Annulla il riordino dei Download".' }
`},
	{ID: "downloads_undo", Name: "Annulla il riordino dei Download", Desc: "Rimette nella cartella Download i file spostati dall'ultimo riordino di Tasso. I file che hai già spostato o cancellato tu restano come sono.", Level: 0, Minutes: 0.3, Timeout: 10 * time.Minute, Script: `
$dl = Get-DownloadsSicura
if (-not $dl) { Say 'La cartella Download non è nel tuo profilo di Windows (o è un collegamento): per sicurezza non tocco niente.'; return }
$cats = @('Immagini', 'Documenti', 'Video', 'Musica', 'Programmi', 'Archivi')
$logDir = Join-Path $dl 'Tasso - riordini'
if ((Test-Path -LiteralPath $logDir) -and -not (Test-NoReparse $logDir $dl)) { Say 'La cartella con gli elenchi dei riordini è un collegamento: per sicurezza non la uso.'; return }
$last = @(Get-ChildItem -LiteralPath $logDir -Filter 'riordino-*.tsv' -File -ErrorAction SilentlyContinue | Where-Object { $_.Name -notlike '*-annullato.tsv' -and -not ($_.Attributes -band [IO.FileAttributes]::ReparsePoint) } | Sort-Object Name -Descending | Select-Object -First 1)
if (-not $last.Count) { Say 'Non trovo nessun riordino dei Download fatto da Tasso da annullare.'; return }
$back = 0; $skip = 0; $nonMossi = 0
$coppieU = New-Object System.Collections.ArrayList
$linee = @([IO.File]::ReadAllLines($last[0].FullName))
# Cartelle ammesse: quelle della lingua di adesso più quelle scritte dal riordino nella prima riga
# (se la lingua è cambiata hanno un altro nome). Solo nomi semplici: niente \ / : .. o simili.
$nomi = New-Object System.Collections.ArrayList
foreach ($c in $cats) { [void]$nomi.Add($c) }
foreach ($r in $linee) {
  $p = $r.Split([char]9)
  if ($p[0] -ne '#cartelle') { continue }
  foreach ($n in @($p | Select-Object -Skip 1)) {
    if ($n -and $n -eq $n.Trim().TrimEnd('.') -and $n.IndexOfAny([IO.Path]::GetInvalidFileNameChars()) -lt 0 -and $n -ne 'Tasso - riordini' -and -not ($nomi -icontains $n)) { [void]$nomi.Add($n) }
  }
}
foreach ($r in $linee) {
  $p = $r.Split([char]9)
  if ($p[0] -eq '#cartelle' -or $p.Count -ne 2) { continue }
  try { $from = [IO.Path]::GetFullPath($p[0]); $to = [IO.Path]::GetFullPath($p[1]) } catch { $skip++; continue }
  # Solo come le ha messe il riordino: $from era un file sciolto in Download, $to sta in una delle sue
  # cartelle (Immagini, Documenti...). Qualunque altra riga (scritta da un altro programma) la salto.
  $toDir = [IO.Path]::GetDirectoryName($to)
  if (-not ([IO.Path]::GetDirectoryName($from) -ieq $dl) -or -not (@($nomi | Where-Object { $toDir -ieq (Join-Path $dl $_) }).Count)) { $skip++; continue }
  # 3.3.4: già tornato in Download (rimesso da un "Annulla" di prima, riuscito solo in parte): niente da fare e
  # niente da dire. Se no, riprovando, finiva fra i "lasciati dove sono perché li avevi spostati tu".
  if (-not (Test-Path -LiteralPath $to -PathType Leaf) -and (Test-Path -LiteralPath $from -PathType Leaf)) { continue }
  if (-not (Test-Path -LiteralPath $to -PathType Leaf) -or (Test-Path -LiteralPath $from)) { $skip++; continue }
  # File e cartelle veri (niente collegamenti) fino a Download, controllati subito prima di spostare.
  if (-not (Test-NoReparse $to $dl)) { $skip++; continue }
  [void]$coppieU.Add($to); [void]$coppieU.Add($from)
}
# tutti insieme, senza seguire giunzioni (file_sicuro.go): un Tasso.exe per file era troppo lento
if ($coppieU.Count) {
  $okU = New-Object 'System.Collections.Generic.HashSet[string]' ([StringComparer]::OrdinalIgnoreCase)
  foreach ($o in @(Invoke-TassoFile 'sposta' ([string[]]$coppieU.ToArray()))) { [void]$okU.Add([string]$o) }
  for ($i = 0; $i + 1 -lt $coppieU.Count; $i += 2) { if ($okU.Contains([string]$coppieU[$i + 1])) { $back++ } else { $nonMossi++ } }
}
# 3.3.4: l'elenco si segna "annullato" solo se non resta niente da rimettere. Prima lo era sempre: se i
# file erano in uso (o Tasso non li aveva spostati) non si poteva più riprovare.
if ($nonMossi -eq 0) { [void](Rename-Safe $last[0].FullName ($last[0].BaseName + '-annullato.tsv')) }
# Le cartelle create dal riordino che sono rimaste vuote le tolgo (mai un collegamento).
foreach ($c in $nomi) {
  $d = Join-Path $dl $c
  if ((Test-Path -LiteralPath $d -PathType Container) -and (Test-NoReparse $d $dl) -and -not (Get-ChildItem -LiteralPath $d -Force -ErrorAction SilentlyContinue | Select-Object -First 1)) { [void](Invoke-TassoFile 'togli' @($d)) }
}
Say ('Rimessi nella cartella Download: ' + $back + ' file.')
if ($nonMossi) {
  Say ('File che non sono riuscito a spostare: ' + $nonMossi + '. Chiudi i programmi che li usano e ripeti "Annulla il riordino dei Download".')
  if ($back -gt 0) { [Console]::Out.WriteLine('PARTE') } else { [Console]::Out.WriteLine('FAILED') }
}
if ($skip) { Say ('Lasciati dove sono: ' + $skip + ' (li avevi già spostati, rinominati o cancellati, oppure al loro posto c''è un file nuovo con lo stesso nome).') }
`},
	{ID: "apps", Name: "Aggiornamento programmi", Desc: "Gli aggiornamenti dei programmi si scelgono in Programmi › Aggiornamenti: lì restano fuori quelli che hai escluso.", Level: 0, Minutes: 0.1, Timeout: 1 * time.Minute, Script: `
# C2A-1: niente più "winget upgrade --all": aggiornava anche i programmi esclusi in Programmi › Aggiornamenti
# (e quelli del lavoro). Chi lancia ancora questo passaggio (vecchi collegamenti) viene mandato lì.
Say 'Gli aggiornamenti dei programmi si scelgono in Programmi › Aggiornamenti: lì restano fuori quelli che hai escluso.'
[Console]::Out.WriteLine('SKIPPED')
`},
	{ID: "drivers", Name: "Aggiornamento driver", Desc: "Driver certificati da Microsoft tramite Windows Update.", Level: 3, Minutes: 6, Timeout: 30 * time.Minute, Script: `
$Criteria = "IsInstalled=0 and Type='Driver' and IsHidden=0 and BrowseOnly=0"
$NothingMsg = 'I driver risultano già aggiornati.'
$SkipDisplay = $true
# Un driver di rete o audio sbagliato può lasciare il PC senza internet o senza suono: prima di
# installare voglio un punto di ripristino (quello della pulizia di poco fa va bene). Senza, salto.
if (-not (Ensure-RestorePoint 'Tasso - prima dei driver di Windows Update')) { Say 'Non sono riuscito a creare un punto di ripristino: per sicurezza non installo i driver adesso. Controlla che "Protezione sistema" sia attiva e riprova.'; [Console]::Out.WriteLine('SKIPPED'); return }
` + windowsUpdateScript},
	{ID: "winupdate", Name: "Aggiornamenti di Windows", Desc: "Installa gli aggiornamenti di sicurezza e di sistema.", Level: 3, Minutes: 12, Timeout: 60 * time.Minute, Script: `
# 3.1.1: se Windows aspetta già un riavvio per finire un aggiornamento, cercarne altri adesso non
# serve (e spesso resta appeso): salto e lo segnalo, così il riavvio di fine pulizia ha senso.
if ((Test-Path -LiteralPath 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Component Based Servicing\RebootPending') -or (Test-Path -LiteralPath 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\WindowsUpdate\Auto Update\RebootRequired')) { Say 'Windows aspetta già un riavvio per finire un aggiornamento: salto questo passaggio. Dopo il riavvio Windows lo finisce da solo.'; [Console]::Out.WriteLine('REBOOT'); [Console]::Out.WriteLine('SKIPPED'); return }
# Pausa scelta dall'utente in Impostazioni > Windows Update: la rispetto (anche nella pulizia programmata).
# La pausa della Modalità riunione (quella di Tasso, stessa scadenza di "wufine") non blocca.
$wuUx = 'HKLM:\SOFTWARE\Microsoft\WindowsUpdate\UX\Settings'
$wuRiun = ''; try { $wuRf = Join-Path $(if ($TassoCartella) { $TassoCartella } else { Join-Path ([Environment]::GetFolderPath('ProgramFiles')) 'Tasso' }) ('lavoro\ufficio\riunione-' + [Security.Principal.WindowsIdentity]::GetCurrent().User.Value + '.json'); if (Test-Path -LiteralPath $wuRf) { $wuRiun = [string](Get-Content -LiteralPath $wuRf -Raw | ConvertFrom-Json).wufine } } catch {}
foreach ($wuNm in 'PauseUpdatesExpiryTime','PauseQualityUpdatesEndTime') {
  $wuEx = ''; try { $wuEx = [string](Get-ItemProperty -LiteralPath $wuUx -Name $wuNm -ErrorAction Stop).$wuNm } catch {}
  if ($wuEx -and $wuEx -ne $wuRiun) { try { if ([DateTime]::Parse($wuEx).ToUniversalTime() -gt (Get-Date).ToUniversalTime()) { Say 'Gli aggiornamenti di Windows sono in pausa (l''hai scelto tu in Impostazioni > Windows Update): non li installo. Quando togli la pausa li installo alla prossima pulizia.'; [Console]::Out.WriteLine('SKIPPED'); return } } catch {} }
}
$Criteria = "IsInstalled=0 and Type='Software' and IsHidden=0 and BrowseOnly=0"
$NothingMsg = 'Windows è già aggiornato.'
` + windowsUpdateScript},
	{ID: "startup", Name: "Programmi all'avvio", Desc: "Ti mostra quali programmi partono all'accensione: quelli che non usi possono rallentare il PC.", Level: 3, Minutes: 0.2, Timeout: 3 * time.Minute, Script: `
$all = @(Get-TassoStartup)
$on = @($all | Where-Object { $_.enabled })
$off = @($all | Where-Object { -not $_.enabled })
Say ('Programmi che partono all''accensione: ' + $on.Count + ' (altri ' + $off.Count + ' sono già spenti)')
foreach ($s in $on) { Say (' - ' + $s.name) }
if ($on.Count -gt 5) { Say 'Consiglio: Tasso > Pulisci e ripara > Avvio del PC > spegni quelli che non usi.' }
`},
	{ID: "disk_health", Name: "Salute dei dischi", Desc: "Controlla stato, usura e temperatura di SSD e dischi.", Level: 3, Minutes: 0.3, Timeout: 3 * time.Minute, Script: `
# Un disco esterno o un lettore difettoso può far restare appesa la lettura: al massimo 90 secondi.
$disks = Invoke-Limited { Get-PhysicalDisk | ForEach-Object { [pscustomobject]@{ D = $_; R = ($_ | Get-StorageReliabilityCounter) } } } 90 'Salute dei dischi'
if ($TassoLento) { Say 'Windows non risponde sulla salute dei dischi: salto, riprova più tardi.'; [Console]::Out.WriteLine('SKIPPED'); return }
# 3.3.4: nessun disco letto = controllo non fatto (prima restava la spunta verde senza una parola)
if (-not @($disks | Where-Object { $_ -and $_.D }).Count) { Say 'Windows non mi dice niente sui dischi: controllo non fatto, riprova più tardi.'; [Console]::Out.WriteLine('SKIPPED'); return }
foreach ($x in @($disks)) {
  if (-not $x) { continue }
  $r = $x.R; $d = $x.D
  $t = ''; if ($r.Temperature) { $t = ', ' + $r.Temperature + ' gradi' }
  # C1A-14/C2A-3: chiavette, schede SD e MMC non dicono la loro usura (Windows risponde 0): non la scrivo.
  $esterna = ([string]$d.BusType -match '^(USB|SD|MMC|7|12|13)$')
  $w = ''; if ($r.Wear -ne $null -and -not $esterna) { $w = ', usura ' + $r.Wear + '%' }
  $h = [string]$d.HealthStatus
  # 3.3.4: letti da Invoke-Limited arrivano i numeri di Windows (0, 1, 2), non le parole: si leggeva "Disco: 0" e un
  # disco a rischio non aveva l'avviso.
  if ($h -in @('Healthy', '0')) { $h = 'in salute' } elseif ($h -in @('Warning', '1')) { $h = 'ATTENZIONE, da tenere d''occhio' } elseif ($h -in @('Unhealthy', '2')) { $h = 'A RISCHIO: fai subito un backup dei tuoi file' } else { $h = 'stato non detto da Windows' }
  $mt = [string]$d.MediaType; $tipo = ''
  if ($mt -in @('SSD', '4')) { $tipo = ' (SSD)' } elseif ($mt -in @('HDD', '3')) { $tipo = ' (' + 'disco meccanico (HDD)' + ')' }
  Say ($d.FriendlyName + $tipo + ': ' + $h + $w + $t)
}
`},
	{ID: "dism_cleanup", Name: "Pulizia componenti di Windows", Desc: "Rimuove le versioni vecchie dei componenti di sistema.", Level: 3, Minutes: 10, Timeout: 40 * time.Minute, Script: `
if (Skip-AutoOnBattery) { return }
$drive = Get-PSDrive -Name ($TassoSysDrive.TrimEnd(':'))
$before = [long]$drive.Free
# 3.3.2: stesso controllo della cache di Windows Update ($TassoWUOccupato, deciso da Tasso).
if ($TassoWUOccupato -eq 'riavvio') { Say 'Windows sta aspettando un riavvio per finire un aggiornamento: adesso questo passaggio non funzionerebbe bene. Riavvia il PC e poi rifallo.'; [Console]::Out.WriteLine('REBOOT'); [Console]::Out.WriteLine('SKIPPED'); return }
if ($TassoWUOccupato) { Say 'Windows sta ancora lavorando ai suoi aggiornamenti: adesso la pulizia dei componenti non si può fare.'; [Console]::Out.WriteLine('SKIPPED'); return }
Say 'Pulizia componenti in corso (5-20 minuti)...'
$code = Run-Watch 'dism.exe' '/Online /English /Cleanup-Image /StartComponentCleanup' 'DISM' 2280
$after = [long](Get-PSDrive -Name ($TassoSysDrive.TrimEnd(':'))).Free
$f = [math]::Max(0, $after - $before)
Freed $f
if ($TassoLento) { Say ('Pulizia componenti fermata perché troppo lenta: liberati comunque ' + (Fmt $f) + '. Windows la rifà da solo quando il PC è inattivo.') }
elseif ($code -eq 0 -or $code -eq 3010) { Say ('Fatto, liberati ' + (Fmt $f)) }
else { Say ('DISM non è riuscito a finire la pulizia dei componenti (codice ' + $code + '), liberati ' + (Fmt $f) + '. Riprova dopo un riavvio.'); [Console]::Out.WriteLine('FAILED') }
`},
	{ID: "devices", Name: "Controllo periferiche", Desc: "Verifica che audio, rete, video e USB funzionino.", Level: 4, Minutes: 0.5, Timeout: 6 * time.Minute, Script: devicesScript()}, // 3.3.2: prova a sistemarle da sola (periferiche.go)
	{ID: "programs", Name: "Controllo di ogni programma", Desc: "Ripara le app di Windows danneggiate e trova i programmi rotti.", Level: 4, Minutes: 3, Timeout: 15 * time.Minute, Script: `
# 3.1: solo le app di questo account e solo quelle rotte davvero (non quelle che si stanno aggiornando);
# nella pulizia programmata non le tocco, perché Windows potrebbe aggiornarle proprio in quel momento.
$badApps = @()
if (-not $TassoAuto) { $badApps = @(Get-AppxPackage -ErrorAction SilentlyContinue | Where-Object { [string]$_.Status -match 'NeedsRemediation|Modified|Tampered|LicenseIssue' -and $_.InstallLocation }) }
if ($TassoAuto) { Say 'App di Windows: nella pulizia programmata non le controllo (lo faccio quando la avvii tu).' }
elseif ($badApps.Count -eq 0) { Say 'App di Windows: tutte a posto.' }
foreach ($p in $badApps) {
  Say ('Riparo: ' + $p.Name)
  # Al massimo 2 minuti per app: a volte Windows resta ad aspettare un'app aperta o un aggiornamento.
  $ok = Invoke-Limited { try { Add-AppxPackage -DisableDevelopmentMode -Register $A -ErrorAction Stop; 'ok' } catch { 'no' } } 120 '' (Join-Path $p.InstallLocation 'AppxManifest.xml')
  if ($TassoLento) { Say '   ci metteva troppo: la salto.' } elseif ([string]@($ok)[0] -eq 'ok') { Say '   riparata.' } else { Say '   non riuscita, prova a reinstallarla dal Microsoft Store.' }
}
$keys = @('HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\*', 'HKLM:\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\*', 'HKCU:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\*')
$progs = @(Get-ItemProperty $keys -ErrorAction SilentlyContinue | Where-Object { $_.DisplayName -and -not $_.SystemComponent })
$broken = @()
foreach ($p in $progs) {
  # G6-14: percorso senza virgolette e spazi; se il disco non c'è (esterno staccato) non lo do per rotto
  $loc = ([string]$p.InstallLocation).Trim().Trim('"').Trim()
  if (-not $loc) { continue }
  if ($loc -match '^[A-Za-z]:' -and -not (Test-Path -LiteralPath ($loc.Substring(0, 2) + '\'))) { continue }
  if (-not (Test-Path -LiteralPath $loc)) { $broken += $p.DisplayName }
}
Say ('Programmi installati: ' + $progs.Count)
if ($broken.Count -gt 0) {
  Say ('Programmi che risultano installati ma la loro cartella non esiste più (' + $broken.Count + '):')
  foreach ($b in $broken) { Say (' - ' + $b) }
  Say 'Puoi toglierli da Impostazioni > App > App installate.'
} else { Say 'Nessun programma rotto trovato.' }
`},
	{ID: "repair", Name: "Riparazione di Windows", Desc: "Ripara i file di Windows rovinati con gli strumenti ufficiali di Microsoft (DISM e SFC).", Level: 4, Minutes: 25, Timeout: 60 * time.Minute, Script: `
if (Skip-AutoOnBattery) { return }
if (Test-Path 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Component Based Servicing\RebootPending') { Say 'Windows sta aspettando un riavvio per finire un aggiornamento: adesso questo passaggio non funzionerebbe bene. Riavvia il PC e poi rifallo.'; [Console]::Out.WriteLine('REBOOT'); [Console]::Out.WriteLine('SKIPPED'); return }
Say 'Controllo e riparo l''immagine di Windows (DISM, 10-30 minuti)...'
if (-not (Wait-Servicing 120)) { Say 'Windows sta ancora installando aggiornamenti: salto la riparazione, rifalla più tardi (meglio dopo un riavvio).'; [Console]::Out.WriteLine('SKIPPED'); return }
# DISM al massimo 35 minuti, SFC al massimo 22: la barra segue la loro percentuale.
$c1 = Run-Watch 'dism.exe' '/Online /English /Cleanup-Image /RestoreHealth' 'DISM' 2100 0 0.55
$needReboot = $false
if ($TassoLento) { Say 'DISM era troppo lento (spesso è internet lenta): l''ho fermato. Passo al controllo dei file.' }
elseif ($c1 -eq 0) { Say 'Immagine di Windows a posto.' } elseif ($c1 -eq 3010) { Say 'Immagine di Windows riparata: serve un riavvio per finire.'; $needReboot = $true } else {
  # Con WSUS (o i file di riparazione forniti dall'azienda) DISM non trova i file anche con internet:
  # niente "riprova con internet" all'infinito.
  $wsus = $false; try { $wsus = ((Get-ItemProperty -LiteralPath 'HKLM:\SOFTWARE\Policies\Microsoft\Windows\WindowsUpdate\AU' -Name UseWUServer -ErrorAction Stop).UseWUServer -eq 1) } catch {}
  if ($wsus -or $c1 -eq -2146498529) { Say ('DISM non trova i file per la riparazione (codice ' + $c1 + '): su un PC dell''azienda li fornisce l''assistenza (IT). Se è il PC di casa, riprova con internet attivo.') }
  else { Say ('DISM non è riuscito a finire (codice ' + $c1 + '). Spesso succede senza internet: riprova con la connessione attiva.') }
  [Console]::Out.WriteLine('FAILED')
}
Say 'Controllo i file di sistema (SFC, 10-20 minuti)...'
$t0 = Get-Date
$c2 = Run-Watch 'sfc.exe' '/scannow' 'SFC' 1320 0.55 1
$sfcSlow = $TassoLento
if ($sfcSlow) { Say 'SFC era troppo lento: l''ho fermato. Rifai la riparazione da sola quando non ti serve il PC.' }
# SFC non dice il risultato con il codice: lo leggo dal suo registro (solo le righe scritte adesso).
$bad = 0; $fixed = 0; $seen = @{}
# SFC scrive "[SR] Verify complete" (CBS.log è sempre in inglese) solo quando ha finito il controllo.
$done = $false
try {
  foreach ($l in @(Get-Content -LiteralPath (Join-Path $TassoWin 'Logs\CBS\CBS.log') -Tail 40000 -ErrorAction Stop)) {
    if ($l -notmatch '\[SR\]') { continue }
    if ($l -match '^(\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2})') { try { if ([datetime]::ParseExact($Matches[1], 'yyyy-MM-dd HH:mm:ss', [Globalization.CultureInfo]::InvariantCulture) -lt $t0.AddMinutes(-1)) { continue } } catch {} }
    # Lo stesso file compare in più righe: lo conto una volta sola.
    $key = ($l -replace '^.*?\[SR\]\s*', '') -replace '\s+', ' '
    if ($l -match 'Verify complete') { $done = $true }
    if ($l -match 'Cannot repair') { $m2 = [regex]::Match($key, '\[l:\d+\]"?[^"\]]+').Value; if (-not $m2) { $m2 = $key }; $k2 = 'b|' + $m2; if (-not $seen.ContainsKey($k2)) { $seen[$k2] = 1; $bad++ } }
    elseif ($l -match 'Repairing corrupted file|Repaired file') { $m2 = [regex]::Match($key, '\[l:\d+\]"?[^"\]]+').Value; if (-not $m2) { $m2 = $key }; $k2 = 'f|' + $m2; if (-not $seen.ContainsKey($k2)) { $seen[$k2] = 1; $fixed++ } }
  }
} catch {}
if ($bad -gt 0) { Say ('SFC ha trovato file rovinati che non è riuscito a riparare (' + $bad + '). Riavvia e rifai la riparazione; se resta così, conviene Ripristina Windows mantenendo i file.'); [Console]::Out.WriteLine('FAILED') }
elseif ($fixed -gt 0) { Say ('SFC ha trovato e riparato ' + $fixed + ' file di sistema. Riavvia il PC per finire.') }
elseif (-not $sfcSlow -and $done) { Say 'File di sistema: nessun problema trovato.' }
elseif (-not $sfcSlow) { Say ('SFC non è riuscito a controllare i file (codice ' + $c2 + '). Riavvia il PC e rifai la riparazione.'); [Console]::Out.WriteLine('FAILED') }
if ($needReboot -or $bad -gt 0 -or $fixed -gt 0) { [Console]::Out.WriteLine('REBOOT') }
`},
	{ID: "chkdsk", Name: "Controllo errori del disco", Desc: "Controlla il disco di sistema mentre usi il PC. Se trova errori gravi te lo dice; la riparazione al riavvio la prenota solo se avvii il controllo da solo o da Risolvi un problema, mai dentro una pulizia.", Level: 4, Minutes: 4, Timeout: 30 * time.Minute, Script: `
if (Skip-AutoOnBattery) { return }
Say ('Controllo il disco ' + $TassoSysDrive + '...')
$dl = $TassoSysDrive.TrimEnd(':')
$r = $null
$rr = Invoke-Limited { try { [string](Repair-Volume -DriveLetter $A -Scan -ErrorAction Stop) } catch { 'ERR' } } 1500 'Controllo del disco' $dl
if ($TassoLento) { Say 'Il controllo del disco ci metteva troppo: l''ho lasciato perdere. Riprova da solo quando non ti serve il PC.'; return }
$r = [string]@($rr)[0]
if (-not $r -or $r -eq 'ERR') { Say 'Il controllo del disco non è riuscito adesso (forse Windows sta già controllando il disco). Riprova più tardi.'; [Console]::Out.WriteLine('FAILED'); return }
switch ([string]$r) {
  'NoErrorsFound' { Say 'Nessun errore sul disco.' }
  'SpotFixNeeded' {
    Say 'Trovati piccoli errori: li sistemo subito (pochi secondi, senza riavviare)...'
    $f = [string]@(Invoke-Limited { try { [string](Repair-Volume -DriveLetter $A -SpotFix -ErrorAction Stop) } catch { 'ERR' } } 300 '' $dl)[0]
    if ($f -eq 'NoErrorsFound') { Say 'Errori del disco sistemati.' } else { Say 'Errori segnati: Windows li sistema al prossimo riavvio.'; [Console]::Out.WriteLine('REBOOT') }
  }
  'FullRepairNeeded' {
    Say 'ATTENZIONE: il disco ha errori che si riparano solo al riavvio. Prima di tutto fai una copia dei tuoi file importanti (chiavetta, disco esterno o OneDrive).'
    if ($TassoAuto -or -not $TassoSingle) { Say 'Non prenoto la riparazione dentro una pulizia: prima fai il backup, poi avvia da solo "Controllo errori del disco".'; [Console]::Out.WriteLine('FAILED'); return }
    $sched = $false; try { [void](Repair-Volume -DriveLetter $dl -OfflineScanAndFix -ErrorAction Stop); $sched = $true } catch {}
    if ($sched) { Say ('Ho prenotato la riparazione: Windows la fa al prossimo riavvio (può metterci qualche minuto, non spegnere il PC). Se vuoi annullarla per fare prima il backup, nel Prompt dei comandi come amministratore scrivi: chkntfs /x ' + $TassoSysDrive); [Console]::Out.WriteLine('REBOOT') }
    else { Say ('Non sono riuscito a prenotare la riparazione. Dopo il backup, apri il Prompt dei comandi come amministratore e scrivi: chkdsk ' + $dl + ': /f'); [Console]::Out.WriteLine('FAILED') }
  }
  default { Say ('Controllo finito (risultato: ' + $r + ').') }
}
`},
	{ID: "optimize", Name: "Deframmentazione / TRIM", Desc: "Riordina i dischi vecchi (meccanici) e fa la manutenzione di quelli veloci (SSD).", Level: 3, Minutes: 5, Timeout: 30 * time.Minute, Script: `
if (Skip-AutoOnBattery) { return }
Say 'Ottimizzo i dischi (sui dischi meccanici può volerci un po'')...'
# Solo i dischi interni fissi (niente chiavette, dischi esterni o di rete).
# L'elenco dei dischi può restare appeso con dischi difettosi: al massimo 90 secondi.
$letters = Invoke-Limited {
  $vols = @(Get-Volume -ErrorAction SilentlyContinue | Where-Object { $_.DriveType -eq 'Fixed' -and $_.DriveLetter -and $_.FileSystem -match 'NTFS|ReFS' })
  $usb = @{}
  try { foreach ($d in @(Get-Disk -ErrorAction Stop | Where-Object { [string]$_.BusType -in @('USB', '7') })) { foreach ($pp in @(Get-Partition -DiskNumber $d.Number -ErrorAction SilentlyContinue)) { if ($pp.DriveLetter) { $usb[[string]$pp.DriveLetter] = $true } } } } catch {}
  foreach ($v in $vols) { if (-not $usb.ContainsKey([string]$v.DriveLetter)) { [string]$v.DriveLetter } }
} 90
if ($TassoLento) { Say 'Windows non risponde sull''elenco dei dischi: salto, riprova più tardi.'; [Console]::Out.WriteLine('SKIPPED'); return }
$letters = @($letters | Where-Object { $_ })
$n = 0; $i = 0; $optErr = $false
foreach ($l in $letters) {
  # Ogni disco al massimo 20 minuti (un disco meccanico molto pieno può metterci ore): /U per la percentuale.
  $code = Run-Watch 'defrag.exe' ($l + ': /O /U') ('Disco ' + $l) 1200 ($i / $letters.Count) (($i + 1) / $letters.Count) -InParte
  $i++; $n++
  if ($TassoLento) { Say ('Disco ' + $l + ': fatto in parte, lo finisce Windows da solo con la sua ottimizzazione automatica.'); [Console]::Out.WriteLine('PARTE') }
  elseif ($code -eq 0) { Say ('Disco ' + $l + ': ottimizzato.') }
  else { Say ('Disco ' + $l + ': l''ottimizzazione non è riuscita (codice ' + $code + ').'); $optErr = $true }
  # 3.3.4: tempo finito con altri dischi da fare: lo dico, non li lascio indietro in silenzio
  if ((Time-Left) -lt 60) { if ($i -lt $letters.Count) { Say ('Gli altri dischi (' + (@($letters | Select-Object -Skip $i) -join ', ') + ') li fa Windows da solo con la sua ottimizzazione automatica.'); [Console]::Out.WriteLine('PARTE') }; break }
}
if ($n -eq 0) { Say 'Nessun disco interno da ottimizzare.' }
if ($optErr) { [Console]::Out.WriteLine('FAILED') }
`},
	{ID: "defender", Name: "Scansione antivirus", Desc: "Scansione rapida con Microsoft Defender.", Level: 3, Minutes: 4, Timeout: 20 * time.Minute, Script: `
$mp = Join-Path $env:ProgramFiles 'Windows Defender\MpCmdRun.exe'
if (-not (Test-Path -LiteralPath $mp)) { Say 'Microsoft Defender non trovato: salto.'; [Console]::Out.WriteLine('SKIPPED'); return }
# C2B-2: con un altro antivirus Defender è spento e MpCmdRun esce con 2 anche se la scansione non è
# partita (2 vuol dire anche "errore"): prima guardo se è acceso, e le minacce le leggo da Defender.
$mpS = $null; try { $mpS = Get-MpComputerStatus -ErrorAction Stop } catch {}
if (-not $mpS -or -not $mpS.AntivirusEnabled) { Say 'L''antivirus di Windows non è attivo: probabilmente usi un altro antivirus. Salto.'; [Console]::Out.WriteLine('SKIPPED'); return }
$t0 = (Get-Date).AddSeconds(-30)
Say 'Scansione rapida in corso...'
$code = Run-Watch $mp '-Scan -ScanType 1' 'Antivirus' 1080
if ($TassoLento) { Say 'La scansione ci metteva troppo: l''ho fermata. Defender continua comunque a proteggerti in tempo reale.'; return }
# minacce nuove o viste di nuovo durante questa scansione
$th = @(); try { $th = @(Get-MpThreatDetection -ErrorAction Stop | Where-Object { ($_.InitialDetectionTime -and [datetime]$_.InitialDetectionTime -ge $t0) -or ($_.LastThreatStatusChangeTime -and [datetime]$_.LastThreatStatusChangeTime -ge $t0) }) } catch {}
if ($th.Count) { Say ('ATTENZIONE: trovate minacce (' + $th.Count + '). Apri Sicurezza di Windows > Cronologia protezione per i dettagli.') }
elseif ($code -eq 0) { Say 'Nessuna minaccia trovata.' }
else { Say ('La scansione non è riuscita (codice ' + $code + '). Defender continua comunque a proteggerti in tempo reale.'); [Console]::Out.WriteLine('FAILED') }
`},
	{ID: "browser_ext", Name: "Controllo estensioni dei browser", Desc: "Elenca le estensioni di Chrome, Edge e Brave: se non ne riconosci una, toglila.", Level: 3, Minutes: 0.3, Timeout: 3 * time.Minute, Script: `
function Get-ExtName([string]$dir) {
  $man = Join-Path $dir 'manifest.json'
  if (-not (Test-Path -LiteralPath $man)) { return $null }
  try { $j = Get-Content -Raw -Encoding UTF8 -LiteralPath $man | ConvertFrom-Json } catch { return $null }
  $n = [string]$j.name
  if ($n -match '^__MSG_(.+)__$') {
    $key = $Matches[1]
    foreach ($loc in @('it', 'en', 'en_US', [string]$j.default_locale)) {
      if (-not $loc) { continue }
      $mf = Join-Path $dir ('_locales\' + $loc + '\messages.json')
      if (Test-Path -LiteralPath $mf) {
        try { $m = Get-Content -Raw -Encoding UTF8 -LiteralPath $mf | ConvertFrom-Json; foreach ($pr in $m.PSObject.Properties) { if ($pr.Name -ieq $key) { return [string]$pr.Value.message } } } catch {}
      }
    }
  }
  return $n
}
` + psBrowserRoots + `
$total = 0
foreach ($b in $BrowserRoots) {
  if ($b.Label -eq 'Firefox' -or $b.Label -eq 'Opera') { continue }
  if (-not (Test-Path -LiteralPath $b.Root)) { continue }
  $names = New-Object System.Collections.ArrayList
  Get-ChildItem -LiteralPath $b.Root -Directory -Force -ErrorAction SilentlyContinue | ForEach-Object {
    $ext = Join-Path $_.FullName 'Extensions'
    if (-not (Test-Path -LiteralPath $ext)) { return }
    Get-ChildItem -LiteralPath $ext -Directory -ErrorAction SilentlyContinue | ForEach-Object {
      $ver = Get-ChildItem -LiteralPath $_.FullName -Directory -ErrorAction SilentlyContinue | Sort-Object Name -Descending | Select-Object -First 1
      if ($ver) { $nm = Get-ExtName $ver.FullName; if ($nm -and $nm -notmatch '^(Chrome|Microsoft Edge|Edge) ' -and -not $names.Contains($nm)) { [void]$names.Add($nm) } }
    }
  }
  if ($names.Count -gt 0) {
    Say ($b.Label + ': ' + $names.Count + ' estensioni')
    foreach ($n in $names) { Say (' - ' + $n) }
    $total += $names.Count
  }
}
if ($total -eq 0) { Say 'Nessuna estensione trovata.' } else { Say 'Se una di queste non l''hai messa tu, toglila dal menu Estensioni del browser.' }
`},
	{ID: "turbo", Name: "Turbo: libera il PC per giocare", Desc: "Chiude con gentilezza i programmi in background che non servono mentre giochi (OneDrive, Teams, Skype...), solo se non hanno una finestra aperta: una chiamata o un lavoro in corso non si toccano. Si riaprono al prossimo avvio.", Level: 0, Minutes: 0.2, Timeout: 3 * time.Minute, Script: `
$names = @('OneDrive', 'Teams', 'ms-teams', 'Skype', 'PhoneExperienceHost', 'YourPhone', 'Widgets', 'GoogleDriveFS', 'Dropbox', 'CCXProcess', 'Creative Cloud', 'AdobeCollabSync', 'Cortana')
$freed = [long]0; $closed = New-Object System.Collections.ArrayList; $kept = New-Object System.Collections.ArrayList
$mySession = (Get-Process -Id $PID).SessionId
Add-Type -Namespace TassoTurbo -Name W -MemberDefinition '[DllImport("user32.dll")] public static extern bool EnumWindows(EnumProc f, IntPtr l); public delegate bool EnumProc(IntPtr h, IntPtr l); [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h); [DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr h, out uint p);' -ErrorAction SilentlyContinue
# Processi con almeno una finestra visibile (anche ridotta a icona): una riunione di Teams, una
# chiamata di Skype o una finestra di OneDrive aperta non si chiudono mai.
$withWin = @{}
try { [void][TassoTurbo.W]::EnumWindows({ param($h, $l) if ([TassoTurbo.W]::IsWindowVisible($h)) { $wp = [uint32]0; [void][TassoTurbo.W]::GetWindowThreadProcessId($h, [ref]$wp); $withWin[[int]$wp] = $true }; return $true }, [IntPtr]::Zero) } catch {}
$tk = Join-Path $TassoSys32 'taskkill.exe'
foreach ($n in $names) {
  # Solo i programmi del tuo account (non quelli di altri utenti collegati allo stesso PC).
  $ps = @(Get-Process -Name $n -ErrorAction SilentlyContinue | Where-Object { $_.SessionId -eq $mySession })
  if ($ps.Count -eq 0) { continue }
  if (@($ps | Where-Object { $withWin.ContainsKey([int]$_.Id) -or $_.MainWindowHandle -ne [IntPtr]::Zero }).Count -gt 0) { [void]$kept.Add($n); continue }
  $mem = [long](($ps | Measure-Object -Property PrivateMemorySize64 -Sum).Sum)
  # Chiusura normale (senza /F), come la X: finiscono di salvare o di caricare.
  foreach ($p in $ps) { [void](Run-Hidden $tk ('/PID ' + $p.Id)) }
  for ($i = 0; $i -lt 16 -and @(Get-Process -Name $n -ErrorAction SilentlyContinue | Where-Object { $_.SessionId -eq $mySession }).Count -gt 0; $i++) { Start-Sleep -Milliseconds 500 }
  if (@(Get-Process -Name $n -ErrorAction SilentlyContinue | Where-Object { $_.SessionId -eq $mySession }).Count -eq 0) { $freed += $mem; [void]$closed.Add($n) } else { [void]$kept.Add($n) }
}
if ($closed.Count -eq 0) { Say 'Nessun programma inutile da chiudere in background: il PC è già libero.' }
else { Say ('Chiusi: ' + ($closed -join ', ')); Say ('Memoria liberata: ' + (Fmt $freed)) }
if ($kept.Count) { Say ('Lasciati aperti (hanno una finestra aperta o non si sono chiusi da soli): ' + ($kept -join ', ') + '.') }
`},
	{ID: "fix_audio", Name: "Risolvi problemi audio", Desc: "Riavvia i servizi audio di Windows e controlla le schede audio.", Level: 0, Minutes: 0.3, Timeout: 3 * time.Minute, Script: `
# Senza permessi Restart-Service non riesce (senza dirlo): niente "Riavvio" falso.
$TassoAdmin = $false; try { $TassoAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator) } catch {}
# Servizio audio disattivato apposta: riavviare non serve (e nemmeno riavviare il PC). Tasso non lo riaccende da solo, dice come si fa.
$off = @(Get-Service -Name AudioEndpointBuilder, Audiosrv -ErrorAction SilentlyContinue | Where-Object { [string]$_.StartType -eq 'Disabled' })
foreach ($o in $off) { Say ('Il servizio "' + $o.DisplayName + '" è disattivato in Windows (qualcuno l''ha spento apposta): Tasso non lo riaccende, e senza di lui non c''è suono. Per riaccenderlo: Start > scrivi "Servizi" > ' + $o.DisplayName + ' > Tipo di avvio: Automatico > Avvia.') }
if (-not $off.Count) {
  if ($TassoAdmin) {
    Say 'Riavvio i servizi audio...'
    # 3.3.3: Restart-Service può restare appeso: fermo e riaccendo con un tempo massimo
    [void](Stop-ServiceLimited @('Audiosrv', 'AudioEndpointBuilder') 30)
    Start-ServiceQuick @('AudioEndpointBuilder', 'Audiosrv')
    Start-Sleep -Seconds 2
  } else { Say 'L''audio di Windows lo può riavviare solo un amministratore: prova a staccare e riattaccare il dispositivo, o riavvia il PC.' }
  $au = @(Get-Service -Name AudioEndpointBuilder, Audiosrv -ErrorAction SilentlyContinue)
  if ($au.Count -eq 2 -and -not @($au | Where-Object { $_.Status -ne 'Running' }).Count) { Say 'Servizio audio di Windows: attivo.' } else { Say 'ATTENZIONE: il servizio audio non è partito. Prova a riavviare il PC.'; [Console]::Out.WriteLine('FAILED') }  # 3.3.5: niente spunta verde
}
$dev = @(Get-CimInstance Win32_SoundDevice -ErrorAction SilentlyContinue)
foreach ($d in $dev) { $st = 'ok'; if ($d.ConfigManagerErrorCode -ne 0) { $st = 'PROBLEMA (codice ' + $d.ConfigManagerErrorCode + '): reinstalla il driver audio' }; Say ($d.Name + ': ' + $st) }
if ($dev.Count -eq 0) { Say 'Nessuna scheda audio trovata: controlla che casse o cuffie siano collegate.' }
Say 'Se ancora non senti nulla: clic sull''icona del volume e controlla quale uscita è scelta.'
`},
	{ID: "fix_net", Name: "Risolvi problemi di internet", Desc: "Svuota la cache, rinnova la connessione e ripristina le impostazioni di rete. Internet si stacca per qualche secondo.", Level: 0, Minutes: 0.5, Timeout: 8 * time.Minute, Script: ofs(`
Say 'Svuoto la cache DNS...'
$dnsOk = $true; try { Clear-DnsClientCache -ErrorAction Stop } catch { $dnsOk = $false }
# ipconfig /flushdns va anche senza i permessi da amministratore.
if (-not $TassoAdmin -or -not $dnsOk) { if ((Run-Hidden 'ipconfig.exe' '/flushdns') -eq 0) { $dnsOk = $true } }
# Wi-Fi con pagina di accesso (hotel, treno, aeroporto): non è un guasto della rete, si accede dal browser.
if (Test-Portale) { Say 'Questo Wi-Fi chiede di accedere da una sua pagina (hotel, treno, aeroporto): apri il browser e accedi. Tasso non cambia la rete.'; return }
# Se internet funziona già non cambio niente: il ripristino della rete non si può annullare
# (azzera il catalogo Winsock, dove si agganciano filtri web, controlli per i ragazzi e vecchie VPN).
if (Test-Internet) { if ($dnsOk) { Say 'Internet funziona già: ho solo svuotato la cache DNS. Non tocco le impostazioni di rete.' } else { Say 'Internet funziona già: non tocco le impostazioni di rete.' }; Say 'Se non si apre un solo sito: prova un altro browser, oppure in Ufficio "Un sito di lavoro è bloccato senza motivo".'; return }
# Senza permessi Windows rifiuta ipconfig /release e /renew e il ripristino della rete (senza dirlo): niente "ho rinnovato" falso.
if (-not $TassoAdmin) { Say 'Internet non va. Rinnovare l''indirizzo e ripristinare la rete lo può fare solo un amministratore: riavvia il PC e il modem; sul PC dell''ufficio chiedi all''assistenza (IT).'; [Console]::Out.WriteLine('FAILED'); return }
# Con una VPN accesa "/release" staccherebbe anche la VPN (per esempio OpenVPN con DHCP): lo salto.
$vpn = @(Get-NetAdapter -ErrorAction SilentlyContinue | Where-Object { [string]$_.Status -eq 'Up' -and $_.InterfaceDescription -match 'VPN|TAP-|WireGuard|Fortinet|Cisco|AnyConnect|GlobalProtect|PANGP|Pulse|SonicWall|OpenVPN|Check Point' })
if ($vpn.Count) { Say 'C''è una VPN accesa: non stacco l''indirizzo di rete (staccherebbe anche la VPN). Rinnovo e basta.'; [void](Run-Hidden 'ipconfig.exe' '/renew') }
else {
  Say 'Rinnovo l''indirizzo di rete (internet si stacca per qualche secondo)...'
  [void](Run-Hidden 'ipconfig.exe' '/release')
  [void](Run-Hidden 'ipconfig.exe' '/renew')
}
Start-Sleep -Seconds 3
if (Test-Internet) { Say 'Connessione a internet: funziona. Bastava rinnovare l''indirizzo: non tocco le altre impostazioni di rete.'; return }
# Il ripristino vero (Winsock e TCP/IP) non si annulla: prima un punto di ripristino. Senza, non lo faccio.
if (-not (Ensure-RestorePoint 'Tasso - prima del ripristino della rete')) {
  Say 'Non sono riuscito a creare un punto di ripristino: per sicurezza non ripristino le impostazioni di rete di Windows. Ho svuotato la cache DNS e rinnovato l''indirizzo.'
  Say 'Internet non risponde ancora: riavvia il PC e, se serve, anche il modem.'
  [Console]::Out.WriteLine('FAILED')
  return
}
Say 'Ripristino le impostazioni di rete di Windows...'
[void](Run-Hidden 'netsh.exe' 'winsock reset')
# "int ip reset" rimette tutte le schede in automatico: cancellerebbe un indirizzo IP fisso o dei DNS
# scelti a mano (tipico nei PC d'ufficio), anche su schede virtuali (Hyper-V "vEthernet") e in IPv6.
# In quel caso lo salto.
$manual = $false
try {
  # Tutte le schede, anche quelle virtuali, IPv4 e IPv6 (senza "-Physical": l'IP fisso di Hyper-V sta su "vEthernet").
  if (@(Get-NetIPAddress -ErrorAction Stop | Where-Object { [string]$_.PrefixOrigin -eq 'Manual' -and [string]$_.IPAddress -notmatch '^(127\.|::1$|fe80)' }).Count) { $manual = $true }
  foreach ($k in @('HKLM:\SYSTEM\CurrentControlSet\Services\Tcpip\Parameters\Interfaces', 'HKLM:\SYSTEM\CurrentControlSet\Services\Tcpip6\Parameters\Interfaces')) {
    foreach ($i in @(Get-ChildItem -LiteralPath $k -ErrorAction SilentlyContinue)) {
      $dns = Get-ItemProperty -LiteralPath $i.PSPath -ErrorAction SilentlyContinue
      if ($dns -and [string]$dns.NameServer) { $manual = $true }
    }
  }
} catch { $manual = $true }
if ($manual) { Say 'Il PC ha un indirizzo IP o dei DNS fissi (scelti a mano o messi da schede virtuali come WSL, Docker, Hyper-V): li lascio come sono (non faccio il ripristino completo della rete).' }
else { [void](Run-Hidden 'netsh.exe' 'int ip reset') }
Start-Sleep -Seconds 3
# Prova con una connessione vera (e con il proxy di Windows), non con il ping: molte reti e router lo bloccano.
$ok = Test-Internet
if ($ok) { Say 'Connessione a internet: funziona.' } else { Say 'Internet non risponde ancora: riavvia il PC e, se serve, anche il modem.' }
Say 'Per completare il ripristino serve un riavvio.'
[Console]::Out.WriteLine('REBOOT')
`)},
	{ID: "fix_print", SoloAdmin: true, Name: "Risolvi problemi di stampa", Desc: "Riavvia il servizio di stampa (spooler) e svuota la coda bloccata. Utile quando la stampante non stampa.", Level: 0, Minutes: 0.3, Timeout: 3 * time.Minute, Script: `
Say 'Fermo il servizio di stampa...'
# C2B-5: "riavviato" solo se si è fermato davvero (prima diceva riavviato anche senza averlo fermato)
$fermo = Stop-ServiceLimited @('Spooler') 45  # 3.3.3: con un tempo massimo (Stop-Service può restare appeso)
$q = Join-Path $TassoWin 'System32\spool\PRINTERS'
if (-not $fermo) { Say 'Il servizio di stampa non si è fermato, quindi la coda non la tocco.' }
elseif (Test-Path -LiteralPath $q) {
  Get-ChildItem -LiteralPath $q -Force -ErrorAction SilentlyContinue | ForEach-Object { Remove-Item -LiteralPath $_.FullName -Force -ErrorAction SilentlyContinue }
  # giro 4: "svuotata" solo se dentro non è rimasto niente
  if (@(Get-ChildItem -LiteralPath $q -Force -ErrorAction SilentlyContinue).Count) { Say 'Coda di stampa svuotata solo in parte: qualche file è ancora bloccato. Riavvia il PC e riprova.' }
  else { Say 'Coda di stampa svuotata.' }
}
$sv = Get-Service -Name Spooler -ErrorAction SilentlyContinue
if ($sv -and [string]$sv.StartType -eq 'Disabled') {
  Say 'Il servizio di stampa è disattivato in Windows (qualcuno l''ha spento apposta): Tasso non lo riaccende. Se non stampi va bene così. Per stampare: Start > scrivi "Servizi" > Spooler di stampa > Tipo di avvio: Automatico > Avvia.'
} else {
  Start-ServiceQuick @('Spooler')  # 3.3.3: senza restare appeso
  Start-Sleep -Seconds 2
  $sv = Get-Service -Name Spooler -ErrorAction SilentlyContinue
  if ($sv -and $sv.Status -eq 'Running' -and $fermo) { Say 'Servizio di stampa riavviato. Riprova a stampare.' }
  elseif ($sv -and $sv.Status -eq 'Running') { Say 'Il servizio di stampa è bloccato e non si è riavviato: riavvia il PC e riprova.'; [Console]::Out.WriteLine('FAILED') }
  else { Say 'Il servizio di stampa non è ripartito. Riavvia il PC e riprova; se non parte ancora, apri Start > scrivi "Servizi" > Spooler di stampa e guarda l''errore.'; [Console]::Out.WriteLine('FAILED') }
}
`},
	{ID: "fix_store", Name: "Risolvi problemi del Microsoft Store e delle app", Desc: "Svuota la cache del Microsoft Store e ripara lo Store quando le app non si aprono o non si aggiornano.", Level: 0, Minutes: 1, Timeout: 10 * time.Minute, Script: `
Say 'Svuoto la cache del Microsoft Store...'
try { Start-Process -FilePath 'wsreset.exe' -WindowStyle Hidden -ErrorAction Stop } catch {}
Start-Sleep -Seconds 3
Get-MyProcess WinStore.App | Stop-Process -Force -ErrorAction SilentlyContinue
Say 'Ripristino il Microsoft Store (può volerci un minuto)...'
$storeOk = $true
# G6-8: prima lo Store di questo account, e basta la versione più nuova (con più account la versione
# vecchia di un altro veniva rifiutata e il passaggio risultava "non riuscito" anche se era a posto).
$pk = @(Get-AppxPackage Microsoft.WindowsStore -ErrorAction SilentlyContinue)
if (-not $pk.Count) { $pk = @(Get-AppxPackage -AllUsers Microsoft.WindowsStore -ErrorAction SilentlyContinue) }
$pk = @($pk | Where-Object { $_.InstallLocation } | Sort-Object { try { [version]$_.Version } catch { [version]'0.0' } } -Descending | Select-Object -First 1)
if (-not $pk.Count) { $storeOk = $false }
foreach ($p in $pk) { try { Add-AppxPackage -DisableDevelopmentMode -Register ($p.InstallLocation + '\AppXManifest.xml') -ErrorAction Stop } catch { $storeOk = $false } }
if ($storeOk) { Say 'Fatto. Se un''app non si apriva ancora, prova a riavviare il PC.' }
else { Say 'Ho svuotato la cache dello Store, ma non sono riuscito a ripristinare lo Store: riavvia il PC e riprova.'; [Console]::Out.WriteLine('FAILED') }
`},
	{ID: "fix_search", Name: "Risolvi problemi di ricerca e menu Start", Desc: "Riavvia la ricerca di Windows e l'interfaccia del menu Start quando non rispondono o non trovano niente.", Level: 0, Minutes: 0.4, Timeout: 5 * time.Minute, Script: `
# Ricerca disattivata apposta (anche dall'ufficio): Tasso non la riaccende da solo, dice come si fa.
$ws = Get-Service -Name WSearch -ErrorAction SilentlyContinue
$cerca = $false
# C2B-5: la ricerca di Windows la può riavviare solo un amministratore (senza permessi diceva "riavviata" lo stesso)
$TassoAdmin = $false; try { $TassoAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator) } catch {}
if ($ws -and -not $TassoAdmin) {
  Say 'La ricerca di Windows la può riavviare solo un amministratore: riavvio solo il menu Start.'
} elseif ($ws -and [string]$ws.StartType -eq 'Disabled') {
  Say 'La ricerca di Windows è disattivata in Windows (qualcuno l''ha spenta apposta): Tasso non la riaccende. Per riaccenderla: Start > scrivi "Servizi" > Windows Search > Tipo di avvio: Automatico (avvio ritardato) > Avvia.'
} elseif ($ws) {
  Say 'Riavvio la ricerca di Windows...'
  # 3.3.3: Restart-Service può restare appeso: fermo e riaccendo con un tempo massimo
  $wsFermo = Stop-ServiceLimited @('WSearch') 45
  Start-ServiceQuick @('WSearch')
  Start-Sleep -Seconds 2
  $ws = Get-Service -Name WSearch -ErrorAction SilentlyContinue
  if ($ws -and $ws.Status -eq 'Running' -and $wsFermo) { $cerca = $true }
  elseif ($ws -and $ws.Status -eq 'Running') { Say 'La ricerca di Windows è bloccata e non si è riavviata: riavvia il PC e riprova.'; [Console]::Out.WriteLine('FAILED') }
  else { Say 'La ricerca di Windows non è ripartita: riavvia il PC e riprova.'; [Console]::Out.WriteLine('FAILED') }
}
Say 'Riavvio il menu Start e la barra...'
Get-MyProcess StartMenuExperienceHost | Stop-Process -Force -ErrorAction SilentlyContinue
Get-MyProcess SearchHost,SearchApp | Stop-Process -Force -ErrorAction SilentlyContinue
if ($cerca) { Say 'Fatto: ricerca e menu Start riavviati (si ricaricano da soli in qualche secondo).' }
else { Say 'Fatto: menu Start riavviato (si ricarica da solo in qualche secondo).' }
`},
	{ID: "fix_wu", SoloAdmin: true, Name: "Risolvi problemi di Windows Update", Desc: "Ripristina i componenti di Windows Update quando gli aggiornamenti si bloccano.", Level: 0, Minutes: 1, Timeout: 10 * time.Minute, Script: `
# Windows Update disattivato apposta (a volte lo fa l'ufficio): Tasso non lo riaccende e non tocca niente.
$wu = Get-Service -Name wuauserv -ErrorAction SilentlyContinue
if ($wu -and [string]$wu.StartType -eq 'Disabled') {
  Say 'Il servizio di Windows Update è disattivato in Windows (qualcuno l''ha spento apposta, a volte lo fa l''ufficio): Tasso non lo riaccende e non tocca niente. Per riaccenderlo: Start > scrivi "Servizi" > Windows Update > Tipo di avvio: Manuale > Avvia.'
  return
}
# 3.3.3: con Windows Update che sta installando (o aspetta un riavvio) non fermo i suoi servizi e non
# tocco le sue cartelle: stesso controllo della cache di Windows Update ($TassoWUOccupato, deciso da Tasso).
if ($TassoWUOccupato -eq 'riavvio') { Say 'Windows aspetta un riavvio per finire un aggiornamento: salto, per non disturbarlo. Rifallo dopo il riavvio.'; [Console]::Out.WriteLine('SKIPPED'); return }
if ($TassoWUOccupato) { Say 'Windows sta installando degli aggiornamenti proprio adesso: salto, per non disturbarlo. Rifallo più tardi.'; [Console]::Out.WriteLine('SKIPPED'); return }
$svcs = @('wuauserv', 'bits', 'cryptsvc', 'msiserver')
Say 'Fermo i servizi di Windows Update...'
# 3.3.3: Stop-Service aspetterebbe per sempre un servizio bloccato: al massimo 45 secondi ciascuno.
[void](Stop-ServiceLimited $svcs 45)
$sd = Join-Path $TassoWin 'SoftwareDistribution'
$cr = Join-Path $TassoWin 'System32\catroot2'
$wuFail = $false
foreach ($p in @($sd, $cr)) {
  $old = $p + '.old'
  if (Test-Path -LiteralPath $old) { Remove-Item -LiteralPath $old -Recurse -Force -ErrorAction SilentlyContinue }
  # Windows a volte rifà partire i servizi da solo: riprovo qualche volta.
  for ($i = 0; $i -lt 5 -and (Test-Path -LiteralPath $p); $i++) {
    [void](Stop-ServiceLimited $svcs 45)  # 3.3.3: con un tempo massimo
    Rename-Item -LiteralPath $p -NewName ((Split-Path $p -Leaf) + '.old') -ErrorAction SilentlyContinue
    if (Test-Path -LiteralPath $p) { Start-Sleep -Seconds 2 }
    # 3.3.5: rinominando la data resta quella vecchia, e i 7 giorni prima di toglierla sarebbero già passati
    elseif (Test-Path -LiteralPath $old) { try { [IO.Directory]::SetLastWriteTime($old, (Get-Date)) } catch {} }
  }
  if (Test-Path -LiteralPath $p) { $wuFail = $true }
}
Say 'Riavvio i servizi...'
Start-ServiceQuick $svcs  # 3.3.3: senza restare appeso
# 3.3.3: guardo tutti e quattro i servizi (non solo wuauserv); quelli disattivati apposta non contano
$wu = Get-Service -Name wuauserv -ErrorAction SilentlyContinue
$fermi = @(Get-Service -Name $svcs -ErrorAction SilentlyContinue | Where-Object { [string]$_.StartType -ne 'Disabled' -and [string]$_.Status -ne 'Running' })
if ($wuFail) { Say 'Non sono riuscito a ripristinare tutto: Windows teneva occupati i file. Riavvia il PC e premi di nuovo Risolvi.'; [Console]::Out.WriteLine('FAILED') }
elseif (-not $wu -or $fermi.Count) { Say 'Ho ripristinato i file di Windows Update, ma il servizio non è ripartito: riavvia il PC e riprova ad aggiornare.'; [Console]::Out.WriteLine('FAILED') }
else { Say 'Windows Update ripristinato: riprova ad aggiornare da Impostazioni > Windows Update.'; Say 'Le copie vecchie (cartelle .old) le tolgo con la pulizia (Cache di Windows Update) fra 7 giorni.' }
`},
	{ID: "wipe_free", Name: "Cancella lo spazio libero", Desc: "Sovrascrive lo spazio libero del disco di Windows (di solito C:), così i file già cancellati non si recuperano con i programmi di recupero. Restano le copie nei punti di ripristino di Windows. Può durare ore.", Level: 0, Minutes: 90, Timeout: 8 * time.Hour, Script: `
$ssd = $false
try { $pn = (Get-Partition -DriveLetter ($TassoSysDrive.TrimEnd(':')) -ErrorAction Stop | Get-Disk -ErrorAction Stop).Number; $ssd = [string](Get-PhysicalDisk -ErrorAction Stop | Where-Object { [string]$_.DeviceId -eq [string]$pn } | Select-Object -First 1).MediaType -in @('SSD', '4') } catch {}
if ($ssd) { Say 'Nota onesta: il tuo disco è un SSD. Sugli SSD Windows cancella già i file per davvero da solo (TRIM), quindi questo passaggio serve poco e consuma un po'' il disco. Lo faccio lo stesso, visto che l''hai chiesto.' }
Say ('Sovrascrivo lo spazio libero di ' + $TassoSysDrive + ' (può durare molto: meglio chiudere gli altri programmi, perché per qualche tempo il disco resta pieno e non si possono salvare file)...')
$code = Run-Hidden 'cipher.exe' ('/w:' + $TassoSysDrive + '\')
# Se cipher si ferma a metà lascia una cartella enorme: la tolgo sempre.
Remove-Safe (Join-Path ($TassoSysDrive + '\') 'EFSTMPWP')
if ($code -eq 0) {
  Say 'Fatto: lo spazio libero è stato sovrascritto.'
  # cipher /w non tocca le copie dei punti di ripristino (Copie shadow): lì i file cancellati prima restano.
  # Solo quelle del disco pulito: una copia di D: non può contenere i file cancellati da C:.
  $sc = -1
  try {
    $vid = [string](Get-CimInstance Win32_Volume -Filter ("DriveLetter='" + $TassoSysDrive + "'") -ErrorAction Stop | Select-Object -First 1).DeviceID
    if ($vid) { $sc = @(Get-CimInstance Win32_ShadowCopy -ErrorAction Stop | Where-Object { [string]$_.VolumeName -ieq $vid }).Count }
  } catch { $sc = -1 }
  if ($sc -gt 0) { Say ('Attenzione: ci sono ' + $sc + ' punti di ripristino che possono ancora contenere i file cancellati prima.') }
  elseif ($sc -lt 0) { Say 'Non riesco a contare i punti di ripristino: se ce ne sono, possono ancora contenere i file cancellati prima.' }
  Say 'Per vendere o regalare il PC la cosa più sicura è: Impostazioni > Sistema > Ripristino > Reimposta il PC > Rimuovi tutto > Pulisci l''unità.'
} else { Say ('Non è finito (codice ' + $code + '): lo spazio libero potrebbe non essere sovrascritto tutto.'); [Console]::Out.WriteLine('FAILED') }
`},
	{ID: "recover", Name: "Recupera file cancellati", Desc: "Apre il Cestino, installa lo strumento gratuito di Microsoft per recuperare i file (si usa scrivendo comandi) e apre la guida ufficiale passo passo. Installarlo scrive sul disco di Windows: se il file perso era lì ed è importantissimo, non avviare e chiedi aiuto.", Level: 0, Minutes: 1, Timeout: 20 * time.Minute, Script: `
Say 'Prima guarda nel Cestino: lo apro adesso.'
Start-Process 'explorer.exe' 'shell:RecycleBinFolder'
# Windows File Recovery è un'app dello Store: la cerco fra le app installate (il suo alias non è nel PATH di Tasso).
$w = @(Get-AppxPackage -Name 'Microsoft.WindowsFileRecovery' -ErrorAction SilentlyContinue).Count -gt 0
$messo = $false
if (-not $w) {
  $wg = Get-Winget
  if ($wg) {
    Say 'Installo Windows File Recovery (strumento gratuito di Microsoft)...'
    [void](Run-Hidden $wg 'install --id 9N26S50LN705 --source msstore --accept-source-agreements --accept-package-agreements --silent')
    # il risultato si controlla tra le app installate, non dal codice di winget
    $w = @(Get-AppxPackage -Name 'Microsoft.WindowsFileRecovery' -ErrorAction SilentlyContinue).Count -gt 0
    $messo = $w
  }
}
if ($w) { Say 'Windows File Recovery è installato: si usa scrivendo winfr in un Terminale aperto come amministratore (la guida qui sotto spiega i comandi).' }
else { Say 'Non sono riuscito a installare Windows File Recovery: lo trovi gratis nel Microsoft Store.' }
# La guida nella lingua di Tasso (la pagina si riconosce dal codice finale, il resto dell'indirizzo conta poco).
$loc = @{ it = 'it-it'; en = 'en-us'; es = 'es-es'; fr = 'fr-fr'; de = 'de-de' }[[string]$TassoLang]
if (-not $loc) { $loc = 'en-us' }
Start-Process -FilePath "$TassoWin\explorer.exe" -ArgumentList ('https://support.microsoft.com/' + $loc + '/windows/recuperare-file-persi-in-windows-10-61f5b28a-f5b8-3cc2-0f8e-a63cb4e1d4c4')
Say 'Ho aperto la guida ufficiale Microsoft: spiega passo passo come recuperare i file.'
Say 'Consiglio: non salvare nuovi file sul disco finché non hai recuperato quelli che ti servono.'
if ($messo) { Say 'Quando non ti serve più, Windows File Recovery si toglie da Impostazioni > App.' }
`},
	// I due passi Privacy girano in Go con il motore di Ottimizza tutto (privacy_win.go): com'era
	// salvato per ogni singolo valore, "ripristina" rimette i valori di prima.
	{ID: "privacy", Name: "Privacy: stop pubblicità e tracciamento", Desc: "Spegne pubblicità, suggerimenti e ID pubblicitario e riduce al minimo i dati inviati a Microsoft (da amministratore).", Level: 0, Minutes: 0.2, Timeout: 3 * time.Minute},
	{ID: "privacy_undo", Name: "Privacy: ripristina", Desc: "Rimette le impostazioni di privacy com'erano prima di Tasso.", Level: 0, Minutes: 0.2, Timeout: 3 * time.Minute},
}

var analyzeScript = psBrowserRoots + psAppCaches + pulizia.PSRegoleConto() + `
# L'anteprima conta con le stesse regole dei passaggi di pulizia (Tasso 3.1.1): se no promette spazio
# che la pulizia poi lascia apposta (file nuovi o in uso, Cestino recente, Windows Update al lavoro).
# Prova "in uso" come la pulizia (che apre il file per cancellarlo e, se un altro programma lo tiene
# aperto senza permetterlo, lo lascia): al massimo 8 secondi in tutto, poi conto senza la prova.
$inUsoFino = [DateTime]::UtcNow.AddSeconds(8)
function Test-InUso([string]$p, [switch]$Sempre) {
  # -Sempre: la prova si fa comunque (per le miniature, una decina di file che Esplora file tiene aperti).
  if (-not $Sempre -and [DateTime]::UtcNow -ge $inUsoFino) { return $false }
  try {
    $fs = New-Object IO.FileStream($p, [IO.FileMode]::Open, [Security.AccessControl.FileSystemRights]::Delete, ([IO.FileShare]::ReadWrite -bor [IO.FileShare]::Delete), 4096, [IO.FileOptions]::None)
    $fs.Dispose(); return $false
  } catch {
    $e = $_.Exception; while ($e.InnerException) { $e = $e.InnerException }
    # Solo "file usato da un altro processo" (0x20) o "bloccato" (0x21) vuol dire in uso; ogni altro errore no.
    $hr = $e.HResult -band 0xFFFF
    return ($e -is [IO.IOException] -and ($hr -eq 0x20 -or $hr -eq 0x21))
  }
}
function Get-SizePulibile([string]$p, [double]$hours, [switch]$InUso) {
  # fin331-11: conta solo quello che Clear-Folder toglierebbe davvero. Le stesse prove della pulizia
  # (cartella fra quelle che Tasso pulisce, niente percorsi di rete, niente giunzioni dalla radice
  # fidata) e, misurando, non entra nelle giunzioni (la pulizia toglie solo il collegamento).
  # $hours > 0: solo i file con modifica E creazione più vecchie di $hours ore, e non in uso.
  # 3.3.4: niente cartelle che la pulizia salta sempre ($TassoNomiSempre: salvataggi, browser interni dei
  # programmi); -InUso: la prova "in uso" anche senza limite di età.
  if (-not $p -or -not (Test-Path -LiteralPath $p)) { return [long]0 }
  $root = Get-SafeRoot $p
  if (-not $root) { return [long]0 }
  try { $full = [IO.Path]::GetFullPath($p).TrimEnd('\') } catch { return [long]0 }
  if (-not (Test-NoReparse $full $root)) { return [long]0 }
  $lim = $null; if ($hours -gt 0) { $lim = (Get-Date).AddHours(-$hours) }
  $t = [long]0; $st = New-Object System.Collections.Stack
  try { $st.Push((New-Object IO.DirectoryInfo $full)) } catch { return [long]0 }
  while ($st.Count) {
    $d = $st.Pop()
    try {
      foreach ($f in $d.EnumerateFiles()) {
        if ($TassoNomiSempre -contains $f.Name) { continue }
        if ($lim -and ($f.LastWriteTime -ge $lim -or $f.CreationTime -ge $lim)) { continue }
        if (($lim -or $InUso) -and (Test-InUso $f.FullName)) { continue }
        $t += [long]$f.Length
      }
    } catch {}
    try {
      foreach ($s in $d.EnumerateDirectories()) {
        if (($s.Attributes -band [IO.FileAttributes]::ReparsePoint) -or $TassoNomiSempre -contains $s.Name) { continue }
        $st.Push($s)
      }
    } catch {}
  }
  return $t
}
function Get-OldTempSize([string]$p, [double]$hours) {
  # Come Clear-Folder $p $hours: solo i file con modifica E creazione più vecchie di $hours ore, e non in uso.
  return (Get-SizePulibile $p $hours)
}
# Le cache che la pulizia svuota per intero (Clear-Folder senza età): stesse prove della pulizia.
function Get-CacheSize([string]$p) { return (Get-SizePulibile $p 0) }
$junk = [long]0
# Tasso 3.1.1: anche i byte per passaggio (chiavi = id dei passaggi), così la finestra di conferma
# somma solo quello che il livello scelto tocca davvero. junk resta il totale (Home e voto).
$cat = [ordered]@{ temp_user = [long]0; temp_win = [long]0; recycle = [long]0; thumbs = [long]0; browser = [long]0; wu_cache = [long]0; driver_leftovers = [long]0; extra_junk = [long]0; app_cache = [long]0; game_cache = [long]0; cleanmgr = [long]0 }
$cat.temp_user = Get-OldTempSize $TassoTempUtente 24
if ($TassoTempOriginale) { $cat.temp_user += Get-OldTempSize $TassoTempOriginale 24 }
$cat.temp_win = Get-OldTempSize (Join-Path $TassoWin 'Temp') 24
$junk += $cat.temp_user + $cat.temp_win
# Cache di Windows Update: con lo stesso controllo del passaggio wu_cache. Se Windows sta installando
# (o aspetta il riavvio) la pulizia la salta: la cifra va a parte (wuBusy), non nei file da togliere.
$wuBusy = [long]0
$wuSize = Get-FolderSize (Join-Path $TassoWin 'SoftwareDistribution\Download')
# 3.3.4: anche le copie .old che lo stesso passaggio toglie dopo 7 giorni (prima si liberavano senza essere promesse).
foreach ($o in @((Join-Path $TassoWin 'SoftwareDistribution.old'), (Join-Path $TassoWin 'System32\catroot2.old'))) {
  $di = Get-Item -LiteralPath $o -Force -ErrorAction SilentlyContinue
  if (-not $di -or -not $di.PSIsContainer -or $di.LastWriteTime -gt (Get-Date).AddDays(-7)) { continue }
  $wuSize += [math]::Max([long]0, (Get-FolderSizeQuick $o 20))
}
if ($TassoWUOccupato) { $wuBusy = $wuSize } else { $junk += $wuSize; $cat.wu_cache = $wuSize }
# Le cache della scheda video (shader) non si contano: nessun livello di pulizia le toglie (solo il passaggio a mano gpu_cache).
# Cache dei browser: un browser con una finestra aperta viene saltato dal passaggio "browser" (stesso test): a parte (browserOpen).
$browserOpen = [long]0
# I programmi aperti che la pulizia salta (browser e app con la loro cache): la Home dice quali chiudere e quanto si libera.
# $apertiDett: programma, passaggio che lo salta e byte che resterebbero, così la finestra della pulizia nomina solo quelli del livello scelto.
$apertiNomi = @(); $appOpen = [long]0; $apertiDett = @()
foreach ($b in $BrowserRoots) {
  if (-not (Test-Path -LiteralPath $b.Root)) { continue }
  $aperto = @(Get-MyProcess $b.Proc | Where-Object { $_.MainWindowHandle -ne 0 }).Count -gt 0
  $bs = [long]0
  # 3.3.4: acceso in sottofondo senza finestre (Edge e Chrome lo fanno spesso): la pulizia lo pulisce ma
  # i file che tiene aperti restano: provo se sono in uso (altri 6 secondi al massimo per ogni browser).
  $sotto = -not $aperto -and @(Get-MyProcess $b.Proc).Count -gt 0
  if ($sotto) { $inUsoFino = [DateTime]::UtcNow.AddSeconds(6) }
  # le stesse cartelle del passaggio "browser" (Get-BrowserCacheDirs, e i siti installati solo a browser spento del tutto)
  foreach ($p in @(Get-BrowserCacheDirs $b)) { $bs += Get-SizePulibile $p 0 -InUso:$sotto }
  if (@(Get-MyProcess $b.Proc).Count -eq 0) { foreach ($p in @(Get-BrowserSwDirs $b)) { $bs += Get-OldTempSize $p 168 } }
  if ($aperto) { $browserOpen += $bs; if ($bs -gt 0) { $apertiDett += [ordered]@{ nome = $b.Label; passo = 'browser'; byte = $bs }; if ($apertiNomi -notcontains $b.Label) { $apertiNomi += $b.Label } } } else { $junk += $bs; $cat.browser += $bs }
}
# Cestino: recycle resta il totale; nei file da togliere solo quello buttato più di 7 giorni fa (come il passaggio "recycle").
$rb = [long]0; $rbOld = [long]0; $rbNew = 0
try {
  $rbLim = (Get-Date).AddDays(-7)
  foreach ($it in @((New-Object -ComObject Shell.Application).Namespace(0xA).Items())) {
    $len = Get-BinItemSize $it
    $rb += $len
    $d = $null; try { $d = [datetime]$it.ExtendedProperty('System.Recycle.DateDeleted') } catch {}
    if ($d -and $d -le $rbLim) { $rbOld += $len } else { $rbNew++ }
  }
} catch {}
$junk += $rbOld; $cat.recycle = $rbOld
# Resti dei driver: le stesse cartelle del passaggio driver_leftovers (anche Intel\Logs ed ExtremeGraphics),
# e niente se un installatore di driver è aperto (la pulizia in quel caso salta il passaggio).
$inUsoFino = [DateTime]::UtcNow.AddSeconds(8) # tempo nuovo per le prove "in uso" che restano
$drvBusy = $false
$drvRoots = @((Join-Path ($TassoSysDrive + '\') 'AMD\'), (Join-Path ($TassoSysDrive + '\') 'NVIDIA\'))
foreach ($pr in @(Get-Process -ErrorAction SilentlyContinue)) {
  if ($pr.ProcessName -match 'AMDSoftwareInstaller|AMDInstallManager|AMDCleanupUtility|NVIDIA.*Install|Intel.*Install|igxpin') { $drvBusy = $true; break }
  $pp = [string]$pr.Path
  foreach ($r in $drvRoots) { if ($pp -and $pp.StartsWith($r, [StringComparison]::OrdinalIgnoreCase)) { $drvBusy = $true } }
  if ($drvBusy) { break }
}
if (-not $drvBusy) {
  foreach ($p in @((Join-Path ($TassoSysDrive + '\') 'AMD'), (Join-Path ($TassoSysDrive + '\') 'NVIDIA'), (Join-Path ($TassoSysDrive + '\') 'Intel\Logs'), (Join-Path ($TassoSysDrive + '\') 'Intel\ExtremeGraphics'), (Join-Path $env:ProgramData 'NVIDIA Corporation\Downloader'))) { $cat.driver_leftovers += Get-CacheSize $p }
}
$junk += $cat.driver_leftovers
# LiveKernelReports: la pulizia toglie solo i rapporti più vecchi di 3 giorni, quindi conto solo quelli.
# Come la pulizia: modifica E creazione più vecchie di 72 ore, e non in uso.
$cat.extra_junk = Get-OldTempSize (Join-Path $TassoWin 'LiveKernelReports') 72
$junk += $cat.extra_junk
# Tasso 3.3: anche quello che toglie la pulizia Media (la consigliata), con le stesse regole dei
# passaggi, così "Da liberare" nella Home non resta a pochi KB mentre la pulizia libera centinaia di MB.
# Questi numeri vanno solo nella cifra per passaggio ($cat), non in junk (il voto resta come prima).
# Le liste sono le stesse dei passaggi app_cache, game_cache, cleanmgr ed extra_junk: se cambi una, cambia anche l'altra.
foreach ($p in @((Join-Path $TassoWin 'ServiceProfiles\LocalService\AppData\Local\Temp'), (Join-Path $TassoWin 'ServiceProfiles\NetworkService\AppData\Local\Temp'), (Join-Path $env:LOCALAPPDATA 'Microsoft\Windows\INetCache\IE'), (Join-Path $env:LOCALAPPDATA 'Microsoft\Windows\INetCache\Low'))) { $cat.extra_junk += Get-OldTempSize $p 24 }
$cat.extra_junk += Get-OldTempSize (Join-Path $env:LOCALAPPDATA 'Packages\Microsoft.DesktopAppInstaller_8wekyb3d8bbwe\LocalState\DiagOutputDir') 168
# Cache delle app: un'app aperta la pulizia la salta, quindi non la conto.
$cat.app_cache = [long]0
foreach ($a in $AppCaches) {
  if (Get-Process -Name $a.Proc -ErrorAction SilentlyContinue) {
    $as = [long]0; foreach ($p in @($a.Paths | Where-Object { $_ })) { $as += Get-CacheSize $p }
    if ($as -gt 0) { $appOpen += $as; $apertiDett += [ordered]@{ nome = $a.Label; passo = 'app_cache'; byte = $as }; if ($apertiNomi -notcontains $a.Label) { $apertiNomi += $a.Label } }
    continue
  }
  foreach ($p in @($a.Paths | Where-Object { $_ })) { $cat.app_cache += Get-CacheSize $p }
}
# Cache di launcher e app (game_cache): stesse cartelle e stesse età del passaggio.
$cat.game_cache = [long]0
# la stessa cartella di Steam che la pulizia può davvero cancellare (HKLM, con steam.exe dentro)
$gcSteam = $TassoSteam
$gcPf86 = ${env:ProgramFiles(x86)}
$gcApps = @(
  @{ Label = 'Battle.net'; Proc = 'Battle.net';   Age = 0;  Paths = @((Join-Path $env:LOCALAPPDATA 'Battle.net\Cache'), (Join-Path $env:LOCALAPPDATA 'Battle.net\BrowserCaches')) },
  @{ Label = 'EA app'; Proc = 'EADesktop';    Age = 0;  Paths = @((Join-Path $env:LOCALAPPDATA 'Electronic Arts\EA Desktop\CEF\BrowserCache')) },
  @{ Label = 'Ubisoft Connect'; Proc = @('UbisoftConnect', 'upc'); Age = 0; Paths = @($(if ($gcPf86) { Join-Path $gcPf86 'Ubisoft\Ubisoft Game Launcher\cache\http' }), $(if ($gcPf86) { Join-Path $gcPf86 'Ubisoft\Ubisoft Game Launcher\cache\assets' })) },
  @{ Label = 'GOG Galaxy'; Proc = 'GalaxyClient'; Age = 0;  Paths = @((Join-Path $env:ProgramData 'GOG.com\Galaxy\webcache')) },
  @{ Proc = '';             Age = 48; Paths = @((Join-Path $env:LOCALAPPDATA 'Riot Games\Riot Client\Logs')) },
  @{ Label = 'Spotify'; Proc = 'Spotify';      Age = 0;  Paths = @((Join-Path $env:LOCALAPPDATA 'Spotify\Data'), (Join-Path $env:LOCALAPPDATA 'Packages\SpotifyAB.SpotifyMusic_zpdnekdrzrea0\LocalCache\Spotify\Data')) }
)
if ($gcSteam) {
  $gcApps += @{ Proc = '';      Age = 168; Paths = @((Join-Path $gcSteam 'dumps'), (Join-Path $gcSteam 'logs')) }
  $gcApps += @{ Label = 'Steam'; Proc = 'steam'; Age = 0;   Paths = @((Join-Path $gcSteam 'appcache\httpcache')) }
}
foreach ($a in $gcApps) {
  if ($a.Proc -and (Get-Process -Name $a.Proc -ErrorAction SilentlyContinue)) {
    $as = [long]0; foreach ($p in @($a.Paths | Where-Object { $_ })) { $as += Get-CacheSize $p }
    if ($as -gt 0) { $appOpen += $as; $apertiDett += [ordered]@{ nome = $a.Label; passo = 'game_cache'; byte = $as }; if ($apertiNomi -notcontains $a.Label) { $apertiNomi += $a.Label } }
    continue
  }
  foreach ($p in @($a.Paths | Where-Object { $_ })) { if ($a.Age -gt 0) { $cat.game_cache += Get-OldTempSize $p $a.Age } else { $cat.game_cache += Get-CacheSize $p } }
}
# Pulizia file di sistema (cleanmgr): rapporti errori e dump, minidump e log più vecchi di 14 giorni.
$cat.cleanmgr = [long]0
foreach ($p in @((Join-Path $env:ProgramData 'Microsoft\Windows\WER\ReportArchive'), (Join-Path $env:ProgramData 'Microsoft\Windows\WER\ReportQueue'), (Join-Path $env:ProgramData 'Microsoft\Windows\WER\Temp'), (Join-Path $env:LOCALAPPDATA 'Microsoft\Windows\WER'), (Join-Path $env:LOCALAPPDATA 'CrashDumps'))) { $cat.cleanmgr += Get-CacheSize $p }
$cat.cleanmgr += Get-OldTempSize (Join-Path $TassoWin 'Minidump') 336
try { $dmp = Get-Item -LiteralPath (Join-Path $TassoWin 'MEMORY.DMP') -Force -ErrorAction Stop; if ($dmp.LastWriteTime -lt (Get-Date).AddDays(-14)) { $cat.cleanmgr += [long]$dmp.Length } } catch {}
# Cache di Ottimizzazione recapito: la toglie lo stesso passaggio (cleanmgr).
try { $cat.cleanmgr += [long](Get-DeliveryOptimizationPerfSnap -ErrorAction Stop).CacheSizeBytes } catch {}
$cmOld = (Get-Date).AddDays(-14)
foreach ($d in @((Join-Path $TassoWin 'Logs\CBS'), (Join-Path $TassoWin 'Logs\DISM'), (Join-Path $TassoWin 'Logs\WindowsUpdate'), (Join-Path $TassoWin 'Panther'), (Join-Path $TassoWin 'Logs\MoSetup'), (Join-Path $TassoWin 'Logs\SIH'), (Join-Path $TassoWin 'Logs\waasmedic'), (Join-Path $TassoWin 'Logs\NetSetup'))) {
  if (-not (Test-Path -LiteralPath $d)) { continue }
  foreach ($f in @(Get-ChildItem -LiteralPath $d -File -Force -ErrorAction SilentlyContinue)) { if ($f.LastWriteTime -lt $cmOld -and $f.Extension -in @('.log','.cab','.etl','.txt')) { $cat.cleanmgr += [long]$f.Length } }
}
# Miniature (passaggio thumbs): solo nella cifra per passaggio, non in junk (la Home e il voto restano come prima).
# Quelle che Esplora file tiene aperte la pulizia non le toglie: le salto con la stessa prova "in uso".
foreach ($f in @(Get-ChildItem -LiteralPath (Join-Path $env:LOCALAPPDATA 'Microsoft\Windows\Explorer') -Filter 'thumbcache_*.db' -Force -File -ErrorAction SilentlyContinue)) {
  if (-not (Test-InUso $f.FullName -Sempre)) { $cat.thumbs += [long]$f.Length }
}
$startup = @(Get-TassoStartup | Where-Object { $_.enabled }).Count
$badDev = @(Get-CimInstance Win32_PnPEntity -ErrorAction SilentlyContinue | Where-Object { $_.ConfigManagerErrorCode -ne 0 -and $_.ConfigManagerErrorCode -ne 22 -and $_.ConfigManagerErrorCode -ne 45 -and -not ($_.ConfigManagerErrorCode -eq 24 -and $_.Present -eq $false) }).Count
$diskWarn = @(Get-PhysicalDisk -ErrorAction SilentlyContinue | Where-Object { [string]$_.HealthStatus -in @('Warning', 'Unhealthy', '1', '2') }).Count
$o = [ordered]@{ junk = $junk; recycle = $rb; recycleRecent = $rbNew; wuBusy = $wuBusy; wuOcc = [string]$TassoWUOccupato; browserOpen = $browserOpen; appOpen = $appOpen; aperti = @($apertiNomi); apertiDett = @($apertiDett); cat = $cat; startup = $startup; badDevices = $badDev; diskWarnings = $diskWarn }
[Console]::Out.WriteLine('JSON ' + ($o | ConvertTo-Json -Compress -Depth 4))
`

const hardwareScript = `
$cpu = Get-CimInstance Win32_Processor | Select-Object -First 1
$gpus = @(Get-CimInstance Win32_VideoController | Where-Object { [string]$_.PNPDeviceID -notlike 'ROOT\*' -and $_.Name -notmatch 'Basic|Remote|Parsec|Meta' })
$board = Get-CimInstance Win32_BaseBoard
$bios = Get-CimInstance Win32_BIOS
$sys = Get-CimInstance Win32_ComputerSystem
$os = Get-CimInstance Win32_OperatingSystem
$mem = @(Get-CimInstance Win32_PhysicalMemory)
$speed = ($mem | Measure-Object -Property ConfiguredClockSpeed -Maximum).Maximum
if (-not $speed) { $speed = ($mem | Measure-Object -Property Speed -Maximum).Maximum }
$disks = @()
foreach ($d in @(Get-PhysicalDisk -ErrorAction SilentlyContinue)) {
  $r = $d | Get-StorageReliabilityCounter -ErrorAction SilentlyContinue
  $disks += [ordered]@{ name = $d.FriendlyName; type = $(switch ([string]$d.MediaType) { '3' { 'HDD' } '4' { 'SSD' } '5' { 'SCM' } '0' { 'Unspecified' } default { $_ } }); bus = $(switch ([string]$d.BusType) { '3' { 'ATA' } '7' { 'USB' } '8' { 'RAID' } '10' { 'SAS' } '11' { 'SATA' } '12' { 'SD' } '13' { 'MMC' } '17' { 'NVMe' } default { $_ } }); size = [long]$d.Size; health = $(switch ([string]$d.HealthStatus) { '0' { 'Healthy' } '1' { 'Warning' } '2' { 'Unhealthy' } '5' { 'Unknown' } default { $_ } }); temp = $r.Temperature; wear = $r.Wear }
}
$gl = @()
foreach ($g in $gpus) {
  $gl += [ordered]@{ name = $g.Name; driver = $g.DriverVersion; driverDate = $(if ($g.DriverDate) { $g.DriverDate.ToString('dd/MM/yyyy') } else { '' }); res = $(if ($g.CurrentHorizontalResolution) { [string]$g.CurrentHorizontalResolution + 'x' + [string]$g.CurrentVerticalResolution } else { '' }); hz = $g.CurrentRefreshRate }
}
$o = [ordered]@{
  cpu = [ordered]@{ name = ($cpu.Name -replace '\s+', ' ').Trim(); cores = $cpu.NumberOfCores; threads = $cpu.NumberOfLogicalProcessors; mhz = $cpu.MaxClockSpeed }
  gpus = $gl
  board = [ordered]@{ maker = $board.Manufacturer; model = $board.Product; bios = $bios.SMBIOSBIOSVersion; biosDate = $(if ($bios.ReleaseDate) { $bios.ReleaseDate.ToString('dd/MM/yyyy') } else { '' }) }
  pc = [ordered]@{ maker = $sys.Manufacturer; model = $sys.Model; family = [string]$sys.SystemFamily }
  ram = [ordered]@{ total = [long]$sys.TotalPhysicalMemory; modules = $mem.Count; speed = $speed }
  os = [ordered]@{ name = $os.Caption; version = $os.Version; build = $os.BuildNumber; arch = $os.OSArchitecture }
  disks = $disks
}
[Console]::Out.WriteLine('JSON ' + ($o | ConvertTo-Json -Compress -Depth 5))
`

const modeBase = `
$BAL = '381b4222-f694-41f0-9685-ff5bb260df2e'
$HIGH = '8c5e7fda-e8bf-4a96-9a85-a6e23a8c635c'
$SAVER = 'a1841308-3541-4fab-bc81-f71556f20b4a'
function SetDw([string]$path, [string]$name, [int]$val) { if (-not (Test-Path $path)) { New-Item -Path $path -Force | Out-Null }; New-ItemProperty -Path $path -Name $name -Value $val -PropertyType DWord -Force | Out-Null }
function Use-Plan([string]$guid) { powercfg /setactive $guid 2>$null | Out-Null; return ($LASTEXITCODE -eq 0) }
function Use-HighPerf {
  # $script:TassoPianoAlto dice a chi chiama se il PC è davvero al massimo (o con il piano migliore per
  # lui): con il solo Bilanciato le modalità non devono dire "tutta la potenza".
  $script:TassoPianoAlto = $false
  # Ryzen X3D con due gruppi di core (7900X3D, 7950X3D, 9900X3D, 9950X3D): AMD vuole il piano Bilanciato
  # per mettere i giochi sui core con la cache 3D. "Prestazioni elevate" qui farebbe perdere FPS.
  $cpuN = ''; try { $cpuN = [string](Get-CimInstance Win32_Processor -ErrorAction Stop | Select-Object -First 1).Name } catch {}
  # La regola è ottimizza.RegolaRyzenX3DDoppio (la stessa di Ottimizza tutto): non 9950X3D2 e simili.
  if ($cpuN -match '` + ottimizza.RegolaRyzenX3DDoppio + `') {
    [void](Use-Plan $BAL)
    powercfg /overlaysetactive ded574b5-45a0-4f42-8737-46345c09c238 2>$null | Out-Null
    Say 'Piano energetico: Bilanciato con "Prestazioni ottimali". Sul tuo Ryzen X3D è il più veloce per i giochi (lo consiglia AMD).'
    $script:TassoPianoAlto = $true
    return
  }
  # C1B-11: se il piano di adesso è già per le prestazioni (Prestazioni eccellenti, o il piano "Turbo" /
  # "Performance" del produttore, spesso legato a ventole e limiti di potenza) lo tengo: passare a
  # "Prestazioni elevate" sarebbe uguale o un gradino sotto (mai meno FPS).
  $att = [regex]::Match((@(powercfg /getactivescheme 2>$null) -join ' '), '([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})\s*\(([^)]*)\)')
  if ($att.Success) {
    $attG = $att.Groups[1].Value; $attN = $att.Groups[2].Value
    if ($attG -ine $BAL -and $attG -ine $SAVER -and $attG -ine $HIGH -and ($attG -ieq 'e9a42b02-d5df-448d-aa00-03f14749eb61' -or $attN -match 'Ultimate|eccellenti|Turbo|Performance|Prestazioni|Gaming|Leistung|Rendimiento|performances')) {
      Say ('Piano energetico: tengo il tuo (' + $attN + '), è già per le prestazioni.'); $script:TassoPianoAlto = $true; return
    }
  }
  if (Use-Plan $HIGH) { Say 'Piano energetico: Prestazioni elevate.'; $script:TassoPianoAlto = $true; return }
  # Prima cerco una copia già fatta (da Tasso o da Windows), così non ne creo una nuova a ogni gioco.
  $re = '[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}'
  foreach ($l in @(powercfg /list 2>$null)) {
    if ($l -match 'Prestazioni elevate|High performance|Tasso prestazioni') {
      $g = [regex]::Match($l, $re).Value
      if ($g -and (Use-Plan $g)) { Say 'Piano energetico: Prestazioni elevate.'; $script:TassoPianoAlto = $true; return }
    }
  }
  # Copia con lo stesso codice di Windows: la prossima volta basta attivarla.
  powercfg -duplicatescheme $HIGH $HIGH 2>$null | Out-Null
  if ($LASTEXITCODE -eq 0) { SetDw 'HKCU:\Software\Tasso' 'PianoAltoAggiunto' 1 }
  if (Use-Plan $HIGH) {
    # F20-15: lo ricordo (HKLM, solo gli amministratori), così "Rimetti tutto com'era" e "Togli Tasso" lo tolgono
    try { $tk = 'HKLM:\SOFTWARE\Tasso'; if (-not (Test-Path -LiteralPath $tk)) { New-Item -Path $tk -ErrorAction Stop | Out-Null }; New-ItemProperty -LiteralPath $tk -Name 'PianoCreato' -Value $HIGH -PropertyType String -Force -ErrorAction Stop | Out-Null } catch {}
    Say 'Piano energetico: Prestazioni elevate (l''ho aggiunto io, mancava).'; $script:TassoPianoAlto = $true; return
  }
  [void](Use-Plan $BAL)
  powercfg /overlaysetactive ded574b5-45a0-4f42-8737-46345c09c238 2>$null | Out-Null
  if ($LASTEXITCODE -eq 0) { Say 'Il PC ha un solo piano energetico: ho messo la modalità "Prestazioni ottimali".'; $script:TassoPianoAlto = $true }
  else { Say 'Questo PC permette solo il piano "Bilanciato": ho tenuto quello. Se è un portatile, attaccalo alla corrente quando giochi.' }
}
function Use-PianoGioco {
  # Gaming e FPS competitivo. Con la modalità gioco automatica a batteria ($TassoNoPiano, come il
  # Boost) il piano non si cambia. Scelte a mano a batteria: piano al massimo, ma lo dico.
  $script:TassoPianoAlto = $false
  if ($TassoNoPiano) { Say 'Sei a batteria: lascio il piano energetico com''era, per non scaricare il portatile. Per avere tutta la potenza collega il caricatore e poi riaccendi questa modalità.'; return }
  Use-HighPerf
  Set-CpuMax 100
  if ($TassoBatteria -and $script:TassoPianoAlto) { Say 'Sei a batteria: il piano al massimo scarica il portatile molto più in fretta. Attacca il caricatore per giocare, o torna a Normale quando hai finito.' }
}
function Remove-HighAdded {
  # 3.2: il piano "Prestazioni elevate" che Tasso ha aggiunto (mancava) lo tolgo quando non è più attivo.
  $f = (Get-ItemProperty -Path 'HKCU:\Software\Tasso' -Name 'PianoAltoAggiunto' -ErrorAction SilentlyContinue).PianoAltoAggiunto
  if (-not $f) { return }
  if ((@(powercfg /getactivescheme 2>$null) -join ' ') -match $HIGH) { return }
  powercfg /delete $HIGH 2>$null | Out-Null
  Remove-ItemProperty -Path 'HKCU:\Software\Tasso' -Name 'PianoAltoAggiunto' -ErrorAction SilentlyContinue
}
function Set-CpuMax([int]$pct) {
  powercfg /setacvalueindex SCHEME_CURRENT SUB_PROCESSOR PROCTHROTTLEMAX $pct 2>$null | Out-Null
  powercfg /setdcvalueindex SCHEME_CURRENT SUB_PROCESSOR PROCTHROTTLEMAX $pct 2>$null | Out-Null
  powercfg /setactive SCHEME_CURRENT 2>$null | Out-Null
}
function Set-Toasts([int]$on) { SetDw 'HKCU:\Software\Microsoft\Windows\CurrentVersion\PushNotifications' 'ToastEnabled' $on }
function Set-MouseAccel([bool]$on) {
  $sig = '[DllImport("user32.dll")] public static extern bool SystemParametersInfo(int a, int b, int[] c, int d);'
  Add-Type -MemberDefinition $sig -Name SPI -Namespace TassoMouse | Out-Null
  if ($on) { [void][TassoMouse.SPI]::SystemParametersInfo(4, 0, [int[]](6, 10, 1), 3) } else { [void][TassoMouse.SPI]::SystemParametersInfo(4, 0, [int[]](0, 0, 0), 3) }
}
function Get-PowerIdx([string]$sub, [string]$set, [string]$scheme = 'SCHEME_CURRENT') {
  # Le ultime due righe "0x..." di powercfg /q sono il valore attuale con la corrente e a batteria.
  # 3.3.5: su alcuni portatili la voce è nascosta e /q non la mostra: /qh sì.
  foreach ($q in @('/q', '/qh')) {
    $m = @([regex]::Matches((@(powercfg $q $scheme $sub $set 2>$null) -join ' '), '0x[0-9a-fA-F]{8}'))
    if ($m.Count -ge 2) { break }
  }
  if ($m.Count -lt 2) { return $null }
  return @([Convert]::ToInt32($m[$m.Count-2].Value, 16), [Convert]::ToInt32($m[$m.Count-1].Value, 16))
}
$PrevKey = 'HKCU:\Software\Tasso\PrimaDelleModalita'
function Save-Prev32([string]$plan, [bool]$vecchio) {
  # 3.2: anche i tempi a batteria (Film li mette a "mai") e il limite del processore dei piani
  # Bilanciato e Risparmio energia (Silenzioso lo mette al 70% lì, non nel piano di prima).
  if ($plan -notmatch '^[0-9a-fA-F-]{36}$') { $plan = 'SCHEME_CURRENT' }
  $v = Get-PowerIdx 'SUB_VIDEO' 'VIDEOIDLE' $plan; if ($v) { New-ItemProperty -Path $PrevKey -Name 'MonitorDc' -Value $v[1] -PropertyType DWord -Force | Out-Null }
  $v = Get-PowerIdx 'SUB_SLEEP' 'STANDBYIDLE' $plan; if ($v) { New-ItemProperty -Path $PrevKey -Name 'StandbyDc' -Value $v[1] -PropertyType DWord -Force | Out-Null }
  $v = Get-PowerIdx 'SUB_VIDEO' 'VIDEOIDLE' $BAL; if ($v) { New-ItemProperty -Path $PrevKey -Name 'BalMonitorDc' -Value $v[1] -PropertyType DWord -Force | Out-Null }
  $v = Get-PowerIdx 'SUB_SLEEP' 'STANDBYIDLE' $BAL; if ($v) { New-ItemProperty -Path $PrevKey -Name 'BalStandbyDc' -Value $v[1] -PropertyType DWord -Force | Out-Null }
  # correzioni-5 (G5B-01): anche Prestazioni elevate (Gaming e FPS lo mettono al 100% anche se non era il piano di prima)
  foreach ($x in @(@('Bal', $BAL), @('Saver', $SAVER), @('High', $HIGH))) {
    $v = Get-PowerIdx 'SUB_PROCESSOR' 'PROCTHROTTLEMAX' $x[1]
    if (-not $v) { continue }
    # salvato da una versione di prima: 70 e 70 è il limite lasciato da Silenzioso, quello vero è 100
    if ($vecchio -and $x[0] -ne 'High' -and $v[0] -eq 70 -and $v[1] -eq 70) { $v = @(100, 100) }
    New-ItemProperty -Path $PrevKey -Name ($x[0] + 'CpuAc') -Value $v[0] -PropertyType DWord -Force | Out-Null
    New-ItemProperty -Path $PrevKey -Name ($x[0] + 'CpuDc') -Value $v[1] -PropertyType DWord -Force | Out-Null
  }
  New-ItemProperty -Path $PrevKey -Name 'V32' -Value 1 -PropertyType DWord -Force | Out-Null
}
function Save-Prev([bool]$PrendePiano = $true) {
  # correzioni-3 (UFF3-01): una modalità di Tasso accesa durante la Modalità riunione prende il piano. Da qui
  # la fine della riunione non lo tocca più (planTasso vuoto, regola di Fine-Riunione): lo rimette "Normale".
  # correzioni-4 (O4-01): solo se la modalità cambia davvero il piano. La modalità gioco automatica a batteria
  # ($TassoNoPiano) lo lascia com'era: allora la fine della riunione rimette quello di prima, come sempre.
  if ($PrendePiano -and $TassoInMeeting -and $TassoMeetFile -and (Test-Path -LiteralPath $TassoMeetFile)) {
    try {
      $ms = Get-Content -LiteralPath $TassoMeetFile -Raw | ConvertFrom-Json
      if ([string]$ms.planTasso -or -not $ms.PSObject.Properties['planTasso']) {
        $ms | Add-Member -NotePropertyName 'planTasso' -NotePropertyValue '' -Force
        $ms | ConvertTo-Json | Set-Content -LiteralPath $TassoMeetFile -Encoding UTF8
      }
    } catch {}
  }
  # Salvo com'era il PC solo la prima volta: così "Normale" rimette le TUE impostazioni, non quelle di fabbrica.
  if (-not $TassoCanSave) { return }
  $old = Get-ItemProperty -Path $PrevKey -ErrorAction SilentlyContinue
  if ($old -and $old.Ok) {
    # salvato da una versione di prima: aggiungo i valori nuovi (quelle versioni non li cambiavano)
    if (-not $old.V32) { try { Save-Prev32 ([string]$old.Plan) $true } catch {} }
    return
  }
  Remove-Item -Path $PrevKey -Recurse -Force -ErrorAction SilentlyContinue
  try {
    New-Item -Path $PrevKey -Force | Out-Null
    $g = [regex]::Match((@(powercfg /getactivescheme 2>$null) -join ' '), '[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}').Value
    # Modalità riunione accesa: se il piano di adesso l'ha messo lei, salvo quello di prima della riunione.
    # Se l'hai cambiato tu durante la riunione (o lei non l'aveva cambiato) il tuo è quello di adesso.
    # File di una versione di prima ('*') o piano di adesso non leggibile: come prima.
    if ($TassoInMeeting -and $TassoMeetPlan -and ($TassoMeetPlanTasso -eq '*' -or -not $g -or ($TassoMeetPlanTasso -and $g -ieq $TassoMeetPlanTasso))) { $g = [string]$TassoMeetPlan }
    if ($g) { New-ItemProperty -Path $PrevKey -Name 'Plan' -Value $g -PropertyType String -Force | Out-Null }
    Save-Prev32 $g $false
    $v = Get-PowerIdx 'SUB_VIDEO' 'VIDEOIDLE'; if ($v) { New-ItemProperty -Path $PrevKey -Name 'Monitor' -Value $v[0] -PropertyType DWord -Force | Out-Null }
    $v = Get-PowerIdx 'SUB_SLEEP' 'STANDBYIDLE'; if ($v) { New-ItemProperty -Path $PrevKey -Name 'Standby' -Value $v[0] -PropertyType DWord -Force | Out-Null }
    $v = Get-PowerIdx 'SUB_VIDEO' 'VIDEOIDLE' $BAL; if ($v) { New-ItemProperty -Path $PrevKey -Name 'BalMonitor' -Value $v[0] -PropertyType DWord -Force | Out-Null }
    $v = Get-PowerIdx 'SUB_SLEEP' 'STANDBYIDLE' $BAL; if ($v) { New-ItemProperty -Path $PrevKey -Name 'BalStandby' -Value $v[0] -PropertyType DWord -Force | Out-Null }
    $ov = (Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control\Power\User\PowerSchemes' -Name 'ActiveOverlayAcPowerScheme' -ErrorAction SilentlyContinue).ActiveOverlayAcPowerScheme
    $ov = Get-OverlayVero 'AC' ([string]$ov)
    if (-not $ov) { $ov = '00000000-0000-0000-0000-000000000000' } # 3.3.5: cursore mai toccato = Bilanciata
    if ($ov) { New-ItemProperty -Path $PrevKey -Name 'Overlay' -Value ([string]$ov) -PropertyType String -Force | Out-Null }
    # P13-PS: la modalità di alimentazione Windows la ricorda a parte anche per la batteria (DC): salvo anche quella.
    $ovd = (Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control\Power\User\PowerSchemes' -Name 'ActiveOverlayDcPowerScheme' -ErrorAction SilentlyContinue).ActiveOverlayDcPowerScheme
    $ovd = Get-OverlayVero 'DC' ([string]$ovd)
    if (-not $ovd) { $ovd = '00000000-0000-0000-0000-000000000000' }
    if ($ovd) { New-ItemProperty -Path $PrevKey -Name 'OverlayDc' -Value ([string]$ovd) -PropertyType String -Force | Out-Null }
    $v = Get-PowerIdx 'SUB_PROCESSOR' 'PROCTHROTTLEMAX'; if ($v) { New-ItemProperty -Path $PrevKey -Name 'CpuAc' -Value $v[0] -PropertyType DWord -Force | Out-Null; New-ItemProperty -Path $PrevKey -Name 'CpuDc' -Value $v[1] -PropertyType DWord -Force | Out-Null }
    # $TassoMousePrev: il mouse di prima del Boost (che lo cambia solo finché giochi). Altrimenti
    # leggo le impostazioni salvate di Windows: il Boost non le scrive mai, quindi anche se nel
    # frattempo ha tolto l'accelerazione qui c'è ancora quella vera.
    if ([string]$TassoMousePrev -match '^\d{1,2},\d{1,2},\d{1,2}$') { New-ItemProperty -Path $PrevKey -Name 'Mouse' -Value ([string]$TassoMousePrev) -PropertyType String -Force | Out-Null }
    else {
      $mk = Get-ItemProperty -Path 'HKCU:\Control Panel\Mouse' -ErrorAction SilentlyContinue
      $mv = (@([string]$mk.MouseThreshold1, [string]$mk.MouseThreshold2, [string]$mk.MouseSpeed) | ForEach-Object { $_.Trim() }) -join ','
      if ($mk -and $mv -match '^\d{1,2},\d{1,2},\d{1,2}$') { New-ItemProperty -Path $PrevKey -Name 'Mouse' -Value $mv -PropertyType String -Force | Out-Null }
    }
    $t = Get-ItemProperty -Path 'HKCU:\Software\Microsoft\Windows\CurrentVersion\PushNotifications' -Name 'ToastEnabled' -ErrorAction SilentlyContinue
    $tv = 1; if ($t -and $null -ne $t.ToastEnabled) { $tv = [int]$t.ToastEnabled }
    # Modalità riunione accesa: le notifiche spente sono sue, salvo come erano prima della riunione.
    if ($TassoInMeeting) { $tv = [int]$TassoMeetToast }
    New-ItemProperty -Path $PrevKey -Name 'Toasts' -Value $tv -PropertyType DWord -Force | Out-Null
    # Modalità Gioco di Windows: c'è chi la spegne apposta (scatti con OBS o con lo streaming).
    $gm = Get-ItemProperty -Path 'HKCU:\Software\Microsoft\GameBar' -Name 'AutoGameModeEnabled' -ErrorAction SilentlyContinue
    $gv = 'none'; if ($gm -and $null -ne $gm.AutoGameModeEnabled) { $gv = [string][int]$gm.AutoGameModeEnabled }
    New-ItemProperty -Path $PrevKey -Name 'GameMode' -Value $gv -PropertyType String -Force | Out-Null
    New-ItemProperty -Path $PrevKey -Name 'Ok' -Value 1 -PropertyType DWord -Force | Out-Null
  } catch {}
}
function Undo-FpsMouse {
  # Uscendo da FPS competitivo verso Gaming/Film/Silenzioso: se il mouse è ancora senza
  # accelerazione (messo da FPS) rimetto quello di prima. Il Boost acceso lo gestisce da sé.
  if (-not $TassoFromFps -or [string]$TassoMousePrev) { return }
  $p = Get-ItemProperty -Path $PrevKey -ErrorAction SilentlyContinue
  if (-not $p -or -not $p.Ok -or -not $p.Mouse -or [string]$p.Mouse -eq '0,0,0') { return }
  $mk = Get-ItemProperty -Path 'HKCU:\Control Panel\Mouse' -ErrorAction SilentlyContinue
  if (-not $mk -or ([string]$mk.MouseSpeed).Trim() -ne '0') { return }
  $mm = [int[]]@(([string]$p.Mouse).Split(',') | ForEach-Object { [int]$_ })
  if ($mm.Count -eq 3) {
    $sig = '[DllImport("user32.dll")] public static extern bool SystemParametersInfo(int a, int b, int[] c, int d);'
    Add-Type -MemberDefinition $sig -Name SPI -Namespace TassoMouse -ErrorAction SilentlyContinue | Out-Null
    [void][TassoMouse.SPI]::SystemParametersInfo(4, 0, $mm, 3)
  }
}
function Restore-Prev {
  $p = Get-ItemProperty -Path $PrevKey -ErrorAction SilentlyContinue
  if (-not $p -or -not $p.Ok) {
    # Niente di salvato: rimetto solo il minimo, senza toccare il mouse e i tempi che hai scelto tu.
    [void](Use-Plan $BAL)
    Set-CpuMax 100
    if (-not $TassoInMeeting) { Set-Toasts 1 }
    $v = Get-PowerIdx 'SUB_VIDEO' 'VIDEOIDLE'; if ($v -and $v[0] -eq 0) { powercfg /change monitor-timeout-ac 10 | Out-Null }
    $v = Get-PowerIdx 'SUB_SLEEP' 'STANDBYIDLE'; if ($v -and $v[0] -eq 0) { powercfg /change standby-timeout-ac 30 | Out-Null }
    $v = Get-PowerIdx 'SUB_VIDEO' 'VIDEOIDLE'; if ($v -and $v[1] -eq 0) { powercfg /change monitor-timeout-dc 5 | Out-Null }
    $v = Get-PowerIdx 'SUB_SLEEP' 'STANDBYIDLE'; if ($v -and $v[1] -eq 0) { powercfg /change standby-timeout-dc 15 | Out-Null }
    Remove-Item -Path $PrevKey -Recurse -Force -ErrorAction SilentlyContinue
    return $false
  }
  # Film e Silenzioso scrivono nel piano Bilanciato: rimetto anche i suoi tempi.
  if ($null -ne $p.BalMonitor) { powercfg /setacvalueindex $BAL SUB_VIDEO VIDEOIDLE $p.BalMonitor 2>$null | Out-Null }
  if ($null -ne $p.BalStandby) { powercfg /setacvalueindex $BAL SUB_SLEEP STANDBYIDLE $p.BalStandby 2>$null | Out-Null }
  if ($null -ne $p.BalMonitorDc) { powercfg /setdcvalueindex $BAL SUB_VIDEO VIDEOIDLE $p.BalMonitorDc 2>$null | Out-Null }
  if ($null -ne $p.BalStandbyDc) { powercfg /setdcvalueindex $BAL SUB_SLEEP STANDBYIDLE $p.BalStandbyDc 2>$null | Out-Null }
  # Silenzioso scrive il 70% nel piano Risparmio energia (o nel Bilanciato): rimetto anche quelli.
  if ($null -ne $p.BalCpuAc) { powercfg /setacvalueindex $BAL SUB_PROCESSOR PROCTHROTTLEMAX $p.BalCpuAc 2>$null | Out-Null }
  if ($null -ne $p.BalCpuDc) { powercfg /setdcvalueindex $BAL SUB_PROCESSOR PROCTHROTTLEMAX $p.BalCpuDc 2>$null | Out-Null }
  if ($null -ne $p.SaverCpuAc) { powercfg /setacvalueindex $SAVER SUB_PROCESSOR PROCTHROTTLEMAX $p.SaverCpuAc 2>$null | Out-Null }
  if ($null -ne $p.SaverCpuDc) { powercfg /setdcvalueindex $SAVER SUB_PROCESSOR PROCTHROTTLEMAX $p.SaverCpuDc 2>$null | Out-Null }
  if ($null -ne $p.HighCpuAc) { powercfg /setacvalueindex $HIGH SUB_PROCESSOR PROCTHROTTLEMAX $p.HighCpuAc 2>$null | Out-Null }
  if ($null -ne $p.HighCpuDc) { powercfg /setdcvalueindex $HIGH SUB_PROCESSOR PROCTHROTTLEMAX $p.HighCpuDc 2>$null | Out-Null }
  if (-not ($p.Plan -and (Use-Plan $p.Plan))) { [void](Use-Plan $BAL) }
  if ($null -ne $p.CpuAc) { powercfg /setacvalueindex SCHEME_CURRENT SUB_PROCESSOR PROCTHROTTLEMAX $p.CpuAc 2>$null | Out-Null }
  if ($null -ne $p.CpuDc) { powercfg /setdcvalueindex SCHEME_CURRENT SUB_PROCESSOR PROCTHROTTLEMAX $p.CpuDc 2>$null | Out-Null }
  if ($null -ne $p.Monitor) { powercfg /setacvalueindex SCHEME_CURRENT SUB_VIDEO VIDEOIDLE $p.Monitor 2>$null | Out-Null }
  if ($null -ne $p.Standby) { powercfg /setacvalueindex SCHEME_CURRENT SUB_SLEEP STANDBYIDLE $p.Standby 2>$null | Out-Null }
  if ($null -ne $p.MonitorDc) { powercfg /setdcvalueindex SCHEME_CURRENT SUB_VIDEO VIDEOIDLE $p.MonitorDc 2>$null | Out-Null }
  if ($null -ne $p.StandbyDc) { powercfg /setdcvalueindex SCHEME_CURRENT SUB_SLEEP STANDBYIDLE $p.StandbyDc 2>$null | Out-Null }
  powercfg /setactive SCHEME_CURRENT 2>$null | Out-Null
  # P13-PS: powercfg /overlaysetactive cambia la modalità della fonte di adesso (caricatore o batteria):
  # rimetto quella salvata per la stessa fonte. A batteria senza il valore della batteria (salvato da una
  # versione di prima) non la tocco: il valore del caricatore non va nel posto della batteria.
  $ovp = [string]$p.Overlay
  if (On-Battery) { $ovp = [string]$p.OverlayDc; Set-OverlayAltroLato 'AC' ([string]$p.Overlay) } else { Set-OverlayAltroLato 'DC' ([string]$p.OverlayDc) }  # 3.3.5
  if ($ovp -and $ovp -match '^[0-9a-fA-F-]{36}$') { powercfg /overlaysetactive $ovp 2>$null | Out-Null }
  # con la Modalità riunione accesa le notifiche restano spente: a fine riunione le rimette lei.
  # Le tue (e il tuo piano) le scrivo nel suo file, così a fine riunione tornano quelle tue e non
  # quelle che c'erano quando l'hai accesa (per esempio spente da Gaming).
  if (-not $TassoInMeeting) { if ($null -ne $p.Toasts) { Set-Toasts ([int]$p.Toasts) } }
  elseif ($TassoMeetFile -and (Test-Path -LiteralPath $TassoMeetFile)) {
    try {
      $ms = Get-Content -LiteralPath $TassoMeetFile -Raw | ConvertFrom-Json
      if ($null -ne $p.Toasts) { $ms.toast = [string][int]$p.Toasts }
      if ($p.Plan) { $ms.plan = [string]$p.Plan }
      $ms | ConvertTo-Json | Set-Content -LiteralPath $TassoMeetFile -Encoding UTF8
    } catch {}
  }
  if ([string]$p.GameMode -eq 'none') { Remove-ItemProperty -Path 'HKCU:\Software\Microsoft\GameBar' -Name 'AutoGameModeEnabled' -ErrorAction SilentlyContinue }
  elseif ([string]$p.GameMode -match '^[01]$') { SetDw 'HKCU:\Software\Microsoft\GameBar' 'AutoGameModeEnabled' ([int]$p.GameMode) }
  if ($p.Mouse) {
    $mm = [int[]]@(([string]$p.Mouse).Split(',') | ForEach-Object { [int]$_ })
    if ($mm.Count -eq 3) {
      $sig = '[DllImport("user32.dll")] public static extern bool SystemParametersInfo(int a, int b, int[] c, int d);'
      Add-Type -MemberDefinition $sig -Name SPI -Namespace TassoMouse -ErrorAction SilentlyContinue | Out-Null
      [void][TassoMouse.SPI]::SystemParametersInfo(4, 0, $mm, 3)
    }
  }
  Remove-Item -Path $PrevKey -Recurse -Force -ErrorAction SilentlyContinue
  return $true
}
# 3.3.2 Silenziosa: turbo del processore spento e ricerca di Windows in pausa. Quello che c'era prima
# va in SilenziosaPrima PRIMA di cambiarlo; ogni altra modalità (e "Rimetti com'era") lo rimette
# con Exit-Silenziosa, anche dopo un blocco di Tasso o un riavvio del PC (il registro resta).
$SilKey = 'HKCU:\Software\Tasso\SilenziosaPrima'
function Get-PowerIdxH([string]$sub, [string]$set, [string]$scheme) {
  $v = Get-PowerIdx $sub $set $scheme
  if ($v) { return $v }
  # Impostazione nascosta in Windows: /qh la legge e basta (gli attributi non si toccano).
  $m = @([regex]::Matches((@(powercfg /qh $scheme $sub $set 2>$null) -join ' '), '0x[0-9a-fA-F]{8}'))
  if ($m.Count -lt 2) { return $null }
  return @([Convert]::ToInt32($m[$m.Count-2].Value, 16), [Convert]::ToInt32($m[$m.Count-1].Value, 16))
}
function Undo-Turbo {
  # Rimette il turbo (PERFBOOSTMODE) salvato nel piano dove la Silenziosa l'ha spento.
  $p = Get-ItemProperty -Path $SilKey -ErrorAction SilentlyContinue
  if (-not $p -or $null -eq $p.TurboPlan) { return $false }
  $g = [string]$p.TurboPlan
  if ($g -match '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$') {
    # un piano cancellato nel frattempo non ha niente da rimettere
    powercfg /query $g SUB_PROCESSOR PROCTHROTTLEMAX 2>$null | Out-Null
    if ($LASTEXITCODE -eq 0) {
      $a = $p.TurboAc -as [int]; $d = $p.TurboDc -as [int]
      if ($null -ne $a -and $a -ge 0 -and $a -le 6) { powercfg /setacvalueindex $g SUB_PROCESSOR PERFBOOSTMODE $a 2>$null | Out-Null; if ($LASTEXITCODE -ne 0) { return $false } }
      if ($null -ne $d -and $d -ge 0 -and $d -le 6) { powercfg /setdcvalueindex $g SUB_PROCESSOR PERFBOOSTMODE $d 2>$null | Out-Null; if ($LASTEXITCODE -ne 0) { return $false } }
      powercfg /setactive SCHEME_CURRENT 2>$null | Out-Null
    }
  }
  Remove-ItemProperty -Path $SilKey -Name 'TurboPlan', 'TurboAc', 'TurboDc' -ErrorAction SilentlyContinue
  return $true
}
function Set-TurboOff {
  # Turbo spento (0 = Disattivato) con la corrente e a batteria nel piano attivo della Silenziosa.
  $g = [regex]::Match((@(powercfg /getactivescheme 2>$null) -join ' '), '[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}').Value
  if (-not $g) { return $false }
  $p = Get-ItemProperty -Path $SilKey -ErrorAction SilentlyContinue
  if ($p -and $null -ne $p.TurboPlan -and [string]$p.TurboPlan -ne $g) {
    # spento prima in un altro piano: lo rimetto lì; se non ci riesco non tocco niente
    if (-not (Undo-Turbo)) { return $false }
    $p = $null
  }
  if (-not ($p -and $null -ne $p.TurboPlan)) {
    $v = Get-PowerIdxH 'SUB_PROCESSOR' 'PERFBOOSTMODE' $g
    if (-not $v) { return $false } # non so com'era: non lo cambio
    if ($v[0] -eq 0 -and $v[1] -eq 0) { return $true } # era già spento: niente da salvare
    try {
      if (-not (Test-Path -LiteralPath $SilKey)) { New-Item -Path $SilKey -Force -ErrorAction Stop | Out-Null }
      New-ItemProperty -Path $SilKey -Name 'TurboAc' -Value $v[0] -PropertyType DWord -Force -ErrorAction Stop | Out-Null
      New-ItemProperty -Path $SilKey -Name 'TurboDc' -Value $v[1] -PropertyType DWord -Force -ErrorAction Stop | Out-Null
      New-ItemProperty -Path $SilKey -Name 'TurboPlan' -Value $g -PropertyType String -Force -ErrorAction Stop | Out-Null
    } catch { return $false }
  }
  powercfg /setacvalueindex $g SUB_PROCESSOR PERFBOOSTMODE 0 2>$null | Out-Null; $ok = ($LASTEXITCODE -eq 0)
  powercfg /setdcvalueindex $g SUB_PROCESSOR PERFBOOSTMODE 0 2>$null | Out-Null; $ok = $ok -and ($LASTEXITCODE -eq 0)
  powercfg /setactive SCHEME_CURRENT 2>$null | Out-Null
  return $ok
}
function Pause-Ricerca {
  # Indicizzazione della ricerca in pausa come nel Boost: solo se gira e parte da sola con Windows,
  # mai il tipo di avvio cambiato (al riavvio del PC Windows la riaccende comunque).
  $sv = Get-Service -Name WSearch -ErrorAction SilentlyContinue
  if (-not $sv) { return $false }
  $mia = [bool](Get-ItemProperty -Path $SilKey -Name 'Ricerca' -ErrorAction SilentlyContinue).Ricerca
  # ferma dal Boost (che adesso la lascia a me) o da una Silenziosa di prima: resta in pausa
  if ([string]$sv.Status -eq 'Stopped' -and ($mia -or $TassoRicercaDalBoost)) { $mia = $true }
  elseif ([string]$sv.Status -ne 'Running' -or [string]$sv.StartType -ne 'Automatic') { return $false }
  # un servizio che dipende dalla ricerca ed è acceso (Condivisione di Windows Media): non la fermo
  if (@($sv.DependentServices | Where-Object { [string]$_.Status -ne 'Stopped' }).Count) { return $false }
  try {
    if (-not (Test-Path -LiteralPath $SilKey)) { New-Item -Path $SilKey -Force -ErrorAction Stop | Out-Null }
    New-ItemProperty -Path $SilKey -Name 'Ricerca' -Value 1 -PropertyType DWord -Force -ErrorAction Stop | Out-Null
  } catch { return $false }
  if ([string]$sv.Status -eq 'Stopped') { return $true }
  try { $sv.Stop(); $sv.WaitForStatus('Stopped', [TimeSpan]::FromSeconds(15)) } catch {}
  $sv.Refresh()
  if ([string]$sv.Status -eq 'Running') { Remove-ItemProperty -Path $SilKey -Name 'Ricerca' -ErrorAction SilentlyContinue; return $false }
  return $true
}
function Resume-Ricerca {
  # Riprende la ricerca messa in pausa dalla Silenziosa (se nel frattempo non l'hai disattivata tu).
  if (-not (Get-ItemProperty -Path $SilKey -Name 'Ricerca' -ErrorAction SilentlyContinue).Ricerca) { return $false }
  $sv = Get-Service -Name WSearch -ErrorAction SilentlyContinue
  if ($sv -and [string]$sv.StartType -ne 'Disabled' -and [string]$sv.Status -eq 'Stopped') {
    try { $sv.Start(); $sv.WaitForStatus('Running', [TimeSpan]::FromSeconds(15)) } catch {}
    $sv.Refresh()
    if ([string]$sv.Status -eq 'Stopped') { return $false } # resta segnata: la riprende la prossima modalità
  }
  Remove-ItemProperty -Path $SilKey -Name 'Ricerca' -ErrorAction SilentlyContinue
  return $true
}
function Exit-Silenziosa {
  $t = Undo-Turbo
  $r = Resume-Ricerca
  $k = Get-Item -LiteralPath $SilKey -ErrorAction SilentlyContinue
  if ($k -and $k.ValueCount -eq 0) { Remove-Item -LiteralPath $SilKey -Recurse -Force -ErrorAction SilentlyContinue }
  return ($t -or $r)
}
`

var modeScripts = map[string]string{
	"normale": modeBase + `
[void](Exit-Silenziosa) # 3.3.2: turbo e ricerca come prima della Silenziosa
powercfg /overlaysetactive 00000000-0000-0000-0000-000000000000 2>$null | Out-Null
$rp = Restore-Prev
Remove-HighAdded # 3.2 (correttore L): il piano aggiunto da Tasso se ne va quando non serve più
if ($TassoInMeeting) {
  if ($rp) { Say 'Modalità Normale: ho rimesso piano energetico, mouse e tempi dello schermo come li avevi tu.' }
  else { Say 'Modalità Normale: equilibrio tra velocità e consumi.' }
  Say 'Notifiche: restano spente finché è accesa la Modalità riunione. Quando la spegni tornano come prima.'
}
elseif ($rp) { Say 'Modalità Normale: ho rimesso piano energetico, mouse, notifiche e tempi dello schermo come li avevi tu.' }
else { Say 'Modalità Normale: equilibrio tra velocità e consumi, notifiche attive.' }
`,
	"gaming": modeBase + `
Save-Prev (-not $TassoNoPiano)
[void](Exit-Silenziosa)
Undo-FpsMouse
Use-PianoGioco
Set-Toasts 0
SetDw 'HKCU:\Software\Microsoft\GameBar' 'AutoGameModeEnabled' 1
Say 'Modalità Gioco di Windows attiva, notifiche in pausa.'
if ($script:TassoPianoAlto) { Say 'Modalità Gaming pronta: piano energetico al massimo, notifiche in pausa.' }
else { Say 'Modalità Gaming pronta: notifiche in pausa e Modalità Gioco accesa (il piano energetico resta com''era).' }
`,
	"fps": modeBase + `
Save-Prev (-not $TassoNoPiano)
[void](Exit-Silenziosa)
Use-PianoGioco
Set-Toasts 0
SetDw 'HKCU:\Software\Microsoft\GameBar' 'AutoGameModeEnabled' 1
Set-MouseAccel $false
Say 'Accelerazione del mouse spenta: mira più precisa.'
Say 'Modalità FPS competitivo pronta. Consiglio: nel gioco usa la frequenza massima del monitor.'
`,
	"film": modeBase + `
Save-Prev
[void](Exit-Silenziosa)
Undo-FpsMouse
[void](Use-Plan $BAL)
powercfg /overlaysetactive 00000000-0000-0000-0000-000000000000 2>$null | Out-Null
Set-CpuMax 100
Set-Toasts 0
powercfg /change monitor-timeout-ac 0 | Out-Null
powercfg /change standby-timeout-ac 0 | Out-Null
# anche a batteria: Save-Prev ha salvato i tempi di prima, "Normale" li rimette
powercfg /change monitor-timeout-dc 0 | Out-Null
powercfg /change standby-timeout-dc 0 | Out-Null
Say 'Modalità Film: niente notifiche, lo schermo non si spegne durante il film.'
if ($TassoBatteria) { Say 'Sei a batteria: lo schermo e il PC non si spengono e il portatile si scarica prima. Torna a Normale quando il film finisce.' }
`,
	"silenzioso": modeBase + `
Save-Prev
Undo-FpsMouse
if (-not (Use-Plan $SAVER)) { [void](Use-Plan $BAL); powercfg /overlaysetactive 961cc777-2547-4f9d-8174-7d86181b8a7a 2>$null | Out-Null }
Set-CpuMax 70
$turbo = Set-TurboOff
$ricerca = Pause-Ricerca
if ($turbo -and $ricerca) { Say 'Modalità Silenziosa: processore senza turbo e al massimo al 70%, ricerca di Windows in pausa: meno calore dal processore.' }
elseif ($turbo) { Say 'Modalità Silenziosa: processore senza turbo e al massimo al 70%: meno calore dal processore.' }
elseif ($ricerca) { Say 'Modalità Silenziosa: processore al massimo al 70%, ricerca di Windows in pausa: meno calore dal processore.' }
else { Say 'Modalità Silenziosa: processore al massimo al 70%: meno calore dal processore.' }
Say 'Le ventole della scheda video e la pompa del raffreddamento a liquido si regolano dal BIOS o dal loro programma.'
if ($TassoInMeeting) { Say 'Notifiche: restano spente finché è accesa la Modalità riunione. Quando la spegni tornano come prima.' }
else {
  # C2B-9: le notifiche tornano come le avevi tu (salvate da Save-Prev), non sempre accese
  $pt = Get-ItemProperty -Path $PrevKey -ErrorAction SilentlyContinue
  if ($pt -and $pt.Ok -and $null -ne $pt.Toasts) { Set-Toasts ([int]$pt.Toasts) }
}
`,
}
