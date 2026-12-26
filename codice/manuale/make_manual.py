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
    return [CondPageBreak(90 * mm), Spacer(1, 6), P(('CAPITOLO %d' % n) + ('  ·  ' + kicker if kicker else ''), 'kicker'), P(title, 'h1')]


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
    c.drawCentredString(W / 2, H / 2 - 48 * mm, "Manuale d'uso")
    c.setFont('PopL', 11)
    c.drawCentredString(W / 2, H / 2 - 57 * mm, 'Pulisce, ripara e spinge il tuo PC. In un clic.')
    c.setFont('Pop', 9)
    c.setFillColor(colors.HexColor('#8B91A7'))
    c.drawCentredString(W / 2, 18 * mm, 'Versione 3.3.5  ·  Windows 10 e 11  ·  2026')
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
    c.drawString(M + 14 * mm, H - 10 * mm, "Manuale d'uso")
    c.drawRightString(W - M, 10 * mm, str(doc.page))
    c.restoreState()


doc = BaseDocTemplate(OUT, pagesize=A4, leftMargin=M, rightMargin=M, topMargin=18 * mm, bottomMargin=17 * mm,
                      title="Tasso - Manuale d'uso", author='Tasso', subject='Manuale di Tasso 3.3.5')
frame = Frame(M, 17 * mm, W - 2 * M, H - 35 * mm, id='f', leftPadding=0, rightPadding=0, topPadding=0, bottomPadding=0)
doc.addPageTemplates([PageTemplate(id='cover', frames=[frame], onPage=cover), PageTemplate(id='body', frames=[frame], onPage=page)])

S = []
S += [NextPageTemplate('body'), PageBreak()]

from xml.sax.saxutils import escape as _esc
UFFICIO = [
    ('Stampa e scanner', [
        ('of_print_offline', 'La stampante dice "offline"', 'Riavvia il servizio di stampa, toglie la spunta "Usa stampante offline" e controlla se le stampanti di rete rispondono.'),
        ('of_print_default', 'Stampa sempre sulla stampante sbagliata', 'Spegne "Lascia che Windows gestisca la stampante predefinita" (che la cambia da solo) e ti fa scegliere quella giusta una volta per tutte.'),
        ('of_print_pdf', 'Manca "Stampa su PDF"', 'Rimette la stampante "Microsoft Print to PDF", quella che salva qualsiasi documento come PDF.'),
        ('of_print_find', 'Non trovo la stampante (o i PC) in rete', 'Accende i servizi di Windows che cercano stampanti e PC nella rete dell\'ufficio. Se la rete è "Pubblica" ti spiega perché sono nascosti.'),
        ('of_print_usb', 'La stampante USB non si vede', 'Fa ricercare a Windows le stampanti collegate col cavo, riavvia quelle bloccate e il servizio di stampa.'),
        ('of_scan', 'Lo scanner non funziona', 'Riavvia il servizio di Windows per scanner e fotocamere, sblocca gli scanner bloccati e ti apre il programma per scansionare.'),
    ]),
    ('Word, Excel, Office e Adobe', [
        ('of_office_repair', 'Office si blocca o dà errori', 'Fa la "riparazione rapida" ufficiale di Microsoft Office, senza internet. Documenti e impostazioni restano. Office deve essere chiuso.'),
        ('of_office_update', 'Aggiorna Office', 'Scarica e installa gli aggiornamenti ufficiali di Word, Excel, Outlook e PowerPoint. Molti errori spariscono così.'),
        ('of_office_lost', 'Ho perso un documento non salvato', 'Cerca le copie automatiche di Word, Excel e PowerPoint degli ultimi 14 giorni e te le mette in una cartella in Documenti. Non cancella niente.'),
        ('of_office_crash', 'Word o Excel si chiudono appena li apri', 'Mette da parte il modello di Word rovinato (Normal.dotm, Word ne crea uno nuovo) e ti dice quali componenti aggiuntivi partono con Office.'),
        ('of_office_login', 'Office chiede sempre di accedere o dice "senza licenza"', "Svuota l'accesso e le password salvate di Office (il registro con copia di sicurezza): poi rientri una volta con il tuo account e torna tutto a posto."),
        ('of_office_addins', 'Manca il pulsante di Teams in Outlook', 'Riaccende il componente "Riunione di Teams" di Outlook quando sparisce e svuota la cache dei componenti aggiuntivi di Office.'),
        ('of_office_gpu', 'Word o Excel lenti, sfarfallano o restano bianchi', "Spegne l'accelerazione grafica di Office, la causa più comune di finestre bianche, sfarfallii e scatti mentre scorri. Puoi tornare indietro."),
        ('of_office_cache', 'Word o Excel non salvano su OneDrive o SharePoint', 'Mette da parte la memoria dei documenti di Office (si rovina e blocca i salvataggi online, "Caricamento in sospeso"). Office ne crea una nuova. Non cancella niente.'),
        ('of_office_protected', 'Il file scaricato si apre in "Visualizzazione protetta"', 'Ti spiega perché Word ed Excel aprono i file arrivati da internet in sola lettura e come sbloccare solo quelli di cui ti fidi. La protezione non la spegne: serve contro i virus nelle email. Controlla e spiega.'),
        ('of_excel_locked', 'Il file è "bloccato da un altro utente"', 'Chiude le copie di Word, Excel e PowerPoint rimaste aperte in sottofondo senza finestra (spesso l\'"altro utente" sei tu) e ti spiega cosa fare se il file è aperto davvero da un collega.'),
        ('of_regional', 'Date, decimali o file CSV sbagliati in Excel', 'Rimette i formati italiani di Windows che usa Excel: date giorno/mese/anno, virgola per i decimali, punto e virgola nei file CSV (così non finisce tutto in una colonna). Puoi tornare indietro.'),
        ('of_adobe', 'Adobe Acrobat Reader non apre i PDF o si blocca', 'Chiude Acrobat se è bloccato, mette da parte le sue impostazioni rovinate (riparte come nuovo) e avvia la riparazione ufficiale di Adobe. I tuoi PDF non si toccano.'),
    ]),
    ('Outlook e posta', [
        ('of_outlook_open', 'Outlook non si apre', 'Se Outlook è bloccato da più di 2 minuti senza finestra lo chiude, poi lo riapre sistemando il riquadro delle cartelle (la causa più comune). Posta e cartelle restano.'),
        ('of_outlook_search', 'La ricerca di Outlook non trova le email', "Fa ricostruire a Windows l'indice di ricerca da zero. Ci vogliono alcune ore col PC acceso, poi la ricerca torna completa."),
        ('of_outlook_mail', 'Le email non arrivano o non partono', "Controlla internet, i server di posta Microsoft e lo spazio su disco e ti dice dov'è il problema. Le impostazioni dell'account le cambi tu."),
        ('of_outlook_size', 'Outlook lento: la casella è troppo grande', 'Misura i file della posta di Outlook e ti dice se sono troppo grandi e cosa fare per alleggerirli. Non cancella email.'),
        ('of_outlook_pwd', 'Outlook chiede sempre la password', 'Toglie le password vecchie di Outlook e Office salvate in Windows: le reinserisci una volta e restano.'),
        ('of_outlook_attach', 'Gli allegati di Outlook non si aprono', 'Svuota la cartella nascosta dove Outlook apre gli allegati, quando è piena e dà errore. I file vengono spostati in Documenti, non cancellati.'),
        ('of_outlook_reminders', 'I promemoria di Outlook impazziscono', "Ricrea l'elenco dei promemoria quando ne compaiono di vecchi o doppi, o non compaiono per niente. Appuntamenti e attività restano."),
        ('of_outlook_ost', 'Outlook non si aggiorna o mostra cartelle vuote', 'Mette da parte il file locale di Outlook (.ost): Outlook lo riscarica dal server con le mail giuste. Solo per account Microsoft 365, Exchange e Outlook.com; con un account IMAP non tocca niente (calendario e contatti sono solo nel file locale). Non cancella niente.'),
        ('of_outlook_classic', 'Outlook è cambiato: rivoglio quello di prima', 'Se Windows è passato da solo al "nuovo Outlook", rimette Outlook classico come predefinito (se è installato) e lo apre. Le mail sono le stesse: cambia solo il programma.'),
        ('of_links', 'I link nelle email non si aprono', 'Controlla il browser predefinito, il problema più comune quando Outlook dice "criteri dell\'organizzazione" o non fa niente. Ti apre la pagina giusta per sceglierlo di nuovo (Windows non lascia farlo ai programmi). Controlla e spiega.'),
        ('of_mailto', '"Nessun programma di posta" quando invio un file per email', 'Rimette Outlook come programma di posta di Windows, quello che usano "Invia a > Destinatario posta" e i pulsanti "Invia per email" degli altri programmi. Puoi tornare indietro.'),
    ]),
    ('Teams e riunioni', [
        ('of_teams', 'Teams lento, bianco o non si apre', 'Chiude Teams e svuota la sua cache, la soluzione ufficiale di Microsoft. Chat, file e riunioni restano (sono online). Se sei in una chiamata non lo chiude: te lo dice e aspetta.'),
        ('fix_game_crackle', "L'audio gracchia nelle chiamate", "Riavvia l'audio di Windows, spegne il risparmio energetico delle porte USB (causa comune con le cuffie USB) e controlla le cuffie Bluetooth in modalità chiamata. Puoi tornare indietro."),
        ('of_meet_mic', 'In riunione non mi sentono', "Toglie il muto al microfono e alza il volume se è a zero, controlla che Windows non blocchi il microfono a Teams, Zoom e Meet e, solo se non lo vede, riavvia l'audio."),
        ('of_meet_cam', 'La webcam non va', 'Ti dice se la webcam è già usata da un altro programma, la riaccende se era spenta, riavvia il servizio della fotocamera e controlla la privacy.'),
        ('of_meet_bt', 'Le cuffie Bluetooth non si collegano', 'Riavvia il Bluetooth e i suoi servizi audio. Ti spiega anche perché in chiamata le cuffie Bluetooth si sentono peggio.'),
        ('of_meet_speaker', 'Non sento gli altri in riunione', "Toglie il muto alle casse e alza il volume se è a zero, riavvia l'audio solo se Windows non le vede e ti dice dove scegliere le cuffie giuste."),
        ('of_notif', 'Non arrivano le notifiche di Teams e Outlook', 'Riaccende le notifiche di Windows e quelle di Teams e Outlook se erano spente, e ti dice come vedere se è acceso "Non disturbare". Puoi tornare indietro.'),
        ('of_cam_busy', 'La webcam è "usata da un altro programma"', 'Ti dice quale programma sta usando adesso la webcam o il microfono (Teams, Zoom, il browser...), così sai cosa chiudere. Controlla e spiega.'),
        ('of_sound_comm', 'Il volume si abbassa da solo durante le chiamate', 'Dice a Windows di non abbassare più musica e altri suoni quando sei in chiamata su Teams o Zoom. Puoi tornare indietro.'),
        ('of_new_call', 'Tutto pronto per la videochiamata?', 'Prova in pochi secondi webcam, microfono, casse o cuffie e internet. Ti dice cosa va e cosa no e, se serve, ti propone la riparazione con un pulsante. Controlla e spiega.'),
        ('of_new_meeting', 'Modalità riunione', "Premi prima di una chiamata: niente notifiche, OneDrive e aggiornamenti di Windows in pausa, PC al massimo. A fine chiamata (con Tasso aperto) si spegne da sola e rimette tutto com'era. Premi di nuovo per spegnerla subito."),
        ('of_new_camlog', 'Chi ha usato webcam e microfono', "Ti fa vedere quali programmi hanno usato la webcam e il microfono negli ultimi 30 giorni (con l'ultima volta di ciascuno) e chi li sta usando adesso. Così scopri se qualcuno ti guarda o ascolta. Controlla e spiega."),
    ]),
    ('File, cartelle e zip', [
        ('of_open_with', 'I file si aprono con il programma sbagliato', 'Ti dice con quale programma si aprono PDF, documenti di Word ed Excel, foto, file zip e link, e ti apre la pagina giusta per cambiarlo (Windows non lascia farlo ai programmi, per sicurezza). Controlla e spiega.'),
        ('of_zip', 'I file .zip non si aprono o danno errore', 'Controlla con cosa si aprono i file zip, rimette le "cartelle compresse" di Windows se un programma disinstallato le ha rotte e ti dice cosa fare con zip protetti da password, file bloccati e nomi troppo lunghi.'),
        ('of_longpath', '"Il nome del file è troppo lungo"', 'Accende in Windows i percorsi lunghi (oltre 260 caratteri), utile con le cartelle di OneDrive, SharePoint e del server. Ti dice anche come accorciare, perché alcuni programmi restano al limite.'),
        ('of_file_locked', 'Non posso cancellare o rinominare un file ("è aperto in un altro programma")', "Chiude l'anteprima di Esplora file e riavvia Esplora file, che spesso tengono il file occupato. Le finestre delle cartelle si chiudono: se stai copiando file, aspetta che finisca."),
        ('of_deleted', 'Ho cancellato un file per sbaglio', 'Ti dice dove può essere: Cestino, Cestino di OneDrive, versioni precedenti, Cronologia file. Apre il Cestino. Se non c\'è, prova lo strumento "Recupera file cancellati" di Tasso. Controlla e spiega.'),
        ('of_hidden_files', 'Una cartella o un file è sparito (forse è nascosto)', 'Fa vedere file e cartelle nascosti e, se una chiavetta ha le cartelle nascoste da un virus (succede spesso), le fa ricomparire. Puoi tornare indietro.'),
        ('of_shortcuts', 'Icone del desktop che non aprono più niente', 'Trova sul desktop i collegamenti che puntano a programmi o file che non ci sono più e li sposta in una cartella dentro Documenti (non li cancella).'),
        ('of_folders_slow', 'Le cartelle si aprono lente o con la vista sbagliata', 'Azzera le viste salvate delle cartelle (icone, colonne, ordine), che col tempo si rovinano e rallentano Esplora file. Con copia di sicurezza. Cartelle e file non si toccano.'),
        ('of_explorer_home', 'Esplora file si apre su "Home" invece di "Questo PC"', 'Fa aprire Esplora file direttamente su Questo PC, con dischi, chiavette e unità di rete in vista. Puoi tornare indietro.'),
        ('of_disk_full', 'Il disco C: è pieno', 'Ti dice cosa occupa più spazio (Download, Desktop, Documenti, Cestino, OneDrive, vecchio Windows) e cosa puoi liberare in sicurezza. Non cancella niente da solo. Controlla e spiega.'),
        ('of_context_menu', 'Windows 11: il menu del tasto destro è corto', 'Rimette il menu completo del tasto destro (come in Windows 10), senza dover premere "Mostra altre opzioni" ogni volta. Puoi tornare indietro.'),
    ]),
    ('Rete, Wi-Fi e VPN', [
        ('of_wifi_drop', 'Il Wi-Fi si stacca spesso', 'Impedisce a Windows di spegnere il Wi-Fi per risparmiare energia (la causa più comune) e ti dice quanto è forte il segnale.'),
        ('of_wifi_conn', 'Il Wi-Fi non si collega', 'Riaccende la scheda Wi-Fi se è spenta, riavvia il servizio del Wi-Fi e la scheda. Le reti e le password salvate restano.'),
        ('of_vpn', 'La VPN non si collega', "Riavvia i servizi di Windows per le VPN e quelli del programma VPN dell'ufficio (FortiClient, GlobalProtect, Cisco...), e rimette l'ora giusta."),
        ('of_vpn_dns', "Con la VPN i siti dell'ufficio non si aprono", 'Svuota la memoria degli indirizzi (DNS), registra di nuovo il PC nella rete e ti mostra quali server DNS sta usando.'),
        ('of_netdrive', 'Le unità di rete hanno la X rossa', 'Controlla le unità di rete (Z:, S:...) una per una, ti dice quali server rispondono e apre quelle raggiungibili per ricollegarle.'),
        ('of_netpwd', 'La cartella di rete chiede sempre la password', "Ti mostra le password salvate per i server dell'ufficio e ti apre il posto dove sistemarle. La password nuova la scrivi tu."),
        ('of_proxy', "Internet c'è ma i siti non si aprono", 'Controlla il "proxy" (un passaggio obbligato per internet): se è rimasto quello di un programma tolto e non funziona, lo spegne (con copia di sicurezza).'),
        ('of_ethernet', 'Il cavo di rete è collegato ma non va', "Controlla la scheda di rete del cavo: se è spenta la riaccende, se va lenta ti dice di cambiare cavo, poi la riavvia e chiede di nuovo l'indirizzo al router."),
        ('of_metered', 'Aggiornamenti e OneDrive fermi: "connessione a consumo"', 'Se la rete Wi-Fi che usi è segnata "a consumo", Windows e OneDrive non scaricano. Toglie il segno dalla rete di casa o dell\'ufficio (non dall\'hotspot del telefono). Puoi rimetterlo.'),
        ('of_net_slow', 'Internet è lento solo su questo PC', 'Controlla segnale Wi-Fi, velocità del cavo, VPN e i programmi che scaricano o caricano in sottofondo (OneDrive, aggiornamenti). Ti dice cosa rallenta. Controlla e spiega.'),
        ('of_rdp', 'Desktop remoto: schermo nero, lento o non si collega', 'Svuota la memoria delle immagini del Desktop remoto (causa schermi neri e pezzi di finestra sbagliati) e controlla se i computer a cui ti colleghi rispondono. Le connessioni salvate restano.'),
        ('of_hosts', 'Un sito di lavoro è bloccato senza motivo', 'Controlla il file "hosts" di Windows, dove vecchi programmi o righe dimenticate possono bloccare o deviare siti come Microsoft, Google o la banca. Mette da parte solo le righe sospette, con copia di sicurezza. I filtri per famiglie e i blocchi dei siti di svago restano.'),
        ('of_static_ip', "Il portatile non va su internet in un'altra rete", "Se la scheda di rete ha un indirizzo o un DNS messi a mano (di un'altra rete) e qui non funzionano, li rimette automatici. Salva prima i valori vecchi in un file, per rimetterli in ufficio."),
    ]),
    ('Schermi e USB', [
        ('of_second_screen', 'Il secondo schermo è nero', 'Fa ricercare gli schermi collegati e mette "Estendi" (come Win+P), così il secondo monitor si accende accanto al primo.'),
        ('of_projector', 'Il proiettore o la TV non mostrano niente', 'Mette "Duplica" (come Win+P): il proiettore o la TV mostrano lo stesso schermo del portatile.'),
        ('of_rotated', 'Lo schermo è girato', 'Rimette dritti gli schermi girati di lato o sottosopra (succede premendo per sbaglio Ctrl+Alt+frecce).'),
        ('of_blurry', 'Scritte sfocate o troppo piccole', 'Accende la correzione di Windows per i programmi sfocati e la scrittura più nitida (ClearType). Poi ti apre la grandezza del testo.'),
        ('of_usb', 'Chiavetta, disco USB o docking non vanno', "Riavvia le porte USB bloccate, fa ricercare i dispositivi e dà una lettera (E:, F:...) alle chiavette che non ce l'hanno. Non formatta mai niente."),
        ('of_usb_drop', 'Mouse, chiavette o periferiche USB si staccano da sole', 'Spegne il risparmio energetico delle porte USB, la causa più comune di mouse, tastiere, chiavette e docking che si staccano. Consuma pochissimo in più. Puoi tornare indietro.'),
        ('of_screen_off', 'Lo schermo si spegne o si blocca troppo presto', "Se lo schermo si spegne o chiede la password dopo 1-2 minuti, porta l'attesa a 10 minuti con la corrente e 5 a batteria. Ti dice anche se è l'ufficio a deciderlo."),
        ('fix_game_screen', 'Lo schermo diventa nero', 'Prova a far ripartire la scheda video senza riavviare il PC (lo schermo lampeggia un attimo) e ti spiega i tasti per rimettere lo schermo giusto e la risoluzione.'),
        ('of_brightness', 'La luminosità cambia da sola', 'Spegne la luminosità automatica di Windows (quella che scurisce lo schermo con il sensore di luce) e ti dice cosa altro la cambia. Puoi riaccenderla dalle impostazioni.'),
        ('of_snip', 'Win + Maiusc + S (cattura dello schermo) non funziona', 'Controlla che lo Strumento di cattura ci sia e funzioni, fa catturare lo schermo anche con il tasto Stamp e ti dice dove finiscono le catture. Puoi tornare indietro.'),
    ]),
    ('Mouse, tastiera e portatile', [
        ('of_keyboard', 'La tastiera scrive i simboli sbagliati', 'Rimette la tastiera italiana come predefinita e spegne Alt+Maiusc, la scorciatoia che la cambia per sbaglio in inglese (con copia di sicurezza).'),
        ('of_clipboard', 'Copia e incolla non funziona', 'Riavvia il servizio degli appunti di Windows (e quello del Desktop remoto, se lo usi).'),
        ('of_clipboard_history', 'Voglio ritrovare le cose copiate prima (Win + V)', 'Accende la cronologia degli appunti: con Win + V ritrovi le ultime cose copiate, testi e immagini. Resta solo su questo PC. Puoi spegnerla quando vuoi.'),
        ('of_mouse', 'Il mouse va troppo piano, troppo veloce o il doppio clic non va', 'Rimette velocità del puntatore, doppio clic e rotellina come quando Windows è nuovo (con copia di sicurezza) e ti dice se i tasti del mouse sono invertiti.'),
        ('of_touchpad', 'Il touchpad del portatile non funziona', 'Riaccende il touchpad se era spento in Gestione dispositivi, riavvia il suo driver e ti dice dove si accende in Windows e quale tasto Fn lo spegne.'),
        ('of_numlock', 'Il tastierino numerico è spento quando accendo il PC', 'Fa partire Windows con il Bloc Num acceso, così il PIN e i numeri a destra della tastiera funzionano subito. Puoi tornare indietro.'),
        ('of_sticky', 'La tastiera fa bip, scrive lento o i tasti restano premuti', 'Spegne Tasti permanenti, Filtro tasti e Segnali acustici (si accendono per sbaglio premendo Maiusc 5 volte o tenendolo premuto) e le loro scorciatoie. Con copia di sicurezza.'),
        ('of_win_key', 'Il tasto Windows non funziona', 'Controlla se il tasto Windows è bloccato da un\'impostazione e lo sblocca (se non l\'ha deciso l\'ufficio), con copia di sicurezza. Ti dice anche il blocco "Gaming" che hanno molte tastiere.'),
        ('of_battery', 'La batteria del portatile dura poco', 'Legge quanto si è consumata la batteria rispetto a nuova e i cicli di ricarica, e ti dice cosa la scarica e se è da cambiare. Controlla e spiega.'),
    ]),
    ('Windows lento o bloccato', [
        ('of_explorer', 'Esplora file si blocca o è lento', "Riavvia Esplora file e controlla se un'unità di rete che non risponde lo sta rallentando. Le finestre delle cartelle aperte si chiudono: se stai copiando file, aspetta che finisca."),
        ('of_taskbar', 'Barra in basso bloccata o icone sparite', 'Ricrea le icone di Windows e riavvia barra delle applicazioni, menu Start e area notifiche. Se stai copiando file, aspetta che finisca.'),
        ('of_taskbar_hidden', 'La barra in basso si nasconde da sola', 'Spegne "Nascondi automaticamente la barra delle applicazioni", così la barra con Start e i programmi aperti resta sempre visibile. Puoi tornare indietro.'),
        ('of_desktop_icons', 'Le icone del desktop sono sparite', 'Rifà vedere le icone del desktop se erano nascoste, rimette il Cestino (e Questo PC, se era stato tolto) e ti dice se il desktop è finito dentro OneDrive. Puoi tornare indietro.'),
        ('of_hung', 'Un programma non risponde', 'Trova i programmi bloccati ("Non risponde") da più di 20 secondi e li chiude. Word, Excel e Outlook non li chiude mai (spesso stanno solo salvando). Il lavoro non salvato nel programma chiuso si perde.'),
        ('fix_game_start', 'Un programma non parte (manca un file .dll)', 'Se un programma dice che manca un file .dll o si chiude appena lo apri: Tasso installa o ripara i componenti di Windows che servono ai programmi (Visual C++, DirectX, .NET) dal sito ufficiale Microsoft. 2-5 minuti.'),
        ('fix_game_freeze', 'Il PC si blocca con file grandi', 'Controlla la memoria (RAM), il file di paging (se è spento o piccolo il PC si blocca con i file grandi) e lo spazio sul disco, e ti dice cosa sistemare.'),
        ('fix_game_heat', 'Il PC si scalda', 'Legge le temperature di processore e scheda video, controlla se il PC rallenta per il caldo e ti dice come rinfrescarlo. Non tocca le ventole.'),
        ('of_slow_now', 'Il PC è lento adesso', 'Guarda cosa stanno usando processore, memoria e disco in questo momento e ti dice quale programma pesa di più e cosa fare. Non chiude niente. Controlla e spiega.'),
        ('of_fonts', 'Scritte strane o caratteri che mancano', 'Ricostruisce la memoria dei caratteri di Windows quando le scritte si vedono a quadratini o con il carattere sbagliato. Serve un riavvio.'),
        ('of_thumbs', 'Non vedo le anteprime di foto e documenti', 'Riaccende le anteprime in Esplora file se erano spente e ricrea le miniature rovinate. Se stai copiando file, aspetta che finisca.'),
        ('of_ext', 'Non vedo .pdf .docx alla fine dei file', "Fa vedere sempre l'estensione dei file (.pdf, .docx, .exe). Così capisci cos'è un file e riconosci gli allegati truffa come fattura.pdf.exe."),
        ('of_slow_boot', 'Il PC ci mette tanto ad accendersi', 'Misura quanto ci mette Windows a partire, trova i programmi che lo rallentano e ti dice cosa spegnere. Controlla e spiega.'),
        ('of_fast_startup', 'Spegnendo il PC i problemi non spariscono', 'Spegne l\'"Avvio rapido": così "Arresta il sistema" spegne davvero Windows e ripulisce tutto come un riavvio. L\'accensione può durare qualche secondo in più. Puoi tornare indietro.'),
        ('of_sleep', 'Il PC non va in sospensione o si riaccende da solo', 'Ti dice quale programma o dispositivo tiene sveglio il PC o lo ha riacceso. Controlla e spiega cosa fare.'),
    ]),
    ('Ora, OneDrive, account e sicurezza', [
        ('of_time', "L'ora è sbagliata (e i siti danno errore)", 'Rimette l\'ora giusta da internet. Con l\'ora sbagliata i siti dicono "connessione non privata" e VPN e Office non si collegano.'),
        ('of_onedrive', 'OneDrive non sincronizza', 'Fa il "reset" ufficiale di OneDrive: si riavvia e ricontrolla tutti i file. I file non vengono cancellati, né sul PC né online.'),
        ('of_onedrive_space', 'Libera spazio con OneDrive', 'I file di OneDrive che non modifichi da 60 giorni restano online e smettono di occupare il disco. Li vedi sempre, si riscaricano quando li apri (serve internet). Solo i file sopra 1 MB, al massimo 5.000 alla volta.'),
        ('of_onedrive_conflict', 'In OneDrive ci sono file doppi con il nome del PC', 'Trova le copie che OneDrive crea quando lo stesso file viene cambiato in due posti (es. "Offerta-PCUFFICIO.docx") e te le elenca in un file, così scegli tu quale tenere. Non cancella niente. Controlla e spiega.'),
        ('of_suspicious', 'Controllo dei programmi sospetti', "Fa la scansione veloce dell'antivirus di Windows e cerca i programmi senza firma che partono da soli da cartelle insolite. Ti dice cosa guardare, non cancella niente da solo."),
        ('of_activation', 'Compare la scritta "Attiva Windows"', 'Controlla se Windows è attivato e con che licenza, e ti spiega cosa fare. Tasso non usa e non userà mai programmi pirata per attivare. Controlla e spiega.'),
        ('of_temp_profile', 'Sono entrato con un "profilo temporaneo" (desktop vuoto)', "Controlla se Windows ti ha fatto entrare con un profilo temporaneo e ti dice dov'è il tuo profilo vero: i tuoi file di solito sono ancora tutti lì. Controlla e spiega."),
        ('of_pwd_expire', 'La password di Windows sta per scadere', "Ti dice quando scade la password del tuo account di Windows o dell'ufficio e come cambiarla prima (Ctrl + Alt + Canc > Cambia password). Tasso non vede né salva la password. Controlla e spiega."),
        ('of_bitlocker', 'Il PC chiede la chiave di ripristino BitLocker', "Controlla se i dischi sono protetti con BitLocker e ti dice dove trovare la chiave di ripristino (account Microsoft o dell'ufficio) prima che serva. Tasso non mostra né salva la chiave. Controlla e spiega."),
        ('of_new_lock', 'Blocca il PC quando ti alzi', "Accende il blocco automatico: dopo 5 minuti senza toccare mouse e tastiera lo schermo si blocca e per rientrare serve il PIN o la password (se il tuo account ne ha uno). Premi di nuovo per rimettere com'era."),
    ]),
]
SCHEDE = [
    ('fix_audio', "Non sento l'audio", 'Riavvia i servizi audio di Windows e controlla le schede audio.'),
    ('fix_net', 'Internet non va', 'Rinnova la connessione e ripristina le impostazioni di rete. Poi serve un riavvio.'),
    ('fix_wu', 'Windows Update bloccato', 'Ripristina i componenti di aggiornamento quando gli update non si installano.'),
    ('repair', 'Windows dà errori', 'Controlla e ripara i file di sistema danneggiati (DISM + SFC). 20–40 minuti.'),
    ('devices', 'Una periferica non va', 'Controlla mouse, tastiera, rete, video e USB e ti dice quale ha problemi.'),
    ('', 'Il disco fa i capricci', 'Controlla errori, salute e usura dei dischi.'),
    ('fix_print', 'La stampante non stampa', 'Riavvia il servizio di stampa e svuota la coda bloccata. È la causa più comune quando non esce niente.'),
    ('fix_store', 'Lo Store e le app non si aprono', 'Svuota la cache del Microsoft Store e ripara lo Store quando le app restano bianche o non si aggiornano.'),
    ('fix_search', 'Ricerca e menu Start bloccati', 'Riavvia la ricerca di Windows e il menu Start quando non rispondono o non trovano i programmi.'),
    ('of_new_camlog', 'Chi usa webcam e microfono', 'Ti fa vedere quali programmi hanno usato la webcam e il microfono negli ultimi 30 giorni e chi li sta usando adesso. Così scopri se qualcuno ti guarda o ti ascolta.'),
    ('', 'Fai aiutare un amico', 'Un amico ti dà aiuto da remoto: vede il tuo schermo e ti aiuta. Si usa Assistenza rapida (Quick Assist), un programma gratuito di Windows. Spiegato passo passo.'),
    ('fix_game_lag', 'Il gioco va a scatti', 'Accende la Modalità Gioco di Windows e ti dice se il PC sta risparmiando energia mentre giochi. Le cache della grafica non le cancella: servono proprio a non scattare.'),
    ('fix_game_start', 'Il gioco non parte o si chiude', 'Installa o ripara i "pezzi" di Windows che servono ai giochi (Visual C++, DirectX, .NET) dal sito ufficiale Microsoft, anche quando manca un file .dll. 2-5 minuti.'),
    ('fix_game_pads', 'Controller, cuffie o microfono non vanno', "Riavvia controller, cuffie, microfono e periferiche USB o Bluetooth bloccate, e l'audio di Windows. Controlla anche se il microfono è bloccato dalla privacy."),
    ('of_new_call', 'Prova microfono e cuffie', 'Prima di una chat vocale o di una diretta: prova in pochi secondi microfono, cuffie, webcam e internet. Se qualcosa non va, ti propone la riparazione con un pulsante.'),
    ('fix_game_ping', 'Ping alto o lag online', 'Il "ping" è il tempo che serve a un tuo comando per arrivare al server del gioco. Tasso svuota la memoria degli indirizzi internet, rimette la rete di Windows come deve essere, ferma la condivisione nascosta degli aggiornamenti e ti dice se il Wi-Fi ti sta rallentando.'),
    ('fix_game_launcher', 'Steam, Epic o altri launcher non si aprono', 'Il "launcher" è il programma da cui apri i giochi (Steam, Epic, EA, Battle.net, Riot, Ubisoft, GOG). Se resta bianco, nero o non si apre, Tasso lo chiude e svuota le sue pagine salvate. Giochi, account e salvataggi non vengono toccati.'),
    ('fix_game_screen', 'Schermo nero o risoluzione sbagliata', 'Prova a far ripartire la scheda video senza riavviare il PC (lo schermo lampeggia) e ti spiega i tasti per rimettere il gioco a schermo intero o lo schermo giusto.'),
    ('fix_game_fps', 'Pochi FPS (il gioco va lento)', 'Gli "FPS" sono le immagini al secondo: più sono, più il gioco è fluido. Sui PC fissi Tasso sceglie il piano energetico più veloce (sui portatili non lo cambia, come Ottimizza tutto), accende la Modalità Gioco e ti dice cosa sta rubando potenza (batteria, memoria piena, programmi pesanti).'),
    ('fix_game_xbox', 'App Xbox e Game Pass non vanno', "Quando i giochi Game Pass non si installano, non partono o ti chiedono sempre l'accesso: Tasso riavvia i servizi Xbox di Windows e ripara l'app Xbox e lo Store."),
    ('fix_game_anticheat', "Errore dell'anti-cheat", 'L\'"anti-cheat" è il programma che blocca chi bara nei giochi online (Vanguard di LoL e Valorant, Easy Anti-Cheat di Fortnite e Apex, BattlEye). Se un altro programma l\'ha spento il gioco non parte: Tasso lo rimette a posto senza toccare i suoi file.'),
    ('fix_game_mouse', 'La mira con il mouse non è precisa', 'Spegne l\'"accelerazione" del puntatore di Windows: lo stesso movimento del mouse sposta la mira sempre della stessa quantità, piano o veloce. Si torna indietro con un doppio clic.'),
    ('fix_game_minimize', 'Il gioco si riduce a icona da solo', 'Rimette la protezione di Windows che impedisce agli altri programmi di "rubare" la finestra mentre giochi e ti dice quali programmi aperti lo fanno di solito.'),
    ('fix_game_download', 'I download dei giochi sono lenti', 'Controlla cosa rallenta Steam, Epic e Xbox (rete "a consumo", limiti di velocità, aggiornamenti, disco pieno), svuota la memoria web di Steam e ti dice come togliere il limite e svuotare la cache dei download. Giochi e salvataggi restano.'),
    ('fix_game_save', 'Il gioco non salva', 'Controlla se la protezione delle cartelle di Windows o OneDrive bloccano il salvataggio, e ti dice come consentire il gioco senza spegnere le protezioni.'),
    ('fix_game_gpucrash', 'Errore della scheda video (DEVICE_REMOVED)', 'Conta quante volte il driver video si è bloccato, controlla temperatura, driver e overclock, e ti dice cosa fare in ordine.'),
    ('fix_game_heat', 'Il PC si scalda troppo', 'Legge le temperature di processore e scheda video, controlla se il PC rallenta per il caldo e ti dice come rinfrescarlo.'),
    ('fix_game_hz', 'Lo schermo va a 60 Hz invece di 144', 'Controlla gli Hz di ogni schermo e ti dice il numero più alto da scegliere, aprendo le impostazioni giuste. Se vede solo 60 ti dice perché (cavo, porta, driver).'),
    ('fix_game_gpuswitch', 'Il portatile usa la scheda video sbagliata', 'Sui portatili con due schede video controlla quale usano i giochi e ti dice come fissare quella potente.'),
    ('fix_game_overlays', 'Programmi sopra al gioco che rallentano', 'Spegne la registrazione in sottofondo di Windows e trova gli overlay che pesano (NVIDIA, Overwolf, Medal…).'),
    ('fix_game_space', "Non c'è spazio per installare", 'Ti dice lo spazio libero di ogni disco e i giochi che occupano di più, e svuota i download di Steam rimasti a metà.'),
    ('fix_game_nat', 'Chat vocale o partite online (NAT)', 'Per "NAT rigido", party chat che non si collega o altri giocatori che non entrano nella tua partita: rimette a posto i servizi di rete dei giochi e controlla il microfono.'),
    ('fix_game_crackle', "L'audio gracchia mentre giochi", "Riavvia l'audio, spegne il risparmio energetico delle porte USB e controlla le cuffie Bluetooth in modalità chiamata."),
    ('fix_game_inputlag', 'Ritardo tra mouse e gioco (input lag)', 'Accende la Modalità Gioco, controlla Hz, batteria e accelerazione del mouse, e ti dice cosa cambiare nel gioco.'),
    ('fix_game_loading', 'I giochi caricano lentamente', "Controlla se i giochi sono su un disco meccanico (HDD) e ti spiega come spostarli sull'SSD senza riscaricarli."),
    ('fix_game_fullscreen', 'Il gioco non va a schermo intero', 'Controlla il ridimensionamento di Windows e le vecchie impostazioni di compatibilità, e ti spiega i tasti per sistemarlo.'),
    ('fix_game_controller', 'Il controller non viene riconosciuto', 'Riavvia controller e Bluetooth bloccati, trova i programmi che "rubano" il controller e ti spiega Steam Input.'),
    ('fix_game_freeze', 'Il gioco si blocca nel caricamento', 'Controlla RAM, file di paging (spento o piccolo è la causa più comune) e spazio sul disco, e ti dice cosa sistemare.'),
    ('fix_discord', 'Discord non va o non ti sentono', 'Chiude Discord bloccato, svuota la sua cache (messaggi e accesso restano) e controlla che Windows non blocchi il microfono.'),
]
SCH = {i: (n, d) for i, n, d in SCHEDE if i}


def tableS(rows, widths, head_bg=INK, insieme=()):
    # come table(), ma si può dividere tra due pagine (la riga del titolo si ripete)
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
# Modalità riunione: il testo vero (Prestazioni elevate solo se il PC lo permette)
RIUNIONE = ('Modalità riunione', 'Premi prima di una chiamata: niente notifiche di Windows, OneDrive e aggiornamenti di Windows in pausa e, se il PC lo permette, alimentazione al massimo (Prestazioni elevate). Tasso scrive cosa è riuscito a cambiare. Con Tasso aperto si spegne da sola 10 minuti dopo la fine della chiamata (al massimo dopo 4 ore) e rimette tutto com\'era. Premi di nuovo per spegnerla subito.')

# Indice
S += [P('Indice', 'h1'), Spacer(1, 4)]
toc = [
    ('1', 'Primi passi', 'installare, la firma, Gaming o Ufficio, il menu'),
    ('2', 'La Home', 'Gaming e Ufficio, a colpo d\'occhio'),
    ('3', 'Boost e Giochi', 'solo in Gaming: Boost, libreria, traduzione, FPS'),
    ('4', 'Ottimizza tutto', 'misura, sistema Windows, misura di nuovo'),
    ('5', 'Pulisci', 'le 5 pulizie, la pulizia programmata, il Voto al PC'),
    ('6', 'Salute e problemi, Risolvi un problema', 'Windows, Gaming e i 109 problemi dell\'Ufficio'),
    ('7', 'Le altre pagine di Pulisci e ripara', 'Avvio del PC, Programmi, Internet, Hardware, File, Mappa del disco'),
    ('8', 'Portachiavi', 'le password chiuse con un PIN'),
    ('9', 'Tasso Island', 'l\'isola sul bordo dello schermo'),
    ('10', 'Impostazioni di Tasso', 'aggiornamenti, aspetto, interruttori, Torna indietro'),
    ('11', 'Spegnere Tasso e rimettere com\'era', 'l\'interruttore, il punto di ripristino, togliere Tasso'),
    ('12', 'Domande frequenti', 'antivirus, browser, aggiornamenti, altro PC'),
]
rows = [[Paragraph('<font name="PopB" color="#0FA46E">%s</font>' % n, st['toc']), Paragraph('<b>%s</b>' % t, st['toc']), Paragraph(d, st['small'])] for n, t, d in toc]
tt = Table(rows, colWidths=[12 * mm, 70 * mm, W - 2 * M - 82 * mm])
tt.setStyle(TableStyle([('LINEBELOW', (0, 0), (-1, -1), 0.5, LINE), ('VALIGN', (0, 0), (-1, -1), 'MIDDLE'), ('TOPPADDING', (0, 0), (-1, -1), 4), ('BOTTOMPADDING', (0, 0), (-1, -1), 4)]))
S += [tt, Spacer(1, 10)]
S += [box('In breve', ['Tasso è un programma gratuito che tiene il PC pulito, in ordine e pronto per giocare o per lavorare. Usa gli strumenti di Windows e, solo quando serve, strumenti ufficiali (per esempio il driver NVIDIA dal sito NVIDIA). Prima delle pulizie importanti crea un <b>punto di ripristino di Windows</b>. I tuoi file personali non li cancella mai senza chiedertelo: quello che scegli di togliere va nel <b>Cestino</b>. Quasi tutto quello che Tasso cambia in Windows si rimette com\'era con un pulsante.'], GREEN, GREEN_BG)]

# 1 Primi passi
S += chapter(1, 'Primi passi', 'per iniziare')
S += [P('<b>Cosa serve</b>', 'h2')]
S += bullets(['Un PC con <b>Windows 10 o Windows 11</b> a 64 bit.',
              '<b>Microsoft Edge WebView2</b>: è già dentro Windows 11 e quasi tutti i Windows 10. Se manca, un messaggio te lo dice e ti propone la pagina ufficiale di Microsoft per installarlo gratis.',
              'Un <b>account amministratore</b>: Tasso usa questi permessi per pulire e riparare. Sul computer dell\'ufficio chiedi prima all\'assistenza (IT).'])
S += [P('<b>Come si installa</b>', 'h2')]
S += steps(['Scarica <b>TassoSetup.exe</b> dal sito <b>sergiotassoni.github.io/tasso</b> (sezione Scarica) e aprilo.',
            'Windows chiede "Vuoi consentire a questa app di apportare modifiche?": controlla che come editore ci sia <b>Open Source Developer Sergio Tassoni</b> e rispondi <b>Sì</b>.',
            'Scegli la lingua, poi i programmi (Tasso Gaming, Tasso Ufficio, Tasso Zip, Tasso PDF), poi la cartella, e premi <b>Installa</b>.',
            'Alla fine puoi aprire Tasso subito. Dopo lo trovi nel menu Start (e sul Desktop, se hai scelto il collegamento).'])
S += [box('Se Windows o il browser mostrano un avviso', ['Tasso ha la <b>firma digitale</b> (la vedi in Proprietà &gt; Firme digitali). Controlla sempre che come editore ci sia <b>Open Source Developer Sergio Tassoni</b>. Se c\'è scritto <b>Editore sconosciuto</b>, non aprire il file e riscarica Tasso dal sito. Un browser può dire che il file è "scaricato di rado": parla di quante persone l\'hanno scaricato, non di virus.'], AMBER, AMBER_BG)]
S += [P('<b>La prima configurazione</b>', 'h2'),
      P('La prima volta Tasso chiede <b>Come userai questo PC?</b> Tocca una scheda (Tasso ti fa vedere subito come sarà) e premi <b>Continua</b>:')]
S += [table([['Modalità', 'Com\'è Tasso'],
             ['<b>Gaming</b>', 'Pulizia, riparazioni e strumenti di tutti i giorni, più giochi, Boost, FPS e ping, con temi scuri e colorati. Il PC resta com\'è: piano energetico e notifiche di Windows non cambiano. Il Boost mette il PC al massimo solo mentre giochi.'],
             ['<b>Ufficio</b>', 'Più semplice e tranquillo, con colori chiari: i 109 problemi del lavoro (Word, Outlook, Teams…), la Modalità riunione e niente giochi. La Pulizia programmata resta spenta: se vuoi, la accendi in Pulisci.']],
            [32 * mm, W - 2 * M - 32 * mm])]
S += [P('Cambi modalità quando vuoi con il pulsante <b>Gaming / Ufficio</b> in alto a sinistra, sotto il logo, o in <b>Impostazioni di Tasso</b>. Cambia solo cosa vedi, non il PC. Ogni modalità ricorda il suo tema e ha la sua isola.', 'small')]
S += [box('Una domanda sola: aprire Tasso senza la domanda di Windows?', ['Alla prima apertura Tasso ti chiede <b>una volta</b>: "Vuoi che Tasso si apra subito, senza la domanda di Windows ogni volta?". <b>Sì</b>: Tasso prepara un\'attività di Windows che lo apre da amministratore senza chiedere. <b>No</b>: Windows ti chiede il permesso a ogni apertura. Cambi idea quando vuoi in <b>Impostazioni di Tasso</b>, interruttore <b>Apri Tasso senza la domanda di Windows</b>. L\'installatore non lo decide da solo.'], VIOLET, VIOLET_BG)]
S += [P('<b>Il menu</b>', 'h2'),
      P('A sinistra c\'è il menu. Giochi e Prestazioni+ ci sono solo in Gaming; Prestazioni+ si vede solo con <b>Mostra tutte le funzioni</b> acceso (Impostazioni di Tasso, Aspetto).')]
S += [table([['Voce', 'Cosa trovi'],
             ['<b>Home</b>', 'Lo stato del PC e i pulsanti principali (capitolo 2).'],
             ['<b>Giochi</b> (solo Gaming)', 'Boost, I miei giochi, Giochi gratis, Giochi in offerta, Cronologia, Impostazioni giochi (capitolo 3).'],
             ['<b>Pulisci e ripara</b>', 'Ottimizza tutto, Pulisci, Salute e problemi, Risolvi un problema, Avvio del PC, Programmi, Internet, Hardware, Prestazioni+, File, Mappa del disco, Portachiavi (capitoli 4-8).'],
             ['<b>Impostazioni</b>', 'Impostazioni di Tasso, Tasso Island, Info e indice (capitoli 9-10).']],
            [38 * mm, W - 2 * M - 38 * mm])]
S += [P('In basso a sinistra c\'è il pulsante <b>Tasso è acceso</b>: serve a spegnere Tasso (capitolo 11). Con la X la finestra si nasconde nell\'icona vicino all\'orologio, se è acceso <b>Resta acceso vicino all\'orologio</b>; per chiudere davvero: clic destro sull\'icona, <b>Chiudi Tasso</b>.', 'p')]

# 2 Home
S += chapter(2, 'La Home', 'colpo d\'occhio')
S += [P('<b>In Gaming</b>', 'h2')]
S += bullets(['In alto il saluto e la <b>modalità del PC</b> in uso (per esempio MODALITÀ NORMALE).',
              '<b>BOOST</b>: un tasto prima di giocare (capitolo 3). Accanto c\'è <b>Pulisci</b>, che avvia la pulizia consigliata (la Media) dopo averti mostrato cosa farà.',
              '<b>Ottimizza tutto</b>: "Rendi il PC più veloce nei giochi" (capitolo 4).',
              'Quattro riquadri con numeri veri: <b>Salute del PC</b> (Vedi), <b>Da liberare</b> (Pulisci), <b>Spazio libero</b> (Cosa occupa) e <b>Programmi all\'avvio</b> (Scegli).',
              'Sotto, le scorciatoie per <b>Salute e problemi</b>, <b>Pulisci</b>, <b>Risolvi un problema</b> e <b>Giochi</b>.'])
S += [P('<b>In Ufficio</b>', 'h2')]
S += bullets(['<b>Stato del PC</b>: Tasso ti dice quanti file inutili ci sono e come stanno i dischi.',
              'Il grande pulsante rotondo <b>PULISCI</b> (CONSIGLIATA): avvia la pulizia Media, dopo averti mostrato cosa farà.',
              '<b>Modalità riunione</b>: un tasto prima della chiamata (capitolo 6).',
              '<b>Ottimizza tutto</b>: "Un PC più svelto per lavorare" (capitolo 4).',
              'Le scorciatoie per <b>Salute e problemi</b> e <b>Risolvi un problema</b>. Con <b>Mostra dettagli</b> vedi salute del PC e sensori.'])
S += [P('Se c\'è una versione nuova di Tasso compare un avviso con <b>Vai agli aggiornamenti</b>. Se Tasso è spento compare <b>Riaccendi Tasso</b>.', 'small')]

# 3 Boost e Giochi
S += chapter(3, 'Boost e Giochi', 'solo in Gaming')
S += [P('<b>Il Boost</b>', 'h2'),
      P('Premi <b>BOOST</b> (in Home, nella pagina Giochi o nel menu dell\'icona vicino all\'orologio). Tasso:')]
S += bullets(['mette la modalità <b>Gaming</b> (piano energetico al massimo, Modalità Gioco di Windows, notifiche in pausa);',
              'spegne la registrazione in sottofondo di Windows e accende le ottimizzazioni per i giochi in finestra;',
              'chiude con gentilezza i programmi di sincronizzazione e chat rimasti aperti <b>in sottofondo, senza finestra</b> (come OneDrive, Dropbox, Teams, Zoom). Non chiude mai Discord, OBS e i programmi per lo stream, Spotify, Steam e gli altri launcher, i browser e niente che abbia una finestra aperta. In <b>Cosa chiude il Boost</b> puoi segnare i programmi da lasciare sempre aperti;',
              'dà una priorità più bassa ai programmi noti in sottofondo (sincronizzazione, launcher, aggiornamenti) e toglie loro la memoria che non usano; mette in pausa la <b>Ricerca di Windows</b>. La priorità del gioco non la tocca: Windows la gestisce già bene.'])
S += [P('Appena acceso, nella carta del Boost vedi <b>cosa ha fatto davvero</b>, con le cifre vere (per esempio «Memoria liberata: 312 MB», «3 programmi in sottofondo rallentati», «Ricerca di Windows in pausa»). Se non c\'era niente da cambiare leggi «Boost attivo: il PC era già sistemato». Finché è acceso vedi da quanti minuti.')]
S += [P('<b>Test Boost</b>: con il gioco aperto fa quattro misure da 45 secondi, due senza e due con il Boost (in tutto circa 4 minuti), e ti dice in una frase com\'è andata: «Il Boost aiuta», «Nessuna differenza misurabile» oppure «Con questo gioco il Boost non aiuta: meglio giocare senza». I numeri veri sono in <b>Dettagli</b>.')]
S += [P('Con il Boost acceso, <b>dopo due minuti di gioco</b> Tasso misura gli FPS (FPS medi, cali e scatti) con Intel PresentMon, da fuori, senza entrare nel gioco. Il Boost <b>si spegne da solo dopo 30 minuti senza giochi aperti</b>; con <b>Rimetti com\'era</b> lo spegni subito: torna la modalità di prima e si riaprono i programmi chiusi. Con <b>Boost automatico</b> (Impostazioni di Tasso) parte da solo quando apri un gioco.')]
S += [box('Onestamente', ['Il Boost non promette FPS in più: su tanti PC il gioco va già al massimo. Aiuta soprattutto i PC con tanti programmi aperti. Non aggiunge potenza che il PC non ha: lo prepara e poi rimette tutto com\'era. Con <b>Test Boost</b> lo misuri nel tuo gioco.'], AMBER, AMBER_BG)]
S += [P('<b>La pagina Giochi</b>', 'h2')]
S += [table([['Scheda', 'Cosa c\'è'],
             ['<b>I miei giochi</b>', 'Tutti i giochi del PC (Steam, Epic, GOG, EA, Ubisoft, Battle.net, Xbox, Riot e quelli aggiunti a mano con <b>Aggiungi un gioco</b>). Le copertine dei giochi Steam arrivano da Steam; per gli altri solo con <b>Copertine dei giochi da internet</b> acceso.'],
             ['<b>Giochi gratis</b>', 'I giochi regalati adesso da Epic Games, Steam e GOG. Un clic apre la pagina del negozio.'],
             ['<b>Giochi in offerta</b>', 'Le offerte di adesso su Steam e GOG, con il prezzo del negozio.'],
             ['<b>Cronologia</b>', 'Le ultime scritte tradotte nei giochi. Restano solo sul tuo PC; puoi salvarle in un file.'],
             ['<b>Impostazioni giochi</b>', 'Traduzione per tutti i giochi, Tasti rapidi, Regolazioni una per una, Cosa chiude il Boost, Ottimizza prima di giocare, Pannellino in gioco, Autoclick.']],
            [38 * mm, W - 2 * M - 38 * mm])]
S += [P('<b>La pagina di un gioco</b>: tocca un gioco in I miei giochi. Trovi <b>GIOCA</b> (apre il gioco dal suo negozio), <b>PREPARA A PASSI</b> (traduzione, potenza e impostazioni consigliate, una cosa alla volta), <b>Potenza quando apri il gioco</b> (Normale, Potenza alta o Massima potenza, messa da sola quando apri quel gioco) e <b>Strumenti per questo gioco</b>. Per alcuni giochi (Unreal Engine) Tasso può regolare la grafica dentro il gioco: lo fa solo se lo chiedi, con una copia di sicurezza del file.')]
S += [P('<b>Traduzione dei giochi (Beta)</b>', 'h2'),
      P('Nel gioco premi <b>F7</b> e le scritte compaiono tradotte; premi di nuovo F7 per spegnere. Il traduttore resta spento finché non lo scegli: prima scarica il <b>Traduttore veloce</b> (circa 35 MB, una volta sola) in Impostazioni giochi. Tutto avviene sul PC. È in Beta: qualche frase può uscire strana o restare nella lingua originale. Lì scegli anche lingua del gioco e lingua che vuoi, dove mettere la traduzione e la grandezza del testo; ci sono anche la traduzione più precisa (IA), le voci tradotte e la chat tradotta, da scaricare a parte.')]
S += [P('<b>Gli altri strumenti</b>', 'h2')]
S += bullets(['<b>FPS</b>: li vedi nell\'isola e in Tasso mentre giochi. Tasso li legge da fuori, senza entrare nel gioco.',
              '<b>Pannellino in gioco</b>: una scritta piccola e trasparente in un angolo (CPU, scheda video, temperature, RAM, ora). <b>Ctrl+Maiusc+F12</b> lo mostra o lo nasconde. Si vede nei giochi in finestra o "schermo intero senza bordi".',
              '<b>Autoclick</b>: clicca da solo ogni tot millisecondi, secondi o minuti. Prima premi <b>Prepara l\'autoclick</b>, poi <b>Ctrl+F6</b> lo avvia e lo ferma, <b>Esc</b> lo ferma sempre; si ferma anche se cambia la finestra in primo piano.',
              '<b>Ottimizza prima di giocare</b>: <b>Cerca programmi pesanti</b>, scegli tu cosa chiudere, poi <b>Ottimizza e gioca</b>; a fine partita <b>Fine partita: rimetti tutto</b>.',
              '<b>Regolazioni una per una</b>: i comandi gaming, ognuno con cosa fa e se ci sono rischi. Spenti tornano com\'erano prima di Tasso.'])
S += [box('Autoclick e giochi online', ['Nei giochi online (anche server di Minecraft e giochi di Roblox) l\'autoclick spesso è vietato e può portare al ban. Usalo nei giochi per un giocatore o dove è permesso.'], AMBER, AMBER_BG)]

# 4 Ottimizza tutto
S += chapter(4, 'Ottimizza tutto', 'un pulsante solo')
S += steps(['<b>Prima misura</b>: Tasso misura il PC (in Gaming con una sua scena di prova, in Ufficio l\'accensione del PC) e fa il Voto al PC completo. Ci vogliono circa 1-2 minuti. Chiudi giochi e browser e salva il lavoro aperto: la misura viene più giusta.',
            'Tasso <b>sistema Windows</b> per giocare (Gaming) o per lavorare (Ufficio), solo con impostazioni sicure e reversibili. Te le mostra una per una, con quelle già a posto.',
            '<b>Prima e dopo</b>: rifà le stesse prove, così vedi la differenza vera, e ti dà il <b>biglietto</b> con il risultato, da copiare o salvare come immagine.'])
S += [P('Ogni modifica si rimette com\'era, una alla volta o tutte insieme. I programmi all\'avvio Tasso te li propone soltanto: decidi tu quali togliere. La scena di prova serve solo a confrontare prima e dopo: non sono gli FPS dei tuoi giochi.', 'p')]

# 5 Pulisci
S += chapter(5, 'Pulisci', 'le 5 pulizie')
S += [table([['Pulizia', 'Durata', 'Cosa fa'],
             ['<b>1 Classica</b>', 'circa 1 min', 'I tuoi file temporanei, il Cestino e le miniature.'],
             ['<b>2 Normale</b>', 'pochi minuti', 'Tutto la Classica, più i temporanei di Windows e dei browser.'],
             ['<b>3 Media</b> (consigliata)', 'qualche minuto in più', 'Prima un punto di ripristino, poi file di sistema inutili, cache delle app e dei launcher, resti dei driver.'],
             ['<b>4 Profonda</b>', 'circa 50 min', 'Driver, Windows Update, driver video vecchi, sicurezza, deframmentazione, dischi, antivirus.'],
             ['<b>5 Eccezionale</b>', 'circa 1 ora e mezza', 'Ripara Windows, stabilità (crash ed errori hardware), ogni programma, il disco e le periferiche.']],
            [36 * mm, 30 * mm, W - 2 * M - 66 * mm])]
S += [P('Ogni pulizia fa anche tutto quello delle pulizie prima. Dalla Media in su Tasso crea prima un <b>punto di ripristino di Windows</b>, se non ce n\'è già uno delle ultime 24 ore (non è una copia dei tuoi documenti). Password e cookie dei browser restano; dal Cestino toglie solo quello buttato da più di 7 giorni.', 'p')]
S += [P('<b>Prima di partire</b>', 'h2')]
S += bullets(['Tasso ti mostra i passaggi e quanto c\'è da liberare. Salva il lavoro e chiudi i browser: i programmi aperti vengono saltati.',
              '<b>Quando ha finito</b>: scegli <b>Lascia acceso il PC</b>, <b>Riavvia il PC</b> o <b>Spegni il PC</b>. Prima di riavviare o spegnere Tasso avvisa per 60 secondi. Con <b>Aggiorna anche Windows</b> gli aggiornamenti si fanno per ultimi.',
              'Durante la pulizia vedi la barra, lo spazio liberato, il tempo che manca e i dettagli. <b>Interrompi</b> ferma Tasso subito: il passaggio in corso resta a metà, puoi rifarlo quando vuoi.'])
S += [P('<b>Pulizia programmata</b>', 'h2'),
      P('Nella pagina Pulisci: scegli giorno, ora, livello e frequenza (ogni settimana o ogni 2 settimane). Se a quell\'ora il PC è spento, la fa appena lo riaccendi; Tasso si apre ridotto a icona e alla fine si richiude. A batteria i lavori più lunghi li rimanda. Aspetta che chiudi il gioco o la chiamata, al massimo 4 ore: poi la salta e la fa la volta dopo. Profonda ed Eccezionale aggiornano anche driver e Windows: se serve un riavvio, Tasso non lo fa da solo, te lo dice.')]
S += [box('Voto al PC', ['In circa 25 secondi misura processore, scheda video, memoria RAM, disco e quanto è leggero Windows. Ogni voto va da 1 a 100 (70 è un PC da gioco medio di oggi), poi il voto totale e la fascia: sotto 40 PC lento, 40-59 PC per tutti i giorni, 60-79 buon PC, 80-94 PC veloce, da 95 in su top. Con <b>Misura da solo prima e dopo ogni pulizia</b> vedi cosa è cambiato. Onestamente: una pulizia migliora soprattutto la leggerezza di Windows; la velocità dei componenti cambia poco.'], GREEN, GREEN_BG)]
S += [P('<b>Un passaggio alla volta</b>: le pulizie e le riparazioni una per una, da avviare quando vuoi (in Gaming con Mostra tutte le funzioni acceso).', 'small')]

# 6 Salute e problemi, Risolvi
S += chapter(6, 'Salute e problemi, Risolvi un problema', 'un clic sul problema')
S += [P('<b>Salute e problemi</b>: premi <b>Rileva i problemi</b>. In circa un minuto Tasso controlla il PC da cima a fondo e <b>non cambia niente</b>: ti mostra solo quello che ha trovato davvero, ognuno con <b>Risolvi</b> (o <b>Ignora</b>), e un pulsante per risolverli tutti insieme. Alcuni problemi si vedono solo quando succedono: per quelli c\'è Risolvi un problema.')]
S += [P('<b>Risolvi un problema</b>: un clic sul problema che hai e Tasso prova a sistemarlo da solo. In cima c\'è <b>una ricerca sola</b> per tutte le sezioni: scrivi il problema con parole tue (per esempio "audio", "lento", "mouse"). Prima di partire Tasso ti dice cosa farà. I pulsanti <b>Controlla</b> sono i casi che non si possono sistemare da soli: Tasso trova la causa e ti spiega cosa fare.')]

def _rows(lst):
    return [['<b>%s</b>' % _esc(n), _esc(d)] for n, d in lst]

S += [CondPageBreak(45 * mm)]
S += [P('<b>Sezione Windows</b> (per tutti)', 'h2')]
win = [SCH[i] for i in ['fix_audio', 'fix_net', 'fix_wu', 'repair', 'devices']] + [x[1:] for x in SCHEDE if x[1] == 'Il disco fa i capricci'] + [SCH[i] for i in ['fix_print', 'fix_store', 'fix_search', 'of_new_camlog']] + [x[1:] for x in SCHEDE if x[1] == 'Fai aiutare un amico']
S += tableS([['Problema', 'Cosa fa Tasso']] + _rows(win), [52 * mm, W - 2 * M - 52 * mm])
S += [P('"La stampante non stampa" c\'è in Ufficio; "Chi usa webcam e microfono" in Gaming (in Ufficio è nel gruppo Teams e riunioni). <b>Fai aiutare un amico</b> apre Assistenza rapida di Windows con una guida e gli avvisi contro le truffe: nessuno di Microsoft, di Tasso o della banca ti chiamerà mai per fartela aprire.', 'small')]
S += [CondPageBreak(45 * mm)]
S += [P('<b>Sezione Gaming</b> (solo in Gaming)', 'h2')]
gm = [(n, d) for i, n, d in SCHEDE if i.startswith('fix_game_') or i in ('of_new_call', 'fix_discord')]
S += tableS([['Problema', 'Cosa fa Tasso']] + _rows(gm), [52 * mm, W - 2 * M - 52 * mm])
S += [P('In Gaming c\'è anche la sezione <b>Problemi di tutti i giorni</b>: gli stessi gruppi dell\'Ufficio, ma solo i problemi che valgono per tutti (niente stampanti, Word, Outlook o Teams).', 'small')]
S += [CondPageBreak(45 * mm)]
S += [P('<b>Sezione Ufficio: i 109 problemi del lavoro</b>', 'h2'),
      P('Divisi in 10 gruppi, che si aprono con un tocco. Tasso non cancella mai documenti (al massimo li sposta in una cartella in Documenti), salva le impostazioni prima di cambiarle e non chiude Word, Excel o Outlook mentre ci lavori: ti chiede di salvare.')]
rows = [['Problema', 'Cosa fa Tasso']]
gruppi = []
for g, lst in UFFICIO:
    gruppi.append(len(rows))
    rows.append(['<b><font color="#2F6BE0">%s</font></b>' % _esc(g.upper()), ''])
    for i, n, d in lst:
        if i == 'of_new_meeting':
            n, d = RIUNIONE
        rows.append(['<b>%s</b>' % _esc(n), _esc(d)])
S += tableS(rows, [56 * mm, W - 2 * M - 56 * mm], insieme=gruppi)
S += [P('<b>Driver di tutto il PC</b>', 'h2'),
      P('In fondo a Risolvi un problema. <b>Controlla le periferiche</b> e <b>Cerca driver nuovi</b>: Tasso aggiorna quelli che può da Windows Update (driver certificati da Microsoft) e per il resto apre il sito ufficiale del produttore; per le schede NVIDIA può installare il driver del sito NVIDIA, solo quando lo chiedi e dopo aver controllato la firma di NVIDIA. Non usare mai i programmi che "aggiornano tutti i driver" o i siti di "driver gratis". Se una periferica non si avvia (<b>codice 10</b>), la guida passo passo spiega anche lo <b>spegnimento completo</b> (l\'avvio rapido di Windows non spegne del tutto): stacca la corrente per 30 secondi e riaccendi. Con <b>Spegni del tutto il PC</b> lo fa Tasso, sempre dopo la tua conferma e mai mentre sta lavorando o con il Boost acceso.')]

# 7 Altre pagine
S += chapter(7, 'Le altre pagine di Pulisci e ripara', 'conosci e sistema il PC')
S += tableS([['Pagina', 'Cosa fa'],
             ['<b>Avvio del PC</b>', '<b>Programmi all\'avvio</b>: un interruttore per ognuno; meno sono, prima il PC è pronto. Tasso ti avvisa se se ne aggiunge uno nuovo. <b>Modalità</b> del PC: Normale, Gaming, FPS competitivo, Film, Silenziosa (in Ufficio: Normale, Film e Silenziosa). Per giocare usa il Boost.'],
             ['<b>Programmi</b>', 'Disinstalla i programmi <b>per bene</b>: dopo, Tasso cerca le cartelle rimaste e te le fa buttare nel Cestino. <b>App preinstallate</b>: i giochini e le app pubblicitarie di Windows (<b>Rimuovi le selezionate</b>). <b>Aggiornamenti dei programmi</b> con winget: <b>Cerca aggiornamenti</b>, poi <b>Aggiorna i selezionati</b>. Se un programma non si aggiorna, sotto il nome Tasso dice perché e c\'è <b>Escludi dagli aggiornamenti</b>: gli esclusi vanno in fondo, rimetti la spunta per riaverli. Non disinstallare da qui giochi e launcher, né i programmi del lavoro.'],
             ['<b>Internet</b>', '<b>Test di velocità</b> (circa 30 secondi), <b>Ping ai server dei giochi</b> (circa 20 secondi), <b>La tua connessione</b> con qualche consiglio, <b>Wi-Fi salvati e password</b>: le password sono nascoste con i pallini e appaiono solo con <b>Mostra</b>.'],
             ['<b>Hardware</b>', 'Uso dei componenti dal vivo, l\'elenco dei componenti, i dischi, il <b>BIOS della scheda madre</b> (<b>Cerca la pagina ufficiale</b>: Tasso non aggiorna il BIOS da solo) e la scheda video, con il pannello NVIDIA o AMD. La temperatura del processore appare con HWiNFO, LibreHardwareMonitor o OpenHardwareMonitor aperto.'],
             ['<b>Prestazioni+</b> (solo Gaming)', 'Più potenza con controlli di sicurezza: Tasso guarda i componenti e ti consiglia cosa fare. Non cambia da solo frequenze o voltaggi: ti apre gli strumenti ufficiali e ti guida.'],
             ['<b>File</b>', '<b>Analizza i miei file</b>: file doppi, file grandi (da 100 MB, 300 MB o 1 GB), cartelle vuote e collegamenti rotti in Desktop, Documenti, Immagini, Video, Musica e Download (e nelle cartelle che aggiungi). Niente si cancella senza conferma, tutto va nel Cestino. Poi <b>Distruggi file</b>, <b>Recupera file cancellati</b> (strumento di Microsoft, per esperti) e <b>Cancella lo spazio libero</b> (può durare ore).'],
             ['<b>Mappa del disco</b>', 'Le cartelle che occupano più spazio, dalla più grande. Tasso guarda e basta: non cancella niente.']],
            [34 * mm, W - 2 * M - 34 * mm])
S += [box('Distruggi file, onestamente', ['Riscrive i file con dati a caso e li cancella, così sul disco non si recuperano più. Le copie in OneDrive, nei punti di ripristino o nella Cronologia file restano. Per vendere il PC la cosa più sicura è Impostazioni di Windows &gt; Sistema &gt; Ripristino &gt; Reimposta il PC &gt; Rimuovi tutto.'], AMBER, AMBER_BG)]

# 8 Portachiavi
S += chapter(8, 'Portachiavi', 'le tue password')
S += [P('Le tue password in un posto solo, chiuse con un PIN. Restano <b>solo su questo PC</b>, cifrate (AES-256) e protette anche dal tuo account Windows: niente cloud, niente internet.')]
S += bullets(['Scegli un <b>PIN da 6 numeri</b> (consigliato), <b>da 4</b>, <b>più lungo</b> (da 7 a 12, il più sicuro) o <b>Senza PIN</b>. Con il PIN si chiude da solo dopo 5 minuti che non lo usi.',
              '<b>Aggiungi</b>, <b>Genera password</b>, <b>Cambia PIN</b>, <b>Blocca</b>. Nome utente e password copiati si cancellano dagli appunti dopo 20 secondi e non finiscono nella cronologia degli appunti.',
              '<b>Rubata?</b> controlla se una password è finita in un furto di dati con il servizio Have I Been Pwned: al sito arriva solo un pezzetto dell\'impronta della password, mai la password.',
              '<b>Compila da solo</b>: una finestrella sotto i campi di accesso con i tuoi account di quel sito, o una scorciatoia da tastiera (spenta di base). Tasso controlla l\'indirizzo vero del sito e non compila mai dentro i giochi.'])
S += [box('Attenzione', ['Se reinstalli Windows, cambi PC o perdi il tuo account di Windows, queste password non si recuperano. Se scordi il PIN, nessuno può recuperarlo, nemmeno Tasso. Tieni una copia delle password importanti anche altrove.'], RED, RED_BG)]

# 9 Tasso Island
S += chapter(9, 'Tasso Island', 'l\'isola sul bordo dello schermo')
S += [P('Una piccola isola sul bordo dello schermo, sopra tutto, con numeri veri del PC e i pulsanti che usi di più, senza aprire Tasso. Arriva sempre con Tasso. Di base sta in alto al centro. Si apre <b>passandoci sopra con il mouse</b> o con <b>Ctrl+Alt+B</b> (il tasto si cambia). Gaming e Ufficio hanno ognuna la sua isola.')]
S += [P('<b>Isola chiusa</b>: 2 valori (in Gaming ping e temperatura della scheda video, in Ufficio ora e processore), al massimo 3, scelti tra FPS, Ping, Temp. GPU, Temp. CPU, Processore, Scheda video, Memoria, Spazio libero, Ora e giorno, Batteria. Il ping è quello verso internet (1.1.1.1), non quello del server del gioco.', 'p')]
S += [P('<b>Isola aperta</b>: fino a 9 pannelli, che scegli e metti in ordine tu, più fino a 6 pannelli tuoi.', 'p')]
S += [table([['', 'Pannelli di base'],
             ['<b>Gaming</b>', 'Salute, Boost, Pulizia, Ottimizza, Discord, WhatsApp, Audio, Giochi, Energia'],
             ['<b>Ufficio</b>', 'Sistema, Azioni, Ottimizza, Riunioni, Calendario, Appunti, WhatsApp, Audio, Energia'],
             ['<b>Da aggiungere</b>', 'Musica, Cattura, Altro e, a seconda della modalità, Riunioni, Calendario, Appunti, Diretta e OBS, Discord']],
            [34 * mm, W - 2 * M - 34 * mm])]
S += [box('Spento finché non lo accendi tu', ['<b>Notifiche delle app nell\'isola</b> (WhatsApp, Telegram, Discord…: Tasso le legge dalle notifiche di Windows, non risponde e non le manda a nessuno), <b>Mostra il testo dei messaggi</b>, <b>Giochi gratis e offerte</b>, sconti della lista desideri di Steam, il prossimo appuntamento di Outlook, <b>Tieni i testi copiati</b> e il mirino. Con "Non disturbare" di Windows, in presentazione o con OBS acceso, i messaggi non allargano l\'isola.'], VIOLET, VIOLET_BG)]
S += [P('<b>La pagina Tasso Island</b> (menu Impostazioni): <b>Mostra Tasso Island</b> o <b>Nascondi</b>, quale isola sistemare, dove sta, grandezza, schermo, colore e trasparenza, le tue app (programmi, cartelle, siti), il livello del <b>Tasto Pulisci</b> (Profonda ed Eccezionale chiedono un secondo tocco), il <b>Tasto Foto</b> e le funzioni in più, ognuna con il suo interruttore.')]
S += [P('Non la vuoi? Nascondila dal menu dell\'icona vicino all\'orologio o dalla pagina Tasso Island. La riapri con Ctrl+Alt+B o dallo stesso menu.', 'p')]

# 10 Impostazioni
S += chapter(10, 'Impostazioni di Tasso', 'su misura')
S += tableS([['Impostazione', 'Cosa fa'],
             ['<b>Aggiornamenti di Tasso</b>', '<b>Controlla aggiornamenti</b> e <b>Aggiorna ora</b>. Con <b>Aggiorna Tasso da solo</b> (acceso di base) Tasso scarica la versione nuova, controlla che sia firmata e si riapre; prima ti avvisa e puoi dire "Non ora". Non lo fa mentre giochi o durante una pulizia. Con l\'installatore si aggiornano insieme anche Tasso Zip e Tasso PDF.'],
             ['<b>Il tuo nome</b>', 'Tasso, Tasso Zip e Tasso PDF ti salutano con questo nome. Resta solo sul PC.'],
             ['<b>Lingua</b>', 'Italiano, English, Español, Français, Deutsch. Cambia subito.'],
             ['<b>Scrivici</b>', 'Un\'idea, un problema o un commento, con fino a 2 foto. C\'è anche in Info e indice.'],
             ['<b>Aspetto</b>', 'I temi: tocca una scheda e Tasso cambia colore subito. Gaming e Ufficio ricordano ognuna il suo tema. Se vuoi, <b>Metti quello del tema</b> come sfondo del desktop; <b>Rimetti il mio</b> torna al tuo. Qui ci sono anche <b>Mostra tutte le funzioni</b> e <b>Copertine dei giochi da internet</b> (spento).'],
             ['<b>Avvisi</b>', 'Scegli di cosa vuoi che Tasso ti avvisi; spegni quello che non ti interessa.'],
             ['<b>Backup e collegamenti</b>', '<b>Backup foto e documenti</b> copia (non sposta) Foto, Documenti, Desktop, Video e Musica dove scegli tu. <b>Collegamento sul Desktop</b>.'],
             ['<b>Temperature del processore</b>', '<b>Avvia HWiNFO da solo per le temperature</b> (acceso di base, anche per chi aggiorna): se la temperatura non arriva, Tasso apre da solo l\'HWiNFO che hai già, solo con la firma giusta. Windows può chiederti il permesso finché non usi <b>Sistema HWiNFO</b>: questo pulsante copia HWiNFO in una cartella protetta di Tasso (Programmi\\Tasso\\strumenti\\HWiNFO) e da lì lo apre sempre senza richieste. Il tuo HWiNFO resta dov\'è. Se scarichi un HWiNFO più nuovo, Tasso aggiorna la copia da solo, oppure compare <b>Aggiorna la copia di HWiNFO</b>. Se chiudi tu HWiNFO, per 12 ore non lo riapre. <b>Come avere le temperature</b> apre la pagina ufficiale di HWiNFO.'],
             ['<b>Interruttori</b>', '<b>Tasso acceso</b>, <b>Avvia con Windows</b>, <b>Apri Tasso senza la domanda di Windows</b>, <b>Resta acceso vicino all\'orologio</b>, <b>Boost automatico</b> (in Gaming), <b>Avvisi intelligenti</b> (piccoli avvisi in basso a destra, per esempio disco quasi pieno; mentre giochi con il Boost solo temperatura e salute dei dischi).'],
             ['<b>Stato del PC su Discord</b>', 'Spento di base. Tasso manda in un tuo canale Discord il report del PC ogni tot ore e dopo ogni pulizia. Serve l\'indirizzo (webhook) del canale: la guida è dentro Tasso. Da Discord si può solo leggere, non comandare il PC.'],
             ['<b>Aiuta a migliorare Tasso</b>', 'Numeri anonimi, spenti finché non dici sì. Niente nome, niente file.'],
             ['<b>Modalità di Tasso</b>', 'Gaming o Ufficio, come il pulsante in alto a sinistra.'],
             ['<b>Sospensione ed energia</b>', 'Dopo quanto si spegne lo schermo e il PC va a riposo: sono le impostazioni vere di Windows.'],
             ['<b>Torna indietro</b>', 'Tutto quello che Tasso ha cambiato, una cosa per riga, con <b>Rimetti</b>. Poi <b>Rimetti tutto com\'era prima di Tasso</b>, <b>Punto di ripristino di Windows</b>, <b>Apri il Cestino</b>, <b>Backup del registro</b> (capitolo 11).'],
             ['<b>In fondo</b>', '<b>Apri la cartella dei registri</b>, <b>Chiudi Tasso</b>, <b>Togli Tasso dal PC</b>.']],
            [42 * mm, W - 2 * M - 42 * mm])
S += [P('<b>Info e indice</b> (menu Impostazioni): tutto quello che Tasso sa fare, le novità, Scrivici, le licenze dei componenti e cosa Tasso non fa, apposta.', 'small')]

# 11 Spegnere
S += chapter(11, 'Spegnere Tasso e rimettere com\'era', 'tu decidi')
S += [P('In basso a sinistra c\'è il pulsante <b>Tasso è acceso</b>. Cliccalo per spegnerlo: da spento Tasso <b>non parte con Windows, non fa pulizie automatiche e non manda avvisi</b>. Tasso chiede cosa fare con le impostazioni di Windows che ha cambiato:')]
S += [table([['Scelta', 'Cosa succede'],
             ['<b>Spegni e rimetti com\'era prima</b>', 'Le impostazioni di Windows cambiate da Tasso tornano come erano prima di lui.'],
             ['<b>Spegni e lascia tutto così</b>', 'Tasso si spegne, le impostazioni restano come sono adesso.'],
             ['<b>Annulla</b>', 'Tasso resta acceso e non cambia niente.']],
            [56 * mm, W - 2 * M - 56 * mm])]
S += [box('Cosa torna com\'era e cosa no', ['<b>Torna com\'era:</b> piano energetico e limite del processore, spegnimento dello schermo e sospensione, notifiche, mouse, Modalità Gioco, impostazioni di privacy, programmi all\'avvio che hai acceso o spento da Tasso, le modifiche di Ottimizza tutto, il risparmio energetico delle porte USB e, in Gaming, i comandi gaming e le regolazioni dei giochi.',
                                            '<b>Non si può rimettere:</b> i file cancellati, i programmi disinstallati e gli aggiornamenti installati. Per programmi, driver e aggiornamenti c\'è il punto di ripristino di Windows.'], VIOLET, VIOLET_BG)]
S += [P('Spegnere o riavviare il PC non rimette niente: le modifiche restano finché non premi tu <b>Rimetti</b> (Impostazioni di Tasso, Torna indietro). Per riaccendere Tasso ricliccare il pulsante, o <b>Riaccendi Tasso</b> nella Home.', 'p')]
S += [P('<b>Tornare indietro con il punto di ripristino di Windows</b>', 'h2')]
S += steps(['Premi il tasto <b>Windows</b>, scrivi <b>Crea un punto di ripristino</b> e aprilo.',
            'Clicca <b>Ripristino configurazione di sistema</b> e poi <b>Avanti</b>.',
            'Scegli il punto <b>"Tasso - prima della manutenzione"</b> e conferma. Il PC si riavvia com\'era in quel momento; i tuoi documenti non vengono toccati.'])
S += [P('<b>Togliere Tasso</b>', 'h2'),
      P('In Impostazioni di Tasso premi <b>Togli Tasso dal PC</b>. Tasso toglie la partenza con Windows e le pulizie automatiche, le traduzioni messe nei giochi (solo i file aggiunti da lui), le sue cartelle e il collegamento sul Desktop; se lasci la spunta rimette anche le impostazioni di Windows com\'erano. Il Portachiavi si cancella: prima copia le password che ti servono. I punti di ripristino e i backup del registro restano, in Documenti &gt; Tasso - copie di sicurezza. Tasso Zip e Tasso PDF restano sul PC. Poi si apre il disinstallatore di Tasso.')]
S += [box('Cosa Tasso non fa, apposta', ['<b>Pulizia del registro</b>, <b>"libera RAM" continuo</b>, <b>acceleratori di internet</b> miracolosi, <b>driver da siti sconosciuti</b>, <b>overclock</b> e <b>aggiornamento automatico del BIOS</b>: o non servono davvero o sono troppo rischiosi da fare in automatico.'], RED, RED_BG)]

# 12 FAQ
S += chapter(12, 'Domande frequenti', 'dubbi veloci')
faq = [
    ('L\'antivirus, Windows o il browser mostrano un avviso: cosa faccio?', 'Controlla che come editore ci sia <b>Open Source Developer Sergio Tassoni</b>. Se c\'è scritto Editore sconosciuto, non aprirlo e riscarica Tasso dal sito. "Scaricato di rado" vuol dire solo che pochi l\'hanno scaricato finora. Se un antivirus lo mette in quarantena, puoi segnalarlo come falso allarme al produttore dell\'antivirus; per Microsoft Defender si fa da microsoft.com/wdsi/filesubmission.'),
    ('Come lo metto su un altro PC?', 'Scarica <b>TassoSetup.exe</b> dal sito <b>sergiotassoni.github.io/tasso</b> e installalo. Le password del Portachiavi non si spostano: restano sul PC dove le hai salvate.'),
    ('Rallenta il PC mentre gioco?', 'Pochissimo. Mentre giochi Tasso legge solo i numeri che mostra e non fa pulizie né aggiornamenti. Con il Boost arrivano solo gli avvisi di temperatura e salute dei dischi.'),
    ('Se spengo il PC le impostazioni tornano come prima?', 'No. Restano come le ha messe Tasso. Tornano com\'erano solo se lo chiedi tu da <b>Impostazioni di Tasso &gt; Torna indietro</b> o spegnendo Tasso con "Spegni e rimetti com\'era prima".'),
    ('Come si aggiorna Tasso?', 'Da solo, se è acceso <b>Aggiorna Tasso da solo</b> (prima ti avvisa). Oppure in <b>Impostazioni di Tasso &gt; Aggiornamenti di Tasso</b>: <b>Controlla aggiornamenti</b> e <b>Aggiorna ora</b>. Tasso controlla l\'impronta e la firma del file prima di usarlo. Le impostazioni restano.'),
    ('Dove salva le sue cose?', 'Nella cartella <b>%LOCALAPPDATA%\\Tasso</b>: impostazioni, registri di ogni pulizia e Portachiavi cifrato. Il programma e i suoi strumenti (per esempio PresentMon) stanno in <b>Programmi\\Tasso</b>; le copie del registro fatte prima delle modifiche nelle cartelle <b>backup-registro</b> e <b>backup</b> dentro %LOCALAPPDATA%\\Tasso. Per tornare indietro usa Impostazioni &gt; Torna indietro.'),
    ('Una pulizia ci mette tanto: è normale?', 'Sì per Profonda ed Eccezionale: aggiornamenti di Windows, riparazione e deframmentazione possono richiedere tempo. Se un passaggio si blocca troppo a lungo, Tasso lo salta e va avanti.'),
    ('Si apre una finestra bianca o un messaggio su WebView2.', 'Manca un componente gratuito di Microsoft: accetta di aprire la pagina ufficiale, installalo, poi riapri Tasso.'),
    ('Posso usare il PC dal telefono?', 'Sì, con <b>Tasso Telecomando</b> (novità della 3.3.2). Lo trovi nel menu a sinistra, in <b>Impostazioni &gt; Telecomando</b>: è spento finché non lo accendi tu e funziona solo con Tasso aperto con i permessi di amministratore. Acceso, Tasso mostra un codice QR: lo inquadri con la fotocamera del telefono (sulla stessa rete Wi-Fi) e vedi lo schermo del PC dal vivo, che tocchi con le dita; ci sono anche mouse, tastiera, telecomando per Netflix e YouTube e i pulsanti di Tasso. Ogni telefono ha la sua chiave: <b>Stacca</b> lo butta fuori subito e cambia il QR (rientra solo inquadrando il QR nuovo o scrivendo il codice a 6 cifre), <b>Scollega tutti</b> butta fuori tutti e cambia il QR. Al massimo 8 dispositivi. Se il PC ha più schermi, in alto sul telefono scegli quale vedere e usare. Non mostrare il QR in diretta o in foto: è come una chiave.'),
    ('HWiNFO si apre da solo e Windows chiede il permesso: è normale?', 'Sì. Se la temperatura del processore non arriva, Tasso apre da solo l\'HWiNFO che hai già (solo con la firma giusta del suo autore) e HWiNFO chiede i permessi di amministratore. Per non vedere più la richiesta usa <b>Sistema HWiNFO</b> in <b>Impostazioni &gt; Temperature del processore</b>. Se non lo vuoi, spegni lì <b>Avvia HWiNFO da solo per le temperature</b>.'),
    ('Ho un problema o un\'idea: a chi lo dico?', 'Usa <b>Scrivici</b> dentro Tasso o scrivi a <b>tasso.services@proton.me</b>.'),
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
