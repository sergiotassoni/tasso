package telecomando

import (
	"crypto/rand"
	"crypto/subtle"
	"math/big"
	"strings"
	"sync"
	"time"
)

// Codice a 6 cifre (3.3.2, Sergio col Samsung): la seconda strada senza QR. Sul telefono si scrive
// l'indirizzo corto (192.168.x.y:47474), la pagina chiede il codice che Tasso mostra nella sua
// finestra e, se è giusto, il telefono riceve la chiave lunga e resta collegato come col QR.
//
// Regole: vale 5 minuti, poi ne nasce uno nuovo; si usa una volta sola; dopo 5 tentativi sbagliati
// (da qualsiasi telefono) è bruciato e ne nasce uno nuovo; il confronto è a tempo costante.
// Il limite di tentativi per indirizzo (Limitatore) vale anche qui.
//
// 3.3.2 (controllo): il codice vale solo mentre la pagina Telecomando di Tasso si vede (la pagina lo
// dice a Go con Attiva, e lo ripete ogni pochi secondi: se smette, dopo Vista il codice si spegne);
// dopo MaxBruciati codici bruciati per errori in Sospensione, l'inserimento dei codici è sospeso
// per Sospensione (il QR, cioè la chiave lunga, resta valido).
//
// Collaudo 3.3.2 (B-07): la sospensione non si può più far scattare per tutti da un solo indirizzo.
//   - Per indirizzo: chi sbaglia MaxSbagli*MaxBruciati codici nella finestra Sospensione resta
//     sospeso lui (solo lui) per Sospensione. Gli altri telefoni possono ancora scrivere il codice.
//   - Per tutti: solo se i codici bruciati nella finestra sono MaxBruciati E gli sbagli vengono da
//     almeno MinIndirizzi indirizzi diversi (un attacco da tanti indirizzi: meglio fermare tutto).
//   - Il QR (chiave lunga) vale sempre, sospensione o no.
//
// Un solo telefono cattivo non può quindi bloccare il codice agli altri; per provare tanti codici
// servono tanti indirizzi, e anche allora dopo 3 codici bruciati (15 prove) si ferma tutto.
type CodiceBreve struct {
	mu           sync.Mutex
	Durata       time.Duration // quanto vale un codice
	MaxSbagli    int           // tentativi sbagliati prima di bruciarlo
	Vista        time.Duration // quanto vale un "la pagina si vede" senza conferma
	MaxBruciati  int           // codici bruciati prima della sospensione
	Sospensione  time.Duration // durata della sospensione (e finestra in cui si contano i bruciati)
	MinIndirizzi int           // indirizzi diversi che devono sbagliare per sospendere tutti (B-07)
	codice       string
	scade        time.Time
	sbagli       int
	vistaFino    time.Time
	bruciati     []time.Time
	sospesoFino  time.Time
	sbagliDa     map[string][]time.Time // indirizzo -> sbagli nella finestra Sospensione
	sospesoDa    map[string]time.Time   // indirizzo -> sospeso fino a
	// sorpresa ⚪-5: dopo MaxSospensioniOra sospensioni per tutti in un'ora il codice resta spento
	// finché la pagina Telecomando di Tasso non si chiude e si riapre (Attiva(false)): con tanti
	// indirizzi non ripartono più 15 tentativi ogni 15 minuti.
	MaxSospensioniOra int
	sospensioni       []time.Time
	fermo             bool
	// 3.3.3: sbagli di tutti da quando la pagina Telecomando si è aperta. Con 1 o 2 indirizzi la
	// sospensione per tutti non scatta mai (servono MinIndirizzi): ognuno provava 15 codici ogni 15
	// minuti per sempre. Dopo MaxSbagli*MaxBruciati*4 sbagli il codice si ferma (come fermo).
	sbagliPagina int
	ora          func() time.Time
}

// NuovoCodiceBreve: 5 minuti, 5 tentativi; spento finché la pagina di Tasso non si vede; 3 codici
// bruciati = 15 minuti di sospensione.
func NuovoCodiceBreve() *CodiceBreve {
	return &CodiceBreve{Durata: 5 * time.Minute, MaxSbagli: 5, Vista: time.Minute, MaxBruciati: 3,
		Sospensione: 15 * time.Minute, MinIndirizzi: 3, MaxSospensioniOra: 2, ora: time.Now}
}

// Esiti di Esito.
const (
	CodiceOk        = "ok"
	CodiceSbagliato = "codice"
	CodiceSpento    = "spento"  // la pagina Telecomando di Tasso non si vede: nessun codice valido
	CodiceSospeso   = "sospeso" // troppi codici bruciati: inserimento sospeso
)

// Attiva: la pagina Telecomando di Tasso si vede (on) o no. Nascosta: il codice si butta via.
func (c *CodiceBreve) Attiva(on bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if on {
		c.vistaFino = c.ora().Add(c.Vista)
		return
	}
	c.vistaFino = time.Time{}
	c.codice = ""
	c.sbagliPagina = 0 // 3.3.3: riaperta la pagina, il conto riparte
	c.fermo = false    // pagina chiusa: alla riapertura il codice riparte (sorpresa ⚪-5)
}

// Fermo: dopo troppe sospensioni il codice è spento finché la pagina Telecomando non si riapre.
func (c *CodiceBreve) Fermo() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.fermo
}

// Sospeso: l'inserimento dei codici è sospeso, e fino a quando.
func (c *CodiceBreve) Sospeso() (bool, time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ora().Before(c.sospesoFino), c.sospesoFino
}

func (c *CodiceBreve) attivoLocked() bool {
	return c.ora().Before(c.vistaFino) && !c.ora().Before(c.sospesoFino) && !c.fermo
}

// seiCifre: un numero da 000000 a 999999 con crypto/rand (uniforme, niente modulo storto).
func seiCifre() string {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		panic("telecomando: crypto/rand non funziona: " + err.Error())
	}
	s := n.String()
	return strings.Repeat("0", 6-len(s)) + s
}

// Attuale: il codice da mostrare e quando scade. Se non c'è, è scaduto, usato o bruciato, ne
// prepara uno nuovo. "" se la pagina di Tasso non si vede o se i codici sono sospesi.
func (c *CodiceBreve) Attuale() (string, time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.attivoLocked() {
		return "", time.Time{}
	}
	if c.codice == "" || !c.ora().Before(c.scade) {
		c.codice = seiCifre()
		c.scade = c.ora().Add(c.Durata)
		c.sbagli = 0
	}
	return c.codice, c.scade
}

// Prova: il codice scritto sul telefono. Giusto (e non scaduto): true, e il codice non vale più
// (uso singolo). Sbagliato: false; dopo MaxSbagli il codice è bruciato.
func (c *CodiceBreve) Prova(dato string) bool { return c.Esito(dato) == CodiceOk }

// Esito: come Prova, ma dice anche perché no (CodiceSbagliato, CodiceSpento, CodiceSospeso).
// Spento e sospeso non contano come sbagli (nessun codice è stato confrontato).
func (c *CodiceBreve) Esito(dato string) string { return c.EsitoDa("", dato) }

// SospesoPer: l'indirizzo ip non può scrivere codici adesso (sospeso lui o tutti), e fino a quando.
func (c *CodiceBreve) SospesoPer(ip string) (bool, time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sospesoPerLocked(ip)
}

func (c *CodiceBreve) sospesoPerLocked(ip string) (bool, time.Time) {
	ora := c.ora()
	fino := c.sospesoFino
	if f, ok := c.sospesoDa[ip]; ok {
		if !ora.Before(f) {
			delete(c.sospesoDa, ip)
		} else if f.After(fino) {
			fino = f
		}
	}
	return ora.Before(fino), fino
}

// EsitoDa: come Esito, per un codice scritto dall'indirizzo ip (B-07: sospensione per indirizzo).
func (c *CodiceBreve) EsitoDa(ip, dato string) string {
	// spazi e trattini che il telefono può aggiungere ("123 456") non contano
	dato = strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' || r == ' ' {
			return -1
		}
		return r
	}, dato)
	c.mu.Lock()
	defer c.mu.Unlock()
	if sosp, _ := c.sospesoPerLocked(ip); sosp {
		return CodiceSospeso
	}
	if !c.ora().Before(c.vistaFino) || c.fermo {
		return CodiceSpento
	}
	if c.codice == "" || !c.ora().Before(c.scade) {
		c.codice = "" // scaduto: il prossimo Attuale ne fa uno nuovo
		return CodiceSbagliato
	}
	// stessa lunghezza sempre (6 byte): ConstantTimeCompare non esce prima
	b := []byte("xxxxxx")
	if len(dato) == 6 {
		b = []byte(dato)
	}
	ok := subtle.ConstantTimeCompare(b, []byte(c.codice)) == 1 && len(dato) == 6
	if ok {
		c.codice = ""
		return CodiceOk
	}
	c.sbagli++
	// 3.3.3: troppi sbagli in tutto con la pagina aperta: codice fermo finché la pagina non si riapre
	if c.sbagliPagina++; c.sbagliPagina >= c.MaxSbagli*c.MaxBruciati*4 {
		c.fermo = true
	}
	ora := c.ora()
	if c.sbagliDa == nil {
		c.sbagliDa = map[string][]time.Time{}
	}
	if c.sospesoDa == nil {
		c.sospesoDa = map[string]time.Time{}
	}
	da := ora.Add(-c.Sospensione)
	for k, v := range c.sbagliDa { // la mappa non cresce per sempre
		if v = pota(v, da); len(v) == 0 {
			delete(c.sbagliDa, k)
		} else {
			c.sbagliDa[k] = v
		}
	}
	if len(c.sospesoDa) > 100 { // T1-N13: le sospensioni finite si tolgono anche se quell'indirizzo non torna
		for k, f := range c.sospesoDa {
			if !ora.Before(f) {
				delete(c.sospesoDa, k)
			}
		}
	}
	c.sbagliDa[ip] = append(c.sbagliDa[ip], ora)
	if len(c.sbagliDa[ip]) >= c.MaxSbagli*c.MaxBruciati {
		c.sospesoDa[ip] = ora.Add(c.Sospensione) // sospeso solo chi ha sbagliato tanto
		delete(c.sbagliDa, ip)
	}
	if c.sbagli >= c.MaxSbagli {
		c.codice = ""
		c.bruciati = append(pota(c.bruciati, da), ora)
		if len(c.bruciati) >= c.MaxBruciati && len(c.sbagliDa)+c.sospesiLocked(ora) >= max(c.MinIndirizzi, 1) {
			c.sospesoFino = ora.Add(c.Sospensione)
			c.bruciati = nil
			c.sospensioni = append(pota(c.sospensioni, ora.Add(-time.Hour)), ora)
			if c.MaxSospensioniOra > 0 && len(c.sospensioni) >= c.MaxSospensioniOra {
				c.fermo = true
				c.sospensioni = nil
			}
		}
	}
	return CodiceSbagliato
}

// Rinnova: butta via il codice attuale ("Scollega tutti").
func (c *CodiceBreve) Rinnova() {
	c.mu.Lock()
	c.codice = ""
	c.mu.Unlock()
}

// sospesiLocked: indirizzi sospesi adesso che non hanno più sbagli contati (per contare gli
// indirizzi diversi che hanno sbagliato nella finestra).
func (c *CodiceBreve) sospesiLocked(ora time.Time) int {
	n := 0
	for k, f := range c.sospesoDa {
		if _, ok := c.sbagliDa[k]; !ok && ora.Before(f) {
			n++
		}
	}
	return n
}
