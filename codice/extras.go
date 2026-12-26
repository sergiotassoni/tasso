package main

// Funzioni nuove della 2.1: salute del PC, internet (velocità, consumo, Wi-Fi),
// mappa del disco e modalità gioco automatica.

import (
	"bytes"
	"context"
	"crypto/rand"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"tasso/aspettagioco"
	"tasso/modipc"
)

// ---------------- Salute del PC ----------------

func healthCheck() {
	saluteAvviata.Store(time.Now().UnixNano())
	r := runPS(healthScriptPronto(), 3*time.Minute, nil)
	emit("onHealth", decodeJSON(r.JSON))
}

// ---------------- Internet ----------------

// speedTest misura ping, download e upload con i server di Cloudflare (gratuiti, senza account).
func speedTest() {
	res := map[string]interface{}{"ok": false}
	defer func() { emit("onSpeed", res) }()
	emit("onSpeedProgress", "Misuro il ping…")

	// Proxy: quello delle variabili d'ambiente o, se non c'è, quello di Windows (reti d'ufficio
	// che escono solo dal proxy). Con il proxy il ping si misura con richieste HTTPS dal proxy.
	winProxy, pac := proxyDiWindows()
	client := clientInternet(40 * time.Second)
	conProxy := winProxy != nil || pac
	if u, _ := http.ProxyFromEnvironment(&http.Request{URL: &url.URL{Scheme: "https", Host: "speed.cloudflare.com"}}); u != nil {
		conProxy = true
	}

	// Ping: tempo di connessione TCP, il migliore di 5 tentativi.
	best := time.Duration(0)
	for i := 0; i < 5 && winProxy == nil; i++ {
		t := time.Now()
		c, err := net.DialTimeout("tcp", "speed.cloudflare.com:443", 3*time.Second)
		if err != nil {
			continue
		}
		d := time.Since(t)
		_ = c.Close()
		if best == 0 || d < best {
			best = d
		}
	}
	if best == 0 {
		// niente connessione diretta (o c'è un proxy): richieste HTTPS piccole, la prima apre la
		// connessione e non conta, le altre misurano il tempo di andata e ritorno
		best = pingHTTPS(client)
	}
	if best == 0 {
		if conProxy {
			res["error"] = "Il test non riesce a passare dal proxy dell'ufficio: la velocità non si può misurare da qui."
		} else {
			res["error"] = "Non riesco a raggiungere internet. Controlla il cavo o il Wi-Fi e riprova."
		}
		return
	}
	res["pingMs"] = best.Milliseconds()

	emit("onSpeedProgress", "Misuro la velocità in download (al massimo 200 MB di traffico)…")
	carico := func() int64 { return 0 }
	if !conProxy { // con il proxy si misurerebbe il proxy, non la linea
		carico = pingSottoCarico()
	}
	down, risposte := measureDownload(client, 12*time.Second, maxByteTest)
	res["downMbps"] = down
	if ms := carico(); ms > 0 && down > 0 {
		res["pingCarico"] = max(ms, best.Milliseconds())
	}

	if down <= 0 {
		// Nessun byte in 12 secondi. Se il server ha risposto, la linea c'è ma è lentissima: è
		// una misura riuscita, non un errore (hotspot con poco segnale, ADSL di campagna, treno).
		if risposte > 0 {
			res["error"] = "Internet è lentissimo: in 12 secondi non è arrivato quasi niente."
		} else if conProxy {
			res["error"] = "Il test non riesce a passare dal proxy dell'ufficio: la velocità non si può misurare da qui."
		} else {
			res["error"] = "Il test di download non è riuscito: riprova tra poco."
		}
		return
	}

	emit("onSpeedProgress", "Misuro la velocità in upload…")
	up := measureUpload(client)
	res["upMbps"] = up
	res["ok"] = true
}

// pingSottoCarico (3.3.5): misura il ping mentre la linea sta scaricando, con connessioni brevi
// separate. La funzione restituita ferma la misura e dà la mediana in ms (0 = meno di 5 misure buone).
func pingSottoCarico() func() int64 {
	ctx, ferma := context.WithCancel(context.Background())
	fine := make(chan struct{})
	var tempi []time.Duration
	go func() {
		defer guard("ping-carico")
		defer close(fine)
		d := net.Dialer{Timeout: 3 * time.Second}
		pausa := 1500 * time.Millisecond // il primo secondo e mezzo il download sta ancora salendo
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(pausa):
			}
			pausa = 400 * time.Millisecond
			t := time.Now()
			c, err := d.DialContext(ctx, "tcp", "speed.cloudflare.com:443")
			if err != nil {
				continue
			}
			tempi = append(tempi, time.Since(t))
			_ = c.Close()
		}
	}()
	return func() int64 {
		ferma()
		<-fine
		return medianaMs(tempi)
	}
}

func medianaMs(tempi []time.Duration) int64 {
	if len(tempi) < 5 {
		return 0
	}
	s := slices.Clone(tempi)
	slices.Sort(s)
	return s[len(s)/2].Milliseconds()
}

// maxByteTest: il test di velocità si ferma a 200 MB scaricati (con la fibra in 12 secondi ne
// scaricherebbe più di un giga, e sull'hotspot del telefono si consumano i giga). La velocità resta
// giusta: si divide per il tempo vero.
const maxByteTest = 200 << 20

// pingHTTPS: il tempo migliore di 4 richieste HTTPS piccole sulla stessa connessione (anche dal
// proxy), dopo una prima richiesta che apre la connessione. 0 = non risponde.
func pingHTTPS(client *http.Client) time.Duration {
	best := time.Duration(0)
	for i := 0; i < 5; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		req, err := http.NewRequestWithContext(ctx, "GET", "https://speed.cloudflare.com/__down?bytes=0", nil)
		if err != nil {
			cancel()
			return 0
		}
		t := time.Now()
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			if i == 0 {
				return 0
			}
			continue
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		cancel()
		d := time.Since(t)
		if resp.StatusCode >= 300 {
			return 0
		}
		if i > 0 && (best == 0 || d < best) {
			best = d
		}
	}
	return best
}

// proxyTasso: il proxy di TUTTE le richieste internet di Tasso. Prima quello delle variabili
// d'ambiente (HTTP_PROXY...), poi quello scelto in Windows (Impostazioni > Rete > Proxy): in Go su
// Windows il secondo non si usa da solo, e negli uffici che escono solo dal proxy ogni richiesta
// falliva con "controlla la connessione" mentre il browser andava. Il proxy non può leggere né
// cambiare le richieste: sono tutte HTTPS con certificato controllato.
func proxyTasso(r *http.Request) (*url.URL, error) {
	if u, err := http.ProxyFromEnvironment(r); u != nil || err != nil {
		return u, err
	}
	if r != nil && r.URL != nil {
		if h := strings.ToLower(r.URL.Hostname()); h == "localhost" || strings.HasPrefix(h, "127.") || h == "::1" {
			return nil, nil
		}
	}
	u, _ := proxyDiWindows()
	return u, nil
}

// trasportoInternet: un solo trasporto (con il proxy di Tasso) per tutti i client, così le
// connessioni si riusano e non restano fili aperti per ogni richiesta.
var trasportoInternet = sync.OnceValue(func() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = proxyTasso
	return t
})

// clientInternet: un client con il proxy di Tasso e un tempo massimo.
func clientInternet(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: trasportoInternet()}
}

// soloProxyAutomatico: Windows usa solo uno script di configurazione automatica del proxy (PAC),
// che Tasso non sa leggere. Serve per dire il vero quando una richiesta non riesce.
func soloProxyAutomatico() bool {
	if u, _ := http.ProxyFromEnvironment(&http.Request{URL: &url.URL{Scheme: "https", Host: "github.com"}}); u != nil {
		return false
	}
	u, pac := proxyDiWindows()
	return u == nil && pac
}

// msgSenzaRete: il messaggio quando internet non risponde; con il solo proxy automatico dice quello.
// Con un proxy che chiede nome e password (407: negli uffici di solito NTLM/Kerberos, che il browser fa
// da solo) dice quello, non "controlla la connessione".
func msgSenzaRete(solito string, err error) string {
	if proxyChiedePassword(err) {
		return "Il proxy dell'ufficio chiede nome utente e password: Tasso non sa usarlo. Chiedi all'assistenza (IT)."
	}
	if soloProxyAutomatico() {
		return "La rete dell'ufficio usa un proxy automatico che Tasso non sa usare: chiedi all'assistenza (IT) l'indirizzo del proxy."
	}
	if orologioSbagliato(err) { // fin331-15 (orologio_sbagliato.go): internet va, è la data del PC
		return msgOrologioSbagliato
	}
	return solito
}

// proxyChiedePassword: l'errore di Go per un proxy che risponde 407 (anche "risposta 407" di httpGet).
func proxyChiedePassword(err error) bool {
	if err == nil {
		return false
	}
	e := err.Error()
	return strings.Contains(e, "Proxy Authentication Required") || strings.Contains(e, "risposta 407")
}

// proxyDiWindows: il proxy scelto in Windows (Impostazioni > Rete > Proxy) per l'utente, letto
// dal registro (valori, non scritte: uguale in ogni lingua). pac = c'è uno script di
// configurazione automatica, che Tasso non legge.
func proxyDiWindows() (u *url.URL, pac bool) {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return nil, false
	}
	defer k.Close()
	if a, _, err := k.GetStringValue("AutoConfigURL"); err == nil && strings.TrimSpace(a) != "" {
		pac = true
	}
	if on, _, err := k.GetIntegerValue("ProxyEnable"); err != nil || on == 0 {
		return nil, pac
	}
	srv, _, err := k.GetStringValue("ProxyServer")
	if err != nil {
		return nil, pac
	}
	return leggiProxyServer(srv), pac
}

// leggiProxyServer: "host:porta" oppure "http=host:porta;https=host:porta;socks=host:porta".
func leggiProxyServer(srv string) *url.URL {
	srv = strings.TrimSpace(srv)
	if srv == "" {
		return nil
	}
	scelto, schema := srv, "http"
	if strings.Contains(srv, "=") {
		per := map[string]string{}
		for _, p := range strings.Split(srv, ";") {
			if k, v, ok := strings.Cut(strings.TrimSpace(p), "="); ok && strings.TrimSpace(v) != "" {
				per[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
			}
		}
		switch {
		case per["https"] != "":
			scelto = per["https"]
		case per["http"] != "":
			scelto = per["http"]
		case per["socks"] != "":
			scelto, schema = per["socks"], "socks5"
		default:
			return nil
		}
	}
	if !strings.Contains(scelto, "://") {
		scelto = schema + "://" + scelto
	}
	u, err := url.Parse(scelto)
	if err != nil || u.Host == "" {
		return nil
	}
	return u
}

// measureDownload scarica a ondate per al massimo maxDur (o fino a maxByte) e restituisce i
// Mbit/s medi e quante risposte sono arrivate dal server. Anche una linea lentissima dà il suo
// numero vero: 0 solo se non è arrivato niente.
func measureDownload(client *http.Client, maxDur time.Duration, maxByte int64) (float64, int) {
	ctx, cancel := context.WithTimeout(context.Background(), maxDur)
	defer cancel()
	var total int64
	var risposte int
	start := time.Now()
	var mu sync.Mutex
	var wg sync.WaitGroup
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer guard("extras.go:83")
			defer wg.Done()
			buf := make([]byte, 64*1024)
			for ctx.Err() == nil {
				req, err := http.NewRequestWithContext(ctx, "GET", "https://speed.cloudflare.com/__down?bytes=25000000", nil)
				if err != nil {
					return
				}
				resp, err := client.Do(req)
				if err != nil {
					return
				}
				// 3.3.5: la pagina di un filtro o del Wi-Fi di un albergo non è una misura
				if resp.StatusCode != 200 || rispostaPagina(resp) || resp.ContentLength >= 0 && resp.ContentLength < 25000000 {
					_ = resp.Body.Close()
					return
				}
				mu.Lock()
				risposte++
				mu.Unlock()
				for {
					n, err := resp.Body.Read(buf)
					if n > 0 {
						mu.Lock()
						total += int64(n)
						basta := total >= maxByte
						mu.Unlock()
						if basta {
							cancel()
						}
					}
					if err != nil {
						break
					}
				}
				_ = resp.Body.Close()
			}
		}()
	}
	wg.Wait()
	sec := time.Since(start).Seconds()
	if sec <= 0 || total <= 0 {
		return 0, risposte
	}
	return float64(total) * 8 / sec / 1_000_000, risposte
}

// countingReader conta i byte man mano che partono, così anche una linea lenta dà un risultato.
type countingReader struct {
	r  io.Reader
	n  *int64
	mu *sync.Mutex
}

func (c countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.mu.Lock()
	*c.n += int64(n)
	c.mu.Unlock()
	return n, err
}

// rispostaPagina (3.3.5): al posto del servizio ha risposto una pagina web (il filtro dell'ufficio, il Wi-Fi di un
// albergo). La cassetta di Tasso, Discord e il test di velocità non rispondono mai con una pagina.
func rispostaPagina(r *http.Response) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type"))), "text/html")
}

func measureUpload(client *http.Client) float64 {
	payload := make([]byte, 1024*1024)
	_, _ = rand.Read(payload)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var total int64
	var mu sync.Mutex
	start := time.Now()
	// V1 (3.3.3): anche l'upload ha un tetto (50 MB): con il download (200 MB) il test resta sotto i
	// 250 MB scritti nella pagina, anche su una linea veloce e sull'hotspot del telefono
	const maxUpload = 50 * 1024 * 1024
	for ctx.Err() == nil {
		mu.Lock()
		inviati := total
		mu.Unlock()
		if inviati >= maxUpload {
			break
		}
		req, err := http.NewRequestWithContext(ctx, "POST", "https://speed.cloudflare.com/__up", countingReader{bytes.NewReader(payload), &total, &mu})
		if err != nil {
			break
		}
		req.ContentLength = int64(len(payload))
		req.Header.Set("Content-Type", "application/octet-stream")
		resp, err := client.Do(req)
		if err != nil {
			break
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode >= 300 {
			break
		}
	}
	sec := time.Since(start).Seconds()
	mu.Lock()
	t := total
	mu.Unlock()
	// Anche pochi byte sono una misura vera (linea lentissima): 0 solo se non è partito niente.
	if sec <= 0 || t <= 0 {
		return 0
	}
	return float64(t) * 8 / sec / 1_000_000
}

func netUsage() {
	r := runPS(netUsageScript, 2*time.Minute, nil)
	v := decodeJSON(r.JSON)
	if v == nil { // 3.3.5: lettura non riuscita: non è "Nessuna connessione attiva"
		v = map[string]interface{}{"error": "Non riesco a leggere la rete: riprova."}
	}
	emit("onNet", v)
}

func wifiList() {
	// nomi delle reti e password: mai tradotti
	if l, ok := retiWifi(); ok {
		v := make([]interface{}, len(l))
		for i := range l {
			v[i] = l[i]
		}
		emitRaw("onWifi", v)
		return
	}
	emitRaw("onWifi", wifiRisultato(nil))
}

// wifiRisultato: l'elenco delle reti, oppure {error} se la lettura non è riuscita (prima un errore
// si vedeva come "Nessuna rete Wi-Fi salvata su questo PC").
func wifiRisultato(v interface{}) interface{} {
	switch x := v.(type) {
	case []interface{}:
		return x
	case map[string]interface{}:
		if _, ok := x["error"]; ok {
			return map[string]interface{}{"error": trGo("Non posso leggere le password del Wi-Fi in modo sicuro su questo PC (la cartella privata di Tasso non si crea): non le mostro.")}
		}
		return []interface{}{x} // una rete sola: PowerShell la scrive come oggetto singolo
	}
	return map[string]interface{}{"error": trGo("Non sono riuscito a leggere le reti Wi-Fi salvate: riprova tra poco.")}
}

// ---------------- Mappa del disco ----------------

func diskMap() {
	r := runPS(diskMapScript, 20*time.Minute, func(m string) { emit("onDiskMapProgress", m) })
	emitRaw("onDiskMap", decodeJSON(r.JSON)) // pacco-09: nomi di cartella non tradotti ("Musica" resta "Musica"); i gruppi li traduce già trPS
}

// ---------------- Modalità gioco automatica ----------------

// Cartelle tipiche dei giochi: se parte un .exe da qui, è un gioco.
var gameDirs = []string{
	`\steamapps\common\`, `\epic games\`, `\riot games\`, `\xboxgames\`, `\ea games\`,
	`\ubisoft game launcher\games\`, `\gog galaxy\games\`, `\battle.net\`, `\rockstar games\`,
	`\windowsapps\`, // solo se il nome è in knownGameExe
	// 3.3.3 (P26): HoYoPlay (Genshin, Star Rail, Zenless), GOG senza Galaxy, Origin, Amazon Games;
	// Roblox solo con il nome del gioco (nella stessa cartella c'è anche Roblox Studio).
	`\hoyoplay\games\`, `\gog games\`, `\origin games\`, `\amazon games\library\`,
	`\roblox\versions\`, // solo se il nome è in knownGameExe
}

// gameDirsSoloNoti: cartelle dove contano solo i programmi di knownGameExe.
var gameDirsSoloNoti = map[string]bool{`\windowsapps\`: true, `\roblox\versions\`: true}

// Programmi da non considerare giochi anche se stanno in quelle cartelle.
// Cartelle che contengono servizi e programmi d'appoggio, non giochi.
var notGameDirs = []string{`\launcher\`, `\engine\binaries\`, `\__installer\`, `\wallpaper_engine\`, `\_commonredist\`, `\redist\`, `\directx\`, `\easyanticheat\`, `\battleye\`}

var notGameExe = map[string]bool{
	"unrealcefsubprocess.exe": true, "epiconlineservices.exe": true, "epiconlineserviceshost.exe": true, "epiconlineservicesuserhelper.exe": true,
	"rockstarservice.exe": true, "rockstarerrorhandler.exe": true, "playgtav.exe": true, "battle.net helper.exe": true, "blizzard battle.net.exe": true,
	"touchup.exe": true, "cleanup.exe": true, "dxsetup.exe": true, "vc_redist.x64.exe": true, "vc_redist.x86.exe": true, "uplaywebcore.exe": true,
	"ubisoftconnect.exe": true, "upc_uplay.exe": true, "eabackgroundservice.exe": true, "origin.exe": true, "gogalaxy.exe": true, "galaxyclient.exe": true,
	"wallpaper32.exe": true, "wallpaper64.exe": true, "webwallpaper32.exe": true,
	"steam.exe": true, "steamwebhelper.exe": true, "epicgameslauncher.exe": true, "epicwebhelper.exe": true,
	"riotclientservices.exe": true, "riotclientux.exe": true, "riotclientuxrender.exe": true, "riotclientcrashhandler.exe": true,
	"leagueclient.exe": true, "leagueclientux.exe": true, "leagueclientuxrender.exe": true, "battle.net.exe": true,
	"agent.exe": true, "eadesktop.exe": true, "upc.exe": true, "unitycrashhandler64.exe": true, "crashreportclient.exe": true,
	"easyanticheat.exe": true, "vanguard.exe": true, "vgc.exe": true, "socialclubhelper.exe": true, "launcher.exe": true,
	"obs64.exe": true, "obs32.exe": true, // OBS Studio (anche quello di Steam, in steamapps\common\OBS Studio)
	// 3.3.1 (fin331-09): programmi d'appoggio che stanno nelle cartelle dei giochi: il nuovo launcher di Riot,
	// Lossless Scaling, Soundpad e SteamVR. Presi per giochi, rubavano il posto al gioco vero.
	"riot client.exe": true, "losslessscaling.exe": true, "soundpad.exe": true,
	"vrmonitor.exe": true, "vrserver.exe": true, "vrcompositor.exe": true, "vrdashboard.exe": true, "vrstartup.exe": true,
	// 3.3.3 (P25): programmi venduti su Steam che non sono giochi (stanno in steamapps\common).
	"vtube studio.exe": true, "blender.exe": true, "blender-launcher.exe": true, "fl64.exe": true, "fl.exe": true, "krita.exe": true,
	"aseprite.exe": true, "realitycapture.exe": true, "3dmark.exe": true, "3dmarkcpuprofile.exe": true, "3dmarkicf.exe": true,
	"substance 3d painter.exe": true, "houdinifx.exe": true, "spine.exe": true, "wallpaper_engine.exe": true,
	"rpg maker mz.exe": true, "rpgmv.exe": true, "unity hub.exe": true,
	"rtss.exe": true, "msiafterburner.exe": true, "obs-browser-page.exe": true,
}

var knownGameExe = map[string]bool{
	"minecraft.windows.exe": true, "forzahorizon5.exe": true, "forzahorizon4.exe": true, "halo infinite.exe": true,
	"robloxplayerbeta.exe": true, // 3.3.3 (P26)
}

var (
	gameMu      sync.Mutex
	gameActive  bool
	gameName    string
	gameMissing int
)

// gameTarget: la modalità che Tasso ha messo da solo all'apertura del gioco.
var gameTarget atomic.Value

// modoMano (giro 12, G12-02): durante la partita in corso l'utente ha scelto una modalità a mano
// (modoCambia): cambiando gioco la modalità gioco automatica non la toglie più da sola. Si azzera
// quando comincia una partita nuova.
var modoMano atomic.Bool

// modoManoSegna: una modalità scelta a mano (finestra, isola, menu dell'icona).
func modoManoSegna() { modoMano.Store(true) }

// gameResumeDone: al primo giro dopo l'avvio controllo se era rimasta in sospeso una partita
// (PC spento in gioco): in quel caso rimetto la modalità di prima.
var gameResumeDone atomic.Bool

func startGameWatcher() {
	// Poco dopo l'avvio cerco i giochi in sottofondo (senza copertine e senza toccare la finestra):
	// così riconosco i giochi della libreria anche se non apri la pagina Giochi.
	// Mai in Ufficio (i giochi non si vedono). Con Tasso partito ridotto a icona (Avvio con Windows)
	// aspetto che la finestra si veda: su un disco meccanico, 20 secondi dopo l'accesso, il disco è già
	// al 100%. Se però la libreria serve per riconoscere i giochi (modalità gioco automatica o Boost
	// automatico), la cerco al massimo dopo 3 minuti anche con la finestra chiusa.
	go func() {
		defer guard("extras.go:startGameWatcher libreria")
		time.Sleep(20 * time.Second)
		if officeMode() {
			return
		}
		cerca := func() {
			go func() {
				defer guard("extras.go:libreria in sottofondo")
				if !officeMode() {
					scanLibraryQuiet()
				}
			}()
		}
		if !quandoSiVede("libreria-giochi", cerca) {
			return
		}
		time.Sleep(3 * time.Minute)
		setMu.Lock()
		serve := settings.AutoGame && settings.Profile != "ufficio"
		setMu.Unlock()
		bMu.Lock()
		serve = serve || loadBoost().Auto
		bMu.Unlock()
		if serve {
			cerca()
		}
	}()
	go func() {
		defer guard("extras.go:230")
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		for range t.C {
			gameTick()
		}
	}()
}

func gameTick() {
	// 3.3.5: mentre una modalità sta cambiando (circa 5 secondi) settings.Mode è ancora quella vecchia: a fine
	// partita la scelta appena fatta si perdeva. E mentre Tasso si chiude, la modalità la rimette chiudiTasso.
	if modoInCorso() != "" || chiusuraPartita.Load() {
		return
	}
	setMu.Lock()
	on := settings.AutoGame && !settings.Paused && settings.Profile != "ufficio" // in Ufficio niente modalità gioco automatica
	forAll := autoGameForAll(&settings)
	prev := settings.Mode
	left := settings.ModeBeforeGame
	leftTgt := settings.GameTarget // 3.3.3 (RIC1): la modalità messa per la partita di prima
	setMu.Unlock()
	if !gameResumeDone.Swap(true) && left != "" && runningGame() == "" {
		endGameMode()
		return
	}
	if !on {
		// Automatico spento (o Tasso in pausa) a partita in corso: rimetto la modalità di prima.
		gameMu.Lock()
		wasActive := gameActive
		gameActive, gameMissing = false, 0
		gameMu.Unlock()
		if wasActive {
			endGameMode()
		}
		return
	}
	name := runningGame()
	gameMu.Lock()
	if name != "" {
		gameMissing = 0
		if gameActive && !strings.EqualFold(name, gameName) {
			// Hai cambiato gioco senza passare un minuto senza giochi: metto la modalità scelta per
			// il nuovo gioco. La modalità "di prima" resta quella di quando hai aperto il primo.
			gameName = name
			gameMu.Unlock()
			target, m := gameModeTarget(name)
			if m == "" {
				return // il nuovo gioco non ha una sua scelta: lascio quella che c'è
			}
			setMu.Lock()
			before := settings.ModeBeforeGame
			vecchio := settings.GameTarget
			setMu.Unlock()
			if t, _ := gameTarget.Load().(string); t != "" {
				vecchio = t
			}
			// giro 12 (G12-02): una modalità scelta a mano durante la partita (es. Silenziosa) non si toglie
			// da sola: si cambia solo se quella di adesso è ancora quella messa per la partita.
			if prev != target && !modipc.GiocoNuovoCambia(prev, target, vecchio, before, modoMano.Load()) {
				emit("onGameMode", map[string]interface{}{"active": true, "game": name, "mode": prev, "tua": true})
				return
			}
			if prev != target {
				back := before
				if back == "" { // il primo gioco non aveva cambiato niente: ricordo la modalità di adesso
					back = prev
					if _, ok := modeScripts[back]; !ok {
						back = "normale"
					}
				}
				partitaModo.Add(1) // 3.3.3: una partita nuova ha messo la sua modalità
				updateSettings(func(s *Settings) { s.ModeBeforeGame, s.GameTarget = back, target })
				segnaRimettiAlProssimoAccesso() // C1B-1-F
				gameTarget.Store(target)
				modoGiocoInCorso(target)
			}
			emit("onGameMode", map[string]interface{}{"active": true, "game": name, "mode": target})
			return
		}
		if !gameActive {
			gameActive, gameName = true, name
			gameMu.Unlock()
			modoMano.Store(false) // partita nuova: conta solo una scelta fatta da adesso
			// Modalità scelta per questo gioco (Potenza per ogni gioco o Regola con Tasso), altrimenti Gaming.
			target, m := gameModeTarget(name)
			// Con una scelta per questo gioco la metto sempre; senza, non abbasso FPS a Gaming, e non
			// cambio niente se la modalità automatica è accesa solo per i giochi con una loro potenza.
			if (m != "" && prev != target) || (m == "" && forAll && prev != "gaming" && prev != "fps") {
				// 3.3.3: se la modalità di prima della partita precedente non si è potuta rimettere (endGameMode
				// la tiene salvata), resta quella: prev adesso è ancora la modalità messa per il gioco.
				// 3.3.3 (RIC1): ma solo se prev è davvero ancora quella messa per il gioco; se nel frattempo
				// l'hai cambiata tu, la modalità da rimettere a fine partita è la tua (prev).
				back := ""
				if left != "" && modoDaRimettereDopoGioco(prev, leftTgt) {
					back = left
				}
				if back == "" {
					back = prev
					if _, ok := modeScripts[back]; !ok {
						back = "normale" // es. dopo "Rimetti com'era": non è una modalità da rimettere
					}
				}
				partitaModo.Add(1) // 3.3.3: una partita nuova ha messo la sua modalità
				updateSettings(func(s *Settings) { s.ModeBeforeGame, s.GameTarget = back, target })
				segnaRimettiAlProssimoAccesso() // C1B-1-F
				gameTarget.Store(target)
				modoGiocoInCorso(target)
			}
			overlayGameStarted()
			if m != "" || forAll { // senza una scelta per questo gioco non ho cambiato niente: niente avviso
				emit("onGameMode", map[string]interface{}{"active": true, "game": name, "mode": target})
			}
			return
		}
		gameMu.Unlock()
		return
	}
	if gameActive {
		gameMissing++
		if gameMissing >= 6 { // un minuto senza giochi aperti
			gameActive = false
			gameMu.Unlock()
			endGameMode()
			return
		}
	}
	gameMu.Unlock()
}

// gameModeTarget: la modalità da mettere per questo gioco e la scelta salvata per lui ("" = nessuna).
func gameModeTarget(name string) (target, m string) {
	target = "gaming"
	m = gameModeFor(name)
	if m == "fps" || m == "gaming" {
		target = m
	}
	if m == "max" { // Massima potenza: FPS competitivo
		target = "fps"
	}
	return target, m
}

// endGameMode rimette la modalità di prima, ma solo se nel frattempo non l'hai cambiata tu.
func endGameMode() {
	n := partitaModo.Load() // 3.3.3: letto prima delle impostazioni: se intanto parte un'altra partita, la sua modalità di prima non si cancella
	setMu.Lock()
	back := settings.ModeBeforeGame
	cur := settings.Mode
	saved := settings.GameTarget
	setMu.Unlock()
	restored := ""
	// 3.3.5: stai cambiando modalità a mano proprio adesso: vale la tua. Quella di prima resta salvata: serve
	// solo se la tua non riesce (la guarda la partita dopo, o la chiusura di Tasso).
	if back != "" && modoInCorso() == "" {
		t, _ := gameTarget.Load().(string)
		if t == "" {
			t = saved
		}
		gameTarget.Store("")
		// 3.3.3 (AZ8): una modalità scelta a mano durante la partita resta, anche se è Gaming (prima,
		// con FPS messa per il gioco e Gaming scelta da te, a fine partita tornava quella di prima)
		if modoDaRimettereDopoGioco(cur, t) && !(modoMano.Load() && cur != t) && boostTieneModo(back, cur) {
			// 3.3.5: il Boost è acceso: la modalità per giocare resta, e quella di prima la rimette lui spegnendosi
			updateSettings(func(s *Settings) {
				s.ModeBeforeGame = ""
				if cur == "gaming" {
					s.GameTarget = ""
				} // con FPS resta: il Boost riconosce così la modalità messa per la partita
			})
			segnaRimettiAlProssimoAccesso()
		} else if modoDaRimettereDopoGioco(cur, t) && !(modoMano.Load() && cur != t) {
			restored = back
			// 3.3.3: la modalità di prima si dimentica solo se rimetterla è riuscito (come
			// modalitaGiocoPerUscita). Se non riesce, resta salvata e si riprova chiudendo Tasso.
			// Conta in modoGiocoAvvii: chiudendo Tasso l'uscita aspetta che finisca (niente doppio setMode).
			modoGiocoAvvii.Add(1)
			go func() {
				defer modoGiocoAvvii.Add(-1)
				defer guard("extras.go:setModeBoost")
				if setModeBoost(back) {
					updateSettings(func(s *Settings) {
						if s.ModeBeforeGame == back && s.GameTarget == saved && partitaModo.Load() == n {
							s.ModeBeforeGame, s.GameTarget = "", ""
						}
					})
					rimettiAlProssimoAccesso() // C1B-1-F: niente più da rimettere -> via la voce RunOnce
				}
			}()
		} else {
			updateSettings(func(s *Settings) { s.ModeBeforeGame, s.GameTarget = "", "" })
			segnaRimettiAlProssimoAccesso() // C1B-1-F
		}
	}
	overlayGameEnded()
	gameMu.Lock()
	g := gameName
	gameMu.Unlock()
	emit("onGameMode", map[string]interface{}{"active": false, "game": g, "back": restored})
}

// segnaRimettiAlProssimoAccesso (3.3.3, C1B-1-F): la voce che fa ripartire Tasso al prossimo accesso
// si scrive quando la modalità gioco PARTE (non solo quando Windows si spegne bene o chiudi Tasso):
// se Tasso cade, salta la corrente o finisce la batteria in partita, al prossimo accesso Tasso
// riparte e rimette la modalità di prima. rimettiAlProssimoAccesso toglie la voce quando non resta
// niente da rimettere. In un filo a parte: scrive nel registro, non deve fermare il giro dei giochi.
func segnaRimettiAlProssimoAccesso() {
	go func() {
		defer guard("extras.go:rimettiAlProssimoAccesso")
		rimettiAlProssimoAccesso()
	}()
}

// modoDaRimettereDopoGioco: la modalità di adesso è ancora quella messa per il gioco (non l'hai
// cambiata tu nel frattempo), quindi va rimessa quella di prima.
func modoDaRimettereDopoGioco(cur, target string) bool {
	return cur == "gaming" || (target != "" && cur == target)
}

// modoGiocoAvvii: quante modalità per una partita (da gameTick) stanno ancora partendo. Chiudendo
// Tasso aspetto che finiscano: se no leggerei la modalità di prima e la nuova resterebbe dopo.
var modoGiocoAvvii atomic.Int32

// partitaModo (3.3.3): cresce ogni volta che una partita mette la sua modalità (gameTick). endGameMode
// cancella la modalità di prima solo se nel frattempo non è partita un'altra partita.
var partitaModo atomic.Int64

func modoGiocoInCorso(target string) {
	modoGiocoAvvii.Add(1)
	go func() {
		defer modoGiocoAvvii.Add(-1)
		defer guard("extras.go:modoGiocoInCorso")
		setModeOpt(target, onBattery()) // a batteria il piano energetico non cambia (come il Boost)
	}()
}

// aspettaModoGioco aspetta (al massimo max) che finiscano le modalità per una partita già partite.
func aspettaModoGioco(max time.Duration) {
	fine := time.Now().Add(max)
	for modoGiocoAvvii.Load() > 0 && time.Now().Before(fine) {
		time.Sleep(100 * time.Millisecond)
	}
}

// modalitaGiocoPerUscita: chiudendo Tasso a partita in corso, la modalità messa dalla modalità gioco
// automatica (piano energetico, notifiche in pausa, Modalità Gioco di Windows) torna com'era adesso:
// senza Tasso aperto nessuno la rimetterebbe a fine partita. Aspetta la fine (Tasso sta per chiudersi).
// Se non riesce, ModeBeforeGame resta e la rimette il prossimo avvio di Tasso.
// 3.3.3 (RIC1): false = la modalità di prima non si è potuta rimettere (Togli Tasso lo dice).
func modalitaGiocoPerUscita() bool {
	// correzioni-5 (gaming-B): setMode dura al massimo 2 minuti, più l'attesa della Modalità riunione (setModeOpt: al massimo 3)
	aspettaModoGioco(5*time.Minute + 30*time.Second)
	setMu.Lock()
	back, cur, saved := settings.ModeBeforeGame, settings.Mode, settings.GameTarget
	setMu.Unlock()
	if back == "" {
		return true
	}
	t, _ := gameTarget.Load().(string)
	if t == "" {
		t = saved
	}
	// 3.3.3 (AZ8): come endGameMode, una modalità scelta a mano durante la partita resta
	if modoDaRimettereDopoGioco(cur, t) && !(modoMano.Load() && cur != t) && !setModeBoost(back) {
		return false
	}
	updateSettings(func(s *Settings) { s.ModeBeforeGame, s.GameTarget = "", "" })
	gameTarget.Store("")
	return true
}

func setAutoGame(on bool) string {
	// BUG-C2-02: la risposta dice se settings.json si è salvato. In memoria la scelta resta (chi chiama è
	// il Boost automatico o il profilo gioco, già accesi in questa sessione: togliere qui la modalità
	// gioco automatica li farebbe lavorare a metà).
	if !updateSettings(func(s *Settings) { s.AutoGame, s.AutoGameTune = on, false }) {
		return trGo(msgSalvaImpossibile)
	}
	return "ok"
}

// gamePid: il processo del gioco aperto (serve al pannellino per sapere se il gioco è davanti).
var gamePid atomic.Uint32

// runningGame restituisce il nome del gioco aperto, oppure "".
// 3.3.1 (fin331-07 C1): lo chiedono 4-5 giri diversi (isola, modalità gioco, Boost, guardia di
// Ottimizza, temperatura): la risposta vale 3 secondi, così in partita il lavoro si fa una volta sola.
func runningGame() string {
	rgMu.Lock()
	defer rgMu.Unlock()
	if !rgQuando.IsZero() && time.Since(rgQuando) < 3*time.Second {
		if rgNome != "" {
			gamePid.Store(rgPid)
		}
		return rgNome
	}
	rgNome, rgPid = runningGameOra()
	rgQuando = time.Now()
	if rgNome != "" {
		gamePid.Store(rgPid)
	}
	return rgNome
}

var (
	rgMu     sync.Mutex
	rgNome   string
	rgPid    uint32
	rgQuando time.Time
)

// sceltaGioco (3.3.1, fin331-09): fra i programmi presi per giochi sceglie quello in primo piano;
// se nessuno è davanti, quello già scelto prima (il gioco non "salta" da un programma all'altro);
// altrimenti il primo trovato. Restituisce l'indice in pids, o -1 se pids è vuoto.
func sceltaGioco(pids []uint32, davanti, prima uint32) int {
	if len(pids) == 0 {
		return -1
	}
	for _, want := range []uint32{davanti, prima} {
		if want == 0 {
			continue
		}
		for i, p := range pids {
			if p == want {
				return i
			}
		}
	}
	return 0
}

// runningGameOra: il controllo vero, senza la memoria di 3 secondi.
func runningGameOra() (string, uint32) {
	return trovaGioco(pidsWithBigWindow())
}

// trovaGioco: fra i processi con una finestra (withWin) quello che è un gioco (stessa lista e regole
// di sempre: cartelle dei giochi, libreria di Tasso, notGameExe).
func trovaGioco(withWin map[uint32]bool) (string, uint32) {
	if len(withWin) == 0 {
		return "", 0
	}
	libDirs, libExes := libraryGamePaths()
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return "", 0
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	var pids []uint32
	var nomi []string
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		exe := strings.ToLower(windows.UTF16ToString(pe.ExeFile[:]))
		if notGameExe[exe] || !strings.HasSuffix(exe, ".exe") || !withWin[pe.ProcessID] {
			continue
		}
		path := strings.ToLower(processPath(pe.ProcessID))
		if path == "" {
			continue
		}
		if isGamePath(path, exe, libDirs, libExes) {
			pids = append(pids, pe.ProcessID)
			nomi = append(nomi, senzaExe(windows.UTF16ToString(pe.ExeFile[:])))
		}
	}
	i := sceltaGioco(pids, foregroundPid(), gamePid.Load())
	if i < 0 {
		return "", 0
	}
	return nomi[i], pids[i]
}

// giocoAlClic (3.3.2, Test Boost con LoL): il gioco aperto quando premi un pulsante in Tasso. Come
// runningGame, ma vale anche un gioco con la finestra ridotta a icona o nascosta (schermo intero
// esclusivo lasciato con Alt+Tab: in quel momento davanti c'è Tasso). Non tocca la memoria di
// runningGame: per il resto di Tasso un gioco nascosto non è "aperto".
func giocoAlClic() string {
	if g := runningGame(); g != "" {
		return g
	}
	_, ridotti := pidsWithWindows(aspettagioco.MinW, aspettagioco.MinH)
	r, _ := trovaGioco(ridotti)
	return aspettagioco.AlClic("", r)
}

// giocoDavanti: il gioco in primo piano adesso (stesse regole di runningGame), "" se davanti c'è
// altro (Tasso, il desktop, un browser...). Se lo trova, runningGame lo ricorda subito (anche il
// numero del processo, per il pannellino e PresentMon).
// giro 10 (G10-06): conta solo se la finestra davanti è grande e non ridotta a icona
// (aspettagioco.DavantiGrande, la regola della finestra grande di runningGame): una finestrella di un
// programma d'appoggio nella cartella del gioco non fa partire la misura sul programma sbagliato.
func giocoDavanti() string {
	pid, f := finestraDavanti()
	if pid == 0 || pid == uint32(os.Getpid()) || !aspettagioco.DavantiGrande(f) {
		return ""
	}
	orig := processPath(pid)
	path := strings.ToLower(orig)
	exe := strings.ToLower(filepath.Base(path))
	if path == "" || notGameExe[exe] || !strings.HasSuffix(exe, ".exe") {
		return ""
	}
	libDirs, libExes := libraryGamePaths()
	if !isGamePath(path, exe, libDirs, libExes) {
		return ""
	}
	nome := strings.TrimSuffix(filepath.Base(orig), filepath.Ext(orig))
	rgMu.Lock()
	rgNome, rgPid, rgQuando = nome, pid, time.Now()
	rgMu.Unlock()
	gamePid.Store(pid)
	return nome
}

// aspettaGiocoDavanti: se il gioco non è già davanti, dice (manda) "Torna nel gioco: lo aspetto per
// 20 secondi" e lo cerca ogni secondo. Restituisce il gioco davanti, o "" se non è tornato in tempo
// (o se fermo dice di smettere). Va chiamata fuori dai lucchetti.
func aspettaGiocoDavanti(manda func(string), fermo func() bool) string {
	g := giocoDavanti()
	if !aspettagioco.DaAspettare(g) {
		return g
	}
	if manda != nil {
		manda(aspettagioco.MsgAspetto)
	}
	aspettagioco.Aspetta(aspettagioco.Secondi*time.Second, aspettagioco.Passo, func() bool {
		g = giocoDavanti()
		return g != ""
	}, fermo, time.Sleep)
	return g
}

// isGamePath: il programma (percorso e nome in minuscolo) è un gioco? Sì se sta in una cartella
// tipica dei giochi, oppure nella cartella di un gioco della libreria di Tasso (Battle.net in
// Program Files, C:\Games, GOG, giochi aggiunti a mano...). Mai nelle cartelle di servizio.
func isGamePath(path, exe string, libDirs []string, libExes map[string]bool) bool {
	for _, nd := range notGameDirs {
		if strings.Contains(path, nd) {
			return false
		}
	}
	if libExes[path] {
		return true
	}
	// 3.3.3 (P25): i giochi che hai NASCOSTO non contano più come giochi (Blender, Krita, 3DMark in
	// steamapps\common...): prima "Nascondi" li toglieva solo dalla libreria. Programma esatto
	// (libExes[path] == false) o cartella segnata con "!" da libraryGamePaths.
	if v, ok := libExes[path]; ok && !v {
		return false
	}
	for _, d := range libDirs {
		if strings.HasPrefix(d, "!") && strings.HasPrefix(path, d[1:]) {
			return false
		}
	}
	for _, d := range libDirs {
		if !strings.HasPrefix(d, "!") && strings.HasPrefix(path, d) {
			return true
		}
	}
	for _, d := range gameDirs {
		if strings.Contains(path, d) {
			return !gameDirsSoloNoti[d] || knownGameExe[exe]
		}
	}
	return false
}

// libraryGamePaths: le cartelle (in minuscolo, con \ finale) e i programmi dei giochi della
// libreria. Le cartelle troppo larghe (Desktop, Download, Program Files...) non contano: lì
// conta solo il programma esatto del gioco. Per i giochi aggiunti a mano conta sempre e solo il
// programma esatto: la loro cartella può contenere altri programmi normali.
// 3.3.3 (P25): anche i giochi NASCOSTI, segnati così: programma con valore false, cartella con "!"
// davanti. isGamePath li guarda per primi e risponde "non è un gioco". Chi passa solo i due valori
// a isGamePath (main.go, vault_compila.go) non deve cambiare niente.
func libraryGamePaths() ([]string, map[string]bool) {
	var dirs []string
	exes := map[string]bool{}
	libMu.Lock()
	defer libMu.Unlock()
	for _, g := range library {
		if g.Hidden {
			if g.exe != "" {
				if k := strings.ToLower(filepath.Clean(g.exe)); !exes[k] {
					exes[k] = false
				}
			}
			if g.dir != "" && !strings.HasPrefix(g.ID, "man:") {
				d := strings.ToLower(strings.TrimRight(filepath.Clean(g.dir), `\`))
				if len(d) > 3 && filepath.IsAbs(d) && !isBroadDir(d) {
					dirs = append(dirs, "!"+d+`\`)
				}
			}
			continue
		}
		if g.exe != "" && !notGameExe[strings.ToLower(filepath.Base(g.exe))] {
			exes[strings.ToLower(filepath.Clean(g.exe))] = true
		}
		if g.dir == "" || strings.HasPrefix(g.ID, "man:") {
			continue
		}
		d := strings.ToLower(strings.TrimRight(filepath.Clean(g.dir), `\`))
		if len(d) <= 3 || !filepath.IsAbs(d) || isBroadDir(d) {
			continue
		}
		dirs = append(dirs, d+`\`)
	}
	return dirs, exes
}

func processPath(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

var (
	pEnumWindows       = user32.NewProc("EnumWindows")
	pGetWindowPid      = user32.NewProc("GetWindowThreadProcessId")
	pIsWindowVisible   = user32.NewProc("IsWindowVisible")
	pIsIconic          = user32.NewProc("IsIconic")
	pGetWindowRect     = user32.NewProc("GetWindowRect")
	enumMu             sync.Mutex
	enumPids           map[uint32]bool
	enumMinW, enumMinH int32
	enumCallback       = windows.NewCallback(enumWinProc)
)

type rect struct{ Left, Top, Right, Bottom int32 }

// enumRidotti: i processi con una finestra solo ridotta a icona o nascosta ma grande (per il clic
// sui pulsanti che vogliono il gioco aperto, aspettagioco.Conta). Sotto enumMu, come enumPids.
var enumRidotti map[uint32]bool

// finestraDi: visibile, ridotta a icona e misure di una finestra (per aspettagioco.Conta).
func finestraDi(hwnd uintptr) aspettagioco.Finestra {
	var f aspettagioco.Finestra
	v, _, _ := pIsWindowVisible.Call(hwnd)
	ic, _, _ := pIsIconic.Call(hwnd)
	f.Visibile, f.Icona = v != 0, ic != 0
	// Gioco ridotto a icona (sei andato su Chrome un attimo): conta lo stesso come aperto.
	if !f.Icona {
		var r rect
		pGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
		f.W, f.H = r.Right-r.Left, r.Bottom-r.Top
	}
	return f
}

// finestraDavanti (giro 10, G10-06): la finestra in primo piano adesso e il suo processo (0 = nessuna).
func finestraDavanti() (uint32, aspettagioco.Finestra) {
	h, _, _ := pForegroundWin.Call()
	if h == 0 {
		return 0, aspettagioco.Finestra{}
	}
	var pid uint32
	pGetWindowPid.Call(h, uintptr(unsafe.Pointer(&pid)))
	return pid, finestraDi(h)
}

func enumWinProc(hwnd uintptr, _ uintptr) uintptr {
	f := finestraDi(hwnd)
	grande, ridotta := aspettagioco.Conta(f, enumMinW, enumMinH)
	if !grande && !ridotta {
		return 1
	}
	var pid uint32
	pGetWindowPid.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return 1
	}
	if grande {
		enumPids[pid] = true
	} else {
		enumRidotti[pid] = true
	}
	return 1
}

// pidsWithBigWindow: i processi che hanno una finestra visibile grande (un gioco ce l'ha,
// i servizi e gli helper in background no).
func pidsWithBigWindow() map[uint32]bool { return pidsWithWindow(aspettagioco.MinW, aspettagioco.MinH) }

func pidsWithWindow(minW, minH int32) map[uint32]bool {
	g, _ := pidsWithWindows(minW, minH)
	return g
}

// pidsWithWindows: come pidsWithWindow, più i processi con una finestra solo ridotta a icona o
// nascosta ma grande (ridotti; un processo con una finestra grande non c'è anche lì).
func pidsWithWindows(minW, minH int32) (grandi, ridotti map[uint32]bool) {
	enumMu.Lock()
	defer enumMu.Unlock()
	enumPids, enumRidotti = map[uint32]bool{}, map[uint32]bool{}
	enumMinW, enumMinH = minW, minH
	pEnumWindows.Call(enumCallback, 0)
	for p := range enumPids {
		delete(enumRidotti, p)
	}
	return enumPids, enumRidotti
}

// togliWifiVecchi: le cartelle tasso_wifi_* lasciate da un'esportazione interrotta delle versioni
// vecchie (dentro c'erano le password in chiaro). Si tolgono senza seguire collegamenti.
func togliWifiVecchi() {
	dirs := []string{os.Getenv("TEMP"), filepath.Join(cartellaTasso(), "lavoro"), filepath.Join(appDir, "scripts")}
	if lad := os.Getenv("LOCALAPPDATA"); lad != "" {
		dirs = append(dirs, filepath.Join(lad, "Temp"))
	}
	for _, d := range dirs {
		if d == "" {
			continue
		}
		l, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range l {
			if !strings.HasPrefix(strings.ToLower(e.Name()), "tasso_wifi_") {
				continue
			}
			p := filepath.Join(d, e.Name())
			if fi, err := os.Lstat(p); err == nil && fi.IsDir() && fi.Mode()&os.ModeSymlink == 0 {
				togliSicuro(p, true)
			}
		}
	}
}
