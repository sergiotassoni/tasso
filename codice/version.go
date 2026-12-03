package main

// Controllo aggiornamenti: Tasso legge il file VERSION sul sito del progetto e dice se c'è
// una versione più nuova di quella attuale. L'aggiornamento parte solo se lo chiedi tu (selfupdate.go).

import (
	"bytes"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const versionURL = "https://raw.githubusercontent.com/sergiotassoni/tasso/main/VERSION"
const downloadURL = "https://github.com/sergiotassoni/tasso/raw/main/Tasso.zip"

// Contatto: niente più server Discord di Tasso (deciso il 4/11/2026), solo email.
const discordURL = "mailto:tasso.services@proton.me?subject=Tasso"

// versioneNelFile: il numero di versione scritto dentro Tasso.exe, in chiaro. Quando Tasso si
// aggiorna con Tasso.zip lo cerca nel file scaricato: deve essere proprio la versione annunciata e
// più nuova di questa. Così nessuno può far "aggiornare" a un Tasso vecchio (anche se firmato davvero
// da Sergio) mettendo un numero alto nel file VERSION del sito.
var versioneNelFile = marcaVersione + appVersion + ";"

const marcaVersione = "TASSO-VERSIONE="

// versioneDentro: la versione scritta dentro un Tasso.exe ("" se non c'è o se ce ne sono due diverse).
func versioneDentro(exe []byte) string {
	if !strings.HasPrefix(versioneNelFile, marcaVersione) { // tiene versioneNelFile dentro l'exe
		return ""
	}
	trovata := ""
	for resto := exe; ; {
		i := bytes.Index(resto, []byte(marcaVersione))
		if i < 0 {
			break
		}
		resto = resto[i+len(marcaVersione):]
		j := 0
		for j < len(resto) && j <= 20 && (resto[j] == '.' || (resto[j] >= '0' && resto[j] <= '9')) {
			j++
		}
		if j == 0 || j > 20 || j >= len(resto) || resto[j] != ';' {
			continue // il solo prefisso (usato per cercare), non una versione
		}
		v := string(resto[:j])
		if trovata != "" && trovata != v {
			return ""
		}
		trovata = v
	}
	return trovata
}

// parseVer trasforma "2.3" in numeri confrontabili (2,3).
func parseVer(s string) []int {
	var out []int
	for _, p := range strings.Split(strings.TrimSpace(s), ".") {
		n, _ := strconv.Atoi(strings.TrimSpace(p))
		out = append(out, n)
	}
	return out
}

// verNewer dice se a è più recente di b.
func verNewer(a, b string) bool {
	av, bv := parseVer(a), parseVer(b)
	for i := 0; i < len(av) || i < len(bv); i++ {
		x, y := 0, 0
		if i < len(av) {
			x = av[i]
		}
		if i < len(bv) {
			y = bv[i]
		}
		if x != y {
			return x > y
		}
	}
	return false
}

func checkUpdate() map[string]interface{} {
	// Ecosistema Tasso (ecoupdate.go): se c'è qualcosa di nuovo si aggiorna con TassoSetup.exe.
	eco := checkEcoUpdate()
	if n, _ := eco["newer"].(bool); n {
		eco["prova"], eco["msgProva"] = provaAgg() // F14-20, sorpresa-12 (senza permessi)
		return eco
	}
	res := map[string]interface{}{"current": appVersion, "download": downloadURL}
	if eco != nil {
		res["componenti"] = eco["componenti"] // da mostrare; se c'è solo Tasso.zip più nuovo, vale quello
	}
	client := clientInternet(12 * time.Second)
	req, _ := http.NewRequest("GET", versionURL, nil)
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := client.Do(req)
	if err != nil {
		res["error"] = msgSenzaRete("Non riesco a controllare gli aggiornamenti: controlla la connessione.", err)
		return res
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		res["error"] = "Controllo aggiornamenti non disponibile ora, riprova più tardi."
		return res
	}
	buf, _ := io.ReadAll(io.LimitReader(resp.Body, 64))
	latest := strings.TrimSpace(string(buf))
	// Solo cifre e punti, così una pagina di errore non diventa un "numero di versione".
	if latest == "" || len(latest) > 20 {
		res["error"] = "Controllo aggiornamenti non riuscito."
		return res
	}
	for _, c := range latest {
		if (c < '0' || c > '9') && c != '.' {
			res["error"] = "Controllo aggiornamenti non riuscito."
			return res
		}
	}
	res["latest"] = latest
	res["newer"] = verNewer(latest, appVersion)
	if res["newer"] == true {
		// F14-20: una versione di prova non firmata non si aggiorna da sola: la finestra non fa
		// partire il conto alla rovescia e lo dice subito
		res["prova"], res["msgProva"] = provaAgg()
	}
	return res
}
