package main

// Tasso Dock: gli avvisi delle app (WhatsApp, Telegram, Discord, Twitch, Steam…) letti da Windows.
//
// Il modo permesso è l'API di Windows UserNotificationListener: Windows chiede una volta il
// permesso ("Consenti a … di accedere alle notifiche"), poi Tasso legge titolo e testo degli avvisi
// che le app mostrano già nell'angolo dello schermo. Nessun accesso a WhatsApp o Discord, nessun
// token, nessuna lettura dei loro programmi. La lettura la fa un piccolo PowerShell che resta aperto
// solo mentre il Dock è acceso (un controllo ogni 2 secondi, consuma pochissimo); si chiude con
// Tasso (Job Object). Gli avvisi restano solo in memoria: niente file.
//
// Ogni avviso prende il colore della sua app (dock.Riconosci): il pallino e il puntino si colorano
// così, senza aprire niente.

import (
	"bufio"
	"encoding/json"
	"errors"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows"

	"tasso/dock"
)

type dkAvviso struct {
	ID       string   `json:"id"`
	App      string   `json:"app"`     // id dell'app (dock.Apps) o "altro"
	NomeApp  string   `json:"nomeApp"` // come la chiama Windows
	Colori   []string `json:"colori"`  // colori dell'app ([] = quello del tema)
	Anello   []string `json:"anello,omitempty"`
	Titolo   string   `json:"titolo"`           // di solito chi scrive
	Testo    string   `json:"testo"`            // il messaggio
	Ora      int64    `json:"ora"`              // ora unix
	Chiamata bool     `json:"chiamata"`         // sembra una chiamata in arrivo
	Gruppo   bool     `json:"gruppo,omitempty"` // da un gruppo o da un server: non accende l'isola chiusa
	Letto    bool     `json:"letto"`
	Loghi    []string `json:"loghi,omitempty"` // chiavi dell'icona vera dell'app (dock_loghi.go)
	aumid    string
}

var (
	dkAvMu     sync.Mutex
	dkAvLista  []*dkAvviso
	dkAvStato  = "spento" // spento, avvio, ok, negato, errore
	dkAvFerma  func()
	dkAvAvvio  bool
	dkAvErrore string
	dkAvFermo  bool // fermata chiesta: gli avvisi che arrivano ancora non si tengono
	// riavvio chiesto mentre la lettura vecchia si stava ancora chiudendo: riparte appena ha finito
	dkAvRiavvia bool
	dkAvRiprova time.Time // ultima volta che si è riprovato dopo "negato" o "errore"
)

const dkAvMax = 40 // avvisi tenuti in memoria (i più vecchi si tolgono)

// dockAvvisiStato: per le Impostazioni e per il Dock ("ok", "negato" = permesso non dato…).
func dockAvvisiStato() map[string]interface{} {
	dkAvMu.Lock()
	defer dkAvMu.Unlock()
	return map[string]interface{}{"stato": dkAvStato, "errore": dkAvErrore}
}

// dockAvvisiElenco: gli avvisi per la pagina, dal più nuovo, senza quelli delle app spente.
func dockAvvisiElenco() map[string]interface{} {
	im := dockImp()
	if !im.AvvisiSi {
		// spente (di base, o da te): niente messaggi e niente "non riesco a leggerle" (non è un errore)
		return map[string]interface{}{"stato": "tolte", "lista": []dkAvviso{}}
	}
	spente := map[string]bool{}
	for _, a := range im.AppSpente {
		spente[a] = true
	}
	dkAvMu.Lock()
	defer dkAvMu.Unlock()
	out := make([]dkAvviso, 0, len(dkAvLista))
	for i := len(dkAvLista) - 1; i >= 0; i-- {
		if !spente[dkAvLista[i].App] {
			out = append(out, *dkAvLista[i])
		}
	}
	return map[string]interface{}{"stato": dkAvStato, "lista": out}
}

// dockAvvisiAvvia fa partire la lettura degli avvisi (se non gira già).
func dockAvvisiAvvia() {
	dkAvMu.Lock()
	if dockChiusura.Load() {
		dkAvMu.Unlock()
		return
	}
	if dkAvAvvio {
		// gira già; se si sta chiudendo (spento e riacceso in fretta) riparte appena ha finito
		if dkAvFermo {
			dkAvRiavvia = true
		}
		dkAvMu.Unlock()
		return
	}
	dkAvAvvio, dkAvStato, dkAvErrore, dkAvFermo = true, "avvio", "", false
	ferma := make(chan struct{})
	var una sync.Once
	dkAvFerma = func() { una.Do(func() { close(ferma) }) }
	dkAvMu.Unlock()
	go func() {
		defer guard("dock:avvisi")
		defer func() {
			dkAvMu.Lock()
			dkAvAvvio, dkAvFerma = false, nil
			if (dkAvStato == "avvio" || dkAvStato == "ok") && !dkAvFermo {
				// non l'ha fermata nessuno: la lettura è caduta 3 volte. Lo dico (e "Riprova" all'apertura
				// dell'isola ci prova di nuovo), non "spento" come se l'avessi spenta tu.
				dkAvStato, dkAvErrore = "errore", "la lettura degli avvisi si è chiusa"
			} else if dkAvStato == "avvio" || dkAvStato == "ok" {
				dkAvStato = "spento"
			}
			riparti := dkAvRiavvia
			dkAvRiavvia = false
			dkAvMu.Unlock()
			if riparti {
				if im := dockImp(); im.AvvisiSi && !im.Nascosta {
					dockAvvisiAvvia()
				}
			}
		}()
		for tentativi := 0; tentativi < 3; tentativi++ {
			inizio := time.Now()
			fine := dockAvvisiGiro(ferma)
			if fine {
				return
			}
			if time.Since(inizio) > 10*time.Minute {
				tentativi = -1 // è andato a lungo: una caduta ogni tanto non spegne gli avvisi per sempre
			}
			select {
			case <-ferma:
				return
			case <-time.After(30 * time.Second):
			}
		}
	}()
}

// dockAvvisiRiprova: se la lettura si è fermata per il permesso di Windows o per un errore, ci
// riprova (al massimo ogni 15 s). Si chiama quando l'isola si apre: chi ha appena dato il permesso
// nelle Impostazioni di Windows vede le notifiche senza dover spegnere e riaccendere niente.
func dockAvvisiRiprova() {
	defer guard("dock:avvisi-riprova")
	im := dockImp()
	if !im.AvvisiSi || im.Nascosta {
		return
	}
	dkAvMu.Lock()
	ok := !dkAvAvvio && (dkAvStato == "negato" || dkAvStato == "errore") && time.Since(dkAvRiprova) > 15*time.Second
	if ok {
		dkAvRiprova = time.Now()
	}
	dkAvMu.Unlock()
	if ok {
		dockAvvisiAvvia()
	}
}

// dockAvvisiFerma chiude la lettura degli avvisi e dimentica quelli letti: i testi dei messaggi
// non restano in memoria quando la lettura è spenta.
func dockAvvisiFerma() {
	dkAvMu.Lock()
	dkAvRiavvia = false
	f := dkAvFerma
	dkAvLista, dkAvStato, dkAvErrore, dkAvFermo = nil, "spento", "", true
	dkAvMu.Unlock()
	if f != nil {
		f()
	}
}

// dkErrScriptBloccati: il motivo (in Go) quando l'ufficio blocca gli script di PowerShell.
const dkErrScriptBloccati = "script bloccati dal criterio dell'ufficio"

// dkScriptBloccati: un criterio di gruppo dell'azienda (GPO) blocca gli script di PowerShell non
// firmati ("Esecuzione script" = solo firmati o spenta). Il criterio vince sempre su
// -ExecutionPolicy della riga di comando: gli script dell'isola (notifiche, agenda) non partirebbero.
// Stessa regola del motore (runner.go): il criterio del computer vale prima di quello dell'utente.
func dkScriptBloccati() bool {
	return scriptBloccatiDaUfficio()
}

// dockAvvisiGiro: un PowerShell che legge gli avvisi finché non lo fermo. fine = non riprovare
// (fermato, permesso negato o API che su questo Windows non c'è).
func dockAvvisiGiro(ferma chan struct{}) bool {
	if dkScriptBloccati() {
		// il PowerShell rifiuterebbe lo script ("exit status 1"): si dice il motivo vero
		dockAvvisiMetti("errore", dkErrScriptBloccati)
		return true
	}
	path, err := writeScript(psAvvisi)
	if err != nil {
		dockAvvisiMetti("errore", "non riesco a preparare la lettura degli avvisi")
		return true
	}
	defer togliScript(path)
	cmd := exec.Command(sysExe("powershell.exe"), "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "RemoteSigned", "-File", path)
	cmd.Dir = sistema32()
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := cmd.StdoutPipe()
	if err != nil {
		dockAvvisiMetti("errore", "PowerShell non parte")
		return true
	}
	if err := cmd.Start(); err != nil {
		if errors.Is(err, windows.ERROR_ACCESS_DISABLED_BY_POLICY) {
			dockAvvisiMetti("errore", dkErrScriptBloccati) // AppLocker vieta powershell.exe
			return true
		}
		dockAvvisiMetti("errore", "PowerShell non parte")
		return true
	}
	job := jobCheMuore(cmd.Process.Pid)
	defer job.close()
	finito := make(chan struct{})
	go func() {
		select {
		case <-ferma:
			job.kill()
			_ = cmd.Process.Kill()
		case <-finito:
		}
	}()
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	fine := false
	for sc.Scan() {
		riga := strings.TrimPrefix(strings.TrimSpace(sc.Text()), "\ufeff")
		switch {
		case riga == "LIMITATO":
			// AppLocker: lo script gira in modalità linguaggio limitato e non legge niente (psLimitato)
			dockAvvisiMetti("errore", dkErrScriptBloccati)
			fine = true
		case strings.HasPrefix(riga, "STATO "):
			switch strings.TrimSpace(strings.TrimPrefix(riga, "STATO ")) {
			case "Allowed":
				dockAvvisiMetti("ok", "")
			case "Denied":
				dockAvvisiMetti("negato", "")
				fine = true
			default:
				dockAvvisiMetti("negato", strings.TrimPrefix(riga, "STATO "))
				fine = true
			}
		case strings.HasPrefix(riga, "ERRORE lettura "):
			// Windows non dà più gli avvisi (servizio ripartito, risveglio): lo dico e riprovo
			dockAvvisiMetti("errore", strings.TrimPrefix(riga, "ERRORE "))
		case strings.HasPrefix(riga, "ERRORE "):
			dockAvvisiMetti("errore", strings.TrimPrefix(riga, "ERRORE "))
			fine = true
		case strings.HasPrefix(riga, "AVVISO "):
			dockAvvisoNuovo(strings.TrimPrefix(riga, "AVVISO "))
		case strings.HasPrefix(riga, "LOGO "):
			var l struct {
				App   string `json:"app"`
				Aumid string `json:"aumid"`
				Img   string `json:"img"`
			}
			if json.Unmarshal([]byte(strings.TrimPrefix(riga, "LOGO ")), &l) == nil {
				dockLogoDaWindows(l.Aumid, dock.Riconosci(l.App, l.Aumid, "").ID, l.Img)
			}
		case strings.HasPrefix(riga, "VIA "):
			dockAvvisoVia(strings.TrimSpace(strings.TrimPrefix(riga, "VIA ")))
		}
	}
	close(finito)
	_ = cmd.Wait()
	select {
	case <-ferma:
		return true
	default:
	}
	return fine
}

func dockAvvisiMetti(stato, errore string) {
	dkAvMu.Lock()
	dkAvStato, dkAvErrore = stato, errore
	dkAvMu.Unlock()
	if errore != "" {
		scriviAvvio("Tasso Dock, avvisi: " + stato + " " + errore)
	}
	emitRaw("onDock", dockInfo())
}

func dockAvvisoNuovo(js string) {
	var r struct {
		ID    json.Number `json:"id"`
		App   string      `json:"app"`
		Aumid string      `json:"aumid"`
		T     int64       `json:"t"`
		Testi []string    `json:"testi"`
	}
	d := json.NewDecoder(strings.NewReader(js))
	d.UseNumber()
	if err := d.Decode(&r); err != nil || r.ID.String() == "" {
		return
	}
	titolo, testo := "", ""
	if len(r.Testi) > 0 {
		titolo = r.Testi[0]
	}
	if len(r.Testi) > 1 {
		testo = strings.Join(r.Testi[1:], " · ")
	}
	// per i browser conta anche l'ultima riga: Chrome ed Edge ci scrivono il sito ("www.twitch.tv")
	sito := ""
	if len(r.Testi) > 2 {
		sito = r.Testi[len(r.Testi)-1]
	}
	app := dock.Riconosci(r.App, r.Aumid, strings.TrimSpace(titolo+" "+sito))
	nome := app.Nome
	if app.ID == "altro" {
		nome = r.App
	}
	// WhatsApp a volte non dice chi ha scritto ("You may have new messages"): quel titolo non è
	// una chat. Senza titolo l'isola mostra "WhatsApp" (e "Nuovo messaggio" con il testo dei messaggi spento).
	if app.ID == "whatsapp" && titoloSenzaMittente(titolo) {
		titolo, testo = "", titolo // la frase resta come testo: con il testo spento si legge "Nuovo messaggio"
	}
	// frasi intere ("Chiamata in arrivo", "Incoming call"), mai le chiamate perse: "Call of Duty"
	// o "join the call" non fanno comparire "Chiamata in arrivo…" sopra il gioco
	chiamata := app.Chiamate && dock.EChiamata(titolo, testo)
	a := &dkAvviso{
		ID: r.ID.String(), App: app.ID, NomeApp: nome, Colori: app.Colori, Anello: app.Anello,
		Titolo: taglia(titolo, 80), Testo: taglia(testo, 240), Ora: r.T, Chiamata: chiamata, aumid: r.Aumid,
		Gruppo: !chiamata && dock.EGruppo(app.ID, titolo, testo),
		Loghi:  dockChiaviLogo(app.ID, r.Aumid),
	}
	if a.Ora == 0 {
		a.Ora = time.Now().Unix()
	}
	// al primo giro arrivano anche le notifiche ancora nel centro notifiche (fino a 30 min prima):
	// stanno nella lista, ma l'isola non si allarga per loro, e una chiamata vecchia non è "in arrivo"
	vecchio := time.Now().Unix()-a.Ora > 120
	if vecchio {
		a.Chiamata = false
	}
	dkAvMu.Lock()
	if dkAvFermo {
		dkAvMu.Unlock()
		return
	}
	for _, x := range dkAvLista {
		if x.ID == a.ID {
			dkAvMu.Unlock()
			return
		}
	}
	dkAvLista = append(dkAvLista, a)
	copia := *a // la pagina riceve una copia: "letto" si scrive sotto dkAvMu, non mentre la mando
	sort.SliceStable(dkAvLista, func(i, j int) bool { return dkAvLista[i].Ora < dkAvLista[j].Ora })
	if len(dkAvLista) > dkAvMax {
		dkAvLista = dkAvLista[len(dkAvLista)-dkAvMax:]
	}
	dkAvMu.Unlock()
	for _, sp := range dockImp().AppSpente {
		if sp == a.App {
			return // app di cui hai spento gli avvisi: niente puntino e niente isola allargata
		}
	}
	dockManda("avviso", copia) // il puntino dell'isola si colora subito
	if !vecchio && !a.Gruppo {
		go dockMostraAvviso(a.Chiamata)
	}
}

// dockAvvisoVia: l'avviso è stato tolto in Windows (letto sul telefono, chiuso nel centro notifiche).
func dockAvvisoVia(id string) {
	dockAvvisoTogli(id)
}

func dockAvvisoTogli(id string) {
	dkAvMu.Lock()
	for i, x := range dkAvLista {
		if x.ID == id {
			dkAvLista = append(dkAvLista[:i:i], dkAvLista[i+1:]...)
			break
		}
	}
	dkAvMu.Unlock()
}

// dockAvvisiLetti: "Letto" sul pannello degli avvisi (restano nella lista, il pallino torna bianco).
func dockAvvisiLetti() {
	dkAvMu.Lock()
	for _, x := range dkAvLista {
		x.Letto = true
	}
	dkAvMu.Unlock()
}

// dockAvvisoApri apre l'app dell'avviso (come utente normale, dal suo identificativo di Windows).
func dockAvvisoApri(id string) string {
	dkAvMu.Lock()
	var a *dkAvviso
	for _, x := range dkAvLista {
		if x.ID == id {
			a = x
			x.Letto = true
		}
	}
	dkAvMu.Unlock()
	if a == nil {
		return "Avviso non trovato."
	}
	if !aumidSicuro(a.aumid) {
		return "Non so come aprire questa app: aprila tu."
	}
	if !openPath(explorerExe(), `shell:AppsFolder\`+a.aumid) {
		return "Non riesco ad aprire l'app."
	}
	go dockChiudi()
	return "ok"
}

// aumidSicuro: un identificativo di app di Windows (lettere, numeri, punti, trattini, _ e un "!"),
// niente percorsi o comandi.
func aumidSicuro(s string) bool {
	if s == "" || len(s) > 200 {
		return false
	}
	for _, c := range s {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '.' || c == '-' || c == '_' || c == '!' || c == ' ':
		default:
			return false
		}
	}
	return !strings.Contains(s, "..")
}

func taglia(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// psAvvisi: lo script che legge gli avvisi. Righe: "STATO <permesso>", "AVVISO {json}",
// "VIA <id>" (avviso tolto), "ERRORE <motivo>".
const psAvvisi = `
$ErrorActionPreference = 'Stop'
try {
  Add-Type -AssemblyName System.Runtime.WindowsRuntime
  $null = [Windows.UI.Notifications.Management.UserNotificationListener, Windows.UI.Notifications, ContentType = WindowsRuntime]
  $null = [Windows.UI.Notifications.UserNotification, Windows.UI.Notifications, ContentType = WindowsRuntime]
  $null = [Windows.UI.Notifications.KnownNotificationBindings, Windows.UI.Notifications, ContentType = WindowsRuntime]
  $null = [Windows.Storage.Streams.IRandomAccessStreamWithContentType, Windows.Storage.Streams, ContentType = WindowsRuntime]
} catch { 'ERRORE api ' + $_.Exception.Message; exit 2 }
$asTask = [System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object { $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 -and $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation` + "`" + `1' } | Select-Object -First 1
function Aspetta($op, [Type]$tipo) {
  $t = $asTask.MakeGenericMethod($tipo).Invoke($null, @($op))
  if (-not $t.Wait(20000)) { throw 'tempo scaduto' }
  $t.Result
}
try {
  $l = [Windows.UI.Notifications.Management.UserNotificationListener]::Current
  $acc = $l.GetAccessStatus()
  if ($acc -ne 'Allowed') { $acc = Aspetta ($l.RequestAccessAsync()) ([Windows.UI.Notifications.Management.UserNotificationListenerAccessStatus]) }
} catch { 'ERRORE permesso ' + $_.Exception.Message; exit 3 }
'STATO ' + $acc
if ($acc -ne 'Allowed') { exit 4 }
$visti = @{}
$loghi = @{}
$primo = $true
$tipoLista = [System.Collections.Generic.IReadOnlyList[Windows.UI.Notifications.UserNotification]]
$errori = 0
while ($true) {
  try { $lista = Aspetta ($l.GetNotificationsAsync([Windows.UI.Notifications.NotificationKinds]::Toast)) $tipoLista }
  catch {
    $errori++
    $acc = 'Allowed'; try { $acc = [string]$l.GetAccessStatus() } catch {}
    if ($acc -ne 'Allowed') { 'STATO ' + $acc; exit 4 } # permesso tolto in Windows
    if ($errori -ge 12) { 'ERRORE lettura ' + $_.Exception.Message; exit 5 } # un minuto di errori: lo dico
    if (-not (Get-Process -Id $TassoPid -ErrorAction SilentlyContinue)) { exit 0 }
    Start-Sleep -Seconds 5; continue
  }
  $errori = 0
  $ora = @{}
  foreach ($n in $lista) {
    $id = [string]$n.Id
    $ora[$id] = 1
    if ($visti.ContainsKey($id)) { continue }
    $visti[$id] = 1
    # al primo giro solo gli avvisi degli ultimi 30 minuti (non tutta la storia del centro notifiche)
    if ($primo -and $n.CreationTime -lt [DateTimeOffset]::Now.AddMinutes(-30)) { continue }
    $app = ''; $aumid = ''; $testi = @()
    try { $app = $n.AppInfo.DisplayInfo.DisplayName } catch {}
    try { $aumid = $n.AppInfo.AppUserModelId } catch {}
    try {
      $b = $n.Notification.Visual.GetBinding([Windows.UI.Notifications.KnownNotificationBindings]::ToastGeneric)
      if ($b) { $testi = @($b.GetTextElements() | ForEach-Object { $_.Text }) }
    } catch {}
    # il logo dell'app come lo mostra Windows (una volta per app), prima dell'avviso
    if ($aumid -and -not $loghi.ContainsKey($aumid)) {
      $loghi[$aumid] = 1
      try {
        $rif = $n.AppInfo.DisplayInfo.GetLogo([Windows.Foundation.Size]::new(64, 64))
        $st = Aspetta ($rif.OpenReadAsync()) ([Windows.Storage.Streams.IRandomAccessStreamWithContentType])
        $ms = New-Object System.IO.MemoryStream
        $rs = [System.IO.WindowsRuntimeStreamExtensions]::AsStreamForRead($st)
        $rs.CopyTo($ms); $rs.Dispose()
        if ($ms.Length -gt 0 -and $ms.Length -lt 300000) {
          'LOGO ' + ([ordered]@{ app = $app; aumid = $aumid; img = [Convert]::ToBase64String($ms.ToArray()) } | ConvertTo-Json -Compress)
        }
      } catch {}
    }
    $o = [ordered]@{ id = $id; app = $app; aumid = $aumid; t = $n.CreationTime.ToUnixTimeSeconds(); testi = $testi }
    'AVVISO ' + ($o | ConvertTo-Json -Compress -Depth 3)
  }
  foreach ($k in @($visti.Keys)) { if (-not $ora.ContainsKey($k)) { $visti.Remove($k); 'VIA ' + $k } }
  $primo = $false
  [Console]::Out.Flush()
  if (-not (Get-Process -Id $TassoPid -ErrorAction SilentlyContinue)) { exit 0 } # Tasso chiuso: mi chiudo anch'io
  Start-Sleep -Seconds 2
}
`

// titoloSenzaMittente: le frasi con cui WhatsApp avvisa senza dire chi ha scritto (anteprima
// spenta o WhatsApp che si sta ancora collegando al telefono).
func titoloSenzaMittente(t string) bool {
	l := strings.ToLower(strings.TrimSpace(t))
	for _, f := range []string{"may have new messages", "potresti avere nuovi messaggi", "neue nachrichten", "nouveaux messages", "mensajes nuevos"} {
		if strings.Contains(l, f) {
			return true
		}
	}
	return false
}
