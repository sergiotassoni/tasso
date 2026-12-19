package main

// Tasso gira da amministratore. Pagine web, giochi e file scaricati invece devono partire come
// programmi normali: li faccio aprire a Esplora file, che gira senza permessi di amministratore.

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// explorerExe: Esplora file dalla vera cartella di Windows (chiesta a Windows, non presa da SystemRoot).
func explorerExe() string { return filepath.Join(winDir(), "explorer.exe") }

// isWebURL: indirizzi che si possono aprire con il browser (o con il launcher del gioco).
func isWebURL(u string) bool {
	l := strings.ToLower(u)
	for _, p := range []string{"https://", "http://", "steam://", "com.epicgames.launcher://", "riotclient://", "battlenet://", "uplay://", "origin2://", "goggalaxy://", "ms-windows-store://", "ms-settings:", "windowsdefender:", "discord://", "mailto:", "amazon-games://", `shell:appsfolder\`} {
		if strings.HasPrefix(l, p) {
			return !strings.ContainsAny(u, "\"\r\n")
		}
	}
	return false
}

// urlDiTasso: un indirizzo https dei posti di Tasso (il progetto su GitHub e il suo sito), senza
// utente, password o porta. Solo questi si aprono da goOpenURL (la pagina).
func urlDiTasso(u string) bool {
	if !strings.HasPrefix(u, "https://") || strings.ContainsAny(u, "\"\r\n\\ ") {
		return false
	}
	p, err := url.Parse(u)
	if err != nil || p.User != nil || p.Port() != "" || p.Scheme != "https" {
		return false
	}
	// niente ".." (anche scritto %2e%2e) né barre nascoste: il browser li risolve e
	// github.com/sergiotassoni/../altro porterebbe al progetto di un altro
	if l := strings.ToLower(u); strings.Contains(p.Path, "..") || strings.Contains(l, "%2f") || strings.Contains(l, "%5c") {
		return false
	}
	h := strings.ToLower(p.Host)
	switch h {
	case "github.com", "raw.githubusercontent.com":
		return strings.HasPrefix(p.Path, "/sergiotassoni/")
	case "sergiotassoni.github.io":
		return p.Path == "/tasso" || strings.HasPrefix(p.Path, "/tasso/")
	}
	return false
}

// openUser apre un file, una cartella o un programma come utente normale.
// Con argomenti lo chiede alla shell del desktop (avviaDaUtente); solo se non risponde passa da un
// collegamento temporaneo, perché Esplora file non accetta argomenti.
func openUser(p, args string) bool {
	if strings.ContainsAny(p, "\"\r\n") {
		return false
	}
	if args == "" {
		return openPath(explorerExe(), "\""+p+"\"")
	}
	if !fileExists(p) {
		return false
	}
	// Il collegamento lo preparo in sottofondo (ci vuole un secondo): la finestra di Tasso non si blocca.
	go func() {
		defer guard("openuser.go:39")
		if avviaDaUtente(p, args, filepath.Dir(p), false) == nil {
			return
		}
		// 3.1: se il collegamento non si crea, NON apro il programma da amministratore (prima succedeva).
		// Il collegamento sta solo nella cartella di lavoro di Tasso in Programmi (scrivono solo gli
		// amministratori): in AppData\Tasso\tmp un altro programma potrebbe cambiare la cartella in una
		// giunzione e farmi cancellare (os.Remove qui sotto) un file di Windows.
		var lnk string
		for _, dir := range []string{scriptDir()} {
			if dir == "" || dir == "tmp" { // cartella di lavoro non pronta: mai un percorso relativo
				continue
			}
			_ = creaCartellaApp(dir) // fuori da appDir (scriptDir) è come os.MkdirAll
			try := filepath.Join(dir, "apri-"+time.Now().Format("150405.000")+".lnk")
			r := runPSArgs(lnkScript, map[string]interface{}{"lnk": try, "t": p, "a": args, "w": filepath.Dir(p)}, time.Minute, nil)
			if r.Err == nil && fileExists(try) {
				lnk = try
				break
			}
		}
		if lnk == "" {
			// G4-5: chi ha chiamato ha già detto "aperto": lo si dice all'utente, e nel registro il
			// percorso senza il nome dell'utente.
			logPanic("openuser", "collegamento non creato per "+senzaDatiUtente(p), nil)
			trayAvviso("Tasso", trGo("Non sono riuscito ad aprire il programma: aprilo dal menu Start."), false)
			return
		}
		openPath(explorerExe(), "\""+lnk+"\"")
		time.Sleep(time.Minute)
		_ = os.Remove(lnk)
	}()
	return true
}

const lnkScript = `
$sh = New-Object -ComObject WScript.Shell
$l = $sh.CreateShortcut([string]$A.lnk)
$l.TargetPath = [string]$A.t
$l.Arguments = [string]$A.a
$l.WorkingDirectory = [string]$A.w
$l.Save()
`
