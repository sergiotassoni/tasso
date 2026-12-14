package i18n

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Giro 14 (G14-02): la modalità Silenziosa (3.3.2) salva il turbo del processore e la ricerca di Windows
// di prima in HKCU\Software\Tasso\SilenziosaPrima. "Togli Tasso" cancella quella chiave come
// PrimaDelleModalita e PrimaDelProfilo, ma i suoi valori non andavano nel file delle copie di sicurezza
// (fin331-17 (4), R3-3), e se il turbo non tornava nessuno lo diceva ("rimesse com'erano").

const g14TurboRimasto = "Modalità Silenziosa: Windows non ha lasciato rimettere com'era il turbo del processore."

func leggiFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// La frase nuova è tradotta in tutte le lingue (sezione ps: la dice lo script e la usa anche Go con trGo),
// e la frase del file LEGGIMI nomina SilenziosaPrima in tutte le lingue.
func TestG14FrasiSilenziosaTradotte(t *testing.T) {
	for _, l := range append([]string{"en"}, lingue...) {
		d := leggi(t, l)
		v := d["ps"][g14TurboRimasto]
		if v == "" || v == g14TurboRimasto {
			t.Errorf("%s.json/ps: manca la traduzione di %q", l, g14TurboRimasto)
		}
		if l == "fr" && !strings.Contains(v, " :") {
			t.Errorf("fr.json: spazio non separabile prima dei due punti: %q", v)
		}
		trovata := false
		for k, v := range d["go"] {
			if strings.HasPrefix(k, "Togliendo Tasso, Windows non ha lasciato") {
				trovata = true
				if !strings.Contains(k, "SilenziosaPrima") || !strings.Contains(v, "SilenziosaPrima") {
					t.Errorf("%s.json: il LEGGIMI delle impostazioni non rimesse non nomina SilenziosaPrima: %q", l, v)
				}
			}
		}
		if !trovata {
			t.Errorf("%s.json: manca la frase del LEGGIMI", l)
		}
	}
}

// Il codice: ogni chiave "Prima…" di HKCU\Software\Tasso che Togli Tasso cancella va prima nel file per le
// copie di sicurezza (chiaviValoriDiPrima), e la Silenziosa dice il vero quando rimette.
func TestG14ValoriDiPrimaSilenziosa(t *testing.T) {
	ucp := leggiFile(t, "../uninstall_copia_prima.go")
	un := leggiFile(t, "../uninstall.go")
	sil := leggiFile(t, "../silenziosa.go")
	m := regexp.MustCompile("var chiaviValoriDiPrima = \\[\\]string\\{([^}]*)\\}").FindStringSubmatch(ucp)
	if m == nil {
		t.Fatal("manca chiaviValoriDiPrima")
	}
	lista := m[1]
	for _, c := range []string{"`Software\\Tasso\\PrimaDelleModalita`", "chiaveSilenziosa", "`Software\\Tasso\\PrimaDelProfilo`"} {
		if !strings.Contains(lista, c) {
			t.Errorf("chiaviValoriDiPrima senza %s", c)
		}
	}
	// fratelli: ogni DeleteKey di HKCU con "Prima" (o la chiave della Silenziosa) in uninstall.go è nell'elenco
	for _, d := range regexp.MustCompile(`registry\.DeleteKey\(registry\.CURRENT_USER, ([^)]*)\)`).FindAllStringSubmatch(un, -1) {
		if strings.Contains(d[1], "Prima") || d[1] == "chiaveSilenziosa" {
			if !strings.Contains(lista, d[1]) {
				t.Errorf("Togli Tasso cancella %s ma i suoi valori non vanno nelle copie di sicurezza", d[1])
			}
		}
	}
	// salvaNonRimesse e ciSonoValoriDiPrima usano l'elenco (non più le due chiavi scritte a mano)
	for _, f := range []string{"func salvaNonRimesse(", "func ciSonoValoriDiPrima("} {
		i := strings.Index(ucp, f)
		if i < 0 {
			t.Fatalf("manca %s", f)
		}
		corpo := ucp[i:]
		if j := strings.Index(corpo[1:], "\nfunc "); j > 0 {
			corpo = corpo[:j]
		}
		if !strings.Contains(corpo, "range chiaviValoriDiPrima") {
			t.Errorf("%s non usa chiaviValoriDiPrima", f)
		}
	}
	// la frase di Go è la stessa dello script
	if !strings.Contains(ucp, `const msgSilenziosaTurboRimasto = "`+g14TurboRimasto+`"`) {
		t.Error("msgSilenziosaTurboRimasto diversa dalla frase dello script")
	}
	if !strings.Contains(sil, strings.ReplaceAll(g14TurboRimasto, "'", "''")) {
		t.Error("silenziosaRimettiScript non dice quando il turbo non è tornato")
	}
	// "rimessi com'erano" solo se il turbo non è rimasto (elseif dopo il controllo di TurboPlan)
	i := strings.Index(sil, "if ($restaTurbo)")
	j := strings.Index(sil, "elseif ($silPrima")
	k := strings.Index(sil, "rimessi com''erano.")
	if i < 0 || j < i || k < j {
		t.Error("silenziosaRimettiScript: la frase \"rimessi com'erano\" deve venire solo dopo il controllo del turbo rimasto")
	}
	if strings.Contains(sil, "if (Exit-Silenziosa) { Say") {
		t.Error("silenziosaRimettiScript: è tornata la frase detta anche quando il turbo non torna")
	}
	// Togli Tasso con "Rimetti anche…": niente "Impostazioni di Windows rimesse com'erano" se il turbo è rimasto
	// giro 15 (G15-01): il controllo del turbo è dentro valoriDiPrimaRimasti, con porte USB, giochi e Privacy
	a := strings.Index(un, "valoriDiPrimaRimasti()")
	b := strings.Index(un, "case len(rimasti) > 0:")
	if !strings.Contains(ucp, "if silenziosaTurboRimasto() {") {
		t.Error("valoriDiPrimaRimasti non guarda più il turbo della Silenziosa")
	}
	c := strings.Index(un, `passo(0, "Impostazioni di Windows rimesse com'erano")`)
	if a < 0 || b < a || c < b {
		t.Error("uninstall.go: il turbo rimasto deve passare prima di \"Impostazioni di Windows rimesse com'erano\"")
	}
}
