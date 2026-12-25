package main

// Test del lotto E2 (correzioni 3.3.3).

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// P76: proCertum SmartSign / SimplySign esclusi di base, finché l'utente non rimette la spunta.
func TestE2_P76FirmaEsclusaDiBase(t *testing.T) {
	if !updFirma("proCertum SmartSign", "Certum.proCertumSmartSign") || !updFirma("SimplySign Desktop", "") || updFirma("Mozilla Firefox", "Mozilla.Firefox") {
		t.Fatal("riconoscimento del programma per la firma sbagliato")
	}
	updFirmaRicorda([]string{"certum.procertumsmartsign"})
	defer updFirmaRicorda(nil)
	if !updEsclusoDiBase(nil, "Certum.proCertumSmartSign") {
		t.Fatal("il programma per la firma deve essere escluso di base")
	}
	if updEsclusoDiBase([]string{"+:certum.procertumsmartsign"}, "Certum.proCertumSmartSign") {
		t.Fatal("con la spunta rimessa dall'utente si aggiorna")
	}
	if updEsclusoDiBase(nil, "Mozilla.Firefox") {
		t.Fatal("gli altri programmi non sono esclusi")
	}
	// rimettere la spunta: "+:id" nell'elenco; toglierla di nuovo: via "+:id"
	l := updEsclusiCambia(nil, []string{"+:certum.procertumsmartsign"}, true)
	if len(l) != 1 || !strings.HasPrefix(l[0], "+:") {
		t.Fatalf("chiave +: non salvata: %v", l)
	}
}

// P35: dopo un errore 1 h, poi 3 h, poi l'intervallo scelto; con il 429 quanto chiede Discord.
func TestE2_P35AttesaDiscord(t *testing.T) {
	ev := 6 * time.Hour
	if discordAttesa(1, ev, errors.New("x")) != time.Hour || discordAttesa(2, ev, errors.New("x")) != 3*time.Hour || discordAttesa(3, ev, errors.New("x")) != ev {
		t.Fatal("attese sbagliate")
	}
	if discordAttesa(1, ev, errDiscordAspetta{d: 30 * time.Second}) != time.Minute || discordAttesa(4, ev, errDiscordAspetta{d: 2 * time.Hour}) != 2*time.Hour {
		t.Fatal("Retry-After non rispettato")
	}
}

// C1A-14 + C2A-3: niente usura per chiavette e schede.
func TestE2_DiscoEsterno(t *testing.T) {
	for _, b := range []string{"USB", "sd", "7", "13"} {
		if !discoEsterno(b) {
			t.Fatal(b)
		}
	}
	for _, b := range []string{"NVMe", "SATA", "17", ""} {
		if discoEsterno(b) {
			t.Fatal(b)
		}
	}
}

// T1-N14: la cartella lavoro\telecomando fra quelle "mai"; C2B-6-E2: le cartelle .old di Windows Update ammesse.
func TestE2_AmmessiTelecomandoEOld(t *testing.T) {
	// 3.3.4: nelle prove le cartelle di Windows non sono state chieste (cartelleVere vuoto) e l'elenco
	// usciva senza quelle di Windows: le metto come fa cancella_sicura_test.go
	vecchie := cartelleVere
	defer func() { cartelleVere = vecchie }()
	if cartelleVere.Win == "" {
		cartelleVere.Win = `C:\Windows`
	}
	a := elencoAmmessi()
	tel := filepath.Join(cartellaTasso(), "lavoro", "telecomando")
	trovato := false
	for _, m := range a.mai {
		if strings.EqualFold(m, tel) {
			trovato = true
		}
	}
	if !trovato {
		t.Fatal("lavoro\\telecomando non è fra le cartelle mai da cancellare")
	}
	if percorsoAmmesso(filepath.Join(tel, "telefoni.json"), a) {
		t.Fatal("un file del Telecomando risulta cancellabile")
	}
	old := 0
	for _, i := range a.intere {
		if strings.HasSuffix(strings.ToLower(i), `\softwaredistribution.old`) || strings.HasSuffix(strings.ToLower(i), `\system32\catroot2.old`) {
			old++
		}
	}
	if old < 2 {
		t.Fatalf("cartelle .old di Windows Update non ammesse (%d)", old)
	}
}

// G1-N5: i pezzi dell'ID, non l'inizio del testo.
func TestE2_AmdIDCombacia(t *testing.T) {
	pnp := `PCI\VEN_1002&DEV_73BF&SUBSYS_23181002&REV_C1\6&1A2B3C&0&00000019`
	for hw, want := range map[string]bool{`PCI\VEN_1002&DEV_73BF`: true, `PCI\VEN_1002&DEV_73BF&REV_C1`: true, `PCI\VEN_1002&DEV_73BF&REV_C0`: false, `PCI\VEN_1002&DEV_73B`: false, `PCI\VEN_1002`: false, `PCI\VEN_1002&DEV_73BF&SUBSYS_11111002`: false} {
		if amdIDCombacia(pnp, hw) != want {
			t.Error(hw)
		}
	}
}

// C2A-4 e G3-6: i pezzi del percorso e delle chiavi.
func TestE2_PezziSicuri(t *testing.T) {
	for k, w := range map[string]bool{`HKEY_CURRENT_USER\SOFTWARE\\Microsoft`: false, `HKEY_LOCAL_MACHINE\SOFTWARE\\Classes`: false, `HKEY_CURRENT_USER\SOFTWARE\Foo\Bar`: true, `HKEY_CURRENT_USER\SOFTWARE\Microsoft.`: false, `HKEY_CURRENT_USER\SOFTWARE\Foo \x`: false} {
		if safeRegKey(k) != w {
			t.Error(k)
		}
	}
	for p, w := range map[string]bool{`C:\Users\a\foto..jpg`: true, `C:\Users\a\Relazione... finale.docx`: true, `C:\a\..\b`: false, `C:\Program Files\Microsoft `: false, `C:\Program Files\Microsoft.`: false} {
		if pezziPercorsoSicuri(p) != w {
			t.Error(p)
		}
	}
}

// P37: percorsi lunghi.
func TestE2_PercorsoLungo(t *testing.T) {
	if percorsoLungo(`C:\a\b`) != `\\?\C:\a\b` || percorsoLungo(`\\server\x`) != `\\server\x` || percorsoLungo(`relativo`) != `relativo` {
		t.Fatal(percorsoLungo(`C:\a\b`))
	}
}

// G3-8: l'indirizzo mailto: codificato resta sotto i 1.800 caratteri.
func TestE2_MailtoCorto(t *testing.T) {
	u := mailtoFeedback("problema", strings.Repeat("perché è così lento ", 100), "Windows 11")
	if len(u) > 1800 || !strings.Contains(u, "%E2%80%A6") {
		t.Fatal(len(u))
	}
	if strings.Contains(mailtoFeedback("problema", "ciao", "pc"), "%E2%80%A6") {
		t.Fatal("testo corto tagliato")
	}
}
