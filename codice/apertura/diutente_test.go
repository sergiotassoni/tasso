package apertura

import "testing"

// c23: un'attività di un altro account, o abbassata a "LeastPrivilege", non è "già a posto".
func TestDiUtente(t *testing.T) {
	sid, nome := "S-1-5-21-1-2-3-1001", `PC-CASA\Mario`
	casi := []struct {
		utente string
		vuole  bool
	}{
		{"S-1-5-21-1-2-3-1001", true},
		{"s-1-5-21-1-2-3-1001", true},
		{`PC-CASA\Mario`, true},
		{`pc-casa\mario`, true},
		{"Mario", true},
		{"S-1-5-21-1-2-3-1002", false}, // un altro account dello stesso PC
		{`PC-CASA\Anna`, false},
		{"Anna", false},
		{"", false},
	}
	for _, c := range casi {
		if got := (Attivita{Utente: c.utente}).DiUtente(sid, nome); got != c.vuole {
			t.Errorf("DiUtente(%q) = %v, voglio %v", c.utente, got, c.vuole)
		}
	}
	x := `<?xml version="1.0" encoding="UTF-16"?><Task><Principals><Principal id="Author"><UserId>S-1-5-21-1-2-3-1001</UserId><LogonType>InteractiveToken</LogonType><RunLevel>LeastPrivilege</RunLevel></Principal></Principals><Settings><Enabled>true</Enabled></Settings><Actions><Exec><Command>C:\Program Files\Tasso\Tasso.exe</Command><Arguments>--min</Arguments></Exec></Actions></Task>`
	a, err := LeggiAttivita(x)
	if err != nil {
		t.Fatal(err)
	}
	if !a.DiUtente(sid, nome) || a.Livello != "LeastPrivilege" {
		t.Errorf("letta male: %+v", a)
	}
}
