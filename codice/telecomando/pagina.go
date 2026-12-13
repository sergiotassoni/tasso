package telecomando

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strconv"
)

// Testi della pagina del telefono: nel codice JavaScript ogni testo da tradurre è scritto come
// T('...') (italiano). Go manda al telefono solo le traduzioni di quei testi, non tutto il
// dizionario di Tasso (la pagina resta leggera).
var reTesti = regexp.MustCompile(`(?:^|[^\w.$])T\('((?:[^'\\]|\\.)*)'\)`)

// TestiDaTradurre: i testi italiani della pagina, nell'ordine in cui compaiono, senza doppioni.
func TestiDaTradurre(html []byte) []string {
	visti := map[string]bool{}
	var out []string
	for _, m := range reTesti.FindAllSubmatch(html, -1) {
		k := string(m[1])
		// le sequenze di JavaScript (\' e \\) tornano al testo vero
		if u, err := strconv.Unquote(`"` + jsInGo(k) + `"`); err == nil {
			k = u
		}
		if k == "" || visti[k] {
			continue
		}
		visti[k] = true
		out = append(out, k)
	}
	return out
}

// jsInGo: da una stringa JavaScript tra apici singoli a una Go tra virgolette.
func jsInGo(s string) string {
	var b bytes.Buffer
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\' && i+1 < len(s) && s[i+1] == '\'':
			b.WriteByte('\'')
			i++
		case c == '"':
			b.WriteString(`\"`)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// segnaposto nella pagina: qui Go mette lingua e traduzioni.
const (
	SegnoTesti  = "/*__TESTI__*/"
	SegnoLingua = `lang="it"`
)

// PreparaPagina mette nella pagina la lingua e le traduzioni dei suoi testi (diz: italiano ->
// lingua; nil o vuoto = italiano). json.Marshal toglie < > & : niente può chiudere lo <script>.
func PreparaPagina(html []byte, lingua string, diz map[string]string) []byte {
	t := map[string]string{}
	if len(diz) > 0 {
		for _, k := range TestiDaTradurre(html) {
			if v, ok := diz[k]; ok && v != "" {
				t[k] = v
			}
		}
	}
	b, _ := json.Marshal(t)
	l, _ := json.Marshal(lingua)
	out := bytes.Replace(html, []byte(SegnoTesti), []byte("window.__T__="+string(b)+";window.__LINGUA__="+string(l)+";"), 1)
	if lingua != "" && lingua != "it" && regexp.MustCompile(`^[a-z]{2}$`).MatchString(lingua) {
		out = bytes.Replace(out, []byte(SegnoLingua), []byte(`lang="`+lingua+`"`), 1)
	}
	return out
}
