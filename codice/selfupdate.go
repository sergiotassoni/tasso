package main

// Aggiornamento di Tasso con un clic: scarica Tasso.zip dal progetto su GitHub, controlla
// l'impronta SHA-256 pubblicata accanto (Tasso.sha256), mette il nuovo Tasso.exe al posto
// di quello vecchio e riapre Tasso. Il vecchio resta come Tasso.old.exe e si cancella
// quando la pagina del nuovo è pronta (se il nuovo non parte, torna lui: aggiornamento_ritorno.go).

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"debug/pe"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/sys/windows"

	"tasso/traduce"
)

const shaURL = "https://raw.githubusercontent.com/sergiotassoni/tasso/main/Tasso.sha256"

// File che, se ci sono accanto a Tasso.exe, vengono aggiornati insieme a lui.
var updateExtras = []string{"Manuale_Tasso.pdf", "LEGGIMI.txt", "INDICE.txt", "LICENZE.txt", "Manual_Tasso_EN.pdf", "README.txt", "INDEX.txt", "LICENSES.txt"}

func updMsg(stage, msg string) {
	// fin331-17: l'esito dell'aggiornamento resta in logs\avvio.txt per il tecnico (si vedeva solo una volta)
	if stage == "error" || stage == "done" || stage == "stop" {
		scriviAvvio("aggiornamento: " + stage + " " + msg)
	}
	emit("onSelfUpdate", map[string]interface{}{"stage": stage, "msg": msg})
}

func httpGet(url string, max int64, timeout time.Duration) ([]byte, error) {
	client := clientInternet(timeout)
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("risposta %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, fmt.Errorf("file troppo grande")
	}
	return b, nil
}

// msgNonFirmato: un Tasso senza firma digitale è solo una versione di prova: non si aggiorna da
// solo (né Tasso.zip né l'installatore), perché senza una firma da confrontare l'unico controllo
// sarebbe l'impronta pubblicata sullo stesso sito del file. Si scarica a mano (F14-20: con il
// collegamento delle Impostazioni, sotto "Aggiorna ora"; in Info non c'è).
const msgNonFirmato = "Questa è una versione di prova di Tasso, senza firma digitale: non si aggiorna da sola. Scarica la versione nuova a mano: Impostazioni, il collegamento \"oppure scarica…\" sotto Aggiorna ora."

// msgSenzaPermessiAgg: Tasso aperto senza permessi da amministratore non può scrivere in Programmi
// (né la copia per il controllo della firma, né il Tasso nuovo): niente conto alla rovescia, niente
// download inutile, e il motivo vero (sorpresa-12).
const msgSenzaPermessiAgg = "Per aggiornare Tasso servono i permessi da amministratore: premi \"Chiedi i permessi\" e poi Aggiorna ora."

// provaAgg: la finestra non fa partire il conto alla rovescia e dice subito perché (versione di
// prova senza firma, o Tasso senza permessi).
func provaAgg() (bool, string) {
	if !aggiornabileDaSolo() {
		return true, msgNonFirmato
	}
	if !elevato() {
		return true, msgSenzaPermessiAgg
	}
	return false, msgNonFirmato
}

// aggiornabileDaSolo: solo un Tasso firmato si aggiorna dall'interno (la firma vera, cioè
// valida e con lo stesso nome, la controlla poi checkUpdateSignature su quello nuovo).
func aggiornabileDaSolo() bool {
	cur, err := os.Executable()
	return err == nil && exeHasSignature(cur)
}

func selfUpdate() {
	if !aggiornabileDaSolo() {
		updMsg("error", msgNonFirmato)
		return
	}
	if !elevato() {
		updMsg("error", msgSenzaPermessiAgg)
		return
	}
	if isRunning() {
		updMsg("error", "Sta girando una pulizia: aspetta che finisca, poi aggiorna.")
		return
	}
	u := checkUpdate()
	if e, ok := u["error"].(string); ok && e != "" {
		updMsg("error", e)
		return
	}
	if n, _ := u["newer"].(bool); !n {
		updMsg("error", "Hai già l'ultima versione.")
		return
	}
	if e, _ := u["eco"].(bool); e {
		ecoSelfUpdate(u) // ecoupdate.go: Tasso, Tasso Zip e Tasso PDF con l'installatore
		return
	}
	latest, _ := u["latest"].(string)
	updMsg("work", "Scarico Tasso "+latest+"…")
	// P10: dalla Release l'impronta e l'indirizzo (fissato sul tag) li ha già dati l'elenco letto in checkUpdate
	want, zipURL := "", downloadURL
	if z, _ := u["zip"].(string); z != "" {
		want, _ = u["sha"].(string)
		zipURL = z
	} else {
		sum, err := httpGet(shaURL, 200, 20*time.Second)
		if err != nil {
			updMsg("error", msgSenzaRete("Non riesco a scaricare l'aggiornamento: controlla la connessione e riprova.", err))
			return
		}
		f := strings.Fields(string(sum) + " x")
		want = strings.ToLower(strings.TrimSpace(f[0]))
		// Formato: "impronta  Tasso.zip  versione". Se la versione non è ancora quella nuova,
		// il sito non ha finito di aggiornarsi: meglio aspettare che reinstallare la vecchia.
		if len(f) >= 4 && f[2] != latest {
			updMsg("error", "Il sito sta ancora preparando la versione "+latest+": riprova tra qualche minuto.")
			return
		}
	}
	if want == "" {
		updMsg("error", "Controllo aggiornamenti non riuscito.")
		return
	}
	data, err := httpGet(zipURL, 80<<20, 5*time.Minute)
	if err != nil {
		updMsg("error", msgSenzaRete("Download non riuscito: controlla la connessione e riprova.", err))
		return
	}
	h := sha256.Sum256(data)
	if hex.EncodeToString(h[:]) != want {
		updMsg("error", "Il file scaricato non è quello giusto (impronta diversa): non lo uso. Riprova tra qualche minuto.")
		return
	}
	updMsg("work", "Controllo il file scaricato…")
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		updMsg("error", "Il file scaricato è rovinato: riprova.")
		return
	}
	const maxFile = 80 << 20
	files := map[string][]byte{}
	for _, f := range zr.File {
		name := filepath.Base(f.Name)
		if name != "Tasso.exe" && !contains(updateExtras, name) {
			continue
		}
		// Un file più grande del previsto non lo taglio (verrebbe un Tasso.exe a metà): rifiuto tutto.
		if f.UncompressedSize64 > maxFile {
			updMsg("error", "Nel file scaricato c'è un file troppo grande: non aggiorno.")
			return
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(rc, maxFile+1))
		rc.Close()
		if len(b) > maxFile {
			updMsg("error", "Nel file scaricato c'è un file troppo grande: non aggiorno.")
			return
		}
		if err == nil {
			files[name] = b
		}
	}
	exe := files["Tasso.exe"]
	if len(exe) < 1<<20 || !bytes.HasPrefix(exe, []byte("MZ")) {
		updMsg("error", "Nel file scaricato manca Tasso.exe: non aggiorno.")
		return
	}
	// Mai indietro: dentro il Tasso.exe scaricato ci deve essere proprio la versione annunciata, e
	// più nuova di questa (un Tasso vecchio, anche firmato, con un VERSION alto non passa).
	if v := versioneDentro(exe); v == "" || v != latest || !verNewer(v, appVersion) {
		updMsg("error", "Il file scaricato è una versione vecchia o non è quella annunciata: non lo installo.")
		return
	}
	// Stesso identico Tasso.exe di quello aperto (es. versione pubblicata senza cambiare il numero
	// dentro il programma): non lo reinstallo a ogni apertura.
	if me, err := os.Executable(); err == nil {
		if old, err := os.ReadFile(me); err == nil && sha256.Sum256(old) == sha256.Sum256(exe) {
			updMsg("error", "Hai già questa versione.")
			return
		}
	}
	// Da qui in poi non deve partire nient'altro: tra poco Tasso si chiude.
	updating.Store(true)
	if isRunning() || otherBusy("update") || traduce.StaInstallando() {
		updating.Store(false)
		updMsg("error", "Tasso sta facendo un altro lavoro: aspetta che finisca, poi aggiorna.")
		return
	}
	attesa := 600
	aspettaChiScrive(&attesa)
	if giocoAperto() { // può essere partito mentre aspettavo
		updating.Store(false)
		updMsg("error", "Hai un gioco aperto: aggiorna quando hai finito di giocare.")
		return
	}
	cur, err := os.Executable()
	if err != nil {
		updating.Store(false)
		updMsg("error", "Non trovo dove si trova Tasso.")
		return
	}
	dir := filepath.Dir(cur)
	newPath := filepath.Join(dir, "Tasso.new.exe")
	oldPath := strings.TrimSuffix(cur, filepath.Ext(cur)) + ".old.exe"
	updMsg("work", "Installo la nuova versione…")
	if err := os.WriteFile(newPath, exe, 0o755); err != nil {
		_ = os.Remove(newPath)
		updating.Store(false)
		updMsg("error", "Non posso scrivere nella cartella di Tasso. Scarica lo zip a mano: Impostazioni, \"oppure scarica lo zip\".")
		return
	}
	// Firma digitale: se questo Tasso è firmato, il nuovo deve essere firmato anche lui, con lo
	// stesso nome. Così, anche se qualcuno entrasse nel progetto su GitHub e cambiasse zip e impronta,
	// un Tasso finto non verrebbe mai installato.
	// Il controllo della firma vale solo se questo Tasso è firmato: altrimenti non lo dico.
	if exeHasSignature(cur) {
		updMsg("work", "Controllo la firma digitale…")
	} else {
		updMsg("work", "Controllo che il file sia quello giusto…")
	}
	// la firma la controllo su una copia in Programmi (solo gli amministratori ci scrivono): il file
	// nella cartella di Tasso un altro programma potrebbe scambiarlo durante il controllo
	verifica, err := copiaPerVerifica(exe)
	if err != nil {
		_ = os.Remove(newPath)
		updating.Store(false)
		updMsg("error", "Non riesco a preparare il controllo della firma: per sicurezza non aggiorno. Scarica lo zip a mano: Impostazioni, \"oppure scarica lo zip\".")
		return
	}
	msg := checkUpdateSignature(cur, verifica)
	_ = os.Remove(verifica)
	if msg != "" {
		_ = os.Remove(newPath)
		updating.Store(false)
		updMsg("error", msg)
		return
	}
	vecchio, _ := readSelfExe() // per controllare, se torno indietro, che rimetto proprio questo
	_ = os.Remove(oldPath)
	unlockSelfExe() // se no non potrei rinominarlo
	if err := os.Rename(cur, oldPath); err != nil {
		lockSelfExe()
		_ = os.Remove(newPath)
		updating.Store(false)
		updMsg("error", "Non riesco a sostituire Tasso.exe. Scarica lo zip a mano: Impostazioni, \"oppure scarica lo zip\".")
		return
	}
	if err := os.Rename(newPath, cur); err != nil {
		_ = os.Rename(oldPath, cur) // rimetto com'era
		lockSelfExe()
		_ = os.Remove(newPath)
		updating.Store(false)
		updMsg("error", rimessoMsg(vecchio, "Non riesco a sostituire Tasso.exe. Scarica lo zip a mano: Impostazioni, \"oppure scarica lo zip\"."))
		return
	}
	// Blocco subito il file nuovo e controllo che sia proprio quello scaricato e verificato: un
	// programma senza privilegi non deve poterlo cambiare tra il controllo della firma e l'avvio.
	locked := lockSelfExe()
	if b, err := readSelfExe(); !locked || err != nil || !bytes.Equal(b, exe) {
		unlockSelfExe()
		_ = os.Remove(cur)
		_ = os.Rename(oldPath, cur)
		lockSelfExe()
		updating.Store(false)
		updMsg("error", rimessoMsg(vecchio, "Il file nuovo è cambiato durante l'aggiornamento: per sicurezza non lo apro. Scarica lo zip a mano: Impostazioni, \"oppure scarica lo zip\"."))
		return
	}
	// Anche la copia in Programmi (quella delle attività pianificate) passa alla versione nuova,
	// così le due copie non si rimettono a vicenda la versione vecchia.
	if pf := programFilesDir(); pf != "" {
		pdir := cartellaTasso() // ecosistema.go: di base Programmi\Tasso
		if fileExists(filepath.Join(pdir, "Tasso.exe")) && !strings.EqualFold(filepath.Clean(dir), filepath.Clean(pdir)) {
			_ = installProgramCopy(pdir, exe, latest)
		} else if strings.EqualFold(filepath.Clean(dir), filepath.Clean(pdir)) {
			_ = os.WriteFile(filepath.Join(pdir, "VERSIONE"), []byte(latest), 0o644)
		}
	}
	for name, b := range files {
		if name == "Tasso.exe" {
			continue
		}
		p := filepath.Join(dir, name)
		if _, err := os.Stat(p); err == nil {
			_ = os.WriteFile(p, b, 0o644)
		}
	}
	aspettaChiScrive(&attesa)
	updMsg("done", "Fatto! Tasso "+latest+" si riapre tra un attimo.")
	time.Sleep(1500 * time.Millisecond)
	// Aspetto che finisca un eventuale cambio di modalità, così non chiudo Tasso a metà di uno script.
	// 3.1: lo aspetto PRIMA di aprire la copia nuova, che aspetta la vecchia al massimo 2 minuti:
	// se il cambio durava di più, la nuova si arrendeva e Tasso restava chiuso.
	modeMu.Lock()
	cmd := exec.Command(cur, "--after-update")
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		modeMu.Unlock()
		updating.Store(false)
		updMsg("error", "Aggiornato, ma non riesco a riaprirlo: chiudi Tasso e riaprilo tu.")
		return
	}
	// fin331-19: il ritorno automatico alla versione di prima (avviaGuardiaAgg) resta SPENTO nella
	// 3.3.1: fuori da Programmi un altro programma potrebbe cambiare Tasso.old.exe, e un nuovo che non
	// parte mai creerebbe un giro di aggiornamenti. Tasso.old.exe resta comunque finché il nuovo non è
	// pronto, per rimetterlo a mano. Da rifare con controllo e blocco del file nella 3.3.2.
	scriviAvvio("aggiornamento: aperto Tasso " + latest + ", il vecchio resta come " + filepath.Base(oldPath) + " finché il nuovo non è pronto")
	trayStop() // tray.go: tolgo l'icona vicino all'orologio, la rimette la copia nuova
	wv.Dispatch(func() { wv.Terminate() })
}

// pagScrivendo (3.3.5): nella finestra di Tasso c'è un riquadro aperto con del testo (una password nuova, un
// messaggio di "Scrivici"). Lo dice la pagina.
var pagScrivendo atomic.Bool

// aspettaChiScrive: l'aggiornamento non chiude Tasso mentre scrivi. resta: i secondi che si può
// ancora aspettare, 10 minuti in tutto per ogni aggiornamento (3.3.5: prima 10 minuti ogni volta).
// Intanto "Scrivici" può mandare il messaggio (async), e un invio già partito finisce prima di chiudere.
func aspettaChiScrive(resta *int) {
	aggAspettaChiScrive.Store(true)
	for ; *resta > 0 && pagScrivendo.Load(); *resta-- {
		time.Sleep(time.Second)
	}
	aggAspettaChiScrive.Store(false)
	for i := 0; i < 120 && lavoroInCorso("feedback"); i++ {
		time.Sleep(time.Second)
	}
}

var aggAspettaChiScrive atomic.Bool

func lavoroInCorso(kind string) bool {
	busyMu.Lock()
	defer busyMu.Unlock()
	return busy[kind]
}

// cleanOldExe toglie il Tasso.old.exe lasciato dall'aggiornamento (riprova per qualche secondo:
// la copia vecchia potrebbe non essersi ancora chiusa del tutto).
func cleanOldExe() {
	go func() {
		defer guard("cleanEcoSetup")
		riapriStudioDopoAgg() // ecoupdate.go: Tasso Studio chiuso da Tasso per l'aggiornamento
		cleanEcoSetup()       // ecoupdate.go: copie dell'installatore rimaste in Programmi
	}()
	// resti in Programmi di un controllo della firma o di un "Togli Tasso" interrotti (più vecchi di
	// 10 minuti: uno in corso adesso non lo tocco)
	if pf := programFilesDir(); pf != "" {
		var m []string
		for _, pat := range []string{"tasso-verifica-*.exe", "togli-tasso-*.cmd"} {
			g, _ := filepath.Glob(filepath.Join(pf, pat))
			m = append(m, g...)
		}
		for _, d := range cartelleResteVerifica() { // fin331-06: anche in Programmi\Tasso\lavoro\verifica
			if d != pf {
				g, _ := filepath.Glob(filepath.Join(d, "tasso-verifica-*.exe"))
				m = append(m, g...)
			}
		}
		for _, f := range m {
			if fi, err := os.Lstat(f); err == nil && fi.Mode().IsRegular() && time.Since(fi.ModTime()) > 10*time.Minute {
				_ = os.Remove(f)
			}
		}
	}
	// fin331-17: dopo un aggiornamento Tasso.old.exe resta finché la pagina nuova non è pronta (la usa
	// la guardia che rimette la versione di prima se la nuova non parte: aggiornamento_ritorno.go)
	for _, a := range os.Args[1:] {
		if a == "--after-update" {
			return
		}
	}
	togliOldExe(10)
}

// togliOldExe: toglie Tasso.old.exe accanto a Tasso.exe (riprova n volte, ogni 2 secondi).
func togliOldExe(n int) {
	cur, err := os.Executable()
	if err != nil {
		return
	}
	old := strings.TrimSuffix(cur, filepath.Ext(cur)) + ".old.exe"
	for i := 0; i < n; i++ {
		if _, err := os.Stat(old); err != nil {
			return
		}
		if os.Remove(old) == nil {
			return
		}
		time.Sleep(2 * time.Second)
	}
}

// exeHasSignature: il file ha una firma Authenticode dentro (non dice se è valida: serve solo
// per scegliere il messaggio giusto mentre controllo).
func exeHasSignature(p string) bool {
	f, err := pe.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	const security = 4 // IMAGE_DIRECTORY_ENTRY_SECURITY
	switch h := f.OptionalHeader.(type) {
	case *pe.OptionalHeader64:
		return h.NumberOfRvaAndSizes > security && h.DataDirectory[security].Size > 0
	case *pe.OptionalHeader32:
		return h.NumberOfRvaAndSizes > security && h.DataDirectory[security].Size > 0
	}
	return false
}

// byteHannoFirma: come exeHasSignature, ma sui byte già letti (senza riaprire il file).
func byteHannoFirma(exe []byte) bool {
	f, err := pe.NewFile(bytes.NewReader(exe))
	if err != nil {
		return false
	}
	defer f.Close()
	const security = 4 // IMAGE_DIRECTORY_ENTRY_SECURITY
	switch h := f.OptionalHeader.(type) {
	case *pe.OptionalHeader64:
		return h.NumberOfRvaAndSizes > security && h.DataDirectory[security].Size > 0
	case *pe.OptionalHeader32:
		return h.NumberOfRvaAndSizes > security && h.DataDirectory[security].Size > 0
	}
	return false
}

type sigInfo struct {
	Status  string `json:"status"`
	Subject string `json:"subject"`
}

// sigFull: la firma più chi ha emesso il certificato (un pezzo del nome per riga).
type sigFull struct {
	sigInfo
	Issuer []string `json:"issuer"`
}

// sigConRadice (C3B-N1): sigFull più MachineRoot, cioè la radice della catena è tra le autorità del
// COMPUTER (Cert:\LocalMachine\Root), non una aggiunta solo nei certificati dell'utente (lo può fare
// anche un programma senza permessi). Tipo a parte per non cambiare sigFull (usato nei test).
type sigConRadice struct {
	sigFull
	MachineRoot bool `json:"machineRoot"`
}

const sigCheckScript = `
function Sig([string]$p) {
  $s = Get-AuthenticodeSignature -LiteralPath $p -ErrorAction SilentlyContinue
  if (-not $s) { return [ordered]@{ status = 'Error'; subject = ''; issuer = @() } }
  $sub = ''; $iss = @(); $mr = $false
  if ($s.SignerCertificate) {
    $sub = [string]$s.SignerCertificate.Subject
    # Un pezzo per riga (le virgole dentro le virgolette non contano): niente trucchi col nome.
    $iss = @(($s.SignerCertificate.IssuerName.Decode([Security.Cryptography.X509Certificates.X500DistinguishedNameFlags]::UseNewLines)) -split "\r?\n" | Where-Object { $_ })
    # C3B-N1: la radice della catena deve essere tra quelle del computer, non una aggiunta dall'utente
    # (lo stesso controllo della firma NVIDIA, gpudriver.go).
    try {
      $ch = New-Object Security.Cryptography.X509Certificates.X509Chain
      $ch.ChainPolicy.RevocationMode = 'NoCheck'
      # F1-N4: anche i certificati intermedi che stanno dentro la firma del file (se no, senza rete
      # verso Certum, la catena si ferma al certificato di Tasso). La radice resta quella del computer.
      try {
        $col = New-Object Security.Cryptography.X509Certificates.X509Certificate2Collection
        $col.Import($p)
        [void]$ch.ChainPolicy.ExtraStore.AddRange($col)
      } catch { }
      [void]$ch.Build($s.SignerCertificate)
      if ($ch.ChainElements.Count -gt 0) {
        $root = $ch.ChainElements[$ch.ChainElements.Count - 1].Certificate
        $mr = [bool](Test-Path -LiteralPath ('Cert:\LocalMachine\Root\' + $root.Thumbprint))
      }
    } catch { $mr = $false }
  }
  return [ordered]@{ status = [string]$s.Status; subject = $sub; issuer = $iss; machineRoot = $mr }
}
$o = [ordered]@{ cur = (Sig ([string]$A.cur)); new = (Sig ([string]$A.new)) }
[Console]::Out.WriteLine('JSON ' + (ConvertTo-Json -InputObject $o -Compress -Depth 4))
`

// checkUpdateSignature restituisce "" se il nuovo Tasso.exe si può installare, altrimenti il motivo.
func checkUpdateSignature(cur, newExe string) string {
	r := runPSArgs(sigCheckScript, map[string]string{"cur": cur, "new": newExe}, 2*time.Minute, nil)
	var res struct {
		Cur sigConRadice `json:"cur"`
		New sigConRadice `json:"new"`
	}
	if r.JSON == "" || json.Unmarshal([]byte(r.JSON), &res) != nil {
		return "Non riesco a controllare la firma digitale del nuovo Tasso: per sicurezza non aggiorno. Scarica lo zip a mano: Impostazioni, \"oppure scarica lo zip\"."
	}
	return firmaAggDecisioneRadice(res.Cur.sigFull, res.New.sigFull, res.New.MachineRoot)
}

// firmaAggDecisione: la regola intera per accettare il nuovo Tasso (o TassoSetup), separata per poterla
// provare. Assemblaggio 3.3.2 (Caccia BUG-02, "a tempo"): prima il soggetto del certificato doveva
// essere identico, anche città e provincia. Il certificato di oggi scade il 9/11/2027: al rinnovo
// basta che cambi un campo e ogni Tasso 3.3.2 avrebbe rifiutato per sempre gli aggiornamenti.
// Adesso, se il soggetto non è identico, si accetta SOLO se:
//   - le due firme sono valide per Windows (Status "Valid": firma intatta e catena fino a
//     un'autorità fidata da Windows, controllata da Windows stesso);
//   - il CN di tutti e due è ESATTAMENTE "Open Source Developer Sergio Tassoni" (maiuscole comprese,
//     un solo CN, virgolette lette bene: "…Tassoni Fake" o un nome con la virgola non passano);
//   - l'emittente del nuovo è Certum (e, come prima, se questo Tasso è di Certum anche il nuovo).
//
// Come già fanno Tasso Zip e Tasso PDF (firmatario.go) e la copia in Programmi (copiaFirmata).
// Per chiunque altro resta la regola di prima (soggetto identico).
func firmaAggDecisione(cur, nw sigFull) string {
	if msg := sigDecision(cur.sigInfo, nw.sigInfo); msg != "" {
		return msg
	}
	if cur.Subject != nw.Subject && !isCertum(nw.Issuer) {
		return "Il nuovo Tasso è firmato con un certificato di un'altra autorità: per sicurezza non lo installo."
	}
	return issuerDecision(cur.Issuer, nw.Issuer)
}

// firmaAggDecisioneRadice (C3B-N1): la regola di firmaAggDecisione, più la radice del computer per il file
// nuovo: "Valid" vale anche con un'autorità aggiunta solo nei certificati dell'utente.
func firmaAggDecisioneRadice(cur, nw sigFull, radiceComputer bool) string {
	if msg := firmaAggDecisione(cur, nw); msg != "" {
		return msg
	}
	if !radiceComputer {
		return msgRadiceUtente
	}
	return ""
}

// msgRadiceUtente (C3B-N1): la firma del file nuovo arriva a un'autorità che non è tra quelle del computer.
const msgRadiceUtente = "La firma del nuovo Tasso non arriva a un'autorità fidata da Windows per tutto il computer: per sicurezza non lo installo. Scarica Tasso a mano dal sito sergiotassoni.github.io/tasso."

// issuerDecision: se il certificato di questo Tasso è di Certum, anche quello del nuovo deve
// esserlo (lo stesso nome con un certificato di un'altra autorità non basta). Se questo Tasso non
// è firmato da Certum non aggiungo niente: decide sigDecision.
func issuerDecision(cur, nw []string) string {
	if !isCertum(cur) || isCertum(nw) {
		return ""
	}
	return "Il nuovo Tasso è firmato con un certificato di un'altra autorità: per sicurezza non lo installo."
}

func isCertum(rdn []string) bool {
	for _, x := range rdn {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(x)), "cn=certum") {
			return true
		}
	}
	return false
}

// sigDecision: la regola, separata per poterla provare.
func sigDecision(cur, nw sigInfo) string {
	if cur.Subject == "" {
		// questo Tasso non è firmato (versione di prova): non c'è una firma da confrontare, e
		// l'impronta da sola non basta (viene dallo stesso sito): niente aggiornamento
		return msgNonFirmato
	}
	if cur.Status != "Valid" {
		// Firmato, ma Windows ora non riesce a verificare la firma (certificati non aggiornati):
		// senza un controllo vero non installo niente.
		return "Windows non riesce a verificare la firma di questo Tasso: per sicurezza non aggiorno da solo. Scarica lo zip a mano: Impostazioni, \"oppure scarica lo zip\"."
	}
	if nw.Status != "Valid" {
		return "Il nuovo Tasso non ha una firma digitale valida: per sicurezza non lo installo."
	}
	if nw.Subject != cur.Subject && !(soggettoDiTasso(cur.Subject) && soggettoDiTasso(nw.Subject)) {
		return "Il nuovo Tasso è firmato da qualcun altro: per sicurezza non lo installo."
	}
	return ""
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// copiaFirmata: questi byte sono un Tasso con una firma valida di Sergio Tassoni, rilasciata da
// Certum (controllata su una copia nuova in Programmi, dove nessun altro programma può cambiarla).
func copiaFirmata(exe []byte) bool {
	p, err := copiaPerVerifica(exe)
	if err != nil {
		return false
	}
	defer os.Remove(p)
	r := runPSArgs(sigCheckScript, map[string]string{"cur": p, "new": p}, 2*time.Minute, nil)
	var res struct {
		New sigConRadice `json:"new"`
	}
	if r.JSON == "" || json.Unmarshal([]byte(r.JSON), &res) != nil {
		return false
	}
	// giro 4: CN esatto; C3B-N1: radice del computer
	return res.New.Status == "Valid" && res.New.MachineRoot && isCertum(res.New.Issuer) && soggettoDiTasso(res.New.Subject)
}

// verificaN: aggiornamento e copia in Programmi possono verificare insieme: un file a testa.
var verificaN atomic.Int64

// cartellaVerifica: fin331-06 (5) dove va la copia per il controllo della firma: Programmi\Tasso\lavoro\verifica
// (cartellaTasso sta sempre dentro Programmi: ci scrivono solo gli amministratori) invece della radice di
// Programmi, dove "un exe nuovo con nome a caso" è un segnale che alcuni antivirus guardano. La cartella
// si crea qui e deve essere vera (non un collegamento o una giunzione), se no si usa la radice come prima.
func cartellaVerifica() string {
	pf := programFilesDir()
	if pf == "" {
		return ""
	}
	base := cartellaTasso()
	if base != "" && (dentroDi(base, pf) || dentroDi(base, cartellaNota(windows.FOLDERID_ProgramFilesX86))) {
		d := filepath.Join(base, "lavoro", "verifica")
		if os.MkdirAll(d, 0o755) == nil {
			vera := true
			for _, x := range []string{base, filepath.Join(base, "lavoro"), d} {
				if fi, err := os.Lstat(x); err != nil || !fi.Mode().IsDir() {
					vera = false
				}
			}
			if vera {
				return d
			}
		}
	}
	return pf
}

// cartelleResteVerifica: dove possono restare copie "tasso-verifica-*.exe" (la nuova e la radice di
// Programmi delle versioni di prima), per la pulizia degli avanzi.
func cartelleResteVerifica() []string {
	var out []string
	if pf := programFilesDir(); pf != "" {
		out = append(out, pf)
	}
	if base := cartellaTasso(); base != "" {
		out = append(out, filepath.Join(base, "lavoro", "verifica"))
	}
	return out
}

// copiaPerVerifica: il nuovo Tasso in un file nuovo di zecca (O_EXCL) in Programmi\Tasso\lavoro\verifica, per la firma.
func copiaPerVerifica(exe []byte) (string, error) {
	pf := cartellaVerifica()
	if pf == "" {
		return "", os.ErrNotExist
	}
	p := filepath.Join(pf, "tasso-verifica-"+strconv.Itoa(os.Getpid())+"-"+strconv.FormatInt(verificaN.Add(1), 10)+".exe")
	_ = os.Remove(p) // resto di un aggiornamento interrotto (in Programmi lo scrive solo un amministratore)
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return "", err
	}
	_, err = f.Write(exe)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		_ = os.Remove(p)
		return "", err
	}
	return p, nil
}

// rimessoMsg: dopo aver rimesso il vecchio Tasso controllo che sia proprio quello di prima (la
// cartella di Tasso può essere scrivibile da altri programmi).
func rimessoMsg(vecchio []byte, msg string) string {
	if b, err := readSelfExe(); len(vecchio) == 0 || err != nil || !bytes.Equal(b, vecchio) {
		// non mi fido del file: lo sblocco, così readSelfExe fallisce e non viene mai copiato in Programmi
		unlockSelfExe()
		return "Aggiornamento non riuscito e il file di Tasso non è più quello di prima: chiudi Tasso e riscarica lo zip da sergiotassoni.github.io/tasso."
	}
	return msg
}

// ---------------- Controllo periodico degli aggiornamenti ----------------

// Tasso resta aperto anche per giorni (icona vicino all'orologio): oltre al controllo
// all'apertura (pagina, 8 s dopo) ricontrollo ogni 12 ore. Mai con "Aggiorna Tasso da solo"
// spento (NoAutoUpdate), mai mentre giochi, durante una pulizia o con Tasso Zip o Tasso PDF
// aperti: in quei casi riprovo tra 30 minuti. Se c'è una versione nuova la pagina mostra il solito
// avviso con i 30 secondi e "Non ora" (autoUpdate), che ricontrolla gioco e programmi aperti.
const (
	controlloAggOgni    = 12 * time.Hour
	controlloAggRiprova = 30 * time.Minute
)

func init() {
	go func() {
		defer guard("selfupdate.go:controllo periodico")
		attesa := controlloAggOgni
		for {
			time.Sleep(attesa)
			attesa = controlloAggOgni
			setMu.Lock()
			noAuto := settings.NoAutoUpdate
			setMu.Unlock()
			controlla, dopo := prossimoControlloAgg(wv == nil || scheduledRun.Load() || !aggiornabileDaSolo() || !elevato(), noAuto,
				giocoAperto(), ecoAltriAperti(), isRunning() || updating.Load())
			if !controlla {
				if dopo > 0 {
					attesa = dopo
				}
				continue
			}
			u := checkUpdate()
			if n, _ := u["newer"].(bool); !n {
				continue
			}
			// come il controllo all'apertura: "silenzioso", così la pagina parte con l'avviso.
			// 3.3.3: il "silenzioso" viaggia dentro la risposta (u.quiet), non con un Eval a parte
			// su UPD_QUIET (variabile "let" della pagina: l'Eval separato poteva non arrivarle o
			// restare acceso per il controllo seguente fatto a mano).
			u["quiet"] = true
			emit("onUpdate", u)
		}
	}()
}

// prossimoControlloAgg: se controllare adesso, o fra quanto riprovare (0 = al giro normale).
// spento: Tasso senza finestra (attività pianificata, --profile...); noAuto: "Aggiorna Tasso da
// solo" spento; gioco, apps, occupato: un gioco, Tasso Zip/PDF aperti, una pulizia o un aggiornamento.
func prossimoControlloAgg(spento, noAuto, gioco, apps, occupato bool) (bool, time.Duration) {
	switch {
	case spento, noAuto:
		return false, 0
	case gioco, apps, occupato:
		return false, controlloAggRiprova
	}
	return true, 0
}
