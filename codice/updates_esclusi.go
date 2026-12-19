package main

// 3.3.2: i programmi a cui l'utente ha tolto la spunta in "Aggiornamenti dei programmi" restano
// senza spunta (Settings.UpdEsclusi). Prima erano nel localStorage della pagina, che però è caricata
// con SetHtml (NavigateToString: origine about:blank, niente localStorage): la scelta si perdeva.
//
// Le chiavi riguardano un solo programma (giro 4, G4-03; giro 5, G5-03): con l'id di winget l'id
// (es. "Certum.proCertumSmartSign") e "f:" + nome esatto|versione|fonte (vale solo quando winget non dà
// l'id, mai per un programma con un altro id). Senza id "e:…": quando poi winget dà l'id dello stesso
// programma la pagina salva l'id e la "e:" diventa "f:". Mai il nome senza numeri (Python 3.11
// toglieva Python 3.12).
// "n:" e "x:" (nome senza numeri) restano solo per toglierle, se c'erano dalla 3.3.2 di prova.

import (
	"regexp"
	"strings"
	"sync"
	"unicode/utf8"
)

// P76 (3.3.3): il programma per la firma digitale (proCertum SmartSign, SimplySign Desktop) è escluso di
// base: aggiornarlo mentre si firma interrompe la firma. Non si scrive niente in settings.json (gli
// aggiornamenti non cambiano le scelte degli utenti): l'esclusione è "virtuale", aggiunta all'elenco
// che va alla pagina. Se l'utente rimette la spunta si ricorda "+:" + id e da lì vale la sua scelta.
var updFirmaRe = regexp.MustCompile(`(?i)procertum|simply\s*sign|\bcertum\b`)

const updInclusoPre = "+:" // "+:id": l'utente ha rimesso la spunta a un programma escluso di base

var (
	updFirmaMu  sync.Mutex
	updFirmaIds []string // id (minuscoli) dei programmi per la firma nell'ultimo elenco letto
)

// updFirma: il programma (nome e id di winget) è quello per la firma digitale?
func updFirma(nome, id string) bool { return updFirmaRe.MatchString(nome + " " + id) }

// updFirmaRicorda: dall'ultimo elenco (updatesList) gli id dei programmi per la firma.
func updFirmaRicorda(ids []string) {
	updFirmaMu.Lock()
	updFirmaIds = append([]string{}, ids...)
	updFirmaMu.Unlock()
}

// updEsclusoDiBase: id di un programma per la firma che l'utente non ha rimesso fra quelli da aggiornare.
func updEsclusoDiBase(elenco []string, id string) bool {
	id = strings.ToLower(strings.TrimSpace(id))
	if id == "" {
		return false
	}
	updFirmaMu.Lock()
	trovato := false
	for _, f := range updFirmaIds {
		if f == id {
			trovato = true
			break
		}
	}
	updFirmaMu.Unlock()
	if !trovato {
		return false
	}
	for _, e := range elenco {
		if strings.EqualFold(e, updInclusoPre+id) {
			return false
		}
	}
	return true
}

const updEsclusiMax = 500

// updChiaveValida: niente vuoti, niente troppo lunghi, niente caratteri di controllo né "…".
func updChiaveValida(k string) bool {
	if k == "" || len(k) > 260 || !utf8.ValidString(k) || strings.ContainsRune(k, '…') {
		return false
	}
	for _, r := range k {
		if r < 32 || r == 127 {
			return false
		}
	}
	for _, pre := range []string{"n:", "x:", "e:", "f:"} {
		if n, ok := strings.CutPrefix(k, pre); ok {
			return strings.Trim(n, " |") != ""
		}
	}
	return true
}

// updEsclusiCambia: toglie (fuori=true) o rimette (fuori=false) le chiavi nell'elenco. Gli id di
// winget non distinguono maiuscole e minuscole: il confronto neanche.
func updEsclusiCambia(elenco, chiavi []string, fuori bool) []string {
	var buone []string
	for _, k := range chiavi {
		k = strings.TrimSpace(k)
		if updChiaveValida(k) {
			buone = append(buone, k)
		}
	}
	nuovo := make([]string, 0, len(elenco)+len(buone))
	for _, e := range elenco {
		tieni := true
		for _, k := range buone {
			if strings.EqualFold(e, k) {
				tieni = false // tolta qui: se va esclusa la rimetto in fondo (la più recente)
				break
			}
		}
		if tieni {
			nuovo = append(nuovo, e)
		}
	}
	if fuori {
		for _, k := range buone {
			doppio := false
			for _, e := range nuovo {
				if strings.EqualFold(e, k) {
					doppio = true
					break
				}
			}
			if !doppio {
				nuovo = append(nuovo, k)
			}
		}
	}
	if len(nuovo) > updEsclusiMax {
		nuovo = nuovo[len(nuovo)-updEsclusiMax:]
	}
	return nuovo
}

// updEscludi / updIncludi: dalla pagina (goUpdEscludi / goUpdIncludi). "ok" oppure il messaggio
// per chi non riesce a salvare (disco pieno): in memoria la scelta vale lo stesso fino alla chiusura.
func updEscludi(chiavi []string) string { return updEsclusiSalva(chiavi, true) }
func updIncludi(chiavi []string) string { return updEsclusiSalva(chiavi, false) }

func updEsclusiSalva(chiavi []string, fuori bool) string {
	if len(chiavi) > 4 {
		chiavi = chiavi[:4] // un programma: id, nome esatto (e le due chiavi vecchie da togliere), niente di più
	}
	// P76: per un programma escluso di base la scelta dell'utente si ricorda con "+:" + id (rimesso) o
	// togliendo "+:" + id (tolto di nuovo).
	var piu []string
	for _, k := range chiavi {
		k = strings.ToLower(strings.TrimSpace(k))
		if k != "" && !strings.Contains(k, ":") && updFirmaNota(k) {
			piu = append(piu, updInclusoPre+k)
		}
	}
	if updateSettings(func(s *Settings) {
		s.UpdEsclusi = updEsclusiCambia(s.UpdEsclusi, chiavi, fuori)
		if len(piu) > 0 {
			s.UpdEsclusi = updEsclusiCambia(s.UpdEsclusi, piu, !fuori)
		}
	}) {
		return "ok"
	}
	return trGo(msgSalvaImpossibile)
}

// updEsclusiElenco: una copia dell'elenco per la pagina.
// P76: senza le chiavi "+:" e con gli id dei programmi per la firma esclusi di base.
func updEsclusiElenco() []string {
	setMu.Lock()
	el := append([]string{}, settings.UpdEsclusi...)
	setMu.Unlock()
	out := make([]string, 0, len(el)+2)
	for _, e := range el {
		if !strings.HasPrefix(e, updInclusoPre) {
			out = append(out, e)
		}
	}
	updFirmaMu.Lock()
	firma := append([]string{}, updFirmaIds...)
	updFirmaMu.Unlock()
	for _, id := range firma {
		if !updEsclusoDiBase(el, id) {
			continue
		}
		gia := false
		for _, e := range out {
			if strings.EqualFold(e, id) {
				gia = true
				break
			}
		}
		if !gia {
			out = append(out, id)
		}
	}
	return out
}

// updFirmaNota: l'id è di un programma per la firma visto nell'ultimo elenco.
func updFirmaNota(id string) bool {
	updFirmaMu.Lock()
	defer updFirmaMu.Unlock()
	for _, f := range updFirmaIds {
		if f == id {
			return true
		}
	}
	return false
}

// srcTesto (correzioni-5): la fonte di winget ("winget", "msstore") come testo. Se PowerShell la passa come
// oggetto ({"value": "winget", ...}) si prende il testo; altro (numeri, elenchi, niente) = "". Prima la
// pagina la riceveva come oggetto e la chiave salvata finiva con "|[object object]".
func srcTesto(v interface{}) string {
	switch x := v.(type) {
	case string:
		return x
	case map[string]interface{}:
		if s, ok := x["value"].(string); ok {
			return s
		}
	}
	return ""
}
