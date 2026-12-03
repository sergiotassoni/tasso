package traduce

import "time"

// fermaSalvataggiRitardati: ferma i salvataggi in arrivo (non li fa) e aspetta quelli già partiti.
func fermaSalvataggiRitardati() {
	var fermati []*Traduttore
	muSalvaRitardati.Lock()
	for r := range timerSalva {
		if r.tm.Stop() {
			delete(timerSalva, r)
			fermati = append(fermati, r.t)
			salvaRitardati.Add(-1)
		}
	}
	muSalvaRitardati.Unlock()
	for _, t := range fermati { // fuori da muSalvaRitardati: cacheCambiataLocked lo prende con t.mu preso
		t.mu.Lock()
		t.salvaInArrivo = false
		t.mu.Unlock()
	}
	for fine := time.Now().Add(time.Minute); salvaRitardati.Load() > 0 && time.Now().Before(fine); {
		time.Sleep(2 * time.Millisecond)
	}
}
