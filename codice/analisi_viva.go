// "Da liberare" e Salute del PC dal vivo: l'analisi (la stessa del pulsante e dell'avvio) si rifà da
// sola ogni minuto e mezzo mentre guardi Tasso o l'isola aperta, così se si accumulano altri MB il
// numero sale da solo, in Tasso e nell'isola. Quando nessuno guarda (Tasso nascosto vicino
// all'orologio, isola chiusa o nascosta) non gira niente: niente PowerShell nascosti ogni tanto, che
// agli antivirus sembrano sospetti. Appena riapri Tasso o l'isola, se l'ultima analisi ha più di
// 10 minuti si rifà subito. Mai durante una partita, il Boost, una pulizia o Ottimizza tutto: lì il
// disco serve ad altro (il numero si rifà subito dopo).
//
// Tasso partito ridotto a icona (avvio con Windows, attività pianificate): le letture che la pagina
// chiede all'apertura (analisi, hardware, salute, programmi all'avvio) aspettano che tu apra la
// finestra. All'accensione del PC non parte nessun PowerShell da solo: l'isola aperta passandoci
// sopra col mouse non conta, solo la finestra vista o l'isola aperta con un clic o con Ctrl+Alt+B.

package main

import (
	"sync"
	"sync/atomic"
	"time"
)

const (
	analisiOgni     = 90 * time.Second
	saluteOgni      = 10 * time.Minute // la Salute del PC pesa di più: ogni 10 minuti
	riapertoOltre   = 10 * time.Minute // riaperto Tasso o l'isola: si rifà subito se è più vecchia
	giroAppenaFatto = time.Minute      // un giro appena chiesto dalla pagina: non ne parte un altro
)

// saluteAvviata: quando è partita l'ultima Salute del PC (UnixNano), da chiunque chiesta.
var saluteAvviata atomic.Int64

// avvioNascosto: Tasso è partito ridotto a icona e la finestra non si è ancora vista.
var avvioNascosto atomic.Bool

// primaConfig: è aperta la prima configurazione ("Come userai questo PC?"). Finché non premi
// Continua non parte nessuna lettura (analisi, hardware, salute, programmi all'avvio, energia): un
// programma appena scaricato che lancia subito PowerShell nascosti è quello che gli antivirus
// guardano di più. Le letture chieste nel frattempo partono dopo la scelta (finePrimaConfig).
var primaConfig atomic.Bool

// finePrimaConfig: scelta fatta (setProfile/setLook). Se la finestra si vede, le letture rimandate
// partono adesso.
func finePrimaConfig() {
	if !primaConfig.Swap(false) {
		return
	}
	startDock() // l'isola, rimandata durante la prima apertura (main.go); due chiamate non fanno danni
	if !avvioNascosto.Load() {
		eseguiRimandate()
	}
}

var (
	rimandateMu sync.Mutex
	rimandate   = map[string]func(){}
)

// quandoSiVede: f subito, o (Tasso partito ridotto a icona e finestra mai aperta) appena apri la
// finestra. Una sola volta per nome: la stessa lettura chiesta due volte si fa una volta.
// true = rimandata.
func quandoSiVede(nome string, f func()) bool {
	if avvioNascosto.Load() && tassoVisibile() {
		eseguiRimandate() // la finestra si vede già (aperta un attimo fa): niente da aspettare
	}
	if avvioNascosto.Load() || primaConfig.Load() {
		rimandateMu.Lock()
		if avvioNascosto.Load() || primaConfig.Load() {
			rimandate[nome] = f
			rimandateMu.Unlock()
			return true
		}
		rimandateMu.Unlock()
	}
	f()
	return false
}

// eseguiRimandate: la finestra si vede per la prima volta: le letture rimandate partono adesso.
func eseguiRimandate() {
	rimandateMu.Lock()
	avvioNascosto.Store(false)
	if primaConfig.Load() { // la finestra si vede, ma è la prima configurazione: dopo Continua
		rimandateMu.Unlock()
		return
	}
	l := rimandate
	rimandate = map[string]func(){}
	rimandateMu.Unlock()
	if len(l) == 0 {
		return
	}
	// Una alla volta, a un secondo e mezzo l'una dall'altra (come la pagina a un'apertura normale),
	// non quattro PowerShell nello stesso istante: prima quello che si vede in Home.
	go func() {
		defer guard("letture rimandate")
		n := 0
		for _, nome := range []string{"analisi", "hardware", "salute", "startup"} {
			if f, ok := l[nome]; ok {
				delete(l, nome)
				if n > 0 {
					time.Sleep(1500 * time.Millisecond)
				}
				f()
				n++
			}
		}
		for _, f := range l {
			f()
		}
	}()
}

func startAnalisiViva() {
	go func() {
		defer guard("analisi viva")
		var ultima, salute time.Time
		guardava := false
		inizio := time.Now()
		for {
			time.Sleep(3 * time.Second)
			finestra := tassoVisibile()
			if finestra && avvioNascosto.Load() {
				eseguiRimandate()
			}
			// l'isola conta solo se aperta apposta (clic, Ctrl+Alt+B, clic dentro): passarci sopra col
			// mouse per 0,2 s non fa partire nessun PowerShell (squadra 6), nemmeno dopo l'avvio con --min
			// 3.3.1 (fin331-07 B2): Tasso conta solo se è davanti, non aperto dietro al browser o a un gioco
			guarda := tassoDavanti() || dockApertaApposta()
			appena := guarda && !guardava
			guardava = guarda
			if time.Since(inizio) < 30*time.Second {
				continue // all'apertura le letture le chiede la pagina: niente doppioni su un PC lento
			}
			if !guarda || primaConfig.Load() {
				continue // nessuno guarda il numero (o è la prima configurazione): niente analisi
			}
			if appena && !ultima.IsZero() && time.Since(ultima) < riapertoOltre {
				ultima = time.Now() // riaperto da poco: il numero di prima vale ancora
			}
			// P31: a batteria l'analisi ogni 5 minuti e la Salute ogni 30 (prima 90 s e 10 min anche a batteria)
			ogniAnalisi, ogniSalute := analisiOgni, saluteOgni
			if onBattery() {
				ogniAnalisi, ogniSalute = 5*time.Minute, 30*time.Minute
			}
			if time.Since(ultima) < ogniAnalisi {
				continue
			}
			// primoPianoSchermoIntero: anche i giochi non riconosciuti (emulatori, Minecraft Java…) a
			// schermo intero contano come partita (3.3.1, fin331-07 B2)
			if gamePid.Load() != 0 || isRunning() || ottInCorso.Load() || primoPianoSchermoIntero() {
				continue
			}
			if on, _ := boostInfo()["on"].(bool); on {
				continue
			}
			ultima = time.Now()
			// la pagina l'ha appena chiesta (apertura, finestra davanti, dopo una pulizia): basta quella
			if !letturaAnalisi.recente(giroAppenaFatto) {
				analyze(false)
			}
			if time.Since(salute) >= ogniSalute {
				salute = time.Now()
				if time.Since(time.Unix(0, saluteAvviata.Load())) >= giroAppenaFatto {
					async("health", healthCheck)
				}
			}
		}
	}()
}

// daLiberareOra: quanto toglierebbe adesso la pulizia del livello dato (1 Classica … 5 Eccezionale)
// secondo l'ultima analisi: la somma delle categorie misurate che quel livello pulisce davvero
// (come daLiberare() in ui/index.html, che usa il livello consigliato). Così il numero accanto al
// tasto Pulisci dell'isola è quello che il suo livello libera. -1 = analisi non ancora arrivata
// o l'ultima non riuscita.
func daLiberareOra(livello int) float64 {
	letturaAnalisi.mu.Lock()
	d, ok := letturaAnalisi.dati, letturaAnalisi.riuscita
	letturaAnalisi.mu.Unlock()
	if d == nil || !ok {
		return -1 // l'ultima analisi è fallita: come Tasso, "—" e non il numero di prima
	}
	cat, ok := d["cat"].(map[string]interface{})
	if !ok {
		if j, ok := d["junk"].(float64); ok {
			return j
		}
		return -1
	}
	ufficio := officeMode()
	t := 0.0
	for _, s := range allSteps {
		if s.Level <= 0 || s.Level > livello || (ufficio && s.ID == "game_cache") {
			continue
		}
		if f, ok := cat[s.ID].(float64); ok && f > 0 {
			t += f
		}
	}
	return t
}
