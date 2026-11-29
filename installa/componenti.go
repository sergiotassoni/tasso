// Package installa contiene la logica di Tasso Setup che non dipende da Windows:
// scelta dei componenti, cartelle, elenco dei file incorporati, installazione atomica,
// registro (attraverso un'interfaccia) e disinstallazione selettiva.
// Così si prova tutto anche su Linux con "go test".
package installa

import (
	"fmt"
	"strings"
)

// Componente è una casella della pagina "Componenti".
type Componente string

const (
	Gaming  Componente = "gaming"  // Tasso in modalità Gaming
	Ufficio Componente = "ufficio" // Tasso in modalità Ufficio
	Zip     Componente = "zip"     // Tasso Zip
	PDF     Componente = "pdf"     // Tasso PDF
	Studio  Componente = "studio"  // Tasso Studio (dalla 3.3; fino alla 1.0.3 si chiamava Tasso Cattura)
	// ComponenteVecchioStudio: il nome di Studio prima del cambio di nome, in tasso-setup.json e
	// nel valore Componenti del registro scritti dall'installatore di prima. Vale come Studio.
	ComponenteVecchioStudio Componente = "cattura"
)

// TuttiComponenti nell'ordine in cui compaiono (tutti spuntati di base).
var TuttiComponenti = []Componente{Gaming, Ufficio, Zip, PDF, Studio}

// alias: "cattura" (il nome di prima) diventa "studio"; gli altri restano come sono.
func alias(c Componente) Componente {
	if c == ComponenteVecchioStudio {
		return Studio
	}
	return c
}

// Programma è un gruppo di file che si installa in una cartella.
// Gaming e Ufficio sono due modalità dello stesso Tasso.exe: un solo programma.
type Programma string

const (
	ProgTasso  Programma = "tasso"  // Tasso.exe, in <cartella>
	ProgZip    Programma = "zip"    // TassoZip.exe, in <cartella>\Tasso Zip
	ProgPDF    Programma = "pdf"    // TassoPDF.exe, in <cartella>\Tasso PDF
	ProgStudio Programma = "studio" // TassoStudio.exe, in <cartella>\Tasso Studio
	ProgSetup  Programma = "setup"  // il disinstallatore, in <cartella>
	// ProgStudioVecchio: Tasso Cattura 1.0.x (TassoCattura.exe in <cartella>\Tasso Cattura),
	// messo dall'installatore di prima del cambio di nome. Non è mai dentro l'installatore: si
	// legge solo da tasso-setup.json, per toglierlo quando arriva Tasso Studio (vedi
	// HaStudioVecchio) o quando si toglie Studio. I file dell'utente non si toccano mai.
	ProgStudioVecchio Programma = "cattura"
)

// ProgrammaDi dice quale programma serve per un componente.
func ProgrammaDi(c Componente) Programma {
	switch c {
	case Gaming, Ufficio:
		return ProgTasso
	case Zip:
		return ProgZip
	case PDF:
		return ProgPDF
	case Studio:
		return ProgStudio
	}
	return ""
}

// Normalizza toglie i doppioni, mette i componenti nell'ordine standard e rifiuta
// quelli sconosciuti. Una scelta vuota è un errore: non c'è niente da installare.
func Normalizza(cc []Componente) ([]Componente, error) {
	c, err := normalizza(cc)
	if err == nil && len(c) == 0 {
		err = fmt.Errorf("nessun componente scelto")
	}
	return c, err
}

func normalizza(cc []Componente) ([]Componente, error) {
	scelti := map[Componente]bool{}
	for _, c := range cc {
		c = alias(Componente(strings.ToLower(strings.TrimSpace(string(c)))))
		if ProgrammaDi(c) == "" {
			return nil, fmt.Errorf("componente sconosciuto %q", c)
		}
		scelti[c] = true
	}
	var out []Componente
	for _, c := range TuttiComponenti {
		if scelti[c] {
			out = append(out, c)
		}
	}
	return out, nil
}

// Unione dei componenti di due scelte (per l'aggiornamento: quello che c'era resta).
func Unione(a, b []Componente) []Componente {
	out, _ := normalizza(append(append([]Componente{}, a...), b...))
	return out
}

// Meno restituisce i componenti di a che non sono in b.
func Meno(a, b []Componente) []Componente {
	via := map[Componente]bool{}
	for _, c := range b {
		via[c] = true
	}
	var out []Componente
	for _, c := range a {
		if !via[c] {
			out = append(out, c)
		}
	}
	out, _ = normalizza(out)
	return out
}

// ProgrammiPer restituisce i programmi da installare per i componenti scelti
// (senza il disinstallatore, che l'installatore aggiunge sempre).
func ProgrammiPer(cc []Componente) []Programma {
	var out []Programma
	visti := map[Programma]bool{}
	for _, c := range TuttiComponenti {
		for _, x := range cc {
			if x == c && !visti[ProgrammaDi(c)] {
				visti[ProgrammaDi(c)] = true
				out = append(out, ProgrammaDi(c))
			}
		}
	}
	return out
}

// Valori di HKLM\Software\Tasso\Modalita, con gli stessi nomi del profilo di Tasso
// (settings.json "profile"): "gioco", "ufficio", "entrambi".
const (
	ModalitaGioco    = "gioco"
	ModalitaUfficio  = "ufficio"
	ModalitaEntrambi = "entrambi"
)

// ModalitaTasso dice in che modalità deve partire Tasso. Con una sola modalità
// scelta Tasso non lascia passare all'altra (lo legge da HKLM\Software\Tasso\Modalita).
// "" = Tasso non installato.
func ModalitaTasso(cc []Componente) string {
	g, u := false, false
	for _, c := range cc {
		g = g || c == Gaming
		u = u || c == Ufficio
	}
	switch {
	case g && u:
		return ModalitaEntrambi
	case g:
		return ModalitaGioco
	case u:
		return ModalitaUfficio
	}
	return ""
}

// TestoComponenti: "gaming,ufficio,zip,pdf,studio" (valore Componenti nel registro).
func TestoComponenti(cc []Componente) string {
	s := make([]string, len(cc))
	for i, c := range cc {
		s[i] = string(c)
	}
	return strings.Join(s, ",")
}

// LeggiComponenti fa il contrario di TestoComponenti (ignora i nomi sconosciuti; "cattura", il
// nome di prima di Studio, vale come "studio").
func LeggiComponenti(s string) []Componente {
	var out []Componente
	for _, p := range strings.Split(s, ",") {
		c := alias(Componente(strings.TrimSpace(p)))
		if ProgrammaDi(c) != "" {
			out = append(out, c)
		}
	}
	out, _ = normalizza(out)
	return out
}

// HaStudioVecchio: in tasso-setup.json c'è ancora Tasso Cattura 1.0.x (installatore di prima del
// cambio di nome). Con Tasso Studio dentro questo installatore, l'installazione lo sostituisce:
// via i file del programma vecchio e i suoi collegamenti, mai i file dell'utente.
func HaStudioVecchio(st *Stato) bool {
	if st == nil {
		return false
	}
	_, ok := st.Programmi[ProgStudioVecchio]
	return ok
}

// ConStudioSeVecchio: con Tasso Cattura ancora installato (HaStudioVecchio) e Tasso Studio dentro
// l'installatore, Studio entra sempre tra i componenti da installare: il programma vecchio non
// resta mai sul PC accanto a quello nuovo.
func ConStudioSeVecchio(st *Stato, e *Elenco, cc []Componente) []Componente {
	if !HaStudioVecchio(st) || e == nil || e.Prog(ProgStudio) == nil {
		return cc
	}
	for _, c := range cc {
		if alias(c) == Studio {
			return cc
		}
	}
	return Unione(cc, []Componente{Studio})
}

// VersioneDi: la versione installata di un programma secondo tasso-setup.json. Per Tasso Studio,
// se c'è solo Tasso Cattura (il nome di prima), vale la sua.
func VersioneDi(st *Stato, id Programma) string {
	if st == nil {
		return ""
	}
	v := st.Programmi[id].Versione
	if v == "" && id == ProgStudio {
		v = st.Programmi[ProgStudioVecchio].Versione
	}
	return v
}
