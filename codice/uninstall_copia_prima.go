package main

// RECENSIONE-3, R3-3: togliendo Tasso dal disinstallatore (App e funzionalità), se Windows non
// lascia rimettere qualcosa com'era la disinstallazione va avanti (F20-1). Prima però i valori di
// com'era non si devono perdere: la foto di Windows (settings.json, Snapshot), i programmi
// all'avvio da rimettere (StartupOrig) e i valori salvati dalle modalità e dal profilo
// (HKCU\Software\Tasso\PrimaDelleModalita e PrimaDelProfilo), che dopo si cancellano. Vanno in un
// file che "Togli Tasso" porta in Documenti con le altre copie di sicurezza.
// Giro 14 (G14-02): anche SilenziosaPrima (3.3.2: il turbo del processore e la ricerca di Windows di
// prima della modalità Silenziosa), che "Togli Tasso" cancella come le altre due.

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows/registry"
)

// cartellaNonRimesse: dove aspetta il file, dentro la cartella dati (salvaCopieDiSicurezza lo
// sposta in Documenti\Tasso - copie di sicurezza\impostazioni non rimesse com'erano).
func cartellaNonRimesse() string { return filepath.Join(appDir, "impostazioni-non-rimesse") }

// nomeNonRimesseDocumenti: il nome della cartella in Documenti.
const nomeNonRimesseDocumenti = "impostazioni non rimesse com'erano"

// msgNonRimesseSalvate: l'avviso che lo dice (sezione "go" delle lingue).
const msgNonRimesseSalvate = "I valori che c'erano prima di Tasso li ho salvati in Documenti > Tasso - copie di sicurezza > impostazioni non rimesse com'erano: servono per rimetterli a mano (o per chi ti aiuta)."

// leggimiNonRimesse: il file che spiega (tradotto con trGo).
const leggimiNonRimesse = "Togliendo Tasso, Windows non ha lasciato rimettere com'erano alcune impostazioni.\nIl file che comincia con impostazioni-di-prima contiene i valori che c'erano prima di Tasso: il piano energetico e i tempi di spegnimento dello schermo e di sospensione (PrimaDelleModalita, SilenziosaPrima e PrimaDelProfilo), il risparmio energetico delle porte USB (AudioUSB), le regolazioni per giocare (gamingPrev), la Privacy (privacy), la foto delle impostazioni di Windows (snapshot) e i programmi all'avvio da rimettere (startupOrig, true = acceso).\nIn \"nonTornate\" c'è cosa non è tornato com'era. Puoi rimettere queste cose a mano in Impostazioni di Windows > Sistema > Alimentazione e in Gestione attività > Avvio, oppure mostrare il file a chi ti aiuta.\nTasso non usa più questo file: puoi cancellarlo quando vuoi."

// chiaviValoriDiPrima (giro 14, G14-02): le chiavi di HKCU con i valori di com'era che "Togli Tasso"
// cancella (uninstall.go): prima vanno nel file per le copie di sicurezza. Nome nel file = ultimo pezzo.
// Giro 15 (G15-01): anche AudioUSB ("L'audio gracchia": il risparmio energetico delle porte USB di prima).
var chiaviValoriDiPrima = []string{`Software\Tasso\PrimaDelleModalita`, chiaveSilenziosa, `Software\Tasso\PrimaDelProfilo`, usbAudioKey}

// valoriChiaveUtente: i valori di una chiave di HKCU (nome -> valore). nil se la chiave non c'è.
func valoriChiaveUtente(percorso string) map[string]interface{} {
	k, err := registry.OpenKey(registry.CURRENT_USER, percorso, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()
	nomi, _ := k.ReadValueNames(-1)
	out := map[string]interface{}{}
	for _, n := range nomi {
		if s, _, err := k.GetStringValue(n); err == nil {
			out[n] = s
		} else if v, _, err := k.GetIntegerValue(n); err == nil {
			out[n] = v
		} else if l, _, err := k.GetStringsValue(n); err == nil {
			out[n] = l
		} else if b, _, err := k.GetBinaryValue(n); err == nil {
			out[n] = b
		}
	}
	return out
}

// salvaNonRimesse scrive impostazioni-di-prima.json (e il file che spiega) nella cartella dati,
// per le copie di sicurezza. true se è scritto. Niente segreti: solo i valori di com'era.
func salvaNonRimesse(nonTornate []string) bool {
	setMu.Lock()
	snap := append(json.RawMessage(nil), settings.Snapshot...)
	snapAt := settings.SnapshotAt
	avvio := map[string]bool{}
	for k, v := range settings.StartupOrig {
		avvio[k] = v
	}
	setMu.Unlock()
	dati := map[string]interface{}{
		"quando":     time.Now().Format(time.RFC3339),
		"versione":   appVersion,
		"nonTornate": nonTornate,
	}
	if len(snap) > 0 && json.Valid(snap) {
		dati["snapshot"], dati["snapshotAt"] = snap, snapAt
	}
	if len(avvio) > 0 {
		dati["startupOrig"] = avvio
	}
	// giro 15 (G15-01): le regolazioni per giocare ancora accese (anche quelle del Boost) e la Privacy
	if g := gamingPrevAccese(); len(g) > 0 {
		dati["gamingPrev"] = g
	}
	if st := caricaPrivacy(); st != nil && len(st.Attive()) > 0 {
		dati["privacy"] = st
	}
	for _, c := range chiaviValoriDiPrima {
		if v := valoriChiaveUtente(c); len(v) > 0 {
			dati[c[strings.LastIndex(c, `\`)+1:]] = v
		}
	}
	b, err := json.MarshalIndent(dati, "", "  ")
	if err != nil {
		return false
	}
	d := cartellaNonRimesse()
	// sicuro_scrittura.go: niente collegamenti o giunzioni nella cartella dati (Tasso è amministratore)
	if creaCartellaApp(d) != nil {
		return false
	}
	nome := "impostazioni-di-prima_" + time.Now().Format("20060102_150405")
	if scriviFileApp(filepath.Join(d, nome+".json"), b, 0o644) != nil {
		return false
	}
	_ = scriviFileApp(filepath.Join(d, "LEGGIMI.txt"), []byte("\ufeff"+strings.ReplaceAll(trGo(leggimiNonRimesse), "\n", "\r\n")), 0o644)
	return true
}

// ciSonoValoriDiPrima: fin331-17 (4) c'è qualcosa di com'era da salvare (foto di Windows, programmi
// all'avvio, valori delle modalità, della Silenziosa o del profilo; dal giro 15 anche porte USB,
// regolazioni per giocare e Privacy). Serve a "Togli Tasso" senza la
// spunta "Rimetti anche…": quei valori dopo si cancellano, quindi vanno con le copie di sicurezza.
func ciSonoValoriDiPrima() bool {
	setMu.Lock()
	c := len(settings.Snapshot) > 0 || len(settings.StartupOrig) > 0
	setMu.Unlock()
	c = c || len(gamingPrevAccese()) > 0 || privacyAttive() > 0 // giro 15 (G15-01)
	for _, k := range chiaviValoriDiPrima {
		c = c || len(valoriChiaveUtente(k)) > 0
	}
	return c
}

// msgSilenziosaTurboRimasto (giro 14, G14-02): la stessa frase dello script (silenziosaRimettiScript).
const msgSilenziosaTurboRimasto = "Modalità Silenziosa: Windows non ha lasciato rimettere com'era il turbo del processore."

// silenziosaTurboRimasto (giro 14, G14-02): dopo "Rimetti com'era" il turbo del processore della
// Silenziosa non è tornato (Undo-Turbo lascia TurboPlan in SilenziosaPrima solo se non ci è riuscito).
func silenziosaTurboRimasto() bool {
	_, ok := valoriChiaveUtente(chiaveSilenziosa)["TurboPlan"]
	return ok
}

// Giro 15 (G15-01): come il turbo della Silenziosa (G14-02), altre cose che "Rimetti com'era" può non
// rimettere senza fermare "Togli Tasso" (ok resta vero), e i cui valori di prima "Togli Tasso" cancella
// subito dopo (AudioUSB nel registro, GamingPrev in settings.json, lo stato della Privacy).
const (
	msgUsbAudioRimasto = "Risparmio energetico delle porte USB: Windows non ha lasciato rimetterlo com'era."
	msgGiocoRimasto    = "Regolazioni per giocare: Windows non ha lasciato rimetterne alcune com'erano."
	msgPrivacyRimasta  = "Privacy: Windows non ha lasciato rimettere com'erano alcune impostazioni."
	msgBoostRimasto    = "Boost: Windows non ha lasciato rimettere tutto com'era."
)

// gamingPrevAccese: i valori di prima delle regolazioni per giocare ancora accese (GamingCmds). Una
// regolazione rimessa bene si spegne (gamingSet); una copia senza la regolazione accesa non conta.
func gamingPrevAccese() map[string][]regPrev {
	setMu.Lock()
	defer setMu.Unlock()
	var out map[string][]regPrev
	for id, on := range settings.GamingCmds {
		if p, ok := settings.GamingPrev[id]; on && ok && len(p) > 0 {
			if out == nil {
				out = map[string][]regPrev{}
			}
			out[id] = append([]regPrev(nil), p...)
		}
	}
	return out
}

// valoriDiPrimaRimasti (giro 15, G15-01): dopo "Rimetti com'era" di "Togli Tasso", cosa non è tornato
// com'era e si perderebbe (le frasi da dire; i valori vanno con salvaNonRimesse).
func valoriDiPrimaRimasti() []string {
	var r []string
	if silenziosaTurboRimasto() {
		r = append(r, msgSilenziosaTurboRimasto)
	}
	if len(valoriChiaveUtente(usbAudioKey)) > 0 {
		r = append(r, msgUsbAudioRimasto)
	}
	if len(gamingPrevAccese()) > 0 {
		r = append(r, msgGiocoRimasto)
	}
	if privacyAttive() > 0 {
		r = append(r, msgPrivacyRimasta)
	}
	return r
}
