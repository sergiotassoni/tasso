#!/usr/bin/env python3
# Controlla tutti i numeri di versione dell'ecosistema (E8 appendice A, P6).
# Uso: python3 -I controlla_versioni.py /percorso/radice [TASSO ZIP PDF]
#   es. python3 -I controlla_versioni.py . 3.3.3 1.3.6 1.1.6  -> esce con errore se un punto è diverso.
# VERSION non è nella copia di lavoro (P5: si prende da main e si cambia per ultimo alla pubblicazione).
import re,struct,sys,os
R=sys.argv[1] if len(sys.argv)>1 else '.'
ATT=sys.argv[2:5] if len(sys.argv)>=5 else None
T=os.path.join(R,'codice'); E=os.path.join(R,'ecosistema-3.3.2')
def rd(p,b=False): return open(p,'rb').read() if b else open(p,encoding='utf-8',errors='replace').read()
def syso(p):
    b=rd(p,True); i=b.find(b'\xbd\x04\xef\xfe'); ms,ls=struct.unpack('<II',b[i+8:i+16])
    return '%d.%d.%d.%d'%(ms>>16,ms&0xffff,ls>>16,ls&0xffff)
def g(p,rx):
    m=re.search(rx,rd(p)); return m.group(1) if m else 'NON TROVATO'
def find(sub): return next(os.path.join(E,d) for d in os.listdir(E) if d.startswith(sub))
Z=find('TassoZip'); P=find('TassoPDF'); S=find('Installatore')
rows=[('Tasso main.go appVersion',g(f'{T}/main.go',r'const appVersion = "([^"]+)"')),
 ('Tasso .syso',syso(f'{T}/rsrc_windows_amd64.syso')),
 ('Tasso tasso.manifest',g(f'{T}/tasso.manifest',r'name="SergioTassoni.Tasso" version="([^"]+)"')),
 *[(f'Tasso dist/{f}',g(f'{T}/dist/{f}',r'^﻿?TASSO ([0-9.]+)')) for f in ('LEGGIMI.txt','README.txt','INDICE.txt','INDEX.txt')],
 ('Tasso make_manual.py',g(f'{T}/manuale/make_manual.py',r"'Versione ([0-9.]+)")),
 ('Tasso make_manual_en.py',g(f'{T}/manuale/make_manual_en.py',r"'Version ([0-9.]+)")),
 ('Tasso index.html scheda Novità',g(f'{T}/ui/index.html',r'<h3>Novità della ([0-9.]+)</h3>')),
 ('Tasso en.json Novità Zip/PDF',g(f'{T}/i18n/en.json',r'"Tasso Zip ([0-9.]+ e Tasso PDF [0-9.]+)"')),
 ('Setup .syso',syso(f'{S}/risorse/setup/rsrc_windows_amd64.syso')),
 ('Disinstalla .syso',syso(f'{S}/risorse/disinstalla/rsrc_windows_amd64.syso')),
 ('Setup LEGGIMI Zip',g(f'{S}/LEGGIMI.txt',r'Tasso Zip ([0-9.]+)')),('Setup LEGGIMI PDF',g(f'{S}/LEGGIMI.txt',r'Tasso PDF ([0-9.]+)')),
 ('Zip Versione',g(f'{Z}/main_windows.go',r'const Versione = "([^"]+)"')),('Zip .syso',syso(f'{Z}/rsrc_windows_amd64.syso')),
 ('Zip manifest',g(f'{Z}/tassozip.manifest',r'version="([0-9.]+)"[^>]*SergioTassoni.TassoZip')),('Zip LEGGIMI',g(f'{Z}/LEGGIMI.txt',r'^TASSO ZIP ([0-9.]+)')),
 ('PDF versione',g(f'{P}/app.go',r'const versione = "([^"]+)"')),('PDF .syso',syso(f'{P}/rsrc_windows_amd64.syso')),
 ('PDF manifest',g(f'{P}/risorse/TassoPDF.manifest',r'version="([0-9.]+)"[^>]*SergioTassoni.TassoPDF')),('PDF LEGGIMI',g(f'{P}/LEGGIMI.txt',r'^TASSO PDF ([0-9.]+)')),
 ('VERSION (radice, per ultimo)',rd(f'{R}/VERSION').strip() if os.path.exists(f'{R}/VERSION') else 'assente (si prende da main, P5)')]
male=0
for n,v in rows:
    nota=''
    if ATT and not n.startswith('VERSION'):
        t,z,p=ATT
        if n.startswith('Tasso en.json'): att='%s e Tasso PDF %s'%(z,p)
        elif n.startswith(('Tasso','Setup .syso','Disinstalla')): att=t
        elif n.startswith(('Zip','Setup LEGGIMI Zip')): att=z
        else: att=p
        if v not in (att, att+'.0'): nota='   <-- atteso %s'%att; male+=1
    print('%-34s %s%s'%(n,v,nota))
if ATT:
    print('TUTTO GIUSTO' if male==0 else 'DIVERSI: %d'%male)
    sys.exit(1 if male else 0)
