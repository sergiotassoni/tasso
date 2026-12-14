package telecomando

// 3.3.2 (Sergio: "Stacca" deve staccare davvero): una chiave per ogni dispositivo.
//
//   - La chiave del codice QR (quella lunga di Tasso, Server.chiave) serve SOLO a collegarsi: aperta
//     la pagina "/?k=<chiave del QR>", Tasso dà al telefono una chiave sua (32 byte casuali) nel
//     cookie e nella pagina, e da lì in poi vale solo quella. La chiave del QR non apre nient'altro
//     (né lo stato, né i pulsanti, né lo schermo): prima, durante e dopo lo scambio.
//   - Anche il codice a 6 cifre dà una chiave del dispositivo.
//   - Tasso tiene l'elenco dei dispositivi (nome semplice, quando si è collegato, ultimo accesso) con
//     l'IMPRONTA della chiave (SHA-256), mai la chiave stessa. Su disco l'elenco è protetto con
//     Windows (DPAPI, telecomando_windows.go), come la chiave del QR.
//   - "Stacca" revoca la chiave di quel dispositivo per sempre (anche dopo il riavvio di Tasso o del
//     PC, e anche se il telefono cambia indirizzo). La voce resta nell'elenco, segnata come revocata:
//     così quel telefono riceve "staccato" e la sua vecchia chiave non vale mai più.
//   - 3.3.2 (Sergio): il telefono staccato rientra inquadrando il QR ATTUALE (o col codice a 6 cifre
//     giusto): è la prova di avere davanti lo schermo del PC. Riceve una chiave nuova; la voce revocata
//     resta revocata. Il vecchio QR non basta, perché "Stacca" cambia la chiave del QR (B-02).
//   - La finestra di Tasso mostra anche i telefoni staccati (grigi, Staccati) e può toglierli
//     dall'elenco (Togli): la loro chiave non torna valida, viene solo dimenticata.
//   - "Scollega tutti" cancella tutto l'elenco e cambia la chiave del QR.
//   - Collaudo 3.3.2 (B-02): anche "Stacca" cambia la chiave del QR. Il telefono staccato che riapre il
//     vecchio link (cronologia, foto del QR) in incognito non rientra; gli altri telefoni non se ne
//     accorgono (hanno la loro chiave).
//   - Collaudo 3.3.2 (B-04): al massimo MaxDispositivi telefoni. Il nuovo oltre il limite viene
//     rifiutato con un messaggio chiaro; nessuno di quelli collegati viene buttato fuori.
//   - Collaudo 3.3.2 (B-05): se Tasso non riesce a salvare l'elenco, il server va in "guasto" e
//     rifiuta ogni collegamento finché un salvataggio non riesce.

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"sort"
	"time"
)

const (
	MaxDispositivi  = 8  // dispositivi con la chiave valida (B-04): il nono viene rifiutato, nessuno buttato fuori
	maxRevocati     = 32 // chiavi revocate ricordate (per dire "staccato"); oltre, si scordano le più vecchie
	salvaUltimoOgni = 10 * time.Minute
)

// voceDisp: un dispositivo nell'elenco (anche su disco, dentro DPAPI).
type voceDisp struct {
	ID       string    `json:"id"` // 16 cifre esadecimali casuali: si mostra alla finestra di Tasso (non è la chiave)
	Impronta string    `json:"h"`  // SHA-256 della chiave, base64 per indirizzi
	Nome     string    `json:"nome"`
	Da       time.Time `json:"da"`
	Ultimo   time.Time `json:"ultimo"`
	IP       string    `json:"ip,omitempty"`
	Revocata bool      `json:"rev,omitempty"`
}

type fileElenco struct {
	V    int         `json:"v"`
	Disp []*voceDisp `json:"disp"`
}

var (
	reIDDisp    = regexp.MustCompile(`^[0-9a-f]{16}$`)
	nomiAmmessi = map[string]bool{"iPhone": true, "Telefono Android": true, "Tablet": true, "PC": true, "Telefono": true}
)

// IDValido: forma di un ID di dispositivo (per i comandi della finestra di Tasso).
func IDValido(id string) bool { return reIDDisp.MatchString(id) }

func impronta(k string) string {
	h := sha256.Sum256([]byte(k))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

func nuovoID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		panic("telecomando: crypto/rand non funziona: " + err.Error())
	}
	return hex.EncodeToString(b)
}

// cercaLocked: la voce della chiave k (valida o revocata), o nil. La chiave del QR non è mai qui.
// Si confrontano impronte SHA-256 di chiavi casuali da 256 bit: chi prova non può guidare il confronto.
func (s *Server) cercaLocked(k string) *voceDisp {
	if !ChiaveValida(k) {
		return nil
	}
	return s.elenco[impronta(k)]
}

// validiLocked: quanti dispositivi hanno la chiave valida.
func (s *Server) validiLocked() int {
	n := 0
	for _, v := range s.elenco {
		if !v.Revocata {
			n++
		}
	}
	return n
}

// Pieno (B-04): ci sono già MaxDispositivi telefoni con la chiave valida.
func (s *Server) Pieno() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.validiLocked() >= MaxDispositivi
}

// nuovoDispositivoLocked: chiave nuova per un dispositivo appena collegato (QR o codice a 6 cifre).
// nil se ci sono già MaxDispositivi telefoni (B-04: il nuovo resta fuori).
func (s *Server) nuovoDispositivoLocked(nome, ip string) (string, *voceDisp) {
	if s.validiLocked() >= MaxDispositivi {
		return "", nil
	}
	k := NuovaChiave()
	if !nomiAmmessi[nome] {
		nome = "Telefono"
	}
	ora := time.Now()
	v := &voceDisp{ID: nuovoID(), Impronta: impronta(k), Nome: nome, Da: ora, IP: ip}
	for s.perID[v.ID] != nil {
		v.ID = nuovoID()
	}
	s.elenco[v.Impronta] = v
	s.perID[v.ID] = v
	s.potaLocked()
	return k, v
}

// potaLocked: l'elenco non cresce per sempre. Le chiavi valide non si tolgono mai (B-04: oltre il
// limite si rifiuta il nuovo, non si butta fuori chi c'è); si scordano solo le revocate più vecchie.
func (s *Server) potaLocked() {
	var valide, rev []*voceDisp
	for _, v := range s.elenco {
		if v.Revocata {
			rev = append(rev, v)
		} else {
			valide = append(valide, v)
		}
	}
	togli := func(l []*voceDisp, max int) {
		if len(l) <= max {
			return
		}
		sort.Slice(l, func(i, j int) bool { return piuRecente(l[j], l[i]) }) // i più vecchi prima
		for _, v := range l[:len(l)-max] {
			delete(s.elenco, v.Impronta)
			delete(s.perID, v.ID)
			s.chiudiFlussiLocked(v.ID)
		}
	}
	_ = valide
	togli(rev, maxRevocati)
}

func piuRecente(a, b *voceDisp) bool {
	ta, tb := a.Ultimo, b.Ultimo
	if ta.IsZero() {
		ta = a.Da
	}
	if tb.IsZero() {
		tb = b.Da
	}
	return ta.After(tb)
}

// CaricaElenco: l'elenco salvato (già tolto da DPAPI). Voci strane o rovinate si scartano.
func (s *Server) CaricaElenco(b []byte) {
	var f fileElenco
	if len(b) == 0 || json.Unmarshal(b, &f) != nil || f.V != 1 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range f.Disp {
		if v == nil || !IDValido(v.ID) || len(v.Impronta) != 43 || s.perID[v.ID] != nil || s.elenco[v.Impronta] != nil {
			continue
		}
		if raw, err := base64.RawURLEncoding.DecodeString(v.Impronta); err != nil || len(raw) != 32 {
			continue
		}
		if !nomiAmmessi[v.Nome] {
			v.Nome = "Telefono"
		}
		if len(v.IP) > 45 {
			v.IP = ""
		}
		s.elenco[v.Impronta] = v
		s.perID[v.ID] = v
		s.salvatoUltimo[v.ID] = v.Ultimo
	}
	s.potaLocked()
}

func (s *Server) elencoLocked() []byte {
	f := fileElenco{V: 1, Disp: []*voceDisp{}}
	for _, v := range s.elenco {
		c := *v
		f.Disp = append(f.Disp, &c)
	}
	sort.Slice(f.Disp, func(i, j int) bool { return f.Disp[i].ID < f.Disp[j].ID })
	b, _ := json.Marshal(f)
	return b
}

// salva: l'elenco a Tasso (che lo protegge con DPAPI e lo scrive). Uno alla volta, sempre l'ultimo.
func (s *Server) salva() {
	if s.o.Salva == nil {
		return
	}
	s.salvaMu.Lock()
	defer s.salvaMu.Unlock()
	s.mu.Lock()
	b := s.elencoLocked()
	s.mu.Unlock()
	err := s.o.Salva(b)
	if err != nil {
		s.log("Telecomando: elenco non salvato, collegamenti fermi: " + err.Error())
	}
	if s.guastoElenco.Swap(err != nil) != (err != nil) {
		s.cambiato() // la finestra di Tasso mostra (o toglie) l'avviso
	}
}

// Stacca revoca per sempre la chiave del dispositivo id (anche dopo il riavvio). Gli altri restano.
// nuovaQR (B-02): la chiave nuova del QR (il vecchio QR non apre più niente); "" = resta quella.
func (s *Server) Stacca(id, nuovaQR string) bool {
	s.mu.Lock()
	v := s.perID[id]
	if v == nil || v.Revocata {
		s.mu.Unlock()
		return false
	}
	if ChiaveValida(nuovaQR) {
		s.chiave = nuovaQR
		s.cod.Rinnova()
	}
	v.Revocata = true
	delete(s.avvisato, id)
	s.chiudiFlussiLocked(id)
	s.potaLocked()
	s.mu.Unlock()
	s.log("Telecomando: staccato " + v.Nome + " (" + id + ")")
	s.salva()
	s.fl.via(id)
	s.cambiato()
	return true
}

// Dispositivi: i dispositivi con la chiave valida, dal più recente. Collegato = ha fatto una
// richiesta negli ultimi secondi; Guarda = sta guardando lo schermo dal vivo.
func (s *Server) Dispositivi() []Dispositivo {
	s.mu.Lock()
	ora := time.Now()
	out := []Dispositivo{}
	for _, v := range s.elenco {
		if v.Revocata {
			continue
		}
		d := Dispositivo{ID: v.ID, IP: v.IP, Nome: v.Nome, Da: v.Da, Ultimo: v.Ultimo}
		d.Collegato = !v.Ultimo.IsZero() && ora.Sub(v.Ultimo) <= collegatoPer
		out = append(out, d)
	}
	s.mu.Unlock()
	for i := range out {
		out[i].Guarda = out[i].Collegato && ora.Sub(s.fl.ultimaPer(out[i].ID)) < vistaPer
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Ultimo.Equal(out[j].Ultimo) {
			return out[i].Ultimo.After(out[j].Ultimo)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Staccati: i dispositivi staccati ancora ricordati (chiave revocata), dal più recente. Per la
// finestra di Tasso: si vedono grigi, con "Togli dall'elenco".
func (s *Server) Staccati() []Dispositivo {
	s.mu.Lock()
	out := []Dispositivo{}
	for _, v := range s.elenco {
		if v.Revocata {
			out = append(out, Dispositivo{ID: v.ID, IP: v.IP, Nome: v.Nome, Da: v.Da, Ultimo: v.Ultimo, Staccato: true})
		}
	}
	s.mu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Ultimo.Equal(out[j].Ultimo) {
			return out[i].Ultimo.After(out[j].Ultimo)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Togli: dimentica un dispositivo STACCATO (solo quelli: un telefono con la chiave valida si stacca
// prima). La sua chiave non torna valida: per Tasso diventa una chiave sconosciuta, e il telefono
// rientra solo col QR attuale o col codice a 6 cifre, come tutti.
func (s *Server) Togli(id string) bool {
	s.mu.Lock()
	v := s.perID[id]
	if v == nil || !v.Revocata {
		s.mu.Unlock()
		return false
	}
	delete(s.elenco, v.Impronta)
	delete(s.perID, id)
	delete(s.avvisato, id)
	delete(s.salvatoUltimo, id)
	s.mu.Unlock()
	s.log("Telecomando: tolto dall'elenco " + v.Nome + " (" + id + ")")
	s.salva()
	s.cambiato()
	return true
}

// RiprovaSalva (B-05): se l'ultimo salvataggio dell'elenco non è riuscito, riprova (Tasso lo chiama
// ogni tanto): appena riesce, i collegamenti ripartono.
func (s *Server) RiprovaSalva() {
	if s.guastoElenco.Load() {
		s.salva()
	}
}
