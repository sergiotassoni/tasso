package main

import (
	"os"
)

// openFolderOf apre Esplora file con il file già selezionato.
func openFolderOf(path string) string {
	if _, err := os.Stat(path); err != nil {
		return "no"
	}
	openPath(explorerExe(), "/select,\""+path+"\"")
	return "ok"
}
