package promemoria

// Voto (3.3.2, Sergio): una finestrella con 3 faccine e una nota facoltativa, tipo Discord.
// Qui solo le date e il testo che parte, così si provano anche su Linux. Gioco, Boost, pulizie e
// finestre già aperte li controlla Tasso (voto.go).
//
// Regole del calendario:
//   - mai dopo "Non chiedermelo più";
//   - mai nei primi 7 giorni dall'installazione;
//   - mai lo stesso giorno del caffè o della domanda dopo la prima pulizia;
//   - mai più di una volta ogni 30 giorni;
//   - di solito dopo un aggiornamento: la versione nuova si usa da almeno 3 giorni e per lei non si è
//     ancora chiesto (una volta per versione);
//   - se non arrivano aggiornamenti, al massimo una volta ogni 90 giorni.

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	VotoMinGiorni   = 30  // mai più spesso di così
	VotoMaxGiorni   = 90  // senza aggiornamenti, al massimo ogni 90 giorni
	VotoProvaGiorni = 3   // la versione nuova si usa da almeno 3 giorni
	VotoNotaMax     = 300 // caratteri della nota
)

// VotoStato: quello che serve per decidere. Le date sono "AAAA-MM-GG" ("" = mai / non si sa).
type VotoStato struct {
	Ultimo       string // l'ultima volta che la finestrella si è vista (o si è votato)
	Versione     string // la versione per cui si è già chiesto/votato
	VersioneOra  string // la versione di Tasso adesso
	VersioneDal  string // il giorno in cui si è aperta per la prima volta la versione di adesso
	Installato   string // il giorno dell'installazione
	Caffe        string // l'ultima volta del promemoria del caffè
	PrimaPulizia string // il giorno della domanda dopo la prima pulizia
	Mai          bool   // "Non chiedermelo più"
}

// giorni: quanti giorni da d a oggi (false se d è vuota, rovinata o nel futuro).
func giorni(d string, oggi time.Time) (int, bool) {
	t, ok := giorno(d)
	if !ok {
		return 0, false
	}
	o, _ := giorno(oggi.Format("2006-01-02"))
	n := int(o.Sub(t).Hours() / 24)
	if n < 0 {
		return n, false
	}
	return n, true
}

// VotoDovuto: si può mostrare la finestrella del voto oggi. Nel dubbio (date rovinate) no: meglio una
// domanda in meno che una di troppo. Giro 6 (G6-05): una data nel futuro vale come oggi (NonFutura).
func VotoDovuto(s VotoStato, oggi time.Time) bool {
	if s.Mai {
		return false
	}
	// giro 6 (G6-05): le date nel futuro (orologio avanti) valgono come oggi
	for _, d := range []*string{&s.Ultimo, &s.VersioneDal, &s.Installato} {
		*d, _ = NonFutura(*d, oggi)
	}
	ins, ok := giorni(s.Installato, oggi)
	if !ok || ins < AttesaGiorni {
		return false
	}
	o := Oggi(oggi)
	if s.Caffe == o || s.PrimaPulizia == o {
		return false
	}
	// ultima volta: rovinata o vuota vale come "mai chiesto" (nel futuro è già diventata oggi)
	ult, ultOk := giorni(s.Ultimo, oggi)
	if ultOk && ult < VotoMinGiorni {
		return false
	}
	// dopo un aggiornamento: versione nuova, usata da almeno 3 giorni
	if v := strings.TrimSpace(s.VersioneOra); v != "" && v != strings.TrimSpace(s.Versione) {
		if d, ok := giorni(s.VersioneDal, oggi); ok && d >= VotoProvaGiorni {
			return true
		}
	}
	// senza aggiornamenti: ogni 90 giorni (contati dall'installazione se non si è mai chiesto)
	if ultOk {
		return ult >= VotoMaxGiorni
	}
	return ins >= VotoMaxGiorni
}

// Le 3 faccine: l'id che arriva dalla pagina e il segno che va nel testo per Sergio.
var VotoFacce = map[string]string{"giu": "😞", "meh": "😐", "su": "😀"}

var votoLingue = map[string]bool{"it": true, "en": true, "de": true, "fr": true, "es": true}

// VotoNota: la nota pulita (spazi ai lati, caratteri strani via). Errore se è troppo lunga.
func VotoNota(nota string) (string, error) {
	nota = strings.ToValidUTF8(nota, "")
	nota = strings.Map(func(r rune) rune {
		if r == '\n' {
			return r
		}
		if r == '\r' || r == '\t' {
			return ' '
		}
		if r < 32 || r == 127 || (r >= 0x200B && r <= 0x200F) || (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) {
			return -1
		}
		return r
	}, nota)
	nota = strings.TrimSpace(nota)
	if utf8.RuneCountInString(nota) > VotoNotaMax {
		return "", fmt.Errorf("La nota è troppo lunga: al massimo 300 caratteri.")
	}
	return nota, nil
}

// VotoCampi: i soli campi che partono verso la cassetta (/v1/messaggio, tipo "commento"). Il testo
// comincia con "[VOTO 😀]" così Sergio lo riconosce subito. Niente nome, niente email, niente dati del PC.
func VotoCampi(faccia, nota, versione, lingua string) (map[string]string, error) {
	segno, ok := VotoFacce[faccia]
	if !ok {
		return nil, fmt.Errorf("Scegli una faccina.")
	}
	nota, err := VotoNota(nota)
	if err != nil {
		return nil, err
	}
	if !votoLingue[lingua] {
		lingua = "it"
	}
	testo := "[VOTO " + segno + "]"
	if nota != "" {
		testo += " " + nota
	}
	return map[string]string{
		"kind":    "commento",
		"text":    testo,
		"version": strings.TrimSpace(versione),
		"lang":    lingua,
	}, nil
}

// VotoCorpo: il corpo della richiesta (multipart, come Scrivici) con i soli campi di VotoCampi.
func VotoCorpo(faccia, nota, versione, lingua string) ([]byte, string, error) {
	campi, err := VotoCampi(faccia, nota, versione, lingua)
	if err != nil {
		return nil, "", err
	}
	chiavi := make([]string, 0, len(campi))
	for k := range campi {
		chiavi = append(chiavi, k)
	}
	sort.Strings(chiavi)
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	for _, k := range chiavi {
		if err := mw.WriteField(k, campi[k]); err != nil {
			return nil, "", err
		}
	}
	if err := mw.Close(); err != nil {
		return nil, "", err
	}
	return b.Bytes(), mw.FormDataContentType(), nil
}
