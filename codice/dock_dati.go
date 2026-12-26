package main

// Tasso Dock: i numeri e i pulsanti della barra (vedi dock_finestra.go).
//   - numeri: processore, memoria, disco, scheda video, temperature, ventole (da HWiNFO), ping,
//     FPS del gioco davanti (PresentMon, lo stesso della misura FPS, solo con la barra aperta);
//   - pulsanti: app di Tasso, Boost, traduttore, giochi recenti, musica, Pulisci, Impostazioni.

import (
	"bufio"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"tasso/dock"
	"tasso/ecoagg"
	"tasso/tempcpu"
	"tasso/traduce"
)

// Le chiamate che girano in un filo loro (Subito), mai in coda dietro un lavoro lento: i tasti
// veloci dell'isola; traduzione, meteo e audio, che possono metterci qualche secondo; la finestra
// per scegliere una cartella, che può restare aperta minuti. Si scrivono qui, all'avvio, prima di
// ogni finestra: dopo la mappa si legge soltanto (scriverla mentre un'altra finestra la legge
// chiuderebbe Tasso di colpo).
// dkJsErrori: quante righe di errori della pagina dell'isola sono state scritte (P41-D)
var dkJsErrori atomic.Int32

func init() {
	for _, n := range []string{"goDockPronta", "goDockMisura", "goDockChiudi", "goDockTrascina", "goDockDati",
		"goDockVolumi", "goDockUscite", "goDockLibreria", "goDockMicro", "goDockTraduci", "goDockMeteo", "goDockCitta",
		"goDockInfo", "goDockAggiungiCartella", "goDockAggiungiApp", "goDockAggiungiFile",
		"goOttSalta", "goOttFerma", "goOttInfo", "goDockJsErrore"} {
		webview2.Subito[n] = true
	}
}

// dockBind collega i pulsanti della pagina del Dock.
func dockBind(w webview2.WebView) {
	// 3.3.2: il giorno dell'ultimo "Buongiorno" del tasso, in settings.json (il localStorage con SetHtml non c'è)
	_ = w.Bind("goDockTvGiorno", func(g string) string { return setTvGiorno(g) })
	_ = w.Bind("goDockVentolaVista", func(n string) string { return setVentolaVista(n) }) // 3.3.4
	_ = w.Bind("goDockPronta", func() string {
		dk.mu.Lock()
		dk.pronta = true
		dkProntaDa = time.Now() // 3.3.2: il freno del ridimensionamento non scatta nei primi 3 secondi
		dk.mu.Unlock()
		dkOrdineMis.Azzera() // correzioni-7b (C7-01): pagina nuova, le ore della vecchia non valgono più
		dkSmMu.Lock()
		dkSmCop = "" // pagina nuova (ricaricata): la copertina va rimandata
		dkSmMu.Unlock()
		dockCopertineDaRimandare() // anche le copertine dei giochi recenti
		go func() {
			defer guard("dock:pronta")
			// pagina ricaricata (SetHtml dopo la caduta del suo processo): __DOCK_BOOT__ è quello della
			// nascita della finestra, quindi vecchio. Le mando subito le impostazioni di adesso (colori,
			// pannelli, note, schermo cercato per nome), se no al primo cambio dall'isola salverebbe
			// quelle vecchie (ricontrollo5-23). Nessun lucchetto in mano qui: come dockDopoCambio.
			dockManda("imp", dockBoot())
			dockGuardaDavanti()
			dk.mu.Lock()
			motivo, st := dk.motivo, dk.stato
			dk.mu.Unlock()
			// pagina nuova (lingua cambiata, processo della pagina ripartito): riceve sempre lo stato
			// in cui è l'isola, se no resterebbe invisibile anche quando dovrebbe vedersi
			if motivo == "" {
				if st == dkNascosto {
					st = dockStatoChiuso(dockImp())
				}
				dockVai(st)
			} else if st != dkNascosto {
				dockVai(dkNascosto)
			}
			if im := dockImp(); im.AvvisiSi && !im.Nascosta {
				dockAvvisiAvvia()
			}
		}()
		return "ok"
	})
	// la pagina dice quanto spazio le serve da aperta (pixel CSS)
	// correzioni-6: anche il posto con cui la pagina ha misurato e quando (vedi dock.OrdineMisure):
	// una misura vecchia o fatta con l'altro verso, arrivata per ultima, non taglia più l'isola di lato.
	_ = w.Bind("goDockMisura", func(larg, alt float64, stato, posto string, quando float64) string {
		if larg < 40 || alt < 30 || larg > 1400 || alt > 2400 {
			return "no"
		}
		if stato != dkFilo && stato != dkSbircia && stato != dkAperto {
			return "no"
		}
		// correzioni-7b (C7-03): applicate una alla volta, nell'ordine del controllo (un solo lavoratore)
		b, _ := dockBarra(dockImp())
		if !dkCodaMis.ValeEMetti(&dkOrdineMis, stato, posto, b.Posto, quando, func() {
			defer guard("dock:misura")
			dockMisura(larg, alt, stato)
		}) {
			return "no"
		}
		return "ok"
	})
	// Caccia ⚪-4 (3.3.2): goDockApri non la chiamava nessuna pagina (l'isola si apre dal Go): tolta.
	_ = w.Bind("goDockChiudi", func() string { go dockChiudi(); return "ok" })
	_ = w.Bind("goDockTastiera", func(on bool) string { dockTastiera(on); return "ok" })
	_ = w.Bind("goDockTrascina", func() string {
		go func() {
			defer guard("dock:trascina")
			dockTrascinaPallino()
		}()
		return "ok"
	})
	_ = w.Bind("goDockDati", func() map[string]interface{} {
		dk.mu.Lock()
		aperto := dk.stato == dkAperto
		dk.mu.Unlock()
		return dockDati(aperto)
	})
	_ = w.Bind("goDockAzione", func(nome, arg string) string { return dockAzione(nome, arg) })
	_ = w.Bind("goDockImposta", func(js string) string { return dockImposta(js) })
	_ = w.Bind("goDockAvvisoApri", func(id string) string { return dockAvvisoApri(id) })
	_ = w.Bind("goDockAvvisiLetti", func(ids string) string { dockAvvisiLetti(ids); return "ok" }) // fin331-12: solo quelle viste
	_ = w.Bind("goDockAvvisoTogli", func(id string) string { dockAvvisoTogli(id); return "ok" })
	_ = w.Bind("goDockLoghi", func() map[string]string { return dockLoghi() })
	_ = w.Bind("goDockLibreria", func(negozio string) map[string]interface{} { return dockLibreriaNegozio(negozio) })
	_ = w.Bind("goDockUscite", func() map[string]interface{} {
		l, err := dockUscite()
		if err != nil {
			return map[string]interface{}{"errore": err.Error()}
		}
		return map[string]interface{}{"lista": l}
	})
	_ = w.Bind("goDockVolumi", func() map[string]interface{} {
		l, err := dockVolumi()
		if err != nil {
			return map[string]interface{}{"errore": err.Error()}
		}
		return map[string]interface{}{"lista": l}
	})
	_ = w.Bind("goDockMicro", func(arg string) map[string]interface{} {
		m, err := dockMicrofono(arg)
		if err != nil {
			// 0x80070490 = Windows non ha un microfono predefinito
			// errAudioNessunMic = nessun microfono acceso (Core Audio senza PowerShell)
			nt := errors.Is(err, errAudioNessunMic) || strings.Contains(strings.ToUpper(err.Error()), "80070490")
			return map[string]interface{}{"errore": err.Error(), "nonTrovato": nt}
		}
		dockMicRicorda(m) // fin331-12: la faccia "Bocca chiusa" a isola chiusa
		return map[string]interface{}{"muto": m}
	})
	// P41-D: errori della pagina dell'isola (window.onerror, promesse rifiutate): una riga in
	// logs\avvio.txt, al massimo 30 per sessione, così il file resta piccolo
	_ = w.Bind("goDockJsErrore", func(testo string) string {
		if dkJsErrori.Add(1) > 30 {
			return "ok"
		}
		if r := []rune(testo); len(r) > 400 {
			testo = string(r[:400]) + "…"
		}
		scriviAvvio("isola: " + strings.NewReplacer("\r", " ", "\n", " ").Replace(testo))
		return "ok"
	})
	// il pannello Energia: i valori veri di Windows, e cambiarli da lì come nelle Impostazioni di Tasso
	_ = w.Bind("goDockEnergia", func(fresca bool) map[string]interface{} { return energiaIsola(fresca) })
	_ = w.Bind("goDockEnergiaImposta", func(voce string, rete bool, minuti int) string { return energiaImposta(voce, rete, minuti) })
	_ = w.Bind("goDockTraduci", func(vista string) map[string]interface{} { return dockTraduciAppunto(vista) })
	_ = w.Bind("goDockMeteo", func() map[string]interface{} { return dockMeteoPagina() })
	_ = w.Bind("goDockCitta", func(nome string) map[string]interface{} {
		l, err := dockCercaCitta(nome)
		if err != nil {
			return map[string]interface{}{"errore": err.Error()}
		}
		return map[string]interface{}{"lista": l}
	})
}

// bindDockTasso: le chiamate della finestra di Tasso (Impostazioni → Tasso Dock).
func bindDockTasso(w webview2.WebView) {
	_ = w.Bind("goDockInfo", func() map[string]interface{} {
		go dockAvvisiRiprovaSubito() // aprire la pagina Tasso Island riprova le notifiche (permesso dato intanto)
		return dockInfo()
	})
	_ = w.Bind("goDockImposta", func(js string) string { return dockImposta(js) })
	// dalla pagina Tasso Island di Tasso: una finestra per scegliere alla volta (anche con l'isola)
	unaScelta := func(f func() string) func() string {
		return func() string {
			if !dkScegliAperta.CompareAndSwap(false, true) {
				return ""
			}
			defer dkScegliAperta.Store(false)
			return f()
		}
	}
	_ = w.Bind("goDockAggiungiApp", unaScelta(dockAggiungiApp))
	_ = w.Bind("goDockAggiungiCartella", unaScelta(dockAggiungiCartella))
	_ = w.Bind("goDockAggiungiFile", unaScelta(dockAggiungiFile))
	_ = w.Bind("goDockAggiungiSito", func(arg string) string { return dockAggiungiSito(arg) })
	_ = w.Bind("goDockLoghi", func() map[string]string { return dockLoghi() })
	// Dalla pagina di Tasso serve solo "Permesso di Windows" per le notifiche.
	_ = w.Bind("goDockPermesso", func() string { return dockAzione("permessoAvvisi", "") })
	_ = w.Bind("goDockMostra", func() string {
		go dockMostra()
		return "ok"
	})
	// 3.3.2: "Apri le facce del Tasso" (pagina Tasso Island): apre l'isola sulle sue impostazioni, alla galleria
	_ = w.Bind("goDockApriFacce", func() string {
		go func() {
			defer guard("dock:facce")
			dkSchermoTempMetti(dkSchermoDiTasso()) // sullo schermo della finestra di Tasso, solo questa volta
			dockMostra()
			time.Sleep(700 * time.Millisecond) // l'isola finisce di aprirsi
			dockManda("facce", true)
		}()
		return "ok"
	})
}

// dockMostra: "Mostra Tasso Dock" (Impostazioni e menu dell'icona): la rimette e la apre.
func dockMostra() {
	defer guard("dock:mostra")
	if dockImp().Nascosta {
		prima := dockImp()
		im := dockSalvaAvvisa(func(im *dock.Impostazioni) { im.Nascosta = false })
		dockDopoCambio(prima, im)
	}
	dockApri(true)
}

// dockNascondi: "Nascondi Tasso Dock" dal menu dell'icona.
func dockNascondi() {
	defer guard("dock:nascondi")
	prima := dockImp()
	im := dockSalvaAvvisa(func(im *dock.Impostazioni) { im.Nascosta = true })
	dockDopoCambio(prima, im)
}

// ------------------------------------------------------------------ numeri

var (
	dkPingMu   sync.Mutex
	dkPing     float64 = -1
	dkPingAt   time.Time
	dkPingVa   bool
	dkPingOK   time.Time // ultima risposta buona: un pacchetto perso non toglie il numero (gra331-25)
	dkCpuMu    sync.Mutex
	dkCpuT     float64 = -1
	dkVentole  []tempcpu.Ventola
	dkHwMem    bool   // la memoria condivisa di HWiNFO si legge ed è fresca (anche se nessuna ventola gira)
	dkHwMotivo string // perché HWiNFO non dà la temperatura (tempcpu.MotivoHWiNFO), "" se va o non c'è
	dkCpuAt    time.Time
	dkCpuDa    time.Time // quando è stata letta la temperatura lenta (ogni 60 s); zero = HWiNFO, sempre fresca
)

// fin331-12: il microfono muto per l'isola chiusa. Letto con Core Audio (dock_audio.go) in un filo a
// parte, al massimo ogni 5 secondi (ogni 30 se Windows non dà il microfono): dockDati non aspetta mai.
var (
	dkMicMu    sync.Mutex
	dkMicMuto  bool
	dkMicNoto  bool      // dkMicMuto è stato letto (false = non si sa: la pagina usa il suo)
	dkMicLetto time.Time // ultima lettura (o tentativo)
	dkMicVa    bool      // una lettura è in corso
)

// dockMicRicorda: il valore appena letto o messo dalla pagina (goDockMicro).
func dockMicRicorda(muto bool) {
	dkMicMu.Lock()
	dkMicMuto, dkMicNoto, dkMicLetto = muto, true, time.Now()
	dkMicMu.Unlock()
}

// dockMicMuto: l'ultimo valore conosciuto (ok = false se non si sa ancora) e, se è vecchio, ne
// chiede uno nuovo in un filo a parte.
func dockMicMuto() (muto, ok bool) {
	dkMicMu.Lock()
	defer dkMicMu.Unlock()
	ogni := 5 * time.Second
	if !dkMicNoto && !dkMicLetto.IsZero() {
		ogni = 30 * time.Second // nessun microfono o Windows non risponde: si riprova piano
	}
	if !dkMicVa && time.Since(dkMicLetto) >= ogni {
		dkMicVa = true
		dkMicLetto = time.Now()
		go func() {
			defer func() { dkMicMu.Lock(); dkMicVa = false; dkMicMu.Unlock() }()
			defer guard("dock:micMuto")
			m, err := audioMic(-1)
			dkMicMu.Lock()
			dkMicLetto = time.Now()
			if err != nil {
				dkMicNoto = false
			} else {
				dkMicMuto, dkMicNoto = m, true
			}
			dkMicMu.Unlock()
		}()
	}
	return dkMicMuto, dkMicNoto
}

// dockChiusaScelti: i valori dell'isola chiusa nella modalità di adesso.
func dockChiusaScelti() []string {
	b, uff := dockBarra(dockImp())
	return b.ValoriChiusi(uff)
}

// dockDati: i numeri per la pagina. Da chiusa solo gli avvisi (costa niente).
func dockDati(aperto bool) map[string]interface{} {
	out := map[string]interface{}{"avvisi": dockAvvisiElenco(), "musica": dockMusica(), "fz": dockFunzioniDati(dockImp(), aperto), "pulizia": dockPuliziaOra(), "modo": modoDati()}
	// 3.3.2: facce nuove e feste del Tasso vivo (dock_facce_windows.go), solo con il Tasso animato acceso
	if im := dockImp(); im.Fa("tassoVivo") {
		out["tv"] = dockFacceDati()
		out["festa"] = dockFesta(im)
	}
	ls := liveStats()
	if !cpuMisurata() {
		ls["cpu"] = nil // prima misura non ancora pronta: niente "0%" inventato
	}
	if !aperto {
		// l'isola piccola: FPS e temperatura della scheda video (Gaming), processore (Ufficio)
		p := map[string]interface{}{"cpu": ls["cpu"]}
		// correzioni-10: temperatura e uso della scheda video solo se letti davvero (gpuWatched la legge
		// anche a isola chiusa e visibile), così il grafichino di "Temp. GPU" resta continuo
		g, _ := ls["gpu"].(map[string]interface{})
		dock.GPUChiusa(p, g)
		// correzioni-7 (Sergio 13/12): memoria, temperatura del processore e ventole anche da chiusa, così
		// l'isola si apre già con i numeri giusti (prima comparivano dopo circa 2 s). Costano poco: la
		// memoria è già in liveStats, la temperatura e le ventole sono la lettura di HWiNFO (al massimo
		// ogni 2 s, dockTempCPU) o l'ultima lettura lenta già in memoria.
		if tot, _ := ls["ramTotal"].(uint64); tot > 0 {
			used, _ := ls["ramUsed"].(uint64)
			p["ram"] = float64(used) * 100 / float64(tot)
		}
		if ct, ven := dockTempCPU(); ct > 0 || len(ven) > 0 {
			if ct > 0 {
				p["cpuTemp"] = ct
			}
			if len(ven) > 0 {
				p["ventole"] = ven
			}
		}
		for _, v := range dockChiusaScelti() {
			if v == "disco" {
				p["discoLibero"] = ls["diskFree"]
			}
		}
		if f := dockFpsOra(); f > 0 {
			p["fps"] = f
		}
		// 3.3.1 (sw331-01, gra331-25): le facce del Tasso vivo a isola chiusa guardano anche lo
		// spazio sul disco e il Boost. Costano niente: il disco è già in liveStats, il Boost è in memoria.
		if _, ok := p["discoLibero"]; !ok {
			p["discoLibero"] = ls["diskFree"]
		}
		b := boostInfo()
		bg, _ := b["game"].(string)
		p["boost"] = b["on"] == true || bg != ""
		gioco, _ := dkGiocoNome.Load().(string)
		p["gioco"] = gioco
		// fin331-12: il microfono per la faccia "Bocca chiusa" a isola chiusa (dock.html legge
		// P.micMuto). Solo con le facce accese; letto al massimo ogni 5 s in un filo a parte.
		if dockImp().Fa("tassoVivo") {
			if m, ok := dockMicMuto(); ok {
				p["micMuto"] = m
			}
		}
		out["piccola"] = p
		return out
	}
	// le icone vere dei siti (quelli aggiunti e quelli pronti da aggiungere): dock_icone_siti.go
	for _, a := range dockImp().MieApp {
		if dock.ESito(a.Percorso) {
			dockIconaSitoChiedi(dock.NomeDaSito(a.Percorso))
		}
	}
	for _, a := range dock.SitiPronti {
		dockIconaSitoChiedi(dock.NomeDaSito(a.Percorso))
	}
	out["iconeSiti"] = dockIconeSiti()
	{
		var mie []string
		for _, a := range dockImp().MieApp {
			mie = append(mie, a.Percorso)
		}
		out["browser"] = dockBrowserPronti(mie)
		out["negozio"] = dockNegozioPronti(mie)
	}
	// D1-3: anche con il pannello Discord o Diretta fra quelli scelti (prima solo col widget Discord:
	// il quadrato non aveva mai il logo vero né "Discord non è installato"). Letture già in memoria.
	{
		imD := dockImp()
		serveDiscord := false
		for _, w := range imD.Widget {
			if w.Tipo == "discord" {
				serveDiscord = true
			}
		}
		bD, uffD := dockBarra(imD)
		for _, k := range dock.PannelliDi(bD, uffD) {
			if k == "discord" || k == "diretta" {
				serveDiscord = true
			}
		}
		if serveDiscord {
			out["discord"] = map[string]any{"c": discordInstallatoDati(), "icona": dockDiscordIcona()}
		}
	}
	out["daLiberare"] = daLiberareOra(dockImp().LivelloPulizia)
	nonMis := daLiberareNonMisurati(dockImp().LivelloPulizia)
	out["daLiberareMin"] = nonMis > 0
	out["daLiberareNonMis"] = nonMis
	out["minutiLivelli"] = dockMinutiLivelli()
	out["cpu"] = ls["cpu"]
	if tot, _ := ls["ramTotal"].(uint64); tot > 0 {
		used, _ := ls["ramUsed"].(uint64)
		out["ram"] = float64(used) * 100 / float64(tot)
	}
	out["discoLibero"] = ls["diskFree"]
	out["discoTotale"] = ls["diskTotal"]
	out["discoLettera"] = os.Getenv("SystemDrive") // il disco di Windows, quello che misura liveStats
	if g, ok := ls["gpu"].(map[string]interface{}); ok && g != nil {
		out["gpu"] = g["util"]
		out["gpuTemp"] = g["temp"]
	}
	ct, ven := dockTempCPU()
	dkCpuMu.Lock()
	motivo := dkHwMotivo
	dkCpuMu.Unlock()
	if ct <= 0 && motivo != "" && dockHwinfoAperto() {
		out["hwinfoMotivo"] = motivo // HWiNFO è aperto ma non dà la temperatura: l'isola dice perché
	}
	if ct > 0 {
		out["cpuTemp"] = ct
	} else if !tempCPUScelta() {
		out["cpuTempTocca"] = true // senza HWiNFO si legge dopo un tocco su "Temp. CPU"
	} else {
		// scelta ma ancora niente: o la prima lettura è in corso, o su questo PC Windows non dà
		// un sensore vero (solo la zona termica, che è una stima): allora l'isola lo dice
		ovMu.Lock()
		none, src, t := cpuTempProvato, hwCPUTempSrc, hwCPUTemp
		ovMu.Unlock()
		if none || (t > 0 && src == tempcpu.FonteZona) {
			out["cpuTempServe"] = true
		} else {
			out["cpuTempLegge"] = true
		}
	}
	if len(ven) > 0 {
		out["ventole"] = ven
	} else if dockHwMemOK() {
		out["ventoleFerme"] = true // HWiNFO legge, ma nessuna ventola gira (0 giri al minimo o nessun sensore)
	} else {
		out["hwinfoAperto"] = dockHwinfoAperto() // aperto ma senza "Shared Memory": l'isola dice cosa manca davvero
	}
	if dockPingServe() {
		out["ping"] = dockPing() // 1.1.1.1 solo se l'isola lo mostra (privacy: "quando l'isola mostra il ping")
	}
	gioco, _ := dkGiocoNome.Load().(string)
	out["gioco"] = gioco
	out["giocoChiave"] = chiaveProfilo(gioco) // la chiave di "Colore per gioco", come la salva Go
	if gioco != "" {
		// la stessa ora d'inizio di pausa e riepilogo (senza il tempo in sospensione); quella del
		// Dock solo se la partita non è ancora partita
		da := dkGiocoDa.Load()
		fz.mu.Lock()
		if p := fz.partita; p != nil && strings.EqualFold(p.Nome, gioco) {
			da = p.Inizio
		}
		fz.mu.Unlock()
		out["giocoDa"] = da
	}
	if f := dockFpsOra(); f > 0 {
		out["fps"] = f
	}
	b := boostInfo()
	g, _ := b["game"].(string)
	out["boost"] = b["on"] == true || g != "" // anche il Boost automatico acceso da un gioco
	// la carta Boost dell'isola dice cosa ha cambiato davvero, e se il Boost automatico è acceso
	out["boostStato"] = map[string]interface{}{"parti": boostCambiAttivi(), "chiusi": boostChiusi(), "auto": b["auto"] == true, "gioco": g, "batteria": b["battery"] == true, "sess": b["sess"]} // giro 9: riepilogo vero della sessione e minuti
	out["traduttore"] = traduceAccesa()
	dk.mu.Lock()
	out["tastoOK"] = nil // non si sa ancora: la pagina non scrive l'errore
	if dk.tastoNoto {
		out["tastoOK"] = dk.tastoOK // Ctrl+Alt+B registrato davvero (se no la pagina non lo promette)
	}
	dk.mu.Unlock()
	rec, cop := dockRecenti()
	out["recenti"] = rec
	out["libreria"] = dockLibreria()
	out["appTel"] = dockAppTel()
	dockCopertineManda(rec, cop)
	eco := dockEcoStato() // una lettura sola per giro (registro, file e JSON), tenuta 30 s
	out["studio"] = eco != nil && eco.Ha("studio")
	out["zip"] = eco != nil && eco.Ha("zip")
	out["pdf"] = eco != nil && eco.Ha("pdf")
	return out
}

var (
	dkEcoMu sync.Mutex
	dkEcoAt time.Time
	dkEcoSt *ecoagg.Stato
)

// dockEcoStato: le app di Tasso installate, rilette al massimo ogni 30 secondi (dockDati gira
// ogni secondo con l'isola aperta).
func dockEcoStato() *ecoagg.Stato {
	dkEcoMu.Lock()
	defer dkEcoMu.Unlock()
	if dkEcoAt.IsZero() || time.Since(dkEcoAt) >= 30*time.Second {
		_, dkEcoSt = ecoInstallato()
		dkEcoAt = time.Now()
	}
	return dkEcoSt
}

var (
	dkCopMu     sync.Mutex
	dkCopChiave string // le copertine già mandate alla pagina ("" = da rimandare)
)

// dockCopertineDaRimandare: pagina nuova o isola appena aperta: al prossimo giro le copertine
// dei giochi recenti si rimandano.
func dockCopertineDaRimandare() {
	dkCopMu.Lock()
	dkCopChiave = ""
	dkCopMu.Unlock()
}

// dockCopertineManda: le copertine (fino a ~120 KB l'una) vanno alla pagina solo quando la lista
// cambia o l'isola si apre, non a ogni secondo con i numeri.
func dockCopertineManda(rec []map[string]interface{}, cop map[string]string) {
	var b strings.Builder
	b.WriteString("v") // mai vuota: "" vuol dire "da rimandare"
	for _, g := range rec {
		id, _ := g["id"].(string)
		b.WriteString("\x00" + id)
	}
	chiavi := make([]string, 0, len(cop))
	for k := range cop {
		chiavi = append(chiavi, k)
	}
	sort.Strings(chiavi)
	for _, k := range chiavi {
		b.WriteString("\x00" + k + "\x00" + strconv.Itoa(len(cop[k])))
	}
	dkCopMu.Lock()
	manda := b.String() != dkCopChiave
	dkCopChiave = b.String()
	dkCopMu.Unlock()
	if manda {
		dockManda("copertineGiochi", cop)
	}
}

// ecoHa: il programma dell'ecosistema è installato.
func ecoHa(id string) bool {
	_, st := ecoInstallato()
	return st != nil && st.Ha(id)
}

// dockNascostaOra: l'isola non si vede (nascosta o spenta).
func dockNascostaOra() bool {
	dk.mu.Lock()
	defer dk.mu.Unlock()
	return dk.stato == dkNascosto || dk.stato == ""
}

// dockGuarda: il Dock è aperto (la scheda video si legge anche per lui, vedi gpuWatched).
func dockGuarda() bool {
	dk.mu.Lock()
	defer dk.mu.Unlock()
	return dk.stato == dkAperto
}

var (
	dkToccoMu sync.Mutex
	dkTocchi  = map[string]time.Time{}
)

// dkDoppioTocco: la stessa azione (chiave) è già arrivata meno di "entro" fa. Se no la segna.
func dkDoppioTocco(chiave string, entro time.Duration) bool {
	dkToccoMu.Lock()
	defer dkToccoMu.Unlock()
	now := time.Now()
	for k, t := range dkTocchi {
		if now.Sub(t) > 10*time.Second {
			delete(dkTocchi, k)
		}
	}
	if t, ok := dkTocchi[chiave]; ok && now.Sub(t) < entro {
		return true
	}
	dkTocchi[chiave] = now
	return false
}

// dockMessaggio: un messaggio (in italiano, si traduce qui) per chi ha toccato qualcosa nell'isola.
// Con l'isola aperta lo scrive l'isola. Chiusa (il gioco è partito, si è aperta una finestra per
// scegliere) nella finestrella del filo non si leggerebbe e coprirebbe l'isola (gra331-04): va in un
// avviso di Windows. Senza icona vicino all'orologio, lo riceve l'isola come prima.
func dockMessaggio(it string) {
	t := trGo(it)
	if dockGuarda() || !trayAvvisoTesto("Tasso Island", t) {
		dockManda("messaggio", t)
	}
}

// dockApertaApposta: l'isola è aperta per scelta (clic, Ctrl+Alt+B, o un clic dentro dopo averla
// aperta col mouse). Aperta solo passandoci sopra no: il mouse che passa non è una richiesta.
func dockApertaApposta() bool {
	dk.mu.Lock()
	defer dk.mu.Unlock()
	return dk.stato == dkAperto && dk.fisso
}

// dockTempCPU: temperatura del processore e ventole. HWiNFO (memoria condivisa) ogni 2 secondi,
// altrimenti l'ultima lettura di Tasso (LibreHardwareMonitor, OpenHardwareMonitor) se recente.
func dockTempCPU() (float64, []tempcpu.Ventola) {
	dkCpuMu.Lock()
	defer dkCpuMu.Unlock()
	if time.Since(dkCpuAt) >= 2*time.Second {
		dkCpuAt = time.Now()
		dkCpuT, dkVentole, dkHwMem, dkCpuDa, dkHwMotivo = -1, nil, false, time.Time{}, ""
		if b, ok := leggiMemoriaHWiNFO(); ok {
			ricordaHwinfoAcceso() // 3.3.2: HWiNFO acceso: ne ricordo il percorso (in sottofondo, al massimo ogni 10 min)
			l, err := tempcpu.LeggiHWiNFO(b, time.Now())
			if err == nil {
				dkCpuT = l.Gradi
			}
			dkHwMotivo = tempcpu.MotivoHWiNFO(err)
			// "Shared Memory" accesa e aggiornata: senza ventole vuol dire ferme (0 giri) o senza sensore
			dkHwMem = err == nil || errors.Is(err, tempcpu.ErrNessuna)
			dkVentole = tempcpu.VentoleHWiNFO(b, time.Now())
		}
		if dkCpuT <= 0 {
			ovMu.Lock()
			t, src, at := hwCPUTemp, hwCPUTempSrc, ovCPUTempAt
			ovMu.Unlock()
			if t > 0 && time.Since(at) < 75*time.Second && src != tempcpu.FonteZona { // come hwWatch: la lettura arriva ogni 60 s più il tempo di PowerShell
				dkCpuT, dkCpuDa = t, at
			}
		}
	}
	return dkCpuT, dkVentole
}

// dockTempCPUDa: quando è stata letta l'ultima temperatura del processore data da dockTempCPU se
// viene da una lettura lenta (una volta al minuto); zero se è di HWiNFO (fresca ogni 2 s).
func dockTempCPUDa() time.Time {
	dkCpuMu.Lock()
	defer dkCpuMu.Unlock()
	return dkCpuDa
}

// dockHwMemOK: l'ultima lettura di dockTempCPU ha trovato la memoria di HWiNFO viva
func dockHwMemOK() bool {
	dkCpuMu.Lock()
	defer dkCpuMu.Unlock()
	return dkHwMem
}

// dockPing: un ping ogni 3 secondi (in un filo a parte) solo con la barra aperta.
// dockPingServe: il ping verso internet serve all'isola aperta? Sì con l'interruttore "Ping verso
// internet" acceso, o se fra i pannelli c'è una tessera che lo mostra (Salute, Sistema, o un
// pannello tuo con "stato"/"statoUfficio").
func dockPingServe() bool {
	im := dockImp()
	if im.Fa("ping") {
		return true
	}
	b, ufficio := dockBarra(im)
	for _, k := range dock.PannelliDi(b, ufficio) {
		if k == "partita" || k == "sistema" {
			return true
		}
	}
	pz := dock.PezziDi(b, ufficio)
	return pz["stato"] || pz["statoUfficio"]
}

func dockPing() float64 { return dockPingOgni(3 * time.Second) }

// dkPingEntro (P31): per quanto vale l'ultimo ping buono (con dkPingMu preso). 15 s come prima;
// di più quando il ping si chiede di rado (isola chiusa senza gioco: ogni 15 s, a batteria 30 s).
var dkPingEntro = 15 * time.Second

// dockPingOgni (P31): come dockPing, ma un ping nuovo al massimo ogni "ogni".
func dockPingOgni(ogni time.Duration) float64 {
	dkPingMu.Lock()
	defer dkPingMu.Unlock()
	dkPingEntro = 15 * time.Second
	if e := 2*ogni + 3*time.Second; e > dkPingEntro {
		dkPingEntro = e
	}
	if !dkPingVa && time.Since(dkPingAt) >= ogni {
		dkPingVa = true
		go func() {
			defer guard("dock:ping")
			// 3.3.3: se icmpEcho va in errore grave (panic) dkPingVa torna false lo stesso, se no il
			// ping dell'isola non ripartiva più fino alla chiusura di Tasso
			fatto := false
			defer func() {
				if !fatto {
					dkPingMu.Lock()
					dkPingAt, dkPingVa = time.Now(), false
					dkPingMu.Unlock()
				}
			}()
			v := icmpEcho(net.IPv4(1, 1, 1, 1), 1500*time.Millisecond)
			dkPingMu.Lock()
			dkPingAt, dkPingVa = time.Now(), false
			fatto = true
			dkPingTieni(v, dkPingAt)
			dkPingMu.Unlock()
		}()
	}
	return dkPingValore(time.Now())
}

// dkPingTieni: 3.3.1 (gra331-25) un ping perso non cancella il numero: si tiene l'ultimo valore
// buono per 15 s, così l'isola chiusa non si accorcia e si riallarga sopra il gioco. Con dkPingMu preso.
func dkPingTieni(v float64, ora time.Time) {
	if v >= 0 {
		dkPing, dkPingOK = v, ora
	}
}

// dkPingValore: il ping da mostrare (-1 = nessuna risposta buona negli ultimi 15 s). Con dkPingMu preso.
func dkPingValore(ora time.Time) float64 {
	if dkPingOK.IsZero() || ora.Sub(dkPingOK) > dkPingEntro {
		return -1
	}
	return dkPing
}

// traduceAccesa: la traduzione dei giochi è accesa.
func traduceAccesa() bool { return traduce.Accesa() }

// dockRecenti: gli ultimi giochi aperti (dalla libreria di Tasso, tutti i negozi), al massimo 6.
// dockRecenti: i giochi recenti per l'isola, e a parte le loro copertine (id -> immagine) che
// dockCopertineManda manda solo quando servono.
func dockRecenti() ([]map[string]interface{}, map[string]string) {
	libMu.Lock()
	var list []gameEntry
	for _, g := range library {
		if !g.Hidden && g.Played > 0 {
			list = append(list, g)
		}
	}
	libMu.Unlock()
	sort.Slice(list, func(i, j int) bool { return list[i].Played > list[j].Played })
	if len(list) > 6 {
		list = list[:6]
	}
	out := make([]map[string]interface{}, 0, len(list))
	cop := map[string]string{}
	for _, g := range list {
		if èSoloIcona(g) {
			// niente copertina vera (Riot, Xbox, giochi aggiunti a mano): l'icona del gioco, nitida,
			// e l'isola ci fa la copertina (icona grande sfocata dietro e l'icona davanti)
			if ic := dockIconaGioco(g); ic != "" {
				cop["ico:"+g.ID] = ic
			}
		} else if c := dockCopertinaGioco(g); c != "" {
			cop[g.ID] = c // larga e leggera, fatta da Go (dock_copertine.go)
		} else if strings.HasPrefix(g.Img, "data:") && len(g.Img) < 120000 {
			cop[g.ID] = g.Img // intanto quella già sul PC, se è piccola
		}
		out = append(out, map[string]interface{}{"id": g.ID, "nome": g.Name, "negozio": g.Store, "giocato": g.Played})
	}
	// le copertine dei giochi gratis di adesso (pannello Giochi)
	fzNegMu.Lock()
	var gl []giocoNegozio
	for _, o := range fzGratis {
		gl = append(gl, giocoNegozio{ID: o.ID})
	}
	fzNegMu.Unlock()
	if !officeMode() && dockImp().Fa("gratis") {
		gl = append(gl, offerteIsola()...) // e quelle delle offerte (stesso pannello), solo se le hai accese
	}
	for k, v := range copertineGratisIsola(gl) {
		cop[k] = v
	}
	return out, cop
}

// dockLibreriaNegozio: i giochi di un negozio (Steam, Epic, Riot) per la piccola libreria
// dell'isola: prima quelli giocati di recente, poi gli altri in ordine di nome. Le copertine pronte
// arrivano subito; quelle che mancano si preparano in un filo a parte e l'isola le richiede dopo
// qualche secondo (cop parziale = "ancora in arrivo").
func dockLibreriaNegozio(negozio string) map[string]interface{} {
	if negozio != "Steam" && negozio != "Epic" && negozio != "Riot" {
		return map[string]interface{}{"lista": []interface{}{}}
	}
	libMu.Lock()
	var list []gameEntry
	for _, g := range library {
		if !g.Hidden && g.Store == negozio {
			list = append(list, g)
		}
	}
	libMu.Unlock()
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Played != list[j].Played {
			return list[i].Played > list[j].Played
		}
		return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
	})
	tot := len(list)
	if len(list) > 30 { // la libreria piccola: gli altri sono in Tasso, pagina Giochi
		list = list[:30]
	}
	out := make([]map[string]interface{}, 0, len(list))
	cop := map[string]string{}
	mancano := 0
	for _, g := range list {
		if èSoloIcona(g) {
			if ic := dockIconaGioco(g); ic != "" {
				cop["ico:"+g.ID] = ic
			}
		} else if c := dockCopertinaGioco(g); c != "" {
			cop[g.ID] = c
		} else {
			mancano++
		}
		out = append(out, map[string]interface{}{"id": g.ID, "nome": g.Name, "giocato": g.Played, "byte": g.Size})
	}
	return map[string]interface{}{"lista": out, "tot": tot, "cop": cop, "mancano": mancano}
}

// èSoloIcona: l'immagine del gioco è un'icona o un logo quadrato, non una copertina (stirata
// verrebbe sgranata): Riot dà il suo .ico, Xbox il logo del pacchetto.
func èSoloIcona(g gameEntry) bool {
	return g.Img == "" || strings.HasPrefix(g.Img, "data:image/x-icon") || strings.HasPrefix(g.Img, "data:image/vnd.microsoft.icon") || g.Store == "Riot" || g.Store == "Xbox"
}

var (
	dkIcoGMu sync.Mutex
	dkIcoGDa = time.Now()
	dkIcoG   = map[string]string{} // id del gioco -> icona PNG 128 (anche "" = non trovata)
)

// dockIconaGioco: l'icona vera del gioco a 128 pixel, letta una volta sola per gioco.
func dockIconaGioco(g gameEntry) string {
	dkIcoGMu.Lock()
	v, ok := dkIcoG[g.ID]
	dkIcoGMu.Unlock()
	if ok {
		return v
	}
	var fonti []string
	if strings.HasPrefix(g.ID, "riot:") {
		pid := strings.TrimPrefix(g.ID, "riot:")
		if pid != "" && !strings.ContainsAny(pid, `\/.:`) {
			fonti = append(fonti, filepath.Join(os.Getenv("ProgramData"), "Riot Games", "Metadata", pid+".live", pid+".live.ico"))
		}
	}
	if g.Icon != "" && !strings.HasPrefix(g.Icon, "dir:") {
		fonti = append(fonti, g.Icon)
	}
	if g.exe != "" && !strings.HasPrefix(g.ID, "riot:") { // per Riot l'exe è il Riot Client, non il gioco
		fonti = append(fonti, g.exe)
	}
	if g.Store == "Xbox" && strings.HasPrefix(g.Img, "data:image/png") && len(g.Img) < 120000 {
		fonti = nil
		v = g.Img // il logo del pacchetto è già un'icona quadrata
	}
	for _, p := range fonti {
		if fileExists(p) {
			if v = estraiIcona(p, 0, 128); v != "" && len(v) < 120000 {
				break
			}
			v = ""
		}
	}
	if v != "" || time.Since(dkIcoGDa) > 3*time.Minute { // 3.3.5: appena acceso il PC un disco può non essere pronto: si riprova
		dkIcoGMu.Lock()
		dkIcoG[g.ID] = v
		dkIcoGMu.Unlock()
	}
	return v
}

// dockLibreria: quanti giochi installati per negozio (Steam, Epic, Riot...) e quanto pesano, dalla
// libreria di Tasso (la stessa della pagina Giochi). steam = Steam è installato su questo PC.
func dockLibreria() map[string]interface{} {
	libMu.Lock()
	n := map[string]int{}
	pesa := map[string]int64{}
	ignoti := map[string]int{} // giochi di cui non si sa il peso: l'isola scrive "almeno X GB"
	tot := 0
	for _, g := range library {
		if g.Hidden {
			continue
		}
		n[g.Store]++
		pesa[g.Store] += g.Size
		if g.Size <= 0 {
			ignoti[g.Store]++
		}
		tot++
	}
	libMu.Unlock()
	negozi := make([]map[string]interface{}, 0, len(n))
	for k, v := range n {
		negozi = append(negozi, map[string]interface{}{"nome": k, "n": v, "byte": pesa[k], "ignoti": ignoti[k]})
	}
	sort.Slice(negozi, func(i, j int) bool {
		a, b := negozi[i]["n"].(int), negozi[j]["n"].(int)
		if a != b {
			return a > b
		}
		return negozi[i]["nome"].(string) < negozi[j]["nome"].(string)
	})
	// i programmi dei negozi installati: si aprono con un tocco dal pannello Giochi
	dkAppNegoziMu.Lock()
	if dkAppNegozi == nil || time.Since(dkAppNegoziT) > time.Minute { // si guarda al massimo una volta al minuto
		dkAppNegozi = map[string]bool{"Steam": steamExe() != "", "Epic": epicInstallato(), "Riot": riotClient() != ""}
		dkAppNegoziT = time.Now()
	}
	app := dkAppNegozi
	dkAppNegoziMu.Unlock()
	dockLoghiNegozi()
	return map[string]interface{}{"tot": tot, "negozi": negozi, "app": app}
}

// dockAppTel: WhatsApp e Collegamento al telefono sono installati? Con le chiavi del loro logo vero
// (che arriva alla pagina una volta sola). Si guarda al massimo una volta al minuto.
var (
	dkAppTelMu sync.Mutex
	dkAppTel   map[string]interface{}
	dkAppTelT  time.Time
)

func dockAppTel() map[string]interface{} {
	dkAppTelMu.Lock()
	defer dkAppTelMu.Unlock()
	if dkAppTel != nil && time.Since(dkAppTelT) < time.Minute {
		return dkAppTel
	}
	out := map[string]interface{}{}
	for _, id := range []string{"whatsapp", "telefono"} {
		if _, aumid, appID := dockNegozioTrova(id); aumid != "" {
			out[id] = map[string]interface{}{"loghi": dockChiaviLogo(appID, aumid)}
		}
	}
	dkAppTel, dkAppTelT = out, time.Now()
	return out
}

// dockLoghiNegozi: le icone vere di Steam, Epic Games e Riot Client, prese dai loro programmi sul PC
// (niente internet). Arrivano alla pagina una volta sola, come i loghi delle app ("negozio:Steam"...).
var (
	dkLoghiNegoziT time.Time
	dkAppNegoziMu  sync.Mutex
	dkAppNegozi    map[string]bool
	dkAppNegoziT   time.Time
)

func dockLoghiNegozi() {
	dkLogoMu.Lock()
	presto := time.Since(dkLoghiNegoziT) < 10*time.Minute
	if !presto {
		dkLoghiNegoziT = time.Now()
	}
	dkLogoMu.Unlock()
	if presto {
		return
	}
	go func() {
		defer guard("dock:loghiNegozi")
		exe := map[string]string{"Steam": steamExe(), "Epic": epicExe(), "Riot": riotClient()}
		for k, p := range exe {
			if p == "" || !fileExists(p) {
				continue
			}
			if ic := estraiIcona(p, 0, 128); ic != "" {
				dockLogoMetti("negozio:"+k, ic)
			}
		}
	}()
}

// ------------------------------------------------------------------ musica

var (
	dkMusMu   sync.Mutex
	dkMusAt   time.Time
	dkMusOut  map[string]interface{}
	dkTitoli  []string
	dkTitoliB = windows.NewCallback(func(h, lp uintptr) uintptr {
		if v, _, _ := dkIsVisible.Call(h); v == 0 {
			return 1
		}
		n, _, _ := dkGetWindowTextLen.Call(h)
		if n == 0 || n > 400 {
			return 1
		}
		b := make([]uint16, n+1)
		dkGetWindowText.Call(h, uintptr(unsafe.Pointer(&b[0])), n+1)
		t := windows.UTF16ToString(b)
		pid := dkPid(h)
		dkTitoli = append(dkTitoli, strings.ToLower(filepath.Base(processPath(pid)))+"\x00"+t)
		return 1
	})
	dkIsVisible        = dkUser32.NewProc("IsWindowVisible")
	dkGetWindowTextLen = dkUser32.NewProc("GetWindowTextLengthW")
	dkGetWindowText    = dkUser32.NewProc("GetWindowTextW")
	dkEnumWindows      = dkUser32.NewProc("EnumWindows")
)

// dockMusica: cosa suona (dal titolo della finestra di Spotify o della scheda di YouTube), ogni 3 secondi.
func dockMusica() map[string]interface{} {
	if m, ok := dockMusicaSmtc(); ok {
		return m
	}
	dkMusMu.Lock()
	defer dkMusMu.Unlock()
	if time.Since(dkMusAt) < 3*time.Second && dkMusOut != nil {
		return dkMusOut
	}
	dkMusAt = time.Now()
	dkTitoli = nil
	dkEnumWindows.Call(dkTitoliB, 0)
	titoli := dkTitoli
	dkTitoli = nil
	out := map[string]interface{}{"titolo": "", "artista": "", "da": ""}
	for _, x := range titoli {
		exe, t, _ := strings.Cut(x, "\x00")
		switch {
		case exe == "spotify.exe" && strings.Contains(t, " - "):
			a, s, _ := strings.Cut(t, " - ")
			out["artista"], out["titolo"], out["da"] = a, s, "Spotify"
		case strings.Contains(t, " - YouTube Music"):
			out["titolo"], out["da"] = strings.TrimSpace(t[:strings.Index(t, " - YouTube Music")]), "YouTube Music"
		case strings.Contains(t, " - YouTube") && out["titolo"] == "":
			out["titolo"], out["da"] = strings.TrimSpace(t[:strings.Index(t, " - YouTube")]), "YouTube"
		}
		if out["da"] == "Spotify" {
			break
		}
	}
	// 3.3.2: niente musica dai titoli: Netflix e gli altri aperti in una finestra visibile
	if out["titolo"] == "" {
		if f, n := dock.FilmDalleFinestre("", "", "", "", dockFinestreFilm()); f != "" {
			out = dockFilmSoloFinestra(f, n)
		}
	}
	dkMusOut = out
	return out
}

// dockTastoMusica: i tasti multimediali di Windows (vanno a Spotify, al browser e agli altri lettori).
func dockTastoMusica(cosa string) {
	vk := map[string]uintptr{"play": 0xB3, "avanti": 0xB0, "indietro": 0xB1}[cosa]
	if vk == 0 {
		return
	}
	dkKeybdEvent.Call(vk, 0, 0x1, 0)     // KEYEVENTF_EXTENDEDKEY
	dkKeybdEvent.Call(vk, 0, 0x1|0x2, 0) // + KEYEVENTF_KEYUP
	dkMusMu.Lock()
	dkMusAt = time.Time{} // il titolo cambia: lo rileggo subito
	dkMusMu.Unlock()
}

// ------------------------------------------------------------------ pulsanti

// dockAzione: i pulsanti del Dock. Risposta "ok" o un messaggio da mostrare (in italiano: la
// pagina lo traduce).
// dkScegliAperta: la finestra per scegliere un programma o una cartella è aperta (una alla volta).
var dkScegliAperta atomic.Bool

// boostParti: cosa ha cambiato davvero il Boost, in breve, per il messaggio dell'isola (dai messaggi
// di boostOnOK: solo quello che è successo). Vuoto = non c'era niente da cambiare.
func boostParti(msgs []string) []string {
	var p []string
	for _, m := range msgs {
		switch {
		case strings.HasPrefix(m, "Modalità Gaming accesa"): // boost.go: "Modalità Gaming accesa: notifiche in pausa."
			p = append(p, "modalità Gaming accesa, notifiche in pausa")
		case strings.HasPrefix(m, "Accese le regolazioni"):
			p = append(p, "regolazioni per giocare")
		case strings.HasPrefix(m, "Chiusi in background:"):
			p = append(p, "programmi in sottofondo chiusi")
		case strings.HasPrefix(m, "Non sono riuscito"):
			p = append(p, "modalità Gaming non riuscita")
		case strings.HasPrefix(m, "Sei a batteria"): // boost.go: a batteria la modalità Gaming non si mette
			p = append(p, "A batteria: lascio il risparmio energetico")
		// 3.3.2 (boost_piu.go): stesse frasi corte di boostCambiAttivi
		case strings.HasPrefix(m, "Programmi in sottofondo con priorità più bassa:"):
			p = append(p, "Programmi in sottofondo con priorità più bassa")
		case strings.HasPrefix(m, "Indicizzazione della ricerca di Windows in pausa"):
			p = append(p, "Indicizzazione della ricerca in pausa")
		}
	}
	return p
}

func dockAzione(nome, arg string) string {
	switch nome {
	case "app":
		switch arg {
		case "gaming", "ufficio":
			look := "gioco"
			if arg == "ufficio" {
				look = "ufficio"
			}
			if !modalitaPermessa(look) {
				return trGo(msgModalitaFissa)
			}
			dockApriTasso(look, "")
			return "ok"
		case "zip", "pdf", "studio":
			if !ecoHa(arg) {
				if arg == "studio" {
					return "Le clip arrivano con Tasso Studio: installalo con l'installatore di Tasso."
				}
				return "Questo programma non è installato."
			}
			return ecoApri(arg)
		}
	case "mia":
		if dkDoppioTocco("mia:"+arg, 1500*time.Millisecond) {
			return "ok" // doppio clic: Gmail non si apre in due schede (gra331-21)
		}
		return dockApriMia(arg)
	case "aggiungiApp", "aggiungiCartella", "aggiungiFile":
		// la finestra per scegliere può restare aperta minuti: in un filo a parte, così gli altri
		// tasti dell'isola non restano in coda dietro di lei. Il risultato arriva come messaggio
		// (e la lista nuova con "imp").
		if !dkScegliAperta.CompareAndSwap(false, true) {
			return "ok" // la finestra per scegliere è già aperta
		}
		go func() {
			defer guard("dock:aggiungi")
			defer dkScegliAperta.Store(false)
			r := ""
			switch nome {
			case "aggiungiApp":
				r = dockAggiungiApp()
			case "aggiungiFile":
				r = dockAggiungiFile()
			default:
				r = dockAggiungiCartella()
			}
			if r != "" && r != "ok" && r != "no" {
				// l'isola si è chiusa per lasciar vedere la finestra per scegliere: il messaggio va in
				// un avviso di Windows, se no nella finestrella del filo non si leggerebbe
				dockMessaggio(r)
			}
		}()
		return "ok"
	case "aggiungiSito":
		return dockAggiungiSito(arg)
	case "tempCpu":
		return accendiTempCPU()
	case "boost":
		r, _ := dockBoostCambia()
		return r
	case "modo":
		// la modalità del PC (modi_pc.go): gli stessi controlli della finestra e del menu dell'icona
		return modoCambia(arg, nil)
	case "traduttore":
		on := !traduceAccesa()
		if _, perche := traduce.Accendi(on); perche != "" {
			return perche
		}
		return "ok"
	case "foto":
		return dockFoto()
	case "fotoCartella":
		return dockApriFoto()
	case "clip":
		if ecoHa("studio") {
			return ecoApri("studio")
		}
		return "Le clip arrivano con Tasso Studio: installalo con l'installatore di Tasso."
	case "boostGioca":
		// "Boost e gioca" dalla libreria dell'isola: prima il Boost (se non è già acceso), poi il gioco.
		// L'isola mostra i passi veri man mano che finiscono: niente attesa finta.
		if officeMode() {
			return "In modalità Ufficio il Boost è spento."
		}
		if m := boostProvaBlocca(); m != "" { // giro 10 (G10-04): Test Boost in corso
			return m
		}
		id := arg
		return async("boostgioca", func() {
			passi := []map[string]interface{}{}
			manda := func(fine bool, errore string) {
				dockManda("boostGioca", map[string]interface{}{"passi": passi, "fine": fine, "errore": errore})
			}
			// errore interno: async lo dice solo alla finestra (onBgError); anche l'isola deve
			// smettere di girare "Preparo il PC…" e rimettere i tasti. Poi async fa il resto.
			defer func() {
				if r := recover(); r != nil {
					manda(true, trGo("Qualcosa è andato storto. Riprova; se succede ancora, riavvia Tasso."))
					panic(r)
				}
			}()
			if on, _ := boostInfo()["on"].(bool); on {
				passi = append(passi, map[string]interface{}{"k": "gia", "ok": true})
			} else {
				msgs, ok := boostOnOK()
				emit("onBoost", map[string]interface{}{"msgs": msgs, "state": boostInfo()})
				switch {
				case ok && len(boostParti(msgs)) > 0:
					for _, p := range boostParti(msgs) {
						passi = append(passi, map[string]interface{}{"k": "parte", "t": p, "ok": p != "modalità Gaming non riuscita" && p != "A batteria: lascio il risparmio energetico"})
					}
				case ok:
					passi = append(passi, map[string]interface{}{"k": "pronto", "ok": true})
				case len(msgs) > 0:
					passi = append(passi, map[string]interface{}{"k": "no", "t": trGo(msgs[0]), "ok": false})
				}
			}
			manda(false, "")
			if r := launchGame(id); r != "ok" {
				manda(true, trGo(r))
				return
			}
			passi = append(passi, map[string]interface{}{"k": "gioco", "ok": true})
			manda(true, "")
		})
	case "gioco":
		if dkDoppioTocco("gioco:"+arg, 3*time.Second) {
			return "ok" // Steam e Riot ci mettono qualche secondo: un secondo tocco non lo riavvia (sw331-05)
		}
		// "Non riesco ad avviare Gioco A." ha dentro il nome: l'isola non la sa tradurre intera, Go sì (a pezzi)
		if r := launchGame(arg); r != "ok" {
			return trGo(r)
		}
		return "ok"
	case "giochi":
		dockApriTasso("gioco", "games")
		return "ok"
	case "musica":
		dockTastoMusica(arg)
		return "ok"
	case "pulisci":
		return dockPulisci() // parte subito, l'isola mostra l'avanzamento
	case "paginaPulizia":
		dockApriTasso("", "clean")
		return "ok"
	case "fermaPulizia":
		if isRunning() {
			cancelReq.Store(true)
			cancelRun()
		}
		return "ok"
	case "ottimizza":
		// Ottimizza tutto è una pagina di Tasso (misura, sistema, mostra la differenza): l'isola la apre
		dockApriTasso("gioco", "opt")
		return "ok"
	case "impostazioni":
		dockApriTasso("", "isola")
		return "ok"
	case "tasso":
		dockApriTasso("", "")
		return "ok"
	case "nascondi":
		prima := dockImp()
		im, salvato := dockSalvaEsito(func(im *dock.Impostazioni) { im.Nascosta = true })
		dockDopoCambio(prima, im)
		avv := "L'isola è nascosta. La riapri dal menu dell'icona vicino all'orologio o dalla pagina Tasso Island di Tasso."
		if dockTastoOK() {
			avv = "L'isola è nascosta. La riapri con Ctrl+Alt+B, dal menu dell'icona vicino all'orologio o dalla pagina Tasso Island di Tasso."
		}
		if salvato {
			trayAvviso("Tasso Island", avv, false)
		} else {
			// correzioni-4 (Caccia-4 ⚪): l'isola si nasconde e la sua risposta non si vede: "non salvato" va
			// anche nell'avviso vicino all'orologio (frasi che ci sono già)
			trayAvvisoTesto("Tasso Island", trGo(avv)+" "+trGo(msgSalvaImpossibile))
		}
		// correzioni-3 (BUG-C3-03): con il disco pieno lo dice (fin331-15), come setDock
		return salvatoOk(salvato)
	case "stile":
		if arg != "pallino" && arg != "filo" {
			return "no"
		}
		prima := dockImp()
		im, salvato := dockSalvaEsito(func(im *dock.Impostazioni) { im.Stile = arg })
		dockDopoCambio(prima, im)
		if arg == "pallino" {
			go dockChiudi()
		}
		return salvatoOk(salvato) // correzioni-3 (BUG-C3-03)
	case "concentrazione":
		prima := dockImp()
		im, salvato := dockSalvaEsito(func(im *dock.Impostazioni) { im.Concentrazione = arg == "on" })
		dockDopoCambio(prima, im)
		return salvatoOk(salvato) // correzioni-3 (BUG-C3-03)
	case "trasparenza":
		v, err := strconv.Atoi(arg)
		if err != nil {
			return "no"
		}
		uff := officeMode() // prima di dockSalva: dentro c'è già setMu (non rientrante)
		_, salvato := dockSalvaEsito(func(im *dock.Impostazioni) {
			if uff {
				im.Ufficio.Trasparenza = v
			} else {
				im.Gaming.Trasparenza = v
			}
		})
		emitRaw("onDock", dockInfo()) // le Impostazioni di Tasso si aggiornano subito
		return salvatoOk(salvato)     // correzioni-3 (BUG-C3-03)
	case "fissa":
		dk.mu.Lock()
		dk.fisso = arg == "on"
		dk.mu.Unlock()
		// stessa regola di dockApri: in Ufficio e anche in Gaming quando non c'è un gioco aperto
		if gioco, _ := dkGiocoNome.Load().(string); arg == "on" && gamePid.Load() == 0 && gioco == "" {
			dockTastiera(true) // un clic dentro l'isola aperta passandoci sopra: ora è voluta, Esc la chiude
		}
		return "ok"
	case "pomodoro":
		return dockPomodoro(arg)
	case "promemoria":
		return dockPromemoriaAggiungi(arg)
	case "togliPromemoria":
		return dockPromemoriaTogli(arg)
	case "appunto":
		return dockAppuntiRimetti(arg)
	case "cattura":
		openURL("ms-screenclip:") // la cattura di una zona di Windows: finisce negli appunti
		return "ok"
	case "calcolatrice":
		openURL("calculator:")
		return "ok"
	case "apriApp":
		// WhatsApp o Collegamento al telefono (app del Microsoft Store), solo se installate
		_, aumid, _ := dockNegozioTrova(arg)
		if aumid == "" {
			return "Non è installato su questo PC."
		}
		openURL(`shell:appsfolder\` + aumid)
		return "ok"
	case "negozio":
		// la libreria di Steam, di Epic Games o il Riot Client, solo se installati (altrimenti Windows
		// chiederebbe con cosa aprire l'indirizzo)
		switch arg {
		case "Steam":
			if steamExe() != "" {
				openURL("steam://open/games")
				return "ok"
			}
		case "Epic":
			if epicInstallato() {
				openURL("com.epicgames.launcher://apps")
				return "ok"
			}
		case "Riot":
			if c := riotClient(); c != "" {
				if openUser(c, " ") {
					return "ok"
				}
				return "Non riesco ad aprire Riot Client."
			}
		}
		return "Non è installato su questo PC."
	case "gamedvr":
		// GameDVR_Enabled = 0 (spento da Tasso col comando Gaming o da un altro programma): le
		// Impostazioni di Windows non lo rimettono, quindi lo rimetto io prima di aprirle
		setMu.Lock()
		_, diTasso := settings.GamingPrev["gamedvr"]
		setMu.Unlock()
		if g, ok := regDword(registry.CURRENT_USER, `System\GameConfigStore`, "GameDVR_Enabled"); diTasso || (ok && g == 0) {
			gamingSet("gamedvr", false) // com'era prima di Tasso
			if g, ok := regDword(registry.CURRENT_USER, `System\GameConfigStore`, "GameDVR_Enabled"); ok && g == 0 {
				_ = setDword(registry.CURRENT_USER, `System\GameConfigStore`, "GameDVR_Enabled", 1)
			}
		}
		if !dockClipPronta() || dockClipBatteriaNo() {
			openURL("ms-settings:gaming-gamedvr") // per accendere la registrazione (anche a batteria)
		}
		return "ok"
	case "copia":
		if arg == "" || len(arg) > 64<<10 {
			return "no"
		}
		if err := scriviAppuntiTesto(arg); err != nil {
			return "Non riesco a scrivere negli appunti."
		}
		return "ok"
	case "clip30":
		if officeMode() {
			return "no"
		}
		go dockClip()
		return "ok"
	case "catture":
		return dockApriCatture()
	case "offerta":
		return dockApriOfferta(arg)
	case "volume":
		return dockVolume(arg)
	case "uscita":
		return dockScegliUscita(arg)
	case "discord":
		// solo aprire Discord: la diretta la fa partire la persona dentro Discord (Tasso non la tocca)
		if !discordInstallato() {
			return "Discord non è installato su questo PC."
		}
		openURL("discord://-/")
		return "ok"
	case "aggiungiNegozio":
		nome, aumid, _ := dockNegozioTrova(arg) // solo le app conosciute: la pagina non manda percorsi
		if aumid == "" {
			return "Questa app non è installata."
		}
		return dockAggiungiMia(dock.MiaApp{Nome: nome, Percorso: "negozio:" + arg})
	case "aggiungiBrowser":
		nome, p := dockBrowserTrova(arg) // solo i browser conosciuti, cercati da Tasso: la pagina non manda percorsi
		if p == "" {
			return "Questo programma non è installato."
		}
		return dockAggiungiMia(dock.MiaApp{Nome: nome, Percorso: p})
	case "permessoAvvisi":
		openURL("ms-settings:privacy-notifications")
		return "ok"
	}
	return "no"
}

// dockApriTasso: porta davanti la finestra di Tasso, nella modalità e nella pagina chieste ("" = come sono).
func dockApriTasso(look, pagina string) {
	// 3.3.1 (sw331-06): se cambia la modalità (Gaming <-> Ufficio), prima la pagina cambia mentre è
	// ancora dietro o ridotta a icona, e solo dopo la finestra viene davanti: niente lampo della
	// modalità vecchia. Da nascosta la pagina salta la dissolvenza (startViewTransition) e cambia subito.
	if (look == "ufficio" || look == "gioco") && (look == "ufficio") != officeMode() {
		emit("onDockApri", map[string]interface{}{"look": look, "pagina": pagina})
		go func() {
			defer guard("dock:apriTasso")
			time.Sleep(350 * time.Millisecond)
			trayApri()
		}()
		go dockChiudi()
		return
	}
	trayApri()
	if look != "" || pagina != "" {
		go func() {
			defer guard("dock:apriTasso")
			time.Sleep(300 * time.Millisecond)
			emit("onDockApri", map[string]interface{}{"look": look, "pagina": pagina})
		}()
	}
	go dockChiudi()
}

// ------------------------------------------------------------------ FPS dal vivo (PresentMon)

var (
	dkFpsMu    sync.Mutex
	dkFpsStop  context.CancelFunc
	dkFpsPid   uint32
	dkFpsVal   float64
	dkFpsAt    time.Time
	dkFpsAvvio time.Time
	dkFpsGen   uint64 // numero del lettore: uno fermato non tocca quello nuovo dello stesso gioco
	// G2-N7: PresentMon che esce da solo entro 10 s (niente permessi, antivirus, sessione rifiutata).
	// Dopo 3 volte di fila con lo stesso gioco si riprova solo dopo 5 minuti (o con un gioco diverso):
	// prima ripartiva ogni 5 secondi per tutta la partita.
	dkFpsFalliti   int
	dkFpsPausaFino time.Time
	dkFpsPausaPid  uint32
)

// dockFpsOra: gli FPS del gioco davanti nell'ultimo secondo (0 = non si sa).
func dockFpsOra() float64 {
	dkFpsMu.Lock()
	defer dkFpsMu.Unlock()
	if time.Since(dkFpsAt) > 3*time.Second {
		return 0
	}
	return dkFpsVal
}

// dockFpsServe: il lettore degli FPS serve adesso? Solo in Gaming, con un gioco aperto, e se
// qualcuno vede i numeri: l'isola sullo schermo o la finestra di Tasso. Il riepilogo da solo non
// tiene acceso PresentMon per tutta la partita (costa, e "sporca" l'1% low): usa gli FPS letti
// mentre l'isola o Tasso si vedono; se non ce ne sono, scrive solo durata e temperature.
// Prende setMu e dk.mu: non chiamarla con uno dei due già preso.
// 3.3.1 (fin331-07 B1/B3): Tasso conta solo se è davanti (non aperto dietro al gioco), e con l'isola
// chiusa PresentMon gira solo se gli FPS sono fra i valori scelti per l'isola chiusa. La faccia
// "Preoccupato" e il riepilogo usano gli FPS solo quando ci sono già.
func dockFpsServe() bool {
	if gamePid.Load() == 0 || officeMode() {
		return false
	}
	if dockGuarda() || tassoDavanti() || telGuardaOra() {
		return true
	}
	if dockNascostaOra() {
		return false
	}
	return fpsFraScelti(dockChiusaScelti())
}

// telGuardaHook (T1-N2, richiesta del lotto G): il telefono (Telecomando) sta guardando i numeri dal
// vivo. La funzione vera, telGuardaDati, è nel lotto G (telecomando_windows.go): dopo l'unione dei rami
// basta una riga, func init() { telGuardaHook = telGuardaDati }. Finché è nil conta come "no".
var telGuardaHook func() bool

func telGuardaOra() bool { return telGuardaHook != nil && telGuardaHook() }

func init() { telGuardaHook = telGuardaDati } // T1-N2: unione dei lotti D e G

// fpsFraScelti: gli FPS sono fra i valori dell'isola chiusa.
func fpsFraScelti(v []string) bool {
	for _, x := range v {
		if x == "fps" {
			return true
		}
	}
	return false
}

// dockFpsGiro: l'unica regola per chi gira di continuo (partita, isola, finestra di Tasso): PresentMon
// acceso solo se serve, spento appena non serve più (gioco chiuso, isola nascosta, Tasso a icona).
func dockFpsGiro() {
	if dockFpsServe() {
		dockFpsAvvia()
	} else {
		dockFpsFerma()
	}
}

// dockFpsAvvia: con la barra aperta e un gioco aperto, PresentMon legge gli FPS di quel gioco.
// Si ferma quando la barra si chiude, quando il gioco cambia e alla chiusura di Tasso (Job Object:
// se Tasso si chiudesse male, Windows chiude anche PresentMon).
func dockFpsAvvia() {
	if dockChiusura.Load() {
		return // l'isola si sta chiudendo: non riaccendere PresentMon
	}
	pid := gamePid.Load()
	if pid == 0 || officeMode() {
		dockFpsFerma() // gioco chiuso: PresentMon non serve più
		return
	}
	dkFpsMu.Lock()
	if dkFpsStop != nil && dkFpsPid == pid {
		dkFpsMu.Unlock()
		return
	}
	if time.Since(dkFpsAvvio) < 5*time.Second {
		dkFpsMu.Unlock()
		return // non lo faccio ripartire di continuo se il gioco si chiude e si riapre
	}
	if dkFpsPausaPid != pid {
		dkFpsFalliti, dkFpsPausaPid, dkFpsPausaFino = 0, pid, time.Time{} // gioco diverso: si riprova da capo
	} else if time.Now().Before(dkFpsPausaFino) {
		dkFpsMu.Unlock()
		return // G2-N7: PresentMon esce subito con questo gioco: si riprova più tardi
	}
	dkFpsMu.Unlock()
	// il gioco si è chiuso ma gamePid si azzera solo al prossimo giro di dockAggiornaGioco: PresentMon
	// su un pid morto non uscirebbe mai (--terminate_on_proc_exit non lo vede chiudersi)
	if h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid); err != nil {
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) { // nessun processo con quel numero
			gamePid.CompareAndSwap(pid, 0)
			dockFpsFerma()
			return
		} // accesso negato (anti-cheat): non so se è vivo, provo come prima
	} else {
		var code uint32
		morto := windows.GetExitCodeProcess(h, &code) == nil && code != 259 // 259 = STILL_ACTIVE
		windows.CloseHandle(h)
		if morto {
			gamePid.CompareAndSwap(pid, 0)
			dockFpsFerma()
			return
		}
	}
	dkFpsMu.Lock()
	if dkFpsStop != nil && dkFpsPid == pid {
		dkFpsMu.Unlock()
		return // nel frattempo l'ha fatto partire un altro giro
	}
	if dkFpsStop != nil {
		dkFpsStop()
	}
	dkFpsVal, dkFpsAt = 0, time.Time{} // niente FPS del gioco di prima
	ctx, cancel := context.WithCancel(context.Background())
	dkFpsGen++
	gen := dkFpsGen
	dkFpsStop, dkFpsPid, dkFpsAvvio = cancel, pid, time.Now()
	dkFpsMu.Unlock()
	go func() {
		defer guard("dock:fps")
		partito := time.Now()
		dockFpsLeggi(ctx, pid, gen)
		durata := time.Since(partito)
		dkFpsMu.Lock()
		if dkFpsGen == gen {
			dkFpsStop, dkFpsPid = nil, 0
		}
		scrivi := false
		if ctx.Err() == nil && dkFpsPausaPid == pid { // uscito da solo, non fermato da Tasso
			if durata < 10*time.Second {
				dkFpsFalliti++
				if dkFpsFalliti >= 3 {
					scrivi = dkFpsFalliti == 3
					dkFpsPausaFino = time.Now().Add(5 * time.Minute)
				}
			} else if durata > 30*time.Second {
				dkFpsFalliti = 0
			}
		} else if durata > 30*time.Second && dkFpsPausaPid == pid {
			dkFpsFalliti = 0
		}
		dkFpsMu.Unlock()
		if scrivi {
			scriviAvvio("Tasso Dock: PresentMon si è chiuso subito 3 volte di fila: riprovo fra 5 minuti")
		}
	}()
}

// dockFpsFerma ferma PresentMon (se gira).
// dockFpsFerma: ferma il lettore degli FPS; dice il gioco che stava leggendo (0 = nessuno).
func dockFpsFerma() uint32 {
	dkFpsMu.Lock()
	pid := dkFpsPid
	if dkFpsStop != nil {
		dkFpsStop()
		dkFpsStop, dkFpsPid = nil, 0
	} else {
		pid = 0
	}
	dkFpsVal, dkFpsAt = 0, time.Time{}
	dkFpsMu.Unlock()
	return pid
}

func dockFpsLeggi(ctx context.Context, pid uint32, gen uint64) {
	pm, lock, err := lockedPresentMon()
	if err != nil {
		return
	}
	cmd := exec.CommandContext(ctx, pm, "--output_stdout", "--process_id", strconv.FormatUint(uint64(pid), 10),
		"--session_name", sessioneDock(pid), "--stop_existing_session", "--terminate_on_proc_exit", "--no_console_stats", "--no_track_input")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	cmd.Dir = filepath.Dir(pm)
	out, err := cmd.StdoutPipe()
	if err != nil {
		windows.CloseHandle(lock)
		return
	}
	err = cmd.Start()
	windows.CloseHandle(lock)
	if err != nil {
		return
	}
	job := jobCheMuore(cmd.Process.Pid)
	defer job.close()
	defer func() {
		if ctx.Err() == nil {
			return
		}
		// nel frattempo è ripartito un lettore per lo stesso gioco: la sessione ha lo stesso nome,
		// chiuderla adesso fermerebbe quello nuovo
		dkFpsMu.Lock()
		nuovo := dkFpsGen != gen && dkFpsStop != nil
		dkFpsMu.Unlock()
		if !nuovo {
			chiudiSessioneDock(pid)
		}
	}()
	// prima di aspettare la fine leggo (e butto) quello che resta: se no PresentMon resterebbe fermo
	// a scrivere in un tubo che nessuno legge, e Wait non tornerebbe mai
	defer func() { _, _ = io.Copy(io.Discard, out); _ = cmd.Wait() }()
	cr := csv.NewReader(bufio.NewReader(out))
	cr.FieldsPerRecord = -1
	cr.ReuseRecord = true
	head, err := cr.Read()
	if err != nil {
		return
	}
	col := -1
	for _, n := range []string{"MsBetweenPresents", "msBetweenPresents", "FrameTime", "MsBetweenDisplayChange"} {
		for i, h := range head {
			if strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")) == n {
				col = i
				break
			}
		}
		if col >= 0 {
			break
		}
	}
	if col < 0 {
		_, _ = io.Copy(io.Discard, out)
		return
	}
	// i tempi tra due fotogrammi valgono per una swapchain sola (come parsePresentMon in boost.go):
	// conto ognuna a parte e tengo quella con più fotogrammi nel secondo
	sc := -1
	for i, h := range head {
		if strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")) == "SwapChainAddress" {
			sc = i
			break
		}
	}
	type conto struct {
		somma float64
		n     int
	}
	per := map[string]*conto{}
	inizio := time.Now()
	for {
		rec, err := cr.Read()
		if pe := (*csv.ParseError)(nil); errors.As(err, &pe) {
			continue // una riga rovinata: si salta, le altre vanno bene
		}
		if err != nil {
			return
		}
		if len(rec) <= col {
			continue
		}
		v, err := strconv.ParseFloat(rec[col], 64)
		if err != nil || v <= 0 || v > 2000 {
			continue
		}
		k := "" // senza la colonna: tutte le righe insieme, come prima
		if sc >= 0 && sc < len(rec) {
			k = rec[sc]
		}
		c := per[k]
		if c == nil {
			c = &conto{}
			per[k] = c
		}
		c.somma += v
		c.n++
		if d := time.Since(inizio); d >= time.Second {
			var best *conto
			for _, c := range per {
				if best == nil || c.n > best.n {
					best = c
				}
			}
			if best != nil && best.somma > 0 {
				dkFpsMu.Lock()
				if ctx.Err() == nil && dkFpsGen == gen { // un lettore fermato non scrive sul gioco nuovo
					dkFpsVal, dkFpsAt = float64(best.n)*1000/best.somma, time.Now()
				}
				dkFpsMu.Unlock()
			}
			per, inizio = map[string]*conto{}, time.Now()
		}
	}
}

// sessioneDock: sempre lo stesso nome (c'è un solo lettore alla volta). Se Tasso si chiude prima
// di chiudere la sessione ETW, il lettore dopo la trova e la ferma (--stop_existing_session): non ne
// restano accese in Windows (ce ne sono al massimo 64 per tutto il PC).
func sessioneDock(pid uint32) string { return "TassoDock" }

// chiudiSessioneDock ferma la sessione ETW lasciata aperta da un PresentMon fermato.
func chiudiSessioneDock(pid uint32) { chiudiSessioneDockEntro(pid, 15*time.Second) }

func chiudiSessioneDockEntro(pid uint32, entro time.Duration) {
	pm, lock, err := lockedPresentMon()
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), entro)
	defer cancel()
	c := exec.CommandContext(ctx, pm, "--terminate_existing_session", "--session_name", sessioneDock(pid))
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	c.Dir = filepath.Dir(pm)
	err = c.Start()
	windows.CloseHandle(lock)
	if err == nil {
		_ = c.Wait()
	}
}

// jobCheMuore: un Job Object che chiude il processo quando Tasso si chiude (anche male), perché
// l'ultima maniglia del Job si chiude con Tasso (JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE).
func jobCheMuore(pid int) *killJob {
	j := &killJob{}
	h, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return j
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(h, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		windows.CloseHandle(h)
		return j
	}
	ph, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		windows.CloseHandle(h)
		return j
	}
	defer windows.CloseHandle(ph)
	if err := windows.AssignProcessToJobObject(h, ph); err != nil {
		windows.CloseHandle(h)
		return j
	}
	j.h = h
	return j
}

// ------------------------------------------------------------------ le tue app

var (
	dkIconeMu  sync.Mutex
	dkIconeMie = map[string]string{} // percorso (minuscolo) -> icona PNG (data:)
)

// dkCe: le ultime risposte sui percorsi di rete (vedi dockCe).
type dkCeVisto struct {
	file, cartella, inCorso bool
	quando                  time.Time
}

var (
	dkCeMu sync.Mutex
	dkCeV  = map[string]*dkCeVisto{}
)

func percorsoDiRete(p string) bool {
	if strings.HasPrefix(p, `\\`) {
		return true
	}
	if len(p) < 3 || p[1] != ':' {
		return false
	}
	r, err := windows.UTF16PtrFromString(p[:2] + `\`)
	return err == nil && windows.GetDriveType(r) == windows.DRIVE_REMOTE
}

// dockCe: il percorso c'è, come file o come cartella. Su un disco di rete spento Windows può metterci molti
// secondi: lì si chiede in un filo a parte, si aspetta al massimo 300 ms e intanto vale l'ultima risposta;
// quando arriva quella vera, se è diversa, l'isola si aggiorna.
func dockCe(p string) (file, cartella bool) {
	leggi := func() (bool, bool) {
		st, err := os.Stat(p)
		return err == nil && !st.IsDir(), err == nil && st.IsDir()
	}
	if !percorsoDiRete(p) {
		return leggi()
	}
	dkCeMu.Lock()
	v := dkCeV[p]
	if v == nil {
		v = &dkCeVisto{}
		dkCeV[p] = v
	}
	if v.inCorso || time.Since(v.quando) < 10*time.Second {
		defer dkCeMu.Unlock()
		return v.file, v.cartella
	}
	v.inCorso = true
	dkCeMu.Unlock()
	pronto := make(chan struct{})
	var tardi atomic.Bool
	go func() {
		defer guard("dock:percorso-di-rete")
		f, c := leggi()
		dkCeMu.Lock()
		diverso := f != v.file || c != v.cartella
		v.file, v.cartella, v.inCorso, v.quando = f, c, false, time.Now()
		dkCeMu.Unlock()
		close(pronto)
		if diverso && tardi.Load() {
			dockManda("imp", dockBoot())
			emitRaw("onDock", dockInfo())
		}
	}()
	select {
	case <-pronto:
	case <-time.After(300 * time.Millisecond):
		tardi.Store(true)
	}
	dkCeMu.Lock()
	defer dkCeMu.Unlock()
	return v.file, v.cartella
}

// dockMieApp: i programmi aggiunti alla barra, con la loro icona (letta una volta sola).
func dockMieApp(im dock.Impostazioni) []map[string]interface{} {
	out := []map[string]interface{}{}
	for i, a := range im.MieApp {
		if id, ok := strings.CutPrefix(a.Percorso, "negozio:"); ok { // WhatsApp, Collegamento al telefono
			_, aumid, appID := dockNegozioTrova(id)
			out = append(out, map[string]interface{}{"n": i, "nome": a.Nome, "c": aumid != "", "tipo": "negozio", "loghi": dockChiaviLogo(appID, aumid)})
			continue
		}
		if dock.ESito(a.Percorso) { // un sito: niente icona dal disco, la pagina disegna la sua
			out = append(out, map[string]interface{}{"n": i, "nome": a.Nome, "c": true, "tipo": "sito", "sito": dock.NomeDaSito(a.Percorso)})
			continue
		}
		// 3.3.5: una volta sola per giro, e su un disco di rete spento senza aspettare (dockCe)
		esiste, cartella := dockCe(a.Percorso)
		if cartella || (!esiste && !dockEProgramma(a.Percorso) && (filepath.Ext(a.Percorso) == "" || !dockFileApribile(a.Percorso))) {
			// una cartella che adesso non si trova (disco staccato) resta una cartella, grigia
			out = append(out, map[string]interface{}{"n": i, "nome": a.Nome, "c": cartella, "tipo": "cartella"})
			continue
		}
		if !dockEProgramma(a.Percorso) { // un file (foto, PDF, documento): si apre col suo programma
			out = append(out, map[string]interface{}{"n": i, "nome": a.Nome, "c": esiste, "tipo": "file", "est": strings.TrimPrefix(strings.ToLower(filepath.Ext(a.Percorso)), ".")})
			continue
		}
		k := strings.ToLower(a.Percorso)
		dkIconeMu.Lock()
		ic, ok := dkIconeMie[k]
		dkIconeMu.Unlock()
		if !ok {
			// 3.3.5: una lettura andata male (disco esterno non ancora pronto) non si ricorda: si riprova la volta dopo
			if esiste {
				ic = estraiIcona(a.Percorso, 0, 64)
			}
			if ic != "" {
				dkIconeMu.Lock()
				dkIconeMie[k] = ic
				dkIconeMu.Unlock()
			}
		}
		out = append(out, map[string]interface{}{"n": i, "nome": a.Nome, "icona": ic, "c": esiste, "tipo": "programma"})
	}
	return out
}

// dockApriMia: apre un programma aggiunto (per numero: la pagina non manda mai un percorso).
func dockApriMia(arg string) string {
	n, err := strconv.Atoi(arg)
	im := dockImp()
	if err != nil || n < 0 || n >= len(im.MieApp) {
		return "Programma non trovato."
	}
	p := im.MieApp[n].Percorso
	if id, ok := strings.CutPrefix(p, "negozio:"); ok {
		_, aumid, _ := dockNegozioTrova(id)
		if aumid == "" {
			return "Questa app non è più installata: toglila dall'isola."
		}
		openURL(`shell:appsfolder\` + aumid) // come dal menu Start, da utente normale
		return "ok"
	}
	if dock.ESito(p) {
		u, ok := dock.SitoValido(p)
		if !ok {
			return "Indirizzo non valido: toglilo e aggiungilo di nuovo."
		}
		if d, ok := dock.DiscordCanale(u); ok && discordInstallato() {
			openURL(d) // il canale di Discord direttamente nell'app di Discord
			return "ok"
		}
		openURL(u) // nel browser di sempre, come utente normale
		return "ok"
	}
	if dirExists(p) {
		if !openUser(p, "") {
			return "Non riesco ad aprire la cartella."
		}
		return "ok"
	}
	if !fileExists(p) && !dirExists(p) && !dockEProgramma(p) && (filepath.Ext(p) == "" || !dockFileApribile(p)) {
		// una cartella su un disco staccato o rinominata: non è "un tipo di file"
		return "La cartella non si trova: ricollega il disco, oppure toglila e aggiungila di nuovo."
	}
	if !dockEProgramma(p) {
		if !dockFileApribile(p) {
			return "Questo tipo di file Tasso non lo apre: toglilo dall'isola."
		}
		if !fileExists(p) {
			return "Il file non c'è più in quella cartella: toglilo e aggiungilo di nuovo."
		}
		if !openUser(p, "") { // col programma che Windows usa per quel tipo di file
			return "Non riesco ad aprire il file."
		}
		return "ok"
	}
	if !fileExists(p) {
		return "Il programma non c'è più in quella cartella: toglilo e aggiungilo di nuovo."
	}
	// come utente normale, non con i permessi di amministratore di Tasso
	if !openUser(p, "") {
		return "Non riesco ad aprire il programma."
	}
	return "ok"
}

// dockIsolaPiena: true se nella fila non c'è più posto per un'altra app tua (vedi dock.PostiIsola).
func dockIsolaPiena(im dock.Impostazioni) bool {
	eco := dockEcoStato()
	return len(im.MieApp) >= dock.PostiPerMie(im, func(id string) bool { return eco != nil && eco.Ha(id) })
}

// dockAggiungiMia: mette nella barra un programma, una cartella o un sito già controllati.
func dockAggiungiMia(a dock.MiaApp) string {
	prima := dockImp()
	if dockIsolaPiena(prima) {
		return "L'isola è piena: togli un'app (anche Tasso Zip, PDF o Studio) per fare posto."
	}
	for _, x := range prima.MieApp {
		if strings.EqualFold(strings.TrimSpace(x.Percorso), a.Percorso) {
			return "È già nell'isola."
		}
	}
	im, salvato := dockSalvaEsito(func(im *dock.Impostazioni) { im.MieApp = append(im.MieApp, a) })
	dockDopoCambio(prima, im)
	return salvatoOk(salvato) // correzioni-3 (BUG-C3-03)
}

// dockAggiungiSito: arg = l'id di un sito pronto (gmail, outlook, proton, google) oppure
// {"url": "...", "nome": "..."} scritto dall'utente.
func dockAggiungiSito(arg string) string {
	if a, ok := dock.SitiPronti[arg]; ok {
		return dockAggiungiMia(a)
	}
	var in struct {
		URL  string `json:"url"`
		Nome string `json:"nome"`
	}
	if json.Unmarshal([]byte(arg), &in) != nil {
		return "Indirizzo non valido."
	}
	u, ok := dock.SitoValido(in.URL)
	if !ok {
		return "Scrivi l'indirizzo di un sito, per esempio gmail.com."
	}
	nome := strings.TrimSpace(in.Nome)
	if _, dc := dock.DiscordCanale(u); nome == "" && dc {
		nome = "Discord" // un canale di Discord: si apre nell'app, dritto in quel canale
	} else if nome == "" {
		nome = dock.NomeDaSito(u)
	}
	return dockAggiungiMia(dock.MiaApp{Nome: nome, Percorso: u})
}

const scegliCartellaScript = `
$sh = New-Object -ComObject Shell.Application
$f = $sh.BrowseForFolder(0, [string]$A.t, 0x11)
$p = ''
if ($f) { try { $p = [string]$f.Self.Path } catch {} }
if ($p -and -not (Test-Path -LiteralPath $p -PathType Container)) { $p = '' }
[Console]::Out.WriteLine('JSON ' + (ConvertTo-Json -InputObject ([ordered]@{ path = $p }) -Compress))
`

// dockAggiungiCartella: la finestra di Windows per scegliere una cartella. "" se hai annullato.
func dockAggiungiCartella() string {
	if dockIsolaPiena(dockImp()) {
		return "L'isola è piena: togli un'app (anche Tasso Zip, PDF o Studio) per fare posto."
	}
	dockChiudi() // l'isola sta sempre sopra: la chiudo, se no copre la finestra per scegliere
	r := runPSArgs(scegliCartellaScript, map[string]interface{}{"t": trGo("Scegli la cartella da mettere nell'isola")}, 10*time.Minute, nil)
	m, _ := decodeJSON(r.JSON).(map[string]interface{})
	p, _ := m["path"].(string)
	if p == "" || !dirExists(p) || strings.ContainsAny(p, "\"\r\n") {
		return ""
	}
	p = filepath.Clean(p)
	nome := filepath.Base(p)
	if v := filepath.VolumeName(p); nome == string(filepath.Separator) || nome == "." || nome == v || nome == v+string(filepath.Separator) {
		nome = v // un disco intero: "D:"
	}
	return dockAggiungiMia(dock.MiaApp{Nome: nome, Percorso: p})
}

// dockAggiungiApp: la finestra di Windows per scegliere un programma (o un collegamento del
// Desktop) e lo mette nella barra. "" se hai annullato.
func dockAggiungiApp() string {
	if dockIsolaPiena(dockImp()) {
		return "L'isola è piena: togli un'app (anche Tasso Zip, PDF o Studio) per fare posto."
	}
	dockChiudi() // la barra sta sempre sopra: la chiudo, se no copre la finestra per scegliere
	p := pickFile(trGo("Scegli il programma da mettere nell'isola"), trGo("Programmi e collegamenti")+"\x00*.exe;*.lnk;*.url\x00\x00", true)
	if p == "" {
		return ""
	}
	switch strings.ToLower(filepath.Ext(p)) {
	case ".exe", ".lnk", ".url":
	default:
		return "Scegli un programma (.exe) o un collegamento."
	}
	// come cartelle, file e siti: niente doppioni, e il posto si ricontrolla (la finestra può restare aperta a lungo)
	return dockAggiungiMia(dock.MiaApp{Nome: dock.NomeDaPercorso(p), Percorso: p})
}

var (
	dkDiscInstMu sync.Mutex
	dkDiscInstT  time.Time
	dkDiscInstOk bool
)

// discordInstallatoDati: come discordInstallato, ma per i dati dell'isola (ogni secondo a isola
// aperta) si rilegge dal registro al massimo ogni 30 secondi. I tasti usano sempre discordInstallato.
func discordInstallatoDati() bool {
	dkDiscInstMu.Lock()
	defer dkDiscInstMu.Unlock()
	if dkDiscInstT.IsZero() || time.Since(dkDiscInstT) >= 30*time.Second {
		dkDiscInstOk, dkDiscInstT = discordInstallato(), time.Now()
	}
	return dkDiscInstOk
}

// discordInstallato: l'app di Discord ha registrato i suoi link discord:// (si installa per utente).
func discordInstallato() bool {
	for _, r := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		if k, err := registry.OpenKey(r, `Software\Classes\discord\shell\open\command`, registry.QUERY_VALUE); err == nil {
			k.Close()
			return true
		}
	}
	return false
}

// dockEProgramma: programmi e collegamenti (.exe, .lnk, .url); tutto il resto è un file da aprire.
func dockEProgramma(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".exe", ".lnk", ".url":
		return true
	}
	return false
}

// dockFileApribile: i file che si possono mettere nell'isola. Solo tipi conosciuti (foto, PDF,
// documenti, fogli, presentazioni, musica, video, archivi): l'isola apre file, non fa partire comandi.
// Una lista di quelli permessi, non di quelli vietati: un tipo nuovo o strano (.chm, .lnk nascosti
// dietro un punto finale, flussi "file:nome") resta fuori.
func dockFileApribile(p string) bool {
	if !dockPercorsoPulito(p) {
		return false
	}
	switch strings.ToLower(filepath.Ext(p)) {
	case ".pdf",
		".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp", ".heic", ".heif", ".tif", ".tiff", ".avif",
		".mp3", ".wav", ".flac", ".m4a", ".ogg", ".aac", ".wma", ".opus",
		".mp4", ".mkv", ".mov", ".avi", ".wmv", ".webm", ".m4v",
		".doc", ".docx", ".odt", ".rtf", ".txt", ".md",
		".xls", ".xlsx", ".ods", ".csv",
		".ppt", ".pptx", ".odp",
		".epub", ".zip", ".7z", ".rar":
		return true
	}
	return false
}

// dockPercorsoPulito: un percorso normale. No ":" dopo la lettera del disco (flussi nascosti
// "file:nome"), no nomi che finiscono con un punto o uno spazio (Windows li toglie e "x.bat." diventa
// "x.bat"), no caratteri di controllo.
func dockPercorsoPulito(p string) bool {
	if len(p) < 4 || !filepath.IsAbs(p) {
		return false
	}
	if strings.Contains(p[2:], ":") || strings.ContainsAny(p, "\x00\r\n\"<>|?*") {
		return false
	}
	b := filepath.Base(p)
	return b != "" && !strings.HasSuffix(b, ".") && !strings.HasSuffix(b, " ")
}

// dockAggiungiFile: la finestra di Windows per scegliere un file (foto, PDF, documento…) da aprire
// con un clic dall'isola. "" se hai annullato.
func dockAggiungiFile() string {
	if dockIsolaPiena(dockImp()) {
		return "L'isola è piena: togli un'app (anche Tasso Zip, PDF o Studio) per fare posto."
	}
	dockChiudi() // l'isola sta sempre sopra: la chiudo, se no copre la finestra per scegliere
	p := pickFile(trGo("Scegli il file da mettere nell'isola"), trGo("Tutti i file")+"\x00*.*\x00\x00", false)
	if p == "" {
		return ""
	}
	if dockEProgramma(p) {
		return "È un programma: aggiungilo come programma."
	}
	if !dockFileApribile(p) {
		return "Questo tipo di file Tasso non lo apre: scegli una foto, un PDF o un documento."
	}
	return dockAggiungiMia(dock.MiaApp{Nome: dock.NomeDaPercorso(p), Percorso: p})
}

// daLiberareNonMisurati: quanti passaggi del livello tolgono file ma l'analisi non li misura.
// Serve all'isola per non scrivere "Tutto pulito" quando non è vero (Sergio 3/12, come la finestra).
func daLiberareNonMisurati(livello int) int {
	letturaAnalisi.mu.Lock()
	d := letturaAnalisi.dati
	letturaAnalisi.mu.Unlock()
	cat, _ := d["cat"].(map[string]interface{})
	if cat == nil {
		return 0 // nessuna analisi per passaggi: il numero (o "—") lo decide daLiberareOra
	}
	ufficio := officeMode()
	n := 0
	for _, s := range allSteps {
		if s.Level <= 0 || s.Level > livello || (ufficio && s.ID == "game_cache") || !passoChePulisce[s.ID] {
			continue
		}
		if _, ok := cat[s.ID]; !ok {
			n++
		}
	}
	return n
}

var (
	dkHwMu  sync.Mutex
	dkHwOra time.Time
	dkHwAcc bool
)

// dockHwinfoAperto: HWiNFO è acceso (guardato al massimo ogni 10 s: l'elenco dei programmi costa).
func dockHwinfoAperto() bool {
	dkHwMu.Lock()
	defer dkHwMu.Unlock()
	if time.Since(dkHwOra) < 10*time.Second {
		return dkHwAcc
	}
	p := processiAccesi()
	dkHwAcc, dkHwOra = p["hwinfo64.exe"] || p["hwinfo32.exe"] || p["hwinfo.exe"], time.Now()
	return dkHwAcc
}

// dockBoostCambia: accende o spegne il Boost (isola, telefono). Lo stato si legge UNA volta, prima
// di partire: spegne dice se il comando spegne (true) o accende (false). Il telefono risponde con
// questa scelta, non con lo stato letto dopo, mentre l'accensione o lo spegnimento sono ancora in
// corso in un'altra goroutine (sorpresa S-04).
func dockBoostCambia() (r string, spegne bool) {
	if officeMode() {
		return "In modalità Ufficio il Boost è spento.", false
	}
	if m := boostProvaBlocca(); m != "" { // giro 10 (G10-04): Test Boost in corso (isola e telefono)
		return m, false
	}
	if on, _ := boostInfo()["on"].(bool); on {
		return async("boostoff", func() {
			msgs := boostOff(true)
			emit("onBoost", map[string]interface{}{"msgs": msgs, "state": boostInfo()})
			// il pannello scrive già "Spento": un messaggio solo se qualcosa non è tornato com'era
			if n := len(msgs); n > 0 && strings.HasPrefix(msgs[n-1], "Qualcosa non si è potuto rimettere") {
				dockMessaggio(msgs[n-1])
			}
		}), true
	}
	return async("boostall", func() {
		msgs, ok := boostOnOK()
		emit("onBoost", map[string]interface{}{"msgs": msgs, "state": boostInfo()})
		if !ok && len(msgs) > 0 {
			dockMessaggio(msgs[0]) // il Boost NON è partito: questo va detto
		} else if ok {
			for _, m := range msgs {
				if strings.HasPrefix(m, "Non sono riuscito a mettere la modalità Gaming") {
					dockMessaggio(m) // acceso solo a metà: va detto
					break
				}
			}
		}
		// Boost riuscito: nessun messaggio (Sergio 2/12), basta "Acceso" nel pannello, che scrive
		// già anche "era già pronto" e "a batteria"
		if ok {
			fpsAutoFix(false) // la finestra di Tasso di solito non si vede: niente prova dello schermo
		}
	}), false
}
