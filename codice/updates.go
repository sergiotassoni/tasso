package main

// Aggiornamento dei programmi con winget (gratuito, già dentro Windows 10/11):
// Tasso mostra quali programmi hanno una versione nuova e li aggiorna uno per uno o tutti insieme.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"tasso/datiutente"
)

var wingetIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+\-]{1,127}$`)

// nomiAggiornamenti: id di winget → nome del programma, dall'ultimo elenco letto. Nei messaggi
// dell'aggiornamento si legge "Aggiornato: Mozilla Firefox", non "Aggiornato: Mozilla.Firefox".
var (
	nomiAggMu         sync.Mutex
	nomiAggiornamenti = map[string]string{}
	verAggiornamenti  = map[string]string{} // id → versione installata, per controllare che dopo sia cambiata davvero
)

func updatesList() {
	r := runPS(updatesListScript, 5*time.Minute, func(m string) { emit("onUpdatesProgress", m) })
	res := decodeJSON(r.JSON)
	if res == nil {
		res = map[string]interface{}{"ok": false, "error": "Non sono riuscito a leggere gli aggiornamenti."}
	}
	if m, ok := res.(map[string]interface{}); ok {
		nomi, ver := map[string]string{}, map[string]string{}
		var firma []string
		if it, ok := m["items"].([]interface{}); ok {
			for _, x := range it {
				if v, ok := x.(map[string]interface{}); ok {
					v["src"] = srcTesto(v["src"]) // correzioni-5: la fonte sempre come testo
					id, _ := v["id"].(string)
					n, _ := v["name"].(string)
					if id != "" && nomeWingetValido(n) {
						nomi[id] = n
					}
					if w, _ := v["ver"].(string); id != "" && w != "" {
						if _, doppio := ver[id]; doppio {
							w = "" // due versioni dello stesso programma: non si saprebbe quale guardare
						}
						ver[id] = w
					}
					if id != "" && updFirma(n, id) {
						firma = append(firma, strings.ToLower(id)) // P76: escluso di base
					}
				}
			}
		}
		if _, ok := m["items"]; ok {
			updFirmaRicorda(firma)
		}
		nomiAggMu.Lock()
		nomiAggiornamenti, verAggiornamenti = nomi, ver
		nomiAggMu.Unlock()
		if it, ok := m["items"].([]interface{}); ok {
			aggiungiPercheAgg(it)
		}
	}
	// 3.3.3: emitRaw: i nomi dei programmi non passano dal traduttore della pagina (che cambiava pezzi
	// di nomi come "Mappe" o "Foto"); l'unico testo da tradurre è l'errore.
	if m, ok := res.(map[string]interface{}); ok {
		if e, ok := m["error"].(string); ok {
			m["error"] = trGo(e)
		}
	}
	emitRaw("onUpdates", res)
	// La lista è già sullo schermo: le icone vere dei programmi arrivano dopo (icone_programmi.go).
	if m, ok := res.(map[string]interface{}); ok {
		iconeAggiornamenti(m)
	}
}

// updatesApply aggiorna solo i programmi scelti: id di winget, oppure "n:" e il nome esatto per quelli
// che winget mostra senza id. Mai "upgrade --all": aggiornerebbe anche quelli senza spunta.
func updatesApply(ids []string) {
	var ok, nomi []string
	var msgs []string
	setMu.Lock()
	esclusi := append([]string{}, settings.UpdEsclusi...)
	setMu.Unlock()
	for _, id := range ids {
		if n, isNome := strings.CutPrefix(id, "n:"); isNome {
			if nomeWingetValido(n) {
				nomi = append(nomi, n)
			}
			continue
		}
		if wingetIDRe.MatchString(id) {
			// P76: il programma per la firma si aggiorna solo se l'utente ha rimesso la spunta
			// (anche se la pagina, con "Aggiorna tutto da solo", lo manda prima di sapere che è escluso).
			if updEsclusoDiBase(esclusi, id) {
				nomiAggMu.Lock()
				n := nomiAggiornamenti[id]
				nomiAggMu.Unlock()
				if n == "" {
					n = id
				}
				m := "Non aggiornato: " + n + " (programma per la firma digitale: aggiornalo a mano quando non stai firmando)"
				msgs = append(msgs, m)
				emit("onUpdatesProgress", m)
				continue
			}
			ok = append(ok, id)
		}
	}
	if len(ok) == 0 && len(nomi) == 0 {
		if len(msgs) == 0 {
			msgs = append(msgs, "Niente da aggiornare.")
		}
	} else {
		etichette, versioni := map[string]string{}, map[string]string{}
		nomiAggMu.Lock()
		for _, id := range ok {
			if n := nomiAggiornamenti[id]; n != "" {
				etichette[id] = n
			}
			if w := verAggiornamenti[id]; w != "" {
				versioni[id] = w
			}
		}
		nomiAggMu.Unlock()
		args := map[string]interface{}{"ids": ok, "names": nomi, "labels": etichette, "versions": versioni}
		avanza := nuovoWingetAvanza() // 3.3.4: a che punto è il programma in corso (updates_avanza.go)
		runPSDetto(updatesApplyScript, args, 90*time.Minute, func(m string) {
			// "WINGET ...": una riga dell'uscita di winget mentre lavora (non si mostra e non si registra:
			// serve solo a dire "Sto scaricando… 12 MB / 85 MB" o "Sto installando…")
			if l, ok := strings.CutPrefix(m, "WINGET "); ok {
				if p := avanza.riga(l); p != nil {
					emitRaw("onUpdatesPart", p)
				}
				return
			}
			// "PASSO 3/28": a che punto siamo, per la barra di avanzamento (non è un messaggio da mostrare)
			if pas, ok := strings.CutPrefix(m, "PASSO "); ok {
				avanza = nuovoWingetAvanza() // programma nuovo: si riparte da "in corso"
				if i, n, ok2 := strings.Cut(strings.TrimSpace(pas), "/"); ok2 {
					emit("onUpdatesStep", map[string]interface{}{"i": atoiSicuro(i), "n": atoiSicuro(n)})
				}
				return
			}
			// "REGISTRO {...}": come è andato un programma, solo per logs\aggiornamenti.txt (non si mostra)
			if j, ok := strings.CutPrefix(m, "REGISTRO "); ok {
				registraAggiornamento(j)
				return
			}
			msgs = append(msgs, m)
			emit("onUpdatesProgress", m)
		})
	}
	emit("onUpdatesDone", map[string]interface{}{"msgs": msgs})
	updatesList()
}

// registraAggiornamento: una riga in logs\aggiornamenti.txt per ogni programma provato (nome, id,
// esito, codice di winget e dell'installatore, ultime righe di winget). Serve a capire perché un
// aggiornamento non riesce. Niente dati personali: la cartella dell'utente e il suo nome diventano
// %USERPROFILE% e %USERNAME%. Piccolo come avvio.txt (oltre i 64 KB diventa .old).
func registraAggiornamento(j string) {
	var r struct {
		Nome         string   `json:"nome"`
		Sel          string   `json:"sel"`
		Esito        string   `json:"esito"`
		Codice       string   `json:"codice"`
		Installatore string   `json:"installatore"`
		Secondi      int      `json:"secondi"`
		Righe        []string `json:"righe"`
	}
	if json.Unmarshal([]byte(j), &r) != nil {
		return
	}
	ricordaEsitoAgg(r.Sel, r.Esito, r.Codice, r.Installatore)
	var b strings.Builder
	fmt.Fprintf(&b, "%s  %s [%s]: esito %s, codice winget %s", time.Now().Format("02/01 15:04:05"), r.Nome, r.Sel, r.Esito, r.Codice)
	if r.Installatore != "" {
		fmt.Fprintf(&b, ", installatore %s", r.Installatore)
	}
	fmt.Fprintf(&b, ", %d s\r\n", r.Secondi)
	if r.Esito != "ok" && r.Esito != "gia" {
		for i, l := range r.Righe {
			if i >= 6 {
				break
			}
			l = senzaDatiUtente(l) // prima di accorciare: un nome tagliato a metà non verrebbe tolto
			if len(l) > 200 {
				l = strings.ToValidUTF8(l[:200], "")
			}
			fmt.Fprintf(&b, "    > %s\r\n", l)
		}
	}
	p := filepath.Join(appDir, "logs", "aggiornamenti.txt")
	giraRegistroBreve(p)
	f, err := apriLogApp(p, os.O_WRONLY|os.O_CREATE|os.O_APPEND) // sicuro_scrittura.go: niente giunzioni
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(b.String())
}

// profiliSessione: su Windows la cartella del profilo dell'utente collegato, se Tasso gira come un
// altro amministratore (sensori_avvio_windows.go). nil altrove.
var profiliSessione func() []string

// senzaDatiUtente: toglie da una riga la cartella dell'utente e il suo nome (maiuscole o minuscole).
// Anche quelli dell'utente collegato quando Tasso gira come un altro amministratore (B-12).
// Il lavoro vero è in datiutente.Togli (con i test, collaudo 3.3.2 D1).
func senzaDatiUtente(l string) string {
	profili := []string{os.Getenv("USERPROFILE")}
	if profiliSessione != nil {
		profili = append(profili, profiliSessione()...)
	}
	return datiutente.Togli(l, profili, []string{os.Getenv("USERNAME")})
}

// atoiSicuro: numero da un testo corto di sole cifre; 0 se non è un numero.
func atoiSicuro(t string) int {
	t = strings.TrimSpace(t)
	if t == "" || len(t) > 6 {
		return 0
	}
	n := 0
	for _, r := range t {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
	}
	return n
}

// nomeWingetValido: un nome di programma che si può passare a "winget upgrade --name ... --exact".
// No nomi accorciati da winget (…), virgolette, a capo o caratteri di controllo.
func nomeWingetValido(n string) bool {
	if n == "" || n != strings.TrimSpace(n) || len(n) > 200 || strings.ContainsAny(n, "\"\u2026`") {
		return false
	}
	for _, r := range n {
		if r < 32 || r == 127 {
			return false
		}
	}
	return true
}

const updatesListScript = `
$wg = Get-Winget
if (-not $wg) { [Console]::Out.WriteLine('JSON ' + (ConvertTo-Json -InputObject ([ordered]@{ ok = $false; error = 'winget non c''è su questo PC. Si installa gratis dal Microsoft Store: cerca "Programma di installazione app".' }) -Compress)); return }
[Console]::OutputEncoding = [Text.Encoding]::UTF8
$OutputEncoding = [Text.Encoding]::UTF8
Say 'Chiedo a winget quali programmi hanno una versione nuova...'
# Gli ID completi: la tabella di winget a volte li accorcia con "…", l'esportazione no.
$full = @()
$tmp = Join-Path $env:TEMP ('tasso-winget-' + [guid]::NewGuid().ToString('N') + '.json')
try {
  & $wg export -o $tmp --accept-source-agreements --disable-interactivity 2>$null | Out-Null
  if (Test-Path -LiteralPath $tmp) {
    $j = Get-Content -LiteralPath $tmp -Raw -Encoding UTF8 | ConvertFrom-Json
    foreach ($s in @($j.Sources)) { foreach ($p in @($s.Packages)) { if ($p.PackageIdentifier) { $full += [string]$p.PackageIdentifier } } }
  }
} catch {} finally { Remove-Item -LiteralPath $tmp -Force -ErrorAction SilentlyContinue }
$lines = @(& $wg upgrade --accept-source-agreements --disable-interactivity 2>$null | ForEach-Object { ([string]$_) -replace '^.*\r', '' })
# P22: il codice di uscita di winget (0x8A150014 = nessun programma trovato, 0x8A15002B = niente da aggiornare: non sono errori)
$wgCode = $LASTEXITCODE
$hi = -1
for ($i = 1; $i -lt $lines.Count; $i++) { if ($lines[$i] -match '^-{10,}\s*$') { $hi = $i - 1; break } }
$items = New-Object System.Collections.ArrayList
if ($hi -ge 0) {
  $h = $lines[$hi]
  $cols = @([regex]::Matches($h, '\S+') | ForEach-Object { $_.Index })
  if ($cols.Count -ge 4) {
    for ($i = $hi + 2; $i -lt $lines.Count; $i++) {
      $l = $lines[$i]
      if (-not $l.Trim()) { break }
      # la riga finale di winget ("2 pacchetti ... --include-unknown ...") non è un programma
      if ($l -match '--include-(unknown|pinned)') { break }
      if ($l.Length -lt $cols[3]) { continue }
      $cut = { param($a, $b) if ($a -ge $l.Length) { return '' }; if ($b -lt 0 -or $b -gt $l.Length) { return $l.Substring($a).Trim() }; return $l.Substring($a, $b - $a).Trim() }
      $name = & $cut $cols[0] $cols[1]
      $id = & $cut $cols[1] $cols[2]
      $ver = & $cut $cols[2] $cols[3]
      $av = if ($cols.Count -ge 5) { & $cut $cols[3] $cols[4] } else { & $cut $cols[3] -1 }
      # giro 4 (G4-03): la fonte (winget, msstore): la spunta tolta senza id vale solo per quel programma
      $src = if ($cols.Count -ge 5) { & $cut $cols[4] -1 } else { '' }
      # C2A-5: winget allinea le colonne per larghezza a schermo (una lettera cinese, giapponese o coreana
      # vale 2): con un nome così le posizioni si spostano. Allora si taglia da destra: fonte, disponibile,
      # versione e id non hanno spazi (la versione può essere "< 1.2").
      # 3.3.5: anche l'intestazione può averle (Windows giapponese o cinese): allora tutte le righe si tagliano da destra
      if (($h + $l) -match '[\u1100-\u115F\u2E80-\uA4CF\uAC00-\uD7A3\uF900-\uFAFF\uFE30-\uFE4F\uFF00-\uFF60\uFFE0-\uFFE6]' -or $id -match '\s') {
        $tk = @($l.Trim() -split '\s+')
        $k = if ($cols.Count -ge 5) { 1 } else { 0 }
        $p = $tk.Count - 3 - $k
        if ($p -lt 1) { continue }
        $src = if ($k) { $tk[$tk.Count - 1] } else { '' }
        $av = $tk[$tk.Count - 1 - $k]
        $ver = $tk[$tk.Count - 2 - $k]
        if ($p -ge 2 -and ($tk[$p] -eq '<' -or $tk[$p] -eq '>')) { $ver = $tk[$p] + ' ' + $ver; $p-- }
        $id = $tk[$p]
        $name = ($tk[0..($p - 1)] -join ' ')
      }
      if (-not $id -or -not $av) { continue }
      # un id di winget non ha mai spazi: se ne ha, la riga non è un programma
      if ($id -match '\s') { continue }
      if ($id.EndsWith([string][char]0x2026)) {
        $pre = $id.TrimEnd([char]0x2026)
        $m = @($full | Where-Object { $_.StartsWith($pre, [StringComparison]::OrdinalIgnoreCase) })
        if ($m.Count -eq 1) { $id = $m[0] } else { $id = '' }
      }
      # correzioni-5: sempre testo (mai un oggetto nel JSON)
      [void]$items.Add([ordered]@{ name = [string]$name; id = [string]$id; ver = [string]$ver; avail = [string]$av; src = [string]$src })
    }
  }
}
# P22: senza tabella e con un codice di errore winget non ha risposto: non dire "tutto aggiornato".
if ($hi -lt 0 -and $wgCode -and $wgCode -ne 0 -and $wgCode -ne -1978335212 -and $wgCode -ne -1978335189) {
  $hex = '0x' + ([int64]$wgCode -band 4294967295).ToString('X8')
  $err = 'winget non ha risposto (codice ' + $hex + '). Riprova tra qualche minuto.'
  # 0x8A15003A: bloccato dalle regole del PC (PC dell'ufficio)
  if ($wgCode -eq -1978335174) { $err = 'Gli aggiornamenti dei programmi su questo PC li gestisce l''ufficio.' }
  Say $err
  [Console]::Out.WriteLine('JSON ' + (ConvertTo-Json -InputObject ([ordered]@{ ok = $false; error = $err }) -Compress))
  return
}
Say ('Programmi da aggiornare: ' + $items.Count)
[Console]::Out.WriteLine('JSON ' + (ConvertTo-Json -InputObject ([ordered]@{ ok = $true; items = @($items) }) -Compress -Depth 4))
`

const updatesApplyScript = `
$wg = Get-Winget
if (-not $wg) { Say 'winget non c''è su questo PC.'; return }
$common = '--silent --accept-source-agreements --accept-package-agreements --disable-interactivity'
Say 'Aggiornando accetti le licenze dei programmi e i termini di winget e del Microsoft Store.'
# Codici di winget: 0 fatto; 0x8A150109 fatto ma serve un riavvio; 0x8A150061 / 0x8A15010D il
# programma è già alla versione nuova; 0x8A15002B winget non ha un aggiornamento che può installare
# (di solito il programma si aggiorna da solo o va aggiornato dal suo sito). Solo 0 e 0x8A150109
# vogliono dire "aggiornato davvero".
# 3.3.2, codici documentati di winget per "in uso": 0x8A150101 INSTALL_PACKAGE_IN_USE, 0x8A150103
# INSTALL_FILE_IN_USE, 0x8A150111 INSTALL_PACKAGE_IN_USE_BY_APPLICATION (solo con questi "chiudilo");
# 0x8A150102 INSTALL_INSTALL_IN_PROGRESS (c'è già un'altra installazione); 0x8A15010A
# INSTALL_REBOOT_REQUIRED_TO_INSTALL (serve prima un riavvio).
# Assemblaggio 3.3.2 (registro del PC di Sergio, 12/12): 0x8A150011 il file scaricato non è quello
# atteso (non si installa); 0x8A15008E installato in un altro modo; 0x8A150105 disco pieno; 0x8A150107
# serve internet; 0x8A150056 l'installatore non parte da amministratore; 0x8A15010E c'è già una
# versione più alta.
function Esito-Winget([int]$c) {
  switch ($c) {
    0 { return 'ok' }
    -1978334967 { return 'riavvio' }
    -1978335135 { return 'gia' }
    -1978334963 { return 'gia' }
    -1978335189 { return 'nonapplicabile' }
    -1978334975 { return 'inuso' }
    -1978334973 { return 'inuso' }
    -1978334959 { return 'inuso' }
    -1978334974 { return 'altra' }
    -1978334966 { return 'riavvioprima' }
    -1978334962 { return 'gia' }
    -1978335215 { return 'impronta' }
    -1978335090 { return 'tecnologia' }
    -1978334971 { return 'disco' }
    -1978334969 { return 'rete' }
    -1978335146 { return 'admin' }
    default { return 'no' }
  }
}
# Le ultime righe vere dell'uscita di winget (senza le barre di avanzamento e la rotellina), per il registro.
function Righe-Winget([string]$t) {
  $r = @()
  foreach ($l in @($t -split "\r?\n")) {
    $l = ([string]$l -replace '^.*\r', '').Trim()
    if ($l.Length -lt 3 -or $l -notmatch '[A-Za-z]') { continue }
    if ($l -match '^[\-\\|/\s]+$' -or $l -match '[\u2588\u2592]') { continue }
    if ($l.Length -gt 200) { $l = $l.Substring(0, 200) }
    $r += $l
  }
  return @($r | Select-Object -Last 6)
}
# MB-Scaricati (3.3.4): senza una finestra winget non scrive a che punto è lo scaricamento, ma di solito scarica con
# Ottimizzazione recapito di Windows, che lo sa. Si chiede ogni 5 secondi in un filo a parte: se Windows non risponde
# l'aggiornamento non aspetta e non si chiede più. Vale solo lo scaricamento con lo stesso indirizzo.
$script:DoPs = $null; $script:DoGiro = $null; $script:DoDa = [DateTime]::MinValue; $script:DoBasta = $false
function MB-Scaricati([string]$url) {
  if ($script:DoBasta) { return '' }
  try {
    if (-not $script:DoPs) {
      if (((Get-Date) - $script:DoDa).TotalSeconds -lt 5) { return '' }
      $script:DoDa = Get-Date
      $script:DoPs = [PowerShell]::Create()
      [void]$script:DoPs.AddScript('Get-DeliveryOptimizationStatus -ErrorAction Stop | ForEach-Object { [string]$_.SourceURL + [char]9 + [long]$_.TotalBytesDownloaded + [char]9 + [long]$_.FileSize }')
      $script:DoGiro = $script:DoPs.BeginInvoke()
      return ''
    }
    if (-not $script:DoGiro.IsCompleted) { if (((Get-Date) - $script:DoDa).TotalSeconds -gt 60) { $script:DoBasta = $true }; return '' }
    $r = @($script:DoPs.EndInvoke($script:DoGiro)); $script:DoPs.Dispose(); $script:DoPs = $null
    foreach ($x in $r) {
      $c = ([string]$x) -split [char]9
      if ($c.Count -ne 3 -or $c[0] -ne $url) { continue }
      $f = [long]$c[1]; $tt = [long]$c[2]
      if ($tt -lt 1MB -or $f -lt 0 -or $f -gt $tt) { continue }
      return ([string][long][math]::Floor($f / 1MB) + ' MB / ' + [long][math]::Ceiling($tt / 1MB) + ' MB')
    }
  } catch { $script:DoBasta = $true }
  return ''
}
# 3.3.4: come Run-Hidden (stessi limiti di tempo, stessa uscita in $script:RunHiddenOut), ma l'uscita di
# winget si legge mentre lavora: le righe utili passano a Tasso con "WINGET ..." per dire a che punto è
# il programma in corso (scaricamento con i MB, installazione). Le barre di avanzamento arrivano a
# decine al secondo: se ne passa solo l'ultima, al massimo due al secondo; le frasi passano tutte.
function Run-WingetVivo([string]$file, [string]$argline) {
  $p = $null
  try {
    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = $file
    $psi.Arguments = $argline
    $psi.UseShellExecute = $false
    $psi.CreateNoWindow = $true
    $psi.WindowStyle = [System.Diagnostics.ProcessWindowStyle]::Hidden
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    $script:RunHiddenOut = ''
    $script:TassoLento = $false
    $p = [System.Diagnostics.Process]::Start($psi)
    $e = $p.StandardError.ReadToEndAsync()
    $buf = New-Object char[] 4096
    $sb = New-Object System.Text.StringBuilder
    $resto = ''; $ultimo = ''; $ultimoT = [DateTime]::MinValue; $uscito = $null
    $fine = (Get-Date).AddSeconds((Get-Limit 0))
    $t = $p.StandardOutput.ReadAsync($buf, 0, $buf.Length)
    $url = ''
    while ($true) {
      $letto = $t.Wait(300)
      if ($letto) {
        $n = [int]$t.Result
        if ($n -le 0) { break }
        $s = New-Object string ($buf, 0, $n)
        # per il registro servono solo le ultime righe: la coda, non tutte le barre di un'ora di scaricamento
        if ($sb.Length -gt 400000) { [void]$sb.Remove(0, 200000) }
        [void]$sb.Append($s)
        $pezzi = @(($resto + $s) -split '[\r\n]')
        $resto = [string]$pezzi[$pezzi.Count - 1]
        if ($resto.Length -gt 4000) { $resto = '' }
        for ($i = 0; $i -lt $pezzi.Count - 1; $i++) {
          $l = ([string]$pezzi[$i]).Trim()
          if ($l.Length -lt 2) { continue }
          if ($l.Length -gt 300) { $l = $l.Substring(0, 300) }
          if ($l -match '\d\s?%\s*$' -or $l -match '\d\s?[KMG]?B\s?/') { $ultimo = $l }
          elseif ($l -match '\p{L}{2}') { if ($ultimo) { Say ('WINGET ' + $ultimo); $ultimo = '' }; Say ('WINGET ' + $l); if ($l -match '(https?://\S+)') { $url = $Matches[1] } else { $url = '' } }
        }
        $t = $p.StandardOutput.ReadAsync($buf, 0, $buf.Length)
      }
      if ($ultimo -and ((Get-Date) - $ultimoT).TotalMilliseconds -ge 500) { Say ('WINGET ' + $ultimo); $ultimo = ''; $ultimoT = Get-Date }
      # il limite di tempo si guarda a ogni giro, anche mentre winget scrive (la rotellina dell'installazione
      # arriva di continuo: senza questo un installatore fermo non veniva mai chiuso da qui)
      if ((Get-Date) -gt $fine -and -not $p.HasExited) { Stop-Tree $p.Id; $script:TassoLento = $true; $script:RunHiddenOut = $sb.ToString(); return -2 }
      # winget ha finito ma qualcuno (un installatore figlio) tiene aperta la sua uscita, o ci scrive ancora: 3 secondi, non per sempre
      if ($p.HasExited) { if (-not $uscito) { $uscito = Get-Date } elseif (((Get-Date) - $uscito).TotalSeconds -ge 3) { break } }
      elseif ($url) { $mb = MB-Scaricati $url; if ($mb) { Say ('WINGET ' + $mb) } }
    }
    $resta = [int](($fine - (Get-Date)).TotalMilliseconds); if ($resta -lt 1000) { $resta = 1000 }
    if (-not $p.WaitForExit($resta)) { Stop-Tree $p.Id; $script:TassoLento = $true; $script:RunHiddenOut = $sb.ToString(); return -2 }
    $script:RunHiddenOut = $sb.ToString()
    try { if ($e.Wait(1000)) { $script:RunHiddenOut += [Environment]::NewLine + [string]$e.Result } } catch {}
    return $p.ExitCode
  } catch {
    # la lettura dal vivo non è riuscita ma winget può essere ancora al lavoro: lo aspetto come fa Run-Hidden
    # (svuotando la sua uscita, se no si ferma) invece di dire subito "errore" mentre sta installando
    try {
      if ($p) {
        $basta = (Get-Date).AddSeconds((Get-Limit 0))
        while (-not $p.HasExited -and (Get-Date) -lt $basta) {
          try { if ($t.Wait(300)) { if ([int]$t.Result -le 0) { break }; $t = $p.StandardOutput.ReadAsync($buf, 0, $buf.Length) } } catch { Start-Sleep -Milliseconds 300; try { $t = $p.StandardOutput.ReadAsync($buf, 0, $buf.Length) } catch {} }
        }
        $resta = [int](($basta - (Get-Date)).TotalMilliseconds); if ($resta -lt 1000) { $resta = 1000 }
        if (-not $p.WaitForExit($resta)) { Stop-Tree $p.Id; $script:TassoLento = $true; return -2 }
        return $p.ExitCode
      }
    } catch {}
    return -1
  }
}
# Il codice di uscita dell'installatore che winget scrive ("Installer failed with exit code: 1603"),
# in qualsiasi lingua: l'ultimo numero su una riga che parla di codice.
function Codice-Installatore([string[]]$righe) {
  foreach ($l in @($righe)) { if ($l -match '(?i)(exit code|codice|code|c\u00f3digo)\D{0,30}?(-?\d{1,10})\s*\.?\s*$') { return $Matches[2] } }
  return ''
}
$ok = 0; $ko = 0; $na = 0; $er = 0; $gia = 0
$tot = @(@($A.ids) | Where-Object { [string]$_ -match '^[A-Za-z0-9][A-Za-z0-9._+\-]{1,127}$' }).Count + @(@($A.names) | Where-Object { $_ -and [string]$_ -notmatch '["\r\n]' -and -not ([string]$_).Contains([string][char]0x2026) }).Count
$num = 0
$nomiNa = @(); $nomiKo = @(); $nomiEr = @()
# 3.3.4 (visto sul PC di Sergio con ChatGPT): winget può dire "fatto" (codice 0) e lasciare la versione di prima, se
# un pezzo del programma è in uso (0x80073D02). Prima di dire "Aggiornato" si guarda la versione installata: solo se
# winget la scrive uguale a prima due volte, a 5 secondi, il programma non è aggiornato. Nel dubbio vale winget.
function Ancora-Vecchia([string]$sel, [string]$ver) {
  if ($ver -notmatch '^\d[\w.\-+]*$') { return $false }
  # vale solo qui dentro: per ogni domanda Run-Hidden aspetta al massimo circa un minuto
  if ($TassoSecondi) { $TassoSecondi = [math]::Min([double]$TassoSecondi, ([DateTime]::UtcNow - $TassoInizio).TotalSeconds + 85) }
  for ($i = 0; $i -lt 2; $i++) {
    if ($i) { Start-Sleep -Seconds 5 }
    $c = Run-Hidden $wg ('list ' + $sel + ' --exact --accept-source-agreements --disable-interactivity')
    # due righe = due versioni installate una accanto all'altra (Blender, .NET): quella vecchia resta anche se la nuova c'è
    $righeL = @(([string]$script:RunHiddenOut -replace '(?s)^.*?-{10,}', '') -split '[\r\n]+' | Where-Object { $_ -match '\S\s+\S' })
    # contano solo le righe del programma, non una frase in fondo; se winget ha accorciato il nome restano tutte
    $chi = ($sel -replace '^--\w+\s+', '').Trim('"')
    $sue = @($righeL | Where-Object { $_.IndexOf($chi, [StringComparison]::OrdinalIgnoreCase) -ge 0 })
    if ($sue.Count) { $righeL = $sue }
    if ($righeL.Count -gt 1) { return $false }
    if ($c -ne 0 -or [string]$script:RunHiddenOut -notmatch ('(?<!\S)' + [regex]::Escape($ver) + '(?!\S)')) { return $false }
  }
  return $true
}
# Un programma alla volta: $sel è l'argomento per winget (--id o --name, sempre --exact), $nome quello da mostrare.
function Aggiorna-Uno([string]$sel, [string]$nome, [string]$ver) {
  $script:num++
  # il tempo è finito: meglio non iniziare che fermare un'installazione a metà
  if ((Time-Left) -lt 600) { $script:ko++; $script:nomiKo += $nome; Say ('Non aggiornato: ' + $nome + ' (non c''era più tempo: riprova)'); return }
  Say ('PASSO ' + ($script:num - 1) + '/' + $tot)
  Say ('Aggiorno ' + $nome + '...')
  $t0 = Get-Date
  $code = Run-WingetVivo $wg ('upgrade ' + $sel + ' --exact ' + $common)
  $righe = @(Righe-Winget $script:RunHiddenOut)
  $inst = Codice-Installatore $righe
  $esito = Esito-Winget $code
  if ($esito -eq 'no' -and $inst -eq '1618') { $esito = 'altra' }
  if ($code -eq -2 -and $script:TassoLento) { $esito = 'lento' }
  if ($esito -eq 'ok' -and (Ancora-Vecchia $sel $ver)) { $esito = 'nonattivo' }
  $hex = [string]$code
  if ($code -lt -2 -or $code -gt 255) { $hex = '0x' + ([int64]$code -band 4294967295).ToString('X8') }
  # Una riga per il registro logs\aggiornamenti.txt (la scrive Tasso): programma, esito, codici, ultime righe.
  $reg = [ordered]@{ nome = $nome; sel = $sel; esito = $esito; codice = $hex; installatore = $inst; secondi = [int]((Get-Date) - $t0).TotalSeconds; righe = @($righe) }
  Say ('REGISTRO ' + (ConvertTo-Json -InputObject $reg -Compress -Depth 3))
  switch ($esito) {
    'ok' { $script:ok++; Say ('Aggiornato: ' + $nome) }
    'riavvio' { $script:ok++; Say ('Aggiornato: ' + $nome + ' (per finire serve un riavvio)'); [Console]::Out.WriteLine('REBOOT') }
    'gia' { $script:gia++; Say ('Già alla versione nuova: ' + $nome) }
    'nonapplicabile' { $script:na++; $script:nomiNa += $nome; Say ('Non aggiornato: ' + $nome + ' (winget non ha un aggiornamento che può installare: aggiornalo dal programma stesso o dal suo sito)') }
    'inuso' { $script:ko++; $script:nomiKo += $nome; Say ('Non aggiornato: ' + $nome + ' (se è aperto, chiudilo e riprova)') }
    'nonattivo' { $script:ko++; $script:nomiKo += $nome; Say ('Non aggiornato: ' + $nome + ' (scaricato ma non ancora attivo, forse perché una sua parte è in uso: di solito basta riavviare il PC)') }
    'altra' { $script:ko++; $script:nomiKo += $nome; Say ('Non aggiornato: ' + $nome + ' (c''è già un''altra installazione in corso: riprova tra qualche minuto)') }
    'riavvioprima' { $script:ko++; $script:nomiKo += $nome; Say ('Non aggiornato: ' + $nome + ' (prima serve un riavvio del PC: riavvia e riprova)') }
    'impronta' { $script:ko++; $script:nomiKo += $nome; Say ('Non aggiornato: ' + $nome + ' (il file scaricato non corrisponde a quello atteso: per sicurezza non è stato installato)') }
    'tecnologia' { $script:na++; $script:nomiNa += $nome; Say ('Non aggiornato: ' + $nome + ' (è installato in un modo che winget non può aggiornare: aggiornalo dal programma stesso o dal suo sito)') }
    'disco' { $script:ko++; $script:nomiKo += $nome; Say ('Non aggiornato: ' + $nome + ' (non c''è abbastanza spazio sul disco)') }
    'rete' { $script:ko++; $script:nomiKo += $nome; Say ('Non aggiornato: ' + $nome + ' (serve internet: controlla la connessione e riprova)') }
    'admin' { $script:na++; $script:nomiNa += $nome; Say ('Non aggiornato: ' + $nome + ' (il suo installatore non si può usare da amministratore: aggiornalo dal programma stesso o dal suo sito)') }
    'lento' { $script:ko++; $script:nomiKo += $nome; Say ('Non aggiornato: ' + $nome + ' (ci metteva troppo e l''ho fermato: riprova più tardi)') }
    default {
      $script:er++; $script:nomiEr += $nome
      $c = $hex; if ($inst) { $c = $inst }
      Say ('Non aggiornato: ' + $nome + ' (l''installatore ha dato errore, codice ' + $c + '). Puoi aggiornarlo dal suo sito.')
    }
  }
}
foreach ($id in @($A.ids)) {
  $id = [string]$id
  if ($id -notmatch '^[A-Za-z0-9][A-Za-z0-9._+\-]{1,127}$') { continue }
  # il nome dell'elenco (se c'è) nei messaggi, l'id solo per winget
  $nome = $id
  if ($A.labels) { $l = $A.labels.PSObject.Properties[$id]; if ($l -and [string]$l.Value -and [string]$l.Value -notmatch '[\r\n]') { $nome = [string]$l.Value } }
  $ver = ''
  if ($A.versions) { $v = $A.versions.PSObject.Properties[$id]; if ($v) { $ver = [string]$v.Value } }
  Aggiorna-Uno ('--id "' + $id + '"') $nome $ver
}
# Programmi che winget mostra senza id: per nome esatto (se il nome vale per più programmi winget non fa niente).
foreach ($n in @($A.names)) {
  $n = [string]$n
  if (-not $n -or $n -match '["\r\n]' -or $n.Contains([string][char]0x2026)) { continue }
  Aggiorna-Uno ('--name "' + $n + '"') $n
}
# Riga finale con il numero a parte (niente singolare e plurale) e i nomi di tutti quelli non aggiornati.
$fine = 'Programmi aggiornati: ' + $ok + '.'
# C2A-7: quelli che erano già alla versione nuova non sono "aggiornati" da Tasso
if ($gia) { $fine += ' Già aggiornati: ' + $gia + '.' }
if ($na) { $fine += ' Da aggiornare dal programma stesso: ' + $na + ' (' + ($nomiNa -join ', ') + ').' }
if ($ko) { $fine += ' Da riprovare: ' + $ko + ' (' + ($nomiKo -join ', ') + ').' }
if ($er) { $fine += ' Da aggiornare dal loro sito: ' + $er + ' (' + ($nomiEr -join ', ') + ').' }
Say ('PASSO ' + $tot + '/' + $tot)
Say $fine
`
