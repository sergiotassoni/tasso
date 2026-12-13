package main

import (
	"regexp"
	"strings"
	"testing"
)

// Giro 7: controlli sul codice (la logica è provata in tempcpu/g7_riapre_test.go e
// promemoria/date_future_test.go, che girano anche su Linux). Usa g5leggi/g5funzione.

// G7-01: ogni apertura di HWiNFO registra il processo (segnaHwinfoAperto) e il giro automatico dice al
// Guardiano se l'HWiNFO acceso è quello di Tasso, in qualunque modo sia stato aperto.
func TestG7HwinfoDiTassoSiRiapre(t *testing.T) {
	a := g5leggi(t, "hwinfo_admin_windows.go")
	m := g5funzione(t, a, "avviaHwinfoMeglio")
	if !strings.Contains(m, "segnaHwinfoAperto(p, chiesto, proc)") || !strings.Contains(m, "return apriHwinfoComeUtente(p)") {
		t.Error("avviaHwinfoMeglio: ogni apertura deve registrare il processo")
	}
	if !strings.Contains(g5funzione(t, a, "apriHwinfoComeUtente"), "segnaHwinfoAperto(p, chiesto, tempcpu.Processo{})") {
		t.Error("apriHwinfoComeUtente: deve registrare l'avvio")
	}
	if !strings.Contains(g5funzione(t, a, "riapriCopiaDopoPulsante"), "avviaHwinfoMeglio(dest)") {
		t.Error("riapriCopiaDopoPulsante: deve aprire con avviaHwinfoMeglio (registra il processo)")
	}
	if !strings.Contains(g5funzione(t, a, "hwinfoDiTasso"), "a.Acceso(accesi)") {
		t.Error("hwinfoDiTasso: tempcpu.ApertoDaTasso.Acceso")
	}
	// nessun altro modo di aprire HWiNFO: avviaDirettoHwinfo solo da avviaHwinfoMeglio, openUser di HWiNFO
	// solo da apriHwinfoComeUtente
	for _, f := range []string{"hwinfo_admin_windows.go", "hwinfo_auto_windows.go", "sensori_avvio_windows.go", "hwinfo_ini_windows.go", "hwinfo_firma_windows.go", "telecomando_windows.go"} {
		s := g5leggi(t, f)
		if n := strings.Count(s, "avviaDirettoHwinfo(p)"); f == "hwinfo_admin_windows.go" && n != 1 || f != "hwinfo_admin_windows.go" && n != 0 {
			t.Errorf("%s: avviaDirettoHwinfo chiamato fuori da avviaHwinfoMeglio", f)
		}
	}
	for _, f := range []string{"hwinfo_auto_windows.go", "sensori_avvio_windows.go", "hwinfo_ini_windows.go"} {
		if regexp.MustCompile(`openUser\(`).MatchString(g5leggi(t, f)) {
			t.Errorf("%s: HWiNFO aperto con openUser senza registrare il processo", f)
		}
	}
	g := g5funzione(t, g5leggi(t, "hwinfo_auto_windows.go"), "giroHwinfoAuto")
	if !strings.Contains(g, "if q, ok := hwinfoDiTasso(); ok {") || !strings.Contains(g, "c.DiTasso, c.PartitoDiTasso, prima = true, q.Creato, q.Percorso") {
		t.Error("giroHwinfoAuto: deve dire al Guardiano se l'HWiNFO acceso è di Tasso (G7-01)")
	}
	if strings.Index(g, "aggiornaHwinfoAperto()") > strings.Index(g, "if !hwinfoAutoAcceso()") {
		t.Error("giroHwinfoAuto: il ricordo si aggiorna anche con l'interruttore spento")
	}
}

// G7-04: le ore salvate nel futuro valgono come adesso e si salvano corrette.
// Giro 8: games_more.go non si controlla più sul testo (il testo c'era, ma la correzione non funzionava):
// lo prova TestG8CopertineFutureNellaMappa / TestG8CopertineFutureDalFile, sulla mappa coverCache.
func TestG7DateFutureFratelli(t *testing.T) {
	for f, w := range map[string]string{
		"ecoupdate.go":      "promemoria.EcoTentata(t, m.SHA256, time.Now(), ecoRiprova)",
		"gamingcmd.go":      "promemoria.OraNonFutura(t, time.Now())",
		"gpudriver.go":      "promemoria.UnixNonFutura(st.Mark, time.Now())",
		"ottimizza_giro.go": "promemoria.OraNonFutura(fatto, time.Now())",
	} {
		if !strings.Contains(g5leggi(t, f), w) {
			t.Errorf("%s: manca %q", f, w)
		}
	}
	if strings.Contains(g5leggi(t, "ecoupdate.go"), "time.Since(time.Unix(n, 0)) < ecoRiprova") {
		t.Error("ecoupdate.go: resta il controllo vecchio")
	}
}
