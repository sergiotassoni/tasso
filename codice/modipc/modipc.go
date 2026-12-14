// Package modipc: le regole delle modalità del PC (Normale, Gaming, FPS competitivo, Film, Silenzioso)
// che non dipendono da Windows. Le usano tutti i posti da cui si cambia modalità a mano: la finestra
// di Tasso (Home e Avvio del PC), Tasso Island e il menu dell'icona vicino all'orologio. Così i
// controlli sono gli stessi dappertutto e nessun posto mostra una modalità diversa dagli altri.
package modipc

// Modo: una modalità del PC. Nome è il nome italiano (si traduce con il dizionario).
type Modo struct {
	ID, Nome string
}

// Tutti: le modalità nell'ordine in cui si vedono (finestra, isola, menu dell'icona).
var Tutti = []Modo{
	{"normale", "Normale"}, {"gaming", "Gaming"}, {"fps", "FPS competitivo"}, {"film", "Film"}, {"silenzioso", "Silenziosa"},
}

// Valido: id è una delle modalità.
func Valido(id string) bool {
	for _, m := range Tutti {
		if m.ID == id {
			return true
		}
	}
	return false
}

// Nome: il nome italiano della modalità ("" se non c'è).
func Nome(id string) string {
	for _, m := range Tutti {
		if m.ID == id {
			return m.Nome
		}
	}
	return ""
}

// PerGiocare: Gaming e FPS competitivo, le due modalità da gioco (in Tasso Ufficio non si scelgono).
func PerGiocare(id string) bool { return id == "gaming" || id == "fps" }

// Visibili: le modalità da mostrare. In Gaming tutte e cinque (Sergio, 3.3.2: prima Gaming e FPS si
// vedevano solo accese, ed erano "un po' nascoste"). In Ufficio Gaming e FPS si vedono solo se sono
// accese adesso (così si vede qual è e si può tornare a Normale).
func Visibili(ufficio bool, attuale string) []Modo {
	out := make([]Modo, 0, len(Tutti))
	for _, m := range Tutti {
		if ufficio && PerGiocare(m.ID) && m.ID != attuale {
			continue
		}
		out = append(out, m)
	}
	return out
}

// Stato: quello che può impedire di cambiare modalità adesso.
type Stato struct {
	Ufficio  bool   // Tasso è in modalità Ufficio
	Spento   bool   // Tasso è spento (interruttore "Tasso è acceso")
	Riunione bool   // la Modalità riunione è accesa (notifiche e alimentazione le ha messe lei)
	Prova    string // il Test Boost è in corso: il suo messaggio (boostpiu.ProvaBlocca), "" se no
	InCorso  string // una modalità si sta già mettendo: quale ("" se nessuna)
	Boost    bool   // giro 12 (G12-02): il Boost è acceso (a mano o una partita col Boost automatico)
}

// Messaggi (in italiano: si traducono con il dizionario, sezione "go").
const (
	MsgSconosciuta = "Modalità sconosciuta"
	MsgSpento      = "Tasso è spento: riaccendilo per cambiare modalità."
	MsgRiunione    = "La Modalità riunione è accesa: cambia modalità quando la chiamata è finita."
	MsgUfficio     = "In Tasso Ufficio le modalità Gaming e FPS competitivo non ci sono: per giocare passa a Tasso Gaming."
	MsgInCorso     = "Sto già cambiando modalità: un attimo."
	// giro 12 (G12-02): il Boost è acceso e adesso non si può spegnere (Test Boost in corso).
	MsgBoostAcceso = "Il Boost è acceso: quando il Test Boost ha finito premi \"Rimetti com'era\", poi scegli la modalità."
	// giro 12 (G12-02): Tasso ha spento il Boost (come "Rimetti com'era") e messo la modalità scelta.
	// {0} = il nome della modalità (tradotto a parte).
	MsgBoostSpento = "Ho spento il Boost e messo la modalità {0}"
	// giro 12 (G12-02): spegnendo il Boost si spegne anche il Boost automatico (come "Rimetti com'era").
	MsgBoostAutoSpento = "Anche il Boost automatico è spento: lo riaccendi dalla pagina Boost."
	// giro 12 (G12-02): il Boost non si è spento del tutto: la modalità non è stata cambiata.
	MsgBoostNonSpento = "Non sono riuscito a spegnere del tutto il Boost: la modalità non è cambiata. Premi \"Rimetti com'era\", poi scegli la modalità."
)

// Blocco: perché adesso non si può mettere la modalità id ("" = si può). Lo stesso controllo per la
// finestra, l'isola e il menu dell'icona: se dice di no, la modalità non cambia.
func Blocco(id string, s Stato) string {
	switch {
	case !Valido(id):
		return MsgSconosciuta
	case s.Spento:
		return MsgSpento
	case s.Prova != "":
		if s.Boost && !PerGiocare(id) {
			return MsgBoostAcceso // il Boost acceso non si può spegnere durante il Test Boost
		}
		return s.Prova
	case s.Riunione:
		return MsgRiunione
	case s.Ufficio && PerGiocare(id):
		return MsgUfficio
	case s.InCorso != "":
		return MsgInCorso
	}
	return ""
}

// SpegniPrimaIlBoost (giro 12, G12-02): la modalità id si mette spegnendo PRIMA il Boost (come "Rimetti
// com'era", con tutto rimesso a posto). Il Boost tiene il PC al massimo: con Normale, Film o Silenziosa
// sopra resterebbero accese due cose che vogliono il contrario, e la modalità scelta non si vedrebbe.
// Gaming e FPS competitivo vanno d'accordo con il Boost: lì il Boost resta.
func SpegniPrimaIlBoost(id string, s Stato) bool {
	return s.Boost && !PerGiocare(id) && Blocco(id, s) == ""
}

// RimettiDopoBoost (giro 12, G12-02, fratello in boost.go:restoreBoostMode): spegnendo il Boost si rimette
// la modalità di prima (prev) solo se quella di adesso (cur) è ancora quella messa per giocare (Gaming, o
// target della modalità gioco automatica). Con sempre (la Gaming del Boost è partita a metà e la modalità
// di prima non si è potuta rimettere) solo se la modalità di adesso è ancora quella di prima: se nel
// frattempo l'utente ne ha scelta un'altra (es. Silenziosa), resta la sua.
func RimettiDopoBoost(cur, target, prev string, sempre bool) bool {
	if prev == "" {
		return false
	}
	return cur == "gaming" || (target != "" && cur == target) || (sempre && cur == prev)
}

// GiocoNuovoCambia (giro 12, G12-02, fratello in extras.go:gameTick): con la modalità gioco automatica,
// cambiando gioco si mette la modalità del gioco nuovo (target) solo se l'utente non ne ha scelta una a
// mano durante la partita (aMano) e, se la partita aveva già cambiato modalità (prima != ""), solo se
// quella di adesso (cur) è ancora quella messa per la partita (Gaming o vecchioTarget). Così una
// Silenziosa scelta a mano durante la partita non sparisce da sola.
func GiocoNuovoCambia(cur, target, vecchioTarget, prima string, aMano bool) bool {
	if cur == target || aMano {
		return false
	}
	if prima != "" {
		return cur == "gaming" || (vecchioTarget != "" && cur == vecchioTarget)
	}
	return true
}

// Accesa: la frase di conferma breve ("Modalità Film accesa"), in italiano. La parte variabile è il
// nome: chi la mostra traduce la frase con {0} e il nome a parte.
const MsgAccesa = "Modalità {0} accesa"
