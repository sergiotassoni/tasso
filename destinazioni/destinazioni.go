// Tasso Cattura - foto e clip dei tuoi giochi.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

// Package destinazioni tiene le destinazioni Discord scelte dall'utente (un nome suo + il
// collegamento webhook del canale) e manda foto e clip. I webhook si salvano cifrati
// (su Windows con DPAPI, legato all'utente del PC) e non tornano mai alla pagina.
package destinazioni

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Cifratore: su Windows è DPAPI; nei test uno finto.
type Cifratore interface {
	Cifra([]byte) ([]byte, error)
	Decifra([]byte) ([]byte, error)
}

// Destinazione come la vede la pagina (senza il webhook).
type Destinazione struct {
	ID      string    `json:"id"`
	Nome    string    `json:"nome"`
	Usata   int       `json:"usata"`
	Ultima  time.Time `json:"ultima"`
	Canale  string    `json:"canale,omitempty"` // solo per mostrarlo: "…/1234" (le ultime cifre dell'ID)
	segreto []byte
}

type salvata struct {
	ID      string    `json:"id"`
	Nome    string    `json:"nome"`
	Usata   int       `json:"usata"`
	Ultima  time.Time `json:"ultima"`
	Canale  string    `json:"canale,omitempty"`
	Segreto string    `json:"segreto"` // webhook cifrato, base64
}

// Archivio: le destinazioni salvate in un file JSON.
type Archivio struct {
	mu     sync.Mutex
	file   string
	cif    Cifratore
	d      []Destinazione
	client *http.Client
	host   map[string]bool // host permessi per i webhook
	ora    func() time.Time
}

// Apri carica (o crea) l'archivio.
func Apri(file string, cif Cifratore) *Archivio {
	a := &Archivio{file: file, cif: cif, client: &http.Client{Timeout: 5 * time.Minute},
		host: map[string]bool{"discord.com": true, "discordapp.com": true, "ptb.discord.com": true, "canary.discord.com": true},
		ora:  time.Now}
	if b, err := os.ReadFile(file); err == nil {
		var s []salvata
		if json.Unmarshal(b, &s) == nil {
			for _, x := range s {
				seg, err := base64.StdEncoding.DecodeString(x.Segreto)
				if err != nil || x.ID == "" {
					continue
				}
				a.d = append(a.d, Destinazione{ID: x.ID, Nome: x.Nome, Usata: x.Usata, Ultima: x.Ultima, Canale: x.Canale, segreto: seg})
			}
		}
	}
	return a
}

var reWebhook = regexp.MustCompile(`^/api(/v\d+)?/webhooks/(\d{5,25})/([A-Za-z0-9_\-]{20,200})/?$`)

// Errori per la pagina (la pagina li traduce).
var (
	ErrNome       = errors.New("nome")    // nome vuoto o troppo lungo
	ErrWebhook    = errors.New("webhook") // il collegamento non è un webhook di Discord
	ErrNonTrovata = errors.New("nontrovata")
	ErrTroppo     = errors.New("troppogrande") // file oltre il limite di Discord
	ErrRete       = errors.New("rete")
	ErrRifiutato  = errors.New("rifiutato") // webhook cancellato o sbagliato (401/404)
	ErrLimite     = errors.New("limite")    // troppi invii (429)
)

// LimiteFile: oltre questa misura Discord rifiuta il file da un webhook su un server senza
// potenziamenti (10 MB). Tasso avvisa e propone il taglio.
const LimiteFile = 10 << 20

// ControllaWebhook dice se u è un webhook di Discord e restituisce la forma pulita.
func (a *Archivio) ControllaWebhook(u string) (string, string, error) {
	u = strings.TrimSpace(u)
	p, err := url.Parse(u)
	if err != nil || p.Scheme != "https" || !a.host[strings.ToLower(p.Hostname())] || p.Port() != "" || p.User != nil {
		return "", "", ErrWebhook
	}
	m := reWebhook.FindStringSubmatch(p.Path)
	if m == nil {
		return "", "", ErrWebhook
	}
	id := m[2]
	pulito := "https://" + strings.ToLower(p.Hostname()) + "/api/webhooks/" + id + "/" + m[3]
	return pulito, "…" + id[len(id)-4:], nil
}

func pulisciNome(n string) (string, error) {
	n = strings.TrimSpace(strings.Join(strings.Fields(n), " "))
	if n == "" || utf8.RuneCountInString(n) > 40 {
		return "", ErrNome
	}
	for _, r := range n {
		if r < 32 || r == 0x7f {
			return "", ErrNome
		}
	}
	return n, nil
}

// Aggiungi salva una nuova destinazione e la restituisce.
func (a *Archivio) Aggiungi(nome, webhook string) (Destinazione, error) {
	nome, err := pulisciNome(nome)
	if err != nil {
		return Destinazione{}, err
	}
	pulito, canale, err := a.ControllaWebhook(webhook)
	if err != nil {
		return Destinazione{}, err
	}
	seg, err := a.cif.Cifra([]byte(pulito))
	if err != nil {
		return Destinazione{}, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	d := Destinazione{ID: fmt.Sprintf("d%x", a.ora().UnixNano()), Nome: nome, Canale: canale, segreto: seg}
	a.d = append(a.d, d)
	return d, a.salva()
}

// Rinomina cambia il nome (il webhook resta).
func (a *Archivio) Rinomina(id, nome string) error {
	nome, err := pulisciNome(nome)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := range a.d {
		if a.d[i].ID == id {
			a.d[i].Nome = nome
			return a.salva()
		}
	}
	return ErrNonTrovata
}

// Togli cancella una destinazione.
func (a *Archivio) Togli(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := range a.d {
		if a.d[i].ID == id {
			a.d = append(a.d[:i], a.d[i+1:]...)
			return a.salva()
		}
	}
	return ErrNonTrovata
}

// Elenco: prima l'ultima usata, poi le più usate, poi le altre per nome.
func (a *Archivio) Elenco() []Destinazione {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]Destinazione, len(a.d))
	copy(out, a.d)
	ultima := ""
	var quando time.Time
	for _, d := range out {
		if d.Ultima.After(quando) {
			ultima, quando = d.ID, d.Ultima
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if (out[i].ID == ultima) != (out[j].ID == ultima) {
			return out[i].ID == ultima
		}
		if out[i].Usata != out[j].Usata {
			return out[i].Usata > out[j].Usata
		}
		return strings.ToLower(out[i].Nome) < strings.ToLower(out[j].Nome)
	})
	for i := range out {
		out[i].segreto = nil
	}
	return out
}

func (a *Archivio) salva() error {
	s := make([]salvata, 0, len(a.d))
	for _, d := range a.d {
		s = append(s, salvata{ID: d.ID, Nome: d.Nome, Usata: d.Usata, Ultima: d.Ultima, Canale: d.Canale, Segreto: base64.StdEncoding.EncodeToString(d.segreto)})
	}
	b, err := json.MarshalIndent(s, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(a.file), 0o700); err != nil {
		return err
	}
	tmp := a.file + ".nuovo"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.file)
}

// Invia manda il file (con la scritta facoltativa) alla destinazione id.
func (a *Archivio) Invia(id, file, scritta string) error {
	a.mu.Lock()
	var seg []byte
	for _, d := range a.d {
		if d.ID == id {
			seg = d.segreto
		}
	}
	a.mu.Unlock()
	if seg == nil {
		return ErrNonTrovata
	}
	fi, err := os.Stat(file)
	if err != nil {
		return err
	}
	if fi.Size() > LimiteFile {
		return ErrTroppo
	}
	wb, err := a.cif.Decifra(seg)
	if err != nil {
		return err
	}
	if _, _, err := a.ControllaWebhook(string(wb)); err != nil {
		return ErrWebhook
	}
	scritta = strings.TrimSpace(scritta)
	if utf8.RuneCountInString(scritta) > 2000 {
		scritta = string([]rune(scritta)[:2000])
	}
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	var corpo bytes.Buffer
	mw := multipart.NewWriter(&corpo)
	// niente menzioni automatiche (@everyone ecc.) da una scritta incollata
	pj, _ := json.Marshal(map[string]interface{}{"content": scritta, "allowed_mentions": map[string]interface{}{"parse": []string{}}})
	_ = mw.WriteField("payload_json", string(pj))
	fw, err := mw.CreateFormFile("files[0]", filepath.Base(file))
	if err != nil {
		return err
	}
	if _, err := io.Copy(fw, f); err != nil {
		return err
	}
	mw.Close()
	req, err := http.NewRequest("POST", string(wb), &corpo)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("User-Agent", "TassoCattura")
	resp, err := a.client.Do(req)
	if err != nil {
		return ErrRete
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	resp.Body.Close()
	switch {
	case resp.StatusCode == 413:
		return ErrTroppo
	case resp.StatusCode == 429:
		return ErrLimite
	case resp.StatusCode == 401 || resp.StatusCode == 403 || resp.StatusCode == 404:
		return ErrRifiutato
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		return fmt.Errorf("%w: %d", ErrRete, resp.StatusCode)
	}
	a.mu.Lock()
	for i := range a.d {
		if a.d[i].ID == id {
			a.d[i].Usata++
			a.d[i].Ultima = a.ora()
		}
	}
	err = a.salva()
	a.mu.Unlock()
	return err
}
