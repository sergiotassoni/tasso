package main

// 3.3.5: alcune riparazioni di Risolvi fermano un servizio di Windows (audio, stampa, ricerca...) e poi lo
// riaccendono. Se il passaggio viene fermato in mezzo ("Interrompi" o tempo scaduto) PowerShell si chiude
// prima di riaccenderlo e il suono, la stampa o la ricerca restano spenti fino al riavvio. Qui, prima del
// passaggio, Tasso segna quali di quei servizi (e quelli che dipendono da loro) erano accesi, e dopo
// riaccende quelli rimasti spenti. Uno che era già spento, o disattivato, non si tocca mai.

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// serviziDaPassi: i servizi che gli script fermano con Stop-ServiceLimited o Restart-ServiceLimited (il
// test controlla che ci siano tutti).
var serviziDaPassi = []string{"Audiosrv", "AudioEndpointBuilder", "Spooler", "WSearch", "wuauserv", "bits", "cryptsvc",
	"msiserver", "bthserv", "BTAGService", "BthAvctpSvc", "stisvc", "ShellHWDetection", "FrameServer", "WlanSvc",
	"RasMan", "IKEEXT", "PolicyAgent", "SstpSvc", "FontCache", "FontCache3.0.0.0", "W32Time"}

// serviziAccesi: quelli di serviziDaPassi accesi adesso e, in dipendenti, quelli accesi che dipendono da loro.
func serviziAccesi() (nominati, dipendenti []string) {
	visti := map[string]bool{}
	for _, n := range serviziDaPassi {
		visti[strings.ToLower(n)] = true
	}
	for _, n := range serviziDaPassi {
		st, _, ok := servizioStatoNum(n)
		if !ok || st != windows.SERVICE_RUNNING {
			continue
		}
		nominati = append(nominati, n)
		for _, d := range servizioDipendentiAccesi(n) {
			if l := strings.ToLower(d); !visti[l] {
				visti[l] = true
				dipendenti = append(dipendenti, d)
			}
		}
	}
	return
}

// servizioDipendentiAccesi: i servizi accesi che si fermano insieme a questo.
func servizioDipendentiAccesi(nome string) []string {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return nil
	}
	defer windows.CloseServiceHandle(m)
	n, _ := windows.UTF16PtrFromString(nome)
	h, err := windows.OpenService(m, n, windows.SERVICE_ENUMERATE_DEPENDENTS)
	if err != nil {
		return nil
	}
	defer windows.CloseServiceHandle(h)
	var serve, quanti uint32
	err = windows.EnumDependentServices(h, windows.SERVICE_ACTIVE, nil, 0, &serve, &quanti)
	if err != syscall.ERROR_MORE_DATA || serve == 0 {
		return nil
	}
	b := make([]uint64, serve/8+1) // uint64: allineato per la struttura
	p := (*windows.ENUM_SERVICE_STATUS)(unsafe.Pointer(&b[0]))
	if windows.EnumDependentServices(h, windows.SERVICE_ACTIVE, p, uint32(len(b)*8), &serve, &quanti) != nil {
		return nil
	}
	var out []string
	for _, s := range unsafe.Slice(p, quanti) {
		out = append(out, windows.UTF16PtrToString(s.ServiceName))
	}
	return out
}

// riaccendiServizi riaccende quelli rimasti spenti; uno che si sta ancora fermando lo aspetta (al massimo
// fino a fine). stato e avvia sono le funzioni vere, o finte nel test.
func riaccendiServizi(nomi []string, fine time.Time, stato func(string) (uint32, uint32, bool), avvia func(string) bool) (riaccesi []string) {
	const disattivato = 4
	for _, n := range nomi {
		for {
			st, avvio, ok := stato(n)
			if !ok || avvio == disattivato || (st != windows.SERVICE_STOPPED && st != windows.SERVICE_STOP_PENDING) {
				break
			}
			if st == windows.SERVICE_STOPPED {
				if avvia(n) {
					riaccesi = append(riaccesi, n)
				}
				break
			}
			if time.Now().After(fine) {
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
	}
	return
}

// conServiziRiaccesi esegue il passaggio e poi riaccende i servizi rimasti spenti. Se il passaggio è
// finito da solo dei servizi nominati si è già occupato lui: restano solo quelli dipendenti.
func conServiziRiaccesi(ctx context.Context, s Step, onMsg func(string), esegui func() psResult) psResult {
	ferma := strings.Contains(s.Script, "-ServiceLimited @(") || strings.Contains(s.Script, "-ServiceLimited $")
	rete := strings.Contains(s.Script, "'/release'")
	if !ferma && !rete {
		return esegui()
	}
	var nominati, dipendenti []string
	if ferma {
		nominati, dipendenti = serviziAccesi()
	}
	r := esegui()
	interrotto := ctx.Err() != nil || r.TooSlow || r.Err != nil
	if interrotto && rete {
		// fermato fra "stacca l'indirizzo" e "rinnova": senza, il PC resterebbe senza internet
		go func() { defer guard("rinnovaIndirizzo"); rinnovaIndirizzo() }()
	}
	nomi := dipendenti
	if interrotto {
		nomi = append(append([]string{}, nominati...), dipendenti...)
	}
	if len(nomi) == 0 {
		return r
	}
	fatto := make(chan []string, 1)
	go func() {
		defer guard("riaccendiServizi")
		fatto <- riaccendiServizi(nomi, time.Now().Add(time.Minute), servizioStatoNum, func(n string) bool { return servizioComanda(n, false) })
	}()
	select { // di solito un attimo; un servizio lento a fermarsi si finisce di sistemare in sottofondo
	case l := <-fatto:
		if interrotto && len(l) > 0 && onMsg != nil {
			onMsg("Passaggio fermato a metà: ho riacceso i servizi di Windows che aveva spento.")
		}
	case <-time.After(15 * time.Second):
	}
	return r
}

func rinnovaIndirizzo() {
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return
	}
	c, annulla := context.WithTimeout(context.Background(), 90*time.Second)
	defer annulla()
	cmd := exec.CommandContext(c, filepath.Join(sys, "ipconfig.exe"), "/renew")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	_ = cmd.Run()
}
