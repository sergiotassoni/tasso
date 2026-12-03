package dock

import "testing"

func TestMicNonVoce(t *testing.T) {
	casi := []struct {
		nome  string
		pred  bool
		salta bool
	}{
		{"Missaggio stereo (Realtek(R) Audio)", false, true},
		{"Stereo Mix (Realtek High Definition Audio)", false, true},
		{"Stereomix (Realtek(R) Audio)", false, true},
		{"Mixage stéréo (Realtek(R) Audio)", false, true},
		{"Mezcla estéreo (Realtek(R) Audio)", false, true},
		{"What U Hear (Sound Blaster)", false, true},
		{"CABLE Output (VB-Audio Virtual Cable)", false, true},
		{"VoiceMeeter Output (VB-Audio VoiceMeeter VAIO)", false, true},
		// scelto come microfono di Windows: è il microfono dell'utente
		{"VoiceMeeter Output (VB-Audio VoiceMeeter VAIO)", true, false},
		{"Microfono (HD Pro Webcam C920)", false, false},
		{"Microphone (NVIDIA Broadcast)", false, false},
		{"Headset Microphone (HyperX Cloud II)", false, false},
		{"", false, false},
	}
	for _, c := range casi {
		if got := MicNonVoce(c.nome, c.pred); got != c.salta {
			t.Errorf("MicNonVoce(%q, %v) = %v, voglio %v", c.nome, c.pred, got, c.salta)
		}
	}
}
