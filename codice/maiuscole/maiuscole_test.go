package maiuscole

import (
	"strings"
	"testing"
	"time"
)

func TestIndice(t *testing.T) {
	casi := []struct {
		s, sub   string
		ini, fin int
	}{
		{"Hello World", "WORLD", 6, 11},
		{"abc", "", 0, 0},
		{"", "a", -1, -1},
		{"abc", "abcd", -1, -1},
		{strings.Repeat("Ⱥ", 20) + " - Google Chrome", " - google chrome", 40, 56},
		{"İstanbul - Chrome", " - CHROME", 9, 18},
		{"\u212a.exe", "k.exe", 0, 7}, // segno Kelvin: 3 byte, "k" ne ha 1
		{"C:\\GIOCHI\\\u212aX.EXE --x", ".exe", 14, 18},
		{"\xff\xfe.EXE", ".exe", 2, 6}, // byte non validi
	}
	for _, c := range casi {
		i, f := Indice(c.s, c.sub)
		if i != c.ini || f != c.fin {
			t.Errorf("Indice(%q, %q) = %d,%d; voglio %d,%d", c.s, c.sub, i, f, c.ini, c.fin)
			continue
		}
		if i >= 0 && !strings.EqualFold(c.s[i:f], c.sub) {
			t.Errorf("Indice(%q, %q): pezzo %q diverso", c.s, c.sub, c.s[i:f])
		}
	}
}

func TestUltimoIndice(t *testing.T) {
	s := "a - Chrome - CHROME"
	if i, f := UltimoIndice(s, " - chrome"); i != 10 || f != 19 {
		t.Errorf("UltimoIndice = %d,%d", i, f)
	}
	if i, _ := UltimoIndice(s, "zzz"); i != -1 {
		t.Errorf("UltimoIndice senza pezzo = %d", i)
	}
	if !Contiene("ABC", "b") || Contiene("ABC", "d") {
		t.Error("Contiene sbagliato")
	}
}

func TestSostituisciNonGiraAllInfinito(t *testing.T) {
	casi := []struct{ s, v, n, voglio string }{
		{`C:\Users\User\Desktop`, "User", "%USERNAME%", `C:\%USERNAME%s\%USERNAME%\Desktop`},
		{"user USER", "user", "%USERNAME%", "%USERNAME% %USERNAME%"},
		{"Name", "name", "%USERNAME%", "%USERNAME%"},
		{"niente", "zzz", "y", "niente"},
		{"aaa", "a", "aa", "aaaaaa"},
		{"xx", "", "y", "xx"},
		{strings.Repeat("Ⱥ", 5) + "x", "ⱥ", "-", "-----x"},
	}
	for _, c := range casi {
		fatto := make(chan string, 1)
		go func() { fatto <- Sostituisci(c.s, c.v, c.n) }()
		select {
		case got := <-fatto:
			if got != c.voglio {
				t.Errorf("Sostituisci(%q, %q, %q) = %q; voglio %q", c.s, c.v, c.n, got, c.voglio)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("Sostituisci(%q, %q, %q) non finisce", c.s, c.v, c.n)
		}
	}
}

func FuzzIndice(f *testing.F) {
	f.Add("Netflix | ȺȺȺ - Google Chrome", " - google chrome")
	f.Add("İK\u212a", "k")
	f.Fuzz(func(t *testing.T, s, sub string) {
		i, fi := Indice(s, sub)
		if i >= 0 {
			if i > fi || fi > len(s) {
				t.Fatalf("indici fuori: %d %d %d", i, fi, len(s))
			}
			_ = s[i:fi]
		}
		i, fi = UltimoIndice(s, sub)
		if i >= 0 && (i > fi || fi > len(s)) {
			t.Fatalf("indici fuori (ultimo): %d %d %d", i, fi, len(s))
		}
		_ = Sostituisci(s, sub, sub+sub)
	})
}

// giro 3 (G3-03): sostituire con "" toglie davvero, anche quando il testo è fatto solo di "vecchio".
func TestSostituisciConVuoto(t *testing.T) {
	casi := [][4]string{{"UserUser", "user", "", ""}, {"abc", "abc", "", ""}, {"ABC", "abc", "", ""}, {"xabc", "abc", "", "x"},
		{"abcx", "ABC", "", "x"}, {"aa", "a", "b", "bb"}, {"niente", "zz", "", "niente"}, {"", "a", "", ""}}
	for _, c := range casi {
		if g := Sostituisci(c[0], c[1], c[2]); g != c[3] {
			t.Errorf("Sostituisci(%q,%q,%q) = %q, atteso %q", c[0], c[1], c[2], g, c[3])
		}
	}
}
