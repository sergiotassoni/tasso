//go:build windows

package main

// Collaudo 3.3.2 (B-06): un indirizzo privato (192.168.x, 10.x) non vuol dire rete di casa: anche il
// Wi-Fi di un bar o di un hotel li usa. Tasso chiede a Windows (Network List Manager, COM, niente
// PowerShell) di che tipo è la rete della scheda su cui ascolta il telecomando: se è "Pubblica" la
// pagina Telecomando lo dice. Il firewall di Windows, sulle reti pubbliche, di solito blocca già le
// connessioni in entrata: l'avviso serve a sapere perché il telefono non si collega, e a non
// cambiare la rete in "Privata" in un posto pubblico.

import (
	"net"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var iidINetworkListManager = windows.GUID{Data1: 0xDCB00000, Data2: 0x570F, Data3: 0x4A9B, Data4: [8]byte{0x8D, 0x69, 0x19, 0x9F, 0xDB, 0xA5, 0x72, 0x3B}}

// Categorie della rete (NLM_NETWORK_CATEGORY).
const (
	nlmPubblica = 0
	nlmPrivata  = 1
	nlmDominio  = 2
)

// categoria della rete del telecomando, riletta al massimo ogni 15 secondi
var telReteCat struct {
	mu  sync.Mutex
	ip  string
	cat string // "pubblica", "privata", "dominio" o "" (non si sa)
	at  time.Time
}

// telCategoriaRete: il tipo di rete (come lo dice Windows) della scheda con l'indirizzo ip.
func telCategoriaRete(ip string) string {
	if ip == "" {
		return ""
	}
	telReteCat.mu.Lock()
	if telReteCat.ip == ip && time.Since(telReteCat.at) < 15*time.Second {
		c := telReteCat.cat
		telReteCat.mu.Unlock()
		return c
	}
	telReteCat.mu.Unlock()
	c := ""
	func() {
		defer guard("telecomando:categoria")
		if guid := schedaDiIP(net.ParseIP(ip)); guid != "" {
			c = categoriaDiScheda(guid)
		}
	}()
	telReteCat.mu.Lock()
	telReteCat.ip, telReteCat.cat, telReteCat.at = ip, c, time.Now()
	telReteCat.mu.Unlock()
	return c
}

// schedaDiIP: il GUID ("{...}") della scheda di rete che ha l'indirizzo ip ("" se non c'è).
func schedaDiIP(ip net.IP) string {
	if ip == nil {
		return ""
	}
	n := uint32(16 << 10)
	for tent := 0; tent < 3; tent++ {
		buf := make([]byte, n)
		a := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0]))
		err := windows.GetAdaptersAddresses(windows.AF_INET, windows.GAA_FLAG_SKIP_ANYCAST|windows.GAA_FLAG_SKIP_MULTICAST|windows.GAA_FLAG_SKIP_DNS_SERVER, 0, a, &n)
		if err == windows.ERROR_BUFFER_OVERFLOW {
			continue
		}
		if err != nil {
			return ""
		}
		for ; a != nil; a = a.Next {
			for u := a.FirstUnicastAddress; u != nil; u = u.Next {
				if u.Address.IP().Equal(ip) {
					return windows.BytePtrToString(a.AdapterName)
				}
			}
		}
		return ""
	}
	return ""
}

// categoriaDiScheda: "pubblica", "privata", "dominio" per la rete della scheda guid ("" = non si sa).
// INetworkListManager 9 GetNetworkConnections; IEnumNetworkConnections 8 Next;
// INetworkConnection 7 GetNetwork, 12 GetAdapterId; INetwork 18 GetCategory.
func categoriaDiScheda(guid string) string {
	g, err := windows.GUIDFromString(guid)
	if err != nil {
		return ""
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := pCoInitializeEx.Call(0, 0) // COINIT_MULTITHREADED, su un filo tutto suo
	if hrOK(hr) {
		defer pCoUninit.Call()
	} else if uint32(hr) != 0x80010106 { // RPC_E_CHANGED_MODE: COM c'è già, va bene lo stesso
		return ""
	}
	var m comObj
	r, _, _ := pCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidNetworkListManager)), 0, 1, // CLSCTX_INPROC_SERVER
		uintptr(unsafe.Pointer(&iidINetworkListManager)), uintptr(unsafe.Pointer(&m)))
	if !hrOK(r) || m == 0 {
		return ""
	}
	defer m.release()
	var en comObj
	if !hrOK(m.call(9, uintptr(unsafe.Pointer(&en)))) || en == 0 {
		return ""
	}
	defer en.release()
	for i := 0; i < 64; i++ {
		var c comObj
		var presi uint32
		if r := en.call(8, 1, uintptr(unsafe.Pointer(&c)), uintptr(unsafe.Pointer(&presi))); r != 0 || presi != 1 || c == 0 {
			return "" // S_FALSE (finite) o errore
		}
		cat := func() string {
			defer c.release()
			var id windows.GUID
			if !hrOK(c.call(12, uintptr(unsafe.Pointer(&id)))) || id != g {
				return "-"
			}
			var rete comObj
			if !hrOK(c.call(7, uintptr(unsafe.Pointer(&rete)))) || rete == 0 {
				return ""
			}
			defer rete.release()
			var k int32
			if !hrOK(rete.call(18, uintptr(unsafe.Pointer(&k)))) {
				return ""
			}
			switch k {
			case nlmPubblica:
				return "pubblica"
			case nlmPrivata:
				return "privata"
			case nlmDominio:
				return "dominio"
			}
			return ""
		}()
		if cat != "-" {
			return cat
		}
	}
	return ""
}

// telIPDaIndirizzo: "192.168.1.5:47474" -> "192.168.1.5".
func telIPDaIndirizzo(a string) string {
	if h, _, err := net.SplitHostPort(a); err == nil {
		return h
	}
	return strings.TrimSpace(a)
}
