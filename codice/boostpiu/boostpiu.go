// Package boostpiu: le regole del Boost più potente (3.3.2) che non dipendono da Windows.
//
// Il Boost, oltre a quello che faceva già (modalità Gaming con piano energetico al massimo e Modalità
// Gioco di Windows, registrazione in background spenta, programmi di sincronizzazione chiusi), adesso:
//   - NON cambia più la priorità del gioco (giro 9, misura vera di Sergio con League of Legends: con la
//     priorità alta il gioco andava uguale o peggio). Le priorità alte messe da una versione di prima
//     (boost.json con "messa": Alta) si rimettono ancora come prima, così il ripristino resta uguale;
//   - mette a priorità "inferiore al normale" i programmi in sottofondo noti (sincronizzazione,
//     launcher, aggiornamenti), solo se erano a priorità normale e solo quelli della sessione dell'utente;
//   - toglie dalla memoria i pezzi non usati di quei programmi (EmptyWorkingSet, API ufficiale): non è
//     un'impostazione, i programmi si riprendono da soli quello che serve;
//   - mette in pausa l'indicizzazione della ricerca di Windows (servizio WSearch fermato, MAI il tipo di
//     avvio cambiato) e la riaccende allo spegnimento;
//   - risoluzione del timer a 1 ms solo dove serve davvero (Windows 10 prima della 2004: da lì in poi
//     vale solo per il programma che la chiede, cioè Tasso, e non aiuterebbe il gioco).
//
// Tutto quello che si cambia viene scritto in boost.json PRIMA di cambiarlo (Stato) e rimesso allo
// spegnimento del Boost, alla chiusura di Tasso e al riavvio di Tasso dopo un blocco. Le priorità
// valgono solo finché il processo è aperto (Windows non le ricorda): dopo un riavvio del PC non c'è
// niente da rimettere. Il processo si riconosce da numero + momento di avvio (i numeri si riusano).
//
// Gira anche su Linux: go test ./boostpiu/
package boostpiu

import (
	"path/filepath"
	"strings"
	"time"
)

// Classi di priorità di Windows (SetPriorityClass).
const (
	Inattiva   uint32 = 0x40   // IDLE_PRIORITY_CLASS
	Inferiore  uint32 = 0x4000 // BELOW_NORMAL_PRIORITY_CLASS
	Normale    uint32 = 0x20   // NORMAL_PRIORITY_CLASS
	Superiore  uint32 = 0x8000 // ABOVE_NORMAL_PRIORITY_CLASS
	Alta       uint32 = 0x80   // HIGH_PRIORITY_CLASS
	TempoReale uint32 = 0x100  // REALTIME_PRIORITY_CLASS: il Boost non la usa MAI
)

// MaxPriorita: quanti processi al massimo si ricordano (boost.json si può modificare a mano).
const MaxPriorita = 64

// Sottofondo: programmi (nome in minuscolo) che il Boost mette a priorità più bassa e a cui toglie
// la memoria non usata. Solo sincronizzazione, launcher quando non giochi da lì, aggiornamenti e
// widget: MAI chat vocali (Discord, Teams, Zoom: una chiamata in corso scatterebbe), musica, OBS,
// browser, Steam (dentro c'è Steam Input per i controller) e niente di Windows.
var Sottofondo = map[string]bool{
	// sincronizzazione
	"onedrive.exe": true, "dropbox.exe": true, "googledrivefs.exe": true, "icloudservices.exe": true,
	"iclouddrive.exe": true, "megasync.exe": true,
	// launcher e i loro pezzi web (il gioco gira lo stesso: il launcher serve solo all'avvio)
	"epicgameslauncher.exe": true, "epicwebhelper.exe": true, "eadesktop.exe": true, "battle.net.exe": true,
	"upc.exe": true, "ubisoftconnect.exe": true, "galaxyclient.exe": true, "galaxyclient helper.exe": true,
	// aggiornamenti
	"googleupdate.exe": true, "microsoftedgeupdate.exe": true, "adobearm.exe": true, "jusched.exe": true,
	// widget e telefono
	"widgets.exe": true, "phoneexperiencehost.exe": true,
}

// ServiziPausa: i soli servizi che il Boost può fermare per un po' (e riaccende sempre).
//   - WSearch (indicizzazione della ricerca): sì, fermarlo non cambia niente in modo permanente e
//     Windows lo riaccende comunque al riavvio (il tipo di avvio non si tocca).
//   - SysMain: NO, tiene in memoria i file dei programmi che usi: fermarlo fa caricare i giochi più piano.
//   - Windows Update: NO, metterlo in pausa vuol dire cambiare una tua impostazione, e fermarlo mentre
//     installa può rovinare un aggiornamento. La Modalità Gioco di Windows (accesa dalla modalità
//     Gaming) già rimanda installazioni e riavvii mentre giochi.
//   - DoSvc (Ottimizzazione recapito, 3.3.3 punto 93): sì, ma solo se Windows Update non sta lavorando.
//     È il servizio che SCARICA aggiornamenti e app dello Store: fermato, i download si mettono in pausa
//     e riprendono da dove erano quando il Boost si spegne (lo riaccendo sempre). Il servizio Windows
//     Update e le sue impostazioni non si toccano mai; il tipo di avvio nemmeno.
var ServiziPausa = []string{"WSearch", "DoSvc"}

// Priorita: un processo a cui il Boost ha cambiato la priorità.
type Priorita struct {
	Pid    uint32 `json:"pid"`
	Creato uint64 `json:"creato"` // momento di avvio del processo (FILETIME): i numeri dei processi si riusano
	Exe    string `json:"exe"`    // nome del programma (solo per i messaggi e i controlli)
	Prima  uint32 `json:"prima"`  // priorità di prima (sempre Normale: il Boost cambia solo quelle)
	Messa  uint32 `json:"messa"`  // priorità messa dal Boost (Inferiore; Alta solo nei boost.json di prima del giro 9)
}

// Stato: quello che il Boost più potente ha cambiato e deve rimettere (in boost.json, campo "piu").
type Stato struct {
	Priorita []Priorita `json:"priorita,omitempty"`
	Servizi  []string   `json:"servizi,omitempty"` // servizi fermati dal Boost, da riaccendere
}

// Vuoto: niente da rimettere.
func (s *Stato) Vuoto() bool { return s == nil || (len(s.Priorita) == 0 && len(s.Servizi) == 0) }

// Alte / Basse: quante priorità alte (solo boost.json di prima del giro 9) e basse (programmi in
// sottofondo) sono ancora messe.
func (s *Stato) Alte() int  { return s.conta(Alta) }
func (s *Stato) Basse() int { return s.conta(Inferiore) }

func (s *Stato) conta(c uint32) int {
	if s == nil {
		return 0
	}
	n := 0
	for _, p := range s.Priorita {
		if p.Messa == c {
			n++
		}
	}
	return n
}

// nomeExe: un nome di programma semplice ("gioco.exe"), senza cartelle.
func nomeExe(s string) bool {
	return len(s) > 4 && len(s) < 100 && strings.HasSuffix(strings.ToLower(s), ".exe") && !strings.ContainsAny(s, `\/:*?"<>|`)
}

// servizioAmmesso: il nome è in ServiziPausa (senza badare a maiuscole e minuscole).
func servizioAmmesso(n string) (string, bool) {
	for _, s := range ServiziPausa {
		if strings.EqualFold(s, n) {
			return s, true
		}
	}
	return "", false
}

// Pulisci: lo stato letto da boost.json (che si può modificare senza essere amministratore) con solo
// valori ammessi: priorità di prima Normale, messa Alta o Inferiore, processi validi, niente doppioni,
// solo i servizi di ServiziPausa. nil se non resta niente.
func Pulisci(s *Stato) *Stato {
	if s == nil {
		return nil
	}
	out := &Stato{}
	for _, p := range s.Priorita {
		if len(out.Priorita) >= MaxPriorita {
			break
		}
		if p.Pid == 0 || p.Creato == 0 || !nomeExe(p.Exe) || p.Prima != Normale || (p.Messa != Alta && p.Messa != Inferiore) {
			continue
		}
		if Trova(out.Priorita, p.Pid, p.Creato) >= 0 {
			continue
		}
		out.Priorita = append(out.Priorita, p)
	}
	for _, n := range s.Servizi {
		if v, ok := servizioAmmesso(n); ok && !contiene(out.Servizi, v) {
			out.Servizi = append(out.Servizi, v)
		}
	}
	if out.Vuoto() {
		return nil
	}
	return out
}

func contiene(l []string, v string) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}

// Trova: la posizione del processo (numero + momento di avvio) nell'elenco, -1 se non c'è.
func Trova(l []Priorita, pid uint32, creato uint64) int {
	for i, p := range l {
		if p.Pid == pid && p.Creato == creato {
			return i
		}
	}
	return -1
}

// Aggiungi: l'elenco con p in più (se non c'era già e c'è posto). false = non aggiunto.
func Aggiungi(l []Priorita, p Priorita) ([]Priorita, bool) {
	if Trova(l, p.Pid, p.Creato) >= 0 || len(l) >= MaxPriorita {
		return l, false
	}
	return append(l, p), true
}

// Togli: l'elenco senza il processo (numero + momento di avvio).
func Togli(l []Priorita, pid uint32, creato uint64) []Priorita {
	var out []Priorita
	for _, p := range l {
		if p.Pid != pid || p.Creato != creato {
			out = append(out, p)
		}
	}
	return out
}

// DaAbbassare: il programma va messo a priorità più bassa? Solo se è nell'elenco Sottofondo, è della
// sessione dell'utente, è a priorità normale (una priorità scelta da te o dal programma resta) e non è
// il gioco aperto.
func DaAbbassare(exe string, classe uint32, sessioneMia bool, gioco string) bool {
	e := strings.ToLower(filepath.Base(strings.ReplaceAll(exe, `\`, "/")))
	if !Sottofondo[e] || !sessioneMia || classe != Normale {
		return false
	}
	g := strings.ToLower(strings.TrimSpace(gioco))
	return g == "" || (e != g && e != g+".exe")
}

// DaSvuotare: al programma si può togliere la memoria non usata (EmptyWorkingSet)? Stesso elenco,
// solo nella sessione dell'utente, mai il gioco.
func DaSvuotare(exe string, sessioneMia bool, gioco string) bool {
	return DaAbbassare(exe, Normale, sessioneMia, gioco)
}

// DaRimettere: la priorità si rimette solo se è ancora lo stesso processo (stesso momento di avvio)
// e ha ancora la priorità messa dal Boost (se l'hai cambiata tu nel frattempo, resta la tua).
func DaRimettere(p Priorita, creatoOra uint64, classeOra uint32) bool {
	return p.Creato != 0 && creatoOra == p.Creato && classeOra == p.Messa && p.Prima == Normale
}

// Tipo di avvio dei servizi (valore Start nel registro).
const (
	AvvioAutomatico  uint32 = 2
	AvvioManuale     uint32 = 3
	AvvioDisattivato uint32 = 4
)

// ServizioDaFermare: il Boost ferma il servizio solo se è fra quelli ammessi, sta girando e parte da
// solo con Windows (automatico). Disattivato o manuale = scelta tua o di Windows: non lo tocco.
func ServizioDaFermare(nome string, inEsecuzione bool, avvio uint32) bool {
	_, ok := servizioAmmesso(nome)
	return ok && inEsecuzione && avvio == AvvioAutomatico
}

// ServizioDaRiaccendere: allo spegnimento del Boost il servizio fermato dal Boost si riaccende, se è
// ancora fermo e nel frattempo non l'hai disattivato tu.
func ServizioDaRiaccendere(nome string, fermo bool, avvio uint32) bool {
	_, ok := servizioAmmesso(nome)
	return ok && fermo && avvio != AvvioDisattivato
}

// Stati di un servizio di Windows (SERVICE_STATUS.CurrentState).
const (
	StatoFermo     uint32 = 1 // SERVICE_STOPPED
	StatoInAvvio   uint32 = 2 // SERVICE_START_PENDING
	StatoInArresto uint32 = 3 // SERVICE_STOP_PENDING
	StatoAcceso    uint32 = 4 // SERVICE_RUNNING
)

// AttesaArresto: allo spegnimento del Boost, quanto aspettare un servizio che si sta ancora fermando
// prima di riaccenderlo (l'indicizzatore a volte ci mette parecchio).
const AttesaArresto = 15 * time.Second

// AzioneServizio: cosa fare allo spegnimento del Boost con un servizio fermato dal Boost.
type AzioneServizio int

const (
	ServizioFatto   AzioneServizio = iota // niente da fare: acceso, in avvio, disattivato da te o non ammesso
	ServizioAvvia                         // fermo: va riacceso
	ServizioAspetta                       // si sta ancora fermando: aspetta e riprova (resta in boost.json)
)

// AzioneRiaccendi (giro 2, N-02): prima un servizio "in arresto" veniva saltato e tolto da boost.json;
// pochi secondi dopo si fermava davvero e restava spento fino al riavvio. Adesso si aspetta.
func AzioneRiaccendi(nome string, stato, avvio uint32) AzioneServizio {
	if _, ok := servizioAmmesso(nome); !ok || avvio == AvvioDisattivato {
		return ServizioFatto
	}
	switch stato {
	case StatoFermo:
		return ServizioAvvia
	case StatoInArresto:
		return ServizioAspetta
	}
	return ServizioFatto
}

// TimerUtile: la risoluzione del timer a 1 ms (timeBeginPeriod) cambia qualcosa per il gioco solo su
// Windows 10 prima della versione 2004 (build 19041). Da lì in poi vale solo per il programma che la
// chiede (Tasso): accenderla consumerebbe batteria senza aiutare il gioco.
func TimerUtile(build int) bool { return build > 0 && build < 19041 }

// ProvaPrima: com'era il Boost prima del "Test Boost" (giro 2, N-01).
type ProvaPrima struct {
	Mano    bool // acceso a mano
	Partita bool // acceso dal Boost automatico per la partita in corso
}

// ProvaFermo (giro 11, G11-01): perché il Test Boost è stato fermato da fuori mentre girava.
type ProvaFermo int

const (
	ProvaLibera       ProvaFermo = iota // nessuno l'ha fermato
	FermoRimettiTutto                   // "Rimetti tutto com'era" (spegne il Boost)
	FermoTogliTasso                     // Togli Tasso (spegne il Boost)
	FermoUfficio                        // passaggio alla modalità Ufficio (spegne il Boost)
	FermoSpento                         // Tasso spento (il Boost non si può accendere)
)

// MsgProvaFermo: la frase del test annullato da fuori ("" = ProvaLibera). Dice cosa è successo e
// come resta il Boost: il test non lo riaccende mai.
func MsgProvaFermo(f ProvaFermo) string {
	switch f {
	case FermoRimettiTutto:
		return "Test annullato: hai rimesso tutto com'era. Il Boost resta spento."
	case FermoTogliTasso:
		return "Test annullato: stai togliendo Tasso. Il Boost resta spento."
	case FermoUfficio:
		return "Test annullato: sei passato alla modalità Ufficio. Il Boost resta spento."
	case FermoSpento:
		return "Test annullato: hai spento Tasso. Il test non riaccende il Boost: riaccendi Tasso per rifarlo."
	}
	return ""
}

// ProvaPuoAccendere (giro 11, G11-01): il Test Boost può accendere il Boost solo se nessuno l'ha fermato,
// Tasso è acceso (paused=false), è in Gaming (ufficio=false) e nessuno ha toccato il Boost.
func ProvaPuoAccendere(f ProvaFermo, paused, ufficio, toccata bool) bool {
	return f == ProvaLibera && !paused && !ufficio && !toccata
}

// ProvaRimetti: il Test Boost si è annullato. Cosa fare con il Boost a mano (accesoOra = acceso
// adesso) per tornare a com'era prima del test: accendi = riaccenderlo (era acceso a mano e il test
// l'ha spento); spegni = spegnerlo (l'ha acceso il test). Il Boost automatico non si spegne mai nel
// test: riprende da solo quando Tasso smette di saltare la partita.
// Giro 11 (G11-01): se durante il test qualcuno ha toccato il Boost (toccata) o ha fermato il test
// (fermo), il test NON lo riaccende mai. "Rimetti tutto com'era", Togli Tasso e Ufficio vogliono il Boost
// spento: se è ancora acceso (l'ha acceso il test in quel momento) si spegne. Tasso spento: si spegne
// solo il Boost acceso dal test. Toccato da altri (senza fermo): si lascia com'è stato lasciato.
func ProvaRimetti(p ProvaPrima, accesoOra, toccata bool, fermo ProvaFermo) (accendi, spegni bool) {
	switch {
	case fermo == FermoRimettiTutto || fermo == FermoTogliTasso || fermo == FermoUfficio:
		return false, accesoOra
	case toccata:
		return false, false
	case fermo == FermoSpento:
		return false, accesoOra && !p.Mano
	case p.Mano:
		return !accesoOra, false
	}
	return false, accesoOra
}

// Giro 10 (G10-04): mentre il Test Boost misura, i pulsanti Boost e "Rimetti com'era" (finestra, isola,
// menu dell'icona, telefono) non toccano il Boost: la misura SENZA diventerebbe CON (e il test, annullato,
// spegnerebbe il Boost acceso da te), o la misura CON diventerebbe SENZA (confronto falso).
const (
	MsgProvaInCorso = "Aspetta: sto facendo il Test Boost. Riprova quando ha finito."
	MsgProvaToccata = "Test annullato: durante il test il Boost è stato acceso o spento. Rifai il test senza toccare il Boost."
)

// ProvaBlocca: la frase per chi vuole accendere o spegnere il Boost mentre il Test Boost è in corso
// ("" = libero, si può).
func ProvaBlocca(inCorso bool) string {
	if inCorso {
		return MsgProvaInCorso
	}
	return ""
}

// ProvaToccata: dopo una misura del Test Boost, il Boost è com'era deciso? Durante la misura SENZA
// (con=false) deve essere spento (né a mano né dal Boost automatico); durante quella CON acceso a mano
// (l'ha acceso il test). true = qualcosa l'ha cambiato (per esempio "Rimetti tutto com'era" o il passaggio
// a Ufficio): il confronto non vale e il test si annulla.
func ProvaToccata(con, mano, partita bool) bool {
	if con {
		return !mano
	}
	return mano || partita
}
