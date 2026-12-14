package main

import (
	"testing"
	"time"
)

// 3.3.1 (fix331-avvisi, fin331-12): doppioni, "Segna lette" e chiamate vecchie.

// Luca scrive "ok", lo leggi, dopo 10 minuti riscrive "ok": è un messaggio nuovo, non resta letto.
func TestAvvisoDoppioneNuovoVero(t *testing.T) {
	avvisiDaCapo()
	now := time.Now().Unix()
	dkAvMu.Lock()
	defer dkAvMu.Unlock()
	a := &dkAvviso{ID: "1", App: "whatsapp", NomeApp: "WhatsApp", Titolo: "Luca", Testo: "ok", Ora: now - 600}
	dkAvMetti(a)
	a.Letto = true
	b := &dkAvviso{ID: "2", App: "whatsapp", NomeApp: "WhatsApp", Titolo: "Luca", Testo: "ok", Ora: now}
	unito, ok := dkAvMetti(b)
	if !ok || !unito {
		t.Fatalf("doppione: ok=%v unito=%v", ok, unito)
	}
	if len(dkAvLista) != 1 || dkAvLista[0].Letto || !dkAvLista[0].rinnovato {
		t.Fatalf("10 minuti dopo: deve essere nuovo (non letto, rinnovato): %+v", *dkAvLista[0])
	}
	// la stessa notifica rimandata da Windows 30 secondi dopo resta letta
	avvisiDaCapo()
	c := &dkAvviso{ID: "3", App: "whatsapp", NomeApp: "WhatsApp", Titolo: "Luca", Testo: "ok", Ora: now - 30, Letto: true}
	dkAvMetti(c)
	d := &dkAvviso{ID: "4", App: "whatsapp", NomeApp: "WhatsApp", Titolo: "Luca", Testo: "ok", Ora: now}
	dkAvMetti(d)
	if !dkAvLista[0].Letto || dkAvLista[0].rinnovato {
		t.Fatalf("rimandata dopo 30 s: resta letta: %+v", *dkAvLista[0])
	}
}

// "Segna lette" segna solo quelle che la pagina aveva.
func TestAvvisiLettiSoloViste(t *testing.T) {
	avvisiDaCapo()
	now := time.Now().Unix()
	dkAvMu.Lock()
	for i, id := range []string{"a", "b", "c"} {
		dkAvMetti(&dkAvviso{ID: id, App: "telegram", Titolo: id, Ora: now - int64(3-i)})
	}
	dkAvMu.Unlock()
	dockAvvisiLetti("a, b")
	dkAvMu.Lock()
	defer dkAvMu.Unlock()
	for _, x := range dkAvLista {
		if x.Letto != (x.ID != "c") {
			t.Errorf("%s: letto=%v", x.ID, x.Letto)
		}
	}
}
