package datiutente

import (
	"strings"
	"testing"

	"tasso/maiuscole"
	"time"
)

// conTempo: Togli deve finire sempre (D1: con "User" girava all'infinito).
func conTempo(t *testing.T, l string, profili, nomi []string) string {
	t.Helper()
	fatto := make(chan string, 1)
	go func() { fatto <- Togli(l, profili, nomi) }()
	select {
	case s := <-fatto:
		return s
	case <-time.After(3 * time.Second):
		t.Fatalf("Togli(%q, %q, %q) non finisce", l, profili, nomi)
		return ""
	}
}

func TestTogliNomiComuni(t *testing.T) {
	// nomi che sono pezzi dei segnaposti %USERNAME% / %USERPROFILE%, o parole comuni
	for _, nome := range []string{"User", "user", "USER", "Name", "name", "Username", "USERPROFILE", "Profile",
		"Pro", "ERN", "%USERNAME%", "Users", "Admin", "Administrator", "Utente", "Mario", "Mario Rossi", "Ⱥⱥⱥ", "İsa", "\u212aarl"} {
		prof := `C:\Users\` + nome
		for _, l := range []string{
			prof + `\Desktop\HWiNFO64.exe`,
			strings.ToLower(prof) + `\Downloads\hwi_812\HWiNFO64.EXE`,
			"errore: " + nome + " non può scrivere in " + prof + `\AppData\Local\Temp`,
			strings.ReplaceAll(prof, `\`, "/") + "/Documents",
			"nessun dato",
			"",
		} {
			got := conTempo(t, l, []string{prof}, []string{nome})
			if len(nome) >= 3 && strings.Contains(strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(got, "%USERNAME%", ""), "%USERPROFILE%", "")), strings.ToLower(nome)) {
				t.Errorf("nome %q rimasto: %q -> %q", nome, l, got)
			}
			if len(got) > len(l)+5*len("%USERPROFILE%") {
				t.Errorf("testo cresciuto troppo: %q -> %q", l, got)
			}
		}
	}
}

func TestTogliCasi(t *testing.T) {
	casi := []struct {
		l       string
		profili []string
		nomi    []string
		voglio  string
	}{
		{`C:\Users\User\Desktop\HWiNFO64.exe`, []string{`C:\Users\User`}, []string{"User"}, `%USERPROFILE%\Desktop\HWiNFO64.exe`},
		{`c:\users\user\desktop`, []string{`C:\Users\User`}, []string{"User"}, `%USERPROFILE%\desktop`},
		{`C:\Users\User\Desktop`, []string{`C:\Users\User\`}, nil, `%USERPROFILE%\Desktop`},
		// nome corto (1-2 lettere): tolto nei percorsi, lasciato nelle parole
		{`C:\Users\Al\Desktop e Alfa`, []string{`C:\Users\Al`}, []string{"Al"}, `%USERPROFILE%\Desktop e Alfa`},
		{`D:\Users\Jo\x`, nil, []string{"Jo"}, `D:\Users\%USERNAME%\x`},
		// un altro utente (Tasso aperto con le credenziali di un amministratore): tolto lo stesso
		{`C:\Users\Giulia\Desktop\HWiNFO64.exe`, []string{`C:\Users\Admin`}, []string{"Admin"}, `C:\Users\%USERNAME%\Desktop\HWiNFO64.exe`},
		{`C:\Users\Giulia Bianchi\Desktop`, nil, nil, `C:\Users\%USERNAME%\Desktop`},
		{`"C:\Users\Giulia\app.exe" --x`, nil, nil, `"C:\Users\%USERNAME%\app.exe" --x`},
		// profilo dell'utente collegato passato in più (B-12)
		{`C:\Users\Giulia\Desktop`, []string{`C:\Users\Admin`, `C:\Users\Giulia`}, []string{"Admin"}, `%USERPROFILE%\Desktop`},
		{`ciao Giulia`, []string{`C:\Users\Admin`, `C:\Users\Giulia`}, []string{"Admin"}, `ciao %USERNAME%`},
		// cartelle comuni non toccate
		{`C:\Users\Public\Desktop`, nil, nil, `C:\Users\Public\Desktop`},
		{`C:\Users\Default\x`, nil, nil, `C:\Users\Default\x`},
		// a capo e caratteri di controllo diventano spazi
		{"a\r\nb\x7f", nil, nil, "a  b "},
		// profilo con lettere che cambiano lunghezza in minuscolo
		{`C:\Users\ȺȺȺ\Desktop`, []string{`C:\Users\ⱥⱥⱥ`}, []string{"ⱥⱥⱥ"}, `%USERPROFILE%\Desktop`},
		// percorso con le barre dritte
		{`C:/Users/Mario/Desktop`, []string{`C:\Users\Mario`}, []string{"Mario"}, `%USERPROFILE%/Desktop`},
		// segnaposti già presenti non vengono ritoccati
		{`%USERNAME% e %USERPROFILE%`, []string{`C:\Users\User`}, []string{"User", "Name", "Profile"}, `%USERNAME% e %USERPROFILE%`},
		{"", []string{`C:\Users\User`}, []string{"User"}, ""},
	}
	for _, c := range casi {
		if got := conTempo(t, c.l, c.profili, c.nomi); got != c.voglio {
			t.Errorf("Togli(%q, %q, %q) = %q; voglio %q", c.l, c.profili, c.nomi, got, c.voglio)
		}
	}
}

func TestTogliNonCambiaElenco(t *testing.T) {
	nomi := []string{"a", "lunghissimo"}
	Togli(`C:\Users\Pippo`, []string{`C:\Users\Pippo`}, nomi)
	if len(nomi) != 2 || nomi[0] != "a" {
		t.Errorf("elenco cambiato: %q", nomi)
	}
}

func FuzzTogli(f *testing.F) {
	f.Add(`C:\Users\User\Desktop`, "User", `C:\Users\User`)
	f.Add("%USERNAME%%USERPROFILE%", "%", "%USERNAME%")
	f.Fuzz(func(t *testing.T, l, nome, prof string) {
		if len(l) > 2000 {
			return
		}
		got := Togli(l, []string{prof}, []string{nome})
		// ogni sostituzione mette al massimo 13 byte al posto di almeno 1: crescita limitata
		if len(got) > 14*len(l)+14 {
			t.Fatalf("cresciuto troppo: %d -> %d", len(l), len(got))
		}
	})
}

// giro 2 (N-12): testo enorme con tanti "\Users\" e nessun "/users/": finisce in fretta e toglie
// tutti i nomi (prima ogni giro rileggeva tutto il resto del testo).
func TestNomiDopoUsersTestoEnorme(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 20000; i++ {
		b.WriteString(`C:\Users\Mario\a.txt C:/USERS/Gina/b.txt C:\Users\Public\c `)
	}
	inizio := time.Now()
	got := nomiDopoUsers(b.String())
	if d := time.Since(inizio); d > 2*time.Second {
		t.Fatalf("troppo lento: %v", d)
	}
	if strings.Contains(got, "Mario") || strings.Contains(got, "Gina") {
		t.Fatal("un nome è rimasto")
	}
	if strings.Count(got, `\Users\Public\`) != 20000 || strings.Count(got, segnoNome) != 40000 {
		t.Fatalf("conti sbagliati: Public %d, nomi %d", strings.Count(got, `\Users\Public\`), strings.Count(got, segnoNome))
	}
	// casi misti: lo stesso risultato della versione semplice
	for _, l := range []string{`/users/a\users\b`, `\Users\x/Users/y\USERS\z`, `C:\Users\`, `\users\\users\k`, `/users//users/`} {
		if g, w := nomiDopoUsers(l), nomiDopoUsersSemplice(l); g != w {
			t.Errorf("%q: %q, atteso %q", l, g, w)
		}
	}
}

// nomiDopoUsersSemplice: la versione di prima (lenta), solo per confronto.
func nomiDopoUsersSemplice(t string) string {
	var b strings.Builder
	for {
		i, f := maiuscole.Indice(t, `\users\`)
		if j, g := maiuscole.Indice(t, "/users/"); j >= 0 && (i < 0 || j < i) {
			i, f = j, g
		}
		if i < 0 {
			b.WriteString(t)
			return b.String()
		}
		b.WriteString(t[:f])
		t = t[f:]
		k := strings.IndexAny(t, `\/"'<>|:*?`)
		if k < 0 {
			k = len(t)
		}
		switch nome := t[:k]; strings.ToLower(strings.TrimSpace(nome)) {
		case "", "public", "default", "default user", "all users":
			b.WriteString(nome)
		default:
			b.WriteString(segnoNome)
		}
		t = t[k:]
	}
}
