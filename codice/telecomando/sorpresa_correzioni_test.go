package telecomando

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// sbagliaDaTanti: brucia codici da tanti indirizzi diversi finché scatta la sospensione per tutti.
func sbagliaDaTanti(t *testing.T, c *CodiceBreve, ora *time.Time, base int) {
	t.Helper()
	for i := 0; i < 40; i++ {
		if s, _ := c.Sospeso(); s {
			return
		}
		k, _ := c.Attuale()
		if k == "" {
			return
		}
		sbagliato := "000000"
		if k == sbagliato {
			sbagliato = "111111"
		}
		c.EsitoDa("192.168.1."+strconv.Itoa(base+i), sbagliato)
		*ora = ora.Add(time.Second)
	}
}

// sorpresa ⚪-5: dopo 2 sospensioni per tutti in un'ora il codice resta spento (anche finita la
// sospensione) finché la pagina Telecomando non si chiude e si riapre. Il QR non c'entra.
func TestCodiceFermoDopoDueSospensioni(t *testing.T) {
	c, ora := codiceProva()
	sbagliaDaTanti(t, c, ora, 10)
	if s, _ := c.Sospeso(); !s {
		t.Fatal("la prima sospensione non è scattata")
	}
	if c.Fermo() {
		t.Fatal("dopo una sola sospensione il codice non deve essere fermo")
	}
	*ora = ora.Add(16 * time.Minute)
	c.Attiva(true)
	if k, _ := c.Attuale(); k == "" {
		t.Fatal("finita la prima sospensione il codice deve tornare")
	}
	sbagliaDaTanti(t, c, ora, 100)
	if !c.Fermo() {
		t.Fatal("dopo 2 sospensioni in un'ora il codice deve restare spento")
	}
	*ora = ora.Add(16 * time.Minute)
	c.Attiva(true) // la pagina resta aperta: si ripete ogni 15 secondi
	if k, _ := c.Attuale(); k != "" {
		t.Fatal("fermo: nessun codice anche finita la sospensione, finché la pagina non si riapre")
	}
	if e := c.EsitoDa("192.168.1.250", "123456"); e != CodiceSpento {
		t.Fatalf("fermo: esito %q, volevo %q (nessun confronto)", e, CodiceSpento)
	}
	// la pagina si chiude e si riapre: il codice riparte
	c.Attiva(false)
	c.Attiva(true)
	k, _ := c.Attuale()
	if k == "" || c.Fermo() {
		t.Fatal("riaperta la pagina il codice deve ripartire")
	}
	if !c.Prova(k) {
		t.Fatal("il codice nuovo deve entrare")
	}
}

// Due sospensioni a più di un'ora di distanza non fermano il codice.
func TestCodiceNonFermoSeLontane(t *testing.T) {
	c, ora := codiceProva()
	sbagliaDaTanti(t, c, ora, 10)
	*ora = ora.Add(61 * time.Minute)
	c.Attiva(true)
	sbagliaDaTanti(t, c, ora, 100)
	if s, _ := c.Sospeso(); !s {
		t.Fatal("la seconda sospensione non è scattata")
	}
	if c.Fermo() {
		t.Fatal("sospensioni lontane più di un'ora: il codice non deve restare fermo")
	}
}

// sorpresa ⚪-1 (con caccia ai fratelli): ogni goroutine del pacchetto parte da vai (recover) o è
// flusso.giro, che ha il suo recover. Nessun "go" nudo.
func TestGoroutineDelPacchettoConRecover(t *testing.T) {
	file, _ := filepath.Glob("*.go")
	fs := token.NewFileSet()
	conRecover := map[string]bool{}
	var goStmt []struct {
		fn, chiamata string
		pos          token.Position
	}
	for _, f := range file {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(fs, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range af.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			// la funzione comincia con un defer che chiama recover()?
			if len(fd.Body.List) > 0 {
				if ds, ok := fd.Body.List[0].(*ast.DeferStmt); ok {
					ast.Inspect(ds, func(n ast.Node) bool {
						if c, ok := n.(*ast.CallExpr); ok {
							if id, ok := c.Fun.(*ast.Ident); ok && id.Name == "recover" {
								conRecover[fd.Name.Name] = true
							}
						}
						return true
					})
				}
			}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				if g, ok := n.(*ast.GoStmt); ok {
					nome := ""
					switch f := g.Call.Fun.(type) {
					case *ast.SelectorExpr:
						nome = f.Sel.Name
					case *ast.Ident:
						nome = f.Name
					}
					goStmt = append(goStmt, struct {
						fn, chiamata string
						pos          token.Position
					}{fd.Name.Name, nome, fs.Position(g.Pos())})
				}
				return true
			})
		}
	}
	if len(goStmt) == 0 {
		t.Fatal("nessuna goroutine trovata: il test non guarda i file giusti")
	}
	for _, g := range goStmt {
		if g.fn == "vai" || (g.chiamata != "" && conRecover[g.chiamata]) {
			continue
		}
		t.Errorf("%s: goroutine senza recover (in %s): usa s.vai", g.pos, g.fn)
	}
}

// sorpresa S-02: al primo avvio con la cartella protetta il telecomando NON si fida dei file
// scrivibili dall'utente: telMigraSeServe non legge l'elenco vecchio né la chiave vecchia (né li
// decifra), scrive "acceso" = "0" fisso, svuota l'elenco e fa una chiave nuova.
func TestPrimoAvvioNonSiFida(t *testing.T) {
	fs := token.NewFileSet()
	af, err := parser.ParseFile(fs, filepath.Join("..", "telecomando_deposito_windows.go"), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var corpo *ast.BlockStmt
	for _, d := range af.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Name.Name == "telMigraSeServe" {
			corpo = fd.Body
		}
	}
	if corpo == nil {
		t.Fatal("telMigraSeServe non trovata")
	}
	chiamate := map[string]int{}
	var scritture [][]string
	ast.Inspect(corpo, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		nome := ""
		switch f := c.Fun.(type) {
		case *ast.Ident:
			nome = f.Name
		case *ast.SelectorExpr:
			nome = f.Sel.Name
		}
		chiamate[nome]++
		if nome == "telDepScrivi" || nome == "telDepTogli" {
			var arg []string
			for _, a := range c.Args {
				b := new(strings.Builder)
				ast.Fprint(b, fs, a, nil)
				arg = append(arg, b.String())
			}
			scritture = append(scritture, append([]string{nome}, arg...))
		}
		return true
	})
	for _, vietata := range []string{"leggiFileApp", "ReadFile", "unprotectString", "telSalvaElenco", "CaricaElenco", "Open", "OpenFile"} {
		if chiamate[vietata] > 0 {
			t.Errorf("telMigraSeServe chiama %s: al primo avvio non si legge niente dai file vecchi", vietata)
		}
	}
	if chiamate["telNuovaChiave"] != 1 {
		t.Error("telMigraSeServe deve fare una chiave nuova")
	}
	acceso, elenco := false, false
	for _, s := range scritture {
		joined := strings.Join(s, " ")
		if s[0] == "telDepTogli" && strings.Contains(joined, "telDepElenco") {
			elenco = true
		}
		if s[0] == "telDepScrivi" && strings.Contains(joined, "telDepAcceso") {
			if !strings.Contains(joined, `"\"0\""`) {
				t.Errorf("telMigraSeServe scrive acceso con un valore non fisso: %v", s)
			}
			acceso = true
		}
		if s[0] == "telDepScrivi" && strings.Contains(joined, "telDepElenco") {
			t.Errorf("telMigraSeServe non deve scrivere un elenco: %v", s)
		}
	}
	if !acceso || !elenco {
		t.Errorf("telMigraSeServe: acceso=0 scritto %v, elenco svuotato %v", acceso, elenco)
	}
}
