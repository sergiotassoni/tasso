// Tasso Cattura - foto e clip dei tuoi giochi.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

//go:build !windows

package main

import (
	"fmt"
	"os"
)

// Tasso Cattura è un programma per Windows. Su altri sistemi si compilano solo le parti
// comuni (buffer, file MP4, galleria, testi...), per i test.
func main() {
	fmt.Fprintln(os.Stderr, "Tasso Cattura è un programma per Windows. / Tasso Cattura is a Windows program.")
	os.Exit(1)
}
