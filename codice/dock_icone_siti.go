package main

// Tasso Island: le icone vere dei siti (Gmail, Outlook, Proton…) al posto della lettera.
//
// Sergio voleva le icone originali. Tasso non ne porta dentro nessuna: chiede al sito stesso la
// sua icona (favicon, la stessa che si vede nella scheda del browser), una volta sola, e la tiene
// in una cartella di Tasso. Solo immagini vere (PNG, ICO, GIF, JPEG controllati dai primi byte),
// al massimo 200 KB; se il sito non la dà resta il tondo colorato con la lettera. Al sito arriva
// solo la richiesta dell'icona: nessun dato dell'utente.

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	dkSitiMu    sync.Mutex
	dkSitiIco   = map[string]string{}    // host -> data:image/...
	dkSitiProva = map[string]time.Time{} // host -> ultima prova andata male
	dkSitiGira  = map[string]bool{}
)

// dove cercarla: prima gli indirizzi giusti dei siti pronti, poi quelli soliti di ogni sito
var dkSitiDove = map[string][]string{
	"mail.google.com":    {"https://ssl.gstatic.com/ui/v1/icons/mail/rfr/gmail.ico", "https://mail.google.com/favicon.ico"},
	"outlook.office.com": {"https://outlook.office.com/favicon.ico", "https://outlook.live.com/favicon.ico", "https://res.cdn.office.net/assets/mail/pwa/v1/pngs/apple-touch-icon.png"},
	"outlook.live.com":   {"https://outlook.live.com/favicon.ico", "https://outlook.office.com/favicon.ico"},
	"luna.amazon.com":    {"https://luna.amazon.com/favicon.ico", "https://luna.amazon.com/apple-touch-icon.png"},
	"mail.proton.me":     {"https://mail.proton.me/assets/favicon.ico", "https://account.proton.me/assets/favicon.ico", "https://proton.me/favicon.ico"},
}

// C3B-N9: le icone dei siti nella cartella dei dati di Tasso (%LOCALAPPDATA%\Tasso\icone-siti), non in
// Programmi (cartella leggibile da tutti gli account); si scrivono con scriviFileApp (niente percorsi
// che passano da collegamenti).
func dkSitiCartella() string { return filepath.Join(appDir, "icone-siti") }

// hostSicuro: solo lettere, numeri, punti e trattini (diventa anche il nome del file)
func hostSicuro(h string) bool {
	if h == "" || len(h) > 120 || strings.Contains(h, "..") {
		return false
	}
	for _, c := range h {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' || c == '-') {
			return false
		}
	}
	return true
}

// tipoImmagine: il tipo vero dai primi byte ("" = non è un'immagine che accetto)
func tipoImmagine(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case len(b) > 6 && b[0] == 0 && b[1] == 0 && b[2] == 1 && b[3] == 0 && b[4] > 0:
		return "image/x-icon"
	case bytes.HasPrefix(b, []byte("GIF8")):
		return "image/gif"
	case bytes.HasPrefix(b, []byte("\xff\xd8\xff")):
		return "image/jpeg"
	}
	return ""
}

// dockIconeSiti: le icone già trovate (host -> immagine) per la pagina.
func dockIconeSiti() map[string]string {
	dkSitiMu.Lock()
	defer dkSitiMu.Unlock()
	out := make(map[string]string, len(dkSitiIco))
	for k, v := range dkSitiIco {
		out[k] = v
	}
	return out
}

// dockIconaSitoChiedi: se l'icona di quel sito non c'è ancora, la cerca (in un filo a parte):
// prima nella cartella di Tasso, poi sul sito. Dopo un errore riprova solo dopo 6 ore.
func dockIconaSitoChiedi(host string) {
	host = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(host)), "www.")
	if !hostSicuro(host) {
		return
	}
	dkSitiMu.Lock()
	if _, c := dkSitiIco[host]; c || dkSitiGira[host] || time.Since(dkSitiProva[host]) < 6*time.Hour {
		dkSitiMu.Unlock()
		return
	}
	dkSitiGira[host] = true
	dkSitiMu.Unlock()
	go func() {
		defer guard("dock:iconaSito")
		img := ""
		f := filepath.Join(dkSitiCartella(), host+".ico")
		if b, err := os.ReadFile(f); err == nil && len(b) <= 200<<10 {
			if t := tipoImmagine(b); t != "" {
				img = "data:" + t + ";base64," + base64.StdEncoding.EncodeToString(b)
			}
		}
		if img == "" {
			dove := append(append([]string{}, dkSitiDove[host]...), "https://"+host+"/favicon.ico", "https://"+host+"/apple-touch-icon.png")
			for _, u := range dove {
				b, err := httpGet(u, 200<<10, 8*time.Second)
				if err != nil || len(b) < 16 {
					continue
				}
				t := tipoImmagine(b)
				if t == "" {
					continue // una pagina HTML (accesso, errore): non è un'icona
				}
				img = "data:" + t + ";base64," + base64.StdEncoding.EncodeToString(b)
				if os.MkdirAll(dkSitiCartella(), 0o755) == nil {
					_ = scriviFileApp(f, b, 0o644)
				}
				break
			}
		}
		dkSitiMu.Lock()
		delete(dkSitiGira, host)
		if img != "" {
			dkSitiIco[host] = img
		} else {
			dkSitiProva[host] = time.Now()
		}
		dkSitiMu.Unlock()
	}()
}

// ------------------------------------------------------------------ browser pronti (Firefox, Chrome…)

// i browser che si mettono nell'isola con un tocco, con la loro icona vera presa dal programma
var dkBrowser = []struct {
	id, nome string
	dove     []string
}{
	{"firefox", "Firefox", []string{`%ProgramFiles%\Mozilla Firefox\firefox.exe`, `%ProgramFiles(x86)%\Mozilla Firefox\firefox.exe`, `%LOCALAPPDATA%\Mozilla Firefox\firefox.exe`}},
	{"chrome", "Chrome", []string{`%ProgramFiles%\Google\Chrome\Application\chrome.exe`, `%ProgramFiles(x86)%\Google\Chrome\Application\chrome.exe`, `%LOCALAPPDATA%\Google\Chrome\Application\chrome.exe`}},
	{"edge", "Edge", []string{`%ProgramFiles(x86)%\Microsoft\Edge\Application\msedge.exe`, `%ProgramFiles%\Microsoft\Edge\Application\msedge.exe`}},
	{"brave", "Brave", []string{`%ProgramFiles%\BraveSoftware\Brave-Browser\Application\brave.exe`, `%LOCALAPPDATA%\BraveSoftware\Brave-Browser\Application\brave.exe`}},
	{"opera", "Opera", []string{`%LOCALAPPDATA%\Programs\Opera\opera.exe`, `%ProgramFiles%\Opera\opera.exe`}},
	// i launcher dei giochi (Sergio): stessa cosa, icona vera presa dal programma
	{"steam", "Steam", []string{`%ProgramFiles(x86)%\Steam\steam.exe`, `%ProgramFiles%\Steam\steam.exe`, `C:\Steam\steam.exe`, `D:\Steam\steam.exe`}},
	{"epic", "Epic Games", []string{`%ProgramFiles(x86)%\Epic Games\Launcher\Portal\Binaries\Win64\EpicGamesLauncher.exe`, `%ProgramFiles(x86)%\Epic Games\Launcher\Portal\Binaries\Win32\EpicGamesLauncher.exe`, `%ProgramFiles%\Epic Games\Launcher\Portal\Binaries\Win64\EpicGamesLauncher.exe`}},
	// League of Legends si apre dal Riot Client (è il modo ufficiale: il client di LoL da solo no)
	{"riot", "Riot Client", []string{`C:\Riot Games\Riot Client\RiotClientServices.exe`, `D:\Riot Games\Riot Client\RiotClientServices.exe`, `%ProgramFiles%\Riot Games\Riot Client\RiotClientServices.exe`}},
}

// dockBrowserTrova: il percorso del browser sul PC ("" se non c'è)
func dockBrowserTrova(id string) (nome, percorso string) {
	for _, b := range dkBrowser {
		if b.id != id {
			continue
		}
		for _, d := range b.dove {
			p := os.ExpandEnv(strings.NewReplacer("%ProgramFiles%", "${ProgramFiles}", "%ProgramFiles(x86)%", "${ProgramFiles(x86)}", "%LOCALAPPDATA%", "${LOCALAPPDATA}").Replace(d))
			if !strings.Contains(p, "${") && !strings.HasPrefix(p, `\`) && fileExists(p) {
				return b.nome, p
			}
		}
	}
	return "", ""
}

// Quali browser e app dello Store sono installati si rilegge al massimo una volta al minuto (come
// dockAppTel): a isola aperta i dati arrivano ogni secondo e ogni volta erano ~24 controlli su disco
// (anche D:, che può essere un disco di rete staccato o un USB che dorme). Il confronto con le app già
// nell'isola si fa sempre: dopo un "Aggiungi" la lista è giusta subito.
type dkTrovato struct{ id, nome, percorso, aumid, appID string }

var (
	dkProntiMu     sync.Mutex
	dkBrowserCache []dkTrovato
	dkBrowserT     time.Time
	dkNegozioCache []dkTrovato
	dkNegozioT     time.Time
)

func dockBrowserInstallati() []dkTrovato {
	dkProntiMu.Lock()
	defer dkProntiMu.Unlock()
	if !dkBrowserT.IsZero() && time.Since(dkBrowserT) < time.Minute {
		return dkBrowserCache
	}
	var l []dkTrovato
	for _, b := range dkBrowser {
		if nome, p := dockBrowserTrova(b.id); p != "" {
			l = append(l, dkTrovato{id: b.id, nome: nome, percorso: p})
		}
	}
	dkBrowserCache, dkBrowserT = l, time.Now()
	return l
}

func dockNegozioInstallati() []dkTrovato {
	dkProntiMu.Lock()
	defer dkProntiMu.Unlock()
	if !dkNegozioT.IsZero() && time.Since(dkNegozioT) < time.Minute {
		return dkNegozioCache
	}
	var l []dkTrovato
	for _, a := range dkNegozio {
		if nome, aumid, appID := dockNegozioTrova(a.id); aumid != "" {
			l = append(l, dkTrovato{id: a.id, nome: nome, aumid: aumid, appID: appID})
		}
	}
	dkNegozioCache, dkNegozioT = l, time.Now()
	return l
}

// dockBrowserPronti: i browser installati che non sono ancora nell'isola, con l'icona vera.
func dockBrowserPronti(mie []string) []map[string]string {
	out := []map[string]string{}
	for _, b := range dockBrowserInstallati() {
		nome, p := b.nome, b.percorso
		gia := false
		for _, m := range mie {
			gia = gia || strings.EqualFold(m, p)
		}
		if gia {
			continue
		}
		k := strings.ToLower(p)
		dkIconeMu.Lock()
		ic, ok := dkIconeMie[k]
		dkIconeMu.Unlock()
		if !ok {
			ic = estraiIcona(p, 0, 64)
			dkIconeMu.Lock()
			dkIconeMie[k] = ic
			dkIconeMu.Unlock()
		}
		out = append(out, map[string]string{"id": b.id, "nome": nome, "icona": ic})
	}
	return out
}

// ------------------------------------------------------------------ widget Discord

var (
	dkDiscordMu  sync.Mutex
	dkDiscordIco string
	dkDiscordT   time.Time
)

// dockDiscordIcona: l'icona vera di Discord presa dal suo programma (Discord si installa per
// utente in %LOCALAPPDATA%\Discord\app-<versione>\Discord.exe). Si cerca al massimo una volta
// ogni 10 minuti: "" se Discord non c'è.
func dockDiscordIcona() string {
	dkDiscordMu.Lock()
	defer dkDiscordMu.Unlock()
	if dkDiscordIco != "" || time.Since(dkDiscordT) < 10*time.Minute {
		return dkDiscordIco
	}
	dkDiscordT = time.Now()
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		return ""
	}
	for _, nome := range []string{"Discord", "DiscordPTB", "DiscordCanary"} {
		cart, _ := filepath.Glob(filepath.Join(base, nome, "app-*"))
		for i := len(cart) - 1; i >= 0; i-- { // la versione più nuova è in fondo
			p := filepath.Join(cart[i], nome+".exe")
			if fileExists(p) {
				if ic := estraiIcona(p, 0, 64); ic != "" {
					dkDiscordIco = ic
					return ic
				}
			}
		}
	}
	return ""
}

// ------------------------------------------------------------------ app del Microsoft Store (WhatsApp, Collegamento al telefono)

// Le app del Microsoft Store non hanno un .exe da scegliere: queste due si mettono nell'isola con un
// tocco. Nell'isola si salvano come "negozio:<id>" e si aprono con Windows (shell:appsfolder),
// come dal menu Start. Le loro notifiche (messaggi e chiamate, anche quelle del telefono che
// Collegamento al telefono mostra sul PC) le legge già Tasso Island, se le notifiche sono accese.
var dkNegozio = []struct{ id, nome, famiglia, appID string }{
	{"whatsapp", "WhatsApp", "5319275A.WhatsAppDesktop_cv1g1gvanyjgm", "whatsapp"},
	{"telefono", "Collegamento al telefono", "Microsoft.YourPhone_8wekyb3d8bbwe", "telefono"},
}

// dockNegozioTrova: nome e AUMID dell'app se è installata per questo utente ("" se no).
func dockNegozioTrova(id string) (nome, aumid, appID string) {
	base := os.Getenv("LOCALAPPDATA")
	for _, a := range dkNegozio {
		if a.id == id && base != "" && dirExists(filepath.Join(base, "Packages", a.famiglia)) {
			return a.nome, a.famiglia + "!App", a.appID
		}
	}
	return "", "", ""
}

// dockNegozioPronti: le app del Store installate che non sono ancora nell'isola.
func dockNegozioPronti(mie []string) []map[string]interface{} {
	out := []map[string]interface{}{}
	for _, a := range dockNegozioInstallati() {
		nome, aumid, appID := a.nome, a.aumid, a.appID
		gia := false
		for _, m := range mie {
			gia = gia || strings.EqualFold(m, "negozio:"+a.id)
		}
		if !gia {
			out = append(out, map[string]interface{}{"id": a.id, "nome": nome, "loghi": dockChiaviLogo(appID, aumid)})
		}
	}
	return out
}
