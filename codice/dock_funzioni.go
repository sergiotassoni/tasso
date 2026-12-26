package main

// Tasso Dock: le funzioni in più dell'isola (Gaming e Ufficio).
//
// Regola: l'isola dice solo cose vere. Ogni numero viene da una lettura di adesso (sensori,
// registro di Windows, appunti, file di Steam); se una lettura manca, quel pezzo non si vede.
// Niente è inventato. Cosa esce dal PC (G2-N10, come la pagina Privacy): il ping a 1.1.1.1 solo
// quando l'isola lo mostra; il meteo (Open-Meteo, con la città scelta); le icone dei siti aggiunti;
// le richieste ai negozi (giochi gratis di Epic, Steam e GOG, prezzi della lista desideri di Steam)
// con le loro copertine. Meteo, negozi e sconti si possono spegnere.
//
// Un solo filo controlla tutto una volta al secondo (costa pochissimo); le letture più pesanti
// (batteria delle cuffie, negozi, Outlook) hanno i loro tempi, molto più lunghi.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"tasso/dock"
	"tasso/traduce"
)

// soglie del caldo (gradi): sopra per 10 secondi di fila l'isola si colora d'arancione
const (
	fzCaldoGPU   = 85.0 // le stesse soglie in ui/dock.html (CALDO_GPU, CALDO_CPU)
	fzCaldoCPU   = 90.0
	fzPausaDopo  = 2 * time.Hour
	fzMinPartita = 2 * time.Minute // partite più corte non hanno riepilogo
)

type fzPartita struct {
	Nome    string  `json:"nome"`
	Inizio  int64   `json:"inizio"`
	Fine    int64   `json:"fine,omitempty"`
	FpsMed  float64 `json:"fpsMed,omitempty"`
	FpsMin  float64 `json:"fpsMin,omitempty"`
	GpuMax  float64 `json:"gpuMax,omitempty"`
	CpuMax  float64 `json:"cpuMax,omitempty"`
	fpsSum  float64
	fpsN    int
	pausaAt time.Time
	salvato int64     // fin qui le ore sono già nel file
	ultimo  time.Time // l'ultimo giro: un buco lungo vuol dire PC in sospensione
}

type fzPomodoro struct {
	Fase   string `json:"fase"` // "lavoro", "pausa" ("" = spento)
	Fine   int64  `json:"fine"` // unix
	Durata int64  `json:"durata"`
	Giri   int    `json:"giri"`
}

type fzAudioUso struct {
	Mic   bool   `json:"mic"`
	Cam   bool   `json:"cam"`
	MicDa string `json:"micDa,omitempty"` // il programma che usa il microfono
	CamDa string `json:"camDa,omitempty"`
}

type fzRiunione struct {
	App string `json:"app"`
	Da  int64  `json:"da"`
}

type fzStato struct {
	mu         sync.Mutex
	partita    *fzPartita
	ultima     *fzPartita // l'ultima partita finita (riepilogo)
	caldo      string     // "" o "gpu"/"cpu"
	caldoGradi float64
	caldoDa    time.Time
	caldoLett0 time.Time // la lettura lenta della CPU con cui è cominciato il caldo
	caldoVisto time.Time
	pomodoro   fzPomodoro
	uso        fzAudioUso
	riunione   *fzRiunione
	// riunioneMuta: c'è una chiamata di lavoro anche se la riga "Riunione" non si mostra (funzioni
	// micCam e riunione spente): i messaggi non allargano l'isola sullo schermo condiviso
	riunioneMuta bool
	appunti      []string
	appSeq       uint32
	appDa        bool // appunti accesi: il testo che c'era già negli appunti non si prende (solo le copie dopo)
	batteria     map[string]interface{}
	coloreGioco  string
}

var fz = &fzStato{}

// dockFunzioniLoop: parte con il Dock e gira finché Tasso è acceso.
func dockFunzioniLoop() {
	defer guard("dock:funzioni")
	go dockNegoziLoop()
	go dockAgendaLoop()
	go dockCuffieLoop()
	var giro int
	for !dockChiusura.Load() {
		time.Sleep(time.Second)
		giro++
		im := dockImp()
		dockFzPartita(im)
		dockFzPomodoro()
		dockFzPromemoria(im)
		// microfono e webcam: ogni 2 s; col gioco davanti ogni 6 s (3.3.1, fin331-07 C2: in partita
		// meno letture del registro)
		if giro%2 == 0 && (giro%6 == 0 || !gameInFront()) {
			dockFzUso(im)
		}
		dockFzAppunti(im)
		if giro%30 == 1 {
			dockFzBatteria()
		}
		if giro%15 == 0 && (giro%60 == 0 || !gameInFront()) {
			micRidai() // 3.3.5: una cuffia muta da Tasso e ricollegata torna accesa (dock_audio.go)
		}
		if giro%10 == 0 {
			dockFzDownload(im)
		}
	}
}

// ------------------------------------------------------------------ partita

func dockFzPartita(im dock.Impostazioni) {
	gioco, _ := dkGiocoNome.Load().(string)
	ora := time.Now()
	// oreMu prima di fz.mu (sempre in quest'ordine): chi legge le ore (oreRiepilogo) vede il pezzo
	// della partita o in fz.partita o già in oreDati, mai in nessuno dei due
	oreMu.Lock()
	fz.mu.Lock()
	p := fz.partita
	// PC in sospensione (o orologio di Windows spostato): il tempo dormito non è tempo di gioco.
	// Conta anche l'ora del PC (wall): salvataggi e riepilogo usano quella.
	var bucoNome string
	var bucoDa, bucoA int64
	if p != nil && !p.ultimo.IsZero() {
		gap := ora.Sub(p.ultimo)
		wall := ora.Unix() - p.ultimo.Unix()
		if gap > 30*time.Second || gap < 0 || wall > 30 || wall < 0 {
			if p.ultimo.Unix() > p.salvato {
				bucoNome, bucoDa, bucoA = p.Nome, p.salvato, p.ultimo.Unix()
			}
			p.Inizio += wall
			p.pausaAt = p.pausaAt.Add(gap)
			p.salvato = ora.Unix()
		}
	}
	if p != nil {
		p.ultimo = ora
	}
	cambiato := (p == nil && gioco != "") || (p != nil && !strings.EqualFold(p.Nome, gioco))
	var finita *fzPartita
	if cambiato {
		if p != nil {
			p.Fine = ora.Unix()
			if p.fpsN > 0 {
				p.FpsMed = p.fpsSum / float64(p.fpsN)
			}
			finita = p
			fz.ultima = p
		}
		fz.partita = nil
		if gioco != "" {
			fz.partita = &fzPartita{Nome: gioco, Inizio: ora.Unix(), pausaAt: ora, salvato: ora.Unix(), ultimo: ora}
		}
		fz.caldo, fz.caldoDa = "", time.Time{}
	}
	p = fz.partita
	fz.mu.Unlock()
	if bucoNome != "" {
		oreAggiungiSenzaLucchetto(bucoNome, time.Unix(bucoDa, 0), time.Unix(bucoA, 0))
	}
	if finita != nil {
		oreAggiungiSenzaLucchetto(finita.Nome, time.Unix(finita.salvato, 0), time.Unix(finita.Fine, 0))
	}
	oreMu.Unlock()
	if cambiato {
		dockFzColoreGioco(im)
		if finita != nil {
			durata := time.Duration(finita.Fine-finita.Inizio) * time.Second
			if im.Fa("riepilogo") && !officeMode() && durata >= fzMinPartita {
				dockEvento("riepilogo", finita, 6*time.Second, false)
			}
		}
	}
	// PresentMon gira solo con un gioco vivo e se l'isola si vede o se la finestra di Tasso è
	// aperta; se no si spegne (anche senza partita e con Tasso ridotto a icona)
	dockFpsGiro()
	if p == nil {
		dockFzCaldo(im, false)
		return
	}
	// i numeri della partita: FPS (se PresentMon li legge) e temperature massime
	f := dockFpsOra()
	ls := liveStats()
	gt := 0.0
	if g, ok := ls["gpu"].(map[string]interface{}); ok && g != nil {
		gt, _ = g["temp"].(float64)
	}
	ct, _ := dockTempCPU()
	davanti := gameInFront() // gli FPS col gioco dietro (Alt+Tab) non contano nella media
	fz.mu.Lock()
	if f > 0 && davanti {
		p.fpsSum += f
		p.fpsN++
		if p.FpsMin == 0 || f < p.FpsMin {
			p.FpsMin = f
		}
	}
	if gt > p.GpuMax {
		p.GpuMax = gt
	}
	if ct > p.CpuMax {
		p.CpuMax = ct
	}
	pausa := !officeMode() && im.Fa("pausa") && ora.Sub(p.pausaAt) >= fzPausaDopo
	if pausa {
		p.pausaAt = ora.Add(time.Minute - fzPausaDopo) // se l'isola non lo mostra, si riprova tra un minuto
	}
	da := p.Inizio
	nome := p.Nome
	fz.mu.Unlock()
	if pausa {
		go func() {
			defer guard("dock:pausa")
			// mai sopra la partita (copre radar e punteggio): si mostra quando il gioco va dietro;
			// se non si vede, si riprova tra un minuto
			if dockEventoMostra("pausa", map[string]interface{}{"nome": nome, "da": da}, 6*time.Second, true) {
				fz.mu.Lock()
				if fz.partita == p {
					p.pausaAt = time.Now() // visto: il prossimo tra altre 2 ore
				}
				fz.mu.Unlock()
			}
		}()
	}
	// ore di gioco: salvo ogni 5 minuti anche durante la partita (se Tasso si chiudesse male)
	oreMu.Lock()
	fz.mu.Lock()
	var daSalvare int64
	if fz.partita != nil && ora.Unix()-fz.partita.salvato >= 300 {
		daSalvare = fz.partita.salvato
		fz.partita.salvato = ora.Unix()
	}
	fz.mu.Unlock()
	if daSalvare > 0 {
		oreAggiungiSenzaLucchetto(nome, time.Unix(daSalvare, 0), ora)
	}
	oreMu.Unlock()
	dockFzCaldoLettura(im, gt, ct)
}

func dockFzCaldoLettura(im dock.Impostazioni, gt, ct float64) {
	cosa, gradi := "", 0.0
	// sul numero arrotondato, come lo scrivono la tessera e lo stato dell'isola (90,4 °C = "90°")
	gr, cr := math.Round(gt), math.Round(ct)
	switch {
	case gr >= fzCaldoGPU:
		cosa, gradi = "gpu", gr
	case cr > fzCaldoCPU:
		cosa, gradi = "cpu", cr
	}
	fz.mu.Lock()
	if cosa == "" {
		fz.caldoDa = time.Time{}
		fz.mu.Unlock()
		dockFzCaldo(im, false)
		return
	}
	lenta := dockTempCPUDa() // zero = HWiNFO
	if fz.caldoDa.IsZero() {
		fz.caldoDa, fz.caldoLett0 = time.Now(), lenta
	}
	lungo := time.Since(fz.caldoDa) >= 10*time.Second
	if cosa == "cpu" && !lenta.IsZero() && !lenta.After(fz.caldoLett0) {
		// senza HWiNFO la temperatura si legge una volta al minuto: un picco solo non è "da più di
		// 10 secondi". Serve una seconda lettura, anche lei sopra la soglia.
		lungo = false
	}
	fz.caldoGradi = gradi
	if lungo {
		fz.caldo = cosa
	}
	avvisa := lungo && im.Fa("caldo") && time.Since(fz.caldoVisto) > 15*time.Minute
	if avvisa {
		fz.caldoVisto = time.Now()
	}
	fz.mu.Unlock()
	if avvisa {
		// sopra la partita resta solo il bordo arancione (body.caldoso): l'isola non si allarga
		dockEvento("caldo", map[string]interface{}{"cosa": cosa, "gradi": gradi}, 5*time.Second, true)
	}
}

func dockFzCaldo(im dock.Impostazioni, on bool) {
	if on {
		return
	}
	fz.mu.Lock()
	fz.caldo = ""
	fz.mu.Unlock()
}

// dockFzColoreGioco: il colore dell'isola del profilo del gioco (se c'è) mentre giochi.
func dockFzColoreGioco(im dock.Impostazioni) {
	gioco, _ := dkGiocoNome.Load().(string)
	c := ""
	if gioco != "" {
		c = im.Profili[chiaveProfilo(gioco)].Colore
	}
	fz.mu.Lock()
	cambia := fz.coloreGioco != c
	fz.coloreGioco = c
	fz.mu.Unlock()
	if cambia {
		dk.mu.Lock()
		st := dk.stato
		dk.mu.Unlock()
		if st != dkNascosto {
			dockVai(st)
		}
	}
}

// chiaveProfilo: la chiave di "Colore per gioco", la stessa di dock.Normalizza. La pagina riceve
// la stessa in "giocoChiave".
func chiaveProfilo(nome string) string { return dock.ChiaveProfilo(nome) }

// dockColoreIsola: il colore da usare adesso (quello del profilo del gioco vince in Gaming).
func dockColoreIsola(b dock.Barra, ufficio bool) string {
	if ufficio {
		return b.Colore
	}
	fz.mu.Lock()
	c := fz.coloreGioco
	fz.mu.Unlock()
	if c != "" {
		return c
	}
	return b.Colore
}

// ------------------------------------------------------------------ eventi (isola allargata)

// dockEvento: mostra qualcosa allargando l'isola (riepilogo, pausa, caldo, promemoria…).
// tassoSpento: l'utente ha spento Tasso (striscia "Tasso è spento. ... non manda avvisi").
func tassoSpento() bool {
	setMu.Lock()
	defer setMu.Unlock()
	return settings.Paused
}

// dockAvvisoAutomatico: gli avvisi che Tasso manda da solo (pausa, caldo, riepilogo, agenda di
// Outlook, messaggi). Con Tasso spento non escono. Restano i promemoria (li hai scritti tu) e le
// risposte a quello che hai appena fatto tu (foto, clip, pulizia, timer di concentrazione).
func dockAvvisoAutomatico(cosa string) bool {
	switch cosa {
	case "promemoria", "foto", "clip", "pulizia", "pomodoro":
		return false
	}
	return true
}

// dockEventoDaTacere: gli avvisi che con "Non disturbare" non allargano l'isola (fin331-10).
func dockEventoDaTacere(cosa string) bool {
	return cosa == "pulizia" || cosa == "caldo" || cosa == "riepilogo"
}

func dockEvento(cosa string, dati interface{}, durata time.Duration, maiInGioco bool) {
	go func() {
		defer guard("dock:evento")
		dockEventoMostra(cosa, dati, durata, maiInGioco)
	}()
}

// dockEventoMostra: come dockEvento ma aspetta e dice se l'utente lo vede (isola allargata, o
// isola aperta che lo scrive in alto). Promemoria, agenda e clip passano anche sopra un gioco
// con Concentrazione: li hai chiesti tu.
func dockEventoMostra(cosa string, dati interface{}, durata time.Duration, maiInGioco bool) bool {
	if tassoSpento() && dockAvvisoAutomatico(cosa) {
		return false // "Tasso è spento ... non manda avvisi": la striscia della finestra deve dire il vero
	}
	ev := map[string]interface{}{"cosa": cosa, "dati": dati, "ora": time.Now().Unix()}
	if dockGuarda() {
		dockManda("evento", ev)
		return true // isola aperta: la pagina lo scrive in alto
	}
	// fin331-10: con "Non disturbare", presentazione o notifiche spente gli avvisi automatici di Tasso
	// (esito della pulizia, caldo, riepilogo della partita) non allargano l'isola davanti a tutti.
	// La pulizia ha la sua notifica di riserva; caldo e riepilogo restano nei dati dell'isola.
	if dockEventoDaTacere(cosa) && dockAvvisoMeglioDiNo() {
		return false
	}
	// la pagina riceve l'evento solo se l'isola si allarga davvero: un evento rifiutato (sopra un
	// gioco, in riunione) non sostituisce quello che si sta già mostrando
	return dockAllarga("ev", durata, cosa == "promemoria" || cosa == "agenda" || cosa == "clip", maiInGioco,
		func() { dockManda("evento", ev) })
}

// ------------------------------------------------------------------ timer di concentrazione

const (
	fzLavoro = 25 * time.Minute
	fzPausa  = 5 * time.Minute
)

func dockPomodoro(arg string) string {
	fz.mu.Lock()
	defer fz.mu.Unlock()
	switch arg {
	case "via":
		fz.pomodoro = fzPomodoro{Fase: "lavoro", Fine: time.Now().Add(fzLavoro).Unix(), Durata: int64(fzLavoro / time.Second), Giri: 0}
	case "stop":
		fz.pomodoro = fzPomodoro{}
	default:
		return "no"
	}
	return "ok"
}

func dockFzPomodoro() {
	fz.mu.Lock()
	p := fz.pomodoro
	if p.Fase == "" || time.Now().Unix() < p.Fine {
		fz.mu.Unlock()
		return
	}
	// finito da più di un minuto: il PC dormiva (o l'ora è cambiata). "Hai lavorato 25 minuti"
	// sarebbe falso: il timer si spegne senza dire niente.
	if time.Now().Unix()-p.Fine > 60 {
		fz.pomodoro = fzPomodoro{}
		fz.mu.Unlock()
		return
	}
	if p.Fase == "lavoro" {
		p = fzPomodoro{Fase: "pausa", Fine: time.Now().Add(fzPausa).Unix(), Durata: int64(fzPausa / time.Second), Giri: p.Giri + 1}
	} else {
		p = fzPomodoro{Fase: "lavoro", Fine: time.Now().Add(fzLavoro).Unix(), Durata: int64(fzLavoro / time.Second), Giri: p.Giri}
	}
	fz.pomodoro = p
	fz.mu.Unlock()
	testo := "Si torna al lavoro: 25 minuti di concentrazione"
	if p.Fase == "pausa" {
		testo = "Pausa di 5 minuti: hai lavorato 25 minuti"
	}
	// con l'isola nascosta (o sopra un gioco) arriva come notifica di Windows; in riunione si tace
	go func() {
		defer guard("dock:pomodoro")
		if !dockEventoMostra("pomodoro", p, 6*time.Second, true) && !dockInRiunione() {
			trayAvviso("Timer", testo, false)
		}
	}()
}

// ------------------------------------------------------------------ promemoria

func dockPromemoriaAggiungi(js string) string {
	var p dock.Promemoria
	if json.Unmarshal([]byte(js), &p) != nil || strings.TrimSpace(p.Testo) == "" {
		return "Scrivi cosa ricordarti."
	}
	if p.Ora <= time.Now().Unix() {
		return "Scegli un'ora che deve ancora arrivare."
	}
	if len(dockImp().Promemoria) >= dock.MaxPromemoria {
		return "Ci sono già 20 promemoria: togline uno."
	}
	prima := dockImp()
	im, salvato := dockSalvaEsito(func(im *dock.Impostazioni) {
		// millisecondi: un numero che JavaScript tiene preciso (i nanosecondi no)
		p.ID = time.Now().UnixMilli()
		for _, x := range im.Promemoria {
			if x.ID >= p.ID {
				p.ID = x.ID + 1
			}
		}
		im.Promemoria = append(im.Promemoria, p)
	})
	dockDopoCambio(prima, im)
	// correzioni-3 (BUG-C3-03): con il disco pieno lo dice (dopo un riavvio il promemoria non ci sarebbe)
	return salvatoOk(salvato)
}

func dockPromemoriaTogli(id string) string {
	prima := dockImp()
	tolto := false
	im, salvato := dockSalvaEsito(func(im *dock.Impostazioni) {
		var l []dock.Promemoria
		for _, p := range im.Promemoria {
			// anche l'ID come lo vede JavaScript (i vecchi ID in nanosecondi arrivano arrotondati)
			if fmt.Sprint(p.ID) == id || strconv.FormatFloat(float64(p.ID), 'f', -1, 64) == id {
				tolto = true
				continue
			}
			l = append(l, p)
		}
		im.Promemoria = l
	})
	dockDopoCambio(prima, im)
	if !tolto {
		return "Promemoria non trovato."
	}
	return salvatoOk(salvato) // correzioni-3 (BUG-C3-03)
}

func dockFzPromemoria(im dock.Impostazioni) {
	ora := time.Now().Unix()
	var arrivati []dock.Promemoria
	for _, p := range im.Promemoria {
		if p.Scade() <= ora {
			arrivati = append(arrivati, p)
		}
	}
	if len(arrivati) == 0 {
		return
	}
	// restano salvati finché non si vedono davvero, con una nuova ora di riprova dopo la fila: se
	// Tasso si chiude o il PC si spegne a metà, quelli non ancora mostrati tornano al riavvio
	attesa := ora + int64(len(arrivati))*21 + 120
	quali := map[int64]bool{}
	for _, p := range arrivati {
		quali[p.ID] = true
	}
	prima := dockImp()
	nuove := dockSalva(func(im *dock.Impostazioni) {
		for i := range im.Promemoria {
			if quali[im.Promemoria[i].ID] && im.Promemoria[i].Scade() <= ora {
				im.Promemoria[i].Riprova = attesa
			}
		}
	})
	dockDopoCambio(prima, nuove)
	// uno alla volta, ognuno per il suo tempo; quelli che l'isola non può mostrare arrivano tutti
	// insieme in una sola notifica di Windows (una notifica nuova sostituirebbe la precedente)
	go func() {
		defer guard("dock:promemoria")
		var nonVisti []dock.Promemoria
		for _, p := range arrivati {
			if dockEventoMostra("promemoria", p, 20*time.Second, false) {
				dockPromemoriaVisti([]dock.Promemoria{p})
				time.Sleep(20*time.Second + 500*time.Millisecond)
				// 3.3.5: se in quei secondi non guardavi, il promemoria resta anche nel centro notifiche di Windows
				if dockFermoDa() > 20*time.Second && !trayAvvisoTesto("Promemoria", p.Testo) {
					dockPromemoriaRidai(p) // niente icona vicino all'orologio e nessuno al PC: torna fra un minuto
				}
			} else {
				nonVisti = append(nonVisti, p)
			}
		}
		// una notifica di Windows tiene al massimo 255 caratteri: se non ci stanno tutti, più
		// notifiche una dopo l'altra (così nessun promemoria si perde a metà)
		var gruppi []string
		var primo []int // primo[i]: il primo promemoria (in nonVisti) del gruppo i
		for i, p := range nonVisti {
			if n := len(gruppi); n > 0 && len([]rune(gruppi[n-1]))+3+len([]rune(p.Testo)) <= 250 {
				gruppi[n-1] += " · " + p.Testo
			} else {
				gruppi = append(gruppi, p.Testo)
				primo = append(primo, i)
			}
		}
		for i, g := range gruppi {
			if i > 0 {
				time.Sleep(6 * time.Second)
			}
			// il testo l'ha scritto l'utente: si traduce solo il titolo
			if !trayAvvisoTesto("Promemoria", g) {
				// niente icona vicino all'orologio: i promemoria non ancora mostrati (questo gruppo e i
				// seguenti) tornano e si riprova tra un minuto (appena l'isola li può mostrare, lì)
				dockPromemoriaRimetti(nonVisti[primo[i]:])
				return
			}
			fine := len(nonVisti)
			if i+1 < len(primo) {
				fine = primo[i+1]
			}
			dockPromemoriaVisti(nonVisti[primo[i]:fine])
		}
	}()
}

// dockPromemoriaRimetti: i promemoria che nessuno ha potuto mostrare tornano nell'elenco, per
// riprovare tra un minuto (l'ora mostrata resta quella scelta dall'utente).
func dockPromemoriaRimetti(l []dock.Promemoria) {
	riprova := time.Now().Unix() + 60
	quali := map[int64]bool{}
	for _, p := range l {
		quali[p.ID] = true
	}
	prima := dockImp()
	nuove := dockSalva(func(im *dock.Impostazioni) {
		// sono ancora nell'elenco (si tolgono solo quando si vedono): cambia solo l'ora di riprova.
		// Se intanto l'utente li ha tolti, restano tolti.
		for i := range im.Promemoria {
			if quali[im.Promemoria[i].ID] {
				im.Promemoria[i].Riprova = riprova
			}
		}
	})
	dockDopoCambio(prima, nuove)
}

// dockFermoDa: da quanto nessuno tocca mouse e tastiera (0 se non si sa).
func dockFermoDa() time.Duration {
	li := struct{ size, t uint32 }{size: 8}
	if r, _, _ := user32.NewProc("GetLastInputInfo").Call(uintptr(unsafe.Pointer(&li))); r == 0 {
		return 0
	}
	ora, _, _ := kernel32.NewProc("GetTickCount").Call()
	return time.Duration(uint32(ora)-li.t) * time.Millisecond
}

// dockPromemoriaRidai (3.3.5): rimette nell'elenco un promemoria mostrato mentre al PC non c'era nessuno.
func dockPromemoriaRidai(p dock.Promemoria) {
	p.Riprova = time.Now().Unix() + 60
	prima := dockImp()
	nuove := dockSalva(func(im *dock.Impostazioni) {
		for _, x := range im.Promemoria {
			if x.ID == p.ID {
				return
			}
		}
		im.Promemoria = append(im.Promemoria, p)
	})
	dockDopoCambio(prima, nuove)
}

// dockPromemoriaVisti: i promemoria appena mostrati escono dall'elenco salvato.
func dockPromemoriaVisti(l []dock.Promemoria) {
	quali := map[int64]bool{}
	for _, p := range l {
		quali[p.ID] = true
	}
	prima := dockImp()
	nuove := dockSalva(func(im *dock.Impostazioni) {
		var resta []dock.Promemoria
		for _, p := range im.Promemoria {
			if !quali[p.ID] {
				resta = append(resta, p)
			}
		}
		im.Promemoria = resta
	})
	dockDopoCambio(prima, nuove)
}

// ------------------------------------------------------------------ microfono, webcam, riunione

// Windows segna nel registro (ConsentStore) quale programma sta usando microfono e webcam:
// LastUsedTimeStop = 0 vuol dire "lo sta usando adesso". È quello che usa Windows per il
// pallino nella barra delle applicazioni.
func dockFzUso(im dock.Impostazioni) {
	mostra := im.Fa("micCam") || im.Fa("riunione")
	// il silenzio in riunione serve anche senza le righe da mostrare, se i messaggi possono allargare
	// l'isola (notifiche accese, Ufficio)
	silenzio := im.AvvisiSi && officeMode()
	if im.Nascosta || (!mostra && !silenzio) { // isola nascosta: niente da mostrare, niente letture
		fz.mu.Lock()
		fz.uso, fz.riunione, fz.riunioneMuta = fzAudioUso{}, nil, false
		fz.mu.Unlock()
		return
	}
	mics := inUsoTutti("microphone")
	cams := inUsoTutti("webcam")
	// il programma col microfono: se ce n'è uno da riunione (Teams, Zoom…) quello, anche se
	// Discord, NVIDIA Broadcast o Voicemeeter tengono il microfono insieme a lui
	var micDa, camDa string
	var micStart uint64
	for _, v := range mics {
		if appRiunione(v.Nome) {
			micDa, micStart = v.Nome, v.Start
			break
		}
	}
	if micDa == "" && len(mics) > 0 {
		micDa, micStart = mics[0].Nome, mics[0].Start
	}
	if len(cams) > 0 {
		camDa = cams[0].Nome
	}
	u := fzAudioUso{Mic: micDa != "", Cam: camDa != "", MicDa: nomeProgramma(micDa), CamDa: nomeProgramma(camDa)}
	if !mostra {
		u = fzAudioUso{}
	}
	var r *fzRiunione
	// La riunione è di Tasso Ufficio: in Gaming Discord e simili restano aperti col microfono per ore.
	inRiunione := officeMode() && micDa != "" && appRiunione(micDa)
	if im.Fa("riunione") && inRiunione {
		r = &fzRiunione{App: nomeRiunione(micDa), Da: inizioUso(micStart)}
	}
	fz.mu.Lock()
	fz.uso = u
	fz.riunioneMuta = inRiunione
	if r == nil {
		fz.riunione = nil
	} else if fz.riunione == nil || fz.riunione.App != r.App {
		fz.riunione = r
	}
	fz.mu.Unlock()
}

// inizioUso: quando è cominciato l'uso (LastUsedTimeStart, FILETIME), in secondi unix. Se il
// valore manca o è nel futuro, adesso.
func inizioUso(start uint64) int64 {
	const daFiletime = 116444736000000000
	ora := time.Now().Unix()
	if start > daFiletime {
		if t := int64((start - daFiletime) / 1e7); t <= ora {
			return t
		}
	}
	return ora
}

// dockInRiunione: c'è una chiamata di lavoro (Teams, Zoom…): i messaggi non allargano l'isola.
func dockInRiunione() bool {
	fz.mu.Lock()
	defer fz.mu.Unlock()
	return fz.riunione != nil || fz.riunioneMuta
}

type fzUsoVoce struct {
	Nome  string // la chiave del registro (percorso con # o nome del pacchetto)
	Start uint64 // LastUsedTimeStart (FILETIME)
}

// inUsoTutti: tutti i programmi che stanno usando quella cosa adesso (prima i programmi normali,
// poi le app dello Store). Windows a volte lascia voci "in uso per sempre" (programma chiuso di
// colpo): le scarto se il programma non è acceso o se l'uso è cominciato più di 12 ore fa.
func inUsoTutti(cosa string) []fzUsoVoce {
	base := `Software\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\` + cosa
	var accesi map[string]bool
	vivo := func(chiave string, nonPack bool, start uint64) bool {
		const daFiletime = 116444736000000000
		if start > daFiletime && time.Since(time.Unix(int64((start-daFiletime)/1e7), 0)) > 12*time.Hour {
			return false
		}
		if !nonPack {
			return true
		}
		if accesi == nil {
			accesi = processiAccesi()
		}
		return accesi[strings.ToLower(filepath.Base(strings.ReplaceAll(chiave, "#", `\`)))]
	}
	var out []fzUsoVoce
	trova := func(path string) {
		k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.ENUMERATE_SUB_KEYS)
		if err != nil {
			return
		}
		nomi, _ := k.ReadSubKeyNames(400)
		k.Close()
		for _, n := range nomi {
			if n == "NonPackaged" {
				continue
			}
			s, err := registry.OpenKey(registry.CURRENT_USER, path+`\`+n, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			start, _, e1 := s.GetIntegerValue("LastUsedTimeStart")
			stop, _, e2 := s.GetIntegerValue("LastUsedTimeStop")
			s.Close()
			if e1 == nil && e2 == nil && start > 0 && stop == 0 && vivo(n, strings.HasSuffix(path, "NonPackaged"), start) {
				out = append(out, fzUsoVoce{Nome: n, Start: start})
			}
		}
	}
	trova(base + `\NonPackaged`)
	trova(base)
	return out
}

// nomeProgramma: "C:#Program Files#Zoom#bin#Zoom.exe" -> "Zoom"; "MicrosoftTeams_8wek…" -> "MicrosoftTeams".
func nomeProgramma(k string) string {
	if k == "" {
		return ""
	}
	if strings.Contains(k, "#") { // programma normale: il nome del file senza ".exe"
		k = filepath.Base(strings.ReplaceAll(k, "#", `\`))
		return strings.TrimSuffix(k, filepath.Ext(k))
	}
	// app dello Store: "5319275A.WhatsAppDesktop_cv1g…" -> "WhatsAppDesktop"
	if i := strings.Index(k, "_"); i > 0 {
		k = k[:i]
	}
	if i := strings.LastIndex(k, "."); i > 0 && i < len(k)-1 {
		k = k[i+1:]
	}
	return k
}

// Discord no: chi lo usa lo tiene col microfono acceso per ore (anche senza una chiamata di lavoro).
var fzAppRiunione = []struct{ parola, nome string }{
	{"teams", "Teams"}, {"zoom", "Zoom"}, {"webex", "Webex"}, {"skype", "Skype"}, {"slack", "Slack"},
	{"gotomeeting", "GoTo"}, {"whatsapp", "WhatsApp"}, {"telegram", "Telegram"},
	{"chrome", "browser"}, {"msedge", "browser"}, {"firefox", "browser"}, {"opera", "browser"}, {"brave", "browser"},
}

func appRiunione(k string) bool { return nomeRiunione(k) != "" }

func nomeRiunione(k string) string {
	// solo il nome del programma: nel percorso ci può essere "Operatore", "Teamspeak-dati"…
	l := strings.ToLower(nomeProgramma(k))
	for _, a := range fzAppRiunione {
		if strings.Contains(l, a.parola) {
			return a.nome
		}
	}
	return ""
}

// ------------------------------------------------------------------ appunti

var (
	pGetClipSeq      = user32.NewProc("GetClipboardSequenceNumber")
	pRegClipFormat   = user32.NewProc("RegisterClipboardFormatW")
	pIsClipFormat    = user32.NewProc("IsClipboardFormatAvailable")
	fzFormatoEscludi uintptr
	fzFormatoStoria  uintptr
	fzFormatoIgnora  uintptr
	fzFormatiOnce    sync.Once
)

// dockFzAppunti: gli ultimi testi copiati (solo in memoria, mai su disco). I gestori di password
// segnano le password come "da non guardare": quelle non le tengo.
func dockFzAppunti(im dock.Impostazioni) {
	if !dockAppuntiServono(im) {
		fz.mu.Lock()
		fz.appunti, fz.appSeq, fz.appDa = nil, 0, false
		fz.mu.Unlock()
		return
	}
	seq, _, _ := pGetClipSeq.Call()
	fz.mu.Lock()
	if !fz.appDa { // appena accesi (tocco o avvio di Tasso): quello copiato prima del sì non si tiene
		fz.appDa, fz.appSeq = true, uint32(seq)
		fz.mu.Unlock()
		return
	}
	uguale := uint32(seq) == fz.appSeq
	fz.appSeq = uint32(seq)
	fz.mu.Unlock()
	if uguale || seq == 0 {
		return
	}
	fzFormatiOnce.Do(func() {
		a, _ := windows.UTF16PtrFromString("ExcludeClipboardContentFromMonitorProcessing")
		b, _ := windows.UTF16PtrFromString("CanIncludeInClipboardHistory")
		fzFormatoEscludi, _, _ = pRegClipFormat.Call(uintptr(unsafe.Pointer(a)))
		fzFormatoStoria, _, _ = pRegClipFormat.Call(uintptr(unsafe.Pointer(b)))
		c, _ := windows.UTF16PtrFromString("Clipboard Viewer Ignore") // il segno dei programmi più vecchi
		fzFormatoIgnora, _, _ = pRegClipFormat.Call(uintptr(unsafe.Pointer(c)))
	})
	if fzFormatoEscludi != 0 {
		if r, _, _ := pIsClipFormat.Call(fzFormatoEscludi); r != 0 {
			return
		}
	}
	for _, f := range []uintptr{fzFormatoStoria, fzFormatoIgnora} {
		if f != 0 {
			if r, _, _ := pIsClipFormat.Call(f); r != 0 {
				return // l'app ha detto "non metterlo nella cronologia" (di solito una password)
			}
		}
	}
	t, err := leggiAppuntiTesto()
	if errors.Is(err, errAppuntiTroppoLunghi) {
		return // troppo lungo per tenerlo intero: non lo tengo (Copia non rimetterebbe tutto)
	}
	if err != nil {
		fz.mu.Lock()
		fz.appSeq = 0 // appunti occupati da un altro programma: riprovo al giro dopo
		fz.mu.Unlock()
		return
	}
	if strings.TrimSpace(t) == "" {
		return
	}
	// ricontrollo dopo averli letti: un gestore di password può aggiungere il segno "da non
	// guardare" subito dopo il testo, e se nel frattempo è cambiato qualcosa non tengo niente
	if s2, _, _ := pGetClipSeq.Call(); s2 != seq {
		return
	}
	for _, f := range []uintptr{fzFormatoEscludi, fzFormatoStoria, fzFormatoIgnora} {
		if f != 0 {
			if r, _, _ := pIsClipFormat.Call(f); r != 0 {
				return
			}
		}
	}
	// il testo resta intero (Copia rimette tutto); la pagina ne vede solo l'inizio
	fz.mu.Lock()
	l := []string{t}
	// due testi che nell'isola si vedono uguali (stesso inizio) sarebbero due righe identiche, e
	// "Copia" sulla vecchia rimetterebbe la nuova: resta solo il più recente
	vt := appuntoCorto(t)
	for _, x := range fz.appunti {
		if x != t && appuntoCorto(x) != vt && len(l) < 5 {
			l = append(l, x)
		}
	}
	fz.appunti = l
	fz.mu.Unlock()
}

// dockAppuntiServono: gli ultimi testi copiati si tengono solo se l'utente l'ha chiesto con un tocco
// (funzione "appunti", spenta di base) E fra i quadrati dell'isola c'è il pannello Appunti (o un
// pannello tuo con dentro gli appunti): altrimenti Tasso non guarda gli appunti di Windows.
func dockAppuntiServono(im dock.Impostazioni) bool {
	if im.Nascosta || !im.Fa("appunti") {
		return false
	}
	b, uff := dockBarra(im)
	return dock.PezziDi(b, uff)["appunti"]
}

// dockAppuntiRimetti: rimette negli appunti uno dei testi copiati prima.
// appuntoCorto: come la pagina vede un testo copiato (l'inizio, se è lungo, senza spazi e a capo
// ai bordi: quelli restano nel testo intero, che Copia rimette com'era).
func appuntoCorto(t string) string {
	t = strings.TrimSpace(t)
	if r := []rune(t); len(r) > 300 {
		return string(r[:300]) + "…"
	}
	return t
}

// dockAppuntoDa: il testo intero che la pagina mostra come vista (per testo, non per posizione:
// se intanto la lista è cambiata non si lavora su un altro testo).
func dockAppuntoDa(vista string) (string, bool) {
	fz.mu.Lock()
	defer fz.mu.Unlock()
	for _, t := range fz.appunti {
		if appuntoCorto(t) == vista {
			return t, true
		}
	}
	return "", false
}

func dockAppuntiRimetti(vista string) string {
	t, ok := dockAppuntoDa(vista)
	if !ok {
		return "Questo testo non c'è più."
	}
	if err := scriviAppuntiTesto(t); err != nil {
		return "Non riesco a scrivere negli appunti."
	}
	return "ok"
}

// ------------------------------------------------------------------ batteria

type sysPower struct {
	ACLine, Flag, Percent, Saver uint8
	LifeTime, FullLifeTime       uint32
}

func dockFzBatteria() {
	var s sysPower
	r, _, _ := pGetPowerStatus.Call(uintptr(unsafe.Pointer(&s)))
	var b map[string]interface{}
	// 128 = nessuna batteria, 255 = sconosciuto
	if r != 0 && s.Flag&128 == 0 && s.Flag != 255 && s.Percent <= 100 { // 128 è un bit: può arrivare insieme ad altri
		b = map[string]interface{}{"perc": int(s.Percent), "carica": s.ACLine == 1 && s.Flag&8 != 0, "rete": s.ACLine == 1} // 8 = in carica davvero (con la batteria piena non lo è)
		if s.ACLine != 1 && s.LifeTime != 0xFFFFFFFF {
			b["minuti"] = int(s.LifeTime / 60)
		}
	}
	fz.mu.Lock()
	fz.batteria = b
	fz.mu.Unlock()
}

// ------------------------------------------------------------------ dati per la pagina

// dockFunzioniDati: tutto quello che serve all'isola (piccola = solo le cose dell'isola chiusa).
func dockFunzioniDati(im dock.Impostazioni, aperto bool) map[string]interface{} {
	out := map[string]interface{}{}
	fz.mu.Lock()
	spento := tassoSpento() // Tasso spento: l'isola chiusa non avvisa (caldo, batteria); aperta mostra i dati
	if fz.caldo != "" && im.Fa("caldo") && (aperto || !spento) {
		out["caldo"] = map[string]interface{}{"cosa": fz.caldo, "gradi": fz.caldoGradi}
	}
	if fz.pomodoro.Fase != "" {
		out["pomodoro"] = fz.pomodoro
	}
	if im.Fa("micCam") && (fz.uso.Mic || fz.uso.Cam) {
		out["uso"] = fz.uso
	}
	if fz.riunione != nil {
		out["riunione"] = fz.riunione
	}
	if fz.batteria != nil && im.Fa("batteria") && (aperto || !spento) {
		out["batteria"] = fz.batteria
	}
	if fz.partita != nil {
		out["partita"] = map[string]interface{}{"nome": fz.partita.Nome}
	}
	if aperto {
		if len(fz.appunti) > 0 {
			corti := make([]string, len(fz.appunti))
			for i, t := range fz.appunti {
				corti[i] = appuntoCorto(t)
			}
			out["appunti"] = corti
		}
		if fz.ultima != nil {
			out["ultima"] = fz.ultima
		}
	}
	fz.mu.Unlock()
	if d := dockDownloadOra(); d != nil && im.Fa("download") {
		out["download"] = d
	}
	if aperto {
		if c := dockCuffieOra(); len(c) > 0 && im.Fa("batteria") {
			out["cuffie"] = c
		}
		out["ore"] = oreRiepilogo()
		if g, s := dockNegoziOra(im); len(g)+len(s) > 0 {
			out["negozi"] = map[string]interface{}{"gratis": g, "sconti": s}
		}
		// pannello Giochi: le offerte dei negozi ufficiali (Steam e GOG), lette al massimo ogni ora.
		// Solo con "Giochi gratis" acceso (spento di base): senza un tuo tocco l'isola non chiede
		// niente ai negozi.
		if !officeMode() && im.Fa("gratis") {
			if o := offerteIsola(); len(o) > 0 {
				out["offerte"] = o
			}
		}
		if im.Fa("sconti") {
			out["scontiPerche"] = scontiPerche() // le Impostazioni dell'isola dicono perché non arrivano
		}
		if im.Fa("agenda") {
			if a := dockAgendaOra(); a != nil {
				out["agenda"] = a
			}
		}
		pronta, sec := dockGameBarStato()
		out["clipPronta"] = pronta
		out["clipSecondi"] = sec // quanti secondi salva davvero la Game Bar (0 = non si sa)
		// il traduttore sul PC c'è: solo allora l'isola mostra "Traduci" sui testi copiati
		out["traduttore"] = traduce.TestoPronto()
	}
	// G2-N3-GO: il ping solo mentre l'isola lo mostra (prima anche con un gioco e il ping non scelto).
	// P31: ogni 3 s con un gioco o l'isola aperta; isola chiusa senza gioco ogni 15 s, a batteria 30 s.
	if im.Fa("ping") && (aperto || chiusaHa("ping")) {
		gioco, _ := dkGiocoNome.Load().(string)
		ogni := 3 * time.Second
		if !aperto && gioco == "" {
			ogni = 15 * time.Second
			if onBattery() {
				ogni = 30 * time.Second
			}
		}
		if p := dockPingOgni(ogni); p >= 0 {
			out["ping"] = p
		}
	}
	return out
}

// chiusaHa: v è tra i valori scelti per l'isola chiusa.
func chiusaHa(v string) bool {
	for _, x := range dockChiusaScelti() {
		if x == v {
			return true
		}
	}
	return false
}

// ------------------------------------------------------------------ appunti di Windows (testo)

var (
	pOpenClipFz    = user32.NewProc("OpenClipboard")
	pCloseClipFz   = user32.NewProc("CloseClipboard")
	pGetClipDataFz = user32.NewProc("GetClipboardData")
	pEmptyClipFz   = user32.NewProc("EmptyClipboard")
	pSetClipDataFz = user32.NewProc("SetClipboardData")
	pGlobalAllocK  = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalAlloc")
	pGlobalLockK   = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalLock")
	pGlobalUnlockK = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalUnlock")
	pGlobalSizeK   = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalSize")
	pGlobalFreeK   = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalFree")
	fzAppuntiMu    sync.Mutex
)

func apriAppuntiFz() bool {
	for i := 0; i < 10; i++ {
		if r, _, _ := pOpenClipFz.Call(0); r != 0 {
			return true
		}
		time.Sleep(30 * time.Millisecond)
	}
	return false
}

// fzAppuntiMax: i testi copiati più lunghi (in caratteri UTF-16) non si tengono: tagliarli
// vorrebbe dire rimettere negli appunti un testo diverso da quello copiato.
const fzAppuntiMax = 64 * 1024

var errAppuntiTroppoLunghi = errors.New("troppoLungo")

func leggiAppuntiTesto() (string, error) {
	fzAppuntiMu.Lock()
	defer fzAppuntiMu.Unlock()
	runtime.LockOSThread() // gli appunti aperti appartengono al filo che li apre
	defer runtime.UnlockOSThread()
	if r, _, _ := pIsClipFormat.Call(13); r == 0 { // CF_UNICODETEXT
		return "", nil
	}
	if !apriAppuntiFz() {
		return "", fmt.Errorf("appunti occupati")
	}
	defer pCloseClipFz.Call()
	h, _, _ := pGetClipDataFz.Call(13)
	if h == 0 {
		return "", fmt.Errorf("niente testo")
	}
	p, _, _ := pGlobalLockK.Call(h)
	if p == 0 {
		return "", fmt.Errorf("memoria")
	}
	defer pGlobalUnlockK.Call(h)
	n, _, _ := pGlobalSizeK.Call(h)
	if n < 2 {
		return "", nil
	}
	max := int(n / 2)
	if max > fzAppuntiMax {
		return "", errAppuntiTroppoLunghi
	}
	u := unsafe.Slice((*uint16)(puntatore(p)), max)
	for i, c := range u {
		if c == 0 {
			u = u[:i]
			break
		}
	}
	return string(utf16.Decode(u)), nil
}

func scriviAppuntiTesto(s string) error {
	fzAppuntiMu.Lock()
	defer fzAppuntiMu.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	u := utf16.Encode([]rune(s + "\x00"))
	h, _, _ := pGlobalAllocK.Call(0x0002, uintptr(len(u)*2))
	if h == 0 {
		return fmt.Errorf("memoria")
	}
	p, _, _ := pGlobalLockK.Call(h)
	if p == 0 {
		pGlobalFreeK.Call(h)
		return fmt.Errorf("memoria")
	}
	copy(unsafe.Slice((*uint16)(puntatore(p)), len(u)), u)
	pGlobalUnlockK.Call(h)
	if !apriAppuntiFz() {
		pGlobalFreeK.Call(h)
		return fmt.Errorf("appunti occupati")
	}
	defer pCloseClipFz.Call()
	pEmptyClipFz.Call()
	if r, _, _ := pSetClipDataFz.Call(13, h); r == 0 {
		pGlobalFreeK.Call(h)
		return fmt.Errorf("appunti")
	}
	return nil
}

// ------------------------------------------------------------------ ore di gioco

// Le ore di gioco: per ogni giorno e gioco i secondi giocati (ultimi 14 giorni), in un file
// piccolo nella cartella di Tasso. Solo nomi dei giochi e secondi.
var (
	oreMu   sync.Mutex
	oreDati map[string]map[string]int64 // "2006-01-02" -> gioco -> secondi
	// il file c'è ma non si è letto (bloccato un attimo da antivirus o backup): non si sovrascrive
	// con i soli dati nuovi, si riprova a leggerlo alla prossima volta
	oreNonLetto bool
)

func orePath() string { return filepath.Join(appDir, "ore-gioco.json") }

// oreCarica: legge il file una volta (con oreMu preso). Un file rovinato non si sovrascrive:
// lo metto da parte come .bak e riparto da zero.
func oreCarica() {
	if oreDati != nil && !oreNonLetto {
		return
	}
	letti := map[string]map[string]int64{}
	b, err := leggiFileApp(orePath())
	switch {
	case err == nil && (len(b) >= 1<<20 || json.Unmarshal(b, &letti) != nil):
		letti = map[string]map[string]int64{}
		if e := rinominaApp(orePath(), orePath()+".bak"); e != nil {
			scriviAvvio("ore di gioco: file rovinato, non spostato: " + e.Error())
		} else {
			scriviAvvio("ore di gioco: file rovinato, messo da parte in ore-gioco.json.bak")
		}
	case err != nil && !errors.Is(err, os.ErrNotExist):
		oreNonLetto = true
		if oreDati == nil {
			oreDati = map[string]map[string]int64{}
		}
		return
	}
	if letti == nil { // il file conteneva "null"
		letti = map[string]map[string]int64{}
	}
	// il tempo contato mentre il file non si leggeva si somma a quello del file
	for g, m := range oreDati {
		if letti[g] == nil {
			letti[g] = map[string]int64{}
		}
		for k, v := range m {
			letti[g][k] += v
		}
	}
	oreDati, oreNonLetto = letti, false
}

// oreAggiungiSenzaLucchetto: aggiunge il tempo tra da e a (diviso per giorno se passa la
// mezzanotte), per chi tiene già oreMu.
func oreAggiungiSenzaLucchetto(gioco string, da, a time.Time) {
	if gioco == "" || !a.After(da) || a.Sub(da) > 48*time.Hour {
		return
	}
	oreCarica()
	for t := da; t.Before(a); {
		fine := time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, t.Location())
		if fine.After(a) {
			fine = a
		}
		g := t.Format("2006-01-02")
		if oreDati[g] == nil {
			oreDati[g] = map[string]int64{}
		}
		if _, c := oreDati[g][gioco]; c || len(oreDati[g]) < 200 { // il limite vale solo per i giochi nuovi
			oreDati[g][gioco] += int64(fine.Sub(t) / time.Second)
		}
		t = fine
	}
	limite := time.Now().AddDate(0, 0, -14).Format("2006-01-02")
	for g := range oreDati {
		if g < limite {
			delete(oreDati, g)
		}
	}
	if oreNonLetto {
		return // la storia del file non si è letta: scriverei solo i dati nuovi al suo posto
	}
	// prima in un file a parte e poi al suo posto: una scrittura interrotta non rovina la storia
	if b, err := json.Marshal(oreDati); err == nil {
		tmp := orePath() + ".tmp"
		if scriviFileApp(tmp, b, 0o644) == nil {
			if rinominaApp(tmp, orePath()) != nil {
				_ = togliFileApp(tmp)
			}
		}
	}
}

// oreRiepilogo: oggi e ultimi 7 giorni, per gioco (con la partita in corso).
func oreRiepilogo() map[string]interface{} {
	oreMu.Lock()
	oreCarica()
	oggi := time.Now().Format("2006-01-02")
	sett := time.Now().AddDate(0, 0, -6).Format("2006-01-02")
	og, se := map[string]int64{}, map[string]int64{}
	for g, m := range oreDati {
		for k, v := range m {
			if g == oggi {
				og[k] += v
			}
			if g >= sett {
				se[k] += v
			}
		}
	}
	// oreMu resta preso mentre leggo la partita: chi salva un pezzo tiene oreMu e poi fz.mu
	defer oreMu.Unlock()
	fz.mu.Lock()
	if p := fz.partita; p != nil {
		ora := time.Now()
		if n := ora.Unix() - p.salvato; n > 0 {
			se[p.Nome] += n
			// in "oggi" solo il pezzo dopo mezzanotte
			mezzanotte := time.Date(ora.Year(), ora.Month(), ora.Day(), 0, 0, 0, 0, ora.Location()).Unix()
			da := p.salvato
			if da < mezzanotte {
				da = mezzanotte
			}
			if ora.Unix() > da {
				og[p.Nome] += ora.Unix() - da
			}
		}
	}
	fz.mu.Unlock()
	totale := func(m map[string]int64) (t int64) {
		for _, v := range m {
			t += v
		}
		return
	}
	lista := func(m map[string]int64) []map[string]interface{} {
		var l []map[string]interface{}
		for k, v := range m {
			if v >= 60 {
				l = append(l, map[string]interface{}{"nome": k, "sec": v})
			}
		}
		sort.Slice(l, func(i, j int) bool { return l[i]["sec"].(int64) > l[j]["sec"].(int64) })
		if len(l) > 5 {
			l = l[:5]
		}
		return l
	}
	// i totali contano tutti i giochi, anche quelli fuori dai primi 5
	return map[string]interface{}{"oggi": lista(og), "settimana": lista(se), "totOggi": totale(og), "totSett": totale(se)}
}

// ------------------------------------------------------------------ clip (Game Bar)

var (
	dkGameBarMu  sync.Mutex
	dkGameBarT   time.Time
	dkGameBarOk  bool
	dkGameBarSec int
)

// dockGameBarStato: dockClipPronta e dockClipSecondi per i dati dell'isola, riletti dal registro al
// massimo ogni 30 secondi (come dockEcoStato): a isola aperta i dati partono ogni secondo e queste
// impostazioni non cambiano quasi mai. I tasti (clip, impostazioni) rileggono sempre il valore vero.
func dockGameBarStato() (bool, int) {
	dkGameBarMu.Lock()
	defer dkGameBarMu.Unlock()
	if dkGameBarT.IsZero() || time.Since(dkGameBarT) >= 30*time.Second {
		dkGameBarOk, dkGameBarSec, dkGameBarT = dockClipPronta(), dockClipSecondi(), time.Now()
	}
	return dkGameBarOk, dkGameBarSec
}

// dockClipPronta: la registrazione in sottofondo di Windows è accesa (serve per la clip degli ultimi momenti).
func dockClipPronta() bool {
	v, ok := regDword(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\GameDVR`, "HistoricalCaptureEnabled")
	a, okA := regDword(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\GameDVR`, "AppCaptureEnabled")
	// GameDVR_Enabled = 0 (lo spengono gli "ottimizzatori"): la Game Bar non registra niente
	g, okG := regDword(registry.CURRENT_USER, `System\GameConfigStore`, "GameDVR_Enabled")
	return ok && v == 1 && (!okA || a == 1) && (!okG || g != 0)
}

// dockClipSecondi: quanti secondi salva la Game Bar con "Registra gli ultimi…" (impostazioni di
// Windows, Acquisizioni). HistoricalBufferLength è in secondi quando HistoricalBufferLengthUnit
// manca o vale 1 (Seconds; 0 = Megabytes, usato nelle versioni vecchie). 0 se non si sa: allora
// l'isola scrive "Ultimi secondi" senza un numero inventato.
func dockClipSecondi() int {
	const k = `Software\Microsoft\Windows\CurrentVersion\GameDVR`
	v, ok := regDword(registry.CURRENT_USER, k, "HistoricalBufferLength")
	if !ok {
		return 30 // valore mai cambiato: Windows registra gli ultimi 30 secondi
	}
	if v == 0 || v > 4*3600 {
		return 0
	}
	if u, okU := regDword(registry.CURRENT_USER, k, "HistoricalBufferLengthUnit"); okU && u != 1 {
		return 0
	}
	return int(v)
}

// dockClipBatteriaNo: portatile a batteria e Windows non registra in sottofondo con la batteria
// (l'opzione "Registra quando il PC è alimentato a batteria", spenta di base).
func dockClipBatteriaNo() bool {
	if !onBattery() {
		return false
	}
	v, ok := regDword(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\GameDVR`, "HistoricalCaptureOnBatteryAllowed")
	return !ok || v != 1
}

// antiCheatPartita (3.3.1, fin331-09): c'è un anti-cheat che riguarda la partita di adesso? Il gioco
// davanti ha l'anti-cheat, oppure gira un servizio che parte solo con il gioco (Easy Anti-Cheat,
// BattlEye, EA Javelin, Valorant aperto). Non contano Vanguard nel vassoio e il client FACEIT, che
// restano accesi tutto il giorno anche senza giocare.
func antiCheatPartita() bool {
	if primoPianoConAntiCheat() {
		return true
	}
	return antiCheatPartitaDa(filepath.Base(processPath(foregroundPid())), processiAccesi())
}

// antiCheatPartitaDa: la regola di antiCheatPartita senza Windows (per i test). davanti è il nome del
// programma in primo piano, accesi i nomi minuscoli dei programmi accesi.
func antiCheatPartitaDa(davanti string, accesi map[string]bool) bool {
	if davanti != "" {
		for _, e := range antiCheatExes {
			if strings.EqualFold(e, davanti) {
				return true
			}
		}
	}
	for p := range accesi {
		if p == "valorant-win64-shipping.exe" {
			return true
		}
		for _, pre := range []string{"easyanticheat", "beservice", "eaanticheat"} {
			if strings.HasPrefix(p, pre) {
				return true
			}
		}
	}
	return false
}

// cartellaCatture: dove la Game Bar salva le clip.
func cartellaCatture() string {
	// la cartella nota "Acquisizioni": è quella che cambia chi la sposta da Esplora file (Percorso)
	if p := cartellaNota(windows.FOLDERID_AppCaptures); p != "" {
		return p
	}
	if v, ok := regString(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\GameDVR`, "AppCaptureFolder"); ok && v != "" {
		if e, err := registry.ExpandString(v); err == nil && e != "" {
			v = e // può essere "%USERPROFILE%\Videos\Captures"
		}
		return v
	}
	if p := cartellaNota(windows.FOLDERID_Videos); p != "" {
		return filepath.Join(p, "Captures")
	}
	return ""
}

func regString(root registry.Key, path, name string) (string, bool) {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return "", false
	}
	defer k.Close()
	v, _, err := k.GetStringValue(name)
	return v, err == nil
}

var fzClipMu sync.Mutex

// dockClip: "salva gli ultimi momenti" della Game Bar (quanti, lo sceglie Windows: dockClipSecondi) (Win+Alt+G). Poi controllo che il file
// sia arrivato davvero nella cartella delle clip: l'isola dice "salvata" solo se c'è.
func dockClip() {
	defer guard("dock:clip")
	if !fzClipMu.TryLock() {
		return
	}
	defer fzClipMu.Unlock()
	if !dockImp().Fa("clip") {
		return
	}
	if !dockClipPronta() {
		dockEvento("clip", map[string]interface{}{"ok": false, "perche": "spenta"}, 6*time.Second, false)
		return
	}
	if dockClipBatteriaNo() {
		dockEvento("clip", map[string]interface{}{"ok": false, "perche": "batteria"}, 6*time.Second, false)
		return
	}
	// con un anti-cheat in kernel acceso non premo tasti finti nel gioco: Win+Alt+G lo premi tu
	// 3.3.1 (fin331-09): contano solo il gioco davanti e i servizi che esistono solo durante una partita.
	// Prima bastava l'icona di Vanguard o il client FACEIT accesi tutto il giorno per bloccare la clip in
	// ogni gioco, anche in Minecraft.
	if antiCheatPartita() {
		dockEvento("clip", map[string]interface{}{"ok": false, "perche": "anticheat"}, 6*time.Second, false)
		return
	}
	// 3.3.1 (Sergio 5/12: "clicco la videocamera e non succede nulla"): "Salvo la clip…" esce
	// subito. Dura più dell'attesa del file (15 s contro 12,6): è l'esito a prenderne il posto, così
	// l'isola non si chiude e si riapre (sw331-04/10). Si manda prima di premere i tasti e senza
	// goroutine, così non può arrivare dopo l'esito.
	dockEventoMostra("clip", map[string]interface{}{"ok": false, "perche": "inCorso"}, dkClipAttesa+3*time.Second, false)
	dir := cartellaCatture()
	prima := map[string]bool{}
	if es, err := os.ReadDir(dir); err == nil {
		for _, e := range es {
			prima[e.Name()] = true
		}
	}
	inizio := time.Now()
	// Win + Alt + G
	dkKeybdEvent.Call(0x5B, 0, 0x1, 0)
	dkKeybdEvent.Call(0x12, 0, 0, 0)
	dkKeybdEvent.Call(0x47, 0, 0, 0)
	dkKeybdEvent.Call(0x47, 0, 0x2, 0)
	dkKeybdEvent.Call(0x12, 0, 0x2, 0)
	dkKeybdEvent.Call(0x5B, 0, 0x1|0x2, 0)
	for time.Since(inizio) < dkClipAttesa {
		time.Sleep(700 * time.Millisecond)
		es, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range es {
			if prima[e.Name()] || !strings.EqualFold(filepath.Ext(e.Name()), ".mp4") {
				continue
			}
			if fi, err := e.Info(); err == nil && fi.ModTime().After(inizio.Add(-2*time.Second)) {
				dockEvento("clip", map[string]interface{}{"ok": true, "nome": e.Name()}, 5*time.Second, false)
				return
			}
		}
	}
	// la Game Bar non ha salvato niente. Se non c'era un gioco (né quello visto ogni 5 s né uno
	// cercato adesso, anche ridotto a icona: giocoAlClic) lo dico: "apri un gioco e riprova". Prima si prova sempre: la Game Bar ha una
	// lista sua e salva anche giochi che Tasso non conosce (Roblox, Minecraft Java, emulatori; sw331-04).
	g, _ := dkGiocoNome.Load().(string)
	dockEvento("clip", map[string]interface{}{"ok": false, "perche": clipPerche(g != "" || giocoAlClic() != "")}, 6*time.Second, false)
}

// dkClipAttesa: quanto si aspetta il file della clip nella cartella delle catture.
const dkClipAttesa = 12 * time.Second

// clipPerche: il motivo di una clip non arrivata. Senza nessun gioco aperto è "nessunGioco".
func clipPerche(gioco bool) string {
	if gioco {
		return "nessunFile"
	}
	return "nessunGioco"
}

// dockApriCatture: apre la cartella delle clip.
func dockApriCatture() string {
	d := cartellaCatture()
	if d == "" || !dirExists(d) { // G2-N1: fileExists dice no per le cartelle
		return "La cartella delle clip non c'è ancora."
	}
	if !openUser(d, "") {
		return "Non riesco ad aprire la cartella."
	}
	return "ok"
}

// dockTraduciAppunto: traduce uno dei testi copiati (in italiano, o in inglese se è già italiano).
func dockTraduciAppunto(vista string) map[string]interface{} {
	t, ok := dockAppuntoDa(vista)
	if !ok {
		return map[string]interface{}{"errore": trGo("Questo testo non c'è più.")}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	tr, a, err := traduce.TraduciTesto(ctx, t)
	if err != nil {
		return map[string]interface{}{"errore": trGo(err.Error())}
	}
	return map[string]interface{}{"testo": tr, "a": a}
}

// dockMeteoPagina: il meteo del widget (se c'è e ha una città).
func dockMeteoPagina() map[string]interface{} {
	for _, w := range dockImp().Widget {
		if w.Tipo == "meteo" {
			m, err := dockMeteo(w)
			if err != nil {
				return map[string]interface{}{"errore": err.Error()}
			}
			return map[string]interface{}{"meteo": m}
		}
	}
	return map[string]interface{}{"errore": "nessun meteo"}
}
