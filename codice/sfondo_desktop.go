package main

// 3.2: sfondo del desktop abbinato al tema. Mai automatico: Tasso lo propone una volta (finestrella
// in Impostazioni → Aspetto) e lo mette solo col "Sì". Prima salva lo sfondo dell'utente (percorso,
// stile e una copia dell'immagine) per poterlo rimettere con "Rimetti il mio".
//
// Tutto in HKCU: niente che chieda l'amministratore. Gli sfondi 4K li mette l'installatore in
// Programmi\Tasso\sfondi\ (cartella protetta) e Windows li legge direttamente da lì; se non ci sono
// (versione zip, cartella cancellata) la funzione non si mostra. La logica pura è in sfondi/.
//
// Sicurezza: Tasso gira da amministratore, mentre HKCU (cartelle note come AppData) e settings.json
// li può cambiare qualunque programma dell'utente. Le cartelle da cui Tasso accetta di leggere
// un'immagine dell'utente vengono quindi SOLO da profiloVero() (scritto da Windows in HKLM).

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"tasso/sfondi"
)

const (
	spiGetDeskWallpaper = 0x0073
	spiSetDeskWallpaper = 0x0014
	spifUpdateIniFile   = 0x01
	wmSettingChange     = 0x001A
	smtoAbortIfHung     = 0x0002
	maxSfondo           = 64 << 20 // un'immagine più grande non la leggo
	nomeCopiaMio        = "mio-sfondo-prima"
)

var pSendMsgTimeout = user32.NewProc("SendMessageTimeoutW")

// cartellaSfondiProg: Programmi\Tasso\sfondi, solo se Tasso gira da Programmi (cartella che un
// programma senza permessi non può cambiare). "" altrimenti (es. Tasso dallo zip).
func cartellaSfondiProg() string {
	exe := tassoExe()
	if exe == "" {
		return ""
	}
	dir := filepath.Dir(exe)
	if !sfondi.Sotto(dir, programFilesDir()) {
		return ""
	}
	return filepath.Join(dir, "sfondi")
}

// fileSfondoProg: il file 4K dello sfondo installato, "" se non c'è.
func fileSfondoProg(id string) string {
	c, n := cartellaSfondiProg(), sfondi.File(id)
	if c == "" || n == "" {
		return ""
	}
	p := filepath.Join(c, n)
	if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 || fi.Size() > maxSfondo {
		return ""
	}
	return p
}

// cartelleUtente: profilo, AppData\Roaming e AppData\Local\Tasso dell'utente, costruite solo dal
// profilo scritto in HKLM (mai dalle cartelle note di HKCU). "" se il profilo non si sa.
func cartelleUtente() (profilo, roaming, datiTasso string) {
	profilo = profiloVero()
	if !sfondi.RadiceOk(profilo) {
		return "", "", ""
	}
	return profilo, filepath.Join(profilo, "AppData", "Roaming"), filepath.Join(profilo, "AppData", "Local", "Tasso")
}

// cartellaCopie: dove Tasso tiene la copia dello sfondo dell'utente: appDir\sfondi, solo se appDir
// è davvero AppData\Local\Tasso del profilo vero. "" altrimenti (niente copia, solo il percorso).
func cartellaCopie() string {
	_, _, dati := cartelleUtente()
	if dati == "" || appDir == "" || !sfondi.Sotto(appDir, dati) || !sfondi.Sotto(dati, appDir) {
		return ""
	}
	return filepath.Join(appDir, "sfondi")
}

// sfondoAttuale: il percorso dello sfondo di Windows adesso ("" = nessuna immagine).
// ok=false se Windows non ha risposto: allora non si sa, e non va scambiato per "nessuna immagine".
func sfondoAttuale() (string, bool) {
	buf := make([]uint16, 1024)
	r, _, _ := pSysParamInfo.Call(spiGetDeskWallpaper, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])), 0)
	if r == 0 {
		return "", false
	}
	return windows.UTF16ToString(buf), true
}

// impostaSfondo: mette p come sfondo ("" = nessuna immagine) e lo dice alle finestre aperte.
func impostaSfondo(p string) error {
	u, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return err
	}
	if r, _, e := pSysParamInfo.Call(spiSetDeskWallpaper, 0, uintptr(unsafe.Pointer(u)), spifUpdateIniFile); r == 0 {
		if e == nil || e == windows.ERROR_SUCCESS {
			e = errors.New("SystemParametersInfo non riuscito")
		}
		return e
	}
	// L'avviso alle finestre lo mando io, con un tempo massimo per finestra: una finestra bloccata
	// non blocca Tasso.
	area, _ := windows.UTF16PtrFromString("Control Panel\\Desktop")
	var res uintptr
	_, _, _ = pSendMsgTimeout.Call(0xFFFF, wmSettingChange, spiSetDeskWallpaper, uintptr(unsafe.Pointer(area)), smtoAbortIfHung, 2000, uintptr(unsafe.Pointer(&res)))
	return nil
}

// stileSfondo: WallpaperStyle e TileWallpaper di HKCU\Control Panel\Desktop, con "c'era o no".
type stileSfondo struct {
	Stile, Tile   string
	StileC, TileC bool
}

func leggiStile() stileSfondo {
	var s stileSfondo
	k, err := registry.OpenKey(registry.CURRENT_USER, `Control Panel\Desktop`, registry.QUERY_VALUE)
	if err != nil {
		return s
	}
	defer k.Close()
	if v, _, err := k.GetStringValue("WallpaperStyle"); err == nil {
		s.Stile, s.StileC = v, true
	}
	if v, _, err := k.GetStringValue("TileWallpaper"); err == nil {
		s.Tile, s.TileC = v, true
	}
	return s
}

// scriviStile: rimette i valori com'erano (un valore che non c'era si cancella).
func scriviStile(s stileSfondo) {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Control Panel\Desktop`, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	metti := func(nome, v string, c bool) {
		if c {
			_ = k.SetStringValue(nome, v)
		} else {
			_ = k.DeleteValue(nome)
		}
	}
	metti("WallpaperStyle", s.Stile, s.StileC)
	metti("TileWallpaper", s.Tile, s.TileC)
}

// cambiaSfondo: mette stile e immagine insieme; se Windows rifiuta l'immagine, lo stile torna com'era.
func cambiaSfondo(p string, stile stileSfondo) error {
	prima := leggiStile()
	scriviStile(stile)
	if err := impostaSfondo(p); err != nil {
		scriviStile(prima)
		return err
	}
	return nil
}

// radiciSfondo: le cartelle da cui Tasso accetta di leggere un'immagine dell'utente: il suo
// profilo (con dentro AppData) e gli sfondi di Windows. Tutte da HKLM/Windows, mai da HKCU.
func radiciSfondo() []string {
	var r []string
	if profilo, _, _ := cartelleUtente(); profilo != "" {
		r = append(r, profilo)
	}
	if w := winDir(); w != "" {
		r = append(r, filepath.Join(w, "Web"))
	}
	return r
}

// leggiImmagineUtente: legge un'immagine solo se, seguiti collegamenti e giunzioni, il file vero
// sta in una delle radiciSfondo (così settings.json o un collegamento non fanno leggere a Tasso
// file di altri).
func leggiImmagineUtente(p string) ([]byte, error) { return leggiImmagineUtenteMax(p, maxSfondo) }

// leggiImmagineUtenteMax (G6-16): come leggiImmagineUtente, ma legge al massimo max byte (per la sola
// prova "è un'immagine?" bastano i primi 16).
func leggiImmagineUtenteMax(p string, max int64) ([]byte, error) {
	if !sfondi.Locale(p) {
		return nil, errors.New("percorso non locale")
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 || fi.Size() > maxSfondo {
		return nil, errors.New("non è un'immagine usabile")
	}
	vero := percorsoFinale(windows.Handle(f.Fd()))
	ok := false
	for _, r := range radiciSfondo() {
		if sfondi.Sotto(vero, r) {
			ok = true
			break
		}
	}
	if !ok {
		return nil, errors.New("fuori dalle cartelle permesse")
	}
	return io.ReadAll(io.LimitReader(f, max))
}

// usabileSfondo: per "Rimetti il mio", il file c'è, si legge in sicurezza ed è un'immagine.
// G6-16: per la prova bastano i primi 16 byte (prima si leggeva tutto il file, fino a 64 MB).
func usabileSfondo(p string) bool {
	b, err := leggiImmagineUtenteMax(p, 16)
	return err == nil && sfondi.EstensioneDa(b) != ""
}

// tipoSfondoAttuale (G6-1): che sfondo ha Windows adesso: "immagine", "colore", "presentazione" o
// "spotlight" (BackgroundType in HKCU\...\Explorer\Wallpapers: 0, 1, 2, 3). "" se non si sa.
func tipoSfondoAttuale() string {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Explorer\Wallpapers`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("BackgroundType")
	if err != nil {
		return ""
	}
	// 3.3.5: immagini diverse per ogni schermo: "Rimetti il mio" ne rimette una sola, e va detto prima
	if d, err := registry.OpenKey(registry.CURRENT_USER, `Control Panel\Desktop`, registry.QUERY_VALUE); err == nil {
		defer d.Close()
		if n, _, err := d.GetIntegerValue("TranscodedImageCount"); err == nil && n > 1 && v == 0 {
			return "piu-schermi"
		}
	}
	return tipoSfondoDa(v)
}

// tipoSfondoDa (pura): il nome del tipo di sfondo dal valore di BackgroundType.
func tipoSfondoDa(v uint64) string {
	switch v {
	case 0:
		return "immagine"
	case 1:
		return "colore"
	case 2:
		return "presentazione"
	case 3:
		return "spotlight"
	}
	return ""
}

// sfondoSoloImmagine (G6-1): "Rimetti il mio" rimette solo un'immagine (o il colore): una
// presentazione o Windows Spotlight si rimettono da Impostazioni di Windows.
func sfondoSoloImmagine(tipo string) bool {
	return tipo == "presentazione" || tipo == "spotlight" || tipo == "piu-schermi"
}

// preparaCartella: crea la cartella delle copie senza passare da collegamenti.
func preparaCartella(c string) error {
	if c == "" {
		return errors.New("cartella dati sconosciuta")
	}
	if err := controllaPercorsoApp(c); err != nil {
		return err
	}
	if err := creaCartellaApp(c); err != nil { // dalla radice di appDir: una giunzione non si segue
		return err
	}
	return controllaPercorsoApp(c)
}

// scriviCopia: scrive su un file nuovo e poi lo rinomina (un collegamento o un hard link messo
// al posto del file finale viene sostituito, non seguito).
func scriviCopia(dir, nome string, b []byte) error {
	// il file a parte si crea dalla radice di appDir (creaNuovoApp, file_sicuro.go): mai fuori
	tmp := filepath.Join(dir, ".sfondo-"+strconv.FormatInt(time.Now().UnixNano(), 36)+".tmp")
	f, err := creaNuovoApp(tmp, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = rinominaApp(tmp, filepath.Join(dir, nome))
	}
	if err != nil {
		_ = togliFileApp(tmp)
	}
	return err
}

// togliCopie: via le copie vecchie dello sfondo dell'utente (tutte le estensioni).
func togliCopie(dir string) {
	for _, e := range sfondi.EstensioniCopia() {
		_ = togliFileApp(filepath.Join(dir, nomeCopiaMio+e))
	}
}

// cartelleSfondiTasso: dove stanno gli sfondi messi da Tasso (Programmi e, per le prove della 3.2,
// la vecchia copia nella cartella dati).
func cartelleSfondiTasso() []string {
	r := []string{cartellaSfondiProg()}
	if appDir != "" {
		r = append(r, filepath.Join(appDir, "sfondi"))
	}
	return r
}

// salvaSfondoMio: tiene da parte lo sfondo dell'utente (se quello attuale non è già di Tasso).
func salvaSfondoMio() {
	attuale, ok := sfondoAttuale()
	if !ok {
		// Non so che sfondo c'è: non registro "nessuna immagine" e non propongo "Rimetti il mio".
		// Se però sul desktop c'è già uno sfondo di Tasso (Oro e poi Argento), quello salvato prima
		// è ancora lo sfondo dell'utente: lo tengo, se no "Rimetti il mio" non avrebbe più niente.
		updateSettings(func(s *Settings) {
			if !(s.SfondoMioOk && s.SfondoTasso != "") {
				s.SfondoMioOk = false
			}
		})
		return
	}
	if !sfondi.DaSalvare(attuale, cartelleSfondiTasso()...) {
		return
	}
	stile := leggiStile()
	// Copia dell'immagine com'è sul desktop (TranscodedWallpaper), nel caso l'originale sparisca.
	if dir := cartellaCopie(); dir != "" && preparaCartella(dir) == nil {
		togliCopie(dir) // una copia vecchia non deve passare per quella dello sfondo di adesso
		if _, roaming, _ := cartelleUtente(); attuale != "" && roaming != "" {
			if b, err := leggiImmagineUtente(filepath.Join(roaming, `Microsoft\Windows\Themes\TranscodedWallpaper`)); err == nil {
				if est := sfondi.EstensioneDa(b); est != "" {
					_ = scriviCopia(dir, nomeCopiaMio+est, b)
				}
			}
		}
	}
	tipo := tipoSfondoAttuale() // G6-1: presentazione e Spotlight vanno rimessi da Impostazioni
	updateSettings(func(s *Settings) {
		s.SfondoMio, s.SfondoMioOk, s.SfondoMioTipo = attuale, true, tipo
		s.SfondoMioStile, s.SfondoMioTile, s.SfondoMioStileC, s.SfondoMioTileC = stile.Stile, stile.Tile, stile.StileC, stile.TileC
	})
}

// sfondoMetti: mette lo sfondo di Tasso, direttamente dalla cartella protetta in Programmi.
// "ok", "manca" (sfondo non installato) o "errore".
func sfondoMetti(id string) string {
	if altroUtenteOtt() { // G6-10: Tasso aperto con un altro amministratore: lo sfondo non è il suo
		return "errore"
	}
	src := fileSfondoProg(id)
	if src == "" {
		return "manca"
	}
	salvaSfondoMio()
	// Riempi: l'immagine copre tutto lo schermo senza deformarsi.
	if cambiaSfondo(src, stileSfondo{Stile: "10", Tile: "0", StileC: true, TileC: true}) != nil {
		return "errore"
	}
	updateSettings(func(s *Settings) { s.SfondoTasso = id })
	return "ok"
}

// copiaMia: la copia dello sfondo dell'utente tenuta da Tasso ("" se non c'è).
func copiaMia() string {
	dir := cartellaCopie()
	if dir == "" {
		return ""
	}
	for _, e := range sfondi.EstensioniCopia() {
		p := filepath.Join(dir, nomeCopiaMio+e)
		if fi, err := os.Lstat(p); err == nil && fi.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

// sfondoRimetti: rimette lo sfondo dell'utente salvato. "ok", "niente" (niente di salvato o di
// sicuro da rimettere) o "errore".
func sfondoRimetti() string {
	if altroUtenteOtt() { // G6-10
		return "errore"
	}
	setMu.Lock()
	salvato, ok, tipo := settings.SfondoMio, settings.SfondoMioOk, settings.SfondoMioTipo
	stile := stileSfondo{Stile: settings.SfondoMioStile, Tile: settings.SfondoMioTile, StileC: settings.SfondoMioStileC, TileC: settings.SfondoMioTileC}
	setMu.Unlock()
	if !ok {
		return "niente"
	}
	p, ok := sfondi.Ripristino(salvato, copiaMia(), usabileSfondo)
	if !ok {
		return "niente"
	}
	if cambiaSfondo(p, stile) != nil {
		return "errore"
	}
	updateSettings(func(s *Settings) { s.SfondoTasso = "" })
	if sfondoSoloImmagine(tipo) {
		// G6-1: prima c'era una presentazione o Windows Spotlight: ho rimesso l'immagine di quel momento;
		// la presentazione (o Spotlight) la riaccendi tu da Impostazioni, che ti apro.
		openURL("ms-settings:personalization-background")
	}
	return "ok"
}

// sfondoMessoOra: lo sfondo di Tasso che Windows mostra davvero adesso ("" se l'utente l'ha
// cambiato da Windows, o se non lo so).
func sfondoMessoOra(registrato string) string {
	if registrato == "" {
		return ""
	}
	attuale, ok := sfondoAttuale()
	if !ok {
		return ""
	}
	return sfondi.Messo(registrato, attuale, cartelleSfondiTasso()...)
}

// sfondoInfo: per l'interfaccia. ok=false: la funzione non c'è su questo PC (si nasconde).
func sfondoInfo(tema string, ufficio bool) map[string]interface{} {
	id := sfondi.PerTema(tema, ufficio)
	setMu.Lock()
	registrato, mai, chiesti, mio := settings.SfondoTasso, settings.SfondoNoChiedere, append([]string(nil), settings.SfondoChiesti...), settings.SfondoMioOk
	setMu.Unlock()
	messo := sfondoMessoOra(registrato)
	ok := false
	for _, x := range sfondi.Tutti() {
		if fileSfondoProg(x) != "" {
			ok = true
			break
		}
	}
	if id != "" && fileSfondoProg(id) == "" {
		id = ""
	}
	if altroUtenteOtt() { // G6-10: con un altro amministratore lo sfondo abbinato si nasconde
		ok = false
	}
	setMu.Lock()
	mioTipo := settings.SfondoMioTipo
	setMu.Unlock()
	if !mio || mioTipo == "" {
		mioTipo = tipoSfondoAttuale() // non ancora salvato: quello che verrebbe salvato adesso
	}
	// "soloImmagine" (G6-1, per la pagina, lotto M): avvisare PRIMA che "Rimetti il mio" rimetterà solo
	// l'immagine di adesso (presentazione e Spotlight si riaccendono da Impostazioni).
	m := map[string]interface{}{"ok": ok, "id": id, "messo": messo, "mio": mio, "soloImmagine": sfondoSoloImmagine(mioTipo), "tipo": mioTipo,
		"chiedi": ok && sfondi.DaChiedere(id, messo, mai, chiesti)}
	if id != "" {
		m["mini"] = sfondi.MiniDataURL(id)
	}
	return m
}

// sfondoMai: la casella "Non chiedermelo più" (salvata subito, così vale anche chiudendo con Esc).
func sfondoMai(on bool) string {
	var prima bool
	if !updateSettings(func(s *Settings) { prima, s.SfondoNoChiedere = s.SfondoNoChiedere, on }) {
		rimettiInMemoria(func(s *Settings) { s.SfondoNoChiedere = prima })
		return trGo(msgSalvaImpossibile)
	}
	return "ok"
}

// sfondoRisposta: la risposta alla finestrella. Ricorda "Non chiedermelo più", con il sì mette lo
// sfondo e segna lo sfondo come già proposto (un sì non riuscito non conta: si potrà richiedere).
func sfondoRisposta(id string, si, maiPiu bool) string {
	if !sfondi.Valido(id) {
		return "errore"
	}
	r := "ok"
	if si {
		r = sfondoMetti(id)
	}
	updateSettings(func(s *Settings) {
		if maiPiu {
			s.SfondoNoChiedere = true
		}
		if r != "ok" {
			return
		}
		for _, c := range s.SfondoChiesti {
			if c == id {
				return
			}
		}
		s.SfondoChiesti = append(s.SfondoChiesti, id)
	})
	return r
}
