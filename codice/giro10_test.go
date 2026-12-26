package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"

	"tasso/ottimizza"
)

// conSettings: le impostazioni di prima tornano alla fine del test.
func conSettings(t *testing.T, f func(s *Settings)) {
	t.Helper()
	setMu.Lock()
	prima := settings
	f(&settings)
	setMu.Unlock()
	t.Cleanup(func() { setMu.Lock(); settings = prima; setMu.Unlock() })
}

// 301: i fumetti non si spengono mentre una modalità cambia, né se la modalità è già una per giocare.
func TestGiro10NotificheEModalita(t *testing.T) {
	appPrima := appDir
	appDir = t.TempDir()
	v0, ok0 := regDword(registry.CURRENT_USER, chiaveToastOtt, "ToastEnabled")
	defer func() {
		if ok0 {
			_ = setDword(registry.CURRENT_USER, chiaveToastOtt, "ToastEnabled", v0)
		} else {
			regDel(registry.CURRENT_USER, chiaveToastOtt, "ToastEnabled")
		}
		appDir = appPrima
	}()
	conSettings(t, func(s *Settings) { s.OttNotifGioco, s.Paused, s.Mode = true, false, "normale" })
	_ = setDword(registry.CURRENT_USER, chiaveToastOtt, "ToastEnabled", 1)
	accesi := func() bool {
		v, _ := regDword(registry.CURRENT_USER, chiaveToastOtt, "ToastEnabled")
		return v == 1 && !notificheInPausaOtt()
	}
	modeMu.Lock()
	ottNotificheInizio()
	modeMu.Unlock()
	if !accesi() {
		t.Error("spenti mentre la modalità cambia")
	}
	setMu.Lock()
	settings.Mode = "gaming"
	setMu.Unlock()
	ottNotificheInizio()
	if !accesi() {
		t.Error("spenti con la modalità Gaming già messa")
	}
	setMu.Lock()
	settings.Mode = "normale"
	setMu.Unlock()
	ottNotificheInizio()
	if accesi() {
		t.Error("in Normale con un gioco devono spegnersi")
	}
	ottNotificheFine()
	if !accesi() {
		t.Error("a fine partita devono tornare")
	}
	time.Sleep(300 * time.Millisecond) // le goroutine di rimettiAlProssimoAccesso
}

// 302: una pulizia ferma "Riavvia"; la lettura della salute e il test di velocità no.
func TestGiro10RiavviaOccupato(t *testing.T) {
	metti := func(k string, v bool) { busyMu.Lock(); busy[k] = v; busyMu.Unlock() }
	for k, vuole := range map[string]bool{"health": false, "speed": false, "drivers": true, "restore": true} {
		metti(k, true)
		if occupatoPerRiavviare() != vuole {
			t.Errorf("%s: %v", k, !vuole)
		}
		metti(k, false)
	}
	if occupatoPerRiavviare() {
		t.Error("senza lavori si può riavviare")
	}
}

// 303: la pulizia programmata vale solo se Tasso e lei sono accesi adesso.
func TestGiro10PulizieVolute(t *testing.T) {
	conSettings(t, func(s *Settings) { s.Weekly, s.Paused = true, false })
	if !pulizieVolute() {
		t.Error("accesa")
	}
	setMu.Lock()
	settings.Paused = true
	setMu.Unlock()
	if pulizieVolute() {
		t.Error("Tasso spento")
	}
}

// 305: se settings.json non si salva, "Spegni Tasso" lo dice e resta acceso.
func TestGiro10SpegniNonSalvato(t *testing.T) {
	appPrima := appDir
	appDir = t.TempDir()
	defer func() { appDir = appPrima }()
	conSettings(t, func(s *Settings) { s.Paused, s.Weekly, s.Autostart = false, true, true })
	if !updateSettings(func(*Settings) {}) {
		t.Fatal("non salva")
	}
	ff, _ := filepath.Glob(filepath.Join(appDir, "settings.json"))
	if len(ff) != 1 {
		t.Skip("settings.json non è in appDir")
	}
	libera := tieniChiuso(t, ff[0])
	r := setPaused(true)
	setMu.Lock()
	s := settings
	setMu.Unlock()
	libera()
	if strings.HasPrefix(r, "ok") || s.Paused || !s.Weekly || !s.Autostart {
		t.Error("non salvato:", r, s.Paused, s.Weekly, s.Autostart)
	}
}

// 309: un file occupato a metà del ritorno alla 3.3.5: la volta dopo si finisce.
func TestGiro10RitornoAMeta(t *testing.T) {
	da, a := t.TempDir(), t.TempDir()
	ora := time.Now()
	metti := func(d, n, s string, quando time.Time) {
		p := filepath.Join(d, n)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(p, quando, quando)
	}
	chiave := protectString(strings.Repeat("A", 43))
	metti(a, telDepAcceso, "1", ora.Add(-time.Hour))
	metti(a, telDepChiave, "vecchia", ora.Add(-time.Hour))
	for n, s := range map[string]string{telDepAcceso: "0", telDepElenco: "nuovi", telDepRicollega: "r", telDepChiave: chiave} {
		metti(da, n, s, ora)
	}
	for _, occupato := range []string{telDepRicollega, telDepAcceso} {
		libera := tieniChiuso(t, filepath.Join(da, occupato))
		if telSpostaVecchi(da, a) == nil {
			t.Error("occupato:", occupato)
		}
		libera()
	}
	if err := telSpostaVecchi(da, a); err != nil {
		t.Fatal(err)
	}
	for n, s := range map[string]string{telDepAcceso: "0", telDepElenco: "nuovi", telDepRicollega: "r", telDepChiave: chiave} {
		if b, _ := os.ReadFile(filepath.Join(a, n)); string(b) != s {
			t.Error(n, "non è quello nuovo")
		}
	}
	if vv, _ := os.ReadDir(da); len(vv) != 0 {
		t.Error("di là non deve restare niente")
	}
}

// 310: la pagina che legge bene durante un giro non toglie il segno "file occupato".
func TestGiro10PaginaNonToglieIlSegno(t *testing.T) {
	appPrima := appDir
	appDir = t.TempDir()
	defer func() { appDir = appPrima; ottNonLetto.Store(false); ottRovinato.Store(false) }()
	ottNonLetto.Store(true)
	_ = caricaOttCon(false)
	if err := salvaOtt(&ottimizza.Stato{Versione: ottimizza.VersioneStato}); err != errOttNonLetto {
		t.Fatal("salvato sopra un file non letto:", err)
	}
}
