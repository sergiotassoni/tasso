package main

// Giochi gratis e giochi in offerta (Tasso → Giochi, e l'isola nel pannello Giochi).
// Solo fonti ufficiali dei negozi, lette come una pagina web normale (niente account, niente
// collaborazioni: sono solo collegamenti):
//   - Epic Games Store: le promozioni pubbliche (freeGamesPromotions)
//   - Steam: la ricerca del negozio (giochi scontati al 100%) e la vetrina delle offerte
//   - GOG: il catalogo pubblico del negozio (prezzo 0 scontato = regalo; e le offerte)
// Se un negozio non risponde, i suoi giochi non si vedono: niente inventato.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	webview2 "github.com/jchv/go-webview2"
)

// giocoNegozio: un gioco gratis o in offerta, come lo mostrano Tasso e l'isola.
type giocoNegozio struct {
	ID      string `json:"id"`
	Titolo  string `json:"titolo"`
	Negozio string `json:"negozio"`          // "Epic", "Steam", "GOG"
	URL     string `json:"url"`              // la pagina del gioco nel negozio (https)
	Img     string `json:"img,omitempty"`    // la copertina larga (https, del negozio)
	Fine    int64  `json:"fine,omitempty"`   // quando finisce (se il negozio lo dice)
	Sconto  int    `json:"sconto,omitempty"` // percentuale (offerte)
	Prezzo  string `json:"prezzo,omitempty"` // prezzo adesso (offerte)
	Prima   string `json:"prima,omitempty"`  // prezzo di prima
}

// i negozi rispondono in qualche secondo: le chiamate girano in un filo loro (come goDockEnergia)
func init() {
	webview2.Subito["goGiochiGratis"] = true
	webview2.Subito["goGiochiOfferta"] = true
}

var (
	ggMu      sync.Mutex
	ggGratis  []giocoNegozio
	ggOfferte []giocoNegozio
	ggGratAt  time.Time
	ggOffAt   time.Time
	ggErrG    []string // negozi che non hanno risposto
	ggErrO    []string
	ggLangG   string // lingua dei titoli letti (G3-13): cambiando lingua si rileggono
	ggLangO   string
)

// giochiGratis: la lista (letta al massimo ogni ora; fresca=true la rilegge subito).
func giochiGratis(fresca bool) map[string]interface{} {
	lang := curLang() // prima di ggMu: curLang prende setMu
	ggMu.Lock()
	vecchia := fresca || ggLangG != lang || ggGratAt.IsZero() || time.Since(ggGratAt) > time.Hour || prossimaFine(ggGratis).Before(time.Now()) ||
		(len(ggErrG) > 0 && time.Since(ggGratAt) > 10*time.Minute) // un negozio non ha risposto: riprovo presto
	ggMu.Unlock()
	if vecchia {
		l, errs := leggiNegozi(map[string]func() ([]giocoNegozio, error){"Epic": epicGratisGiochi, "Steam": steamGratis, "GOG": gogGratis})
		ggMu.Lock()
		l = tieniNonRisposti(l, ggGratis, errs)
		ggGratis, ggErrG, ggGratAt, ggLangG = l, errs, time.Now(), lang
		ggMu.Unlock()
		go preparaCopertineGratis(l)
	}
	ggMu.Lock()
	defer ggMu.Unlock()
	return map[string]interface{}{"lista": ancoraAttivi(ggGratis), "errori": ggErrG, "letta": ggGratAt.Unix(), "app": negoziApp(), "negozio": "IT"}
}

// giochiInOfferta: le offerte di Steam e GOG (lette al massimo ogni ora).
func giochiInOfferta(fresca bool) map[string]interface{} {
	lang := curLang() // prima di ggMu: curLang prende setMu
	ggMu.Lock()
	vecchia := fresca || ggLangO != lang || ggOffAt.IsZero() || time.Since(ggOffAt) > time.Hour || (len(ggErrO) > 0 && time.Since(ggOffAt) > 10*time.Minute)
	ggMu.Unlock()
	if vecchia {
		l, errs := leggiNegozi(map[string]func() ([]giocoNegozio, error){"Steam": steamOfferte, "GOG": gogOfferte})
		ggMu.Lock()
		l = tieniNonRisposti(l, ggOfferte, errs)
		ggOfferte, ggErrO, ggOffAt, ggLangO = l, errs, time.Now(), lang
		ggMu.Unlock()
		go preparaCopertineGratis(offertePerIsola(l)) // le copertine delle offerte che l'isola mostra
	}
	ggMu.Lock()
	defer ggMu.Unlock()
	return map[string]interface{}{"lista": ancoraAttivi(ggOfferte), "errori": ggErrO, "letta": ggOffAt.Unix(), "app": negoziApp(), "negozio": "IT"}
}

// tieniNonRisposti: se un negozio questa volta non risponde, tengo i suoi giochi letti prima
// (ancoraAttivi toglie comunque quelli scaduti) invece di farli sparire per un'ora.
func tieniNonRisposti(nuovi, prima []giocoNegozio, errs []string) []giocoNegozio {
	if len(errs) == 0 {
		return nuovi
	}
	for _, n := range errs {
		for _, g := range prima {
			if g.Negozio == n {
				nuovi = append(nuovi, g)
			}
		}
	}
	// V1 (3.3.3, V05-4): sempre l'ordine Epic, Steam, GOG (come leggiNegozi), anche con i giochi tenuti
	ordine := map[string]int{"Epic": 0, "Steam": 1, "GOG": 2}
	sort.SliceStable(nuovi, func(i, j int) bool { return ordine[nuovi[i].Negozio] < ordine[nuovi[j].Negozio] })
	return nuovi
}

// negoziApp: quali app dei negozi ci sono su questo PC (il clic apre l'app invece del sito).
func negoziApp() map[string]bool {
	return map[string]bool{"Steam": steamExe() != "", "Epic": epicInstallato()}
}

func prossimaFine(l []giocoNegozio) time.Time {
	t := time.Now().Add(24 * time.Hour)
	for _, g := range l {
		if g.Fine > 0 && time.Unix(g.Fine, 0).Before(t) {
			t = time.Unix(g.Fine, 0)
		}
	}
	return t
}

func ancoraAttivi(l []giocoNegozio) []giocoNegozio {
	out := []giocoNegozio{}
	for _, g := range l {
		if g.Fine == 0 || time.Unix(g.Fine, 0).After(time.Now()) {
			out = append(out, g)
		}
	}
	return out
}

// leggiNegozi: tutti i negozi insieme; l'ordine è sempre Epic, Steam, GOG.
func leggiNegozi(fonti map[string]func() ([]giocoNegozio, error)) ([]giocoNegozio, []string) {
	type ris struct {
		n string
		l []giocoNegozio
		e error
	}
	ch := make(chan ris, len(fonti))
	for n, f := range fonti {
		go func(n string, f func() ([]giocoNegozio, error)) {
			// la risposta parte sempre, anche se il negozio fa andare in errore la lettura:
			// altrimenti chi aspetta resterebbe fermo per sempre
			r := ris{n: n, e: errors.New("lettura non riuscita")}
			defer func() { ch <- r }()
			defer guard("giochi_gratis.go:" + n)
			l, e := f()
			r = ris{n, l, e}
		}(n, f)
	}
	per := map[string][]giocoNegozio{}
	var errs []string
	for range fonti {
		r := <-ch
		if r.e != nil {
			errs = append(errs, r.n)
			continue
		}
		per[r.n] = r.l
	}
	sort.Strings(errs)
	var out []giocoNegozio
	for _, n := range []string{"Epic", "Steam", "GOG"} {
		out = append(out, per[n]...)
	}
	return out, errs
}

// ---------------------------------------------------------------- Epic

// epicGratisGiochi: i giochi gratis di adesso su Epic, con la copertina larga.
func epicGratisGiochi() ([]giocoNegozio, error) {
	l, err := epicGratis()
	if err != nil {
		return nil, err
	}
	out := make([]giocoNegozio, 0, len(l))
	for _, o := range l {
		out = append(out, giocoNegozio{ID: o.ID, Titolo: o.Titolo, Negozio: "Epic", URL: o.URL, Img: o.Img, Fine: o.Fine})
	}
	return out, nil
}

// ---------------------------------------------------------------- Steam

var steamAppDaLogo = regexp.MustCompile(`/(?:apps|subs|bundles)/([0-9]{1,10})/`)

// 3.3.3 (G3-13): i titoli nella lingua di Tasso. Il negozio resta quello italiano (prezzi in euro,
// "negozio" = "IT" nella risposta): la pagina può scrivere "prezzi del negozio italiano".
func steamLingua(l string) string {
	switch l {
	case "en":
		return "english"
	case "es":
		return "spanish"
	case "fr":
		return "french"
	case "de":
		return "german"
	}
	return "italian"
}

func gogLocale(l string) string {
	switch l {
	case "en":
		return "en-US"
	case "es":
		return "es-ES"
	case "fr":
		return "fr-FR"
	case "de":
		return "de-DE"
	}
	return "it-IT"
}

// steamGratis: i giochi scontati al 100% (gratis da tenere) dalla ricerca del negozio di Steam.
func steamGratis() ([]giocoNegozio, error) {
	b, err := httpGet("https://store.steampowered.com/search/results/?maxprice=free&specials=1&category1=998&json=1&cc=it&l="+steamLingua(curLang()), 2<<20, 20*time.Second)
	if err != nil {
		return nil, err
	}
	var r struct {
		Items []struct {
			Name string `json:"name"`
			Logo string `json:"logo"`
		} `json:"items"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	var out []giocoNegozio
	for _, it := range r.Items {
		m := steamAppDaLogo.FindStringSubmatch(it.Logo)
		if m == nil || !strings.Contains(it.Logo, "/apps/") || strings.TrimSpace(it.Name) == "" {
			continue
		}
		cdn := "https://shared.cloudflare.steamstatic.com/store_item_assets/steam/apps/" + m[1] + "/"
		out = append(out, giocoNegozio{ID: "steam:" + m[1], Titolo: taglia(it.Name, 60), Negozio: "Steam", URL: "https://store.steampowered.com/app/" + m[1] + "/", Img: cdn + "header.jpg"})
		if len(out) >= 8 {
			break
		}
	}
	return out, nil
}

// steamOfferte: la vetrina delle offerte del negozio di Steam (prezzi in euro per l'Italia).
func steamOfferte() ([]giocoNegozio, error) {
	b, err := httpGet("https://store.steampowered.com/api/featuredcategories/?cc=it&l="+steamLingua(curLang()), 4<<20, 20*time.Second)
	if err != nil {
		return nil, err
	}
	var r struct {
		Specials struct {
			Items []struct {
				ID       int    `json:"id"`
				Type     int    `json:"type"`
				Name     string `json:"name"`
				Discount int    `json:"discount_percent"`
				Orig     int    `json:"original_price"`
				Final    int    `json:"final_price"`
				Currency string `json:"currency"`
				Header   string `json:"header_image"`
				Scade    int64  `json:"discount_expiration"`
			} `json:"items"`
		} `json:"specials"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	var out []giocoNegozio
	visti := map[int]bool{}
	for _, it := range r.Specials.Items {
		if it.Type != 0 || it.ID <= 0 || visti[it.ID] || it.Discount <= 0 || it.Discount > 100 || it.Orig <= 0 || strings.TrimSpace(it.Name) == "" {
			continue
		}
		visti[it.ID] = true
		id := strconv.Itoa(it.ID)
		img := "https://shared.cloudflare.steamstatic.com/store_item_assets/steam/apps/" + id + "/header.jpg"
		if copertinaIndirizzoOK(it.Header) {
			img = it.Header
		}
		out = append(out, giocoNegozio{ID: "steam:" + id, Titolo: taglia(it.Name, 60), Negozio: "Steam", URL: "https://store.steampowered.com/app/" + id + "/",
			Img: img, Fine: it.Scade, Sconto: it.Discount, Prezzo: euro(it.Final, it.Currency), Prima: euro(it.Orig, it.Currency)})
		if len(out) >= 12 {
			break
		}
	}
	return out, nil
}

// euro: i centesimi di Steam scritti come in Italia ("9,99 €"). Solo euro: un'altra valuta non si scrive.
func euro(cent int, valuta string) string {
	if valuta != "" && valuta != "EUR" {
		return ""
	}
	return fmt.Sprintf("%d,%02d €", cent/100, cent%100)
}

// ---------------------------------------------------------------- GOG

type gogProdotto struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	CoverHorizontal string `json:"coverHorizontal"`
	StoreLink       string `json:"storeLink"`
	Price           *struct {
		Final      string `json:"final"`
		Base       string `json:"base"`
		Discount   string `json:"discount"`
		FinalMoney struct {
			Amount string `json:"amount"`
		} `json:"finalMoney"`
	} `json:"price"`
}

var gogPerc = regexp.MustCompile(`([0-9]{1,3})`)

func gogCatalogo(filtro string) ([]gogProdotto, error) {
	q := "https://catalog.gog.com/v1/catalog?limit=24&productType=in:game,pack&countryCode=IT&locale=" + gogLocale(curLang()) + "&currencyCode=EUR&" + filtro
	b, err := httpGet(q, 4<<20, 20*time.Second)
	if err != nil {
		return nil, err
	}
	var r struct {
		Products []gogProdotto `json:"products"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	return r.Products, nil
}

func gogLink(p gogProdotto) string {
	u, err := url.Parse(p.StoreLink)
	if err != nil || u.Scheme != "https" || (u.Host != "www.gog.com" && u.Host != "gog.com") || strings.ContainsAny(p.StoreLink, "\"\r\n ") {
		return ""
	}
	return p.StoreLink
}

func gogImg(s string) string {
	if strings.HasPrefix(s, "https://images.gog-statics.com/") && !strings.ContainsAny(s, "\"\r\n ") {
		return s
	}
	return ""
}

// gogGratis: i giochi regalati su GOG (prezzo 0 con sconto: non i giochi sempre gratis).
func gogGratis() ([]giocoNegozio, error) {
	l, err := gogCatalogo("price=between:0,0&discounted=eq:true&order=desc:trending")
	if err != nil {
		return nil, err
	}
	var out []giocoNegozio
	for _, p := range l {
		if p.Price == nil || strings.TrimSpace(p.Title) == "" || gogLink(p) == "" {
			continue
		}
		if a, err := strconv.ParseFloat(strings.ReplaceAll(p.Price.FinalMoney.Amount, ",", "."), 64); err != nil || a != 0 {
			continue
		}
		out = append(out, giocoNegozio{ID: "gog:" + p.ID, Titolo: taglia(p.Title, 60), Negozio: "GOG", URL: gogLink(p), Img: gogImg(p.CoverHorizontal)})
		if len(out) >= 6 {
			break
		}
	}
	return out, nil
}

// gogOfferte: i giochi più scontati di GOG adesso.
func gogOfferte() ([]giocoNegozio, error) {
	l, err := gogCatalogo("discounted=eq:true&order=desc:trending")
	if err != nil {
		return nil, err
	}
	var out []giocoNegozio
	for _, p := range l {
		if p.Price == nil || strings.TrimSpace(p.Title) == "" || gogLink(p) == "" {
			continue
		}
		m := gogPerc.FindStringSubmatch(p.Price.Discount)
		if m == nil {
			continue
		}
		s, _ := strconv.Atoi(m[1])
		if s <= 0 || s >= 100 {
			continue
		}
		out = append(out, giocoNegozio{ID: "gog:" + p.ID, Titolo: taglia(p.Title, 60), Negozio: "GOG", URL: gogLink(p), Img: gogImg(p.CoverHorizontal),
			Sconto: s, Prezzo: gogPrezzo(p.Price.Final), Prima: gogPrezzo(p.Price.Base)})
		if len(out) >= 12 {
			break
		}
	}
	return out, nil
}

// gogPrezzo: "€9.99" -> "9,99 €".
func gogPrezzo(s string) string {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "€"))
	if s == "" {
		return ""
	}
	if _, err := strconv.ParseFloat(s, 64); err != nil {
		return ""
	}
	return strings.ReplaceAll(s, ".", ",") + " €"
}

// ---------------------------------------------------------------- aprire

// 3.3.3: pagine del negozio Epic in tutte le lingue di Tasso.
var epicPaginaRe = regexp.MustCompile(`^/(it|en-US|es-ES|fr|de)/(p/(.+)|free-games)$`)

// apriGiocoNegozio: il clic su un gioco gratis o in offerta. Se c'è l'app del negozio si apre
// lì (Steam, Epic), altrimenti la pagina del negozio nel browser. Solo indirizzi dei negozi.
func apriGiocoNegozio(u string) string {
	p, err := url.Parse(u)
	if err != nil || p.Scheme != "https" || p.User != nil || strings.ContainsAny(u, "\"\r\n <>") {
		return "no"
	}
	switch p.Host {
	case "store.steampowered.com":
		if m := regexp.MustCompile(`^/app/([0-9]{1,10})/?$`).FindStringSubmatch(p.Path); m != nil {
			if steamExe() != "" {
				openURL("steam://store/" + m[1])
				return "ok"
			}
			openURL(u)
			return "ok"
		}
	case "store.epicgames.com":
		// 3.3.3: anche le pagine Epic nelle altre lingue (en-US, es-ES, fr, de), non solo /it/.
		if m := epicPaginaRe.FindStringSubmatch(p.Path); m != nil {
			if s := m[3]; epicInstallato() && s != "" && slugOk(s) {
				openURL("com.epicgames.launcher://store/p/" + s)
				return "ok"
			}
			openURL(u)
			return "ok"
		}
	case "www.gog.com", "gog.com":
		openURL(u)
		return "ok"
	}
	return "no"
}

// ---------------------------------------------------------------- copertine per l'isola

var (
	ggCopMu sync.Mutex
	ggCop   = map[string]string{} // id -> copertina piccola (data:) per l'isola
)

func preparaCopertineGratis(l []giocoNegozio) {
	defer guard("giochi_gratis.go:copertine")
	for i, g := range l {
		if i >= 8 {
			break
		}
		ggCopMu.Lock()
		_, ok := ggCop[g.ID]
		ggCopMu.Unlock()
		if ok || !copertinaIndirizzoOK(g.Img) {
			continue
		}
		v := ""
		if b := scaricaCopertina(g.Img); b != nil {
			v = copertinaPiccola(b)
		}
		ggCopMu.Lock()
		ggCop[g.ID] = v
		ggCopMu.Unlock()
	}
	// Tengo solo le copertine dei giochi ancora in elenco: le offerte cambiano ogni giorno e quelle
	// scadute (fino a ~110 KB l'una) restavano in memoria finché Tasso restava acceso.
	ggMu.Lock()
	vivi := map[string]bool{}
	for _, g := range ggGratis {
		vivi[g.ID] = true
	}
	for _, g := range offertePerIsola(ggOfferte) {
		vivi[g.ID] = true
	}
	ggMu.Unlock()
	ggCopMu.Lock()
	for k := range ggCop {
		if !vivi[k] {
			delete(ggCop, k)
		}
	}
	ggCopMu.Unlock()
	dockCopertineDaRimandare()
}

// copertineGratisIsola: le copertine pronte dei giochi gratis che l'isola mostra.
func copertineGratisIsola(l []giocoNegozio) map[string]string {
	ggCopMu.Lock()
	defer ggCopMu.Unlock()
	out := map[string]string{}
	for _, g := range l {
		if v := ggCop[g.ID]; v != "" {
			out["gratis:"+g.ID] = v
		}
	}
	return out
}

// offerteIsolaCorre: le offerte per l'isola si stanno rileggendo (una lettura alla volta).
var offerteIsolaCorre atomic.Bool

// offertePerIsola: le offerte che l'isola mostra nel pannello Giochi: le più scontate, alternando
// i negozi (Steam e GOG), al massimo 6.
func offertePerIsola(l []giocoNegozio) []giocoNegozio {
	per := map[string][]giocoNegozio{}
	var ordine []string
	for _, g := range l {
		if g.Sconto <= 0 || g.Prezzo == "" {
			continue
		}
		if _, ok := per[g.Negozio]; !ok {
			ordine = append(ordine, g.Negozio)
		}
		per[g.Negozio] = append(per[g.Negozio], g)
	}
	sort.Strings(ordine)
	for _, n := range ordine {
		x := per[n]
		sort.SliceStable(x, func(i, j int) bool { return x[i].Sconto > x[j].Sconto })
	}
	var out []giocoNegozio
	for i := 0; len(out) < 6; i++ {
		preso := false
		for _, n := range ordine {
			if i < len(per[n]) && len(out) < 6 {
				out = append(out, per[n][i])
				preso = true
			}
		}
		if !preso {
			break
		}
	}
	return out
}

// offerteIsola: le offerte già lette (subito, senza aspettare la rete). Se sono vecchie le
// rilegge in un filo a parte: l'isola le riceve al giro dopo.
func offerteIsola() []giocoNegozio {
	ggMu.Lock()
	l := offertePerIsola(ancoraAttivi(ggOfferte))
	vecchia := ggOffAt.IsZero() || time.Since(ggOffAt) > time.Hour || (len(ggErrO) > 0 && time.Since(ggOffAt) > 10*time.Minute)
	ggMu.Unlock()
	if vecchia && offerteIsolaCorre.CompareAndSwap(false, true) {
		go func() {
			defer guard("giochi_gratis.go:offerteIsola")
			defer offerteIsolaCorre.Store(false)
			giochiInOfferta(false)
		}()
	}
	return l
}
