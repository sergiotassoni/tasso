// Package telecomando: Tasso Telecomando, la parte che non dipende da Windows (e si prova anche su
// Linux con go test): il piccolo server della rete di casa, la chiave segreta, il limite ai
// tentativi, la scelta dell'indirizzo della rete locale, la riduzione dello schermo e i conti delle
// coordinate per il mouse. La cattura dello schermo e i clic veri sono in telecomando_*_windows.go.
//
// Regole (Sergio, 9/12):
//   - si accende solo dall'interruttore (spento di base) e ascolta solo sull'indirizzo della rete
//     privata di casa (192.168.x.x, 10.x.x.x, 172.16-31.x.x), mai su tutte le schede (0.0.0.0);
//   - senza la chiave giusta risponde 403 e, dopo troppi tentativi sbagliati, chi prova resta fuori;
//   - niente va fuori dalla rete di casa: nessun servizio esterno, nessuna libreria da internet.
package telecomando

import (
	"net"
	"strings"
)

// IPPrivato: l'indirizzo è della rete di casa (IPv4 privato, RFC 1918).
func IPPrivato(ip net.IP) bool {
	v4 := ip.To4()
	if v4 == nil {
		return false
	}
	switch {
	case v4[0] == 10:
		return true
	case v4[0] == 172 && v4[1] >= 16 && v4[1] <= 31:
		return true
	case v4[0] == 192 && v4[1] == 168:
		return true
	}
	return false
}

// Candidato: un indirizzo IPv4 di una scheda di rete del PC.
type Candidato struct {
	Scheda string // nome della scheda ("Wi-Fi", "Ethernet", "vEthernet (WSL)"...)
	IP     net.IP
}

// schedaVirtuale: schede che non portano alla rete di casa (macchine virtuali, VPN, Bluetooth):
// il telefono non le raggiunge.
func schedaVirtuale(nome string) bool {
	n := strings.ToLower(nome)
	for _, p := range []string{"virtual", "vmware", "vbox", "hyper-v", "vethernet", "wsl", "loopback",
		"bluetooth", "docker", "tap-", "tun", "wintun", "wireguard", "zerotier", "hamachi", "tailscale",
		"npcap", "teredo", "isatap", "pseudo"} {
		if strings.Contains(n, p) {
			return true
		}
	}
	return false
}

// schedaVPN (3.3.3, P15): schede di VPN e reti "sovrapposte" (Tailscale, WireGuard, ZeroTier...): il
// telefono di casa non c'è, ci sono altri PC della VPN. Il telecomando non ascolta mai lì.
func schedaVPN(nome string) bool {
	n := strings.ToLower(nome)
	for _, p := range []string{"tap-", "tun", "wintun", "wireguard", "zerotier", "hamachi", "tailscale",
		"vpn", "nordlynx", "openvpn", "anyconnect", "fortinet", "forticlient", "globalprotect", "pangp",
		"cloudflare warp", "mullvad", "radmin"} {
		if strings.Contains(n, p) {
			return true
		}
	}
	return false
}

// ScegliIP sceglie l'indirizzo su cui ascoltare: deve essere privato. Se preferito (l'indirizzo
// che Windows usa per uscire, vedi IPDiUscita) è tra i candidati privati vince lui, ma solo se è di
// una scheda vera (3.3.3, P15: con una VPN accesa l'uscita è la VPN); se no il primo di una scheda vera
// (Wi-Fi, Ethernet), preferendo 192.168 (le reti di casa) a 10 e 172. Le schede di VPN non si scelgono
// mai. nil = nessuna rete di casa.
func ScegliIP(c []Candidato, preferito net.IP) net.IP {
	var priv []Candidato
	vere := false
	for _, x := range c {
		if x.IP == nil || !IPPrivato(x.IP) || schedaVPN(x.Scheda) {
			continue
		}
		priv = append(priv, x)
		if !schedaVirtuale(x.Scheda) {
			vere = true
		}
	}
	if preferito != nil && IPPrivato(preferito) {
		for _, x := range priv {
			// una scheda virtuale (Hyper-V con switch esterno) vince solo se non c'è nessuna scheda vera
			if x.IP.Equal(preferito) && (!schedaVirtuale(x.Scheda) || !vere) {
				return x.IP.To4()
			}
		}
	}
	punti := func(x Candidato) int {
		p := 0
		if !schedaVirtuale(x.Scheda) {
			p += 10
		}
		if x.IP.To4()[0] == 192 {
			p += 2
		} else if x.IP.To4()[0] == 10 {
			p++
		}
		n := strings.ToLower(x.Scheda)
		if strings.Contains(n, "wi-fi") || strings.Contains(n, "wifi") || strings.Contains(n, "wlan") || strings.Contains(n, "ethernet") {
			p += 3
		}
		return p
	}
	var meglio net.IP
	mp := -1
	for _, x := range priv {
		if p := punti(x); p > mp {
			meglio, mp = x.IP.To4(), p
		}
	}
	return meglio
}

// Candidati: gli IPv4 delle schede accese del PC (libreria standard, nessun programma esterno).
func Candidati() []Candidato {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []Candidato
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip.To4() != nil {
				out = append(out, Candidato{Scheda: i.Name, IP: ip.To4()})
			}
		}
	}
	return out
}

// IPDiUscita: l'indirizzo della scheda che Windows usa per la rete. Un "collegamento" UDP non
// manda nessun pacchetto: chiede solo a Windows quale scheda userebbe. Nessun dato esce dal PC.
func IPDiUscita() net.IP {
	c, err := net.Dial("udp4", "192.0.2.1:9") // indirizzo di documentazione (RFC 5737): mai contattato
	if err != nil {
		return nil
	}
	defer c.Close()
	if a, ok := c.LocalAddr().(*net.UDPAddr); ok {
		return a.IP.To4()
	}
	return nil
}
