//go:build windows

package main

// Collaudo 3.3.2 (B-01): dove stanno chiave del QR, elenco dei dispositivi e interruttore del
// Telecomando.
//
// Prima stavano in %LOCALAPPDATA%\Tasso (e l'interruttore in settings.json): lì legge e scrive ogni
// programma dell'utente, anche senza permessi. Un programma cattivo poteva accendere il telecomando,
// leggere la chiave (DPAPI dell'utente si apre da ogni suo programma) e farsi mandare da Tasso, che
// gira da amministratore, tasti e clic sulle finestre da amministratore: uno scavalcamento di UAC.
//
// Adesso:
//   - stanno in Programmi\Tasso\lavoro\telecomando (cartellaTasso): una cartella con permessi solo
//     per SYSTEM e Administrators (proprietario Administrators, permessi non ereditati: gli utenti
//     non possono né leggere né scrivere). Programmi\Tasso\lavoro lo crea l'installatore, e in
//     Programmi un programma normale non può creare cartelle o collegamenti (a differenza di
//     ProgramData, dove ogni utente può creare cartelle prima di Tasso). I file restano anche
//     protetti con DPAPI, come prima;
//   - l'interruttore è il file "acceso" in quella cartella: settings.json non accende più il
//     telecomando;
//   - il telecomando funziona solo con Tasso aperto con i permessi di amministratore (senza
//     permessi la pagina lo dice);
//   - in più il server rifiuta ogni richiesta che arriva dal PC stesso (telecomando/server.go).
//
// Primo avvio (una volta sola, alla prima apertura da amministratore; sorpresa S-02): il telecomando
// parte spento, con l'elenco vuoto e una chiave nuova. Niente si prende dai vecchi file in AppData o
// da settings.json (scrivibili da ogni programma dell'utente); i vecchi file si tolgono.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"tasso/telecomando"
)

var errTelAdmin = errors.New("serve Tasso con i permessi di amministratore")

// sdTelDeposito: proprietario Administrators, solo SYSTEM e Administrators (cartella e file dentro).
const sdTelDeposito = "O:BAG:SYD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"

// 3.3.5: una sottocartella per account Windows. Chiave ed elenco sono cifrati per il singolo account: con
// una cartella sola due amministratori si cancellavano i telefoni a vicenda.
func telDepositoBase() string { return filepath.Join(cartellaTasso(), "lavoro", "telecomando") }

func telDepositoDir() string { return filepath.Join(telDepositoBase(), sidOtt()) }

// la cartella già preparata in questa apertura di Tasso (i permessi si rimettono una volta sola)
var (
	telDepMu sync.Mutex
	telDepOK string
)

// telDepositoPronto: la cartella protetta, creata se manca e con i permessi rimessi a posto.
func telDepositoPronto() (string, error) {
	if !elevato() {
		return "", errTelAdmin
	}
	telDepMu.Lock()
	defer telDepMu.Unlock()
	if telDepOK != "" {
		if fi, err := os.Lstat(telDepOK); err == nil && fi.IsDir() && !èLink(fi) {
			return telDepOK, nil
		}
		telDepOK = ""
	}
	d, err := telDepositoPrepara()
	if err == nil {
		telDepOK = d
	}
	return d, err
}

func telDepositoPrepara() (string, error) {
	if _, err := telCartellaProtetta(telDepositoBase()); err != nil {
		return "", err
	}
	d, err := telCartellaProtetta(telDepositoDir())
	if err == nil {
		err = telSpostaVecchi(telDepositoBase(), d)
	}
	return d, err
}

// telSpostaVecchi: i file della 3.3.4 stavano nella cartella comune. Li prende solo l'account che riesce a
// leggerne la chiave (cioè chi li ha scritti); gli altri partono da zero, con il telecomando spento.
// Un file ancora occupato (antivirus) è un errore: si riprova dopo, e i telefoni non si dimenticano.
func telSpostaVecchi(da, a string) error {
	ritorno := false
	if fa, err := os.Lstat(filepath.Join(a, telDepAcceso)); !os.IsNotExist(err) {
		// Rimessa la 3.3.4 e poi di nuovo la 3.3.5: nella cartella comune ci sono i telefoni più nuovi
		fd, e := os.Lstat(filepath.Join(da, telDepAcceso))
		if err != nil || e != nil || !fd.ModTime().After(fa.ModTime()) {
			return nil
		}
		ritorno = true
	}
	b, err := telLeggiFile(filepath.Join(da, telDepChiave))
	if os.IsNotExist(err) && !ritorno { // già spostata, l'altra volta mi ero fermato a metà
		b, err = telLeggiFile(filepath.Join(a, telDepChiave))
	}
	if telOccupato(err) {
		return err
	}
	if err != nil || !telecomando.ChiaveValida(unprotectString(strings.TrimSpace(string(b)))) {
		return nil
	}
	// "acceso" per ultimo: è il segno che è finito. La chiave si copia e si toglie dopo: fermandosi a metà resta anche
	// di là, e la volta dopo si riconosce ancora di chi sono i file.
	for _, n := range []string{telDepElenco, telDepRicollega, telDepChiave, telDepAcceso} {
		sposta := func() error {
			if n == telDepChiave {
				return os.WriteFile(filepath.Join(a, n), b, 0o600)
			}
			return os.Rename(filepath.Join(da, n), filepath.Join(a, n))
		}
		err := sposta()
		for i := 0; i < 10 && telOccupato(err); i++ {
			time.Sleep(200 * time.Millisecond)
			err = sposta()
		}
		if err != nil && !os.IsNotExist(err) {
			telRegistro("file di prima non spostato: " + err.Error())
			if telOccupato(err) {
				return err
			}
			return nil // senza "acceso": si riparte da zero
		}
	}
	_ = os.Remove(filepath.Join(da, telDepChiave))
	return nil
}

func telOccupato(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}

func telCartellaProtetta(d string) (string, error) {
	base := cartellaTasso()
	if err := controllaPercorsoIn(base, d); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(d), 0o755); err != nil {
		return "", err
	}
	sd, err := windows.SecurityDescriptorFromString(sdTelDeposito)
	if err != nil {
		return "", err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	n, err := windows.UTF16PtrFromString(d)
	if err != nil {
		return "", err
	}
	if err := windows.CreateDirectory(n, &sa); err != nil && err != windows.ERROR_ALREADY_EXISTS {
		return "", err
	}
	fi, err := os.Lstat(d)
	if err != nil {
		return "", err
	}
	if èLink(fi) || !fi.IsDir() {
		return "", errPercorsoLink
	}
	// anche se c'era già: proprietario e permessi giusti, sempre
	owner, _, err := sd.Owner()
	if err != nil {
		return "", err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return "", err
	}
	if err := windows.SetNamedSecurityInfo(d, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		owner, nil, dacl, nil); err != nil {
		return "", err
	}
	if err := controllaPercorsoIn(base, d); err != nil {
		return "", err
	}
	return d, nil
}

// telDepLeggi: un file della cartella protetta (al massimo 1 MB, solo file normali).
func telDepLeggi(nome string) ([]byte, error) {
	d, err := telDepositoPronto()
	if err != nil {
		return nil, err
	}
	return telLeggiFile(filepath.Join(d, nome))
}

func telLeggiFile(p string) ([]byte, error) {
	fi, err := os.Lstat(p)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > 1<<20 {
		return nil, errPercorsoLink
	}
	b, err := os.ReadFile(p)
	for i := 0; i < 10 && err != nil && !os.IsNotExist(err); i++ { // 3.3.5: occupato un attimo (antivirus): prima i telefoni si dimenticavano
		time.Sleep(200 * time.Millisecond)
		b, err = os.ReadFile(p)
	}
	return b, err
}

// telDepScrivi: scrive un file della cartella protetta in modo sicuro (file nuovo accanto, scritto
// fino in fondo, poi messo al posto del vecchio): o il nuovo intero o il vecchio, mai mezzo.
func telDepScrivi(nome string, b []byte) error {
	d, err := telDepositoPronto()
	if err != nil {
		return err
	}
	p := filepath.Join(d, nome)
	tmp := p + ".nuovo"
	_ = os.Remove(tmp)
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, p)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

// telDepTogli: toglie un file della cartella protetta (B-05: meglio niente che un file vecchio).
func telDepTogli(nome string) error {
	d, err := telDepositoPronto()
	if err != nil {
		return err
	}
	err = os.Remove(filepath.Join(d, nome))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// File nella cartella protetta.
const (
	telDepChiave = "chiave"
	telDepElenco = "dispositivi"
	telDepAcceso = "acceso"
	// sorpresa S-02: avviso "dopo l'aggiornamento ricollega il telefono" (finché non lo riaccendi)
	telDepRicollega = "ricollega"
)

// telAccesoSalvato: l'utente ha acceso il telecomando (file "acceso" nella cartella protetta).
// Senza permessi di amministratore: no.
func telAccesoSalvato() bool {
	b, err := telDepLeggi(telDepAcceso)
	return err == nil && strings.TrimSpace(string(b)) == "1"
}

// telMigraSeServe (sorpresa S-02): il primo avvio con la cartella protetta (aggiornamento dalla 3.3.1
// o dalla prova della 3.3.2). Una volta sola: il segno è il file "acceso".
// Il telecomando parte da zero: SPENTO, elenco dei dispositivi VUOTO, chiave del QR NUOVA. Dai vecchi
// file in AppData e da settings.json non si prende niente: li può scrivere ogni programma
// dell'utente, e un programma cattivo ci avrebbe potuto mettere la sua chiave e "acceso". L'utente
// riaccende il telecomando e ricollega il telefono una volta (la pagina lo dice). Le altre
// impostazioni dell'utente non si toccano.
func telMigraSeServe() error {
	if _, err := telDepLeggi(telDepAcceso); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	vecchi := []string{filepath.Join(appDir, "telecomando.chiave"), filepath.Join(appDir, "telecomando.dispositivi")}
	// c'era la prova? Serve solo per l'avviso "ricollega il telefono" (nessun dato viene letto)
	cera := false
	for _, p := range vecchi {
		if _, err := os.Lstat(p); err == nil {
			cera = true
		}
	}
	setMu.Lock()
	cera = cera || settings.TelecomandoOn
	setMu.Unlock()
	if err := telDepTogli(telDepElenco); err != nil {
		return err
	}
	if _, err := telNuovaChiave(); err != nil {
		return err
	}
	if cera {
		if err := telDepScrivi(telDepRicollega, []byte("1")); err != nil {
			return err
		}
	}
	if err := telDepScrivi(telDepAcceso, []byte("0")); err != nil {
		return err
	}
	for _, p := range vecchi {
		if controllaPercorsoApp(filepath.Dir(p)) == nil {
			_ = os.Remove(p) // un collegamento si toglie lui, non il file a cui punta
		}
	}
	telRegistro("primo avvio nella cartella protetta: telecomando spento, elenco vuoto, chiave nuova")
	return nil
}

// telDaRicollegare: dopo l'aggiornamento la pagina dice di ricollegare il telefono, finché l'utente
// non riaccende il telecomando.
func telDaRicollegare() bool {
	b, err := telDepLeggi(telDepRicollega)
	return err == nil && strings.TrimSpace(string(b)) == "1"
}

// telChiave: la chiave del QR salvata, o una nuova (salvata). Errore se non si riesce a salvarla:
// allora il telecomando non parte (B-05).
func telChiave() (string, error) {
	if b, err := telDepLeggi(telDepChiave); err == nil {
		if k := unprotectString(strings.TrimSpace(string(b))); telecomando.ChiaveValida(k) {
			return k, nil
		}
	} else if errors.Is(err, errTelAdmin) {
		return "", err
	}
	return telNuovaChiave()
}

// telNuovaChiave: una chiave del QR nuova, salvata protetta. La chiave torna sempre (si usa subito
// in memoria); se non si salva, il file vecchio si toglie (al riavvio non torna la chiave vecchia)
// e l'errore dice di fermare i collegamenti (B-05).
func telNuovaChiave() (string, error) {
	k := telecomando.NuovaChiave()
	p := protectString(k)
	var err error
	if p == "" {
		err = errors.New("DPAPI non funziona")
	} else {
		err = telDepScrivi(telDepChiave, []byte(p))
	}
	if err != nil {
		telRegistro("chiave non salvata: " + err.Error())
		if e := telDepTogli(telDepChiave); e != nil {
			telRegistro("chiave vecchia non tolta: " + e.Error())
		}
	}
	return k, err
}

func telLeggiElenco() []byte {
	b, err := telDepLeggi(telDepElenco)
	if err != nil {
		return nil
	}
	return []byte(unprotectString(strings.TrimSpace(string(b))))
}

// telSalvaElenco: mai in chiaro. Se non si salva, il file vecchio si toglie (al riavvio non tornano
// i telefoni staccati) e il server ferma i collegamenti finché non riesce (B-05).
func telSalvaElenco(b []byte) error {
	p := protectString(string(b))
	var err error
	if p == "" {
		err = errors.New("DPAPI non funziona")
	} else {
		err = telDepScrivi(telDepElenco, []byte(p))
	}
	if err != nil {
		telRegistro("elenco dei dispositivi non salvato: " + err.Error())
		if e := telDepTogli(telDepElenco); e != nil {
			telRegistro("elenco vecchio non tolto: " + e.Error())
		}
	}
	return err
}
