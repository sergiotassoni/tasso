// Package sicurezza: il giudizio su antivirus e firewall, uguale per tutta Tasso (Salute del PC,
// voto in Home, report Discord, Controllo sicurezza, scansione dell'Ufficio). Qui solo la logica,
// senza Windows, così si prova anche su Linux: go test ./sicurezza/
//
// Regola (Sergio 11/12): Tasso dice SEMPRE la verità. Il Centro sicurezza di Windows (WSC) subito
// dopo l'accensione può dire "poor" anche con Defender acceso e aggiornato e il firewall acceso: per
// questo quello che conta sono le letture dirette (Defender, profili del firewall, servizio mpssvc).
// Un problema si segnala solo se è confermato; se non si può ancora sapere (PC appena acceso,
// Windows che non risponde) si rilegge una volta dopo 20-30 secondi e, se resta incerto, si dice
// "Windows sta ancora avviando la sicurezza: ricontrollo tra poco" senza togliere punti.
package sicurezza

import (
	"strconv"
	"strings"
)

// Stati del Centro sicurezza di Windows (salute_wsc.go).
const (
	WscOK   = "ok"   // acceso e aggiornato
	WscPoor = "poor" // spento o non aggiornato (o Windows ancora in avvio)
	WscOff  = "off"  // in pausa / nessuno attivo
	WscNo   = ""     // Windows non ha risposto o non lo sorveglia
)

// Stati del giudizio.
const (
	OK       = "ok"       // a posto
	Problema = "problema" // problema vero, confermato: toglie punti
	Incerto  = "incerto"  // Windows sta ancora avviando la sicurezza: 0 punti, si ricontrolla
	NonLetto = "nonletto" // non si riesce a sapere: 0 punti
)

// Defender: quello che dice Get-MpComputerStatus.
type Defender struct {
	Letto       bool   // Get-MpComputerStatus ha risposto
	Modo        string // AMRunningMode: "Normal", "Passive Mode", "SxS Passive Mode", "EDR Block Mode", "Not running" ("" su Windows vecchi)
	Servizio    bool   // AMServiceEnabled
	Antivirus   bool   // AntivirusEnabled
	TempoReale  bool   // RealTimeProtectionEnabled
	GiorniFirme int    // giorni dall'ultimo aggiornamento delle firme (-1 = non letto)
}

// Firewall: i profili di Windows Firewall (Get-NetFirewallProfile, ActiveStore) e il servizio mpssvc.
type Firewall struct {
	Letto          bool     // Get-NetFirewallProfile ha risposto
	Spenti         []string // profili spenti, con il nome di Windows: Domain, Private, Public
	ServizioLetto  bool     // Get-Service mpssvc ha risposto
	ServizioAcceso bool     // mpssvc in esecuzione
}

// Dati: tutto quello che Tasso ha letto.
type Dati struct {
	WscAV, WscFW string
	Defender     Defender
	Firewall     Firewall
	NomeAV       string // l'antivirus non Microsoft che Windows conosce (solo se serve)
	NomeFW       string // il firewall non Microsoft che Windows conosce (solo se serve)
	AltriAVLetti bool   // l'elenco degli altri antivirus è stato letto (NomeAV vuoto = non ce ne sono)
	AppenaAcceso bool   // il PC è acceso da meno di 5 minuti
}

// Esito: il giudizio, con il testo in italiano. Titolo e Consiglio possono avere {0}, che vale Parti
// (ognuna tradotta da sé, poi unite con ", ").
type Esito struct {
	Stato     string
	Codice    string // per gli script: ok, rt_off, firme, spento, altro_poor, altro_off, profili, servizio, incerto, nonletto, segnala
	Punti     int
	Titolo    string
	Consiglio string
	Parti     []string
	Azione    string // pulsante della Salute: avopen (Apri, Sicurezza di Windows), avupdate (Aggiorna), security (Apri, firewall), ""
	Riprova   bool   // conviene rileggere tra 20-30 secondi prima di giudicare
}

// Testo: il modello con {0} sostituito (in italiano, per i test e per chi non traduce).
func (e Esito) Testo(modello string) string {
	return strings.ReplaceAll(modello, "{0}", strings.Join(e.Parti, ", "))
}

// Testi (in italiano: le traduzioni sono in i18n/*.json, sezione "ps").
const (
	TAVOk = "Antivirus attivo e aggiornato"
	// giro 12 (G12-04): attivo, ma l'età degli aggiornamenti non si legge: mai "aggiornato" senza saperlo.
	TAVAttivo           = "Antivirus attivo"
	TAVFirmeNonLette    = "Antivirus attivo, ma non riesco a leggere i suoi aggiornamenti"
	TAVFirmeNonLetteTip = "Guarda in Sicurezza di Windows > Protezione da virus e minacce > Aggiornamenti della protezione."
	TIncerto            = "Windows sta ancora avviando la sicurezza: ricontrollo tra poco"
	TIncertoTip         = "Non devi fare niente: tra un paio di minuti Tasso guarda di nuovo antivirus e firewall."
	TRTOff              = "Antivirus in tempo reale spento"
	TRTOffTip           = "Riaccendi la Protezione in tempo reale in Sicurezza di Windows > Protezione da virus e minacce."
	TFirme              = "Antivirus non aggiornato da {0} giorni"
	TFirmeMolto         = "Antivirus non aggiornato da molto tempo"
	TFirmeTip           = "Aggiornalo con il pulsante Aggiorna della Salute del PC: ci vogliono 1-2 minuti."
	TNessunAV           = "Nessun antivirus attivo"
	TNessunAVTip        = "Riaccendi Microsoft Defender in Sicurezza di Windows > Protezione da virus e minacce."
	TAltroPoor          = "Il tuo antivirus {0} dice di non essere aggiornato: aprilo"
	TAltroPoorAnon      = "Il tuo antivirus dice di non essere aggiornato: aprilo"
	TAltroPoorTip       = "Segui quello che ti dice (di solito: aggiorna o rinnova). Se non lo usi più, disinstallalo: Windows riaccende da solo Microsoft Defender."
	TAltroOff           = "Il tuo antivirus {0} è spento o in pausa: aprilo e riaccendilo"
	TAltroOffTip        = "Se non lo usi più, disinstallalo: Windows riaccende da solo Microsoft Defender."
	TAVSegnala          = "Antivirus: Windows segnala un problema che non riesco a verificare"
	TAVSegnalaTip       = "Guarda cosa dice Sicurezza di Windows > Protezione da virus e minacce."
	TAVNonLetto         = "Antivirus: non riesco a controllarlo"
	TAVNonLettoTip      = "Guarda in Sicurezza di Windows > Protezione da virus e minacce."

	TFWOk          = "Firewall acceso"
	TFWAltro       = "Firewall: lo gestisce {0}"
	TFWProfili     = "Firewall spento sulle reti: {0}"
	TFWProfiliTip  = "Riaccendilo in Sicurezza di Windows > Firewall e protezione rete."
	TFWServizio    = "Firewall spento (il servizio Windows Firewall è fermo)"
	TFWServizioTip = "Riaccendilo in Sicurezza di Windows > Firewall e protezione rete. Se non si accende, riavvia il PC."
	TFWSegnala     = "Firewall: Windows segnala un problema che non riesco a verificare"
	TFWSegnalaTip  = "Guarda cosa dice Sicurezza di Windows > Firewall e protezione rete."
	TFWNonLetto    = "Firewall: non riesco a controllarlo"
	TFWNonLettoTip = "Guarda in Sicurezza di Windows > Firewall e protezione rete."
	// giro 12 (G12-05): profili accesi ma lo stato del servizio Windows Firewall non si legge e Windows
	// segnala un problema: mai "Firewall acceso" senza saperlo.
	TFWNonControllo = "Non riesco a controllare il firewall: guarda in Sicurezza di Windows"

	// I profili, con le parole di Sicurezza di Windows.
	TRetiDominio  = "rete di dominio"
	TRetiPrivata  = "rete privata"
	TRetiPubblica = "rete pubblica"
)

// Testi: tutti i testi che possono uscire (per il controllo delle traduzioni).
func Testi() []string {
	return []string{TAVOk, TAVAttivo, TAVFirmeNonLette, TAVFirmeNonLetteTip, TFWNonControllo, TIncerto, TIncertoTip, TRTOff, TRTOffTip, TFirme, TFirmeMolto, TFirmeTip, TNessunAV, TNessunAVTip,
		TAltroPoor, TAltroPoorAnon, TAltroPoorTip, TAltroOff, TAltroOffTip, TAVSegnala, TAVSegnalaTip, TAVNonLetto, TAVNonLettoTip,
		TFWOk, TFWAltro, TFWProfili, TFWProfiliTip, TFWServizio, TFWServizioTip, TFWSegnala, TFWSegnalaTip, TFWNonLetto, TFWNonLettoTip,
		TRetiDominio, TRetiPrivata, TRetiPubblica}
}

func incerto() Esito {
	return Esito{Stato: Incerto, Codice: "incerto", Titolo: TIncerto, Consiglio: TIncertoTip}
}

// aspetta: un dubbio. Prima lettura: si rilegge (Riprova). Seconda: con il PC appena acceso
// "sto ancora avviando", altrimenti quello che si sa (altrimenti).
func aspetta(d Dati, secondo bool, altrimenti Esito) Esito {
	if !secondo {
		e := incerto()
		e.Riprova = true
		return e
	}
	if d.AppenaAcceso {
		return incerto()
	}
	return altrimenti
}

// modoNormale: Defender è l'antivirus principale (non a riposo per un altro antivirus).
func modoNormale(m string) bool {
	m = strings.ToLower(strings.TrimSpace(m))
	return m == "" || m == "normal"
}

// GiudizioAntivirus: il giudizio sull'antivirus. secondo=true alla seconda lettura (dopo 20-30 secondi).
func GiudizioAntivirus(d Dati, secondo bool) Esito {
	def := d.Defender
	defPrincipale := def.Letto && modoNormale(def.Modo)
	// 1) Defender è l'antivirus e lavora: la sua parola vale più di quella del Centro sicurezza.
	if defPrincipale && def.Servizio && def.Antivirus {
		if !def.TempoReale {
			e := Esito{Stato: Problema, Codice: "rt_off", Punti: 20, Titolo: TRTOff, Consiglio: TRTOffTip, Azione: "avopen"}
			if d.AppenaAcceso { // all'accensione la protezione può partire qualche secondo dopo
				return aspetta(d, secondo, e)
			}
			return e
		}
		if def.GiorniFirme > 7 {
			if def.GiorniFirme > 365 { // mai aggiornato o data assurda
				return Esito{Stato: Problema, Codice: "firme", Punti: 8, Titolo: TFirmeMolto, Consiglio: TFirmeTip, Azione: "avupdate"}
			}
			return Esito{Stato: Problema, Codice: "firme", Punti: 8, Titolo: TFirme, Consiglio: TFirmeTip, Parti: []string{strconv.Itoa(def.GiorniFirme)}, Azione: "avupdate"}
		}
		// giro 12 (G12-04): età degli aggiornamenti non letta (-1): "aggiornato" solo se lo dice il Centro
		// sicurezza; se no si rilegge e poi si dice solo quello che si sa, senza togliere punti.
		if def.GiorniFirme < 0 && d.WscAV != WscOK {
			if d.WscAV == WscPoor || d.WscAV == WscOff { // Windows segnala qualcosa: forse proprio gli aggiornamenti
				return aspetta(d, secondo, Esito{Stato: NonLetto, Codice: "firme_nonlette", Titolo: TAVFirmeNonLette, Consiglio: TAVFirmeNonLetteTip, Azione: "avopen"})
			}
			return aspetta(d, secondo, Esito{Stato: OK, Codice: "ok", Titolo: TAVAttivo})
		}
		return Esito{Stato: OK, Codice: "ok", Titolo: TAVOk}
	}
	// 2) Un altro antivirus (o Defender a riposo) e il Centro sicurezza dice che va bene.
	if d.WscAV == WscOK {
		return Esito{Stato: OK, Codice: "ok", Titolo: TAVOk}
	}
	nome := strings.TrimSpace(d.NomeAV)
	// 3) Defender è l'antivirus principale ma è spento, e non c'è un altro antivirus.
	if defPrincipale && nome == "" {
		e := Esito{Stato: Problema, Codice: "spento", Punti: 20, Titolo: TNessunAV, Consiglio: TNessunAVTip, Azione: "avopen"}
		if d.AppenaAcceso { // il servizio di Defender può partire dopo
			return aspetta(d, secondo, e)
		}
		return e
	}
	// 4) Un altro antivirus, oppure Defender non risponde: decide il Centro sicurezza, ma solo se
	// lo dice due volte (a 20-30 secondi di distanza).
	switch d.WscAV {
	case WscPoor:
		var e Esito
		switch {
		case nome != "":
			e = Esito{Stato: Problema, Codice: "altro_poor", Punti: 8, Titolo: TAltroPoor, Consiglio: TAltroPoorTip, Parti: []string{nome}, Azione: "avopen"}
		// 3.3.5: Defender spento del tutto e nessun altro nell'elenco: non c'è nessun antivirus (prima diceva "non aggiornato")
		case def.Letto && d.AltriAVLetti && !def.Servizio && !def.Antivirus && strings.EqualFold(strings.TrimSpace(def.Modo), "Not running"):
			e = Esito{Stato: Problema, Codice: "spento", Punti: 20, Titolo: TNessunAV, Consiglio: TNessunAVTip, Azione: "avopen"}
		case def.Letto: // Defender a riposo: c'è un altro antivirus, ma Windows non ne dà il nome
			e = Esito{Stato: Problema, Codice: "altro_poor", Punti: 8, Titolo: TAltroPoorAnon, Consiglio: TAltroPoorTip, Azione: "avopen"}
		default: // non so chi è l'antivirus: non tiro a indovinare
			e = Esito{Stato: NonLetto, Codice: "segnala", Titolo: TAVSegnala, Consiglio: TAVSegnalaTip, Azione: "avopen"}
		}
		return aspetta(d, secondo, e)
	case WscOff:
		var e Esito
		switch {
		case nome != "":
			e = Esito{Stato: Problema, Codice: "altro_off", Punti: 20, Titolo: TAltroOff, Consiglio: TAltroOffTip, Parti: []string{nome}, Azione: "avopen"}
		case def.Letto: // Defender a riposo e nessun altro attivo
			e = Esito{Stato: Problema, Codice: "spento", Punti: 20, Titolo: TNessunAV, Consiglio: TNessunAVTip, Azione: "avopen"}
		default:
			e = Esito{Stato: NonLetto, Codice: "segnala", Titolo: TAVSegnala, Consiglio: TAVSegnalaTip, Azione: "avopen"}
		}
		return aspetta(d, secondo, e)
	}
	// 5) Windows non risponde e Defender non è l'antivirus (o non risponde): non lo so.
	return aspetta(d, secondo, Esito{Stato: NonLetto, Codice: "nonletto", Titolo: TAVNonLetto, Consiglio: TAVNonLettoTip, Azione: "avopen"})
}

// NomeProfilo: il profilo del firewall con le parole di Sicurezza di Windows.
func NomeProfilo(p string) string {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "domain":
		return TRetiDominio
	case "private":
		return TRetiPrivata
	case "public":
		return TRetiPubblica
	}
	return strings.TrimSpace(p)
}

// GiudizioFirewall: il giudizio sul firewall. secondo=true alla seconda lettura.
func GiudizioFirewall(d Dati, secondo bool) Esito {
	// 1) Il Centro sicurezza dice acceso (conta anche i firewall non Microsoft).
	if d.WscFW == WscOK {
		return Esito{Stato: OK, Codice: "ok", Titolo: TFWOk}
	}
	fw := d.Firewall
	if fw.Letto {
		// 2) Il servizio Windows Firewall è fermo: le impostazioni accese non proteggono niente.
		if fw.ServizioLetto && !fw.ServizioAcceso {
			e := Esito{Stato: Problema, Codice: "servizio", Punti: 10, Titolo: TFWServizio, Consiglio: TFWServizioTip, Azione: "security"}
			if d.AppenaAcceso { // all'accensione il servizio parte dopo
				return aspetta(d, secondo, e)
			}
			return e
		}
		// 3) Tutti i profili accesi e servizio in esecuzione: acceso, qualunque cosa dica il Centro sicurezza.
		// Giro 12 (G12-05): se lo stato del servizio non si è letto e il Centro sicurezza dice "poor" o
		// "off", "acceso" non si può dire (profili accesi con il servizio fermo = firewall spento): si
		// rilegge e, se resta incerto, lo si dice senza togliere punti.
		if len(fw.Spenti) == 0 {
			if fw.ServizioLetto || (d.WscFW != WscPoor && d.WscFW != WscOff) {
				return Esito{Stato: OK, Codice: "ok", Titolo: TFWOk}
			}
			return aspetta(d, secondo, Esito{Stato: NonLetto, Codice: "segnala", Titolo: TFWNonControllo, Consiglio: TFWNonLettoTip, Azione: "security"})
		}
		// 4) Profili spenti ma Windows conosce un firewall di un'altra marca e non dice che è rotto.
		if n := strings.TrimSpace(d.NomeFW); n != "" && d.WscFW == WscNo {
			return Esito{Stato: OK, Codice: "ok_altro", Titolo: TFWAltro, Parti: []string{n}}
		}
		// 5) Profili spenti: problema confermato, con il nome delle reti.
		var parti []string
		for _, p := range fw.Spenti {
			if n := NomeProfilo(p); n != "" {
				parti = append(parti, n)
			}
		}
		return Esito{Stato: Problema, Codice: "profili", Punti: 10, Titolo: TFWProfili, Consiglio: TFWProfiliTip, Parti: parti, Azione: "security"}
	}
	// 6) Non riesco a leggere i profili: decide il Centro sicurezza, ma non tolgo punti senza conferma.
	if d.WscFW == WscPoor || d.WscFW == WscOff {
		return aspetta(d, secondo, Esito{Stato: NonLetto, Codice: "segnala", Titolo: TFWSegnala, Consiglio: TFWSegnalaTip, Azione: "security"})
	}
	return aspetta(d, secondo, Esito{Stato: NonLetto, Codice: "nonletto", Titolo: TFWNonLetto, Consiglio: TFWNonLettoTip, Azione: "security"})
}

// ServeRileggere: almeno uno dei due giudizi va riletto tra 20-30 secondi.
func ServeRileggere(av, fw Esito) bool { return av.Riprova || fw.Riprova }

// ServonoLetture: con il Centro sicurezza che dice "ok" per tutti e due non serve leggere altro
// (niente PowerShell ogni 10 minuti quando va tutto bene).
func ServonoLetture(wscAV, wscFW string) bool { return wscAV != WscOK || wscFW != WscOK }

// PulisciNome: il nome di un prodotto preso da Windows, senza caratteri strani e non troppo lungo.
func PulisciNome(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || r == 0x7f { // a capo, tabulazioni e altri caratteri di controllo: uno spazio
			b.WriteByte(' ')
			continue
		}
		if r == '\'' || r == '"' || r == '`' || r == '<' || r == '>' {
			continue
		}
		b.WriteRune(r)
	}
	out := strings.Join(strings.Fields(b.String()), " ")
	if r := []rune(out); len(r) > 60 {
		out = string(r[:60])
	}
	return out
}
