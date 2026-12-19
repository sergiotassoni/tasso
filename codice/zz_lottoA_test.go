package main

// Test del lotto A (3.3.3): versione di Tasso uguale dappertutto (P7) e pagine sotto i limiti (G7-1).

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"regexp"
	"testing"
)

// versioneSyso: FileVersion e ProductVersion (VS_FIXEDFILEINFO, firma 0xFEEF04BD) di un .syso.
func versioneSyso(b []byte) (file, prodotto string, err error) {
	sig := []byte{0xBD, 0x04, 0xEF, 0xFE}
	i := bytes.Index(b, sig)
	if i < 0 || i+24 > len(b) {
		return "", "", fmt.Errorf("VS_FIXEDFILEINFO non trovato")
	}
	if bytes.Contains(b[i+1:], sig) {
		return "", "", fmt.Errorf("VS_FIXEDFILEINFO doppio")
	}
	n := func(ms, ls uint32) string {
		return fmt.Sprintf("%d.%d.%d.%d", ms>>16, ms&0xffff, ls>>16, ls&0xffff)
	}
	u := func(k int) uint32 { return binary.LittleEndian.Uint32(b[i+k:]) }
	return n(u(8), u(12)), n(u(16), u(20)), nil
}

// P7: appVersion, il .syso (Proprietà > Dettagli e manifest dentro l'exe) e tasso.manifest dicono
// la stessa versione. Se no si pubblica un exe 3.3.3 che in Proprietà dice 3.3.2.0.
func TestLottoAVersioneUguale(t *testing.T) {
	attesa := appVersion + ".0"
	b, err := os.ReadFile("rsrc_windows_amd64.syso")
	if err != nil {
		t.Fatal(err)
	}
	fv, pv, err := versioneSyso(b)
	if err != nil {
		t.Fatal(err)
	}
	if fv != attesa || pv != attesa {
		t.Errorf("rsrc_windows_amd64.syso: FileVersion %s, ProductVersion %s; appVersion %s (rifallo con strumenti/versioni/versione_syso.py)", fv, pv, appVersion)
	}
	if !bytes.Contains(b, []byte(`version="`+attesa+`"`)) {
		t.Errorf("il manifest dentro il .syso non dice version=%q", attesa)
	}
	m, err := os.ReadFile("tasso.manifest")
	if err != nil {
		t.Fatal(err)
	}
	r := regexp.MustCompile(`name="SergioTassoni\.Tasso" version="([0-9.]+)"`).FindSubmatch(m)
	if r == nil || string(r[1]) != attesa {
		t.Errorf("tasso.manifest: versione sbagliata, attesa %s", attesa)
	}
}

// G7-1 (regola di Sergio): index.html ben sotto 1,5 MB; dock.html e telecomando.html sotto 1,9 MB
// (la pagina si carica con NavigateToString, che WebView2 limita a circa 2 MB: oltre resta bianca).
func TestLottoALimitiPagine(t *testing.T) {
	if len(indexHTML) > 1_500_000 {
		t.Errorf("ui/index.html è %d byte: il limite deciso è 1.500.000", len(indexHTML))
	}
	for _, p := range []string{"ui/dock.html", "ui/telecomando.html"} {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Size() > 1_900_000 {
			t.Errorf("%s è %d byte: il limite è 1.900.000", p, fi.Size())
		}
	}
}
