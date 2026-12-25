package main

// Cancellazione sicura per i passaggi di pulizia (Clear-Folder, Remove-Safe e Remove-Old in steps.go).
//
// Il problema: Tasso gira da amministratore, ma pulisce cartelle dove può scrivere anche un programma
// qualsiasi dell'utente (la cache in AppData, i temporanei, la cache di Steam...). Fra il controllo
// "qui non ci sono giunzioni" e la cancellazione vera, quel programma potrebbe sostituire una
// sottocartella con una giunzione verso System32: un PowerShell che cancella per nome la seguirebbe
// e cancellerebbe file di Windows.
//
// La soluzione: qui non si cancella mai partendo dal nome completo. Apro la cartella di partenza (la
// "radice fidata") e la tengo aperta; ogni cartella e ogni file sotto si apre partendo dalla cartella
// già aperta che lo contiene, senza mai seguire giunzioni o collegamenti (FILE_OPEN_REPARSE_POINT).
// Una giunzione trovata dentro si cancella lei (solo il collegamento), mai quello a cui punta.
// Cambiare una cartella dopo il controllo non serve: io lavoro su quella che ho già aperto, non su
// quella che adesso ha quel nome.
//
// Gli script la usano così:
//
//	Tasso.exe --cancella-sicura svuota <radice> <cartella> <ore>   (svuota la cartella, lei resta)
//	Tasso.exe --cancella-sicura togli <elemento> <ore>             (toglie file o cartella)
//	Tasso.exe --cancella-sicura togli-tanti <ore> <elemento> ...   (come togli, per tanti file)
//	Tasso.exe --cancella-sicura svuota-intera <cartella>             (giro 3: solo le riparazioni,
//	                                                                  solo le cartelle di riparazioniIntere)
//
// <ore> = 0: tutto; altrimenti solo quello più vecchio di tante ore. Risposta: "SALTATI a b c" (giro 3:
// a = elementi lasciati perché in uso o bloccati da Windows, b = lasciati perché protetti, c = 1 se mi
// sono fermato per il tempo) e poi "LIBERATI n" (byte liberati), oppure "RIFIUTO motivo" (non ho
// toccato niente).

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"tasso/pulizia"
)

const argCancellaSicura = "--cancella-sicura"

// cancellaSicuraDaRiga: il lavoro chiesto dallo script. Restituisce il codice di uscita (0 fatto, 3 rifiutato).
func cancellaSicuraDaRiga(args []string) (codice int) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println("RIFIUTO " + motivoTradotto("errore interno"))
			codice = 3
		}
	}()
	rifiuta := func(m string) int { fmt.Println("RIFIUTO " + motivoTradotto(m)); return 3 }
	if len(args) < 1 {
		return rifiuta("comando mancante")
	}
	c := &cancellatore{fine: scadenzaDaAmbiente()}
	ore := func(s string) bool {
		h, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil || h < 0 || h > 24*365*20 {
			return false
		}
		if h > 0 {
			c.limite = time.Now().Add(-time.Duration(h * float64(time.Hour)))
		}
		return true
	}
	switch args[0] {
	case "svuota":
		if len(args) != 4 || !ore(args[3]) {
			return rifiuta("argomenti sbagliati")
		}
		if err := c.svuotaCartella(args[1], args[2]); err != nil {
			return rifiuta(err.Error())
		}
	case "togli":
		if len(args) != 3 || !ore(args[2]) {
			return rifiuta("argomenti sbagliati")
		}
		if err := c.togliElemento(args[1]); err != nil {
			return rifiuta(err.Error())
		}
	case "svuota-intera":
		// giro 3 (G3-01): le riparazioni esplicite ("Steam, Epic o altri launcher non si aprono",
		// "Teams lento") svuotano TUTTA la cartella del browser interno dell'app, come nella 3.3.1.
		// Solo le cartelle precise di riparazioniIntere (decise qui, dal profilo e da Steam in HKLM).
		if len(args) != 2 {
			return rifiuta("argomenti sbagliati")
		}
		if err := c.svuotaIntera(args[1]); err != nil {
			return rifiuta(err.Error())
		}
	case "togli-tanti":
		// Tasso.exe --cancella-sicura togli-tanti <ore> <elemento> [<elemento> ...]: come togli, per
		// tanti file in una volta (cache delle icone, file recenti). Un elemento rifiutato non ferma gli altri.
		if len(args) < 3 || !ore(args[1]) {
			return rifiuta("argomenti sbagliati")
		}
		for _, e := range args[2:] {
			_ = c.togliElemento(e)
		}
	default:
		return rifiuta("comando sconosciuto")
	}
	fermato := 0
	if c.fermato {
		fermato = 1
	}
	fmt.Println("SALTATI " + strconv.Itoa(c.inUso) + " " + strconv.Itoa(c.protetti) + " " + strconv.Itoa(fermato))
	fmt.Println("LIBERATI " + strconv.FormatInt(c.liberati, 10))
	return 0
}

type cancellatore struct {
	limite   time.Time // zero: si cancella tutto
	liberati int64
	fine     time.Time // zero: nessuna scadenza; passata, mi fermo e dico quanto ho liberato fin lì
	// proteggi (3.3.2): dentro le cartelle che svuoto salto i percorsi protetti (pulizia.PercorsoPersonale:
	// cookie, accessi e cronologia dei browser, salvataggi dei giochi). Spento solo per un elemento del
	// Cestino, che l'utente ha già buttato via (toglierne solo un pezzo lo lascerebbe rotto).
	proteggi bool
	// soloNomi (giro 3, svuota-intera): dentro la cartella di una riparazione salto solo i nomi protetti
	// dovunque (pulizia.NomeSempre: salvataggi e simili), non la lista bianca dei browser.
	soloNomi bool
	// giro 3 (G3-01): quello che è rimasto, così lo script dice la verità ("svuotata" solo se è vero).
	inUso    int  // in uso o bloccati da Windows
	protetti int  // saltati apposta (dati personali, salvataggi)
	fermato  bool // fermato per il tempo prima di finire
	// recenti (3.3.4): lasciati apposta perché più nuovi del limite. Non sono "in uso": servono solo a
	// non dire "qualche file era in uso" per una cartella vecchia che ha dentro un file nuovo.
	recenti int
}

// scadenzaDaAmbiente: TASSO_FINE (secondi Unix) lo mette lo script del passaggio, così con cartelle
// enormi (milioni di file di cache) mi fermo prima che il passaggio venga chiuso per il tempo.
// Fermarsi prima toglie solo meno roba: non può mai far cancellare qualcosa in più.
func scadenzaDaAmbiente() time.Time {
	v := strings.TrimSpace(os.Getenv("TASSO_FINE"))
	if v == "" {
		return time.Time{}
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n <= 0 {
		return time.Time{}
	}
	return time.Unix(n, 0)
}

// scaduto: è passata la scadenza (controllo leggero, fatto per ogni elemento).
func (c *cancellatore) scaduto() bool {
	if !c.fine.IsZero() && time.Now().After(c.fine) {
		c.fermato = true
		return true
	}
	return false
}

type errCS string

func (e errCS) Error() string { return string(e) }

// motivoTradotto: il motivo di un rifiuto nella lingua di Tasso (TASSO_LINGUA, la mette lo script):
// lo script lo mostra tra parentesi dentro un messaggio già tradotto. Si traduce solo il testo
// prima di ": ", il nome o il percorso dopo resta com'è. Un motivo che non è nel dizionario (per
// esempio un errore di Windows, già nella lingua di Windows) resta uguale.
func motivoTradotto(m string) string {
	d := dizLingua(strings.TrimSpace(os.Getenv("TASSO_LINGUA")))
	if d == nil {
		return m
	}
	testo, dettaglio, conDettaglio := strings.Cut(m, ": ")
	v := d.Go[testo]
	if v == "" {
		return m
	}
	if conDettaglio {
		return v + ": " + dettaglio
	}
	return v
}

// percorsoLocale: solo percorsi completi su un disco con la lettera (niente rete, niente \\?\).
func percorsoLocale(p string) (string, bool) {
	p = strings.TrimSpace(p)
	if p == "" || strings.HasPrefix(p, `\\`) || strings.HasPrefix(p, `//`) || strings.ContainsAny(p, "*?\"<>|") {
		return "", false
	}
	p = filepath.Clean(p)
	v := filepath.VolumeName(p)
	if len(v) != 2 || v[1] != ':' || !filepath.IsAbs(p) {
		return "", false
	}
	if strings.Contains(p[2:], ":") { // niente flussi nascosti (file:flusso)
		return "", false
	}
	return p, true
}

// dentroDi: p è base o sta dentro base (senza badare a maiuscole e minuscole).
func dentroDi(p, base string) bool {
	p, base = strings.TrimRight(p, `\`), strings.TrimRight(base, `\`)
	if base == "" || p == "" {
		return false
	}
	if strings.EqualFold(p, base) {
		return true
	}
	return len(p) > len(base) && p[len(base)] == '\\' && strings.EqualFold(p[:len(base)], base)
}

// percorsoFinale: dove si trova davvero la cartella aperta (dopo tutte le giunzioni). "" se non si sa
// o se è in rete.
func percorsoFinale(h windows.Handle) string {
	buf := make([]uint16, 1024)
	for i := 0; i < 2; i++ {
		n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0) // nome normale, con la lettera del disco
		if err != nil || n == 0 {
			return ""
		}
		if int(n) < len(buf) {
			s := windows.UTF16ToString(buf[:n])
			s = strings.TrimPrefix(s, `\\?\`)
			if strings.HasPrefix(strings.ToUpper(s), `UNC\`) || strings.HasPrefix(s, `\\`) {
				return "" // cartella di rete
			}
			return strings.TrimRight(s, `\`)
		}
		buf = make([]uint16, n+1)
	}
	return ""
}

// apriCartellaPerNome: apre una cartella partendo dal suo nome completo (qui le giunzioni SOPRA e
// sulla cartella stessa si seguono: per questo dopo si controlla dove porta davvero).
func apriCartellaPerNome(p string) (windows.Handle, error) {
	u, err := windows.UTF16PtrFromString(percorsoLungo(p)) // P37: anche oltre i 260 caratteri
	if err != nil {
		return 0, err
	}
	h, err := windows.CreateFile(u, windows.FILE_LIST_DIRECTORY|windows.FILE_READ_ATTRIBUTES|windows.SYNCHRONIZE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return 0, err
	}
	var fi windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(h, &fi) != nil || fi.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		_ = windows.CloseHandle(h)
		return 0, errCS("non è una cartella")
	}
	return h, nil
}

// finaleDi: dove porta davvero una cartella data per nome ("" se non si apre).
func finaleDi(p string) string {
	if p == "" {
		return ""
	}
	h, err := apriCartellaPerNome(p)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	return percorsoFinale(h)
}

// radiceAccettabile: la radice aperta va bene se è proprio dove dice il suo nome. Se no (una giunzione
// sopra la radice o sulla radice: C:\Users spostato su D:, Temp su un disco in memoria, Steam spostato)
// va bene solo se non porta dentro Windows, Programmi, ProgramData, il profilo di un altro utente o
// un disco intero.
// cartelleDriverInRadice: le cartelle in X:\ (il disco di Windows) dove la pulizia lavora. In X:\ un
// utente normale può creare cartelle: queste non si seguono mai se sono (o stanno sotto) una giunzione.
var cartelleDriverInRadice = []string{"AMD", "NVIDIA", "Intel", "EFSTMPWP"}

func radiceAccettabile(atteso, finale string) error {
	if finale == "" {
		return errCS("non so dove si trova davvero la cartella (in rete?)")
	}
	if strings.EqualFold(strings.TrimRight(atteso, `\`), finale) {
		return nil
	}
	// cartelle in X:\ che un utente normale può creare (resti dei driver, cipher /w): se portano
	// altrove non le seguo mai (una giunzione messa lì farebbe svuotare un'altra cartella, es.
	// C:\NVIDIA -> C:\Recovery o D:\Archivio, da amministratore) (grande-1 M2)
	if sd := filepath.VolumeName(cartelleVere.Win); sd != "" {
		for _, n := range cartelleDriverInRadice {
			if dentroDi(atteso, sd+`\`+n) {
				return errCS("c'è una giunzione o un collegamento: " + sd + `\` + n)
			}
		}
	}
	if len(finale) <= 3 {
		return errCS("porta a un disco intero")
	}
	c := cartelleVere
	for _, d := range []string{c.Win, c.PF, c.PF86, c.PD} {
		if d == "" {
			continue
		}
		if dentroDi(finale, d) || dentroDi(finale, finaleDi(d)) {
			return errCS("porta in una cartella di sistema")
		}
	}
	for _, prof := range []string{c.Profilo, finaleDi(c.Profilo)} {
		if prof == "" {
			continue
		}
		utenti := filepath.Dir(prof)
		if dentroDi(finale, utenti) && !dentroDi(finale, prof) {
			return errCS("porta nella cartella di un altro utente")
		}
	}
	return nil
}

// apriRadice: apre la radice fidata e controlla dove si trova davvero.
func apriRadice(radice string) (windows.Handle, string, error) {
	h, err := apriCartellaPerNome(radice)
	if err != nil {
		return 0, "", err
	}
	fin := percorsoFinale(h)
	if err := radiceAccettabile(radice, fin); err != nil {
		_ = windows.CloseHandle(h)
		return 0, "", err
	}
	return h, fin, nil
}

// apriSotto: apre "nome" dentro la cartella già aperta dir, senza mai seguire giunzioni o collegamenti.
// Con nome "" riapre lo stesso oggetto di dir (con altri permessi).
func apriSotto(dir windows.Handle, nome string, accesso, opzioni uint32) (windows.Handle, error) {
	ns, err := windows.NewNTUnicodeString(nome)
	if err != nil {
		return 0, err
	}
	oa := windows.OBJECT_ATTRIBUTES{RootDirectory: dir, ObjectName: ns, Attributes: windows.OBJ_CASE_INSENSITIVE}
	oa.Length = uint32(unsafe.Sizeof(oa))
	var h windows.Handle
	var iosb windows.IO_STATUS_BLOCK
	st := windows.NtCreateFile(&h, accesso|windows.SYNCHRONIZE, &oa, &iosb, nil, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, windows.FILE_OPEN,
		opzioni|windows.FILE_OPEN_REPARSE_POINT|windows.FILE_SYNCHRONOUS_IO_NONALERT, 0, 0)
	if st != nil {
		return 0, st
	}
	return h, nil
}

func nonTrovato(err error) bool {
	return err == windows.STATUS_OBJECT_NAME_NOT_FOUND || err == windows.STATUS_OBJECT_PATH_NOT_FOUND ||
		err == windows.ERROR_FILE_NOT_FOUND || err == windows.ERROR_PATH_NOT_FOUND
}

// nomeValido: un solo pezzo di percorso, senza trucchi.
func nomeValido(n string) bool {
	return n != "" && n != "." && n != ".." && !strings.ContainsAny(n, `\/:*?"<>|`)
}

// svuotaCartella: svuota cartella (che sta dentro radice o è la radice stessa), che resta.
func (c *cancellatore) svuotaCartella(radice, cartella string) error {
	r, ok1 := percorsoLocale(radice)
	p, ok2 := percorsoLocale(cartella)
	if !ok1 || !ok2 || len(r) <= 3 {
		return errCS("percorso non valido")
	}
	if !dentroDi(p, r) {
		return errCS("la cartella non è dentro la radice")
	}
	hr, fin, err := apriRadice(r)
	if err != nil {
		if nonTrovato(err) {
			return nil // non c'è: niente da fare
		}
		return err
	}
	aperte := []windows.Handle{hr}
	defer func() {
		for _, h := range aperte {
			_ = windows.CloseHandle(h)
		}
	}()
	cur := hr
	if rel := strings.Trim(p[len(r):], `\`); rel != "" {
		// Dalla radice in giù, un pezzo alla volta: nessuna di queste cartelle può essere una giunzione.
		for _, n := range strings.Split(rel, `\`) {
			if !nomeValido(n) {
				return errCS("percorso non valido")
			}
			h, err := apriSotto(cur, n, windows.FILE_LIST_DIRECTORY|windows.FILE_READ_ATTRIBUTES, windows.FILE_DIRECTORY_FILE)
			if err != nil {
				if nonTrovato(err) {
					return nil
				}
				return errCS("non riesco ad aprire: " + n)
			}
			aperte = append(aperte, h)
			var fi windows.ByHandleFileInformation
			if windows.GetFileInformationByHandle(h, &fi) != nil {
				return errCS("non riesco a leggere: " + n)
			}
			if fi.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
				return errCS("c'è una giunzione o un collegamento: " + n)
			}
			cur = h
		}
	}
	// Controllo in più: la cartella aperta sta davvero sotto la radice.
	f := percorsoFinale(cur)
	if f == "" || !dentroDi(f, fin) {
		return errCS("la cartella non è dove dovrebbe")
	}
	// L'elenco delle cartelle ammesse lo decide Tasso qui, non lo script (cancella_ammessi.go).
	if !percorsoAmmesso(f, elencoAmmessi()) {
		return errCS("non è fra le cartelle che Tasso pulisce: " + f)
	}
	c.proteggi = true
	c.svuota(cur, f, 0)
	return nil
}

// svuotaIntera (giro 3, G3-01): svuota tutta la cartella del browser interno di un'app per una
// riparazione esplicita. Vale solo per le cartelle precise di riparazioniIntere (dal profilo vero e
// dalla cartella di Steam in HKLM): lì dentro si toglie tutto, tranne i nomi protetti dovunque.
func (c *cancellatore) svuotaIntera(cartella string) error {
	p, ok := percorsoLocale(cartella)
	if !ok || len(p) <= 3 {
		return errCS("percorso non valido")
	}
	h, fin, err := apriRadice(p)
	if err != nil {
		if nonTrovato(err) {
			return nil
		}
		return err
	}
	defer windows.CloseHandle(h)
	if !riparazioneAmmessa(fin, riparazioniIntere()) {
		return errCS("non è fra le cartelle che Tasso pulisce: " + fin)
	}
	c.soloNomi = true
	c.svuota(h, fin, 0)
	return nil
}

// riparazioniIntere: le cartelle che le riparazioni esplicite svuotano per intero (pulizia.RiparazioniIntere
// dentro AppData\Local del profilo vero, pulizia.RiparazioniSteam dentro la cartella di Steam), anche con
// il percorso vero della cartella SOPRA (C:\Users spostato su D:, Steam su un altro disco). La cartella
// stessa non può essere una giunzione: se porta altrove, il suo percorso vero non è nell'elenco.
func riparazioniIntere() []string {
	var out []string
	add := func(p string) {
		out = append(out, p)
		if f := finaleDi(filepath.Dir(p)); f != "" {
			if q := filepath.Join(f, filepath.Base(p)); !strings.EqualFold(q, p) {
				out = append(out, q)
			}
		}
	}
	if prof := profiloVero(); prof != "" {
		for _, r := range pulizia.RiparazioniIntere {
			add(filepath.Join(prof, "AppData", "Local", r))
		}
	}
	if st := steamVero(); st != "" {
		for _, r := range pulizia.RiparazioniSteam {
			add(filepath.Join(st, r))
		}
	}
	return out
}

// togliElemento: toglie un file o una cartella (con tutto dentro). Una giunzione o un collegamento
// si toglie lui, mai quello a cui punta. La cartella che lo contiene fa da radice.
func (c *cancellatore) togliElemento(elemento string) error {
	p, ok := percorsoLocale(elemento)
	if !ok || len(p) <= 3 {
		return errCS("percorso non valido")
	}
	padre, nome := filepath.Dir(p), filepath.Base(p)
	if !nomeValido(nome) {
		return errCS("percorso non valido")
	}
	hp, finPadre, err := apriRadice(padre)
	if err != nil {
		if nonTrovato(err) {
			return nil
		}
		return err
	}
	defer windows.CloseHandle(hp)
	// giro 2 (N-06): un nome corto 8.3 (LOGIND~1 = "Login Data") non dice cosa è: chiedo a Windows il
	// nome lungo e decido su quello (cartelle ammesse, "mai", dati personali).
	if pulizia.ForseNomeCorto(nome) {
		lungo, ok := nomeLungo(finPadre + `\` + nome)
		if !ok {
			return nil // non c'è (o Windows non sa dirmi il nome vero): non tocco niente
		}
		if !nomeValido(lungo) {
			return errCS("percorso non valido")
		}
		nome = lungo
	}
	if dove := finPadre + `\` + nome; !percorsoAmmesso(dove, elencoAmmessi()) {
		return errCS("non è fra le cartelle che Tasso pulisce: " + dove)
	}
	c.proteggi = !reCestino.MatchString(finPadre + `\` + nome)
	c.togli(hp, nome, finPadre, 0)
	return nil
}

type voce struct {
	nome string
}

// elenca: i nomi dentro la cartella aperta (letti tutti prima di cancellare). completo = false se
// Windows si è fermato con un errore (non "non ce ne sono più") o i nomi erano troppi (giro 4, G4-02).
func elenca(dir windows.Handle) (out []voce, completo bool) {
	buf := make([]uint64, 8192) // 64 KB, allineati
	b := unsafe.Slice((*byte)(unsafe.Pointer(&buf[0])), len(buf)*8)
	classe := uint32(windows.FileFullDirectoryRestartInfo)
	for {
		if len(out) >= 2000000 {
			return out, false
		}
		if err := windows.GetFileInformationByHandleEx(dir, classe, &b[0], uint32(len(b))); err != nil {
			// ERROR_NO_MORE_FILES: finito. Un altro errore: mi fermo, e l'elenco non è completo.
			return out, err == windows.ERROR_NO_MORE_FILES || err == windows.ERROR_FILE_NOT_FOUND
		}
		classe = windows.FileFullDirectoryInfo
		off := 0
		for off+68 <= len(b) {
			next := int(binary.LittleEndian.Uint32(b[off:]))
			ln := int(binary.LittleEndian.Uint32(b[off+60:]))
			if ln > 0 && off+68+ln <= len(b) {
				u := unsafe.Slice((*uint16)(unsafe.Pointer(&b[off+68])), ln/2)
				n := windows.UTF16ToString(u)
				if n != "." && n != ".." {
					out = append(out, voce{nome: n})
				}
			}
			if next == 0 {
				break
			}
			off += next
		}
	}
}

// vecchio: il momento t viene prima del limite (o non c'è limite).
func (c *cancellatore) vecchio(t windows.Filetime) bool {
	if c.limite.IsZero() {
		return true
	}
	return time.Unix(0, t.Nanoseconds()).Before(c.limite)
}

// svuota: toglie quello che c'è dentro la cartella aperta (lei resta). percorso: dove sta la cartella
// (serve solo a saltare i nomi personali).
func (c *cancellatore) svuota(dir windows.Handle, percorso string, prof int) {
	voci, completo := elenca(dir)
	if !completo {
		c.inUso++ // giro 4 (G4-02): Windows non ha dato tutto l'elenco: qualcosa è rimasto
	}
	for _, v := range voci {
		if c.scaduto() {
			return
		}
		if nomeValido(v.nome) {
			c.togli(dir, v.nome, percorso, prof)
		}
	}
}

// togli: toglie "nome" dentro la cartella aperta dir. Le decisioni si prendono su quello che è stato
// aperto davvero (non su quello che diceva l'elenco).
func (c *cancellatore) togli(dir windows.Handle, nome, percorso string, prof int) {
	if c.proteggi && pulizia.PercorsoPersonale(percorso+`\`+nome) {
		c.protetti++
		return // dati personali (cookie, accessi, salvataggi...): restano sempre
	}
	if c.soloNomi && pulizia.NomeSempre(nome) {
		c.protetti++
		return
	}
	acc := uint32(windows.DELETE | windows.FILE_READ_ATTRIBUTES | windows.FILE_WRITE_ATTRIBUTES)
	h, err := apriSotto(dir, nome, acc, 0)
	if err != nil {
		acc &^= windows.FILE_WRITE_ATTRIBUTES
		if h, err = apriSotto(dir, nome, acc, 0); err != nil {
			if !nonTrovato(err) {
				c.inUso++
			}
			return // in uso o senza permesso: resta
		}
	}
	defer windows.CloseHandle(h)
	var fi windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(h, &fi) != nil {
		c.inUso++ // giro 4 (G4-02): non so cosa è, quindi resta (e lo dico)
		return
	}
	// giro 2 (N-06): con un nome corto 8.3 controllo il percorso vero di quello che ho aperto
	if (c.proteggi || c.soloNomi) && pulizia.ForseNomeCorto(nome) {
		vero := percorsoFinale(h)
		if vero == "" || (c.proteggi && pulizia.PercorsoPersonale(vero)) || (c.soloNomi && pulizia.NomeSempre(filepath.Base(vero))) {
			c.protetti++
			return
		}
	}
	a := fi.FileAttributes
	switch {
	case a&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0:
		// Giunzione o collegamento: tolgo solo il collegamento.
		if !c.vecchio(fi.LastWriteTime) {
			c.recenti++
		} else if !cancellaAperto(h, a, acc) {
			c.inUso++
		}
	case a&windows.FILE_ATTRIBUTE_DIRECTORY != 0:
		if prof > 256 {
			// giro 4 (G4-02): troppo profonda, non entro: resta con tutto dentro, e lo conto
			c.inUso += pulizia.CartellaLasciata(true, false, false, false, 0, false)
			return
		}
		// Riapro la stessa cartella (non per nome: proprio quella già aperta) per leggerne l'elenco.
		const lista = windows.FILE_LIST_DIRECTORY | windows.FILE_READ_ATTRIBUTES
		hl, err := apriSotto(h, "", lista, windows.FILE_DIRECTORY_FILE)
		if err != nil {
			// Se Windows non la riapre così, la riapro per nome dentro la cartella sopra (sempre senza
			// seguire giunzioni) e controllo che sia proprio la stessa cartella di prima.
			if h2, err2 := apriSotto(dir, nome, lista, windows.FILE_DIRECTORY_FILE); err2 == nil {
				var f2 windows.ByHandleFileInformation
				if windows.GetFileInformationByHandle(h2, &f2) == nil && stessoFile(&fi, &f2) && f2.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 {
					hl, err = h2, nil
				} else {
					_ = windows.CloseHandle(h2)
				}
			}
		}
		prima := c.inUso + c.protetti + c.recenti
		if err == nil {
			c.svuota(hl, percorso+`\`+nome, prof+1)
			_ = windows.CloseHandle(hl)
		}
		// Solo se vuota (Windows rifiuta di cancellare una cartella piena) e creata da tempo.
		vecchia, tolta := c.vecchio(fi.CreationTime), false
		if vecchia {
			tolta = cancellaAperto(h, a, acc)
		}
		// giro 4 (G4-02): una cartella che non si apre (permessi) o che Windows non toglie resta: la conto
		// fra quelle lasciate, così lo script non dice "svuotata" (prima non finiva in nessun contatore).
		c.inUso += pulizia.CartellaLasciata(false, err == nil, vecchia, tolta, c.inUso+c.protetti+c.recenti-prima, c.fermato)
		if !vecchia {
			c.recenti++ // resta apposta: chi la contiene non è "in uso"
		}
	default:
		// Anche la data di creazione: un file appena estratto da uno zip può avere una data di modifica vecchia.
		if c.vecchio(fi.LastWriteTime) && c.vecchio(fi.CreationTime) {
			sz := int64(fi.FileSizeHigh)<<32 | int64(fi.FileSizeLow)
			if !cancellaAperto(h, a, acc) {
				c.inUso++
			} else if fi.NumberOfLinks <= 1 {
				c.liberati += sz
			}
		} else {
			c.recenti++
		}
	}
}

// stessoFile: le due maniglie aprono lo stesso file (stesso disco e stesso numero del file).
func stessoFile(a, b *windows.ByHandleFileInformation) bool {
	return a.VolumeSerialNumber == b.VolumeSerialNumber && a.FileIndexHigh == b.FileIndexHigh && a.FileIndexLow == b.FileIndexLow
}

// infoBase: FILE_BASIC_INFO di Windows (per togliere "sola lettura").
type infoBase struct {
	CreationTime, LastAccessTime, LastWriteTime, ChangeTime int64
	FileAttributes                                          uint32
	_                                                       uint32
}

// attrImpostabili: gli attributi che si possono riscrivere (non "cartella" o "collegamento").
const attrImpostabili = windows.FILE_ATTRIBUTE_READONLY | windows.FILE_ATTRIBUTE_HIDDEN | windows.FILE_ATTRIBUTE_SYSTEM |
	windows.FILE_ATTRIBUTE_ARCHIVE | windows.FILE_ATTRIBUTE_TEMPORARY | windows.FILE_ATTRIBUTE_OFFLINE |
	windows.FILE_ATTRIBUTE_NOT_CONTENT_INDEXED

// cancellaAperto: segna da cancellare il file o la cartella aperta (sparisce subito).
func cancellaAperto(h windows.Handle, attr, acc uint32) bool {
	fl := uint32(windows.FILE_DISPOSITION_DELETE | windows.FILE_DISPOSITION_POSIX_SEMANTICS | windows.FILE_DISPOSITION_IGNORE_READONLY_ATTRIBUTE)
	if windows.SetFileInformationByHandle(h, windows.FileDispositionInfoEx, (*byte)(unsafe.Pointer(&fl)), 4) == nil {
		return true
	}
	// Windows più vecchio di 10 1809: tolgo "sola lettura" e uso il modo classico.
	tolto := false
	if attr&windows.FILE_ATTRIBUTE_READONLY != 0 && acc&windows.FILE_WRITE_ATTRIBUTES != 0 {
		ib := infoBase{FileAttributes: attr & attrImpostabili &^ windows.FILE_ATTRIBUTE_READONLY}
		if ib.FileAttributes == 0 {
			ib.FileAttributes = windows.FILE_ATTRIBUTE_NORMAL
		}
		tolto = windows.SetFileInformationByHandle(h, windows.FileBasicInfo, (*byte)(unsafe.Pointer(&ib)), uint32(unsafe.Sizeof(ib))) == nil
	}
	del := byte(1)
	if windows.SetFileInformationByHandle(h, windows.FileDispositionInfo, &del, 1) == nil {
		return true
	}
	if tolto { // non cancellato: rimetto "sola lettura"
		ib := infoBase{FileAttributes: attr & attrImpostabili}
		_ = windows.SetFileInformationByHandle(h, windows.FileBasicInfo, (*byte)(unsafe.Pointer(&ib)), uint32(unsafe.Sizeof(ib)))
	}
	return false
}

// tassoExe: il Tasso.exe che sta girando (tenuto bloccato da lockSelfExe), per --cancella-sicura.
func tassoExe() string {
	p, err := os.Executable()
	if err != nil {
		return ""
	}
	return p
}

// profiloVero: la cartella dell'utente scritta da Windows in HKLM (ProfileList), che un programma
// senza permessi non può cambiare. Le cartelle "note" (AppData, Documenti...) invece si possono
// redirigere da HKCU.
func profiloVero() string {
	tok := windows.GetCurrentProcessToken()
	u, err := tok.GetTokenUser()
	if err != nil || u == nil || u.User.Sid == nil {
		return ""
	}
	sid := u.User.Sid.String()
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion\ProfileList\`+sid, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, err := k.GetStringValue("ProfileImagePath")
	if err != nil {
		return ""
	}
	if e, err := registry.ExpandString(v); err == nil {
		v = e
	}
	if q, ok := percorsoLocale(v); ok && len(q) > 3 {
		return q
	}
	return ""
}

// steamVero: la cartella di Steam scritta dall'installatore in HKLM (con steam.exe dentro), "" se no.
func steamVero() string {
	for _, p := range []string{`SOFTWARE\WOW6432Node\Valve\Steam`, `SOFTWARE\Valve\Steam`} {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, p, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		v, _, err := k.GetStringValue("InstallPath")
		k.Close()
		if err != nil {
			continue
		}
		if q, ok := percorsoLocale(strings.ReplaceAll(v, "/", `\`)); ok && len(q) > 3 && fileExists(filepath.Join(q, "steam.exe")) {
			return q
		}
	}
	return ""
}

// elencoAmmessi: dove la cancellazione sicura può lavorare (vedi cancella_ammessi.go). Ogni cartella
// vale anche con il suo percorso vero (C:\Users spostato su D:, Steam su un altro disco).
func elencoAmmessi() cartelleAmmesse {
	c := cartelleVere
	var a cartelleAmmesse
	add := func(lista *[]string, p string) {
		if p == "" {
			return
		}
		*lista = append(*lista, p)
		if f := finaleDi(p); f != "" && !strings.EqualFold(f, strings.TrimRight(p, `\`)) {
			*lista = append(*lista, f)
		}
	}
	// AppData del profilo VERO. Quelle "note" solo se stanno davvero lì dentro.
	if prof := profiloVero(); prof != "" {
		local, roaming := filepath.Join(prof, "AppData", "Local"), filepath.Join(prof, "AppData", "Roaming")
		add(&a.dentro, local)
		add(&a.dentro, roaming)
		add(&a.intere, filepath.Join(local, "Temp"))
		// cache della scheda video dei driver di oggi (sorpresa-14): solo queste due cartelle precise di LocalLow
		add(&a.intere, filepath.Join(prof, "AppData", "LocalLow", "NVIDIA", "PerDriverVersion", "DXCache"))
		add(&a.intere, filepath.Join(prof, "AppData", "LocalLow", "Intel", "ShaderCache"))
		for _, k := range []string{c.Local, c.Roaming} {
			if k != "" && dentroDi(k, prof) {
				add(&a.dentro, k)
			}
		}
	}
	if c.TempOriginale != "" { // già controllata da tempOriginale (nome temp/tmp, niente cartelle personali)
		add(&a.intere, c.TempOriginale)
	}
	if w := c.Win; w != "" {
		for _, s := range []string{"Temp", `SoftwareDistribution\Download`, "Minidump", "LiveKernelReports",
			`ServiceProfiles\LocalService\AppData\Local\Temp`, `ServiceProfiles\NetworkService\AppData\Local\Temp`,
			// C2B-6-E2 (richiesta del lotto E1): le copie .old lasciate dalla riparazione di Windows Update
			`SoftwareDistribution.old`, `System32\catroot2.old`} {
			add(&a.intere, filepath.Join(w, s))
		}
		if sd := filepath.VolumeName(w); sd != "" {
			for _, s := range []string{"AMD", "NVIDIA", `Intel\Logs`, `Intel\ExtremeGraphics`, "EFSTMPWP"} {
				// solo il percorso scritto, mai la destinazione di una giunzione (grande-1 M2):
				// radiceAccettabile rifiuta comunque queste cartelle se portano altrove
				a.intere = append(a.intere, filepath.Join(sd+`\`, s))
			}
		}
	}
	if pd := c.PD; pd != "" {
		for _, s := range []string{`Microsoft\Windows\WER`, `NVIDIA Corporation\NV_Cache`, `NVIDIA Corporation\Downloader`, `GOG.com\Galaxy\webcache`} {
			add(&a.intere, filepath.Join(pd, s))
		}
	}
	for _, pf := range []string{c.PF, c.PF86} {
		if pf != "" {
			add(&a.intere, filepath.Join(pf, `Ubisoft\Ubisoft Game Launcher\cache`))
		}
	}
	if st := steamVero(); st != "" {
		for _, s := range []string{"dumps", "logs", `appcache\httpcache`} {
			add(&a.intere, filepath.Join(st, s))
		}
		// la cache del negozio di Steam nelle versioni che la tengono nella cartella di Steam (come
		// SteamHtmlCache in steps.go): solo le cartelle di cache, accessi e impostazioni restano
		for _, b := range []string{`config\htmlcache`, `config\htmlcache\Default`, `htmlcache`, `htmlcache\Default`} {
			for _, n := range []string{"Cache", "Code Cache", "GPUCache", "GrShaderCache", "DawnCache", "DawnGraphiteCache", "DawnWebGPUCache"} {
				add(&a.intere, filepath.Join(st, b, n))
			}
		}
	}
	// I temporanei di Tasso (Programmi\Tasso\lavoro): le esportazioni Wi-Fi e simili.
	add(&a.intere, filepath.Join(cartellaTasso(), "lavoro"))
	add(&a.mai, filepath.Join(cartellaTasso(), "lavoro", "copie-giochi")) // traduce/copie_protette.go
	add(&a.mai, filepath.Join(cartellaTasso(), "lavoro", "mod"))
	// T1-N14: i file del Telecomando (telefoni collegati, deposito) non si cancellano mai
	add(&a.mai, filepath.Join(cartellaTasso(), "lavoro", "telecomando"))
	if c.TempTasso != "" {
		add(&a.intere, c.TempTasso)
	}
	return a
}

// nomeLungo (giro 2, N-06): il nome lungo dell'ultimo pezzo di p (per i nomi corti 8.3 come LOGIND~1).
func nomeLungo(p string) (string, bool) {
	u, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return "", false
	}
	buf := make([]uint16, 1024)
	n, err := windows.GetLongPathName(u, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 || int(n) >= len(buf) {
		return "", false
	}
	return filepath.Base(windows.UTF16ToString(buf[:n])), true
}
