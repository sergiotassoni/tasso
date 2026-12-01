package main

// Tasso Dock: volume per app (gioco, Discord, Spotify…) e microfono muto al volo.
//
// Lo fa Windows stesso (Core Audio, le stesse cose del "Mixer volume"): un piccolo PowerShell
// resta aperto mentre l'isola è sullo schermo e riceve i comandi una riga alla volta. Tasso
// non tocca l'audio dei programmi in altro modo e non registra niente.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

const psAudio = `
$ErrorActionPreference = 'Stop'
try {
Add-Type -Language CSharp -TypeDefinition @'
using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Runtime.InteropServices;
namespace TassoAudio {
  [ComImport, Guid("BCDE0395-E52F-467C-8E3D-C4579291692E")] class MMDeviceEnumerator {}
  [Guid("A95664D2-9614-4F35-A746-DE8DB63617E6"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IMMDeviceEnumerator {
    int EnumAudioEndpoints(int dataFlow, int stateMask, out IMMDeviceCollection devices);
    int GetDefaultAudioEndpoint(int dataFlow, int role, out IMMDevice endpoint);
  }
  [Guid("0BD7A1BE-7A1A-44DB-8397-CC5392387B5E"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IMMDeviceCollection {
    int GetCount(out uint n);
    int Item(uint i, out IMMDevice d);
  }
  [Guid("D666063F-1587-4E43-81F1-B948E807363F"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IMMDevice {
    int Activate(ref Guid iid, int clsCtx, IntPtr activationParams, [MarshalAs(UnmanagedType.IUnknown)] out object o);
    int OpenPropertyStore(int access, out IPropertyStore ps);
    int GetId([MarshalAs(UnmanagedType.LPWStr)] out string id);
  }
  [StructLayout(LayoutKind.Sequential)] struct PKey { public Guid fmtid; public int pid; }
  [StructLayout(LayoutKind.Explicit, Size = 24)] struct PVar { [FieldOffset(0)] public short vt; [FieldOffset(8)] public IntPtr p; }
  [Guid("886d8eeb-8cf2-4446-8d02-cdba1dbdcf99"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IPropertyStore {
    int GetCount(out int n);
    int GetAt(int i, out PKey k);
    int GetValue(ref PKey k, out PVar v);
  }
  // "Uscita predefinita" come nelle Impostazioni audio di Windows (lo stesso che usano SoundSwitch,
  // EarTrumpet e il modulo AudioDeviceCmdlets): IPolicyConfig del servizio audio di Windows
  [ComImport, Guid("870af99c-171d-4f9e-af0d-e63df40c2bc9")] class PolicyConfigClient {}
  [Guid("f8679f50-850a-41cf-9c72-430f290290c8"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IPolicyConfig {
    int GetMixFormat(IntPtr a, IntPtr b); int GetDeviceFormat(IntPtr a, int b, IntPtr c); int ResetDeviceFormat(IntPtr a);
    int SetDeviceFormat(IntPtr a, IntPtr b, IntPtr c); int GetProcessingPeriod(IntPtr a, int b, IntPtr c, IntPtr d);
    int SetProcessingPeriod(IntPtr a, IntPtr b); int GetShareMode(IntPtr a, IntPtr b); int SetShareMode(IntPtr a, IntPtr b);
    int GetPropertyValue(IntPtr a, int b, IntPtr c, IntPtr d); int SetPropertyValue(IntPtr a, int b, IntPtr c, IntPtr d);
    int SetDefaultEndpoint([MarshalAs(UnmanagedType.LPWStr)] string id, int role);
  }
  public class Uscita { public string Id; public string Nome; public bool Pred; }
  [Guid("77AA99A0-1BD6-484F-8BC7-2C654C9A9B6F"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IAudioSessionManager2 {
    int GetAudioSessionControl(IntPtr a, int b, out IntPtr c);
    int GetSimpleAudioVolume(IntPtr a, int b, out IntPtr c);
    int GetSessionEnumerator(out IAudioSessionEnumerator e);
  }
  [Guid("E2F5BB11-0570-40CA-ACDD-3AA01277DEE8"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IAudioSessionEnumerator {
    int GetCount(out int n);
    int GetSession(int i, out IAudioSessionControl2 s);
  }
  [Guid("bfb7ff88-7239-4fc9-8fa2-07c950be9c6d"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IAudioSessionControl2 {
    int GetState(out int state);
    int GetDisplayName(out IntPtr name);
    int SetDisplayName(string v, ref Guid ctx);
    int GetIconPath(out IntPtr p);
    int SetIconPath(string v, ref Guid ctx);
    int GetGroupingParam(out Guid g);
    int SetGroupingParam(ref Guid g, ref Guid ctx);
    int RegisterAudioSessionNotification(IntPtr n);
    int UnregisterAudioSessionNotification(IntPtr n);
    int GetSessionIdentifier(out IntPtr id);
    int GetSessionInstanceIdentifier(out IntPtr id);
    int GetProcessId(out uint pid);
    int IsSystemSoundsSession();
    int SetDuckingPreference(bool v);
  }
  [Guid("87CE5498-68D6-44E5-9215-6DA47EF883D8"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface ISimpleAudioVolume {
    int SetMasterVolume(float level, ref Guid ctx);
    int GetMasterVolume(out float level);
    int SetMute([MarshalAs(UnmanagedType.Bool)] bool mute, ref Guid ctx);
    int GetMute([MarshalAs(UnmanagedType.Bool)] out bool mute);
  }
  [Guid("5CDF2C82-841E-4546-9722-0CF74078229A"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IAudioEndpointVolume {
    int RegisterControlChangeNotify(IntPtr n);
    int UnregisterControlChangeNotify(IntPtr n);
    int GetChannelCount(out int n);
    int SetMasterVolumeLevel(float db, ref Guid ctx);
    int SetMasterVolumeLevelScalar(float v, ref Guid ctx);
    int GetMasterVolumeLevel(out float db);
    int GetMasterVolumeLevelScalar(out float v);
    int SetChannelVolumeLevel(uint c, float db, ref Guid ctx);
    int SetChannelVolumeLevelScalar(uint c, float v, ref Guid ctx);
    int GetChannelVolumeLevel(uint c, out float db);
    int GetChannelVolumeLevelScalar(uint c, out float v);
    int SetMute([MarshalAs(UnmanagedType.Bool)] bool mute, ref Guid ctx);
    int GetMute([MarshalAs(UnmanagedType.Bool)] out bool mute);
  }
  public class Sessione { public uint Pid; public string Nome; public float Vol; public bool Muto; }
  public static class Mixer {
    static Guid ctx = Guid.Empty;
    [DllImport("ole32.dll")] static extern int PropVariantClear(ref PVar v);
    static string NomeDi(IMMDevice d) {
      IPropertyStore ps; if (d.OpenPropertyStore(0, out ps) != 0 || ps == null) return "";
      var k = new PKey { fmtid = new Guid("a45c254e-df1c-4efd-8020-67d146a850e0"), pid = 14 }; // PKEY_Device_FriendlyName
      PVar v; if (ps.GetValue(ref k, out v) != 0) return "";
      string n = v.vt == 31 ? Marshal.PtrToStringUni(v.p) : "";
      PropVariantClear(ref v);
      return n ?? "";
    }
    // le uscite audio accese (casse, cuffie, monitor…) e quale è quella di adesso
    public static List<Uscita> Uscite() {
      var l = new List<Uscita>();
      var e = (IMMDeviceEnumerator)(new MMDeviceEnumerator());
      string pred = "";
      try { IMMDevice dp; if (e.GetDefaultAudioEndpoint(0, 1, out dp) == 0) dp.GetId(out pred); } catch { }
      IMMDeviceCollection c;
      Marshal.ThrowExceptionForHR(e.EnumAudioEndpoints(0, 1, out c)); // eRender, DEVICE_STATE_ACTIVE
      uint n; Marshal.ThrowExceptionForHR(c.GetCount(out n));
      for (uint i = 0; i < n && i < 12; i++) {
        try { IMMDevice d; Marshal.ThrowExceptionForHR(c.Item(i, out d)); string id; Marshal.ThrowExceptionForHR(d.GetId(out id));
          l.Add(new Uscita { Id = id, Nome = NomeDi(d), Pred = id == pred }); } catch { }
      }
      return l;
    }
    // la rende predefinita per tutto (console, multimedia, comunicazioni), poi ricontrolla
    public static bool ScegliUscita(string id) {
      bool c = false; foreach (var u in Uscite()) c = c || u.Id == id;
      if (!c) return false; // solo un'uscita che c'è davvero
      var pc = (IPolicyConfig)(new PolicyConfigClient());
      for (int r = 0; r < 3; r++) Marshal.ThrowExceptionForHR(pc.SetDefaultEndpoint(id, r));
      foreach (var u in Uscite()) if (u.Id == id) return u.Pred;
      return false;
    }
    static IMMDevice Dispositivo(int flow, int role) {
      var e = (IMMDeviceEnumerator)(new MMDeviceEnumerator());
      IMMDevice d; Marshal.ThrowExceptionForHR(e.GetDefaultAudioEndpoint(flow, role, out d));
      return d;
    }
    static IAudioSessionManager2 Manager(IMMDevice d) {
      Guid iid = typeof(IAudioSessionManager2).GUID; object o;
      Marshal.ThrowExceptionForHR(d.Activate(ref iid, 23, IntPtr.Zero, out o));
      return (IAudioSessionManager2)o;
    }
    // tutte le uscite attive (casse, cuffie…): Discord sulle cuffie e il gioco sulle casse
    static List<IAudioSessionManager2> Managers() {
      var l = new List<IAudioSessionManager2>();
      try {
        var e = (IMMDeviceEnumerator)(new MMDeviceEnumerator());
        IMMDeviceCollection c;
        Marshal.ThrowExceptionForHR(e.EnumAudioEndpoints(0, 1, out c)); // eRender, DEVICE_STATE_ACTIVE
        uint n; Marshal.ThrowExceptionForHR(c.GetCount(out n));
        for (uint i = 0; i < n; i++) {
          try { IMMDevice d; Marshal.ThrowExceptionForHR(c.Item(i, out d)); l.Add(Manager(d)); } catch { }
        }
      } catch { }
      if (l.Count == 0) l.Add(Manager(Dispositivo(0, 1))); // riserva: l'uscita predefinita
      return l;
    }
    // tutti i microfoni attivi (webcam, cuffie USB…): Discord o Teams possono usarne uno che non è
    // il predefinito, e "Microfono spento" deve essere vero per tutti
    static List<IAudioEndpointVolume> Microfoni() {
      var l = new List<IAudioEndpointVolume>();
      var e = (IMMDeviceEnumerator)(new MMDeviceEnumerator());
      IMMDeviceCollection c;
      Marshal.ThrowExceptionForHR(e.EnumAudioEndpoints(1, 1, out c)); // eCapture, DEVICE_STATE_ACTIVE
      uint n; Marshal.ThrowExceptionForHR(c.GetCount(out n));
      for (uint i = 0; i < n; i++) {
        IMMDevice d; Marshal.ThrowExceptionForHR(c.Item(i, out d));
        Guid iid = typeof(IAudioEndpointVolume).GUID; object o;
        Marshal.ThrowExceptionForHR(d.Activate(ref iid, 23, IntPtr.Zero, out o));
        l.Add((IAudioEndpointVolume)o);
      }
      if (l.Count == 0) Marshal.ThrowExceptionForHR(unchecked((int)0x80070490)); // nessun microfono
      return l;
    }
    public static List<Sessione> Elenco() {
      var l = new List<Sessione>();
      foreach (var m in Managers()) {
        IAudioSessionEnumerator en; if (m.GetSessionEnumerator(out en) != 0 || en == null) continue;
        int n; en.GetCount(out n);
        for (int i = 0; i < n; i++) {
          IAudioSessionControl2 s; en.GetSession(i, out s);
          uint pid; s.GetProcessId(out pid);
          int st; s.GetState(out st);
          if (pid == 0 || st == 2) continue; // suoni di sistema, sessioni scadute
          var v = (ISimpleAudioVolume)s; float vol; bool muto;
          v.GetMasterVolume(out vol); v.GetMute(out muto);
          string nome = "";
          try { nome = Process.GetProcessById((int)pid).ProcessName; } catch { continue; }
          l.Add(new Sessione { Pid = pid, Nome = nome, Vol = vol, Muto = muto });
        }
      }
      return l;
    }
    public static bool Imposta(uint pid, float vol) {
      bool fatto = false, trovata = false;
      foreach (var m in Managers()) {
        IAudioSessionEnumerator en; if (m.GetSessionEnumerator(out en) != 0 || en == null) continue;
        int n; en.GetCount(out n);
        for (int i = 0; i < n; i++) {
          IAudioSessionControl2 s; en.GetSession(i, out s);
          uint p; s.GetProcessId(out p);
          if (p != pid) continue;
          var v = (ISimpleAudioVolume)s;
          trovata = true;
          // conta solo se Windows ha accettato davvero (sessione scaduta, cuffie staccate: errore)
          if (v.SetMasterVolume(Math.Max(0f, Math.Min(1f, vol)), ref ctx) != 0) continue;
          if (vol > 0 && v.SetMute(false, ref ctx) != 0) continue;
          fatto = true;
        }
      }
      if (trovata && !fatto) throw new Exception("Windows non ha accettato il volume");
      return fatto;
    }
    // muto solo se lo sono tutti i microfoni attivi
    public static bool MicMuto() {
      foreach (var v in Microfoni()) { bool m; Marshal.ThrowExceptionForHR(v.GetMute(out m)); if (!m) return false; }
      return true;
    }
    public static bool MicImposta(bool m) {
      foreach (var v in Microfoni()) Marshal.ThrowExceptionForHR(v.SetMute(m, ref ctx));
      return MicMuto();
    }
  }
}
'@
} catch { [Console]::Out.WriteLine('ERR avvio ' + $_.Exception.Message); [Console]::Out.Flush(); exit 2 }
[Console]::Out.WriteLine('PRONTO'); [Console]::Out.Flush()
while ($true) {
  $r = [Console]::In.ReadLine()
  if ($r -eq $null) { break }
  $p = $r.Split(' ')
  try {
    switch ($p[0]) {
      'LISTA' {
        $l = @([TassoAudio.Mixer]::Elenco() | ForEach-Object { [ordered]@{ pid = $_.Pid; nome = $_.Nome; vol = [math]::Round($_.Vol, 3); muto = $_.Muto } })
        [Console]::Out.WriteLine('VOL ' + (ConvertTo-Json -Compress -InputObject $l))
      }
      'SET' {
        $ok = [TassoAudio.Mixer]::Imposta([uint32]$p[1], [single]::Parse($p[2], [Globalization.CultureInfo]::InvariantCulture))
        [Console]::Out.WriteLine('SET ' + $ok)
      }
      'USCITE' {
        $l = @([TassoAudio.Mixer]::Uscite() | ForEach-Object { [ordered]@{ id = $_.Id; nome = $_.Nome; pred = $_.Pred } })
        [Console]::Out.WriteLine('USC ' + (ConvertTo-Json -Compress -InputObject $l))
      }
      'USCITA' {
        [Console]::Out.WriteLine('USCOK ' + [TassoAudio.Mixer]::ScegliUscita($p[1]))
      }
      'MIC' {
        [Console]::Out.WriteLine('MIC ' + [TassoAudio.Mixer]::MicMuto())
      }
      'MICMUTO' {
        [Console]::Out.WriteLine('MIC ' + [TassoAudio.Mixer]::MicImposta($p[1] -eq '1'))
      }
    }
  } catch { [Console]::Out.WriteLine('ERR ' + $p[0] + ' ' + $_.Exception.Message) }
  [Console]::Out.Flush()
}
`

type dkAudio struct {
	mu            sync.Mutex
	in            io.WriteCloser
	risp          chan string
	vivo          bool
	errore        string
	falliti       int
	ultimoFallito time.Time // dopo 3 avvii falliti si riprova una volta ogni 2 minuti
	usato         time.Time
	proc          *os.Process
	chiedi        sync.Mutex // un comando alla volta: la risposta è sempre quella del comando giusto
}

var dka = &dkAudio{}

// audioChiedi manda un comando e aspetta la sua risposta (una riga).
func audioChiedi(cmd string, timeout time.Duration) (string, error) {
	if err := audioAvvia(); err != nil {
		return "", err
	}
	dka.chiedi.Lock()
	defer dka.chiedi.Unlock()
	pref := strings.Fields(cmd)[0]
	// ogni comando ha la sua parola di risposta (vedi psAudio): se non combaciano, la risposta
	// giusta verrebbe scartata come "vecchia" e dopo l'attesa PowerShell si chiuderebbe
	// (foto di Sergio, 1 dic: "Windows non ha dato le uscite audio")
	pref = audioRisposta(pref)
	dka.mu.Lock()
	in, risp, proc := dka.in, dka.risp, dka.proc
	dka.usato = time.Now()
	dka.mu.Unlock()
	// svuoto risposte vecchie rimaste (un comando andato oltre il tempo)
	for {
		select {
		case _, ok := <-risp:
			if !ok {
				// il lettore ha chiuso il canale: PowerShell è morto, al prossimo comando riparte
				dka.mu.Lock()
				if dka.proc == proc {
					dka.vivo = false
				}
				dka.mu.Unlock()
				return "", fmt.Errorf("audio chiuso")
			}
			continue
		default:
		}
		break
	}
	if _, err := io.WriteString(in, cmd+"\n"); err != nil {
		return "", err
	}
	scade := time.After(timeout)
	for {
		select {
		case r, ok := <-risp:
			if !ok {
				return "", fmt.Errorf("audio chiuso")
			}
			if strings.HasPrefix(r, "ERR ") {
				return "", fmt.Errorf("%s", strings.TrimPrefix(r, "ERR "+strings.Fields(cmd)[0]+" "))
			}
			if !strings.HasPrefix(r, pref+" ") {
				continue // risposta di un comando vecchio
			}
			return r, nil
		case <-scade:
			// bloccato: lo chiudo, al prossimo comando riparte pulito
			dka.mu.Lock()
			if dka.proc == proc && proc != nil {
				_ = proc.Kill()
				dka.vivo = false
			}
			dka.mu.Unlock()
			return "", fmt.Errorf("Windows non risponde")
		}
	}
}

// audioRisposta: la parola con cui PowerShell risponde a ogni comando.
func audioRisposta(cmd string) string {
	switch cmd {
	case "LISTA":
		return "VOL"
	case "MICMUTO":
		return "MIC"
	case "USCITE":
		return "USC"
	case "USCITA":
		return "USCOK"
	}
	return cmd
}

var dkAudioAvvioMu sync.Mutex

func audioAvvia() error {
	dkAudioAvvioMu.Lock()
	defer dkAudioAvvioMu.Unlock()
	dka.mu.Lock()
	if dka.vivo {
		dka.mu.Unlock()
		return nil
	}
	if dka.falliti >= 3 {
		if time.Since(dka.ultimoFallito) < 2*time.Minute {
			e := dka.errore
			dka.mu.Unlock()
			return fmt.Errorf("audio non disponibile: %s", e)
		}
		// un intoppo passeggero (antivirus all'avvio del PC) si sistema da solo: riprovo una volta
		dka.falliti = 2
	}
	dka.mu.Unlock()
	path, err := writeScript(psAudio)
	if err != nil {
		return err
	}
	cmd := exec.Command(sysExe("powershell.exe"), "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "RemoteSigned", "-File", path)
	cmd.Dir = sistema32()
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	in, err1 := cmd.StdinPipe()
	out, err2 := cmd.StdoutPipe()
	if err1 != nil || err2 != nil {
		togliScript(path)
		return fmt.Errorf("PowerShell")
	}
	if err := cmd.Start(); err != nil {
		togliScript(path)
		dka.mu.Lock()
		dka.falliti++
		dka.ultimoFallito = time.Now()
		dka.errore = err.Error()
		dka.mu.Unlock()
		return err
	}
	job := jobCheMuore(cmd.Process.Pid)
	risp := make(chan string, 8)
	pronto := make(chan string, 1)
	go func() {
		defer guard("dock:audio")
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 64*1024), 1<<20)
		primo := true
		for sc.Scan() {
			r := strings.TrimPrefix(strings.TrimSpace(sc.Text()), "\ufeff")
			if r == "" {
				continue
			}
			if primo {
				primo = false
				pronto <- r
				continue
			}
			select {
			case risp <- r:
			default:
			}
		}
		if primo {
			pronto <- "ERR avvio PowerShell si è chiuso subito"
		}
		_ = cmd.Wait()
		job.close()
		togliScript(path)
		dka.mu.Lock()
		if dka.risp == risp { // solo se sono ancora io: non spengo un lettore nuovo già partito
			dka.vivo = false
		}
		dka.mu.Unlock()
		close(risp)
	}()
	select {
	case r := <-pronto:
		if r != "PRONTO" {
			_ = cmd.Process.Kill()
			dka.mu.Lock()
			dka.falliti++
			dka.ultimoFallito = time.Now()
			dka.errore = strings.TrimPrefix(r, "ERR avvio ")
			dka.mu.Unlock()
			scriviAvvio("Tasso Dock, audio: " + r)
			return fmt.Errorf("audio non disponibile")
		}
	case <-time.After(25 * time.Second):
		_ = cmd.Process.Kill()
		dka.mu.Lock()
		dka.falliti++
		dka.ultimoFallito = time.Now()
		dka.errore = "troppo lento"
		dka.mu.Unlock()
		return fmt.Errorf("audio non disponibile")
	}
	dka.mu.Lock()
	dka.in, dka.risp, dka.vivo, dka.usato, dka.proc = in, risp, true, time.Now(), cmd.Process
	dka.falliti, dka.errore = 0, "" // partito: gli intoppi di prima non contano più
	dka.mu.Unlock()
	// si chiude da solo dopo 3 minuti senza comandi (l'isola chiusa non lo usa)
	go func() {
		defer guard("dock:audio-fine")
		for {
			time.Sleep(30 * time.Second)
			dka.mu.Lock()
			vivo, fermo := dka.vivo, time.Since(dka.usato) > 3*time.Minute
			if vivo && fermo {
				_ = dka.in.Close()
				dka.vivo = false
			}
			dka.mu.Unlock()
			if !vivo || fermo {
				return
			}
		}
	}()
	return nil
}

type dkSessione struct {
	Pid  uint32  `json:"pid"`
	Nome string  `json:"nome"`
	Vol  float64 `json:"vol"`
	Muto bool    `json:"muto"`
}

// dockVolumi: i programmi che hanno l'audio aperto, con il loro volume (0–1).
func dockVolumi() ([]map[string]interface{}, error) {
	r, err := audioChiedi("LISTA", 8*time.Second)
	if err != nil {
		return nil, err
	}
	var l []dkSessione
	if json.Unmarshal([]byte(strings.TrimPrefix(r, "VOL ")), &l) != nil {
		return nil, fmt.Errorf("risposta strana")
	}
	gioco := gamePid.Load()
	// lo stesso programma con più sessioni (Chrome, Discord): una riga sola
	visti := map[string]int{}
	out := []map[string]interface{}{} // nessun programma con l'audio = lista vuota, non un errore
	for _, s := range l {
		k := strings.ToLower(s.Nome)
		if i, ok := visti[k]; ok {
			pids := out[i]["pids"].([]uint32)
			doppio := false
			for _, p := range pids {
				doppio = doppio || p == s.Pid // la stessa app su due uscite (casse e cuffie)
			}
			if !doppio {
				out[i]["pids"] = append(pids, s.Pid)
			}
			if gioco != 0 && uint32(gioco) == s.Pid {
				out[i]["gioco"] = true
			}
			continue
		}
		visti[k] = len(out)
		out = append(out, map[string]interface{}{
			"nome": nomeBello(s.Nome), "vol": s.Vol, "muto": s.Muto, "pids": []uint32{s.Pid},
			"gioco": gioco != 0 && uint32(gioco) == s.Pid, "exe": k,
		})
	}
	return out, nil
}

var nomiBelli = map[string]string{
	"spotify": "Spotify", "discord": "Discord", "chrome": "Chrome", "msedge": "Edge", "firefox": "Firefox",
	"teams": "Teams", "ms-teams": "Teams", "zoom": "Zoom", "steamwebhelper": "Steam", "vlc": "VLC",
	"whatsapp": "WhatsApp", "telegram": "Telegram", "opera": "Opera", "brave": "Brave",
}

func nomeBello(n string) string {
	if b, ok := nomiBelli[strings.ToLower(n)]; ok {
		return b
	}
	return n
}

// dockVolume: cambia il volume di un programma (tutte le sue sessioni). js = {"pids":[...],"vol":0.5}
func dockVolume(js string) string {
	var a struct {
		Pids []uint32 `json:"pids"`
		Vol  float64  `json:"vol"`
	}
	if json.Unmarshal([]byte(js), &a) != nil || len(a.Pids) == 0 || len(a.Pids) > 20 {
		return "no"
	}
	if a.Vol < 0 {
		a.Vol = 0
	}
	if a.Vol > 1 {
		a.Vol = 1
	}
	fatto := false
	for _, p := range a.Pids {
		r, err := audioChiedi(fmt.Sprintf("SET %d %.3f", p, a.Vol), 5*time.Second)
		if err != nil {
			scriviAvvio("Tasso Dock, volume: " + err.Error())
			return "Windows non ha cambiato il volume."
		}
		if strings.EqualFold(strings.TrimSpace(strings.TrimPrefix(r, "SET ")), "True") {
			fatto = true
		}
	}
	if !fatto {
		return "Questo programma non ha più l'audio aperto."
	}
	return "ok"
}

// dockMicrofono: "stato" (true = muto) o "muto"/"attivo".
func dockMicrofono(arg string) (bool, error) {
	cmd := "MIC"
	switch arg {
	case "muto":
		cmd = "MICMUTO 1"
	case "attivo":
		cmd = "MICMUTO 0"
	}
	r, err := audioChiedi(cmd, 6*time.Second)
	if err != nil {
		return false, err
	}
	return strings.EqualFold(strings.TrimSpace(strings.TrimPrefix(r, "MIC ")), "True"), nil
}

// ------------------------------------------------------------------ uscita audio (cuffie o casse)

type dkUscita struct {
	ID   string `json:"id"`
	Nome string `json:"nome"`
	Pred bool   `json:"pred"`
}

// idUscita: com'è fatto l'indirizzo di un'uscita di Windows ({0.0.0.00000000}.{guid}): niente altro
// arriva al PowerShell
var idUscita = regexp.MustCompile(`^\{[0-9.]{1,32}\}\.\{[0-9A-Fa-f-]{36}\}$`)

// dockUscite: le uscite audio accese, con quella di adesso.
func dockUscite() ([]dkUscita, error) {
	r, err := audioChiedi("USCITE", 8*time.Second)
	if err != nil {
		return nil, err
	}
	var l []dkUscita
	if !strings.HasPrefix(r, "USC ") || json.Unmarshal([]byte(strings.TrimPrefix(r, "USC ")), &l) != nil {
		return nil, fmt.Errorf("risposta strana")
	}
	out := []dkUscita{}
	for _, u := range l {
		if !idUscita.MatchString(u.ID) {
			continue
		}
		if strings.TrimSpace(u.Nome) == "" {
			u.Nome = "Uscita audio"
		}
		out = append(out, u)
	}
	return out, nil
}

// dockScegliUscita: rende predefinita l'uscita scelta (come nelle Impostazioni audio di Windows).
func dockScegliUscita(id string) string {
	if !idUscita.MatchString(id) {
		return "no"
	}
	r, err := audioChiedi("USCITA "+id, 6*time.Second)
	if err != nil {
		scriviAvvio("Tasso Dock, uscita audio: " + err.Error())
		return "Windows non ha cambiato l'uscita audio."
	}
	if !strings.EqualFold(strings.TrimSpace(strings.TrimPrefix(r, "USCOK ")), "True") {
		return "Windows non ha cambiato l'uscita audio."
	}
	return "ok"
}
