package main

// Funzioni 2.4: backup di foto e documenti con un clic, collegamento sul Desktop.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// backup copia foto, documenti, desktop, video e musica in una cartella scelta dall'utente
// (una chiavetta o un disco esterno). Copia, non sposta: gli originali restano.
//
// La copia gira come utente normale (avviaDaUtente, come l'agenda di Outlook), non dentro Tasso
// amministratore: la cartella di arrivo la sceglie l'utente, e su un disco NTFS un programma
// qualsiasi poteva metterci una giunzione durante la copia e far scrivere robocopy, da
// amministratore, dentro Windows. Come utente robocopy può scrivere solo dove può scrivere lui.
// Lo script scrive l'avanzamento in un file (backup.txt) che Tasso legge e manda alla pagina.
func backup() {
	var msgs []string
	fine := func(res interface{}, extra ...string) {
		for _, m := range extra {
			msgs = append(msgs, m)
			emit("onBackupProgress", m)
		}
		emit("onBackupDone", map[string]interface{}{"msgs": msgs, "result": res})
	}
	ko := map[string]interface{}{"ok": false}
	dir := filepath.Join(appDir, "backup-usb")
	blocco := filepath.Join(dir, "backup.lock")
	prog := filepath.Join(dir, "backup.txt")
	if creaCartellaApp(dir) != nil {
		fine(ko, "Non riesco a preparare il backup: riprova tra poco.")
		return
	}
	if agendaScriptVivo(blocco) { // stesso controllo dell'agenda: il file resta bloccato finché lo script è vivo
		fine(ko, "Un backup è già in corso: aspetta che finisca.")
		return
	}
	if scriptBloccatiDaUfficio() {
		fine(ko, errScriptBloccati.Error())
		return
	}
	ps := filepath.Join(dir, "backup.ps1")
	_ = togliFileApp(prog)
	if scriviFileApp(ps, append([]byte{0xEF, 0xBB, 0xBF}, []byte(strings.ReplaceAll(trPS(backupScript), "\n", "\r\n"))...), 0o644) != nil {
		fine(ko, "Non riesco a preparare il backup: riprova tra poco.")
		return
	}
	args := `-NoProfile -NonInteractive -ExecutionPolicy RemoteSigned -File "` + ps + `"` // fin331-06: niente -WindowStyle Hidden, la finestra la nasconde già avviaDaUtente (SW_HIDE)
	if err := avviaDaUtente(sysExe("powershell.exe"), args, dir, true); err != nil {
		if errors.Is(err, windows.ERROR_ACCESS_DISABLED_BY_POLICY) {
			fine(ko, errScriptBloccati.Error()) // AppLocker vieta powershell.exe
			return
		}
		fine(ko, "Non riesco ad avviare il backup come utente normale: riprova tra poco (Esplora file deve essere aperto).")
		return
	}
	letti := 0
	partito := false
	inizio := time.Now()
	// Si segue finché lo script è vivo (un backup grande su una chiavetta lenta dura anche più di 3
	// ore); il limite di un giorno è solo una sicurezza.
	for time.Since(inizio) < 24*time.Hour {
		time.Sleep(2 * time.Second)
		vivo := agendaScriptVivo(blocco)
		if vivo {
			partito = true
		}
		b, err := leggiFileApp(prog)
		if err == nil {
			righe := strings.Split(strings.TrimPrefix(string(b), "\ufeff"), "\n")
			// l'ultima riga può essere a metà: la leggo solo quando è finita (o lo script è finito)
			fino := len(righe) - 1
			if !vivo {
				fino = len(righe)
			}
			for ; letti < fino; letti++ {
				r := strings.TrimRight(righe[letti], "\r")
				switch {
				case strings.TrimSpace(r) == "LIMITATO": // AppLocker: lo script non può lavorare
					_ = togliFileApp(prog)
					fine(ko, errScriptBloccati.Error())
					return
				case strings.HasPrefix(r, "MSG "):
					m := taglia(strings.TrimPrefix(r, "MSG "), 400)
					msgs = append(msgs, m)
					emit("onBackupProgress", m)
				case strings.HasPrefix(r, "JSON "):
					var res map[string]interface{}
					_ = json.Unmarshal([]byte(strings.TrimPrefix(r, "JSON ")), &res)
					_ = togliFileApp(prog)
					if res == nil {
						res = ko
					}
					fine(res)
					return
				}
			}
		}
		// 2 minuti per partire: su un PC lento l'antivirus può controllare lo script a lungo
		if !vivo && (partito || time.Since(inizio) > 2*time.Minute) {
			break // lo script è finito senza risultato, o non è mai partito
		}
	}
	if agendaScriptVivo(blocco) {
		// robocopy continua: non dico "si è fermato"
		fine(ko, "Il backup è ancora in corso: lascia la chiavetta collegata. Tasso non ne segue più l'avanzamento.")
		return
	}
	_ = togliFileApp(prog)
	fine(ko, "Il backup si è fermato prima della fine: controlla la chiavetta o il disco e riprova.")
}

// desktopShortcut crea un collegamento a Tasso sul Desktop.
func desktopShortcut() string {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return "no"
	}
	var last string
	r := runPSArgs(desktopShortcutScript, map[string]interface{}{"exe": exe}, time.Minute, func(m string) { last = m })
	if r.JSON == "ok" {
		// Il collegamento nuovo prende subito l'icona del tema in uso (non solo alla prossima apertura).
		go func() {
			defer guard("icone-collegamenti")
			aggiornaCollegamenti()
		}()
		return "ok"
	}
	if r.JSON == "gia" {
		return "gia"
	}
	if last == "" {
		last = "Non sono riuscito a creare il collegamento."
	}
	return last
}

// backupScript gira da solo come utente normale (niente preludio di Tasso): Say e il risultato
// vanno nel file backup.txt accanto allo script, che Tasso legge.
const backupScript = `
# AppLocker (modalità linguaggio limitato): niente funziona, lo si dice a Tasso (psLimitato)
if ($ExecutionContext.SessionState.LanguageMode -ne 'FullLanguage') { Set-Content -LiteralPath (Join-Path $PSScriptRoot 'backup.txt') -Value 'LIMITATO'; exit 3 }
# un solo backup alla volta: il file resta bloccato finché questo PowerShell è vivo
try { $lk = [IO.File]::Open((Join-Path $PSScriptRoot 'backup.lock'), 'OpenOrCreate', 'ReadWrite', 'None') } catch { exit }
$prog = Join-Path $PSScriptRoot 'backup.txt'
function Scrivi-Riga([string]$r) { try { [IO.File]::AppendAllText($prog, $r + [Environment]::NewLine, (New-Object Text.UTF8Encoding $false)) } catch {} }
function Say([string]$m) { Scrivi-Riga ('MSG ' + ($m -replace '[\r\n]+', ' ')) }
function Fine($o) { Scrivi-Riga ('JSON ' + (ConvertTo-Json -InputObject $o -Compress)) }
$sh = New-Object -ComObject Shell.Application
$f = $sh.BrowseForFolder(0, 'Scegli dove salvare il backup (una chiavetta o un disco esterno)', 0x11)
if (-not $f) { Say 'Backup annullato.'; Fine ([ordered]@{ ok = $false }); return }
$dest = ''
try { $dest = [string]$f.Self.Path } catch {}
if (-not $dest -or -not (Test-Path -LiteralPath $dest)) { Say 'Cartella non valida.'; Fine ([ordered]@{ ok = $false }); return }
# La cartella del backup non può stare dentro quelle da copiare (per es. il Desktop): robocopy
# copierebbe il backup dentro sé stesso fino a riempire il disco.
$destFull = [IO.Path]::GetFullPath($dest).TrimEnd('\') + '\'
foreach ($s in @('MyPictures', 'MyDocuments', 'Desktop', 'MyVideos', 'MyMusic')) {
  $p = [Environment]::GetFolderPath($s)
  if ($p -and $destFull.StartsWith(([IO.Path]::GetFullPath($p).TrimEnd('\') + '\'), [StringComparison]::OrdinalIgnoreCase)) {
    Say 'Questa cartella è dentro quelle da copiare (Documenti, Desktop, Immagini, Video o Musica): scegli una chiavetta o un disco esterno.'
    Fine ([ordered]@{ ok = $false }); return
  }
}
$stamp = Get-Date -Format 'yyyy-MM-dd'
$out = Join-Path $dest ('Backup_Tasso_' + $stamp)
New-Item -ItemType Directory -Path $out -Force | Out-Null
$n = 0; $fail = @()
foreach ($s in @('MyPictures', 'MyDocuments', 'Desktop', 'MyVideos', 'MyMusic')) {
  $p = [Environment]::GetFolderPath($s)
  if (-not $p -or -not (Test-Path -LiteralPath $p)) { continue }
  # Il nome che si vede in Esplora file (Immagini, Documenti...), non quello inglese della cartella vera.
  $name = ''
  try { $name = [string](New-Object -ComObject Shell.Application).Namespace($p).Self.Name } catch {}
  $name = ($name -replace '[\\/:*?"<>|]', '_').Trim()
  if (-not $name) { $name = Split-Path $p -Leaf }
  Say ('Copio ' + $name + '...')
  $d = Join-Path $out $name
  # C2B-1: prima c'era /XJ, che salta anche le cartelle di OneDrive (hanno il segno ReparsePoint come le
  # giunzioni): con Documenti in OneDrive si copiavano solo i file sciolti e Tasso diceva "Copiato tutto".
  # Adesso una visita trova: i collegamenti veri (giunzioni e collegamenti simbolici, da saltare con /XD),
  # i file "solo online" di OneDrive (0x441000: mai scaricarli) e i file veri da copiare (non nascosti né
  # di sistema, come /XA:SH), per controllare alla fine che ci siano tutti.
  $pFull = [IO.Path]::GetFullPath($p).TrimEnd('\')
  $xd = New-Object System.Collections.ArrayList
  $veri = New-Object System.Collections.ArrayList
  $online = 0; $nonLette = 0
  $pila = New-Object System.Collections.Stack
  $pila.Push($pFull)
  while ($pila.Count) {
    $c = [string]$pila.Pop()
    # 3.3.5: una cartella che Windows non lascia leggere conta come mancante (prima si saltava in silenzio)
    $eLett = $null; $voci = @(Get-ChildItem -LiteralPath $c -Force -ErrorAction SilentlyContinue -ErrorVariable eLett)
    if ($eLett) { $nonLette++ }
    foreach ($it in $voci) {
      if ($it.PSIsContainer) {
        # le giunzioni di Windows dentro Documenti (Musica, Immagini, Video): nascoste, di sistema e chiuse a tutti
        if (([int64]$it.Attributes -band 0x406) -eq 0x406) { [void]$xd.Add($it.FullName); continue }
        if ([string]$it.LinkType -in @('Junction', 'SymbolicLink')) { [void]$xd.Add($it.FullName) } else { $pila.Push($it.FullName) }
        continue
      }
      $at = [int64]$it.Attributes
      if ($at -band 0x441000) { $online++; continue }
      if ($at -band 0x6) { continue }
      [void]$veri.Add($it)
    }
  }
  $code = 16; $nonCopiati = @{}
  if ($online -eq 0) {
    # Niente file solo online: robocopy, come prima, ma senza /XJ (le giunzioni vere con /XD).
    # 3.3.4: /FFT = ore uguali entro 2 secondi. Le chiavette FAT32 segnano l'ora a passi di 2 secondi:
    # senza, ogni file sembrava cambiato e il backup ricopiava tutto ogni volta.
    $arg = @($pFull, $d, '/E', '/R:1', '/W:1', '/NFL', '/NDL', '/NJH', '/NJS', '/XA:SHO', '/FFT')
    if ($xd.Count) { $arg += '/XD'; $arg += @($xd) }
    try { & robocopy.exe @arg 2>$null | Out-Null; $code = $LASTEXITCODE } catch {}
  } else {
    # Ci sono file solo online: robocopy li scaricherebbe tutti. Copio uno per uno solo i file veri.
    $code = 0
    foreach ($it in $veri) {
      $dst = Join-Path $d $it.FullName.Substring($pFull.Length).TrimStart('\')
      try {
        $q = [IO.FileInfo]::new($dst)
        # 3.3.4: stessa ora entro 2 secondi (FAT32), come /FFT di robocopy qui sopra
        if ($q.Exists -and $q.Length -eq $it.Length -and [Math]::Abs(($q.LastWriteTimeUtc - $it.LastWriteTimeUtc).TotalSeconds) -le 2) { continue }
        [void][IO.Directory]::CreateDirectory([IO.Path]::GetDirectoryName($dst))
        [IO.File]::Copy($it.FullName, $dst, $true)
      } catch { $nonCopiati[$it.FullName] = 1 }  # 3.3.5: nella copia può esserci la versione vecchia, grande uguale
    }
  }
  # Il controllo vero: ogni file di partenza deve esserci all'arrivo, con la stessa grandezza.
  $manca = 0
  foreach ($it in $veri) {
    $dst = Join-Path $d $it.FullName.Substring($pFull.Length).TrimStart('\')
    $q = $null; try { $q = [IO.FileInfo]::new($dst) } catch {}
    if ($nonCopiati.ContainsKey($it.FullName) -or -not $q -or -not $q.Exists -or $q.Length -ne $it.Length) { $manca++ }
  }
  if ($nonLette) { Say ('Windows non mi lascia leggere alcune cartelle, quindi non le ho copiate: ' + $name + ' (' + $nonLette + ').') }
  if ($code -lt 8 -and $manca -eq 0 -and $nonLette -eq 0) { $n++ }
  else {
    $fail += $name
    $quanti = ''
    if ($manca) { $quanti = ' (' + $manca + ' file su ' + $veri.Count + ')' }
    if ($manca -or $code -ge 8) { Say ('Attenzione: alcuni file di ' + $name + ' non sono stati copiati' + $quanti + ': disco pieno, file troppo grandi per la chiavetta, percorsi troppo lunghi o file in uso.') }
  }
}
if ($fail.Count) { Say ('Backup finito, ma NON completo: controlla ' + ($fail -join ', ') + '. Le copie sono in: ' + $out) }
else { Say ('Backup finito. Copiato tutto (tranne i file nascosti e di sistema) in: ' + $out) }
Say 'I file di OneDrive che sono solo online (nuvoletta) non vengono copiati: sono già al sicuro su OneDrive.'
Fine ([ordered]@{ ok = ($fail.Count -eq 0); path = $out; folders = $n })
`

const desktopShortcutScript = `
$exe = [string]$A.exe
if (-not $exe -or -not (Test-Path -LiteralPath $exe)) { Say 'Non trovo il programma.'; return }
try {
  $ws = New-Object -ComObject WScript.Shell
  # Se sul Desktop c'è già un collegamento a questo Tasso (anche quelli dell'installatore), non ne faccio un doppione.
  $full = [IO.Path]::GetFullPath($exe)
  foreach ($dk in @([Environment]::GetFolderPath('Desktop'), [Environment]::GetFolderPath('CommonDesktopDirectory'))) {
    if (-not $dk) { continue }
    foreach ($nm in @('Tasso Gaming.lnk', 'Tasso Ufficio.lnk', 'Tasso.lnk')) {
      $q = Join-Path $dk $nm
      if (-not (Test-Path -LiteralPath $q)) { continue }
      $t = ''; try { $t = [string]$ws.CreateShortcut($q).TargetPath } catch {}
      if ($t -and [string]::Equals([IO.Path]::GetFullPath($t), $full, [StringComparison]::OrdinalIgnoreCase)) { [Console]::Out.WriteLine('JSON gia'); return }
    }
  }
  $lnk = Join-Path ([Environment]::GetFolderPath('Desktop')) 'Tasso.lnk'
  $s = $ws.CreateShortcut($lnk)
  $s.TargetPath = $exe
  $s.IconLocation = $exe + ',0'
  $s.Description = 'Tasso - pulisce, ripara e velocizza il PC'
  $s.Save()
  if (-not (Test-Path -LiteralPath $lnk)) { throw 'no' }
  Say 'Collegamento a Tasso creato sul Desktop.'
  [Console]::Out.WriteLine('JSON ok')
} catch { Say 'Non sono riuscito a creare il collegamento.' }
`
