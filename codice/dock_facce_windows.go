//go:build windows

package main

import (
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"tasso/dock"
	"tasso/wuocc"
)

// 3.3.2: i dati per le 10 facce nuove del Tasso vivo (dock.html, facciaTasso). Tutto letto da
// Windows in un attimo, senza PowerShell e senza mandare niente in rete; al massimo ogni 4 secondi
// e solo con il Tasso animato acceso:
//   - rete:     c'è una strada verso internet (GetBestInterfaceEx, nessun pacchetto inviato) → "triste" se no
//   - usb:      quante chiavette/dischi rimovibili ci sono → "sorpreso" quando ne arriva una
//   - fermo:    secondi senza mouse né tastiera (GetLastInputInfo) → "annoiato"
//   - bloccato: il programma davanti non risponde (IsHungAppWindow) → "arrabbiato"
//   - diretta:  OBS, Streamlabs, XSplit… accesi → "indiretta"
//   - wu:       Windows Update sta lavorando davvero (wuocc, misurato al massimo ogni 2 minuti) → "occhiali"
// Le altre facce nuove usano dati che la pagina ha già: ore di gioco ("stanco"), uso del processore
// ("affaticato"), batteria del portatile ("batteria"), feste ("festa").

var (
	pGetLastInputInfo = dkUser32.NewProc("GetLastInputInfo")
	pIsHungAppWindow  = dkUser32.NewProc("IsHungAppWindow")
	pGetTickCount     = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetTickCount")

	dkTvMu  sync.Mutex
	dkTvAt  time.Time
	dkTvOut map[string]interface{}

	dkWuMu sync.Mutex
	dkWuAt time.Time
	dkWuVa bool
	dkWuSi bool
)

type lastInputInfo struct {
	Size uint32
	Time uint32
}

// dockFacceDati: i dati delle facce nuove (vedi sopra).
func dockFacceDati() map[string]interface{} {
	dkTvMu.Lock()
	defer dkTvMu.Unlock()
	if dkTvOut != nil && time.Since(dkTvAt) < 4*time.Second {
		return dkTvOut
	}
	out := map[string]interface{}{"rete": dockReteC(), "usb": dockRimovibili(), "fermo": dockSecondiFermo(),
		"bloccato": dockDavantiBloccato(), "wu": dockWULavora()}
	acc := processiAccesi()
	for _, n := range dkInDiretta {
		if acc[n] {
			out["diretta"] = true
			break
		}
	}
	dkTvOut, dkTvAt = out, time.Now()
	return out
}

// dockReteC: Windows ha una strada verso internet (IPv4 o IPv6). Non manda niente.
func dockReteC() bool {
	var idx uint32
	if windows.GetBestInterfaceEx(&windows.SockaddrInet4{Addr: [4]byte{1, 1, 1, 1}}, &idx) == nil {
		return true
	}
	v6 := &windows.SockaddrInet6{Addr: [16]byte{0x26, 0x06, 0x47, 0x00, 0x47, 0x00, 15: 0x11, 14: 0x11}}
	return windows.GetBestInterfaceEx(v6, &idx) == nil
}

// dockRimovibili: quante unità rimovibili (chiavette USB, schede SD) ci sono adesso.
func dockRimovibili() int {
	m, err := windows.GetLogicalDrives()
	if err != nil {
		return 0
	}
	n := 0
	for i := 2; i < 26; i++ { // da C: in poi (A: e B: sono i vecchi floppy)
		if m&(1<<uint(i)) == 0 {
			continue
		}
		p, err := windows.UTF16PtrFromString(string(rune('A'+i)) + `:\`)
		if err == nil && windows.GetDriveType(p) == windows.DRIVE_REMOVABLE {
			n++
		}
	}
	return n
}

// dockSecondiFermo: da quanti secondi nessuno tocca mouse e tastiera.
func dockSecondiFermo() int {
	li := lastInputInfo{Size: uint32(unsafe.Sizeof(lastInputInfo{}))}
	if r, _, _ := pGetLastInputInfo.Call(uintptr(unsafe.Pointer(&li))); r == 0 {
		return 0
	}
	ora, _, _ := pGetTickCount.Call()
	return int((uint32(ora) - li.Time) / 1000) // uint32: giusto anche quando il contatore riparte da zero
}

// dockDavantiBloccato: la finestra davanti non risponde ("Non risponde" di Windows).
func dockDavantiBloccato() bool {
	fg, _, _ := dkGetFg.Call()
	if fg == 0 {
		return false
	}
	r, _, _ := pIsHungAppWindow.Call(fg)
	return r != 0
}

// dockWULavora: Windows Update sta installando adesso. La misura (2 secondi) gira in un filo a
// parte al massimo ogni 2 minuti; qui si legge l'ultima.
func dockWULavora() bool {
	dkWuMu.Lock()
	defer dkWuMu.Unlock()
	if !dkWuVa && time.Since(dkWuAt) >= 2*time.Minute {
		dkWuVa = true
		go func() {
			defer func() { dkWuMu.Lock(); dkWuVa = false; dkWuMu.Unlock() }()
			defer guard("dock:wu")
			si := windowsUpdateOccupato() == wuocc.Lavora
			dkWuMu.Lock()
			dkWuSi, dkWuAt = si, time.Now()
			dkWuMu.Unlock()
		}()
	}
	return dkWuSi
}

// dockFesta: il codice della festa di oggi per il Tasso vivo ("" = nessuna o "Feste del Tasso" spento).
func dockFesta(im dock.Impostazioni) string {
	if !im.Fa("feste") || !im.Fa("tassoVivo") {
		return ""
	}
	return dock.Festa(time.Now())
}
