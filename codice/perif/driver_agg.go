package perif

// Driver nuovi di Windows Update nel riquadro "Aggiornamenti dei programmi" (pagina Programmi), richiesta
// di Sergio per la 3.3.2. Solo lettura: la ricerca ufficiale di Windows Update (Microsoft.Update.Session,
// IUpdateSearcher, "IsInstalled=0 and Type='Driver'"), con un tempo massimo deciso da Tasso (runPS).
// Tasso non installa niente: ogni driver ha il pulsante che apre Windows Update, driver facoltativi
// (PaginaWU), dove li installi tu.

import (
	"encoding/json"
	"sort"
	"strings"
)

// AggScript: la ricerca. Scrive una riga JSON: {"ok":true,"items":[{title,maker,cls}]} oppure
// {"ok":false,"err":"0x8024..."} (il codice di Windows Update, per il registro). Nascosti esclusi.
const AggScript = `
try {
  $s = New-Object -ComObject Microsoft.Update.Session
  $se = $s.CreateUpdateSearcher()
  try { $se.ServerSelection = 2 } catch {}
  $res = $se.Search("IsInstalled=0 and Type='Driver' and IsHidden=0")
  $out = New-Object System.Collections.ArrayList
  foreach ($u in $res.Updates) {
    [void]$out.Add([ordered]@{ title = [string]$u.Title; maker = [string]$u.DriverManufacturer; cls = [string]$u.DriverClass })
  }
  [Console]::Out.WriteLine('JSON ' + (ConvertTo-Json -InputObject ([ordered]@{ ok = $true; items = @($out) }) -Compress -Depth 4))
} catch {
  $h = ''; try { $h = '0x{0:X8}' -f $_.Exception.HResult } catch {}
  [Console]::Out.WriteLine('JSON ' + (ConvertTo-Json -InputObject ([ordered]@{ ok = $false; err = $h }) -Compress))
}
`

// Agg: un driver nuovo, pronto per la pagina. Classe è il nome semplice in italiano (la pagina lo
// traduce con _t), vuoto se la classe di Windows non è nell'elenco.
type Agg struct {
	Nome       string `json:"nome"`
	Produttore string `json:"produttore"`
	Classe     string `json:"classe"`
}

// RisultatoAgg: quello che va alla pagina. Errore: "" (tutto bene), "wu" (Windows Update ha detto di
// no), "tempo" (non ha risposto in tempo o la risposta non si legge).
type RisultatoAgg struct {
	Ok     bool   `json:"ok"`
	Items  []Agg  `json:"items"`
	Errore string `json:"errore"`
	Codice string `json:"codice,omitempty"`
}

// classiDriver: la classe di Windows (DriverClass, senza maiuscole) → il nome semplice.
var classiDriver = map[string]string{
	"display":           "Scheda video",
	"net":               "Rete",
	"bluetooth":         "Bluetooth",
	"media":             "Audio",
	"audioendpoint":     "Audio",
	"system":            "Sistema",
	"usb":               "USB",
	"hidclass":          "Mouse, tastiera e controller",
	"keyboard":          "Tastiera",
	"mouse":             "Mouse",
	"firmware":          "Firmware (BIOS)",
	"camera":            "Webcam",
	"image":             "Webcam",
	"printer":           "Stampante",
	"monitor":           "Monitor",
	"battery":           "Batteria",
	"sensor":            "Sensori",
	"biometric":         "Lettore di impronte",
	"scsiadapter":       "Dischi",
	"hdc":               "Dischi",
	"diskdrive":         "Dischi",
	"extension":         "Componente del driver",
	"softwarecomponent": "Componente del driver",
}

// ClassiNomi: tutti i nomi semplici (per i test delle traduzioni).
func ClassiNomi() []string {
	visti := map[string]bool{}
	var out []string
	for _, v := range classiDriver {
		if !visti[v] {
			visti[v] = true
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}

// pulisci: niente a capo, niente caratteri di controllo, al massimo n caratteri.
func pulisci(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		s = string(r[:n-1]) + "…"
	}
	return s
}

// MaxAgg: al massimo tanti driver nell'elenco (Windows Update ne dà di solito pochi).
const MaxAgg = 50

// LeggiAgg legge la riga JSON dello script. Vuota o rotta = Windows Update non ha risposto in tempo
// (runPS ferma lo script quando passa il tempo massimo). Toglie i doppioni (stesso nome) e quelli senza
// nome; ordina per nome.
func LeggiAgg(js string) RisultatoAgg {
	var raw struct {
		Ok    bool `json:"ok"`
		Err   string
		Items []struct {
			Title string `json:"title"`
			Maker string `json:"maker"`
			Cls   string `json:"cls"`
		} `json:"items"`
	}
	if strings.TrimSpace(js) == "" || json.Unmarshal([]byte(js), &raw) != nil {
		return RisultatoAgg{Errore: "tempo", Items: []Agg{}}
	}
	if !raw.Ok {
		c := pulisci(raw.Err, 12)
		if !strings.HasPrefix(c, "0x") {
			c = ""
		}
		return RisultatoAgg{Errore: "wu", Codice: c, Items: []Agg{}}
	}
	out := RisultatoAgg{Ok: true, Items: []Agg{}}
	visti := map[string]bool{}
	for _, it := range raw.Items {
		n := pulisci(it.Title, 160)
		k := strings.ToLower(n)
		if n == "" || visti[k] {
			continue
		}
		visti[k] = true
		out.Items = append(out.Items, Agg{Nome: n, Produttore: pulisci(it.Maker, 60), Classe: classiDriver[strings.ToLower(strings.TrimSpace(it.Cls))]})
	}
	sort.SliceStable(out.Items, func(i, j int) bool { return strings.ToLower(out.Items[i].Nome) < strings.ToLower(out.Items[j].Nome) })
	if len(out.Items) > MaxAgg {
		out.Items = out.Items[:MaxAgg]
	}
	return out
}
