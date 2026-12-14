package installa

import (
	"path/filepath"
	"testing"
)

// L'installatore non crea l'attività "Apri Tasso": la rinnova solo se c'è già.
func TestAttivitaApriSoloSeGiaPresente(t *testing.T) {
	sys := filepath.Join("C:", "Windows", "System32")
	sid := "S-1-5-21-1-2-3-1001"
	atteso := filepath.Join(sys, "Tasks", "Tasso", "Apri Tasso "+sid)
	if f := FileAttivitaApri(sys, sid); f != atteso {
		t.Fatalf("file attività: %q", f)
	}
	visti := map[string]bool{}
	nessuna := func(p string) bool { visti[p] = true; return false }
	if AttivitaApriGiaPresente(sys, sid, nessuna) {
		t.Fatal("senza attività non deve prepararla")
	}
	if !visti[atteso] {
		t.Fatal("non ha guardato il file giusto")
	}
	presente := func(p string) bool { return p == atteso }
	if !AttivitaApriGiaPresente(sys, sid, presente) {
		t.Fatal("con l'attività già presente deve rinnovarla")
	}
	for _, s := range []string{"", "S-1-", `S-1-5-21-1\..\x`, "S-1-5-21 1", "X-1-5-21"} {
		if AttivitaApriGiaPresente(sys, s, func(string) bool { return true }) {
			t.Fatalf("SID non valido accettato: %q", s)
		}
	}
	if AttivitaApriGiaPresente("", sid, func(string) bool { return true }) || AttivitaApriGiaPresente(sys, sid, nil) {
		t.Fatal("senza cartella di sistema o senza controllo: niente")
	}
}
