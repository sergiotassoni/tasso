package installa

import (
	"errors"
	"reflect"
	"testing"
)

// Giro 3: le cartelle dati dell'utente si cancellano senza impersonarlo, solo dentro il suo profilo
// preso da HKLM, un pezzo alla volta (le regole sui percorsi sono qui).
func TestPezziSottoProfilo(t *testing.T) {
	prof := `C:\Users\Nicolò`
	got, err := PezziSottoProfilo(`C:\Users\Nicolò\AppData\Local\Tasso Zip`, prof)
	if err != nil || !reflect.DeepEqual(got, []string{"AppData", "Local", "Tasso Zip"}) {
		t.Fatalf("%q %v", got, err)
	}
	// maiuscole e minuscole e la barra in fondo non contano
	if got, err := PezziSottoProfilo(`c:\users\NICOLÒ\AppData\Local\Tasso\`, prof+`\`); err != nil || len(got) != 3 {
		t.Fatalf("maiuscole: %q %v", got, err)
	}
	fuori := []string{
		`C:\Users\Nicolò`,                      // il profilo stesso: mai
		`C:\Users\Nicolò2\AppData\Local\Tasso`, // un altro profilo con lo stesso inizio
		`D:\Dati\Tasso Zip`,                    // Local AppData spostata dall'utente fuori dal profilo
		`C:\Windows\System32`,
	}
	for _, p := range fuori {
		if _, err := PezziSottoProfilo(p, prof); !errors.Is(err, ErrFuoriProfilo) {
			t.Errorf("%q: errore %v, atteso ErrFuoriProfilo", p, err)
		}
	}
	strani := [][2]string{
		{`C:\Users\Nicolò\AppData\..\..\..\Windows`, prof},
		{`C:\Users\Nicolò\AppData\.\Local`, prof},
		{`C:\Users\Nicolò\AppData\\Local`, prof},
		{`C:\Users\Nicolò\AppData\Local\Tasso.`, prof},
		{`C:\Users\Nicolò\AppData\Local\Tasso `, prof},
		{`C:\Users\Nicolò\AppData:flusso`, prof},
		{`\\server\c$\Users\Nicolò\AppData`, `\\server\c$\Users\Nicolò`},
		{`\\?\C:\Users\Nicolò\AppData`, `\\?\C:\Users\Nicolò`},
		{`C:\Users\Nicolò\AppData`, `C:\`},
		{`C:\Users\..\Windows\AppData`, `C:\Users\..\Windows`},
		{`Users\Nicolò\AppData`, `Users\Nicolò`},
	}
	for _, c := range strani {
		if _, err := PezziSottoProfilo(c[0], c[1]); err == nil {
			t.Errorf("%q in %q accettato", c[0], c[1])
		}
	}
}

func TestProfiloDaRegistro(t *testing.T) {
	casi := map[string]string{
		`C:\Users\Nicolò`:             `C:\Users\Nicolò`,
		`%SystemDrive%\Users\Ospite`:  `D:\Users\Ospite`,
		`%systemdrive%\Users\Ospite\`: `D:\Users\Ospite`,
		`%USERPROFILE%`:               "", // nessun'altra variabile (l'ambiente lo cambia l'utente)
		`%SystemRoot%\..\Users\x`:     "",
		`C:\Users\..\Windows`:         "",
		`\\server\profili\x`:          "",
		`C:\`:                         "",
		``:                            "",
	}
	for v, atteso := range casi {
		if g := ProfiloDaRegistro(v, "D:"); g != atteso {
			t.Errorf("ProfiloDaRegistro(%q) = %q, atteso %q", v, g, atteso)
		}
	}
	if g := ProfiloDaRegistro(`%SystemDrive%\Users\x`, ""); g != "" {
		t.Errorf("senza disco di sistema: %q", g)
	}
}

func TestDatiLocaliDaRegistro(t *testing.T) {
	prof := `C:\Users\Nicolò`
	casi := map[string]string{
		``:                              `C:\Users\Nicolò\AppData\Local`,
		`%USERPROFILE%\AppData\Local`:   `C:\Users\Nicolò\AppData\Local`,
		`%userprofile%\Dati\Locale\`:    `C:\Users\Nicolò\Dati\Locale`,
		`D:\Dati`:                       `D:\Dati`, // fuori dal profilo: si trova, ma non si cancella
		`%HOMEDRIVE%\Users\Nicolò\Dati`: `C:\Users\Nicolò\AppData\Local`,
		`\\server\dati`:                 `C:\Users\Nicolò\AppData\Local`,
	}
	for v, atteso := range casi {
		if g := DatiLocaliDaRegistro(v, prof); g != atteso {
			t.Errorf("DatiLocaliDaRegistro(%q) = %q, atteso %q", v, g, atteso)
		}
	}
	// D:\Dati è fuori dal profilo: la cartella dati lì non si cancella mai
	if _, err := PezziSottoProfilo(DatiLocaliDaRegistro(`D:\Dati`, prof)+`\Tasso Zip`, prof); !errors.Is(err, ErrFuoriProfilo) {
		t.Errorf("fuori dal profilo: %v", err)
	}
}
