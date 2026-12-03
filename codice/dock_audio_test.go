//go:build amd64

package main

import "testing"

// Solo gli indirizzi veri delle uscite di Windows arrivano all'audio.
func TestIDUscita(t *testing.T) {
	buoni := []string{"{0.0.0.00000000}.{a1b2c3d4-e5f6-4789-abcd-0123456789ab}"}
	cattivi := []string{"", "x", "{0.0.0.00000000}.{zz}", "{0.0.0.00000000}.{a1b2c3d4-e5f6-4789-abcd-0123456789ab} & calc"}
	for _, s := range buoni {
		if !idUscita.MatchString(s) {
			t.Errorf("scartato: %q", s)
		}
	}
	for _, s := range cattivi {
		if idUscita.MatchString(s) {
			t.Errorf("accettato: %q", s)
		}
	}
}

// I GUID di Core Audio devono essere identici a quelli dell'SDK di Windows (gli stessi del vecchio
// codice C#): uno sbagliato e Windows risponde "classe non registrata".
func TestGUIDAudio(t *testing.T) {
	casi := map[string]string{
		clsidMMDeviceEnumerator.String():   "{BCDE0395-E52F-467C-8E3D-C4579291692E}",
		iidIMMDeviceEnumerator.String():    "{A95664D2-9614-4F35-A746-DE8DB63617E6}",
		iidIAudioSessionMgr2.String():      "{77AA99A0-1BD6-484F-8BC7-2C654C9A9B6F}",
		iidIAudioSessionCtl2.String():      "{BFB7FF88-7239-4FC9-8FA2-07C950BE9C6D}",
		iidISimpleAudioVolume.String():     "{87CE5498-68D6-44E5-9215-6DA47EF883D8}",
		iidIAudioEndpointVolume.String():   "{5CDF2C82-841E-4546-9722-0CF74078229A}",
		clsidPolicyConfigClient.String():   "{870AF99C-171D-4F9E-AF0D-E63DF40C2BC9}",
		iidIPolicyConfig.String():          "{F8679F50-850A-41CF-9C72-430F290290C8}",
		pkeyNomeDispositivo.fmtid.String(): "{A45C254E-DF1C-4EFD-8020-67D146A850E0}",
	}
	for got, want := range casi {
		if got != want {
			t.Errorf("GUID %s, deve essere %s", got, want)
		}
	}
}
