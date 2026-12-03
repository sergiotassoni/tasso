package dock

import "strings"

// Microfoni da NON mettere muti con "Spegni microfono" (e da non contare per "Microfono spento").
//
// Criterio semplice (Sergio: "fai tutto il consigliato"):
//   - "Missaggio stereo", "What U Hear", "Wave Out Mix" e simili non sono microfoni: registrano
//     quello che esce dalle casse. Metterli muti non serve alla privacy e può rompere una
//     registrazione o una diretta. Si saltano.
//   - Anche i cavi audio virtuali (VB-Audio Cable, Voicemeeter, Virtual Audio Cable) si saltano,
//     perché di solito portano musica o suoni del gioco e non la voce.
//   - MA se l'utente ha scelto quel dispositivo come microfono di Windows (predefinito o per le
//     comunicazioni), è il suo microfono: si mette muto come gli altri. Chi usa Voicemeeter come
//     microfono lo sceglie quasi sempre come predefinito.
//   - Tutti gli altri (webcam, cuffie, microfoni USB, NVIDIA Broadcast…) restano: si mettono muti.

var micNonVoce = []string{
	// missaggio stereo in varie lingue (anche quelle dei driver Realtek)
	"stereo mix", "stereomix", "missaggio stereo", "mixage stéréo", "mixage stereo", "mezcla estéreo",
	"mezcla estereo", "mix stéréo", "stereo-mix",
	"what u hear", "what you hear", "wave out mix", "wave out", "loopback", "rec. playback",
	// cavi audio virtuali
	"vb-audio", "cable output", "voicemeeter", "virtual audio cable", "line 1 (virtual",
}

// MicNonVoce: true se il dispositivo di registrazione con questo nome non va messo muto.
// predefinito = è il microfono scelto in Windows (eConsole o eCommunications).
func MicNonVoce(nome string, predefinito bool) bool {
	if predefinito {
		return false
	}
	n := strings.ToLower(nome)
	for _, p := range micNonVoce {
		if strings.Contains(n, p) {
			return true
		}
	}
	return false
}
