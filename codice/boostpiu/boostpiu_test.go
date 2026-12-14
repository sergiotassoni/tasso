package boostpiu

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// Salva e rileggi: quello che il Boost scrive in boost.json torna identico, e un file modificato a
// mano tiene solo valori ammessi.
func TestSalvaRileggi(t *testing.T) {
	s := &Stato{
		Priorita: []Priorita{
			{Pid: 100, Creato: 133000000000000000, Exe: "Gioco.exe", Prima: Normale, Messa: Alta},
			{Pid: 200, Creato: 133000000000000001, Exe: "OneDrive.exe", Prima: Normale, Messa: Inferiore},
		},
		Servizi: []string{"WSearch"},
	}
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var r Stato
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	got := Pulisci(&r)
	if got == nil || len(got.Priorita) != 2 || got.Priorita[0] != s.Priorita[0] || got.Priorita[1] != s.Priorita[1] || len(got.Servizi) != 1 || got.Servizi[0] != "WSearch" {
		t.Fatalf("riletto diverso: %+v", got)
	}
	if got.Alte() != 1 || got.Basse() != 1 {
		t.Errorf("Alte/Basse = %d/%d", got.Alte(), got.Basse())
	}
	// vuoto: niente nel file
	if b, _ := json.Marshal(struct {
		P *Stato `json:"piu,omitempty"`
	}{Pulisci(&Stato{})}); string(b) != "{}" {
		t.Errorf("stato vuoto scritto come %s", b)
	}
}

func TestPulisciValoriStrani(t *testing.T) {
	raw := `{"priorita":[
		{"pid":1,"creato":5,"exe":"a.exe","prima":32,"messa":256},
		{"pid":2,"creato":5,"exe":"b.exe","prima":128,"messa":128},
		{"pid":0,"creato":5,"exe":"c.exe","prima":32,"messa":128},
		{"pid":3,"creato":0,"exe":"d.exe","prima":32,"messa":128},
		{"pid":4,"creato":5,"exe":"C:\\Windows\\e.exe","prima":32,"messa":128},
		{"pid":5,"creato":5,"exe":"f.dll","prima":32,"messa":128},
		{"pid":6,"creato":5,"exe":"ok.exe","prima":32,"messa":16384},
		{"pid":6,"creato":5,"exe":"ok.exe","prima":32,"messa":16384}
	],"servizi":["WSearch","wsearch","SysMain","WinDefend","wuauserv","mpssvc"]}`
	var s Stato
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		t.Fatal(err)
	}
	got := Pulisci(&s)
	if got == nil || len(got.Priorita) != 1 || got.Priorita[0].Exe != "ok.exe" {
		t.Fatalf("priorità tenute: %+v", got)
	}
	if len(got.Servizi) != 1 || got.Servizi[0] != "WSearch" {
		t.Errorf("servizi tenuti: %v (solo WSearch: mai Defender, firewall o Windows Update)", got.Servizi)
	}
	// troppi processi: al massimo MaxPriorita
	var tanti Stato
	for i := 1; i <= 200; i++ {
		tanti.Priorita = append(tanti.Priorita, Priorita{Pid: uint32(i), Creato: 9, Exe: "x.exe", Prima: Normale, Messa: Inferiore})
	}
	if n := len(Pulisci(&tanti).Priorita); n != MaxPriorita {
		t.Errorf("tenuti %d, massimo %d", n, MaxPriorita)
	}
	if Pulisci(nil) != nil || Pulisci(&Stato{Servizi: []string{"SysMain"}}) != nil {
		t.Error("stato senza niente di valido: deve essere nil")
	}
}

// Rimettere: solo lo stesso processo e solo se ha ancora la priorità del Boost.
func TestDaRimettere(t *testing.T) {
	p := Priorita{Pid: 10, Creato: 77, Exe: "g.exe", Prima: Normale, Messa: Alta}
	casi := []struct {
		creato uint64
		classe uint32
		vuole  bool
	}{
		{77, Alta, true},
		{78, Alta, false},       // numero riusato da un altro processo
		{77, Normale, false},    // già rimessa (o rimessa da te)
		{77, Superiore, false},  // l'hai cambiata tu: resta la tua
		{0, Alta, false},        // processo chiuso
		{77, TempoReale, false}, // mai toccare il tempo reale
	}
	for _, c := range casi {
		if got := DaRimettere(p, c.creato, c.classe); got != c.vuole {
			t.Errorf("DaRimettere(creato %d, classe %#x) = %v, volevo %v", c.creato, c.classe, got, c.vuole)
		}
	}
	l, ok := Aggiungi(nil, p)
	if !ok || len(l) != 1 {
		t.Fatal("Aggiungi")
	}
	if _, ok := Aggiungi(l, p); ok {
		t.Error("doppione aggiunto")
	}
	if l = Togli(l, 10, 78); len(l) != 1 {
		t.Error("Togli ha tolto un altro processo")
	}
	if l = Togli(l, 10, 77); len(l) != 0 {
		t.Error("Togli non ha tolto")
	}
}

func TestDaAbbassareEAlzare(t *testing.T) {
	casi := []struct {
		exe    string
		classe uint32
		mia    bool
		gioco  string
		vuole  bool
	}{
		{"OneDrive.exe", Normale, true, "", true},
		{`C:\Program Files\Epic Games\EpicGamesLauncher.exe`, Normale, true, "Fortnite", true},
		{"OneDrive.exe", Inferiore, true, "", false}, // già bassa
		{"OneDrive.exe", Alta, true, "", false},      // scelta da te: resta
		{"OneDrive.exe", Normale, false, "", false},  // un altro utente collegato
		{"Discord.exe", Normale, true, "", false},    // chat vocale: mai
		{"ms-teams.exe", Normale, true, "", false},   // chiamate: mai
		{"steam.exe", Normale, true, "", false},      // Steam Input: mai
		{"spotify.exe", Normale, true, "", false},    // musica: mai
		{"obs64.exe", Normale, true, "", false},      // registrazione: mai
		{"chrome.exe", Normale, true, "", false},     // browser: mai
		{"svchost.exe", Normale, true, "", false},    // Windows: mai
		{"MsMpEng.exe", Normale, true, "", false},    // antivirus: mai
		{"upc.exe", Normale, true, "upc", false},     // è il gioco aperto
	}
	for _, c := range casi {
		if got := DaAbbassare(c.exe, c.classe, c.mia, c.gioco); got != c.vuole {
			t.Errorf("DaAbbassare(%q, %#x, %v, %q) = %v, volevo %v", c.exe, c.classe, c.mia, c.gioco, got, c.vuole)
		}
	}
	for exe := range Sottofondo {
		if exe != strings.ToLower(exe) || !strings.HasSuffix(exe, ".exe") {
			t.Errorf("Sottofondo: nome non in minuscolo o senza .exe: %q", exe)
		}
		for _, mai := range []string{"discord", "teams", "zoom", "skype", "spotify", "obs", "steam.exe", "steamwebhelper", "chrome", "msedge.exe", "firefox", "svchost", "explorer", "dwm", "msmpeng", "audiodg", "csrss", "lsass", "tasso"} {
			if strings.Contains(exe, mai) {
				t.Errorf("Sottofondo contiene %q (%q non va mai abbassato)", exe, mai)
			}
		}
	}
	if DaSvuotare("Fortnite.exe", true, "Fortnite") || !DaSvuotare("OneDrive.exe", true, "Fortnite") || DaSvuotare("OneDrive.exe", false, "") {
		t.Error("DaSvuotare sbagliato")
	}
}

func TestServizi(t *testing.T) {
	if !ServizioDaFermare("WSearch", true, AvvioAutomatico) || !ServizioDaFermare("wsearch", true, AvvioAutomatico) {
		t.Error("WSearch automatico e acceso: si ferma")
	}
	for _, c := range []struct {
		n     string
		on    bool
		avvio uint32
	}{
		{"WSearch", false, AvvioAutomatico}, {"WSearch", true, AvvioManuale}, {"WSearch", true, AvvioDisattivato},
		{"SysMain", true, AvvioAutomatico}, {"wuauserv", true, AvvioAutomatico}, {"WinDefend", true, AvvioAutomatico},
		{"mpssvc", true, AvvioAutomatico}, {"BITS", true, AvvioAutomatico},
	} {
		if ServizioDaFermare(c.n, c.on, c.avvio) {
			t.Errorf("ServizioDaFermare(%s, %v, %d) = true", c.n, c.on, c.avvio)
		}
	}
	if !ServizioDaRiaccendere("WSearch", true, AvvioAutomatico) || ServizioDaRiaccendere("WSearch", false, AvvioAutomatico) ||
		ServizioDaRiaccendere("WSearch", true, AvvioDisattivato) || ServizioDaRiaccendere("SysMain", true, AvvioAutomatico) {
		t.Error("ServizioDaRiaccendere sbagliato")
	}
}

func TestTimerUtile(t *testing.T) {
	if !TimerUtile(18363) || TimerUtile(19041) || TimerUtile(22631) || TimerUtile(0) {
		t.Error("TimerUtile: solo prima di Windows 10 2004")
	}
}

// giro 2 (N-02): un servizio che si sta ancora fermando non si toglie da boost.json: si aspetta e poi
// si riaccende; fermo = si riaccende; acceso, in avvio, disattivato o non ammesso = niente da fare.
func TestAzioneRiaccendi(t *testing.T) {
	casi := []struct {
		nome         string
		stato, avvio uint32
		vuole        AzioneServizio
	}{
		{"WSearch", StatoInArresto, AvvioAutomatico, ServizioAspetta},
		{"WSearch", StatoInArresto, AvvioManuale, ServizioAspetta},
		{"WSearch", StatoFermo, AvvioAutomatico, ServizioAvvia},
		{"wsearch", StatoFermo, AvvioManuale, ServizioAvvia},
		{"WSearch", StatoAcceso, AvvioAutomatico, ServizioFatto},
		{"WSearch", StatoInAvvio, AvvioAutomatico, ServizioFatto},
		{"WSearch", StatoFermo, AvvioDisattivato, ServizioFatto},
		{"WSearch", StatoInArresto, AvvioDisattivato, ServizioFatto},
		{"SysMain", StatoFermo, AvvioAutomatico, ServizioFatto},
		{"", StatoInArresto, AvvioAutomatico, ServizioFatto},
	}
	for _, c := range casi {
		if got := AzioneRiaccendi(c.nome, c.stato, c.avvio); got != c.vuole {
			t.Errorf("AzioneRiaccendi(%q, %d, %d) = %d, atteso %d", c.nome, c.stato, c.avvio, got, c.vuole)
		}
	}
	if AttesaArresto < 10*time.Second || AttesaArresto > 30*time.Second {
		t.Errorf("AttesaArresto = %v: deve stare fra 10 e 30 secondi", AttesaArresto)
	}
}

// giro 2 (N-01, N-09): Test Boost annullato = il Boost torna com'era prima del test.
func TestProvaRimetti(t *testing.T) {
	casi := []struct {
		p               ProvaPrima
		ora             bool
		accendi, spegni bool
	}{
		{ProvaPrima{Mano: true}, false, true, false},   // spento dal test per la misura senza: si riaccende
		{ProvaPrima{Mano: true}, true, false, false},   // annullato dopo l'accensione: resta acceso
		{ProvaPrima{Partita: true}, true, false, true}, // automatico: via il Boost a mano del test, l'automatico riprende
		{ProvaPrima{Partita: true}, false, false, false},
		{ProvaPrima{}, true, false, true},   // era spento: il test l'aveva acceso, si rispegne
		{ProvaPrima{}, false, false, false}, // era spento e lo è ancora
		{ProvaPrima{Mano: true, Partita: true}, false, true, false},
	}
	for _, c := range casi {
		a, s := ProvaRimetti(c.p, c.ora, false, ProvaLibera) // nessuno ha toccato o fermato il test
		if a != c.accendi || s != c.spegni {
			t.Errorf("ProvaRimetti(%+v, %v) = %v, %v; atteso %v, %v", c.p, c.ora, a, s, c.accendi, c.spegni)
		}
	}
}

// giro 2 (N-01, N-02, N-07, N-08): controlli sul codice di Tasso che usa queste regole (gira su Linux:
// il pacchetto principale si prova solo su Windows).
func TestCodiceTestBoostERicerca(t *testing.T) {
	leggi := func(f string) string {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	prova, piu, boost := leggi("../boost_prova.go"), leggi("../boost_piu.go"), leggi("../boost.go")
	// N-01: il test non spegne come "Rimetti com'era" (Boost automatico e scheda video restano)
	if strings.Contains(prova, "boostOff(true)") || !strings.Contains(prova, "boostOffOpt(false, true)") {
		t.Error("boost_prova.go: per la misura senza Boost serve boostOffOpt(false, true), non boostOff(true)")
	}
	// durante il test il Boost automatico salta il gioco, e annullato si rimette com'era (N-09)
	for _, s := range []string{"bSkip = gioco", "bSkip = saltoPrima", "provaRimetti(prima, toccata)", "boostpiu.ProvaRimetti(", "finito = true"} {
		if !strings.Contains(prova, s) {
			t.Errorf("boost_prova.go: manca %q", s)
		}
	}
	// N-02: allo spegnimento un servizio "in arresto" si aspetta, non si toglie da boost.json
	if !strings.Contains(piu, "boostpiu.AzioneRiaccendi(") || !strings.Contains(piu, "boostpiu.AttesaArresto") {
		t.Error("boost_piu.go: boostPiuRipristina deve usare AzioneRiaccendi e AttesaArresto")
	}
	// N-07: il commento dice i tempi veri; N-08: durante un aggiornamento la pagina sa perché
	if strings.Contains(boost, "30 s senza e 30 s con il Boost") {
		t.Error("boost.go: commento con i tempi vecchi del Test Boost")
	}
	if !strings.Contains(boost, `return "updating"`) || !strings.Contains(leggi("../ui/index.html"), `r === 'updating'`) {
		t.Error("goBoostTest durante un aggiornamento deve rispondere \"updating\" e la pagina gestirlo")
	}
}
