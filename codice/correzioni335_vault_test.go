package main

// 3.3.5: Portachiavi (n. 1, 3, 23, 24, 26, 27, 108, 136). La pagina del browser è finta (oggetti UI
// Automation finti con dentro campi e riquadri), le funzioni che compilano sono quelle vere.
// Per i casi "browser" il programma di prova va copiato e lanciato con il nome chrome.exe.

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"tasso/autotipo"
)

type nodoFinto struct {
	vtbl    *[64]uintptr
	tipo    int32
	nome    string
	pw      bool
	rifiuta bool // non accetta SetValue
	val     string
	padre   *nodoFinto
	figli   []*nodoFinto
	hwnd    uintptr // se c'è, SetFocus dà la tastiera a questa finestra vera
}

type listaFinta struct {
	vtbl *[64]uintptr
	l    []*nodoFinto
}

var (
	finti       []interface{} // tenuti vivi
	vtNodo      [64]uintptr
	vtValore    [64]uintptr
	vtLista     [64]uintptr
	vtCammina   [64]uintptr
	vtAuto      [64]uintptr
	fintoFuoco  *nodoFinto
	fintaRadice *nodoFinto
	valori      = map[uintptr]*nodoFinto{}
	fintiPronti bool
)

func nodo(p uintptr) *nodoFinto { return (*nodoFinto)(puntatore(p)) }
func scriviP(dove uintptr, v uintptr) {
	*(*uintptr)(puntatore(dove)) = v
}
func scriviI(dove uintptr, v bool) uintptr {
	var n int32
	if v {
		n = 1
	}
	*(*int32)(puntatore(dove)) = n
	return 0
}
func bstrDi(s string) uintptr {
	u, _ := windows.UTF16FromString(s)
	b, _, _ := pSysAllocString.Call(uintptr(unsafe.Pointer(&u[0])))
	return b
}

func preparaFinti() {
	if fintiPronti {
		return
	}
	fintiPronti = true
	cb := windows.NewCallback
	uno := cb(func(a uintptr) uintptr { return 1 })
	for _, v := range []*[64]uintptr{&vtNodo, &vtValore, &vtLista, &vtCammina, &vtAuto} {
		v[1], v[2] = uno, uno
	}
	vtNodo[3] = cb(func(a uintptr) uintptr {
		n := nodo(a)
		fintoFuoco = n
		if n.hwnd != 0 {
			user32.NewProc("SetFocus").Call(n.hwnd)
		}
		return 0
	})
	vtNodo[5] = cb(func(a, sc, c, p uintptr) uintptr { scriviP(p, 0); return 0 })
	vtNodo[6] = cb(func(a, sc, c, p uintptr) uintptr {
		l := &listaFinta{vtbl: &vtLista}
		soloPw := *(*uintptr)(puntatore(c + 8)) == uiaIsPasswordProp
		var gira func(n *nodoFinto)
		gira = func(n *nodoFinto) {
			if (soloPw && n.pw) || (!soloPw && n.tipo == uiaControlEdit) {
				l.l = append(l.l, n)
			}
			for _, f := range n.figli {
				gira(f)
			}
		}
		gira(nodo(a))
		finti = append(finti, l)
		scriviP(p, uintptr(unsafe.Pointer(l)))
		return 0
	})
	vtNodo[14] = cb(func(a, id, iid, p uintptr) uintptr {
		if nodo(a).tipo != uiaControlEdit {
			return 0x80004005
		}
		v := &nodoFinto{vtbl: &vtValore}
		finti = append(finti, v)
		valori[uintptr(unsafe.Pointer(v))] = nodo(a)
		scriviP(p, uintptr(unsafe.Pointer(v)))
		return 0
	})
	vtNodo[20] = cb(func(a, p uintptr) uintptr { *(*uint32)(puntatore(p)) = uint32(os.Getpid()); return 0 })
	vtNodo[21] = cb(func(a, p uintptr) uintptr { *(*int32)(puntatore(p)) = nodo(a).tipo; return 0 })
	vtNodo[23] = cb(func(a, p uintptr) uintptr { scriviP(p, bstrDi(nodo(a).nome)); return 0 })
	vtNodo[29] = cb(func(a, p uintptr) uintptr { scriviP(p, bstrDi("")); return 0 })
	vtNodo[26] = cb(func(a, p uintptr) uintptr { return scriviI(p, nodo(a) == fintoFuoco) })
	vtNodo[28] = cb(func(a, p uintptr) uintptr { return scriviI(p, true) })
	vtNodo[35] = cb(func(a, p uintptr) uintptr { return scriviI(p, nodo(a).pw) })
	vtNodo[38] = cb(func(a, p uintptr) uintptr { return scriviI(p, false) })
	vtValore[3] = cb(func(a, b uintptr) uintptr {
		n := valori[a]
		if n.rifiuta {
			return 0x80004005
		}
		n.val = bstrToString(b)
		return 0
	})
	vtValore[4] = cb(func(a, p uintptr) uintptr {
		v := valori[a].val
		if valori[a].pw {
			v = ""
		}
		scriviP(p, bstrDi(v))
		return 0
	})
	vtValore[5] = cb(func(a, p uintptr) uintptr { return scriviI(p, false) })
	vtLista[3] = cb(func(a, p uintptr) uintptr {
		*(*int32)(puntatore(p)) = int32(len((*listaFinta)(puntatore(a)).l))
		return 0
	})
	vtLista[4] = cb(func(a, i, p uintptr) uintptr {
		scriviP(p, uintptr(unsafe.Pointer((*listaFinta)(puntatore(a)).l[i])))
		return 0
	})
	punta := func(n *nodoFinto) uintptr { return uintptr(unsafe.Pointer(n)) }
	vtCammina[3] = cb(func(w, e, p uintptr) uintptr { scriviP(p, punta(nodo(e).padre)); return 0 })
	vtCammina[4] = cb(func(w, e, p uintptr) uintptr {
		scriviP(p, 0)
		if f := nodo(e).figli; len(f) > 0 {
			scriviP(p, punta(f[0]))
		}
		return 0
	})
	vtCammina[6] = cb(func(w, e, p uintptr) uintptr {
		scriviP(p, 0)
		if pa := nodo(e).padre; pa != nil {
			for i, f := range pa.figli {
				if f == nodo(e) && i+1 < len(pa.figli) {
					scriviP(p, punta(pa.figli[i+1]))
				}
			}
		}
		return 0
	})
	vtAuto[3] = cb(func(a, x, y, p uintptr) uintptr { return scriviI(p, x == y) })
	vtAuto[6] = cb(func(a, h, p uintptr) uintptr { scriviP(p, punta(fintaRadice)); return 0 })
	vtAuto[8] = cb(func(a, p uintptr) uintptr { scriviP(p, punta(fintoFuoco)); return 0 })
	cammina := &nodoFinto{vtbl: &vtCammina}
	finti = append(finti, cammina)
	vtAuto[16] = cb(func(a, p uintptr) uintptr { scriviP(p, punta(cammina)); return 0 })
	vtAuto[23] = cb(func(a, prop, v, p uintptr) uintptr {
		c := &[2]uintptr{uintptr(unsafe.Pointer(&vtLista)), prop} // la condizione: si guarda solo prop
		finti = append(finti, c)
		scriviP(p, uintptr(unsafe.Pointer(c)))
		return 0
	})
}

func n335(tipo int32, nome string, figli ...*nodoFinto) *nodoFinto {
	n := &nodoFinto{vtbl: &vtNodo, tipo: tipo, nome: nome, figli: figli}
	for _, f := range figli {
		f.padre = n
	}
	finti = append(finti, n)
	return n
}
func pw335(nome string) *nodoFinto { n := n335(uiaControlEdit, nome); n.pw = true; return n }

// prova335: portachiavi vero in una cartella di prova, finestra vera (un campo di testo) davanti.
func prova335(t *testing.T) (*uia, uintptr) {
	t.Helper()
	runtime.LockOSThread()
	preparaFinti()
	appDir = t.TempDir()
	vaultMu.Lock()
	vaultLockNow()
	vaultMu.Unlock()
	if r := vaultCreate("1234"); r != "ok" {
		t.Fatal(r)
	}
	cls, _ := windows.UTF16PtrFromString("EDIT")
	tit, _ := windows.UTF16PtrFromString("")
	h, _, _ := pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(tit)), 0x10CF0000, 50, 50, 500, 100, 0, 0, 0, 0)
	if h == 0 {
		t.Skip("nessuna finestra")
	}
	t.Cleanup(func() { user32.NewProc("DestroyWindow").Call(h); runtime.UnlockOSThread() })
	vtpSetFg.Call(h)
	pompa335(300 * time.Millisecond)
	if vtFg() != h {
		t.Skip("la finestra di prova non viene davanti")
	}
	a := &nodoFinto{vtbl: &vtAuto}
	finti = append(finti, a)
	return &uia{a: comObj(uintptr(unsafe.Pointer(a)))}, h
}

func pompa335(d time.Duration) {
	var m [8]uintptr
	for fine := time.Now().Add(d); time.Now().Before(fine); {
		if r, _, _ := user32.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&m[0])), 0, 0, 0, 1); r != 0 {
			user32.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&m[0])))
			user32.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&m[0])))
			continue
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func voce335(t *testing.T, e vaultEntry) string {
	t.Helper()
	id, r := vaultSalvaID(e)
	if r != "ok" {
		t.Fatal(r)
	}
	return id
}

func o335(n *nodoFinto) comObj { return comObj(uintptr(unsafe.Pointer(n))) }

func riempi335(t *testing.T, u *uia, el *nodoFinto, h uintptr, id string) string {
	t.Helper()
	s, m := vtPrendi(id)
	if s == nil {
		t.Fatal(m)
	}
	defer s.cancella()
	fintoFuoco = el
	msg, _ := vtRiempi(u, o335(el), h, s)
	return msg
}

// Account senza nome utente: la password va nel suo campo, mai in quello dell'email (n. 108).
func TestV335PasswordMaiNelCampoEmail(t *testing.T) {
	u, h := prova335(t)
	id := voce335(t, vaultEntry{Site: "Prova", Pw: "Segreta-9x"})
	mail, pw := n335(uiaControlEdit, "Email"), pw335("Password")
	fintaRadice = n335(50032, "finestra", n335(uiaControlDocument, "pagina", mail, pw))
	if m := riempi335(t, u, mail, h, id); m != "" {
		t.Fatalf("messaggio: %s", m)
	}
	if mail.val != "" || pw.val != "Segreta-9x" {
		t.Errorf("email=%q password=%q", mail.val, pw.val)
	}
	// login in due passaggi: il campo della password non c'è ancora, non si scrive niente
	mail2 := n335(uiaControlEdit, "Email")
	fintaRadice = n335(50032, "finestra", n335(uiaControlDocument, "pagina", mail2))
	if m := riempi335(t, u, mail2, h, id); m != msgVtSenzaUtente || mail2.val != "" {
		t.Errorf("senza campo password: %q, email=%q", m, mail2.val)
	}
	if x := testoFinestra335(h); x != "" {
		t.Errorf("tasti scritti nella finestra: %q", x)
	}
	// anche con "scrivi lettera per lettera": i tasti vanno con la tastiera sul campo password
	id2 := voce335(t, vaultEntry{Site: "Prova2", Pw: "abc", Keys: true})
	mail3 := n335(uiaControlEdit, "Email")
	fintaRadice = n335(50032, "finestra", n335(uiaControlDocument, "pagina", mail3))
	if m := riempi335(t, u, mail3, h, id2); m != msgVtSenzaUtente || testoFinestra335(h) != "" {
		t.Errorf("a tasti senza campo password: %q %q", m, testoFinestra335(h))
	}
}

func testoFinestra335(h uintptr) string {
	pompa335(200 * time.Millisecond)
	var b [256]uint16
	user32.NewProc("GetWindowTextW").Call(h, uintptr(unsafe.Pointer(&b[0])), 256)
	return windows.UTF16ToString(b[:])
}

// La password non finisce in un riquadro (iframe) di un altro sito, neanche se viene prima (n. 3).
func TestV335PasswordNonNelRiquadro(t *testing.T) {
	u, h := prova335(t)
	id := voce335(t, vaultEntry{Site: "Prova", User: "io", Pw: "Segreta-9x"})
	utente, pw, altrui := n335(uiaControlEdit, "Utente"), pw335("Password"), pw335("Password")
	fintaRadice = n335(50032, "f", n335(uiaControlDocument, "pagina", n335(uiaControlDocument, "riquadro", altrui), utente, pw))
	if m := riempi335(t, u, utente, h, id); m != "" || altrui.val != "" || pw.val != "Segreta-9x" || utente.val != "io" {
		t.Errorf("%q utente=%q pw=%q riquadro=%q", m, utente.val, pw.val, altrui.val)
	}
	// solo il riquadro ha un campo password: si scrive solo l'utente
	utente2, altrui2 := n335(uiaControlEdit, "Utente"), pw335("Password")
	fintaRadice = n335(50032, "f", n335(uiaControlDocument, "pagina", n335(uiaControlDocument, "riquadro", altrui2), utente2))
	if m := riempi335(t, u, utente2, h, id); m != "" || altrui2.val != "" || utente2.val != "io" {
		t.Errorf("%q utente=%q riquadro=%q", m, utente2.val, altrui2.val)
	}
	// modulo di accesso tutto dentro il riquadro (scelto dall'utente): si compila lì
	ut3, pw3 := n335(uiaControlEdit, "Utente"), pw335("Password")
	fintaRadice = n335(50032, "f", n335(uiaControlDocument, "pagina", pw335("altra"), n335(uiaControlDocument, "riquadro", ut3, pw3)))
	if m := riempi335(t, u, ut3, h, id); m != "" || pw3.val != "Segreta-9x" {
		t.Errorf("%q pw=%q", m, pw3.val)
	}
}

// Lettera per lettera: quello che c'era nel campo viene sostituito (n. 26).
func TestV335TastiSostituiscono(t *testing.T) {
	u, h := prova335(t)
	id := voce335(t, vaultEntry{Site: "P", User: "nuovo", Pw: "x", Keys: true, Seq: "{UTENTE}"})
	v, _ := windows.UTF16PtrFromString("vecchio")
	user32.NewProc("SetWindowTextW").Call(h, uintptr(unsafe.Pointer(v)))
	campo := n335(uiaControlEdit, "Utente")
	campo.val = "vecchio"
	fintaRadice = n335(50032, "f", campo)
	fintoFuoco = campo
	fatto := make(chan string, 1)
	s, _ := vtPrendi(id)
	go func() { m, _ := vtRiempi(u, o335(campo), h, s); fatto <- m }()
	m := ""
	for aspetta := true; aspetta; {
		pompa335(30 * time.Millisecond)
		select {
		case m = <-fatto:
			aspetta = false
		default:
		}
	}
	if x := testoFinestra335(h); m != "" || x != "nuovo" {
		t.Errorf("%q, nel campo: %q", m, x)
	}
}

// Nel browser si scrive solo in un campo della pagina (n. 23). Solo se il programma si chiama chrome.exe.
func TestV335BrowserSoloNeiCampi(t *testing.T) {
	u, h := prova335(t)
	if !autotipo.Browser[vtContesto(nil, h).Exe] {
		t.Skip("va lanciato come chrome.exe")
	}
	barra, campo, combo := n335(uiaControlEdit, "Barra degli indirizzi e di ricerca"), n335(uiaControlEdit, "Email"), n335(50003, "Email")
	pag := n335(uiaControlDocument, "pagina", campo, combo)
	fintaRadice = n335(50032, "f", barra, pag)
	for n, vuoi := range map[*nodoFinto]bool{barra: true, pag: true, campo: false, combo: false} {
		if vtPostoSbagliato(u, o335(n), h) != vuoi {
			t.Errorf("%s: atteso %v", n.nome, vuoi)
		}
	}
	if !vtPostoSbagliato(u, 0, h) {
		t.Error("nessun campo: posto sbagliato")
	}
	// menu a tendina dell'email e account senza utente: niente password alla cieca
	id := voce335(t, vaultEntry{Site: "P", Pw: "Segreta-9x"})
	s, _ := vtPrendi(id)
	fintoFuoco = combo
	if m, _ := vtRiempi(u, 0, h, s); m != msgVtSenzaUtente || testoFinestra335(h) != "" {
		t.Errorf("alla cieca: %q %q", m, testoFinestra335(h))
	}
}

// "Usa e salva": cambio password sulla voce giusta, prima si salva e poi si scrive (n. 27 e 136).
func TestV335GeneraCambiaESalvaPrima(t *testing.T) {
	u, h := prova335(t)
	if !autotipo.Browser[vtContesto(nil, h).Exe] {
		t.Skip("va lanciato come chrome.exe")
	}
	id := voce335(t, vaultEntry{Site: "esempio.it", User: "io@esempio.it", Pw: "vecchia", Web: "esempio.it"})
	barra := n335(uiaControlEdit, "Barra degli indirizzi e di ricerca")
	barra.val = "https://www.esempio.it/profilo"
	attuale, nuova, ripeti := pw335("Password attuale"), pw335("Nuova password"), pw335("Conferma nuova password")
	altrui := pw335("Nuova password")
	fintaRadice = n335(50032, "f", barra, n335(uiaControlDocument, "pagina", attuale, nuova, ripeti, n335(uiaControlDocument, "riq", altrui)))
	fintoFuoco = nuova
	st := &vtStato{u: u, el: o335(nuova), top: h, isPw: true, valido: true, ctx: vtContesto(u, h)}
	if st.ctx.Host == "" {
		t.Fatalf("contesto: %+v", st.ctx)
	}
	st.generaAdesso(vtU16("Nuova-123"))
	v, _ := vaultVoce(id)
	if len(vaultItems) != 1 || v.Pw != "Nuova-123" || v.Prima != "vecchia" || nuova.val != "Nuova-123" || ripeti.val != "Nuova-123" || attuale.val != "" || altrui.val != "" {
		t.Errorf("voci %d, %+v, campi %q %q %q riquadro %q", len(vaultItems), v, attuale.val, nuova.val, ripeti.val, altrui.val)
	}
	// modifica dalla pagina: la password di prima resta copiabile
	if r := vaultSalva(vaultEntry{ID: id, Site: "esempio.it", User: "io@esempio.it"}); r != "ok" {
		t.Error(r)
	}
	if v, _ = vaultVoce(id); v.Prima != "vecchia" || v.Pw != "Nuova-123" {
		t.Errorf("dopo Modifica: %+v", v)
	}
	// il campo non accetta e la tastiera è altrove: tutto torna com'era
	nuova.val, nuova.rifiuta, ripeti.rifiuta, altrui.rifiuta = "", true, true, true
	fintoFuoco = barra
	st.generaAdesso(vtU16("Terza-456"))
	if v, _ = vaultVoce(id); v.Pw != "Nuova-123" || v.Prima != "vecchia" || len(vaultItems) != 1 {
		t.Errorf("annullato male: %+v (%d voci)", v, len(vaultItems))
	}
	// il salvataggio non riesce (la cartella non si può scrivere): nella pagina non si scrive niente
	nuova.rifiuta, ripeti.rifiuta, fintoFuoco = false, false, nuova
	f := filepath.Join(t.TempDir(), "file")
	os.WriteFile(f, nil, 0o644)
	appDir = filepath.Join(f, "dentro")
	st.generaAdesso(vtU16("Quarta-789"))
	if nuova.val != "" {
		t.Errorf("scritta senza salvarla: %q", nuova.val)
	}
}

func TestV335VoceDaCambiare(t *testing.T) {
	a, b := vtVoce{ID: "a", User: "Io@x.it"}, vtVoce{ID: "b", User: "altro"}
	for _, c := range []struct {
		v      []vtVoce
		utente string
		cambio bool
		vuoi   string
	}{
		{nil, "", true, ""}, {[]vtVoce{a}, "io@x.it", false, "a"}, {[]vtVoce{a}, "", true, "a"}, {[]vtVoce{a}, "", false, ""},
		{[]vtVoce{a, b}, "", true, ""}, {[]vtVoce{a, b}, "ALTRO", true, "b"}, {[]vtVoce{a}, "terzo", true, ""}, {[]vtVoce{a, a}, "io@x.it", true, ""},
	} {
		if id := voceDaCambiare(c.v, c.utente, c.cambio); id != c.vuoi {
			t.Errorf("%+v: %q", c, id)
		}
	}
}

// Il file occupato non fa aprire la copia vecchia; il file rovinato sì (n. 1).
func TestV335PortachiaviOccupato(t *testing.T) {
	appDir = t.TempDir()
	vaultMu.Lock()
	vaultLockNow()
	vaultMu.Unlock()
	if r := vaultCreate("1234"); r != "ok" {
		t.Fatal(r)
	}
	voce335(t, vaultEntry{Site: "uno", Pw: "1"})
	voce335(t, vaultEntry{Site: "due", Pw: "2"})
	vaultLock()
	p, _ := windows.UTF16PtrFromString(vaultPath())
	h, err := windows.CreateFile(p, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if r := vaultUnlock("1234"); r != trGo(errVaultOccupato.Error()) && r != errVaultOccupato.Error() {
		t.Errorf("occupato: %q", r)
	}
	time.AfterFunc(400*time.Millisecond, func() { windows.CloseHandle(h) })
	if r := vaultUnlock("1234"); r != "ok" || len(vaultItems) != 2 {
		t.Errorf("liberato dopo poco: %q, %d voci", r, len(vaultItems))
	}
	vaultLock()
	os.WriteFile(vaultPath(), []byte("\x00\x00\x00"), 0o600)
	if r := vaultUnlock("1234"); r != "ok" || len(vaultItems) != 1 {
		t.Errorf("rovinato: %q, %d voci", r, len(vaultItems))
	}
}

// Alla chiusura la password copiata sparisce dagli appunti; una copia fatta dopo resta (n. 24).
func TestV335AppuntiAllUscita(t *testing.T) {
	if r := copySecret("segreta", true); r != "ok" {
		t.Skip(r)
	}
	pulisciAppuntiAllUscita()
	if n, _, _ := user32.NewProc("IsClipboardFormatAvailable").Call(13); n != 0 {
		t.Error("la password è rimasta negli appunti")
	}
	copySecret("segreta", true)
	setClipboardSecret("altro testo")
	pulisciAppuntiAllUscita()
	if n, _, _ := user32.NewProc("IsClipboardFormatAvailable").Call(13); n == 0 {
		t.Error("cancellato un testo che non era di Tasso")
	}
	if strings.TrimSpace(msgVtSenzaUtente) == "" {
		t.Error("manca la frase")
	}
}
