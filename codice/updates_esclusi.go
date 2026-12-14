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
	"strings"
	"unicode/utf8"
)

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
	if updateSettings(func(s *Settings) { s.UpdEsclusi = updEsclusiCambia(s.UpdEsclusi, chiavi, fuori) }) {
		return "ok"
	}
	return trGo(msgSalvaImpossibile)
}

// updEsclusiElenco: una copia dell'elenco per la pagina.
func updEsclusiElenco() []string {
	setMu.Lock()
	defer setMu.Unlock()
	return append([]string{}, settings.UpdEsclusi...)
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
