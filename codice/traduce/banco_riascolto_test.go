package traduce

// Banco di riascolto (0.17): le righe vere dei report del banco video (r1–r7, OCR di Windows su
// 45 minuti di gameplay di molti giochi) ripassano per le regole che lavorano sul testo, senza
// Windows: frasi pronte, ritocchi della traduzione, righe tronche. Serve a misurare prima/dopo.
// Gira solo con TASSO_RIGHE=<file json> (estratto dai report con uno script fuori dal repo):
// [{"en": "...", "it": "...", "fonte": "Mozilla", "motivo": "..."}].

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
)

type rigaRiascolto struct {
	En, It, Fonte, Motivo string
}

func TestBancoRiascolto(t *testing.T) {
	f := os.Getenv("TASSO_RIGHE")
	if f == "" {
		t.Skip("TASSO_RIGHE non impostato")
	}
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	var righe []rigaRiascolto
	if err := json.Unmarshal(b, &righe); err != nil {
		t.Fatal(err)
	}
	caricaCataloghi()
	viste := map[string]bool{}
	var mostrate, motore, cambiate, infinitoPrima, infinitoDopo, tronche, tenute, catalogo int
	var esempi, esTronche []string
	for _, r := range righe {
		k := r.En + "\x00" + r.It
		if viste[k] {
			continue
		}
		viste[k] = true
		if r.It == "" {
			continue
		}
		mostrate++
		if _, ok := fraseMenuConNumero(r.En); ok {
			catalogo++
		}
		if w := strings.Fields(r.En); len(w) >= 2 && finisceSospesa(r.En) && !strings.ContainsAny(r.En[len(r.En)-1:], ".!?:;") {
			tronche++
			if fraseTroncata(Blocco{Testo: r.En, Righe: 1}) != "" && fraseTroncata(Blocco{Testo: r.En, Righe: 2}) != "" {
				tenute++
			} else {
				esTronche = append(esTronche, r.En)
			}
		}
		if r.Fonte != "Mozilla" && r.Fonte != "memoria" {
			continue
		}
		motore++
		dopo := correggiTerminiFrase(r.En, r.It)
		if comandoInglese(r.En) && iniziaConInfinito(r.It) {
			infinitoPrima++
		}
		if comandoInglese(r.En) && iniziaConInfinito(dopo) {
			infinitoDopo++
		}
		if dopo != r.It {
			cambiate++
			esempi = append(esempi, fmt.Sprintf("%s | %s -> %s", r.En, r.It, dopo))
		}
	}
	sort.Strings(esempi)
	sort.Strings(esTronche)
	fmt.Printf("righe diverse mostrate %d (dal motore o dalla memoria %d), nel catalogo adesso %d\n", mostrate, motore, catalogo)
	fmt.Printf("comandi tradotti con l'infinito: prima %d, dopo %d; traduzioni cambiate dai ritocchi di adesso %d\n", infinitoPrima, infinitoDopo, cambiate)
	fmt.Printf("righe tronche mostrate nei report (finiscono con the/your/of/in...): %d, adesso tenute in inglese (con 1 riga o con 2): %d\n", tronche, tenute)
	if os.Getenv("TASSO_RIGHE_ESEMPI") != "" {
		fmt.Println(strings.Join(esempi, "\n"))
		fmt.Println("--- tronche ancora mostrate")
		fmt.Println(strings.Join(esTronche, "\n"))
	}
}

// iniziaConInfinito: la prima parola italiana è un infinito (-are, -ere, -ire, -arsi...).
func iniziaConInfinito(it string) bool {
	w := strings.Fields(strings.ToLower(it))
	if len(w) == 0 {
		return false
	}
	p := strings.Trim(w[0], ".,;:!?\"'«»()[]-—")
	for _, s := range []string{"are", "ere", "ire", "rre", "arsi", "ersi", "irsi"} {
		if strings.HasSuffix(p, s) && len(p) > len(s)+1 {
			return verbiItaliani[p]
		}
	}
	return false
}
