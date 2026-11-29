package ui

import (
	"strings"
	"testing"

	"tassosetup/testi"
)

func TestChiaviDellaPagina(t *testing.T) {
	ch := Chiavi()
	if len(ch) < 40 {
		t.Fatalf("trovate solo %d chiavi: l'espressione regolare non funziona?", len(ch))
	}
	for _, k := range ch {
		for _, l := range testi.Lingue {
			if _, ok := testi.Dizionario[l.Codice][k]; !ok {
				t.Errorf("la pagina usa %q, che manca in %s", k, l.Codice)
			}
		}
	}
}

func TestPaginaCompleta(t *testing.T) {
	p := Pagina()
	if strings.Contains(p, "{{ICONA") || strings.Contains(p, "/*CARATTERI*/") {
		t.Fatal("segnaposto rimasti nella pagina")
	}
	if !strings.Contains(p, "TassoArchivo") || strings.Count(p, "data:image/svg+xml;base64,") < 5 || !strings.Contains(p, "class=\"gmask\"") {
		t.Fatal("caratteri o icone mancanti")
	}
	if strings.Contains(p, "http://") || strings.Contains(p, "https://") {
		// solo gli spazi dei nomi XML delle icone sono ammessi
		for _, r := range strings.Split(p, "\"") {
			if strings.HasPrefix(r, "http") && !strings.HasPrefix(r, "http://www.w3.org/") {
				t.Fatalf("la pagina carica qualcosa da internet: %s", r)
			}
		}
	}
	if len(p) > 1800000 {
		t.Fatalf("pagina troppo grande per NavigateToString: %d byte", len(p))
	}
}

func TestPaginaAggiorna(t *testing.T) {
	p := PaginaAggiorna("Aggiorno <Tasso>", "Chiudo & aggiorno")
	if strings.Contains(p, "{{") || strings.Contains(p, "/*CARATTERI*/") || !strings.Contains(p, "TassoArchivo") {
		t.Fatal("segnaposto rimasti o caratteri mancanti")
	}
	if !strings.Contains(p, "Aggiorno &lt;Tasso&gt;") || !strings.Contains(p, "Chiudo &amp; aggiorno") {
		t.Fatal("testi non messi o non protetti")
	}
	if strings.Contains(p, "https://") {
		t.Fatal("la finestrella carica qualcosa da internet")
	}
}

// Disinstalla: si mandano solo i componenti installati (togliendo la spunta a tutti si deve vedere
// dis_nessuno, non "fatto"); la pagina dell'installazione dice Annulla anche dopo Riprova.
func TestPaginaDisinstallaEAnnulla(t *testing.T) {
	p := Pagina()
	if !strings.Contains(p, "filter(id => dis[id] && ((A.installata && A.installata.componenti) || []).includes(id))") {
		t.Error("disinstalla: i componenti non installati finiscono tra quelli da togliere")
	}
	if !strings.Contains(p, "if (p === 3) { av.hidden = true; ann.hidden = false; ann.disabled = false; ann.textContent = T('annulla'); }") {
		t.Error("pagina 3: il pulsante Annulla non torna Annulla dopo Riprova")
	}
}

// 3.3: Tasso Cattura nella pagina: icona animata, scheda (testi da comp_cattura_*) e percorso.
func TestPaginaCattura(t *testing.T) {
	p := Pagina()
	if strings.Contains(p, "{{ICONA:cattura}}") || !strings.Contains(p, "cattura:'data:image/svg+xml;base64,") {
		t.Fatal("icona di Tasso Cattura mancante")
	}
	if !strings.Contains(p, "if (scelti.cattura) righe.push(['cattura', nomeComp('cattura'), r.percorsi.cattura]);") {
		t.Fatal("percorso di Tasso Cattura mancante nella pagina della cartella")
	}
	svg, err := file.ReadFile("icone/cattura.svg")
	if err != nil || !strings.Contains(string(svg), `class="look"`) || !strings.Contains(string(svg), "prefers-reduced-motion") {
		t.Fatal("icona di Cattura senza occhi animati (o senza il rispetto di \"meno animazioni\")")
	}
	for _, l := range testi.Lingue {
		if testi.Dizionario[l.Codice]["comp_cattura_nome"] != "Tasso Cattura" || testi.Dizionario[l.Codice]["comp_cattura_desc"] == "" {
			t.Errorf("%s: testi di Tasso Cattura mancanti", l.Codice)
		}
	}
}
