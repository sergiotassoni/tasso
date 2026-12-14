package dock

import "time"

// 3.3.2 "Feste del Tasso": nel giorno giusto il Tasso vivo dell'isola mette la faccia o
// l'accessorio della festa (solo grafica: interruttore "feste", acceso di base).
// Le feste sono quelle italiane; il nome che arriva alla pagina è un codice, la pagina disegna.

// Pasqua: la domenica di Pasqua (calendario gregoriano, algoritmo di Meeus/Jones/Butcher).
func Pasqua(anno int) time.Time {
	a := anno % 19
	b, c := anno/100, anno%100
	d, e := b/4, b%4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i, k := c/4, c%4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	mese := (h + l - 7*m + 114) / 31
	giorno := (h+l-7*m+114)%31 + 1
	return time.Date(anno, time.Month(mese), giorno, 0, 0, 0, 0, time.UTC)
}

// FestaDellaMamma: la seconda domenica di maggio.
func FestaDellaMamma(anno int) time.Time {
	d := time.Date(anno, time.May, 1, 0, 0, 0, 0, time.UTC)
	for d.Weekday() != time.Sunday {
		d = d.AddDate(0, 0, 1)
	}
	return d.AddDate(0, 0, 7)
}

// Carnevale: dal giovedì grasso (52 giorni prima di Pasqua) al martedì grasso (47 giorni prima).
func Carnevale(anno int) (giovedi, martedi time.Time) {
	p := Pasqua(anno)
	return p.AddDate(0, 0, -52), p.AddDate(0, 0, -47)
}

// feste fisse: mese*100 + giorno -> codice
var festeFisse = map[int]string{
	101: "capodanno", 106: "befana", 214: "sanvalentino", 308: "donna", 319: "papa",
	425: "liberazione", 501: "lavoro", 602: "repubblica", 815: "ferragosto",
	1031: "halloween", 1101: "ognissanti", 1208: "immacolata",
	1224: "natale", 1225: "natale", 1226: "santostefano", 1231: "sansilvestro",
}

// Festa: il codice della festa di quel giorno ("" = nessuna). Conta solo la data (anno, mese,
// giorno) di t, nel suo fuso. Pasqua e Pasquetta vincono sulle feste fisse (Pasquetta può cadere
// il 25 aprile); le feste fisse vincono sul carnevale (l'8 marzo può essere di carnevale).
func Festa(t time.Time) string {
	anno, mese, giorno := t.Date()
	oggi := time.Date(anno, mese, giorno, 0, 0, 0, 0, time.UTC)
	p := Pasqua(anno)
	switch {
	case oggi.Equal(p):
		return "pasqua"
	case oggi.Equal(p.AddDate(0, 0, 1)):
		return "pasquetta"
	}
	if f, ok := festeFisse[int(mese)*100+giorno]; ok {
		return f
	}
	if oggi.Equal(FestaDellaMamma(anno)) {
		return "mamma"
	}
	if g, m := Carnevale(anno); !oggi.Before(g) && !oggi.After(m) {
		return "carnevale"
	}
	return ""
}
