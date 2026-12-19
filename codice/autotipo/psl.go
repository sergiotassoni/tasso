package autotipo

// C3A-N1 + C3B-N3 (2): l'elenco ufficiale dei suffissi pubblici (Public Suffix List, parte ICANN e parte
// "private") al posto del solo elenco scritto a mano. Nei suffissi "private" ci sono i servizi dove ognuno
// ha il suo sottodominio (synology.me, myfritz.net, ddns.net, github.io...): lì alice.X e truffa.X sono
// due siti diversi, e il Portachiavi non deve proporre la password dell'uno sull'altro.
// L'elenco (psl.dat.gz, licenza MPL 2.0, copia del 28/12/2025) si legge solo la prima volta che serve.

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"strings"
	"sync"
)

//go:embed psl.dat.gz
var pslGz []byte

var (
	pslUna sync.Once
	// le tre parti dell'elenco: regole normali ("co.uk"), "*.x" (salvate come x) ed eccezioni ("!x", come x)
	pslNorm, pslWild, pslEcc map[string]bool
)

func pslCarica() {
	pslNorm, pslWild, pslEcc = map[string]bool{}, map[string]bool{}, map[string]bool{}
	zr, err := gzip.NewReader(bytes.NewReader(pslGz))
	if err != nil {
		return // senza elenco resta quello a mano (suffissiDoppi)
	}
	defer zr.Close()
	sc := bufio.NewScanner(zr)
	for sc.Scan() {
		r := strings.ToLower(strings.TrimSpace(sc.Text()))
		switch {
		case r == "" || strings.HasPrefix(r, "//"):
		case strings.HasPrefix(r, "!"):
			pslEcc[r[1:]] = true
		case strings.HasPrefix(r, "*."):
			pslWild[r[2:]] = true
		default:
			pslNorm[r] = true
		}
	}
}

// suffissoPubblico: quanti pezzi (da destra) del nome sono il suffisso pubblico secondo l'elenco
// ufficiale (almeno 1: il dominio di primo livello, come la regola "*" dell'elenco). l = il nome
// diviso sui punti. Un'eccezione ("!www.ck") vince su tutto: il suffisso è lei senza il primo pezzo.
func suffissoPubblico(l []string) int {
	pslUna.Do(pslCarica)
	n := 1
	for k := 1; k <= len(l); k++ {
		s := strings.Join(l[len(l)-k:], ".")
		if pslEcc[s] {
			return k - 1
		}
		if pslNorm[s] && k > n {
			n = k
		}
		if pslWild[s] && k+1 > n { // "*.s": anche il pezzo a sinistra fa parte del suffisso
			n = k + 1
		}
	}
	if n > len(l) {
		n = len(l)
	}
	return n
}
