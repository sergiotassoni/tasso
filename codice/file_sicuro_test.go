package main

import "testing"

// dentroBase: solo percorsi DENTRO una base (mai la base stessa, mai fuori, niente trucchi nei nomi).
func TestFileSicuroDentroBase(t *testing.T) {
	basi := []string{`C:\Users\Mario`, `C:\Users\Public`}
	for _, p := range []string{`C:\Users\Mario\Documents\Tasso\a.txt`, `c:\users\mario\AppData\Local\Tasso\backup-registro\x.reg`, `C:\Users\Public\Desktop\Tasso.lnk`} {
		if _, _, err := dentroBase(p, basi); err != nil {
			t.Errorf("%s: doveva essere ammesso (%v)", p, err)
		}
	}
	for _, p := range []string{`C:\Users\Mario`, `C:\Users\Mario2\x.txt`, `C:\Windows\System32\x.dll`, `C:\Users\Mario\..\Altro\x`, `\\server\share\x`, `C:\Users\Mario\a.txt:flusso`, `relativo\x`} {
		if _, _, err := dentroBase(p, basi); err == nil {
			t.Errorf("%s: non doveva essere ammesso", p)
		}
	}
	if _, rel, err := dentroBase(`C:\Users\Mario\Documents\a.txt`, basi); err != nil || rel != `Documents\a.txt` {
		t.Errorf("relativo sbagliato: %q %v", rel, err)
	}
}
