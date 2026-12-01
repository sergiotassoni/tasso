package main

// Password del Wi-Fi (3.3, antivirus): le chiedo a Windows con l'API del Wi-Fi (wlanapi.dll,
// WlanGetProfile), una rete alla volta, solo quando premi il pulsante. Prima PowerShell lanciava
// "netsh wlan export profile key=clear" in una cartella: è il comando che usano i virus per rubare
// le password del Wi-Fi, e gli antivirus lo riconoscono. Così niente file e niente netsh.

import (
	"encoding/xml"
	"sort"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	wlanapi             = windows.NewLazySystemDLL("wlanapi.dll")
	pWlanOpenHandle     = wlanapi.NewProc("WlanOpenHandle")
	pWlanCloseHandle    = wlanapi.NewProc("WlanCloseHandle")
	pWlanEnumInterfaces = wlanapi.NewProc("WlanEnumInterfaces")
	pWlanGetProfileList = wlanapi.NewProc("WlanGetProfileList")
	pWlanGetProfile     = wlanapi.NewProc("WlanGetProfile")
	pWlanFreeMemory     = wlanapi.NewProc("WlanFreeMemory")
)

const wlanProfileGetPlaintextKey = 4

type wlanInterfaceInfo struct {
	Guid        windows.GUID
	Description [256]uint16
	State       uint32
}

type wlanProfileInfo struct {
	Name  [256]uint16
	Flags uint32
}

// profilo Wi-Fi come lo scrive Windows (solo i campi che servono)
type wlanProfiloXML struct {
	Name string `xml:"name"`
	SSID struct {
		Name string `xml:"SSID>name"`
	} `xml:"SSIDConfig"`
	Auth string `xml:"MSM>security>authEncryption>authentication"`
	Key  string `xml:"MSM>security>sharedKey>keyMaterial"`
	// protected=true: Windows ha dato la chiave cifrata (una lunga stringa), non la password
	Protected string `xml:"MSM>security>sharedKey>protected"`
}

// retiWifi: le reti salvate con la password (se Windows la dà). ok=false se il Wi-Fi non si può leggere.
func retiWifi() ([]map[string]interface{}, bool) {
	// PC senza Wi-Fi (niente wlanapi o servizio WLAN AutoConfig non attivo): nessuna rete salvata,
	// come diceva netsh, non "riprova tra poco"
	if wlanapi.Load() != nil {
		return []map[string]interface{}{}, true
	}
	var ver uint32
	var h windows.Handle
	if r, _, _ := pWlanOpenHandle.Call(2, 0, uintptr(unsafe.Pointer(&ver)), uintptr(unsafe.Pointer(&h))); r != 0 {
		if r == 1062 { // ERROR_SERVICE_NOT_ACTIVE
			return []map[string]interface{}{}, true
		}
		return nil, false
	}
	defer pWlanCloseHandle.Call(uintptr(h), 0)
	var lista unsafe.Pointer
	if r, _, _ := pWlanEnumInterfaces.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&lista))); r != 0 || lista == nil {
		return nil, false
	}
	defer pWlanFreeMemory.Call(uintptr(lista))
	n := *(*uint32)(lista)
	viste := map[string]bool{}
	out := []map[string]interface{}{}
	profiliVisti, profiliKo := 0, 0
	for i := uint32(0); i < n && i < 16; i++ {
		inf := (*wlanInterfaceInfo)(unsafe.Add(lista, 8+uintptr(i)*unsafe.Sizeof(wlanInterfaceInfo{})))
		var profili unsafe.Pointer
		if r, _, _ := pWlanGetProfileList.Call(uintptr(h), uintptr(unsafe.Pointer(&inf.Guid)), 0, uintptr(unsafe.Pointer(&profili))); r != 0 || profili == nil {
			continue
		}
		np := *(*uint32)(profili)
		for j := uint32(0); j < np && j < 512; j++ {
			pi := (*wlanProfileInfo)(unsafe.Add(profili, 8+uintptr(j)*unsafe.Sizeof(wlanProfileInfo{})))
			nome := windows.UTF16ToString(pi.Name[:])
			if nome == "" || viste[nome] {
				continue
			}
			profiliVisti++
			var xmlPtr *uint16
			flags := uint32(wlanProfileGetPlaintextKey)
			var accesso uint32
			if r, _, _ := pWlanGetProfile.Call(uintptr(h), uintptr(unsafe.Pointer(&inf.Guid)), uintptr(unsafe.Pointer(&pi.Name[0])), 0,
				uintptr(unsafe.Pointer(&xmlPtr)), uintptr(unsafe.Pointer(&flags)), uintptr(unsafe.Pointer(&accesso))); r != 0 || xmlPtr == nil {
				profiliKo++
				continue
			}
			testo := windows.UTF16PtrToString(xmlPtr)
			pWlanFreeMemory.Call(uintptr(unsafe.Pointer(xmlPtr)))
			var p wlanProfiloXML
			if xml.Unmarshal([]byte(strings.Replace(testo, `encoding="UTF-16"`, `encoding="UTF-8"`, 1)), &p) != nil {
				continue
			}
			viste[nome] = true
			if strings.EqualFold(strings.TrimSpace(p.Protected), "true") {
				p.Key = ""
			}
			nomeRete := p.SSID.Name
			if nomeRete == "" {
				nomeRete = p.Name
			}
			if nomeRete == "" {
				nomeRete = nome
			}
			auth := strings.TrimSpace(p.Auth)
			// reti dell'ufficio o della scuola (WPA2/WPA3-Enterprise): non c'è una password della rete
			ent := strings.HasPrefix(auth, "WPA") && !strings.Contains(auth, "PSK") && !strings.Contains(auth, "SAE") && p.Key == ""
			out = append(out, map[string]interface{}{"name": nomeRete, "password": p.Key, "open": strings.EqualFold(auth, "open"), "enterprise": ent})
		}
		pWlanFreeMemory.Call(uintptr(profili))
	}
	if profiliVisti > 0 && profiliKo == profiliVisti {
		return nil, false // le reti ci sono ma Windows non ne ha data nessuna: non è "nessuna rete"
	}
	sort.Slice(out, func(a, b int) bool { return out[a]["name"].(string) < out[b]["name"].(string) })
	return out, true
}
