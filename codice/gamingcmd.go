package main

// Comandi gaming: le regolazioni di Windows che contano per giocare, fatte da Tasso in modo
// sicuro e reversibile (spento = valore normale di Windows): memoria in standby, registrazione in
// background spenta, pianificazione GPU hardware, ottimizzazioni per i giochi in finestra, riavvio
// rapido del driver video, cache degli shader.
//
// "Priorità ai giochi" (mmcss: SystemResponsiveness, Tasks\Games) e "Rete a bassa latenza" (nagle:
// NetworkThrottlingIndex, TcpAckFrequency, TCPNoDelay) sono ritirati (decisione di Sergio): non sono
// documentati da Microsoft come regolazioni per i giochi. Tasso non li accende più, ma chi li ha
// accesi con una versione di prima li può sempre spegnere: il ripristino li rimette com'erano.

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"tasso/ottimizza"
	"tasso/promemoria"
)

const (
	sysProfKey  = `SOFTWARE\Microsoft\Windows NT\CurrentVersion\Multimedia\SystemProfile`
	gamesTask   = sysProfKey + `\Tasks\Games`
	gfxDrvKey   = `SYSTEM\CurrentControlSet\Control\GraphicsDrivers`
	tcpIfaceKey = `SYSTEM\CurrentControlSet\Services\Tcpip\Parameters\Interfaces`
	dxUserKey   = `Software\Microsoft\DirectX\UserGpuPreferences`
)

func regDword(root registry.Key, path, name string) (uint32, bool) {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return 0, false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue(name)
	return uint32(v), err == nil
}

// regKeyExists: la chiave del registro c'è già (la apro e basta, senza crearla).
func regKeyExists(root registry.Key, path string) bool {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	k.Close()
	return true
}

func setDword(root registry.Key, path, name string, v uint32) error {
	k, _, err := registry.CreateKey(root, path, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetDWordValue(name, v)
}

func winBuild() int {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, registry.QUERY_VALUE)
	if err != nil {
		return 0
	}
	defer k.Close()
	s, _, _ := k.GetStringValue("CurrentBuildNumber")
	n, _ := strconv.Atoi(s)
	return n
}

// dxGlobal legge/scrive le opzioni globali DirectX di Windows ("Chiave=valore;Chiave=valore;").
// La lettura della stringa è la stessa di Ottimizza tutto (ottimizza.DXParti, voce "Ottimizzazioni
// per i giochi in finestra"), così le due funzioni leggono le stesse parti.
func dxGlobal() map[string]string {
	v, _ := regGet(registry.CURRENT_USER, dxUserKey, ottimizza.NomeDXGlobale)
	_, m := ottimizza.DXParti(v)
	return m
}

// dxRimettiParte: nella stringa DirectXUserGlobalSettings di adesso rimette solo la chiave k com'era
// nella copia salvata p (o la toglie se allora non c'era); tutte le altre scelte restano quelle di adesso.
func dxRimettiParte(adesso map[string]string, p regPrev, k string) map[string]string {
	prima := ""
	if p.Kind == "sz" {
		for _, part := range strings.Split(p.S, ";") {
			if i := strings.Index(part, "="); i > 0 && strings.TrimSpace(part[:i]) == k {
				prima = strings.TrimSpace(part[i+1:])
			}
		}
	}
	if prima == "" {
		delete(adesso, k)
	} else {
		adesso[k] = prima
	}
	return adesso
}

// winoptSceltoSpento: "Ottimizzazioni per i giochi in finestra" spenta apposta (Impostazioni > Schermo >
// Grafica scrive SwapEffectUpgradeEnable=0; se non l'hai mai toccata il valore non c'è). Il Boost non va
// contro questa scelta: c'è chi la spegne perché un gioco o un overlay ci va male.
func winoptSceltoSpento(m map[string]string) bool { return m[ottimizza.DXFinestra] == "0" }

func setDxGlobal(m map[string]string) error {
	var b strings.Builder
	for k, v := range m {
		b.WriteString(k + "=" + v + ";")
	}
	if b.Len() == 0 {
		regDel(registry.CURRENT_USER, dxUserKey, "DirectXUserGlobalSettings")
		return nil
	}
	return regSet(registry.CURRENT_USER, dxUserKey, "DirectXUserGlobalSettings", b.String())
}

// regPrev ricorda un valore del registro com'era prima che Tasso lo cambiasse,
// così "spento" e "Rimetti com'era" lo rimettono identico (anche "non c'era").
type regPrev struct {
	HKLM bool   `json:"hklm,omitempty"`
	Path string `json:"path"`
	Name string `json:"name"`
	Kind string `json:"kind"` // "none", "dword", "sz"
	D    uint32 `json:"d,omitempty"`
	S    string `json:"s,omitempty"`
}

func rootOf(hklm bool) registry.Key {
	if hklm {
		return registry.LOCAL_MACHINE
	}
	return registry.CURRENT_USER
}

func snapReg(hklm bool, path, name string) regPrev {
	p := regPrev{HKLM: hklm, Path: path, Name: name, Kind: "none"}
	k, err := registry.OpenKey(rootOf(hklm), path, registry.QUERY_VALUE)
	if err != nil {
		return p
	}
	defer k.Close()
	if v, t, err := k.GetIntegerValue(name); err == nil && t == registry.DWORD {
		p.Kind, p.D = "dword", uint32(v)
	} else if sv, _, err := k.GetStringValue(name); err == nil {
		p.Kind, p.S = "sz", sv
	}
	return p
}

// restore: 3.3.3, dice se Windows ha lasciato rimettere il valore (prima l'errore si perdeva e
// "Rimetti com'era" diceva "rimessa" anche senza permessi).
func (p regPrev) restore() error {
	switch p.Kind {
	case "dword":
		return setDword(rootOf(p.HKLM), p.Path, p.Name, p.D)
	case "sz":
		return regSet(rootOf(p.HKLM), p.Path, p.Name, p.S)
	default:
		regDel(rootOf(p.HKLM), p.Path, p.Name)
		if v, _, err := registryValueExists(rootOf(p.HKLM), p.Path, p.Name); err == nil && v {
			return fmt.Errorf("valore non tolto: %s", p.Name)
		}
		return nil
	}
}

// registryValueExists: il valore c'è ancora? (err se la chiave non si apre: allora non c'è niente da togliere)
func registryValueExists(root registry.Key, path, name string) (bool, uint32, error) {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return false, 0, err
	}
	defer k.Close()
	_, t, err := k.GetValue(name, nil)
	if err != nil {
		return false, 0, nil
	}
	return true, t, nil
}

func regPrevKey(p regPrev) string {
	return fmt.Sprintf("%t|%s|%s", p.HKLM, strings.ToLower(p.Path), strings.ToLower(p.Name))
}

// gamingTargets: i valori che ogni comando cambia.
func gamingTargets(id string) []regPrev {
	var t []regPrev
	add := func(hklm bool, path string, names ...string) {
		for _, n := range names {
			t = append(t, snapReg(hklm, path, n))
		}
	}
	switch id {
	case "gamedvr":
		// Solo la registrazione in background: AppCaptureEnabled (tutte le catture della Game Bar,
		// anche Win+Alt+R) non si tocca più. GameDVR_Enabled si salva ancora (giro 9: non si cambia più
		// accendendo, ma le versioni di prima lo spegnevano e "com'era" lo deve rimettere).
		add(false, `System\GameConfigStore`, "GameDVR_Enabled")
		add(false, `Software\Microsoft\Windows\CurrentVersion\GameDVR`, "HistoricalCaptureEnabled")
	case "mmcss":
		add(true, sysProfKey, "SystemResponsiveness")
		add(true, gamesTask, "GPU Priority", "Priority", "Scheduling Category", "SFIO Priority")
	case "nagle":
		add(true, sysProfKey, "NetworkThrottlingIndex")
		for _, p := range nagleIfaces() {
			add(true, p, "TcpAckFrequency", "TCPNoDelay")
		}
	case "hags":
		add(true, gfxDrvKey, "HwSchMode")
	case "winopt":
		add(false, dxUserKey, "DirectXUserGlobalSettings")
	}
	return t
}

// gamingRestore rimette i valori salvati prima dell'accensione; saved false se non c'era niente di
// salvato. 3.3.3: se Windows non lascia rimettere un valore, la copia di com'era resta (solo i valori
// non rimessi) ed err dice che non è riuscito: "Rimetti com'era" può riprovare.
func gamingRestore(id string) (saved bool, err error) {
	setMu.Lock()
	prev, ok := settings.GamingPrev[id]
	setMu.Unlock()
	if !ok {
		return false, nil
	}
	// settings.json si può modificare senza essere amministratore: rimetto solo i valori che
	// questo comando cambia davvero (stesse chiavi di gamingTargets), mai altre chiavi del registro.
	allowed := map[string]bool{}
	for _, t := range gamingTargets(id) {
		allowed[regPrevKey(t)] = true
	}
	if id == "gamedvr" { // copie salvate dalle versioni di prima, che spegnevano anche AppCaptureEnabled
		allowed[regPrevKey(regPrev{Path: `Software\Microsoft\Windows\CurrentVersion\GameDVR`, Name: "AppCaptureEnabled"})] = true
	}
	if id == "winopt" {
		// La stringa DirectXUserGlobalSettings la scrive anche Windows (HDR automatico, frequenza
		// variabile...): rimetto solo la parte di Tasso dentro la stringa di adesso, non la stringa intera.
		for _, p := range prev {
			if regPrevKey(p) != regPrevKey(regPrev{Path: dxUserKey, Name: "DirectXUserGlobalSettings"}) {
				continue
			}
			if err := setDxGlobal(dxRimettiParte(dxGlobal(), p, "SwapEffectUpgradeEnable")); err != nil {
				// non riuscito: la copia di com'era resta, così "Rimetti com'era" ci riprova
				return true, err
			}
		}
		updateSettings(func(s *Settings) { delete(s.GamingPrev, id) })
		return true, nil
	}
	var nonRimessi []regPrev
	for _, p := range prev {
		// Rete: le schede che hanno un indirizzo adesso possono non essere quelle di quando l'hai
		// acceso (una scheda spenta o staccata resterebbe cambiata): rimetto i due valori su
		// qualunque scheda di rete salvata, purché il percorso sia proprio quello di una scheda.
		if !allowed[regPrevKey(p)] && !(id == "nagle" && nagleRestoreOK(p)) {
			continue
		}
		// Scheda di rete tolta dal PC: la sua chiave non c'è più e non va ricreata (setDword la creerebbe).
		if id == "nagle" && nagleRestoreOK(p) && !regKeyExists(rootOf(p.HKLM), p.Path) {
			continue
		}
		switch p.Kind {
		case "dword", "sz", "none":
			if e := p.restore(); e != nil {
				nonRimessi = append(nonRimessi, p)
				if err == nil {
					err = e
				}
			}
		}
	}
	updateSettings(func(s *Settings) {
		if len(nonRimessi) > 0 {
			if s.GamingPrev == nil {
				s.GamingPrev = map[string][]regPrev{}
			}
			s.GamingPrev[id] = nonRimessi
		} else {
			delete(s.GamingPrev, id)
		}
	})
	return true, err
}

func gamingState() map[string]interface{} {
	st := map[string]interface{}{}
	// giro 9 (G9-04): come Ottimizza tutto (voce "registrazione") conta solo la registrazione in
	// background: dopo Ottimizza tutto l'interruttore risulta acceso. GameDVR_Enabled non si legge più.
	hist, ok2 := regDword(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\GameDVR`, "HistoricalCaptureEnabled")
	// C1A-7 (3.3.3): valore assente = registrazione già spenta (come Ottimizza tutto, assenteO(0)):
	// prima il Boost la "spegneva" su quasi ogni PC e diceva "✓ Registrazione in background spenta"
	st["gamedvr"] = !ok2 || hist == 0
	sr, _ := regDword(registry.LOCAL_MACHINE, sysProfKey, "SystemResponsiveness")
	pr, _ := regDword(registry.LOCAL_MACHINE, gamesTask, "Priority")
	st["mmcss"] = sr == 10 && pr == 6
	nt, _ := regDword(registry.LOCAL_MACHINE, sysProfKey, "NetworkThrottlingIndex")
	st["nagle"] = nt == 0xffffffff
	hs, _ := regDword(registry.LOCAL_MACHINE, gfxDrvKey, "HwSchMode")
	// sorpresa-14: lo stato vero lo dice il driver (come Ottimizza tutto), non solo il registro:
	// accesa di base dal driver senza HwSchMode, o HwSchMode=2 su una scheda che non la permette.
	hagsSi, hagsAccesa := hagsDriver()
	st["hagsNo"] = !hagsSi
	st["hags"] = hagsAccesa
	st["winopt"] = dxGlobal()["SwapEffectUpgradeEnable"] == "1"
	st["win11"] = winBuild() >= 22000
	// Avviso "serve un riavvio" finché il PC non è stato riavviato dopo il cambio.
	setMu.Lock()
	when := settings.HagsReboot
	setMu.Unlock()
	if t, err := time.Parse(time.RFC3339, when); err == nil {
		// G7-04: salvata con l'orologio avanti = adesso (e si salva): se no l'avviso restava anche dopo
		// i riavvii, finché l'orologio arrivava a quella data
		if ora, futura := promemoria.OraNonFutura(t, time.Now()); futura {
			t = ora
			updateSettings(func(s *Settings) {
				if s.HagsReboot == when {
					s.HagsReboot = ora.Format(time.RFC3339)
				}
			})
		}
		up, _, _ := pTick64.Call()
		boot := time.Now().Add(-time.Duration(up) * time.Millisecond)
		if boot.After(t) {
			updateSettings(func(s *Settings) { s.HagsReboot = "" })
		} else {
			st["rebootHags"] = true
			st["hags"] = hs == 2 // fino al riavvio vale quello che hai scelto
		}
	}
	return st
}

// hagsDriver: la pianificazione GPU hardware chiesta al driver di ogni scheda video vera (non quelle
// software): supportata da almeno una, accesa su almeno una. Come Ottimizza tutto (ottimizza_win.go).
func hagsDriver() (supportata, accesa bool) {
	for _, a := range adattatoriOtt() {
		if a.software {
			continue
		}
		if s, on := hagsOtt(a); s {
			supportata = true
			if on {
				accesa = true
			}
		}
	}
	return
}

const msgHagsNo = "La scheda video o il suo driver non permettono la pianificazione GPU hardware."

// comandiRitirati: Tasso non li accende più, li sa solo spegnere (rimettere com'erano).
var comandiRitirati = map[string]bool{"mmcss": true, "nagle": true}

const msgComandoRitirato = "Tasso non accende più questo comando: non è documentato da Microsoft e quasi sempre non cambia niente. Se l'avevi acceso con una versione di prima, puoi spegnerlo per rimetterlo com'era."

func gamingSet(id string, on bool) string {
	if on && comandiRitirati[id] {
		return msgComandoRitirato
	}
	// Su una scheda che non la permette non scrivo HwSchMode=2: dopo il riavvio l'interruttore
	// resterebbe acceso per sempre senza la HAGS. Spegnerla (se l'avevi accesa prima) si può sempre.
	if on && id == "hags" {
		if si, _ := hagsDriver(); !si {
			return msgHagsNo
		}
	}
	// La clip dell'isola usa proprio la registrazione in background: se è accesa, non la spengo.
	if on && id == "gamedvr" && clipIsolaPerScript() {
		return ottimizza.MsgClipIsola
	}
	var err error
	msg := ""
	if on {
		// Prima di cambiare ricordo com'era (solo la prima volta: dopo sarebbe già il valore di Tasso).
		setMu.Lock()
		_, saved := settings.GamingPrev[id]
		setMu.Unlock()
		if !saved {
			if t := gamingTargets(id); len(t) > 0 {
				ok := updateSettings(func(s *Settings) {
					if s.GamingPrev == nil {
						s.GamingPrev = map[string][]regPrev{}
					}
					s.GamingPrev[id] = t
				})
				if !ok {
					// P11 (3.3.3, E5-2): com'era non si è salvato su disco: non cambio niente
					rimettiInMemoria(func(s *Settings) { delete(s.GamingPrev, id) })
					return msgNonSalvoComEra
				}
			}
		}
	} else if id != "winopt" || winBuild() >= 22000 {
		if saved, errR := gamingRestore(id); saved {
			if errR != nil {
				return "Windows non mi ha lasciato cambiare questa impostazione."
			}
			if id == "hags" {
				updateSettings(func(s *Settings) { s.HagsReboot = time.Now().Format(time.RFC3339) })
			}
			updateSettings(func(s *Settings) { delete(s.GamingCmds, id) })
			return "ok:" + map[string]string{
				"gamedvr": "Registrazione in background: rimessa com'era prima di Tasso.",
				"mmcss":   "Priorità ai giochi: rimessa com'era prima di Tasso.",
				"nagle":   "Rete: rimessa com'era prima di Tasso.",
				"hags":    "Pianificazione GPU hardware rimessa com'era prima di Tasso: vale dopo il riavvio del PC.",
				"winopt":  "Ottimizzazioni per i giochi in finestra: rimesse com'erano prima di Tasso.",
			}[id]
		}
	}
	switch id {
	case "gamedvr":
		// giro 9 (G9-04): spegnendo tocco SOLO la registrazione in background (come Ottimizza tutto),
		// mai l'interruttore generale GameDVR_Enabled: così Win+Alt+R funziona davvero ancora.
		// Riaccendendo senza una copia di com'era: registrazione in background accesa e interruttore
		// generale acceso (il valore di Windows), così la frase "riaccesa" è vera.
		if on {
			err = setDword(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\GameDVR`, "HistoricalCaptureEnabled", 0)
		} else {
			// C1A-7: senza copia di com'era torna il valore di Windows, cioè NESSUN valore (scrivere 1
			// accendeva la registrazione in background, che toglie FPS)
			err = setDword(registry.CURRENT_USER, `System\GameConfigStore`, "GameDVR_Enabled", 1)
			if err == nil {
				regDel(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\GameDVR`, "HistoricalCaptureEnabled")
			}
		}
		msg = map[bool]string{true: "Registrazione in background spenta (Win+Alt+R per registrare a mano funziona ancora). Aiuta solo se era accesa.", false: "Registrazione in background rimessa come la tiene Windows di base."}[on] // C1A-7: frase vera
	case "mmcss":
		if on {
			err = setDword(registry.LOCAL_MACHINE, sysProfKey, "SystemResponsiveness", 10)
			if err == nil {
				_ = setDword(registry.LOCAL_MACHINE, gamesTask, "GPU Priority", 8)
				_ = setDword(registry.LOCAL_MACHINE, gamesTask, "Priority", 6)
				_ = regSet(registry.LOCAL_MACHINE, gamesTask, "Scheduling Category", "High")
				_ = regSet(registry.LOCAL_MACHINE, gamesTask, "SFIO Priority", "High")
			}
			msg = "Priorità ai giochi accesa. Di solito non cambia gli FPS: aiuta solo i giochi che chiedono a Windows la priorità per i giochi."
		} else {
			err = setDword(registry.LOCAL_MACHINE, sysProfKey, "SystemResponsiveness", 20)
			if err == nil {
				_ = setDword(registry.LOCAL_MACHINE, gamesTask, "GPU Priority", 8)
				_ = setDword(registry.LOCAL_MACHINE, gamesTask, "Priority", 2)
				_ = regSet(registry.LOCAL_MACHINE, gamesTask, "Scheduling Category", "Medium")
				_ = regSet(registry.LOCAL_MACHINE, gamesTask, "SFIO Priority", "Normal")
			}
			msg = "Priorità ai giochi: rimessi i valori normali di Windows."
		}
	case "nagle":
		if on {
			err = setDword(registry.LOCAL_MACHINE, sysProfKey, "NetworkThrottlingIndex", 0xffffffff)
		} else {
			err = setDword(registry.LOCAL_MACHINE, sysProfKey, "NetworkThrottlingIndex", 10)
		}
		if err == nil {
			setNagle(on)
		}
		msg = map[bool]string{true: "Rete a bassa latenza accesa. Di solito non cambia il ping (i giochi online usano quasi tutti UDP): può aiutare solo nei giochi che usano TCP, dopo il riavvio del PC.", false: "Rete: rimessi i valori normali di Windows."}[on]
	case "hags":
		v := uint32(1)
		if on {
			v = 2
		}
		err = setDword(registry.LOCAL_MACHINE, gfxDrvKey, "HwSchMode", v)
		if err == nil {
			updateSettings(func(s *Settings) { s.HagsReboot = time.Now().Format(time.RFC3339) })
		}
		msg = map[bool]string{true: "Pianificazione GPU hardware accesa: vale dopo il riavvio del PC.", false: "Pianificazione GPU hardware spenta: vale dopo il riavvio del PC."}[on]
	case "winopt":
		if winBuild() < 22000 {
			return "Questa opzione c'è solo su Windows 11."
		}
		m := dxGlobal()
		if on {
			m["SwapEffectUpgradeEnable"] = "1"
		} else {
			delete(m, "SwapEffectUpgradeEnable")
		}
		err = setDxGlobal(m)
		msg = map[bool]string{true: "Ottimizzazioni per i giochi in finestra accese: meno ritardo nei giochi in finestra e senza bordi.", false: "Ottimizzazioni per i giochi in finestra: rimesse come Windows."}[on]
	default:
		return "Comando sconosciuto."
	}
	if err != nil {
		return "Windows non mi ha lasciato cambiare questa impostazione."
	}
	updateSettings(func(s *Settings) {
		if s.GamingCmds == nil {
			s.GamingCmds = map[string]bool{}
		}
		if on {
			s.GamingCmds[id] = true
		} else {
			delete(s.GamingCmds, id)
		}
	})
	return "ok:" + msg
}

// nagleRestoreOK: il valore salvato è TcpAckFrequency o TCPNoDelay di una scheda di rete
// (Interfaces\{GUID}, niente altro sotto). settings.json si può cambiare senza essere
// amministratore: così "Rimetti com'era" non può toccare altre chiavi del registro.
func nagleRestoreOK(p regPrev) bool {
	if !p.HKLM || (!strings.EqualFold(p.Name, "TcpAckFrequency") && !strings.EqualFold(p.Name, "TCPNoDelay")) {
		return false
	}
	pre := strings.ToLower(tcpIfaceKey) + `\`
	lp := strings.ToLower(p.Path)
	if !strings.HasPrefix(lp, pre) {
		return false
	}
	return isGUIDKey(lp[len(pre):])
}

// isGUIDKey: "{xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx}" con sole cifre esadecimali.
func isGUIDKey(s string) bool {
	if len(s) != 38 || s[0] != '{' || s[37] != '}' {
		return false
	}
	for i := 1; i < 37; i++ {
		c := s[i]
		switch i {
		case 9, 14, 19, 24:
			if c != '-' {
				return false
			}
		default:
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
				return false
			}
		}
	}
	return true
}

// nagleIfaces: le schede di rete che hanno un indirizzo.
func nagleIfaces() []string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, tcpIfaceKey, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	names, _ := k.ReadSubKeyNames(-1)
	k.Close()
	var out []string
	for _, n := range names {
		p := tcpIfaceKey + `\` + n
		ik, err := registry.OpenKey(registry.LOCAL_MACHINE, p, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		dhcp, _, _ := ik.GetStringValue("DhcpIPAddress")
		ips, _, _ := ik.GetStringsValue("IPAddress")
		ik.Close()
		if (dhcp != "" && dhcp != "0.0.0.0") || (len(ips) > 0 && ips[0] != "" && ips[0] != "0.0.0.0") {
			out = append(out, p)
		}
	}
	return out
}

// setNagle: TcpAckFrequency e TCPNoDelay sulle schede di rete che hanno un indirizzo.
// Spento senza valori salvati = come Windows di fabbrica (i due valori non ci sono).
func setNagle(on bool) {
	for _, p := range nagleIfaces() {
		ik, err := registry.OpenKey(registry.LOCAL_MACHINE, p, registry.SET_VALUE)
		if err != nil {
			continue
		}
		if on {
			_ = ik.SetDWordValue("TcpAckFrequency", 1)
			_ = ik.SetDWordValue("TCPNoDelay", 1)
		} else {
			_ = ik.DeleteValue("TcpAckFrequency")
			_ = ik.DeleteValue("TCPNoDelay")
		}
		ik.Close()
	}
}

// gamingResetAll: per "Rimetti com'era", spegne i comandi gaming che Tasso aveva acceso.
// 3.3.3: ok false se Windows non ne ha lasciato rimettere qualcuno (prima l'errore si perdeva).
func gamingResetAll() (msgs []string, ok bool) {
	setMu.Lock()
	var ids []string
	for id, on := range settings.GamingCmds {
		if on {
			ids = append(ids, id)
		}
	}
	setMu.Unlock()
	ok = true
	for _, id := range ids {
		if r := gamingSet(id, false); strings.HasPrefix(r, "ok:") {
			msgs = append(msgs, strings.TrimPrefix(r, "ok:"))
		} else if r == "Comando sconosciuto." || r == "Questa opzione c'è solo su Windows 11." {
			// 3.3.3 (RIC1): una voce che questa versione non conosce più, o che su questo Windows non esiste (non c'è niente da spegnere): la
			// tolgo, se no "Rimetti tutto com'era" diceva per sempre che qualcosa non è tornato
			updateSettings(func(s *Settings) { delete(s.GamingCmds, id) })
		} else {
			ok = false
		}
	}
	return msgs, ok
}

// ---------------- Azioni immediate ----------------

var pNtSetSysInfo = windows.NewLazySystemDLL("ntdll.dll").NewProc("NtSetSystemInformation")

// purgeStandby svuota la memoria in standby. Utile solo se un gioco scatta dopo
// ore di gioco: Windows la riempie di nuovo da solo, ed è normale.
func purgeStandby() string {
	// C1B-12 (3.3.3): in partita svuotarla fa caricare di nuovo tutto dal disco (più scatti, non meno);
	// e senza i permessi da amministratore Windows non lo permette: lo dico prima, con parole semplici.
	if runningGame() != "" {
		return "Chiudi il gioco prima: svuotarla in partita fa più scatti."
	}
	if !elevato() {
		return "Serve aprire Tasso come amministratore."
	}
	var tok windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES, &tok); err != nil { // G6-03: TOKEN_QUERY serve solo con PreviousState
		return "Non ho i permessi per farlo."
	}
	defer tok.Close()
	var luid windows.LUID
	name, _ := windows.UTF16PtrFromString("SeProfileSingleProcessPrivilege")
	if err := windows.LookupPrivilegeValue(nil, name, &luid); err != nil {
		return "Non ho i permessi per farlo."
	}
	tp := windows.Tokenprivileges{PrivilegeCount: 1}
	tp.Privileges[0] = windows.LUIDAndAttributes{Luid: luid, Attributes: windows.SE_PRIVILEGE_ENABLED}
	if err := windows.AdjustTokenPrivileges(tok, false, &tp, 0, nil, nil); err != nil {
		return "Non ho i permessi per farlo."
	}
	cmd := int32(4)                                                                      // MemoryPurgeStandbyList
	r, _, _ := pNtSetSysInfo.Call(80, uintptr(unsafe.Pointer(&cmd)), unsafe.Sizeof(cmd)) // SystemMemoryListInformation
	if r != 0 {
		return fmt.Sprintf(trGo("Windows non ha accettato il comando (codice %#x)."), r)
	}
	return "ok:Memoria in standby svuotata. Se un gioco scattava dopo tanto tempo, ora dovrebbe andare più liscio."
}

// resetGpuDriver/goGpuReset tolti (sorpresa-14): nessun pulsante li usava più, ed erano tasti finti
// (Win+Ctrl+Maiusc+B con keybd_event) in meno per gli antivirus.
