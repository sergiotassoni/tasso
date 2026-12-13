package promemoria

import (
	"bytes"
	"io"
	"mime"
	"mime/multipart"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestVotoDovuto(t *testing.T) {
	oggi := time.Date(2027, 6, 15, 10, 0, 0, 0, time.Local)
	base := VotoStato{VersioneOra: "3.3.3", VersioneDal: "2027-06-10", Installato: "2027-01-01", Versione: "3.3.2", Ultimo: "2027-04-01"}
	casi := []struct {
		nome   string
		cambia func(s *VotoStato)
		voglio bool
	}{
		{"versione nuova usata da 5 giorni, ultima volta 75 giorni fa", func(s *VotoStato) {}, true},
		{"versione nuova da 3 giorni giusti", func(s *VotoStato) { s.VersioneDal = "2027-06-12" }, true},
		{"versione nuova da 2 giorni: aspetta", func(s *VotoStato) { s.VersioneDal = "2027-06-13" }, false},
		{"già chiesto per questa versione", func(s *VotoStato) { s.Versione = "3.3.3" }, false},
		{"versione nuova ma ultima volta 29 giorni fa", func(s *VotoStato) { s.Ultimo = "2027-05-17" }, false},
		{"versione nuova, ultima volta 30 giorni fa", func(s *VotoStato) { s.Ultimo = "2027-05-16" }, true},
		{"stessa versione, 89 giorni", func(s *VotoStato) { s.Versione = "3.3.3"; s.Ultimo = "2027-03-18" }, false},
		{"stessa versione, 90 giorni", func(s *VotoStato) { s.Versione = "3.3.3"; s.Ultimo = "2027-03-17" }, true},
		{"non chiedermelo più", func(s *VotoStato) { s.Mai = true }, false},
		{"installato da 6 giorni", func(s *VotoStato) {
			s.Installato = "2027-06-09"
			s.VersioneDal = "2027-06-09"
			s.Ultimo = ""
			s.Versione = ""
		}, false},
		{"installato da 7 giorni, mai chiesto", func(s *VotoStato) {
			s.Installato = "2027-06-08"
			s.VersioneDal = "2027-06-08"
			s.Ultimo = ""
			s.Versione = ""
		}, true},
		{"data di installazione sconosciuta", func(s *VotoStato) { s.Installato = "" }, false},
		{"data di installazione rovinata", func(s *VotoStato) { s.Installato = "boh" }, false},
		{"caffè oggi", func(s *VotoStato) { s.Caffe = "2027-06-15" }, false},
		{"caffè ieri va bene", func(s *VotoStato) { s.Caffe = "2027-06-14" }, true},
		{"domanda della prima pulizia oggi", func(s *VotoStato) { s.PrimaPulizia = "2027-06-15" }, false},
		{"ultima volta nel futuro (orologio spostato)", func(s *VotoStato) { s.Ultimo = "2027-09-01" }, false},
		{"versione vista nel futuro: non conta come nuova", func(s *VotoStato) { s.VersioneDal = "2027-07-01" }, false},
		{"ultima volta rovinata: come mai chiesto", func(s *VotoStato) { s.Ultimo = "rotta" }, true},
		{"mai chiesto, stessa versione, installato da 90 giorni", func(s *VotoStato) {
			s.Ultimo, s.Versione, s.VersioneDal, s.Installato = "", "3.3.3", "2027-06-14", "2027-03-17"
		}, true},
	}
	for _, c := range casi {
		s := base
		c.cambia(&s)
		if got := VotoDovuto(s, oggi); got != c.voglio {
			t.Errorf("%s: VotoDovuto = %v, voglio %v (%+v)", c.nome, got, c.voglio, s)
		}
	}
}

// Una volta al mese al massimo, anche con un aggiornamento al giorno.
func TestVotoMaiDuePerMese(t *testing.T) {
	s := VotoStato{Installato: "2027-01-01"}
	giorno := time.Date(2027, 2, 1, 12, 0, 0, 0, time.Local)
	viste := []time.Time{}
	for i := 0; i < 365; i++ {
		d := giorno.AddDate(0, 0, i)
		// ogni giorno una versione nuova, aperta 3 giorni prima
		s.VersioneOra = "3.4." + d.Format("0102")
		s.VersioneDal = Oggi(d.AddDate(0, 0, -3))
		if VotoDovuto(s, d) {
			viste = append(viste, d)
			s.Ultimo, s.Versione = Oggi(d), s.VersioneOra
		}
	}
	for i := 1; i < len(viste); i++ {
		if g := viste[i].Sub(viste[i-1]).Hours() / 24; g < VotoMinGiorni-0.5 {
			t.Fatalf("due volte in %v giorni: %v e %v", g, viste[i-1], viste[i])
		}
	}
	if len(viste) < 10 {
		t.Fatalf("troppo poche: %d", len(viste))
	}
}

func TestVotoCampi(t *testing.T) {
	c, err := VotoCampi("su", "  Mi piace tanto!\r\n ", "3.3.2", "fr")
	if err != nil {
		t.Fatal(err)
	}
	chiavi := []string{}
	for k := range c {
		chiavi = append(chiavi, k)
	}
	sort.Strings(chiavi)
	if strings.Join(chiavi, ",") != "kind,lang,text,version" {
		t.Fatalf("campi in più o in meno: %v", chiavi)
	}
	if c["kind"] != "commento" || c["text"] != "[VOTO 😀] Mi piace tanto!" || c["version"] != "3.3.2" || c["lang"] != "fr" {
		t.Fatalf("campi sbagliati: %#v", c)
	}
	for id, segno := range map[string]string{"giu": "😞", "meh": "😐", "su": "😀"} {
		c, err := VotoCampi(id, "", "3.3.2", "it")
		if err != nil || c["text"] != "[VOTO "+segno+"]" {
			t.Errorf("%s: %#v %v", id, c, err)
		}
	}
	if _, err := VotoCampi("", "ciao", "3.3.2", "it"); err == nil {
		t.Error("senza faccina deve dare errore")
	}
	if _, err := VotoCampi("😀", "ciao", "3.3.2", "it"); err == nil {
		t.Error("faccina sconosciuta deve dare errore")
	}
	if c, _ := VotoCampi("meh", "", "3.3.2", "xx"); c["lang"] != "it" {
		t.Error("lingua strana: deve diventare it")
	}
}

func TestVotoNotaLunghezza(t *testing.T) {
	if _, err := VotoNota(strings.Repeat("è", VotoNotaMax)); err != nil {
		t.Errorf("300 caratteri (anche accentati) devono andare: %v", err)
	}
	if _, err := VotoNota(strings.Repeat("a", VotoNotaMax+1)); err == nil {
		t.Error("301 caratteri: deve dare errore")
	}
	if n, _ := VotoNota("  ciao‮\x00\tlà  "); n != "ciao là" {
		t.Errorf("pulizia della nota: %q", n)
	}
	if _, err := VotoCampi("su", strings.Repeat("x", 301), "3.3.2", "it"); err == nil {
		t.Error("VotoCampi deve rifiutare una nota troppo lunga")
	}
}

// Il corpo che parte davvero: solo kind, text, version e lang. Niente file, niente dati del PC.
func TestVotoCorpo(t *testing.T) {
	b, ct, err := VotoCorpo("giu", "Lento all'avvio", "3.3.2", "de")
	if err != nil {
		t.Fatal(err)
	}
	_, par, err := mime.ParseMediaType(ct)
	if err != nil {
		t.Fatal(err)
	}
	r := multipart.NewReader(bytes.NewReader(b), par["boundary"])
	got := map[string]string{}
	for {
		p, err := r.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if p.FileName() != "" {
			t.Fatalf("nel voto non deve partire nessun file: %q", p.FileName())
		}
		v, _ := io.ReadAll(p)
		got[p.FormName()] = string(v)
	}
	voglio := map[string]string{"kind": "commento", "text": "[VOTO 😞] Lento all'avvio", "version": "3.3.2", "lang": "de"}
	if len(got) != len(voglio) {
		t.Fatalf("campi: %#v", got)
	}
	for k, v := range voglio {
		if got[k] != v {
			t.Errorf("%s = %q, voglio %q", k, got[k], v)
		}
	}
	for _, vietato := range []string{"pc", "contact", "mode", "nome", "photo"} {
		if bytes.Contains(b, []byte(`name="`+vietato)) {
			t.Errorf("campo vietato %q nel corpo", vietato)
		}
	}
	if _, _, err := VotoCorpo("su", strings.Repeat("a", 301), "3.3.2", "it"); err == nil {
		t.Error("nota troppo lunga: niente corpo")
	}
}

// giro 2 (N-10) rivisto al giro 6 (G6-05): un'ultima volta salvata nel futuro (poco o anni) vale come
// oggi: oggi niente, ma il conto riparte da oggi (Tasso salva la data corretta, TestG6DateFuture).
func TestFuturoLontano(t *testing.T) {
	oggi := time.Date(2027, 6, 15, 10, 0, 0, 0, time.Local)
	base := VotoStato{VersioneOra: "3.3.3", VersioneDal: "2027-06-10", Installato: "2027-01-01", Versione: "3.3.2"}
	for _, ult := range []string{"2027-09-01", "2028-06-10", "2028-06-20", "2031-01-01"} {
		s := base
		s.Ultimo = ult
		if VotoDovuto(s, oggi) {
			t.Errorf("voto con ultimo %s (= oggi): non dovuto oggi", ult)
		}
		if Dovuto(ult, "2027-01-01", false, oggi) {
			t.Errorf("caffè con ultimo %s (= oggi): non dovuto oggi", ult)
		}
		// 30 giorni dopo (voto) e 60 (caffè), contati da oggi e non dalla data nel futuro
		s.Ultimo, _ = NonFutura(ult, oggi)
		if !VotoDovuto(s, oggi.AddDate(0, 0, VotoMinGiorni)) {
			t.Errorf("voto con ultimo %s: dopo 30 giorni da oggi deve tornare", ult)
		}
		u, _ := NonFutura(ult, oggi)
		if !Dovuto(u, "2027-01-01", false, oggi.AddDate(0, 0, OgniGiorni)) {
			t.Errorf("caffè con ultimo %s: dopo 60 giorni da oggi deve tornare", ult)
		}
	}
}

// giro 6 (G6-05): orologio avanti quando si sono salvate le date (aggiornamento, installazione, ultimo
// caffè/voto): prima bloccavano fino a quella data (anche mesi), ora valgono come oggi.
func TestG6DateFuture(t *testing.T) {
	oggi := time.Date(2027, 3, 10, 15, 0, 0, 0, time.Local)
	for _, c := range []struct {
		d, vuole string
		cambiata bool
	}{
		{"2027-03-11", "2027-03-10", true},
		{"2027-09-01", "2027-03-10", true},
		{"2035-01-01", "2027-03-10", true},
		{"2027-03-10", "2027-03-10", false},
		{"2027-03-09", "2027-03-09", false},
		{"", "", false},
		{"rotta", "rotta", false},
	} {
		if got, ok := NonFutura(c.d, oggi); got != c.vuole || ok != c.cambiata {
			t.Errorf("NonFutura(%q) = %q, %v; voglio %q, %v", c.d, got, ok, c.vuole, c.cambiata)
		}
	}
	// caffè: aggiornamento salvato a settembre (orologio avanti di 6 mesi). Prima: niente fino a
	// settembre + 7 giorni. Ora: dal = oggi, il promemoria torna dopo 7 giorni (data salvata corretta).
	dal, cambiata := NonFutura("2027-09-01", oggi)
	if !cambiata || Dovuto("", "2027-09-01", false, oggi) {
		t.Fatal("dal nel futuro: oggi vale come aggiornato oggi (niente promemoria oggi)")
	}
	if !Dovuto("", dal, false, oggi.AddDate(0, 0, AttesaGiorni)) {
		t.Error("caffè: 7 giorni dopo la data corretta deve tornare (prima aspettava fino a settembre)")
	}
	// voto: installato e versione vista "nel futuro"
	s := VotoStato{VersioneOra: "3.3.3", Versione: "3.3.2", VersioneDal: "2027-10-01", Installato: "2027-10-01"}
	if VotoDovuto(s, oggi) {
		t.Error("voto: installato nel futuro = installato oggi: niente nei primi 7 giorni")
	}
	s.VersioneDal, _ = NonFutura(s.VersioneDal, oggi)
	s.Installato, _ = NonFutura(s.Installato, oggi)
	if VotoDovuto(s, oggi.AddDate(0, 0, AttesaGiorni-1)) || !VotoDovuto(s, oggi.AddDate(0, 0, AttesaGiorni)) {
		t.Error("voto: con le date corrette torna dopo 7 giorni (versione nuova da più di 3)")
	}
}

// giro 2 (N-05): nella pagina il limite della nota conta i caratteri veri come Go (VotoNotaMax) e
// maxlength (che conta le unità UTF-16: un'emoji = 2) lascia scrivere 300 emoji.
func TestNotaVotoPaginaCoerente(t *testing.T) {
	b, err := os.ReadFile("../ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	m := regexp.MustCompile(`const VOTO_NOTA_MAX = (\d+);`).FindStringSubmatch(s)
	if m == nil || m[1] != strconv.Itoa(VotoNotaMax) {
		t.Fatalf("VOTO_NOTA_MAX nella pagina: %v, in Go %d", m, VotoNotaMax)
	}
	ta := regexp.MustCompile(`<textarea id="votoNota"[^>]*maxlength="(\d+)"`).FindStringSubmatch(s)
	if ta == nil {
		t.Fatal("textarea votoNota con maxlength non trovata")
	}
	if n, _ := strconv.Atoi(ta[1]); n < 2*VotoNotaMax {
		t.Errorf("maxlength=%d: con le emoji (2 unità) il campo si fermerebbe prima di %d caratteri", n, VotoNotaMax)
	}
	if !strings.Contains(s, "votoNotaTaglia(ta)") || !strings.Contains(s, "'/' + VOTO_NOTA_MAX") {
		t.Error("il contatore e il taglio devono usare VOTO_NOTA_MAX")
	}
	// 300 emoji passano in Go, 301 no: lo stesso conto della pagina ([...v].length)
	if _, err := VotoNota(strings.Repeat("😀", VotoNotaMax)); err != nil {
		t.Error(err)
	}
	if _, err := VotoNota(strings.Repeat("😀", VotoNotaMax+1)); err == nil {
		t.Error("301 emoji devono essere troppe")
	}
}
