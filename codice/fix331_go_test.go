package main

import (
	"testing"
	"time"

	"tasso/dock"
)

// 3.3.1 (fix331-go): notifiche, clip, ping e misura della finestra dell'isola.

func avvisiDaCapo() {
	dkAvLista, dkAvTolti, dkAvFermo, dkAvGiro = nil, map[string]int64{}, false, 0
}

func TestAvvisoOraGiusta(t *testing.T) {
	now := int64(1_800_000_000)
	for _, c := range []struct{ ora, want int64 }{{0, now}, {-5, now}, {now + 3600, now}, {now + 30, now + 30}, {now - 600, now - 600}} {
		if g := dkAvOraGiusta(c.ora, now); g != c.want {
			t.Errorf("ora %d: %d, voluta %d", c.ora, g, c.want)
		}
	}
}

func TestAvvisoDoppioneTieneLetto(t *testing.T) {
	avvisiDaCapo()
	now := time.Now().Unix()
	dkAvMu.Lock()
	defer dkAvMu.Unlock()
	a := &dkAvviso{ID: "1", App: "whatsapp", NomeApp: "WhatsApp", Titolo: "Mamma", Testo: "ciao", Ora: now - 60}
	if unito, ok := dkAvMetti(a); !ok || unito {
		t.Fatalf("primo avviso: ok=%v unito=%v", ok, unito)
	}
	a.Letto = true
	b := &dkAvviso{ID: "2", App: "whatsapp", NomeApp: "WhatsApp", Titolo: "Mamma", Testo: "ciao", Ora: now}
	unito, ok := dkAvMetti(b)
	if !ok || !unito {
		t.Fatalf("doppione: ok=%v unito=%v", ok, unito)
	}
	if len(dkAvLista) != 1 || dkAvLista[0].ID != "2" || !dkAvLista[0].Letto {
		t.Fatalf("resta il nuovo, letto: %+v", dkAvLista[0])
	}
	// la copia vecchia rimandata da Windows (lettura ripartita) non rientra
	if _, ok := dkAvMetti(&dkAvviso{ID: "1", App: "whatsapp", Titolo: "Mamma", Testo: "ciao", Ora: now - 60}); ok {
		t.Fatal("il doppione già unito è rientrato")
	}
}

func TestAvvisoPiuTardiNonTorna(t *testing.T) {
	avvisiDaCapo()
	now := time.Now().Unix()
	dkAvMu.Lock()
	dkAvMetti(&dkAvviso{ID: "7", App: "discord", Titolo: "x", Ora: now})
	dkAvMu.Unlock()
	dockAvvisoTogli("7")
	dkAvMu.Lock()
	_, ok := dkAvMetti(&dkAvviso{ID: "7", App: "discord", Titolo: "x", Ora: now})
	dkAvMu.Unlock()
	if ok {
		t.Fatal("\"Più tardi\": l'avviso è tornato come nuovo")
	}
	// Windows non ce l'ha più: si dimentica
	dockAvvisiTieniSolo(nil)
	if len(dkAvTolti) != 0 {
		t.Fatalf("tolti ancora ricordati: %v", dkAvTolti)
	}
}

func TestAvvisiAttuali(t *testing.T) {
	avvisiDaCapo()
	now := time.Now().Unix()
	dkAvMu.Lock()
	for _, id := range []string{"10", "11", "12"} {
		dkAvMetti(&dkAvviso{ID: id, App: "telegram", Titolo: id, Ora: now})
	}
	dkAvMu.Unlock()
	if ids := idsAttuali(" 11, 99 ,"); len(ids) != 2 || ids[0] != "11" || ids[1] != "99" {
		t.Fatalf("idsAttuali: %v", ids)
	}
	dockAvvisiTieniSolo(idsAttuali("11,99"))
	if len(dkAvLista) != 1 || dkAvLista[0].ID != "11" {
		t.Fatalf("restano solo quelli di Windows: %d", len(dkAvLista))
	}
	dockAvvisiTieniSolo(idsAttuali(""))
	if len(dkAvLista) != 0 {
		t.Fatal("ATTUALI vuoto: la lista deve svuotarsi")
	}
}

func TestAvvisiMax30(t *testing.T) {
	avvisiDaCapo()
	now := time.Now().Unix()
	dkAvMu.Lock()
	defer dkAvMu.Unlock()
	for i := 0; i < 40; i++ {
		dkAvMetti(&dkAvviso{ID: string(rune('A'+i%26)) + string(rune('a'+i/26)), App: "steam", Titolo: "t", Testo: string(rune('a' + i)), Ora: now - int64(40-i)})
	}
	if len(dkAvLista) != dkAvMax {
		t.Fatalf("tenuti %d, massimo %d", len(dkAvLista), dkAvMax)
	}
}

func TestClipPerche(t *testing.T) {
	if clipPerche(true) != "nessunFile" || clipPerche(false) != "nessunGioco" {
		t.Fatal("motivo della clip sbagliato")
	}
	// "Salvo la clip…" deve durare più dell'attesa del file (l'esito ne prende il posto)
	if dkClipAttesa+3*time.Second <= dkClipAttesa+700*time.Millisecond {
		t.Fatal("inCorso troppo corto")
	}
}

func TestPingTieneUltimoBuono(t *testing.T) {
	dkPingMu.Lock()
	defer dkPingMu.Unlock()
	dkPing, dkPingOK = -1, time.Time{}
	t0 := time.Now()
	if dkPingValore(t0) != -1 {
		t.Fatal("senza risposte deve essere -1")
	}
	dkPingTieni(23, t0)
	dkPingTieni(-1, t0.Add(3*time.Second)) // pacchetto perso
	if v := dkPingValore(t0.Add(3 * time.Second)); v != 23 {
		t.Fatalf("pacchetto perso: %v, voluto 23", v)
	}
	if v := dkPingValore(t0.Add(16 * time.Second)); v != -1 {
		t.Fatalf("dopo 15 s senza risposta: %v, voluto -1", v)
	}
}

func TestUnioneFinestra(t *testing.T) {
	// di lato (dx): isola chiusa stretta e alta, avviso largo e basso, stesso bordo destro
	filo := dock.Rett{L: 1852, T: 443, R: 1920, B: 637}
	avv := dock.Rett{L: 1568, T: 500, R: 1920, B: 580}
	u, ok := dkUnione(filo, avv)
	if !ok || u != (dock.Rett{L: 1568, T: 443, R: 1920, B: 637}) {
		t.Fatalf("unione: %+v %v", u, ok)
	}
	if _, ok := dkUnione(avv, dock.Rett{L: 1600, T: 510, R: 1920, B: 570}); ok {
		t.Fatal("la finestra copre già la misura nuova: niente da fare")
	}
	if _, ok := dkUnione(dock.Rett{}, avv); ok {
		t.Fatal("finestra mai messa: niente unione")
	}
}

func TestAttesaMisuraPostoNuovo(t *testing.T) {
	v := dock.Rett{L: 10, T: 400, R: 78, B: 594}
	r := dock.Rett{L: 10, T: 400, R: 182, B: 464}
	if a := dkAttesaMisura(dkFilo, dkFilo, v, r, true, false); a != 420*time.Millisecond {
		t.Fatalf("stesso posto: %v", a)
	}
	if a := dkAttesaMisura(dkFilo, dkFilo, v, r, true, true); a != 0 {
		t.Fatalf("posto appena cambiato: %v, voluto 0", a)
	}
	if a := dkAttesaMisura(dkSbircia, dkFilo, v, r, true, false); a != 200*time.Millisecond {
		t.Fatalf("avviso -> filo: %v", a)
	}
}

func TestDoppioTocco(t *testing.T) {
	if dkDoppioTocco("gioco:prova", time.Second) {
		t.Fatal("primo tocco scartato")
	}
	if !dkDoppioTocco("gioco:prova", time.Second) {
		t.Fatal("secondo tocco subito dopo non scartato")
	}
	if dkDoppioTocco("gioco:altro", time.Second) {
		t.Fatal("un altro gioco non è un doppio tocco")
	}
}
