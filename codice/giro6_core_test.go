//go:build windows

package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"tasso/telecomando"
)

// 270, 274, 266: la pagina di un filtro di rete non è la risposta del servizio.
func TestGiro6PaginaDiRete(t *testing.T) {
	for ct, attesa := range map[string]bool{"text/html; charset=utf-8": true, "Text/HTML": true, "application/json": false, "": false, "application/octet-stream": false} {
		if g := rispostaPagina(&http.Response{Header: http.Header{"Content-Type": {ct}}}); g != attesa {
			t.Errorf("%q: %v", ct, g)
		}
	}
	if !rigaPwned.MatchString(strings.Repeat("0A", 17)+"F:12") || rigaPwned.MatchString("<p>orario: 12</p>") || rigaPwned.MatchString("") {
		t.Error("righe del servizio delle password")
	}
}

// 272: il com'era di HWiNFO rovinato si riprende dalla copia; senza copia si dice che è rovinato.
func TestGiro6ComEraHWiNFO(t *testing.T) {
	preparaApp(t)
	f := hwIniComEraFile()
	scrivi := func(p, s string) {
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	buono := `{"c:\\x\\hwinfo64.exe":{"SensorsOnly":"10"}}`
	scrivi(f, "{rot")
	scrivi(f+".bak", buono)
	if m, ok := caricaIniComEraOk(); !ok || len(m) != 1 {
		t.Errorf("dalla copia: %v %v", m, ok)
	}
	_ = os.Remove(f)
	if m, ok := caricaIniComEraOk(); !ok || len(m) != 1 {
		t.Errorf("senza il file, dalla copia: %v %v", m, ok)
	}
	_ = os.Remove(f + ".bak")
	if m, ok := caricaIniComEraOk(); !ok || len(m) != 0 {
		t.Errorf("niente da rimettere: %v %v", m, ok)
	}
	scrivi(f, "{rot")
	if m := rimettiHWiNFOMsgs(); len(m) != 1 || !strings.Contains(m[0], "rovinato") {
		t.Errorf("messaggio: %v", m)
	}
	if m := rimettiHWiNFOMsgs(); len(m) != 0 {
		t.Errorf("la seconda volta non c'è più niente: %v", m)
	}
}

// 294: rimessa la 3.3.4 e poi di nuovo la 3.3.5, valgono i telefoni più nuovi (solo se la chiave è mia).
func TestGiro8TelefoniRitorno(t *testing.T) {
	da, a := t.TempDir(), t.TempDir()
	ora := time.Now()
	metti := func(d, n, s string, quando time.Time) {
		p := filepath.Join(d, n)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(p, quando, quando)
	}
	leggi := func(n string) string { b, _ := os.ReadFile(filepath.Join(a, n)); return string(b) }
	chiave := protectString(strings.Repeat("A", 43))
	prepara := func(k string, quando time.Time) {
		metti(a, telDepAcceso, "1", ora.Add(-time.Hour))
		metti(a, telDepElenco, "vecchi", ora.Add(-time.Hour))
		metti(da, telDepAcceso, "0", quando)
		metti(da, telDepElenco, "nuovi", quando)
		metti(da, telDepChiave, k, quando)
	}
	if !telecomando.ChiaveValida(unprotectString(chiave)) {
		t.Skip("formato della chiave cambiato")
	}
	prepara("non mia", ora)
	if err := telSpostaVecchi(da, a); err != nil || leggi(telDepElenco) != "vecchi" {
		t.Error("chiave di un altro account: non si tocca", err, leggi(telDepElenco))
	}
	prepara(chiave, ora.Add(-2*time.Hour))
	if err := telSpostaVecchi(da, a); err != nil || leggi(telDepElenco) != "vecchi" {
		t.Error("file più vecchi: non si toccano", err)
	}
	prepara(chiave, ora)
	if err := telSpostaVecchi(da, a); err != nil || leggi(telDepElenco) != "nuovi" || leggi(telDepAcceso) != "0" {
		t.Error("valgono i più nuovi", err, leggi(telDepElenco), leggi(telDepAcceso))
	}
}

// 292: mentre l'aggiornamento aspetta chi scrive, solo il messaggio di "Scrivici" parte, e si aspetta che finisca.
func TestGiro8InvioDuranteAttesa(t *testing.T) {
	defer func() { updating.Store(false); pagScrivendo.Store(false) }()
	updating.Store(true)
	pagScrivendo.Store(true)
	fine := make(chan bool)
	resta := 600
	go func() { aspettaChiScrive(&resta); close(fine) }()
	for i := 0; i < 50 && !aggAspettaChiScrive.Load(); i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if async("drivers", func() {}) != "busy" {
		t.Error("gli altri lavori aspettano")
	}
	var mandato atomic.Bool
	if async("feedback", func() { pagScrivendo.Store(false); time.Sleep(2500 * time.Millisecond); mandato.Store(true) }) != "ok" {
		t.Fatal("il messaggio deve partire")
	}
	<-fine
	if !mandato.Load() {
		t.Error("non ha aspettato la fine dell'invio")
	}
	if async("feedback", func() {}) != "busy" {
		t.Error("finita l'attesa non parte più niente")
	}
}

// 267, 268: PowerShell che finisce zitto si dice; con un messaggio no.
func TestGiro6PSZitto(t *testing.T) {
	t.Setenv("SystemRoot", t.TempDir()) // niente PowerShell: finisce senza dire niente o con il suo errore
	var m []string
	_, detto := runPSDetto("exit", nil, 1e9*20, func(s string) { m = append(m, s) })
	if len(m) == 0 || (!detto && m[0] != msgFermatoZitto) {
		t.Errorf("messaggi %v, detto %v", m, detto)
	}
}

// 296: "Cambia PIN" con il file rovinato a portachiavi aperto: valgono le voci in memoria.
func TestGiro9CambiaPINFileRovinato(t *testing.T) {
	preparaApp(t)
	t.Cleanup(func() { vaultLock() })
	vaultLock()
	if r := vaultCreate("1234"); r != "ok" {
		t.Fatal(r)
	}
	for _, n := range []string{"uno", "due", "tre"} {
		voce335(t, vaultEntry{Site: n, Pw: n})
	}
	if err := os.WriteFile(vaultPath(), []byte("rovinato"), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := vaultChangePIN("1234", "5678"); r != "ok" {
		t.Fatal(r)
	}
	if len(vaultItems) != 3 {
		t.Errorf("in memoria %d voci, attese 3", len(vaultItems))
	}
	vaultMu.Lock()
	items, _, _, msg, _ := checkPIN("5678")
	vaultMu.Unlock()
	if msg != "" || len(items) != 3 {
		t.Errorf("sul disco %d voci, attese 3 (%s)", len(items), msg)
	}
}

// 297: dopo una domanda il secondo "Compila" non è un doppio clic.
func TestGiro9CompilaDopoLaDomanda(t *testing.T) {
	if vtDoppio("x") || !vtDoppio("x") {
		t.Error("il doppio clic va scartato")
	}
	vtDoppioScorda()
	if vtDoppio("x") {
		t.Error("dopo la domanda deve compilare")
	}
}
