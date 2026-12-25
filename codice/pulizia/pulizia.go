// Package pulizia: le regole della pulizia che non dipendono da Windows (3.3.2, pulizia più potente).
//
//   - PercorsoPersonale: i percorsi che la cancellazione sicura (cancella_sicura.go) non tocca MAI,
//     qualunque cartella le chieda lo script. È una seconda rete: gli script svuotano solo cartelle
//     di cache, ma se un giorno un percorso sbagliato finisse nella cartella di un profilo, il resto
//     resta lo stesso.
//     Dentro le cartelle dei browser vale una LISTA BIANCA (sorpresa S-01/S-03): si può cancellare
//     SOLO sotto le cartelle di cache note (SottoCache, SottoSitiInstallati), al posto giusto del
//     profilo. Tutto il resto (accessi, cookie, cronologia, estensioni, dati dei siti...) si salta
//     senza bisogno di nominarlo: così nel programma non c'è nessun elenco di nomi di file personali
//     dei browser (agli antivirus un programma che li elenca sembra uno che ruba password).
//   - PSBrowserRoots: le cartelle dei browser e le SOLE sottocartelle di cache che la pulizia svuota.
//     Sta qui (e non nel pacchetto principale) così i test che controllano l'elenco girano anche su Linux.
//
// Gira anche su Linux: go test ./pulizia/
package pulizia

import (
	"hash/fnv"
	"sort"
	"strings"
)

// nomiSempre: nomi protetti dovunque si trovino: i salvataggi dei giochi.
var nomiSempre = map[string]bool{
	"saved games": true, "savegames": true, "savegame": true, "saves": true,
	"savedata": true, "save data": true, "my games": true, // giro 2 (N-06): altri nomi dei salvataggi
}

// impronteSempre: come nomiSempre, ma scritti come impronta FNV-64a del nome in minuscolo, per non
// avere nel programma nomi che gli antivirus associano ai programmi che rubano dati (sorpresa S-01).
// Oggi: la cartella delle chat di Telegram Desktop (il nome è nel test: TestImpronteSempre).
var impronteSempre = map[uint64]bool{0xa0001a5367afc14b: true}

func impronta(s string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))
	return h.Sum64()
}

// cacheAmmesse: SottoCache in minuscolo (lista bianca dentro le cartelle dei browser).
var cacheAmmesse = func() map[string]bool {
	m := map[string]bool{}
	for _, s := range SottoCache {
		m[strings.ToLower(s)] = true
	}
	return m
}()

// swAmmesse: le sottocartelle di "Service Worker" della lista bianca (da SottoSitiInstallati).
var swAmmesse = func() map[string]bool {
	m := map[string]bool{}
	for _, s := range SottoSitiInstallati {
		if i := strings.IndexByte(s, '\\'); i > 0 {
			m[strings.ToLower(s[i+1:])] = true
		}
	}
	return m
}()

// tipo di radice di un browser
const (
	radiceNo       = iota
	radiceBrowser  // la cartella del browser (o del suo "User Data"): profili dentro
	radiceProfili  // la cartella dei profili dei browser della famiglia di Firefox ("Profiles")
	radiceFamigFox // la cartella di un browser della famiglia di Firefox (i profili sono sotto "Profiles")
)

// tipoRadice: il pezzo ln (minuscolo), dopo il pezzo prima, è la cartella di un browser?
// Chromium e derivati (Chrome con tutti i canali, Edge con tutti i canali, Brave, Vivaldi, Yandex,
// Chromium, Opera, Opera GX e qualsiasi altro): "User Data", oppure la cartella del browser stesso
// (così vale anche se "User Data" arriva come nome corto 8.3). Le app con WebView2 (EBWebView) e il
// browser di Steam (htmlcache) sono fatti allo stesso modo. Famiglia di Firefox: Firefox, Waterfox,
// LibreWolf, Floorp, Pale Moon, Thunderbird.
func tipoRadice(prima, ln string, fox bool) int {
	switch {
	case ln == "user data" || ln == "ebwebview" || ln == "htmlcache" || ln == "opera software":
		return radiceBrowser
	case prima == "google" && strings.HasPrefix(ln, "chrome"):
		return radiceBrowser
	case prima == "microsoft" && strings.HasPrefix(ln, "edge") && ln != "edgeupdate" && ln != "edgecore" && ln != "edgewebview":
		return radiceBrowser
	case ln == "bravesoftware" || ln == "vivaldi" || ln == "yandex" || ln == "chromium":
		return radiceBrowser
	case fox && ln == "profiles":
		return radiceProfili
	case (prima == "mozilla" && (ln == "firefox" || ln == "seamonkey")) || ln == "waterfox" || ln == "librewolf" ||
		ln == "floorp" || ln == "thunderbird" || (prima == "moonchild productions" && ln == "pale moon"):
		return radiceFamigFox
	}
	return radiceNo
}

// ForseNomeCorto: il nome sembra un nome corto 8.3 di Windows (es. CODECA~1): da solo non dice quale
// file è. La cancellazione sicura chiede a Windows il nome lungo prima di decidere; dentro le cartelle
// dei browser un nome corto non è mai nella lista bianca, quindi resta protetto comunque.
func ForseNomeCorto(nome string) bool {
	i := strings.IndexByte(nome, '~')
	return i >= 1 && i+1 < len(nome) && nome[i+1] >= '0' && nome[i+1] <= '9'
}

// NomeSempre: il nome (un solo pezzo di percorso) è protetto dovunque (salvataggi dei giochi e simili).
func NomeSempre(nome string) bool {
	n := strings.ToLower(strings.TrimSpace(nome))
	return nomiSempre[n] || impronteSempre[impronta(n)]
}

// CartellaLasciata (giro 4, G4-02): quanti elementi contare come "lasciati" (in uso o bloccati) per una
// sottocartella che la cancellazione sicura prova a svuotare e poi a togliere. Prima una cartella che
// Windows non lasciava aprire (permessi, oltre 256 livelli) restava con tutto dentro senza essere
// contata, e lo script diceva "svuotata". Adesso:
//   - tolta, o fermato per il tempo (lo dice già "mi sono fermato"): 0;
//   - troppo profonda o elenco non aperto: 1 (è rimasta, con quello che ha dentro);
//   - creata da poco (resta apposta, come i file nuovi): 0;
//   - vecchia, non tolta e dentro non è rimasto niente di già contato: 1 (Windows non l'ha tolta).
func CartellaLasciata(troppoProfonda, elencoAperto, vecchia, tolta bool, lasciatiDentro int, fermato bool) int {
	if tolta || fermato {
		return 0
	}
	if troppoProfonda || !elencoAperto {
		return 1
	}
	if vecchia && lasciatiDentro == 0 {
		return 1
	}
	return 0
}

// PercorsoPersonale: il percorso va lasciato stare. Vero se un pezzo è un nome protetto dovunque
// (NomeSempre), oppure se il percorso sta dentro la cartella di un browser e NON passa da una cartella
// di cache della lista bianca, nel posto dove la mette il browser: <radice>\<cache>,
// <radice>\<profilo>\<cache> o <radice>\<profilo>\Default\<cache> (Opera), e lo stesso per
// Service Worker\CacheStorage e Service Worker\ScriptCache. La cartella del browser stessa e i profili
// sono protetti (svuotarli porterebbe via tutto). Dentro una cartella di cache ammessa tutto si può
// togliere (si rifà da sola).
func PercorsoPersonale(p string) bool {
	pezzi := strings.FieldsFunc(p, func(r rune) bool { return r == '\\' || r == '/' })
	for _, n := range pezzi {
		if strings.TrimSpace(n) == ".." {
			return true // un percorso con ".." non si sa dove porta: resta
		}
	}
	// giro 3 (G3-02): si guarda solo la parte DENTRO AppData (o dentro il profilo): il nome della
	// cartella dell'utente e le cartelle sopra il profilo non contano (un utente "Vivaldi", "Saves" o
	// "Yandex" non deve rendere "personale" tutto il suo AppData).
	pezzi = pezzi[inizioDentro(pezzi):]
	radice := -1 // indice del pezzo radice del browser (-1: fuori dai browser)
	fox := false // dentro un browser della famiglia di Firefox (i profili sono sotto "Profiles")
	cache := false
	prima := ""
	for i, n := range pezzi {
		if NomeSempre(n) {
			return true
		}
		ln := strings.ToLower(strings.TrimSpace(n))
		if !cache {
			// una radice vale fuori dai browser o al massimo due cartelle sotto la radice di prima
			// (Chrome\User Data, BraveSoftware\Brave-Browser\User Data, Firefox\Profiles), mai più in fondo
			// (es. una cartella "User Data" dentro un'estensione)
			t := radiceNo
			if radice < 0 || i-radice <= 2 {
				t = tipoRadice(prima, ln, fox)
			}
			switch t {
			case radiceBrowser, radiceProfili:
				radice = i
				prima = ln
				continue
			case radiceFamigFox:
				radice, fox = i, true
				prima = ln
				continue
			}
			if radice >= 0 {
				d := i - radice // 1: <radice>\x, 2: <radice>\<profilo>\x, 3: <radice>\<profilo>\Default\x
				posto := d == 1 || d == 2 || (d == 3 && strings.EqualFold(strings.TrimSpace(pezzi[i-1]), "default"))
				switch {
				case posto && cacheAmmesse[ln]:
					cache = true
				case posto && ln == "service worker" && i+1 < len(pezzi) && swAmmesse[strings.ToLower(strings.TrimSpace(pezzi[i+1]))]:
					cache = true
				}
			}
		}
		prima = ln
	}
	return radice >= 0 && !cache
}

// inizioDentro (giro 3, G3-02): da quale pezzo del percorso cominciare a guardare i nomi. Dopo il
// primo "AppData\Local", "AppData\Roaming" o "AppData\LocalLow" (qualunque cosa ci sia sopra: il
// profilo, il nome dell'utente, un profilo spostato su un altro disco, i profili dei servizi di
// Windows); se non c'è AppData, dopo "<disco>\Users\<nome>" (il nome dell'utente non conta). Altrimenti
// dall'inizio (per esempio la cartella di Steam in Programmi, o i salvataggi su un altro disco).
func inizioDentro(pezzi []string) int {
	for i := 0; i+1 < len(pezzi); i++ {
		if strings.EqualFold(strings.TrimSpace(pezzi[i]), "appdata") {
			switch strings.ToLower(strings.TrimSpace(pezzi[i+1])) {
			case "local", "roaming", "locallow":
				return i + 2
			}
		}
	}
	for i := 0; i+1 < len(pezzi) && i <= 2; i++ {
		if strings.EqualFold(strings.TrimSpace(pezzi[i]), "users") {
			return i + 2
		}
	}
	return 0
}

// RiparazioniIntere (giro 3, G3-01): le cartelle (dentro AppData\Local) che le riparazioni esplicite
// svuotano TUTTE, come nella 3.3.1: il browser interno di Steam ("Steam, Epic o altri launcher non si
// aprono") e quello del nuovo Teams ("Teams lento, bianco o non si apre"). Solo con il comando
// svuota-intera e solo queste cartelle precise; la pulizia normale lì dentro tocca solo la cache.
var RiparazioniIntere = []string{`Steam\htmlcache`, `Packages\MSTeams_8wekyb3d8bbwe\LocalCache\Microsoft\MSTeams`}

// RiparazioniSteam: come RiparazioniIntere, dentro la cartella di Steam (le versioni nuove tengono lì
// il browser interno).
var RiparazioniSteam = []string{`config\htmlcache`, `htmlcache`}

// SottoCache: le sole sottocartelle di un profilo del browser che la pulizia svuota (si rifanno da
// sole). Le stesse scritte in PSBrowserRoots: il test controlla che coincidano.
var SottoCache = []string{"Cache", "Code Cache", "GPUCache", "cache2", "startupCache", "GrShaderCache", "ShaderCache",
	"GraphiteDawnCache", "DawnCache", "DawnGraphiteCache", "DawnWebGPUCache"}

// SottoSitiInstallati: la cache dei siti e delle app web installate (Service Worker). Si svuota solo
// con il browser chiuso del tutto (anche in sottofondo) e solo per i file di più di 7 giorni.
var SottoSitiInstallati = []string{`Service Worker\CacheStorage`, `Service Worker\ScriptCache`}

// PSBrowserRoots: le cartelle dei browser, solo negli script che puliscono o misurano la loro cache
// (prima stava nel preludio di OGNI script: agli antivirus uno script qualsiasi che elenca le cartelle
// dei browser sembra un programma che ruba password). Opera GX sta dentro "Opera Software" come Opera.
const PSBrowserRoots = `
$BrowserRoots = @(
  @{ Label = 'Chrome';  Proc = 'chrome';  Root = (Join-Path $env:LOCALAPPDATA 'Google\Chrome\User Data') },
  @{ Label = 'Edge';    Proc = 'msedge';  Root = (Join-Path $env:LOCALAPPDATA 'Microsoft\Edge\User Data') },
  @{ Label = 'Brave';   Proc = 'brave';   Root = (Join-Path $env:LOCALAPPDATA 'BraveSoftware\Brave-Browser\User Data') },
  @{ Label = 'Vivaldi'; Proc = 'vivaldi'; Root = (Join-Path $env:LOCALAPPDATA 'Vivaldi\User Data') },
  @{ Label = 'Opera';   Proc = 'opera';   Root = (Join-Path $env:APPDATA 'Opera Software') },
  @{ Label = 'Opera';   Proc = 'opera';   Root = (Join-Path $env:LOCALAPPDATA 'Opera Software') },
  @{ Label = 'Firefox'; Proc = 'firefox'; Root = (Join-Path $env:LOCALAPPDATA 'Mozilla\Firefox\Profiles') }
)
function Get-BrowserBases($b) {
  # La cartella del browser, i suoi profili (Default, Profile 1, Opera GX Stable...) e il Default dentro
  # (Opera e Opera GX nuovi). Niente giunzioni.
  $out = @()
  if (-not (Test-Path -LiteralPath $b.Root)) { return $out }
  $out += $b.Root
  foreach ($d in @(Get-ChildItem -LiteralPath $b.Root -Directory -Force -ErrorAction SilentlyContinue)) {
    if ($d.Attributes -band [IO.FileAttributes]::ReparsePoint) { continue }
    $out += $d.FullName
    $def = Join-Path $d.FullName 'Default'
    if (Test-Path -LiteralPath $def -PathType Container) { $out += $def }
  }
  return $out
}
function Get-BrowserCacheDirs($b) {
  # Solo le cartelle di cache che il browser rifà da solo (e Tasso.exe, dentro le cartelle dei
  # browser, cancella solo queste: pulizia.PercorsoPersonale).
  $out = @()
  foreach ($p in @(Get-BrowserBases $b)) {
    foreach ($s in @('Cache', 'Code Cache', 'GPUCache', 'cache2', 'startupCache', 'GrShaderCache', 'ShaderCache', 'GraphiteDawnCache', 'DawnCache', 'DawnGraphiteCache', 'DawnWebGPUCache')) {
      $c = Join-Path $p $s
      if (Test-Path -LiteralPath $c -PathType Container) { $out += $c }
    }
  }
  return @($out | Select-Object -Unique)
}
function Get-BrowserSwDirs($b) {
  # La cache dei siti installati (Service Worker): solo a browser chiuso del tutto e solo i file vecchi.
  $out = @()
  foreach ($p in @(Get-BrowserBases $b)) {
    foreach ($s in @('Service Worker\CacheStorage', 'Service Worker\ScriptCache')) {
      $c = Join-Path $p $s
      if (Test-Path -LiteralPath $c -PathType Container) { $out += $c }
    }
  }
  return @($out | Select-Object -Unique)
}
`

// radiciConto: le cartelle dei browser interni dei programmi che si possono trovare dentro i temporanei
// o le cache di un'app (vedi tipoRadice: queste valgono dovunque, qualunque sia la cartella sopra). La
// cancellazione sicura, arrivandoci da sopra, si ferma lì (PercorsoPersonale) e le lascia intere.
var radiciConto = []string{"ebwebview", "htmlcache", "opera software", "user data"}

// PSRegoleConto (3.3.4): per lo script dell'analisi, i nomi che la cancellazione sicura salta sempre,
// così "Da liberare" non promette quello che poi resta. I nomi scritti come impronta (impronteSempre)
// restano fuori: sono rarissimi.
func PSRegoleConto() string {
	nomi := append([]string{}, radiciConto...)
	for n := range nomiSempre {
		nomi = append(nomi, n)
	}
	sort.Strings(nomi)
	return "\n$TassoNomiSempre = @('" + strings.Join(nomi, "', '") + "')\n"
}
