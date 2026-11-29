# I 6 temi di Tasso Cattura: unica sorgente per anteprime (temi.css) e programma (temi.json). Controlla il contrasto >= 4.5:1.
import json, sys
T = [
 ('tasso',  'Tasso',   dict(bg='#050506',side='#050506',panel='#0B0C0F',panel2='#14161B',line='#2A2D36',text='#F4F5F7',muted='#9499A6',soft='#C9CCD3',acc='#F4F5F7',onacc='#050506',brand='#B99BFF',ok='#2FF3A6',info='#4DA3FF',warn='#FFB020',rec='#FF4D6D')),
 ('viola',  'Viola',   dict(bg='#0E0820',side='#120A2A',panel='#170E33',panel2='#21154A',line='#3A2A66',text='#F3EEFF',muted='#AFA2D6',soft='#D6CCF2',acc='#B99BFF',onacc='#12062B',brand='#C9AEFF',ok='#5EEAB0',info='#7CC0FF',warn='#FFC34D',rec='#FF5C7A')),
 ('nero',   'Nero',    dict(bg='#000000',side='#000000',panel='#0A0A0A',panel2='#151515',line='#2B2B2B',text='#FFFFFF',muted='#A3A3A3',soft='#D4D4D4',acc='#A97BFF',onacc='#0B0418',brand='#B99BFF',ok='#2FF3A6',info='#4DA3FF',warn='#FFB020',rec='#FF4D6D')),
 ('azzurro','Azzurro', dict(bg='#E7EFF9',side='#F2F7FD',panel='#F2F7FD',panel2='#FFFFFF',line='#C9D7EA',text='#1E293B',muted='#4F5F77',soft='#334155',acc='#5B3CC4',onacc='#FFFFFF',brand='#5B3CC4',ok='#0A7953',info='#2158C4',warn='#8A5200',rec='#B8233F')),
 ('bianco', 'Bianco',  dict(bg='#FFFFFF',side='#F6F6F8',panel='#FFFFFF',panel2='#F4F4F7',line='#DCDCE3',text='#111114',muted='#5A5C6A',soft='#2E3038',acc='#6232D6',onacc='#FFFFFF',brand='#6232D6',ok='#0A7350',info='#1F5BC6',warn='#8A5200',rec='#C0233F')),
 ('grigio', 'Grigio',  dict(bg='#26282D',side='#212327',panel='#2F3238',panel2='#383B42',line='#4A4E57',text='#F2F3F5',muted='#BFC3CB',soft='#DADCE1',acc='#C9B0FF',onacc='#1A0E33',brand='#D2BCFF',ok='#6EE7B7',info='#93C5FD',warn='#FCD34D',rec='#FF8FA0')),
]
def lum(h):
    h=h.lstrip('#'); c=[int(h[i:i+2],16)/255 for i in (0,2,4)]
    c=[x/12.92 if x<=0.03928 else ((x+0.055)/1.055)**2.4 for x in c]
    return 0.2126*c[0]+0.7152*c[1]+0.0722*c[2]
def cr(a,b):
    la,lb=sorted((lum(a),lum(b)),reverse=True); return (la+0.05)/(lb+0.05)
male=0
for id,nome,v in T:
    prove=[]
    for fg in ('text','muted','soft','acc','brand','ok','info','warn','rec'):
        for bgk in ('bg','side','panel','panel2'):
            prove.append((fg,bgk,cr(v[fg],v[bgk])))
    prove.append(('onacc','acc',cr(v['onacc'],v['acc'])))
    peggio=min(prove,key=lambda x:x[2])
    for fg,bgk,r in prove:
        if r<4.5: print(f'  {id}: {fg} su {bgk} = {r:.2f}  NON BASTA'); male+=1
    print(f'{id:8} minimo {peggio[2]:.2f} ({peggio[0]} su {peggio[1]})')
if len(sys.argv)>1:
    css=''
    for id,nome,v in T:
        css+=f'body.t-{id}{{'+';'.join(f'--{k}:{x}' for k,x in v.items())+'}\n'
    open(sys.argv[1],'w').write(css)
    if len(sys.argv)>2:
        json.dump([dict(id=id,nome=nome,colori=v) for id,nome,v in T],open(sys.argv[2],'w'),indent=1)
sys.exit(1 if male else 0)
