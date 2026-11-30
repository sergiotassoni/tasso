package dock

import "testing"

func TestDiscordCanale(t *testing.T) {
	ok := map[string]string{
		"https://discord.com/channels/123456789012345678/987654321098765432": "discord://-/channels/123456789012345678/987654321098765432",
		"https://discord.com/channels/@me/987654321098765432":                "discord://-/channels/@me/987654321098765432",
		"https://ptb.discord.com/channels/1/2/3":                             "discord://-/channels/1/2/3",
		"https://discordapp.com/channels/11/22/":                             "discord://-/channels/11/22",
	}
	for in, want := range ok {
		if got, ok := DiscordCanale(in); !ok || got != want {
			t.Errorf("%s: %q %v, voglio %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"https://discord.com/", "https://discord.com/channels/1", "https://discord.com/channels/a/b",
		"https://evil.com/channels/1/2", "https://discord.com.evil.com/channels/1/2", "discord://-/channels/1/2",
		"https://discord.com/channels/1/2/3/4", "https://discord.com/channels/1/@me", "https://discord.com/invite/abc"} {
		if got, ok := DiscordCanale(in); ok {
			t.Errorf("%s: non doveva passare (%q)", in, got)
		}
	}
}
