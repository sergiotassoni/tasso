package dock

import (
	"encoding/json"
	"math"
	"testing"
)

func TestNormalizzaNuove(t *testing.T) {
	im := Normalizza(Impostazioni{}, true)
	// regole del proprietario: le funzioni "sospette" sono spente di base (un tocco le accende)
	for _, k := range []string{"sconti", "agenda", "mirino", "gratis", "appunti"} {
		if im.Fa(k) {
			t.Errorf("%s deve essere spenta di base", k)
		}
	}
	if im.AvvisiSi {
		t.Error("notifiche di Windows accese di base")
	}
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
		{"Google Chrome", "Chrome", "Pippo www.twitch.tv", "twitch"},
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

func TestMieApp(t *testing.T) {
	im := Normalizza(Impostazioni{MieApp: []MiaApp{
		{Percorso: `C:\Programmi\Spotify\Spotify.exe`},
		{Nome: "  Doppione ", Percorso: `c:\programmi\spotify\SPOTIFY.exe`},
		{Nome: "Vuota", Percorso: "  "},
		{Nome: "Chrome", Percorso: `C:\Users\Sergio\Desktop\Google Chrome.lnk`},
	}}, false)
	if len(im.MieApp) != 2 || im.MieApp[0].Nome != "Spotify" || im.MieApp[1].Nome != "Chrome" {
		t.Fatalf("MieApp normalizzate male: %+v", im.MieApp)
	}
	var tante []MiaApp
	for i := 0; i < 12; i++ {
		tante = append(tante, MiaApp{Percorso: `C:\a\` + string(rune('a'+i)) + `.exe`})
	}
	if n := len(Normalizza(Impostazioni{MieApp: tante}, false).MieApp); n != MaxMieApp {
		t.Fatalf("massimo %d app, ne restano %d", MaxMieApp, n)
	}
	prima := []MiaApp{{Nome: "A", Percorso: `C:\a.exe`}, {Nome: "B", Percorso: `C:\b.exe`}}
	nuove := []MiaApp{{Nome: "B nuovo nome", Percorso: `C:\B.exe`}, {Nome: "Intrusa", Percorso: `C:\Windows\cmd.exe`}}
	if got := TieniMieApp(nuove, prima); len(got) != 1 || got[0].Nome != "B nuovo nome" {
		t.Fatalf("TieniMieApp deve tenere solo i file già scelti: %+v", got)
	}
	if NomeDaPercorso(`D:\Giochi\Riot Client.lnk`) != "Riot Client" || NomeDaPercorso("/x/y.url") != "y" {
		t.Fatal("NomeDaPercorso")
	}
}

func TestIsola(t *testing.T) {
	area := Rett{0, 0, 1920, 1040}
	for _, c := range []struct {
		posto      string
		x, y, w, h int32
	}{
		{"su", 830, 0, 260, 56},
		{"su-sx", 0, 0, 260, 56},
		{"su-dx", 1660, 0, 260, 56},
		{"sx", 0, 492, 260, 56},
		{"dx", 1660, 492, 260, 56},
		{"giu", 830, 984, 260, 56},
		{"giu-dx", 1660, 984, 260, 56},
	} {
		r := PosizionaIsola(area, c.posto, 260, 56, 1)
		if r != (Rett{c.x, c.y, c.x + c.w, c.y + c.h}) {
			t.Errorf("%s: %+v", c.posto, r)
		}
	}
	for _, c := range []struct {
		x, y  int32
		posto string
	}{
		{960, 10, "su"}, {10, 10, "su-sx"}, {1900, 20, "su-dx"}, {5, 520, "sx"}, {1910, 520, "dx"},
		{960, 1030, "giu"}, {20, 1000, "giu-sx"}, {1900, 1000, "giu-dx"}, {960, 400, "su"}, {700, 520, "sx"},
	} {
		if p := AttaccaIsola(area, c.x, c.y); p != c.posto {
			t.Errorf("AttaccaIsola(%d,%d) = %s, atteso %s", c.x, c.y, p, c.posto)
		}
	}
	b := normalizzaBarra(Barra{Posto: "boh", Colore: "#ZZ0000"}, false)
	if b.Posto != "su" || b.Colore != "" {
		t.Errorf("normalizza: %+v", b)
	}
	b = normalizzaBarra(Barra{Posto: "giu-sx", Colore: "#AA00ff"}, false)
	if b.Posto != "giu-sx" || b.Colore != "#aa00ff" {
		t.Errorf("normalizza: %+v", b)
	}
}

func TestFunzioniNuove(t *testing.T) {
	im := Normalizza(Impostazioni{
		Funzioni:   map[string]bool{"mirino": true, "inventata": true},
		Mirino:     Mirino{Forma: "stella", Colore: "verde", Misura: 500},
		Profili:    map[string]Profilo{" Gioco A ": {Colore: "VINO"}, "b": {Colore: "#zzzzzz"}},
		Promemoria: []Promemoria{{ID: 1, Testo: "  ", Ora: 5}, {ID: 2, Testo: "Chiama Luca", Ora: 10}},
		Widget:     []Widget{{Tipo: "meteo", Citta: "Milano", Lat: 45.4, Lon: 9.2}, {Tipo: "meteo"}, {Tipo: "virus"}, {Tipo: "note"}},
	}, false)
	if !im.Fa("mirino") || im.Fa("inventata") || !im.Fa("caldo") {
		t.Fatalf("funzioni: %v", im.Funzioni)
	}
	// una funzione che questa versione non ha (di una versione più nuova) resta salvata ma non conta
	if v, ok := im.Funzioni["inventata"]; !ok || !v {
		t.Fatal("la scelta di una funzione di una versione più nuova si è persa")
	}
	if im.Mirino.Forma != "croce-punto" || im.Mirino.Misura > 60 || im.Mirino.Misura < 8 {
		t.Fatalf("mirino: %+v", im.Mirino)
	}
	if len(im.Profili) != 1 || im.Profili["gioco a"].Colore != "vino" {
		t.Fatalf("profili: %+v", im.Profili)
	}
	if len(im.Promemoria) != 1 || im.Promemoria[0].Testo != "Chiama Luca" {
		t.Fatalf("promemoria: %+v", im.Promemoria)
	}
	if len(im.Widget) != 2 || im.Widget[0].Tipo != "meteo" || im.Widget[1].Tipo != "note" {
		t.Fatalf("widget: %+v", im.Widget)
	}
	if im.LivelloPulizia != LivelloPuliziaBase {
		t.Fatalf("livello pulizia di base: %d", im.LivelloPulizia)
	}
	if Normalizza(Impostazioni{LivelloPulizia: 4}, false).LivelloPulizia != 4 || Normalizza(Impostazioni{LivelloPulizia: 9}, false).LivelloPulizia != LivelloPuliziaBase {
		t.Fatal("livello pulizia fuori misura")
	}
}

// "amici" (mai fatto) non è più uno strumento: le impostazioni vecchie che lo hanno restano valide
// e lo perdono; "appunti" esiste ancora ma non è di base in Ufficio (legge gli appunti).
func TestStrumentiAmiciAppunti(t *testing.T) {
	for _, s := range StrumentiGaming {
		if s == "amici" {
			t.Fatal("amici è ancora tra gli strumenti di base di Gaming")
		}
	}
	for _, s := range StrumentiUfficio {
		if s == "appunti" {
			t.Fatal("appunti è ancora tra gli strumenti di base di Ufficio")
		}
	}
	if StrumentoValido("amici") {
		t.Fatal("amici è ancora uno strumento valido")
	}
	if !StrumentoValido("appunti") {
		t.Fatal("appunti si deve poter accendere")
	}
	vecchie := Impostazioni{Gaming: Barra{Strumenti: []string{"stato", "amici", "giochi"}}}
	g := Normalizza(vecchie, false).Gaming
	if len(g.Strumenti) != 2 || g.Strumenti[0] != "stato" || g.Strumenti[1] != "giochi" {
		t.Fatalf("amici salvato non tolto bene: %v", g.Strumenti)
	}
	solo := Normalizza(Impostazioni{Gaming: Barra{Strumenti: []string{"amici"}}}, false).Gaming
	if s := StrumentiDi(solo, false); len(s) == 0 || s[0] != "stato" {
		t.Fatalf("con solo amici salvato servono gli strumenti di base: %v", s)
	}
}

func TestSitoValido(t *testing.T) {
	buoni := map[string]string{
		"gmail.com":                      "https://gmail.com/",
		" https://www.google.com ":       "https://www.google.com/",
		"http://192.168.1.1/admin":       "http://192.168.1.1/admin",
		"store.steampowered.com/app/570": "https://store.steampowered.com/app/570",
	}
	for in, want := range buoni {
		if got, ok := SitoValido(in); !ok || got != want {
			t.Errorf("SitoValido(%q) = %q, %v; voglio %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "ciao", "file:///C:/Windows", "javascript:alert(1)", "https://a b.com", "https://x.com/\"", "ftp://x.com", "https://user:pw@x.com", "https://.com"} {
		if got, ok := SitoValido(in); ok {
			t.Errorf("SitoValido(%q) = %q: doveva rifiutarlo", in, got)
		}
	}
	if n := NomeDaSito("https://www.repubblica.it/x"); n != "repubblica.it" {
		t.Errorf("NomeDaSito = %q", n)
	}
	l := normalizzaMieApp([]MiaApp{{Percorso: "https://mail.google.com/"}})
	if len(l) != 1 || l[0].Nome != "mail.google.com" {
		t.Errorf("nome del sito: %+v", l)
	}
}

func TestFotoBase(t *testing.T) {
	im := Normalizza(Impostazioni{}, true)
	if im.Foto.Prende != "tutto" || im.Foto.Fa != "entrambi" {
		t.Errorf("foto di base: %+v", im.Foto)
	}
	im = Normalizza(Impostazioni{Foto: Foto{Prende: "zona", Fa: "boh"}}, false)
	if im.Foto.Prende != "zona" || im.Foto.Fa != "entrambi" {
		t.Errorf("foto: %+v", im.Foto)
	}
}

// Oltre MaxPromemoria restano quelli che scadono prima, anche se sono in fondo all'elenco,
// e la chiave del colore per gioco segue ChiaveProfilo.
func TestPromemoriaTenutiPerScadenza(t *testing.T) {
	var l []Promemoria
	for i := 0; i < MaxPromemoria+5; i++ {
		l = append(l, Promemoria{ID: int64(i + 1), Testo: "p", Ora: int64(10000 - i)})
	}
	im := Normalizza(Impostazioni{Promemoria: l}, false)
	if len(im.Promemoria) != MaxPromemoria {
		t.Fatalf("promemoria: %d, attesi %d", len(im.Promemoria), MaxPromemoria)
	}
	for _, p := range im.Promemoria {
		if p.Ora > 10000-5 {
			t.Errorf("tenuto %d, che scade tra gli ultimi", p.Ora)
		}
	}
	for i := 1; i < len(im.Promemoria); i++ {
		if im.Promemoria[i-1].Ora > im.Promemoria[i].Ora {
			t.Errorf("promemoria non in ordine di ora")
		}
	}
	if k := ChiaveProfilo("  Città DEL Gioco  "); k != "città del gioco" {
		t.Errorf("ChiaveProfilo = %q", k)
	}
	im = Normalizza(Impostazioni{Profili: map[string]Profilo{" Fortnite ": {Colore: "oceano"}}}, false)
	if _, ok := im.Profili["fortnite"]; !ok {
		t.Errorf("profilo non normalizzato: %v", im.Profili)
	}
}

// Correttore isola (c28, c20): lo schermo si ricorda anche per nome, solo nomi veri di Windows;
// "Mostra il testo dei messaggi" è spento di base e una scelta fatta resta.
func TestSchermoNomeETestoAvvisi(t *testing.T) {
	im := Normalizza(Impostazioni{}, true)
	if im.TestoAvvisi {
		t.Fatal("il testo dei messaggi deve essere spento di base")
	}
	im.TestoAvvisi = true
	im.Gaming.SchermoNome = `\\.\DISPLAY2`
	im.Ufficio.SchermoNome = `C:\Windows`
	im = Normalizza(im, false)
	if !im.TestoAvvisi {
		t.Fatal("la scelta del testo dei messaggi si è persa")
	}
	if im.Gaming.SchermoNome != `\\.\DISPLAY2` {
		t.Fatalf("nome dello schermo perso: %q", im.Gaming.SchermoNome)
	}
	if im.Ufficio.SchermoNome != "" {
		t.Fatalf("nome dello schermo non valido tenuto: %q", im.Ufficio.SchermoNome)
	}
	b, _ := json.Marshal(im)
	var di Impostazioni
	if err := json.Unmarshal(b, &di); err != nil || di.Gaming.SchermoNome != `\\.\DISPLAY2` || !di.TestoAvvisi {
		t.Fatalf("andata e ritorno in JSON: %v %+v", err, di.Gaming)
	}
}

// ricontrollo-28: 27" principale (DISPLAY1), ultrawide sotto (DISPLAY2), 4K a destra (DISPLAY3).
// Isola sul 4K → salvato schermo 2, DISPLAY3. Sergio rende principale il 4K: ordine nuovo
// [4K, 27", ultrawide]; la pagina segna "Schermo 1". Clic su "Schermo 3" (l'ultrawide): arriva
// schermo 2, uguale al numero vecchio salvato. Deve andare sull'ultrawide.
func TestNomeSchermoSceltoOrdineCambiato(t *testing.T) {
	prima := Barra{Schermo: 2, SchermoNome: `\\.\DISPLAY3`}
	nomi := []string{`\\.\DISPLAY3`, `\\.\DISPLAY1`, `\\.\DISPLAY2`}
	// la pagina vecchia manda solo il numero (e il nome di prima, dentro le impostazioni intere)
	if g := NomeSchermoScelto(Barra{Schermo: 2, SchermoNome: `\\.\DISPLAY3`}, prima, nomi); g != `\\.\DISPLAY2` {
		t.Fatalf("solo numero: %q, voglio DISPLAY2", g)
	}
	// la pagina nuova manda anche il nome
	if g := NomeSchermoScelto(Barra{Schermo: 2, SchermoNome: `\\.\DISPLAY2`}, prima, nomi); g != `\\.\DISPLAY2` {
		t.Fatalf("numero e nome: %q, voglio DISPLAY2", g)
	}
	// un altro cambio (per esempio il colore): la pagina rimanda il numero di adesso, il nome resta
	if g := NomeSchermoScelto(Barra{Schermo: 0, SchermoNome: `\\.\DISPLAY3`}, prima, nomi); g != `\\.\DISPLAY3` {
		t.Fatalf("stesso schermo: %q, voglio DISPLAY3", g)
	}
	// stesso numero senza nome: resta quello di prima
	if g := NomeSchermoScelto(Barra{Schermo: 0}, prima, nomi); g != `\\.\DISPLAY3` {
		t.Fatalf("senza nome: %q, voglio DISPLAY3", g)
	}
	// file vecchio senza nome: conta il numero
	if g := NomeSchermoScelto(Barra{Schermo: 1}, Barra{Schermo: 0}, nomi); g != `\\.\DISPLAY1` {
		t.Fatalf("file vecchio: %q, voglio DISPLAY1", g)
	}
	// lo schermo salvato non c'è più: un numero diverso da quello vecchio si prende
	if g := NomeSchermoScelto(Barra{Schermo: 0}, Barra{Schermo: 2, SchermoNome: `\\.\DISPLAY9`}, nomi); g != `\\.\DISPLAY3` {
		t.Fatalf("schermo staccato: %q, voglio DISPLAY3", g)
	}
	// l'isola (dockBoot) rimanda la barra com'era salvata, dopo SchermoAdesso: cambio del colore
	// dall'isola dopo il cambio del principale → resta DISPLAY3 (ricontrollo3-23)
	isola := prima
	SchermoAdesso(&isola, nomi)
	if isola.Schermo != 0 {
		t.Fatalf("SchermoAdesso: numero %d, voglio 0", isola.Schermo)
	}
	if g := NomeSchermoScelto(isola, prima, nomi); g != `\\.\DISPLAY3` {
		t.Fatalf("cambio colore dall'isola: lo schermo diventa %q (doveva restare DISPLAY3)", g)
	}
	// schermo salvato staccato: il numero resta quello salvato
	staccato := Barra{Schermo: 2, SchermoNome: `\\.\DISPLAY9`}
	SchermoAdesso(&staccato, nomi)
	if staccato.Schermo != 2 {
		t.Fatalf("staccato: numero %d, voglio 2", staccato.Schermo)
	}
	// isola GIÀ APERTA durante il cambio del principale (ricontrollo4-23): il numero calcolato
	// prima del cambio (ordine vecchio) è sbagliato con l'ordine nuovo. Con la sola funzione
	// l'isola salterebbe su DISPLAY2: per questo dockGuardaDavanti, quando cambia la firma degli
	// schermi, rimanda "imp" (dockBoot) all'isola e il numero si rifà con l'ordine di adesso.
	primaDelCambio := []string{`\\.\DISPLAY1`, `\\.\DISPLAY2`, `\\.\DISPLAY3`}
	aperta := prima
	SchermoAdesso(&aperta, primaDelCambio) // dockBoot all'apertura: numero 2
	if g := NomeSchermoScelto(aperta, prima, nomi); g != `\\.\DISPLAY2` {
		t.Fatalf("numero vecchio senza nuovo invio: %q (se non è più DISPLAY2 si può togliere il reinvio)", g)
	}
	aperta = prima
	SchermoAdesso(&aperta, nomi) // il reinvio di dockGuardaDavanti, con l'ordine nuovo
	if g := NomeSchermoScelto(aperta, prima, nomi); g != `\\.\DISPLAY3` {
		t.Fatalf("isola aperta durante il cambio, dopo il reinvio: %q (doveva restare DISPLAY3)", g)
	}
}
