package main

// Numeri dal vivo del PC (processore, memoria, scheda video) per la pagina principale.

import (
	"bufio"
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32        = windows.NewLazySystemDLL("kernel32.dll")
	pGetSystemTimes = kernel32.NewProc("GetSystemTimes")
	pGlobalMem      = kernel32.NewProc("GlobalMemoryStatusEx")
)

type memStatus struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

var (
	liveMu              sync.Mutex
	lastIdle, lastTotal uint64
	cpuPct              float64
	cpuLetto            bool // cpuPct è una misura vera (servono due campioni di GetSystemTimes)
	gpuLive             map[string]interface{}
	gpuAt, gpuTempAt    time.Time // quando l'ho letta: un valore vecchio non lo mostro come attuale
	nvsmi               string
)

// cpuMisurata: false finché il processore non è stato misurato davvero (l'isola mostra "—", non "0%").
func cpuMisurata() bool {
	liveMu.Lock()
	defer liveMu.Unlock()
	return cpuLetto
}

func ft(f windows.Filetime) uint64 { return uint64(f.HighDateTime)<<32 | uint64(f.LowDateTime) }

func sampleCPU() {
	var idle, kern, user windows.Filetime
	r, _, _ := pGetSystemTimes.Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kern)), uintptr(unsafe.Pointer(&user)))
	if r == 0 {
		return
	}
	i, t := ft(idle), ft(kern)+ft(user)
	// Lo stesso numero di Gestione attività ("% Processor Utility", tiene conto del Turbo e del
	// risparmio energetico). Letto fuori dal lucchetto; GetSystemTimes resta come riserva.
	pdhPct, pdhVal := cpuPdhLeggi()
	liveMu.Lock()
	if pdhVal && lastTotal != 0 { // la prima misura resta "—" come prima
		cpuPct, cpuLetto = pdhPct, true
	} else if lastTotal != 0 && t > lastTotal {
		dt := float64(t - lastTotal)
		di := float64(i - lastIdle)
		cpuPct = (1 - di/dt) * 100
		cpuLetto = true
		if cpuPct < 0 {
			cpuPct = 0
		} else if cpuPct > 100 { // arrotondamenti dei contatori: mai più del 100%
			cpuPct = 100
		}
	}
	lastIdle, lastTotal = i, t
	liveMu.Unlock()
}

// ---- Processore come Gestione attività: \Processor Information(_Total)\% Processor Utility ----
// Da Windows 8 Gestione attività usa questo contatore, non "% Processor Time" (GetSystemTimes):
// con il Turbo il numero di GetSystemTimes è più basso, a batteria più alto.

var (
	pPdhGetValue = pdh.NewProc("PdhGetFormattedCounterValue")
	cpuQ, cpuCnt uintptr
	cpuPdhOK     bool
)

type pdhValore struct { // PDH_FMT_COUNTERVALUE
	status uint32
	_      uint32
	value  float64
}

// cpuPdhInit: se il contatore manca (Windows 7, contatori rovinati) resta GetSystemTimes.
func cpuPdhInit() {
	if pPdhOpenQuery.Find() != nil || pPdhAddCounter.Find() != nil || pPdhCollect.Find() != nil || pPdhGetValue.Find() != nil {
		return
	}
	if r, _, _ := pPdhOpenQuery.Call(0, 0, uintptr(unsafe.Pointer(&cpuQ))); r != 0 {
		return
	}
	path, _ := windows.UTF16PtrFromString(`\Processor Information(_Total)\% Processor Utility`)
	if r, _, _ := pPdhAddCounter.Call(cpuQ, uintptr(unsafe.Pointer(path)), 0, uintptr(unsafe.Pointer(&cpuCnt))); r != 0 {
		return
	}
	pPdhCollect.Call(cpuQ) // prima lettura: il valore vero arriva alla seguente
	cpuPdhOK = true
}

// cpuPdhLeggi: il valore di adesso (media dall'ultima lettura, cioè gli ultimi 2 s), limitato a
// 0-100 come Gestione attività. false se il contatore non c'è o la lettura non è valida.
func cpuPdhLeggi() (float64, bool) {
	if !cpuPdhOK {
		return 0, false
	}
	if r, _, _ := pPdhCollect.Call(cpuQ); r != 0 {
		return 0, false
	}
	var v pdhValore
	// 0x200 = PDH_FMT_DOUBLE (senza PDH_FMT_NOCAP100: PDH lo tiene già entro 100)
	if r, _, _ := pPdhGetValue.Call(cpuCnt, 0x200, 0, uintptr(unsafe.Pointer(&v))); r != 0 || v.status > 1 {
		return 0, false
	}
	return math.Max(0, math.Min(100, v.value)), true
}

// findNvidiaSmi: le cartelle vere chieste a Windows, non le variabili d'ambiente
// (Tasso gira da amministratore: un percorso preso dall'ambiente potrebbe puntare altrove).
func findNvidiaSmi() string {
	var cands []string
	if sys, err := windows.GetSystemDirectory(); err == nil && sys != "" {
		cands = append(cands, filepath.Join(sys, "nvidia-smi.exe"))
	}
	if pf, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0); err == nil && pf != "" {
		cands = append(cands, filepath.Join(pf, "NVIDIA Corporation", "NVSMI", "nvidia-smi.exe"))
	}
	for _, c := range cands {
		if fileExists(c) {
			return c
		}
	}
	return ""
}

func sampleGPU() {
	if nvsmi == "" {
		return
	}
	out, err := runHiddenTimeout(3*time.Second, nvsmi, "--query-gpu="+nvCampi, "--format=csv,noheader,nounits")
	if err != nil {
		return
	}
	nvRiga(strings.Split(out, "\n")[0])
}

const nvCampi = "name,temperature.gpu,utilization.gpu,fan.speed,memory.used,memory.total"

// nvRiga: una riga di nvidia-smi (csv) nei numeri della scheda video.
func nvRiga(line string) {
	line = strings.TrimSpace(line)
	parts := strings.Split(line, ",")
	if len(parts) < 6 {
		return
	}
	num := func(s string) interface{} {
		v, e := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if e != nil {
			return nil
		}
		return v
	}
	g := map[string]interface{}{
		"name":    strings.TrimSpace(parts[0]),
		"temp":    num(parts[1]),
		"util":    num(parts[2]),
		"fan":     num(parts[3]),
		"memUsed": num(parts[4]),
		"memTot":  num(parts[5]),
	}
	liveMu.Lock()
	gpuLive, gpuAt, gpuTempAt = g, time.Now(), time.Now()
	liveMu.Unlock()
}

// startLiveMonitor legge processore e scheda video in background, con pochissimo consumo.
func startLiveMonitor() {
	nvsmi = findNvidiaSmi()
	if nvsmi == "" {
		pdhInit()
	}
	cpuPdhInit()
	sampleCPU()
	go func() {
		defer guard("live.go:117")
		n := 0
		for {
			time.Sleep(2 * time.Second)
			sampleCPU()
			// La scheda video la leggo solo se qualcuno la guarda (finestra aperta o pannellino in gioco):
			// sui portatili leggerla sveglia la scheda video e consuma batteria.
			// Se nessuno la guarda (solo l'avviso di caldo e il riepilogo della partita) ogni 12 s invece
			// che ogni 4: meno avvii di nvidia-smi durante il gioco. 12 e non di più: gpuFresh tiene buona
			// una lettura per 15 s, così il caldo e il riepilogo non restano mai senza numeri.
			// NVIDIA: un solo nvidia-smi acceso finché serve, che legge da sé ogni 4 s (-lms), invece
			// di un processo nuovo ogni volta: durante i giochi avviare processi sporca l'1% low
			if nvsmi != "" {
				if gpuWatched() {
					nvAccendi()
				} else {
					nvSpegni()
				}
			} else if gpuWatched() && (n%2 == 0 && gpuVisto() || n%6 == 0) {
				gpuSampleMu.Lock()
				if nvsmi != "" {
					sampleGPU()
				} else {
					sampleAMD()
					sampleGPUPdh()
				}
				gpuSampleMu.Unlock()
			}
			n++
		}
	}()
}

func liveStats() map[string]interface{} {
	m := memStatus{Length: uint32(unsafe.Sizeof(memStatus{}))}
	pGlobalMem.Call(uintptr(unsafe.Pointer(&m)))
	var free, total, totalFree uint64
	root, _ := windows.UTF16PtrFromString(os.Getenv("SystemDrive") + "\\")
	discoOk := windows.GetDiskFreeSpaceEx(root, &free, &total, &totalFree) == nil && total > 0
	liveMu.Lock()
	defer liveMu.Unlock()
	// FPS del gioco aperto (Gaming): li legge lo stesso lettore dell'isola, 0 = nessuna lettura vera.
	fps, gioco := 0.0, ""
	if !officeMode() && gamePid.Load() != 0 {
		// solo lettura: il lettore degli FPS lo avvia chi ne ha bisogno (dockFpsServe)
		fps = dockFpsOra()
		gioco, _ = dkGiocoNome.Load().(string)
	}
	out := map[string]interface{}{
		"fps":       fps,
		"gioco":     gioco,
		"cpu":       cpuPct,
		"ramTotal":  m.TotalPhys,
		"ramUsed":   m.TotalPhys - m.AvailPhys,
		"diskFree":  free,
		"diskTotal": total,
		"gpu":       gpuFresh(),
	}
	if !cpuLetto {
		out["cpu"] = nil // prima misura non ancora pronta: "—", non uno "0%" inventato
	}
	if !discoOk {
		// lettura del disco non riuscita: niente numeri (la pagina scrive "—"), mai "0 KB liberi"
		out["diskFree"], out["diskTotal"] = nil, nil
	}
	return out
}

var gpuSampleMu sync.Mutex

// gpuFresh: i dati della scheda video solo se letti da poco (va chiamata con liveMu preso).
func gpuFresh() map[string]interface{} {
	if time.Since(gpuAt) > 15*time.Second {
		return nil
	}
	return copyMap(gpuLive)
}

// sampleGPUNow legge subito la scheda video (per il report su Discord quando Tasso è a icona).
func sampleGPUNow() {
	liveMu.Lock()
	fresh := time.Since(gpuAt) <= 15*time.Second
	liveMu.Unlock()
	if fresh {
		return
	}
	gpuSampleMu.Lock()
	defer gpuSampleMu.Unlock()
	if nvsmi != "" {
		sampleGPU()
	} else {
		sampleAMD()
		sampleGPUPdh()
	}
}

// gpuTempPerScript: la temperatura della scheda video della pagina Hardware, per gli script
// ("$null" se non c'è una lettura di adesso). Se il valore è vecchio la rilegge subito.
func gpuTempPerScript() string {
	sampleGPUNow()
	liveMu.Lock()
	defer liveMu.Unlock()
	if gpuLive == nil || time.Since(gpuTempAt) > 15*time.Second {
		return "$null"
	}
	t, ok := gpuLive["temp"].(float64)
	if !ok || t < 1 || t > 125 {
		return "$null"
	}
	return strconv.Itoa(int(t + 0.5))
}

// ---- Uso della scheda video per AMD e Intel (contatori di Windows, come Gestione attività) ----

var (
	pdh              = windows.NewLazySystemDLL("pdh.dll")
	pPdhOpenQuery    = pdh.NewProc("PdhOpenQueryW")
	pPdhAddCounter   = pdh.NewProc("PdhAddEnglishCounterW")
	pPdhCollect      = pdh.NewProc("PdhCollectQueryData")
	pPdhGetArray     = pdh.NewProc("PdhGetFormattedCounterArrayW")
	pdhQuery, pdhCnt uintptr
	pdhOK            bool
)

type pdhItem struct {
	name   *uint16
	status uint32
	_      uint32
	value  float64
}

func pdhInit() {
	if pPdhOpenQuery.Find() != nil {
		return
	}
	if r, _, _ := pPdhOpenQuery.Call(0, 0, uintptr(unsafe.Pointer(&pdhQuery))); r != 0 {
		return
	}
	path, _ := windows.UTF16PtrFromString(`\GPU Engine(*engtype_3D)\Utilization Percentage`)
	if r, _, _ := pPdhAddCounter.Call(pdhQuery, uintptr(unsafe.Pointer(path)), 0, uintptr(unsafe.Pointer(&pdhCnt))); r != 0 {
		return
	}
	pPdhCollect.Call(pdhQuery)
	pdhOK = true
}

// pdhAt: l'ultima lettura PDH. Il contatore è una media tra due letture: dopo una pausa lunga
// (Tasso a icona per ore) una lettura sola darebbe la media di tutta la pausa, non l'uso di adesso.
var pdhAt time.Time

func sampleGPUPdh() {
	if !pdhOK {
		return
	}
	if time.Since(pdhAt) > 10*time.Second {
		pPdhCollect.Call(pdhQuery) // prima lettura: fa partire l'intervallo da adesso
		time.Sleep(time.Second)
	}
	pdhAt = time.Now()
	if r, _, _ := pPdhCollect.Call(pdhQuery); r != 0 {
		return
	}
	var size, count uint32
	pPdhGetArray.Call(pdhCnt, 0x200, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), 0)
	if size == 0 || size > 4<<20 {
		return
	}
	buf := make([]byte, size)
	if r, _, _ := pPdhGetArray.Call(pdhCnt, 0x200, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&buf[0]))); r != 0 {
		return
	}
	items := unsafe.Slice((*pdhItem)(unsafe.Pointer(&buf[0])), count)
	// Le istanze si chiamano "pid_123_luid_0x..._0x..._phys_0_eng_0_engtype_3D": sommo per scheda
	// (luid) e tengo la scheda più usata, come Gestione attività per ogni scheda. Sommare tutte le
	// schede insieme (integrata + dedicata) darebbe un numero che non è di nessuna delle due.
	byLuid := map[string]float64{}
	for _, it := range items {
		if it.status == 0 || it.status == 1 { // PDH_CSTATUS_VALID_DATA / NEW_DATA
			byLuid[pdhLuid(windows.UTF16PtrToString(it.name))] += it.value
		}
	}
	if len(byLuid) == 0 {
		return // nessun dato valido: niente "0%" inventato, dopo poco l'isola mostra "—"
	}
	sum := 0.0
	for _, v := range byLuid {
		if v > sum {
			sum = v
		}
	}
	if sum > 100 {
		sum = 100
	}
	liveMu.Lock()
	// La temperatura la tengo solo se l'ho letta adesso: altrimenti sembrerebbe attuale.
	if gpuLive != nil && gpuLive["temp"] != nil && time.Since(gpuTempAt) < 10*time.Second {
		g := copyMap(gpuLive)
		g["util"] = sum // stessa percentuale di Gestione attività
		gpuLive = g
	} else {
		gpuLive = map[string]interface{}{"util": sum}
	}
	gpuAt = time.Now()
	liveMu.Unlock()
}

// pdhLuid: la parte "luid_0x..._0x..." del nome dell'istanza ("" se manca).
func pdhLuid(inst string) string {
	i := strings.Index(inst, "luid_")
	if i < 0 {
		return ""
	}
	rest := inst[i:]
	if j := strings.Index(rest, "_phys"); j > 0 {
		return rest[:j]
	}
	return rest
}

// copyMap: chi legge i sensori riceve una copia, così nessuno legge la mappa mentre viene aggiornata.
func copyMap(m map[string]interface{}) map[string]interface{} {
	if m == nil {
		return nil
	}
	c := make(map[string]interface{}, len(m))
	for k, v := range m {
		c[k] = v
	}
	return c
}

// gpuWatched: la finestra di Tasso è aperta (non a icona) oppure il pannellino è visibile.
// tassoVisibile: la finestra di Tasso è sullo schermo (non a icona, non nascosta vicino all'orologio).
func tassoVisibile() bool {
	if wv == nil {
		return false
	}
	r, _, _ := pIsIconic.Call(uintptr(wv.Window()))
	v, _, _ := pIsWindowVisible.Call(uintptr(wv.Window()))
	return r == 0 && v != 0
}

// tassoDavanti (3.3.1, fin331-07 B1): la finestra di Tasso è sullo schermo ED è (o è stata negli
// ultimi 15 secondi) la finestra in primo piano. Tasso aperto ma coperto dal gioco non conta: prima
// teneva acceso PresentMon, nvidia-smi e l'analisi per tutta la partita.
func tassoDavanti() bool {
	if !tassoVisibile() {
		return false
	}
	if fg, _, _ := pForegroundWin.Call(); fg != 0 && fg == uintptr(wv.Window()) {
		tassoDavantiAt.Store(time.Now().UnixNano())
		return true
	}
	return time.Since(time.Unix(0, tassoDavantiAt.Load())) < 15*time.Second
}

var tassoDavantiAt atomic.Int64

// gpuVisto: qualcuno guarda adesso i numeri della scheda video (pannellino, isola sullo schermo,
// finestra di Tasso). Se no basta leggerla più di rado (vedi startLiveMonitor).
func gpuVisto() bool {
	ovMu.Lock()
	ov := ovShown
	ovMu.Unlock()
	return ov || dockGuarda() || !dockNascostaOra() || tassoVisibile()
}

func gpuWatched() bool {
	ovMu.Lock()
	ov := ovShown
	ovMu.Unlock()
	if ov || dockGuarda() {
		return true
	}
	// in partita l'isola piccola mostra °GPU, e l'avviso di caldo e il riepilogo ne hanno bisogno
	if !officeMode() && gamePid.Load() != 0 {
		if im := dockImp(); !dockNascostaOra() || im.Fa("caldo") || im.Fa("riepilogo") {
			return true
		}
	}
	if gamePid.Load() != 0 {
		return tassoDavanti() // 3.3.1 (fin331-07 B1): in partita Tasso conta solo se è davanti
	}
	return tassoVisibile() // non a icona e non nascosta nell'icona vicino all'orologio (tray.go)
}

// il lettore NVIDIA che resta acceso (vedi startLiveMonitor)
var nvLett struct {
	mu     sync.Mutex
	stop   context.CancelFunc
	ultimo time.Time // ultimo avvio: se muore subito non lo rifaccio di continuo
	gen    uint64
}

func nvAccendi() {
	nvLett.mu.Lock()
	defer nvLett.mu.Unlock()
	if nvLett.stop != nil || time.Since(nvLett.ultimo) < 30*time.Second {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	nvLett.stop, nvLett.ultimo = cancel, time.Now()
	nvLett.gen++
	gen := nvLett.gen
	go func() {
		defer guard("nvidia-smi")
		nvLeggi(ctx)
		cancel()
		nvLett.mu.Lock()
		if nvLett.gen == gen { // solo se nel frattempo non ne è partito un altro
			nvLett.stop = nil
		}
		nvLett.mu.Unlock()
	}()
}

func nvSpegni() {
	nvLett.mu.Lock()
	if nvLett.stop != nil {
		nvLett.stop()
		nvLett.stop = nil
		nvLett.ultimo = time.Time{} // spento da me, non è morto: può ripartire subito
	}
	nvLett.mu.Unlock()
}

func nvLeggi(ctx context.Context) {
	cmd := exec.CommandContext(ctx, nvsmi, "--query-gpu="+nvCampi, "--format=csv,noheader,nounits", "-i", "0", "-lms", "4000") // -i 0: la prima scheda, come sampleGPU
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return
	}
	if cmd.Start() != nil {
		return
	}
	job := jobCheMuore(cmd.Process.Pid) // se Tasso si chiude (anche male) nvidia-smi si chiude con lui
	defer job.close()
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		gpuSampleMu.Lock()
		nvRiga(sc.Text())
		gpuSampleMu.Unlock()
	}
	_ = cmd.Wait()
}
