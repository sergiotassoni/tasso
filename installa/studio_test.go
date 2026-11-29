package installa

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// 3.3: Tasso Studio nell'installatore unico, come Tasso Zip e Tasso PDF.

func TestStudioComponente(t *testing.T) {
	if ProgrammaDi(Studio) != ProgStudio || CartellaStudio != "Tasso Studio" {
		t.Fatal("Studio: programma o cartella sbagliati")
	}
	if TuttiComponenti[len(TuttiComponenti)-1] != Studio {
		t.Fatalf("Studio deve essere l'ultima casella: %v", TuttiComponenti)
	}
	c, err := Normalizza([]Componente{"Studio", "gaming", "studio"})
	if err != nil || TestoComponenti(c) != "gaming,studio" {
		t.Fatalf("Normalizza: %v %v", c, err)
	}
	// "cattura", il nome di prima (tasso-setup.json e registro dell'installatore di prima), vale come "studio"
	if c, err := Normalizza([]Componente{"cattura", "Zip"}); err != nil || TestoComponenti(c) != "zip,studio" {
		t.Fatalf("Normalizza con il nome di prima: %v %v", c, err)
	}
	if got := TestoComponenti(LeggiComponenti("gaming,cattura,pdf")); got != "gaming,pdf,studio" {
		t.Fatalf("LeggiComponenti con il nome di prima: %s", got)
	}
	// il valore Componenti scritto da un installatore 3.3 (un 3.2 legge solo quello che conosce)
	if got := TestoComponenti(LeggiComponenti("gaming,ufficio,zip,pdf,studio")); got != "gaming,ufficio,zip,pdf,studio" {
		t.Fatalf("LeggiComponenti: %s", got)
	}
	pp := ProgrammiPer([]Componente{Studio, Ufficio})
	if len(pp) != 2 || pp[0] != ProgTasso || pp[1] != ProgStudio {
		t.Fatalf("ProgrammiPer: %v", pp)
	}
	b := filepath.Join("C:", "Programmi", "Tasso")
	if CartellaDi(b, ProgStudio) != filepath.Join(b, "Tasso Studio") {
		t.Fatal("CartellaDi(studio)")
	}
	if NomiCollegamento[ProgStudio] != "Tasso Studio.lnk" {
		t.Fatal("nome del collegamento")
	}
	if cartellaDatiProgramma(ProgStudio) != "Tasso Studio" || tracceDi(ProgStudio) != nil {
		t.Fatal("Studio: la cartella dei dati è Tasso Studio e nel registro non scrive niente")
	}
}

// Solo Studio: file nella sua cartella, collegamento nel menu Start; sul Desktop solo se scelto.
func TestStudioSoloEDesktopFacoltativo(t *testing.T) {
	p := nuovaProva(t, "3.3")
	st, err := p.in.Installa(context.Background(), p.opzioni(Studio))
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(p.base, "Tasso Studio", "TassoStudio.exe")
	if leggi(t, exe) != "studio 3.3" || esiste(filepath.Join(p.base, "Tasso.exe")) || esiste(filepath.Join(p.base, "Tasso PDF")) {
		t.Fatal("file sbagliati")
	}
	if !esiste(filepath.Join(p.base, NomeDisinstalla)) {
		t.Fatal("manca il disinstallatore")
	}
	if len(p.coll) != 1 || !esiste(filepath.Join(p.menu, "Tasso Studio.lnk")) || esiste(filepath.Join(p.desk, "Tasso Studio.lnk")) {
		t.Fatalf("collegamenti senza Desktop: %v", p.coll)
	}
	if v, _ := p.reg.LeggiTesto(HKLM, ChiaveTasso, "Componenti"); v != "studio" {
		t.Fatalf("Componenti = %q", v)
	}
	if _, ok := p.reg.LeggiTesto(HKLM, ChiaveTasso, "Modalita"); ok {
		t.Fatal("Modalita senza Tasso")
	}
	if st.Programmi[ProgStudio].Versione != "3.3" {
		t.Fatalf("versione di Studio in tasso-setup.json: %+v", st.Programmi[ProgStudio])
	}
	// reinstallo con il Desktop: adesso c'è anche lì
	o := p.opzioni(Studio)
	o.Desktop = true
	if _, err := p.in.Installa(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if c := p.coll[filepath.Join(p.desk, "Tasso Studio.lnk")]; c.Destinazione != exe || c.Descrizione != "Tasso Studio" {
		t.Fatalf("collegamento sul Desktop: %+v", c)
	}
}

// Disinstallando Studio va via la sua cartella in %LOCALAPPDATA% (impostazioni e webhook di
// Discord cifrati), tolta con il token dell'utente; foto e clip in Video\Tasso Studio restano.
func TestDisinstallaStudioTieneFotoEClip(t *testing.T) {
	p := nuovaProva(t, "3.3")
	utente := t.TempDir()
	locale := filepath.Join(utente, "AppData", "Local")
	video := filepath.Join(utente, "Videos", "Tasso Studio")
	p.in.CartellaDatiUtente = func() string { return locale }
	var conToken []string
	p.in.TogliCartellaUtente = func(d string) error { conToken = append(conToken, d); return os.RemoveAll(d) }
	o := p.opzioni(Zip, Studio)
	o.Desktop = true
	if _, err := p.in.Installa(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{filepath.Join(locale, "Tasso Studio", "impostazioni.json"), filepath.Join(locale, "Tasso Studio", "destinazioni.dat"),
		filepath.Join(locale, "Tasso Zip", "impostazioni.json"), filepath.Join(video, "Gioco 2026-11-29 21-00-00.mp4"), filepath.Join(video, "Gioco 2026-11-29 21-00-05.png")} {
		os.MkdirAll(filepath.Dir(f), 0o755)
		os.WriteFile(f, []byte("x"), 0o644)
	}
	// nella cartella di Studio un file non dell'installatore: resta, e con lui la cartella
	mio := filepath.Join(p.base, "Tasso Studio", "mio.txt")
	os.WriteFile(mio, []byte("mio"), 0o644)
	r, err := p.in.Disinstalla(p.base, []Componente{Studio})
	if err != nil || r.TuttoTolto {
		t.Fatal(err)
	}
	if esiste(filepath.Join(p.base, "Tasso Studio", "TassoStudio.exe")) || esiste(filepath.Join(p.base, "Tasso Studio", "LEGGIMI.txt")) ||
		esiste(filepath.Join(p.menu, "Tasso Studio.lnk")) || esiste(filepath.Join(p.desk, "Tasso Studio.lnk")) {
		t.Fatal("Studio non tolto del tutto")
	}
	if !esiste(mio) {
		t.Fatal("tolto un file non dell'installatore")
	}
	if esiste(filepath.Join(locale, "Tasso Studio")) {
		t.Fatal("resta la cartella dei dati di Tasso Studio")
	}
	if len(conToken) != 1 || conToken[0] != filepath.Join(locale, "Tasso Studio") {
		t.Fatalf("cartella dei dati non tolta con il token dell'utente: %v", conToken)
	}
	if !esiste(filepath.Join(locale, "Tasso Zip", "impostazioni.json")) || !esiste(filepath.Join(p.base, "Tasso Zip", "TassoZip.exe")) ||
		!esiste(filepath.Join(p.menu, "Tasso Zip.lnk")) {
		t.Fatal("togliendo Studio è andato via qualcosa di Zip")
	}
	for _, f := range []string{"Gioco 2026-11-29 21-00-00.mp4", "Gioco 2026-11-29 21-00-05.png"} {
		if !esiste(filepath.Join(video, f)) {
			t.Fatalf("la disinstallazione ha toccato foto e clip: manca %s", f)
		}
	}
	// via anche l'ultimo: foto e clip restano lo stesso
	if r, err := p.in.Disinstalla(p.base, []Componente{Zip}); err != nil || !r.TuttoTolto {
		t.Fatal("doveva togliere tutto", err)
	}
	if !esiste(filepath.Join(video, "Gioco 2026-11-29 21-00-00.mp4")) {
		t.Fatal("foto e clip tolte con l'ultimo programma")
	}
}

// Aggiornando solo Tasso, TassoStudio.exe aperto non si chiude (la sua cartella è esclusa);
// aggiornando Studio sì.
func TestCriteriChiusuraStudio(t *testing.T) {
	_, e := pacchetto(t, "3.3")
	base := `C:\Program Files\Tasso`
	c := CriteriPer(base, []Componente{Gaming}, nil, e, nil, 0, "")
	escl := strings.Join(c.Escluse, "|")
	if !strings.Contains(escl, "Tasso Studio") || !strings.Contains(escl, "Tasso Zip") || !strings.Contains(escl, "Tasso PDF") {
		t.Fatalf("Escluse: %v", c.Escluse)
	}
	exe := filepath.Join(base, "Tasso Studio", "TassoStudio.exe")
	lista := []Processo{{PID: 10, Padre: 1, Nome: "TassoStudio.exe", Percorso: exe}}
	if len(DaChiudere(lista, c)) != 0 {
		t.Fatal("aggiornando solo Tasso si chiuderebbe Tasso Studio")
	}
	c = CriteriPer(base, []Componente{Studio}, nil, e, nil, 0, "")
	if d := DaChiudere(lista, c); len(d) != 1 || d[0].PID != 10 {
		t.Fatalf("aggiornando Studio il suo exe aperto va chiuso: %v", d)
	}
}

// Cancellazioni al riavvio rimaste da una disinstallazione: reinstallando Studio si annullano
// quelle dei suoi file, reinstallando solo Tasso restano.
func TestCancellazioniPendentiStudio(t *testing.T) {
	base := `C:\Program Files\Tasso`
	voci := []string{`\??\C:\Program Files\Tasso\Tasso Studio\TassoStudio.exe`, ""}
	if _, n := TogliCancellazioniPendenti(voci, base, []Programma{ProgTasso}); n != 0 {
		t.Fatal("reinstallando solo Tasso è stata annullata la cancellazione di un file di Studio")
	}
	if out, n := TogliCancellazioniPendenti(voci, base, []Programma{ProgStudio}); n != 1 || len(out) != 0 {
		t.Fatalf("reinstallando Studio: %v %d", out, n)
	}
}

// La cartella "Tasso Studio" rimasta da sola dopo una disinstallazione è un resto di Tasso.
func TestRestiConCartellaStudio(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(filepath.Join(d, "Tasso Studio"), 0o755)
	voci, _ := os.ReadDir(d)
	if !SoloRestiTasso(voci) {
		t.Fatal("Tasso Studio non riconosciuta come resto")
	}
}

// prepara una cartella come la lasciava l'installatore di prima del cambio di nome: Tasso (Gaming)
// e Zip, più Tasso Cattura 1.0.3 nella cartella "Tasso Cattura", con i collegamenti nel menu Start
// e sul Desktop. Restituisce la cartella dei dati dell'utente (con le impostazioni di Cattura).
func conCatturaVecchio(t *testing.T, p *prova) string {
	t.Helper()
	o := p.opzioni(Gaming, Zip)
	if _, err := p.in.Installa(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	st, err := LeggiStato(p.base)
	if err != nil || st == nil {
		t.Fatal(err)
	}
	dir := filepath.Join(p.base, "Tasso Cattura")
	os.MkdirAll(dir, 0o755)
	var ff []FileElenco
	for n, c := range map[string]string{"TassoCattura.exe": "cattura 1.0.3", "LEGGIMI.txt": "leggi cattura", "LICENSE": "gpl", "LICENZE.txt": "lic"} {
		os.WriteFile(filepath.Join(dir, n), []byte(c), 0o644)
		ff = append(ff, FileElenco{Nome: n, Dim: int64(len(c))})
	}
	st.Programmi[ProgStudioVecchio] = StatoProg{Versione: "1.0.3", Cartella: dir, Avvio: "TassoCattura.exe", File: ff}
	st.Componenti = append(st.Componenti, ComponenteVecchioStudio)
	for _, d := range []string{p.menu, p.desk} {
		l := filepath.Join(d, "Tasso Cattura.lnk")
		os.WriteFile(l, []byte(filepath.Join(dir, "TassoCattura.exe")), 0o644)
		st.Collegamenti = append(st.Collegamenti, StatoCollegamento{Percorso: l, Programma: ProgStudioVecchio})
	}
	b, _ := json.MarshalIndent(st, "", "  ")
	// come lo scriveva l'installatore di prima: "cattura" nei componenti e nei programmi
	if err := os.WriteFile(filepath.Join(p.base, FileStato), b, 0o644); err != nil {
		t.Fatal(err)
	}
	p.reg.ScriviTesto(HKLM, ChiaveTasso, "Componenti", "gaming,zip,cattura")
	utente := t.TempDir()
	locale := filepath.Join(utente, "AppData", "Local")
	os.MkdirAll(filepath.Join(locale, "Tasso Cattura"), 0o755)
	os.WriteFile(filepath.Join(locale, "Tasso Cattura", "impostazioni.json"), []byte(`{"lingua":"it"}`), 0o644)
	os.MkdirAll(filepath.Join(utente, "Videos", "Tasso Cattura"), 0o755)
	os.WriteFile(filepath.Join(utente, "Videos", "Tasso Cattura", "Gioco 2026-11-20 21-00-00.mp4"), []byte("clip"), 0o644)
	p.in.CartellaDatiUtente = func() string { return locale }
	return utente
}

// 1.0.4: aggiornando da un'installazione con Tasso Cattura (anche scegliendo solo Tasso), arriva
// Tasso Studio e il programma vecchio va via con i suoi collegamenti; i file dell'utente restano.
func TestAggiornaDaCatturaVecchio(t *testing.T) {
	p := nuovaProva(t, "3.3")
	utente := conCatturaVecchio(t, p)
	vecchio, err := LeggiStato(p.base)
	if err != nil || !HaStudioVecchio(vecchio) || TestoComponenti(vecchio.Componenti) != "gaming,zip,studio" {
		t.Fatalf("stato di prima letto male: %+v %v", vecchio, err)
	}
	if VersioneDi(vecchio, ProgStudio) != "1.0.3" {
		t.Fatalf("versione installata di Studio: %q", VersioneDi(vecchio, ProgStudio))
	}
	// un file dell'utente nella cartella del programma vecchio: resta, e con lui la cartella
	mio := filepath.Join(p.base, "Tasso Cattura", "mio.txt")
	os.WriteFile(mio, []byte("mio"), 0o644)
	st, err := p.in.Installa(context.Background(), p.opzioni(Gaming))
	if err != nil {
		t.Fatal(err)
	}
	if leggi(t, filepath.Join(p.base, "Tasso Studio", "TassoStudio.exe")) != "studio 3.3" {
		t.Fatal("Tasso Studio non installato")
	}
	for _, f := range []string{"TassoCattura.exe", "LEGGIMI.txt", "LICENSE", "LICENZE.txt"} {
		if esiste(filepath.Join(p.base, "Tasso Cattura", f)) {
			t.Fatalf("resta %s del programma vecchio", f)
		}
	}
	if !esiste(mio) {
		t.Fatal("tolto un file dell'utente dalla cartella vecchia")
	}
	if esiste(filepath.Join(p.menu, "Tasso Cattura.lnk")) || esiste(filepath.Join(p.desk, "Tasso Cattura.lnk")) {
		t.Fatal("restano i collegamenti vecchi")
	}
	// Tasso Cattura era anche sul Desktop: ci va Tasso Studio
	if !esiste(filepath.Join(p.menu, "Tasso Studio.lnk")) || !esiste(filepath.Join(p.desk, "Tasso Studio.lnk")) {
		t.Fatalf("collegamenti di Tasso Studio: %v", p.coll)
	}
	if _, ok := st.Programmi[ProgStudioVecchio]; ok || TestoComponenti(st.Componenti) != "gaming,zip,studio" {
		t.Fatalf("stato nuovo: %+v", st)
	}
	for _, c := range st.Collegamenti {
		if c.Programma == ProgStudioVecchio {
			t.Fatalf("collegamento vecchio ancora nello stato: %+v", c)
		}
	}
	b, _ := os.ReadFile(filepath.Join(p.base, FileStato))
	if strings.Contains(string(b), `"cattura"`) || strings.Contains(string(b), "Tasso Cattura") {
		t.Fatalf("tasso-setup.json parla ancora di Cattura: %s", b)
	}
	if v, _ := p.reg.LeggiTesto(HKLM, ChiaveTasso, "Componenti"); v != "gaming,zip,studio" {
		t.Fatalf("Componenti = %q", v)
	}
	// impostazioni, foto e clip dell'utente: mai toccate dall'installatore
	if !esiste(filepath.Join(utente, "AppData", "Local", "Tasso Cattura", "impostazioni.json")) ||
		!esiste(filepath.Join(utente, "Videos", "Tasso Cattura", "Gioco 2026-11-20 21-00-00.mp4")) {
		t.Fatal("l'installatore ha toccato i file dell'utente")
	}
	// senza file dell'utente la cartella vecchia sparisce (seconda prova da capo)
	p2 := nuovaProva(t, "3.3")
	conCatturaVecchio(t, p2)
	if _, err := p2.in.Installa(context.Background(), p2.opzioni(Studio)); err != nil {
		t.Fatal(err)
	}
	if esiste(filepath.Join(p2.base, "Tasso Cattura")) {
		t.Fatal("la cartella vuota di Tasso Cattura doveva sparire")
	}
}

// L'aggiornamento silenzioso (da Tasso) con Tasso Cattura installato porta Tasso Studio; con un
// installatore senza Studio non cambia niente per Cattura.
func TestPreparaAggiornamentoDaCattura(t *testing.T) {
	p := nuovaProva(t, "3.3")
	conCatturaVecchio(t, p)
	st, _ := LeggiStato(p.base)
	_, e := pacchetto(t, "3.3")
	piano, err := PreparaAggiornamento(st, e, "3.3", p.menu, p.desk)
	if err != nil {
		t.Fatal(err)
	}
	trovato := false
	for _, v := range piano.Programmi {
		if v.Programma == ProgStudio {
			trovato = v.Installata == "1.0.3" && v.Nuova == "3.3"
		}
	}
	if !trovato || TestoComponenti(piano.Opzioni.Componenti) != "studio" {
		t.Fatalf("piano: %+v", piano)
	}
	// ConStudioSeVecchio: Studio si aggiunge solo se c'è il programma vecchio e Studio è dentro
	if got := TestoComponenti(ConStudioSeVecchio(st, e, []Componente{Gaming})); got != "gaming,studio" {
		t.Fatalf("ConStudioSeVecchio: %s", got)
	}
	if got := TestoComponenti(ConStudioSeVecchio(nil, e, []Componente{Gaming})); got != "gaming" {
		t.Fatalf("ConStudioSeVecchio senza Cattura: %s", got)
	}
	// TassoCattura.exe aperto si chiude anche aggiornando solo Tasso (arriva Studio al suo posto)
	exe := filepath.Join(p.base, "Tasso Cattura", "TassoCattura.exe")
	c := CriteriPer(p.base, []Componente{Gaming}, st, e, nil, 0, "")
	if d := DaChiudere([]Processo{{PID: 7, Padre: 1, Nome: "TassoCattura.exe", Percorso: exe}}, c); len(d) != 1 {
		t.Fatalf("TassoCattura.exe aperto non si chiude: %+v", c)
	}
}

// Disinstallando Studio con ancora Tasso Cattura (mai aggiornato): via il programma vecchio, i suoi
// collegamenti e le cartelle dei dati con i due nomi; foto e clip restano.
func TestDisinstallaStudioConCatturaVecchio(t *testing.T) {
	p := nuovaProva(t, "3.3")
	utente := conCatturaVecchio(t, p)
	locale := filepath.Join(utente, "AppData", "Local")
	os.MkdirAll(filepath.Join(locale, "Tasso Studio"), 0o755)
	r, err := p.in.Disinstalla(p.base, []Componente{Studio})
	if err != nil || r.TuttoTolto {
		t.Fatal(err)
	}
	if esiste(filepath.Join(p.base, "Tasso Cattura")) || esiste(filepath.Join(p.menu, "Tasso Cattura.lnk")) || esiste(filepath.Join(p.desk, "Tasso Cattura.lnk")) {
		t.Fatal("Tasso Cattura non tolto")
	}
	if esiste(filepath.Join(locale, "Tasso Cattura")) || esiste(filepath.Join(locale, "Tasso Studio")) {
		t.Fatal("restano le cartelle dei dati")
	}
	if !esiste(filepath.Join(utente, "Videos", "Tasso Cattura", "Gioco 2026-11-20 21-00-00.mp4")) {
		t.Fatal("tolte foto e clip")
	}
	st, _ := LeggiStato(p.base)
	if HaStudioVecchio(st) || TestoComponenti(st.Componenti) != "gaming,zip" || !esiste(filepath.Join(p.base, "Tasso.exe")) {
		t.Fatalf("stato dopo: %+v", st)
	}
	if altraCartellaDati(ProgStudio) != "Tasso Cattura" || altraCartellaDati(ProgStudioVecchio) != "Tasso Studio" || altraCartellaDati(ProgZip) != "" {
		t.Fatal("altraCartellaDati")
	}
}

// La riga del manifesto è "studio" (Tasso accetta anche la vecchia "cattura").
func TestManifestoStudio(t *testing.T) {
	_, e := pacchetto(t, "3.3")
	m, err := Manifesto(strings.Repeat("a", 64), e)
	if err != nil || !strings.Contains(m, "\nstudio 3.3\n") || strings.Contains(m, "cattura") {
		t.Fatalf("%q %v", m, err)
	}
}

// Nell'elenco dentro l'installatore l'ID è "studio": "cattura" non è un programma da installare.
func TestElencoSoloStudio(t *testing.T) {
	m, _ := pacchetto(t, "3.3")
	b := strings.Replace(string(m[NomeElenco].Data), `"id":"studio"`, `"id":"cattura"`, 1)
	m[NomeElenco] = &fstest.MapFile{Data: []byte(b)}
	if _, err := LeggiElenco(m); err == nil {
		t.Fatal("elenco con \"cattura\" accettato")
	}
}
