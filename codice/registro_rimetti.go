package main

// fin331-17: la traccia scritta per chi deve capire, dopo, cosa ha fatto Tasso sul PC.
// logs\rimetti.txt: una riga con data per ogni "Rimetti tutto com'era", "Rimetti" di una sola
// cosa, "Rimetti" di Ottimizza tutto e "Togli Tasso dal PC", con i messaggi e l'esito.
// Stessa regola di avvio.txt: oltre i 64 KB il file diventa .old (non si perde la storia).
// Qui non vanno mai password, PIN o chiavi: solo i testi che la finestra mostra già.

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// limiteRegistroBreve: oltre questa misura avvio.txt e rimetti.txt diventano .old.
const limiteRegistroBreve = 64 << 10

// giraRegistroBreve: se p supera i 64 KB lo rinomina in p.old (quello .old di prima si sostituisce).
func giraRegistroBreve(p string) {
	if fi, err := os.Lstat(p); err == nil && fi.Size() > limiteRegistroBreve && !èLink(fi) {
		_ = togliFileApp(p + ".old")
		_ = rinominaApp(p, p+".old")
	}
}

// righeRegistroRimetti: le righe da scrivere (pura, provata nei test): intestazione con data,
// cosa e esito, poi un messaggio per riga, rientrato. Il segno di avviso di "Togli Tasso" diventa ⚠.
func righeRegistroRimetti(ora time.Time, cosa string, ok bool, msgs []string) string {
	esito := "ok"
	if !ok {
		esito = "NON tutto"
	}
	var b strings.Builder
	b.WriteString(ora.Format("02/01/2006 15:04:05") + "  " + cosa + "  → " + esito + "\r\n")
	for _, m := range msgs {
		m = strings.ReplaceAll(m, avvisoTogli, "⚠ ")
		m = strings.Join(strings.Fields(strings.ReplaceAll(m, "\x00", " ")), " ")
		if m == "" {
			continue
		}
		if r := []rune(m); len(r) > 600 {
			m = string(r[:600]) + "…"
		}
		b.WriteString("     " + m + "\r\n")
	}
	return b.String()
}

// scriviRimetti: aggiunge un blocco in logs\rimetti.txt. Non ferma mai niente se non riesce.
func scriviRimetti(cosa string, ok bool, msgs []string) {
	if appDir == "" {
		return
	}
	defer func() { _ = recover() }()
	_ = creaCartellaApp(filepath.Join(appDir, "logs"))
	p := filepath.Join(appDir, "logs", "rimetti.txt")
	giraRegistroBreve(p)
	f, err := apriLogApp(p, os.O_WRONLY|os.O_CREATE|os.O_APPEND) // sicuro_scrittura.go: niente giunzioni
	if err != nil {
		return
	}
	defer f.Close()
	// V1 (3.3.3): come aggiornamenti.txt e sensori.txt, niente cartella e nome dell'utente (la copia va
	// in Documenti con "Togli Tasso")
	_, _ = f.WriteString(senzaDatiUtente(righeRegistroRimetti(time.Now(), cosa, ok, msgs)))
}

// ---------------- fin331-17 (10): le cartelle backup e backup-registro non crescono per sempre ----------------

// backupDaTenere: quante copie (per cartella) restano sempre, le più nuove.
const backupDaTenere = 30

// copiaBackup: un file di backup (le coppie .reg/.cmd con lo stesso nome contano come una copia).
type copiaBackup struct {
	base   string    // nome senza estensione, es. viste-cartelle_20261126_101500
	gruppo string    // la cosa salvata, es. "viste cartelle"
	t      time.Time // data nel nome (o del file)
}

// backupDaTogliere (pura): i nomi base da togliere. Restano sempre: le 30 più nuove, la più nuova e
// la più vecchia di ogni cosa salvata (la più vecchia ha i valori di prima di Tasso, la più nuova è
// l'ultima riparazione) e tutto quello che ha meno di 30 giorni.
func backupDaTogliere(l []copiaBackup, ora time.Time) []string {
	if len(l) <= backupDaTenere {
		return nil
	}
	ord := append([]copiaBackup(nil), l...)
	sort.Slice(ord, func(i, j int) bool { return ord[i].t.After(ord[j].t) })
	tieni := map[string]bool{}
	for i, c := range ord {
		if i < backupDaTenere || ora.Sub(c.t) < 30*24*time.Hour {
			tieni[c.base] = true
		}
	}
	nuova, vecchia := map[string]copiaBackup{}, map[string]copiaBackup{}
	for _, c := range ord {
		if n, ok := nuova[c.gruppo]; !ok || c.t.After(n.t) {
			nuova[c.gruppo] = c
		}
		if v, ok := vecchia[c.gruppo]; !ok || c.t.Before(v.t) {
			vecchia[c.gruppo] = c
		}
	}
	for _, c := range nuova {
		tieni[c.base] = true
	}
	for _, c := range vecchia {
		tieni[c.base] = true
	}
	var out []string
	for _, c := range ord {
		if !tieni[c.base] {
			out = append(out, c.base)
			tieni[c.base] = true // una volta sola
		}
	}
	return out
}

// potaBackup: all'avvio, toglie dalle cartelle backup e backup-registro le copie in più (solo .reg e
// .cmd di Tasso, dalla radice aperta: niente giunzioni).
func potaBackup() {
	defer guard("potaBackup")
	for _, dir := range []string{filepath.Join(appDir, "backup"), filepath.Join(appDir, "backup-registro")} {
		voci, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		visti := map[string]bool{}
		var l []copiaBackup
		for _, v := range voci {
			ext := strings.ToLower(filepath.Ext(v.Name()))
			if !v.Type().IsRegular() || (ext != ".reg" && ext != ".cmd") {
				continue
			}
			base := strings.TrimSuffix(v.Name(), filepath.Ext(v.Name()))
			if visti[base] {
				continue
			}
			visti[base] = true
			gruppo, t := nomeEDataUndo(base)
			if t.IsZero() {
				fi, err := v.Info()
				if err != nil {
					continue
				}
				t = fi.ModTime()
			}
			l = append(l, copiaBackup{base: base, gruppo: strings.ToLower(gruppo), t: t})
		}
		for _, b := range backupDaTogliere(l, time.Now()) {
			for _, ext := range []string{".reg", ".cmd"} {
				p := filepath.Join(dir, b+ext)
				if _, err := os.Lstat(p); err == nil {
					_ = togliFileApp(p)
				}
			}
		}
	}
}
