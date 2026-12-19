// esplora-pak: elenca le voci di un pak (anche ricostruito in parte) con posizione e grandezza.
package main

import (
	"fmt"
	"os"
	"strings"

	"tasso/traduce/unreal"
)

func main() {
	// G7-18: senza argomenti spiega come si usa invece di fermarsi con un errore di Go
	if len(os.Args) < 2 {
		fmt.Println("uso: esplora-pak <file.pak> [filtro]")
		os.Exit(2)
	}
	p, err := unreal.ApriPak(os.Args[1])
	if err != nil {
		fmt.Println("ERRORE", err)
		return
	}
	defer p.Chiudi()
	filtro := ""
	if len(os.Args) > 2 {
		filtro = strings.ToLower(os.Args[2])
	}
	for _, v := range p.Voci {
		if filtro == "" || strings.Contains(strings.ToLower(v.Nome), filtro) {
			fmt.Printf("%s\t%d\t%d\t%d\t%d\n", v.Nome, v.Offset, v.Size, v.Uncomp, v.Compr)
		}
	}
}
