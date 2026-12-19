// Package tempcpu legge la temperatura del processore dai programmi di monitoraggio che l'utente
// ha già aperto (HWiNFO, LibreHardwareMonitor, OpenHardwareMonitor) e, come ultima prova, dalla
// zona termica ACPI di Windows. Tasso non installa nessun driver: legge solo quello che c'è.
//
// Qui c'è la parte che non dipende da Windows (gira anche su Linux: go test ./tempcpu/):
// la lettura della memoria condivisa di HWiNFO da una copia in byte, i controlli di
// plausibilità, la scelta della fonte e i colori.
package tempcpu

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"strings"
	"time"
)

// Fonti, in ordine di preferenza. Le lettere sono quelle che arrivano alla finestra.
const (
	FonteHWiNFO = "H" // memoria condivisa di HWiNFO ("Shared Memory Support")
	FonteLHM    = "L" // LibreHardwareMonitor (WMI root\LibreHardwareMonitor)
	FonteOHM    = "O" // OpenHardwareMonitor (WMI root\OpenHardwareMonitor)
	FonteZona   = "A" // MSAcpi_ThermalZoneTemperature: spesso la scheda madre, è solo una stima
)

// Ordine: la prima fonte disponibile e plausibile vince.
var Ordine = []string{FonteHWiNFO, FonteLHM, FonteOHM, FonteZona}

// NomeFonte: il nome da mostrare in piccolo sotto la temperatura (in italiano: la finestra lo
// traduce; i nomi dei programmi restano uguali in tutte le lingue).
func NomeFonte(f string) string {
	switch f {
	case FonteHWiNFO:
		return "HWiNFO"
	case FonteLHM:
		return "LibreHardwareMonitor"
	case FonteOHM:
		return "OpenHardwareMonitor"
	case FonteZona:
		return "zona termica (stima)"
	}
	return ""
}

// Lettura: una temperatura del processore e da dove viene.
type Lettura struct {
	Gradi float64 // °C
	Fonte string  // una delle Fonte...
	Nome  string  // nome del sensore nel programma (es. "CPU (Tctl/Tdie)"), solo per il registro
}

// Plausibile: un sensore vero del processore sta tra 10 e 125 °C; la zona termica ACPI si accetta
// solo tra 20 e 110 °C (fuori è quasi sempre un valore finto o fermo).
func Plausibile(fonte string, gradi float64) bool {
	if math.IsNaN(gradi) || math.IsInf(gradi, 0) {
		return false
	}
	if fonte == FonteZona {
		return gradi >= 20 && gradi <= 110
	}
	return gradi >= 10 && gradi <= 125
}

// Scegli restituisce la lettura della fonte migliore tra quelle date (secondo Ordine), solo se
// plausibile. ok = false: nessuna fonte, e la finestra mostra come vederla (MessaggioNessunaFonte).
func Scegli(letture ...Lettura) (Lettura, bool) {
	for _, f := range Ordine {
		for _, l := range letture {
			if l.Fonte == f && Plausibile(l.Fonte, l.Gradi) {
				return l, true
			}
		}
	}
	return Lettura{}, false
}

// MessaggioNessunaFonte: la frase per chi non ha nessun programma di monitoraggio aperto.
const MessaggioNessunaFonte = "Per vedere la temperatura del processore apri HWiNFO (con Memoria condivisa attiva) o LibreHardwareMonitor: Tasso la legge da lì, senza installare niente."

// Livello: "verde" fino a 80 °C, "giallo" da 80 a 90, "rosso" sopra 90 (soglie pensate anche per
// il Tctl dei Ryzen, che sotto carico arriva normalmente a 80-90).
func Livello(gradi float64) string {
	switch {
	case gradi > 90:
		return "rosso"
	case gradi > 80:
		return "giallo"
	}
	return "verde"
}

// ---- Memoria condivisa di HWiNFO ("Global\HWiNFO_SENS_SM2") ----
//
// Struttura documentata da HWiNFO (allineamento a 1 byte, little endian):
//
//	intestazione: firma 'HWiS' (uint32), versione, revisione (uint32), ora dell'ultima lettura
//	(int64, secondi Unix), poi offset/dimensione/numero dei sensori e offset/dimensione/numero
//	delle letture (6 uint32). In tutto 44 byte (le versioni nuove ne aggiungono dopo).
//	sensore: id, istanza (uint32), nome originale [128], nome dell'utente [128] (+ altro).
//	lettura: tipo (uint32: 1 = temperatura), indice del sensore, id (uint32), etichetta
//	originale [128], etichetta dell'utente [128], unità [16], valore, min, max, media (float64)
//	(+ altro nelle versioni nuove). Le dimensioni vere degli elementi sono nell'intestazione.

const (
	FirmaHWiNFO      = 0x53695748 // "HWiS" in little endian
	FirmaHWiNFOMorta = 0x44414544 // "DEAD": memoria condivisa spenta o scaduta
	DimIntestazione  = 44
	dimSensoreMin    = 4 + 4 + 128 + 128
	dimLetturaMin    = 4 + 4 + 4 + 128 + 128 + 16 + 8*4
	tipoTemperatura  = 1
	maxElementi      = 16384 // più di così non è un HWiNFO vero (i PC con moltissimi sensori ne hanno qualche migliaio)
	maxDimElemento   = 64 * 1024
)

// Errori della lettura di HWiNFO (per il registro: nessuno arriva all'utente).
var (
	ErrCorta     = errors.New("memoria di HWiNFO troppo corta")
	ErrFirma     = errors.New("memoria di HWiNFO non valida")
	ErrSpenta    = errors.New("memoria condivisa di HWiNFO spenta o scaduta")
	ErrVecchia   = errors.New("HWiNFO non aggiorna più le letture")
	ErrStruttura = errors.New("struttura della memoria di HWiNFO non valida")
	ErrNessuna   = errors.New("HWiNFO non ha una temperatura del processore")
)

// Intestazione della memoria condivisa di HWiNFO.
type Intestazione struct {
	Firma, Versione, Revisione uint32
	OraLettura                 int64
	OffSensori, DimSensore     uint32
	NumSensori                 uint32
	OffLetture, DimLettura     uint32
	NumLetture                 uint32
}

// LeggiIntestazione legge i primi 44 byte.
func LeggiIntestazione(b []byte) (Intestazione, error) {
	if len(b) < DimIntestazione {
		return Intestazione{}, ErrCorta
	}
	u := func(o int) uint32 { return binary.LittleEndian.Uint32(b[o:]) }
	h := Intestazione{
		Firma: u(0), Versione: u(4), Revisione: u(8),
		OraLettura: int64(binary.LittleEndian.Uint64(b[12:])),
		OffSensori: u(20), DimSensore: u(24), NumSensori: u(28),
		OffLetture: u(32), DimLettura: u(36), NumLetture: u(40),
	}
	switch h.Firma {
	case FirmaHWiNFO:
	case FirmaHWiNFOMorta:
		return h, ErrSpenta
	default:
		return h, ErrFirma
	}
	if h.NumSensori > maxElementi || h.NumLetture > maxElementi ||
		h.DimSensore < dimSensoreMin || h.DimSensore > maxDimElemento ||
		h.DimLettura < dimLetturaMin || h.DimLettura > maxDimElemento {
		return h, ErrStruttura
	}
	return h, nil
}

// Dimensione: quanti byte servono per leggere tutto (intestazione, sensori e letture).
func (h Intestazione) Dimensione() int {
	a := uint64(h.OffSensori) + uint64(h.DimSensore)*uint64(h.NumSensori)
	c := uint64(h.OffLetture) + uint64(h.DimLettura)*uint64(h.NumLetture)
	if c > a {
		a = c
	}
	if a < DimIntestazione {
		a = DimIntestazione
	}
	return int(a)
}

// Le etichette di HWiNFO per la temperatura del processore, dalla migliore. Si confrontano con
// l'etichetta originale (in inglese, uguale in tutte le lingue di HWiNFO).
var etichetteCPU = []string{
	"cpu (tctl/tdie)", // Ryzen
	"cpu package",     // Intel
	"cpu (tdie)",
	"cpu (tctl)",
	"cpu die (average)",
	"core max", // Intel: il core più caldo
	"cpu ccd1 (tdie)",
}

// testo: una stringa C (finisce al primo byte 0), in ANSI o UTF-8.
func testo(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return strings.TrimSpace(string(b))
}

// massimaEta: se HWiNFO non aggiorna da più di così, il valore non è più attuale (HWiNFO chiuso
// male, in pausa o con la memoria condivisa scaduta nella versione gratuita).
const massimaEta = 60 * time.Second

// LeggiHWiNFO trova la temperatura del processore in una copia della memoria condivisa di HWiNFO.
// ora serve per scartare una memoria che HWiNFO non aggiorna più (zero = non controllare).
func LeggiHWiNFO(b []byte, ora time.Time) (Lettura, error) {
	h, err := LeggiIntestazione(b)
	if err != nil {
		return Lettura{}, err
	}
	if h.Dimensione() > len(b) {
		return Lettura{}, ErrCorta
	}
	if !ora.IsZero() && h.OraLettura > 0 {
		eta := ora.Sub(time.Unix(h.OraLettura, 0))
		if eta > massimaEta || eta < -massimaEta {
			return Lettura{}, ErrVecchia
		}
	}
	migliore, pos := Lettura{}, len(etichetteCPU)
	for i := uint32(0); i < h.NumLetture; i++ {
		o := int(h.OffLetture) + int(i)*int(h.DimLettura)
		r := b[o : o+int(h.DimLettura)]
		if binary.LittleEndian.Uint32(r) != tipoTemperatura {
			continue
		}
		et := testo(r[12 : 12+128])
		k := -1
		for j, e := range etichetteCPU {
			if strings.EqualFold(et, e) {
				k = j
				break
			}
		}
		if k < 0 || k >= pos {
			continue
		}
		unita := testo(r[12+256 : 12+256+16])
		v := math.Float64frombits(binary.LittleEndian.Uint64(r[12+256+16:]))
		if strings.HasSuffix(strings.ToUpper(unita), "F") { // HWiNFO impostato in Fahrenheit
			v = (v - 32) * 5 / 9
		}
		if !Plausibile(FonteHWiNFO, v) {
			continue
		}
		migliore, pos = Lettura{Gradi: v, Fonte: FonteHWiNFO, Nome: et}, k
	}
	if pos == len(etichetteCPU) {
		// 3.3.2: nessuna etichetta conosciuta (processori nuovi, portatili, HWiNFO diversi): prendo la
		// temperatura più alta tra quelle del sensore del processore ("CPU [#0]: ...") con un nome da
		// processore (package, tctl, tdie, core, cpu). Mai le temperature di altri sensori.
		if l, ok := cpuDaSensore(b, h); ok {
			return l, nil
		}
		return Lettura{}, ErrNessuna
	}
	return migliore, nil
}

// cpuDaSensore: la riserva di LeggiHWiNFO, guarda il nome del sensore oltre all'etichetta.
func cpuDaSensore(b []byte, h Intestazione) (Lettura, bool) {
	nomeSensore := func(idx uint32) string {
		if idx >= h.NumSensori {
			return ""
		}
		o := int(h.OffSensori) + int(idx)*int(h.DimSensore)
		if o < 0 || o+8+128 > len(b) {
			return ""
		}
		return strings.ToLower(testo(b[o+8 : o+8+128]))
	}
	migliore, ok := Lettura{}, false
	for i := uint32(0); i < h.NumLetture; i++ {
		o := int(h.OffLetture) + int(i)*int(h.DimLettura)
		r := b[o : o+int(h.DimLettura)]
		if binary.LittleEndian.Uint32(r) != tipoTemperatura {
			continue
		}
		sn := nomeSensore(binary.LittleEndian.Uint32(r[4:]))
		if !strings.HasPrefix(sn, "cpu [") && !strings.HasPrefix(sn, "cpu[") {
			continue
		}
		et := testo(r[12 : 12+128])
		el := strings.ToLower(et)
		if !(strings.Contains(el, "package") || strings.Contains(el, "tctl") || strings.Contains(el, "tdie") ||
			strings.Contains(el, "core") || strings.HasPrefix(el, "cpu")) ||
			strings.Contains(el, "distance") || strings.Contains(el, "tjmax") || strings.Contains(el, "limit") {
			continue // "Core Distance to TjMAX" e i limiti non sono temperature vere
		}
		unita := testo(r[12+256 : 12+256+16])
		v := math.Float64frombits(binary.LittleEndian.Uint64(r[12+256+16:]))
		if strings.HasSuffix(strings.ToUpper(unita), "F") {
			v = (v - 32) * 5 / 9
		}
		if !Plausibile(FonteHWiNFO, v) {
			continue
		}
		if !ok || v > migliore.Gradi {
			migliore, ok = Lettura{Gradi: v, Fonte: FonteHWiNFO, Nome: et}, true
		}
	}
	return migliore, ok
}

// MotivoHWiNFO: perché HWiNFO non dà la temperatura, in una parola per l'isola:
// "spenta" (Shared Memory spenta o scaduta: la versione gratuita la spegne dopo 12 ore),
// "ferma" (HWiNFO non aggiorna: la finestra dei sensori è chiusa o in pausa),
// "nessuna" (nessun sensore del processore), "" (tutto bene o errore sconosciuto).
func MotivoHWiNFO(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrSpenta):
		return "spenta"
	case errors.Is(err, ErrVecchia):
		return "ferma"
	case errors.Is(err, ErrNessuna):
		return "nessuna"
	}
	return ""
}

// Ventola: una ventola letta da HWiNFO (nome come lo scrive HWiNFO, giri al minuto).
type Ventola struct {
	Nome string  `json:"nome"`
	Giri float64 `json:"giri"`
}

const tipoVentola = 3 // SENSOR_TYPE_FAN di HWiNFO

// VentoleHWiNFO: le ventole che girano (giri > 0), al massimo 8, nell'ordine di HWiNFO. Solo in
// lettura: Tasso non cambia mai la velocità delle ventole. ora come in LeggiHWiNFO.
func VentoleHWiNFO(b []byte, ora time.Time) []Ventola {
	h, err := LeggiIntestazione(b)
	if err != nil || h.Dimensione() > len(b) {
		return nil
	}
	if !ora.IsZero() && h.OraLettura > 0 {
		if eta := ora.Sub(time.Unix(h.OraLettura, 0)); eta > massimaEta || eta < -massimaEta {
			return nil
		}
	}
	var out []Ventola
	for i := uint32(0); i < h.NumLetture && len(out) < 8; i++ {
		o := int(h.OffLetture) + int(i)*int(h.DimLettura)
		r := b[o : o+int(h.DimLettura)]
		if binary.LittleEndian.Uint32(r) != tipoVentola {
			continue
		}
		nome := testo(r[12+128 : 12+256]) // etichetta dell'utente (se l'ha rinominata in HWiNFO)
		if nome == "" {
			nome = testo(r[12 : 12+128])
		}
		v := math.Float64frombits(binary.LittleEndian.Uint64(r[12+256+16:]))
		// 3.3.3 (Sergio 18/12): anche le ventole ferme (0 giri, per esempio la scheda video a riposo): l'isola
		// le mostra con "ferma", così non "spariscono" quando il PC fa poco
		if math.IsNaN(v) || v < 0 || v > 30000 {
			continue
		}
		out = append(out, Ventola{Nome: nome, Giri: math.Round(v)})
	}
	return out
}
