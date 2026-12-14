package installa

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Risultato della disinstallazione.
type Risultato struct {
	Stato      *Stato   // quello che resta (nil se è stato tolto tutto)
	TuttoTolto bool     // non resta niente: via anche disinstallatore e voce in "Programmi e funzionalità"
	NonTolti   []string // file che non si sono potuti cancellare (aperti?)
	// AlRiavvio: file ancora occupati anche dopo aver riprovato: li cancella Windows al prossimo riavvio.
	AlRiavvio []string
	// DatiTenuti: con "togli anche i miei dati", le cartelle tenute apposta (CartelleDaTenere:
	// originali dei giochi tradotti, copie del registro) perché non erano vuote. La pagina finale
	// lo dice.
	DatiTenuti []string
	// CopieSalvate: originali dei giochi tradotti che erano ancora in <base>\lavoro\copie-giochi
	// (Tasso non li aveva messi al sicuro) e che l'installatore ha spostato qui. La pagina lo dice.
	CopieSalvate []string
	// base: la cartella dell'installazione. Al riavvio si cancella solo quello che è dentro: i
	// file fuori (dati in %LOCALAPPDATA%...) restano tra i NonTolti, come dice la pagina finale.
	base string
}

// OpzioniDisinstalla: scelte della pagina "Disinstalla".
type OpzioniDisinstalla struct {
	// TogliDati: via anche i dati di Tasso in %LOCALAPPDATA% (Tasso e TassoTraduce: impostazioni,
	// memoria delle traduzioni, modelli scaricati, Portachiavi). Solo se l'utente lo conferma.
	TogliDati bool
	// TassoGiaPulito: Tasso ha già tolto le sue cose (PulisciTasso chiamata prima, per esempio
	// prima di chiudere gli altri programmi): non lo richiamo.
	TassoGiaPulito bool
	// TogliRiscaricabili: anche senza TogliDati, togliendo Tasso vanno via i file che si possono
	// riscaricare (CacheRiscaricabili: modelli del traduttore con llama-server.exe e le sue DLL, file
	// di lavoro). Impostazioni, memoria e librerie delle traduzioni e Portachiavi restano. Lo usa la
	// disinstallazione silenziosa (/S, Microsoft Store 10.2.7: disinstallazione pulita).
	TogliRiscaricabili bool
	// CartellaLavoroTasso: C:\Program Files\Tasso. Con Tasso installato altrove (per esempio fuori da
	// Programmi) Tasso lavora lì (cartellaTasso in Tasso: lavoro\, chiave-traduzioni): togliendo Tasso
	// va via anche quella, ma solo se dentro ci sono soltanto queste cose di Tasso
	// (CartellaLavoroSoloTasso). "" = non guardare.
	CartellaLavoroTasso string
	// CartelleCollegamenti (correzioni-7d): menu Start e Desktop dove cercare, togliendo Tasso,
	// anche i collegamenti "Tasso", "Tasso Gaming" e "Tasso Ufficio" che non sono in
	// tasso-setup.json. Vanno via solo se Installatore.DestinazioneCollegamento dice che portano
	// proprio al Tasso.exe di questa installazione.
	CartelleCollegamenti []string
}

// TogliTasso: togliendo questi componenti va via anche Tasso.exe (Gaming e Ufficio tutti e due,
// o l'unico dei due che c'è). false se st è nil.
func TogliTasso(st *Stato, togli []Componente) bool {
	if st == nil {
		return false
	}
	togli, err := normalizza(togli)
	if err != nil || len(togli) == 0 {
		return false
	}
	prima, dopo := false, false
	for _, p := range ProgrammiPer(st.Componenti) {
		prima = prima || p == ProgTasso
	}
	for _, p := range ProgrammiPer(Meno(st.Componenti, togli)) {
		dopo = dopo || p == ProgTasso
	}
	return prima && !dopo
}

// CartellaSoloTasso: la cartella base è solo di Tasso (si chiama Tasso, o dentro ci sono soltanto
// cose di Tasso Setup: i file e le cartelle dei programmi dell'elenco, le cartelle di lavoro di
// Tasso, i file dell'installatore). Solo allora lavoro, strumenti e driver si toccano: le
// installazioni di prima in una cartella condivisa (D:\Programmi, C:\Program Files) possono avere
// una cartella "driver" o "strumenti" di un altro programma.
func CartellaSoloTasso(base string, st *Stato) bool {
	if st == nil {
		return false
	}
	if strings.EqualFold(filepath.Base(filepath.Clean(base)), CartellaTassoStd) {
		return true
	}
	noti := map[string]bool{strings.ToLower(FileStato): true, strings.ToLower(FileStato + ".tmp"): true,
		cartellaNuovi: true, cartellaVecchi: true, fileInCorso: true, cartellaScarto: true}
	for _, d := range SottocartelleTasso {
		noti[d] = true
	}
	for _, f := range ResiduiAggiornamentoTasso {
		noti[strings.ToLower(f)] = true
	}
	for _, f := range FileDiTassoNellaCartella {
		noti[strings.ToLower(f)] = true
	}
	for id, sp := range st.Programmi {
		dir := CartellaDi(base, id)
		if !strings.EqualFold(filepath.Clean(dir), filepath.Clean(base)) {
			if rel, err := filepath.Rel(base, dir); err == nil {
				noti[strings.ToLower(strings.SplitN(filepath.ToSlash(rel), "/", 2)[0])] = true
			}
			continue
		}
		for _, f := range sp.File {
			noti[strings.ToLower(strings.SplitN(strings.ReplaceAll(f.Nome, `\`, "/"), "/", 2)[0])] = true
		}
	}
	voci, err := os.ReadDir(base)
	if err != nil {
		return false
	}
	for _, v := range voci {
		n := strings.ToLower(v.Name())
		if noti[n] || strings.Contains(n, ".vecchio-") {
			continue
		}
		return false // qualcosa che non è di Tasso: cartella condivisa
	}
	return true
}

// ChiaviSoloTasso: chiavi del registro scritte da Tasso stesso (non dall'installatore) che con
// Tasso vanno via. Le altre in Software\Tasso restano (le usano Zip, PDF e l'installatore).
var ChiaviSoloTasso = []struct {
	Radice Radice
	Chiave string
}{
	{HKCU, ChiaveTasso + `\AudioUSB`},
	{HKCU, ChiaveTasso + `\PrimaDelleModalita`},
	{HKLM, ChiaveTasso + `\PuntoRipristino`},
	{HKCU, ChiaveTasso + `\PrimaDelProfilo`}, // come uninstall.go di Tasso
	// il conto dei PIN sbagliati del Portachiavi (vault.go di Tasso, una voce per utente): va via
	// prima di togliRegistro, così anche HKLM\Software\Tasso, se resta vuota, va via
	{HKLM, ChiaveTasso + `\Portachiavi`},
}

// CartelleDatiTasso: le cartelle dei dati di Tasso in %LOCALAPPDATA%.
var CartelleDatiTasso = []string{"Tasso", "TassoTraduce"}

// CacheRiscaricabili: dentro i dati di Tasso in %LOCALAPPDATA%, le cartelle con file che Tasso
// riscarica o rifà da solo: TassoTraduce\modelli (modelli di traduzione e dell'IA, con
// ia\llama\llama-server.exe e le sue DLL: anche 5-10 GB) e TassoTraduce\lavoro (catture del testo).
// Nessuna impostazione, niente memoria o librerie delle traduzioni, niente Portachiavi.
var CacheRiscaricabili = map[string][]string{
	"TassoTraduce": {"modelli", "lavoro"},
}

// CartelleDaTenere: dentro i dati di Tasso, le cartelle che non si cancellano mai, nemmeno con
// "togli anche i miei dati": gli originali dei file dei giochi tradotti (copie-giochi) e le copie
// del registro. Tasso, quando toglie le sue cose (--togli-silenzioso), le sposta in
// Documenti\Tasso - copie di sicurezza e qui restano vuote; se non l'ha fatto (Tasso vecchio senza
// --togli-silenzioso, bloccato o in errore) sono ancora qui, e cancellarle vorrebbe dire perdere
// per sempre i file originali dei giochi.
var CartelleDaTenere = map[string][]string{
	"Tasso":        {"backup", "backup-registro"},
	"TassoTraduce": {"copie-giochi"},
}

// ResiduiAggiornamentoTasso: copie a metà che Tasso lascia accanto a Tasso.exe quando si aggiorna da
// solo o copia sé stesso in Programmi (selfupdate.go, installProgramCopy). Non sono nell'elenco
// dell'installatore: senza toglierle la cartella di Tasso non resterebbe mai vuota (e resterebbe un
// Tasso.exe vecchio in Programmi).
// "Tasso.rotto.exe": dalla 3.3.1 il Tasso nuovo che non parte dopo un aggiornamento resta da parte con
// questo nome, e al suo posto torna quello di prima (fix331-go2).
var ResiduiAggiornamentoTasso = []string{"Tasso.exe.new", "Tasso.exe.old", "Tasso.new.exe", "Tasso.old.exe", "Tasso.rotto.exe"}

// FileDiTassoNellaCartella: file che Tasso stesso scrive accanto a Tasso.exe e che non sono
// nell'elenco dell'installatore. "chiave-traduzioni" è la chiave delle firme degli elenchi delle
// traduzioni nei giochi (Tasso 3.1.2 e 3.2, leggibile solo dagli amministratori). Non è un resto:
// un aggiornamento non la tocca (senza, Tasso non potrebbe più togliere le traduzioni messe prima).
// Va via solo togliendo Tasso, così la cartella resta vuota e si toglie.
var FileDiTassoNellaCartella = []string{"chiave-traduzioni"}

// Disinstalla toglie i componenti scelti, e solo i file scritti in tasso-setup.json.
//   - Gaming senza Ufficio (o il contrario): Tasso.exe resta, cambia solo la modalità.
//   - Gaming e Ufficio insieme (o l'unico dei due rimasto): via Tasso.exe e il suo collegamento,
//     e le cose di Tasso come in DisinstallaCon (togliCoseDiTasso). I dati di Tasso in
//     %LOCALAPPDATA% restano (solo DisinstallaCon con TogliDati li toglie).
//   - Zip, PDF: via i loro file, i collegamenti e la loro cartella se resta vuota.
//   - Se non resta niente: via anche disinstallatore, tasso-setup.json, le voci
//     del registro dell'installatore e la cartella se è vuota.
func (in *Installatore) Disinstalla(base string, togli []Componente) (*Risultato, error) {
	return in.DisinstallaCon(base, togli, OpzioniDisinstalla{})
}

// DisinstallaCon: come Disinstalla, con le scelte della pagina. Quando va via Tasso (Gaming e
// Ufficio), prima Tasso stesso toglie le sue cose (PulisciTasso: attività, Boost, Ufficio,
// traduzioni nei giochi); se rifiuta non si tocca niente. Poi vanno via anche le sue cartelle di
// lavoro (lavoro, strumenti, driver), le attività pianificate \Tasso\ e le sue chiavi del registro.
func (in *Installatore) DisinstallaCon(base string, togli []Componente, od OpzioniDisinstalla) (*Risultato, error) {
	base = filepath.Clean(base)
	st, err := LeggiStato(base)
	if err != nil {
		return nil, err
	}
	if st == nil {
		return nil, fmt.Errorf("in %s non c'è un'installazione di Tasso Setup", base)
	}
	togli, err = normalizza(togli)
	if err != nil {
		return nil, err
	}
	if len(togli) == 0 {
		return nil, errors.New("nessun componente da togliere")
	}
	restano := Meno(st.Componenti, togli)
	stIniziale := copiaStato(st) // per CartellaSoloTasso: com'era prima di togliere
	progPrima := ProgrammiPer(st.Componenti)
	progDopo := map[Programma]bool{}
	for _, p := range ProgrammiPer(restano) {
		progDopo[p] = true
	}
	tutto := len(restano) == 0
	ris := &Risultato{base: base}

	var via []Programma
	for _, p := range progPrima {
		if !progDopo[p] {
			via = append(via, p)
		}
	}
	if tutto {
		via = append(via, ProgSetup)
	}
	viaTasso := false
	for _, p := range via {
		viaTasso = viaTasso || p == ProgTasso
	}
	if viaTasso && in.PulisciTasso != nil && !od.TassoGiaPulito {
		// Tasso toglie le sue cose finché il suo exe c'è ancora. Se rifiuta (un gioco tradotto è
		// aperto, la modalità riunione è accesa...) non tolgo niente e lo dico.
		if err := in.PulisciTasso(base); err != nil {
			Diario("Tasso non ha tolto le sue cose: %v", err)
			return nil, &ErroreTassoRifiuta{Err: err}
		}
	}
	// Gli originali dei giochi ancora in lavoro\copie-giochi (Tasso in errore, bloccato, fuori tempo
	// o vecchio): li metto al sicuro PRIMA di togliere qualsiasi cosa. Se non si può, mi fermo.
	if viaTasso && CartellaSoloTasso(base, stIniziale) {
		if err := in.salvaCopieGiochiPrima(base, ris); err != nil {
			return nil, err
		}
	}
	// Tasso installato altrove: la sua cartella di lavoro in C:\Program Files\Tasso (con la stessa
	// rete di sicurezza per gli originali dei giochi rimasti lì)
	altraLavoro := ""
	if viaTasso {
		altraLavoro = cartellaLavoroDaTogliere(base, od.CartellaLavoroTasso)
	}
	if altraLavoro != "" {
		if err := in.salvaCopieGiochiPrima(altraLavoro, ris); err != nil {
			return nil, err
		}
	}
	// prima i collegamenti (così nessuno apre un programma mentre lo tolgo)
	var restColl []StatoCollegamento
	for _, c := range st.Collegamenti {
		tolto := false
		for _, p := range via {
			if c.Programma == p {
				tolto = true
			}
		}
		if !tolto {
			restColl = append(restColl, c)
			continue
		}
		if !strings.EqualFold(filepath.Ext(c.Percorso), ".lnk") {
			continue // un collegamento è sempre un .lnk: qualunque altra cosa non la tocco
		}
		if err := in.togli(c.Percorso); err != nil && !os.IsNotExist(err) {
			ris.NonTolti = append(ris.NonTolti, c.Percorso)
		}
	}
	st.Collegamenti = restColl
	if viaTasso {
		in.togliCollegamentiTasso(base, od.CartelleCollegamenti, ris)
	}

	// Tasso resta ma perde una modalità (es. tolto Gaming, resta Ufficio): un collegamento col nome
	// della modalità tolta ("Tasso Gaming") diventa "Tasso". Gli altri restano come sono.
	if progDopo[ProgTasso] && in.CreaCollegamento != nil {
		oNuove := Opzioni{Componenti: restano}
		nuovoNome := nomeCollegamento(ProgTasso, oNuove)
		resta := map[Componente]bool{}
		for _, c := range restano {
			resta[c] = true
		}
		for i, c := range st.Collegamenti {
			if c.Programma != ProgTasso || !strings.EqualFold(filepath.Ext(c.Percorso), ".lnk") {
				continue
			}
			nome := filepath.Base(c.Percorso)
			if !(strings.EqualFold(nome, "Tasso Gaming.lnk") && !resta[Gaming]) &&
				!(strings.EqualFold(nome, "Tasso Ufficio.lnk") && !resta[Ufficio]) {
				continue
			}
			nuovo := filepath.Join(filepath.Dir(c.Percorso), nuovoNome)
			dest, ok := percorsoFile(CartellaDi(base, ProgTasso), "Tasso.exe")
			if !ok {
				continue
			}
			if err := in.CreaCollegamento(Collegamento{Percorso: nuovo, Destinazione: dest,
				Cartella: CartellaDi(base, ProgTasso), Descrizione: "Tasso", Programma: ProgTasso}); err == nil {
				_ = in.togli(c.Percorso)
				st.Collegamenti[i].Percorso = nuovo
			}
		}
	}

	for _, id := range via {
		p, ok := st.Programmi[id]
		if !ok {
			continue
		}
		dir := CartellaDi(base, id)
		for _, f := range p.File {
			fp, ok := percorsoFile(dir, f.Nome)
			if !ok {
				continue
			}
			in.togliORiavvio(fp, ris)
			togliCartelleVuote(filepath.Dir(fp), dir)
		}
		if dir != base {
			_ = os.Remove(dir) // solo se vuota
		}
		// menu del tasto destro, "Apri con" e dati in %LOCALAPPDATA% messi dal programma
		ris.NonTolti = append(ris.NonTolti, in.togliTracceUtente(base, id, !od.TogliDati)...)
		if id == ProgTasso {
			in.togliCoseDiTasso(base, stIniziale, od, ris)
			if altraLavoro != "" {
				in.togliCartellaLavoroTasso(altraLavoro, ris)
			}
		}
		delete(st.Programmi, id)
	}
	st.Componenti = restano

	if tutto {
		_ = os.Remove(filepath.Join(base, FileStato))
		// "Il tuo nome" e la lingua sono scelte della persona: restano se non ha chiesto di togliere
		// anche i suoi dati (Sergio 3/12: le impostazioni non si perdono)
		if err := in.togliRegistro(!od.TogliDati); err != nil {
			return ris, err
		}
		_ = os.RemoveAll(filepath.Join(base, cartellaNuovi))
		_ = os.RemoveAll(filepath.Join(base, cartellaScarto))
		_ = os.RemoveAll(filepath.Join(base, cartellaVecchi))
		_ = os.Remove(filepath.Join(base, fileInCorso))
		_ = os.Remove(filepath.Join(base, FileStato+".tmp"))
		// file vecchi rinominati accanto da un aggiornamento (Tasso.exe.vecchio-1): se ancora
		// occupati, al riavvio
		if voci, err := os.ReadDir(base); err == nil {
			for _, v := range voci {
				if !v.IsDir() && strings.Contains(strings.ToLower(v.Name()), ".vecchio-") {
					in.togliORiavvio(filepath.Join(base, v.Name()), ris)
				}
			}
		}
		_ = os.Remove(base) // solo se vuota (in una cartella condivisa restano le cose degli altri)
		ris.TuttoTolto = true
		return ris, nil
	}
	b, err := st.dati()
	if err != nil {
		return ris, err
	}
	if err := scriviAtomico(filepath.Join(base, FileStato), b); err != nil {
		return ris, err
	}
	if err := in.scriviRegistro(st, ""); err != nil {
		return ris, err
	}
	ris.Stato = st
	return ris, nil
}

// ErroreTassoRifiuta: Tasso non ha potuto togliere le sue cose: non è stato tolto niente.
type ErroreTassoRifiuta struct{ Err error }

func (e *ErroreTassoRifiuta) Error() string { return e.Err.Error() }
func (e *ErroreTassoRifiuta) Unwrap() error { return e.Err }

// togliORiavvio toglie un file riprovando se è occupato; se resta occupato lo fa cancellare a
// Windows al prossimo riavvio (e lo segna in AlRiavvio, o in NonTolti se neanche questo riesce).
func (in *Installatore) togliORiavvio(fp string, ris *Risultato) {
	err := in.conRiprova("tolgo "+fp, func() error {
		if e := in.togli(fp); e != nil && !os.IsNotExist(e) {
			return e
		}
		return nil
	})
	if err == nil {
		return
	}
	if !ris.alRiavvioPermesso(fp) {
		ris.NonTolti = append(ris.NonTolti, fp)
		return
	}
	if in.CancellaAlRiavvio != nil && in.alRiavvioRinominato(fp) {
		Diario("%s occupato: si cancella al prossimo riavvio", fp)
		ris.AlRiavvio = append(ris.AlRiavvio, fp)
		return
	}
	ris.NonTolti = append(ris.NonTolti, fp)
}

// alRiavvioRinominato (giro 3): il file occupato fp prima si rinomina accanto con un nome da buttare
// (TassoPDF.exe.vecchio-1: Windows lo permette anche con un programma aperto), poi lo cancella
// Windows al prossimo riavvio. Così il nome vero resta libero: reinstallando prima di riavviare,
// al riavvio Windows non cancella i file nuovi (e l'installatore non deve togliere niente da
// PendingFileRenameOperations; annullaCancellazioniPendenti resta solo per i disinstallatori di
// prima). Se la rinomina non riesce, al riavvio si cancella col suo nome, come prima.
func (in *Installatore) alRiavvioRinominato(fp string) bool {
	bersaglio := fp
	if lato := accantoLibero(fp); in.rinomina(fp, lato) == nil {
		bersaglio = lato
	}
	if err := in.CancellaAlRiavvio(bersaglio); err != nil {
		Diario("non riesco a programmare la cancellazione di %s: %v", bersaglio, err)
		if bersaglio != fp {
			_ = in.rinomina(bersaglio, fp) // Windows non lo cancellerà: torna al suo nome
		}
		return false
	}
	return true
}

// togliCartellaORiavvio toglie una cartella intera; quello che resta occupato si cancella al riavvio.
func (in *Installatore) togliCartellaORiavvio(d string, ris *Risultato) {
	if _, err := os.Lstat(d); err != nil {
		return
	}
	_, _ = Riprova(func() error {
		_ = os.RemoveAll(d)
		if _, err := os.Lstat(d); err == nil {
			return &os.PathError{Op: "remove", Path: d, Err: errOccupata}
		}
		return nil
	}, func(error) bool { return true }, in.dormi, 8, PausaRiprova)
	if _, err := os.Lstat(d); err != nil {
		return
	}
	if in.CancellaAlRiavvio != nil && ris.alRiavvioPermesso(d) {
		in.cancellaAlRiavvioCon(d, true)
		Diario("%s non tolta del tutto: il resto si cancella al prossimo riavvio", d)
		ris.AlRiavvio = append(ris.AlRiavvio, d)
		return
	}
	ris.NonTolti = append(ris.NonTolti, d)
}

// alRiavvioPermesso: p si può far cancellare a Windows al riavvio: solo dentro la cartella
// dell'installazione (fuori, per esempio i dati in %LOCALAPPDATA%, resta tra i non tolti).
func (r *Risultato) alRiavvioPermesso(p string) bool {
	return r.base == "" || Dentro(p, r.base)
}

var errOccupata = errors.New("qualcosa dentro è ancora aperto")

// togliCoseDiTasso: dopo Tasso.exe, le cose che Tasso ha messo da solo: le sue cartelle di lavoro,
// le attività pianificate \Tasso\, le sue chiavi del registro e (se confermato) i suoi dati.
func (in *Installatore) togliCoseDiTasso(base string, st *Stato, od OpzioniDisinstalla, ris *Risultato) {
	if CartellaSoloTasso(base, st) {
		for _, d := range SottocartelleTasso {
			if d == "lavoro" && len(giochiDaSalvare(base)) > 0 {
				// non dovrebbe succedere (salvaCopieGiochiPrima): mai cancellare gli originali dei giochi
				Diario("%s: dentro ci sono ancora originali dei giochi, non la tolgo", filepath.Join(base, d))
				ris.NonTolti = append(ris.NonTolti, CartellaCopieGiochi(base))
				continue
			}
			in.togliCartellaORiavvio(filepath.Join(base, d), ris)
		}
		for _, f := range append(append([]string{}, ResiduiAggiornamentoTasso...), FileDiTassoNellaCartella...) {
			if fi, err := os.Lstat(filepath.Join(base, f)); err == nil && fi.Mode().IsRegular() {
				in.togliORiavvio(filepath.Join(base, f), ris)
			}
		}
	} else {
		Diario("%s non è solo di Tasso: lavoro, strumenti e driver restano (potrebbero essere di altri programmi)", base)
	}
	if in.TogliAttivita != nil {
		if err := in.TogliAttivita(); err != nil {
			Diario("attività pianificate di Tasso non tolte: %v", err)
			ris.NonTolti = append(ris.NonTolti, `Utilità di pianificazione \Tasso\`)
		}
	}
	if r := in.Registro; r != nil {
		for _, k := range ChiaviSoloTasso {
			_ = r.TogliAlbero(k.Radice, k.Chiave)
		}
	}
	if od.TogliDati && in.CartellaDatiUtente != nil {
		if radice := in.CartellaDatiUtente(); radice != "" && filepath.IsAbs(radice) {
			for _, n := range CartelleDatiTasso {
				in.togliDatiTenendo(filepath.Join(radice, n), CartelleDaTenere[n], ris)
			}
		}
	}
	if !od.TogliDati && od.TogliRiscaricabili && in.CartellaDatiUtente != nil {
		if radice := in.CartellaDatiUtente(); radice != "" && filepath.IsAbs(radice) {
			for _, n := range CartelleDatiTasso {
				for _, sotto := range CacheRiscaricabili[n] {
					p := filepath.Join(radice, n, sotto)
					// solo una cartella vera (niente collegamenti o giunzioni)
					if fi, err := os.Lstat(p); err == nil && fi.IsDir() && fi.Mode()&(os.ModeSymlink|os.ModeIrregular) == 0 {
						Diario("tolgo i file riscaricabili di Tasso: %s", p)
						in.togliDatoUtente(p, true, ris)
					}
				}
			}
		}
	}
}

// cartellaLavoroDaTogliere: la cartella di lavoro di Tasso fuori dall'installazione (std, cioè
// C:\Program Files\Tasso) da togliere insieme a Tasso; "" se non c'è, se è la cartella
// dell'installazione (o una che la contiene o che sta dentro) o se dentro c'è altro
// (CartellaLavoroSoloTasso).
func cartellaLavoroDaTogliere(base, std string) string {
	if std == "" || !filepath.IsAbs(std) {
		return ""
	}
	std = filepath.Clean(std)
	if Dentro(std, base) || Dentro(base, std) || !CartellaLavoroSoloTasso(std) {
		return ""
	}
	return std
}

// CartellaLavoroSoloTasso: d è una cartella vera (non un collegamento o una giunzione) e dentro ci
// sono soltanto le cose che Tasso scrive nella sua cartella di lavoro: le cartelle lavoro, strumenti
// e driver (vere, non collegamenti) e il file chiave-traduzioni. Nessun Tasso.exe, nessuna
// installazione, nessun file di altri: altrimenti non si tocca niente.
func CartellaLavoroSoloTasso(d string) bool {
	fi, err := os.Lstat(d)
	if err != nil || !fi.IsDir() || fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return false
	}
	voci, err := os.ReadDir(d)
	if err != nil {
		return false
	}
	for _, v := range voci {
		ok := false
		for _, n := range SottocartelleTasso {
			ok = ok || (strings.EqualFold(v.Name(), n) && v.IsDir() && v.Type()&(os.ModeSymlink|os.ModeIrregular) == 0)
		}
		for _, n := range FileDiTassoNellaCartella {
			ok = ok || (strings.EqualFold(v.Name(), n) && v.Type().IsRegular())
		}
		if !ok {
			return false
		}
	}
	return true
}

// togliCartellaLavoroTasso toglie le cose di Tasso nella sua cartella di lavoro d (ricontrolla
// CartellaLavoroSoloTasso) e d se poi resta vuota. Gli originali dei giochi ancora lì non si
// cancellano mai.
func (in *Installatore) togliCartellaLavoroTasso(d string, ris *Risultato) {
	if !CartellaLavoroSoloTasso(d) {
		Diario("%s: dentro c'è qualcosa che non è di Tasso, non la tocco", d)
		return
	}
	for _, n := range SottocartelleTasso {
		p := filepath.Join(d, n)
		if n == "lavoro" && len(giochiDaSalvare(d)) > 0 {
			Diario("%s: dentro ci sono ancora originali dei giochi, non la tolgo", p)
			ris.NonTolti = append(ris.NonTolti, CartellaCopieGiochi(d))
			continue
		}
		in.togliCartellaORiavvio(p, ris)
	}
	for _, n := range FileDiTassoNellaCartella {
		if fi, err := os.Lstat(filepath.Join(d, n)); err == nil && fi.Mode().IsRegular() {
			in.togliORiavvio(filepath.Join(d, n), ris)
		}
	}
	if os.Remove(d) == nil {
		Diario("tolta anche la cartella di lavoro di Tasso %s", d)
	}
}

// togliDatiTenendo toglie la cartella dei dati d, ma le sue sottocartelle tieni che hanno dentro
// qualcosa restano (vedi CartelleDaTenere). Se non ce n'è nessuna, via la cartella intera.
func (in *Installatore) togliDatiTenendo(d string, tieni []string, ris *Risultato) {
	var tenute []string
	for _, t := range tieni {
		if voci, err := os.ReadDir(filepath.Join(d, t)); err == nil && len(voci) > 0 {
			tenute = append(tenute, t)
		}
	}
	if len(tenute) == 0 {
		in.togliDatoUtente(d, true, ris)
		return
	}
	Diario("%s: tengo %v (originali dei giochi o copie del registro che Tasso non ha messo in Documenti)", d, tenute)
	for _, t := range tenute {
		ris.DatiTenuti = append(ris.DatiTenuti, filepath.Join(d, t))
	}
	voci, err := os.ReadDir(d)
	if err != nil {
		return
	}
	for _, v := range voci {
		tenuta := false
		for _, t := range tenute {
			tenuta = tenuta || strings.EqualFold(v.Name(), t)
		}
		if tenuta {
			continue
		}
		in.togliDatoUtente(filepath.Join(d, v.Name()), v.IsDir(), ris)
	}
}

// togliDatoUtente (RECENSIONE-3c, R3c-3): una cartella o un file dei dati di Tasso nella
// %LOCALAPPDATA% dell'utente. Con TogliCartellaUtente si toglie solo dentro il suo profilo, senza
// seguire giunzioni (mai da amministratore per nome), riprovando se è occupato; se resta, va tra i non
// tolti (fuori dall'installazione non si cancella al riavvio). Senza, come prima.
func (in *Installatore) togliDatoUtente(p string, cartella bool, ris *Risultato) {
	if in.TogliCartellaUtente == nil {
		if cartella {
			in.togliCartellaORiavvio(p, ris)
		} else {
			in.togliORiavvio(p, ris)
		}
		return
	}
	if _, err := os.Lstat(p); err != nil {
		return
	}
	if _, err := Riprova(func() error { return in.TogliCartellaUtente(p) }, func(error) bool { return true }, in.dormi, 8, PausaRiprova); err != nil {
		Diario("dati %s non tolti: %v", p, err)
		ris.NonTolti = append(ris.NonTolti, p)
	}
}

// togliCartelleVuote toglie le cartelle vuote da dir fino a fine (esclusa).
func togliCartelleVuote(dir, fine string) {
	for dir != fine && strings.HasPrefix(dir, fine) {
		if os.Remove(dir) != nil {
			return
		}
		dir = filepath.Dir(dir)
	}
}

// togliRegistro toglie quello che l'installatore ha scritto nel registro.
// tieniUtente: HKCU\Software\Tasso\Nome e Lingua (scelte della persona) restano. Si tolgono solo
// con "Togli anche i miei dati" (o tieniUtente = false).
func (in *Installatore) togliRegistro(tieniUtente bool) error {
	r := in.Registro
	if r == nil {
		return nil
	}
	if err := r.TogliChiave(HKLM, ChiaveDisinstalla); err != nil {
		return err
	}
	for _, n := range []string{"Cartella", "Componenti", "Modalita", "Versione"} {
		_ = r.TogliValore(HKLM, ChiaveTasso, n)
	}
	if r.Vuota(HKLM, ChiaveTasso) {
		_ = r.TogliChiave(HKLM, ChiaveTasso)
	}
	// HKCU\Software\Tasso\Lingua e Nome: li ha scritti l'installatore, vanno via con l'ultimo programma.
	// Le chiavi di Tasso stesso (ChiaviSoloTasso) le toglie togliCoseDiTasso; le altre restano.
	for _, rr := range []Registro{r, in.RegistroUtente} {
		if rr == nil || tieniUtente {
			continue
		}
		_ = rr.TogliValore(HKCU, ChiaveTasso, "Lingua")
		_ = rr.TogliValore(HKCU, ChiaveTasso, ValoreNome) // "Il tuo nome" (nome.go), condiviso da Tasso, Zip e PDF
		_ = rr.TogliValore(HKCU, ChiaveTasso, valoreNomeBiglietto)
		if rr.Vuota(HKCU, ChiaveTasso) {
			_ = rr.TogliChiave(HKCU, ChiaveTasso)
		}
	}
	return nil
}

// Installato legge dal registro dov'è installato Tasso (per l'aggiornamento).
func Installato(r Registro) (string, bool) {
	if r == nil {
		return "", false
	}
	if c, ok := r.LeggiTesto(HKLM, ChiaveTasso, "Cartella"); ok && c != "" {
		return c, true
	}
	if c, ok := r.LeggiTesto(HKLM, ChiaveDisinstalla, "InstallLocation"); ok && c != "" {
		return c, true
	}
	return "", false
}

func copiaStato(st *Stato) *Stato {
	c := *st
	c.Programmi = map[Programma]StatoProg{}
	for k, v := range st.Programmi {
		c.Programmi[k] = v
	}
	return &c
}

// togliCollegamentiTasso (correzioni-7d): togliendo Tasso, via anche "Tasso", "Tasso Gaming" e
// "Tasso Ufficio" nel menu Start e sul Desktop che non sono scritti in tasso-setup.json, ma solo se
// portano proprio al Tasso.exe di base (letto con DestinazioneCollegamento: senza, non tocco niente).
func (in *Installatore) togliCollegamentiTasso(base string, cartelle []string, ris *Risultato) {
	if in.DestinazioneCollegamento == nil {
		return
	}
	exe, ok := percorsoFile(CartellaDi(base, ProgTasso), "Tasso.exe")
	if !ok {
		return
	}
	for _, dir := range cartelle {
		if dir == "" {
			continue
		}
		for _, n := range NomiCollegamentoTasso {
			p := filepath.Join(dir, n)
			if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() {
				continue
			}
			dest, err := in.DestinazioneCollegamento(p)
			if err != nil || normPercorso(dest) == "" || normPercorso(dest) != normPercorso(exe) {
				continue // porta altrove (o non si legge): non è nostro, resta
			}
			if err := in.togli(p); err != nil && !os.IsNotExist(err) {
				ris.NonTolti = append(ris.NonTolti, p)
			} else {
				Diario("%s portava a %s: via con Tasso", p, dest)
			}
		}
	}
}
