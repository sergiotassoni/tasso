package main

// Autoclick: clicca da solo ogni tot tempo, quante volte vuoi, dove sta il mouse o in un punto
// fisso. Clicca esattamente dove gli dici: niente movimenti casuali del mouse per "sembrare umano"
// (3.1, collaudo finale: un autoclick onesto non si nasconde).
// Si avvia e si ferma con un tasto a scelta (di base F6) anche da dentro il gioco.

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"tasso/traduce"
)

var (
	pSendInput    = user32.NewProc("SendInput")
	pSetCursorPos = user32.NewProc("SetCursorPos")
	pGetCursorPos = user32.NewProc("GetCursorPos")
	pGetFgWindow  = user32.NewProc("GetForegroundWindow")
	pGetAsyncKey  = user32.NewProc("GetAsyncKeyState")
)

type acConfig struct {
	IntervalMs int64  `json:"intervalMs"` // ogni quanto
	Count      int    `json:"count"`      // 0 = all'infinito
	Button     string `json:"button"`     // "sx", "dx", "centro"
	Double     bool   `json:"double"`
	Fixed      bool   `json:"fixed"` // punto fisso invece della posizione del mouse
	X          int32  `json:"x"`
	Y          int32  `json:"y"`
	DelaySec   int    `json:"delaySec"` // attesa prima di partire (per andare nel gioco)
}

type mouseInput struct {
	typ       uint32
	_         uint32
	dx, dy    int32
	mouseData uint32
	flags     uint32
	time      uint32
	_         uint32
	extra     uintptr
}

type point struct{ X, Y int32 }

var (
	acMu      sync.Mutex
	acCfg     = acConfig{IntervalMs: 1000, Button: "sx", DelaySec: 3}
	acRunning bool
	acStop    chan struct{}
	acDone    int
)

func autoClickSet(c acConfig) string {
	if c.IntervalMs < 10 {
		c.IntervalMs = 10 // massimo 100 click al secondo
	}
	if c.IntervalMs > 3600_000 {
		c.IntervalMs = 3600_000
	}
	if c.Count < 0 {
		c.Count = 0
	}
	if c.DelaySec < 0 || c.DelaySec > 30 {
		c.DelaySec = 3
	}
	switch c.Button {
	case "sx", "dx", "centro":
	default:
		c.Button = "sx"
	}
	acMu.Lock()
	acCfg = c
	acMu.Unlock()
	return "ok"
}

// autoClickPick: dopo 3 secondi legge dove si trova il mouse (il tempo di portarlo sul punto giusto).
func autoClickPick() {
	for i := 3; i > 0; i-- {
		emit("onAutoClickPick", map[string]interface{}{"wait": i})
		time.Sleep(time.Second)
	}
	var p point
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	acMu.Lock()
	acCfg.X, acCfg.Y, acCfg.Fixed = p.X, p.Y, true
	acMu.Unlock()
	emit("onAutoClickPick", map[string]interface{}{"x": p.X, "y": p.Y})
}

// Giochi con anti-cheat: un autoclick lì può far bannare l'account, quindi non parte.
// L'elenco fisso vale per i processi sempre aperti degli anti-cheat; per il gioco in primo piano uso anche
// il riconoscimento di Tasso Traduce (traduce.ConAntiCheat), lo stesso di "Regola con Tasso".
var antiCheatExes = []string{"VALORANT-Win64-Shipping.exe", "vgc.exe", "vgtray.exe", "EasyAntiCheat.exe", "EasyAntiCheat_EOS.exe",
	"BEService.exe", "BEService_x64.exe", "FortniteClient-Win64-Shipping.exe", "r5apex.exe", "r5apex_dx12.exe", "League of Legends.exe",
	"EAAntiCheat.GameService.exe", "EAAntiCheat.GameServiceLauncher.exe", "cod.exe", "cs2.exe", "faceit.exe", "FACEITService.exe",
	"FaceitClient.exe", "esea.exe", "eseaclient.exe", "Overwatch.exe", "ACE-Tray.exe", "ACE-Guard Client.exe", "SGuard64.exe", "SGuardSvc64.exe",
	"GameMon.des", "GameMon64.des", "xigncode.exe", "xxd-0.xem", "mhyprot2.sys", "GenshinImpact.exe", "StarRail.exe", "ZenlessZoneZero.exe",
	"PUBG.exe", "TslGame.exe", "RainbowSix.exe", "RainbowSix_BE.exe", "Marvel-Win64-Shipping.exe", "DeltaForceClient-Win64-Shipping.exe"}

const antiCheatMsg = "È aperto un gioco con anti-cheat (per esempio Valorant, League of Legends, Fortnite, Apex, Call of Duty o i giochi con BattlEye): lì l'autoclick può farti bannare l'account, quindi non lo uso."

// 3.3.3 (G1-N1): stessa regola della clip (antiCheatPartita): conta il gioco DAVANTI con anti-cheat o
// un servizio che gira solo in partita (Easy Anti-Cheat, BattlEye, EA, Valorant aperto). Prima bastava
// Vanguard vicino all'orologio o il client FACEIT, accesi tutto il giorno: l'autoclick non partiva
// mai, neanche in Minecraft, con una frase non vera. Dentro Valorant o League resta bloccato.
func antiCheatRunning() bool { return antiCheatPartita() }

// primoPianoConAntiCheat: il programma davanti è un gioco che Tasso Traduce riconosce con anti-cheat.
func primoPianoConAntiCheat() bool {
	exe := processPath(foregroundPid())
	if exe == "" {
		return false
	}
	return traduce.ConAntiCheat(traduce.GiocoRiconosciuto{Nome: strings.TrimSuffix(filepath.Base(exe), filepath.Ext(exe)), Cartella: filepath.Dir(exe)})
}

// 3.3.3: l'attesa è finita ma davanti c'è ancora Tasso: non clicco dentro Tasso.
const acTornaNelGiocoMsg = "Torna nel gioco prima che finisca l'attesa, o usa il tasto dell'autoclick dentro il gioco."

// 3.3.3: punto fisso scelto ma mai preso (0,0 = l'angolo dello schermo): non parto.
const acPuntoMsg = "Prima premi \"Scegli il punto\"."

const cambioFinestraMsg = "Autoclick fermato: è cambiata la finestra davanti (non clicco dentro altri programmi)."

// acFinestraCambiata: l'autoclick clicca solo nella finestra che era davanti quando è partito.
func acFinestraCambiata(partenza, adesso uintptr) bool { return partenza != 0 && adesso != partenza }

func autoClickStart(fromHotkey bool) string {
	if antiCheatRunning() {
		if fromHotkey {
			emit("onAutoClick", map[string]interface{}{"running": false, "msg": antiCheatMsg})
		}
		return antiCheatMsg
	}
	setMu.Lock()
	paused, office := settings.Paused, settings.Profile == "ufficio"
	setMu.Unlock()
	// 3.3.3: con il tasto rapido la pagina non riceve la risposta: il motivo lo mando anche come messaggio.
	dici := func(m string) string {
		if fromHotkey {
			emit("onAutoClick", map[string]interface{}{"running": false, "msg": m})
		}
		return m
	}
	if paused {
		return dici("Tasso è spento: riaccendilo per usare l'autoclick.")
	}
	if office {
		return dici("L'autoclick c'è solo in modalità Gaming.")
	}
	acMu.Lock()
	if acCfg.Fixed && acCfg.X == 0 && acCfg.Y == 0 {
		acMu.Unlock()
		return dici(acPuntoMsg)
	}
	if acRunning {
		acMu.Unlock()
		return "busy"
	}
	acRunning, acDone = true, 0
	stop := make(chan struct{})
	acStop = stop
	cfg := acCfg
	acMu.Unlock()
	acRiarmaTimer() // P39: usato adesso, i 10 minuti ripartono
	go func() {
		defer guard("autoclick.go:129")
		defer func() {
			acMu.Lock()
			acRunning = false
			n := acDone
			acMu.Unlock()
			acRiarmaTimer() // P39: finito adesso: il tasto resta 10 minuti, poi torna alle altre app
			emit("onAutoClick", map[string]interface{}{"running": false, "done": n})
		}()
		// Esc ferma sempre l'autoclick: lo controllo spesso, anche se i click sono lenti.
		// V1 (3.3.3): anche durante il conto alla rovescia ("Esc lo ferma sempre, in qualsiasi momento").
		escStop := make(chan struct{})
		runDone := make(chan struct{})
		defer close(runDone)
		go func() {
			defer guard("autoclick.go:153")
			pGetAsyncKey.Call(0x1B) // azzera lo stato "premuto da prima"
			t := time.NewTicker(25 * time.Millisecond)
			defer t.Stop()
			for {
				select {
				case <-stop:
					return
				case <-runDone:
					return
				case <-t.C:
					if r, _, _ := pGetAsyncKey.Call(0x1B); r&0x8001 != 0 {
						close(escStop)
						return
					}
				}
			}
		}()
		delay := cfg.DelaySec
		if fromHotkey {
			delay = 0 // con il tasto rapido sei già nel gioco
		}
		for i := delay; i > 0; i-- {
			emit("onAutoClick", map[string]interface{}{"running": true, "wait": i})
			select {
			case <-stop:
				return
			case <-escStop:
				return
			case <-time.After(time.Second):
			}
		}
		emit("onAutoClick", map[string]interface{}{"running": true, "done": 0})
		fgStart, _, _ := pGetFgWindow.Call() // la finestra del gioco: se cambia (Alt+Tab, una finestra di Windows) mi fermo
		if !fromHotkey && fgStart != 0 && foregroundPid() == uint32(os.Getpid()) {
			// 3.3.3: partito dal pulsante e ancora su Tasso: prima cliccava dentro Tasso (anche "subito").
			emit("onAutoClick", map[string]interface{}{"running": false, "msg": acTornaNelGiocoMsg})
			return
		}
		t := time.NewTicker(time.Duration(cfg.IntervalMs) * time.Millisecond)
		defer t.Stop()
		lastEmit := time.Now()
		lastAC := time.Time{} // il primo controllo subito, appena finito il conto alla rovescia
		for {
			if time.Since(lastAC) > 500*time.Millisecond {
				lastAC = time.Now()
				if antiCheatRunning() {
					emit("onAutoClick", map[string]interface{}{"running": false, "msg": antiCheatMsg})
					return
				}
			}
			if fg, _, _ := pGetFgWindow.Call(); acFinestraCambiata(fgStart, fg) {
				emit("onAutoClick", map[string]interface{}{"running": false, "msg": cambioFinestraMsg})
				return
			}
			acClickOnce(cfg)
			acMu.Lock()
			acDone++
			n := acDone
			acMu.Unlock()
			if time.Since(lastEmit) > 500*time.Millisecond {
				emit("onAutoClick", map[string]interface{}{"running": true, "done": n})
				lastEmit = time.Now()
			}
			if cfg.Count > 0 && n >= cfg.Count {
				return
			}
			select {
			case <-stop:
				return
			case <-escStop:
				return
			case <-t.C:
			}
		}
	}()
	return "ok"
}

func autoClickStop() string {
	acMu.Lock()
	if acRunning && acStop != nil {
		close(acStop)
		acStop = nil
	}
	acMu.Unlock()
	return "ok"
}

func acClickOnce(cfg acConfig) {
	if cfg.Fixed {
		pSetCursorPos.Call(uintptr(cfg.X), uintptr(cfg.Y))
	}
	down, up := sinDes(false) // 3.3.5: anche col mouse impostato per mancini
	switch cfg.Button {
	case "dx":
		down, up = sinDes(true)
	case "centro":
		down, up = 0x0020, 0x0040
	}
	times := 1
	if cfg.Double {
		times = 2
	}
	for i := 0; i < times; i++ {
		in := [2]mouseInput{{typ: 0, flags: down}, {typ: 0, flags: up}}
		pSendInput.Call(2, uintptr(unsafe.Pointer(&in[0])), unsafe.Sizeof(in[0]))
		if times == 2 && i == 0 {
			time.Sleep(40 * time.Millisecond)
		}
	}
}
