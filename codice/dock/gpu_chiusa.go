package dock

// correzioni-10 (Sergio 13/12): la scheda video a isola chiusa.

// GPUChiusaServe: la scheda video si legge anche a isola chiusa, purché l'isola si veda sullo
// schermo (non nascosta e non spenta). Così il pacchetto a isola chiusa ha la Temp. GPU ogni volta,
// come Temp. CPU e memoria: il grafichino resta continuo e il numero c'è subito all'apertura.
func GPUChiusaServe(isolaVisibile bool) bool { return isolaVisibile }

// GPUChiusa mette nel pacchetto dell'isola chiusa (p) la temperatura ("gpuTemp") e l'uso ("gpu")
// della scheda video letti in g (le chiavi "temp" e "util" di liveStats). Solo i numeri veri:
// senza scheda video letta, senza sensore o con un valore strano le chiavi non ci sono (la pagina
// mette un buco, mai un numero inventato o uno zero).
func GPUChiusa(p, g map[string]interface{}) {
	if p == nil || g == nil {
		return
	}
	if t, ok := g["temp"].(float64); ok && t > 0 && t < 150 {
		p["gpuTemp"] = t
	}
	if u, ok := g["util"].(float64); ok && u >= 0 && u <= 100 {
		p["gpu"] = u
	}
}
