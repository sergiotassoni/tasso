package main

// Ottimizza tutto: il giro completo (prima misura, modifiche una alla volta, seconda misura) e le
// misure dell'Ufficio (tempo di accensione letto da Windows, apertura dei programmi di tutti i giorni).

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"tasso/maiuscole"
	"tasso/ottimizza"
	"tasso/promemoria"
	"tasso/votopc"
)

var (
	ottCancelMu sync.Mutex
	ottCancel   context.CancelFunc
)

// pausaOtt: aspetta d (per dare il tempo di vedere l'interruttore che si muove), o meno se premi Fermati.
func pausaOtt(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// giroOtt: Ottimizza tutto dall'inizio alla fine. Gira in sottofondo (async "ottimizza").
func giroOtt(modo string) {
	if !claimRun() {
		emit("onOttStato", map[string]interface{}{"fase": "errore", "msg": "Tasso sta facendo un altro lavoro (pulizia o aggiornamento): aspetta che finisca e riprova."})
		return
	}
	defer releaseRun()
	ottInCorso.Store(true)
	defer ottInCorso.Store(false)
	ottStop.Store(false)
	ottSkip.Store(false)
	ctx, cancel := context.WithCancel(context.Background())
	ottCancelMu.Lock()
	ottCancel = cancel
	ottCancelMu.Unlock()
	defer func() {
		ottCancelMu.Lock()
		ottCancel = nil
		ottCancelMu.Unlock()
		cancel()
	}()
	sveglio := tienSveglio() // il PC non va in sospensione a metà
	defer sveglio()

	potaRegistri(filepath.Join(appDir, "logs"), registriDaTenere) // runner.go: anche gli ottimizza_*.txt non crescono per sempre
	logPath := filepath.Join(appDir, "logs", "ottimizza_"+time.Now().Format("20060102_150405")+".txt")
	lf, _ := apriLogApp(logPath, os.O_RDWR|os.O_CREATE|os.O_TRUNC)
	var logMu sync.Mutex
	logf := func(s string) {
		logMu.Lock()
		defer logMu.Unlock()
		if lf != nil {
			fmt.Fprintln(lf, time.Now().Format("15:04:05")+"  "+trGo(s))
		}
	}
	defer func() {
		if lf != nil {
			lf.Close()
		}
	}()
	logf(fmt.Sprintf("Tasso %s - Ottimizza tutto (%s)", appVersion, modo))

	// 1. prima misura
	emit("onOttStato", map[string]interface{}{"fase": "misura", "modo": modo})
	battPrima := onBattery() // C1B-6: prima e dopo si confrontano solo con la stessa corrente
	prima, comp := misuraOtt(ctx, modo, true, logf)
	if ottStop.Load() {
		logf("Fermato da te durante la prima misura: non ho cambiato niente.")
		emit("onOttStato", map[string]interface{}{"fase": "fermato", "msg": "Fermato: non ho cambiato niente."})
		return
	}

	// 2. le modifiche, una alla volta. Prima la foto di com'era Windows (se non c'è ancora): così
	// "Rimetti tutto com'era" non prende mai come "com'era" il piano o un valore messo da Tasso.
	if !ensureSnapshotOtt() {
		logf("Foto di com'era Windows non salvata: vado avanti, ogni modifica ha comunque il suo com'era.")
	}
	elenco := ottimizza.Elenco(modo)
	emit("onOttStato", map[string]interface{}{"fase": "sistemo", "modo": modo, "totale": len(elenco)})
	a := ambienteOtt(ctx, logf)
	// fin331-17 (3): un punto di ripristino una volta, PRIMA di ogni cambio, in Gaming e in Ufficio
	// (prima c'era solo in Ufficio e dopo i cambi "win"). Se ce n'è già uno delle ultime 24 ore il
	// passo lo usa senza crearne un altro. Se non riesce vado avanti: ogni voce ha il suo com'era.
	if !ottStop.Load() {
		if _, err := (pulVero{ctx: ctx, log: logf}).Pulisci("backup"); err != nil {
			logf("Punto di ripristino non creato (" + err.Error() + "): vado avanti, ogni modifica ha comunque il suo com'era.")
		}
	}
	var fatteOra []string
	fatte, pulite, fatti := 0, 0, 0
	nonRiuscite, saltate, parziali := 0, 0, 0
	giaAPosto, daTe := 0, 0 // giro 9: solo per il registro "Fine"
	nonTornate := 0         // 3.3.3 (AZ2): non riuscite e non tornate com'erano (restano in Rimetti com'era)
	for _, c := range ottimizza.Categorie(modo) {
		if ottStop.Load() {
			break
		}
		ottSkip.Store(false)
		emitRaw("onOttCat", map[string]interface{}{"cat": c.ID})
		if c.Chiedi {
			n := contaAvvioOtt()
			emitRaw("onOttAvvio", map[string]interface{}{"n": n})
			logf(fmt.Sprintf("Programmi all'avvio accesi: %d (decidi tu quali togliere).", n))
			pausaOtt(ctx, 1500*time.Millisecond)
			continue
		}
		for _, m := range elenco {
			if m.Categoria != c.ID || ottStop.Load() {
				continue
			}
			if ottSkip.Load() {
				e := ottimizza.Esito{ID: m.ID, Stato: ottimizza.VoceSaltata, Motivo: "Saltata da te: resta com'era."}
				fatti++
				saltate++
				daTe++
				emit("onOttPasso", map[string]interface{}{"id": m.ID, "cat": c.ID, "fase": "fine", "esito": e, "fatti": fatti, "totale": len(elenco)})
				continue
			}
			emitRaw("onOttPasso", map[string]interface{}{"id": m.ID, "cat": c.ID, "fase": "inizio", "fatti": fatti, "totale": len(elenco)})
			pausaOtt(ctx, 700*time.Millisecond)
			if ottStop.Load() {
				break
			}
			ottMu.Lock()
			st := caricaOtt()
			e := ottimizza.Esegui(m, a, st, salvaOtt)
			ottMu.Unlock()
			logf(m.ID + ": " + e.Stato + " - " + e.Motivo)
			if e.Stato == ottimizza.VoceFatta {
				fatteOra = append(fatteOra, m.ID)
			}
			// 3.3.3 (AZ2): non riuscita e il valore di Tasso è rimasto: se fermi la rimetto com'era anche lei
			if e.Stato == ottimizza.VoceErrore && e.Motivo == ottimizza.MsgNonRimetto {
				fatteOra = append(fatteOra, m.ID)
				nonTornate++
			}
			// F04-6: anche quelle già messe da Tasso in un giro di prima (restano attive, con l'interruttore)
			if e.Stato == ottimizza.VoceFatta || e.Stato == ottimizza.VoceAPosto && e.Motivo == ottimizza.MsgGiaFatta {
				fatte++
			}
			if e.Stato == ottimizza.VoceAPosto {
				giaAPosto++ // giro 9: per il registro "Fine" (anche quelle già messe da Tasso in un giro di prima)
			}
			if e.Stato == ottimizza.VocePulita {
				pulite++
				if e.Motivo == ottimizza.MsgPuliziaErrore {
					parziali++
				}
			}
			if e.Stato == ottimizza.VoceErrore {
				nonRiuscite++
			}
			if e.Stato == ottimizza.VoceSaltata {
				saltate++
			}
			fatti++
			emit("onOttPasso", map[string]interface{}{"id": m.ID, "cat": c.ID, "fase": "fine", "esito": e, "fatti": fatti, "totale": len(elenco),
				"parziale": e.Stato == ottimizza.VocePulita && e.Motivo == ottimizza.MsgPuliziaErrore})
			pausaOtt(ctx, 350*time.Millisecond)
		}
	}
	if ottStop.Load() {
		// Fermati: rimetto com'era quello che ho cambiato in questo giro
		a2 := ambienteRimettiOtt(context.Background(), logf)
		ottMu.Lock()
		st := caricaOtt()
		errori := 0
		for i := len(fatteOra) - 1; i >= 0; i-- {
			e := ottimizza.Rimetti(fatteOra[i], a2, st, salvaOtt)
			logf(fatteOra[i] + ": " + e.Stato + " - " + e.Motivo)
			if e.Stato == ottimizza.VoceErrore {
				errori++
			}
		}
		ottMu.Unlock()
		msg := "Fermato: ho rimesso com'era quello che avevo cambiato."
		switch {
		case errori > 0:
			msg = "Fermato: qualcosa non è tornato com'era. Lo trovi in Rimetti com'era, da dove puoi riprovare."
		case pulite > 0 && len(fatteOra) == 0:
			// 3.3.3 (AZ2): solo pulizie, nessuna impostazione da rimettere
			msg = "Fermato: non ho cambiato impostazioni (i file inutili già tolti non tornano)."
		case pulite > 0:
			msg = "Fermato: ho rimesso com'era quello che avevo cambiato (i file inutili già tolti non tornano)."
		case len(fatteOra) == 0:
			msg = "Fermato: non ho cambiato niente."
		}
		logf(msg)
		togliFotoSoloOtt() // P3: niente di suo resta cambiato, la foto fatta per questo giro non serve
		emit("onOttStato", map[string]interface{}{"fase": "fermato", "msg": msg})
		return
	}

	// 3. seconda misura e risultato
	emit("onOttStato", map[string]interface{}{"fase": "dopo", "modo": modo})
	// S04 (3.3.3): con ctx, "Fermati" (o Tasso che si chiude, fermaGiroOtt) interrompe anche questa misura
	// (prima durava 30-40 s lo stesso). Le modifiche restano: è solo il confronto che manca.
	dopo, comp2 := misuraOtt(ctx, modo, false, logf)
	if len(comp2) > 0 {
		comp = comp2
	}
	r := &ottimizza.Risultato{Modo: modo, Quando: time.Now().Format(time.RFC3339), Prima: prima, Dopo: &dopo, Componenti: comp, Fatte: fatte, Pulite: pulite, Totale: len(elenco), NonRiuscite: nonRiuscite, Saltate: saltate, Parziali: parziali, NonTornate: nonTornate}
	if ctx.Err() != nil {
		// misura a metà: un confronto con valori mancanti sarebbe falso
		r.Dopo = nil
		logf("Misura dopo interrotta: niente confronto prima e dopo. Le modifiche fatte restano (le togli con Rimetti com'era).")
	} else if b := onBattery(); b != battPrima {
		// C1B-6 (3.3.3): a batteria processore e scheda video vanno molto più piano: un confronto tra una
		// misura a corrente e una a batteria mostrerebbe un miglioramento o un peggioramento finto
		r.Dopo = nil
		logf(msgCorrenteCambiata(battPrima))
	}
	if modo == ottimizza.ModoUfficio && prima.Accensione > 0 {
		r.AccInAttesa = true // l'accensione "dopo" si misura alla prossima riaccensione del PC
	}
	ottMu.Lock()
	st := caricaOtt()
	st.Risultati[modo] = r
	_ = salvaOtt(st)
	ottMu.Unlock()
	// giro 9 (reparto Gaming ⚪): il registro distingue le modifiche fatte adesso da quelle già a posto e
	// da quelle che su questo PC non servono (prima "10 fatte su 19" sembrava un lavoro a metà).
	// 3.3.3 (AZ2): le non riuscite rimaste cambiate si contano a parte (fatteOra ha anche loro)
	logf(fmt.Sprintf("Fine: %d cambiate adesso, %d già a posto, %d non servono su questo PC, %d saltate da te, %d non riuscite (%d non tornate com'erano: sono in Rimetti com'era), %d pulizie (in tutto %d).",
		len(fatteOra)-nonTornate, giaAPosto, saltate-daTe, daTe, nonRiuscite, nonTornate, pulite, len(elenco)))
	emit("onOttStato", map[string]interface{}{"fase": "fine", "info": infoOtt()})
}

// msgCorrenteCambiata (C1B-6): niente confronto prima/dopo perché è cambiata la corrente.
func msgCorrenteCambiata(primaBatteria bool) string {
	if primaBatteria {
		return "Non confronto prima e dopo: prima eri a batteria, dopo a corrente."
	}
	return "Non confronto prima e dopo: prima eri a corrente, dopo a batteria."
}

// contaAvvioOtt: quanti programmi partono all'avvio (stesso elenco della pagina Avvio del PC).
func contaAvvioOtt() int {
	r := runPS(startupListScript, 2*time.Minute, nil)
	list, _ := decodeJSON(r.JSON).([]interface{})
	n := 0
	for _, it := range list {
		if m, ok := it.(map[string]interface{}); ok && m["enabled"] == true {
			n++
		}
	}
	return n
}

// ---------------- Le misure ----------------

func nomeWindowsOtt() string {
	if winBuild() >= 22000 {
		return "Windows 11"
	}
	return "Windows 10"
}

func tipoDiscoOtt(k string) string {
	switch k {
	case "nvme":
		return "SSD NVMe"
	case "ssd":
		return "SSD"
	case "hdd":
		return "HDD"
	}
	return ""
}

func ramTestoOtt(gb float64, tipo string, mts int) string {
	s := ""
	if gb > 0 {
		u := "GB"
		if curLang() == "fr" {
			u = "Go" // come fmtBytes: Ko/Mo/Go in francese
		}
		s = fmt.Sprintf("%.0f %s", gb, u)
		if tipo != "" {
			s += " " + tipo
		}
	}
	if mts > 0 {
		if s != "" {
			s += " · "
		}
		s += fmt.Sprintf("%d MT/s", mts)
	}
	return s
}

// misuraOtt: la misura di prima (prima=true) o di dopo. Manda alla finestra l'avanzamento, i
// componenti man mano che li legge e i numeri appena ci sono.
func misuraOtt(ctx context.Context, modo string, prima bool, logf func(string)) (ottimizza.Misura, []ottimizza.Componente) {
	m := ottimizza.Misura{Quando: time.Now().Format(time.RFC3339)}
	valori := map[string]interface{}{}
	var comps []map[string]interface{}
	// L'avanzamento segue il lavoro vero: ogni parte ha i suoi secondi stimati (quelli del Voto e
	// dell'apertura dei programmi presi dalla misura di prima, se c'è), e "resta" si aggiorna man mano.
	stima := stimeOtt()
	votoTot := 0.0
	for _, d := range stima.voto {
		votoTot += d
	}
	gioco := modo != ottimizza.ModoUfficio
	fase := 0.0 // 3.3.3: niente più apertura dei programmi (Esplora file, Blocco note, browser)
	if gioco {
		fase = 34 // la scena di prova: 3 secondi di riscaldamento e 30 di misura
	}
	resta := 1.5 + fase + votoTot
	prog := func(pct float64, testo string) {
		emit("onOttMisura", map[string]interface{}{"prima": prima, "pct": math.Round(pct), "testo": testo,
			"secondi": int(math.Max(1, math.Round(resta))), "valori": valori, "componenti": comps})
	}
	// componenti (Leggo i componenti…)
	prog(1, "Leggo i componenti…")
	info := leggiInfoPC()
	schede := schedeVideo()
	best, _, _, gpuOk := votopc.SceltaGPU(schede, info.Portatile)
	ramTipo, _ := votopc.TipoRAMCPU(info.RAMSMBIOS, info.RAMMTs, info.CPU)
	voci := [][2]string{{"cpu", info.CPU}, {"gpu", ""}, {"ram", ramTestoOtt(info.RAMGB, ramTipo, info.RAMMTs)}, {"disco", tipoDiscoOtt(info.Disco)}}
	if gpuOk {
		voci[1][1] = best.Nome
	}
	for i, v := range voci {
		comps = append(comps, map[string]interface{}{"chiave": v[0], "nome": v[1]})
		resta = 1.5 - float64(i)*0.35 + fase + votoTot
		prog(2+float64(i)*2, "Leggo i componenti…")
		pausaOtt(ctx, 350*time.Millisecond)
	}
	resta = fase + votoTot
	pct := 10.0
	if gioco {
		// la scena di prova DirectX: FPS medi e più bassi (1%)
		prog(pct, "Misuro gli FPS…")
		durate, err := scenaFPS(ctx, 30*time.Second, func(f float64) {
			testo := "Misuro gli FPS…"
			if f > 0.6 {
				testo = "Misuro gli FPS più bassi…"
			}
			resta = (1-f)*30 + votoTot
			prog(10+f*40, testo)
		})
		if err == nil {
			m.FPSMedi, m.FPSBassi, m.FPSOk = ottimizza.StatFotogrammi(durate)
		}
		if ctx.Err() != nil {
			// Fermati: niente avviso "la scena non è partita" (non è vero, l'hai fermata tu)
		} else if !m.FPSOk {
			m.FPSMotivo = "La scena di prova DirectX non è partita su questo PC: continuo senza FPS."
			if err != nil {
				logf("Scena di prova: " + err.Error())
			}
			emit("onOttAvviso", map[string]interface{}{"msg": m.FPSMotivo})
		} else {
			valori["fps"], valori["fps1"] = math.Round(m.FPSMedi), math.Round(m.FPSBassi)
			logf(fmt.Sprintf("FPS medi %.0f, più bassi (1%%) %.0f", m.FPSMedi, m.FPSBassi))
		}
		pct = 50
	} else {
		if prima {
			prog(pct, "Leggo il tempo di accensione…")
			l, motivo := leggiAccensioniOtt()
			u, ok := ottimizza.UltimaAccensione(l)
			// 3.3.4: Windows può smettere di scrivere quel tempo (sul PC di Sergio da ottobre 2025): un numero vecchio
			// non si confronta con niente
			if ok && ottimizza.AccensioneFerma(l, avviiOtt(), u.Inizio, time.Now()) {
				ok, motivo = false, msgAccFerma
			}
			if ok {
				m.Accensione, m.AccQuando = u.Ms, u.Inizio.Format(time.RFC3339)
				valori["acc"] = math.Round(float64(u.Ms)/100) / 10
				logf(fmt.Sprintf("Accensione del PC: %s s", secondiUnaCifra(float64(u.Ms)/1000)))
			} else {
				m.AccMotivo = motivo
				emit("onOttAvviso", map[string]interface{}{"msg": motivo})
			}
		}
		pct = 15
		// 3.3.3 (Sergio 18/12, "mi apre delle cartelle, non si dovrebbero aprire"): la misura non apre più
		// Esplora file, Blocco note e browser. Restano l'accensione e il voto al PC. Il codice di aperturaOtt
		// resta per la prova a mano (--prova-ottimizza=apertura).
		m.Apertura = map[string]int{}
		if p, _, ok := ottimizza.AperturaTotale(m.Apertura, nil); ok {
			valori["apertura"] = math.Round(p*10) / 10
		}
		pct = 45
	}
	if ctx.Err() != nil {
		return m, nil
	}
	// il Voto al PC completo: 6 prove. La barra va avanti con le prove vere (e dentro ogni prova con
	// il tempo che ci ha messo l'altra volta, senza mai passarla); al 100% solo quando è finito.
	resta = votoTot
	prog(pct, "Calcolo il Voto al PC…")
	var passoMu sync.Mutex
	passoI, passoT, fatte := 0, time.Now(), [6]float64{}
	avanti := func() {
		passoMu.Lock()
		i, el := passoI, time.Since(passoT).Seconds()
		passoMu.Unlock()
		if i >= len(stima.voto) {
			return
		}
		fatto, dopoI := 0.0, 0.0
		for k, d := range stima.voto {
			if k < i {
				fatto += d
			} else if k > i {
				dopoI += d
			}
		}
		fatto += math.Min(el, stima.voto[i]*0.9)
		resta = math.Max(0.5, stima.voto[i]-el) + dopoI
		prog(math.Min(99, pct+(100-pct)*fatto/votoTot), "Calcolo il Voto al PC…")
	}
	fermo, finito := make(chan struct{}), make(chan struct{})
	go func() {
		defer guard("ottimizza:avanzamento")
		defer close(finito)
		for {
			select {
			case <-fermo:
				return
			case <-time.After(500 * time.Millisecond):
				avanti()
			}
		}
	}()
	etichetta := "ottimizza-dopo"
	if prima {
		etichetta = "ottimizza-prima"
	}
	r := runBenchPassi(etichetta, func(i int) {
		passoMu.Lock()
		if i > 0 && i-1 < len(fatte) {
			fatte[i-1] = time.Since(passoT).Seconds()
		}
		passoI, passoT = i, time.Now()
		passoMu.Unlock()
	})
	close(fermo)
	<-finito
	salvaStimaVotoOtt(fatte)
	m.Voto, m.Leggerezza = r.Total, r.Light
	if m.Voto <= 0 {
		if r.Light >= 0 {
			m.Voto = int(math.Max(1, math.Round(0.6*float64(score100(r.Score))+0.4*math.Max(1, float64(r.Light)))))
		} else {
			m.Voto = score100(r.Score) // leggerezza non misurata: solo la velocità dei componenti
		}
	}
	valori["voto"] = m.Voto
	var out []ottimizza.Componente
	if r.Params != nil {
		rp := r.Report
		nomeCPU, ram, disco := info.CPU, voci[2][1], voci[3][1]
		if rp != nil {
			if rp.Processore != "" {
				nomeCPU = rp.Processore
			}
			if s := ramTestoOtt(rp.RAMGB, rp.RAMTipo, rp.RAMMTs); s != "" {
				ram = s
			}
			if s := tipoDiscoOtt(rp.Disco); s != "" {
				disco = s
			}
		}
		out = []ottimizza.Componente{{Chiave: "cpu", Nome: nomeCPU, Voto: r.Params.Processore}}
		if r.Params.SchedaVideo > 0 {
			out = append(out, ottimizza.Componente{Chiave: "gpu", Nome: r.GPUName, Voto: r.Params.SchedaVideo})
		}
		out = append(out, ottimizza.Componente{Chiave: "ram", Nome: ram, Voto: r.Params.RAM})
		if r.Params.Disco > 0 {
			out = append(out, ottimizza.Componente{Chiave: "disco", Nome: disco, Voto: r.Params.Disco})
		}
		out = append(out, ottimizza.Componente{Chiave: "leggerezza", Nome: nomeWindowsOtt(), Voto: r.Params.Leggerezza})
		comps = nil
		for _, c := range out {
			comps = append(comps, map[string]interface{}{"chiave": c.Chiave, "nome": c.Nome})
		}
	}
	logf(fmt.Sprintf("Voto al PC: %d", m.Voto))
	resta = 0
	prog(100, "Misura finita")
	time.Sleep(900 * time.Millisecond) // il 100% si vede prima del passo dopo (o del risultato)
	return m, out
}

// Le stime dei secondi per l'avanzamento: all'inizio quelle tipiche, poi quelle vere dell'ultima
// misura (così la seconda misura sa quanto ci mette questo PC).
type stimeOttT struct {
	voto     [6]float64 // processore 1 core, tutti i core, memoria, disco, scheda video, leggerezza
	apertura float64
}

var (
	stimeOttMu sync.Mutex
	stimeOttV  = stimeOttT{voto: [6]float64{2.1, 2.1, 1.5, 2.5, 0.5, 4}, apertura: 25}
)

func stimeOtt() stimeOttT {
	stimeOttMu.Lock()
	defer stimeOttMu.Unlock()
	return stimeOttV
}

func salvaStimaVotoOtt(d [6]float64) {
	stimeOttMu.Lock()
	defer stimeOttMu.Unlock()
	for i, x := range d {
		if x > 0.05 && x < 300 {
			stimeOttV.voto[i] = x
		}
	}
}

func salvaStimaAperturaOtt(s float64) {
	stimeOttMu.Lock()
	defer stimeOttMu.Unlock()
	if s > 1 && s < 600 {
		stimeOttV.apertura = s
	}
}

// ---------------- Tempo di accensione (Windows) ----------------

var (
	wevtapiOtt = windows.NewLazySystemDLL("wevtapi.dll")
	pEvtQuery  = wevtapiOtt.NewProc("EvtQuery")
	pEvtNext   = wevtapiOtt.NewProc("EvtNext")
	pEvtRender = wevtapiOtt.NewProc("EvtRender")
	pEvtClose  = wevtapiOtt.NewProc("EvtClose")
)

const (
	msgAccAdmin   = "Per leggere il tempo di accensione serve Tasso aperto come amministratore: lo salto."
	msgAccNoLog   = "Windows su questo PC non registra il tempo di accensione: lo salto."
	msgAccFerma   = "Windows su questo PC non registra più il tempo di accensione: non si può confrontare."
	msgAccNessuna = "Windows non ha ancora registrato un'accensione da leggere (lo fa qualche minuto dopo l'accensione): lo salto."
)

// eventiOtt: gli ultimi eventi (al massimo 30, dal più nuovo) di un registro di Windows, in XML.
func eventiOtt(registro, domanda string) ([]string, error) {
	canale, _ := windows.UTF16PtrFromString(registro)
	query, _ := windows.UTF16PtrFromString(domanda)
	const channelPath, reverse = 0x1, 0x200
	h, _, errQ := pEvtQuery.Call(0, uintptr(unsafe.Pointer(canale)), uintptr(unsafe.Pointer(query)), channelPath|reverse)
	if h == 0 {
		return nil, errQ
	}
	defer pEvtClose.Call(h)
	var out []string
	for giri := 0; giri < 3; giri++ {
		var ev [10]uintptr
		var n uint32
		if r, _, _ := pEvtNext.Call(h, 10, uintptr(unsafe.Pointer(&ev[0])), 2000, 0, uintptr(unsafe.Pointer(&n))); r == 0 || n == 0 {
			break
		}
		for i := uint32(0); i < n; i++ {
			if x := renderEventoOtt(ev[i]); x != "" {
				out = append(out, x)
			}
			pEvtClose.Call(ev[i])
		}
	}
	return out, nil
}

// avviiOtt: quando si è acceso il PC (Kernel-Boot 27). Windows li scrive sempre, anche quando non misura più il
// tempo di accensione (evento 100).
func avviiOtt() []time.Time {
	defer guard("ottimizza:avvii")
	if pEvtQuery.Find() != nil {
		return nil
	}
	ev, _ := eventiOtt("System", "*[System[Provider[@Name='Microsoft-Windows-Kernel-Boot'] and (EventID=27)]]")
	var out []time.Time
	for _, x := range ev {
		if t, ok := ottimizza.OraEvento(x); ok && !ottimizza.Risveglio(x) {
			out = append(out, t)
		}
	}
	return out
}

// leggiAccensioniOtt: le ultime accensioni dal registro eventi Diagnostics-Performance (evento
// 100, il tempo di accensione che misura Windows stesso). Nessun testo nella lingua di Windows.
func leggiAccensioniOtt() ([]ottimizza.Accensione, string) {
	defer guard("ottimizza:accensione")
	if pEvtQuery.Find() != nil {
		return nil, msgAccNoLog
	}
	ev, errQ := eventiOtt("Microsoft-Windows-Diagnostics-Performance/Operational", "*[System[(EventID=100)]]")
	if errQ == windows.ERROR_ACCESS_DENIED {
		return nil, msgAccAdmin
	} else if errQ != nil {
		return nil, msgAccNoLog
	}
	var out []ottimizza.Accensione
	for _, x := range ev {
		if a, err := ottimizza.LeggiEvento100(x); err == nil {
			out = append(out, a)
		}
	}
	if len(out) == 0 {
		return nil, msgAccNessuna
	}
	return out, ""
}

func renderEventoOtt(ev uintptr) string {
	const renderXML = 1
	var usato, props uint32
	pEvtRender.Call(0, ev, renderXML, 0, 0, uintptr(unsafe.Pointer(&usato)), uintptr(unsafe.Pointer(&props)))
	if usato == 0 || usato > 1<<20 {
		return ""
	}
	buf := make([]uint16, usato/2+1)
	if r, _, _ := pEvtRender.Call(0, ev, renderXML, uintptr(len(buf)*2), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&usato)), uintptr(unsafe.Pointer(&props))); r == 0 {
		return ""
	}
	return windows.UTF16ToString(buf)
}

// accensioneDopoOtt: in Ufficio, cerca la prima accensione dopo Ottimizza tutto e la mette nel
// risultato. true se il risultato è cambiato.
func accensioneDopoOtt() bool {
	ottMu.Lock()
	st := caricaOtt()
	r := st.Risultati[ottimizza.ModoUfficio]
	ottMu.Unlock()
	if r == nil || !r.AccInAttesa || r.Dopo == nil {
		return false
	}
	fatto, err := time.Parse(time.RFC3339, r.Quando)
	if err != nil {
		return false
	}
	// G7-04: Ottimizza tutto fatto con l'orologio avanti: vale come adesso (e si salva), se no la prima
	// accensione dopo non si trovava finché l'orologio arrivava a quella data
	if ora, futura := promemoria.OraNonFutura(fatto, time.Now()); futura {
		fatto = ora
		ottMu.Lock()
		st = caricaOtt()
		if r2 := st.Risultati[ottimizza.ModoUfficio]; r2 != nil && r2.Quando == r.Quando {
			r2.Quando = ora.Format(time.RFC3339)
			_ = salvaOtt(st)
		}
		ottMu.Unlock()
	}
	l, _ := leggiAccensioniOtt()
	a, ok := ottimizza.AccensioneDopo(l, fatto)
	ferma := !ok && ottimizza.AccensioneFerma(l, avviiOtt(), fatto, time.Now())
	if !ok && !ferma {
		return false
	}
	ottMu.Lock()
	defer ottMu.Unlock()
	st = caricaOtt()
	r = st.Risultati[ottimizza.ModoUfficio]
	if r == nil || r.Dopo == nil {
		return false
	}
	if ferma { // 3.3.4: PC riacceso ma Windows non ha misurato: niente "al prossimo riavvio" per sempre
		r.Prima.Accensione, r.Prima.AccQuando, r.Prima.AccMotivo, r.AccInAttesa = 0, "", msgAccFerma, false
		return salvaOtt(st) == nil
	}
	r.Dopo.Accensione, r.Dopo.AccQuando, r.AccInAttesa = a.Ms, a.Inizio.Format(time.RFC3339), false
	return salvaOtt(st) == nil
}

// ---------------- Apertura dei programmi di tutti i giorni ----------------

var (
	ottEnumMu   sync.Mutex
	ottEnumList []uintptr
	ottEnumCb   = windows.NewCallback(func(hwnd, _ uintptr) uintptr {
		ottEnumList = append(ottEnumList, hwnd)
		return 1
	})
	pGetWindowOtt = user32.NewProc("GetWindow")
)

// classeOtt: la classe della finestra (per riconoscere le finestre di Esplora file: CabinetWClass).
func classeOtt(h uintptr) string {
	buf := make([]uint16, 128)
	n, _, _ := vtpGetClassName.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return windows.UTF16ToString(buf[:n])
}

// finestreOtt: le finestre principali visibili con il programma che le ha aperte (in minuscolo).
// Per Esplora file conta solo la finestra delle cartelle (CabinetWClass): le finestre di copia dei
// file, il desktop e la barra non sono "la finestra aperta da Tasso".
func finestreOtt() map[uintptr]string {
	ottEnumMu.Lock()
	ottEnumList = nil
	pEnumWindows.Call(ottEnumCb, 0)
	l := append([]uintptr(nil), ottEnumList...)
	ottEnumMu.Unlock()
	out := map[uintptr]string{}
	for _, h := range l {
		if v, _, _ := pIsWindowVisible.Call(h); v == 0 {
			continue
		}
		if o, _, _ := pGetWindowOtt.Call(h, 4); o != 0 { // GW_OWNER: finestre secondarie no
			continue
		}
		var pid uint32
		pGetWindowPid.Call(h, uintptr(unsafe.Pointer(&pid)))
		if pid == 0 {
			continue
		}
		exe := strings.ToLower(filepath.Base(processPath(pid)))
		if exe == "explorer.exe" && classeOtt(h) != "CabinetWClass" {
			continue
		}
		out[h] = exe
	}
	return out
}

// chiudiNuoveOtt: la finestra aperta da Tasso arrivata dopo il tempo massimo, o con Fermati. Guarda
// per qualche secondo e chiude al massimo UNA finestra nuova di quel programma (Tasso ne ha aperta
// una sola): se nel frattempo ne apri tu un'altra, resta aperta. WM_CLOSE: il Blocco note chiede di
// salvare, niente lavoro perso.
func chiudiNuoveOtt(prima map[uintptr]string, exe map[string]bool) {
	for t0 := time.Now(); time.Since(t0) < 6*time.Second; time.Sleep(300 * time.Millisecond) {
		for h, e := range finestreOtt() {
			if _, c := prima[h]; !c && exe[e] {
				pPostMessage.Call(h, 0x0010, 0, 0) // WM_CLOSE
				return
			}
		}
	}
}

// browserOtt: il programma del browser predefinito (dalla scelta dell'utente per i file .html,
// poi per i link https). "" se non si capisce.
func browserOtt() string {
	for _, k := range []string{`Software\Microsoft\Windows\CurrentVersion\Explorer\FileExts\.html\UserChoice`, `Software\Microsoft\Windows\Shell\Associations\UrlAssociations\https\UserChoice`} {
		prog, ok := regGet(registry.CURRENT_USER, k, "ProgId")
		if !ok || prog == "" || strings.ContainsAny(prog, `\/`) {
			continue
		}
		cmd, ok := regGet(registry.CLASSES_ROOT, prog+`\shell\open\command`, "")
		if !ok {
			continue
		}
		cmd = strings.TrimSpace(cmd)
		exe := ""
		if strings.HasPrefix(cmd, `"`) {
			if i := strings.Index(cmd[1:], `"`); i > 0 {
				exe = cmd[1 : 1+i]
			}
		} else if i, f := maiuscole.Indice(cmd, ".exe"); i > 0 { // indici del testo vero (D2)
			exe = cmd[:f]
		}
		if strings.HasSuffix(strings.ToLower(exe), ".exe") {
			return strings.ToLower(filepath.Base(exe))
		}
	}
	return ""
}

// aspettaFinestraOtt: il tempo dall'apertura alla prima finestra nuova di uno di questi programmi.
func aspettaFinestraOtt(ctx context.Context, prima map[uintptr]string, exe map[string]bool, apri func() bool) (time.Duration, uintptr) {
	t0 := time.Now()
	if !apri() {
		return 0, 0
	}
	for time.Since(t0) < 20*time.Second && ctx.Err() == nil {
		time.Sleep(25 * time.Millisecond)
		for h, e := range finestreOtt() {
			if _, c := prima[h]; !c && exe[e] {
				return time.Since(t0), h
			}
		}
	}
	return 0, 0
}

// aperturaOtt: apre e richiude Esplora file, Blocco note e il browser predefinito, come utente
// normale, e misura quanto ci mette ognuno a mostrare la finestra. Il browser si misura solo se
// non è già aperto (se no si aprirebbe una scheda in una finestra che c'è già).
// F05-4, misura onesta: ogni programma si apre due volte e conta solo la seconda, prima e dopo
// allo stesso modo. Così la misura "prima" non è a freddo (file ancora da leggere dal disco) e
// quella "dopo" a caldo: tutte e due sono a caldo, e la differenza è quella vera.
func aperturaOtt(ctx context.Context, onProg func(float64), logf func(string)) map[string]int {
	out := map[string]int{}
	docs := cartellaNota(windows.FOLDERID_Documents)
	if docs == "" {
		docs = os.Getenv("USERPROFILE")
	}
	pagina := filepath.Join(appDir, "tmp", "tasso-prova.html")
	_ = creaCartellaApp(filepath.Dir(pagina)) // dalla radice di appDir, niente giunzioni
	// pagina vuota con solo il titolo "Tasso": niente testo in una lingua sola (F05-14)
	_ = scriviFileApp(pagina, []byte("<!DOCTYPE html><html><head><meta charset=\"utf-8\"><title>Tasso</title></head><body></body></html>"), 0o644)
	br := browserOtt()
	browser := map[string]bool{}
	for _, e := range []string{"msedge.exe", "chrome.exe", "firefox.exe", "brave.exe", "opera.exe", "vivaldi.exe"} {
		browser[e] = true
	}
	if br != "" {
		browser = map[string]bool{br: true}
	}
	prove := []struct {
		id   string
		exe  map[string]bool
		apri func() bool
	}{
		{"esplora", map[string]bool{"explorer.exe": true}, func() bool { return docs != "" && openPath(explorerExe(), "\""+docs+"\"") }},
		{"blocconote", map[string]bool{"notepad.exe": true}, func() bool { return openPath(explorerExe(), "\""+filepath.Join(sistema32(), "notepad.exe")+"\"") }},
		{"browser", browser, func() bool { return fileExists(pagina) && openPath(explorerExe(), "\""+pagina+"\"") }},
	}
	for i, p := range prove {
		if ctx.Err() != nil {
			break
		}
		onProg(float64(i) / 3)
		prima := finestreOtt()
		if p.id == "browser" || p.id == "blocconote" {
			// già aperto: si aprirebbe solo una scheda (browser, Blocco note di Windows 11)
			aperto := false
			for _, e := range prima {
				if p.exe[e] {
					aperto = true
				}
			}
			if aperto || exeRunning(keysOtt(p.exe)) {
				logf(p.id + ": già aperto, non lo misuro (si aprirebbe solo una scheda).")
				continue
			}
		}
		for giro := 0; giro < 2 && ctx.Err() == nil; giro++ {
			if giro > 0 {
				prima = finestreOtt()
			}
			d, h := aspettaFinestraOtt(ctx, prima, p.exe, p.apri)
			if h == 0 {
				logf("Apertura " + p.id + ": nessuna finestra nuova, non la conto.")
				// arrivata dopo il tempo massimo o con Fermati: la chiudo lo stesso
				chiudiNuoveOtt(prima, p.exe)
				pausaOtt(ctx, 1500*time.Millisecond)
				break
			}
			if giro == 1 {
				out[p.id] = int(d / time.Millisecond)
				logf(fmt.Sprintf("Apertura %s: %s s", p.id, secondiUnaCifra(d.Seconds())))
			} else {
				logf(fmt.Sprintf("Apertura %s (la prima, non la conto): %s s", p.id, secondiUnaCifra(d.Seconds())))
			}
			pausaOtt(ctx, 1200*time.Millisecond)
			pPostMessage.Call(h, 0x0010, 0, 0) // WM_CLOSE: si chiude solo la finestra aperta da Tasso
			pausaOtt(ctx, 1500*time.Millisecond)
		}
	}
	onProg(1)
	_ = togliFileApp(pagina)
	return out
}

func keysOtt(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

// secondiUnaCifra: "23,4" con la virgola nelle lingue che la usano, "23.4" solo in inglese (registro di Ottimizza tutto).
func secondiUnaCifra(x float64) string {
	t := strconv.FormatFloat(x, 'f', 1, 64)
	if !isEN() {
		t = strings.Replace(t, ".", ",", 1)
	}
	return t
}

// inChiamataOtt: fin331-10, un programma usa il microfono o l'isola vede una riunione (Teams, Zoom…).
func inChiamataOtt() bool { return micInUso() || dockInRiunione() }
