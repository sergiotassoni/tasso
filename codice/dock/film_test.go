package dock

import (
	"strings"
	"testing"
)

func TestServizioFilm(t *testing.T) {
	casi := []struct {
		app, titolo, artista string
		finestre             []string
		want                 string
	}{
		{"4DF9E0F8.Netflix_mcm4njqhnhss8!Netflix.App", "Stranger Things", "", nil, "Netflix"},
		{"AmazonVideo.PrimeVideo_pwbj9vvecjh7j!App", "The Boys", "", nil, "Prime Video"},
		{"Disney.37853FC22B2CE_6rarf9sa4v8jt!App", "Loki", "", nil, "Disney+"},
		{"CBSInteractive.ParamountPlus!App", "Yellowstone", "", nil, "Paramount+"},
		{"Chrome", "Netflix", "", nil, "Netflix"},
		{"msedge.exe", "Il trono di spade", "Disney+", nil, "Disney+"},
		{"Chrome", "Reacher", "", []string{"Prime Video: Reacher - Google Chrome"}, "Prime Video"},
		{"firefox.exe", "Halo", "", []string{"Paramount+ | Halo — Mozilla Firefox"}, "Paramount+"},
		// musica: mai film
		{"Spotify.exe", "Netflix and chill", "Artista", nil, ""},
		{"Chrome", "Bohemian Rhapsody", "Queen", []string{"Netflix - Google Chrome", "Bohemian Rhapsody - YouTube - Google Chrome"}, ""},
		{"Chrome", "", "", []string{"Netflix - Google Chrome"}, ""},
		{"AmazonMobileLLC.AmazonMusic!App", "Song", "Band", nil, ""},
		// correzioni-5 (island-A ⚪): un video di YouTube che parla di Netflix non è un film di Netflix
		{"Chrome", "Le novità Netflix di dicembre", "Canale Cinema", nil, ""},
		{"Chrome", "Le novità Netflix di dicembre", "", []string{"Le novità Netflix di dicembre - YouTube - Google Chrome"}, ""},
		{"Chrome", "Stranger Things", "", []string{"Stranger Things | Netflix - Google Chrome"}, "Netflix"},
		{"msedge.exe", "Stranger Things | Netflix", "", nil, "Netflix"},
	}
	for _, c := range casi {
		if g := ServizioFilm(c.app, c.titolo, c.artista, c.finestre); g != c.want {
			t.Errorf("%q %q %q: %q, voglio %q", c.app, c.titolo, c.artista, g, c.want)
		}
	}
}

func TestFilmDaFinestra(t *testing.T) {
	casi := []struct{ exe, titolo, serv, nome string }{
		{"chrome.exe", "Stranger Things | Netflix - Google Chrome", "Netflix", "Stranger Things"},
		{"chrome.exe", "Netflix - Google Chrome", "Netflix", ""},
		{"chrome.exe", "Prime Video: The Boys - Google Chrome", "Prime Video", "The Boys"},
		{"chrome.exe", "Disney+ | Loki - Google Chrome", "Disney+", "Loki"},
		{"msedge.exe", "Guarda Loki | Disney+ e altre 3 pagine - Personale - Microsoft Edge", "Disney+", "Loki"},
		{"msedge.exe", "Netflix and 2 more pages - Microsoft Edge", "Netflix", ""},
		{"firefox.exe", "Paramount+ | Halo — Mozilla Firefox", "Paramount+", "Halo"},
		{"chrome.exe", "Amazon.it: Prime Video: Reacher - Google Chrome", "Prime Video", "Reacher"},
		{"chrome.exe", "Stranger Things: Stagione 4 | Netflix - Google Chrome", "Netflix", "Stranger Things: Stagione 4"},
		{"chrome.exe", "Netflix Italia - Guarda serie TV online, guarda film online - Google Chrome", "Netflix", ""},
		{"brave.exe", "Home | Prime Video - Brave", "Prime Video", ""},
		{"opera.exe", "Netflix - Opera", "Netflix", ""},
		{"applicationframehost.exe", "Netflix", "Netflix", ""},
		{"wwahost.exe", "Netflix", "Netflix", ""},
		{"applicationframehost.exe", "Disney+", "Disney+", ""},
		// non sono film
		{"chrome.exe", "Netflix and chill - YouTube - Google Chrome", "", ""},
		{"chrome.exe", "Le migliori serie Netflix del 2026 - Google Chrome", "", ""},
		{"applicationframehost.exe", "Impostazioni", "", ""},
		{"notepad.exe", "Netflix - Blocco note", "", ""},
		{"chrome.exe", "", "", ""},
	}
	for _, c := range casi {
		s, n := FilmDaFinestra(c.exe, c.titolo)
		if s != c.serv || n != c.nome {
			t.Errorf("%q %q: %q %q, voglio %q %q", c.exe, c.titolo, s, n, c.serv, c.nome)
		}
	}
}

func TestFilmDalleFinestre(t *testing.T) {
	nf := FinestraFilm{Exe: "chrome.exe", Titolo: "Netflix - Google Chrome"}
	nfD := FinestraFilm{Exe: "chrome.exe", Titolo: "Stranger Things | Netflix - Google Chrome", Davanti: true}
	yt := FinestraFilm{Exe: "chrome.exe", Titolo: "Bohemian Rhapsody - YouTube - Google Chrome"}
	app := FinestraFilm{Exe: "ApplicationFrameHost.exe", Titolo: "Netflix"}
	pv := FinestraFilm{Exe: "msedge.exe", Titolo: "Prime Video: The Boys - Microsoft Edge"}
	casi := []struct {
		nome                        string
		app, titolo, artista, stato string
		ff                          []FinestraFilm
		serv, tit                   string
	}{
		{"nessuna sessione, Netflix nel browser", "", "", "", "", []FinestraFilm{nf}, "Netflix", ""},
		{"nessuna sessione, prima quella davanti", "", "", "", "", []FinestraFilm{pv, nfD}, "Netflix", "Stranger Things"},
		{"nessuna sessione, app dello Store", "", "", "", "", []FinestraFilm{app}, "Netflix", ""},
		{"sessione di Chrome col titolo della puntata", "Chrome", "Capitolo uno", "", "Playing", []FinestraFilm{nf}, "Netflix", "Capitolo uno"},
		{"sessione di Chrome vuota (titolo assente)", "Chrome", "", "", "Playing", []FinestraFilm{nf}, "Netflix", ""},
		{"sessione di Edge, Prime Video", "MSEdge", "The Boys", "", "Playing", []FinestraFilm{pv}, "Prime Video", "The Boys"},
		{"Spotify in pausa e Netflix aperto", "Spotify.exe", "Canzone", "Band", "Paused", []FinestraFilm{nf}, "Netflix", ""},
		// non sono film
		{"YouTube suona con Netflix accanto", "Chrome", "Bohemian Rhapsody", "Queen", "Playing", []FinestraFilm{nf, yt}, "", ""},
		{"Spotify suona con Netflix aperto", "Spotify.exe", "Canzone", "Band", "Playing", []FinestraFilm{nf}, "", ""},
		{"Chrome suona, Netflix solo in Edge", "Chrome", "Video", "", "Playing", []FinestraFilm{pv}, "", ""},
		{"niente finestre", "", "", "", "", nil, "", ""},
		{"Netflix ridotto a icona, nessuna sessione", "", "", "", "", []FinestraFilm{{Exe: "chrome.exe", Titolo: "Netflix - Google Chrome", Ridotta: true}}, "", ""},
		{"Netflix ridotto a icona, Chrome suona la puntata", "Chrome", "Capitolo uno", "", "Playing", []FinestraFilm{{Exe: "chrome.exe", Titolo: "Netflix - Google Chrome", Ridotta: true}}, "Netflix", "Capitolo uno"},
	}
	for _, c := range casi {
		s, n := FilmDalleFinestre(c.app, c.titolo, c.artista, c.stato, c.ff)
		if s != c.serv || n != c.tit {
			t.Errorf("%s: %q %q, voglio %q %q", c.nome, s, n, c.serv, c.tit)
		}
	}
}

// Collaudo 3.3.2 D2: lettere che cambiano lunghezza in minuscolo ("Ⱥ" più lunga, "İ" e "K" Kelvin
// diverse) nel titolo di una finestra del browser: niente panic e taglio giusto.
func TestFilmDaFinestraLettereStrane(t *testing.T) {
	casi := []struct{ exe, titolo, serv, nome string }{
		{"chrome.exe", "Netflix | " + strings.Repeat("Ⱥ", 20) + " - Google Chrome", "Netflix", strings.Repeat("Ⱥ", 20)},
		{"chrome.exe", strings.Repeat("Ⱦ", 40) + " | Netflix - Google Chrome", "Netflix", strings.Repeat("Ⱦ", 40)},
		{"chrome.exe", "İstanbul | Netflix - Google Chrome", "Netflix", "İstanbul"},
		{"chrome.exe", "KKK | Disney+ - GOOGLE CHROME", "Disney+", "KKK"},
		{"msedge.exe", "Netflix | İİİİİİİİİİİİİİİİİİİİ - Microsoft Edge", "Netflix", "İİİİİİİİİİİİİİİİİİİİ"},
		{"chrome.exe", strings.Repeat("Ⱥ", 30) + " - Google Chrome", "", ""},
		{"chrome.exe", strings.Repeat("İ", 30), "", ""},
	}
	for _, c := range casi {
		s, n := FilmDaFinestra(c.exe, c.titolo)
		if s != c.serv || n != c.nome {
			t.Errorf("%q %q: %q %q, voglio %q %q", c.exe, c.titolo, s, n, c.serv, c.nome)
		}
	}
	// e nessun panic con nessuna lettera dopo la coda del browser
	for _, r := range []rune{'Ⱥ', 'Ⱦ', 'İ', 'ı', 'K', 'Ω', 'ẞ', 'ſ', 'Σ'} {
		for k := 0; k < 40; k += 7 {
			FilmDaFinestra("chrome.exe", "Netflix | "+strings.Repeat(string(r), k)+" - Google Chrome")
			_ = pezziTitolo(strings.Repeat(string(r), k) + " — Mozilla Firefox")
		}
	}
}

// 3.3.5: Edge mette il nome del profilo e un carattere invisibile.
func TestV335FilmEdge(t *testing.T) {
	for titolo, vuoi := range map[string]string{
		"Netflix - Personale - Microsoft\u200b Edge":                    "Netflix",
		"Netflix - Profilo 1 - Microsoft\u200b Edge":                    "Netflix",
		"Netflix e altre 3 pagine - Personale - Microsoft\u200b Edge":   "Netflix",
		"Netflix - Microsoft Edge":                                      "Netflix",
		"Netflix - Wikipedia - Personale - Microsoft\u200b Edge":        "",
		"Netflix - Wikipedia - Microsoft Edge":                          "",
		"netflix - Cerca con Google - Personale - Microsoft\u200b Edge": "",
	} {
		if s, _ := FilmDaFinestra("msedge.exe", titolo); s != vuoi {
			t.Errorf("%q: %q", titolo, s)
		}
	}
	if s, n := FilmDaFinestra("msedge.exe", "Prime Video: The Boys - Personale - Microsoft\u200b Edge"); s != "Prime Video" || n != "The Boys" {
		t.Error(s, n)
	}
}
