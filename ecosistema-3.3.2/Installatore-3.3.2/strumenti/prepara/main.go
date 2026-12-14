// Prepara: copia in pacco/file i programmi da incorporare in TassoSetup.exe e scrive
// pacco/file/elenco.json (nomi, dimensioni, impronte SHA-256, versioni).
//
// Uso (lo chiama compila.sh):
//
//	go run ./strumenti/prepara -versione 3.2 \
//	   -tasso /percorso/Tasso.exe -tasso-versione 3.2 -tasso-licenza ../../tasso/LICENSE \
//	   -tasso-avvisi ../../tasso/codice/dist \
//	   -zip-dir ../tassozip -zip-versione 1.1.0 -pdf-dir ../tassopdf -pdf-versione 1.0.0 \
//	   -disinstalla "build/Disinstalla Tasso.exe"
package main

import (
	"bytes"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"tassosetup/installa"
)

func main() {
	uscita := flag.String("o", "pacco/file", "cartella dei file da incorporare")
	versione := flag.String("versione", "", "versione dell'ecosistema (Programmi e funzionalità)")
	tasso := flag.String("tasso", "/tmp/tb7/Tasso.exe", "Tasso.exe da incorporare (la build firmata)")
	tassoVer := flag.String("tasso-versione", "", "versione di Tasso (finisce nel file VERSIONE)")
	tassoLic := flag.String("tasso-licenza", "", "LICENSE di Tasso")
	// LICENZE.txt e LICENSES.txt: gli avvisi dei componenti di terze parti dentro Tasso.exe (PresentMon,
	// caratteri, WebView2, wazero, ooz, Bergamot...). Le licenze MIT, BSD, OFL e Apache chiedono che
	// arrivino insieme al programma: senza, l'installatore non si prepara.
	tassoAvvisi := flag.String("tasso-avvisi", "../../tasso/codice/dist", "cartella con LICENZE.txt, LICENSES.txt e i manuali PDF di Tasso")
	zipDir := flag.String("zip-dir", "../tassozip", "repository di Tasso Zip")
	zipVer := flag.String("zip-versione", "", "versione di Tasso Zip")
	pdfDir := flag.String("pdf-dir", "../tassopdf", "repository di Tasso PDF")
	pdfVer := flag.String("pdf-versione", "", "versione di Tasso PDF")
	// 3.2: gli sfondi del desktop abbinati ai temi (JPEG 4K), in Programmi\Tasso\sfondi\. Senza,
	// Tasso nasconde la funzione: per una prova va bene, per pubblicare no.
	tassoSfondi := flag.String("tasso-sfondi", "../../tasso/codice/sfondi/4k", "cartella con gli sfondi 4K di Tasso (tasso-*.jpg)")
	disinst := flag.String("disinstalla", "build/"+installa.NomeDisinstalla, "disinstallatore compilato")
	rilascio := flag.Bool("rilascio", false, "installatore da pubblicare: exe compilati in modo pulito o niente (lo passa compila.sh con FIRMA=si)")
	flag.Parse()
	if *versione == "" || *tassoVer == "" || *zipVer == "" || *pdfVer == "" {
		esci(fmt.Errorf("servono -versione, -tasso-versione, -zip-versione e -pdf-versione"))
	}
	// collaudo 3.3.2 (E-01): l'installatore ha la versione di Tasso (quella di main.go, che compila.sh
	// controlla): TassoSetup.sha256 dice "tasso <versione>" e le versioni installate si aggiornano
	if *versione != *tassoVer {
		esci(fmt.Errorf("-versione %s diversa da -tasso-versione %s: l'installatore deve avere la versione di Tasso", *versione, *tassoVer))
	}
	// svuota la cartella (tranne LEGGIMI.txt)
	voci, _ := os.ReadDir(*uscita)
	for _, v := range voci {
		if v.Name() != "LEGGIMI.txt" {
			esci(os.RemoveAll(filepath.Join(*uscita, v.Name())))
		}
	}
	// exe compilati in modo pulito: con -trimpath e senza percorsi del PC di chi compila (replace
	// verso cartelle assolute come /root/go/... o /tmp/wazero finiscono dentro l'exe)
	for _, exe := range []string{*tasso, filepath.Join(*zipDir, "dist", "TassoZip.exe"), filepath.Join(*pdfDir, "dist", "TassoPDF.exe"), *disinst} {
		if problema := buildSporca(exe); problema != "" {
			if *rilascio {
				esci(fmt.Errorf("%s: %s", exe, problema))
			}
			fmt.Fprintf(os.Stderr, "ATTENZIONE: %s: %s (va bene per una prova, non per pubblicare)\n", exe, problema)
		}
	}
	// la versione scritta nell'elenco (che l'aggiornamento automatico confronta) deve essere quella
	// dentro l'exe (informazioni di versione): se no Tasso aggiornerebbe, o non aggiornerebbe, a vuoto
	for _, v := range [][2]string{{filepath.Join(*zipDir, "dist", "TassoZip.exe"), *zipVer}, {filepath.Join(*pdfDir, "dist", "TassoPDF.exe"), *pdfVer}} {
		if problema := versioneDiversa(v[0], v[1]); problema != "" {
			if *rilascio {
				esci(fmt.Errorf("%s: %s", v[0], problema))
			}
			fmt.Fprintf(os.Stderr, "ATTENZIONE: %s: %s\n", v[0], problema)
		}
	}
	// Tasso.exe: la versione scritta dentro (TASSO-VERSIONE=x;, come versioneDentro in
	// tasso/codice/version.go) deve essere proprio -tasso-versione, che finisce nel file VERSIONE
	// (grande-3): se no Tasso in Programmi direbbe una versione e ne sarebbe un'altra
	if problema := tassoVersioneDiversa(*tasso, *tassoVer); problema != "" {
		if *rilascio {
			esci(fmt.Errorf("%s: %s", *tasso, problema))
		}
		fmt.Fprintf(os.Stderr, "ATTENZIONE: %s: %s\n", *tasso, problema)
	}
	e := installa.Elenco{Versione: *versione}
	aggiungi := func(id installa.Programma, nome, ver, avvio string, file [][2]string, testi map[string]string) {
		p := installa.ProgElenco{ID: id, Nome: nome, Versione: ver, Avvio: avvio}
		dir := filepath.Join(*uscita, string(id))
		esci(os.MkdirAll(dir, 0o755))
		for _, f := range file { // [origine, nome dentro]
			fe, err := copia(f[0], filepath.Join(dir, f[1]))
			esci(err)
			fe.Nome = f[1]
			p.File = append(p.File, fe)
		}
		for n, t := range testi {
			esci(os.WriteFile(filepath.Join(dir, n), []byte(t), 0o644))
			fe, err := impronta(filepath.Join(dir, n))
			esci(err)
			fe.Nome = n
			p.File = append(p.File, fe)
		}
		e.Programmi = append(e.Programmi, p)
	}
	tf := [][2]string{{*tasso, "Tasso.exe"}}
	if *tassoLic != "" {
		tf = append(tf, [2]string{*tassoLic, "LICENSE"})
	}
	for _, n := range []string{"LICENZE.txt", "LICENSES.txt"} {
		da := filepath.Join(*tassoAvvisi, n)
		if fi, err := os.Stat(da); err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 {
			esci(fmt.Errorf("manca %s (avvisi delle licenze di Tasso): passa -tasso-avvisi", da))
		}
		tf = append(tf, [2]string{da, n})
	}
	// Il manuale (italiano e inglese), come in Tasso.zip: senza, in Programmi\Tasso non c'era nessun
	// manuale (prova sul PC vero di Tasso 3.2). Per pubblicare è obbligatorio.
	for _, n := range []string{"Manuale_Tasso.pdf", "Manual_Tasso_EN.pdf"} {
		da := filepath.Join(*tassoAvvisi, n)
		if fi, err := os.Stat(da); err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 {
			if *rilascio {
				esci(fmt.Errorf("manca %s (manuale di Tasso): passa -tasso-avvisi", da))
			}
			fmt.Fprintf(os.Stderr, "ATTENZIONE: manca %s: l'installatore non metterà il manuale\n", da)
			continue
		}
		tf = append(tf, [2]string{da, n})
	}
	sf, err := sfondiTasso(*tassoSfondi)
	if err != nil {
		if *rilascio {
			esci(err)
		}
		fmt.Fprintf(os.Stderr, "ATTENZIONE: %v (per quei temi niente sfondo abbinato; senza nessuno sfondo Tasso nasconde la funzione)\n", err)
	}
	tf = append(tf, sf...)
	// VERSIONE: lo legge Tasso (selfupdate.go/taskExeCheck) per sapere che versione c'è in Programmi
	aggiungi(installa.ProgTasso, "Tasso", *tassoVer, "Tasso.exe", tf, map[string]string{"VERSIONE": *tassoVer})
	aggiungi(installa.ProgZip, "Tasso Zip", *zipVer, "TassoZip.exe", [][2]string{
		{filepath.Join(*zipDir, "dist", "TassoZip.exe"), "TassoZip.exe"},
		{filepath.Join(*zipDir, "LEGGIMI.txt"), "LEGGIMI.txt"},
		{filepath.Join(*zipDir, "LICENSE"), "LICENSE"},
		{filepath.Join(*zipDir, "LICENZE.txt"), "LICENZE.txt"},
	}, nil)
	aggiungi(installa.ProgPDF, "Tasso PDF", *pdfVer, "TassoPDF.exe", [][2]string{
		{filepath.Join(*pdfDir, "dist", "TassoPDF.exe"), "TassoPDF.exe"},
		{filepath.Join(*pdfDir, "LEGGIMI.txt"), "LEGGIMI.txt"},
		{filepath.Join(*pdfDir, "LICENSE"), "LICENSE"},
		{filepath.Join(*pdfDir, "LICENZE.txt"), "LICENZE.txt"},
	}, nil)
	aggiungi(installa.ProgSetup, "Disinstalla Tasso", *versione, installa.NomeDisinstalla,
		[][2]string{{*disinst, installa.NomeDisinstalla}}, nil)
	b, err := json.MarshalIndent(e, "", "  ")
	esci(err)
	esci(os.WriteFile(filepath.Join(*uscita, installa.NomeElenco), b, 0o644))
	for _, p := range e.Programmi {
		for _, f := range p.File {
			fmt.Printf("%-6s %-22s %10d  %s\n", p.ID, f.Nome, f.Dim, f.SHA256)
		}
	}
}

// sfondiAttesi: gli sfondi di Tasso 3.2 (gli stessi di tasso/codice/sfondi, sfondi.Tutti()).
var sfondiAttesi = []string{"gaming", "neonrgb", "oro", "argento", "nebbia", "blunotte", "sabbia"}

// sfondiTasso: i file tasso-<id>.jpg della cartella, da installare in sfondi/ ([origine, nome
// dentro]). Errore se ne manca anche uno solo (in prova è solo un avviso, con quelli che ci sono).
func sfondiTasso(dir string) ([][2]string, error) {
	if dir == "" {
		return nil, fmt.Errorf("nessuna cartella degli sfondi (-tasso-sfondi)")
	}
	var out [][2]string
	var mancano []string
	for _, id := range sfondiAttesi {
		n := "tasso-" + id + ".jpg"
		f := filepath.Join(dir, n)
		if fi, err := os.Lstat(f); err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 {
			mancano = append(mancano, n)
			continue
		}
		out = append(out, [2]string{f, "sfondi/" + n})
	}
	if len(mancano) > 0 {
		return out, fmt.Errorf("in %s mancano gli sfondi %s", dir, strings.Join(mancano, ", "))
	}
	return out, nil
}

// buildSporca: "" se l'exe Go è compilato con -trimpath e senza replace verso percorsi assoluti.
func buildSporca(exe string) string {
	bi, err := buildinfo.ReadFile(exe)
	if err != nil {
		return "non riesco a leggere come è stato compilato (" + err.Error() + ")"
	}
	trim := false
	for _, s := range bi.Settings {
		if s.Key == "-trimpath" && s.Value == "true" {
			trim = true
		}
	}
	if !trim {
		return "compilato senza -trimpath (dentro restano i percorsi del PC di chi compila)"
	}
	for _, s := range bi.Settings {
		// una build di prova (Tasso-collaudo.exe, -tags collaudo) non va mai dentro TassoSetup
		if s.Key == "-tags" && strings.Contains(","+s.Value+",", ",collaudo,") {
			return "build di prova (-tags collaudo): non va pubblicata"
		}
	}
	for _, d := range bi.Deps {
		if r := d.Replace; r != nil && assoluto(r.Path) {
			return "dentro c'è il percorso " + r.Path + " (replace in go.mod verso una cartella assoluta): usa una copia in third_party"
		}
	}
	return ""
}

// versioneDiversa: "" se la FileVersion dentro l'exe (informazioni di versione, es. "1.3.3.0") è
// uguale a ver ("1.3.3"); altrimenti il motivo.
func versioneDiversa(exe, ver string) string {
	b, err := os.ReadFile(exe)
	if err != nil {
		return "non riesco a leggerlo (" + err.Error() + ")"
	}
	dentro := fileVersion(b)
	if dentro == "" {
		return "nell'exe non trovo la versione (FileVersion)"
	}
	if installa.PiuNuova(dentro, ver) || installa.PiuNuova(ver, dentro) {
		return "nell'exe c'è la versione " + dentro + ", ma -versione dice " + ver
	}
	return ""
}

// marcaTasso: il segno davanti alla versione scritta in chiaro dentro Tasso.exe (version.go di Tasso).
const marcaTasso = "TASSO-VERSIONE="

// versioneTasso: la versione scritta dentro un Tasso.exe ("TASSO-VERSIONE=3.3;"), come
// versioneDentro di Tasso: "" se non c'è o se ce ne sono due diverse.
func versioneTasso(b []byte) string {
	trovata := ""
	for resto := b; ; {
		i := bytes.Index(resto, []byte(marcaTasso))
		if i < 0 {
			break
		}
		resto = resto[i+len(marcaTasso):]
		j := 0
		for j < len(resto) && j <= 20 && (resto[j] == '.' || (resto[j] >= '0' && resto[j] <= '9')) {
			j++
		}
		if j == 0 || j > 20 || j >= len(resto) || resto[j] != ';' {
			continue // il solo prefisso (Tasso lo usa per cercare), non una versione
		}
		v := string(resto[:j])
		if trovata != "" && trovata != v {
			return ""
		}
		trovata = v
	}
	return trovata
}

// tassoVersioneDiversa: "" se dentro Tasso.exe c'è proprio la versione ver; altrimenti il motivo.
// Uguale carattere per carattere: anche l'aggiornamento di Tasso confronta così (selfupdate.go).
func tassoVersioneDiversa(exe, ver string) string {
	b, err := os.ReadFile(exe)
	if err != nil {
		return "non riesco a leggerlo (" + err.Error() + ")"
	}
	dentro := versioneTasso(b)
	if dentro == "" {
		return "nell'exe non trovo la versione di Tasso (" + marcaTasso + ")"
	}
	if dentro != ver {
		return "nell'exe c'è la versione " + dentro + ", ma -tasso-versione dice " + ver
	}
	return ""
}

// fileVersion: il valore di "FileVersion" nelle informazioni di versione (UTF-16) di un exe.
func fileVersion(b []byte) string {
	chiave := utf16le("FileVersion\x00")
	i := strings.Index(string(b), string(chiave))
	if i < 0 {
		return ""
	}
	i += len(chiave)
	for i+1 < len(b) && b[i] == 0 && b[i+1] == 0 { // allineamento a 4 byte
		i += 2
	}
	var r []rune
	for ; i+1 < len(b) && len(r) < 32; i += 2 {
		c := rune(b[i]) | rune(b[i+1])<<8
		if c == 0 {
			break
		}
		r = append(r, c)
	}
	return strings.TrimSpace(string(r))
}

func utf16le(s string) []byte {
	var out []byte
	for _, c := range s {
		out = append(out, byte(c), byte(c>>8))
	}
	return out
}

func assoluto(p string) bool {
	return strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\\`) || len(p) > 2 && p[1] == ':' && (p[2] == '\\' || p[2] == '/')
}

func copia(da, a string) (installa.FileElenco, error) {
	if err := os.MkdirAll(filepath.Dir(a), 0o755); err != nil { // sfondi/...
		return installa.FileElenco{}, err
	}
	r, err := os.Open(da)
	if err != nil {
		return installa.FileElenco{}, err
	}
	defer r.Close()
	w, err := os.Create(a)
	if err != nil {
		return installa.FileElenco{}, err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(w, h), r)
	if e := w.Close(); err == nil {
		err = e
	}
	return installa.FileElenco{SHA256: hex.EncodeToString(h.Sum(nil)), Dim: n}, err
}

func impronta(p string) (installa.FileElenco, error) {
	b, err := os.ReadFile(p)
	h := sha256.Sum256(b)
	return installa.FileElenco{SHA256: hex.EncodeToString(h[:]), Dim: int64(len(b))}, err
}

func esci(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "prepara:", err)
		os.Exit(1)
	}
}
