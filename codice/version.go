package main

// Controllo aggiornamenti: Tasso legge il file VERSION sul sito del progetto e dice se c'è
// una versione più nuova di quella attuale. L'aggiornamento parte solo se lo chiedi tu (selfupdate.go).

import (
	"bytes"
	"encoding/hex"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"tasso/ecoagg"
)

const versionURL = "https://raw.githubusercontent.com/sergiotassoni/tasso/main/VERSION"
const downloadURL = "https://github.com/sergiotassoni/tasso/raw/main/Tasso.zip"

// P10 "ponte" degli aggiornamenti: i Tasso già installati (3.3.2 e prima) leggono per sempre i file su
// main, che restano fermi alla 3.3.3. Dalla 3.3.3 Tasso guarda PRIMA l'elenco dell'ultima Release
// pubblicata (releases/latest) e scarica dall'indirizzo fissato sul tag della versione letta
// (releases/download/v<versione>/...): così il file è proprio quello dell'elenco, anche se "latest"
// cambia tra le due richieste. Se la Release non c'è ancora (o non ha niente di più nuovo) resta il
// controllo di prima su main: nessun Tasso resta senza aggiornamenti. I controlli (impronta, firma,
// "mai indietro", prova dell'installatore) sono gli stessi per le due strade.
const (
	releaseBase        = "https://github.com/sergiotassoni/tasso/releases"
	releaseElencoTasso = releaseBase + "/latest/download/Tasso.sha256"
	releaseElencoSetup = releaseBase + "/latest/download/" + ecoagg.NomeManifesto
)

// urlRelease: l'indirizzo di un file della Release di quella versione ("" se la versione non è solo
// cifre e punti: niente pezzi di indirizzo presi dalla rete).
func urlRelease(ver, nome string) string {
	if !ecoagg.VersioneValida(ver) || nome == "" || strings.ContainsAny(nome, "/\\?#%") {
		return ""
	}
	return releaseBase + "/download/v" + ver + "/" + nome
}

// leggiElencoTasso: l'elenco Tasso.sha256 di una Release, "impronta  Tasso.zip  versione" (la versione
// qui è obbligatoria: dice anche da quale Release scaricare).
func leggiElencoTasso(b []byte) (sha, ver string, ok bool) {
	riga := strings.SplitN(strings.ReplaceAll(string(b), "\r", ""), "\n", 2)[0]
	f := strings.Fields(riga)
	if len(f) < 3 || f[1] != "Tasso.zip" || !ecoagg.VersioneValida(f[2]) {
		return "", "", false
	}
	sha = strings.ToLower(f[0])
	if h, err := hex.DecodeString(sha); err != nil || len(h) != 32 {
		return "", "", false
	}
	return sha, f[2], true
}

// elencoTassoRelease: la versione più nuova di questa nelle Release (ok false = niente Release, elenco
// strano o niente di più nuovo: allora vale il controllo su main).
func elencoTassoRelease() (sha, ver string, ok bool) {
	b, err := httpGet(releaseElencoTasso, 200, 12*time.Second)
	if err != nil {
		return "", "", false
	}
	sha, ver, ok = leggiElencoTasso(b)
	if !ok || !verNewer(ver, appVersion) || urlRelease(ver, "Tasso.zip") == "" {
		return "", "", false
	}
	return sha, ver, true
}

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
	if eco == nil {
		// V1 (3.3.3): Tasso installato con l'installatore ma il manifesto (TassoSetup.sha256) non si legge:
		// niente ripiego sul solo Tasso.zip (aggiornerebbe Tasso.exe senza Zip, PDF e Studio).
		if _, st := ecoInstallato(); st != nil {
			res["error"] = "Non riesco a controllare gli aggiornamenti: controlla la connessione."
			return res
		}
	}
	if eco != nil {
		// S07 (3.3.3): Tasso installato con l'installatore e manifesto letto, niente di nuovo:
		// è aggiornato. Niente ripiego sul solo Tasso.zip (aggiornerebbe Tasso.exe senza Zip, PDF
		// e Studio): l'ecosistema si aggiorna solo con TassoSetup e il suo manifesto. Il ripiego
		// su Tasso.zip/Release/main resta solo per le copie portatili.
		return eco
	}
	// P10: prima l'ultima Release; se non c'è o non ha niente di nuovo, main come prima
	if sha, ver, ok := elencoTassoRelease(); ok {
		z := urlRelease(ver, "Tasso.zip")
		res["latest"], res["newer"], res["sha"], res["zip"], res["download"] = ver, true, sha, z, z
		res["prova"], res["msgProva"] = provaAgg()
		return res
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
