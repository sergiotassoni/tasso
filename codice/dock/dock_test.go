package dock

import (
	"math"
	"testing"
)

func TestNormalizzaNuove(t *testing.T) {
	im := Normalizza(Impostazioni{}, true)
	if im.Stile != "filo" || im.Gaming.Lato != "dx" || im.Ufficio.Lato != "dx" {
		t.Fatalf("valori di base sbagliati: %+v", im)
	}
	if im.Gaming.Trasparenza != TrasparenzaGaming || im.Ufficio.Trasparenza != TrasparenzaUfficio {
		t.Fatalf("trasparenze di base sbagliate: %d %d", im.Gaming.Trasparenza, im.Ufficio.Trasparenza)
	}
	if im.PallinoY <= 0 || im.PallinoY > 1 || im.PallinoLato != "dx" {
		t.Fatalf("pallino di base sbagliato: %+v", im)
	}
}

func TestNormalizzaLimiti(t *testing.T) {
	im := Normalizza(Impostazioni{
		Stile:     "boh",
		PallinoY:  math.NaN(),
		Gaming:    Barra{Trasparenza: 300, Tema: "inventato", Lato: "su", Schermo: -2, Strumenti: []string{"live", "live", "x", "app"}},
		Ufficio:   Barra{Trasparenza: -5, Tema: "carta", Lato: "sx", SoloTasto: true},
		AppSpente: []string{"WhatsApp", "nessuna", "discord", "whatsapp"},
	}, false)
	if im.Stile != "filo" || im.PallinoY != 0.7 {
		t.Fatalf("stile o pallino: %+v", im)
	}
	g := im.Gaming
	if g.Trasparenza != MaxTrasparenza || g.Tema != "" || g.Lato != "dx" || g.Schermo != 0 {
		t.Fatalf("Gaming non corretta: %+v", g)
	}
	if len(g.Strumenti) != 2 || g.Strumenti[0] != "live" || g.Strumenti[1] != "app" {
		t.Fatalf("strumenti doppi o inventati rimasti: %v", g.Strumenti)
	}
	u := im.Ufficio
	if u.Trasparenza != 0 || u.Tema != "carta" || u.Lato != "sx" || u.SoloTasto {
		t.Fatalf("Ufficio non corretta: %+v", u)
	}
	if len(im.AppSpente) != 2 || im.AppSpente[0] != "discord" || im.AppSpente[1] != "whatsapp" {
		t.Fatalf("app spente: %v", im.AppSpente)
	}
}

func TestStrumentiDiBase(t *testing.T) {
	if s := StrumentiDi(Barra{}, true); s[0] != "statoUfficio" {
		t.Fatalf("Ufficio: %v", s)
	}
	if s := StrumentiDi(Barra{}, false); s[0] != "stato" {
		t.Fatalf("Gaming: %v", s)
	}
	b := Barra{Strumenti: []string{"statoUfficio", "live"}}
	if s := StrumentiDi(b, false); len(s) != 2 || s[0] != "statoUfficio" {
		t.Fatalf("pezzi dell'Ufficio in Gaming: %v", s)
	}
}

func TestRiconosci(t *testing.T) {
	casi := []struct{ nome, aumid, titolo, id string }{
		{"WhatsApp", "5319275A.WhatsAppDesktop_cv1g1gvanyjgm!App", "Sara", "whatsapp"},
		{"Telegram Desktop", "TelegramDesktop", "Ken", "telegram"},
		{"Discord", "com.squirrel.Discord.Discord", "Marco", "discord"},
		{"League of Legends", "", "", "lol"},
		{"Riot Client", "", "", "riot"},
		{"Google Chrome", "Chrome", "WhatsApp Web", "whatsapp"},
		{"Microsoft Edge", "MSEdge", "Twitch", "twitch"},
		{"Google Chrome", "Chrome", "Riunione", "altro"},
		{"Blocco note", "", "WhatsApp", "altro"}, // il titolo conta solo per i browser
		{"Instagram", "", "", "instagram"},
		{"TikTok", "", "", "tiktok"},
	}
	for _, c := range casi {
		if a := Riconosci(c.nome, c.aumid, c.titolo); a.ID != c.id {
			t.Errorf("%q/%q/%q: %q, volevo %q", c.nome, c.aumid, c.titolo, a.ID, c.id)
		}
	}
	if a := Riconosci("", "", ""); a.Nome != "App" || a.ID != "altro" {
		t.Errorf("app senza nome: %+v", a)
	}
}

func TestColoriApp(t *testing.T) {
	for _, a := range Apps {
		if len(a.Colori) == 0 {
			t.Errorf("%s senza colore", a.ID)
		}
		for _, c := range append(append([]string{}, a.Colori...), a.Anello...) {
			if len(c) != 7 || c[0] != '#' {
				t.Errorf("%s: colore %q non valido", a.ID, c)
			}
		}
	}
	if a, _ := AppPerID("lol"); len(a.Colori) != 2 {
		t.Errorf("League of Legends deve essere oro e blu: %v", a.Colori)
	}
}

func TestPosiziona(t *testing.T) {
	area := Rett{0, 0, 1920, 1040}
	r := Posiziona(area, "dx", 64, 560, 1.5)
	if r.R != 1920 || r.Larg() != 96 || r.Alt() != 840 || r.T != 100 {
		t.Fatalf("destra 150%%: %+v", r)
	}
	r = Posiziona(area, "sx", 400, 2000, 1)
	if r.L != 0 || r.Alt() != 1040 || r.T != 0 {
		t.Fatalf("sinistra, più alta dello schermo: %+v", r)
	}
	// secondo schermo a sinistra (coordinate negative)
	r = Posiziona(Rett{-1920, 0, 0, 1080}, "dx", 10, 100, 1)
	if r.R != 0 || r.L != -10 {
		t.Fatalf("schermo a sinistra: %+v", r)
	}
}

func TestPallino(t *testing.T) {
	area := Rett{0, 0, 1000, 800}
	p := PosizionaPallino(area, "sx", 0, 56, 1)
	if p.L != 6 || p.T != 6 || p.Larg() != 56 {
		t.Fatalf("pallino in alto a sinistra: %+v", p)
	}
	p = PosizionaPallino(area, "dx", 1, 56, 1)
	if p.R != 994 || p.B != 794 {
		t.Fatalf("pallino in basso a destra: %+v", p)
	}
	lato, f := AttaccaPallino(area, 100, 400)
	if lato != "sx" || f != 0.5 {
		t.Fatalf("attacca: %s %v", lato, f)
	}
	lato, f = AttaccaPallino(area, 900, -50)
	if lato != "dx" || f != 0.02 {
		t.Fatalf("attacca fuori: %s %v", lato, f)
	}
}
