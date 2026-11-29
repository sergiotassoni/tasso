# Crea una copia della pagina vera (ui/index.html) con il programma simulato, per provarla in un browser.
# uso: python3 prove/pagina_finta.py uscita.html
import json, base64, sys, os
R = os.path.join(os.path.dirname(os.path.abspath(__file__)), '..') + '/'
p = open(R+'ui/index.html').read().replace('/*CARATTERI*/', open(R+'ui/caratteri.css').read()).replace('/*STILE*/', open(R+'ui/stile.css').read())
testi = json.load(open(R+'testi/testi.json')); temi = json.load(open(R+'temi/temi.json'))
logo = 'data:image/png;base64,' + base64.b64encode(open(R+'assets/logo-64.png', 'rb').read()).decode()
mock = '''<script>
const TESTI=%s, TEMI=%s, LOGO=%s;
const q=new URLSearchParams(location.search);
let IMP={clip:q.get('clip')!=='0',tema:q.get('tema')||'tasso',durata:30,qualita:'alta',suonoPC:true,microfono:false,suonoOK:true,puliziaGiorni:30,riquadro:true,chiusura:''};
const V=[0,1,2,3,4,5].map(i=>({percorso:'C:\\\\V\\\\'+i+'.mp4',nome:'Un gioco con un nome lungo 2026-11-29 21-4'+i+'-05.mp4',tipo:i%%2?'foto':'clip',dim:45e6,ora:Date.now()/1000-600*i,dur:i%%2?0:30.2,gioco:'Un gioco con un nome lungo',pref:i==0}));
const DEST=[{id:'a',nome:'Server amici · #clip-della-settimana',usata:3,ultima:'2026-11-28',canale:'…5678'},{id:'b',nome:'Il mio canale',usata:14,ultima:'0001'}];
const ST=()=>IMP.clip?{clip:true,cattura:true,acceso:true,hardware:true,larg:2560,alt:1440,fps:60,coperto:22}:{clip:false,cattura:false};
Object.assign(window,{
goAvvio:async()=>({lingua:q.get('l')||'it',lingue:['it','en','es','fr','de','pt','pl'],testi:TESTI,versione:'1.0.2',imp:IMP,temi:TEMI,durate:[15,30,45,60,120,300],memoria:{15:23e6,30:45e6,45:68e6,60:90e6,120:180e6,300:450e6},cartella:'C:\\\\Utenti\\\\Nome Utente Lungo\\\\Video\\\\Tasso Cattura',dest:DEST,stato:ST(),tastiOccupati:[],logo:LOGO}),
goStato:async()=>ST(),goClipRetro:async on=>{IMP.clip=on},goInfo:async()=>({dur:30.2}),
goGalleria:async()=>({voci:V,disco:{nome:'C:',tot:1e12,libero:4e11}}),goMiniatura:async()=>'',goImp:async n=>n,goDestinazioni:async()=>DEST});
</script>''' % (json.dumps(testi), json.dumps(temi), json.dumps(logo))
open(sys.argv[1], 'w').write(p.replace("<script>\n'use strict'", mock + "<script>\n'use strict'", 1))
