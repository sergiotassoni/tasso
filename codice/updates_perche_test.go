package main

import "testing"

// Assemblaggio 3.3.2 (richiesta di Sergio): il motivo per cui un programma non si è aggiornato arriva
// accanto al programma nella ricerca dopo; quelli aggiornati o spariti non lo portano più.
func TestAssemblaggioPercheAggiornamenti(t *testing.T) {
	esitiAgg = map[string]esitoAgg{}
	ricordaEsitoAgg(`--id "EpicGames.EpicGamesLauncher"`, "nonapplicabile", "0x8A15002B", "")
	ricordaEsitoAgg(`--id "Glarysoft.GlaryUtilities"`, "impronta", "0x8A150011", "")
	ricordaEsitoAgg(`--id "Certum.SimplySignDesktop"`, "tecnologia", "0x8A15008E", "")
	ricordaEsitoAgg(`--id "GitHub.GitHubDesktop"`, "ok", "0", "")
	ricordaEsitoAgg(`--id "OpenAI.Codex"`, "nonattivo", "0", "")
	if esitiAgg["openai.codex"].Esito != "nonattivo" {
		t.Error("winget dice fatto ma la versione è quella di prima: il motivo va ricordato")
	}
	ricordaEsitoAgg(`--name "Programma Senza Id"`, "no", "0x80070643", "1603")
	items := []interface{}{
		map[string]interface{}{"id": "EpicGames.EpicGamesLauncher", "name": "Epic Games Launcher"},
		map[string]interface{}{"id": "Glarysoft.GlaryUtilities", "name": "Glary Utilities"},
		map[string]interface{}{"id": "Certum.SimplySignDesktop", "name": "SimplySign Desktop"},
		map[string]interface{}{"id": "GitHub.GitHubDesktop", "name": "GitHub Desktop"},
		map[string]interface{}{"id": "", "name": "Programma Senza Id"},
	}
	aggiungiPercheAgg(items)
	voglio := []string{"nonapplicabile", "impronta", "tecnologia", "", "no"}
	for i, x := range items {
		p, _ := x.(map[string]interface{})["perche"].(string)
		if p != voglio[i] {
			t.Errorf("programma %d: perche %q, voglio %q", i, p, voglio[i])
		}
	}
	if c, _ := items[4].(map[string]interface{})["codice"].(string); c != "1603" {
		t.Errorf("codice dell'installatore: %q", c)
	}
	// alla ricerca dopo Epic non c'è più (aggiornato aprendolo): il suo motivo si dimentica
	aggiungiPercheAgg(items[1:2])
	if _, ok := esitiAgg["epicgames.epicgameslauncher"]; ok {
		t.Error("motivo di un programma non più nell'elenco ricordato lo stesso")
	}
	// riprovato e riuscito: niente motivo
	ricordaEsitoAgg(`--id "Glarysoft.GlaryUtilities"`, "ok", "0", "")
	it := []interface{}{map[string]interface{}{"id": "Glarysoft.GlaryUtilities", "name": "Glary Utilities"}}
	aggiungiPercheAgg(it)
	if _, ok := it[0].(map[string]interface{})["perche"]; ok {
		t.Error("programma aggiornato con il motivo vecchio")
	}
	if chiaveDaSel(`--id "A.B"`) != "a.b" || chiaveDaSel(`--name "Nome X"`) != "n:Nome X" || chiaveDaSel("x") != "" {
		t.Error("chiaveDaSel")
	}
}
