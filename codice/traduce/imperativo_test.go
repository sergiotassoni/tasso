package traduce

import "testing"

// righe vere del banco video (r1–r7, traduttore veloce) e casi che devono restare uguali
func TestIstruzioniAlTu(t *testing.T) {
	casi := []struct{ en, it, atteso string }{
		{"Reach the bridge", "Raggiungere il ponte", "Raggiungi il ponte"},
		{"Press Q to show the current objective", "Premere Q per mostrare l'obiettivo attuale", "Premi Q per mostrare l'obiettivo attuale"},
		{"Press to fire your weapon.", "Premere per sparare la vostra arma.", "Premi per sparare la tua arma."},
		{"Tap Q to quickly throw the item. Hold Q to aim.", "Toccare Q per lanciare rapidamente l'elemento. Tenere Q per mirare.",
			"Tocca Q per lanciare rapidamente l'elemento. Tieni Q per mirare."},
		{"Escape the sniper", "Sfuggire al cecchino", "Sfuggi al cecchino"},
		{"PRESS TO INTERACT WITH OBJECTS", "PREMERE PER INTERAGIRE CON GLI OGGETTI", "PREMI PER INTERAGIRE CON GLI OGGETTI"},
		{"Stand in front of the rock... Pick up the rock", "Stare davanti alla roccia... Prendi la roccia", "Stai davanti alla roccia... Prendi la roccia"},
		{"Find a way out", "Trovare una via d'uscita", "Trova una via d'uscita"},
		{"Finish the job", "Finire il lavoro", "Finisci il lavoro"},
		{"Hide behind the wall", "Nascondersi dietro il muro", "Nasconditi dietro il muro"},
		{"Interact with the door", "Interagire con la porta", "Interagisci con la porta"},
		{"Go to the bridge", "Andare al ponte", "Vai al ponte"},
		{"Reach your apartment.", "Raggiungete il vostro appartamento.", "Raggiungi il tuo appartamento."},
		{"Follow the guard", "Seguite la guardia", "Segui la guardia"},
		// restano uguali
		{"Power", "Potere", "Potere"},                                                                           // non è un comando
		{"Living is hard", "Vivere è difficile", "Vivere è difficile"},                                          // gerundio
		{"Military base", "Militare base", "Militare base"},                                                     // non è un verbo dell'elenco
		{"hold a maximum of 200 rupees.", "tenere un massimo di 200 rupie.", "tenere un massimo di 200 rupie."}, // seguito di una frase
		{"Press E", "Premi E", "Premi E"},                                                                       // già al tu
		{"Press to aim and to activate the device", "Premere per mirare e attivare il dispositivo", "Premi per mirare e attivare il dispositivo"},
	}
	for _, c := range casi {
		if g := istruzioniAlTu(c.en, c.it); g != c.atteso {
			t.Errorf("%q: %q, atteso %q", c.en, g, c.atteso)
		}
	}
	// passa anche dai ritocchi di tutte le traduzioni (memoria compresa)
	if g := correggiTerminiFrase("Reach the device", "Raggiungere il dispositivo"); g != "Raggiungi il dispositivo" {
		t.Errorf("correggiTerminiFrase: %q", g)
	}
}

func TestRiflessiviDalVoi(t *testing.T) {
	for in, atteso := range map[string]string{
		"Godetevi la vostra vita":    "Goditi la tua vita",
		"Preparatevi alla battaglia": "Preparati alla battaglia",
	} {
		if got, _ := fraseAlTu(in); got != atteso {
			t.Errorf("%q -> %q, atteso %q", in, got, atteso)
		}
	}
}
