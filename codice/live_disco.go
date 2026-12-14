package main

// giro 3 (G3-06): le regole della lettura dello spazio libero dal vivo (live.go), senza Windows: si
// provano anche su Linux.

import "time"

type liveDiscoLettura struct {
	free, tot uint64
	ok        bool
}

type liveDiscoEsito struct {
	l  liveDiscoLettura
	at time.Time // quando conta la lettura: la prossima parte 5 s dopo
}

// liveDiscoRiprova: dopo un errore (o un panic) si riprova fra 2 s, non fra 5.
func liveDiscoRiprova(ora time.Time) time.Time { return ora.Add(-3 * time.Second) }

// liveDiscoDopo: il nuovo stato dopo una lettura. Lettura buona: si usa. Lettura sbagliata: resta
// l'ultima buona (niente "—" per un intoppo del disco) e si riprova presto.
func liveDiscoDopo(prima liveDiscoLettura, free, tot uint64, ok bool, ora time.Time) liveDiscoEsito {
	if ok && tot > 0 {
		return liveDiscoEsito{liveDiscoLettura{free, tot, true}, ora}
	}
	return liveDiscoEsito{prima, liveDiscoRiprova(ora)}
}
