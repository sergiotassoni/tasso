package main

// 3.3.5: su Windows 10 la modalità di alimentazione del lato che non si sta usando (caricatore o batteria) non
// si può cambiare. Set-OverlayAltroLato (steps.go) la segna in HKCU\Software\Tasso e qui, quando il PC passa
// a quel lato, Tasso la rimette com'era.

import (
	"context"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"tasso/ottimizza"
)

const chiaveAlimSospesa = `Software\Tasso`

var guidAlim = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

// alimErrori: prove andate male di fila sul lato alimLato: dopo 3 aspetto che cambi la corrente.
var (
	alimErrori int
	alimLato   string
)

// alimentazioneSospesa rimette il valore segnato per il lato di adesso, se c'è e se nel frattempo non l'hai
// cambiato tu. vista legge la modalità di un lato, metti la cambia (finte nel test).
func alimentazioneSospesa(batteria func() bool, vista func(string) string, metti func(string) bool) {
	for _, lato := range []string{"AC", "DC"} {
		nome := "AlimentazioneDaRimettere" + lato
		g, ok := regString(registry.CURRENT_USER, chiaveAlimSospesa, nome)
		if !ok || (lato == "DC") != batteria() {
			continue
		}
		if prima, c := regString(registry.CURRENT_USER, chiaveAlimSospesa, "AlimentazioneVista"+lato); c && !strings.EqualFold(prima, vista(lato)) {
			togliAlimSospesa(lato) // l'hai scelta tu da Windows dopo: resta la tua
			continue
		}
		if lato != alimLato {
			alimLato, alimErrori = lato, 0
		}
		if alimErrori >= 3 {
			continue
		}
		if !guidAlim.MatchString(g) || metti(g) {
			togliAlimSospesa(lato)
			alimErrori = 0
		} else {
			alimErrori++
		}
	}
}

func togliAlimSospesa(lato string) {
	regDel(registry.CURRENT_USER, chiaveAlimSospesa, "AlimentazioneDaRimettere"+lato)
	regDel(registry.CURRENT_USER, chiaveAlimSospesa, "AlimentazioneVista"+lato)
}

// alimVista: la modalità che Windows ricorda per quel lato (valore mancante = Bilanciata).
func alimVista(lato string) string {
	nome := "ActiveOverlayAcPowerScheme"
	if lato == "DC" {
		nome = "ActiveOverlayDcPowerScheme"
	}
	if s, ok := regString(registry.LOCAL_MACHINE, chiavePianiOtt, nome); ok && s != "" {
		return s
	}
	return ottimizza.OverlayNessuno
}

func alimentazioneSospesaOra() {
	alimentazioneSospesa(onBattery, alimVista, func(g string) bool {
		sys, err := windows.GetSystemDirectory()
		if err != nil {
			return false
		}
		c, annulla := context.WithTimeout(context.Background(), 20*time.Second)
		defer annulla()
		cmd := exec.CommandContext(c, filepath.Join(sys, "powercfg.exe"), "/overlaysetactive", g)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
		return cmd.Run() == nil
	})
}
