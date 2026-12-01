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
	"time"
	"unsafe"

	"golang.org/x/sys/windows/registry"

	webview2 "github.com/jchv/go-webview2"
)

// powercfg ci mette un attimo: le chiamate girano in un filo loro, mai in coda dietro una pulizia
// (si scrive all'avvio, prima di ogni finestra, come in dock_dati.go)
func init() {
	webview2.Subito["goEnergia"] = true
	webview2.Subito["goEnergiaImposta"] = true
}

// le tre impostazioni: [sottogruppo e nome di powercfg /q, nome per powercfg /change]
var energiaVoci = map[string][3]string{
	"schermo": {"SUB_VIDEO", "VIDEOIDLE", "monitor-timeout"},
	"sosp":    {"SUB_SLEEP", "STANDBYIDLE", "standby-timeout"},
	"iber":    {"SUB_SLEEP", "HIBERNATEIDLE", "hibernate-timeout"},
}

var energiaHex = regexp.MustCompile(`0x[0-9a-fA-F]{8}`)
var energiaGUID = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)

// energiaLeggiVoce: i secondi con la corrente e a batteria (le ultime due righe "0x..." di powercfg /q).
func energiaLeggiVoce(sub, nome string) ([2]int, bool) {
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
	return ok && v == 1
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
		out[k] = []int{p[0] / 60, p[1] / 60}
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
	out, err := runHiddenTimeout(8*time.Second, "powercfg.exe", "/getactivescheme")
	g := strings.ToLower(energiaGUID.FindString(out))
	if err != nil || g == "" {
		return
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
