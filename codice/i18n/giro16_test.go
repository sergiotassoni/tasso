package i18n

import (
	"strings"
	"testing"
)

// Giro 16 (G16-01): fratello di G15-01 in "Togli Tasso dal PC". Le frasi "Impostazioni di Windows rimesse
// com'erano" (con "Rimetti anche…") e "Boost, clic automatico, modalità dell'Ufficio e modifiche di Ottimizza
// tutto rimessi com'erano" (senza) si dicevano all'inizio del passo 1, prima di spegnere il Boost: se poi il
// Boost non tornava compariva anche "Boost: Windows non ha lasciato rimettere tutto com'era", e se Ottimizza
// tutto restava con i valori di Tasso il suo avviso diceva il contrario. Adesso si dicono alla fine del passo
// 1, solo se Boost, Ufficio e Ottimizza tutto sono davvero tornati.
func TestG16TogliTassoRimesseSoloSeVero(t *testing.T) {
	un := corpoFunz(t, leggiFile(t, "../uninstall.go"), "func togliTassoPassiDentro(")
	frasi := []string{
		`passo(0, "Impostazioni di Windows rimesse com'erano")`,
		`passo(0, "Boost, clic automatico, modalità dell'Ufficio e modifiche di Ottimizza tutto rimessi com'erano (le altre impostazioni restano come sono)")`,
	}
	boost := strings.Index(un, "boostRimasto = true")
	uff := strings.Index(un, "if ufficioAncoraAcceso() {")
	guardia := strings.Index(un, "if diciRimesse && !boostRimasto && attiveOtt() == 0 {")
	if boost < 0 || uff < boost || guardia < uff {
		t.Fatal("togliTassoPassiDentro: il controllo di Boost, Ufficio e Ottimizza tutto deve venire prima delle frasi \"rimessi com'erano\"")
	}
	for _, f := range frasi {
		if strings.Count(un, f) != 1 {
			t.Errorf("togliTassoPassiDentro: la frase %s deve esserci una volta sola", f)
		}
		if i := strings.Index(un, f); i < guardia {
			t.Errorf("togliTassoPassiDentro: %s si dice prima del controllo (può non essere vero)", f)
		}
	}
	// "Impostazioni di Windows rimesse com'erano" solo nel caso in cui non è rimasto niente
	if !strings.Contains(un, "default:\n\t\t\t// giro 16 (G16-01)") || strings.Count(un, "diciRimesse = true") != 2 {
		t.Error("togliTassoPassiDentro: diciRimesse va acceso solo nel caso default (Rimetti anche…) e senza la spunta")
	}
	// le frasi esistono già in tutte le lingue (nessuna frase nuova)
	for _, l := range append([]string{"en"}, lingue...) {
		d := leggi(t, l)
		for _, k := range []string{"Impostazioni di Windows rimesse com'erano", "Boost, clic automatico, modalità dell'Ufficio e modifiche di Ottimizza tutto rimessi com'erano (le altre impostazioni restano come sono)"} {
			if v := d["go"][k]; v == "" || v == k {
				t.Errorf("%s.json/go: manca la traduzione di %q", l, k)
			}
		}
	}
}
