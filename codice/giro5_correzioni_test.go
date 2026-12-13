package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Giro 5: controlli sul codice di "Sistema HWiNFO" e della riapertura (la logica è provata in
// tempcpu/avvio_admin_test.go e avvio_auto_test.go, che girano anche su Linux).

func g5leggi(t *testing.T, f string) string {
	t.Helper()
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func g5funzione(t *testing.T, src, nome string) string {
	t.Helper()
	i := strings.Index(src, "\nfunc "+nome+"(")
	if i < 0 {
		t.Fatalf("manca func %s", nome)
	}
	f := src[i+1:]
	if j := strings.Index(f, "\n}\n"); j >= 0 {
		f = f[:j]
	}
	return f
}

// G5-04: la firma della copia si chiude DAVVERO (hwinfoFirmatoChiudi) prima di toglierla; TogliCopia dice
// se è riuscita e il messaggio è quello vero (msgSistemaRimasta) quando la copia resta.
func TestG5SistemaChiudePrimaDiTogliere(t *testing.T) {
	s := g5leggi(t, "hwinfo_admin_windows.go")
	c := g5funzione(t, s, "copiaSicuraHwinfo")
	for _, w := range []string{"FirmaCopia:      func() (func(), error) { return hwinfoFirmatoChiudi(nuova) }", "TogliCopia: func() error { return togliCopiaHwinfo(dir) }", "Metti:      func() error { return mettiCopiaHwinfo(dir) }"} {
		if !strings.Contains(c, w) {
			t.Errorf("copiaSicuraHwinfo: manca %q", w)
		}
	}
	if !strings.Contains(g5funzione(t, s, "msgCopiaErrore"), "tempcpu.ErrCopiaRimasta") {
		t.Error("msgCopiaErrore: manca il messaggio della copia rimasta")
	}
	f := g5leggi(t, "hwinfo_firma_windows.go")
	if !strings.Contains(g5funzione(t, f, "exeFirmatoChiudi"), "t.Stop()") {
		t.Error("exeFirmatoChiudi: chiudi deve chiudere subito il file")
	}
	// la copia nuova si scrive accanto e va al suo posto solo dopo i controlli (G5-05)
	cp := g5funzione(t, s, "copiaExeHwinfo")
	if strings.Contains(cp, `Rename(`) || !strings.Contains(cp, "hwinfoCopiaNuova") {
		t.Error("copiaExeHwinfo: la copia nuova non deve andare al posto di HWiNFO64.exe prima dei controlli")
	}
	// ⚪-5: "strumenti" controllata prima di Mkdir
	pc := g5funzione(t, s, "preparaCartellaHwinfo")
	if i, j := strings.Index(pc, "protettoAdmin(strumenti)"), strings.Index(pc, "os.Mkdir("); i < 0 || j < 0 || i > j {
		t.Error("preparaCartellaHwinfo: i permessi di strumenti vanno controllati prima di Mkdir")
	}
}

// G5-05: la riga delle Impostazioni sa se c'è un HWiNFO più nuovo (firma valida) e la pagina mostra
// "Aggiorna la copia di HWiNFO"; con HWiNFO chiuso il giro automatico la aggiorna da solo.
func TestG5CopiaSiAggiorna(t *testing.T) {
	a := g5leggi(t, "hwinfo_auto_windows.go")
	if !strings.Contains(g5funzione(t, a, "statoHwinfoAuto"), `"aggiornabile": agg.mostra`) {
		t.Error("statoHwinfoAuto: manca aggiornabile")
	}
	if !strings.Contains(g5funzione(t, a, "giroHwinfoAuto"), "aggiornaCopiaDaSolo()") {
		t.Error("giroHwinfoAuto: manca l'aggiornamento da solo")
	}
	s := g5leggi(t, "hwinfo_admin_windows.go")
	h := g5funzione(t, s, "hwinfoAggiornamento")
	for _, w := range []string{"tempcpu.PiuNuova(", "hwinfoFirmatoChiudi(a.src)", "tempcpu.AggiornaCopia("} {
		if !strings.Contains(h, w) {
			t.Errorf("hwinfoAggiornamento: manca %q", w)
		}
	}
	if !strings.Contains(g5funzione(t, s, "aggiornaCopiaDaSolo"), "hwinfoAcceso()") {
		t.Error("aggiornaCopiaDaSolo: solo con HWiNFO chiuso")
	}
	if !strings.Contains(g5leggi(t, "main.go"), `w.Bind("goHwinfoAggiorna"`) {
		t.Error("main.go: manca goHwinfoAggiorna")
	}
	p := g5leggi(t, "ui/index.html")
	for _, w := range []string{`id="btnHwinfoAggiorna"`, "call('goHwinfoAggiorna')", "HWAUTO_AGG = !!r.aggiornabile"} {
		if !strings.Contains(p, w) {
			t.Errorf("index.html: manca %q", w)
		}
	}
}

// G5-06: ogni riapertura (memoria scaduta, tocco) usa la copia sistemata; dopo "Sistema" i limiti (anche
// i 10 minuti) si azzerano e l'HWiNFO aperto da Tasso dalle cartelle dell'utente si chiude.
func TestG5RiaperturaUsaLaCopia(t *testing.T) {
	a := g5leggi(t, "hwinfo_auto_windows.go")
	if !strings.Contains(a, "exe = hwinfoRiapertura(hwinfoDaRiaprire(prima, hwinfoSenzaLink))") {
		t.Error("riapertura automatica: non usa la copia sistemata")
	}
	s := g5leggi(t, "sensori_avvio_windows.go")
	if !strings.Contains(s, "riapri := hwinfoRiapertura(exe)") || !strings.Contains(s, "avviaHwinfoMeglio(riapri)") {
		t.Error("tocco: non riapre la copia sistemata")
	}
	d := g5funzione(t, g5leggi(t, "hwinfo_admin_windows.go"), "dopoCopiaHwinfo")
	// giro 6 (G6-02): l'HWiNFO di Tasso si riconosce per processo (PID + ora di avvio + percorso)
	for _, w := range []string{"hwAuto.Riparti()", "hwinfoDiTasso()", "chiudiProcessoHwinfoDiTasso(q)"} {
		if !strings.Contains(d, w) {
			t.Errorf("dopoCopiaHwinfo: manca %q", w)
		}
	}
}

// ⚪-4: nessuno chiude più "tutti gli HWiNFO": si chiude solo quello di un percorso (o della cartella di Tasso).
func TestG5ChiudeSoloQuelloGiusto(t *testing.T) {
	re := regexp.MustCompile(`chiudiHWiNFO\(\)`)
	fs, _ := os.ReadDir(".")
	for _, f := range fs {
		if !strings.HasSuffix(f.Name(), ".go") || strings.HasSuffix(f.Name(), "_test.go") {
			continue
		}
		if re.MatchString(g5leggi(t, f.Name())) {
			t.Errorf("%s: chiudiHWiNFO() chiude tutti gli HWiNFO", f.Name())
		}
	}
	c := g5funzione(t, g5leggi(t, "hwinfo_ini_windows.go"), "chiudiHWiNFOSe")
	if !strings.Contains(c, "processPath(pe.ProcessID)") || !strings.Contains(c, "!scegli(q)") {
		t.Error("chiudiHWiNFOSe: deve guardare il percorso di ogni HWiNFO")
	}
}

// ⚪-6: l'INI di un HWiNFO dell'utente non riceve più l'apertura a icona (solo la copia di Tasso).
func TestG5IniUtenteSenzaIcona(t *testing.T) {
	fs, _ := os.ReadDir(".")
	for _, f := range fs {
		if !strings.HasSuffix(f.Name(), ".go") || strings.HasSuffix(f.Name(), "_test.go") {
			continue
		}
		for _, riga := range strings.Split(g5leggi(t, f.Name()), "\n") {
			if r := strings.TrimSpace(riga); !strings.HasPrefix(r, "//") && strings.Contains(r, "tempcpu.ChiaviINIAuto") {
				t.Errorf("%s: usa ChiaviINIAuto direttamente (usare tempcpu.ChiaviPer): %s", f.Name(), r)
			}
		}
	}
	if !strings.Contains(g5leggi(t, "hwinfo_auto_windows.go"), "tempcpu.ChiaviPer(èCopiaTasso(exe))") {
		t.Error("avvio automatico: le chiavi a icona solo per la copia di Tasso")
	}
}
