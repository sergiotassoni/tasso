package main

// Rete "a consumo" (hotspot del telefono, SIM con pochi giga): prima del test di velocità, che può
// usare fino a 200 MB, la pagina chiede conferma. Si chiede a Windows con INetworkCostManager
// (Network List Manager), senza PowerShell e senza scritte: vale in ogni lingua.

import (
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	clsidNetworkListManager = windows.GUID{Data1: 0xDCB00C01, Data2: 0x570F, Data3: 0x4A9B, Data4: [8]byte{0x8D, 0x69, 0x19, 0x9F, 0xDB, 0xA5, 0x72, 0x3B}}
	iidINetworkCostManager  = windows.GUID{Data1: 0xDCB00008, Data2: 0x570F, Data3: 0x4A9B, Data4: [8]byte{0x8D, 0x69, 0x19, 0x9F, 0xDB, 0xA5, 0x72, 0x3B}}
)

// Valori NLM_CONNECTION_COST.
const (
	nlmCostoFisso     = 0x2 // NLM_CONNECTION_COST_FIXED: giga contati (piano a soglia)
	nlmCostoVariabile = 0x4 // NLM_CONNECTION_COST_VARIABLE: si paga a consumo
)

// costoAConsumo: true se il costo di Windows dice "a consumo" (fisso o variabile).
func costoAConsumo(costo uint32) bool {
	return costo&(nlmCostoFisso|nlmCostoVariabile) != 0
}

// reteAConsumo: "si" se Windows dice che la rete di adesso è a consumo, "no" se non lo è,
// "" se non si sa (in quel caso la pagina non chiede niente, come prima).
func reteAConsumo() string {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := pCoInitializeEx.Call(0, 0) // COINIT_MULTITHREADED, su un filo tutto suo
	if hrOK(hr) {
		defer pCoUninit.Call()
	} else if uint32(hr) != 0x80010106 { // RPC_E_CHANGED_MODE: COM c'è già, va bene lo stesso
		return ""
	}
	var m comObj
	r, _, _ := pCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidNetworkListManager)), 0, 1, // CLSCTX_INPROC_SERVER
		uintptr(unsafe.Pointer(&iidINetworkCostManager)), uintptr(unsafe.Pointer(&m)))
	if !hrOK(r) || m == 0 {
		return ""
	}
	defer m.release()
	// INetworkCostManager: 3 GetCost(DWORD *pCost, NLM_SOCKADDR *pDestIPAddr); NULL = costo di tutto il PC
	var costo uint32
	if !hrOK(m.call(3, uintptr(unsafe.Pointer(&costo)), 0)) {
		return ""
	}
	if costoAConsumo(costo) {
		return "si"
	}
	return "no"
}
