// Tasso Zip - comprime ed estrae i tuoi file.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

package main

import "strings"

// Il certificato con cui Sergio firma i programmi dell'Ecosistema Tasso (giro 4, G4-07/G4-08), letto dalla
// firma della 3.3.1 pubblicata: soggetto CN = "Open Source Developer Sergio Tassoni" (senza virgola),
// O = "Open Source Developer", rilasciato da "Certum Code Signing 2021 CA" (catena fino a "Certum
// Trusted Network CA 2"). Come Tasso (selfupdate.go): nome del firmatario E emittente Certum.
const firmatarioTasso = "Open Source Developer Sergio Tassoni"

// firmatarioDiTasso: il nome del firmatario (CN del soggetto del certificato) è ESATTAMENTE quello di
// Tasso (solo gli spazi all'inizio e alla fine non contano). Prima bastava "Sergio Tassoni" come
// parole intere: andava bene anche "Sergio Tassoni Fake".
func firmatarioDiTasso(nome string) bool {
	return strings.TrimSpace(nome) == firmatarioTasso
}

// emittenteCertum: il certificato è stato rilasciato da Certum (CN dell'emittente "Certum ...", come
// isCertum di Tasso). Vale anche per la radice della catena.
func emittenteCertum(cn string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(cn)), "certum ")
}

// Errori della catena (CERT_TRUST_*) accettati, come in Tasso (firma_nomi.go): la data la controlla
// già WinVerifyTrust con la marca temporale (un certificato scaduto dopo la firma va bene) e la revoca
// non si chiede in rete. Tutto il resto (radice non fidata, catena a metà, firma del certificato
// rovinata, non per firmare programmi, revocato...) fa rifiutare.
const (
	catenaNonInTempo      = 0x00000001 // CERT_TRUST_IS_NOT_TIME_VALID
	catenaNonAnnidata     = 0x00000002 // CERT_TRUST_IS_NOT_TIME_NESTED
	catenaRevocaIgnota    = 0x00000040 // CERT_TRUST_REVOCATION_STATUS_UNKNOWN
	catenaRevocaOffline   = 0x01000000 // CERT_TRUST_IS_OFFLINE_REVOCATION
	catenaErroriAccettati = catenaNonInTempo | catenaNonAnnidata | catenaRevocaIgnota | catenaRevocaOffline
)

// catenaFirmaBuona: nella catena non ci sono errori oltre a quelli accettati.
func catenaFirmaBuona(erroriCatena uint32) bool { return erroriCatena&^catenaErroriAccettati == 0 }

// firmaDiTassoDa: la regola intera, separata dalle chiamate a Windows per poterla provare: firmatario
// esatto, emittente Certum, radice della catena Certum, catena senza errori veri.
func firmaDiTassoDa(soggetto, emittente, radice string, erroriCatena uint32) bool {
	return firmatarioDiTasso(soggetto) && emittenteCertum(emittente) && emittenteCertum(radice) && catenaFirmaBuona(erroriCatena)
}

// tassoDaAvviare: il Tasso.exe da avviare per "Controlla aggiornamenti". Solo quello della
// cartella di installazione (HKLM, la scrive l'installatore) e solo se la firma è di Tasso;
// altrimenti "" (la pagina chiede se aprire la pagina delle versioni per scaricarlo).
func tassoDaAvviare(installato string, firmaValida func(string) bool) string {
	if installato == "" || firmaValida == nil || !firmaValida(installato) {
		return ""
	}
	return installato
}
