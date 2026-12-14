package main

// Installazione e disinstallazione silenziose (Microsoft Store), vedi installa/silenzioso.go:
//
//	TassoSetup.exe /S                 come la pagina se premi sempre "Avanti" (stessa cartella,
//	                                  stessi programmi, stessa lingua), senza finestre né domande
//	Disinstalla Tasso.exe /S          toglie tutti i programmi (impostazioni e Portachiavi in
//	                                  %LOCALAPPDATA% restano; modelli e file riscaricabili vanno via)
//
// Codici d'uscita (Microsoft Store): 0 riuscito, 3010 riuscito ma serve il riavvio (un file vecchio
// ancora in uso si cancella al prossimo avvio di Windows), 1618 Tasso Setup è già aperto, 1 Tasso Zip
// o Tasso PDF aperti o Tasso che lavora (niente cambiato), 1603 altro errore (nel diario il motivo).
// Stesso motore della pagina: Installa e DisinstallaCon, con le stesse regole. Un programma aperto
// non si chiude mai a forza: Tasso con "Tasso.exe --chiudi" (rifiuta se sta lavorando), Tasso Zip e
// Tasso PDF aperti = non riuscito (potrebbero avere lavoro non salvato).

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"

	"tassosetup/installa"
	"tassosetup/pacco"
	"tassosetup/testi"
)

// prendiMutexSilenzioso: una sola copia di Tasso Setup alla volta (come aggiornaSilenzioso).
func prendiMutexSilenzioso() (windows.Handle, bool) {
	mn, _ := windows.UTF16PtrFromString(nomeMutex)
	h, err := windows.CreateMutex(nil, true, mn)
	if err == windows.ERROR_ALREADY_EXISTS || err == windows.ERROR_ACCESS_DENIED || h == 0 {
		if h != 0 {
			windows.CloseHandle(h)
		}
		installa.Diario("modo silenzioso: Tasso Setup è già aperto su questo PC (mutex: %v)", err)
		return 0, false
	}
	return h, true
}

// installaSilenziosa: TassoSetup.exe /S.
func installaSilenziosa() (codice int) {
	defer func() {
		if r := recover(); r != nil {
			installa.Diario("installazione silenziosa: errore grave: %v", r)
			codice = installa.UscitaErroreGenerico
		}
	}()
	if !pacco.Pieno {
		return installa.UscitaErroreGenerico // il disinstallatore non ha i programmi dentro
	}
	e, err := installa.LeggiElenco(pacco.Sorgente())
	if err != nil {
		installa.Diario("installazione silenziosa: elenco dei programmi non letto: %v", err)
		return installa.UscitaErroreGenerico
	}
	elenco = e
	h, ok := prendiMutexSilenzioso()
	if !ok {
		return installa.UscitaGiaAperto
	}
	defer windows.CloseHandle(h)

	// come la pagina (goAvvio): se è già installato la stessa cartella, altrimenti quella di base
	cartella := installa.CartellaPredefinita(programFiles())
	var st *installa.Stato // quello che vede la pagina (installato secondo il registro)
	if b, ok := installa.Installato(reg); ok {
		if s, _ := installa.LeggiStato(b); s != nil {
			st, cartella = s, b
		}
	}
	if err := installa.ControllaCartellaWin(cartella, cartellaWindows()); err != nil {
		installa.Diario("installazione silenziosa: cartella %s non valida: %v", cartella, err)
		return installa.UscitaErroreGenerico
	}
	// come goInstalla: sempre una cartella sua (...\Tasso), e mai tornare indietro con quello che c'è lì
	base := filepath.Clean(installa.CartellaDedicata(cartella, infoCartella))
	inBase, _ := installa.LeggiStato(base)
	scelti, tieni, err := installa.ScelteSilenziose(st, inBase, e, versioneTasso(base))
	if errors.Is(err, installa.ErrNienteDaInstallare) {
		// già tutto installato in una versione più nuova: i programmi ci sono, niente da cambiare
		installa.Diario("installazione silenziosa: %v", err)
		return installa.UscitaFatto
	}
	if err != nil {
		installa.Diario("installazione silenziosa: %v", err)
		return installa.UscitaErroreGenerico
	}
	l := L()
	if st == nil {
		// Tasso tolto tenendo i dati: HKCU\Software\Tasso\Lingua è rimasta apposta (la scelta della
		// persona). Reinstallando con /S vale quella, non la lingua di Windows (sorpresa-11).
		if v := conUtenteSessione(&installa.Installatore{Registro: reg}).LeggiLingua(); testi.Valida(v) {
			l = v
		}
	}
	desktop := false
	if st != nil {
		if testi.Valida(st.Lingua) {
			l = st.Lingua
		}
		desktop = installa.DesktopUsato(st, desktopPubblico()) // il Desktop resta com'era
	}
	lingua.Store(l)
	o := installa.Opzioni{Base: base, Componenti: scelti, Desktop: desktop, Lingua: l,
		CartellaMenu: menuStart(), CartellaDesktop: desktopPubblico(), TieniDisinstallatore: tieni,
		// sopra un'installazione che c'è già la lingua scelta dalla persona resta com'è
		LinguaGiaScelta: st != nil}
	installa.Diario("installazione silenziosa di %v in %s", scelti, base)
	codice, motivo, riavvio := eseguiInstallazione(o, false, func(string, int, bool) {})
	installa.Diario("installazione silenziosa finita: codice %d %s (riavvio: %v)", codice, motivo, riavvio)
	if codice == installa.UscitaFatto && o.Desktop {
		aggiornaCollegamentoVecchio(base) // come installaInFondo
	}
	if codice == installa.UscitaFatto && riavvio {
		return installa.UscitaRiavvio
	}
	// Zip o PDF aperti, o Tasso che sta lavorando: niente è cambiato, si riprova dopo (codice a parte)
	inUso := motivo != "" && (motivo == testi.T(L(), "aggs_aperti") || motivo == testi.T(L(), "tasso_occupato"))
	return installa.UscitaStore(codice, inUso)
}

// disinstallaSilenziosa: Disinstalla Tasso.exe /S (o TassoSetup.exe --disinstalla /S).
func disinstallaSilenziosa() (codice int) {
	defer func() {
		if r := recover(); r != nil {
			installa.Diario("disinstallazione silenziosa: errore grave: %v", r)
			codice = installa.UscitaErroreGenerico
		}
	}()
	h, ok := prendiMutexSilenzioso()
	if !ok {
		return installa.UscitaGiaAperto
	}
	defer windows.CloseHandle(h)
	// la cartella come main (modoDisins)
	me, _ := os.Executable()
	base := filepath.Dir(me)
	st, _ := installa.LeggiStato(base)
	if st == nil {
		if b, ok := installa.Installato(reg); ok {
			base = b
			st, _ = installa.LeggiStato(base)
		}
	}
	if st == nil {
		installa.Diario("disinstallazione silenziosa: non trovo un'installazione di Tasso Setup")
		return installa.UscitaErroreGenerico
	}
	base = filepath.Clean(base)
	baseDisins = base
	if testi.Valida(st.Lingua) {
		lingua.Store(st.Lingua)
	}
	togli := installa.ScelteDisinstallaSilenziosa(st, preScelti)
	if len(togli) == 0 {
		installa.Diario("disinstallazione silenziosa: niente da togliere")
		return installa.UscitaErroreGenerico
	}
	viaTasso := installa.TogliTasso(st, togli)
	installa.Diario("disinstallazione silenziosa di %v da %s (via Tasso: %v)", togli, base, viaTasso)
	if installa.ComeSistema(sidMio()) {
		// SCCM, Intune...: gira come SYSTEM, senza il profilo di chi usa il PC. Lo dico com'è.
		installa.Diario("disinstallazione fatta dal sistema (SYSTEM): le impostazioni di Windows cambiate dagli utenti (salvate nei loro profili) non si possono rimettere da qui, e i loro dati in %%LOCALAPPDATA%% (impostazioni, Portachiavi, modelli del traduttore) restano. Per rimetterle: \"Togli Tasso dal PC\" dentro Tasso, da ogni account, prima di disinstallare.")
	}
	// Tasso Zip e Tasso PDF aperti: mai chiusi a forza (lavoro non salvato), come l'aggiornamento silenzioso
	for _, a := range programmiAperti(base, togli) {
		if a.nome != "Tasso" {
			installa.Diario("disinstallazione silenziosa: %s è aperto, non tolgo niente", a.nome)
			return installa.UscitaInUso
		}
	}
	// come goPreparaDisinstalla: prima Tasso (si chiude bene con --chiudi, rifiuta se lavora), poi
	// Tasso toglie le sue cose (--togli-silenzioso); se rifiuta non tolgo niente
	if viaTasso && len(preScelti) == 0 {
		eraAperto := tassoGira(base)
		if eraAperto && !chiudiProgrammi(base, []installa.Componente{installa.Gaming, installa.Ufficio}) {
			installa.Diario("disinstallazione silenziosa: Tasso non si chiude (sta lavorando?), non tolgo niente")
			return installa.UscitaInUso
		}
		avvisi, err := pulisciTasso(base)
		if err != nil {
			installa.Diario("disinstallazione silenziosa: Tasso non ha tolto le sue cose: %v", err)
			if eraAperto {
				riapriTasso(base)
			}
			return installa.UscitaInUso
		}
		for _, a := range avvisi {
			installa.Diario("avviso di Tasso: %s", a)
		}
	}
	if len(programmiAperti(base, togli)) > 0 && !chiudiProgrammi(base, togli) {
		installa.Diario("disinstallazione silenziosa: un programma non si chiude, non tolgo niente")
		return installa.UscitaInUso
	}
	chiudiAiutanti(base, togli, nil, nil)
	in := &installa.Installatore{Registro: reg, TogliFile: togliFile, CreaCollegamento: creaCollegamento,
		DestinazioneCollegamento: destinazioneCollegamento, CartellaDatiUtente: datiLocaliUtente, CancellaAlRiavvio: cancellaAlRiavvio, TogliAttivita: togliAttivitaTasso,
		MeteCopieGiochi: meteCopieGiochi}
	conUtenteSessione(in)
	// impostazioni e Portachiavi restano; i file riscaricabili (modelli del traduttore, llama-server,
	// DLL) vanno via sempre: disinstallazione pulita (Microsoft Store 10.2.7)
	r, err := in.DisinstallaCon(base, togli, installa.OpzioniDisinstalla{TogliDati: false, TassoGiaPulito: true,
		TogliRiscaricabili: true, CartellaLavoroTasso: installa.CartellaPredefinita(programFiles()),
		CartelleCollegamenti: []string{menuStart(), desktopPubblico()}})
	aggiornaIcone()
	if err != nil {
		installa.Diario("disinstallazione silenziosa NON riuscita: %v", err)
	} else {
		if viaTasso {
			togliCollegamentoVecchio(base)
		}
		installa.Diario("disinstallazione silenziosa: tutto tolto %v, non tolti %q, al riavvio %q", r.TuttoTolto, r.NonTolti, r.AlRiavvio)
	}
	codice = installa.EsitoDisinstallaSilenziosa(r, err)
	if codice == installa.UscitaFatto && r.TuttoTolto {
		togliCartellaLavoro(cartellaLav) // come all'uscita della pagina (tuttoToltoPulito)
	}
	cancellaAllUscita()
	return installa.UscitaStore(codice, false)
}

// argomentiSilenziosi: c'è /S (o /s, /silent, --silenzioso) fra gli argomenti.
func argomentiSilenziosi(args []string) bool {
	for _, a := range args {
		if installa.ArgSilenzioso(a) {
			return true
		}
	}
	return false
}
