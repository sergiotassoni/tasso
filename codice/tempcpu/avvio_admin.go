package tempcpu

import (
	"errors"
	"strings"
)

// Giro 4 bis (3.3.2, Sergio: "niente richiesta di Windows a ogni avvio"). HWiNFO chiede i permessi
// da amministratore: aperto come un doppio clic (openUser) fa comparire la finestra di Windows (UAC)
// ogni volta. Tasso è già amministratore, quindi può aprirlo lui senza finestra, ma SOLO se nessun
// utente normale può cambiare quel file prima che parta:
//   - il file è dentro la cartella Programmi vera (chiesta a Windows) e
//   - il file, la sua cartella e tutte le cartelle sopra fino a Programmi compresa hanno permessi da
//     amministratore (proprietario Amministratori/SYSTEM/TrustedInstaller, nessun altro può scrivere,
//     cancellare, rinominare o cambiare i permessi) e
//   - la firma di HWiNFO è valida, controllata subito prima, con il file bloccato fino all'avvio.
// Altrimenti si apre come sempre (openUser: Windows chiede e decide l'utente). Mai con i permessi di
// Tasso un file in una cartella che l'utente può cambiare (Desktop, Download, una copia portatile...).
// Qui la parte che decide, senza Windows (go test ./tempcpu/).

// Come aprire HWiNFO.
const (
	AvvioUtente  = "utente"  // come un doppio clic dell'utente (Windows chiede il permesso)
	AvvioDiretto = "diretto" // Tasso lo apre con i suoi permessi (niente finestra di Windows)
)

// percorsoWin: un percorso di Windows assoluto con la lettera del disco ("C:\..."), pulito, diviso
// nei suoi pezzi. ok=false per tutto quello che potrebbe ingannare il confronto: "..", ".", pezzi
// vuoti, prefissi \\?\ o \\server, flussi (":" dopo la lettera), pezzi che finiscono con punto o spazio
// (Windows li toglie), virgolette, caratteri jolly o di controllo.
func percorsoWin(p string) (pezzi []string, ok bool) {
	p = strings.ReplaceAll(p, "/", `\`)
	if len(p) < 3 || p[1] != ':' || p[2] != '\\' {
		return nil, false
	}
	c := p[0] | 0x20
	if c < 'a' || c > 'z' {
		return nil, false
	}
	if strings.ContainsAny(p[2:], ":\"*?<>|") {
		return nil, false
	}
	for _, r := range p {
		if r < 0x20 {
			return nil, false
		}
	}
	pezzi = []string{strings.ToUpper(p[:2])}
	resto := strings.TrimSuffix(p[3:], `\`)
	if resto == "" {
		return pezzi, true
	}
	for _, s := range strings.Split(resto, `\`) {
		if s == "" || s == "." || s == ".." || strings.HasSuffix(s, ".") || strings.HasSuffix(s, " ") {
			return nil, false
		}
		pezzi = append(pezzi, s)
	}
	return pezzi, true
}

func unisciWin(pezzi []string) string {
	if len(pezzi) == 1 {
		return pezzi[0] + `\`
	}
	return strings.Join(pezzi, `\`)
}

// CatenaDaControllare: i percorsi i cui permessi devono essere da amministratore perché exe si possa
// aprire con i permessi di Tasso: exe, la sua cartella e tutte quelle sopra fino alla base (Programmi)
// compresa, in quest'ordine. nil se exe non è dentro una delle basi (almeno una cartella sotto la base:
// un exe messo direttamente in Programmi no) o se un percorso non è pulito.
func CatenaDaControllare(exe string, basi []string) []string {
	pe, ok := percorsoWin(exe)
	if !ok {
		return nil
	}
	for _, b := range basi {
		pb, ok := percorsoWin(b)
		if !ok || len(pb) < 2 || len(pe) < len(pb)+2 {
			continue
		}
		dentro := true
		for i := range pb {
			if !strings.EqualFold(pb[i], pe[i]) {
				dentro = false
				break
			}
		}
		if !dentro {
			continue
		}
		var out []string
		for n := len(pe); n >= len(pb); n-- {
			out = append(out, unisciWin(pe[:n]))
		}
		return out
	}
	return nil
}

// ComeAvviare: AvvioDiretto solo se Tasso è amministratore, exe è dentro una base (Programmi vera) e
// protetto dice sì per ogni percorso della catena; se no AvvioUtente. La firma si controlla dopo,
// subito prima dell'avvio (se manca, niente avvio diretto).
func ComeAvviare(exe string, basi []string, admin bool, protetto func(string) bool) string {
	if !admin || protetto == nil {
		return AvvioUtente
	}
	catena := CatenaDaControllare(exe, basi)
	if len(catena) == 0 {
		return AvvioUtente
	}
	for _, p := range catena {
		if !protetto(p) {
			return AvvioUtente
		}
	}
	return AvvioDiretto
}

// Errori di CopiaVerificata.
var (
	ErrFirmaSorgente = errors.New("la firma dell'HWiNFO da copiare non è quella di HWiNFO")
	ErrCartella      = errors.New("la cartella protetta per HWiNFO non si prepara")
	ErrCopia         = errors.New("la copia di HWiNFO non è riuscita")
	ErrFirmaCopia    = errors.New("la copia di HWiNFO non ha la firma giusta o i permessi giusti")
	ErrMetti         = errors.New("la copia nuova di HWiNFO non è andata al suo posto")
	ErrCopiaRimasta  = errors.New("la copia di HWiNFO non andava bene e non si è potuta togliere")
)

// PassiCopia: i passi veri (Windows) di "Sistema HWiNFO" (e di "Aggiorna la copia di HWiNFO"), dati
// da chi chiama; nei test sono finti.
//
// Giro 5 (G5-04, G5-05): la copia si scrive come file NUOVO accanto (HWiNFO64.exe.tasso) e si
// controlla lì (firma e permessi); solo dopo i controlli va al posto di HWiNFO64.exe (Metti). Così una
// copia vecchia già sistemata resta com'è finché la nuova non è a posto, e se la nuova non va bene si
// toglie solo lei. FirmaCopia restituisce chiudi, che chiude DAVVERO il file (prima la funzione della
// firma rimetteva solo il timer: il file restava aperto senza condivisione per la cancellazione e
// TogliCopia falliva in silenzio). TogliCopia dice se è riuscita: se no il messaggio lo dice.
type PassiCopia struct {
	FirmaSorgente   func() (libera func(), err error) // firma dell'originale, che resta bloccato fino alla fine della copia
	PreparaCartella func() error                      // cartella protetta (permessi da amministratore) controllata PRIMA e pronta
	Copia           func() error                      // file nuovo accanto (HWiNFO64.exe.tasso), scritto tutto
	FirmaCopia      func() (chiudi func(), err error) // firma della copia nuova; chiudi chiude davvero il file
	PermessiCopia   func() error                      // permessi della copia nuova e della catena (ComeAvviare = diretto)
	Metti           func() error                      // la copia nuova al posto di HWiNFO64.exe (file chiuso)
	TogliCopia      func() error                      // se la copia nuova non va bene: via (solo lei)
}

// CopiaVerificata: copia HWiNFO nella cartella protetta e la tiene solo se la copia ha la firma giusta
// e i permessi giusti. L'originale non si tocca mai; una copia di prima resta finché la nuova non è
// controllata.
func CopiaVerificata(p PassiCopia) error {
	libera, err := p.FirmaSorgente()
	if err != nil || libera == nil {
		return ErrFirmaSorgente
	}
	defer libera()
	if p.PreparaCartella() != nil {
		return ErrCartella
	}
	via := func(e error) error {
		if p.TogliCopia() != nil {
			return ErrCopiaRimasta
		}
		return e
	}
	if p.Copia() != nil {
		return via(ErrCopia)
	}
	chiudi, err := p.FirmaCopia()
	if err != nil || chiudi == nil {
		if chiudi != nil {
			chiudi()
		}
		return via(ErrFirmaCopia)
	}
	permessi := p.PermessiCopia() // con il file ancora bloccato dal controllo della firma
	chiudi()                      // chiuso davvero: si può spostare o cancellare
	if permessi != nil {
		return via(ErrFirmaCopia)
	}
	if p.Metti() != nil {
		return via(ErrMetti)
	}
	return nil
}

// Versione: la versione di un exe (VS_FIXEDFILEINFO: quattro numeri, es. 8.16.0.5600).
type Versione [4]uint16

// PiuNuova: a è più nuova di b. Una versione tutta a zero (non letta) non è mai più nuova.
func PiuNuova(a, b Versione) bool {
	if a == (Versione{}) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

// AggiornaCopia (giro 5, G5-05): cosa fare con la copia sistemata quando l'HWiNFO dell'utente (Desktop,
// Download, Documenti o installato) è più nuovo e ha la firma valida:
//   - mostra: nelle Impostazioni il pulsante "Aggiorna la copia di HWiNFO";
//   - daSolo: Tasso la aggiorna da solo, con la stessa procedura sicura, perché HWiNFO non gira (se gira
//     dalla copia non si può sostituire; quello dell'utente non si chiude da solo).
//
// Mai senza la copia, senza i permessi da amministratore o con la firma non valida.
func AggiornaCopia(copia bool, verCopia, verUtente Versione, firmaUtente, admin, hwinfoGira bool) (mostra, daSolo bool) {
	if !copia || !admin || !firmaUtente || !PiuNuova(verUtente, verCopia) {
		return false, false
	}
	return true, !hwinfoGira
}

// DaRiaprire (giro 5, G5-06): l'HWiNFO da aprire quando Tasso riapre HWiNFO (memoria scaduta dopo 12
// ore, tocco con HWiNFO acceso senza dati, avvio): se c'è la copia sistemata e si può aprire senza la
// richiesta di Windows, SEMPRE la copia; se no quello di prima.
func DaRiaprire(prima, copia string, copiaDiretta bool) string {
	if copia != "" && copiaDiretta {
		return copia
	}
	return prima
}

// ChiaviPer (giro 5, ⚪-6): le chiavi da scrivere nell'INI. Solo la copia sistemata da Tasso (il suo
// INI è di Tasso, l'utente non lo usa) parte a icona (ChiaviINIAuto); l'INI di un HWiNFO dell'utente
// (Desktop, installato) riceve solo ChiaviINI: se poi l'utente lo apre a mano, si apre come sempre.
func ChiaviPer(copiaTasso bool) [][2]string {
	if copiaTasso {
		return ChiaviINIAuto
	}
	return ChiaviINI
}

// StessoFile (giro 5, ⚪-4): due percorsi di Windows sono lo stesso file (maiuscole e minuscole non
// contano). Percorsi non puliti: no.
func StessoFile(a, b string) bool {
	pa, ok := percorsoWin(a)
	if !ok {
		return false
	}
	pb, ok := percorsoWin(b)
	if !ok || len(pa) != len(pb) {
		return false
	}
	for i := range pa {
		if !strings.EqualFold(pa[i], pb[i]) {
			return false
		}
	}
	return true
}

// DentroCartella (giro 5, ⚪-4): il file p è dentro la cartella dir (a qualsiasi livello).
func DentroCartella(p, dir string) bool {
	pp, ok := percorsoWin(p)
	if !ok {
		return false
	}
	pd, ok := percorsoWin(dir)
	if !ok || len(pp) <= len(pd) {
		return false
	}
	for i := range pd {
		if !strings.EqualFold(pp[i], pd[i]) {
			return false
		}
	}
	return true
}
