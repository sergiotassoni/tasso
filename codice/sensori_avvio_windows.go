//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Sergio 5/12: toccando "CPU" (temperatura) o le ventole, se HWiNFO è installato ma chiuso, Tasso
// lo apre: la temperatura del processore e le ventole si leggono dalla sua memoria condivisa.
// Tasso non installa e non scarica niente: se non c'è lo dice.
//
// 3.3.1 (controlli sw331-03/10/11, antivirus):
//   - HWiNFO si apre con openUser (Esplora file, come un doppio clic dell'utente): non eredita i
//     permessi da amministratore di Tasso; se HWiNFO li chiede, è Windows a mostrare la sua finestra;
//   - il percorso viene solo da posti che un programma qualsiasi non può cambiare: "App Paths" del
//     PC (HKLM, 64 e 32 bit) e le cartelle Programmi vere chieste a Windows; mai HKCU, AppData o
//     variabili d'ambiente; e l'exe deve chiamarsi proprio HWiNFO64.exe / HWiNFO32.exe / HWiNFO.exe;
//   - LibreHardwareMonitor e OpenHardwareMonitor non si aprono da soli: le versioni vecchie usano
//     il driver WinRing0, che Windows Defender segnala (si leggono lo stesso se li apri tu).

var nomiHWiNFO = map[string]bool{"hwinfo64.exe": true, "hwinfo32.exe": true, "hwinfo.exe": true}

// programmiSensori: i percorsi di HWiNFO, nell'ordine in cui si provano.
func programmiSensori() []string {
	var out []string
	for _, vista := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
		for _, nome := range []string{"HWiNFO64.exe", "HWiNFO32.exe", "HWiNFO.exe"} {
			k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\`+nome, registry.QUERY_VALUE|vista)
			if err != nil {
				continue
			}
			if v, _, err := k.GetStringValue(""); err == nil && v != "" {
				if e, err := registry.ExpandString(strings.Trim(v, `"`)); err == nil {
					out = append(out, e)
				}
			}
			k.Close()
		}
	}
	for _, b := range []string{programFilesDir(), cartellaNota(windows.FOLDERID_ProgramFilesX86)} {
		if b == "" {
			continue
		}
		out = append(out,
			filepath.Join(b, "HWiNFO64", "HWiNFO64.exe"),
			filepath.Join(b, "HWiNFO", "HWiNFO64.exe"),
			filepath.Join(b, "HWiNFO32", "HWiNFO32.exe"))
	}
	return out
}

// hwinfoAcceso: HWiNFO è già aperto.
func hwinfoAcceso() bool {
	p := processiAccesi()
	for n := range nomiHWiNFO {
		if p[n] {
			return true
		}
	}
	return false
}

var (
	sensoriMu sync.Mutex
	sensoriDa time.Time // ultima apertura chiesta: due tocchi veloci non lo aprono due volte
)

// apriProgrammaSensori apre HWiNFO se è installato.
// "aperto" = era già aperto, "inApertura" = chiesto da meno di 30 s e non ancora partito (Windows
// chiede il permesso, o HWiNFO si sta aprendo), "manca" = non installato, "HWiNFO" = aperto adesso,
// "errore" = installato ma Windows non l'ha aperto.
func apriProgrammaSensori() string {
	sensoriMu.Lock()
	defer sensoriMu.Unlock()
	if hwinfoAcceso() {
		return "aperto"
	}
	if time.Since(sensoriDa) < 30*time.Second {
		return "inApertura" // 3.3.1 (fin331-01 n. 5): prima diceva "aperto" e chiedeva Shared Memory
	}
	trovato := false
	for _, p := range programmiSensori() {
		if !nomiHWiNFO[strings.ToLower(filepath.Base(p))] {
			continue
		}
		st, err := os.Stat(p)
		if err != nil || st.IsDir() {
			continue
		}
		trovato = true
		if openUser(p, "") {
			sensoriDa = time.Now()
			return "HWiNFO"
		}
	}
	if trovato {
		return "errore"
	}
	return "manca"
}

// avvisaSensori apre HWiNFO e dice cosa è successo: nell'isola, o vicino all'orologio se l'isola
// non si vede (il tocco può venire anche dalla finestra di Tasso).
func avvisaSensori() {
	defer guard("sensori_avvio_windows.go:avvisaSensori")
	var t string
	esito := apriProgrammaSensori()
	switch esito {
	case "aperto":
		if dockHwMemOK() {
			return
		}
		t = trGo(`Tasso non può accenderla da solo: è un'opzione di HWiNFO. In HWiNFO apri le Impostazioni (l'ingranaggio), spunta "Shared Memory Support", premi OK e apri "Sensori". Poi temperatura e ventole arrivano qui da sole.`)
	case "manca":
		t = trGo("Per la temperatura del processore e le ventole serve HWiNFO (gratis). Se ce l'hai già (anche la versione portatile), aprilo tu; se no installalo una volta e Tasso lo aprirà da solo.")
	case "errore":
		t = trGo("HWiNFO c'è ma Windows non l'ha aperto: aprilo tu una volta, poi Tasso legge da solo temperatura e ventole.")
	default: // "HWiNFO" e "inApertura"
		t = trGo("Sto aprendo HWiNFO: se Windows chiede il permesso, rispondi Sì. Poi temperatura e ventole arrivano in pochi secondi.")
	}
	sensoriDi(t)
	// 3.3.1 (fin331-01 n. 6): openUser dice "riuscito" quando parte Esplora file, non HWiNFO. Se poi
	// HWiNFO non parte davvero (permesso negato, errore), lo dico invece di restare su "Sto aprendo".
	if esito == "HWiNFO" && !attesaHWiNFO(hwinfoAcceso, func() bool { return processiAccesi()["consent.exe"] }, time.Sleep) {
		sensoriDi(trGo("HWiNFO c'è ma Windows non l'ha aperto: aprilo tu una volta, poi Tasso legge da solo temperatura e ventole."))
	}
}

// sensoriDi: il messaggio nell'isola se si vede, se no vicino all'orologio.
func sensoriDi(t string) {
	if dockGuarda() {
		dockManda("messaggio", t)
	} else {
		trayAvvisoTesto("Tasso", t)
	}
}

// attesaHWiNFO: aspetta che HWiNFO parta davvero. 20 secondi; finché Windows mostra la richiesta del
// permesso (consent.exe) aspetta fino a 2 minuti, perché la risposta la dà l'utente.
// Vero se HWiNFO è partito.
func attesaHWiNFO(acceso, permesso func() bool, dorme func(time.Duration)) bool {
	for i := 0; i < 120; i++ {
		if acceso() {
			return true
		}
		if i >= 20 && !permesso() {
			return false
		}
		dorme(time.Second)
	}
	return acceso()
}
