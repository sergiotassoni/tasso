package tempcpu

import (
	"fmt"
	"testing"
	"time"
)

// Giro 7 (G7-01): l'HWiNFO avviato da Tasso in QUALUNQUE modo (giro automatico, "Sistema HWiNFO",
// "Aggiorna la copia", tocco su "Temp. CPU" con HWiNFO chiuso o senza dati) si riapre da solo quando la
// sua memoria scade (12 ore nella versione gratuita), se "Avvia HWiNFO da solo" è acceso; con
// l'interruttore spento mai; un HWiNFO aperto dall'utente mai.
//
// pcFinto riproduce i passi di Windows come li fa il programma (hwinfo_admin_windows.go,
// hwinfo_auto_windows.go, sensori_avvio_windows.go): ogni apertura passa da segnaHwinfoAperto
// (avviaHwinfoMeglio / apriHwinfoComeUtente), il giro automatico (giroHwinfoAuto) aggiorna il ricordo,
// esce subito con l'interruttore spento e passa al Guardiano DiTasso/PartitoDiTasso (hwinfoDiTasso).
type pcFinto struct {
	t        *testing.T
	ora      time.Time
	auto     bool // "Avvia HWiNFO da solo"
	g        Guardiano
	ricordo  ApertoDaTasso // hwAperto
	accesi   []Processo
	pid      uint32
	riaperti int
}

const (
	g7Copia   = `C:\Program Files\Tasso\strumenti\HWiNFO\HWiNFO64.exe`
	g7Desktop = `C:\Users\Mario\OneDrive\Desktop\HWiNFO64.exe`
	g7Prog    = `C:\Program Files\HWiNFO64\HWiNFO64.exe`
)

func (p *pcFinto) nuovoProcesso(exe string) Processo {
	p.pid += 4
	q := Processo{PID: p.pid, Creato: p.ora.Add(300 * time.Millisecond), Percorso: exe}
	p.accesi = append(p.accesi, q)
	return q
}

// avvia come avviaHwinfoMeglio: diretto = CreateProcess (processo noto subito), se no openUser (il processo
// si riconosce dopo, riconosciHwinfoAperto).
func (p *pcFinto) avvia(exe string, diretto bool) {
	chiesto := p.ora
	q := p.nuovoProcesso(exe)
	if diretto {
		p.ricordo = ApertoDaTasso{Percorso: exe, Chiesto: chiesto, Proc: q}
		return
	}
	p.ricordo = ApertoDaTasso{Percorso: exe, Chiesto: chiesto}
	p.ricordo = p.ricordo.Aggiorna(p.accesi, chiesto.Add(2*time.Second))
	if !p.ricordo.Riconosciuto() {
		p.t.Fatalf("openUser: processo non riconosciuto")
	}
}

// chiudi: Tasso chiude un processo (SegnaChiusoDaTasso prima, come chiudiHWiNFOSe/chiudiProcessoHwinfoDiTasso).
func (p *pcFinto) chiudi(q Processo) {
	p.g.SegnaChiusoDaTasso(p.ora)
	for i, x := range p.accesi {
		if x.PID == q.PID {
			p.accesi = append(p.accesi[:i], p.accesi[i+1:]...)
			break
		}
	}
	if p.ricordo.DiTasso(q) {
		p.ricordo = ApertoDaTasso{}
	}
}

func (p *pcFinto) acceso() (Processo, bool) {
	if len(p.accesi) == 0 {
		return Processo{}, false
	}
	return p.accesi[0], true
}

// scaduta: la memoria condivisa della versione gratuita si spegne 12 ore dopo l'avvio di HWiNFO.
func (p *pcFinto) scaduta() bool {
	q, ok := p.acceso()
	return ok && p.ora.Sub(q.Creato) >= 12*time.Hour
}

// giro come giroHwinfoAuto. "" = uscito prima del Guardiano (interruttore spento).
func (p *pcFinto) giro() string {
	p.ricordo = p.ricordo.Aggiorna(p.accesi, p.ora) // aggiornaHwinfoAperto, anche con l'interruttore spento
	if !p.auto {
		return ""
	}
	_, acceso := p.acceso()
	c := CasoAuto{Acceso: true, HwinfoAcceso: acceso, TempArriva: acceso && !p.scaduta()}
	if !c.TempArriva {
		if acceso {
			c.MemoriaScaduta = true
			if q, ok := p.ricordo.Acceso(p.accesi); ok {
				c.DiTasso, c.PartitoDiTasso = true, q.Creato
			}
		}
		c.Trovato = true // la copia c'è
	}
	return p.g.Esegui(c, PassiAuto{
		Firma: func() (func(), error) { return func() {}, nil },
		Chiudi: func() bool { // chiudiHwinfoDiTassoDa: solo il processo di Tasso
			q, ok := p.ricordo.Acceso(p.accesi)
			if !ok {
				return false
			}
			p.chiudi(q)
			return true
		},
		Avvia:   func() bool { p.riaperti++; p.avvia(g7Copia, true); return true },
		Partito: func() bool { return true },
	}, func() time.Time { return p.ora })
}

// I modi di aprire HWiNFO. Ognuno lascia acceso l'HWiNFO aperto (o, per l'utente, quello suo).
var g7Modi = []struct {
	nome   string
	diTass bool // l'HWiNFO acceso alla fine è di Tasso
	apri   func(p *pcFinto)
}{
	{"giro automatico", true, func(p *pcFinto) {
		auto := p.auto
		p.auto = true // il giro automatico apre solo con l'interruttore acceso; poi si prova anche spento
		if e := p.giro(); e != AutoAvviato {
			p.t.Fatalf("giro automatico: %q", e)
		}
		p.auto = auto
	}},
	{"Sistema HWiNFO (nessun HWiNFO acceso: lo apre il giro)", true, func(p *pcFinto) {
		p.g.Riparti()
		auto := p.auto
		p.auto = true
		if e := p.giro(); e != AutoAvviato {
			p.t.Fatalf("giro dopo Sistema: %q", e)
		}
		p.auto = auto
	}},
	{"Sistema HWiNFO (chiude l'HWiNFO di Tasso dal Desktop, riapre la copia)", true, func(p *pcFinto) {
		p.avvia(g7Desktop, false) // aperto prima da Tasso con un tocco
		q, _ := p.ricordo.Acceso(p.accesi)
		p.chiudi(q)
		p.g.Riparti()
		p.avvia(g7Copia, true) // riapriCopiaDopoPulsante
	}},
	{"Aggiorna la copia (chiude la copia, riapre la copia nuova)", true, func(p *pcFinto) {
		p.avvia(g7Copia, true)
		q, _ := p.acceso()
		p.chiudi(q)
		p.g.Riparti()
		p.avvia(g7Copia, true)
	}},
	{"Sistema HWiNFO con copia non riuscita (riapre la copia di prima)", true, func(p *pcFinto) {
		p.avvia(g7Copia, true)
		q, _ := p.acceso()
		p.chiudi(q)
		p.g.Riparti()
		p.avvia(g7Copia, true)
	}},
	{"tocco, HWiNFO chiuso, installato in Programmi (avvio diretto)", true, func(p *pcFinto) {
		p.g.Tocco()
		p.avvia(g7Prog, true)
	}},
	{"tocco, HWiNFO chiuso, sul Desktop (openUser)", true, func(p *pcFinto) {
		p.g.Tocco()
		p.avvia(g7Desktop, false)
	}},
	{"tocco, HWiNFO dell'utente senza dati (lo chiude e riapre la copia)", true, func(p *pcFinto) {
		u := p.nuovoProcesso(g7Desktop) // aperto dall'utente: non registrato
		p.ora = p.ora.Add(time.Minute)
		p.g.Tocco()
		p.chiudi(u)
		p.avvia(g7Copia, true)
	}},
	{"tocco, HWiNFO dell'utente senza dati, senza copia (riapre dal Desktop con openUser)", true, func(p *pcFinto) {
		u := p.nuovoProcesso(g7Desktop)
		p.ora = p.ora.Add(time.Minute)
		p.g.Tocco()
		p.chiudi(u)
		p.avvia(g7Desktop, false)
	}},
	{"aperto dall'utente (controllo: mai riaperto)", false, func(p *pcFinto) {
		p.nuovoProcesso(g7Desktop)
	}},
}

func TestG7RiapreDopoOgniModoDiApertura(t *testing.T) {
	t0 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	for _, m := range g7Modi {
		for _, auto := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/avvio da solo=%v", m.nome, auto), func(t *testing.T) {
				p := &pcFinto{t: t, ora: t0, auto: auto}
				m.apri(p)
				p.riaperti = 0 // contano solo le riaperture del giro automatico dopo l'apertura
				primo, ok := p.acceso()
				if !ok || len(p.accesi) != 1 {
					t.Fatalf("dopo l'apertura: %d HWiNFO accesi", len(p.accesi))
				}
				if got, _ := p.ricordo.Acceso(p.accesi); (got.PID != 0) != m.diTass {
					t.Fatalf("aperto_da_tasso = %v, atteso %v", got.PID != 0, m.diTass)
				}
				// giri normali fino a prima della scadenza: niente riaperture
				for d := 2 * time.Minute; d < 12*time.Hour; d += 30 * time.Minute {
					p.ora = t0.Add(d)
					p.giro()
				}
				if q, _ := p.acceso(); q.PID != primo.PID || p.riaperti != 0 {
					t.Fatalf("riaperto prima della scadenza (riaperture %d)", p.riaperti)
				}
				// scadenza delle 12 ore
				p.ora = primo.Creato.Add(12*time.Hour + time.Minute)
				e := p.giro()
				q, _ := p.acceso()
				switch {
				case auto && m.diTass:
					if e != AutoRiavviato || q.PID == primo.PID || p.riaperti != 1 {
						t.Fatalf("12 ore: esito %q, riaperture %d: doveva riaprirlo", e, p.riaperti)
					}
					if _, ok := p.ricordo.Acceso(p.accesi); !ok {
						t.Fatal("il riaperto non è registrato come aperto da Tasso")
					}
					// continua: anche il riaperto si riapre alla scadenza successiva (e non prima)
					seconda := q
					p.ora = seconda.Creato.Add(11 * time.Hour)
					if e := p.giro(); e != AutoTempOk {
						t.Fatalf("11 ore dopo la riapertura: %q", e)
					}
					p.ora = seconda.Creato.Add(12*time.Hour + time.Minute)
					if e := p.giro(); e != AutoRiavviato || p.riaperti != 2 {
						t.Fatalf("seconda scadenza: %q, riaperture %d", e, p.riaperti)
					}
				case auto && !m.diTass:
					if e != AutoGiaAcceso || q.PID != primo.PID || p.riaperti != 0 {
						t.Fatalf("HWiNFO dell'utente toccato: esito %q, riaperture %d", e, p.riaperti)
					}
				default: // interruttore spento: mai da solo
					if e != "" || q.PID != primo.PID || p.riaperti != 0 {
						t.Fatalf("interruttore spento: esito %q, riaperture %d", e, p.riaperti)
					}
					// l'utente lo accende dopo: l'HWiNFO di Tasso scaduto si riapre, quello dell'utente no
					p.auto = true
					p.ora = p.ora.Add(5 * time.Minute)
					e = p.giro()
					if m.diTass && (e != AutoRiavviato || p.riaperti != 1) {
						t.Fatalf("interruttore acceso dopo: %q", e)
					}
					if !m.diTass && (e != AutoGiaAcceso || p.riaperti != 0) {
						t.Fatalf("interruttore acceso dopo, HWiNFO dell'utente: %q", e)
					}
				}
			})
		}
	}
}

// La regola dell'ora vale anche per l'HWiNFO riconosciuto come di Tasso: ora di avvio recente, zero o nel
// futuro = non si riapre; e conta l'ora di QUEL processo, non quella di un avvio automatico vecchio.
func TestG7RiapreSoloDopoUnOra(t *testing.T) {
	t0 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	passi := PassiAuto{Firma: func() (func(), error) { return func() {}, nil }, Chiudi: func() bool { return true },
		Avvia: func() bool { return true }, Partito: func() bool { return true }}
	ora := func() time.Time { return t0 }
	for nome, partito := range map[string]time.Time{"30 minuti": t0.Add(-30 * time.Minute), "zero": {}, "futuro": t0.Add(time.Hour)} {
		var g Guardiano
		c := CasoAuto{Acceso: true, HwinfoAcceso: true, MemoriaScaduta: true, Trovato: true, DiTasso: true, PartitoDiTasso: partito}
		if e := g.Esegui(c, passi, ora); e != AutoGiaAcceso {
			t.Errorf("%s: %q", nome, e)
		}
	}
	// il giro automatico l'aveva aperto 13 ore fa, poi un tocco l'ha riaperto 10 minuti fa: non si riapre
	var g Guardiano
	g.Esegui(CasoAuto{Acceso: true, Trovato: true}, passi, func() time.Time { return t0.Add(-13 * time.Hour) })
	c := CasoAuto{Acceso: true, HwinfoAcceso: true, MemoriaScaduta: true, Trovato: true, DiTasso: true, PartitoDiTasso: t0.Add(-10 * time.Minute)}
	if e := g.Esegui(c, passi, ora); e != AutoGiaAcceso {
		t.Errorf("riaperto da un tocco 10 minuti fa: %q", e)
	}
	// non di Tasso e mai aperto dal giro: mai
	var h Guardiano
	if e := h.Esegui(CasoAuto{Acceso: true, HwinfoAcceso: true, MemoriaScaduta: true, Trovato: true}, passi, ora); e != AutoGiaAcceso {
		t.Errorf("HWiNFO dell'utente: %q", e)
	}
	// di Tasso da 2 ore, memoria scaduta: si riapre
	var k Guardiano
	c.PartitoDiTasso = t0.Add(-2 * time.Hour)
	if e := k.Esegui(c, passi, ora); e != AutoRiavviato {
		t.Errorf("di Tasso da 2 ore: %q", e)
	}
}

// 3.3.4: dopo un riavvio di Tasso il ricordo in memoria non c'è più. L'HWiNFO acceso si riapre solo se è la
// copia di Tasso o se l'utente aveva già toccato "Temp. CPU".
func TestAdottabile(t *testing.T) {
	ora := time.Date(2026, 12, 24, 16, 55, 0, 0, time.UTC)
	copia := func(p string) bool { return StessoFile(p, `C:\Program Files\Tasso\strumenti\HWiNFO\HWiNFO64.exe`) }
	c := Processo{PID: 7, Creato: ora, Percorso: `C:\Program Files\Tasso\strumenti\HWiNFO\HWiNFO64.exe`}
	d := Processo{PID: 8, Creato: ora, Percorso: `C:\Users\u\Desktop\HWiNFO64.exe`}
	for i, x := range []struct {
		l        []Processo
		consenso bool
		pid      uint32
	}{{nil, true, 0}, {[]Processo{c}, false, 7}, {[]Processo{d}, false, 0}, {[]Processo{d}, true, 8}, {[]Processo{c, d}, true, 0}, {[]Processo{{PID: 9, Percorso: d.Percorso}}, true, 0}} {
		q, ok := Adottabile(x.l, copia, func(Processo) bool { return x.consenso })
		if q.PID != x.pid || ok != (x.pid != 0) {
			t.Errorf("caso %d: %v %v", i, q, ok)
		}
	}
	// da lì in poi vale la regola di sempre: acceso da almeno un'ora, poi si riapre
	var g Guardiano
	f, o := nuovoFinto(), nuovoOrologio()
	cs := casoAcceso(true)
	cs.DiTasso, cs.PartitoDiTasso = true, o.ora().Add(-12*time.Hour)
	controlla(t, g.Esegui(cs, f.passi(), o.ora), AutoRiavviato)
}
