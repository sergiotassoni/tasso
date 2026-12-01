package main

// Antivirus e firewall per la Salute del PC: li chiedo a Centro sicurezza di Windows (wscapi.dll,
// l'API documentata da Microsoft per questo) invece di elencare i prodotti antivirus da PowerShell
// (Get-CimInstance SecurityCenter2 AntiVirusProduct): un programma che ogni 10 minuti fa l'elenco
// degli antivirus installati è proprio quello che gli antivirus cercano nei virus.

import (
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var pWscHealth = windows.NewLazySystemDLL("wscapi.dll").NewProc("WscGetSecurityProviderHealth")

const (
	wscFirewall  = 1
	wscAntivirus = 4
)

// statoWSC: "ok" (acceso e aggiornato), "poor" (spento o non aggiornato), "off" (nessuno attivo o
// in pausa), "" se Windows non risponde (allora lo script usa Defender come prima).
func statoWSC(provider uint32) string {
	if pWscHealth.Find() != nil {
		return ""
	}
	ch := make(chan string, 1)
	go func() {
		defer func() {
			select { // se qualcosa va storto (anche un panic) la risposta arriva comunque: ""
			case ch <- "":
			default:
			}
		}()
		defer guard("salute_wsc.go")
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED) == nil {
			defer windows.CoUninitialize()
		}
		var h int32 = -1
		hr, _, _ := pWscHealth.Call(uintptr(provider), uintptr(unsafe.Pointer(&h)))
		if int32(hr) < 0 {
			ch <- ""
			return
		}
		switch h {
		case 0: // WSC_SECURITY_PROVIDER_HEALTH_GOOD
			ch <- "ok"
		case 2: // POOR
			ch <- "poor"
		case 3: // SNOOZE: messo in pausa
			ch <- "off"
		case 1: // NOTMONITORED: il Centro sicurezza non lo sorveglia, non vuol dire spento (lo script controlla Defender e firewall da sé)
			ch <- ""
		default:
			ch <- ""
		}
	}()
	return <-ch
}

// healthScriptPronto: lo script della Salute con lo stato di antivirus e firewall già letto.
func healthScriptPronto() string {
	return "$TassoAV = '" + statoWSC(wscAntivirus) + "'\n$TassoFW = '" + statoWSC(wscFirewall) + "'\n" + healthScript
}
