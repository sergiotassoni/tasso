package main

import (
	"strings"
	"testing"
	"unsafe"
)

// Giro 12: controlli sul codice di Windows (la logica è provata in tempcpu/avvio_diretto_test.go,
// modipc/modipc_test.go, perif/perif_test.go, sicurezza/sicurezza_test.go, che girano anche su Linux).

// G12-01: HWiNFO64 (uiAccess="true") si apre con ShellExecuteEx da Tasso amministratore, mai con
// CreateProcess (errore 740 sempre); la struttura per Windows è quella giusta.
func TestG12HwinfoShellExecuteEx(t *testing.T) {
	if n := unsafe.Sizeof(shellExecuteInfo{}); n != 112 {
		t.Fatalf("SHELLEXECUTEINFOW a 64 bit è di 112 byte, qui %d", n)
	}
	s := g5leggi(t, "hwinfo_admin_windows.go")
	if strings.Contains(s, "windows.CreateProcess(") {
		t.Error("hwinfo_admin_windows.go: CreateProcess con HWiNFO dà sempre errore 740")
	}
	a := g5funzione(t, s, "avviaDirettoHwinfo")
	for _, w := range []string{"procShellExecuteExW.Call(", `UTF16PtrFromString("open")`, "seeMaskNoCloseProcess | seeMaskNoAsync | seeMaskFlagNoUI",
		"nShow:       swShowMinNoActive", "lpDirectory: dir", "windows.GetProcessId(sei.hProcess)", "windows.CloseHandle(sei.hProcess)", "&tempcpu.ErrAvvio{Num: num"} {
		if !strings.Contains(a, w) {
			t.Errorf("avviaDirettoHwinfo: manca %q", w)
		}
	}
	m := g5funzione(t, s, "avviaHwinfoMeglio")
	for _, w := range []string{"tempcpu.AvviaHwinfo(", "Registro: sensoriRegistro", "hwinfoFirmato(p)"} {
		if !strings.Contains(m, w) {
			t.Errorf("avviaHwinfoMeglio: manca %q", w)
		}
	}
}

// G12-02: il Boost acceso entra nei controlli di modoCambia e la nota arriva a finestra, isola e menu.
func TestG12ModoCambiaBoost(t *testing.T) {
	s := g5leggi(t, "modi_pc.go")
	f := g5funzione(t, s, "modoCambia")
	for _, w := range []string{"modipc.SpegniPrimaIlBoost(id, st)", "modoSpegniBoost()", "modipc.MsgBoostSpento", "dockModoAggiorna(true, fatta, nota)", "fine(ok, nota)"} {
		if !strings.Contains(f, w) {
			t.Errorf("modoCambia: manca %q", w)
		}
	}
	if !strings.Contains(g5funzione(t, s, "modoStato"), "Boost: boostAccesoAdesso()") {
		t.Error("modoStato: manca il Boost")
	}
	if !strings.Contains(g5funzione(t, s, "modoSpegniBoost"), "boostOff(true)") {
		t.Error("modoSpegniBoost: deve spegnere come \"Rimetti com'era\"")
	}
	if !strings.Contains(g5funzione(t, g5leggi(t, "boost.go"), "restoreBoostMode"), "modipc.RimettiDopoBoost(cur, target, prev, sempre)") {
		t.Error("restoreBoostMode: con sempre non deve togliere una modalità scelta a mano")
	}
	if !strings.Contains(g5funzione(t, g5leggi(t, "extras.go"), "gameTick"), "modipc.GiocoNuovoCambia(prev, target, vecchio, before, modoMano.Load())") {
		t.Error("gameTick: al cambio di gioco deve rispettare la modalità scelta a mano")
	}
	if !strings.Contains(g5leggi(t, "ui/dock.html"), "msg(m.nota ? String(m.nota)") {
		t.Error("isola: la nota del Boost spento non si vede")
	}
}
