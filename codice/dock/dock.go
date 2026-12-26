// Package dock: la parte di Tasso Dock (la barra laterale) che non dipende da Windows, con i test
// che girano anche su Linux: impostazioni con i valori di base e i limiti, colori delle app per gli
// avvisi, posizione e misura della finestra sul bordo dello schermo.
package dock

import (
	"math"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Barra: le scelte di una delle due barre (Gaming e Ufficio sono separate: ognuna ha le sue).
type Barra struct {
	// Trasparenza in percento: 0 = pannello pieno, 80 = quasi invisibile (di più non si legge).
	Trasparenza int `json:"trasparenza"`
	// Tema: "" = lo stesso tema di Tasso in quella modalità, altrimenti il nome di un tema di Tasso.
	Tema string `json:"tema,omitempty"`
	// Lato: "dx" (destra, di base) o "sx" (sinistra). Prima barra: dalla 3.3 isola conta Posto.
	Lato string `json:"lato,omitempty"`
	// Posto: dove sta l'isola sul bordo dello schermo: "su" (in alto al centro, di base), "su-sx",
	// "su-dx", "sx", "dx", "giu", "giu-sx", "giu-dx" (angoli e lati). Vedi Posti.
	Posto string `json:"posto,omitempty"`
	// Colore: il colore dell'isola. "" = nero (di base), il nome di un colore di ColoriIsola o
	// "#rrggbb" scelto da te.
	Colore string `json:"colore,omitempty"`
	// Schermo: 0 = lo schermo principale; 1, 2, 3… = quello schermo nell'ordine di Windows.
	Schermo int `json:"schermo,omitempty"`
	// SchermoNome: il nome di Windows dello schermo scelto (\\.\DISPLAY2). Vince sul numero: se cambia
	// lo schermo principale o se ne stacchi uno, il numero d'ordine cambia, il nome no.
	SchermoNome string `json:"schermoNome,omitempty"`
	// Strumenti: i pezzi del pannello, nell'ordine in cui si vedono (vuoto = quelli di base).
	Strumenti []string `json:"strumenti,omitempty"`
	// Pannelli: i quadrati in basso nell'isola aperta (al massimo 9), nell'ordine in cui si vedono.
	// Vuoto = quelli di base. "mio:<id>" è un pannello creato da te (MieiPannelli).
	Pannelli []string `json:"pannelli,omitempty"`
	// MieiPannelli: i pannelli creati da te, con nome e pezzi scelti (microfono, FPS…).
	MieiPannelli []PannelloMio `json:"mieiPannelli,omitempty"`
	// SoloTasto (solo Gaming): sopra i giochi niente filo sul bordo, la barra si apre solo col tasto.
	SoloTasto bool `json:"soloTasto,omitempty"`
	// SopraFilm (Sergio 5/12): l'isola resta sullo schermo anche sopra film e video a schermo intero
	// (di base sparisce). Gaming e Ufficio hanno ognuna la sua scelta.
	SopraFilm bool `json:"sopraFilm,omitempty"`
	// Grandezza dell'isola aperta: "" o "auto" (si adatta allo schermo), "piccola", "media", "grande",
	// "moltoGrande". Si somma
	// all'ingrandimento di Windows (DPI).
	Grandezza string `json:"grandezza,omitempty"`
	// Chiusa: i valori che si vedono nell'isola chiusa, nell'ordine scelto (al massimo MaxChiusa).
	// Vuoto = quelli di base (ChiusaGaming / ChiusaUfficio). Vedi ValoriChiusa.
	Chiusa []string `json:"chiusa,omitempty"`
}

// I valori che si possono mettere nell'isola chiusa (Sergio, 2 dic: di base 2, al massimo 3).
// Uguali a CHIUSA in dock.html e DOCK_CHIUSA in index.html.
var (
	ValoriChiusa  = []string{"fps", "ping", "gpuTemp", "cpuTemp", "cpu", "gpu", "ram", "disco", "ora", "batteria"}
	ChiusaGaming  = []string{"ping", "gpuTemp"}
	ChiusaUfficio = []string{"ora", "cpu"}
)

// MaxChiusa: quanti valori al massimo nell'isola chiusa.
const MaxChiusa = 3

// ValoreChiusaValido: v è uno dei valori dell'isola chiusa.
func ValoreChiusaValido(v string) bool {
	for _, x := range ValoriChiusa {
		if x == v {
			return true
		}
	}
	return false
}

// ValoriChiusi: i valori da mostrare nell'isola chiusa (quelli scelti, o quelli di base).
func (b Barra) ValoriChiusi(ufficio bool) []string {
	if len(b.Chiusa) > 0 {
		return b.Chiusa
	}
	if ufficio {
		return ChiusaUfficio
	}
	return ChiusaGaming
}

// PannelloMio: un pannello creato da te.
type PannelloMio struct {
	ID    string   `json:"id"`
	Nome  string   `json:"nome"`
	Pezzi []string `json:"pezzi"`
}

// I pannelli pronti dell'isola (i quadrati in basso). I 9 di Gaming e i 9 di Ufficio sono quelli
// di base (si vedono la prima volta); gli altri si accendono dalle impostazioni (Sergio, 1 dic).
var (
	PannelliGaming  = []string{"partita", "boost", "pulizia", "ottimizza", "discord", "whatsapp", "audio", "steam", "energia"}
	PannelliUfficio = []string{"sistema", "azioni", "ottimizza", "riunioni", "agenda", "appunti", "whatsapp", "audio", "energia"}
	AltriGaming     = []string{"musica", "riunioni", "agenda", "appunti", "cattura", "diretta", "widget"}
	AltriUfficio    = []string{"musica", "cattura", "discord", "widget"}
	// i nomi vecchi, salvati prima: Libreria è diventata Steam
	pannelliRinominati = map[string]string{"libreria": "steam", "portatile": "energia"}
	// i pezzi che si possono mettere in un pannello tuo (uguali a PEZZI_MIEI in dock.html)
	pezziMiei = map[string]bool{
		"cattura": true, "stato": true, "live": true, "risorse": true, "micro": true, "uscita": true, "volume": true, "musica": true,
		"boostGrande": true, "puliziaGrande": true, "ottimizzaGrande": true, "azioni": true, "giochi": true, "ore": true,
		"negozi": true, "download": true, "notifiche": true, "statoUfficio": true, "azioniUfficio": true, "agenda": true,
		"pomodoro": true, "promemoria": true, "batteria": true, "ventole": true, "appunti": true, "energia": true, "tempi": true, "libreria": true, "catturaGrande": true, "giochiGrande": true, "eroeMusica": true,
		"w:discord": true, "w:orologio": true, "w:cronometro": true, "w:timer": true, "w:calcolatrice": true, "w:note": true, "w:meteo": true,
	}
)

// MaxPannelli: quanti quadrati ci sono in basso (3 righe da 3).
const MaxPannelli = 9

// MaxMieiPannelli e MaxPezzi: quanti pannelli tuoi e quanti pezzi in ognuno.
const (
	MaxMieiPannelli = 6
	MaxPezzi        = 8
)

// PannelloValido: un pannello pronto (di Gaming o di Ufficio).
func PannelloValido(k string) bool {
	for _, l := range [][]string{PannelliGaming, PannelliUfficio, AltriGaming, AltriUfficio} {
		for _, x := range l {
			if x == k {
				return true
			}
		}
	}
	return false
}

// PezzoValido: un pezzo che si può mettere in un pannello tuo.
func PezzoValido(k string) bool { return pezziMiei[k] }

// PannelliDi: i pannelli da mostrare (quelli scelti, o quelli di base).
func PannelliDi(b Barra, ufficio bool) []string {
	if len(b.Pannelli) > 0 {
		return b.Pannelli
	}
	if ufficio {
		return append([]string(nil), PannelliUfficio...)
	}
	return append([]string(nil), PannelliGaming...)
}

// PezziDi: tutti i pezzi dei pannelli tuoi che si vedono nei quadrati.
func PezziDi(b Barra, ufficio bool) map[string]bool {
	out := map[string]bool{}
	for _, k := range PannelliDi(b, ufficio) {
		if k == "appunti" {
			out["appunti"] = true
		}
		if k == "energia" {
			out["energia"] = true
		}
		if !strings.HasPrefix(k, "mio:") {
			continue
		}
		for _, m := range b.MieiPannelli {
			if "mio:"+m.ID == k {
				for _, p := range m.Pezzi {
					out[p] = true
				}
			}
		}
	}
	return out
}

var idMio = regexp.MustCompile(`^[a-z0-9]{1,12}$`)

// nomeSchermo: com'è fatto il nome di uno schermo in Windows (\\.\DISPLAY1 … \\.\DISPLAY99)
var nomeSchermo = regexp.MustCompile(`^\\\\\.\\DISPLAY[0-9]{1,2}$`)

// idFunzione: il nome di una funzione dell'isola (anche di una versione più nuova).
var idFunzione = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{0,31}$`)

func normalizzaPannelli(b Barra) Barra {
	var miei []PannelloMio
	ids := map[string]bool{}
	for _, m := range b.MieiPannelli {
		if !idMio.MatchString(m.ID) || ids[m.ID] || len(miei) >= MaxMieiPannelli {
			continue
		}
		m.Nome = strings.TrimSpace(m.Nome)
		if r := []rune(m.Nome); len(r) > 24 {
			m.Nome = string(r[:24])
		}
		if m.Nome == "" {
			m.Nome = "Il mio pannello"
		}
		visti := map[string]bool{}
		var pz []string
		for _, p := range m.Pezzi {
			if PezzoValido(p) && !visti[p] && len(pz) < MaxPezzi {
				visti[p] = true
				pz = append(pz, p)
			}
		}
		m.Pezzi = pz
		ids[m.ID] = true
		miei = append(miei, m)
	}
	b.MieiPannelli = miei
	visti := map[string]bool{}
	var pn []string
	for _, k := range b.Pannelli {
		if n, ok := pannelliRinominati[k]; ok {
			k = n
		}
		ok := PannelloValido(k) || (strings.HasPrefix(k, "mio:") && ids[strings.TrimPrefix(k, "mio:")])
		if ok && !visti[k] && len(pn) < MaxPannelli {
			visti[k] = true
			pn = append(pn, k)
		}
	}
	b.Pannelli = pn
	return b
}

// Grandezze: le grandezze dell'isola aperta che si possono scegliere ("" = media).
var Grandezze = []string{"piccola", "media", "grande"}

// Impostazioni: tutto Tasso Dock, salvato dentro le impostazioni di Tasso.
type Impostazioni struct {
	// Nascosta: "Nascondi Tasso Dock" (niente filo, niente pallino; si riapre col tasto o dal menu).
	Nascosta bool `json:"nascosta,omitempty"`
	// Stile: "filo" (filo sottile sul bordo, di base) o "pallino" (pallino tondo che si sposta).
	Stile string `json:"stile,omitempty"`
	// Pallino: lato ("dx"/"sx") e altezza (0 = in alto, 1 = in basso) dove l'hai lasciato.
	PallinoLato string  `json:"pallinoLato,omitempty"`
	PallinoY    float64 `json:"pallinoY,omitempty"`
	Gaming      Barra   `json:"gaming"`
	Ufficio     Barra   `json:"ufficio"`
	// AvvisiSi: Tasso legge gli avvisi di Windows (WhatsApp, Discord…). Di base SPENTO (3.3,
	// antivirus): un programma che legge da solo i messaggi delle altre app agli antivirus sembra
	// un virus. Si accende dalle impostazioni dell'isola; Windows chiede comunque il permesso.
	// (Il vecchio "avvisiNo" salvato non conta più.)
	AvvisiSi bool `json:"avvisiSi,omitempty"`
	// TestoAvvisi: l'isola mostra anche il testo dei messaggi (spento di base: solo chi scrive e
	// l'app). L'isola non è esclusa dalle catture: in diretta o condividendo lo schermo il testo di
	// un messaggio privato si vedrebbe.
	TestoAvvisi bool `json:"testoAvvisi,omitempty"`
	// AppSpente: le app di cui non vuoi vedere gli avvisi nel Dock (id di Colori, es. "whatsapp").
	AppSpente []string `json:"appSpente,omitempty"`
	// Concentrazione: in partita solo chiamate e preferiti, il resto si vede dopo.
	Concentrazione bool `json:"concentrazione,omitempty"`
	// MieApp: i programmi che hai aggiunto tu alla barra (oltre alle app di Tasso), uguali per
	// Gaming e Ufficio. Si aggiungono solo scegliendo il file dalla finestra di Windows.
	MieApp []MiaApp `json:"mieApp,omitempty"`
	// Funzioni: le funzioni in più dell'isola accese o spente (chi manca: FunzioniBase).
	Funzioni map[string]bool `json:"funzioni,omitempty"`
	// Mirino: il mirino sopra i giochi (solo se la funzione "mirino" è accesa).
	Mirino Mirino `json:"mirino"`
	// Foto: cosa fa il tasto Foto dell'isola (vedi Foto).
	Foto Foto `json:"foto"`
	// Profili: per ogni gioco (nome in minuscolo) il colore dell'isola mentre giochi.
	Profili map[string]Profilo `json:"profili,omitempty"`
	// Promemoria: "ricordami alle 15…", compaiono nell'isola all'ora giusta.
	Promemoria []Promemoria `json:"promemoria,omitempty"`
	// Widget: le cose aggiunte col "+" dell'isola (calcolatrice, meteo…), nell'ordine scelto.
	Widget []Widget `json:"widget,omitempty"`
	// TassoTolti: i Tasso tolti dalla fila dell'isola (solo "zip", "pdf", "studio").
	TassoTolti []string `json:"tassoTolti,omitempty"`
	// Note: il testo del widget "Note" (solo sul PC, nel file delle impostazioni).
	Note string `json:"note,omitempty"`
	// LivelloPulizia: il livello che parte col tasto Pulisci dell'isola (1 Classica … 5 Eccezionale).
	// 0 = di base: LivelloPuliziaBase (3, Media).
	LivelloPulizia int `json:"livelloPulizia,omitempty"`
}

// Widget: un pezzo aggiunto col "+". Tipo: uno di TipiWidget. Per il meteo la città scelta.
type Widget struct {
	Tipo  string  `json:"tipo"`
	Citta string  `json:"citta,omitempty"`
	Lat   float64 `json:"lat,omitempty"`
	Lon   float64 `json:"lon,omitempty"`
}

// TipiWidget: quello che si può aggiungere col "+".
var TipiWidget = []string{"calcolatrice", "meteo", "orologio", "note", "cronometro", "timer", "discord"}

// MaxWidget: al massimo, se no il pannello diventa lunghissimo.
const MaxWidget = 6

// Mirino: forma ("croce", "punto", "cerchio", "croce-punto"), colore #rrggbb e grandezza in pixel.
type Mirino struct {
	Forma  string `json:"forma,omitempty"`
	Colore string `json:"colore,omitempty"`
	Misura int    `json:"misura,omitempty"`
}

// Profilo di un gioco: il colore dell'isola mentre quel gioco è aperto ("" = quello di sempre).
// Il Boost automatico per gioco c'è già nella libreria di Tasso (memoria del gioco).
type Profilo struct {
	Colore string `json:"colore,omitempty"`
}

// Promemoria: testo e ora (unix).
type Promemoria struct {
	ID    int64  `json:"id"`
	Testo string `json:"testo"`
	Ora   int64  `json:"ora"`
	// Riprova: già scattato ma nessuno l'ha potuto mostrare; si riprova a quest'ora (unix).
	Riprova int64 `json:"riprova,omitempty"`
}

// ChiaveProfilo: la chiave del "Colore per gioco" di un gioco (nome senza spazi ai lati, in
// minuscolo, al massimo 80 lettere). La stessa regola è in ui/dock.html (chiaveGioco).
func ChiaveProfilo(nome string) string {
	k := strings.ToLower(strings.TrimSpace(nome))
	if r := []rune(k); len(r) > 80 {
		k = string(r[:80])
	}
	return k
}

// Scade: quando deve comparire (l'ora scelta, o quella del nuovo tentativo).
func (p Promemoria) Scade() int64 {
	if p.Riprova > p.Ora {
		return p.Riprova
	}
	return p.Ora
}

// FunzioniBase: le funzioni in più e se sono accese di base. Il mirino è spento: alcuni giochi
// competitivi non lo vogliono. Sconti e agenda sono spenti di base (3.3, antivirus): leggono
// l'account Steam e il calendario di Outlook, e agli antivirus questo sembra un furto di dati se
// l'utente non l'ha chiesto. Anche i giochi gratis e le offerte di Steam e GOG sono spenti di base
// (Sergio, 2 dic): l'isola non chiede niente ai negozi finché non li accendi con un tocco.
// Anche "appunti" (tenere gli ultimi testi copiati) è spenta di base (squadra 6): il pannello Appunti
// fra i quadrati da solo non legge niente, serve il tocco su "Tieni i testi copiati".
// Si accendono con un tocco dalle impostazioni dell'isola (o da Tasso Island).
var FunzioniBase = map[string]bool{
	"tassoVivo": true, // Sergio 5/12: il Tasso dell'isola chiusa cambia faccia (si spegne nelle impostazioni)
	"caldo":     true, "ping": true, "riepilogo": true, "pausa": true, "clip": true, "mirino": false,
	"gratis": false, "sconti": false, "download": true,
	"agenda": false, "micCam": true, "riunione": true, "batteria": true, "appunti": false,
	"feste": true, // 3.3.2: "Feste del Tasso", faccia o accessorio nei giorni di festa (solo grafica: acceso di base)
}

// Fa: la funzione k è accesa.
func (im Impostazioni) Fa(k string) bool {
	if _, nota := FunzioniBase[k]; !nota {
		return false // una funzione che questa versione non ha (vedi Normalizza) non è mai accesa
	}
	if v, ok := im.Funzioni[k]; ok {
		return v
	}
	return FunzioniBase[k]
}

// FormeMirino: le forme del mirino.
var FormeMirino = []string{"croce", "croce-punto", "punto", "cerchio"}

// MaxPromemoria: oltre non servono (e il file resta piccolo).
const MaxPromemoria = 20

// LivelloPuliziaBase: Media, la pulizia consigliata da Tasso (circa 8 minuti).
const LivelloPuliziaBase = 3

// MiaApp: un programma aggiunto alla barra: il nome da mostrare e il file (.exe, .lnk o .url).
type MiaApp struct {
	Nome     string `json:"nome"`
	Percorso string `json:"percorso"`
}

// Foto: il tasto Foto dell'isola. Prende: "tutto" (lo schermo dove sta l'isola, di base) o "zona"
// (la scegli col mouse, con lo strumento di cattura di Windows). Fa: "entrambi" (copia negli appunti
// e salva in Immagini\Screenshot, di base), "copia" o "salva". Con "zona" Windows la copia sempre.
type Foto struct {
	Prende string `json:"prende,omitempty"`
	Fa     string `json:"fa,omitempty"`
}

func normalizzaFoto(f Foto) Foto {
	if f.Prende != "zona" {
		f.Prende = "tutto"
	}
	if f.Fa != "copia" && f.Fa != "salva" {
		f.Fa = "entrambi"
	}
	return f
}

// PostiIsola: nella fila dell'isola, oltre a Tasso Gaming e Tasso Ufficio (sempre presenti),
// ci sono 6 posti: Tasso Zip, Tasso PDF e Tasso Studio (se installati e non tolti) e le tue app.
// Togliendo un Tasso dall'isola il suo posto si libera per un'altra app.
const PostiIsola = 6

// MaxMieApp: quante app tue si conservano al massimo (le versioni vecchie ne permettevano 8: dopo
// l'aggiornamento non se ne perde nessuna). Se ne aggiungono di nuove solo finché c'è posto nella
// fila (PostiPerMie); quelle che non ci stanno restano salvate e la pagina dice che sono fuori.
const MaxMieApp = 8

// TassoTogliibili: i Tasso che si possono togliere dalla fila (Gaming e Ufficio restano sempre).
var TassoTogliibili = []string{"zip", "pdf", "studio"}

// PostiPerMie: quante app tue ci stanno adesso. installato dice se quel Tasso c'è sul PC.
func PostiPerMie(im Impostazioni, installato func(id string) bool) int {
	n := PostiIsola
	for _, id := range TassoTogliibili {
		if installato(id) && !TassoTolto(im, id) {
			n--
		}
	}
	return n
}

// TassoTolto: true se hai tolto quel Tasso dalla fila dell'isola.
func TassoTolto(im Impostazioni, id string) bool {
	for _, x := range im.TassoTolti {
		if x == id {
			return true
		}
	}
	return false
}

// Le tue app possono essere anche cartelle e siti: Percorso è allora la cartella o l'indirizzo
// (sempre https:// o http://). Un sito si apre nel browser di sempre, una cartella in Esplora file.

// SitiPronti: i siti che si aggiungono con un tocco (posta e ricerca).
var SitiPronti = map[string]MiaApp{
	"gmail":   {Nome: "Gmail", Percorso: "https://mail.google.com/"},
	"outlook": {Nome: "Outlook", Percorso: "https://outlook.office.com/mail/"},
	"proton":  {Nome: "Proton Mail", Percorso: "https://mail.proton.me/"},
	"google":  {Nome: "Google", Percorso: "https://www.google.com/"},
	"luna":    {Nome: "Amazon Luna", Percorso: "https://luna.amazon.com/"}, // giochi in cloud: si gioca dal browser
}

// ESito: il percorso è un indirizzo web.
func ESito(p string) bool {
	l := strings.ToLower(strings.TrimSpace(p))
	return strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "http://")
}

// SitoValido: l'indirizzo scritto dall'utente, sistemato (senza "https://" lo aggiunge). ok =
// false se non è un sito: solo http e https, con un nome di dominio, senza spazi né virgolette.
func SitoValido(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 500 || strings.ContainsAny(s, " \t\r\n\"<>`") {
		return "", false
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil {
		return "", false
	}
	h := u.Hostname()
	if h == "" || (!strings.Contains(h, ".") && h != "localhost") || strings.HasPrefix(h, ".") || strings.HasSuffix(h, ".") {
		return "", false
	}
	if u.Path == "" {
		u.Path = "/"
	}
	return u.String(), true
}

// DiscordCanale: per il link di un canale di Discord (quello di "Copia link":
// https://discord.com/channels/<server>/<canale>) dà l'indirizzo che apre l'app di Discord
// direttamente lì (discord://-/channels/...). false se non è un link di un canale.
func DiscordCanale(s string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return "", false
	}
	switch strings.ToLower(u.Hostname()) {
	case "discord.com", "www.discord.com", "ptb.discord.com", "canary.discord.com", "discordapp.com", "www.discordapp.com":
	default:
		return "", false
	}
	p := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(p) < 3 || len(p) > 4 || p[0] != "channels" {
		return "", false
	}
	for i, x := range p[1:] {
		if i == 0 && x == "@me" { // messaggi diretti
			continue
		}
		if x == "" || len(x) > 25 {
			return "", false
		}
		for _, c := range x {
			if c < '0' || c > '9' {
				return "", false
			}
		}
	}
	return "discord://-/" + strings.Join(p, "/"), true
}

// NomeDaSito: "https://www.repubblica.it/x" -> "repubblica.it".
func NomeDaSito(s string) string {
	u, err := url.Parse(s)
	if err != nil {
		return s
	}
	return strings.TrimPrefix(u.Hostname(), "www.")
}

// Gli strumenti che si possono mettere nel pannello. I primi sono quelli di Gaming, poi quelli
// di Ufficio: "Pezzi dell'Ufficio anche in Gaming" vuol dire mettere questi nella barra Gaming.
var (
	StrumentiGaming = []string{"stato", "live", "velocizza", "azioni", "profilo", "download", "volume", "uscita", "giochi", "ore", "negozi", "avvisi", "musica", "trasparenza", "app"}
	// "appunti" (Testi copiati) non è di base: legge gli appunti, si accende solo se lo scegli
	// (come Win+V).
	StrumentiUfficio = []string{"statoUfficio", "pronto", "azioniUfficio", "agenda", "pomodoro", "micro", "promemoria", "batteria", "volume", "uscita", "avvisi", "musica", "trasparenza", "app"}
	// Tutti gli strumenti esistenti (quelli che si possono aggiungere a una barra o all'altra).
	// "amici" non c'è più finché la funzione non esiste: se è salvato nelle impostazioni di prima,
	// Normalizza lo toglie senza errori.
	tuttiStrumenti = map[string]bool{
		"stato": true, "live": true, "azioni": true, "giochi": true, "ventole": true,
		"statoUfficio": true, "azioniUfficio": true,
		"avvisi": true, "musica": true, "trasparenza": true, "app": true,
		"profilo": true, "pronto": true, "velocizza": true, "download": true, "volume": true, "uscita": true, "ore": true, "negozi": true,
		"agenda": true, "pomodoro": true, "micro": true, "promemoria": true, "appunti": true, "batteria": true,
	}
)

// StrumentoValido: il nome è uno strumento di Tasso Dock.
func StrumentoValido(s string) bool { return tuttiStrumenti[s] }

// Temi che il Dock conosce (gli stessi di Tasso).
var temi = map[string]bool{
	"tasso": true, "aurora": true, "lava": true, "neon": true, "neonrgb": true, "oro": true, "argento": true,
	"carbonio": true, "belva": true, "ghiaccio": true, "sabbia": true, "ufficio": true, "carta": true,
	"perla": true, "grafite": true, "bosco": true, "prugna": true, "petrolio": true, "tortora": true,
	"ardesia": true, "notte": true, "salvia": true, "lavanda": true, "pista": true, "studio": true,
}

// TemaValido: "" (come Tasso) o un tema di Tasso.
func TemaValido(t string) bool { return t == "" || temi[t] || t == "nero" } // "nero": solo per l'isola

// MaxTrasparenza: oltre non si leggono più i numeri.
const MaxTrasparenza = 80

// Trasparenze di base per chi installa da zero: isola nera piena (Sergio 5/12). Chi aveva la 3.3 resta al 30% (settings.go).
const (
	TrasparenzaGaming  = 0 // Sergio 5/12: di base l'isola è "nero nero nero"; la trasparenza la sceglie chi la vuole
	TrasparenzaUfficio = 0
)

func normalizzaBarra(b Barra, ufficio bool) Barra {
	if b.Trasparenza < 0 {
		b.Trasparenza = 0
	}
	if b.Trasparenza > MaxTrasparenza {
		b.Trasparenza = MaxTrasparenza
	}
	if !TemaValido(b.Tema) {
		b.Tema = ""
	}
	if b.Lato != "sx" {
		b.Lato = "dx"
	}
	if !PostoValido(b.Posto) {
		b.Posto = "su"
	}
	if !ColoreValido(b.Colore) {
		b.Colore = ""
	}
	b.Colore = strings.ToLower(b.Colore)
	if b.Schermo < 0 || b.Schermo > 16 {
		b.Schermo = 0
	}
	if !nomeSchermo.MatchString(b.SchermoNome) {
		b.SchermoNome = ""
	}
	visti := map[string]bool{}
	var st []string
	for _, s := range b.Strumenti {
		if StrumentoValido(s) && !visti[s] && len(st) < 20 {
			visti[s] = true
			st = append(st, s)
		}
	}
	b.Strumenti = st
	b = normalizzaPannelli(b)
	var ch []string
	for _, v := range b.Chiusa {
		if ValoreChiusaValido(v) && len(ch) < MaxChiusa {
			dup := false
			for _, x := range ch {
				dup = dup || x == v
			}
			if !dup {
				ch = append(ch, v)
			}
		}
	}
	b.Chiusa = ch
	switch b.Grandezza {
	case "", "auto", "piccola", "media", "grande", "moltoGrande":
	default:
		b.Grandezza = ""
	}
	if ufficio {
		b.SoloTasto = false // in Ufficio non ci sono giochi
	}
	return b
}

// Normalizza mette i valori di base e corregge quelli fuori dai limiti (file vecchio o rovinato).
// nuove = true quando le impostazioni del Dock non c'erano ancora: trasparenze di base.
func Normalizza(im Impostazioni, nuove bool) Impostazioni {
	if nuove {
		im.Gaming.Trasparenza = TrasparenzaGaming
		im.Ufficio.Trasparenza = TrasparenzaUfficio
	}
	if im.Stile != "pallino" {
		im.Stile = "filo"
	}
	if im.PallinoLato != "sx" {
		im.PallinoLato = "dx"
	}
	if math.IsNaN(im.PallinoY) || im.PallinoY <= 0 || im.PallinoY > 1 {
		im.PallinoY = 0.7
	}
	im.Gaming = normalizzaBarra(im.Gaming, false)
	im.Ufficio = normalizzaBarra(im.Ufficio, true)
	visti := map[string]bool{}
	var sp []string
	for _, a := range im.AppSpente {
		a = strings.ToLower(strings.TrimSpace(a))
		if _, ok := appPerID[a]; ok && !visti[a] {
			visti[a] = true
			sp = append(sp, a)
		}
	}
	sort.Strings(sp)
	im.AppSpente = sp
	im.MieApp = normalizzaMieApp(im.MieApp)
	var tolti []string
	for _, id := range TassoTogliibili {
		if TassoTolto(im, id) {
			tolti = append(tolti, id)
		}
	}
	im.TassoTolti = tolti
	// Le scelte esplicite si salvano tutte, anche quelle uguali al valore di base: se un giorno il
	// valore di base cambia, la tua scelta resta la tua. Le funzioni che questa versione non conosce
	// (scritte da una versione più nuova, prima di tornare indietro) restano salvate ma non contano
	// (Fa): tornando alla versione nuova la tua scelta c'è ancora. Nomi corti e al massimo 64.
	fz := map[string]bool{}
	var ignote []string
	for k, v := range im.Funzioni {
		if _, ok := FunzioniBase[k]; ok {
			fz[k] = v
		} else if idFunzione.MatchString(k) {
			ignote = append(ignote, k)
		}
	}
	sort.Strings(ignote)
	for _, k := range ignote {
		if len(fz) >= 64 {
			break
		}
		fz[k] = im.Funzioni[k]
	}
	im.Funzioni = fz
	im.Mirino = normalizzaMirino(im.Mirino)
	im.Foto = normalizzaFoto(im.Foto)
	if im.LivelloPulizia < 1 || im.LivelloPulizia > 5 {
		im.LivelloPulizia = LivelloPuliziaBase
	}
	pr := map[string]Profilo{}
	for k, v := range im.Profili {
		k = ChiaveProfilo(k)
		v.Colore = strings.ToLower(v.Colore)
		if k == "" || v.Colore == "" || !ColoreValido(v.Colore) || len(pr) >= 100 {
			continue
		}
		pr[k] = v
	}
	im.Profili = pr
	var pm []Promemoria
	for _, p := range im.Promemoria {
		p.Testo = strings.TrimSpace(p.Testo)
		if r := []rune(p.Testo); len(r) > 120 {
			p.Testo = string(r[:120])
		}
		if p.Testo == "" || p.Ora <= 0 {
			continue
		}
		pm = append(pm, p)
	}
	// oltre il limite si tengono quelli che scadono prima (non i primi dell'elenco)
	sort.SliceStable(pm, func(i, j int) bool { return pm[i].Scade() < pm[j].Scade() })
	if len(pm) > MaxPromemoria {
		pm = pm[:MaxPromemoria]
	}
	sort.SliceStable(pm, func(i, j int) bool { return pm[i].Ora < pm[j].Ora })
	im.Promemoria = pm
	var wg []Widget
	vistiW := map[string]bool{}
	for _, w := range im.Widget {
		ok := false
		for _, t := range TipiWidget {
			if w.Tipo == t {
				ok = true
			}
		}
		if !ok || vistiW[w.Tipo] || len(wg) >= MaxWidget {
			continue
		}
		vistiW[w.Tipo] = true
		if w.Tipo != "meteo" || math.IsNaN(w.Lat) || math.IsNaN(w.Lon) || w.Lat < -90 || w.Lat > 90 || w.Lon < -180 || w.Lon > 180 {
			w.Citta, w.Lat, w.Lon = "", 0, 0
		}
		if r := []rune(strings.TrimSpace(w.Citta)); len(r) > 60 {
			w.Citta = string(r[:60])
		}
		wg = append(wg, w)
	}
	im.Widget = wg
	if utf8.RuneCountInString(im.Note) > 2000 { // P72 (A7-11): contare senza copiare tutta la nota
		im.Note = string([]rune(im.Note)[:2000])
	}
	return im
}

func normalizzaMirino(m Mirino) Mirino {
	ok := false
	for _, f := range FormeMirino {
		if m.Forma == f {
			ok = true
		}
	}
	if !ok {
		m.Forma = "croce-punto"
	}
	m.Colore = strings.ToLower(m.Colore)
	if !strings.HasPrefix(m.Colore, "#") || !ColoreValido(m.Colore) {
		m.Colore = "#39ff88"
	}
	if m.Misura < 8 || m.Misura > 60 {
		m.Misura = 22
	}
	return m
}

// normalizzaMieApp: senza vuoti né doppioni (stesso file), nome corto, al massimo MaxMieApp.
func normalizzaMieApp(l []MiaApp) []MiaApp {
	var out []MiaApp
	visti := map[string]bool{}
	for _, a := range l {
		a.Percorso = strings.TrimSpace(a.Percorso)
		k := strings.ToLower(a.Percorso)
		if a.Percorso == "" || visti[k] || len(out) >= MaxMieApp {
			continue
		}
		visti[k] = true
		a.Nome = strings.TrimSpace(SenzaBidi(a.Nome))
		if r := []rune(a.Nome); len(r) > 40 {
			a.Nome = string(r[:40])
		}
		if a.Nome == "" && ESito(a.Percorso) {
			a.Nome = NomeDaSito(a.Percorso)
		} else if a.Nome == "" {
			a.Nome = NomeDaPercorso(a.Percorso)
		}
		out = append(out, a)
	}
	return out
}

// NomeDaPercorso: `C:\...\Spotify.lnk` -> "Spotify" (funziona anche su Linux, per i test).
func NomeDaPercorso(p string) string {
	if i := strings.LastIndexAny(p, `\\/`); i >= 0 {
		p = p[i+1:]
	}
	if i := strings.LastIndex(p, "."); i > 0 {
		p = p[:i]
	}
	// niente segni invisibili che girano il testo (U+202E…): il nome si legge com'è davvero
	return strings.TrimSpace(SenzaBidi(p))
}

// SenzaBidi toglie i segni invisibili che girano o nascondono il testo (U+202E, U+200B…): un nome si
// legge sempre com'è davvero.
func SenzaBidi(s string) string {
	return strings.Map(func(r rune) rune {
		if r == 0x061C || (r >= 0x200B && r <= 0x200F) || (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) || r == 0xFEFF {
			return -1
		}
		return r
	}, s)
}

// TieniMieApp: delle app arrivate dalla pagina tiene solo quelle che c'erano già (per togliere,
// riordinare o rinominare). Un file nuovo entra solo dalla finestra di Windows, mai dalla pagina.
func TieniMieApp(nuove, prima []MiaApp) []MiaApp {
	ok := map[string]bool{}
	for _, a := range prima {
		ok[strings.ToLower(strings.TrimSpace(a.Percorso))] = true
	}
	var out []MiaApp
	for _, a := range nuove {
		if ok[strings.ToLower(strings.TrimSpace(a.Percorso))] {
			out = append(out, a)
		}
	}
	return out
}

// StrumentiDi: gli strumenti da mostrare in una barra (quelli scelti, o quelli di base).
func StrumentiDi(b Barra, ufficio bool) []string {
	if len(b.Strumenti) > 0 {
		return b.Strumenti
	}
	if ufficio {
		return append([]string(nil), StrumentiUfficio...)
	}
	return append([]string(nil), StrumentiGaming...)
}

// ------------------------------------------------------------------ colori delle app

// App: un'app che manda avvisi, con i suoi colori. Colori: uno (tinta unita) o più (sfumatura o
// metà e metà, come League of Legends). Anello: colore del bordo del pallino ("" = nessuno).
type App struct {
	ID     string   `json:"id"`
	Nome   string   `json:"nome"`
	Colori []string `json:"colori"`
	Anello []string `json:"anello,omitempty"`
	// Chiamata: l'app fa anche chiamate (gli avvisi di chiamata passano anche in Concentrazione).
	Chiamate bool `json:"chiamate,omitempty"`
	// parole: come si riconosce dal nome dell'app o dal suo identificativo di Windows (minuscolo).
	parole []string
}

// Le app conosciute, coi colori delle loro icone. Se un gioco ha un colore suo vince sul
// launcher (League of Legends prima di Riot). L'ordine conta: la prima che corrisponde vince.
var Apps = []App{
	{ID: "whatsapp", Nome: "WhatsApp", Colori: []string{"#25D366"}, Chiamate: true, parole: []string{"whatsapp"}},
	{ID: "telegram", Nome: "Telegram", Colori: []string{"#2AABEE"}, Chiamate: true, parole: []string{"telegram"}},
	{ID: "discord", Nome: "Discord", Colori: []string{"#5865F2"}, Chiamate: true, parole: []string{"discord"}},
	{ID: "twitch", Nome: "Twitch", Colori: []string{"#9146FF"}, parole: []string{"twitch"}},
	{ID: "lol", Nome: "League of Legends", Colori: []string{"#C8AA6E", "#0A5BA8"}, parole: []string{"league of legends", "leagueclient", "riotgames.league"}},
	{ID: "valorant", Nome: "VALORANT", Colori: []string{"#FF4655"}, parole: []string{"valorant"}},
	{ID: "riot", Nome: "Riot Client", Colori: []string{"#EB0029"}, parole: []string{"riot"}},
	{ID: "steam", Nome: "Steam", Colori: []string{"#1A9FFF"}, parole: []string{"steam", "valve"}},
	{ID: "xbox", Nome: "Xbox", Colori: []string{"#107C10"}, Chiamate: true, parole: []string{"xbox", "gamingapp", "gamebar"}},
	{ID: "battlenet", Nome: "Battle.net", Colori: []string{"#148EFF"}, parole: []string{"battle.net", "battlenet", "blizzard"}},
	{ID: "epic", Nome: "Epic Games", Colori: []string{"#2A2A2A"}, Anello: []string{"#FFFFFF"}, parole: []string{"epic games", "epicgames"}},
	{ID: "instagram", Nome: "Instagram", Colori: []string{"#FEDA75", "#FA7E1E", "#D62976", "#962FBF", "#4F5BD5"}, parole: []string{"instagram"}},
	{ID: "tiktok", Nome: "TikTok", Colori: []string{"#010101"}, Anello: []string{"#25F4EE", "#FE2C55"}, parole: []string{"tiktok"}},
	{ID: "teams", Nome: "Microsoft Teams", Colori: []string{"#5B5FC7"}, Chiamate: true, parole: []string{"msteams", "teams"}},
	{ID: "outlook", Nome: "Outlook", Colori: []string{"#0F6CBD"}, parole: []string{"outlook"}},
	{ID: "messenger", Nome: "Messenger", Colori: []string{"#0084FF", "#A334FA"}, Chiamate: true, parole: []string{"messenger"}},
	{ID: "signal", Nome: "Signal", Colori: []string{"#3A76F0"}, Chiamate: true, parole: []string{"signal"}},
	{ID: "skype", Nome: "Skype", Colori: []string{"#00AFF0"}, Chiamate: true, parole: []string{"skype"}},
	{ID: "spotify", Nome: "Spotify", Colori: []string{"#1DB954"}, parole: []string{"spotify"}},
	{ID: "youtube", Nome: "YouTube", Colori: []string{"#FF0000"}, parole: []string{"youtube"}},
	// Collegamento al telefono (Phone Link): le notifiche e le chiamate del telefono mostrate sul PC
	{ID: "telefono", Nome: "Collegamento al telefono", Colori: []string{"#0078D4"}, Chiamate: true, parole: []string{"microsoft.yourphone", "yourphone", "phone link", "collegamento al telefono"}},
	{ID: "gmail", Nome: "Gmail", Colori: []string{"#EA4335"}, parole: []string{"gmail"}},
}

// paroleApp: tutte le parole delle app, dalla più lunga alla più corta (a parità, nell'ordine di Apps)
var paroleApp = func() []struct {
	p string
	i int
} {
	var l []struct {
		p string
		i int
	}
	for i, a := range Apps {
		for _, p := range a.parole {
			l = append(l, struct {
				p string
				i int
			}{p, i})
		}
	}
	sort.SliceStable(l, func(x, y int) bool { return len(l[x].p) > len(l[y].p) })
	return l
}()

var appPerID = func() map[string]App {
	m := map[string]App{}
	for _, a := range Apps {
		m[a.ID] = a
	}
	return m
}()

// AppPerID: l'app con quell'id (ok = false se non la conosco).
func AppPerID(id string) (App, bool) { a, ok := appPerID[id]; return a, ok }

// Riconosci trova l'app dai testi dell'avviso: il nome dell'app che Windows mostra, il suo
// identificativo (AUMID) e, per gli avvisi dei browser, il titolo (es. "WhatsApp Web" da Chrome).
// Se non la conosco: App con ID "altro", il nome mostrato e nessun colore (si usa quello del tema).
func Riconosci(nomeApp, aumid, titolo string) App {
	testi := []string{strings.ToLower(nomeApp), strings.ToLower(aumid)}
	browser := isBrowser(testi[0]) || isBrowser(testi[1])
	if browser {
		testi = append(testi, strings.ToLower(titolo))
	}
	// le parole più lunghe prima: "msteams" contiene "steam", ma è Teams, non Steam
	for _, pa := range paroleApp {
		for _, t := range testi {
			if t != "" && contieneParola(t, pa.p) {
				return Apps[pa.i]
			}
		}
	}
	n := strings.TrimSpace(nomeApp)
	if n == "" {
		n = "App"
	}
	return App{ID: "altro", Nome: n}
}

// frasi intere che dicono "chiamata in arrivo" (nelle lingue di Tasso). Solo frasi: "Call of Duty"
// o "join the call" non sono chiamate.
var frasiChiamata = []string{
	"chiamata in arrivo", "videochiamata in arrivo", "chiamata vocale in arrivo", "ti sta chiamando",
	"incoming call", "incoming video call", "incoming voice call", "is calling",
	"llamada entrante", "videollamada entrante", "llamada de voz entrante", "te está llamando",
	"appel entrant", "appel vidéo entrant", "appel vocal entrant", "t'appelle", "vous appelle",
	"eingehender anruf", "eingehender videoanruf", "ruft an", "ruft dich an",
}

// parole delle chiamate perse: quelle non sono mai "in arrivo"
var parolePerse = []string{"persa", "perse", "missed", "perdida", "manqué", "manquée", "verpasst", "entgangen"}

// soloParole: minuscolo, ogni segno che non è una lettera, una cifra o l'apostrofo diventa uno
// spazio, con un solo spazio fra le parole: così si cercano parole e frasi intere (" ruft an ").
func soloParole(t string) string {
	t = strings.ToLower(strings.ReplaceAll(t, "’", "'"))
	var b strings.Builder
	b.WriteByte(' ')
	for _, r := range t {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'' {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	b.WriteByte(' ')
	return strings.Join(strings.Fields(b.String()), " ")
}

// EChiamata: l'avviso è una chiamata in arrivo? Cerca frasi intere nel titolo e nel testo
// (WhatsApp e Teams mettono il nome nel titolo e "Chiamata vocale in arrivo" sotto);
// una chiamata persa non lo è mai.
func EChiamata(titolo, testo string) bool {
	t := " " + soloParole(titolo+" \n "+testo) + " "
	for _, p := range parolePerse {
		if strings.Contains(t, " "+p+" ") {
			return false
		}
	}
	for _, f := range frasiChiamata {
		if strings.Contains(t, " "+f+" ") {
			return true
		}
	}
	return false
}

func isBrowser(t string) bool {
	for _, b := range []string{"chrome", "msedge", "microsoftedge", "edge", "firefox", "opera", "brave", "bravesoftware", "vivaldi"} {
		if contieneParola(t, b) {
			return true
		}
	}
	return false
}

// paroleCorte (G1-N7): parole che si trovano facilmente dentro altre ("Patriot" contiene "riot",
// "SignalRGB" contiene "signal", "Knowledge" contiene "edge"): valgono solo come parola intera.
var paroleCorte = map[string]bool{"riot": true, "signal": true, "teams": true, "steam": true, "edge": true, "opera": true, "brave": true}

// contieneParola: t contiene p; per le parole corte solo come parola intera (prima e dopo niente lettere).
func contieneParola(t, p string) bool {
	if !paroleCorte[p] {
		return strings.Contains(t, p)
	}
	for da := 0; ; {
		i := strings.Index(t[da:], p)
		if i < 0 {
			return false
		}
		i += da
		prima, _ := utf8.DecodeLastRuneInString(t[:i])
		dopo, _ := utf8.DecodeRuneInString(t[i+len(p):])
		if (i == 0 || !unicode.IsLetter(prima)) && (i+len(p) == len(t) || !unicode.IsLetter(dopo)) {
			return true
		}
		da = i + 1
	}
}

// ------------------------------------------------------------------ posizione della finestra

// Rett: un rettangolo in pixel veri dello schermo (sinistra, sopra, destra, sotto).
type Rett struct{ L, T, R, B int32 }

// Larg e Alt: misure del rettangolo.
func (r Rett) Larg() int32 { return r.R - r.L }
func (r Rett) Alt() int32  { return r.B - r.T }

// Dentro: il punto è nel rettangolo, allargato di m pixel per lato.
func (r Rett) Dentro(x, y, m int32) bool {
	return x >= r.L-m && x < r.R+m && y >= r.T-m && y < r.B+m
}

// Posiziona: dove mettere la finestra larga w e alta h (pixel CSS, scala = DPI/96) sul lato
// scelto dello schermo, centrata in altezza dentro area (lo schermo intero sopra un gioco, l'area
// di lavoro senza la barra delle applicazioni sul desktop). Mai più alta dell'area.
func Posiziona(area Rett, lato string, w, h float64, scala float64) Rett {
	if scala <= 0 || math.IsNaN(scala) {
		scala = 1
	}
	pw := int32(math.Ceil(w * scala))
	ph := int32(math.Ceil(h * scala))
	if pw < 1 {
		pw = 1
	}
	if ph < 1 {
		ph = 1
	}
	if pw > area.Larg() {
		pw = area.Larg()
	}
	if ph > area.Alt() {
		ph = area.Alt()
	}
	y := area.T + (area.Alt()-ph)/2
	x := area.R - pw
	if lato == "sx" {
		x = area.L
	}
	return Rett{x, y, x + pw, y + ph}
}

// PosizionaSu: l'isola, in alto al centro dell'area (w e h in pixel CSS, scala dello schermo).
func PosizionaSu(area Rett, w, h float64, scala float64) Rett {
	r := Posiziona(area, "dx", w, h, scala)
	pw := r.Larg()
	x := area.L + (area.Larg()-pw)/2
	return Rett{x, area.T, x + pw, area.T + r.Alt()}
}

// PosizionaPallino: il pallino (lato in pixel CSS) attaccato al bordo scelto, all'altezza
// frazione (0 in alto, 1 in basso) dell'area, con un piccolo margine dal bordo.
func PosizionaPallino(area Rett, lato string, frazione, dim, scala float64) Rett {
	if scala <= 0 || math.IsNaN(scala) {
		scala = 1
	}
	d := int32(math.Ceil(dim * scala))
	m := int32(math.Round(6 * scala))
	if frazione < 0 || math.IsNaN(frazione) {
		frazione = 0
	}
	if frazione > 1 {
		frazione = 1
	}
	y := area.T + m + int32(frazione*float64(area.Alt()-d-2*m))
	x := area.R - d - m
	if lato == "sx" {
		x = area.L + m
	}
	return Rett{x, y, x + d, y + d}
}

// AttaccaPallino: dopo il trascinamento il pallino va al bordo più vicino. Restituisce il lato e
// l'altezza (frazione) da salvare, dal centro (cx, cy) del pallino.
func AttaccaPallino(area Rett, cx, cy int32) (string, float64) {
	lato := "dx"
	if cx-area.L < area.R-cx {
		lato = "sx"
	}
	f := 0.5
	if area.Alt() > 0 {
		f = float64(cy-area.T) / float64(area.Alt())
	}
	if f < 0.02 {
		f = 0.02
	}
	if f > 0.98 {
		f = 0.98
	}
	return lato, f
}

// Posti: dove si può mettere l'isola, in tutto il bordo dello schermo (lati e angoli).
var Posti = []string{"su-sx", "su", "su-dx", "sx", "dx", "giu-sx", "giu", "giu-dx"}

// PostoValido: è uno dei Posti.
func PostoValido(p string) bool {
	for _, x := range Posti {
		if x == p {
			return true
		}
	}
	return false
}

// ColoriIsola: i colori pronti dell'isola (il nome resta uguale in tutte le lingue).
var ColoriIsola = []string{"nero", "grafite", "notte", "vino", "bosco", "viola", "oceano", "bianco"}

// ColoreValido: "" (nero), uno di ColoriIsola o "#rrggbb".
func ColoreValido(c string) bool {
	if c == "" {
		return true
	}
	for _, x := range ColoriIsola {
		if x == c {
			return true
		}
	}
	if len(c) != 7 || c[0] != '#' {
		return false
	}
	for _, r := range strings.ToLower(c[1:]) {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

// PosizionaIsola: la finestra dell'isola (w e h in pixel CSS) nel posto scelto dell'area. La
// finestra tocca il bordo: lo spazio tra l'isola e il bordo lo lascia la pagina (così c'è posto
// anche per l'ombra).
func PosizionaIsola(area Rett, posto string, w, h float64, scala float64) Rett {
	r := Posiziona(area, "dx", w, h, scala)
	pw, ph := r.Larg(), r.Alt()
	x := area.L + (area.Larg()-pw)/2
	y := area.T + (area.Alt()-ph)/2
	v, o, _ := strings.Cut(posto, "-")
	switch v {
	case "giu":
		y = area.B - ph
	case "sx", "dx":
		o = v
	default:
		y = area.T
	}
	switch o {
	case "sx":
		x = area.L
	case "dx":
		x = area.R - pw
	}
	return Rett{x, y, x + pw, y + ph}
}

// AttaccaIsola: dopo il trascinamento l'isola va nel posto più vicino al punto (cx, cy) dove
// l'hai lasciata: lo schermo è diviso in 3 per 3; al centro vince il bordo più vicino.
func AttaccaIsola(area Rett, cx, cy int32) string {
	if area.Larg() <= 0 || area.Alt() <= 0 {
		return "su"
	}
	fx := float64(cx-area.L) / float64(area.Larg())
	fy := float64(cy-area.T) / float64(area.Alt())
	col := 1
	if fx < 1.0/3 {
		col = 0
	} else if fx > 2.0/3 {
		col = 2
	}
	riga := 1
	if fy < 1.0/3 {
		riga = 0
	} else if fy > 2.0/3 {
		riga = 2
	}
	if riga == 1 && col == 1 {
		// al centro: il bordo più vicino
		d := map[string]float64{"su": fy, "giu": 1 - fy, "sx": fx, "dx": 1 - fx}
		best := "su"
		for _, k := range []string{"su", "giu", "sx", "dx"} {
			if d[k] < d[best] {
				best = k
			}
		}
		return best
	}
	if riga == 1 {
		return []string{"sx", "", "dx"}[col]
	}
	v := []string{"su", "", "giu"}[riga]
	return v + []string{"-sx", "", "-dx"}[col]
}

// Parole: come si riconosce l'app (minuscolo). Servono anche per trovare il suo programma sul PC.
func (a App) Parole() []string { return append([]string(nil), a.parole...) }

// IsBrowser: il nome o l'identificativo è quello di un browser.
func IsBrowser(t string) bool { return isBrowser(strings.ToLower(t)) }

// EGruppo: il messaggio arriva da un gruppo (o da un canale di un server), non da una persona sola?
// Sergio vuole che l'isola chiusa si accenda solo per i messaggi diretti e per le chiamate: i gruppi
// restano nella lista delle notifiche, ma non allargano l'isola. Si guarda solo come le app scrivono
// la notifica (nessun accesso alle app):
//   - WhatsApp, Telegram, Signal, Messenger, Teams, Skype, Instagram: il titolo è il nome del
//     gruppo e il testo comincia con "Nome: …" (oppure il titolo è "Nome @ Gruppo");
//   - Discord: i messaggi dei server hanno il canale nel titolo, "Nome (#canale, Server)".
//
// 3.3.1 (fin331-12): EGruppo dice true solo quando è sicuro (" @ ", il "~" di WhatsApp davanti a
// chi non è in rubrica, il canale di Discord). "Mamma" con "Attenzione: ho cambiato numero" NON è un
// gruppo: un messaggio privato può cominciare con "Parola: …". Per "Nome: …" serve Gruppi.EGruppo,
// che guarda se la stessa chat ha mostrato almeno 2 nomi diversi negli ultimi 30 minuti.
func EGruppo(app, titolo, testo string) bool {
	sicuro, _ := gruppoIndizi(app, titolo, testo)
	return sicuro
}

// gruppoIndizi: sicuro = è un gruppo di sicuro; chi = il nome prima dei ":" ("" se non c'è).
func gruppoIndizi(app, titolo, testo string) (sicuro bool, chi string) {
	titolo, testo = strings.TrimSpace(titolo), strings.TrimSpace(testo)
	switch app {
	case "discord":
		return strings.Contains(titolo, "(#") || strings.Contains(titolo, ", #"), ""
	case "whatsapp", "telegram", "signal", "messenger", "teams", "skype", "instagram":
		if strings.Contains(titolo, " @ ") {
			return true, ""
		}
		i := strings.Index(testo, ": ")
		if i <= 0 || i > 60 || titolo == "" {
			return false, ""
		}
		chi = strings.TrimSpace(testo[:i])
		// WhatsApp mette "~" davanti a chi scrive in un gruppo e non è in rubrica ("~ Luca: ciao")
		tilde := app == "whatsapp" && strings.HasPrefix(chi, "~")
		chi = strings.TrimSpace(strings.TrimLeft(chi, "~"))
		// un nome: al massimo 4 parole, senza a capo, e diverso da chi scrive in privato (il titolo)
		if chi == "" || strings.EqualFold(chi, titolo) || strings.ContainsAny(chi, "\n\r") || len(strings.Fields(chi)) > 4 {
			return false, ""
		}
		return tilde, chi
	}
	return false, ""
}

// GruppiFinestra: per quanto si ricordano i nomi visti in una chat (secondi).
const GruppiFinestra = 30 * 60

// Gruppi: i nomi visti prima dei ":" in ogni chat (app + titolo), con l'ora. Nel dubbio si avvisa:
// una chat è un gruppo solo se negli ultimi 30 minuti ha mostrato almeno 2 nomi diversi. Il primo
// "Promemoria: …" di una chat privata resta privato. Non è sicuro per più fili: chi lo usa tiene il
// suo lucchetto (dkAvMu).
type Gruppi struct {
	visti map[string]map[string]int64 // chat -> nome (minuscolo) -> ultima volta
}

// EGruppo: come EGruppo del pacchetto, ma ricorda il nome di chi scrive (ora = ora unix
// dell'avviso) e dice true dal secondo nome diverso nella stessa chat.
func (g *Gruppi) EGruppo(app, titolo, testo string, ora int64) bool {
	sicuro, chi := gruppoIndizi(app, titolo, testo)
	if g.visti == nil {
		g.visti = map[string]map[string]int64{}
	}
	// pulizia: via i nomi più vecchi di 30 minuti (e le chat rimaste vuote)
	for k, nomi := range g.visti {
		for n, t := range nomi {
			if ora-t > GruppiFinestra || t-ora > GruppiFinestra {
				delete(nomi, n)
			}
		}
		if len(nomi) == 0 {
			delete(g.visti, k)
		}
	}
	if sicuro {
		return true
	}
	if chi == "" {
		return false
	}
	k := app + "\x00" + strings.ToLower(strings.TrimSpace(titolo))
	nomi := g.visti[k]
	if nomi == nil {
		nomi = map[string]int64{}
		g.visti[k] = nomi
	}
	if t, ok := nomi[strings.ToLower(chi)]; !ok || ora > t {
		nomi[strings.ToLower(chi)] = ora
	}
	return len(nomi) >= 2
}

// SchermoAdesso: porta il numero dello schermo salvato a quello di ADESSO, cercando lo schermo per
// nome (nomi: i nomi degli schermi adesso, nell'ordine dei numeri). Serve a tutte le pagine che
// rimandano la barra intera (pagina Tasso Island e isola): così rimandano il numero di adesso e
// NomeSchermoScelto non lo prende per un clic su un altro schermo dopo il cambio del principale.
func SchermoAdesso(b *Barra, nomi []string) {
	if b == nil || b.SchermoNome == "" {
		return
	}
	for i, x := range nomi {
		if strings.EqualFold(x, b.SchermoNome) {
			b.Schermo = i
		}
	}
}

// NomeSchermoScelto: il nome dello schermo da ricordare quando la pagina Tasso Island manda le
// impostazioni. nomi sono i nomi degli schermi adesso, nell'ordine dei numeri. La pagina vede il
// numero di ADESSO dello schermo salvato (cercato per nome): il numero salvato può essere vecchio
// (cambiato lo schermo principale), quindi il confronto si fa col numero di adesso.
//   - la pagina manda il nome di un altro schermo che c'è → quello;
//   - numero diverso da quello di adesso → il nome dello schermo con quel numero;
//   - stesso numero → il nome di prima.
func NomeSchermoScelto(nuova, prima Barra, nomi []string) string {
	ce := func(n string) bool {
		for _, x := range nomi {
			if strings.EqualFold(x, n) {
				return true
			}
		}
		return false
	}
	if nuova.SchermoNome != "" && !strings.EqualFold(nuova.SchermoNome, prima.SchermoNome) && ce(nuova.SchermoNome) {
		return nuova.SchermoNome
	}
	adesso := prima.Schermo
	if prima.SchermoNome != "" {
		for i, x := range nomi {
			if strings.EqualFold(x, prima.SchermoNome) {
				adesso = i
			}
		}
	}
	if nuova.Schermo != adesso {
		if nuova.Schermo >= 0 && nuova.Schermo < len(nomi) {
			return nomi[nuova.Schermo]
		}
		return ""
	}
	return prima.SchermoNome
}
