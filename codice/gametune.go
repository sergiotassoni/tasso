package main

// "Regola con Tasso": per ogni gioco Tasso capisce che tipo di gioco è (sparatutto/competitivo,
// grafico/avventura, oppure "prestazionale" cioè simulazione, strategia, sopravvivenza) e quanto è
// potente il PC, poi consiglia la grafica e applica da solo quello che può applicare in modo sicuro:
//   - scheda video ad alte prestazioni e "ottimizzazioni per i giochi in finestra" (impostazioni di Windows)
//   - modalità del PC (Gaming o FPS) che parte da sola quando apri quel gioco
//   - qualità grafica, VSync e limite FPS dentro il gioco, solo per i giochi Unreal Engine (file di
//     impostazioni GameUserSettings.ini, con copia di sicurezza)
//   - facoltativi: priorità alta del processore, ottimizzazioni a schermo intero spente
// Anti-Lag, Radeon Boost, Enhanced Sync / Reflex si impostano nel pannello del driver: AMD e NVIDIA non
// permettono ad altri programmi di cambiarli, quindi Tasso dice esattamente cosa mettere e apre il pannello.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	"unsafe"

	"tasso/traduce"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

type GameTune struct {
	Name    string            `json:"name,omitempty"`
	Preset  string            `json:"preset"`
	Opts    tuneOpts          `json:"opts"`
	Exes    []string          `json:"exes"`
	Prev    map[string]string `json:"prev,omitempty"` // valori di prima, per "Annulla regolazione"
	Ini     string            `json:"ini,omitempty"`
	Applied string            `json:"applied"`
}

type tuneOpts struct {
	GpuHigh  bool   `json:"gpuHigh"`
	Mode     string `json:"mode"` // "gaming", "fps" o "" (nessuna)
	InGame   bool   `json:"inGame"`
	Quality  int    `json:"quality"` // 0 basso, 1 medio, 2 alto, 3 ultra
	VSync    bool   `json:"vsync"`
	FPSCap   int    `json:"fpsCap"` // 0 = nessun limite
	Priority bool   `json:"priority"`
	NoFSO    bool   `json:"noFso"`
}

var qualityNames = []string{"Basso", "Medio", "Alto", "Ultra"}

// ---------------- Tipo di gioco ----------------

var gameKinds = []struct {
	kind  string
	names []string
}{
	{"competitivo", []string{"valorant", "league of legends", "counter-strike", "cs2", "apex legends", "fortnite", "overwatch", "call of duty", "warzone", "rainbow six", "pubg", "rocket league", "arc raiders", "marvel rivals", "the finals", "dota", "deadlock", "battlefield", "escape from tarkov", "hunt: showdown", "delta force", "splitgate", "team fortress", "2xko", "street fighter", "tekken", "mortal kombat", "rust", "dead by daylight", "xdefiant", "halo infinite", "paladins", "smite", "brawlhalla", "war thunder", "world of tanks"}},
	{"grafico", []string{"cyberpunk", "red dead", "no man's sky", "subnautica", "elden ring", "starfield", "hogwarts", "witcher", "baldur", "god of war", "horizon", "spider-man", "alan wake", "black myth", "assassin's creed", "forza horizon", "flight simulator", "stalker", "s.t.a.l.k.e.r", "dragon's dogma", "final fantasy", "resident evil", "the last of us", "ghost of tsushima", "monster hunter", "indiana jones", "kingdom come", "avowed", "death stranding", "hellblade", "metro exodus", "dying light", "atomic heart", "lies of p", "star wars", "ark: survival ascended", "mafia", "silent hill", "doom", "clair obscur"}},
	{"prestazionale", []string{"palworld", "fishing planet", "liar's bar", "minecraft", "valheim", "satisfactory", "factorio", "cities: skylines", "euro truck", "american truck", "farming simulator", "the sims", "stardew", "terraria", "civilization", "total war", "age of empires", "hearts of iron", "stellaris", "rimworld", "7 days to die", "the forest", "sons of the forest", "grounded", "enshrouded", "raft", "phasmophobia", "lethal company", "among us", "fall guys", "sea of thieves", "genshin", "honkai", "wuthering waves", "legends of runeterra", "hearthstone", "teamfight tactics"}},
}

var kindLabel = map[string]string{
	"competitivo":   "Sparatutto / competitivo",
	"grafico":       "Grafico / avventura",
	"prestazionale": "Prestazionale: simulazione, sopravvivenza, strategia",
}

// kindUnknownLabel: gioco che Tasso non riconosce. Usa la regolazione "prestazionale", che nei
// pulsanti si chiama "Bilanciato": stesso nome, così la scritta e il pulsante "Automatico (Bilanciato)" tornano.
const kindUnknownLabel = "Bilanciato, tipo non riconosciuto"

// steamGenreIT: i generi più comuni del negozio di Steam (che li dà in inglese) detti in italiano.
// Quelli che non sono qui non si mostrano a chi usa Tasso in italiano.
var steamGenreIT = map[string]string{
	"action":                "azione",
	"adventure":             "avventura",
	"casual":                "casual",
	"indie":                 "indie",
	"massively multiplayer": "multigiocatore di massa",
	"racing":                "corse",
	"rpg":                   "gioco di ruolo",
	"simulation":            "simulazione",
	"sports":                "sport",
	"strategy":              "strategia",
	"early access":          "accesso anticipato",
	"free to play":          "gratuito",
}

// steamGenreAltre (pacco-13): gli stessi generi in tedesco, spagnolo e francese. Prima in queste lingue
// uscivano i nomi di Steam in inglese minuscolo dentro una frase tradotta ("aus dem Steam-Shop: strategy").
// Restano qui e non nei .json: le chiavi lunghe della sezione "go" diventano pezzi che si sostituiscono
// anche dentro altre parole.
var steamGenreAltre = map[string]map[string]string{
	"de": {"action": "Action", "adventure": "Abenteuer", "casual": "Casual", "indie": "Indie", "massively multiplayer": "MMO",
		"racing": "Rennspiel", "rpg": "Rollenspiel", "simulation": "Simulation", "sports": "Sport", "strategy": "Strategie",
		"early access": "Early Access", "free to play": "Free-to-Play"},
	"es": {"action": "acción", "adventure": "aventura", "casual": "casual", "indie": "indie", "massively multiplayer": "multijugador masivo",
		"racing": "carreras", "rpg": "rol", "simulation": "simulación", "sports": "deportes", "strategy": "estrategia",
		"early access": "acceso anticipado", "free to play": "gratuito"},
	"fr": {"action": "action", "adventure": "aventure", "casual": "occasionnel", "indie": "indépendant", "massively multiplayer": "multijoueur massif",
		"racing": "course", "rpg": "jeu de rôle", "simulation": "simulation", "sports": "sport", "strategy": "stratégie",
		"early access": "accès anticipé", "free to play": "gratuit"},
}

// steamGenresShown: i generi di Steam da mostrare, nella lingua di Tasso.
func steamGenresShown(genres []string) string {
	return steamGenresIn(curLang(), genres)
}

// steamGenresIn: in italiano, tedesco, spagnolo e francese solo i generi della tabella (gli altri non si
// mostrano, come prima in italiano); in inglese i nomi di Steam così come arrivano.
func steamGenresIn(lang string, genres []string) string {
	tab := steamGenreAltre[lang]
	if lang == "it" {
		tab = steamGenreIT
	}
	var out []string
	for _, g := range genres {
		if tab == nil {
			out = append(out, g)
		} else if x, ok := tab[g]; ok {
			out = append(out, x)
		}
	}
	return strings.Join(out, ", ")
}

func steamGenres(appid string) (genres, cats []string) {
	client := clientInternet(6 * time.Second)
	resp, err := client.Get("https://store.steampowered.com/api/appdetails?appids=" + appid + "&filters=genres,categories&l=english")
	if err != nil {
		return nil, nil
	}
	defer resp.Body.Close()
	var m map[string]struct {
		Success bool `json:"success"`
		Data    struct {
			Genres     []struct{ Description string } `json:"genres"`
			Categories []struct{ Description string } `json:"categories"`
		} `json:"data"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&m) != nil {
		return nil, nil
	}
	d := m[appid].Data
	for _, g := range d.Genres {
		genres = append(genres, strings.ToLower(g.Description))
	}
	for _, c := range d.Categories {
		cats = append(cats, strings.ToLower(c.Description))
	}
	return
}

// nomeHaParola: p compare in n come parola intera (prima e dopo niente lettere né cifre).
func nomeHaParola(n, p string) bool {
	if p == "" {
		return false
	}
	for i := 0; i < len(n); {
		k := strings.Index(n[i:], p)
		if k < 0 {
			return false
		}
		a, z := i+k, i+k+len(p)
		r1, _ := utf8.DecodeLastRuneInString(n[:a])
		r2, _ := utf8.DecodeRuneInString(n[z:])
		ok1 := a == 0 || !(unicode.IsLetter(r1) || unicode.IsDigit(r1))
		ok2 := z == len(n) || !(unicode.IsLetter(r2) || unicode.IsDigit(r2))
		if ok1 && ok2 {
			return true
		}
		i = a + 1
	}
	return false
}

func gameKind(g gameEntry) (string, string) {
	n := strings.ToLower(g.Name)
	for _, k := range gameKinds {
		for _, name := range k.names {
			if nomeHaParola(n, name) { // 3.3.3 (G3-5): parola intera ("Trust No One" non è Rust)
				return k.kind, "Tasso conosce questo gioco"
			}
		}
	}
	if strings.HasPrefix(g.ID, "steam:") {
		genres, cats := steamGenres(strings.TrimPrefix(g.ID, "steam:"))
		has := func(list []string, s string) bool {
			for _, x := range list {
				if strings.Contains(x, s) {
					return true
				}
			}
			return false
		}
		switch {
		case has(cats, "pvp") && (has(genres, "action") || has(genres, "sports") || has(genres, "racing")):
			return "competitivo", "dal negozio di Steam: azione con sfide online contro altri giocatori"
		case (has(genres, "rpg") || has(genres, "adventure")) && !has(genres, "indie") && !has(genres, "casual"):
			return "grafico", "dal negozio di Steam: avventura / gioco di ruolo"
		case len(genres) > 0:
			if list := steamGenresShown(genres); list != "" {
				return "prestazionale", "dal negozio di Steam: " + list
			}
			return "prestazionale", "dal negozio di Steam"
		}
	}
	return "prestazionale", "" // tipo non riconosciuto: vedi kindUnknownLabel
}

// ---------------- Potenza del PC ----------------

var (
	rtxRe   = regexp.MustCompile(`(?i)rtx\s*(\d{2})(\d{2})`)
	gtxRe   = regexp.MustCompile(`(?i)gtx\s*(\d{3,4})`)
	radeRe  = regexp.MustCompile(`(?i)rx\s*(\d{4})`)
	radeOld = regexp.MustCompile(`(?i)rx\s*(\d{3})\b`)
	arcRe   = regexp.MustCompile(`(?i)arc(\(tm\))?\s*[ab]\d{3}`)
)

// gpuTier: 0 base, 1 media, 2 alta, 3 top.
func gpuTier(name string) int {
	if m := rtxRe.FindStringSubmatch(name); m != nil {
		gen, _ := strconv.Atoi(m[1])
		model, _ := strconv.Atoi(m[2])
		switch {
		case model >= 80:
			return 3
		case model == 70:
			if gen >= 40 {
				return 3
			}
			return 2
		case model == 60:
			if gen >= 30 {
				return 2
			}
			return 1
		default:
			return 1
		}
	}
	if m := gtxRe.FindStringSubmatch(name); m != nil {
		n, _ := strconv.Atoi(m[1])
		if n >= 1650 || n == 1070 || n == 1080 {
			return 1
		}
		return 0
	}
	if m := radeRe.FindStringSubmatch(name); m != nil {
		n, _ := strconv.Atoi(m[1])
		gen, model := n/1000, (n/100)%10
		switch gen {
		case 9: // RX 9070 / 9060: il modello è la terza cifra
			model = (n / 10) % 10
			if model >= 7 {
				return 3
			}
			return 2
		case 7:
			if model >= 9 {
				return 3
			}
			if model >= 7 {
				return 2
			}
			return 1
		case 6:
			if model >= 7 {
				return 2
			}
			if model == 6 {
				return 1
			}
			return 0
		case 5:
			if model >= 7 {
				return 1
			}
			return 0
		}
		return 1
	}
	if radeOld.MatchString(name) {
		return 0
	}
	if arcRe.MatchString(name) {
		return 1
	}
	return 0 // integrate (Intel UHD/Iris, Radeon Graphics) o sconosciute
}

var tierLabel = []string{"base", "media", "alta", "top"}

// screenHzNow: la frequenza dello schermo PIÙ VELOCE acceso adesso, 0 se non si sa.
// 3.3.3 (C1B-3): prima prendeva lo schermo principale. Con un portatile a 60 Hz e un monitor da gioco
// a 144 Hz, "Regola con Tasso" scriveva nel gioco "limite 60 FPS": meno FPS per colpa di Tasso. Un
// limite troppo alto non toglie niente, uno troppo basso sì: per il limite conta il più veloce.
// Gli Hz della scheda video in hwCache si leggono una volta sola: se nel frattempo hai cambiato
// schermo o frequenza, il limite FPS consigliato sarebbe sbagliato.
func screenHzNow() int {
	hz := 0
	for _, sc := range screens() {
		if sc.Hz > hz {
			hz = sc.Hz
		}
	}
	if hz <= 1 { // 0 o 1 = "frequenza predefinita dell'hardware": non si sa
		return 0
	}
	return hz
}

// hzMisuratoGioco (3.3.3, C1B-3): la frequenza dello schermo dove il gioco girava davvero, dall'ultima
// misura FPS di quel gioco (0 se non c'è).
func hzMisuratoGioco(nome string) int {
	k := strings.ToLower(strings.TrimSpace(nome))
	if k == "" {
		return 0
	}
	bMu.Lock()
	defer bMu.Unlock()
	list := loadBoost().History[k]
	for i := len(list) - 1; i >= 0; i-- {
		if list[i] != nil && list[i].Hz > 1 {
			return list[i].Hz
		}
	}
	return 0
}

// hzPerLimite: il più alto tra lo schermo più veloce e quello misurato col gioco (mai un limite
// più basso di quello che lo schermo del gioco può mostrare).
func hzPerLimite(hzSchermi, hzGioco int) int {
	if hzGioco > hzSchermi {
		return hzGioco
	}
	return hzSchermi
}

// limiteFPS (3.3.3, C1A-10): con G-Sync/FreeSync il limite va qualche FPS SOTTO gli Hz, così la
// sincronizzazione variabile resta sempre attiva (niente scatti). Fino a 60 Hz resta uguale agli Hz.
func limiteFPS(hz int) int {
	if hz > 60 {
		return hz - 3
	}
	return hz
}

// fraseVRR (3.3.3, C1A-10): una frase sola per V-Sync e G-Sync/FreeSync, uguale in "Regola con Tasso"
// e nel Controllo FPS (prima si contraddicevano: Fast Sync / Enhanced Sync da una parte, V-Sync nel
// pannello dall'altra).
const fraseVRR = "Con G-Sync o FreeSync: V-Sync acceso nel pannello della scheda video, spento nel gioco, limite FPS 3 sotto gli Hz dello schermo"

func pcTier() (int, string, int) {
	hwOnce.Do(loadHwCache)
	gpu := ""
	hz := screenHzNow()
	cacheHz := 0
	for _, g := range hwCache.GPUs {
		if gpu == "" || gpuTier(g.Name) > gpuTier(gpu) {
			gpu = g.Name
		}
		if g.Hz > cacheHz {
			cacheHz = g.Hz
		}
	}
	if hz == 0 {
		hz = cacheHz
	}
	t := gpuTier(gpu)
	// La RAM montata (somma dei banchi, già letta per il Voto del PC) se c'è; se no quella che Windows
	// vede, arrotondata (prima troncata e +1: 16 GB visti esatti diventavano "17 GB", e con la scheda
	// video integrata che ne prende 2 un PC da 16 GB era "poca RAM").
	ramGB, montata := 0, false
	infoMu.Lock()
	if infoSalv != nil && infoSalv.RAMGB > 0 {
		ramGB, montata = int(math.Round(infoSalv.RAMGB)), true
	}
	infoMu.Unlock()
	if !montata {
		ramGB = int(math.Round(float64(hwCache.RAM.Total) / (1 << 30)))
	}
	why := strings.TrimSpace(shortName(gpu))
	if why == "" {
		why = "scheda video non riconosciuta"
	}
	if ramGB > 0 {
		why += fmt.Sprintf(", %d GB di RAM", ramGB)
		if ((montata && ramGB < 16) || (!montata && ramGB < 14)) && t > 0 {
			t-- // poca RAM: un gradino sotto
			why += ", poca RAM: un gradino sotto"
		}
	}
	return t, why, hz
}

// ---------------- Consigli ----------------

type tuneRec struct {
	Preset   string     `json:"preset"`
	Label    string     `json:"label"`
	Opts     tuneOpts   `json:"opts"`
	Graphics [][]string `json:"graphics"` // righe "voce", "valore"
	Driver   [][]string `json:"driver"`
}

func recommend(preset string, tier, hz int, vendor string) tuneRec {
	r := tuneRec{Preset: preset}
	if hz < 50 {
		hz = 60
	}
	up := []string{"Prestazioni", "Bilanciato", "Qualità", "Qualità (o nativa)"}
	limiteTxt := strconv.Itoa(limiteFPS(hz)) + " (3 sotto i " + strconv.Itoa(hz) + " Hz del monitor più veloce: niente lavoro sprecato, PC più fresco)"
	if limiteFPS(hz) == hz {
		limiteTxt = strconv.Itoa(hz) + " (come il monitor: niente lavoro sprecato, PC più fresco)"
	}
	switch preset {
	case "competitivo":
		r.Label = "Competitivo: più fluido e meno ritardo, dipende dal gioco"
		q := []int{0, 0, 1, 1}[tier]
		r.Opts = tuneOpts{GpuHigh: true, Mode: "fps", InGame: true, Quality: q, VSync: false, FPSCap: 0}
		upTxt := "spento (risoluzione nativa)"
		if tier <= 1 {
			upTxt = "FSR / DLSS / XeSS " + up[tier+1]
		}
		r.Graphics = [][]string{
			{"Qualità generale", qualityNames[q] + " (texture pure alte se hai VRAM)"},
			{"Ombre, nebbia, effetti, erba", "Basso: si vede meglio il nemico"},
			{"Upscaling", upTxt},
			{"VSync", "Spento"},
			{"Limite FPS", "Nessuno (o il doppio dei " + strconv.Itoa(hz) + " Hz del monitor)"},
			{"Sfocatura movimento", "Spenta"},
			{"Modalità finestra", "Schermo intero"},
		}
	case "grafico":
		r.Label = "Qualità: il gioco più bello possibile, fluido"
		q := []int{0, 1, 2, 3}[tier]
		r.Opts = tuneOpts{GpuHigh: true, Mode: "gaming", InGame: true, Quality: q, VSync: false, FPSCap: limiteFPS(hz)}
		r.Graphics = [][]string{
			{"Qualità generale", qualityNames[q]},
			{"Upscaling", "FSR / DLSS / XeSS " + up[tier]},
			{"VSync", fraseVRR + " (se il monitor non li ha: VSync acceso nel gioco)"},
			{"Limite FPS", limiteTxt},
			{"Ray tracing", map[int]string{0: "Spento", 1: "Spento", 2: "Basso o spento", 3: "Medio/Alto"}[tier]},
			{"Generazione di fotogrammi", "Solo se fai già almeno 60 FPS"},
		}
	default:
		preset = "prestazionale"
		r.Preset = preset
		r.Label = "Bilanciato: stabile e senza scatti"
		q := []int{0, 1, 2, 2}[tier]
		r.Opts = tuneOpts{GpuHigh: true, Mode: "gaming", InGame: true, Quality: q, VSync: false, FPSCap: limiteFPS(hz)}
		upTxt := "spento (risoluzione nativa)"
		if tier <= 1 {
			upTxt = "FSR / DLSS / XeSS " + up[tier+1]
		}
		r.Graphics = [][]string{
			{"Qualità generale", qualityNames[q]},
			{"Distanza visiva", "Media: è quella che pesa di più nei mondi grandi"},
			{"Upscaling", upTxt},
			{"VSync", fraseVRR},
			{"Limite FPS", limiteTxt},
		}
	}
	comp := preset == "competitivo"
	yes := func(b bool) string {
		if b {
			return "Attivo"
		}
		return "Spento"
	}
	switch {
	case strings.Contains(vendor, "amd") || strings.Contains(vendor, "radeon"):
		r.Driver = [][]string{
			{"Radeon Anti-Lag", yes(comp)},
			{"Radeon Boost", yes(comp && tier <= 1)},
			{"Radeon Chill", "Spento"},
			{"Attendi sincronizzazione verticale", map[bool]string{true: "Spento, a meno che l'applicazione non lo specifichi", false: "Sempre attivo con FreeSync (nel gioco spento); senza FreeSync: spento, a meno che l'applicazione non lo specifichi"}[comp]},
			{"AMD FreeSync", "Attivo (se il monitor lo supporta)"},
			{"Radeon Super Resolution", yes(tier == 0 && !comp)},
		}
	case strings.Contains(vendor, "nvidia") || strings.Contains(vendor, "geforce"):
		low := "Attiva"
		if comp {
			low = "Ultra (o NVIDIA Reflex Attivo + Boost nel gioco)"
		}
		r.Driver = [][]string{
			{"Modalità bassa latenza", low},
			{"Sincronizzazione verticale", map[bool]string{true: "Disattivata", false: "Attivata con G-SYNC (nel gioco spenta); senza G-SYNC: Disattivata"}[comp]},
			{"G-SYNC", "Attivo (se il monitor lo supporta)"},
			{"Modalità di gestione energia", "Preferisci prestazioni massime"},
		}
	default:
		r.Driver = [][]string{{"Pannello della scheda video", "Bassa latenza attiva, VSync spento, sincronizzazione adattiva attiva"}}
	}
	return r
}

// ---------------- Programmi del gioco e file di impostazioni ----------------

// Programmi da saltare sempre: installatori e programmi di servizio, riconosciuti dall'INIZIO del
// nome (o dal nome intero), non da una parola in mezzo. Prima una parola qualsiasi bastava:
// CrashBandicoot.exe ("crash") e Dispatch.exe ("patch") venivano scartati.
var skipExe = regexp.MustCompile(`(?i)^(unins|uninst|setup|install|redist|vcredist|vc_redist|dxsetup|dxweb|directx|dotnet|ndp\d|oalinst|physx|prereq|ue4prereq|ue5prereq|easyanticheat|eac(launcher|setup)?\.exe$|battleye|beservice|unitycrashhandler|crashreportclient|crashhandler|crashpad|crashsender|start_protected_game|bugsplat|sentry|steamwebhelper|cefsharp|unrealcefsubprocess|quicksfv|dxwebsetup|epiconlineservices)`)

// toolWords: parole tipiche dei programmi d'appoggio. Non scartano il programma: gli tolgono punti,
// così vince il gioco vero, ma se c'è solo lui (es. CrashBandicoot.exe) resta.
var toolWords = []string{"crash", "report", "launcher", "helper", "update", "patch", "config", "settings", "overlay", "benchmark", "uploader", "cleanup", "cef", "webhelper", "server", "editor", "tool", "anticheat"}

// setupWords: installatori e disinstallatori con il nome in mezzo (UplayInstaller.exe, GameSetup.exe,
// Gioco_uninstall.exe, Touchup.exe). Tolgono più punti: restano sotto zero anche se il nome
// somiglia alla cartella del gioco.
var setupWords = []string{"install", "setup", "uninst", "redist", "touchup"}

// gameExes trova i programmi veri del gioco (al massimo 3), saltando installatori e programmi di servizio.
// I giochi Unity hanno un avviatore piccolo (circa 650 KB) con accanto UnityPlayer.dll o la cartella
// <nome>_Data: li accetto anche se sono piccoli, come quelli con il nome simile alla cartella del
// gioco. Gli altri programmi sotto 1 MB li prendo solo se nella cartella non c'è nient'altro.
func gameExes(dir string) []string {
	if dir == "" || !dirExists(dir) {
		return nil
	}
	type cand struct {
		path  string
		size  int64
		score int
		ok    bool // grande, avviatore Unity o con il nome simile alla cartella
	}
	var list []cand
	folder := normTitle(filepath.Base(filepath.Clean(dir)))
	base := strings.Count(filepath.Clean(dir), string(os.PathSeparator))
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if strings.Count(p, string(os.PathSeparator))-base > 4 {
				return filepath.SkipDir
			}
			ln := strings.ToLower(d.Name())
			if ln == "redist" || ln == "_commonredist" || ln == "directx" || ln == "support" || ln == "easyanticheat" || ln == "battleye" ||
				ln == "__installer" || ln == "_redist" || ln == "prerequisites" { // cartelle degli installatori
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		if !strings.EqualFold(filepath.Ext(name), ".exe") || skipExe.MatchString(name) {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() < 64<<10 {
			return nil
		}
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		ls := strings.ToLower(stem)
		pdir := filepath.Dir(p)
		unity := fileExists(filepath.Join(pdir, "UnityPlayer.dll")) || dirExists(filepath.Join(pdir, stem+"_Data"))
		sc := 0
		similar := false
		if unity {
			sc += 4
		}
		lp := strings.ToLower(p)
		if strings.Contains(lp, `\binaries\win64\`) {
			sc += 2
		}
		if strings.Contains(ls, "shipping") {
			sc += 3
		}
		// nome simile alla cartella del gioco (CrashBandicoot.exe in "Crash Bandicoot N. Sane Trilogy")
		if n := normTitle(stem); len(n) >= 4 && len(folder) >= 4 && (strings.Contains(folder, n) || strings.Contains(n, folder)) {
			sc += 6
			similar = true
		}
		for _, w := range toolWords {
			if strings.Contains(ls, w) {
				sc -= 5
				similar = false // un programma d'appoggio piccolo non conta come "buono" per il nome
				break
			}
		}
		for _, w := range setupWords {
			if strings.Contains(ls, w) {
				sc -= 10
				similar = false
				break
			}
		}
		list = append(list, cand{p, info.Size(), sc, unity || similar || info.Size() >= 1<<20})
		return nil
	})
	// I programmi piccoli (non Unity e con un nome diverso dalla cartella) contano solo se non c'è
	// nessun altro candidato.
	good := list[:0:0]
	for _, c := range list {
		if c.ok {
			good = append(good, c)
		}
	}
	if len(good) > 0 {
		list = good
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].score != list[j].score {
			return list[i].score > list[j].score
		}
		return list[i].size > list[j].size
	})
	// Prima i programmi senza punti in meno; quelli "d'appoggio" solo se non c'è altro (ne basta uno).
	var out []string
	for i := 0; i < len(list) && len(out) < 3; i++ {
		if list[i].score >= 0 {
			out = append(out, list[i].path)
		}
	}
	if len(out) == 0 && len(list) > 0 {
		out = append(out, list[0].path)
	}
	return out
}

// gameExesFor: i programmi del gioco nella sua cartella; se non ne trovo, uso il programma che
// Tasso già conosce per quel gioco (es. aggiunto a mano o trovato da GOG), ma solo se sta dentro
// la cartella del gioco.
func gameExesFor(g gameEntry) []string {
	if exes := gameExes(g.dir); len(exes) > 0 {
		return exes
	}
	if g.exe == "" || g.dir == "" || !strings.EqualFold(filepath.Ext(g.exe), ".exe") || !fileExists(g.exe) {
		return nil
	}
	d := strings.ToLower(strings.TrimRight(filepath.Clean(g.dir), `\`)) + `\`
	if strings.HasPrefix(strings.ToLower(filepath.Clean(g.exe)), d) {
		return []string{g.exe}
	}
	return nil
}

// unrealIni cerca il file GameUserSettings.ini di un gioco Unreal Engine.
func unrealIni(dir string) string {
	if dir == "" {
		return ""
	}
	ents, _ := os.ReadDir(dir)
	la := os.Getenv("LOCALAPPDATA")
	for _, e := range ents {
		if !e.IsDir() || !dirExists(filepath.Join(dir, e.Name(), "Binaries", "Win64")) {
			continue
		}
		for _, sub := range []string{"Windows", "WindowsNoEditor", "WindowsClient"} {
			p := filepath.Join(la, e.Name(), "Saved", "Config", sub, "GameUserSettings.ini")
			if fileExists(p) {
				return p
			}
		}
	}
	return ""
}

var sgKeys = []string{"sg.ViewDistanceQuality", "sg.AntiAliasingQuality", "sg.ShadowQuality", "sg.GlobalIlluminationQuality", "sg.ReflectionQuality", "sg.PostProcessQuality", "sg.TextureQuality", "sg.EffectsQuality", "sg.FoliageQuality", "sg.ShadingQuality"}

// errIniUTF16: il file è scritto in UTF-16 (alcuni giochi lo fanno): non lo tocco, per non rovinarlo.
var errIniUTF16 = errors.New("file UTF-16")

// writeUnrealIni cambia solo qualità, VSync e limite FPS; tutto il resto del file resta uguale.
func writeUnrealIni(path string, o tuneOpts) error {
	// Il file sta nella cartella dell'utente e Tasso gira da amministratore: letture e scritture
	// partono dal profilo vero e non seguono giunzioni (file_sicuro.go).
	b, err := leggiInProfilo(path)
	if err != nil {
		return err
	}
	if len(b) >= 2 && ((b[0] == 0xFF && b[1] == 0xFE) || (b[0] == 0xFE && b[1] == 0xFF)) || bytes.IndexByte(b, 0) >= 0 {
		return errIniUTF16
	}
	bom := bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}) // UTF-8 con BOM: lo tolgo e lo rimetto alla fine
	bak := path + ".tasso-backup"
	if !fileExists(bak) {
		if err := scriviInProfilo(bak, b); err != nil {
			return err
		}
	}
	if bom {
		b = b[3:]
	}
	text := strings.ReplaceAll(string(b), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	want := map[string]map[string]string{"[scalabilitygroups]": {}}
	q := strconv.Itoa(o.Quality)
	for _, k := range sgKeys {
		want["[scalabilitygroups]"][k] = q
	}
	gus := ""
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") && strings.Contains(strings.ToLower(t), "gameusersettings]") {
			gus = strings.ToLower(t)
			break
		}
	}
	if gus == "" {
		gus = "[/script/engine.gameusersettings]"
	}
	vs := "False"
	if o.VSync {
		vs = "True"
	}
	// 3.3.3 (C1A-11): bUseDynamicResolution non si tocca più: la risoluzione dinamica tiene gli FPS
	// nei momenti pesanti, spegnerla poteva dare MENO FPS (e il messaggio non lo diceva).
	want[gus] = map[string]string{"bUseVSync": vs, "FrameRateLimit": fmt.Sprintf("%.6f", float64(o.FPSCap))}

	done := map[string]map[string]bool{}
	var out []string
	cur := ""
	flush := func() {
		if w, ok := want[cur]; ok {
			for k, v := range w {
				if !done[cur][k] {
					out = append(out, k+"="+v)
					done[cur][k] = true
				}
			}
		}
	}
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			// prima di cambiare sezione aggiungo le chiavi mancanti (prima delle righe vuote finali)
			trail := 0
			for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
				out = out[:len(out)-1]
				trail++
			}
			flush()
			for i := 0; i < trail; i++ {
				out = append(out, "")
			}
			cur = strings.ToLower(t)
			if done[cur] == nil {
				done[cur] = map[string]bool{}
			}
			out = append(out, l)
			continue
		}
		if w, ok := want[cur]; ok {
			if i := strings.Index(t, "="); i > 0 {
				k := strings.TrimSpace(t[:i])
				for wk, wv := range w {
					if strings.EqualFold(k, wk) {
						l = wk + "=" + wv
						done[cur][wk] = true
					}
				}
			}
		}
		out = append(out, l)
	}
	flush()
	for sec, w := range want {
		if done[sec] != nil {
			continue
		}
		header := "[ScalabilityGroups]"
		if sec != "[scalabilitygroups]" {
			header = "[/Script/Engine.GameUserSettings]"
		}
		out = append(out, "", header)
		keys := make([]string, 0, len(w))
		for k := range w {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			out = append(out, k+"="+w[k])
		}
	}
	res := strings.Join(out, "\r\n")
	if bom {
		res = "\xEF\xBB\xBF" + res
	}
	return scriviInProfilo(path, []byte(res))
}

func exeRunning(exes []string) bool {
	want := map[string]bool{}
	for _, e := range exes {
		want[strings.ToLower(filepath.Base(e))] = true
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		if want[strings.ToLower(windows.UTF16ToString(pe.ExeFile[:]))] {
			return true
		}
	}
	return false
}

// ---------------- Informazioni per la finestra "Regola" ----------------

func gpuVendor() string {
	hwOnce.Do(loadHwCache)
	v := ""
	for _, g := range hwCache.GPUs {
		n := strings.ToLower(g.Name)
		if strings.Contains(n, "nvidia") || strings.Contains(n, "geforce") || strings.Contains(n, "rtx") {
			return "nvidia"
		}
		if strings.Contains(n, "radeon") || strings.Contains(n, "amd") {
			v = "amd"
		} else if v == "" && strings.Contains(n, "intel") {
			v = "intel"
		}
	}
	return v
}

// dueSchedeVideo: il PC ha una scheda integrata e una potente (di solito un portatile): è lì che la
// scelta della scheda per un gioco conta, e senza scelta di Windows la fa il pannello NVIDIA/AMD.
func dueSchedeVideo() bool {
	hwOnce.Do(loadHwCache)
	disc, integ := false, false
	for _, g := range hwCache.GPUs {
		disc = disc || discreteGPU(g.Name)
		integ = integ || integratedGPU(g.Name)
	}
	return disc && integ
}

func gameTuneInfo(id string) {
	libMu.Lock()
	g, ok := library[id]
	libMu.Unlock()
	if !ok {
		emit("onGameTune", map[string]interface{}{"id": id, "error": "Gioco non trovato: aggiorna la libreria."})
		return
	}
	kind, kindWhy := gameKind(g)
	kLabel := kindLabel[kind]
	if kindWhy == "" {
		kLabel = kindUnknownLabel
	}
	tier, tierWhy, hz := pcTier()
	hz = hzPerLimite(hz, hzMisuratoGioco(g.Name)) // C1B-3: mai il limite di uno schermo più lento
	vendor := gpuVendor()
	recs := map[string]tuneRec{}
	for _, p := range []string{"competitivo", "grafico", "prestazionale"} {
		recs[p] = recommend(p, tier, hz, vendor)
	}
	exes := gameExesFor(g)
	scelta := false
	for _, e := range exes {
		scelta = scelta || gamePrefScelta(e)
	}
	if !gpuHighDiBase(scelta, winoptSceltoSpento(dxGlobal()), dueSchedeVideo()) {
		for p, r := range recs {
			r.Opts.GpuHigh = false
			recs[p] = r
		}
	}
	ini := unrealIni(g.dir)
	// Giochi con anti-cheat: Tasso non tocca i loro file né le impostazioni (niente .ini, niente
	// priorità del processore). La grafica la imposti tu dal menu del gioco.
	ac := gameAntiCheat(g)
	if ac {
		ini = ""
		for p, r := range recs {
			r.Opts.InGame, r.Opts.Priority = false, false
			recs[p] = r
		}
	}
	setMu.Lock()
	var cur *GameTune
	if t, ok := settings.GameTunes[id]; ok && t != nil {
		c := *t
		cur = &c
	}
	autoGame := settings.AutoGame
	setMu.Unlock()
	var names []string
	for _, e := range exes {
		names = append(names, filepath.Base(e))
	}
	emit("onGameTune", map[string]interface{}{
		"id": id, "name": g.Name, "kind": kind, "kindLabel": kLabel, "kindWhy": kindWhy,
		"tier": tier, "tierLabel": tierLabel[tier], "tierWhy": tierWhy, "hz": hz, "vendor": vendor,
		"recs": recs, "exes": names, "hasExe": len(exes) > 0, "ini": ini != "", "current": cur,
		"autoGame": autoGame, "dir": g.dir != "", "anticheat": ac,
	})
}

// gameAntiCheat: il gioco ha un anti-cheat (guarda solo i nomi di file e cartelle).
func gameAntiCheat(g gameEntry) bool {
	return traduce.ConAntiCheat(traduce.GiocoRiconosciuto{Nome: g.Name, Piattaforma: g.Store, Cartella: g.dir})
}

// gpuPrefOrig: il valore di prima della scheda video per questo programma, se Tasso l'ha già
// cambiato da un'altra parte (Boost o Regola con Tasso). Così il valore originale si ricorda una
// volta sola e l'annullamento rimette quello vero, in qualunque ordine si annulli.
// Va chiamata senza setMu e bMu presi.
func gpuPrefOrig(path string) (string, bool) {
	setMu.Lock()
	for _, t := range settings.GameTunes {
		if t == nil {
			continue
		}
		for k, v := range t.Prev {
			if strings.HasPrefix(k, "gpu|") && strings.EqualFold(k[4:], path) {
				setMu.Unlock()
				return v, true
			}
		}
	}
	setMu.Unlock()
	bMu.Lock()
	defer bMu.Unlock()
	for k, v := range loadBoost().GpuPrev {
		if strings.EqualFold(k, path) {
			return v, true
		}
	}
	return "", false
}

// gpuPrefUndo rimette il valore di prima ("1"+valore, oppure "0" = non c'era), ma solo se adesso
// c'è ancora la scheda potente messa da Tasso: se l'hai cambiata tu, o l'ha già rimessa un'altra
// parte di Tasso, non la tocco. Rimette solo le chiavi scritte da Tasso (gpuPrefRimessa): quello che
// hai cambiato tu nel frattempo per quel gioco (HDR automatico, frequenza variabile) resta.
// 3.3.3: dice se è a posto (rimessa, o niente da rimettere); false = Windows non l'ha lasciata rimettere.
func gpuPrefUndo(path, prev string) bool {
	if prev == "" {
		return true
	}
	cur, ok := regGet(registry.CURRENT_USER, gpuPrefKey, path)
	if !ok || !strings.Contains(cur, "GpuPreference=2") {
		return true
	}
	if v, tieni := gpuPrefRimessa(cur, prev); tieni {
		return regSet(registry.CURRENT_USER, gpuPrefKey, path, v) == nil
	}
	regDel(registry.CURRENT_USER, gpuPrefKey, path)
	_, resta := regGet(registry.CURRENT_USER, gpuPrefKey, path) // 3.3.3: riletto
	return !resta
}

// gpuPrefRimessa: la stringa di UserGpuPreferences di adesso (cur) con GpuPreference com'era prima
// (prev: "1"+valore o "0") e SwapEffectUpgradeEnable com'era prima solo se adesso è ancora l'1
// messo da Tasso. Tutte le altre chiavi restano quelle di adesso. tieni=false: non resta niente,
// il valore va tolto.
func gpuPrefRimessa(cur, prev string) (string, bool) {
	prima := map[string]string{}
	if prev != "" && prev[0] == '1' {
		for _, p := range strings.Split(prev[1:], ";") {
			if k, v, ok := strings.Cut(strings.TrimSpace(p), "="); ok {
				prima[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
		}
	}
	var parts []string
	visto := map[string]bool{}
	rimetti := func(k string) {
		if v, ok := prima[k]; ok {
			parts = append(parts, k+"="+v)
		}
	}
	for _, p := range strings.Split(cur, ";") {
		p = strings.TrimSpace(p)
		k, v, ok := strings.Cut(p, "=")
		if p == "" || !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		visto[k] = true
		switch {
		case k == "GpuPreference", k == "SwapEffectUpgradeEnable" && v == "1":
			rimetti(k)
		default:
			parts = append(parts, p)
		}
	}
	if !visto["GpuPreference"] {
		rimetti("GpuPreference")
	}
	if len(parts) == 0 {
		return "", false
	}
	return strings.Join(parts, ";") + ";", true
}

// gpuHighDiBase: "Scheda video ad alte prestazioni" è spuntata di base in "Regola con Tasso" solo se
// non va contro una scelta già fatta: niente scelta di Windows per il gioco (potente o risparmio
// energetico), "giochi in finestra" non spenti apposta, e niente portatile con due schede video
// (lì, senza scelta di Windows, decide il pannello NVIDIA/AMD, che Tasso non può leggere). Puoi
// sempre spuntarla tu.
func gpuHighDiBase(sceltaWindows, winoptSpento, dueSchede bool) bool {
	return !sceltaWindows && !winoptSpento && !dueSchede
}

// ---------------- Applica / annulla ----------------

const (
	gpuPrefKey = `Software\Microsoft\DirectX\UserGpuPreferences`
	layersKey  = `Software\Microsoft\Windows NT\CurrentVersion\AppCompatFlags\Layers`
	ifeoKey    = `SOFTWARE\Microsoft\Windows NT\CurrentVersion\Image File Execution Options\`
)

func regGet(root registry.Key, path, name string) (string, bool) {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return "", false
	}
	defer k.Close()
	v, _, err := k.GetStringValue(name)
	return v, err == nil
}

func regSet(root registry.Key, path, name, val string) error {
	k, _, err := registry.CreateKey(root, path, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(name, val)
}

func regDel(root registry.Key, path, name string) {
	k, err := registry.OpenKey(root, path, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	_ = k.DeleteValue(name)
}

func gameTuneApply(id, preset string, o tuneOpts) {
	libMu.Lock()
	g, ok := library[id]
	libMu.Unlock()
	if !ok {
		emit("onGameTuneDone", map[string]interface{}{"id": id, "ok": false, "msgs": []string{"Gioco non trovato: aggiorna la libreria."}})
		return
	}
	if o.Quality < 0 || o.Quality > 3 {
		o.Quality = 2
	}
	if o.FPSCap < 0 || o.FPSCap > 1000 {
		o.FPSCap = 0
	}
	if o.Mode != "gaming" && o.Mode != "fps" {
		o.Mode = ""
	}
	exes := gameExesFor(g)
	var msgs, failed []string
	fail := func(m string) { msgs, failed = append(msgs, m), append(failed, m) }
	// 3.3.3 (C1A-12): la "Priorità alta del processore" non si mette più (nel Boost era già tolta: sul
	// PC di Sergio andava uguale o peggio; e la chiave Image File Execution Options insospettisce gli
	// antivirus). Il codice che la RIMETTE com'era (gameTuneUndoQuiet) resta, per chi l'aveva già.
	o.Priority = false
	// Giochi con anti-cheat: niente file del gioco e niente priorità del processore.
	ac := gameAntiCheat(g)
	if ac && o.InGame {
		o.InGame = false
		msgs = append(msgs, "• Questo gioco ha un anti-cheat: Tasso non tocca i suoi file né la priorità del processore. La grafica la imposti tu dal menu del gioco.")
	}
	// Se c'era già una regolazione, riparto dai valori originali del registro. Il file della grafica
	// no: la sua copia di sicurezza resta quella della prima volta.
	oldIni := gameTuneUndoQuiet(id, true)
	prev := map[string]string{}
	// 3.3.3: i valori di prima che non si sono potuti rimettere restano quelli veri (non il valore di Tasso)
	setMu.Lock()
	if t := settings.GameTunes[id]; t != nil {
		for k, v := range t.Prev {
			prev[k] = v
		}
	}
	setMu.Unlock()
	remember := func(key string, root registry.Key, path, name string) {
		if _, gia := prev[key]; gia { // 3.3.3
			return
		}
		if v, ok := regGet(root, path, name); ok {
			prev[key] = "1" + v
		} else {
			prev[key] = "0"
		}
	}
	if len(exes) == 0 && (o.GpuHigh || o.Priority || o.NoFSO || o.Mode != "") {
		fail("Non ho trovato il programma del gioco nella sua cartella: le impostazioni di Windows per questo gioco non si possono applicare.")
	}
	winoptOff := o.GpuHigh && winoptSceltoSpento(dxGlobal())
	// Le ottimizzazioni per i giochi in finestra esistono solo da Windows 11 (build 22000), come nel
	// Boost e in Ottimizza tutto: su Windows 10 non le scrivo e non dico di averle accese.
	w10 := winBuild() < 22000
	// 3.3.3 (C1B-8): "com'era" PRIMA di cambiare. Primo giro: solo i valori di prima, salvati subito in
	// settings.json; se non si salvano non cambio niente. Secondo giro: le scritture.
	for _, e := range exes {
		if o.GpuHigh {
			if v, ok := gpuPrefOrig(e); ok { // l'aveva già cambiata il Boost: mi tengo il valore vero di prima
				prev["gpu|"+e] = v
			} else {
				remember("gpu|"+e, registry.CURRENT_USER, gpuPrefKey, e)
			}
		}
		if o.NoFSO {
			remember("fso|"+e, registry.CURRENT_USER, layersKey, e)
		}
	}
	if len(exes) > 0 && (o.GpuHigh || o.NoFSO) {
		prima := map[string]string{}
		for k, v := range prev {
			prima[k] = v
		}
		salvato := updateSettings(func(s *Settings) {
			if s.GameTunes == nil {
				s.GameTunes = map[string]*GameTune{}
			}
			vecchio := s.GameTunes[id]
			gt := &GameTune{Name: g.Name, Preset: preset, Exes: exes, Prev: prima, Ini: oldIni, Applied: time.Now().Format("2006-01-02 15:04")}
			if vecchio != nil {
				gt.Opts = vecchio.Opts
			}
			s.GameTunes[id] = gt
		})
		if !salvato {
			emit("onGameTuneDone", map[string]interface{}{"id": id, "ok": false, "msgs": []string{"Non riesco a salvare com'era: non cambio niente."}})
			return
		}
	}
	for _, e := range exes {
		if o.GpuHigh {
			// Le altre scelte di Windows per questo gioco (HDR automatico, frequenza variabile) restano.
			// "Giochi in finestra" spenti apposta in Windows: non li riaccendo per questo gioco.
			cur, _ := regGet(registry.CURRENT_USER, gpuPrefKey, e)
			nuove, testo := []string{"GpuPreference=2", "SwapEffectUpgradeEnable=1"}, "✓ Scheda video ad alte prestazioni e ottimizzazioni per i giochi in finestra: "
			if winoptOff {
				nuove, testo = nuove[:1], "✓ Scheda video ad alte prestazioni (ottimizzazioni per i giochi in finestra lasciate spente come in Windows): "
			} else if w10 {
				nuove, testo = nuove[:1], "✓ Scheda video ad alte prestazioni: "
			}
			if regSet(registry.CURRENT_USER, gpuPrefKey, e, gpuPrefConAltre(cur, nuove...)) == nil {
				msgs = append(msgs, testo+filepath.Base(e))
			} else {
				fail("✗ Windows non mi ha lasciato cambiare la scheda video per " + filepath.Base(e) + ".")
			}
		}
		if o.NoFSO {
			// Aggiungo il mio flag a quelli che c'erano già (es. "esegui come amministratore").
			flags := []string{}
			if old, ok := regGet(registry.CURRENT_USER, layersKey, e); ok {
				for _, f := range strings.Fields(old) {
					if f != "~" && f != "DISABLEDXMAXIMIZEDWINDOWEDMODE" {
						flags = append(flags, f)
					}
				}
			}
			flags = append(flags, "DISABLEDXMAXIMIZEDWINDOWEDMODE")
			if regSet(registry.CURRENT_USER, layersKey, e, "~ "+strings.Join(flags, " ")) == nil {
				msgs = append(msgs, "✓ Ottimizzazioni a schermo intero spente: "+filepath.Base(e))
			} else {
				fail("✗ Windows non mi ha lasciato spegnere le ottimizzazioni a schermo intero per " + filepath.Base(e) + ".")
			}
		}
	}
	modeExes := []string{}
	if o.Mode != "" && len(exes) > 0 {
		for _, e := range exes {
			modeExes = append(modeExes, strings.ToLower(strings.TrimSuffix(filepath.Base(e), filepath.Ext(e))))
		}
		turnedOn := false
		updateSettings(func(s *Settings) {
			if s.GameModes == nil {
				s.GameModes = map[string]string{}
			}
			for _, x := range modeExes {
				s.GameModes[x] = o.Mode
			}
			if !s.AutoGame {
				s.AutoGame, s.AutoGameTune = true, true
				turnedOn = true
			}
		})
		m := "✓ Quando apri " + g.Name + " Tasso mette da solo la modalità " + modeName(o.Mode) + " (e la toglie quando chiudi)."
		if turnedOn {
			m += " Ho acceso la Modalità gioco automatica."
		}
		msgs = append(msgs, m)
	}
	// ini: il file che "Annulla regolazione" rimette com'era. Se questa volta non lo scrivo, tengo
	// quello della regolazione di prima (la sua copia di sicurezza è ancora quella originale).
	ini := ""
	if o.InGame {
		ini = unrealIni(g.dir)
		switch {
		case ini == "":
			fail("• Grafica dentro il gioco: questo gioco non usa un file di impostazioni che Tasso sa cambiare in sicurezza. Imposta i valori consigliati dal menu Opzioni del gioco (li trovi qui sopra).")
		case exeRunning(exes):
			fail("• Grafica dentro il gioco: chiudi " + g.Name + " e premi di nuovo Applica (con il gioco aperto le modifiche verrebbero perse).")
			ini = ""
		case !safeIniPath(ini):
			// passa da un collegamento o giunzione: poi non potrei rimetterlo com'era, quindi non lo tocco
			fail("• Grafica dentro il gioco: il file delle impostazioni di questo gioco passa da un collegamento di cartella: per poterlo rimettere com'era non lo cambio. Imposta i valori consigliati dal menu Opzioni del gioco.")
			ini = ""
		default:
			if err := writeUnrealIni(ini, o); errors.Is(err, errIniUTF16) {
				fail("• Grafica dentro il gioco: il file delle impostazioni di questo gioco è in un formato (UTF-16) che Tasso non cambia, per non rovinarlo. Imposta i valori consigliati dal menu Opzioni del gioco.")
				ini = ""
			} else if err != nil {
				fail("• Grafica dentro il gioco: non sono riuscito a scrivere il file delle impostazioni.")
				ini = ""
			} else {
				cap := "nessun limite FPS"
				if o.FPSCap > 0 {
					cap = "limite " + strconv.Itoa(o.FPSCap) + " FPS"
				}
				vs := "VSync spento"
				if o.VSync {
					vs = "VSync acceso"
				}
				msgs = append(msgs, "✓ Grafica dentro il gioco: "+qualityText[o.Quality]+", "+vs+", "+cap+". Copia di sicurezza del file salvata. Alcuni giochi ricalcolano la grafica al primo avvio: se succede, controlla nel menu.")
			}
		}
	}
	if !o.InGame && oldIni != "" {
		// Questa volta "Grafica dentro il gioco" è tolta: rimetto il file com'era prima di Tasso.
		switch {
		case !fileExists(oldIni + ".tasso-backup"): // nessuna copia: non c'è niente da rimettere
			oldIni = ""
		case exeRunning(exes):
			fail("• Grafica dentro il gioco: chiudi " + g.Name + " e premi di nuovo Applica per rimetterla com'era (con il gioco aperto verrebbe persa).")
		case restoreIniBackup(oldIni):
			msgs = append(msgs, "✓ Grafica dentro il gioco rimessa com'era.")
			oldIni = ""
		default:
			fail("• Grafica dentro il gioco: non sono riuscito a rimettere com'era il file delle impostazioni.")
		}
	}
	if ini == "" {
		ini = oldIni
	}
	salvata := updateSettings(func(s *Settings) {
		if s.GameTunes == nil {
			s.GameTunes = map[string]*GameTune{}
		}
		s.GameTunes[id] = &GameTune{Name: g.Name, Preset: preset, Opts: o, Exes: exes, Prev: prev, Ini: ini, Applied: time.Now().Format("2006-01-02 15:04")}
		autoGameTuneCleanup(s)
	})
	if !salvata {
		// 3.3.4: settings.json non si scrive (disco pieno): mai "Fatto!" se alla prossima apertura Tasso
		// non ricorda la regolazione. Lo dico per primo (la finestra colora le righe di failed).
		failed = append(failed, msgTuneNonSalvata)
		msgs = append([]string{msgTuneNonSalvata}, msgs...)
	}
	msgs = append(msgs, "• Anti-Lag, Boost e sincronizzazione si impostano nel pannello della scheda video: premi \"Apri il pannello\" e metti i valori indicati.")
	// partial: qualcosa che hai chiesto non è stato fatto (le righe in failed).
	emit("onGameTuneDone", map[string]interface{}{"id": id, "ok": true, "partial": len(failed) > 0, "failed": failed, "msgs": msgs, "settings": getSettings()})
}

// deleteKeyIfEmpty cancella una chiave di HKLM solo se non ha più né valori né sottochiavi.
func deleteKeyIfEmpty(path string) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.QUERY_VALUE)
	if err != nil {
		return
	}
	st, err := k.Stat()
	k.Close()
	if err == nil && st.ValueCount == 0 && st.SubKeyCount == 0 {
		_ = registry.DeleteKey(registry.LOCAL_MACHINE, path)
	}
}

// genericExe: nomi di programmi usati da tanti giochi e programmi diversi (motori, avviatori).
var genericExe = map[string]bool{
	"game": true, "nw": true, "main": true, "start": true, "launch": true, "launcher": true, "play": true,
	"client": true, "app": true, "application": true, "run": true, "runtime": true, "player": true,
	"java": true, "javaw": true, "python": true, "pythonw": true, "node": true, "electron": true,
	"godot": true, "love": true, "dosbox": true, "scummvm": true, "retroarch": true, "server": true,
	"bootstrap": true, "game64": true, "gamex64": true, "game_x64": true, "win64": true, "x64": true,
	"unity": true, "unityplayer": true, "renpy": true, "lib": true, "bin": true, "setup": true,
}

// ifeoNameOK: il nome del programma è abbastanza particolare per cambiargli la priorità
// (vale per tutti i programmi con quel nome): almeno 5 lettere, non generico, niente percorsi.
func ifeoNameOK(base string) bool {
	if base == "" || strings.ContainsAny(base, `\/`) || !strings.EqualFold(filepath.Ext(base), ".exe") {
		return false
	}
	stem := strings.ToLower(strings.TrimSuffix(base, filepath.Ext(base)))
	return len([]rune(stem)) >= 5 && !genericExe[stem]
}

// qualityText: "qualità Alto" ecc., intere, così si traducono anche in inglese.
var qualityText = []string{"qualità Basso", "qualità Medio", "qualità Alto", "qualità Ultra"}

// gameTuneUndoQuiet rimette com'era quello che Tasso aveva cambiato per questo gioco.
// Con reapply (stai premendo di nuovo Applica) rimette solo il registro: il file della grafica e
// la sua copia di sicurezza della prima volta restano come sono, e restituisce il percorso del
// file da tenere per "Annulla regolazione". Senza reapply restituisce "x" se c'era una regolazione.
func gameTuneUndoQuiet(id string, reapply bool) string {
	setMu.Lock()
	t := settings.GameTunes[id]
	setMu.Unlock()
	if t == nil {
		return ""
	}
	// 3.3.3: i valori che Windows non ha lasciato rimettere restano in Prev (la regolazione resta e si
	// riprova), invece di sparire con il valore di Tasso ancora scritto.
	restaValore := func(root registry.Key, path, name string) bool {
		k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
		if err != nil {
			return false
		}
		defer k.Close()
		_, _, err = k.GetValue(name, nil)
		return err == nil
	}
	rimasti := map[string]string{}
	for key, v := range t.Prev {
		parts := strings.SplitN(key, "|", 2)
		if len(parts) != 2 {
			continue
		}
		had, old := strings.HasPrefix(v, "1"), ""
		if len(v) > 0 {
			old = v[1:]
		}
		switch parts[0] {
		case "gpu":
			if !gpuPrefUndo(parts[1], v) {
				rimasti[key] = v
			}
		case "fso":
			if had {
				if regSet(registry.CURRENT_USER, layersKey, parts[1], old) != nil {
					rimasti[key] = v
				}
			} else {
				regDel(registry.CURRENT_USER, layersKey, parts[1])
				if restaValore(registry.CURRENT_USER, layersKey, parts[1]) {
					rimasti[key] = v
				}
			}
		case "prio":
			path := ifeoKey + parts[1] + `\PerfOptions`
			if had {
				k, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.SET_VALUE)
				if err == nil {
					n, _ := strconv.ParseUint(old, 10, 32)
					err = k.SetDWordValue("CpuPriorityClass", uint32(n))
					k.Close()
				}
				if err != nil {
					rimasti[key] = v
				}
			} else {
				regDel(registry.LOCAL_MACHINE, path, "CpuPriorityClass")
				if restaValore(registry.LOCAL_MACHINE, path, "CpuPriorityClass") {
					rimasti[key] = v
				}
				// La chiave si cancella solo se è rimasta davvero vuota (altri programmi possono usarla).
				deleteKeyIfEmpty(path)
			}
			if _, resta := rimasti[key]; resta {
				if ifeo, ok := t.Prev["ifeo|"+parts[1]]; ok {
					rimasti["ifeo|"+parts[1]] = ifeo // serve ancora per sapere se la chiave l'ha creata Tasso
				}
				break
			}
			// IFEO\<nome>.exe: la tolgo solo se l'aveva creata Tasso ed è rimasta vuota.
			if t.Prev["ifeo|"+parts[1]] == "0" && !strings.ContainsAny(parts[1], `\/`) {
				deleteKeyIfEmpty(ifeoKey + parts[1])
			}
		}
	}
	regRimasti := false
	for k := range rimasti {
		if !strings.HasPrefix(k, "ifeo|") {
			regRimasti = true
		}
	}
	// 3.1: il percorso viene da settings.json, che un programma qualsiasi può cambiare: rimetto il backup
	// solo sul file delle impostazioni del gioco, e mai attraverso collegamenti o giunzioni.
	if reapply {
		updateSettings(func(s *Settings) {
			for _, e := range t.Exes {
				delete(s.GameModes, strings.ToLower(strings.TrimSuffix(filepath.Base(e), filepath.Ext(e))))
			}
			// la regolazione resta, senza i valori del registro (già rimessi): la riscrive Applica
			// 3.3.3: quelli non rimessi restano (Applica parte da loro, non dal valore di Tasso)
			if cur := s.GameTunes[id]; cur != nil {
				c := *cur
				c.Prev = nil
				if regRimasti {
					c.Prev = rimasti
				}
				s.GameTunes[id] = &c
			}
		})
		if t.Ini != "" && safeIniPath(t.Ini) {
			return t.Ini
		}
		return ""
	}
	iniRimasto := t.Ini != "" && !restoreIniBackup(t.Ini) && fileExists(t.Ini+".tasso-backup")
	updateSettings(func(s *Settings) {
		for _, e := range t.Exes {
			delete(s.GameModes, strings.ToLower(strings.TrimSuffix(filepath.Base(e), filepath.Ext(e))))
		}
		delete(s.GameTunes, id)
		if regRimasti { // 3.3.3: resta solo quello da rimettere (il file della grafica è già sistemato o detto)
			c := *t
			c.Prev, c.Ini = rimasti, ""
			if iniRimasto {
				// 3.3.4: non rimesso nemmeno il file della grafica: di qui esce solo "!reg", quindi non è
				// "detto". Resta nella regolazione, così la prossima volta ci riprovo (e lo dico).
				c.Ini = t.Ini
			}
			s.GameTunes[id] = &c
		}
		autoGameTuneCleanup(s)
	})
	if regRimasti {
		return "!reg" // 3.3.3: valori del registro non rimessi: la regolazione resta, lo dico
	}
	if iniRimasto {
		return "!ini" // il file della grafica non l'ho potuto rimettere: lo dico
	}
	return "x"
}

// 3.3.4: l'ultimo salvataggio di gameTuneApply non è riuscito.
const msgTuneNonSalvata = "• Non riesco a salvare questa regolazione: il disco è pieno. Le modifiche sono fatte, ma se chiudi Tasso non le ricorda: libera spazio e premi di nuovo Applica."

// 3.3.3: gameTuneUndoQuiet ha restituito "!reg".
const msgRegGiocoNonRimesso = "• Alcune impostazioni di Windows di un gioco regolato non si sono potute rimettere (Windows non me l'ha lasciato): la regolazione resta, così puoi riprovare."

const msgIniNonRimesso = "• Il file della grafica del gioco non l'ho potuto rimettere (è protetto, in uso o passa da un collegamento): la copia di prima è accanto, con il nome che finisce in .tasso-backup. Le impostazioni di Windows sono rimesse."

// autoGameTuneCleanup: se la Modalità gioco automatica l'aveva accesa una regolazione o una potenza
// per gioco, la spengo quando nessuno la usa più. Va chiamata dentro updateSettings.
func autoGameTuneCleanup(s *Settings) {
	if !s.AutoGameTune || autoGameKept(s) {
		return
	}
	for _, o := range s.GameTunes {
		if o != nil && o.Opts.Mode != "" {
			return
		}
	}
	s.AutoGame, s.AutoGameTune = false, false
}

// restoreIniBackup rimette il file della grafica dalla sua copia di sicurezza e la cancella.
// 3.1: il percorso viene da settings.json, che un programma qualsiasi può cambiare: solo sul file
// delle impostazioni del gioco, e mai attraverso collegamenti o giunzioni.
func restoreIniBackup(path string) bool {
	if !safeIniPath(path) {
		return false
	}
	bak := path + ".tasso-backup"
	// La copia è un file dell'utente (un programma la può cambiare): letta e rimessa senza seguire
	// giunzioni, dal profilo vero (file_sicuro.go), così non può finire sopra un file di Windows.
	b, err := leggiInProfilo(bak)
	if err != nil {
		return false
	}
	if scriviInProfilo(path, b) != nil {
		return false
	}
	_ = togliInProfilo(bak)
	return true
}

// gameTuneBusy: il gioco regolato è aperto e ha un file della grafica rimesso da Tasso. Se lo
// rimettessi adesso, alla chiusura il gioco lo riscriverebbe e la copia di prima andrebbe persa.
func gameTuneBusy(id string) bool {
	setMu.Lock()
	t := settings.GameTunes[id]
	setMu.Unlock()
	return t != nil && t.Ini != "" && exeRunning(t.Exes)
}

func gameTuneUndo(id string) {
	msgs := []string{"Questo gioco non era regolato da Tasso."}
	if gameTuneBusy(id) {
		msgs = []string{"Il gioco è aperto: chiudilo e riprova, così le sue impostazioni tornano com'erano davvero."}
		emit("onGameTuneDone", map[string]interface{}{"id": id, "ok": false, "undo": true, "msgs": msgs, "settings": getSettings()})
		return
	}
	switch gameTuneUndoQuiet(id, false) {
	case "":
	case "!ini":
		msgs = []string{msgIniNonRimesso}
	case "!reg": // 3.3.3
		msgs = []string{msgRegGiocoNonRimesso}
	default:
		msgs = []string{"✓ Regolazione tolta: impostazioni di Windows e file della grafica rimessi com'erano."}
	}
	emit("onGameTuneDone", map[string]interface{}{"id": id, "ok": true, "undo": true, "msgs": msgs, "settings": getSettings()})
}

// gameModeFor: la modalità scelta per questo gioco (nome del programma senza .exe), se c'è.
func gameModeFor(exe string) string {
	setMu.Lock()
	defer setMu.Unlock()
	e := strings.ToLower(exe)
	if m := gamePowerFor(e); m != "" { // "Potenza per ogni gioco" vince su Regola con Tasso
		return m
	}
	return settings.GameModes[e]
}

// safeIniPath: solo GameUserSettings.ini, percorso assoluto, e nessun collegamento/giunzione
// né sul file, né sul backup, né sulle cartelle che li contengono.
func safeIniPath(p string) bool {
	if !filepath.IsAbs(p) || !strings.EqualFold(filepath.Base(p), "GameUserSettings.ini") {
		return false
	}
	isLink := func(q string) bool {
		fi, err := os.Lstat(q)
		if err != nil {
			return false // non esiste: va bene, non è un collegamento
		}
		return fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0
	}
	if isLink(p) || isLink(p+".tasso-backup") {
		return false
	}
	for d := filepath.Dir(p); ; d = filepath.Dir(d) {
		if isLink(d) {
			return false
		}
		if filepath.Dir(d) == d {
			break
		}
	}
	return true
}
