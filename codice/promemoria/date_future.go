package promemoria

import (
	"strconv"
	"strings"
	"time"
)

// Giro 7 (G7-04): come NonFutura, ma per un'ora precisa (data e ora salvate in un file: unix, RFC 3339).
// Un'ora dopo adesso (orologio avanti quando si è salvata) vale come adesso: true = cambiata, chi chiama
// la salva corretta, così le attese ("un giorno", "fino al prossimo riavvio", "7 giorni") ripartono da
// adesso e finiscono davvero, invece di restare ferme finché l'orologio arriva a quella data.
func OraNonFutura(t, adesso time.Time) (time.Time, bool) {
	if t.IsZero() || !t.After(adesso) {
		return t, false
	}
	return adesso, true
}

// UnixNonFutura: lo stesso per i secondi Unix (0 o negativo = non salvato: resta com'è).
func UnixNonFutura(n int64, adesso time.Time) (int64, bool) {
	if n <= 0 || n <= adesso.Unix() {
		return n, false
	}
	return adesso.Unix(), true
}

// EcoTentata (G7-04): il valore salvato "<sha256>|<ora unix>" dell'ultimo aggiornamento dell'ecosistema
// avviato. tentata = con QUESTO installatore (sha) ci si è provato meno di riprova fa. Un'ora nel futuro
// vale come adesso: nuova è il valore corretto da salvare ("" = niente da salvare).
func EcoTentata(salvata, sha string, adesso time.Time, riprova time.Duration) (tentata bool, nuova string) {
	s, quando, ok := strings.Cut(salvata, "|")
	if !ok || s == "" || s != sha {
		return false, ""
	}
	n, err := strconv.ParseInt(quando, 10, 64)
	if err != nil || n <= 0 {
		return false, ""
	}
	if m, cambiata := UnixNonFutura(n, adesso); cambiata {
		n, nuova = m, s+"|"+strconv.FormatInt(m, 10)
	}
	d := adesso.Sub(time.Unix(n, 0))
	return d >= 0 && d < riprova, nuova
}
