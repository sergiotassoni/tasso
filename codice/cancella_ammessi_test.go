package main

import (
	"strings"
	"testing"
)

func TestPercorsoAmmesso(t *testing.T) {
	a := cartelleAmmesse{
		intere: []string{`C:\Windows\Temp`, `C:\NVIDIA`, `C:\Users\a\AppData\Local\Temp`, `D:\Temp`},
		dentro: []string{`C:\Users\a\AppData\Local`, `C:\Users\a\AppData\Roaming`},
	}
	si := []string{
		`C:\Windows\Temp`, `C:\Windows\Temp\x\y.tmp`, `C:\NVIDIA\DisplayDriver`, `c:\users\A\appdata\local\Google\Chrome\User Data\Default\Cache`,
		`C:\Users\a\AppData\Roaming\discord\Cache`, `C:\Users\a\AppData\Local\Temp`, `D:\Temp\abc`,
		`D:\SteamLibrary\steamapps\downloading\730`, `C:\$Recycle.Bin\S-1-5-21-1-2-3-1001\$RABC123.jpg`,
	}
	no := []string{
		`C:\Users\a\AppData\Local`, `C:\Users\a\AppData\Roaming`, `C:\Windows`, `C:\Windows\System32`, `C:\Windows\Temp2`,
		`C:\Program Files\Steam`, `C:\ProgramData\Microsoft`, `C:\Users\a\Documents`, `C:\Users\a\Desktop\foto.jpg`,
		`C:\Users\b\AppData\Local\Temp`, `D:\SteamLibrary\steamapps\downloading`, `C:\`, `D:\`, ``,
		`C:\Users\a\AppData\Local\..\..\Documents`, `C:\$Recycle.Bin`, `C:\$Recycle.Bin\S-1-5-21-1-2-3-1001`,
		// 3.3.2: dentro AppData, ma dati personali dei browser o salvataggi (pulizia.PercorsoPersonale)
		`C:\Users\a\AppData\Local\Google\Chrome\User Data\Default\Network\Cookies`,
		`C:\Users\a\AppData\Local\Google\Chrome\User Data\Default\Login Data`,
		`C:\Users\a\AppData\Local\Microsoft\Edge\User Data\Default\History`,
		`C:\Users\a\AppData\Roaming\Mozilla\Firefox\Profiles\x.default\logins.json`,
		`C:\Users\a\AppData\Local\Gioco\Saved\SaveGames`,
	}
	for _, p := range si {
		if !percorsoAmmesso(p, a) {
			t.Errorf("percorsoAmmesso(%q) = false, volevo true", p)
		}
	}
	for _, p := range no {
		if percorsoAmmesso(p, a) {
			t.Errorf("percorsoAmmesso(%q) = true, volevo false", p)
		}
	}
}

// psQuote: con apici normali, tipografici, accenti, a capo e nomi preparati apposta, il valore
// arriva identico e niente può uscire dalla stringa. psLeggi fa quello che fa PowerShell con il
// risultato (stringhe tra apici, due apici di fila = un apice, ([string][char]N), +); se trova
// qualunque altra cosa fuori dalle stringhe il test fallisce: vorrebbe dire codice eseguito.
func TestPsQuote(t *testing.T) {
	casi := []string{
		`C:\Users\Mario\AppData\Local`, `C:\Users\D’Amico\AppData\Local`, `C:\Users\O'Brien`,
		`C:\x’;Start-Process calc;’`, `C:\x‘;calc;‘`, `C:\x‚;calc;‛`, "C:\\x'\n;calc;#", "C:\\x`$(calc)", `C:\Users\José`,
		`C:\x";calc;"`, `C:\x$(calc)`, ``, "\n'+calc+'", "a\x7f'’", `C:\Users\Nicolò\AppData`,
	}
	for _, s := range casi {
		q := psQuote(s)
		got, ok := psLeggi(q)
		if !ok || got != s {
			t.Errorf("psQuote(%q) = %q: PowerShell leggerebbe %q (ok=%v)", s, q, got, ok)
		}
		if strings.Contains(q, "Base64") {
			t.Errorf("psQuote(%q) usa ancora base64", s)
		}
	}
}

func apiceTipo(r rune) bool { return r == '\'' || r == '‘' || r == '’' || r == '‚' || r == '‛' }

// psLeggi: interpreta un'espressione fatta solo di 'testo', ([string][char]N), + e parentesi esterne.
func psLeggi(q string) (string, bool) {
	r := []rune(q)
	if len(r) >= 2 && r[0] == '(' && r[len(r)-1] == ')' && !strings.HasPrefix(q, "([string]") {
		r = r[1 : len(r)-1]
	}
	var out []rune
	i := 0
	for i < len(r) {
		switch {
		case apiceTipo(r[i]):
			i++
			for {
				if i >= len(r) {
					return "", false
				}
				if apiceTipo(r[i]) {
					if i+1 < len(r) && apiceTipo(r[i+1]) {
						out = append(out, r[i+1])
						i += 2
						continue
					}
					i++
					break
				}
				out = append(out, r[i])
				i++
			}
		case strings.HasPrefix(string(r[i:]), "([string][char]"):
			j := i + len([]rune("([string][char]"))
			n := 0
			k := j
			for k < len(r) && r[k] >= '0' && r[k] <= '9' {
				n = n*10 + int(r[k]-'0')
				k++
			}
			if k == j || k >= len(r) || r[k] != ')' {
				return "", false
			}
			out = append(out, rune(n))
			i = k + 1
		default:
			return "", false
		}
		if i < len(r) {
			if r[i] != '+' {
				return "", false
			}
			i++
		}
	}
	return string(out), true
}

func TestPercorsoAmmessoMai(t *testing.T) {
	a := cartelleAmmesse{intere: []string{`C:\Program Files\Tasso\lavoro`}, mai: []string{`C:\Program Files\Tasso\lavoro\copie-giochi`}}
	if !percorsoAmmesso(`C:\Program Files\Tasso\lavoro\tmp\x.txt`, a) {
		t.Fatal("temporaneo di lavoro non ammesso")
	}
	for _, p := range []string{`C:\Program Files\Tasso\lavoro\copie-giochi\g\originali\a.dll`, `C:\Program Files\Tasso\lavoro\COPIE-GIOCHI`, `C:\Program Files\Tasso\lavoro`} {
		if percorsoAmmesso(p, a) {
			t.Errorf("%s ammesso", p)
		}
	}
}

// giro 2 (N-06): dentro una cartella ammessa la seconda rete rifiuta estensioni, dati dell'account,
// File System, Service Worker\Database e nomi corti 8.3 dentro i browser (Windows: togliElemento chiede
// prima il nome lungo con GetLongPathName, togli controlla il percorso vero della maniglia).
func TestPercorsoAmmessoGiro2(t *testing.T) {
	a := cartelleAmmesse{dentro: []string{`C:\Users\a\AppData\Local`}}
	ch := `C:\Users\a\AppData\Local\Google\Chrome\User Data\Default\`
	for _, p := range []string{ch + `Extensions`, ch + `Account Web Data`, ch + `File System`, ch + `Service Worker\Database`, ch + `LOGIND~1`, `C:\Users\a\AppData\Local\Gioco\SaveData`} {
		if percorsoAmmesso(p, a) {
			t.Errorf("deve essere rifiutato: %s", p)
		}
	}
	for _, p := range []string{ch + `Cache`, ch + `Service Worker\CacheStorage`, `C:\Users\a\AppData\Local\Temp\abc~1.tmp`} {
		if !percorsoAmmesso(p, a) {
			t.Errorf("deve essere ammesso: %s", p)
		}
	}
}
