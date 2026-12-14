// Tasso PDF - Copyright (C) 2026 Sergio Tassoni - GPL-3.0-or-later (vedi LICENSE).

package main

// attivo_byte.go (giro 9, G9-01): un secondo controllo della fascia gialla, indipendente da pdfcpu.
// Legge i byte grezzi del file come farebbe un lettore PDF molto semplice: divide il file nei suoi
// oggetti ("N G obj"), legge nomi e stringhe, apre i flussi compressi con Flate (anche gli object
// stream, oggetto per oggetto) e cerca le azioni che Ripara toglie: /Launch, /JavaScript, /JS, /GoToE,
// /ImportData, /SubmitForm, /RichMediaExecute, /Rendition, /ResetForm (la lista azioniPericolose),
// /GoToR verso un file che non è un PDF, link /URI javascript: (vbscript:, data:...) e file: verso un
// file che non è un PDF, e (giro 12, G12-07) le annotazioni /RichMedia anche senza azione. I nomi
// scritti con #xx (/Launc#68) si sciolgono prima del confronto.
// Se pdfcpu non riesce a leggere un oggetto (G9-01) questo controllo lo vede lo stesso.
// Le stringhe normali (testo delle pagine, titoli) non contano: conta solo cosa è scritto come nome,
// o una stringa che segue /URI o il nome di un file (/F, /UF...).

import (
	"bytes"
	"compress/zlib"
	"io"
	"regexp"
	"strconv"
	"strings"
)

const (
	limiteGrezzoFlusso = 32 << 20 // byte al massimo da un singolo flusso decompresso
	limiteGrezzoTotale = 96 << 20 // byte decompressi al massimo per file (protezione dalle "bombe")
)

// reFirst: la posizione del primo oggetto in un object stream (/First N nel suo dizionario).
var reFirst = regexp.MustCompile(`/First[\r\n\t\f \x00]+(\d{1,10})`)

// attivoNeiByte: true se i byte del file contengono una delle azioni che Ripara toglie.
func attivoNeiByte(data []byte) bool {
	return len(segniAttiviNeiByte(data)) > 0
}

// segniAttiviNeiByte: cosa di attivo trova nei byte (per i test e per capire perché c'è l'avviso).
func segniAttiviNeiByte(data []byte) []string {
	g := &grezzo{budget: limiteGrezzoTotale}
	g.file(data)
	return g.segni
}

type grezzo struct {
	segni  []string
	budget int
}

// file: un pezzo per oggetto, così una stringa lasciata aperta apposta non nasconde gli oggetti dopo.
func (g *grezzo) file(data []byte) {
	inizio := 0
	for _, p := range iniziOggetti(data) {
		if p > inizio {
			g.pezzo(data[inizio:p], true)
		}
		inizio = p
	}
	g.pezzo(data[inizio:], true)
}

// spazioPDF: i caratteri che il PDF considera spazi.
func spazioPDF(c byte) bool {
	return c == ' ' || c == '\r' || c == '\n' || c == '\t' || c == '\f' || c == 0
}

// iniziOggetti: le posizioni degli "N G obj" del file (dove comincia N). Senza espressioni regolari:
// su file grandi è molto più veloce.
func iniziOggetti(data []byte) []int {
	var out []int
	for i := 0; ; {
		j := bytes.Index(data[i:], []byte("obj"))
		if j < 0 {
			return out
		}
		k := i + j // "obj" in data[k:]
		i = k + 3
		if i < len(data) && !finisceNome(data[i]) {
			continue // "objx", non "obj"
		}
		p := k
		cifre := func(max int) bool {
			n := 0
			for p > 0 && data[p-1] >= '0' && data[p-1] <= '9' && n < max {
				p--
				n++
			}
			return n > 0
		}
		spazi := func() bool {
			n := 0
			for p > 0 && spazioPDF(data[p-1]) {
				p--
				n++
			}
			return n > 0
		}
		if !spazi() || !cifre(5) || !spazi() || !cifre(10) {
			continue
		}
		if p > 0 && !spazioPDF(data[p-1]) {
			continue
		}
		out = append(out, p)
	}
}

// objStm: gli oggetti di un object stream decompresso, uno per uno (dalle posizioni dell'intestazione).
func (g *grezzo) objStm(dict, dati []byte) {
	m := reFirst.FindSubmatch(dict)
	first := -1
	if m != nil {
		first, _ = strconv.Atoi(string(m[1]))
	}
	if first <= 0 || first > len(dati) {
		g.pezzo(dati, false)
		return
	}
	campi := strings.Fields(string(dati[:first]))
	var pos []int
	for i := 1; i < len(campi); i += 2 {
		if p, err := strconv.Atoi(campi[i]); err == nil && p >= 0 && first+p <= len(dati) {
			pos = append(pos, first+p)
		}
	}
	if len(pos) == 0 {
		g.pezzo(dati, false)
		return
	}
	for i, p := range pos {
		fine := len(dati)
		for _, q := range pos[i+1:] {
			if q > p && q < fine {
				fine = q
			}
		}
		g.pezzo(dati[p:fine], false)
	}
	// e tutto insieme, nel caso le posizioni siano false
	g.pezzo(dati, false)
}

// cornice: un dizionario aperto (<< ... >>) mentre si legge.
type cornice struct {
	gotor bool
	file  []string
}

// pezzo: legge nomi, stringhe e dizionari di un pezzo di file. conFlussi: i flussi (stream ...
// endstream) si saltano e, se sono compressi con Flate, si aprono e si leggono a parte.
func (g *grezzo) pezzo(b []byte, conFlussi bool) {
	var pila []*cornice
	cima := func() *cornice {
		if len(pila) == 0 {
			return nil
		}
		return pila[len(pila)-1]
	}
	ultimoNome := ""
	for i := 0; i < len(b); {
		c := b[i]
		switch {
		case c == '%':
			for i < len(b) && b[i] != '\r' && b[i] != '\n' {
				i++
			}
		case c == '/':
			j := i + 1
			for j < len(b) && !finisceNome(b[j]) {
				j++
			}
			n := nomeSciolto(b[i+1 : j])
			i = j
			if azioniPericolose[n] || n == "JS" || n == "RichMedia" { // giro 12 (G12-07): annotazione RichMedia
				g.segni = append(g.segni, "/"+n)
			}
			if n == "GoToR" {
				if cc := cima(); cc != nil {
					cc.gotor = true
				}
			}
			ultimoNome = n
			continue
		case c == '(':
			s, j, chiusa := stringaLetterale(b, i)
			if !chiusa {
				i++ // stringa mai chiusa: '(' vale come un byte qualsiasi, si va avanti
				continue
			}
			g.stringa(s, ultimoNome, cima())
			ultimoNome = ""
			i = j
		case c == '<' && i+1 < len(b) && b[i+1] == '<':
			pila = append(pila, &cornice{})
			ultimoNome = ""
			i += 2
		case c == '>' && i+1 < len(b) && b[i+1] == '>':
			if cc := cima(); cc != nil {
				pila = pila[:len(pila)-1]
				if cc.gotor {
					for _, f := range cc.file {
						if !soloPDF(f) {
							g.segni = append(g.segni, "/GoToR "+f)
							break
						}
					}
				}
				if su := cima(); su != nil {
					su.file = append(su.file, cc.file...) // /F << /F (x.exe) >>: il file è del GoToR di fuori
				}
			}
			ultimoNome = ""
			i += 2
		case c == '<':
			j := bytes.IndexByte(b[i+1:], '>')
			if j < 0 {
				i++
				continue
			}
			g.stringa(esadecimale(b[i+1:i+1+j]), ultimoNome, cima())
			ultimoNome = ""
			i += j + 2
		case conFlussi && c == 's' && bytes.HasPrefix(b[i:], []byte("stream")) && (i == 0 || finisceNome(b[i-1])):
			j := i + len("stream")
			if j < len(b) && b[j] == '\r' {
				j++
			}
			if j < len(b) && b[j] == '\n' {
				j++
			}
			fine := bytes.Index(b[j:], []byte("endstream"))
			var dati []byte
			if fine < 0 {
				dati, i = b[j:], len(b)
			} else {
				dati, i = b[j:j+fine], j+fine+len("endstream")
			}
			dict := b[:min(j, len(b))] // il pezzo comincia da "N G obj": tutto il dizionario del flusso
			if aperto, ok := g.apri(dati); ok {
				if bytes.Contains(dict, []byte("/ObjStm")) || bytes.Contains(dict, []byte("/Obj#53tm")) {
					g.objStm(dict, aperto)
				} else {
					g.pezzo(aperto, false)
				}
			}
			continue
		default:
			if c != ' ' && c != '\r' && c != '\n' && c != '\t' {
				// un altro valore (numero, R, true...) tra il nome e la stringa: non è più "/URI (...)"
				if c != '[' {
					ultimoNome = ""
				}
			}
			i++
		}
	}
}

// stringa: una stringa vale solo se segue /URI (un link) o un nome di file (/F, /UF...).
func (g *grezzo) stringa(s, nome string, cc *cornice) {
	switch nome {
	case "URI":
		u := pulisciIndirizzo(s)
		if reIndirizzoScript.MatchString(u) || (reIndirizzoFile.MatchString(u) && !soloPDF(strings.SplitN(strings.SplitN(u, "?", 2)[0], "#", 2)[0])) {
			g.segni = append(g.segni, "/URI "+u)
		}
	case "F", "UF", "DOS", "Unix", "Mac":
		if cc != nil {
			cc.file = append(cc.file, s)
		}
	}
}

// apri: decompressione Flate (zlib) di un flusso, se lo è; con i limiti contro le "bombe".
func (g *grezzo) apri(dati []byte) ([]byte, bool) {
	if len(dati) < 2 || g.budget <= 0 {
		return nil, false
	}
	if dati[0]&0x0f != 8 || (int(dati[0])<<8|int(dati[1]))%31 != 0 {
		return nil, false // non comincia come un flusso zlib
	}
	r, err := zlib.NewReader(bytes.NewReader(dati))
	if err != nil {
		return nil, false
	}
	defer r.Close()
	lim := min(limiteGrezzoFlusso, g.budget)
	out, _ := io.ReadAll(io.LimitReader(r, int64(lim))) // un flusso tagliato si legge fin dove si può
	g.budget -= len(out)
	return out, len(out) > 0
}

// finisceNome: i caratteri che chiudono un nome PDF (spazi e delimitatori).
func finisceNome(c byte) bool {
	switch c {
	case ' ', '\r', '\n', '\t', '\f', 0, '/', '(', ')', '<', '>', '[', ']', '{', '}', '%':
		return true
	}
	return false
}

// nomeSciolto: un nome con i #xx sciolti (/Launc#68 = Launch); un #xx sbagliato resta com'è.
func nomeSciolto(b []byte) string {
	if bytes.IndexByte(b, '#') < 0 {
		return string(b)
	}
	var out []byte
	for i := 0; i < len(b); i++ {
		if b[i] == '#' && i+2 < len(b) {
			if v, err := strconv.ParseUint(string(b[i+1:i+3]), 16, 8); err == nil {
				out = append(out, byte(v))
				i += 2
				continue
			}
		}
		out = append(out, b[i])
	}
	return string(out)
}

// stringaLetterale: la stringa (...) che comincia in b[i], con le parentesi annidate e i \ sciolti.
// chiusa = false se il pezzo finisce prima della parentesi di chiusura.
func stringaLetterale(b []byte, i int) (string, int, bool) {
	var out []byte
	liv := 0
	for j := i; j < len(b); j++ {
		c := b[j]
		switch {
		case c == '\\' && j+1 < len(b):
			j++
			e := b[j]
			switch e {
			case 'n':
				out = append(out, '\n')
			case 'r':
				out = append(out, '\r')
			case 't':
				out = append(out, '\t')
			case 'b':
				out = append(out, '\b')
			case 'f':
				out = append(out, '\f')
			case '\r':
				if j+1 < len(b) && b[j+1] == '\n' {
					j++
				}
			case '\n':
			default:
				if e >= '0' && e <= '7' {
					v, k := 0, 0
					for k < 3 && j+k < len(b) && b[j+k] >= '0' && b[j+k] <= '7' {
						v = v*8 + int(b[j+k]-'0')
						k++
					}
					out = append(out, byte(v))
					j += k - 1
				} else {
					out = append(out, e)
				}
			}
		case c == '(':
			if liv > 0 {
				out = append(out, c)
			}
			liv++
		case c == ')':
			liv--
			if liv == 0 {
				return string(out), j + 1, true
			}
			out = append(out, c)
		default:
			out = append(out, c)
		}
	}
	return "", len(b), false
}

// esadecimale: una stringa <...> (gli spazi in mezzo non contano, una cifra dispari finale vale x0).
func esadecimale(b []byte) string {
	var out []byte
	alta, mezzo := byte(0), false
	for _, c := range b {
		var v byte
		switch {
		case c >= '0' && c <= '9':
			v = c - '0'
		case c >= 'a' && c <= 'f':
			v = c - 'a' + 10
		case c >= 'A' && c <= 'F':
			v = c - 'A' + 10
		default:
			continue
		}
		if mezzo {
			out = append(out, alta<<4|v)
			mezzo = false
		} else {
			alta, mezzo = v, true
		}
	}
	if mezzo {
		out = append(out, alta<<4)
	}
	return string(out)
}
