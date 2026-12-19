//go:build windows

package traduce

// Parte Windows della traduzione dentro il gioco: il piccolo server sul PC a cui il gioco chiede
// le traduzioni, l'installazione dalla procedura "Traduzione gioco" e le correzioni dell'IA.

import (
	"archive/zip"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	postiServer   = make(chan struct{}, 4) // al massimo 4 traduzioni insieme per il gioco
	muModRecenti  sync.Mutex
	modRecenti    = map[string]modRiga{}              // inglese (anche ripulito) → gioco e testo esatto chiesto
	modCorrezioni = map[string]map[string][2]string{} // chiave → inglese → [bozza, corretta]
	modRichieste  atomic.Int64
	modAvvio      sync.Once
)

// giocoInFile: il gioco è tradotto dai file (non serve la sovrimpressione).
func giocoInFile(cartella string) bool {
	if cartella == "" {
		return false
	}
	_, ok := leggiManifesto(baseDi(chiaveGioco(cartella)), chiaveGioco(cartella))
	return ok
}

// avviaServerModGioco: solo su 127.0.0.1, nessuno da fuori dal PC può collegarsi.
func avviaServerModGioco() {
	modAvvio.Do(func() {
		go func() {
			defer guard("server-gioco")
			mux := http.NewServeMux()
			mux.HandleFunc("/gioco/", rispondiAlGioco)
			l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", portaModGioco))
			if err != nil {
				logErrore("server-gioco", err, nil)
				return
			}
			srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
			_ = srv.Serve(l)
		}()
		go cicloCorrezioniFile()
	})
}

func rispondiAlGioco(w http.ResponseWriter, r *http.Request) {
	defer guard("risposta-gioco")
	// solo XUnity dentro un gioco di questo PC: niente richieste da pagine web (Origin, Referer,
	// Sec-Fetch-Site) né da indirizzi diversi, e solo con il segreto scritto nella sua configurazione
	if r.Header.Get("Origin") != "" || r.Header.Get("Referer") != "" || r.Header.Get("Sec-Fetch-Site") != "" ||
		r.Host != fmt.Sprintf("127.0.0.1:%d", portaModGioco) {
		http.Error(w, "no", http.StatusForbidden)
		return
	}
	if InUfficio.Load() { // modalità Ufficio: niente traduzione dei giochi
		http.Error(w, "ufficio", http.StatusServiceUnavailable)
		return
	}
	parti := strings.Split(strings.TrimPrefix(r.URL.Path, "/gioco/"), "/")
	if len(parti) != 2 {
		http.Error(w, "no", http.StatusForbidden)
		return
	}
	chiave := parti[0]
	if chiave == "" || chiave == "." || chiave == ".." || strings.ContainsAny(chiave, `\/:`) {
		http.Error(w, "no", http.StatusForbidden) // solo nomi di cartella, mai percorsi
		return
	}
	m, ok := leggiManifesto(baseDi(chiave), chiave)
	if !ok || m.Token == "" || subtle.ConstantTimeCompare([]byte(parti[1]), []byte(m.Token)) != 1 {
		http.Error(w, "no", http.StatusForbidden)
		return
	}
	testo := r.URL.Query().Get("text")
	if testo == "" || len([]rune(testo)) > 1000 {
		http.Error(w, "vuoto o troppo lungo", http.StatusBadRequest)
		return
	}
	postiServer <- struct{}{}
	defer func() { <-postiServer }()
	if traduttore == nil || !mozOK.Load() {
		http.Error(w, "traduttore non pronto", http.StatusServiceUnavailable)
		return
	}
	// sempre la libreria di questo gioco (anche se la sovrimpressione ne ha aperta un'altra)
	traduttore.ApriLibreria(fileLibreriaGioco(m.Cartella, m.Gioco, nomeRiconosciuto(m.Cartella)))
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	// le frasi lunghe sono dialoghi (contesto, nomi dei personaggi), le corte scritte di menu
	dialogo := len([]rune(testo)) >= 40 || strings.Contains(testo, ". ")
	// le lingue scelte quando hai installato la traduzione in questo gioco, non quelle di adesso
	da, a := lingueMod(m)
	ris := traduttore.TraduciPer(ctx, testo, dialogo, da, a)
	if ris.Errore != "" || ris.Tradotto == "" {
		http.Error(w, "non tradotto", http.StatusInternalServerError)
		return
	}
	modRichieste.Add(1)
	contaRichiestaGioco(chiave)
	muModRecenti.Lock()
	if len(modRecenti) > 20000 {
		modRecenti = map[string]modRiga{}
	}
	riga := modRiga{chiave, testo}
	modRecenti[strings.TrimSpace(testo)] = riga
	modRecenti[strings.Join(strings.Fields(testo), " ")] = riga
	modRecenti[pulisciFile(testo)] = riga // come la chiama il correttore (’ → ', a capo → spazio)
	muModRecenti.Unlock()
	emetti("riga", map[string]string{"originale": testo, "tradotto": ris.Tradotto, "motore": "nel gioco"})
	registraRigaGioco(chiave, testo, ris.Tradotto)
	ris.Motore = testoTasso("nel gioco", "in the game")
	aggiungiCronologia(ris, true)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(ris.Tradotto))
}

// modCorretta: l'IA ha migliorato una frase. Se l'aveva chiesta un gioco, la cambio nel suo file.
func modCorretta(inglese, bozza, corretta string) {
	muModRecenti.Lock()
	defer muModRecenti.Unlock()
	r, ok := modRecenti[strings.TrimSpace(inglese)]
	if !ok {
		r, ok = modRecenti[pulisciFile(inglese)]
	}
	if !ok {
		return
	}
	if modCorrezioni[r.chiave] == nil {
		modCorrezioni[r.chiave] = map[string][2]string{}
	}
	// nel file di XUnity la riga ha il testo esatto chiesto dal gioco, non quello ripulito
	modCorrezioni[r.chiave][r.grezzo] = [2]string{bozza, corretta}
}

// modRiga: quale gioco ha chiesto una frase e con quale testo esatto.
type modRiga struct{ chiave, grezzo string }

// cicloCorrezioniFile: scrivo le correzioni quando il gioco è chiuso (mentre gira, XUnity tiene
// il file aperto e lo riscrive lui).
func cicloCorrezioniFile() {
	defer guard("correzioni-file")
	controllaModInstallate()
	for {
		time.Sleep(20 * time.Second)
		controllaModInstallate()
		muModRecenti.Lock()
		lavoro := modCorrezioni
		modCorrezioni = map[string]map[string][2]string{}
		muModRecenti.Unlock()
		for chiave, corr := range lavoro {
			m, ok := leggiManifesto(baseDi(chiave), chiave)
			if !ok {
				continue
			}
			if processoAperto(m.Exe) {
				rimettiCorrezioni(chiave, corr)
				continue
			}
			_, a := lingueMod(m)
			// XUnity scrive nella cartella della sua lingua (zh-CN, zh-TW, no...), non nel codice di Tasso
			rel := filepath.Join("BepInEx", "Translation", codiceXUnity(a), "Text", "_AutoGeneratedTranslations.txt")
			file := filepath.Join(m.Cartella, rel)
			// 3.3.3: un link o una giunzione nel percorso: non scrivo e non riprovo (riprovare non serve)
			if !percorsoSenzaLink(m.Cartella) || !senzaLink(m.Cartella, rel) {
				continue
			}
			if _, err := CorreggiFileXUnity(file, corr); err != nil && !os.IsNotExist(err) {
				rimettiCorrezioni(chiave, corr)
			}
		}
	}
}

// lingueMod: le lingue della traduzione dentro il gioco (quelle dell'installazione; i manifesti
// delle versioni di prima non le hanno: allora le lingue scelte adesso).
func lingueMod(m ManifestoMod) (string, string) {
	da, a := m.Lingue[0], m.Lingue[1]
	if da == "" || da == "auto" || a == "" {
		da, a = coppiaDelGioco(chiaveGioco(m.Cartella))
	}
	return da, a
}

// coppiaDelGioco: come coppiaAttiva, ma con "Riconosci da solo" vale la lingua vista in QUESTO
// gioco (o l'inglese), mai quella riconosciuta in un altro gioco della stessa sessione.
func coppiaDelGioco(chiave string) (string, string) {
	i := leggiImp()
	da, a := i.LinguaDa, linguaArrivo(i)
	if da == "" || da == "auto" {
		da = "en"
		if v := linguaVista(chiave); v != "" {
			da = v
		}
	}
	return da, a
}

func rimettiCorrezioni(chiave string, corr map[string][2]string) {
	muModRecenti.Lock()
	defer muModRecenti.Unlock()
	if modCorrezioni[chiave] == nil {
		modCorrezioni[chiave] = map[string][2]string{}
	}
	for k, v := range corr {
		if _, gia := modCorrezioni[chiave][k]; !gia {
			modCorrezioni[chiave][k] = v
		}
	}
}

// processoAperto: c'è un processo con questo nome di exe.
func processoAperto(exe string) bool {
	if exe == "" {
		return false
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		if strings.EqualFold(windows.UTF16ToString(pe.ExeFile[:]), exe) {
			return true
		}
	}
	return false
}

// muInstalla: una sola installazione (o rimozione) della traduzione dentro un gioco alla volta.
var muInstalla sync.Mutex

// applicaModGioco: passi veri della procedura "Traduzione gioco" quando si sceglie "dentro il gioco".
// Regola: niente dentro i giochi con anti-cheat, mai (nemmeno se l'utente accetta il rischio):
// per quei giochi si traduce solo lo schermo.
func applicaModGioco(nome, cartella string) {
	defer func() {
		if r := recover(); r != nil {
			logErrore("applica-mod", r, debug.Stack())
			emetti("guidata", map[string]any{"nome": nome, "errore": "Errore inatteso: riprova (dettagli in logs\\crash.txt)."})
		}
	}()
	if !muInstalla.TryLock() {
		emetti("guidata", map[string]any{"nome": nome, "errore": "Sto già installando la traduzione in un gioco: aspetta che finisca."})
		return
	}
	defer muInstalla.Unlock()
	fermaUnreal.Store(false) // un "Ferma" vale solo per l'installazione partita dopo di lui
	passo := func(p int, testo string) {
		emetti("guidata", map[string]any{"nome": nome, "percento": p, "testo": testo})
	}
	fallito := func(testo string) {
		emetti("guidata", map[string]any{"nome": nome, "errore": testo})
	}
	passo(3, "Controllo il gioco…")
	if tipo, _ := TipoUnity(cartella); tipo == "" && CartellaPaksUnreal(cartella) != "" {
		if haAntiCheat(cartella) {
			applicaTraduzione(nome, cartella)
			return
		}
		if ok, motivo := UnrealPossibile(cartella); !ok {
			emetti("guidata", map[string]any{"nome": nome, "percento": 4, "testo": "Dentro il gioco non si può (" + motivo + "): lo traduco sullo schermo."})
			applicaTraduzione(nome, cartella)
			return
		}
		if _, a := coppiaAttiva(); (GiocoHaLingua(CartellaPaksUnreal(cartella), a) || LinguaUfficialeNota(cartella, a)) && !forzaPerProva("TASSO_FORZA_FILE") {
			// Il controllo può sbagliare (file della lingua quasi vuoti): lo dico, ma la traduzione
			// dello schermo parte lo stesso, così non resti mai senza niente.
			emetti("guidata", map[string]any{"nome": nome, "percento": 4, "testo": nome + " sembra avere già la sua traduzione nella lingua che vuoi: prova a sceglierla nelle impostazioni del gioco (di solito Opzioni → Lingua). Intanto lo traduco sullo schermo."})
			applicaTraduzione(nome, cartella)
			return
		}
		if !forzaPerProva("TASSO_FILE_UNREAL") {
			// 24/11: provato dal vivo su PC Cafe Simulator (Unreal 5 con IoStore): il gioco non
			// carica il file aggiunto in Paks\~mods, nemmeno con i suoi testi ufficiali dentro.
			// Finché non funziona in un gioco vero resta spento: traduco sullo schermo
			applicaTraduzione(nome, cartella)
			return
		}
		applicaModUnreal(nome, cartella, false, passo, fallito)
		return
	}
	if haAntiCheat(cartella) {
		// mai file aggiunti a un gioco con l'anti-imbroglio: passo alla traduzione dello schermo
		applicaTraduzione(nome, cartella)
		return
	}
	if ok, motivo := ModPossibile(cartella); !ok {
		emetti("guidata", map[string]any{"nome": nome, "percento": 4, "testo": "Dentro il gioco non si può (" + motivo + "): lo traduco sullo schermo."})
		applicaTraduzione(nome, cartella)
		return
	}
	tipo, exe := TipoUnity(cartella)
	if tipo == "" {
		fallito(nome + " non è fatto con Unity: per ora so tradurre dai file solo i giochi Unity. Usa la traduzione dello schermo, funziona lo stesso.")
		return
	}
	if processoAperto(exe) {
		fallito("Chiudi " + nome + " e riprova: con il gioco aperto non posso aggiungere i file.")
		return
	}
	// traduzione messa dalla 3.1.1 (elenco senza firma): la tolgo prima, altrimenti il suo BepInEx
	// sembrerebbe una mod dell'utente
	if _, motivo := togliVecchiaSeCe(cartella); motivo != "" {
		fallito(trTasso("Non riesco a togliere la traduzione messa dalla versione di prima: ") + motivo)
		return
	}
	if g := ModGiaPresenti(cartella); g != "" {
		fallito(nome + " ha già delle mod installate (" + g + "): per sicurezza non lo tocco. Usa la traduzione dello schermo.")
		return
	}
	if e := aspettaMotore(); e != "" {
		fallito(e + ", poi riprova.")
		return
	}
	zips := []FileDaScaricare{zipBepInExMono, zipXUnityMono}
	if tipo == "il2cpp" {
		zips = []FileDaScaricare{zipBepInExIL2CPP, zipXUnityIL2CPP}
	}
	dir := filepath.Join(baseCopie(), "mod") // cartella protetta dentro Tasso: nessuno cambia gli zip prima che li usi
	var tot int64
	for _, z := range zips {
		tot += z.Byte
	}
	passo(8, fmt.Sprintf("Scarico gli strumenti della traduzione dentro il gioco (%.0f MB, una volta sola)…", float64(tot)/1048576))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	if err := scaricaTutti(ctx, dir, zips, func(fatti, totale int64) {
		if totale > 0 {
			passo(8+int(50*fatti/totale), fmt.Sprintf("Scarico la traduzione dentro il gioco… %d%%", 100*fatti/totale))
		}
	}); err != nil {
		fallito("Scaricamento non riuscito: " + erroreScaricaPerUtente("mod", err)) // 3.3.3: frase semplice, il dettaglio nel registro
		return
	}
	// fin331-06: l'avviso sull'antivirus, prima di aggiungere i file (si legge mentre si prepara la copia)
	passo(60, msgAntivirusMod)
	time.Sleep(3 * time.Second)
	passo(62, "Faccio la copia di sicurezza e aggiungo i file accanto al gioco…")
	var percorsi []string
	for _, z := range zips {
		percorsi = append(percorsi, filepath.Join(dir, z.Nome))
	}
	chiave := chiaveGioco(cartella)
	da, a := coppiaDelGioco(chiave)
	if da == "auto" || da == "" {
		da = "en"
	}
	if da == a {
		// "Riconosci da solo" verso la stessa lingua del gioco (o non ancora riconosciuta)
		fallito("Le scritte del gioco e la lingua che vuoi sono uguali (" + nomeLingua(a) + "): scegli la lingua del gioco al passo 1 e riprova.")
		return
	}
	if _, err := InstallaModGioco(baseCopie(), nome, cartella, chiave, percorsi, da, a); err != nil {
		// 3.3.3: l'errore tecnico (in inglese, con i percorsi) va nel registro; alla pagina una frase
		// del dizionario. "Il gioco è rimasto com'era" solo se è vero.
		scriviLog("traduzione dentro il gioco non installata: " + err.Error())
		var pe *os.PathError
		var le *os.LinkError
		motivo := err.Error()
		if i := strings.Index(motivo, " ("+ErrModRimasta.Error()); i > 0 {
			motivo = motivo[:i]
		}
		if errors.As(err, &pe) || errors.As(err, &le) || errors.Is(err, zip.ErrChecksum) || errors.Is(err, zip.ErrFormat) ||
			errors.Is(err, zip.ErrAlgorithm) || errors.Is(err, io.ErrUnexpectedEOF) {
			motivo = "non riesco a scrivere i file nella cartella del gioco (forse un antivirus li blocca)"
		}
		if errors.Is(err, ErrModRimasta) || giocoInFile(cartella) {
			impostaGiocoTradotto(cartella, true) // così nella pagina c'è «Togli la traduzione»
			fallito("Non sono riuscito: " + motivo + ". Alcuni file aggiunti sono rimasti nel gioco: chiudi il gioco e premi «Togli la traduzione».")
			emetti("aggiorna", stato())
			return
		}
		fallito("Non sono riuscito: " + motivo + ". Il gioco è rimasto com'era.")
		return
	}
	passo(85, "Collego il gioco al traduttore di Tasso sul PC…")
	avviaServerModGioco()
	impostaGiocoTradotto(cartella, true)
	time.Sleep(300 * time.Millisecond)
	esito := "File aggiunti, copia di sicurezza fatta. Ora premi Apri il gioco: ti dico io se la traduzione dentro parte davvero. "
	if tipo == "il2cpp" {
		esito += "La prima volta il gioco ci mette qualche minuto in più a partire (prepara i file una volta sola). "
	}
	if iaPresenteSvelto() && leggiImp().Motore != "mozilla" && iaAdattaPC() {
		esito += "Le frasi migliorate dal correttore IA si vedono dalla volta dopo. "
	}
	// fin331-06: BepInEx mette una winhttp.dll accanto al gioco, e qualche antivirus la segnala: lo dico prima che succeda
	esito += msgAntivirusMod
	esito += "Se il gioco si aggiorna, rifai Applica."
	emetti("guidata", map[string]any{"nome": nome, "percento": 100, "fatto": true, "modo": "file", "testo": esito})
	emetti("aggiorna", stato())
}

// msgAntivirusMod: fin331-06, la riga sull'antivirus per la traduzione dentro il gioco (sezione "go" delle lingue).
const msgAntivirusMod = "Alcuni antivirus possono segnalare il file winhttp.dll che serve alla traduzione: è lo strumento libero BepInEx, si toglie tutto con \"Togli la traduzione\". "

const msgServeAdmin = "Per togliere la traduzione Tasso deve essere aperto come amministratore: chiudilo, riaprilo e accetta la richiesta di Windows."

const msgElencoNonValido = "L'elenco dei file aggiunti a questo gioco non è valido: non tocco niente. Per rimettere il gioco com'era verifica i file del gioco dal suo launcher."

// fermaModGioco: toglie tutto e rimette il gioco com'era.
func fermaModGioco(cartella string) string {
	if !muInstalla.TryLock() {
		// sta installando adesso: i giochi Unreal si fermano a metà, gli altri finiscono il lavoro
		fermaUnreal.Store(true)
		return "Sto installando una traduzione: aspetta che finisca, poi premi di nuovo per toglierla."
	}
	defer muInstalla.Unlock()
	m, ok := leggiManifesto(baseDi(chiaveGioco(cartella)), chiaveGioco(cartella))
	if !ok {
		if trovata, motivo := togliVecchiaSeCe(cartella); trovata {
			if motivo != "" && !strings.HasPrefix(motivo, "Chiudi ") {
				impostaGiocoTradotto(cartella, false) // non la posso togliere io: non la considero più attiva
			}
			return motivo // traduzione messa dalla 3.1.1: tolta (o il motivo per cui no)
		}
		chiave := chiaveGioco(cartella)
		if _, err := os.Stat(filepath.Join(cartellaCopie(baseDi(chiave), chiave), "manifesto.json")); err == nil {
			if chiaveNonLeggibile() {
				return msgServeAdmin // l'elenco può essere buono: non lo considero rovinato
			}
			if mi, dove, ign := elencoIgnorato(chiave); ign {
				// elenco in AppData che Tasso non usa (D8 della 3.2): dico dove sono gli originali
				nome := mi.Gioco
				if nome == "" {
					nome = filepath.Base(cartella)
				}
				return msgSistemaAMano(nome, dove)
			}
			// l'elenco c'è ma non è firmato da Tasso (o è rovinato): non dico "tolta" se non lo è
			return msgElencoNonValido
		}
		return ""
	}
	if !strings.EqualFold(filepath.Clean(m.Cartella), filepath.Clean(cartella)) {
		return "L'elenco dei file aggiunti non corrisponde a questa cartella: non tocco niente."
	}
	if processoAperto(m.Exe) {
		return "Chiudi " + m.Gioco + " e riprova: con il gioco aperto non posso togliere i file."
	}
	if err := TogliModGioco(baseDi(chiaveGioco(cartella)), chiaveGioco(cartella)); err != nil {
		var dc *ErrOriginaliDaControllare
		var am *ErrDaSistemareAMano
		if errors.As(err, &dc) || errors.As(err, &am) {
			// tolta, o da sistemare a mano: non la considero più attiva (il messaggio dice cosa fare)
			impostaGiocoTradotto(cartella, false)
		}
		return err.Error()
	}
	return ""
}

var muRigheGioco sync.Mutex

// registraRigaGioco: elenco sul PC di quello che il gioco ha chiesto (per controllare la qualità).
func registraRigaGioco(chiave, en, it string) {
	muRigheGioco.Lock()
	defer muRigheGioco.Unlock()
	p := filepath.Join(dirApp, "logs", "traduzioni-gioco-"+chiave+".txt")
	if st, err := os.Stat(p); err == nil && st.Size() > 4<<20 {
		return
	}
	f, err := apriLogDati(p) // R3-1
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(strings.ReplaceAll(en, "\n", " / ") + "\t" + strings.ReplaceAll(it, "\n", " / ") + "\r\n")
}

var (
	muRichiestePerGioco sync.Mutex
	richiestePerGioco   = map[string]int{}
	modNonFunziona      = map[string]bool{} // in questa sessione: torno alla sovrimpressione
)

func contaRichiestaGioco(chiave string) {
	muRichiestePerGioco.Lock()
	richiestePerGioco[chiave]++
	muRichiestePerGioco.Unlock()
}

func richiesteDelGioco(chiave string) int {
	muRichiestePerGioco.Lock()
	defer muRichiestePerGioco.Unlock()
	return richiestePerGioco[chiave]
}

// modDaUsare: il gioco è tradotto dentro e (per quanto ne so) funziona. Se il gioco gira da 4
// minuti in primo piano e non mi ha chiesto neanche una scritta, la traduzione dentro non parte
// (anti-imbroglio, aggiornamento del gioco…): per questa sessione uso la sovrimpressione.
func modDaUsare(cartella string, inPrimoPianoDa time.Duration, nome string) bool {
	if !giocoInFile(cartella) {
		return false
	}
	chiave := chiaveGioco(cartella)
	if m, _ := leggiManifesto(baseDi(chiave), chiave); m.Tipo == "unreal" {
		// Unreal: le scritte tradotte sono nel file aggiunto, il gioco non chiede niente a Tasso
		return len(m.Aggiunti) > 0 && esisteVoce(filepath.Join(m.Cartella, m.Aggiunti[0]))
	}
	muRichiestePerGioco.Lock()
	no := modNonFunziona[chiave]
	muRichiestePerGioco.Unlock()
	if no {
		return false
	}
	if inPrimoPianoDa > 4*time.Minute && richiesteDelGioco(chiave) == 0 {
		muRichiestePerGioco.Lock()
		modNonFunziona[chiave] = true
		muRichiestePerGioco.Unlock()
		emetti("info", map[string]string{"testo": nome + ": la traduzione dentro il gioco non è partita (forse per un aggiornamento del gioco). Passo alla traduzione dello schermo. Con «Togli la traduzione», nella pagina del gioco, puoi togliere i file aggiunti."})
		return false
	}
	return true
}

var (
	muLingue    sync.Mutex
	lingueViste = map[string]string{} // chiave del gioco → lingua delle scritte lette
)

func linguaVista(chiave string) string {
	muLingue.Lock()
	defer muLingue.Unlock()
	return lingueViste[chiave]
}

func messaggioLingua(nome, lingua string) string {
	_, a := coppiaAttiva()
	if lingua == a {
		return nome + " è già in " + nomeLingua(a) + ": non serve tradurlo."
	}
	return nome + " · lingua delle scritte: " + nomeLingua(lingua) + ". Per tradurle scarica la lingua nella procedura a passi del gioco."
}

// segnaLingua: ricordo la lingua delle scritte lette sullo schermo di un gioco.
func segnaLingua(cartella, nome, lingua string) {
	if lingua == "" {
		return
	}
	muLingue.Lock()
	lingueViste[chiaveGioco(cartella)] = lingua
	muLingue.Unlock()
}

// segnaModNonPartita: la traduzione dentro il gioco non è partita. Uso subito lo schermo e, a
// gioco chiuso, tolgo i file aggiunti (il gioco torna com'era).
func segnaModNonPartita(chiave, nome string) {
	muRichiestePerGioco.Lock()
	gia := modNonFunziona[chiave]
	modNonFunziona[chiave] = true
	muRichiestePerGioco.Unlock()
	if !gia {
		emetti("info", map[string]string{"testo": "La traduzione dentro " + nome + " non è partita (gioco troppo nuovo per gli strumenti liberi). Lo traduco sullo schermo; a gioco chiuso tolgo i file aggiunti."})
	}
}

// controllaModInstallate: giochi con i file aggiunti in cui la traduzione dentro non è partita:
// a gioco chiuso li rimetto com'erano e resta la traduzione dello schermo.
func controllaModInstallate() {
	for _, base := range basiCopie() {
		controllaModInstallateIn(base)
	}
}

func controllaModInstallateIn(base string) {
	voci, _ := os.ReadDir(filepath.Join(base, "copie-giochi"))
	for _, v := range voci {
		if doppione(base, v.Name()) {
			continue // lo stesso gioco c'è anche nella cartella in uso: vale quello
		}
		m, ok := leggiManifesto(base, v.Name())
		if !ok {
			avvisaVecchia(base, v.Name()) // traduzione della 3.1.1: lo dico una volta, non tocco niente
			continue
		}
		if !ModNonPartita(m.Cartella) {
			continue
		}
		segnaModNonPartita(v.Name(), m.Gioco)
		if processoAperto(m.Exe) {
			continue
		}
		// 3.3.3: mai insieme a un'installazione o a una rimozione (stesso lucchetto): riprovo al prossimo giro
		if !muInstalla.TryLock() {
			continue
		}
		err := TogliModGioco(base, v.Name())
		muInstalla.Unlock()
		if err == nil {
			impostaGiocoTradotto(m.Cartella, true) // resta tradotto, sullo schermo
			emetti("info", map[string]string{"testo": "Ho tolto da " + m.Gioco + " i file della traduzione dentro il gioco, che non partiva: il gioco è com'era. Lo traduco sullo schermo."})
			emetti("aggiorna", stato())
		}
	}
}

// TogliTutteLeTraduzioni (3.1, "Togli Tasso dal PC"): toglie le traduzioni messe dentro i giochi.
// Restituisce i giochi sistemati, quelli dove non è riuscita (di solito perché il gioco è aperto)
// quelli che non trovo più dove erano (spostati, rinominati, su un disco staccato) e quelli da
// sistemare a mano (aMano: elenco non valido, originali cambiati, traduzione della 3.1.1 che non
// posso togliere da qui): per questi riprovare non serve, quindi non fermano "Togli Tasso".
func TogliTutteLeTraduzioni() (tolti, falliti, spariti, aMano, daControllare []string) {
	if !muInstalla.TryLock() { // una traduzione si sta installando adesso
		fermaUnreal.Store(true)
		return nil, []string{"INSTALLA"}, nil, nil, nil
	}
	defer muInstalla.Unlock()
	if chiaveNonLeggibile() {
		return nil, []string{"ADMIN"}, nil, nil, nil // senza la chiave ogni elenco sembrerebbe finto
	}
	for _, base := range basiCopie() { // copie in Programmi\Tasso\lavoro e quelle rimaste in AppData
		t, f, sp, am, dc := togliTutteIn(base)
		tolti, falliti, spariti, aMano = append(tolti, t...), append(falliti, f...), append(spariti, sp...), append(aMano, am...)
		daControllare = append(daControllare, dc...)
	}
	return tolti, falliti, spariti, aMano, daControllare
}

// nomeNellElenco: il nome del gioco scritto nell'elenco (anche non valido), o la chiave.
func nomeNellElenco(base, chiave string) string {
	var m ManifestoMod
	if b, err := leggiFileManifesto(base, chiave); err == nil && json.Unmarshal(b, &m) == nil && m.Gioco != "" {
		return m.Gioco
	}
	return chiave
}

func togliTutteIn(base string) (tolti, falliti, spariti, aMano, daControllare []string) {
	voci, _ := os.ReadDir(filepath.Join(base, "copie-giochi"))
	for _, v := range voci {
		if doppione(base, v.Name()) {
			continue // lo stesso gioco c'è anche nella cartella in uso: vale quello
		}
		m, ok := leggiManifesto(base, v.Name())
		if !ok {
			if mv, vecchio := leggiManifestoVecchio(base, v.Name()); vecchio && chiaveDellaCartella(v.Name(), mv.Cartella) {
				// traduzione messa dalla 3.1.1: tolgo solo i file del caricatore (BepInEx rinominata)
				nome := mv.Gioco
				if nome == "" {
					nome = v.Name()
				}
				if st, err := os.Stat(mv.Cartella); err != nil || !st.IsDir() {
					spariti = append(spariti, nome+" ("+mv.Cartella+")")
				} else if mv.Exe != "" && processoAperto(mv.Exe) {
					falliti = append(falliti, nome)
				} else if err := togliModVecchia(base, v.Name(), mv); err != nil {
					var iu *errInUso
					if errors.As(err, &iu) {
						falliti = append(falliti, nome) // file in uso: il gioco è aperto, si riprova
					} else {
						// non è (più) la traduzione di Tasso: non tocco il gioco, le copie vanno in
						// Documenti e dico di usare "Verifica file"
						aMano = append(aMano, nome)
					}
				} else {
					impostaGiocoTradotto(mv.Cartella, false)
					tolti = append(tolti, nome)
				}
				continue
			}
			// senza elenco non tocco il gioco: la cartella delle copie va in Documenti, e lo dico
			// (gli elenchi in AppData che Tasso non usa li elenca già GiochiDaSistemareAMano)
			// Elenco rovinato o con la firma che non torna (anche chiave delle firme rifatta): non
			// è "sparito", va sistemato a mano con "Verifica file".
			if esisteVoce(filepath.Join(cartellaCopie(base, v.Name()), "manifesto.json")) {
				if _, _, ign := elencoIgnorato(v.Name()); !ign || èCartellaProtetta(base) {
					aMano = append(aMano, nomeNellElenco(base, v.Name()))
				}
			}
			continue
		}
		nome := m.Gioco
		if nome == "" {
			nome = v.Name()
		}
		if st, err := os.Stat(m.Cartella); err != nil || !st.IsDir() {
			// gioco disinstallato, spostato o disco staccato: non ricreo la cartella; le copie vanno
			// in Documenti, e lo dico (se il gioco è altrove, i file della traduzione sono ancora lì)
			spariti = append(spariti, nome+" ("+m.Cartella+")")
			continue
		}
		if !percorsoSenzaLink(m.Cartella) {
			// cartella del gioco dietro un collegamento: non la tocco e non dico "chiudi e riprova"
			impostaGiocoTradotto(m.Cartella, false)
			aMano = append(aMano, nome)
			continue
		}
		if m.Tipo != "unreal" && !cartellaModValida(m.Cartella) {
			// non è (più) un gioco Unity: l'elenco può essere stato cambiato da un altro programma,
			// quindi da amministratore non tocco quella cartella; le copie vanno in Documenti
			continue
		}
		if processoAperto(m.Exe) {
			falliti = append(falliti, nome)
			continue
		}
		if err := TogliModGioco(base, v.Name()); err != nil {
			var dc *ErrOriginaliDaControllare
			var am *ErrDaSistemareAMano
			switch {
			case errors.As(err, &dc):
				// traduzione tolta, ma qualche file non è com'era: riprovare non serve. Le copie da
				// controllare vanno nelle copie di sicurezza.
				impostaGiocoTradotto(m.Cartella, false)
				tolti = append(tolti, nome)
				daControllare = append(daControllare, nome)
			case errors.As(err, &am):
				// cartella del gioco (o delle copie) dietro un collegamento: da sistemare a mano
				impostaGiocoTradotto(m.Cartella, false)
				aMano = append(aMano, nome)
			default:
				falliti = append(falliti, nome) // file in uso: il gioco è aperto, si riprova
			}
			continue
		}
		impostaGiocoTradotto(m.Cartella, false)
		tolti = append(tolti, nome)
	}
	return tolti, falliti, spariti, aMano, daControllare
}

// StaInstallando: una traduzione si sta mettendo dentro un gioco adesso (l'aggiornamento di Tasso aspetta).
func StaInstallando() bool {
	if muInstalla.TryLock() {
		muInstalla.Unlock()
		return false
	}
	return true
}

// CartellaDati: la cartella dei dati di Tasso Traduce (modelli, memoria, copie dei giochi).
func CartellaDati() string { return dirApp }
