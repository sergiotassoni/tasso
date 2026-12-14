package dock

import "testing"

func TestEGruppo(t *testing.T) {
	casi := []struct {
		app, titolo, testo string
		vuole              bool
	}{
		{"whatsapp", "Mamma", "A che ora torni?", false},
		// fin331-12: "Nome: …" da solo non basta più (serve un secondo nome, vedi TestGruppiDueNomi)
		{"whatsapp", "Calcetto del giovedì", "Luca: ci sei stasera?", false},
		{"whatsapp", "Calcetto del giovedì", "~ Luca: ci sei stasera?", true},
		{"whatsapp", "Luca @ Calcetto", "ci sei?", true},
		{"telegram", "Giulia", "Foto", false},
		{"telegram", "Famiglia", "Papà Rossi: arrivo", false},
		{"telegram", "Giulia", "Giulia: ciao", false},
		{"discord", "Marco", "entri in vocale?", false},
		{"discord", "Marco (#generale, Server Amici)", "ciao", true},
		{"steam", "Amico", "Luca: ciao", false},
		{"whatsapp", "Mamma", "", false},
	}
	for _, c := range casi {
		if g := EGruppo(c.app, c.titolo, c.testo); g != c.vuole {
			t.Errorf("EGruppo(%q, %q, %q) = %v, voglio %v", c.app, c.titolo, c.testo, g, c.vuole)
		}
	}
}

// fin331-12: un messaggio privato che comincia con "Parola: …" non è un gruppo. Un titolo diventa
// gruppo solo dopo 2 nomi diversi prima dei ":" negli ultimi 30 minuti.
func TestGruppiDueNomi(t *testing.T) {
	var g Gruppi
	t0 := int64(1_800_000_000)
	// privati: il primo "Parola: …" resta privato (e avvisa)
	for _, c := range [][3]string{
		{"whatsapp", "Mamma", "Attenzione: ho cambiato numero"},
		{"whatsapp", "Mario Rossi", "Promemoria: domani alle 10"},
		{"whatsapp", "Luca", "PS: portami il caricatore"},
		{"telegram", "Anna", "Indirizzo: via Roma 3"},
	} {
		if g.EGruppo(c[0], c[1], c[2], t0) {
			t.Errorf("%v: preso per un gruppo, deve avvisare", c)
		}
	}
	// lo stesso nome due volte nella stessa chat: ancora privato
	if g.EGruppo("whatsapp", "Mamma", "Attenzione: richiamami", t0+60) {
		t.Error("stesso nome due volte: non è un gruppo")
	}
	// gruppo vero: il primo nome passa, dal secondo nome diverso è un gruppo
	if g.EGruppo("whatsapp", "Calcetto", "Luca: ci sei?", t0) {
		t.Error("primo nome: nel dubbio si avvisa")
	}
	if !g.EGruppo("whatsapp", "Calcetto", "Marco: io sì", t0+30) {
		t.Error("secondo nome diverso: è un gruppo")
	}
	if !g.EGruppo("whatsapp", "Calcetto", "Luca: allora alle 9", t0+90) {
		t.Error("gruppo già riconosciuto: resta gruppo")
	}
	// la stessa chat su un'altra app è un'altra chat
	if g.EGruppo("telegram", "Calcetto", "Gianni: ciao", t0+100) {
		t.Error("altra app: chat diversa")
	}
	// dopo 30 minuti i nomi si dimenticano
	if g.EGruppo("whatsapp", "Calcetto", "Paolo: c'è nessuno?", t0+31*60+100) {
		t.Error("nomi più vecchi di 30 minuti: si dimenticano")
	}
	// sicuri: subito gruppo, anche al primo messaggio
	if !g.EGruppo("whatsapp", "Lavoro", "~ Sara: buongiorno", t0) || !g.EGruppo("whatsapp", "Luca @ Calcetto", "ci sei?", t0) ||
		!g.EGruppo("discord", "Marco (#generale, Server Amici)", "ciao", t0) {
		t.Error("~, @ e canale Discord: gruppo subito")
	}
	// senza nome prima dei ":": mai gruppo
	if g.EGruppo("whatsapp", "Mamma", "A che ora torni?", t0) {
		t.Error("messaggio normale: non è un gruppo")
	}
}
