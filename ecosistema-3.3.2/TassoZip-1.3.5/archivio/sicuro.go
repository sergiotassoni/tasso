// Tasso Zip - comprime ed estrae i tuoi file.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

package archivio

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Limiti contro le "zip bomb" (archivi piccoli che diventano enormi una volta estratti).
type Limiti struct {
	// Rapporto massimo tra dati estratti e dimensione dell'archivio...
	MaxRapporto int64
	// ...che conta solo oltre questa quantità di dati (sotto, qualunque rapporto va bene).
	SogliaRapporto int64
	// Massimo assoluto di dati estratti (0 = nessun massimo oltre al rapporto e al disco).
	MaxTotale int64
	// Numero massimo di voci (file e cartelle) nell'archivio.
	MaxVoci int
	// Spazio da lasciare sempre libero sul disco.
	MargineDisco int64
}

// LimitiPredefiniti: valori pensati per non bloccare mai un archivio normale.
// Un archivio di 10 MB può dare fino a 10 GB (rapporto 1000), e comunque fino a 1 GB
// qualunque sia il rapporto; mai più di 2 TB in tutto; sul disco restano sempre 512 MB liberi.
// (Prima 1 GB era 8 GB: un xz di poche centinaia di KB poteva scrivere 8 GB prima di fermarsi.)
func LimitiPredefiniti() Limiti {
	return Limiti{
		MaxRapporto:    1000,
		SogliaRapporto: 1 << 30,
		MaxTotale:      2 << 40,
		MaxVoci:        1_000_000,
		MargineDisco:   512 << 20,
	}
}

// consentito: quanti byte si possono estrarre da un archivio grande dimArchivio.
func (l Limiti) consentito(dimArchivio int64) int64 {
	max := l.SogliaRapporto
	if l.MaxRapporto > 0 && dimArchivio > 0 && dimArchivio < (1<<62)/l.MaxRapporto {
		if r := dimArchivio * l.MaxRapporto; r > max {
			max = r
		}
	}
	if l.MaxTotale > 0 && max > l.MaxTotale {
		max = l.MaxTotale
	}
	if max <= 0 {
		max = 1 << 62
	}
	return max
}

// Avanzamento: a che punto è il lavoro.
type Avanzamento struct {
	Fatto  int64  // byte fatti
	Totale int64  // byte in tutto (0 se non si sa)
	Nome   string // file su cui sta lavorando
}

// FunzioneAvanzamento riceve l'avanzamento (spesso: chi la usa deve rallentare gli aggiornamenti).
// Comprimi la chiama una volta alla volta, anche quando lavora con più core (7z).
type FunzioneAvanzamento func(Avanzamento)

// nomeTemporaneo: nome della cartella o del file di lavoro, accanto al risultato.
func nomeTemporaneo(ext string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return ".tassozip-" + hex.EncodeToString(b) + ext
}

// creaCartellaTemporanea crea la cartella di lavoro dentro "dove".
func creaCartellaTemporanea(dove string) (string, error) {
	for i := 0; i < 20; i++ {
		p := filepath.Join(dove, nomeTemporaneo(".tmp"))
		err := os.Mkdir(p, 0o755)
		if err == nil {
			return p, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
	}
	return "", errors.New("non riesco a creare la cartella di lavoro")
}

// spostaConNomeLibero sposta "da" nella cartella "dove" con il nome "nome", oppure
// "nome (2)", "nome (3)"... se esiste già. Non sovrascrive mai. Restituisce il percorso finale.
func spostaConNomeLibero(da, dove, nome string, cartella bool) (string, error) {
	for n := 1; n < 100000; n++ {
		a := filepath.Join(dove, NomeNumero(nome, cartella, n))
		err := rinominaSeLibero(da, a)
		if err == nil {
			return a, nil
		}
		if !errors.Is(err, errEsisteGia) {
			return "", err
		}
	}
	return "", errors.New("troppi file con lo stesso nome")
}

// destinazione: la cartella di lavoro in cui si estraggono i file, con tutti i controlli.
type destinazione struct {
	ctx        context.Context
	radice     string // cartella di lavoro (nuova e vuota)
	limiti     Limiti
	consentito int64
	scritti    int64
	voci       int
	file       int
	rinominati int
	saltati    []string
	cartelle   map[string]string // percorso nell'archivio (chiave) -> percorso vero relativo
	// nomeVeroQui: voci in cima alla cartella di lavoro che hanno già preso un "(2)" là dentro
	// (file e cartella con lo stesso nome nell'archivio) -> nome dell'archivio. In ModoQui il
	// numero si sceglie una volta sola alla fine: "dir (3)" e non "dir (2) (2)" (fin331-13).
	nomeVeroQui map[string]string
	avanzamento func(nome string, n int64)
	prossimoCtl int64 // quando ricontrollare lo spazio libero
	buf         []byte
	// filtro: nil = tutto; altrimenti dice se la voce va estratta e con che nome.
	filtro func(nome string) (string, bool)
	ultimo string // percorso relativo (alla radice) dell'ultimo file scritto
	// scrittiQui: nome nell'archivio (dopo il filtro, pezzi puliti, chiave) -> percorso del file
	// scritto; serve agli hard link dei tar (ZP01-3). In prova vale "" (niente sul disco).
	scrittiQui map[string]string
	// dateCartelle: le date delle cartelle dell'archivio, da rimettere alla fine (ZP01-7).
	dateCartelle map[string]time.Time
	// prova: "Verifica". Legge e controlla tutti i dati (somme di controllo comprese) ma non
	// scrive niente sul disco.
	prova         bool
	cartelleProva int
	// zona: il "marchio del web" dell'archivio (contenuto di :Zone.Identifier), da mettere su
	// ogni file estratto. nil = l'archivio non viene da internet.
	zona []byte
	// falliti: file con i dati rovinati, non estratti (gli altri sì). primoErrore: il primo di
	// questi errori (se non esce nessun file, l'estrazione fallisce con questo).
	falliti     []string
	primoErrore error
	// ultimoScritto: percorso completo dell'ultimo file scritto (per toglierlo se dopo la
	// scrittura la somma di controllo dice che è rovinato); ultimoPrima: d.ultimo di prima.
	ultimoScritto string
	ultimoPrima   string
}

// NormalizzaNome: il nome di una voce come lo mostra Tasso Zip ("/" come separatore,
// niente "/" all'inizio o alla fine, niente pezzi "." o vuoti).
func NormalizzaNome(n string) string {
	n = strings.ReplaceAll(n, `\`, "/")
	var pezzi []string
	for _, p := range strings.Split(n, "/") {
		if p == "" || p == "." {
			continue
		}
		pezzi = append(pezzi, p)
	}
	return strings.Join(pezzi, "/")
}

// filtroSelezione: solo le voci scelte (e quello che c'è dentro le cartelle scelte, se non è
// esatto), togliendo il prefisso indicato.
func filtroSelezione(sel []string, prefisso string, esatto bool) func(string) (string, bool) {
	prefisso = NormalizzaNome(prefisso)
	if len(sel) == 0 && prefisso == "" {
		return nil
	}
	scelti := make([]string, 0, len(sel))
	for _, x := range sel {
		if x = NormalizzaNome(x); x != "" {
			scelti = append(scelti, x)
		}
	}
	return func(nome string) (string, bool) {
		n := NormalizzaNome(nome)
		if len(scelti) > 0 {
			ok := false
			for _, x := range scelti {
				if n == x || !esatto && strings.HasPrefix(n, x+"/") {
					ok = true
					break
				}
			}
			if !ok {
				return "", false
			}
		}
		if prefisso != "" {
			if !strings.HasPrefix(n, prefisso+"/") {
				return "", false
			}
			n = n[len(prefisso)+1:]
		}
		return n, n != ""
	}
}

// vuole: la voce va estratta? (per non aprire nemmeno quelle da saltare)
func (d *destinazione) vuole(nome string) bool {
	if d.filtro == nil {
		return true
	}
	_, ok := d.filtro(nome)
	return ok
}

func nuovaDestinazione(ctx context.Context, radice string, limiti Limiti, dimArchivio int64) *destinazione {
	return &destinazione{
		ctx:         ctx,
		radice:      radice,
		limiti:      limiti,
		consentito:  limiti.consentito(dimArchivio),
		cartelle:    map[string]string{},
		nomeVeroQui: map[string]string{},
		scrittiQui:  map[string]string{},
		buf:         make([]byte, 256<<10),
	}
}

func chiave(s string) string {
	if suWindows {
		return chiaveWindows(s) // su Windows "Foto" e "foto" sono la stessa cartella
	}
	return s
}

// chiaveWindows (giro 3, Z10): come confronta i nomi NTFS, che porta tutto in MAIUSCOLO lettera
// per lettera (tabella $UpCase), non in minuscolo: così il segno del Kelvin "K" (U+212A) e "k"
// restano due nomi diversi, come per Windows ("k" in minuscolo li univa).
func chiaveWindows(s string) string { return strings.ToUpper(s) }

// controllaDichiarato: prima di cominciare, se l'archivio dichiara già troppi dati, mi fermo subito.
func (d *destinazione) controllaDichiarato(totale int64, voci int) error {
	if d.limiti.MaxVoci > 0 && voci > d.limiti.MaxVoci {
		return ErrTroppeVoci
	}
	if d.prova {
		return nil // niente scritto sul disco: niente limiti di spazio
	}
	if totale > d.consentito {
		return ErrBomba
	}
	if lib := spazioLibero(d.radice); lib >= 0 && totale > lib-d.limiti.MargineDisco {
		return fmt.Errorf("%w: servono %d MB", ErrSpazio, totale>>20)
	}
	return nil
}

func (d *destinazione) annullato() error {
	select {
	case <-d.ctx.Done():
		return ErrAnnullato
	default:
		return nil
	}
}

func (d *destinazione) nuovaVoce() error {
	d.voci++
	if d.limiti.MaxVoci > 0 && d.voci > d.limiti.MaxVoci {
		return ErrTroppeVoci
	}
	return d.annullato()
}

// salta: una voce non estratta (collegamenti, nomi pericolosi...), con il motivo.
func (d *destinazione) salta(nome, motivo string) {
	if len(d.saltati) < 1000 {
		d.saltati = append(d.saltati, nome+" ("+motivo+")")
	}
}

// cartella crea (se serve) la cartella dell'archivio fatta di questi pezzi e ne restituisce
// il percorso vero relativo. Se al posto di una cartella c'è già un file con quel nome,
// la cartella prende un nome nuovo "(2)" e tutte le voci dentro la seguono.
func (d *destinazione) cartella(pezzi []string) (string, error) {
	vero := ""
	arch := ""
	for _, p := range pezzi {
		if arch == "" {
			arch = p
		} else {
			arch = arch + "/" + p
		}
		if v, ok := d.cartelle[chiave(arch)]; ok {
			vero = v
			continue
		}
		var scelto string
		for n := 1; ; n++ {
			if n > 10000 {
				return "", errors.New("troppi nomi uguali")
			}
			cand := filepath.Join(vero, NomeNumero(p, true, n))
			full := filepath.Join(d.radice, cand)
			err := os.Mkdir(full, 0o755)
			if err == nil {
				scelto = cand
				if n > 1 {
					d.rinominati++
					if vero == "" {
						d.nomeVeroQui[cand] = p
					}
				}
				break
			}
			if errors.Is(err, fs.ErrExist) {
				fi, e := os.Lstat(full)
				if e == nil && fi.IsDir() && fi.Mode()&fs.ModeSymlink == 0 {
					scelto = cand // la cartella c'è già (creata da noi): va bene
					break
				}
				continue // c'è un file con quel nome: provo "(2)"
			}
			return "", err
		}
		d.cartelle[chiave(arch)] = scelto
		vero = scelto
	}
	return vero, nil
}

// creaCartella: voce "cartella" dell'archivio.
func (d *destinazione) creaCartella(nome string, quando time.Time) error {
	if d.filtro != nil {
		n, ok := d.filtro(nome)
		if !ok {
			return d.annullato()
		}
		nome = n
	}
	if err := d.nuovaVoce(); err != nil {
		return err
	}
	pezzi, ok := NomeSicuro(nome)
	if !ok {
		d.salta(nome, "percorso_non_sicuro")
		return nil
	}
	if d.prova {
		d.cartelleProva++
		return nil
	}
	rel, err := d.cartella(pezzi)
	if err == nil && dataValida(quando) {
		if d.dateCartelle == nil {
			d.dateCartelle = map[string]time.Time{}
		}
		d.dateCartelle[rel] = quando
	}
	return err
}

// dataValida: una data da rimettere sul file (dal 1970: prima del 1981 si perdeva, ZP01-9).
func dataValida(t time.Time) bool {
	return !t.IsZero() && t.Unix() >= 0 && t.Year() < 2200
}

// rimettiDateCartelle: alla fine, quando dentro non si scrive più niente, le date delle
// cartelle come nell'archivio (prima le più profonde).
func (d *destinazione) rimettiDateCartelle() {
	if d.prova || len(d.dateCartelle) == 0 {
		return
	}
	rel := make([]string, 0, len(d.dateCartelle))
	for r := range d.dateCartelle {
		rel = append(rel, r)
	}
	sort.Slice(rel, func(i, j int) bool {
		return strings.Count(rel[i], string(filepath.Separator)) > strings.Count(rel[j], string(filepath.Separator))
	})
	for _, r := range rel {
		q := d.dateCartelle[r]
		_ = os.Chtimes(filepath.Join(d.radice, r), q, q)
	}
}

// creaCollegamentoFisso: hard link di un tar verso un file già uscito dallo stesso archivio
// (dentro la cartella di lavoro): esce come copia di quel file. false = il file non c'è
// (fuori dalla selezione, nome non sicuro, non ancora uscito): il chiamante lo salta.
func (d *destinazione) creaCollegamentoFisso(nome, bersaglio string, quando time.Time) (bool, error) {
	if d.filtro != nil {
		if _, ok := d.filtro(nome); !ok {
			return true, d.annullato() // il link non è fra quelli scelti: niente da fare
		}
		n, ok := d.filtro(bersaglio)
		if !ok {
			return false, nil
		}
		bersaglio = n
	}
	pz, ok := NomeSicuro(bersaglio)
	if !ok {
		return false, nil
	}
	src, ok := d.scrittiQui[chiave(strings.Join(pz, "/"))]
	if !ok {
		return false, nil
	}
	if d.prova {
		return true, d.creaFile(nome, strings.NewReader(""), quando)
	}
	f, err := os.Open(src)
	if err != nil {
		return false, nil
	}
	defer f.Close()
	sl := false
	if fi, err := f.Stat(); err == nil {
		sl = fi.Mode().Perm()&0o200 == 0
	}
	return true, d.creaFileAttr(nome, f, quando, sl)
}

// creaFile: voce "file" dell'archivio. Non sovrascrive mai: se il nome c'è già usa "(2)".
func (d *destinazione) creaFile(nome string, r io.Reader, quando time.Time) error {
	return d.creaFileAttr(nome, r, quando, false)
}

// creaFileAttr: come creaFile; soloLettura rimette l'attributo "sola lettura" (ZP01-8).
func (d *destinazione) creaFileAttr(nome string, r io.Reader, quando time.Time, soloLettura bool) error {
	if d.filtro != nil {
		n, ok := d.filtro(nome)
		if !ok {
			return d.annullato()
		}
		nome = n
	}
	if err := d.nuovaVoce(); err != nil {
		return err
	}
	pezzi, ok := NomeSicuro(nome)
	if !ok && !d.prova {
		d.salta(nome, "percorso_non_sicuro")
		// I dati si leggono lo stesso (e si buttano): nei 7z la somma di controllo e la
		// posizione dei file dopo dipendono da questa lettura.
		_, err := d.copia(io.Discard, r, nome)
		return err
	}
	// In prova i dati si controllano anche con un nome strano (non scrivo niente: nessun danno).
	if d.prova {
		if _, err := d.copia(io.Discard, r, nome); err != nil {
			return err
		}
		d.file++
		if ok {
			d.scrittiQui[chiave(strings.Join(pezzi, "/"))] = ""
		}
		return nil
	}
	for _, p := range strings.Split(strings.ReplaceAll(nome, `\`, "/"), "/") {
		if nomeTroppoLungo(p) {
			d.rinominati++ // accorciato: lo dico come i nomi doppi
			break
		}
	}
	dir, err := d.cartella(pezzi[:len(pezzi)-1])
	if err != nil {
		return err
	}
	ultimo := pezzi[len(pezzi)-1]
	var f *os.File
	var percorso string
	for n := 1; ; n++ {
		if n > 10000 {
			return errors.New("troppi nomi uguali")
		}
		percorso = filepath.Join(d.radice, dir, NomeNumero(ultimo, false, n))
		f, err = os.OpenFile(percorso, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			if n > 1 {
				d.rinominati++
				if dir == "" {
					d.nomeVeroQui[NomeNumero(ultimo, false, n)] = ultimo
				}
			}
			break
		}
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		return err
	}
	_, errCopia := d.copia(f, r, nome)
	errChiudi := f.Close()
	if errCopia == nil {
		errCopia = errChiudi
	}
	if errCopia != nil {
		_ = os.Remove(percorso) // niente file a metà
		return errCopia
	}
	if d.zona != nil {
		scriviZona(percorso, d.zona)
	}
	if dataValida(quando) {
		_ = os.Chtimes(percorso, quando, quando)
	}
	if soloLettura {
		_ = os.Chmod(percorso, 0o444) // su Windows: FILE_ATTRIBUTE_READONLY
	}
	d.scrittiQui[chiave(strings.Join(pezzi, "/"))] = percorso
	d.ultimoPrima, d.ultimoScritto = d.ultimo, percorso
	if rel, e := filepath.Rel(d.radice, percorso); e == nil {
		d.ultimo = rel
	}
	d.file++
	return nil
}

// togliUltimo: il file appena scritto è rovinato (somma di controllo sbagliata): via.
func (d *destinazione) togliUltimo() {
	if d.ultimoScritto == "" || d.prova {
		return
	}
	_ = os.Remove(d.ultimoScritto)
	d.ultimoScritto, d.ultimo = "", d.ultimoPrima
	d.file--
}

// fallito: un file con i dati rovinati resta fuori; l'estrazione va avanti con gli altri.
func (d *destinazione) fallito(nome string, err error) {
	if d.primoErrore == nil {
		d.primoErrore = err
	}
	if len(d.falliti) < 1000 {
		d.falliti = append(d.falliti, nome+" (rovinato)")
	}
}

// copia scrive i dati controllando: annulla, limite contro le zip bomb e spazio libero.
func (d *destinazione) copia(w io.Writer, r io.Reader, nome string) (int64, error) {
	var tot int64
	for {
		if err := d.annullato(); err != nil {
			return tot, err
		}
		n, errL := r.Read(d.buf)
		if n > 0 {
			d.scritti += int64(n)
			if d.scritti > d.consentito && !d.prova {
				return tot, ErrBomba
			}
			if d.scritti >= d.prossimoCtl && !d.prova {
				d.prossimoCtl = d.scritti + 64<<20
				if lib := spazioLibero(d.radice); lib >= 0 && lib < d.limiti.MargineDisco {
					return tot, ErrSpazio
				}
			}
			if _, errS := w.Write(d.buf[:n]); errS != nil {
				return tot, errS
			}
			tot += int64(n)
			if d.avanzamento != nil {
				d.avanzamento(nome, int64(n))
			}
		}
		if errL == io.EOF {
			return tot, nil
		}
		if errL != nil {
			return tot, errL
		}
	}
}

// spostaQui: come spostaConNomeLibero (variabile per provare un errore a metà nei test).
var spostaQui = spostaConNomeLibero

// concludi sposta il risultato dalla cartella di lavoro alla cartella finale.
// Restituisce la cartella (o, in ModoQui, la cartella di destinazione) e il percorso
// finale dell'ultimo file scritto.
//
//	ModoNormale:  se dentro c'è una sola cartella, uso quella (niente "Foto\Foto\...");
//	ModoCartella: cartella col nome dell'archivio (se dentro c'è solo una cartella con
//	              lo stesso nome, uso quella);
//	ModoQui:      ogni elemento va direttamente in "dove" (mai sovrascrivere: "(2)").
func (d *destinazione) concludi(dove, nomeBase string, modo ModoEstrai) (string, string, error) {
	voci, err := os.ReadDir(d.radice)
	if err != nil {
		return "", "", err
	}
	primo, resto := "", ""
	if d.ultimo != "" {
		pz := strings.SplitN(d.ultimo, string(filepath.Separator), 2)
		primo = pz[0]
		if len(pz) == 2 {
			resto = pz[1]
		}
	}
	unaCartella := len(voci) == 1 && voci[0].IsDir() && voci[0].Type()&fs.ModeSymlink == 0
	if modo == ModoQui {
		// Tutto o niente: se uno spostamento non riesce, quelli già fatti tornano indietro
		// nella cartella di lavoro (che poi si cancella): niente estrazione a metà.
		ultimo := ""
		type spostato struct{ da, a string }
		var fatti []spostato
		// Giro 3, Z7: con due voci dello stesso nome, la prima dell'archivio tiene il nome e la
		// seconda prende "(2)", come in ModoNormale. Le voci che hanno già preso un "(2)" nella
		// cartella di lavoro si spostano DOPO le altre (prima "ok.txt", poi "ok (2).txt"), e fra
		// loro in ordine di numero ("(2)" … "(9)" prima di "(10)").
		sort.SliceStable(voci, func(i, j int) bool {
			_, ri := d.nomeVeroQui[voci[i].Name()]
			_, rj := d.nomeVeroQui[voci[j].Name()]
			if ri != rj {
				return !ri
			}
			return ri && len(voci[i].Name()) < len(voci[j].Name())
		})
		for _, v := range voci {
			da := filepath.Join(d.radice, v.Name())
			nome, giaContato := v.Name(), false
			if orig, ok := d.nomeVeroQui[nome]; ok {
				nome, giaContato = orig, true // il "(2)" della cartella di lavoro si rifà qui, una volta sola
			}
			fin, err := spostaQui(da, dove, nome, v.IsDir())
			if err != nil {
				rimasti := 0
				for i := len(fatti) - 1; i >= 0; i-- {
					if rinominaSeLibero(fatti[i].a, fatti[i].da) != nil {
						rimasti++
					}
				}
				if rimasti > 0 {
					// non sono riuscito a rimettere tutto com'era: lo dico (ZP01-13)
					return "", "", fmt.Errorf("%w (%d; %v)", ErrMetaRimasta, rimasti, err)
				}
				return "", "", err
			}
			fatti = append(fatti, spostato{da, fin})
			if fin != filepath.Join(dove, nome) && !giaContato {
				d.rinominati++ // c'era già: è diventato "(2)" (ZP01-5)
			}
			if v.Name() == primo {
				ultimo = filepath.Join(fin, resto)
			}
		}
		_ = os.Remove(d.radice)
		return dove, ultimo, nil
	}
	if unaCartella && (modo == ModoNormale || strings.EqualFold(voci[0].Name(), nomeBase)) {
		dentro := filepath.Join(d.radice, voci[0].Name())
		finale, err := spostaConNomeLibero(dentro, dove, voci[0].Name(), true)
		if err != nil {
			return "", "", err
		}
		if filepath.Base(finale) != voci[0].Name() {
			d.rinominati++
		}
		_ = os.Remove(d.radice) // ora è vuota
		ultimo := ""
		if d.ultimo != "" {
			ultimo = filepath.Join(finale, resto)
		}
		return finale, ultimo, nil
	}
	finale, err := spostaConNomeLibero(d.radice, dove, nomeBase, true)
	if err != nil {
		return "", "", err
	}
	if filepath.Base(finale) != nomeBase {
		d.rinominati++
	}
	mostra(finale) // la cartella di lavoro era nascosta
	ultimo := ""
	if d.ultimo != "" {
		ultimo = filepath.Join(finale, d.ultimo)
	}
	return finale, ultimo, nil
}
