package tempcpu

import (
	"errors"
	"sync"
	"testing"
	"time"
)

// finto: le azioni di Windows contate, con l'esito scelto dal test.
type finto struct {
	mu                         sync.Mutex
	firme, chiusure, avvii     int
	firmaErr                   error
	chiudeOk, avviaOk, parteOk bool
	liberati                   int
}

func (f *finto) passi() PassiAuto {
	return PassiAuto{
		Firma: func() (func(), error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.firme++
			if f.firmaErr != nil {
				return nil, f.firmaErr
			}
			return func() { f.mu.Lock(); f.liberati++; f.mu.Unlock() }, nil
		},
		Chiudi:  func() bool { f.mu.Lock(); defer f.mu.Unlock(); f.chiusure++; return f.chiudeOk },
		Avvia:   func() bool { f.mu.Lock(); defer f.mu.Unlock(); f.avvii++; return f.avviaOk },
		Partito: func() bool { return f.parteOk },
	}
}

func nuovoFinto() *finto { return &finto{chiudeOk: true, avviaOk: true, parteOk: true} }

// orologio finto
type orologio struct{ t time.Time }

func (o *orologio) ora() time.Time         { return o.t }
func (o *orologio) avanti(d time.Duration) { o.t = o.t.Add(d) }
func nuovoOrologio() *orologio             { return &orologio{t: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)} }
func casoChiuso() CasoAuto                 { return CasoAuto{Acceso: true, Trovato: true} }
func casoAcceso(scaduta bool) CasoAuto {
	return CasoAuto{Acceso: true, Trovato: true, HwinfoAcceso: true, MemoriaScaduta: scaduta}
}
func controlla(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Fatalf("esito %q, volevo %q", got, want)
	}
}

func TestAutoAvviaQuandoServe(t *testing.T) {
	var g Guardiano
	f, o := nuovoFinto(), nuovoOrologio()
	controlla(t, g.Esegui(casoChiuso(), f.passi(), o.ora), AutoAvviato)
	if f.firme != 1 || f.avvii != 1 || f.liberati != 1 {
		t.Fatalf("firme %d avvii %d liberati %d: volevo 1 1 1", f.firme, f.avvii, f.liberati)
	}
}

func TestAutoNonAvviaSenzaBisogno(t *testing.T) {
	casi := map[string]struct {
		c    CasoAuto
		want string
	}{
		"impostazione spenta": {CasoAuto{Acceso: false, Trovato: true}, AutoSpenta},
		"temperatura c'è":     {CasoAuto{Acceso: true, Trovato: true, TempArriva: true}, AutoTempOk},
		"già acceso":          {casoAcceso(false), AutoGiaAcceso},
		"non trovato":         {CasoAuto{Acceso: true}, AutoManca},
		// la memoria scaduta di un HWiNFO aperto dall'utente: Tasso non lo chiude da solo
		"acceso dall'utente, memoria scaduta": {casoAcceso(true), AutoGiaAcceso},
	}
	for nome, cs := range casi {
		var g Guardiano
		f, o := nuovoFinto(), nuovoOrologio()
		if got := g.Esegui(cs.c, f.passi(), o.ora); got != cs.want {
			t.Errorf("%s: esito %q, volevo %q", nome, got, cs.want)
		}
		if f.firme+f.avvii+f.chiusure != 0 {
			t.Errorf("%s: ha toccato HWiNFO (firme %d, avvii %d, chiusure %d)", nome, f.firme, f.avvii, f.chiusure)
		}
	}
}

func TestAutoImpostazioneSpentaMaiAnchePiuTardi(t *testing.T) {
	var g Guardiano
	f, o := nuovoFinto(), nuovoOrologio()
	c := casoChiuso()
	c.Acceso = false
	for i := 0; i < 50; i++ {
		controlla(t, g.Esegui(c, f.passi(), o.ora), AutoSpenta)
		o.avanti(AutoGiro)
	}
	if f.avvii != 0 || f.firme != 0 {
		t.Fatal("con l'impostazione spenta Tasso ha aperto HWiNFO")
	}
}

func TestAutoLimiteDiTempo(t *testing.T) {
	var g Guardiano
	f, o := nuovoFinto(), nuovoOrologio()
	controlla(t, g.Esegui(casoChiuso(), f.passi(), o.ora), AutoAvviato)
	// HWiNFO acceso: niente; poi sparisce per un'altra ragione subito dopo che Tasso l'ha chiuso
	o.avanti(time.Minute)
	g.SegnaChiusoDaTasso(o.ora())
	o.avanti(30 * time.Second)
	// chiuso da Tasso (non dall'utente): conta solo il limite dei 10 minuti
	controlla(t, g.Esegui(casoChiuso(), f.passi(), o.ora), AutoPresto)
	o.avanti(AutoOgni - 90*time.Second - time.Second)
	controlla(t, g.Esegui(casoChiuso(), f.passi(), o.ora), AutoPresto)
	o.avanti(2 * time.Second)
	controlla(t, g.Esegui(casoChiuso(), f.passi(), o.ora), AutoAvviato)
	if f.avvii != 2 {
		t.Fatalf("avvii %d, volevo 2", f.avvii)
	}
}

func TestAutoRispettaChiusuraAMano(t *testing.T) {
	var g Guardiano
	f, o := nuovoFinto(), nuovoOrologio()
	controlla(t, g.Esegui(casoChiuso(), f.passi(), o.ora), AutoAvviato)
	o.avanti(AutoGiro)
	controlla(t, g.Esegui(casoAcceso(false), f.passi(), o.ora), AutoGiaAcceso)
	o.avanti(AutoGiro)
	// l'utente l'ha chiuso: Tasso se ne accorge e non lo riapre
	controlla(t, g.Esegui(casoChiuso(), f.passi(), o.ora), AutoChiusoAMano)
	if g.ChiusoAMano().IsZero() {
		t.Fatal("chiusura a mano non vista")
	}
	o.avanti(AutoRispettaChiusura - time.Minute)
	controlla(t, g.Esegui(casoChiuso(), f.passi(), o.ora), AutoChiusoAMano)
	o.avanti(2 * time.Minute)
	controlla(t, g.Esegui(casoChiuso(), f.passi(), o.ora), AutoAvviato)
	if f.avvii != 2 {
		t.Fatalf("avvii %d, volevo 2", f.avvii)
	}
}

func TestAutoChiusoAManoAncheSeLAvevaApertoLui(t *testing.T) {
	var g Guardiano
	f, o := nuovoFinto(), nuovoOrologio()
	g.Osserva(true, o.ora()) // HWiNFO aperto dall'utente
	o.avanti(time.Hour)
	g.Osserva(false, o.ora()) // e chiuso da lui
	o.avanti(time.Hour)
	controlla(t, g.Esegui(casoChiuso(), f.passi(), o.ora), AutoChiusoAMano)
	// un tocco su "Temp. CPU" è una richiesta esplicita: dopo, la chiusura di prima non conta più
	g.Tocco()
	controlla(t, g.Esegui(casoChiuso(), f.passi(), o.ora), AutoAvviato)
}

func TestAutoChiusoDaTassoNonEChiusuraAMano(t *testing.T) {
	var g Guardiano
	o := nuovoOrologio()
	g.Osserva(true, o.ora())
	g.SegnaChiusoDaTasso(o.ora())
	o.avanti(5 * time.Second)
	g.Osserva(false, o.ora())
	if !g.ChiusoAMano().IsZero() {
		t.Fatal("la chiusura fatta da Tasso è stata presa per una chiusura dell'utente")
	}
}

func TestAutoFirmaNonValidaNonAvvia(t *testing.T) {
	var g Guardiano
	f, o := nuovoFinto(), nuovoOrologio()
	f.firmaErr = errors.New("firma di un altro")
	controlla(t, g.Esegui(casoChiuso(), f.passi(), o.ora), AutoFirma)
	if f.avvii != 0 {
		t.Fatal("aperto con la firma non valida")
	}
	// non riprova (e non riscrive il registro) a ogni giro, neanche dopo ore
	o.avanti(5 * time.Hour)
	controlla(t, g.Esegui(casoChiuso(), f.passi(), o.ora), AutoFirmaNo)
	if f.firme != 1 || f.avvii != 0 {
		t.Fatalf("firme %d avvii %d: volevo 1 0", f.firme, f.avvii)
	}
}

func TestAutoFirmaControllataPrimaDellAvvio(t *testing.T) {
	var g Guardiano
	o := nuovoOrologio()
	var ordine []string
	p := PassiAuto{
		Firma: func() (func(), error) {
			ordine = append(ordine, "firma")
			return func() { ordine = append(ordine, "libera") }, nil
		},
		Chiudi:  func() bool { ordine = append(ordine, "chiudi"); return true },
		Avvia:   func() bool { ordine = append(ordine, "avvia"); return true },
		Partito: func() bool { ordine = append(ordine, "partito"); return true },
	}
	controlla(t, g.Esegui(casoChiuso(), p, o.ora), AutoAvviato)
	want := []string{"firma", "avvia", "libera", "partito"}
	if len(ordine) != len(want) {
		t.Fatalf("ordine %v, volevo %v", ordine, want)
	}
	for i := range want {
		if ordine[i] != want[i] {
			t.Fatalf("ordine %v, volevo %v", ordine, want)
		}
	}
}

func TestAutoPermessoNegatoNonInsiste(t *testing.T) {
	var g Guardiano
	f, o := nuovoFinto(), nuovoOrologio()
	f.parteOk = false // "No" nella finestra del permesso di Windows
	controlla(t, g.Esegui(casoChiuso(), f.passi(), o.ora), AutoNonPartito)
	o.avanti(AutoOgni)
	f.avviaOk = false
	controlla(t, g.Esegui(casoChiuso(), f.passi(), o.ora), AutoNonAvviato)
	for i := 0; i < 20; i++ {
		o.avanti(AutoOgni)
		controlla(t, g.Esegui(casoChiuso(), f.passi(), o.ora), AutoFallimenti)
	}
	if f.avvii != AutoMaxFallimenti {
		t.Fatalf("avvii %d, volevo %d", f.avvii, AutoMaxFallimenti)
	}
}

func TestAutoRiapreSoloIlSuoConMemoriaScaduta(t *testing.T) {
	var g Guardiano
	f, o := nuovoFinto(), nuovoOrologio()
	controlla(t, g.Esegui(casoChiuso(), f.passi(), o.ora), AutoAvviato)
	// appena partito, memoria non ancora pronta: non lo chiude e riapre (mai a ripetizione)
	o.avanti(AutoOgni + time.Minute)
	controlla(t, g.Esegui(casoAcceso(true), f.passi(), o.ora), AutoGiaAcceso)
	o.avanti(12 * time.Hour) // la memoria condivisa della versione gratuita scade
	controlla(t, g.Esegui(casoAcceso(true), f.passi(), o.ora), AutoRiavviato)
	if f.chiusure != 1 || f.avvii != 2 {
		t.Fatalf("chiusure %d avvii %d: volevo 1 2", f.chiusure, f.avvii)
	}
	// la chiusura fatta da Tasso non diventa una "chiusura a mano"
	if !g.ChiusoAMano().IsZero() {
		t.Fatal("riapertura scambiata per chiusura a mano")
	}
}

func TestAutoNonDueAvviiInsieme(t *testing.T) {
	var g Guardiano
	o := nuovoOrologio()
	var mu sync.Mutex
	avvii := 0
	blocca := make(chan struct{})
	p := PassiAuto{
		Firma:   func() (func(), error) { return func() {}, nil },
		Chiudi:  func() bool { return true },
		Avvia:   func() bool { mu.Lock(); avvii++; mu.Unlock(); return true },
		Partito: func() bool { <-blocca; return true },
	}
	ora := func() time.Time { return o.t } // l'orologio non si muove: niente corse sul campo
	var wg sync.WaitGroup
	esiti := make(chan string, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); esiti <- g.Esegui(casoChiuso(), p, ora) }()
	}
	time.Sleep(50 * time.Millisecond)
	close(blocca)
	wg.Wait()
	close(esiti)
	if avvii != 1 {
		t.Fatalf("avvii %d, volevo 1", avvii)
	}
	for e := range esiti {
		if e != AutoAvviato && e != AutoInCorso && e != AutoPresto {
			t.Fatalf("esito inatteso %q", e)
		}
	}
	_ = g.ChiusoAMano()
	g.Osserva(false, ora())
	g.Tocco()
}

func TestChiaviINIAuto(t *testing.T) {
	ha := map[string]string{}
	for _, kv := range ChiaviINIAuto {
		ha[kv[0]] = kv[1]
	}
	for k, v := range map[string]string{"SensorsOnly": "1", "SensorsSM": "1", "ShowWelcomeAndProgress": "0", "MinimalizeSensors": "1", "MinimalizeMainWnd": "1"} {
		if ha[k] != v {
			t.Errorf("ChiaviINIAuto: %s=%q, volevo %q", k, ha[k], v)
		}
	}
	for _, no := range []string{"MinimalizeSensorsClose", "Autorun", "AutoRun"} {
		if _, c := ha[no]; c {
			t.Errorf("ChiaviINIAuto non deve cambiare %s (scelta dell'utente)", no)
		}
	}
	if len(ChiaviINI) != 3 {
		t.Errorf("ChiaviINI cambiate: %v", ChiaviINI)
	}
	// nel file vero: le chiavi dell'utente restano
	nuovo, _ := IniConChiavi("[Settings]\r\nAutorun=1\r\nMinimalizeSensors=0\r\n", ChiaviINIAuto)
	for _, r := range []string{"Autorun=1", "MinimalizeSensors=1", "MinimalizeMainWnd=1", "SensorsOnly=1"} {
		if !contiene(nuovo, r) {
			t.Errorf("INI senza %q:\n%s", r, nuovo)
		}
	}
}

func contiene(s, r string) bool {
	for _, x := range splitRighe(s) {
		if x == r {
			return true
		}
	}
	return false
}

func splitRighe(s string) []string {
	var out []string
	cur := ""
	for _, c := range s {
		if c == '\r' || c == '\n' {
			if cur != "" {
				out = append(out, cur)
			}
			cur = ""
			continue
		}
		cur += string(c)
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

// giro 5 (G5-06): dopo "Sistema HWiNFO" il limite dei 10 minuti non conta: il giro dopo apre subito la
// copia sistemata (prima Tocco lo lasciava e l'esito era "aperto da Tasso da poco").
func TestAutoRipartiDopoSistema(t *testing.T) {
	var g Guardiano
	f, o := nuovoFinto(), nuovoOrologio()
	controlla(t, g.Esegui(casoChiuso(), f.passi(), o.ora), AutoAvviato)
	if !g.DaTasso() {
		t.Fatal("aperto da Tasso")
	}
	// Tasso lo chiude (per aprire la copia): non è l'utente
	g.SegnaChiusoDaTasso(o.ora())
	o.avanti(time.Minute)
	g.Tocco()
	controlla(t, g.Esegui(casoChiuso(), f.passi(), o.ora), AutoPresto)
	g.Riparti()
	controlla(t, g.Esegui(casoChiuso(), f.passi(), o.ora), AutoAvviato)
	if f.avvii != 2 {
		t.Fatalf("avvii %d", f.avvii)
	}
	// chiuso a mano e poi "Sistema": il pulsante è una richiesta esplicita
	var g2 Guardiano
	g2.Osserva(true, o.ora())
	o.avanti(time.Minute)
	g2.Osserva(false, o.ora())
	controlla(t, g2.Esegui(casoChiuso(), f.passi(), o.ora), AutoChiusoAMano)
	g2.Riparti()
	controlla(t, g2.Esegui(casoChiuso(), f.passi(), o.ora), AutoAvviato)
	if g2.DaTasso() != true {
		t.Fatal("DaTasso dopo l'avvio")
	}
	g2.Osserva(false, o.ora())
	if g2.DaTasso() {
		t.Fatal("chiuso: non più DaTasso")
	}
}
