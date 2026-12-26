package main

// undoCmdPS: aiuto per le riparazioni che cambiano servizi o impostazioni di rete (che non stanno
// nel registro dell'utente): prima di cambiare, scrivono in %LOCALAPPDATA%\Tasso\backup-registro un
// file .cmd con i comandi che rimettono com'era. "Torna indietro" lo mette nell'elenco dei file per
// tornare come prima (fileDaRimettere); con un doppio clic chiede da solo il permesso di
// amministratore (servizi e rete lo vogliono) e rimette i valori di prima.
const undoCmdPS = `
function New-UndoCmd([string[]]$cmds, [string]$label, [string]$done) {
  # Il file lo prepara lo script nella cartella temporanea di Tasso (Programmi) e in backup-registro lo
  # mette Tasso senza seguire giunzioni (Save-TassoCopy, steps.go).
  $s = New-TassoTmp '.cmd'
  if (-not $s) { return '' }
  $f = ''
  try {
    # 3.3.5: prima chiedeva a "net session", che senza il servizio Server dice no anche da amministratore e il
    # file si riapriva senza fine. fltmc non dipende da servizi, e comunque si riapre una volta sola.
    $head = @('@echo off', 'chcp 65001 >nul', 'fltmc >nul 2>&1', 'if not errorlevel 1 goto admin', 'if "%~1"=="elevato" goto admin', 'set "TASSO_UNDO=%~f0"', 'powershell.exe -NoProfile -Command "Start-Process -FilePath $env:TASSO_UNDO -ArgumentList elevato -Verb RunAs"', 'exit /b', ':admin')
    [IO.File]::WriteAllLines($s, [string[]]($head + $cmds + @(('echo ' + $done), 'pause')), (New-Object Text.UTF8Encoding $false))
    $f = Save-TassoCopy $s ($label + '_' + (Get-Date -Format 'yyyyMMdd_HHmmss') + '.cmd')
    # C3B-N5 (3.3.3): l'impronta SHA-256 del file va in Programmi\Tasso\lavoro\undo (scrivono solo gli
    # amministratori). Il .cmd sta nella cartella dell'utente, dove un programma qualsiasi lo può
    # cambiare: "Torna indietro" avvisa se non è più quello scritto da Tasso.
    if ($f) {
      $hd = Join-Path (Split-Path -Parent $TassoTmp) 'undo'
      if (-not [IO.Directory]::Exists($hd)) { [void][IO.Directory]::CreateDirectory($hd) }
      $h = (Get-FileHash -LiteralPath $s -Algorithm SHA256).Hash
      if ($h) { [IO.File]::WriteAllText((Join-Path $hd ([IO.Path]::GetFileName($f) + '.sha256')), $h.ToLower()) }
    }
  } catch {}
  Remove-Item -LiteralPath $s -Force -ErrorAction SilentlyContinue
  return $f
}
function Get-ScStart([string]$t) {
  # Tipo di avvio di Get-Service -> valore di "sc config ... start=".
  switch ($t) { 'Disabled' { return 'disabled' } 'Manual' { return 'demand' } 'Automatic' { return 'auto' } 'Boot' { return 'boot' } 'System' { return 'system' } }
  return ''
}
function Say-UndoCmd([string]$f) {
  if ($f) { Say ('Per tornare come prima: doppio clic su ' + $f) }
}
`
