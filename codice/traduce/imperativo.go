package traduce

// Istruzioni e obiettivi al "tu" (Tasso Traduce 0.17). Il traduttore veloce traduce gli ordini
// dei giochi con l'infinito dei manuali ("Premere Q per mostrare l'obiettivo", "Raggiungere il
// ponte", "Tenere premuto mentre si sterza"), mentre le frasi pronte e il correttore IA usano il
// tu ("Premi un tasto qualsiasi", "Tieni premuto per saltare"): nella stessa schermata si
// vedevano tutte e due. Qui l'infinito all'inizio della frase diventa imperativo, ma solo se la
// frase inglese comincia con un verbo di comando (elenco sotto) e l'italiano con un verbo che
// conosco: "Potere" (Power) o "Militare" restano come sono. Nella frase cambiata anche "vostro"
// diventa "tuo" ("Premere per sparare la vostra arma" -> "Premi per sparare la tua arma").

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// verbiComando: verbi inglesi con cui comincia un ordine o un obiettivo dei giochi.
var verbiComando = map[string]bool{}

func init() {
	for _, v := range strings.Fields(`press hold tap click use push pull reach follow find collect gather
	rotate move escape investigate deal equip unequip raise lower open close seek stand jump regroup search
	defeat kill destroy eliminate talk speak go return enter exit leave select choose aim shoot fire throw
	activate deactivate interact pick place put plant take grab drop give bring deliver repair build craft
	upgrade buy purchase sell save load continue resume retry restart confirm cancel apply reset show hide
	wait survive avoid dodge block parry attack heal rest sleep eat drink listen look watch inspect examine
	read write insert unlock lock change switch swap cycle sprint run walk crouch climb swim drive steer
	ride fly protect defend help rescue free chase catch capture get obtain complete finish clean check
	explore track mark call answer hack disable enable sneak drag spin light play try keep make stay come
	head travel cross meet join kick break carry lift scan locate retrieve recover destroy guard escort
	evade flee hunt fight beat clear secure survey prepare install grab release set`) {
		verbiComando[v] = true
	}
}

// imperativiIrregolari: infinito -> imperativo (tu) dei verbi che non seguono la regola.
var imperativiIrregolari = map[string]string{
	"andare": "vai", "fare": "fai", "dare": "dai", "stare": "stai", "dire": "di'", "tenere": "tieni",
	"venire": "vieni", "uscire": "esci", "scegliere": "scegli", "raccogliere": "raccogli",
	"togliere": "togli", "cogliere": "cogli", "accogliere": "accogli", "sciogliere": "sciogli",
	"porre": "poni", "riporre": "riponi", "deporre": "deponi", "trarre": "trai", "estrarre": "estrai",
	"condurre": "conduci", "ridurre": "riduci", "introdurre": "introduci", "bere": "bevi",
	"rimanere": "rimani", "salire": "sali", "trattenere": "trattieni", "mantenere": "mantieni",
	"ottenere": "ottieni", "sostenere": "sostieni", "intervenire": "intervieni", "riuscire": "riesci",
	"sedere": "siedi", "rivenire": "rivieni", "attenere": "attieni", "sapere": "sappi", "avere": "abbi",
	"essere": "sii", "ricomparire": "ricompari", "apparire": "appari",
}

// verbiInIsc: verbi in -ire che fanno "-isci" ("finire" -> "finisci").
var verbiInIsc = map[string]bool{}

func init() {
	for _, v := range strings.Fields(`finire colpire pulire ripulire costruire ricostruire gestire inserire
	stabilire unire riunire definire impedire fornire guarire restituire sostituire distribuire custodire
	agire reagire capire punire ferire demolire abolire arricchire esaurire favorire garantire trasferire
	preferire sparire spedire svanire smaltire approfondire indebolire stupire contribuire istruire
	obbedire ubbidire tradire rifornire colorire ammonire interagire`) {
		verbiInIsc[v] = true
	}
}

// verbiItaliani: gli infiniti che cambio (verbi dei comandi dei giochi, con quelli irregolari e
// in -isc). Un infinito fuori elenco resta com'è: meglio l'infinito che un nome storpiato.
var verbiItaliani = map[string]bool{}

func init() {
	for _, v := range strings.Fields(`premere toccare cliccare usare utilizzare spingere tirare raggiungere
	seguire trovare raccogliere ruotare girare spostare muovere sfuggire scappare fuggire evadere indagare
	investigare infliggere equipaggiare alzare sollevare abbassare aprire chiudere cercare saltare
	riorganizzare raggrupparsi sconfiggere uccidere distruggere eliminare parlare tornare ritornare entrare
	lasciare abbandonare selezionare mirare sparare lanciare attivare disattivare interagire prendere
	posizionare piazzare collocare mettere piantare afferrare consegnare portare riparare creare
	fabbricare potenziare migliorare acquistare comprare vendere salvare caricare continuare riprendere
	riprovare ricominciare confermare annullare applicare ripristinare mostrare visualizzare nascondere
	attendere aspettare sopravvivere evitare schivare bloccare parare attaccare curare riposare dormire
	mangiare ascoltare guardare osservare ispezionare esaminare leggere scrivere sbloccare cambiare
	passare scattare correre camminare accovacciarsi arrampicarsi scalare nuotare guidare sterzare
	cavalcare volare proteggere difendere aiutare salvare liberare inseguire catturare recuperare
	completare controllare esplorare seguire tracciare segnare chiamare rispondere hackerare abilitare
	disabilitare intrufolarsi trascinare accendere spegnere giocare provare dirigersi viaggiare
	attraversare incontrare unirsi calciare rompere trasportare individuare localizzare scortare cacciare
	combattere battere liberare preparare installare rilasciare nascondersi avvicinarsi allontanarsi
	muoversi spostarsi abbassarsi curarsi prepararsi difendersi proteggersi sbrigarsi fermarsi fermare
	rilassarsi riposarsi tuffarsi lanciarsi arrendersi mettersi tenersi sedersi alzarsi scendere salire
	scoprire inviare mandare ricaricare impugnare indossare togliere scegliere tenere andare fare dare
	stare venire uscire porre rimanere ottenere mantenere sedere impostare`) {
		verbiItaliani[v] = true
	}
	for v := range imperativiIrregolari {
		verbiItaliani[v] = true
	}
	for v := range verbiInIsc {
		verbiItaliani[v] = true
	}
}

// imperativoDi: l'imperativo (tu) di un infinito in minuscolo; "" se non lo so fare.
func imperativoDi(inf string) string {
	if !verbiItaliani[inf] {
		return ""
	}
	if v, ok := imperativiIrregolari[inf]; ok {
		return v
	}
	// riflessivi: "nascondersi" -> "nasconditi", "avvicinarsi" -> "avvicinati"
	if strings.HasSuffix(inf, "si") && len(inf) > 5 {
		base := strings.TrimSuffix(inf, "si") + "e" // "nasconder" + "e"
		if irr, ok := imperativiIrregolari[base]; ok {
			return strings.TrimSuffix(irr, "'") + "ti" // "tenersi" -> "tieniti", "sedersi" -> "siediti"
		}
		im := imperativoRegolare(base)
		if im == "" {
			return ""
		}
		return im + "ti"
	}
	return imperativoRegolare(inf)
}

// imperativoDaVoi: l'imperativo col voi ("raggiungete", "seguite", "premete") diventa col tu.
func imperativoDaVoi(p string) string {
	// riflessivi col voi: "godetevi" -> "goditi", "preparatevi" -> "preparati"
	for _, c := range [][2]string{{"atevi", "are"}, {"etevi", "ere"}, {"itevi", "ire"}} {
		if strings.HasSuffix(p, c[0]) && len(p) > 7 {
			inf := strings.TrimSuffix(p, c[0]) + c[1]
			im := imperativoDi(inf)
			if im == "" {
				im = imperativoRegolare(inf) // "-atevi" è sempre un verbo, anche fuori dall'elenco
			}
			if im == "" {
				return ""
			}
			return strings.TrimSuffix(im, "'") + "ti"
		}
	}
	for _, c := range [][2]string{{"ate", "are"}, {"ete", "ere"}, {"ite", "ire"}} {
		if strings.HasSuffix(p, c[0]) && len(p) > 5 {
			return imperativoDi(strings.TrimSuffix(p, c[0]) + c[1])
		}
	}
	return ""
}

func imperativoRegolare(inf string) string {
	switch {
	case strings.HasSuffix(inf, "are"):
		return strings.TrimSuffix(inf, "re") // "premare" non c'è: "toccare" -> "tocca"
	case strings.HasSuffix(inf, "ere"):
		return strings.TrimSuffix(inf, "ere") + "i" // "premere" -> "premi"
	case strings.HasSuffix(inf, "ire"):
		if verbiInIsc[inf] {
			return strings.TrimSuffix(inf, "ire") + "isci"
		}
		return strings.TrimSuffix(inf, "ire") + "i" // "seguire" -> "segui"
	}
	return ""
}

// primaParolaEn: la prima parola di sole lettere della frase inglese, in minuscolo.
func primaParolaEn(s string) string {
	for _, w := range strings.Fields(s) {
		w = strings.TrimFunc(w, func(r rune) bool { return !unicode.IsLetter(r) })
		if w != "" {
			return strings.ToLower(w)
		}
	}
	return ""
}

// comandoInglese: la frase inglese comincia con un verbo di comando con la maiuscola ("Press",
// "Reach the bridge", "HOLD"). Con la minuscola è il seguito di una frase spezzata ("…you can" /
// "hold a maximum of 200 rupees"), non un ordine.
func comandoInglese(s string) bool {
	i := strings.IndexFunc(s, unicode.IsLetter)
	if i < 0 {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s[i:])
	return unicode.IsUpper(r) && verbiComando[primaParolaEn(s)]
}

// conMaiuscoleDi: nuova con le maiuscole di vecchia (TUTTO MAIUSCOLO, Iniziale, minuscolo).
func conMaiuscoleDi(vecchia, nuova string) string {
	r := []rune(vecchia)
	if len(r) > 1 && vecchia == strings.ToUpper(vecchia) {
		return strings.ToUpper(nuova)
	}
	if len(r) > 0 && unicode.IsUpper(r[0]) {
		q := []rune(nuova)
		q[0] = unicode.ToUpper(q[0])
		return string(q)
	}
	return nuova
}

var (
	possessiviTu    = map[string]string{"vostro": "tuo", "vostra": "tua", "vostri": "tuoi", "vostre": "tue"}
	rePossessivoVoi = regexp.MustCompile(`(?i)\bvostr[oaie]\b`)
)

// fraseAlTu: una frase italiana che comincia con l'infinito diventa all'imperativo; ok=false se
// non comincia con un infinito che conosco.
func fraseAlTu(f string) (string, bool) {
	// la prima parola, lasciando com'è quello che sta prima (virgolette, trattino del dialogo)
	i := strings.IndexFunc(f, unicode.IsLetter)
	if i < 0 {
		return f, false
	}
	j := i
	for j < len(f) {
		r, n := utf8.DecodeRuneInString(f[j:])
		if !unicode.IsLetter(r) {
			break
		}
		j += n
	}
	parola := f[i:j]
	im := imperativoDi(strings.ToLower(parola))
	if im == "" {
		im = imperativoDaVoi(strings.ToLower(parola)) // "Raggiungete il vostro appartamento"
	}
	if im == "" {
		return f, false
	}
	resto := rePossessivoVoi.ReplaceAllStringFunc(f[j:], func(m string) string {
		return conMaiuscoleDi(m, possessiviTu[strings.ToLower(m)])
	})
	return f[:i] + conMaiuscoleDi(parola, im) + resto, true
}

// istruzioniAlTu: applica fraseAlTu alle frasi italiane che traducono un comando inglese. Se le
// frasi sono tante quante in inglese si guardano una per una ("Tap Q to throw. Hold to aim."),
// se no solo la prima.
func istruzioniAlTu(en, it string) string {
	fe, fi := frasiDi(strings.TrimSpace(en)), frasiDi(strings.TrimSpace(it))
	if len(fe) == 0 || len(fi) == 0 {
		return it
	}
	cambiata := false
	for k := range fi {
		var fraseEn string
		switch {
		case len(fe) == len(fi):
			fraseEn = fe[k]
		case k == 0:
			fraseEn = fe[0]
		default:
			continue
		}
		if strings.HasSuffix(strings.ToLower(primaParolaEn(fraseEn)), "ing") || !comandoInglese(fraseEn) {
			continue
		}
		if nuova, ok := fraseAlTu(fi[k]); ok {
			fi[k], cambiata = nuova, true
		}
	}
	if !cambiata {
		return it
	}
	return strings.Join(fi, " ")
}
