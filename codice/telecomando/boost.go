package telecomando

// EsitoBoost (sorpresa S-04): la risposta al pulsante Boost del telefono. r è quello che ha detto
// Tasso ("ok", "busy" o un messaggio); spegne è la scelta fatta PRIMA di partire (il Boost era
// acceso, quindi il comando lo spegne). Con "ok" il telefono riceve lo stato atteso dopo il comando
// ("spegne" o "accende"), mai uno stato letto mentre il Boost si sta ancora accendendo o spegnendo.
func EsitoBoost(r string, spegne bool) string {
	if r != "ok" {
		return r
	}
	if spegne {
		return "spegne"
	}
	return "accende"
}
