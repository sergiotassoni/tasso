// Tasso Dock: la musica che suona, da Windows (i "controlli multimediali" che Windows mostra
// anche vicino al volume): Spotify, YouTube nel browser, Apple Music, VLC e gli altri lettori
// che li usano. Titolo, artista, copertina, play/pausa e a che punto è il brano.
// Un PowerShell piccolo resta acceso finché l'isola è sullo schermo e scrive una riga solo quando
// qualcosa cambia. Se Windows non lo permette resta il vecchio modo (il titolo della finestra).

package main

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"tasso/dock"
)

const scriptMusica = `
Add-Type -AssemblyName System.Runtime.WindowsRuntime
$null = [Windows.Foundation.IAsyncOperation` + "`" + `1, Windows.Foundation, ContentType = WindowsRuntime]
$null = [Windows.Media.Control.GlobalSystemMediaTransportControlsSessionManager, Windows.Media.Control, ContentType = WindowsRuntime]
$null = [Windows.Media.Control.GlobalSystemMediaTransportControlsSessionMediaProperties, Windows.Media.Control, ContentType = WindowsRuntime]
$null = [Windows.Storage.Streams.IRandomAccessStreamWithContentType, Windows.Storage.Streams, ContentType = WindowsRuntime]
$null = [Windows.Storage.Streams.DataReader, Windows.Storage.Streams, ContentType = WindowsRuntime]
$asTask = ([System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object {
  $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 -and $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation` + "`" + `1' })[0]
function Await($op, [Type]$t) { $task = $asTask.MakeGenericMethod($t).Invoke($null, @($op)); if (-not $task.Wait(4000)) { return $null }; $task.Result }
$mgr = Await ([Windows.Media.Control.GlobalSystemMediaTransportControlsSessionManager]::RequestAsync()) ([Windows.Media.Control.GlobalSystemMediaTransportControlsSessionManager])
if (-not $mgr) { [Console]::Out.WriteLine('INFO {"ok":false}'); exit 1 }
$ultima = ''; $chiaveImg = ''; $img = ''; $giri = 0
while ($true) {
  $o = [ordered]@{ ok = $true; titolo = ''; artista = ''; app = ''; stato = ''; img = ''; pos = 0; dur = 0 }
  try {
    $s = $mgr.GetCurrentSession()
    if ($s) {
      $p = Await ($s.TryGetMediaPropertiesAsync()) ([Windows.Media.Control.GlobalSystemMediaTransportControlsSessionMediaProperties])
      if ($p) { $o.titolo = [string]$p.Title; $o.artista = [string]$p.Artist; if (-not $o.artista) { $o.artista = [string]$p.AlbumArtist } }
      $o.app = [string]$s.SourceAppUserModelId
      $o.stato = [string]$s.GetPlaybackInfo().PlaybackStatus
      try { $tl = $s.GetTimelineProperties(); $o.pos = [math]::Round($tl.Position.TotalSeconds); $o.dur = [math]::Round($tl.EndTime.TotalSeconds) } catch { }
      $k = $o.app + '|' + $o.titolo + '|' + $o.artista
      if ($k -ne $chiaveImg) {
        $chiaveImg = $k; $img = ''
        try {
          if ($p -and $p.Thumbnail) {
            $st = Await ($p.Thumbnail.OpenReadAsync()) ([Windows.Storage.Streams.IRandomAccessStreamWithContentType])
            if ($st -and $st.Size -gt 0 -and $st.Size -lt 600000) {
              $r = [Windows.Storage.Streams.DataReader]::new($st)
              $null = Await ($r.LoadAsync([uint32]$st.Size)) ([uint32])
              $b = New-Object byte[] ([int]$st.Size); $r.ReadBytes($b)
              $tipo = [string]$st.ContentType; if (-not $tipo) { $tipo = 'image/png' }
              $img = 'data:' + $tipo + ';base64,' + [Convert]::ToBase64String($b)
              $r.Dispose(); $st.Dispose()
            }
          }
        } catch { $img = '' }
      }
      $o.img = $img
    }
  } catch { }
  $giri++
  $j = ConvertTo-Json -Compress $o
  $senzaPos = $o.app + '|' + $o.titolo + '|' + $o.artista + '|' + $o.stato + '|' + $o.img.Length
  if ($senzaPos -ne $ultima -or $giri -ge 5) { $ultima = $senzaPos; $giri = 0; [Console]::Out.WriteLine('INFO ' + $j); [Console]::Out.Flush() }
  # Tasso chiuso (anche di colpo): mi chiudo anch'io
  if (($giri % 5) -eq 0 -and -not (Get-Process -Id $TassoPid -ErrorAction SilentlyContinue)) { exit 0 }
  Start-Sleep -Milliseconds 900
}
`

// dkSmtc: l'ultima cosa che Windows ha detto sulla musica.
type dkSmtc struct {
	Ok      bool    `json:"ok"`
	Titolo  string  `json:"titolo"`
	Artista string  `json:"artista"`
	App     string  `json:"app"`
	Stato   string  `json:"stato"` // Playing, Paused, Stopped...
	Img     string  `json:"img"`
	Pos     float64 `json:"pos"`
	Dur     float64 `json:"dur"`
}

var (
	dkSmMu    sync.Mutex
	dkSm      dkSmtc
	dkSmAt    time.Time // quando è arrivata l'ultima riga
	dkSmStop  context.CancelFunc
	dkSmGen   int    // cambia a ogni fermata: un filo vecchio che finisce tardi non tocca quello nuovo
	dkSmNo    int    // quante volte non è partito: dopo 3 resta il modo vecchio
	dkSmCop   string // l'id della copertina già mandata alla pagina
	dkSmBrano string // per allargare l'isola quando cambia brano
)

// dockMusicaAvvia: accende il lettore di Windows (se non c'è già). Lo chiama dockVai quando
// l'isola è sullo schermo.
func dockMusicaAvvia() {
	dkSmMu.Lock()
	if dkSmStop != nil || dkSmNo >= 3 {
		dkSmMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	dkSmStop = cancel
	gen := dkSmGen
	dkSmMu.Unlock()
	go func() {
		defer guard("dock:musica")
		for ctx.Err() == nil {
			inizio := time.Now()
			runPSInfoJob(ctx, scriptMusica, 3*time.Hour, nil, nil, dockMusicaRiga, false, true)
			if ctx.Err() != nil {
				break
			}
			dkSmMu.Lock()
			if time.Since(inizio) < 20*time.Second {
				dkSmNo++
			} else {
				dkSmNo = 0 // ha funzionato almeno 20 s: gli intoppi di prima non contano più
			}
			no := dkSmNo
			dkSmMu.Unlock()
			if no >= 3 {
				break
			}
			select {
			case <-ctx.Done():
			case <-time.After(10 * time.Second):
			}
		}
		dkSmMu.Lock()
		if dkSmGen == gen { // fermato da me o finito da solo: se no c'è già un filo nuovo
			dkSmStop = nil
			dkSm, dkSmAt = dkSmtc{}, time.Time{}
		}
		dkSmMu.Unlock()
	}()
}

// dockMusicaFerma: l'isola non c'è più, il lettore si spegne.
func dockMusicaFerma() {
	dkSmMu.Lock()
	if dkSmStop != nil {
		dkSmStop()
		dkSmStop = nil // dockMusicaAvvia può ripartire subito, senza aspettare il filo vecchio
		dkSm, dkSmAt = dkSmtc{}, time.Time{}
	}
	dkSmGen++
	dkSmMu.Unlock()
}

func dockMusicaRiga(riga string) {
	var m dkSmtc
	if json.Unmarshal([]byte(strings.TrimSpace(riga)), &m) != nil || !m.Ok {
		return
	}
	dkSmMu.Lock()
	dkSm, dkSmAt = m, time.Now()
	brano := ""
	if m.Stato == "Playing" && m.Titolo != "" {
		brano = m.App + "|" + m.Titolo + "|" + m.Artista
	}
	nuovo := brano != "" && brano != dkSmBrano && dkSmBrano != ""
	if brano != "" {
		dkSmBrano = brano
	}
	dkSmMu.Unlock()
	if nuovo {
		go dockMostraAvvisoMusica()
	}
}

// dockMusicaSmtc: la musica secondo Windows, se il lettore è acceso e ha parlato da poco.
// La copertina va alla pagina solo quando cambia (window.dock.copertina), qui c'è solo il suo id.
func dockMusicaSmtc() (map[string]interface{}, bool) {
	dkSmMu.Lock()
	m, at := dkSm, dkSmAt
	dkSmMu.Unlock()
	if at.IsZero() || time.Since(at) > 15*time.Second {
		return nil, false
	}
	if m.Titolo == "" || (m.Stato != "Playing" && m.Stato != "Paused") {
		return map[string]interface{}{"titolo": "", "artista": "", "da": ""}, true
	}
	cop := ""
	if m.Img != "" {
		h := sha1.Sum([]byte(m.Img))
		cop = hex.EncodeToString(h[:6])
		dkSmMu.Lock()
		manda := cop != dkSmCop
		dkSmCop = cop
		dkSmMu.Unlock()
		if manda {
			dockManda("copertina", map[string]string{"id": cop, "img": m.Img})
		}
	}
	da := dockNomeLettore(m.App, m.Titolo)
	return map[string]interface{}{
		"titolo": m.Titolo, "artista": m.Artista, "da": da, "loghi": dockChiaviLogo(dock.Riconosci(da, m.App, "").ID, m.App),
		"suona": m.Stato == "Playing", "cop": cop, "pos": m.Pos, "dur": m.Dur,
	}, true
}

// dockNomeLettore: il nome da mostrare per il programma che suona.
func dockNomeLettore(app, titolo string) string {
	a := strings.ToLower(app)
	switch {
	case strings.Contains(a, "spotify"):
		return "Spotify"
	case strings.Contains(a, "applemusic") || strings.Contains(a, "itunes"):
		return "Apple Music"
	case strings.Contains(a, "zune") || strings.Contains(a, "media player"):
		return "Lettore multimediale"
	case strings.Contains(a, "vlc"):
		return "VLC"
	case strings.Contains(a, "deezer"):
		return "Deezer"
	case strings.Contains(a, "tidal"):
		return "TIDAL"
	case strings.Contains(a, "amazon"):
		return "Amazon Music"
	case strings.Contains(a, "chrome"), strings.Contains(a, "msedge"), strings.Contains(a, "firefox"),
		strings.Contains(a, "opera"), strings.Contains(a, "brave"):
		return "Browser"
	}
	if i := strings.LastIndexAny(app, `\/!`); i >= 0 {
		app = app[i+1:]
	}
	return strings.TrimSuffix(strings.TrimSuffix(app, ".exe"), ".EXE")
}
