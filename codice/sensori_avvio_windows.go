//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"tasso/tempcpu"
)

// Sergio 5/12: toccando "CPU" (temperatura) o le ventole, se HWiNFO è installato ma chiuso, Tasso
// lo apre: la temperatura del processore e le ventole si leggono dalla sua memoria condivisa.
// Tasso non installa e non scarica niente: se non c'è lo dice.
//
// 3.3.1 (controlli sw331-03/10/11, antivirus):
//   - HWiNFO si apre con openUser (Esplora file, come un doppio clic dell'utente): non eredita i
//     permessi da amministratore di Tasso; se HWiNFO li chiede, è Windows a mostrare la sua finestra;
//   - il percorso viene solo da posti che un programma qualsiasi non può cambiare: "App Paths" del
//     PC (HKLM, 64 e 32 bit) e le cartelle Programmi vere chieste a Windows; mai HKCU, AppData o
//     variabili d'ambiente; e l'exe deve chiamarsi proprio HWiNFO64.exe / HWiNFO32.exe / HWiNFO.exe;
//   - LibreHardwareMonitor e OpenHardwareMonitor non si aprono da soli: le versioni vecchie usano
//     il driver WinRing0, che Windows Defender segnala (si leggono lo stesso se li apri tu).

var nomiHWiNFO = map[string]bool{"hwinfo64.exe": true, "hwinfo32.exe": true, "hwinfo.exe": true}

// programmiSensori: i percorsi di HWiNFO, nell'ordine in cui si provano.
func programmiSensori() []string {
	var out []string
	// giro 4 bis: per primo l'HWiNFO sistemato da Tasso in Programmi\Tasso\strumenti\HWiNFO (hwinfo_admin_windows.go)
	if p := hwinfoTassoExe(); p != "" {
		out = append(out, p)
	}
	for _, vista := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
		for _, nome := range []string{"HWiNFO64.exe", "HWiNFO32.exe", "HWiNFO.exe"} {
			k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\`+nome, registry.QUERY_VALUE|vista)
			if err != nil {
				continue
			}
			if v, _, err := k.GetStringValue(""); err == nil && v != "" {
				if e, err := registry.ExpandString(strings.Trim(v, `"`)); err == nil {
					out = append(out, e)
				}
			}
			k.Close()
		}
	}
	for _, b := range []string{programFilesDir(), cartellaNota(windows.FOLDERID_ProgramFilesX86)} {
		if b == "" {
			continue
		}
		out = append(out,
			filepath.Join(b, "HWiNFO64", "HWiNFO64.exe"),
			filepath.Join(b, "HWiNFO", "HWiNFO64.exe"),
			filepath.Join(b, "HWiNFO32", "HWiNFO32.exe"))
	}
	return out
}

// hwinfoAcceso: HWiNFO è già aperto.
func hwinfoAcceso() bool {
	p := processiAccesi()
	for n := range nomiHWiNFO {
		if p[n] {
			return true
		}
	}
	return false
}

var (
	sensoriMu sync.Mutex
	sensoriDa time.Time // ultima apertura chiesta: due tocchi veloci non lo aprono due volte
)

// apriProgrammaSensori apre HWiNFO se è installato.
// "aperto" = era già aperto, "inApertura" = chiesto da meno di 30 s e non ancora partito (Windows
// chiede il permesso, o HWiNFO si sta aprendo), "manca" = non installato, "HWiNFO" = aperto adesso,
// "errore" = installato ma Windows non l'ha aperto, "firma" = trovato nelle cartelle dell'utente ma
// senza la firma valida di HWiNFO (collaudo 3.3.2, B-08: non si apre).
func apriProgrammaSensori() string {
	sensoriMu.Lock()
	defer sensoriMu.Unlock()
	if hwinfoAcceso() {
		return "aperto"
	}
	if time.Since(sensoriDa) < 30*time.Second {
		return "inApertura" // 3.3.1 (fin331-01 n. 5): prima diceva "aperto" e chiedeva Shared Memory
	}
	trovato := false
	provati := map[string]bool{}
	for _, p := range programmiSensori() {
		if !nomiHWiNFO[strings.ToLower(filepath.Base(p))] {
			continue
		}
		st, err := os.Stat(p)
		if err != nil || st.IsDir() {
			continue
		}
		trovato = true
		provati[strings.ToLower(filepath.Clean(p))] = true
		preparaIniHWiNFO(p) // 3.3.2: si apre già con Sensori e Shared Memory accesi
		// giro 4 bis: senza richiesta di Windows se la cartella è protetta (hwinfo_admin_windows.go)
		if ok, _ := avviaHwinfoMeglio(p); ok {
			sensoriDa = time.Now()
			return "HWiNFO"
		}
	}
	// 3.3.2 (prova sul PC di Sergio: HWiNFO portatile sul Desktop, chiuso → "manca"): l'HWiNFO che
	// l'utente aveva aperto lui e che Tasso ha ricordato (HwinfoVisto): quel percorso, ricontrollato
	// adesso (nome giusto, file vero, niente collegamenti). Se non c'è, la ricerca piccola qui sotto.
	if p := hwinfoRicordato(); p != "" && !provati[strings.ToLower(p)] {
		trovato = true
		// B-08: fuori da Programmi si apre solo con la firma di HWiNFO (Martin Malik)
		libera, err := hwinfoFirmatoSeServe(p)
		if err != nil {
			sensoriRegistro("HWiNFO ricordato ma la firma non è quella di HWiNFO o non si controlla: non lo apro, " + percorsoORegistro(p))
			return "firma"
		}
		preparaIniHWiNFO(p)           // stesse protezioni di sempre (niente collegamenti, solo un file vero)
		ok := apriHwinfoComeUtente(p) // openUser; G6-02: Tasso ricorda il processo che parte
		libera()
		if ok {
			sensoriDa = time.Now()
			sensoriRegistro("HWiNFO chiuso: apro quello che avevi aperto tu, " + percorsoORegistro(p))
			return "HWiNFO"
		}
	}
	// 3.3.2 (prova sul PC di Sergio): HWiNFO chiuso e percorso non ancora ricordato, ma HWiNFO64.exe
	// è sul Desktop. Ricerca piccola (hwinfo_cerca.go): Desktop, Download e Documenti dell'utente
	// collegato, primo livello e sottocartelle "...hwinfo...", solo i nomi giusti, niente collegamenti.
	// Se lo trova lo ricorda (HwinfoVisto) e lo apre con openUser, come quello ricordato.
	if !trovato {
		cartelle := cartelleUtenteHwinfo()
		if p := hwinfoCercaIn(cartelle, hwinfoSenzaLink); p != "" && !provati[strings.ToLower(p)] {
			trovato = true
			sensoriRegistro("HWiNFO chiuso, trovato nelle tue cartelle: " + percorsoORegistro(p))
			// B-08: solo con una firma valida di Martin Malik (autore di HWiNFO)
			libera, err := hwinfoFirmato(p)
			if err != nil {
				sensoriRegistro("trovato ma senza la firma valida di HWiNFO (Martin Malik): non lo apro")
				return "firma"
			}
			ricordaHwinfoVisto(p)
			preparaIniHWiNFO(p)
			ok := apriHwinfoComeUtente(p) // openUser; G6-02: Tasso ricorda il processo che parte
			libera()
			if ok {
				sensoriDa = time.Now()
				sensoriRegistro("aperto quello trovato nelle tue cartelle")
				return "HWiNFO"
			}
			sensoriRegistro("trovato ma Windows non l'ha aperto")
		} else {
			sensoriRegistro(fmt.Sprintf("HWiNFO non trovato in Desktop, Download e Documenti (%d cartelle guardate)", len(cartelle)))
		}
	}
	if trovato {
		return "errore"
	}
	return "manca"
}

// cartelleUtenteHwinfo: Desktop, Download e Documenti dell'utente collegato, chieste a Windows
// (cartelle note, mai variabili d'ambiente). Se Tasso gira come un altro amministratore, sono quelle
// dell'utente di Esplora file (con il suo token); se il token non si apre, quelle dentro il suo profilo
// (ProfileList in HKLM). Mai quelle dell'amministratore al posto dell'utente.
func cartelleUtenteHwinfo() []string {
	ids := []*windows.KNOWNFOLDERID{windows.FOLDERID_Desktop, windows.FOLDERID_Downloads, windows.FOLDERID_Documents}
	var out []string
	sid := sidSessione() // nome_utente.go: "" = Tasso gira come l'utente collegato
	if sid == "" {
		for _, id := range ids {
			if p := cartellaNota(id); p != "" {
				out = append(out, p)
			}
		}
		return out
	}
	if tok, ok := tokenExplorerDi(sid); ok {
		for _, id := range ids {
			if p, err := tok.KnownFolderPath(id, 0); err == nil && p != "" {
				out = append(out, filepath.Clean(p))
			}
		}
		tok.Close()
		if len(out) > 0 {
			return out
		}
	}
	if prof := profiloDiSid(sid); prof != "" {
		for _, n := range []string{"Desktop", "Downloads", "Documents"} {
			out = append(out, filepath.Join(prof, n))
		}
	}
	return out
}

// tokenExplorerDi: il token di explorer.exe dell'utente sid nella sessione di Tasso (da chiudere).
func tokenExplorerDi(sid string) (windows.Token, bool) {
	var sessione uint32
	if windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &sessione) != nil {
		return 0, false
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0, false
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		if !strings.EqualFold(windows.UTF16ToString(pe.ExeFile[:]), "explorer.exe") {
			continue
		}
		var s uint32
		if windows.ProcessIdToSessionId(pe.ProcessID, &s) != nil || s != sessione {
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pe.ProcessID)
		if err != nil {
			continue
		}
		var tok windows.Token
		// Giro 7 (G7-02): TOKEN_QUERY|TOKEN_IMPERSONATE|TOKEN_DUPLICATE. La pagina Microsoft di
		// SHGetKnownFolderPath (che tok.KnownFolderPath chiama) dice: il token "must be opened with
		// TOKEN_QUERY and TOKEN_IMPERSONATE rights. In some cases, you also need to include TOKEN_DUPLICATE".
		// Il token di un processo (explorer) è un token PRIMARIO e per impersonare un token primario Windows
		// chiede TOKEN_QUERY e TOKEN_DUPLICATE (ImpersonateLoggedOnUser): è proprio il nostro caso. Senza,
		// la chiamata può fallire e Tasso guarderebbe profilo\Desktop invece del Desktop vero (es. OneDrive).
		// G6-03 l'aveva tolto per minimalismo: qui conta di più che funzioni. Sicuro: è un diritto di sola
		// lettura sul token dell'utente collegato (non dà scrittura, Tasso è già amministratore quando arriva
		// qui) e la maniglia si chiude subito (tok.Close). Per gli antivirus non cambia niente: è un numero
		// nella stessa chiamata OpenProcessToken, nessuna funzione o stringa nuova nell'exe.
		err = windows.OpenProcessToken(h, windows.TOKEN_QUERY|windows.TOKEN_IMPERSONATE|windows.TOKEN_DUPLICATE, &tok)
		windows.CloseHandle(h)
		if err != nil {
			continue
		}
		if u, err := tok.GetTokenUser(); err == nil && strings.EqualFold(u.User.Sid.String(), sid) {
			return tok, true
		}
		tok.Close()
	}
	return 0, false
}

// profiloDiSid: la cartella del profilo dell'utente sid (ProfileList in HKLM), "" se non si sa.
func profiloDiSid(sid string) string {
	if !strings.HasPrefix(sid, "S-") || strings.ContainsAny(sid, `\/`) {
		return ""
	}
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion\ProfileList\`+sid, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, err := k.GetStringValue("ProfileImagePath")
	if err != nil {
		return ""
	}
	if e, err := registry.ExpandString(v); err == nil {
		v = e
	}
	if q, ok := percorsoLocale(v); ok && len(q) > 3 {
		return q
	}
	return ""
}

// avvisaSensori apre HWiNFO e dice cosa è successo: nell'isola, o vicino all'orologio se l'isola
// non si vede (il tocco può venire anche dalla finestra di Tasso).
func avvisaSensori() {
	defer guard("sensori_avvio_windows.go:avvisaSensori")
	var t string
	hwAuto.Tocco() // giro 4: un tocco è una richiesta esplicita (hwinfo_auto_windows.go)
	esito := apriProgrammaSensori()
	if esito != "aperto" {
		sensoriRegistro("tocco sulla temperatura, HWiNFO chiuso: " + esito)
	}
	switch esito {
	case "aperto":
		// controllo: legge la memoria adesso (dkHwMem si aggiorna solo quando qualcuno chiede la
		// temperatura: senza isola aperta poteva essere vecchio e far chiudere un HWiNFO che funziona)
		dockTempCPU()
		if dockHwMemOK() {
			sensoriRegistro("tocco: HWiNFO già aperto, temperatura ok") // 3.3.2: anche il tocco che va bene
			return
		}
		// controllo: HWiNFO appena aperto da Tasso (meno di 30 s) non ha ancora la memoria pronta:
		// un secondo tocco non deve chiuderlo e riaprirlo di nuovo
		// 3.3.2: aperto ma senza temperatura (memoria spenta o scaduta, Sensori chiusi): Tasso chiude
		// l'HWiNFO in esecuzione e lo riapre dallo stesso percorso con le opzioni giuste, senza far
		// niente a mano. Vale anche per la copia portatile (es. sul Desktop): il percorso è quello del
		// programma che l'utente ha già aperto lui, e si riapre con openUser (senza i permessi di Tasso).
		dkCpuMu.Lock()
		motivo := dkHwMotivo
		dkCpuMu.Unlock()
		exe := hwinfoDaRiaprire(hwinfoInEsecuzione(), fileVero)
		ricordaHwinfoVisto(exe) // 3.3.2: la volta dopo, se è chiuso, Tasso lo apre da lì
		if motivo == "" {
			motivo, _, _ = motivoVeroHWiNFO() // 3.3.2: mai "sconosciuto" nel registro
		}
		// il controllo dei 30 s e la "prenotazione" della riapertura insieme, sotto lo stesso lucchetto:
		// due tocchi veloci (due avvisaSensori insieme) non chiudono e riaprono HWiNFO due volte
		sensoriMu.Lock()
		appena := !sensoriDa.IsZero() && time.Since(sensoriDa) < 30*time.Second
		primaDa := sensoriDa
		if !appena && exe != "" {
			sensoriDa = time.Now()
		}
		sensoriMu.Unlock()
		sensoriRegistro("HWiNFO acceso ma senza temperatura (motivo: " + motivoOVuoto(motivo) + "), percorso: " + percorsoORegistro(exe))
		if appena {
			sensoriRegistro("aperto da Tasso meno di 30 secondi fa: aspetto, non lo riapro")
			// il tocco di prima ha già detto cosa succede: qui non serve il consiglio di farlo a mano
			return
		} else if exe != "" {
			if chiudiHWiNFOPercorso(exe) { // ⚪-4: solo quello acceso (non un altro HWiNFO)
				sensoriRegistro("chiuso")
				// giro 5 (G5-06): con la copia sistemata si riapre SEMPRE la copia (niente richiesta di Windows)
				riapri := hwinfoRiapertura(exe)
				if riapri != exe {
					sensoriRegistro("riapro la copia sistemata da Tasso: " + percorsoORegistro(riapri))
				}
				sensoriMu.Lock()
				preparaIniHWiNFO(riapri) // con HWiNFO chiuso: alla chiusura non lo riscrive lui
				// giro 4 bis: senza richiesta di Windows se la cartella è protetta, se no openUser
				riaperto, _ := avviaHwinfoMeglio(riapri)
				if riaperto {
					sensoriDa = time.Now()
				} else {
					sensoriDa = time.Time{}
				}
				sensoriMu.Unlock()
				if riaperto {
					sensoriRegistro("riaperto con Sensori e Shared Memory accesi")
					sensoriDi(conLicenzaHWiNFO(trGo("Riapro HWiNFO con la memoria condivisa accesa: tra pochi secondi arriva la temperatura."), true))
					if !attesaHWiNFO(hwinfoAcceso, func() bool { return processiAccesi()["consent.exe"] }, time.Sleep) {
						sensoriRegistro("riaperto ma HWiNFO non è partito (permesso negato o errore)")
						sensoriDi(trGo("HWiNFO c'è ma Windows non l'ha aperto: aprilo tu una volta, poi Tasso legge da solo temperatura e ventole."))
					} else {
						ricordaTocco()
						go controllaTempDopo()
					}
					return
				}
				sensoriRegistro("riapertura non riuscita")
				sensoriDi(trGo("HWiNFO c'è ma Windows non l'ha aperto: aprilo tu una volta, poi Tasso legge da solo temperatura e ventole."))
				return
			}
			sensoriMu.Lock()
			sensoriDa = primaDa // niente riapertura: la prenotazione si toglie
			sensoriMu.Unlock()
			sensoriRegistro("non sono riuscito a chiuderlo (forse è aperto come amministratore)")
		}
		t = conLicenzaHWiNFO(trGo(`Tasso non può accenderla da solo: è un'opzione di HWiNFO. In HWiNFO apri le Impostazioni (l'ingranaggio), spunta "Shared Memory Support", premi OK e apri "Sensori". Poi temperatura e ventole arrivano qui da sole.`), false)
	case "manca":
		// giro 4: dove prenderlo e che poi fa tutto Tasso (anche il pulsante "Come avere le temperature" nelle Impostazioni)
		t = conLicenzaHWiNFO(trGo(msgHwinfoManca), true)
	case "errore":
		t = trGo("HWiNFO c'è ma Windows non l'ha aperto: aprilo tu una volta, poi Tasso legge da solo temperatura e ventole.")
	case "firma":
		// B-08: trovato nelle cartelle dell'utente ma senza la firma valida dell'autore di HWiNFO
		t = trGo("Ho trovato HWiNFO nelle tue cartelle, ma non lo apro: la sua firma digitale non è quella di HWiNFO (Martin Malik) o non si può controllare. Scaricalo di nuovo dal sito ufficiale hwinfo.com, oppure aprilo tu se sei sicuro.")
	default: // "HWiNFO" e "inApertura"
		t = conLicenzaHWiNFO(trGo("Sto aprendo HWiNFO: se Windows chiede il permesso, rispondi Sì. Poi temperatura e ventole arrivano in pochi secondi."), true)
	}
	sensoriDi(t)
	// 3.3.1 (fin331-01 n. 6): openUser dice "riuscito" quando parte Esplora file, non HWiNFO. Se poi
	// HWiNFO non parte davvero (permesso negato, errore), lo dico invece di restare su "Sto aprendo".
	if esito == "HWiNFO" {
		if !attesaHWiNFO(hwinfoAcceso, func() bool { return processiAccesi()["consent.exe"] }, time.Sleep) {
			sensoriDi(trGo("HWiNFO c'è ma Windows non l'ha aperto: aprilo tu una volta, poi Tasso legge da solo temperatura e ventole."))
		} else {
			ricordaTocco()
			go controllaTempDopo()
		}
	}
}

// hwinfoInEsecuzione: il percorso dell'HWiNFO acceso adesso (installato o portatile), "" se non si sa.
func hwinfoInEsecuzione() string {
	for _, n := range []string{"hwinfo64.exe", "hwinfo32.exe", "hwinfo.exe"} {
		if p := processoPerNome(n); p != "" {
			return p
		}
	}
	return ""
}

// hwinfoDaRiaprire: il percorso si usa solo se il file si chiama proprio HWiNFO64.exe / HWiNFO32.exe /
// HWiNFO.exe ed esiste davvero; se no "" (Tasso non riapre niente).
func hwinfoDaRiaprire(p string, esiste func(string) bool) string {
	if p == "" || strings.ContainsAny(p, "\"\r\n") || !filepath.IsAbs(p) {
		return ""
	}
	p = filepath.Clean(p)
	if !nomiHWiNFO[strings.ToLower(filepath.Base(p))] || !esiste(p) {
		return ""
	}
	return p
}

// fileVero: c'è un file (non una cartella) a quel percorso.
func fileVero(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func motivoOVuoto(m string) string {
	if m == "" {
		return "sconosciuto"
	}
	return m
}

// B-12: nei registri si toglie anche il profilo dell'utente collegato, quando Tasso gira come un
// altro amministratore (credenziali chieste da UAC). Si chiede solo quando si scrive una riga.
func init() {
	profiliSessione = func() []string {
		if sid := sidSessione(); sid != "" {
			if p := profiloDiSid(sid); p != "" {
				return []string{p}
			}
		}
		return nil
	}
}

func percorsoORegistro(p string) string {
	if p == "" {
		return "non trovato (o non è HWiNFO)"
	}
	return senzaDatiUtente(p) // updates.go: la cartella dell'utente diventa %USERPROFILE%
}

// sensoriRegistro: una riga in logs\sensori.txt per ogni passo della riapertura di HWiNFO
// (piccolo: oltre i 64 KB si gira come avvio.txt).
func sensoriRegistro(s string) {
	p := filepath.Join(appDir, "logs", "sensori.txt")
	giraRegistroBreve(p)
	f, err := apriLogApp(p, os.O_WRONLY|os.O_CREATE|os.O_APPEND)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = fmt.Fprintf(f, "%s  %s\r\n", time.Now().Format("02/01 15:04:05"), s)
}

// controllaTempDopo: 30 secondi dopo l'apertura, se la temperatura ancora non arriva, lo dico
// con il motivo vero invece di lasciare l'utente ad aspettare.
func controllaTempDopo() {
	defer guard("sensori_avvio_windows.go:controllaTempDopo")
	attesa, avvisatoAvvia := 30, false
	for i := 0; i < attesa; i++ {
		time.Sleep(time.Second)
		if t, _ := dockTempCPU(); t > 0 {
			sensoriRegistro(fmt.Sprintf("temperatura arrivata dopo %d s", i+1))
			return
		}
		// 3.3.2: HWiNFO fermo sulla finestra iniziale (tasto Avvia/Run). Tasso non lo preme: lo dice
		// subito, e aspetta fino a 2 minuti che l'utente lo prema.
		if !avvisatoAvvia && i >= 3 && i%2 == 1 && hwinfoFinestraAvvia() {
			avvisatoAvvia, attesa = true, 120
			sensoriRegistro("HWiNFO è fermo sulla finestra iniziale (tasto Avvia/Run): lo dico, Tasso non lo preme")
			sensoriDi(trGo(msgPremiAvvia))
		}
	}
	// 3.3.2: il motivo vero, leggendo di nuovo la memoria (prima: "sconosciuto" quando la memoria
	// non c'era proprio, per esempio con HWiNFO fermo sulla finestra iniziale).
	motivo, presente, err := motivoVeroHWiNFO()
	sensoriRegistro(fmt.Sprintf("temperatura non arrivata dopo %d s (motivo: %s)", attesa, motivo))
	switch {
	case hwinfoFinestraAvvia():
		sensoriRegistro("HWiNFO è ancora sulla finestra iniziale con il tasto Avvia/Run")
		sensoriDi(trGo(msgPremiAvvia))
	case presente && errors.Is(err, tempcpu.ErrNessuna):
		sensoriDi(conLicenzaHWiNFO(trGo("HWiNFO è aperto ma non trova il sensore del processore: su questo PC non dà la temperatura."), false))
	default:
		sensoriDi(conLicenzaHWiNFO(trGo(`HWiNFO è aperto ma la temperatura non arriva. In HWiNFO apri le Impostazioni (l'ingranaggio), spunta "Shared Memory Support", premi OK e apri "Sensori".`), false))
	}
}

// msgHwinfoManca (giro 4): HWiNFO non c'è sul PC. Dove prenderlo e che poi Tasso lo trova e lo avvia da solo.
const msgHwinfoManca = "Per la temperatura del processore e le ventole serve HWiNFO. Scarica la versione portatile dalla pagina ufficiale (hwinfo.com) e mettila dove vuoi, per esempio sul Desktop: Tasso la trova e la avvia da solo."

// msgPremiAvvia (3.3.2): HWiNFO si è aperto ma è fermo sulla sua finestra iniziale. Tasso non
// preme il tasto al posto dell'utente (niente clic finti): lo dice.
const msgPremiAvvia = "In HWiNFO premi Avvia (Run): da quel momento Tasso legge la temperatura"

// msgLicenzaHWiNFO (3.3.2): dove Tasso consiglia o apre HWiNFO. In Ufficio sempre accanto al consiglio.
const msgLicenzaHWiNFO = "HWiNFO è gratis per uso personale; in azienda serve HWiNFO Pro (vedi hwinfo.com)."

// conLicenzaHWiNFO: il messaggio con la frase sulla licenza di HWiNFO in fondo. sempre = il messaggio
// consiglia di installare o apre HWiNFO; gli altri consigli su HWiNFO la prendono solo in Ufficio.
func conLicenzaHWiNFO(t string, sempre bool) string {
	if !sempre && !officeMode() {
		return t
	}
	return t + " " + trGo(msgLicenzaHWiNFO)
}

// motivoVeroHWiNFO: perché HWiNFO non dà la temperatura adesso, letto di nuovo dalla memoria
// condivisa (memoria assente / ferma / spenta / nessun sensore), per logs\sensori.txt.
func motivoVeroHWiNFO() (motivo string, presente bool, err error) {
	b, presente := leggiMemoriaHWiNFO()
	if presente {
		_, err = tempcpu.LeggiHWiNFO(b, time.Now())
	}
	return tempcpu.MotivoLeggibile(presente, err), presente, err
}

// ---------------------------------------------------------------- 3.3.2: finestra iniziale di HWiNFO

// Sul PC di Sergio HWiNFO riaperto da Tasso restava sulla sua finestra iniziale (tasto "Avvia"/"Run")
// e la temperatura non arrivava finché non lo premeva lui. Adesso Tasso mette ShowWelcomeAndProgress=0
// nell'INI (tempcpu.ChiaviINI); se la finestra compare lo stesso, Tasso la riconosce (solo guardando:
// classe "Button" e testo del pulsante, senza mandarle messaggi) e dice all'utente di premere Avvia.

var (
	pEnumChildWindowsHw = user32.NewProc("EnumChildWindows")
	pTestoFinestraHw    = user32.NewProc("InternalGetWindowText") // non manda messaggi: non si blocca su una finestra ferma
	pClasseFinestraHw   = user32.NewProc("GetClassNameW")
	pVisibileHw         = user32.NewProc("IsWindowVisible")

	hwFinMu    sync.Mutex
	hwFinPid   map[uint32]bool
	hwFinTrova bool
	// le richiamate si creano una volta sola (Windows ne ha un numero limitato)
	hwFinCbTop    = windows.NewCallback(hwFinTop)
	hwFinCbFiglio = windows.NewCallback(hwFinFiglio)
)

func hwFinTop(h, _ uintptr) uintptr {
	var pid uint32
	_, _ = windows.GetWindowThreadProcessId(windows.HWND(h), &pid)
	if !hwFinPid[pid] {
		return 1
	}
	if v, _, _ := pVisibileHw.Call(h); v == 0 {
		return 1
	}
	pEnumChildWindowsHw.Call(h, hwFinCbFiglio, 0)
	if hwFinTrova {
		return 0 // trovata: basta
	}
	return 1
}

func hwFinFiglio(h, _ uintptr) uintptr {
	var c [32]uint16
	n, _, _ := pClasseFinestraHw.Call(h, uintptr(unsafe.Pointer(&c[0])), uintptr(len(c)))
	if n == 0 || !strings.EqualFold(windows.UTF16ToString(c[:n]), "Button") {
		return 1
	}
	if v, _, _ := pVisibileHw.Call(h); v == 0 {
		return 1
	}
	var t [64]uint16
	n, _, _ = pTestoFinestraHw.Call(h, uintptr(unsafe.Pointer(&t[0])), uintptr(len(t)))
	if n > 0 && tempcpu.PulsanteAvvio(windows.UTF16ToString(t[:n])) {
		hwFinTrova = true
		return 0
	}
	return 1
}

// hwinfoFinestraAvvia: c'è una finestra di HWiNFO, visibile, con il pulsante Avvia/Run.
func hwinfoFinestraAvvia() bool {
	pid := map[uint32]bool{}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		if nomiHWiNFO[strings.ToLower(windows.UTF16ToString(pe.ExeFile[:]))] {
			pid[pe.ProcessID] = true
		}
	}
	windows.CloseHandle(snap)
	if len(pid) == 0 {
		return false
	}
	hwFinMu.Lock()
	defer hwFinMu.Unlock()
	hwFinPid, hwFinTrova = pid, false
	_ = windows.EnumWindows(hwFinCbTop, nil)
	return hwFinTrova
}

// ---------------------------------------------------------------- 3.3.2: HWiNFO aperto dall'utente

// hwinfoSenzaLink: il file esiste, è un file vero (non un collegamento o una giunzione) e neanche la
// sua cartella è un collegamento.
func hwinfoSenzaLink(p string) bool {
	fi, err := os.Lstat(p)
	if err != nil || èLink(fi) || !fi.Mode().IsRegular() {
		return false
	}
	d, err := os.Lstat(filepath.Dir(p))
	return err == nil && !èLink(d)
}

var (
	hwVistoMu sync.Mutex
	hwVistoAt time.Time
)

// ricordaHwinfoVisto: salva in HwinfoVisto il percorso dell'HWiNFO acceso (solo se è cambiato e se
// è un HWiNFO vero: nome giusto, file vero, niente collegamenti).
func ricordaHwinfoVisto(p string) {
	p = hwinfoDaRiaprire(p, hwinfoSenzaLink)
	if p == "" {
		return
	}
	setMu.Lock()
	uguale := strings.EqualFold(settings.HwinfoVisto, p)
	setMu.Unlock()
	if uguale {
		return
	}
	if updateSettings(func(s *Settings) { s.HwinfoVisto = p }) {
		sensoriRegistro("ricordato l'HWiNFO aperto da te: " + percorsoORegistro(p))
	}
}

// ricordaHwinfoAcceso: Tasso vede HWiNFO acceso (la sua memoria c'è): ne ricorda il percorso, al
// massimo ogni 10 minuti e in sottofondo (chi chiama non aspetta).
func ricordaHwinfoAcceso() {
	hwVistoMu.Lock()
	if !hwVistoAt.IsZero() && time.Since(hwVistoAt) < 10*time.Minute {
		hwVistoMu.Unlock()
		return
	}
	hwVistoAt = time.Now()
	hwVistoMu.Unlock()
	go func() {
		defer guard("sensori_avvio_windows.go:ricordaHwinfoAcceso")
		ricordaHwinfoVisto(hwinfoInEsecuzione())
	}()
}

// hwinfoRicordato: il percorso ricordato, se è ancora un HWiNFO vero; "" se no.
func hwinfoRicordato() string {
	setMu.Lock()
	p := settings.HwinfoVisto
	setMu.Unlock()
	return hwinfoDaRiaprire(p, hwinfoSenzaLink)
}

// sensoriDi: il messaggio nell'isola se si vede, se no vicino all'orologio.
func sensoriDi(t string) {
	if dockGuarda() {
		dockManda("messaggio", t)
	} else {
		trayAvvisoTesto("Tasso", t)
	}
}

// attesaHWiNFO: aspetta che HWiNFO parta davvero. 20 secondi; finché Windows mostra la richiesta del
// permesso (consent.exe) aspetta fino a 2 minuti, perché la risposta la dà l'utente.
// Vero se HWiNFO è partito.
func attesaHWiNFO(acceso, permesso func() bool, dorme func(time.Duration)) bool {
	for i := 0; i < 120; i++ {
		if acceso() {
			return true
		}
		if i >= 20 && !permesso() {
			return false
		}
		dorme(time.Second)
	}
	return acceso()
}

// hwinfoFirmatoSeServe (B-08): un HWiNFO dentro Programmi (lì scrivono solo gli amministratori) si
// apre come prima; fuori da lì solo con la firma valida di Martin Malik (hwinfo_firma_windows.go).
func hwinfoFirmatoSeServe(p string) (func(), error) {
	for _, b := range []string{programFilesDir(), cartellaNota(windows.FOLDERID_ProgramFilesX86)} {
		if b != "" && dentroDi(p, b) {
			return func() {}, nil
		}
	}
	return hwinfoFirmato(p)
}
