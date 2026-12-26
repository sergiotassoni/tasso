package main

// Tasso Dock: download di Steam, giochi gratis di Epic, sconti della lista desideri di Steam,
// prossimo appuntamento di Outlook, batteria delle cuffie Bluetooth e meteo.
//
// Tutto letto da fonti vere: i file di Steam sul PC, le pagine pubbliche di Epic e Steam,
// Outlook aperto sul PC, Windows per le cuffie e Open-Meteo (senza account) per il meteo.
// Se una fonte non risponde quel pezzo non si vede: niente numeri inventati.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"tasso/dock"
)

// ------------------------------------------------------------------ download di Steam

type fzDown struct {
	nome      string
	scaricati int64
	totale    int64
	visto     time.Time // l'ultima volta che i byte sono cresciuti
}

// fzFileVisto: data e misura di un manifest all'ultima lettura (se non cambiano non lo rileggo).
type fzFileVisto struct {
	mod  int64 // ModTime in nanosecondi
	size int64
}

var (
	fzDownMu   sync.Mutex
	fzDowns    = map[string]*fzDown{} // file manifest -> stato
	fzDownOra  map[string]interface{}
	fzDownFile = map[string]fzFileVisto{} // file manifest -> com'era all'ultima lettura
)

// dockFzDownload: legge i file "appmanifest" di Steam. Un gioco è "in download" solo se i byte
// scaricati sono cresciuti negli ultimi 30 secondi (un download in pausa non si mostra).
func dockFzDownload(im dock.Impostazioni) {
	// in Ufficio i download di Steam non si mostrano, con l'isola nascosta non li vede nessuno
	if !im.Fa("download") || officeMode() || dockNascostaOra() {
		fzDownMu.Lock()
		fzDownOra = nil
		fzDownMu.Unlock()
		return
	}
	root := steamRoot()
	if root == "" {
		return
	}
	libs := []string{root}
	if b, err := os.ReadFile(filepath.Join(root, "steamapps", "libraryfolders.vdf")); err == nil {
		libs = append(libs, vdfValues(b, "path")...)
	}
	visti := map[string]bool{}
	ora := time.Now()
	var migliore *fzDown
	fzDownMu.Lock()
	defer fzDownMu.Unlock()
	fileOra := map[string]fzFileVisto{}
	defer func() { fzDownFile = fileOra }() // i file spariti si dimenticano
	for _, l := range libs {
		dir := filepath.Join(filepath.Clean(l), "steamapps")
		if visti[strings.ToLower(dir)] {
			continue
		}
		visti[strings.ToLower(dir)] = true
		files, _ := filepath.Glob(filepath.Join(dir, "appmanifest_*.acf"))
		for _, f := range files {
			st, err := os.Stat(f)
			if err != nil || st.Size() > 1<<20 {
				continue
			}
			k := strings.ToLower(f)
			ora1 := fzFileVisto{st.ModTime().UnixNano(), st.Size()}
			fileOra[k] = ora1
			if prima, ok := fzDownFile[k]; ok && prima == ora1 {
				// file uguale a 10 secondi fa: niente byte nuovi, non lo rileggo
				if d := fzDowns[k]; d != nil && !d.visto.IsZero() && ora.Sub(d.visto) < 30*time.Second {
					if migliore == nil || d.visto.After(migliore.visto) {
						migliore = d
					}
				}
				continue
			}
			b, err := os.ReadFile(f)
			if err != nil {
				delete(fileOra, k)
				continue
			}
			var tot, fatti int64
			if v := vdfValues(b, "BytesToDownload"); len(v) > 0 {
				tot, _ = strconv.ParseInt(v[0], 10, 64)
			}
			if v := vdfValues(b, "BytesDownloaded"); len(v) > 0 {
				fatti, _ = strconv.ParseInt(v[0], 10, 64)
			}
			nome := ""
			if v := vdfValues(b, "name"); len(v) > 0 {
				nome = v[0]
			}
			d := fzDowns[k]
			if tot <= 0 || fatti >= tot {
				delete(fzDowns, k)
				continue
			}
			if d == nil {
				d = &fzDown{nome: nome, scaricati: fatti, totale: tot}
				fzDowns[k] = d
				continue // la prima lettura non dice se sta scaricando
			}
			if fatti > d.scaricati {
				d.visto = ora
			}
			d.nome, d.scaricati, d.totale = nome, fatti, tot
			if !d.visto.IsZero() && ora.Sub(d.visto) < 30*time.Second {
				if migliore == nil || d.visto.After(migliore.visto) {
					migliore = d
				}
			}
		}
	}
	if migliore == nil {
		fzDownOra = nil
		return
	}
	fzDownOra = map[string]interface{}{
		"nome": migliore.nome, "fatti": migliore.scaricati, "totale": migliore.totale,
		"perc": float64(migliore.scaricati) * 100 / float64(migliore.totale), "da": "Steam",
	}
}

func dockDownloadOra() map[string]interface{} {
	fzDownMu.Lock()
	defer fzDownMu.Unlock()
	return fzDownOra
}

// ------------------------------------------------------------------ negozi

type fzOfferta struct {
	ID     string `json:"id"`
	Titolo string `json:"titolo"`
	Fine   int64  `json:"fine,omitempty"`
	URL    string `json:"url"`
	Sconto int    `json:"sconto,omitempty"`
	Prezzo string `json:"prezzo,omitempty"`
	Prima  string `json:"prima,omitempty"`
	// giochi gratis: il negozio (Epic, Steam, GOG) e la copertina larga del negozio (https)
	Negozio string `json:"negozio,omitempty"`
	Img     string `json:"-"`
}

var (
	fzNegMu        sync.Mutex
	fzGratis       []fzOfferta
	fzSconti       []fzOfferta
	fzScontiPerche string    // perché gli sconti non si leggono: "steam", "privata", "rete"; "" = letti
	fzGratisAt     time.Time // ultima lettura riuscita
	fzScontiAt     time.Time
	fzNegVisti     map[string]bool
	fzNegOrdine    []string // le chiavi viste, dalla più vecchia: si tengono le 500 più recenti
	fzNegCaricati  bool
)

func negVistiPath() string { return filepath.Join(appDir, "offerte-viste.json") }

// ancoraValide: solo le offerte non finite, e niente se l'ultima lettura è più vecchia di maxEta
// (gli sconti di Steam non dicono quando finiscono: valgono poco più dell'ultima lettura).
func ancoraValide(l []fzOfferta, letta time.Time, maxEta time.Duration) []fzOfferta {
	if time.Since(letta) > maxEta {
		return nil
	}
	ora := time.Now().Unix()
	var out []fzOfferta
	for _, o := range l {
		if o.Fine == 0 || o.Fine > ora {
			out = append(out, o)
		}
	}
	return out
}

// cambioSteam: l'ultimo cambio degli sconti di Steam fino a t (alle 10:00 ora del Pacifico, cioè
// le 17:00 UTC con l'ora legale americana e le 18:00 UTC senza). Calcolato qui: su Windows Go
// non ha il fuso America/Los_Angeles.
func cambioSteam(t time.Time) time.Time {
	t = t.UTC()
	for d := 0; d < 3; d++ {
		g := time.Date(t.Year(), t.Month(), t.Day()-d, 0, 0, 0, 0, time.UTC)
		c := g.Add(18 * time.Hour)
		if oraLegaleUSA(g) {
			c = g.Add(17 * time.Hour)
		}
		if !c.After(t) {
			return c
		}
	}
	return t
}

// prossimoCambioSteam: il primo cambio degli sconti dopo t (tra un cambio e l'altro passano 23-25 ore).
func prossimoCambioSteam(t time.Time) time.Time {
	c := cambioSteam(t.Add(26 * time.Hour))
	if p := cambioSteam(c.Add(-time.Second)); p.After(t) {
		c = p
	}
	return c
}

// oraLegaleUSA: il giorno g (UTC) è nell'ora legale americana (dalla seconda domenica di marzo
// alla prima domenica di novembre)? Il cambio avviene di notte, molto prima delle 10:00.
func oraLegaleUSA(g time.Time) bool {
	domenica := func(m time.Month, n int) time.Time {
		d := time.Date(g.Year(), m, 1, 0, 0, 0, 0, time.UTC)
		for d.Weekday() != time.Sunday {
			d = d.AddDate(0, 0, 1)
		}
		return d.AddDate(0, 0, 7*(n-1))
	}
	return !g.Before(domenica(time.March, 2)) && g.Before(domenica(time.November, 1))
}

func dockNegoziOra(im dock.Impostazioni) ([]fzOfferta, []fzOfferta) {
	if officeMode() {
		return nil, nil
	}
	fzNegMu.Lock()
	defer fzNegMu.Unlock()
	var g, s []fzOfferta
	if im.Fa("gratis") {
		g = ancoraValide(fzGratis, fzGratisAt, 12*time.Hour)
	}
	if im.Fa("sconti") {
		// letti prima dell'ultimo cambio di Steam: possono essere finiti, non si mostrano
		if fzScontiAt.After(cambioSteam(time.Now())) {
			s = ancoraValide(fzSconti, fzScontiAt, 65*time.Minute)
		}
	}
	return g, s
}

// dockNegoziLoop: in Gaming chiede ai negozi le offerte ogni 6 ore (la prima volta dopo 2 minuti;
// dopo un errore riprova tra 15 minuti). Le offerte nuove che l'isola non ha potuto mostrare
// (in partita, isola nascosta) riprova a mostrarle ogni 5 minuti.
// negSveglia: una funzione dei negozi appena accesa non aspetta il giro dei 5 minuti.
var negSveglia = make(chan struct{}, 1)

func negoziSveglia() {
	select {
	case negSveglia <- struct{}{}:
	default:
	}
}

func dockNegoziLoop() {
	defer guard("dock:negozi")
	var prossGratis, prossSconti time.Time
	aspetta := func(d time.Duration) {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-negSveglia:
			prossGratis, prossSconti = time.Time{}, time.Time{} // appena accese: si legge subito
		case <-t.C:
		}
	}
	aspetta(2 * time.Minute)
	for !dockChiusura.Load() {
		im := dockImp()
		if !im.Fa("sconti") {
			// spenti: il motivo di prima ("Steam non risponde") non vale più quando si riaccendono
			fzNegMu.Lock()
			fzScontiPerche = ""
			fzNegMu.Unlock()
		}
		if !officeMode() && !im.Nascosta { // isola nascosta: nessuno vedrebbe le offerte
			if im.Fa("gratis") && time.Now().After(prossGratis) {
				if l, err := gratisPerIsola(); err == nil {
					fzNegMu.Lock()
					fzGratis, fzGratisAt = l, time.Now()
					fzNegMu.Unlock()
					// la prossima lettura: tra 6 ore, o appena finisce un'offerta (arriva quella nuova)
					prossGratis = time.Now().Add(6 * time.Hour)
					for _, o := range l {
						if f := time.Unix(o.Fine, 0).Add(2 * time.Minute); o.Fine > 0 && f.After(time.Now()) && f.Before(prossGratis) {
							prossGratis = f
						}
					}
				} else {
					prossGratis = time.Now().Add(15 * time.Minute)
				}
			}
			if im.Fa("sconti") && time.Now().After(prossSconti) {
				if l, finiti, err := steamSconti(); err == nil {
					fzNegMu.Lock()
					fzSconti, fzScontiAt, fzScontiPerche = l, time.Now(), ""
					fzNegMu.Unlock()
					negDimenticaSconti(finiti)
					// ogni ora: uno sconto finito non deve restare nell'isola con un prezzo non più vero
					prossSconti = time.Now().Add(time.Hour)
					// e subito dopo il prossimo cambio delle 10:00 del Pacifico, se arriva prima
					if c := prossimoCambioSteam(time.Now()).Add(2 * time.Minute); c.Before(prossSconti) {
						prossSconti = c
					}
				} else {
					perche := "rete"
					switch {
					case errors.Is(err, errSteamNonTrovato):
						perche = "steam"
					case errors.Is(err, errListaVuota):
						perche = "privata"
					}
					fzNegMu.Lock()
					fzScontiPerche = perche
					fzNegMu.Unlock()
					prossSconti = time.Now().Add(15 * time.Minute)
				}
			}
			g, sc := dockNegoziOra(im)
			if dockNegoziNuove("gratis", g) {
				time.Sleep(9 * time.Second) // uno alla volta
			}
			dockNegoziNuove("sconto", sc)
		}
		aspetta(5 * time.Minute)
	}
}

// dockNegoziNuove: un'offerta mai vista allarga l'isola una volta sola (non sopra un gioco).
// La segno come vista solo se l'isola l'ha mostrata davvero.
func dockNegoziNuove(cosa string, l []fzOfferta) bool {
	fzNegMu.Lock()
	negVistiCarica()
	// uno sconto nuovo sullo stesso gioco (es. da -20% a -50%) è una notizia nuova
	chiave := func(o fzOfferta) string {
		if cosa == "sconto" {
			return cosa + ":" + o.ID + ":" + strconv.Itoa(o.Sconto)
		}
		// con la data di fine: lo stesso gioco regalato di nuovo più avanti è una notizia nuova
		return cosa + ":" + o.ID + ":" + strconv.FormatInt(o.Fine, 10)
	}
	var nuove []fzOfferta
	for _, o := range l {
		if !fzNegVisti[chiave(o)] {
			nuove = append(nuove, o)
		}
	}
	fzNegMu.Unlock()
	if len(nuove) == 0 {
		return false
	}
	// un'offerta non prende il posto di un avviso già allargato (una chiamata, un messaggio):
	// resta non vista e si riprova al giro dopo
	dk.mu.Lock()
	st := dk.stato
	dk.mu.Unlock()
	if st != dkFilo && st != dkAperto {
		return false
	}
	if !dockEventoMostra(cosa, map[string]interface{}{"lista": nuove}, 8*time.Second, true) {
		return false
	}
	fzNegMu.Lock()
	defer fzNegMu.Unlock()
	for _, o := range nuove {
		if k := chiave(o); !fzNegVisti[k] {
			fzNegVisti[k] = true
			fzNegOrdine = append(fzNegOrdine, k)
		}
	}
	negVistiSalva()
	return true
}

// negDimenticaSconti: toglie dalle offerte viste gli sconti dei giochi che adesso Steam dice senza
// sconto: quando lo stesso gioco tornerà scontato (anche con la stessa percentuale, in un'altra
// svendita) sarà di nuovo una notizia. Solo i giochi letti davvero senza sconto: un gioco di cui
// Steam non ha risposto resta com'è (niente avvisi doppi).
func negDimenticaSconti(nonScontati map[string]bool) {
	if len(nonScontati) == 0 {
		return
	}
	fzNegMu.Lock()
	defer fzNegMu.Unlock()
	negVistiCarica()
	tieni := fzNegOrdine[:0:0]
	tolte := false
	for _, k := range fzNegOrdine {
		// k = "sconto:steam:<app>:<percentuale>"
		if strings.HasPrefix(k, "sconto:") {
			if i := strings.LastIndexByte(k, ':'); i > len("sconto:") && nonScontati[k[len("sconto:"):i]] {
				delete(fzNegVisti, k)
				tolte = true
				continue
			}
		}
		tieni = append(tieni, k)
	}
	if tolte {
		fzNegOrdine = tieni
		negVistiSalva()
	}
}

// negVistiSalva: tiene (in memoria e nel file) solo le 500 chiavi più recenti. Con fzNegMu preso.
func negVistiSalva() {
	if n := len(fzNegOrdine); n > 500 {
		for _, k := range fzNegOrdine[:n-500] {
			delete(fzNegVisti, k)
		}
		fzNegOrdine = append([]string(nil), fzNegOrdine[n-500:]...)
	}
	if b, err := json.Marshal(fzNegOrdine); err == nil {
		_ = scriviFileApp(negVistiPath(), b, 0o644)
	}
}

// negVistiCarica: legge le offerte già viste dal file, la prima volta. Con fzNegMu preso.
func negVistiCarica() {
	if !fzNegCaricati {
		fzNegCaricati = true
		fzNegVisti = map[string]bool{}
		if b, err := leggiFileApp(negVistiPath()); err == nil && len(b) < 256<<10 {
			var v []string
			if json.Unmarshal(b, &v) == nil {
				for _, x := range v {
					if !fzNegVisti[x] {
						fzNegVisti[x] = true
						fzNegOrdine = append(fzNegOrdine, x)
					}
				}
			}
		}
	}
}

// epicGratis: i giochi gratis di adesso su Epic Games Store (pagina pubblica delle promozioni).
func epicGratis() ([]fzOfferta, error) {
	b, err := httpGet("https://store-site-backend-static-ipv4.ak.epicgames.com/freeGamesPromotions?locale=it&country=IT&allowCountries=IT", 4<<20, 20*time.Second)
	if err != nil {
		return nil, err
	}
	var r struct {
		Data struct {
			Catalog struct {
				SearchStore struct {
					Elements []struct {
						ID          string `json:"id"`
						Title       string `json:"title"`
						ProductSlug string `json:"productSlug"`
						URLSlug     string `json:"urlSlug"`
						CatalogNs   struct {
							Mappings []struct {
								PageSlug string `json:"pageSlug"`
							} `json:"mappings"`
						} `json:"catalogNs"`
						OfferMappings []struct {
							PageSlug string `json:"pageSlug"`
						} `json:"offerMappings"`
						KeyImages []struct {
							Type string `json:"type"`
							URL  string `json:"url"`
						} `json:"keyImages"`
						Price struct {
							TotalPrice struct {
								DiscountPrice int `json:"discountPrice"`
								OriginalPrice int `json:"originalPrice"`
							} `json:"totalPrice"`
						} `json:"price"`
						Promotions *struct {
							PromotionalOffers []struct {
								PromotionalOffers []struct {
									Start    string `json:"startDate"`
									End      string `json:"endDate"`
									Discount struct {
										Percentage int `json:"discountPercentage"`
									} `json:"discountSetting"`
								} `json:"promotionalOffers"`
							} `json:"promotionalOffers"`
						} `json:"promotions"`
					} `json:"elements"`
				} `json:"searchStore"`
			} `json:"Catalog"`
		} `json:"data"`
	}
	// catalogNs è un oggetto con dentro l'elenco "mappings" (la pagina del gioco su Epic)
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	ora := time.Now()
	var out []fzOfferta
	for _, e := range r.Data.Catalog.SearchStore.Elements {
		if e.Promotions == nil || e.Price.TotalPrice.DiscountPrice != 0 || e.Price.TotalPrice.OriginalPrice == 0 {
			continue
		}
		var fine time.Time
		attiva := false
		for _, g := range e.Promotions.PromotionalOffers {
			for _, o := range g.PromotionalOffers {
				s, e1 := time.Parse(time.RFC3339, o.Start)
				f, e2 := time.Parse(time.RFC3339, o.End)
				if e1 == nil && e2 == nil && !ora.Before(s) && ora.Before(f) && o.Discount.Percentage == 0 {
					attiva, fine = true, f
				}
			}
		}
		if !attiva || strings.TrimSpace(e.Title) == "" {
			continue
		}
		slug := ""
		for _, m := range e.OfferMappings {
			if m.PageSlug != "" {
				slug = m.PageSlug
				break
			}
		}
		if slug == "" {
			for _, m := range e.CatalogNs.Mappings {
				if m.PageSlug != "" {
					slug = m.PageSlug
					break
				}
			}
		}
		if slug == "" {
			slug = e.ProductSlug
		}
		u := "https://store.epicgames.com/it/free-games"
		if slug != "" && slugOk(slug) {
			u = "https://store.epicgames.com/it/p/" + url.PathEscape(slug)
		}
		u = sitoInLingua(u) // fin331-04: la pagina di Epic nella lingua di Tasso (drivers.go, sitiInLingua)
		img := ""
		for _, tipo := range []string{"OfferImageWide", "DieselStoreFrontWide", "featuredMedia", "Thumbnail", "DieselGameBoxWide"} {
			for _, k := range e.KeyImages {
				if img == "" && k.Type == tipo && copertinaIndirizzoOK(k.URL) && !strings.ContainsAny(k.URL, "\"\r\n <>") {
					img = k.URL
				}
			}
		}
		out = append(out, fzOfferta{ID: "epic:" + e.ID, Titolo: taglia(e.Title, 60), Fine: fine.Unix(), URL: u, Negozio: "Epic", Img: img})
		if len(out) >= 6 {
			break
		}
	}
	return out, nil
}

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9\-]{0,120}$`)

func slugOk(s string) bool { return slugRe.MatchString(s) }

// steamIDRecente: l'account Steam usato per ultimo su questo PC (loginusers.vdf).
func steamIDRecente() string {
	root := steamRoot()
	if root == "" {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(root, "config", "loginusers.vdf"))
	if err != nil || len(b) > 1<<20 {
		return ""
	}
	re := regexp.MustCompile(`"(7656\d{13})"\s*\{([^}]*)\}`)
	for _, m := range re.FindAllSubmatch(b, -1) {
		id := string(m[1])
		for _, v := range vdfValues(m[2], "MostRecent") {
			if v == "1" {
				return id
			}
		}
	}
	// nessuno segnato come l'ultimo: non indovino (su un PC condiviso sarebbe la lista di un altro)
	return ""
}

// steamSconti: i giochi della lista desideri di Steam che adesso sono scontati. Serve la lista
// desideri pubblica (Steam non la dà a nessuno se è privata). nonScontati: i giochi della lista che
// Steam dice sicuramente senza sconto adesso (per dimenticare gli sconti finiti, vedi dockNegoziLoop).
var (
	errSteamNonTrovato = errors.New("steam non trovato")
	errListaVuota      = errors.New("lista dei desideri vuota o privata")
)

// scontiPerche: perché gli sconti della lista dei desideri non si leggono ("" = si leggono).
func scontiPerche() string {
	fzNegMu.Lock()
	defer fzNegMu.Unlock()
	return fzScontiPerche
}

func steamSconti() (offerte []fzOfferta, nonScontati map[string]bool, err error) {
	id := steamIDRecente()
	if id == "" {
		return nil, nil, errSteamNonTrovato
	}
	b, err := httpGet("https://api.steampowered.com/IWishlistService/GetWishlist/v1/?steamid="+id, 2<<20, 20*time.Second)
	if err != nil {
		return nil, nil, err
	}
	var w struct {
		Response struct {
			Items []struct {
				AppID int `json:"appid"`
			} `json:"items"`
		} `json:"response"`
	}
	if err := json.Unmarshal(b, &w); err != nil {
		return nil, nil, err
	}
	if len(w.Response.Items) == 0 {
		return nil, nil, errListaVuota // lista dei desideri privata o vuota: Steam non la dà
	}
	// fino a 1000 giochi: 20 richieste da 50 all'ora, molto sotto il limite di Steam
	var ids []string
	for _, it := range w.Response.Items {
		if it.AppID > 0 && len(ids) < 1000 {
			ids = append(ids, strconv.Itoa(it.AppID))
		}
	}
	var out []fzOfferta
	nonScontati = map[string]bool{}
	for i := 0; i < len(ids); i += 50 {
		j := i + 50
		if j > len(ids) {
			j = len(ids)
		}
		b, err := httpGet("https://store.steampowered.com/api/appdetails?filters=price_overview&appids="+strings.Join(ids[i:j], ","), 2<<20, 20*time.Second)
		if err != nil {
			return nil, nil, err
		}
		var m map[string]struct {
			Success bool            `json:"success"`
			Data    json.RawMessage `json:"data"`
		}
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		for app, v := range m {
			if !v.Success {
				continue
			}
			var d struct {
				P struct {
					Sconto int    `json:"discount_percent"`
					Finale string `json:"final_formatted"`
					Prima  string `json:"initial_formatted"`
				} `json:"price_overview"`
			}
			if json.Unmarshal(v.Data, &d) != nil {
				continue
			}
			if d.P.Sconto <= 0 {
				nonScontati["steam:"+app] = true
				continue
			}
			out = append(out, fzOfferta{ID: "steam:" + app, Sconto: d.P.Sconto, Prezzo: d.P.Finale, Prima: d.P.Prima,
				URL: "https://store.steampowered.com/app/" + app})
		}
	}
	// a sconto uguale decide l'ID: gli stessi 6 giochi a ogni lettura (niente avvisi "nuovi" finti)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Sconto != out[j].Sconto {
			return out[i].Sconto > out[j].Sconto
		}
		return out[i].ID < out[j].ID
	})
	if len(out) > 6 {
		out = out[:6]
	}
	// i nomi: una richiesta per gioco scontato (sono pochi)
	var conNome []fzOfferta
	for _, o := range out {
		app := strings.TrimPrefix(o.ID, "steam:")
		b, err := httpGet("https://store.steampowered.com/api/appdetails?filters=basic&appids="+app, 2<<20, 20*time.Second)
		if err != nil {
			continue
		}
		var m map[string]struct {
			Success bool `json:"success"`
			Data    struct {
				Name string `json:"name"`
			} `json:"data"`
		}
		if json.Unmarshal(b, &m) != nil || !m[app].Success || strings.TrimSpace(m[app].Data.Name) == "" {
			continue
		}
		o.Titolo = taglia(m[app].Data.Name, 60)
		conNome = append(conNome, o)
	}
	return conNome, nonScontati, nil
}

// dockApriOfferta: apre la pagina del negozio (solo indirizzi di Epic e Steam).
func dockApriOfferta(u string) string {
	return apriGiocoNegozio(u) // l'app del negozio se c'è, altrimenti la pagina (solo Epic, Steam, GOG)
}

// ------------------------------------------------------------------ Outlook

// Outlook classico aperto: il prossimo appuntamento. Tasso gira da amministratore e da lì Windows
// non lascia vedere Outlook: lo script parte come utente normale (lo avvia la shell del desktop,
// vedi avviaDaUtente, senza finestra) e scrive il risultato in un file di Tasso.
const psAgenda = `
# AppLocker (modalità linguaggio limitato): niente funziona, lo si dice a Tasso (psLimitato)
if ($ExecutionContext.SessionState.LanguageMode -ne 'FullLanguage') { Set-Content -LiteralPath (Join-Path $PSScriptRoot 'agenda.json') -Value 'LIMITATO'; exit 3 }
$ErrorActionPreference = 'Stop'
# un solo script alla volta: il file resta bloccato finché questo PowerShell è vivo (se Outlook
# non risponde, Tasso lo vede e non ne avvia un altro)
try { $lk = [IO.File]::Open((Join-Path $PSScriptRoot 'agenda.lock'), 'OpenOrCreate', 'ReadWrite', 'None') } catch { exit }
$out = Join-Path $PSScriptRoot 'agenda.json'
function Scrivi($o) { $t = $out + '.tmp'; try { [IO.File]::WriteAllText($t, ($o | ConvertTo-Json -Compress -Depth 4), [Text.Encoding]::UTF8); Move-Item -Force $t $out } finally { Remove-Item -LiteralPath $t -Force -ErrorAction SilentlyContinue } }
$ol = $null
try { $ol = [Runtime.InteropServices.Marshal]::GetActiveObject('Outlook.Application') } catch { Scrivi @{ ok = $false; perche = 'chiuso'; t = [DateTimeOffset]::Now.ToUnixTimeSeconds() }; exit }
try {
  $cal = $ol.GetNamespace('MAPI').GetDefaultFolder(9)
  $it = $cal.Items
  $it.Sort('[Start]')
  $it.IncludeRecurrences = $true
  $da = (Get-Date).AddMinutes(-1); $a = (Get-Date).AddDays(2)
  $f = "[Start] <= '" + $a.ToString('g') + "' AND [End] >= '" + $da.ToString('g') + "'"
  $l = @(); $g = 0; $n = 0
  foreach ($i in $it.Restrict($f)) {
    if ($i.End -le (Get-Date)) { continue }
    if ($i.MeetingStatus -eq 5 -or $i.MeetingStatus -eq 7) { continue } # riunione annullata
    if ($i.AllDayEvent) { if ($g -ge 2) { continue }; $g++ } elseif ($i.Start -gt (Get-Date)) { $n++ }
    $l += [ordered]@{ titolo = [string]$i.Subject; inizio = ([DateTimeOffset]$i.Start).ToUnixTimeSeconds(); fine = ([DateTimeOffset]$i.End).ToUnixTimeSeconds(); luogo = [string]$i.Location; tutto = [bool]$i.AllDayEvent; stato = [int]$i.BusyStatus }
    if ($n -ge 3 -or $l.Count -ge 20) { break }
  }
  Scrivi @{ ok = $true; lista = $l; t = [DateTimeOffset]::Now.ToUnixTimeSeconds() }
} catch { Scrivi @{ ok = $false; perche = 'errore'; t = [DateTimeOffset]::Now.ToUnixTimeSeconds() } }
`

type fzAppuntamento struct {
	Titolo string `json:"titolo"`
	Inizio int64  `json:"inizio"`
	Fine   int64  `json:"fine"`
	Luogo  string `json:"luogo"`
	Tutto  bool   `json:"tutto"`
	Stato  int    `json:"stato"` // BusyStatus di Outlook: 0 libero, 1 provvisorio, 2 occupato, 3 fuori sede, 4 altrove
}

var (
	fzAgMu       sync.Mutex
	fzAgenda     []fzAppuntamento
	fzAgOk       bool
	fzAgPerche   string               // perché non si legge: "chiuso" (Outlook non risponde ancora), "errore" o "lettura"
	fzAgAt       time.Time            // ultima lettura arrivata
	fzAgAvvisati = map[string]int64{} // appuntamenti già avvisati -> inizio (quelli passati si tolgono)
)

// fzAgFresca: i dati di Outlook valgono solo se letti da poco e in Tasso Ufficio.
func fzAgFresca() bool { return officeMode() && time.Since(fzAgAt) < 12*time.Minute }

// dockAgendaOra: il prossimo appuntamento per l'isola, o perché non c'è ("perche"):
//   - "chiuso": nessun Outlook acceso (l'unico caso in cui l'isola dice "Apri Outlook")
//   - "nuovo": è acceso solo il nuovo Outlook (olk.exe), che non si lascia leggere
//   - "attesa": Outlook classico acceso, la prima lettura non è ancora arrivata ("—")
//   - "errore": Outlook classico acceso ma non risponde (lo script resta appeso o Outlook dà errore)
//   - "lettura": Tasso non riesce a leggere l'agenda (PowerShell bloccato, script mai partito):
//     Outlook può andare benissimo
//   - "assente": Outlook classico non è installato (l'isola non mostra la riga)
func dockAgendaOra() map[string]interface{} {
	if !officeMode() {
		return nil
	}
	pr := processiAccesi()
	if !pr["outlook.exe"] {
		if pr["olk.exe"] {
			return map[string]interface{}{"perche": "nuovo"}
		}
		if !outlookClassicoInstallato() {
			return map[string]interface{}{"perche": "assente"} // "Apri Outlook" sarebbe impossibile
		}
		return map[string]interface{}{"perche": "chiuso"}
	}
	fzAgMu.Lock()
	defer fzAgMu.Unlock()
	if !fzAgFresca() {
		return map[string]interface{}{"perche": "attesa"}
	}
	if !fzAgOk {
		if fzAgPerche == "chiuso" { // acceso ma non ancora pronto (appena aperto): si riprova
			return map[string]interface{}{"perche": "attesa"}
		}
		if fzAgPerche == "lettura" || fzAgPerche == "bloccati" { // G2-N2: script bloccati non è "Outlook non risponde"
			return map[string]interface{}{"perche": fzAgPerche}
		}
		return map[string]interface{}{"perche": "errore"}
	}
	ora := time.Now()
	mezzanotte := time.Date(ora.Year(), ora.Month(), ora.Day()+1, 0, 0, 0, 0, ora.Location()).Unix()
	if a, ok := agendaProssimo(fzAgenda, ora.Unix(), mezzanotte); ok {
		return map[string]interface{}{"titolo": a.Titolo, "inizio": a.Inizio, "fine": a.Fine, "luogo": a.Luogo, "adesso": a.Inizio <= ora.Unix()}
	}
	return map[string]interface{}{"vuota": true}
}

// agendaProssimo: l'appuntamento da mostrare, solo quelli di oggi (l'isola scrive "Nessun altro
// appuntamento oggi"). Un blocco lungo già cominciato ("In ufficio 9-18", segnato Libero o Altrove,
// o di 4 ore e più) non nasconde la riunione che viene dopo: si mostra lui solo se dopo non c'è niente.
func agendaProssimo(l []fzAppuntamento, ora, mezzanotte int64) (fzAppuntamento, bool) {
	var ripiego *fzAppuntamento
	for i := range l {
		a := l[i]
		if a.Fine <= ora || a.Tutto || a.Inizio >= mezzanotte {
			continue
		}
		if a.Inizio > ora {
			return a, true
		}
		if a.Stato != 0 && a.Stato != 4 && a.Fine-a.Inizio < 4*3600 {
			return a, true // riunione in corso: è lei la cosa da sapere adesso
		}
		if ripiego == nil {
			ripiego = &l[i]
		}
	}
	if ripiego != nil {
		return *ripiego, true
	}
	return fzAppuntamento{}, false
}

func dockAgendaLoop() {
	defer guard("dock:agenda")
	// rimasti da una volta prima (Tasso chiuso mentre lo script scriveva): titoli e luoghi non restano su disco
	togliDaApp(filepath.Join("agenda", "agenda.json"))
	togliDaApp(filepath.Join("agenda", "agenda.json.tmp"))
	time.Sleep(90 * time.Second)
	dir := filepath.Join(appDir, "agenda")
	for !dockChiusura.Load() {
		im := dockImp()
		// solo con Outlook aperto e l'isola sullo schermo
		// P72 (A7-12): l'elenco dei processi (Outlook) solo con l'agenda accesa
		if !im.Fa("agenda") {
			// niente: la parte "funzione spenta" qui sotto pulisce
		} else if officeMode() && !im.Nascosta && processiAccesi()["outlook.exe"] {
			dockAgendaLeggi(dir)
		} else if !processiAccesi()["outlook.exe"] {
			// Outlook chiuso: i "chiuso" di fila di prima non contano più, e appena si riapre si legge subito
			fzAgChiusoDiFila, fzAgUltima = 0, time.Time{}
		}
		if !im.Fa("agenda") {
			// funzione spenta: niente appuntamenti in memoria né su disco (titoli e luoghi)
			fzAgMu.Lock()
			fzAgenda, fzAgOk, fzAgAt = nil, false, time.Time{}
			fzAgMu.Unlock()
			fzAgUltima, fzAgChiusoDiFila = time.Time{}, 0 // riaccesa: si legge subito, non tra 5 minuti
			togliDaApp("agenda")
		}
		// avviso 10 minuti prima
		fzAgMu.Lock()
		ora := time.Now().Unix()
		for k, inizio := range fzAgAvvisati {
			if inizio < ora-3600 { // cominciato da più di un'ora: non serve più ricordarlo
				delete(fzAgAvvisati, k)
			}
		}
		var prossimo *fzAppuntamento
		lista := fzAgenda
		if !fzAgFresca() {
			lista = nil
		}
		for i, a := range lista {
			k := fmt.Sprint(a.Inizio, a.Titolo)
			if _, già := fzAgAvvisati[k]; !a.Tutto && a.Inizio-ora <= 600 && a.Inizio-ora > 0 && !già {
				fzAgAvvisati[k] = a.Inizio
				prossimo = &lista[i]
				break
			}
		}
		fzAgMu.Unlock()
		if prossimo != nil && im.Fa("agenda") && !tassoSpento() { // Tasso spento: niente avvisi
			ap := *prossimo
			if dockAvvisoMeglioDiNo() { // diretta, Non disturbare, presentazione: solo l'ora, niente titolo e luogo
				ap.Titolo, ap.Luogo = "", ""
			}
			if !dockEventoMostra("agenda", ap, 15*time.Second, false) {
				t := ap.Titolo // il titolo è dell'utente: non si traduce
				if t == "" {
					t = trGo("Appuntamento")
				}
				trayAvvisoTesto("Tra poco", t)
			}
		}
		// il controllo dei 10 minuti ogni minuto (la lettura di Outlook al massimo ogni 5)
		for i := 0; i < 2 && !dockChiusura.Load(); i++ {
			time.Sleep(30 * time.Second)
		}
	}
}

var (
	fzAgUltima       time.Time
	fzAgChiusoDiFila int // letture di fila con "chiuso" mentre outlook.exe è acceso
)

func dockAgendaLeggi(dir string) {
	if time.Since(fzAgUltima) < 5*time.Minute {
		return
	}
	fzAgUltima = time.Now()
	if err := creaCartellaApp(dir); err != nil {
		return
	}
	ps := filepath.Join(dir, "agenda.ps1")
	if err := scriviFileApp(ps, append([]byte{0xEF, 0xBB, 0xBF}, []byte(psAgenda)...), 0o644); err != nil {
		return
	}
	_ = togliFileApp(filepath.Join(dir, "agenda.lnk")) // della versione di prova: non serve più
	togliDaApp(filepath.Join("agenda", "agenda.json"))
	togliDaApp(filepath.Join("agenda", "agenda.json.tmp"))
	// la lettura non è riuscita: se non ci sono dati buoni da poco, l'isola lo dice invece di
	// aspettare per sempre
	// perche: "errore" se lo script è ancora appeso a Outlook, "lettura" se è Tasso che non riesce
	fallita := func(perche string) {
		fzAgMu.Lock()
		if !fzAgFresca() || !fzAgOk {
			fzAgOk, fzAgenda, fzAgPerche, fzAgAt = false, nil, perche, time.Now()
		}
		fzAgMu.Unlock()
	}
	blocco := filepath.Join(dir, "agenda.lock")
	if agendaScriptVivo(blocco) {
		// lo script di prima è ancora fermo dentro Outlook: non ne avvio un altro
		fallita("errore")
		return
	}
	if dkScriptBloccati() {
		fallita("bloccati") // l'ufficio blocca gli script: si dice questo, non "non riesco a leggere"
		return
	}
	partito := time.Now().Unix()
	args := `-NoProfile -NonInteractive -ExecutionPolicy RemoteSigned -File "` + ps + `"` // fin331-06: niente -WindowStyle Hidden, la finestra la nasconde già avviaDaUtente (SW_HIDE)
	if err := avviaDaUtente(sysExe("powershell.exe"), args, dir, true); err != nil {
		if errors.Is(err, windows.ERROR_ACCESS_DISABLED_BY_POLICY) {
			fallita("bloccati") // AppLocker vieta powershell.exe: è il blocco dell'ufficio
		} else {
			fallita("lettura")
		}
		return
	}
	// aspetto il file nuovo (di solito arriva in pochi secondi; al massimo un minuto)
	var r struct {
		Ok     bool             `json:"ok"`
		Perche string           `json:"perche"`
		Lista  []fzAppuntamento `json:"lista"`
		T      int64            `json:"t"`
	}
	trovato := false
	for i := 0; i < 30 && !dockChiusura.Load(); i++ {
		time.Sleep(2 * time.Second)
		b, err := leggiFileApp(filepath.Join(dir, "agenda.json"))
		if err != nil || len(b) > 64<<10 {
			continue
		}
		b = []byte(strings.TrimPrefix(string(b), "\ufeff"))
		if strings.TrimSpace(string(b)) == "LIMITATO" {
			// AppLocker: lo script gira in modalità linguaggio limitato e non legge Outlook
			togliDaApp(filepath.Join("agenda", "agenda.json"))
			fallita("bloccati")
			return
		}
		r.Lista = nil
		if json.Unmarshal(b, &r) == nil && r.T >= partito-1 {
			trovato = true
			break
		}
	}
	// letto: il file con titoli e luoghi non resta su disco
	togliDaApp(filepath.Join("agenda", "agenda.json"))
	togliDaApp(filepath.Join("agenda", "agenda.json.tmp"))
	if !trovato {
		if agendaScriptVivo(blocco) {
			fallita("errore") // lo script gira ma Outlook non gli risponde
		} else {
			fallita("lettura") // lo script non è partito o non ha scritto niente
		}
		return
	}
	if !r.Ok && r.Perche == "chiuso" && processiAccesi()["outlook.exe"] {
		// Outlook appena aperto non è ancora pronto: riprovo tra un minuto, non tra cinque. Se
		// dopo 5 minuti ancora non risponde, non è più "appena aperto": lo dico
		fzAgChiusoDiFila++
		if fzAgChiusoDiFila < 5 {
			fzAgUltima = time.Now().Add(-4 * time.Minute)
		} else {
			r.Perche = "errore"
		}
	} else {
		fzAgChiusoDiFila = 0
	}
	for i := range r.Lista {
		r.Lista[i].Titolo = taglia(r.Lista[i].Titolo, 80)
		r.Lista[i].Luogo = taglia(r.Lista[i].Luogo, 60)
	}
	fzAgMu.Lock()
	fzAgOk, fzAgenda, fzAgPerche, fzAgAt = r.Ok, r.Lista, r.Perche, time.Now()
	fzAgMu.Unlock()
}

// agendaScriptVivo: lo script dell'agenda gira ancora (tiene bloccato agenda.lock).
func agendaScriptVivo(blocco string) bool {
	f, err := apriLogApp(blocco, os.O_RDWR|os.O_CREATE)
	if err != nil {
		return errors.Is(err, windows.ERROR_SHARING_VIOLATION)
	}
	f.Close()
	return false
}

var (
	olClassicoMu sync.Mutex
	olClassicoSi bool
	olClassicoAt time.Time
)

// outlookClassicoInstallato: Outlook classico (outlook.exe di Office) è installato, cioè Windows sa
// dove si trova (App Paths) e il file c'è. Riletto al massimo ogni 5 minuti.
func outlookClassicoInstallato() bool {
	olClassicoMu.Lock()
	defer olClassicoMu.Unlock()
	if !olClassicoAt.IsZero() && time.Since(olClassicoAt) < 5*time.Minute {
		return olClassicoSi
	}
	olClassicoAt, olClassicoSi = time.Now(), false
	const chiave = `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\OUTLOOK.EXE`
	for _, c := range []struct {
		radice registry.Key
		vista  uint32
	}{{registry.LOCAL_MACHINE, registry.WOW64_64KEY}, {registry.LOCAL_MACHINE, registry.WOW64_32KEY}, {registry.CURRENT_USER, 0}} {
		k, err := registry.OpenKey(c.radice, chiave, registry.QUERY_VALUE|c.vista)
		if err != nil {
			continue
		}
		p, _, err := k.GetStringValue("")
		k.Close()
		if p = strings.Trim(strings.TrimSpace(p), `"`); err == nil && p != "" && fileExists(p) {
			olClassicoSi = true
			break
		}
	}
	return olClassicoSi
}

// togliDaApp: cancella un file o una cartella dentro la cartella dati di Tasso (senza seguire
// collegamenti o giunzioni che portano fuori).
func togliDaApp(rel string) {
	r, err := radiceApp()
	if err != nil {
		return
	}
	defer r.Close()
	_ = r.RemoveAll(rel)
}

// ------------------------------------------------------------------ cuffie Bluetooth

// Batteria delle cuffie Bluetooth: la stessa cosa che mostra Impostazioni → Bluetooth, letta in Go
// da Gestione dispositivi di Windows (SetupAPI). Fino al 2 dicembre 2026 era un PowerShell
// (Get-PnpDevice) che partiva da solo ogni 3 minuti con l'isola aperta: adesso non c'è più.
var (
	dkSetupapi         = windows.NewLazySystemDLL("setupapi.dll")
	pSetupDiGetDevProp = dkSetupapi.NewProc("SetupDiGetDevicePropertyW")
	pkeyBatteriaBT     = windows.DEVPROPKEY{FmtID: windows.DEVPROPGUID{Data1: 0x104EA319, Data2: 0x6EE2, Data3: 0x4701, Data4: [8]byte{0xBD, 0x47, 0x8D, 0xDB, 0xF4, 0x25, 0xBB, 0xE5}}, PID: 2}
	pkeyCollegatoBT    = windows.DEVPROPKEY{FmtID: windows.DEVPROPGUID{Data1: 0x83DA6326, Data2: 0x97A6, Data3: 0x4088, Data4: [8]byte{0x94, 0x53, 0xA1, 0x92, 0x3F, 0x57, 0x3B, 0x29}}, PID: 15}
)

// proprietaDispositivo: il valore (byte) e il tipo di una proprietà di un dispositivo, o ok=false.
func proprietaDispositivo(set windows.DevInfo, d *windows.DevInfoData, k *windows.DEVPROPKEY) (val byte, tipo windows.DEVPROPTYPE, ok bool) {
	var buf [8]byte
	var serve uint32
	r, _, _ := pSetupDiGetDevProp.Call(uintptr(set), uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(k)),
		uintptr(unsafe.Pointer(&tipo)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&serve)), 0)
	if r == 0 || serve == 0 {
		return 0, 0, false
	}
	return buf[0], tipo, true
}

type cuffiaBT struct {
	Nome string
	Perc int
}

// cuffieBluetooth: i dispositivi Bluetooth funzionanti (come Get-PnpDevice -Class Bluetooth
// -Status OK) che dicono la batteria, tranne quelli accoppiati ma spenti (Windows tiene l'ultima
// batteria letta, che non è più vera).
func cuffieBluetooth() []cuffiaBT {
	set, err := windows.SetupDiGetClassDevsEx(nil, "", 0, windows.DIGCF_ALLCLASSES|windows.DIGCF_PRESENT, 0, "")
	if err != nil {
		return nil
	}
	defer set.Close()
	var l []cuffiaBT
	for i := 0; i < 4096; i++ {
		d, err := set.EnumDeviceInfo(i)
		if err == windows.ERROR_NO_MORE_ITEMS {
			break
		}
		if err != nil {
			continue
		}
		if c, _ := set.DeviceRegistryProperty(d, windows.SPDRP_CLASS); c != "Bluetooth" {
			// 3.3.5: la batteria di molte cuffie sta sul pezzo "… Hands-Free AG", che per Windows è di classe "System"
			en, _ := set.DeviceRegistryProperty(d, windows.SPDRP_ENUMERATOR_NAME)
			if e, _ := en.(string); c != "System" || !strings.HasPrefix(strings.ToUpper(e), "BTH") {
				continue
			}
		}
		var st, prob uint32
		if windows.CM_Get_DevNode_Status(&st, &prob, d.DevInst, 0) != nil || prob != 0 || st&windows.DN_HAS_PROBLEM != 0 {
			continue
		}
		if v, t, ok := proprietaDispositivo(set, d, &pkeyCollegatoBT); ok && t == windows.DEVPROP_TYPE_BOOLEAN && v == 0 {
			continue
		}
		v, t, ok := proprietaDispositivo(set, d, &pkeyBatteriaBT)
		if !ok || t != windows.DEVPROP_TYPE_BYTE || v > 100 {
			continue
		}
		nome, _ := set.DeviceRegistryProperty(d, windows.SPDRP_FRIENDLYNAME)
		n, _ := nome.(string)
		if n == "" {
			desc, _ := set.DeviceRegistryProperty(d, windows.SPDRP_DEVICEDESC)
			n, _ = desc.(string)
		}
		l = append(l, cuffiaBT{Nome: n, Perc: int(v)})
	}
	return l
}

var (
	fzCufMu sync.Mutex
	fzCuf   []map[string]interface{}
	fzCufAt time.Time
)

func dockCuffieOra() []map[string]interface{} {
	fzCufMu.Lock()
	defer fzCufMu.Unlock()
	if time.Since(fzCufAt) > 10*time.Minute {
		return nil
	}
	return fzCuf
}

func dockCuffieLoop() {
	defer guard("dock:cuffie")
	time.Sleep(60 * time.Second)
	var ultima time.Time
	for !dockChiusura.Load() {
		// solo quando l'isola è aperta (lì si vede), al massimo ogni 3 minuti, mai col gioco davanti
		if dockGuarda() && time.Since(ultima) >= 3*time.Minute && !gameInFront() && dockImp().Fa("batteria") {
			ultima = time.Now()
			l := cuffieBluetooth()
			// la stessa cuffia compare più volte ("Cuffie", "Cuffie Hands-Free"): una sola
			visti := map[string]bool{}
			var out []map[string]interface{}
			for _, c := range l {
				n := strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(c.Nome), " AG"), "Hands-Free"))
				n = strings.TrimSpace(strings.TrimSuffix(n, "Avrcp Transport"))
				if n == "" || visti[strings.ToLower(n)] || len(out) >= 3 {
					continue
				}
				visti[strings.ToLower(n)] = true
				out = append(out, map[string]interface{}{"nome": taglia(n, 40), "perc": c.Perc})
			}
			fzCufMu.Lock()
			fzCuf, fzCufAt = out, time.Now()
			fzCufMu.Unlock()
		}
		time.Sleep(3 * time.Second)
	}
}

// ------------------------------------------------------------------ meteo (widget)

// Il meteo di Open-Meteo (gratis, senza account). La città la scrivi tu nel widget; Tasso chiede
// le coordinate a Open-Meteo e le tiene nelle impostazioni del widget.
type fzMeteo struct {
	Citta   string  `json:"citta"`
	Gradi   float64 `json:"gradi"`
	Min     float64 `json:"min"`
	Max     float64 `json:"max"`
	Codice  int     `json:"codice"`
	Pioggia *int    `json:"pioggia,omitempty"` // manca se Open-Meteo non la dà: la pagina scrive "—"
	T       int64   `json:"t"`
}

var (
	fzMetMu     sync.Mutex
	fzMet       *fzMeteo
	fzMetChiave string
)

func dockMeteo(w dock.Widget) (*fzMeteo, error) {
	if w.Lat == 0 && w.Lon == 0 {
		return nil, fmt.Errorf("scegli la città")
	}
	k := fmt.Sprintf("%.3f,%.3f", w.Lat, w.Lon)
	fzMetMu.Lock()
	if fzMet != nil && fzMetChiave == k && time.Now().Unix()-fzMet.T < 20*60 {
		m := *fzMet
		fzMetMu.Unlock()
		return &m, nil
	}
	fzMetMu.Unlock()
	u := fmt.Sprintf("https://api.open-meteo.com/v1/forecast?latitude=%.4f&longitude=%.4f&current=temperature_2m,weather_code&daily=temperature_2m_max,temperature_2m_min,precipitation_probability_max&timezone=auto&forecast_days=1", w.Lat, w.Lon)
	b, err := httpGet(u, 256<<10, 15*time.Second)
	if err != nil {
		return nil, err
	}
	var r struct {
		Current struct {
			T    *float64 `json:"temperature_2m"`
			Code *int     `json:"weather_code"`
		} `json:"current"`
		Daily struct {
			Max  []*float64 `json:"temperature_2m_max"`
			Min  []*float64 `json:"temperature_2m_min"`
			Piog []*int     `json:"precipitation_probability_max"`
		} `json:"daily"`
	}
	// null da Open-Meteo diventerebbe 0 (0°, sereno): senza gradi, massima, minima o cielo la
	// risposta non si usa
	if err := json.Unmarshal(b, &r); err != nil || r.Current.T == nil || r.Current.Code == nil ||
		len(r.Daily.Max) == 0 || len(r.Daily.Min) == 0 || r.Daily.Max[0] == nil || r.Daily.Min[0] == nil {
		return nil, fmt.Errorf("risposta strana")
	}
	m := &fzMeteo{Citta: w.Citta, Gradi: *r.Current.T, Codice: *r.Current.Code, Max: *r.Daily.Max[0], Min: *r.Daily.Min[0], T: time.Now().Unix()}
	if len(r.Daily.Piog) > 0 && r.Daily.Piog[0] != nil {
		p := *r.Daily.Piog[0]
		m.Pioggia = &p
	}
	fzMetMu.Lock()
	fzMet, fzMetChiave = m, k
	fzMetMu.Unlock()
	return m, nil
}

// dockCercaCitta: le città con quel nome (Open-Meteo, geocoding).
func dockCercaCitta(nome string) ([]map[string]interface{}, error) {
	nome = strings.TrimSpace(nome)
	if len([]rune(nome)) < 2 || len([]rune(nome)) > 60 {
		return nil, fmt.Errorf("scrivi il nome della città")
	}
	b, err := httpGet("https://geocoding-api.open-meteo.com/v1/search?count=5&language="+curLang()+"&format=json&name="+url.QueryEscape(nome), 256<<10, 15*time.Second)
	if err != nil {
		return nil, err
	}
	var r struct {
		Results []struct {
			Name    string  `json:"name"`
			Lat     float64 `json:"latitude"`
			Lon     float64 `json:"longitude"`
			Admin1  string  `json:"admin1"`
			Country string  `json:"country"`
		} `json:"results"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	var out []map[string]interface{}
	for _, x := range r.Results {
		out = append(out, map[string]interface{}{"nome": taglia(x.Name, 50), "zona": taglia(strings.Trim(x.Admin1+", "+x.Country, ", "), 60), "lat": x.Lat, "lon": x.Lon})
	}
	return out, nil
}

// gratisPerIsola: i giochi gratis di Epic, Steam e GOG per l'isola (la stessa lista di Tasso → Giochi).
// Errore solo se nessun negozio ha risposto.
func gratisPerIsola() ([]fzOfferta, error) {
	r := giochiGratis(true)
	l, _ := r["lista"].([]giocoNegozio)
	errs, _ := r["errori"].([]string)
	if len(l) == 0 && len(errs) == 3 {
		return nil, errors.New("nessun negozio risponde")
	}
	out := make([]fzOfferta, 0, len(l))
	for _, g := range l {
		out = append(out, fzOfferta{ID: g.ID, Titolo: g.Titolo, Fine: g.Fine, URL: g.URL, Negozio: g.Negozio, Img: g.Img})
	}
	return out, nil
}
