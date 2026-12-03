package main

import (
	"testing"
	"time"
)

// c19: lo stesso numero di byte come nella pagina (toFixed: metà verso l'alto), in ogni lingua.
func TestFmtBytesComeLaPagina(t *testing.T) {
	setMu.Lock()
	vecchia := settings.Lang
	setMu.Unlock()
	t.Cleanup(func() { setMu.Lock(); settings.Lang = vecchia; setMu.Unlock() })
	casi := []struct {
		lang  string
		b     int64
		vuole string
	}{
		{"it", 2415919104, "2,3 GB"}, // 2,25 GB esatti: prima "2,2 GB" nel registro e "2,3 GB" nella finestra
		{"en", 2415919104, "2.3 GB"},
		{"fr", 2415919104, "2,3 Go"},
		{"it", 1536, "2 KB"},
		{"it", 500, "< 1 KB"},
		{"it", 1073741824 * 1023, "1023,0 GB"},
	}
	for _, c := range casi {
		setMu.Lock()
		settings.Lang = c.lang
		setMu.Unlock()
		if got := fmtBytes(c.b); got != c.vuole {
			t.Errorf("%s fmtBytes(%d) = %q, voglio %q", c.lang, c.b, got, c.vuole)
		}
	}
}

func TestFmtDurata(t *testing.T) {
	for d, vuole := range map[time.Duration]string{
		40 * time.Second:  "40 s",
		125 * time.Second: "2 min 5 s",
		2 * time.Minute:   "2 min",
		time.Hour + 2*time.Minute + 5*time.Second: "1 h 2 min",
		time.Hour: "1 h",
	} {
		if got := fmtDurata(d); got != vuole {
			t.Errorf("fmtDurata(%v) = %q, voglio %q", d, got, vuole)
		}
	}
}

// c29: la temperatura della CPU resta accesa una volta sola per chi arriva da prima della 3.3 e la
// vedeva nel pannellino o nel report di Discord; mai per chi è già alla 3.3 o non l'aveva scelta.
func TestTempCPUDaTenere(t *testing.T) {
	casi := []struct {
		s     Settings
		vuole bool
	}{
		{Settings{NovitaVer: "3.2", OverlayOn: true, OverlayItems: []string{"cpu", "cputemp"}}, true},
		{Settings{NovitaVer: "", DiscordOn: true}, true},
		{Settings{NovitaVer: "3.2", OverlayOn: true, OverlayItems: []string{"cpu"}}, false},
		{Settings{NovitaVer: "3.2", OverlayOn: false, OverlayItems: []string{"cputemp"}}, false},
		{Settings{NovitaVer: "3.3", DiscordOn: true}, false},
		{Settings{NovitaVer: "3.2", DiscordOn: true, TempCPUSi: true}, false},
	}
	for i, c := range casi {
		if got := tempCPUDaTenere(&c.s); got != c.vuole {
			t.Errorf("caso %d: tempCPUDaTenere = %v, voglio %v", i, got, c.vuole)
		}
	}
}
