package main

// Portachiavi: password salvate sul PC, chiuse con un PIN.
// Doppia protezione: cifratura AES-256-GCM con una chiave ricavata dal PIN (PBKDF2, 310.000 passaggi)
// e sopra la protezione di Windows (DPAPI), così il file copiato su un altro PC o account non si apre.
// Niente internet, niente cloud: il file resta in %LOCALAPPDATA%\Tasso. Se dimentichi il PIN le password
// non si possono recuperare (è il prezzo della sicurezza vera).

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"tasso/autotipo"
)

type vaultEntry struct {
	ID      string `json:"id"`
	Site    string `json:"site"`
	User    string `json:"user"`
	Pw      string `json:"pw"`
	Note    string `json:"note"`
	Changed string `json:"changed"`
	// Compila (vault_compila.go): indirizzi o programmi (es. "accounts.google.com steam.exe"),
	// titolo della finestra facoltativo, sequenza dei tasti e "scrivi lettera per lettera".
	Web  string `json:"web,omitempty"`
	Win  string `json:"win,omitempty"`
	Seq  string `json:"seq,omitempty"`
	Keys bool   `json:"keys,omitempty"`
	// Prima (3.3.5): la password che c'era prima di "Usa e salva" su questa voce. Se il sito non
	// accetta quella nuova, si può ancora copiare la vecchia da "Modifica".
	Prima string `json:"prima,omitempty"`
	// Vecchie: quelle ancora prima (al massimo 4, la più nuova davanti): due "Usa e salva" di fila rifiutati dal
	// sito non devono far perdere la password che vale ancora.
	Vecchie []string `json:"vecchie,omitempty"`
}

type vaultFile struct {
	V     int    `json:"v"`
	Salt  []byte `json:"salt"`
	Iter  int    `json:"iter"`
	Nonce []byte `json:"nonce"`
	Data  []byte `json:"data"`
}

const vaultIter = 310000

var (
	vaultMu      sync.Mutex
	vaultKey     []byte
	vaultSalt    []byte
	vaultItems   []vaultEntry
	vaultTouched time.Time
	vaultTimer   *time.Timer
)

const vaultIdle = 5 * time.Minute

func vaultPath() string { return filepath.Join(appDir, "portachiavi.dat") }

// vaultExists: se Tasso si è chiuso a metà salvataggio, riprende la copia di sicurezza.
func vaultExists() bool {
	if fileExists(vaultPath()) {
		return true
	}
	if fileExists(vaultPath() + ".bak") {
		return rinominaApp(vaultPath()+".bak", vaultPath()) == nil // F20-6: niente giunzioni nel percorso
	}
	return false
}

// I tentativi sbagliati restano salvati: chiudere e riaprire Tasso non dà tentativi in più.
type vaultGuard struct {
	Fails int       `json:"fails"`
	Until time.Time `json:"until"`
}

func guardPath() string { return filepath.Join(appDir, "portachiavi.tentativi") }

// guardChiave: una copia del conto dei tentativi in HKLM (una voce per utente). Lì scrive solo un
// amministratore: un programma qualsiasi dell'utente (o chi è davanti al PC) può cancellare il file
// in AppData, ma non questa copia, quindi i tentativi non ripartono da zero. Se Tasso non ha i
// permessi per scriverla, resta solo il file (come prima): niente si rompe.
const guardChiave = `SOFTWARE\Tasso\Portachiavi`

func guardLeggiReg() (vaultGuard, bool) {
	var g vaultGuard
	sid := sidUtente()
	if sid == "" {
		return g, false
	}
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, guardChiave, registry.QUERY_VALUE)
	if err != nil {
		return g, false
	}
	defer k.Close()
	v, _, err := k.GetStringValue(sid)
	if err != nil || len(v) > 200 || json.Unmarshal([]byte(v), &g) != nil {
		return vaultGuard{}, false
	}
	return g, true
}

func guardScriviReg(g vaultGuard) {
	sid := sidUtente()
	if sid == "" {
		return
	}
	if g.Fails == 0 {
		if k, err := registry.OpenKey(registry.LOCAL_MACHINE, guardChiave, registry.SET_VALUE); err == nil {
			_ = k.DeleteValue(sid)
			k.Close()
		}
		return
	}
	k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, guardChiave, registry.SET_VALUE)
	if err != nil {
		return // Tasso senza permessi da amministratore: resta il file
	}
	defer k.Close()
	raw, _ := json.Marshal(g)
	_ = k.SetStringValue(sid, string(raw))
}

func loadGuard() vaultGuard {
	var g vaultGuard
	if b, err := leggiFileApp(guardPath()); err == nil {
		if raw, err := unprotect(b); err == nil {
			_ = json.Unmarshal(raw, &g)
		}
	}
	// vale la copia più severa: il file si può cancellare o rimettere vecchio, la voce in HKLM no
	if r, ok := guardLeggiReg(); ok {
		if r.Fails > g.Fails {
			g.Fails = r.Fails
		}
		if r.Until.After(g.Until) {
			g.Until = r.Until
		}
	}
	// un orario d'attesa assurdo (orologio spostato molto avanti) non blocca per sempre
	if max := time.Now().Add(time.Hour + time.Minute); g.Until.After(max) {
		g.Until = max
	}
	return g
}

func saveGuard(g vaultGuard) {
	guardScriviReg(g)
	if g.Fails == 0 {
		_ = togliFileApp(guardPath())
		return
	}
	raw, _ := json.Marshal(g)
	if enc, err := protect(raw); err == nil {
		_ = scriviFileApp(guardPath(), enc, 0o600) // F20-6
	}
}

// checkPIN prova il PIN contando i tentativi sbagliati (va chiamata con vaultMu preso).
// sbagliato è vero solo quando il PIN è davvero sbagliato (non per file mancante, rovinato o attesa).
func checkPIN(pin string) (items []vaultEntry, key, salt []byte, msg string, sbagliato bool) {
	g := loadGuard()
	if time.Now().Before(g.Until) {
		return nil, nil, nil, fmt.Sprintf(trGo("Troppi tentativi: aspetta %d secondi."), int(time.Until(g.Until).Seconds())+1), false
	}
	items, key, salt, err := vaultRead(pin)
	if err != nil {
		if errors.Is(err, errWrongPIN) {
			g.Fails++
			msg := err.Error()
			if g.Fails >= 5 {
				wait := 30 * (g.Fails - 4)
				if wait > 3600 {
					wait = 3600
				}
				g.Until = time.Now().Add(time.Duration(wait) * time.Second)
				// senza il numero di tentativi: il conto in HKLM può essere vecchio (Tasso senza permessi
				// non lo può pulire), il numero non sarebbe sempre vero
				msg = fmt.Sprintf(trGo("PIN sbagliato. Troppi tentativi di recente: aspetta %d secondi."), wait)
			}
			saveGuard(g)
			return nil, nil, nil, msg, true
		}
		return nil, nil, nil, err.Error(), false
	}
	saveGuard(vaultGuard{})
	return items, key, salt, "", false
}

// Il PIN può essere da 4 a 12 numeri, oppure vuoto (portachiavi senza PIN, protetto solo
// dall'account di Windows: comodo, ma chi usa il tuo account lo apre).
func validPIN(pin string) bool {
	if pin == "" {
		return true
	}
	if len(pin) < 4 || len(pin) > 12 {
		return false
	}
	for _, c := range pin {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func deriveKey(pin string, salt []byte, iter int) []byte {
	k, err := pbkdf2.Key(sha256.New, pin, salt, iter, 32)
	if err != nil {
		return nil
	}
	return k
}

// vaultWrite cifra e salva lo stato passato (va chiamata con vaultMu preso).
// Chi la chiama aggiorna la memoria solo se il salvataggio riesce, così file e schermo restano uguali.
func vaultWrite(items []vaultEntry, salt, key []byte) error {
	if items == nil {
		items = []vaultEntry{}
	}
	plain, _ := json.Marshal(items)
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	vf := vaultFile{V: 1, Salt: salt, Iter: vaultIter, Nonce: nonce, Data: gcm.Seal(nil, nonce, plain, []byte("tasso-portachiavi"))}
	raw, _ := json.Marshal(vf)
	enc, err := protect(raw)
	if err != nil {
		return err
	}
	// Come boost.json: file a parte scritto e forzato sul disco (Sync), poi la versione di prima
	// diventa portachiavi.dat.bak e solo dopo il file nuovo prende il suo nome. Prima mancava il Sync
	// e nessuno scriveva mai la copia .bak: un blackout subito dopo un salvataggio poteva lasciare il
	// file vuoto e far perdere tutte le password. scriviBoostSicuro non segue collegamenti né
	// giunzioni (F20-6: Tasso è amministratore e la cartella è dell'utente).
	return scriviBoostSicuro(vaultPath(), enc)
}

// vaultRead: il portachiavi; se il file è rovinato (o vuoto dopo un blackout) prova la copia di
// prima (portachiavi.dat.bak), che ha lo stesso PIN. Con il PIN sbagliato non prova la copia.
func vaultRead(pin string) ([]vaultEntry, []byte, []byte, error) {
	items, key, salt, err := vaultReadFile(vaultPath(), pin)
	// 3.3.5: il file c'è ma un altro programma (antivirus, copia di sicurezza) lo tiene occupato: non è
	// rovinato. Riprovo per poco più di un secondo e, se resta occupato, lo dico. Prima si apriva in
	// silenzio la copia di prima, senza l'ultima password, e dopo due salvataggi quella era persa.
	for i := 0; i < 8 && (errors.Is(err, errVaultOccupato) || errors.Is(err, errVaultIlleggibile)); i++ {
		time.Sleep(150 * time.Millisecond)
		items, key, salt, err = vaultReadFile(vaultPath(), pin)
	}
	if err == nil || errors.Is(err, errWrongPIN) || errors.Is(err, errVaultOccupato) || !fileExists(vaultPath()+".bak") {
		return items, key, salt, err
	}
	if i2, k2, s2, err2 := vaultReadFile(vaultPath()+".bak", pin); err2 == nil {
		scriviAvvio("portachiavi: file rovinato, aperta la copia di prima (.bak)")
		emit("onVaultFill", map[string]interface{}{"msg": msgVaultCopia})
		return i2, k2, s2, nil
	} else if errors.Is(err2, errWrongPIN) {
		return nil, nil, nil, err2
	}
	return items, key, salt, err
}

func vaultReadFile(path, pin string) ([]vaultEntry, []byte, []byte, error) {
	enc, err := leggiFileApp(path)
	if err != nil {
		if errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, nil, nil, errVaultOccupato
		}
		if fileExists(path) { // il file c'è ma non si legge per un guasto (disco, permessi): vale la copia di prima
			return nil, nil, nil, errVaultIlleggibile
		}
		return nil, nil, nil, errors.New("Portachiavi non trovato.")
	}
	raw, err := unprotect(enc)
	if err != nil {
		// file vuoto o dati che Windows non riconosce (ERROR_INVALID_DATA): è rovinato, non è di un altro account
		if len(bytes.Trim(enc, "\x00 \r\n\t")) == 0 || errors.Is(err, windows.ERROR_INVALID_DATA) {
			return nil, nil, nil, errors.New("Il file del portachiavi è rovinato.")
		}
		return nil, nil, nil, errors.New("Questo portachiavi è stato creato con un altro account Windows o su un altro PC: da qui non si apre.")
	}
	var vf vaultFile
	if json.Unmarshal(raw, &vf) != nil || len(vf.Salt) < 16 || vf.Iter < 100000 || vf.Iter > 5000000 || len(vf.Nonce) != 12 {
		return nil, nil, nil, errors.New("Il file del portachiavi è rovinato.")
	}
	key := deriveKey(pin, vf.Salt, vf.Iter)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, nil, nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, nil, err
	}
	plain, err := gcm.Open(nil, vf.Nonce, vf.Data, []byte("tasso-portachiavi"))
	if err != nil {
		return nil, nil, nil, errWrongPIN
	}
	var items []vaultEntry
	if json.Unmarshal(plain, &items) != nil {
		return nil, nil, nil, errors.New("Il file del portachiavi è rovinato.")
	}
	return items, key, vf.Salt, nil
}

var (
	errWrongPIN         = errors.New("PIN sbagliato.")
	errVaultIlleggibile = errors.New("Il file del portachiavi è rovinato.")
	errVaultOccupato    = errors.New("Il file del portachiavi è occupato da un altro programma: riprova tra poco.")
)

const msgVaultCopia = "Il file del portachiavi era rovinato: ho aperto la copia di prima. Controlla l'ultima password che hai aggiunto o cambiato: potrebbe mancare."

func vaultLocked() bool {
	if vaultKey == nil {
		return true
	}
	if time.Since(vaultTouched) > vaultIdle {
		vaultLockNow()
		return true
	}
	vaultTouch()
	return false
}

// vaultTouch fa ripartire i 5 minuti: allo scadere il portachiavi si chiude da solo,
// anche se la pagina resta aperta (va chiamata con vaultMu preso).
func vaultTouch() {
	vaultTouched = time.Now()
	if vaultTimer != nil {
		vaultTimer.Stop()
	}
	vaultTimer = time.AfterFunc(vaultIdle+time.Second, func() {
		vaultMu.Lock()
		closed := vaultKey != nil && time.Since(vaultTouched) > vaultIdle
		if closed {
			vaultLockNow()
		}
		vaultMu.Unlock()
		if closed {
			emit("onVaultLocked", map[string]interface{}{"motivo": "tempo"})
		}
	})
}

func vaultLockNow() {
	for i := range vaultKey {
		vaultKey[i] = 0
	}
	vaultKey, vaultItems = nil, nil
	if vaultTimer != nil {
		vaultTimer.Stop()
		vaultTimer = nil
	}
}

func noPinPath() string { return filepath.Join(appDir, "portachiavi.senzapin") }

func vaultNoPin() bool {
	_, err := os.Stat(noPinPath())
	return err == nil
}

func setNoPin(on bool) {
	if on {
		_ = scriviFileApp(noPinPath(), []byte("Portachiavi senza PIN: si apre da solo con il tuo account di Windows.\r\n"), 0o600) // F20-6
	} else {
		_ = togliFileApp(noPinPath())
	}
}

func vaultStatus() map[string]interface{} {
	vaultMu.Lock()
	defer vaultMu.Unlock()
	return map[string]interface{}{"exists": vaultExists(), "unlocked": !vaultLocked(), "noPin": vaultExists() && vaultNoPin()}
}

func vaultCreate(pin string) string {
	if !validPIN(pin) {
		return "Il PIN deve avere da 4 a 12 numeri (oppure scegli \"Senza PIN\")."
	}
	vaultMu.Lock()
	defer vaultMu.Unlock()
	if vaultExists() {
		return "Il portachiavi esiste già."
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "Errore interno."
	}
	key := deriveKey(pin, salt, vaultIter)
	if err := vaultWrite(nil, salt, key); err != nil {
		return "Non riesco a salvare il portachiavi."
	}
	saveGuard(vaultGuard{})
	setNoPin(pin == "")
	vaultSalt, vaultKey, vaultItems = salt, key, []vaultEntry{}
	vaultTouch()
	startVaultFill() // la proposta sotto i campi funziona subito, senza riaprire Tasso
	return "ok"
}

func vaultUnlock(pin string) string {
	vaultMu.Lock()
	defer vaultMu.Unlock()
	items, key, salt, msg, sbagliato := checkPIN(pin)
	if msg != "" {
		if pin == "" && sbagliato && vaultNoPin() {
			// Il segno "senza PIN" è rimasto ma il portachiavi ha un PIN: lo tolgo e chiedo il PIN.
			// Solo con il PIN davvero sbagliato: un file occupato o rovinato non cancella il segno.
			setNoPin(false)
		}
		return msg
	}
	vaultItems, vaultKey, vaultSalt = items, key, salt
	vaultTouch()
	startVaultFill() // se il file è arrivato dopo l'avvio (copia rimessa a posto): la proposta parte adesso
	return "ok"
}

func vaultLock() string {
	vaultMu.Lock()
	vaultLockNow()
	vaultMu.Unlock()
	return "ok"
}

// vaultChiudiEAvvisa: fin331-10, chiude il portachiavi se è aperto (X della finestra, PC bloccato
// con Win+L) e lo dice alla pagina, che si svuota.
// motivo: "blocco" (Windows bloccato) o "x" (finestra chiusa), per dire la cosa giusta (3.3.5).
func vaultChiudiEAvvisa(motivo string) {
	vaultMu.Lock()
	aperto := vaultKey != nil
	if aperto {
		vaultLockNow()
	}
	vaultMu.Unlock()
	if aperto {
		emit("onVaultLocked", map[string]interface{}{"motivo": motivo})
	}
}

// vaultAperto: il portachiavi è aperto adesso.
func vaultAperto() bool {
	vaultMu.Lock()
	defer vaultMu.Unlock()
	return vaultKey != nil
}

// potaPortachiaviVecchi: tiene solo gli ultimi n portachiavi-vecchio-*.dat (con il loro .bak).
func potaPortachiaviVecchi(n int) {
	l, _ := filepath.Glob(filepath.Join(appDir, "portachiavi-vecchio-*.dat"))
	sort.Strings(l) // la data nel nome: l'ordine dei nomi è l'ordine nel tempo
	for i := 0; i < len(l)-n; i++ {
		_ = togliFileApp(l[i])
		_ = togliFileApp(l[i] + ".bak")
	}
}

// pwStrength: 0 debole, 1 media, 2 forte.
func pwStrength(pw string) int {
	var lo, up, dg, sy bool
	for _, c := range pw {
		switch {
		case unicode.IsLower(c):
			lo = true
		case unicode.IsUpper(c):
			up = true
		case unicode.IsDigit(c):
			dg = true
		default:
			sy = true
		}
	}
	kinds := 0
	for _, b := range []bool{lo, up, dg, sy} {
		if b {
			kinds++
		}
	}
	n := len([]rune(pw))
	liv := 0
	switch {
	case n >= 14 && kinds >= 3, n >= 12 && kinds == 4:
		liv = 2
	case n >= 10 && kinds >= 2:
		liv = 1
	}
	// C3A-N9: "Password123456" non è forte: una password famosa con numeri o simboli in coda, o una
	// sequenza (123456, abcdef, aaaaaa), vale al massimo "media"
	if liv == 2 && pwPrevedibile(pw) {
		liv = 1
	}
	return liv
}

// pwFamose: le password (e le parole) più usate, in minuscolo, senza numeri e simboli in coda.
var pwFamose = map[string]bool{
	"password": true, "passw0rd": true, "qwerty": true, "qwertyuiop": true, "asdfgh": true, "asdfghjkl": true,
	"zxcvbnm": true, "admin": true, "administrator": true, "welcome": true, "iloveyou": true, "tasso": true,
	"ciao": true, "letmein": true, "monkey": true, "dragon": true, "football": true, "calcio": true,
	"juventus": true, "milan": true, "inter": true, "napoli": true, "roma": true, "amore": true, "ciaociao": true,
	"login": true, "master": true, "sunshine": true, "princess": true, "abc": true, "abcdef": true, "changeme": true,
	"segreto": true, "segreta": true, "passwordsegreta": true, "test": true, "user": true, "utente": true,
}

// pwPrevedibile: password famosa (con o senza numeri e simboli in coda) o fatta solo di una sequenza.
func pwPrevedibile(pw string) bool {
	l := strings.ToLower(pw)
	base := strings.TrimRightFunc(l, func(r rune) bool { return !unicode.IsLetter(r) })
	base = strings.TrimLeftFunc(base, func(r rune) bool { return !unicode.IsLetter(r) })
	if pwFamose[base] {
		return true
	}
	// sequenza: ogni carattere è uguale, il seguente o il precedente di quello prima
	r := []rune(l)
	if len(r) < 2 {
		return true
	}
	for i := 1; i < len(r); i++ {
		if d := r[i] - r[i-1]; d < -1 || d > 1 {
			return false
		}
	}
	return true
}

func vaultList() map[string]interface{} {
	vaultMu.Lock()
	defer vaultMu.Unlock()
	if vaultLocked() {
		return map[string]interface{}{"locked": true}
	}
	seen := map[string]int{}
	doppie := map[string]int{} // P69: voci doppie (stesso sito, utente e password)
	chiaveDoppia := func(e vaultEntry) string {
		return strings.ToLower(strings.TrimSpace(e.Site)) + "\x00" + strings.ToLower(strings.TrimSpace(e.User)) + "\x00" + e.Pw
	}
	for _, e := range vaultItems {
		if e.Pw != "" {
			seen[e.Pw]++
		}
		doppie[chiaveDoppia(e)]++
	}
	list := []map[string]interface{}{}
	for _, e := range vaultItems {
		list = append(list, map[string]interface{}{
			"id": e.ID, "site": e.Site, "user": e.User, "note": e.Note, "changed": e.Changed,
			"strength": pwStrength(e.Pw), "reused": seen[e.Pw] > 1, "len": len([]rune(e.Pw)),
			"web": e.Web, "win": e.Win, "seq": e.Seq, "keys": e.Keys, "dup": doppie[chiaveDoppia(e)] > 1, "prima": len(e.passate()),
		})
	}
	vtMetaDa(vaultItems)
	sort.Slice(list, func(i, j int) bool {
		return strings.ToLower(fmt.Sprint(list[i]["site"])) < strings.ToLower(fmt.Sprint(list[j]["site"]))
	})
	return map[string]interface{}{"locked": false, "items": list}
}

func vaultFind(id string) int {
	for i, e := range vaultItems {
		if e.ID == id {
			return i
		}
	}
	return -1
}

// P69: il nome utente che sembra un'email e finisce con "." o ",": la prima volta Tasso lo dice e non
// salva; se premi di nuovo Salva con lo stesso nome lo tiene così (solo dalla pagina del Portachiavi).
var (
	vaultPuntoMu       sync.Mutex
	vaultPuntoAvvisato string
)

const msgPuntoInPiu = "Il nome utente finisce con un punto o una virgola: forse è in più. Toglilo, oppure premi di nuovo Salva per tenerlo così."

// utentePuntoInPiu: sembra un'email e finisce con "." o "," (un'email vera non finisce mai così).
func utentePuntoInPiu(u string) bool {
	u = strings.TrimSpace(u)
	return strings.Contains(u, "@") && (strings.HasSuffix(u, ".") || strings.HasSuffix(u, ","))
}

// vaultSave: il salvataggio dalla pagina del Portachiavi (con la domanda del punto in più, P69).
func vaultSave(e vaultEntry) string {
	if utentePuntoInPiu(e.User) {
		k := e.ID + "\x00" + strings.TrimSpace(e.Site) + "\x00" + strings.TrimSpace(e.User)
		vaultPuntoMu.Lock()
		gia := vaultPuntoAvvisato == k
		vaultPuntoAvvisato = k
		if gia {
			vaultPuntoAvvisato = ""
		}
		vaultPuntoMu.Unlock()
		if !gia {
			return msgPuntoInPiu
		}
	}
	return vaultSalva(e)
}

// vaultSalva: il salvataggio vero (anche dalla finestrella "Salva questo account" e da "Crea password").
func vaultSalva(e vaultEntry) string {
	_, r := vaultSalvaID(e)
	return r
}

// vaultSalvaID: come vaultSalva, e dice anche l'ID della voce salvata.
func vaultSalvaID(e vaultEntry) (string, string) {
	e.Site, e.User, e.Note = strings.TrimSpace(e.Site), strings.TrimSpace(e.User), strings.TrimSpace(e.Note)
	e.Web, e.Win, e.Seq = strings.TrimSpace(e.Web), strings.TrimSpace(e.Win), strings.TrimSpace(e.Seq)
	if e.Site == "" {
		return "", "Scrivi almeno il nome del sito o del programma."
	}
	if len(e.Site) > 200 || len(e.User) > 200 || len(e.Pw) > 500 || len(e.Note) > 2000 || len(e.Web) > 500 || len(e.Win) > 200 || len(e.Seq) > 300 {
		return "", "Testo troppo lungo."
	}
	if strings.ToUpper(strings.ReplaceAll(e.Seq, " ", "")) == autotipo.SequenzaBase {
		e.Seq = "" // quella di base non la salvo: se un giorno cambia, vale anche per questa voce
	}
	if _, err := autotipo.LeggiSequenza(e.Seq); err != nil {
		return "", err.Error()
	}
	vaultMu.Lock()
	defer vaultMu.Unlock()
	if vaultLocked() {
		return "", "locked"
	}
	e.Changed = time.Now().Format("2006-01-02")
	items := append([]vaultEntry(nil), vaultItems...)
	if e.ID == "" {
		b := make([]byte, 8)
		_, _ = rand.Read(b)
		e.ID = hex.EncodeToString(b)
		items = append(items, e)
	} else if i := vaultFind(e.ID); i >= 0 {
		if e.Pw == "" {
			e.Pw = items[i].Pw // campo lasciato vuoto in modifica = password invariata
		}
		if e.Prima == "" {
			e.Prima = items[i].Prima // la pagina non la conosce: resta
		}
		if e.Vecchie == nil {
			e.Vecchie = items[i].Vecchie
		}
		items[i] = e
	} else {
		return "", "Voce non trovata."
	}
	if err := vaultWrite(items, vaultSalt, vaultKey); err != nil {
		return "", "Non riesco a salvare."
	}
	vaultItems = items
	return e.ID, "ok"
}

// passate: le password di prima di questa voce, dalla più nuova.
func (e vaultEntry) passate() []string {
	if e.Prima == "" {
		return nil
	}
	return append([]string{e.Prima}, e.Vecchie...)
}

// cambiaPassword mette pw nella voce e tiene quella di adesso (e le ultime prima) in "passate".
func (e *vaultEntry) cambiaPassword(pw string) {
	var l []string
	for _, p := range append([]string{e.Pw}, e.passate()...) {
		if p != "" && p != pw && !slices.Contains(l, p) && len(l) < 5 {
			l = append(l, p)
		}
	}
	e.Pw, e.Prima, e.Vecchie = pw, "", nil
	if len(l) > 0 {
		e.Prima, e.Vecchie = l[0], l[1:]
	}
}

// vaultVoce: una copia della voce con quell'ID.
func vaultVoce(id string) (vaultEntry, bool) {
	vaultMu.Lock()
	defer vaultMu.Unlock()
	if vaultLocked() {
		return vaultEntry{}, false
	}
	if i := vaultFind(id); i >= 0 {
		return vaultItems[i], true
	}
	return vaultEntry{}, false
}

// vaultRimetti: rimette la voce com'era (password compresa), dopo un "Usa e salva" non riuscito.
func vaultRimetti(e vaultEntry) string {
	vaultMu.Lock()
	defer vaultMu.Unlock()
	if vaultLocked() {
		return "locked"
	}
	i := vaultFind(e.ID)
	if i < 0 {
		return "Voce non trovata."
	}
	items := append([]vaultEntry(nil), vaultItems...)
	items[i] = e
	if vaultWrite(items, vaultSalt, vaultKey) != nil {
		return "Non riesco a salvare."
	}
	vaultItems = items
	return "ok"
}

func vaultDelete(id string) string {
	vaultMu.Lock()
	defer vaultMu.Unlock()
	if vaultLocked() {
		return "locked"
	}
	i := vaultFind(id)
	if i < 0 {
		return "Voce non trovata."
	}
	items := append(append([]vaultEntry(nil), vaultItems[:i]...), vaultItems[i+1:]...)
	if err := vaultWrite(items, vaultSalt, vaultKey); err != nil {
		return "Non riesco a salvare."
	}
	vaultItems = items
	return "ok"
}

func vaultReveal(id string) string {
	vaultMu.Lock()
	defer vaultMu.Unlock()
	if vaultLocked() {
		return ""
	}
	if i := vaultFind(id); i >= 0 {
		return vaultItems[i].Pw
	}
	return ""
}

// vaultCopy copia utente o password negli appunti, fuori dalla cronologia di Win+V e dal cloud,
// e si cancellano da soli dopo 20 secondi (se nel frattempo non hai copiato altro).
func vaultCopy(id, what string) string {
	vaultMu.Lock()
	if vaultLocked() {
		vaultMu.Unlock()
		return "locked"
	}
	i := vaultFind(id)
	if i < 0 {
		vaultMu.Unlock()
		return "Voce non trovata."
	}
	txt := vaultItems[i].User
	if what == "pw" {
		txt = vaultItems[i].Pw
	} else if n, ok := strings.CutPrefix(what, "prima"); ok { // "prima0" = l'ultima, "prima1" = quella ancora prima...
		p := vaultItems[i].passate()
		k, _ := strconv.Atoi(n)
		if txt = ""; k >= 0 && k < len(p) {
			txt = p[k]
		}
	}
	vaultMu.Unlock()
	if txt == "" {
		return "Vuoto."
	}
	// Nome utente e password restano negli appunti 20 secondi, poi si cancellano (se nel frattempo
	// non hai copiato altro). Mai nella cronologia di Win+V né negli appunti sul cloud.
	return copySecretFor(txt, 20*time.Second)
}

// copySecret copia fuori dalla cronologia di Win+V; con autoClear si cancella dopo 30 secondi
// (se nel frattempo non hai copiato altro). Usata anche per le password generate e quelle del Wi-Fi.
func copySecret(txt string, autoClear bool) string {
	if txt == "" || len(txt) > 4096 {
		return "Vuoto."
	}
	seq, ok := setClipboardSecret(txt)
	if !ok {
		return "Non riesco a usare gli appunti."
	}
	if autoClear {
		pulisciAppuntiDopo(seq, 30*time.Second)
	}
	return "ok"
}

// appuntiSegreti: il numero degli appunti dell'ultima password copiata, ancora da cancellare (0 = niente).
var appuntiSegreti atomic.Uint32

// pulisciAppuntiDopo cancella la password dagli appunti dopo d, se c'è ancora quella (il numero degli
// appunti cambia a ogni copia).
func pulisciAppuntiDopo(seq uint32, d time.Duration) {
	appuntiSegreti.Store(seq)
	go func() {
		defer guard("vault.go:pulisciAppuntiDopo")
		time.Sleep(d)
		for i := 0; i < 120 && !pulisciAppunti(seq); i++ { // un altro programma tiene gli appunti: riprovo
			time.Sleep(time.Second)
		}
	}()
}

// pulisciAppunti: false = la password c'è ancora (gli appunti erano occupati).
func pulisciAppunti(seq uint32) bool {
	if seq == 0 {
		return true
	}
	if r, _, _ := pClipSeq.Call(); uint32(r) == seq && !clearClipboard() {
		return false
	}
	appuntiSegreti.CompareAndSwap(seq, 0)
	return true
}

// pulisciAppuntiAllUscita (3.3.5): Tasso si chiude prima dei 20-30 secondi: la password copiata non
// deve restare negli appunti.
func pulisciAppuntiAllUscita() { pulisciAppunti(appuntiSegreti.Load()) }

func vaultChangePIN(oldPin, newPin string) string {
	if !validPIN(newPin) {
		return "Il nuovo PIN deve avere da 4 a 12 numeri (oppure lascialo vuoto per non usare il PIN)."
	}
	vaultMu.Lock()
	defer vaultMu.Unlock()
	if vaultLocked() {
		return "locked"
	}
	if _, _, _, msg, _ := checkPIN(oldPin); msg != "" {
		return msg
	}
	// 3.3.5: le voci in memoria, non quelle rilette: se il file si è rovinato mentre era aperto, checkPIN legge la
	// copia di prima, che può non avere l'ultima password
	items := vaultItems
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "Errore interno."
	}
	key := deriveKey(newPin, salt, vaultIter)
	if err := vaultWrite(items, salt, key); err != nil {
		return "Non riesco a salvare: il PIN resta quello di prima."
	}
	// Una seconda volta: così anche la copia .bak ha il PIN nuovo (con il PIN vecchio non si apre
	// più niente, neanche la copia, se il file venisse rovinato apposta).
	// .bak si toglie solo se il file vero c'è: se no la copia è l'unica rimasta e va tenuta.
	if vaultWrite(items, salt, key) != nil && fileExists(vaultPath()) {
		_ = togliFileApp(vaultPath() + ".bak")
	}
	setNoPin(newPin == "")
	vaultLockNow()
	vaultItems, vaultSalt, vaultKey = items, salt, key
	vaultTouch()
	return "ok"
}

// vaultReset cancella il portachiavi (PIN dimenticato). Le password dentro sono perse.
func vaultReset() string {
	vaultMu.Lock()
	defer vaultMu.Unlock()
	vaultLockNow()
	// fin331-10: il file cifrato non si cancella, si mette da parte (portachiavi-vecchio-<data>.dat,
	// gli ultimi 3): se il PIN torna in mente si può ancora riaprire rinominandolo portachiavi.dat.
	// Cifrato com'è, tenerlo non toglie niente alla sicurezza. Se non si sposta, si cancella come prima.
	vecchio := filepath.Join(appDir, "portachiavi-vecchio-"+time.Now().Format("20060102-150405")+".dat")
	if _, err := os.Lstat(vaultPath()); err == nil {
		if rinominaApp(vaultPath(), vecchio) != nil {
			if err := togliFileApp(vaultPath()); err != nil && !os.IsNotExist(err) {
				return "Non riesco a cancellarlo."
			}
		}
	}
	if _, err := os.Lstat(vaultPath() + ".bak"); err == nil && rinominaApp(vaultPath()+".bak", vecchio+".bak") != nil {
		_ = togliFileApp(vaultPath() + ".bak") // se restasse, vaultExists lo riprenderebbe
	}
	potaPortachiaviVecchi(3)
	_ = togliFileApp(vaultPath() + ".tmp")
	_ = togliFileApp(guardPath())
	guardScriviReg(vaultGuard{}) // portachiavi nuovo: si riparte da zero anche nella copia in HKLM
	setNoPin(false)
	return "ok"
}

// genPassword crea una password casuale vera (crypto/rand), senza caratteri che si confondono.
func genPassword(n int, symbols bool) string {
	if n < 8 {
		n = 8
	}
	if n > 64 {
		n = 64
	}
	sets := []string{"abcdefghijkmnopqrstuvwxyz", "ABCDEFGHJKLMNPQRSTUVWXYZ", "23456789"}
	if symbols {
		sets = append(sets, "!@#$%&*?-_+=")
	}
	all := strings.Join(sets, "")
	pick := func(s string) byte {
		x, _ := rand.Int(rand.Reader, big.NewInt(int64(len(s))))
		return s[x.Int64()]
	}
	for {
		b := make([]byte, n)
		for i := range b {
			b[i] = pick(all)
		}
		ok := true
		for _, s := range sets {
			if !strings.ContainsAny(string(b), s) {
				ok = false
			}
		}
		if ok {
			return string(b)
		}
	}
}

// vaultPwned controlla se la password compare tra quelle rubate (Have I Been Pwned).
// Al sito arrivano solo i primi 5 caratteri dell'impronta SHA-1: la password non esce mai dal PC.
func vaultPwned(id string) map[string]interface{} {
	pw := vaultReveal(id)
	if pw == "" {
		return map[string]interface{}{"ok": false, "error": "Portachiavi chiuso o voce senza password."}
	}
	return pwnedCount(pw)
}

// rigaPwned: una riga vera del servizio, 35 cifre esadecimali e quante volte è stata vista.
var rigaPwned = regexp.MustCompile(`^[0-9A-Fa-f]{35}:[0-9]+$`)

func pwnedCount(pw string) map[string]interface{} {
	sum := sha1.Sum([]byte(pw))
	h := strings.ToUpper(hex.EncodeToString(sum[:]))
	req, _ := http.NewRequest("GET", "https://api.pwnedpasswords.com/range/"+h[:5], nil)
	req.Header.Set("Add-Padding", "true")
	req.Header.Set("User-Agent", "Tasso")
	client := clientInternet(15 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return map[string]interface{}{"ok": false, "error": msgSenzaRete("Il servizio di controllo non risponde: controlla la connessione.", err)}
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return map[string]interface{}{"ok": false, "error": fmt.Sprintf(trGo("Il servizio di controllo ha risposto con un errore (%d)."), resp.StatusCode)}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	// G8-N2: scaricamento interrotto (o risposta vuota: con "Add-Padding" non lo è mai): non è "non trovata"
	if err != nil || len(bytes.TrimSpace(body)) == 0 {
		return map[string]interface{}{"ok": false, "error": "Il servizio di controllo non risponde: riprova tra poco."}
	}
	count, buone := 0, 0
	for _, line := range strings.Split(string(body), "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), ":", 2)
		if len(parts) == 2 && rigaPwned.MatchString(strings.TrimSpace(line)) {
			buone++
		}
		if len(parts) == 2 && parts[0] == h[5:] {
			fmt.Sscan(parts[1], &count)
		}
	}
	if buone == 0 { // 3.3.5: ha risposto un'altra pagina (il filtro dell'ufficio, il Wi-Fi di un albergo): non è "non trovata"
		return map[string]interface{}{"ok": false, "error": "Il servizio di controllo non risponde: riprova tra poco."}
	}
	return map[string]interface{}{"ok": true, "count": count}
}

// ---------------- Appunti di Windows ----------------

var (
	pOpenClip     = user32.NewProc("OpenClipboard")
	pCloseClip    = user32.NewProc("CloseClipboard")
	pEmptyClip    = user32.NewProc("EmptyClipboard")
	pSetClipData  = user32.NewProc("SetClipboardData")
	pRegClipFmt   = user32.NewProc("RegisterClipboardFormatW")
	pClipSeq      = user32.NewProc("GetClipboardSequenceNumber")
	pGlobalAlloc  = kernel32.NewProc("GlobalAlloc")
	pGlobalLock   = kernel32.NewProc("GlobalLock")
	pGlobalUnlock = kernel32.NewProc("GlobalUnlock")
	pGlobalFree   = kernel32.NewProc("GlobalFree")
)

func openClip() bool {
	for i := 0; i < 10; i++ {
		if r, _, _ := pOpenClip.Call(0); r != 0 {
			return true
		}
		time.Sleep(30 * time.Millisecond)
	}
	return false
}

func globalBytes(b []byte) uintptr {
	h, _, _ := pGlobalAlloc.Call(0x0002, uintptr(len(b))) // GMEM_MOVEABLE
	if h == 0 {
		return 0
	}
	p, _, _ := pGlobalLock.Call(h)
	if p == 0 {
		pGlobalFree.Call(h)
		return 0
	}
	copy(unsafe.Slice((*byte)(puntatore(p)), len(b)), b)
	pGlobalUnlock.Call(h)
	return h
}

// Gli appunti aperti appartengono al thread che li apre: tengo fermo il thread fino alla chiusura.
func setClipboardSecret(s string) (uint32, bool) {
	u, err := windows.UTF16FromString(s)
	if err != nil {
		return 0, false
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	b := unsafe.Slice((*byte)(unsafe.Pointer(&u[0])), len(u)*2)
	h := globalBytes(b)
	if h == 0 {
		return 0, false
	}
	if !openClip() {
		pGlobalFree.Call(h)
		return 0, false
	}
	pEmptyClip.Call()
	if r, _, _ := pSetClipData.Call(13, h); r == 0 { // CF_UNICODETEXT
		pGlobalFree.Call(h)
		pCloseClip.Call()
		return 0, false
	}
	// Fuori dalla cronologia degli appunti (Win+V) e dalla sincronizzazione cloud di Windows.
	for _, name := range []string{"ExcludeClipboardContentFromMonitorProcessing", "CanIncludeInClipboardHistory", "CanUploadToCloudClipboard"} {
		n, _ := windows.UTF16PtrFromString(name)
		f, _, _ := pRegClipFmt.Call(uintptr(unsafe.Pointer(n)))
		if f == 0 {
			continue
		}
		if hz := globalBytes([]byte{0, 0, 0, 0}); hz != 0 {
			if r, _, _ := pSetClipData.Call(f, hz); r == 0 {
				pGlobalFree.Call(hz)
			}
		}
	}
	pCloseClip.Call()
	r, _, _ := pClipSeq.Call()
	return uint32(r), true
}

func clearClipboard() bool {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if !openClip() {
		return false
	}
	pEmptyClip.Call()
	pCloseClip.Call()
	return true
}
