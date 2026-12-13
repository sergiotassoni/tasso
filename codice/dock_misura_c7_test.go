package main

import (
	"testing"
	"time"
)

// correzioni-7b (C7-02): il secondo freno confronta stato E verso (dock.ChiaveMisura): una misura di lato
// dopo una in alto (o il contrario) non conta come "ballo".
func TestFrenoChiaveVersoC7(t *testing.T) {
	a := [2]float64{172, 64}
	if dkMisContaNelFreno(a, "filo|lato", "filo", time.Minute) || dkMisContaNelFreno(a, "filo", "filo|lato", time.Minute) {
		t.Fatal("cambio di verso contato nel freno")
	}
	if !dkMisContaNelFreno(a, "filo|lato", "filo|lato", time.Minute) || !dkMisContaNelFreno(a, "filo", "filo", time.Minute) {
		t.Fatal("stesso stato e verso: deve contare")
	}
}
