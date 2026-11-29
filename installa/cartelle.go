package installa

import (
	"os"
	"path/filepath"
	"strings"
)

// Nomi delle sottocartelle e dei file fissi.
const (
	CartellaZip           = "Tasso Zip"
	CartellaPDF           = "Tasso PDF"
	CartellaStudio        = "Tasso Studio"
	CartellaStudioVecchia = "Tasso Cattura" // Tasso Studio fino alla 1.0.3 (ProgStudioVecchio)
	NomeDisinstalla       = "Disinstalla Tasso.exe"
	cartellaNuovi         = ".tasso-setup-nuovo"   // file nuovi in arrivo (poi rinominati al loro posto)
	cartellaScarto        = ".tasso-setup-via"     // .tasso-setup-nuovo rinominata a installazione finita, da cancellare
	cartellaVecchi        = ".tasso-setup-vecchio" // file sostituiti (tenuti fino alla fine per tornare indietro)
	CartellaTassoStd      = "Tasso"
)

// CartellaPredefinita: C:\Program Files\Tasso (programFiles arriva da Windows).
func CartellaPredefinita(programFiles string) string {
	return filepath.Join(programFiles, CartellaTassoStd)
}

// CartellaDi dice dove va un programma: Tasso e il disinstallatore nella cartella
// scelta, Zip, PDF e Studio in una loro sottocartella (Tasso Cattura, il nome di prima di Studio,
// nella sua: "Tasso Cattura").
func CartellaDi(base string, p Programma) string {
	switch p {
	case ProgZip:
		return filepath.Join(base, CartellaZip)
	case ProgPDF:
		return filepath.Join(base, CartellaPDF)
	case ProgStudio:
		return filepath.Join(base, CartellaStudio)
	case ProgStudioVecchio:
		return filepath.Join(base, CartellaStudioVecchia)
	}
	return base
}

// Codici degli errori sulla cartella: sono anche le chiavi dei testi tradotti.
const (
	ErrCartVuota      = "cart_vuota"
	ErrCartNonAssol   = "cart_non_assoluta"
	ErrCartCaratteri  = "cart_caratteri"
	ErrCartRadice     = "cart_radice"
	ErrCartWindows    = "cart_windows"
	ErrCartLunga      = "cart_lunga"
	ErrCartNomeRiserv = "cart_nome_riservato"
)

// ErroreCartella ha un codice da tradurre.
type ErroreCartella struct{ Codice string }

func (e *ErroreCartella) Error() string { return "cartella non valida: " + e.Codice }

var nomiRiservati = map[string]bool{"CON": true, "PRN": true, "AUX": true, "NUL": true}

func init() {
	for _, n := range "123456789" {
		nomiRiservati["COM"+string(n)] = true
		nomiRiservati["LPT"+string(n)] = true
	}
}

// ControllaCartellaWin controlla una cartella scritta alla maniera di Windows
// (C:\Program Files\Tasso). È solo testo: si prova anche su Linux.
// windows è la cartella di Windows (es. C:\Windows): dentro non si installa.
func ControllaCartellaWin(p, windows string) error {
	p = strings.TrimSpace(p)
	if p == "" {
		return &ErroreCartella{ErrCartVuota}
	}
	if len(p) > 180 {
		return &ErroreCartella{ErrCartLunga}
	}
	if len(p) < 3 || !(p[0] >= 'A' && p[0] <= 'Z' || p[0] >= 'a' && p[0] <= 'z') || p[1] != ':' || p[2] != '\\' {
		return &ErroreCartella{ErrCartNonAssol} // anche \\server\condivisa: niente cartelle di rete
	}
	resto := strings.TrimRight(p[3:], `\`)
	if resto == "" {
		return &ErroreCartella{ErrCartRadice}
	}
	for _, parte := range strings.Split(resto, `\`) {
		if parte == "" || parte == "." || parte == ".." {
			return &ErroreCartella{ErrCartCaratteri}
		}
		if strings.ContainsAny(parte, `<>:"/|?*`) || strings.HasSuffix(parte, " ") || strings.HasSuffix(parte, ".") {
			return &ErroreCartella{ErrCartCaratteri}
		}
		for _, r := range parte {
			if r < 32 {
				return &ErroreCartella{ErrCartCaratteri}
			}
		}
		nome := strings.ToUpper(parte)
		if i := strings.IndexByte(nome, '.'); i >= 0 {
			nome = nome[:i]
		}
		if nomiRiservati[strings.TrimSpace(nome)] {
			return &ErroreCartella{ErrCartNomeRiserv}
		}
	}
	if w := strings.TrimRight(windows, `\`); w != "" {
		pl, wl := strings.ToLower(strings.TrimRight(p, `\`)), strings.ToLower(w)
		if pl == wl || strings.HasPrefix(pl, wl+`\`) {
			return &ErroreCartella{ErrCartWindows}
		}
	}
	return nil
}

// DentroProgrammi dice se la cartella è dentro Programmi (consigliato: lì solo gli
// amministratori possono cambiare i file, e Tasso usa sempre C:\Program Files\Tasso).
func DentroProgrammi(p, programFiles string) bool {
	pl := strings.ToLower(strings.TrimRight(p, `\/`))
	pf := strings.ToLower(strings.TrimRight(programFiles, `\/`))
	return pf != "" && strings.HasPrefix(pl, pf+string(filepath.Separator))
}

// nomeSicuro: un nome di file relativo, senza "..", senza percorso assoluto.
func nomeSicuro(n string) bool {
	if n == "" || strings.ContainsAny(n, ":\x00") || strings.HasPrefix(n, "/") || strings.HasPrefix(n, `\`) {
		return false
	}
	for _, parte := range strings.FieldsFunc(n, func(r rune) bool { return r == '/' || r == '\\' }) {
		if parte == ".." || parte == "." {
			return false
		}
	}
	return true
}

// percorsoFile unisce cartella e nome (con / nell'elenco) in modo sicuro.
func percorsoFile(dir, nome string) (string, bool) {
	if !nomeSicuro(nome) {
		return "", false
	}
	return filepath.Join(dir, filepath.FromSlash(strings.ReplaceAll(nome, `\`, "/"))), true
}

// InfoCartella: cosa c'è in una cartella (per CartellaDedicata).
type InfoCartella struct {
	Esiste  bool // la cartella c'è
	Vuota   bool // c'è ed è vuota
	DiTasso bool // dentro c'è già Tasso (tasso-setup.json o Tasso.exe)
	// SoloResti: dentro ci sono solo resti di un Tasso disinstallato (vedi SoloRestiTasso), per
	// esempio la cartella "lavoro" ancora occupata che Windows cancella al prossimo riavvio.
	SoloResti bool
}

// CartellaDedicata: la cartella dove va davvero Tasso. Tasso va sempre in una cartella sua
// (...\Tasso): l'aggiornamento e la disinstallazione toccano solo le cose di Tasso, e una
// cartella condivisa (C:\Program Files, D:\Giochi) non deve mai diventare "la cartella di Tasso".
// La cartella scelta resta com'è solo se è già quella di Tasso, oppure se si chiama Tasso ed è
// vuota (o non c'è ancora), o se si chiama Tasso e dentro ci sono solo resti di un Tasso
// disinstallato (reinstallazione subito dopo una disinstallazione, prima del riavvio: senza,
// Tasso finirebbe in C:\Program Files\Tasso\Tasso). Altrimenti si aggiunge \Tasso.
func CartellaDedicata(p string, info func(string) InfoCartella) string {
	p = strings.TrimRight(strings.TrimSpace(p), `\/`)
	if p == "" {
		return p
	}
	i := info(p)
	if i.DiTasso {
		return p
	}
	if strings.EqualFold(filepathBaseWin(p), CartellaTassoStd) && (!i.Esiste || i.Vuota || i.SoloResti) {
		return p
	}
	return p + `\` + CartellaTassoStd
}

// filepathBaseWin: l'ultima parte di un percorso di Windows (anche su Linux, nei test).
func filepathBaseWin(p string) string {
	p = strings.TrimRight(p, `\/`)
	if i := strings.LastIndexAny(p, `\/`); i >= 0 {
		return p[i+1:]
	}
	return p
}

// InfoCartellaDisco: InfoCartella letta dal disco.
func InfoCartellaDisco(p string) InfoCartella {
	var i InfoCartella
	voci, err := os.ReadDir(p)
	if err != nil {
		fi, e := os.Lstat(p)
		i.Esiste = e == nil && fi.IsDir()
		return i
	}
	i.Esiste, i.Vuota = true, len(voci) == 0
	for _, v := range voci {
		n := strings.ToLower(v.Name())
		if n == FileStato || n == "tasso.exe" {
			i.DiTasso = true
		}
	}
	i.SoloResti = !i.Vuota && !i.DiTasso && SoloRestiTasso(voci)
	return i
}

// nomiRestiTasso: quello che può restare nella cartella di Tasso dopo la disinstallazione (file
// ancora occupati, da cancellare al riavvio). Mai Tasso.exe né tasso-setup.json.
var nomiRestiTasso = func() map[string]bool {
	m := map[string]bool{cartellaNuovi: true, cartellaVecchi: true, cartellaScarto: true, fileInCorso: true,
		strings.ToLower(FileStato + ".tmp"): true, "versione": true, "license": true, "licenze.txt": true,
		"licenses.txt": true, strings.ToLower(NomeDisinstalla): true,
		strings.ToLower(CartellaZip): true, strings.ToLower(CartellaPDF): true,
		strings.ToLower(CartellaStudio): true, strings.ToLower(CartellaStudioVecchia): true}
	for _, d := range SottocartelleTasso {
		m[d] = true
	}
	for _, f := range ResiduiAggiornamentoTasso {
		m[strings.ToLower(f)] = true
	}
	for _, f := range FileDiTassoNellaCartella {
		m[strings.ToLower(f)] = true
	}
	return m
}()

// SoloRestiTasso: le voci di una cartella sono tutte resti di Tasso (nomiRestiTasso o *.vecchio-N).
func SoloRestiTasso(voci []os.DirEntry) bool {
	if len(voci) == 0 {
		return false
	}
	for _, v := range voci {
		n := strings.ToLower(v.Name())
		if !nomiRestiTasso[n] && !strings.Contains(n, ".vecchio-") {
			return false
		}
	}
	return true
}

// ErrCartNonSicura: fuori da Programmi, una cartella che un utente normale potrebbe cambiare
// (non vuota, non degli amministratori, dentro una cartella di un utente, o un collegamento).
const ErrCartNonSicura = "cart_non_sicura"

// ErrCartSenzaPermessi: disco senza permessi (FAT32, exFAT) e cartella che c'è già, non vuota e
// non di Tasso: lì chiunque può aver messo dei file, e non si possono proteggere.
const ErrCartSenzaPermessi = "cart_senza_permessi"

// SicurezzaCartella: cosa si sa della cartella scelta fuori da Programmi (letto da Windows).
type SicurezzaCartella struct {
	Esiste            bool // la cartella c'è già
	Vuota             bool // c'è ed è vuota
	DiTasso           bool // dentro c'è già un'installazione (tasso-setup.json)
	Collegamento      bool // è un collegamento o una giunzione (porterebbe altrove)
	ProprietarioAdmin bool // proprietario: Amministratori, SYSTEM o TrustedInstaller
	AntenatiAdmin     bool // tutte le cartelle sopra che esistono (tranne la radice del disco) sono degli amministratori
	SenzaPermessi     bool // il disco non ha permessi (FAT32, exFAT): proprietario e permessi non esistono
}

// DecidiCartellaSicura: fuori da Programmi Tasso.exe (sempre amministratore) e il disinstallatore
// devono stare in una cartella che nessun utente normale può cambiare:
//   - cartella nuova: si crea già protetta (proprietario Amministratori), purché le cartelle sopra
//     siano degli amministratori (altrimenti chi le possiede potrebbe spostarla e metterne un'altra);
//   - cartella che c'è già con un'installazione di Tasso: va bene (aggiornamento), e si rimettono
//     proprietario e permessi giusti anche ai file dentro;
//   - un'altra cartella che c'è già: solo se è vuota, degli amministratori e con le cartelle sopra
//     degli amministratori (una cartella "Tasso" creata prima da un utente resterebbe sua).
//
// crea = true se la cartella va creata.
func DecidiCartellaSicura(s SicurezzaCartella) (crea bool, err error) {
	if s.Collegamento {
		return false, &ErroreCartella{ErrCartNonSicura}
	}
	if s.SenzaPermessi {
		// FAT32/exFAT (chiavette, dischi esterni): non ci sono proprietari né permessi da
		// controllare o mettere. Va bene una cartella nuova, vuota o già di Tasso (l'installatore
		// avvisa che chiunque può cambiare i file); un'altra cartella con dentro altro no.
		switch {
		case !s.Esiste:
			return true, nil
		case s.DiTasso, s.Vuota:
			return false, nil
		}
		return false, &ErroreCartella{ErrCartSenzaPermessi}
	}
	if !s.Esiste {
		if !s.AntenatiAdmin {
			return false, &ErroreCartella{ErrCartNonSicura}
		}
		return true, nil
	}
	if s.DiTasso {
		return false, nil
	}
	if !s.Vuota || !s.ProprietarioAdmin || !s.AntenatiAdmin {
		return false, &ErroreCartella{ErrCartNonSicura}
	}
	return false, nil
}
