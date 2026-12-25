//go:build windows

package main

import (
	"fmt"
	"sync"
	"time"

	"tasso/tempcpu"
)

// Giro 4 della 3.3.2 (Sergio: "le temperature del processore e le ventole devono arrivare da sole,
// senza che io apra HWiNFO"). Con Tasso aperto (anche a icona o partito con Windows), se la
// temperatura del processore non arriva da nessuna fonte, Tasso apre da solo l'HWiNFO che c'è già:
//   - installato (App Paths del PC, cartelle Programmi), ricordato (HwinfoVisto) o trovato nella
//     ricerca piccola di Desktop, Download e Documenti (hwinfo_cerca.go);
//   - SEMPRE con la firma valida dell'autore di HWiNFO, controllata subito prima di aprirlo, anche se
//     è in Programmi (il file resta bloccato dal controllo fino a qualche secondo dopo l'apertura);
//   - con openUser (Esplora file, come un doppio clic dell'utente): HWiNFO chiede lui i permessi e
//     Windows mostra la sua finestra (UAC). Giro 4 bis: se HWiNFO è in una cartella protetta di
//     Programmi (o sistemato da Tasso in Programmi\Tasso\strumenti\HWiNFO), Tasso lo apre lui senza
//     finestra (hwinfo_admin_windows.go). Mai con i permessi di Tasso un file che l'utente può cambiare;
//   - prima di aprirlo, nel suo HWiNFO64.INI: solo sensori, memoria condivisa, niente finestra iniziale
//     (tempcpu.ChiaviINI). Giro 5 (⚪-6): le finestre a icona all'avvio (tempcpu.ChiaviINIAuto) solo
//     nell'INI della copia sistemata da Tasso (è di Tasso, l'utente non la apre a mano): l'INI di un
//     HWiNFO dell'utente non riceve più MinimalizeSensors/MinimalizeMainWnd, così se lo apre lui si apre
//     come sempre (prima restava a icona). È la scelta più sicura: niente da rimettere dopo (HWiNFO
//     riscrive il suo INI quando si chiude, quindi rimettere le chiavi dell'utente non sarebbe sicuro);
//   - giro 5 (G5-06): con la copia sistemata, ogni riapertura (memoria scaduta, tocco, avvio) apre SEMPRE
//     la copia (tempcpu.DaRiaprire), mai di nuovo l'HWiNFO del Desktop con la richiesta di Windows;
//   - giro 5 (G5-05): con HWiNFO chiuso, se sul PC c'è un HWiNFO più nuovo della copia con la firma
//     giusta, la copia si aggiorna da sola con la stessa procedura sicura (aggiornaCopiaDaSolo);
//   - limiti in tempcpu.Guardiano: impostazione spenta = mai; al massimo una volta ogni 10 minuti;
//     chiuso a mano dall'utente = non lo riapre da solo per 12 ore; due avvii non partiti (permesso
//     negato) = basta fino al prossimo avvio di Tasso; firma non valida = non lo apre;
//   - mai durante un gioco, una chiamata o una riunione (la finestra del permesso ruberebbe lo schermo),
//     mai alla prima apertura di Tasso (domanda "Come userai questo PC?"), mai con Tasso spento
//     (in pausa) o in una pulizia programmata.
// Niente download, niente installazioni, niente driver nuovi.

var hwAuto tempcpu.Guardiano

var (
	hwAutoMu      sync.Mutex
	hwAutoCercaAt time.Time // ultima ricerca nelle cartelle dell'utente (al massimo ogni 30 minuti)
	hwAutoEsito   string    // ultimo esito scritto nel registro (le righe uguali non si ripetono)
)

// hwinfoAutoAcceso: l'impostazione "Avvia HWiNFO da solo per le temperature" (accesa di base).
func hwinfoAutoAcceso() bool {
	setMu.Lock()
	defer setMu.Unlock()
	return !settings.NoHwinfoAuto
}

// startHwinfoAuto: parte con Tasso; il primo controllo dopo AutoPrimaAttesa, poi ogni AutoGiro.
func startHwinfoAuto() {
	if scheduledRun.Load() {
		return // pulizia programmata: Tasso fa la pulizia e basta
	}
	go func() {
		defer guard("hwinfo_auto_windows.go:startHwinfoAuto")
		riprendiHwinfoAperto() // 3.3.4: l'HWiNFO aperto da Tasso prima di questo avvio
		time.Sleep(tempcpu.AutoPrimaAttesa)
		for {
			giroHwinfoAuto()
			time.Sleep(tempcpu.AutoGiro)
		}
	}()
}

// tassoInPausa: Tasso è spento dall'utente (menu dell'icona).
func tassoInPausa() bool {
	setMu.Lock()
	defer setMu.Unlock()
	return settings.Paused
}

// giroHwinfoAuto: un controllo. Costa poco: elenco dei programmi e memoria condivisa di HWiNFO.
func giroHwinfoAuto() {
	defer guard("hwinfo_auto_windows.go:giroHwinfoAuto")
	aggiornaHwinfoAperto() // G6-02: anche con l'avvio automatico spento, il ricordo si azzera quando quell'HWiNFO finisce
	if !hwinfoAutoAcceso() || primaConfig.Load() || tassoInPausa() || hwAutoFermo.Load() {
		return
	}
	sensoriMu.Lock()
	tocco := !sensoriDa.IsZero() && time.Since(sensoriDa) < 2*time.Minute
	sensoriMu.Unlock()
	if tocco {
		return // HWiNFO aperto adesso da un tocco: ci pensa quello
	}
	proc := processiAccesi()
	acceso := proc["hwinfo64.exe"] || proc["hwinfo32.exe"] || proc["hwinfo.exe"]
	c := tempcpu.CasoAuto{Acceso: true, HwinfoAcceso: acceso, TempArriva: tempArrivaGia(proc)}
	exe, prima := "", ""
	if !c.TempArriva {
		if acceso {
			b, presente := leggiMemoriaHWiNFO()
			if presente {
				_, err := tempcpu.LeggiHWiNFO(b, time.Now())
				c.MemoriaScaduta = tempcpu.MotivoHWiNFO(err) == "spenta"
			} else {
				c.MemoriaScaduta = !hwinfoFinestraAvvia() // fermo sulla finestra iniziale: non è scaduta
			}
			if c.MemoriaScaduta {
				adottaHwinfo() // 3.3.4: Tasso riavviato, o il tocco di prima: quell'HWiNFO si può riaprire
				prima = hwinfoInEsecuzione()
				// G7-01: l'HWiNFO acceso è il processo avviato da Tasso (giro automatico, "Sistema HWiNFO",
				// "Aggiorna la copia" o tocco su "Temp. CPU": tutti passano da segnaHwinfoAperto): il
				// Guardiano lo riapre anche se non l'ha aperto lui. Si riapre (e si chiude) proprio quello.
				if q, ok := hwinfoDiTasso(); ok {
					c.DiTasso, c.PartitoDiTasso, prima = true, q.Creato, q.Percorso
				}
				exe = hwinfoRiapertura(hwinfoDaRiaprire(prima, hwinfoSenzaLink)) // G5-06: la copia sistemata, se c'è
			}
		} else {
			aggiornaCopiaDaSolo() // G5-05: con HWiNFO chiuso, la copia sistemata si aggiorna se serve
			exe = hwinfoPerAuto()
		}
		c.Trovato = exe != ""
	}
	// la finestra del permesso di Windows non deve comparire sopra un gioco o una chiamata
	if !c.TempArriva && c.Trovato && occupatoPerPulizia() {
		hwAuto.Osserva(acceso, time.Now())
		scriviEsitoAuto("gioco, chiamata o riunione in corso: aspetto", exe)
		return
	}
	esito := hwAuto.Esegui(c, tempcpu.PassiAuto{
		Firma:  func() (func(), error) { return hwinfoFirmato(exe) }, // sempre, anche in Programmi
		Chiudi: func() bool { return chiudiHwinfoDiTassoDa(prima) },  // G6-02: solo il processo avviato da Tasso
		Avvia: func() bool {
			sensoriMu.Lock()
			defer sensoriMu.Unlock()
			preparaIniHWiNFOCon(exe, tempcpu.ChiaviPer(èCopiaTasso(exe))) // ⚪-6: a icona solo la copia di Tasso
			// giro 4 bis: senza la finestra di Windows se è in una cartella protetta (hwinfo_admin_windows.go)
			if ok, _ := avviaHwinfoMeglio(exe); !ok {
				return false
			}
			sensoriDa = time.Now() // un tocco adesso risponde "Sto aprendo HWiNFO"
			return true
		},
		Partito: func() bool {
			return attesaHWiNFO(hwinfoAcceso, func() bool { return processiAccesi()["consent.exe"] }, time.Sleep)
		},
	}, time.Now)
	scriviEsitoAuto(esito, exe)
	if esito == tempcpu.AutoAvviato || esito == tempcpu.AutoRiavviato {
		ricordaHwinfoVisto(exe) // trovato nelle cartelle dell'utente: la volta dopo si apre da lì
		go dopoAvvioAuto()
	}
}

// èCopiaTasso: p è la copia sistemata da Tasso (Programmi\Tasso\strumenti\HWiNFO\HWiNFO64.exe).
func èCopiaTasso(p string) bool {
	c := hwinfoTassoExe()
	return c != "" && tempcpu.StessoFile(p, c)
}

// hwinfoCopiaPronta: la copia sistemata, se c'è e si può aprire senza la richiesta di Windows; se no "".
func hwinfoCopiaPronta() string {
	c := hwinfoTassoExe()
	if c == "" || !fileVero(c) || comeAvviareHwinfo(c) != tempcpu.AvvioDiretto {
		return ""
	}
	return c
}

// hwinfoRiapertura (giro 5, G5-06): l'HWiNFO da riaprire: la copia sistemata se è pronta, se no prima.
func hwinfoRiapertura(prima string) string {
	c := hwinfoCopiaPronta()
	return tempcpu.DaRiaprire(prima, c, c != "")
}

// tempArrivaGia: la temperatura del processore arriva già da una fonte: HWiNFO (memoria condivisa),
// una lettura recente di LibreHardwareMonitor/OpenHardwareMonitor, o uno di loro è aperto.
// La zona termica ACPI non conta (spesso è la scheda madre; sul PC di Sergio non dà valori).
func tempArrivaGia(proc map[string]bool) bool {
	if _, ok := leggiHWiNFO(); ok {
		return true
	}
	ovMu.Lock()
	t, src, at := hwCPUTemp, hwCPUTempSrc, ovCPUTempAt
	ovMu.Unlock()
	if t > 0 && src != "" && src != tempcpu.FonteZona && time.Since(at) < 75*time.Second {
		return true
	}
	return proc["librehardwaremonitor.exe"] || proc["openhardwaremonitor.exe"]
}

// hwinfoPerAuto: l'HWiNFO da aprire, nello stesso ordine del tocco (apriProgrammaSensori): installato,
// ricordato, poi la ricerca piccola nelle cartelle dell'utente (al massimo ogni 30 minuti). "" se non c'è.
func hwinfoPerAuto() string {
	for _, p := range programmiSensori() {
		if q := hwinfoDaRiaprire(p, fileVero); q != "" {
			return q
		}
	}
	if p := hwinfoRicordato(); p != "" {
		return p
	}
	hwAutoMu.Lock()
	presto := !hwAutoCercaAt.IsZero() && time.Since(hwAutoCercaAt) < 30*time.Minute
	if !presto {
		hwAutoCercaAt = time.Now()
	}
	hwAutoMu.Unlock()
	if presto {
		return ""
	}
	return hwinfoCercaIn(cartelleUtenteHwinfo(), hwinfoSenzaLink)
}

// hwinfoTrovato: c'è un HWiNFO sul PC (acceso, installato, ricordato o nelle cartelle dell'utente).
// Per la riga delle Impostazioni: senza firma e senza aprire niente.
func hwinfoTrovato() bool {
	if hwinfoAcceso() || hwinfoRicordato() != "" {
		return true
	}
	for _, p := range programmiSensori() {
		if hwinfoDaRiaprire(p, fileVero) != "" {
			return true
		}
	}
	return hwinfoCercaIn(cartelleUtenteHwinfo(), hwinfoSenzaLink) != ""
}

// scriviEsitoAuto: una riga in logs\sensori.txt quando l'esito cambia (non ogni 2 minuti uguale).
func scriviEsitoAuto(esito, exe string) {
	hwAutoMu.Lock()
	uguale := esito == hwAutoEsito
	hwAutoEsito = esito
	hwAutoMu.Unlock()
	if uguale {
		return
	}
	riga := "avvio automatico di HWiNFO: " + esito
	if exe != "" {
		riga += ", " + percorsoORegistro(exe)
	}
	sensoriRegistro(riga)
}

// dopoAvvioAuto: dopo l'avvio automatico Tasso aspetta la temperatura in silenzio (solo nel registro).
// Se HWiNFO resta fermo sulla finestra iniziale (tasto Avvia/Run), lo dice una volta: Tasso non lo preme.
func dopoAvvioAuto() {
	defer guard("hwinfo_auto_windows.go:dopoAvvioAuto")
	for i := 0; i < 60; i++ {
		time.Sleep(time.Second)
		if t, _ := dockTempCPU(); t > 0 {
			sensoriRegistro(fmt.Sprintf("avvio automatico: temperatura arrivata dopo %d s", i+1))
			return
		}
		if i >= 5 && i%5 == 0 && hwinfoFinestraAvvia() {
			sensoriRegistro("avvio automatico: HWiNFO fermo sulla finestra iniziale (tasto Avvia/Run), lo dico")
			sensoriDi(trGo(msgPremiAvvia))
			return
		}
	}
	hwAuto.SenzaTemperatura()
	motivo, _, _ := motivoVeroHWiNFO()
	sensoriRegistro("avvio automatico: temperatura non arrivata dopo 60 s (motivo: " + motivo + ")")
}

// URL ufficiale per scaricare HWiNFO (il pulsante "Come avere le temperature"): fisso, mai un indirizzo dalla pagina.
const hwinfoSitoDownload = "https://www.hwinfo.com/download/"

// apriSitoHwinfo: apre la pagina ufficiale di HWiNFO nel browser, come utente normale (openURL).
func apriSitoHwinfo() string {
	openURL(hwinfoSitoDownload)
	return "ok"
}

// statoHwinfoAuto: per la riga delle Impostazioni.
func statoHwinfoAuto() map[string]interface{} {
	sistemato := hwinfoSistemato()
	agg := hwinfoAggiornamento(false) // giro 5 (G5-05): c'è un HWiNFO più nuovo della copia, con la firma giusta
	return map[string]interface{}{"trovato": hwinfoTrovato(), "auto": hwinfoAutoAcceso(),
		"sistemato": sistemato, "sistemabile": !sistemato && elevato() && hwinfoDaSistemare() != "",
		"aggiornabile": agg.mostra}
}
