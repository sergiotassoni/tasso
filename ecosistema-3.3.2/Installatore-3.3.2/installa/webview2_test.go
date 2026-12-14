package installa

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestPostiWebView2(t *testing.T) {
	p := PostiWebView2(`C:\ProgramData\TassoSetup`, true)
	if len(p) != 2 || !p[0].Protetta || p[0].Base != `C:\ProgramData\TassoSetup` || p[0].Prefisso != PrefissoDatiWebView2 {
		t.Fatalf("primo posto sbagliato: %+v", p)
	}
	if p[1].Protetta || p[1].Base != "" || p[1].Prefisso != "TassoSetup-WebView2-" {
		t.Fatalf("riserva in %%TEMP%% sbagliata (deve essere come a novembre): %+v", p[1])
	}
	// aggiornamento con barra: un solo tentativo (poi si aggiorna senza finestra)
	if p := PostiWebView2(`C:\ProgramData\TassoSetup`, false); len(p) != 1 || !p[0].Protetta {
		t.Fatalf("senza riserva: %+v", p)
	}
	// senza cartella protetta: solo %TEMP%, come prima
	for _, r := range []bool{true, false} {
		if p := PostiWebView2("", r); len(p) != 1 || p[0].Protetta || p[0].Base != "" {
			t.Fatalf("senza cartella di lavoro (riserva %v): %+v", r, p)
		}
	}
}

type finta struct{ dati string }

func TestProvaWebView2(t *testing.T) {
	posti := PostiWebView2("LAV", true)
	var righe []string
	diario := func(f string, a ...any) { righe = append(righe, fmt.Sprintf(f, a...)) }
	crea := func(p PostoWebView2) (string, error) {
		if p.Protetta {
			return "LAV/WebView2-1", nil
		}
		return "TEMP/TassoSetup-WebView2-2", nil
	}

	// 1. il primo tentativo riesce: niente %TEMP%
	var aperti []string
	f, usata, create, err := ProvaWebView2(posti, crea, func(d string) (*finta, error) {
		aperti = append(aperti, d)
		return &finta{d}, nil
	}, diario)
	if err != nil || f == nil || usata != "LAV/WebView2-1" || len(create) != 1 || len(aperti) != 1 {
		t.Fatalf("primo riuscito: %v %v %q %v %v", f, err, usata, create, aperti)
	}

	// 2. il primo non risponde (scadenza): si riprova UNA volta in %TEMP%
	aperti, righe = nil, nil
	f, usata, create, err = ProvaWebView2(posti, crea, func(d string) (*finta, error) {
		aperti = append(aperti, d)
		if strings.HasPrefix(d, "LAV") {
			return nil, errors.New("WebView2 non ha risposto entro 25s")
		}
		return &finta{d}, nil
	}, diario)
	if err != nil || f == nil || f.dati != "TEMP/TassoSetup-WebView2-2" || usata != f.dati {
		t.Fatalf("riserva: %v %v %q", f, err, usata)
	}
	if len(aperti) != 2 || len(create) != 2 {
		t.Fatalf("tentativi %v, cartelle %v: attesi 2 e 2 (tutte e due da togliere all'uscita)", aperti, create)
	}
	tutto := strings.Join(righe, "\n")
	for _, s := range []string{"tentativo 1 di 2: cartella dei dati LAV/WebView2-1", "tentativo 1 non riuscito", "25s",
		"tentativo 2 di 2: cartella dei dati TEMP/", "tentativo 2 riuscito"} {
		if !strings.Contains(tutto, s) {
			t.Errorf("il diario non dice %q:\n%s", s, tutto)
		}
	}

	// 3. non va nessuno dei due: errore (poi il messaggio e l'uscita), mai più di 2 tentativi
	aperti, righe = nil, nil
	f, usata, create, err = ProvaWebView2(posti, crea, func(d string) (*finta, error) {
		aperti = append(aperti, d)
		return nil, errors.New("Edge ha mostrato un errore")
	}, diario)
	if err == nil || f != nil || usata != "" || len(aperti) != 2 || len(create) != 2 {
		t.Fatalf("nessuno riuscito: %v %v %q %v %v", f, err, usata, aperti, create)
	}
	if !strings.Contains(err.Error(), "tentativo 2") {
		t.Errorf("l'errore deve dire l'ultimo tentativo: %v", err)
	}

	// 4. la cartella protetta non si prepara (permessi non dati): subito %TEMP%, senza aspettare
	aperti, righe = nil, nil
	f, usata, create, err = ProvaWebView2(posti, func(p PostoWebView2) (string, error) {
		if p.Protetta {
			return "", errors.New("permessi non dati")
		}
		return "TEMP/x", nil
	}, func(d string) (*finta, error) {
		aperti = append(aperti, d)
		return &finta{d}, nil
	}, diario)
	if err != nil || usata != "TEMP/x" || len(aperti) != 1 || len(create) != 1 {
		t.Fatalf("cartella protetta non preparata: %v %q %v %v", err, usata, aperti, create)
	}
	if !strings.Contains(strings.Join(righe, "\n"), "permessi non dati") {
		t.Errorf("il diario deve dire perché: %q", righe)
	}

	// 5. niente posti
	if _, _, _, err := ProvaWebView2(nil, crea, func(string) (*finta, error) { return &finta{}, nil }, diario); err == nil {
		t.Fatal("senza posti deve dare errore")
	}
}

func TestSDDLDatiWebView2(t *testing.T) {
	sid := "S-1-5-21-1004336348-1177238915-682003330-1001"
	s, err := SDDLDatiWebView2(sid)
	if err != nil {
		t.Fatal(err)
	}
	want := "O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1301bf;;;" + sid + ")"
	if s != want {
		t.Fatalf("SDDL %q, atteso %q", s, want)
	}
	if !strings.HasPrefix(s, "O:BAD:P") {
		t.Fatal("deve essere protetta (P) e degli Amministratori")
	}
	// mai modifica a gruppi: Utenti, Everyone, Utenti autenticati, SYSTEM, sigle SDDL, vuoto
	for _, no := range []string{"", "BU", "WD", "AU", "S-1-5-32-545", "S-1-1-0", "S-1-5-11", "S-1-5-18",
		"S-1-5-21-1-2-3", sid + ")(A;OICI;FA;;;WD", "S-1-5-21-1004336348-1177238915-682003330-1001-1-2"} {
		if _, err := SDDLDatiWebView2(no); err == nil {
			t.Errorf("SID %q accettato", no)
		}
	}
	// account di Microsoft Entra (Azure AD)
	if !SIDPersona("S-1-12-1-1234567890-1234567890-1234567890-1234567890") {
		t.Error("account Entra non accettato")
	}
}

func TestScegliSIDWebView2(t *testing.T) {
	a := "S-1-5-21-1-2-3-1001"
	b := "S-1-5-21-1-2-3-500"
	if g := ScegliSIDWebView2(a, b); g != a {
		t.Errorf("deve vincere l'utente della sessione: %q", g)
	}
	if g := ScegliSIDWebView2("", b); g != b {
		t.Errorf("senza Esplora file: chi fa girare l'installatore, %q", g)
	}
	if g := ScegliSIDWebView2("S-1-5-32-545", b); g != b {
		t.Errorf("un gruppo non vale: %q", g)
	}
	if g := ScegliSIDWebView2("", "S-1-5-18"); g != "" {
		t.Errorf("SYSTEM non è una persona: %q", g)
	}
}

func TestErroreEdge(t *testing.T) {
	inizio := time.Date(2026, 12, 13, 20, 0, 0, 0, time.UTC).UnixNano()
	dopo, prima := inizio+int64(time.Second), inizio-int64(time.Second)
	exe := `C:\Program Files (x86)\Microsoft\EdgeWebView\Application\131.0.2903.86\msedgewebview2.exe`
	if !ErroreEdge(exe, "#32770", dopo, inizio) {
		t.Error("il messaggio d'errore di Edge del tentativo non riconosciuto")
	}
	if !ErroreEdge(`C:\X\MSEDGEWEBVIEW2.EXE`, "#32770", inizio, inizio) {
		t.Error("maiuscole e stesso istante")
	}
	casi := []struct {
		exe, classe string
		nato        int64
	}{
		{exe, "#32770", prima},                      // WebView2 di un altro programma, già aperta
		{exe, "#32770", 0},                          // ora di avvio non letta
		{exe, "Chrome_WidgetWin_1", dopo},           // una finestra normale di WebView2
		{`C:\Windows\explorer.exe`, "#32770", dopo}, // un altro programma
		{`C:\x\msedge.exe`, "#32770", dopo},         // Edge browser, non WebView2
	}
	for _, c := range casi {
		if ErroreEdge(c.exe, c.classe, c.nato, inizio) {
			t.Errorf("non va toccata: %+v", c)
		}
	}
}
