package main

import "testing"

// 3.3.3 (AZ6 2): versioni NVIDIA con l'ultimo pezzo corto (Windows toglie gli zeri davanti).
func TestNvVersionZeriDavanti(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"32.0.15.6124", "561.24"},
		{"32.0.16.12", "600.12"},
		{"32.0.16.105", "601.05"},
		{"32.0.15.7012", "570.12"},
		{"10.0.19041.1", ""},
		{"32.0.16.", ""},
	} {
		if g := nvVersion(c.in); g != c.want {
			t.Errorf("nvVersion(%q) = %q, voglio %q", c.in, g, c.want)
		}
	}
}
