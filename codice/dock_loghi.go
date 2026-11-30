package main

// Tasso Dock: le icone vere delle app (WhatsApp, Spotify, Discord…) al posto delle lettere.
//
// L'icona si prende solo dal PC: dal programma installato (pacchetto dello Store, collegamento del
// menu Start o il programma che sta girando) o da Windows stesso, che per ogni avviso dice anche il
// logo dell'app (lo legge lo script degli avvisi). Niente internet, niente immagini inventate: se
// un'icona non si trova resta il pallino colorato con la lettera.
//
// Ogni icona ha una chiave:
//   "app:<id>"  un'app conosciuta (dock.Apps), cercata per nome tra i programmi installati;
//   "id:<aumid>" il programma che ha mandato l'avviso o che suona (identificativo di Windows).
// La pagina riceve per ogni avviso e per la musica l'elenco delle chiavi in ordine e usa la prima
// che ha un'icona.

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"tasso/dock"
)

var (
	dkLogoMu    sync.Mutex
	dkLoghi     = map[string]string{}    // chiave -> icona (data:image/png) — solo quelle trovate
	dkLogoProva = map[string]time.Time{} // chiave -> quando l'ho cercata senza trovarla
	dkLogoCoda  = map[string][2]string{} // chiave -> {id app, aumid} da cercare
	dkLogoGira  bool
)

// dockChiaviLogo: le chiavi dell'icona per un'app, dalla più giusta alla meno.
// Per un avviso arrivato da un browser (WhatsApp Web da Chrome) prima l'app vera, poi il browser.
func dockChiaviLogo(appID, aumid string) []string {
	var out []string
	if appID != "" && appID != "altro" {
		out = append(out, "app:"+appID)
	}
	if a := strings.ToLower(strings.TrimSpace(aumid)); a != "" {
		out = append(out, "id:"+a)
	}
	for _, k := range out {
		dockLogoChiedi(k, appID, aumid)
	}
	return out
}

// dockLoghi: tutte le icone trovate (la pagina le chiede quando si apre).
func dockLoghi() map[string]string {
	dkLogoMu.Lock()
	defer dkLogoMu.Unlock()
	out := make(map[string]string, len(dkLoghi))
	for k, v := range dkLoghi {
		out[k] = v
	}
	return out
}

// dockLogoMetti: un'icona trovata va in memoria e alla pagina. La prima trovata resta.
func dockLogoMetti(k, img string) {
	if k == "" || img == "" {
		return
	}
	dkLogoMu.Lock()
	if _, c := dkLoghi[k]; c {
		dkLogoMu.Unlock()
		return
	}
	if len(dkLoghi) > 200 {
		dkLoghi = map[string]string{}
	}
	dkLoghi[k] = img
	delete(dkLogoProva, k)
	dkLogoMu.Unlock()
	dockManda("logo", map[string]string{"k": k, "img": img})
}

// dockLogoDaWindows: il logo che Windows ha dato per un avviso (riga "LOGO" dello script).
func dockLogoDaWindows(aumid, appID, b64 string) {
	b, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(b) == 0 || len(b) > 300<<10 {
		return
	}
	img := pngSicuro(b)
	if img == "" {
		return
	}
	a := strings.ToLower(strings.TrimSpace(aumid))
	if a == "" {
		return
	}
	dockLogoMetti("id:"+a, img)
	// è proprio il programma di quell'app (non un browser che la mostra): vale anche per l'app
	if appID != "" && appID != "altro" && !dock.IsBrowser(a) {
		dockLogoMetti("app:"+appID, img)
	}
}

// dockLogoChiedi mette in coda la ricerca di un'icona che non ho ancora.
func dockLogoChiedi(k, appID, aumid string) {
	dkLogoMu.Lock()
	if _, c := dkLoghi[k]; c {
		dkLogoMu.Unlock()
		return
	}
	if t, ok := dkLogoProva[k]; ok && time.Since(t) < 10*time.Minute {
		dkLogoMu.Unlock()
		return
	}
	dkLogoCoda[k] = [2]string{appID, aumid}
	if dkLogoGira {
		dkLogoMu.Unlock()
		return
	}
	dkLogoGira = true
	dkLogoMu.Unlock()
	go dockLogoLavora()
}

// dockLogoLavora: una ricerca alla volta, su un thread con COM (serve per i collegamenti).
func dockLogoLavora() {
	defer guard("dock:loghi")
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err == nil {
		defer windows.CoUninitialize()
	}
	finito := false
	defer func() { // anche dopo un errore la prossima richiesta può ripartire
		if !finito {
			dkLogoMu.Lock()
			dkLogoGira = false
			dkLogoMu.Unlock()
		}
	}()
	for {
		dkLogoMu.Lock()
		var k string
		var v [2]string
		for k, v = range dkLogoCoda {
			break
		}
		if k == "" {
			// coda vuota: "non gira più" nello stesso lucchetto, così una richiesta che arriva
			// adesso fa partire un lavoro nuovo invece di restare in coda
			dkLogoGira, finito = false, true
			dkLogoMu.Unlock()
			return
		}
		delete(dkLogoCoda, k)
		_, c := dkLoghi[k]
		dkLogoMu.Unlock()
		if c {
			continue
		}
		img := ""
		if strings.HasPrefix(k, "app:") {
			img = dockLogoPerApp(strings.TrimPrefix(k, "app:"), v[1])
		} else {
			img = dockLogoPerAumid(v[1])
		}
		if img != "" {
			dockLogoMetti(k, img)
		} else {
			dkLogoMu.Lock()
			if _, c := dkLoghi[k]; !c {
				dkLogoProva[k] = time.Now()
			}
			dkLogoMu.Unlock()
		}
	}
}

// dockLogoPerApp: l'icona di un'app conosciuta. Prima il programma che ha mandato l'avviso (se non è
// un browser), poi i pacchetti dello Store e i collegamenti del menu Start col suo nome.
func dockLogoPerApp(appID, aumid string) string {
	app, ok := dock.AppPerID(appID)
	if !ok {
		return ""
	}
	if aumid != "" && !dock.IsBrowser(aumid) {
		if s := dockLogoPerAumid(aumid); s != "" {
			return s
		}
	}
	parole := append([]string{strings.ToLower(app.Nome)}, app.Parole()...)
	// pacchetti dello Store ("5319275A.WhatsAppDesktop", "SpotifyAB.SpotifyMusic"…)
	var pk []pacchettoAppx
	for _, p := range pacchettiAggiornamenti() {
		n := strings.ToLower(p.nome)
		for _, w := range parole {
			if w != "" && strings.Contains(strings.ReplaceAll(n, " ", ""), strings.ReplaceAll(w, " ", "")) {
				pk = append(pk, p)
				break
			}
		}
	}
	sort.SliceStable(pk, func(i, j int) bool { return versionePiuNuova(pk[i].versione, pk[j].versione) })
	for _, p := range pk {
		if s := logoPacchetto(p.cartella, false); s != "" {
			return s
		}
	}
	// collegamenti del menu Start (anche quelli delle app web installate da Chrome o Edge)
	lnk := dockCollegamentiStart()
	for giro := 0; giro < 2; giro++ {
		for _, p := range lnk {
			n := strings.ToLower(strings.TrimSuffix(filepath.Base(p), filepath.Ext(p)))
			if strings.Contains(n, "uninstall") || strings.Contains(n, "disinstall") {
				continue
			}
			for _, w := range parole {
				if w == "" {
					continue
				}
				if (giro == 0 && n == w) || (giro == 1 && strings.Contains(n, w)) {
					if s := iconFrom(p); s != "" {
						return s
					}
				}
			}
		}
	}
	return ""
}

// i browser e altri programmi che Windows chiama con un nome corto
var dkAumidExe = map[string]string{
	"msedge": "msedge.exe", "chrome": "chrome.exe", "308046b0af4a39cb": "firefox.exe",
	"firefox": "firefox.exe", "opera": "opera.exe", "brave": "brave.exe", "vivaldi": "vivaldi.exe",
}

// dockLogoPerAumid: l'icona del programma con quell'identificativo di Windows.
func dockLogoPerAumid(aumid string) string {
	a := strings.TrimSpace(aumid)
	low := strings.ToLower(a)
	if low == "" {
		return ""
	}
	// app dello Store: "Famiglia!App"
	if i := strings.Index(a, "!"); i > 0 {
		fam := strings.ToLower(a[:i])
		var pk []pacchettoAppx
		for _, p := range pacchettiAggiornamenti() {
			if famigliaPacchetto(p.nomeCompleto) == fam {
				pk = append(pk, p)
			}
		}
		sort.SliceStable(pk, func(i, j int) bool { return versionePiuNuova(pk[i].versione, pk[j].versione) })
		for _, p := range pk {
			if s := logoPacchetto(p.cartella, false); s != "" {
				return s
			}
		}
		return ""
	}
	exe := ""
	switch {
	case strings.HasSuffix(low, ".exe"):
		exe = filepath.Base(strings.ReplaceAll(low, "/", `\`))
	case dkAumidExe[low] != "":
		exe = dkAumidExe[low]
	}
	if exe != "" {
		if p := processoPerNome(exe); p != "" {
			if s := estraiIcona(p, 0, 64); s != "" {
				return s
			}
		}
	}
	// percorso completo ("C:\...\app.exe" o "{cartella nota}\...\app.exe")
	if strings.HasSuffix(low, ".exe") && filepath.IsAbs(a) {
		if st, err := os.Stat(a); err == nil && !st.IsDir() {
			return estraiIcona(a, 0, 64)
		}
	}
	return ""
}

// famigliaPacchetto: "Nome_Versione_Arch_Risorsa_Editore" -> "nome_editore" (minuscolo).
func famigliaPacchetto(full string) string {
	p := strings.Split(full, "_")
	if len(p) != 5 {
		return ""
	}
	return strings.ToLower(p[0] + "_" + p[4])
}

// processiAccesi: i nomi (minuscoli, es. "discord.exe") dei programmi accesi adesso.
func processiAccesi() map[string]bool {
	m := map[string]bool{}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return m
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		m[strings.ToLower(windows.UTF16ToString(pe.ExeFile[:]))] = true
	}
	return m
}

// processoPerNome: il percorso del primo programma acceso con quel nome (es. "spotify.exe").
func processoPerNome(exe string) string {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		if strings.EqualFold(windows.UTF16ToString(pe.ExeFile[:]), exe) {
			if p := processPath(pe.ProcessID); p != "" {
				return p
			}
		}
	}
	return ""
}

var (
	dkLnkMu     sync.Mutex
	dkLnk       []string
	dkLnkQuando time.Time
)

// dockCollegamentiStart: i collegamenti del menu Start (di tutti e dell'utente), letti ogni 5 minuti.
func dockCollegamentiStart() []string {
	dkLnkMu.Lock()
	defer dkLnkMu.Unlock()
	if dkLnk != nil && time.Since(dkLnkQuando) < 5*time.Minute {
		return dkLnk
	}
	dkLnk = []string{}
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_Programs, windows.FOLDERID_CommonPrograms} {
		radice := cartellaNota(id)
		if radice == "" {
			continue
		}
		_ = filepath.WalkDir(radice, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if rel, e := filepath.Rel(radice, p); e == nil && strings.Count(rel, string(filepath.Separator)) >= 2 {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.EqualFold(filepath.Ext(p), ".lnk") && len(dkLnk) < 2000 {
				dkLnk = append(dkLnk, p)
			}
			return nil
		})
	}
	dkLnkQuando = time.Now()
	return dkLnk
}
