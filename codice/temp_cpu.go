package main

// Temperatura del processore senza installare niente: Tasso la legge dai programmi di monitoraggio
// che l'utente ha già aperto. In ordine: 1) HWiNFO con "Shared Memory Support" (memoria condivisa,
// letta qui in Go senza PowerShell); 2) LibreHardwareMonitor o OpenHardwareMonitor (WMI, con
// PowerShell in cpuTempLoop); 3) la zona termica ACPI di Windows, solo se plausibile e mostrata
// come "zona termica (stima)". La parte che non dipende da Windows è in tempcpu/ (con i test).

import (
	"runtime/debug"
	"strconv"
	"time"
	"unsafe"

	"tasso/tempcpu"

	"golang.org/x/sys/windows"
)

var pOpenFileMappingW = kernel32.NewProc("OpenFileMappingW")

// copiaDa copia n byte dall'indirizzo addr (una vista della memoria condivisa) in un nuovo slice.
// La copia la fa Go (non RtlMoveMemory): così, con debug.SetPanicOnFault acceso in
// leggiVistaHWiNFO, un errore di accesso alla memoria diventa un panic che recover prende. Con
// RtlMoveMemory (codice di Windows, fuori da Go) il programma si chiudeva (REVISIONE-33 B6).
func copiaDa(addr uintptr, n int) []byte {
	b := make([]byte, n)
	p := *(*unsafe.Pointer)(unsafe.Pointer(&addr)) // memoria di Windows, non di Go: il GC non la tocca
	copy(b, unsafe.Slice((*byte)(p), n))
	return b
}

// leggiHWiNFO apre in sola lettura la memoria condivisa di HWiNFO (c'è solo se HWiNFO è aperto
// con "Shared Memory Support" attivo) e prende la temperatura del processore. Costa pochissimo:
// niente PowerShell, nessun file, nessun driver.
func leggiHWiNFO() (tempcpu.Lettura, bool) {
	b, ok := leggiMemoriaHWiNFO()
	if !ok {
		return tempcpu.Lettura{}, false
	}
	l, err := tempcpu.LeggiHWiNFO(b, time.Now())
	return l, err == nil
}

// leggiMemoriaHWiNFO: una copia della memoria condivisa di HWiNFO (intestazione, sensori e letture),
// se HWiNFO è aperto con "Shared Memory Support". Serve alla temperatura e alle ventole di Tasso Dock.
func leggiMemoriaHWiNFO() ([]byte, bool) {
	// 3.3.3 (C1B-14): solo il nome Global\, che crea HWiNFO (da amministratore). Quello senza Global\
	// lo può creare qualunque programma dell'utente e dare a Tasso una temperatura finta.
	for _, nome := range []string{`Global\HWiNFO_SENS_SM2`} {
		p, err := windows.UTF16PtrFromString(nome)
		if err != nil {
			continue
		}
		h, _, _ := pOpenFileMappingW.Call(windows.FILE_MAP_READ, 0, uintptr(unsafe.Pointer(p)))
		if h == 0 {
			continue
		}
		b, ok := leggiVistaHWiNFO(windows.Handle(h))
		windows.CloseHandle(windows.Handle(h))
		return b, ok
	}
	return nil, false
}

// maxMemoriaHWiNFO (3.3.3, C1B-14): al massimo 4 MB copiati per lettura (migliaia di sensori): prima
// un'intestazione falsa poteva far copiare 64 MB ogni pochi secondi.
const maxMemoriaHWiNFO = 4 << 20

func leggiVistaHWiNFO(h windows.Handle) (b []byte, ok bool) {
	// Un errore di accesso alla memoria (non dovrebbe succedere: non leggo mai oltre RegionSize e
	// la vista non si accorcia) diventa un panic recuperabile invece di chiudere Tasso.
	defer debug.SetPanicOnFault(debug.SetPanicOnFault(true))
	defer func() {
		if recover() != nil {
			b, ok = nil, false
		}
	}()
	addr, err := windows.MapViewOfFile(h, windows.FILE_MAP_READ, 0, 0, 0)
	if err != nil || addr == 0 {
		return nil, false
	}
	defer windows.UnmapViewOfFile(addr)
	// quanto è grande la vista: non leggo mai oltre (sarebbe un errore di accesso alla memoria)
	var mbi windows.MemoryBasicInformation
	if windows.VirtualQuery(addr, &mbi, unsafe.Sizeof(mbi)) != nil {
		return nil, false
	}
	size := int(mbi.RegionSize)
	if size < tempcpu.DimIntestazione || size > 64<<20 {
		return nil, false
	}
	hdr, err := tempcpu.LeggiIntestazione(copiaDa(addr, tempcpu.DimIntestazione))
	if err != nil {
		return nil, false
	}
	n := hdr.Dimensione()
	if n > size || n > maxMemoriaHWiNFO {
		return nil, false
	}
	return copiaDa(addr, n), true
}

// cpuTempPerScript: le righe per gli script di Risolvi ("Il PC si scalda"): la temperatura del
// processore già letta da Tasso ($TassoCpuTemp) e la sua fonte ($TassoCpuFonte, una lettera di
// tempcpu). Se non c'è, lo script prova da sé LibreHardwareMonitor, OpenHardwareMonitor e la zona termica.
func cpuTempPerScript() string {
	if l, ok := leggiHWiNFO(); ok {
		return "$TassoCpuTemp = " + strconv.FormatFloat(l.Gradi, 'f', 1, 64) + "\n$TassoCpuFonte = '" + tempcpu.FonteHWiNFO + "'"
	}
	ovMu.Lock()
	t, src, at := hwCPUTemp, hwCPUTempSrc, ovCPUTempAt
	ovMu.Unlock()
	if t > 0 && time.Since(at) < 25*time.Second && (src == tempcpu.FonteLHM || src == tempcpu.FonteOHM) {
		return "$TassoCpuTemp = " + strconv.FormatFloat(t, 'f', 1, 64) + "\n$TassoCpuFonte = '" + src + "'"
	}
	return "$TassoCpuTemp = $null\n$TassoCpuFonte = ''"
}

// programmiMonitor: i programmi di monitoraggio che espongono la temperatura (se uno si apre,
// cpuTempLoop riprova anche dopo essersi fermato).
var programmiMonitor = []string{"LibreHardwareMonitor.exe", "OpenHardwareMonitor.exe"}
