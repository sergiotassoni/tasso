package sicurezza

import (
	"strings"
	"testing"
)

// Defender come lo legge Tasso.
var (
	defOK       = Defender{Letto: true, Modo: "Normal", Servizio: true, Antivirus: true, TempoReale: true, GiorniFirme: 0}
	defRTOff    = Defender{Letto: true, Modo: "Normal", Servizio: true, Antivirus: true, TempoReale: false, GiorniFirme: 0}
	defVecchio  = Defender{Letto: true, Modo: "Normal", Servizio: true, Antivirus: true, TempoReale: true, GiorniFirme: 12}
	defMai      = Defender{Letto: true, Modo: "Normal", Servizio: true, Antivirus: true, TempoReale: true, GiorniFirme: 65535}
	defPassivo  = Defender{Letto: true, Modo: "Passive Mode", Servizio: true, Antivirus: true, TempoReale: false, GiorniFirme: 40}
	defSpento   = Defender{Letto: true, Modo: "Normal", Servizio: false, Antivirus: false, TempoReale: false, GiorniFirme: 2}
	defNonLetto = Defender{GiorniFirme: -1}
)

// Firewall come lo legge Tasso.
var (
	fwTutti    = Firewall{Letto: true, ServizioLetto: true, ServizioAcceso: true}
	fwPubblico = Firewall{Letto: true, Spenti: []string{"Public"}, ServizioLetto: true, ServizioAcceso: true}
	fwDue      = Firewall{Letto: true, Spenti: []string{"Private", "Public"}, ServizioLetto: true, ServizioAcceso: true}
	fwFermo    = Firewall{Letto: true, ServizioLetto: true, ServizioAcceso: false}
	fwNonLetto = Firewall{}
)

type attesa struct {
	stato, codice string
	punti         int
	titolo        string // con {0} già sostituito
	azione        string
}

func controlla(t *testing.T, nome string, e Esito, a attesa) {
	t.Helper()
	if e.Stato != a.stato || e.Codice != a.codice || e.Punti != a.punti || e.Testo(e.Titolo) != a.titolo || e.Azione != a.azione {
		t.Errorf("%s: ho %s/%s/%d %q %q, volevo %s/%s/%d %q %q", nome, e.Stato, e.Codice, e.Punti, e.Testo(e.Titolo), e.Azione, a.stato, a.codice, a.punti, a.titolo, a.azione)
	}
	// Mai "Scansione" per un antivirus spento o non aggiornato.
	if e.Azione == "defender" {
		t.Errorf("%s: pulsante Scansione per un problema di antivirus", nome)
	}
	if e.Stato != Problema && e.Punti != 0 {
		t.Errorf("%s: toglie %d punti senza un problema confermato", nome, e.Punti)
	}
}

var (
	aOK      = attesa{OK, "ok", 0, TAVOk, ""}
	aIncerto = attesa{Incerto, "incerto", 0, TIncerto, ""}
	aRTOff   = attesa{Problema, "rt_off", 20, TRTOff, "avopen"}
	aFirme   = attesa{Problema, "firme", 8, "Antivirus non aggiornato da 12 giorni", "avupdate"}
	aMai     = attesa{Problema, "firme", 8, TFirmeMolto, "avupdate"}
	aNessuno = attesa{Problema, "spento", 20, TNessunAV, "avopen"}
)

// La tabella dell'antivirus: WSC ok/poor/off/vuoto × Defender ok/tempo reale spento/firme vecchie/
// passivo/spento/non letto, PC acceso da tempo o appena acceso, prima e seconda lettura.
func TestAntivirusTabella(t *testing.T) {
	type caso struct {
		nome    string
		d       Dati
		secondo bool
		a       attesa
		riprova bool
	}
	casi := []caso{
		// Il bug di Sergio: WSC "poor" all'accensione ma Defender acceso e aggiornato.
		{"poor+defOK appena acceso", Dati{WscAV: WscPoor, Defender: defOK, AppenaAcceso: true}, false, aOK, false},
		{"poor+defOK", Dati{WscAV: WscPoor, Defender: defOK}, false, aOK, false},
		{"vuoto+defOK", Dati{WscAV: WscNo, Defender: defOK}, false, aOK, false},
		{"off+defOK", Dati{WscAV: WscOff, Defender: defOK}, false, aOK, false},
		{"ok+defOK", Dati{WscAV: WscOK, Defender: defOK}, false, aOK, false},

		// Tempo reale spento: problema vero; appena acceso prima si rilegge.
		{"poor+rt", Dati{WscAV: WscPoor, Defender: defRTOff}, false, aRTOff, false},
		{"vuoto+rt", Dati{WscAV: WscNo, Defender: defRTOff}, false, aRTOff, false},
		{"poor+rt appena acceso 1", Dati{WscAV: WscPoor, Defender: defRTOff, AppenaAcceso: true}, false, aIncerto, true},
		{"poor+rt appena acceso 2", Dati{WscAV: WscPoor, Defender: defRTOff, AppenaAcceso: true}, true, aIncerto, false},

		// Firme vecchie: "Aggiorna", mai "spento".
		{"poor+firme", Dati{WscAV: WscPoor, Defender: defVecchio}, false, aFirme, false},
		{"ok+firme", Dati{WscAV: WscOK, Defender: defVecchio}, false, aFirme, false},
		{"poor+mai aggiornato", Dati{WscAV: WscPoor, Defender: defMai}, false, aMai, false},

		// Defender a riposo: decide WSC, solo se lo dice due volte.
		{"ok+passivo", Dati{WscAV: WscOK, Defender: defPassivo}, false, aOK, false},
		{"poor+passivo+nome 1", Dati{WscAV: WscPoor, Defender: defPassivo, NomeAV: "Avast Antivirus"}, false, aIncerto, true},
		{"poor+passivo+nome 2", Dati{WscAV: WscPoor, Defender: defPassivo, NomeAV: "Avast Antivirus"}, true,
			attesa{Problema, "altro_poor", 8, "Il tuo antivirus Avast Antivirus dice di non essere aggiornato: aprilo", "avopen"}, false},
		{"poor+passivo+nome 2 appena acceso", Dati{WscAV: WscPoor, Defender: defPassivo, NomeAV: "Avast", AppenaAcceso: true}, true, aIncerto, false},
		{"poor+passivo senza nome 2", Dati{WscAV: WscPoor, Defender: defPassivo}, true,
			attesa{Problema, "altro_poor", 8, TAltroPoorAnon, "avopen"}, false},
		{"off+passivo+nome 2", Dati{WscAV: WscOff, Defender: defPassivo, NomeAV: "Norton 360"}, true,
			attesa{Problema, "altro_off", 20, "Il tuo antivirus Norton 360 è spento o in pausa: aprilo e riaccendilo", "avopen"}, false},
		{"off+passivo senza nome 2", Dati{WscAV: WscOff, Defender: defPassivo}, true, aNessuno, false},
		{"vuoto+passivo 1", Dati{WscAV: WscNo, Defender: defPassivo}, false, aIncerto, true},
		{"vuoto+passivo 2", Dati{WscAV: WscNo, Defender: defPassivo}, true, attesa{NonLetto, "nonletto", 0, TAVNonLetto, "avopen"}, false},

		// Defender spento, nessun altro antivirus.
		{"poor+spento", Dati{WscAV: WscPoor, Defender: defSpento}, false, aNessuno, false},
		{"off+spento", Dati{WscAV: WscOff, Defender: defSpento}, false, aNessuno, false},
		{"vuoto+spento", Dati{WscAV: WscNo, Defender: defSpento}, false, aNessuno, false},
		{"ok+spento (altro antivirus a posto)", Dati{WscAV: WscOK, Defender: defSpento}, false, aOK, false},
		{"poor+spento appena acceso 1", Dati{WscAV: WscPoor, Defender: defSpento, AppenaAcceso: true}, false, aIncerto, true},
		{"poor+spento appena acceso 2", Dati{WscAV: WscPoor, Defender: defSpento, AppenaAcceso: true}, true, aIncerto, false},
		{"poor+spento+nome 2", Dati{WscAV: WscPoor, Defender: defSpento, NomeAV: "Kaspersky"}, true,
			attesa{Problema, "altro_poor", 8, "Il tuo antivirus Kaspersky dice di non essere aggiornato: aprilo", "avopen"}, false},

		// Defender non risponde.
		{"ok+nonletto", Dati{WscAV: WscOK, Defender: defNonLetto}, false, aOK, false},
		{"poor+nonletto 1", Dati{WscAV: WscPoor, Defender: defNonLetto}, false, aIncerto, true},
		{"poor+nonletto 2", Dati{WscAV: WscPoor, Defender: defNonLetto}, true, attesa{NonLetto, "segnala", 0, TAVSegnala, "avopen"}, false},
		{"poor+nonletto+nome 2", Dati{WscAV: WscPoor, Defender: defNonLetto, NomeAV: "ESET"}, true,
			attesa{Problema, "altro_poor", 8, "Il tuo antivirus ESET dice di non essere aggiornato: aprilo", "avopen"}, false},
		{"vuoto+nonletto 2", Dati{WscAV: WscNo, Defender: defNonLetto}, true, attesa{NonLetto, "nonletto", 0, TAVNonLetto, "avopen"}, false},
		{"vuoto+nonletto 2 appena acceso", Dati{WscAV: WscNo, Defender: defNonLetto, AppenaAcceso: true}, true, aIncerto, false},
	}
	for _, c := range casi {
		e := GiudizioAntivirus(c.d, c.secondo)
		controlla(t, c.nome, e, c.a)
		if e.Riprova != c.riprova {
			t.Errorf("%s: Riprova=%v, volevo %v", c.nome, e.Riprova, c.riprova)
		}
		// Con un problema di antivirus il titolo non dice mai "spento" se è solo non aggiornato.
		if (e.Codice == "firme" || e.Codice == "altro_poor") && strings.Contains(strings.ToLower(e.Testo(e.Titolo)), "spento") {
			t.Errorf("%s: dice spento ma è solo non aggiornato: %q", c.nome, e.Testo(e.Titolo))
		}
	}
}

// La tabella del firewall: WSC ok/poor/off/vuoto × profili tutti accesi/uno spento/due spenti/
// servizio fermo/non letti.
func TestFirewallTabella(t *testing.T) {
	type caso struct {
		nome    string
		d       Dati
		secondo bool
		a       attesa
		riprova bool
	}
	fOK := attesa{OK, "ok", 0, TFWOk, ""}
	casi := []caso{
		// Il bug di Sergio: WSC "poor" ma tutti i profili accesi e servizio in esecuzione.
		{"poor+tutti", Dati{WscFW: WscPoor, Firewall: fwTutti}, false, fOK, false},
		{"poor+tutti appena acceso", Dati{WscFW: WscPoor, Firewall: fwTutti, AppenaAcceso: true}, false, fOK, false},
		{"off+tutti", Dati{WscFW: WscOff, Firewall: fwTutti}, false, fOK, false},
		{"vuoto+tutti", Dati{WscFW: WscNo, Firewall: fwTutti}, false, fOK, false},
		{"ok+tutti", Dati{WscFW: WscOK, Firewall: fwTutti}, false, fOK, false},
		// Firewall di un'altra marca attivo: Windows Firewall spento va bene.
		{"ok+due spenti (altra marca)", Dati{WscFW: WscOK, Firewall: fwDue}, false, fOK, false},
		{"vuoto+pubblico+nome", Dati{WscFW: WscNo, Firewall: fwPubblico, NomeFW: "ZoneAlarm"}, false, attesa{OK, "ok_altro", 0, "Firewall: lo gestisce ZoneAlarm", ""}, false},
		// Profili spenti: problema confermato, con le reti.
		{"poor+pubblico", Dati{WscFW: WscPoor, Firewall: fwPubblico}, false, attesa{Problema, "profili", 10, "Firewall spento sulle reti: rete pubblica", "security"}, false},
		{"off+due", Dati{WscFW: WscOff, Firewall: fwDue}, false, attesa{Problema, "profili", 10, "Firewall spento sulle reti: rete privata, rete pubblica", "security"}, false},
		{"vuoto+pubblico", Dati{WscFW: WscNo, Firewall: fwPubblico}, false, attesa{Problema, "profili", 10, "Firewall spento sulle reti: rete pubblica", "security"}, false},
		{"poor+pubblico+nome (WSC dice rotto)", Dati{WscFW: WscPoor, Firewall: fwPubblico, NomeFW: "ZoneAlarm"}, false, attesa{Problema, "profili", 10, "Firewall spento sulle reti: rete pubblica", "security"}, false},
		// Servizio fermo: problema; appena acceso prima si rilegge, poi "sto avviando".
		{"poor+fermo", Dati{WscFW: WscPoor, Firewall: fwFermo}, false, attesa{Problema, "servizio", 10, TFWServizio, "security"}, false},
		{"poor+fermo appena acceso 1", Dati{WscFW: WscPoor, Firewall: fwFermo, AppenaAcceso: true}, false, aIncerto, true},
		{"poor+fermo appena acceso 2", Dati{WscFW: WscPoor, Firewall: fwFermo, AppenaAcceso: true}, true, aIncerto, false},
		// Profili non letti: senza conferma niente punti.
		{"ok+nonletti", Dati{WscFW: WscOK, Firewall: fwNonLetto}, false, fOK, false},
		{"poor+nonletti 1", Dati{WscFW: WscPoor, Firewall: fwNonLetto}, false, aIncerto, true},
		{"poor+nonletti 2", Dati{WscFW: WscPoor, Firewall: fwNonLetto}, true, attesa{NonLetto, "segnala", 0, TFWSegnala, "security"}, false},
		{"poor+nonletti 2 appena acceso", Dati{WscFW: WscPoor, Firewall: fwNonLetto, AppenaAcceso: true}, true, aIncerto, false},
		{"vuoto+nonletti 2", Dati{WscFW: WscNo, Firewall: fwNonLetto}, true, attesa{NonLetto, "nonletto", 0, TFWNonLetto, "security"}, false},
	}
	for _, c := range casi {
		e := GiudizioFirewall(c.d, c.secondo)
		controlla(t, c.nome, e, c.a)
		if e.Riprova != c.riprova {
			t.Errorf("%s: Riprova=%v, volevo %v", c.nome, e.Riprova, c.riprova)
		}
	}
}

// Lo schermo di Sergio (11/12): pochi minuti dopo l'accensione WSC dice "poor" per tutti e due, ma
// Defender è acceso e aggiornato e il firewall è acceso su tutte le reti: niente punti tolti, niente
// seconda lettura.
func TestCasoSergio(t *testing.T) {
	d := Dati{WscAV: WscPoor, WscFW: WscPoor, Defender: defOK, Firewall: fwTutti, AppenaAcceso: true}
	av, fw := GiudizioAntivirus(d, false), GiudizioFirewall(d, false)
	if av.Stato != OK || av.Titolo != TAVOk || fw.Stato != OK || fw.Titolo != TFWOk || ServeRileggere(av, fw) {
		t.Fatalf("caso Sergio: %+v %+v", av, fw)
	}
}

func TestServonoLetture(t *testing.T) {
	if ServonoLetture(WscOK, WscOK) {
		t.Fatal("con tutti e due ok non serve leggere altro")
	}
	for _, c := range [][2]string{{WscPoor, WscOK}, {WscOK, WscNo}, {WscNo, WscNo}, {WscOff, WscOK}} {
		if !ServonoLetture(c[0], c[1]) {
			t.Errorf("%v: servono le letture", c)
		}
	}
}

func TestPulisciNome(t *testing.T) {
	for in, out := range map[string]string{
		"Avast  Antivirus\n":             "Avast Antivirus",
		"O'Brien \"AV\" <b>":             "OBrien AV b",
		strings.Repeat("x", 80):          strings.Repeat("x", 60),
		"Bitdefender\tTotal\x00Security": "Bitdefender Total Security",
	} {
		if g := PulisciNome(in); g != out {
			t.Errorf("PulisciNome(%q) = %q, volevo %q", in, g, out)
		}
	}
}

// I testi sono frasi semplici: niente "Scansione" e niente parole tecniche come "WSC" o "poor".
func TestTestiSemplici(t *testing.T) {
	for _, s := range Testi() {
		l := strings.ToLower(s)
		for _, no := range []string{"wsc", "poor", "mpssvc", "scansione", "signature"} {
			if strings.Contains(l, no) {
				t.Errorf("testo con %q: %q", no, s)
			}
		}
	}
}

// Giro 12 (G12-04): Defender acceso ma l'età delle firme non letta (-1): mai "aggiornato" senza saperlo,
// mai punti tolti; prima si rilegge.
func TestG12FirmeNonLette(t *testing.T) {
	defFirmeNo := defOK
	defFirmeNo.GiorniFirme = -1
	nonLette := attesa{NonLetto, "firme_nonlette", 0, TAVFirmeNonLette, "avopen"}
	attivo := attesa{OK, "ok", 0, TAVAttivo, ""}
	casi := []struct {
		nome    string
		d       Dati
		secondo bool
		a       attesa
		riprova bool
	}{
		{"wsc ok", Dati{WscAV: WscOK, Defender: defFirmeNo}, false, aOK, false}, // lo dice Windows: aggiornato
		{"poor 1", Dati{WscAV: WscPoor, Defender: defFirmeNo}, false, aIncerto, true},
		{"poor 2", Dati{WscAV: WscPoor, Defender: defFirmeNo}, true, nonLette, false},
		{"off 2", Dati{WscAV: WscOff, Defender: defFirmeNo}, true, nonLette, false},
		{"poor 2 appena acceso", Dati{WscAV: WscPoor, Defender: defFirmeNo, AppenaAcceso: true}, true, aIncerto, false},
		{"vuoto 1", Dati{WscAV: WscNo, Defender: defFirmeNo}, false, aIncerto, true},
		{"vuoto 2", Dati{WscAV: WscNo, Defender: defFirmeNo}, true, attivo, false},
	}
	for _, c := range casi {
		e := GiudizioAntivirus(c.d, c.secondo)
		controlla(t, c.nome, e, c.a)
		if e.Riprova != c.riprova {
			t.Errorf("%s: Riprova=%v, volevo %v", c.nome, e.Riprova, c.riprova)
		}
		if e.Titolo == TAVOk && c.d.WscAV != WscOK {
			t.Errorf("%s: \"aggiornato\" con le firme non lette", c.nome)
		}
	}
	// le firme lette restano come prima
	controlla(t, "firme 0", GiudizioAntivirus(Dati{WscAV: WscPoor, Defender: defOK}, false), aOK)
	controlla(t, "firme 12", GiudizioAntivirus(Dati{WscAV: WscPoor, Defender: defVecchio}, false), aFirme)
}

// Giro 12 (G12-05): profili accesi ma servizio Windows Firewall non letto: "acceso" solo se il Centro
// sicurezza non segnala niente; se segnala, si rilegge e poi "Non riesco a controllare il firewall".
func TestG12ServizioFirewallNonLetto(t *testing.T) {
	fwServNo := Firewall{Letto: true}
	fOK := attesa{OK, "ok", 0, TFWOk, ""}
	nonC := attesa{NonLetto, "segnala", 0, TFWNonControllo, "security"}
	casi := []struct {
		nome    string
		d       Dati
		secondo bool
		a       attesa
		riprova bool
	}{
		{"ok", Dati{WscFW: WscOK, Firewall: fwServNo}, false, fOK, false},
		{"vuoto", Dati{WscFW: WscNo, Firewall: fwServNo}, false, fOK, false},
		{"poor 1", Dati{WscFW: WscPoor, Firewall: fwServNo}, false, aIncerto, true},
		{"poor 2", Dati{WscFW: WscPoor, Firewall: fwServNo}, true, nonC, false},
		{"off 2", Dati{WscFW: WscOff, Firewall: fwServNo}, true, nonC, false},
		{"poor 2 appena acceso", Dati{WscFW: WscPoor, Firewall: fwServNo, AppenaAcceso: true}, true, aIncerto, false},
		{"poor + servizio letto acceso", Dati{WscFW: WscPoor, Firewall: fwTutti}, false, fOK, false},
	}
	for _, c := range casi {
		e := GiudizioFirewall(c.d, c.secondo)
		controlla(t, c.nome, e, c.a)
		if e.Riprova != c.riprova {
			t.Errorf("%s: Riprova=%v, volevo %v", c.nome, e.Riprova, c.riprova)
		}
	}
}

// 3.3.5: Defender spento del tutto, Windows che dice "poor" e nessun altro antivirus nell'elenco: non c'è
// nessun antivirus. Se l'elenco non si è letto resta il messaggio prudente di prima.
func TestV335NessunAntivirus(t *testing.T) {
	d := Dati{WscAV: WscPoor, Defender: Defender{Letto: true, Modo: "Not running", GiorniFirme: -1}, AltriAVLetti: true}
	if e := GiudizioAntivirus(d, true); e.Codice != "spento" || e.Punti != 20 {
		t.Errorf("nessun antivirus: %+v", e)
	}
	d.AltriAVLetti = false
	if e := GiudizioAntivirus(d, true); e.Codice != "altro_poor" {
		t.Errorf("elenco non letto: %+v", e)
	}
	d.AltriAVLetti, d.NomeAV = true, "ESET"
	if e := GiudizioAntivirus(d, true); e.Codice != "altro_poor" || len(e.Parti) != 1 {
		t.Errorf("con un altro antivirus: %+v", e)
	}
}
