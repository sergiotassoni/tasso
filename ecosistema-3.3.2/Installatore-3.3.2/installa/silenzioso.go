package installa

import (
	"errors"
	"strings"
)

// Installazione e disinstallazione silenziose (Microsoft Store, installazioni automatiche):
//
//	TassoSetup.exe /S                       installa come la pagina se premi sempre "Avanti"
//	Disinstalla Tasso.exe /S                toglie tutto (impostazioni e Portachiavi in %LOCALAPPDATA%
//	                                        restano; i file riscaricabili vanno via)
//	TassoSetup.exe --disinstalla /S         lo stesso, con l'installatore
//
// Valgono anche /s, /silent e --silenzioso. Niente finestre e niente domande. Stesso motore
// dell'installazione normale (Installa, DisinstallaCon): le regole restano le stesse.

// Codici d'uscita dell'installazione e della disinstallazione silenziose (quelli che si aspetta il
// Microsoft Store): UscitaFatto (0) riuscito, UscitaRiavvio (3010) riuscito ma qualcosa finisce solo
// al prossimo riavvio (un file vecchio ancora in uso). Non riuscito: vedi UscitaStore (1618, 1603, 1).
const UscitaRiavvio = 3010

// Codici d'uscita del modo silenzioso (/S) per il Microsoft Store (Partner Center li abbina ai casi
// già previsti). L'aggiornamento silenzioso chiesto da Tasso (--aggiorna-silenzioso) tiene 0/1/2.
const (
	// UscitaGiaAperto: un altro Tasso Setup è già aperto su questo PC (ERROR_INSTALL_ALREADY_RUNNING).
	UscitaGiaAperto = 1618
	// UscitaErroreGenerico: non riuscito (ERROR_INSTALL_FAILURE); il motivo è nel diario.
	UscitaErroreGenerico = 1603
	// UscitaInUso: Tasso Zip o Tasso PDF aperti, o Tasso sta lavorando: non si chiudono mai a forza,
	// niente è cambiato, si riprova dopo averli chiusi.
	UscitaInUso = 1
)

// UscitaStore: il codice d'uscita di /S da quello del motore. UscitaErrore diventa
// UscitaInUso (un programma aperto) o UscitaErroreGenerico; gli altri restano come sono.
func UscitaStore(codice int, inUso bool) int {
	if codice != UscitaErrore {
		return codice
	}
	if inUso {
		return UscitaInUso
	}
	return UscitaErroreGenerico
}

// ArgSilenzioso: l'argomento chiede il modo silenzioso.
func ArgSilenzioso(a string) bool {
	switch strings.ToLower(strings.TrimSpace(a)) {
	case "/s", "/silent", "--silenzioso":
		return true
	}
	return false
}

// ErrNienteDaInstallare: tutti i programmi di questo installatore sono già installati in una
// versione più nuova (mai tornare indietro): non c'è niente da fare.
var ErrNienteDaInstallare = errors.New("i programmi sono già installati in una versione più nuova")

// ScelteSilenziose: i componenti che la pagina dell'installatore spunta da sola (vedi ui/index.html,
// avvio): installazione nuova (pagina nil: niente di installato nel registro) = tutti quelli dentro
// questo installatore; aggiornamento = solo quelli già installati. Poi, come goInstalla, con quello
// che c'è davvero nella cartella (inBase, tasso-setup.json): mai tornare indietro (SenzaPiuNuovi), e
// tieni = l'ecosistema installato è più nuovo, il disinstallatore resta (TieniDisinstallatore).
// versioneTasso: il file VERSIONE accanto a Tasso.exe.
func ScelteSilenziose(pagina, inBase *Stato, e *Elenco, versioneTasso string) (scelti []Componente, tieni bool, err error) {
	if e == nil {
		return nil, false, errors.New("installatore senza programmi dentro")
	}
	for _, c := range TuttiComponenti {
		if e.Prog(ProgrammaDi(c)) == nil {
			continue // non è dentro questo installatore
		}
		gia := pagina == nil
		if pagina != nil {
			for _, x := range pagina.Componenti {
				gia = gia || x == c
			}
		}
		if gia {
			scelti = append(scelti, c) // i più nuovi li toglie SenzaPiuNuovi
		}
	}
	if inBase != nil {
		scelti = SenzaPiuNuovi(inBase, e, scelti, versioneTasso)
		tieni = PiuNuova(inBase.Versione, e.Versione)
	}
	if len(scelti) == 0 {
		return nil, tieni, ErrNienteDaInstallare
	}
	n, err := Normalizza(scelti)
	return n, tieni, err
}

// ScelteDisinstallaSilenziosa: i componenti da togliere. Di base tutti quelli installati (come la
// pagina); con --scegli= solo quelli (se sono installati).
func ScelteDisinstallaSilenziosa(st *Stato, pre []Componente) []Componente {
	if st == nil {
		return nil
	}
	if len(pre) == 0 {
		return append([]Componente(nil), st.Componenti...)
	}
	var out []Componente
	for _, c := range pre {
		for _, x := range st.Componenti {
			if x == c {
				out = append(out, c)
			}
		}
	}
	return out
}

// EsitoDisinstallaSilenziosa: il codice d'uscita, sempre vero. Rimasto qualcosa che non si è potuto
// togliere (NonTolti) = non riuscito del tutto (1, e nel diario c'è cosa); qualcosa si cancella al
// riavvio = 3010; tutto tolto = 0.
func EsitoDisinstallaSilenziosa(r *Risultato, err error) int {
	if err != nil || r == nil || len(r.NonTolti) > 0 {
		return UscitaErrore
	}
	if len(r.AlRiavvio) > 0 {
		return UscitaRiavvio
	}
	return UscitaFatto
}

// SidSistema: l'account SYSTEM (LocalSystem), quello di SCCM, Intune e degli altri strumenti di
// distribuzione delle aziende.
const SidSistema = "S-1-5-18"

// ComeSistema: l'installatore gira come SYSTEM (non come una persona): i profili degli utenti
// (HKCU, %LOCALAPPDATA%) non sono i suoi.
func ComeSistema(sid string) bool { return sid == SidSistema }
