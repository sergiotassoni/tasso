package conserva

// fin331-15: settings.json tagliato a metà (disco rovinato, programma di backup o di sincronizzazione
// che lo riporta indietro a metà). Leggi tiene le coppie leggibili fino al taglio; i campi dopo il
// taglio tornerebbero ai valori di base (anche scelte esplicite: "Aggiorna Tasso da solo" spento,
// "Numeri anonimi" No, avvisi spenti...). RiempiTaglio li prende dalla copia buona di prima
// (settings.json.prima), SOLO quelli dopo il taglio: il file nuovo vince dove si legge, e un campo
// tolto apposta prima del taglio (per esempio una mappa svuotata, che con omitempty sparisce) non torna.

import (
	"encoding/json"
	"reflect"
	"strings"
)

// OrdineCampi: i nomi JSON dei campi della struttura t, nell'ordine in cui json.Marshal li scrive.
func OrdineCampi(t reflect.Type) []string {
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == nil || t.Kind() != reflect.Struct {
		return nil
	}
	var out []string
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		nome := f.Name
		if tag, ok := f.Tag.Lookup("json"); ok {
			if tag == "-" {
				continue
			}
			if n := strings.Split(tag, ",")[0]; n != "" {
				nome = n
			}
		}
		out = append(out, nome)
	}
	return out
}

// RiempiTaglio: copia in g (il file tagliato, già letto da Leggi) i campi di prima (la copia buona,
// letta Intera) che stanno DOPO l'ultimo campo leggibile di g, nell'ordine della struttura t.
// L'ultimo campo leggibile, se è un oggetto di una struttura (per esempio "dock"), può essere tagliato
// a metà: dentro di lui si riempiono allo stesso modo i campi mancanti dopo il suo ultimo campo.
// Restituisce i nomi dei campi riempiti (nil se niente).
func RiempiTaglio(t reflect.Type, g, prima Grezzo) []string {
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == nil || t.Kind() != reflect.Struct || g == nil || len(prima) == 0 {
		return nil
	}
	ordine := OrdineCampi(t)
	pos := map[string]int{}
	for i, n := range ordine {
		pos[strings.ToLower(n)] = i
	}
	ultimo := -1
	ultimoNome := ""
	for k := range g {
		if i, ok := pos[strings.ToLower(k)]; ok && i > ultimo {
			ultimo, ultimoNome = i, k
		}
	}
	var fatti []string
	for k, v := range prima {
		if _, c := cercaGrezzo(g, k); c {
			continue
		}
		i, ok := pos[strings.ToLower(k)]
		if !ok || i <= ultimo {
			continue // campo sconosciuto o prima del taglio: forse tolto apposta, non lo rimetto
		}
		g[k] = v
		fatti = append(fatti, k)
	}
	// l'ultimo campo leggibile: se è una struttura tagliata a metà, la riempio dentro
	if ultimoNome != "" {
		campi := campiDi(t)
		ft, ok := campi[strings.ToLower(ultimoNome)]
		for ok && ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		vp, okp := cercaGrezzo(prima, ultimoNome)
		vg := g[ultimoNome]
		if ok && ft.Kind() == reflect.Struct && okp && len(vp) > 0 && vp[0] == '{' && len(vg) > 0 && vg[0] == '{' {
			var sg, sp Grezzo
			if json.Unmarshal(vg, &sg) == nil && json.Unmarshal(vp, &sp) == nil && sg != nil {
				if dentro := RiempiTaglio(ft, sg, sp); len(dentro) > 0 {
					if b, err := json.Marshal(sg); err == nil {
						g[ultimoNome] = b
						for _, d := range dentro {
							fatti = append(fatti, ultimoNome+"."+d)
						}
					}
				}
			}
		}
	}
	return fatti
}
