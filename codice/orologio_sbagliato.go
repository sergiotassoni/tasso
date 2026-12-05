package main

// fin331-15: con l'orologio del PC indietro o avanti di anni (pila della scheda madre scarica)
// nessun certificato HTTPS è valido: Go risponde "x509: certificate has expired or is not yet
// valid". Internet però va: Tasso dice di sistemare la data, non "controlla la connessione".

import (
	"crypto/x509"
	"errors"
)

// msgOrologioSbagliato: sezione "go" delle lingue.
const msgOrologioSbagliato = "L'orologio del PC è sbagliato: sistemalo in Impostazioni di Windows → Data e ora."

// orologioSbagliato: l'errore è un certificato "scaduto o non ancora valido" (data del PC sbagliata).
func orologioSbagliato(err error) bool {
	var ci x509.CertificateInvalidError
	return err != nil && errors.As(err, &ci) && ci.Reason == x509.Expired
}
