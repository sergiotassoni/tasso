package installa

import (
	"errors"
	"strings"
)

// Cartelle dati di un utente (RECENSIONE-3b R3b-1, R3c-3; giro 3 senza impersonazione).
//
// Le cartelle dati di Zip, PDF, Tasso e Tasso Traduce stanno nella %LOCALAPPDATA% dell'utente, un
// percorso che viene dal SUO HKCU (lui lo può cambiare) dentro il SUO profilo (lui ci può mettere
// giunzioni). L'installatore gira da amministratore: cancellando per nome potrebbe seguire una
// giunzione e cancellare file di Windows. Fino al giro 2 si cancellava impersonando l'utente (il
// token del suo explorer.exe copiato e messo sul filo): gli antivirus lo vedono come "furto di
// token". Adesso niente impersonazione:
//   - il profilo si prende da HKLM (ProfileList\<SID>\ProfileImagePath), che solo gli
//     amministratori possono cambiare;
//   - si cancella solo dentro quel profilo, e da lì in giù ogni pezzo si apre partendo da quello
//     sopra, senza mai seguire giunzioni o collegamenti (un pezzo che lo è ferma tutto); dentro, una
//     giunzione o un collegamento si toglie lui, mai quello a cui porta.
// Qui ci sono le regole sui percorsi (provate anche su Linux); il lavoro con Windows è in
// togli_profilo_windows.go.

// ErrFuoriProfilo: il percorso da togliere non sta dentro il profilo dell'utente (letto da HKLM):
// non si tocca, resta e si dice.
var ErrFuoriProfilo = errors.New("non sta dentro il profilo dell'utente: non la tocco")

// PercorsoLocaleWin: un percorso completo su un disco con la lettera ("C:\..."), senza rete, senza
// \\?\, senza flussi nascosti e senza caratteri che Windows non permette nei nomi.
func PercorsoLocaleWin(p string) bool {
	if len(p) < 3 || p[1] != ':' || p[2] != '\\' {
		return false
	}
	c := p[0] | 0x20
	if c < 'a' || c > 'z' {
		return false
	}
	return !strings.ContainsAny(p[2:], ":*?\"<>|/\x00")
}

// PezziSottoProfilo: i pezzi del percorso da profilo (escluso) a p (compreso). Errore se uno dei
// due non è un percorso locale, se p non sta dentro profilo (o è il profilo stesso) o se un pezzo
// è vuoto, "." o "..": niente scorciatoie per uscire dal profilo.
func PezziSottoProfilo(p, profilo string) ([]string, error) {
	p, profilo = strings.TrimRight(p, `\`), strings.TrimRight(profilo, `\`)
	if !PercorsoLocaleWin(p) || !PercorsoLocaleWin(profilo+`\`) || len(profilo) < 4 {
		return nil, errors.New("percorso non valido")
	}
	if len(p) <= len(profilo)+1 || p[len(profilo)] != '\\' || !strings.EqualFold(p[:len(profilo)], profilo) {
		return nil, ErrFuoriProfilo
	}
	for _, x := range strings.Split(profilo[3:], `\`) {
		if x == "" || x == "." || x == ".." {
			return nil, errors.New("percorso non valido")
		}
	}
	pezzi := strings.Split(p[len(profilo)+1:], `\`)
	for _, x := range pezzi {
		if x == "" || x == "." || x == ".." || strings.TrimRight(x, ". ") != x {
			return nil, errors.New("percorso non valido") // "a." e "a " per Windows sono "a"
		}
	}
	return pezzi, nil
}

// ProfiloDaRegistro: ProfileImagePath (ProfileList in HKLM) come percorso. L'unica variabile
// accettata è %SystemDrive%, sostituita con discoSistema (la lettera del disco di Windows, chiesta a
// Windows e non presa dall'ambiente, che un utente può cambiare). "" se il valore è strano.
func ProfiloDaRegistro(v, discoSistema string) string {
	v = strings.TrimSpace(v)
	const sd = "%systemdrive%"
	if len(v) >= len(sd) && strings.EqualFold(v[:len(sd)], sd) {
		if len(discoSistema) != 2 || discoSistema[1] != ':' {
			return ""
		}
		v = discoSistema + v[len(sd):]
	}
	v = strings.TrimRight(v, `\`)
	if strings.Contains(v, "%") || !PercorsoLocaleWin(v+`\`) || len(v) < 4 {
		return ""
	}
	for _, x := range strings.Split(v[3:], `\`) {
		if x == "" || x == "." || x == ".." {
			return ""
		}
	}
	return v
}

// DatiLocaliDaRegistro: dove sta la %LOCALAPPDATA% dell'utente secondo il suo HKCU (valore "Local
// AppData" di User Shell Folders, "" se non c'è), con %USERPROFILE% = profilo (da HKLM). Senza
// valore, o con un'altra variabile, quella normale: <profilo>\AppData\Local. Il risultato serve solo
// a trovare le cartelle: si cancella solo dentro il profilo (PezziSottoProfilo), quindi un valore
// che porta fuori lascia le cartelle dove sono (e la disinstallazione lo dice).
func DatiLocaliDaRegistro(valore, profilo string) string {
	std := strings.TrimRight(profilo, `\`) + `\AppData\Local`
	v := strings.TrimSpace(valore)
	if v == "" {
		return std
	}
	const up = "%userprofile%"
	if len(v) >= len(up) && strings.EqualFold(v[:len(up)], up) {
		v = strings.TrimRight(profilo, `\`) + v[len(up):]
	}
	v = strings.TrimRight(v, `\`)
	if strings.Contains(v, "%") || !PercorsoLocaleWin(v+`\`) || len(v) < 4 {
		return std
	}
	return v
}
