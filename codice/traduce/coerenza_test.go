package traduce

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

// motoreVarianti: come il traduttore veloce, che per la stessa voce scritta con maiuscole diverse
// dà traduzioni diverse ("Jump Attack" / "JUMP ATTACK").
type motoreVarianti struct{ m map[string]string }

func (motoreVarianti) Nome() string { return "Mozilla" }
func (v motoreVarianti) Traduci(_ context.Context, r RichiestaTraduzione) (string, error) {
	if s, ok := v.m[r.Testo]; ok {
		return s, nil
	}
	return "Tradotto " + strings.ToLower(r.Testo), nil
}

func TestCoerenzaMaiuscole(t *testing.T) {
	moz := motoreVarianti{map[string]string{
		"Whirl Strike":   "Colpo rotante",
		"WHIRL STRIKE":   "SCIOPERO VORTICE",
		"Spinning Slash": "Fendente rotante",
		"I hope so.":     "Lo spero.",
		"Hope":           "Speranza",
	}}
	tr := NuovoTraduttore("", Glossario{}, moz)
	ctx := context.Background()
	if r := tr.TraduciScritta(ctx, "Whirl Strike"); r.Tradotto != "Colpo rotante" {
		t.Fatalf("prima volta: %+v", r)
	}
	if r := tr.TraduciScritta(ctx, "WHIRL STRIKE"); r.Tradotto != "COLPO ROTANTE" || r.Motore != "memoria" {
		t.Fatalf("stessa voce maiuscola: %+v (atteso COLPO ROTANTE dalla memoria)", r)
	}
	if r := tr.TraduciScritta(ctx, "whirl strike"); r.Tradotto != "colpo rotante" {
		t.Fatalf("stessa voce minuscola: %+v", r)
	}
	// la prima traduzione vista vale anche per le altre maiuscole (non quella che il motore darebbe)
	if r := tr.TraduciScritta(ctx, "SPINNING SLASH"); r.Tradotto != "Tradotto spinning slash" {
		t.Fatalf("voce mai vista: %+v", r)
	}
	if r := tr.TraduciScritta(ctx, "Spinning Slash"); r.Tradotto != "Tradotto spinning slash" || r.Motore != "memoria" {
		t.Fatalf("variante: %+v", r)
	}
	// nelle frasi (col punto) le maiuscole contano: niente scorciatoia
	tr.TraduciScritta(ctx, "HOPE.")
	if r := tr.TraduciScritta(ctx, "Hope."); r.Motore == "memoria" {
		t.Fatalf("frase col punto presa dalla memoria di un'altra maiuscola: %+v", r)
	}
}

// Banco della coerenza: le righe vere dei report (r1–r7), nell'ordine in cui sono state lette.
// Conta le voci corte (fino a 4 parole) che nello stesso report escono con traduzioni diverse,
// prima (come nei report) e dopo (con la memoria che guarda anche le altre maiuscole).
func TestBancoCoerenza(t *testing.T) {
	f := os.Getenv("TASSO_RIGHE")
	if f == "" {
		t.Skip("TASSO_RIGHE non impostato")
	}
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	var righe []struct{ En, It, Fonte, File string }
	if err := json.Unmarshal(b, &righe); err != nil {
		t.Fatal(err)
	}
	norm := func(s string) string {
		return strings.TrimRight(strings.ToLower(strings.Join(strings.Fields(s), " ")), ".!:")
	}
	conta := func(trad map[string]map[string]bool) int {
		n := 0
		for _, v := range trad {
			if len(v) > 1 {
				n++
			}
		}
		return n
	}
	prima, dopo := map[string]map[string]bool{}, map[string]map[string]bool{}
	segna := func(m map[string]map[string]bool, k, it string) {
		if m[k] == nil {
			m[k] = map[string]bool{}
		}
		m[k][norm(it)] = true
	}
	var mem map[string]string
	file := ""
	for _, r := range righe {
		if r.File != file {
			file, mem = r.File, map[string]string{} // ogni report è una sessione nuova
		}
		if r.It == "" || len(strings.Fields(r.En)) > 4 || (r.Fonte != "Mozilla" && r.Fonte != "memoria") {
			continue
		}
		k := r.File + "\x00" + norm(r.En)
		segna(prima, k, r.It)
		it := r.It
		if v, ok := mem[r.En]; ok {
			it = v
		} else if !strings.ContainsAny(r.En, ".!?") {
			trovata := false
			for _, v := range []string{strings.ToUpper(r.En), titoloDi(r.En), strings.ToLower(r.En)} {
				if x, ok := mem[v]; ok && v != r.En {
					it, trovata = maiuscoleDellaScritta(r.En, x), true
					break
				}
			}
			if !trovata {
				mem[r.En] = it
			}
		} else {
			mem[r.En] = it
		}
		segna(dopo, k, it)
	}
	fmt.Printf("voci corte con traduzioni diverse nello stesso report: prima %d, dopo %d (su %d voci)\n", conta(prima), conta(dopo), len(prima))
}
