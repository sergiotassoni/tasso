package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Giro 6: controlli sul codice di "Sistema HWiNFO" / "Aggiorna la copia di HWiNFO" (la logica è provata in
// tempcpu/aperto_da_tasso_test.go e promemoria, che girano anche su Linux). Usa g5leggi/g5funzione.

// G6-01: dopo i due pulsanti, se Tasso ha chiuso HWiNFO, la copia si riapre SUBITO e direttamente, anche
// con "Avvia HWiNFO da solo" spento (prima la riapertura passava da giroHwinfoAuto, che esce subito con
// l'interruttore spento). Anche quando la copia non riesce (resta quella di prima).
func TestG6RiapreSubitoLaCopia(t *testing.T) {
	s := g5leggi(t, "hwinfo_admin_windows.go")
	c := g5funzione(t, s, "copiaHwinfoDaPulsante")
	if strings.Count(c, "riapriCopiaDopoPulsante(dest, cosa, chiusa)") != 1 || !strings.Contains(c, "dopoCopiaHwinfo(src, dest, cosa, chiusa)") {
		t.Error("copiaHwinfoDaPulsante: dopo un errore deve riaprire la copia chiusa e dopo il successo passarla a dopoCopiaHwinfo")
	}
	if strings.Contains(c, "go giroHwinfoDopo()") {
		t.Error("copiaHwinfoDaPulsante: la riapertura non deve dipendere dal giro automatico")
	}
	d := g5funzione(t, s, "dopoCopiaHwinfo")
	if !strings.Contains(d, "riapriCopiaDopoPulsante(dest, cosa, chiusa)") || !strings.Contains(d, "chiusa = true") {
		t.Error("dopoCopiaHwinfo: se chiude l'HWiNFO di Tasso deve riaprire subito la copia")
	}
	r := g5funzione(t, s, "riapriCopiaDopoPulsante")
	for _, w := range []string{"tempcpu.RiapriDopoCopia(chiusa, fileVero(dest), hwAutoFermo.Load())", "avviaHwinfoMeglio(dest)", "preparaIniHWiNFOCon(dest, tempcpu.ChiaviPer(true))"} {
		if !strings.Contains(r, w) {
			t.Errorf("riapriCopiaDopoPulsante: manca %q", w)
		}
	}
	for _, no := range []string{"hwinfoAutoAcceso()", "NoHwinfoAuto", "tassoInPausa()", "giroHwinfoAuto()"} {
		if strings.Contains(r, no) {
			t.Errorf("riapriCopiaDopoPulsante: non deve dipendere da %s", no)
		}
	}
	// la finestra di conferma di "Sistema HWiNFO" dice che chiude e riapre dalla copia (anche "Aggiorna")
	p := g5leggi(t, "ui/index.html")
	frase := "Se HWiNFO è aperto, Tasso lo chiude e lo riapre subito dalla copia. Un HWiNFO che hai aperto tu dalle tue cartelle resta aperto."
	for _, id := range []string{"const btnHS = $('#btnHwinfoSistema')", "const btnHAg = $('#btnHwinfoAggiorna')"} {
		i := strings.Index(p, id)
		if i < 0 {
			t.Fatalf("index.html: manca %s", id)
		}
		riga := p[i:]
		riga = riga[:strings.Index(riga, "\n")]
		if !strings.Contains(riga, frase) {
			t.Errorf("conferma di %s: manca %q", id, frase)
		}
	}
	if strings.Contains(p, "Tasso lo chiude e lo riapre. Il tuo HWiNFO") {
		t.Error("index.html: resta la frase vecchia")
	}
}

// G6-02: Tasso chiude solo il processo che ha avviato lui (PID + ora di avvio + percorso, ricontrollati
// sulla stessa maniglia) e il ricordo si azzera quando quel processo finisce, anche con l'avvio automatico spento.
func TestG6ChiudeSoloIlSuoProcesso(t *testing.T) {
	s := g5leggi(t, "hwinfo_admin_windows.go")
	if !strings.Contains(s, "hwAperto   tempcpu.ApertoDaTasso") {
		t.Error("hwAperto deve ricordare il processo (tempcpu.ApertoDaTasso), non solo il percorso")
	}
	if strings.Contains(s, "func hwinfoApertoDaTasso(") {
		t.Error("il vecchio controllo per solo percorso c'è ancora")
	}
	d := g5funzione(t, s, "dopoCopiaHwinfo")
	if strings.Contains(d, "chiudiHWiNFOPercorso(q)") || strings.Contains(d, "hwinfoInEsecuzione()") {
		t.Error("dopoCopiaHwinfo: non deve chiudere per percorso")
	}
	a := g5funzione(t, s, "avviaDirettoHwinfo")
	if !strings.Contains(a, "oraAvvioProcesso(sei.hProcess)") || !strings.Contains(a, "windows.GetProcessId(sei.hProcess)") {
		t.Error("avviaDirettoHwinfo: deve ricordare PID e ora di avvio")
	}
	if !strings.Contains(g5funzione(t, s, "oraAvvioProcesso"), "windows.GetProcessTimes(") {
		t.Error("oraAvvioProcesso: GetProcessTimes")
	}
	m := g5funzione(t, s, "avviaHwinfoMeglio")
	if !strings.Contains(m, "segnaHwinfoAperto(p, chiesto, proc)") || !strings.Contains(m, "apriHwinfoComeUtente(p)") {
		t.Error("avviaHwinfoMeglio: deve segnare il processo avviato")
	}
	u := g5funzione(t, s, "apriHwinfoComeUtente")
	if !strings.Contains(u, "segnaHwinfoAperto(p, chiesto, tempcpu.Processo{})") || !strings.Contains(u, "go riconosciHwinfoAperto()") {
		t.Error("apriHwinfoComeUtente: openUser con riconoscimento del processo")
	}
	ch := g5funzione(t, s, "chiudiProcessoHwinfoDiTasso")
	for _, w := range []string{"hwAperto.DiTasso(ora) && hwAperto.DiTasso(q)", "oraAvvioProcesso(h)", "percorsoDaManiglia(h)", "hwAperto = tempcpu.ApertoDaTasso{}"} {
		if !strings.Contains(ch, w) {
			t.Errorf("chiudiProcessoHwinfoDiTasso: manca %q", w)
		}
	}
	if !strings.Contains(g5funzione(t, s, "aggiornaHwinfoAperto"), "hwAperto.Aggiorna(accesi, time.Now())") {
		t.Error("aggiornaHwinfoAperto: il ricordo si azzera quando il processo finisce")
	}
	g := g5funzione(t, g5leggi(t, "hwinfo_auto_windows.go"), "giroHwinfoAuto")
	if i, j := strings.Index(g, "aggiornaHwinfoAperto()"), strings.Index(g, "hwinfoAutoAcceso()"); i < 0 || j < 0 || i > j {
		t.Error("giroHwinfoAuto: il ricordo va aggiornato prima del controllo dell'interruttore")
	}
	// fratello: la riapertura automatica (memoria scaduta) chiude solo il processo di Tasso
	if !strings.Contains(g, "Chiudi: func() bool { return chiudiHwinfoDiTassoDa(prima) }") {
		t.Error("giroHwinfoAuto: Chiudi deve chiudere solo il processo avviato da Tasso")
	}
	cd := g5funzione(t, s, "chiudiHwinfoDiTassoDa")
	if !strings.Contains(cd, "hwinfoDiTasso()") || !strings.Contains(cd, "chiudiProcessoHwinfoDiTasso(q)") {
		t.Error("chiudiHwinfoDiTassoDa: solo il processo riconosciuto")
	}
	// ogni openUser di HWiNFO passa da apriHwinfoComeUtente (nessun segnaHwinfoAperto solo col percorso)
	for _, f := range []string{"sensori_avvio_windows.go", "hwinfo_auto_windows.go"} {
		if strings.Contains(g5leggi(t, f), "segnaHwinfoAperto(p)") {
			t.Errorf("%s: segnaHwinfoAperto con il solo percorso", f)
		}
	}
	if regexp.MustCompile(`openUser\(p, ""\)`).FindAllStringIndex(g5leggi(t, "sensori_avvio_windows.go"), -1) != nil {
		t.Error("sensori_avvio_windows.go: HWiNFO aperto con openUser senza ricordare il processo")
	}
}

// G6-03: niente permessi in eccesso su token e processi.
func TestG6PermessiMinimi(t *testing.T) {
	troppo := regexp.MustCompile(`TOKEN_DUPLICATE|TOKEN_ALL_ACCESS|PROCESS_ALL_ACCESS|PROCESS_VM_WRITE|PROCESS_CREATE_THREAD|PROCESS_DUP_HANDLE`)
	fs, _ := os.ReadDir(".")
	for _, f := range fs {
		if !strings.HasSuffix(f.Name(), ".go") || strings.HasSuffix(f.Name(), "_test.go") {
			continue
		}
		src := g5leggi(t, f.Name())
		if f.Name() == "sensori_avvio_windows.go" {
			// G7-02: TOKEN_DUPLICATE serve SOLO in tokenExplorerDi (SHGetKnownFolderPath con un token primario)
			src = strings.Replace(src, "windows.TOKEN_QUERY|windows.TOKEN_IMPERSONATE|windows.TOKEN_DUPLICATE, &tok)", "", 1)
		}
		for _, m := range troppo.FindAllString(src, -1) {
			if f.Name() == "sensori_avvio_windows.go" && m == "TOKEN_DUPLICATE" && !strings.Contains(src, "windows.TOKEN_DUPLICATE") {
				continue // solo nel commento che spiega il perché
			}
			t.Errorf("%s: %s non serve", f.Name(), m)
		}
	}
	s := g5funzione(t, g5leggi(t, "sensori_avvio_windows.go"), "tokenExplorerDi")
	if strings.Count(s, "windows.OpenProcessToken(") != 1 || !strings.Contains(s, "windows.OpenProcessToken(h, windows.TOKEN_QUERY|windows.TOKEN_IMPERSONATE|windows.TOKEN_DUPLICATE, &tok)") {
		t.Error("tokenExplorerDi: TOKEN_QUERY, TOKEN_IMPERSONATE e TOKEN_DUPLICATE (G7-02), niente altro")
	}
}

// G6-04: il messaggio del file di prova rimasto dice il vero e Tasso lo toglie anche al prossimo avvio.
func TestG6FileDiProvaRimasto(t *testing.T) {
	s := g5leggi(t, "hwinfo_admin_windows.go")
	if strings.Contains(s, "lo toglie la prossima volta") || !strings.Contains(s, "prova a toglierlo al prossimo avvio di Tasso") {
		t.Error("msgSistemaRimasta: deve dire quando si toglie davvero")
	}
	f := g5funzione(t, s, "togliCopiaRimasta")
	for _, w := range []string{"elevato()", "protettoAdmin(dir)", "èLink(fi)", "hwCopiaMu.Lock()", "togliCopiaHwinfo(dir)"} {
		if !strings.Contains(f, w) {
			t.Errorf("togliCopiaRimasta: manca %q", w)
		}
	}
	if !strings.Contains(g5leggi(t, "main.go"), "go togliCopiaRimasta()") {
		t.Error("main.go: togliCopiaRimasta all'avvio")
	}
}

// G6-05: le date nel futuro di caffè, voto e novità si correggono e si salvano (all'avvio e prima di decidere).
func TestG6DateFutureSalvate(t *testing.T) {
	if !strings.Contains(g5leggi(t, "settings.go"), "sistemaDateFuture(&settings, time.Now(), true)") {
		t.Error("settings.go: date future da correggere all'avvio")
	}
	if !strings.Contains(g5funzione(t, g5leggi(t, "caffe.go"), "caffeDaMostrare"), "dateFutureSistemate()") {
		t.Error("caffeDaMostrare: dateFutureSistemate")
	}
	v := g5leggi(t, "voto.go")
	if !strings.Contains(g5funzione(t, v, "votoDaMostrare"), "dateFutureSistemate()") {
		t.Error("votoDaMostrare: dateFutureSistemate")
	}
	// giro 8: sistemaDateFuture si prova sul comportamento (TestG8SistemaDateFuture), non sul testo
}
