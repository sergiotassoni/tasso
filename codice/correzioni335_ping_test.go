package main

import (
	"testing"
	"time"
)

func TestV335Mediana(t *testing.T) {
	ms := func(v ...int) (o []time.Duration) {
		for _, x := range v {
			o = append(o, time.Duration(x)*time.Millisecond)
		}
		return
	}
	if g := medianaMs(ms(10, 20, 30, 40)); g != 0 {
		t.Fatal("poche misure:", g)
	}
	if g := medianaMs(ms(900, 20, 30, 10, 40)); g != 30 {
		t.Fatal(g)
	}
}
