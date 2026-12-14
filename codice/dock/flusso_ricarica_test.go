package dock

import "testing"

// Modello del flusso vero (dock_dati.go goDockPronta, dock_finestra.go dockGuardaDavanti/dockBoot):
// l'isola tiene IMP; Go salva con NomeSchermoScelto; quando la pagina dell'isola viene ricaricata
// (SetHtml dopo la caduta del suo processo) parte con __DOCK_BOOT__ della nascita della finestra.
// goDockPronta deve rimandare subito "imp" = dockBoot, anche se la firma degli schermi non cambia.
type flussoRic struct {
	salvate Barra    // dockImp().Gaming
	isola   Barra    // IMP.Gaming nella pagina
	boot    Barra    // __DOCK_BOOT__ registrato alla nascita della finestra
	nomi    []string // dkSchermi adesso
	firma   string
}

func (f *flussoRic) dockBoot() Barra { b := f.salvate; SchermoAdesso(&b, f.nomi); return b }
func (f *flussoRic) guardaDavanti() {
	nf := ""
	for _, n := range f.nomi {
		nf += n + ";"
	}
	manda := f.firma != "" && nf != f.firma
	f.firma = nf
	if manda {
		f.isola = f.dockBoot()
	}
}

// pronta: come goDockPronta (dockManda("imp", dockBoot()) e poi dockGuardaDavanti).
func (f *flussoRic) pronta() { f.isola = f.dockBoot(); f.guardaDavanti() }
func (f *flussoRic) imposta(nuova Barra) { // goDockImposta + dockDopoCambio
	nuova.SchermoNome = NomeSchermoScelto(nuova, f.salvate, f.nomi)
	f.salvate = nuova
	f.isola = f.dockBoot()
}

func TestFlussoPaginaRicaricata(t *testing.T) {
	f := &flussoRic{nomi: []string{`\\.\DISPLAY1`, `\\.\DISPLAY2`, `\\.\DISPLAY3`}}
	f.salvate = Barra{Schermo: 2, SchermoNome: `\\.\DISPLAY3`}
	f.isola = f.dockBoot()
	f.boot = f.isola
	f.guardaDavanti()
	// cambiato il principale: l'isola aperta riceve il numero nuovo
	f.nomi = []string{`\\.\DISPLAY3`, `\\.\DISPLAY1`, `\\.\DISPLAY2`}
	f.guardaDavanti()
	// un colore cambiato prima della caduta: salvato in Go, il BOOT della finestra resta vecchio
	c := f.isola
	c.Colore = "#123456"
	f.imposta(c)
	// la pagina cade e viene ricaricata con il BOOT vecchio
	f.isola = f.boot
	f.pronta()
	f.imposta(f.isola) // primo cambio dall'isola dopo la ricarica: manda IMP intero
	if f.salvate.SchermoNome != `\\.\DISPLAY3` {
		t.Fatalf("pagina ricaricata: l'isola salta su %s", f.salvate.SchermoNome)
	}
	if f.salvate.Colore != "#123456" {
		t.Fatalf("pagina ricaricata: colore perso (%q)", f.salvate.Colore)
	}
}
