package main

import (
	"testing"
	"time"
)

// Giro 9 (G9-03): una risposta "non trovata" con la data nel futuro (orologio avanti quando è stata
// salvata e poi rimesso giusto con Tasso aperto) non deve valere "già nota": la copertina si richiede.

func TestG9RispostaRecente(t *testing.T) {
	adesso := time.Unix(1_800_000_000, 0)
	casi := []struct {
		nome string
		when int64
		vale bool
	}{
		{"adesso", adesso.Unix(), true},
		{"un'ora fa", adesso.Unix() - 3600, true},
		{"6 giorni fa", adesso.Unix() - 6*86400, true},
		{"7 giorni fa", adesso.Unix() - 7*86400, false},
		{"un anno fa", adesso.Unix() - 365*86400, false},
		{"tra un secondo", adesso.Unix() + 1, false},
		{"tra un anno", adesso.Unix() + 365*86400, false},
		{"zero", 0, false},
	}
	for _, c := range casi {
		if got := rispostaRecente(c.when, adesso); got != c.vale {
			t.Errorf("%s: rispostaRecente=%v, atteso %v", c.nome, got, c.vale)
		}
	}
}

// Comportamento: con Tasso aperto (coverCache già in memoria, quindi sistemaCopertineFuture non gira)
// una voce "non trovata" con data futura per cachedCover e cachedHeader è "da chiedere".
func TestG9CopertineFutureATassoAperto(t *testing.T) {
	coverMu.Lock()
	vecchioDir, vecchia := appDir, coverCache
	appDir = t.TempDir()
	futuro := time.Now().Add(365 * 24 * time.Hour).Unix()
	coverCache = map[string]coverHit{
		normTitle("Gioco Futuro"):  {When: futuro},
		normTitle("Gioco Recente"): {When: time.Now().Add(-time.Hour).Unix()},
		normTitle("Gioco Trovato"): {App: "570", When: futuro},
		"#10":                      {When: futuro},
		"#20":                      {When: time.Now().Add(-time.Hour).Unix()},
		"#30":                      {Hdr: "https://x/h.jpg", When: futuro},
	}
	coverMu.Unlock()
	t.Cleanup(func() {
		coverMu.Lock()
		appDir, coverCache = vecchioDir, vecchia
		coverMu.Unlock()
	})
	if _, known := cachedCover("Gioco Futuro"); known {
		t.Error("cachedCover: una risposta 'non trovata' con data futura vale ancora 'già nota'")
	}
	if _, known := cachedCover("Gioco Recente"); !known {
		t.Error("cachedCover: una risposta di un'ora fa deve valere")
	}
	if app, known := cachedCover("Gioco Trovato"); !known || app != "570" {
		t.Errorf("cachedCover: una copertina trovata resta (app=%q known=%v)", app, known)
	}
	if _, known := cachedHeader("10"); known {
		t.Error("cachedHeader: una risposta 'non trovata' con data futura vale ancora 'già nota'")
	}
	if _, known := cachedHeader("20"); !known {
		t.Error("cachedHeader: una risposta di un'ora fa deve valere")
	}
	if h, known := cachedHeader("30"); !known || h != "https://x/h.jpg" {
		t.Errorf("cachedHeader: un'immagine trovata resta (h=%q known=%v)", h, known)
	}
}
