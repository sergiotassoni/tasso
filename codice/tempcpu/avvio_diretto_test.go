package tempcpu

import (
	"errors"
	"strings"
	"syscall"
	"testing"
	"time"
)

// G12-01: scelta del metodo, ordine dei passi (firma bloccata fino a dopo l'avvio) e righe del registro.

type provaAvvio struct {
	passi    []string
	registro []string
	segnati  []Processo
	diretti  []bool
}

func (p *provaAvvio) passiAvvio(come string, firmaErr error, dirErr error, utenteOk bool) PassiAvvio {
	return PassiAvvio{
		Come: come,
		Nome: `C:\Program Files\Tasso\strumenti\HWiNFO\HWiNFO64.exe`,
		Firma: func() (func(), error) {
			p.passi = append(p.passi, "firma")
			if firmaErr != nil {
				return nil, firmaErr
			}
			return func() { p.passi = append(p.passi, "libera") }, nil
		},
		Diretto: func() (Processo, error) {
			p.passi = append(p.passi, "shellexecute")
			if dirErr != nil {
				return Processo{}, dirErr
			}
			return Processo{PID: 4242, Creato: time.Unix(1000, 0), Percorso: "x"}, nil
		},
		Utente: func() bool {
			p.passi = append(p.passi, "openuser")
			return utenteOk
		},
		Segna: func(q Processo, d bool) {
			p.segnati = append(p.segnati, q)
			p.diretti = append(p.diretti, d)
		},
		Registro: func(s string) { p.registro = append(p.registro, s) },
	}
}

func TestG12MetodoAvvio(t *testing.T) {
	casi := []struct {
		come  string
		firma bool
		want  string
	}{
		{AvvioDiretto, true, MetodoShellAdmin},
		{AvvioDiretto, false, MetodoDoppioClic},
		{AvvioUtente, true, MetodoDoppioClic},
		{AvvioUtente, false, MetodoDoppioClic},
		{"", true, MetodoDoppioClic},
	}
	for _, c := range casi {
		if g := MetodoAvvio(c.come, c.firma); g != c.want {
			t.Errorf("MetodoAvvio(%q,%v) = %q, voglio %q", c.come, c.firma, g, c.want)
		}
	}
}

func TestG12AvvioDirettoRiuscito(t *testing.T) {
	var p provaAvvio
	ok, modo := AvviaHwinfo(p.passiAvvio(AvvioDiretto, nil, nil, true))
	if !ok || modo != AvvioDiretto {
		t.Fatalf("ok=%v modo=%q", ok, modo)
	}
	if got := strings.Join(p.passi, ","); got != "firma,shellexecute,libera" {
		t.Errorf("ordine dei passi %q: la firma deve restare bloccata fino a DOPO l'avvio, e niente openUser", got)
	}
	if len(p.segnati) != 1 || p.segnati[0].PID != 4242 || !p.diretti[0] {
		t.Errorf("il PID del processo avviato va ricordato (aperto_da_tasso): %+v", p.segnati)
	}
	if len(p.registro) != 1 || !strings.Contains(p.registro[0], "HWiNFO aperto da Tasso senza richiesta di Windows") {
		t.Errorf("registro: %q", p.registro)
	}
}

func TestG12AvvioDiretto740RipiegaConNumero(t *testing.T) {
	var p provaAvvio
	e := &ErrAvvio{Num: 740, Err: syscall.Errno(740)}
	ok, modo := AvviaHwinfo(p.passiAvvio(AvvioDiretto, nil, e, true))
	if !ok || modo != AvvioUtente {
		t.Fatalf("deve ripiegare sul doppio clic: ok=%v modo=%q", ok, modo)
	}
	if got := strings.Join(p.passi, ","); got != "firma,shellexecute,libera,openuser" {
		t.Errorf("ordine dei passi %q", got)
	}
	if len(p.registro) != 1 || !strings.Contains(p.registro[0], "errore 740: ") || !strings.Contains(p.registro[0], "uiAccess") ||
		!strings.Contains(p.registro[0], "lo apro come un doppio clic") {
		t.Errorf("registro senza numero e motivo: %q", p.registro)
	}
	if len(p.diretti) != 1 || p.diretti[0] {
		t.Errorf("con il ripiego il processo non è quello diretto: %v", p.diretti)
	}
}

func TestG12AvvioErroriVari(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{&ErrAvvio{Num: 1223, Err: errors.New("x")}, "errore 1223: annullato"},
		{&ErrAvvio{Num: 5, Err: errors.New("Accesso negato.")}, "errore 5: accesso negato"},
		{&ErrAvvio{Num: 9999, Err: errors.New("strano")}, "errore 9999: strano"},
		{&ErrAvvio{Err: errors.New("percorso non valido")}, "(percorso non valido)"},
		{errors.New("boh"), "(boh)"},
		{nil, "(errore sconosciuto)"},
	} {
		if r := RigaAvvioNonRiuscito(c.err); !strings.Contains(r, c.want) || !strings.HasPrefix(r, "avvio diretto di HWiNFO non riuscito") {
			t.Errorf("RigaAvvioNonRiuscito(%v) = %q, manca %q", c.err, r, c.want)
		}
	}
}

func TestG12FirmaSbagliataNienteDiretto(t *testing.T) {
	var p provaAvvio
	ok, modo := AvviaHwinfo(p.passiAvvio(AvvioDiretto, errors.New("firma"), nil, true))
	if !ok || modo != AvvioUtente {
		t.Fatalf("ok=%v modo=%q", ok, modo)
	}
	if got := strings.Join(p.passi, ","); got != "firma,openuser" {
		t.Errorf("con la firma sbagliata mai ShellExecuteEx: %q", got)
	}
	if len(p.registro) != 1 || p.registro[0] != RigaFirmaNonValida {
		t.Errorf("registro: %q", p.registro)
	}
}

func TestG12CartellaNonProtettaSoloDoppioClic(t *testing.T) {
	var p provaAvvio
	ok, modo := AvviaHwinfo(p.passiAvvio(AvvioUtente, nil, nil, true))
	if !ok || modo != AvvioUtente || strings.Join(p.passi, ",") != "openuser" || len(p.registro) != 0 {
		t.Errorf("fuori dalla cartella protetta solo openUser, niente firma né ShellExecuteEx: %v %v", p.passi, p.registro)
	}
	var q provaAvvio
	ok, _ = AvviaHwinfo(q.passiAvvio(AvvioUtente, nil, nil, false))
	if ok || len(q.segnati) != 0 {
		t.Errorf("openUser fallito: ok=%v segnati=%v", ok, q.segnati)
	}
}
