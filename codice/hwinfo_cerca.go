package main

// 3.3.2 (prova sul PC di Sergio): HWiNFO portatile sul Desktop, chiuso, percorso non ancora ricordato
// → Tasso diceva "manca". Ricerca piccola e sicura: solo i nomi HWiNFO64.exe / HWiNFO.exe /
// HWiNFO32.exe, solo nelle cartelle date (Desktop, Download, Documenti dell'utente collegato), al
// primo livello e nelle sottocartelle di primo livello che si chiamano "...hwinfo..." (o "hwi_...",
// il nome della cartella dello zip portatile, es. hwi_812). Mai più in fondo. Niente collegamenti:
// né la cartella, né la sottocartella, né il file.

import (
	"os"
	"path/filepath"
	"strings"
)

// in quest'ordine: prima la versione a 64 bit
var nomiHWiNFOCerca = []string{"HWiNFO64.exe", "HWiNFO.exe", "HWiNFO32.exe"}

const hwinfoCercaMaxVoci = 5000 // una cartella enorme non blocca Tasso

// cartellaVeraSenzaLink: esiste, è una cartella e non è un collegamento o una giunzione.
func cartellaVeraSenzaLink(d string) bool {
	fi, err := os.Lstat(d)
	return err == nil && fi.IsDir() && !èLink(fi)
}

// sottocartellaHwinfo: il nome fa pensare alla cartella di HWiNFO.
func sottocartellaHwinfo(nome string) bool {
	n := strings.ToLower(nome)
	return strings.Contains(n, "hwinfo") || strings.HasPrefix(n, "hwi_")
}

// hwinfoCercaIn: il primo HWiNFO trovato nelle cartelle (nell'ordine dato), "" se nessuno.
// fileOk controlla il file trovato (hwinfoSenzaLink: file vero, niente collegamenti).
func hwinfoCercaIn(cartelle []string, fileOk func(string) bool) string {
	prova := func(dir string) string {
		for _, n := range nomiHWiNFOCerca {
			if p := hwinfoDaRiaprire(filepath.Join(dir, n), fileOk); p != "" {
				return p
			}
		}
		return ""
	}
	visti := map[string]bool{}
	for _, base := range cartelle {
		if base == "" || !filepath.IsAbs(base) {
			continue
		}
		base = filepath.Clean(base)
		if visti[strings.ToLower(base)] || !cartellaVeraSenzaLink(base) {
			continue
		}
		visti[strings.ToLower(base)] = true
		if p := prova(base); p != "" {
			return p
		}
		f, err := os.Open(base)
		if err != nil {
			continue
		}
		voci, _ := f.ReadDir(hwinfoCercaMaxVoci)
		f.Close()
		for _, v := range voci {
			if !v.IsDir() || v.Type()&(os.ModeSymlink|os.ModeIrregular) != 0 || !sottocartellaHwinfo(v.Name()) {
				continue
			}
			sotto := filepath.Join(base, v.Name())
			if !cartellaVeraSenzaLink(sotto) {
				continue
			}
			if p := prova(sotto); p != "" {
				return p
			}
		}
	}
	return ""
}
