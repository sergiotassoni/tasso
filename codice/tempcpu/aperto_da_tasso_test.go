package tempcpu

import (
	"testing"
	"time"
)

// giro 6 (G6-02): Tasso riconosce solo il processo HWiNFO che ha avviato lui (PID + ora di avvio +
// percorso) e lo dimentica quando finisce; un HWiNFO riaperto dall'utente dallo stesso Desktop non è suo.
func TestG6ApertoDaTasso(t *testing.T) {
	desk := `C:\Users\Sergio\Desktop\HWiNFO\HWiNFO64.exe`
	t0 := time.Date(2026, 12, 10, 21, 0, 0, 0, time.UTC)
	suo := Processo{PID: 4100, Creato: t0.Add(300 * time.Millisecond), Percorso: desk}

	// avvio diretto (CreateProcess): il processo si sa subito
	a := ApertoDaTasso{Percorso: desk, Chiesto: t0, Proc: suo}
	if !a.Aggiorna([]Processo{suo}, t0.Add(time.Hour)).DiTasso(suo) {
		t.Fatal("il processo avviato da Tasso è suo finché è acceso")
	}
	maiusc := suo
	maiusc.Percorso = `c:\users\sergio\desktop\hwinfo\HWINFO64.EXE`
	if !a.DiTasso(maiusc) {
		t.Error("stesso file con maiuscole diverse: è lo stesso processo")
	}

	// l'utente lo chiude: il ricordo si azzera
	a2 := a.Aggiorna(nil, t0.Add(time.Minute))
	if a2.Percorso != "" || a2.Riconosciuto() {
		t.Fatalf("processo finito: ricordo da azzerare, ho %+v", a2)
	}
	// e lo riapre lui dallo stesso Desktop: non è di Tasso (anche ricontrollato col ricordo vecchio)
	mio := Processo{PID: 5200, Creato: t0.Add(10 * time.Minute), Percorso: desk}
	if a2.DiTasso(mio) || a2.Aggiorna([]Processo{mio}, t0.Add(11*time.Minute)).DiTasso(mio) {
		t.Error("HWiNFO riaperto dall'utente: mai di Tasso")
	}
	if a.DiTasso(mio) {
		t.Error("stesso percorso ma altro processo: non è di Tasso")
	}

	// PID riusato da Windows per un altro HWiNFO con un'altra ora di avvio
	riusato := Processo{PID: suo.PID, Creato: t0.Add(2 * time.Hour), Percorso: desk}
	if a.DiTasso(riusato) {
		t.Error("PID riusato (ora di avvio diversa): non è di Tasso")
	}
	if got := a.Aggiorna([]Processo{riusato}, t0.Add(2*time.Hour)); got.Percorso != "" {
		t.Error("il processo di Tasso è finito (al suo PID c'è un altro): ricordo da azzerare")
	}
	// stesso PID e ora, ma un altro file
	altro := Processo{PID: suo.PID, Creato: suo.Creato, Percorso: `C:\Users\Sergio\Downloads\HWiNFO64.exe`}
	if a.DiTasso(altro) {
		t.Error("percorso diverso: non è di Tasso")
	}
	// ora di avvio non letta: mai di Tasso
	senzaOra := Processo{PID: 4100, Percorso: desk}
	if (ApertoDaTasso{Percorso: desk, Chiesto: t0, Proc: senzaOra}).DiTasso(senzaOra) {
		t.Error("senza ora di avvio non si riconosce niente")
	}
	if (ApertoDaTasso{}).DiTasso(suo) {
		t.Error("ricordo vuoto: niente è di Tasso")
	}
}

// avvio con openUser (doppio clic, richiesta di Windows): il processo si riconosce dopo, ed è solo uno
// partito DOPO che Tasso l'ha chiesto. Un HWiNFO dell'utente acceso da prima non diventa di Tasso.
func TestG6ApertoDaTassoConDoppioClic(t *testing.T) {
	desk := `C:\Users\Sergio\Desktop\HWiNFO64.exe`
	t0 := time.Date(2026, 12, 10, 21, 0, 0, 0, time.UTC)
	a := ApertoDaTasso{Percorso: desk, Chiesto: t0}
	utentePrima := Processo{PID: 900, Creato: t0.Add(-5 * time.Minute), Percorso: desk}
	if got := a.Aggiorna([]Processo{utentePrima}, t0.Add(2*time.Second)); got.Riconosciuto() {
		t.Fatal("un HWiNFO acceso prima della richiesta di Tasso non è di Tasso")
	}
	altroPosto := Processo{PID: 901, Creato: t0.Add(time.Second), Percorso: `D:\Strumenti\HWiNFO64.exe`}
	if got := a.Aggiorna([]Processo{altroPosto}, t0.Add(2*time.Second)); got.Riconosciuto() {
		t.Fatal("un HWiNFO da un'altra cartella non è quello avviato da Tasso")
	}
	// HWiNFO parte dopo il Sì alla richiesta di Windows (20 s)
	suo := Processo{PID: 4100, Creato: t0.Add(20 * time.Second), Percorso: desk}
	dopo := Processo{PID: 4200, Creato: t0.Add(40 * time.Second), Percorso: desk}
	got := a.Aggiorna([]Processo{utentePrima, dopo, suo, altroPosto}, t0.Add(45*time.Second))
	if !got.Riconosciuto() || !got.DiTasso(suo) || got.DiTasso(dopo) || got.DiTasso(utentePrima) {
		t.Fatalf("deve riconoscere il primo partito dopo la richiesta: %+v", got)
	}
	// margine dell'orologio: registrato mezzo secondo prima di Chiesto
	quasi := Processo{PID: 4300, Creato: t0.Add(-500 * time.Millisecond), Percorso: desk}
	if !a.Aggiorna([]Processo{quasi}, t0.Add(time.Second)).DiTasso(quasi) {
		t.Error("mezzo secondo prima (orologio): è quello avviato da Tasso")
	}
	// non è partito (richiesta di Windows negata): si aspetta, poi si dimentica
	if got := a.Aggiorna(nil, t0.Add(time.Minute)); got.Percorso == "" {
		t.Error("prima di AttesaRiconosci si aspetta ancora")
	}
	if got := a.Aggiorna(nil, t0.Add(AttesaRiconosci+time.Second)); got.Percorso != "" {
		t.Error("dopo AttesaRiconosci il ricordo si azzera")
	}
	// non riconosciuto: DiTasso è sempre falso
	if a.DiTasso(suo) {
		t.Error("finché non è riconosciuto non è di Tasso")
	}
}

// giro 6 (G6-01): dopo i pulsanti la copia si riapre subito se Tasso ha chiuso HWiNFO, a prescindere
// dall'interruttore "Avvia HWiNFO da solo" (che RiapriDopoCopia non riceve nemmeno).
func TestG6RiapriDopoCopia(t *testing.T) {
	casi := []struct {
		chiuso, copia, fermo, vuole bool
	}{
		{true, true, false, true},
		{false, true, false, false}, // HWiNFO non era aperto (o era dell'utente): niente
		{true, false, false, false}, // nessuna copia da aprire
		{true, true, true, false},   // "Togli Tasso dal PC" in corso
	}
	for _, c := range casi {
		if got := RiapriDopoCopia(c.chiuso, c.copia, c.fermo); got != c.vuole {
			t.Errorf("RiapriDopoCopia(%v, %v, %v) = %v, voglio %v", c.chiuso, c.copia, c.fermo, got, c.vuole)
		}
	}
}
