package main

import "testing"

// dentroBase: solo percorsi DENTRO una base (mai la base stessa, mai fuori, niente trucchi nei nomi).
func TestFileSicuroDentroBase(t *testing.T) {
	basi := []string{`C:\Users\Sergio`, `C:\Users\Public`}
	for _, p := range []string{`C:\Users\Sergio\Documents\Tasso\a.txt`, `c:\users\sergio\AppData\Local\Tasso\backup-registro\x.reg`, `C:\Users\Public\Desktop\Tasso.lnk`} {
		if _, _, err := dentroBase(p, basi); err != nil {
			t.Errorf("%s: doveva essere ammesso (%v)", p, err)
		}
	}
	for _, p := range []string{`C:\Users\Sergio`, `C:\Users\Sergio2\x.txt`, `C:\Windows\System32\x.dll`, `C:\Users\Sergio\..\Altro\x`, `\\server\share\x`, `C:\Users\Sergio\a.txt:flusso`, `relativo\x`} {
		if _, _, err := dentroBase(p, basi); err == nil {
			t.Errorf("%s: non doveva essere ammesso", p)
		}
	}
	if _, rel, err := dentroBase(`C:\Users\Sergio\Documents\a.txt`, basi); err != nil || rel != `Documents\a.txt` {
		t.Errorf("relativo sbagliato: %q %v", rel, err)
	}
}
