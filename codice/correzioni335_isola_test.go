package main

import (
	"sort"
	"strings"
	"testing"
	"time"

	"tasso/dock"
)

func TestV335MicChiResta(t *testing.T) {
	l := micChiResta(map[string]bool{"cuffia": true, "webcam": true, "rifiutato": true, "": true}, map[string]bool{"webcam": true})
	sort.Strings(l)
	if strings.Join(l, ",") != "cuffia,rifiutato" {
		t.Fatal(l)
	}
	// salvati e ripresi dopo un riavvio di Tasso
	setMu.Lock()
	vecchi := settings.MicMuti
	settings.MicMuti = []string{"+cuffia", "webcam"}
	setMu.Unlock()
	micMuMuti.Lock()
	da, rid, letti := micMutiDaTasso, micDaRidare, micMutiLetti
	micMutiDaTasso, micDaRidare, micMutiLetti = nil, map[string]bool{}, false
	micMutiCarica()
	ids := micMutiElenco()
	ok := micDaRidare["cuffia"] && !micDaRidare["webcam"] && micMutiDaTasso["webcam"] && !micMutiDaTasso["cuffia"]
	micMutiDaTasso, micDaRidare, micMutiLetti = da, rid, letti
	micMuMuti.Unlock()
	setMu.Lock()
	settings.MicMuti = vecchi
	setMu.Unlock()
	sort.Strings(ids)
	if !ok || strings.Join(ids, ",") != "+cuffia,webcam" {
		t.Fatal(ok, ids)
	}
}

func TestV335DockCe(t *testing.T) {
	if f, c := dockCe(t.TempDir()); f || !c {
		t.Fatal(f, c)
	}
	da := time.Now()
	if f, c := dockCe(`\\server-che-non-esiste\cartella\x.txt`); f || c {
		t.Fatal(f, c)
	}
	if time.Since(da) > 2*time.Second || !percorsoDiRete(`\\a\b`) || percorsoDiRete(`C:\x`) {
		t.Fatal(time.Since(da))
	}
}

// 17: un promemoria mostrato a PC senza nessuno torna nell'elenco, una volta sola.
func TestV335PromemoriaRidai(t *testing.T) {
	prima := dockImp()
	defer dockSalva(func(im *dock.Impostazioni) { *im = prima })
	dockSalva(func(im *dock.Impostazioni) { im.Promemoria = nil })
	p := dock.Promemoria{ID: 7, Testo: "pane", Ora: time.Now().Unix() - 30}
	dockPromemoriaRidai(p)
	dockPromemoriaRidai(p)
	l := dockImp().Promemoria
	if len(l) != 1 || l[0].Testo != "pane" || l[0].Scade() <= time.Now().Unix() {
		t.Fatalf("%+v", l)
	}
	_ = dockFermoDa()
}

// 48: durante una riunione nel browser quel browser resta aperto.
func TestV335BrowserInRiunione(t *testing.T) {
	vera := chiInChiamata
	defer func() { chiInChiamata = vera }()
	chiInChiamata = func() map[string]bool { return map[string]bool{"chrome.exe": true} }
	if r := chiudiProgrammi([]string{"Chrome", "Edge"}, false, true); len(r) != 1 || r[0] != "Chrome" {
		t.Fatal(r)
	}
}

// 76: col mouse per mancini il clic normale è il tasto fisico destro.
func TestV335MouseMancini(t *testing.T) {
	giuS, suS := sinDes(false)
	giuD, suD := sinDes(true)
	if giuS == giuD || suS == suD {
		t.Fatal("sinistro e destro uguali")
	}
	if v, _, _ := dkGetSysMetrics.Call(23); v == 0 && (giuS != mfSinGiu || giuD != mfDesGiu) {
		t.Fatal("tasti normali scambiati")
	}
}
