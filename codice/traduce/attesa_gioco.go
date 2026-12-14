package traduce

import "strings"

// finestraComePrima (giro 9): dopo i 20 secondi di attesa del gioco ("Traduci solo una zona",
// "Scegli dove sta la chat") vale come prima una finestra qualsiasi che non sia di Tasso, ma mai il
// desktop, la barra delle applicazioni o il menu Start (lì il riquadro non serve a niente).
func finestraComePrima(exe string, nostra bool) bool {
	e := strings.ToLower(strings.TrimSpace(exe))
	return e != "" && !nostra && !maiDopoAttesa[e]
}

// maiDopoAttesa: il desktop e i pezzi di Windows che restano davanti quando Tasso va a icona.
var maiDopoAttesa = map[string]bool{
	"explorer.exe": true, "shellexperiencehost.exe": true, "startmenuexperiencehost.exe": true,
	"searchhost.exe": true, "searchapp.exe": true, "lockapp.exe": true, "textinputhost.exe": true,
}
