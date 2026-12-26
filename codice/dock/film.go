package dock

import (
	"regexp"
	"strings"

	"tasso/maiuscole"
)

// 3.3.2 (isola "Film e serie"): quando quello che suona (i controlli multimediali di Windows) è un
// film o una serie di Netflix, Prime Video, Disney+ o Paramount+, l'isola lo mostra come la musica
// (titolo e servizio, con il colore del servizio) ma senza l'avviso "nuovo brano".

// servizioFilm: un servizio e le parole che lo riconoscono nel nome dell'app (AUMID) e nei testi.
type servizioFilm struct {
	nome  string
	app   []string // nel nome dell'app (Microsoft Store o exe)
	testo []string // nel titolo della scheda o nei dati che il browser passa a Windows
}

var serviziFilm = []servizioFilm{
	{"Netflix", []string{"netflix"}, []string{"netflix"}},
	{"Prime Video", []string{"primevideo", "amazonvideo"}, []string{"prime video", "primevideo"}},
	{"Disney+", []string{"disney"}, []string{"disney+", "disneyplus", "disney plus"}},
	{"Paramount+", []string{"paramount"}, []string{"paramount+", "paramountplus", "paramount plus"}},
}

// ServizioFilm: il servizio di film e serie che sta suonando, "" se è musica o altro.
// app = l'app che suona (AUMID o exe), titolo e artista = quello che dice Windows, finestre = i
// titoli delle finestre dei browser (la scheda attiva), per Netflix e gli altri aperti nel browser
// quando il sito passa a Windows solo il nome del film. Una finestra conta solo se nel suo titolo
// c'è anche il titolo che suona (una scheda di Netflix aperta mentre YouTube suona non è un film).
func ServizioFilm(app, titolo, artista string, finestre []string) string {
	a := strings.ToLower(app)
	if !isBrowser(a) {
		for _, s := range serviziFilm {
			for _, p := range s.app {
				if strings.Contains(a, p) {
					return s.nome
				}
			}
		}
		return ""
	}
	// correzioni-5 (island-A ⚪): nel browser il nome del servizio deve essere un pezzo intero del titolo o
	// dell'artista ("Netflix", "Stranger Things | Netflix"), come in FilmDaFinestra: un video di YouTube
	// "Le novità Netflix di dicembre" non è un film di Netflix.
	if n := servizioEsatto(titolo); n != "" {
		return n
	}
	if n := servizioEsatto(artista); n != "" {
		return n
	}
	t := strings.ToLower(strings.TrimSpace(titolo))
	if t == "" {
		return ""
	}
	for _, f := range finestre {
		if !strings.Contains(strings.ToLower(f), t) {
			continue
		}
		if n := servizioEsatto(f); n != "" {
			return n
		}
	}
	return ""
}

// servizioEsatto: il servizio se il suo nome è un pezzo intero del testo ("" se no).
func servizioEsatto(testo string) string {
	for _, x := range pezziTitolo(testo) {
		if n := nomiEsatti[strings.ToLower(x)]; n != "" {
			return n
		}
	}
	return ""
}

// ------------------------------------------------------------------ film dal titolo delle finestre

// 3.3.2 (fix Netflix nel browser): con Netflix (e spesso Prime Video) in Chrome o Edge Windows può
// non avere nessuna sessione multimediale (video protetto), oppure una con il solo titolo della
// puntata e l'app "Chrome": il nome del servizio non c'è. Allora si guarda il titolo delle finestre
// visibili (non ridotte a icona) dei browser e delle app dello Store.

// FinestraFilm: una finestra visibile, non ridotta a icona e non nascosta da Windows.
type FinestraFilm struct {
	Exe     string // nome del programma, per esempio "chrome.exe" o "applicationframehost.exe"
	Titolo  string // titolo della finestra (per i browser: la scheda attiva)
	Davanti bool   // è la finestra in primo piano
	Ridotta bool   // ridotta a icona: conta solo per la sessione del browser che suona o è in pausa
}

// nomiEsatti: come si chiama il servizio quando è un pezzo intero del titolo ("Stranger Things |
// Netflix", "Prime Video: The Boys", "Guarda Loki | Disney+").
var nomiEsatti = map[string]string{
	"netflix": "Netflix", "netflix italia": "Netflix", "netflix.com": "Netflix",
	"prime video": "Prime Video", "amazon prime video": "Prime Video", "primevideo": "Prime Video",
	"primevideo.com": "Prime Video", "prime video italia": "Prime Video",
	"disney+": "Disney+", "disney plus": "Disney+", "disneyplus": "Disney+", "disney+ italia": "Disney+",
	"disneyplus.com": "Disney+",
	"paramount+":     "Paramount+", "paramount plus": "Paramount+", "paramountplus": "Paramount+",
	"paramount+ italia": "Paramount+", "paramountplus.com": "Paramount+",
}

// i nomi che Edge dà ai profili (un nome scelto da te non si riconosce: "Netflix - Wikipedia" non è Netflix)
var profiloEdge = regexp.MustCompile(`(?i)^(personale|personal|personnel|perfil personal|persönlich|privat|lavoro|work|trabajo|professionnel|arbeit|geschäftlich|(profilo|profile|perfil|profil|profil) \d+)$`)

// la coda che i browser aggiungono al titolo della scheda
var codeBrowser = []string{" - google chrome", " - microsoft edge", " — mozilla firefox", " - mozilla firefox",
	" - brave", " - opera", " - vivaldi"}

// "Netflix e altre 3 pagine" (Edge con più schede), "Netflix and 2 more pages"
var reAltrePagine = regexp.MustCompile(`(?i)\s+(e altre \d+ pagine|e un'altra pagina|e un’altra pagina|and \d+ more pages?)$`)

// separatori tra i pezzi del titolo (i due punti solo dopo il nome del sito: "Prime Video: The Boys")
var reSeparatori = regexp.MustCompile(`\s+[|\-–—·]\s+`)

// parole che non sono il titolo del film
var nonTitolo = map[string]bool{"home": true, "home page": true, "guarda": true, "watch": true, "sfoglia": true,
	"browse": true, "amazon.it": true, "amazon.com": true, "film": true, "serie tv": true, "serie": true,
	"la mia lista": true, "my list": true, "chi sta guardando?": true, "who's watching?": true}

// TitoloHaServizio: nel titolo c'è il nome di un servizio (controllo veloce, prima di chiedere a
// Windows di che programma è la finestra).
func TitoloHaServizio(titolo string) bool {
	t := strings.ToLower(titolo)
	for _, s := range serviziFilm {
		for _, p := range s.testo {
			if strings.Contains(t, p) {
				return true
			}
		}
	}
	return false
}

// pezziTitolo: il titolo senza la coda del browser, diviso nei suoi pezzi.
func pezziTitolo(titolo string) []string {
	// 3.3.5: Edge scrive "Netflix - Personale - Microsoft\u200b Edge": un carattere invisibile e il nome del profilo
	t := strings.TrimSpace(strings.ReplaceAll(titolo, "\u200b", ""))
	if i, _ := maiuscole.UltimoIndice(t, " - microsoft edge"); i >= 0 {
		t = t[:i]
		if j := strings.LastIndex(t, " - "); j > 0 && nomiEsatti[strings.ToLower(strings.TrimSpace(reAltrePagine.ReplaceAllString(t[:j], "")))] != "" && profiloEdge.MatchString(t[j+3:]) {
			t = t[:j]
		}
	}
	// indici cercati sul testo vero, non su quello in minuscolo: alcune lettere ("Ⱥ", "K" Kelvin)
	// cambiano lunghezza in minuscolo e il taglio andava fuori (collaudo 3.3.2, D2)
	for _, c := range codeBrowser {
		if i, _ := maiuscole.UltimoIndice(t, c); i >= 0 {
			t = t[:i]
		}
	}
	var out []string
	for _, p := range reSeparatori.Split(t, -1) {
		p = strings.TrimSpace(reAltrePagine.ReplaceAllString(strings.TrimSpace(p), ""))
		for {
			sx, dx, ok := strings.Cut(p, ": ")
			l := strings.ToLower(strings.TrimSpace(sx))
			if !ok || (nomiEsatti[l] == "" && l != "amazon.it" && l != "amazon.com") {
				break
			}
			out = append(out, strings.TrimSpace(sx))
			p = strings.TrimSpace(dx)
		}
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// pulisciNome: "Guarda The Boys" -> "The Boys"; "" se è una parola del sito e non un titolo.
func pulisciNome(n string) string {
	n = strings.TrimSpace(n)
	for _, pre := range []string{"Guarda ", "guarda ", "Watch ", "watch "} {
		n = strings.TrimPrefix(n, pre)
	}
	l := strings.ToLower(n)
	// "serie TV online, guarda film online": la frase della pagina iniziale, non un titolo
	if nonTitolo[l] || nomiEsatti[l] != "" || strings.Contains(l, " online") || len([]rune(n)) > 120 {
		return ""
	}
	return n
}

// FilmDaFinestra: il servizio dal titolo di una finestra, e il titolo del film o della serie se c'è
// ("" se no). exe = il programma della finestra. Vale per i browser (anche le app installate dal
// browser) e per le app dello Store (ApplicationFrameHost o WWAHost con titolo "Netflix").
// Una pagina di YouTube che parla di Netflix non conta: il nome del servizio deve essere un pezzo
// intero del titolo.
func FilmDaFinestra(exe, titolo string) (servizio, nome string) {
	e := strings.ToLower(exe)
	if strings.TrimSpace(titolo) == "" {
		return "", ""
	}
	switch {
	case isBrowser(e):
		p := pezziTitolo(titolo)
		for i, x := range p {
			s := nomiEsatti[strings.ToLower(x)]
			if s == "" {
				continue
			}
			// G2: "netflix - Cerca con Google", "Netflix - Wikipedia": il nome del servizio per primo, poi un
			// trattino e un altro sito. I servizi veri scrivono "Servizio | Titolo" o "Servizio: Titolo".
			if i == 0 && len(p) > 1 && pulisciNome(p[1]) != "" && !dopoBarraODuePunti(titolo, x) {
				continue
			}
			if i > 0 { // "Stranger Things | Netflix"
				nome = pulisciNome(p[i-1])
			}
			if nome == "" && i+1 < len(p) { // "Prime Video: The Boys", "Disney+ | Loki"
				nome = pulisciNome(p[i+1])
			}
			return s, nome
		}
	case strings.Contains(e, "applicationframehost") || strings.Contains(e, "wwahost"):
		if s := nomiEsatti[strings.ToLower(strings.TrimSpace(titolo))]; s != "" {
			return s, ""
		}
	default: // l'app del servizio con un suo programma (netflix.exe...)
		for _, s := range serviziFilm {
			for _, a := range s.app {
				if strings.Contains(e, a) {
					return s.nome, ""
				}
			}
		}
	}
	return "", ""
}

// FamigliaBrowser: chrome, msedge, firefox... ("" se non è un browser). Unisce l'app della sessione
// ("Chrome", "MSEdge", "308046B0AF4A39CB" = Firefox) e il programma della finestra ("chrome.exe").
func FamigliaBrowser(s string) string {
	s = strings.ToLower(s)
	if strings.Contains(s, "308046b0af4a39cb") {
		return "firefox"
	}
	for _, b := range []string{"msedge", "chrome", "firefox", "opera", "brave", "vivaldi"} {
		if strings.Contains(s, b) {
			return b
		}
	}
	if strings.Contains(s, "edge") {
		return "msedge"
	}
	return ""
}

// FilmDalleFinestre: il film secondo le finestre, quando i dati della sessione multimediale non
// bastano. app, titolo, artista, stato = la sessione di Windows ("" se non c'è).
//   - Nessuna sessione, o ferma, o in pausa e non di un browser: conta una finestra visibile e non
//     ridotta a icona di un servizio (prima quella in primo piano). Il titolo è quello della
//     finestra, se c'è.
//   - Sessione di un browser che suona: conta una finestra di quel browser col servizio, ma non se
//     un'altra finestra del browser mostra il titolo che suona (YouTube con Netflix aperto accanto).
//   - Sessione di un'altra app che suona (Spotify...): mai film.
func FilmDalleFinestre(app, titolo, artista, stato string, ff []FinestraFilm) (servizio, nome string) {
	fam := FamigliaBrowser(app)
	attiva := titolo != "" && stato == "Playing"
	if attiva && fam == "" {
		return "", ""
	}
	t := strings.ToLower(strings.TrimSpace(titolo))
	if fam != "" && t != "" { // anche in pausa: YouTube fermo in un'altra finestra non diventa Netflix
		for _, f := range ff {
			if FamigliaBrowser(f.Exe) != fam {
				continue
			}
			if s, _ := FilmDaFinestra(f.Exe, f.Titolo); s == "" && strings.Contains(strings.ToLower(f.Titolo), t) {
				return "", "" // quello che suona è in un'altra scheda (YouTube, Twitch...)
			}
		}
	}
	for giro := 0; giro < 2; giro++ { // prima la finestra in primo piano, poi le altre visibili
		for _, f := range ff {
			if f.Davanti != (giro == 0) {
				continue
			}
			stesso := fam != "" && FamigliaBrowser(f.Exe) == fam
			if attiva && !stesso {
				continue
			}
			if f.Ridotta && !(stesso && titolo != "") {
				continue // Netflix ridotto a icona senza una sessione del browser: non si guarda
			}
			if s, n := FilmDaFinestra(f.Exe, f.Titolo); s != "" {
				if titolo != "" && stesso {
					n = titolo // il titolo che il browser passa a Windows è il più preciso
				}
				return s, n
			}
		}
	}
	return "", ""
}

// dopoBarraODuePunti: nel titolo, subito dopo il nome del servizio, c'è " | " o ": ".
func dopoBarraODuePunti(titolo, servizio string) bool {
	i := strings.Index(titolo, servizio)
	if i < 0 {
		return false
	}
	resto := strings.TrimLeft(titolo[i+len(servizio):], " ")
	return strings.HasPrefix(resto, "|") || strings.HasPrefix(resto, ":")
}
