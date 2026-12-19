package dock

import "testing"

// G2-N4: il nome del servizio per primo, seguito da un trattino e da un altro sito, non è un film.
func TestLottoDFilmFalsi(t *testing.T) {
	falsi := []string{
		"netflix - Cerca con Google - Google Chrome",
		"Netflix - Wikipedia - Personale - Microsoft Edge",
		"Disney+ - Wikipedia - Google Chrome",
		"Netflix - Posta in arrivo - Gmail - Google Chrome",
	}
	for _, f := range falsi {
		if s, n := FilmDaFinestra("chrome.exe", f); s != "" {
			t.Errorf("%q: film %q %q, doveva essere niente", f, s, n)
		}
	}
	if s, n := FilmDaFinestra("chrome.exe", "Disney+ | Loki - Google Chrome"); s == "" || n == "" {
		t.Errorf("Disney+ | Loki: %q %q", s, n)
	}
	if s, _ := FilmDaFinestra("chrome.exe", "Stranger Things | Netflix - Google Chrome"); s == "" {
		t.Error("Stranger Things | Netflix non riconosciuto")
	}
}

// G1-N7: le parole corte valgono solo intere.
func TestLottoDParoleCorte(t *testing.T) {
	casi := []struct{ nome, aumid, titolo, id string }{
		{"Patriot Viper RGB", "", "", "altro"},
		{"SignalRGB", "", "", "altro"},
		{"Knowledge Base", "kb.app", "WhatsApp: ciao", "altro"},
		{"Riot Client", "", "", "riot"},
		{"Signal", "", "", "signal"},
		{"Microsoft Teams", "MSTeams_8wekyb3d8bbwe!MSTeams", "", "teams"},
		{"Steam", "", "", "steam"},
		{"Google Chrome", "Chrome", "WhatsApp Web", "whatsapp"},
		{"Microsoft Edge", "MSEdge", "WhatsApp", "whatsapp"},
		{"Brave", "BraveSoftware.Brave", "Discord", "discord"},
	}
	for _, c := range casi {
		if a := Riconosci(c.nome, c.aumid, c.titolo); a.ID != c.id {
			t.Errorf("Riconosci(%q, %q, %q) = %s, voglio %s", c.nome, c.aumid, c.titolo, a.ID, c.id)
		}
	}
}
