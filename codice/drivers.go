package main

// Driver di tutto il PC: Tasso elenca ogni periferica (audio, mouse, tastiera, scheda video AMD,
// NVIDIA o Intel, rete, Bluetooth, USB, dischi, webcam, monitor...) con la versione del driver,
// cerca gli aggiornamenti su Windows Update (driver certificati da Microsoft) e li installa.
// Per le cose che Windows Update non ha (driver video più nuovi, programmi di mouse e cuffie da
// gaming) apre la pagina ufficiale del produttore. Mai siti di "driver gratis" o pacchetti strani.

import (
	"regexp"
	"strings"
	"time"
	"unsafe"

	"tasso/perif"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	wuIDRe    = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	devInstRe = regexp.MustCompile(`^[A-Za-z0-9\\&_.{}#\- ]{3,300}$`)
)

// Pagine ufficiali dei produttori (solo queste: niente link presi da fuori).
var vendorPages = map[string][2]string{
	"nvidia":      {"NVIDIA App (driver GeForce)", "https://www.nvidia.com/it-it/software/nvidia-app/"},
	"nvidia_drv":  {"Driver NVIDIA (ricerca manuale)", "https://www.nvidia.com/it-it/drivers/"},
	"amd":         {"AMD Software: Adrenalin (driver Radeon e chipset Ryzen)", "https://www.amd.com/it/support/download/drivers.html"},
	"intel":       {"Intel Driver & Support Assistant", "https://www.intel.it/content/www/it/it/support/detect.html"},
	"logitech":    {"Logitech G HUB", "https://www.logitechg.com/it-it/innovation/g-hub.html"},
	"logi_opt":    {"Logi Options+", "https://www.logitech.com/it-it/software/logi-options-plus.html"},
	"razer":       {"Razer Synapse", "https://www.razer.com/synapse-4"},
	"corsair":     {"Corsair iCUE", "https://www.corsair.com/it/it/s/downloads"},
	"steelseries": {"SteelSeries GG", "https://steelseries.com/gg"},
	"hyperx":      {"HyperX NGENUITY", "https://hyperx.com/pages/ngenuity"},
	"roccat":      {"Turtle Beach / ROCCAT Swarm", "https://www.turtlebeach.com/pages/swarm-ii"},
	"asus":        {"Assistenza ASUS (driver della scheda madre e audio)", "https://www.asus.com/it/support/download-center/"},
	"msi":         {"Assistenza MSI (driver della scheda madre e audio)", "https://it.msi.com/support/download"},
	"gigabyte":    {"Assistenza GIGABYTE (driver della scheda madre e audio)", "https://www.gigabyte.com/it/Support"},
	"asrock":      {"Assistenza ASRock (driver della scheda madre e audio)", "https://www.asrock.com/support/index.it.asp"},
	"lenovo":      {"Lenovo Vantage / assistenza Lenovo", "https://pcsupport.lenovo.com/it/it"},
	"hp":          {"HP Support Assistant", "https://support.hp.com/it-it/drivers"},
	"dell":        {"Dell SupportAssist", "https://www.dell.com/support/home/it-it"},
	"acer":        {"Assistenza Acer (driver)", "https://www.acer.com/it-it/support/drivers-and-manuals"},
	"realtek":     {"Realtek (meglio dal sito della scheda madre o del PC)", "https://www.realtek.com/Download/List?cate_id=593"},
	"elgato":      {"Elgato (Stream Deck, Wave, Capture)", "https://www.elgato.com/it/it/s/downloads"},
	"focusrite":   {"Focusrite (schede audio)", "https://downloads.focusrite.com/"},
	"xbox":        {"Accessori Xbox (app ufficiale)", "https://apps.microsoft.com/detail/9nblggh30xj3"},
	"sony":        {"Controller PlayStation su PC (DualSense)", "https://www.playstation.com/it-it/support/hardware/pair-dualsense-controller-bluetooth/"},
}

// sitiInLingua (3.2): l'inizio degli indirizzi di vendorPages (e del pannello della scheda video) in
// it, en, es, fr, de. I siti dei produttori si aprono nella lingua di Tasso, come la guida Microsoft
// (B25); gli indirizzi senza lingua (Razer, SteelSeries…) restano uguali.
var sitiInLingua = [][5]string{
	{"https://store.epicgames.com/it/", "https://store.epicgames.com/en-US/", "https://store.epicgames.com/es-ES/", "https://store.epicgames.com/fr/", "https://store.epicgames.com/de/"}, // fin331-04: giochi gratis di Epic (isola)
	{"https://www.nvidia.com/it-it/", "https://www.nvidia.com/en-us/", "https://www.nvidia.com/es-es/", "https://www.nvidia.com/fr-fr/", "https://www.nvidia.com/de-de/"},
	{"https://www.amd.com/it/", "https://www.amd.com/en/", "https://www.amd.com/es/", "https://www.amd.com/fr/", "https://www.amd.com/de/"},
	{"https://www.intel.it/content/www/it/it/", "https://www.intel.com/content/www/us/en/", "https://www.intel.es/content/www/es/es/", "https://www.intel.fr/content/www/fr/fr/", "https://www.intel.de/content/www/de/de/"},
	{"https://www.logitechg.com/it-it/", "https://www.logitechg.com/en-us/", "https://www.logitechg.com/es-es/", "https://www.logitechg.com/fr-fr/", "https://www.logitechg.com/de-de/"},
	{"https://www.logitech.com/it-it/", "https://www.logitech.com/en-us/", "https://www.logitech.com/es-es/", "https://www.logitech.com/fr-fr/", "https://www.logitech.com/de-de/"},
	{"https://www.corsair.com/it/it/", "https://www.corsair.com/us/en/", "https://www.corsair.com/es/es/", "https://www.corsair.com/fr/fr/", "https://www.corsair.com/de/de/"},
	{"https://www.asus.com/it/", "https://www.asus.com/", "https://www.asus.com/es/", "https://www.asus.com/fr/", "https://www.asus.com/de/"},
	{"https://it.msi.com/", "https://www.msi.com/", "https://es.msi.com/", "https://fr.msi.com/", "https://de.msi.com/"},
	{"https://www.gigabyte.com/it/", "https://www.gigabyte.com/", "https://www.gigabyte.com/es/", "https://www.gigabyte.com/fr/", "https://www.gigabyte.com/de/"},
	{"https://www.asrock.com/support/index.it.asp", "https://www.asrock.com/support/index.asp", "https://www.asrock.com/support/index.es.asp", "https://www.asrock.com/support/index.fr.asp", "https://www.asrock.com/support/index.de.asp"},
	{"https://pcsupport.lenovo.com/it/it", "https://pcsupport.lenovo.com/us/en", "https://pcsupport.lenovo.com/es/es", "https://pcsupport.lenovo.com/fr/fr", "https://pcsupport.lenovo.com/de/de"},
	{"https://support.hp.com/it-it/", "https://support.hp.com/us-en/", "https://support.hp.com/es-es/", "https://support.hp.com/fr-fr/", "https://support.hp.com/de-de/"},
	{"https://www.dell.com/support/home/it-it", "https://www.dell.com/support/home/en-us", "https://www.dell.com/support/home/es-es", "https://www.dell.com/support/home/fr-fr", "https://www.dell.com/support/home/de-de"},
	{"https://www.acer.com/it-it/", "https://www.acer.com/us-en/", "https://www.acer.com/es-es/", "https://www.acer.com/fr-fr/", "https://www.acer.com/de-de/"},
	{"https://www.elgato.com/it/it/", "https://www.elgato.com/us/en/", "https://www.elgato.com/es/es/", "https://www.elgato.com/fr/fr/", "https://www.elgato.com/de/de/"},
	{"https://www.playstation.com/it-it/", "https://www.playstation.com/en-us/", "https://www.playstation.com/es-es/", "https://www.playstation.com/fr-fr/", "https://www.playstation.com/de-de/"},
}

const sitiIntelIt = "https://www.intel.it/content/www/it/it/"

// sitoInLingua: l'indirizzo nella lingua di Tasso.
func sitoInLingua(u string) string { return sitoInLinguaL(u, curLang()) }

func sitoInLinguaL(u, l string) string {
	i, ok := map[string]int{"it": 0, "en": 1, "es": 2, "fr": 3, "de": 4}[l]
	if !ok {
		i = 1 // le altre lingue: inglese, come il resto di Tasso
	}
	// V1 (3.3.3): le pagine Intel di "Una periferica non va" (perif) sono scritte in inglese: le porto
	// all'inizio italiano, così anche loro si aprono nella lingua di Tasso
	if p := "https://www.intel.com/content/www/us/en/"; strings.HasPrefix(u, p) {
		u = sitiIntelIt + u[len(p):]
	}
	for _, s := range sitiInLingua {
		if strings.HasPrefix(u, s[0]) {
			return s[i] + u[len(s[0]):]
		}
	}
	return u
}

func driversScan() {
	r := runPS(driversScanScript, 4*time.Minute, func(m string) { emit("onDriversProgress", m) })
	res, _ := decodeJSON(r.JSON).(map[string]interface{})
	if res == nil {
		res = map[string]interface{}{"ok": false, "error": "Non sono riuscito a leggere le periferiche."}
	}
	res["auto"] = driversAutoState()
	res["pages"] = vendorPages
	emit("onDrivers", res)
}

func driversCheck() {
	r := runPS(driversCheckScript, 10*time.Minute, func(m string) { emit("onDriversProgress", m) })
	res, _ := decodeJSON(r.JSON).(map[string]interface{})
	if res == nil {
		res = map[string]interface{}{"ok": false, "error": "Windows Update non ha risposto. Riprova tra poco (o usa Risolvi un problema → Windows Update bloccato)."}
	}
	emit("onDriversUpdates", res)
}

func driversInstall(ids []string) {
	var ok []string
	all := false
	for _, id := range ids {
		if id == "*" {
			all = true
		} else if wuIDRe.MatchString(id) {
			ok = append(ok, id)
		}
	}
	var msgs []string
	reboot := false
	if all || len(ok) > 0 {
		fine := func(m string) {
			// 3.3.5: "rifiuto": non è partito niente, la pagina tiene l'elenco con le spunte
			emit("onDriversDone", map[string]interface{}{"msgs": []string{m}, "reboot": false, "rifiuto": true})
		}
		// P23: sul PC dell'ufficio (dominio, WSUS, Intune) i driver li decide l'assistenza: Tasso non li
		// prende da Microsoft Update scavalcando le sue regole. L'elenco resta da guardare.
		if pcGestito() {
			fine("I driver di questo PC li gestisce l'ufficio: chiedi all'assistenza.")
			return
		}
		// C1B-2: come per la scheda video, il posto delle pulizie (nessuna pulizia programmata nel mezzo),
		// niente a batteria (un firmware interrotto può rovinare il PC) e niente con un gioco aperto
		// (un driver di rete o audio stacca la connessione o il suono).
		if !claimRun() {
			fine("Sta girando una pulizia o un aggiornamento di Tasso: aspetta che finisca.")
			return
		}
		defer releaseRun()
		if b := gdBlocker(onBattery(), safeName(runningGame()), false, false); b != "" {
			fine(b)
			return
		}
		// Prima un punto di ripristino (come per i driver della scheda video): un driver di rete o audio
		// sbagliato può lasciare il PC senza internet o senza suono. Senza, non installo.
		emit("onDriversProgress", "Creo il punto di ripristino…")
		rp, nota := gdRestorePointNota("di Windows Update") // "Tasso - prima del driver di Windows Update"
		if nota != "" {                                     // Protezione sistema accesa da Tasso: lo dico (nell'avanzamento e alla fine)
			msgs = append(msgs, strings.TrimSpace(nota))
			emit("onDriversProgress", strings.TrimSpace(nota))
		}
		if rp == "none" {
			emit("onDriversDone", map[string]interface{}{"msgs": []string{"Non sono riuscito a creare un punto di ripristino: per sicurezza non installo i driver adesso. Controlla che \"Protezione sistema\" sia attiva (Pannello di controllo > Sistema > Protezione sistema) e riprova."}, "reboot": false, "rifiuto": true})
			return
		}
		r, detto := runPSDetto(driversInstallScript, map[string]interface{}{"all": all, "ids": ok}, 120*time.Minute, func(m string) {
			msgs = append(msgs, m)
			emit("onDriversProgress", m)
		})
		if !detto { // PowerShell si è fermato prima della fine: non è "Fatto.", l'elenco resta
			m := msgFermatoZitto
			if n := len(msgs); n > 0 {
				m = msgs[n-1] // il motivo
			}
			fine(m)
			return
		}
		reboot = r.Reboot
	} else {
		msgs = append(msgs, "Niente da installare.")
	}
	emit("onDriversDone", map[string]interface{}{"msgs": msgs, "reboot": reboot})
}

// driverFix: riavvia una periferica che dà problemi e fa ricercare i driver a Windows.
func driverFix(id string) {
	if id != "" && !devInstRe.MatchString(id) {
		emit("onDriversDone", map[string]interface{}{"msgs": []string{"Periferica non valida."}})
		return
	}
	var msgs []string
	runPSDetto(driverFixScript, map[string]interface{}{"id": id}, 5*time.Minute, func(m string) { msgs = append(msgs, m) })
	emit("onDriversDone", map[string]interface{}{"msgs": msgs, "rescan": true})
}

func openVendorPage(id string) string {
	if p, ok := vendorPages[id]; ok {
		openURL(sitoInLingua(p[1]))
		return "ok"
	}
	return "no"
}

const (
	drvSearchKey = `SOFTWARE\Microsoft\Windows\CurrentVersion\DriverSearching`
	drvPolicyKey = `SOFTWARE\Policies\Microsoft\Windows\WindowsUpdate`
	drvMetaKey   = `SOFTWARE\Microsoft\Windows\CurrentVersion\Device Metadata`
	// Intune (MDM, anche senza dominio) scrive la regola dei driver qui, non in SOFTWARE\Policies
	drvMDMKey = `SOFTWARE\Microsoft\PolicyManager\current\device\Update`
)

// drvRegolaMDM: chi gestisce il PC con Intune ha escluso i driver da Windows Update.
func drvRegolaMDM() bool {
	v, ok := regDword(registry.LOCAL_MACHINE, drvMDMKey, "ExcludeWUDriversInQualityUpdate")
	return ok && v == 1
}

// driversAutoState: Windows scarica da solo driver e icone delle periferiche?
func driversAutoState() bool {
	so, ok := regDword(registry.LOCAL_MACHINE, drvSearchKey, "SearchOrderConfig")
	if ok && so == 0 {
		return false
	}
	if ex, ok := regDword(registry.LOCAL_MACHINE, drvPolicyKey, "ExcludeWUDriversInQualityUpdate"); ok && ex == 1 {
		return false
	}
	if drvRegolaMDM() {
		return false
	}
	return true
}

// drvSegnoTasso: in HKLM\SOFTWARE\Tasso (scrivono solo gli amministratori) il segno che la regola
// ExcludeWUDriversInQualityUpdate l'ha scritta Tasso. Senza il segno la regola è dell'azienda (criterio
// di gruppo): Tasso non la cancella (tornerebbe dopo 90 minuti e la scritta sarebbe falsa).
const drvSegnoTasso = "RegolaDriverTasso"

func drvRegolaDiTasso() bool {
	v, ok := regDword(registry.LOCAL_MACHINE, `SOFTWARE\Tasso`, drvSegnoTasso)
	return ok && v == 1
}

// setDriversAuto accende o spegne il download automatico dei driver di Windows (è un'impostazione
// di Windows, resta anche dopo il riavvio).
func setDriversAuto(on bool) string {
	ex, haRegola := regDword(registry.LOCAL_MACHINE, drvPolicyKey, "ExcludeWUDriversInQualityUpdate")
	// La regola senza il segno di Tasso è "dell'azienda" solo su un PC gestito: su un PC di casa l'ha
	// messa una versione di Tasso di prima della 3.3 (che non scriveva il segno), e si può togliere.
	regolaAzienda := haRegola && ex == 1 && !drvRegolaDiTasso() && pcGestito()
	if on && (regolaAzienda || drvRegolaMDM()) {
		return "Lo ha deciso chi gestisce il PC (criterio dell'azienda): Tasso non lo cambia."
	}
	v := uint32(0)
	if on {
		v = 1
	} else {
		// V1 (3.3.3): prima di spegnere salvo com'erano i due valori di Windows, così "Togli Tasso" li
		// rimette come li aveva l'utente (e non ai valori di base di Windows).
		salvaDriverPrima()
	}
	if err := setDword(registry.LOCAL_MACHINE, drvSearchKey, "SearchOrderConfig", v); err != nil {
		return "Windows non mi ha lasciato cambiare questa impostazione."
	}
	_ = setDword(registry.LOCAL_MACHINE, drvMetaKey, "PreventDeviceMetadataFromNetwork", 1-v)
	// G2-N8: la traccia in settings.json che il blocco dei driver l'ha messo il tasto di Tasso (solo
	// allora "Togli Tasso" può adottare una regola senza segno, vedi adottaRegolaDriver32).
	updateSettings(func(s *Settings) { s.DriverAutoDaTasso = !on })
	if on {
		// riacceso a mano: vale la scelta di adesso, il "com'era" salvato non serve più
		dimenticaDriverPrima()
		if haRegola && ex == 1 && !drvRegolaDiTasso() && !pcGestito() {
			// regola scritta dalla 3.2 (senza segno) su un PC di casa: è di Tasso, la segno e la tolgo
			_ = setDword(registry.LOCAL_MACHINE, `SOFTWARE\Tasso`, drvSegnoTasso, 1)
		}
		togliRegolaDriverTasso()
	} else if !haRegola || ex != 1 {
		// Senza questa regola Windows Update continuerebbe a mandare driver insieme agli aggiornamenti.
		if setDword(registry.LOCAL_MACHINE, drvPolicyKey, "ExcludeWUDriversInQualityUpdate", 1) == nil {
			_ = setDword(registry.LOCAL_MACHINE, `SOFTWARE\Tasso`, drvSegnoTasso, 1)
		}
	}
	return "ok"
}

// pcGestito: il PC è in un dominio, oppure Windows Update ha criteri dell'azienda (server WSUS,
// rinvii di Windows Update for Business, regola dei driver messa da Intune).
func pcGestito() bool {
	if drvRegolaMDM() {
		return true
	}
	var nome *uint16
	var tipo uint32
	if windows.NetGetJoinInformation(nil, &nome, &tipo) == nil {
		if nome != nil {
			windows.NetApiBufferFree((*byte)(unsafe.Pointer(nome)))
		}
		if tipo == windows.NetSetupDomainName {
			return true
		}
	}
	if v, ok := regDword(registry.LOCAL_MACHINE, drvPolicyKey+`\AU`, "UseWUServer"); ok && v == 1 {
		return true
	}
	for _, n := range []string{"DeferQualityUpdates", "DeferFeatureUpdates", "SetDisablePauseUXAccess"} {
		if _, ok := regDword(registry.LOCAL_MACHINE, drvPolicyKey, n); ok {
			return true
		}
	}
	return false
}

// togliRegolaDriverTasso: toglie la regola dei driver solo se l'ha scritta Tasso (anche da "Togli
// Tasso dal PC": prima restava per sempre dopo la disinstallazione).
// S10 (3.3.3): false = Windows non ha lasciato rimettere la ricerca dei driver (né com'era né come di base).
func togliRegolaDriverTasso() bool {
	// V1 (3.3.3): se Tasso ha salvato com'erano SearchOrderConfig e PreventDeviceMetadataFromNetwork,
	// tornano quelli (anche se la regola dei criteri non è di Tasso: questi due li ha scritti Tasso).
	cera, rimessi := rimettiDriverPrima()
	if !drvRegolaDiTasso() {
		return rimessi || !cera
	}
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, drvPolicyKey, registry.SET_VALUE); err == nil {
		_ = k.DeleteValue("ExcludeWUDriversInQualityUpdate")
		k.Close()
	}
	// anche gli altri due valori del tasto tornano come di base in Windows (cerca i driver, scarica le
	// icone), se non c'era il "com'era" salvato (Tasso di prima della 3.3.3) o se Windows non l'ha
	// accettato (S10)
	ok := true
	if !rimessi {
		ok = setDword(registry.LOCAL_MACHINE, drvSearchKey, "SearchOrderConfig", 1) == nil
		if k, err := registry.OpenKey(registry.LOCAL_MACHINE, drvMetaKey, registry.SET_VALUE); err == nil {
			if err := k.DeleteValue("PreventDeviceMetadataFromNetwork"); err != nil && err != registry.ErrNotExist {
				ok = false
			}
			k.Close()
		} else if err != registry.ErrNotExist {
			ok = false
		}
	}
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Tasso`, registry.SET_VALUE); err == nil {
		_ = k.DeleteValue(drvSegnoTasso)
		k.Close()
	}
	return ok
}

// adottaRegolaDriver32: "Togli Tasso" su un PC aggiornato dalla 3.2, che scriveva la regola senza il
// segno. Solo su un PC non gestito, con SearchOrderConfig=0 e con la traccia DriverAutoDaTasso (G2-N8):
// allora la regola è di Tasso e si toglie come le altre.
func adottaRegolaDriver32() {
	if drvRegolaDiTasso() || pcGestito() {
		return
	}
	// G2-N8: SearchOrderConfig=0 lo scrivono anche Windows ("Impostazioni installazione dispositivi → No")
	// e altri programmi: si adotta solo se settings.json dice che il blocco l'ha messo il tasto di Tasso.
	setMu.Lock()
	daTasso := settings.DriverAutoDaTasso
	setMu.Unlock()
	if !daTasso {
		return
	}
	ex, ok := regDword(registry.LOCAL_MACHINE, drvPolicyKey, "ExcludeWUDriversInQualityUpdate")
	so, ok2 := regDword(registry.LOCAL_MACHINE, drvSearchKey, "SearchOrderConfig")
	if ok && ex == 1 && ok2 && so == 0 {
		_ = setDword(registry.LOCAL_MACHINE, `SOFTWARE\Tasso`, drvSegnoTasso, 1)
	}
}

const driversScanScript = `
Say 'Leggo tutte le periferiche e i loro driver...'
$ent = @{}
foreach ($e in @(Get-CimInstance Win32_PnPEntity -ErrorAction SilentlyContinue)) { if ($e.PNPDeviceID) { $ent[$e.PNPDeviceID] = $e } }
$catOf = @{ MEDIA = 'Audio'; AUDIOENDPOINT = 'Audio'; MOUSE = 'Mouse'; KEYBOARD = 'Tastiera'; DISPLAY = 'Scheda video'; NET = 'Rete e Wi-Fi';
  BLUETOOTH = 'Bluetooth'; USB = 'USB'; HIDCLASS = 'Controller e periferiche USB'; DISKDRIVE = 'Dischi'; SCSIADAPTER = 'Dischi'; HDC = 'Dischi';
  MONITOR = 'Monitor'; CAMERA = 'Webcam'; IMAGE = 'Webcam'; PRINTER = 'Stampanti'; XNACOMPOSITE = 'Controller e periferiche USB'; BIOMETRIC = 'Altro'; SENSOR = 'Altro'; SYSTEM = 'Scheda madre e chipset' }
$list = New-Object System.Collections.ArrayList
$seen = @{}
foreach ($d in @(Get-CimInstance Win32_PnPSignedDriver -ErrorAction SilentlyContinue)) {
  if (-not $d.DeviceName -or -not $d.DeviceID) { continue }
  $cls = ([string]$d.DeviceClass).ToUpper()
  $cat = $catOf[$cls]
  $e = $ent[$d.DeviceID]
  $err = 0; if ($e) { $err = [int]$e.ConfigManagerErrorCode }
  # Codice 24 con la periferica che non c'è (Present falso) = non collegata, come il 45. Con la periferica presente è un problema vero.
  if ($err -eq 24 -and $e.Present -eq $false) { $err = 45 }
  if (-not $cat) { if ($err -ne 0 -and $err -ne 22 -and $err -ne 45) { $cat = 'Altro' } else { continue } }
  # Le voci di sistema sono centinaia: tengo solo il chipset vero (AMD, Intel) e quelle con problemi.
  if ($cls -eq 'SYSTEM' -and $err -eq 0 -and ([string]$d.Manufacturer + ' ' + $d.DeviceName) -notmatch 'AMD|Intel|NVIDIA|chipset|SMBus|PSP|Management Engine|GPIO|Serial IO|Thermal') { continue }
  if ($cls -eq 'USB' -and $err -eq 0 -and $d.DeviceName -match 'Hub|Root|Generic USB|Composite') { continue }
  if ($cls -eq 'HIDCLASS' -and $err -eq 0 -and $d.DeviceName -match 'HID-compliant|conforme HID|Dispositivo di input USB|USB Input Device|consumer control|vendor-defined|definito dal fornitore') { continue }
  if ($cls -eq 'AUDIOENDPOINT') { continue }
  if ($cls -eq 'DISKDRIVE' -and $d.DeviceName -match 'Virtual') { continue }
  $key = [string]$d.DeviceName + '|' + [string]$d.DriverVersion
  if ($seen[$key] -and $err -eq 0) { continue }
  $seen[$key] = 1
  $date = ''; try { if ($d.DriverDate) { $date = ([datetime]$d.DriverDate).ToString('yyyy-MM-dd') } } catch {}
  $vid = ''; if ($d.DeviceID -match 'VID_([0-9A-Fa-f]{4})') { $vid = $Matches[1].ToUpper() } elseif ($d.DeviceID -match 'VEN_([0-9A-Fa-f]{4})') { $vid = $Matches[1].ToUpper() }
  [void]$list.Add([ordered]@{ name = [string]$d.DeviceName; cat = $cat; maker = [string]$d.Manufacturer; provider = [string]$d.DriverProviderName; ver = [string]$d.DriverVersion; date = $date; id = [string]$d.DeviceID; vid = $vid; err = $err })
}
# Periferiche senza nessun driver (codice 28) non compaiono tra i driver firmati.
foreach ($e in $ent.Values) {
  $c = [int]$e.ConfigManagerErrorCode
  if ($c -eq 24 -and $e.Present -eq $false) { $c = 45 }
  if ($c -eq 0 -or $c -eq 22 -or $c -eq 45) { continue }
  if (@($list | Where-Object { $_.id -eq $e.PNPDeviceID }).Count) { continue }
  $vid = ''; if ($e.PNPDeviceID -match 'VID_([0-9A-Fa-f]{4})') { $vid = $Matches[1].ToUpper() } elseif ($e.PNPDeviceID -match 'VEN_([0-9A-Fa-f]{4})') { $vid = $Matches[1].ToUpper() }
  $n = [string]$e.Name; if (-not $n) { $n = 'Periferica sconosciuta' }
  [void]$list.Add([ordered]@{ name = $n; cat = 'Con problemi'; maker = [string]$e.Manufacturer; provider = ''; ver = ''; date = ''; id = [string]$e.PNPDeviceID; vid = $vid; err = $c })
}
$gpus = @(Get-CimInstance Win32_VideoController -ErrorAction SilentlyContinue | ForEach-Object {
  $dd = ''; try { if ($_.DriverDate) { $dd = ([datetime]$_.DriverDate).ToString('yyyy-MM-dd') } } catch {}
  $v = 'altro'; $n = [string]$_.Name
  if ($n -match 'NVIDIA|GeForce|RTX|GTX|Quadro') { $v = 'nvidia' } elseif ($n -match 'AMD|Radeon|ATI') { $v = 'amd' } elseif ($n -match 'Intel|Arc|Iris|UHD') { $v = 'intel' }
  [ordered]@{ name = $n; vendor = $v; ver = [string]$_.DriverVersion; date = $dd }
} | Where-Object { $_.name -notmatch 'Basic Display|Remote|Virtual|Parsec|Meta|Citrix' })
$cpu = [string](Get-CimInstance Win32_Processor -ErrorAction SilentlyContinue | Select-Object -First 1).Name
$bb = Get-CimInstance Win32_BaseBoard -ErrorAction SilentlyContinue | Select-Object -First 1
$cs = Get-CimInstance Win32_ComputerSystem -ErrorAction SilentlyContinue
Say ('Periferiche trovate: ' + $list.Count)
[Console]::Out.WriteLine('JSON ' + (ConvertTo-Json -InputObject ([ordered]@{ ok = $true; devices = @($list); gpus = @($gpus); cpu = $cpu; board = [string]$bb.Manufacturer; boardModel = [string]$bb.Product; pcMaker = [string]$cs.Manufacturer; pcModel = [string]$cs.Model }) -Compress -Depth 4))
`

const driversCheckScript = `
try {
  Say 'Chiedo a Windows Update se ci sono driver nuovi (1-3 minuti)...'
  $s = New-Object -ComObject Microsoft.Update.Session
  $se = $s.CreateUpdateSearcher()
  try { $se.ServerSelection = 2 } catch {}
  $res = $se.Search("IsInstalled=0 and Type='Driver' and IsHidden=0")
  $out = New-Object System.Collections.ArrayList
  $video = 0
  foreach ($u in $res.Updates) {
    # I driver della scheda video non passano da qui: hanno il loro percorso (punto di ripristino,
    # controllo di AMD Software) nel riquadro "Schede video".
    if ([string]$u.DriverClass -eq 'Display') { $video++; continue }
    $d = ''; try { if ($u.DriverVerDate) { $d = ([datetime]$u.DriverVerDate).ToString('yyyy-MM-dd') } } catch {}
    $mb = 0; try { $mb = [math]::Round([double]$u.MaxDownloadSize / 1MB, 1) } catch {}
    [void]$out.Add([ordered]@{ id = [string]$u.Identity.UpdateID; title = [string]$u.Title; cls = [string]$u.DriverClass; model = [string]$u.DriverModel; maker = [string]$u.DriverManufacturer; date = $d; mb = $mb; optional = [bool]$u.BrowseOnly; firmware = [bool](([string]$u.DriverClass -eq 'Firmware') -or ([string]$u.Title -match '(?i)\b(BIOS|UEFI|firmware)\b')) })
  }
  Say ('Driver nuovi trovati: ' + $out.Count)
  [Console]::Out.WriteLine('JSON ' + (ConvertTo-Json -InputObject ([ordered]@{ ok = $true; items = @($out); video = $video }) -Compress -Depth 4))
} catch {
  [Console]::Out.WriteLine('JSON ' + (ConvertTo-Json -InputObject ([ordered]@{ ok = $false; error = ('Windows Update non ha risposto: ' + $_.Exception.Message) }) -Compress))
}
`

const driversInstallScript = `
try {
  $s = New-Object -ComObject Microsoft.Update.Session
  $se = $s.CreateUpdateSearcher()
  try { $se.ServerSelection = 2 } catch {}
  Say 'Preparo i driver da installare...'
  $saltati = 0; $firmware = 0
  $solo = (-not $A.all) -and (@($A.ids).Count -eq 1)
  $res = $se.Search("IsInstalled=0 and Type='Driver' and IsHidden=0")
  $want = @{}; foreach ($i in @($A.ids)) { $want[[string]$i] = 1 }
  $coll = New-Object -ComObject Microsoft.Update.UpdateColl
  foreach ($u in $res.Updates) {
    if ([string]$u.DriverClass -eq 'Display') { continue } # scheda video: solo dal suo riquadro
    # C1B-2: BIOS e firmware (portatile, SSD, dock) mai con "Installa tutti": solo scelti uno per uno.
    $fw = ([string]$u.DriverClass -eq 'Firmware') -or ([string]$u.Title -match '(?i)\b(BIOS|UEFI|firmware)\b')
    $scelto = [bool]$want[[string]$u.Identity.UpdateID]
    # La pagina manda gli id spuntati (anche tutti insieme): il firmware parte solo se è l'unico scelto.
    if ($fw -and -not ($scelto -and $solo)) { if ($A.all -or $scelto) { $saltati++ }; continue }
    if (($A.all -and -not $u.BrowseOnly) -or $scelto) {
      if (-not $u.EulaAccepted) { $u.AcceptEula() }
      if ($fw) { $firmware++ }
      [void]$coll.Add($u)
    }
  }
  if ($saltati) { Say ('Aggiornamenti del BIOS o del firmware non installati: ' + $saltati + '. Si installano solo da soli: spunta solo quello e installalo con il caricatore collegato.') }
  if ($coll.Count -eq 0) { if (-not $saltati) { Say 'Niente da installare: i driver sono già aggiornati.' }; return }
  if ($firmware) { Say 'Aggiornamento del BIOS o del firmware: collega il caricatore e non spegnere il PC finché non ho finito.' }
  Say ('Scarico ' + $coll.Count + ' driver da Windows Update...')
  $dl = $s.CreateUpdateDownloader(); $dl.Updates = $coll; [void]$dl.Download()
  Say 'Installo (lo schermo o l''audio possono spegnersi un attimo: è normale)...'
  $inst = $s.CreateUpdateInstaller(); $inst.Updates = $coll
  $r = $inst.Install()
  $ok = 0
  for ($i = 0; $i -lt $coll.Count; $i++) {
    $c = [int]$r.GetUpdateResult($i).ResultCode
    if ($c -eq 2 -or $c -eq 3) { $ok++; Say ('Installato: ' + $coll.Item($i).Title) } else { Say ('Non installato: ' + $coll.Item($i).Title) }
  }
  Say ('Driver installati: ' + $ok + ' su ' + $coll.Count + '.')
  if ($r.RebootRequired) { Say 'Riavvia il PC per completare.'; [Console]::Out.WriteLine('REBOOT') }
} catch { Say ('Windows Update non ha risposto: ' + $_.Exception.Message) }
`

// 3.3.3: lo script sta in perif (perif.FixScript): lo stesso filtro Test-PerifSicura di "Una periferica
// non va" prima di ogni riavvio (prima riavviava anche tastiere USB, controller e hub), provato su Linux.
var driverFixScript = perif.FixScript()

// V1 (3.3.3): com'erano SearchOrderConfig e PreventDeviceMetadataFromNetwork prima che il tasto
// "Impedisci i driver da Windows Update" li cambiasse. Stanno in HKLM\SOFTWARE\Tasso (scrivono solo gli
// amministratori); drvNonCera vuol dire "il valore non c'era" (allora si cancella).
const (
	drvPrimaRicerca = "DriverPrimaRicerca"
	drvPrimaIcone   = "DriverPrimaIcone"
	drvNonCera      = 0xFFFFFFFF
)

// salvaDriverPrima: salva solo la prima volta (premere di nuovo il tasto non deve salvare come "com'era"
// i valori già messi da Tasso).
func salvaDriverPrima() {
	if _, ok := regDword(registry.LOCAL_MACHINE, `SOFTWARE\Tasso`, drvPrimaRicerca); ok {
		return
	}
	so, ok := regDword(registry.LOCAL_MACHINE, drvSearchKey, "SearchOrderConfig")
	if !ok {
		so = drvNonCera
	}
	pm, ok := regDword(registry.LOCAL_MACHINE, drvMetaKey, "PreventDeviceMetadataFromNetwork")
	if !ok {
		pm = drvNonCera
	}
	if setDword(registry.LOCAL_MACHINE, `SOFTWARE\Tasso`, drvPrimaIcone, pm) == nil {
		_ = setDword(registry.LOCAL_MACHINE, `SOFTWARE\Tasso`, drvPrimaRicerca, so)
	}
}

func dimenticaDriverPrima() {
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Tasso`, registry.SET_VALUE); err == nil {
		_ = k.DeleteValue(drvPrimaRicerca)
		_ = k.DeleteValue(drvPrimaIcone)
		k.Close()
	}
}

// rimettiDriverPrima: rimette i due valori salvati. cera = c'era il "com'era" salvato; rimessi = Windows
// li ha accettati (S10, 3.3.3: prima diceva true anche se Windows rifiutava). Il "com'era" si cancella
// solo se Windows ha accettato i valori di prima.
func rimettiDriverPrima() (cera, rimessi bool) {
	so, ok := regDword(registry.LOCAL_MACHINE, `SOFTWARE\Tasso`, drvPrimaRicerca)
	if !ok {
		return false, false
	}
	pm, okPm := regDword(registry.LOCAL_MACHINE, `SOFTWARE\Tasso`, drvPrimaIcone)
	rimetti := func(path, name string, v uint32) bool {
		if v == drvNonCera {
			k, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.SET_VALUE)
			if err != nil {
				return err == registry.ErrNotExist
			}
			defer k.Close()
			if err := k.DeleteValue(name); err != nil && err != registry.ErrNotExist {
				return false
			}
			return true
		}
		return setDword(registry.LOCAL_MACHINE, path, name, v) == nil
	}
	tutto := rimetti(drvSearchKey, "SearchOrderConfig", so)
	if okPm {
		tutto = rimetti(drvMetaKey, "PreventDeviceMetadataFromNetwork", pm) && tutto
	}
	if tutto {
		dimenticaDriverPrima()
	}
	return true, tutto
}
