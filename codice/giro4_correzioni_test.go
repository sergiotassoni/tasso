package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// giro 4 (G4-01): in Clear-FolderIntera ogni "return [long]0" prima di chiamare Tasso.exe scrive il
// motivo ($TassoTotRifiuto), tranne quando non c'è niente da fare (percorso vuoto, cartella che non c'è).
func g4ClearFolderInteraDiceIlMotivo(t *testing.T, prelude string) {
	t.Helper()
	i := strings.Index(prelude, "function Clear-FolderIntera(")
	if i < 0 {
		t.Fatal("manca Clear-FolderIntera")
	}
	f := prelude[i:]
	f = f[:strings.Index(f, "\n}\n")]
	f = f[:strings.Index(f, "Invoke-TassoCancella")]
	n := 0
	for _, riga := range strings.Split(f, "\n") {
		if !strings.Contains(riga, "return [long]0") {
			continue
		}
		n++
		if strings.Contains(riga, "IsNullOrWhiteSpace") || strings.Contains(riga, "-PathType Container") {
			continue // niente da fare: non è un "non l'ho toccata"
		}
		if !strings.Contains(riga, "$script:TassoTotRifiuto = $script:TassoRifiuto") || !strings.Contains(riga, "$script:TassoRifiuto = '") {
			t.Errorf("Clear-FolderIntera esce senza dire il motivo: %s", strings.TrimSpace(riga))
		}
	}
	if n < 4 {
		t.Errorf("Clear-FolderIntera: trovati solo %d punti di uscita", n)
	}
	if !strings.Contains(f, "$p.StartsWith('\\\\')") || !strings.Contains(f, "$full.StartsWith('\\\\')") {
		t.Error("Clear-FolderIntera: manca il controllo della cartella in rete")
	}
}

// giro 4 (G4-02): una sottocartella che non si apre (permessi, oltre 256 livelli) o che Windows non
// toglie è contata fra quelle lasciate (pulizia.CartellaLasciata, provata in pulizia/giro4_test.go);
// anche un elenco che Windows interrompe con un errore.
func TestG4CancellaSicuraContaLasciate(t *testing.T) {
	b, err := os.ReadFile("cancella_sicura.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, w := range []string{
		"c.inUso += pulizia.CartellaLasciata(true, false, false, false, 0, false)",
		"c.inUso += pulizia.CartellaLasciata(false, err == nil, vecchia, tolta, c.inUso+c.protetti+c.recenti-prima, c.fermato)",
		"voci, completo := elenca(dir)",
		"func elenca(dir windows.Handle) (out []voce, completo bool)",
	} {
		if !strings.Contains(s, w) {
			t.Errorf("cancella_sicura.go: manca %q", w)
		}
	}
	if strings.Contains(s, "_ = cancellaAperto(h, a, acc)") {
		t.Error("cancella_sicura.go: l'esito della cancellazione di una cartella è ancora ignorato")
	}
	// dentro "togli" ogni uscita anticipata dopo l'apertura conta qualcosa
	i := strings.Index(s, "func (c *cancellatore) togli(")
	f := s[i:]
	f = f[:strings.Index(f, "\n}\n")]
	if !regexp.MustCompile(`GetFileInformationByHandle\(h, &fi\) != nil \{\s*c\.inUso\+\+`).MatchString(f) {
		t.Error("togli: se non legge le informazioni del file non lo conta")
	}
}

// giro 4: caccia ai fratelli di G4-01/G4-02. Ogni passo che dice "svuotata/svuotate/cancellata" dopo
// aver tolto qualcosa controlla prima che sia vero.
func TestG4DiceSvuotataSoloSeVero(t *testing.T) {
	casi := map[string][]string{
		"dns":               {"Clear-DnsClientCache -ErrorAction Stop; 'ok'", "[string]$dnsR -notmatch 'ok'"},
		"fix_net":           {"try { Clear-DnsClientCache -ErrorAction Stop } catch { $dnsOk = $false }", "if ($dnsOk) { Say 'Internet funziona già: ho solo svuotato la cache DNS."},
		"fix_print":         {"if (@(Get-ChildItem -LiteralPath $q -Force -ErrorAction SilentlyContinue).Count) { Say 'Coda di stampa svuotata solo in parte"},
		"of_office_login":   {"if (Test-Path -LiteralPath ('Registry::HKEY_CURRENT_USER\\Software\\Microsoft\\Office\\' + $ver + '\\Common\\Identity')) { Say ('Non sono riuscito a svuotare"},
		"privacy_traces":    {"if ($restoMru -gt 0) { Say 'Cronologia di Esegui e della barra di Esplora file: cancellata solo in parte"},
		"fix_game_launcher": {"if ($trovate -eq 0) { Say 'Non ho trovato pagine salvate dei launcher da svuotare.' }"},
		"fix_discord":       {"if ($trovate -eq 0) { Say 'Non ho trovato la cache di Discord su questo PC.' }"},
	}
	for id, voglio := range casi {
		sc := g3Script(t, id)
		for _, w := range voglio {
			if !strings.Contains(sc, w) {
				t.Errorf("%s: manca il controllo %q", id, w)
			}
		}
	}
	// la memoria dei caratteri: "svuotata" solo se tolti tutti i file trovati
	var font string
	for _, st := range g3TuttiIPassi() {
		if strings.Contains(st.Script, "FNTCACHE.DAT") {
			font = st.Script
		}
	}
	if !strings.Contains(font, "if ($trov -gt 0 -and $tolti -eq $trov) { Say 'Memoria dei caratteri svuotata:") {
		t.Error("memoria dei caratteri: dice svuotata senza contare i file rimasti")
	}
}

// giro 4 (fratello di G4-07): la copia di Tasso in Programmi vuole il CN esatto del certificato di
// Sergio (prima bastava che il soggetto contenesse "Sergio Tassoni").
func TestG4SoggettoDiTasso(t *testing.T) {
	si := []string{"CN=Open Source Developer Sergio Tassoni, O=Open Source Developer, L=Roma, S=RM, C=IT",
		"CN=Open Source Developer Sergio Tassoni", `CN="Open Source Developer Sergio Tassoni", O=Open Source Developer`}
	no := []string{"", "CN=Sergio Tassoni", "CN=Sergio Tassoni Fake, O=Evil", "CN=Open Source Developer Sergio Tassoni Fake, O=x",
		"O=Open Source Developer Sergio Tassoni", "CN=Evil, O=Open Source Developer Sergio Tassoni", "CN=open source developer sergio tassoni"}
	for _, s := range si {
		if !soggettoDiTasso(s) {
			t.Errorf("deve accettare %q", s)
		}
	}
	for _, s := range no {
		if soggettoDiTasso(s) {
			t.Errorf("non deve accettare %q", s)
		}
	}
}
