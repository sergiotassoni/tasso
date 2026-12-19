package main

// BOOST più potente (3.3.2): le parti nuove del Boost, tutte reversibili e tutte in Go dentro
// Tasso.exe (niente PowerShell nuovo, niente registro, niente servizi di sicurezza). Le regole che
// decidono cosa toccare sono nel pacchetto boostpiu (provate anche su Linux):
//   - la priorità del gioco NON si tocca più (giro 9: sul PC di Sergio, League of Legends a 144 Hz, con
//     la priorità alta andava uguale o peggio). Le priorità alte di una versione di prima rimaste in
//     boost.json si rimettono ancora (boostPiuRipristina, invariato);
//   - priorità "inferiore al normale" ai programmi in sottofondo noti (boostpiu.Sottofondo), solo se
//     era normale (dalla 3.3.3 niente più memoria tolta con EmptyWorkingSet: non aiutava gli FPS);
//   - indicizzazione della ricerca (WSearch) fermata finché il Boost è acceso, mai il tipo di avvio;
//   - timer a 1 ms solo dove aiuta davvero il gioco (boostpiu.TimerUtile).
// Ogni cambio si scrive in boost.json PRIMA di farlo (boostState.Piu) e si rimette con "Rimetti
// com'era", con lo spegnimento automatico, chiudendo Tasso e al riavvio di Tasso dopo un blocco.
// Quello che il Boost faceva già (piano energetico al massimo e Modalità Gioco con la modalità Gaming,
// registrazione in background spenta, programmi di sincronizzazione chiusi) resta com'era.

import (
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"tasso/boostpiu"
	"tasso/wuocc"
)

var (
	winmmDLL          = windows.NewLazySystemDLL("winmm.dll")
	pTimeBeginPeriod  = winmmDLL.NewProc("timeBeginPeriod")
	pTimeEndPeriod    = winmmDLL.NewProc("timeEndPeriod")
	bTimer            atomic.Bool // timeBeginPeriod(1) chiesto dal Boost (vale finché Tasso è aperto)
	boostTestInCorso  atomic.Bool // il "Test Boost" sta misurando: niente misure o spegnimenti automatici
	boostPiuAccessoPr = uint32(windows.PROCESS_QUERY_LIMITED_INFORMATION | windows.PROCESS_SET_INFORMATION)
)

// processoAperto: maniglia, momento di avvio e priorità del processo. La maniglia va chiusa.
func processoAperto(pid uint32, accesso uint32) (windows.Handle, uint64, uint32, bool) {
	if pid == 0 || pid == windows.GetCurrentProcessId() {
		return 0, 0, 0, false
	}
	h, err := windows.OpenProcess(accesso, false, pid)
	if err != nil {
		return 0, 0, 0, false
	}
	var c, e, k, u windows.Filetime
	if windows.GetProcessTimes(h, &c, &e, &k, &u) != nil {
		windows.CloseHandle(h)
		return 0, 0, 0, false
	}
	cl, err := windows.GetPriorityClass(h)
	if err != nil {
		windows.CloseHandle(h)
		return 0, 0, 0, false
	}
	return h, uint64(c.HighDateTime)<<32 | uint64(c.LowDateTime), cl, true
}

// boostPiuSegna: scrive in boost.json il cambio di priorità PRIMA di farlo. false = il Boost nel
// frattempo è stato spento (o c'è già quel processo): non cambio niente.
func boostPiuSegna(p boostpiu.Priorita) bool {
	bMu.Lock()
	defer bMu.Unlock()
	s := loadBoost()
	if !s.On && bGame == "" {
		return false
	}
	if s.Piu == nil {
		s.Piu = &boostpiu.Stato{}
	}
	l, ok := boostpiu.Aggiungi(s.Piu.Priorita, p)
	if !ok {
		return false
	}
	prima := s.Piu.Priorita
	s.Piu.Priorita = l
	// V1 (3.3.3, V04-5): se boost.json non si salva, il com'era non c'è: non cambio la priorità
	if !saveBoost() {
		s.Piu.Priorita = prima
		return false
	}
	return true
}

// boostPiuTogliSegno: il cambio non è riuscito: lo tolgo da boost.json.
func boostPiuTogliSegno(pid uint32, creato uint64) {
	bMu.Lock()
	defer bMu.Unlock()
	s := loadBoost()
	if s.Piu == nil {
		return
	}
	s.Piu.Priorita = boostpiu.Togli(s.Piu.Priorita, pid, creato)
	if s.Piu.Vuoto() {
		s.Piu = nil
	}
	saveBoost()
}

// processiDellaSessione: numero e nome di tutti i processi (il nome come lo dà Windows).
func processiDellaSessione() map[uint32]string {
	out := map[uint32]string{}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return out
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		out[pe.ProcessID] = windows.UTF16ToString(pe.ExeFile[:])
	}
	return out
}

// boostPiuSottofondo: i programmi in sottofondo noti vanno a priorità più bassa. Restituisce i nomi
// abbassati.
func boostPiuSottofondo(gioco string) []string {
	var nomi []string
	for pid, exe := range processiDellaSessione() {
		mia := stessaSessione(pid)
		if !boostpiu.DaSvuotare(exe, mia, gioco) {
			continue
		}
		h, creato, classe, ok := processoAperto(pid, boostPiuAccessoPr)
		if !ok {
			continue
		}
		if boostpiu.DaAbbassare(exe, classe, mia, gioco) {
			p := boostpiu.Priorita{Pid: pid, Creato: creato, Exe: exe, Prima: classe, Messa: boostpiu.Inferiore}
			if boostPiuSegna(p) {
				if windows.SetPriorityClass(h, boostpiu.Inferiore) == nil {
					if n := strings.TrimSuffix(exe, ".exe"); !hasStr(nomi, n) {
						nomi = append(nomi, n)
					}
				} else {
					boostPiuTogliSegno(pid, creato)
				}
			}
		}
		// 3.3.3: niente più "memoria tolta" ai programmi in sottofondo (EmptyWorkingSet). Windows la
		// ridava subito e non cambiava gli FPS: ai giocatori esperti sembrava un "RAM cleaner".
		windows.CloseHandle(h)
	}
	return nomi
}

// baseNome: il nome del file di un percorso di Windows.
func baseNome(p string) string {
	if i := strings.LastIndexAny(p, `\/`); i >= 0 {
		return p[i+1:]
	}
	return p
}

// servizioStato: il servizio gira? (e se c'è). Avvio letto dal registro (Start).
func servizioStato(nome string) (gira, fermo bool, avvio uint32, ok bool) {
	stato, avvio, ok := servizioStatoNum(nome)
	return ok && stato == windows.SERVICE_RUNNING, ok && stato == windows.SERVICE_STOPPED, avvio, ok
}

// servizioStatoNum: lo stato vero del servizio (SERVICE_STOPPED, STOP_PENDING…) e il tipo di avvio.
func servizioStatoNum(nome string) (stato, avvio uint32, ok bool) {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return 0, 0, false
	}
	defer windows.CloseServiceHandle(m)
	n, _ := windows.UTF16PtrFromString(nome)
	h, err := windows.OpenService(m, n, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return 0, 0, false
	}
	defer windows.CloseServiceHandle(h)
	var st windows.SERVICE_STATUS
	if windows.QueryServiceStatus(h, &st) != nil {
		return 0, 0, false
	}
	avvio = boostpiu.AvvioDisattivato
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\`+nome, registry.QUERY_VALUE); err == nil {
		if v, _, err := k.GetIntegerValue("Start"); err == nil {
			avvio = uint32(v)
		}
		k.Close()
	}
	return st.CurrentState, avvio, true
}

// servizioComanda: ferma (stop = true) o avvia il servizio e aspetta al massimo 8 secondi.
func servizioComanda(nome string, stop bool) bool {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return false
	}
	defer windows.CloseServiceHandle(m)
	n, _ := windows.UTF16PtrFromString(nome)
	acc := uint32(windows.SERVICE_QUERY_STATUS | windows.SERVICE_START)
	if stop {
		acc = windows.SERVICE_QUERY_STATUS | windows.SERVICE_STOP
	}
	h, err := windows.OpenService(m, n, acc)
	if err != nil {
		return false
	}
	defer windows.CloseServiceHandle(h)
	var st windows.SERVICE_STATUS
	if stop {
		if windows.ControlService(h, windows.SERVICE_CONTROL_STOP, &st) != nil {
			return false
		}
	} else if windows.StartService(h, 0, nil) != nil {
		return false
	}
	vuole := uint32(windows.SERVICE_RUNNING)
	if stop {
		vuole = windows.SERVICE_STOPPED
	}
	for i := 0; i < 16; i++ {
		if windows.QueryServiceStatus(h, &st) == nil && st.CurrentState == vuole {
			return true
		}
		time.Sleep(500 * time.Millisecond)
	}
	return false
}

// boostPiuFermaRicerca: indicizzazione della ricerca in pausa (solo se gira e parte da sola con
// Windows). Scritto in boost.json PRIMA di fermarla.
func boostPiuFermaRicerca() bool { return boostPiuFermaServizio("WSearch") }

// boostPiuFermaDownload (3.3.3, punto 93): download di aggiornamenti e app dello Store in pausa mentre
// giochi (Ottimizzazione recapito, DoSvc), solo se Windows Update NON sta lavorando adesso (mai a metà
// di un'installazione). Si riaccende sempre allo spegnimento del Boost, come la ricerca. Il servizio
// Windows Update e le tue impostazioni degli aggiornamenti non si toccano.
func boostPiuFermaDownload() bool {
	if windowsUpdateOccupato() != wuocc.Libero {
		return false
	}
	return boostPiuFermaServizio("DoSvc")
}

// boostPiuFermaServizio: un servizio di boostpiu.ServiziPausa fermato (solo se gira e parte da solo
// con Windows). Scritto in boost.json PRIMA di fermarlo (se non si scrive, non lo fermo).
func boostPiuFermaServizio(nome string) bool {
	gira, _, avvio, ok := servizioStato(nome)
	if !ok || !boostpiu.ServizioDaFermare(nome, gira, avvio) {
		return false
	}
	bMu.Lock()
	s := loadBoost()
	if !s.On && bGame == "" {
		bMu.Unlock()
		return false
	}
	if s.Piu == nil {
		s.Piu = &boostpiu.Stato{}
	}
	nuovo := !hasStr(s.Piu.Servizi, nome)
	if nuovo {
		s.Piu.Servizi = append(s.Piu.Servizi, nome)
	}
	if !saveBoost() { // P11: com'era non scritto su disco: non lo fermo
		if nuovo {
			s.Piu.Servizi = removeStr(s.Piu.Servizi, nome)
		}
		if s.Piu.Vuoto() {
			s.Piu = nil
		}
		bMu.Unlock()
		return false
	}
	bMu.Unlock()
	if servizioComanda(nome, true) {
		return true
	}
	// Non si è fermata. Se gira ancora (per esempio Tasso senza permessi da amministratore) la tolgo da
	// boost.json: non c'è niente da rimettere. Se si sta fermando (ci mette tanto) resta segnata, così
	// allo spegnimento la riaccendo.
	if gira, _, _, ok := servizioStato(nome); ok && gira {
		bMu.Lock()
		if s := loadBoost(); s.Piu != nil {
			var resto []string
			for _, x := range s.Piu.Servizi {
				if x != nome {
					resto = append(resto, x)
				}
			}
			s.Piu.Servizi = resto
			if s.Piu.Vuoto() {
				s.Piu = nil
			}
			saveBoost()
		}
		bMu.Unlock()
	}
	return false
}

// boostPiuTimer: risoluzione del timer a 1 ms, solo dove aiuta il gioco (boostpiu.TimerUtile).
// Vale finché Tasso è aperto: se Tasso si chiude o si blocca, Windows la toglie da solo.
func boostPiuTimer() bool {
	if !boostpiu.TimerUtile(winBuild()) || bTimer.Load() {
		return false
	}
	if r, _, _ := pTimeBeginPeriod.Call(1); r != 0 { // TIMERR_NOERROR = 0
		return false
	}
	bTimer.Store(true)
	return true
}

// boostPiuAccendi: le parti nuove del Boost all'accensione (boostOnOK). Chiamare con bOpMu preso.
// Quello che riesce davvero va anche nel riepilogo della sessione (bSess).
func boostPiuAccendi() []string {
	var msgs []string
	gioco := safeName(runningGame())
	nomi := boostPiuSottofondo(gioco)
	if len(nomi) > 0 {
		msgs = append(msgs, "Programmi in sottofondo con priorità più bassa: "+strings.Join(nomi, ", ")+".")
	}
	ricerca := boostPiuFermaRicerca()
	if ricerca {
		msgs = append(msgs, "Indicizzazione della ricerca di Windows in pausa: riparte quando spegni il Boost.")
	}
	if boostPiuFermaDownload() { // punto 93
		msgs = append(msgs, "Download degli aggiornamenti di Windows e dello Store in pausa: riprendono da soli quando spegni il Boost.")
	}
	timer := boostPiuTimer()
	if timer {
		msgs = append(msgs, "Timer di Windows più preciso (1 ms) finché il Boost è acceso.")
	}
	boostSessione(func(s *boostpiu.Sessione) {
		s.Rallentati = boostpiu.AggiungiNomi(s.Rallentati, nomi...)
		s.Ricerca = s.Ricerca || ricerca
		s.Timer = s.Timer || timer
	})
	return msgs
}

// boostPiuPartita: un gioco si è appena aperto con il Boost acceso: di nuovo i programmi in sottofondo
// (quelli partiti nel frattempo). La priorità del gioco non si tocca. Chiamare con bOpMu preso.
func boostPiuPartita(gioco string) []string {
	var msgs []string
	nomi := boostPiuSottofondo(gioco)
	if len(nomi) > 0 {
		msgs = append(msgs, "Programmi in sottofondo con priorità più bassa: "+strings.Join(nomi, ", ")+".")
	}
	boostSessione(func(s *boostpiu.Sessione) {
		s.Rallentati = boostpiu.AggiungiNomi(s.Rallentati, nomi...)
	})
	return msgs
}

// pianoAlto: il piano "Prestazioni elevate" di Windows.
const pianoAlto = "8c5e7fda-e8bf-4a96-9a85-a6e23a8c635c"

// pianoAttivoOra: il piano energetico attivo ("" se non si legge).
func pianoAttivoOra() string {
	g, err := enVera{}.PianoAttivo()
	if err != nil {
		return ""
	}
	return strings.ToLower(g)
}

// modoGiocoSpento: la Modalità Gioco di Windows è spenta (AutoGameModeEnabled = 0). Senza il valore
// è accesa (è il valore di Windows).
func modoGiocoSpento() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\GameBar`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("AutoGameModeEnabled")
	return err == nil && v == 0
}

// boostPiuRipristina rimette quello che il Boost più potente ha cambiato. restano = qualcosa non si è
// potuto rimettere (resta in boost.json: "Rimetti com'era" ci riprova).
func boostPiuRipristina() (msgs []string, restano bool) {
	bMu.Lock()
	s := loadBoost()
	var st boostpiu.Stato
	if s.Piu != nil {
		st.Priorita = append([]boostpiu.Priorita(nil), s.Piu.Priorita...)
		st.Servizi = append([]string(nil), s.Piu.Servizi...)
	}
	bMu.Unlock()
	rimesse := 0
	for _, p := range st.Priorita {
		// Le priorità valgono solo finché il processo è aperto: se è chiuso (o il numero è di un altro
		// processo) non c'è niente da rimettere. Se Windows rifiuta, il processo resta così fino alla
		// sua chiusura: non riprovo all'infinito.
		h, creato, classe, ok := processoAperto(p.Pid, boostPiuAccessoPr)
		if !ok {
			continue
		}
		if boostpiu.DaRimettere(p, creato, classe) && windows.SetPriorityClass(h, p.Prima) == nil {
			rimesse++
		}
		windows.CloseHandle(h)
	}
	var servizi []string
	riaccesa, download := false, false
	for _, n := range st.Servizi {
		// giro 2 (N-02): se si sta ancora fermando aspetto (al massimo boostpiu.AttesaArresto) e poi lo
		// riaccendo. Se non basta resta in boost.json: "Rimetti com'era" e il prossimo avvio di Tasso ci riprovano.
		scade := time.Now().Add(boostpiu.AttesaArresto)
		for {
			stato, avvio, ok := servizioStatoNum(n)
			if !ok {
				break // non c'è o non lo posso leggere: niente da fare
			}
			az := boostpiu.AzioneRiaccendi(n, stato, avvio)
			if az == boostpiu.ServizioAspetta && time.Now().Before(scade) {
				time.Sleep(500 * time.Millisecond)
				continue
			}
			switch az {
			case boostpiu.ServizioAvvia:
				if servizioComanda(n, false) {
					if strings.EqualFold(n, "DoSvc") {
						download = true
					} else {
						riaccesa = true
					}
				} else {
					servizi = append(servizi, n)
				}
			case boostpiu.ServizioAspetta: // ancora in arresto dopo l'attesa
				servizi = append(servizi, n)
			}
			break
		}
	}
	if bTimer.Swap(false) {
		pTimeEndPeriod.Call(1)
	}
	bMu.Lock()
	if s := loadBoost(); s.Piu != nil {
		// tengo solo i servizi non riaccesi; i processi cambiati nel frattempo (Boost riacceso) restano
		var nuovi []boostpiu.Priorita
		for _, p := range s.Piu.Priorita {
			if boostpiu.Trova(st.Priorita, p.Pid, p.Creato) < 0 {
				nuovi = append(nuovi, p)
			}
		}
		s.Piu = boostpiu.Pulisci(&boostpiu.Stato{Priorita: nuovi, Servizi: servizi})
		saveBoost()
	}
	bMu.Unlock()
	if rimesse > 0 {
		msgs = append(msgs, "Priorità dei programmi rimesse come prima.")
	}
	if download { // punto 93
		msgs = append(msgs, "Download degli aggiornamenti ripartiti.")
	}
	if riaccesa {
		msgs = append(msgs, "Indicizzazione della ricerca di Windows riaccesa.")
	}
	return msgs, len(servizi) > 0
}

// boostPiuDaRimettere: c'è qualcosa del Boost più potente ancora da rimettere.
func boostPiuDaRimettere(s *boostState) bool { return s != nil && !s.Piu.Vuoto() }
