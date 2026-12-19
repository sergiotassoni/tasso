package main

// P63 (3.3.3): invito alla recensione sul Microsoft Store dopo la faccina contenta di "Dai un voto".
// Solo chi ha la copia dello Store: l'installatore in modo silenzioso (/S, lo usa solo il Microsoft
// Store) lascia TassoOrigine = "store" nella chiave di disinstallazione di Tasso. Agli altri la
// pagina dice "Consiglia Tasso a un amico". Il "No, grazie" resta in settings.json (recensioneNo):
// l'invito non torna più.

import "golang.org/x/sys/windows/registry"

// Il collegamento che apre le recensioni di Tasso nel Microsoft Store.
const storeRecensioneURL = "ms-windows-store://review/?ProductId=XP9B5FB6106H1W"

// copiaStore: Tasso è stato installato dal Microsoft Store.
func copiaStore() bool {
	v, ok := regGet(registry.LOCAL_MACHINE, chiaveDisinstalla, "TassoOrigine")
	return ok && v == "store"
}

// recensioneNo: "No, grazie" (o recensione aperta): l'invito non si mostra più.
func recensioneNo() string {
	if updateSettings(func(s *Settings) { s.RecensioneNo = true }) {
		return "ok"
	}
	return "no"
}

// recensioneApri: apre la pagina delle recensioni nel Microsoft Store.
func recensioneApri() string {
	openURL(storeRecensioneURL)
	return "ok"
}
