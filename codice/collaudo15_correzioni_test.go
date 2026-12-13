package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"
)

// Giro 15 (G15-01): i valori di com'era di "L'audio gracchia" (AudioUSB) e delle regolazioni per giocare
// (GamingPrev) vanno nel file per le copie di sicurezza prima che "Togli Tasso" li cancelli, e
// valoriDiPrimaRimasti dice cosa non è tornato. Prova con una chiave di prova al posto di quella vera.
func TestG15SalvaNonRimesseAudioEGiochi(t *testing.T) {
	if !strings.Contains(strings.Join(chiaviValoriDiPrima, "|"), usbAudioKey) {
		t.Fatal("chiaviValoriDiPrima senza AudioUSB")
	}
	const prova = `Software\Tasso\ProvaG15AudioUSB`
	k, _, err := registry.CreateKey(registry.CURRENT_USER, prova, registry.SET_VALUE)
	if err != nil {
		t.Skip("registro non scrivibile:", err)
	}
	_ = k.SetDWordValue("381b4222-f694-41f0-9685-ff5bb260df2e", 1)
	k.Close()
	defer registry.DeleteKey(registry.CURRENT_USER, prova)
	vecchie := chiaviValoriDiPrima
	chiaviValoriDiPrima = []string{prova}
	defer func() { chiaviValoriDiPrima = vecchie }()

	app, _ := preparaApp(t)
	impostazioniPulite(t)
	if ciSonoValoriDiPrima() != true {
		t.Fatal("ciSonoValoriDiPrima non vede AudioUSB")
	}
	settings.GamingCmds = map[string]bool{"mmcss": true, "nagle": false}
	settings.GamingPrev = map[string][]regPrev{
		"mmcss": {{HKLM: true, Path: `SOFTWARE\Prova`, Name: "SystemResponsiveness", Kind: "dword", D: 20}},
		"nagle": {{Path: `Software\Prova`, Name: "Spento", Kind: "none"}}, // spenta: non conta
	}
	g := gamingPrevAccese()
	if len(g) != 1 || len(g["mmcss"]) != 1 {
		t.Fatalf("gamingPrevAccese = %v", g)
	}
	if !salvaNonRimesse([]string{msgGiocoRimasto}) {
		t.Fatal("file non scritto")
	}
	l, _ := filepath.Glob(filepath.Join(app, "impostazioni-non-rimesse", "impostazioni-di-prima_*.json"))
	if len(l) != 1 {
		t.Fatalf("%v", l)
	}
	b, _ := os.ReadFile(l[0])
	for _, c := range []string{"ProvaG15AudioUSB", "381b4222", "gamingPrev", "SystemResponsiveness", msgGiocoRimasto} {
		if !strings.Contains(string(b), c) {
			t.Fatalf("manca %q: %s", c, b)
		}
	}
	if strings.Contains(string(b), "Spento") {
		t.Fatalf("una regolazione spenta non va nel file: %s", b)
	}
	// senza nessuna regolazione accesa non c'è niente dei giochi da dire
	settings.GamingCmds = map[string]bool{"mmcss": false}
	if len(gamingPrevAccese()) != 0 {
		t.Fatal("regolazione spenta contata come rimasta")
	}
}

// "Rimetti tutto com'era": una regolazione per giocare ancora accesa o il Boost che chiede di premere di
// nuovo contano come "non tornato" (niente "Fatto" e Tasso non si spegne con "e metti in pausa").
func TestG15RestoQualcosaDaRimettere(t *testing.T) {
	impostazioniPulite(t)
	settings.GamingCmds = map[string]bool{"mmcss": true}
	settings.GamingPrev = map[string][]regPrev{"mmcss": {{HKLM: true, Path: `SOFTWARE\Prova`, Name: "SystemResponsiveness", Kind: "dword", D: 20}}}
	r := restoQualcosaDaRimettere([]string{"Qualcosa non si è potuto rimettere: premi di nuovo \"Rimetti com'era\"."})
	if !hasStr(r, msgGiocoRimasto) || !hasStr(r, msgBoostRimasto) {
		t.Fatalf("restoQualcosaDaRimettere = %v", r)
	}
	settings.GamingCmds = nil
	if r := restoQualcosaDaRimettere([]string{"Tutto com'era prima del Boost."}); hasStr(r, msgGiocoRimasto) || hasStr(r, msgBoostRimasto) {
		t.Fatalf("niente da dire, invece: %v", r)
	}
}

// Giro 15 (G15-02): in "Rimetti tutto com'era" ogni cosa non tornata si dice una volta sola, e se è
// rimasto qualcosa la finestra non dice anche "non c'è niente da rimettere".
func TestG15RestoNeiMessaggi(t *testing.T) {
	niente := []string{"Tasso non ha ancora cambiato impostazioni di Windows: non c'è niente da rimettere."}
	// niente rimasto: tutto come prima
	if m, n := restoNeiMessaggi(niente, nil, true); !n || len(m) != 1 || m[0] != niente[0] {
		t.Fatalf("niente rimasto: %v %v", m, n)
	}
	// solo le regolazioni per giocare non tornate: niente "non c'è niente da rimettere"
	m, n := restoNeiMessaggi(niente, []string{msgGiocoRimasto}, true)
	if n || len(m) != 1 || m[0] != msgGiocoRimasto {
		t.Fatalf("giochi: %v %v", m, n)
	}
	// frasi già dette dal loro passo: non si ripetono
	gia := []string{
		"Non sono riuscito a rimettere il risparmio energetico delle porte USB: riprova.",
		"Privacy: Non sono riuscito a rimetterla com'era: riprova tra poco.",
		"Qualcosa non si è potuto rimettere: premi di nuovo \"Rimetti com'era\".",
		msgSilenziosaTurboRimasto,
	}
	m, _ = restoNeiMessaggi(append([]string(nil), gia...), []string{msgSilenziosaTurboRimasto, msgUsbAudioRimasto, msgPrivacyRimasta, msgBoostRimasto}, false)
	if len(m) != len(gia) {
		t.Fatalf("ripetute: %v", m)
	}
	// non dette (script della Silenziosa non partito, chiave delle porte USB non apribile): si dicono
	m, _ = restoNeiMessaggi([]string{"Tutto com'era prima del Boost."}, []string{msgSilenziosaTurboRimasto, msgUsbAudioRimasto}, false)
	if !hasStr(m, msgSilenziosaTurboRimasto) || !hasStr(m, msgUsbAudioRimasto) || len(m) != 3 {
		t.Fatalf("non dette: %v", m)
	}
}

// Giro 15 (G15-02): con una pulizia in corso "Rimetti tutto com'era" non parte: non deve dire che Windows
// non ha lasciato rimettere le regolazioni per giocare (che sono solo ancora accese).
func TestG15RimettiOccupatoNienteFalso(t *testing.T) {
	impostazioniPulite(t)
	settings.GamingCmds = map[string]bool{"mmcss": true}
	settings.GamingPrev = map[string][]regPrev{"mmcss": {{HKLM: true, Path: `SOFTWARE\Prova`, Name: "SystemResponsiveness", Kind: "dword", D: 20}}}
	if !claimRun() {
		t.Skip("un altro lavoro è in corso")
	}
	defer releaseRun()
	msgs, ok, nulla := restoreOriginal()
	if ok || nulla || len(msgs) != 1 || hasStr(msgs, msgGiocoRimasto) {
		t.Fatalf("occupato: %v %v %v", msgs, ok, nulla)
	}
}
