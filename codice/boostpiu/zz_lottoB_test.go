package boostpiu

import "testing"

// Punto 93 (3.3.3): il Boost può mettere in pausa i download (DoSvc), mai Windows Update né BITS.
func TestLottoB_P93_SoloDownload(t *testing.T) {
	got := Pulisci(&Stato{Servizi: []string{"dosvc", "DoSvc", "wuauserv", "BITS", "UsoSvc", "WSearch"}})
	if got == nil || len(got.Servizi) != 2 || got.Servizi[0] != "DoSvc" || got.Servizi[1] != "WSearch" {
		t.Fatalf("servizi tenuti: %+v", got)
	}
	if !ServizioDaFermare("DoSvc", true, AvvioAutomatico) || ServizioDaFermare("DoSvc", true, AvvioManuale) || ServizioDaFermare("wuauserv", true, AvvioAutomatico) {
		t.Error("regole del servizio dei download")
	}
	if !ServizioDaRiaccendere("DoSvc", true, AvvioAutomatico) {
		t.Error("DoSvc fermato dal Boost deve riaccendersi")
	}
}
