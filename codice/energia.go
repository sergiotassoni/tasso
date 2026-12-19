package main

// Sospensione ed energia (Impostazioni di Tasso): dopo quanto si spegne lo schermo, quando il PC va
// in sospensione e in ibernazione. Tasso usa powercfg, lo strumento di Windows (lo stesso delle
// Impostazioni di Windows): i valori sono quelli veri del piano energetico attivo. Niente arresto.

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	webview2 "github.com/jchv/go-webview2"
)

// powercfg ci mette un attimo: le chiamate girano in un filo loro, mai in coda dietro una pulizia
// (si scrive all'avvio, prima di ogni finestra, come in dock_dati.go)
func init() {
	webview2.Subito["goEnergia"] = true
	webview2.Subito["goEnergiaImposta"] = true
	webview2.Subito["goDockEnergia"] = true
	webview2.Subito["goDockEnergiaImposta"] = true
}

// ---------------- il pannello Energia dell'isola ----------------

// stato della batteria con il consumo vero (CallNtPowerInformation, SystemBatteryState = 5): Rate è
// in milliwatt, negativo quando si scarica. 0x80000000 = Windows non lo sa.
type sysBatteryState struct {
	AcOnLine, BatteryPresent, Charging, Discharging byte
	Spare1                                          [3]byte
	Tag                                             byte
	MaxCapacity, RemainingCapacity                  uint32
	Rate                                            int32
	EstimatedTime, DefaultAlert1, DefaultAlert2     uint32
}

var pNtPowerInfo = windows.NewLazySystemDLL("powrprof.dll").NewProc("CallNtPowerInformation")

// energiaWatt: quanti watt sta consumando (a batteria) o caricando il portatile; ok=false se non si sa.
func energiaWatt() (float64, bool, bool) {
	if pNtPowerInfo.Find() != nil {
		return 0, false, false
	}
	var st sysBatteryState
	r, _, _ := pNtPowerInfo.Call(5, 0, 0, uintptr(unsafe.Pointer(&st)), unsafe.Sizeof(st))
	if r != 0 || st.BatteryPresent == 0 || st.Rate == 0 || uint32(st.Rate) == 0x80000000 {
		return 0, false, false
	}
	w := float64(st.Rate) / 1000
	if w < 0 {
		w = -w
	}
	if w > 500 { // un numero assurdo non si mostra
		return 0, false, false
	}
	return w, st.Charging != 0, true
}

// energiaPiano: il nome del piano energetico attivo, come lo scrive Windows ("Bilanciato"...).
// Chiesto a Windows in UTF-16 (PowerGetActiveScheme + PowerReadFriendlyName): il testo di powercfg
// arriva nella codifica OEM della console, e in tedesco o francese "Höchstleistung" e "Performances
// élevées" uscivano rovinati ("H�chstleistung"). powercfg resta solo come ripiego.
var (
	energiaNomePiano = regexp.MustCompile(`\(([^()]+)\)\s*\*?\s*$`)
	pPwrReadName     = powrprofOtt.NewProc("PowerReadFriendlyName")
)

func energiaPiano() string {
	if n := energiaPianoAPI(); n != "" {
		return n
	}
	out, err := runHiddenTimeout(8*time.Second, "powercfg.exe", "/getactivescheme")
	if err != nil || !utf8.ValidString(out) || strings.ContainsRune(out, utf8.RuneError) {
		return "" // testo non leggibile: meglio niente che lettere rovinate
	}
	m := energiaNomePiano.FindStringSubmatch(strings.TrimSpace(out))
	if len(m) < 2 {
		return ""
	}
	return strings.TrimSpace(m[1])
}

// energiaPianoAPI: il nome del piano attivo da powrprof.dll ("" se non si legge).
func energiaPianoAPI() string {
	if pPwrGetActive.Find() != nil || pPwrReadName.Find() != nil {
		return ""
	}
	var g *windows.GUID
	if r, _, _ := pPwrGetActive.Call(0, uintptr(unsafe.Pointer(&g))); r != 0 || g == nil {
		return ""
	}
	defer pLocalFreeOtt.Call(uintptr(unsafe.Pointer(g)))
	var n uint32 // byte, compreso lo zero finale
	if r, _, _ := pPwrReadName.Call(0, uintptr(unsafe.Pointer(g)), 0, 0, 0, uintptr(unsafe.Pointer(&n))); r != 0 || n < 4 || n > 4096 {
		return ""
	}
	buf := make([]uint16, n/2+1)
	if r, _, _ := pPwrReadName.Call(0, uintptr(unsafe.Pointer(g)), 0, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))); r != 0 {
		return ""
	}
	return strings.TrimSpace(windows.UTF16ToString(buf))
}

// una lettura alla volta: powercfg ci mette un attimo e l'isola chiede ogni pochi secondi
var (
	energiaIsolaMu     sync.Mutex
	energiaIsolaUlt    map[string]interface{}
	energiaIsolaQuando time.Time
)

// energiaIsola: le impostazioni vere (schermo, sospensione, ibernazione), il piano attivo e la
// batteria con il consumo. I tempi si rileggono al massimo ogni 20 secondi; batteria e watt sempre.
func energiaIsola(fresca bool) map[string]interface{} {
	energiaIsolaMu.Lock()
	defer energiaIsolaMu.Unlock()
	if primaConfig.Load() {
		// prima configurazione: niente powercfg (solo batteria e watt qui sotto, letti senza processi)
	} else if fresca || energiaIsolaUlt == nil || time.Since(energiaIsolaQuando) > 20*time.Second {
		m := energiaInfo()
		if p := energiaPiano(); p != "" {
			m["piano"] = p
		}
		energiaIsolaUlt, energiaIsolaQuando = m, time.Now()
	}
	out := map[string]interface{}{}
	for k, v := range energiaIsolaUlt {
		out[k] = v
	}
	var ps sysPower
	if r, _, _ := pGetPowerStatus.Call(uintptr(unsafe.Pointer(&ps))); r != 0 {
		out["rete"] = ps.ACLine == 1
		if ps.Flag != 128 && ps.Flag != 255 && ps.Percent <= 100 {
			out["perc"] = int(ps.Percent)
			out["inCarica"] = ps.ACLine == 1 && ps.Flag&8 != 0
			if ps.ACLine != 1 && ps.LifeTime != 0xFFFFFFFF {
				out["minuti"] = int(ps.LifeTime / 60)
			}
		}
	}
	if w, carica, ok := energiaWatt(); ok {
		out["watt"] = w
		out["wattCarica"] = carica
	}
	return out
}

// le tre impostazioni: [sottogruppo e nome di powercfg /q, nome per powercfg /change]
var energiaVoci = map[string][3]string{
	"schermo": {"SUB_VIDEO", "VIDEOIDLE", "monitor-timeout"},
	"sosp":    {"SUB_SLEEP", "STANDBYIDLE", "standby-timeout"},
	"iber":    {"SUB_SLEEP", "HIBERNATEIDLE", "hibernate-timeout"},
}

var energiaHex = regexp.MustCompile(`0x[0-9a-fA-F]{8}`)
var energiaGUID = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)

// P29: i GUID di Windows delle tre voci (sottogruppo e impostazione), per leggerle da powrprof.dll
// senza avviare powercfg.exe (prima fino a 3 processi ogni 20 s con l'isola aperta, anche in partita).
var energiaGUIDVoci = map[string]string{
	"SUB_VIDEO":     "{7516b95f-f776-4464-8c53-06167f40cc99}",
	"VIDEOIDLE":     "{3c0bc021-c8a8-4e07-a973-6b14cbcb2b7e}",
	"SUB_SLEEP":     "{238c9fa8-0aad-41ed-83f4-97be242c8f20}",
	"STANDBYIDLE":   "{29f6c1db-86da-48c5-9fdb-f2b67b1f44da}",
	"HIBERNATEIDLE": "{9d7815a6-7ee4-497e-8888-515a05f02364}",
}

// energiaLeggiVoceAPI (P29): i secondi con la corrente e a batteria del piano attivo, letti con
// PowerReadACValueIndex / PowerReadDCValueIndex (nessun processo). ok=false: si usa powercfg.
func energiaLeggiVoceAPI(sub, nome string) ([2]int, bool) {
	gs, ok1 := energiaGUIDVoci[sub]
	gn, ok2 := energiaGUIDVoci[nome]
	if !ok1 || !ok2 || pPwrGetActive.Find() != nil || pPwrReadAC.Find() != nil || pPwrReadDC.Find() != nil {
		return [2]int{}, false
	}
	gSub, e1 := windows.GUIDFromString(gs)
	gSet, e2 := windows.GUIDFromString(gn)
	if e1 != nil || e2 != nil {
		return [2]int{}, false
	}
	var piano *windows.GUID
	if r, _, _ := pPwrGetActive.Call(0, uintptr(unsafe.Pointer(&piano))); r != 0 || piano == nil {
		return [2]int{}, false
	}
	defer pLocalFreeOtt.Call(uintptr(unsafe.Pointer(piano)))
	var ac, dc uint32
	r1, _, _ := pPwrReadAC.Call(0, uintptr(unsafe.Pointer(piano)), uintptr(unsafe.Pointer(&gSub)), uintptr(unsafe.Pointer(&gSet)), uintptr(unsafe.Pointer(&ac)))
	r2, _, _ := pPwrReadDC.Call(0, uintptr(unsafe.Pointer(piano)), uintptr(unsafe.Pointer(&gSub)), uintptr(unsafe.Pointer(&gSet)), uintptr(unsafe.Pointer(&dc)))
	if r1 != 0 || r2 != 0 {
		return [2]int{}, false
	}
	return [2]int{int(ac), int(dc)}, true
}

// energiaLeggiVoce: i secondi con la corrente e a batteria. Prima da powrprof.dll (P29), se no
// dalle ultime due righe "0x..." di powercfg /q (ripiego, come prima).
func energiaLeggiVoce(sub, nome string) ([2]int, bool) {
	if p, ok := energiaLeggiVoceAPI(sub, nome); ok {
		return p, true
	}
	out, err := runHiddenTimeout(8*time.Second, "powercfg.exe", "/q", "SCHEME_CURRENT", sub, nome)
	if err != nil {
		return [2]int{}, false
	}
	m := energiaHex.FindAllString(out, -1)
	if len(m) < 2 {
		return [2]int{}, false
	}
	ac, e1 := strconv.ParseUint(m[len(m)-2][2:], 16, 32)
	dc, e2 := strconv.ParseUint(m[len(m)-1][2:], 16, 32)
	if e1 != nil || e2 != nil {
		return [2]int{}, false
	}
	return [2]int{int(ac), int(dc)}, true
}

// energiaBatteria: il PC ha una batteria (portatile). GetSystemPowerStatus: 128 = nessuna, 255 = non si sa.
func energiaBatteria() bool {
	var st struct {
		ACLineStatus, BatteryFlag, BatteryLifePercent, SystemStatusFlag byte
		BatteryLifeTime, BatteryFullLifeTime                            uint32
	}
	r, _, _ := pGetPowerStatus.Call(uintptr(unsafe.Pointer(&st)))
	return r != 0 && st.BatteryFlag&128 == 0 && st.BatteryFlag != 255
}

// energiaIbernazione: Windows ha l'ibernazione accesa (se è spenta la voce non si offre).
func energiaIbernazione() bool {
	v, ok := regDword(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Power`, "HibernateEnabled")
	if !ok {
		// su molti Windows 10/11 il valore non c'è finché nessuno lo cambia: vale quello di base
		v, ok = regDword(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Power`, "HibernateEnabledDefault")
	}
	return ok && v == 1
}

// energiaMinuti: i secondi di Windows in minuti, arrotondati al più vicino (90 s = 2 min, non 1).
// 0 resta 0 ("mai"); pochi secondi diventano 1 minuto, mai "mai" per sbaglio.
func energiaMinuti(sec int) int {
	if sec <= 0 {
		return 0
	}
	if m := (sec + 30) / 60; m > 0 {
		return m
	}
	return 1
}

// energiaInfo: i valori veri adesso, in minuti (0 = mai).
func energiaInfo() map[string]interface{} {
	out := map[string]interface{}{"batteria": energiaBatteria(), "iberOk": energiaIbernazione()}
	letti := 0
	for k, v := range energiaVoci {
		if k == "iber" && !out["iberOk"].(bool) {
			continue
		}
		p, ok := energiaLeggiVoce(v[0], v[1])
		if !ok {
			continue
		}
		out[k] = []int{energiaMinuti(p[0]), energiaMinuti(p[1])}
		letti++
	}
	if letti == 0 {
		return map[string]interface{}{"errore": "Windows non ha dato le impostazioni di energia."}
	}
	return out
}

// energiaMinutiOK: i tempi che si possono scegliere (0 = mai), fino a 5 ore.
func energiaMinutiOK(m int) bool { return m >= 0 && m <= 300 }

// energiaImposta cambia una voce ("schermo", "sosp", "iber") con la corrente (rete=true) o a batteria.
func energiaImposta(voce string, rete bool, minuti int) string {
	v, ok := energiaVoci[voce]
	if !ok || !energiaMinutiOK(minuti) {
		return "no"
	}
	if voce == "iber" && !energiaIbernazione() {
		return "L'ibernazione è spenta in Windows su questo PC."
	}
	q := "-ac"
	if !rete {
		q = "-dc"
	}
	if _, err := runHiddenTimeout(10*time.Second, "powercfg.exe", "/change", v[2]+q, strconv.Itoa(minuti)); err != nil {
		return "Windows non ha cambiato l'impostazione."
	}
	// il vero: si rilegge da Windows
	p, ok := energiaLeggiVoce(v[0], v[1])
	i := 0
	if !rete {
		i = 1
	}
	if !ok || p[i] != minuti*60 {
		return "Windows non ha cambiato l'impostazione."
	}
	energiaRicorda(voce, rete, minuti*60)
	return "ok"
}

// energiaRicorda: la scelta è tua, quindi "Rimetti com'era" e la fine delle modalità di Tasso
// (Gaming, Film…) non la devono riportare indietro: aggiorno il "com'era" che hanno salvato.
func energiaRicorda(voce string, rete bool, sec int) {
	if voce == "iber" {
		return // né le modalità né "Rimetti com'era" toccano l'ibernazione
	}
	// le modalità (steps.go, Save-Prev): HKCU\Software\Tasso\PrimaDelleModalita
	nomi := map[string]string{"schermo": "Monitor", "sosp": "Standby"}
	n := nomi[voce]
	if !rete {
		n += "Dc"
	}
	if _, ok := regDword(registry.CURRENT_USER, `Software\Tasso\PrimaDelleModalita`, n); ok {
		_ = setDword(registry.CURRENT_USER, `Software\Tasso\PrimaDelleModalita`, n, uint32(sec))
	}
	// la foto di com'era Windows (restore.go): il piano attivo prende il valore scelto
	// 3.3.3: con una modalità accesa il piano attivo è quello della modalità: il piano che "Rimetti
	// com'era" rimette è quello salvato prima delle modalità (Plan), ed è lì che va la tua scelta.
	g := ""
	if pr, ok := regString(registry.CURRENT_USER, `Software\Tasso\PrimaDelleModalita`, "Plan"); ok {
		if pr = strings.TrimSpace(pr); len(pr) == 36 && energiaGUID.FindString(pr) == pr {
			g = strings.ToLower(pr)
		}
	}
	if g == "" {
		out, err := runHiddenTimeout(8*time.Second, "powercfg.exe", "/getactivescheme")
		g = strings.ToLower(energiaGUID.FindString(out))
		if err != nil || g == "" {
			return
		}
	}
	campo := map[string]string{"schermo": "video", "sosp": "sleep"}[voce]
	updateSettings(func(s *Settings) {
		if len(s.Snapshot) == 0 {
			return
		}
		var m map[string]interface{}
		if json.Unmarshal(s.Snapshot, &m) != nil || m == nil {
			return
		}
		l, ok := m["schemes"].([]interface{})
		if !ok {
			return
		}
		cambiato := false
		for _, x := range l {
			sc, ok := x.(map[string]interface{})
			if !ok || !strings.EqualFold(fmt.Sprint(sc["guid"]), g) {
				continue
			}
			p, ok := snapPair(sc[campo])
			if !ok {
				continue
			}
			if rete {
				p[0] = float64(sec)
			} else {
				p[1] = float64(sec)
			}
			sc[campo] = p
			cambiato = true
		}
		if cambiato {
			if b, err := json.Marshal(m); err == nil {
				s.Snapshot = b
			}
		}
	})
}
