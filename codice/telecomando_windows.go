//go:build windows

package main

// Tasso Telecomando (Sergio, 9/12): dal telefono, sulla rete Wi-Fi di casa e senza installare app,
// si vede lo schermo del PC dal vivo, lo si tocca come un touchscreen (per esempio "Accetta" quando
// League of Legends trova la partita) e si premono i pulsanti di Tasso.
//
// Regole:
//   - SPENTO di base: si accende solo dall'interruttore nella pagina "Telecomando" di Tasso
//     (file "acceso" nella cartella protetta). Un aggiornamento non lo accende mai: dopo il primo
//     avvio con la cartella protetta riparte spento, senza telefoni (sorpresa S-02).
//   - Ascolta solo sull'indirizzo della rete privata di casa (mai 0.0.0.0, mai Internet).
//   - Il codice QR contiene l'indirizzo con una chiave segreta lunga (crypto/rand). Senza la chiave
//     giusta: 403; troppi tentativi sbagliati: fuori per 10 minuti. "Scollega tutti" cambia la
//     chiave. La chiave sta su disco solo protetta con Windows (DPAPI), come i token di Discord.
//   - 3.3.2: la chiave del QR serve solo a collegarsi: ogni telefono riceve una chiave sua (vedi
//     telecomando/dispositivi.go). L'elenco dei dispositivi (impronte delle chiavi, nomi, ultimo
//     accesso, chiavi revocate con "Stacca") sta su disco protetto con DPAPI (telecomando.dispositivi).
//   - Quando un telefono si collega, Tasso lo dice (isola o vicino all'orologio) e nella pagina
//     si vede chi è collegato, con il tasto per staccarlo.
//   - Tutto dentro Tasso.exe: niente PowerShell, niente programmi esterni, niente regole del
//     firewall cambiate (se Windows chiede il permesso per la rete, lo chiede a te).
//
// La parte che non dipende da Windows (server, chiave, limiti, conti) è in telecomando/ con i test;
// il codice QR è in qr/; la cattura dello schermo in telecomando_cattura_windows.go e i clic in
// telecomando_input_windows.go.

import (
	_ "embed"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	webview2 "github.com/jchv/go-webview2"

	"tasso/aiutoamico"
	"tasso/dock"
	"tasso/icotema"
	"tasso/ottimizza"
	"tasso/qr"
	"tasso/telecomando"
)

//go:embed ui/telecomando.html
var telPaginaHTML []byte

// 3.3.2: icona per "Aggiungi alla schermata Home" del telefono (manifest del telecomando)
//
//go:embed assets/tasso.png
var telIconaPNG []byte

// GRAFICA 3.3.3 (P54): l'icona ufficiale anche a 192 px e "maskable" (fondo pieno) per la schermata Home del telefono
//
//go:embed assets/tasso-192.png
var telIcona192 []byte

//go:embed assets/tasso-maskable.png
var telIconaPiena []byte

// porte provate in ordine: la prima di solito è libera, così l'indirizzo resta lo stesso
var telPorte = []int{47474, 47475, 47476, 47477, 47478, 47479}

var tel struct {
	mu     sync.Mutex
	srv    *telecomando.Server
	ip     string
	errore string // perché non è partito ("" = tutto bene)
	ferma  chan struct{}
	// B-05: chiave del QR in uso che non si è riusciti a salvare (si riprova ogni 10 s)
	chiaveDaSalvare string
	// 3.3.3 (T1-N12): l'ultima rete e l'ultimo motivo scritti nel registro (una volta sola)
	ultimaRete, ultimoMotivo string
}

func init() {
	// veloci e senza lucchetti lunghi: non aspettano in coda dietro altri lavori della finestra
	for _, n := range []string{"goTelInfo", "goTelAccendi", "goTelScollegaTutti", "goTelStacca", "goTelTogli", "goTelVisibile"} {
		webview2.Subito[n] = true
	}
}

func bindTelecomando(w webview2.WebView) {
	_ = w.Bind("goTelInfo", func() map[string]interface{} { return telInfo() })
	_ = w.Bind("goTelAccendi", func(on bool) map[string]interface{} { return telImposta(on) })
	_ = w.Bind("goTelScollegaTutti", func() map[string]interface{} {
		msg := telScollegaTutti()
		m := telInfo()
		if msg != "" {
			m["msg"] = trGo(msg)
		}
		return m
	})
	_ = w.Bind("goTelStacca", func(id string) map[string]interface{} {
		msg := telStacca(id)
		m := telInfo()
		if msg != "" {
			m["msg"] = trGo(msg)
		}
		return m
	})
	// 3.3.2: toglie dall'elenco un telefono già staccato (la sua chiave resta senza valore)
	_ = w.Bind("goTelTogli", func(id string) map[string]interface{} {
		msg := telTogli(id)
		m := telInfo()
		if msg != "" {
			m["msg"] = trGo(msg)
		}
		return m
	})
	// 3.3.2 (controllo): la pagina Telecomando si vede (ripetuto ogni 15 s) o è nascosta. Il codice a
	// 6 cifre esiste e vale solo mentre si vede.
	_ = w.Bind("goTelVisibile", func(on bool) map[string]interface{} {
		tel.mu.Lock()
		srv := tel.srv
		tel.mu.Unlock()
		vista := on && tassoVisibile()
		if vista {
			telPaginaTelV.Store(time.Now().UnixNano()) // P17: la pagina si vede, il telefono non la comanda
		} else {
			telPaginaTelV.Store(0)
		}
		if srv != nil {
			srv.CodiceVisibile(vista) // finestra a icona o nascosta vicino all'orologio: non si vede
		}
		return telInfo()
	})
}

// telRegistro: una riga in logs\telecomando.txt (piccolo: oltre i 64 KB si gira come avvio.txt).
func telRegistro(s string) {
	p := filepath.Join(appDir, "logs", "telecomando.txt")
	giraRegistroBreve(p)
	f, err := apriLogApp(p, os.O_WRONLY|os.O_CREATE|os.O_APPEND)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = fmt.Fprintf(f, "%s  %s\r\n", time.Now().Format("02/01 15:04:05"), telSenzaIndirizzi(s))
}

// 3.3.3 (C3A-N12-G): nel registro niente indirizzi completi (dei telefoni e del PC): resta solo
// l'ultimo numero ("…23"), che basta a capire quale telefono è; e niente nome utente.
var reTelIPv4 = regexp.MustCompile(`\b(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})\b`)

func telSenzaIndirizzi(s string) string {
	return reTelIPv4.ReplaceAllString(senzaDatiUtente(s), "…$4")
}

// ---------------------------------------------------------------- chiave segreta
// (chiave, elenco e interruttore: telecomando_deposito_windows.go, collaudo 3.3.2 B-01)

// telNuovoServer: il server con la chiave del QR e l'elenco dei dispositivi salvati. Errore (e
// niente server) se la chiave non si legge né si salva (B-05) o se mancano i permessi.
func telNuovoServer() (*telecomando.Server, error) {
	if err := telMigraSeServe(); err != nil {
		return nil, err
	}
	k, err := telChiave()
	if err != nil {
		return nil, err
	}
	s := telecomando.Nuovo(telOspite(), k)
	s.CaricaElenco(telLeggiElenco())
	// C3B-N4: il QR salvato non vale finché la pagina Telecomando non si vede: allora ne nasce uno nuovo
	// (una foto vecchia del QR non apre niente)
	s.QRScaduto()
	return s, nil
}

// telSalvaChiaveQR (C3B-N4): la chiave nuova del QR (dopo un collegamento o alla riapertura della
// pagina), protetta come sempre. Se non si salva, al prossimo avvio il QR del disco vale come scaduto.
func telSalvaChiaveQR(k string) error {
	p := protectString(k)
	if p == "" {
		return os.ErrInvalid // DPAPI non funziona (solo per il registro)
	}
	return telDepScrivi(telDepChiave, []byte(p))
}

// T1-N2: il telefono mostra "Il mio PC" (o la sua isola aperta) da meno di 6 secondi. Lo devono usare
// i lettori di FPS e scheda video (dockFpsServe, gpuWatched: lotto D) per accendersi anche senza isola.
var telDatiAt atomic.Int64

func telGuarda() {
	telDatiAt.Store(time.Now().UnixNano())
	liveFpsGiro()
}

func telGuardaDati() bool {
	at := telDatiAt.Load()
	return at != 0 && time.Since(time.Unix(0, at)) < 6*time.Second
}

// telErrore: il codice d'errore per la pagina ("admin" senza permessi, "salva" se i dati non si
// salvano).
func telErrore(err error) string {
	if errors.Is(err, errTelAdmin) {
		return "admin"
	}
	return "salva"
}

// ---------------------------------------------------------------- accensione

// startTelecomando: all'apertura di Tasso, solo se l'utente l'aveva acceso lui.
func startTelecomando() {
	if scheduledRun.Load() {
		return // pulizia programmata: un altro Tasso, niente telecomando
	}
	// B-01: si accende solo se l'interruttore salvato nella cartella protetta lo dice (settings.json
	// non basta più); il primo avvio (spento, elenco vuoto, chiave nuova: sorpresa S-02) si fa qui, una volta sola
	on := false
	if elevato() {
		err := telMigraSeServe()
		if err != nil {
			telRegistro("primo avvio nella cartella protetta non riuscito: " + err.Error())
		}
		if telOccupato(err) { // 3.3.5: un antivirus tiene un file: riprovo finché si libera (al massimo 10 minuti)
			go func() {
				defer guard("telecomando:riprova")
				for i := 0; i < 60; i++ {
					time.Sleep(10 * time.Second)
					if err := telMigraSeServe(); telOccupato(err) {
						continue
					}
					if telAccesoSalvato() {
						telAccendi()
					}
					emitRaw("onTel", telInfo())
					return
				}
			}()
			return
		}
		on = telAccesoSalvato()
	}
	if on {
		go func() {
			defer guard("telecomando:avvio")
			telAccendi()
			emitRaw("onTel", telInfo()) // la pagina può essere già aperta (Tasso della pulizia programmata)
		}()
	}
}

// stopTelecomando: Tasso si chiude.
func stopTelecomando() {
	telSpegni()
}

// telImposta: l'interruttore della pagina. Salva la scelta e accende o spegne.
func telImposta(on bool) map[string]interface{} {
	// B-01: l'interruttore vero sta nella cartella protetta (solo amministratori)
	if !elevato() {
		m := telInfo()
		m["errore"] = "admin"
		return m
	}
	err := telMigraSeServe()
	if err == nil {
		v := "0"
		if on {
			v = "1"
		}
		err = telDepScrivi(telDepAcceso, []byte(v))
	}
	if err != nil {
		telRegistro("interruttore non salvato: " + err.Error())
		if on {
			m := telInfo()
			m["msg"] = trGo(msgSalvaImpossibile)
			return m
		}
		// spegnere si spegne comunque (adesso); al riavvio potrebbe riaccendersi: lo dice il messaggio
	}
	updateSettings(func(s *Settings) { s.TelecomandoOn = on }) // solo per chi legge settings.json
	if err != nil {
		telSpegni()
		m := telInfo()
		m["msg"] = trGo(msgSalvaImpossibile)
		return m
	}
	if on {
		_ = telDepTogli(telDepRicollega) // sorpresa S-02: riacceso, l'avviso dell'aggiornamento non serve più
		telAccendi()
	} else {
		telSpegni()
	}
	return telInfo()
}

// telScegliIP: l'indirizzo della rete di casa su cui ascoltare.
func telScegliIP() net.IP {
	return telecomando.ScegliIP(telecomando.Candidati(), telecomando.IPDiUscita())
}

func telOspite() telecomando.Ospite {
	return telecomando.Ospite{
		Pagina: telPagina,
		Stato:  telStato,
		Azione: telAzione,
		Tocco: func(t telecomando.Tocco) error {
			if err := telTocco(t); err != nil {
				return errors.New(trGo(err.Error()))
			}
			return nil
		},
		Cattura:   telCattura,
		Collegato: telCollegato,
		Cambiato:  func() { emitRaw("onTel", telInfo()) },
		Registro:  telRegistro,
		Traduci:   trGo,
		Riposo:    telCatturaChiudi, // nessuno guarda: la scheda video torna libera
		Icona:     telIconaPNG,
		Icone:     map[string][]byte{"/icona-192.png": telIcona192, "/icona-maskable.png": telIconaPiena},
		Media:     telMedia,
		Salva:     telSalvaElenco,
		Schermi:   telMonitor, // 3.3.2: scelta dello schermo (PC con più schermi)
		// 3.3.3
		SalvaChiave: telSalvaChiaveQR,
		Guarda:      telGuarda,
	}
}

func telAccendi() {
	tel.mu.Lock()
	defer tel.mu.Unlock()
	if tel.srv != nil && tel.srv.Indirizzo() != "" {
		return
	}
	ip := telScegliIP()
	if ip == nil {
		tel.errore = "rete"
		telRegistro("nessuna rete di casa: non accendo")
	} else if telPubblica(ip) {
		// P15 (C3A-N8): su una rete "Pubblica" (bar, hotel) il telecomando non ascolta proprio
		tel.errore = "pubblica"
		telRegistro("rete pubblica: non accendo")
	} else {
		if tel.srv == nil {
			if s, err := telNuovoServer(); err != nil {
				tel.errore = telErrore(err)
				telRegistro("non accendo: " + err.Error())
			} else {
				tel.srv = s
				tel.chiaveDaSalvare = "" // 3.3.3: il server nuovo ha la chiave letta dal disco: quella vecchia non si salva più
			}
		}
		if tel.srv == nil {
			// errore già scritto: niente server finché non si risolve (B-05)
		} else if err := tel.srv.Avvia(ip, telPorte); err != nil {
			tel.errore = "porta"
			tel.ultimoMotivo = "porta: " + err.Error()
			telRegistro("non riesco ad ascoltare su " + ip.String() + ": " + err.Error())
		} else {
			tel.errore = ""
			tel.ip = ip.String()
		}
	}
	if ip != nil {
		tel.ultimaRete = ip.String()
	}
	if tel.ferma == nil {
		tel.ferma = make(chan struct{})
		go telGuardaRete(tel.ferma)
	}
}

func telSpegni() {
	tel.mu.Lock()
	srv := tel.srv
	tel.srv, tel.ip, tel.errore = nil, "", ""
	tel.chiaveDaSalvare = "" // 3.3.3: era la chiave del server spento: non va salvata sopra quella di un server nuovo
	if tel.ferma != nil {
		close(tel.ferma)
		tel.ferma = nil
	}
	tel.mu.Unlock()
	if srv != nil {
		srv.Ferma()
	}
	telCatturaChiudi()
	telMonitor.Dimentica() // correzioni-5: riacceso, il telecomando riparte dallo schermo principale
}

// telGuardaRete: ogni 10 secondi controlla l'indirizzo della rete di casa. Se cambia (Wi-Fi
// ricollegato, PC portato altrove) il server si sposta sull'indirizzo nuovo e il codice QR
// nella pagina si aggiorna da solo. Senza rete aspetta che torni.
func telGuardaRete(ferma chan struct{}) {
	defer guard("telecomando:rete")
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ferma:
			return
		case <-t.C:
		}
		tel.mu.Lock()
		srv0, kDaSalvare := tel.srv, tel.chiaveDaSalvare
		tel.mu.Unlock()
		if srv0 != nil {
			// B-05: riprova a salvare ciò che non si era salvato; appena riesce i collegamenti ripartono
			srv0.RiprovaSalva()
			if kDaSalvare != "" {
				if p := protectString(kDaSalvare); p != "" && telDepScrivi(telDepChiave, []byte(p)) == nil {
					tel.mu.Lock()
					if tel.chiaveDaSalvare == kDaSalvare {
						tel.chiaveDaSalvare = ""
					}
					tel.mu.Unlock()
					srv0.SegnaGuasto(false)
					telRegistro("chiave salvata di nuovo: collegamenti ripartiti")
				}
			}
		}
		ip := telScegliIP()
		nuovo := ""
		pubblica := false
		if ip != nil {
			nuovo = ip.String()
			pubblica = telPubblica(ip) // P15 (C3A-N8): rete diventata "Pubblica": il telecomando si ferma
		}
		tel.mu.Lock()
		acceso := tel.srv != nil && tel.srv.Indirizzo() != ""
		var cambia bool
		switch {
		case pubblica:
			cambia = acceso || tel.errore != "pubblica"
		case nuovo != tel.ip:
			cambia = true
		default:
			// stessa rete ma server spento (porte occupate, salvataggio non riuscito, rete tornata privata):
			// T1-N12: si riprova, ma senza scrivere "rete cambiata" ogni 10 secondi
			cambia = !acceso && nuovo != ""
		}
		srv := tel.srv
		scrivi := nuovo != tel.ultimaRete || pubblica != (tel.errore == "pubblica")
		tel.mu.Unlock()
		if !cambia {
			continue
		}
		if scrivi {
			if pubblica {
				telRegistro("rete pubblica: telecomando fermo")
			} else {
				telRegistro("rete cambiata: " + nuovo)
			}
		}
		// T1-N12: il server si ferma solo se ascolta altrove (o la rete è pubblica): con le porte
		// occupate si riprova solo Avvia
		if srv != nil && srv.Indirizzo() != "" && (nuovo != telIPDaIndirizzo(srv.Indirizzo()) || pubblica) {
			srv.Ferma()
		}
		tel.mu.Lock()
		if tel.ferma != ferma { // spento nel frattempo
			tel.mu.Unlock()
			return
		}
		tel.ip, tel.errore = "", ""
		tel.ultimaRete = nuovo
		motivo := ""
		if ip == nil {
			tel.errore = "rete"
		} else if pubblica {
			tel.errore = "pubblica"
		} else {
			if tel.srv == nil {
				if s, err := telNuovoServer(); err != nil {
					tel.errore = telErrore(err)
					motivo = "non accendo: " + err.Error()
				} else {
					tel.srv = s
					tel.chiaveDaSalvare = "" // 3.3.3: come in telAccendi
				}
			}
			if tel.srv == nil {
				// errore già impostato
			} else if a := tel.srv.Indirizzo(); a != "" {
				tel.ip = telIPDaIndirizzo(a) // già acceso qui
			} else if err := tel.srv.Avvia(ip, telPorte); err != nil {
				tel.errore = "porta"
				motivo = "porta: " + err.Error()
			} else {
				tel.ip = nuovo
			}
		}
		// T1-N12: il motivo una volta sola (non ogni 10 secondi)
		scriviMotivo := motivo != "" && motivo != tel.ultimoMotivo
		tel.ultimoMotivo = motivo
		tel.mu.Unlock()
		if scriviMotivo {
			telRegistro(motivo)
		}
		emitRaw("onTel", telInfo())
	}
}

// telPubblica (P15, C3A-N8): Windows dice che la rete della scheda con l'indirizzo ip è "Pubblica".
func telPubblica(ip net.IP) bool {
	return ip != nil && telCategoriaRete(ip.String()) == "pubblica"
}

// telScollegaTutti: chiave del QR nuova e tutti fuori. Se non si salva (B-05) i telefoni restano
// fuori lo stesso (in memoria), il file vecchio si toglie e i collegamenti si fermano finché non si
// riesce a salvare. Restituisce il messaggio d'errore ("" = tutto bene).
func telScollegaTutti() string {
	if !elevato() {
		return "Per il Telecomando apri Tasso con i permessi di amministratore."
	}
	k, err := telNuovaChiave()
	tel.mu.Lock()
	srv := tel.srv
	if err != nil {
		tel.chiaveDaSalvare = k
	} else {
		tel.chiaveDaSalvare = ""
	}
	tel.mu.Unlock()
	if srv != nil {
		srv.CambiaChiave(k) // salva anche l'elenco vuoto
		srv.SegnaGuasto(err != nil)
	} else {
		// telecomando spento: l'elenco salvato si svuota lo stesso
		s := telecomando.Nuovo(telecomando.Ospite{Salva: telSalvaElenco}, k)
		s.CambiaChiave(k)
		if s.Guasto() && err == nil {
			err = errors.New("elenco non salvato")
		}
	}
	if err != nil {
		return msgTelNonSalvato
	}
	telRegistro("chiave nuova: tutti scollegati")
	return ""
}

// msgTelNonSalvato: B-05, il messaggio quando chiave o elenco non si salvano.
const msgTelNonSalvato = "Tasso non riesce a salvare i dati del telecomando: per sicurezza nessun telefono può collegarsi finché non si risolve. Riavvia Tasso; se continua, scrivi a tasso.services@proton.me."

// telStacca: revoca per sempre la chiave del dispositivo id (3.3.2: prima bloccava solo l'indirizzo).
// B-02: cambia anche la chiave del QR (il telefono staccato non rientra col vecchio QR; gli altri
// restano collegati con la loro chiave). Restituisce il messaggio d'errore ("" = tutto bene).
func telStacca(id string) string {
	if !telecomando.IDValido(id) {
		return msgTelNonCe
	}
	if !elevato() {
		return "Per il Telecomando apri Tasso con i permessi di amministratore."
	}
	tel.mu.Lock()
	srv := tel.srv
	tel.mu.Unlock()
	if srv == nil {
		// telecomando spento: si stacca nell'elenco salvato
		srv = telecomando.Nuovo(telecomando.Ospite{Salva: telSalvaElenco}, telecomando.NuovaChiave())
		srv.CaricaElenco(telLeggiElenco())
	}
	ce := false
	for _, d := range srv.Dispositivi() {
		if d.ID == id {
			ce = true
		}
	}
	if !ce {
		return msgTelNonCe // sorpresa ⚪-6: niente da staccare, la pagina non dice "staccato"
	}
	k, err := telNuovaChiave()
	if !srv.Stacca(id, k) {
		return msgTelNonCe // staccato nel frattempo (doppio clic, altra finestra)
	}
	telRegistro("staccato " + id + " (chiave del QR nuova)")
	tel.mu.Lock()
	if err != nil && tel.srv == srv {
		tel.chiaveDaSalvare = k
	}
	tel.mu.Unlock()
	if err != nil {
		srv.SegnaGuasto(true)
	}
	if err != nil || srv.Guasto() {
		return msgTelNonSalvato
	}
	return ""
}

// telTogli: dimentica un telefono staccato (riga grigia "Staccato" nella pagina Telecomando). La sua
// chiave non torna valida: rientra solo col QR attuale o col codice a 6 cifre, come un telefono nuovo.
func telTogli(id string) string {
	if !telecomando.IDValido(id) {
		return msgTelNonCe
	}
	if !elevato() {
		return "Per il Telecomando apri Tasso con i permessi di amministratore."
	}
	tel.mu.Lock()
	srv := tel.srv
	tel.mu.Unlock()
	if srv == nil {
		srv = telecomando.Nuovo(telecomando.Ospite{Salva: telSalvaElenco}, telecomando.NuovaChiave())
		srv.CaricaElenco(telLeggiElenco())
	}
	tolto := srv.Togli(id)
	if tolto {
		telRegistro("tolto dall'elenco " + id)
	}
	if srv.Guasto() {
		return msgTelNonSalvato
	}
	if !tolto {
		return msgTelNonCe // sorpresa ⚪-6 (fratello): non c'era, la pagina non dice "tolto"
	}
	return ""
}

// msgTelNonCe: Stacca o Togli per un telefono che non è (più) nell'elenco.
const msgTelNonCe = "Questo telefono non è più nell'elenco."

// telInfo: quello che la pagina "Telecomando" di Tasso mostra.
func telInfo() map[string]interface{} {
	// B-01: l'interruttore vero è nella cartella protetta (senza permessi: spento)
	on := elevato() && telAccesoSalvato()
	tel.mu.Lock()
	srv, errore := tel.srv, tel.errore
	tel.mu.Unlock()
	m := map[string]interface{}{"on": on, "acceso": false, "errore": errore, "dispositivi": []telecomando.Dispositivo{},
		"max": telecomando.MaxDispositivi}
	if !elevato() {
		m["errore"] = "admin" // B-01: senza permessi il telecomando non si accende
	} else if !on && telDaRicollegare() {
		m["ricollega"] = true // sorpresa S-02: dopo l'aggiornamento si riaccende e si rifà il QR una volta
	}
	if srv == nil {
		return m
	}
	if srv.Guasto() {
		m["guasto"] = true // B-05: dati non salvati, collegamenti fermi
	}
	u := srv.URL()
	if u == "" {
		return m
	}
	m["acceso"] = true
	m["indirizzo"] = srv.Indirizzo()
	// B-06: rete "Pubblica" per Windows (bar, hotel): il firewall di solito blocca il telefono
	if telCategoriaRete(telIPDaIndirizzo(srv.Indirizzo())) == "pubblica" {
		m["pubblica"] = true
	}
	m["pieno"] = srv.Pieno() // B-04
	m["url"] = u
	if c, err := qr.Codifica([]byte(u), qr.M); err == nil {
		m["qr"] = c.SVG()
	}
	// 3.3.2: seconda strada senza QR: indirizzo corto + codice a 6 cifre (5 minuti, uso singolo)
	if c, resta := srv.Codice(); c != "" {
		m["codice"] = c
		m["codiceResta"] = resta
	}
	// 3.3.2 (controllo): troppi codici sbagliati, i codici sono sospesi per un po' (il QR funziona)
	if r := srv.CodiceSospeso(); r > 0 {
		m["codiceSospeso"] = r
	}
	if srv.CodiceFermo() {
		m["codiceFermo"] = true // sorpresa ⚪-5: si riaccende uscendo dalla pagina e riaprendola
	}
	m["dispositivi"] = srv.Dispositivi()
	m["staccati"] = srv.Staccati() // 3.3.2: righe grigie "Staccato", con "Togli dall'elenco"
	return m
}

// telCollegato: un telefono si è appena collegato. Lo dico sul PC (nell'isola se si vede, se no
// vicino all'orologio): se non sei tu, lo stacchi dalla pagina Telecomando.
func telCollegato(d telecomando.Dispositivo) {
	defer guard("telecomando:collegato")
	sensoriDi(trGo("Un telefono si è collegato a Tasso Telecomando. Se non sei tu, apri Tasso → Telecomando e premi \"Scollega tutti\"."))
}

// ---------------------------------------------------------------- pagina e dati per il telefono

// 3.3.3: la pagina pronta, per lingua. Prima si rifaceva (216 KB, regexp e JSON) a ogni richiesta di
// "/", anche senza chiave: tante richieste dalla rete di casa tenevano occupato il PC.
var telPaginaCache struct {
	mu     sync.Mutex
	lingua string
	b      []byte
}

// telPagina: la pagina del telefono nella lingua di Tasso.
func telPagina() []byte {
	lingua := curLang()
	telPaginaCache.mu.Lock()
	defer telPaginaCache.mu.Unlock()
	if telPaginaCache.b != nil && telPaginaCache.lingua == lingua { // 3.3.3
		return telPaginaCache.b
	}
	var diz map[string]string
	if d := curDiz(); d != nil {
		diz = d.UI
	}
	b := telecomando.PreparaPagina(telPaginaHTML, lingua, diz)
	if len(diz) > 0 || lingua == "it" { // 3.3.3: dizionario non ancora pronto: non si tiene
		telPaginaCache.lingua, telPaginaCache.b = lingua, b
	}
	return b
}

// telStato: i dati veloci per il telefono (le stesse letture della finestra e dell'isola).
func telStato() map[string]interface{} {
	l := liveStats()
	out := map[string]interface{}{"cpu": l["cpu"], "fps": l["fps"], "gioco": l["gioco"]}
	if tot, ok := l["ramTotal"].(uint64); ok && tot > 0 {
		if used, ok := l["ramUsed"].(uint64); ok {
			out["ram"] = float64(used) * 100 / float64(tot)
		}
	}
	if t, _ := dockTempCPU(); t > 0 && t < 125 {
		out["temp"] = t
	}
	if g, ok := l["gpu"].(map[string]interface{}); ok && g != nil {
		if v, ok := g["temp"].(float64); ok && v > 0 && v < 125 {
			out["gpuTemp"] = v
		}
		if v, ok := g["util"].(float64); ok {
			out["gpu"] = v
		}
	}
	on, _ := boostInfo()["on"].(bool)
	out["boost"] = on
	out["ufficio"] = officeMode()
	out["pulizia"] = isRunning()
	// 3.3.3 (C5B-2): il livello del tasto Pulizia (lo stesso dell'isola) e quanto dura circa
	lv := dockImp().LivelloPulizia
	if lv < 1 || lv > 5 {
		lv = dock.LivelloPuliziaBase
	}
	out["pulLivello"] = lv
	if m := dockMinutiLivelli(); lv <= len(m) {
		out["pulMinuti"] = m[lv-1]
	}
	// 3.3.2 (Sergio: "stile Tasso"): il telefono usa i colori del tema scelto in Tasso (Gaming o
	// Ufficio) e mostra lo spazio libero del disco (solo numeri, nessun nome di cartella o file).
	out["tema"] = telTema()
	if f, ok := l["diskFree"].(uint64); ok {
		if t, ok := l["diskTotal"].(uint64); ok && t > 0 {
			out["discoLibero"], out["discoTotale"] = f, t
		}
	}
	// ping verso internet solo con un gioco aperto (come l'isola): senza gioco nessun ping in più
	if g, _ := l["gioco"].(string); g != "" {
		if p := dockPing(); p >= 0 {
			out["ping"] = p
		}
	}
	return out
}

// telTema: il tema attivo di Tasso, come lo sceglie la finestra (curThemeOf in index.html):
// in Ufficio quello di Ufficio (di base "ufficio"), altrimenti quello di Gaming (di base "tasso").
// La pagina del telefono conosce i colori di ogni tema; uno che non conosce vale come quello di base.
// 3.3.3: la stessa regola dell'icona (icotema.TemaInUso): un tema di Gaming salvato in Ufficio (o il
// contrario) non passa più, e i temi ritirati che l'utente tiene restano.
func telTema() string {
	setMu.Lock()
	p, t, u := settings.Profile, settings.Theme, settings.ThemeOffice
	setMu.Unlock()
	return icotema.TemaInUso(p, t, u)
}

// telAzione: i pulsanti di Tasso dal telefono. Gli stessi del codice che usano l'isola e la
// finestra (dockAzione, dockPulisci, Ottimizza tutto, adessoFine); nessuna finestra si apre sul PC
// (si sta giocando: niente furti di attenzione).
func telAzione(nome, arg string) string {
	r := "no"
	switch nome {
	case "pulisci":
		r = dockPulisci()
	case "fermaPulizia":
		// 3.3.3 (C5B-2, Sergio): come "Ferma" dell'isola: il passaggio in corso finisce e Tasso si ferma
		if isRunning() {
			cancelReq.Store(true)
			cancelRun()
			r = "ok"
		} else {
			r = "Nessuna pulizia in corso."
		}
	case "boost":
		// sorpresa S-04: la risposta viene dalla scelta fatta prima di partire, non dallo stato
		// riletto mentre il Boost si sta ancora accendendo o spegnendo
		r = telecomando.EsitoBoost(dockBoostCambia())
	case "ottimizza":
		modo := ottimizza.ModoGioco
		if officeMode() {
			modo = ottimizza.ModoUfficio
		}
		if isRunning() || ottInCorso.Load() {
			r = "Tasso sta lavorando: riprova quando ha finito."
		} else if async("ottimizza", func() { giroOtt(modo) }) == "busy" {
			r = "Tasso sta lavorando: riprova quando ha finito."
		} else {
			r = "ok"
		}
	case "blocca":
		if v, _, _ := telLockWorkStation.Call(); v != 0 {
			r = "ok"
		} else {
			r = "Windows non ha bloccato il PC."
		}
	case "volSu", "volGiu", "muto":
		k := map[string]string{"volSu": "volSu", "volGiu": "volGiu", "muto": "volMuto"}[nome]
		if telPremi(telVK[k]) == nil {
			r = "ok"
		} else {
			r = "Windows non ha cambiato il volume."
		}
	case "tvPlay", "tvIndietro", "tvAvanti", "tvPrec", "tvSucc", "tvPieno", "tvEsc":
		// 3.3.2, modalità TV (telecomando_input_windows.go)
		if err := telTV(nome); err != nil {
			return trGo(err.Error())
		}
		r = "ok"
	case "apri":
		// 3.3.2: arg è l'identificatore di un servizio dell'elenco fisso (già controllato dal server)
		if err := telApri(arg); err != nil {
			return trGo(err.Error())
		}
		r = "ok"
	case "spegni", "riavvia":
		if arg != "conferma" {
			return "no"
		}
		// correzioni-5 (SB5-01): come "Spegni del tutto", mai a metà di una pulizia, di un aggiornamento,
		// di un cambio di modalità o della Modalità riunione che parte o si spegne
		if occupatoPerSpegnere() {
			return trGo("Tasso sta lavorando: riprova quando ha finito.")
		}
		go func() {
			defer guard("telecomando:spegni")
			time.Sleep(500 * time.Millisecond) // prima la risposta arriva al telefono
			if !adessoFine(nome == "riavvia") {
				telRegistro("spegnimento non riuscito")
			}
		}()
		r = "ok"
	}
	if r == "ok" || r == "accende" || r == "spegne" || r == "no" {
		return r
	}
	return trGo(r)
}

// ---------------------------------------------------------------- modalità TV (3.3.2)

// telMedia: cosa suona sul PC, per la modalità TV del telefono. Gli stessi dati dell'isola (musica e
// "Film e serie", dock_musica.go): il lettore di Windows resta acceso finché il telefono chiede.
func telMedia() map[string]interface{} {
	dockMusicaTel()
	dkSmMu.Lock()
	m, at := dkSm, dkSmAt
	dkSmMu.Unlock()
	if at.IsZero() || time.Since(at) > 15*time.Second {
		return map[string]interface{}{"ok": false}
	}
	// 3.3.2: lo stesso rilevamento dell'isola (dockFilmDi): anche Netflix nel browser senza sessione
	// multimediale, visto dal titolo della finestra (dock/film.go)
	film, nomeFilm, daSessione := dockFilmDi(m)
	if film != "" && !daSessione {
		tit := nomeFilm
		if tit == "" {
			tit = film
		}
		if r := []rune(tit); len(r) > 200 {
			tit = string(r[:200])
		}
		return map[string]interface{}{"ok": true, "titolo": tit, "artista": "", "da": film,
			"servizio": telecomando.RiconosciServizio("", film, tit, nil), "suona": true, "pos": 0, "dur": 0}
	}
	if m.Titolo == "" || (m.Stato != "Playing" && m.Stato != "Paused") {
		return map[string]interface{}{"ok": true, "titolo": ""}
	}
	da := dockNomeLettore(m.App, m.Titolo)
	var finestre []string
	if da == "Browser" {
		finestre = dockTitoliBrowser()
	}
	if film != "" {
		da = film
	}
	id := telecomando.RiconosciServizio(m.App, da, m.Titolo, finestre)
	if sv, ok := telecomando.ServizioDa(id); ok {
		da = sv.Nome
	}
	if da == "Browser" {
		da = ""
	}
	tit, art := m.Titolo, m.Artista
	if len([]rune(tit)) > 200 {
		tit = string([]rune(tit)[:200])
	}
	if len([]rune(art)) > 200 {
		art = string([]rune(art)[:200])
	}
	return map[string]interface{}{"ok": true, "titolo": tit, "artista": art, "da": da, "servizio": id,
		"suona": m.Stato == "Playing", "pos": m.Pos, "dur": m.Dur}
}

var reAppID = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9.\-]{0,63}$`)

// telAppStore: "famiglia!Id" (AUMID) dell'app del servizio, solo se è installata per questo utente
// (pacchetti dal registro, Id dal suo AppxManifest.xml come per Assistenza rapida). "" se no.
func telAppStore(sv telecomando.Servizio) string {
	if len(sv.App) == 0 {
		return ""
	}
	for _, p := range leggiPacchettiAppx() {
		fam := aiutoamico.Famiglia(p.nomeCompleto)
		for _, f := range sv.App {
			if fam == "" || !strings.EqualFold(fam, f) {
				continue
			}
			id := ""
			if p.cartella != "" && !strings.HasPrefix(p.cartella, `\\`) {
				man := filepath.Join(p.cartella, "AppxManifest.xml")
				if fi, err := os.Stat(man); err == nil && fi.Mode().IsRegular() && fi.Size() < 4<<20 {
					if b, err := os.ReadFile(man); err == nil {
						id, _ = aiutoamico.LeggiManifest(b)
					}
				}
			}
			if !reAppID.MatchString(id) {
				continue // Id non letto: meglio il sito che un'app aperta a caso
			}
			if a := f + "!" + id; aumidSicuro(a) {
				return a
			}
		}
	}
	return ""
}

// telApri: apre sul PC il servizio id (solo quelli dell'elenco fisso), come utente normale e mai da
// amministratore: l'app se è installata, se no il sito ufficiale nel browser predefinito.
func telApri(id string) error {
	sv, ok := telecomando.ServizioDa(id)
	if !ok {
		return errors.New("no")
	}
	if a := telAppStore(sv); a != "" && openPath(explorerExe(), `shell:AppsFolder\`+a) {
		telRegistro("apro " + sv.Nome + " (app)")
		return nil
	}
	if sv.Exe != "" {
		if base := os.Getenv("APPDATA"); base != "" && filepath.IsAbs(base) {
			// collaudo 3.3.2 (fratello di B-08): un programma nella cartella dell'utente si apre solo con
			// la firma valida del suo autore (es. Spotify); se no si apre il sito ufficiale
			if exe := filepath.Join(base, sv.Exe); fileExists(exe) {
				if libera, err := exeFirmato(exe, firmatarioPer(sv.Nome)); err == nil {
					ok := openUser(exe, "")
					libera()
					if ok {
						telRegistro("apro " + sv.Nome + " (programma)")
						return nil
					}
				} else {
					telRegistro("non apro il programma di " + sv.Nome + ": firma non valida")
				}
			}
		}
	}
	if !strings.HasPrefix(sv.URL, "https://") {
		return errors.New("no")
	}
	openURL(sv.URL) // https: Esplora file lo passa al browser predefinito, come utente normale
	telRegistro("apro " + sv.Nome + " (sito)")
	return nil
}
