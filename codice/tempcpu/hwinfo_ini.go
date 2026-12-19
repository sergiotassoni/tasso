package tempcpu

import (
	"bytes"
	"strings"
)

// 3.3.2: le opzioni di HWiNFO che servono a Tasso ("Solo sensori" e "Shared Memory Support") si
// scrivono nel suo file di impostazioni (HWiNFO64.INI). Qui la parte che cambia il testo, senza
// Windows, così si prova anche su Linux (go test ./tempcpu/).

// IniConChiavi: il testo del file INI con le chiavi messe nella sezione [Settings] (aggiunta se manca).
// Le altre righe restano identiche. Vero se è cambiato qualcosa.
func IniConChiavi(testo string, chiavi [][2]string) (string, bool) {
	nl := "\r\n"
	if testo != "" && !strings.Contains(testo, "\r\n") && strings.Contains(testo, "\n") {
		nl = "\n"
	}
	righe := strings.Split(strings.ReplaceAll(testo, "\r\n", "\n"), "\n")
	if len(righe) > 0 && righe[len(righe)-1] == "" {
		righe = righe[:len(righe)-1]
	}
	inizio, fine := -1, len(righe)
	for i, r := range righe {
		t := strings.TrimSpace(r)
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			if inizio >= 0 {
				fine = i
				break
			}
			if strings.EqualFold(t, "[Settings]") {
				inizio = i
			}
		}
	}
	cambiato := false
	if inizio < 0 {
		if len(righe) > 0 && strings.TrimSpace(righe[len(righe)-1]) != "" {
			righe = append(righe, "")
		}
		righe = append(righe, "[Settings]")
		inizio, fine = len(righe)-1, len(righe)
		cambiato = true
	}
	for _, kv := range chiavi {
		trovata := false
		for i := inizio + 1; i < fine; i++ {
			k, v, ok := strings.Cut(righe[i], "=")
			if !ok || !strings.EqualFold(strings.TrimSpace(k), kv[0]) {
				continue
			}
			trovata = true
			if strings.TrimSpace(v) != kv[1] {
				righe[i] = kv[0] + "=" + kv[1]
				cambiato = true
			}
		}
		if !trovata {
			righe = append(righe[:fine], append([]string{kv[0] + "=" + kv[1]}, righe[fine:]...)...)
			fine++
			cambiato = true
		}
	}
	return strings.Join(righe, nl) + nl, cambiato
}

// ChiaviINI: le opzioni di HWiNFO che servono a Tasso, nella sezione [Settings] di HWiNFO64.INI.
//   - SensorsOnly=1: si apre subito la finestra Sensori (niente finestra principale);
//   - SensorsSM=1: "Shared Memory Support", la memoria da cui Tasso legge;
//   - ShowWelcomeAndProgress=0 (3.3.2, prova sul PC di Sergio): niente finestra iniziale con il
//     tasto "Avvia"/"Run", che fermava HWiNFO riaperto da Tasso finché non lo premevi a mano.
//     Nome confermato sul forum ufficiale di HWiNFO (hwinfo.com/forum, discussione "Changed CPU's ->
//     HWINFO64 won't run anymore": l'autore di HWiNFO parla dell'opzione ShowWelcomeAndProgress) e
//     nei file HWiNFO64.INI pubblicati dagli utenti ("ShowWelcomeAndProgress=0" insieme a "SensorsOnly=1").
var ChiaviINI = [][2]string{{"SensorsOnly", "1"}, {"SensorsSM", "1"}, {"ShowWelcomeAndProgress", "0"}}

// PulsanteAvvio: il testo di un pulsante è quello della finestra iniziale di HWiNFO che fa partire
// il programma ("Run" in inglese, "Avvia"/"Esegui" nelle traduzioni; la & della scorciatoia non conta).
// Solo per riconoscerla e dirlo all'utente: Tasso non lo preme mai.
func PulsanteAvvio(testo string) bool {
	t := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(testo, "&", "")))
	switch t {
	case "run", "start", "avvia", "esegui", "starten", "ausführen", "exécuter", "démarrer", "ejecutar", "iniciar":
		return true
	}
	return false
}

// MotivoLeggibile (3.3.2): il motivo vero per logs\sensori.txt quando la temperatura non arriva,
// letto di nuovo dalla memoria. presente = la memoria condivisa di HWiNFO esiste; err = l'esito
// di LeggiHWiNFO. Mai "sconosciuto": se la memoria c'è ma non si capisce, si scrive l'errore.
func MotivoLeggibile(presente bool, err error) string {
	if !presente {
		return "memoria assente (Shared Memory spenta o HWiNFO fermo prima dei Sensori)"
	}
	switch MotivoHWiNFO(err) {
	case "spenta":
		return "memoria spenta o scaduta"
	case "ferma":
		return "memoria ferma (Sensori chiusi o in pausa)"
	case "nessuna":
		return "nessun sensore del processore"
	}
	if err == nil {
		return "nessuno (la temperatura si legge)"
	}
	return "memoria non valida: " + err.Error()
}

// bomUTF8: il segno che alcuni programmi mettono all'inizio di un file di testo UTF-8.
var bomUTF8 = []byte{0xEF, 0xBB, 0xBF}

// PreparaINI (collaudo 3.3.2, B-10): come IniConChiavi, sui byte del file vero.
//   - con il BOM UTF-8 all'inizio: il BOM si toglie per cercare [Settings] e si rimette uguale;
//   - un file UTF-16 (BOM FF FE / FE FF, o byte zero dentro) non si tocca: ok = false;
//   - le altre codifiche a un byte (ANSI) restano byte per byte come sono.
//
// ok = false: il file non si deve riscrivere.
func PreparaINI(b []byte, chiavi [][2]string) (nuovo []byte, cambiato, ok bool) {
	if bytes.HasPrefix(b, []byte{0xFF, 0xFE}) || bytes.HasPrefix(b, []byte{0xFE, 0xFF}) || bytes.IndexByte(b, 0) >= 0 {
		return nil, false, false
	}
	bom := bytes.HasPrefix(b, bomUTF8)
	if bom {
		b = b[len(bomUTF8):]
	}
	t, cambiato := IniConChiavi(string(b), chiavi)
	if !cambiato {
		return nil, false, true
	}
	if bom {
		return append(append([]byte(nil), bomUTF8...), t...), true, true
	}
	return []byte(t), true, true
}

// ---- 3.3.3 (C1A-13): "com'era" delle impostazioni dell'HWiNFO dell'utente ----
// Quando Tasso scrive le sue chiavi nell'HWiNFO64.INI di un HWiNFO che è dell'utente (non la copia di
// Tasso), prima si segna i valori di prima; "Rimetti tutto com'era" e "Togli Tasso" li rimettono.

// ValoriPrima: per ogni chiave, "1"+valore se c'è nella sezione [Settings], "0" se non c'è.
func ValoriPrima(testo string, chiavi [][2]string) map[string]string {
	righe := strings.Split(strings.ReplaceAll(strings.TrimPrefix(testo, string(bomUTF8)), "\r\n", "\n"), "\n")
	out := map[string]string{}
	for _, kv := range chiavi {
		out[kv[0]] = "0"
	}
	dentro := false
	for _, r := range righe {
		t := strings.TrimSpace(r)
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			dentro = strings.EqualFold(t, "[Settings]")
			continue
		}
		if !dentro {
			continue
		}
		k, v, ok := strings.Cut(r, "=")
		if !ok {
			continue
		}
		for _, kv := range chiavi {
			if strings.EqualFold(strings.TrimSpace(k), kv[0]) {
				if _, gia := out[kv[0]]; gia && out[kv[0]] == "0" {
					out[kv[0]] = "1" + strings.TrimSpace(v)
				}
			}
		}
	}
	return out
}

// IniRimetti: il testo con le chiavi rimesse com'erano (prima: "1"+valore = rimetti quel valore,
// "0" = la chiave non c'era: si toglie). Le altre righe restano identiche. Vero se è cambiato qualcosa.
func IniRimetti(testo string, prima map[string]string) (string, bool) {
	var metti [][2]string
	togli := map[string]bool{}
	for k, v := range prima {
		switch {
		case strings.HasPrefix(v, "1"):
			metti = append(metti, [2]string{k, v[1:]})
		case v == "0":
			togli[strings.ToLower(k)] = true
		}
	}
	cambiato := false
	if len(metti) > 0 {
		testo, cambiato = IniConChiavi(testo, metti)
	}
	if len(togli) == 0 {
		return testo, cambiato
	}
	nl := "\r\n"
	if !strings.Contains(testo, "\r\n") && strings.Contains(testo, "\n") {
		nl = "\n"
	}
	righe := strings.Split(strings.ReplaceAll(testo, "\r\n", "\n"), "\n")
	if len(righe) > 0 && righe[len(righe)-1] == "" {
		righe = righe[:len(righe)-1]
	}
	var out []string
	dentro := false
	for _, r := range righe {
		t := strings.TrimSpace(r)
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			dentro = strings.EqualFold(t, "[Settings]")
		} else if dentro {
			if k, _, ok := strings.Cut(r, "="); ok && togli[strings.ToLower(strings.TrimSpace(k))] {
				cambiato = true
				continue
			}
		}
		out = append(out, r)
	}
	return strings.Join(out, nl) + nl, cambiato
}

// RimettiINI: come IniRimetti, sui byte del file vero (stesse regole di PreparaINI: BOM che resta,
// UTF-16 mai toccato).
func RimettiINI(b []byte, prima map[string]string) (nuovo []byte, cambiato, ok bool) {
	if bytes.HasPrefix(b, []byte{0xFF, 0xFE}) || bytes.HasPrefix(b, []byte{0xFE, 0xFF}) || bytes.IndexByte(b, 0) >= 0 {
		return nil, false, false
	}
	bom := bytes.HasPrefix(b, bomUTF8)
	if bom {
		b = b[len(bomUTF8):]
	}
	t, cambiato := IniRimetti(string(b), prima)
	if !cambiato {
		return nil, false, true
	}
	if bom {
		return append(append([]byte(nil), bomUTF8...), t...), true, true
	}
	return []byte(t), true, true
}
