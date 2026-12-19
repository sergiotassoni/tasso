package telecomando

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"sync"
	"time"
)

// NuovaChiave: 32 byte casuali (crypto/rand) in base64 per indirizzi: 43 caratteri, impossibili
// da indovinare.
func NuovaChiave() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("telecomando: crypto/rand non funziona: " + err.Error())
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// ChiaveValida: la chiave ha la forma giusta (43 caratteri base64 per indirizzi).
func ChiaveValida(k string) bool {
	if len(k) != 43 {
		return false
	}
	b, err := base64.RawURLEncoding.DecodeString(k)
	return err == nil && len(b) == 32
}

// ChiaveUguale confronta in tempo costante (chi prova non capisce quante lettere ha indovinato).
func ChiaveUguale(data, vera string) bool {
	if vera == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(data), []byte(vera)) == 1
}

// Limitatore: troppi tentativi sbagliati da un indirizzo in poco tempo e quell'indirizzo resta
// fuori per un po'. In più un tetto per tutti insieme (tanti indirizzi diversi che provano).
type Limitatore struct {
	mu        sync.Mutex
	Max       int           // tentativi sbagliati ammessi nella finestra
	Finestra  time.Duration // finestra in cui si contano
	Fuori     time.Duration // per quanto resta fuori chi ha sbagliato troppo
	MaxTutti  int           // tentativi sbagliati di tutti insieme nella finestra
	tentativi map[string][]time.Time
	fuoriFino map[string]time.Time
	tutti     []time.Time
	ora       func() time.Time
}

// NuovoLimitatore: 5 sbagli al minuto per indirizzo (poi 10 minuti fuori), 30 al minuto in tutto.
func NuovoLimitatore() *Limitatore {
	return &Limitatore{Max: 5, Finestra: time.Minute, Fuori: 10 * time.Minute, MaxTutti: 30,
		tentativi: map[string][]time.Time{}, fuoriFino: map[string]time.Time{}, ora: time.Now}
}

func pota(t []time.Time, da time.Time) []time.Time {
	i := 0
	for i < len(t) && t[i].Before(da) {
		i++
	}
	return t[i:]
}

// Bloccato: l'indirizzo non può provare adesso (ha sbagliato troppe volte).
func (l *Limitatore) Bloccato(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if f, ok := l.fuoriFino[ip]; ok {
		if l.ora().Before(f) {
			return true
		}
		delete(l.fuoriFino, ip)
	}
	return false
}

// TroppiTutti: troppi sbagli di tutti insieme nell'ultimo minuto (tanti indirizzi diversi che
// provano). Chi ha la chiave giusta entra lo stesso; agli altri si risponde "riprova più tardi"
// senza nemmeno contare.
func (l *Limitatore) TroppiTutti() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.tutti = pota(l.tutti, l.ora().Add(-l.Finestra))
	return len(l.tutti) >= l.MaxTutti
}

// Sbaglio: un tentativo con la chiave sbagliata.
func (l *Limitatore) Sbaglio(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	ora := l.ora()
	t := append(pota(l.tentativi[ip], ora.Add(-l.Finestra)), ora)
	l.tentativi[ip] = t
	l.tutti = append(pota(l.tutti, ora.Add(-l.Finestra)), ora)
	if len(l.fuoriFino) > 100 { // T1-N13: i "fuori" finiti si tolgono anche se quell'indirizzo non torna
		for k, f := range l.fuoriFino {
			if !ora.Before(f) {
				delete(l.fuoriFino, k)
			}
		}
	}
	if len(t) >= l.Max {
		l.fuoriFino[ip] = ora.Add(l.Fuori)
		delete(l.tentativi, ip)
	}
	// la mappa non cresce per sempre
	if len(l.tentativi) > 1000 {
		for k, v := range l.tentativi {
			if len(pota(v, ora.Add(-l.Finestra))) == 0 {
				delete(l.tentativi, k)
			}
		}
	}
}

// Azzera: chiave nuova, si riparte da capo.
func (l *Limitatore) Azzera() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.tentativi = map[string][]time.Time{}
	l.fuoriFino = map[string]time.Time{}
	l.tutti = nil
}
