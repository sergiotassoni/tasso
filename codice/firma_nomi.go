package main

// giro 3 (G3-07): chi può aver firmato i programmi che Tasso apre dalle cartelle dell'utente (HWiNFO,
// Spotify). Prima bastava che il nome del firmatario CONTENESSE "martin malik": andava bene anche
// "Martin Malikov s.r.o.". Adesso il nome comune (CN) del certificato si confronta per intero con i
// nomi noti, dopo aver tolto maiuscole, punti, virgole e trattini (così "REALiX, s.r.o." e
// "REALiX s.r.o." sono la stessa cosa). Nomi noti di HWiNFO (dalle firme vere): "Martin Malik",
// "Martin Malik - REALiX" (versioni fino al 2024), "REALiX, s.r.o." (certificato EV Certum dal 2024),
// "Martin Malik, REALiX s.r.o.".
// Se un giorno il CN cambia di poco, vale anche un CN che comincia con la parola intera "Martin Malik"
// e contiene "REALiX" (es. "Martin Malik - REALiX s.r.o."): mai "Martin Malikov". Se il certificato ha
// anche l'organizzazione (O), deve essere di REALiX o di Martin Malik.
// La firma (WinVerifyTrust) e la catena fino a un'autorità fidata di Windows (catenaFirmaBuona) si
// controllano a parte, in hwinfo_firma_windows.go: il nome da solo non basta mai.
//
// Questa parte non usa Windows: si prova anche su Linux.

import "strings"

// nomeCert: il nome in minuscolo, senza punti, virgole e trattini, con un solo spazio fra le parole.
func nomeCert(s string) string {
	s = strings.ToLower(s)
	s = strings.Map(func(r rune) rune {
		switch r {
		case '.', ',', '-', '–', '"', '\'':
			return ' '
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

var cnHWiNFO = map[string]bool{
	"martin malik": true, "martin malik realix": true, "martin malik realix s r o": true, "realix s r o": true,
}

// firmatarioHWiNFO: cn e org (organizzazione, "" se il certificato non la dice) sono di chi firma HWiNFO.
func firmatarioHWiNFO(cn, org string) bool {
	n, o := nomeCert(cn), nomeCert(org)
	ok := cnHWiNFO[n] || (strings.HasPrefix(n, "martin malik ") && strings.Contains(" "+n+" ", " realix "))
	if !ok {
		return false
	}
	return o == "" || strings.Contains(" "+o+" ", " realix ") || o == "martin malik" || strings.HasPrefix(o, "martin malik ")
}

// firmatarioSpotify: il programma di Spotify (telecomando) è firmato da Spotify AB.
func firmatarioSpotify(cn, org string) bool {
	n, o := nomeCert(cn), nomeCert(org)
	if n != "spotify ab" && n != "spotify" && !strings.HasPrefix(n, "spotify ab ") {
		return false
	}
	return o == "" || o == "spotify" || strings.HasPrefix(o, "spotify ")
}

// firmatarioPer: la regola del firmatario per un servizio del telecomando (nil = nessuna: non si apre).
func firmatarioPer(nome string) func(cn, org string) bool {
	switch strings.ToLower(strings.TrimSpace(nome)) {
	case "spotify":
		return firmatarioSpotify
	}
	return nil
}

// Errori della catena (CERT_TRUST_*): la data la controlla già WinVerifyTrust con la marca temporale
// (un certificato scaduto dopo la firma va bene), la revoca non si chiede in rete. Tutto il resto
// (radice non fidata, catena a metà, firma del certificato rovinata, non per firmare programmi,
// revocato, sfiducia esplicita...) fa rifiutare.
const (
	catenaNonInTempo      = 0x00000001 // CERT_TRUST_IS_NOT_TIME_VALID
	catenaNonAnnidata     = 0x00000002 // CERT_TRUST_IS_NOT_TIME_NESTED
	catenaRevocaIgnota    = 0x00000040 // CERT_TRUST_REVOCATION_STATUS_UNKNOWN
	catenaRevocaOffline   = 0x01000000 // CERT_TRUST_IS_OFFLINE_REVOCATION
	catenaErroriAccettati = catenaNonInTempo | catenaNonAnnidata | catenaRevocaIgnota | catenaRevocaOffline
)

func catenaFirmaBuona(erroriCatena uint32) bool { return erroriCatena&^catenaErroriAccettati == 0 }

// soggettoTasso (giro 4, fratello di G4-07): il CN esatto del certificato Certum di Sergio (letto dalla
// firma della 3.3.1 pubblicata). Prima la copia in Programmi accettava qualsiasi soggetto che conteneva
// "Sergio Tassoni" (con emittente Certum).
const soggettoTasso = "Open Source Developer Sergio Tassoni"

// soggettoDiTasso: il soggetto del certificato ("CN=..., O=..., L=..., S=..., C=IT", come lo scrive
// Windows) ha come CN esattamente soggettoTasso.
// Assemblaggio 3.3.2 (con BUG-02): il soggetto si legge con le virgolette giuste (prima
// `CN="Open Source Developer Sergio Tassoni, Fake"` diventava "Open Source Developer Sergio Tassoni") e
// deve avere UN solo CN (prima contava il primo di due).
func soggettoDiTasso(soggetto string) bool {
	cn, ok := cnUnico(soggetto)
	return ok && cn == soggettoTasso
}

// cnUnico: il valore del CN di un soggetto scritto come lo scrive Windows (X500DistinguishedName.Name:
// pezzi separati da virgole, valori con virgole o "=" tra virgolette, una virgoletta dentro scritta "").
// Un pezzo con più attributi uniti da "+" resta intero ("CN=nome + OU=altro" non è "nome"): per
// prudenza così non passa. ok=false se il CN manca o ce n'è più di uno, o se il soggetto non si
// legge (virgolette non chiuse).
func cnUnico(soggetto string) (string, bool) {
	var pezzi []string
	var b strings.Builder
	dentro := false
	r := []rune(soggetto)
	for i := 0; i < len(r); i++ {
		c := r[i]
		switch {
		case c == '"' && dentro && i+1 < len(r) && r[i+1] == '"':
			b.WriteString(`""`)
			i++
		case c == '"':
			dentro = !dentro
			b.WriteRune(c)
		case (c == ',' || c == ';') && !dentro:
			pezzi = append(pezzi, b.String())
			b.Reset()
		default:
			b.WriteRune(c)
		}
	}
	if dentro {
		return "", false
	}
	pezzi = append(pezzi, b.String())
	cn, quanti := "", 0
	for _, p := range pezzi {
		k, v, ok := strings.Cut(strings.TrimSpace(p), "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(k), "CN") {
			continue
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && strings.HasPrefix(v, `"`) && strings.HasSuffix(v, `"`) {
			v = strings.ReplaceAll(v[1:len(v)-1], `""`, `"`)
		}
		cn, quanti = v, quanti+1
	}
	return cn, quanti == 1
}
