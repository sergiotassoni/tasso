package ottimizza

import "strings"

// Il piano energetico "al massimo" si riconosce prima dal codice (GUID, uguale in ogni lingua) e
// dalla modalità "Prestazioni ottimali" (overlay, quella che Tasso mette sui Ryzen X3D e sui PC con il
// solo Bilanciato). Il nome serve solo per le copie dei piani (codice diverso, nome uguale): per
// questo i nomi sono in tutte e 5 le lingue di Tasso, non solo in italiano e inglese.

// NomiPianoMassimo: i nomi dei piani al massimo in it, en, de, fr, es (minuscolo), più la copia di Tasso.
var NomiPianoMassimo = []string{
	"prestazioni elevate", "prestazioni ottimali",
	"high performance", "ultimate performance",
	"höchstleistung", "ultimative leistung",
	"performances élevées", "performances optimales", "performance élevée", "performances maximales",
	"alto rendimiento", "máximo rendimiento", "rendimiento máximo", "rendimiento óptimo",
	"tasso prestazioni",
}

// PianoAlMassimo: guid = piano attivo (anche dentro un testo, es. l'uscita di powercfg), nome = il suo
// nome, overlay = la modalità attiva (ActiveOverlayAcPowerScheme). Vero se il PC è al massimo.
func PianoAlMassimo(guid, nome, overlay string) bool {
	g := strings.ToLower(guid)
	for _, x := range []string{PianoPrestazioni, PianoMassime, PianoRyzenAlte} {
		if strings.Contains(g, x) {
			return true
		}
	}
	if strings.Contains(strings.ToLower(overlay), OverlayMigliori) {
		return true
	}
	n := strings.ToLower(nome)
	for _, x := range NomiPianoMassimo {
		if strings.Contains(n, x) {
			return true
		}
	}
	return false
}

// RegexPianoMassimo: la stessa regola per gli script PowerShell (-match, che non guarda le maiuscole).
func RegexPianoMassimo() string {
	parti := []string{PianoPrestazioni, PianoMassime, PianoRyzenAlte}
	parti = append(parti, NomiPianoMassimo...)
	return strings.Join(parti, "|")
}
