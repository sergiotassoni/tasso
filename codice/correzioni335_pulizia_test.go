package main

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// 10: ogni servizio che uno script ferma sta in serviziDaPassi, se no "Interrompi" lo lascia spento.
func TestV335ServiziTutti(t *testing.T) {
	re := regexp.MustCompile(`(?:Stop|Restart)-ServiceLimited @\(([^)]*)\)|\$svcs = @\(([^)]*)\)`)
	nome := regexp.MustCompile(`'([^']+)'`)
	n := 0
	for _, s := range g3TuttiIPassi() {
		for _, m := range re.FindAllStringSubmatch(s.Script, -1) {
			for _, x := range nome.FindAllStringSubmatch(m[1]+m[2], -1) {
				n++
				if !slices.Contains(serviziDaPassi, x[1]) {
					t.Errorf("%s: manca %s", s.ID, x[1])
				}
			}
		}
	}
	if n < 15 {
		t.Fatalf("trovati solo %d servizi negli script", n)
	}
}

func TestV335RiaccendiServizi(t *testing.T) {
	giri := 0
	stato := func(n string) (uint32, uint32, bool) {
		switch n {
		case "spento":
			return windows.SERVICE_STOPPED, 2, true
		case "disattivato":
			return windows.SERVICE_STOPPED, 4, true
		case "acceso":
			return windows.SERVICE_RUNNING, 2, true
		case "lento":
			if giri++; giri < 3 {
				return windows.SERVICE_STOP_PENDING, 2, true
			}
			return windows.SERVICE_STOPPED, 2, true
		}
		return 0, 0, false
	}
	var avviati []string
	got := riaccendiServizi([]string{"spento", "disattivato", "acceso", "lento", "manca"}, time.Now().Add(5*time.Second), stato,
		func(n string) bool { avviati = append(avviati, n); return true })
	if strings.Join(got, ",") != "spento,lento" || strings.Join(avviati, ",") != "spento,lento" {
		t.Fatalf("%v %v", got, avviati)
	}
}

// 11: un servizio che non riparte non può avere la spunta verde.
func TestV335NonRipartitoFailed(t *testing.T) {
	for _, s := range g3TuttiIPassi() {
		for _, r := range strings.Split(s.Script, "\n") {
			for _, f := range []string{"il servizio audio non è partito", "Il servizio di stampa non è ripartito", "La ricerca di Windows non è ripartita: riavvia"} {
				if i := strings.Index(r, f); i >= 0 && !strings.Contains(r[i:], "FAILED") {
					t.Errorf("%s: %s", s.ID, r)
				}
			}
		}
	}
}
