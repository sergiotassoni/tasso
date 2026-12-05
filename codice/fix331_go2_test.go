package main

// fix331-go2: prove delle correzioni (fin331-17, fin331-10, fin331-15). Girano anche su Linux in /tmp/fixgo2-puri.

import (
	"crypto/x509"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestGo2RigheRimetti(t *testing.T) {
	r := righeRegistroRimetti(time.Date(2026, 12, 5, 18, 0, 0, 0, time.Local), "Togli Tasso", false, []string{avvisoTogli + "Non sono riuscito\x00 a", "", strings.Repeat("è", 700)})
	if !strings.Contains(r, "05/12/2026 18:00:00  Togli Tasso  → NON tutto\r\n") || !strings.Contains(r, "     ⚠ Non sono riuscito a\r\n") || strings.Contains(r, "\x00") {
		t.Fatalf("%q", r)
	}
	if !strings.Contains(r, strings.Repeat("è", 600)+"…") || strings.Contains(r, strings.Repeat("è", 601)) {
		t.Fatal("taglio a 600 caratteri")
	}
}

func TestGo2BackupDaTogliere(t *testing.T) {
	ora := time.Date(2026, 12, 5, 0, 0, 0, 0, time.Local)
	var l []copiaBackup
	// 40 riparazioni "viste cartelle" vecchie (una al giorno da 200 giorni fa) + 1 "mouse" vecchissima
	for i := 0; i < 40; i++ {
		tt := ora.AddDate(0, 0, -200+i)
		l = append(l, copiaBackup{base: fmt.Sprintf("viste-cartelle_%s", tt.Format("20060102_150405")), gruppo: "viste cartelle", t: tt})
	}
	l = append(l, copiaBackup{base: "mouse_20250101_100000", gruppo: "mouse", t: ora.AddDate(-1, 0, 0)})
	via := backupDaTogliere(l, ora)
	// restano: le 30 più nuove + la più vecchia di viste cartelle + mouse (unica) → via 41-32 = 9
	if len(via) != 9 {
		t.Fatalf("via %d: %v", len(via), via)
	}
	for _, v := range via {
		if v == l[0].base || v == "mouse_20250101_100000" || v == l[39].base {
			t.Fatalf("tolta una da tenere: %s", v)
		}
	}
	// recenti (meno di 30 giorni): mai
	var r []copiaBackup
	for i := 0; i < 50; i++ {
		tt := ora.Add(-time.Duration(i) * time.Hour)
		r = append(r, copiaBackup{base: fmt.Sprint("x_", i), gruppo: "x", t: tt})
	}
	if v := backupDaTogliere(r, ora); len(v) != 0 {
		t.Fatalf("recenti tolte: %v", v)
	}
	if v := backupDaTogliere(l[:30], ora); v != nil {
		t.Fatal("30 o meno: niente")
	}
}

func TestGo2NomeUndoOttimizza(t *testing.T) {
	n, tt := nomeEDataUndo("ottimizza-tutto_20261205_101500")
	if n != "ottimizza tutto" || tt.IsZero() {
		t.Fatalf("%q %v", n, tt)
	}
}

func TestGo2Ritorno(t *testing.T) {
	c, r, ok := percorsiRitorno(`C:\Program Files\Tasso\Tasso.old.exe`)
	if !ok || c != `C:\Program Files\Tasso\Tasso.exe` || r != `C:\Program Files\Tasso\Tasso.rotto.exe` {
		t.Fatal(c, r, ok)
	}
	if _, _, ok := percorsiRitorno(`C:\x\Tasso.exe`); ok {
		t.Fatal("solo .old.exe")
	}
	if !prontoPer([]byte("1234\r\n"), 1234) || prontoPer([]byte("12345"), 1234) {
		t.Fatal("pronto")
	}
}

func TestGo2BloccoSessione(t *testing.T) {
	b := make([]byte, 20)
	b[0] = 1
	b[12] = 0 // SessionState (WTSActive = 0): non conta
	if !statoBloccoSessione(b) {
		t.Fatal("flags 0 = bloccata")
	}
	b[16] = 1
	if statoBloccoSessione(b) {
		t.Fatal("flags 1 = sbloccata")
	}
	for i := 16; i < 20; i++ {
		b[i] = 0xFF
	}
	if statoBloccoSessione(b) || statoBloccoSessione(b[:16]) {
		t.Fatal("non si sa / corto")
	}
}

func TestGo2ArgomentiCrash(t *testing.T) {
	if g := argomentiPerCrash([]string{"--auto=3", `C:\x`, "--scheduled", "--min"}); g != " (--auto=3 --scheduled --min)" {
		t.Fatal(g)
	}
	if argomentiPerCrash(nil) != "" {
		t.Fatal("vuoto")
	}
}

func TestGo2Orologio(t *testing.T) {
	e := &url.Error{Op: "Get", URL: "https://x", Err: fmt.Errorf("tls: %w", x509.CertificateInvalidError{Reason: x509.Expired})}
	if !orologioSbagliato(e) {
		t.Fatal("scaduto non riconosciuto")
	}
	if orologioSbagliato(fmt.Errorf("dial tcp: no such host")) || orologioSbagliato(nil) {
		t.Fatal("rete normale")
	}
	if orologioSbagliato(x509.CertificateInvalidError{Reason: x509.NameMismatch}) {
		t.Fatal("altro motivo")
	}
}
