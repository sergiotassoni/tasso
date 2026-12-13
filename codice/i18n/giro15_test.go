package i18n

import (
	"regexp"
	"strings"
	"testing"
)

// Giro 15 (G15-01): fratelli di G14-02. "Togli Tasso dal PC" cancella anche i valori di prima di "L'audio
// gracchia" (HKCU\Software\Tasso\AudioUSB), delle regolazioni per giocare (GamingPrev in settings.json, anche
// quelle del Boost) e della Privacy (il suo file di stato), ma non andavano nel file delle copie di sicurezza;
// e se "Rimetti anche…" non riusciva a rimetterli, la finestra diceva lo stesso "Impostazioni di Windows
// rimesse com'erano" (il messaggio vero si perdeva). Il Boost spento da "Togli Tasso" taceva se non tornava.

var g15Frasi = []string{
	"Risparmio energetico delle porte USB: Windows non ha lasciato rimetterlo com'era.",
	"Regolazioni per giocare: Windows non ha lasciato rimetterne alcune com'erano.",
	"Privacy: Windows non ha lasciato rimettere com'erano alcune impostazioni.",
	"Boost: Windows non ha lasciato rimettere tutto com'era.",
}

func TestG15FrasiTradotte(t *testing.T) {
	ucp := leggiFile(t, "../uninstall_copia_prima.go")
	for _, f := range g15Frasi {
		if !strings.Contains(ucp, `"`+f+`"`) {
			t.Errorf("uninstall_copia_prima.go: manca la frase %q", f)
		}
	}
	for _, l := range append([]string{"en"}, lingue...) {
		d := leggi(t, l)
		for _, f := range g15Frasi {
			v := d["go"][f]
			if v == "" || v == f {
				t.Errorf("%s.json/go: manca la traduzione di %q", l, f)
			}
			if l == "fr" && !strings.Contains(v, " :") {
				t.Errorf("fr.json: spazio non separabile prima dei due punti: %q", v)
			}
		}
		n := 0
		for k, v := range d["go"] {
			if strings.HasPrefix(k, "Togliendo Tasso, Windows non ha lasciato") {
				n++
				for _, c := range []string{"SilenziosaPrima", "AudioUSB", "gamingPrev", "(privacy)"} {
					if !strings.Contains(k, c) || !strings.Contains(v, c) {
						t.Errorf("%s.json: il LEGGIMI delle impostazioni non rimesse non nomina %s", l, c)
					}
				}
			}
		}
		if n != 1 {
			t.Errorf("%s.json: frasi del LEGGIMI = %d, attesa 1", l, n)
		}
	}
}

func corpoFunz(t *testing.T, s, f string) string {
	t.Helper()
	i := strings.Index(s, f)
	if i < 0 {
		t.Fatalf("manca %s", f)
	}
	c := s[i:]
	if j := strings.Index(c[1:], "\nfunc "); j > 0 {
		c = c[:j]
	}
	return c
}

func TestG15ValoriDiPrimaFratelli(t *testing.T) {
	ucp := leggiFile(t, "../uninstall_copia_prima.go")
	un := leggiFile(t, "../uninstall.go")
	m := regexp.MustCompile("var chiaviValoriDiPrima = \\[\\]string\\{([^}]*)\\}").FindStringSubmatch(ucp)
	if m == nil {
		t.Fatal("manca chiaviValoriDiPrima")
	}
	// ogni chiave di HKCU che Togli Tasso cancella (tranne Software\Tasso intera, che contiene le altre e
	// i valori dell'installatore) ha i suoi valori nel file delle copie di sicurezza
	for _, d := range regexp.MustCompile(`registry\.DeleteKey\(registry\.CURRENT_USER, ([^)]*)\)`).FindAllStringSubmatch(un, -1) {
		k := strings.TrimSpace(d[1])
		if k == "`Software\\Tasso`" {
			continue
		}
		alias := map[string]string{"`Software\\Tasso\\AudioUSB`": "usbAudioKey"}
		if !strings.Contains(m[1], k) && !strings.Contains(m[1], alias[k]) {
			t.Errorf("Togli Tasso cancella %s ma i suoi valori non vanno nelle copie di sicurezza", k)
		}
	}
	s := corpoFunz(t, ucp, "func salvaNonRimesse(")
	for _, c := range []string{"gamingPrevAccese()", "caricaPrivacy()", "range chiaviValoriDiPrima"} {
		if !strings.Contains(s, c) {
			t.Errorf("salvaNonRimesse senza %s", c)
		}
	}
	c := corpoFunz(t, ucp, "func ciSonoValoriDiPrima(")
	for _, x := range []string{"gamingPrevAccese()", "privacyAttive()", "range chiaviValoriDiPrima"} {
		if !strings.Contains(c, x) {
			t.Errorf("ciSonoValoriDiPrima senza %s", x)
		}
	}
	r := corpoFunz(t, ucp, "func valoriDiPrimaRimasti(")
	for _, x := range []string{"silenziosaTurboRimasto()", "valoriChiaveUtente(usbAudioKey)", "gamingPrevAccese()", "privacyAttive()"} {
		if !strings.Contains(r, x) {
			t.Errorf("valoriDiPrimaRimasti senza %s", x)
		}
	}
	// solo le regolazioni ancora accese: una copia di com'era senza la regolazione accesa non conta
	g := corpoFunz(t, ucp, "func gamingPrevAccese(")
	if !strings.Contains(g, "on && ok && len(p) > 0") {
		t.Error("gamingPrevAccese deve contare solo le regolazioni accese con la loro copia di com'era")
	}
	// Togli Tasso: niente "rimesse com'erano" se è rimasto qualcosa; il Boost che non torna si dice
	a := strings.Index(un, "rimasti = valoriDiPrimaRimasti()")
	b := strings.Index(un, "case len(rimasti) > 0:")
	d := strings.Index(un, `passo(0, "Impostazioni di Windows rimesse com'erano")`)
	if a < 0 || b < a || d < b {
		t.Error("uninstall.go: quello che non è tornato deve passare prima di \"Impostazioni di Windows rimesse com'erano\"")
	}
	if regexp.MustCompile(`(?m)^\s*boostOff\(true\)`).MatchString(un) {
		t.Error("uninstall.go: la risposta di boostOff(true) non si deve ignorare")
	}
	if !strings.Contains(un, "avviso(0, trGo(msgBoostRimasto))") {
		t.Error("uninstall.go: manca l'avviso del Boost non tornato")
	}
	// "Rimetti tutto com'era": quello che non è tornato conta in ok (niente "Fatto", Tasso non si spegne)
	rs := leggiFile(t, "../restore.go")
	ro := corpoFunz(t, rs, "func restoreOriginal()")
	if !strings.Contains(ro, "resto = restoQualcosaDaRimettere(e.msgs)") || !strings.Contains(ro, "&& len(resto) == 0, e.nulla") {
		t.Error("restoreOriginal: quello che non è tornato deve contare in ok")
	}
	// giro 15 (G15-02): ogni cosa non tornata si dice (una volta) e niente "non c'è niente da rimettere"
	if !strings.Contains(ro, "e.msgs, e.nulla = restoNeiMessaggi(e.msgs, resto, e.nulla)") || !strings.Contains(ro, "if e.partito {") {
		t.Error("restoreOriginal: quello che non è tornato si deve dire (restoNeiMessaggi)")
	}
	rn := corpoFunz(t, rs, "func restoNeiMessaggi(")
	if !strings.Contains(rn, "msgs, nulla = nil, false") || !strings.Contains(rn, "!giaDettoRimasto(msgs, m)") {
		t.Error("restoNeiMessaggi incompleta")
	}
	// con una pulizia in corso "Rimetti tutto" non parte: niente "Windows non ha lasciato rimettere…"
	rd := corpoFunz(t, rs, "func restoreOriginalDentro(")
	if i, j := strings.Index(rd, "if !claimRun() {"), strings.Index(rd, "*partito = true"); i < 0 || j < i {
		t.Error("restoreOriginalDentro: partito va segnato solo dopo claimRun")
	}
	rq := corpoFunz(t, rs, "func restoQualcosaDaRimettere(")
	if !strings.Contains(rq, "valoriDiPrimaRimasti()") || !strings.Contains(rq, `"Qualcosa non si è potuto rimettere"`) {
		t.Error("restoQualcosaDaRimettere incompleta")
	}
}

// Giro 15 (osservazione ⚪ A del giro 14): in italiano la modalità si chiama "Silenziosa" anche nella tabella
// "Confronto modalità", nell'Indice, in INDICE.txt, nel manuale e nel nome mandato a Discord.
func TestG15NomeSilenziosa(t *testing.T) {
	for _, f := range []string{"../ui/index.html", "../ui/dock.html", "../dist/INDICE.txt", "../manuale/make_manual.py"} {
		if strings.Contains(leggiFile(t, f), "Silenzioso") {
			t.Errorf("%s: c'è ancora \"Silenzioso\"", f)
		}
	}
	if !strings.Contains(leggiFile(t, "../discord.go"), "case \"silenzioso\":\n\t\treturn \"Silenziosa\"") {
		t.Error("discord.go: modeName deve dire Silenziosa")
	}
	h := leggiFile(t, "../ui/index.html")
	chiavi := []string{"Silenziosa", "<b>Modalità</b> Normale, Gaming, FPS competitivo, Film, Silenziosa, con controllo dei componenti", "<b>Modalità</b> Normale, Film e Silenziosa, con controllo dei componenti"}
	for _, k := range chiavi {
		if !strings.Contains(h, "_t('"+k+"')") {
			t.Errorf("index.html: manca _t(%q)", k)
		}
	}
	for _, l := range append([]string{"en"}, lingue...) {
		d := leggi(t, l)
		for _, k := range chiavi {
			if v := d["ui"][k]; v == "" || strings.Contains(v, "Silenzios") {
				t.Errorf("%s.json/ui: %q non tradotta (%q)", l, k, v)
			}
		}
		if d["go"]["Silenziosa"] == "" {
			t.Errorf("%s.json/go: manca Silenziosa (modeName)", l)
		}
	}
}
