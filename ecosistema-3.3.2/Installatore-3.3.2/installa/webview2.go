package installa

// Fix WebView2 (3.3.2, portatile di Sergio): la finestra dell'installatore restava nera per sempre.
// L'installatore gira da amministratore, ma msedgewebview2.exe gira con i diritti di un utente
// normale: nella cartella dei dati dentro %ProgramData%\TassoSetup (utenti: solo lettura) non poteva
// scrivere, Edge mostrava "non è in grado di leggere e scrivere nella directory dei dati" e non
// andava più avanti. Ora:
//  1. la cartella dei dati WebView2-* (solo quella) dà "modifica" all'utente collegato (mai a
//     Utenti o Everyone);
//  2. se la finestra non è pronta entro ScadenzaWebView2, si riprova UNA volta con una cartella in
//     %TEMP% (come le versioni di novembre); se non va nemmeno così, un messaggio semplice e uscita.
// Qui la logica che si prova anche senza Windows (go test).

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// ScadenzaWebView2: quanto aspetto al massimo che la WebView2 crei la finestra (controller).
const ScadenzaWebView2 = 25 * time.Second

// PrefissoDatiWebView2Temp: le cartelle di riserva in %TEMP% (come le versioni di novembre).
const PrefissoDatiWebView2Temp = "TassoSetup-" + PrefissoDatiWebView2

// PostoWebView2: dove creare la cartella dei dati di un tentativo.
type PostoWebView2 struct {
	Base     string // cartella dove crearla ("" = %TEMP%, come os.MkdirTemp)
	Prefisso string // inizio del nome (os.MkdirTemp aggiunge un numero)
	Protetta bool   // dentro %ProgramData%\TassoSetup: va dato "modifica" all'utente collegato
}

// PostiWebView2: i posti da provare, nell'ordine. Prima la cartella protetta (se c'è), poi, con
// riserva=true, %TEMP%. Senza cartella protetta resta solo %TEMP% (come prima).
func PostiWebView2(cartellaLavoro string, riserva bool) []PostoWebView2 {
	temp := PostoWebView2{Prefisso: PrefissoDatiWebView2Temp}
	if cartellaLavoro == "" {
		return []PostoWebView2{temp}
	}
	p := []PostoWebView2{{Base: cartellaLavoro, Prefisso: PrefissoDatiWebView2, Protetta: true}}
	if riserva {
		p = append(p, temp)
	}
	return p
}

// ProvaWebView2 prova i posti nell'ordine: crea la cartella dei dati (crea), apre la finestra
// (apri, che aspetta al massimo ScadenzaWebView2). Al primo che riesce si ferma. Restituisce la
// finestra, la cartella usata, tutte le cartelle create (da togliere all'uscita: quelle dei
// tentativi falliti possono essere ancora occupate da Edge) e, se nessuno riesce, l'ultimo errore.
// Ogni passo va nel diario.
func ProvaWebView2[F any](posti []PostoWebView2, crea func(PostoWebView2) (string, error),
	apri func(dati string) (F, error), diario func(string, ...any)) (finestra F, usata string, create []string, err error) {
	if len(posti) == 0 {
		return finestra, "", nil, errors.New("nessuna cartella per la WebView2")
	}
	for i, p := range posti {
		n := i + 1
		dove := p.Base
		if dove == "" {
			dove = "%TEMP%"
		}
		d, e := crea(p)
		if e != nil {
			err = fmt.Errorf("tentativo %d: cartella dei dati in %s non preparata: %w", n, dove, e)
			diario("WebView2 %v", err)
			continue
		}
		create = append(create, d)
		diario("WebView2 tentativo %d di %d: cartella dei dati %s", n, len(posti), d)
		inizio := time.Now()
		f, e := apri(d)
		if e == nil {
			diario("WebView2 tentativo %d riuscito in %.1f s", n, time.Since(inizio).Seconds())
			return f, d, create, nil
		}
		err = fmt.Errorf("tentativo %d non riuscito dopo %.1f s: %w", n, time.Since(inizio).Seconds(), e)
		diario("WebView2 %v", err)
	}
	return finestra, "", create, err
}

// sidAccount: il SID di un account di persona (locale, di dominio o account Microsoft:
// S-1-5-21-...; Microsoft Entra/Azure AD: S-1-12-1-...). Mai gruppi come Utenti (S-1-5-32-545),
// Everyone (S-1-1-0), Utenti autenticati (S-1-5-11) o SYSTEM (S-1-5-18).
var sidAccount = regexp.MustCompile(`^S-1-(5-21|12-1)(-[0-9]{1,10}){4}$`)

// SIDPersona: s è il SID di un account di una persona (vedi sidAccount).
func SIDPersona(s string) bool {
	return sidAccount.MatchString(s)
}

// ScegliSIDWebView2: a chi dare "modifica" sulla cartella dei dati della WebView2: l'utente di
// Esplora file della sessione (quello che vede la finestra) e, se non si sa, chi fa girare
// l'installatore (con l'UAC dello stesso account è lo stesso utente del token "non elevato").
// "" se nessuno dei due è un account di persona: allora la cartella protetta non si usa.
func ScegliSIDWebView2(sidSessione, sidMio string) string {
	for _, s := range []string{sidSessione, sidMio} {
		if SIDPersona(s) {
			return s
		}
	}
	return ""
}

// SDDLDatiWebView2: i permessi della sola cartella dei dati della WebView2 (protetti, non ereditati
// da TassoSetup): SYSTEM e Amministratori tutto, l'utente sid "modifica" (0x1301bf: leggere,
// scrivere, eseguire, cancellare), anche per i file e le cartelle dentro (OICI). Proprietario
// Amministratori. Errore se sid non è un account di persona.
func SDDLDatiWebView2(sid string) (string, error) {
	if !SIDPersona(sid) {
		return "", fmt.Errorf("SID %q non è un account di una persona", sid)
	}
	return "O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1301bf;;;" + sid + ")", nil
}

// ErroreEdge: una finestra è il messaggio d'errore di Edge (WebView2) del tentativo in corso:
// una finestra di dialogo di Windows (classe #32770) di msedgewebview2.exe, partito dopo l'inizio
// del tentativo (nato e inizio in nanosecondi; nato 0 = non si sa: allora no). Le finestre di
// altri programmi, o di WebView2 già aperte prima (Teams, Widget...), non si toccano.
func ErroreEdge(exe, classe string, nato, inizio int64) bool {
	return classe == "#32770" && strings.EqualFold(filepath.Base(strings.ReplaceAll(exe, `\`, "/")), "msedgewebview2.exe") &&
		nato > 0 && nato >= inizio
}
