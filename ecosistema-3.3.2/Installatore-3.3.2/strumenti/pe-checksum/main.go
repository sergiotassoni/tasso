// pe-checksum: scrive nell'exe appena compilato il "checksum" del formato PE (Go lo lascia a 0).
// Alcuni antivirus guardano anche questo: un exe con il checksum giusto sembra più "normale".
// Va usato DOPO go build e PRIMA della firma digitale (la firma non tocca questo campo, ma un
// cambiamento dopo la firma la romperebbe).
//
//	go run ./strumenti/pe-checksum dist/programma.exe
package main

import (
	"encoding/binary"
	"fmt"
	"os"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "uso: pe-checksum file.exe")
		os.Exit(2)
	}
	p := os.Args[1]
	b, err := os.ReadFile(p)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if len(b) < 0x40 || b[0] != 'M' || b[1] != 'Z' {
		fmt.Fprintln(os.Stderr, "non è un exe")
		os.Exit(1)
	}
	pe := int(binary.LittleEndian.Uint32(b[0x3c:]))
	if pe+0x5c > len(b) || string(b[pe:pe+4]) != "PE\x00\x00" {
		fmt.Fprintln(os.Stderr, "intestazione PE non trovata")
		os.Exit(1)
	}
	// il checksum sta a 64 byte dall'inizio dell'intestazione "opzionale" (uguale per 32 e 64 bit)
	off := pe + 24 + 64
	binary.LittleEndian.PutUint32(b[off:], 0)
	var sum uint64
	for i := 0; i+1 < len(b); i += 2 {
		sum += uint64(binary.LittleEndian.Uint16(b[i:]))
		sum = (sum & 0xffff) + (sum >> 16)
	}
	if len(b)%2 == 1 {
		sum += uint64(b[len(b)-1])
		sum = (sum & 0xffff) + (sum >> 16)
	}
	sum = (sum & 0xffff) + (sum >> 16)
	sum += uint64(len(b))
	binary.LittleEndian.PutUint32(b[off:], uint32(sum))
	if err := os.WriteFile(p, b, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("checksum %08X scritto in %s\n", uint32(sum), p)
}
