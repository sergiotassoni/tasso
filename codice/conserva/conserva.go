// Package conserva: le impostazioni scelte dalle persone non si perdono mai, neanche con gli
// aggiornamenti (richiesta di Sergio, 3/12: "le impostazioni che la gente mette non si devono
// modificare con gli aggiornamenti"). Gira anche su Linux, con i test.
//
//   - Leggi accetta file salvati col Blocco note o con PowerShell (BOM UTF-8, UTF-16), file con
//     roba in fondo (PC spento mentre scriveva) e file troncati: tiene tutto quello che si legge.
//     Un campo con un tipo strano (scritto da un'altra versione) non fa perdere gli altri.
//   - Scrivi rimette nel file i campi che questa versione non conosce (scritti da una versione più
//     nuova, per esempio dopo essere tornati indietro): così, quando si torna alla versione nuova,
//     ci sono ancora. Vale anche dentro gli oggetti (per esempio "dock" e le sue barre).
package conserva

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"reflect"
	"strings"
	"unicode/utf16"
)

// Esito della lettura.
type Esito int

const (
	// Intero: il file si legge tutto.
	Intero Esito = iota
	// Recuperato: il file era rovinato in parte; si sono tenute le parti leggibili.
	Recuperato
	// Illeggibile: non si legge niente (file vuoto, solo zeri, non è JSON).
	Illeggibile
)

// Grezzo: i campi del file così come sono scritti (per rimettere quelli sconosciuti).
type Grezzo map[string]json.RawMessage

// Pulisci toglie il BOM (UTF-8) e porta in UTF-8 i file UTF-16 con BOM (PowerShell 5
// "Out-File" e "Set-Content -Encoding Unicode"); toglie gli zeri e gli spazi in fondo.
func Pulisci(b []byte) []byte {
	switch {
	case bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}):
		b = b[3:]
	case len(b) >= 2 && (b[0] == 0xFF && b[1] == 0xFE || b[0] == 0xFE && b[1] == 0xFF):
		var ord binary.ByteOrder = binary.LittleEndian
		if b[0] == 0xFE {
			ord = binary.BigEndian
		}
		b = b[2:]
		u := make([]uint16, 0, len(b)/2)
		for i := 0; i+1 < len(b); i += 2 {
			u = append(u, ord.Uint16(b[i:]))
		}
		b = []byte(string(utf16.Decode(u)))
	}
	return bytes.TrimRight(b, "\x00 \t\r\n")
}

// Leggi legge il file b dentro dst (un puntatore a una struttura, già con i valori di partenza:
// i campi del file li sostituiscono). Restituisce i campi grezzi (per Scrivi) e l'esito.
func Leggi(b []byte, dst any) (Grezzo, Esito) {
	b = Pulisci(b)
	var g Grezzo
	if err := json.Unmarshal(b, &g); err == nil && g != nil {
		if err := json.Unmarshal(b, dst); err != nil {
			// un campo con un tipo diverso (scritto da un'altra versione): encoding/json legge
			// lo stesso tutti gli altri
			return g, Recuperato
		}
		return g, Intero
	}
	// File rovinato: prendo le coppie nome/valore leggibili dall'inizio (anche dentro un oggetto
	// troncato a metà) e scarto il resto.
	g = recupera(b, 0)
	if len(g) == 0 {
		return nil, Illeggibile
	}
	r, _ := json.Marshal(g)
	_ = json.Unmarshal(r, dst) // un tipo strano non ferma gli altri campi
	return g, Recuperato
}

// recupera: le coppie leggibili dell'oggetto JSON in b, fino al primo errore. Un oggetto
// troncato si recupera a sua volta (le sue coppie buone restano), al massimo 16 livelli: le
// impostazioni vere ne hanno 4-5, e un file annidato apposta non fa aspettare Tasso all'avvio.
func recupera(b []byte, prof int) Grezzo {
	if prof > 16 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	out := Grezzo{}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			break
		}
		k, ok := t.(string)
		if !ok {
			break
		}
		inizio := dec.InputOffset()
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			resto := bytes.TrimLeft(b[min(int(inizio), len(b)):], " \t\r\n:")
			if len(resto) > 0 && resto[0] == '{' {
				if dentro := recupera(resto, prof+1); len(dentro) > 0 {
					r, _ := json.Marshal(dentro)
					out[k] = r
				}
			}
			break
		}
		out[k] = v
	}
	return out
}

// Scrivi: v in JSON (con rientri, nell'ordine dei campi della struttura), più i campi di g che il
// tipo di v non conosce. Un campo conosciuto non torna mai da g (se l'hai svuotato resta vuoto).
func Scrivi(v any, g Grezzo) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if len(g) > 0 {
		if nb, ok := unisci(reflect.TypeOf(v), b, g); ok {
			b = nb
		}
	}
	var out bytes.Buffer
	if err := json.Indent(&out, b, "", "  "); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

type coppia struct {
	k string
	v json.RawMessage
}

// coppie: le coppie di un oggetto JSON nell'ordine in cui sono scritte.
func coppie(b []byte) ([]coppia, bool) {
	dec := json.NewDecoder(bytes.NewReader(b))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, false
	}
	var out []coppia
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, false
		}
		k, _ := t.(string)
		var v json.RawMessage
		if dec.Decode(&v) != nil {
			return nil, false
		}
		out = append(out, coppia{k, v})
	}
	return out, true
}

// unisci aggiunge a b (l'oggetto JSON di un valore di tipo t) i campi sconosciuti di g, anche
// dentro i campi che sono a loro volta strutture. ok = false se non c'era niente da aggiungere.
func unisci(t reflect.Type, b []byte, g Grezzo) ([]byte, bool) {
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == nil || t.Kind() != reflect.Struct {
		return nil, false
	}
	cc, ok := coppie(b)
	if !ok {
		return nil, false
	}
	campi := campiDi(t)
	cambiato := false
	presenti := map[string]bool{}
	for i, c := range cc {
		presenti[strings.ToLower(c.k)] = true
		ft, ok := campi[strings.ToLower(c.k)]
		for ok && ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		if !ok || ft.Kind() != reflect.Struct || len(c.v) == 0 || c.v[0] != '{' {
			continue // solo gli oggetti che sono strutture hanno campi da conservare dentro
		}
		vecchio, ok := cercaGrezzo(g, c.k)
		if !ok || len(vecchio) == 0 || vecchio[0] != '{' {
			continue
		}
		var sotto Grezzo
		if json.Unmarshal(vecchio, &sotto) != nil {
			continue
		}
		if nb, ok := unisci(ft, c.v, sotto); ok {
			cc[i].v = nb
			cambiato = true
		}
	}
	// i campi sconosciuti, nell'ordine del nome (sempre lo stesso file per le stesse scelte)
	var nuovi []string
	for k := range g {
		l := strings.ToLower(k)
		if _, conosciuto := campi[l]; conosciuto || presenti[l] {
			continue
		}
		nuovi = append(nuovi, k)
	}
	if len(nuovi) == 0 && !cambiato {
		return nil, false
	}
	ordina(nuovi)
	for _, k := range nuovi {
		presenti[strings.ToLower(k)] = true
		cc = append(cc, coppia{k, g[k]})
	}
	var out bytes.Buffer
	out.WriteByte('{')
	for i, c := range cc {
		if i > 0 {
			out.WriteByte(',')
		}
		kb, _ := json.Marshal(c.k)
		out.Write(kb)
		out.WriteByte(':')
		out.Write(c.v)
	}
	out.WriteByte('}')
	return out.Bytes(), true
}

func cercaGrezzo(g Grezzo, k string) (json.RawMessage, bool) {
	if v, ok := g[k]; ok {
		return v, true
	}
	for x, v := range g {
		if strings.EqualFold(x, k) {
			return v, true
		}
	}
	return nil, false
}

// campiDi: i nomi JSON (in minuscolo: encoding/json li confronta senza maiuscole) dei campi di t,
// con il loro tipo. Anche quelli che in questo momento non si scrivono (omitempty, "-"): un campo
// conosciuto non si prende mai da quello che c'era nel file.
func campiDi(t reflect.Type) map[string]reflect.Type {
	out := map[string]reflect.Type{}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag := f.Tag.Get("json")
		nome, _, _ := strings.Cut(tag, ",")
		if f.Anonymous && nome == "" {
			ft := f.Type
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct {
				for k, v := range campiDi(ft) {
					out[k] = v
				}
				continue
			}
		}
		if !f.IsExported() {
			continue
		}
		if tag == "-" {
			// mai scritto: ma il suo nome di campo resta conosciuto (non si rimette un vecchio valore)
			out[strings.ToLower(f.Name)] = f.Type
			continue
		}
		if nome == "" {
			nome = f.Name
		}
		out[strings.ToLower(nome)] = f.Type
	}
	return out
}

func ordina(l []string) {
	for i := 1; i < len(l); i++ {
		for j := i; j > 0 && l[j] < l[j-1]; j-- {
			l[j], l[j-1] = l[j-1], l[j]
		}
	}
}
