package main

// Giochi: libreria unica (Steam, Epic, Riot) e "Ottimizza prima di giocare".

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"tasso/maiuscole"
	"tasso/traduce"
)

// ---------------- Libreria giochi ----------------

type gameEntry struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Store     string `json:"store"`
	Size      int64  `json:"size"`
	Img       string `json:"img,omitempty"`  // copertina: file locale (in base64) o indirizzo https
	ImgAlt    string `json:"img2,omitempty"` // seconda scelta se la prima non si carica
	Icon      string `json:"icon,omitempty"` // 3.1: da dove prendere l'icona se non c'è copertina (exe o "dir:")
	Hidden    bool   `json:"hidden,omitempty"`
	Uninst    bool   `json:"uninst,omitempty"` // si può disinstallare da Tasso
	Played    int64  `json:"played,omitempty"` // 3.1: ultima partita (secondi), da Steam o da "Gioca" di Tasso
	uninstKey string // voce di "Programmi installati" (per disinstallare)
	private   bool   // trovato in Desktop/Download o aggiunto a mano: il nome non va mandato a Steam
	launch    string // indirizzo steam:// o com.epicgames.launcher://
	exe       string // programma da avviare (Riot)
	exeArgs   string
	dir       string // cartella dove è installato (serve a "Regola con Tasso")
	steamApp  string // numero Steam del gioco installato da Steam (per la copertina di riserva)
	// launcherName: il nome con "Launcher" com'era ("Hytale Launcher"), se in libreria si mostra
	// senza ("Hytale"). Serve al traduttore per riconoscere e non tradurre anche quel nome.
	launcherName string
}

var (
	libMu   sync.Mutex
	library = map[string]gameEntry{}
)

var riotPathRe = regexp.MustCompile(`product_install_full_path:\s*"?([^"\r\n]+)"?`)

var vdfKV = regexp.MustCompile(`"([^"]+)"\s+"((?:[^"\\]|\\.)*)"`)

func vdfValues(b []byte, key string) []string {
	var out []string
	for _, m := range vdfKV.FindAllSubmatch(b, -1) {
		if strings.EqualFold(string(m[1]), key) {
			out = append(out, strings.ReplaceAll(string(m[2]), `\\`, `\`))
		}
	}
	return out
}

func steamRoot() string {
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		for _, path := range []string{`Software\Valve\Steam`, `SOFTWARE\WOW6432Node\Valve\Steam`} {
			k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			for _, name := range []string{"SteamPath", "InstallPath"} {
				if v, _, err := k.GetStringValue(name); err == nil && v != "" {
					k.Close()
					return filepath.Clean(strings.ReplaceAll(v, "/", `\`))
				}
			}
			k.Close()
		}
	}
	return ""
}

// steamExe: steam.exe se Steam è davvero installato ("" se il registro è rimasto da una vecchia installazione).
func steamExe() string {
	r := steamRoot()
	if r == "" {
		return ""
	}
	if p := filepath.Join(r, "steam.exe"); fileExists(p) {
		return p
	}
	return ""
}

// Programmi di Steam che non sono giochi (1905180 = OBS Studio da Steam).
var steamNotGames = map[string]bool{"228980": true, "1070560": true, "1391110": true, "1628350": true, "431960": true, "250820": true, "1493710": true, "1905180": true}

// coverBudget: al massimo ~12 MB di copertine dal disco, le altre arrivano da internet.
var coverBudget int

func scanSteam() []gameEntry {
	coverBudget = 12 << 20
	root := steamRoot()
	if root == "" {
		return nil
	}
	libs := []string{root}
	if b, err := os.ReadFile(filepath.Join(root, "steamapps", "libraryfolders.vdf")); err == nil {
		libs = append(libs, vdfValues(b, "path")...)
	}
	seen := map[string]bool{}
	var out []gameEntry
	for _, l := range libs {
		dir := filepath.Join(filepath.Clean(l), "steamapps")
		if seen[strings.ToLower(dir)] {
			continue
		}
		seen[strings.ToLower(dir)] = true
		files, _ := filepath.Glob(filepath.Join(dir, "appmanifest_*.acf"))
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				continue
			}
			ids, names := vdfValues(b, "appid"), vdfValues(b, "name")
			gdir := ""
			// H03 (3.3.3): installdir vuoto vale come mancante (altrimenti sarebbe la cartella "common" intera)
			if inst := vdfValues(b, "installdir"); len(inst) > 0 && strings.TrimSpace(inst[0]) != "" {
				gdir = filepath.Join(dir, "common", inst[0])
			}
			if len(ids) == 0 || len(names) == 0 || steamNotGames[ids[0]] {
				continue
			}
			// V1 (3.3.3, V05-3): solo i giochi installati davvero. Un gioco in coda o a metà del primo
			// download non ha il segno "installato" (StateFlags 4) né la sua cartella: il tasto Gioca
			// farebbe partire il download invece del gioco.
			if gdir != "" && !dirExists(gdir) {
				continue
			}
			// V7 (G1-3): mentre Steam AGGIORNA un gioco il segno 4 può mancare (1026, 1030...): il gioco
			// resta. Sparisce solo se non è mai stato installato del tutto.
			sf, bid := "", ""
			if v := vdfValues(b, "StateFlags"); len(v) > 0 {
				sf = v[0]
			}
			if v := vdfValues(b, "buildid"); len(v) > 0 {
				bid = v[0]
			}
			// H03 (3.3.3): senza installdir la cartella non si può controllare: decide solo buildid (prima
			// un gioco installato con il manifest senza installdir e senza il segno 4 spariva)
			if steamMaiInstallato(sf, bid, gdir == "" || dirConFile(gdir)) {
				continue
			}
			n := names[0]
			ln := strings.ToLower(n)
			if strings.Contains(ln, "redistributable") || strings.Contains(ln, "steamvr") || strings.HasPrefix(ln, "proton") || strings.Contains(ln, "steam linux runtime") || strings.Contains(ln, "dedicated server") {
				continue
			}
			var size, played int64
			if s := vdfValues(b, "SizeOnDisk"); len(s) > 0 {
				fmt.Sscan(s[0], &size)
			}
			if s := vdfValues(b, "LastPlayed"); len(s) > 0 {
				fmt.Sscan(s[0], &played)
			}
			img := ""
			if coverBudget > 0 {
				img = steamCover(root, ids[0])
				coverBudget -= len(img)
			}
			cdn := "https://shared.cloudflare.steamstatic.com/store_item_assets/steam/apps/" + ids[0] + "/"
			if img == "" {
				img = cdn + "library_600x900.jpg"
			}
			out = append(out, gameEntry{ID: "steam:" + ids[0], Name: n, Store: "Steam", Size: size, Played: played, Img: img, ImgAlt: cdn + "header.jpg", launch: "steam://rungameid/" + ids[0], dir: gdir, steamApp: ids[0]})
		}
	}
	return out
}

func scanEpic() []gameEntry {
	dir := filepath.Join(os.Getenv("ProgramData"), "Epic", "EpicGamesLauncher", "Data", "Manifests")
	files, _ := filepath.Glob(filepath.Join(dir, "*.item"))
	var out []gameEntry
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var m struct {
			DisplayName, AppName, CatalogNamespace, CatalogItemId, InstallLocation string
			InstallSize                                                            int64
			AppCategories                                                          []string
			BIsIncompleteInstall                                                   bool `json:"bIsIncompleteInstall"`
		}
		if json.Unmarshal(b, &m) != nil || m.AppName == "" || m.DisplayName == "" {
			continue
		}
		isGame := len(m.AppCategories) == 0
		for _, c := range m.AppCategories {
			if c == "games" {
				isGame = true
			}
		}
		// V1 (3.3.3, V05-3): un gioco Epic a metà installazione non è ancora giocabile
		if !isGame || m.BIsIncompleteInstall || (m.InstallLocation != "" && !dirExists(m.InstallLocation)) {
			continue
		}
		id := url.PathEscape(m.CatalogNamespace + ":" + m.CatalogItemId + ":" + m.AppName)
		out = append(out, gameEntry{ID: "epic:" + m.AppName, Name: m.DisplayName, Store: "Epic", Size: m.InstallSize,
			launch: "com.epicgames.launcher://apps/" + id + "?action=launch&silent=true", dir: m.InstallLocation})
	}
	return out
}

// riotClient: il programma Riot Client installato ("" se non c'è).
func riotClient() string {
	pd := os.Getenv("ProgramData")
	if b, err := os.ReadFile(filepath.Join(pd, "Riot Games", "RiotClientInstalls.json")); err == nil {
		var m map[string]interface{}
		if json.Unmarshal(b, &m) == nil {
			for _, k := range []string{"rc_default", "rc_live"} {
				if s, ok := m[k].(string); ok && fileExists(s) {
					return s
				}
			}
		}
	}
	return ""
}

// epicExe: il programma di Epic Games Launcher, dal comando registrato per i suoi indirizzi.
func epicExe() string {
	k, err := registry.OpenKey(registry.CLASSES_ROOT, `com.epicgames.launcher\shell\open\command`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, err := k.GetStringValue("")
	if err != nil {
		return ""
	}
	v = strings.TrimSpace(v)
	if strings.HasPrefix(v, `"`) {
		if i := strings.Index(v[1:], `"`); i > 0 {
			v = v[1 : i+1]
		}
	} else if i, f := maiuscole.Indice(v, ".exe"); i > 0 { // indici del testo vero (D2)
		v = v[:f]
	}
	if !fileExists(v) {
		return ""
	}
	return v
}

// epicInstallato: c'è Epic Games Launcher (ha registrato i suoi indirizzi com.epicgames.launcher://).
func epicInstallato() bool {
	k, err := registry.OpenKey(registry.CLASSES_ROOT, `com.epicgames.launcher\shell\open\command`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	k.Close()
	return true
}

func scanRiot() []gameEntry {
	pd := os.Getenv("ProgramData")
	client := riotClient()
	if client == "" {
		return nil
	}
	products := []struct{ id, name string }{{"league_of_legends", "League of Legends"}, {"valorant", "VALORANT"}, {"bacon", "Legends of Runeterra"}, {"lion", "2XKO"}}
	var out []gameEntry
	for _, p := range products {
		meta := filepath.Join(pd, "Riot Games", "Metadata", p.id+".live", p.id+".live.product_settings.yaml")
		if !fileExists(meta) {
			continue
		}
		ico := fileDataURI(filepath.Join(pd, "Riot Games", "Metadata", p.id+".live", p.id+".live.ico"), "image/x-icon", 2<<20)
		gdir := ""
		if b, err := os.ReadFile(meta); err == nil {
			if m := riotPathRe.FindSubmatch(b); m != nil {
				gdir = filepath.Clean(strings.ReplaceAll(string(m[1]), "/", `\`))
			}
		}
		out = append(out, gameEntry{ID: "riot:" + p.id, Name: p.name, Store: "Riot", Img: ico, exe: client, exeArgs: "--launch-product=" + p.id + " --launch-patchline=live", dir: gdir})
	}
	return out
}

// steamCover cerca la copertina già scaricata da Steam sul PC (così si vede anche senza internet).
func steamCover(root, id string) string {
	lc := filepath.Join(root, "appcache", "librarycache")
	var cands []string
	// Steam nuovo: library_capsule.jpg (verticale) e library_header.jpg, dentro <appid>\<codice>\.
	for _, name := range []string{"library_600x900.jpg", "library_600x900_2x.jpg", "library_capsule.jpg", "library_header.jpg", "header.jpg"} {
		cands = append(cands, filepath.Join(lc, id+"_"+name), filepath.Join(lc, id, name))
		if m, _ := filepath.Glob(filepath.Join(lc, id, "*", name)); len(m) > 0 {
			cands = append(cands, m...)
		}
	}
	for _, c := range cands {
		if d := fileDataURI(c, "image/jpeg", 300<<10); d != "" {
			return d
		}
	}
	return ""
}

func fileDataURI(path, mime string, max int64) string {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() || st.Size() == 0 || st.Size() > max {
		return ""
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b)
}

// steamMaiInstallato (pura): un gioco Steam da non mostrare perché non è mai stato installato del
// tutto. Con il segno "installato" (StateFlags 4), o senza StateFlags leggibile, il gioco c'è. Senza il
// segno lo nascondo solo se è al primo download o in coda: nessuna versione installata (buildid 0 o
// mancante) oppure la cartella del gioco senza file. Un aggiornamento (buildid già presente e file
// nella cartella) non lo fa sparire.
func steamMaiInstallato(stateFlags, buildid string, cartellaConFile bool) bool {
	v, err := strconv.ParseUint(strings.TrimSpace(stateFlags), 10, 32)
	if err != nil || v&4 != 0 {
		return false
	}
	b := strings.TrimSpace(buildid)
	return !cartellaConFile || b == "" || strings.Trim(b, "0") == ""
}

// dirConFile: la cartella esiste e dentro c'è almeno un file o una cartella.
func dirConFile(p string) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	n, _ := f.Readdirnames(1)
	return len(n) > 0
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

var scanLibMu sync.Mutex

func scanLibrary() {
	scanLibMu.Lock()
	locked := true
	defer func() {
		if locked { // anche se qualcosa va storto a metà, la libreria non resta bloccata
			scanLibMu.Unlock()
		}
	}()
	all := collectLibrary()
	gen := libGen.Add(1)
	publishLibrary(all)
	scanLibMu.Unlock()
	locked = false
	// poi le copertine che mancano, da Steam (se c'è internet), senza tenere ferma la libreria
	if fillCovers(all) && libGen.Load() == gen {
		publishLibrary(all)
	}
}

// libReady: la libreria è già stata cercata almeno una volta (dalla pagina Giochi o in sottofondo).
var libReady atomic.Bool

// scanLibraryQuiet: cerca i giochi in sottofondo, senza copertine e senza mandare niente alla
// finestra. Serve solo a riconoscere i giochi della libreria (Battle.net, GOG, C:\Games, aggiunti
// a mano...) anche se non hai ancora aperto la pagina Giochi. Se la libreria c'è già, non fa niente.
func scanLibraryQuiet() {
	scanLibMu.Lock()
	defer scanLibMu.Unlock()
	if libReady.Load() {
		return
	}
	storeLibrary(collectLibrary())
}

// collectLibrary: cerca tutti i giochi del PC (launcher, Programmi installati, cartelle, aggiunti a mano).
func collectLibrary() []gameEntry {
	// 3.3.5: 25 secondi invece di 12: con un disco lento mancavano dei giochi
	deadline := time.Now().Add(25 * time.Second)
	un := readUninstall()
	all := append(append(scanSteam(), scanEpic()...), scanRiot()...)
	all = append(all, scanGOG(un)...)
	all = append(all, scanUbisoft(un)...)
	all = append(all, scanXbox()...)
	// cartelle già prese dai launcher: non le ricontrollo
	known := map[string]bool{}
	addKnown := func(d string) {
		if d != "" {
			known[strings.ToLower(strings.TrimRight(filepath.Clean(d), `\`))] = true
		}
	}
	for _, g := range all {
		addKnown(g.dir)
	}
	// EA, Battle.net, Rockstar, Amazon e i giochi che si riconoscono dal motore, da "Programmi installati"
	for _, e := range un {
		store, launch := storeFromUninstall(e)
		loc := strings.TrimRight(filepath.Clean(e.loc), `\`)
		if time.Now().After(deadline) {
			break
		}
		if e.loc == "" || len(loc) <= 3 || isBroadDir(loc) || !dirExists(loc) || known[strings.ToLower(loc)] || insideKnown(strings.ToLower(loc), known) || notGameNameRe.MatchString(e.name) {
			continue
		}
		if strings.HasPrefix(strings.ToLower(e.key[strings.LastIndex(e.key, `\`)+1:]), "steam app ") || strings.HasPrefix(strings.ToLower(e.key[strings.LastIndex(e.key, `\`)+1:]), "uplay install ") {
			continue
		}
		if store == "" {
			if !looksLikeGame(loc) {
				continue
			}
			store = "Altro"
		}
		g := gameEntry{ID: "reg:" + shortHash(e.key), Name: e.name, Store: store, Size: e.size, launch: launch, dir: loc, uninstKey: e.key}
		if launch == "" {
			g.exe = gameDirExe(loc)
			if g.exe == "" {
				continue
			}
		}
		g.Icon = g.exe
		if e.icon != "" {
			g.Icon = e.icon
		}
		all = append(all, g)
		addKnown(loc)
	}
	all = append(all, scanFolders(known, deadline)...)
	custom := customGames()
	for _, c := range custom {
		dup := false
		for _, g := range all {
			if strings.EqualFold(g.exe, c.exe) {
				dup = true
			}
		}
		if !dup {
			all = append(all, c)
		}
	}
	// copertine di Epic già sul PC
	if ec := epicCovers(); len(ec) > 0 {
		for i := range all {
			if all[i].Store == "Epic" && all[i].Img == "" {
				if c, ok := ec[strings.TrimPrefix(all[i].ID, "epic:")]; ok {
					all[i].Img, all[i].ImgAlt = c[0], c[1]
					if all[i].Img == "" {
						all[i].Img = c[1]
					}
				}
			}
		}
	}
	// niente doppioni (stesso gioco trovato due volte)
	uniq := all[:0]
	ids := map[string]bool{}
	for _, g := range all {
		if !ids[g.ID] {
			ids[g.ID] = true
			uniq = append(uniq, g)
		}
	}
	all = togliDoppioniTrovati(uniq)
	for i := range all {
		if isBroadDir(all[i].dir) {
			all[i].dir = ""
		}
		switch all[i].Store {
		case "Steam", "Riot", "Epic", "Xbox":
			all[i].Uninst = true
		default:
			all[i].Uninst = all[i].uninstKey != ""
		}
	}
	sort.Slice(all, func(i, j int) bool { return strings.ToLower(all[i].Name) < strings.ToLower(all[j].Name) })
	return all
}

// togliDoppioniTrovati (3.3.3, P81): un gioco di un negozio (Xbox, Steam, Epic...) trovato anche come
// "Trovato sul PC" (Schedule I) compare una volta sola: tolgo quello "Altro" con lo stesso nome
// (solo lettere e cifre) o con la stessa cartella. I giochi aggiunti a mano restano sempre.
func togliDoppioniTrovati(all []gameEntry) []gameEntry {
	nomi := map[string]bool{}
	cartelle := map[string]bool{}
	for _, g := range all {
		if g.Store == "Altro" || g.Store == "Mano" || strings.HasPrefix(g.ID, "man:") {
			continue
		}
		if n := normTitle(g.Name); len(n) >= 3 {
			nomi[n] = true
		}
		if g.dir != "" {
			cartelle[strings.ToLower(strings.TrimRight(filepath.Clean(g.dir), `\`))] = true
		}
	}
	out := all[:0]
	for _, g := range all {
		if g.Store == "Altro" && !strings.HasPrefix(g.ID, "man:") {
			d := ""
			if g.dir != "" {
				d = strings.ToLower(strings.TrimRight(filepath.Clean(g.dir), `\`))
			}
			if nomi[normTitle(g.Name)] || (d != "" && cartelle[d]) {
				continue
			}
		}
		out = append(out, g)
	}
	return out
}

var libGen atomic.Int64

// publishLibrary: manda la libreria alla finestra, rileggendo ogni volta nascosti e giochi aggiunti a mano
// (così un gioco nascosto mentre arrivavano le copertine non ricompare).
func publishLibrary(all []gameEntry) {
	emitRaw("onLibrary", storeLibrary(all))
}

// storeLibrary: mette i giochi trovati nella libreria di Tasso (con nascosti e giochi aggiunti a
// mano riletti dalle impostazioni) e restituisce la lista da mostrare.
func storeLibrary(all []gameEntry) []gameEntry {
	setMu.Lock()
	hidden := map[string]bool{}
	for _, h := range settings.HiddenGames {
		hidden[h] = true
	}
	man := map[string]bool{}
	for _, c := range settings.CustomGames {
		man["man:"+shortHash(c.Exe)] = true
	}
	played := map[string]int64{}
	for k, v := range settings.GamePlayed {
		played[k] = v
	}
	setMu.Unlock()
	out := make([]gameEntry, 0, len(all))
	for _, g := range all {
		if strings.HasPrefix(g.ID, "man:") && !man[g.ID] {
			continue
		}
		g.Hidden = hidden[g.ID]
		if p := played[g.ID]; p > g.Played {
			g.Played = p
		}
		out = append(out, g)
	}
	libMu.Lock()
	library = map[string]gameEntry{}
	for _, g := range out {
		library[g.ID] = g
	}
	libMu.Unlock()
	traduce.LibreriaCambiata() // giochi aggiunti, tolti o rinominati: subito nomi da non tradurre (dopo libMu)
	libReady.Store(true)
	return out
}

// launchGame avvia solo un gioco trovato dalla scansione (niente indirizzi arbitrari dalla pagina).
func launchGame(id string) string {
	libMu.Lock()
	g, ok := library[id]
	libMu.Unlock()
	if !ok {
		return "Gioco non trovato: aggiorna la libreria."
	}
	if g.exe != "" {
		// Sempre tramite collegamento (anche senza argomenti), così il gioco parte dalla sua cartella.
		args := g.exeArgs
		if args == "" {
			args = " "
		}
		if !openUser(g.exe, args) {
			return "Non riesco ad avviare " + g.Name + "."
		}
		markPlayed(id)
		return "ok"
	}
	if g.launch == "" {
		return "Non so come avviare " + g.Name + "."
	}
	// V1 (3.3.3, V05-2): se il launcher (steam://, com.epicgames.launcher://...) non è più registrato in
	// Windows non parte niente: lo dico invece di "Avvio..." e non lo segno tra i giocati
	if !protocolloRegistrato(g.launch) {
		return "Non riesco ad avviare " + g.Name + ": il suo launcher non risulta installato."
	}
	openURL(g.launch)
	markPlayed(id)
	return "ok"
}

// schemiInterniWindows: indirizzi che apre Windows stesso (Esplora file, Impostazioni, Store) e che non
// hanno una voce shell\open\command in HKCR: ci sono sempre. V7 (G1-2): "shell:AppsFolder\..." dei
// giochi Xbox/Game Pass prima risultava "launcher non installato".
var schemiInterniWindows = map[string]bool{
	"shell": true, "file": true, "ms-settings": true, "ms-windows-store": true, "ms-gamingoverlay": true,
	"ms-gamebar": true, "xbox": true, "ms-xbl-multiplayer": true,
}

// schemaDaControllare (pura): lo schema del launcher esterno da cercare in HKCR, "" se l'indirizzo
// non va controllato (http, percorsi "C:\...", schemi interni di Windows, niente ":").
func schemaDaControllare(u string) string {
	i := strings.Index(u, ":")
	if i <= 0 {
		return ""
	}
	schema := strings.ToLower(u[:i])
	// una lettera sola = percorso con l'unità ("C:\..."), non un protocollo
	if len(schema) == 1 || schema == "http" || schema == "https" || schemiInterniWindows[schema] || strings.ContainsAny(schema, `\/ `) {
		return ""
	}
	return schema
}

// protocolloRegistrato: per un indirizzo "schema://..." (non http) Windows sa con cosa aprirlo. Gli
// altri indirizzi (e uno schema che non si legge) contano come registrati: decide Windows.
// Si controllano davvero solo i launcher esterni (steam, com.epicgames.launcher, uplay, amazon-games...).
func protocolloRegistrato(u string) bool {
	schema := schemaDaControllare(u)
	if schema == "" {
		return true
	}
	k, err := registry.OpenKey(registry.CLASSES_ROOT, schema+`\shell\open\command`, registry.QUERY_VALUE)
	if err != nil {
		return err != registry.ErrNotExist
	}
	k.Close()
	return true
}

// uninstallGame (3.1): disinstalla un gioco della libreria con il programma ufficiale del suo launcher,
// che chiede sempre conferma. Per gli altri negozi e i giochi installati a mano usa il loro disinstallatore
// da "Programmi installati": quelli dell'utente (HKCU) partono come utente normale.
// Risposta: "ok:<messaggio>" se è partito, altrimenti il messaggio d'errore.
func uninstallGame(id string) string {
	libMu.Lock()
	g, ok := library[id]
	libMu.Unlock()
	if !ok {
		return "Gioco non trovato: aggiorna la libreria."
	}
	switch g.Store {
	case "Steam":
		appid := strings.TrimPrefix(g.ID, "steam:")
		if appid == "" || strings.Trim(appid, "0123456789") != "" {
			return "Non riesco a trovare il gioco in Steam."
		}
		openURL("steam://uninstall/" + appid)
		return "ok:Steam ti chiede conferma: premi Disinstalla nella sua finestra."
	case "Riot":
		prod := strings.TrimPrefix(g.ID, "riot:")
		if g.exe == "" || prod == "" || strings.Trim(prod, "abcdefghijklmnopqrstuvwxyz_") != "" {
			return "Non trovo il programma di Riot."
		}
		if !openUser(g.exe, "--uninstall-product="+prod+" --uninstall-patchline=live") {
			return "Non riesco ad aprire il programma di Riot."
		}
		return "ok:Si apre Riot: conferma la disinstallazione nella sua finestra."
	case "Xbox":
		openURL("ms-settings:appsfeatures")
		return "ok:Si aprono le Impostazioni di Windows: cerca " + g.Name + " nell'elenco e premi Disinstalla."
	case "Epic":
		openURL("com.epicgames.launcher://store/library")
		return "ok:Si apre Epic Games. Nella Libreria clicca i tre puntini (…) sotto il gioco e scegli Disinstalla."
	}
	if g.uninstKey != "" && uninstallKeyRe.MatchString(g.uninstKey) {
		// Voci dell'utente (HKCU): il disinstallatore parte come utente normale, mai da amministratore.
		if strings.HasPrefix(strings.ToUpper(g.uninstKey), `HKEY_CURRENT_USER\`) {
			if exe, args := userUninstallCmd(g.uninstKey); exe != "" && openUser(exe, args) {
				return "ok:Si apre il programma di disinstallazione del gioco: segui le sue finestre."
			}
			return "Non riesco ad aprire il programma di disinstallazione del gioco."
		}
		if async("uninstall", func() { uninstallProgram(g.uninstKey) }) == "busy" {
			return "Aspetta che finisca la disinstallazione in corso."
		}
		// 3.3.3 (G3-3-F): qui il programma non è ancora partito (lo avvia uninstallProgram, che dice
		// "non sono riuscito" se lo script non parte): niente "si apre" come cosa già fatta.
		return "ok:Sto aprendo il programma di disinstallazione del gioco: segui le sue finestre. Se non si apre, te lo dico."
	}
	if !g.Uninst {
		return "Questo gioco non ha un programma di disinstallazione: puoi toglierlo dalla libreria con \"Nascondi\"."
	}
	return "Non so come disinstallare " + g.Name + "."
}

// ---------------- Ottimizza prima di giocare ----------------

type heavyProc struct {
	Pid     uint32 `json:"pid"`
	Name    string `json:"name"`
	MB      int64  `json:"mb"`
	Suggest bool   `json:"suggest"`
	Window  bool   `json:"window"`
	path    string
	Exe     string `json:"exe"` // per l'icona
}

// Mai da chiudere: Windows, driver, antivirus, Tasso stesso, audio e voce.
var neverClose = map[string]bool{
	"system": true, "registry": true, "smss.exe": true, "csrss.exe": true, "wininit.exe": true, "winlogon.exe": true, "services.exe": true,
	"lsass.exe": true, "svchost.exe": true, "dwm.exe": true, "explorer.exe": true, "fontdrvhost.exe": true, "sihost.exe": true,
	"taskhostw.exe": true, "ctfmon.exe": true, "searchhost.exe": true, "startmenuexperiencehost.exe": true, "shellexperiencehost.exe": true,
	"runtimebroker.exe": true, "audiodg.exe": true, "msmpeng.exe": true, "nissrv.exe": true, "securityhealthservice.exe": true,
	"memory compression": true, "secure system": true, "tasso.exe": true, "msedgewebview2.exe": true, "conhost.exe": true,
	"nvcontainer.exe": true, "nvdisplay.container.exe": true, "amdrsserv.exe": true, "radeonsoftware.exe": true, "igfxem.exe": true,
	"claude.exe": true, "discord.exe": true, "steam.exe": true, "steamwebhelper.exe": true, "epicgameslauncher.exe": true, "riotclientservices.exe": true,
	"vgc.exe": true, "vgtray.exe": true, "easyanticheat.exe": true, "beservice.exe": true, "textinputhost.exe": true, "lockapp.exe": true,
	"spoolsv.exe": true, "wudfhost.exe": true, "dashost.exe": true, "smartscreen.exe": true, "sgrmbroker.exe": true,
	// launcher e client dei giochi
	"battle.net.exe": true, "agent.exe": true, "eadesktop.exe": true, "eabackgroundservice.exe": true, "ubisoftconnect.exe": true,
	"upc.exe": true, "galaxyclient.exe": true, "gogalaxy.exe": true, "riotclientux.exe": true, "riotclientuxrender.exe": true,
	"leagueclient.exe": true, "leagueclientux.exe": true, "leagueclientuxrender.exe": true, "xboxapp.exe": true, "xboxpcapp.exe": true,
	"gamingservices.exe": true, "gamebar.exe": true, "gamebarftserver.exe": true,
	// antivirus
	"avastui.exe": true, "avgui.exe": true, "bdagent.exe": true, "egui.exe": true, "avpui.exe": true, "avp.exe": true, "mbam.exe": true,
	"mbamtray.exe": true, "mcuicnt.exe": true, "nortonui.exe": true, "ns.exe": true, "kaspersky.exe": true,
	// driver, periferiche, registrazione
	"nvidia app.exe": true, "nvidia overlay.exe": true, "nvidia share.exe": true, "nvcplui.exe": true, "lghub.exe": true,
	"lghub_agent.exe": true, "lghub_system_tray.exe": true, "icue.exe": true, "obs64.exe": true, "streamdeck.exe": true,
	"razer synapse 3.exe": true, "razercentralservice.exe": true, "msiafterburner.exe": true, "rtss.exe": true,
	// streaming e registrazione: mai chiusi, servono per trasmettere la partita
	"obs32.exe": true, "streamlabs obs.exe": true, "streamlabs desktop.exe": true, "xsplit.core.exe": true, "xsplit.broadcaster.exe": true,
	"twitchstudio.exe": true, "twitch studio.exe": true, "medal.exe": true, "outplayed.exe": true, "overwolf.exe": true,
	"streamer.bot.exe": true, "elgato 4k capture utility.exe": true, "camera hub.exe": true, "elgatostudio.exe": true,
	"voicemeeter.exe": true, "voicemeeterpro.exe": true, "voicemeeter8x64.exe": true, "voicemeeter8.exe": true, "nvidia broadcast.exe": true,
	"amdrssrcext.exe": true, "radeonsoftwarecli.exe": true, "nvsphelper64.exe": true, "nvoawrappercache.exe": true,
	"vlc.exe": true, "spotify.exe": true, "discordptb.exe": true, "discordcanary.exe": true, "teamspeak.exe": true, "ts3client_win64.exe": true,
	// 3.3.3 (P28): chiusi romperebbero audio, controller, diretta o le temperature di Tasso
	"steelseriesgg.exe": true, "steelseriessonar.exe": true, "wavelink.exe": true, "voicemod.exe": true, "voicemoddesktop.exe": true,
	"nahimicsvc64.exe": true, "nahimicsvc32.exe": true, "ds4windows.exe": true, "rewasdengine.exe": true, "rewasdtray.exe": true,
	"losslessscaling.exe": true, "sunshine.exe": true, "parsecd.exe": true, "trackir5.exe": true, "armourycrate.exe": true,
	"armourycrate.service.exe": true, "hwinfo64.exe": true, "hwinfo32.exe": true,
}

// programmiInChiamata (3.3.3, P27-F): i programmi che stanno usando microfono o webcam adesso, con il
// nome fatto solo di lettere e cifre ("ms-teams" e il pacchetto "MSTeams" diventano "msteams").
// Una chiamata con la finestra nascosta non si chiude mai.
func programmiInChiamata() map[string]bool {
	out := map[string]bool{}
	for _, cosa := range []string{"microphone", "webcam"} {
		for _, v := range inUsoTutti(cosa) {
			if n := normTitle(nomeProgramma(v.Nome)); n != "" {
				out[n] = true
			}
		}
	}
	return out
}

// inChiamata: exe ("teams.exe") è fra quelli di programmiInChiamata.
func inChiamata(exe string, chiamata map[string]bool) bool {
	n := normTitle(strings.TrimSuffix(strings.ToLower(exe), ".exe"))
	return n != "" && chiamata[n]
}

// Programmi in background che di solito si possono chiudere senza problemi mentre giochi.
var suggestClose = map[string]bool{
	"onedrive.exe": true, "teams.exe": true, "ms-teams.exe": true, "skype.exe": true, "acrobat.exe": true, "acrord32.exe": true, "adobe desktop service.exe": true,
	"creative cloud.exe": true, "dropbox.exe": true, "googledrivefs.exe": true, "icloudservices.exe": true, "zoom.exe": true,
	"outlook.exe": true, "winword.exe": true, "excel.exe": true, "powerpnt.exe": true, "phoneexperiencehost.exe": true, "widgets.exe": true,
}

// Solo questi (sincronizzazione e chat in background) si possono chiudere "di forza" se non rispondono:
// non hanno documenti aperti da perdere.
var forceOK = map[string]bool{
	"onedrive.exe": true, "teams.exe": true, "ms-teams.exe": true, "skype.exe": true, "dropbox.exe": true,
	"googledrivefs.exe": true, "icloudservices.exe": true, "zoom.exe": true, "phoneexperiencehost.exe": true, "widgets.exe": true,
}

var (
	pGetProcMem = windows.NewLazySystemDLL("psapi.dll").NewProc("GetProcessMemoryInfo")
	boostMu     sync.Mutex
	boostClosed []string // programmi chiusi da riaprire a fine partita
)

type procMemCounters struct {
	cb, PageFaultCount                                 uint32
	PeakWorkingSetSize, WorkingSetSize                 uintptr
	QuotaPeakPagedPoolUsage, QuotaPagedPoolUsage       uintptr
	QuotaPeakNonPagedPoolUsage, QuotaNonPagedPoolUsage uintptr
	PagefileUsage, PeakPagefileUsage                   uintptr
}

func listHeavy() []heavyProc {
	withWin := pidsWithWindow(200, 150)
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	self := uint32(os.Getpid())
	chiamata := programmiInChiamata() // P27-F: Teams/Zoom/Skype in chiamata non si spuntano
	byName := map[string]*heavyProc{}
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		name := windows.UTF16ToString(pe.ExeFile[:])
		ln := strings.ToLower(name)
		if pe.ProcessID == self || pe.ProcessID <= 4 || neverClose[ln] || !stessaSessione(pe.ProcessID) {
			continue
		}
		h, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pe.ProcessID)
		if e != nil {
			continue
		}
		var pmc procMemCounters
		pmc.cb = uint32(unsafe.Sizeof(pmc))
		pGetProcMem.Call(uintptr(h), uintptr(unsafe.Pointer(&pmc)), uintptr(pmc.cb))
		windows.CloseHandle(h)
		path := processPath(pe.ProcessID)
		lp := strings.ToLower(path)
		if path == "" || strings.HasPrefix(lp, strings.ToLower(os.Getenv("SystemRoot"))+`\`) {
			continue // programmi di Windows: non si toccano
		}
		mb := int64(pmc.WorkingSetSize / (1024 * 1024))
		hp := byName[ln]
		if hp == nil {
			hp = &heavyProc{Pid: pe.ProcessID, Name: senzaExe(name), path: path, Exe: path, Suggest: suggestClose[ln] && !inChiamata(ln, chiamata)}
			byName[ln] = hp
		}
		hp.MB += mb
		if withWin[pe.ProcessID] {
			hp.Window = true
		}
	}
	var out []heavyProc
	for _, hp := range byName {
		if hp.MB >= 150 || (hp.Suggest && hp.MB >= 40) {
			out = append(out, *hp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].MB > out[j].MB })
	if len(out) > 25 {
		out = out[:25]
	}
	boostMu.Lock()
	lastHeavy = map[string]string{}
	for _, h := range out {
		lastHeavy[strings.ToLower(h.Name)] = h.path
	}
	boostMu.Unlock()
	return out
}

var lastHeavy = map[string]string{}

func boostScan() {
	emit("onBoostList", listHeavy())
}

// boostStart chiude con gentilezza i programmi scelti (come la X della finestra, così ti chiedono
// di salvare se serve) e mette la modalità Gaming. Mai chiusure forzate di programmi con finestre.
func boostStart(names []string) {
	setMu.Lock()
	paused := settings.Paused
	setMu.Unlock()
	if paused {
		emit("onBoostDone", map[string]interface{}{"ok": false, "msgs": []string{"Tasso è spento: riaccendilo per ottimizzare."}, "active": false})
		return
	}
	var closed, msgs []string
	chiamata := programmiInChiamata()
	for _, n := range names {
		ln := strings.TrimSuffix(strings.ToLower(n), ".exe")
		boostMu.Lock()
		path, ok := lastHeavy[ln]
		boostMu.Unlock()
		if !ok || neverClose[ln+".exe"] {
			continue
		}
		if inChiamata(ln+".exe", chiamata) { // P27-F
			msgs = append(msgs, n+" sta usando il microfono o la webcam: lo lascio aperto.")
			continue
		}
		if closeGently(ln + ".exe") {
			closed = append(closed, path)
			msgs = append(msgs, "Chiuso: "+n)
		} else {
			msgs = append(msgs, n+" non si è chiuso (forse ti chiede di salvare): lascialo o chiudilo tu.")
		}
	}
	setMu.Lock()
	prev := settings.Mode
	setMu.Unlock()
	boostMu.Lock()
	boostClosed = append(boostClosed, closed...)
	boostMu.Unlock()
	if prev != "gaming" && prev != "fps" {
		// 3.3.4: "originale" non ha uno script suo ma resta "originale" (come boostOnOpt): a fine
		// partita setModeBoost la rimette e la modalità torna a chiamarsi com'era.
		if _, ok := modeScripts[prev]; !ok && prev != "originale" {
			prev = "normale"
		}
		updateSettings(func(s *Settings) { s.ModeBeforeBoost = prev })
		if !setMode("gaming") {
			// sorpresa-59: mai "Pronto: modalità Gaming attiva" se la modalità non è partita.
			updateSettings(func(s *Settings) { s.ModeBeforeBoost = "" })
			frase := "La modalità Gaming non è partita: riprova."
			if len(closed) > 0 {
				frase = "La modalità Gaming non è partita. Premi \"Fine partita\" per riaprire i programmi che ho chiuso."
			}
			emit("onBoostDone", map[string]interface{}{"ok": false, "msgs": append([]string{frase}, msgs...), "active": len(closed) > 0})
			return
		}
	}
	emit("onBoostDone", map[string]interface{}{"ok": true, "msgs": msgs, "active": true})
}

// boostEnd: fine partita, rimette la modalità di prima e riapre i programmi chiusi.
func boostEnd() {
	boostMu.Lock()
	closed := boostClosed
	boostClosed = nil
	boostMu.Unlock()
	setMu.Lock()
	back := settings.ModeBeforeBoost
	cur := settings.Mode
	setMu.Unlock()
	// sorpresa-59: quello che non è riuscito si dice per primo (la scritta sotto il tasto mostra il primo
	// messaggio quando ok è false), mai "Fatto: tutto com'era prima." se qualcosa non è tornato.
	var falliti, msgs []string
	if back != "" {
		updateSettings(func(s *Settings) { s.ModeBeforeBoost = "" })
		if cur == "gaming" && !setModeBoost(back) {
			falliti = append(falliti, "Non sono riuscito a rimettere la modalità di prima: sceglila tu in Avvio del PC.")
		}
	}
	for _, p := range closed {
		if p == "" {
			continue
		}
		nome := senzaExe(filepath.Base(p))
		// Riaperto tramite Esplora file, così parte come un programma normale e non da amministratore.
		if fileExists(p) && openPath(explorerExe(), "\""+p+"\"") {
			msgs = append(msgs, "Riaperto: "+nome)
		} else {
			falliti = append(falliti, "Non ho riaperto: "+nome)
		}
	}
	emit("onBoostDone", map[string]interface{}{"ok": len(falliti) == 0, "msgs": append(falliti, msgs...), "active": false})
}

var (
	pPostMessage = user32.NewProc("PostMessageW")
)

// closeGently manda WM_CLOSE alle finestre del programma; per quelli senza finestra (OneDrive,
// Teams in background) usa la chiusura normale di Windows. Aspetta fino a 8 secondi.
func closeGently(exe string) bool {
	pids := pidsByExe(exe)
	if len(pids) == 0 {
		return true
	}
	wins := windowsOfPids(pids)
	for _, h := range wins {
		pPostMessage.Call(h, 0x0010, 0, 0) // WM_CLOSE
	}
	if len(wins) == 0 {
		for _, pid := range pids { // solo i PID di questa sessione, mai /IM (prenderebbe anche gli altri utenti)
			_, _ = runHidden("taskkill.exe", "/PID", strconv.FormatUint(uint64(pid), 10)) // senza /F: chiusura normale
		}
	}
	for i := 0; i < 16; i++ {
		time.Sleep(500 * time.Millisecond)
		if len(pidsByExe(exe)) == 0 {
			return true
		}
	}
	// Senza finestre visibili (programmi solo in background): li chiudo davvero. 3.3.3 (C1B-15-F, P27):
	// mai se stanno usando microfono o webcam (una chiamata con la finestra nascosta).
	if len(wins) == 0 && forceOK[exe] && !inChiamata(exe, programmiInChiamata()) {
		for _, pid := range pidsByExe(exe) {
			_, _ = runHidden("taskkill.exe", "/PID", strconv.FormatUint(uint64(pid), 10), "/F")
		}
		time.Sleep(time.Second)
		return len(pidsByExe(exe)) == 0
	}
	return false
}

func pidsByExe(exe string) []uint32 {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	var out []uint32
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		if strings.EqualFold(windows.UTF16ToString(pe.ExeFile[:]), exe) && stessaSessione(pe.ProcessID) {
			out = append(out, pe.ProcessID)
		}
	}
	return out
}

// stessaSessione: il processo è della sessione di Tasso (dell'utente che lo usa). Con più utenti
// collegati allo stesso PC, il Boost non chiude né conta mai i programmi degli altri.
func stessaSessione(pid uint32) bool {
	var mia, sua uint32
	if windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &mia) != nil {
		return true
	}
	if windows.ProcessIdToSessionId(pid, &sua) != nil {
		return false
	}
	return mia == sua
}

var (
	winsMu   sync.Mutex
	winsWant map[uint32]bool
	winsOut  []uintptr
	winsCb   = windows.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		if v, _, _ := pIsWindowVisible.Call(hwnd); v == 0 {
			return 1
		}
		var pid uint32
		pGetWindowPid.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if winsWant[pid] {
			winsOut = append(winsOut, hwnd)
		}
		return 1
	})
)

func windowsOfPids(pids []uint32) []uintptr {
	winsMu.Lock()
	defer winsMu.Unlock()
	winsWant = map[uint32]bool{}
	for _, p := range pids {
		winsWant[p] = true
	}
	winsOut = nil
	pEnumWindows.Call(winsCb, 0)
	return winsOut
}

// markPlayed (3.1): ricorda quando hai aperto il gioco da Tasso, per "Giocati di recente".
func markPlayed(id string) {
	now := time.Now().Unix()
	updateSettings(func(s *Settings) {
		if s.GamePlayed == nil {
			s.GamePlayed = map[string]int64{}
		}
		if _, ok := s.GamePlayed[id]; !ok && len(s.GamePlayed) >= 500 {
			// pieno: tolgo il gioco aperto meno di recente per fare spazio
			old, oldT := "", int64(1<<62)
			for k, t := range s.GamePlayed {
				if t < oldT {
					old, oldT = k, t
				}
			}
			delete(s.GamePlayed, old)
		}
		s.GamePlayed[id] = now
	})
	libMu.Lock()
	if g, ok := library[id]; ok {
		g.Played = now
		library[id] = g
	}
	libMu.Unlock()
}
