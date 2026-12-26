package main

// "Togli Tasso dal PC" (3.1): toglie tutto quello che Tasso ha messo e lascia stare i file della
// persona. Ordine: prima le cose che si possono ancora annullare (impostazioni, giochi); se un gioco
// tradotto è aperto mi fermo PRIMA di cancellare qualcosa. Alla fine le cartelle di Tasso e il
// suo file si cancellano dopo che Tasso si è chiuso (mentre è aperto i file sono in uso): lo fa una
// copia di Tasso stesso, senza script (vedi argTogliDopo). Il file di Tasso in Programmi, che quella
// copia usa mentre lavora, lo cancella Windows al prossimo riavvio, e la finestra lo dice.
//
// Con l'Ecosistema Tasso (installatore Tasso Setup, ecosistema.go) nella cartella di Tasso ci sono
// anche Tasso Zip e Tasso PDF, che qui non si toccano MAI:
//   - c'è il disinstallatore dell'installatore: Tasso toglie le sue cose (impostazioni, traduzioni,
//     attività, cartelle di lavoro) e poi, chiudendosi, apre il disinstallatore con Tasso Gaming e
//     Tasso Ufficio già spuntati: è lui che toglie Tasso.exe, i collegamenti e la voce in
//     "Programmi e funzionalità" (e Zip e PDF solo se li spunti);
//   - niente disinstallatore ma ci sono le cartelle Tasso Zip / Tasso PDF: tolgo solo i file e le
//     cartelle di Tasso, e la cartella di Tasso resta se non è vuota.

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"tasso/ecoagg"
	"tasso/traduce"
)

// pianoTogli: cosa si cancella dopo la chiusura. Percorsi esatti ricavati dalle cartelle di Windows
// e dalla cartella di Tasso (ecosistema.go), mai da un valore scritto su disco.
type pianoTogli struct {
	intere  []string // cartelle che si cancellano per intero
	file    []string // file che si cancellano
	seVuote []string // cartelle che si tolgono solo se restano vuote
	disinst string   // disinstallatore dell'ecosistema da aprire alla chiusura ("" se non c'è)
	eco     bool     // c'è l'ecosistema (disinstallatore o Tasso Zip / Tasso PDF / Tasso Studio): restano
	zipPdf  bool     // Tasso Zip o Tasso PDF restano sul PC ("Il tuo nome" serve ancora a loro)
	zipEPdf bool     // ci sono tutti e due: solo allora i testi dicono "Tasso Zip e Tasso PDF restano"
	zip     bool
	pdf     bool
	studio  bool // 3.3: Tasso Studio (o Tasso Cattura, il nome di prima) resta sul PC (non usa "Il tuo nome", ha le sue impostazioni)
}

// dentroAltroProgramma: p è (o sta dentro) la cartella di Tasso Zip, Tasso PDF o Tasso Studio
// (anche "Tasso Cattura", il nome di prima) nella cartella base.
func dentroAltroProgramma(p, base string) bool {
	cartelle, _ := ecoagg.AltriProgrammi()
	for _, c := range cartelle {
		if dentroDi(p, filepath.Join(base, c)) {
			return true
		}
	}
	return false
}

// contieneAltroProgramma: nella cartella d c'è Tasso Zip, Tasso PDF o Tasso Studio (o Tasso Cattura).
func contieneAltroProgramma(d string) bool {
	cartelle, _ := ecoagg.AltriProgrammi()
	for _, c := range cartelle {
		if cartellaVera(filepath.Join(d, c)) {
			return true
		}
	}
	return false
}

// nomeCartellaTasso: le cartelle che si cancellano per intero hanno un nome che comincia con
// "Tasso" o sono le sottocartelle di lavoro di Tasso (lavoro, driver, strumenti).
func nomeCartellaTasso(d string) bool {
	b := strings.ToLower(filepath.Base(d))
	return strings.HasPrefix(b, "tasso") || b == "lavoro" || b == "driver" || b == "strumenti"
}

func cartellaVera(p string) bool {
	fi, err := os.Lstat(p)
	return err == nil && fi.Mode().IsDir()
}

func pianoTogliTasso() pianoTogli {
	var p pianoTogli
	// cartella di Windows vera, non la variabile d'ambiente (che un programma qualsiasi può cambiare)
	if local, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0); err == nil && local != "" {
		p.intere = append(p.intere, filepath.Join(local, "Tasso"), filepath.Join(local, "TassoTraduce"))
	}
	pf := programFilesDir()
	base := cartellaTasso()
	std := filepath.Join(pf, "Tasso")
	disinst, dirInst := disinstallatoreEcosistema()
	p.disinst = disinst
	zip, pdf := cartellaVera(filepath.Join(base, "Tasso Zip")), cartellaVera(filepath.Join(base, "Tasso PDF"))
	p.zipPdf, p.zipEPdf, p.zip, p.pdf = zip || pdf, zip && pdf, zip, pdf
	p.studio = cartellaVera(filepath.Join(base, "Tasso Studio")) || cartellaVera(filepath.Join(base, ecoagg.CartellaVecchiaStudio))
	p.eco = disinst != "" || p.zipPdf || p.studio
	exe, _ := os.Executable()
	if exe != "" {
		exe, _ = filepath.Abs(exe)
	}
	if !p.eco && strings.EqualFold(base, std) {
		p.intere = append(p.intere, base) // come prima: C:\Program Files\Tasso è solo di Tasso
	} else {
		// Solo le cose di Tasso: Tasso Zip, Tasso PDF, Tasso Studio, il disinstallatore e tasso-setup.json restano.
		for _, d := range []string{"lavoro", "driver", "strumenti"} {
			p.intere = append(p.intere, filepath.Join(base, d))
		}
		// copie a metà di un aggiornamento (installProgramCopy, selfupdate): non sono nell'elenco
		// dell'installatore, e senza toglierle la cartella non resterebbe mai vuota
		// chiave-traduzioni: la chiave delle firme degli elenchi dei giochi (traduce/firma_manifesto.go)
		for _, f := range []string{"Tasso.exe.new", "Tasso.exe.old", "Tasso.new.exe", "Tasso.old.exe", "Tasso.rotto.exe", "chiave-traduzioni"} {
			p.file = append(p.file, filepath.Join(base, f))
		}
		// Tasso.exe, VERSIONE e LICENSE: se li ha messi l'installatore li toglie il suo disinstallatore
		if disinst == "" || !strings.EqualFold(base, dirInst) {
			for _, f := range []string{"Tasso.exe", "VERSIONE", "LICENSE"} {
				p.file = append(p.file, filepath.Join(base, f))
			}
		}
		p.seVuote = append(p.seVuote, base)
	}
	// il file di Tasso che sta girando, se non lo toglie già qualcos'altro: il disinstallatore
	// (è il suo Tasso.exe) o la cancellazione della cartella intera. Mai dentro Tasso Zip / Tasso PDF.
	if exe != "" && reExeTasso.MatchString(filepath.Base(exe)) {
		dir := filepath.Dir(exe)
		suo := disinst != "" && strings.EqualFold(dir, dirInst)
		zipPdf := false
		for _, b := range []string{base, dirInst} {
			if b != "" && dentroAltroProgramma(exe, b) {
				zipPdf = true
			}
		}
		giaVia := !p.eco && strings.EqualFold(base, std) && dentroDi(exe, base)
		gia := false
		for _, f := range p.file {
			gia = gia || strings.EqualFold(f, exe)
		}
		if !suo && !zipPdf && !giaVia && !gia {
			p.file = append(p.file, exe)
		}
	}
	return p
}

// cartelleTasso: le cartelle che si cancellano per intero (per la finestra di conferma).
func cartelleTasso() []string { return pianoTogliTasso().intere }

func dimensioneCartella(d string) int64 {
	var n int64
	_ = filepath.Walk(d, func(_ string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			n += fi.Size()
		}
		return nil
	})
	return n
}

// togliTassoInfo: per la finestra di conferma (quanto spazio libera, quante password nel portachiavi).
func togliTassoInfo() map[string]interface{} {
	var tot int64
	piano := pianoTogliTasso()
	for _, d := range piano.intere {
		tot += dimensioneCartella(d)
	}
	// il portachiavi è cifrato col PIN: so solo se c'è, non quante password contiene
	// zipPdf: Tasso Zip o Tasso PDF restano sul PC (la finestra lo dice prima, F14-11)
	return map[string]interface{}{"bytes": tot, "vault": vaultExists(), "zipPdf": piano.zipPdf, "zip": piano.zip, "pdf": piano.pdf, "studio": piano.studio}
}

// anche "Tasso (1).exe", il nome che dà il browser quando lo riscarichi
var reExeTasso = regexp.MustCompile(`(?i)^tasso[\w .()-]*\.exe$`)

// togliTasso fa tutto il lavoro; passo(i, testo) aggiorna la finestra. Restituisce "" se è andato
// tutto bene (e Tasso si chiude da solo), altrimenti il motivo per cui si è fermato.
func togliTasso(rimetti bool, passo func(int, string)) string {
	piano, msg, fatto := togliTassoPassi(rimetti, false, passo)
	if msg != "" {
		return msg
	}
	// nome_utente.go: "Il tuo nome" è di tutta la famiglia. Va via solo se Tasso è l'ultimo
	// programma (né Tasso Zip né Tasso PDF restano); se no lo toglie il disinstallatore insieme
	// all'ultimo programma, come fa anche togliendo Tasso da App e funzionalità.
	if !piano.zipPdf {
		togliNome()
	}
	defer func() {
		if !*fatto {
			releaseRun()
		}
	}()
	// 5. cartelle e file di Tasso: dopo la chiusura
	esito, exe, err := cancellaDopoLaChiusura(piano)
	if err != nil {
		// il prefisso tradotto qui: con un percorso dentro, la finestra non traduce i pezzi
		return trGo("Ho tolto tutto tranne le cartelle di Tasso: ") + trGo(err.Error())
	}
	switch {
	case piano.disinst != "" && piano.zipEPdf:
		disinstDallaCopia.Store(true) // lo apre la copia che cancella, finito il suo lavoro (togliDopoLaChiusura)
		passo(3, "Le cartelle di Tasso si cancellano appena Tasso si chiude. Poi si apre il disinstallatore di Tasso: lì togli il programma (Tasso Zip e Tasso PDF restano se non li spunti)")
	case piano.disinst != "":
		disinstDallaCopia.Store(true)
		passo(3, "Le cartelle di Tasso si cancellano appena Tasso si chiude. Poi si apre il disinstallatore di Tasso: lì togli il programma")
	case esito != fileNiente && piano.zipEPdf: // Zip e PDF si nominano solo se ci sono davvero tutti e due
		passo(3, testoTogli("Le cartelle di Tasso si cancellano appena Tasso si chiude (Tasso Zip e Tasso PDF restano)",
			"Tasso's folders are deleted as soon as Tasso closes (Tasso Zip and Tasso PDF stay)"))
	case esito != fileNiente:
		passo(3, testoTogli("Le cartelle di Tasso si cancellano appena Tasso si chiude",
			"Tasso's folders are deleted as soon as Tasso closes"))
	case piano.zipEPdf:
		passo(3, "Le cartelle e il file di Tasso si cancellano appena Tasso si chiude (Tasso Zip e Tasso PDF restano)")
	default:
		passo(3, "Le cartelle e il file di Tasso si cancellano appena Tasso si chiude")
	}
	// il file da cui gira Tasso non si può cancellare mentre gira: lo dico com'è (mai "fatto" se non è vero)
	switch esito {
	case fileAlRiavvio:
		passo(3, testoTogli("Il file di Tasso è in uso fino all'ultimo: alla chiusura esce dalla cartella di Tasso e Windows lo cancella del tutto al prossimo riavvio del PC",
			"Tasso's file is in use until the very end: when Tasso closes it leaves Tasso's folder and Windows deletes it completely the next time the PC restarts"))
	case fileAMano:
		passo(3, avvisoTogli+testoTogliCon("Tasso non può cancellare il file da cui è partito: dopo la chiusura cancellalo tu (per esempio trascinandolo nel Cestino): ",
			"Tasso can't delete the file it was started from: after it closes, delete it yourself (for example by dragging it to the Recycle Bin): ", exe))
	}
	trayStop() // tray.go: via l'icona vicino all'orologio (e da qui la X chiude davvero)
	togliFinito.Store(true)
	*fatto = true
	return ""
}

// testoTogli: un testo nuovo della 3.3 per la finestra di "Togli Tasso dal PC". Finché i dizionari
// (i18n/*.json) non hanno la sua traduzione, in un'altra lingua si vede l'inglese, mai l'italiano.
func testoTogli(it, en string) string {
	if !traduciTasso() {
		return it
	}
	if d := curDiz(); d != nil && d.Go[it] != "" {
		return it // la finestra lo traduce con il dizionario
	}
	return en
}

// testoTogliCon: come testoTogli, con un percorso in fondo (già tradotto qui: con un percorso
// dentro, la finestra non traduce i pezzi).
func testoTogliCon(it, en, percorso string) string {
	if !traduciTasso() {
		return it + percorso
	}
	if d := curDiz(); d != nil && d.Go[it] != "" {
		return d.Go[it] + percorso
	}
	return en + percorso
}

// avvisoTogli: davanti al testo di un passo che è un avviso (non una cosa riuscita): la finestra lo
// mostra con ⚠️ e non si chiude da sola; il disinstallatore lo scrive come TOGLI-AVVISO.
const avvisoTogli = "\x00avviso\x00"

// msgModoGiocoRimasto (3.3.3, RIC1): Togli Tasso a partita in corso, e la modalità di prima non è tornata.
// Testo nuovo: TESTI-NUOVI-G1.
const msgModoGiocoRimasto = "Modalità messa per la partita: non sono riuscito a rimettere quella di prima. Controlla il piano di alimentazione e le notifiche nelle Impostazioni di Windows."

// togliTassoPassi: i passi 1-4 di "Togli Tasso dal PC" (impostazioni, traduzioni nei giochi,
// attività, copie di sicurezza e registro), senza cancellare cartelle né chiudere Tasso. msg = il
// motivo se si è fermato ("" = tutto fatto). Se va tutto bene il posto di claimRun resta preso:
// chi chiama lo lascia (*fatto false) o lo tiene fino alla chiusura (*fatto true).
// silenzioso: Tasso.exe --togli-silenzioso (disinstallatore). Lì quello che non torna com'era non
// ferma la disinstallazione (da App e funzionalità si fermerebbe per sempre): diventa un avviso.
func togliTassoPassi(rimetti, silenzioso bool, passo func(int, string)) (piano pianoTogli, msg string, fatto *bool) {
	fatto = new(bool)
	msg = togliTassoPassiDentro(rimetti, silenzioso, passo, &piano)
	if msg == "" {
		chiudiHwinfoDiTasso() // giro 4 bis: HWiNFO sistemato da Tasso (strumenti\HWiNFO) chiuso, così la cartella si cancella
	}
	return piano, msg, fatto
}

// togliControlliPrima: tutto quello che può fermare "Togli Tasso", controllato prima di cambiare
// qualcosa (F14-9): un altro lavoro di Tasso, una traduzione che si sta installando, un gioco
// tradotto aperto, Tasso Traduce che non è partito.
func togliControlliPrima() string {
	if isRunning() || updating.Load() {
		return "Tasso sta facendo un altro lavoro (pulizia o aggiornamento): aspetta che finisca e riprova. Tasso non è stato tolto."
	}
	if traduce.CartellaDati() == "" {
		// Tasso Traduce non è partito (Tasso.exe --togli-silenzioso senza traduce.Prepara): senza la
		// sua cartella non trovo le copie dei giochi, quindi non dico "nessuna traduzione"
		return "Non trovo la cartella di Tasso Traduce: apri Tasso e usa \"Togli Tasso dal PC\". Tasso non è stato tolto."
	}
	switch motivo, aperti := traduce.ControllaPrimaDiTogliere(); {
	case motivo == "ADMIN":
		return "Per togliere le traduzioni dai giochi Tasso deve essere aperto come amministratore: riaprilo, accetta la richiesta di Windows e riprova. Tasso non è stato tolto."
	case motivo == "INSTALLA":
		return "Tasso sta installando una traduzione in un gioco: aspetta che finisca e riprova. Tasso non è stato tolto."
	case len(aperti) > 0:
		return "Chiudi " + strings.Join(aperti, ", ") + " e riprova: con il gioco aperto non posso togliere la traduzione. Tasso non è stato tolto."
	}
	// le cartelle da cancellare alla fine: se una non va bene lo dico adesso, prima di cambiare
	// qualsiasi cosa (non una mezza disinstallazione)
	if _, err := controllaPiano(pianoTogliTasso(), nil); err != nil {
		return trGo(err.Error()) + ". " + trGo("Tasso non è stato tolto.")
	}
	return ""
}

func togliTassoPassiDentro(rimetti, silenzioso bool, passo func(int, string), pianoOut *pianoTogli) (msgFine string) {
	// fin331-17: i testi dei passi vanno anche in logs\rimetti.txt, scritto prima delle copie di
	// sicurezza (punto 4), che portano la cartella logs in Documenti: dopo "Togli Tasso" resta la traccia
	var traccia []string
	tracciaScritta := false
	scriviTraccia := func(ok bool) {
		if tracciaScritta {
			return
		}
		tracciaScritta = true
		cosa := "Togli Tasso dal PC"
		if silenzioso {
			cosa += " (dal disinstallatore)"
		}
		if rimetti {
			cosa += ", con \"Rimetti anche le impostazioni di Windows\""
		} else {
			cosa += ", senza rimettere le impostazioni di Windows"
		}
		scriviRimetti(cosa, ok, traccia)
	}
	defer func() {
		if msgFine != "" {
			traccia = append(traccia, "Fermato: "+msgFine)
			scriviTraccia(false)
		}
	}()
	passoVero := passo
	passo = func(i int, t string) {
		traccia = append(traccia, t)
		passoVero(i, t)
	}
	avviso := func(i int, t string) { passo(i, avvisoTogli+t) }
	// 0. prima i controlli che possono fermare tutto: se mi fermo, non ho ancora cambiato niente
	if msg := togliControlliPrima(); msg != "" {
		return msg
	}
	// 1. impostazioni di Windows e cose accese da Tasso
	// prima la riunione: rimette i valori di quando era partita, poi "Rimetti com'era" vince
	officeSpegniTutto()
	uffAvvisi := officeAltriAccount() // riunione e blocco di un altro account: non fermano più (F14-4)
	ottAvvisi := ottSpegniTutto()     // Ottimizza tutto (3.2): le sue modifiche tornano com'erano, come la riunione
	sfondoAvviso := sfondoPerTogli()  // lo sfondo di Tasso se ne va con Tasso: rimetto quello di prima
	// giro 16 (G16-01): le frasi "rimesse com'erano" del passo 1 si dicono solo alla fine del passo, se è vero
	diciRimesse := false
	if rimetti {
		msgs, ok, avvioNo := restoreOriginalDett()
		// giro 14 (G14-02): il turbo della Silenziosa non è tornato. SilenziosaPrima sotto si cancella:
		// lo dico e i valori di prima vanno con le copie di sicurezza (mai "rimesse com'erano" se non è vero)
		// giro 15 (G15-01): lo stesso per porte USB, regolazioni per giocare e Privacy (valoriDiPrimaRimasti)
		var rimasti []string
		if ok {
			rimasti = valoriDiPrimaRimasti()
			// 3.3.3: anche le regolazioni per giocare che gamingResetAll non ha potuto spegnere
			if hasStr(msgs, msgGiocoRimasto) && !hasStr(rimasti, msgGiocoRimasto) {
				rimasti = append(rimasti, msgGiocoRimasto)
			}
			for _, m := range rimasti {
				avviso(0, trGo(m))
			}
		}
		switch {
		case !ok && silenzioso:
			// dal disinstallatore non mi fermo: dico cosa non è tornato com'era
			avviso(0, trGo("Non sono riuscito a rimettere tutte le impostazioni di Windows com'erano prima di Tasso: ")+trGoTutti(msgs))
			// R3-3: i valori di com'era non si perdono (sotto si cancellano): vanno con le copie di sicurezza
			if salvaNonRimesse(msgs) {
				avviso(0, msgNonRimesseSalvate)
			}
		case !ok:
			// il prefisso tradotto qui: con i messaggi dentro, la finestra non traduce i pezzi
			return trGo("Modalità riunione, Ottimizza tutto e modalità del PC sono già tornati com'erano, ma non ho finito di rimettere le altre impostazioni di Windows: ") + trGoTutti(msgs) + " " + trGo("Tasso non è stato tolto: riprova.")
		case len(avvioNo) > 0:
			// un programma all'avvio che non torna com'era non blocca la disinstallazione: avviso e vado avanti
			avviso(0, msgAvvioFallitiTogli(avvioNo))
			if salvaNonRimesse(append(append([]string(nil), avvioNo...), rimasti...)) { // R3-3: com'erano, prima che settings.json si cancelli
				avviso(0, msgNonRimesseSalvate)
			}
		case len(rimasti) > 0: // giro 14 (G14-02), giro 15 (G15-01)
			if salvaNonRimesse(rimasti) {
				avviso(0, msgNonRimesseSalvate)
			}
		default:
			// giro 16 (G16-01): si dice dopo il Boost (sotto), e solo se anche Boost e Ottimizza tutto sono tornati
			diciRimesse = true
		}
	} else {
		// giro 16 (G16-01): "Boost… e Ottimizza tutto rimessi com'erano" si dice sotto, dopo il Boost, e solo se è vero
		diciRimesse = true
		// fin331-17 (4): i valori di com'era (foto di Windows, programmi all'avvio, modalità) sotto si
		// cancellano: anche senza la spunta vanno con le copie di sicurezza, per chi dovrà aiutarti
		if ciSonoValoriDiPrima() && salvaNonRimesse([]string{"Hai scelto di non rimettere le impostazioni di Windows"}) {
			passo(0, msgNonRimesseSalvate)
		}
	}
	if sfondoAvviso != "" {
		passo(0, sfondoAvviso)
	}
	// il piano "Prestazioni elevate" aggiunto da Tasso (F20-15), anche senza "Rimetti anche…"
	for _, m := range togliPianoCreato() {
		if strings.HasPrefix(m, "Non ") {
			avviso(0, m)
		} else {
			passo(0, m)
		}
	}
	// fin331-17 (13): il piano di Tasso che è ancora quello in uso resta: lo dico (prima non si diceva niente)
	if pianoCreatoInUso() {
		passo(0, msgPianoRestaAttivo)
	}
	// Ottimizza tutto e l'Ufficio degli altri account non bloccano mai: quello che non è tornato va
	// con le copie di sicurezza (o in un file sul Desktop di quell'account) e lo dico
	for _, a := range append(ottAvvisi, uffAvvisi...) {
		avviso(0, a)
	}
	// da qui nessuna pulizia programmata deve partire (restoreOriginal ha già preso e lasciato il posto)
	if !claimRun() {
		return "Tasso sta facendo un altro lavoro (pulizia o aggiornamento): aspetta che finisca e riprova. Tasso non è stato tolto."
	}
	// il posto resta preso se va tutto bene: lo lascia chi chiama (togliTasso, togliSilenzioso)
	finito := false
	defer func() {
		if !finito {
			releaseRun()
		}
	}()
	autoClickStop()
	// giro 11 (G11-01): ferma subito il Test Boost, che non riaccende il Boost
	provaFermaPerTogliTasso()
	// come "Rimetti com'era" del Boost (se non era acceso non fa niente). Giro 15 (G15-01): se qualcosa
	// non torna lo dico (prima si taceva; le sue regolazioni per giocare sono già nel file delle copie di
	// sicurezza, con gamingPrev)
	boostRimasto := false
	for _, m := range boostOff(true) {
		if strings.HasPrefix(m, "Qualcosa non si è potuto rimettere") {
			boostRimasto = true
			avviso(0, trGo(msgBoostRimasto))
		}
	}
	// 3.3.3: come chiudendo Tasso, anche la modalità messa dalla modalità gioco automatica per una partita in
	// corso torna quella di prima (senza la spunta "Rimetti anche…" restava Gaming per sempre)
	// 3.3.3 (RIC1): se non torna lo dico (prima si taceva, e Togli Tasso cancella la modalità di prima)
	if !modalitaGiocoPerUscita() {
		avviso(0, trGo(msgModoGiocoRimasto))
	}
	officeSpegniTutto()
	// Se la Modalità riunione o il blocco del PC di QUESTO account sono ancora accesi, le loro
	// impostazioni di prima stanno solo in quei file: cancellando le cartelle non si potrebbero più
	// rimettere. Mi fermo qui. (Quelli degli altri account li ha già sistemati officeAltriAccount.)
	if ufficioAncoraAcceso() {
		return "Non sono riuscito a spegnere la Modalità riunione o il blocco del PC di questo account. Passa alla modalità Ufficio e, in Risolvi un problema, premi di nuovo \"Modalità riunione\" o \"Blocca il PC quando ti alzi\", poi riprova. Tasso non è stato tolto."
	}
	// giro 16 (G16-01): prima queste frasi si dicevano all'inizio, anche se poi il Boost non tornava
	// ("Boost: Windows non ha lasciato rimettere…") o Ottimizza tutto restava con valori di Tasso (il suo
	// avviso diceva il contrario). Adesso solo se Boost, Ufficio e Ottimizza tutto sono davvero tornati.
	if diciRimesse && !boostRimasto && attiveOtt() == 0 {
		if rimetti {
			passo(0, "Impostazioni di Windows rimesse com'erano")
		} else {
			passo(0, "Boost, clic automatico, modalità dell'Ufficio e modifiche di Ottimizza tutto rimessi com'erano (le altre impostazioni restano come sono)")
		}
	}

	// 2. traduzioni dentro i giochi: se un gioco è aperto mi fermo qui (l'ho già controllato
	// all'inizio, ma il gioco si può aprire nel frattempo)
	tolti, falliti, spariti, aManoQui, daControllare := traduce.TogliTutteLeTraduzioni()
	if len(falliti) == 1 && falliti[0] == "ADMIN" {
		return "Per togliere le traduzioni dai giochi Tasso deve essere aperto come amministratore: riaprilo, accetta la richiesta di Windows e riprova. Tasso non è stato tolto."
	}
	if len(falliti) == 1 && falliti[0] == "INSTALLA" {
		return "Tasso sta installando una traduzione in un gioco: aspetta che finisca e riprova. Tasso non è stato tolto."
	}
	if len(falliti) > 0 {
		return "Chiudi " + strings.Join(falliti, ", ") + " e riprova: con il gioco aperto non posso togliere la traduzione. Tasso non è stato tolto."
	}
	if len(spariti) > 0 {
		// non blocco: il gioco non è più dove l'avevo tradotto. Dico dove guardare.
		avviso(1, trGo("Non trovo più questi giochi dove li avevo tradotti (spostati o su un disco staccato): ")+strings.Join(spariti, ", ")+trGo(". Se li hai ancora, nella loro nuova cartella togli BepInEx, winhttp.dll, doorstop_config.ini, .doorstop_version e, se c'è, dotnet."))
	}
	if aMano := append(aManoQui, traduce.GiochiDaSistemareAMano()...); len(aMano) > 0 {
		// elenchi in AppData che Tasso non usa (firma che non torna o manca il segno di Tasso nel gioco): lo dico
		avviso(1, msgGiochiAMano(aMano))
	}
	if len(daControllare) > 0 {
		// traduzione tolta, ma qualche file non è tornato com'era: lo dico a parte
		avviso(1, msgGiochiDaControllare(daControllare))
	}
	setMu.Lock()
	ufficio := settings.Profile == "ufficio"
	setMu.Unlock()
	if len(tolti) > 0 {
		passo(1, trGo("Traduzioni tolte dai giochi: ")+strings.Join(tolti, ", "))
	} else if !ufficio {
		passo(1, "Nessuna traduzione dentro i giochi da togliere") // in Ufficio non se ne parla (F14-6)
	}

	// 3. partenza con Windows e attività programmate
	setAutostart(false)
	setWeekly(false)
	_, _ = runHidden("schtasks.exe", "/Delete", "/TN", taskProfilo(), "/F")
	// F20-9: poi ricontrollo, e "tolte" lo scrivo solo se in \Tasso\ non è rimasto niente
	r := runPS(`Get-ScheduledTask -TaskPath '\Tasso\' -ErrorAction SilentlyContinue | Unregister-ScheduledTask -Confirm:$false -ErrorAction SilentlyContinue
try { $s = New-Object -ComObject Schedule.Service; $s.Connect(); $s.GetFolder('\').DeleteFolder('Tasso', 0) } catch {}
$resto = -1
try { $resto = @(Get-ScheduledTask -TaskPath '\Tasso\' -ErrorAction Stop).Count } catch { if ($_.CategoryInfo.Category -eq 'ObjectNotFound') { $resto = 0 } }
[Console]::Out.WriteLine('JSON ' + $resto)`, time.Minute, nil)
	if strings.TrimSpace(r.JSON) == "0" {
		passo(2, "Partenza con Windows e pulizie automatiche tolte")
	} else {
		avviso(2, "Non sono riuscito a togliere tutte le attività pianificate di Tasso: apri Utilità di pianificazione di Windows e cancella la cartella Tasso.")
	}

	// Richiesta del lotto F: il file .ini di HWiNFO dell'utente torna com'era PRIMA che la cartella
	// dati di Tasso (con la sua copia) venga cancellata. La funzione è del lotto F
	// (rimettiIniHWiNFOUtente, hwinfo_ini_windows.go): la collega con rimettiIniPrimaDiTogli.
	if f := rimettiIniPrimaDiTogli; f != nil {
		f()
	}

	// C6B-4 (lotto L): le regole del firewall di Windows che portano a QUESTO Tasso.exe (le crea
	// Windows quando accendi il Telecomando e dici "Consenti"): senza Tasso non servono più. Solo
	// quelle con il percorso uguale (anche scritto con %ProgramFiles%...), il percorso passa come dato.
	if exe, err := os.Executable(); err == nil && exe != "" {
		runPSArgs(`$exe = [string]$A.exe
Get-NetFirewallApplicationFilter -ErrorAction SilentlyContinue | Where-Object { $_.Program -and ([Environment]::ExpandEnvironmentVariables([string]$_.Program) -ieq $exe) } | Get-NetFirewallRule -ErrorAction SilentlyContinue | Remove-NetFirewallRule -ErrorAction SilentlyContinue`, map[string]interface{}{"exe": exe}, time.Minute, nil)
	}

	// 4. copie di sicurezza in Documenti (backup del registro, plugin dei giochi messi da parte)
	scriviTraccia(true) // prima delle copie: così rimetti.txt va in Documenti con la cartella logs
	if nonSalvate, altrove := salvaCopieDiSicurezza(); len(nonSalvate) > 0 {
		return msgCopieNonSalvate(nonSalvate)
	} else if len(altrove) > 0 {
		avviso(2, msgCopieAltrove(altrove))
	}
	piano := pianoTogliTasso()
	togliRimettiAlProssimoAccesso() // main.go: la voce RunOnce del Boost non deve restare dopo Tasso
	_ = registry.DeleteKey(registry.CURRENT_USER, `Software\Tasso\PrimaDelleModalita`)
	_ = registry.DeleteKey(registry.CURRENT_USER, chiaveSilenziosa) // 3.3.2 (silenziosa.go)
	_ = registry.DeleteKey(registry.CURRENT_USER, `Software\Tasso\PrimaDelProfilo`)
	fixRestoreFreq() // fin331-17 (5): prima rimette la frequenza dei punti di ripristino (pulizia interrotta), poi il segno va via
	_ = registry.DeleteKey(registry.LOCAL_MACHINE, `SOFTWARE\Tasso\PuntoRipristino`)
	_ = registry.DeleteKey(registry.LOCAL_MACHINE, `SOFTWARE\Tasso\Portachiavi`) // il conto dei PIN sbagliati (vault.go)
	adottaRegolaDriver32()                                                       // drivers.go: la regola della 3.2 (senza segno) su un PC di casa
	// drivers.go: la regola "niente driver da Windows Update", solo se l'ha messa Tasso
	if !togliRegolaDriverTasso() { // S10 (3.3.3): Windows non ha lasciato rimettere la ricerca dei driver
		avviso(2, "Windows non mi ha lasciato rimettere la ricerca automatica dei driver: in Impostazioni di sistema avanzate > Hardware > Impostazioni di installazione dispositivo scegli Sì.")
	}
	// G8-N5 (lotto L): AudioUSB va via in tutti e due i rami (DeleteKey non toglie una chiave con
	// sottochiavi: senza, Software\Tasso restava sul PC)
	_ = registry.DeleteKey(registry.CURRENT_USER, usbAudioKey)
	for _, l := range []string{"AC", "DC"} {
		if _, resta := regString(registry.CURRENT_USER, chiaveAlimSospesa, "AlimentazioneDaRimettere"+l); resta {
			avviso(2, "Windows non mi ha lasciato rimettere la modalità di alimentazione: controllala in Impostazioni > Sistema > Alimentazione, con e senza il caricatore.")
		}
		togliAlimSospesa(l)
	}
	if piano.eco {
		// Software\Tasso è anche dell'installatore (Lingua, Modalita, Cartella...: le leggono Zip,
		// PDF e il disinstallatore): tolgo solo le cose di Tasso.
		if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Tasso`, registry.SET_VALUE); err == nil {
			_ = k.DeleteValue("PianoAltoAggiunto") // il segno del piano aggiunto dalle modalità (3.2)
			_ = k.DeleteValue("OfficeCacheAvviso") // il segno di "Word o Excel non salvano su OneDrive" (steps_office2.go)
			// fin331-17 (13): anche questi due segni sono solo di Tasso (apri_admin.go, traduce/main_windows.go)
			_ = k.DeleteValue("PermessiNegati")
			_ = k.DeleteValue("AvvisoTraduceGiunzione")
			k.Close()
		}
	} else {
		_ = registry.DeleteKey(registry.CURRENT_USER, `Software\Tasso`)
		_ = registry.DeleteKey(registry.LOCAL_MACHINE, `SOFTWARE\Tasso`)
	}
	togliCollegamentoDesktop()
	*pianoOut = piano
	finito = true
	return ""
}

// ---------------- Tasso.exe --togli-silenzioso (lo usa il disinstallatore) ----------------

// argTogliSilenzioso: il disinstallatore di Tasso Setup (anche da App e funzionalità) chiede a
// Tasso di togliere le sue cose prima di cancellare Tasso.exe: impostazioni di Windows rimesse
// com'erano (come "Rimetti anche…" dentro Tasso), Boost, clic automatico e modalità
// dell'Ufficio spenti, traduzioni tolte dai giochi, attività pianificate, copie di sicurezza in
// Documenti, chiavi del registro di Tasso. Senza finestra. Le cartelle (lavoro, strumenti,
// driver, %LOCALAPPDATA%) le toglie il disinstallatore (i dati solo se l'utente lo conferma).
const argTogliSilenzioso = "--togli-silenzioso"

// segnoTogliSilenzioso: il disinstallatore avvia Tasso con --togli-silenzioso solo se questa
// scritta è dentro Tasso.exe (un Tasso che non conosce l'argomento si aprirebbe normalmente).
// C'è nell'exe solo se main chiama togliSilenziosoSeChiesto.
const segnoTogliSilenzioso = "tasso-togli-silenzioso-v1"

// togliSilenziosoSeChiesto: da chiamare in main dopo loadSettings (con il mutex della copia unica
// preso). Se è stato chiesto --togli-silenzioso fa il lavoro e restituisce il codice d'uscita.
// Uscita (righe sullo standard output, che legge il disinstallatore): "TOGLI-OK" e codice 0, oppure
// "TOGLI-NO <motivo>" e codice 1 (adesso non si può: niente è stato tolto). Prima di TOGLI-OK ci
// possono essere righe "TOGLI-AVVISO <testo>": cose che non sono tornate com'erano, da mostrare.
func togliSilenziosoSeChiesto() (codice int, chiesto bool) {
	for _, a := range os.Args[1:] {
		if a == argTogliSilenzioso {
			return togliSilenzioso(os.Stdout), true
		}
	}
	return 0, false
}

func togliSilenzioso(out io.Writer) int {
	fmt.Fprintln(out, segnoTogliSilenzioso)
	// "TOGLI-PASSO n": il passo che comincia adesso (0 impostazioni, 1 traduzioni nei giochi, 2
	// copie di sicurezza). Il disinstallatore lo legge riga per riga e lo mostra (R2).
	fmt.Fprintln(out, "TOGLI-PASSO 0")
	// Disinstallazione dell'IT (SCCM, Intune: "Disinstalla Tasso.exe /S" come SYSTEM): settings.json,
	// HKCU e le copie di "com'era" sono quelle del profilo di sistema, vuote. Quello che gli utenti
	// hanno cambiato nei loro account non torna: lo dico invece di far credere che sia tutto rimesso.
	if sidUtente() == "S-1-5-18" {
		fmt.Fprintln(out, "TOGLI-AVVISO "+unaRiga(trGo("Disinstallato dal sistema (strumento dell'assistenza): le impostazioni cambiate dagli utenti nei loro account non sono state rimesse. Per rimetterle, prima di disinstallare ogni utente usa Impostazioni > Torna indietro > Rimetti tutto com'era prima di Tasso.")))
	}
	ultimo := 0
	// F20-1: come "Togli Tasso dal PC" con "Rimetti anche le impostazioni di Windows" (acceso di
	// base): prima le impostazioni tornano com'erano, poi si cancella la memoria di com'erano.
	// Quello che non torna non ferma la disinstallazione: "TOGLI-AVVISO <testo>", che il
	// disinstallatore mostra alla fine.
	_, msg, _ := togliTassoPassi(true, true, func(i int, t string) {
		if strings.HasPrefix(t, avvisoTogli) {
			fmt.Fprintln(out, "TOGLI-AVVISO "+unaRiga(trGo(strings.TrimPrefix(t, avvisoTogli))))
		}
		if i+1 > ultimo && i+1 <= 2 {
			ultimo = i + 1
			fmt.Fprintf(out, "TOGLI-PASSO %d\n", ultimo)
		}
	})
	if msg != "" {
		fmt.Fprintln(out, "TOGLI-NO "+motivoTogliNo(msg))
		return 1
	}
	releaseRun()
	fmt.Fprintln(out, "TOGLI-OK")
	return 0
}

// trGoTutti: i messaggi tradotti uno per uno, uniti da uno spazio (dentro una frase più lunga la
// finestra non li tradurrebbe più).
func trGoTutti(msgs []string) string {
	t := make([]string, 0, len(msgs))
	for _, m := range msgs {
		t = append(t, trGo(m))
	}
	return strings.Join(t, " ")
}

// sfondoPerTogli (F20-8): se adesso c'è lo sfondo di Tasso, rimetto quello di prima (l'immagine di
// Tasso se ne va con Tasso, e la copia del tuo con le sue cartelle). "" = niente da dire; con
// avvisoTogli davanti se non ci sono riuscito.
func sfondoPerTogli() string {
	setMu.Lock()
	registrato := settings.SfondoTasso
	setMu.Unlock()
	if sfondoMessoOra(registrato) == "" {
		return ""
	}
	switch sfondoRimetti() {
	case "ok":
		return "Sfondo del desktop: rimesso il tuo di prima"
	case "errore":
		return avvisoTogli + "Non sono riuscito a rimettere il tuo sfondo del desktop di prima: sceglilo in Impostazioni > Personalizzazione > Sfondo. La copia della tua immagine va con le copie di sicurezza in Documenti."
	}
	return ""
}

var togliPrimoPiano = user32.NewProc("AllowSetForegroundWindow")

// finaliNonTolto: la fine dei motivi di togliTassoPassi, in tutte le lingue di Tasso.
var finaliNonTolto = []string{"Tasso non è stato tolto.", "Tasso was not removed.", "Tasso has not been removed.",
	"Tasso no se ha quitado.", "Tasso n'a pas été retiré.", "Tasso wurde nicht entfernt."}

// motivoTogliNo: il motivo per il disinstallatore, nella lingua di Tasso (trGo traduce anche la
// parte fissa delle frasi con nomi e percorsi) e senza "Tasso non è stato tolto." alla fine: lo
// dice già l'installatore, così la frase non si ripete.
func motivoTogliNo(msg string) string {
	m := strings.TrimSpace(trGo(msg))
	for _, f := range finaliNonTolto {
		if strings.HasSuffix(m, f) {
			m = strings.TrimSpace(strings.TrimSuffix(m, f))
			break
		}
	}
	if m == "" {
		m = msg
	}
	return unaRiga(m)
}

// unaRiga: il motivo su una riga sola (il disinstallatore legge fino al primo a capo).
func unaRiga(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// copieNonSalvate: cartelle con copie di sicurezza che non sono riuscito a spostare in Documenti:
// la cartella di Tasso che le contiene non si cancella (meglio un resto che perdere i backup).
var copieNonSalvate []string

// salvaCopieDiSicurezza: i backup del registro e i plugin che l'utente aveva messo in un gioco
// tradotto finiscono in Documenti\Tasso - copie di sicurezza (non si cancellano mai).
// Le copie non si perdono mai: se in Documenti non si riesce (cartella protetta da "Accesso
// controllato alle cartelle", disco pieno, Documenti in rete), le sposto in un posto sicuro che la
// disinstallazione non cancella (altrove). Se non riesce neanche quello, restituisco in nonSalvate
// dove sono rimaste: allora la disinstallazione si ferma prima di cancellare le cartelle di Tasso.
func salvaCopieDiSicurezza() (nonSalvate, altrove []string) {
	dest := ""
	if p, e := windows.KnownFolderPath(windows.FOLDERID_Documents, 0); e == nil && p != "" {
		dest = filepath.Join(p, "Tasso - copie di sicurezza")
	} else if doc, err := os.UserHomeDir(); err == nil {
		dest = filepath.Join(doc, "Documents", "Tasso - copie di sicurezza")
	}
	riserva := "" // %ProgramData%\Tasso - copie di sicurezza: stesso disco di Programmi, non si cancella
	if pd, e := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0); e == nil && pd != "" {
		riserva = filepath.Join(pd, "Tasso - copie di sicurezza")
		// P19 (lotto L): in ProgramData un utente qualsiasi può creare cartelle e leggere quelle degli
		// altri: la riserva nasce con permessi suoi (SYSTEM, Amministratori e questo utente) e, se c'è
		// già, si usa solo se è degli amministratori
		if !riservaProtetta(riserva) {
			riserva = ""
		}
	}
	copieNonSalvate = nil
	defer func() { copieNonSalvate = append([]string(nil), nonSalvate...) }() // scriptCancellazione le tiene
	// senzaRimandi: x è una cartella vera, non un collegamento o una giunzione (Documenti e
	// ProgramData li può preparare un altro programma: Tasso scriverebbe da amministratore dove porta
	// il collegamento). Le cartelle di OneDrive sono anche loro "reparse point" ma non portano altrove:
	// lì le copie si salvano lo stesso.
	senzaRimandi := func(x string) bool {
		st, err := os.Lstat(x)
		if err != nil || st.Mode()&os.ModeSymlink != 0 {
			return false
		}
		if st.Mode()&os.ModeIrregular != 0 {
			_, e := os.Readlink(x)
			return e != nil // giunzione: no; OneDrive: sì
		}
		return st.IsDir()
	}
	// tuttaLaStrada: dalla radice del disco fino a x (compresa), nessuna cartella porta altrove:
	// anche Documenti stesso, o una cartella sopra, può essere una giunzione.
	tuttaLaStrada := func(x string) bool {
		x = filepath.Clean(x)
		vol := filepath.VolumeName(x)
		p := vol + string(filepath.Separator)
		for _, pezzo := range strings.Split(strings.TrimPrefix(strings.TrimPrefix(x, vol), string(filepath.Separator)), string(filepath.Separator)) {
			if pezzo == "" {
				continue
			}
			p = filepath.Join(p, pezzo)
			if !senzaRimandi(p) {
				return false
			}
		}
		return true
	}
	// strada: prepara la cartella che conterrà a, dentro radice, solo se la strada fino a lei (dalla
	// radice del disco) non passa da collegamenti o giunzioni. Prima di creare controllo la parte
	// che c'è già, dopo tutta.
	strada := func(radice, a string) bool {
		su := filepath.Dir(a)
		for !esisteVoce(su) && filepath.Dir(su) != su {
			su = filepath.Dir(su)
		}
		if !tuttaLaStrada(su) {
			return false
		}
		if os.MkdirAll(filepath.Dir(a), 0o755) != nil {
			return false
		}
		return tuttaLaStrada(radice) && tuttaLaStrada(filepath.Dir(a))
	}
	// salva: da va in a. copiaPrima=true per quello che viene da Programmi\Tasso\lavoro: copiati, i
	// file prendono i permessi di Documenti (rinominando si porterebbero dietro quelli di Programmi).
	salva := func(da, a, rel string, copiaPrima bool) {
		if voci, _ := os.ReadDir(da); len(voci) == 0 {
			return
		}
		if dest != "" && strada(dest, a) {
			if copiaPrima {
				if copiaPoiRinomina(da, a) == nil {
					_ = os.RemoveAll(da)
					return
				}
			}
			if os.Rename(da, a) == nil {
				return
			}
			if !copiaPrima && copiaPoiRinomina(da, a) == nil {
				_ = os.RemoveAll(da)
				return
			}
		}
		if riserva != "" {
			r := nomeCopiaLibero(filepath.Join(riserva, filepath.Dir(rel)), filepath.Base(rel), time.Now(), esisteVoce)
			if strada(riserva, r) && os.Rename(da, r) == nil {
				altrove = append(altrove, r)
				return
			}
		}
		nonSalvate = append(nonSalvate, da)
	}
	in := func(rel string) string {
		return nomeCopiaLibero(filepath.Join(dest, filepath.Dir(rel)), filepath.Base(rel), time.Now(), esisteVoce)
	}
	salva(filepath.Join(appDir, "backup"), in("backup del registro"), "backup del registro", false)
	// backup fatti dalle voci dell'Ufficio (stessa cartella di Windows, non la variabile d'ambiente)
	if local, e := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0); e == nil && local != "" {
		salva(filepath.Join(local, "Tasso", "backup-registro"), in("backup del registro - ufficio"), "backup del registro - ufficio", false)
		// la copia del tuo sfondo del desktop di prima (sfondo_desktop.go): senza, dopo Togli Tasso non
		// si potrebbe più rimettere (F20-8)
		salva(filepath.Join(local, "Tasso", "sfondi"), in("sfondo del desktop di prima"), "sfondo del desktop di prima", false)
	}
	// R3-3: i valori di com'era che Windows non ha lasciato rimettere (uninstall_copia_prima.go)
	salva(cartellaNonRimesse(), in(nomeNonRimesseDocumenti), nomeNonRimesseDocumenti, false)
	// fin331-17 (2): i registri di Tasso (pulizie, Ottimizza tutto, avvio, crash, rimetti.txt) per il
	// tecnico. Solo una COPIA (Tasso li sta ancora usando; la cartella dati si cancella dopo la
	// chiusura) e mai bloccante: se non si copia, la disinstallazione va avanti lo stesso.
	if lg := filepath.Join(appDir, "logs"); appDir != "" {
		if voci, _ := os.ReadDir(lg); len(voci) > 0 {
			if a := in("registri di Tasso"); dest != "" && strada(dest, a) {
				_ = copiaPoiRinomina(lg, a)
			} else if riserva != "" {
				if r := nomeCopiaLibero(riserva, "registri di Tasso", time.Now(), esisteVoce); strada(riserva, r) {
					_ = copiaPoiRinomina(lg, r)
				}
			}
		}
	}
	// copie dei giochi: tutto quello che resta (plugin messi da parte, originali di giochi che non
	// ho potuto sistemare perché disinstallati o su un disco staccato, elenchi illeggibili)
	// (dalla 3.2 in Programmi\Tasso\lavoro; guardo anche il posto vecchio in AppData)
	for i, copie := range []string{traduce.CartellaCopie(), traduce.CartellaCopieVecchia()} {
		if copie == "" || (i == 1 && filepath.Clean(copie) == filepath.Clean(traduce.CartellaCopie())) {
			continue
		}
		voci, _ := os.ReadDir(copie)
		for _, v := range voci {
			if !v.IsDir() || v.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
				continue // il segno dello spostamento, link e giunzioni: non li porto via
			}
			rel := filepath.Join("giochi", v.Name())
			salva(filepath.Join(copie, v.Name()), in(rel), rel, i == 0)
		}
	}
	// 3.3.5: la riserva è nata qui sopra prima di sapere se serviva: vuota va via (os.Remove non
	// toglie una cartella con qualcosa dentro)
	if riserva != "" {
		_ = os.Remove(riserva)
	}
	return nonSalvate, altrove
}

// esisteVoce: c'è già qualcosa con quel nome (anche un collegamento).
func esisteVoce(p string) bool { _, err := os.Lstat(p); return err == nil }

// nomeCopiaLibero: dir\nome se è libero; se no "nome (copia del 27-11-2026)", poi con l'ora e poi
// con un numero. La copia che c'è già resta com'è: non si mescolano mai due copie.
func nomeCopiaLibero(dir, nome string, ora time.Time, esiste func(string) bool) string {
	p := filepath.Join(dir, nome)
	if !esiste(p) {
		return p
	}
	base := nome + " (copia del " + ora.Format("02-01-2006")
	if p = filepath.Join(dir, base+")"); !esiste(p) {
		return p
	}
	base += " " + ora.Format("15.04")
	if p = filepath.Join(dir, base+")"); !esiste(p) {
		return p
	}
	for n := 2; ; n++ {
		if p = filepath.Join(dir, base+" "+strconv.Itoa(n)+")"); !esiste(p) {
			return p
		}
	}
}

// msgCopieNonSalvate: la disinstallazione si ferma, così le cartelle di Tasso non si cancellano.
func msgCopieNonSalvate(dove []string) string {
	return "Non sono riuscito a mettere al sicuro le copie dei giochi tradotti e i backup: sono ancora in " + strings.Join(dove, ", ") +
		". Copiali a mano in un'altra cartella (per esempio su una chiavetta), poi riprova a togliere Tasso. Tasso non è stato tolto."
}

// msgGiochiAMano: giochi che Tasso non può rimettere com'era da qui (le copie vanno nelle copie di sicurezza).
func msgGiochiAMano(giochi []string) string {
	return "Non posso togliere da qui la traduzione dentro: " + strings.Join(giochi, ", ") +
		". Per rimetterli com'erano usa \"Verifica file\" nel programma da cui lanci il gioco; gli originali vanno nelle copie di sicurezza."
}

// msgGiochiDaControllare: traduzione tolta, ma alcuni file non sono tornati com'erano (R4).
func msgGiochiDaControllare(giochi []string) string {
	return "Ho tolto la traduzione da: " + strings.Join(giochi, ", ") +
		", ma alcuni file non sono tornati com'erano. Usa \"Verifica file\" nel programma da cui lanci il gioco; le copie da controllare vanno nelle copie di sicurezza."
}

// msgCopieAltrove: Documenti non ha funzionato, le copie sono in un'altra cartella sicura.
func msgCopieAltrove(dove []string) string {
	return "Non ho potuto usare Documenti: le copie di sicurezza sono in " + strings.Join(dove, ", ") + ". Puoi spostarle dove vuoi."
}

// copiaPoiRinomina copia da in "<a> (copia non finita)" e solo alla fine la rinomina in a: se Tasso
// viene fermato a metà, accanto a una copia buona non resta mai una copia incompleta con il nome
// giusto (R3). La partenza non si tocca: la toglie chi chiama, solo se qui è andato tutto bene.
func copiaPoiRinomina(da, a string) error {
	tmp := nomeCopiaLibero(filepath.Dir(a), filepath.Base(a)+" (copia non finita)", time.Now(), esisteVoce)
	if err := copiaCartellaSemplice(da, tmp); err != nil {
		_ = os.RemoveAll(tmp) // solo la copia appena fatta: gli originali sono ancora in da
		return err
	}
	if err := os.Rename(tmp, a); err != nil {
		_ = os.RemoveAll(tmp)
		return err
	}
	return nil
}

func copiaCartellaSemplice(da, a string) error {
	return filepath.Walk(da, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(da, p)
		t := filepath.Join(a, rel)
		if fi.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			if fi.IsDir() {
				return filepath.SkipDir
			}
			return nil // collegamenti e giunzioni: non li seguo (Tasso è amministratore)
		}
		if fi.IsDir() {
			return os.MkdirAll(t, 0o755)
		}
		if !fi.Mode().IsRegular() {
			return nil
		}
		return copiaFileSemplice(p, t) // C2B-12: a pezzi, mai tutto il file in memoria
	})
}

// riservaProtetta (P19, lotto L): la cartella di riserva per le copie di sicurezza in ProgramData.
// Se non c'è la crea con i permessi solo di SYSTEM, Amministratori e dell'utente di Tasso (nessun
// istante con quelli di ProgramData). Se c'è già: va bene solo se è una cartella vera (non un
// collegamento) e il proprietario è Amministratori o SYSTEM.
func riservaProtetta(d string) bool {
	if fi, err := os.Lstat(d); err == nil {
		if !fi.IsDir() || fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			return false
		}
		sd, err := windows.GetNamedSecurityInfo(d, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
		if err != nil {
			return false
		}
		o, _, err := sd.Owner()
		return err == nil && o != nil && (o.IsWellKnown(windows.WinBuiltinAdministratorsSid) || o.IsWellKnown(windows.WinLocalSystemSid))
	} else if !os.IsNotExist(err) {
		return false
	}
	sddl := "O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"
	if u, err := windows.GetCurrentProcessToken().GetTokenUser(); err == nil {
		sddl += "(A;OICI;FA;;;" + u.User.Sid.String() + ")"
	}
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return false
	}
	p, err := windows.UTF16PtrFromString(d)
	if err != nil {
		return false
	}
	sa := &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	return windows.CreateDirectory(p, sa) == nil
}

// rimettiIniPrimaDiTogli (lotto L, per il lotto F): se non è nil, "Togli Tasso" la chiama prima di
// copie di sicurezza e cancellazioni. Dopo l'unione con il lotto F basta una riga in un file di F:
//
//	func init() { rimettiIniPrimaDiTogli = rimettiIniHWiNFOUtente }
var rimettiIniPrimaDiTogli func()

// copiaFileSemplice (C2B-12, lotto L): copia da in a con io.Copy (le copie dei giochi possono
// essere grandi: prima finivano tutte in memoria con os.ReadFile). Un errore in scrittura o in
// chiusura è un errore della copia.
func copiaFileSemplice(da, a string) error {
	in, err := os.Open(da)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(a, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// togliCollegamentoDesktop: solo Desktop\Tasso.lnk, e solo se porta a questo Tasso.
func togliCollegamentoDesktop() {
	exe, _ := os.Executable()
	runPSArgs(`$lnk = Join-Path ([Environment]::GetFolderPath('Desktop')) 'Tasso.lnk'
if (Test-Path -LiteralPath $lnk) {
  $t = (New-Object -ComObject WScript.Shell).CreateShortcut($lnk).TargetPath
  if ($t -and $t -ieq [string]$A.exe) { [void](Invoke-TassoFile 'togli' @($lnk)) }  # senza seguire giunzioni (file_sicuro.go)
}`, map[string]interface{}{"exe": exe}, time.Minute, nil)
}

// ---------------- dopo la chiusura: Tasso.exe --togli-dopo-chiusura ----------------
//
// Mentre Tasso è aperto le sue cartelle sono in uso (la WebView2 in %LOCALAPPDATA%\Tasso, il suo
// file). Fino alla 3.2 un file .cmd nascosto aspettava la chiusura con tasklist e ping, cancellava
// con rmdir e del e poi si cancellava da solo: è lo schema dei programmi cattivi che si
// autocancellano, e gli antivirus lo guardano. Adesso niente script: Tasso avvia una seconda copia
// di sé stesso (lo stesso Tasso.exe, firmato) con argTogliDopo. Quella copia:
//   - lavora solo se l'ha avviata proprio il Tasso che si chiude (il suo padre è quel processo e
//     gira dallo stesso file), altrimenti esce senza toccare niente;
//   - riceve i percorsi già controllati da controllaPiano e li ricontrolla tutti con le stesse regole;
//   - aspetta la chiusura di Tasso sulla maniglia del processo (al massimo attesaChiusura): se Tasso
//     non si chiude non cancella niente;
//   - cancella con la cancellazione sicura (cancella_sicura.go): ogni cartella si apre partendo da
//     quella sopra, senza mai seguire giunzioni o collegamenti;
//   - il suo stesso file non si può cancellare mentre gira: dentro Programmi lo sposta fuori dalla
//     cartella di Tasso con un nome unico e lo fa cancellare a Windows al prossimo riavvio
//     (MoveFileEx, come ogni installatore). Fuori da Programmi non lo fa mai (lì un programma
//     qualsiasi potrebbe preparare una giunzione e far cancellare a Windows un altro file): il file
//     resta, e la finestra di Tasso lo dice prima di chiudersi (fileAMano);
//   - se qualcosa resta lo dice con una finestra di Windows (Tasso ormai è chiuso).

const argTogliDopo = "--togli-dopo-chiusura"

// attesaChiusura: quanto la copia aspetta che Tasso si chiuda. Con degli avvisi da leggere la
// finestra resta aperta al massimo 10 minuti (F14-6), poi Tasso esce comunque.
const attesaChiusura = 16 * time.Minute

// init: la copia che cancella parte prima di main (niente finestra, niente copia unica, niente
// impostazioni: le sta per cancellare). Dall'attività \Tasso\Apri Tasso il primo argomento è sempre
// apertura.ArgDaAttivita, quindi da lì questa strada non si apre mai.
func init() {
	if len(os.Args) > 2 && os.Args[1] == argTogliDopo {
		os.Exit(togliDopoLaChiusura(os.Args[2:]))
	}
}

// percorsoStrano: va bene solo un percorso completo e pulito su un disco con la lettera (niente
// rete, niente \\?\, niente flussi nascosti), più lungo di "C:\" e senza caratteri strani.
func percorsoStrano(p string) bool {
	q, ok := percorsoLocale(p)
	// & % ^ sono caratteri buoni nei nomi (es. "C:\Users\Mario & Anna"): la copia riceve i percorsi
	// come argomenti (exec.Command), nessun cmd li legge. " | < > li rifiuta già percorsoLocale.
	return !ok || q != p || len(p) <= 3 || strings.ContainsAny(p, "\"\r\n")
}

// controllaPiano: le regole di sempre per ogni percorso del piano. Cartelle intere solo con un nome
// di Tasso (nomeCartellaTasso) e mai con dentro Tasso Zip, Tasso PDF o Tasso Studio; file solo con
// i nomi di fileTasso. tieni: copie di sicurezza non messe in Documenti (copieNonSalvate): la
// cartella che le contiene resta. Un percorso strano ferma tutto (non si cancella niente).
func controllaPiano(piano pianoTogli, tieni []string) (pianoTogli, error) {
	v := pianoTogli{disinst: piano.disinst, eco: piano.eco, zipPdf: piano.zipPdf, zipEPdf: piano.zipEPdf, zip: piano.zip, pdf: piano.pdf, studio: piano.studio}
	for _, d := range piano.intere {
		salta := false
		for _, c := range tieni {
			if r, e := filepath.Rel(d, c); e == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)) {
				salta = true
			}
		}
		if salta {
			continue // dentro ci sono copie di sicurezza non salvate in Documenti
		}
		if percorsoStrano(d) || !nomeCartellaTasso(d) {
			return pianoTogli{}, fmt.Errorf("percorso strano: %s", d)
		}
		// mai le cartelle di Tasso Zip, Tasso PDF e Tasso Studio (o Tasso Cattura) né una cartella che le contiene
		if contieneAltroProgramma(d) {
			return pianoTogli{}, fmt.Errorf("dentro ci sono Tasso Zip, Tasso PDF o Tasso Studio: %s", d)
		}
		v.intere = append(v.intere, d)
	}
	for _, f := range piano.file {
		if percorsoStrano(f) || !fileTasso(filepath.Base(f)) {
			return pianoTogli{}, fmt.Errorf("percorso strano: %s", f)
		}
		v.file = append(v.file, f)
	}
	for _, d := range piano.seVuote {
		if percorsoStrano(d) {
			return pianoTogli{}, fmt.Errorf("percorso strano: %s", d)
		}
		v.seVuote = append(v.seVuote, d)
	}
	return v, nil
}

// argomentiTogli: gli argomenti della copia che cancella (piano già controllato).
func argomentiTogli(v pianoTogli, pid int, lingua string) []string {
	a := []string{argTogliDopo, strconv.Itoa(pid), "lingua=" + lingua}
	if v.disinst != "" {
		a = append(a, "disinst=1") // alla fine la copia apre il disinstallatore dell'ecosistema
	}
	for _, d := range v.intere {
		a = append(a, "intera="+d)
	}
	for _, f := range v.file {
		a = append(a, "file="+f)
	}
	for _, d := range v.seVuote {
		a = append(a, "sevuota="+d)
	}
	return a
}

// scriptCancellazione: cosa farà la copia che cancella, in chiaro (lo scrive Tasso-collaudo.exe
// --prova-togli, zz_passo_collaudo.go). Nessuno script: è la riga di comando della copia.
func scriptCancellazione(piano pianoTogli) (string, error) {
	v, err := controllaPiano(piano, copieNonSalvate)
	if err != nil {
		return "", err
	}
	exe, _ := os.Executable()
	return "\"" + exe + "\" " + strings.Join(argomentiTogli(v, os.Getpid(), "it"), "\r\n  ") + "\r\n", nil
}

// tocca: p è uno dei file del piano o sta dentro una delle cartelle intere.
func tocca(v pianoTogli, p string) bool {
	for _, f := range v.file {
		if strings.EqualFold(f, p) {
			return true
		}
	}
	for _, d := range v.intere {
		if dentroDi(p, d) {
			return true
		}
	}
	return false
}

// exeSiSposta: il file di Tasso che gira si può spostare fuori dalla sua cartella e far cancellare a
// Windows al riavvio: solo dentro Programmi (lì scrivono solo gli amministratori), sullo stesso
// disco della cartella Programmi (dove va col suo nome unico) e con Tasso da amministratore (senza,
// Windows non accetta né lo spostamento né la cancellazione al riavvio).
func exeSiSposta(exe string) bool {
	return dentroProgrammi(exe) && strings.EqualFold(filepath.VolumeName(exe), filepath.VolumeName(programFilesDir())) &&
		windows.GetCurrentProcessToken().IsElevated()
}

// esitoFile: che fine fa il file da cui gira Tasso (per dirlo nella finestra).
type esitoFile int

const (
	fileNiente    esitoFile = iota // non è nel piano (lo toglie il disinstallatore, o è già via)
	fileAlRiavvio                  // alla chiusura esce dalla cartella di Tasso, Windows lo cancella al prossimo riavvio
	fileAMano                      // resta dov'è (fuori da Programmi): lo cancella la persona
)

// cancellaDopoLaChiusura: controlla il piano e avvia la copia che cancella dopo la chiusura.
// Restituisce che fine fa il file di Tasso (e il suo percorso). Errore = non parte niente.
func cancellaDopoLaChiusura(piano pianoTogli) (esitoFile, string, error) {
	v, err := controllaPiano(piano, copieNonSalvate)
	if err != nil {
		return fileNiente, "", err
	}
	exe, err := os.Executable()
	if _, ok := percorsoLocale(exe); err != nil || !ok {
		// G8-N6 (lotto L): con un percorso non locale err è nil: niente crash
		dett := "percorso non locale: " + exe
		if err != nil {
			dett = err.Error()
		}
		scriviAvvio("Togli Tasso: non trovo il file di Tasso: " + dett) // fin331-15: il dettaglio tecnico solo nel registro
		return fileNiente, "", errors.New("non trovo il file di Tasso")
	}
	args := argomentiTogli(v, os.Getpid(), curLang())
	const nuovoGruppo, fuoriDalJob = 0x00000200, 0x01000000 // CREATE_NEW_PROCESS_GROUP, CREATE_BREAKAWAY_FROM_JOB
	avvia := func(flag uint32) (*exec.Cmd, error) {
		c := exec.Command(exe, args...)
		c.Dir = sistema32()
		c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flag}
		return c, c.Start()
	}
	// fuori dal "job" di Tasso (per esempio quello dell'Utilità di pianificazione): chiudendosi, Tasso
	// non deve portarsi dietro la copia che aspetta
	c, err := avvia(nuovoGruppo | fuoriDalJob)
	if err != nil {
		// il job non lascia uscire: va bene solo se non chiude i suoi processi insieme a Tasso
		if jobChiudeTutto() {
			scriviAvvio("Togli Tasso: la copia che cancella non è partita: " + err.Error()) // fin331-15: solo nel registro
			return fileNiente, "", errors.New("la copia che cancella si chiuderebbe insieme a Tasso")
		}
		if c, err = avvia(nuovoGruppo); err != nil {
			return fileNiente, "", err
		}
	}
	// la copia aprirà il disinstallatore quando Tasso è già chiuso: le do il permesso di metterlo
	// in primo piano, se no Windows lo lascia dietro le altre finestre
	togliPrimoPiano.Call(uintptr(c.Process.Pid))
	_ = c.Process.Release()
	esito := fileNiente
	if tocca(v, exe) {
		esito = fileAMano
		if exeSiSposta(exe) {
			esito = fileAlRiavvio
		}
	}
	return esito, exe, nil
}

var pIsProcessInJob = kernel32.NewProc("IsProcessInJob")

// jobChiudeTutto: Tasso gira dentro un job di Windows che chiude tutti i suoi processi quando si
// chiude l'ultima maniglia (JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE). Nel dubbio: sì.
func jobChiudeTutto() bool {
	var dentro int32
	if r, _, _ := pIsProcessInJob.Call(uintptr(windows.CurrentProcess()), 0, uintptr(unsafe.Pointer(&dentro))); r == 0 {
		return true
	}
	if dentro == 0 {
		return false // non è in un job: niente lo chiude insieme a Tasso
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	if err := windows.QueryInformationJobObject(0, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil); err != nil {
		return true
	}
	return info.BasicLimitInformation.LimitFlags&windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE != 0
}

// togliDopoLaChiusura: il lavoro della copia (Tasso.exe --togli-dopo-chiusura <pid> ...). Codice
// d'uscita: 0 tutto cancellato, 2 rifiutato (argomenti o padre non giusti), 3 Tasso non si è chiuso
// in tempo (non ho cancellato niente), 4 qualcosa è rimasto (detto con una finestra).
func togliDopoLaChiusura(args []string) (codice int) {
	defer func() {
		if r := recover(); r != nil {
			codice = 1
		}
	}()
	pid, err := strconv.ParseUint(args[0], 10, 32)
	if err != nil || pid == 0 {
		return 2
	}
	var piano pianoTogli
	lingua := "it"
	disinst := false
	for _, a := range args[1:] {
		k, val, ok := strings.Cut(a, "=")
		if !ok {
			return 2
		}
		switch k {
		case "intera":
			piano.intere = append(piano.intere, val)
		case "file":
			piano.file = append(piano.file, val)
		case "sevuota":
			piano.seVuote = append(piano.seVuote, val)
		case "lingua":
			lingua = val
		case "disinst":
			disinst = val == "1"
		default:
			return 2
		}
	}
	v, err := controllaPiano(piano, nil)
	if err != nil {
		return 2
	}
	padre, ok := apriPadre(uint32(pid))
	if !ok {
		return 2
	}
	hardenProcess() // come main: DLL solo da System32, cartelle vere di Windows (cartelleVere, per apriRadice)
	ev, _ := windows.WaitForSingleObject(padre, uint32(attesaChiusura/time.Millisecond))
	_ = windows.CloseHandle(padre)
	if ev != windows.WAIT_OBJECT_0 {
		return 3 // Tasso è ancora aperto: i file sarebbero in uso, non cancello niente
	}
	rimasti, alRiavvio := eseguiPianoTogli(v)
	if len(rimasti)+len(alRiavvio) > 0 {
		avvisaRimasti(lingua, rimasti, alRiavvio)
		codice = 4
	}
	// il disinstallatore lo apre questa copia, alla fine: quando compare nessun Tasso.exe della
	// cartella è ancora acceso (prima lo apriva il Tasso che si chiudeva, e trovava questa copia
	// ancora al lavoro). Il percorso lo cerco di nuovo, mai preso dalla riga di comando.
	if disinst {
		// fuori da Programmi apriDisinstallatoreSeServe lo fa aprire a Esplora file (senza diritti)
		if exe, _ := disinstallatoreEcosistema(); exe != "" {
			disinstAllaChiusura.Store(exe)
			apriDisinstallatoreSeServe()
		}
	}
	return codice
}

// apriPadre: la maniglia del Tasso che si sta chiudendo, solo se è proprio il processo che ha avviato
// questa copia e gira dallo stesso file. Un altro programma non può far partire la cancellazione.
func apriPadre(pid uint32) (windows.Handle, bool) {
	io, err := os.Executable()
	if err != nil || io == "" {
		return 0, false
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0, false
	}
	defer windows.CloseHandle(snap)
	mio := windows.GetCurrentProcessId()
	figlio := false
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		if pe.ProcessID == mio {
			figlio = pe.ParentProcessID == pid
			break
		}
	}
	if !figlio {
		return 0, false
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0, false
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) != nil ||
		!strings.EqualFold(filepath.Clean(windows.UTF16ToString(buf[:n])), filepath.Clean(io)) {
		_ = windows.CloseHandle(h)
		return 0, false
	}
	return h, true
}

// eseguiPianoTogli: cancella il piano (Tasso è già chiuso). La WebView2 e gli altri processi di Tasso
// escono qualche secondo dopo: riprovo per al massimo 30 secondi. rimasti: quello che resta;
// alRiavvio: quello che resta in Programmi e che Windows cancella al prossimo riavvio.
func eseguiPianoTogli(v pianoTogli) (rimasti, alRiavvio []string) {
	io, _ := os.Executable()
	sposta := io != "" && tocca(v, io) && exeSiSposta(io)
	spostato := false
	fine := time.Now().Add(30 * time.Second)
	var resto []string
	for {
		if sposta && !spostato {
			spostato = spostaFileTasso(io)
		}
		resto = resto[:0]
		for _, d := range v.intere {
			if !togliSicuro(d, true) {
				resto = append(resto, d)
			}
		}
		for _, f := range v.file {
			if strings.EqualFold(f, io) && !spostato {
				continue // il file da cui gira questa copia: non si cancella mentre gira (vedi sotto)
			}
			if !togliSicuro(f, false) {
				resto = append(resto, f)
			}
		}
		if len(resto) == 0 || time.Now().After(fine) {
			break
		}
		time.Sleep(time.Second)
	}
	for _, d := range v.seVuote {
		togliSeVuota(d)
	}
	for _, p := range resto {
		// in Programmi scrivono solo gli amministratori: lì Windows può cancellare al riavvio senza
		// rischi. Altrove no (una giunzione preparata da un altro programma porterebbe altrove).
		if dentroProgrammi(p) && alRiavvioWin(p) {
			alRiavvio = append(alRiavvio, p)
			continue
		}
		rimasti = append(rimasti, p)
	}
	dentroResto := false
	for _, p := range resto {
		dentroResto = dentroResto || dentroDi(io, p)
	}
	if sposta && !spostato && !dentroResto {
		// non si è potuto spostare: Windows lo cancella al riavvio lì dov'è (in Programmi; se sta in
		// una cartella rimasta, l'ha già messo in fila alRiavvioWin con lei)
		if alRiavvioWin(io) {
			alRiavvio = append(alRiavvio, io)
		} else {
			rimasti = append(rimasti, io)
		}
	}
	return rimasti, alRiavvio
}

// spostaFileTasso: il file da cui gira questa copia (in Programmi) esce dalla cartella di Tasso con
// un nome unico nella cartella Programmi (Windows permette di rinominare un programma aperto) e
// Windows lo cancella al prossimo riavvio. Così la cartella di Tasso si toglie subito per intero.
func spostaFileTasso(io string) bool {
	da, err := windows.UTF16PtrFromString(io)
	if err != nil {
		return false
	}
	pf := programFilesDir()
	for i := 0; i < 20; i++ {
		dst := filepath.Join(pf, fmt.Sprintf("tasso-togli-%d-%d.tmp", os.Getpid(), i))
		a, err := windows.UTF16PtrFromString(dst)
		if err != nil {
			return false
		}
		if windows.MoveFileEx(da, a, 0) != nil { // 0: mai sopra un file che c'è già
			continue
		}
		if alRiavvioWin(dst) {
			return true
		}
		// Windows non lo cancellerebbe mai: lo rimetto al suo posto (poi si riprova al riavvio lì)
		_ = windows.MoveFileEx(a, da, 0)
		return false
	}
	return false
}

// alRiavvioWin: Windows cancella p al prossimo riavvio (una cartella con tutto quello che c'è
// dentro: prima i file, poi le cartelle dalla più interna). Solo per percorsi in Programmi.
func alRiavvioWin(p string) bool {
	if !dentroProgrammi(p) {
		return false
	}
	var file, cartelle []string
	_ = filepath.WalkDir(p, func(q string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			cartelle = append(cartelle, q)
		} else {
			file = append(file, q) // anche un collegamento: si cancella lui, mai quello a cui porta
		}
		return nil
	})
	for i := len(cartelle) - 1; i >= 0; i-- {
		file = append(file, cartelle[i])
	}
	if len(file) == 0 {
		return false
	}
	ok := true
	for _, f := range file {
		u, err := windows.UTF16PtrFromString(f)
		if err != nil || windows.MoveFileEx(u, nil, windows.MOVEFILE_DELAY_UNTIL_REBOOT) != nil {
			ok = false
		}
	}
	return ok
}

// togliSicuro: toglie p (una cartella con tutto dentro, o un file) senza seguire giunzioni o
// collegamenti: la cartella sopra si apre e si controlla (apriRadice), p si apre partendo da lei.
// cartella=false: se p è una cartella vera non la tocco. true = p non c'è più.
func togliSicuro(p string, cartella bool) bool {
	padre, nome := filepath.Dir(p), filepath.Base(p)
	if !nomeValido(nome) {
		return false
	}
	hp, _, err := apriRadice(padre)
	if err != nil {
		return nonTrovato(err) // non c'è nemmeno la cartella sopra: p non c'è
	}
	defer windows.CloseHandle(hp)
	c := esisteSotto(hp, nome)
	if c < 0 {
		return true
	}
	if c == 2 && !cartella {
		return false
	}
	(&cancellatore{}).togli(hp, nome, padre, 0) // proteggi spento: sono i file di Tasso
	return esisteSotto(hp, nome) < 0
}

// esisteSotto: -1 non c'è (o sta per sparire), 1 file o collegamento, 2 cartella vera.
func esisteSotto(dir windows.Handle, nome string) int {
	h, err := apriSotto(dir, nome, windows.FILE_READ_ATTRIBUTES, 0)
	if err != nil {
		if nonTrovato(err) || err == windows.STATUS_DELETE_PENDING {
			return -1
		}
		return 1
	}
	defer windows.CloseHandle(h)
	var fi windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(h, &fi) != nil {
		return 1
	}
	if fi.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 && fi.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 {
		return 2
	}
	return 1
}

// togliSeVuota: toglie la cartella d solo se è vuota (Windows rifiuta di cancellare una cartella
// piena) e solo se è una cartella vera, mai una giunzione.
func togliSeVuota(d string) {
	padre, nome := filepath.Dir(d), filepath.Base(d)
	if !nomeValido(nome) {
		return
	}
	hp, _, err := apriRadice(padre)
	if err != nil {
		return
	}
	defer windows.CloseHandle(hp)
	acc := uint32(windows.DELETE | windows.FILE_READ_ATTRIBUTES)
	h, err := apriSotto(hp, nome, acc, windows.FILE_DIRECTORY_FILE)
	if err != nil {
		return
	}
	defer windows.CloseHandle(h)
	var fi windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(h, &fi) != nil || fi.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return
	}
	_ = cancellaAperto(h, fi.FileAttributes, acc)
}

// avvisaRimasti: Tasso è già chiuso, quindi quello che non si è potuto cancellare lo dico con una
// finestra di Windows (mai un "fatto" che non è vero).
func avvisaRimasti(lingua string, rimasti, alRiavvio []string) {
	tr := func(it, en string) string {
		if lingua == "it" {
			return it
		}
		if d := dizLingua(lingua); d != nil {
			if t := d.Go[it]; t != "" {
				return t
			}
			if t := d.UI[it]; t != "" {
				return t
			}
		}
		return en
	}
	var b strings.Builder
	b.WriteString(tr("Non sono riuscito a cancellare tutte le cose di Tasso.", "I couldn't delete all of Tasso's things."))
	if len(rimasti) > 0 {
		b.WriteString("\n\n" + tr("Sono rimaste qui (puoi cancellarle tu):", "They are still here (you can delete them yourself):") + "\n" + strings.Join(rimasti, "\n"))
	}
	if len(alRiavvio) > 0 {
		b.WriteString("\n\n" + tr("Queste le cancella Windows al prossimo riavvio del PC:", "Windows deletes these the next time the PC restarts:") + "\n" + strings.Join(alRiavvio, "\n"))
	}
	testo, _ := windows.UTF16PtrFromString(b.String())
	titolo, _ := windows.UTF16PtrFromString(tr("Togli Tasso dal PC", "Remove Tasso from this PC"))
	_, _ = windows.MessageBox(0, testo, titolo, windows.MB_OK|windows.MB_ICONWARNING|windows.MB_SETFOREGROUND|windows.MB_TOPMOST)
}

// fileTasso: i soli nomi di file che "Togli Tasso" cancella.
func fileTasso(n string) bool {
	switch strings.ToLower(n) {
	case "versione", "license", "chiave-traduzioni":
		return true
	}
	return reExeTasso.MatchString(n) || strings.EqualFold(n, "Tasso.exe.new") || strings.EqualFold(n, "Tasso.exe.old")
}

// sistema32: la vera cartella System32 (chiesta a Windows, non presa da SystemRoot dell'ambiente).
func sistema32() string {
	if d, err := windows.GetSystemDirectory(); err == nil && d != "" {
		return d
	}
	return `C:\Windows\System32`
}

// msgPianoRestaAttivo: fin331-17 (13), sezione "go" delle lingue.
const msgPianoRestaAttivo = "Il piano energetico \"Prestazioni elevate\" aggiunto da Tasso resta, perché è quello in uso: se vuoi, scegline un altro e toglilo in Pannello di controllo > Opzioni risparmio energia."

// pianoCreatoInUso: il piano "Prestazioni elevate" aggiunto da Tasso c'è ancora ed è quello attivo.
func pianoCreatoInUso() bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Tasso`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	g, _, err := k.GetStringValue("PianoCreato")
	k.Close()
	if err != nil || !snapGUID.MatchString(g) {
		return false
	}
	out, err := runHidden(filepath.Join(sistema32(), "powercfg.exe"), "/getactivescheme")
	return err == nil && strings.Contains(strings.ToLower(out), strings.ToLower(g))
}
