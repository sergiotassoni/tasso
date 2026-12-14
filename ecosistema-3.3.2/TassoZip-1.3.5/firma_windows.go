//go:build windows

// Tasso Zip - comprime ed estrae i tuoi file.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

package main

// Firma di Tasso.exe (giro 3, P3): prima di avviare Tasso.exe per "Controlla aggiornamenti" si
// controlla che abbia una firma Authenticode valida (WinVerifyTrust, senza internet: solo la
// cache per la revoca), che il firmatario sia esattamente "Open Source Developer Sergio Tassoni" con un
// certificato Certum e la catena valida (giro 4: firmaDiTassoDa, come Tasso). Uguale in
// Tasso Zip e in Tasso PDF.

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modWintrust                      = windows.NewLazySystemDLL("wintrust.dll")
	procWTHelperProvDataFromState    = modWintrust.NewProc("WTHelperProvDataFromStateData")
	procWTHelperGetProvSignerFromChn = modWintrust.NewProc("WTHelperGetProvSignerFromChain")
	procWTHelperGetProvCertFromChain = modWintrust.NewProc("WTHelperGetProvCertFromChain")
)

// cryptProviderCert: l'inizio di CRYPT_PROVIDER_CERT (wintrust.h): DWORD cbStruct, poi
// PCCERT_CONTEXT pCert (Go allinea il puntatore come C).
type cryptProviderCert struct {
	cbStruct uint32
	pCert    *windows.CertContext
}

// firmaDiTasso: l'exe ha una firma valida di Sergio Tassoni rilasciata da Certum. Qualunque dubbio: false.
func firmaDiTasso(exe string) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	p, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return false
	}
	file := windows.WinTrustFileInfo{Size: uint32(unsafe.Sizeof(windows.WinTrustFileInfo{})), FilePath: p}
	dati := windows.WinTrustData{
		Size:                            uint32(unsafe.Sizeof(windows.WinTrustData{})),
		UIChoice:                        windows.WTD_UI_NONE,
		RevocationChecks:                windows.WTD_REVOKE_NONE,
		UnionChoice:                     windows.WTD_CHOICE_FILE,
		FileOrCatalogOrBlobOrSgnrOrCert: unsafe.Pointer(&file),
		StateAction:                     windows.WTD_STATEACTION_VERIFY,
		ProvFlags:                       windows.WTD_CACHE_ONLY_URL_RETRIEVAL | windows.WTD_REVOCATION_CHECK_NONE,
	}
	azione := windows.WINTRUST_ACTION_GENERIC_VERIFY_V2
	errFirma := windows.WinVerifyTrustEx(windows.InvalidHWND, &azione, &dati)
	defer func() {
		dati.StateAction = windows.WTD_STATEACTION_CLOSE
		_ = windows.WinVerifyTrustEx(windows.InvalidHWND, &azione, &dati)
	}()
	if errFirma != nil || dati.StateData == 0 {
		return false
	}
	if procWTHelperProvDataFromState.Find() != nil || procWTHelperGetProvSignerFromChn.Find() != nil || procWTHelperGetProvCertFromChain.Find() != nil {
		return false
	}
	prov, _, _ := procWTHelperProvDataFromState.Call(uintptr(dati.StateData))
	if prov == 0 {
		return false
	}
	sgnr, _, _ := procWTHelperGetProvSignerFromChn.Call(prov, 0, 0, 0)
	if sgnr == 0 {
		return false
	}
	cert, _, _ := procWTHelperGetProvCertFromChain.Call(sgnr, 0)
	if cert == 0 {
		return false
	}
	// l'indirizzo restituito da wintrust.dll diventa un puntatore (senza aritmetica sui uintptr)
	pc := *(**cryptProviderCert)(unsafe.Pointer(&cert))
	if pc == nil || pc.pCert == nil {
		return false
	}
	pCert := pc.pCert
	// giro 4 (G4-07): come Tasso, il firmatario esatto E l'emittente Certum, e la catena fino a una
	// radice Certum senza errori veri (firmaDiTassoDa, in firmatario.go).
	radice, errori, ok := catenaDi(pCert)
	if !ok {
		return false
	}
	return firmaDiTassoDa(cnDi(pCert, 0), cnDi(pCert, windows.CERT_NAME_ISSUER_FLAG), radice, errori)
}

// cnDi: il nome comune (CN) del soggetto del certificato, o dell'emittente con CERT_NAME_ISSUER_FLAG.
func cnDi(c *windows.CertContext, flag uint32) string {
	oid, err := windows.BytePtrFromString("2.5.4.3")
	if err != nil || c == nil {
		return ""
	}
	buf := make([]uint16, 512)
	n := windows.CertGetNameString(c, windows.CERT_NAME_ATTR_TYPE, flag, unsafe.Pointer(oid), &buf[0], uint32(len(buf)))
	if n <= 1 {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

// catenaDi: la catena del certificato del firmatario per firmare programmi (uso 1.3.6.1.5.5.7.3.3),
// senza rete (solo quello che Windows ha già): il CN della radice e gli errori della catena.
func catenaDi(cert *windows.CertContext) (radice string, errori uint32, ok bool) {
	uso, err := windows.BytePtrFromString("1.3.6.1.5.5.7.3.3")
	if err != nil {
		return "", 0, false
	}
	var para windows.CertChainPara
	para.Size = uint32(unsafe.Sizeof(para))
	para.RequestedUsage.Type = windows.USAGE_MATCH_TYPE_AND
	para.RequestedUsage.Usage.Length = 1
	para.RequestedUsage.Usage.UsageIdentifiers = &uso
	const soloCache = 0x00000004 // CERT_CHAIN_CACHE_ONLY_URL_RETRIEVAL: niente rete
	var ctx *windows.CertChainContext
	if err := windows.CertGetCertificateChain(0, cert, nil, cert.Store, &para, soloCache, 0, &ctx); err != nil || ctx == nil {
		return "", 0, false
	}
	defer windows.CertFreeCertificateChain(ctx)
	if ctx.ChainCount < 1 || ctx.Chains == nil {
		return "", 0, false
	}
	catena := unsafe.Slice(ctx.Chains, ctx.ChainCount)[0]
	if catena == nil || catena.NumElements < 1 || catena.Elements == nil {
		return "", 0, false
	}
	el := unsafe.Slice(catena.Elements, catena.NumElements)
	ultimo := el[len(el)-1]
	if ultimo == nil || ultimo.CertContext == nil {
		return "", 0, false
	}
	return cnDi(ultimo.CertContext, 0), ctx.TrustStatus.ErrorStatus, true
}
