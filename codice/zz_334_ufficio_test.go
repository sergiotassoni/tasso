package main

import (
	"strings"
	"testing"
)

// 3.3.4 — Ufficio: dire "fatto" solo dopo aver riletto, e non chiamare "pulito" quello che non si legge.

func Test334UfficioRilegge(t *testing.T) {
	for id, pezzi := range map[string][]string{
		"of_hosts": {
			"Non riesco a leggere il file hosts", "[Console]::Out.WriteLine('FAILED')",
			"GetEncoding(28591)", "[IO.File]::WriteAllBytes($hp",
		},
		"of_folders_slow": {
			"niente da azzerare", "Windows non mi ha lasciato azzerare tutte le viste", "[Console]::Out.WriteLine('FAILED')",
		},
		"of_new_meeting": {"if ($nOff) { Say 'Notifiche di Windows: spente", "Windows non me le ha lasciate spegnere"},
		"of_screen_off":  {"{ Remove-Safe $uv } else { Say-Undo $uv }", "$nonFatto = $true; Remove-Safe $u"},
		"of_brightness":  {"{ Remove-Safe $uv } else { Say-UndoCmd $uv }"},
	} {
		s := g3Script(t, id)
		for _, p := range pezzi {
			if !strings.Contains(s, p) {
				t.Errorf("%s: manca %q", id, p)
			}
		}
	}
	h := g3Script(t, "of_hosts")
	h = h[strings.Index(h, `$hp = Join-Path $TassoSys32 'drivers\etc\hosts'`):] // solo il passo, senza il preludio
	// la riscrittura con WriteAllLines cambiava accenti e a capo del file di Windows
	if strings.Contains(h, "WriteAllLines") || strings.Contains(h, "Get-Content -LiteralPath $hp") {
		t.Error("of_hosts: il file va letto e riscritto byte per byte")
	}
	if strings.Index(h, "Non riesco a leggere") > strings.Index(h, "Il file hosts è pulito") {
		t.Error("of_hosts: prima si controlla di averlo letto, poi si dice pulito")
	}
}

// In PowerShell 5.1 -Include viene ignorato insieme a -LiteralPath: uscirebbero tutti i file.
func Test334UfficioNienteIncludeConLiteralPath(t *testing.T) {
	for _, s := range g3TuttiIPassi() {
		if !strings.HasPrefix(s.ID, "of_") {
			continue
		}
		for _, r := range strings.Split(s.Script, "\n") {
			if strings.Contains(r, "Get-ChildItem -LiteralPath") && strings.Contains(r, " -Include ") {
				t.Errorf("%s: -Include con -LiteralPath: %s", s.ID, strings.TrimSpace(r))
			}
		}
	}
}

// Il volume si alza da "troppo basso" (non solo da zero): la frase lo deve dire.
func Test334UfficioVolumeFrase(t *testing.T) {
	for _, id := range []string{"of_meet_mic", "of_meet_speaker"} {
		if d := passoE1(t, id).Desc; !strings.Contains(d, "se è troppo basso") {
			t.Errorf("%s: %q", id, d)
		}
	}
}
