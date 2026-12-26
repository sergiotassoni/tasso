package main

// Stato del PC su Discord: Tasso scrive un riepilogo in un canale privato
// tramite un webhook. Solo lettura: da Discord non si può comandare il PC.
// 3.3 (antivirus): tolto il bot che leggeva il canale ogni 15 secondi per rispondere a "!stato": un
// programma che legge comandi da un canale Discord agli antivirus sembra un virus che si comanda
// a distanza. Il report resta, spento di base, e si accende dalle Impostazioni.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"tasso/tempcpu"
	"time"

	"tasso/segreti"
)

var webhookRe = regexp.MustCompile(`^https://(?:(?:ptb|canary)\.)?discord(?:app)?\.com/api/webhooks/(\d{5,25})/[A-Za-z0-9_\-]{20,100}$`)

var discordMu sync.Mutex // una sola spedizione alla volta

var errWebhookGone = errors.New("il webhook non esiste più: creane uno nuovo su Discord e incollalo qui")

// Ogni quante ore arriva il report (scelta dell'utente).
var discordEveryOK = map[int]bool{3: true, 6: true, 12: true, 24: true}

func discordEvery() int {
	setMu.Lock()
	h := settings.DiscordEvery
	setMu.Unlock()
	if !discordEveryOK[h] {
		return 6
	}
	return h
}

// setDiscord salva l'indirizzo del webhook e se l'invio automatico è acceso.
func setDiscord(url string, on bool) string {
	url = strings.TrimSpace(url)
	setMu.Lock()
	salvato := settings.DiscordWebhook
	setMu.Unlock()
	if salvato != "" && url == segreti.Maschera(salvato) {
		url = salvato // la finestra vede l'indirizzo senza il token: è quello già salvato
	}
	if url != "" && !webhookRe.MatchString(url) {
		return "Questo non sembra un indirizzo webhook di Discord. Deve iniziare con https://discord.com/api/webhooks/"
	}
	if url == "" {
		on = false
	}
	// su disco solo protetto con Windows (DPAPI): mai in chiaro
	enc := ""
	if url != "" {
		if enc = protectString(url); enc == "" {
			return "Windows non mi lascia proteggere l'indirizzo del webhook: non lo salvo."
		}
	}
	var pW, pE, pV string
	var pOn bool
	if !updateSettings(func(s *Settings) {
		pW, pE, pV, pOn = s.DiscordWebhook, s.DiscordWebhookEnc, s.DiscordWebhookVecchio, s.DiscordOn
		s.DiscordWebhook, s.DiscordWebhookEnc, s.DiscordWebhookVecchio = url, enc, ""
		s.DiscordOn = on
	}) {
		rimettiInMemoria(func(s *Settings) {
			s.DiscordWebhook, s.DiscordWebhookEnc, s.DiscordWebhookVecchio, s.DiscordOn = pW, pE, pV, pOn
		})
		return trGo(msgSalvaImpossibile)
	}
	return "ok"
}

func setDiscordEvery(h int) string {
	if !discordEveryOK[h] {
		return "Scegli 3, 6, 12 o 24 ore."
	}
	var prima int
	if !updateSettings(func(s *Settings) { prima, s.DiscordEvery = s.DiscordEvery, h }) {
		rimettiInMemoria(func(s *Settings) { s.DiscordEvery = prima })
		return trGo(msgSalvaImpossibile)
	}
	return "ok"
}

// discordSendNow manda subito lo stato (tasto "Invia una prova").
func discordSendNow() {
	err := sendDiscordStatus("Prova")
	res := map[string]interface{}{"ok": err == nil}
	if err != nil {
		res["error"] = err.Error()
	}
	emit("onDiscord", res)
}

// startDiscordReporter: invio automatico ogni 3/6/12/24 ore (solo con Tasso acceso e l'invio attivo),
// Il token di un bot salvato dalle versioni di prima si cancella (il bot non c'è più).
func startDiscordReporter() {
	setMu.Lock()
	vecchioBot := settings.DiscordBot != "" || settings.DiscordBotOn || settings.DiscordChannel != ""
	setMu.Unlock()
	if vecchioBot {
		updateSettings(func(s *Settings) {
			s.DiscordBot, s.DiscordBotOn, s.DiscordBotID, s.DiscordChannel, s.DiscordLastMsg = "", false, "", "", ""
		})
		// Detto una volta sola (al prossimo avvio il token non c'è più): prima spariva in silenzio e
		// chi scriveva !stato nel canale non sapeva perché il bot non rispondeva più.
		go func() {
			defer guard("discord.go:avviso bot")
			for i := 0; i < 24 && !trayIcona.Load(); i++ { // l'icona vicino all'orologio arriva dopo
				time.Sleep(5 * time.Second)
			}
			trayAvviso("Tasso", "Nella 3.3 il bot di Discord (!stato) non c'è più: il suo token è stato cancellato. Il report su Discord con il webhook resta, in Impostazioni.", false)
		}()
	}
	go func() {
		defer guard("discord.go:81")
		time.Sleep(3 * time.Minute)
		for {
			setMu.Lock()
			on := settings.DiscordOn && settings.DiscordWebhook != "" && !settings.Paused
			last := settings.DiscordLast
			setMu.Unlock()
			if on {
				every := time.Duration(discordEvery()) * time.Hour
				t, err := time.Parse(time.RFC3339, last)
				// 3.3.1 (fin331-07 B4, fin331-09): in partita il report aspetta. Salute e sensori sono
				// PowerShell pesanti (disco e processore occupati: scatti nel gioco). Riprova al giro dopo,
				// tra 10 minuti, come la pulizia programmata.
				// P35: dopo un invio non riuscito si aspetta (1 h, poi 3 h, poi l'intervallo scelto; con il 429
				// quanto chiede Discord): prima riprovava ogni 10 minuti, con un PowerShell pesante ogni volta.
				if (err != nil || time.Since(t) >= every || t.After(time.Now())) && !discordInPartita() && discordPuoRiprovare() {
					if e := sendDiscordStatus(""); e == errWebhookGone {
						// Il webhook è stato cancellato su Discord: spengo l'invio automatico.
						updateSettings(func(s *Settings) { s.DiscordOn = false })
					} else if e != nil {
						discordFallito(e, every)
					}
				}
			}
			time.Sleep(10 * time.Minute)
		}
	}()
}

// P35: invii automatici non riusciti di fila e quando si può riprovare (solo in memoria).
var (
	discordErrMu    sync.Mutex
	discordErrN     int
	discordProssimo time.Time
)

// errDiscordAspetta: Discord ha risposto 429 e chiede di aspettare d.
type errDiscordAspetta struct{ d time.Duration }

func (e errDiscordAspetta) Error() string {
	return "Discord chiede di aspettare un po': riprova tra qualche minuto"
}

// discordAttesa: quanto aspettare dopo l'n-esimo errore di fila (1 h, 3 h, poi l'intervallo scelto).
// Con il 429 vale il Retry-After di Discord (da 1 minuto a 24 ore).
func discordAttesa(n int, every time.Duration, e error) time.Duration {
	var a errDiscordAspetta
	if errors.As(e, &a) && a.d > 0 {
		return min(max(a.d, time.Minute), 24*time.Hour)
	}
	switch n {
	case 1:
		return time.Hour
	case 2:
		return 3 * time.Hour
	}
	return every
}

func discordPuoRiprovare() bool {
	discordErrMu.Lock()
	defer discordErrMu.Unlock()
	return !time.Now().Before(discordProssimo)
}

func discordFallito(e error, every time.Duration) {
	discordErrMu.Lock()
	discordErrN++
	n := discordErrN
	discordProssimo = time.Now().Add(discordAttesa(n, every, e))
	discordErrMu.Unlock()
	if n == 5 {
		// Detto una volta (P35): la pagina Impostazioni lo mostra con onDiscordStato (lotto M).
		emit("onDiscordStato", map[string]interface{}{"errori": n, "error": trGo(e.Error())})
		trayAvviso("Tasso", "Il report su Discord non parte da 5 volte di fila: controlla la connessione o il webhook in Impostazioni.", false)
	}
}

func discordRiuscito() {
	discordErrMu.Lock()
	n := discordErrN
	discordErrN, discordProssimo = 0, time.Time{}
	discordErrMu.Unlock()
	if n >= 5 {
		emit("onDiscordStato", map[string]interface{}{"errori": 0})
	}
}

// discordRaggiungibile (P35): una prova veloce (5 s) prima di preparare il report, che chiede salute e
// sensori a PowerShell: senza rete non si fa lavorare il PC per niente. Conta solo che risponda.
func discordRaggiungibile(url string) bool {
	req, err := http.NewRequest(http.MethodHead, url, nil)
	if err != nil {
		return false
	}
	c := &http.Client{Timeout: 5 * time.Second, Transport: trasportoInternet(), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return true
}

// discordInPartita: si sta giocando (gioco riconosciuto o programma a schermo intero davanti)?
func discordInPartita() bool {
	return runningGame() != "" || primoPianoSchermoIntero()
}

// discordAfterClean: dopo una pulizia completa manda il riepilogo, se attivo.
func discordAfterClean(freed int64) {
	setMu.Lock()
	on := settings.DiscordOn && settings.DiscordWebhook != "" && !settings.Paused
	setMu.Unlock()
	if on {
		go func() {
			defer guard("discord.go:110")
			_ = sendDiscordStatus("Pulizia finita: liberati " + fmtBytes(freed))
		}()
	}
}

// ---------------- Raccolta dei dati per il report ----------------

type healthData struct {
	Score  int `json:"score"`
	Issues []struct {
		Title string `json:"title"`
		Tip   string `json:"tip"`
	} `json:"issues"`
	Good []string `json:"good"`
}

// Nomi dei componenti: non cambiano mentre Tasso è aperto, quindi li leggo una volta sola.
var (
	hwProntoMu sync.Mutex
	hwLetto    bool      // hwCache letta davvero
	hwProvata  time.Time // ultima lettura non riuscita
	hwCache    struct {
		CPU struct {
			Name string `json:"name"`
		} `json:"cpu"`
		GPUs []struct {
			Name string `json:"name"`
			Hz   int    `json:"hz"`
		} `json:"gpus"`
		Board struct {
			Maker string `json:"maker"`
			Model string `json:"model"`
		} `json:"board"`
		RAM struct {
			Total int64 `json:"total"`
			Speed int   `json:"speed"`
		} `json:"ram"`
		Disks []hwDisco `json:"disks"`
	}
	hwCacheAt time.Time // quando hwCache è stato letto (solo da loadHwCache, da hwPronto)
	// Salute, temperatura e usura dei dischi cambiano: il resoconto per Discord le rilegge se
	// sono più vecchie di 10 minuti (prima restavano quelle dell'apertura di Tasso, anche per giorni).
	repDischi   []hwDisco
	repDischiAt time.Time // solo sotto discordMu
)

type hwDisco struct {
	Name   string   `json:"name"`
	Type   string   `json:"type"`
	Health string   `json:"health"`
	Temp   *float64 `json:"temp"`
	Wear   *float64 `json:"wear"`
	Bus    string   `json:"bus"`
}

// discoEsterno (C1A-14 + C2A-3): chiavette e schede (USB, SD, MMC: numeri 7, 12, 13) non dicono a Windows
// quanto sono consumate e rispondono 0: "usura 0%" sarebbe un numero finto.
func discoEsterno(bus string) bool {
	switch strings.ToUpper(strings.TrimSpace(bus)) {
	case "USB", "SD", "MMC", "7", "12", "13":
		return true
	}
	return false
}

func loadHwCache() bool {
	ok := false
	if d := componentiPC(); d != nil {
		if b, err := json.Marshal(d); err == nil {
			ok = json.Unmarshal(b, &hwCache) == nil
		}
	}
	hwCacheAt = time.Now()
	return ok
}

// hwPronto: i componenti del PC, letti una volta sola. 3.3.5: se la lettura non riesce si riprova (non più
// di una volta al minuto): prima il resoconto restava con i nomi generici fino al riavvio di Tasso.
func hwPronto() {
	hwProntoMu.Lock()
	defer hwProntoMu.Unlock()
	if hwLetto || (!hwProvata.IsZero() && time.Since(hwProvata) < time.Minute) {
		return
	}
	hwLetto = loadHwCache()
	hwProvata = time.Now()
}

// dischiPerResoconto: i dischi con salute e temperatura di adesso (al massimo di 10 minuti fa).
// Va chiamata con discordMu preso.
func dischiPerResoconto() []hwDisco {
	if repDischiAt.IsZero() {
		repDischi, repDischiAt = hwCache.Disks, hwCacheAt
	}
	if time.Since(repDischiAt) > 10*time.Minute {
		var fresco struct {
			Disks []hwDisco `json:"disks"`
		}
		if r := runPS(hardwareScript, 2*time.Minute, nil); r.JSON != "" && json.Unmarshal([]byte(r.JSON), &fresco) == nil {
			repDischi = fresco.Disks
		} else {
			repDischi = nil // non riletti: meglio "stato non letto" che un dato vecchio di giorni
		}
		repDischiAt = time.Now()
	}
	return repDischi
}

// Temperature da LibreHardwareMonitor (se è aperto) o dal sensore di Windows.
const reportSensorsScript = `
$o = [ordered]@{ cpu = $null; board = $null; gpu = $null; lhm = $false }
try {
  $s = @(Get-CimInstance -Namespace root/LibreHardwareMonitor -ClassName Sensor -ErrorAction Stop | Where-Object { $_.SensorType -eq 'Temperature' })
  if ($s.Count -gt 0) {
    $o.lhm = $true
    $c = $null; foreach ($re in @('CPU Package', 'Tdie', 'Tctl', 'CPU Total')) { if (-not $c) { $c = $s | Where-Object { $_.Name -match $re } | Select-Object -First 1 } }
    if ($c) { $o.cpu = [math]::Round([double]$c.Value, 0) }
    $hw = @(Get-CimInstance -Namespace root/LibreHardwareMonitor -ClassName Hardware -ErrorAction SilentlyContinue)
    $mb = @($hw | Where-Object { [string]$_.HardwareType -match 'Motherboard|SuperIO' } | ForEach-Object { $_.Identifier })
    $b = $s | Where-Object { $mb -contains $_.Parent -or $_.Parent -like '/lpc/*' } | Where-Object { $_.Name -notmatch 'CPU' } | Select-Object -First 1
    if ($b) { $o.board = [math]::Round([double]$b.Value, 0) }
    $g = $s | Where-Object { $_.Name -match 'GPU Core|GPU Hot Spot' -or $_.Parent -like '/gpu*' } | Select-Object -First 1
    if ($g) { $o.gpu = [math]::Round([double]$g.Value, 0) }
  }
} catch {}
# La temperatura del processore NON si prende da qui: buildReport usa le stesse fonti della finestra
# (HWiNFO, LibreHardwareMonitor, OpenHardwareMonitor, zona termica solo come stima tra 20 e 110 °C).
[Console]::Out.WriteLine('JSON ' + (ConvertTo-Json -InputObject $o -Compress))
`

type sensorData struct {
	CPU   *float64 `json:"cpu"`
	Board *float64 `json:"board"`
	GPU   *float64 `json:"gpu"`
	LHM   bool     `json:"lhm"`
}

func pingInternet() (int, bool) {
	start := time.Now()
	c, err := net.DialTimeout("tcp", "1.1.1.1:443", 4*time.Second)
	if err != nil {
		start = time.Now() // il tempo del primo tentativo fallito non conta nel ping
		c, err = net.DialTimeout("tcp", "8.8.8.8:443", 4*time.Second)
		if err != nil {
			return 0, false
		}
	}
	c.Close()
	return int(time.Since(start).Milliseconds()), true
}

func tempIcon(t float64, warn, hot float64) string {
	switch {
	case t >= hot:
		return "🔥"
	case t >= warn:
		return "⚠️"
	}
	return "✅"
}

func shortName(s string) string {
	s = strings.TrimSpace(s)
	for _, cut := range []string{"(R)", "(TM)", "(tm)", "(r)", " Processor", " CPU", "NVIDIA ", "AMD ", "Intel ", " Graphics", "Corporation"} {
		s = strings.ReplaceAll(s, cut, "")
	}
	s = strings.Join(strings.Fields(s), " ")
	if i := strings.Index(s, " with "); i > 0 {
		s = s[:i]
	}
	if i := strings.Index(s, "-Core"); i > 0 {
		if j := strings.LastIndex(s[:i], " "); j > 0 {
			s = s[:j]
		}
	}
	return s
}

func num(v interface{}) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case uint64:
		return float64(x), true
	}
	return 0, false
}

// gb: gigabyte con una cifra decimale (virgola in italiano, punto in inglese).
// unitaGB: "Go" in francese (come fmtBytes), "GB" nelle altre lingue.
func unitaGB() string {
	if curLang() == "fr" {
		return "Go"
	}
	return "GB"
}

func gb(b float64) string {
	s := fmt.Sprintf("%.1f", b/(1<<30))
	if isEN() {
		return s
	}
	return strings.Replace(s, ".", ",", 1)
}

// buildReport prepara il messaggio: voto, elenco con spunte verdi (o avvisi) e una scheda per ogni componente.
func buildReport(note string) map[string]interface{} {
	hwPronto()
	var h healthData
	h.Score = -1
	if r := runPS(healthScriptPronto(), 3*time.Minute, nil); r.JSON != "" {
		if json.Unmarshal([]byte(r.JSON), &h) != nil {
			h.Score = -1
		}
	}
	var sens sensorData
	if r := runPS(reportSensorsScript, time.Minute, nil); r.JSON != "" {
		_ = json.Unmarshal([]byte(r.JSON), &sens)
	}
	ms, online := pingInternet()

	setMu.Lock()
	lc := settings.LastClean
	mode := settings.Mode
	setMu.Unlock()

	sampleGPUNow()
	ls := liveStats()
	diskFree, _ := ls["diskFree"].(uint64)
	diskTotal, _ := ls["diskTotal"].(uint64)
	ramUsed, _ := ls["ramUsed"].(uint64)
	ramTotal, _ := ls["ramTotal"].(uint64)
	cpuUse, cpuOk := ls["cpu"].(float64)
	gpu, _ := ls["gpu"].(map[string]interface{})

	pct := func(a, b uint64) int {
		if b == 0 {
			return 0
		}
		return int(math.Round(float64(a) * 100 / float64(b))) // arrotondato come l'isola e la finestra
	}

	color := 0x2FF3A6
	scoreTxt := "non disponibile"
	if h.Score >= 0 {
		bars := h.Score / 20
		scoreTxt = fmt.Sprintf("**%d/100**\n%s%s", h.Score, strings.Repeat("🟩", bars), strings.Repeat("⬜", 5-bars))
		switch {
		case h.Score < 60:
			color = 0xF25F5C
		case h.Score < 80:
			color = 0xF5B841
		}
	}

	// Processore
	cpuName := shortName(hwCache.CPU.Name)
	if cpuName == "" {
		cpuName = "Processore"
	}
	cpuLine := fmt.Sprintf(trGo("Uso %d%%"), int(cpuUse+0.5))
	if !cpuOk {
		cpuLine = "—" // prima misura non ancora pronta: niente "0%" inventato
	}
	cpuIcon := "✅"
	// Temperatura del processore: le stesse fonti della finestra. La zona termica è solo una stima
	// (spesso è la scheda madre): la scrivo come tale e non la uso per gli avvisi.
	cpuT, cpuSrc := -1.0, ""
	if l, ok := leggiHWiNFO(); ok && tempcpu.Plausibile(tempcpu.FonteHWiNFO, l.Gradi) {
		cpuT, cpuSrc = l.Gradi, tempcpu.FonteHWiNFO
	} else if !tempCPUScelta() {
		// senza HWiNFO la temperatura si legge solo se l'utente l'ha scelta (niente PowerShell nascosto)
	} else if r := runPS(cpuTempScript, 30*time.Second, nil); r.JSON != "" {
		cpuT, cpuSrc = cpuTempDaScript(r.JSON)
	}
	if cpuT > 0 && cpuSrc == tempcpu.FonteZona {
		cpuLine += fmt.Sprintf(" · %.0f °C", cpuT) + " " + trGo("(stima)")
	} else if cpuT > 0 {
		cpuLine += fmt.Sprintf(" · %.0f °C", cpuT)
		cpuIcon = tempIcon(cpuT, 80, 90)
	}

	// Scheda video
	gpuName := trGo("Scheda video")
	if len(hwCache.GPUs) > 0 {
		gpuName = shortName(hwCache.GPUs[0].Name)
		for _, g := range hwCache.GPUs { // la scheda dedicata, come nella finestra (non l'integrata)
			if discreteGPU(g.Name) {
				gpuName = shortName(g.Name)
				break
			}
		}
	}
	gpuIcon := "✅"
	var gl []string
	if u, ok := num(gpu["util"]); ok {
		gl = append(gl, fmt.Sprintf(trGo("Uso %d%%"), int(u+0.5)))
	}
	gt, okT := num(gpu["temp"])
	if !okT && sens.GPU != nil {
		gt, okT = *sens.GPU, true
	}
	if okT {
		gl = append(gl, fmt.Sprintf("%.0f °C", gt))
		gpuIcon = tempIcon(gt, 80, 90)
	}
	if mu, ok := num(gpu["memUsed"]); ok {
		if mt, ok2 := num(gpu["memTot"]); ok2 && mt > 0 {
			gl = append(gl, fmt.Sprintf("VRAM %s/%s %s", gb(mu*(1<<20)), gb(mt*(1<<20)), unitaGB()))
		}
	}
	if len(gl) == 0 {
		gl = append(gl, trGo("non disponibile")) // niente letto: non scrivo "nessun problema"
		gpuIcon = "➖"
	}

	// Scheda madre
	board := strings.TrimSpace(hwCache.Board.Model)
	if board == "" {
		board = "Scheda madre"
	}
	boardLine := trGo("temperatura non disponibile")
	boardIcon := "➖"
	if sens.Board != nil {
		boardLine = fmt.Sprintf("%.0f °C", *sens.Board)
		boardIcon = tempIcon(*sens.Board, 65, 80)
	} else if !sens.LHM && cpuSrc != tempcpu.FonteHWiNFO {
		// 3.3.3: con HWiNFO aperto (temperatura del processore già letta da lì) non dico di aprire anche
		// LibreHardwareMonitor: resta "temperatura non disponibile". E la frase ora passa dal dizionario.
		boardLine = trGo("funziona (temperatura: apri LibreHardwareMonitor)")
		boardIcon = "✅"
	}

	// RAM
	ramP := pct(ramUsed, ramTotal)
	ramIcon := "✅"
	if ramP >= 90 {
		ramIcon = "⚠️"
	}
	ramLine := fmt.Sprintf("%s / %s %s (%d%%)", gb(float64(ramUsed)), gb(float64(ramTotal)), unitaGB(), ramP)
	if hwCache.RAM.Speed > 0 {
		ramLine += fmt.Sprintf("\n%d MHz", hwCache.RAM.Speed)
	}

	// Disco di sistema e salute dei dischi
	dfP := pct(diskFree, diskTotal)
	diskIcon := "✅"
	if dfP < 10 {
		diskIcon = "🔥"
	} else if dfP < 20 {
		diskIcon = "⚠️"
	}
	diskLine := fmt.Sprintf(trGo("%s liberi (%d%%)"), fmtBytes(int64(diskFree)), dfP)
	if diskTotal == 0 { // lettura del disco non riuscita: niente "0 KB liberi" inventato
		diskLine, diskIcon = "—", "➖"
	}
	var dl []string
	for i, d := range dischiPerResoconto() {
		if i >= 3 {
			break
		}
		st := trGo("in salute")
		ic := "✅"
		switch d.Health {
		case "Healthy":
		default: // Unknown o vuoto: non lo so, non scrivo "in salute"
			st, ic = trGo("stato non letto"), "➖"
		case "Warning":
			st, ic = trGo("da tenere d'occhio"), "⚠️"
		case "Unhealthy":
			st, ic = trGo("A RISCHIO"), "🔥"
		}
		line := ic + " " + shortName(d.Name) + ": " + st
		if d.Temp != nil && *d.Temp > 0 {
			line += fmt.Sprintf(" · %.0f °C", *d.Temp)
		}
		if d.Wear != nil && !discoEsterno(d.Bus) {
			line += fmt.Sprintf(trGo(" · usura %.0f%%"), *d.Wear)
		}
		dl = append(dl, line)
	}

	netLine := "❌ Non connesso"
	if online {
		netLine = fmt.Sprintf(trGo("✅ Connesso · %d ms"), ms)
	} else if r, err := http.NewRequest("GET", "https://discord.com", nil); err == nil {
		// in un ufficio col solo proxy le prove dirette falliscono, ma il report parte dal proxy e arriva
		if u, _ := proxyTasso(r); u != nil {
			netLine = trGo("✅ Connesso (dal proxy dell'ufficio)")
		}
	}

	lastTxt := trGo("mai")
	if lc != nil && lc.Date != "" {
		lastTxt = lc.Date + " · " + fmtBytes(lc.Freed)
	}

	// V1 (3.3.3): con l'invio automatico spento nessun report arriverà: "Spento" invece di "tra N ore"
	// 3.3.4: trGo prende setMu: qui si legge solo la spunta sotto lucchetto e si traduce DOPO
	// (prima "Invia una prova" con l'invio automatico spento bloccava Tasso per sempre).
	prossimoReport := fmt.Sprintf(trGo("tra %d ore"), discordEvery())
	setMu.Lock()
	discordAcceso := settings.DiscordOn
	setMu.Unlock()
	if !discordAcceso {
		prossimoReport = trGo("Spento")
	}
	field := func(name, value string) map[string]interface{} {
		return map[string]interface{}{"name": name, "value": value, "inline": true}
	}
	fields := []map[string]interface{}{
		field("💯 Salute", scoreTxt),
		field(cpuIcon+" Processore", cpuName+"\n"+cpuLine),
		field(gpuIcon+" Scheda video", gpuName+"\n"+strings.Join(gl, " · ")),
		field(boardIcon+" Scheda madre", board+"\n"+boardLine),
		field(ramIcon+" RAM", ramLine),
		field(diskIcon+" "+trGo("Disco ")+strings.TrimSuffix(envOr("SystemDrive", "C:"), "\\"), diskLine),
		field("🌐 Internet", netLine),
		field("⚙️ Modalità", modeName(mode)),
		// 3.3.4: GetTickCount64 conta dall'ultimo riavvio vero: con l'Avvio rapido di Windows "Arresta" non
		// lo azzera, quindi "Acceso da" non era vero. L'etichetta dice quello che il numero misura.
		field("⏱️ Dall'ultimo riavvio", uptimeText()),
		field("🧹 Ultima pulizia", lastTxt),
		field("🔁 Prossimo report", prossimoReport),
	}
	if len(dl) > 0 {
		fields = append(fields, map[string]interface{}{"name": "💾 Dischi", "value": strings.Join(dl, "\n"), "inline": false})
	}

	// Elenco: prima le cose da sistemare, poi le spunte verdi.
	var b strings.Builder
	if note != "" {
		b.WriteString("**" + note + "**\n")
	}
	if h.Score >= 0 {
		if len(h.Issues) == 0 {
			b.WriteString("Il PC è a posto 👍\n")
		} else {
			fmt.Fprintf(&b, trGo("Da sistemare (%d):\n"), len(h.Issues))
			for i, it := range h.Issues {
				if i >= 6 {
					break
				}
				b.WriteString("⚠️ " + it.Title + "\n")
			}
		}
		if len(h.Good) > 0 {
			b.WriteString("\nGià a posto:\n")
			for i, g := range h.Good {
				if i >= 12 {
					break
				}
				b.WriteString("✅ " + g + "\n")
			}
		}
	}
	desc := b.String()
	if len(desc) > 3900 {
		desc = desc[:3900]
	}
	footer := "Tasso " + appVersion + " · solo lettura"
	return map[string]interface{}{
		"username":         "Tasso",
		"allowed_mentions": map[string]interface{}{"parse": []string{}},
		"embeds": []map[string]interface{}{{
			"title":       "🦡 Stato del PC",
			"description": desc,
			"color":       color,
			"fields":      fields,
			"footer":      map[string]string{"text": footer},
			"timestamp":   time.Now().UTC().Format(time.RFC3339),
		}},
	}
}

func sendDiscordStatus(note string) error {
	discordMu.Lock()
	defer discordMu.Unlock()

	setMu.Lock()
	url := settings.DiscordWebhook
	setMu.Unlock()
	if url == "" {
		return fmt.Errorf("prima incolla l'indirizzo del webhook")
	}
	if !webhookRe.MatchString(url) {
		return fmt.Errorf("l'indirizzo salvato non è un webhook di Discord: incollalo di nuovo")
	}
	if !discordRaggiungibile(url) {
		return fmt.Errorf("Discord non risponde: controlla la connessione")
	}
	b, _ := json.Marshal(trAnyGo(buildReport(note)))
	client := &http.Client{Timeout: 20 * time.Second, Transport: trasportoInternet(), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Post(url, "application/json", bytes.NewReader(b))
	if err != nil {
		return fmt.Errorf("Discord non risponde: controlla la connessione")
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 || resp.StatusCode == 401 {
		return errWebhookGone
	}
	if resp.StatusCode == 429 {
		ra, _ := strconv.ParseFloat(strings.TrimSpace(resp.Header.Get("Retry-After")), 64)
		if ra <= 0 || ra > 86400 {
			ra = 3600
		}
		return errDiscordAspetta{d: time.Duration(ra * float64(time.Second))}
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf(trGo("Discord ha rifiutato il messaggio (codice %d)"), resp.StatusCode)
	}
	if rispostaPagina(resp) { // un filtro della rete, non Discord
		return fmt.Errorf("Discord non risponde: controlla la connessione")
	}
	quando := time.Now().Format(time.RFC3339)
	updateSettings(func(s *Settings) { s.DiscordLast = quando })
	emit("onDiscordInviato", map[string]interface{}{"quando": quando}) // 3.3.4: la data nelle Impostazioni si aggiorna subito
	discordRiuscito()
	return nil
}

// ---------------- Testi ----------------

func modeName(m string) string {
	switch m {
	case "gaming":
		return "Gaming"
	case "fps":
		return "FPS"
	case "film":
		return "Film"
	case "silenzioso":
		return "Silenziosa"
	case "", "normale":
		return "Normale"
	case "originale":
		return "Com'era prima di Tasso"
	}
	return m
}

var pTick64 = kernel32.NewProc("GetTickCount64")

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func uptimeText() string {
	r, _, _ := pTick64.Call()
	d := time.Duration(r) * time.Millisecond
	h := int(d.Hours())
	if h >= 24 {
		return fmt.Sprintf(trGo("%d g %d h"), h/24, h%24)
	}
	return fmt.Sprintf("%d h %d min", h, int(d.Minutes())%60)
}
