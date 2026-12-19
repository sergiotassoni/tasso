package tempcpu

import (
	"encoding/binary"
	"errors"
	"math"
	"strconv"
	"testing"
	"time"
)

type finta struct {
	tipo   uint32
	sens   uint32
	label  string
	unita  string
	valore float64
}

// dump costruisce una memoria condivisa di HWiNFO finta, come la scrive HWiNFO: intestazione,
// sensori e letture. dimS/dimL > minimo simulano le versioni nuove (campi in più in fondo).
func dump(firma uint32, ora time.Time, sensori []string, letture []finta, dimS, dimL int) []byte {
	offS := DimIntestazione + 16 // le versioni nuove hanno campi in più nell'intestazione
	offL := offS + dimS*len(sensori)
	b := make([]byte, offL+dimL*len(letture))
	le := binary.LittleEndian
	le.PutUint32(b[0:], firma)
	le.PutUint32(b[4:], 2)
	le.PutUint32(b[8:], 1)
	le.PutUint64(b[12:], uint64(ora.Unix()))
	le.PutUint32(b[20:], uint32(offS))
	le.PutUint32(b[24:], uint32(dimS))
	le.PutUint32(b[28:], uint32(len(sensori)))
	le.PutUint32(b[32:], uint32(offL))
	le.PutUint32(b[36:], uint32(dimL))
	le.PutUint32(b[40:], uint32(len(letture)))
	for i, s := range sensori {
		o := offS + i*dimS
		le.PutUint32(b[o:], uint32(0xF0000000+i))
		copy(b[o+8:o+8+127], s)
		copy(b[o+136:o+136+127], s)
	}
	for i, r := range letture {
		o := offL + i*dimL
		le.PutUint32(b[o:], r.tipo)
		le.PutUint32(b[o+4:], r.sens)
		le.PutUint32(b[o+8:], uint32(i))
		copy(b[o+12:o+12+127], r.label)
		copy(b[o+140:o+140+127], "Etichetta dell'utente "+r.label)
		copy(b[o+268:o+268+15], r.unita)
		le.PutUint64(b[o+284:], math.Float64bits(r.valore))
		le.PutUint64(b[o+292:], math.Float64bits(r.valore-10))
		le.PutUint64(b[o+300:], math.Float64bits(r.valore+5))
		le.PutUint64(b[o+308:], math.Float64bits(r.valore-2))
	}
	return b
}

var adesso = time.Date(2026, 11, 29, 18, 0, 0, 0, time.UTC)

const gradiANSI = "\xb0C" // "°C" come lo scrive HWiNFO (ANSI)

func TestHWiNFORyzen(t *testing.T) {
	b := dump(FirmaHWiNFO, adesso, []string{"System: ASUS", "CPU [#0]: AMD Ryzen 7 7800X3D: Enhanced", "GPU [#0]: NVIDIA GeForce RTX 4070"}, []finta{
		{1, 0, "CPU", gradiANSI, 55}, // sensore della scheda madre: non è il migliore
		{6, 1, "Core 0 Clock (perf #1)", "MHz", 4800},
		{1, 1, "CPU (Tctl/Tdie)", gradiANSI, 72.4},
		{1, 1, "CPU CCD1 (Tdie)", gradiANSI, 70.1},
		{1, 2, "GPU Temperature", gradiANSI, 61},
	}, dimSensoreMin+128, dimLetturaMin+144)
	l, err := LeggiHWiNFO(b, adesso.Add(2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if l.Fonte != FonteHWiNFO || l.Gradi != 72.4 || l.Nome != "CPU (Tctl/Tdie)" {
		t.Fatalf("letto %+v", l)
	}
}

func TestHWiNFOIntelPreferisceCPUPackage(t *testing.T) {
	b := dump(FirmaHWiNFO, adesso, []string{"CPU [#0]: Intel Core i5-12400F: DTS"}, []finta{
		{1, 0, "Core Max", "°C", 81}, // UTF-8
		{1, 0, "CPU Package", "°C", 78},
		{5, 0, "CPU Package Power", "W", 65},
	}, dimSensoreMin, dimLetturaMin)
	l, err := LeggiHWiNFO(b, adesso)
	if err != nil || l.Gradi != 78 || l.Nome != "CPU Package" {
		t.Fatalf("letto %+v, %v", l, err)
	}
}

func TestHWiNFOSoloCoreMaxEFahrenheit(t *testing.T) {
	b := dump(FirmaHWiNFO, adesso, []string{"CPU"}, []finta{{1, 0, "Core Max", "\xb0F", 176}}, dimSensoreMin, dimLetturaMin)
	l, err := LeggiHWiNFO(b, adesso)
	if err != nil || math.Abs(l.Gradi-80) > 0.01 {
		t.Fatalf("letto %+v, %v", l, err)
	}
}

func TestHWiNFOErrori(t *testing.T) {
	ok := dump(FirmaHWiNFO, adesso, []string{"CPU"}, []finta{{1, 0, "CPU Package", gradiANSI, 60}}, dimSensoreMin, dimLetturaMin)
	casi := []struct {
		nome string
		b    []byte
		ora  time.Time
		err  error
	}{
		{"vuota", nil, adesso, ErrCorta},
		{"spenta", dump(FirmaHWiNFOMorta, adesso, nil, nil, dimSensoreMin, dimLetturaMin), adesso, ErrSpenta},
		{"firma sbagliata", dump(0x12345678, adesso, nil, nil, dimSensoreMin, dimLetturaMin), adesso, ErrFirma},
		{"tagliata", ok[:len(ok)-10], adesso, ErrCorta},
		{"vecchia", ok, adesso.Add(5 * time.Minute), ErrVecchia},
		{"senza processore", dump(FirmaHWiNFO, adesso, []string{"GPU"}, []finta{{1, 0, "GPU Temperature", gradiANSI, 60}}, dimSensoreMin, dimLetturaMin), adesso, ErrNessuna},
		{"valore assurdo", dump(FirmaHWiNFO, adesso, []string{"CPU"}, []finta{{1, 0, "CPU Package", gradiANSI, 255}}, dimSensoreMin, dimLetturaMin), adesso, ErrNessuna},
		{"etichetta di un altro tipo", dump(FirmaHWiNFO, adesso, []string{"CPU"}, []finta{{2, 0, "CPU Package", "V", 1.2}}, dimSensoreMin, dimLetturaMin), adesso, ErrNessuna},
	}
	for _, c := range casi {
		if _, err := LeggiHWiNFO(c.b, c.ora); !errors.Is(err, c.err) {
			t.Errorf("%s: errore %v, volevo %v", c.nome, err, c.err)
		}
	}
	// dimensioni impossibili nell'intestazione
	rotta := append([]byte(nil), ok...)
	binary.LittleEndian.PutUint32(rotta[36:], 8)
	if _, err := LeggiHWiNFO(rotta, adesso); !errors.Is(err, ErrStruttura) {
		t.Errorf("dimensione lettura 8: %v", err)
	}
	binary.LittleEndian.PutUint32(rotta[36:], dimLetturaMin)
	binary.LittleEndian.PutUint32(rotta[40:], 1<<30)
	if _, err := LeggiHWiNFO(rotta, adesso); !errors.Is(err, ErrStruttura) {
		t.Errorf("troppe letture: %v", err)
	}
	// ora zero: niente controllo dell'età
	if l, err := LeggiHWiNFO(ok, time.Time{}); err != nil || l.Gradi != 60 {
		t.Errorf("senza ora: %+v %v", l, err)
	}
}

func TestPlausibile(t *testing.T) {
	casi := []struct {
		fonte string
		g     float64
		ok    bool
	}{
		{FonteZona, 19.9, false}, {FonteZona, 20, true}, {FonteZona, 65, true}, {FonteZona, 110, true}, {FonteZona, 110.1, false},
		{FonteZona, -273.15, false}, {FonteZona, math.NaN(), false},
		{FonteHWiNFO, 9, false}, {FonteHWiNFO, 35, true}, {FonteHWiNFO, 118, true}, {FonteLHM, 126, false}, {FonteOHM, math.Inf(1), false},
	}
	for _, c := range casi {
		if Plausibile(c.fonte, c.g) != c.ok {
			t.Errorf("Plausibile(%q, %v) != %v", c.fonte, c.g, c.ok)
		}
	}
}

func TestScegliFonte(t *testing.T) {
	h := Lettura{Gradi: 70, Fonte: FonteHWiNFO}
	l := Lettura{Gradi: 71, Fonte: FonteLHM}
	o := Lettura{Gradi: 72, Fonte: FonteOHM}
	z := Lettura{Gradi: 45, Fonte: FonteZona}
	if r, ok := Scegli(z, o, l, h); !ok || r.Fonte != FonteHWiNFO {
		t.Errorf("con tutte: %+v", r)
	}
	if r, ok := Scegli(z, o, l); !ok || r.Fonte != FonteLHM {
		t.Errorf("senza HWiNFO: %+v", r)
	}
	if r, ok := Scegli(z, o); !ok || r.Fonte != FonteOHM {
		t.Errorf("solo OHM e zona: %+v", r)
	}
	if r, ok := Scegli(z); !ok || r.Fonte != FonteZona {
		t.Errorf("solo zona: %+v", r)
	}
	// una fonte migliore ma assurda non vince
	if r, ok := Scegli(Lettura{Gradi: 0, Fonte: FonteHWiNFO}, z); !ok || r.Fonte != FonteZona {
		t.Errorf("HWiNFO a 0: %+v", r)
	}
	// zona termica finta (sotto 20 o sopra 110): nessuna fonte
	if _, ok := Scegli(Lettura{Gradi: 16.8, Fonte: FonteZona}); ok {
		t.Error("zona a 16,8 °C accettata")
	}
	if _, ok := Scegli(); ok {
		t.Error("nessuna lettura ma ok")
	}
}

func TestLivelloENomi(t *testing.T) {
	for g, want := range map[float64]string{45: "verde", 80: "verde", 80.5: "giallo", 90: "giallo", 90.1: "rosso", 98: "rosso"} {
		if Livello(g) != want {
			t.Errorf("Livello(%v) = %s, volevo %s", g, Livello(g), want)
		}
	}
	for _, f := range Ordine {
		if NomeFonte(f) == "" {
			t.Errorf("fonte %q senza nome", f)
		}
	}
	if NomeFonte(FonteZona) != "zona termica (stima)" {
		t.Error("la zona termica deve dire che è una stima")
	}
}

// REVISIONE-33 B6: un PC con moltissimi sensori (più di 4096 letture) non scarta più HWiNFO.
func TestHWiNFOMoltiSensori(t *testing.T) {
	letture := make([]finta, 0, 6001)
	for i := 0; i < 6000; i++ {
		letture = append(letture, finta{6, 0, "Clock " + strconv.Itoa(i), "MHz", 4000})
	}
	letture = append(letture, finta{1, 0, "CPU Package", gradiANSI, 63})
	b := dump(FirmaHWiNFO, adesso, []string{"CPU [#0]: Intel Core i9-14900K: DTS"}, letture, dimSensoreMin, dimLetturaMin)
	l, err := LeggiHWiNFO(b, adesso)
	if err != nil || l.Gradi != 63 {
		t.Fatalf("%+v %v", l, err)
	}
}

func TestVentoleHWiNFO(t *testing.T) {
	b := dump(FirmaHWiNFO, adesso, []string{"ASUS ROG STRIX B650E-F (Nuvoton NCT6799D)"}, []finta{
		{1, 0, "CPU", gradiANSI, 55},
		{3, 0, "CPU", "RPM", 1243.6},
		{3, 0, "Chassis1", "RPM", 0}, // ferma: si mostra con 0 giri (3.3.3)
		{3, 0, "AIO Pump", "RPM", 2700},
		{3, 0, "Rotta", "RPM", math.NaN()},
	}, dimSensoreMin, dimLetturaMin)
	v := VentoleHWiNFO(b, adesso)
	if len(v) != 3 || v[0].Giri != 1244 || v[1].Giri != 0 || v[2].Giri != 2700 {
		t.Fatalf("ventole: %+v", v)
	}
	if v[0].Nome != "Etichetta dell'utente CPU" {
		t.Fatalf("nome della ventola: %q", v[0].Nome)
	}
	if VentoleHWiNFO(b, adesso.Add(5*time.Minute)) != nil {
		t.Fatal("una memoria vecchia non deve dare ventole")
	}
	if VentoleHWiNFO(b[:20], adesso) != nil {
		t.Fatal("memoria corta")
	}
}
