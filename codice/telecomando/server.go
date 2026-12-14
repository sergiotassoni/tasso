package telecomando

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"html"
	"image"
	"image/jpeg"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

// Tocco: quello che il telefono chiede di fare al mouse o alla tastiera.
type Tocco struct {
	Tipo  string  `json:"t"` // "clic", "destro", "rotella", "testo", "tasto", "muovi", "rel"
	X     float64 `json:"x"` // 0..1 sull'immagine dello schermo
	Y     float64 `json:"y"` // 0..1
	D     int     `json:"d"` // scatti della rotella (+ = su)
	Testo string  `json:"s"` // per "testo"
	Tasto string  `json:"k"` // per "tasto": invio, esc, indietro, tab, spazio, su, giu, sinistra, destra, scorciatoie
	// 3.3.2, touchpad del telefono: "rel" sposta il mouse di DX, DY pixel da dove si trova;
	// Qui = clic, destro o rotella dove si trova già il mouse (X e Y non contano)
	DX  int  `json:"dx"`
	DY  int  `json:"dy"`
	Qui bool `json:"qui"`
}

// MaxRel: spostamento più grande per un solo "rel" (pixel), per non lanciare il mouse lontano.
const MaxRel = 400

// Tasti ammessi per Tocco.Tasto.
var TastiAmmessi = map[string]bool{"invio": true, "esc": true, "indietro": true, "tab": true, "spazio": true,
	"su": true, "giu": true, "sinistra": true, "destra": true, "canc": true,
	// 3.3.2: scorciatoie (elenco chiuso, nessuna combinazione libera): Alt+Tab, menu Start,
	// Ctrl+C, Ctrl+V, Ctrl+Z
	"alttab": true, "start": true, "copia": true, "incolla": true, "annulla": true}

// Valida controlla un tocco che arriva dalla rete (mai fidarsi).
func (t *Tocco) Valida() bool {
	switch t.Tipo {
	case "rel":
		if t.DX == 0 && t.DY == 0 || t.DX < -MaxRel || t.DX > MaxRel || t.DY < -MaxRel || t.DY > MaxRel {
			return false
		}
		return true
	case "clic", "destro", "muovi":
	case "rotella":
		if t.D == 0 || t.D < -20 || t.D > 20 {
			return false
		}
	case "testo":
		if t.Testo == "" || !utf8.ValidString(t.Testo) || utf8.RuneCountInString(t.Testo) > 500 {
			return false
		}
		return true
	case "tasto":
		return TastiAmmessi[t.Tasto]
	default:
		return false
	}
	return t.X >= 0 && t.X <= 1 && t.Y >= 0 && t.Y <= 1
}

// Ospite: quello che il server chiede a Tasso. Le funzioni non impostate valgono "niente".
type Ospite struct {
	Pagina    func() []byte                                              // la pagina del telefono, già tradotta
	Stato     func() map[string]interface{}                              // dati veloci (CPU, RAM, temperatura, FPS...)
	Azione    func(nome, arg string) string                              // pulsanti di Tasso ("ok" o il messaggio)
	Tocco     func(t Tocco) error                                        // mouse e tastiera
	Cattura   func(maxLato int) (img *image.RGBA, nuova bool, err error) // schermo principale ridotto
	Collegato func(d Dispositivo)                                        // un telefono si è appena collegato
	Cambiato  func()                                                     // l'elenco dei telefoni è cambiato
	Registro  func(s string)                                             // una riga per i registri di Tasso
	Traduci   func(s string) string                                      // testi delle pagine di errore nella lingua di Tasso
	Riposo    func()                                                     // nessuno guarda più lo schermo: si può liberare la cattura
	Icona     []byte                                                     // icona PNG di Tasso per "Aggiungi alla schermata Home" (nil = nessuna)
	Media     func() map[string]interface{}                              // 3.3.2, modalità TV: cosa suona (titolo, servizio, avanzamento)
	Salva     func(elenco []byte) error                                  // 3.3.2: l'elenco dei dispositivi da salvare (Tasso lo protegge con DPAPI); errore = non salvato
	Schermi   *SceltaMonitor                                             // 3.3.2: schermi del PC e quello scelto dal telefono (nil = solo il principale)
}

// Dispositivo: un telefono con la sua chiave (vedi dispositivi.go).
type Dispositivo struct {
	ID        string    `json:"id"`   // per "Stacca" (non è la chiave)
	IP        string    `json:"ip"`   // l'ultimo indirizzo da cui è arrivato
	Nome      string    `json:"nome"` // "iPhone", "Telefono Android", "Tablet", "PC" o "Telefono"
	Da        time.Time `json:"da"`
	Ultimo    time.Time `json:"ultimo"`             // ultimo accesso
	Collegato bool      `json:"collegato"`          // ha fatto una richiesta negli ultimi secondi
	Guarda    bool      `json:"guarda"`             // sta guardando lo schermo dal vivo
	Staccato  bool      `json:"staccato,omitempty"` // chiave revocata con "Stacca" (solo in Staccati)
}

// AzioniAmmesse: i pulsanti che il telefono può premere. Spegni e riavvia vogliono arg "conferma"
// (la pagina chiede prima "Sei sicuro?").
var AzioniAmmesse = map[string]bool{"pulisci": true, "boost": true, "ottimizza": true, "blocca": true,
	"volSu": true, "volGiu": true, "muto": true, "spegni": true, "riavvia": true}

const (
	collegatoPer  = 15 * time.Second // senza richieste da tanto: il telefono non c'è più
	guardaPer     = 3 * time.Second  // senza chiedere lo schermo da tanto: la cattura si ferma
	vistaPer      = 2 * time.Second  // 3.3.2: "sta guardando lo schermo" nella finestra di Tasso sparisce prima
	avvisoOgni    = 10 * time.Minute // "telefono collegato" una volta ogni tanto, non a ogni sblocco
	maxCorpo      = 4 << 10
	confineMJPEG  = "tassofotogramma"
	intervalloMin = 33 * time.Millisecond // al massimo 30 fotogrammi al secondo

	// 3.3.2: la chiave resta anche nel browser del telefono (cookie solo per Tasso, invisibile agli
	// script), così l'indirizzo corto e l'icona sulla schermata Home si aprono già collegati
	cookieNome   = "tasso_k"
	cookieDurata = 365 * 24 * 3600
)

// SegnoStato: nella pagina del telefono Go scrive qui se manca la chiave (pagina "scrivi il codice").
const SegnoStato = "/*__STATO__*/"

// Server: il telecomando. Si crea con Nuovo, si accende con Avvia e si spegne con Ferma.
type Server struct {
	o   Ospite
	lim *Limitatore
	cod *CodiceBreve

	mu        sync.Mutex
	chiave    string // chiave del codice QR: serve solo a collegarsi (vedi dispositivi.go)
	ln        net.Listener
	srv       *http.Server
	indirizzo string
	host      string               // 3.3.2: "ip:porta" atteso nell'intestazione Host (DNS rebinding); resta anche dopo Ferma
	elenco    map[string]*voceDisp // impronta della chiave -> dispositivo (anche quelli revocati)
	perID     map[string]*voceDisp
	avvisato  map[string]time.Time                    // ID -> ultimo avviso "telefono collegato"
	annulla   map[string]map[*context.CancelFunc]bool // ID -> richieste lunghe (schermo) da chiudere
	fermaGiro chan struct{}

	salvaMu       sync.Mutex
	salvatoUltimo map[string]time.Time // ID -> ultimo accesso già salvato su disco

	fl flusso

	// collaudo 3.3.2 (B-01): le richieste che arrivano dal PC stesso (127.x, ::1 o un indirizzo di una
	// scheda del PC) si rifiutano: un programma del PC non deve poter usare il telecomando (Tasso gira
	// da amministratore: i suoi tasti arriverebbero anche alle finestre da amministratore).
	daPC func(net.IP) bool
	// collaudo 3.3.2 (B-05): Tasso non è riuscito a salvare chiave o elenco. Finché non si risolve
	// niente collegamenti (si rifiuta tutto): al riavvio tornerebbe uno stato vecchio.
	guastoElenco atomic.Bool // l'ultimo salvataggio dell'elenco non è riuscito
	guastoChiave atomic.Bool // Tasso non è riuscito a salvare la chiave del QR (SegnaGuasto)
}

// ipDelPC: di base guarda le schede di rete vere del PC (i test lo cambiano in TestMain).
var ipDelPC = indirizzoDelPC

// indirizzi locali del PC, riletti al massimo ogni 5 secondi
var (
	ipLocaliMu sync.Mutex
	ipLocali   []net.IP
	ipLocaliAt time.Time
)

// indirizzoDelPC: ip è un indirizzo di questo PC (loopback, non specificato o di una sua scheda).
func indirizzoDelPC(ip net.IP) bool {
	if ip == nil || ip.IsLoopback() || ip.IsUnspecified() {
		return true
	}
	ipLocaliMu.Lock()
	defer ipLocaliMu.Unlock()
	if ipLocali == nil || time.Since(ipLocaliAt) > 5*time.Second {
		ipLocali = ipLocali[:0]
		if addrs, err := net.InterfaceAddrs(); err == nil {
			for _, a := range addrs {
				if n, ok := a.(*net.IPNet); ok {
					ipLocali = append(ipLocali, n.IP)
				}
			}
		}
		ipLocaliAt = time.Now()
	}
	for _, l := range ipLocali {
		if l.Equal(ip) {
			return true
		}
	}
	return false
}

// SegnaGuasto (B-05): Tasso non riesce (o di nuovo riesce) a salvare la chiave del QR: con il guasto
// il telecomando rifiuta ogni richiesta, e la finestra di Tasso lo dice.
func (s *Server) SegnaGuasto(on bool) {
	if s.guastoChiave.Swap(on) != on {
		s.cambiato()
	}
}

// Guasto: il salvataggio di chiave o elenco non è riuscito (B-05).
func (s *Server) Guasto() bool { return s.guastoChiave.Load() || s.guastoElenco.Load() }

// vai: una goroutine del telecomando con recover (un panic non deve chiudere Tasso: collaudo D3).
func (s *Server) vai(nome string, f func()) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				s.log("Telecomando: errore in " + nome)
			}
		}()
		f()
	}()
}

// Nuovo prepara il server con la chiave data (vedi NuovaChiave).
func Nuovo(o Ospite, chiave string) *Server {
	s := &Server{o: o, lim: NuovoLimitatore(), cod: NuovoCodiceBreve(), chiave: chiave, elenco: map[string]*voceDisp{},
		perID: map[string]*voceDisp{}, avvisato: map[string]time.Time{}, annulla: map[string]map[*context.CancelFunc]bool{},
		salvatoUltimo: map[string]time.Time{}, daPC: ipDelPC}
	s.fl.s = s
	s.fl.cond = sync.NewCond(&s.fl.mu)
	s.fl.qualita.Store(60)
	s.fl.lato.Store(1280)
	return s
}

func (s *Server) log(t string) {
	if s.o.Registro != nil {
		s.o.Registro(t)
	}
}

// Avvia ascolta su ip (deve essere della rete privata) alla prima porta libera tra quelle date.
func (s *Server) Avvia(ip net.IP, porte []int) error {
	if ip == nil || !IPPrivato(ip) {
		return errors.New("nessuna rete di casa")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln != nil {
		return nil
	}
	var ln net.Listener
	var err error
	for _, p := range porte {
		ln, err = net.Listen("tcp4", net.JoinHostPort(ip.String(), strconv.Itoa(p)))
		if err == nil {
			break
		}
	}
	if ln == nil {
		if err == nil {
			err = errors.New("nessuna porta")
		}
		return err
	}
	s.ln = ln
	s.indirizzo = ln.Addr().String()
	s.host = s.indirizzo
	s.srv = &http.Server{Handler: s, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second,
		MaxHeaderBytes: 8 << 10, ErrorLog: nil}
	s.fermaGiro = make(chan struct{})
	hs := s.srv
	// sorpresa ⚪-1: anche il server dentro vai (recover), oltre a quello della libreria per le richieste
	s.vai("Serve", func() { _ = hs.Serve(ln) })
	ferma := s.fermaGiro
	s.vai("giroControllo", func() { s.giroControllo(ferma) })
	s.log("Telecomando acceso su " + s.indirizzo)
	return nil
}

// Ferma spegne il server e scollega tutti.
func (s *Server) Ferma() {
	s.mu.Lock()
	srv := s.srv
	s.srv, s.ln, s.indirizzo = nil, nil, ""
	if s.fermaGiro != nil {
		close(s.fermaGiro)
		s.fermaGiro = nil
	}
	s.chiudiFlussiLocked("")
	s.mu.Unlock()
	if srv != nil {
		ctx, c := context.WithTimeout(context.Background(), 2*time.Second)
		_ = srv.Shutdown(ctx)
		c()
		_ = srv.Close()
		s.log("Telecomando spento")
	}
	s.cambiato()
}

// Indirizzo: "ip:porta" su cui ascolta ("" se spento).
func (s *Server) Indirizzo() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.indirizzo
}

// URL: l'indirizzo da aprire sul telefono, con la chiave del QR ("" se spento). Questa chiave serve
// solo a collegarsi: il telefono riceve subito la sua (dispositivi.go).
func (s *Server) URL() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.indirizzo == "" {
		return ""
	}
	return "http://" + s.indirizzo + "/?k=" + s.chiave
}

// Codice: il codice a 6 cifre da mostrare nella finestra di Tasso e i secondi che gli restano
// ("" se il telecomando è spento).
func (s *Server) Codice() (string, int) {
	if s.Indirizzo() == "" {
		return "", 0
	}
	c, scade := s.cod.Attuale()
	resta := int(time.Until(scade).Round(time.Second) / time.Second)
	if resta < 1 {
		resta = 1
	}
	return c, resta
}

// CodiceVisibile (3.3.2): la pagina Telecomando di Tasso si vede (la pagina lo ripete ogni pochi
// secondi) o è nascosta. Solo mentre si vede il codice a 6 cifre esiste e vale.
func (s *Server) CodiceVisibile(on bool) { s.cod.Attiva(on) }

// CodiceSospeso: secondi che mancano alla fine della sospensione dei codici (0 = non sospeso).
func (s *Server) CodiceSospeso() int {
	if ok, fino := s.cod.Sospeso(); ok {
		if r := int(time.Until(fino).Round(time.Second) / time.Second); r > 0 {
			return r
		}
		return 1
	}
	return 0
}

// CodiceFermo (sorpresa ⚪-5): troppe sospensioni in un'ora, il codice a 6 cifre resta spento finché
// la pagina Telecomando di Tasso non si chiude e si riapre (il QR funziona sempre).
func (s *Server) CodiceFermo() bool { return s.cod.Fermo() }

// CambiaChiave: "Scollega tutti". Chiave del QR nuova e tutte le chiavi dei dispositivi revocate
// (l'elenco si svuota): i telefoni restano fuori finché non inquadrano il codice nuovo (o scrivono
// il codice a 6 cifre). Anche chi era stato staccato può rientrare così.
func (s *Server) CambiaChiave(nuova string) {
	s.mu.Lock()
	s.chiave = nuova
	s.elenco = map[string]*voceDisp{}
	s.perID = map[string]*voceDisp{}
	s.avvisato = map[string]time.Time{}
	s.salvatoUltimo = map[string]time.Time{}
	s.cod.Rinnova()
	s.chiudiFlussiLocked("")
	s.mu.Unlock()
	s.lim.Azzera()
	s.salva()
	s.cambiato()
}

// CambiaChiaveQR (B-02): solo la chiave del QR cambia (dopo "Stacca"): i telefoni collegati restano
// dentro con la loro chiave, il vecchio QR (cronologia, foto) non apre più niente.
func (s *Server) CambiaChiaveQR(nuova string) {
	if !ChiaveValida(nuova) {
		return
	}
	s.mu.Lock()
	s.chiave = nuova
	s.mu.Unlock()
	s.cod.Rinnova()
	s.cambiato()
}

func (s *Server) cambiato() {
	if s.o.Cambiato != nil {
		s.vai("Cambiato", s.o.Cambiato)
	}
}

// chiudiFlussiLocked chiude le richieste aperte (schermo dal vivo) del dispositivo id, o di tutti se id = "".
func (s *Server) chiudiFlussiLocked(id string) {
	for k, m := range s.annulla {
		if id != "" && k != id {
			continue
		}
		for c := range m {
			(*c)()
		}
		delete(s.annulla, k)
	}
}

// giroControllo: ogni secondo guarda chi non c'è più, per aggiornare la finestra di Tasso
// (3.3.2: prima ogni 2 s; "sta guardando lo schermo" restava acceso fino a 5 s dopo la chiusura).
func (s *Server) giroControllo(ferma chan struct{}) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	prima := ""
	for {
		select {
		case <-ferma:
			return
		case <-t.C:
		}
		var sb strings.Builder
		for _, d := range s.Dispositivi() {
			if !d.Collegato {
				continue
			}
			sb.WriteString(d.ID)
			if d.Guarda {
				sb.WriteString("*")
			}
			sb.WriteString(",")
		}
		if sb.String() != prima {
			prima = sb.String()
			s.cambiato()
		}
	}
}

// nomeDa: dal browser del dispositivo un nome semplice da mostrare (mai il testo intero):
// "iPhone", "Telefono Android", "Tablet" (iPad, Android senza "Mobile"), "PC" (Windows, Mac, Linux)
// o "Telefono" se non si capisce. La finestra di Tasso li traduce.
func nomeDa(ua string) string {
	switch {
	case strings.Contains(ua, "iPhone") || strings.Contains(ua, "iPod"):
		return "iPhone"
	case strings.Contains(ua, "iPad") || strings.Contains(ua, "Tablet"):
		return "Tablet"
	case strings.Contains(ua, "Android"):
		if strings.Contains(ua, "Mobile") {
			return "Telefono Android"
		}
		return "Tablet"
	case strings.Contains(ua, "Mobile"):
		return "Telefono"
	case strings.Contains(ua, "Windows NT") || strings.Contains(ua, "Macintosh") || strings.Contains(ua, "X11") || strings.Contains(ua, "CrOS"):
		return "PC"
	}
	return "Telefono"
}

func ipDi(r *http.Request) net.IP {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return nil
	}
	return net.ParseIP(h)
}

func intestazioni(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", "default-src 'none'; img-src 'self' data: blob:; font-src data:; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; manifest-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
}

const paginaNo = `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width"><body style="background:#07080D;color:#F2F4F8;font:16px system-ui;padding:24px"><h2>Tasso</h2><p>%s</p>`

func (s *Server) rifiuta(w http.ResponseWriter, codice int, testo string) {
	if s.o.Traduci != nil {
		testo = s.o.Traduci(testo)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(codice)
	_, _ = io.WriteString(w, strings.Replace(paginaNo, "%s", html.EscapeString(testo), 1))
}

// ServeHTTP: tutte le richieste passano da qui. Prima i controlli (rete di casa, tentativi,
// chiave, telefono staccato), poi la pagina chiesta.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	intestazioni(w)
	ip := ipDi(r)
	if ip == nil || !(IPPrivato(ip) || ip.IsLoopback()) || s.daPC(ip) {
		// B-01: anche le richieste dal PC stesso (il telecomando è per il telefono)
		s.rifiuta(w, http.StatusForbidden, "Solo dalla rete di casa.")
		return
	}
	// 3.3.2 (controllo): DNS rebinding e CSRF. Host deve essere proprio "ip:porta" su cui Tasso
	// ascolta (un sito che fa puntare il suo nome all'IP del PC manda il suo nome); le richieste che
	// cambiano qualcosa (POST), se hanno Origin, devono venire dalla pagina del telecomando.
	s.mu.Lock()
	atteso := s.host
	s.mu.Unlock()
	if !richiestaDaTasso(r, atteso) {
		s.rifiuta(w, http.StatusForbidden, "Solo dalla rete di casa.")
		return
	}
	// richieste automatiche dei browser: senza chiave, ma non sono tentativi. Manifest e icona
	// (schermata Home) non contengono niente di segreto.
	switch r.URL.Path {
	case "/favicon.ico", "/apple-touch-icon-precomposed.png", "/robots.txt":
		http.NotFound(w, r)
		return
	case "/manifest.webmanifest":
		w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
		_, _ = io.WriteString(w, manifesto)
		return
	case "/icona.png", "/apple-touch-icon.png":
		if len(s.o.Icona) == 0 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "max-age=86400")
		_, _ = w.Write(s.o.Icona)
		return
	}
	// B-05: chiave o elenco non salvati: nessun collegamento finché Tasso non riesce a salvarli
	if s.Guasto() {
		w.Header().Set("X-Tasso", "guasto")
		s.rifiuta(w, http.StatusServiceUnavailable, "Tasso non riesce a salvare i dati del telecomando: per sicurezza nessun telefono può collegarsi. Guarda la pagina Telecomando sul PC.")
		return
	}
	ips := ip.String()
	// 3.3.2: la chiave può arrivare da ?k= e dal cookie. Basta che UNA delle due sia la chiave valida
	// di un dispositivo: una chiave vecchia rimasta nell'indirizzo o nella memoria del telefono non
	// deve far perdere il collegamento se il cookie è quello buono (e viceversa).
	kq := r.URL.Query().Get("k")
	kc := ""
	if c, err := r.Cookie(cookieNome); err == nil {
		kc = c.Value
	}
	s.mu.Lock()
	qr := s.chiave
	var devID, devK string // il dispositivo e la sua chiave (quella arrivata)
	revocata := false
	for _, k := range []string{kc, kq} {
		if v := s.cercaLocked(k); v != nil {
			if v.Revocata {
				revocata = true
			} else if devID == "" {
				devID, devK = v.ID, k
			}
		}
	}
	s.mu.Unlock()
	cookieOk := devID != "" && devK == kc
	// la chiave del QR serve SOLO ad aprire la pagina "/" per avere la chiave del dispositivo. Anche
	// dal cookie (telefoni collegati prima delle chiavi per dispositivo: il cookie era quella).
	conQR := ChiaveUguale(kq, qr) || ChiaveUguale(kc, qr)
	// 3.3.2 (Sergio: dopo "Stacca" il telefono non rientrava nemmeno col QR nuovo): chi ha la chiave del
	// QR ATTUALE ha davanti lo schermo del PC, quindi entra anche se quel telefono era stato staccato.
	// Riceve una chiave del dispositivo NUOVA; la voce revocata resta revocata (la vecchia chiave da
	// sola non vale mai più) e "Stacca" cambia la chiave del QR, quindi il vecchio QR non apre (B-02).
	scambio := devID == "" && r.URL.Path == "/" && r.Method == http.MethodGet && conQR
	// 3.3.2: chi ha una chiave vera (del dispositivo, anche revocata, o del QR) resta fuori dal limite
	// dei tentativi: sono chiavi da 256 bit, lasciarle confrontare a un indirizzo bloccato non aiuta a
	// indovinarle. La sospensione ferma i tentativi, non chi è già dentro.
	valida := devID != "" || revocata || conQR
	if !valida && s.lim.Bloccato(ips) {
		w.Header().Set("Retry-After", "600")
		if r.URL.Path == "/api/codice" {
			scriviJSONCon(w, http.StatusTooManyRequests, map[string]string{"r": "troppi"})
			return
		}
		s.rifiuta(w, http.StatusTooManyRequests, "Troppi tentativi. Riprova tra qualche minuto.")
		return
	}
	// 3.3.2: il codice a 6 cifre si prova sempre senza chiave (anche con un cookie vecchio). Un
	// indirizzo bloccato non prova codici nemmeno se ha la chiave (non gli servono).
	if r.URL.Path == "/api/codice" {
		if s.lim.Bloccato(ips) {
			w.Header().Set("Retry-After", "600")
			scriviJSONCon(w, http.StatusTooManyRequests, map[string]string{"r": "troppi"})
			return
		}
		s.provaCodice(w, r, ips, devK)
		return
	}
	// 3.3.2: indirizzo corto scritto a mano, senza chiave: la pagina chiede il codice a 6 cifre.
	// Non è un tentativo (nessuna chiave provata).
	if kq == "" && kc == "" && r.URL.Path == "/" && r.Method == http.MethodGet {
		s.paginaCodice(w, http.StatusOK, "1")
		return
	}
	// "Stacca": la chiave di questo dispositivo è revocata per sempre (anche se cambia indirizzo). Senza
	// il QR attuale resta fuori; aprendo "/" la pagina chiede il codice a 6 cifre (che vale, come il QR).
	if devID == "" && revocata && !scambio {
		w.Header().Set("X-Tasso", "staccato")
		if r.URL.Path == "/" && r.Method == http.MethodGet {
			togliCookie(w)
			s.paginaCodice(w, http.StatusForbidden, "3")
			return
		}
		s.rifiuta(w, http.StatusForbidden, "Questo telefono è stato staccato dal PC. Per ricollegarlo, inquadra il QR nuovo nella pagina Telecomando di Tasso (o scrivi il codice a 6 cifre).")
		return
	}
	if scambio {
		// collegamento col QR: chiave nuova per questo dispositivo, nel cookie e nella pagina
		s.mu.Lock()
		k, v := s.nuovoDispositivoLocked(nomeDa(r.UserAgent()), ips)
		s.mu.Unlock()
		if v == nil {
			// B-04: già MaxDispositivi telefoni: il nuovo resta fuori, quelli collegati restano
			s.log("Telecomando: troppi dispositivi, rifiutato " + ips)
			w.Header().Set("X-Tasso", "pieno")
			s.rifiuta(w, http.StatusForbidden, "Ci sono già 8 dispositivi collegati a questo PC (il massimo). Nella finestra di Tasso, pagina Telecomando, stacca quello che non usi più e riprova.")
			s.cambiato()
			return
		}
		devID, devK = v.ID, k
		s.log("Telecomando: nuovo dispositivo " + v.Nome + " " + ips + " (" + v.ID + ")")
		s.salva()
		cookieOk = false
	} else if devID == "" && conQR {
		// la chiave del QR non vale come chiave del dispositivo: la pagina torna a "/" per averne una.
		// Non è un tentativo (è una chiave vera), non conta.
		w.Header().Set("X-Tasso", "chiave")
		s.rifiuta(w, http.StatusForbidden, "Codice non valido. Inquadra di nuovo il codice QR nella finestra di Tasso.")
		return
	}
	if devID == "" && kq == "" && kc == "" {
		// nessuna chiave provata (la pagina controlla se il cookie c'è): non è un tentativo
		w.Header().Set("X-Tasso", "chiave")
		s.rifiuta(w, http.StatusForbidden, "Codice non valido. Inquadra di nuovo il codice QR nella finestra di Tasso.")
		return
	}
	if devID == "" {
		if s.lim.TroppiTutti() {
			s.rifiuta(w, http.StatusTooManyRequests, "Troppi tentativi. Riprova tra qualche minuto.")
			return
		}
		s.lim.Sbaglio(ips)
		if kc != "" {
			togliCookie(w) // chiave vecchia ("Scollega tutti"): conta una volta sola
		}
		if r.URL.Path == "/" && r.Method == http.MethodGet {
			s.paginaCodice(w, http.StatusForbidden, "2") // chiave vecchia: si rientra col codice
			return
		}
		// 3.3.2: la pagina del telefono torna alla schermata del codice SOLO con questo segno (chiave
		// che non vale più): ogni altro 403 (rete, Host) è un problema passeggero e si riprova.
		w.Header().Set("X-Tasso", "chiave")
		s.rifiuta(w, http.StatusForbidden, "Codice non valido. Inquadra di nuovo il codice QR nella finestra di Tasso.")
		return
	}
	// 3.3.2: il cookie mancava o era vecchio (o era ancora SameSite=Strict, che il telefono non manda
	// aprendo l'icona della schermata Home): lo rimetto, così resta collegato anche senza ?k=
	if !cookieOk && (r.URL.Path == "/" || r.URL.Path == "/api/stato") {
		mettiCookie(w, devK)
	}
	s.visto(devID, ips)
	switch r.URL.Path {
	case "/":
		if r.Method != http.MethodGet {
			http.Error(w, "no", http.StatusMethodNotAllowed)
			return
		}
		if cookieOk {
			mettiCookie(w, devK) // ogni apertura: un altro anno di cookie (e SameSite=Lax al posto di Strict)
		}
		var b []byte
		if s.o.Pagina != nil {
			b = s.o.Pagina()
		}
		// la pagina usa e ricorda la chiave del dispositivo (mai quella del QR, che toglie dall'indirizzo)
		b = bytes.Replace(b, []byte(SegnoStato), []byte(`window.__K__="`+devK+`";`), 1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(b)
	case "/api/stato":
		st := map[string]interface{}{}
		if s.o.Stato != nil {
			if m := s.o.Stato(); m != nil {
				st = m
			}
		}
		st["schermo"] = s.fl.dimensioni()
		if m := s.statoMonitor(); m != nil {
			st["monitor"] = m
		}
		scriviJSON(w, st)
	case "/api/schermi":
		// 3.3.2: gli schermi del PC (solo lettura)
		if r.Method != http.MethodGet {
			http.Error(w, "no", http.StatusMethodNotAllowed)
			return
		}
		m := s.statoMonitor()
		if m == nil {
			m = map[string]interface{}{"elenco": []Monitor{}, "scelto": ""}
		}
		scriviJSON(w, m)
	case "/api/schermi/scegli":
		// 3.3.2: il telefono sceglie quale schermo vedere e usare (solo POST, come ogni modifica)
		var p struct {
			ID string `json:"id"`
		}
		if !leggiJSON(w, r, &p) {
			return
		}
		if len(p.ID) > 64 || s.o.Schermi == nil || !s.o.Schermi.Scegli(p.ID) {
			scriviJSON(w, map[string]string{"r": "no"})
			return
		}
		s.log("Telecomando: schermo " + p.ID + " da " + ips + " (" + devID + ")")
		s.fl.nuovoSchermo()
		scriviJSON(w, map[string]string{"r": "ok"})
	case "/api/azione":
		var a struct {
			Nome string `json:"nome"`
			Arg  string `json:"arg"`
		}
		if !leggiJSON(w, r, &a) {
			return
		}
		// elenco chiuso: pulsanti di Tasso, modalità TV (senza argomenti), "apri" con l'identificatore
		// di un servizio dell'elenco fisso (mai un indirizzo), spegni e riavvia solo con "conferma"
		if !azioneValida(a.Nome, a.Arg) {
			http.Error(w, "no", http.StatusBadRequest)
			return
		}
		esito := "no"
		if s.o.Azione != nil {
			esito = s.o.Azione(a.Nome, a.Arg)
		}
		arg := ""
		if a.Arg != "" {
			arg = " " + a.Arg // senza argomento niente spazio doppio ("tvSucc da …")
		}
		s.log("Telecomando: " + a.Nome + arg + " da " + ips + " (" + devID + ") -> " + esito)
		scriviJSON(w, map[string]string{"r": esito})
	case "/api/media":
		// 3.3.2, modalità TV: cosa suona sul PC (solo lettura)
		if r.Method != http.MethodGet {
			http.Error(w, "no", http.StatusMethodNotAllowed)
			return
		}
		m := map[string]interface{}{}
		if s.o.Media != nil {
			if x := s.o.Media(); x != nil {
				m = x
			}
		}
		scriviJSON(w, m)
	case "/api/tocco":
		var t Tocco
		if !leggiJSON(w, r, &t) {
			return
		}
		if !t.Valida() {
			http.Error(w, "no", http.StatusBadRequest)
			return
		}
		if s.o.Tocco != nil {
			if err := s.o.Tocco(t); err != nil {
				scriviJSON(w, map[string]string{"r": err.Error()})
				return
			}
		}
		scriviJSON(w, map[string]string{"r": "ok"})
	case "/api/schermo":
		// impostazioni dello schermo dal vivo scelte sul telefono
		var p struct {
			Qualita int `json:"q"`
			Lato    int `json:"lato"`
		}
		if !leggiJSON(w, r, &p) {
			return
		}
		if p.Qualita >= 30 && p.Qualita <= 85 {
			s.fl.qualita.Store(int32(p.Qualita))
		}
		if p.Lato >= 480 && p.Lato <= 1920 {
			s.fl.lato.Store(int32(p.Lato))
		}
		scriviJSON(w, map[string]string{"r": "ok"})
	case "/api/via":
		// 3.3.2: la pagina del telefono si chiude (pagehide, sendBeacon): "sta guardando lo schermo"
		// sparisce subito e la richiesta dello schermo ancora aperta si chiude
		if r.Method != http.MethodPost {
			http.Error(w, "no", http.StatusMethodNotAllowed)
			return
		}
		s.mu.Lock()
		s.chiudiFlussiLocked(devID)
		s.mu.Unlock()
		s.fl.via(devID)
		s.cambiato()
		w.WriteHeader(http.StatusNoContent)
	case "/schermo.jpg":
		s.fotogramma(w, r, devID)
	case "/schermo.mjpg":
		s.mjpeg(w, r, devID)
	default:
		http.NotFound(w, r)
	}
}

// statoMonitor: gli schermi del PC per la pagina del telefono (nil se Tasso non li dà).
func (s *Server) statoMonitor() map[string]interface{} {
	if s.o.Schermi == nil {
		return nil
	}
	l, id := s.o.Schermi.Stato()
	if l == nil {
		l = []Monitor{}
	}
	return map[string]interface{}{"elenco": l, "scelto": id}
}

// richiestaDaTasso: Host uguale a atteso ("" = server non acceso con Avvia, solo nelle prove) e,
// per tutto ciò che non è GET/HEAD, Origin (se c'è) uguale a "http://" + Host.
func richiestaDaTasso(r *http.Request, atteso string) bool {
	if atteso != "" && !strings.EqualFold(r.Host, atteso) {
		return false
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return true
	}
	o := r.Header.Get("Origin")
	return o == "" || strings.EqualFold(o, "http://"+r.Host)
}

// manifesto: per "Aggiungi alla schermata Home": la volta dopo il telecomando si apre come un'app.
const manifesto = `{"name":"Tasso Telecomando","short_name":"Tasso","start_url":"/","scope":"/","display":"standalone",` +
	`"background_color":"#07080D","theme_color":"#07080D","icons":[{"src":"/icona.png","sizes":"256x256","type":"image/png","purpose":"any"}]}`

// mettiCookie: 3.3.2, SameSite=Lax e non più Strict. Con Strict Chrome e Samsung Internet non mandano
// il cookie quando la pagina si apre dall'icona della schermata Home o da un'altra app (il QR): il
// telefono finiva sulla pagina del codice anche se era collegato. Lax resta sicuro qui: le richieste
// che cambiano qualcosa sono POST (Lax non manda il cookie ai POST da altri siti, e Origin deve essere
// quella del telecomando), lo schermo non si legge da un altro sito e Host deve essere ip:porta.
func mettiCookie(w http.ResponseWriter, k string) {
	http.SetCookie(w, &http.Cookie{Name: cookieNome, Value: k, Path: "/", MaxAge: cookieDurata, HttpOnly: true, SameSite: http.SameSiteLaxMode})
}

func togliCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: cookieNome, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode})
}

// paginaCodice: la pagina del telefono senza chiave: chiede il codice a 6 cifre.
// stato "1" = indirizzo scritto a mano; "2" = chiave vecchia o sbagliata; "3" = telefono staccato.
func (s *Server) paginaCodice(w http.ResponseWriter, codice int, stato string) {
	var b []byte
	if s.o.Pagina != nil {
		b = s.o.Pagina()
	}
	b = bytes.Replace(b, []byte(SegnoStato), []byte("window.__SENZA_CHIAVE__="+stato+";"), 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(codice)
	_, _ = w.Write(b)
}

// provaCodice: POST /api/codice {"c":"123456"}. Giusto: una chiave nuova per questo dispositivo (e
// il cookie), come col QR; se il telefono ne aveva già una valida (gia), resta quella.
// Sbagliato: conta nel limite di tentativi dell'indirizzo, come una chiave sbagliata.
// 3.3.2: vale anche per un telefono staccato (il codice giusto e attuale si legge solo sullo schermo del
// PC): riceve una chiave nuova, la vecchia resta revocata.
func (s *Server) provaCodice(w http.ResponseWriter, r *http.Request, ip string, gia string) {
	if s.lim.TroppiTutti() {
		scriviJSONCon(w, http.StatusTooManyRequests, map[string]string{"r": "troppi"})
		return
	}
	var p struct {
		C string `json:"c"`
	}
	if !leggiJSON(w, r, &p) {
		return
	}
	if len(p.C) > 32 {
		p.C = ""
	}
	// B-04: già pieno: niente confronto (il codice resta buono per quando si stacca qualcuno)
	if gia == "" && s.Pieno() {
		scriviJSONCon(w, http.StatusForbidden, map[string]string{"r": "pieno"})
		return
	}
	switch s.cod.EsitoDa(ip, p.C) {
	case CodiceOk:
	case CodiceSospeso:
		// troppi codici bruciati: niente confronto, niente conteggio (il QR funziona). "s": secondi
		// che mancano, così il telefono dice il tempo vero
		resta := 1
		if _, fino := s.cod.SospesoPer(ip); time.Until(fino) > time.Second {
			resta = int(time.Until(fino).Round(time.Second) / time.Second)
		}
		scriviJSONCon(w, http.StatusTooManyRequests, map[string]string{"r": "sospeso", "s": strconv.Itoa(resta)})
		return
	case CodiceSpento:
		// la pagina Telecomando di Tasso non si vede: nessun codice valido adesso
		scriviJSONCon(w, http.StatusForbidden, map[string]string{"r": "spento"})
		return
	default:
		s.lim.Sbaglio(ip)
		s.log("Telecomando: codice a 6 cifre sbagliato da " + ip)
		s.cambiato() // dopo troppi sbagli il codice cambia: la finestra di Tasso mostra quello nuovo
		scriviJSONCon(w, http.StatusForbidden, map[string]string{"r": "codice"})
		return
	}
	k := gia
	if k == "" {
		s.mu.Lock()
		var v *voceDisp
		k, v = s.nuovoDispositivoLocked(nomeDa(r.UserAgent()), ip)
		s.mu.Unlock()
		if v == nil { // B-04 (riempito nel frattempo)
			scriviJSONCon(w, http.StatusForbidden, map[string]string{"r": "pieno"})
			return
		}
		s.log("Telecomando: nuovo dispositivo " + v.Nome + " " + ip + " (" + v.ID + ") col codice a 6 cifre")
		s.salva()
	}
	mettiCookie(w, k)
	s.log("Telecomando: codice a 6 cifre giusto da " + ip)
	s.cambiato() // codice usato: nella finestra di Tasso ne compare uno nuovo
	scriviJSON(w, map[string]string{"r": "ok", "k": k})
}

// visto: il dispositivo id ha appena fatto una richiesta valida da ip.
func (s *Server) visto(id, ip string) {
	ora := time.Now()
	s.mu.Lock()
	v := s.perID[id]
	if v == nil || v.Revocata {
		s.mu.Unlock()
		return
	}
	nuovo := v.Ultimo.IsZero() || ora.Sub(v.Ultimo) > collegatoPer
	v.Ultimo = ora
	v.IP = ip
	avvisa := nuovo && ora.Sub(s.avvisato[id]) > avvisoOgni
	if avvisa {
		s.avvisato[id] = ora
	}
	// l'ultimo accesso su disco: al collegamento e poi ogni tanto (non a ogni richiesta)
	salva := nuovo || ora.Sub(s.salvatoUltimo[id]) > salvaUltimoOgni
	if salva {
		s.salvatoUltimo[id] = ora
	}
	c := Dispositivo{ID: v.ID, IP: ip, Nome: v.Nome, Da: v.Da, Ultimo: ora, Collegato: true}
	s.mu.Unlock()
	if salva {
		s.vai("salva", s.salva)
	}
	if nuovo {
		s.log("Telecomando: collegato " + c.Nome + " " + ip + " (" + id + ")")
		s.cambiato()
	}
	if avvisa && s.o.Collegato != nil {
		s.vai("Collegato", func() { s.o.Collegato(c) })
	}
}

func scriviJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func scriviJSONCon(w http.ResponseWriter, codice int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(codice)
	_ = json.NewEncoder(w).Encode(v)
}

func leggiJSON(w http.ResponseWriter, r *http.Request, v interface{}) bool {
	if r.Method != http.MethodPost {
		http.Error(w, "no", http.StatusMethodNotAllowed)
		return false
	}
	// niente ReadTimeout sul server (chiuderebbe lo schermo dal vivo): il limite di tempo vale solo qui
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(5 * time.Second))
	b, err := io.ReadAll(io.LimitReader(r.Body, maxCorpo+1))
	if err != nil || len(b) > maxCorpo || json.Unmarshal(b, v) != nil {
		http.Error(w, "no", http.StatusBadRequest)
		return false
	}
	return true
}

// registraRichiesta: la richiesta lunga (schermo) si può chiudere da Stacca/CambiaChiave/Ferma.
func (s *Server) registraRichiesta(ip string, r *http.Request) (context.Context, func()) {
	ctx, c := context.WithCancel(r.Context())
	s.mu.Lock()
	if s.annulla[ip] == nil {
		s.annulla[ip] = map[*context.CancelFunc]bool{}
	}
	s.annulla[ip][&c] = true
	s.mu.Unlock()
	return ctx, func() {
		s.mu.Lock()
		if m := s.annulla[ip]; m != nil {
			delete(m, &c)
		}
		s.mu.Unlock()
		c()
	}
}

// fotogramma: un fotogramma JPEG. ?dopo=N aspetta (fino a 1,5 s) un fotogramma più nuovo di N:
// così il telefono ne chiede subito un altro appena ricevuto e lo schermo fermo non manda niente.
func (s *Server) fotogramma(w http.ResponseWriter, r *http.Request, ip string) {
	ctx, fine := s.registraRichiesta(ip, r)
	defer fine()
	dopo, _ := strconv.ParseUint(r.URL.Query().Get("dopo"), 10, 64)
	jpg, seq, ww, hh := s.fl.aspetta(ctx, ip, dopo, 1500*time.Millisecond)
	if jpg == nil {
		w.Header().Set("X-Seq", strconv.FormatUint(seq, 10))
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Content-Length", strconv.Itoa(len(jpg)))
	w.Header().Set("X-Seq", strconv.FormatUint(seq, 10))
	w.Header().Set("X-Schermo", strconv.Itoa(ww)+"x"+strconv.Itoa(hh))
	_, _ = w.Write(jpg)
}

// mjpeg: lo schermo come flusso continuo (multipart/x-mixed-replace), per i browser che lo
// mostrano bene in un <img>.
func (s *Server) mjpeg(w http.ResponseWriter, r *http.Request, ip string) {
	ctx, fine := s.registraRichiesta(ip, r)
	defer fine()
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary="+confineMJPEG)
	w.WriteHeader(http.StatusOK)
	var seq uint64
	for ctx.Err() == nil {
		jpg, n, _, _ := s.fl.aspetta(ctx, ip, seq, time.Second) // 3.3.2: ogni secondo (prima 2): una pagina chiusa si nota prima
		if jpg == nil {
			jpg = s.fl.ultimo() // schermo fermo: rimando l'ultimo, così la connessione resta viva
			if jpg == nil {
				continue
			}
		} else {
			seq = n
		}
		_ = rc.SetWriteDeadline(time.Now().Add(5 * time.Second))
		var h bytes.Buffer
		h.WriteString("--" + confineMJPEG + "\r\nContent-Type: image/jpeg\r\nContent-Length: " + strconv.Itoa(len(jpg)) + "\r\n\r\n")
		if _, err := w.Write(h.Bytes()); err != nil {
			return
		}
		if _, err := w.Write(jpg); err != nil {
			return
		}
		if _, err := io.WriteString(w, "\r\n"); err != nil {
			return
		}
		if rc.Flush() != nil {
			return
		}
	}
}

// ---------------------------------------------------------------- schermo dal vivo

// flusso: un solo giro di cattura per tutti i telefoni che guardano. Gira solo mentre qualcuno ha
// chiesto lo schermo negli ultimi secondi: nessuno guarda, nessuna cattura.
type flusso struct {
	s       *Server
	mu      sync.Mutex
	cond    *sync.Cond
	jpg     []byte
	seq     uint64
	w, h    int
	attivo  bool
	ultima  map[string]time.Time // ultima richiesta dello schermo per telefono
	qualita atomic.Int32
	lato    atomic.Int32
	errori  int
}

func (f *flusso) ultimaPer(ip string) time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ultima[ip]
}

func (f *flusso) dimensioni() map[string]int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return map[string]int{"w": f.w, "h": f.h}
}

func (f *flusso) ultimo() []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.jpg
}

// aspetta un fotogramma con numero > dopo. Restituisce nil se non arriva entro attesa.
func (f *flusso) aspetta(ctx context.Context, ip string, dopo uint64, attesa time.Duration) ([]byte, uint64, int, int) {
	f.mu.Lock()
	if f.ultima == nil {
		f.ultima = map[string]time.Time{}
	}
	f.ultima[ip] = time.Now()
	if !f.attivo && f.s.o.Cattura != nil {
		f.attivo = true
		go f.giro()
	}
	scade := time.Now().Add(attesa)
	// sveglia chi aspetta alla scadenza o quando la richiesta si chiude
	stop := context.AfterFunc(ctx, func() { f.mu.Lock(); f.cond.Broadcast(); f.mu.Unlock() })
	tm := time.AfterFunc(attesa, func() { f.mu.Lock(); f.cond.Broadcast(); f.mu.Unlock() })
	defer stop()
	defer tm.Stop()
	for f.seq <= dopo || f.jpg == nil {
		if ctx.Err() != nil || !time.Now().Before(scade) {
			seq := f.seq
			f.mu.Unlock()
			return nil, seq, 0, 0
		}
		f.cond.Wait()
		if ctx.Err() == nil {
			f.ultima[ip] = time.Now() // una richiesta chiusa (pagina chiusa, /api/via) non conta più
		}
	}
	jpg, seq, w, h := f.jpg, f.seq, f.w, f.h
	f.mu.Unlock()
	return jpg, seq, w, h
}

// nuovoSchermo (3.3.2): il telefono ha scelto un altro schermo: il prossimo fotogramma si manda
// anche se la cattura dice "niente di nuovo" (l'ultimo era dell'altro schermo).
func (f *flusso) nuovoSchermo() {
	f.mu.Lock()
	f.jpg = nil
	f.mu.Unlock()
}

// via: il telefono ha chiuso la pagina: non guarda più.
func (f *flusso) via(ip string) {
	f.mu.Lock()
	delete(f.ultima, ip)
	f.cond.Broadcast()
	f.mu.Unlock()
}

// qualcunoGuarda: una richiesta dello schermo negli ultimi secondi.
func (f *flusso) qualcunoGuarda() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	ora := time.Now()
	for ip, t := range f.ultima {
		if ora.Sub(t) < guardaPer {
			return true
		}
		delete(f.ultima, ip)
	}
	return false
}

// giro: cattura, riduce, fa il JPEG e sveglia chi aspetta. Si ferma da solo quando nessuno guarda.
func (f *flusso) giro() {
	defer func() {
		if r := recover(); r != nil {
			f.s.log("Telecomando: errore nella cattura dello schermo")
		}
		f.mu.Lock()
		f.attivo = false
		f.cond.Broadcast()
		f.mu.Unlock()
		if f.s.o.Riposo != nil {
			f.s.o.Riposo()
		}
	}()
	f.s.cambiato() // qualcuno guarda: la finestra di Tasso lo mostra
	defer f.s.cambiato()
	var buf bytes.Buffer
	for f.qualcunoGuarda() {
		inizio := time.Now()
		img, nuova, err := f.s.o.Cattura(int(f.lato.Load()))
		if err != nil {
			f.errori++
			if f.errori == 1 || f.errori%100 == 0 {
				f.s.log("Telecomando, cattura: " + err.Error())
			}
			time.Sleep(200 * time.Millisecond)
			continue
		}
		f.errori = 0
		if img != nil && (nuova || f.ultimo() == nil) {
			buf.Reset()
			if jpeg.Encode(&buf, img, &jpeg.Options{Quality: int(f.qualita.Load())}) == nil {
				b := append([]byte(nil), buf.Bytes()...)
				f.mu.Lock()
				f.jpg = b
				f.seq++
				f.w, f.h = img.Rect.Dx(), img.Rect.Dy()
				f.cond.Broadcast()
				f.mu.Unlock()
			}
		}
		if d := intervalloMin - time.Since(inizio); d > 0 {
			time.Sleep(d)
		}
	}
}
