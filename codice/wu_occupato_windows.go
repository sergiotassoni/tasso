//go:build windows

package main

import (
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"tasso/wuocc"
)

// 3.3.2: "Windows sta aggiornando" si decide qui, dentro Tasso.exe (niente PowerShell in più):
// riavvio in attesa oppure TiWorker / MoUsoCoreWorker che lavorano davvero (vedi wuocc).
// Gli script della cache di Windows Update, della pulizia dei componenti e dell'analisi ricevono
// il risultato in $TassoWUOccupato ('' = libero, 'lavora', 'riavvio'): vedi corpoScript.

// wuRiavvioInAttesa: Windows aspetta un riavvio per finire un aggiornamento.
func wuRiavvioInAttesa() bool {
	for _, p := range []string{
		`SOFTWARE\Microsoft\Windows\CurrentVersion\WindowsUpdate\Auto Update\RebootRequired`,
		`SOFTWARE\Microsoft\Windows\CurrentVersion\Component Based Servicing\RebootPending`,
	} {
		if k, err := registry.OpenKey(registry.LOCAL_MACHINE, p, registry.QUERY_VALUE|registry.WOW64_64KEY); err == nil {
			k.Close()
			return true
		}
	}
	return false
}

// wuCampione: il processore usato finora da TiWorker e MoUsoCoreWorker.
func wuCampione() wuocc.Campione {
	c := wuocc.Campione{CPU: map[uint32]time.Duration{}, Misurabile: true}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		c.Misurabile = false
		return c
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		nome := strings.ToLower(windows.UTF16ToString(pe.ExeFile[:]))
		misura := false
		for _, n := range wuocc.Processi {
			if nome == n {
				misura = true
			}
		}
		if !misura {
			continue
		}
		c.CPU[pe.ProcessID] = 0
		h, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pe.ProcessID)
		if e != nil {
			c.Misurabile = false
			continue
		}
		var cr, ex, k, u windows.Filetime
		if windows.GetProcessTimes(h, &cr, &ex, &k, &u) == nil {
			// Filetime: unità da 100 ns
			c.CPU[pe.ProcessID] = time.Duration((int64(k.HighDateTime)<<32|int64(k.LowDateTime))+(int64(u.HighDateTime)<<32|int64(u.LowDateTime))) * 100
		} else {
			c.Misurabile = false
		}
		windows.CloseHandle(h)
	}
	return c
}

var (
	wuOccMu   sync.Mutex
	wuOccUlt  string
	wuOccDa   time.Time
	wuOccDurC = 2 * time.Second // durata del campione
)

// windowsUpdateOccupato: il motivo per non toccare Windows Update adesso ("" = libero).
// Il risultato vale 15 secondi (la pulizia e il suo script lo chiedono a pochi istanti di distanza).
func windowsUpdateOccupato() string {
	wuOccMu.Lock()
	defer wuOccMu.Unlock()
	if !wuOccDa.IsZero() && time.Since(wuOccDa) < 15*time.Second {
		return wuOccUlt
	}
	wuOccUlt = windowsUpdateOccupatoOra()
	wuOccDa = time.Now()
	return wuOccUlt
}

// windowsUpdateOccupatoOra: misura adesso, senza il risultato di prima.
func windowsUpdateOccupatoOra() string {
	if wuRiavvioInAttesa() {
		return wuocc.Riavvio
	}
	prima := wuCampione()
	if len(prima.CPU) == 0 {
		return wuocc.Libero
	}
	t0 := time.Now()
	time.Sleep(wuOccDurC)
	dopo := wuCampione()
	return wuocc.Occupato(prima, dopo, time.Since(t0), false)
}

// psWUOccupato: la riga da mettere in testa agli script che chiedono $TassoWUOccupato.
func psWUOccupato(script string) string {
	if !strings.Contains(script, "$TassoWUOccupato") {
		return ""
	}
	return "\n$TassoWUOccupato = " + psQuote(windowsUpdateOccupato())
}

// aspettaWindowsUpdate: aspetta che Windows Update finisca (al massimo max, guardando ogni 5
// secondi). "" = libero, si può riprovare.
func aspettaWindowsUpdate(max time.Duration, ferma func() bool) string {
	// 3.3.4: anche ogni misura dura (2 secondi): conto il tempo vero, se no "al massimo 2 min" diventavano quasi 3
	da := time.Now()
	stop := func() bool { return ferma() || time.Since(da) >= max }
	return wuocc.AspettaLibero(func() string {
		wuOccMu.Lock()
		wuOccDa = time.Time{} // misura sempre nuova
		wuOccMu.Unlock()
		return windowsUpdateOccupato()
	}, func(d time.Duration) {
		for i := time.Duration(0); i < d && !stop(); i += time.Second {
			time.Sleep(time.Second)
		}
	}, stop, max, 5*time.Second)
}
