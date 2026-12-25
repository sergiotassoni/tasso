package main

// Voto al PC (benchmark semplice). Due voti separati, per essere onesti:
//   - Velocità dei componenti: processore (1 e tutti i core), memoria e disco. Dipende dall'hardware:
//     una pulizia la cambia poco (di solito solo il disco, se era quasi pieno).
//   - Leggerezza di Windows (0-100): memoria occupata, processi in background, programmi all'avvio,
//     spazio libero e file inutili. È quella che migliora davvero dopo una pulizia.
// 1000 punti = un PC da gioco di fascia media di oggi (processore a 6 core, RAM DDR4, SSD NVMe).
//
// Tasso 3.2 (formula 2, conti in votopc/): voto per parametro (Processore, Scheda video, Memoria
// RAM, Disco, Leggerezza di Windows) e voto totale uguale su tutti i PC, Gaming o Ufficio, così si
// può confrontare. Raffreddamento solo se la temperatura si legge, e fuori dal totale.

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"tasso/votopc"
)

type benchResult struct {
	When    string  `json:"when"`
	Label   string  `json:"label"` // "", "prima", "dopo"
	Score   int     `json:"score"` // velocità dei componenti
	CPU1    int     `json:"cpu1"`
	CPUN    int     `json:"cpuN"`
	RAM     int     `json:"ram"`
	Disk    int     `json:"disk"`
	Light   int     `json:"light"` // leggerezza 0-100; -1 = non misurata (analisi non riuscita)
	RAMPct  int     `json:"ramPct"`
	Procs   int     `json:"procs"`
	Startup int     `json:"startup"`
	FreePct int     `json:"freePct"`
	JunkGB  float64 `json:"junkGB"`
	// JunkBytes: i byte veri dei file inutili (sotto i 50 MB "0 GB" non era vero); -1 = non letti.
	JunkBytes int64 `json:"junkBytes"`
	Cores     int   `json:"cores"`
	DiskSkip  bool  `json:"diskSkip,omitempty"`

	// Tasso 3.2 (formula 2). Le misure vecchie non li hanno: la finestra usa la formula 1.
	Formula   int               `json:"formula,omitempty"`
	Total     int               `json:"total,omitempty"`
	Params    *votopc.Parametri `json:"params,omitempty"`
	GPUName   string            `json:"gpuName,omitempty"`
	GPUVRAMMB uint64            `json:"gpuVramMB,omitempty"`
	GPUKnown  bool              `json:"gpuKnown,omitempty"`
	Report    *votopc.Risultato `json:"report,omitempty"`
	// WinNome: "Windows 10" o "Windows 11", scritto in piccolo accanto alla Leggerezza nel biglietto.
	WinNome string `json:"winNome,omitempty"`
	// C1B-6 (3.3.3): misura fatta a batteria o in modalità Silenziosa (il voto esce più basso) e la
	// modalità di Tasso in quel momento: la pagina lo può segnare, il confronto prima/dopo lo può evitare.
	Batteria bool   `json:"batteria,omitempty"`
	Modo     string `json:"modo,omitempty"`
}

// Valori di riferimento (= 1000 punti).
const (
	refCPU1  = 180e6  // giri al secondo su un core
	refCPUN  = 1300e6 // giri al secondo su tutti i core
	refRAM   = 12e9   // byte copiati al secondo
	refDiskW = 1500e6 // scrittura sequenziale, byte/s
	refDiskR = 2500e6 // lettura sequenziale, byte/s
	refRand  = 45e6   // lettura casuale 4K, byte/s
)

var benchSink atomic.Uint64

// cpuWork: calcoli misti (interi, salti, memoria piccola) uguali per tutti i processori.
func cpuWork(stop *atomic.Bool) uint64 {
	var tbl [1024]uint64
	x := uint64(88172645463325252)
	var n uint64
	for !stop.Load() {
		for i := 0; i < 4096; i++ {
			x ^= x << 13
			x ^= x >> 7
			x ^= x << 17
			j := x & 1023
			tbl[j] += x
			if tbl[j]&1 == 0 {
				x += tbl[(j+7)&1023]
			}
		}
		n += 4096
	}
	benchSink.Add(x + tbl[0])
	return n
}

func cpuScore(threads int, d time.Duration) float64 {
	var stop atomic.Bool
	var total atomic.Uint64
	var wg sync.WaitGroup
	for i := 0; i < threads; i++ {
		wg.Add(1)
		go func() {
			defer guard("bench.go:82")
			defer wg.Done()
			runtime.LockOSThread()
			total.Add(cpuWork(&stop))
		}()
	}
	start := time.Now()
	time.Sleep(d)
	stop.Store(true)
	wg.Wait()
	return float64(total.Load()) / time.Since(start).Seconds()
}

func ramScore() float64 {
	const size = 128 << 20
	src := make([]byte, size)
	dst := make([]byte, size)
	for i := range src {
		src[i] = byte(i)
	}
	copy(dst, src) // riscaldamento
	start := time.Now()
	var bytes float64
	for time.Since(start) < 1500*time.Millisecond {
		copy(dst, src)
		bytes += size
	}
	benchSink.Add(uint64(dst[size-1]))
	return bytes / time.Since(start).Seconds()
}

// alignedBuf: il disco senza cache di Windows vuole memoria allineata a 4096 byte.
func alignedBuf(n int) ([]byte, func()) {
	p, err := windows.VirtualAlloc(0, uintptr(n), windows.MEM_COMMIT|windows.MEM_RESERVE, windows.PAGE_READWRITE)
	if err != nil {
		return nil, func() {}
	}
	return unsafe.Slice((*byte)(puntatore(p)), n), func() { _ = windows.VirtualFree(p, 0, windows.MEM_RELEASE) }
}

// diskScoreMB: scrittura e lettura vere sul disco di Windows (senza la cache), poi lettura casuale
// 4K, più la lettura sequenziale in MB/s (da mostrare). Usa un file temporaneo di 256 MB che Windows cancella alla chiusura.
// velocitaLetta: byte al secondo della lettura di prova, contando solo i byte letti davvero.
func velocitaLetta(letti int, secondi float64) (float64, bool) {
	if letti <= 0 || secondi <= 0 {
		return 0, false
	}
	return float64(letti) / secondi, true
}

func diskScoreMB() (float64, int, bool) {
	var free, total, tf uint64
	root, _ := windows.UTF16PtrFromString(os.Getenv("SystemDrive") + "\\")
	if windows.GetDiskFreeSpaceEx(root, &free, &total, &tf) != nil || free < 2<<30 {
		return 0, 0, false // meno di 2 GB liberi: non scrivo niente
	}
	const size = 256 << 20
	const chunk = 4 << 20
	// 3.3.3: il file di prova sta nella cartella dati dell'utente e Tasso gira come amministratore:
	// un programma qualsiasi poteva metterci al suo posto un collegamento (o una giunzione al posto di
	// una cartella) e far scrivere 256 MB sopra un file di Windows (CREATE_ALWAYS lo seguiva), e poi
	// os.Remove lo cancellava. Ora: percorso controllato, vecchio file tolto senza seguire collegamenti,
	// file creato NUOVO (CREATE_NEW, collegamento non seguito), controllo dove sta davvero, scrittura e
	// lettura con la stessa maniglia, e Windows lo cancella da solo alla chiusura (niente os.Remove).
	if appDir == "" {
		return 0, 0, false
	}
	path := filepath.Join(appDir, "voto-disco.tmp")
	if controllaPercorsoApp(path) != nil {
		return 0, 0, false
	}
	radice, err := radiceVeraApp(appDir)
	if err != nil {
		return 0, 0, false
	}
	if err := togliFileApp(path); err != nil && !os.IsNotExist(err) {
		return 0, 0, false // un avanzo che non si toglie: niente prova (CREATE_NEW fallirebbe comunque)
	}
	buf, release := alignedBuf(chunk)
	if buf == nil {
		return 0, 0, false
	}
	defer release()
	for i := range buf {
		buf[i] = byte(i * 31)
	}
	p16, _ := windows.UTF16PtrFromString(path)
	const noBuf, writeThrough = 0x20000000, 0x80000000
	h, err := windows.CreateFile(p16, windows.GENERIC_READ|windows.GENERIC_WRITE|windows.DELETE, 0, nil, windows.CREATE_NEW,
		windows.FILE_ATTRIBUTE_TEMPORARY|noBuf|writeThrough|windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_DELETE_ON_CLOSE, 0)
	if err != nil {
		return 0, 0, false
	}
	defer windows.CloseHandle(h) // 3.3.3: alla chiusura Windows cancella il file (DELETE_ON_CLOSE)
	// 3.3.3: il file appena creato deve stare davvero dentro la cartella dati (una cartella scambiata
	// con una giunzione tra il controllo e la creazione lo porterebbe altrove: allora non scrivo niente,
	// e il file vuoto appena creato sparisce alla chiusura).
	if vero := percorsoFinale(h); vero == "" || !dentroDi(vero, radice) {
		return 0, 0, false
	}
	start := time.Now()
	var n uint32
	for done := 0; done < size; done += chunk {
		if windows.WriteFile(h, buf, &n, nil) != nil {
			return 0, 0, false
		}
	}
	_ = windows.FlushFileBuffers(h)
	w := float64(size) / time.Since(start).Seconds()

	// 3.3.3: lettura con la stessa maniglia (riaprire per nome rifarebbe il giro dei collegamenti).
	if _, err := windows.Seek(h, 0, 0); err != nil {
		return 0, 0, false
	}
	start = time.Now()
	letti := 0
	for letti < size {
		if windows.ReadFile(h, buf, &n, nil) != nil || n == 0 {
			break
		}
		letti += int(n)
	}
	// 3.3.4: la velocità si calcola su quello che ho letto davvero. Prima, con la lettura fermata a
	// metà (errore del disco), divideva comunque tutti i 256 MB per il tempo: numero troppo alto.
	r, ok := velocitaLetta(letti, time.Since(start).Seconds())
	if !ok {
		return 0, 0, false // non ho letto niente: nessun voto inventato
	}

	small := buf[:4096]
	x := uint64(time.Now().UnixNano()) | 1
	var reads float64
	start = time.Now()
	for time.Since(start) < 1500*time.Millisecond {
		x ^= x << 13
		x ^= x >> 7
		x ^= x << 17
		off := int64(x%uint64(size/4096)) * 4096
		if _, err := windows.Seek(h, off, 0); err != nil {
			break
		}
		if windows.ReadFile(h, small, &n, nil) != nil {
			break
		}
		reads++
	}
	rnd := reads * 4096 / time.Since(start).Seconds()
	// Media geometrica dei tre, pesata come li senti tu: aprire programmi = letture casuali.
	return math.Pow(w/refDiskW, 0.25) * math.Pow(r/refDiskR, 0.25) * math.Pow(rnd/refRand, 0.5), int(math.Round(r / 1e6)), true
}

func procCount() int {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	n := 0
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		n++
	}
	return n
}

func clampPts(v float64) int { return int(math.Round(math.Max(1, math.Min(v*1000, 9999)))) }

// benchMu: due misure insieme si disturberebbero (e il disco darebbe 0).
var benchMu sync.Mutex

func runBench(label string) benchResult { return runBenchPassi(label, nil) }

// runBenchPassi: come runBench, e dice a passo quando comincia ognuna delle 6 prove (0-5) e quando
// ha finito (6). Serve a Ottimizza tutto per un avanzamento che segue il lavoro vero.
func runBenchPassi(label string, passo func(int)) benchResult {
	if passo == nil {
		passo = func(int) {}
	}
	benchMu.Lock()
	defer benchMu.Unlock()
	defer passo(6)
	res := benchResult{When: time.Now().Format("2006-01-02 15:04"), Label: label, Cores: runtime.NumCPU()}
	setMu.Lock()
	res.Modo = settings.Mode
	setMu.Unlock()
	res.Batteria = onBattery()
	// 3.3.3: le righe "Misuro…" sono della schermata del Voto al PC; la misura prima/dopo della
	// pulizia (label non vuota) ha il suo avanzamento (passo) e non deve scrivere in quella schermata.
	progresso := func(msg string) {
		if label == "" {
			emit("onBenchProgress", msg)
		}
	}
	passo(0)
	progresso("Misuro il processore su un core…")
	c1 := cpuScore(1, 2*time.Second)
	passo(1)
	progresso("Misuro il processore su tutti i core…")
	cn := cpuScore(runtime.NumCPU(), 2*time.Second)
	passo(2)
	progresso("Misuro la memoria…")
	ram := ramScore()
	passo(3)
	progresso("Misuro il disco (256 MB di prova, poi li cancello)…")
	dk, diskMB, ok := diskScoreMB()
	passo(4)
	progresso("Guardo la scheda video…")
	schede := schedeVideo()
	tempMax := 0.0
	if label == "" { // prima e dopo la pulizia niente prova di temperatura: lì il biglietto non serve
		tempMax = tempSottoCarico() // 0 se la temperatura non si legge (e allora niente attesa)
	}
	res.CPU1, res.CPUN, res.RAM = clampPts(c1/refCPU1), clampPts(cn/refCPUN), clampPts(ram/refRAM)
	parts := []float64{float64(res.CPU1), float64(res.CPUN), float64(res.RAM)}
	weights := []float64{0.3, 0.25, 0.15}
	if ok {
		res.Disk = clampPts(dk)
		parts, weights = append(parts, float64(res.Disk)), append(weights, 0.3)
	} else {
		res.DiskSkip = true
	}
	lg, wsum := 0.0, 0.0
	for i := range parts {
		lg += weights[i] * math.Log(parts[i])
		wsum += weights[i]
	}
	res.Score = int(math.Round(math.Exp(lg / wsum)))

	passo(5)
	progresso("Guardo quanto è leggero Windows…")
	ls := liveStats()
	rt, _ := ls["ramTotal"].(uint64)
	ru, _ := ls["ramUsed"].(uint64)
	df, _ := ls["diskFree"].(uint64)
	dt, _ := ls["diskTotal"].(uint64)
	// arrotondati come nel resto di Tasso (prima troncati: 79,7% diventava "79%" e l'isola diceva 80%)
	if rt > 0 {
		res.RAMPct = int(math.Round(float64(ru) * 100 / float64(rt)))
	}
	if dt > 0 {
		res.FreePct = int(math.Round(float64(df) * 100 / float64(dt)))
	}
	res.Procs = procCount()
	var an map[string]interface{}
	if r := runPS(analyzeScript, 3*time.Minute, nil); r.JSON != "" {
		_ = json.Unmarshal([]byte(r.JSON), &an)
	}
	vS, okS := an["startup"].(float64)
	vJ, okJ := an["junk"].(float64)
	if okS {
		res.Startup = int(vS)
	}
	res.JunkBytes = -1
	if okJ {
		res.JunkGB = math.Round(vJ/(1<<30)*10) / 10
		res.JunkBytes = int64(vJ)
	}
	light := 100.0
	light -= math.Max(0, math.Min(25, float64(res.RAMPct-40)*0.6)) // memoria occupata da ferma
	// C2A-2: un Windows 11 normale ha 200-300 processi: prima da 130 a 230 quasi tutti perdevano già
	// tutti i 15 punti e la pulizia non poteva cambiare il voto. Ora da 220 (massimo -15 a 370).
	light -= math.Max(0, math.Min(15, float64(res.Procs-220)*0.1)) // processi in background
	light -= math.Max(0, math.Min(20, float64(res.Startup-4)*2.5)) // programmi all'avvio
	// spazio libero sotto il 20% (disco non letto: nessun voto inventato, prima valeva come "0% libero")
	if dt > 0 {
		light -= math.Max(0, math.Min(20, float64(20-res.FreePct)*1.25))
	}
	light -= math.Max(0, math.Min(20, (res.JunkGB-0.5)*4)) // file inutili
	res.Light = int(math.Round(math.Max(0, light)))
	// Analisi non riuscita (PowerShell bloccato o tempo scaduto), RAM o processi non letti: niente
	// voto inventato. Prima i punti tolti per avvio e file inutili restavano a 0 e la Leggerezza
	// "saliva" (60 -> 100). La pagina scrive "—".
	if !okS || !okJ || rt == 0 || res.Procs == 0 {
		res.Light = -1
	}

	// Formula 2: voti per parametro e totale (uguali per tutti i PC).
	info := leggiInfoPC() // PowerShell solo alla prima misura, poi dalla memoria
	best, gpuV, gpuNoto, gpuOk := votopc.SceltaGPU(schede, info.Portatile)
	ramTipo, ramSaldata := votopc.TipoRAMCPU(info.RAMSMBIOS, info.RAMMTs, info.CPU)
	if info.RAMGB <= 0 && rt > 0 {
		info.RAMGB = math.Round(float64(rt) / (1 << 30))
	}
	canali := votopc.Canali(info.Banchi)
	if ramSaldata {
		canali = 2 // LPDDR saldata: Windows elenca 4-8 "banchi" finti; di solito lavora come un doppio canale
	}
	pr := votopc.Parametri{
		Processore:     votopc.Punti100(votopc.PuntiProcessore(res.CPU1, res.CPUN)),
		RAM:            votopc.VotoRAM(votopc.Punti100(res.RAM), votopc.VotoCapacita(info.RAMGB), votopc.VotoConfigurazione(info.RAMMTs, canali)),
		Leggerezza:     leggerezzaVoto(res.Light),
		Raffreddamento: votopc.VotoRaffreddamento(tempMax),
	}
	if ok {
		pr.Disco = votopc.Punti100(res.Disk)
	}
	if gpuOk {
		pr.SchedaVideo = gpuV
		res.GPUName, res.GPUVRAMMB, res.GPUKnown = best.Nome, best.VRAMMB, gpuNoto
	}
	res.Formula, res.Params, res.Total = votopc.Formula, &pr, votopc.Totale(pr)
	rep := risultatoVoto(res, info, ramTipo, ramSaldata, canali, diskMB, tempMax)
	res.Report = &rep
	res.WinNome = nomeWindowsOtt()

	updateSettings(func(s *Settings) {
		s.Bench = append(s.Bench, res)
		if len(s.Bench) > 12 {
			s.Bench = s.Bench[len(s.Bench)-12:]
		}
	})
	return res
}

// leggerezzaVoto: la Leggerezza per il totale; 0 = non misurata (votopc.Totale allora usa solo la potenza).
func leggerezzaVoto(light int) int {
	if light < 0 {
		return 0
	}
	return int(math.Max(1, float64(light)))
}

// benchNow: il pulsante "Misura il voto".
func benchNow() {
	// C1B-6: detto prima, non dopo: a batteria o in Silenziosa processore e scheda video vanno più piano.
	setMu.Lock()
	silenziosa := settings.Mode == "silenzioso"
	setMu.Unlock()
	if onBattery() {
		emit("onBenchProgress", "Sei a batteria: il voto esce più basso. Collega il caricatore per una misura giusta.")
	} else if silenziosa {
		emit("onBenchProgress", "Sei in modalità Silenziosa: il voto esce più basso. Per una misura giusta usa la modalità Normale.")
	}
	r := runBench("")
	emit("onBench", map[string]interface{}{"result": r, "history": benchHistory()})
}

func benchHistory() []benchResult {
	setMu.Lock()
	defer setMu.Unlock()
	return append([]benchResult(nil), settings.Bench...)
}

func setBenchAround(on bool) string {
	var prima bool
	if !updateSettings(func(s *Settings) { prima, s.BenchAround = s.BenchAround, on }) {
		rimettiInMemoria(func(s *Settings) { s.BenchAround = prima })
		return trGo(msgSalvaImpossibile)
	}
	return "ok"
}

// score100 porta i punti dei pezzi (1000 = PC medio) a un voto da 1 a 100, come nella schermata.
func score100(v int) int {
	x := math.Round(70 + 25*math.Log2(math.Max(1, float64(v))/1000))
	return int(math.Max(1, math.Min(100, x)))
}

// risultatoVoto: il voto in forma stabile (votopc.Risultato), pronto da salvare o, un domani, da
// mandare a una classifica. Niente nome utente, nome del PC o numeri di serie.
func risultatoVoto(r benchResult, in infoPC, ramTipo string, ramSaldata bool, canali, diskMB int, tempMax float64) votopc.Risultato {
	banchi := in.Banchi
	if ramSaldata {
		banchi = 0
	}
	out := votopc.Risultato{
		Formula: votopc.Formula, Data: time.Now().Format(time.RFC3339), Totale: r.Total, Classifica: votopc.Classifica(r.Total),
		Processore: in.CPU, Core: r.Cores, SchedaVideo: r.GPUName, VRAMGB: math.Round(float64(r.GPUVRAMMB)/1024*10) / 10, SchedaNota: r.GPUKnown,
		RAMGB: in.RAMGB, RAMTipo: ramTipo, RAMMTs: in.RAMMTs, RAMBanchi: banchi, RAMSaldata: ramSaldata, RAMCanali: canali,
		SchedaMadre: in.Board, BIOS: in.BIOS, TempMax: tempMax, Portatile: in.Portatile,
	}
	if r.Params != nil {
		out.Parametri = *r.Params
		out.Potenza = votopc.Potenza(*r.Params)
	}
	if !r.DiskSkip {
		out.Disco, out.DiscoStimato = votopc.DiscoFinale(in.Disco, r.Disk) // stima se Windows non è sicuro
		out.DiscoMBs = diskMB
	}
	return out
}
