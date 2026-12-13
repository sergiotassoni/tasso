package telecomando

// 3.3.2 (Sergio: "il telefono come telecomando per Netflix, Disney+..."): la modalità TV della
// pagina del telefono. Qui le regole che non dipendono da Windows (con i test):
//   - i pulsanti di riproduzione sono azioni in un elenco chiuso (AzioniTV), senza argomenti;
//   - "Apri" manda solo l'identificatore di un servizio (es. "netflix"): l'indirizzo, l'app e il
//     resto stanno qui sotto, fissi nel codice. Qualunque altro valore: 400.
//   - RiconosciServizio: quale di questi servizi sta suonando (per il quadratino colorato in alto).

import (
	"strings"
	"unicode/utf8"
)

// AzioniTV: i pulsanti della modalità TV (il volume usa volSu, volGiu e muto, come in Comandi).
var AzioniTV = map[string]bool{
	"tvPlay":     true, // play/pausa (tasto multimediale)
	"tvIndietro": true, // indietro di 10 secondi (freccia sinistra; J su YouTube)
	"tvAvanti":   true, // avanti di 10 secondi (freccia destra; L su YouTube)
	"tvPrec":     true, // episodio o brano precedente (tasto multimediale)
	"tvSucc":     true, // episodio o brano successivo (tasto multimediale)
	"tvPieno":    true, // schermo intero (F)
	"tvEsc":      true, // Esc
}

// Servizio: un servizio che "Apri" sa aprire sul PC.
type Servizio struct {
	ID    string   // quello che manda il telefono
	Nome  string   // da mostrare
	URL   string   // sito ufficiale (https), nel browser predefinito, se l'app non c'è
	App   []string // famiglie di pacchetti del Microsoft Store (nome_editore): l'app si apre solo se è installata
	Exe   string   // programma classico in %APPDATA% (solo Spotify), aperto solo se il file c'è
	segni []string // parole che lo riconoscono (app che suona, nome del servizio, titolo della finestra)
}

// Servizi: l'elenco fisso, nell'ordine dei pulsanti della pagina.
var Servizi = []Servizio{
	{ID: "netflix", Nome: "Netflix", URL: "https://www.netflix.com/", App: []string{"4DF9E0F8.Netflix_mcm4njqhnhss8"}, segni: []string{"netflix"}},
	{ID: "primevideo", Nome: "Prime Video", URL: "https://www.primevideo.com/", App: []string{"AmazonVideo.PrimeVideo_pwbj9vvecjh7j"}, segni: []string{"prime video", "primevideo", "amazonvideo"}},
	{ID: "disneyplus", Nome: "Disney+", URL: "https://www.disneyplus.com/", App: []string{"Disney.37853FC22B2CE_6rarf9sa4v8jt"}, segni: []string{"disney+", "disneyplus", "disney plus", "disney.37853fc22b2ce"}},
	{ID: "paramountplus", Nome: "Paramount+", URL: "https://www.paramountplus.com/", segni: []string{"paramount+", "paramountplus", "paramount plus"}},
	{ID: "youtube", Nome: "YouTube", URL: "https://www.youtube.com/", segni: []string{"youtube"}},
	{ID: "raiplay", Nome: "RaiPlay", URL: "https://www.raiplay.it/", segni: []string{"raiplay"}},
	{ID: "mediaset", Nome: "Mediaset Infinity", URL: "https://mediasetinfinity.mediaset.it/", segni: []string{"mediaset infinity", "mediasetinfinity"}},
	{ID: "dazn", Nome: "DAZN", URL: "https://www.dazn.com/", segni: []string{"dazn"}},
	{ID: "spotify", Nome: "Spotify", URL: "https://open.spotify.com/", App: []string{"SpotifyAB.SpotifyMusic_zpdnekdrzrea0"}, Exe: `Spotify\Spotify.exe`, segni: []string{"spotify"}},
}

// ServizioDa: il servizio con quell'identificatore (solo quelli dell'elenco fisso).
func ServizioDa(id string) (Servizio, bool) {
	for _, s := range Servizi {
		if s.ID == id {
			return s, true
		}
	}
	return Servizio{}, false
}

// azioneValida: nome nell'elenco chiuso e argomento giusto per quel nome.
func azioneValida(nome, arg string) bool {
	switch {
	case len(arg) > 64:
		return false
	case nome == "spegni" || nome == "riavvia":
		return arg == "conferma"
	case nome == "apri":
		_, ok := ServizioDa(arg)
		return ok
	case AzioniTV[nome]:
		return arg == ""
	}
	return AzioniAmmesse[nome]
}

// RiconosciServizio: l'identificatore del servizio che suona ("" se non è uno dell'elenco).
// app = l'app che suona per Windows (AUMID o exe), da = il nome già riconosciuto da Tasso (es.
// "Netflix" per i film nel browser, "Spotify"), titolo = quello che suona, finestre = i titoli delle
// finestre dei browser: una conta solo se dentro c'è anche il titolo che suona.
func RiconosciServizio(app, da, titolo string, finestre []string) string {
	cerca := func(t string) string {
		t = strings.ToLower(t)
		if t == "" {
			return ""
		}
		for _, s := range Servizi {
			for _, p := range s.segni {
				if strings.Contains(t, p) {
					return s.ID
				}
			}
		}
		return ""
	}
	if id := cerca(app); id != "" {
		return id
	}
	if id := cerca(da); id != "" {
		return id
	}
	t := strings.ToLower(strings.TrimSpace(titolo))
	if !TitoloBastaPerFinestra(t) { // B-11 (fratello): un titolo corto o generico non sceglie la finestra
		return ""
	}
	for _, f := range finestre {
		if strings.Contains(strings.ToLower(f), t) {
			if id := cerca(f); id != "" {
				return id
			}
		}
	}
	return ""
}

// MinTitoloFinestra (collaudo 3.3.2, B-11): un titolo di quello che suona più corto di così non basta
// da solo per scegliere la finestra a cui mandare i tasti TV (con "A" o "Live" si poteva prendere
// un'altra finestra di Chrome, per esempio una mail aperta).
const MinTitoloFinestra = 5

// titoliGenerici: titoli che compaiono in tante pagine: da soli non dicono quale finestra.
var titoliGenerici = map[string]bool{"home": true, "live": true, "video": true, "watch": true, "player": true,
	"youtube": true, "music": true, "musica": true, "radio": true, "podcast": true, "untitled": true, "senza titolo": true}

// TitoloBastaPerFinestra: il titolo di quello che suona è abbastanza lungo e preciso per scegliere
// da solo la finestra che lo contiene.
func TitoloBastaPerFinestra(titolo string) bool {
	t := strings.ToLower(strings.TrimSpace(titolo))
	return utf8.RuneCountInString(t) >= MinTitoloFinestra && !titoliGenerici[t]
}
