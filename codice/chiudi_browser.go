package main

// "Chiudi tutto e pulisci" (3.3.4, chiesto da Sergio): il pulsante nella finestra della pulizia. Chiude i programmi
// dell'elenco (browser e app con la loro cache) come farebbe la X in alto a destra. Se un programma chiede qualcosa
// (testo non salvato, download in corso) o non risponde, la sua finestra resta e la pulizia lo salta come sempre.
// Alcune app chiuse con la X restano accese vicino all'orologio: a quelle dico di spegnersi come fa Windows alla
// disconnessione; Discord, Teams e Spotify, se non hanno più finestre, le spengo del tutto (la conferma lo dice).
// Parte solo dopo la conferma nella finestra, mai da solo e mai nella pulizia programmata.

import (
	"slices"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// browserChiudibili: gli stessi nomi di pulizia.PSBrowserRoots (il test controlla che coincidano).
// Dalla pagina arriva solo il nome: con queste liste non può mai chiudere altri programmi.
var browserChiudibili = map[string]string{
	"Chrome": "chrome.exe", "Edge": "msedge.exe", "Brave": "brave.exe", "Vivaldi": "vivaldi.exe",
	"Opera": "opera.exe", "Firefox": "firefox.exe",
}

// appChiudibili: gli stessi nomi di $AppCaches e $gcApps in steps.go (il test controlla che coincidano).
var appChiudibili = map[string][]string{
	"Discord": {"Discord.exe"}, "Discord PTB": {"DiscordPTB.exe"}, "Discord Canary": {"DiscordCanary.exe"},
	"Teams": {"Teams.exe", "ms-teams.exe", "msteams.exe"}, "Slack": {"slack.exe"}, "Spotify": {"Spotify.exe"},
	"Steam": {"steam.exe", "steamwebhelper.exe"}, "Epic Games": {"EpicGamesLauncher.exe"},
	"Battle.net": {"Battle.net.exe"}, "EA app": {"EADesktop.exe"},
	"Ubisoft Connect": {"UbisoftConnect.exe", "upc.exe"}, "GOG Galaxy": {"GalaxyClient.exe"},
}

// chiudiAppSpegni: senza finestre non hanno niente da salvare, quindi si possono spegnere del tutto. I launcher no:
// possono avere un gioco che si scarica.
var chiudiAppSpegni = []string{"Discord", "Discord PTB", "Discord Canary", "Teams", "Slack", "Spotify"}

const (
	chiudiFinestreMax = 15 * time.Second // per tutti insieme: poi chi ha ancora una finestra resta aperto
	chiudiPoi         = 4 * time.Second  // finestre chiuse: il tempo di finire di scrivere i suoi file
)

var (
	pGetWindowBr      = user32.NewProc("GetWindow")
	pSendMsgTimeoutBr = user32.NewProc("SendMessageTimeoutW")
	pIsWinEnabledBr   = user32.NewProc("IsWindowEnabled")
)

// exeChiudibili: i programmi di quel nome; niente per un nome che non è nelle due liste.
func exeChiudibili(nome string) []string {
	if e := browserChiudibili[nome]; e != "" {
		return []string{e}
	}
	return appChiudibili[nome]
}

func pidChiudibili(nome string) []uint32 {
	var out []uint32
	for _, e := range exeChiudibili(nome) {
		out = append(out, pidsByExe(e)...)
	}
	return out
}

// finestreChiudibili: le finestre visibili del programma senza quelle "figlie" (per esempio "Salva con nome"),
// che si chiuderebbero come un Annulla.
func finestreChiudibili(nome string) []uintptr {
	pids := pidChiudibili(nome)
	if len(pids) == 0 {
		return nil
	}
	var out []uintptr
	for _, h := range windowsOfPids(pids) {
		if padrona, _, _ := pGetWindowBr.Call(h, 4 /*GW_OWNER*/); padrona == 0 {
			out = append(out, h)
		}
	}
	return out
}

// chiInChiamata: i programmi che usano adesso microfono o webcam (finto nel test).
var chiInChiamata = boostInChiamata

// aspettaChiusi aspetta al massimo max e risponde con i nomi per cui vivo è ancora vero.
func aspettaChiusi(nomi []string, max time.Duration, vivo func(string) bool) []string {
	for fine := time.Now().Add(max); ; time.Sleep(300 * time.Millisecond) {
		nomi = slices.DeleteFunc(slices.Clone(nomi), func(n string) bool { return !vivo(n) })
		if len(nomi) == 0 || time.Now().After(fine) {
			return nomi
		}
	}
}

// chiudiProgrammi chiede ai programmi di chiudersi e aspetta. Risponde con i nomi di quelli rimasti aperti.
// inGioco: con una partita aperta i launcher non si toccano (chiuderli può chiudere il gioco).
// inChiamata: un programma sta usando il microfono: Teams e Discord restano aperti, la chiamata non cade.
func chiudiProgrammi(nomi []string, inGioco, inChiamata bool) []string {
	aperti, chiesti := []string{}, []string{}
	usano := map[string]bool{}
	if inChiamata {
		usano = chiInChiamata()
	}
	var finestre []uintptr // prima l'elenco di tutte, poi le chiudo: una finestra che si chiude intanto non cambia l'elenco
	for _, n := range nomi {
		if len(exeChiudibili(n)) == 0 || slices.Contains(chiesti, n) || slices.Contains(aperti, n) {
			continue
		}
		if inChiamata && (n == "Teams" || strings.HasPrefix(n, "Discord")) {
			aperti = append(aperti, n)
			continue
		}
		// 3.3.5: una riunione nel browser (Meet, Teams dal sito) usa il microfono o la webcam dal browser: resta aperto
		// (e lo stesso per Slack e per ogni programma che sta usando il microfono)
		if inChiamata && slices.ContainsFunc(exeChiudibili(n), func(e string) bool { return usano[strings.ToLower(e)] }) {
			aperti = append(aperti, n)
			continue
		}
		if inGioco && browserChiudibili[n] == "" && !slices.Contains(chiudiAppSpegni, n) {
			aperti = append(aperti, n)
			continue
		}
		chiesti = append(chiesti, n)
		if n == "Steam" && len(pidChiudibili(n)) > 0 {
			openURL("steam://exit") // il comando di Steam per uscire: con la X resta vicino all'orologio
		}
		finestre = append(finestre, finestreChiudibili(n)...)
	}
	for _, h := range finestre {
		// disabilitata: davanti ha una sua finestra che aspetta una risposta ("Salva con nome"). A mano la X non si
		// potrebbe premere: non la premo neanch'io, il programma resta aperto e lo dico
		if v, _, _ := pIsWinEnabledBr.Call(h); v != 0 {
			pPostMessage.Call(h, 0x0010, 0, 0) // WM_CLOSE
		}
	}
	conFinestra := func(n string) bool { return len(finestreChiudibili(n)) > 0 }
	acceso := func(n string) bool { return len(pidChiudibili(n)) > 0 }
	conFin := aspettaChiusi(chiesti, chiudiFinestreMax, conFinestra)
	aperti = append(aperti, conFin...)
	chiesti = slices.DeleteFunc(chiesti, func(n string) bool { return slices.Contains(conFin, n) })
	// Spariti dallo schermo, ma il programma può metterci ancora un attimo (o restare in sottofondo).
	vivi := aspettaChiusi(chiesti, chiudiPoi, acceso)
	// un browser in sottofondo la pulizia lo pulisce lo stesso; un'app accesa invece la salta
	vivi = slices.DeleteFunc(vivi, func(n string) bool { return browserChiudibili[n] != "" })
	if len(vivi) == 0 {
		return aperti
	}
	for _, n := range vivi {
		fineSessioneApp(pidChiudibili(n))
	}
	vivi = aspettaChiusi(vivi, chiudiPoi, acceso)
	for _, n := range vivi {
		if slices.Contains(chiudiAppSpegni, n) && !conFinestra(n) {
			for _, p := range pidChiudibili(n) {
				spegniProcesso(p)
			}
		}
	}
	return append(aperti, aspettaChiusi(vivi, 3*time.Second, acceso)...)
}

// fineSessioneApp: "chiuditi, serve ai tuoi file", come fanno gli installatori di Windows (WM_QUERYENDSESSION e
// WM_ENDSESSION con ENDSESSION_CLOSEAPP) a tutte le finestre dei processi, anche nascoste. Se una dice di no, basta.
func fineSessioneApp(pids []uint32) {
	const closeApp, abortIfHung = 0x1, 0x2
	fin := finestreAncheNascoste(pids)
	manda := func(h uintptr, msg, w uintptr) (uintptr, bool) {
		var ris uintptr
		r, _, _ := pSendMsgTimeoutBr.Call(h, msg, w, closeApp, abortIfHung, 1000, uintptr(unsafe.Pointer(&ris)))
		return ris, r != 0
	}
	var si []uintptr
	for _, h := range fin {
		ris, ok := manda(h, 0x0011, 0)
		if ok && ris == 0 {
			for _, g := range si {
				manda(g, 0x0016, 0) // annullato: restano come prima
			}
			return
		}
		if ok {
			si = append(si, h)
		}
	}
	for _, h := range si {
		manda(h, 0x0016, 1)
	}
}

// finestreAncheNascoste: tutte le finestre principali di quei processi (FindWindowEx, senza callback).
func finestreAncheNascoste(pids []uint32) []uintptr {
	var out []uintptr
	var h uintptr
	for i := 0; i < 20000; i++ {
		if h, _, _ = pFindWindowExBr.Call(0, h, 0, 0); h == 0 {
			break
		}
		var pid uint32
		_, _ = windows.GetWindowThreadProcessId(windows.HWND(h), &pid)
		if slices.Contains(pids, pid) {
			out = append(out, h)
		}
	}
	return out
}

var pFindWindowExBr = user32.NewProc("FindWindowExW")

func spegniProcesso(pid uint32) {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return
	}
	defer windows.CloseHandle(h)
	_ = windows.TerminateProcess(h, 0)
}
