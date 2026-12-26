package main

// Modalità Ufficio (2.6): i 50 problemi più comuni dei PC da lavoro, ognuno con un pulsante in
// Risolvi problemi. Solo azioni sicure: niente documenti cancellati (al massimo spostati in una
// cartella di recupero), impostazioni del registro salvate prima di cambiarle, programmi di
// Office mai chiusi se sono aperti (potresti perdere il lavoro). Dove una cosa non si può fare
// in automatico Tasso controlla, lo dice chiaro e spiega cosa fare.

import "time"

// ofHelpers: funzioni in comune agli script dell'ufficio (si aggiungono a psPrelude).
const ofHelpers = `
# Tasso con i permessi da amministratore? Senza, i servizi di Windows non si possono riavviare
# (Restart-Service fallisce senza dire niente): i passi lo dicono invece di scrivere "Fatto".
$TassoAdmin = $false
try { $TassoAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator) } catch {}
$OfficeProcs = 'WINWORD','EXCEL','POWERPNT','OUTLOOK','MSACCESS','ONENOTE','MSPUB','VISIO','WINPROJ'
$OfficeNames = @{ WINWORD = 'Word'; EXCEL = 'Excel'; POWERPNT = 'PowerPoint'; OUTLOOK = 'Outlook'; MSACCESS = 'Access'; ONENOTE = 'OneNote'; MSPUB = 'Publisher'; VISIO = 'Visio'; WINPROJ = 'Project' }
function Get-OpenOffice([string[]]$names = $OfficeProcs) {
  return @(Get-MyProcess $names | ForEach-Object { $n = $OfficeNames[$_.ProcessName.ToUpper()]; if ($n) { $n } else { $_.ProcessName } } | Select-Object -Unique)
}
function Stop-IfOfficeOpen([string[]]$names = $OfficeProcs) {
  # Mai chiudere Office al posto tuo: potresti perdere un documento non salvato.
  $o = Get-OpenOffice $names
  if ($o.Count) { Say ('Prima salva il lavoro e chiudi: ' + ($o -join ', ') + '. Poi premi di nuovo Risolvi. (Tasso non lo chiude da solo per non farti perdere niente.)'); return $true }
  return $false
}
function Open-User([string]$target) {
  # Esplora file gira senza permessi di amministratore: quello che apre parte come utente normale.
  Start-Process -FilePath (Join-Path $env:SystemRoot 'explorer.exe') -ArgumentList ('"' + $target + '"')
}
function Start-AsUser([string]$exe, [string]$arg) {
  # Programma con argomenti come utente normale: passo da un collegamento temporaneo aperto da Esplora file.
  # Il collegamento sta nella cartella di Tasso in Programmi (scrivono solo gli amministratori): in
  # AppData un altro programma potrebbe sostituire la cartella e farmi cancellare un file di Windows.
  if (-not $exe -or -not (Test-Path -LiteralPath $exe)) { return $false }
  if (-not $arg) { Open-User $exe; return $true }
  $d = [string]$TassoTmp
  if (-not $d -or -not $TassoCartella -or -not (In-Dir $d $TassoCartella) -or -not [IO.Directory]::Exists($d)) { return $false }
  Get-ChildItem -LiteralPath $d -Filter 'apri-*.lnk' -File -ErrorAction SilentlyContinue | Where-Object { $_.LastWriteTime -lt (Get-Date).AddMinutes(-2) } | Remove-Item -Force -ErrorAction SilentlyContinue
  $lnk = Join-Path $d ('apri-' + [guid]::NewGuid().ToString('N') + '.lnk')
  try { $sh = New-Object -ComObject WScript.Shell; $l = $sh.CreateShortcut($lnk); $l.TargetPath = $exe; $l.Arguments = $arg; $l.WorkingDirectory = (Split-Path $exe -Parent); $l.Save() } catch { return $false }
  Open-User $lnk
  Start-Sleep -Seconds 15
  Remove-Item -LiteralPath $lnk -Force -ErrorAction SilentlyContinue
  return $true
}
function Get-AppPath([string]$exe) {
  foreach ($r in @('HKCU:\Software\Microsoft\Windows\CurrentVersion\App Paths\', 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\', 'HKLM:\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\App Paths\')) {
    try { $v = ([string](Get-ItemProperty -LiteralPath ($r + $exe) -ErrorAction Stop).'(default)').Trim('"'); if ($v -and (Test-Path -LiteralPath $v)) { return $v } } catch {}
  }
  return ''
}
function Get-C2R {
  foreach ($p in @((Join-Path $env:CommonProgramFiles 'microsoft shared\ClickToRun'), (Join-Path ${env:CommonProgramFiles(x86)} 'microsoft shared\ClickToRun'))) {
    if ($p -and (Test-Path -LiteralPath (Join-Path $p 'OfficeClickToRun.exe'))) { return $p }
  }
  return ''
}
function Get-C2RConf([string]$name) {
  try { return [string](Get-ItemProperty -LiteralPath 'HKLM:\SOFTWARE\Microsoft\Office\ClickToRun\Configuration' -Name $name -ErrorAction Stop).$name } catch { return '' }
}
function Wait-Cmdline([string]$like, [int]$maxMin) {
  # Aspetta che finisca il programma che ha quel pezzo nella riga di comando (Office lavora in sottofondo).
  $end = (Get-Date).AddMinutes($maxMin); $seen = $false; $last = Get-Date
  while ((Get-Date) -lt $end) {
    $p = @(Get-CimInstance Win32_Process -Filter "Name='OfficeClickToRun.exe' OR Name='OfficeC2RClient.exe'" -ErrorAction SilentlyContinue | Where-Object { [string]$_.CommandLine -like $like })
    if ($p.Count) { $seen = $true } elseif ($seen -or ((Get-Date) - $last).TotalSeconds -gt 40) { break }
    if (((Get-Date) - $last).TotalMinutes -ge 2) { Say 'Office ci sta ancora lavorando, aspetta...'; $last = Get-Date }
    Start-Sleep -Seconds 5
  }
  return $seen
}
function Backup-Reg([string]$key, [string]$name) {
  # Copia di sicurezza di una chiave del registro: con doppio clic sul file torna com'era.
  # reg.exe la scrive nella cartella temporanea di Tasso (Programmi); in backup-registro la mette Tasso
  # (Save-TassoCopy), senza seguire giunzioni.
  $s = New-TassoTmp '.reg'
  if (-not $s) { return '' }
  $f = ''
  $c = Run-Hidden 'reg.exe' ('export "' + $key + '" "' + $s + '" /y')
  if ($c -eq 0 -and (Test-Path -LiteralPath $s)) { $f = Save-TassoCopy $s ($name + '_' + (Get-Date -Format 'yyyyMMdd_HHmmss') + '.reg') }
  Remove-Item -LiteralPath $s -Force -ErrorAction SilentlyContinue
  return $f
}
function Save-ServiceStart([string]$svc, [string]$name) {
  # F10-4: prima di riaccendere un servizio spento salvo com'era (Start e DelayedAutostart) in un file .reg:
  # con un doppio clic torna spento. '' se non riesco a salvarlo: allora non lo cambio.
  $k = 'HKLM:\SYSTEM\CurrentControlSet\Services\' + $svc
  $st = $null; $de = $null
  try { $st = [int](Get-ItemProperty -LiteralPath $k -Name Start -ErrorAction Stop).Start } catch { return '' }
  try { $de = [int](Get-ItemProperty -LiteralPath $k -Name DelayedAutostart -ErrorAction Stop).DelayedAutostart } catch {}
  $lines = @('Windows Registry Editor Version 5.00', '', ('[HKEY_LOCAL_MACHINE\SYSTEM\CurrentControlSet\Services\' + $svc + ']'), ('"Start"=dword:' + ('{0:x8}' -f $st)))
  if ($null -ne $de) { $lines += ('"DelayedAutostart"=dword:' + ('{0:x8}' -f $de)) } else { $lines += '"DelayedAutostart"=-' }
  $s = New-TassoTmp '.reg'
  if (-not $s) { return '' }
  $f = ''
  try { [IO.File]::WriteAllLines($s, [string[]]($lines + @('')), [Text.Encoding]::Unicode); $f = Save-TassoCopy $s ($name + '_' + (Get-Date -Format 'yyyyMMdd_HHmmss') + '.reg') } catch {}
  Remove-Item -LiteralPath $s -Force -ErrorAction SilentlyContinue
  return $f
}
function Restart-BadDevices([string]$cls) {
  $n = 0
  foreach ($d in @(Get-CimInstance Win32_PnPEntity -ErrorAction SilentlyContinue | Where-Object { $_.PNPClass -match $cls -and $_.ConfigManagerErrorCode -ne 0 -and $_.ConfigManagerErrorCode -ne 22 -and $_.ConfigManagerErrorCode -ne 45 -and -not ($_.ConfigManagerErrorCode -eq 24 -and $_.Present -eq $false) })) {
    $id = [string]$d.PNPDeviceID
    if ($id -match '^[A-Za-z0-9\\&_.{}#\- ]{3,300}$') {
      # senza permessi pnputil /restart-device non riesce (e non lo dice): niente "Riavvio" falso
      if (-not $TassoAdmin) { Say ('Windows segnala un problema con ' + $d.Name + ': riavviarlo lo può fare solo un amministratore.'); continue }
      Say ('Riavvio: ' + $d.Name); [void](Run-Hidden 'pnputil.exe' ('/restart-device "' + $id + '"')); $n++
    }
  }
  return $n
}
function Restart-ServiceLimited([string[]]$names, [int]$sec = 30) {
  # 3.3.3: come Restart-Service -Force, ma aspetta al massimo $sec secondi per ogni passo (Restart-Service
  # resta appeso per sempre su un servizio bloccato). Prima ferma i servizi che dipendono da lui, poi lo
  # riaccende e riaccende anche quelli. $true = tutti di nuovo accesi.
  $ok = $true
  foreach ($n in $names) {
    $s = Get-Service -Name $n -ErrorAction SilentlyContinue
    if (-not $s) { continue }
    $dep = @()
    try { $dep = @($s.DependentServices | Where-Object { [string]$_.Status -ne 'Stopped' } | ForEach-Object { $_.Name }) } catch {}
    if (Stop-ServiceLimited (@($dep) + @($n)) $sec) {
      try { $s.Refresh(); if ([string]$s.Status -ne 'Running') { $s.Start() }; $s.WaitForStatus('Running', [TimeSpan]::FromSeconds($sec)) } catch { $ok = $false }
    } else { $ok = $false }
    if ($dep.Count) { [array]::Reverse($dep); Start-ServiceQuick $dep $sec }
  }
  return $ok
}
function Test-Tcp([string]$h, [int]$port, [int]$ms = 2000) {
  try { $c = New-Object System.Net.Sockets.TcpClient; $a = $c.BeginConnect($h, $port, $null, $null); $ok = $a.AsyncWaitHandle.WaitOne($ms) -and $c.Connected; $c.Close(); return $ok } catch { return $false }
}
function Read-ConnectTest($r) {
  # Stato e testo della pagina di prova di Windows, senza seguire i rimandi (AllowAutoRedirect spento).
  $resp = $r.GetResponse()
  try {
    $st = [int]$resp.StatusCode; $t = ''
    if ($st -eq 200) { $sr = New-Object IO.StreamReader($resp.GetResponseStream()); try { $t = ([string]$sr.ReadToEnd()).Trim() } finally { $sr.Close() } }
    return @($st, $t)
  } finally { $resp.Close() }
}
function Test-Portale {
  # Wi-Fi con pagina di accesso (hotel, treno, aeroporto): la pagina di prova di Windows, chiesta
  # diretta e senza seguire i rimandi, risponde con un rimando (3xx) o con un altro testo.
  # Errore o 403 (proxy o blocco dell'ufficio) NON è un portale.
  try {
    $r = [Net.WebRequest]::Create('http://www.msftconnecttest.com/connecttest.txt'); $r.Proxy = $null; $r.AllowAutoRedirect = $false; $r.Timeout = 5000; $r.ReadWriteTimeout = 5000
    $x = Read-ConnectTest $r
    if ($x[0] -ge 300 -and $x[0] -lt 400) { return $true }
    return ($x[0] -eq 200 -and $x[1] -ne 'Microsoft Connect Test')
  } catch { return $false }
}
function Test-Internet {
  # Prima diretto; poi con il proxy di Windows (nelle reti d'ufficio spesso si esce solo da lì).
  # Molte pagine di accesso del Wi-Fi accettano la 443 prima dell'accesso: allora non è "internet va".
  if (Test-Tcp 'www.microsoft.com' 443) { return -not (Test-Portale) }
  # Vale solo la pagina vera: 200 con il testo "Microsoft Connect Test" (il rimando di un portale non si segue).
  try { $r = [Net.WebRequest]::Create('http://www.msftconnecttest.com/connecttest.txt'); $r.Proxy = [Net.WebRequest]::GetSystemWebProxy(); $r.Proxy.Credentials = [Net.CredentialCache]::DefaultCredentials; $r.AllowAutoRedirect = $false; $r.Timeout = 6000; $r.ReadWriteTimeout = 6000; $x = Read-ConnectTest $r; return ($x[0] -eq 200 -and $x[1] -eq 'Microsoft Connect Test') } catch { return $false }
}
function Restart-Explorer {
  # Windows fa ripartire da solo Esplora file (barra, desktop) come utente normale.
  Get-MyProcess explorer | Stop-Process -Force -ErrorAction SilentlyContinue
  Start-Sleep -Seconds 5
  if (-not (Get-MyProcess explorer).Count) { Start-Process -FilePath (Join-Path $env:SystemRoot 'explorer.exe') }
}
function Get-Privacy([string]$what) {
  $b = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\' + $what
  $m = 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\' + $what
  $r = @{ all = ''; desk = ''; pc = '' }
  try { $r.all = [string](Get-ItemProperty -LiteralPath $b -Name Value -ErrorAction Stop).Value } catch {}
  try { $r.desk = [string](Get-ItemProperty -LiteralPath ($b + '\NonPackaged') -Name Value -ErrorAction Stop).Value } catch {}
  try { $r.pc = [string](Get-ItemProperty -LiteralPath $m -Name Value -ErrorAction Stop).Value } catch {}
  return $r
}
function Use-Audio {
  # Volume e "muto" di casse e microfono predefiniti (API audio di Windows).
  if ('TassoAudio' -as [type]) { return $true }
  try {
    Add-Type -ErrorAction Stop -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
[Guid("5CDF2C82-841E-4546-9722-0CF74078229A"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
interface IAudioEndpointVolume {
  int f(); int g(); int h(); int i();
  int SetMasterVolumeLevelScalar(float fLevel, Guid pguidEventContext);
  int j();
  int GetMasterVolumeLevelScalar(out float pfLevel);
  int k(); int l(); int m(); int n();
  int SetMute([MarshalAs(UnmanagedType.Bool)] bool bMute, Guid pguidEventContext);
  int GetMute([MarshalAs(UnmanagedType.Bool)] out bool pbMute);
}
[Guid("D666063F-1587-4E43-81F1-B948E807363F"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
interface IMMDevice { int Activate(ref Guid id, int clsCtx, int activationParams, out IAudioEndpointVolume aev); }
[Guid("A95664D2-9614-4F35-A746-DE8DB63617E6"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
interface IMMDeviceEnumerator { int f(); int GetDefaultAudioEndpoint(int dataFlow, int role, out IMMDevice endpoint); }
[ComImport, Guid("BCDE0395-E52F-467C-8E3D-C4579291692E")] class MMDeviceEnumeratorComObject { }
public static class TassoAudio {
  static IAudioEndpointVolume Vol(int flow, int role) {
    IMMDeviceEnumerator e = new MMDeviceEnumeratorComObject() as IMMDeviceEnumerator;
    IMMDevice dev = null;
    Marshal.ThrowExceptionForHR(e.GetDefaultAudioEndpoint(flow, role, out dev));
    IAudioEndpointVolume v = null;
    Guid id = typeof(IAudioEndpointVolume).GUID;
    Marshal.ThrowExceptionForHR(dev.Activate(ref id, 23, 0, out v));
    return v;
  }
  // flow: 0 casse, 1 microfono. role: 0 normale, 2 chiamate. Risposta: "muto|volume%" oppure "" se non c'è.
  public static string State(int flow, int role) {
    try { IAudioEndpointVolume v = Vol(flow, role); float l; bool m; v.GetMasterVolumeLevelScalar(out l); v.GetMute(out m); return (m ? "1" : "0") + "|" + ((int)Math.Round(l * 100)).ToString(); } catch { return ""; }
  }
  public static bool Fix(int flow, int role, float min, float set) {
    try { IAudioEndpointVolume v = Vol(flow, role); v.SetMute(false, Guid.Empty); float l; v.GetMasterVolumeLevelScalar(out l); if (l < min) v.SetMasterVolumeLevelScalar(set, Guid.Empty); return true; } catch { return false; }
  }
}
'@
    return $true
  } catch { return $false }
}
function Use-Display {
  if ('TassoDisplay' -as [type]) { return $true }
  try {
    Add-Type -ErrorAction Stop -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
public static class TassoDisplay {
  [StructLayout(LayoutKind.Sequential, CharSet = CharSet.Unicode)]
  public struct DEVMODE {
    [MarshalAs(UnmanagedType.ByValTStr, SizeConst = 32)] public string dmDeviceName;
    public short dmSpecVersion; public short dmDriverVersion; public short dmSize; public short dmDriverExtra; public int dmFields;
    public int dmPositionX; public int dmPositionY; public int dmDisplayOrientation; public int dmDisplayFixedOutput;
    public short dmColor; public short dmDuplex; public short dmYResolution; public short dmTTOption; public short dmCollate;
    [MarshalAs(UnmanagedType.ByValTStr, SizeConst = 32)] public string dmFormName;
    public short dmLogPixels; public int dmBitsPerPel; public int dmPelsWidth; public int dmPelsHeight; public int dmDisplayFlags; public int dmDisplayFrequency;
    public int dmICMMethod; public int dmICMIntent; public int dmMediaType; public int dmDitherType; public int dmReserved1; public int dmReserved2; public int dmPanningWidth; public int dmPanningHeight;
  }
  [StructLayout(LayoutKind.Sequential, CharSet = CharSet.Unicode)]
  public struct DISPLAY_DEVICE {
    public int cb;
    [MarshalAs(UnmanagedType.ByValTStr, SizeConst = 32)] public string DeviceName;
    [MarshalAs(UnmanagedType.ByValTStr, SizeConst = 128)] public string DeviceString;
    public int StateFlags;
    [MarshalAs(UnmanagedType.ByValTStr, SizeConst = 128)] public string DeviceID;
    [MarshalAs(UnmanagedType.ByValTStr, SizeConst = 128)] public string DeviceKey;
  }
  [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern bool EnumDisplayDevices(string dev, uint i, ref DISPLAY_DEVICE dd, uint flags);
  [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern bool EnumDisplaySettings(string dev, int mode, ref DEVMODE dm);
  [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int ChangeDisplaySettingsEx(string dev, ref DEVMODE dm, IntPtr hwnd, uint flags, IntPtr lParam);
  [DllImport("user32.dll")] static extern int SetDisplayConfig(uint np, IntPtr pa, uint nm, IntPtr ma, uint flags);
  // 0x80 = applica; 0x2 = duplica, 0x4 = estendi. Come Win+P.
  public static int Topology(uint t) { return SetDisplayConfig(0, IntPtr.Zero, 0, IntPtr.Zero, 0x80 | t); }
  // Rimette dritti gli schermi girati. Risposta: nomi degli schermi sistemati, separati da ";".
  public static string Straighten() {
    string done = "";
    for (uint i = 0; i < 16; i++) {
      DISPLAY_DEVICE d = new DISPLAY_DEVICE(); d.cb = Marshal.SizeOf(d);
      if (!EnumDisplayDevices(null, i, ref d, 0)) break;
      if ((d.StateFlags & 1) == 0) continue;
      DEVMODE m = new DEVMODE(); m.dmSize = (short)Marshal.SizeOf(m);
      if (!EnumDisplaySettings(d.DeviceName, -1, ref m)) continue;
      if (m.dmDisplayOrientation == 0) continue;
      if (m.dmDisplayOrientation == 1 || m.dmDisplayOrientation == 3) { int w = m.dmPelsWidth; m.dmPelsWidth = m.dmPelsHeight; m.dmPelsHeight = w; }
      m.dmDisplayOrientation = 0;
      m.dmFields = 0x80 | 0x80000 | 0x100000;
      if (ChangeDisplaySettingsEx(d.DeviceName, ref m, IntPtr.Zero, 1, IntPtr.Zero) == 0) done += d.DeviceName + ";";
    }
    return done;
  }
}
'@
    return $true
  } catch { return $false }
}
`

// noinline: senza, Go copia l'helper da 13 KB dentro l'exe a ogni chiamata (124 copie: 2 MB di
// PowerShell ripetuto, che gli antivirus pesano). Così c'è una copia sola, unita mentre gira.
//
//go:noinline
func ofs(s string) string { return ofHelpers + s }

var officeSteps = []Step{
	// ---------- Stampa e scanner ----------
	{ID: "of_print_offline", Name: "La stampante dice \"offline\"", Desc: "Riavvia il servizio di stampa, toglie la spunta \"Usa stampante offline\" e controlla se le stampanti di rete rispondono.", Level: 0, Minutes: 0.4, Timeout: 4 * time.Minute, Script: ofs(`
# F10-4: con lo spooler disattivato (spesso apposta, contro PrintNightmare) le stampanti non si vedono: lo dico.
$sv = Get-Service -Name Spooler -ErrorAction SilentlyContinue
if ($sv -and [string]$sv.StartType -eq 'Disabled') { Say 'Il servizio di stampa è disattivato in Windows (qualcuno l''ha spento apposta): Tasso non lo riaccende. Se non stampi va bene così. Per stampare: Start > scrivi "Servizi" > Spooler di stampa > Tipo di avvio: Automatico > Avvia.'; return }
if (-not $TassoAdmin) { Say 'Il servizio di stampa lo può riavviare solo un amministratore: controllo il resto.' }
else {
  Say 'Riavvio il servizio di stampa di Windows...'
  [void](Restart-ServiceLimited @('Spooler') 45)  # 3.3.3: con un tempo massimo (Restart-Service può restare appeso)
  Start-Sleep -Seconds 2
}
$sv = Get-Service -Name Spooler -ErrorAction SilentlyContinue
if (-not $sv -or [string]$sv.Status -ne 'Running') { Say 'Il servizio di stampa non è ripartito. Riavvia il PC e riprova; se non parte ancora, apri Start > scrivi "Servizi" > Spooler di stampa e guarda l''errore.'; [Console]::Out.WriteLine('FAILED'); return }
$pr = @(Get-CimInstance Win32_Printer -ErrorAction SilentlyContinue | Where-Object { $_.Name -notmatch 'PDF|XPS|OneNote|Fax' })
if (-not $pr.Count) { Say 'Non trovo nessuna stampante installata: ti apro le impostazioni per aggiungerla (Aggiungi dispositivo).'; Open-User 'ms-settings:printers'; return }
foreach ($p in $pr) {
  if ($p.WorkOffline) {
    try { Set-CimInstance -InputObject $p -Property @{ WorkOffline = $false } -ErrorAction Stop; Say ($p.Name + ': tolta la spunta "Usa stampante offline".') }
    catch { Say ($p.Name + ': è messa offline a mano. Togli la spunta da Impostazioni > Stampanti > ' + $p.Name + ' > Apri coda di stampa > menu Stampante.') }
  }
}
$nok = @()
foreach ($p in @(Get-Printer -ErrorAction SilentlyContinue | Where-Object { $_.Name -notmatch 'PDF|XPS|OneNote|Fax' })) {
  $port = Get-PrinterPort -Name $p.PortName -ErrorAction SilentlyContinue
  $h = [string]$port.PrinterHostAddress
  if (-not $h -and [string]$p.PortName -match '^(IP_)?(\d{1,3}(\.\d{1,3}){3})$') { $h = $Matches[2] }
  if ($h) {
    $ok = (Test-Tcp $h 9100) -or (Test-Tcp $h 631) -or (Test-Tcp $h 80)
    if ($ok) { Say ($p.Name + ' (' + $h + '): risponde in rete.') }
    else { $nok += $p.Name; Say ($p.Name + ' (' + $h + '): NON risponde. Controlla che sia accesa e collegata alla stessa rete (stesso Wi-Fi o cavo dell''ufficio). Spegnila 30 secondi e riaccendila.') }
  } elseif ([string]$p.PortName -match '^WSD') { Say ($p.Name + ': collegata in rete in modo automatico (WSD). Se resta offline spesso, reinstallala con il suo indirizzo IP (lo trovi nel menu della stampante): Aggiungi dispositivo > "La stampante desiderata non è nell''elenco".')
  } elseif ([string]$p.PortName -match '^USB') { Say ($p.Name + ': collegata con il cavo USB. Controlla che il cavo sia attaccato e la stampante accesa.') }
}
if ($nok.Count) { Say ('La stampante ' + ($nok -join ', ') + ' non risponde in rete: finché non torna raggiungibile non può stampare.') }
else { Say 'Fatto. Riprova a stampare. Se resta offline, spegni e riaccendi la stampante e poi premi di nuovo Risolvi.' }
`)},
	{ID: "of_print_default", Profilo: true, Name: "Stampa sempre sulla stampante sbagliata", Desc: "Spegne \"Lascia che Windows gestisca la stampante predefinita\" (che la cambia da solo) e ti fa scegliere quella giusta una volta per tutte.", Level: 0, Minutes: 0.2, Timeout: 2 * time.Minute, Script: ofs2(`
# V1 (3.3.3): prima di cambiare salvo in un file .reg com'erano la scelta "Lascia che Windows gestisca la
# stampante predefinita" e la stampante predefinita (valore Device): doppio clic e tornano così.
$k = 'HKCU\Software\Microsoft\Windows NT\CurrentVersion\Windows'
$v = Get-RegValue $k 'LegacyDefaultPrinterMode'
$all = @(Get-CimInstance Win32_Printer -ErrorAction SilentlyContinue)
$real = @($all | Where-Object { $_.Name -notmatch 'PDF|XPS|OneNote|Fax' })
$def0 = @($all | Where-Object { $_.Default })[0]
$cambiaDef = $real.Count -eq 1 -and (-not $def0 -or $def0.Name -ne $real[0].Name)
$u = ''; $cambiato = $false
if ($v -ne 1 -or $cambiaDef) {
  $u = Save-Undo $k @('LegacyDefaultPrinterMode', 'Device') 'stampante-predefinita'
  if (-not $u) { Say 'Non sono riuscito a fare la copia di sicurezza, quindi non cambio niente. Ti apro le impostazioni delle stampanti.'; Open-User 'ms-settings:printers'; return }
}
if ($v -ne 1) {
  if (Set-RegValue $k 'LegacyDefaultPrinterMode' 1 'DWord') { $cambiato = $true; Say 'Spento "Lascia che Windows gestisca la stampante predefinita": da ora Windows non la cambia più da solo.' }
  else { Say 'Windows non mi lascia cambiare questa voce.' }
}
else { Say 'Windows già non cambiava da solo la stampante predefinita.' }
if ($cambiaDef) {
  $r = Invoke-CimMethod -InputObject $real[0] -MethodName SetDefaultPrinter -ErrorAction SilentlyContinue
  if ($r -and $r.ReturnValue -eq 0) {
    $cambiato = $true
    Say ('Hai una sola stampante vera: l''ho messa come predefinita (' + $real[0].Name + ').')
    if ($def0) { Say ('Prima la stampante predefinita era: ' + $def0.Name) }
  }
} elseif ($real.Count -gt 1) {
  Say ('Stampanti trovate: ' + (($real | ForEach-Object { $_.Name }) -join ', ') + '.')
  Say 'Ti apro le impostazioni: clicca la stampante giusta e poi "Imposta come predefinita". Resterà quella.'
  Open-User 'ms-settings:printers'
}
$def = @(Get-CimInstance Win32_Printer -ErrorAction SilentlyContinue | Where-Object { $_.Default })[0]
if ($def) { Say ('Ora la stampante predefinita è: ' + $def.Name) }
# H04 (3.3.3): il file "per tornare" resta solo se Windows ha cambiato davvero qualcosa
if ($cambiato) { Say-Undo $u } elseif ($u) { Remove-Safe $u }
`)},
	{ID: "of_print_pdf", Name: "Manca \"Stampa su PDF\"", Desc: "Rimette la stampante \"Microsoft Print to PDF\", quella che salva qualsiasi documento come PDF.", Level: 0, Minutes: 1, Timeout: 10 * time.Minute, Script: ofs(`
$fn = 'Printing-PrintToPDFServices-Features'
$has = { @(Get-Printer -ErrorAction SilentlyContinue | Where-Object { $_.Name -eq 'Microsoft Print to PDF' -or $_.DriverName -eq 'Microsoft Print To PDF' }).Count -gt 0 }
if (& $has) { Say '"Microsoft Print to PDF" c''è già: quando stampi sceglila nell''elenco delle stampanti.'; return }
# 3.3.3: rimettere una funzione di Windows (e la stampante) vuole i permessi: senza, niente "riavvia e riprova" falso
if (-not $TassoAdmin) { Say '"Stampa su PDF" la può rimettere solo un amministratore: chiedi all''assistenza (IT).'; [Console]::Out.WriteLine('SKIPPED'); return }
Say 'Rimetto la funzione di Windows "Stampa su PDF"...'
$f = Get-WindowsOptionalFeature -Online -FeatureName $fn -ErrorAction SilentlyContinue
if ($f -and [string]$f.State -eq 'Enabled') { Disable-WindowsOptionalFeature -Online -FeatureName $fn -NoRestart -ErrorAction SilentlyContinue | Out-Null }
Enable-WindowsOptionalFeature -Online -FeatureName $fn -NoRestart -All -ErrorAction SilentlyContinue | Out-Null
Start-Sleep -Seconds 2
if (-not (& $has)) { try { Add-Printer -Name 'Microsoft Print to PDF' -DriverName 'Microsoft Print To PDF' -PortName 'PORTPROMPT:' -ErrorAction Stop } catch {} }
if (& $has) { Say 'Fatto: "Microsoft Print to PDF" è tornata. Quando stampi scegli lei e salva il file.' }
else { Say 'Windows non me l''ha lasciata rimettere ora: riavvia il PC e premi di nuovo Risolvi.'; [Console]::Out.WriteLine('REBOOT'); [Console]::Out.WriteLine('FAILED') }  # G6-3
`)},
	{ID: "of_print_find", Name: "Non trovo la stampante (o i PC) in rete", Desc: "Accende i servizi di Windows che cercano stampanti e PC nella rete dell'ufficio. Se la rete è \"Pubblica\" ti spiega perché sono nascosti.", Level: 0, Minutes: 0.4, Timeout: 4 * time.Minute, Script: ofs(undoCmdPS + `
if ($TassoAdmin) { Say 'Accendo i servizi che cercano stampanti e computer in rete...' }
else { Say 'I servizi che cercano stampanti e computer in rete li può accendere solo un amministratore: controllo il resto.' }
foreach ($s in @('Dnscache', 'FDResPub', 'fdPHost', 'SSDPSRV', 'upnphost', 'LanmanWorkstation')) {
  $sv = Get-Service -Name $s -ErrorAction SilentlyContinue
  if ($sv -and $sv.StartType -ne 'Disabled' -and $sv.Status -ne 'Running') { Start-Service -Name $s -ErrorAction SilentlyContinue }
  if ($sv -and $sv.StartType -eq 'Disabled') { Say ('Il servizio ' + $sv.DisplayName + ' è disattivato: se il PC è dell''azienda l''ha deciso l''assistenza (IT), chiedi a loro.') }
}
$np = @(Get-NetConnectionProfile -ErrorAction SilentlyContinue)
foreach ($n in $np) {
  $cat = [string]$n.NetworkCategory
  if ($cat -eq 'DomainAuthenticated') { Say ('Rete "' + $n.Name + '": è la rete dell''azienda, la gestisce l''assistenza (IT). Se non vedi la stampante chiedi a loro il nome da aggiungere.') }
  elseif ($cat -eq 'Public') { Say ('Rete "' + $n.Name + '": è segnata come PUBBLICA, così Windows nasconde stampanti e PC per sicurezza. Se è la rete del tuo ufficio o di casa, mettila su "Privata": Impostazioni > Rete e Internet > Proprietà della rete.') }
  else {
    # F10-13: "accesa" solo se era spenta, e con come rispegnerla.
    $off = @(Get-NetFirewallRule -Group '@FirewallAPI.dll,-32752' -ErrorAction SilentlyContinue | Where-Object { [string]$_.Profile -match 'Private' -and [string]$_.Enabled -ne 'True' })
    if ($off.Count -and -not $TassoAdmin) { Say ('Rete "' + $n.Name + '" (privata): la "Individuazione rete" è spenta e la può accendere solo un amministratore.'); continue }
    if ($off.Count) {
      # V1 (3.3.3): prima di accenderle salvo quali regole erano spente (doppio clic e si rispengono
      # solo quelle). Senza il file non cambio niente.
      $ids = @($off | ForEach-Object { [string]$_.Name } | Where-Object { $_ -and $_ -notmatch '["%]' })
      $u = ''
      if ($ids.Count -eq $off.Count) { $u = New-UndoCmd @('powershell.exe -NoProfile -Command "Disable-NetFirewallRule -Name ' + (($ids | ForEach-Object { '''' + ($_ -replace "(['‘’‚‛])", '$1$1') + '''' }) -join ',') + '"') 'individuazione-rete' 'Individuazione rete rimessa come prima.' }
      if (-not $u) { Say ('Rete "' + $n.Name + '" (privata): la "Individuazione rete" è spenta. Non sono riuscito a salvare com''era, quindi non la accendo: puoi farlo da Impostazioni > Rete e Internet > Impostazioni di rete avanzate > Impostazioni di condivisione avanzate > Reti private.'); continue }
      $off | Enable-NetFirewallRule -ErrorAction SilentlyContinue
      # rilettura: senza permessi le regole del firewall restano spente
      $still = @(Get-NetFirewallRule -Group '@FirewallAPI.dll,-32752' -ErrorAction SilentlyContinue | Where-Object { [string]$_.Profile -match 'Private' -and [string]$_.Enabled -ne 'True' })
      if ($still.Count) { Say ('Rete "' + $n.Name + '" (privata): la "Individuazione rete" è spenta e la può accendere solo un amministratore.'); continue }
      Say ('Rete "' + $n.Name + '" (privata): accesa la "Individuazione rete", così il PC vede stampanti e computer vicini (se l''ufficio non la blocca).')
      Say-UndoCmd $u
    } else { Say ('Rete "' + $n.Name + '" (privata): la "Individuazione rete" era già accesa.') }
  }
}
Say 'Ora vai su Impostazioni > Stampanti e scanner > "Aggiungi dispositivo" (te lo apro). Se non compare, chiedi l''indirizzo IP della stampante e scegli "La stampante desiderata non è nell''elenco".'
Open-User 'ms-settings:printers'
`)},
	{ID: "of_print_usb", Name: "La stampante USB non si vede", Desc: "Fa ricercare a Windows le stampanti collegate col cavo, riavvia quelle bloccate e il servizio di stampa.", Level: 0, Minutes: 0.4, Timeout: 4 * time.Minute, Script: ofs(`
Say 'Cerco stampanti e porte USB bloccate...'
$n = Restart-BadDevices 'Printer|PrintQueue|USB'
if ($n -eq 0 -and $TassoAdmin) { Say 'Nessuna stampante o porta USB risulta rotta per Windows.' }
Say 'Faccio ricercare a Windows i dispositivi collegati...'
[void](Run-Hidden 'pnputil.exe' '/scan-devices')
$sv = Get-Service -Name Spooler -ErrorAction SilentlyContinue
if ($sv -and [string]$sv.StartType -eq 'Disabled') { Say 'Il servizio di stampa è disattivato in Windows (qualcuno l''ha spento apposta): Tasso non lo riaccende. Se non stampi va bene così. Per stampare: Start > scrivi "Servizi" > Spooler di stampa > Tipo di avvio: Automatico > Avvia.'; return }
if (-not $TassoAdmin) { Say 'Il servizio di stampa lo può riavviare solo un amministratore: controllo il resto.' }
else {
  [void](Restart-ServiceLimited @('Spooler') 45)  # 3.3.3: con un tempo massimo
  Start-Sleep -Seconds 3
}
$sv = Get-Service -Name Spooler -ErrorAction SilentlyContinue
if (-not $sv -or [string]$sv.Status -ne 'Running') { Say 'Il servizio di stampa non è ripartito. Riavvia il PC e riprova; se non parte ancora, apri Start > scrivi "Servizi" > Spooler di stampa e guarda l''errore.'; [Console]::Out.WriteLine('FAILED'); return }
$usb = @(Get-Printer -ErrorAction SilentlyContinue | Where-Object { [string]$_.PortName -match '^USB' })
if ($usb.Count) { Say ('Stampanti col cavo trovate: ' + (($usb | ForEach-Object { $_.Name }) -join ', ') + '.') }
else { Say 'Non vedo stampanti col cavo USB. Prova così: stampante accesa, stacca il cavo, aspetta 10 secondi, attaccalo in un''altra porta (meglio dietro il PC, non in un hub). Windows la installa da solo in un minuto.' }
`)},
	{ID: "of_scan", Name: "Lo scanner non funziona", Desc: "Riavvia il servizio di Windows per scanner e fotocamere, sblocca gli scanner bloccati e ti apre il programma per scansionare.", Level: 0, Minutes: 0.4, Timeout: 4 * time.Minute, Script: ofs(`
if ($TassoAdmin) { Say 'Riavvio il servizio di Windows per scanner (Acquisizione immagini)...' }
else { Say 'Il servizio degli scanner lo può riavviare solo un amministratore: controllo il resto.' }
$sv = Get-Service -Name stisvc -ErrorAction SilentlyContinue
if ($sv -and [string]$sv.StartType -eq 'Disabled' -and -not $TassoAdmin) { Say 'Il servizio degli scanner è spento del tutto: lo può riaccendere solo un amministratore. Chiedi all''assistenza (IT).' }
elseif ($sv -and [string]$sv.StartType -eq 'Disabled') {
  $u = Save-ServiceStart 'stisvc' 'servizio-scanner'
  if (-not $u) { Say 'Il servizio degli scanner è spento del tutto e non sono riuscito a salvare com''era: non lo cambio. Per riaccenderlo: Start > scrivi "Servizi" > Acquisizione immagini di Windows (WIA) > Tipo di avvio: Manuale > Avvia.'; return }
  Set-Service -Name stisvc -StartupType Manual -ErrorAction SilentlyContinue
  # F20-10: lo dico solo se, rileggendo, è cambiato davvero
  if ([string](Get-Service -Name stisvc -ErrorAction SilentlyContinue).StartType -ne 'Disabled') { Say 'Il servizio degli scanner era spento del tutto: l''ho rimesso come lo vuole Windows (manuale).'; Say ('Per tornare come prima: doppio clic su ' + $u + ', poi riavvia il PC.') }
  else { Say 'ATTENZIONE  Il servizio degli scanner è spento del tutto e Windows non mi lascia riaccenderlo (forse lo decide l''ufficio): senza, lo scanner non funziona.' }
}
if ($TassoAdmin) {
  # 3.3.3: con un tempo massimo (Restart-Service può restare appeso); riaccende anche se era fermo
  [void](Restart-ServiceLimited @('stisvc') 30)
  [void](Restart-ServiceLimited @('ShellHWDetection') 30)
}
$n = Restart-BadDevices 'Image|USB'
[void](Run-Hidden 'pnputil.exe' '/scan-devices')
$sc = @(Get-PnpDevice -Class Image -PresentOnly -ErrorAction SilentlyContinue | Where-Object { $_.FriendlyName -notmatch 'Cam[eé]ra|Cámara|Kamera|Webcam' -and $_.FriendlyName -cnotmatch '\bIR\b' })  # G6-12: "IR" solo come parola maiuscola (non "Canon iR-ADV", "Wireless")
if ($sc.Count) { Say ('Scanner trovati: ' + (($sc | ForEach-Object { $_.FriendlyName }) -join ', ') + '.') } else { Say 'Non vedo nessuno scanner: se è una multifunzione in rete, deve essere accesa e sulla stessa rete. Molte multifunzioni scansionano solo con il programma del produttore.' }
$wfs = Join-Path $env:SystemRoot 'System32\WFS.exe'
if (Test-Path -LiteralPath $wfs) { Say 'Ti apro "Fax e scanner di Windows": Nuova analisi > scegli lo scanner.'; Open-User $wfs }
else { Say 'Per scansionare puoi usare l''app gratuita "Scanner di Windows" dal Microsoft Store.' }
`)},

	// ---------- Word, Excel e Office ----------
	{ID: "of_office_repair", Name: "Office si blocca o dà errori", Desc: "Fa la \"riparazione rapida\" ufficiale di Microsoft Office, senza internet. Documenti e impostazioni restano. Office deve essere chiuso.", Level: 0, Minutes: 8, Timeout: 40 * time.Minute, Script: ofs(`
if (Stop-IfOfficeOpen) { return }
$c = Get-C2R
if (-not $c) { Say 'Non trovo Office "a clic" (Microsoft 365, 2016-2024) su questo PC: forse è una versione vecchia o dello Store. Ti apro le app installate: cerca Microsoft Office > Modifica > Ripristina.'; Open-User 'ms-settings:appsfeatures'; return }
$plat = Get-C2RConf 'Platform'; if (-not $plat) { $plat = 'x64' }
$cul = Get-C2RConf 'ClientCulture'; if (-not $cul) { $cul = 'it-it' }
Say 'Faccio la riparazione rapida di Office (5-10 minuti, non serve internet). Non aprire Word, Excel o Outlook finché non ho finito.'
$rc = Run-Hidden (Join-Path $c 'OfficeClickToRun.exe') ('scenario=Repair platform=' + $plat + ' culture=' + $cul + ' RepairType=QuickRepair forceappshutdown=False DisplayLevel=False')
# 3.3.3: Run-Hidden aspetta che finisca: -2 = ci metteva troppo (il servizio di Office continua in
# sottofondo), non "non è partita".
if ($rc -eq -2) { Say 'La riparazione è ancora in corso in sottofondo: aspetta che finisca prima di aprire Office.'; return }
# "Fatto" solo se la riparazione è partita davvero ed è finita (sui PC dell'ufficio l'assistenza può
# bloccarla, e dopo 35 minuti può essere ancora in corso).
# 3.3.3: finita da sola con 0 vale come vista (Wait-Cmdline arriva dopo e non la trova più).
$seen = (Wait-Cmdline '*scenario=Repair*' 35) -or ($rc -eq 0)
if (-not $seen) { Say 'Office non ha fatto partire la riparazione (su un PC dell''ufficio può bloccarla l''assistenza). Prova da Impostazioni > App installate > Microsoft 365 > Modifica > Ripristino rapido.'; [Console]::Out.WriteLine('FAILED'); return }
if (@(Get-CimInstance Win32_Process -Filter "Name='OfficeClickToRun.exe'" -ErrorAction SilentlyContinue | Where-Object { [string]$_.CommandLine -like '*scenario=Repair*' }).Count) { Say 'La riparazione è ancora in corso in sottofondo: aspetta che finisca prima di aprire Office.'; return }
Say 'Fatto: riparazione rapida finita. Riapri il programma che dava problemi.'
Say 'Se si blocca ancora: Impostazioni > App installate > Microsoft 365 > Modifica > "Ripristino online" (serve internet, mezz''ora).'
`)},
	{ID: "of_office_update", Name: "Aggiorna Office", Desc: "Scarica e installa gli aggiornamenti ufficiali di Word, Excel, Outlook e PowerPoint. Molti errori spariscono così.", Level: 0, Minutes: 6, Timeout: 40 * time.Minute, Script: ofs(`
$c = Get-C2R
if (-not $c -or -not (Test-Path -LiteralPath (Join-Path $c 'OfficeC2RClient.exe'))) { Say 'Su questo PC Office non è la versione "a clic": si aggiorna con Windows Update (Opzioni avanzate > "Ricevi aggiornamenti per altri prodotti Microsoft"). Te lo apro.'; Open-User 'ms-settings:windowsupdate-options'; return }
$before = Get-C2RConf 'VersionToReport'
Say ('Versione di Office ora: ' + $before + '. Cerco aggiornamenti...')
$open = Get-OpenOffice
if ($open.Count) { Say ('Sono aperti ' + ($open -join ', ') + ': scarico l''aggiornamento, ma si installa quando li chiudi (non li chiudo io per non farti perdere niente).') }
$t0 = Get-Date
[void](Run-Hidden (Join-Path $c 'OfficeC2RClient.exe') '/update user displaylevel=false forceappshutdown=false')
Say 'Office controlla e scarica in sottofondo: aspetto fino a 30 minuti che finisca...'
$end = (Get-Date).AddMinutes(30); $after = $before; $last = Get-Date
do {
  Start-Sleep -Seconds 15
  $after = Get-C2RConf 'VersionToReport'
  $busy = @(Get-CimInstance Win32_Process -Filter "Name='OfficeClickToRun.exe' OR Name='OfficeC2RClient.exe'" -ErrorAction SilentlyContinue | Where-Object { [string]$_.CommandLine -match 'scenario=|/update' })
  if (((Get-Date) - $last).TotalMinutes -ge 2) { Say 'Office ci sta ancora lavorando, aspetta...'; $last = Get-Date }
} while ($after -eq $before -and (Get-Date) -lt $end -and ($busy.Count -or ((Get-Date) - $t0).TotalSeconds -lt 60))
if ($after -and $after -ne $before) { Say ('Office aggiornato: ' + $before + ' -> ' + $after + '.') }
elseif ($open.Count) { Say 'Chiudi i programmi di Office: se c''è un aggiornamento, finisce da solo quando li chiudi.' }
else { Say 'Adesso non risulta installato nessun aggiornamento: o Office era già aggiornato, o lo sta finendo in sottofondo. Per vederlo: Word > File > Account > Opzioni di aggiornamento > Aggiorna.' }
`)},
	{ID: "of_office_lost", Profilo: true, Name: "Ho perso un documento non salvato", Desc: "Cerca le copie automatiche di Word, Excel e PowerPoint degli ultimi 14 giorni e te le mette in una cartella in Documenti. Non cancella niente.", Level: 0, Minutes: 0.5, Timeout: 5 * time.Minute, Script: ofs(`
$src = @(
  (Join-Path $env:LOCALAPPDATA 'Microsoft\Office\UnsavedFiles'),
  (Join-Path $env:APPDATA 'Microsoft\Word'),
  (Join-Path $env:APPDATA 'Microsoft\Excel'),
  (Join-Path $env:APPDATA 'Microsoft\PowerPoint'),
  (Join-Path $env:LOCALAPPDATA 'Microsoft\Office\16.0\OfficeFileCache')
)
$ext = '\.(asd|wbk|xar|xlsb|xlsx|xls|docx|doc|pptx|ppt|tmp)$'
$lim = (Get-Date).AddDays(-14)
$found = @()
foreach ($s in $src) { if (Test-Path -LiteralPath $s) { $found += @(Get-ChildItem -LiteralPath $s -Recurse -File -Force -ErrorAction SilentlyContinue | Where-Object { $_.LastWriteTime -gt $lim -and $_.Length -gt 0 -and $_.Name -match $ext -and $_.Name -notmatch '^~' -and $_.DirectoryName -notmatch 'STARTUP|XLSTART|Templates' }) } }
if ($found.Count -eq 0) {
  Say 'Non ho trovato copie automatiche degli ultimi 14 giorni.'
  Say 'Altre strade: in Word o Excel vai su File > Informazioni > Gestisci documento > "Recupera documenti non salvati". Se il file era su OneDrive o SharePoint, guarda "Cronologia versioni" con il tasto destro sul file.'
  return
}
# Documenti come cartella di arrivo solo dentro il profilo vero (da HKCU si può farla puntare a una
# cartella di Windows); le copie le fa Tasso senza seguire giunzioni (Invoke-TassoFile).
$docs = Get-DocumentiSicura
if (-not $docs) { Say 'La cartella Documenti non è nel tuo profilo di Windows (o è un collegamento): per sicurezza non copio niente.'; return }
$dst = Join-Path $docs ('Tasso - documenti recuperati\' + (Get-Date -Format 'yyyy-MM-dd HH.mm'))
$coppie = @(); $usati = @{}
foreach ($f in ($found | Sort-Object LastWriteTime -Descending | Select-Object -First 200)) {
  $name = $f.LastWriteTime.ToString('dd-MM HH.mm') + ' - ' + $f.Name
  if ($usati.ContainsKey($name)) { continue }
  $usati[$name] = $true
  $coppie += $f.FullName, (Join-Path $dst $name)
}
$n = @(Invoke-TassoFile 'copia' $coppie).Count
if (-not $n) { Say 'Non sono riuscito a copiare le copie automatiche in Documenti.'; return }
Say ('Trovate e copiate ' + $n + ' copie automatiche in Documenti > "Tasso - documenti recuperati". Gli originali restano dove sono.')
Say 'Aprile con Word, Excel o PowerPoint (File > Apri > scegli il file; per i file .asd scegli "Tutti i file"). Il nome inizia con giorno e ora dell''ultima modifica.'
Open-User $dst
`)},
	{ID: "of_office_crash", Profilo: true, Name: "Word o Excel si chiudono appena li apri", Desc: "Mette da parte il modello di Word rovinato (Normal.dotm, Word ne crea uno nuovo) e ti dice quali componenti aggiuntivi partono con Office.", Level: 0, Minutes: 0.3, Timeout: 3 * time.Minute, Script: ofs(`
if (Stop-IfOfficeOpen @('WINWORD', 'EXCEL', 'POWERPNT')) { return }
$tpl = Join-Path $env:APPDATA 'Microsoft\Templates\Normal.dotm'
if (Test-Path -LiteralPath $tpl) {
  $new = 'Normal_vecchio_' + (Get-Date -Format 'yyyyMMdd_HHmm') + '.dotm'
  if (Rename-Safe $tpl $new) { Say ('Il modello di Word (Normal.dotm) è stato messo da parte come ' + $new + ': Word ne crea uno nuovo pulito. Per tornare indietro: chiudi Word, cancella il Normal.dotm nuovo e rinomina ' + $new + ' in Normal.dotm (cartella %APPDATA%\Microsoft\Templates).') } elseif ($script:TassoFileFuori) { Say (Msg-Fuori $tpl) } else { Say 'Non riesco a spostare il modello di Word: forse Word è ancora aperto in sottofondo. Riavvia il PC e riprova.' }
}
$ins = @()
foreach ($app in @('Word', 'Excel', 'PowerPoint')) {
  foreach ($root in @('HKCU:\Software\Microsoft\Office\' + $app + '\Addins', 'HKLM:\SOFTWARE\Microsoft\Office\' + $app + '\Addins', 'HKLM:\SOFTWARE\WOW6432Node\Microsoft\Office\' + $app + '\Addins')) {
    foreach ($k in @(Get-ChildItem -LiteralPath $root -ErrorAction SilentlyContinue)) {
      $lb = 0; try { $lb = [int](Get-ItemProperty -LiteralPath $k.PSPath -Name LoadBehavior -ErrorAction Stop).LoadBehavior } catch {}
      if ($lb -eq 3) { $fn = ''; try { $fn = [string](Get-ItemProperty -LiteralPath $k.PSPath -Name FriendlyName -ErrorAction Stop).FriendlyName } catch {}; if (-not $fn) { $fn = $k.PSChildName }; $ins += ($app + ': ' + $fn) }
    }
  }
}
if ($ins.Count) { Say ('Componenti aggiuntivi che partono con Office: ' + (($ins | Select-Object -Unique) -join '; ') + '.') }
$xs = Join-Path $env:APPDATA 'Microsoft\Excel\XLSTART'
$xf = @(Get-ChildItem -LiteralPath $xs -File -ErrorAction SilentlyContinue)
if ($xf.Count) { Say ('Excel apre da solo all''avvio questi file: ' + (($xf | ForEach-Object { $_.Name }) -join ', ') + ' (cartella XLSTART). Se uno è rovinato Excel si chiude.') }
Say 'Prova a riaprire. Se si chiude ancora: tieni premuto Ctrl mentre lo apri (modalità provvisoria). Se così funziona, il colpevole è un componente aggiuntivo: File > Opzioni > Componenti aggiuntivi > Gestisci "Componenti aggiuntivi COM" > Vai > togli la spunta uno alla volta.'
`)},
	{ID: "of_office_login", Profilo: true, Name: "Office chiede sempre di accedere o dice \"senza licenza\"", Desc: "Svuota l'accesso e le password salvate di Office (il registro con copia di sicurezza): poi rientri una volta con il tuo account e torna tutto a posto.", Level: 0, Minutes: 0.3, Timeout: 3 * time.Minute, Script: ofs(`
if (Stop-IfOfficeOpen) { return }
$done = 0
foreach ($ver in @('16.0', '15.0')) {
  $k = 'HKCU\Software\Microsoft\Office\' + $ver + '\Common\Identity'
  if (Test-Path -LiteralPath ('Registry::HKEY_CURRENT_USER\Software\Microsoft\Office\' + $ver + '\Common\Identity')) {
    $b = Backup-Reg $k ('office-accesso-' + $ver)
    if ($b) {
      Remove-Item -LiteralPath ('Registry::HKEY_CURRENT_USER\Software\Microsoft\Office\' + $ver + '\Common\Identity') -Recurse -Force -ErrorAction SilentlyContinue
      # giro 4: "svuotato" solo se la chiave non c'è più
      if (Test-Path -LiteralPath ('Registry::HKEY_CURRENT_USER\Software\Microsoft\Office\' + $ver + '\Common\Identity')) { Say ('Non sono riuscito a svuotare l''accesso salvato di Office: Windows non me l''ha lasciato fare. Copia di sicurezza: ' + $b) }
      else { $done++; Say ('Accesso salvato di Office svuotato. Copia di sicurezza: ' + $b) }
    }
    else { Say 'Non sono riuscito a fare la copia di sicurezza, quindi per sicurezza non tocco niente.'; [Console]::Out.WriteLine('FAILED'); return }
  }
}
$lic = Join-Path $env:LOCALAPPDATA 'Microsoft\Office\Licenses'
if (Test-Path -LiteralPath $lic) { $nn = 'Licenses_vecchie_' + (Get-Date -Format 'yyyyMMdd_HHmm'); if (Rename-Safe $lic $nn) { $done++; Say 'Licenze salvate di Office messe da parte: Office le riscarica quando accedi.' } }
$n = 0
$list = (cmdkey /list) -join "§"
# F10-2: l'etichetta ("Target", "Destinazione", "Ziel", "Cible"...) cambia con la lingua: guardo solo il valore.
# 3.3.3: conto solo quelle che cmdkey ha tolto davvero
foreach ($m in [regex]::Matches($list, '(?:^|§)[^§:]*:\s*(?:LegacyGeneric:target=)?(MicrosoftOffice1[56]_Data:[^§]+)')) { $t = $m.Groups[1].Value.Trim(); if ((Run-Hidden 'cmdkey.exe' ('/delete:"' + $t + '"')) -eq 0) { $n++ } }
if ($n) { Say ('Tolte ' + $n + ' password vecchie di Office salvate in Windows.') }
if ($done -eq 0 -and $n -eq 0) { Say 'Non c''era niente di salvato da svuotare.' }
Say 'Ora apri Word: ti chiede di accedere. Usa l''account con cui hai Office (quello di lavoro o il tuo Microsoft). Se dice ancora "senza licenza", l''abbonamento potrebbe essere scaduto: controlla su account.microsoft.com o chiedi all''ufficio.'
`)},
	{ID: "of_office_addins", Profilo: true, Name: "Manca il pulsante di Teams in Outlook", Desc: "Riaccende il componente \"Riunione di Teams\" di Outlook quando sparisce e svuota la cache dei componenti aggiuntivi di Office.", Level: 0, Minutes: 0.3, Timeout: 3 * time.Minute, Script: ofs(`
if (Stop-IfOfficeOpen) { return }
$f = [long]0
$wef = Join-Path $env:LOCALAPPDATA 'Microsoft\Office\16.0\Wef'
if (Test-Path -LiteralPath $wef) {
  Reset-Rimasti
  $f += Clear-Folder $wef
  # "Svuotata" solo se Tasso l'ha pulita davvero (rifiuta per esempio AppData in rete o con una giunzione;
  # giro 3: o ha lasciato file in uso).
  if ($TassoRifiuto) { Say ('Non ho svuotato la cache dei componenti aggiuntivi di Office: la cartella non è sul disco del PC o non è sicura da pulire (' + $TassoRifiuto + ').') }
  elseif (Test-Rimasti) { Say 'Cache dei componenti aggiuntivi di Office svuotata solo in parte.'; Say-Rimasti }
  else { Say 'Cache dei componenti aggiuntivi di Office svuotata (si riscaricano da soli).' }
}
Freed $f
$found = $false
foreach ($root in @('HKCU:\Software\Microsoft\Office\Outlook\Addins', 'HKLM:\SOFTWARE\Microsoft\Office\Outlook\Addins', 'HKLM:\SOFTWARE\WOW6432Node\Microsoft\Office\Outlook\Addins')) {
  if (Test-Path -LiteralPath ($root + '\TeamsAddin.FastConnect')) { $found = $true }
}
# G6-13: se una chiave c'è e la sua copia di sicurezza non riesce, non cambio niente
$copiaOk = $true
if ($found) {
  foreach ($rk in @('HKCU\Software\Microsoft\Office\Outlook\Addins\TeamsAddin.FastConnect', 'HKCU\Software\Microsoft\Office\16.0\Outlook\Resiliency\DoNotDisableAddinList')) { if (Test-Path -LiteralPath ('Registry::HKEY_CURRENT_USER' + $rk.Substring(4))) { if (-not (Backup-Reg $rk ('outlook-' + (Split-Path $rk -Leaf)))) { $copiaOk = $false } } }
}
if ($found -and -not $copiaOk) { Say 'Non sono riuscito a fare la copia di sicurezza del componente di Teams, quindi non lo cambio.' }
elseif ($found) {
  $k = 'HKCU:\Software\Microsoft\Office\Outlook\Addins\TeamsAddin.FastConnect'
  if (-not (Test-Path -LiteralPath $k)) { New-Item -Path $k -Force | Out-Null }
  New-ItemProperty -LiteralPath $k -Name LoadBehavior -Value 3 -PropertyType DWord -Force | Out-Null
  $dn = 'HKCU:\Software\Microsoft\Office\16.0\Outlook\Resiliency\DoNotDisableAddinList'
  if (-not (Test-Path -LiteralPath $dn)) { New-Item -Path $dn -Force | Out-Null }
  New-ItemProperty -LiteralPath $dn -Name 'TeamsAddin.FastConnect' -Value 1 -PropertyType DWord -Force | Out-Null
  # G6-13: "Riacceso" solo se Windows l'ha scritto davvero
  $lb = $null; try { $lb = (Get-ItemProperty -LiteralPath $k -Name LoadBehavior -ErrorAction Stop).LoadBehavior } catch {}
  if ($null -ne $lb -and [int]$lb -eq 3) { Say 'Riacceso il componente "Riunione di Teams" di Outlook e detto a Outlook di non spegnerlo più da solo.' }
  else { $copiaOk = $false; Say 'Windows non mi ha lasciato riaccendere il componente "Riunione di Teams" di Outlook.'; [Console]::Out.WriteLine('FAILED') }
} else { Say 'Il componente di Teams per Outlook non è installato: si installa da solo aprendo Teams (quello nuovo) e accedendo con l''account di lavoro. Poi riapri Outlook.' }
$dis = 'Registry::HKEY_CURRENT_USER\Software\Microsoft\Office\16.0\Outlook\Resiliency\DisabledItems'
if (Test-Path -LiteralPath $dis) {
  $b = Backup-Reg 'HKCU\Software\Microsoft\Office\16.0\Outlook\Resiliency\DisabledItems' 'outlook-componenti-spenti'
  if ($b) { Remove-Item -LiteralPath $dis -Recurse -Force -ErrorAction SilentlyContinue; Say 'Tolti i componenti che Outlook aveva "spento per lentezza" (copia di sicurezza salvata).' }
}
if ($found -and $copiaOk) { Say 'Fatto: riapri Outlook. Il pulsante "Nuova riunione di Teams" è nel Calendario.' }  # 3.3.3: solo se il componente c'è
`)},

	// ---------- Outlook e posta ----------
	{ID: "of_outlook_open", Name: "Outlook non si apre", Desc: "Se Outlook è bloccato da più di 2 minuti senza finestra lo chiude, poi lo riapre sistemando il riquadro delle cartelle (la causa più comune). Posta e cartelle restano.", Level: 0, Minutes: 0.4, Timeout: 3 * time.Minute, Script: ofs(`
$ol = @(Get-MyProcess OUTLOOK)
# 3.3.3: bloccato = aperto da più di 2 minuti E (non risponde o senza finestra), e lo è ancora dopo
# 20 secondi (come "Un programma non risponde"): Outlook che si sta aprendo o salvando non si chiude.
$old = (Get-Date).AddMinutes(-2)
$stuck = @($ol | Where-Object { $_.StartTime -lt $old -and ((-not $_.Responding) -or $_.MainWindowHandle -eq 0) })
if ($stuck.Count) {
  Say 'Ricontrollo per 20 secondi, per essere sicuro che siano bloccati davvero...'
  foreach ($i in 1..3) { Start-Sleep -Seconds 7; $stuck = @(Get-Process -Id @($stuck | ForEach-Object { $_.Id }) -ErrorAction SilentlyContinue | Where-Object { (-not $_.Responding) -or $_.MainWindowHandle -eq 0 }); if (-not $stuck.Count) { break } }
  $ol = @(Get-MyProcess OUTLOOK)
}
if ($ol.Count -and $stuck.Count -lt $ol.Count) { Say 'Outlook è già aperto (o si sta ancora aprendo): aspetta un minuto e guarda nella barra in basso o vicino all''orologio. Se è su un altro schermo: clic sull''icona, poi Win + Maiusc + freccia.'; return }
# 3.3.5: ridotto vicino all'orologio ("Nascondi quando ridotto a icona") sembra senza finestra ma sta bene:
# se la sua finestra c'è, nascosta, e risponde, la faccio rivedere e non chiudo niente.
if ($stuck.Count) {
  $rivista = $false
  try {
    if (-not ('TassoOl.Fin' -as [type])) {
      Add-Type -TypeDefinition 'using System; using System.Text; using System.Runtime.InteropServices; namespace TassoOl { public class Fin {
 delegate bool P(IntPtr h, IntPtr l);
 [DllImport("user32.dll")] static extern bool EnumWindows(P p, IntPtr l);
 [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr h, out uint pid);
 [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int GetClassName(IntPtr h, StringBuilder s, int n);
 [DllImport("user32.dll")] static extern bool IsHungAppWindow(IntPtr h);
 [DllImport("user32.dll")] static extern bool ShowWindowAsync(IntPtr h, int c);
 [DllImport("user32.dll")] static extern bool SetForegroundWindow(IntPtr h);
 public static bool Mostra(int pid) { bool ok = false; EnumWindows(delegate(IntPtr h, IntPtr l) { uint q; GetWindowThreadProcessId(h, out q); if (q != (uint)pid) return true; StringBuilder s = new StringBuilder(64); GetClassName(h, s, 64); if (s.ToString() != "rctrl_renwnd32" || IsHungAppWindow(h)) return true; ShowWindowAsync(h, 9); SetForegroundWindow(h); ok = true; return false; }, IntPtr.Zero); return ok; }
} }' -ErrorAction Stop
    }
    foreach ($x in $stuck) { if ([TassoOl.Fin]::Mostra($x.Id)) { $rivista = $true } }
  } catch {}
  if ($rivista) { Say 'Outlook era già aperto, nascosto vicino all''orologio: ti ho rimesso davanti la finestra. Se non la vedi: doppio clic sull''icona di Outlook vicino all''orologio (freccetta in su).'; return }
}
# 3.3.5: con la finestra aperta può essere solo molto occupato (archivio grande, componente aggiuntivo): non si chiude
if (@($stuck | Where-Object { $_.MainWindowHandle -ne 0 }).Count) { Say 'La finestra di Outlook è aperta ma non risponde. Può darsi che stia ancora lavorando: non lo chiudo, così non perdi un messaggio non salvato. Aspetta qualche minuto. Se resta fermo: tasto destro sulla barra in basso > Gestione attività > Outlook > Termina attività, poi riprova qui.'; return }
if ($stuck.Count) { Say 'Outlook è rimasto bloccato senza finestra da più di 2 minuti: lo chiudo. Un messaggio che stavi scrivendo e non era ancora salvato potrebbe perdersi.'; $stuck | Stop-Process -Force -ErrorAction SilentlyContinue; Start-Sleep -Seconds 3 }
$exe = Get-AppPath 'OUTLOOK.EXE'
if (-not $exe) { Say 'Non trovo Outlook classico su questo PC. Se usi il "nuovo Outlook", si ripara da Impostazioni > App installate > Outlook > Opzioni avanzate > Ripristina.'; return }
Say 'Riapro Outlook sistemando il riquadro delle cartelle (/resetnavpane): posta e cartelle restano tutte.'
if (-not (Start-AsUser $exe '/resetnavpane')) { Say 'Non sono riuscito a riaprire Outlook da qui. Fallo tu: premi Win + R, scrivi outlook.exe /resetnavpane e premi Invio.' }  # 3.3.3
Say 'Se non si apre ancora: tieni premuto Ctrl e clicca Outlook (modalità provvisoria). Se così va, prova "Manca il pulsante di Teams in Outlook" qui vicino per sistemare i componenti aggiuntivi.'
`)},
	{ID: "of_outlook_search", SoloAdmin: true, Name: "La ricerca di Outlook non trova le email", Desc: "Fa ricostruire a Windows l'indice di ricerca da zero. Ci vogliono alcune ore col PC acceso, poi la ricerca torna completa.", Level: 0, Minutes: 0.5, Timeout: 5 * time.Minute, Script: ofs(`
$sv = Get-Service -Name WSearch -ErrorAction SilentlyContinue
if (-not $sv) { Say 'La ricerca di Windows non c''è su questo PC.'; return }
if ([string]$sv.StartType -eq 'Disabled') {
  $u = Save-ServiceStart 'WSearch' 'servizio-ricerca'
  if (-not $u) { Say 'La ricerca di Windows è spenta del tutto e non sono riuscito a salvare com''era: non la cambio. Per riaccenderla: Start > scrivi "Servizi" > Windows Search > Tipo di avvio: Automatico (avvio ritardato) > Avvia.'; return }
  [void](Run-Hidden 'sc.exe' 'config WSearch start= delayed-auto')
  # 3.3.3: "riaccesa" solo se Windows l'ha cambiata davvero (rileggo il tipo di avvio)
  $sv = Get-Service -Name WSearch -ErrorAction SilentlyContinue
  if (-not $sv -or [string]$sv.StartType -eq 'Disabled') { Say 'La ricerca di Windows è spenta del tutto e Windows non mi lascia riaccenderla (forse lo decide l''ufficio). Per riaccenderla: Start > scrivi "Servizi" > Windows Search > Tipo di avvio: Automatico (avvio ritardato) > Avvia.'; [Console]::Out.WriteLine('FAILED'); return }
  Say 'La ricerca di Windows era spenta del tutto (Outlook la usa per cercare): l''ho riaccesa.'
  Say ('Per tornare come prima: doppio clic su ' + $u + ', poi riavvia il PC.')
}
Say 'Fermo la ricerca di Windows e preparo la ricostruzione dell''indice...'
# 3.3.3: con un tempo massimo (Stop-Service può restare appeso); se non si ferma non tocco niente
if (-not (Stop-ServiceLimited @('WSearch') 45)) { Say 'La ricerca di Windows è bloccata e non si ferma: riavvia il PC e premi di nuovo Risolvi.'; [Console]::Out.WriteLine('REBOOT'); return }
Start-Sleep -Seconds 2
$bk = Backup-Reg 'HKLM\SOFTWARE\Microsoft\Windows Search' 'ricerca-windows'
# 3.3.3: senza copia di sicurezza non cambio niente (e riaccendo la ricerca)
if (-not $bk) { Start-ServiceQuick @('WSearch'); Say 'Non sono riuscito a fare la copia di sicurezza, quindi non cambio niente.'; return }
Set-ItemProperty -LiteralPath 'HKLM:\SOFTWARE\Microsoft\Windows Search' -Name SetupCompletedSuccessfully -Value 0 -Type DWord -ErrorAction SilentlyContinue
# G6-2: "Fatto" solo se Windows ha scritto davvero il valore (su molti PC la chiave è solo di SYSTEM)
$sc = $null; try { $sc = (Get-ItemProperty -LiteralPath 'HKLM:\SOFTWARE\Microsoft\Windows Search' -Name SetupCompletedSuccessfully -ErrorAction Stop).SetupCompletedSuccessfully } catch {}
if ($null -eq $sc -or [int]$sc -ne 0) {
  Start-ServiceQuick @('WSearch')
  Say 'Windows non mi lascia far ripartire l''indice da qui. Ti apro le Opzioni di indicizzazione: premi Avanzate > Ricostruisci.'
  if (-not (Start-AsUser (Join-Path $env:SystemRoot 'System32\control.exe') 'srchadmin.dll')) { Say 'Non sono riuscito ad aprirle: Start > scrivi "Opzioni di indicizzazione" > Avanzate > Ricostruisci.' }
  [Console]::Out.WriteLine('FAILED'); return
}
Start-ServiceQuick @('WSearch')  # 3.3.3: senza restare appeso
Start-Sleep -Seconds 2
if ((Get-Service -Name WSearch).Status -eq 'Running') { Say 'Fatto: Windows sta rifacendo l''indice da zero. Lascia il PC acceso: in qualche ora la ricerca di Outlook (e del menu Start) torna completa. Nel frattempo i risultati possono mancare.' }
else { Say 'La ricerca di Windows non è ripartita: riavvia il PC.'; [Console]::Out.WriteLine('FAILED'); [Console]::Out.WriteLine('REBOOT') }
Say 'Se usi il "nuovo Outlook" la ricerca è fatta sul server: lì basta chiuderlo e riaprirlo.'
`)},
	{ID: "of_outlook_mail", Profilo: true, Name: "Le email non arrivano o non partono", Desc: "Controlla internet, i server di posta Microsoft e lo spazio su disco e ti dice dov'è il problema. Le impostazioni dell'account le cambi tu.", Level: 0, Minutes: 0.3, Timeout: 3 * time.Minute, Script: ofs(`
Say 'Controllo la connessione...'
$net = Test-Internet
if (-not $net) { Say 'Internet NON funziona: per questo la posta non va. Usa "Internet non va" qui in Risolvi un problema.'; return }
Say 'Internet: funziona.'
$m365 = Test-Tcp 'outlook.office365.com' 443
if ($m365) { Say 'Server di posta Microsoft (Outlook, Microsoft 365, Hotmail): raggiungibili.' } else { Say 'Il server di posta Microsoft non risponde: può essere un blocco della rete dell''ufficio o un problema di Microsoft (guarda status.cloud.microsoft).' }
$imap = @(); foreach ($h in @('imap.gmail.com', 'imaps.aruba.it', 'imapmail.libero.it')) { if (Test-Tcp $h 993 1500) { $imap += $h } }
if ($imap.Count) { Say 'Le porte della posta IMAP (Gmail, Aruba, Libero...) sono aperte: la rete non blocca la posta.' } else { Say 'ATTENZIONE: la rete blocca le porte della posta IMAP (993). Se usi Gmail, Aruba o Libero in Outlook, chiedi a chi gestisce la rete o prova con un''altra connessione.' }
$c = Get-PSDrive -Name ($env:SystemDrive.Trim(':')) -ErrorAction SilentlyContinue
if ($c -and $c.Free -lt 2GB) { Say ('Il disco C: è quasi pieno (' + (Fmt $c.Free) + ' liberi): Outlook non riesce a scaricare la posta. Fai una pulizia in Pulizia.') }
$ost = @(Get-ChildItem -LiteralPath (Join-Path $env:LOCALAPPDATA 'Microsoft\Outlook') -Recurse -File -ErrorAction SilentlyContinue | Where-Object { @('.ost', '.pst') -contains $_.Extension -and $_.Length -gt 45GB })
if ($ost.Count) { Say 'Un file della posta è quasi al limite di 50 GB: usa "Outlook lento: la casella è troppo grande".' }
Say 'Cose da controllare in Outlook: in alto scheda "Invia/Ricevi" > "Lavora offline" deve essere SPENTO. In basso a destra deve esserci "Connesso". Se una email resta nella Posta in uscita, aprila e rimandala (gli allegati sopra 20 MB spesso vengono bloccati).'
`)},
	{ID: "of_outlook_size", Profilo: true, Name: "Outlook lento: la casella è troppo grande", Desc: "Misura i file della posta di Outlook e ti dice se sono troppo grandi e cosa fare per alleggerirli. Non cancella email.", Level: 0, Minutes: 0.3, Timeout: 3 * time.Minute, Script: ofs(`
$dirs = @((Join-Path $env:LOCALAPPDATA 'Microsoft\Outlook'), (Join-Path ([Environment]::GetFolderPath('MyDocuments')) 'File di Outlook'), (Join-Path ([Environment]::GetFolderPath('MyDocuments')) 'Outlook Files'))
# 3.3.4: guardo l'estensione qui: con -LiteralPath il PowerShell 5.1 di Windows ignora -Include (uscivano tutti i file)
$fs = @(); foreach ($d in $dirs) { if (Test-Path -LiteralPath $d) { $fs += @(Get-ChildItem -LiteralPath $d -Recurse -File -ErrorAction SilentlyContinue | Where-Object { @('.ost', '.pst') -contains $_.Extension }) } }
if (-not $fs.Count) { Say 'Non trovo file della posta di Outlook classico su questo PC (con il "nuovo Outlook" la posta resta sul server).'; return }
$big = $false
foreach ($f in ($fs | Sort-Object Length -Descending)) {
  $t = $f.Name + ': ' + (Fmt $f.Length)
  if ($f.Length -gt 40GB) { $t += ' - TROPPO GRANDE (il limite è 50 GB)'; $big = $true } elseif ($f.Length -gt 10GB) { $t += ' - grande, può rallentare'; $big = $true }
  Say $t
}
if ($big) {
  Say 'Come alleggerire: svuota "Posta eliminata" e "Posta indesiderata"; cerca le email con allegati grandi (in alto: Cerca > Dimensioni > Enorme) e cancella quelle che non servono.'
  Say 'Con un account di lavoro: File > Impostazioni account > doppio clic sull''account > "Scarica la posta degli ultimi" 1 anno. Le email più vecchie restano sul server e le trovi comunque cercando.'
} else { Say 'I file della posta hanno una grandezza normale: la lentezza non dipende da questo. Prova "Office si blocca o dà errori" o "Manca il pulsante di Teams in Outlook" (componenti aggiuntivi).' }
`)},
	{ID: "of_outlook_pwd", Profilo: true, Name: "Outlook chiede sempre la password", Desc: "Toglie le password vecchie di Outlook e Office salvate in Windows: le reinserisci una volta e restano.", Level: 0, Minutes: 0.2, Timeout: 2 * time.Minute, Script: ofs(`
if (Stop-IfOfficeOpen @('OUTLOOK')) { return }
$list = (cmdkey /list) -join "§"
$n = 0
# F10-2: l'etichetta ("Target", "Destinazione", "Ziel", "Cible"...) cambia con la lingua: guardo solo il valore.
# 3.3.3: conto solo quelle che cmdkey ha tolto davvero
foreach ($m in [regex]::Matches($list, '(?:^|§)[^§:]*:\s*(?:LegacyGeneric:target=)?((?:MicrosoftOffice1[56]_Data:|Outlook|msoutlook|MS\.Outlook)[^§]*)')) { $t = $m.Groups[1].Value.Trim(); if ((Run-Hidden 'cmdkey.exe' ('/delete:"' + $t + '"')) -eq 0) { $n++ } }
if ($n) { Say ('Tolte ' + $n + ' password vecchie di Outlook/Office salvate in Windows.') } else { Say 'In Windows non c''erano password vecchie di Outlook.' }
Say 'Ora apri Outlook e inserisci la password una volta, con la spunta "Ricorda le credenziali". Se l''hai cambiata da poco, usa quella nuova.'
Say 'Se continua a chiederla con Gmail, Aruba o Libero: serve la "password per le app" del tuo provider (Gmail: myaccount.google.com > Sicurezza > Password per le app).'
`)},
	{ID: "of_outlook_attach", Profilo: true, Name: "Gli allegati di Outlook non si aprono", Desc: "Svuota la cartella nascosta dove Outlook apre gli allegati, quando è piena e dà errore. I file vengono spostati in Documenti, non cancellati.", Level: 0, Minutes: 0.3, Timeout: 3 * time.Minute, Script: ofs(`
if (Stop-IfOfficeOpen @('OUTLOOK')) { return }
$dirs = @()
# La cartella la scrive Outlook in HKCU, dove la può cambiare un programma qualsiasi: la accetto solo
# se è davvero quella degli allegati di Outlook nel profilo di questo utente (Content.Outlook nella
# cache di internet), senza giunzioni. Altrimenti non sposto niente (da amministratore potrei svuotare
# una cartella di Windows).
$okRoots = @()
foreach ($pr in @($TassoProfiloVero, $TassoProfilo)) {
  if (-not $pr) { continue }
  $okRoots += [pscustomobject]@{ P = (Join-Path $pr 'AppData\Local\Microsoft\Windows\INetCache\Content.Outlook'); Prof = $pr }
  $okRoots += [pscustomobject]@{ P = (Join-Path $pr 'AppData\Local\Microsoft\Windows\Temporary Internet Files\Content.Outlook'); Prof = $pr }
}
foreach ($ver in @('16.0', '15.0', '14.0')) {
  try {
    $p = [string](Get-ItemProperty -LiteralPath ('HKCU:\Software\Microsoft\Office\' + $ver + '\Outlook\Security') -Name OutlookSecureTempFolder -ErrorAction Stop).OutlookSecureTempFolder
    if (-not $p -or -not (Test-Path -LiteralPath $p -PathType Container)) { continue }
    $full = ''; try { $full = [IO.Path]::GetFullPath($p).TrimEnd('\') } catch { continue }
    $root = @($okRoots | Where-Object { (In-Dir $full $_.P) -and -not ($full -ieq $_.P.TrimEnd('\')) } | Select-Object -First 1)
    # Nessuna giunzione dalla cartella degli allegati fino al profilo (compresa Content.Outlook).
    if (-not $root.Count -or -not (Test-NoReparse $full ([string]$root[0].Prof))) { Say ('La cartella degli allegati scritta nelle impostazioni di Outlook non è quella solita (' + $full + '): per sicurezza non la tocco.'); continue }
    $dirs += $full
  } catch {}
}
if (-not $dirs.Count) { Say 'Non trovo la cartella degli allegati di Outlook: forse non hai Outlook classico o non hai mai aperto allegati.'; return }
# Documenti è la cartella di arrivo: come per Download, solo nel profilo vero e senza collegamenti
# (da HKCU si può farla puntare a una cartella di Windows, e qui sposto file da amministratore).
$docs = Get-DocumentiSicura
if (-not $docs) { Say 'La cartella Documenti non è nel tuo profilo di Windows (o è un collegamento): per sicurezza non sposto niente.'; return }
$dstRel = 'Tasso - allegati di Outlook\' + (Get-Date -Format 'yyyy-MM-dd HH.mm')
$dst = ''; $noDst = $false
$n = 0; $nonSpostati = 0
# Prima raccolgo le coppie (da, a), poi le sposta Tasso tutte insieme: un Tasso.exe per file superava
# il tempo massimo con una cartella piena.
$coppie = New-Object System.Collections.ArrayList
$previsti = New-Object 'System.Collections.Generic.HashSet[string]' ([StringComparer]::OrdinalIgnoreCase)
foreach ($d in ($dirs | Select-Object -Unique)) {
  if ($noDst) { break }
  foreach ($f in @(Get-ChildItem -LiteralPath $d -File -Force -ErrorAction SilentlyContinue)) {
    if (-not $dst) { $dst = New-CartellaSicura $docs $dstRel }
    # Controllo prima di spostare: la cartella di arrivo è vera e sta dentro Documenti (Tasso ricontrolla
    # tutto da solo quando sposta, senza seguire giunzioni: file_sicuro.go).
    if (-not $dst -or -not (Test-NoLink $dst $docs)) { $noDst = $true; break }
    $to = Join-Path $dst $f.Name; $i = 1
    while ((Test-Path -LiteralPath $to) -or $previsti.Contains($to)) { $to = Join-Path $dst ($f.BaseName + ' (' + $i + ')' + $f.Extension); $i++ }
    [void]$previsti.Add($to)
    [void]$coppie.Add($f.FullName); [void]$coppie.Add($to)
  }
}
if ($coppie.Count) {
  $okA = New-Object 'System.Collections.Generic.HashSet[string]' ([StringComparer]::OrdinalIgnoreCase)
  foreach ($o in @(Invoke-TassoFile 'sposta' ([string[]]$coppie.ToArray()))) { [void]$okA.Add([string]$o) }
  for ($k = 0; $k + 1 -lt $coppie.Count; $k += 2) { if ($okA.Contains([string]$coppie[$k + 1])) { $n++ } else { $nonSpostati++ } }
}
if ($nonSpostati) { Say ('Lasciati dove sono: ' + $nonSpostati + ' (collegamenti, file aperti in un altro programma o cartelle di arrivo che sono collegamenti).') }
if ($noDst) { Say 'In Documenti la cartella "Tasso - allegati di Outlook" non si può creare o è un collegamento: per sicurezza ho smesso di spostare.' }
if ($n) { Say ('Spostati ' + $n + ' allegati vecchi in Documenti > "Tasso - allegati di Outlook". Se avevi modificato un allegato aprendolo da Outlook, la tua modifica è lì dentro.') } elseif (-not $noDst -and -not $nonSpostati) { Say 'La cartella degli allegati era già vuota.' }
Say 'Fatto: riapri Outlook e riprova l''allegato. Consiglio: per modificare un allegato, prima salvalo (tasto destro > Salva con nome).'
`)},
	{ID: "of_outlook_reminders", Name: "I promemoria di Outlook impazziscono", Desc: "Ricrea l'elenco dei promemoria quando ne compaiono di vecchi o doppi, o non compaiono per niente. Appuntamenti e attività restano.", Level: 0, Minutes: 0.2, Timeout: 2 * time.Minute, Script: ofs(`
if (Stop-IfOfficeOpen @('OUTLOOK')) { return }
$exe = Get-AppPath 'OUTLOOK.EXE'
if (-not $exe) { Say 'Non trovo Outlook classico su questo PC.'; return }
Say 'Riapro Outlook ricreando i promemoria (/cleanreminders): il calendario non viene toccato.'
# 3.3.3: "Fatto" solo se Outlook è partito davvero
if (Start-AsUser $exe '/cleanreminders') { Say 'Fatto. I promemoria di appuntamenti futuri ricompaiono all''ora giusta.' }
else { Say 'Non sono riuscito a riaprire Outlook da qui. Fallo tu: premi Win + R, scrivi outlook.exe /cleanreminders e premi Invio.' }
`)},

	// ---------- Teams e riunioni ----------
	{ID: "of_teams", Profilo: true, Name: "Teams lento, bianco o non si apre", Desc: "Chiude Teams e svuota la sua cache, la soluzione ufficiale di Microsoft. Chat, file e riunioni restano (sono online). Se sei in una chiamata non lo chiude: te lo dice e aspetta.", Level: 0, Minutes: 0.4, Timeout: 4 * time.Minute, Script: ofs(`
$p = @(Get-MyProcess 'ms-teams', 'Teams', 'msteams', 'MSTeams')
# RECENSIONE-2, 7: in chiamata Teams non si chiude (la chiamata si perderebbe). Teams usa il microfono
# adesso se la sua voce in Privacy > Microfono è iniziata dopo l'accensione e non è finita (come micInUso).
if ($p.Count) {
  $boot = [long]0; try { $boot = (Get-CimInstance Win32_OperatingSystem -ErrorAction Stop).LastBootUpTime.ToFileTime() } catch {}
  $mb = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\microphone'
  $inCall = $false
  foreach ($k in @(Get-ChildItem -LiteralPath $mb -ErrorAction SilentlyContinue) + @(Get-ChildItem -LiteralPath ($mb + '\NonPackaged') -ErrorAction SilentlyContinue)) {
    if ([string]$k.PSChildName -notmatch 'teams') { continue }
    $q = Get-ItemProperty -LiteralPath $k.PSPath -ErrorAction SilentlyContinue
    if ($q -and [long]$q.LastUsedTimeStart -gt 0 -and [long]$q.LastUsedTimeStop -eq 0 -and [long]$q.LastUsedTimeStart -ge $boot) { $inCall = $true }
  }
  if ($inCall) { Say 'Teams sta usando il microfono: sembra che tu sia in una chiamata, e chiudendolo la perderesti. Non lo chiudo: finisci la chiamata e premi di nuovo. Se non sei in chiamata, esci tu da Teams (tasto destro sulla sua icona vicino all''orologio > Esci) e premi di nuovo.'; return }
  Say 'Chiudo Teams...'; $p | Stop-Process -Force -ErrorAction SilentlyContinue; Start-Sleep -Seconds 3
}
$f = [long]0; $any = $false
# "Svuotata" solo se è vero (giro 3): Tasso.exe dice cosa ha lasciato (file in uso, protetti, cartella
# rifiutata perché per esempio AppData è su una cartella di rete o c'è una giunzione), e allora lo dico.
$new = Join-Path $env:LOCALAPPDATA 'Packages\MSTeams_8wekyb3d8bbwe\LocalCache\Microsoft\MSTeams'
if (Test-Path -LiteralPath $new) {
  $any = $true
  # giro 3 (G3-01): tutta la cartella del nuovo Teams, anche il suo browser interno (EBWebView), come
  # nella 3.3.1 (la soluzione ufficiale di Microsoft): Tasso.exe lo fa solo per questa cartella precisa.
  Reset-Rimasti
  $x = Clear-FolderIntera $new; $f += $x
  if (-not (Test-Rimasti)) { Say 'Cache del nuovo Teams svuotata.' }
  elseif ($TassoRifiuto) { Say ('Non ho svuotato la cache del nuovo Teams: la cartella non è sul disco del PC o non è sicura da pulire (' + $TassoRifiuto + '). Se il tuo profilo è in rete (PC dell''ufficio), chiedi all''assistenza.') }
  elseif ($TassoTotInUso -gt 0 -and -not $TassoTotProtetti -and -not $TassoTotFermato) { Say 'Non sono riuscito a svuotare la cache del nuovo Teams: qualche file è ancora in uso. Riavvia il PC e riprova.' }
  else { Say 'Cache del nuovo Teams svuotata solo in parte.'; Say-Rimasti }
}
$old = Join-Path $env:APPDATA 'Microsoft\Teams'
if (Test-Path -LiteralPath $old) {
  Reset-Rimasti
  foreach ($s in @('application cache\cache', 'blob_storage', 'Cache', 'Code Cache', 'databases', 'GPUCache', 'IndexedDB', 'Local Storage', 'tmp')) {
    $d = Join-Path $old $s
    if (Test-Path -LiteralPath $d) {
      $any = $true
      $x = Clear-Folder $d; $f += $x
    }
  }
  if (-not (Test-Rimasti)) { Say 'Cache di Teams classico svuotata.' }
  elseif ($TassoTotRifiuto) { Say ('Non ho svuotato del tutto la cache di Teams classico: la cartella non è sul disco del PC o non è sicura da pulire (' + $TassoTotRifiuto + '). Se il tuo profilo è in rete (PC dell''ufficio), chiedi all''assistenza.') }
  elseif ($TassoTotInUso -gt 0 -and -not $TassoTotProtetti -and -not $TassoTotFermato) { Say 'Ho svuotato solo in parte la cache di Teams classico: qualche file è ancora in uso. Riavvia il PC e riprova.' }
  else { Say 'Ho svuotato solo in parte la cache di Teams classico.'; Say-Rimasti }
}
Freed $f
if (-not $any) { Say 'Non trovo Teams su questo PC.'; return }
Say ('Liberati ' + (Fmt $f) + '. Riapro Teams: il primo avvio è un po'' più lento e potrebbe chiederti di accedere di nuovo.')
if (Test-Path -LiteralPath (Join-Path $env:LOCALAPPDATA 'Packages\MSTeams_8wekyb3d8bbwe')) { Open-User 'shell:AppsFolder\MSTeams_8wekyb3d8bbwe!MSTeams' }
else { $up = Join-Path $env:LOCALAPPDATA 'Microsoft\Teams\Update.exe'; if (Test-Path -LiteralPath $up) { [void](Start-AsUser $up '--processStart "Teams.exe"') } }
`)},
	{ID: "of_meet_mic", Profilo: true, Name: "In riunione non mi sentono", Desc: "Toglie il muto al microfono e alza il volume se è troppo basso, controlla che Windows non blocchi il microfono a Teams, Zoom e Meet e, solo se non lo vede, riavvia l'audio.", Level: 0, Minutes: 0.3, Timeout: 3 * time.Minute, Script: ofs(`
$n = Restart-BadDevices 'AudioEndpoint|MEDIA'
if (Use-Audio) {
  $st = [TassoAudio]::State(1, 2)
  if (-not $st) {
    if ($TassoAdmin) {
      Say 'Windows non vede il microfono: riavvio l''audio di Windows (si ferma per un secondo, anche nelle chiamate)...'
      # 3.3.3: con un tempo massimo (Restart-Service può restare appeso)
      [void](Restart-ServiceLimited @('AudioEndpointBuilder') 30)
      Start-ServiceQuick @('Audiosrv')
      for ($i = 0; $i -lt 4 -and -not $st; $i++) { Start-Sleep -Seconds 1; $st = [TassoAudio]::State(1, 2) }
    } else { Say 'L''audio di Windows lo può riavviare solo un amministratore: prova a staccare e riattaccare il dispositivo, o riavvia il PC.' }
  }
  if (-not $st) { Say 'Windows non vede nessun microfono: collega le cuffie o il microfono (se è USB prova un''altra porta).' }
  else {
    $pa = $st.Split('|')
    $fixOk = [TassoAudio]::Fix(1, 2, 0.3, 0.8); [void][TassoAudio]::Fix(1, 0, 0.3, 0.8)
    # 3.3.3: "l'ho riacceso / alzato" solo se Fix è riuscito e rileggendo è vero
    $pd = @([string][TassoAudio]::State(1, 2) -split '\|')
    if ($fixOk -and $pd.Count -eq 2 -and $pd[0] -eq '0' -and [int]$pd[1] -ge 30) {
      if ($pa[0] -eq '1') { Say 'Il microfono era IN MUTO in Windows: l''ho riacceso.' }
      if ([int]$pa[1] -lt 30) { Say ('Il volume del microfono era al ' + $pa[1] + '%: l''ho alzato all''80%.') }
    } elseif ($pa[0] -eq '1' -or [int]$pa[1] -lt 30) { Say 'Non sono riuscito a sistemare il microfono (muto o volume troppo basso): fallo tu da Impostazioni > Sistema > Audio > Input.' }
  }
}
$pv = Get-Privacy 'microphone'
if ($pv.pc -eq 'Deny' -or $pv.all -eq 'Deny' -or $pv.desk -eq 'Deny') { Say 'ATTENZIONE: Windows blocca il microfono ai programmi. Ti apro l''impostazione: accendi "Accesso al microfono" e "Consenti alle app desktop di accedere al microfono".'; Open-User 'ms-settings:privacy-microphone' }
else { Say 'Windows lascia usare il microfono ai programmi: ok.' }
if ($TassoUfficio) { Say 'Ultimo controllo da fare tu: nel programma della riunione (Teams: Impostazioni > Dispositivi; Zoom: Impostazioni > Audio) scegli il microfono giusto e controlla che il pulsante del microfono non sia barrato. Molte cuffie hanno anche un tasto muto sul filo.' }
else { Say 'Ultimo controllo da fare tu: nel programma della chiamata (Discord: Impostazioni > Voce e video) o nelle opzioni audio del gioco scegli il microfono giusto e controlla che il pulsante del microfono non sia barrato. Molte cuffie hanno anche un tasto muto sul filo.' }
`)},
	{ID: "of_meet_cam", Profilo: true, Name: "La webcam non va", Desc: "Ti dice se la webcam è già usata da un altro programma, la riaccende se era spenta, riavvia il servizio della fotocamera e controlla la privacy.", Level: 0, Minutes: 0.3, Timeout: 3 * time.Minute, Script: ofs3(`
# Solo chi la usa ADESSO (uso iniziato dopo l'accensione e programma ancora aperto): Windows lascia
# voci "mai finite" di programmi chiusi da giorni (Get-CapUse, steps_office3.go).
$busy = @(Get-CapUse 'webcam' | Where-Object { $_.Now } | ForEach-Object { $_.Name })
if ($busy.Count) { Say ('La webcam la sta usando: ' + (($busy | Select-Object -Unique) -join ', ') + '. Chiudi quel programma (una sola app alla volta può usare la webcam), poi riprova.') }
$off = @(Get-CimInstance Win32_PnPEntity -ErrorAction SilentlyContinue | Where-Object { $_.PNPClass -match '^(Camera|Image)$' -and $_.ConfigManagerErrorCode -eq 22 })
# 3.3.3: "riaccesa" solo se rileggendo la webcam risulta OK
foreach ($d in $off) { $id = [string]$d.PNPDeviceID; if ($id -match '^[A-Za-z0-9\\&_.{}#\- ]{3,300}$') { if (-not $TassoAdmin) { Say ('La webcam è disattivata in Windows (' + $d.Name + '): la può riaccendere solo un amministratore.'); continue }; [void](Run-Hidden 'pnputil.exe' ('/enable-device "' + $id + '"')); Start-Sleep -Seconds 1; $ri = Get-PnpDevice -InstanceId $id -ErrorAction SilentlyContinue; if ($ri -and [string]$ri.Status -eq 'OK') { Say ('La webcam era disattivata in Windows: riaccesa (' + $d.Name + '). Per spegnerla di nuovo: Gestione dispositivi > Fotocamere > tasto destro > Disabilita.') } else { Say ('La webcam è disattivata in Windows (' + $d.Name + '): non sono riuscito a riaccenderla. Riavvia il PC e riprova; se resta spenta: Gestione dispositivi > Fotocamere > tasto destro > Abilita dispositivo.') } } }
if (-not $TassoAdmin) { Say 'Il servizio della fotocamera lo può riavviare solo un amministratore: controllo il resto.' }
else {
  Say 'Riavvio il servizio della fotocamera di Windows...'
  [void](Restart-ServiceLimited @('FrameServer') 30)  # 3.3.3: con un tempo massimo
}
$n = Restart-BadDevices '^(Camera|Image)$'
[void](Run-Hidden 'pnputil.exe' '/scan-devices')
$cams = @(Get-PnpDevice -PresentOnly -ErrorAction SilentlyContinue | Where-Object { [string]$_.Class -match '^(Camera|Image)$' -and $_.FriendlyName -notmatch 'Scanner' -and $_.FriendlyName -cnotmatch '\bIR\b' })  # G6-12
if ($cams.Count) { Say ('Webcam trovate: ' + (($cams | ForEach-Object { $_.FriendlyName }) -join ', ') + '.') } else { Say 'Windows non vede nessuna webcam. Sul portatile cerca un tasto con la telecamera barrata (spesso F8 o F10) o una tendina scorrevole sopra lo schermo.' }
$pv = Get-Privacy 'webcam'
if ($pv.pc -eq 'Deny' -or $pv.all -eq 'Deny' -or $pv.desk -eq 'Deny') { Say 'ATTENZIONE: Windows blocca la webcam ai programmi. Ti apro l''impostazione: accendi "Accesso alla fotocamera" e "Consenti alle app desktop".'; Open-User 'ms-settings:privacy-webcam' }
if ($TassoUfficio) { Say 'Nel programma della riunione scegli la webcam giusta (Teams: Impostazioni > Dispositivi > Fotocamera).' }
else { Say 'Nel programma che usa la webcam scegli quella giusta (Discord: Impostazioni > Voce e video > Fotocamera).' }
`)},
	{ID: "of_meet_bt", Name: "Le cuffie Bluetooth non si collegano", Desc: "Riavvia il Bluetooth e i suoi servizi audio. Ti spiega anche perché in chiamata le cuffie Bluetooth si sentono peggio.", Level: 0, Minutes: 0.3, Timeout: 3 * time.Minute, Script: ofs(`
$radio = @(Get-PnpDevice -Class Bluetooth -PresentOnly -ErrorAction SilentlyContinue)
if (-not $radio.Count) { Say 'Questo PC non ha il Bluetooth acceso o non ce l''ha. Sul portatile controlla che la Modalità aereo sia spenta (centro notifiche in basso a destra).'; Open-User 'ms-settings:bluetooth'; return }
if (-not $TassoAdmin) { Say 'Il Bluetooth lo può riavviare solo un amministratore: controllo il resto.' }
else {
  Say 'Riavvio il Bluetooth: mouse, tastiere e cuffie Bluetooth si staccano per qualche secondo e poi si ricollegano da sole.'
  foreach ($s in @('bthserv', 'BTAGService', 'BthAvctpSvc')) { $sv = Get-Service -Name $s -ErrorAction SilentlyContinue; if ($sv -and $sv.StartType -ne 'Disabled') { [void](Restart-ServiceLimited @($s) 30) } }  # 3.3.3: con un tempo massimo
}
$n = Restart-BadDevices 'Bluetooth|AudioEndpoint|MEDIA'
[void](Run-Hidden 'pnputil.exe' '/scan-devices')
if (-not $TassoAdmin) { Say 'Se le cuffie non si collegano: tienile vicine al PC, spegnile e riaccendile. Se ancora niente, in Impostazioni > Bluetooth rimuovile e riabbinale (tasto di abbinamento premuto qualche secondo).' }
else { Say 'Fatto. Se le cuffie non si collegano: tienile vicine al PC, spegnile e riaccendile. Se ancora niente, in Impostazioni > Bluetooth rimuovile e riabbinale (tasto di abbinamento premuto qualche secondo).' }
Say 'Da sapere: in chiamata le cuffie Bluetooth passano in modalità "vivavoce" per usare il loro microfono e la musica si sente peggio. È normale per il Bluetooth: per un audio migliore usa le cuffie con la chiavetta USB o con il filo.'
Open-User 'ms-settings:bluetooth'
`)},
	{ID: "of_meet_speaker", Name: "Non sento gli altri in riunione", Desc: "Toglie il muto alle casse e alza il volume se è troppo basso, riavvia l'audio solo se Windows non le vede e ti dice dove scegliere le cuffie giuste.", Level: 0, Minutes: 0.3, Timeout: 3 * time.Minute, Script: ofs(`
$n = Restart-BadDevices 'AudioEndpoint|MEDIA'
if (Use-Audio) {
  $st = [TassoAudio]::State(0, 0)
  if (-not $st) {
    if ($TassoAdmin) {
      Say 'Windows non vede casse o cuffie: riavvio l''audio di Windows (si ferma per un secondo)...'
      # 3.3.3: con un tempo massimo (Restart-Service può restare appeso)
      [void](Restart-ServiceLimited @('AudioEndpointBuilder') 30)
      Start-ServiceQuick @('Audiosrv')
      for ($i = 0; $i -lt 4 -and -not $st; $i++) { Start-Sleep -Seconds 1; $st = [TassoAudio]::State(0, 0) }
    } else { Say 'L''audio di Windows lo può riavviare solo un amministratore: prova a staccare e riattaccare il dispositivo, o riavvia il PC.' }
  }
  if (-not $st) { Say 'Windows non vede casse o cuffie: collegale (se sono USB prova un''altra porta).' }
  else {
    $pa = $st.Split('|')
    $fixOk = [TassoAudio]::Fix(0, 0, 0.15, 0.5); [void][TassoAudio]::Fix(0, 2, 0.15, 0.5)
    # 3.3.3: "le ho riaccese / alzato" solo se Fix è riuscito e rileggendo è vero
    $pd = @([string][TassoAudio]::State(0, 0) -split '\|')
    if ($fixOk -and $pd.Count -eq 2 -and $pd[0] -eq '0' -and [int]$pd[1] -ge 15) {
      if ($pa[0] -eq '1') { Say 'Le casse erano IN MUTO: le ho riaccese.' }
      if ([int]$pa[1] -lt 15) { Say ('Il volume era al ' + $pa[1] + '%: l''ho alzato al 50%.') }
    } elseif ($pa[0] -eq '1' -or [int]$pa[1] -lt 15) { Say 'Non sono riuscito a sistemare le casse (muto o volume troppo basso): fallo tu dall''icona del volume, vicino all''orologio.' }
  }
}
$outs = @(Get-PnpDevice -Class AudioEndpoint -PresentOnly -Status OK -ErrorAction SilentlyContinue | Where-Object { $_.FriendlyName -notmatch '\b(Microfono|Microfoni|Microphone|Mic)\b|Line In|Ingresso' })
if ($outs.Count -gt 1) { Say ('Uscite audio collegate: ' + (($outs | ForEach-Object { $_.FriendlyName }) -join ', ') + '. Se il suono va in quella sbagliata, scegli quella giusta nella finestra che ti apro (Uscita).') }
Open-User 'ms-settings:sound'
if ($TassoUfficio) { Say 'Nel programma della riunione controlla anche l''altoparlante scelto (Teams: Impostazioni > Dispositivi > Altoparlante).' }
else { Say 'Nel programma della chiamata e nel gioco controlla anche l''uscita audio scelta (Discord: Impostazioni > Voce e video > Dispositivo di uscita).' }
`)},

	// ---------- Rete, Wi-Fi e VPN ----------
	{ID: "of_wifi_drop", Name: "Il Wi-Fi si stacca spesso", Desc: "Impedisce a Windows di spegnere il Wi-Fi per risparmiare energia (la causa più comune) e ti dice quanto è forte il segnale.", Level: 0, Minutes: 0.3, Timeout: 3 * time.Minute, Script: ofs(undoCmdPS + `
$wl = @(Get-NetAdapter -Physical -ErrorAction SilentlyContinue | Where-Object { $_.PhysicalMediaType -match '802\.11|Wireless' -or $_.InterfaceDescription -match 'Wi-?Fi|Wireless|WLAN|802\.11' })
if (-not $wl.Count) { Say 'Non trovo una scheda Wi-Fi su questo PC.'; return }
$todo = @()
foreach ($a in $wl) {
  $pm = Get-NetAdapterPowerManagement -Name $a.Name -ErrorAction SilentlyContinue
  # 3.3.3: senza permessi Windows non lo lascia cambiare: lo dico, invece di dare la colpa al driver
  if ($pm -and [string]$pm.AllowComputerToTurnOffDevice -eq 'Enabled' -and -not $TassoAdmin) { Say ($a.Name + ': Windows può spegnerla per risparmiare energia, e cambiarlo lo può fare solo un amministratore.') }
  elseif ($pm -and [string]$pm.AllowComputerToTurnOffDevice -eq 'Enabled') { $todo += $a }
  else { Say ($a.Name + ': il risparmio energetico non la spegne, ok.') }
}
# V1 (3.3.3): prima di cambiare salvo com'era in un file (doppio clic e torna così). Senza file non cambio.
# I nomi con " o % non stanno bene in un file .cmd: quelle schede le lascio come sono.
$bad = @($todo | Where-Object { [string]$_.Name -match '["%]' })
foreach ($a in $bad) { Say ($a.Name + ': Windows può spegnerla per risparmiare energia. Per cambiarlo: Gestione dispositivi > scheda Wi-Fi > Risparmio energia.') }
$todo = @($todo | Where-Object { [string]$_.Name -notmatch '["%]' })
if ($todo.Count) {
  $cmds = @($todo | ForEach-Object { 'powershell.exe -NoProfile -Command "$p = Get-NetAdapterPowerManagement -Name ''' + ([string]$_.Name -replace "(['‘’‚‛])", '$1$1') + '''; $p.AllowComputerToTurnOffDevice = ''Enabled''; $p | Set-NetAdapterPowerManagement"' })
  $u = New-UndoCmd $cmds 'wifi-risparmio' 'Risparmio energetico del Wi-Fi rimesso come prima.'
  if (-not $u) { Say 'Non sono riuscito a salvare com''era il risparmio energetico del Wi-Fi, quindi non lo cambio.' }
  else {
    $fatto = $false
    foreach ($a in $todo) {
      try {
        # 3.3.5: è una proprietà dell'oggetto, non un parametro del comando (prima falliva sempre e dava la colpa al driver)
        $pm = Get-NetAdapterPowerManagement -Name $a.Name -ErrorAction Stop
        $pm.AllowComputerToTurnOffDevice = 'Disabled'
        $pm | Set-NetAdapterPowerManagement -ErrorAction Stop
        # "fatto" solo se rileggendo è cambiato davvero
        if ([string](Get-NetAdapterPowerManagement -Name $a.Name -ErrorAction SilentlyContinue).AllowComputerToTurnOffDevice -ne 'Enabled') { Say ($a.Name + ': Windows non può più spegnerla per risparmiare energia.'); $fatto = $true }
        else { Say ($a.Name + ': il driver non mi lascia cambiare il risparmio energetico.') }
      } catch { Say ($a.Name + ': il driver non mi lascia cambiare il risparmio energetico.') }
    }
    if ($fatto) { Say-UndoCmd $u } else { Remove-Safe $u }  # H04 (3.3.3): niente file "per tornare" se non è cambiato niente
  }
}
$wiL = @(netsh wlan show interfaces); $wi = $wiL -join "§"
# F10-2: come in Salute (B11): il segnale è la sola riga "nome : NN%" che non è l'SSID, in ogni lingua di Windows.
$sig = ''; foreach ($ln in $wiL) { if ([string]$ln -match '^\s*([^:]+?)\s*:\s*(\d+)\s*%\s*$' -and $Matches[1] -notmatch 'SSID') { $sig = $Matches[2]; break } }
$ssid = ''; if ($wi -match '§\s*SSID\s*:\s*([^§]+)') { $ssid = $Matches[1].Trim() }
if ($sig) {
  Say ('Collegato a "' + $ssid + '" con segnale al ' + $sig + '%.')
  if ([int]$sig -lt 50) { Say 'Il segnale è debole: è questo che fa staccare il Wi-Fi. Avvicinati al router o al ripetitore; se puoi, usa il cavo di rete.' }
}
$drv = @($wl | Where-Object { $_.DriverDate -and ([datetime]$_.DriverDate) -lt (Get-Date).AddYears(-3) })
if ($drv.Count) { Say 'Il driver del Wi-Fi ha più di 3 anni: aggiornalo da "Driver di tutto il PC" qui sotto.' }
Say 'Fatto. Se si stacca ancora: spegni il router 30 secondi e riaccendilo.'
`)},
	{ID: "of_wifi_conn", Name: "Il Wi-Fi non si collega", Desc: "Riaccende la scheda Wi-Fi se è spenta, riavvia il servizio del Wi-Fi e la scheda. Le reti e le password salvate restano.", Level: 0, Minutes: 0.4, Timeout: 4 * time.Minute, Script: ofs(`
$wl = @(Get-NetAdapter -Physical -ErrorAction SilentlyContinue | Where-Object { $_.PhysicalMediaType -match '802\.11|Wireless' -or $_.InterfaceDescription -match 'Wi-?Fi|Wireless|WLAN|802\.11' })
if (-not $wl.Count) { Say 'Non trovo una scheda Wi-Fi: forse è disattivata in Gestione dispositivi o sul portatile c''è un tasto Wi-Fi spento.'; [void](Run-Hidden 'pnputil.exe' '/scan-devices'); return }
foreach ($a in $wl) {
  if ([string]$a.Status -ne 'Disabled') { continue }
  Enable-NetAdapter -Name $a.Name -Confirm:$false -ErrorAction SilentlyContinue
  # "riaccesa" solo se, rileggendo, non è più spenta (senza permessi Windows non la riaccende)
  if ([string](Get-NetAdapter -Name $a.Name -ErrorAction SilentlyContinue).Status -ne 'Disabled') { Say ($a.Name + ' era spenta: riaccesa.') }
  else { Say ($a.Name + ' è spenta in Windows: la può riaccendere solo un amministratore (o il tasto Wi-Fi del portatile).') }
}
if ($TassoAdmin) {
  Say 'Riavvio il servizio del Wi-Fi e la scheda (qualche secondo senza internet)...'
  [void](Restart-ServiceLimited @('WlanSvc') 30)  # 3.3.3: con un tempo massimo
  foreach ($a in $wl) { Restart-NetAdapter -Name $a.Name -Confirm:$false -ErrorAction SilentlyContinue }
  Start-Sleep -Seconds 8
} else { Say 'Il servizio del Wi-Fi lo può riavviare solo un amministratore: controllo il resto.' }
$up = @(Get-NetAdapter -Physical -ErrorAction SilentlyContinue | Where-Object { ($_.PhysicalMediaType -match '802\.11|Wireless' -or $_.InterfaceDescription -match 'Wi-?Fi|Wireless|WLAN|802\.11') -and [string]$_.Status -eq 'Up' })
if ($up.Count) { Say 'Il Wi-Fi è collegato.'; if (Test-Portale) { Say 'Questo Wi-Fi chiede di accedere da una sua pagina (hotel, treno, aeroporto): apri il browser e accedi. Tasso non cambia la rete.' } elseif (Test-Internet) { Say 'E internet funziona.' } else { Say 'Il Wi-Fi è collegato ma internet non va: usa "Internet non va" o riavvia il router.' } }
else {
  $rs = $null; try { $rs = (Get-ItemProperty -LiteralPath 'HKLM:\SYSTEM\CurrentControlSet\Control\RadioManagement\SystemRadioState' -ErrorAction Stop).'(default)' } catch {}
  if ($rs -eq 1) { Say 'La MODALITÀ AEREO è accesa: spegnila dal centro notifiche in basso a destra.' }
  Say 'Non è ancora collegato. Ti apro le reti Wi-Fi: scegli la tua e inserisci la password. Se la password è cambiata: tasto destro sulla rete > "Non memorizzare" e ricollegati.'
  Open-User 'ms-settings:network-wifi'
}
`)},
	{ID: "of_vpn", SoloAdmin: true, Name: "La VPN non si collega", Desc: "Riavvia i servizi di Windows per le VPN e quelli del programma VPN dell'ufficio (FortiClient, GlobalProtect, Cisco...), e rimette l'ora giusta.", Level: 0, Minutes: 0.5, Timeout: 4 * time.Minute, Script: ofs(`
if (-not (Test-Internet)) { Say 'Internet non funziona: senza internet la VPN non può collegarsi. Usa prima "Internet non va".'; return }
Say 'Riavvio i servizi di Windows per le VPN...'
foreach ($s in @('RasMan', 'IKEEXT', 'PolicyAgent', 'SstpSvc')) { $sv = Get-Service -Name $s -ErrorAction SilentlyContinue; if ($sv -and $sv.StartType -ne 'Disabled') { [void](Restart-ServiceLimited @($s) 20) } }  # 3.3.3: con un tempo massimo (riaccende anche se era fermo)
$vend = @{ 'FortiClient' = 'FA_Scheduler|FortiClient|fortishield'; 'GlobalProtect' = 'PanGPS'; 'Cisco AnyConnect / Secure Client' = 'vpnagent|csc_vpnagent'; 'OpenVPN' = 'OpenVPNService|ovpnconnect|agent_ovpnconnect'; 'WireGuard' = 'WireGuardManager'; 'Check Point' = 'TracSrvWrapper'; 'SonicWall' = 'SWGVpnClient|NEGui'; 'Pulse / Ivanti' = 'JuniperAccessService|PulseSecureService' }
foreach ($v in $vend.Keys) {
  foreach ($sv in @(Get-Service -ErrorAction SilentlyContinue | Where-Object { $_.Name -match ('^(' + $vend[$v] + ')$') })) {
    if ($sv.StartType -eq 'Disabled') { continue }
    if ($sv.Status -ne 'Running') {
      Start-Service -Name $sv.Name -ErrorAction SilentlyContinue
      # "ripartire" solo se, rileggendo, è acceso davvero
      if ([string](Get-Service -Name $sv.Name -ErrorAction SilentlyContinue).Status -eq 'Running') { Say ($v + ': il suo servizio era fermo, l''ho fatto ripartire.') }
      else { Say ($v + ': il suo servizio è fermo e non riparte. Riavvia il PC; se resta fermo, chiedi all''assistenza (IT).') }
    } else { Say ($v + ': il servizio è acceso.') }
  }
}
Say 'Rimetto l''ora giusta (con l''ora sbagliata la VPN rifiuta il collegamento)...'
Start-Service -Name W32Time -ErrorAction SilentlyContinue
[void](Run-Hidden 'w32tm.exe' '/resync /force')
Clear-DnsClientCache
$vp = @(Get-VpnConnection -ErrorAction SilentlyContinue) + @(Get-VpnConnection -AllUserConnection -ErrorAction SilentlyContinue)
# G6-17: lo stato in italiano (Windows lo dà in inglese)
foreach ($c in $vp) { if ($c) { $stato = @{ Connected = 'collegata'; Disconnected = 'non collegata'; Connecting = 'si sta collegando' }[[string]$c.ConnectionStatus]; if (-not $stato) { $stato = [string]$c.ConnectionStatus }; Say ('VPN di Windows "' + $c.Name + '": ' + $stato) } }
Say 'Ora riprova a collegarti. Se la VPN dice "password o certificato non validi", la password potrebbe essere scaduta: chiedi all''assistenza (IT) dell''ufficio.'
`)},
	{ID: "of_vpn_dns", Name: "Con la VPN i siti dell'ufficio non si aprono", Desc: "Svuota la memoria degli indirizzi (DNS), registra di nuovo il PC nella rete e ti mostra quali server DNS sta usando.", Level: 0, Minutes: 0.3, Timeout: 3 * time.Minute, Script: ofs(`
# Con l'account normale Windows svuota la memoria (flushdns) ma non registra di nuovo il PC (/registerdns vuole i permessi):
# la frase dice solo quello che si fa davvero.
if ($TassoAdmin) { Say 'Svuoto la memoria degli indirizzi (DNS) e registro di nuovo il PC nella rete...' } else { Say 'Svuoto la memoria degli indirizzi internet (DNS)...' }
Clear-DnsClientCache -ErrorAction SilentlyContinue
[void](Run-Hidden 'ipconfig.exe' '/flushdns')
if ($TassoAdmin) { [void](Run-Hidden 'ipconfig.exe' '/registerdns') }
foreach ($d in @(Get-DnsClientServerAddress -AddressFamily IPv4 -ErrorAction SilentlyContinue | Where-Object { $_.ServerAddresses.Count -gt 0 })) { Say ($d.InterfaceAlias + ': DNS ' + ($d.ServerAddresses -join ', ')) }
$hosts = Join-Path $env:SystemRoot 'System32\drivers\etc\hosts'
# Le righe di Docker Desktop (host.docker.internal...) le scrive Docker da solo: non sono "scritte a mano".
$lines = @(Get-Content -LiteralPath $hosts -ErrorAction SilentlyContinue | Where-Object { $_ -match '^\s*\d' -and $_ -notmatch '\.docker\.internal\b' })
if ($lines.Count) { Say ('Nel file "hosts" ci sono ' + $lines.Count + ' indirizzi scritti a mano: possono mandare i siti nel posto sbagliato. Se non li ha messi l''ufficio, falli controllare.') }
Say 'Fatto. Con la VPN accesa riprova il sito dell''ufficio usando il suo nome completo (es. intranet.azienda.it). Se ancora non va, scollega e ricollega la VPN.'
`)},
	{ID: "of_netdrive", Profilo: true, Name: "Le unità di rete hanno la X rossa", Desc: "Controlla le unità di rete (Z:, S:...) una per una, ti dice quali server rispondono e apre quelle raggiungibili per ricollegarle.", Level: 0, Minutes: 0.4, Timeout: 4 * time.Minute, Script: ofs(`
foreach ($s in @('LanmanWorkstation', 'Dnscache')) { $sv = Get-Service -Name $s -ErrorAction SilentlyContinue; if ($sv -and $sv.Status -ne 'Running' -and $sv.StartType -ne 'Disabled') { Start-Service -Name $s -ErrorAction SilentlyContinue } }
$maps = @(Get-ChildItem -LiteralPath 'HKCU:\Network' -ErrorAction SilentlyContinue)
if (-not $maps.Count) { Say 'Su questo PC non ci sono unità di rete salvate (lettere tipo Z: collegate a una cartella dell''ufficio).'; return }
$bad = 0
foreach ($m in $maps) {
  $rp = ''; try { $rp = [string](Get-ItemProperty -LiteralPath $m.PSPath -Name RemotePath -ErrorAction Stop).RemotePath } catch {}
  if (-not $rp) { continue }
  $L = $m.PSChildName.ToUpper() + ':'
  $srv = ''; if ($rp -match '^\\\\([^\\]+)') { $srv = $Matches[1] }
  if ($srv -and (Test-Tcp $srv 445 2500)) {
    Say ($L + ' (' + $rp + '): il server risponde. La apro per ricollegarla.')
    Open-User ($L + '\')
    if (-not (Test-Path -LiteralPath $rp)) { Say ('Se ' + $L + ' chiede la password o dice "accesso negato", potrebbe essere cambiata la password: usa "La cartella di rete chiede sempre la password".') }
  } else { Say ($L + ' (' + $rp + '): il server NON risponde. Sei collegato alla rete dell''ufficio (o alla VPN se sei fuori)?'); $bad++ }
}
if ($bad -eq 0) { Say 'Tutte le unità sono raggiungibili.' } else { Say 'Quando sei di nuovo collegato alla rete dell''ufficio, apri "Questo PC" e fai doppio clic sulle unità per ricollegarle.' }
`)},
	{ID: "of_netpwd", Profilo: true, Name: "La cartella di rete chiede sempre la password", Desc: "Ti mostra le password salvate per i server dell'ufficio e ti apre il posto dove sistemarle. La password nuova la scrivi tu.", Level: 0, Minutes: 0.2, Timeout: 2 * time.Minute, Script: ofs(`
$list = (cmdkey /list) -join "§"
$tg = @(); foreach ($m in [regex]::Matches($list, '(?:^|§)[^§:]*:\s*Domain:target=([^§]+)')) { $tg += $m.Groups[1].Value.Trim() }
if ($tg.Count) { Say ('Password di Windows salvate per questi server: ' + ($tg -join ', ') + '. Se hai cambiato la password del lavoro, quella salvata è vecchia: va aggiornata.') }
else { Say 'In Windows non c''è nessuna password salvata per i server dell''ufficio.' }
Say 'Ti apro "Gestione credenziali" > Credenziali di Windows. Per sistemare: apri il server giusto > Modifica, scrivi la password nuova e salva. Se non c''è: "Aggiungi credenziale di Windows", indirizzo del server (es. \\server), utente nella forma DOMINIO\nome.'
if (-not (Start-AsUser (Join-Path $env:SystemRoot 'System32\control.exe') '/name Microsoft.CredentialManager')) { Say 'Non sono riuscito ad aprirla da qui: cerca "Gestione credenziali" nel menu Start.' }  # 3.3.3
`)},
	{ID: "of_proxy", Profilo: true, Name: "Internet c'è ma i siti non si aprono", Desc: "Controlla il \"proxy\" (un passaggio obbligato per internet): se è rimasto quello di un programma tolto e non funziona, lo spegne (con copia di sicurezza).", Level: 0, Minutes: 0.3, Timeout: 3 * time.Minute, Script: ofs(`
$k = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Internet Settings'
$ip = Get-ItemProperty -LiteralPath $k -ErrorAction SilentlyContinue
$on = [int]$ip.ProxyEnable; $srv = [string]$ip.ProxyServer; $pac = [string]$ip.AutoConfigURL
if (-not $on -and -not $pac) { Say 'Nessun proxy impostato: internet va diretto, ok.' }
$proxyMorto = $false
if ($on -and $srv) {
  $first = (($srv -split ';')[0] -replace '^[a-z]+=', '' -replace '^\w+://', '').TrimEnd('/')  # 3.3.5: anche "http://proxy:8080"
  $h = $first; $port = 80; if ($first -match '^(.+):(\d+)$') { $h = $Matches[1]; $port = [int]$Matches[2] }
  $ok = Test-Tcp $h $port
  if ($ok) { Say ('Proxy acceso (' + $srv + ') e funziona: probabilmente lo usa l''ufficio, lo lascio.') }
  elseif ($h -match '^(127\.0\.0\.1|localhost|::1)$') {
    $b = Backup-Reg 'HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings' 'proxy'
    if ($b) {
      Set-ItemProperty -LiteralPath $k -Name ProxyEnable -Value 0 -Type DWord
      $ck = $k + '\Connections'
      $bl = $null; try { $bl = (Get-ItemProperty -LiteralPath $ck -Name DefaultConnectionSettings -ErrorAction Stop).DefaultConnectionSettings } catch {}
      if ($bl -and $bl.Length -gt 8) { $bl[8] = $bl[8] -band 0xFD; Set-ItemProperty -LiteralPath $ck -Name DefaultConnectionSettings -Value $bl -Type Binary -ErrorAction SilentlyContinue }
      try { Add-Type -Namespace TassoNet -Name WI -MemberDefinition '[DllImport("wininet.dll")] public static extern bool InternetSetOption(IntPtr h, int o, IntPtr b, int l);' -ErrorAction Stop; [void][TassoNet.WI]::InternetSetOption([IntPtr]::Zero, 39, [IntPtr]::Zero, 0); [void][TassoNet.WI]::InternetSetOption([IntPtr]::Zero, 37, [IntPtr]::Zero, 0) } catch {}
      # G6-5: "spento" solo se Windows l'ha scritto davvero
      $pe = $null; try { $pe = (Get-ItemProperty -LiteralPath $k -Name ProxyEnable -ErrorAction Stop).ProxyEnable } catch {}
      if ($null -ne $pe -and [int]$pe -eq 0) { Say ('C''era un proxy rimasto da un programma (' + $srv + ') che non funziona più: spento. Copia di sicurezza: ' + $b) }
      else { $proxyMorto = $true; Say ('C''è un proxy rimasto da un programma (' + $srv + ') che non funziona più, ma Windows non me l''ha lasciato spegnere. Spegnilo tu in Impostazioni > Rete > Proxy (te lo apro).'); Open-User 'ms-settings:network-proxy' }
    }
    # G6-5: copia non riuscita = non lo spengo, ma lo dico (prima Tasso taceva e dava la colpa al sito)
    else { $proxyMorto = $true; Say ('C''è un proxy rimasto da un programma (' + $srv + ') che non funziona più, ma non sono riuscito a fare la copia di sicurezza, quindi non lo spengo. Spegnilo tu in Impostazioni > Rete > Proxy (te lo apro).'); Open-User 'ms-settings:network-proxy' }
  } else { $proxyMorto = $true; Say ('Proxy acceso (' + $srv + ') ma NON risponde. Se sei fuori ufficio è normale (funziona solo lì): chiedi all''assistenza (IT) se puoi spegnerlo in Impostazioni > Rete > Proxy.'); Open-User 'ms-settings:network-proxy' }
}
if ($pac) { Say ('Configurazione automatica del proxy: ' + $pac + '. La imposta di solito l''ufficio.') }
# Con un proxy, netsh scrive righe "etichetta : valore" (la prima è il server); senza, solo una frase: niente parole fisse.
$wh = ''; foreach ($ln in @(netsh winhttp show proxy)) { if ([string]$ln -match '^\s*[^:]+?\s*:\s*(\S+)\s*$') { $wh = $Matches[1]; break } }
if ($wh) { Say ('Proxy di sistema (per Windows Update e app): ' + $wh) }
Clear-DnsClientCache
# Il proxy che non risponde resta acceso: i browser passano da lì, anche se la prova diretta va.
if ($proxyMorto) { if (Test-Internet) { Say 'Il PC raggiunge internet senza proxy: i siti non si aprono per il proxy che non risponde (vedi sopra).' } else { Say 'Il PC non raggiunge internet: usa "Internet non va".' } }
elseif (Test-Internet) { Say 'Il PC raggiunge internet. Se un solo sito non si apre, il problema è di quel sito: prova da un''altra rete o più tardi.' } else { Say 'Il PC non raggiunge internet: usa "Internet non va".' }
`)},

	// ---------- Schermo, tastiera e periferiche ----------
	{ID: "of_second_screen", Name: "Il secondo schermo è nero", Desc: "Fa ricercare gli schermi collegati e mette \"Estendi\" (come Win+P), così il secondo monitor si accende accanto al primo.", Level: 0, Minutes: 0.2, Timeout: 2 * time.Minute, Script: ofs(`
[void](Run-Hidden 'pnputil.exe' '/scan-devices')
Start-Sleep -Seconds 2
$mon = @(Get-CimInstance -Namespace root\wmi -ClassName WmiMonitorBasicDisplayParams -ErrorAction SilentlyContinue | Where-Object { $_.Active })
Say ('Schermi che Windows vede: ' + $mon.Count + '.')
if ($mon.Count -lt 2) { Say 'Windows vede un solo schermo: controlla che il secondo sia acceso, che il cavo sia ben attaccato alle due parti e che sul monitor sia scelto l''ingresso giusto (tasto "Input" o "Source": HDMI, DisplayPort...).' }
if (Use-Display) {
  $r = [TassoDisplay]::Topology(4)
  if ($r -eq 0) { Say 'Messo "Estendi": il desktop continua sul secondo schermo.'; Say 'Per tornare come prima: premi Win + P e scegli quello che avevi (per esempio Duplica).' } else { Say 'Windows non ha accettato "Estendi": premi Win + P e scegli Estendi.' }
}
Say 'Se gli schermi sono "al contrario" (il mouse esce dal lato sbagliato): Impostazioni > Schermo, trascina i riquadri 1 e 2 come sono sulla scrivania. Te lo apro.'
Open-User 'ms-settings:display'
`)},
	{ID: "of_projector", Name: "Il proiettore o la TV non mostrano niente", Desc: "Mette \"Duplica\" (come Win+P): il proiettore o la TV mostrano lo stesso schermo del portatile.", Level: 0, Minutes: 0.2, Timeout: 2 * time.Minute, Script: ofs(`
[void](Run-Hidden 'pnputil.exe' '/scan-devices')
Start-Sleep -Seconds 2
$mon = @(Get-CimInstance -Namespace root\wmi -ClassName WmiMonitorBasicDisplayParams -ErrorAction SilentlyContinue | Where-Object { $_.Active })
if ($mon.Count -lt 2) { Say 'Windows non vede il proiettore: controlla il cavo (HDMI) e che sul proiettore sia scelto l''ingresso giusto. Con gli adattatori USB-C prova a staccarlo e riattaccarlo.' }
if (Use-Display) {
  $r = [TassoDisplay]::Topology(2)
  if ($r -eq 0) { Say 'Messo "Duplica": il proiettore mostra lo stesso schermo del PC.' } else { Say 'Windows non ha accettato "Duplica": premi Win + P e scegli Duplica.' }
}
Say 'Se l''immagine è tagliata o piccola, Windows usa la risoluzione più adatta a tutti e due: per le presentazioni va bene così. Per tornare a uno schermo solo: Win + P > "Solo schermo PC".'
`)},
	{ID: "of_rotated", Name: "Lo schermo è girato", Desc: "Rimette dritti gli schermi girati di lato o sottosopra (succede premendo per sbaglio Ctrl+Alt+frecce).", Level: 0, Minutes: 0.2, Timeout: 2 * time.Minute, Script: ofs(`
if (-not (Use-Display)) { Say 'Non riesco a parlare con lo schermo: usa Impostazioni > Schermo > Orientamento > Orizzontale.'; Open-User 'ms-settings:display'; return }
$r = [TassoDisplay]::Straighten()
if ($r) { Say ('Schermo rimesso dritto (' + ($r.TrimEnd(';') -replace '\\\\\.\\', '' -replace ';', ', ') + '). Se avevi un monitor messo in verticale apposta, rimettilo da Impostazioni > Schermo > Orientamento.') }
else { Say 'Per Windows gli schermi sono già dritti. Se vedi ancora l''immagine girata, prova Ctrl + Alt + freccia su, oppure Impostazioni > Schermo > Orientamento.'; Open-User 'ms-settings:display' }
`)},
	{ID: "of_blurry", Profilo: true, Name: "Scritte sfocate o troppo piccole", Desc: "Accende la correzione di Windows per i programmi sfocati e la scrittura più nitida (ClearType). Poi ti apre la grandezza del testo.", Level: 0, Minutes: 0.2, Timeout: 2 * time.Minute, Script: ofs2(`
# Copia solo dei 3 valori che cambio (anche "non c'era": il doppio clic lo toglie). Non tutta la chiave:
# rimetterebbe anche sfondo e scala cambiati dopo.
# 3.3.5: se è già tutto acceso niente copia: al secondo lancio avrebbe dentro i valori di Tasso
$gia = (Get-RegValue 'HKCU\Control Panel\Desktop' 'EnablePerProcessSystemDPI') -eq 1 -and (Get-RegValue 'HKCU\Control Panel\Desktop' 'FontSmoothing') -eq '2' -and (Get-RegValue 'HKCU\Control Panel\Desktop' 'FontSmoothingType') -eq 2
$b = ''; if (-not $gia) { $b = Save-Undo 'HKCU\Control Panel\Desktop' @('EnablePerProcessSystemDPI', 'FontSmoothing', 'FontSmoothingType') 'schermo-nitido' }
if (-not $gia -and -not $b) { Say 'Non sono riuscito a fare la copia di sicurezza, quindi per sicurezza non cambio niente. Ti apro le impostazioni dello schermo.'; Open-User 'ms-settings:display'; return }
# 3.3.5: "accesa" solo se rileggendo è vero (un criterio dell'ufficio o l'antivirus possono rifiutare)
$dk = 'HKCU\Control Panel\Desktop'
if ($gia) { Say 'Correzione dei programmi sfocati e scrittura nitida (ClearType) erano già accese.' }
else {
$giaDpi = (Get-RegValue $dk 'EnablePerProcessSystemDPI') -eq 1; $giaCt = (Get-RegValue $dk 'FontSmoothing') -eq '2' -and (Get-RegValue $dk 'FontSmoothingType') -eq 2
if ($giaDpi) { Say '"Consenti a Windows di correggere le app sfocate" era già acceso.' }
elseif (Set-RegValue $dk 'EnablePerProcessSystemDPI' 1 'DWord') { Say 'Accesa "Consenti a Windows di correggere le app sfocate".' }
else { Say 'Windows non mi lascia accendere "Consenti a Windows di correggere le app sfocate".' }
$fs1 = $giaCt -or (Set-RegValue $dk 'FontSmoothing' '2' 'String'); $fs2 = $giaCt -or (Set-RegValue $dk 'FontSmoothingType' 2 'DWord')
if ($giaCt) { Say ('La scrittura nitida (ClearType) era già accesa. Copia di sicurezza delle impostazioni di prima: ' + $b) }
elseif ($fs1 -and $fs2) { Say ('Accesa la scrittura nitida (ClearType). Copia di sicurezza delle impostazioni di prima: ' + $b) }
else { Say 'Windows non mi lascia accendere la scrittura nitida (ClearType).' }
}
# 3.3.5: con più schermi Windows qui dà la risoluzione di uno solo, senza dire quale: non la scrivo
$schermi = @(Get-CimInstance -Namespace root\wmi -ClassName WmiMonitorID -ErrorAction SilentlyContinue)
$mon = @(); if ($schermi.Count -le 1) { $mon = @(Get-CimInstance Win32_VideoController -ErrorAction SilentlyContinue | Where-Object { $_.CurrentHorizontalResolution }) }
foreach ($m in $mon) { Say ('Risoluzione attuale: ' + $m.CurrentHorizontalResolution + ' x ' + $m.CurrentVerticalResolution + '.') }
Say 'Ti apro Impostazioni > Schermo: in "Risoluzione" scegli quella con scritto (consigliato); in "Scala" alza a 125% o 150% se le scritte sono piccole. Per alcuni programmi serve uscire e rientrare in Windows.'
Open-User 'ms-settings:display'
`)},
	{ID: "of_keyboard", Profilo: true, Name: "La tastiera scrive i simboli sbagliati", Desc: "Rimette la tastiera italiana come predefinita e spegne Alt+Maiusc, la scorciatoia che la cambia per sbaglio in inglese (con copia di sicurezza).", Level: 0, Minutes: 0.2, Timeout: 2 * time.Minute, Script: ofs2(`
$langs = @(Get-WinUserLanguageList -ErrorAction SilentlyContinue)
$tips = @(); foreach ($l in $langs) { foreach ($t in $l.InputMethodTips) { $tips += [string]$t } }
Say ('Tastiere installate: ' + ((($langs | ForEach-Object { $_.LanguageTag }) -join ', ')) + '.')
# 3.3.5: "messa" solo se rileggendo è quella giusta
function Set-Tastiera([string]$tip) {
  Set-WinDefaultInputMethodOverride -InputTip $tip -ErrorAction SilentlyContinue
  $x = Get-WinDefaultInputMethodOverride -ErrorAction SilentlyContinue
  return ($x -and [string]$x.InputMethodTip -ieq $tip)
}
# F10-13: prima di cambiare la tastiera predefinita salvo quella di prima (file .reg per tornare indietro).
# 3.3.5: se è già quella giusta niente copia: al secondo lancio avrebbe dentro la scelta di Tasso
$vuoi = ''; if ($TassoLang -eq 'it') { if ($tips -contains '0410:00000410') { $vuoi = '0410:00000410' } } elseif ($langs.Count -gt 0 -and @($langs[0].InputMethodTips).Count -gt 0) { $vuoi = [string]@($langs[0].InputMethodTips)[0] }
$ora = Get-WinDefaultInputMethodOverride -ErrorAction SilentlyContinue
$giusta = [bool]($vuoi -and $ora -and [string]$ora.InputMethodTip -ieq $vuoi)
$kb = ''; if (-not $giusta) { $kb = Save-Undo 'HKCU\Control Panel\International\User Profile' @('InputMethodOverride') 'tastiera-predefinita' }
if ($giusta) { Say 'La tastiera predefinita era già quella giusta.' }
elseif (-not $kb) { Say 'Non sono riuscito a salvare com''era la tastiera predefinita, quindi non la cambio. Per sceglierla al volo usa Win + Spazio.' }
elseif ($TassoLang -ne 'it') {
  # Non in italiano: la tastiera "giusta" è la prima della tua lingua principale di Windows.
  $first = ''; if ($langs.Count -gt 0 -and @($langs[0].InputMethodTips).Count -gt 0) { $first = [string]@($langs[0].InputMethodTips)[0] }
  if ($first) { if (Set-Tastiera $first) { Say ('Default keyboard set to the first one of ' + $langs[0].LanguageTag + '.'); Say-Undo $kb } else { Say 'Windows non mi lascia cambiare la tastiera predefinita: sceglila con Win + Spazio.' } }
  else { Say 'I could not read your keyboards: add or pick one in Settings > Time & language > Language & region (I am opening it).'; Open-User 'ms-settings:regionlanguage' }
}
elseif ($tips -contains '0410:00000410') { if (Set-Tastiera '0410:00000410') { Say 'Tastiera italiana messa come predefinita.'; Say-Undo $kb } else { Say 'Windows non mi lascia cambiare la tastiera predefinita: sceglila con Win + Spazio.' } }
else { Say 'La tastiera italiana non è installata: aggiungila da Impostazioni > Ora e lingua > Lingua (te lo apro).'; Open-User 'ms-settings:regionlanguage' }
# Anche se la chiave non c'era: il file la rimette com'era (valori tolti).
$spente = @('Hotkey', 'Language Hotkey', 'Layout Hotkey' | Where-Object { (Get-RegValue 'HKCU\Keyboard Layout\Toggle' $_) -ne '3' }).Count -eq 0
$b = ''; if (-not $spente) { $b = Save-Undo 'HKCU\Keyboard Layout\Toggle' @('Hotkey', 'Language Hotkey', 'Layout Hotkey') 'tastiera-scorciatoie' }
if (-not $spente -and -not $b) { Say 'Non sono riuscito a fare la copia di sicurezza delle scorciatoie, quindi non le cambio. Per cambiare tastiera usa Win + Spazio.'; return }
$tutte = $true
if (-not $spente) { foreach ($n in @('Hotkey', 'Language Hotkey', 'Layout Hotkey')) { if (-not (Set-RegValue 'HKCU\Keyboard Layout\Toggle' $n '3' 'String')) { $tutte = $false } } }
if ($spente) { Say 'Le scorciatoie Alt+Maiusc e Ctrl+Maiusc che cambiano tastiera per sbaglio erano già spente.' }
elseif (-not $tutte) { Say 'Windows non mi lascia spegnere le scorciatoie Alt+Maiusc e Ctrl+Maiusc: per cambiare tastiera usa Win + Spazio.' }
else { Say 'Spente le scorciatoie Alt+Maiusc e Ctrl+Maiusc che cambiano tastiera per sbaglio. Se ti serve cambiarla apposta usa Win + Spazio.' }
Say-Undo $b
Say 'Altri casi: se escono numeri al posto delle lettere sul portatile premi "Bloc Num"; se scrive tutto MAIUSCOLO premi "Bloc Maiusc". Serve uscire e rientrare in Windows perché valga ovunque.'
`)},
	{ID: "of_usb", Profilo: true, Name: "Chiavetta, disco USB o docking non vanno", Desc: "Riavvia le porte USB bloccate, fa ricercare i dispositivi e dà una lettera (E:, F:...) alle chiavette che non ce l'hanno. Non formatta mai niente.", Level: 0, Minutes: 0.4, Timeout: 4 * time.Minute, Script: ofs(`
Say 'Cerco porte USB e dispositivi bloccati...'
$n = Restart-BadDevices 'USB|DiskDrive|WPD|Volume|HIDClass|Net'
[void](Run-Hidden 'pnputil.exe' '/scan-devices')
Start-Sleep -Seconds 3
$usb = @(Get-Disk -ErrorAction SilentlyContinue | Where-Object { [string]$_.BusType -match '^(USB|SD|MMC|7|12|13)$' })
$net = @(Get-ChildItem -LiteralPath 'HKCU:\Network' -ErrorAction SilentlyContinue | ForEach-Object { $_.PSChildName.ToUpper() })
foreach ($d in $usb) {
  if ($d.IsOffline) {
    # 3.3.3: OfflineReason (nome o numero): 4 = Collision (copia di un altro disco); 2 RedundantPath, 3 Snapshot,
    # 6 CriticalWriteFailures, 7 DataIntegrityScanRequired = problema del disco: non lo rimetto in linea.
    $or = [string]$d.OfflineReason
    if ($or -match 'Collision|Signature|^4$') { Say ($d.FriendlyName + ': Windows lo tiene "non in linea" perché è la copia identica di un altro disco (succede con i dischi clonati). Non lo tocco: rimettilo in linea da Gestione disco se sai che è giusto.') }
    elseif ($or -match 'Critical|Integrity|Snapshot|Redundant|^[2367]$') { Say ($d.FriendlyName + ': Windows lo tiene "non in linea" perché ha visto un problema del disco (' + $or + '). Non lo tocco: rimetterlo in linea potrebbe rovinare i file. Fallo controllare a un tecnico.') }
    else {
      Set-Disk -Number $d.Number -IsOffline $false -ErrorAction SilentlyContinue
      if ((Get-Disk -Number $d.Number -ErrorAction SilentlyContinue).IsOffline -eq $false) { Say ($d.FriendlyName + ': era "non in linea", l''ho rimesso in linea.') }
      else { Say ($d.FriendlyName + ': è "non in linea" e Windows non mi lascia rimetterlo in linea: lo può fare solo un amministratore (Gestione disco).') }
    }
  }
  foreach ($p in @(Get-Partition -DiskNumber $d.Number -ErrorAction SilentlyContinue | Where-Object { -not $_.DriveLetter -and -not $_.NoDefaultDriveLetter -and -not $_.IsHidden -and [string]$_.Type -notmatch 'Reserved|System|Recovery|Unknown' -and $_.Size -gt 50MB })) {
    $used = $net + @([IO.DriveInfo]::GetDrives() | ForEach-Object { $_.Name.Substring(0, 1).ToUpper() })
    $free = @(69..90 | ForEach-Object { [string][char]$_ } | Where-Object { $used -notcontains $_ })[0]
    if ($free) { try { Set-Partition -DiskNumber $d.Number -PartitionNumber $p.PartitionNumber -NewDriveLetter $free -ErrorAction Stop; Say ($d.FriendlyName + ': mancava la lettera, ora è ' + $free + ':') } catch {} }
  }
  foreach ($v in @(Get-Partition -DiskNumber $d.Number -ErrorAction SilentlyContinue | Where-Object { $_.DriveLetter } | Get-Volume -ErrorAction SilentlyContinue)) {
    $dl = [string]$v.DriveLetter
    if ($dl -and $net -contains $dl.ToUpper()) { Say ($d.FriendlyName + ': ha la lettera ' + $dl + ': che è già usata da un''unità di rete, per questo non la vedi. Cambiala in Gestione disco (tasto destro su Start > Gestione disco > tasto destro sulla chiavetta > Cambia lettera).'); continue }
    if ([string]$v.FileSystem -eq 'RAW' -or -not $v.FileSystem) { Say ($d.FriendlyName + ' (' + $v.DriveLetter + ':): Windows non la legge e potrebbe chiederti di formattarla. NON formattarla se dentro ci sono file importanti: falla vedere a un tecnico.') }
    else { Say ($d.FriendlyName + ': pronta come ' + $v.DriveLetter + ':') }
  }
}
if (-not $usb.Count) { Say 'Non vedo chiavette o dischi USB collegati. Prova un''altra porta (meglio dietro il PC) e un altro cavo. Con la docking: stacca l''alimentatore della docking 10 secondi e riattaccalo.' }
if ($TassoAdmin) { Say 'Fatto. Per staccare una chiavetta senza rovinare i file usa sempre "Rimozione sicura" (icona della chiavetta in basso a destra).' }
else { Say 'Per staccare una chiavetta senza rovinare i file usa sempre "Rimozione sicura" (icona della chiavetta in basso a destra).' }
`)},
	{ID: "of_clipboard", Name: "Copia e incolla non funziona", Desc: "Riavvia il servizio degli appunti di Windows (e quello del Desktop remoto, se lo usi).", Level: 0, Minutes: 0.2, Timeout: 2 * time.Minute, Script: ofs(`
$n = 0
# conta solo i riavvii riusciti (-ErrorAction Stop): senza permessi non si dice "riavviato" per niente
# 3.3.3: con un tempo massimo (Restart-ServiceLimited), poi rilettura
foreach ($s in @(Get-Service -Name 'cbdhsvc*' -ErrorAction SilentlyContinue)) { try { if (-not (Restart-ServiceLimited @($s.Name) 20)) { continue }; $null = Get-Service -Name $s.Name -ErrorAction Stop; $n++ } catch {} }
if ($n) { Say 'Servizio degli appunti di Windows riavviato.' }
$rd = @(Get-MyProcess rdpclip)
# 3.3.3: "riavviato" solo se è ripartito davvero
if ($rd.Count) { $rd | Stop-Process -Force -ErrorAction SilentlyContinue; Start-Sleep -Seconds 1; [void](Start-AsUser (Join-Path $env:SystemRoot 'System32\rdpclip.exe') ''); Start-Sleep -Seconds 2; if ((Get-MyProcess rdpclip).Count) { Say 'Riavviato anche il copia e incolla del Desktop remoto.' } else { Say 'Il copia e incolla del Desktop remoto non è ripartito: scollegati dal Desktop remoto e ricollegati.' } }
Say 'Riprova a copiare (Ctrl + C) e incollare (Ctrl + V). Trucco: Win + V apre la cronologia degli appunti con le ultime cose copiate.'
Say 'Se non va solo in un programma, chiudi e riapri quel programma (spesso è lui bloccato, per esempio Excel durante un calcolo lungo).'
`)},

	// ---------- Windows lento o bloccato ----------
	{ID: "of_explorer", Profilo: true, Name: "Esplora file si blocca o è lento", Desc: "Riavvia Esplora file e controlla se un'unità di rete che non risponde lo sta rallentando. Le finestre delle cartelle aperte si chiudono: se stai copiando file, aspetta che finisca.", Level: 0, Minutes: 0.3, Timeout: 3 * time.Minute, Script: ofs(`
foreach ($m in @(Get-ChildItem -LiteralPath 'HKCU:\Network' -ErrorAction SilentlyContinue)) {
  $rp = ''; try { $rp = [string](Get-ItemProperty -LiteralPath $m.PSPath -Name RemotePath -ErrorAction Stop).RemotePath } catch {}
  if ($rp -match '^\\\\([^\\]+)' -and -not (Test-Tcp $Matches[1] 445 1500)) { Say ('L''unità ' + $m.PSChildName.ToUpper() + ': (' + $rp + ') non risponde: Esplora file aspetta lei e si blocca. Collegati alla rete dell''ufficio o scollegala (tasto destro > Disconnetti).') }
}
Say 'Riavvio Esplora file (barra e desktop spariscono per un attimo)...'
Restart-Explorer
Say 'Fatto. Se una cartella con tante foto o video è lenta: tasto destro dentro la cartella > Visualizza > Elenco (senza anteprime) va molto più veloce.'
`)},
	{ID: "of_taskbar", Profilo: true, Name: "Barra in basso bloccata o icone sparite", Desc: "Ricrea le icone di Windows e riavvia barra delle applicazioni, menu Start e area notifiche. Se stai copiando file, aspetta che finisca.", Level: 0, Minutes: 0.3, Timeout: 3 * time.Minute, Script: ofs(`
Say 'Riavvio barra, menu Start e icone (spariscono per qualche secondo)...'
Get-MyProcess explorer | Stop-Process -Force -ErrorAction SilentlyContinue
$f = [long]0
# La cartella è dell'utente: i file li toglie Tasso senza seguire giunzioni (Remove-SafeMany).
$ic = @(@((Join-Path $env:LOCALAPPDATA 'IconCache.db')) + @(Get-ChildItem -LiteralPath (Join-Path $env:LOCALAPPDATA 'Microsoft\Windows\Explorer') -Filter 'iconcache_*.db' -Force -File -ErrorAction SilentlyContinue | ForEach-Object { $_.FullName }) | Where-Object { Test-Path -LiteralPath $_ -PathType Leaf })
if ($ic.Count) { $f += Remove-SafeMany $ic }
Get-MyProcess StartMenuExperienceHost, ShellExperienceHost, SearchHost | Stop-Process -Force -ErrorAction SilentlyContinue
Start-Sleep -Seconds 5
if (-not (Get-MyProcess explorer).Count) { Start-Process -FilePath (Join-Path $env:SystemRoot 'explorer.exe') }
[void](Run-Hidden 'ie4uinit.exe' '-show')
Freed $f
if ($f -gt 0) { Say 'Fatto: icone ricreate. Se qualche icona è ancora bianca, sparisce al prossimo riavvio del PC.' }
elseif (-not $ic.Count) { Say 'Fatto: barra e menu Start riavviati.' }  # 3.3.3: nessuna memoria delle icone da ricreare: niente "in uso" falso
else { Say 'Barra e menu Start riavviati. Le icone erano in uso da Windows: si ricreano al prossimo riavvio del PC.'; [Console]::Out.WriteLine('REBOOT') }
`)},
	{ID: "of_hung", Profilo: true, Name: "Un programma non risponde", Desc: "Trova i programmi bloccati (\"Non risponde\") da più di 20 secondi e li chiude. Word, Excel e Outlook non li chiude mai (spesso stanno solo salvando). Il lavoro non salvato nel programma chiuso si perde.", Level: 0, Minutes: 0.3, Timeout: 2 * time.Minute, Script: ofs3(`
$skip = 'explorer|Tasso|dwm|csrss|winlogon|ShellExperienceHost|StartMenuExperienceHost|SearchHost|SearchApp|TextInputHost|ApplicationFrameHost|SystemSettings|LockApp|Widgets'
# Le app di Windows e dello Store sospese risultano "non risponde" anche se vanno: non le chiudo mai.
$a = @(Get-Process -ErrorAction SilentlyContinue | Where-Object { $_.MainWindowHandle -ne 0 -and -not $_.Responding -and $_.ProcessName -notmatch ('^(' + $skip + ')$') -and "$($_.Path)" -notmatch '\\(WindowsApps|SystemApps)\\' } | ForEach-Object { $_.Id })
if (-not $a.Count) { Say 'In questo momento nessun programma risulta bloccato. Se uno era lento, forse stava solo lavorando: aspetta un minuto.'; return }
Say 'Ricontrollo per 20 secondi, per essere sicuro che siano bloccati davvero...'
foreach ($i in 1..3) { Start-Sleep -Seconds 7; $a = @(Get-Process -Id $a -ErrorAction SilentlyContinue | Where-Object { -not $_.Responding } | ForEach-Object { $_.Id }); if (-not $a.Count) { break } }
$closed = @(); $office = @(); $call = @()
# I programmi delle riunioni (Teams, Zoom, Webex...) mentre usano il microfono: chiuderli fa uscire dalla chiamata.
# Solo gli usi veri di adesso (dopo l'accensione del PC, programma ancora aperto: Get-CapUse), non le voci "mai finite".
$micNow = @(Get-CapUse 'microphone' | Where-Object { $_.Now } | ForEach-Object { $_.Voce; $_.Name }) -join ' '
foreach ($p in @(if ($a.Count) { Get-Process -Id $a -ErrorAction SilentlyContinue | Where-Object { -not $_.Responding } })) {
  $on = $OfficeNames[$p.ProcessName.ToUpper()]
  if ($on) { $office += $on; continue }
  if ($p.ProcessName -match '^(ms-teams|Teams|Zoom|CiscoWebexStart|webex|atmgr|Skype|lync|slack|Discord|msedgewebview2)$' -and ($micNow -replace '-', '') -match [regex]::Escape(($p.ProcessName -replace '-', ''))) { $call += $p.ProcessName; continue }
  $n = $p.MainWindowTitle; if (-not $n) { $n = $p.ProcessName }
  try { $p | Stop-Process -Force -ErrorAction Stop; $closed += $n } catch {}
}
if ($office.Count) { Say ((($office | Select-Object -Unique) -join ', ') + ' non risponde: di solito sta salvando, calcolando o sincronizzando. Non lo chiudo per non farti perdere il lavoro: aspetta qualche minuto. Se resta bloccato, chiudilo tu da Gestione attività (Ctrl + Maiusc + Esc).') }
if ($call.Count) { Say ((($call | Select-Object -Unique) -join ', ') + ' non risponde, ma sta usando il microfono (sei in chiamata): non lo chiudo per non farti uscire dalla riunione. Se resta bloccato, chiudilo tu da Gestione attività.') }
if ($closed.Count) { Say ('Chiusi perché bloccati: ' + ($closed -join ', ') + '. Riaprili: il lavoro non salvato in quei programmi potrebbe essersi perso.') }
elseif (-not $office.Count -and -not $call.Count) { Say 'Si sono sbloccati da soli: non ho chiuso niente.' }
`)},
	{ID: "of_fonts", Name: "Scritte strane o caratteri che mancano", Desc: "Ricostruisce la memoria dei caratteri di Windows quando le scritte si vedono a quadratini o con il carattere sbagliato. Serve un riavvio.", Level: 0, Minutes: 0.3, Timeout: 3 * time.Minute, Script: ofs(`
if (-not $TassoAdmin) {
  Say 'La memoria dei caratteri la può svuotare solo un amministratore: chiedi all''assistenza (IT). Intanto prova a riavviare il PC, a volte basta.'
  Say 'Se manca un carattere preciso in un documento (es. ricevuto da un collega), va installato: doppio clic sul file del carattere > Installa.'
  [Console]::Out.WriteLine('SKIPPED')
  return
}
Say 'Fermo il servizio dei caratteri...'
[void](Stop-ServiceLimited @('FontCache', 'FontCache3.0.0.0') 30)  # 3.3.3: con un tempo massimo
Start-Sleep -Seconds 2
$f = [long]0
$trov = 0; $tolti = 0
$dir = Join-Path $env:SystemRoot 'ServiceProfiles\LocalService\AppData\Local\FontCache'
foreach ($x in @(Get-ChildItem -LiteralPath $dir -Filter '*FontCache*' -File -Force -ErrorAction SilentlyContinue) + @(Get-Item -LiteralPath (Join-Path $env:SystemRoot 'System32\FNTCACHE.DAT') -Force -ErrorAction SilentlyContinue)) {
  if ($x) { $trov++; $len = $x.Length; Remove-Item -LiteralPath $x.FullName -Force -ErrorAction SilentlyContinue; if (-not (Test-Path -LiteralPath $x.FullName)) { $f += $len; $tolti++ } }
}
Start-ServiceQuick @('FontCache', 'FontCache3.0.0.0')  # 3.3.3: senza restare appeso
Freed $f
if ($trov -gt 0 -and $tolti -eq $trov) { Say 'Memoria dei caratteri svuotata: Windows la rifà da sola. Riavvia il PC per vedere le scritte a posto.' }
elseif ($tolti -gt 0) { Say 'Memoria dei caratteri svuotata solo in parte (qualche file è in uso): riavvia il PC e premi di nuovo Risolvi.' }
elseif ($trov -eq 0) { Say 'La memoria dei caratteri era già vuota: Windows la rifà da sola. Riavvia il PC.' }
else { Say 'Windows non mi ha lasciato svuotare la memoria dei caratteri (forse è in uso): riavvia il PC e premi di nuovo Risolvi.' }
Say 'Se manca un carattere preciso in un documento (es. ricevuto da un collega), va installato: doppio clic sul file del carattere > Installa.'
[Console]::Out.WriteLine('REBOOT')
`)},
	{ID: "of_thumbs", Profilo: true, Name: "Non vedo le anteprime di foto e documenti", Desc: "Riaccende le anteprime in Esplora file se erano spente e ricrea le miniature rovinate. Se stai copiando file, aspetta che finisca.", Level: 0, Minutes: 0.3, Timeout: 3 * time.Minute, Script: ofs2(`
$k = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Explorer\Advanced'
$io = 0; try { $io = [int](Get-ItemProperty -LiteralPath $k -Name IconsOnly -ErrorAction Stop).IconsOnly } catch {}
$u = ''
if ($io -eq 1) {
  $u = Save-Undo 'HKCU\Software\Microsoft\Windows\CurrentVersion\Explorer\Advanced' @('IconsOnly') 'anteprime'
  if ($u) { Set-ItemProperty -LiteralPath $k -Name IconsOnly -Value 0 -Type DWord; Say 'Era accesa "Mostra sempre icone, mai anteprime": spenta.' }
  else { Say 'È accesa "Mostra sempre icone, mai anteprime", ma non sono riuscito a salvare com''era, quindi non la cambio: la spegni da Esplora file > Opzioni > Visualizzazione.' }
}
Say 'Ricreo le miniature (Esplora file si riavvia per un attimo)...'
Get-MyProcess explorer | Stop-Process -Force -ErrorAction SilentlyContinue
Start-Sleep -Milliseconds 800
$f = [long]0
$tc = @(Get-ChildItem -LiteralPath (Join-Path $env:LOCALAPPDATA 'Microsoft\Windows\Explorer') -Filter 'thumbcache_*.db' -Force -File -ErrorAction SilentlyContinue | ForEach-Object { $_.FullName })
if ($tc.Count) { $f += Remove-SafeMany $tc }  # senza seguire giunzioni: la cartella è dell'utente
Start-Sleep -Seconds 4
if (-not (Get-MyProcess explorer).Count) { Start-Process -FilePath (Join-Path $env:SystemRoot 'explorer.exe') }
Freed $f
if ($f -eq 0 -and $tc.Count) { Say 'Le miniature erano in uso da Windows: si ricreano al prossimo riavvio del PC.'; [Console]::Out.WriteLine('REBOOT') }  # 3.3.3: solo se c'erano miniature da togliere
Say 'Le anteprime si rifanno aprendo le cartelle. Per i PDF serve un lettore che le crea (Adobe Acrobat Reader le fa; anche il "Riquadro di anteprima" con Alt + P).'
Say-Undo $u
`)},
	{ID: "of_ext", Profilo: true, Name: "Non vedo .pdf .docx alla fine dei file", Desc: "Fa vedere sempre l'estensione dei file (.pdf, .docx, .exe). Così capisci cos'è un file e riconosci gli allegati truffa come fattura.pdf.exe.", Level: 0, Minutes: 0.1, Timeout: time.Minute, Script: ofs2(`
$k = 'HKCU\Software\Microsoft\Windows\CurrentVersion\Explorer\Advanced'
$v = Get-RegValue $k 'HideFileExt'; if ($null -eq $v) { $v = 1 }
# H04 (3.3.3): prima salva com'era (Torna indietro / Rimetti com'era); senza copia non cambia niente
if ([int]$v -ne 0) {
  $u = Save-Undo $k @('HideFileExt') 'estensioni-file'
  if (-not $u) { Say 'Non sono riuscito a fare la copia di sicurezza, quindi non cambio niente.' }
  elseif (-not (Set-RegValue $k 'HideFileExt' 0 'DWord')) { Remove-Safe $u; Say 'Windows non mi lascia cambiare questa voce.' }
  else { Say 'Fatto: ora Esplora file mostra la fine dei nomi dei file (.pdf, .docx, .xlsx, .exe). Premi F5 o riapri la cartella per vederla.'; Say-Undo $u }
} else { Say 'Le estensioni si vedevano già.' }
Say 'Perché serve: un file "fattura.pdf.exe" è un programma, non un PDF. Se arriva per email e finisce con .exe, .js, .vbs, .scr o .bat NON aprirlo.'
Say 'Per tornare come prima: Esplora file > Visualizza > Mostra > togli la spunta a "Estensioni nomi file".'
`)},
	{ID: "of_slow_boot", Name: "Il PC ci mette tanto ad accendersi", Desc: "Misura quanto ci mette Windows a partire, trova i programmi che lo rallentano e ti dice cosa spegnere. Controlla e spiega.", Level: 0, Minutes: 0.4, Timeout: 3 * time.Minute, Script: ofs(`
$ev = @(Get-WinEvent -FilterHashtable @{ LogName = 'Microsoft-Windows-Diagnostics-Performance/Operational'; Id = 100 } -MaxEvents 5 -ErrorAction SilentlyContinue)
$t = @(); foreach ($e in $ev) { try { $x = [xml]$e.ToXml(); $b = ($x.Event.EventData.Data | Where-Object { $_.Name -eq 'BootTime' }).'#text'; if ($b) { $t += [double]$b / 1000 } } catch {} }
if ($t.Count) { $avg = [math]::Round(($t | Measure-Object -Average).Average); Say ('Le ultime accensioni sono durate in media ' + $avg + ' secondi (fino a quando puoi usare il PC).'); if ($avg -gt 90) { Say 'È lento: un PC con disco SSD dovrebbe starci sotto il minuto.' } }
else { Say 'Windows non ha ancora i tempi di accensione (si misurano dopo qualche riavvio).' }
$slow = @(Get-WinEvent -FilterHashtable @{ LogName = 'Microsoft-Windows-Diagnostics-Performance/Operational'; Id = 101 } -MaxEvents 30 -ErrorAction SilentlyContinue)
$names = @{}; foreach ($e in $slow) { try { $x = [xml]$e.ToXml(); $fn = ($x.Event.EventData.Data | Where-Object { $_.Name -eq 'FriendlyName' }).'#text'; if ($fn) { $names[$fn] = 1 } } catch {} }
if ($names.Count) { Say ('Programmi che Windows ha visto rallentare l''accensione: ' + (($names.Keys | Select-Object -First 6) -join ', ') + '.') }
$st = @(Get-TassoStartup | Where-Object { $_.enabled })
Say ('Programmi che partono da soli: ' + $st.Count + '.')
if ($st.Count -gt 8) { Say 'Sono tanti: in Pulisci e ripara > Avvio del PC spegni quelli che non ti servono subito (Spotify, Zoom, aggiornatori...). Antivirus, OneDrive e il programma della VPN lasciali accesi.' }
$sys = Get-PSDrive -Name ($env:SystemDrive.Trim(':')) -ErrorAction SilentlyContinue
if ($sys -and $sys.Free -lt 10GB) { Say ('Il disco C: ha solo ' + (Fmt $sys.Free) + ' liberi: anche questo rallenta. Fai una pulizia.') }
$sd = Get-Partition -DriveLetter ($env:SystemDrive.Trim(':')) -ErrorAction SilentlyContinue | Get-Disk -ErrorAction SilentlyContinue
$hdd = @(Get-PhysicalDisk -ErrorAction SilentlyContinue | Where-Object { $sd -and [string]$_.DeviceId -eq [string]$sd.Number -and [string]$_.MediaType -in @('HDD', '3') })
if ($hdd.Count) { Say 'Questo PC ha un disco "meccanico" (HDD): è la causa principale della lentezza. Passare a un SSD lo rende 3-4 volte più veloce ad accendersi.' }
$up = (Get-Date) - (Get-CimInstance Win32_OperatingSystem).LastBootUpTime
if ($up.TotalDays -gt 7) { Say ('Il PC non si riavvia da ' + [int]$up.TotalDays + ' giorni (con "Arresta" Windows non si spegne del tutto): ogni tanto fai Riavvia, aiuta molto.') }
`)},
	{ID: "of_sleep", Name: "Il PC non va in sospensione o si riaccende da solo", Desc: "Ti dice quale programma o dispositivo tiene sveglio il PC o lo ha riacceso. Controlla e spiega cosa fare.", Level: 0, Minutes: 0.3, Timeout: 2 * time.Minute, Script: ofs(`
# 3.3.3: powercfg /requests vuole i permessi: senza, "nessun programma" sarebbe falso
$req = @(); if ($TassoAdmin) { $req = (powercfg /requests) 2>$null }
$cur = ''; $hits = @()
# F10-2: le intestazioni (DISPLAY:, SYSTEM:...) e i tipi ([DRIVER], [PROCESS], [SERVICE]) restano uguali in ogni
# lingua di Windows; "Nessuno" no ("Keine.", "Aucun."). Quindi conto solo le righe che iniziano con il tipo.
foreach ($l in $req) { $s = [string]$l; if ($s -match '^[A-Z]+:\s*$') { $cur = $s.TrimEnd(':').Trim() } elseif ($s -match '^\s*\[(DRIVER|PROCESS|SERVICE)\]' -and $cur -match 'DISPLAY|SYSTEM|AWAYMODE|EXECUTION') { $hits += ($cur + ': ' + $s.Trim()) } }
if (-not $TassoAdmin) { Say 'Quali programmi tengono sveglio il PC adesso lo può vedere solo un amministratore: controllo il resto.' }
elseif ($hits.Count) { Say ('Tengono sveglio il PC adesso: ' + (($hits | Select-Object -First 6) -join ' | ')) ; Say 'Di solito è un video o una riunione aperta nel browser, una stampa in coda o un download: chiudili e il PC va in sospensione.' }
else { Say 'Adesso nessun programma impedisce la sospensione.' }
# Chi ha svegliato il PC: dal registro eventi (campo WakeSourceText, uguale in ogni lingua); powercfg solo di riserva.
$wk = ''
try { $ev = Get-WinEvent -FilterHashtable @{ LogName = 'System'; ProviderName = 'Microsoft-Windows-Power-Troubleshooter'; Id = 1 } -MaxEvents 1 -ErrorAction Stop; $wk = [string](@(([xml]$ev.ToXml()).Event.EventData.Data | Where-Object { $_.Name -eq 'WakeSourceText' })[0].'#text') } catch {}
if (-not $wk.Trim()) { $lw = ((powercfg /lastwake) 2>$null) -join ' '; if ($lw -match '(?:Nome descrittivo|Friendly Name)\s*:\s*(.+?)(?:\s{2,}|$)') { $wk = $Matches[1] } }
if ($wk.Trim()) { Say ('L''ultima volta il PC l''ha svegliato: ' + $wk.Trim() + '.') }
$wt = ((powercfg /waketimers) 2>$null) -join ' '
if ($wt -match '\[[A-Z]+\]') { Say 'Ci sono attività programmate che possono riaccendere il PC (spesso aggiornamenti di Windows). Si possono spegnere in Pannello di controllo > Opzioni risparmio energia > Modifica impostazioni combinazione > Cambia impostazioni avanzate risparmio energia > Sospensione > "Consenti timer di riattivazione".' }
# Senza dispositivi powercfg scrive una parola sola in maiuscolo ("NONE", "KEINE", "AUCUN"): tengo solo i nomi dei
# dispositivi di Windows, o le righe con lettere minuscole (i nomi veri, come "Mouse HID").
$pnp = @{}; foreach ($d in @(Get-CimInstance Win32_PnPEntity -ErrorAction SilentlyContinue)) { if ($d.Name) { $pnp[[string]$d.Name] = 1 } }
$arm = @((powercfg /devicequery wake_armed) 2>$null | Where-Object { $_ -and $_.Trim() -and ($pnp.ContainsKey($_.Trim()) -or $_ -cmatch '\p{Ll}') })
if ($arm.Count) { Say ('Possono svegliare il PC: ' + ($arm -join ', ') + '. Se si riaccende da solo di notte, in Gestione dispositivi apri quel dispositivo > Risparmio energia > togli "Consenti al dispositivo di riattivare il computer" (di solito il mouse o la scheda di rete).') }
`)},

	// ---------- Ora, OneDrive e sicurezza ----------
	{ID: "of_time", SoloAdmin: true, Name: "L'ora è sbagliata (e i siti danno errore)", Desc: "Rimette l'ora giusta da internet. Con l'ora sbagliata i siti dicono \"connessione non privata\" e VPN e Office non si collegano.", Level: 0, Minutes: 0.3, Timeout: 3 * time.Minute, Script: ofs(`
$sv = Get-Service -Name W32Time -ErrorAction SilentlyContinue
if ($sv -and [string]$sv.StartType -eq 'Disabled') {
  $u = Save-ServiceStart 'W32Time' 'servizio-ora'
  if (-not $u) { Say 'Il servizio dell''ora di Windows è spento del tutto e non sono riuscito a salvare com''era: non lo cambio. Per riaccenderlo: Start > scrivi "Servizi" > Ora di Windows > Tipo di avvio: Manuale > Avvia.'; return }
  Set-Service -Name W32Time -StartupType Manual -ErrorAction SilentlyContinue
  # F20-10: lo dico solo se, rileggendo, è cambiato davvero
  if ([string](Get-Service -Name W32Time -ErrorAction SilentlyContinue).StartType -ne 'Disabled') { Say 'Il servizio dell''ora di Windows era spento del tutto: riacceso.'; Say ('Per tornare come prima: doppio clic su ' + $u + ', poi riavvia il PC.') }
  else { Say 'ATTENZIONE  Il servizio dell''ora di Windows è spento del tutto e Windows non mi lascia riaccenderlo (forse lo decide l''ufficio): senza, l''ora non si sincronizza.' }
}
Start-Service -Name W32Time -ErrorAction SilentlyContinue
# PC dell'azienda (dominio o Intune) o server dell'ora deciso da un criterio: il server non lo cambio.
$dom = (Test-PcGestito) -or (Test-Path -LiteralPath 'HKLM:\SOFTWARE\Policies\Microsoft\W32Time\Parameters')
Say 'Sincronizzo l''ora...'
$c = Run-Hidden 'w32tm.exe' '/resync /force'
# 3.3.3: il server dell'ora lo cambio solo se internet va (senza, non è colpa del server)
if ($c -ne 0 -and -not $dom -and (Test-Internet)) {
  $bk = Backup-Reg 'HKLM\SYSTEM\CurrentControlSet\Services\W32Time\Parameters' 'ora-server'
  # Senza copia non cambio niente: non si potrebbe tornare indietro.
  if (-not $bk) { Say 'Non sono riuscito a fare la copia di sicurezza, quindi non cambio il server dell''ora.' }
  else {
    Say ('Uso il server dell''ora di Microsoft (time.windows.com). Copia di sicurezza delle impostazioni di prima: ' + $bk)
    [void](Run-Hidden 'w32tm.exe' '/config /manualpeerlist:"time.windows.com,0x9" /syncfromflags:manual /update')
    [void](Restart-ServiceLimited @('W32Time') 30)  # 3.3.3: con un tempo massimo
    Start-Sleep -Seconds 2
    $c = Run-Hidden 'w32tm.exe' '/resync /force'
  }
}
if ($c -eq 0) { Say ('Ora sincronizzata: ' + (Get-Date -Format 'dd/MM/yyyy HH:mm') + '.') } elseif ($dom) { Say 'Questo PC prende l''ora dal server dell''ufficio, che ora non risponde: si sistema da solo quando sei collegato alla rete dell''ufficio.' } else { Say 'Non sono riuscito a sincronizzare. Se l''ora è sbagliata di molte ore o di giorni (succede quando si scarica la pila del PC), Windows non la corregge da solo: mettila a mano una volta nella finestra che ti apro (Imposta ora > Modifica). Se invece internet non va, sistemalo prima.'; Open-User 'ms-settings:dateandtime' }
$tz = Get-TimeZone -ErrorAction SilentlyContinue
if ($tz -and $tz.Id -ne 'W. Europe Standard Time' -and (Get-Culture).Name -eq 'it-IT') { Say ('Il fuso orario è "' + $tz.DisplayName + '". In Italia deve essere (UTC+01:00) Amsterdam, Berlino, Roma... Se non sei all''estero, cambialo nella finestra che ti apro.'); Open-User 'ms-settings:dateandtime' }
`)},
	{ID: "of_onedrive", Profilo: true, Name: "OneDrive non sincronizza", Desc: "Fa il \"reset\" ufficiale di OneDrive: si riavvia e ricontrolla tutti i file. I file non vengono cancellati, né sul PC né online.", Level: 0, Minutes: 0.5, Timeout: 4 * time.Minute, Script: ofs(`
$exe = ''
foreach ($p in @((Join-Path $env:LOCALAPPDATA 'Microsoft\OneDrive\OneDrive.exe'), (Join-Path $env:ProgramFiles 'Microsoft OneDrive\OneDrive.exe'), (Join-Path ${env:ProgramFiles(x86)} 'Microsoft OneDrive\OneDrive.exe'))) { if ($p -and (Test-Path -LiteralPath $p)) { $exe = $p; break } }
if (-not $exe) { Say 'OneDrive non è installato su questo PC.'; return }
$c = Get-PSDrive -Name ($env:SystemDrive.Trim(':')) -ErrorAction SilentlyContinue
if ($c -and $c.Free -lt 2GB) { Say ('Il disco C: è quasi pieno (' + (Fmt $c.Free) + '): OneDrive si ferma per questo. Libera spazio con una pulizia o con "Libera spazio con OneDrive".') }
Say 'Faccio il reset di OneDrive (l''icona sparisce per un minuto)...'
# 3.3.3: "Fatto" solo se il reset è partito davvero
if (-not (Start-AsUser $exe '/reset')) { Say 'Non sono riuscito a fare il reset di OneDrive da qui: chiudi OneDrive (tasto destro sulla nuvoletta vicino all''orologio > Esci) e riaprilo dal menu Start.'; return }
Start-Sleep -Seconds 25
if (-not (Get-MyProcess OneDrive).Count) { Say 'Riapro OneDrive...'; [void](Start-AsUser $exe '') }
Say 'Fatto: OneDrive ricontrolla tutti i file, la prima volta ci mette un po''. Se compare una X rossa su un file, di solito il nome ha caratteri strani o è troppo lungo: rinominalo.'
Say 'Se ti chiede di nuovo quali cartelle sincronizzare (succede con le cartelle di SharePoint del lavoro), rimettile come prima.'
`)},
	{ID: "of_onedrive_space", Profilo: true, Name: "Libera spazio con OneDrive", Desc: "I file di OneDrive che non modifichi da 60 giorni restano online e smettono di occupare il disco. Li vedi sempre, si riscaricano quando li apri (serve internet). Solo i file sopra 1 MB, al massimo 5.000 alla volta.", Level: 0, Minutes: 1, Timeout: 15 * time.Minute, Script: ofs(`
$roots = @()
foreach ($a in @(Get-ChildItem -LiteralPath 'HKCU:\Software\Microsoft\OneDrive\Accounts' -ErrorAction SilentlyContinue)) { try { $u = [string](Get-ItemProperty -LiteralPath $a.PSPath -Name UserFolder -ErrorAction Stop).UserFolder; if ($u -and (Test-Path -LiteralPath $u)) { $roots += $u } } catch {} }
if (-not $roots.Count) { Say 'OneDrive non è configurato su questo PC: non c''è niente da liberare così.'; return }
$pol = $null; try { $pol = (Get-ItemProperty -LiteralPath 'HKLM:\SOFTWARE\Policies\Microsoft\OneDrive' -Name FilesOnDemandEnabled -ErrorAction Stop).FilesOnDemandEnabled } catch {}
if ($pol -eq 0) { Say 'Su questo PC l''ufficio ha spento "File su richiesta" di OneDrive: i file non possono restare solo online. Chiedi all''assistenza (IT).'; return }
$lim = (Get-Date).AddDays(-60)
$sum = [long]0; $n = 0
foreach ($r in ($roots | Select-Object -Unique)) {
  Say ('Controllo ' + $r + '...')
  foreach ($f in @(Get-ChildItem -LiteralPath $r -Recurse -File -Force -ErrorAction SilentlyContinue)) {
    if ($n -ge 5000) { break }
    $at = [int]$f.Attributes
    if ($at -band 0x400000 -or $at -band 0x1000 -or $at -band 0x80000) { continue }  # già solo online o "sempre su questo dispositivo"
    if ($f.Length -lt 1MB -or $f.LastWriteTime -gt $lim) { continue }
    if ((Run-Hidden 'attrib.exe' ('+U -P "' + $f.FullName + '"')) -eq 0) { $sum += $f.Length; $n++ }
  }
}
if ($n) { Say ('Chiesto a OneDrive di tenere solo online ' + $n + ' file vecchi: se sono già tutti caricati, si libera circa ' + (Fmt $sum) + ' nei prossimi minuti (OneDrive lo fa in sottofondo).'); Say 'I file restano nelle cartelle con l''icona della nuvola: doppio clic e si riaprono. Per tenerne uno sempre sul PC: tasto destro > "Mantieni sempre su questo dispositivo".' }
else { Say 'Non ci sono file vecchi e grandi da mettere solo online: OneDrive occupa già poco.' }
`)},
	{ID: "of_suspicious", Name: "Controllo dei programmi sospetti", Desc: "Fa la scansione veloce dell'antivirus di Windows e cerca i programmi senza firma che partono da soli da cartelle insolite. Ti dice cosa guardare, non cancella niente da solo.", Level: 0, Minutes: 6, Timeout: 30 * time.Minute, Script: ofs(`
$odd = '\\AppData\\|\\Temp\\|\\Users\\Public\\|\\ProgramData\\[^\\]+\.exe|\\Downloads\\'
$found = @()
foreach ($s in @(Get-TassoStartup)) {
  $cmd = [string]$s.cmd; $exe = ''
  if ($cmd -match '^"([^"]+\.exe)"') { $exe = $Matches[1] } elseif ($cmd -match '^(\S+\.exe)') { $exe = $Matches[1] }
  $exe = [Environment]::ExpandEnvironmentVariables($exe)
  if ($exe -and $exe -match $odd -and (Test-Path -LiteralPath $exe)) { $sg = Get-AuthenticodeSignature -LiteralPath $exe -ErrorAction SilentlyContinue; if (-not $sg -or [string]$sg.Status -ne 'Valid') { $found += ('All''avvio "' + $s.name + '": ' + $exe) } }
}
foreach ($t in @(Get-ScheduledTask -ErrorAction SilentlyContinue | Where-Object { $_.TaskPath -notmatch '^\\Microsoft\\' -and [string]$_.State -ne 'Disabled' })) {
  foreach ($a in @($t.Actions)) {
    $exe = [Environment]::ExpandEnvironmentVariables(([string]$a.Execute).Trim('"'))
    if ($exe -and $exe -match $odd -and (Test-Path -LiteralPath $exe)) { $sg = Get-AuthenticodeSignature -LiteralPath $exe -ErrorAction SilentlyContinue; if (-not $sg -or [string]$sg.Status -ne 'Valid') { $found += ('Attività pianificata "' + $t.TaskName + '": ' + $exe) } }
  }
}
if ($found.Count) { Say ('Da controllare (programmi senza firma che partono da soli da cartelle insolite): ' + (($found | Select-Object -Unique -First 10) -join ' | ')); Say 'Non vuol dire per forza virus (anche Teams, Zoom o programmi piccoli stanno lì), ma se un nome non lo conosci cercalo su internet e, se serve, toglilo da Programmi > Disinstalla.' }
else { Say 'Nessun programma sospetto che parte da solo da cartelle insolite.' }
$mp = Get-MpComputerStatus -ErrorAction SilentlyContinue
if (-not $mp -or -not $mp.AntivirusEnabled) { Say 'L''antivirus di Windows non è attivo: probabilmente c''è un altro antivirus. Fai una scansione con quello.'; return }
# Tempo reale spento: lo stesso giudizio della Salute del PC ($TassoSicAV, sicurezza_windows.go).
if ($TassoSicAVCodice -eq 'rt_off') { Say 'ATTENZIONE: la protezione in tempo reale di Windows è SPENTA. Riaccendila in Sicurezza di Windows > Protezione da virus e minacce.'; Open-User 'windowsdefender://threat' }
Say 'Aggiorno l''antivirus di Windows e faccio la scansione veloce (5-10 minuti, puoi usare il PC)...'
# 3.3.3: l'aggiornamento con un tempo massimo (5 minuti): senza rete Update-MpSignature può restare appeso
$mpc = Join-Path $env:ProgramFiles 'Windows Defender\MpCmdRun.exe'
if (Test-Path -LiteralPath $mpc) { [void](Run-Watch $mpc '-SignatureUpdate' '' 300) } else { [void](Invoke-Limited { Update-MpSignature -ErrorAction SilentlyContinue } 300) }
$t0 = Get-Date
Start-MpScan -ScanType QuickScan -ErrorAction SilentlyContinue
# 3.3.3: "nessuna minaccia" solo se la scansione veloce è finita davvero adesso (Windows segna l'ora di fine)
$scanOk = $false
try { $ms = Get-MpComputerStatus -ErrorAction Stop; $scanOk = ($null -ne $ms.QuickScanEndTime) -and ([datetime]$ms.QuickScanEndTime -ge $t0.AddSeconds(-5)) } catch {}
$th = @(Get-MpThreatDetection -ErrorAction SilentlyContinue | Where-Object { $_.InitialDetectionTime -gt $t0.AddDays(-7) })
if ($th.Count) {
  $ko = @($th | Where-Object { -not $_.ActionSuccess })
  if ($ko.Count) { Say ('ATTENZIONE: minacce trovate negli ultimi 7 giorni: ' + $th.Count + ', di cui ' + $ko.Count + ' NON ancora tolte. Apri Sicurezza di Windows > Cronologia protezione e premi "Avvia azioni".'); Open-User 'windowsdefender://history' }
  else { Say ('Minacce trovate negli ultimi 7 giorni: ' + $th.Count + '. L''antivirus le ha già bloccate: i dettagli sono in Sicurezza di Windows > Cronologia protezione.') }
} elseif ($scanOk) { Say 'Scansione finita: nessuna minaccia.' }
if (-not $scanOk) { Say 'La scansione veloce dell''antivirus non è partita o non è finita: falla tu da Sicurezza di Windows > Protezione da virus e minacce > Analisi veloce.'; Open-User 'windowsdefender://threat'; [Console]::Out.WriteLine('FAILED') }
Say 'Le pubblicità che compaiono in basso a destra di solito sono "notifiche" di un sito accettate per sbaglio: nel browser vai su Impostazioni > Privacy > Notifiche e blocca i siti che non conosci.'
`)},
}

func init() {
	insertStepAfter("fix_discord", officeSteps...)
}
