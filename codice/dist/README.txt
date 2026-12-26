TASSO 3.3.5
Cleans, repairs and boosts your PC. In one click.
=================================================

HOW TO INSTALL IT
1. Download TassoSetup.exe from the website: https://sergiotassoni.github.io/tasso/en/
2. Open it. Windows asks for permission: check that the publisher is
   "Open Source Developer Sergio Tassoni" and click "Yes".
   If it says "Unknown publisher", don't open it: download Tasso again from the website.
   You need an administrator account: Tasso uses these rights to clean and repair.
3. Choose the language, the programs (Tasso Gaming, Tasso Ufficio, Tasso Zip,
   Tasso PDF) and the folder, then click "Install".
4. Then you find Tasso in the Start menu. The first time you open Tasso, it asks
   you once whether it should open without the Windows prompt: change it later in Settings.

IF YOU ALREADY HAVE TASSO 3.0
When the new version is out, Tasso tells you on the Home page: go to Settings >
Tasso updates and click "Update now". Or download Tasso.zip
(https://github.com/sergiotassoni/tasso/raw/main/Tasso.zip), extract the folder
(right-click > Extract All) and open Tasso.exe instead of the old one.

WHAT YOU NEED
- 64-bit Windows 10 or Windows 11.
- Microsoft Edge WebView2: it's already built into Windows 11 and almost every
  Windows 10 PC. If it's missing, Tasso tells you: press OK and the official
  Microsoft page opens so you can install it.

TURNING TASSO OFF
At the bottom left there's the "Tasso is on" button. Click it to turn Tasso off:
when it's off, it doesn't start with Windows, doesn't run automatic cleanups and doesn't
send alerts. When you turn it off, you choose: "restore everything as it was before
Tasso" (the Windows settings changed by Tasso go back to how they were) or "leave
everything as it is".
Click it again to turn Tasso back on.

GETTING THE LATEST VERSION
From the website: https://sergiotassoni.github.io/tasso/en/ (TassoSetup.exe).
Tasso checks by itself whether a new version is out (Settings > Tasso updates).

WHERE IT SAVES ITS STUFF
%LOCALAPPDATA%\Tasso  (settings, logs of every cleanup and the encrypted vault)

The full manual, with step-by-step explanations, is in the file Manual_Tasso_EN.pdf.
The quick list of features is in the file INDEX.txt and inside Tasso,
under "Info & index".

------------------------------------------------------------
WHAT'S NEW IN 3.3.5
------------------------------------------------------------
- Fixes and stability improvements.
- Two new looks: Racetrack for Gaming and Studio for Office.
- Tasso Zip 1.3.8 and Tasso PDF 1.1.8 in the same installer.

------------------------------------------------------------
WHAT'S NEW IN 3.3.4
------------------------------------------------------------
- A version of fixes. Discord: "Send a test" no longer freezes Tasso.
  Remote: "Disconnect" and "Disconnect all" work again.
- Cleanup: the space to free counts only what can really be removed,
  and at the end Tasso tells you what was left and why.
- Program updates: you can see whether Tasso is downloading or
  installing.
- More security when Tasso restores the HWiNFO settings.
- Tasso Zip 1.3.7 and Tasso PDF 1.1.7 in the same installer.

------------------------------------------------------------
WHAT'S NEW IN 3.3.3
------------------------------------------------------------
- A fixes release: safer "put it back as it was" (if Tasso cannot save
  how things were, it changes nothing), more honest Boost and Test Boost,
  a lighter island, and many small fixes to Remote, cleaning, games,
  installer and translations.
- Tasso Zip 1.3.6 and Tasso PDF 1.1.6 in the same installer.
- More privacy: your Windows user name no longer ends up in Tasso's logs.

------------------------------------------------------------
WHAT'S NEW IN 3.3.2
------------------------------------------------------------
- Tasso Remote: use your PC from your phone, on your home Wi-Fi, without
  installing any app. Scan the QR code and you see the PC screen live, and
  you touch it with your fingers like your phone's screen; there are also a
  mouse, a keyboard, a remote for Netflix, YouTube and the others, and
  Tasso's buttons. It stays off until you turn it on: you find it in the
  menu on the left, under Settings > Remote. It only works with Tasso open
  with administrator permissions. Every phone has its own key: "Disconnect"
  logs it out at once and changes the QR code (it can only come back by
  scanning the new QR code or typing the 6-digit code), "Disconnect all"
  logs everyone out and changes the QR code. At most 8 devices.
- Program updates: a bar shows how far along you are. If you turn on
  "Update everything automatically", Tasso asks you to confirm once, then
  installs the ticked programs by itself.
- Programs that do not update: under the name Tasso tells you why, in plain
  words (for example "it updates itself when you open it" or "it is
  installed in a way winget cannot update"), and there is the "Exclude from
  updates" button. Excluded programs stay at the bottom of the list, also
  after a restart or a Tasso update: tick them again to get them back.
- Device that will not start (code 10): in the step-by-step guide Tasso
  explains the complete shutdown (Windows fast startup does not switch off
  completely) and, if you want, does it with "Shut down the PC completely",
  always after you confirm and never while Tasso is working or Boost is on.
- Movies and series: on the island Netflix, Prime Video, Disney+ and
  Paramount+ show with their name and the island no longer grows at every
  episode.
- Living Tasso: 10 new faces and holiday faces (Christmas, New Year,
  Easter, Halloween and the others). Holidays can be turned off in the
  island settings.
- Processor temperature: if HWiNFO is open but the temperature doesn't
  arrive, Tasso reopens it by itself with the right options. If that's not
  enough, it tells you why. An HWiNFO found on the Desktop, in Downloads or
  in Documents only opens if it has its author's digital signature.
- HWiNFO starts by itself: if the processor temperature doesn't arrive,
  Tasso opens the HWiNFO you already have by itself (only with the right
  signature). It is on by default, also for those who update: Windows may
  ask for your permission until you use "Set up HWiNFO". You turn it off
  in Settings > Processor temperatures ("Start HWiNFO automatically for
  temperatures"). If you close HWiNFO yourself, Tasso won't reopen it for
  12 hours. A tap on "CPU temp." always opens it.
- Set up HWiNFO: in Settings > Processor temperatures, a button copies
  HWiNFO into a protected Tasso folder (Program Files\Tasso\strumenti\
  HWiNFO), after checking the copy's signature. From there Tasso always
  opens it without Windows prompts; your HWiNFO stays where it is. If you
  later download a newer HWiNFO, Tasso updates the copy by itself (with
  HWiNFO closed), or shows you "Update the HWiNFO copy".
- Remote with several screens: if the PC has several screens, at the top
  of the phone you choose which one to see and use (1, 2, 3...).
- Windows update files (Windows Update cache): if Windows is updating,
  Tasso waits and cleans them at the end of the cleanup.
- Steadier island: it no longer jumps when the size of what it shows
  changes.
- More complete cleanup: it cleans more browsers and more apps. Passwords,
  cookies, logins and game saves are never touched.
- Stronger Boost: it slows down known background programs, pauses
  Windows Search and tells you what it really did, with the real figures.
  It does not touch the game's priority. It always puts everything back
  as it was (with "Put it back", closing Tasso or after 30 minutes
  without games).
- Test Boost: with the game open it measures the real FPS without and with
  the Boost (about 4 minutes) and tells you in one sentence if
  it helps. The real numbers are under "Details".
- Do you like Tasso?: give a rating with Tasso's faces (also from
  Settings). Only the face, the note, the version and the language are
  sent.
- Tasso Zip 1.3.5 and Tasso PDF 1.1.5 in the same installer. Tasso Zip:
  if you had turned off the right-click menu or the double-click on
  archives, they stay off after the update too; with "Extract here" two
  files with the same name no longer overwrite each other (the second one
  becomes "(2)"). Tasso PDF: Redact also removes hidden text from the file
  (scripts, metadata, form data) and Repair removes scripts and links that
  start programs.

------------------------------------------------------------
WHAT'S NEW IN 3.3.1
------------------------------------------------------------
- Living Tasso: on the closed island, top left, instead of the word TASSO
  there is Tasso, who changes face depending on what happens (Boost on,
  game over, disk almost full, music, microphone off...). The faces are
  explained in the island settings, under "Tasso's faces". You can also
  turn it off there.
- If you install Tasso now, the island is solid black. If you update, you
  keep your choices: transparency and theme don't change.
- Tidier island notifications: at most 30, each one goes away by itself
  after 2 hours and duplicates become one. The message alert is shorter
  and Tasso winks.
- "Needs HWiNFO open": one tap and Tasso opens HWiNFO, if it is installed.
  Without sensors the CPU column shows how busy the processor is.
- Clip button: the alert comes straight away, and if no game is open Tasso
  tells you.
- Games on the island: the last 5 plus "All". A tap on a game opens its
  page in Tasso.
- Tasso Zip 1.3.4 and Tasso PDF 1.1.4 in the same installer: windows in the
  middle and at the right size even on screens with high Windows scaling,
  and many small fixes.
- Many visual and translation fixes all over the program.

------------------------------------------------------------
WHAT'S NEW IN 3.3
------------------------------------------------------------
- Tasso Island: a small island on the edge of the screen with your PC's
  real numbers, music, notifications and your panels. It opens when you
  move the mouse over it or with Ctrl+Alt+B, and you change it on the Tasso
  Island page. If you don't want it, hide it from the menu of the icon next
  to the clock. Message notifications, free games and deals start off.
- Opening without the Windows prompt: the first time you open Tasso, it asks
  you ONCE whether it should open straight away, without the Windows prompt
  every time. Yes: Tasso prepares a Windows task that opens it as
  administrator without asking. No: Windows asks for permission every time.
  Change your mind any time in Settings ("Open Tasso without the Windows
  prompt"). The installer no longer decides this on its own.
- The Discord bot (the !stato command) is gone. The Discord report with your
  channel's address (webhook) stays, in Settings.
- Tasso Zip 1.3.3 and Tasso PDF 1.1.3 in the same installer, with the
  latest fixes.
- Better game translator, as if the game had been made in your language:
  the translation is written over the game's text, in its place, and the
  dark box comes back only on difficult backgrounds. There is a glossary for
  each kind of game (shooter, RPG, strategy, survival, racing, sports,
  simulation), picked automatically from the game's name or its menus (for
  now for Italian). The same item is always translated the same way,
  commands and objectives sound more natural, signs on two lines are
  translated whole, no more half-translated sentences. And it's faster:
  subtitles and dialogue come first, and screens you have already seen
  (pause menu, inventory) are translated right away.
- Processor temperature: Tasso reads it from HWiNFO (with Shared Memory
  Support turned on), LibreHardwareMonitor or OpenHardwareMonitor, without
  installing anything; if none of them is open, it shows an estimate from
  Windows ("thermal zone"). You see it on the Home page, in Hardware and on
  each game's page, with the source in small print: green up to 80 C,
  yellow up to 90, red above. The "High temperature" alert comes above
  90 C, never from the estimate.
- Fixes after the Hytale test: the translator recognizes games started from
  a launcher, never translates Tasso's windows or browser pages, leaves
  names and badly read lines alone; the box is solid and easy to read, with
  an X to close it, and F7 turns it off. In the library, launchers added by
  hand show up without the word "Launcher".

------------------------------------------------------------
WHAT'S NEW IN 3.2
------------------------------------------------------------
- Optimize everything, on the Home page: just one button. Tasso measures
  the PC, sets up Windows and shows you the difference, before and after.
  In Gaming it gets the PC ready for playing (Game Mode, graphics card,
  notifications paused while you play and more). In Office it gets it
  ready for work (fewer animations, no Windows tips, longer battery
  life). Every change can be put back as it was, one at a time or all
  together, also with "Put everything back as it was before Tasso" and
  when you remove Tasso.
- Badge card: at the end of Optimize everything and of the PC score you
  get your card with the result, in the colors of your theme, square or
  vertical, to copy or save as a picture.
- Tasso calls you by name: type your name in the installer or in Settings
  ("Your name") and Tasso greets you. Tasso Zip and Tasso PDF use it too
  and, if you like, it appears on your card. It stays only on your PC and
  never goes on the internet. Names in every language of the world are fine.
- Meeting mode on the Home page (Office): one button next to CLEAN UP,
  before the call.
- Desktop backgrounds that match the theme: when you choose a theme (for
  example Gold or Neon RGB) Tasso asks whether you want the matching
  background too, sharp even on 4K screens. It is optional: you can say no,
  and "Put mine back" brings back your previous background. Only for Tasso
  installed with the installer.
- PC score, renewed: it also counts the graphics card, the full RAM picture and,
  when possible, the cooling. At the end you get your "business card" with
  the score, to copy or save as a picture.
- Get help from a friend: in Fix a problem there is a simple guide to get
  remote help with Windows Quick Assist (or to help someone), with warnings
  against scams.
- Better balance between Gaming and Office. In Gaming, in Fix a problem,
  there are the "Everyday problems" (Wi-Fi, zip files, screens, keyboard,
  battery, wrong time...), "Test microphone and headset" and "Who is using
  the webcam and microphone", and smart alerts now also come in Gaming
  (while you play with the Boost only the temperature and disk ones).
  Choosing Gaming the first time doesn't change anything on the PC. In
  Office, in Fix a problem, there are also "The PC gets hot", "A
  program won't start (a .dll file is missing)", "The PC freezes with big
  files", "The sound crackles in calls" and "The screen goes black".
- More security behind the scenes: the copies of translated games and Tasso's
  files are better protected, and when you remove Tasso the game copies are
  never lost.
- Scheduled cleanup: it waits until you close the game.
- File backup: Tasso warns you if you choose the wrong folder (one of those
  you are copying).
- Office: Meeting mode is separate for each user of the PC.
- Office: 5 new restful dark themes in Settings > Appearance: Graphite,
  Forest, Plum, Teal and Taupe (with their own icons). Sage and Lavender are
  gone: if you used them, Tasso switches you to Paper and Pearl.
- Language changes right away: choose the language in Settings and Tasso
  switches instantly, without closing and reopening.
- Safer Boost: Tasso only uses settings documented by Microsoft. "Priority
  to games" and "Low-latency network" no longer turn on; if you had them on,
  you can turn them off and they go back to how they were.
- Lots of fixes: Health & problems and Fix a problem tell you what they
  really find; program updates ask first and only touch the ones with a
  check mark; "Privacy: restore" puts back the values you had before; the
  cleanup every 2 weeks is described correctly in every language; and lots
  of small things (translation, games, Office).

------------------------------------------------------------
WHAT'S NEW IN 3.1.1
------------------------------------------------------------
- "One click and leave the house" cleanup: in the cleanup window choose
  "Update Windows too" (done last, after the whole cleanup) and
  "When it's done": Leave on, Restart or Shut down. Before restarting or
  shutting down Tasso warns you for 60 seconds and you can cancel.
- During the cleanup the PC does not go to sleep; if the laptop is on battery
  Tasso tells you before starting.
- Windows updates with real progress ("Installing 3 updates: 2 of 3 done");
  if Windows is already waiting for a restart the step is skipped.
- When you come back, after the restart: "Welcome back! Everything is done"
  with the space freed, the updates installed and any skipped steps.
- Fixed: on some PCs "Restart now" showed the countdown but the PC did not
  restart. Now Tasso checks that Windows accepted it and, if not, tells you
  and tries again.

------------------------------------------------------------
WHAT'S NEW IN 3.1
------------------------------------------------------------
- New, simpler menu: Home, Games, Clean & fix, Settings.
  At the top you pick Gaming or Office: each one shows only what you need.
- TASSO TRANSLATE: games translated on screen.
  Press F7 in the game: the English text is covered by the translation, in the
  same place, with the same size and colour as the game.
  Keys: F7 on/off, F9 pick an area, F10 translate again, F11 automatic,
  F8 history, Ctrl+Alt+I show the English. The keys never reach the game.
  These are the default keys: change them in Games > Settings > Shortcut keys.
  It runs on your PC, no subscription: an AI on your graphics card polishes the
  translation (automatic level, or Small, Medium, Large or Off).
  Other players' chat is translated too, next to the game's chat.
  In games with anti-cheat Tasso translates the screen; translating inside the game's
  files is off and only turns on if you choose it, game by game, after the warning
  about the risk of a ban.
- Games page: your library, a page for every game and "Prepare the game",
  a step-by-step guide that tunes the game and the translation.
- A more honest Boost: it says what it really does, measures real FPS, and
  "Restore original" puts back everything.
- Refresh rate: Tasso only offers the rates your monitor declares (up to
  1000 Hz) and goes back on its own if you don't confirm within 15 seconds.
- Graphics card drivers inside Tasso: NVIDIA downloaded only from the NVIDIA site with
  NVIDIA's signature checked, AMD from Windows Update; Tasso first tries to create a restore
  point (if it can't, it tells you and you decide), and you can go back to the previous driver.
- Live hardware: part names and CPU temperature.
- In-game overlay your way: what to show and in which corner.
- 14 more game problems in Fix a problem.
- OFFICE, new in Clean & fix > Fix a problem:
  "Ready for the video call?" tests webcam, microphone, speakers and internet;
  "Meeting mode" turns off notifications, OneDrive and updates during the call
  and puts everything back afterwards; "Who used the webcam and microphone";
  "Lock the PC when you get up".
- Light, soft themes for Office (Settings > Appearance).
- "Update Tasso by itself": when a new version is out Tasso tells you and
  updates, never while a game is open.
- Lots of fixes from strict reviews: security, English, accessibility.

------------------------------------------------------------
WHAT'S NEW IN 3.0
------------------------------------------------------------
- Safer: the Windows programs Tasso uses always start from the system folder.
- If Tasso ever closes because of a serious error, the reason is saved in
  %LOCALAPPDATA%\Tasso\logs\crash.txt: send it to tasso.services@proton.me and I'll fix it.
- Write to us (Settings and Info): send an idea, a problem or a comment, with
  up to 2 photos. I read them all.
- If you like, anonymous statistics to help improve Tasso: it asks once, and you
  can change your mind in Settings. Never your name, files or IP address.
- "Open any file" is not in this version: it comes back, better, in one of
  the next versions.
- Tasso.exe Properties now show the right version.
- Small code cleanups.

------------------------------------------------------------
WHAT'S NEW IN 2.6.2
------------------------------------------------------------
A big check-up of the whole program, with lots of fixes:
- Normal mode now puts back YOUR settings (mouse, screen turn-off, power plan)
  instead of the factory ones.
- More careful scheduled cleanup: from the Recycle Bin it only removes what was thrown
  away more than 7 days ago, and the long jobs don't start if the laptop is on battery.
- Windows repair: it now tells you the real result, and if Windows is waiting for a
  restart, it tells you before starting.
- The backup (restore point) lets you know if it couldn't create a new one.
- Old graphics drivers: the last two are always kept, so you can go back.
- Open any file: it now recognizes folders and shortcuts to folders and opens them
  in File Explorer.
- Autoclicker: it stops if one of the best-known games with anti-cheat is open
  (Valorant, LoL, Fortnite, Apex, Call of Duty, BattlEye), so you don't get banned.
- Performance+: more honest and accurate tips for your processor, your graphics card
  (Radeon too) and your RAM; on laptops it doesn't suggest things that can't be done.
- Safer one-click update, more reliable scheduled tasks, and lots of small fixes to
  text and screens (small screens too).

------------------------------------------------------------
WHAT'S NEW IN 2.6.1
------------------------------------------------------------
- Tasso updates are now in Settings, on a tab of their own. When a new version
  comes out, an alert shows up in Home that takes you there.

------------------------------------------------------------
WHAT'S NEW IN 2.6
------------------------------------------------------------
DETECT PROBLEMS
- The menu is now in groups: Problems, Speed, Files & programs, PC & network, Other.
- At the top of the menu, together with Fix problems (and as a button in Home). One click
  and Tasso checks for 58 different problems in about a minute (printers, internet, Word,
  Excel, Outlook, OneDrive, devices, keyboard, Windows and, in Gaming mode, games).
- It doesn't change anything: it only shows you the problems it really found, each
  with Fix.
- Some problems only show up when they happen (e.g. a black second screen): for
  those, use Fix problems, with the search.
- Internet: instead of data usage there's now "Your connection", with useful tips
  (e.g. "connect to the 5 GHz network" if your router has it, or "use a cable").

TWO MODES: GAMING AND OFFICE
- The first time you open Tasso, you choose Gaming or Office. You can switch whenever you
  want with the button at the top left, under the logo: it only changes how Tasso looks,
  not the PC.
- Gaming: all of Tasso, with games, FPS, server ping, Turbo and Performance+.
- Office: simpler and calmer, soft, light colors, a cuter badger; no games, FPS or
  ping. 6 new themes: Office, Paper, Sage, Lavender, Night and Slate (8 in all, with
  Ice and Sand).
- Gaming: 3 new game problems (mouse aim, game that minimizes by itself, slow
  downloads), your library at the top of the Games page, Performance+ reorganized.
- ONE-CLICK UPDATE: in Settings there's "Tasso updates". When a new version comes out,
  an alert shows up in Home that takes you there: click "Update now", and Tasso
  downloads the new version from the official page, checks that the file is the right
  one and reopens by itself. It works from 2.6 onward.
- Scheduled cleanup: besides Classic, Normal and Medium, you can now also choose
  Deep (about 50 min) or Extreme (about an hour and a half). They aren't turned on
  by themselves: you choose them. If a restart is needed at the end, Tasso doesn't do it
  by itself.

THE 100 OFFICE PROBLEMS (in Fix problems, with the search)
- Fix problems is split into sections: Office, Gaming and Windows, with a single search
  at the top: type the problem (e.g. "printer", "zip", "password") and you'll find it.
- Offline or wrong printers, Print to PDF, network and USB printers, scanners.
- Word, Excel and Adobe: official Office repair, updates, unsaved documents, programs
  that close or stay blank, sign-in and license, file "locked by another user",
  wrong dates and CSV files, Acrobat Reader not working.
- Outlook: won't open, search, email that doesn't arrive or doesn't update, mailbox
  too big, passwords, attachments, reminders, classic Outlook, links and "Send to".
- Teams and meetings: cache, microphone, webcam (including "in use by another program"),
  Bluetooth headphones, speakers, notifications, volume that goes down during calls.
- Files and zip: wrong program, zips that won't open, names too long, locked files,
  files deleted by mistake or hidden, full disk, right-click menu.
- Network: Wi-Fi, cable, VPN, network drives, proxy, "metered" network, slow internet,
  Remote Desktop, blocked websites, laptop on a different network.
- Screens, mouse and keyboard: second monitor, projector, screen that's rotated or
  turns off, brightness, screenshots, USB, mouse, touchpad, Num Lock, Sticky Keys,
  Windows key, battery, clipboard history.
- Windows and accounts: File Explorer, taskbar and icons, frozen programs, PC slow right
  now, Fast startup, wrong time, OneDrive and duplicate files, activation, temporary
  profile, expiring password, BitLocker, suspicious programs.
- Safe: it never deletes documents, saves the settings before changing them and never
  closes Word, Excel or Outlook if they're open. Where something can't be done
  automatically, Tasso says so and explains what to do.

------------------------------------------------------------
WHAT'S NEW IN 2.5
------------------------------------------------------------
CLEANUP
- 5 levels: 1 Classic (one minute), 2 Normal, 3 Medium (recommended), 4 Deep,
  5 Extreme. Each one also does everything the levels before it do.
- Scheduled cleanup in Home: choose the day, time, level (Classic, Normal, Medium; Deep or
  Extreme too if you want) and whether to run it every week or every 2 weeks. If the PC was off,
  it runs as soon as you turn it on. If Tasso is already open, it does the cleanup
  itself without opening a second window.
- PC score: measures the speed of the components and how "light" Windows is, also before
  and after each cleanup, so you can see how much it helped. Since 2.6 all scores go
  from 1 to 100, with the overall score and the rank.
- Duplicate files and large files in other folders too (external drives included), with
  a 100 MB / 300 MB / 1 GB limit and a warning on files not touched in over a year.
- Shred files: several files at once, with an honest explanation about SSDs.

GAMES
- Game profile: choose once what you need (power, gaming commands, overlay, automatic
  game mode) and turn it on with one switch. IT STAYS ON even if you turn off or restart
  the PC: every time the PC starts, Tasso checks and puts back whatever Windows or the
  PC maker's program has changed. It only turns off when you turn it off.
- Per-game power: choose a game and "High power" or "Maximum power": Tasso sets it by
  itself when you open that game and removes it when you close it.
- Game server ping (League of Legends, TFT, Valorant, CS2, Dota 2, Fortnite and other
  games on Amazon servers): ms, jitter and lost packets, with the best server.
- Tune with Tasso: recommended graphics settings for each game, based on the type of
  game and your PC.
- Gaming commands explained in plain words: what it does, when it helps, whether there
  are any risks.

FIX PROBLEMS
- 10 gamer problems with one button each: stuttering game, low FPS, high ping,
  game won't start (official Microsoft Visual C++, DirectX, .NET), Steam/Epic/launchers
  that won't open, black screen or wrong resolution, controller/headset/microphone,
  Xbox app and Game Pass, anti-cheat errors (Vanguard, Easy Anti-Cheat, BattlEye),
  Discord not working or people can't hear you.
- Drivers for the whole PC: AMD Radeon, NVIDIA or Intel graphics card, audio, headphones,
  mouse, keyboard, network, Bluetooth, webcam... Tasso lists them, finds the ones with
  problems (Repair button), looks for new drivers on Windows Update (Microsoft-certified)
  and installs them; for everything else it opens the brand's official website (NVIDIA
  App, AMD, Intel, Logitech, Razer, Corsair, SteelSeries, motherboard...). Never "free
  driver" websites.

PROGRAMS AND FILES
- Program updates: see which programs have a new version and update them one by one
  or all at once (winget, free, already built into Windows).
- Real icons for installed programs, startup programs and open programs.
- Open any file: Tasso looks INSIDE the file and figures out what it really is (even if
  the name is wrong or has no extension). If the right program is missing, it suggests
  a free, reliable one (7-Zip, VLC, LibreOffice, Acrobat Reader...): it installs it
  in one click or opens the official download page for you.
- Startup apps match Task Manager, including Store apps.

SAFETY AND CONVENIENCE
- Undo (Settings): the list of everything Tasso has changed, with a button to put each
  thing back as it was, or everything at once. Turning off or restarting the PC does
  NOT put anything back: things only go back when you decide.
- Vault: 4-digit, 6-digit or 7 to 12-digit PIN, or no PIN (it opens by itself with
  your Windows account: handy, but anyone who uses your account can see the passwords).
- Richer PC status on Discord, every 3/6/12/24 hours and on request with !stato.
- "All tools" opens with all sections expanded.

FIXES
- Internet > Internet usage: the "Refresh" button now shows that it's working and
  the time of the last refresh.
- High performance: on PCs that only have the "Balanced" plan (many new laptops)
  nothing used to happen; now Tasso creates the plan or uses "Best performance".
- Scheduled cleanup: if Tasso was already open, it didn't clean; now it does.
- Gaming commands: when you turn them off, they go back to exactly the value they had
  before Tasso.
- Vault: wrong attempts stay counted even if you close Tasso, and it locks by itself
  after a while if you don't use it.
- Security: web pages, games and downloaded files now open as normal programs,
  not with Tasso's administrator rights.
- Open any file: if a "disguised" file (e.g. photo.jpg) is really a program,
  Tasso says so clearly and doesn't open it by itself.
- High performance: it no longer creates a new copy of the power plan for every game;
  fixed the "Power saver" plan in Quiet mode.
- Maximum power for a game now really switches to Competitive FPS even if you were in
  Gaming mode.
- Anti-cheat: Vanguard (Valorant, LoL) is set back to automatic as Riot asks,
  including the part that starts with Windows (vgk).
- Xbox and anti-cheat: Tasso says "fixed" only if it really fixed it.
- Drivers: "Repair" never leaves the keyboard, mouse or disks turned off; optional
  drivers aren't installed unless you check them.
- The game won't start: Visual C++ that's already installed in a newer version now
  shows as fine.
- Scheduled cleanup runs even when the laptop is on battery.
- Duplicate and large files: never inside Windows.old and the recovery folders.
- The window for choosing a folder opens on top of Tasso, not behind it.
- Interface: tidier layout in a narrow window, "Check for updates" writes in the right place,
  switches always up to date, lots of small fixes.

------------------------------------------------------------
WHAT'S NEW IN 2.4
------------------------------------------------------------
- Subfolders: "All tools" is now split into tidy sections you can collapse.
- Deep uninstaller: after you uninstall a program, Tasso finds the leftovers in the
  folders AND in the registry and removes them (folders to the Recycle Bin, registry with
  an automatic backup). More thorough than a normal uninstall.
- New "Performance+" section (safe overclocking): it reads your components and guides
  you step by step (performance profile, EXPO/XMP for RAM, MSI Afterburner for the
  graphics card, guided undervolting for the processor). Tasso doesn't change clock
  speeds or voltages by itself: it opens the official tools and suggests safety margins.
- One-click backup of photos and documents to a USB stick or external drive (it copies,
  it doesn't move).
- "Create a Desktop shortcut".
- Wi-Fi alert: if you're on the 2.4 GHz band, it suggests switching to 5 GHz.
- Custom alerts: you choose what you want to be alerted about (temperatures, disk,
  memory...).
- New "Beast" theme (fierce purple).
