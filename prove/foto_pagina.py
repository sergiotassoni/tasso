import asyncio, sys
from playwright.async_api import async_playwright
# uso: shot.py pagina.html out.png [larghezza altezza]   (pagina può avere ?tema=...)
CONTRASTO = r"""()=>{
 function rgb(s){const m=s.match(/rgba?\(([^)]+)\)/);if(m){const p=m[1].split(/[ ,\/]+/).filter(Boolean).map(Number);return [p[0],p[1],p[2],p.length>3?p[3]:1]}
  const c=s.match(/color\(srgb ([^)]+)\)/);if(c){const p=c[1].split(/[ \/]+/).filter(Boolean).map(Number);return [p[0]*255,p[1]*255,p[2]*255,p.length>3?p[3]:1]}return null}
 function L(c){const f=x=>{x/=255;return x<=.03928?x/12.92:Math.pow((x+.055)/1.055,2.4)};return .2126*f(c[0])+.7152*f(c[1])+.0722*f(c[2])}
 function sotto(e){let stack=[];while(e){const cs=getComputedStyle(e);if(cs.backgroundImage!=='none'&&!cs.backgroundImage.startsWith('url'))return null;const c=rgb(cs.backgroundColor);if(c&&c[3]>0){stack.push(c);if(c[3]>=.99)break}e=e.parentElement}
  let r=[255,255,255];for(let i=stack.length-1;i>=0;i--){const c=stack[i];r=[c[0]*c[3]+r[0]*(1-c[3]),c[1]*c[3]+r[1]*(1-c[3]),c[2]*c[3]+r[2]*(1-c[3])]}return r}
 const out=[];document.querySelectorAll('body *').forEach(e=>{if(e.closest('.scena,.nocheck'))return;const t=[...e.childNodes].filter(n=>n.nodeType===3&&n.textContent.trim()).map(n=>n.textContent.trim()).join(' ');if(!t)return;
  const cs=getComputedStyle(e);if(cs.visibility==='hidden'||cs.display==='none')return;const fg=rgb(cs.color);const bg=sotto(e);if(!fg||!bg)return;
  const f=[fg[0]*fg[3]+bg[0]*(1-fg[3]),fg[1]*fg[3]+bg[1]*(1-fg[3]),fg[2]*fg[3]+bg[2]*(1-fg[3])];
  const a=L(f),b=L(bg),r=(Math.max(a,b)+.05)/(Math.min(a,b)+.05);if(r<4.5)out.push(t.slice(0,30)+' = '+r.toFixed(2))});return out}"""
async def main():
    src, out = sys.argv[1], sys.argv[2]
    w = int(sys.argv[3]) if len(sys.argv)>3 else 1920; h = int(sys.argv[4]) if len(sys.argv)>4 else 1200
    async with async_playwright() as p:
        b = await p.chromium.launch(executable_path='/usr/bin/google-chrome', args=['--no-sandbox','--allow-file-access-from-files'])
        pg = await b.new_page(viewport={'width':w,'height':h}, device_scale_factor=2)
        await pg.goto('file://'+src); await pg.wait_for_timeout(900)
        await pg.screenshot(path=out)
        ov = await pg.evaluate("""()=>{const r=[];document.querySelectorAll('body *').forEach(e=>{if(e.children.length===0&&e.textContent.trim()&&(e.scrollWidth>e.clientWidth+1)&&getComputedStyle(e).overflow!=='visible')r.push(e.textContent.trim().slice(0,40))});return r}""")
        if ov: print('TAGLIATO:', ov)
        lo = await pg.evaluate(CONTRASTO)
        if lo: print('CONTRASTO BASSO:', lo)
        await b.close()
if __name__ == "__main__":
    asyncio.run(main())
