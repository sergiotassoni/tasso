package traduce

// Il percorso della traduzione di tutta la schermata, senza le parti di Windows: dalle righe
// lette dall'OCR alle scritte pronte da disegnare. Lo usano la traduzione vera (F7), il banco
// di prova (--prova-traduzione) e i test su Linux, così si prova davvero quello che gira nel gioco.

import (
	"context"
	"image"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

// infoRiga: cosa è successo a una scritta (per il banco di prova e il controllo a mano).
type infoRiga struct {
	Grezzo, Corretto string
	Affid            int
	Tradotto, Fonte  string
	Ms               int64
	Scartata         string // perché non si mostra ("" = si mostra)
	X, Y, W, H       int
}

// blocchiLetti: dalle righe dell'OCR (scala f) alle scritte: divise per colonne, unite se l'OCR
// ha spezzato una riga, divise ai separatori, corrette, votate nel tempo (voti può essere nil),
// unite in paragrafi.
func blocchiLetti(img *image.RGBA, righe []RigaOCR, f float64, voti *votazione, adesso time.Time) []Blocco {
	return blocchiLettiIn(img, righe, f, voti, adesso, true)
}

// blocchiLettiIn: come blocchiLetti; con inglese=false (gioco in un'altra lingua) le righe
// restano come le ha lette l'OCR, senza le correzioni fatte per le parole inglesi.
func blocchiLettiIn(img *image.RGBA, righe []RigaOCR, f float64, voti *votazione, adesso time.Time, inglese bool) []Blocco {
	correggi := correggiRigaOCR
	if !inglese {
		correggi = rigaNonInglese
	}
	bl := segmenti(righe, f)
	for i := range bl {
		bl[i].Grezzo = bl[i].Testo
	}
	bl = unisciLettureDoppie(bl) // la stessa riga letta due volte in pezzi accavallati: una riga sola
	bl = unisciStessaRiga(bl)
	bl = unisciEtichette(img, bl)
	bl = spezzaSeparatori(bl)
	bl = spezzaPulsanti(bl)
	bl = togliFrecce(bl)
	bl = togliIconeTasti(bl)    // "Swing Sword O": l'icona del pulsante resta del gioco
	bl = togliSegniIcona(bl)    // "/Back", "'Close", "[Shipwreck": il segno è dell'icona
	bl = togliLetteraIcona(bl)  // "'t +5% damage": la freccia letta come una lettera
	bl = togliIconaParlante(bl) // "@ M16 Handler: …": l'icona della radio davanti a chi parla
	for i := range bl {
		if bl[i].Grezzo == "" {
			bl[i].Grezzo = bl[i].Testo
		}
		bl[i].Testo, bl[i].Affid = correggi(bl[i].Grezzo)
		bl[i].NonInglese = !inglese
		if voti != nil && img != nil {
			bl[i].Testo, bl[i].Affid = voti.scegli(img, bl[i], bl[i].Testo, bl[i].Affid, adesso)
		}
	}
	bl = spezzaIconeInMezzo(bl) // "Press t to sprint.": la "t" è la freccia dell'icona del tasto
	righe1 := append([]Blocco(nil), bl...)
	bl = unisciParagrafi(bl)
	bl = separaScelte(bl, righe1) // "Nice to meet you!" / "What's your first name?": due scelte
	for i := range bl {
		if bl[i].Righe > 1 {
			// paragrafo: il voto è quello del testo intero (anche la frase pronta intera)
			t, a := correggi(bl[i].Testo)
			bl[i].Testo, bl[i].Affid = t, a
		}
		bl[i].NonInglese = !inglese
		if voti != nil {
			bl[i].Mossa = voti.mossa(bl[i], adesso) // si muove con la telecamera?
		}
	}
	return bl
}

// separaScelte: i paragrafi uniti da unisciParagrafi fatti solo di righe corte che sono ognuna
// una frase chiusa da "?" o "!" tornano righe separate. Sono le scelte di un dialogo una sotto
// l'altra ("...Thanks." / "Nice to meet you!" / "What's your first name?", Persona 3; "What's
// going on?" / "What did you do to me?", prova 15:56): unite, la scelta "Nice to meet you!"
// mostrava "Piacere di conoscerti! Come ti chiami?", cioè anche il testo dell'altra scelta, e
// al fotogramma dopo (righe lette separate) "Piacere di conoscerti!". Ogni riga è già una frase
// intera: tradotta da sola è giusta e non cambia tra un fotogramma e l'altro.
// righe: le righe prima dell'unione (con il loro testo corretto).
func separaScelte(par, righe []Blocco) []Blocco {
	var out []Blocco
	for _, p := range par {
		if p.Righe <= 1 {
			out = append(out, p)
			continue
		}
		rp := rettBlocco(p)
		var dentro []Blocco
		for _, r := range righe {
			if max(1, r.Righe) == 1 && rettBlocco(r).In(rp) && strings.Contains(p.Testo, r.Testo) {
				dentro = append(dentro, r)
			}
		}
		if len(dentro) != p.Righe || !tutteScelte(dentro) {
			out = append(out, p)
			continue
		}
		sort.SliceStable(dentro, func(i, j int) bool { return dentro[i].Y < dentro[j].Y })
		out = append(out, dentro...)
	}
	return out
}

// tutteScelte: ogni riga è una frase corta (al massimo 7 parole) chiusa da "?" o "!".
func tutteScelte(bl []Blocco) bool {
	for _, b := range bl {
		t := strings.TrimRight(strings.TrimSpace(b.Testo), "\"'”’»)]")
		if t == "" || !strings.ContainsAny(t[len(t)-1:], "?!") || len(strings.Fields(t)) > 7 {
			return false
		}
	}
	return len(bl) >= 2
}

// rigaNonInglese: la riga di un gioco non in inglese, solo con gli spazi messi a posto.
func rigaNonInglese(grezzo string) (string, int) {
	s := strings.Join(strings.Fields(grezzo), " ")
	if s == "" || reSoloSimboli.MatchString(s) {
		return s, letturaDubbia
	}
	return s, letturaBuona
}

// motivoSoloNomi: la scritta è solo una lista di nomi (persone, giochi, negozi): resta com'è.
const motivoSoloNomi = "solo nomi propri"

// motivoNonTradurre: perché questa scritta non va tradotta ("" = va tradotta).
func motivoNonTradurre(b Blocco) string {
	if b.NonInglese {
		// gioco in un'altra lingua: i controlli con le parole inglesi qui scarterebbero tutto
		switch {
		case !daTradurreIn(b.Testo, false):
			return "non è testo da tradurre"
		case !formaPlausibile(b):
			return "forma strana"
		case b.Affid == letturaDubbia && !b.GiaMostrata:
			return "lettura incerta"
		case !rigaOCRAffidabile(togliSimboliSpuri(b.Testo), false):
			return "lettura incerta"
		case nomeConCodice(b.Testo):
			return motivoNomeCodice
		case reDataGioco.MatchString(b.Testo) && len(strings.Fields(b.Testo)) <= 3:
			return "non è testo da tradurre"
		case titoloDelGioco(b.Testo):
			return motivoNomeGioco
		}
		return ""
	}
	switch {
	case !daTradurre(b.Testo), soloParoleVuote(b.Testo):
		return "non è testo da tradurre"
	case letturaSpazzatura(b.Testo) != "":
		return letturaSpazzatura(b.Testo)
	case !formaPlausibile(b):
		return "forma strana"
	case b.Affid == letturaDubbia && !b.GiaMostrata: // già mostrata con lo stesso testo: la lettura è buona
		return "lettura incerta"
	case !letturaAffidabile(b.Testo):
		return "lettura incerta"
	case !rigaOCRAffidabile(togliSimboliSpuri(b.Testo), true):
		return "lettura incerta" // parola inventata, carattere strano, pezzo di parola (affidabilita_ocr.go)
	case soloNomiPropri(togliSimboliSpuri(b.Testo)):
		return motivoSoloNomi
	case logoLettoMale(b.Testo):
		return "lettura incerta" // logo o nome del canale letto male
	case parolacciaDubbia(b.Testo):
		return "lettura incerta" // parolaccia che può essere un errore dell'OCR
	case parolaSenzaVocali(b.Testo):
		return "lettura incerta" // "rm son'" al posto di "I'm sorry"
	case nomeConCodice(b.Testo):
		return motivoNomeCodice
	case reDataGioco.MatchString(b.Testo) && len(strings.Fields(b.Testo)) <= 3:
		return "non è testo da tradurre" // "4/7 Tue": la data del calendario del gioco
	case titoloVideo(b.Testo):
		return motivoTitoloVideo
	case titoloDelGioco(b.Testo):
		return motivoNomeGioco
	case fraseTroncata(b) != "":
		return motivoFraseTroncata
	}
	return ""
}

// controllaCompleta: colori della scritta, riquadro adattato alle lettere vere, e se accanto c'è
// una parola non letta (riga incompleta: non si traduce). Restituisce il motivo per scartarla.
// tutte: tutte le scritte lette della schermata (l'inchiostro di un'altra scritta letta accanto,
// come il pulsante vicino di una fila, non è una parola persa); può essere nil.
func controllaCompleta(img *image.RGBA, b *Blocco, tutte []Blocco) string {
	// passata la lettura incerta solo per la decisione già presa (motivoNonTradurre)
	b.Tenuta = b.GiaMostrata && b.Affid == letturaDubbia
	if m := motivoFratello(*b, fratelliDaGuardare(*b, tutte)); m != "" {
		return m
	}
	if img == nil {
		return ""
	}
	if senzaLettere(img, *b) {
		return motivoSenzaLettere
	}
	if m := motivoMondo(img, *b, tutte); m != "" {
		if !(b.GiaMostrata && motivoTenibile(m)) {
			return m // insegna, cartello, nome sulla mappa: resta del gioco
		}
		b.Tenuta = true // resta tradotta solo per la decisione già presa
	}
	coloriBlocco(img, b)
	// Già tradotta e confermata con lo stesso testo esatto: una parola accanto non letta in questo
	// fotogramma non la fa tornare in inglese (regola di Sergio 26/11: niente salti italiano/inglese).
	if m := rigaVicinaMancante(img, *b, tutte); m != "" {
		if !b.GiaMostrata {
			return m
		}
		b.Tenuta = true
	}
	if b.Righe <= 1 && b.Affid != letturaCatalog && scrittaContinuaTra(img, *b, tutte) && !fraseConPocoAccanto(img, *b, tutte) {
		if !b.GiaMostrata {
			return "riga incompleta (parola accanto non letta)"
		}
		b.Tenuta = true
	}
	// una parola maiuscola del catalogo con lettere scure su un fondo più chiaro e altre lettere
	// uguali accanto non lette ("CLUMP [WEIGHT]" sulla targa gialla di una macchina): è una
	// parola di un cartello del mondo letto a metà, non una voce dell'interfaccia
	if b.Righe <= 1 && b.Affid == letturaCatalog && len(strings.Fields(b.Testo)) == 1 && tuttoMaiuscolo(b.Testo) &&
		luce(b.Inchiostro)+40 < luce(b.Sfondo) && scrittaContinuaTra(img, *b, tutte) && !fraseConPocoAccanto(img, *b, tutte) {
		return "riga incompleta (parola accanto non letta)"
	}
	adattaAInchiostro(img, b)
	return ""
}

// fratelliDaGuardare: le scritte accanto che possono far restare b in inglese come pezzo di una
// frase letta male. Per una scritta già tradotta e confermata con lo stesso testo (GiaMostrata)
// non contano i pezzetti di una o due parole letti male accanto ("nay g." accanto a "IMPACT IN
// 86", prova 15:56): è la stessa regola di conIngleseAccanto, niente salti italiano/inglese.
func fratelliDaGuardare(b Blocco, tutte []Blocco) []Blocco {
	if !b.GiaMostrata {
		return tutte
	}
	out := make([]Blocco, 0, len(tutte))
	for _, s := range tutte {
		if s.X == b.X && s.Y == b.Y && s.W == b.W && s.H == b.H || len(strings.Fields(s.Testo)) > 2 {
			out = append(out, s)
		}
	}
	return out
}

// traduciTutte: traduce le scritte (8 alla volta). veloce=true: solo frasi pronte, librerie e
// memoria (il primo giro, che si mostra subito); le altre restano con l'errore errSoloVeloce.
func traduciTutte(ctx context.Context, tr *Traduttore, da []Blocco, veloce bool) []Risultato {
	return traduciTutteFisse(ctx, tr, da, veloce, nil)
}

// traduciTutteFisse: come traduciTutte, ma le scritte che hanno già una traduzione fissa
// (fisse.go: già mostrate in questa sessione) escono subito con quella, senza traduttore.
func traduciTutteFisse(ctx context.Context, tr *Traduttore, da []Blocco, veloce bool, f *traduzioniFisse) []Risultato {
	risultati := make([]Risultato, len(da))
	coppia := coppiaDi(tr)
	fatte := make([]bool, len(da))
	for i := range da {
		if v, ok := f.cerca(coppia, da[i].Testo); ok {
			// con le maiuscole della scritta di adesso: la chiave fissa è minuscola
			risultati[i] = Risultato{Originale: da[i].Testo, Tradotto: maiuscoleDellaScritta(da[i].Testo, v), Motore: "memoria"}
			fatte[i] = true
		}
	}
	var wg sync.WaitGroup
	posti := make(chan struct{}, 8)
	var scritte []string
	for _, b := range da {
		scritte = append(scritte, b.Testo)
	}
	ctx = ConSchermata(ctx, scritte)
	if veloce {
		ctx = soloVeloce(ctx)
	}
	w, h := grandezzaSchermo(ctx)
	// prima sottotitoli e dialoghi, poi le scritte più grandi (tipo_scritta.go)
	for _, i := range ordineTraduzione(da, w, h) {
		if fatte[i] {
			continue
		}
		wg.Add(1)
		posti <- struct{}{}
		go func(i int) {
			defer func() { <-posti; wg.Done() }()
			defer guard("pagina-scritta")
			risultati[i] = tr.TraduciScritta(ctx, da[i].Testo)
		}(i)
	}
	wg.Wait()
	return risultati
}

// motivoUgualeIt: la scritta in italiano è identica (non c'è niente da coprire, non è un errore).
const motivoUgualeIt = "uguale in italiano (va bene così)"

// motivoScartaTraduzione: la traduzione non si mostra (vuota, uguale all'inglese, mezza inglese).
func motivoScartaTraduzione(b Blocco, r Risultato) string {
	t := strings.TrimSpace(r.Tradotto)
	switch {
	case t == "" && r.Errore == errSoloVeloce:
		return "in attesa del traduttore"
	case t == "":
		if r.Errore != "" {
			return "nessuna traduzione: " + r.Errore
		}
		return "nessuna traduzione"
	case strings.EqualFold(t, strings.TrimSpace(b.Testo)):
		if r.Motore == "catalogo" || r.Motore == "glossario" || paroleUgualiIt[strings.ToLower(t)] {
			return motivoUgualeIt // "Video", "Audio", "No", "TAA": in italiano si scrive così
		}
		return "uguale all'inglese"
	case !b.NonInglese && pezzoDiParolaInFondo(b.Testo) && pezzoCopiato(b.Testo, t):
		return motivoPezzoInFondo
	case !b.NonInglese && r.Motore != "catalogo" && rigaMezzaTradotta(b.Testo, t):
		// (le frasi pronte sono scritte a mano: "Esci al desktop" è giusta così)
		return "mezza in inglese: scartata"
	}
	return ""
}

// motivoPezzoInFondo: la lettura finisce con un pezzo di parola ("Start s", "Survival is the r"):
// la riga è tagliata (lettura a metà) e la traduzione ha copiato il pezzo ("Inizia s").
const motivoPezzoInFondo = "riga incompleta (pezzo di parola in fondo)"

// paroleCorteFinali: parole inglesi di 1-2 lettere che possono chiudere una frase vera.
var paroleCorteFinali = map[string]bool{"a": true, "i": true, "an": true, "to": true, "of": true, "on": true, "in": true,
	"is": true, "it": true, "up": true, "me": true, "my": true, "so": true, "go": true, "no": true, "do": true, "be": true,
	"we": true, "he": true, "us": true, "or": true, "at": true, "by": true, "ok": true, "am": true, "as": true, "if": true,
	"oh": true, "hi": true, "ya": true, "yo": true, "ah": true, "eh": true, "uh": true, "x": true, "vs": true, "id": true}

// pezzoDiParolaInFondo: l'ultima parola della lettura è un pezzo minuscolo di 1-2 lettere che non
// è una parola ("s", "n", "op"), dopo una parola vera: l'OCR ha letto solo l'inizio della parola.
// Non conta dopo un numero ("5 s", "10 m": unità di misura).
func pezzoDiParolaInFondo(testo string) bool {
	campi := strings.Fields(testo)
	if len(campi) < 2 {
		return false
	}
	ult, prima := campi[len(campi)-1], campi[len(campi)-2]
	r := []rune(ult)
	if len(r) > 2 {
		return false
	}
	for _, c := range r {
		if !unicode.IsLower(c) {
			return false
		}
	}
	if paroleCorteFinali[ult] || strings.ContainsFunc(prima, unicode.IsDigit) {
		return false
	}
	return true
}

// pezzoCopiato: il pezzo di parola in fondo all'inglese è rimasto, uguale, in fondo alla
// traduzione ("Start s" -> "Inizia s"): si vedrebbe. Se il traduttore l'ha lasciato fuori
// ("STATISTICS s" -> "STATISTICHE") la traduzione va bene.
func pezzoCopiato(en, it string) bool {
	ce, ci := strings.Fields(en), strings.Fields(it)
	if len(ce) == 0 || len(ci) == 0 {
		return false
	}
	pezzo := ce[len(ce)-1]
	ult := strings.TrimRightFunc(ci[len(ci)-1], unicode.IsPunct)
	return strings.EqualFold(ult, pezzo)
}

// rifinisciPagina: dopo la traduzione, le scritte prendono grandezza e colori armonizzati, il
// fondo ricostruito e la pagina pulita (tutte le scritte inglesi tradotte cancellate).
func rifinisciPagina(img *image.RGBA, pronti, tutte []Blocco) {
	armonizza(pronti)
	colonnePiccole(pronti)
	for i := range pronti { // titoli al centro dello schermo: la traduzione resta al centro
		cx := pronti[i].X + pronti[i].W/2
		if pronti[i].Righe <= 1 && abs(cx-img.Bounds().Dx()/2) <= max(10, img.Bounds().Dx()/100) && pronti[i].W < img.Bounds().Dx()*9/10 {
			pronti[i].Centro = true
		}
	}
	// allineate a destra, centrate tra le frecce o nel pulsante, o a sinistra con la colonna
	// (anche se il centro cade a metà schermo): l'italiano cresce dal lato giusto
	allineaScritte(img.Bounds().Dx(), pronti, tutte)
	for i := range pronti { // dopo armonizza: le scritte centrate hanno bisogno di sfondo dai due lati
		pronti[i].FondoX, _ = margineFondo(pronti[i])
		pronti[i].Fondo = fondoRicostruito(img, pronti[i])
		pronti[i].Marg = margineToppa(pronti[i], tutte)
	}
	// sopra il testo o riquadro classico, secondo lo sfondo (riquadro_classico.go)
	scegliRiquadri(img, pronti)
	pulita := pulisciPagina(img, pronti)
	for i := range pronti {
		pronti[i].Pulita = pulita
		pronti[i].Tinta = tintaBlocco(img, pronti[i])
	}
}

// preparaScritta: la scritta tradotta pronta da disegnare (colori, ombre, spazio libero).
func preparaScritta(img, primaImg *image.RGBA, b Blocco, r Risultato) Blocco {
	if b.Inchiostro == (b.Sfondo) { // colori non ancora letti
		coloriBlocco(img, &b)
	}
	b.Ombra = sfondoInMovimento(primaImg, img, b)
	b.Img = img
	contornoLettere(img, &b)
	ombraLettere(img, &b)
	ombraMorbida(img, &b)
	if x := iconaAccanto(img, b); x > 0 && (b.IconaDx <= b.X || x < b.IconaDx) {
		b.IconaDx = x // icona del tasto non letta dall'OCR: la traduzione si ferma prima
	}
	if b.IconaDx > b.X {
		b.LargMax = min(b.LargMax, max(b.W, b.IconaDx-b.X-max(4, b.H/4)))
	}
	b.LargMax, b.Bordo = liberoFinoAlBordoB(img, b)
	misuraSpazio(img, &b) // spazio libero vero, fino alla prima cosa disegnata (spazio_menu.go)
	b.Tradotto = rifinisci(b.Testo, r.Tradotto)
	return b
}

type chiaveLotto struct{}

// conLotto: le traduzioni fatte con questo contesto vanno al traduttore "a gruppi" (più fili
// insieme), usato per le schermate con tante scritte tradotte tutte insieme.
func conLotto(ctx context.Context) context.Context {
	return context.WithValue(ctx, chiaveLotto{}, true)
}

// vociDiUnaFila: una riga scartata come "mezza in inglese" che è in realtà una fila di voci con
// le iniziali maiuscole ("Apply Reset to Default Back": tre pulsanti, tradotti insieme mescolano
// le voci). La divido dove una parola con la maiuscola segue una parola che chiude una voce e lo
// spazio tra le due è più largo dello spazio normale della riga (1,5 volte la mediana dei buchi):
// "Apply" | "Reset to Default" | "Back". Solo righe senza punteggiatura da frase, con tutte le
// parole con la maiuscola (o parole di legame come "to", "of"). nil = non è una fila di voci.
func vociDiUnaFila(b Blocco) []Blocco {
	p := append([]ParolaOCR(nil), b.parole()...)
	if max(1, b.Righe) != 1 || len(p) < 3 || strings.ContainsAny(b.Testo, ".!?,;") {
		return nil
	}
	sort.SliceStable(p, func(i, j int) bool { return p[i].X < p[j].X })
	for _, w := range p {
		t := strings.Trim(strings.TrimSpace(w.T), "\"'()[]")
		if t == "" {
			return nil
		}
		if !inizioVoce(t) && !paroleSospese[strings.ToLower(t)] {
			return nil // frase normale, non una fila di voci
		}
	}
	buchi := make([]float64, len(p)-1)
	for i := 1; i < len(p); i++ {
		buchi[i-1] = p[i].X - (p[i-1].X + p[i-1].W)
	}
	ord := append([]float64(nil), buchi...)
	sort.Float64s(ord)
	normale := ord[(len(ord)-1)/2]
	var gruppi [][]ParolaOCR
	cur := []ParolaOCR{p[0]}
	for i := 1; i < len(p); i++ {
		if buchi[i-1] > 0 && buchi[i-1] >= 1.5*normale && inizioVoce(p[i].T) && fineVoce(p[i-1].T) && !chiedeSeguito(testoParole(cur)) {
			gruppi = append(gruppi, cur)
			cur = nil
		}
		cur = append(cur, p[i])
	}
	gruppi = append(gruppi, cur)
	if len(gruppi) < 2 {
		return nil
	}
	out := make([]Blocco, 0, len(gruppi))
	for _, g := range gruppi {
		n := bloccoDaPosizioni(g, b)
		if b.NonInglese {
			n.Testo, n.Affid = rigaNonInglese(n.Grezzo)
		} else {
			n.Testo, n.Affid = correggiRigaOCR(n.Grezzo)
		}
		n.NonInglese = b.NonInglese
		out = append(out, n)
	}
	return out
}

// riprovaFile: le righe scartate come "mezza in inglese" che sono file di voci (vociDiUnaFila)
// tornano divise: ogni voce si controlla, si traduce e si copre per conto suo. Le altre righe
// restano come sono. Lo usano la traduzione vera (F7) e il banco di prova.
func riprovaFile(ctx context.Context, tr *Traduttore, img *image.RGBA, da []Blocco, ris []Risultato, tutte []Blocco) ([]Blocco, []Risultato) {
	var nuoveDa []Blocco
	var nuoveRis []Risultato
	cambiato := false
	for i, b := range da {
		if !strings.HasPrefix(motivoScartaTraduzione(b, ris[i]), "mezza") {
			nuoveDa, nuoveRis = append(nuoveDa, b), append(nuoveRis, ris[i])
			continue
		}
		voci := vociDiUnaFila(b)
		if len(voci) == 0 {
			nuoveDa, nuoveRis = append(nuoveDa, b), append(nuoveRis, ris[i])
			continue
		}
		vicine := append(append([]Blocco(nil), tutte...), voci...)
		var tenute []Blocco
		for _, v := range voci {
			if motivoNonTradurre(v) != "" || controllaCompleta(img, &v, vicine) != "" {
				continue
			}
			tenute = append(tenute, v)
		}
		if len(tenute) == 0 {
			nuoveDa, nuoveRis = append(nuoveDa, b), append(nuoveRis, ris[i])
			continue
		}
		cambiato = true
		r := traduciTutte(ctx, tr, tenute, false)
		nuoveDa, nuoveRis = append(nuoveDa, tenute...), append(nuoveRis, r...)
	}
	if !cambiato {
		return da, ris
	}
	return nuoveDa, nuoveRis
}

// soloParoleVuote: la scritta è fatta solo di parole che da sole non dicono niente ("the", "to a",
// "and"): è un pezzo di una frase letta male. Tradotta da sola ("il") sarebbe un frammento sullo
// schermo, quindi resta com'è.
//
// "On" e "ON" da soli no: sono il valore di un'impostazione (accanto a "Off"), non un pezzo di
// frase ("on" minuscolo, da solo, resta un pezzo). Prova dei menu del 29/11: "V-Sync On" restava
// in inglese mentre "Off" diventava "Disattivato".
func soloParoleVuote(s string) bool {
	if t := strings.TrimSpace(s); t == "On" || t == "ON" {
		return false
	}
	parole := strings.Fields(strings.ToLower(s))
	if len(parole) == 0 || len(parole) > 3 {
		return false
	}
	for _, p := range parole {
		p = strings.Trim(p, ".,;:!?\"'()[]-…")
		if p == "" {
			continue
		}
		if !paroleSospese[p] && !paroleSeguito[p] {
			return false
		}
	}
	return true
}
