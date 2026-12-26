package main

// Funzioni di base usate da molte pagine: avvio degli script PowerShell, programmi che partono
// con Windows, programmi installati e lavori lunghi in sottofondo.

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// runPSArgs passa dati allo script tramite un file JSON (così nomi e percorsi strani non rompono nulla).
// Nello script i dati sono disponibili nella variabile $A.
func runPSArgs(script string, args interface{}, timeout time.Duration, onMsg func(string)) psResult {
	b, err := json.Marshal(args)
	if err != nil {
		return psResult{Err: err}
	}
	// I dati vanno dentro lo script stesso (una riga JSON in una here-string), niente file a parte
	// che un altro programma potrebbe cambiare prima che lo script parta.
	head := "$A = @'\n" + string(b) + "\n'@ | ConvertFrom-Json\n"
	return runPS(head+script, timeout, onMsg)
}

const msgFermatoZitto = "Il lavoro si è fermato senza dire com'è andata. Riprova: se succede ancora, controlla che l'antivirus non lo blocchi."

// runPSDetto (3.3.5): come runPSArgs, ma se PowerShell si ferma prima della fine (per esempio chiuso
// dall'antivirus) lo dice: prima la pagina restava muta, su "Installo…" o scriveva "Fatto.". La riga FINITO la
// stampa lo script quando è arrivato in fondo, anche uscendo prima con return. detto = è finito e ha parlato.
func runPSDetto(script string, args interface{}, timeout time.Duration, onMsg func(string)) (r psResult, detto bool) {
	r = runPSArgs(". {\n"+script+"\n}\n[Console]::Out.WriteLine('FINITO')\n", args, timeout, func(m string) {
		if !strings.HasPrefix(m, "WINGET ") && !strings.HasPrefix(m, "PASSO ") && !strings.HasPrefix(m, "REGISTRO ") {
			detto = true
		}
		onMsg(m)
	})
	if errors.Is(r.Err, errScriptBloccati) || r.TooSlow && !r.Finito {
		return r, false // il motivo l'ha già detto runPS
	}
	if !r.Finito || !detto && r.JSON == "" {
		onMsg(msgFermatoZitto)
		return r, false
	}
	return r, true
}

func decodeJSON(s string) interface{} {
	if s == "" {
		return nil
	}
	var v interface{}
	if json.Unmarshal([]byte(s), &v) != nil {
		return nil
	}
	return v
}

var busyMu sync.Mutex
var busy = map[string]bool{}

// updating: mentre Tasso si aggiorna non parte nient'altro (verrebbe chiuso a metà).
var updating atomic.Bool

// otherBusy dice se c'è un lavoro in corso diverso da "except".
func otherBusy(except string) bool {
	busyMu.Lock()
	defer busyMu.Unlock()
	for k, v := range busy {
		if v && k != except {
			return true
		}
	}
	return false
}

// async esegue f in background una sola volta per tipo; restituisce "busy" se è già in corso.
func async(kind string, f func()) string {
	// 3.3.5: mentre l'aggiornamento aspetta che tu finisca di scrivere, il messaggio di "Scrivici" deve partire
	if updating.Load() && kind != "update" && !(kind == "feedback" && aggAspettaChiScrive.Load()) {
		return "busy"
	}
	busyMu.Lock()
	if busy[kind] {
		busyMu.Unlock()
		return "busy"
	}
	busy[kind] = true
	busyMu.Unlock()
	go func() {
		defer guard("features.go:75")
		defer func() {
			busyMu.Lock()
			busy[kind] = false
			busyMu.Unlock()
		}()
		defer func() {
			if r := recover(); r != nil {
				logPanic("lavoro "+kind, r, debug.Stack()) // in crash.txt, per capire cosa è successo
				emit("onBgError", map[string]interface{}{"kind": kind, "msg": "Qualcosa è andato storto. Riprova; se succede ancora, riavvia Tasso."})
				// anche l'isola lo dice (molti lavori partono anche da lì: pulizia, Boost...);
				// "Boost e gioca" lo dice già nel suo riquadro. La pagina dell'isola traduce da sola.
				if kind != "boostgioca" {
					dockManda("messaggio", "Qualcosa è andato storto. Riprova; se succede ancora, riavvia Tasso.")
				}
			}
		}()
		f()
	}()
	return "ok"
}

// ---------------- Programmi all'avvio ----------------

// 3.3.3: com'era davvero ogni voce nell'ultimo elenco letto (scope|chiave -> accesa). "Com'era prima di
// Tasso" si prende da qui; prima si supponeva il contrario del clic (sbagliato se la pagina era vecchia).
var (
	startupStatoMu sync.Mutex
	startupStato   = map[string]bool{}
)

func startupList() {
	r := runPS(startupListScript, 2*time.Minute, nil)
	list, _ := decodeJSON(r.JSON).([]interface{})
	if list == nil {
		// Lettura non riuscita: non cancello l'elenco dei programmi già visti, se no la volta dopo
		// conterebbe come "prima volta" e i programmi nuovi all'avvio non verrebbero segnalati.
		emit("onStartup", map[string]interface{}{"items": []interface{}{}, "fresh": []string{},
			"error": "Non sono riuscito a leggere i programmi all'avvio: riprova tra poco."})
		return
	}
	setMu.Lock()
	known := map[string]bool{}
	for _, k := range settings.KnownStartup {
		known[k] = true
	}
	// Primo giro, o primo giro con l'elenco della 2.5 (ora ci sono anche le app dello Store):
	// imparo l'elenco senza segnare tutto come "nuovo".
	first := len(settings.KnownStartup) == 0 || settings.StartupV < 2
	setMu.Unlock()
	var names []string
	var fresh []string
	stato := map[string]bool{}
	for _, it := range list {
		m, ok := it.(map[string]interface{})
		if !ok {
			continue
		}
		key := m["key"]
		if key == nil {
			key = m["name"]
		}
		id := fmt.Sprint(m["scope"]) + "|" + fmt.Sprint(key)
		names = append(names, id)
		if on, ok := m["enabled"].(bool); ok {
			stato[id] = on
		}
		if !first && !known[id] {
			m["new"] = true
			fresh = append(fresh, fmt.Sprint(m["name"]))
		}
	}
	sort.Strings(names)
	startupStatoMu.Lock()
	startupStato = stato
	startupStatoMu.Unlock()
	updateSettings(func(s *Settings) { s.KnownStartup, s.StartupV = names, 2 })
	if list == nil {
		list = []interface{}{}
	}
	emit("onStartup", map[string]interface{}{"items": list, "fresh": fresh})
}

// appxStartupKey: "famiglia del pacchetto\TaskId" di un'app dello Store, niente percorsi strani.
var appxStartupKey = regexp.MustCompile(`^[A-Za-z0-9._-]{3,120}\\[A-Za-z0-9._-]{1,120}$`)

func startupSet(scope, name string, enable bool) {
	switch scope {
	case "hkcu", "hklm", "hklm32", "fu", "fc":
	case "appx":
		if !appxStartupKey.MatchString(name) {
			return
		}
	default:
		return
	}
	// Com'era lo salvo prima di scrivere (se Tasso si chiude a metà, si può rimettere), ma se Windows
	// non lascia cambiare la voce lo tolgo di nuovo: in Torna indietro non resta un cambio mai fatto.
	id := scope + "|" + name
	setMu.Lock()
	_, giaSalvato := settings.StartupOrig[id]
	setMu.Unlock()
	// 3.3.3: rememberStartup salva il contrario del valore che riceve: gli passo il contrario dello stato
	// vero letto nell'elenco (se c'è), così "com'era" è quello vero.
	startupStatoMu.Lock()
	prima, letto := startupStato[id]
	startupStatoMu.Unlock()
	salvato := false
	if letto {
		salvato = rememberStartup(scope, name, !prima)
	} else {
		salvato = rememberStartup(scope, name, enable)
	}
	if !salvato { // P11: se "com'era" non si salva, non cambio niente
		emit("onStartupSet", map[string]interface{}{"key": id, "ok": false, "enable": enable, "msg": "Non riesco a salvare com'era: non cambio niente."})
		return
	}
	var msgs []string
	r := runPSArgs(startupSetScript, map[string]interface{}{"scope": scope, "name": name, "enable": enable}, time.Minute, func(m string) { msgs = append(msgs, m) })
	ok := startupRimessoOK(r)
	updateSettings(func(s *Settings) {
		v, c := s.StartupOrig[id]
		if !c {
			return
		}
		// non riuscito (e la voce l'avevo appena aggiunta), oppure tornato com'era prima di Tasso
		if (!ok && !giaSalvato) || (ok && v == enable) {
			delete(s.StartupOrig, id)
		}
	})
	msg := ""
	if !ok {
		msg = "Windows non mi lascia cambiare questa voce."
		if len(msgs) > 0 && msgs[len(msgs)-1] != "Fatto." {
			msg = msgs[len(msgs)-1]
		}
	}
	emit("onStartupSet", map[string]interface{}{"key": id, "ok": ok, "enable": enable, "msg": msg})
	startupList()
}

// ---------------- Disinstallazione ----------------

func programsList() {
	r := runPS(programsListScript, 3*time.Minute, nil)
	list, ok := decodeJSON(r.JSON).([]interface{})
	if !ok {
		// Lettura non riuscita: lo dico, invece di mostrare "Nessun programma trovato".
		emit("onPrograms", map[string]interface{}{"error": "Non sono riuscito a leggere i programmi installati: riprova tra poco."})
		return
	}
	emit("onPrograms", list)
}

func uninstallProgram(key string) {
	if !validUninstallKey(key) {
		emit("onUninstallDone", map[string]interface{}{"ok": false, "msgs": []string{"Voce non valida."}})
		return
	}
	var msgs []string
	r := runPSArgs(uninstallScript, map[string]interface{}{"key": key}, 60*time.Minute, func(m string) { msgs = append(msgs, m) })
	if len(msgs) == 0 && r.JSON == "" {
		// G3-3: lo script non è partito (PowerShell bloccato dall'antivirus o da AppLocker) o è stato
		// fermato subito: prima la pagina riceveva "ok" senza messaggi e non diceva niente.
		emit("onUninstallDone", map[string]interface{}{"ok": false, "msgs": []string{"Non sono riuscito ad avviare la disinstallazione: riprova. Se succede ancora, usa Impostazioni di Windows > App."}})
		return
	}
	emit("onUninstallDone", map[string]interface{}{"ok": true, "msgs": msgs, "result": decodeJSON(r.JSON)})
}

// uninstallKeyRe: solo una voce diretta di "Programmi installati" (HKLM o HKCU, anche WOW6432Node).
var uninstallKeyRe = regexp.MustCompile(`(?i)^HKEY_(LOCAL_MACHINE|CURRENT_USER)\\SOFTWARE\\(WOW6432Node\\)?Microsoft\\Windows\\CurrentVersion\\Uninstall\\[^\\/\x00-\x1f]+$`)

// validUninstallKey: la voce arriva dalla finestra, quindi accetto solo una voce diretta di
// "Programmi installati" (niente "." o ".." per risalire ad altre chiavi).
func validUninstallKey(key string) bool {
	return uninstallKeyRe.MatchString(key) && !strings.HasSuffix(key, `\.`) && !strings.HasSuffix(key, `\..`)
}

// removeOrphanProgram (3.1): toglie dall'elenco un programma che risulta già disinstallato.
func removeOrphanProgram(key string) {
	if !validUninstallKey(key) {
		emit("onOrphanDone", map[string]interface{}{"ok": false, "msgs": []string{"Voce non valida."}})
		return
	}
	var msgs []string
	bdir := filepath.Join(appDir, "backup")
	r := runPSArgs(removeOrphanScript, map[string]interface{}{"key": key, "dir": bdir}, 2*time.Minute, func(m string) { msgs = append(msgs, m) })
	ok := false
	if m, _ := decodeJSON(r.JSON).(map[string]interface{}); m != nil {
		ok, _ = m["ok"].(bool)
	}
	if len(msgs) == 0 {
		msgs = []string{"Non sono riuscito a toglierlo dall'elenco."}
	}
	emit("onOrphanDone", map[string]interface{}{"ok": ok, "msgs": msgs})
}

var leftoverBlock = map[string]bool{
	"microsoft": true, "common files": true, "windowsapps": true, "windows defender": true, "windows nt": true,
	"internet explorer": true, "microsoft.net": true, "packages": true, "temp": true, "programs": true,
	"windows": true, "windows mail": true, "windows media player": true, "windows photo viewer": true,
	"windowspowershell": true, "modifiablewindowsapps": true, "package cache": true, "nvidia corporation": true,
	"amd": true, "intel": true, "realtek": true, "google": true, "mozilla": true,
}

// safeLeftover accetta solo cartelle dentro Programmi, AppData o ProgramData, mai le cartelle principali o di sistema.
func safeLeftover(p string) bool {
	p = filepath.Clean(p)
	// C2A-4: i pezzi del percorso, non il testo ("foto..jpg" è un nome buono). G3-6: niente pezzi con
	// spazio o punto in fondo ("Microsoft " per Windows è "Microsoft") né nomi corti 8.3 (MICROS~1).
	if !filepath.IsAbs(p) || !pezziPercorsoSicuri(p) || (strings.Contains(p, "~") && !nomeLungoUguale(p)) {
		return false
	}
	// Le cartelle vere chieste a Windows, non le variabili d'ambiente (cambiabili senza permessi).
	roots := []string{programFilesDir(), cartellaNota(windows.FOLDERID_ProgramFilesX86), cartellaNota(windows.FOLDERID_LocalAppData), cartellaNota(windows.FOLDERID_RoamingAppData), cartellaNota(windows.FOLDERID_ProgramData)}
	lp := strings.ToLower(p)
	for _, r := range roots {
		if r == "" {
			continue
		}
		lr := strings.ToLower(filepath.Clean(r)) + "\\"
		if strings.HasPrefix(lp, lr) {
			rest := strings.TrimPrefix(lp, lr)
			parts := strings.Split(rest, "\\")
			if rest == "" {
				return false
			}
			// %LOCALAPPDATA%\Programs\<programma> è ammesso, la cartella Programs da sola no
			if leftoverBlock[parts[0]] && !(parts[0] == "programs" && len(parts) >= 2 && parts[1] != "") {
				return false
			}
			st, err := os.Stat(p)
			return err == nil && st.IsDir()
		}
	}
	return false
}

// pezziPercorsoSicuri (C2A-4, G3-6): nessun pezzo del percorso è ".." o finisce con uno spazio o un
// punto (Windows li toglie: "Microsoft." è la cartella "Microsoft").
func pezziPercorsoSicuri(p string) bool {
	for _, pz := range strings.FieldsFunc(p, func(r rune) bool { return r == '\\' || r == '/' }) {
		if pz == ".." || strings.HasSuffix(pz, " ") || (strings.HasSuffix(pz, ".") && pz != ".") {
			return false
		}
	}
	return true
}

// safeRegKey accetta solo chiavi sotto Software (utente o macchina), mai chiavi di sistema o condivise.
func safeRegKey(k string) bool {
	u := strings.ToUpper(strings.TrimSpace(strings.ReplaceAll(k, "/", "\\")))
	prefixes := []string{`HKEY_CURRENT_USER\SOFTWARE\`, `HKEY_LOCAL_MACHINE\SOFTWARE\WOW6432NODE\`, `HKEY_LOCAL_MACHINE\SOFTWARE\`}
	rest := ""
	ok := false
	for _, p := range prefixes {
		if strings.HasPrefix(u, p) {
			rest = strings.TrimPrefix(u, p)
			ok = true
			break
		}
	}
	if !ok || rest == "" || strings.Contains(rest, "..") {
		return false
	}
	// G3-6: con `SOFTWARE\\Microsoft` (due barre) il primo pezzo era vuoto e la chiave passava.
	// Niente pezzi vuoti, con spazi ai bordi o con il punto in fondo.
	for _, pz := range strings.Split(strings.TrimSuffix(rest, "\\"), "\\") {
		if pz == "" || pz != strings.TrimSpace(pz) || strings.HasSuffix(pz, ".") {
			return false
		}
	}
	first := strings.Split(rest, "\\")[0]
	block := map[string]bool{"MICROSOFT": true, "WINDOWS": true, "CLASSES": true, "CLIENTS": true, "POLICIES": true,
		"WOW6432NODE": true, "REGISTEREDAPPLICATIONS": true, "INTEL": true, "NVIDIA": true, "AMD": true,
		"REALTEK": true, "GOOGLE": true, "KHRONOS": true, "ODBC": true, "RPC": true, "PARTNER": true, "MOZILLA": true, "VALVE": true}
	return !block[first]
}

// removeLeftovers sposta nel Cestino le cartelle rimaste (solo quelle sicure) e rimuove dal registro
// le chiavi rimaste, facendo prima un backup .reg di ognuna.
func removeLeftovers(paths, keys []string) {
	var msgs []string
	var okPaths []string
	for _, p := range paths {
		if safeLeftover(p) {
			okPaths = append(okPaths, p)
		}
	}
	if len(okPaths) > 0 {
		runPSDetto(recycleScript, map[string]interface{}{"paths": okPaths}, 20*time.Minute, func(m string) { msgs = append(msgs, m) })
	}
	var okKeys []string
	for _, k := range keys {
		if safeRegKey(k) {
			okKeys = append(okKeys, k)
		}
	}
	if len(okKeys) > 0 {
		bdir := filepath.Join(appDir, "backup")
		_ = creaCartellaApp(bdir)
		runPSDetto(regRemoveScript, map[string]interface{}{"keys": okKeys, "dir": bdir}, 10*time.Minute, func(m string) { msgs = append(msgs, m) })
	}
	// 3.3.3: quelle scartate (di Windows, condivise o già sparite) prima sparivano senza dirlo
	scartate := len(okPaths) < len(paths) || len(okKeys) < len(keys)
	if scartate {
		msgs = append(msgs, "Alcune cartelle o chiavi del registro non le ho toccate: sono di Windows, condivise con altri programmi o non ci sono più.")
	} else if len(okPaths) == 0 && len(okKeys) == 0 {
		msgs = append(msgs, "Niente da rimuovere.")
	}
	emit("onLeftoversDone", map[string]interface{}{"msgs": msgs})
}

// ---------------- App preinstallate ----------------

type bloat struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Junk bool   `json:"junk"`
}

var bloatList = []bloat{
	{"*CandyCrush*", "Candy Crush", true},
	{"*BubbleWitch*", "Bubble Witch", true},
	{"*TikTok*", "TikTok", true},
	{"*Disney*", "Disney+", false},
	{"*Facebook*", "Facebook", false},
	{"*Instagram*", "Instagram", false},
	{"AmazonVideo.PrimeVideo", "Prime Video", false},
	{"SpotifyAB.SpotifyMusic", "Spotify (preinstallato)", false},
	{"Microsoft.MicrosoftSolitaireCollection", "Solitaire Collection", true},
	{"Microsoft.BingNews", "Microsoft Notizie", true},
	{"Microsoft.BingWeather", "Meteo", false},
	{"Microsoft.GetHelp", "Assistenza", false}, // 3.3.5: ci passano gli strumenti di risoluzione problemi di Windows
	{"Microsoft.Getstarted", "Suggerimenti", true},
	{"Microsoft.WindowsFeedbackHub", "Hub di Feedback", true},
	{"Microsoft.MixedReality.Portal", "Portale Realtà mista", true},
	{"Microsoft.People", "Contatti", false}, // su Windows 10 la rubrica di Posta passa da qui: non spuntata di base
	{"Microsoft.ZuneVideo", "Film e TV", false},
	{"Microsoft.MicrosoftOfficeHub", "App Microsoft 365", false}, // in Ufficio può servire: niente "pubblicità" nel nome
	{"Microsoft.549981C3F5F10", "Cortana", true},
	{"Clipchamp.Clipchamp", "Clipchamp", false},
	{"Microsoft.PowerAutomateDesktop", "Power Automate", false},
	{"MicrosoftTeams", "Teams (personale)", false},
	{"Microsoft.SkypeApp", "Skype", false},
	{"Microsoft.Todos", "To Do", false},
	{"Microsoft.WindowsMaps", "Mappe", false},
	{"Microsoft.MicrosoftStickyNotes", "Sticky Notes", false}, // le note solo sul PC si copiano prima in backup (bloatRemoveScript)
}

func bloatScan() {
	r := runPSArgs(bloatListScript, bloatElenco(), 3*time.Minute, nil)
	list, _ := decodeJSON(r.JSON).([]interface{})
	if list == nil {
		// Lo script scrive sempre una lista ("[]" se non c'è niente): nil vuol dire che la lettura
		// non è riuscita (PowerShell bloccato, tempo scaduto). Prima la pagina diceva "Ottimo!".
		emit("onBloat", map[string]interface{}{"error": "Non sono riuscito a leggere le app installate: riprova tra poco."})
		return
	}
	emit("onBloat", list)
	// I loghi delle app arrivano dopo la lista (icone_programmi.go).
	iconeAppPreinstallate(list)
}

// bloatElenco (C2A-10-GO): in Ufficio "App Microsoft 365" (Microsoft.MicrosoftOfficeHub) non si propone:
// la pagina, proprio lì, dice di non togliere Office da qui.
func bloatElenco() []bloat {
	setMu.Lock()
	ufficio := settings.Profile == "ufficio"
	setMu.Unlock()
	if !ufficio {
		return bloatList
	}
	out := make([]bloat, 0, len(bloatList))
	for _, b := range bloatList {
		if b.ID != "Microsoft.MicrosoftOfficeHub" {
			out = append(out, b)
		}
	}
	return out
}

func bloatRemove(ids []string) {
	ok := map[string]bool{}
	for _, b := range bloatElenco() {
		ok[b.ID] = true
	}
	var sel []string
	nomi := map[string]string{} // id -> nome mostrato nell'elenco, già nella lingua di Tasso
	for _, id := range ids {
		if ok[id] {
			sel = append(sel, id)
		}
	}
	for _, b := range bloatList {
		nomi[b.ID] = trGo(b.Name)
	}
	var msgs []string
	if len(sel) > 0 {
		// La cartella backup di Tasso: lì va la copia dei dati delle app che li tengono solo sul PC (Sticky Notes).
		bdir := filepath.Join(appDir, "backup")
		_ = creaCartellaApp(bdir)
		r := runPSArgs(bloatRemoveScript, map[string]interface{}{"ids": sel, "dir": bdir, "names": nomi}, 10*time.Minute, func(m string) { msgs = append(msgs, m) })
		if len(msgs) == 0 && r.Err != nil {
			// PowerShell non è partito (script non scritto, bloccato dall'antivirus o da AppLocker):
			// niente è stato tolto, quindi niente "Fatto." nella pagina (grande-2 P2)
			emit("onBloatDone", map[string]interface{}{"msgs": []string{trGo("Non sono riuscito a togliere le app: riprova.")}, "errore": true})
			bloatScan()
			return
		}
	}
	emit("onBloatDone", map[string]interface{}{"msgs": msgs})
	bloatScan()
}

// ---------------- File doppi, grandi, cartelle vuote, scorciatoie rotte ----------------

var (
	filesExtraMu sync.Mutex
	filesExtra   string // cartella o disco in più scelto dall'utente per l'ultima analisi
	pickedExtra  string // l'ultima cartella scelta con Sfoglia: solo questa si può analizzare
)

var noTouchRe = regexp.MustCompile(`(?i)\\(windows|program files( \(x86\))?|programdata|\$recycle\.bin|system volume information|windowsapps|steamapps|steamlibrary|epic games|riot games|xboxgames|battle\.net|ubisoft game launcher|ea games|gog galaxy|appdata|windows\.old|\$windows\.~bt|\$windows\.~ws|\$winreagent|recovery|perflogs)(\\|$)`)

// noTouchDir: cartelle di Windows, dei programmi e dei giochi. Lì i "doppioni" servono davvero.
func noTouchDir(p string) bool { return noTouchRe.MatchString(filepath.Clean(p) + `\`) }

// pickScanFolder: finestra di Windows per scegliere una cartella o un disco in più.
func pickScanFolder() {
	var hwnd uintptr
	if wv != nil {
		hwnd = uintptr(wv.Window())
	}
	// La finestra di scelta si apre sopra Tasso (non dietro).
	r := runPSArgs(pickFolderScript, map[string]interface{}{"hwnd": uint64(hwnd)}, 10*time.Minute, nil)
	m, _ := decodeJSON(r.JSON).(map[string]interface{})
	p, _ := m["path"].(string)
	if p != "" {
		if st, err := os.Stat(p); err != nil || !st.IsDir() || noTouchDir(p) {
			msg := "Questa cartella è di Windows, dei programmi o dei giochi: lì Tasso non cerca doppioni, perché servono."
			if officeMode() { // in Ufficio niente giochi nei testi
				msg = "Questa cartella è di Windows o dei programmi: lì Tasso non cerca doppioni, perché servono."
			}
			emit("onScanFolder", map[string]interface{}{"error": msg})
			return
		}
		// 3.3.3: niente dischi di rete né unità "subst" (come la distruzione dei file): da lì i file
		// tolti non vanno nel Cestino, o il posto vero è un altro.
		if shredDiscoMotivo(p) != "" {
			emit("onScanFolder", map[string]interface{}{"error": "Questa cartella è su un disco di rete o su un'unità virtuale: lì Tasso non cerca doppioni (i file tolti non andrebbero nel Cestino)."})
			return
		}
	}
	if p != "" {
		filesExtraMu.Lock()
		pickedExtra = filepath.Clean(p)
		filesExtraMu.Unlock()
	}
	emit("onScanFolder", map[string]interface{}{"path": p})
}

func filesScan(extra string, minMB int) {
	if extra != "" {
		filesExtraMu.Lock()
		ok := strings.EqualFold(filepath.Clean(extra), pickedExtra)
		filesExtraMu.Unlock()
		if st, err := os.Stat(extra); !ok || err != nil || !st.IsDir() || noTouchDir(extra) {
			extra = ""
		}
	}
	if minMB != 100 && minMB != 300 && minMB != 1000 {
		minMB = 300
	}
	filesExtraMu.Lock()
	filesExtra = filepath.Clean(extra)
	if extra == "" {
		filesExtra = ""
	}
	filesExtraMu.Unlock()
	var msgs []string
	r := runPSArgs(filesScanScript, map[string]interface{}{"extra": extra, "min": int64(minMB) << 20}, 45*time.Minute, func(m string) { msgs = append(msgs, m); emit("onFilesProgress", m) })
	emit("onFiles", map[string]interface{}{"data": decodeJSON(r.JSON), "msgs": msgs})
}

// inScanExtra: il file sta nella cartella in più analizzata (e non in una cartella da non toccare).
func inScanExtra(p string) bool {
	filesExtraMu.Lock()
	root := filesExtra
	filesExtraMu.Unlock()
	if root == "" || noTouchDir(p) {
		return false
	}
	lp, lr := strings.ToLower(filepath.Clean(p)), strings.ToLower(root)
	if !strings.HasSuffix(lr, `\`) {
		lr += `\`
	}
	return strings.HasPrefix(lp, lr) && len(lp) > len(lr)
}

// safeUserPath accetta solo percorsi dentro la cartella utente, il Desktop pubblico o il menu Start.
func safeUserPath(p string) bool {
	p = filepath.Clean(p)
	// C2A-4 e G3-6: come safeLeftover
	if !filepath.IsAbs(p) || !pezziPercorsoSicuri(p) || (strings.Contains(p, "~") && !nomeLungoUguale(p)) {
		return false
	}
	lp := strings.ToLower(p)
	// Le cartelle vere chieste a Windows, non le variabili d'ambiente (cambiabili senza permessi).
	roots := []string{cartellaNota(windows.FOLDERID_Profile)}
	if pub := cartellaNota(windows.FOLDERID_Public); pub != "" {
		roots = append(roots, filepath.Join(pub, "Desktop"))
	}
	if pd := cartellaNota(windows.FOLDERID_ProgramData); pd != "" {
		roots = append(roots, filepath.Join(pd, "Microsoft", "Windows", "Start Menu"))
	}
	blocked := []string{"appdata", "desktop", "documents", "pictures", "videos", "music", "downloads", "onedrive"}
	for _, r := range roots {
		if r == "" {
			continue
		}
		lr := strings.ToLower(filepath.Clean(r)) + "\\"
		if strings.HasPrefix(lp, lr) {
			rest := strings.TrimPrefix(lp, lr)
			if rest == "" {
				return false
			}
			parts := strings.Split(rest, "\\")
			if len(parts) == 1 {
				for _, b := range blocked {
					if parts[0] == b {
						return false
					}
				}
				// G3-6: i file sciolti del profilo (NTUSER.DAT e simili) mai
				if st, err := os.Stat(p); err != nil || !st.IsDir() {
					return false
				}
			}
			if parts[0] == "appdata" {
				return false
			}
			return true
		}
	}
	// Cartelle spostate su un altro disco (Documenti in D:\Documenti, Immagini...) e cartelle di
	// OneDrive scelte fuori dal profilo: l'analisi le guarda (sono le cartelle vere di Windows), quindi
	// anche "Sposta nel Cestino" le deve accettare. Solo quello che sta DENTRO, mai la cartella stessa.
	for _, r := range cartelleUtenteSpostate() {
		lr := strings.ToLower(r) + "\\"
		if strings.HasPrefix(lp, lr) && len(lp) > len(lr) && !noTouchDir(p) {
			return true
		}
	}
	return false
}

// cartelleUtenteSpostate: Desktop, Documenti, Immagini, Video, Musica, Download e OneDrive quando
// stanno fuori dal profilo. Una cartella che è la radice di un disco, o di Windows, dei programmi o
// dei giochi (noTouchDir) non vale: il percorso lo può cambiare l'utente senza permessi.
func cartelleUtenteSpostate() []string {
	var out []string
	cand := cartelleOneDrive()
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_Desktop, windows.FOLDERID_Documents, windows.FOLDERID_Pictures, windows.FOLDERID_Videos, windows.FOLDERID_Music, windows.FOLDERID_Downloads} {
		cand = append(cand, cartellaNota(id))
	}
	for _, c := range cand {
		if c == "" || !filepath.IsAbs(c) || strings.HasPrefix(c, `\\`) {
			continue
		}
		c = filepath.Clean(c)
		if len(c) <= 3 || filepath.Dir(c) == c || noTouchDir(c) {
			continue
		}
		out = append(out, c)
	}
	return out
}

// gruppi: i gruppi di file doppi da cui vengono i percorsi (pagina File): lo script non toglie l'ultima copia rimasta.
func recyclePaths(paths []string, kind string, gruppi [][]string) {
	var ok []string
	for _, p := range paths {
		if (kind == "leftover" && safeLeftover(p)) || (kind != "leftover" && (safeUserPath(p) || (kind == "files" && inScanExtra(p)))) {
			ok = append(ok, filepath.Clean(p))
		}
	}
	var msgs []string
	var res interface{}
	if len(ok) > 0 {
		r, _ := runPSDetto(recycleScript, map[string]interface{}{"paths": ok, "gruppi": gruppi}, 30*time.Minute, func(m string) { msgs = append(msgs, m) })
		res = decodeJSON(r.JSON)
	} else {
		msgs = append(msgs, "Niente da spostare.")
	}
	emit("onRecycleDone", map[string]interface{}{"kind": kind, "msgs": msgs, "result": res, "skipped": len(paths) - len(ok)})
}

// ---------------- Distruggi file ----------------

type openFileName struct {
	lStructSize       uint32
	hwndOwner         uintptr
	hInstance         uintptr
	lpstrFilter       *uint16
	lpstrCustomFilter *uint16
	nMaxCustFilter    uint32
	nFilterIndex      uint32
	lpstrFile         *uint16
	nMaxFile          uint32
	lpstrFileTitle    *uint16
	nMaxFileTitle     uint32
	lpstrInitialDir   *uint16
	lpstrTitle        *uint16
	flags             uint32
	nFileOffset       uint16
	nFileExtension    uint16
	lpstrDefExt       *uint16
	lCustData         uintptr
	lpfnHook          uintptr
	lpTemplateName    *uint16
	pvReserved        uintptr
	dwReserved        uint32
	flagsEx           uint32
}

var (
	comdlg32     = windows.NewLazySystemDLL("comdlg32.dll")
	pGetOpenFile = comdlg32.NewProc("GetOpenFileNameW")
	pCommDlgErr  = comdlg32.NewProc("CommDlgExtendedError")
)

// pickFiles: finestra di Windows per scegliere uno o più file da distruggere.
func pickFiles() []string {
	buf := make([]uint16, 65536)
	// Il filtro contiene degli zeri di separazione: StringToUTF16 andrebbe in panic.
	filter := utf16.Encode([]rune(trGo("Tutti i file") + "\x00*.*\x00\x00"))
	title, _ := windows.UTF16PtrFromString(trGo("Scegli i file da distruggere (puoi sceglierne più di uno)"))
	var hwnd uintptr
	if wv != nil {
		hwnd = uintptr(wv.Window())
	}
	ofn := openFileName{
		hwndOwner:   hwnd,
		lpstrFilter: &filter[0],
		lpstrFile:   &buf[0],
		nMaxFile:    uint32(len(buf)),
		lpstrTitle:  title,
		flags:       0x00001000 | 0x00000800 | 0x00000008 | 0x00080000 | 0x00000200 | 0x00100000, // FILEMUSTEXIST|PATHMUSTEXIST|NOCHANGEDIR|EXPLORER|ALLOWMULTISELECT|NODEREFERENCELINKS (un collegamento .lnk distrugge il collegamento, non il file a cui punta)
	}
	ofn.lStructSize = uint32(unsafe.Sizeof(ofn))
	r, _, _ := pGetOpenFile.Call(uintptr(unsafe.Pointer(&ofn)))
	if r == 0 {
		// G3-9: con migliaia di file lo spazio per i nomi non basta (FNERR_BUFFERTOOSMALL, 0x3003) e
		// Windows butta la scelta: non è un "Annulla", lo si dice (la pagina mostra il messaggio come
		// i primi messaggi della distruzione: i === 1).
		if e, _, _ := pCommDlgErr.Call(); e == 0x3003 {
			emit("onShredProgress", map[string]interface{}{"i": 1, "avviso": true, "msg": "Hai scelto troppi file in una volta: scegline meno (per esempio 500 alla volta)."})
		}
		return nil
	}
	// Un file: "C:\\cartella\\file". Più file: "C:\\cartella\x00file1\x00file2\x00\x00".
	var parts []string
	start := 0
	for i, c := range buf {
		if c == 0 {
			if i == start {
				break
			}
			parts = append(parts, windows.UTF16ToString(buf[start:i]))
			start = i + 1
		}
	}
	var out []string
	if len(parts) == 1 {
		out = parts
	} else if len(parts) > 1 {
		for _, f := range parts[1:] {
			out = append(out, filepath.Join(parts[0], f))
		}
	}
	pickMu.Lock()
	lastPicked = map[string]bool{}
	for _, p := range out {
		lastPicked[p] = true
	}
	pickMu.Unlock()
	return out
}

// lastPicked: solo i file scelti con la finestra "Scegli" si possono distruggere.
var (
	pickMu     sync.Mutex
	lastPicked map[string]bool
)

// shredMotivo: perché un file scelto non si può distruggere ("" = si può). Il motivo vero, da dire
// all'utente (prima tutti i rifiuti finivano in "sono di sistema, aperti in un altro programma o spariti").
// scelti: i file scelti con la finestra e confermati (shredFiles li prende all'inizio del lavoro).
func shredMotivo(p string, scelti map[string]bool) string {
	if !scelti[p] {
		return "non l'hai scelto tu dalla finestra"
	}
	lp := strings.ToLower(p)
	if strings.HasPrefix(lp, `\\?\`) || strings.HasPrefix(lp, `\\.\`) {
		return "percorso speciale di Windows"
	}
	if m := shredDiscoMotivo(p); m != "" {
		return m
	}
	// Nomi corti tipo PROGRA~1: li accetto solo se il nome lungo è proprio quello (i file di
	// Office come "~$documento.docx" hanno la tilde nel nome vero).
	if strings.Contains(p, "~") && !nomeLungoUguale(p) {
		return "nome corto di Windows (scegli il file con il suo nome completo)"
	}
	if lfi, err := os.Lstat(p); err != nil {
		return "non c'è più"
	} else if lfi.Mode()&os.ModeSymlink != 0 || lfi.Mode()&os.ModeIrregular != 0 {
		return "è un collegamento: non distruggo il file a cui porta"
	}
	if real, err := filepath.EvalSymlinks(p); err == nil && !strings.EqualFold(real, p) {
		if strings.EqualFold(filepath.Base(real), filepath.Base(p)) {
			return shredNoAltro // il file è vero, è una cartella sopra che porta altrove
		}
		return "è un collegamento: non distruggo il file a cui porta"
	}
	cl := strings.ToLower(filepath.Clean(p))
	for _, r := range []string{winDir(), programFilesDir(), cartellaNota(windows.FOLDERID_ProgramFilesX86), cartellaNota(windows.FOLDERID_ProgramData)} {
		if r != "" && strings.HasPrefix(cl, strings.ToLower(filepath.Clean(r))+"\\") {
			return "è un file di Windows o di un programma"
		}
	}
	st, err := os.Stat(p)
	if err != nil {
		return "non c'è più"
	}
	if !st.Mode().IsRegular() {
		return "non è un file normale"
	}
	return ""
}

// nomeLungoUguale: il percorso con la tilde è già il nome lungo (non un nome corto 8.3).
func nomeLungoUguale(p string) bool {
	u, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return false
	}
	buf := make([]uint16, 1024)
	n, err := windows.GetLongPathName(u, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 || int(n) >= len(buf) {
		return false
	}
	return strings.EqualFold(windows.UTF16ToString(buf[:n]), p)
}

// cartelleOneDrive: le cartelle di OneDrive dell'utente (personale e di lavoro). Lì una copia del
// file resta nella cronologia delle versioni e nel Cestino di OneDrive anche dopo la distruzione.
func cartelleOneDrive() []string {
	var out []string
	for _, v := range []string{"OneDrive", "OneDriveConsumer", "OneDriveCommercial"} {
		if d := strings.TrimSpace(os.Getenv(v)); d != "" {
			out = append(out, filepath.Clean(d))
		}
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\OneDrive\Accounts`, registry.ENUMERATE_SUB_KEYS); err == nil {
		nomi, _ := k.ReadSubKeyNames(50)
		k.Close()
		for _, n := range nomi {
			if a, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\OneDrive\Accounts\`+n, registry.QUERY_VALUE); err == nil {
				if d, _, err := a.GetStringValue("UserFolder"); err == nil && strings.TrimSpace(d) != "" {
					out = append(out, filepath.Clean(d))
				}
				a.Close()
			}
		}
	}
	return out
}

// shredFiles distrugge i file scelti; alla fine chiede agli SSD di cancellare davvero i blocchi liberi (TRIM).
func shredFiles(paths []string) {
	// L'elenco scelto si prende e si svuota subito: se intanto si sceglie di nuovo ("Scegli i file…"),
	// i file già confermati si distruggono lo stesso e i nuovi aspettano il loro "Distruggi".
	pickMu.Lock()
	scelti := lastPicked
	lastPicked = nil
	pickMu.Unlock()
	ok := 0
	var rifiutati []string
	drives := map[string]bool{}
	od := cartelleOneDrive()
	inOneDrive := 0
	speciali := 0 // compressi, cifrati (EFS) o sparsi: NTFS scrive i dati nuovi altrove
	for i, p := range paths {
		// numeri a parte: la pagina decide quando avvisare senza leggere il testo (che è tradotto)
		emit("onShredProgress", map[string]interface{}{"i": i + 1, "n": len(paths), "msg": fmt.Sprintf(trGo("Distruggo %d di %d: %s"), i+1, len(paths), filepath.Base(p))})
		if motivo, speciale := shredFile(p, scelti); motivo == "" {
			ok++
			if speciale {
				speciali++
			}
			drives[strings.ToUpper(filepath.VolumeName(p))] = true
			for _, d := range od {
				if dentroDi(filepath.Clean(p), d) {
					inOneDrive++
					break
				}
			}
		} else {
			rifiutati = append(rifiutati, filepath.Base(p)+" ("+trGo(motivo)+")")
		}
	}
	if ok > 0 {
		var letters []string
		for d := range drives {
			if len(d) == 2 && d[1] == ':' {
				letters = append(letters, d[:1])
			}
		}
		emit("onShredProgress", map[string]interface{}{"trim": true, "msg": "Chiedo al disco di cancellare davvero lo spazio liberato (TRIM)…"})
		runPSArgs(retrimScript, letters, 10*time.Minute, nil)
	}
	msg := fmt.Sprintf(trGo("Distrutti %d file: il loro contenuto sul disco è stato sovrascritto."), ok)
	if ok == 1 {
		msg = trGo("Distrutto 1 file: il suo contenuto sul disco è stato sovrascritto.")
	}
	if ok == 0 {
		msg = trGo("Nessun file distrutto.") // G3-10: prima "Distrutti 0 file: … sovrascritto."
	}
	if ok > 0 {
		msg += trGo(" Possono restarne copie altrove: nei punti di ripristino e nella Cronologia file di Windows, e sugli SSD in celle che Windows non lascia sovrascrivere (il TRIM aiuta, ma non è una garanzia).")
	}
	if speciali > 0 {
		f := trGo(" %d erano compressi o cifrati da Windows: per loro i dati vecchi possono restare nello spazio libero del disco. Usa anche \"Cancella lo spazio libero\".")
		if speciali == 1 {
			f = trGo(" %d era compresso o cifrato da Windows: i suoi dati vecchi possono restare nello spazio libero del disco. Usa anche \"Cancella lo spazio libero\".")
		}
		msg += fmt.Sprintf(f, speciali)
	}
	if inOneDrive > 0 {
		f := trGo(" %d erano in OneDrive: lì restano nella cronologia delle versioni e nel Cestino di OneDrive. Toglili anche da onedrive.com (Cestino e versioni precedenti).")
		if inOneDrive == 1 {
			f = trGo(" %d era in OneDrive: lì resta nella cronologia delle versioni e nel Cestino di OneDrive. Toglilo anche da onedrive.com (Cestino e versioni precedenti).")
		}
		msg += fmt.Sprintf(f, inOneDrive)
	}
	if len(rifiutati) > 0 {
		f := trGo(" %d non distrutti: %s.")
		if len(rifiutati) == 1 {
			f = trGo(" %d non distrutto: %s.")
		}
		msg += fmt.Sprintf(f, len(rifiutati), strings.Join(rifiutati, ", "))
	}
	emit("onShredDone", map[string]interface{}{"ok": ok > 0 && len(rifiutati) == 0, "msg": msg})
}

const retrimScript = `
foreach ($l in @($A)) {
  $l = [string]$l
  if ($l -notmatch '^[A-Za-z]$') { continue }
  try {
    $dn = (Get-Partition -DriveLetter $l -ErrorAction Stop).DiskNumber
    $pd = Get-PhysicalDisk -ErrorAction Stop | Where-Object { [string]$_.DeviceId -eq [string]$dn } | Select-Object -First 1
    if ([string]$pd.MediaType -in @('SSD', '4')) { Optimize-Volume -DriveLetter $l -ReTrim -ErrorAction SilentlyContinue | Out-Null }
  } catch {}
}
`

// shredFile sovrascrive il file con dati casuali, lo rinomina e lo cancella. Restituisce "" se è
// andato tutto bene, altrimenti il motivo (da dire all'utente).
// Il file si apre UNA volta sola (senza seguire un collegamento sul file stesso) e si controlla
// dove porta davvero quella maniglia: scrittura, nome nuovo e cancellazione si fanno con la stessa
// maniglia. Così nessuno può scambiare una cartella del percorso con una giunzione (verso Programmi,
// per esempio) fra il controllo e la distruzione: Tasso gira da amministratore.
// speciale = il file era compresso, cifrato (EFS) o sparso: lì NTFS non riscrive i blocchi al loro
// posto (scrive in blocchi nuovi e libera i vecchi), quindi il messaggio lo deve dire.
func shredFile(p string, scelti map[string]bool) (motivo string, speciale bool) {
	if m := shredMotivo(p, scelti); m != "" {
		return m, false
	}
	h, attr, motivo, err := shredApri(p)
	if motivo != "" {
		return motivo, false
	}
	speciale = attr&(windows.FILE_ATTRIBUTE_COMPRESSED|windows.FILE_ATTRIBUTE_ENCRYPTED|windows.FILE_ATTRIBUTE_SPARSE_FILE) != 0
	if err == nil {
		err = shredScrivi(h, attr)
		_ = windows.CloseHandle(h)
	}
	if err == nil {
		return "", speciale
	}
	// S05 (3.3.3): la sovrascrittura era già cominciata (o finita) ma il file non si è cancellato:
	// il suo contenuto è perso e il messaggio lo deve dire chiaro, non "non distrutto" e basta.
	var rov shredRovinato
	if errors.As(err, &rov) {
		return shredNoRovinato, false
	}
	if errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return "è aperto in un altro programma: chiudilo e riprova", false
	}
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
		return "non c'è più", false
	}
	if os.IsPermission(err) || errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return "Windows non mi lascia scriverlo (permessi)", false
	}
	return "non sono riuscito a sovrascriverlo", false
}

// Motivi veri per i file che non sono su un disco del PC (prima dicevano "è un collegamento").
const (
	shredNoRete  = "è su un disco di rete: lì non posso garantire la distruzione"
	shredNoSubst = "è su un'unità virtuale (subst): sceglilo dal suo disco vero"
	shredNoAltro = "una cartella del percorso porta su un altro disco o in un'altra cartella: sceglilo dal suo posto vero"
	shredNoPosto = "non riesco a sapere dove si trova davvero il file: non lo distruggo"
	// S05 (3.3.3)
	shredNoRovinato = "è stato sovrascritto, almeno in parte: il suo contenuto è perso e il file non si può più usare, ma non sono riuscito a cancellarlo (cancellalo tu)"
)

// shredRovinato: errore dopo che la sovrascrittura era già cominciata (il file non è più quello di prima).
type shredRovinato struct{ err error }

func (e shredRovinato) Error() string { return e.err.Error() }
func (e shredRovinato) Unwrap() error { return e.err }

// shredDiscoMotivo: rifiuta i dischi di rete (anche le unità mappate come Z:) e le unità "subst":
// lì la sovrascrittura non si può garantire, o il file vero sta altrove.
func shredDiscoMotivo(p string) string {
	if strings.HasPrefix(p, `\\`) {
		return shredNoRete
	}
	vol := filepath.VolumeName(p)
	if len(vol) != 2 || vol[1] != ':' {
		return ""
	}
	if r, err := windows.UTF16PtrFromString(vol + `\`); err == nil && windows.GetDriveType(r) == windows.DRIVE_REMOTE {
		return shredNoRete
	}
	if n, err := windows.UTF16PtrFromString(vol); err == nil {
		buf := make([]uint16, 1024)
		if k, err := windows.QueryDosDevice(n, &buf[0], uint32(len(buf))); err == nil && k > 0 && strings.HasPrefix(windows.UTF16ToString(buf), `\??\`) {
			return shredNoSubst
		}
	}
	return ""
}

// percorsoLungo (P37): `C:\...` diventa `\\?\C:\...` (percorso assoluto pulito), così CreateFile apre
// anche i file con un percorso oltre i 260 caratteri. Gli altri percorsi restano come sono.
func percorsoLungo(p string) string {
	if len(p) < 3 || p[1] != ':' || (p[2] != '\\' && p[2] != '/') {
		return p
	}
	c := p[0] | 0x20
	if c < 'a' || c > 'z' {
		return p
	}
	return `\\?\` + filepath.Clean(p)
}

// shredAccesso: scrittura, cancellazione e attributi sulla stessa maniglia.
const shredAccesso = windows.GENERIC_WRITE | windows.DELETE | windows.FILE_READ_ATTRIBUTES | windows.FILE_WRITE_ATTRIBUTES | windows.SYNCHRONIZE

// shredApriCon apre il file con FILE_FLAG_OPEN_REPARSE_POINT e controlla la maniglia: è un file
// normale (non cartella, non collegamento), è proprio il percorso scelto e non è in Windows,
// Programmi o ProgramData. motivo != "" = rifiutato (la maniglia è già chiusa).
func shredApriCon(p string, accesso, condivisione uint32) (windows.Handle, uint32, string, error) {
	u, err := windows.UTF16PtrFromString(percorsoLungo(p)) // P37: anche oltre i 260 caratteri
	if err != nil {
		return 0, 0, "percorso speciale di Windows", nil
	}
	h, err := windows.CreateFile(u, accesso, condivisione, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_WRITE_THROUGH, 0)
	if err != nil {
		return 0, 0, "", err
	}
	if m := shredControllaManiglia(h, p); m != "" {
		_ = windows.CloseHandle(h)
		return 0, 0, m, nil
	}
	var fi windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &fi); err != nil {
		_ = windows.CloseHandle(h)
		return 0, 0, "", err
	}
	if fi.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 {
		return h, fi.FileAttributes, "", nil
	}
	// File di OneDrive (o di un altro servizio cloud): ha un segno speciale ma non è un collegamento
	// (shredControllaManiglia ha già rifiutato quelli che portano altrove). Lo riapro normalmente,
	// così Windows lo scarica se serve, e controllo che sia proprio lo stesso file nello stesso posto.
	_ = windows.CloseHandle(h) // la prima maniglia (senza condivisione) bloccherebbe la seconda
	h2, err := windows.CreateFile(u, accesso, condivisione, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_WRITE_THROUGH, 0)
	if err != nil {
		return 0, 0, "", err
	}
	var fi2 windows.ByHandleFileInformation
	ok := windows.GetFileInformationByHandle(h2, &fi2) == nil && stessoFile(&fi, &fi2) && shredControllaManiglia(h2, p) == ""
	if !ok {
		_ = windows.CloseHandle(h2)
		return 0, 0, "è un collegamento: non distruggo il file a cui porta", nil
	}
	return h2, fi2.FileAttributes, "", nil
}

// shredControllaManiglia: "" se la maniglia è il file scelto e si può distruggere.
func shredControllaManiglia(h windows.Handle, p string) string {
	var fi windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(h, &fi) != nil {
		return "non c'è più"
	}
	if fi.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		// collegamento simbolico o giunzione (segni "che portano altrove"): mai. Gli altri segni
		// (file di OneDrive non ancora scaricati, deduplica) restano file veri.
		var tag struct{ Attr, Tag uint32 }
		if windows.GetFileInformationByHandleEx(h, windows.FileAttributeTagInfo, (*byte)(unsafe.Pointer(&tag)), uint32(unsafe.Sizeof(tag))) != nil ||
			tag.Tag&0x20000000 != 0 { // IsReparseTagNameSurrogate
			return "è un collegamento: non distruggo il file a cui porta"
		}
	}
	if fi.NumberOfLinks > 1 {
		// collegamento fisso: lo stesso contenuto ha anche un altro nome, magari in Programmi
		return "è un collegamento: non distruggo il file a cui porta"
	}
	if fi.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
		return "non è un file normale"
	}
	fin := percorsoFinale(h)
	if fin == "" {
		// i dischi di rete li ha già rifiutati shredDiscoMotivo: qui arrivano altri errori di
		// Windows (volume montato in una cartella, accesso negato...), quindi un motivo generico e vero
		return shredNoPosto
	}
	if !strings.EqualFold(fin, filepath.Clean(p)) {
		// il file non porta altrove (controllato sopra): è una cartella del percorso, o un'unità subst
		return shredNoAltro
	}
	cl := strings.ToLower(fin)
	for _, r := range []string{winDir(), programFilesDir(), cartellaNota(windows.FOLDERID_ProgramFilesX86), cartellaNota(windows.FOLDERID_ProgramData)} {
		if r != "" && strings.HasPrefix(cl, strings.ToLower(filepath.Clean(r))+"\\") {
			return "è un file di Windows o di un programma"
		}
	}
	return ""
}

// shredApri: la maniglia per distruggere il file. Un file "sola lettura" non si apre in scrittura:
// prima tolgo l'attributo con una maniglia controllata allo stesso modo (mai per nome), poi riapro
// e ricontrollo.
func shredApri(p string) (windows.Handle, uint32, string, error) {
	h, attr, motivo, err := shredApriCon(p, shredAccesso, 0) // nessun altro lo tiene aperto intanto
	if motivo != "" || err == nil || !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return h, attr, motivo, err
	}
	ha, a, motivo, err2 := shredApriCon(p, windows.FILE_READ_ATTRIBUTES|windows.FILE_WRITE_ATTRIBUTES|windows.SYNCHRONIZE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE)
	if motivo != "" {
		return 0, 0, motivo, nil
	}
	if err2 != nil || a&windows.FILE_ATTRIBUTE_READONLY == 0 {
		if ha != 0 {
			_ = windows.CloseHandle(ha)
		}
		return 0, 0, "", err // non era "sola lettura": il rifiuto vero è l'altro
	}
	// "Sola lettura": la tolgo (il file l'hai scelto tu per distruggerlo).
	ib := infoBase{FileAttributes: a & attrImpostabili &^ windows.FILE_ATTRIBUTE_READONLY}
	if ib.FileAttributes == 0 {
		ib.FileAttributes = windows.FILE_ATTRIBUTE_NORMAL
	}
	errA := windows.SetFileInformationByHandle(ha, windows.FileBasicInfo, (*byte)(unsafe.Pointer(&ib)), uint32(unsafe.Sizeof(ib)))
	_ = windows.CloseHandle(ha)
	if errA != nil {
		return 0, 0, "", err
	}
	return shredApriCon(p, shredAccesso, 0)
}

// shredScrivi: dati casuali su tutto il file, un nome a caso e la cancellazione, sempre con h.
func shredScrivi(h windows.Handle, attr uint32) error {
	var fi windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &fi); err != nil {
		return err
	}
	size := int64(fi.FileSizeHigh)<<32 | int64(fi.FileSizeLow)
	chunk := make([]byte, 1<<20)
	var toccato bool
	err := shredSovrascrivi(h, size, chunk, &toccato)
	if err != nil && !toccato {
		return err // non ho scritto niente: il file è ancora quello di prima
	}
	if err != nil {
		return shredRovinato{err}
	}
	// un nome a caso nella stessa cartella (il nome vero non resta nel disco); se non riesce, pazienza
	if fin := percorsoFinale(h); fin != "" {
		nb := make([]byte, 8)
		_, _ = rand.Read(nb)
		shredRinomina(h, filepath.Join(filepath.Dir(fin), fmt.Sprintf("%x.tmp", nb)))
	}
	if !cancellaAperto(h, attr&^windows.FILE_ATTRIBUTE_READONLY, shredAccesso) {
		if !toccato {
			return errors.New("non cancellato") // file vuoto: non c'era niente da sovrascrivere
		}
		return shredRovinato{errors.New("non cancellato")}
	}
	return nil
}

// shredSovrascrivi: riscrive il file con dati casuali. toccato = almeno una scrittura è partita
// (anche una scrittura che fallisce può aver già cambiato una parte del file).
func shredSovrascrivi(h windows.Handle, size int64, chunk []byte, toccato *bool) error {
	var done int64
	for done < size {
		n := int64(len(chunk))
		if size-done < n {
			n = size - done
		}
		if _, err := rand.Read(chunk[:n]); err != nil {
			return err
		}
		ov := windows.Overlapped{Offset: uint32(done), OffsetHigh: uint32(done >> 32)}
		var scritti uint32
		*toccato = true
		if err := windows.WriteFile(h, chunk[:n], &scritti, &ov); err != nil {
			return err
		}
		if int64(scritti) != n {
			return errors.New("scrittura incompleta")
		}
		done += n
	}
	return windows.FlushFileBuffers(h)
}

// shredRinomina: FILE_RENAME_INFO sulla maniglia aperta (senza sostituire un file che c'è già).
func shredRinomina(h windows.Handle, nuovo string) {
	nome, err := windows.UTF16FromString(nuovo)
	if err != nil {
		return
	}
	nome = nome[:len(nome)-1] // senza lo zero finale: la lunghezza la dice FileNameLength
	// x64: Flags (4) + spazio (4), RootDirectory (8), FileNameLength (4), FileName...
	const testa = 20
	buf := make([]byte, testa+2*len(nome)+2)
	*(*uint32)(unsafe.Pointer(&buf[16])) = uint32(2 * len(nome))
	for i, c := range nome {
		buf[testa+2*i] = byte(c)
		buf[testa+2*i+1] = byte(c >> 8)
	}
	_ = windows.SetFileInformationByHandle(h, windows.FileRenameInfo, &buf[0], uint32(len(buf)))
}

func cancelShutdown() string {
	annullaFineTasso() // il conto alla rovescia di Tasso (quando shutdown.exe non era stato accettato)
	togliBentornato()  // niente riavvio: niente "Bentornato" al prossimo avvio
	// 1116 = nessuno spegnimento in corso (va bene: non c'è niente da annullare). Ogni altro errore
	// lo dico: il PC potrebbe spegnersi lo stesso e il lavoro non salvato andrebbe perso.
	if _, err := runHiddenTimeout(20*time.Second, "shutdown.exe", "/a"); err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) || ee.ExitCode() != 1116 {
			return trGo("Non sono riuscito ad annullare: salva subito il tuo lavoro.")
		}
	}
	return "ok"
}

// bgCall: come async, ma la risposta arriva a JS con onBg {id, r} (vedi callBg nell'interfaccia).
func bgCall(kind, id string, f func() string) string {
	return async(kind, func() {
		r := "Errore interno."
		defer func() { emit("onBg", map[string]interface{}{"id": id, "r": r}) }()
		if kind == "sched" {
			attivitaMu.Lock()
			defer attivitaMu.Unlock()
		}
		r = f()
	})
}
