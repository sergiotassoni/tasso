package main

// Ottimizza tutto (Tasso 3.2): la parte con Windows. La logica (quali impostazioni, già a posto,
// salva e rimetti, prima e dopo) è in ottimizza/, qui ci sono il registro vero, il piano
// energetico (powrprof), le impostazioni del desktop (SystemParametersInfo), il file di stato
// per utente nella cartella protetta lavoro\ottimizza, il backup delle chiavi toccate, il giro
// completo con la finestra e "Togli Tasso dal PC".
//
// Regole di sempre: prima si salva com'era (file di stato e backup del registro), poi si cambia;
// ogni cosa si rimette com'era con un interruttore, anche dopo un riavvio; se una modifica non c'è
// o non riesce si salta con un messaggio, senza fermare le altre.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"tasso/ottimizza"
)

// ---------------- Registro vero ----------------

type regVero struct{}

const sidServizioRete = "S-1-5-20"

func radiceOtt(r ottimizza.Radice, chiave string) (registry.Key, string, bool) {
	switch r {
	case ottimizza.HKCU:
		return registry.CURRENT_USER, chiave, true
	case ottimizza.HKLM:
		return registry.LOCAL_MACHINE, chiave, true
	case ottimizza.HKNS:
		return registry.USERS, sidServizioRete + `\` + chiave, true
	}
	return 0, "", false
}

func (regVero) Leggi(r ottimizza.Radice, chiave, nome string) (ottimizza.Valore, error) {
	v := ottimizza.Valore{Radice: r, Chiave: chiave, Nome: nome}
	root, path, ok := radiceOtt(r, chiave)
	if !ok {
		return v, ottimizza.ErrNonAccessibile
	}
	if r == ottimizza.HKNS {
		// la parte del registro del Servizio di rete c'è solo se Windows l'ha caricata
		h, err := registry.OpenKey(registry.USERS, sidServizioRete, registry.QUERY_VALUE)
		if err != nil {
			return v, ottimizza.ErrNonAccessibile
		}
		h.Close()
	}
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if errors.Is(err, registry.ErrNotExist) {
		return v, nil
	}
	if err != nil {
		return v, ottimizza.ErrNonAccessibile
	}
	defer k.Close()
	_, tipo, err := k.GetValue(nome, nil)
	if errors.Is(err, registry.ErrNotExist) {
		return v, nil
	}
	if err != nil && !errors.Is(err, registry.ErrShortBuffer) {
		return v, ottimizza.ErrNonAccessibile
	}
	switch tipo {
	case registry.DWORD:
		n, _, err := k.GetIntegerValue(nome)
		if err != nil {
			return v, ottimizza.ErrNonAccessibile
		}
		v.Esiste, v.Tipo, v.Num = true, ottimizza.TipoDword, uint32(n)
	case registry.SZ:
		s, _, err := k.GetStringValue(nome)
		if err != nil {
			return v, ottimizza.ErrNonAccessibile
		}
		v.Esiste, v.Tipo, v.Testo = true, ottimizza.TipoSz, s
	default:
		// un tipo che Tasso non scrive mai: non lo tocco (la modifica si salta; nel rimetti vale
		// come "l'hai cambiato tu")
		return v, ottimizza.ErrTipoDiverso
	}
	return v, nil
}

func (regVero) Scrivi(v ottimizza.Valore) error {
	root, path, ok := radiceOtt(v.Radice, v.Chiave)
	if !ok {
		return ottimizza.ErrNonAccessibile
	}
	k, _, err := registry.CreateKey(root, path, registry.SET_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return err
	}
	defer k.Close()
	switch v.Tipo {
	case ottimizza.TipoDword:
		return k.SetDWordValue(v.Nome, v.Num)
	case ottimizza.TipoSz:
		return k.SetStringValue(v.Nome, v.Testo)
	}
	return errors.New("tipo non valido")
}

func (regVero) Cancella(r ottimizza.Radice, chiave, nome string) error {
	root, path, ok := radiceOtt(r, chiave)
	if !ok {
		return ottimizza.ErrNonAccessibile
	}
	k, err := registry.OpenKey(root, path, registry.SET_VALUE|registry.WOW64_64KEY)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.DeleteValue(nome); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}

func (regVero) Nomi(r ottimizza.Radice, chiave string) ([]string, error) {
	root, path, ok := radiceOtt(r, chiave)
	if !ok {
		return nil, ottimizza.ErrNonAccessibile
	}
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return nil, nil
	}
	defer k.Close()
	return k.ReadValueNames(-1)
}

// regConCopia: prima di scrivere un valore per la prima volta, ne salva com'era in un file .reg
// di questo giro in %LOCALAPPDATA%\Tasso\backup-registro (come le riparazioni di "Risolvi un
// problema": con doppio clic torna com'era; "Togli Tasso dal PC" li sposta in Documenti). Dentro ci
// sono solo i valori toccati da Tasso (quelli che prima non c'erano come "nome"=-), mai chiavi intere.
type regConCopia struct {
	ottimizza.Registro
	mu     sync.Mutex
	visti  map[string]bool
	valori []ottimizza.Valore
	dir    string // "" = %LOCALAPPDATA%\Tasso\backup-registro
	file   string
}

func nuovoRegConCopia(base ottimizza.Registro) *regConCopia {
	return &regConCopia{Registro: base, visti: map[string]bool{}, file: "ottimizza-tutto_" + time.Now().Format("20060102_150405") + ".reg"}
}

func (c *regConCopia) primaDiScrivere(r ottimizza.Radice, chiave, nome string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	id := string(r) + `\` + strings.ToLower(chiave) + `|` + strings.ToLower(nome)
	if c.visti[id] {
		return
	}
	c.visti[id] = true
	v, err := c.Registro.Leggi(r, chiave, nome)
	if err != nil {
		return // non leggibile: la scrittura non riuscirà comunque
	}
	c.valori = append(c.valori, v)
	dir := c.dir
	if dir == "" {
		dir = filepath.Join(appDir, "backup-registro")
	}
	if creaCartellaApp(dir) != nil {
		return
	}
	// .reg come lo scrive Windows: UTF-16 con BOM
	u := utf16.Encode([]rune(ottimizza.TestoReg(c.valori)))
	b := make([]byte, 2, 2+2*len(u))
	b[0], b[1] = 0xFF, 0xFE
	for _, x := range u {
		b = append(b, byte(x), byte(x>>8))
	}
	_ = scriviFileApp(filepath.Join(dir, c.file), b, 0o644)
}

func (c *regConCopia) Scrivi(v ottimizza.Valore) error {
	c.primaDiScrivere(v.Radice, v.Chiave, v.Nome)
	return c.Registro.Scrivi(v)
}

func (c *regConCopia) Cancella(r ottimizza.Radice, chiave, nome string) error {
	c.primaDiScrivere(r, chiave, nome)
	return c.Registro.Cancella(r, chiave, nome)
}

// ---------------- Piano energetico (powrprof) ----------------

var (
	powrprofOtt   = windows.NewLazySystemDLL("powrprof.dll")
	pPwrGetActive = powrprofOtt.NewProc("PowerGetActiveScheme")
	pPwrSetActive = powrprofOtt.NewProc("PowerSetActiveScheme")
	pPwrReadAC    = powrprofOtt.NewProc("PowerReadACValueIndex")
	pPwrReadDC    = powrprofOtt.NewProc("PowerReadDCValueIndex")
	pPwrWriteAC   = powrprofOtt.NewProc("PowerWriteACValueIndex")
	pPwrWriteDC   = powrprofOtt.NewProc("PowerWriteDCValueIndex")
	pPwrEnumerate = powrprofOtt.NewProc("PowerEnumerate")
	// modalità di risparmio energia a corrente (Windows 11, learn: PowerSetUserConfiguredACPowerMode)
	pPwrGetUserAC  = powrprofOtt.NewProc("PowerGetUserConfiguredACPowerMode")
	pPwrSetUserAC  = powrprofOtt.NewProc("PowerSetUserConfiguredACPowerMode")
	pLocalFreeOtt  = windows.NewLazySystemDLL("kernel32.dll").NewProc("LocalFree")
	errPowrprof    = errors.New("powrprof non disponibile")
	chiavePianiOtt = `SYSTEM\CurrentControlSet\Control\Power\User\PowerSchemes`
)

type enVera struct{}

func guidOtt(s string) (windows.GUID, error) {
	if !ottimizza.GUIDValido(s) {
		return windows.GUID{}, errors.New("GUID non valido")
	}
	return windows.GUIDFromString("{" + s + "}")
}

func testoGUID(g windows.GUID) string { return strings.ToLower(strings.Trim(g.String(), "{}")) }

func (enVera) PianoAttivo() (string, error) {
	if pPwrGetActive.Find() != nil {
		return "", errPowrprof
	}
	var p *windows.GUID
	if r, _, _ := pPwrGetActive.Call(0, uintptr(unsafe.Pointer(&p))); r != 0 || p == nil {
		return "", fmt.Errorf("PowerGetActiveScheme: %d", r)
	}
	s := testoGUID(*p)
	pLocalFreeOtt.Call(uintptr(unsafe.Pointer(p)))
	return s, nil
}

func (enVera) PianoEsiste(guid string) bool {
	if pPwrEnumerate.Find() != nil {
		return false
	}
	const accessScheme = 16
	for i := uintptr(0); i < 64; i++ {
		var g windows.GUID
		n := uint32(unsafe.Sizeof(g))
		if r, _, _ := pPwrEnumerate.Call(0, 0, 0, accessScheme, i, uintptr(unsafe.Pointer(&g)), uintptr(unsafe.Pointer(&n))); r != 0 {
			return false
		}
		if testoGUID(g) == guid {
			return true
		}
	}
	return false
}

func (enVera) AttivaPiano(guid string) error {
	g, err := guidOtt(guid)
	if err != nil {
		return err
	}
	if r, _, _ := pPwrSetActive.Call(0, uintptr(unsafe.Pointer(&g))); r != 0 {
		return fmt.Errorf("PowerSetActiveScheme: %d", r)
	}
	return nil
}

func (enVera) Overlay() (string, error) {
	// P13 (3.3.3, E2-2): Windows ricorda la modalità separata per caricatore (AC) e batteria (DC), e
	// powercfg /overlaysetactive cambia quella della fonte di adesso: leggo quella della fonte di adesso.
	nome := "ActiveOverlayAcPowerScheme"
	if onBattery() {
		nome = "ActiveOverlayDcPowerScheme"
	}
	s, ok := regGet(registry.LOCAL_MACHINE, chiavePianiOtt, nome)
	s = strings.ToLower(strings.Trim(strings.TrimSpace(s), "{}"))
	if !ok || s == "" {
		return ottimizza.OverlayNessuno, nil
	}
	if !ottimizza.GUIDValido(s) {
		return "", errors.New("modalità non valida")
	}
	return s, nil
}

func (e enVera) ImpostaOverlay(guid string) error {
	if !ottimizza.GUIDValido(guid) {
		return errors.New("GUID non valido")
	}
	if _, err := runHiddenTimeout(20*time.Second, "powercfg.exe", "/overlaysetactive", guid); err != nil {
		return err
	}
	return nil
}

// HaModoAC: le due funzioni della modalità a corrente ci sono (se mancano, la voce si salta e lo dice).
func (enVera) HaModoAC() bool { return pPwrGetUserAC.Find() == nil && pPwrSetUserAC.Find() == nil }

func (e enVera) ModoAC() (string, error) {
	if !e.HaModoAC() {
		return "", errPowrprof
	}
	var g windows.GUID
	if r, _, _ := pPwrGetUserAC.Call(uintptr(unsafe.Pointer(&g))); r != 0 {
		return "", fmt.Errorf("modalità a corrente: %d", r)
	}
	return testoGUID(g), nil
}

func (e enVera) ImpostaModoAC(guid string) error {
	if !e.HaModoAC() {
		return errPowrprof
	}
	g, err := guidOtt(guid)
	if err != nil {
		return err
	}
	if r, _, _ := pPwrSetUserAC.Call(uintptr(unsafe.Pointer(&g))); r != 0 {
		return fmt.Errorf("modalità a corrente: %d", r)
	}
	return nil
}

func (enVera) leggi(p *windows.LazyProc, piano, gruppo, imp string) (uint32, error) {
	gp, e1 := guidOtt(piano)
	gg, e2 := guidOtt(gruppo)
	gi, e3 := guidOtt(imp)
	if e1 != nil || e2 != nil || e3 != nil {
		return 0, errors.New("GUID non valido")
	}
	var v uint32
	if r, _, _ := p.Call(0, uintptr(unsafe.Pointer(&gp)), uintptr(unsafe.Pointer(&gg)), uintptr(unsafe.Pointer(&gi)), uintptr(unsafe.Pointer(&v))); r != 0 {
		return 0, fmt.Errorf("lettura del piano: %d", r)
	}
	return v, nil
}

func (e enVera) Leggi(piano, gruppo, imp string) (uint32, uint32, error) {
	if pPwrReadAC.Find() != nil {
		return 0, 0, errPowrprof
	}
	ac, err := e.leggi(pPwrReadAC, piano, gruppo, imp)
	if err != nil {
		return 0, 0, err
	}
	dc, err := e.leggi(pPwrReadDC, piano, gruppo, imp)
	return ac, dc, err
}

func (e enVera) scrivi(p *windows.LazyProc, piano, gruppo, imp string, v uint32) error {
	gp, e1 := guidOtt(piano)
	gg, e2 := guidOtt(gruppo)
	gi, e3 := guidOtt(imp)
	if e1 != nil || e2 != nil || e3 != nil {
		return errors.New("GUID non valido")
	}
	if r, _, _ := p.Call(0, uintptr(unsafe.Pointer(&gp)), uintptr(unsafe.Pointer(&gg)), uintptr(unsafe.Pointer(&gi)), uintptr(v)); r != 0 {
		return fmt.Errorf("scrittura del piano: %d", r)
	}
	// se è il piano attivo, Windows usa il valore nuovo solo dopo averlo "riattivato"
	if att, err := e.PianoAttivo(); err == nil && att == piano {
		_ = e.AttivaPiano(att)
	}
	return nil
}

func (e enVera) ScriviAC(piano, gruppo, imp string, v uint32) error {
	return e.scrivi(pPwrWriteAC, piano, gruppo, imp, v)
}

func (e enVera) ScriviDC(piano, gruppo, imp string, v uint32) error {
	return e.scrivi(pPwrWriteDC, piano, gruppo, imp, v)
}

// ---------------- Impostazioni del desktop (SystemParametersInfo) ----------------

type sisVero struct{}

const (
	spiGetAnimation           = 0x0048
	spiSetAnimation           = 0x0049
	spiGetDropShadow          = 0x1024
	spiSetDropShadow          = 0x1025
	spiGetClientAreaAnimation = 0x1042
	spiSetClientAreaAnimation = 0x1043
	spifSalvaEAvvisa          = 3 // SPIF_UPDATEINIFILE | SPIF_SENDCHANGE
	spiGetFilterKeys          = 0x0032
	spiSetFilterKeys          = 0x0033
	spiGetToggleKeys          = 0x0034
	spiSetToggleKeys          = 0x0035
	spiGetStickyKeys          = 0x003A
	spiSetStickyKeys          = 0x003B
)

// tastiInfo: STICKYKEYS e TOGGLEKEYS sono cbSize + dwFlags (8 byte), FILTERKEYS ha in più quattro
// tempi (24 byte). Si legge la struttura intera e si riscrive cambiando solo dwFlags.
type tastiInfo struct {
	Size  uint32
	Flags uint32
	Tempi [4]uint32
}

func codiciTasti(id string) (get, set uintptr, size uint32, ok bool) {
	switch id {
	case ottimizza.TastiPermanenti:
		return spiGetStickyKeys, spiSetStickyKeys, 8, true
	case ottimizza.TastiAvviso:
		return spiGetToggleKeys, spiSetToggleKeys, 8, true
	case ottimizza.TastiFiltro:
		return spiGetFilterKeys, spiSetFilterKeys, 24, true
	}
	return 0, 0, 0, false
}

func leggiTastiInfo(id string) (tastiInfo, uintptr, error) {
	get, set, size, ok := codiciTasti(id)
	if !ok {
		return tastiInfo{}, 0, errors.New("impostazione sconosciuta")
	}
	ti := tastiInfo{Size: size}
	if r, _, _ := pSysParamInfo.Call(get, uintptr(size), uintptr(unsafe.Pointer(&ti)), 0); r == 0 {
		return tastiInfo{}, 0, errors.New("SystemParametersInfo")
	}
	return ti, set, nil
}

func (sisVero) LeggiTasti(id string) (uint32, error) {
	ti, _, err := leggiTastiInfo(id)
	return ti.Flags, err
}

func (sisVero) ScriviTasti(id string, flags uint32) error {
	ti, set, err := leggiTastiInfo(id)
	if err != nil {
		return err
	}
	ti.Flags = flags
	if r, _, _ := pSysParamInfo.Call(set, uintptr(ti.Size), uintptr(unsafe.Pointer(&ti)), spifSalvaEAvvisa); r == 0 {
		return errors.New("SystemParametersInfo")
	}
	return nil
}

type animationInfo struct {
	Size uint32
	Min  int32
}

func (sisVero) LeggiSPI(id string) (bool, error) {
	var r uintptr
	switch id {
	case ottimizza.SPIAnimazioni, ottimizza.SPIOmbre:
		var b int32
		code := uintptr(spiGetClientAreaAnimation)
		if id == ottimizza.SPIOmbre {
			code = spiGetDropShadow
		}
		r, _, _ = pSysParamInfo.Call(code, 0, uintptr(unsafe.Pointer(&b)), 0)
		if r == 0 {
			return false, errors.New("SystemParametersInfo")
		}
		return b != 0, nil
	case ottimizza.SPIFinestre:
		ai := animationInfo{Size: uint32(unsafe.Sizeof(animationInfo{}))}
		r, _, _ = pSysParamInfo.Call(spiGetAnimation, uintptr(ai.Size), uintptr(unsafe.Pointer(&ai)), 0)
		if r == 0 {
			return false, errors.New("SystemParametersInfo")
		}
		return ai.Min != 0, nil
	}
	return false, errors.New("impostazione sconosciuta")
}

func (sisVero) ScriviSPI(id string, on bool) error {
	v := uintptr(0)
	if on {
		v = 1
	}
	var r uintptr
	switch id {
	case ottimizza.SPIAnimazioni:
		r, _, _ = pSysParamInfo.Call(spiSetClientAreaAnimation, 0, v, spifSalvaEAvvisa)
	case ottimizza.SPIOmbre:
		r, _, _ = pSysParamInfo.Call(spiSetDropShadow, 0, v, spifSalvaEAvvisa)
	case ottimizza.SPIFinestre:
		ai := animationInfo{Size: uint32(unsafe.Sizeof(animationInfo{})), Min: int32(v)}
		r, _, _ = pSysParamInfo.Call(spiSetAnimation, uintptr(ai.Size), uintptr(unsafe.Pointer(&ai)), spifSalvaEAvvisa)
	default:
		return errors.New("impostazione sconosciuta")
	}
	if r == 0 {
		return errors.New("SystemParametersInfo")
	}
	return nil
}

func (sisVero) ImpostaMouse(s1, s2, vel int) error {
	m := [3]int32{int32(s1), int32(s2), int32(vel)}
	if r, _, _ := pSysParamInfo.Call(spiSetMouse, 0, uintptr(unsafe.Pointer(&m[0])), spifSalvaEAvvisa); r == 0 {
		return errors.New("SystemParametersInfo")
	}
	return nil
}

func (sisVero) Avvisa(area string) {
	p, err := windows.UTF16PtrFromString(area)
	if err != nil {
		return
	}
	var res uintptr
	// HWND_BROADCAST, WM_SETTINGCHANGE, SMTO_ABORTIFHUNG, al massimo un secondo
	pSendMsgTimeout.Call(0xFFFF, 0x1A, 0, uintptr(unsafe.Pointer(p)), 2, 1000, uintptr(unsafe.Pointer(&res)))
}

// ---------------- Preferenze di Tasso e pulizia ----------------

type prefVere struct{}

func (prefVere) NotificheGioco() bool {
	setMu.Lock()
	defer setMu.Unlock()
	return settings.OttNotifGioco
}

func (prefVere) ImpostaNotificheGioco(on bool) error {
	var prima bool
	if !updateSettings(func(s *Settings) { prima, s.OttNotifGioco = s.OttNotifGioco, on }) {
		// BUG-C2-02: non salvata: in memoria resta com'era e Ottimizza lo conta come non riuscito
		rimettiInMemoria(func(s *Settings) { s.OttNotifGioco = prima })
		return errImpostazioneNonSalvata
	}
	if !on {
		ottNotificheFine()
	}
	return nil
}

var errImpostazioneNonSalvata = errors.New("impostazione non salvata")

// pulVero: i passaggi di "Pulisci" (gli stessi script), uno alla volta. "backup" prima salva la
// foto di com'era Windows, come la pulizia Media (passoConFoto).
type pulVero struct {
	ctx context.Context
	log func(string)
}

func (p pulVero) Pulisci(id string) (int64, error) {
	// Ottimizza tutto cancella file veri: "Da liberare" misurato prima non è più vero
	defer letturaAnalisi.vecchia()
	var st *Step
	for i := range allSteps {
		if allSteps[i].ID == id {
			st = &allSteps[i]
			break
		}
	}
	if st == nil {
		return 0, errors.New("passaggio sconosciuto")
	}
	if passoConFoto[id] && !ensureSnapshotOtt() && id != "backup" {
		return 0, errors.New("foto di com'era non salvata")
	}
	if p.log != nil {
		p.log("» " + st.Name)
	}
	r := runPSInfo(p.ctx, st.Script, st.Timeout, func(m string) {
		if p.log != nil {
			p.log("   " + m)
		}
	}, nil, nil, true)
	if r.TooSlow {
		return r.Freed, errors.New("troppo lento")
	}
	// Mai "Fatto" se il passaggio non è partito, è stato fermato o si è saltato da solo.
	if p.ctx.Err() != nil {
		return r.Freed, errors.New("fermato")
	}
	if r.Skipped {
		return r.Freed, errors.New("saltato")
	}
	if r.Err != nil && r.Freed == 0 {
		return 0, r.Err
	}
	if r.Failed {
		return r.Freed, errors.New("non riuscito")
	}
	return r.Freed, nil
}

// ---------------- Il PC ----------------

// adattatoreOtt: una scheda video vista da DirectX, con il suo LUID (per chiedere al driver).
type adattatoreOtt struct {
	nome     string
	vendor   uint32
	software bool
	luidLow  uint32
	luidHigh int32
}

func adattatoriOtt() (out []adattatoreOtt) {
	defer guard("ottimizza:adattatori")
	if pCreateDXGIFactory.Find() != nil {
		return nil
	}
	var fac uintptr
	if hr, _, _ := pCreateDXGIFactory.Call(uintptr(unsafe.Pointer(&iidDXGIFactory1)), uintptr(unsafe.Pointer(&fac))); uint32(hr) != 0 || fac == 0 {
		return nil
	}
	defer comCall(fac, 2)
	for i := uintptr(0); i < 16; i++ {
		var ad uintptr
		if hr := comCall(fac, 12, i, uintptr(unsafe.Pointer(&ad))); uint32(hr) != 0 || ad == 0 {
			break
		}
		var d dxgiAdapterDesc1
		hr := comCall(ad, 10, uintptr(unsafe.Pointer(&d)))
		comCall(ad, 2)
		if uint32(hr) != 0 {
			continue
		}
		out = append(out, adattatoreOtt{nome: strings.TrimSpace(windows.UTF16ToString(d.Description[:])), vendor: d.VendorID,
			software: d.Flags&2 != 0 || d.VendorID == 0x1414, luidLow: d.LuidLow, luidHigh: d.LuidHigh})
	}
	return out
}

var (
	pKmtOpenLuid  = windows.NewLazySystemDLL("gdi32.dll").NewProc("D3DKMTOpenAdapterFromLuid")
	pKmtQueryInfo = windows.NewLazySystemDLL("gdi32.dll").NewProc("D3DKMTQueryAdapterInfo")
	pKmtClose     = windows.NewLazySystemDLL("gdi32.dll").NewProc("D3DKMTCloseAdapter")
)

// hagsOtt: la pianificazione GPU hardware, chiesta al driver (KMTQAITYPE_WDDM_2_7_CAPS = 70):
// supportata e accesa. Su Windows più vecchi o driver che non la conoscono: false, false.
func hagsOtt(a adattatoreOtt) (supportata, accesa bool) {
	defer guard("ottimizza:hags")
	if pKmtOpenLuid.Find() != nil || pKmtQueryInfo.Find() != nil {
		return false, false
	}
	var open struct {
		LuidLow  uint32
		LuidHigh int32
		Adapter  uint32
	}
	open.LuidLow, open.LuidHigh = a.luidLow, a.luidHigh
	if r, _, _ := pKmtOpenLuid.Call(uintptr(unsafe.Pointer(&open))); r != 0 {
		return false, false
	}
	defer func() {
		cl := struct{ Adapter uint32 }{open.Adapter}
		pKmtClose.Call(uintptr(unsafe.Pointer(&cl)))
	}()
	var caps uint32
	q := struct {
		Adapter uint32
		Tipo    uint32
		Dati    uintptr
		Dim     uint32
		_       uint32
	}{Adapter: open.Adapter, Tipo: 70, Dati: uintptr(unsafe.Pointer(&caps)), Dim: 4}
	if r, _, _ := pKmtQueryInfo.Call(uintptr(unsafe.Pointer(&q))); r != 0 {
		return false, false
	}
	return caps&1 != 0, caps&2 != 0
}

// giochiOtt: i programmi dei giochi trovati da Tasso (nome com'è scritto, solo quelli che ci sono).
func giochiOtt() []string {
	libMu.Lock()
	var l []string
	for _, g := range library {
		if g.Hidden || g.exe == "" || notGameExe[strings.ToLower(filepath.Base(g.exe))] {
			continue
		}
		l = append(l, filepath.Clean(g.exe))
	}
	libMu.Unlock()
	var out []string
	for _, p := range l {
		if fileExists(p) {
			out = append(out, p)
		}
	}
	return out
}

// batteriaOtt: GetSystemPowerStatus.BatteryFlag (128 = nessuna batteria, 255 = non si sa).
func batteriaOtt() uint8 {
	var st struct {
		ACLineStatus, BatteryFlag, BatteryLifePercent, SystemStatusFlag byte
		BatteryLifeTime, BatteryFullLifeTime                            uint32
	}
	if r, _, _ := pGetPowerStatus.Call(uintptr(unsafe.Pointer(&st))); r == 0 {
		return 255
	}
	return st.BatteryFlag
}

// modoTassoOtt: la modalità di Tasso accesa che gestisce piano, mouse e Modalità Gioco ("" = nessuna).
func modoTassoOtt() string {
	setMu.Lock()
	m := settings.Mode
	setMu.Unlock()
	switch m {
	case "gaming", "fps", "film", "silenzioso":
		return m
	}
	return ""
}

// pianoUtenteOtt (F05-5): il piano energetico dell'utente quando ne è acceso uno per un po', perché le
// impostazioni della batteria vadano lì e valgano anche dopo. Con una modalità di Tasso è quello
// salvato prima della modalità (Save-Prev, lo rimette "Normale"); con la Modalità riunione quello
// salvato nel suo file se la fine della riunione lo rimetterà (ottimizza.PianoUtenteRiunione).
// ignoto=true: ne è acceso uno per un po' ma non si sa qual è quello dell'utente (le voci della
// batteria si saltano e lo dicono).
func pianoUtenteOtt(modo string) (piano string, ignoto bool) {
	const prima = `Software\Tasso\PrimaDelleModalita`
	if modo != "" {
		if ok, _ := regDword(registry.CURRENT_USER, prima, "Ok"); ok == 1 {
			if p, _ := regGet(registry.CURRENT_USER, prima, "Plan"); ottimizza.GUIDValido(strings.ToLower(p)) {
				return strings.ToLower(p), false
			}
		}
		return "", true
	}
	b, ok := leggiFileUnicoOtt(filepath.Join(officeDir(), "riunione-"+sidOtt()+".json"))
	if !ok {
		return "", false // niente riunione accesa: il piano acceso è il suo
	}
	var r struct {
		Plan      string  `json:"plan"`
		PlanTasso *string `json:"planTasso"` // nil: file di una versione di prima
	}
	if json.Unmarshal([]byte(strings.TrimPrefix(string(b), "\uFEFF")), &r) != nil {
		return "", true
	}
	// correzioni-3 (UFF3-01): il piano che la fine della riunione lascerà acceso (regola di Fine-Riunione)
	pt := ""
	if r.PlanTasso != nil {
		pt = *r.PlanTasso
	}
	return ottimizza.PianoUtenteRiunione(r.Plan, r.PlanTasso != nil, pt, pianoAttivoOra)
}

// altroUtenteOtt: Tasso da amministratore con un altro account (UAC con la password di un altro
// amministratore). Le impostazioni dell'utente collegato non sono raggiungibili da qui.
func altroUtenteOtt() bool { return elevato() && utenteDiverso(sidUtente()) }

// portatileDa: la decisione "è un portatile?" di Ottimizza tutto, l'unica di Tasso (giro 10, G10-02):
// votopc.Portatile (tipo di PC, telaio, batteria solo se non è un gruppo di continuità) e, se Windows
// non ha risposto, DecidiPortatile (nel dubbio portatile, con dubbio=true). La usano Ottimizza tutto
// (pcOtt) e gli script ($TassoPortatile, psPortatile).
func portatileDa(in infoPC) (portatile, dubbio bool) {
	letto := in.RAMGB > 0 || in.PCType != 0 || len(in.Telai) > 0
	return ottimizza.DecidiPortatile(letto, in.Portatile, batteriaOtt())
}

// psPortatile (G10-02): $TassoPortatile e $TassoPortatileDubbio solo negli script che li usano (come
// $TassoWUOccupato): la prima volta servono i dati del PC (leggiInfoPC, poi dalla memoria). Lo script
// che legge quei dati (infoPCScript) non li usa, quindi qui non si richiama mai da solo.
// Regola per gli script: per NON cambiare il piano energetico basta $TassoPortatile (nel dubbio non si
// cambia); per DIRE "è un portatile" serve $TassoPortatile -and -not $TassoPortatileDubbio.
func psPortatile(script string) string {
	if !strings.Contains(script, "$TassoPortatile") {
		return ""
	}
	p, d := portatileDa(leggiInfoPC())
	b := map[bool]string{true: "$true", false: "$false"}
	return "\n$TassoPortatile = " + b[p] + "\n$TassoPortatileDubbio = " + b[d]
}

func pcOtt() ottimizza.PC {
	in := leggiInfoPC()
	setMu.Lock()
	boostFinestra := settings.GamingCmds["winopt"]
	setMu.Unlock()
	pc := ottimizza.PC{Admin: elevato(), Caricatore: !onBattery(), Build: winBuild(), Giochi: giochiOtt(),
		AltroUtente: altroUtenteOtt(), ModoTasso: modoTassoOtt(), BoostFinestra: boostFinestra,
		ClipIsola: dockImp().Fa("clip"), CPU: in.CPU}
	pc.Portatile, pc.PortatileDubbio = portatileDa(in)
	pc.PianoUtente, pc.PianoTemporaneo = pianoUtenteOtt(pc.ModoTasso)
	for _, a := range adattatoriOtt() {
		if a.software {
			continue
		}
		pc.SchedeVere++
		if s, on := hagsOtt(a); s {
			pc.HAGS = true
			if on {
				pc.HAGSAcceso = true
			}
		}
	}
	return pc
}

// ---------------- File di stato ----------------

var (
	ottMu       sync.Mutex  // il file di stato: uno alla volta
	ottInCorso  atomic.Bool // il giro di Ottimizza tutto sta lavorando
	ottStop     atomic.Bool // premuto "Fermati"
	ottSkip     atomic.Bool // premuto "Salta": il resto della categoria si salta
	ottRovinato atomic.Bool // il file di stato era illeggibile (messo da parte)
)

func sidOtt() string {
	if sid := sidUtente(); sid != "" {
		return sid
	}
	return "utente"
}

// fileStatoOtt: Programmi\Tasso\lavoro\ottimizza\stato-<utente>.json (lì scrivono solo gli
// amministratori). Senza permessi (account normale) Tasso non può scrivere lì: usa la sua cartella
// dell'utente, e da quel file non rimette mai valori di tutto il PC (ottimizza.Leggi admin=false).
func fileStatoOtt() (string, bool) { return fileStatoNomeOtt("stato-" + sidOtt() + ".json") }

// fileStatoNomeOtt: un file di stato con questo nome nella cartella di Ottimizza tutto (anche
// quello del passo Privacy).
func fileStatoNomeOtt(nome string) (string, bool) {
	if elevato() {
		if d := scriptDir(); d != "" {
			d = filepath.Join(d, "ottimizza")
			if os.MkdirAll(d, 0o755) == nil {
				return filepath.Join(d, nome), true
			}
		}
	}
	d := filepath.Join(appDir, "ottimizza")
	_ = creaCartellaApp(d)
	return filepath.Join(d, nome), false
}

func fileStatoUtenteOtt() string {
	return filepath.Join(appDir, "ottimizza", "stato-"+sidOtt()+".json")
}

// leggiStatoFile: il file (o, se è vuoto o rovinato, la sua copia .prima). admin: come ottimizza.Leggi.
func leggiStatoFile(p string, protetto, admin bool) (*ottimizza.Stato, bool, error) {
	leggi := func(f string) ([]byte, error) {
		if protetto {
			return os.ReadFile(f)
		}
		return leggiFileApp(f)
	}
	b, err := leggi(p)
	// G5-N3 (3.3.3): un errore di lettura che non è "il file non c'è" (antivirus, file aperto da un
	// attimo da un altro): riprovo 4 volte prima di arrendermi
	for n := 0; n < 4 && err != nil && !os.IsNotExist(err) && !errors.Is(err, errPercorsoLink); n++ {
		time.Sleep(200 * time.Millisecond)
		b, err = leggi(p)
	}
	if err != nil {
		return nil, false, err
	}
	st, scartate, err := ottimizza.Leggi(b, admin)
	if err != nil {
		// file a metà (corrente mancata mentre si scriveva): la copia di prima
		if b2, e2 := leggi(p + ".prima"); e2 == nil {
			if st2, sc2, e3 := ottimizza.Leggi(b2, admin); e3 == nil {
				return st2, sc2 > 0, nil
			}
		}
		return nil, true, err
	}
	return st, scartate > 0, nil
}

// ottNonLetto: l'ultima lettura non è riuscita ad aprire il file, che però c'è (vedi caricaOttCon).
var ottNonLetto atomic.Bool

var errOttNonLetto = errors.New("il file di Ottimizza tutto è occupato da un altro programma")

// caricaOtt legge il file di stato (chiamare con ottMu preso). Da amministratore unisce anche il
// file dell'utente di un giro fatto senza permessi e poi lo toglie: lo stato vero sta in un posto solo.
func caricaOtt() *ottimizza.Stato { return caricaOttCon(true) }

// caricaOttCon: scrivi=false (la pagina che si apre, infoOtt) legge soltanto: il file dell'utente si
// unisce solo in memoria e niente si rinomina o si salva. Le scritture le fa il giro (scrivi=true).
func caricaOttCon(scrivi bool) *ottimizza.Stato {
	vuoto := &ottimizza.Stato{Versione: ottimizza.VersioneStato, Risultati: map[string]*ottimizza.Risultato{}}
	p, protetto := fileStatoOtt()
	st, scartate, err := leggiStatoFile(p, protetto, protetto)
	if err != nil && !os.IsNotExist(err) && !errors.Is(err, errPercorsoLink) && !scrivi {
		ottRovinato.Store(true)
	} else if err != nil && errors.Is(err, ottimizza.ErrStatoRovinato) {
		// G5-N3: da parte SOLO un file davvero rovinato (non un file che per un attimo non si legge)
		ottRovinato.Store(true)
		via := filepath.Join(filepath.Dir(p), "stato-illeggibile-"+time.Now().Format("20060102-150405")+".json")
		if protetto {
			_ = os.Rename(p, via)
		} else {
			_ = rinominaApp(p, via)
		}
	}
	if err != nil && !os.IsNotExist(err) && !errors.Is(err, errPercorsoLink) && !errors.Is(err, ottimizza.ErrStatoRovinato) {
		ottRovinato.Store(true) // G5-N3: non si legge (ma non lo sposto): l'avviso resta
	}
	// 3.3.5: il file c'è ma adesso non si apre (antivirus, backup): lo stato vero è lì dentro. Non ci si scrive
	// sopra finché non si legge: se no "Rimetti com'era" dimentica le modifiche fatte prima.
	// Solo chi poi scrive tocca il segno: la pagina che legge bene durante un giro lo azzererebbe a sua insaputa.
	if scrivi {
		ottNonLetto.Store(err != nil && !os.IsNotExist(err) && !errors.Is(err, errPercorsoLink) && !errors.Is(err, ottimizza.ErrStatoRovinato))
	}
	if err == nil {
		ottRovinato.Store(false) // G5-N7: letto bene: l'avviso "file rovinato" non resta acceso per sempre
	}
	if st == nil {
		st = vuoto
	}
	if scartate && scrivi {
		logPanic("ottimizza", "file di stato: voci non valide scartate", nil)
	}
	if st.Risultati == nil {
		st.Risultati = map[string]*ottimizza.Risultato{}
	}
	if protetto {
		u := fileStatoUtenteOtt()
		if su, _, e := leggiStatoFile(u, false, false); e == nil {
			st.Unisci(su)
			if scrivi && salvaOtt(st) == nil {
				_ = togliFileApp(u) // cartella dell'utente: senza seguire giunzioni (file_sicuro.go)
				_ = togliFileApp(u + ".prima")
			}
		}
	}
	return st
}

// scriviSicuroOtt: file nuovo scritto davvero su disco (Sync), copia .prima di quello vecchio,
// poi al posto di quello vecchio: mai un file a metà.
func scriviSicuroOtt(p string, b []byte, protetto bool) error {
	// Nella cartella dell'utente (non protetta) tutto lavora dalla radice aperta di appDir (os.Root):
	// una giunzione messa al posto di una cartella mentre scrivo non si segue mai.
	lstat, togli, rinomina := os.Lstat, os.Remove, os.Rename
	apri := func(f string) (*os.File, error) { return os.OpenFile(f, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) }
	if !protetto {
		if err := controllaPercorsoApp(filepath.Dir(p)); err != nil {
			return err
		}
		if _, ok := relApp(p); ok {
			r, err := radiceApp()
			if err != nil {
				return err
			}
			defer r.Close()
			rel := func(f string) string { x, _ := relApp(f); return x }
			lstat = func(f string) (os.FileInfo, error) { return r.Lstat(rel(f)) }
			togli = func(f string) error { return r.Remove(rel(f)) }
			rinomina = func(a, b string) error { return r.Rename(rel(a), rel(b)) }
			apri = func(f string) (*os.File, error) {
				return r.OpenFile(rel(f), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
			}
		}
	}
	scrivi := func(f string, dati []byte) error {
		// mai seguire un collegamento (simbolico, giunzione o hardlink) messo al posto del file
		// (Tasso amministratore nella cartella dell'utente): tolgo il nome che c'è (togliere un
		// hardlink non tocca l'altro file), poi creo un file nuovo con O_EXCL, che non apre mai
		// un file o un collegamento rimesso lì nel frattempo.
		if fi, e := lstat(f); e == nil {
			if fi.IsDir() || togli(f) != nil {
				return fmt.Errorf("%s non si può sostituire", filepath.Base(f))
			}
		}
		h, err := apri(f)
		if err != nil {
			return err
		}
		if _, err := h.Write(dati); err != nil {
			h.Close()
			return err
		}
		if err := h.Sync(); err != nil {
			h.Close()
			return err
		}
		return h.Close()
	}
	if old, ok := leggiFileUnicoOtt(p); ok && len(old) > 0 {
		_ = scrivi(p+".prima", old)
	}
	tmp := p + ".nuovo"
	if err := scrivi(tmp, b); err != nil {
		return err
	}
	// G5-N2 (3.3.3): un antivirus o l'indicizzatore che tiene aperto il file per un attimo fa fallire il
	// rinomino: riprovo fino a 6 volte, poi tolgo il file a metà (resta quello di prima, intero)
	err := rinomina(tmp, p)
	for n := 0; n < 6 && err != nil; n++ {
		time.Sleep(50 * time.Millisecond)
		err = rinomina(tmp, p)
	}
	if err != nil {
		_ = togli(tmp)
	}
	return err
}

// leggiFileUnicoOtt: legge p solo se è un file normale con un nome solo: niente collegamenti,
// giunzioni o hardlink (un hardlink a un file di un altro farebbe copiare quel file in ".prima").
func leggiFileUnicoOtt(p string) ([]byte, bool) {
	fi, err := os.Lstat(p)
	if err != nil || èLink(fi) || !fi.Mode().IsRegular() {
		return nil, false
	}
	h, err := os.Open(p)
	if err != nil {
		return nil, false
	}
	defer h.Close()
	var info windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(windows.Handle(h.Fd()), &info) != nil || info.NumberOfLinks != 1 ||
		info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return nil, false
	}
	b, err := io.ReadAll(io.LimitReader(h, 16<<20))
	return b, err == nil
}

// salvaOtt scrive il file di stato. Chiamare con ottMu preso.
func salvaOtt(st *ottimizza.Stato) error {
	if ottNonLetto.Load() {
		return errOttNonLetto
	}
	b, err := st.Codifica()
	if err != nil {
		return err
	}
	p, protetto := fileStatoOtt()
	return scriviSicuroOtt(p, b, protetto)
}

// ambienteOtt: registro con backup, piano energetico, desktop, preferenze e pulizia veri.
// Per cambiare (giro, riaccendere un interruttore): il .reg di backup tiene i valori di prima.
// Tenuti: i valori che adesso tiene il passo Privacy (regola "chi l'ha messo?"): Ottimizza non li rimette.
func ambienteOtt(ctx context.Context, log func(string)) *ottimizza.Ambiente {
	return &ottimizza.Ambiente{Reg: nuovoRegConCopia(regVero{}), RegSenzaCopia: regVero{}, En: enVera{}, Sis: sisVero{}, Pref: prefVere{}, Pul: pulVero{ctx: ctx, log: log}, PC: pcOtt(),
		Attendi: func(d time.Duration) { time.Sleep(d) }, Tenuti: ottimizza.ValoriTenuti(caricaPrivacy())}
}

// ambienteRimettiOtt: come ambienteOtt ma senza .reg di backup. Rimettendo com'era, "com'era" è il
// valore di Tasso: un .reg con quello, con un doppio clic (anche da "Torna indietro"), rifarebbe le
// modifiche. Il .reg del giro, con i valori di prima di Tasso, resta quello buono.
func ambienteRimettiOtt(ctx context.Context, log func(string)) *ottimizza.Ambiente {
	a := ambienteOtt(ctx, log)
	a.Reg = regVero{}
	return a
}

// ---------------- Informazioni per la finestra ----------------

func modoAttualeOtt() string {
	if officeMode() {
		return ottimizza.ModoUfficio
	}
	return ottimizza.ModoGioco
}

// infoOtt: lo stato per la finestra (voci, ultimi risultati con la tabella prima → dopo).
// Blocco al primo avvio: gira in Subito, quindi non aspetta un giro che tiene ottMu (il file si
// scrive sempre intero, con lo scambio di scriviSicuroOtt: leggerlo senza lucchetto è sicuro) e non
// scrive niente su disco.
func infoOtt() map[string]interface{} {
	if ottMu.TryLock() {
		st := caricaOttCon(false)
		ottMu.Unlock()
		return infoDaStatoOtt(st)
	}
	return infoDaStatoOtt(caricaOttCon(false))
}

func infoDaStatoOtt(st *ottimizza.Stato) map[string]interface{} {
	voci := []map[string]interface{}{}
	modo := modoTassoOtt()
	setMu.Lock()
	boost := settings.GamingCmds["winopt"]
	setMu.Unlock()
	for _, v := range st.Voci {
		m, _ := ottimizza.Trova(v.ID)
		// F04-2: perché adesso non si può rimettere com'era (lo dice l'elenco sotto la voce)
		blocco := ""
		if v.Attiva() && m.Modo && modo != "" {
			blocco = ottimizza.MsgModoRimetti
		} else if v.Attiva() && m.Boost && boost {
			blocco = ottimizza.MsgBoostRimetti
		}
		voci = append(voci, map[string]interface{}{"id": v.ID, "stato": v.Stato, "motivo": v.Motivo, "quando": v.Quando, "riavvio": m.Riavvio, "nonRimette": m.NonRimette,
			"blocco": blocco, "parziale": v.Stato == ottimizza.VocePulita && v.Motivo == ottimizza.MsgPuliziaErrore})
	}
	ris := map[string]interface{}{}
	for modo, r := range st.Risultati {
		if r == nil {
			continue
		}
		righe, piccolo := ottimizza.Confronta(*r)
		ris[modo] = map[string]interface{}{"risultato": r, "righe": righe, "piccolo": piccolo}
	}
	return map[string]interface{}{
		"modo": modoAttualeOtt(), "inCorso": ottInCorso.Load(), "voci": voci, "risultati": ris,
		"attive": len(st.Attive()), "attivePer": map[string]int{
			ottimizza.ModoGioco: st.AttiveIn(ottimizza.ModoGioco), ottimizza.ModoUfficio: st.AttiveIn(ottimizza.ModoUfficio)},
		"rovinato": ottRovinato.Load(), "admin": elevato(),
	}
}

// ---------------- Rimetti com'era ----------------

func rimettiOtt(id string) ottimizza.Esito {
	if ottInCorso.Load() {
		return ottimizza.Esito{ID: id, Stato: ottimizza.VoceErrore, Motivo: msgAspettaOtt}
	}
	a := ambienteRimettiOtt(context.Background(), nil)
	ottMu.Lock()
	defer ottMu.Unlock()
	st := caricaOtt()
	e := ottimizza.Rimetti(id, a, st, salvaOtt)
	scriviRimetti("Ottimizza tutto, Rimetti: "+id, e.Stato != ottimizza.VoceErrore, []string{e.Stato + " " + e.Motivo}) // fin331-17
	return e
}

// applicaUnaOtt: riaccende una sola modifica (interruttore riacceso nell'elenco).
func applicaUnaOtt(id string) ottimizza.Esito {
	m, ok := ottimizza.Trova(id)
	if !ok || m.NonRimette || m.Ritirata {
		return ottimizza.Esito{ID: id, Stato: ottimizza.VoceErrore, Motivo: ottimizza.MsgNienteDa}
	}
	if ottInCorso.Load() {
		return ottimizza.Esito{ID: id, Stato: ottimizza.VoceErrore, Motivo: msgAspettaOtt}
	}
	_ = ensureSnapshotOtt() // la foto di com'era prima del cambio (C-1)
	a := ambienteOtt(context.Background(), nil)
	a.AScelta = true // C1A-2: l'ha chiesta l'utente con l'interruttore della voce
	ottMu.Lock()
	defer ottMu.Unlock()
	st := caricaOtt()
	return ottimizza.Esegui(m, a, st, salvaOtt)
}

// rimettiTuttoOtt: tutte le modifiche attive (anche da "Rimetti tutto com'era" e da "Togli Tasso").
// forza=false: con un giro in corso non fa niente (lo dice).
func rimettiTuttoOtt(forza bool) ([]ottimizza.Esito, bool) {
	if !forza && ottInCorso.Load() {
		return []ottimizza.Esito{{Stato: ottimizza.VoceErrore, Motivo: msgAspettaOtt}}, false
	}
	ottMu.Lock()
	st := caricaOtt()
	n := len(st.Attive())
	ottMu.Unlock()
	if ottNonLetto.Load() { // 3.3.5: il file c'è ma non si apre: non è "niente da rimettere"
		return []ottimizza.Esito{{Stato: ottimizza.VoceErrore, Motivo: msgPrivacyNonLeggo}}, false
	}
	if n == 0 {
		return nil, true
	}
	a := ambienteRimettiOtt(context.Background(), nil)
	ottMu.Lock()
	defer ottMu.Unlock()
	st = caricaOtt()
	if ottNonLetto.Load() {
		return []ottimizza.Esito{{Stato: ottimizza.VoceErrore, Motivo: msgPrivacyNonLeggo}}, false
	}
	es, ok := ottimizza.RimettiTutto(a, st, salvaOtt)
	// fin331-17: logs\rimetti.txt, una riga per voce (id, stato, motivo)
	righe := make([]string, 0, len(es))
	for _, e := range es {
		righe = append(righe, strings.TrimSpace(e.ID+" "+e.Stato+" "+e.Motivo))
	}
	scriviRimetti("Ottimizza tutto, Rimetti tutto", ok, righe)
	return es, ok
}

// attiveOtt: quante modifiche di Ottimizza tutto ci sono da rimettere (almeno 1 se il file non si legge).
func attiveOtt() int {
	ottMu.Lock()
	defer ottMu.Unlock()
	n := len(caricaOtt().Attive())
	if n == 0 && ottNonLetto.Load() {
		return 1
	}
	return n
}

// fermaGiroOtt: ferma un giro in corso (come "Fermati") e aspetta al massimo 2 minuti che finisca.
func fermaGiroOtt() {
	if !ottInCorso.Load() {
		return
	}
	ottStop.Store(true)
	ottCancelMu.Lock()
	if ottCancel != nil {
		ottCancel()
	}
	ottCancelMu.Unlock()
	for i := 0; i < 240 && ottInCorso.Load(); i++ {
		time.Sleep(500 * time.Millisecond)
	}
}

const msgOttOccupato = "Ottimizza tutto: un altro programma tiene occupato il file con i valori di prima. Alcune impostazioni possono restare come le ha messe Tasso."

// ottSpegniTutto: "Togli Tasso dal PC" (come la Modalità riunione e il blocco del PC): rimette
// com'erano le modifiche di Ottimizza tutto e la pausa delle notifiche durante il gioco. Non blocca
// mai la disinstallazione: quello che non torna (un altro account, un valore che Windows non lascia
// rimettere, un file rovinato) va con le copie di sicurezza in Documenti e si dice (avvisi).
func ottSpegniTutto() (avvisi []string) {
	fermaGiroOtt()
	// una modalità di Tasso accesa prima torna a Normale: rimette i suoi "com'era", così Ottimizza
	// trova i suoi valori e li rimette (senza, la modalità rimetterebbe dopo quelli di Ottimizza)
	if modoTassoOtt() != "" {
		setMode("normale")
	}
	// lo stesso per il Boost con "giochi in finestra" acceso (regola "chi l'ha messo?"): prima
	// rimette la sua parte, poi Ottimizza la sua
	setMu.Lock()
	winopt := settings.GamingCmds["winopt"]
	setMu.Unlock()
	if winopt {
		gamingSet("winopt", false)
	}
	ottNotificheFine()
	updateSettings(func(s *Settings) { s.OttNotifGioco = false })
	_, ok := rimettiTuttoOtt(true)
	for n := 0; n < 5 && !ok && ottNonLetto.Load(); n++ { // file occupato (antivirus, copia di sicurezza): aspetto
		time.Sleep(time.Second)
		_, ok = rimettiTuttoOtt(true)
	}
	if !ok {
		if ottNonLetto.Load() {
			avvisi = append(avvisi, msgOttOccupato)
		} else if p, _ := fileStatoOtt(); copiaPerDocumentiOtt(p) {
			avvisi = append(avvisi, "Ottimizza tutto: alcune impostazioni non sono tornate com'erano (Windows non le lascia rimettere). Tolgo Tasso lo stesso: l'elenco con i valori di prima va con le copie di sicurezza in Documenti.")
		}
	}
	avvisi = append(avvisi, ottAltriFile()...)
	return avvisi
}

// copiaPerDocumentiOtt: una copia del file in %LOCALAPPDATA%\Tasso\backup-registro, che "Togli
// Tasso dal PC" sposta in Documenti con le altre copie di sicurezza.
func copiaPerDocumentiOtt(p string) bool {
	b, err := os.ReadFile(p)
	if err != nil {
		return false
	}
	dir := filepath.Join(appDir, "backup-registro")
	if creaCartellaApp(dir) != nil {
		return false
	}
	nome := "ottimizza-tutto-" + strings.TrimSuffix(filepath.Base(p), ".json") + "_" + time.Now().Format("20060102_150405") + ".json"
	return scriviFileApp(filepath.Join(dir, nome), b, 0o644) == nil
}

const leggimiRegOtt = "Questo file serve a rimettere com'erano le impostazioni di questo account cambiate da Ottimizza tutto di Tasso.\nIl file .reg con lo stesso nome rimette i valori che c'erano prima delle modifiche di Tasso. Attenzione: rimette quelli di prima anche se nel frattempo li hai cambiati tu. Non rifà nessuna modifica.\nCome si usa: entra in Windows con questo account, fai doppio clic sul file .reg, rispondi Sì alle domande di Windows, poi esci da Windows e rientra.\nAnimazioni e ombre delle finestre non sono in questo file (Tasso le lascia come sono). Se non ti sembrano come prima, sistemale a mano. Windows 11: Impostazioni > Accessibilità > Effetti visivi. Windows 10: Pannello di controllo > Sistema > Impostazioni di sistema avanzate > Prestazioni > Impostazioni, poi scegli \"Lascia scegliere a Windows\".\nAnche le scorciatoie da tastiera dell'accessibilità (Maiusc premuto 5 volte, Maiusc o Bloc Num tenuti premuti) non sono in questo file. Se le rivuoi: Impostazioni > Accessibilità > Tastiera, e accendi la scorciatoia di Tasti permanenti, Filtro tasti e Segnalazione tasti.\nDopo puoi cancellare tutti e due i file."

// regAltroAccountOtt: dopo Togli Tasso, per le modifiche di un altro account che Tasso non può
// raggiungere, un .reg con i valori di prima (solo HKCU, solo quelli toccati) e un .txt che spiega,
// scritti nel profilo di quell'account (Desktop, se no la sua cartella personale): lì scrivono solo
// lui, gli amministratori e SYSTEM, quindi nessun altro può cambiare il file prima del doppio clic.
// Il profilo si trova dal SID (ProfileList). Se non c'è o non è sicuro: nessun file, solo parole.
// Una copia va anche con le copie di sicurezza (in Documenti di chi toglie Tasso).
func regAltroAccountOtt(st *ottimizza.Stato, sid string) bool {
	v := ottimizza.ValoriUtente(st)
	if len(v) == 0 || sid == "" {
		return false
	}
	u := utf16.Encode([]rune(ottimizza.TestoReg(v)))
	b := make([]byte, 2, 2+2*len(u))
	b[0], b[1] = 0xFF, 0xFE
	for _, x := range u {
		b = append(b, byte(x), byte(x>>8))
	}
	nome := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) || r < 32 {
			return '-'
		}
		return r
	}, trGo("Tasso - rimetti com'era le impostazioni di questo account")) + "_" + time.Now().Format("20060102_150405") + ".reg"
	if dir := filepath.Join(appDir, "backup-registro", "altro account"); creaCartellaApp(dir) == nil {
		_ = scriviFileApp(filepath.Join(dir, nome), b, 0o644)
	}
	d := cartellaProfiloOtt(sid)
	if d == "" {
		return false
	}
	nuovo := func(f string, dati []byte) bool {
		h, err := os.OpenFile(f, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) // mai un file che c'è già
		if err != nil {
			return false
		}
		_, err = h.Write(dati)
		if e := h.Close(); err == nil {
			err = e
		}
		if err != nil {
			_ = os.Remove(f)
		}
		return err == nil
	}
	if !nuovo(filepath.Join(d, nome), b) {
		return false
	}
	_ = nuovo(filepath.Join(d, strings.TrimSuffix(nome, ".reg")+".txt"), []byte("\ufeff"+strings.ReplaceAll(trGo(leggimiRegOtt), "\n", "\r\n")))
	return true
}

// cartellaProfiloOtt: Desktop (o, se no, la cartella personale) dell'account con questo SID, solo
// se è una cartella vera (non un collegamento o una giunzione) e se proprietario e permessi sono
// quelli di un profilo (ottimizza.CartellaProfiloSicura). "" = non scrivo niente.
func cartellaProfiloOtt(sid string) string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion\ProfileList\`+sid, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	p, _, err := k.GetStringValue("ProfileImagePath")
	k.Close()
	if err != nil || p == "" {
		return ""
	}
	if x, e := registry.ExpandString(p); e == nil {
		p = x
	}
	p = filepath.Clean(p)
	if !filepath.IsAbs(p) || strings.HasPrefix(p, `\\`) {
		return "" // mai un profilo in rete
	}
	sicura := func(d string) bool {
		fi, e := os.Lstat(d)
		if e != nil || èLink(fi) || !fi.IsDir() {
			return false
		}
		owner, scr, ok := permessiCartellaOtt(d)
		return ok && ottimizza.CartellaProfiloSicura(owner, scr, sid)
	}
	if !sicura(p) {
		return ""
	}
	if dt := filepath.Join(p, "Desktop"); sicura(dt) {
		return dt
	}
	return p
}

// permessiCartellaOtt: proprietario e SID che possono scrivere nella cartella (diritti di
// scrittura, permessi che valgono per la cartella stessa). ok=false se non si capisce.
func permessiCartellaOtt(p string) (owner string, scrittori []string, ok bool) {
	sd, err := windows.GetNamedSecurityInfo(p, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return "", nil, false
	}
	o, _, err := sd.Owner()
	if err != nil || o == nil {
		return "", nil, false
	}
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil {
		return "", nil, false // nessun elenco = tutti possono tutto
	}
	for i := uint32(0); i < uint32(dacl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if windows.GetAce(dacl, i, &ace) != nil || ace == nil {
			return "", nil, false
		}
		if ace.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0 {
			continue
		}
		switch ace.Header.AceType {
		case windows.ACCESS_DENIED_ACE_TYPE, 6, 10, 12:
			continue
		case windows.ACCESS_ALLOWED_ACE_TYPE, 9:
		default:
			return "", nil, false
		}
		if uint32(ace.Mask)&dirittiScrittura == 0 {
			continue
		}
		scrittori = append(scrittori, (*windows.SID)(unsafe.Pointer(&ace.SidStart)).String())
	}
	return o.String(), scrittori, true
}

// ottAltriFile: i file di stato e delle notifiche diversi da quello dell'utente di adesso (un
// altro account del PC, un account cancellato, un giro fatto senza permessi in un'altra cartella).
// Le modifiche di tutto il PC (HKLM, piano energetico) le rimetto io; quelle di un altro account
// non le posso raggiungere: il file va con le copie di sicurezza e lo dico. Mai un blocco.
func ottAltriFile() []string {
	var avvisi []string
	mio, _ := fileStatoOtt()
	type file struct {
		p        string
		protetto bool
	}
	var l []file
	if d := scriptDir(); d != "" {
		f, _ := filepath.Glob(filepath.Join(d, "ottimizza", "*.json"))
		for _, x := range f {
			l = append(l, file{x, true})
		}
	}
	f, _ := filepath.Glob(filepath.Join(appDir, "ottimizza", "*.json"))
	for _, x := range f {
		l = append(l, file{x, false})
	}
	altri, illeggibili, conReg, senzaReg := 0, 0, 0, 0
	for _, x := range l {
		base := filepath.Base(x.p)
		if strings.EqualFold(x.p, mio) || strings.HasPrefix(base, "notifiche-") && strings.EqualFold(x.p, fileNotificheOtt()) {
			continue
		}
		if strings.HasPrefix(base, "notifiche-") {
			// pausa delle notifiche di un altro account: si riaccendono quando quell'account riapre Tasso
			if copiaPerDocumentiOtt(x.p) {
				altri++
			}
			continue
		}
		if !strings.HasPrefix(base, "stato-") {
			continue
		}
		if strings.Contains(base, "illeggibile") {
			if copiaPerDocumentiOtt(x.p) {
				illeggibili++
			}
			continue
		}
		st, _, err := leggiStatoFile(x.p, x.protetto, x.protetto)
		if err != nil {
			if copiaPerDocumentiOtt(x.p) {
				illeggibili++
			}
			continue
		}
		if len(st.Attive()) == 0 {
			continue
		}
		// solo le modifiche di tutto il PC: quelle dell'utente sono di un altro account
		a := ambienteRimettiOtt(context.Background(), nil)
		a.PC.AltroUtente = true
		salva := func(s *ottimizza.Stato) error {
			b, err := s.Codifica()
			if err != nil {
				return err
			}
			return scriviSicuroOtt(x.p, b, x.protetto)
		}
		ottimizza.RimettiTutto(a, st, salva)
		if len(st.Attive()) > 0 {
			if copiaPerDocumentiOtt(x.p) {
				altri++
			}
			if regAltroAccountOtt(st, ottimizza.SIDDaFileStato(base)) {
				conReg++
			} else if len(ottimizza.ValoriUtente(st)) > 0 {
				senzaReg++
			}
		}
	}
	if conReg > 0 {
		avvisi = append(avvisi, "Ottimizza tutto: alcune impostazioni di un altro account del PC non sono tornate com'erano (Tasso non può cambiare le impostazioni di un altro account). Per rimetterle: entra in Windows con quell'account, fai doppio clic sul file \"Tasso - rimetti com'era…\" che trovi sul suo Desktop, rispondi Sì, poi esci e rientra. Se non lo trovi sul Desktop (succede se il Desktop è in OneDrive), guarda nella cartella personale di quell'account: in Esplora file, Disco locale (C:) > Utenti > nome dell'account, e lì nella cartella Desktop.")
	}
	if senzaReg > 0 {
		avvisi = append(avvisi, "Ottimizza tutto: alcune impostazioni di un altro account del PC non sono tornate com'erano e non ho potuto lasciare un file nella sua cartella. Per rimetterle: entra in Windows con quell'account e, in Impostazioni, riaccendi a mano quello che serve (accelerazione del mouse, scorciatoie di accessibilità della tastiera, suoni delle notifiche, consigli e pubblicità di Windows). L'elenco con i valori di prima va con le copie di sicurezza in Documenti.")
	}
	if conReg == 0 && senzaReg == 0 && altri > 0 {
		avvisi = append(avvisi, "Ottimizza tutto: alcune impostazioni di un altro account del PC non sono tornate com'erano (Tasso non può cambiare le impostazioni di un altro account). Tolgo Tasso lo stesso: l'elenco va con le copie di sicurezza in Documenti.")
	}
	if illeggibili > 0 {
		avvisi = append(avvisi, "Ottimizza tutto: un file con le impostazioni di prima era rovinato. Tolgo Tasso lo stesso: il file va con le copie di sicurezza in Documenti.")
	}
	return avvisi
}

// Perché qualche modifica non è tornata com'era con "Rimetti tutto" (F04-2): il motivo vero e cosa
// fare. Le altre modifiche intanto sono tornate com'erano (RimettiTutto va avanti con tutte).
const (
	msgOttRestaModo  = "Ottimizza tutto: ho rimesso com'era il resto, ma le impostazioni che gestisce la modalità di Tasso accesa (Gaming, FPS, Film o Silenziosa) restano come sono. Torna alla modalità Normale e poi rimetti di nuovo com'era."
	msgOttRestaBoost = "Ottimizza tutto: ho rimesso com'era il resto, ma \"Ottimizzazioni per i giochi in finestra\" resta accesa perché la tiene il Boost. Spegni \"giochi in finestra\" nel Boost e poi rimetti di nuovo com'era."
	msgOttNonTutto   = "Ottimizza tutto: non sono riuscito a rimettere tutto com'era. Riprova tra poco dalla pagina Ottimizza tutto."
	msgAspettaOtt    = "Aspetta che Ottimizza tutto finisca, poi riprova."
)

// msgRestaOtt: il messaggio per "Rimetti tutto" quando qualcosa non è tornato.
func msgRestaOtt(es []ottimizza.Esito) []string {
	var out []string
	modo, boost, altro := false, false, false
	for _, e := range es {
		if e.Stato != ottimizza.VoceErrore {
			continue
		}
		switch e.Motivo {
		case ottimizza.MsgModoRimetti:
			modo = true
		case ottimizza.MsgBoostRimetti:
			boost = true
		case msgAspettaOtt, msgPrivacyNonLeggo:
			return []string{e.Motivo}
		default:
			altro = true
		}
	}
	if modo {
		out = append(out, msgOttRestaModo)
	}
	if boost {
		out = append(out, msgOttRestaBoost)
	}
	if altro || len(out) == 0 {
		out = append(out, msgOttNonTutto)
	}
	return out
}

// msgRimettiOtt: per "Rimetti tutto com'era" delle Impostazioni.
func msgRimettiOtt() ([]string, bool) {
	es, ok := rimettiTuttoOtt(false)
	if len(es) == 0 {
		return nil, true
	}
	if !ok {
		return msgRestaOtt(es), false
	}
	return []string{"Ottimizza tutto: modifiche rimesse com'erano."}, true
}

// ---------------- Notifiche in pausa durante il gioco ----------------

// Con "notifiche in pausa durante il gioco" accesa (e Tasso acceso), quando parte un gioco Tasso
// spegne i fumetti delle notifiche e li riaccende un minuto dopo la fine della partita. Com'era
// prima sta sempre nello stesso posto, %LOCALAPPDATA%\Tasso\ottimizza\notifiche-<utente>.json
// (con o senza permessi), scritto prima del cambio: se Tasso o il PC si spengono a partita in
// corso, alla prossima apertura Tasso rimette com'era. Il file contiene solo "com'era" (none o 1):
// qualsiasi altra cosa riaccende i fumetti, mai spenti per sempre.
// Se la modalità di Tasso per i giochi (Gaming, FPS, Film) è già accesa, le notifiche le mette lei.

const chiaveToastOtt = `Software\Microsoft\Windows\CurrentVersion\PushNotifications`

func fileNotificheOtt() string {
	return filepath.Join(appDir, "ottimizza", "notifiche-"+sidOtt()+".json")
}

var ottNotifMu sync.Mutex

// ottNotificheInizio: spegne i fumetti per la partita (se erano accesi).
func ottNotificheInizio() {
	// 3.3.5: mai mentre una modalità cambia: il suo script salverebbe i fumetti spenti come "tuoi", e tornando a
	// Normale resterebbero spenti. E la modalità può essere cambiata da quando la guardia l'ha letta.
	if !modeMu.TryLock() {
		return
	}
	defer modeMu.Unlock()
	setMu.Lock()
	modo, on := settings.Mode, settings.OttNotifGioco && !settings.Paused
	setMu.Unlock()
	if !on || modo == "gaming" || modo == "fps" || modo == "film" {
		return
	}
	ottNotifMu.Lock()
	defer ottNotifMu.Unlock()
	if chiusuraPartita.Load() {
		return // Tasso si sta chiudendo e li ha appena riaccesi: nessuno li riaccenderebbe più
	}
	if altroUtenteOtt() {
		return // i fumetti sono dell'utente collegato, non dell'account di Tasso
	}
	if riunioneModo.Riunione() {
		return // correzioni-5 (F5-UB-01): la Modalità riunione sta salvando o rimettendo i fumetti
	}
	f := fileNotificheOtt()
	if _, err := os.Stat(f); err == nil {
		return // già in pausa
	}
	v, ok := regDword(registry.CURRENT_USER, chiaveToastOtt, "ToastEnabled")
	if ok && v == 0 {
		return // già spenti (da te o da un'altra parte di Tasso): non li tocco
	}
	prima := "none"
	if ok {
		prima = fmt.Sprint(v)
	}
	b, _ := json.Marshal(map[string]string{"prima": prima, "at": time.Now().Format(time.RFC3339)})
	_ = creaCartellaApp(filepath.Dir(f))
	if scriviSicuroOtt(f, b, false) != nil {
		return // senza il file non cambio niente
	}
	if setDword(registry.CURRENT_USER, chiaveToastOtt, "ToastEnabled", 0) != nil {
		_ = togliFileApp(f)
		return
	}
	// 3.3.5: PC spento (o corrente mancata) a partita in corso, senza "Avvia con Windows": la voce del prossimo
	// accesso riapre Tasso, che riaccende le notifiche. A fine partita ottNotificheFine la toglie.
	go func() { defer guard("runonce-notifiche"); rimettiAlProssimoAccesso() }()
}

// notificheDiPrima: com'erano i fumetti prima della pausa per una partita ("none" o "1"). false = nessuna pausa.
func notificheDiPrima() (string, bool) {
	b, err := leggiFileApp(fileNotificheOtt())
	if err != nil {
		return "", false
	}
	var s struct {
		Prima string `json:"prima"`
	}
	if json.Unmarshal(b, &s) != nil || (s.Prima != "none" && s.Prima != "1") {
		return "1", true // file rovinato: accesi, come fa ottNotificheFine
	}
	return s.Prima, true
}

// notificheInPausaOtt: i fumetti sono spenti per una partita e vanno ancora rimessi.
func notificheInPausaOtt() bool {
	_, err := os.Stat(fileNotificheOtt())
	return err == nil
}

// ottNotificheFine: rimette i fumetti com'erano, solo se sono ancora spenti come li ha messi Tasso.
// Guarda anche il posto della prima versione (lavoro\ottimizza).
func ottNotificheFine() {
	ottNotifMu.Lock()
	defer ottNotifMu.Unlock()
	files := []string{fileNotificheOtt()}
	if d := scriptDir(); d != "" {
		files = append(files, filepath.Join(d, "ottimizza", "notifiche-"+sidOtt()+".json"))
	}
	for i, f := range files {
		var b []byte
		var err error
		if i == 0 {
			b, err = leggiFileApp(f) // cartella dell'utente: niente collegamenti
		} else {
			b, err = os.ReadFile(f) // cartella protetta (solo amministratori)
		}
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			b = nil // illeggibile: "prima" vuoto = riaccendo i fumetti, mai spenti per sempre
		}
		var s struct {
			Prima string `json:"prima"`
		}
		_ = json.Unmarshal(b, &s)
		v, ok := regDword(registry.CURRENT_USER, chiaveToastOtt, "ToastEnabled")
		switch ottimizza.NotificheDaRimettere(s.Prima, v, ok) {
		case "cancella":
			regDel(registry.CURRENT_USER, chiaveToastOtt, "ToastEnabled")
		case "accendi":
			_ = setDword(registry.CURRENT_USER, chiaveToastOtt, "ToastEnabled", 1)
		}
		_ = togliFileApp(f) // in appDir senza seguire giunzioni; nella cartella protetta è os.Remove
		_ = togliFileApp(f + ".prima")
		if i == 0 {
			go func() { defer guard("runonce-notifiche"); rimettiAlProssimoAccesso() }() // se non resta altro toglie la voce
		}
	}
}

// ottGuardiaGiochi: gira dentro Tasso. Ogni 10 secondi guarda se c'è un gioco aperto.
func ottGuardiaGiochi() {
	defer guard("ottimizza:guardia-giochi")
	time.Sleep(30 * time.Second)
	if runningGame() == "" {
		ottNotificheFine() // pausa rimasta da un Tasso chiuso a partita in corso
	}
	senza := 0
	for {
		time.Sleep(10 * time.Second)
		// V1 (3.3.3): ogni giro ha il suo guard: un panic in un giro non ferma più per sempre la guardia
		// (con la pausa delle notifiche accesa, le notifiche restavano spente fino al riavvio di Tasso)
		ottGuardiaGiro(&senza)
	}
}

// ottGuardiaGiro: un giro di ottGuardiaGiochi (ogni 10 s).
func ottGuardiaGiro(senza *int) {
	defer guard("ottimizza:guardia-giochi-giro")
	if modeMu.TryLock() { // mai mentre una modalità cambia
		func() { defer modeMu.Unlock(); alimentazioneSospesaOra() }() // 3.3.5 (alimentazione_sospesa.go)
	}
	setMu.Lock()
	on, modo, spento := settings.OttNotifGioco, settings.Mode, settings.Paused
	setMu.Unlock()
	if !on || spento {
		ottNotificheFine()
		return
	}
	if runningGame() != "" {
		*senza = 0
		if modo != "gaming" && modo != "fps" && modo != "film" {
			ottNotificheInizio()
		}
		return
	}
	*senza++
	if *senza >= 6 { // un minuto senza giochi aperti
		ottNotificheFine()
	}
}

// ---------------- Collegamenti con la finestra ----------------

func bindOttimizza(w webview2.WebView) {
	// goOttSalta, goOttFerma e goOttInfo sono Subito: vedi init() in dock_dati.go
	_ = w.Bind("goOttInfo", func() map[string]interface{} { return infoOtt() })
	_ = w.Bind("goOttAvvia", func(modo string) string {
		if modo != ottimizza.ModoGioco && modo != ottimizza.ModoUfficio {
			return "no"
		}
		if isRunning() || ottInCorso.Load() {
			return "busy"
		}
		return async("ottimizza", func() { giroOtt(modo) })
	})
	_ = w.Bind("goOttSalta", func() string { ottSkip.Store(true); return "ok" })
	_ = w.Bind("goOttFerma", func() string {
		ottStop.Store(true)
		ottCancelMu.Lock()
		if ottCancel != nil {
			ottCancel()
		}
		ottCancelMu.Unlock()
		return "ok"
	})
	_ = w.Bind("goOttRimetti", func(id string) string {
		return async("ottimizza-rimetti", func() {
			e := rimettiOtt(id)
			if !ottInCorso.Load() {
				togliFotoSoloOtt() // P3
			}
			// P3: se era l'ultima modifica, la foto fatta da Ottimizza non serve più
			emit("onOttRimesso", map[string]interface{}{"esito": e, "info": infoOtt()})
		})
	})
	_ = w.Bind("goOttApplica", func(id string) string {
		return async("ottimizza-rimetti", func() {
			e := applicaUnaOtt(id)
			emit("onOttRimesso", map[string]interface{}{"esito": e, "info": infoOtt()})
		})
	})
	_ = w.Bind("goOttRimettiTutto", func() string {
		return async("ottimizza-rimetti", func() {
			es, ok := rimettiTuttoOtt(false)
			if ok && !ottInCorso.Load() {
				togliFotoSoloOtt() // P3: "Torna indietro" non mostra più "Impostazioni di Windows"
			}
			emit("onOttRimesso", map[string]interface{}{"tutto": true, "ok": ok, "n": len(es), "esiti": es, "info": infoOtt()})
		})
	})
	_ = w.Bind("goOttAccensione", func() string {
		return async("ottimizza-acc", func() {
			if accensioneDopoOtt() {
				emit("onOttAggiornato", infoOtt())
			}
		})
	})
	_ = w.Bind("goOttSalva", func(dataURL, forma string) string { return salvaBigliettoOtt(dataURL, forma) })
}

// salvaBigliettoOtt: Immagini\Tasso\ottimizza-tasso-AAAA-MM-GG-hhmm.png, poi apre la cartella.
func salvaBigliettoOtt(dataURL, forma string) string {
	b, _, err := pngDaDataURL(dataURL)
	if err != nil {
		return "no"
	}
	dir, err := windows.KnownFolderPath(windows.FOLDERID_Pictures, 0)
	if err != nil || dir == "" {
		return "no"
	}
	// Immagini si può spostare da HKCU: la cartella e il file li crea scriviNuovoUtente (file_sicuro.go),
	// senza seguire giunzioni e mai sopra un file che c'è già.
	dir = filepath.Join(dir, "Tasso")
	base := "ottimizza-tasso-" + time.Now().Format("2006-01-02-1504")
	if forma == "verticale" {
		base += "-verticale"
	}
	p := filepath.Join(dir, base+".png")
	for i := 2; i < 100; i++ {
		if _, err := os.Stat(p); err != nil {
			break
		}
		p = filepath.Join(dir, fmt.Sprintf("%s-%d.png", base, i))
	}
	if scriviNuovoUtente(p, b) != nil {
		return "no"
	}
	openFolderOf(p)
	return "ok"
}

// ottAllAvvio: all'apertura di Tasso. Guardia delle notifiche durante il gioco e, in Ufficio,
// l'accensione "dopo" (Windows la scrive qualche minuto dopo la riaccensione del PC).
func ottAllAvvio() {
	defer guard("ottimizza:avvio")
	go ottGuardiaGiochi()
	for i := 0; i < 8; i++ {
		time.Sleep(4 * time.Minute)
		ottMu.Lock()
		st := caricaOtt()
		ottMu.Unlock()
		r := st.Risultati[ottimizza.ModoUfficio]
		if r == nil || !r.AccInAttesa {
			return
		}
		if accensioneDopoOtt() {
			emit("onOttAggiornato", infoOtt())
			return
		}
	}
}
