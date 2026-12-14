package main

import (
	"testing"
	"time"
)

// giro 6 (G6-05): sistemaDateFuture porta a oggi solo le date nel futuro; scrivi=false non cambia niente.
func TestG6SistemaDateFuture(t *testing.T) {
	oggi := time.Date(2027, 3, 10, 12, 0, 0, 0, time.Local)
	s := Settings{CaffeUltimo: "2027-08-01", VotoUltimo: "2027-03-01", InstallDal: "2030-01-01", NovitaPatchDal: "2027-03-10", NovitaDal: "2027-03-11"}
	if !sistemaDateFuture(&s, oggi, false) || s.CaffeUltimo != "2027-08-01" || s.InstallDal != "2030-01-01" || s.NovitaDal != "2027-03-11" {
		t.Fatal("scrivi=false: dice che serve e non cambia niente")
	}
	if !sistemaDateFuture(&s, oggi, true) {
		t.Fatal("c'erano date nel futuro")
	}
	if s.CaffeUltimo != "2027-03-10" || s.InstallDal != "2027-03-10" || s.NovitaDal != "2027-03-10" {
		t.Errorf("date future non portate a oggi: %+v", s)
	}
	if s.VotoUltimo != "2027-03-01" || s.NovitaPatchDal != "2027-03-10" {
		t.Errorf("date passate o di oggi da non toccare: %+v", s)
	}
	if sistemaDateFuture(&s, oggi, true) {
		t.Error("seconda volta: niente da cambiare")
	}
}
