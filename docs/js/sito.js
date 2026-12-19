(function(root){
  var faces=[].slice.call(root.querySelectorAll('.face.g')), d=root.querySelector('.divider'), knob=d.querySelector('.knob');
  var btns=[].slice.call(root.querySelectorAll('[data-go]'));
  var rows=[].slice.call(root.children).filter(function(el){return /^(SECTION|FOOTER)$/.test(el.tagName);});
  var de=document.documentElement, f=1, raf=0, anim=0, mode='', pos='', press=null, moved=false;
  var reduce=window.matchMedia&&window.matchMedia('(prefers-reduced-motion: reduce)').matches;
  function W(){return de.clientWidth||window.innerWidth||1}
  function mobile(){return W()<=760}
  function nameOf(v){return v>=0.999?'g':(v<=0.001?'o':'h');}
  function anchor(){var y=window.innerHeight*0.4;for(var i=0;i<rows.length;i++){var b=rows[i].getBoundingClientRect();if(b.top<=y&&b.bottom>y)return{el:rows[i],k:(y-b.top)/(b.height||1),y:y};}return null;}
  /* layout: only three states, never resized while the line moves */
  function layout(m){if(m===mode)return;var a=window.scrollY>0?anchor():null;if(mode)root.classList.remove('m-'+mode);root.classList.add('m-'+m);mode=m;
    if(a){var b=a.el.getBoundingClientRect(),dy=b.top+a.k*b.height-a.y;if(Math.abs(dy)>0.5)window.scrollTo({top:window.scrollY+dy,behavior:'instant'});}}
  function apply(){
    var w=W(), x=Math.round(f*w), v='inset(0 '+(w-x)+'px 0 0)';
    for(var i=0;i<faces.length;i++)faces[i].style.clipPath=v;
    d.style.transform='translate3d('+x+'px,0,0)';
    var p=nameOf(f);
    if(p!==pos){pos=p;d.classList.toggle('edge',p!=='h');d.classList.toggle('at-g',p==='g');d.classList.toggle('at-o',p==='o');
      for(var j=0;j<btns.length;j++)btns[j].setAttribute('aria-pressed',String(btns[j].getAttribute('data-go')===p));
      d.setAttribute('aria-valuenow',String(p==='g'?100:(p==='o'?0:50)));
      var vt=(d.getAttribute('data-vt')||'').split('|');if(vt.length===3)d.setAttribute('aria-valuetext',vt[p==='o'?0:(p==='h'?1:2)]);
      attiva(p);}
    d.tabIndex=mobile()?-1:0;
  }
  /* Tastiera e lettori di schermo: è attiva una sola copia delle sezioni doppie (in Ufficio la bianca, altrimenti la nera).
     Se il focus era sulla copia che si spegne, passa allo stesso elemento della copia che si accende. */
  function attiva(p){var on=p==='o'?'o':'g',sq='a[href],button,summary,img.zoom,video[controls]';
    [].slice.call(root.querySelectorAll('.split:not(.pair):not(.s-hero)>.face')).forEach(function(fc){var off=!fc.classList.contains(on);
      if(off)fc.setAttribute('aria-hidden','true');else fc.removeAttribute('aria-hidden');
      var q=[].slice.call(fc.querySelectorAll(sq));q.forEach(function(e){e.tabIndex=off?-1:0;});
      var a=document.activeElement,i=q.indexOf(a),tw=fc.parentNode.querySelector(':scope>.face.'+on);
      if(off&&i>=0&&tw){var q2=tw.querySelectorAll(sq);if(q2[i])q2[i].focus({preventScroll:true});}});
    [].slice.call(root.querySelectorAll('.s-hero>.face img.zoom,.s-hero>.face .hero-cta a')).forEach(function(e){var si=e.closest('.face').classList.contains(on);e.tabIndex=si?0:-1;if(e.matches('.hero-cta a')){if(si)e.removeAttribute('aria-hidden');else e.setAttribute('aria-hidden','true');}});}
  root.addEventListener('focusin',function(e){if(press||anim||pos!=='h')return;if(e.target.closest&&e.target.closest('.navbar'))return;try{if(!e.target.matches(':focus-visible'))return;}catch(_){}var fc=e.target.closest&&e.target.closest('.face.g');if(!fc)return;var r=e.target.getBoundingClientRect();if(r.right>Math.round(f*W())+1)go(1);});
  function schedule(){if(!raf)raf=requestAnimationFrame(function(){raf=0;apply();});}
  function stop(){if(anim){cancelAnimationFrame(anim);anim=0;}}
  function go(t){stop();var tm=nameOf(t);
    if(tm==='h'||mode!==tm)layout('h');
    var done=function(){f=t;apply();layout(tm);if(tm==='h'){var a=document.activeElement;if(a&&a.closest&&a.closest('.face.g')&&a.getBoundingClientRect().right>Math.round(f*W())+1)d.focus({preventScroll:true});}};
    if(reduce||Math.abs(f-t)<0.001){done();return;}
    var s=f,t0=performance.now(),dur=420+280*Math.abs(t-s);
    function step(now){var k=Math.min(1,(now-t0)/dur);k=k<.5?4*k*k*k:1-Math.pow(-2*k+2,3)/2;f=s+(t-s)*k;apply();if(k<1)anim=requestAnimationFrame(step);else{anim=0;done();}}
    anim=requestAnimationFrame(step);}
  function down(e){if(e.button>0)return;var onK=!!(e.target.closest&&e.target.closest('.knob'));if(anim&&!onK)return;stop();press={x:e.clientX,id:e.pointerId,onKnob:onK};moved=false;try{d.setPointerCapture(e.pointerId);}catch(_){}e.preventDefault();}
  function move(e){if(!press)return;if(!moved){if(Math.abs(e.clientX-press.x)<5)return;moved=true;root.classList.add('drag');layout('h');}
    f=Math.max(0,Math.min(1,e.clientX/W()));schedule();}
  function up(e){if(!press)return;var p=press;press=null;root.classList.remove('drag');
    if(moved){var n=f<0.25?0:(f>0.75?1:0.5);go(n);return;}
    if(!e||e.type!=='pointerup')return;
    if(!p.onKnob){d.style.pointerEvents='none';var u=document.elementFromPoint(e.clientX,e.clientY);d.style.pointerEvents='';var a=u&&u.closest&&u.closest('a[href],button,summary,label,[data-clip],img.zoom');if(a)a.click();return;}
    if(pos!=='h'){go(0.5);return;}
    var r=knob.getBoundingClientRect();go(p.x<r.left+r.width/2?1:0);}
  function key(e){var k=e.key,n=null,c=pos==='g'?1:(pos==='o'?0:0.5);
    if(mobile()){n=(k==='ArrowLeft'||k==='ArrowDown'||k==='Home')?0:((k==='ArrowRight'||k==='ArrowUp'||k==='End')?1:null);if(n===null)return;go(n);e.preventDefault();return;}
    if(k==='ArrowLeft'||k==='ArrowDown')n=Math.max(0,c-0.5);else if(k==='ArrowRight'||k==='ArrowUp')n=Math.min(1,c+0.5);else if(k==='Home')n=0;else if(k==='End')n=1;
    if(n===null)return;go(n);e.preventDefault();}
  function hiddenSide(el){var fc=el&&el.closest&&el.closest('.pair>.face');if(!fc||getComputedStyle(fc).display!=='none')return null;return fc.classList.contains('g')?'g':'o';}
  function reveal(el){var s=hiddenSide(el);if(!s)return;stop();f=mobile()?(s==='g'?1:0):0.5;apply();layout(nameOf(f));}
  function click(e){
    var l=e.target.closest&&e.target.closest('a[href^="#"]');
    if(l&&root.contains(l)){var id='';try{id=decodeURIComponent(l.getAttribute('href').slice(1));}catch(_){}if(id)reveal(document.getElementById(id));return;}
    var b=e.target.closest&&e.target.closest('[data-go]');if(!b||!root.contains(b))return;var m=b.getAttribute('data-go');go(m==='g'?1:(m==='o'?0:0.5));}
  var lastW=W();
  function resize(){var w=W();if(w!==lastW){var era=lastW<=760;lastW=w;if(w<=760&&pos==='h'&&!anim&&!press){go(1);return;}if(era&&w>760&&pos==='g'&&!anim&&!press){go(.5);return;}}schedule();}
  d.addEventListener('pointerdown',down);d.addEventListener('pointermove',move);d.addEventListener('pointerup',up);d.addEventListener('pointercancel',up);d.addEventListener('lostpointercapture',up);
  d.addEventListener('keydown',key);root.addEventListener('click',click);window.addEventListener('resize',resize);
  var h=null, t=0; try{h=location.hash?document.getElementById(decodeURIComponent(location.hash.slice(1))):null;}catch(_){}
  f=1; apply(); layout('g');
  if(h&&hiddenSide(h)){reveal(h);h.scrollIntoView({behavior:'instant'});}
  else if(!mobile()){if(reduce||h){f=.5;apply();layout('h');if(h)h.scrollIntoView({behavior:'instant'});}else t=setTimeout(function(){go(.5);},600);}
  return function(){clearTimeout(t);stop();if(raf)cancelAnimationFrame(raf);root.removeEventListener('click',click);window.removeEventListener('resize',resize);};
})(document.querySelector(".tasso"));
/* Immagine grande (giro sito 1): frecce avanti/indietro, tasti freccia, Esc, swipe sul telefono.
   Scorre solo le schermate della stessa metà (Gaming o Ufficio) di quella che hai aperto. */
(function(){
  var lb=document.getElementById('lb');if(!lb)return;
  var im=lb.querySelector('img'),cap=lb.querySelector('.lb-c'),idx=lb.querySelector('.lb-i'),bx=lb.querySelector('.lb-x'),bp=lb.querySelector('.lb-p'),bn=lb.querySelector('.lb-n');
  var list=[],cur=0,back=null,sx=null,sy=0;
  function visibile(el){var f=el.closest('.face');return !f||getComputedStyle(f).display!=='none';}
  function lista(t){var r=document.querySelector('.tasso'),f=t.closest('.face'),o=r&&r.classList.contains('m-o')?true:(r&&r.classList.contains('m-g')?false:!!(f&&f.classList.contains('o'))),lato=o?'.face.o':'.face.g';
    var v=[].slice.call(document.querySelectorAll(lato+' img.zoom')).filter(visibile),visti={};
    return v.filter(function(x){var k=x.dataset.big||x.src;if(visti[k])return false;visti[k]=1;return true;});}
  function mostra(i){var n=list.length;cur=(i+n)%n;var t=list[cur];im.src=t.dataset.big||t.currentSrc||t.src;im.alt=t.alt||'';cap.textContent=t.alt||'';idx.textContent=(cur+1)+' / '+n;
    var uno=n<2;bp.hidden=uno;bn.hidden=uno;lb.classList.remove('big');lb.scrollTop=0;lb.scrollLeft=0;}
  function apri(t){document.dispatchEvent(new CustomEvent('tasso:fermaclip'));list=lista(t);if(!list.length)list=[t];back=t;var i=list.indexOf(t);if(i<0)i=list.map(function(x){return x.dataset.big;}).indexOf(t.dataset.big);lb.hidden=false;mostra(i<0?0:i);bx.focus();}
  function chiudi(){if(lb.hidden)return;lb.hidden=true;im.removeAttribute('src');lb.classList.remove('big');if(back&&back.focus)back.focus({preventScroll:true});}
  document.querySelectorAll('img.zoom').forEach(function(t){if(!t.hasAttribute('tabindex'))t.tabIndex=0;t.setAttribute('role','button');t.setAttribute('aria-haspopup','dialog');});
  document.addEventListener('click',function(e){var t=e.target;
    if(t.classList&&t.classList.contains('zoom')&&lb.hidden){apri(t);return;}
    if(lb.hidden||!lb.contains(t))return;
    if(t.closest('.lb-p')){mostra(cur-1);return;}if(t.closest('.lb-n')){mostra(cur+1);return;}if(t.closest('.lb-x')){chiudi();return;}
    if(t===im){if(window.innerWidth<=760)lb.classList.toggle('big');else chiudi();return;}
    if(!t.closest('figcaption'))chiudi();});
  document.addEventListener('keydown',function(e){
    if(lb.hidden){if((e.key==='Enter'||e.key===' ')&&e.target.classList&&e.target.classList.contains('zoom')){e.preventDefault();apri(e.target);}return;}
    if(e.key==='Escape'){e.preventDefault();chiudi();}
    else if(e.key==='ArrowLeft'){e.preventDefault();mostra(cur-1);}
    else if(e.key==='ArrowRight'){e.preventDefault();mostra(cur+1);}
    else if(/^(PageDown|PageUp|ArrowDown|ArrowUp|Home|End)$/.test(e.key)&&!lb.classList.contains('big')){e.preventDefault();}
    else if(e.key==='Tab'){var b=[bx,bp,bn].filter(function(x){return !x.hidden;}),i=b.indexOf(document.activeElement);e.preventDefault();b[(i+(e.shiftKey?b.length-1:1))%b.length].focus();}});
  lb.addEventListener('touchstart',function(e){if(e.touches.length!==1||lb.classList.contains('big')){sx=null;return;}sx=e.touches[0].clientX;sy=e.touches[0].clientY;},{passive:true});
  lb.addEventListener('touchend',function(e){if(sx===null)return;var t=e.changedTouches[0],dx=t.clientX-sx,dy=t.clientY-sy;sx=null;
    if(Math.abs(dx)>50&&Math.abs(dx)>Math.abs(dy)*1.5&&list.length>1)mostra(cur+(dx<0?1:-1));},{passive:true});
  /* con la galleria aperta la pagina sotto non scorre */
  lb.addEventListener('wheel',function(e){if(!lb.classList.contains('big'))e.preventDefault();},{passive:false});
})();

/* Menu sul telefono (giro sito 1) */
(function(){
  var m=document.getElementById('menu');if(!m)return;var bs=[].slice.call(document.querySelectorAll('[data-menu]')),dal=null;
  function stato(on){m.hidden=!on;bs.forEach(function(b){b.setAttribute('aria-expanded',String(on));});}
  function apri(b){dal=b;stato(true);var a=m.querySelector('a');if(a)a.focus({preventScroll:true});}
  function chiudi(torna){if(m.hidden)return;stato(false);if(torna&&dal)dal.focus({preventScroll:true});}
  document.addEventListener('click',function(e){var b=e.target.closest&&e.target.closest('[data-menu]');
    if(b){if(m.hidden)apri(b);else chiudi(true);return;}
    if(m.hidden)return;if(e.target.closest('#menu a')){chiudi(false);return;}if(!m.contains(e.target))chiudi(false);});
  document.addEventListener('keydown',function(e){if(e.key==='Escape'&&!m.hidden){chiudi(true);}});
  window.addEventListener('resize',function(){if(window.innerWidth>1180)chiudi(false);});
  m.addEventListener('focusout',function(e){var r=e.relatedTarget;if(r&&!m.contains(r)&&!(r.closest&&r.closest('[data-menu]')))chiudi(false);});
})();

/* Pulsante Copia dell'impronta SHA-256 */
(function(){
  document.addEventListener('click',function(e){var b=e.target.closest&&e.target.closest('button.copy');if(!b)return;
    var v=b.getAttribute('data-copy'),sec=b.closest('section')||b.parentNode;
    function scrivi(x){[].forEach.call(sec.querySelectorAll('.copied'),function(o){o.textContent=x;});}
    function ok(){scrivi(b.getAttribute('data-ok'));b.classList.add('ok');setTimeout(function(){scrivi('');b.classList.remove('ok');},2500);}
    function ko(){var h=b.parentNode.querySelector('.hash');if(h){var r=document.createRange();r.selectNodeContents(h);var s=getSelection();s.removeAllRanges();s.addRange(r);}scrivi(b.getAttribute('data-ko'));}
    if(navigator.clipboard&&window.isSecureContext){navigator.clipboard.writeText(v).then(ok,ko);}else ko();});
})();

/* Domande: se apri una risposta, si apre uguale anche nell'altra metà (così le due metà restano allineate) */
(function(){
  var g=[].slice.call(document.querySelectorAll('.s-dl .face.g details.kv-x,.s-faq .face.g details.q,.s-wp .face.g details.wp-more')),o=[].slice.call(document.querySelectorAll('.s-dl .face.o details.kv-x,.s-faq .face.o details.q,.s-wp .face.o details.wp-more'));
  function lega(a,b){a.forEach(function(d,i){d.addEventListener('toggle',function(){if(b[i]&&b[i].open!==d.open)b[i].open=d.open;});});}
  lega(g,o);lega(o,g);
})();

/* Clip al passaggio del mouse (Sergio 3/12): l'immagine grande di una sezione con data-clip
   diventa un video muto che parte quando ci passi sopra (o con un tocco sul telefono) e torna
   l'immagine quando esci. Con "riduci movimento" parte solo con un tocco.
   Giro sito 2: vale anche per i riquadri di Zip e PDF (.app .frame[data-clip]). Se la stessa clip
   c'e' in tutte e due le metà della sezione (Tasso Island), le due partono insieme e restano
   allo stesso punto, così sulla linea di divisione l'immagine resta una sola. */
(function(){
  var ridotto=window.matchMedia&&matchMedia('(prefers-reduced-motion: reduce)').matches;
  var sel='.shot[data-clip], .app .frame[data-clip]';
  function gemelli(f){var s=f.closest('.split')||document;return [].slice.call(s.querySelectorAll(sel)).filter(function(x){return x.dataset.clip===f.dataset.clip;});}
  /* con "riduci movimento" la clip gira una volta sola e poi torna l'immagine */
  function prendi(f){var v=f.querySelector('video.clip');if(!v){v=document.createElement('video');v.className='clip';v.muted=true;v.loop=!ridotto;v.playsInline=true;v.setAttribute('playsinline','');v.setAttribute('aria-hidden','true');v.preload='none';v.src=f.dataset.clip;v.addEventListener('ended',function(){stop(f);});f.appendChild(v);}return v;}
  function parti(f,v){f.classList.add('gioca');var p=v.play();if(p&&p.catch)p.catch(function(){f.classList.remove('gioca');});}
  /* una sola clip alla volta (le copie gemelle di Island, Zip e PDF contano come una) */
  function via(f){document.querySelectorAll(sel).forEach(function(x){if(x.classList.contains('gioca')&&!dentro(f,x))stop(x);});
    var g=gemelli(f),capo=prendi(f);parti(f,capo);
    g.forEach(function(x){if(x===f)return;var v=prendi(x);x._capo=capo;
      /* la copia che segue si riallinea accelerando o rallentando un poco; salta solo se è lontana più di 0,5 s */
      function allinea(){if(x._capo!==capo||!x.classList.contains('gioca'))return;var d=capo.currentTime-v.currentTime;if(capo.duration&&Math.abs(d)>capo.duration/2)return;
        if(Math.abs(d)>0.5){try{v.currentTime=capo.currentTime;}catch(e){}v.playbackRate=1;}else v.playbackRate=Math.min(1.1,Math.max(0.9,1+d*0.5));}
      parti(x,v);if(!capo._segue){capo._segue=[];capo.addEventListener('timeupdate',function(){capo._segue.forEach(function(fn){fn();});});}
      capo._segue=capo._segue.filter(function(fn){return fn._x!==x;});allinea._x=x;capo._segue.push(allinea);});}
  function stop(f){gemelli(f).forEach(function(x){x.classList.remove('gioca');x._capo=null;var v=x.querySelector('video.clip');if(v){v.pause();v.playbackRate=1;try{v.currentTime=0;}catch(e){}}});}
  function dentro(f,el){return !!el&&gemelli(f).some(function(x){return x.contains(el);});}
  /* fuori dallo schermo la clip si ferma, ma solo se non si vede nessuna delle sue copie */
  var vis=new Set(),io=window.IntersectionObserver&&new IntersectionObserver(function(es){es.forEach(function(e){if(e.isIntersecting)vis.add(e.target);else vis.delete(e.target);});
    es.forEach(function(e){var t=e.target;if(!e.isIntersecting&&t.classList.contains('gioca')&&!gemelli(t).some(function(x){return vis.has(x);}))stop(t);});});
  document.addEventListener('tasso:fermaclip',function(){document.querySelectorAll(sel).forEach(function(x){if(x.classList.contains('gioca'))stop(x);});});
  document.querySelectorAll(sel).forEach(function(f){if(io)io.observe(f);
    if(!ridotto)f.addEventListener('pointerenter',function(e){if(e.pointerType==='mouse'&&!f.classList.contains('gioca'))via(f);});
    /* uscita del mouse; se passa sulla linea sopra Tasso Island la clip continua, e si ferma solo se esce davvero */
    f.addEventListener('pointerleave',function(e){if(e.pointerType!=='mouse'||dentro(f,e.relatedTarget))return;var dv=e.relatedTarget&&e.relatedTarget.closest&&e.relatedTarget.closest('.divider');if(!dv){stop(f);return;}
      function chk(ev){var r=f.getBoundingClientRect(),in_=ev.clientX>=r.left&&ev.clientX<=r.right&&ev.clientY>=r.top&&ev.clientY<=r.bottom;if(ev.type==='pointermove'&&in_)return;
        dv.removeEventListener('pointermove',chk);dv.removeEventListener('pointerleave',chk);if(!(ev.type==='pointerleave'&&dentro(f,ev.relatedTarget)))stop(f);}
      dv.addEventListener('pointermove',chk);dv.addEventListener('pointerleave',chk);});
    var tipo='mouse';f.addEventListener('pointerdown',function(e){tipo=e.pointerType;});
    /* tocco (o riduci movimento): il primo tocco fa partire la clip, il secondo la ferma e apre l'immagine grande */
    f.addEventListener('click',function(e){if(tipo!=='mouse'||ridotto){if(!f.classList.contains('gioca')){e.stopPropagation();via(f);}else stop(f);}},true);
  });
})();

/* Computer e tablet (linea a metà): nelle righe Gaming/Ufficio i testi sopra le immagini prendono la stessa altezza,
   così titoli, pulsantini e immagini grandi partono alla stessa altezza. In più: apertura diretta con #ancora. */
(function(){var r=document.querySelector('.tasso');if(!r)return;
 var grp=[':scope>.face .ft-top',':scope>.face .blk-h>h2',':scope>.face .blk-h>.para',':scope>.face .blk-h>.chips'];
 /* se le altezze cambiano sopra lo schermo, la pagina resta ferma su quello che stavi guardando */
 function rif(){if(window.scrollY<=0)return null;var w=document.documentElement.clientWidth,y=Math.min(120,innerHeight/2),e=document.elementFromPoint(w/4,y)||document.elementFromPoint(3*w/4,y);
  if(e&&e.closest&&(e.closest('.divider')||e.closest('.navbar')))e=document.elementFromPoint(w/4+30,y+40);return e&&r.contains(e)?e:null;}
 function pari(){var a=rif(),t0=a?a.getBoundingClientRect().top:0;pari0();if(a){var dy=a.getBoundingClientRect().top-t0;if(Math.abs(dy)>0.5)window.scrollTo({top:window.scrollY+dy,behavior:'instant'});}}
 function pari0(){[].forEach.call(r.querySelectorAll('.pair'),function(s){grp.forEach(function(q){var t=[].slice.call(s.querySelectorAll(q));t.forEach(function(x){x.style.minHeight='';});
  if(!r.classList.contains('m-h')||t.length!==2)return;var h=Math.max(t[0].offsetHeight,t[1].offsetHeight);t.forEach(function(x){x.style.minHeight=h+'px';});});});}
 function ancora(){var h=null;try{h=location.hash&&document.getElementById(decodeURIComponent(location.hash.slice(1)));}catch(_){}if(h)h.scrollIntoView({behavior:'instant'});}
 window.addEventListener('resize',pari);window.addEventListener('load',pari);new MutationObserver(pari).observe(r,{attributes:true,attributeFilter:['class']});
 /* finché la persona non tocca niente, l'ancora viene rimessa a posto quando la pagina finisce di sistemarsi */
 var mosso=false;['wheel','touchstart','keydown','pointerdown'].forEach(function(t){window.addEventListener(t,function(){mosso=true;},{passive:true,capture:true});});
 function ancora2(){if(!mosso)ancora();}
 pari();ancora();if(document.fonts)document.fonts.ready.then(function(){pari();ancora2();});
 window.addEventListener('load',function(){pari();ancora2();setTimeout(ancora2,700);});})();
/* Video del Telecomando (3.3.2): c'e' una copia per meta' (Gaming e Ufficio). Quando ne parte una,
   l'altra si ferma, cosi' ne gira sempre una sola. Nessuna partenza da sola: la fai partire tu. */
(function(){
  var vv=[].slice.call(document.querySelectorAll('video.tel-v'));
  vv.forEach(function(v){v.addEventListener('play',function(){vv.forEach(function(x){if(x!==v&&!x.paused)x.pause();});});});
})();

/* Menu in alto: la sezione scelta si vede intera e centrata (3.3.3) */
(function(){
  var IDS=['telecomando','gaming','ufficio','island','sfondi','domande'];
  function box(id){
    var t=document.getElementById(id); if(!t) return null;
    var c=(t.tagName==='SPAN'&&!t.offsetHeight)?t.nextElementSibling:t;
    var ws=[].filter.call(c.querySelectorAll('.wrap'),function(w){return w.offsetHeight>0;});
    var w=ws[0]||c, top=1e9, bot=-1e9;
    [].forEach.call(w.children,function(k){ if(!k.offsetHeight) return; var r=k.getBoundingClientRect(); if(r.top<top) top=r.top; if(r.bottom>bot) bot=r.bottom; });
    if(top>bot){ var r=c.getBoundingClientRect(); top=r.top; bot=r.bottom; }
    return {top:top+window.scrollY, h:bot-top};
  }
  function meta(id){
    var b=box(id); if(!b) return null;
    var n=document.querySelector('nav.navbar'), nh=n?n.getBoundingClientRect().height:0;
    var top=nh+14, avail=window.innerHeight-top-14, y=b.top-top;
    if(b.h<avail) y-=(avail-b.h)/2;
    return Math.max(0,Math.round(y));
  }
  function vai(id,liscio){
    var y=meta(id); if(y===null) return false;
    var lontano=Math.abs(y-window.scrollY)>2.5*window.innerHeight;
    function salta(v){ try{ window.scrollTo({top:v,behavior:'instant'}); }catch(e){ window.scrollTo(0,v); } }
    if(liscio&&!lontano){ try{ window.scrollTo({top:y,behavior:'smooth'}); }catch(e){ salta(y); } } else salta(y);
    function ricontrolla(){ var y2=meta(id); if(y2!==null&&Math.abs(y2-window.scrollY)>8) salta(y2); }
    setTimeout(ricontrolla,lontano?120:900); setTimeout(ricontrolla,lontano?600:1500);
    return true;
  }
  document.addEventListener('click',function(e){
    var a=e.target.closest&&e.target.closest('a[href^="#"]'); if(!a) return;
    var id=a.getAttribute('href').slice(1); if(IDS.indexOf(id)<0) return;
    var liscio=!(window.matchMedia&&matchMedia('(prefers-reduced-motion: reduce)').matches);
    if(vai(id,liscio)){ e.preventDefault(); try{ history.pushState(null,'','#'+id); }catch(_){} }
  });
})();
