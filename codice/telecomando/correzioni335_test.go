package telecomando

import (
	"net"
	"net/http"
	"testing"
	"time"
)

// 19: un tocco rimasto fermo nella rete si scarta; gli orologi diversi e lenti no.
func TestV335ToccoVecchio(t *testing.T) {
	s := &Server{}
	ora := time.Now()
	manda := func(dopo, telefono int, sigla string) bool {
		return s.vecchio("d", Tocco{Tipo: "clic", Ora: float64(1000 + telefono), Sigla: sigla}, ora.Add(time.Duration(dopo)*time.Millisecond))
	}
	for i, c := range []struct {
		dopo, tel int
		sigla     string
		vuoi      bool
	}{
		{0, 0, "a", false}, {1050, 1000, "a", false}, {9000, 2000, "a", true}, {9100, 9000, "a", false},
		{60000, 20000, "a", true},               // telefono addormentato, stessa sigla: si scarta
		{60100, 20100, "b", false},              // sigla nuova: si riparte
		{36060100, 36020100 - 1700, "b", false}, // 10 ore dopo, orologio del telefono indietro di 1,7 s
	} {
		if g := manda(c.dopo, c.tel, c.sigla); g != c.vuoi {
			t.Errorf("caso %d: %v", i, g)
		}
	}
	if s.vecchio("d", Tocco{Tipo: "clic"}, ora) {
		t.Error("senza ora passa")
	}
}

// Ascolto interrotto da solo: si riapre; spento da Tasso: no.
func TestV335AscoltoRiaperto(t *testing.T) {
	riapriDopo = 30 * time.Millisecond
	defer func() { riapriDopo = 3 * time.Second }()
	s := Nuovo(Ospite{}, NuovaChiave())
	var ip net.IP
	ind0, _ := net.InterfaceAddrs()
	for _, a := range ind0 {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
			ip = n.IP
		}
	}
	if ip == nil {
		t.Skip("nessuna rete di casa qui")
	}
	if err := s.Avvia(ip, []int{0}); err != nil {
		t.Fatal(err)
	}
	ind := s.Indirizzo()
	s.mu.Lock()
	ln := s.ln
	s.mu.Unlock()
	_ = ln.Close()
	time.Sleep(400 * time.Millisecond)
	r, err := http.Get("http://" + ind + "/")
	if err != nil {
		t.Fatal("non si è riaperto:", err)
	}
	r.Body.Close()
	s.Ferma()
	time.Sleep(200 * time.Millisecond)
	if c, err := net.DialTimeout("tcp", ind, 300*time.Millisecond); err == nil {
		c.Close()
		t.Fatal("spento ma ascolta ancora")
	}
}
