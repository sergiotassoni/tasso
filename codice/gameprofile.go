package main

// Profilo gioco: scegli una volta le impostazioni che ti servono per giocare e le accendi o spegni
// con un solo interruttore. Finché è acceso resta acceso anche dopo aver spento o riavviato il PC:
// a ogni accensione Tasso controlla che sia tutto come l'hai scelto e rimette quello che Windows
// (o un programma del produttore del PC) ha cambiato. Si spegne solo quando lo spegni tu.

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"

	"tasso/ottimizza"
)

const taskProfiloVecchia = "Profilo gioco" // nome della 3.2 e prima; adesso taskProfilo() con il SID

type gameProfile struct {
	On       bool     `json:"on"`
	Mode     string   `json:"mode"` // "gaming" o "fps"
	Cmds     []string `json:"cmds"`
	Overlay  bool     `json:"overlay"`
	AutoGame bool     `json:"autoGame"`
	Standby  bool     `json:"standby"`
	// Cosa c'era prima di accenderlo, per rimetterlo quando lo spegni.
	Added       []string `json:"added,omitempty"`
	PrevMode    string   `json:"prevMode,omitempty"`
	PrevOverlay bool     `json:"prevOverlay,omitempty"`
	PrevAuto    bool     `json:"prevAuto,omitempty"`
	Since       string   `json:"since,omitempty"`
	LastCheck   string   `json:"lastCheck,omitempty"`
	LastFix     []string `json:"lastFix,omitempty"`
}

func defaultProfile() *gameProfile {
	return &gameProfile{Mode: "gaming", Cmds: []string{"gamedvr"}, AutoGame: true}
}

// profileCopy: una copia del profilo salvato (o quello di partenza).
func profileCopy() *gameProfile {
	setMu.Lock()
	defer setMu.Unlock()
	if settings.GameProfile == nil {
		return defaultProfile()
	}
	p := *settings.GameProfile
	p.Cmds = append([]string(nil), p.Cmds...)
	p.Added = append([]string(nil), p.Added...)
	p.LastFix = append([]string(nil), p.LastFix...)
	return &p
}

// saveProfile: false = settings.json non salvato (correzioni-3, BUG-C3-02: chi lo chiama lo dice).
func saveProfile(p *gameProfile) bool {
	return updateSettings(func(s *Settings) { c := *p; s.GameProfile = &c })
}

func cleanCmds(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, id := range in {
		if _, ok := gamingTitles[id]; ok && !seen[id] && !comandiRitirati[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func hasStr(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func profileInfo() map[string]interface{} {
	p := profileCopy()
	setMu.Lock()
	auto, paused := settings.Autostart, settings.Paused
	setMu.Unlock()
	return map[string]interface{}{"profile": p, "autostart": auto, "paused": paused}
}

// profileTask: se Tasso non parte già con Windows, un'attività leggera all'accesso rimette il profilo
// e si chiude subito, senza aprire la finestra.
func profileTask(on bool) {
	setMu.Lock()
	auto, paused := settings.Autostart, settings.Paused
	setMu.Unlock()
	if on && !auto && !paused {
		// Modalità gioco automatica e pannellino funzionano solo con Tasso aperto: in quel caso
		// all'accesso parte Tasso ridotto a icona; altrimenti basta la copia veloce che si chiude subito.
		arg := "--profile"
		if p := profileCopy(); p.AutoGame || p.Overlay {
			arg = "--min"
		}
		if !createLogonTask(nomeAttivita(taskProfiloVecchia), arg) && taskExe() == "" {
			// Non lascio un'attività vecchia che punta a un Tasso in una cartella non sicura
			// (se invece è solo un errore passeggero, quella che c'è resta).
			_, _ = runHidden("schtasks.exe", "/Delete", "/TN", taskProfilo(), "/F")
		}
		return
	}
	_, _ = runHidden("schtasks.exe", "/Delete", "/TN", taskProfilo(), "/F")
}

func highPlanActive() bool {
	// Codice del piano (uguale in ogni lingua), modalità "Prestazioni ottimali" (Ryzen X3D, PC con il
	// solo Bilanciato) e nome in UTF-16 da Windows. Prima contava solo il testo di powercfg in italiano
	// e inglese: sui Ryzen X3D e su Windows tedesco/francese a ogni accensione usciva un falso "non
	// era più al massimo: rimesso".
	en := enVera{}
	guid, err := en.PianoAttivo()
	nome := energiaPianoAPI()
	if err != nil {
		out, _ := runHidden("powercfg.exe", "/getactivescheme")
		guid = out
		if nome == "" {
			nome = out
		}
	}
	ov, _ := en.Overlay()
	return ottimizza.PianoAlMassimo(guid, nome, ov) ||
		!planExists(ottimizza.PianoPrestazioni) // PC con solo "Bilanciato": Tasso usa la modalità "Prestazioni ottimali"
}

// planExists: il piano energetico c'è su questo PC? (molti portatili nuovi hanno solo Bilanciato)
func planExists(guid string) bool {
	out, _ := runHidden("powercfg.exe", "/list")
	l := strings.ToLower(out)
	if strings.Contains(l, guid) {
		return true
	}
	// Tasso può averne creato una copia con un altro codice ma con lo stesso nome (in ogni lingua).
	return ottimizza.PianoAlMassimo("", l, "")
}

func profileOn(p *gameProfile) []string {
	var msgs []string
	setMu.Lock()
	cur, ov, ag := settings.Mode, settings.OverlayOn, settings.AutoGame
	primaGioco, saved := settings.ModeBeforeGame, settings.GameTarget
	setMu.Unlock()
	if !p.On {
		p.PrevMode = modoSenzaPartita(cur, primaGioco, saved)
		if _, ok := modeScripts[p.PrevMode]; !ok {
			p.PrevMode = "normale"
		}
		p.PrevOverlay, p.PrevAuto = ov, ag
		p.Added = nil
	}
	st := gamingState()
	for _, id := range p.Cmds {
		if on, _ := st[id].(bool); on {
			continue
		}
		if r := gamingSet(id, true); strings.HasPrefix(r, "ok:") {
			if !hasStr(p.Added, id) {
				p.Added = append(p.Added, id)
			}
		} else {
			msgs = append(msgs, gamingTitles[id]+": "+r)
		}
	}
	// 3.3.5: acceso durante una partita: da adesso la modalità è del profilo, a fine partita non torna quella di prima.
	// Riletta qui: il gioco può essere stato notato mentre si accendevano i comandi
	updateSettings(func(s *Settings) {
		if s.ModeBeforeGame != "" {
			primaGioco, saved = s.ModeBeforeGame, s.GameTarget
		}
		s.ModeBeforeGame, s.GameTarget = "", ""
	})
	// 3.3.3: se la modalità non parte lo dico (prima il profilo diceva "acceso" e basta).
	if !setMode(p.Mode) {
		updateSettings(func(s *Settings) { // resta quella della partita: a fine partita si rimette
			if s.ModeBeforeGame == "" {
				s.ModeBeforeGame, s.GameTarget = primaGioco, saved
			}
		})
		msgs = append(msgs, "La modalità Gaming non è partita: riprova.")
	} else {
		updateSettings(func(s *Settings) { profiloDopoModo(s, p.Mode) })
	}
	if p.AutoGame && !ag {
		setAutoGame(true)
	}
	if p.Overlay && !ov {
		setOverlay(true, overlayPos())
	}
	if primaGioco != "" {
		segnaRimettiAlProssimoAccesso() // niente più da rimettere: via la voce RunOnce
	}
	p.On = true
	p.Since = time.Now().Format("02/01/2006 15:04")
	if !saveProfile(p) {
		// acceso adesso, ma senza settings.json salvato dopo il riavvio non si rimette: non lo prometto
		profileTask(true)
		return append([]string{"Profilo gioco acceso", msgSalvaImpossibile}, msgs...)
	}
	profileTask(true)
	return append([]string{"Profilo gioco acceso. Resta acceso anche quando spegni o riavvii il PC, finché non lo spegni tu."}, msgs...)
}

// profiloDopoModo (3.3.5): messa la modalità del profilo, se intanto è partita una partita a fine partita torna questa.
func profiloDopoModo(s *Settings, modo string) {
	if s.ModeBeforeGame == "" {
		return
	}
	s.ModeBeforeGame = modo
	if s.GameTarget == modo {
		s.ModeBeforeGame, s.GameTarget = "", ""
	}
}

// modoSenzaPartita (3.3.5): la modalità che ci sarebbe senza la partita in corso: quella di prima se cur è ancora
// quella messa per il gioco (come endGameMode), altrimenti cur, scelta da te.
func modoSenzaPartita(cur, primaGioco, saved string) string {
	t, _ := gameTarget.Load().(string)
	if t == "" {
		t = saved
	}
	if primaGioco != "" && modoDaRimettereDopoGioco(cur, t) && !(modoMano.Load() && cur != t) {
		return primaGioco
	}
	return cur
}

func profileOff(p *gameProfile) []string {
	msgs, _ := profileOffEsito(p)
	return msgs
}

// profileOffEsito: come profileOff, e dice se è tornato tutto com'era (correzioni-5, gaming-B: la frase
// "ho rimesso le cose com'erano" solo se è vero; se no il motivo, con frasi che ci sono già).
func profileOffEsito(p *gameProfile) ([]string, bool) {
	var falliti []string
	aggiungi := func(m string) {
		for _, x := range falliti {
			if x == m {
				return
			}
		}
		falliti = append(falliti, m)
	}
	for _, id := range p.Added {
		if r := gamingSet(id, false); !strings.HasPrefix(r, "ok:") {
			aggiungi(r)
		}
	}
	setMu.Lock()
	cur := settings.Mode
	setMu.Unlock()
	delBoost := false
	if cur == p.Mode {
		back := p.PrevMode
		if _, ok := modeScripts[back]; !ok {
			back = "normale"
		}
		// 3.3.5: col Boost acceso la modalità per giocare resta: quella di prima la rimette lui spegnendosi
		if back != p.Mode && boostTieneModo(back, cur) {
			delBoost = true
			if cur == "fps" { // il Boost riconosce così l'FPS come modalità da togliere (come a fine partita)
				updateSettings(func(s *Settings) { s.GameTarget = "fps" })
			}
		} else if back != p.Mode && !setModeBoost(back) {
			aggiungi("Non sono riuscito a rimettere la modalità di prima: sceglila tu in Avvio del PC.")
		}
	}
	if p.Overlay && !p.PrevOverlay {
		setOverlay(false, overlayPos())
	}
	if p.AutoGame && !p.PrevAuto {
		if autoGameNeeded() {
			// La usano ancora la potenza per gioco, Regola con Tasso o il Boost automatico: resta accesa, ma solo per loro.
			updateSettings(func(st *Settings) { st.AutoGameTune = true })
		} else {
			setAutoGame(false)
		}
	}
	p.On, p.Added, p.Since, p.LastFix = false, nil, "", nil
	ok := saveProfile(p)
	profileTask(false)
	msgs := []string{"Profilo gioco spento: ho rimesso le cose com'erano prima di accenderlo."}
	if delBoost {
		msgs = []string{"Profilo gioco spento. La modalità per giocare resta finché è acceso il Boost."}
	}
	if len(falliti) > 0 {
		msgs = falliti
	}
	if !ok {
		msgs = append(msgs, msgSalvaImpossibile)
	}
	return msgs, len(falliti) == 0
}

var profileMu sync.Mutex

// profileSet accende o spegne il profilo, con le scelte che arrivano dall'interfaccia.
func profileSet(on bool, mode string, cmds []string, overlay, autoGame, standby bool) {
	profileMu.Lock()
	defer profileMu.Unlock()
	p := profileCopy()
	if mode != "fps" {
		mode = "gaming"
	}
	newCmds := cleanCmds(cmds)
	var msgs []string
	if on && p.On {
		// Profilo già acceso e scelte cambiate: tolgo solo i comandi che non vuoi più.
		var keep []string
		for _, id := range p.Added {
			if hasStr(newCmds, id) {
				keep = append(keep, id)
			} else if r := gamingSet(id, false); !strings.HasPrefix(r, "ok:") {
				// 3.3.3: non si è spento: resta tra quelli messi da Tasso, così si toglie allo spegnimento.
				keep = append(keep, id)
				msgs = append(msgs, gamingTitles[id]+": "+r)
			}
		}
		p.Added = keep
		if p.Overlay && !overlay && !p.PrevOverlay {
			setOverlay(false, overlayPos())
		}
		if p.AutoGame && !autoGame && !p.PrevAuto {
			if autoGameNeeded() {
				// La usano ancora la potenza per gioco, Regola con Tasso o il Boost automatico: resta accesa, ma solo per loro.
				updateSettings(func(st *Settings) { st.AutoGameTune = true })
			} else {
				setAutoGame(false)
			}
		}
	}
	// 3.3.3: spegnendo, prima rimetto le cose con le scelte di quando l'ho acceso (modalità,
	// pannellino, modalità gioco automatica) e solo dopo scrivo le scelte nuove.
	spento := !on && p.On
	if spento {
		msgs = profileOff(p)
	}
	p.Mode, p.Cmds, p.Overlay, p.AutoGame, p.Standby = mode, newCmds, overlay, autoGame, standby
	if p.Overlay {
		p.AutoGame = true // il pannellino appare da solo solo con la modalità gioco automatica
	}
	if on {
		msgs = append(profileOn(p), msgs...)
	} else if spento {
		// 3.3.3: appena spento: salvo anche le scelte nuove
		if !saveProfile(p) && !hasStr(msgs, msgSalvaImpossibile) {
			msgs = append(msgs, msgSalvaImpossibile)
		}
	} else {
		setMu.Lock()
		prima := settings.GameProfile
		setMu.Unlock()
		if saveProfile(p) {
			msgs = []string{"Profilo salvato. Accendilo quando vuoi giocare."}
		} else {
			// come le altre scelte: in memoria torna il profilo di prima (la pagina lo ridisegna)
			rimettiInMemoria(func(s *Settings) { s.GameProfile = prima })
			msgs = []string{msgSalvaImpossibile}
		}
	}
	info := profileInfo()
	info["msgs"] = msgs
	info["settings"] = getSettings()
	emit("onProfile", info)
}

// profiloFraseModo (3.3.4): cosa dice profileCheck dopo aver rimesso la modalità del profilo. Del
// piano energetico parla solo se era davvero sceso; se era cambiata solo la modalità dice quello.
func profiloFraseModo(pianoGiu bool) string {
	if pianoGiu {
		return "Il piano energetico non era più al massimo (di solito lo cambia un aggiornamento di Windows o il programma del produttore del PC): rimesso."
	}
	return "La modalità del PC non era più quella del tuo profilo: rimessa."
}

// profileCheck: all'accensione del PC rimette quello che è cambiato. Restituisce cosa ha sistemato.
func profileCheck() []string {
	profileMu.Lock()
	defer profileMu.Unlock()
	p := profileCopy()
	setMu.Lock()
	on, paused, cur := p.On, settings.Paused, settings.Mode
	office := settings.Profile == "ufficio"
	setMu.Unlock()
	if !on || paused || office { // in Ufficio il profilo resta salvato ma non si rimette: si riprende in Gaming
		return nil
	}
	var fixed []string
	pianoGiu := !highPlanActive()
	serve := cur != p.Mode || pianoGiu
	// la rimetto sempre: è veloce e non cambia niente se era già giusta. 3.3.3: "rimesso" solo se ci è riuscita
	if setMode(p.Mode) && serve {
		fixed = append(fixed, profiloFraseModo(pianoGiu))
	}
	st := gamingState()
	for _, id := range p.Cmds {
		if v, _ := st[id].(bool); !v {
			if r := gamingSet(id, true); strings.HasPrefix(r, "ok:") {
				fixed = append(fixed, gamingTitles[id]+": era stata spenta, riaccesa.")
				if !hasStr(p.Added, id) {
					p.Added = append(p.Added, id)
				}
			}
		}
	}
	setMu.Lock()
	ov, ag := settings.OverlayOn, settings.AutoGame
	setMu.Unlock()
	if p.AutoGame && !ag {
		setAutoGame(true)
		fixed = append(fixed, "Modalità gioco automatica riaccesa.")
	}
	if p.Overlay && !ov {
		setOverlay(true, overlayPos())
		fixed = append(fixed, "Pannellino in gioco riacceso.")
	}
	p.LastCheck = time.Now().Format("02/01/2006 15:04")
	p.LastFix = fixed
	// Rileggo solo i campi miei: nel frattempo setMode e gamingSet hanno salvato altre cose.
	updateSettings(func(s *Settings) {
		if s.GameProfile != nil && s.GameProfile.On {
			s.GameProfile.Added, s.GameProfile.LastCheck, s.GameProfile.LastFix = p.Added, p.LastCheck, p.LastFix
		}
	})
	return fixed
}

// profileOffNowStato: spegne il profilo (da "Torna indietro"), solo se è acceso. Dice anche se è tornato
// tutto com'era (correzioni-5: se no la finestra lo mostra con il colore degli avvisi).
func profileOffNowStato() (string, bool) {
	profileMu.Lock()
	defer profileMu.Unlock()
	p := profileCopy()
	if !p.On {
		return "Il profilo gioco era già spento.", true
	}
	return profileOffNowEsito(p)
}

// profileOffNowEsito: il messaggio (il primo: si traduce intero) e se è tornato tutto com'era.
func profileOffNowEsito(p *gameProfile) (string, bool) {
	msgs, tutto := profileOffEsito(p)
	if tutto {
		return strings.Join(msgs, " "), true
	}
	return msgs[0], false
}

// profiloTiene (3.3.5): il Profilo gioco è acceso e vale adesso (Gaming, non in pausa) e id è fra le sue
// scelte. Spegnendo il Boost quella regolazione resta accesa e passa al profilo, che la rimette quando si spegne.
func profiloTiene(id string) bool {
	tiene := false
	updateSettings(func(s *Settings) {
		p := s.GameProfile
		if p == nil || !p.On || s.Paused || s.Profile == "ufficio" || !hasStr(p.Cmds, id) {
			return
		}
		tiene = true
		if !hasStr(p.Added, id) {
			p.Added = append(p.Added, id)
		}
	})
	return tiene
}

// profiloTieneModo (3.3.5): la modalità da rimettere spegnendo il Boost: quella del Profilo gioco se è acceso
// (se no il controllo del profilo la rimetterebbe poco dopo), altrimenti prev. Se il profilo è stato acceso
// col Boost già acceso, quella "di prima" è prev, non la Gaming del Boost.
func profiloTieneModo(prev string) string {
	updateSettings(func(s *Settings) {
		p := s.GameProfile
		if p == nil || !p.On || s.Paused || s.Profile == "ufficio" || prev == p.Mode {
			return
		}
		if p.PrevMode == "gaming" || p.PrevMode == "fps" || p.PrevMode == p.Mode {
			p.PrevMode = prev
		}
		prev = p.Mode
	})
	return prev
}

// profileForget: quando rimetti tutto com'era, il profilo si spegne (senza rimettere niente: ci pensa il ripristino).
func profileForget() {
	setMu.Lock()
	on := settings.GameProfile != nil && settings.GameProfile.On
	setMu.Unlock()
	if !on {
		return
	}
	updateSettings(func(s *Settings) {
		s.GameProfile.On, s.GameProfile.Added, s.GameProfile.Since, s.GameProfile.LastFix = false, nil, "", nil
	})
	profileTask(false)
}

// profileDropCmd: se rimetti com'era un comando gaming da "Torna indietro", il profilo non lo riaccende più.
func profileDropCmd(id string) {
	updateSettings(func(s *Settings) {
		if s.GameProfile == nil {
			return
		}
		var c, a []string
		for _, x := range s.GameProfile.Cmds {
			if x != id {
				c = append(c, x)
			}
		}
		for _, x := range s.GameProfile.Added {
			if x != id {
				a = append(a, x)
			}
		}
		s.GameProfile.Cmds, s.GameProfile.Added = c, a
	})
}

func overlayPos() string {
	setMu.Lock()
	defer setMu.Unlock()
	return settings.OverlayPos
}

func profileIsOn() bool {
	setMu.Lock()
	defer setMu.Unlock()
	return settings.GameProfile != nil && settings.GameProfile.On
}

type profileReq struct {
	On       bool     `json:"on"`
	Mode     string   `json:"mode"`
	Cmds     []string `json:"cmds"`
	Overlay  bool     `json:"overlay"`
	AutoGame bool     `json:"autoGame"`
	Standby  bool     `json:"standby"`
}

// runProfileOnly: avviato dall'attività "Profilo gioco" all'accesso a Windows.
func runProfileOnly() {
	mname, _ := windows.UTF16PtrFromString("Local\\TassoSingleInstance")
	h, err := windows.CreateMutex(nil, true, mname)
	if err == windows.ERROR_ALREADY_EXISTS {
		if h != 0 {
			windows.CloseHandle(h)
		}
		return // Tasso è già aperto: il controllo lo fa lui
	}
	if h != 0 {
		defer windows.CloseHandle(h) // finché lavoro, un Tasso aperto a mano aspetta che finisca
	}
	exePath, _ = os.Executable()
	appDir = filepath.Join(os.Getenv("LOCALAPPDATA"), "Tasso")
	_ = creaCartellaApp(filepath.Join(appDir, "logs"))
	loadSettings()
	modoInterrotto()
	time.Sleep(20 * time.Second) // lascio finire l'avvio di Windows e dei programmi del produttore
	profileCheck()
}

// ---------------- Potenza per ogni gioco ----------------
// Scegli un gioco e quanta potenza vuoi: quando lo apri Tasso la mette da sola e quando lo chiudi
// rimette com'era. Livelli: "gaming" (Potenza alta), "max" (Massima potenza: la modalità competitiva).
// S03 (3.3.3): la memoria in standby NON si svuota da sola all'avvio del gioco (vedi boost.go): c'è solo
// il pulsante "Svuota ora" della pagina Ottimizza. Si basa sulla Modalità gioco automatica.

type gamePower struct {
	Name string   `json:"name"`
	Mode string   `json:"mode"`
	Exes []string `json:"exes"`
}

func gamePowerList() map[string]interface{} {
	setMu.Lock()
	defer setMu.Unlock()
	out := map[string]gamePower{}
	for id, g := range settings.GamePower {
		out[id] = g
	}
	return map[string]interface{}{"items": out, "autoGame": settings.AutoGame}
}

// setGamePower: mode "" toglie la regola per quel gioco.
func setGamePower(id, mode string) map[string]interface{} {
	libMu.Lock()
	g, ok := library[id]
	libMu.Unlock()
	res := map[string]interface{}{"ok": false}
	if mode != "" && mode != "gaming" && mode != "max" {
		mode = "gaming"
	}
	setMu.Lock()
	old, had := settings.GamePower[id]
	setMu.Unlock()
	var exes []string
	name := old.Name
	if ok {
		name = g.Name
		for _, e := range gameExesFor(g) {
			exes = append(exes, strings.ToLower(strings.TrimSuffix(filepath.Base(e), filepath.Ext(e))))
		}
	} else if had {
		exes = old.Exes
	}
	if mode != "" && len(exes) == 0 {
		res["error"] = "Non trovo il programma di questo gioco nella sua cartella: aggiorna la libreria, oppure apri il gioco una volta e riprova."
		res["list"] = gamePowerList()
		return res
	}
	var pGP map[string]gamePower
	var pAG, pT bool
	if !updateSettings(func(s *Settings) {
		pAG, pT, pGP = s.AutoGame, s.AutoGameTune, nil
		if s.GamePower != nil {
			pGP = make(map[string]gamePower, len(s.GamePower))
			for k, v := range s.GamePower {
				pGP[k] = v
			}
		}
		if s.GamePower == nil {
			s.GamePower = map[string]gamePower{}
		}
		if mode == "" {
			delete(s.GamePower, id)
			autoGameTuneCleanup(s)
			return
		}
		s.GamePower[id] = gamePower{Name: name, Mode: mode, Exes: exes}
		if !s.AutoGame {
			s.AutoGame, s.AutoGameTune = true, true
		}
	}) {
		// BUG-C2-02: non salvata: la potenza del gioco resta quella di prima, anche in memoria
		rimettiInMemoria(func(s *Settings) { s.GamePower, s.AutoGame, s.AutoGameTune = pGP, pAG, pT })
		res["error"] = trGo(msgSalvaImpossibile)
		res["list"] = gamePowerList()
		return res
	}
	res["ok"] = true
	res["removed"] = mode == ""
	res["list"] = gamePowerList()
	res["settings"] = getSettings()
	return res
}

// gamePowerFor: la potenza scelta per questo gioco (nome del programma senza .exe), se c'è.
// Va chiamata con setMu preso.
func gamePowerFor(exe string) string {
	for _, g := range settings.GamePower {
		for _, x := range g.Exes {
			if x == exe {
				return g.Mode
			}
		}
	}
	return ""
}

// autoGameNeeded: qualcosa d'altro (potenza per gioco, Regola con Tasso, Boost automatico) usa la
// modalità gioco automatica.
func autoGameNeeded() bool {
	setMu.Lock()
	defer setMu.Unlock()
	if len(settings.GamePower) > 0 || bAutoFlag.Load() || settings.OverlayOn {
		return true
	}
	for _, t := range settings.GameTunes {
		if t != nil && t.Opts.Mode != "" {
			return true
		}
	}
	return false
}

// autoGameKept: la Modalità gioco automatica serve ancora (potenza per un gioco, Boost automatico o
// profilo gioco che la usa). Va chiamata con le impostazioni già bloccate (dentro updateSettings).
func autoGameKept(s *Settings) bool {
	return len(s.GamePower) > 0 || bAutoFlag.Load() || s.OverlayOn || (s.GameProfile != nil && s.GameProfile.On && s.GameProfile.AutoGame)
}

// autoGameForAll: la modalità gioco automatica vale per tutti i giochi (accesa da te, dal Boost
// automatico o dal profilo gioco), e non solo per i giochi con una loro potenza o regolazione.
// In quel caso un gioco senza una sua scelta va in Gaming; altrimenti resta com'è.
// Va chiamata con setMu preso.
func autoGameForAll(s *Settings) bool {
	if !s.AutoGame {
		return false
	}
	return !s.AutoGameTune || bAutoFlag.Load() || (s.GameProfile != nil && s.GameProfile.On && s.GameProfile.AutoGame)
}
