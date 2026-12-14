package main

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

// Giro 8 (G8-01): la correzione G7-04 delle copertine non funzionava ("h.When, coverCache[k], cambiata =
// w, h, true": in Go il lato destro si calcola prima, quindi nella mappa tornava la data futura). Il
// test del giro 7 cercava solo il testo nel file e passava lo stesso: questi guardano la MAPPA.

func TestG8CopertineFutureNellaMappa(t *testing.T) {
	adesso := time.Unix(1_800_000_000, 0)
	m := map[string]coverHit{
		"futura":       {App: "", When: adesso.Unix() + 999},
		"futuraConApp": {App: "570", When: adesso.Unix() + 86400*365},
		"passata":      {App: "730", When: adesso.Unix() - 100},
		"zero":         {App: "", When: 0},
		"appStrana":    {App: "abc", When: adesso.Unix() - 1},
		"#570":         {Hdr: "https://x/h.jpg", When: adesso.Unix() + 5},
	}
	if !sistemaCopertineFuture(m, adesso) {
		t.Fatal("con date nel futuro deve dire che la mappa è cambiata (copertine.json da riscrivere)")
	}
	for _, k := range []string{"futura", "futuraConApp", "#570"} {
		if got := m[k].When; got != adesso.Unix() {
			t.Errorf("%s: nella mappa When=%d, atteso adesso=%d (la data futura è rimasta)", k, got, adesso.Unix())
		}
	}
	if m["futuraConApp"].App != "570" || m["#570"].Hdr != "https://x/h.jpg" {
		t.Error("gli altri campi della voce devono restare uguali")
	}
	if m["passata"].When != adesso.Unix()-100 || m["zero"].When != 0 {
		t.Error("le date nel passato (o non salvate) non si toccano")
	}
	if _, c := m["appStrana"]; c {
		t.Error("una voce con un codice Steam non numerico va tolta")
	}
	// seconda volta: niente più da correggere
	if sistemaCopertineFuture(m, adesso) {
		t.Error("dopo la correzione non deve trovare altro da cambiare")
	}
	if sistemaCopertineFuture(map[string]coverHit{"a": {App: "1", When: adesso.Unix()}}, adesso) {
		t.Error("una data uguale ad adesso non è futura")
	}
}

// Dal file: loadCoverCache legge copertine.json con una data futura, la mappa coverCache ha la data
// corretta e il file viene riscritto con la data corretta.
func TestG8CopertineFutureDalFile(t *testing.T) {
	coverMu.Lock()
	defer coverMu.Unlock()
	vecchioDir, vecchia := appDir, coverCache
	appDir = t.TempDir()
	t.Cleanup(func() { appDir, coverCache = vecchioDir, vecchia })
	futuro := time.Now().Add(400 * 24 * time.Hour).Unix()
	b, _ := json.Marshal(map[string]coverHit{"giocononcè": {When: futuro}, "#10": {Hdr: "h", When: futuro}})
	if err := os.WriteFile(coverCacheFile(), b, 0o644); err != nil {
		t.Fatal(err)
	}
	coverCache = nil
	prima := time.Now().Unix()
	loadCoverCache()
	dopo := time.Now().Unix()
	for _, k := range []string{"giocononcè", "#10"} {
		if w := coverCache[k].When; w < prima || w > dopo {
			t.Errorf("coverCache[%q].When = %d, atteso adesso (%d..%d), non il futuro %d", k, w, prima, dopo, futuro)
		}
	}
	var salvata map[string]coverHit
	if b, err := os.ReadFile(coverCacheFile()); err != nil || json.Unmarshal(b, &salvata) != nil {
		t.Fatalf("copertine.json non si rilegge: %v", err)
	}
	for k, h := range salvata {
		if h.When > dopo {
			t.Errorf("copertine.json: %q ha ancora la data futura %d", k, h.When)
		}
	}
}

// Giro 8 (test sul testo convertito): sistemaDateFuture (G6-05) si controllava cercando i nomi dei campi
// nel sorgente. Qui si guardano i campi veri delle impostazioni.
func TestG8SistemaDateFuture(t *testing.T) {
	oggi := time.Date(2026, 12, 11, 10, 0, 0, 0, time.Local)
	futura, passata := "2027-03-01", "2026-01-05"
	s := Settings{CaffeUltimo: futura, VotoUltimo: futura, InstallDal: futura, NovitaPatchDal: futura, NovitaDal: futura, VotoVersione: "3.3.1"}
	if !sistemaDateFuture(&s, oggi, false) {
		t.Fatal("con 5 date future deve dire che c'è da correggere")
	}
	if s.CaffeUltimo != futura || s.NovitaDal != futura {
		t.Fatal("con scrivi=false non deve cambiare niente (serve solo a sapere se salvare)")
	}
	if !sistemaDateFuture(&s, oggi, true) {
		t.Fatal("scrivi=true: deve correggere")
	}
	for nome, v := range map[string]string{"CaffeUltimo": s.CaffeUltimo, "VotoUltimo": s.VotoUltimo, "InstallDal": s.InstallDal, "NovitaPatchDal": s.NovitaPatchDal, "NovitaDal": s.NovitaDal} {
		if v != "2026-12-11" {
			t.Errorf("%s = %q, atteso oggi 2026-12-11", nome, v)
		}
	}
	if s.VotoVersione != "3.3.1" {
		t.Error("gli altri campi non si toccano")
	}
	if sistemaDateFuture(&s, oggi, true) {
		t.Error("dopo la correzione non c'è altro da cambiare")
	}
	p := Settings{CaffeUltimo: passata, VotoUltimo: "", InstallDal: "rovinata", NovitaPatchDal: "2026-12-11", NovitaDal: passata}
	if sistemaDateFuture(&p, oggi, true) || p.CaffeUltimo != passata || p.InstallDal != "rovinata" || p.NovitaPatchDal != "2026-12-11" {
		t.Errorf("date passate, di oggi, vuote o rovinate non si toccano: %+v", p)
	}
}
