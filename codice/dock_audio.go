//go:build amd64

package main

// Tasso Dock: volume per app (gioco, Discord, Spotify…), microfono muto al volo e uscita audio
// (cuffie o casse).
//
// Lo fa Windows stesso (Core Audio, le stesse cose del "Mixer volume"), chiamato direttamente da
// Tasso con le interfacce COM di Windows. Fino al 2 dicembre 2026 lo faceva un PowerShell nascosto
// che compilava codice C# al volo (Add-Type): gli antivirus lo guardano con sospetto, e adesso non
// c'è più. Tasso non tocca l'audio dei programmi in altro modo e non registra niente.

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"tasso/dock"
)

var (
	clsidMMDeviceEnumerator = windows.GUID{Data1: 0xBCDE0395, Data2: 0xE52F, Data3: 0x467C, Data4: [8]byte{0x8E, 0x3D, 0xC4, 0x57, 0x92, 0x91, 0x69, 0x2E}}
	iidIMMDeviceEnumerator  = windows.GUID{Data1: 0xA95664D2, Data2: 0x9614, Data3: 0x4F35, Data4: [8]byte{0xA7, 0x46, 0xDE, 0x8D, 0xB6, 0x36, 0x17, 0xE6}}
	iidIAudioSessionMgr2    = windows.GUID{Data1: 0x77AA99A0, Data2: 0x1BD6, Data3: 0x484F, Data4: [8]byte{0x8B, 0xC7, 0x2C, 0x65, 0x4C, 0x9A, 0x9B, 0x6F}}
	iidIAudioSessionCtl2    = windows.GUID{Data1: 0xBFB7FF88, Data2: 0x7239, Data3: 0x4FC9, Data4: [8]byte{0x8F, 0xA2, 0x07, 0xC9, 0x50, 0xBE, 0x9C, 0x6D}}
	iidISimpleAudioVolume   = windows.GUID{Data1: 0x87CE5498, Data2: 0x68D6, Data3: 0x44E5, Data4: [8]byte{0x92, 0x15, 0x6D, 0xA4, 0x7E, 0xF8, 0x83, 0xD8}}
	iidIAudioEndpointVolume = windows.GUID{Data1: 0x5CDF2C82, Data2: 0x841E, Data3: 0x4546, Data4: [8]byte{0x97, 0x22, 0x0C, 0xF7, 0x40, 0x78, 0x22, 0x9A}}
	// "Uscita predefinita" come nelle Impostazioni audio di Windows (lo stesso che usano SoundSwitch,
	// EarTrumpet e il modulo AudioDeviceCmdlets): IPolicyConfig del servizio audio di Windows
	clsidPolicyConfigClient = windows.GUID{Data1: 0x870AF99C, Data2: 0x171D, Data3: 0x4F9E, Data4: [8]byte{0xAF, 0x0D, 0xE6, 0x3D, 0xF4, 0x0C, 0x2B, 0xC9}}
	iidIPolicyConfig        = windows.GUID{Data1: 0xF8679F50, Data2: 0x850A, Data3: 0x41CF, Data4: [8]byte{0x9C, 0x72, 0x43, 0x0F, 0x29, 0x02, 0x90, 0xC8}}
	// PKEY_Device_FriendlyName
	pkeyNomeDispositivo = struct {
		fmtid windows.GUID
		pid   uint32
	}{windows.GUID{Data1: 0xA45C254E, Data2: 0xDF1C, Data3: 0x4EFD, Data4: [8]byte{0x80, 0x20, 0x67, 0xD1, 0x46, 0xA8, 0x50, 0xE0}}, 14}

	pAudioCoUninit      = ole32.NewProc("CoUninitialize")
	pAudioTaskMemFree   = ole32.NewProc("CoTaskMemFree")
	pAudioPropVarClear  = ole32.NewProc("PropVariantClear")
	errAudioNessunMic   = errors.New("nessun microfono acceso")
	errAudioNonRisponde = errors.New("Windows non risponde")
)

// Tabelle delle funzioni (0-2 sono di IUnknown):
//   IMMDeviceEnumerator:     3 EnumAudioEndpoints, 4 GetDefaultAudioEndpoint
//   IMMDeviceCollection:     3 GetCount, 4 Item
//   IMMDevice:               3 Activate, 4 OpenPropertyStore, 5 GetId
//   IPropertyStore:          5 GetValue
//   IAudioSessionManager2:   5 GetSessionEnumerator
//   IAudioSessionEnumerator: 3 GetCount, 4 GetSession
//   IAudioSessionControl2:   3 GetState, 14 GetProcessId
//   ISimpleAudioVolume:      3 SetMasterVolume, 4 GetMasterVolume, 5 SetMute, 6 GetMute
//   IAudioEndpointVolume:    14 SetMute, 15 GetMute
//   IPolicyConfig:           13 SetDefaultEndpoint
// I float passano nei registri come gli interi: Go li copia anche nei registri XMM (x64).

const (
	eRender        = 0
	eCapture       = 1
	statoAttivo    = 1  // DEVICE_STATE_ACTIVE
	clsctxTutti    = 23 // CLSCTX_ALL
	sessScaduta    = 2  // AudioSessionStateExpired
	audioMaxUscite = 12
)

// audioUnoAllaVolta: un comando alla volta, così due tocchi veloci non si accavallano.
var audioUnoAllaVolta = make(chan struct{}, 1)

// audioFiliPersi: i fili COM rimasti bloccati dentro Windows (servizio audio che si riavvia, driver
// delle cuffie piantato). Allo scadere del tempo il filo bloccato si lascia andare e il gettone torna
// libero, così il comando dopo apre un filo nuovo con un COM nuovo (prima l'audio dell'isola restava
// "Windows non risponde" fino al riavvio di Tasso). Al massimo audioMaxFiliPersi fili persi insieme:
// oltre, si aspetta che uno finisca (niente fili che si accumulano per sempre).
var audioFiliPersi atomic.Int32

const audioMaxFiliPersi = 3

// conAudio fa f in un filo del sistema con COM acceso, e aspetta al massimo "attesa": se Windows non
// risponde (servizio audio bloccato) l'isola non si ferma, dice "Windows non risponde".
// Il risultato passa solo dal canale: se il tempo scade, quello che f scrive dopo non lo legge
// nessuno (niente due fili sulla stessa variabile).
func conAudio[T any](attesa time.Duration, f func() (T, error)) (T, error) {
	var zero T
	select {
	case audioUnoAllaVolta <- struct{}{}:
	case <-time.After(attesa):
		return zero, errAudioNonRisponde // il comando di prima è ancora bloccato
	}
	type esito struct {
		v   T
		err error
	}
	fatto := make(chan esito, 1)
	// chi libera il gettone: il filo quando finisce, oppure chi aspetta allo scadere (filo perso)
	var mu sync.Mutex
	finito, perso := false, false
	go func() {
		defer func() {
			mu.Lock()
			finito = true
			p := perso
			mu.Unlock()
			if p {
				audioFiliPersi.Add(-1) // il gettone l'ha già liberato chi aspettava
			} else {
				<-audioUnoAllaVolta
			}
		}()
		defer func() {
			if r := recover(); r != nil {
				scriviAvvio(fmt.Sprintf("Tasso Dock, audio: errore interno %v", r))
				fatto <- esito{zero, fmt.Errorf("errore interno")}
			}
		}()
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		// COINIT_MULTITHREADED. Se il filo era già acceso in un altro modo (RPC_E_CHANGED_MODE) le
		// chiamate funzionano lo stesso, ma CoUninitialize non va fatto.
		hr, _, _ := pCoInitializeEx.Call(0, 0)
		if hrOK(hr) {
			defer pAudioCoUninit.Call()
		}
		v, err := f()
		fatto <- esito{v, err}
	}()
	select {
	case e := <-fatto:
		return e.v, e.err
	case <-time.After(attesa):
		mu.Lock()
		if !finito && audioFiliPersi.Load() < audioMaxFiliPersi {
			perso = true
			audioFiliPersi.Add(1)
			<-audioUnoAllaVolta // il gettone è di questo comando: torna libero subito
			scriviAvvio("Tasso Dock, audio: Windows non ha risposto in tempo, il prossimo comando riparte da capo")
		}
		mu.Unlock()
		return zero, errAudioNonRisponde
	}
}

func erroreHR(cosa string, hr uintptr) error {
	return fmt.Errorf("%s (0x%08X)", cosa, uint32(hr))
}

func audioEnumeratore() (comObj, error) {
	var e comObj
	hr, _, _ := pCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidMMDeviceEnumerator)), 0, clsctxTutti,
		uintptr(unsafe.Pointer(&iidIMMDeviceEnumerator)), uintptr(unsafe.Pointer(&e)))
	if !hrOK(hr) || e == 0 {
		return 0, erroreHR("audio di Windows non raggiungibile", hr)
	}
	return e, nil
}

// audioDispositivi: i dispositivi accesi (flow = eRender casse/cuffie, eCapture microfoni), da
// rilasciare uno per uno.
func audioDispositivi(e comObj, flow uintptr) ([]comObj, error) {
	var c comObj
	hr, _, _ := syscall.SyscallN(metodo(e, 3), uintptr(e), flow, statoAttivo, uintptr(unsafe.Pointer(&c)))
	if !hrOK(hr) || c == 0 {
		return nil, erroreHR("Windows non ha dato i dispositivi audio", hr)
	}
	defer c.release()
	var n uint32
	if hr, _, _ = syscall.SyscallN(metodo(c, 3), uintptr(c), uintptr(unsafe.Pointer(&n))); !hrOK(hr) {
		return nil, erroreHR("Windows non ha dato i dispositivi audio", hr)
	}
	out := []comObj{}
	for i := uint32(0); i < n && i < 32; i++ {
		var d comObj
		if hr, _, _ = syscall.SyscallN(metodo(c, 4), uintptr(c), uintptr(i), uintptr(unsafe.Pointer(&d))); hrOK(hr) && d != 0 {
			out = append(out, d)
		}
	}
	return out, nil
}

func rilasciaTutti(l []comObj) {
	for _, o := range l {
		o.release()
	}
}

// audioAttiva: IMMDevice::Activate (da rilasciare), o 0.
func audioAttiva(d comObj, iid *windows.GUID) comObj {
	var o comObj
	if hr, _, _ := syscall.SyscallN(metodo(d, 3), uintptr(d), uintptr(unsafe.Pointer(iid)), clsctxTutti, 0, uintptr(unsafe.Pointer(&o))); !hrOK(hr) {
		return 0
	}
	return o
}

// stringaCOM: legge e libera una stringa data da Windows (CoTaskMemAlloc).
func stringaCOM(p uintptr) string {
	if p == 0 {
		return ""
	}
	s := windows.UTF16PtrToString((*uint16)(puntatore(p)))
	pAudioTaskMemFree.Call(p)
	return s
}

func audioIDDi(d comObj) string {
	var p uintptr
	if hr, _, _ := syscall.SyscallN(metodo(d, 5), uintptr(d), uintptr(unsafe.Pointer(&p))); !hrOK(hr) {
		return ""
	}
	return stringaCOM(p)
}

// propVariant: PROPVARIANT di 24 byte (x64).
type propVariant struct {
	vt  uint16
	_   [3]uint16
	val uintptr
	_   uintptr
}

func audioNomeDi(d comObj) string {
	var ps comObj
	if hr, _, _ := syscall.SyscallN(metodo(d, 4), uintptr(d), 0, uintptr(unsafe.Pointer(&ps))); !hrOK(hr) || ps == 0 { // STGM_READ
		return ""
	}
	defer ps.release()
	var v propVariant
	if hr, _, _ := syscall.SyscallN(metodo(ps, 5), uintptr(ps), uintptr(unsafe.Pointer(&pkeyNomeDispositivo)), uintptr(unsafe.Pointer(&v))); !hrOK(hr) {
		return ""
	}
	n := ""
	if v.vt == 31 && v.val != 0 { // VT_LPWSTR
		n = windows.UTF16PtrToString((*uint16)(puntatore(v.val)))
	}
	pAudioPropVarClear.Call(uintptr(unsafe.Pointer(&v)))
	return n
}

func audioPredefinito(e comObj, flow, ruolo uintptr) string {
	var d comObj
	if hr, _, _ := syscall.SyscallN(metodo(e, 4), uintptr(e), flow, ruolo, uintptr(unsafe.Pointer(&d))); !hrOK(hr) || d == 0 {
		return ""
	}
	defer d.release()
	return audioIDDi(d)
}

// nomeProcesso: il nome del programma (senza .exe), come il "Nome" di Gestione attività.
func nomeProcesso(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_PATH*2)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) != nil {
		return ""
	}
	b := filepath.Base(windows.UTF16ToString(buf[:n]))
	return strings.TrimSuffix(b, filepath.Ext(b))
}

type dkSessione struct {
	Pid  uint32
	Nome string
	Vol  float64
	Muto bool
}

// audioSessioni passa ogni sessione audio viva di ogni uscita accesa (Discord sulle cuffie e il
// gioco sulle casse) a f, con il suo volume (ISimpleAudioVolume) e il programma.
func audioSessioni(f func(pid uint32, vol comObj)) error {
	e, err := audioEnumeratore()
	if err != nil {
		return err
	}
	defer e.release()
	usc, err := audioDispositivi(e, eRender)
	if err != nil {
		return err
	}
	defer rilasciaTutti(usc)
	for _, d := range usc {
		m := audioAttiva(d, &iidIAudioSessionMgr2)
		if m == 0 {
			continue
		}
		var en comObj
		if hr, _, _ := syscall.SyscallN(metodo(m, 5), uintptr(m), uintptr(unsafe.Pointer(&en))); !hrOK(hr) || en == 0 {
			m.release()
			continue
		}
		var n int32
		syscall.SyscallN(metodo(en, 3), uintptr(en), uintptr(unsafe.Pointer(&n)))
		for i := int32(0); i < n && i < 128; i++ {
			var s comObj
			if hr, _, _ := syscall.SyscallN(metodo(en, 4), uintptr(en), uintptr(i), uintptr(unsafe.Pointer(&s))); !hrOK(hr) || s == 0 {
				continue
			}
			s2 := interfaccia(s, &iidIAudioSessionCtl2)
			s.release()
			if s2 == 0 {
				continue
			}
			var pid uint32
			var st int32
			syscall.SyscallN(metodo(s2, 14), uintptr(s2), uintptr(unsafe.Pointer(&pid)))
			syscall.SyscallN(metodo(s2, 3), uintptr(s2), uintptr(unsafe.Pointer(&st)))
			if pid != 0 && st != sessScaduta { // suoni di sistema, sessioni scadute
				if v := interfaccia(s2, &iidISimpleAudioVolume); v != 0 {
					f(pid, v)
					v.release()
				}
			}
			s2.release()
		}
		en.release()
		m.release()
	}
	return nil
}

func audioElenco() ([]dkSessione, error) {
	return conAudio(8*time.Second, func() ([]dkSessione, error) {
		var l []dkSessione
		err := audioSessioni(func(pid uint32, v comObj) {
			nome := nomeProcesso(pid)
			if nome == "" {
				return // programma già chiuso
			}
			var vol float32
			var muto int32
			syscall.SyscallN(metodo(v, 4), uintptr(v), uintptr(unsafe.Pointer(&vol)))
			syscall.SyscallN(metodo(v, 6), uintptr(v), uintptr(unsafe.Pointer(&muto)))
			l = append(l, dkSessione{Pid: pid, Nome: nome, Vol: math.Round(float64(vol)*1000) / 1000, Muto: muto != 0})
		})
		return l, err
	})
}

// audioImposta: volume di tutte le sessioni di un programma. Conta solo se Windows ha accettato
// davvero (sessione scaduta, cuffie staccate: errore).
func audioImposta(pid uint32, vol float64) (bool, error) {
	livello := uintptr(math.Float32bits(float32(math.Max(0, math.Min(1, vol))))) // va in XMM1
	return conAudio(5*time.Second, func() (bool, error) {
		fatto, trovata := false, false
		var ctx windows.GUID // GUID_NULL: nessun evento "chi ha cambiato"
		err := audioSessioni(func(p uint32, v comObj) {
			if p != pid {
				return
			}
			trovata = true
			if hr, _, _ := syscall.SyscallN(metodo(v, 3), uintptr(v), livello, uintptr(unsafe.Pointer(&ctx))); !hrOK(hr) {
				return
			}
			if vol > 0 {
				if hr, _, _ := syscall.SyscallN(metodo(v, 5), uintptr(v), 0, uintptr(unsafe.Pointer(&ctx))); !hrOK(hr) {
					return
				}
			}
			fatto = true
		})
		if err != nil {
			return false, err
		}
		if trovata && !fatto {
			return false, fmt.Errorf("Windows non ha accettato il volume")
		}
		return fatto, nil
	})
}

// micMutiDaTasso: gli ID dei microfoni che "Spegni il microfono" ha messo muti (erano accesi).
// "Microfono" toglie il muto solo a questi: un microfono che avevi messo muto tu (la webcam, il
// Missaggio stereo) resta muto. 3.3.3 (G2-N5): salvati anche in settings.json (MicMuti), così dopo
// un riavvio di Tasso "Microfono" riaccende proprio quelli (prima solo il predefinito di Windows, e
// gli altri restavano muti per sempre).
var (
	micMuMuti      sync.Mutex
	micMutiDaTasso map[string]bool
	micMutiLetti   bool // micMutiDaTasso già preso da settings.json (una volta sola)
	// micDaRidare (3.3.5): microfoni messi muti da Tasso che al momento di riaccenderli erano staccati (o Windows
	// ha rifiutato): il muto resta in Windows, quindi si riaccendono appena si ricollegano. In settings.json
	// stanno in MicMuti con "+" davanti.
	micDaRidare   = map[string]bool{}
	errMicSparito = errors.New("microfono staccato")
)

// micMutiCarica: con micMuMuti preso. Dopo un riavvio di Tasso riprende gli ID salvati.
func micMutiCarica() {
	if micMutiLetti {
		return
	}
	micMutiLetti = true
	setMu.Lock()
	ids := append([]string(nil), settings.MicMuti...)
	setMu.Unlock()
	if len(ids) > 0 && micMutiDaTasso == nil {
		micMutiDaTasso = map[string]bool{}
		for _, id := range ids {
			if resto, ok := strings.CutPrefix(id, "+"); ok {
				micDaRidare[resto] = true
			} else if id != "" {
				micMutiDaTasso[id] = true
			}
		}
	}
}

// micMutiSalva: scrive in settings.json gli ID di adesso (fuori da micMuMuti).
func micMutiSalva(ids []string) {
	sort.Strings(ids)
	updateSettings(func(st *Settings) {
		if len(ids) == 0 {
			st.MicMuti = nil
		} else {
			st.MicMuti = append([]string(nil), ids...)
		}
	})
}

// micMutiElenco: con micMuMuti preso.
func micMutiElenco() []string {
	var ids []string
	for id := range micMutiDaTasso {
		ids = append(ids, id)
	}
	for id := range micDaRidare {
		ids = append(ids, "+"+id)
	}
	return ids
}

// micRidai: se c'è un microfono da riaccendere, audioMic lo riaccende appena è collegato.
func micRidai() {
	micMuMuti.Lock()
	micMutiCarica()
	n := len(micDaRidare)
	micMuMuti.Unlock()
	if n > 0 {
		_, _ = audioMic(-1)
	}
}

// micChiResta (3.3.5): dopo "riaccendi", dei microfoni messi muti da Tasso (da) quelli ancora da riaccendere:
// i non presenti e quelli che Windows ha rifiutato.
func micChiResta(da, riaccesi map[string]bool) []string {
	var l []string
	for id := range da {
		if id != "" && !riaccesi[id] {
			l = append(l, id)
		}
	}
	return l
}

// micSparito: Windows dice che il dispositivo non c'è più (staccato proprio adesso):
// AUDCLNT_E_DEVICE_INVALIDATED o ERROR_NOT_FOUND. Non è un errore: quel microfono si salta.
func micSparito(hr uintptr) bool {
	return uint32(hr) == 0x88890004 || uint32(hr) == 0x80070490
}

type micVol struct {
	id string
	v  comObj
}

// micStato: true = muto. errMicSparito se il microfono non c'è più.
func micStato(v comObj) (bool, error) {
	var m int32
	if hr, _, _ := syscall.SyscallN(metodo(v, 15), uintptr(v), uintptr(unsafe.Pointer(&m))); !hrOK(hr) {
		if micSparito(hr) {
			return false, errMicSparito
		}
		return false, erroreHR("Windows non ha dato il microfono", hr)
	}
	return m != 0, nil
}

// audioMic: tutti i microfoni accesi (webcam, cuffie USB…): Discord o Teams possono usarne uno che
// non è il predefinito, e "Microfono spento" deve essere vero per tutti. imposta < 0 = solo legge,
// 1 = muto (solo quelli accesi, e si ricorda quali), 0 = riaccende solo quelli messi muti da Tasso.
// Muto solo se lo sono tutti.
func audioMic(imposta int) (bool, error) {
	return conAudio(6*time.Second, func() (bool, error) {
		e, err := audioEnumeratore()
		if err != nil {
			return false, err
		}
		defer e.release()
		mic, err := audioDispositivi(e, eCapture)
		if err != nil {
			return false, err
		}
		defer rilasciaTutti(mic)
		var ctx windows.GUID
		var vols []micVol
		// Missaggio stereo e cavi virtuali non sono microfoni (dock.MicNonVoce): si saltano, tranne
		// quello scelto come microfono di Windows (predefinito o per le comunicazioni).
		pred := map[string]bool{}
		for _, r := range []uintptr{0, 2} { // eConsole, eCommunications
			if id := audioPredefinito(e, eCapture, r); id != "" {
				pred[id] = true
			}
		}
		for _, d := range mic {
			id := audioIDDi(d)
			if dock.MicNonVoce(audioNomeDi(d), pred[id]) {
				continue
			}
			if v := audioAttiva(d, &iidIAudioEndpointVolume); v != 0 {
				vols = append(vols, micVol{id: id, v: v})
			}
		}
		defer func() {
			for _, m := range vols {
				m.v.release()
			}
		}()
		metti := func(v comObj, muto int) uintptr {
			hr, _, _ := syscall.SyscallN(metodo(v, 14), uintptr(v), uintptr(muto), uintptr(unsafe.Pointer(&ctx)))
			return hr
		}
		// 3.3.5: ricollegato un microfono rimasto muto da prima: lo riaccendo (prima di tutto: con imposta 1
		// torna muto insieme agli altri, e resta segnato)
		micMuMuti.Lock()
		micMutiCarica()
		var ridati []string
		for _, m := range vols {
			if !micDaRidare[m.id] {
				continue
			}
			if imposta < 0 && len(micMutiDaTasso) > 0 {
				// "Microfono spento" è acceso adesso: resta muto, e torna insieme agli altri
				delete(micDaRidare, m.id)
				micMutiDaTasso[m.id] = true
				ridati = append(ridati, m.id)
				continue
			}
			if hr := metti(m.v, 0); hrOK(hr) {
				delete(micDaRidare, m.id)
				ridati = append(ridati, m.id)
			}
		}
		idsRidati := micMutiElenco()
		micMuMuti.Unlock()
		if len(ridati) > 0 {
			micMutiSalva(idsRidati)
		}
		switch imposta {
		case 1:
			// solo quelli accesi; se Windows ne rifiuta uno, quelli già cambiati tornano accesi: mai mezzi muti
			var cambiati []micVol
			for _, m := range vols {
				muto, err := micStato(m.v)
				if errors.Is(err, errMicSparito) {
					continue // staccato proprio adesso
				}
				if err != nil {
					// non so com'era: mi fermo prima di cambiarlo, e rimetto gli altri
					for _, c := range cambiati {
						metti(c.v, 0)
					}
					return false, err
				}
				if muto {
					continue // muto già prima: non è di Tasso, "Microfono" non lo riaccende
				}
				if hr := metti(m.v, 1); !hrOK(hr) {
					if micSparito(hr) {
						continue
					}
					for _, c := range cambiati {
						metti(c.v, 0)
					}
					return false, erroreHR("Windows non ha cambiato il microfono", hr)
				}
				cambiati = append(cambiati, m)
			}
			micMuMuti.Lock()
			micMutiCarica()
			if micMutiDaTasso == nil {
				micMutiDaTasso = map[string]bool{}
			}
			for _, c := range cambiati {
				if c.id != "" {
					micMutiDaTasso[c.id] = true
				}
			}
			ids := micMutiElenco()
			micMuMuti.Unlock()
			if len(cambiati) > 0 {
				micMutiSalva(ids)
			}
		case 0:
			micMuMuti.Lock()
			micMutiCarica()
			da := micMutiDaTasso
			micMutiDaTasso = nil
			micMuMuti.Unlock()
			daTasso, riaccesi := da, map[string]bool{}
			defer func() {
				if len(daTasso) == 0 {
					return
				}
				micMuMuti.Lock()
				for _, id := range micChiResta(daTasso, riaccesi) {
					micDaRidare[id] = true
				}
				ids := micMutiElenco()
				micMuMuti.Unlock()
				micMutiSalva(ids)
			}()
			presenti := 0
			for _, m := range vols {
				if da[m.id] {
					presenti++
				}
			}
			if presenti == 0 {
				// Tasso non ricorda niente (riavviato, muto messo da altri, microfoni di prima staccati):
				// si riaccende il microfono di Windows
				da = map[string]bool{}
				for _, r := range []uintptr{0, 2} { // eConsole, eCommunications
					if id := audioPredefinito(e, eCapture, r); id != "" {
						da[id] = true
					}
				}
			}
			var rifiutato uintptr
			for _, m := range vols {
				if !da[m.id] {
					continue
				}
				if hr := metti(m.v, 0); hrOK(hr) {
					riaccesi[m.id] = true
				} else if !micSparito(hr) {
					rifiutato = hr
				}
			}
			if rifiutato != 0 {
				return false, erroreHR("Windows non ha cambiato il microfono", rifiutato)
			}
		}
		muti, trovati := true, 0
		for _, m := range vols {
			muto, err := micStato(m.v)
			if errors.Is(err, errMicSparito) {
				continue
			}
			if err != nil {
				return false, err
			}
			trovati++
			if !muto {
				muti = false
			}
		}
		if trovati == 0 {
			return false, errAudioNessunMic
		}
		if !muti {
			// qualcuno ha riacceso un microfono (dal tasto delle cuffie, da Windows): quello non è più
			// "messo muto da Tasso"
			micMuMuti.Lock()
			micMutiCarica()
			tolti := false
			for _, m := range vols {
				if muto, err := micStato(m.v); err == nil && !muto && micMutiDaTasso[m.id] {
					delete(micMutiDaTasso, m.id)
					tolti = true
				}
			}
			ids := micMutiElenco()
			micMuMuti.Unlock()
			if tolti {
				micMutiSalva(ids)
			}
		}
		return muti, nil
	})
}

// audioUscite: le uscite audio accese (casse, cuffie, monitor…) e quale è quella di adesso.
func audioUscite() ([]dkUscita, error) {
	return conAudio(8*time.Second, func() ([]dkUscita, error) {
		l := audioUsciteCOM()
		if l == nil {
			return nil, fmt.Errorf("Windows non ha dato le uscite audio")
		}
		return l, nil
	})
}

// audioUsciteCOM: dentro conAudio. nil = errore.
func audioUsciteCOM() []dkUscita {
	e, err := audioEnumeratore()
	if err != nil {
		return nil
	}
	defer e.release()
	pred := audioPredefinito(e, eRender, 1) // eMultimedia
	usc, err := audioDispositivi(e, eRender)
	if err != nil {
		return nil
	}
	defer rilasciaTutti(usc)
	l := []dkUscita{}
	altre := 0
	for _, d := range usc {
		id := audioIDDi(d)
		if id == "" {
			continue
		}
		// al massimo audioMaxUscite, ma quella di adesso c'è sempre (anche se Windows la mette per
		// tredicesima): se no nessuna riga avrebbe la spunta e il giro partirebbe dalla prima
		if id != pred {
			if altre >= audioMaxUscite {
				continue
			}
			altre++
		}
		l = append(l, dkUscita{ID: id, Nome: audioNomeDi(d), Pred: id == pred})
	}
	if len(l) > audioMaxUscite {
		// 12 + quella di adesso: si toglie l'ultima delle altre
		for i := len(l) - 1; i >= 0; i-- {
			if !l[i].Pred {
				l = append(l[:i], l[i+1:]...)
				break
			}
		}
	}
	return l
}

// errUscitaScollegata: l'uscita scelta non è più accesa in Windows (cuffie staccate, monitor spento):
// l'elenco stabile (dock.UsciteStabili) la mostra ancora per circa 15 s. V7 (G1-4).
var errUscitaScollegata = errors.New("uscita audio non collegata")

// audioScegliUscita la rende predefinita per giochi, musica e video (console e multimedia), poi
// ricontrolla: dice "fatto" solo se Windows la mostra davvero come quella di adesso.
// Il "dispositivo di comunicazione" (Discord, Teams, chiamate) resta quello scelto in Windows: chi
// ha le cuffie per le chiamate e un mixer per il resto non si trova Discord spostato sulle casse.
func audioScegliUscita(id string) (bool, error) {
	return conAudio(6*time.Second, func() (bool, error) {
		c := false
		for _, u := range audioUsciteCOM() {
			c = c || u.ID == id
		}
		if !c {
			return false, errUscitaScollegata // solo un'uscita che c'è davvero
		}
		p, err := windows.UTF16PtrFromString(id)
		if err != nil {
			return false, err
		}
		var pc comObj
		hr, _, _ := pCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidPolicyConfigClient)), 0, clsctxTutti,
			uintptr(unsafe.Pointer(&iidIPolicyConfig)), uintptr(unsafe.Pointer(&pc)))
		if !hrOK(hr) || pc == 0 {
			return false, erroreHR("Windows non ha cambiato l'uscita audio", hr)
		}
		defer pc.release()
		for r := uintptr(0); r < 2; r++ { // eConsole, eMultimedia (non eCommunications)
			if hr, _, _ := syscall.SyscallN(metodo(pc, 13), uintptr(pc), uintptr(unsafe.Pointer(p)), r); !hrOK(hr) {
				return false, erroreHR("Windows non ha cambiato l'uscita audio", hr)
			}
		}
		runtime.KeepAlive(p)
		for _, u := range audioUsciteCOM() {
			if u.ID == id {
				return u.Pred, nil
			}
		}
		return false, nil
	})
}

// dockVolumi: i programmi che hanno l'audio aperto, con il loro volume (0–1).
func dockVolumi() ([]map[string]interface{}, error) {
	l, err := audioElenco()
	if err != nil {
		return nil, err
	}
	gioco := gamePid.Load()
	// lo stesso programma con più sessioni (Chrome, Discord): una riga sola
	visti := map[string]int{}
	out := []map[string]interface{}{} // nessun programma con l'audio = lista vuota, non un errore
	for _, s := range l {
		k := strings.ToLower(s.Nome)
		if i, ok := visti[k]; ok {
			pids := out[i]["pids"].([]uint32)
			doppio := false
			for _, p := range pids {
				doppio = doppio || p == s.Pid // la stessa app su due uscite (casse e cuffie)
			}
			if !doppio {
				out[i]["pids"] = append(pids, s.Pid)
			}
			if gioco != 0 && uint32(gioco) == s.Pid {
				out[i]["gioco"] = true
			}
			continue
		}
		visti[k] = len(out)
		out = append(out, map[string]interface{}{
			"nome": nomeBello(s.Nome), "vol": s.Vol, "muto": s.Muto, "pids": []uint32{s.Pid},
			"gioco": gioco != 0 && uint32(gioco) == s.Pid, "exe": k,
		})
	}
	return out, nil
}

var nomiBelli = map[string]string{
	"spotify": "Spotify", "discord": "Discord", "chrome": "Chrome", "msedge": "Edge", "firefox": "Firefox",
	"teams": "Teams", "ms-teams": "Teams", "zoom": "Zoom", "steamwebhelper": "Steam", "vlc": "VLC",
	"whatsapp": "WhatsApp", "telegram": "Telegram", "opera": "Opera", "brave": "Brave",
}

func nomeBello(n string) string {
	if b, ok := nomiBelli[strings.ToLower(n)]; ok {
		return b
	}
	return n
}

// audioMutoApp: muto di Windows (ISimpleAudioVolume::SetMute) per tutte le sessioni di un
// programma, senza toccare il volume: Windows ricorda il livello di prima, anche dopo un riavvio.
func audioMutoApp(pid uint32, muto bool) (bool, error) {
	m := uintptr(0)
	if muto {
		m = 1
	}
	return conAudio(5*time.Second, func() (bool, error) {
		fatto, trovata := false, false
		var ctx windows.GUID
		err := audioSessioni(func(p uint32, v comObj) {
			if p != pid {
				return
			}
			trovata = true
			if hr, _, _ := syscall.SyscallN(metodo(v, 5), uintptr(v), m, uintptr(unsafe.Pointer(&ctx))); hrOK(hr) {
				fatto = true
			}
		})
		if err != nil {
			return false, err
		}
		if trovata && !fatto {
			return false, fmt.Errorf("Windows non ha accettato il muto")
		}
		return fatto, nil
	})
}

// dockVolume: cambia il volume di un programma (tutte le sue sessioni). js = {"pids":[...],"vol":0.5}
// oppure {"pids":[...],"muto":true|false} (muto di Windows, il volume resta com'è).
func dockVolume(js string) string {
	var a struct {
		Pids []uint32 `json:"pids"`
		Vol  float64  `json:"vol"`
		Muto *bool    `json:"muto"`
	}
	if json.Unmarshal([]byte(js), &a) != nil || len(a.Pids) == 0 || len(a.Pids) > 20 {
		return "no"
	}
	if a.Muto != nil {
		fatto := false
		for _, p := range a.Pids {
			ok, err := audioMutoApp(p, *a.Muto)
			if err != nil {
				scriviAvvio("Tasso Dock, muto app: " + err.Error())
				return "Windows non ha cambiato il volume."
			}
			fatto = fatto || ok
		}
		if !fatto {
			return "Questo programma non ha più l'audio aperto."
		}
		return "ok"
	}
	if a.Vol < 0 {
		a.Vol = 0
	}
	if a.Vol > 1 {
		a.Vol = 1
	}
	fatto := false
	for _, p := range a.Pids {
		ok, err := audioImposta(p, a.Vol)
		if err != nil {
			scriviAvvio("Tasso Dock, volume: " + err.Error())
			return "Windows non ha cambiato il volume."
		}
		fatto = fatto || ok
	}
	if !fatto {
		return "Questo programma non ha più l'audio aperto."
	}
	return "ok"
}

// dockMicrofono: "stato" (true = muto) o "muto"/"attivo".
func dockMicrofono(arg string) (bool, error) {
	imposta := -1
	switch arg {
	case "muto":
		imposta = 1
	case "attivo":
		imposta = 0
	}
	return audioMic(imposta)
}

// ------------------------------------------------------------------ uscita audio (cuffie o casse)

type dkUscita struct {
	ID   string `json:"id"`
	Nome string `json:"nome"`
	Pred bool   `json:"pred"`
	// H05 (3.3.3): tenuta dall'elenco stabile ma assente dall'ultima lettura (il tasto della colonna la salta)
	Assente bool `json:"assente,omitempty"`
}

// idUscita: com'è fatto l'indirizzo di un'uscita di Windows ({0.0.0.00000000}.{guid}): niente altro
// arriva a Windows
var idUscita = regexp.MustCompile(`^\{[0-9.]{1,32}\}\.\{[0-9A-Fa-f-]{36}\}$`)

// dockUscite: le uscite audio accese, con quella di adesso.
func dockUscite() ([]dkUscita, error) {
	l, err := audioUscite()
	if err != nil {
		return nil, err
	}
	lettura := []dock.Uscita{}
	for _, u := range l {
		if !idUscita.MatchString(u.ID) {
			continue
		}
		if strings.TrimSpace(u.Nome) == "" {
			u.Nome = "Uscita audio"
		}
		lettura = append(lettura, dock.Uscita{ID: u.ID, Nome: u.Nome, Pred: u.Pred})
	}
	// V5 (Sergio 17/12): elenco stabile, ordine fisso, un'uscita che va e viene (monitor HDMI/DP) non
	// fa più saltare l'isola (vedi dock.UsciteStabili)
	out := []dkUscita{}
	for _, u := range dkUsciteStabili.Aggiorna(lettura) {
		out = append(out, dkUscita{ID: u.ID, Nome: u.Nome, Pred: u.Pred, Assente: u.Assente})
	}
	return out, nil
}

// dkUsciteStabili: le ultime letture delle uscite audio (V5).
var dkUsciteStabili dock.UsciteStabili

// dockScegliUscita: rende predefinita l'uscita scelta (come nelle Impostazioni audio di Windows).
func dockScegliUscita(id string) string {
	if !idUscita.MatchString(id) {
		return "no"
	}
	ok, err := audioScegliUscita(id)
	if errors.Is(err, errUscitaScollegata) {
		return "Questa uscita audio adesso non è collegata: ricollegala (o accendi il monitor) e riprova."
	}
	if err != nil {
		scriviAvvio("Tasso Dock, uscita audio: " + err.Error())
		return "Windows non ha cambiato l'uscita audio."
	}
	if !ok {
		return "Windows non ha cambiato l'uscita audio."
	}
	return "ok"
}
