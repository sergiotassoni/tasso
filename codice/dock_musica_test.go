package main

import "testing"

// I GUID WinRT dei controlli multimediali, come nei metadati di Windows (gli stessi di
// microsoft/windows-rs e saltosystems/winrt-go).
func TestGUIDMusicaWinRT(t *testing.T) {
	casi := map[string]string{
		iidSmtcManagerStatics.String(): "{2050C4EE-11A0-57DE-AED7-C97C70338245}",
		iidSmtcManager.String():        "{CACE8EAC-E86E-504A-AB31-5FF8FF1BCE49}",
		iidSmtcSession.String():        "{7148C835-9B14-5AE2-AB85-DC9B1C14E1A8}",
		iidSmtcMediaProps.String():     "{68856CF6-ADB4-54B2-AC16-05837907ACB6}",
		iidSmtcPlaybackInfo.String():   "{94B4B6CF-E8BA-51AD-87A7-C10ADE106127}",
		iidSmtcTimeline.String():       "{EDE34136-6F25-588D-8ECF-EA5B6735AAA5}",
		iidIAsyncInfo.String():         "{00000036-0000-0000-C000-000000000046}",
		iidRAStreamReference.String():  "{33EE3134-1DD6-4E3A-8067-D1C162E8642B}",
		iidContentTypeProv.String():    "{97D098A5-3B99-4DE9-88A5-E11D2F50C795}",
		iidIStream.String():            "{0000000C-0000-0000-C000-000000000046}",
	}
	for got, want := range casi {
		if got != want {
			t.Errorf("GUID %s, deve essere %s", got, want)
		}
	}
}
