package main

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// 3.3.4 (Sergio: la barra degli aggiornamenti dei programmi resta ferma per minuti con i programmi
// grossi). La barra avanza solo a programma finito; qui si legge l'uscita di winget mentre lavora,
// per dire anche a che punto è il programma in corso: "Sto scaricando… 12.3 MB / 85.4 MB (14%)" e
// "Sto installando…". Solo numeri che winget scrive davvero: se non li scrive resta la sola fase, e
// se non si capisce nemmeno quella la pagina dice "in corso" come prima. Niente stime.
//
// Cosa scrive winget (uguale in tutte le lingue, perciò si riconosce senza leggere le frasi):
//   - la riga dello scaricamento contiene l'indirizzo (https://…);
//   - la barra dello scaricamento finisce con "12.3 MB / 85.4 MB" (unità B, KB, MB, GB);
//   - alcune installazioni (pacchetti dello Store) scrivono una barra con la percentuale ("45%");
//   - finito lo scaricamento arrivano di nuovo righe di testo (impronta controllata, installazione avviata).

var (
	reWingetPezzi = regexp.MustCompile(`(\d{1,7}(?:[.,]\d{1,3})?)\s?(B|KB|MB|GB)\s?/\s?(\d{1,7}(?:[.,]\d{1,3})?)\s?(B|KB|MB|GB)\s*$`)
	reWingetPct   = regexp.MustCompile(`(?:^|[^\d.,])(\d{1,3})\s?%\s*$`)
)

// wingetAvanza: a che punto è il programma che winget sta aggiornando adesso (uno alla volta).
type wingetAvanza struct {
	fase   string // "" non si sa, "scarico", "installo"
	pct    int    // -1 = winget non l'ha detto
	fatto  string // "12.3 MB", come lo scrive winget
	totale string
}

func nuovoWingetAvanza() *wingetAvanza { return &wingetAvanza{pct: -1} }

func wingetUnita(u string) float64 {
	switch u {
	case "KB":
		return 1 << 10
	case "MB":
		return 1 << 20
	case "GB":
		return 1 << 30
	}
	return 1
}

// riga: una riga dell'uscita di winget. Restituisce i dati per la pagina se è cambiato qualcosa
// da mostrare, se no nil.
func (a *wingetAvanza) riga(l string) map[string]interface{} {
	l = strings.TrimSpace(l)
	if l == "" || len(l) > 400 {
		return nil
	}
	prima := *a
	lettere := 0
	for _, r := range l {
		if unicode.IsLetter(r) {
			lettere++
		}
	}
	switch m := reWingetPezzi.FindStringSubmatch(l); {
	case m != nil:
		f, e1 := strconv.ParseFloat(strings.Replace(m[1], ",", ".", 1), 64)
		t, e2 := strconv.ParseFloat(strings.Replace(m[3], ",", ".", 1), 64)
		f, t = f*wingetUnita(m[2]), t*wingetUnita(m[4])
		if e1 != nil || e2 != nil || t <= 0 || f < 0 || f > t*1.01 {
			return nil // numeri che non tornano: non si mostrano
		}
		a.fase, a.fatto, a.totale = "scarico", m[1]+" "+m[2], m[3]+" "+m[4]
		a.pct = int(f * 100 / t)
		if a.pct > 100 {
			a.pct = 100
		}
	case strings.Contains(l, "https://") || strings.Contains(l, "http://"):
		a.fase, a.pct, a.fatto, a.totale = "scarico", -1, "", ""
	case lettere == 0 && reWingetPct.MatchString(l):
		n, _ := strconv.Atoi(reWingetPct.FindStringSubmatch(l)[1])
		if n > 100 {
			return nil
		}
		// la percentuale da sola (senza MB) winget la scrive per le installazioni; durante lo
		// scaricamento con i MB resta quella calcolata dai MB
		if a.fase == "scarico" && a.fatto != "" {
			return nil
		}
		a.pct = n
	case lettere >= 3 && a.fase == "scarico":
		// dopo lo scaricamento winget torna a scrivere frasi: controlla il file e avvia l'installazione
		a.fase, a.pct, a.fatto, a.totale = "installo", -1, "", ""
	default:
		return nil
	}
	if *a == prima {
		return nil
	}
	return map[string]interface{}{"fase": a.fase, "pct": a.pct, "fatto": a.fatto, "totale": a.totale}
}
