"""Genera il manuale d'uso di Tasso in PDF (A4)."""
import sys
from reportlab.lib.pagesizes import A4
from reportlab.lib.units import mm
from reportlab.lib import colors
from reportlab.lib.styles import ParagraphStyle
from reportlab.lib.enums import TA_CENTER
from reportlab.platypus import (BaseDocTemplate, PageTemplate, Frame, Paragraph, Spacer, Table, TableStyle,
                                Image, PageBreak, KeepTogether, NextPageTemplate, CondPageBreak)
from reportlab.pdfbase import pdfmetrics
from reportlab.pdfbase.ttfonts import TTFont

OUT, LOGO = sys.argv[1], sys.argv[2]
import os
GF = os.environ.get('TASSO_FONTS', '/usr/share/fonts/truetype/google-fonts/').rstrip('/') + '/'
pdfmetrics.registerFont(TTFont('Pop', GF + 'Poppins-Regular.ttf'))
pdfmetrics.registerFont(TTFont('PopB', GF + 'Poppins-Bold.ttf'))
pdfmetrics.registerFont(TTFont('PopM', GF + 'Poppins-Medium.ttf'))
pdfmetrics.registerFont(TTFont('PopL', GF + 'Poppins-Light.ttf'))
pdfmetrics.registerFont(TTFont('PopI', GF + 'Poppins-Italic.ttf'))
from reportlab.pdfbase.pdfmetrics import registerFontFamily
registerFontFamily('Pop', normal='Pop', bold='PopB', italic='PopI', boldItalic='PopB')

INK = colors.HexColor('#121522')
MUTED = colors.HexColor('#5A6075')
GREEN = colors.HexColor('#0FA46E')
GREEN_BG = colors.HexColor('#E7F8F1')
VIOLET = colors.HexColor('#6E48D8')
VIOLET_BG = colors.HexColor('#F0EBFF')
AMBER = colors.HexColor('#B86E00')
AMBER_BG = colors.HexColor('#FFF4E0')
RED = colors.HexColor('#C9372C')
RED_BG = colors.HexColor('#FDECEA')
BLUE = colors.HexColor('#2563C9')
LINE = colors.HexColor('#E3E6EF')
DARK = colors.HexColor('#07080D')

W, H = A4
M = 18 * mm

st = {
    'h1': ParagraphStyle('h1', fontName='PopB', fontSize=22, leading=27, textColor=INK, spaceBefore=4, spaceAfter=8),
    # GR-04 (3.3.2): keepWithNext, un titolo non resta mai da solo in fondo alla pagina
    'h2': ParagraphStyle('h2', fontName='PopB', fontSize=13.5, leading=18, textColor=INK, spaceBefore=12, spaceAfter=4, keepWithNext=1),
    'p': ParagraphStyle('p', fontName='Pop', fontSize=10, leading=15, textColor=INK, spaceAfter=6),
    'small': ParagraphStyle('small', fontName='Pop', fontSize=8.8, leading=12.5, textColor=MUTED),
    'li': ParagraphStyle('li', fontName='Pop', fontSize=10, leading=14.5, textColor=INK, leftIndent=14, bulletIndent=2, spaceAfter=3),
    'num': ParagraphStyle('num', fontName='Pop', fontSize=10, leading=14.5, textColor=INK, leftIndent=18, bulletIndent=0, spaceAfter=4),
    'cell': ParagraphStyle('cell', fontName='Pop', fontSize=9, leading=12.5, textColor=INK),
    'cellb': ParagraphStyle('cellb', fontName='PopB', fontSize=9, leading=12.5, textColor=INK),
    'kicker': ParagraphStyle('kicker', fontName='PopB', fontSize=9, leading=12, textColor=GREEN, spaceAfter=2),
    'toc': ParagraphStyle('toc', fontName='Pop', fontSize=11, leading=20, textColor=INK),
}


def P(t, s='p'):
    return Paragraph(t, st[s])


def bullets(items, s='li'):
    return [Paragraph(x, st[s], bulletText='•') for x in items]


def steps(items):
    return [Paragraph(x, st['num'], bulletText='%d.' % (i + 1)) for i, x in enumerate(items)]


def box(title, body, fg, bg):
    inner = [Paragraph('<font name="PopB" color="%s">%s</font>' % (fg.hexval().replace('0x', '#'), title), st['p'])]
    for b in body if isinstance(body, list) else [body]:
        inner.append(b if not isinstance(b, str) else Paragraph(b, st['p']))
    t = Table([[inner]], colWidths=[W - 2 * M])
    t.setStyle(TableStyle([
        ('BACKGROUND', (0, 0), (-1, -1), bg),
        ('LINEBEFORE', (0, 0), (0, -1), 3, fg),
        ('LEFTPADDING', (0, 0), (-1, -1), 12), ('RIGHTPADDING', (0, 0), (-1, -1), 12),
        ('TOPPADDING', (0, 0), (-1, -1), 9), ('BOTTOMPADDING', (0, 0), (-1, -1), 5),
    ]))
    return KeepTogether([Spacer(1, 4), t, Spacer(1, 8)])


def table(rows, widths, head_bg=INK):
    th = ParagraphStyle('th', parent=st['cellb'], textColor=colors.white)
    data = [[Paragraph(c, th if i == 0 else st['cell']) for c in r] for i, r in enumerate(rows)]
    t = Table(data, colWidths=widths, repeatRows=1)
    t.setStyle(TableStyle([
        ('BACKGROUND', (0, 0), (-1, 0), head_bg),
        ('ROWBACKGROUNDS', (0, 1), (-1, -1), [colors.white, colors.HexColor('#F6F7FB')]),
        ('LINEBELOW', (0, 0), (-1, -1), 0.5, LINE),
        ('VALIGN', (0, 0), (-1, -1), 'TOP'),
        ('LEFTPADDING', (0, 0), (-1, -1), 7), ('RIGHTPADDING', (0, 0), (-1, -1), 7),
        ('TOPPADDING', (0, 0), (-1, -1), 6), ('BOTTOMPADDING', (0, 0), (-1, -1), 6),
    ]))
    return KeepTogether([Spacer(1, 4), t, Spacer(1, 10)])


def chapter(n, title, kicker):
    return [CondPageBreak(90 * mm), Spacer(1, 6), P(('CHAPTER %d' % n) + ('  ·  ' + kicker if kicker else ''), 'kicker'), P(title, 'h1')]


# ---------------- pagine ----------------

def cover(c, doc):
    c.saveState()
    c.setFillColor(DARK)
    c.rect(0, 0, W, H, fill=1, stroke=0)
    c.setFillColor(colors.HexColor('#1B1240'))
    c.circle(W - 40 * mm, H - 30 * mm, 95 * mm, fill=1, stroke=0)
    c.setFillColor(colors.HexColor('#0C2A20'))
    c.circle(30 * mm, 40 * mm, 80 * mm, fill=1, stroke=0)
    c.drawImage(LOGO, W / 2 - 32 * mm, H / 2 + 8 * mm, 64 * mm, 64 * mm, mask='auto')
    c.setFillColor(colors.white)
    c.setFont('PopB', 54)
    c.drawCentredString(W / 2, H / 2 - 18 * mm, 'TASSO')
    c.setFont('PopM', 13)
    c.setFillColor(colors.HexColor('#C9CDE0'))
    c.setFont('Pop', 15)
    c.drawCentredString(W / 2, H / 2 - 48 * mm, "User manual")
    c.setFont('PopL', 11)
    c.drawCentredString(W / 2, H / 2 - 57 * mm, 'Cleans, repairs and boosts your PC. In one click.')
    c.setFont('Pop', 9)
    c.setFillColor(colors.HexColor('#8B91A7'))
    c.drawCentredString(W / 2, 18 * mm, 'Version 3.3.5  ·  Windows 10 and 11  ·  2026')
    c.restoreState()


def page(c, doc):
    c.saveState()
    c.setStrokeColor(LINE)
    c.setLineWidth(0.6)
    c.line(M, H - 12 * mm, W - M, H - 12 * mm)
    c.setFont('PopB', 8.5)
    c.setFillColor(INK)
    c.drawString(M, H - 10 * mm, 'TASSO')
    c.setFont('Pop', 8.5)
    c.setFillColor(MUTED)
    c.drawString(M + 14 * mm, H - 10 * mm, "User manual")
    c.drawRightString(W - M, 10 * mm, str(doc.page))
    c.restoreState()


doc = BaseDocTemplate(OUT, pagesize=A4, leftMargin=M, rightMargin=M, topMargin=18 * mm, bottomMargin=17 * mm,
                      title="Tasso - User manual", author='Tasso', subject='Tasso 3.3.5 manual')
frame = Frame(M, 17 * mm, W - 2 * M, H - 35 * mm, id='f', leftPadding=0, rightPadding=0, topPadding=0, bottomPadding=0)
doc.addPageTemplates([PageTemplate(id='cover', frames=[frame], onPage=cover), PageTemplate(id='body', frames=[frame], onPage=page)])

S = []
S += [NextPageTemplate('body'), PageBreak()]

from xml.sax.saxutils import escape as _esc
UFFICIO = [
    ('Printing & scanners', [
        ('of_print_offline', 'The printer says "offline"', 'Restarts the print service, unchecks "Use Printer Offline" and checks whether network printers respond.'),
        ('of_print_default', 'It always prints on the wrong printer', 'Turns off "Let Windows manage my default printer" (which changes it on its own) and lets you pick the right one once and for all.'),
        ('of_print_pdf', '"Print to PDF" is missing', 'Brings back the "Microsoft Print to PDF" printer, the one that saves any document as a PDF.'),
        ('of_print_find', "I can't find the printer (or other PCs) on the network", 'Turns on the Windows services that look for printers and PCs on the office network. If the network is "Public", it explains why they\'re hidden.'),
        ('of_print_usb', "The USB printer doesn't show up", 'Makes Windows look again for printers connected by cable, and restarts stuck printers and the print service.'),
        ('of_scan', "The scanner doesn't work", 'Restarts the Windows service for scanners and cameras, unblocks stuck scanners and opens the scanning program.'),
    ]),
    ('Word, Excel, Office & Adobe', [
        ('of_office_repair', 'Office freezes or shows errors', 'Runs the official Microsoft Office "Quick Repair", no internet needed. Your documents and settings are kept. Office must be closed.'),
        ('of_office_update', 'Update Office', 'Downloads and installs the official updates for Word, Excel, Outlook and PowerPoint. Many errors go away this way.'),
        ('of_office_lost', "I lost a document I hadn't saved", "Looks for the automatic copies made by Word, Excel and PowerPoint in the last 14 days and puts them in a folder in Documents. Doesn't delete anything."),
        ('of_office_crash', 'Word or Excel closes as soon as you open it', 'Sets aside the damaged Word template (Normal.dotm, Word makes a new one) and tells you which add-ins start with Office.'),
        ('of_office_login', 'Office keeps asking you to sign in or says "unlicensed"', "Clears Office's saved sign-in and passwords (backing up the registry first): then you sign in once with your account and everything works again."),
        ('of_office_addins', 'The Teams button is missing in Outlook', 'Turns Outlook\'s "Teams Meeting" add-in back on when it disappears and clears the Office add-in cache.'),
        ('of_office_gpu', 'Word or Excel is slow, flickers or stays blank', "Turns off Office's graphics acceleration, the most common cause of white windows, flickering and stuttering while you scroll. You can undo it."),
        ('of_office_cache', "Word or Excel won't save to OneDrive or SharePoint", 'Sets aside Office\'s document cache (it gets damaged and blocks online saving, "Upload pending"). Office makes a new one. Doesn\'t delete anything.'),
        ('of_office_protected', 'A downloaded file opens in "Protected View"', "Explains why Word and Excel open files from the internet as read-only and how to unblock only the ones you trust. It doesn't turn off the protection: it guards against viruses in emails. It checks and explains."),
        ('of_excel_locked', 'The file is "locked by another user"', 'Closes copies of Word, Excel and PowerPoint left open in the background with no window (often the "other user" is you) and explains what to do if a coworker really has the file open.'),
        ('of_regional', 'Wrong dates, decimals or CSV files in Excel', 'Shows the date and number formats Windows gives Excel and opens the settings to pick your country, plus tips for CSV files that end up in one column.'),
        ('of_adobe', "Adobe Acrobat Reader won't open PDFs or freezes", "Closes Acrobat if it's frozen, moves its broken settings aside (it starts fresh) and runs Adobe's official repair. Your PDFs are not touched."),
    ]),
    ('Outlook & email', [
        ('of_outlook_open', "Outlook won't open", 'If Outlook has been stuck with no window for more than 2 minutes, it closes it, then opens it again with the folder pane reset (the most common cause). Your mail and folders are kept.'),
        ('of_outlook_search', "Outlook search doesn't find my emails", 'Makes Windows rebuild the search index from scratch. It takes a few hours with the PC on, then search works fully again.'),
        ('of_outlook_mail', "Emails don't arrive or don't send", "Checks the internet, Microsoft's mail servers and disk space, and tells you where the problem is. You change the account settings yourself."),
        ('of_outlook_size', 'Outlook is slow: the mailbox is too big', "Measures Outlook's mail files and tells you if they're too big and what to do to make them smaller. Doesn't delete any emails."),
        ('of_outlook_pwd', 'Outlook keeps asking for the password', 'Removes old Outlook and Office passwords saved in Windows: you enter them again once and they stay.'),
        ('of_outlook_attach', "Outlook attachments won't open", "Empties the hidden folder where Outlook opens attachments, when it's full and gives errors. The files are moved to Documents, not deleted."),
        ('of_outlook_reminders', 'Outlook reminders are going crazy', 'Rebuilds the reminders list when old or duplicate ones show up, or none show up at all. Appointments and tasks are kept.'),
        ('of_outlook_ost', "Outlook doesn't update or shows empty folders", 'Sets aside the local Outlook file (.ost): Outlook downloads it again from the server with the right emails. Only for Microsoft 365, Exchange and Outlook.com accounts; with an IMAP account it touches nothing (calendar and contacts are only in the local file). Deletes nothing.'),
        ('of_outlook_classic', 'Outlook has changed: I want the old one back', 'If Windows switched to the "new Outlook" on its own, this sets classic Outlook back as the default (if it\'s installed) and opens it. Your emails are the same: only the program changes.'),
        ('of_links', "Links in emails won't open", 'Checks the default browser, the most common problem when Outlook says "organization\'s policies" or does nothing. Opens the right page to choose it again (Windows doesn\'t let programs do this). Checks and explains.'),
        ('of_mailto', '"No email program" when I send a file by email', 'Sets Outlook back as the Windows email program, the one used by "Send to > Mail recipient" and by other programs\' "Send by email" buttons. You can undo it.'),
    ]),
    ('Teams & meetings', [
        ('of_teams', "Teams is slow, blank or won't open", "Closes Teams and clears its cache, Microsoft's official fix. Chats, files and meetings are kept (they're online). If you're in a call it doesn't close it: it tells you and waits."),
        ('fix_game_crackle', 'The sound crackles in calls', 'Restarts Windows audio, turns off power saving on the USB ports (a common cause with USB headsets) and checks Bluetooth headsets in call mode. You can undo it.'),
        ('of_meet_mic', "People can't hear me in meetings", "Unmutes the microphone and turns up the volume if it's at zero, checks that Windows isn't blocking the microphone for Teams, Zoom and Meet and, only if it can't see it, restarts the audio."),
        ('of_meet_cam', "The webcam doesn't work", 'Tells you if the webcam is already being used by another program, turns it back on if it was off, restarts the camera service and checks the privacy settings.'),
        ('of_meet_bt', "Bluetooth headphones won't connect", 'Restarts Bluetooth and its audio services. It also explains why Bluetooth headphones sound worse during calls.'),
        ('of_meet_speaker', "I can't hear other people in meetings", "Unmutes the speakers and turns up the volume if it's at zero, restarts the audio only if Windows can't see them, and tells you where to pick the right headphones."),
        ('of_notif', "Teams and Outlook notifications don't arrive", 'Turns Windows notifications and Teams and Outlook notifications back on if they were off, and tells you how to check whether "Do not disturb" is on. You can undo it.'),
        ('of_cam_busy', 'The webcam is "in use by another program"', 'Tells you which program is using the webcam or microphone right now (Teams, Zoom, the browser...), so you know what to close. Checks and explains.'),
        ('of_sound_comm', 'The volume goes down by itself during calls', "Tells Windows to stop lowering music and other sounds when you're on a call in Teams or Zoom. You can undo it."),
        ('of_new_call', 'Ready for the video call?', "Tests webcam, microphone, speakers or headphones and internet in a few seconds. Tells you what works and what doesn't and, if needed, offers the fix with one button. Checks and explains."),
        ('of_new_meeting', 'Meeting mode', 'Press before a call: no notifications, OneDrive and Windows updates paused, PC at full power. When the call ends (with Tasso open) it turns itself off and puts everything back. Press again to turn it off right away.'),
        ('of_new_camlog', 'Who used the webcam and microphone', 'Shows which programs used the webcam and microphone in the last 30 days (with the last time for each) and who is using them right now. So you find out if someone is watching or listening. Checks and explains.'),
    ]),
    ('Files, folders & zip', [
        ('of_open_with', 'Files open with the wrong program', "Tells you which program opens PDFs, Word and Excel documents, photos, zip files and links, and opens the right page to change it (Windows doesn't let programs do this, for security). Checks and explains."),
        ('of_zip', ".zip files won't open or give an error", 'Checks what opens zip files, restores Windows\' "compressed folders" if an uninstalled program broke them, and tells you what to do with password-protected zips, blocked files and names that are too long.'),
        ('of_longpath', '"The file name is too long"', 'Turns on long paths in Windows (over 260 characters), useful with OneDrive, SharePoint and server folders. It also tells you how to shorten them, because some programs still have the limit.'),
        ('of_file_locked', 'I can\'t delete or rename a file ("it\'s open in another program")', "Closes the File Explorer preview and restarts File Explorer, which often keep the file busy. Folder windows will close: if you're copying files, wait until it's done."),
        ('of_deleted', 'I deleted a file by mistake', 'Tells you where it might be: Recycle Bin, OneDrive recycle bin, Previous versions, File History. Opens the Recycle Bin. If it isn\'t there, try Tasso\'s "Recover deleted files" tool. Checks and explains.'),
        ('of_hidden_files', "A folder or file has disappeared (maybe it's hidden)", 'Shows hidden files and folders and, if a USB stick has folders hidden by a virus (it happens a lot), makes them show up again. You can undo it.'),
        ('of_shortcuts', "Desktop icons that don't open anything anymore", "Finds desktop shortcuts that point to programs or files that are gone and moves them to a folder inside Documents (it doesn't delete them)."),
        ('of_folders_slow', 'Folders open slowly or with the wrong view', 'Resets the saved folder views (icons, columns, sort order), which get messed up over time and slow down File Explorer. With a backup. Your folders and files are not touched.'),
        ('of_explorer_home', 'File Explorer opens on "Home" instead of "This PC"', 'Makes File Explorer open straight to This PC, with drives, USB sticks and network drives in view. You can undo it.'),
        ('of_disk_full', 'The C: drive is full', "Tells you what takes up the most space (Downloads, Desktop, Documents, Recycle Bin, OneDrive, old Windows) and what you can safely free up. It doesn't delete anything on its own. Checks and explains."),
        ('of_context_menu', 'Windows 11: the right-click menu is short', 'Brings back the full right-click menu (like in Windows 10), without having to click "Show more options" every time. You can undo it.'),
    ]),
    ('Network, Wi-Fi & VPN', [
        ('of_wifi_drop', 'The Wi-Fi keeps dropping', 'Stops Windows from turning off the Wi-Fi to save power (the most common cause) and tells you how strong the signal is.'),
        ('of_wifi_conn', "The Wi-Fi won't connect", "Turns the Wi-Fi adapter back on if it's off, and restarts the Wi-Fi service and the adapter. Saved networks and passwords are kept."),
        ('of_vpn', "The VPN won't connect", "Restarts the Windows VPN services and the services of your office's VPN program (FortiClient, GlobalProtect, Cisco...), and sets the correct time."),
        ('of_vpn_dns', "With the VPN on, office websites won't open", "Clears the address memory (DNS), registers the PC on the network again and shows you which DNS servers it's using."),
        ('of_netdrive', 'Network drives have a red X', 'Checks your network drives (Z:, S:...) one by one, tells you which servers respond and opens the reachable ones to reconnect them.'),
        ('of_netpwd', 'The network folder keeps asking for a password', 'Shows you the passwords saved for the office servers and opens the place where you can fix them. You type the new password yourself.'),
        ('of_proxy', "The internet works but websites won't open", 'Checks the "proxy" (a checkpoint that all internet traffic must pass through): if one was left behind by a removed program and doesn\'t work, it turns it off (with a backup).'),
        ('of_ethernet', "The network cable is plugged in but doesn't work", "Checks the wired network adapter: if it's turned off it turns it back on, if it's slow it tells you to change the cable, then restarts it and asks the router for an address again."),
        ('of_metered', 'Updates and OneDrive stuck: "metered connection"', 'If the Wi-Fi network you use is marked as "metered", Windows and OneDrive won\'t download. Removes the mark from your home or office network (not from your phone\'s hotspot). You can put it back.'),
        ('of_net_slow', 'Internet is slow only on this PC', "Checks Wi-Fi signal, cable speed, VPN and the programs downloading or uploading in the background (OneDrive, updates). Tells you what's slowing things down. Checks and explains."),
        ('of_rdp', "Remote Desktop: black screen, slow, or won't connect", 'Clears the Remote Desktop image cache (it causes black screens and wrong pieces of windows) and checks whether the computers you connect to respond. Saved connections are kept.'),
        ('of_hosts', 'A work website is blocked for no reason', 'Checks the Windows "hosts" file, where old programs or forgotten lines can block or redirect sites like Microsoft, Google or your bank. It only sets aside the suspicious lines, with a backup. Family filters and blocks on leisure sites stay.'),
        ('of_static_ip', "The laptop can't get online on a different network", "If the network adapter has an address or DNS set by hand (from another network) that don't work here, it sets them back to automatic. It first saves the old values in a file, so you can put them back at the office."),
    ]),
    ('Screens & USB', [
        ('of_second_screen', 'The second screen is black', 'Looks again for connected screens and sets "Extend" (like Win+P), so the second monitor turns on next to the first.'),
        ('of_projector', 'The projector or TV shows nothing', 'Sets "Duplicate" (like Win+P): the projector or TV shows the same screen as the laptop.'),
        ('of_rotated', 'The screen is rotated', 'Turns sideways or upside-down screens the right way up again (it happens when you press Ctrl+Alt+arrows by mistake).'),
        ('of_blurry', 'Text is blurry or too small', 'Turns on the Windows fix for blurry apps and sharper text (ClearType). Then it opens the text size settings.'),
        ('of_usb', 'USB stick, USB drive or dock not working', "Restarts stuck USB ports, makes Windows look for devices again and gives a letter (E:, F:...) to USB sticks that don't have one. It never formats anything."),
        ('of_usb_drop', 'Mouse, USB sticks or other USB devices disconnect by themselves', 'Turns off power saving on the USB ports, the most common reason mice, keyboards, USB sticks and docks disconnect. It uses only a tiny bit more power. You can undo it.'),
        ('of_screen_off', 'The screen turns off or locks too soon', 'If the screen turns off or asks for the password after 1-2 minutes, it sets the wait to 10 minutes when plugged in and 5 on battery. It also tells you if your company controls this setting.'),
        ('fix_game_screen', 'The screen goes black', 'Tries to restart the graphics card without restarting the PC (the screen flickers for a moment) and explains the keys to get back the right screen and resolution.'),
        ('of_brightness', 'The brightness changes by itself', "Turns off Windows' automatic brightness (the one that dims the screen using the light sensor) and tells you what else can change it. You can turn it back on in Settings."),
        ('of_snip', "Win + Shift + S (screenshot) doesn't work", 'Checks that the Snipping Tool is there and working, lets you take screenshots with the PrtScn key too, and tells you where your screenshots end up. You can undo it.'),
    ]),
    ('Mouse, keyboard & laptop', [
        ('of_keyboard', 'The keyboard types the wrong symbols', 'Sets the main keyboard of your Windows language as the default and turns off Alt+Shift, the shortcut that switches keyboard by mistake (with a backup).'),
        ('of_clipboard', "Copy and paste doesn't work", 'Restarts the Windows clipboard service (and the Remote Desktop one, if you use it).'),
        ('of_clipboard_history', 'I want to find things I copied earlier (Win + V)', 'Turns on clipboard history: with Win + V you find the last things you copied, text and images. It stays only on this PC. You can turn it off whenever you want.'),
        ('of_mouse', "The mouse is too slow, too fast, or double-click doesn't work", 'Resets pointer speed, double-click and scroll wheel to the Windows defaults (with a backup) and tells you if the mouse buttons are swapped.'),
        ('of_touchpad', "The laptop's touchpad doesn't work", 'Turns the touchpad back on if it was disabled in Device Manager, restarts its driver, and tells you where to turn it on in Windows and which Fn key turns it off.'),
        ('of_numlock', 'The number pad is off when I turn on the PC', 'Makes Windows start with Num Lock on, so your PIN and the numbers on the right of the keyboard work right away. You can undo it.'),
        ('of_sticky', 'The keyboard beeps, types slowly, or keys stay pressed', 'Turns off Sticky Keys, Filter Keys and Toggle Keys (they turn on by mistake when you press Shift 5 times or hold it down) and their shortcuts. With a backup.'),
        ('of_win_key', "The Windows key doesn't work", 'Checks if the Windows key is blocked by a setting and unblocks it (unless your company locked it), with a backup. It also tells you about the "Gaming" lock that many keyboards have.'),
        ('of_battery', "The laptop battery doesn't last long", 'Reads how worn out the battery is compared to new and its charge cycles, and tells you what drains it and whether it needs replacing. Checks and explains.'),
    ]),
    ('Windows slow or frozen', [
        ('of_explorer', 'File Explorer freezes or is slow', "Restarts File Explorer and checks whether a network drive that isn't responding is slowing it down. Open folder windows will close: if you're copying files, wait for it to finish."),
        ('of_taskbar', 'Taskbar frozen or icons missing', "Rebuilds the Windows icons and restarts the taskbar, Start menu and notification area. If you're copying files, wait for it to finish."),
        ('of_taskbar_hidden', 'The taskbar hides by itself', 'Turns off "Automatically hide the taskbar", so the bar with Start and your open programs is always visible. You can undo it.'),
        ('of_desktop_icons', 'The desktop icons have disappeared', 'Shows the desktop icons again if they were hidden, puts back the Recycle Bin (and This PC, if it was removed) and tells you if your desktop ended up inside OneDrive. You can undo it.'),
        ('of_hung', "A program isn't responding", 'Finds programs that have been frozen ("Not responding") for more than 20 seconds and closes them. It never closes Word, Excel or Outlook (they\'re often just saving). Unsaved work in the closed program is lost.'),
        ('fix_game_start', "A program won't start (a .dll file is missing)", 'If a program says a .dll file is missing or closes as soon as you open it: Tasso installs or repairs the Windows components that programs need (Visual C++, DirectX, .NET) from the official Microsoft site. 2-5 minutes.'),
        ('fix_game_freeze', 'The PC freezes with big files', 'Checks the memory (RAM), the paging file (if it is off or small, the PC freezes with big files) and the disk space, and tells you what to fix.'),
        ('fix_game_heat', 'The PC gets hot', "Reads the processor and graphics card temperatures, checks whether the PC slows down because of the heat and tells you how to cool it. It doesn't touch the fans."),
        ('of_slow_now', 'The PC is slow right now', "Looks at what the processor, memory and disk are being used for right now and tells you which program is the heaviest and what to do. It doesn't close anything. Checks and explains."),
        ('of_fonts', 'Strange text or missing characters', 'Rebuilds the Windows font cache when text shows up as little boxes or in the wrong font. Needs a restart.'),
        ('of_thumbs', "I can't see previews of photos and documents", "Turns previews in File Explorer back on if they were off and rebuilds damaged thumbnails. If you're copying files, wait for it to finish."),
        ('of_ext', "I can't see .pdf .docx at the end of file names", 'Always shows file extensions (.pdf, .docx, .exe). This way you can tell what a file is and spot scam attachments like invoice.pdf.exe.'),
        ('of_slow_boot', 'The PC takes a long time to start', 'Measures how long Windows takes to start, finds the programs that slow it down and tells you what to turn off. Checks and explains.'),
        ('of_fast_startup', "Turning off the PC doesn't make problems go away", 'Turns off "Fast startup": this way "Shut down" really turns Windows off and clears everything like a restart. Starting up may take a few seconds longer. You can undo it.'),
        ('of_sleep', "The PC won't go to sleep or wakes up by itself", 'Tells you which program or device is keeping the PC awake or woke it up. Checks and explains what to do.'),
    ]),
    ('Time, OneDrive, accounts & security', [
        ('of_time', 'The time is wrong (and websites show errors)', 'Sets the correct time from the internet. With the wrong time, websites say "connection is not private" and VPN and Office can\'t connect.'),
        ('of_onedrive', "OneDrive isn't syncing", 'Does the official OneDrive "reset": it restarts and checks all your files again. No files are deleted, either on the PC or online.'),
        ('of_onedrive_space', 'Free up space with OneDrive', "OneDrive files you haven't changed in 60 days stay online and stop taking up disk space. You can still see them, and they download again when you open them (needs internet). Only files over 1 MB, up to 5,000 at a time."),
        ('of_onedrive_conflict', "OneDrive has duplicate files with the PC's name", 'Finds the copies OneDrive creates when the same file is changed in two places (e.g. "Offer-OFFICEPC.docx") and lists them in a file, so you choose which one to keep. It doesn\'t delete anything. Checks and explains.'),
        ('of_suspicious', 'Check for suspicious programs', 'Runs a quick scan with the Windows antivirus and looks for unsigned programs that start by themselves from unusual folders. It tells you what to look at and never deletes anything by itself.'),
        ('of_activation', 'The "Activate Windows" message shows up', "Checks if Windows is activated and with what license, and explains what to do. Tasso doesn't and never will use pirate programs to activate. Checks and explains."),
        ('of_temp_profile', 'I signed in with a "temporary profile" (empty desktop)', 'Checks if Windows signed you in with a temporary profile and tells you where your real profile is: your files are usually all still there. Checks and explains.'),
        ('of_pwd_expire', 'My Windows password is about to expire', "Tells you when your Windows or work account password expires and how to change it beforehand (Ctrl + Alt + Del > Change a password). Tasso doesn't see or save the password. Checks and explains."),
        ('of_bitlocker', 'The PC asks for the BitLocker recovery key', "Checks if your drives are protected with BitLocker and tells you where to find the recovery key (Microsoft or work account) before you need it. Tasso doesn't show or save the key. Checks and explains."),
        ('of_new_lock', 'Lock the PC when you get up', 'Turns on the automatic lock: after 5 minutes without touching mouse and keyboard the screen locks and you need your PIN or password (if your account has one) to get back in. Press again to put it back as it was.'),
    ]),
]
SCHEDE = [
    ('fix_audio', "I can't hear any sound", 'Restarts the Windows audio services and checks the sound cards.'),
    ('fix_net', "The internet isn't working", 'Renews the connection and resets the network settings. A restart is needed afterward.'),
    ('fix_wu', 'Windows Update is stuck', "Resets the update components when updates won't install."),
    ('repair', 'Windows shows errors', 'Checks and repairs damaged system files (DISM + SFC). 20–40 minutes.'),
    ('devices', "A device isn't working", 'Checks mouse, keyboard, network, display and USB and tells you which one has problems.'),
    ('x_disco', 'The disk is acting up', 'Checks your drives for errors, health and wear.'),
    ('fix_print', "The printer won't print", "Restarts the print service and clears the stuck queue. It's the most common cause when nothing comes out."),
    ('fix_store', "The Store and apps won't open", "Clears the Microsoft Store cache and repairs the Store when apps stay blank or won't update."),
    ('fix_search', 'Search and Start menu are stuck', "Restarts Windows search and the Start menu when they don't respond or can't find programs."),
    ('of_new_camlog', 'Who is using the webcam and microphone', 'Shows you which programs used the webcam and microphone in the last 30 days and who is using them right now. So you find out if someone is watching or listening to you.'),
    ('x_aiuto', 'Get help from a friend', 'A friend gives you remote help: they see your screen and help you. It uses Quick Assist, a free Windows program. Explained step by step.'),
    ('fix_game_lag', 'The game stutters', "Turns on Windows Game Mode and tells you if the PC is saving power while you play. It doesn't delete the graphics caches: they are exactly what prevents stutter."),
    ('fix_game_start', "The game won't start or keeps closing", 'Installs or repairs the Windows "parts" that games need (Visual C++, DirectX, .NET) from Microsoft\'s official site, also when a .dll file is missing. 2-5 minutes.'),
    ('fix_game_pads', 'Controller, headset or microphone not working', 'Restarts stuck controllers, headsets, microphones and USB or Bluetooth devices, plus Windows audio. It also checks whether the microphone is blocked by privacy settings.'),
    ('of_new_call', 'Test microphone and headset', 'Before a voice chat or a live stream: tests the microphone, headset, webcam and internet in a few seconds. If something is wrong, it offers you the fix with a button.'),
    ('fix_game_ping', 'High ping or online lag', '"Ping" is the time it takes for your command to reach the game server. Tasso clears the internet address memory, puts Windows networking back the way it should be, stops the hidden sharing of updates, and tells you if Wi-Fi is slowing you down.'),
    ('fix_game_launcher', "Steam, Epic or other launchers won't open", 'The "launcher" is the program you open your games from (Steam, Epic, EA, Battle.net, Riot, Ubisoft, GOG). If it stays white, black or won\'t open, Tasso closes it and clears its saved pages. Games, accounts and saves are not touched.'),
    ('fix_game_screen', 'Black screen or wrong resolution', 'Tries to restart the graphics card without restarting the PC (the screen flickers) and explains the keys to put the game back in full screen or on the right screen.'),
    ('fix_game_fps', 'Low FPS (the game runs slowly)', '"FPS" means frames per second: the more there are, the smoother the game. On desktop PCs Tasso picks the fastest power plan (on laptops it doesn\'t change it, like Optimize everything), turns on Game Mode and tells you what\'s stealing power (battery, full memory, heavy programs).'),
    ('fix_game_xbox', 'Xbox app and Game Pass not working', "When Game Pass games won't install, won't start or keep asking you to sign in: Tasso restarts the Windows Xbox services and repairs the Xbox app and the Store."),
    ('fix_game_anticheat', 'Anti-cheat error', '"Anti-cheat" is the program that stops cheaters in online games (Vanguard for LoL and Valorant, Easy Anti-Cheat for Fortnite and Apex, BattlEye). If another program turned it off, the game won\'t start: Tasso fixes it without touching its files.'),
    ('fix_game_mouse', "Mouse aim isn't precise", 'Turns off Windows pointer "acceleration": the same mouse movement always moves your aim by the same amount, slow or fast. You can undo it with a double-click.'),
    ('fix_game_minimize', 'The game minimizes by itself', 'Restores the Windows protection that stops other programs from "stealing" the window while you play, and tells you which open programs usually do it.'),
    ('fix_game_download', 'Game downloads are slow', 'Checks what\'s slowing down Steam, Epic and Xbox ("metered" network, speed limits, updates, full disk), clears Steam\'s web cache and tells you how to remove the limit and clear the download cache. Games and saves stay.'),
    ('fix_game_save', "The game doesn't save", 'Checks whether Windows folder protection or OneDrive block the save, and tells you how to allow the game without turning protections off.'),
    ('fix_game_gpucrash', 'Graphics card error (DEVICE_REMOVED)', 'Counts how many times the graphics driver froze, checks temperature, driver and overclock, and tells you what to do in order.'),
    ('fix_game_heat', 'My PC gets too hot', 'Reads processor and graphics card temperatures, checks whether the PC slows down from heat and tells you how to cool it.'),
    ('fix_game_hz', 'My screen runs at 60 Hz instead of 144', 'Checks the Hz of each screen and tells you the highest number to pick, opening the right settings. If it only sees 60 it tells you why (cable, port, driver).'),
    ('fix_game_gpuswitch', 'My laptop uses the wrong graphics card', 'On laptops with two graphics cards checks which one games use and tells you how to lock in the powerful one.'),
    ('fix_game_overlays', 'Programs on top of the game slow it down', 'Turns off Windows background recording and finds the overlays that weigh on the game (NVIDIA, Overwolf, Medal…).'),
    ('fix_game_space', 'No space to install', 'Tells you the free space on each disk and the games that take up the most, and clears Steam downloads stuck halfway.'),
    ('fix_game_nat', 'Voice chat or online games (NAT)', 'For "Strict NAT", party chat that won\'t connect or other players who can\'t join your game: puts back the games\' network services and checks the microphone.'),
    ('fix_game_crackle', 'Audio crackles while I play', 'Restarts audio, turns off USB port power saving and checks Bluetooth headphones in call mode.'),
    ('fix_game_inputlag', 'Delay between mouse and game (input lag)', 'Turns on Game Mode, checks Hz, battery and mouse acceleration, and tells you what to change in the game.'),
    ('fix_game_loading', 'Games load slowly', 'Checks whether games are on a mechanical disk (HDD) and explains how to move them to the SSD without downloading again.'),
    ('fix_game_fullscreen', "The game won't go fullscreen", 'Checks Windows scaling and old compatibility settings, and explains the keys to fix it.'),
    ('fix_game_controller', "The controller isn't recognized", 'Restarts stuck controllers and Bluetooth, finds programs that "steal" the controller and explains Steam Input.'),
    ('fix_game_freeze', 'The game freezes while loading', 'Checks RAM, the paging file (off or too small is the most common cause) and disk space, and tells you what to fix.'),
    ('fix_discord', "Discord isn't working or people can't hear you", "Closes a stuck Discord, clears its cache (messages and sign-in stay) and checks that Windows isn't blocking the microphone."),
]
SCH = {i: (n, d) for i, n, d in SCHEDE if i}


def tableS(rows, widths, head_bg=INK, insieme=()):
    # like table(), but it can split across two pages (the header row repeats)
    th = ParagraphStyle('th', parent=st['cellb'], textColor=colors.white)
    data = [[Paragraph(c, th if i == 0 else st['cell']) for c in r] for i, r in enumerate(rows)]
    t = Table(data, colWidths=widths, repeatRows=1)
    t.setStyle(TableStyle([
        ('BACKGROUND', (0, 0), (-1, 0), head_bg),
        ('ROWBACKGROUNDS', (0, 1), (-1, -1), [colors.white, colors.HexColor('#F6F7FB')]),
        ('LINEBELOW', (0, 0), (-1, -1), 0.5, LINE),
        ('VALIGN', (0, 0), (-1, -1), 'TOP'),
        ('LEFTPADDING', (0, 0), (-1, -1), 7), ('RIGHTPADDING', (0, 0), (-1, -1), 7),
        ('TOPPADDING', (0, 0), (-1, -1), 6), ('BOTTOMPADDING', (0, 0), (-1, -1), 6),
    ] + [('NOSPLIT', (0, r), (-1, r + 1)) for r in insieme]))
    return [Spacer(1, 4), t, Spacer(1, 10)]


# Meeting mode: the true text (High performance only if the PC allows it)
RIUNIONE = ('Meeting mode', 'Press it before a call: no Windows notifications, OneDrive and Windows updates paused and, if the PC allows it, full power (High performance). Tasso writes what it managed to change. With Tasso open it turns itself off 10 minutes after the call ends (after 4 hours at most) and puts everything back. Press again to turn it off right away.')

# Contents
S += [P('Contents', 'h1'), Spacer(1, 4)]
toc = [
    ('1', 'Getting started', 'installing, the signature, Gaming or Office, the menu'),
    ('2', 'The Home page', 'Gaming and Office at a glance'),
    ('3', 'Boost and Games', 'Gaming only: Boost, library, translation, FPS'),
    ('4', 'Optimize everything', 'measure, set up Windows, measure again'),
    ('5', 'Clean up', 'the 5 cleanups, scheduled cleanup, PC score'),
    ('6', 'Health & problems, Fix a problem', 'Windows, Gaming and the 109 Office problems'),
    ('7', 'The other Clean & fix pages', 'PC startup, Programs, Internet, Hardware, Files, Disk map'),
    ('8', 'Vault', 'your passwords locked with a PIN'),
    ('9', 'Tasso Island', 'the island on the edge of the screen'),
    ('10', 'Tasso settings', 'updates, appearance, switches, Undo'),
    ('11', 'Turning Tasso off and putting things back', 'the switch, the restore point, removing Tasso'),
    ('12', 'FAQ', 'antivirus, browser, updates, another PC'),
]
rows = [[Paragraph('<font name="PopB" color="#0FA46E">%s</font>' % n, st['toc']), Paragraph('<b>%s</b>' % t, st['toc']), Paragraph(d, st['small'])] for n, t, d in toc]
tt = Table(rows, colWidths=[12 * mm, 70 * mm, W - 2 * M - 82 * mm])
tt.setStyle(TableStyle([('LINEBELOW', (0, 0), (-1, -1), 0.5, LINE), ('VALIGN', (0, 0), (-1, -1), 'MIDDLE'), ('TOPPADDING', (0, 0), (-1, -1), 4), ('BOTTOMPADDING', (0, 0), (-1, -1), 4)]))
S += [tt, Spacer(1, 10)]
S += [box('In short', ['Tasso is a free program that keeps your PC clean, tidy and ready for gaming or for work. It uses Windows tools and, only when needed, official tools (for example the NVIDIA driver from the NVIDIA website). Before the bigger cleanups it creates a <b>Windows restore point</b>. It never deletes your personal files without asking: what you choose to remove goes to the <b>Recycle Bin</b>. Almost everything Tasso changes in Windows can be put back with one button.'], GREEN, GREEN_BG)]

# 1 Getting started
S += chapter(1, 'Getting started', 'first steps')
S += [P('<b>What you need</b>', 'h2')]
S += bullets(['A PC with 64-bit <b>Windows 10 or Windows 11</b>.',
              '<b>Microsoft Edge WebView2</b>: it is already in Windows 11 and almost every Windows 10 PC. If it is missing, a message tells you and offers the official Microsoft page to install it for free.',
              'An <b>administrator account</b>: Tasso uses these rights to clean and repair. On a work computer, ask your IT support first.'])
S += [P('<b>How to install it</b>', 'h2')]
S += steps(['Download <b>TassoSetup.exe</b> from <b>sergiotassoni.github.io/tasso/en</b> (Download section) and open it.',
            'Windows asks "Do you want to allow this app to make changes to your device?": check that the publisher is <b>Open Source Developer Sergio Tassoni</b> and click <b>Yes</b>.',
            'Choose the language, then the programs (Tasso Gaming, Tasso Ufficio, Tasso Zip, Tasso PDF; Tasso Ufficio is the Office mode), then the folder, and click <b>Install</b>.',
            'At the end you can open Tasso right away. Later you find it in the Start menu (and on the Desktop, if you chose the shortcut).'])
S += [box('If Windows or the browser shows a warning', ['Tasso is <b>digitally signed</b> (see Properties &gt; Digital Signatures). Always check that the publisher is <b>Open Source Developer Sergio Tassoni</b>. If it says <b>Unknown publisher</b>, don\'t open the file: download Tasso again from the website. A browser may say the file is "not commonly downloaded": that is about how many people have downloaded it, not about viruses.'], AMBER, AMBER_BG)]
S += [P('<b>First setup</b>', 'h2'),
      P('The first time, Tasso asks <b>How will you use this PC?</b> Tap a card (Tasso shows you right away how it will look) and click <b>Continue</b>:')]
S += [table([['Mode', 'What Tasso is like'],
             ['<b>Gaming</b>', 'Cleanup, repairs and everyday tools, plus games, Boost, FPS and ping, with dark and colourful themes. The PC stays as it is: power plan and Windows notifications do not change. The Boost pushes the PC to the max only while you play.'],
             ['<b>Office</b>', 'Simpler and calmer, with light colours: the 109 work problems (Word, Outlook, Teams…), Meeting mode and no games. Scheduled cleanup stays off: if you want, turn it on in Clean up.']],
            [32 * mm, W - 2 * M - 32 * mm])]
S += [P('Switch mode any time with the <b>Gaming / Office</b> button at the top left, under the logo, or in <b>Tasso settings</b>. It only changes what you see, not the PC. Each mode remembers its theme and has its own island.', 'small')]
S += [box('One question only: open Tasso without the Windows prompt?', ['The first time you open Tasso, it asks you <b>once</b>: "Do you want Tasso to open right away, without the Windows prompt every time?". <b>Yes</b>: Tasso prepares a Windows task that opens it as administrator without asking. <b>No</b>: Windows asks for permission every time. Change your mind any time in <b>Tasso settings</b>, switch <b>Open Tasso without the Windows prompt</b>. The installer does not decide this on its own.'], VIOLET, VIOLET_BG)]
S += [P('<b>The menu</b>', 'h2'),
      P('The menu is on the left. Games and Performance+ are only in Gaming; Performance+ shows only with <b>Show all features</b> on (Tasso settings, Appearance).')]
S += [table([['Item', 'What you find'],
             ['<b>Home</b>', 'The PC status and the main buttons (chapter 2).'],
             ['<b>Games</b> (Gaming only)', 'Boost, My games, Free games, Games on sale, History, Game settings (chapter 3).'],
             ['<b>Clean &amp; fix</b>', 'Optimize everything, Clean up, Health &amp; problems, Fix a problem, PC startup, Programs, Internet, Hardware, Performance+, Files, Disk map, Vault (chapters 4-8).'],
             ['<b>Settings</b>', 'Tasso settings, Tasso Island, Info &amp; index (chapters 9-10).']],
            [38 * mm, W - 2 * M - 38 * mm])]
S += [P('At the bottom left there is the <b>Tasso is on</b> button: it turns Tasso off (chapter 11). With the X the window hides in the icon next to the clock, if <b>Stay on next to the clock</b> is on; to really close it: right-click the icon, <b>Close Tasso</b>.', 'p')]

# 2 Home
S += chapter(2, 'The Home page', 'at a glance')
S += [P('<b>In Gaming</b>', 'h2')]
S += bullets(['At the top, the greeting and the <b>PC mode</b> in use (for example NORMAL MODE).',
              '<b>BOOST</b>: one button before you play (chapter 3). Next to it, <b>Clean up</b> starts the recommended cleanup (Medium) after showing you what it will do.',
              '<b>Optimize everything</b>: "Make your PC faster in games" (chapter 4).',
              'Four boxes with real numbers: <b>PC health</b> (See), <b>To free up</b> (Clean), <b>Free space</b> (What\'s using it) and <b>Startup apps</b> (Choose).',
              'Below, shortcuts to <b>Health &amp; problems</b>, <b>Clean up</b>, <b>Fix a problem</b> and <b>Games</b>.'])
S += [P('<b>In Office</b>', 'h2')]
S += bullets(['<b>PC status</b>: Tasso tells you how many junk files there are and how the drives are doing.',
              'The big round <b>CLEAN UP</b> button (RECOMMENDED): starts the Medium cleanup, after showing you what it will do.',
              '<b>Meeting mode</b>: one button before the call (chapter 6).',
              '<b>Optimize everything</b>: "A quicker PC for work" (chapter 4).',
              'Shortcuts to <b>Health &amp; problems</b> and <b>Fix a problem</b>. <b>Show details</b> shows PC health and sensors.'])
S += [P('When a new version of Tasso is out, a banner with <b>Go to Updates</b> appears. If Tasso is off, <b>Turn Tasso back on</b> appears.', 'small')]

# 3 Boost and Games
S += chapter(3, 'Boost and Games', 'Gaming only')
S += [P('<b>Boost</b>', 'h2'),
      P('Press <b>BOOST</b> (on Home, on the Games page or in the menu of the icon next to the clock). Tasso:')]
S += bullets(['switches to <b>Gaming</b> mode (power plan at maximum, Windows Game Mode, notifications paused);',
              'turns off Windows background recording and turns on optimizations for windowed games;',
              'gently closes sync and chat programs left open <b>in the background, with no window</b> (such as OneDrive, Dropbox, Teams, Zoom). It never closes Discord, OBS and streaming programs, Spotify, Steam and other launchers, browsers or anything with an open window. In <b>What the Boost closes</b> you can mark programs to always leave open;',
              'gives a lower priority to known background programs (sync, launchers, updaters) and takes back the memory they don\'t use; pauses <b>Windows Search</b>. It does not touch the game\'s priority: Windows already handles it well.'])
S += [P('Right after you turn it on, the Boost card shows <b>what it really did</b>, with the real figures (for example "Memory freed: 312 MB", "3 background programs slowed down", "Windows Search paused"). If there was nothing to change you read "Boost on: the PC was already set up". While it is on you see for how many minutes.')]
S += [P('<b>Test Boost</b>: with the game open it takes four 45-second measurements, two without and two with the Boost (about 4 minutes in all), and tells you in one sentence how it went: "Boost helps", "No measurable difference" or "With this game the Boost doesn\'t help: better to play without it". The real numbers are under <b>Details</b>.')]
S += [P('With Boost on, <b>after two minutes of play</b> Tasso measures FPS (average FPS, drops and stutters) with Intel PresentMon, from outside, without going inside the game. Boost <b>turns itself off after 30 minutes with no games open</b>; <b>Put it back</b> turns it off right away: the previous mode comes back and the closed programs reopen. With <b>Auto Boost</b> (Tasso settings) it starts by itself when you open a game.')]
S += [box('Honestly', ['Boost does not promise more FPS: on many PCs the game already runs at its best. It helps mostly on PCs with many programs open. It does not add power your PC doesn\'t have: it gets it ready and then puts everything back. With <b>Test Boost</b> you measure it in your own game.'], AMBER, AMBER_BG)]
S += [P('<b>The Games page</b>', 'h2')]
S += [table([['Tab', 'What\'s there'],
             ['<b>My games</b>', 'All the games on the PC (Steam, Epic, GOG, EA, Ubisoft, Battle.net, Xbox, Riot and those added by hand with <b>Add a game</b>). Covers of Steam games come from Steam; for the others only with <b>Game covers from the internet</b> on.'],
             ['<b>Free games</b>', 'Games given away right now by Epic Games, Steam and GOG. One click opens the store page.'],
             ['<b>Games on sale</b>', 'Current deals on Steam and GOG, with the store price.'],
             ['<b>History</b>', 'The latest lines translated in games. They stay only on your PC; you can save them to a file.'],
             ['<b>Game settings</b>', 'Translation for all games, Shortcut keys, Settings one by one, What the Boost closes, Optimize before playing, In-game overlay, Autoclicker.']],
            [38 * mm, W - 2 * M - 38 * mm])]
S += [P('<b>A game\'s page</b>: tap a game in My games. You find <b>PLAY</b> (opens the game from its store), <b>PREPARE STEP BY STEP</b> (translation, power and recommended settings, one thing at a time), <b>Power when you open the game</b> (Normal, High power or Maximum power, set by itself when you open that game) and <b>Tools for this game</b>. For some games (Unreal Engine) Tasso can adjust the graphics inside the game: only if you ask, with a backup copy of the file.')]
S += [P('<b>Game translation (Beta)</b>', 'h2'),
      P('In the game press <b>F7</b> and the text appears translated; press F7 again to turn it off. The translator stays off until you choose it: first download the <b>Fast translator</b> (about 35 MB, once) in Game settings. Everything happens on your PC. It is in Beta: some lines may come out odd or stay in the original language. There you also choose the game language and the language you want, where to put the translation and the text size; the more accurate translation (AI), translated voices and translated chat are separate downloads.')]
S += [P('<b>Other tools</b>', 'h2')]
S += bullets(['<b>FPS</b>: you see them in the island and in Tasso while you play. Tasso reads them from outside, without going inside the game.',
              '<b>In-game overlay</b>: small, transparent text in a corner (CPU, graphics card, temperatures, RAM, time). <b>Ctrl+Shift+F12</b> shows or hides it. It shows in windowed or "borderless fullscreen" games.',
              '<b>Autoclicker</b>: clicks for you every so many milliseconds, seconds or minutes. First press <b>Get autoclick ready</b>, then <b>Ctrl+F6</b> starts and stops it, <b>Esc</b> always stops it; it also stops if the window in front changes.',
              '<b>Optimize before playing</b>: <b>Find heavy programs</b>, choose what to close, then <b>Optimize and play</b>; when you finish, <b>Match over: put everything back</b>.',
              '<b>Settings one by one</b>: the gaming commands, each with what it does and whether there are risks. Turned off, they go back to how they were before Tasso.'])
S += [box('Autoclicker and online games', ['In online games (including Minecraft servers and Roblox games) autoclickers are often forbidden and can get you banned. Use it in single-player games or where it is allowed.'], AMBER, AMBER_BG)]

# 4 Optimize everything
S += chapter(4, 'Optimize everything', 'one button')
S += steps(['<b>First measurement</b>: Tasso measures the PC (in Gaming with its own test scene, in Office the PC start-up time) and runs the full PC score. It takes about 1-2 minutes. Close games and the browser and save your open work: the measurement comes out fairer.',
            'Tasso <b>sets up Windows</b> for gaming (Gaming) or for work (Office), only with safe settings you can undo. It shows them one by one, including the ones already fine.',
            '<b>Before and after</b>: it runs the same tests again, so you see the real difference, and gives you the <b>card</b> with the result, to copy or save as an image.'])
S += [P('Every change can be undone, one at a time or all together. Startup apps are only suggested: you decide which to remove. The test scene only compares before and after: it is not the FPS of your games.', 'p')]

# 5 Clean up
S += chapter(5, 'Clean up', 'the 5 cleanups')
S += [table([['Cleanup', 'Time', 'What it does'],
             ['<b>1 Classic</b>', 'about 1 min', 'Your temporary files, the Recycle Bin and thumbnails.'],
             ['<b>2 Normal</b>', 'a few minutes', 'Everything in Classic, plus Windows and browser temporary files.'],
             ['<b>3 Medium</b> (recommended)', 'a few minutes more', 'First a restore point, then useless system files, app and launcher caches, driver leftovers.'],
             ['<b>4 Deep</b>', 'about 50 min', 'Drivers, Windows Update, old video drivers, security, defragmentation, drives, antivirus.'],
             ['<b>5 Extreme</b>', 'about 1.5 hours', 'Repairs Windows, stability (crashes and hardware errors), every program, the disk and devices.']],
            [36 * mm, 30 * mm, W - 2 * M - 66 * mm])]
S += [P('Each cleanup also does everything in the ones before it. From Medium up, Tasso first creates a <b>Windows restore point</b>, unless there is already one from the last 24 hours (it is not a copy of your documents). Browser passwords and cookies stay; from the Recycle Bin it only removes what was thrown away more than 7 days ago.', 'p')]
S += [P('<b>Before starting</b>', 'h2')]
S += bullets(['Tasso shows the steps and how much there is to free up. Save your work and close the browsers: open programs are skipped.',
              '<b>When it\'s done</b>: choose <b>Leave the PC on</b>, <b>Restart the PC</b> or <b>Shut down the PC</b>. Before restarting or shutting down, Tasso warns you for 60 seconds. With <b>Update Windows too</b>, updates are done last.',
              'During the cleanup you see the bar, the space freed, the time left and the details. <b>Stop</b> halts Tasso right away: the current step is left half done, and you can run it again whenever you want.'])
S += [P('<b>Scheduled cleanup</b>', 'h2'),
      P('On the Clean up page: choose day, time, level and frequency (every week or every 2 weeks). If the PC is off at that time, it runs as soon as you turn it back on; Tasso opens minimized and closes again at the end. On battery it postpones the longest jobs. It waits until you close the game or end the call, for 4 hours at most: after that it skips it and runs it next time. Deep and Extreme also update drivers and Windows: if a restart is needed, Tasso doesn\'t do it by itself, it tells you.')]
S += [box('PC score', ['In about 25 seconds it measures processor, graphics card, RAM, disk and how light Windows is. Each score goes from 1 to 100 (70 is an average gaming PC of today), then the total score and the band: under 40 slow PC, 40-59 everyday PC, 60-79 good PC, 80-94 fast PC, 95 and up top. With <b>Measure automatically before and after every cleanup</b> you see what changed. Honestly: a cleanup mostly improves how light Windows is; component speed barely changes.'], GREEN, GREEN_BG)]
S += [P('<b>One step at a time</b>: cleanups and repairs one by one, to start whenever you want (in Gaming with Show all features on).', 'small')]

# 6 Health & problems, Fix
S += chapter(6, 'Health & problems, Fix a problem', 'one click on the problem')
S += [P('<b>Health &amp; problems</b>: press <b>Detect problems</b>. In about a minute Tasso checks the PC from top to bottom and <b>changes nothing</b>: it only shows what it really found, each with <b>Fix</b> (or <b>Ignore</b>), and a button to fix them all together. Some problems only show when they happen: for those there is Fix a problem.')]
S += [P('<b>Fix a problem</b>: click the problem you have and Tasso tries to fix it by itself. At the top there is <b>one search</b> for all sections: type the problem in your own words (for example "audio", "slow", "mouse"). Before starting, Tasso tells you what it will do. The <b>Check</b> buttons are the cases that can\'t be fixed automatically: Tasso finds the cause and explains what to do.')]


def _rows(lst):
    return [['<b>%s</b>' % _esc(n), _esc(d)] for n, d in lst]


S += [CondPageBreak(45 * mm)]
S += [P('<b>Windows section</b> (for everyone)', 'h2')]
win = [SCH[i] for i in ['fix_audio', 'fix_net', 'fix_wu', 'repair', 'devices', 'x_disco', 'fix_print', 'fix_store', 'fix_search', 'of_new_camlog', 'x_aiuto']]
S += tableS([['Problem', 'What Tasso does']] + _rows(win), [52 * mm, W - 2 * M - 52 * mm])
S += [P('"The printer won\'t print" is in Office; "Who is using the webcam and microphone" is in Gaming (in Office it is in the Teams and meetings group). <b>Get help from a friend</b> opens Windows Quick Assist with a guide and scam warnings: nobody from Microsoft, Tasso or your bank will ever call you to make you open it.', 'small')]
S += [CondPageBreak(45 * mm)]
S += [P('<b>Gaming section</b> (Gaming only)', 'h2')]
gm = [(n, d) for i, n, d in SCHEDE if i.startswith('fix_game_') or i in ('of_new_call', 'fix_discord')]
S += tableS([['Problem', 'What Tasso does']] + _rows(gm), [52 * mm, W - 2 * M - 52 * mm])
S += [P('In Gaming there is also the <b>Everyday problems</b> section: the same groups as Office, but only the problems that apply to everyone (no printers, Word, Outlook or Teams).', 'small')]
S += [CondPageBreak(45 * mm)]
S += [P('<b>Office section: the 109 work problems</b>', 'h2'),
      P('Split into 10 groups that open with a tap. Tasso never deletes documents (at most it moves them to a folder in Documents), saves settings before changing them and doesn\'t close Word, Excel or Outlook while you work: it asks you to save.')]
rows = [['Problem', 'What Tasso does']]
gruppi = []
for g, lst in UFFICIO:
    gruppi.append(len(rows))
    rows.append(['<b><font color="#2F6BE0">%s</font></b>' % _esc(g.upper()), ''])
    for i, n, d in lst:
        if i == 'of_new_meeting':
            n, d = RIUNIONE
        rows.append(['<b>%s</b>' % _esc(n), _esc(d)])
S += tableS(rows, [56 * mm, W - 2 * M - 56 * mm], insieme=gruppi)
S += [P('<b>Drivers for the whole PC</b>', 'h2'),
      P('At the bottom of Fix a problem. <b>Check devices</b> and <b>Look for new drivers</b>: Tasso updates what it can from Windows Update (drivers certified by Microsoft) and for the rest opens the manufacturer\'s official website; for NVIDIA cards it can install the driver from the NVIDIA website, only when you ask and after checking NVIDIA\'s signature. Never use programs that "update all drivers" or "free driver" websites. If a device will not start (<b>code 10</b>), the step-by-step guide also explains the <b>complete shutdown</b> (Windows fast startup does not switch off completely): unplug the power for 30 seconds and turn it back on. With <b>Shut down the PC completely</b> Tasso does it, always after you confirm and never while it is working or Boost is on.')]

# 7 Other pages
S += chapter(7, 'The other Clean & fix pages', 'know and fix your PC')
S += tableS([['Page', 'What it does'],
             ['<b>PC startup</b>', '<b>Startup apps</b>: a switch for each; the fewer there are, the sooner the PC is ready. Tasso tells you if a new one is added. PC <b>Modes</b>: Normal, Gaming, Competitive FPS, Movie, Quiet (in Office: Normal, Movie and Quiet). For gaming, use Boost.'],
             ['<b>Programs</b>', 'Uninstall programs <b>properly</b>: afterwards Tasso looks for leftover folders and lets you move them to the Recycle Bin. <b>Preinstalled apps</b>: the little games and advertising apps Windows installs (<b>Remove selected</b>). <b>Program updates</b> with winget: <b>Check for updates</b>, then <b>Update selected</b>. If a program does not update, under the name Tasso tells you why and there is <b>Exclude from updates</b>: excluded programs go to the bottom, tick them again to get them back. Don\'t uninstall games and launchers, or work programs, from here.'],
             ['<b>Internet</b>', '<b>Speed test</b> (about 30 seconds), <b>Game server ping</b> (about 20 seconds), <b>Your connection</b> with a few tips, <b>Saved Wi-Fi networks and passwords</b>: passwords are hidden with dots and appear only with <b>Show</b>.'],
             ['<b>Hardware</b>', 'Live component usage, the component list, drives, the <b>Motherboard BIOS</b> (<b>Find the official page</b>: Tasso never updates the BIOS by itself) and the graphics card, with the NVIDIA or AMD panel. The processor temperature appears with HWiNFO, LibreHardwareMonitor or OpenHardwareMonitor open.'],
             ['<b>Performance+</b> (Gaming only)', 'More power with safety checks: Tasso looks at your components and suggests what to do. It never changes frequencies or voltages by itself: it opens the official tools and guides you.'],
             ['<b>Files</b>', '<b>Scan my files</b>: duplicate files, big files (from 100 MB, 300 MB or 1 GB), empty folders and broken shortcuts in Desktop, Documents, Pictures, Videos, Music and Downloads (and the folders you add). Nothing is deleted without confirmation, everything goes to the Recycle Bin. Then <b>Shred files</b>, <b>Recover deleted files</b> (a Microsoft tool, for experts) and <b>Wipe free space</b> (it can take hours).'],
             ['<b>Disk map</b>', 'The folders that take up the most space, biggest first. Tasso only looks: it deletes nothing.']],
            [34 * mm, W - 2 * M - 34 * mm])
S += [box('Shred files, honestly', ['It overwrites the files with random data and deletes them, so they can no longer be recovered from the disk. Copies in OneDrive, in restore points or in File History stay. To sell the PC, the safest way is Windows Settings &gt; System &gt; Recovery &gt; Reset this PC &gt; Remove everything.'], AMBER, AMBER_BG)]

# 8 Vault
S += chapter(8, 'Vault', 'your passwords')
S += [P('Your passwords in one place, locked with a PIN. They stay <b>only on this PC</b>, encrypted (AES-256) and also protected by your Windows account: no cloud, no internet.')]
S += bullets(['Choose a <b>6-digit PIN</b> (recommended), <b>4 digits</b>, <b>longer</b> (7 to 12, the safest) or <b>No PIN</b>. With a PIN it locks itself after 5 minutes of not being used.',
              '<b>Add</b>, <b>Generate password</b>, <b>Change PIN</b>, <b>Lock</b>. Copied usernames and passwords are cleared from the clipboard after 20 seconds and don\'t end up in the clipboard history.',
              '<b>Stolen?</b> checks whether a password ended up in a data breach with the Have I Been Pwned service: the site only gets a small piece of the password\'s fingerprint, never the password.',
              '<b>Autofill</b>: a small window under login fields with your accounts for that site, or a keyboard shortcut (off by default). Tasso checks the real address of the site and never fills in inside games.'])
S += [box('Careful', ['If you reinstall Windows, change PC or lose your Windows account, these passwords can\'t be recovered. If you forget the PIN, nobody can recover it, not even Tasso. Keep a copy of important passwords somewhere else too.'], RED, RED_BG)]

# 9 Tasso Island
S += chapter(9, 'Tasso Island', 'the island on the edge of the screen')
S += [P('A small island on the edge of the screen, above everything, with your PC\'s real numbers and the buttons you use most, without opening Tasso. It always comes with Tasso. By default it sits at the top centre. It opens when you <b>move the mouse over it</b> or with <b>Ctrl+Alt+B</b> (you can change the shortcut). Gaming and Office each have their own island.')]
S += [P('<b>Closed island</b>: 2 values (in Gaming ping and graphics card temperature, in Office time and processor), at most 3, chosen from FPS, Ping, GPU temp., CPU temp., Processor, Graphics card, Memory, Free space, Time and day, Battery. The ping is the one to the internet (1.1.1.1), not the game server\'s.', 'p')]
S += [P('<b>Open island</b>: up to 9 panels, which you choose and order, plus up to 6 panels of your own.', 'p')]
S += [table([['', 'Default panels'],
             ['<b>Gaming</b>', 'Health, Boost, Cleanup, Optimize, Discord, WhatsApp, Audio, Games, Power'],
             ['<b>Office</b>', 'System, Actions, Optimize, Meetings, Calendar, Clipboard, WhatsApp, Audio, Power'],
             ['<b>To add</b>', 'Music, Capture, Other and, depending on the mode, Meetings, Calendar, Clipboard, Streaming and OBS, Discord']],
            [34 * mm, W - 2 * M - 34 * mm])]
S += [box('Off until you turn it on', ['<b>App notifications in the island</b> (WhatsApp, Telegram, Discord…: Tasso reads them from Windows notifications, never replies and sends them to no one), <b>Show the text of messages</b>, <b>Free games and deals</b>, Steam wishlist discounts, the next Outlook appointment, <b>Keep copied texts</b> and the crosshair. With Windows "Do not disturb", while presenting or with OBS on, messages don\'t expand the island.'], VIOLET, VIOLET_BG)]
S += [P('<b>The Tasso Island page</b> (Settings menu): <b>Show Tasso Island</b> or <b>Hide</b>, which island to set up, where it sits, size, screen, colour and transparency, your apps (programs, folders, websites), the level of the <b>Clean up button</b> (Deep and Extreme ask for a second tap), the <b>Photo button</b> and the extra features, each with its own switch.')]
S += [P('Don\'t want it? Hide it from the menu of the icon next to the clock or from the Tasso Island page. Bring it back with Ctrl+Alt+B or from the same menu.', 'p')]

# 10 Settings
S += chapter(10, 'Tasso settings', 'made for you')
S += tableS([['Setting', 'What it does'],
             ['<b>Tasso updates</b>', '<b>Check for updates</b> and <b>Update now</b>. With <b>Update Tasso automatically</b> (on by default) Tasso downloads the new version, checks that it is signed and reopens; first it warns you and you can say "Not now". It never does it while you play or during a cleanup. With the installer, Tasso Zip and Tasso PDF are updated together.'],
             ['<b>Your name</b>', 'Tasso, Tasso Zip and Tasso PDF greet you with this name. It stays only on the PC.'],
             ['<b>Language</b>', 'Italiano, English, Español, Français, Deutsch. It changes right away.'],
             ['<b>Write to us</b>', 'An idea, a problem or a comment, with up to 2 pictures. Also in Info &amp; index.'],
             ['<b>Appearance</b>', 'Themes: tap a card and Tasso changes colour right away. Gaming and Office each remember their theme. If you want, <b>Use the theme\'s background</b> for the desktop; <b>Put mine back</b> restores yours. Here you also find <b>Show all features</b> and <b>Game covers from the internet</b> (off).'],
             ['<b>Alerts</b>', 'Choose what you want Tasso to warn you about; turn off what doesn\'t interest you.'],
             ['<b>Backup and shortcuts</b>', '<b>Back up photos and documents</b> copies (doesn\'t move) Pictures, Documents, Desktop, Videos and Music where you choose. <b>Desktop shortcut</b>.'],
             ['<b>Processor temperatures</b>', '<b>Start HWiNFO automatically for temperatures</b> (on by default, also for those who update): if the temperature doesn\'t arrive, Tasso opens the HWiNFO you already have by itself, only with the right signature. Windows may ask for your permission until you use <b>Set up HWiNFO</b>: this button copies HWiNFO into a protected Tasso folder (Program Files\\Tasso\\strumenti\\HWiNFO) and from there it always opens it without prompts. Your HWiNFO stays where it is. If you download a newer HWiNFO, Tasso updates the copy by itself, or <b>Update the HWiNFO copy</b> appears. If you close HWiNFO yourself, Tasso won\'t reopen it for 12 hours. <b>How to get temperatures</b> opens the official HWiNFO page.'],
             ['<b>Switches</b>', '<b>Tasso on</b>, <b>Start with Windows</b>, <b>Open Tasso without the Windows prompt</b>, <b>Stay on next to the clock</b>, <b>Auto Boost</b> (in Gaming), <b>Smart alerts</b> (small alerts at the bottom right, for example disk almost full; while you play with Boost only temperature and drive health).'],
             ['<b>PC status on Discord</b>', 'Off by default. Tasso sends the PC report to a Discord channel of yours every few hours and after every cleanup. You need the channel\'s address (webhook): the guide is inside Tasso. From Discord you can only read, not control the PC.'],
             ['<b>Help improve Tasso</b>', 'Anonymous statistics, off until you say yes. No name, no files.'],
             ['<b>Tasso mode</b>', 'Gaming or Office, like the button at the top left.'],
             ['<b>Sleep and power</b>', 'After how long the screen turns off and the PC goes to sleep: these are the real Windows settings.'],
             ['<b>Undo</b>', 'Everything Tasso has changed, one item per row, with <b>Restore</b>. Then <b>Put everything back as it was before Tasso</b>, <b>Windows restore point</b>, <b>Open the Recycle Bin</b>, <b>Registry backup</b> (chapter 11).'],
             ['<b>At the bottom</b>', '<b>Open the logs folder</b>, <b>Close Tasso</b>, <b>Remove Tasso from this PC</b>.']],
            [42 * mm, W - 2 * M - 42 * mm])
S += [P('<b>Info &amp; index</b> (Settings menu): everything Tasso can do, what\'s new, Write to us, the component licenses and what Tasso doesn\'t do, on purpose.', 'small')]

# 11 Turning off
S += chapter(11, 'Turning Tasso off and putting things back', 'you decide')
S += [P('At the bottom left there is the <b>Tasso is on</b> button. Click it to turn Tasso off: when it is off, Tasso <b>doesn\'t start with Windows, doesn\'t run automatic cleanups and doesn\'t send alerts</b>. Tasso asks what to do with the Windows settings it changed:')]
S += [table([['Choice', 'What happens'],
             ['<b>Turn off and restore everything as it was</b>', 'The Windows settings changed by Tasso go back to how they were before it.'],
             ['<b>Turn off and leave everything as it is</b>', 'Tasso turns off, the settings stay as they are now.'],
             ['<b>Cancel</b>', 'Tasso stays on and nothing changes.']],
            [62 * mm, W - 2 * M - 62 * mm])]
S += [box('What goes back and what doesn\'t', ['<b>Goes back:</b> power plan and processor limit, screen off and sleep times, notifications, mouse, Game Mode, privacy settings, startup apps you turned on or off from Tasso, the changes made by Optimize everything, USB power saving and, in Gaming, the gaming commands and game tweaks.',
                                                '<b>Can\'t go back:</b> deleted files, uninstalled programs and installed updates. For programs, drivers and updates there is the Windows restore point.'], VIOLET, VIOLET_BG)]
S += [P('Turning off or restarting the PC doesn\'t put anything back: changes stay until you press <b>Restore</b> yourself (Tasso settings, Undo). To turn Tasso back on, click the button again, or <b>Turn Tasso back on</b> on the Home page.', 'p')]
S += [P('<b>Going back with the Windows restore point</b>', 'h2')]
S += steps(['Press the <b>Windows</b> key, type <b>Create a restore point</b> and open it.',
            'Click <b>System Restore</b> and then <b>Next</b>.',
            'Choose the point <b>"Tasso - before maintenance"</b> and confirm. The PC restarts as it was at that moment; your documents are not touched.'])
S += [P('<b>Removing Tasso</b>', 'h2'),
      P('In Tasso settings press <b>Remove Tasso from this PC</b>. Tasso removes starting with Windows and automatic cleanups, the translations put into games (only the files it added), its folders and the Desktop shortcut; if you leave the tick, it also puts the Windows settings back as they were. The Vault is deleted: first copy the passwords you need. Restore points and registry backups stay, in Documents &gt; Tasso - copie di sicurezza. Tasso Zip and Tasso PDF stay on the PC. Then Tasso\'s uninstaller opens.')]
S += [box('What Tasso doesn\'t do, on purpose', ['<b>Registry cleaning</b>, <b>constant "free RAM"</b>, miracle <b>internet boosters</b>, <b>drivers from unknown sites</b>, <b>overclocking</b> and <b>automatic BIOS updates</b>: either they don\'t really help or they are too risky to do automatically.'], RED, RED_BG)]

# 12 FAQ
S += chapter(12, 'FAQ', 'quick answers')
faq = [
    ('The antivirus, Windows or the browser shows a warning: what do I do?', 'Check that the publisher is <b>Open Source Developer Sergio Tassoni</b>. If it says Unknown publisher, don\'t open it: download Tasso again from the website. "Not commonly downloaded" only means few people have downloaded it so far. If an antivirus quarantines it, you can report it as a false positive to the antivirus maker; for Microsoft Defender go to microsoft.com/wdsi/filesubmission.'),
    ('How do I put it on another PC?', 'Download <b>TassoSetup.exe</b> from <b>sergiotassoni.github.io/tasso/en</b> and install it. Vault passwords don\'t move: they stay on the PC where you saved them.'),
    ('Does it slow down the PC while I play?', 'Very little. While you play, Tasso only reads the numbers it shows and does no cleanups or updates. With Boost, only temperature and drive health alerts arrive.'),
    ('If I turn off the PC, do the settings go back?', 'No. They stay as Tasso set them. They go back only if you ask, from <b>Tasso settings &gt; Undo</b> or by turning Tasso off with "Turn off and restore everything as it was".'),
    ('How does Tasso update?', 'By itself, if <b>Update Tasso automatically</b> is on (it warns you first). Or in <b>Tasso settings &gt; Tasso updates</b>: <b>Check for updates</b> and <b>Update now</b>. Tasso checks the file\'s fingerprint and signature before using it. Your settings stay.'),
    ('Where does it save its stuff?', 'In the <b>%LOCALAPPDATA%\\Tasso</b> folder: settings, logs of every cleanup and the encrypted Vault. The program and its tools (for example PresentMon) are in <b>Program Files\\Tasso</b>; the registry copies made before changes are in the <b>backup-registro</b> and <b>backup</b> folders inside %LOCALAPPDATA%\\Tasso. To go back, use Settings &gt; Undo.'),
    ('A cleanup takes a long time: is that normal?', 'Yes for Deep and Extreme: Windows updates, repair and defragmentation can take time. If a step hangs too long, Tasso skips it and moves on.'),
    ('A white window or a message about WebView2 appears.', 'A free Microsoft component is missing: agree to open the official page, install it, then reopen Tasso.'),
    ('Can I use the PC from my phone?', 'Yes, with <b>Tasso Remote</b> (new in 3.3.2). You find it in the menu on the left, under <b>Settings &gt; Remote</b>: it is off until you turn it on and it only works with Tasso open with administrator permissions. When it is on, Tasso shows a QR code: scan it with your phone camera (on the same Wi-Fi network) and you see the PC screen live, and you touch it with your fingers; there are also a mouse, a keyboard, a remote for Netflix and YouTube and Tasso\'s buttons. Every phone has its own key: <b>Disconnect</b> logs it out at once and changes the QR code (it can only come back by scanning the new QR code or typing the 6-digit code), <b>Disconnect all</b> logs everyone out and changes the QR code. At most 8 devices. If the PC has several screens, at the top of the phone you choose which one to see and use. Don\'t show the QR code live or in photos: it is like a key.'),
    ('HWiNFO opens by itself and Windows asks for permission: is that normal?', 'Yes. If the processor temperature doesn\'t arrive, Tasso opens the HWiNFO you already have by itself (only with its author\'s right signature), and HWiNFO asks for administrator permissions. To stop seeing the prompt use <b>Set up HWiNFO</b> in <b>Settings &gt; Processor temperatures</b>. If you don\'t want it, turn off <b>Start HWiNFO automatically for temperatures</b> there.'),
    ('I have a problem or an idea: who do I tell?', 'Use <b>Write to us</b> inside Tasso or email <b>tasso.services@proton.me</b>.'),
]
for q, a in faq:
    S += [KeepTogether([P('<b>%s</b>' % q, 'p'), P(a, 'p'), Spacer(1, 2)])]
S += [Spacer(1, 10), P('Tasso 3.3.5', 'small')]

# GR-04 (3.3.2): prima di ogni titolo h2 almeno 30 mm liberi, se no si va alla pagina dopo (con una tabella
# subito sotto keepWithNext da solo non basta: il titolo restava l'ultima riga della pagina).
import io
from reportlab.pdfgen.canvas import Canvas
_misura = Canvas(io.BytesIO())
S2 = []
for i, f in enumerate(S):
    if isinstance(f, Paragraph) and f.style.name == 'h2' and not (S2 and isinstance(S2[-1], CondPageBreak)):
        nxt = S[i + 1] if i + 1 < len(S) else None
        serve = 30 * mm
        if nxt is not None and not isinstance(nxt, Paragraph):  # tabella o riquadro: non si spezza, serve tutto
            serve = min(nxt.wrapOn(_misura, W - 2 * M, H)[1], 120 * mm) + 14 * mm
        S2.append(CondPageBreak(serve))
    S2.append(f)
S = S2
doc.build(S)
print('ok')
