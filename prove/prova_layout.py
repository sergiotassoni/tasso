# Prova del layout: larghezze, 6 temi, 7 lingue, pagine principali. Cerca testi tagliati, pezzi
# fuori dalla finestra, barra orizzontale e contrasto sotto 4,5:1.
# uso: python3 prove/prova_layout.py pagina_finta.html [cartella-foto]
import asyncio, sys, os
from playwright.async_api import async_playwright
sys.path.insert(0, os.path.dirname(__file__))
from foto_pagina import CONTRASTO
CONTROLLO = r"""()=>{
 const out=[]; const m=document.querySelector('main'); const mr=m.getBoundingClientRect();
 if (m.scrollWidth>m.clientWidth+1) out.push('barra orizzontale in main: '+m.scrollWidth+'>'+m.clientWidth);
 if (document.documentElement.scrollWidth>innerWidth+1) out.push('pagina più larga della finestra');
 const pag=document.querySelector('.pag.on');
 pag.querySelectorAll('*').forEach(e=>{
  const cs=getComputedStyle(e); if(cs.display==='none'||cs.visibility==='hidden'||e.offsetParent===null) return;
  const r=e.getBoundingClientRect(); if(!r.width) return;
  if(r.right>mr.right-parseFloat(getComputedStyle(m).paddingRight)+2 || r.left<mr.left-1) out.push('fuori: '+(e.id||e.className||e.tagName)+' '+Math.round(r.right)+'>'+Math.round(mr.right));
  const t=[...e.childNodes].some(n=>n.nodeType===3&&n.textContent.trim());
  if(t && (e.scrollWidth>e.clientWidth+1) && e.clientWidth>0 && cs.overflow!=='visible'&&cs.textOverflow!=='ellipsis') out.push('tagliato: '+e.textContent.trim().slice(0,30));
  if(t && /^(BUTTON|SPAN|B)$/.test(e.tagName) && e.scrollWidth>e.clientWidth+1 && cs.display!=='inline' && cs.textOverflow!=='ellipsis') out.push('esce dal pulsante: '+e.textContent.trim().slice(0,30));
 });
 return [...new Set(out)];
}"""
async def main():
    src = os.path.abspath(sys.argv[1]); fotodir = sys.argv[2] if len(sys.argv) > 2 else None
    larghezze = [1600, 1280, 1160, 1000, 800]
    temi = ['tasso','viola','nero','azzurro','bianco','grigio']
    lingue = ['it','en','es','fr','de','pt','pl']
    pagine = ['cattura','galleria','imp','taglio']
    errori = 0; prove = 0
    async with async_playwright() as p:
        b = await p.chromium.launch(executable_path='/usr/bin/google-chrome', args=['--no-sandbox'])
        pg = await b.new_page(viewport={'width':1600,'height':900})
        for l in lingue:
            for t in temi:
                for clip in ('1','0'):
                    if clip == '0' and t not in ('tasso','bianco'): continue
                    await pg.goto(f'file://{src}?tema={t}&l={l}&clip={clip}'); await pg.wait_for_timeout(250)
                    for w in larghezze:
                        await pg.set_viewport_size({'width':w,'height':800}); await pg.wait_for_timeout(60)
                        for pag in pagine:
                            if pag == 'taglio':
                                await pg.evaluate("vai('galleria')"); await pg.wait_for_timeout(80)
                                await pg.evaluate("apriTaglio(G[0])")
                            else:
                                await pg.evaluate(f"vai('{pag}')")
                            await pg.wait_for_timeout(80)
                            r = await pg.evaluate(CONTROLLO); prove += 1
                            if t in ('tasso','bianco','azzurro') and w in (1160, 800):
                                r += ['contrasto '+x for x in await pg.evaluate(CONTRASTO)]
                            if r:
                                errori += 1
                                print(f'{l} {t} clip={clip} {w}px {pag}:', r[:6])
                            if fotodir and t == 'tasso' and l in ('it','de') and clip == '1':
                                await pg.screenshot(path=f'{fotodir}/{l}-{w}-{pag}.png')
        await b.close()
    print(f'{prove} prove, {errori} con problemi')
    sys.exit(1 if errori else 0)
asyncio.run(main())
