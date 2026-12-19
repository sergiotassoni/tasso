// Contatore visite anonimo (GoatCounter, senza cookie): una visita per pagina e i clic su "Scarica".
// Nessun dato personale: solo pagina e sito di provenienza. Con "Do Not Track" o "Global Privacy
// Control" non conta niente (C3A-N7: anche window.doNotTrack, usato da alcuni browser).
(function () {
  var C = 'https://tassopc.goatcounter.com/count';
  if (location.hostname !== 'sergiotassoni.github.io' || navigator.doNotTrack === '1' || window.doNotTrack === '1' ||
      navigator.globalPrivacyControl === true) return;
  function manda(q) {
    var i = new Image();
    i.src = C + '?' + q + '&rnd=' + Math.random().toString(36).slice(2);
  }
  var e = encodeURIComponent;
  manda('p=' + e(location.pathname) + '&t=' + e(document.title) + '&r=' + e(document.referrer || ''));
  document.addEventListener('click', function (ev) {
    var a = ev.target && ev.target.closest ? ev.target.closest('a[data-goatcounter-click]') : null;
    if (a) manda('e=true&p=' + e(a.getAttribute('data-goatcounter-click')) + '&t=' + e(a.textContent.trim().slice(0, 60)));
  }, true);
})();
