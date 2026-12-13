package tempcpu

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

var basiPF = []string{`C:\Program Files`, `C:\Program Files (x86)`}

func TestCatenaDaControllare(t *testing.T) {
	got := CatenaDaControllare(`C:\Program Files\Tasso\strumenti\HWiNFO\HWiNFO64.exe`, basiPF)
	want := []string{
		`C:\Program Files\Tasso\strumenti\HWiNFO\HWiNFO64.exe`,
		`C:\Program Files\Tasso\strumenti\HWiNFO`,
		`C:\Program Files\Tasso\strumenti`,
		`C:\Program Files\Tasso`,
		`C:\Program Files`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("catena %q\nvolevo %q", got, want)
	}
	// maiuscole/minuscole e barre diverse: stesso posto
	if c := CatenaDaControllare(`c:/program files (x86)/HWiNFO64/HWiNFO64.EXE`, basiPF); len(c) != 3 {
		t.Fatalf("x86: %q", c)
	}
}

func TestCatenaFuoriDaProgrammi(t *testing.T) {
	for _, p := range []string{
		`C:\Users\Administrator\Desktop\HWiNFO64.exe`, // copia portatile sul Desktop
		`C:\Program FilesX\HWiNFO\HWiNFO64.exe`,       // nome che comincia uguale
		`C:\Program Files\HWiNFO64.exe`,               // direttamente in Programmi: no
		`C:\Program Files\..\Users\x\HWiNFO64.exe`,    // ".." per uscire
		`C:\Program Files\.\HWiNFO\HWiNFO64.exe`,
		`\\?\C:\Program Files\HWiNFO\HWiNFO64.exe`,
		`\\server\c$\Program Files\HWiNFO\HWiNFO64.exe`,
		`C:\Program Files\HWiNFO\HWiNFO64.exe:flusso`,
		`C:\Program Files\HWiNFO.\HWiNFO64.exe`,
		`C:\Program Files\HWiNFO \HWiNFO64.exe`,
		`C:\Program Files\\HWiNFO\HWiNFO64.exe`,
		`D:\Program Files\HWiNFO\HWiNFO64.exe`, // un altro disco
		`Program Files\HWiNFO\HWiNFO64.exe`,
		"C:\\Program Files\\HWiNFO\\HWiNFO64.exe\"",
		"",
	} {
		if c := CatenaDaControllare(p, basiPF); c != nil {
			t.Errorf("%q: catena %q, volevo nil", p, c)
		}
	}
}

func TestComeAvviare(t *testing.T) {
	pf := `C:\Program Files\HWiNFO64\HWiNFO64.exe`
	tutto := func(string) bool { return true }
	cartellaAperta := func(p string) bool { return !strings.EqualFold(p, `C:\Program Files\HWiNFO64`) } // Users può scriverci
	casi := []struct {
		nome    string
		exe     string
		admin   bool
		protett func(string) bool
		want    string
	}{
		{"Programmi protetto, Tasso amministratore", pf, true, tutto, AvvioDiretto},
		{"Tasso senza permessi", pf, false, tutto, AvvioUtente},
		{"cartella scrivibile dagli utenti", pf, true, cartellaAperta, AvvioUtente},
		{"Programmi stesso scrivibile", pf, true, func(p string) bool { return p != `C:\Program Files` }, AvvioUtente},
		{"exe scrivibile", pf, true, func(p string) bool { return p != pf }, AvvioUtente},
		{"copia portatile sul Desktop", `C:\Users\Sergio\Desktop\HWiNFO64.exe`, true, tutto, AvvioUtente},
		{"permessi non letti", pf, true, nil, AvvioUtente},
	}
	for _, c := range casi {
		if got := ComeAvviare(c.exe, basiPF, c.admin, c.protett); got != c.want {
			t.Errorf("%s: %q, volevo %q", c.nome, got, c.want)
		}
	}
	// ogni pezzo della catena viene controllato
	visti := map[string]bool{}
	ComeAvviare(pf, basiPF, true, func(p string) bool { visti[p] = true; return true })
	if len(visti) != 3 {
		t.Errorf("controllati %v, volevo exe, cartella e Programmi", visti)
	}
}

// copiaFinta (giro 5, G5-04): finge anche il file bloccato. Finché la firma della copia non è chiusa
// davvero, il file non si toglie e non si sposta (come su Windows con FILE_SHARE_READ soltanto).
type copiaFinta struct {
	ordine                                    []string
	firmaSrc, cartella, copia, firmaC, permes error
	metti, togli                              error
	bloccata                                  bool // la copia nuova è aperta dalla firma
	vecchia                                   bool // c'era già una copia sistemata (aggiornamento)
	nuovaAlPosto                              bool
}

func (c *copiaFinta) passi() PassiCopia {
	segna := func(s string) { c.ordine = append(c.ordine, s) }
	return PassiCopia{
		FirmaSorgente: func() (func(), error) {
			segna("firma originale")
			if c.firmaSrc != nil {
				return nil, c.firmaSrc
			}
			return func() { segna("libera firma originale") }, nil
		},
		PreparaCartella: func() error { segna("cartella"); return c.cartella },
		Copia:           func() error { segna("copia"); return c.copia },
		FirmaCopia: func() (func(), error) {
			segna("firma copia")
			if c.firmaC != nil {
				return nil, c.firmaC
			}
			c.bloccata = true
			return func() { segna("chiudi firma copia"); c.bloccata = false }, nil
		},
		PermessiCopia: func() error { segna("permessi"); return c.permes },
		Metti: func() error {
			segna("metti")
			if c.bloccata {
				return errors.New("file aperto")
			}
			if c.metti != nil {
				return c.metti
			}
			c.nuovaAlPosto, c.vecchia = true, false
			return nil
		},
		TogliCopia: func() error {
			segna("togli")
			if c.bloccata {
				return errors.New("file aperto senza condivisione per la cancellazione")
			}
			return c.togli
		},
	}
}

func TestCopiaVerificataBuona(t *testing.T) {
	c := &copiaFinta{}
	if err := CopiaVerificata(c.passi()); err != nil {
		t.Fatal(err)
	}
	want := []string{"firma originale", "cartella", "copia", "firma copia", "permessi", "chiudi firma copia", "metti", "libera firma originale"}
	if !reflect.DeepEqual(c.ordine, want) {
		t.Fatalf("ordine %q\nvolevo %q", c.ordine, want)
	}
	if !c.nuovaAlPosto {
		t.Fatal("la copia nuova non è al suo posto")
	}
}

func TestCopiaVerificataFirmaCopiaSbagliata(t *testing.T) {
	c := &copiaFinta{firmaC: errors.New("cambiata durante la copia"), vecchia: true}
	if err := CopiaVerificata(c.passi()); !errors.Is(err, ErrFirmaCopia) {
		t.Fatalf("errore %v, volevo ErrFirmaCopia", err)
	}
	if !contieneStr(c.ordine, "togli") {
		t.Fatalf("la copia con la firma sbagliata è rimasta: %q", c.ordine)
	}
	if contieneStr(c.ordine, "permessi") || contieneStr(c.ordine, "metti") {
		t.Fatal("dopo la firma sbagliata ha continuato")
	}
	if !c.vecchia {
		t.Fatal("G5-05: la copia vecchia deve restare se la nuova non va bene")
	}
}

// G5-04: permessi sbagliati → il file della firma si chiude DAVVERO prima di togliere la copia
func TestCopiaVerificataPermessiSbagliati(t *testing.T) {
	c := &copiaFinta{permes: errors.New("Users può scrivere"), vecchia: true}
	err := CopiaVerificata(c.passi())
	if !errors.Is(err, ErrFirmaCopia) || !contieneStr(c.ordine, "togli") {
		t.Fatalf("errore %v, ordine %q", err, c.ordine)
	}
	if contieneStr(c.ordine, "metti") || !c.vecchia {
		t.Fatalf("G5-05: con i permessi sbagliati la copia nuova non va al posto della vecchia: %q", c.ordine)
	}
	if i, j := indice(c.ordine, "chiudi firma copia"), indice(c.ordine, "togli"); i < 0 || i > j {
		t.Fatalf("G5-04: il file va chiuso prima di toglierlo: %q", c.ordine)
	}
}

// G5-04: se la copia non si toglie, l'errore lo dice (niente "tutto è rimasto com'era")
func TestCopiaVerificataCopiaRimasta(t *testing.T) {
	for _, c := range []*copiaFinta{
		{permes: errors.New("permessi"), togli: errors.New("in uso")},
		{firmaC: errors.New("firma"), togli: errors.New("in uso")},
		{copia: errors.New("disco pieno"), togli: errors.New("in uso")},
		{metti: errors.New("in uso"), togli: errors.New("in uso")},
	} {
		if err := CopiaVerificata(c.passi()); !errors.Is(err, ErrCopiaRimasta) {
			t.Errorf("errore %v, volevo ErrCopiaRimasta (ordine %q)", err, c.ordine)
		}
	}
}

func TestCopiaVerificataMettiNonRiuscito(t *testing.T) {
	c := &copiaFinta{metti: errors.New("HWiNFO gira dalla copia"), vecchia: true}
	if err := CopiaVerificata(c.passi()); !errors.Is(err, ErrMetti) || !contieneStr(c.ordine, "togli") || !c.vecchia {
		t.Fatalf("errore %v, ordine %q", err, c.ordine)
	}
}

func TestCopiaVerificataFirmaOriginaleSbagliata(t *testing.T) {
	c := &copiaFinta{firmaSrc: errors.New("firma di un altro")}
	if err := CopiaVerificata(c.passi()); !errors.Is(err, ErrFirmaSorgente) {
		t.Fatalf("errore %v", err)
	}
	if len(c.ordine) != 1 {
		t.Fatalf("senza firma valida non deve scrivere niente: %q", c.ordine)
	}
}

func TestCopiaVerificataCartellaNonPronta(t *testing.T) {
	c := &copiaFinta{cartella: errors.New("permessi")}
	if err := CopiaVerificata(c.passi()); !errors.Is(err, ErrCartella) || contieneStr(c.ordine, "copia") {
		t.Fatalf("errore %v, ordine %q", err, c.ordine)
	}
	c = &copiaFinta{copia: errors.New("disco pieno")}
	if err := CopiaVerificata(c.passi()); !errors.Is(err, ErrCopia) || !contieneStr(c.ordine, "togli") {
		t.Fatalf("errore %v, ordine %q", err, c.ordine)
	}
}

func indice(l []string, s string) int {
	for i, x := range l {
		if x == s {
			return i
		}
	}
	return -1
}

// G5-05
func TestPiuNuovaEAggiornaCopia(t *testing.T) {
	v := func(a, b, c, d uint16) Versione { return Versione{a, b, c, d} }
	casi := []struct {
		a, b Versione
		vuoi bool
	}{
		{v(8, 16, 0, 5600), v(8, 14, 0, 5500), true},
		{v(8, 14, 0, 5500), v(8, 16, 0, 5600), false},
		{v(8, 16, 0, 5600), v(8, 16, 0, 5600), false},
		{v(8, 16, 0, 5601), v(8, 16, 0, 5600), true},
		{v(10, 0, 0, 0), v(9, 99, 0, 0), true},
		{Versione{}, v(1, 0, 0, 0), false},
		{v(1, 0, 0, 0), Versione{}, true},
	}
	for _, c := range casi {
		if PiuNuova(c.a, c.b) != c.vuoi {
			t.Errorf("PiuNuova(%v, %v) != %v", c.a, c.b, c.vuoi)
		}
	}
	nuova, vecchia := v(8, 16, 0, 0), v(8, 14, 0, 0)
	if m, d := AggiornaCopia(true, vecchia, nuova, true, true, false); !m || !d {
		t.Error("più nuova, firmata, HWiNFO chiuso: pulsante e aggiornamento da solo")
	}
	if m, d := AggiornaCopia(true, vecchia, nuova, true, true, true); !m || d {
		t.Error("HWiNFO acceso: solo il pulsante")
	}
	for _, c := range []struct{ copia, firma, admin bool }{{false, true, true}, {true, false, true}, {true, true, false}} {
		if m, d := AggiornaCopia(c.copia, vecchia, nuova, c.firma, c.admin, false); m || d {
			t.Errorf("%+v: niente aggiornamento", c)
		}
	}
	if m, _ := AggiornaCopia(true, nuova, vecchia, true, true, false); m {
		t.Error("più vecchia: niente aggiornamento")
	}
	if m, _ := AggiornaCopia(true, nuova, nuova, true, true, false); m {
		t.Error("uguale: niente aggiornamento")
	}
}

// G5-06
func TestDaRiaprireUsaLaCopia(t *testing.T) {
	desk, copia := `C:\Users\Sergio\Desktop\HWiNFO64.exe`, `C:\Program Files\Tasso\strumenti\HWiNFO\HWiNFO64.exe`
	if DaRiaprire(desk, copia, true) != copia {
		t.Error("con la copia sistemata si riapre SEMPRE la copia")
	}
	if DaRiaprire(desk, copia, false) != desk {
		t.Error("copia non apribile senza richiesta: quello di prima")
	}
	if DaRiaprire(desk, "", true) != desk || DaRiaprire("", copia, true) != copia {
		t.Error("casi vuoti")
	}
}

// ⚪-6
func TestChiaviPer(t *testing.T) {
	ha := func(cc [][2]string, k string) bool {
		for _, c := range cc {
			if c[0] == k {
				return true
			}
		}
		return false
	}
	if ha(ChiaviPer(false), "MinimalizeSensors") || ha(ChiaviPer(false), "MinimalizeMainWnd") {
		t.Error("l'INI dell'utente non deve ricevere l'apertura a icona")
	}
	if !ha(ChiaviPer(true), "MinimalizeSensors") || !ha(ChiaviPer(true), "SensorsSM") || !ha(ChiaviPer(false), "SensorsSM") {
		t.Error("chiavi della copia di Tasso")
	}
}

// ⚪-4
func TestStessoFileEDentro(t *testing.T) {
	copia := `C:\Program Files\Tasso\strumenti\HWiNFO\HWiNFO64.exe`
	if !StessoFile(copia, `c:\program files\tasso\STRUMENTI\hwinfo\hwinfo64.EXE`) {
		t.Error("maiuscole")
	}
	for _, b := range []string{`C:\Users\S\Desktop\HWiNFO64.exe`, `C:\Program Files\Tasso\strumenti\HWiNFO\..\HWiNFO\HWiNFO64.exe`, `\\?\C:\Program Files\Tasso\strumenti\HWiNFO\HWiNFO64.exe`, ""} {
		if StessoFile(copia, b) {
			t.Errorf("%q non è la copia", b)
		}
	}
	dir := `C:\Program Files\Tasso\strumenti\HWiNFO`
	if !DentroCartella(copia, dir) || DentroCartella(dir, dir) || DentroCartella(`C:\Program Files\Tasso\strumenti\HWiNFOx\HWiNFO64.exe`, dir) || DentroCartella(`C:\Users\S\Desktop\HWiNFO64.exe`, dir) {
		t.Error("DentroCartella")
	}
}

func contieneStr(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}
