package main

// Impostazioni di Tasso: lettura, salvataggio e le funzioni che le cambiano dalla pagina.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows"

	"tasso/apertura"
	"tasso/conserva"
	"tasso/dock"
	"tasso/segreti"
)

type LastClean struct {
	Date  string `json:"date"`
	Level int    `json:"level"`
	Freed int64  `json:"freed"`
}

type Settings struct {
	Onboarded     bool          `json:"onboarded"`
	Profile       string        `json:"profile"`
	Mode          string        `json:"mode"`
	Theme         string        `json:"theme"`
	Lang          string        `json:"lang,omitempty"`        // "it", "en", "es", "fr" o "de": lingua di Tasso
	ThemeOffice   string        `json:"themeOffice,omitempty"` // tema scelto nella modalità Ufficio (2.6)
	Autostart     bool          `json:"autostart"`
	Weekly        bool          `json:"weekly"`
	PuliziaDaDire bool          `json:"puliziaDaDire,omitempty"` // pulizia programmata accesa dall'installatore: la pagina lo deve ancora dire
	WeeklyDay     int           `json:"weeklyDay"`
	WeeklyHour    int           `json:"weeklyHour,omitempty"`
	WeeklyLevel   int           `json:"weeklyLevel,omitempty"`
	WeeklyEvery   int           `json:"weeklyEvery,omitempty"`
	Bench         []benchResult `json:"bench,omitempty"`
	BenchAround   bool          `json:"benchAround,omitempty"`
	LevelsV       int           `json:"levelsV,omitempty"` // 5 = livelli della 2.5 (Classica ... Eccezionale)
	SmartAlerts   *bool         `json:"smartAlerts"`
	LastClean     *LastClean    `json:"lastClean"`
	DaRifare      *daRifareWU   `json:"daRifare,omitempty"` // 3.3.4: passaggi lasciati perché Windows aggiornava (da_rifare.go)
	KnownStartup  []string      `json:"knownStartup"`
	Paused        bool          `json:"paused"`
	PrevAuto      bool          `json:"prevAutostart"`
	PrevWeekly    bool          `json:"prevWeekly"`
	AutoGame      bool          `json:"autoGame"`
	AutoGameTune  bool          `json:"autoGameTune,omitempty"` // accesa da "Regola con Tasso", non da te
	// 3.2: sfondo del desktop abbinato al tema (sfondo_desktop.go). SfondoMio*: lo sfondo di
	// Windows com'era prima che Tasso mettesse il suo (per "Rimetti il mio"); SfondoMioOk dice
	// che è stato salvato (SfondoMio "" = nessuna immagine, solo il colore).
	SfondoMio        string   `json:"sfondoMio,omitempty"`
	SfondoMioStile   string   `json:"sfondoMioStile,omitempty"`
	SfondoMioTile    string   `json:"sfondoMioTile,omitempty"`
	SfondoMioStileC  bool     `json:"sfondoMioStileC,omitempty"` // WallpaperStyle c'era (se no, si cancella)
	SfondoMioTileC   bool     `json:"sfondoMioTileC,omitempty"`  // TileWallpaper c'era (se no, si cancella)
	SfondoMioOk      bool     `json:"sfondoMioOk,omitempty"`
	SfondoTasso      string   `json:"sfondoTasso,omitempty"`      // sfondo di Tasso messo adesso ("" = quello dell'utente)
	SfondoNoChiedere bool     `json:"sfondoNoChiedere,omitempty"` // "Non chiedermelo più"
	SfondoChiesti    []string `json:"sfondoChiesti,omitempty"`    // sfondi già proposti (una volta sola ciascuno)
	// 3.3.3 (G6-1): che tipo di sfondo c'era prima di quello di Tasso: "immagine", "colore",
	// "presentazione" o "spotlight" (vuoto = salvato da una versione di prima: si tratta come immagine).
	SfondoMioTipo string `json:"sfondoMioTipo,omitempty"`
	// 3.3.3 (G2-N5, isola): gli ID dei microfoni messi muti da Tasso, per rimetterli com'erano
	// anche dopo un riavvio di Tasso.
	MicMuti []string `json:"micMuti,omitempty"`
	// 3.3.3 (G2-N8): il blocco degli aggiornamenti automatici dei driver l'ha messo Tasso
	// (setDriversAuto); solo allora Tasso lo può adottare e togliere.
	DriverAutoDaTasso bool `json:"driverAutoDaTasso,omitempty"`
	// Stato del PC su Discord (webhook di un canale privato, solo lettura). L'indirizzo contiene il
	// token del webhook: in chiaro solo in memoria (DiscordWebhook, mai su disco), su disco solo
	// protetto con Windows (DPAPI, DiscordWebhookEnc) come il token del bot. DiscordWebhookVecchio:
	// il testo in chiaro delle versioni fino alla 3.1, letto solo per proteggerlo e toglierlo
	// (segretiDopoLettura).
	DiscordWebhook        string `json:"-"`
	DiscordWebhookEnc     string `json:"discordWebhookEnc,omitempty"`
	DiscordWebhookVecchio string `json:"discordWebhook,omitempty"`
	DiscordOn             bool   `json:"discordOn"`
	DiscordLast           string `json:"discordLast,omitempty"`
	DiscordEvery          int    `json:"discordEvery,omitempty"` // ore tra un report e l'altro: 3, 6, 12 o 24
	// Bot facoltativo per il report su richiesta: token protetto con Windows (DPAPI), mai in chiaro.
	DiscordBot     string `json:"discordBot,omitempty"`
	DiscordBotOn   bool   `json:"discordBotOn"`
	DiscordBotID   string `json:"discordBotId,omitempty"`
	DiscordChannel string `json:"discordChannel,omitempty"`
	DiscordLastMsg string `json:"discordLastMsg,omitempty"`
	// Modalità da rimettere quando si chiude il gioco (modalità gioco automatica).
	ModeBeforeGame string `json:"modeBeforeGame,omitempty"`
	// 3.3.5: la modalità che lo script sta mettendo adesso: resta scritta solo se il PC si spegne a metà (modoInterrotto).
	ModoInArrivo string `json:"modoInArrivo,omitempty"`
	// Modalità messa da Tasso all'apertura del gioco (3.1: salvata, così vale anche dopo uno spegnimento in partita).
	GameTarget string `json:"gameTarget,omitempty"`
	// Modalità da rimettere a fine partita dopo "Ottimizza prima di giocare".
	ModeBeforeBoost string `json:"modeBeforeBoost,omitempty"`
	// Pannellino in gioco: si mostra da solo quando parte un gioco; posizione "dx" o "sx".
	OverlayOn bool `json:"overlayOn"`
	// Tasto dell'autoclick (codice tasto di Windows e Ctrl/Alt/Maiusc); 0 = F6.
	AcVK   uint32 `json:"acVK,omitempty"`
	AcMods uint32 `json:"acMods,omitempty"`
	// Tasto del pannellino in gioco (codice come in tasti_rapidi.go); 0 = Ctrl+Maiusc+F12.
	OvKey      uint32 `json:"ovKey,omitempty"`
	OverlayPos string `json:"overlayPos,omitempty"`
	// 3.1: cosa mostra il pannellino (vuoto = tutto). Valori: cpu, cputemp, gpu, gputemp, ram, ora.
	OverlayItems []string `json:"overlayItems,omitempty"`
	// Temperatura del processore senza HWiNFO: Tasso la chiede a Windows con PowerShell solo dopo che
	// l'utente ha toccato "Temp. CPU" una volta (Sergio 2/12: su un PC nuovo niente di nascosto all'avvio).
	TempCPUSi bool `json:"tempCpuSi,omitempty"`
	// 3.3.2: il percorso dell'HWiNFO che l'utente ha aperto lui (anche portatile, es. sul Desktop),
	// ricordato quando Tasso lo vede acceso: la volta dopo, se è chiuso, Tasso lo apre da lì con
	// openUser (come un doppio clic, senza i permessi di Tasso). Solo HWiNFO64.exe / HWiNFO32.exe /
	// HWiNFO.exe che esiste e non è un collegamento; si ricontrolla prima di ogni apertura.
	HwinfoVisto string `json:"hwinfoVisto,omitempty"`
	// Giro 4 della 3.3.2: "Avvia HWiNFO da solo per le temperature" (hwinfo_auto_windows.go), accesa di
	// base come "Aggiorna Tasso da solo": true = l'utente l'ha spenta e Tasso non apre più HWiNFO da solo
	// (un tocco su "Temp. CPU" lo apre lo stesso). Un aggiornamento non la cambia mai.
	NoHwinfoAuto bool `json:"noHwinfoAuto,omitempty"`
	// 3.3.4: l'utente ha toccato "Temp. CPU" e Tasso ha aperto o riaperto HWiNFO: la scelta resta salvata e, quando
	// HWiNFO smette di dare la temperatura (dopo 12 ore), Tasso lo riapre da solo anche se l'aveva aperto l'utente.
	HwinfoRiapri bool `json:"hwinfoRiapri,omitempty"`
	// 3.3.4: il processo HWiNFO avviato da Tasso. Prima lo sapeva solo finché Tasso restava aperto: dopo un
	// riavvio o un aggiornamento di Tasso, quell'HWiNFO non si riapriva più.
	HwinfoAperto *hwinfoSalvato `json:"hwinfoAperto,omitempty"`
	// 3.3.2: i programmi a cui l'utente ha tolto la spunta in "Aggiornamenti dei programmi": restano
	// senza spunta anche dopo una nuova ricerca o un aggiornamento, finché non la rimette lui. Chiave:
	// l'id di winget, oppure "n:" e il nome se winget non dà l'id; mai la versione (updates_esclusi.go).
	// Salvati qui e non nel localStorage della pagina: la pagina è caricata con SetHtml
	// (NavigateToString, origine about:blank) e lì il localStorage non c'è.
	UpdEsclusi []string `json:"updEsclusi,omitempty"`
	// 3.3.2: altre scelte della pagina che stavano nel localStorage (che con SetHtml non c'è):
	// "Aggiorna tutto da solo" (spento di base), il riquadro "Altro" della home aperto (chiuso di
	// base) e il giorno dell'ultimo "Buongiorno" del tasso nell'isola (pagina_salvate.go).
	UpdAuto bool `json:"updAuto,omitempty"`
	// collaudo 3.3.2 (D-01): l'utente ha confermato una volta la finestra "Aggiorna tutto da solo"
	// (chiudere i programmi, licenze di winget e del Microsoft Store). Senza, la pagina chiede prima.
	UpdAutoOk bool `json:"updAutoOk,omitempty"`
	// 3.3.2 (Sergio): promemoria gentile "Offrimi un caffè" (promemoria/caffe.go, caffe.go): l'ultima
	// volta che si è visto (AAAA-MM-GG) e "Non mostrarlo più". Vuoti = mai visto, si può mostrare.
	CaffeUltimo string `json:"caffeUltimo,omitempty"`
	CaffeMai    bool   `json:"caffeMai,omitempty"`
	HomeAltro   bool   `json:"homeAltro,omitempty"`
	TvGiorno    string `json:"tvGiorno,omitempty"`
	// 3.3.4: le ventole che l'isola ha visto girare almeno una volta (pagina_salvate.go): erano nel
	// localStorage della pagina, che lì non resta, e dopo un riavvio una ventola ferma spariva.
	VentoleViste []string `json:"ventoleViste,omitempty"`

	// 3.3.2 (Sergio): il voto con le faccine (promemoria/voto.go, voto.go): l'ultima volta che la
	// finestrella si è vista o si è votato (AAAA-MM-GG), la versione per cui si è già chiesto,
	// "Non chiedermelo più". Il giorno in cui si è aperta la prima volta la versione di adesso è
	// NovitaPatchDal (novita.go). Vuoti = mai chiesto.
	VotoUltimo   string `json:"votoUltimo,omitempty"`
	VotoVersione string `json:"votoVersione,omitempty"`
	VotoMai      bool   `json:"votoMai,omitempty"`
	RecensioneNo bool   `json:"recensioneNo,omitempty"` // P63: "No, grazie" all'invito alla recensione sullo Store
	// 3.3.2: il giorno dell'installazione (AAAA-MM-GG). Chi aggiorna da prima della 3.3.2 non ce l'ha:
	// prende il giorno del primo avvio della 3.3.2 (segnaInstallDal), poi non cambia più.
	InstallDal string `json:"installDal,omitempty"`
	// Snapshot: le impostazioni di Windows com'erano prima che Tasso le cambiasse la prima volta.
	Snapshot    json.RawMessage `json:"snapshot,omitempty"`
	SnapshotAt  string          `json:"snapshotAt,omitempty"`
	StartupOrig map[string]bool `json:"startupOrig,omitempty"`

	// P3 (3.2): la foto l'ha fatta Ottimizza tutto e nessun'altra parte di Tasso l'ha ancora usata.
	SnapshotDaOtt bool `json:"snapshotDaOtt,omitempty"`

	// "Regola con Tasso": regolazioni per gioco e modalità del PC da mettere quando parte quel gioco.
	GameTunes map[string]*GameTune `json:"gameTunes,omitempty"`

	// 3.3: Tasso Dock, la barra laterale (dock_finestra.go). nil = valori di base.
	Dock      *dock.Impostazioni `json:"dock,omitempty"`
	GameModes map[string]string  `json:"gameModes,omitempty"`
	// 3.1: giochi aggiunti a mano e giochi nascosti dalla libreria.
	CustomGames []CustomGame `json:"customGames,omitempty"`
	HiddenGames []string     `json:"hiddenGames,omitempty"`
	ShowAll     bool         `json:"showAll,omitempty"` // 3.1: in Gaming mostra anche le funzioni nascoste
	// Copertine dei giochi non di Steam cercate su Steam per nome: il nome del gioco va a Valve,
	// quindi solo se l'utente lo accende (spento di base).
	CoverInternet bool `json:"coverInternet,omitempty"`
	// 3.1: "Aggiorna Tasso da solo" è acceso di base; true = l'utente l'ha spento.
	NoAutoUpdate bool `json:"noAutoUpdate,omitempty"`
	// Apertura senza la domanda di Windows (apri_senza_uac.go, Sergio 3/12): nil = non ha ancora
	// risposto alla domanda della prima apertura; true/false = la sua scelta (si cambia dalle
	// Impostazioni). Un aggiornamento non la cambia mai.
	ApriSenzaUAC *bool `json:"apriSenzaUAC,omitempty"`
	// Tasso Telecomando (telecomando_windows.go): spento di base, lo accende solo l'utente dalla
	// pagina Telecomando. Un aggiornamento non lo cambia mai.
	TelecomandoOn bool `json:"telecomandoOn,omitempty"`
	// Ecosistema (ecoupdate.go): "<sha256 di TassoSetup.exe>|<ora unix>" dell'ultimo aggiornamento
	// avviato, per non riprovarlo da solo per un giorno se non è andato.
	EcoTentata string `json:"ecoTentata,omitempty"`
	// 3.3: ora unix in cui Tasso ha chiuso Tasso Studio per aggiornare l'ecosistema: il Tasso
	// nuovo lo riapre all'avvio (ecoupdate.go, riapriStudioDopoAgg). 0 = niente da riaprire.
	// Il nome nel file resta "riapriCattura" (il nome di prima): così lo legge anche il Tasso
	// nuovo quando l'ha scritto un Tasso di prima del cambio di nome.
	RiapriStudio int64 `json:"riapriCattura,omitempty"`
	// 3.1: la X nasconde Tasso nell'icona vicino all'orologio (tray.go), acceso di base; true = l'utente l'ha spento.
	NoCloseToTray bool `json:"noCloseToTray,omitempty"`
	// 3.1: l'avviso "Tasso resta acceso qui" dall'icona è già stato mostrato (solo la prima volta).
	TrayTipShown bool `json:"trayTipShown,omitempty"`
	// Comandi gaming accesi da Tasso (per poterli rimettere com'erano) e riavvio richiesto per la GPU.
	GamingCmds  map[string]bool      `json:"gamingCmds,omitempty"`
	PingRegion  string               `json:"pingRegion,omitempty"`
	StartupV    int                  `json:"startupV,omitempty"` // 2 = elenco nuovo (2.5) con le app dello Store
	GamingPrev  map[string][]regPrev `json:"gamingPrev,omitempty"`
	HagsReboot  string               `json:"hagsReboot,omitempty"`
	GameProfile *gameProfile         `json:"gameProfile,omitempty"`
	GamePower   map[string]gamePower `json:"gamePower,omitempty"`
	// 3.1 "Tasso si ricorda": cosa hai scelto l'ultima volta nella procedura a passi di ogni gioco.
	GameMemo map[string]*GameMemo `json:"gameMemo,omitempty"`
	// 3.1 "Non chiudere mai anche": programmi che il Boost lascia sempre aperti (nomi .exe in minuscolo).
	BoostKeep []string `json:"boostKeep,omitempty"`
	// 3.1: quando hai aperto ogni gioco da Tasso (secondi), per "Giocati di recente".
	GamePlayed map[string]int64 `json:"gamePlayed,omitempty"`
	// Avvisi: cosa l'utente vuole che Tasso gli segnali (temperature, disco pieno, avvio, memoria, salute dischi).
	Alerts map[string]bool `json:"alerts,omitempty"`
	// Scrivici (3.0): la domanda dopo la prima pulizia si fa una volta sola; massimo 5 messaggi al giorno.
	FeedbackAsked bool   `json:"feedbackAsked,omitempty"`
	FeedbackDay   string `json:"feedbackDay,omitempty"`
	FeedbackCount int    `json:"feedbackCount,omitempty"`
	FeedbackSent  int    `json:"feedbackSent,omitempty"`

	// 3.3.2: il giorno in cui si è fatta la domanda dopo la prima pulizia (il voto non si chiede lo stesso giorno).
	FeedbackAskedDay string `json:"feedbackAskedDay,omitempty"`
	// 3.2 (novita.go): giorno del primo avvio della versione NovitaVer; le scritte "NUOVO" durano 14 giorni.
	NovitaDal string `json:"novitaDal,omitempty"`
	NovitaVer string `json:"novitaVer,omitempty"`
	// 3.3.1 (fin331-18, novita.go): la finestra di 14 giorni della scheda "Novità" della versione di
	// correzioni (versione intera), separata da quella di maggiore.minore qui sopra.
	NovitaPatchVer string `json:"novitaPatchVer,omitempty"`
	NovitaPatchDal string `json:"novitaPatchDal,omitempty"`
	// Portachiavi > Compila (vault_compila.go): finestrella sui campi di login (0 accesa di base,
	// 2 spenta), scorciatoia (modificatori<<16|tasto, 0 = spenta), avviso già letto, ci sono account.
	VtSuggest  int    `json:"vtSuggest,omitempty"`
	VtKey      uint32 `json:"vtKey,omitempty"`
	VtFirstOK  bool   `json:"vtFirstOK,omitempty"`
	VtHasItems bool   `json:"vtHasItems,omitempty"`
	// Numeri anonimi (3.0): nil = non ancora chiesto. Partono solo se la persona ha detto sì.
	Stats       *bool  `json:"stats"`
	StatsDay    string `json:"statsDay,omitempty"`
	StatsHello  string `json:"statsHello,omitempty"`
	StatsMonth  string `json:"statsMonth,omitempty"`
	StatsRuns   int    `json:"statsRuns,omitempty"`
	StatsRunDay string `json:"statsRunDay,omitempty"`
	StatsErr    int    `json:"statsErr,omitempty"`
	// Rileva i problemi (3.1): problemi che la persona ha scelto di ignorare (id del passaggio Risolvi).
	DetIgnored []string `json:"detIgnored,omitempty"`
	// Ottimizza tutto (3.2): notifiche in pausa durante il gioco, con Tasso acceso (ottimizza_win.go).
	OttNotifGioco bool `json:"ottNotifGioco,omitempty"`
}

// setPaused spegne o riaccende Tasso: da spento non parte con Windows, non fa pulizie
// automatiche e non mostra avvisi. Riaccendendolo torna tutto com'era.
func setPaused(on bool) string {
	setMu.Lock()
	paused, a, w, pa, pw := settings.Paused, settings.Autostart, settings.Weekly, settings.PrevAuto, settings.PrevWeekly
	setMu.Unlock()
	if on == paused {
		return "ok"
	}
	if on {
		// 3.3.5: prima si salva: se settings.json è occupato o il disco è pieno, alla riapertura Tasso sarebbe di
		// nuovo acceso, e la pagina non deve dire "spento"
		if !updateSettings(func(s *Settings) {
			s.PrevAuto, s.PrevWeekly = a, w
			s.Autostart, s.Weekly = false, false
			s.Paused = true
		}) {
			rimettiInMemoria(func(s *Settings) {
				s.PrevAuto, s.PrevWeekly = pa, pw
				s.Autostart, s.Weekly = a, w
				s.Paused = false
			})
			return trGo(msgSalvaImpossibile)
		}
		provaFermaPerSpento() // giro 11 (G11-01): ferma subito il Test Boost, che non riaccende il Boost
		autoClickStop()
		acDisarm()
		ovPost() // in pausa niente Ctrl+Maiusc+F12
		tolte := true
		for _, tn := range []string{taskAvvio(), taskWeek(), taskProfilo()} {
			if !togliAttivita(tn) {
				tolte = false
			}
		}
		togliAttivitaVecchieMie(true)
		if !tolte {
			// Tasso è spento lo stesso, ma la pagina non deve dire che non parte più con Windows.
			return "ok:" + "Tasso è spento, ma alcune attività pianificate non si sono tolte: puoi cancellarle a mano in Utilità di pianificazione, cartella Tasso."
		}
		return "ok"
	}
	if !updateSettings(func(s *Settings) { s.Paused = false }) {
		rimettiInMemoria(func(s *Settings) { s.Paused = true })
		return trGo(msgSalvaImpossibile)
	}
	ovPost()
	var errs []string
	if pa {
		if r := setAutostart(true); r != "ok" {
			errs = append(errs, r)
		}
	}
	if pw {
		if r := setWeekly(true); r != "ok" {
			errs = append(errs, r)
		}
	}
	profileTask(profileIsOn())
	if len(errs) > 0 {
		// Tasso è acceso, ma quello che non è tornato si dice (e si riaccende da Impostazioni o da Pulisci).
		return "ok:" + "Tasso è di nuovo acceso, ma qualcosa non è tornato:" + " " + strings.Join(errs, " ")
	}
	return "ok"
}

// togliAttivita cancella un'attività pianificata di Tasso. true se dopo non c'è più (anche se non
// c'era già prima); false se è ancora lì.
// nomeAttivita: le attività di Tasso sono una per utente ("Avvio con Windows S-1-5-21-..."), come
// "Apri Tasso <SID>". Prima il nome era uno per tutto il PC: con due account l'ultimo che accendeva
// la Pulizia programmata se la prendeva, e chi la spegneva la toglieva anche all'altro.
func nomeAttivita(base string) string {
	if sid := sidUtente(); apertura.SidValido(sid) {
		return base + " " + sid
	}
	return base
}

func taskAvvio() string   { return `Tasso\` + nomeAttivita(taskAvvioVecchia) }
func taskWeek() string    { return `Tasso\` + nomeAttivita(taskWeekVecchia) }
func taskProfilo() string { return `Tasso\` + nomeAttivita(taskProfiloVecchia) }

// togliAttivitaVecchieMie: toglie le attività col nome di prima (senza SID) solo se sono di questo
// utente; quelle di un altro account le sistema il suo Tasso.
// tutte=false (all'apertura): la vecchia si toglie solo se la nuova c'è davvero o se la scelta è
// spenta. Se la nuova non si è potuta creare (script bloccati dall'ufficio, errore della Utilità di
// pianificazione), la vecchia resta: l'avvio con Windows o la pulizia programmata continuano a
// funzionare come prima. tutte=true: Tasso in pausa, si tolgono tutte.
func togliAttivitaVecchieMie(tutte bool) {
	setMu.Lock()
	a, w := settings.Autostart, settings.Weekly
	setMu.Unlock()
	accesa := map[string]bool{taskAvvioVecchia: a, taskWeekVecchia: w}
	if !tutte {
		accesa[taskProfiloVecchia] = profileIsOn() && !a // con l'avvio acceso il Profilo lo fa Tasso stesso
	}
	for _, b := range []string{taskAvvioVecchia, taskWeekVecchia, taskProfiloVecchia} {
		x := attivitaTassoXML(b)
		if x == "" {
			continue
		}
		if !tutte && accesa[b] && attivitaTassoXML(nomeAttivita(b)) == "" {
			continue // la nuova non c'è: tengo la vecchia, che funziona
		}
		if a, err := apertura.LeggiAttivita(x); err == nil && a.DiUtente(sidUtente(), nomeUtenteProcesso()) {
			_ = togliAttivita(`Tasso\` + b)
		}
	}
}

func togliAttivita(tn string) bool {
	if _, err := runHidden("schtasks.exe", "/Delete", "/TN", tn, "/F"); err == nil {
		return true
	}
	_, err := runHidden("schtasks.exe", "/Query", "/TN", tn)
	return err != nil
}

var validThemes = map[string]bool{"tasso": true, "aurora": true, "lava": true, "neon": true, "neonrgb": true, "oro": true, "argento": true, "carbonio": true, "belva": true, "ghiaccio": true, "sabbia": true, "ufficio": true, "carta": true, "notte": true, "salvia": true, "lavanda": true, "ardesia": true, "perla": true,
	"grafite": true, "bosco": true, "prugna": true, "petrolio": true, "tortora": true, "pista": true, "studio": true} // 3.2: salvia e lavanda restano valide (come notte) ma non si scelgono più

// Avvisi: cosa l'utente vuole che Tasso gli segnali. Se non impostato, sono tutti attivi.
var alertKeys = []string{"temp", "disk", "startup", "ram", "health"}

func defaultAlerts() map[string]bool {
	m := map[string]bool{}
	for _, k := range alertKeys {
		m[k] = true
	}
	return m
}

func setAlert(key string, on bool) string {
	valid := false
	for _, k := range alertKeys {
		if k == key {
			valid = true
		}
	}
	if !valid {
		return "avviso sconosciuto"
	}
	// 3.3.3: se settings.json non si salva, in memoria torna com'era (gli avvisi fanno quello che mostra la pagina)
	var prima, cera, nulla bool
	if !updateSettings(func(s *Settings) {
		nulla = s.Alerts == nil
		if s.Alerts == nil {
			s.Alerts = defaultAlerts()
		}
		prima, cera = s.Alerts[key]
		s.Alerts[key] = on
	}) {
		rimettiInMemoria(func(s *Settings) {
			switch {
			case nulla:
				s.Alerts = nil
			case cera:
				s.Alerts[key] = prima
			case s.Alerts != nil:
				delete(s.Alerts, key)
			}
		})
		return trGo(msgSalvaImpossibile)
	}
	return "ok"
}

// setDetIgnored mette o toglie un problema dalla lista "Problemi ignorati" di Rileva i problemi.
func setDetIgnored(id string, on bool) string {
	known := false
	for _, st := range allSteps {
		if st.ID == id {
			known = true
			break
		}
	}
	if !known {
		return "problema sconosciuto"
	}
	var prima []string
	if !updateSettings(func(s *Settings) {
		prima = s.DetIgnored
		out := make([]string, 0, len(s.DetIgnored)+1)
		for _, x := range s.DetIgnored {
			if x != id {
				out = append(out, x)
			}
		}
		if on {
			out = append(out, id)
		}
		s.DetIgnored = out
	}) {
		rimettiInMemoria(func(s *Settings) { s.DetIgnored = prima })
		return trGo(msgSalvaImpossibile)
	}
	return "ok"
}

func setTheme(id, look string) string {
	if !validThemes[id] {
		return "tema sconosciuto"
	}
	// Gaming e Ufficio ricordano ognuna il suo tema (look arriva dall'interfaccia: "ufficio" o "gioco").
	// fin331-15: con il disco pieno non dice "ok": la pagina rimette il tema di prima e lo dice, e
	// anche in memoria torna quello di prima (come setAutoUpdate)
	setMu.Lock()
	primaT, primaU := settings.Theme, settings.ThemeOffice
	setMu.Unlock()
	ok := updateSettings(func(s *Settings) {
		if look == "ufficio" || (look == "" && s.Profile == "ufficio") {
			s.ThemeOffice = id
		} else {
			s.Theme = id
		}
	})
	if !ok {
		setMu.Lock()
		settings.Theme, settings.ThemeOffice = primaT, primaU
		setMu.Unlock()
	}
	return salvatoOk(ok)
}

// setLook cambia solo la modalità di Tasso (Gaming o Ufficio): schermate, tema e strumenti
// mostrati. Non tocca il PC (piano energetico, pulizia programmata): quello lo fa setProfile
// alla prima apertura.
func setLook(p string) string {
	if p != "gioco" && p != "ufficio" {
		return "modalità sconosciuta"
	}
	if !modalitaPermessa(p) {
		return trGo(msgModalitaFissa) // ecosistema.go: l'installatore ha messo solo l'altra modalità
	}
	var primaOn bool
	var primaP string
	if !updateSettings(func(s *Settings) {
		primaOn, primaP = s.Onboarded, s.Profile
		s.Onboarded = true
		s.Profile = p
	}) {
		// UFF-01: la scelta non è salvata (al prossimo avvio tornerebbe l'altra modalità senza dirlo):
		// resta la modalità di prima e la pagina lo dice.
		rimettiInMemoria(func(s *Settings) { s.Onboarded, s.Profile = primaOn, primaP })
		return trGo(msgSalvaImpossibile)
	}
	finePrimaConfig() // analisi_viva.go: adesso le letture possono partire
	return "ok"
}

// officeMode: Tasso è in modalità Ufficio (niente giochi, Boost, pannellino né autoclick).
func officeMode() bool {
	setMu.Lock()
	defer setMu.Unlock()
	return settings.Profile == "ufficio"
}

func setSmartAlerts(on bool) string {
	// 3.3.3: se settings.json non si salva, in memoria torna com'era
	var prima *bool
	if !updateSettings(func(s *Settings) { v := on; prima, s.SmartAlerts = s.SmartAlerts, &v }) {
		rimettiInMemoria(func(s *Settings) { s.SmartAlerts = prima })
		return trGo(msgSalvaImpossibile)
	}
	return "ok"
}

// salvatoOk: la risposta dei setter delle impostazioni: "ok" solo se settings.json si è scritto.
func salvatoOk(salvato bool) string {
	if !salvato {
		return trGo(msgSalvaImpossibile)
	}
	return "ok"
}

var (
	setMu    sync.Mutex
	settings = Settings{Mode: "normale"}
	// settingsReadOnly: il file c'era ma non si è potuto leggere; per non perderlo non lo riscrivo.
	settingsReadOnly bool
	// settingsGrezzo: i campi del file come erano scritti. Quelli che questa versione non conosce
	// (scritti da una versione più nuova di Tasso, per esempio prima di tornare indietro) si
	// rimettono nel file a ogni salvataggio (conserva.Scrivi): non si perdono.
	settingsGrezzo conserva.Grezzo
)

func settingsPath() string { return filepath.Join(appDir, "settings.json") }

func loadSettings() {
	b, err := leggiFileApp(settingsPath())
	if errors.Is(err, errPercorsoLink) {
		if fi, e := os.Lstat(settingsPath()); e == nil && èLink(fi) {
			// settings.json stesso è un collegamento o una giunzione (messo da un altro programma):
			// non lo seguo. Prima lo metto da parte rinominandolo (si sposta il collegamento, non il
			// file a cui porta: così, se fosse un caso voluto, non si perde niente), poi riparto
			// dalle impostazioni di base. Dopo il rinomino non c'è più: l'avviso compare una volta sola.
			via := settingsPath() + ".collegamento-" + time.Now().Format("20060102-150405")
			if rinominaApp(settingsPath(), via) == nil {
				scriviAvvio("attenzione: settings.json era un collegamento o una giunzione: messo da parte come " + filepath.Base(via) + ", riparto dalle impostazioni di base")
				go avvisaSettingsLink()
				err = os.ErrNotExist
			} else {
				scriviAvvio("attenzione: settings.json è un collegamento e non si sposta: lo lascio com'è e non salvo")
			}
		} else {
			// il collegamento è più in alto (la cartella dati o logs) o il file porta fuori: come
			// prima, non leggo e non scrivo sopra (sola lettura qui sotto)
			scriviAvvio("attenzione: settings.json passa da un collegamento o una giunzione: non lo leggo e non lo sovrascrivo")
		}
	}
	// errNonVerificato (Windows non sa dire dove porta il file) e file occupato: riprovo qui sotto e,
	// se non basta, sola lettura: le impostazioni non si perdono mai.
	for i := 0; i < 5 && err != nil && !os.IsNotExist(err) && !errors.Is(err, errPercorsoLink); i++ {
		// File occupato un attimo (antivirus, backup): riprovo invece di ripartire da zero.
		time.Sleep(400 * time.Millisecond)
		b, err = leggiFileApp(settingsPath())
	}
	if err != nil && !os.IsNotExist(err) {
		settingsReadOnly = true // non lo sovrascrivo: dentro ci sono le impostazioni originali di Windows
	}
	if err == nil {
		// conserva.Leggi: anche salvato col Blocco note o con PowerShell (BOM UTF-8 o UTF-16), con
		// roba in fondo o troncato (PC spento mentre scriveva): si tiene tutto quello che si legge.
		g, esito := conserva.Leggi(b, &settings)
		settingsGrezzo = g
		if esito != conserva.Intero {
			// File rovinato (in tutto o in parte): lo metto da parte così com'era (dentro c'è il
			// backup delle impostazioni di Windows), senza il webhook in chiaro (segreti.TogliInChiaro).
			pulito, _ := segreti.TogliInChiaro(b)
			_ = scriviFileApp(settingsPath()+".bad", pulito, 0o644)
		}
		daPrima := false
		if esito == conserva.Illeggibile {
			// Niente si legge (per esempio vuoto o pieno di zeri dopo un blackout): prima della
			// partenza da zero provo la copia buona di prima (settings.json.prima, saveSettings).
			if pb, e := leggiFileApp(settingsPath() + ".prima"); e == nil {
				var o Settings
				if g2, es2 := conserva.Leggi(pb, &o); es2 == conserva.Intero {
					settings, settingsGrezzo, esito, daPrima = o, g2, conserva.Recuperato, true
					scriviAvvio("attenzione: settings.json non si legge: messo da parte come settings.json.bad, riprese le impostazioni dalla copia di prima (settings.json.prima)")
				}
			}
		}
		switch esito {
		case conserva.Illeggibile:
			settings = Settings{Mode: "normale"}
			scriviAvvio("attenzione: settings.json non si legge: messo da parte come settings.json.bad, riparto dalle impostazioni di base")
		case conserva.Recuperato:
			// niente reset: le scelte che si leggono restano, il resto prende i valori di base
			if !daPrima {
				scriviAvvio("attenzione: settings.json era rovinato in parte: tenute le scelte leggibili, copia com'era in settings.json.bad")
				// fin331-15: file tagliato a metà: i campi dopo il taglio li riprendo dalla copia buona
				// di prima (settings.json.prima), così nessuna scelta torna ai valori di base. Il file
				// nuovo vince dove si legge (conserva.RiempiTaglio).
				if pb, e := leggiFileApp(settingsPath() + ".prima"); e == nil && settingsGrezzo != nil {
					var o Settings
					if g2, es2 := conserva.Leggi(pb, &o); es2 == conserva.Intero {
						if fatti := conserva.RiempiTaglio(reflect.TypeOf(Settings{}), settingsGrezzo, g2); len(fatti) > 0 {
							if r, e := json.Marshal(settingsGrezzo); e == nil {
								nuove := Settings{Mode: "normale"}
								conserva.Leggi(r, &nuove)
								settings = nuove
								scriviAvvio("settings.json tagliato: ripresi dalla copia di prima (settings.json.prima) " + strconv.Itoa(len(fatti)) + " campi dopo il taglio: " + strings.Join(fatti, ", "))
							}
						}
					}
				}
			}
		}
		if segretiDopoLettura(&settings) && !settingsReadOnly {
			// 3.2: il webhook di Discord era in chiaro (fino alla 3.1): adesso è protetto e il
			// testo in chiaro sparisce subito dal file
			saveSettings()
			scriviAvvio("indirizzo del webhook di Discord protetto con Windows e tolto in chiaro da settings.json")
		}
	}
	togliWebhookCopie()
	if settings.Mode == "" {
		settings.Mode = "normale"
	}
	if settings.LevelsV < 5 {
		// Dalla 2.4: i livelli sono saliti di uno (è nata la Classica).
		if settings.LastClean != nil && settings.LastClean.Level > 0 {
			settings.LastClean.Level++
		}
		settings.LevelsV = 5
		if err == nil {
			saveSettings() // subito, così al prossimo avvio non li alzo di nuovo
		}
	}
	if fixSettingsDefaults() && err == nil && !settingsReadOnly {
		saveSettings() // 3.2: tema dell'Ufficio ritirato già sostituito, non lo rifaccio a ogni avvio
	}
	// Chi arriva da una versione di prima della 3.3 e vedeva la temperatura del processore nel
	// pannellino (o nel report su Discord): nella 3.2 la lettura partiva da sola, dalla 3.3 serve
	// TempCPUSi. Quella scelta l'aveva già fatta lui: la tengo accesa (una volta sola, prima di
	// segnaNovita, che porta NovitaVer a 3.3). Impostazioni salve: l'aggiornamento non la cambia.
	if err == nil && !settingsReadOnly && tempCPUDaTenere(&settings) {
		settings.TempCPUSi = true
		scriviAvvio("aggiornamento: temperatura del processore tenuta accesa (era nel pannellino o nel report di Discord)")
	}
	// 3.3.1 (controllo sw331-12): nella 3.3 l'isola partiva al 30% di trasparenza e, finché non si
	// toccava, le sue impostazioni non si salvavano. Dalla 3.3.1 la base è 0 (nera piena), ma solo per
	// chi installa da zero: chi aveva la 3.3 tiene quello che vedeva (le scelte non cambiano con gli
	// aggiornamenti). Una volta sola: dopo, Dock non è più vuoto.
	// Chi installa da zero (o arriva da prima della 3.3, NovitaVer vuota o 3.2) prende subito la base
	// della 3.3.1 e la salva: al secondo avvio NovitaVer vale "3.3" anche per lui (segnaNovita tiene
	// solo maggiore.minore) e senza questo verrebbe scambiato per uno che aveva la 3.3.
	if !settingsReadOnly && settings.Dock == nil && settings.NovitaVer != "3.3" {
		im := dock.Normalizza(dock.Impostazioni{}, true)
		settings.Dock = &im
		if err == nil {
			saveSettings()
		}
	}
	if err == nil && !settingsReadOnly && settings.Dock == nil && settings.NovitaVer == "3.3" {
		im := dock.Normalizza(dock.Impostazioni{}, true)
		im.Gaming.Trasparenza, im.Ufficio.Trasparenza = 30, 30
		settings.Dock = &im
		scriviAvvio("aggiornamento: isola tenuta al 30% di trasparenza come nella 3.3")
		saveSettings() // scritta una volta nel file: una versione futura senza queste righe non la cambia (fin331-18)
	}
	cambiateNovita := segnaNovita(&settings, appVersion, time.Now())
	if segnaInstallDal(&settings, time.Now()) { // 3.3.2: giorno dell'installazione, per il voto (voto.go)
		cambiateNovita = true
	}
	if segnaNovitaPatch(&settings, appVersion, time.Now()) { // fin331-18: la scheda della 3.3.1 ha i suoi 14 giorni
		cambiateNovita = true
		novitaPatchAppena = err == nil // collaudo 3.3.2 (D-12): aggiornato adesso (non al primissimo avvio)
	}
	if sistemaDateFuture(&settings, time.Now(), true) { // giro 6 (G6-05): caffè, voto e novità salvati nel futuro = oggi
		cambiateNovita = true
	}
	if cambiateNovita && (err == nil || os.IsNotExist(err)) && !settingsReadOnly {
		saveSettings() // la data delle novità si salva subito: il conto dei 14 giorni parte da qui
	}
}

// tempCPUDaTenere: settings.json scritto da una versione di prima della 3.3 (NovitaVer vuota o più
// vecchia) con la temperatura del processore scelta nel pannellino, o con il report su Discord acceso.
func tempCPUDaTenere(s *Settings) bool {
	if s.TempCPUSi || (s.NovitaVer != "" && !verNewer("3.3", s.NovitaVer)) {
		return false
	}
	return (s.OverlayOn && hasStr(s.OverlayItems, "cputemp")) || s.DiscordOn
}

// fixSettingsDefaults mette i valori di partenza dove mancano (temi, avvisi). True se ha portato
// un tema dell'Ufficio ritirato al suo sostituto (da salvare).
func fixSettingsDefaults() (cambiato bool) {
	if !validThemes[settings.Theme] {
		settings.Theme = "tasso"
	}
	if settings.ThemeOffice != "" && !validThemes[settings.ThemeOffice] {
		settings.ThemeOffice = ""
	}
	// 3.2: Salvia e Lavanda non si scelgono più tra i temi, ma restano temi validi (si vedono
	// ancora): chi le ha scelte le tiene. Prima all'avvio diventavano Carta e Perla, ma una scelta
	// valida non si cambia con un aggiornamento (Sergio 3/12).
	if settings.SmartAlerts == nil {
		v := true
		settings.SmartAlerts = &v
	}
	if settings.Alerts == nil {
		settings.Alerts = defaultAlerts()
	} else {
		for _, k := range alertKeys {
			if _, ok := settings.Alerts[k]; !ok {
				settings.Alerts[k] = true
			}
		}
	}
	return cambiato
}

// settingsUltimoOk: l'ultimo saveSettings ha scritto davvero settings.json (false con il disco pieno
// o la cartella dati bloccata: il cambio resta solo in memoria). Si legge sotto setMu.
var (
	settingsUltimoOk    = true
	settingsErrDetto    bool // la riga nel registro si scrive una volta sola
	msgSalvaImpossibile = "Non riesco a salvare la scelta: un altro programma tiene occupato il file di Tasso, oppure il disco è pieno. Riprova tra poco."
	// P11 (3.3.3): com'era non si è salvato su disco, quindi Tasso non cambia niente.
	msgNonSalvoComEra = "Non riesco a salvare com'era: non cambio niente. Libera spazio sul disco e riprova."
)

// segnaSalvataggio: com'è andata la scrittura di settings.json; al primo errore una riga nel registro.
func segnaSalvataggio(ok bool) {
	settingsUltimoOk = ok
	if !ok && !settingsErrDetto {
		settingsErrDetto = true
		scriviAvvio("attenzione: settings.json non si salva (disco pieno o cartella bloccata): le scelte valgono solo fino alla chiusura di Tasso")
	}
}

func impostazioniLeggibili(b []byte) bool {
	var o Settings
	_, esito := conserva.Leggi(b, &o)
	return esito != conserva.Illeggibile
}

// saveSettings scrive le impostazioni. Restituisce true se invece ha ricaricato il file vero
// (era illeggibile all'avvio): chi ha appena fatto un cambio lo deve rifare su quello.
// Se ha scritto davvero lo dice settingsUltimoOk.
func saveSettings() bool {
	if settingsReadOnly {
		// All'avvio il file non si leggeva: prima di scriverci sopra ne salvo una copia.
		old, err := leggiFileApp(settingsPath())
		if err != nil && !os.IsNotExist(err) {
			segnaSalvataggio(false) // non si legge e non ci scrivo sopra: la scelta non è salvata
			return false
		}
		if err == nil {
			pulito, _ := segreti.TogliInChiaro(old) // la copia non tiene il webhook in chiaro
			// 3.3.5: se il file di adesso è rovinato e la copia ".prima" invece è buona, non la perdo
			copia := settingsPath() + ".prima"
			if !impostazioniLeggibili(old) {
				if c, e := leggiFileApp(copia); e == nil && impostazioniLeggibili(c) {
					copia = settingsPath() + ".rovinato"
				}
			}
			_ = scriviFileApp(copia, pulito, 0o644)
			// Il file adesso si legge: quello è quello vero. Lo tengo così com'è invece di
			// sovrascriverlo con le impostazioni di partenza di questa sessione (si perde al massimo
			// l'ultimo cambio fatto adesso, non tutto il resto).
			var o Settings
			if g, esito := conserva.Leggi(old, &o); esito != conserva.Illeggibile {
				settingsGrezzo = g
				segretiDopoLettura(&o) // il file vero, riletto: webhook protetto anche qui
				if o.Mode == "" {
					o.Mode = "normale"
				}
				settings = o
				settingsReadOnly = false
				fixSettingsDefaults()
				return true
			}
		}
		settingsReadOnly = false
	}
	// i campi che questa versione non conosce (scritti da una più nuova) restano nel file
	b, err := conserva.Scrivi(settings, settingsGrezzo)
	if err != nil {
		b, _ = json.MarshalIndent(settings, "", "  ")
	}
	// Scrittura sicura: prima un file temporaneo, poi lo scambio (niente file a metà se il PC si spegne).
	tmp := settingsPath() + ".tmp"
	// sicuro_scrittura.go: niente scritture attraverso collegamenti o giunzioni nella cartella dati.
	// Un .tmp che è un collegamento lo tolgo (si toglie il collegamento, non il file a cui punta);
	// lo scambio finale sostituisce un settings.json collegamento invece di seguirlo.
	if fi, err := os.Lstat(tmp); err == nil && èLink(fi) {
		_ = togliFileApp(tmp) // dalla radice aperta di appDir: niente giunzioni (file_sicuro.go)
	}
	// Il file a parte si forza sul disco (Sync) prima dello scambio: senza, dopo un blackout il nome
	// nuovo poteva esserci già ma il contenuto no (file vuoto: Tasso ripartiva da zero).
	if scriviSyncApp(tmp, b) != nil {
		segnaSalvataggio(false) // disco pieno o cartella bloccata: il file vero resta com'era
	} else {
		// Copia buona di prima (settings.json.prima): se il file nuovo si rovinasse, loadSettings
		// riparte da lì invece che dalle impostazioni di base. Solo se quella di adesso è un JSON
		// intero, e mai con il webhook in chiaro.
		if old, err := leggiFileApp(settingsPath()); err == nil && json.Valid(bytes.TrimPrefix(old, []byte("\xef\xbb\xbf"))) {
			pulito, _ := segreti.TogliInChiaro(old)
			_ = scriviFileApp(settingsPath()+".prima", pulito, 0o644)
		}
		ok := true
		err := rinominaApp(tmp, settingsPath())
		for i := 0; i < 5 && err != nil && settingsUltimoOk; i++ { // 3.3.5: occupato un attimo (antivirus, backup)
			time.Sleep(150 * time.Millisecond)
			err = rinominaApp(tmp, settingsPath())
		}
		if err != nil {
			ok = scriviFileApp(settingsPath(), b, 0o644) == nil
			_ = togliFileApp(tmp)
		}
		segnaSalvataggio(ok)
	}
	return false
}

// scriviSyncApp: un file nuovo nella cartella dati (dalla radice aperta, niente collegamenti), scritto
// e forzato sul disco prima di chiuderlo.
func scriviSyncApp(path string, b []byte) error {
	_ = togliFileApp(path)
	f, err := creaNuovoApp(path, 0o644)
	if err != nil {
		return err
	}
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = togliFileApp(path)
	}
	return err
}

func getSettings() map[string]interface{} {
	setMu.Lock()
	defer setMu.Unlock()
	b, _ := json.Marshal(settings)
	m := map[string]interface{}{}
	_ = json.Unmarshal(b, &m)
	// Il token del bot (anche se protetto) non va mai all'interfaccia: basta sapere se c'è.
	// Il webhook neanche: la finestra vede l'indirizzo senza il token (setDiscord lo riconosce).
	m["discordWebhook"] = segreti.Maschera(settings.DiscordWebhook)
	delete(m, "discordWebhookEnc")
	m["autoGameAll"] = autoGameForAll(&settings) // i giochi senza una loro potenza vanno in Gaming
	delete(m, "discordBot")
	delete(m, "vault")
	return m
}

// updateSettings fa il cambio e lo salva. Restituisce false se settings.json non si è potuto
// scrivere (disco pieno): il cambio vale solo fino alla chiusura di Tasso. Chi risponde "ok" alla
// finestra lo deve guardare (msgSalvaImpossibile); gli altri possono ignorarlo.
func updateSettings(f func(s *Settings)) bool {
	setMu.Lock()
	defer setMu.Unlock()
	f(&settings)
	if saveSettings() {
		f(&settings) // rifaccio il cambio sulle impostazioni vere appena ricaricate
		saveSettings()
	}
	return settingsUltimoOk
}

// rimettiInMemoria (correzioni-2, UFF-01 e BUG-C2-02): una scelta fatta nella pagina non si è salvata in
// settings.json (disco pieno, file che non si legge). In memoria torna il valore di prima, così Tasso
// fa quello che la pagina continua a mostrare; la pagina mostra il messaggio (msgSalvaImpossibile).
func rimettiInMemoria(f func(s *Settings)) {
	setMu.Lock()
	f(&settings)
	setMu.Unlock()
}

// setShowAll, setCoverInternet, setAutoUpdate: se settings.json non si salva (disco pieno) in
// memoria torna il valore di prima, così Tasso in questa sessione fa quello che mostra la pagina.
func setShowAll(on bool) string {
	var prima bool
	if updateSettings(func(s *Settings) { prima, s.ShowAll = s.ShowAll, on }) {
		return "ok"
	}
	setMu.Lock()
	settings.ShowAll = prima
	setMu.Unlock()
	return trGo(msgSalvaImpossibile)
}

func setCoverInternet(on bool) string {
	var prima bool
	if updateSettings(func(s *Settings) { prima, s.CoverInternet = s.CoverInternet, on }) {
		return "ok"
	}
	setMu.Lock()
	settings.CoverInternet = prima
	setMu.Unlock()
	return trGo(msgSalvaImpossibile)
}

func setAutoUpdate(on bool) string {
	var prima bool
	if updateSettings(func(s *Settings) { prima, s.NoAutoUpdate = s.NoAutoUpdate, !on }) {
		return "ok"
	}
	setMu.Lock()
	settings.NoAutoUpdate = prima
	setMu.Unlock()
	return trGo(msgSalvaImpossibile)
}

// setHwinfoAuto: "Avvia HWiNFO da solo per le temperature" (giro 4, hwinfo_auto_windows.go).
func setHwinfoAuto(on bool) string {
	var prima bool
	if updateSettings(func(s *Settings) { prima, s.NoHwinfoAuto = s.NoHwinfoAuto, !on }) {
		return "ok"
	}
	setMu.Lock()
	settings.NoHwinfoAuto = prima
	setMu.Unlock()
	return trGo(msgSalvaImpossibile)
}

// setProfile applica il profilo scelto alla prima apertura (gioco, ufficio, entrambi).
func setProfile(p string) string {
	switch p {
	case "gioco", "ufficio", "entrambi":
	default:
		return "profilo sconosciuto"
	}
	if !modalitaPermessa(p) {
		return trGo(msgModalitaFissa) // ecosistema.go: l'installatore ha messo solo l'altra modalità
	}
	if !updateSettings(func(s *Settings) {
		s.Onboarded = true
		s.Profile = p
	}) {
		return trGo(msgSalvaImpossibile) // fin331-15: disco pieno, la scelta non è salvata: la pagina lo dice e resta qui
	}
	finePrimaConfig() // analisi_viva.go: dopo Continua partono le letture rimandate
	lookChanged(p == "ufficio")
	if r := profiloPC(p); r != "ok" {
		return "ok:" + r // la scelta è salvata, ma la pulizia programmata non si è accesa: la pagina lo dice
	}
	return "ok"
}

// profiloPC: la parte di setProfile che regola il PC (modalità e pulizia settimanale). La usa
// anche la prima apertura dopo l'installatore, che la scelta l'ha già fatta (ecosistema.go).
// La modalità di Tasso cambia solo cosa vedi: con Gaming il PC non si tocca per niente (piano
// energetico, risparmio energia di Windows 11 e notifiche restano come sono). Gaming e FPS li mette
// il Boost, solo mentre giochi. La pulizia programmata non si tocca mai, in nessuna modalità:
// di base è spenta (decisione di Sergio, prova sul PC vero di Tasso 3.2) e chi l'aveva già accesa
// in una versione di prima la tiene com'è. Restituisce sempre "ok".
func profiloPC(p string) string {
	setMu.Lock()
	prima := settings.Mode
	setMu.Unlock()
	if m := modoPrimoAvvio(p, prima); m != "" {
		go func() { defer guard("settings.go:setMode"); setMode(m) }()
	}
	return "ok"
}

// modoPrimoAvvio: la modalità del PC da mettere alla prima scelta del profilo ("" = non toccare).
// Gaming: mai niente (nemmeno lo script Normale, che rimetterebbe la modalità risparmio energia
// di Windows 11 su Bilanciato). Ufficio ed entrambi: Normale SOLO se Tasso aveva messo una modalità
// sua (Gaming, FPS, Film, Silenzioso...). Su un PC appena installato (Mode "normale" di base) non si
// cambia niente: piano energetico, notifiche e tempi dello schermo restano della persona (grande-1 M1).
func modoPrimoAvvio(profilo, modoAttuale string) string {
	switch profilo {
	case "ufficio", "entrambi":
		if _, ok := modeScripts[modoAttuale]; ok && modoAttuale != "normale" {
			return "normale"
		}
	}
	return ""
}

// sysExe: i programmi di Windows (schtasks, powercfg, taskkill, shutdown, powershell...) li avvio
// sempre dalla cartella di sistema, mai da un'altra cartella del PATH dove qualcuno potrebbe
// averne messo uno finto (Tasso gira come amministratore).
func sysExe(name string) string {
	if strings.ContainsAny(name, `\/:`) {
		return name
	}
	sys, err := windows.GetSystemDirectory()
	if err != nil || sys == "" {
		return name
	}
	p := filepath.Join(sys, name)
	if strings.EqualFold(name, "powershell.exe") {
		p = filepath.Join(sys, "WindowsPowerShell", "v1.0", "powershell.exe")
	}
	if fileExists(p) {
		return p
	}
	return name
}

// runHiddenTimeout è come runHidden ma chiude il programma se ci mette troppo (es. nvidia-smi bloccato).
func runHiddenTimeout(d time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	cmd := exec.CommandContext(ctx, sysExe(name), args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func runHidden(name string, args ...string) (string, error) {
	cmd := exec.Command(sysExe(name), args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

const (
	// nomi della 3.2 e prima (uno per tutto il PC): restano solo per toglierli (migraAttivitaVecchie)
	taskAvvioVecchia = "Avvio con Windows"
	taskWeekVecchia  = "Pulizia settimanale"
)

// taskExeOK: in questa apertura di Tasso la copia in Programmi è già a posto (non la rileggo:
// sono due file da ~40 MB ogni volta).
var (
	taskExeMu sync.Mutex
	taskExeOK string
)

// taskExe: le attività pianificate partono con i permessi da amministratore, quindi non
// devono puntare a una cartella dove chiunque può scrivere (es. Download). Copio Tasso.exe
// in Programmi\Tasso, che solo un amministratore può modificare, e uso quella copia.
// Se la copia non si può fare restituisce "": meglio nessuna attività che una che fa partire
// come amministratore un file che chiunque può sostituire.
// Accanto alla copia c'è VERSIONE: non rimetto mai una versione vecchia sopra una più nuova
// (es. dopo un aggiornamento fatto dalla copia in Programmi).
func taskExe() string {
	taskExeMu.Lock()
	defer taskExeMu.Unlock()
	if taskExeOK != "" && fileExists(taskExeOK) {
		return taskExeOK
	}
	r := taskExeCheck()
	if r != "" {
		taskExeOK = r
	}
	debug.FreeOSMemory() // restituisco subito a Windows la memoria usata per confrontare i file
	return r
}

func taskExeCheck() string {
	if programFilesDir() == "" || exePath == "" {
		return ""
	}
	dir := cartellaTasso() // C:\Program Files\Tasso, o la cartella dell'installatore dentro Programmi (ecosistema.go)
	dst := filepath.Join(dir, "Tasso.exe")
	if strings.EqualFold(filepath.Clean(exePath), dst) {
		return dst
	}
	verFile := filepath.Join(dir, "VERSIONE")
	if fileExists(dst) {
		if v, err := os.ReadFile(verFile); err == nil && verNewer(strings.TrimSpace(string(v)), appVersion) {
			return dst
		}
	}
	src, err := readSelfExe()
	if err != nil {
		return existingOr(dst)
	}
	if old, err := os.ReadFile(dst); err == nil && bytes.Equal(old, src) {
		_ = os.WriteFile(verFile, []byte(appVersion), 0o644)
		return dst
	}
	if os.MkdirAll(dir, 0o755) != nil {
		return ""
	}
	// La copia in Programmi la avviano le attività di Windows da amministratore: ci metto solo un
	// Tasso con la firma digitale di Sergio Tassoni (Certum). Tasso.exe nella cartella dove l'hai
	// estratto lo potrebbe scambiare un altro programma mentre parte.
	// "prova-non-firmata" (copiare anche un Tasso senza firma) vale solo nella build di prova.
	// Un Tasso senza nessuna firma dentro non si controlla nemmeno: prima a ogni apertura si
	// copiavano 40 MB in Programmi e partiva un PowerShell (più volte), per arrivare sempre a "no".
	provaNonFirmata := apertura.BuildCollaudo && fileExists(filepath.Join(dir, "prova-non-firmata"))
	if !provaNonFirmata && (!byteHannoFirma(src) || !copiaFirmata(src)) {
		return existingOr(dst)
	}
	if installProgramCopy(dir, src, appVersion) != nil {
		return existingOr(dst)
	}
	return dst
}

func existingOr(dst string) string {
	if fileExists(dst) {
		return dst
	}
	return ""
}

var progCopyMu sync.Mutex

// installProgramCopy mette exe in Programmi\Tasso\Tasso.exe (prima in un file a parte, poi lo scambia)
// e scrive la versione in VERSIONE.
func installProgramCopy(dir string, exe []byte, ver string) error {
	progCopyMu.Lock()
	defer progCopyMu.Unlock()
	dst := filepath.Join(dir, "Tasso.exe")
	tmp := dst + ".new"
	if err := os.WriteFile(tmp, exe, 0o755); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	old := dst + ".old"
	_ = os.Remove(old)
	if fileExists(dst) {
		// Se la copia in Programmi è aperta (Tasso partito da lì) la rinomino: Windows lo permette.
		if err := os.Rename(dst, old); err != nil {
			_ = os.Remove(tmp)
			return err
		}
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Rename(old, dst)
		_ = os.Remove(tmp)
		return err
	}
	_ = os.Remove(old) // se è in uso resta lì e si toglie la volta dopo
	return os.WriteFile(filepath.Join(dir, "VERSIONE"), []byte(ver), 0o644)
}

// logonTaskScript crea un'attività che parte quando entri in Windows: anche a batteria,
// senza essere chiusa se stacchi il caricatore e senza tempo massimo (schtasks da solo
// metterebbe "solo con la corrente" e "chiudi dopo 3 giorni").
const logonTaskScript = `
try {
  $who = [Security.Principal.WindowsIdentity]::GetCurrent().Name
  $act = New-ScheduledTaskAction -Execute ([string]$A.exe) -Argument ([string]$A.arg)
  $trg = New-ScheduledTaskTrigger -AtLogOn -User $who
  $set = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit ([TimeSpan]::Zero) -MultipleInstances IgnoreNew
  $prn = New-ScheduledTaskPrincipal -UserId $who -LogonType Interactive -RunLevel Highest
  Register-ScheduledTask -TaskPath '\Tasso\' -TaskName ([string]$A.name) -Action $act -Trigger $trg -Settings $set -Principal $prn -Force -ErrorAction Stop | Out-Null
  Say 'TASK_OK'
} catch { Say ('Errore: ' + $_.Exception.Message) }
`

// createLogonTask: name è il nome dentro la cartella Tasso (es. "Avvio con Windows").
func createLogonTask(name, arg string) bool {
	exe := taskExe()
	if exe == "" {
		return false
	}
	ok := false
	runPSArgs(logonTaskScript, map[string]string{"name": name, "exe": exe, "arg": arg}, 2*time.Minute, func(m string) {
		if m == "TASK_OK" {
			ok = true
		}
	})
	return ok
}

func setAutostart(on bool) string {
	if on {
		if !createLogonTask(nomeAttivita(taskAvvioVecchia), "--min") {
			if taskExe() == "" {
				_, _ = runHidden("schtasks.exe", "/Delete", "/TN", taskAvvio(), "/F")
			}
			return "Non sono riuscito a impostare l'avvio con Windows."
		}
	} else if !togliAttivita(taskAvvio()) {
		// 3.3.3: prima l'errore si ignorava e la pagina diceva "spento" con l'attività ancora lì
		return "Non sono riuscito a togliere l'avvio con Windows: riprova."
	}
	// 3.3.3: se settings.json non si salva, in memoria torna il valore di prima e la pagina lo dice
	var prima bool
	if !updateSettings(func(s *Settings) { prima, s.Autostart = s.Autostart, on }) {
		rimettiInMemoria(func(s *Settings) { s.Autostart = prima })
		// 3.3.3: anche Windows torna com'era, così attività e scelta salvata vanno d'accordo
		if prima != on {
			if prima {
				_ = createLogonTask(nomeAttivita(taskAvvioVecchia), "--min")
			} else {
				_ = togliAttivita(taskAvvio())
			}
		}
		profileTask(profileIsOn())
		return trGo(msgSalvaImpossibile)
	}
	if !on {
		togliAttivitaVecchieMie(false) // 3.3.3: anche quella col nome di prima (senza SID), se è mia
	}
	profileTask(profileIsOn())
	return "ok"
}

// attivitaMu: chi cambia le attività pianificate, uno alla volta (interruttori della pagina e refreshScheduledTasks).
var attivitaMu sync.Mutex

// refreshScheduledTasks aggiorna il percorso di Tasso.exe nelle attività pianificate,
// nel caso il file sia stato spostato.
func refreshScheduledTasks() {
	time.Sleep(3 * time.Second)
	// \Tasso\Apri Tasso: apre Tasso da amministratore senza chiedere (apri_admin.go). Dal 3/12 solo
	// se l'utente ha risposto Sì alla domanda (apri_senza_uac.go); con No si toglie.
	func() {
		defer guard("apri-admin")
		aperturaAllAvvio()
	}()
	// 3.3.5: insieme agli interruttori (bgCall "sched"): uno spento in questi secondi si riaccendeva da solo
	attivitaMu.Lock()
	defer attivitaMu.Unlock()
	setMu.Lock()
	a, w, p := settings.Autostart, settings.Weekly, settings.Paused
	setMu.Unlock()
	if p {
		return
	}
	// Riscrivo un'attività (PowerShell Register-ScheduledTask) solo se non è già a posto: prima
	// succedeva a ogni apertura di Tasso, anche all'accensione del PC.
	if a && !attivitaTassoGiusta(nomeAttivita(taskAvvioVecchia), taskExe(), "--min") {
		setAutostart(true)
	}
	if w {
		// anche il calendario (giorno, ora, ogni 1 o 2 settimane): se un cambio non era riuscito a
		// riscrivere l'attività, all'apertura dopo si sistema, invece di restare col giorno vecchio
		day, hour, level, every := weeklyPlan()
		giorni := []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}
		xml := attivitaTassoXML(nomeAttivita(taskWeekVecchia))
		g, o, n, ok := apertura.Settimanale(xml)
		// sorpresa-20: le attività fatte prima con IgnoreNew si rifanno con Parallel (giorno, ora e
		// livello restano quelli scelti): con IgnoreNew un Tasso rimasto aperto faceva saltare la pulizia.
		if !ok || g != giorni[day] || o != hour || n != every || !weeklyParallela(xml) ||
			!attivitaTassoGiusta(nomeAttivita(taskWeekVecchia), taskExe(), fmt.Sprintf("--auto=%d --min --scheduled", level)) {
			setWeekly(true)
		}
	}
	if a && attivitaTassoXML(nomeAttivita(taskProfiloVecchia)) != "" {
		profileTask(false) // con l'avvio con Windows acceso il Profilo gioco lo fa Tasso stesso
	}
	if profileIsOn() && !a {
		arg := "--profile"
		if p := profileCopy(); p.AutoGame || p.Overlay {
			arg = "--min"
		}
		if !attivitaTassoGiusta(nomeAttivita(taskProfiloVecchia), taskExe(), arg) {
			profileTask(true)
		}
	}
	// 3.3: le attività col nome di prima (una per tutto il PC) di questo utente: le sue nuove ci
	// sono già (o la scelta è spenta), quindi la vecchia non serve più e non deve partire due volte.
	togliAttivitaVecchieMie(false)
}

// avvisaSettingsLink: una volta sola (il salvataggio sostituisce il collegamento con un file vero),
// appena c'è l'icona vicino all'orologio.
func avvisaSettingsLink() {
	defer guard("avvisaSettingsLink")
	for i := 0; i < 120 && trayHwnd.Load() == 0; i++ {
		time.Sleep(500 * time.Millisecond)
	}
	trayAvviso("Tasso", "Il file delle impostazioni di Tasso era stato cambiato da un altro programma: per sicurezza riparto dalle impostazioni di base. Controlla le tue scelte in Tasso.", false)
}

// segretiDopoLettura: dopo aver letto settings.json. Il webhook di Discord in chiaro (fino alla
// 3.1) si protegge con Windows (DPAPI) e si toglie; quello protetto si sblocca in memoria.
// true = il file va riscritto (c'era il testo in chiaro).
func segretiDopoLettura(s *Settings) bool {
	chiaro, enc, cambiato := segreti.Migra(s.DiscordWebhookVecchio, s.DiscordWebhookEnc, protectString, unprotectString)
	if cambiato && enc == "" {
		// Windows non ha protetto: vale solo per adesso, in chiaro su disco non torna
		scriviAvvio("attenzione: Windows non ha protetto l'indirizzo del webhook di Discord: lo tengo solo finché Tasso è aperto (va incollato di nuovo)")
	}
	s.DiscordWebhook, s.DiscordWebhookEnc, s.DiscordWebhookVecchio = chiaro, enc, ""
	return cambiato
}

// togliWebhookCopie: le copie di settings.json fatte da Tasso (.prima, .bad, .tmp) non devono
// tenere il webhook in chiaro delle versioni di prima.
func togliWebhookCopie() {
	for _, suf := range []string{".prima", ".bad", ".tmp"} {
		p := settingsPath() + suf
		b, err := leggiFileApp(p)
		if err != nil {
			continue
		}
		if pulito, ok := segreti.TogliInChiaro(b); ok {
			_ = scriviFileApp(p, pulito, 0o644)
		}
	}
}
