package edge

// Tasso (G7-16): come in WebView2 (UINT32, UINT32 e quattro BOOL da 4 byte: 24 byte). Prima i BOOL
// erano bool di Go da 1 byte e WasKeyDown si leggeva nel posto sbagliato.
type COREWEBVIEW2_PHYSICAL_KEY_STATUS struct {
	RepeatCount   uint32
	ScanCode      uint32
	IsExtendedKey int32
	IsMenuKeyDown int32
	WasKeyDown    int32
	IsKeyReleased int32
}
