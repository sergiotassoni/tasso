package archivio

import (
	"path/filepath"
	"strings"
	"testing"
)

// Revisione 3.3: altri nomi cattivi. Nessuno deve uscire dalla cartella né contenere ":" (flussi
// NTFS), unità o percorsi di rete.
func TestNomiCattiviRevisione33(t *testing.T) {
	rifiutati := []string{
		`\\?\C:\Windows\x.dll`, `\\.\PhysicalDrive0`, `\\server\share\x`, `//server/share/x`,
		`a\..\..\x`, "..\u00a0\\x", `.\..\x`, `C:`, `C:x`, `c:\x`, `/x`, `\x`,
		"a/..\t/b", "a/.. ./b", "../", "a/../../..",
	}
	for _, n := range rifiutati {
		if p, ok := NomeSicuro(n); ok {
			t.Errorf("%q accettato: %q", n, p)
		}
	}
	for _, n := range []string{"a:b.txt", "doc.txt:Zone.Identifier", "x/y:z/w", "CON.txt", "aux", "ok/\u202Efdp.exe", "a\x00b"} {
		p, ok := NomeSicuro(n)
		if !ok {
			continue
		}
		j := filepath.Join(p...)
		if strings.ContainsAny(j, ":\x00\u202E") {
			t.Errorf("%q -> %q: caratteri pericolosi rimasti", n, j)
		}
		for _, pz := range p {
			base := strings.ToLower(pz)
			if i := strings.IndexByte(base, '.'); i >= 0 {
				base = base[:i]
			}
			if nomiRiservati[base] {
				t.Errorf("%q -> %q: nome riservato di Windows", n, pz)
			}
		}
	}
}
