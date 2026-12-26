package main

// Antivirus e firewall: un solo giudizio per tutta Tasso (Salute del PC, voto in Home, report
// Discord, Controllo sicurezza, scansione dell'Ufficio). La logica è in sicurezza/ (provata su
// Linux); qui le letture di Windows e il modo in cui il giudizio arriva agli script.
//
// Sergio 11/12: pochi minuti dopo l'accensione il Centro sicurezza di Windows dice "poor" per
// antivirus e firewall anche se Defender è acceso e aggiornato e il firewall è acceso. Adesso il
// Centro sicurezza è solo il primo indizio: se non dice "ok" Tasso guarda Defender, i profili del
// firewall e il servizio mpssvc; se non si può ancora sapere rilegge dopo 25 secondi e, se resta
// incerto, dice "Windows sta ancora avviando la sicurezza" (0 punti) e ricontrolla tra 2 minuti.
//
// Gli script che usano $TassoSicAV o $TassoSicFW ricevono il giudizio già pronto (writeScript in
// runner.go): titolo, consiglio, punti e pulsante, già tradotti.

import (
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/windows"

	"tasso/sicurezza"
)

// sicurezzaLetturaScript: le letture dirette. Gira solo quando il Centro sicurezza non dice "ok" per
// tutti e due. I nomi dei prodotti di altre marche (SecurityCenter2) li chiedo solo se servono per
// il messaggio: niente elenco degli antivirus a ogni controllo (vedi salute_wsc.go).
const sicurezzaLetturaScript = `
$o = [ordered]@{ def = $null; fwLetto = $false; spenti = @(); svcLetto = $false; svc = $false; avLetti = $false; nomeAV = ''; nomeFW = '' }
try {
  $mp = Get-MpComputerStatus -ErrorAction Stop
  $g = -1
  try { $lu = $mp.AntivirusSignatureLastUpdated; if ($lu -and ([datetime]$lu).Year -gt 2000) { $g = [int][math]::Floor(((Get-Date) - [datetime]$lu).TotalDays) } } catch {}
  if ($g -lt 0 -and $null -ne $mp.AntivirusSignatureAge) { $g = [int]$mp.AntivirusSignatureAge }
  $o.def = [ordered]@{ modo = [string]$mp.AMRunningMode; servizio = [bool]$mp.AMServiceEnabled; av = [bool]$mp.AntivirusEnabled; rt = [bool]$mp.RealTimeProtectionEnabled; giorni = $g }
} catch {}
# ActiveStore: lo stato vero (anche quello deciso dai criteri di gruppo); se non va, quello locale.
$pr = $null
try { $pr = @(Get-NetFirewallProfile -PolicyStore ActiveStore -ErrorAction Stop) } catch { try { $pr = @(Get-NetFirewallProfile -ErrorAction Stop) } catch {} }
if ($null -ne $pr -and $pr.Count -gt 0) { $o.fwLetto = $true; $o.spenti = @($pr | Where-Object { [string]$_.Enabled -eq 'False' } | ForEach-Object { [string]$_.Name }) }
try { $s = Get-Service -Name mpssvc -ErrorAction Stop; $o.svcLetto = $true; $o.svc = ([string]$s.Status -eq 'Running') } catch {}
$defPrinc = $o.def -and ([string]$o.def.modo -eq '' -or [string]$o.def.modo -eq 'Normal') -and $o.def.servizio -and $o.def.av
if ($TassoWscAV -ne 'ok' -and -not $defPrinc) {
  try {
    $p = @(Get-CimInstance -Namespace root/SecurityCenter2 -ClassName AntiVirusProduct -OperationTimeoutSec 15 -ErrorAction Stop | Where-Object { [string]$_.displayName -notmatch 'Defender' })
    $o.avLetti = $true
    $on = @($p | Where-Object { ([int]$_.productState -band 0x1000) -ne 0 })
    if ($on.Count) { $o.nomeAV = [string]$on[0].displayName } elseif ($p.Count) { $o.nomeAV = [string]$p[0].displayName }
  } catch {}
}
if ($TassoWscFW -ne 'ok' -and $o.fwLetto -and $o.spenti.Count -gt 0) {
  try { $f = @(Get-CimInstance -Namespace root/SecurityCenter2 -ClassName FirewallProduct -OperationTimeoutSec 15 -ErrorAction Stop | Where-Object { [string]$_.displayName -notmatch 'Windows' }); if ($f.Count) { $o.nomeFW = [string]$f[0].displayName } } catch {}
}
[Console]::Out.WriteLine('JSON ' + (ConvertTo-Json -InputObject $o -Compress -Depth 4))
`

type letturaSicurezza struct {
	Def *struct {
		Modo     string `json:"modo"`
		Servizio bool   `json:"servizio"`
		AV       bool   `json:"av"`
		RT       bool   `json:"rt"`
		Giorni   int    `json:"giorni"`
	} `json:"def"`
	FwLetto  bool            `json:"fwLetto"`
	Spenti   json.RawMessage `json:"spenti"` // ConvertTo-Json: un solo profilo spento arriva come stringa, non come elenco
	SvcLetto bool            `json:"svcLetto"`
	Svc      bool            `json:"svc"`
	AVLetti  bool            `json:"avLetti"`
	NomeAV   string          `json:"nomeAV"`
	NomeFW   string          `json:"nomeFW"`
}

// elencoStringhe: un elenco JSON di stringhe, anche se PowerShell ne ha mandata una sola o null.
func elencoStringhe(r json.RawMessage) []string {
	var l []string
	if json.Unmarshal(r, &l) == nil {
		return l
	}
	var s string
	if json.Unmarshal(r, &s) == nil && s != "" {
		return []string{s}
	}
	return nil
}

func psApici(s string) string {
	s = strings.NewReplacer("\r", " ", "\n", " ", "‘", "'", "’", "'", "‚", "'", "‛", "'").Replace(s)
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// leggiSicurezza: Centro sicurezza, poi (se serve) le letture dirette.
func leggiSicurezza() sicurezza.Dati {
	d := sicurezza.Dati{WscAV: statoWSC(wscAntivirus), WscFW: statoWSC(wscFirewall), AppenaAcceso: windows.DurationSinceBoot() < 5*time.Minute}
	d.Defender.GiorniFirme = -1
	if !sicurezza.ServonoLetture(d.WscAV, d.WscFW) {
		return d
	}
	pre := "$TassoWscAV = " + psApici(d.WscAV) + "\n$TassoWscFW = " + psApici(d.WscFW) + "\n"
	r := runPS(pre+sicurezzaLetturaScript, 75*time.Second, nil)
	var l letturaSicurezza
	if r.JSON == "" || json.Unmarshal([]byte(r.JSON), &l) != nil {
		return d
	}
	if l.Def != nil {
		d.Defender = sicurezza.Defender{Letto: true, Modo: l.Def.Modo, Servizio: l.Def.Servizio, Antivirus: l.Def.AV, TempoReale: l.Def.RT, GiorniFirme: l.Def.Giorni}
	}
	d.Firewall = sicurezza.Firewall{Letto: l.FwLetto, Spenti: elencoStringhe(l.Spenti), ServizioLetto: l.SvcLetto, ServizioAcceso: l.Svc}
	d.AltriAVLetti = l.AVLetti
	d.NomeAV, d.NomeFW = sicurezza.PulisciNome(l.NomeAV), sicurezza.PulisciNome(l.NomeFW)
	return d
}

var (
	sicMu          sync.Mutex
	sicUltimo      time.Time
	sicAV, sicFW   sicurezza.Esito
	sicRicontrollo atomic.Bool
	sicConfermato  *sicurezza.Dati // G6-6: la lettura che ha già avuto la sua conferma (sotto sicMu)
)

// giudizioSicurezza: il giudizio su antivirus e firewall, uguale per chiunque lo chieda. Se due
// controlli partono insieme (Salute e report) il secondo aspetta e usa lo stesso giudizio.
func giudizioSicurezza() (av, fw sicurezza.Esito) {
	sicMu.Lock()
	defer sicMu.Unlock()
	if !sicUltimo.IsZero() && time.Since(sicUltimo) < 5*time.Second {
		return sicAV, sicFW
	}
	d := leggiSicurezza()
	av, fw = sicurezza.GiudizioAntivirus(d, false), sicurezza.GiudizioFirewall(d, false)
	if sicurezza.ServeRileggere(av, fw) {
		if sicConfermato != nil && !d.AppenaAcceso && reflect.DeepEqual(*sicConfermato, d) {
			// G6-6: la stessa situazione è già stata confermata da una seconda lettura (un antivirus di
			// un'altra marca scaduto o in pausa dura giorni): niente attesa di 25 secondi né secondo PowerShell.
			av, fw = sicurezza.GiudizioAntivirus(d, true), sicurezza.GiudizioFirewall(d, true)
		} else {
			prima := d
			time.Sleep(25 * time.Second) // Windows sta ancora partendo, o non ha risposto: rileggo una volta
			d = leggiSicurezza()
			av, fw = sicurezza.GiudizioAntivirus(d, true), sicurezza.GiudizioFirewall(d, true)
			if reflect.DeepEqual(prima, d) {
				sicConfermato = &prima
			} else {
				sicConfermato = nil
			}
		}
	} else {
		sicConfermato = nil
	}
	if av.Stato == sicurezza.Incerto || fw.Stato == sicurezza.Incerto {
		// "ricontrollo tra poco" deve essere vero: tra 2 minuti la Salute si rifà da sola
		if sicRicontrollo.CompareAndSwap(false, true) {
			time.AfterFunc(2*time.Minute, func() {
				defer guard("sicurezza_windows.go")
				sicRicontrollo.Store(false)
				async("health", healthCheck)
			})
		}
	}
	sicAV, sicFW, sicUltimo = av, fw, time.Now()
	return av, fw
}

// testoSicurezza: un testo del giudizio nella lingua di Tasso ({0} con le reti tradotte, i nomi dei
// prodotti così come sono).
func testoSicurezza(e sicurezza.Esito, modello string) string {
	if modello == "" {
		return ""
	}
	parti := make([]string, len(e.Parti))
	for i, p := range e.Parti {
		switch p {
		case sicurezza.TRetiDominio, sicurezza.TRetiPrivata, sicurezza.TRetiPubblica:
			parti[i] = trGoIntero(p)
		default:
			parti[i] = p
		}
	}
	return strings.ReplaceAll(trGoIntero(modello), "{0}", strings.Join(parti, ", "))
}

// sicurezzaPerScript: le variabili $TassoSicAV* e $TassoSicFW* per gli script.
func sicurezzaPerScript() string {
	av, fw := giudizioSicurezza()
	var b strings.Builder
	for _, x := range []struct {
		nome string
		e    sicurezza.Esito
	}{{"AV", av}, {"FW", fw}} {
		punti := 0
		if x.e.Stato == sicurezza.Problema {
			punti = x.e.Punti
		}
		b.WriteString("\n$TassoSic" + x.nome + " = " + psApici(x.e.Stato))
		b.WriteString("\n$TassoSic" + x.nome + "Codice = " + psApici(x.e.Codice))
		b.WriteString("\n$TassoSic" + x.nome + "Punti = " + strconv.Itoa(punti))
		b.WriteString("\n$TassoSic" + x.nome + "Titolo = " + psApici(testoSicurezza(x.e, x.e.Titolo)))
		b.WriteString("\n$TassoSic" + x.nome + "Consiglio = " + psApici(testoSicurezza(x.e, x.e.Consiglio)))
		b.WriteString("\n$TassoSic" + x.nome + "Azione = " + psApici(x.e.Azione))
	}
	return b.String()
}

// av_update: il pulsante "Aggiorna" della Salute quando l'antivirus di Windows non è aggiornato.
var avUpdateStep = Step{ID: "av_update", Name: "Aggiorna l'antivirus", Desc: "Scarica gli ultimi aggiornamenti di Microsoft Defender (1-2 minuti).", Level: 0, Minutes: 1.5, Timeout: 8 * time.Minute, Script: ofs(`
$mpc = Join-Path $env:ProgramFiles 'Windows Defender\MpCmdRun.exe'
$prima = $null; try { $prima = Get-MpComputerStatus -ErrorAction Stop } catch {}
if (-not $prima -or -not (Test-Path -LiteralPath $mpc)) { Say 'Microsoft Defender non risponde: apri Sicurezza di Windows > Protezione da virus e minacce > Aggiornamenti protezione.'; Open-User 'windowsdefender://threat'; [Console]::Out.WriteLine('SKIPPED'); return }
if ([string]$prima.AMRunningMode -ne '' -and [string]$prima.AMRunningMode -ne 'Normal') { Say 'Microsoft Defender è a riposo perché usi un altro antivirus: aggiorna quello.'; [Console]::Out.WriteLine('SKIPPED'); return }
Say 'Scarico gli aggiornamenti dell''antivirus...'
$code = Run-Watch $mpc '-SignatureUpdate' 'Antivirus' 420
if ($TassoLento) { Say 'Ci metteva troppo: riprova più tardi, oppure fai gli aggiornamenti di Windows.'; [Console]::Out.WriteLine('FAILED'); return }
$dopo = $null; try { $dopo = Get-MpComputerStatus -ErrorAction Stop } catch {}
if ($code -eq 0 -and $dopo -and $dopo.AntivirusSignatureLastUpdated -ge $prima.AntivirusSignatureLastUpdated) { Say 'Antivirus aggiornato.' }
else { Say 'Non sono riuscito ad aggiornare l''antivirus: controlla che internet funzioni e riprova, oppure fai gli aggiornamenti di Windows.'; [Console]::Out.WriteLine('FAILED') }
`)}

func init() {
	insertStepAfter("defender", avUpdateStep)
}
