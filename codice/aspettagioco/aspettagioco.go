// Package aspettagioco: le regole (senza Windows) per i pulsanti di Tasso che vogliono il gioco
// aperto e davanti (Test Boost, Misura FPS, "Traduci solo una zona", "Scegli dove sta la chat").
//
// Il problema (visto da Sergio con League of Legends, 3.3.2): premi il pulsante in Tasso, quindi
// in quel momento davanti c'è Tasso e non il gioco. Un gioco a schermo intero lasciato con Alt+Tab
// si riduce a icona (o nasconde la finestra), e Tasso diceva "Apri prima il gioco". Adesso:
//   - al clic il gioco si riconosce anche con la finestra ridotta a icona o nascosta (Conta);
//   - se il gioco non è davanti, Tasso dice "Torna nel gioco: lo aspetto per 20 secondi" e lo cerca
//     ogni secondo (Aspetta); la misura parte solo quando il gioco è davanti.
//
// Gira anche su Linux: go test ./aspettagioco/
package aspettagioco

import "time"

// Secondi: quanto Tasso aspetta che torni nel gioco dopo il clic.
const Secondi = 20

// Passo: ogni quanto Tasso guarda se il gioco è tornato davanti.
const Passo = time.Second

// MsgAspetto: la frase mentre Tasso aspetta il gioco (tradotta in i18n, sezione "go").
const MsgAspetto = "Torna nel gioco: lo aspetto per 20 secondi."

// Aspetta chiama guarda subito e poi ogni passo, finché guarda dice "trovato" o finché passa durata
// (l'ultimo controllo è proprio alla fine dell'attesa). dorme nel programma è time.Sleep (nei test
// è finto). fermo (se non è nil) interrompe l'attesa: per esempio Tasso messo in pausa.
// Restituisce true se il gioco è stato trovato.
func Aspetta(durata, passo time.Duration, guarda func() bool, fermo func() bool, dorme func(time.Duration)) bool {
	if passo <= 0 {
		passo = Passo
	}
	giri := int(durata / passo)
	for i := 0; ; i++ {
		if guarda() {
			return true
		}
		if i >= giri || (fermo != nil && fermo()) {
			return false
		}
		dorme(passo)
	}
}

// Finestra: quello che serve sapere di una finestra per dire se il suo programma è "aperto".
type Finestra struct {
	Visibile bool  // IsWindowVisible
	Icona    bool  // IsIconic (ridotta a icona)
	W, H     int32 // larghezza e altezza (GetWindowRect)
}

// Conta: come conta una finestra per riconoscere un gioco aperto.
//   - grande: la regola di sempre (runningGame): visibile e grande, oppure visibile e ridotta a icona;
//   - ridotta: solo per il clic su un pulsante: ridotta a icona o grande ma nascosta (un gioco a
//     schermo intero esclusivo lasciato con Alt+Tab). Non vale per le finestre piccole nascoste,
//     che hanno quasi tutti i programmi.
//
// Una finestra grande non è anche "ridotta".
func Conta(f Finestra, minW, minH int32) (grande, ridotta bool) {
	big := f.W >= minW && f.H >= minH
	if f.Visibile && (f.Icona || big) {
		return true, false
	}
	return false, f.Icona || big
}

// AlClic: il gioco riconosciuto al clic. Vince quello con la finestra grande (la regola di sempre);
// se non c'è, quello con la finestra ridotta a icona o nascosta. "" = nessun gioco.
func AlClic(aperto, ridotto string) string {
	if aperto != "" {
		return aperto
	}
	return ridotto
}

// MinW, MinH: una finestra "grande" (quella di un gioco; gli helper e le finestrelle sono più piccoli).
// La stessa misura di runningGame (pidsWithBigWindow).
const (
	MinW int32 = 640
	MinH int32 = 400
)

// DavantiGrande (giro 10, G10-06): la finestra in primo piano vale come "il gioco è davanti" solo se è
// visibile, non ridotta a icona e grande (la regola di runningGame). Una finestrella di un programma
// d'appoggio nella cartella del gioco (crash reporter, overlay, launcher piccolo) non vale.
func DavantiGrande(f Finestra) bool {
	grande, _ := Conta(f, MinW, MinH)
	return grande && !f.Icona
}

// DaAspettare: serve l'attesa? Sì se il gioco non è già davanti (nemmeno uno nuovo).
func DaAspettare(davanti string) bool { return davanti == "" }
