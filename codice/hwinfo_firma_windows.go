//go:build windows

package main

// Collaudo 3.3.2 (B-08): un HWiNFO trovato nelle cartelle dell'utente (Desktop, Download, Documenti,
// o ricordato da lì) si apre solo se il file ha una firma digitale Authenticode valida (WinVerifyTrust,
// senza andare in rete) e il firmatario è l'autore di HWiNFO ("Martin Malik", REALiX). Se la firma
// manca, non è valida, è di un altro o non si può controllare, Tasso NON lo apre e lo dice.
// Giro 3 (G3-07): il nome del firmatario (CN e organizzazione) si confronta per intero con i nomi noti
// (firma_nomi.go) e la catena del certificato che si guarda deve arrivare a un'autorità fidata di
// Windows ed essere per firmare programmi (catenaFirmaBuona).
// Il file resta aperto in sola lettura (nessuno può cambiarlo o sostituirlo) dal controllo fino a
// qualche secondo dopo l'apertura: si apre proprio il file controllato.

import (
	"errors"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modCrypt32Firma   = windows.NewLazySystemDLL("crypt32.dll")
	pCryptMsgGetParam = modCrypt32Firma.NewProc("CryptMsgGetParam")
	pCryptMsgClose    = modCrypt32Firma.NewProc("CryptMsgClose")
)

const cmsgSignerCertInfoParam = 7 // CMSG_SIGNER_CERT_INFO_PARAM

var errFirmaHWiNFO = errors.New("firma di HWiNFO non valida o non controllabile")

// hwinfoFirmato: il file p ha una firma valida di Martin Malik. Se sì, restituisce una funzione che
// libera il file (da chiamare dopo l'apertura; se nessuno la chiama il file si libera dopo 60 secondi).
func hwinfoFirmato(p string) (libera func(), err error) { return exeFirmato(p, firmatarioHWiNFO) }

// exeFirmato: come hwinfoFirmato, con la regola del firmatario data (firma_nomi.go). Lo usa anche
// il telecomando per il programma di Spotify in AppData (caccia ai fratelli di B-08).
func exeFirmato(p string, chi func(cn, org string) bool) (libera func(), err error) {
	libera, _, err = exeFirmatoChiudi(p, chi)
	return libera, err
}

// hwinfoFirmatoChiudi (giro 5, G5-04): come hwinfoFirmato, ma dà anche chiudi, che chiude DAVVERO il
// file subito (libera tiene il file fermo ancora 15 secondi, per l'avvio). Serve quando dopo il
// controllo il file si deve spostare o cancellare (la copia di "Sistema HWiNFO").
func hwinfoFirmatoChiudi(p string) (chiudi func(), err error) {
	_, chiudi, err = exeFirmatoChiudi(p, firmatarioHWiNFO)
	return chiudi, err
}

// exeFirmatoChiudi: il controllo della firma con il file aperto in sola lettura (nessuno lo può
// cambiare, rinominare o cancellare finché è aperto). libera: il file si chiude dopo 15 secondi;
// chiudi: si chiude adesso (e il timer non serve più).
func exeFirmatoChiudi(p string, chi func(cn, org string) bool) (libera, chiudiOra func(), err error) {
	if chi == nil {
		return nil, nil, errFirmaHWiNFO
	}
	n, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return nil, nil, err
	}
	// sola lettura e nessuno può scrivere, rinominare o cancellare il file finché è aperto
	h, err := windows.CreateFile(n, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, nil, err
	}
	var una sync.Once
	chiudi := func() { una.Do(func() { windows.CloseHandle(h) }) }
	if !firmaValida(n, h) {
		chiudi()
		return nil, nil, errFirmaHWiNFO
	}
	cn, org, catena := firmatario(n)
	if !catena || !chi(cn, org) {
		chiudi()
		return nil, nil, errFirmaHWiNFO
	}
	t := time.AfterFunc(60*time.Second, chiudi) // se nessuno lo libera, si libera da solo
	libera = func() {
		// openUser passa da Esplora file: il file resta fermo ancora 15 secondi, il tempo di aprirlo
		t.Reset(15 * time.Second)
	}
	chiudiOra = func() {
		t.Stop()
		chiudi()
	}
	return libera, chiudiOra, nil
}

// firmaValida: WinVerifyTrust dice che la firma Authenticode del file è valida (senza rete: niente
// controllo di revoca online, solo quello che Windows ha già).
func firmaValida(nome *uint16, h windows.Handle) bool {
	fi := windows.WinTrustFileInfo{FilePath: nome, File: h}
	fi.Size = uint32(unsafe.Sizeof(fi))
	d := windows.WinTrustData{
		UIChoice:                        windows.WTD_UI_NONE,
		RevocationChecks:                windows.WTD_REVOKE_NONE,
		UnionChoice:                     windows.WTD_CHOICE_FILE,
		FileOrCatalogOrBlobOrSgnrOrCert: unsafe.Pointer(&fi),
		StateAction:                     windows.WTD_STATEACTION_VERIFY,
		ProvFlags:                       windows.WTD_CACHE_ONLY_URL_RETRIEVAL | windows.WTD_REVOCATION_CHECK_NONE | windows.WTD_SAFER_FLAG,
	}
	d.Size = uint32(unsafe.Sizeof(d))
	err := windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, &d)
	d.StateAction = windows.WTD_STATEACTION_CLOSE
	_ = windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, &d)
	return err == nil
}

// firmatario: nome comune (CN) e organizzazione (O) del certificato che ha firmato il file, e se la sua
// catena arriva a un'autorità fidata di Windows ed è per firmare programmi ("" e false se non si legge).
func firmatario(nome *uint16) (cn, org string, catena bool) {
	var enc, ct, ft uint32
	var store, msg windows.Handle
	if err := windows.CryptQueryObject(windows.CERT_QUERY_OBJECT_FILE, unsafe.Pointer(nome),
		windows.CERT_QUERY_CONTENT_FLAG_PKCS7_SIGNED_EMBED, windows.CERT_QUERY_FORMAT_FLAG_BINARY, 0,
		&enc, &ct, &ft, &store, &msg, nil); err != nil {
		return "", "", false
	}
	defer windows.CertCloseStore(store, 0)
	defer pCryptMsgClose.Call(uintptr(msg))
	var dim uint32
	if r, _, _ := pCryptMsgGetParam.Call(uintptr(msg), cmsgSignerCertInfoParam, 0, 0, uintptr(unsafe.Pointer(&dim))); r == 0 || dim == 0 || dim > 1<<16 {
		return "", "", false
	}
	buf := make([]byte, dim)
	if r, _, _ := pCryptMsgGetParam.Call(uintptr(msg), cmsgSignerCertInfoParam, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&dim))); r == 0 {
		return "", "", false
	}
	info := (*windows.CertInfo)(unsafe.Pointer(&buf[0]))
	cert, err := windows.CertFindCertificateInStore(store, windows.X509_ASN_ENCODING|windows.PKCS_7_ASN_ENCODING, 0,
		windows.CERT_FIND_SUBJECT_CERT, unsafe.Pointer(info), nil)
	if err != nil || cert == nil {
		return "", "", false
	}
	defer windows.CertFreeCertificateContext(cert)
	return nomeAttributo(cert, "2.5.4.3"), nomeAttributo(cert, "2.5.4.10"), catenaFidata(cert, store)
}

// nomeAttributo: un attributo del soggetto del certificato (2.5.4.3 = CN, 2.5.4.10 = O), "" se manca.
func nomeAttributo(cert *windows.CertContext, oid string) string {
	o, err := windows.BytePtrFromString(oid)
	if err != nil {
		return ""
	}
	var out [256]uint16
	nc := windows.CertGetNameString(cert, windows.CERT_NAME_ATTR_TYPE, 0, unsafe.Pointer(o), &out[0], uint32(len(out)))
	if nc <= 1 {
		return ""
	}
	return syscall.UTF16ToString(out[:nc])
}

// catenaFidata (giro 3, G3-07): la catena del certificato del firmatario arriva a un'autorità fidata di
// Windows (del computer, non aggiunta dall'utente: C3B-N1) ed è per firmare programmi (uso 1.3.6.1.5.5.7.3.3). Senza rete (solo quello che Windows ha
// già). La data la controlla WinVerifyTrust con la marca temporale (catenaFirmaBuona).
func catenaFidata(cert *windows.CertContext, store windows.Handle) bool {
	uso, err := windows.BytePtrFromString("1.3.6.1.5.5.7.3.3")
	if err != nil {
		return false
	}
	var para windows.CertChainPara
	para.Size = uint32(unsafe.Sizeof(para))
	para.RequestedUsage.Type = windows.USAGE_MATCH_TYPE_AND
	para.RequestedUsage.Usage.Length = 1
	para.RequestedUsage.Usage.UsageIdentifiers = &uso
	const soloCache = 0x00000004 // CERT_CHAIN_CACHE_ONLY_URL_RETRIEVAL: niente rete
	// C3B-N1: il motore del COMPUTER (HCCE_LOCAL_MACHINE = 1), non quello dell'utente (0): un'autorità
	// aggiunta solo nei certificati dell'utente (anche da un programma senza permessi) non basta.
	const motoreComputer = windows.Handle(1) // HCCE_LOCAL_MACHINE
	var ctx *windows.CertChainContext
	if err := windows.CertGetCertificateChain(motoreComputer, cert, nil, store, &para, soloCache, 0, &ctx); err != nil || ctx == nil {
		return false
	}
	defer windows.CertFreeCertificateChain(ctx)
	return catenaFirmaBuona(ctx.TrustStatus.ErrorStatus)
}
