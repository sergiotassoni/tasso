package tempcpu

import "testing"

// C1A-13: le chiavi di Tasso nell'HWiNFO64.INI dell'utente si possono rimettere com'erano.
func TestLottoF_IniComEra(t *testing.T) {
	casi := []string{
		"",
		"[Settings]\r\nSensorsOnly=0\r\nAltro=5\r\n",
		"[General]\r\nX=1\r\n[Settings]\r\nShowWelcomeAndProgress=1\r\nSensorsSM=1\r\n[Altra]\r\nSensorsOnly=7\r\n",
		"\xEF\xBB\xBF[Settings]\nSensorsOnly=0\n",
	}
	for _, orig := range casi {
		prima := ValoriPrima(orig, ChiaviINI)
		cambiato, ch, ok := PreparaINI([]byte(orig), ChiaviINI)
		if !ok {
			t.Fatalf("%q: PreparaINI non ok", orig)
		}
		if !ch {
			cambiato = []byte(orig)
		}
		tornato, _, ok := RimettiINI(cambiato, prima)
		if !ok {
			t.Fatalf("%q: RimettiINI non ok", orig)
		}
		if tornato == nil {
			tornato = cambiato
		}
		dopo := ValoriPrima(string(tornato), ChiaviINI)
		for k, v := range prima {
			if dopo[k] != v {
				t.Errorf("%q: chiave %s = %q dopo, %q prima\n%s", orig, k, dopo[k], v, tornato)
			}
		}
	}
	// le altre sezioni e righe restano
	orig := "[General]\r\nX=1\r\n[Settings]\r\nAltro=5\r\n[Altra]\r\nSensorsOnly=7\r\n"
	c, _, _ := PreparaINI([]byte(orig), ChiaviINI)
	r, _, _ := RimettiINI(c, ValoriPrima(orig, ChiaviINI))
	if string(r) != orig {
		t.Errorf("non torna identico:\n%q\n%q", orig, r)
	}
}
