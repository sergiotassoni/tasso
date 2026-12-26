package main

// fin331-10: il portachiavi si chiude anche quando Windows si blocca (Win+L, coperchio, blocco
// automatico). Ogni 3 secondi, solo se il portachiavi è aperto, chiedo a Windows lo stato della
// sessione (WTSQuerySessionInformation, WTSSessionInfoEx): niente finestre né messaggi da agganciare.

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	wtsapi32         = windows.NewLazySystemDLL("wtsapi32.dll")
	pWTSQuerySession = wtsapi32.NewProc("WTSQuerySessionInformationW")
	pWTSFreeMemory   = wtsapi32.NewProc("WTSFreeMemory")
)

// statoBloccoSessione (pura): dai byte di WTSINFOEXW. true solo se Windows dice "bloccata".
// Struttura su x64: Level (4 byte), 4 byte di riempimento (l'unione ha campi da 8 byte), poi
// WTSINFOEX_LEVEL1_W: SessionId (4, offset 8), SessionState (4, offset 12), SessionFlags (4, offset 16)
// (fin331-19: prima si leggeva a 12, cioè SessionState, e il portachiavi si chiudeva sempre).
// SessionFlags: 0 = WTS_SESSIONSTATE_LOCK, 1 = UNLOCK, 0xFFFFFFFF = non si sa.
func statoBloccoSessione(b []byte) bool {
	if len(b) < 20 {
		return false
	}
	livello := uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
	flags := uint32(b[16]) | uint32(b[17])<<8 | uint32(b[18])<<16 | uint32(b[19])<<24
	return livello == 1 && flags == 0
}

// sessioneBloccata: la sessione di Windows di Tasso è bloccata adesso.
func sessioneBloccata() bool {
	if pWTSQuerySession.Find() != nil {
		return false
	}
	const wtsSessionInfoEx = 25
	var buf *byte
	var n uint32
	r, _, _ := pWTSQuerySession.Call(0, uintptr(0xFFFFFFFF), wtsSessionInfoEx, uintptr(unsafe.Pointer(&buf)), uintptr(unsafe.Pointer(&n)))
	if r == 0 || buf == nil {
		return false
	}
	defer pWTSFreeMemory.Call(uintptr(unsafe.Pointer(buf)))
	if n < 20 {
		return false
	}
	b := unsafe.Slice(buf, 20)
	return statoBloccoSessione(b)
}

// guardiaBloccoVault: in main, per tutta la vita di Tasso.
func guardiaBloccoVault() {
	defer guard("guardiaBloccoVault")
	for {
		time.Sleep(3 * time.Second)
		if vaultAperto() && sessioneBloccata() {
			vaultChiudiEAvvisa("blocco")
		}
	}
}
