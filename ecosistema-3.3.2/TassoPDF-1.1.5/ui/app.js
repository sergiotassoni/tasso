// Tasso PDF - l'interfaccia.
// Copyright (C) 2026 Sergio Tassoni - GPL-3.0-or-later.

import { LINGUE, TESTI } from "./testi.js";
import * as pdfjsLib from "./pdfjs/build/pdf.mjs";
import { apriDocumento, apriDocumenti, initDocumento, linguaDocumento, documentiAperti, segnalaAperti, __doc } from "./documento.js";

pdfjsLib.GlobalWorkerOptions.workerSrc = "/pdfjs/build/pdf.worker.mjs";

export const $ = (s, r = document) => r.querySelector(s);
export const $$ = (s, r = document) => [...r.querySelectorAll(s)];

// Opzioni comuni di PDF.js per anteprime e firma: niente JavaScript dei PDF, tutto in locale.
export const OPZ_PDFJS = {
  cMapUrl: "/pdfjs/web/cmaps/", cMapPacked: true,
  standardFontDataUrl: "/pdfjs/web/standard_fonts/", wasmUrl: "/pdfjs/web/wasm/", iccUrl: "/pdfjs/web/iccs/",
  enableXfa: false, isEvalSupported: false, disableAutoFetch: false,
  // CMap, caratteri e wasm li scarica la pagina (non il worker): così passano sempre dal programma.
  useWorkerFetch: false,
};

// ---------------------------------------------------------------- lingua

export let lingua = "it";
let versione = "";
/* paracadute (sw331-15): se l'avvio si blocca o dà errore, la pagina compare comunque dopo 3 s */
setTimeout(() => document.documentElement.classList.add("pronta"), 3000);
let firmaSalvataEsiste = false;
// modoSblocco: "B" = spunta "il PDF è mio" obbligatoria; "A" = per i blocchi serve la password
// del proprietario. Lo decide il programma (pdfops.go, costante modoSblocco).
let modoSblocco = "B";

export function t(k, ...a) {
  let s = (TESTI[lingua] && TESTI[lingua][k]) ?? TESTI.en[k] ?? TESTI.it[k] ?? k;
  a.forEach((v, i) => { s = s.split("{" + i + "}").join(String(v)); });
  return s;
}

function applicaLingua() {
  document.documentElement.lang = lingua;
  $$("[data-t]").forEach(e => { e.textContent = t(e.dataset.t); });
  $$("[data-tt]").forEach(e => { e.title = t(e.dataset.tt); e.setAttribute("aria-label", t(e.dataset.tt)); });
  $$("[data-al]").forEach(e => e.setAttribute("aria-label", t(e.dataset.al))); // solo per il lettore di schermo (fin331-08)
  $$("#lingue button").forEach(b => b.classList.toggle("on", b.dataset.l === lingua));
  $("#tNome").placeholder = t("scriviEsempio");
  $("#dPwIn").placeholder = t("password");
  $("#sPw").placeholder = t("password");
  if (stato.vista === "unisci") disegnaLista();
  if (stato.vista === "firma" && firma.doc) aggiornaNavPagina();
  if (stato.vista === "sblocca") aggiornaSblocca();
  if (stato.vista === "firma") $("#fSalva").textContent = t(firma.alFine ? "firmaApplica" : "firmaSalva");
  linguaDocumento();
  $("#nomeIn").placeholder = t("nomeCampo");
  nomeDisegna();
}

export function localePdfjs() {
  return { it: "it", en: "en-US", es: "es-ES", fr: "fr", de: "de", pt: "pt-PT", pl: "pl" }[lingua] || "en-US";
}

// ---------------------------------------------------------------- chiamate al programma

class ErrGo extends Error {
  constructor(testo) {
    super(testo);
    let s = String(testo || "");
    this.pezzo = -1;
    const m = /^pezzo:(\d+)\|/.exec(s);
    if (m) { this.pezzo = +m[1]; s = s.slice(m[0].length); }
    const i = s.indexOf("|");
    this.codice = i > 0 ? s.slice(0, i) : "generico";
    this.dettaglio = i > 0 ? s.slice(i + 1) : s;
  }
}

// chiudiDocPdf: libera un documento di PDF.js. Da PDF.js 6 la chiusura sta nel "loadingTask"
// (doc.destroy() non c'è più: aprire una seconda firma dava errore).
export function chiudiDocPdf(d) {
  try { const p = (d && d.loadingTask) || d; if (p && p.destroy) p.destroy(); } catch { /* */ }
}

export async function go(nome, ...args) {
  const f = window[nome];
  if (typeof f !== "function") throw new ErrGo("generico|" + nome + " non disponibile");
  try {
    return await f(...args);
  } catch (e) {
    throw new ErrGo(e && e.message ? e.message : e);
  }
}

export function testoErrore(e, nomi) {
  if (!(e instanceof ErrGo)) return t("e_generico", e && e.message ? e.message : String(e));
  let base = TESTI.it["e_" + e.codice] ? t("e_" + e.codice, e.dettaglio) : t("e_generico", e.dettaglio);
  if (e.pezzo >= 0) base = t("e_pezzo", e.pezzo + 1, (nomi && nomi[e.pezzo]) || "", base);
  return base;
}

// ---------------------------------------------------------------- finestre, attesa, avvisi

export function finestra(id, on) { $("#" + id).classList.toggle("on", on); }

let contaAttesa = 0;
export function attesa(on, testo) {
  contaAttesa = Math.max(0, contaAttesa + (on ? 1 : -1));
  if (on) $("#dAttesaT").textContent = testo || t("lavoro");
  finestra("dAttesa", contaAttesa > 0);
}

// esc: il valore di Esc (F19-3). Se manca: quello di «Annulla», oppure dell'unico tasto.
let chiediEsc = null;
export function chiedi(titolo, testo, tasti, esc) {
  if (esc === undefined) { const a = tasti.find(x => x[0] === t("annulla")) || (tasti.length === 1 ? tasti[0] : null); if (a) esc = a[1]; }
  return new Promise(ok => {
    $("#dMsgT").textContent = titolo;
    $("#dMsgP").textContent = testo;
    const box = $("#dMsgTasti");
    box.innerHTML = "";
    const prima = document.activeElement; // dopo la risposta il fuoco torna dov'era
    const fine = valore => { chiediEsc = null; finestra("dMsg", false); if (prima && prima.isConnected && prima.focus && !$(".velo.on")) prima.focus(); ok(valore); };
    chiediEsc = esc === undefined ? null : () => fine(esc);
    tasti.forEach(([etich, valore, prim]) => {
      const b = document.createElement("button");
      b.className = "btn" + (prim ? " prim" : "");
      b.textContent = etich;
      b.onclick = () => fine(valore);
      box.appendChild(b);
    });
    finestra("dMsg", true);
    // RECENSIONE-2c, B1: il fuoco va sul tasto principale (quello colorato), che in ogni domanda è la
    // scelta sicura o quella attesa; senza tasto principale, sull'ultimo come prima.
    setTimeout(() => { const f = box.querySelector(".prim") || box.lastChild; if (f) f.focus(); }, 30);
  });
}

export const avvisa = (testo, titolo = "Tasso PDF") => chiedi(titolo, testo, [[t("ok"), true, true]]);

// F19-3: nelle finestre sopra la pagina Esc fa come «Annulla» e Tab resta dentro la finestra.
const ESC_VELO = { dPw: "#dPwNo", dTesto: "#dTestoNo", dFirma: "#tNo" };
document.addEventListener("keydown", e => {
  const veli = $$(".velo.on"), v = veli[veli.length - 1];
  if (!v) return;
  if (e.key === "Escape") {
    const b = v.id === "dMsg" ? null : ESC_VELO[v.id] && $(ESC_VELO[v.id]);
    if (v.id === "dMsg" ? !chiediEsc : !b) return;
    e.preventDefault(); e.stopPropagation();
    if (b) b.click(); else chiediEsc();
    return;
  }
  if (e.key !== "Tab") return;
  const f = $$("button, input, select, textarea, a[href], [tabindex]:not([tabindex='-1'])", v).filter(x => !x.disabled && x.getClientRects().length);
  if (!f.length) { e.preventDefault(); return; }
  const i = f.indexOf(document.activeElement);
  if (e.shiftKey ? i <= 0 : (i < 0 || i === f.length - 1)) { e.preventDefault(); f[e.shiftKey ? f.length - 1 : 0].focus(); }
}, true);
export const avvisaErrore = (e, nomi) => avvisa(testoErrore(e, nomi));

export function chiediPassword(nome, sbagliata) {
  return new Promise(ok => {
    $("#dPwP").textContent = t("pwTesto", nome);
    $("#dPwErr").textContent = t("pwSbagliata");
    $("#dPwErr").classList.toggle("hidden", !sbagliata);
    const inp = $("#dPwIn");
    inp.value = "";
    const fine = v => { finestra("dPw", false); inp.onkeydown = null; ok(v); };
    $("#dPwOk").onclick = () => fine(inp.value);
    $("#dPwNo").onclick = () => fine(null);
    inp.onkeydown = e => { if (e.key === "Enter") fine(inp.value); if (e.key === "Escape") fine(null); };
    finestra("dPw", true);
    setTimeout(() => inp.focus(), 30);
  });
}

function chiediTesto() {
  return new Promise(ok => {
    const inp = $("#dTestoIn");
    inp.value = "";
    const fine = v => { finestra("dTesto", false); inp.onkeydown = null; ok(v); };
    $("#dTestoOk").onclick = () => fine(inp.value.trim() || null);
    $("#dTestoNo").onclick = () => fine(null);
    inp.onkeydown = e => { if (e.key === "Enter") fine(inp.value.trim() || null); if (e.key === "Escape") fine(null); };
    finestra("dTesto", true);
    setTimeout(() => inp.focus(), 30);
  });
}

let ultimoSalvato = "";
let timerToast = 0;
// annuncia: il testo lo legge l'Assistente vocale (zona "status" sempre presente: il toast nascosto
// con display:none non verrebbe letto). Svuoto e riscrivo, così legge anche lo stesso testo di
// nuovo (giro 3, P4).
export function annuncia(testo) {
  const a = $("#annuncio");
  if (!a) return;
  a.textContent = "";
  setTimeout(() => { a.textContent = testo; }, 30);
}

export function toast(percorso) {
  ultimoSalvato = percorso;
  /* si vede il nome del file salvato (la cosa importante); il percorso intero nel suggerimento (gra331-33) */
  $("#toastT").textContent = t("salvato", String(percorso).split(/[\\/]/).pop() || percorso);
  annuncia($("#toastT").textContent);
  $("#toastT").title = percorso;
  $("#toastMostra").classList.remove("hidden"); // ZP08-11
  $("#toast").classList.add("on");
  clearTimeout(timerToast);
  timerToast = setTimeout(() => $("#toast").classList.remove("on"), 12000);
}

// avvisoBreve: un messaggio di pochi secondi (istantanea), con lo stesso timer di toast (ZP08-11).
export function avvisoBreve(testo) {
  $("#toastT").textContent = testo;
  annuncia(testo);
  $("#toastT").title = "";
  $("#toastMostra").classList.add("hidden");
  $("#toast").classList.add("on");
  clearTimeout(timerToast);
  timerToast = setTimeout(() => $("#toast").classList.remove("on"), 2600);
}

// ---------------------------------------------------------------- file

export const stato = { vista: "home" };

// nomeCon("Contratto.pdf", "firmato") = "Contratto - firmato.pdf"
export function nomeCon(nome, suffisso) {
  const base = String(nome || "documento").replace(/\.(pdf|jpe?g|png|heic|heif)$/i, "");
  return base + " - " + suffisso + ".pdf";
}

export function base64DaBytes(u8) {
  let s = "";
  const passo = 0x8000;
  for (let i = 0; i < u8.length; i += passo) s += String.fromCharCode.apply(null, u8.subarray(i, i + passo));
  return btoa(s);
}

// caricaBytes: manda al programma dei byte (file trascinato o PDF compilato) a pezzi da 4 MB.
// ZP07-7: se qualcosa va storto a metà, il pezzo già caricato si libera subito.
async function caricaBytes(leggiPezzo, dim, nome) {
  const id = await go("goCaricaInizio", nome);
  const passo = 4 << 20;
  try {
    for (let i = 0; i < dim; i += passo) {
      const u8 = await leggiPezzo(i, Math.min(dim, i + passo));
      await go("goCaricaPezzo", id, base64DaBytes(u8));
    }
    return await go("goCaricaFine", id);
  } catch (e) { go("goDimentica", id).catch(() => { }); throw e; }
}

export const caricaFile = f => caricaBytes(async (a, b) => new Uint8Array(await f.slice(a, b).arrayBuffer()), f.size, f.name);
export const caricaArray = (u8, nome) => caricaBytes(async (a, b) => u8.subarray(a, b), u8.length, nome);

export async function scegli(multi, soloPDF, titolo) {
  try {
    return (await go("goScegli", multi, soloPDF, titolo)) || [];
  } catch (e) {
    avvisaErrore(e);
    return [];
  }
}

export async function salva(id, nomeSuggerito) {
  try {
    const p = await go("goSalva", id, nomeSuggerito, t("titoloSalva"));
    if (p) toast(p);
    return p;
  } catch (e) {
    avvisaErrore(e);
    return "";
  }
}

// proteggiCopia: la copia nuova (firmata, unita) di un PDF protetto. Se l'originale si apriva
// con una password, propone di rimetterla uguale; se aveva solo blocchi, lo dice.
// Restituisce la voce da salvare (quella protetta, se l'utente ha detto sì), oppure null se la
// password non si riesce a rimettere e l'utente sceglie Annulla: allora NON si salva niente
// (chi chiama dimentica la sua copia). fin331-13: mai una copia senza password salvata in silenzio.
export async function proteggiCopia(r, nome, pwApertura, soloBlocchi) {
  if (pwApertura) {
    const si = await chiedi(t("protettoTit"), t("protettoTesto", nome), [[t("protettoNo"), false], [t("protettoSi"), true, true]], true); // Esc: tiene la password (più sicuro)
    if (!si) return r;
    let errore = null;
    attesa(true);
    try {
      const p = await go("goProteggi", r.id, "", { apertura: pwApertura, permessi: "", blocca: false, stampa: false, copia: false, modifica: false });
      go("goDimentica", r.id).catch(() => {});
      return p;
    } catch (e) { errore = e; }
    finally { attesa(false); }
    // Annulla è il tasto principale (il fuoco va lì) e anche Esc vale Annulla
    const senza = await chiedi(t("protettoTit"), testoErrore(errore) + " " + t("protettoFallito", nome),
      [[t("annulla"), false, true], [t("protettoSalvaSenza"), true]], false);
    return senza ? r : null;
  }
  if (soloBlocchi) await avvisa(t("protettoSoloBlocchi", nome), t("protettoTit"));
  return r;
}

// ---------------------------------------------------------------- viste

export function vista(nome) {
  if (nome === "home" || nome === "doc") stato.ritorno = nome;
  stato.vista = nome;
  $$(".vista").forEach(v => v.classList.toggle("on", v.id === "v-" + nome));
}

// Indietro: al documento, se si è arrivati da lì; altrimenti alla schermata iniziale.
// ZP07-4, ZP07-9: dalla Firma con elementi messi, o da Unisci con la lista preparata, prima chiede.
$$("[data-indietro]").forEach(b => b.addEventListener("click", async () => {
  if (stato.vista === "firma" && !(await lasciaFirma())) return;
  if (stato.vista === "unisci" && !(await lasciaUnisci())) return;
  if (stato.ritorno === "doc" && documentiAperti()) vista("doc"); else vista("home");
}));

// chiediPerdita: «Chiudere senza salvare?» per il lavoro di nome. true = buttare via.
async function chiediPerdita(nome) {
  return (await chiedi(t("chiudiT"), t("chiudiD", nome), [[t("chiudiSenza"), 1], [t("annulla"), 0, true]])) === 1;
}

// ---------------------------------------------------------------- collegamenti e apertura

export async function chiediLink(url) {
  const si = await chiedi(t("linkT"), t("linkD", url), [[t("annulla"), false], [t("linkApri"), true, true]]);
  if (si) {
    try { await go("goApriLink", url); } catch (e) { avvisaErrore(e); }
  }
}

async function apriDaDialogo() {
  const vv = await scegli(true, true, t("titoloApri"));
  const daHome = document.activeElement === $("#hApri");
  await apriDocumenti(vv);
  /* il fuoco non si perde quando la schermata iniziale sparisce (gra331-22) */
  if (daHome && (!document.activeElement || document.activeElement === document.body)) {
    const q = document.querySelector("#v-doc .dTab.on") || $("#dHome");
    if (q && q.offsetParent) q.focus({ preventScroll: true });
  }
}

// ---------------------------------------------------------------- UNISCI

const unisci = { voci: [], cambiata: false }; // voci: { voce, rot, pw, pagine, protetto }

// unisciInSospeso (ZP07-9): la lista di Unisci cambiata a mano (file aggiunti, ordine, rotazioni)
// e non ancora salvata: il nome da mostrare nella domanda, altrimenti "".
export function unisciInSospeso() {
  if (!unisci.cambiata || !unisci.voci.length) return "";
  return t(unisci.voci.length === 1 ? "unisciSospeso1" : "unisciSospeso", unisci.voci.length); // "Merge (1 file)", non "1 files"
}
async function lasciaUnisci() {
  const u = unisciInSospeso();
  if (u && !(await chiediPerdita(u))) return false;
  unisci.cambiata = false;
  segnalaAperti();
  return true;
}

async function aggiungiAUnisci(voci, pwNoto) {
  for (const v of voci) {
    if (!["pdf", "jpg", "png", "heic"].includes(v.tipo)) {
      await avvisa(t("e_formato") + "\n" + v.nome);
      continue;
    }
    const it = { voce: v, rot: 0, pw: pwNoto || "", pagine: 1, protetto: false };
    if (v.tipo === "pdf") {
      try {
        let inf = await go("goInfo", v.id, it.pw);
        it.protetto = inf.cifrato;
        let sbagliata = false;
        while (inf.servePassword && !inf.passwordGiusta) {
          const p = await chiediPassword(v.nome, sbagliata);
          if (p === null) { it.saltato = true; break; }
          inf = await go("goInfo", v.id, p);
          if (inf.passwordGiusta) it.pw = p;
          sbagliata = true;
        }
        if (it.saltato) continue;
        it.pagine = inf.pagine || 1;
        it.conPassword = !!inf.conPassword; // si apriva solo con la password (it.pw)
      } catch (e) {
        await avvisa(testoErrore(e) + "\n" + v.nome);
        continue;
      }
    }
    unisci.voci.push(it);
  }
  disegnaLista();
}

function icona(nome) {
  const p = {
    sx: '<path d="M3 12a9 9 0 1 0 3-6.7L3 8"/><path d="M3 3v5h5"/>',
    dx: '<path d="M21 12a9 9 0 1 1-3-6.7L21 8"/><path d="M21 3v5h-5"/>',
    x: '<path d="M18 6 6 18M6 6l12 12"/>',
    su: '<path d="m18 15-6-6-6 6"/>', giu: '<path d="m6 9 6 6 6-6"/>',
    man: '<circle cx="9" cy="6" r="1"/><circle cx="15" cy="6" r="1"/><circle cx="9" cy="12" r="1"/><circle cx="15" cy="12" r="1"/><circle cx="9" cy="18" r="1"/><circle cx="15" cy="18" r="1"/>',
  }[nome];
  return `<svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">${p}</svg>`;
}

const miniature = new Map(); // id -> elemento (canvas o img), per non ridisegnarle

function miniatura(it) {
  const id = it.voce.id;
  if (miniature.has(id)) return miniature.get(id);
  let el;
  if (it.voce.tipo === "pdf") {
    el = document.createElement("canvas");
    el.width = 1; el.height = 1;
    (async () => {
      try {
        const doc = await pdfjsLib.getDocument({ url: "/file/" + id, password: it.pw, ...OPZ_PDFJS }).promise;
        const pag = await doc.getPage(1);
        const v1 = pag.getViewport({ scale: 1 });
        const sc = 128 / Math.max(v1.width, v1.height);
        const vp = pag.getViewport({ scale: sc });
        el.width = Math.ceil(vp.width); el.height = Math.ceil(vp.height);
        await pag.render({ canvasContext: el.getContext("2d"), viewport: vp }).promise;
        chiudiDocPdf(doc);
      } catch { /* miniatura non disponibile */ }
    })();
  } else {
    el = document.createElement("img");
    el.alt = "";
    el.src = "/file/" + id;
    el.onerror = () => { el.replaceWith(Object.assign(document.createElement("b"), { textContent: it.voce.tipo.toUpperCase(), style: "color:#333" })); };
  }
  miniature.set(id, el);
  return el;
}

let trascinato = -1;

function disegnaLista() {
  const lista = $("#uLista");
  lista.innerHTML = "";
  unisci.voci.forEach((it, i) => {
    const r = document.createElement("div");
    r.className = "voce";
    r.draggable = true;
    const quante = it.voce.tipo === "pdf" ? (it.pagine === 1 ? t("pagine1") : t("pagineN", it.pagine)) : t("foto");
    r.innerHTML = `<span class="maniglia">${icona("man")}</span><div class="min"></div>
      <div class="testo"><b></b><small>${quante}${it.protetto ? `<span class="etic rossa">${t("protetto")}</span>` : ""}${it.rot ? `<span class="etic">${it.rot}°</span>` : ""}</small></div>
      <div class="azioni">
        <button class="icobtn" data-a="su" title="${t("su")}">${icona("su")}</button>
        <button class="icobtn" data-a="giu" title="${t("giu")}">${icona("giu")}</button>
        <button class="icobtn" data-a="sx" title="${t("girSx")}">${icona("sx")}</button>
        <button class="icobtn" data-a="dx" title="${t("girDx")}">${icona("dx")}</button>
        <button class="icobtn" data-a="x" title="${t("togli")}">${icona("x")}</button>
      </div>`;
    $("b", r).textContent = it.voce.nome;
    $("b", r).title = it.voce.nome; // ZP08-8
    const m = miniatura(it);
    m.style.transform = `rotate(${it.rot}deg)`;
    $(".min", r).appendChild(m);
    r.querySelectorAll("[data-a]").forEach(b => b.onclick = () => azioneVoce(i, b.dataset.a));
    r.addEventListener("dragstart", e => {
      trascinato = i;
      e.dataTransfer.setData("text/x-tasso", String(i));
      e.dataTransfer.effectAllowed = "move";
      r.classList.add("trascina");
    });
    r.addEventListener("dragend", () => { trascinato = -1; r.classList.remove("trascina"); });
    r.addEventListener("dragover", e => {
      if (trascinato < 0) return;
      e.preventDefault();
      r.classList.add("sopra");
    });
    r.addEventListener("dragleave", () => r.classList.remove("sopra"));
    r.addEventListener("drop", e => {
      if (trascinato < 0) return;
      e.preventDefault();
      e.stopPropagation();
      r.classList.remove("sopra");
      const [x] = unisci.voci.splice(trascinato, 1);
      unisci.voci.splice(i, 0, x);
      unisci.cambiata = true;
      trascinato = -1;
      disegnaLista();
    });
    lista.appendChild(r);
  });
  $("#uZona").textContent = unisci.voci.length === 1 ? t("unisciPochi") : t("unisciVuoto");
  $("#uZona").classList.toggle("hidden", unisci.voci.length > 1);
  $("#uSalva").disabled = unisci.voci.length === 0;
  segnalaAperti();
}

function azioneVoce(i, a) {
  const v = unisci.voci;
  if (a === "x") { miniature.delete(v[i].voce.id); v.splice(i, 1); }
  if (a === "su" && i > 0) [v[i - 1], v[i]] = [v[i], v[i - 1]];
  if (a === "giu" && i < v.length - 1) [v[i + 1], v[i]] = [v[i], v[i + 1]];
  if (a === "sx") v[i].rot = (v[i].rot + 270) % 360;
  if (a === "dx") v[i].rot = (v[i].rot + 90) % 360;
  unisci.cambiata = true;
  disegnaLista();
  // ctrl-17 B9: il fuoco resta sullo stesso tasto della voce, nella sua nuova posizione
  let j = i;
  if (a === "su") j = Math.max(0, i - 1);
  if (a === "giu") j = Math.min(v.length - 1, i + 1);
  if (a === "x") j = Math.min(i, v.length - 1);
  const riga = $$("#uLista .voce")[j];
  const tasto = riga && $(`[data-a="${a}"]`, riga);
  if (tasto) tasto.focus({ preventScroll: false });
}

export async function apriUnisci(voci, daDoc, pw) {
  if (!(await lasciaUnisci())) return;
  if (!daDoc) stato.ritorno = "home";
  unisci.voci = [];
  miniature.clear();
  vista("unisci");
  if (voci && voci.length) await aggiungiAUnisci(voci, pw);
  else disegnaLista();
}

$("#uAggiungi").onclick = async () => { const vv = await scegli(true, false, t("titoloApriMolti")); if (vv.length) { unisci.cambiata = true; await aggiungiAUnisci(vv); } };
$("#uSalva").onclick = async () => {
  if (!unisci.voci.length) return avvisa(t("unisciVuoto"));
  attesa(true);
  let r;
  try {
    r = await go("goUnisci", unisci.voci.map(it => ({ id: it.voce.id, rot: it.rot, pw: it.pw })));
  } catch (e) {
    attesa(false);
    return avvisaErrore(e, unisci.voci.map(it => it.voce.nome));
  }
  attesa(false);
  // Un file con password: la copia unita si aprirebbe senza. Propongo la stessa password.
  const conPw = unisci.voci.find(it => it.protetto && it.conPassword && it.pw);
  const conBlocchi = unisci.voci.find(it => it.protetto && !it.conPassword);
  const r0 = r;
  if (conPw) r = await proteggiCopia(r, conPw.voce.nome, conPw.pw, false);
  else if (conBlocchi) r = await proteggiCopia(r, conBlocchi.voce.nome, "", true);
  if (!r) { go("goDimentica", r0.id).catch(() => {}); return; } // password non rimessa e Annulla: non si salva
  if (await salva(r.id, nomeCon(unisci.voci[0].voce.nome, t("suffUnito")))) { unisci.cambiata = false; segnalaAperti(); }
  go("goDimentica", r.id).catch(() => {});
};

// ---------------------------------------------------------------- FIRMA

const firma = { alFine: null, voce: null, pw: "", doc: null, n: 0, pag: 1, elementi: [], sel: null, colore: "#1a3ea8", png: "", dimPag: null, conta: 0, modificata: false };

// firmaInSospeso: il nome del PDF se nella vista Firma ci sono elementi messi e non ancora salvati
// (per la X della finestra, documento.js nonSalvate); altrimenti "".
// ZP07-4: non dipende più dalla vista: conta finché non si salva o si sceglie di buttarla via.
export function firmaInSospeso() {
  if (!firma.modificata || !firma.elementi.length || !firma.voce) return "";
  return firma.nomeOrig || firma.voce.nome;
}
// lasciaFirma: prima di Indietro, «Cambia» o di un altro PDF nella Firma. true = si può andare.
async function lasciaFirma() {
  const f = firmaInSospeso();
  if (f && !(await chiediPerdita(f))) return false;
  firmaCambiata(false);
  return true;
}
function firmaCambiata(on = true) {
  firma.modificata = on;
  segnalaAperti();
}

// apriFirmaDaDocumento: la firma va sul documento aperto; alla fine il risultato torna lì.
export function apriFirmaDaDocumento(voce, pw, alFine) { return apriFirma(voce, pw, alFine); }

async function apriFirma(voce, pwNoto, alFine) {
  if (voce.tipo !== "pdf") return avvisa(t("e_non_pdf"), voce.nome);
  if (!(await lasciaFirma())) return;
  if (!alFine) stato.ritorno = "home";
  let pw = pwNoto || "";
  let inf;
  try {
    inf = await go("goInfo", voce.id, pw);
    let sbagliata = false;
    while (inf.servePassword && !inf.passwordGiusta) {
      const p = await chiediPassword(voce.nome, sbagliata);
      if (p === null) return;
      inf = await go("goInfo", voce.id, p);
      if (inf.passwordGiusta) pw = p;
      sbagliata = true;
    }
  } catch (e) { return avvisaErrore(e); }
  let doc;
  attesa(true, t("caricamento"));
  try {
    doc = await pdfjsLib.getDocument({ url: "/file/" + voce.id, password: pw, ...OPZ_PDFJS }).promise;
  } catch {
    // PDF rovinato: lo riparo prima (la firma andrà sulla copia riparata).
    try {
      const r = await go("goRipara", voce.id, pw);
      r.nome = voce.nome;
      voce = r;
      pw = "";
      doc = await pdfjsLib.getDocument({ url: "/file/" + voce.id, ...OPZ_PDFJS }).promise;
    } catch (e2) {
      attesa(false);
      return avvisa(t("nonRiparabile"));
    }
  } finally { attesa(false); }
  if (firma.doc) chiudiDocPdf(firma.doc);
  Object.assign(firma, { voce, pw, doc, n: doc.numPages, pag: 1, elementi: [], sel: null, alFine: alFine || null,
    protetto: !!(inf && inf.cifrato), pwApertura: inf && inf.conPassword ? pw : "", nomeOrig: voce.nome, modificata: false });
  // Firma digitale (PAdES) già presente: con la firma disegnata la copia non la avrà più valida.
  $("#fAvvisoDig").classList.toggle("hidden", !(inf && inf.firmatoDigitalmente));
  $("#fSalva").textContent = t(alFine ? "firmaApplica" : "firmaSalva");
  $("#fCambia").classList.toggle("hidden", !!alFine);
  $("#fNome").textContent = voce.nome;
  $("#fNome").title = voce.nome;
  vista("firma");
  if (!firma.png && firmaSalvataEsiste) {
    try { const p = await go("goCaricaFirma"); if (p) impostaFirma(p); } catch { /* */ }
  }
  aggiornaAnteprimaFirma();
  await disegnaPagina();
}

function aggiornaNavPagina() {
  $("#fPagNum").textContent = t("pagina", firma.pag, firma.n);
  $("#fPrec").disabled = firma.pag <= 1;
  $("#fSucc").disabled = firma.pag >= firma.n;
}

let rendering = null;
async function disegnaPagina() {
  aggiornaNavPagina();
  const pag = await firma.doc.getPage(firma.pag);
  const v1 = pag.getViewport({ scale: 1 }); // in punti, già girata come si vede
  firma.dimPag = { w: v1.width, h: v1.height };
  const scena = $("#fScena");
  const maxW = Math.max(300, scena.clientWidth - 60), maxH = Math.max(300, scena.clientHeight - 90);
  /* adatta all'altezza, ma su schermi piccoli mai sotto il 100% se la larghezza c'è: si scorre (gra331-19) */
  const scW = maxW / v1.width;
  const sc = Math.min(scW, 2.2, Math.max(maxH / v1.height, Math.min(1, scW)));
  const dpr = window.devicePixelRatio || 1;
  const vp = pag.getViewport({ scale: sc * dpr });
  const c = $("#fCanvas");
  const tmp = document.createElement("canvas");
  tmp.width = Math.floor(vp.width); tmp.height = Math.floor(vp.height);
  if (rendering) { try { rendering.cancel(); } catch { /* */ } }
  const r = rendering = pag.render({ canvasContext: tmp.getContext("2d"), viewport: vp });
  /* annullato: arriva il disegno nuovo; un errore vero (pagina rovinata) aggiorna lo stesso numero e frecce (sw331-15) */
  try { await r.promise; } catch (e) { if (!e || e.name === "RenderingCancelledException" || rendering !== r) return; }
  if (rendering === r) rendering = null;
  c.width = tmp.width; c.height = tmp.height;
  c.style.width = Math.floor(v1.width * sc) + "px";
  c.style.height = Math.floor(v1.height * sc) + "px";
  c.getContext("2d").drawImage(tmp, 0, 0);
  disegnaElementi();
}

$("#fPrec").onclick = () => { if (firma.pag > 1) { firma.pag--; disegnaPagina(); } };
$("#fSucc").onclick = () => { if (firma.pag < firma.n) { firma.pag++; disegnaPagina(); } };
let attesaResizeF = 0;
window.addEventListener("resize", () => { clearTimeout(attesaResizeF); attesaResizeF = setTimeout(() => { if (stato.vista === "firma" && firma.doc) disegnaPagina(); }, 120); });

function disegnaElementi() {
  const fo = $("#fFoglio");
  $$(".el", fo).forEach(e => e.remove());
  for (const el of firma.elementi) {
    if (!el.tutte && el.pagina !== firma.pag) continue;
    const d = document.createElement("div");
    d.className = "el" + (firma.sel === el ? " sel" : "");
    Object.assign(d.style, { left: el.x * 100 + "%", top: el.y * 100 + "%", width: el.l * 100 + "%", height: el.a * 100 + "%" });
    const img = document.createElement("img");
    img.src = el.png;
    img.alt = "";
    d.appendChild(img);
    const ang = document.createElement("div");
    ang.className = "ang";
    d.appendChild(ang);
    const x = document.createElement("button");
    x.className = "x";
    x.textContent = "✕";
    x.title = t("elimina");
    x.setAttribute("aria-label", t("elimina")); // non "moltiplicazione" (giro 3, P4)
    x.onpointerdown = e => e.stopPropagation();
    x.onclick = () => eliminaElemento(el);
    d.appendChild(x);
    trascinabile(d, el, ang);
    fo.appendChild(d);
  }
  const sel = firma.sel;
  $("#fTutteRiga").classList.toggle("hidden", !sel || firma.n < 2);
  if (sel) $("#fTutte").checked = !!sel.tutte;
}

function seleziona(el) {
  firma.sel = el;
  disegnaElementi();
}

function eliminaElemento(el) {
  firma.elementi = firma.elementi.filter(e => e !== el);
  if (firma.sel === el) firma.sel = null;
  disegnaElementi();
  firmaCambiata();
}

function trascinabile(div, el, ang) {
  div.addEventListener("pointerdown", e => {
    if (e.button !== 0) return;
    e.preventDefault();
    const fo = $("#fFoglio").getBoundingClientRect();
    const ridimensiona = e.target === ang;
    const x0 = e.clientX, y0 = e.clientY;
    const s = { x: el.x, y: el.y, l: el.l, a: el.a };
    const rapporto = s.a / s.l;
    if (firma.sel !== el) { firma.sel = el; $$(".el").forEach(d => d.classList.remove("sel")); div.classList.add("sel"); $("#fTutteRiga").classList.toggle("hidden", firma.n < 2); $("#fTutte").checked = !!el.tutte; }
    div.setPointerCapture(e.pointerId);
    const muovi = ev => {
      const dx = (ev.clientX - x0) / fo.width, dy = (ev.clientY - y0) / fo.height;
      if (ridimensiona) {
        let l = Math.max(0.02, Math.min(1 - s.x, s.l + dx));
        let a = l * rapporto;
        if (s.y + a > 1) { a = 1 - s.y; l = a / rapporto; }
        el.l = l; el.a = a;
      } else {
        el.x = Math.max(0, Math.min(1 - el.l, s.x + dx));
        el.y = Math.max(0, Math.min(1 - el.a, s.y + dy));
      }
      Object.assign(div.style, { left: el.x * 100 + "%", top: el.y * 100 + "%", width: el.l * 100 + "%", height: el.a * 100 + "%" });
      if (!firma.modificata) firmaCambiata();
    };
    const fine = () => { div.removeEventListener("pointermove", muovi); div.removeEventListener("pointerup", fine); div.removeEventListener("pointercancel", fine); };
    div.addEventListener("pointermove", muovi);
    div.addEventListener("pointerup", fine);
    div.addEventListener("pointercancel", fine);
  });
}

$("#fFoglio").addEventListener("pointerdown", e => { if (e.target.id === "fCanvas" && firma.sel) seleziona(null); });
document.addEventListener("keydown", e => {
  if (stato.vista !== "firma" || !firma.sel) return;
  if (document.activeElement && /INPUT|TEXTAREA/.test(document.activeElement.tagName)) return;
  if ($(".velo.on")) return;
  if (e.key === "Delete" || e.key === "Backspace") { e.preventDefault(); eliminaElemento(firma.sel); }
});
$("#fTutte").onchange = () => { if (firma.sel) { firma.sel.tutte = $("#fTutte").checked; if (!firma.sel.tutte) firma.sel.pagina = firma.pag; disegnaElementi(); firmaCambiata(); } };

// dimensioni dell'immagine PNG (anche per documento.js)
export const misuraImg = src => new Promise((ok, ko) => { const i = new Image(); i.onload = () => ok({ w: i.naturalWidth, h: i.naturalHeight }); i.onerror = ko; i.src = src; });

// aggiungiElemento: larghezza in punti della pagina; l'altezza segue le proporzioni dell'immagine.
async function aggiungiElemento(tipo, png, larghezzaPt, extra = {}) {
  const { w, h } = await misuraImg(png);
  const P = firma.dimPag;
  let l = Math.min(0.9, larghezzaPt / P.w);
  let a = l * (h / w) * (P.w / P.h);
  if (a > 0.5) { a = 0.5; l = a / ((h / w) * (P.w / P.h)); }
  // Gli elementi nuovi si mettono un po' più in basso uno dell'altro, per non coprirsi.
  const k = firma.elementi.filter(e => e.tutte || e.pagina === firma.pag).length % 6;
  const x = Math.max(0, Math.min(1 - l, 0.5 - l / 2 + k * 0.02));
  const y = Math.max(0, Math.min(1 - a, 0.35 - a / 2 + k * 0.09));
  const el = { id: ++firma.conta, tipo, png, pagina: firma.pag, tutte: false, x, y, l, a, ...extra };
  firma.elementi.push(el);
  seleziona(el);
  firmaCambiata();
}

// PNG di un testo (data o testo libero), disegnato in alta risoluzione con il carattere del programma.
export async function pngTesto(testo, colore) {
  await document.fonts.load("64px TassoOnest");
  const fs = 96;
  const c = document.createElement("canvas");
  const x = c.getContext("2d");
  x.font = `600 ${fs}px TassoOnest, "Segoe UI", sans-serif`;
  const w = Math.ceil(x.measureText(testo).width) + 16;
  c.width = Math.max(8, w); c.height = Math.ceil(fs * 1.3);
  x.font = `600 ${fs}px TassoOnest, "Segoe UI", sans-serif`;
  x.fillStyle = colore;
  x.textBaseline = "middle";
  x.fillText(testo, 8, c.height / 2);
  return c.toDataURL("image/png");
}

function pngSpunta(colore) {
  const c = document.createElement("canvas");
  c.width = c.height = 160;
  const x = c.getContext("2d");
  x.strokeStyle = colore;
  x.lineWidth = 22;
  x.lineCap = "round";
  x.lineJoin = "round";
  x.beginPath();
  x.moveTo(26, 86); x.lineTo(64, 124); x.lineTo(136, 36);
  x.stroke();
  return c.toDataURL("image/png");
}

export function oggi() {
  try { return new Intl.DateTimeFormat(lingua === "en" ? "en-GB" : lingua, { day: "2-digit", month: "2-digit", year: "numeric" }).format(new Date()); }
  catch { return new Date().toLocaleDateString(); }
}

$("#fData").onclick = async () => { const s = oggi(); await aggiungiElemento("data", await pngTesto(s, firma.colore), 80, { testo: s }); };
$("#fTesto").onclick = async () => {
  const s = await chiediTesto();
  if (s) await aggiungiElemento("testo", await pngTesto(s, firma.colore), Math.min(400, 7 * s.length + 20), { testo: s });
};
$("#fSpunta").onclick = async () => aggiungiElemento("spunta", pngSpunta(firma.colore), 22);
$("#fUsa").onclick = async () => {
  if (!firma.png) return creaFirma(true);
  await aggiungiElemento("firma", firma.png, 170);
};
$("#fCrea").onclick = () => creaFirma(false);
$("#fCambia").onclick = async () => { const vv = await scegli(false, true, t("titoloApri")); if (vv.length) apriFirma(vv[0]); };
$$("#fColori button").forEach(b => b.onclick = async () => {
  firma.colore = b.dataset.c;
  $$("#fColori button").forEach(x => x.classList.toggle("on", x === b));
  const el = firma.sel;
  if (el && (el.tipo === "data" || el.tipo === "testo")) { el.png = await pngTesto(el.testo, firma.colore); disegnaElementi(); firmaCambiata(); }
  if (el && el.tipo === "spunta") { el.png = pngSpunta(firma.colore); disegnaElementi(); firmaCambiata(); }
});

$("#fSalva").onclick = async () => {
  if (!firma.elementi.length) return avvisa(t("nessunElemento"));
  // ZP06-3: «su tutte le pagine» con la larghezza in punti della pagina dove è stata messa.
  const larghezze = {};
  for (const e of firma.elementi) if (e.tutte && !larghezze[e.pagina]) { try { larghezze[e.pagina] = (await firma.doc.getPage(e.pagina)).getViewport({ scale: 1 }).width; } catch { /* */ } }
  const timbri = firma.elementi.map(e => ({ pagina: e.tutte ? 0 : e.pagina, x: e.x, y: e.y, l: e.l, a: e.a, png: e.png, lpt: e.tutte && larghezze[e.pagina] ? e.l * larghezze[e.pagina] : 0 }));
  attesa(true);
  let r;
  try { r = await go("goFirma", firma.voce.id, firma.pw, timbri); }
  catch (e) { attesa(false); return avvisaErrore(e); }
  attesa(false);
  // Dal documento: la firma diventa una versione della scheda (lì la X chiede già, se non è salvata).
  if (firma.alFine) { const f = firma.alFine; firma.alFine = null; firmaCambiata(false); return f(r); }
  const r0 = r;
  if (firma.protetto) r = await proteggiCopia(r, firma.nomeOrig || firma.voce.nome, firma.pwApertura, !firma.pwApertura);
  if (!r) { go("goDimentica", r0.id).catch(() => {}); return; } // password non rimessa e Annulla: non si salva
  if (await salva(r.id, nomeCon(firma.voce.nome, t("suffFirmato")))) firmaCambiata(false);
  go("goDimentica", r.id).catch(() => {});
};

function impostaFirma(png) {
  firma.png = png;
  aggiornaAnteprimaFirma();
}

function aggiornaAnteprimaFirma() {
  const a = $("#fAnteprima");
  a.innerHTML = "";
  if (firma.png) { const i = new Image(); i.src = firma.png; i.alt = ""; a.appendChild(i); }
  a.classList.toggle("hidden", !firma.png);
}

// ---- creazione della firma (disegnata, scritta, da foto)

let schedaFirma = "disegna";
let tratti = [];
let fotoSorgente = null;

function mostraScheda(n) {
  schedaFirma = n;
  $$("[data-scheda]").forEach(b => b.classList.toggle("on", b.dataset.scheda === n));
  $$("[data-pannello]").forEach(p => p.classList.toggle("hidden", p.dataset.pannello !== n));
  if (n === "disegna") preparaTavola();
}
$$("[data-scheda]").forEach(b => b.onclick = () => mostraScheda(b.dataset.scheda));

function preparaTavola() {
  const c = $("#tavola");
  const r = c.getBoundingClientRect();
  const dpr = window.devicePixelRatio || 1;
  c.width = Math.max(10, Math.round(r.width * dpr));
  c.height = Math.max(10, Math.round(r.height * dpr));
  ridisegnaTavola();
}

function ridisegnaTavola() {
  const c = $("#tavola"), x = c.getContext("2d");
  x.clearRect(0, 0, c.width, c.height);
  const dpr = window.devicePixelRatio || 1;
  x.strokeStyle = firma.colore;
  x.lineCap = "round"; x.lineJoin = "round";
  for (const tr of tratti) {
    if (!tr.length) continue;
    x.beginPath();
    x.moveTo(tr[0].x * c.width, tr[0].y * c.height);
    for (let i = 1; i < tr.length; i++) {
      const p = tr[i - 1], q = tr[i];
      x.lineWidth = Math.max(1.2, 3.2 * (q.p || 0.5) * 1.6) * dpr;
      x.quadraticCurveTo(p.x * c.width, p.y * c.height, (p.x + q.x) / 2 * c.width, (p.y + q.y) / 2 * c.height);
    }
    x.stroke();
    if (tr.length === 1) { x.beginPath(); x.arc(tr[0].x * c.width, tr[0].y * c.height, 2 * dpr, 0, 7); x.fillStyle = firma.colore; x.fill(); }
  }
}

(() => {
  const c = $("#tavola");
  let attivo = null;
  c.addEventListener("pointerdown", e => {
    e.preventDefault();
    c.setPointerCapture(e.pointerId);
    const r = c.getBoundingClientRect();
    attivo = [{ x: (e.clientX - r.left) / r.width, y: (e.clientY - r.top) / r.height, p: e.pressure || 0.5 }];
    tratti.push(attivo);
    ridisegnaTavola();
  });
  c.addEventListener("pointermove", e => {
    if (!attivo) return;
    const r = c.getBoundingClientRect();
    attivo.push({ x: (e.clientX - r.left) / r.width, y: (e.clientY - r.top) / r.height, p: e.pressure || 0.5 });
    ridisegnaTavola();
  });
  const fine = () => { attivo = null; };
  c.addEventListener("pointerup", fine);
  c.addEventListener("pointercancel", fine);
})();

$("#tCancella").onclick = () => { tratti = []; ridisegnaTavola(); };

// ritaglia: toglie i bordi trasparenti attorno alla firma (con un piccolo margine).
function ritaglia(c) {
  const x = c.getContext("2d");
  const { data, width: w, height: h } = x.getImageData(0, 0, c.width, c.height);
  let x0 = w, y0 = h, x1 = -1, y1 = -1;
  for (let y = 0; y < h; y++) for (let i = 0; i < w; i++) {
    if (data[(y * w + i) * 4 + 3] > 8) { if (i < x0) x0 = i; if (i > x1) x1 = i; if (y < y0) y0 = y; if (y > y1) y1 = y; }
  }
  if (x1 < 0) return null;
  const m = Math.round(Math.max(w, h) * 0.02);
  x0 = Math.max(0, x0 - m); y0 = Math.max(0, y0 - m); x1 = Math.min(w - 1, x1 + m); y1 = Math.min(h - 1, y1 + m);
  const o = document.createElement("canvas");
  o.width = x1 - x0 + 1; o.height = y1 - y0 + 1;
  o.getContext("2d").drawImage(c, x0, y0, o.width, o.height, 0, 0, o.width, o.height);
  return o.toDataURL("image/png");
}

function firmaScritta() {
  const s = $("#tNome").value.trim();
  if (!s) return null;
  const c = document.createElement("canvas");
  const x = c.getContext("2d");
  const fs = 140;
  x.font = `600 ${fs}px TassoMano`;
  c.width = Math.ceil(x.measureText(s).width + fs);
  c.height = Math.ceil(fs * 1.8);
  x.font = `600 ${fs}px TassoMano`;
  x.fillStyle = firma.colore;
  x.textBaseline = "middle";
  x.fillText(s, fs / 2, c.height / 2);
  return ritaglia(c);
}

$("#tNome").addEventListener("input", () => {
  const e = $("#scrittaNome");
  e.textContent = $("#tNome").value;
  e.style.fontSize = "44px";
  if (e.scrollWidth > e.clientWidth) e.style.fontSize = Math.max(16, Math.floor(44 * (e.clientWidth - 32) / (e.scrollWidth - 32))) + "px";
});

function fotoSenzaSfondo() {
  if (!fotoSorgente) return null;
  const img = fotoSorgente;
  const sc = Math.min(1, 1600 / Math.max(img.naturalWidth, img.naturalHeight));
  const c = document.createElement("canvas");
  c.width = Math.max(1, Math.round(img.naturalWidth * sc)); c.height = Math.max(1, Math.round(img.naturalHeight * sc));
  const x = c.getContext("2d");
  x.drawImage(img, 0, 0, c.width, c.height);
  const d = x.getImageData(0, 0, c.width, c.height);
  const soglia = +$("#tSoglia").value;
  const morbido = Math.max(10, soglia * 0.35);
  const p = d.data;
  for (let i = 0; i < p.length; i += 4) {
    const lum = 0.299 * p[i] + 0.587 * p[i + 1] + 0.114 * p[i + 2];
    // più chiaro della soglia = sfondo (trasparente); vicino alla soglia = bordo morbido
    const alfa = Math.max(0, Math.min(1, (soglia - lum) / morbido));
    p[i + 3] = Math.round(p[i + 3] * alfa);
  }
  x.putImageData(d, 0, 0);
  return ritaglia(c);
}

function aggiornaFotoAnteprima() {
  const a = $("#fotoAnteprima");
  a.innerHTML = "";
  const png = fotoSenzaSfondo();
  if (png) { const i = new Image(); i.src = png; a.appendChild(i); }
}

$("#tFotoScegli").onclick = () => $("#tFotoFile").click();
$("#tFotoFile").onchange = () => {
  const f = $("#tFotoFile").files[0];
  if (!f) return;
  const url = URL.createObjectURL(f);
  const img = new Image();
  img.onload = () => { fotoSorgente = img; aggiornaFotoAnteprima(); };
  img.onerror = () => avvisa(t("e_foto"));
  img.src = url;
};
$("#tSoglia").oninput = () => aggiornaFotoAnteprima();

let poiMetti = false;
function creaFirma(metti) {
  poiMetti = metti;
  tratti = [];
  $("#tRicorda").checked = firmaSalvataEsiste;
  $("#tDimentica").classList.toggle("hidden", !firmaSalvataEsiste);
  finestra("dFirma", true);
  mostraScheda(schedaFirma);
}

$("#tNo").onclick = () => finestra("dFirma", false);
$("#tDimentica").onclick = async () => {
  try { await go("goCancellaFirma"); firmaSalvataEsiste = false; $("#tDimentica").classList.add("hidden"); $("#tRicorda").checked = false; }
  catch (e) { avvisaErrore(e); }
};
$("#tOk").onclick = async () => {
  let png = null;
  if (schedaFirma === "disegna") png = ritaglia($("#tavola"));
  if (schedaFirma === "scrivi") { await document.fonts.load("64px TassoMano"); png = firmaScritta(); }
  if (schedaFirma === "foto") png = fotoSenzaSfondo();
  if (!png) return avvisa(t("firmaVuota"));
  finestra("dFirma", false);
  impostaFirma(png);
  try {
    // ZP06-6: senza la spunta la firma salvata resta com'è: si cancella solo con «Dimentica».
    if ($("#tRicorda").checked) { await go("goSalvaFirma", png); firmaSalvataEsiste = true; }
  } catch (e) { avvisaErrore(e); }
  if (poiMetti && firma.doc) await aggiungiElemento("firma", png, 170);
};

// ---------------------------------------------------------------- SBLOCCA

const sblocca = { voce: null, info: null };

export async function apriSblocca(voce, daDoc) {
  if (voce.tipo !== "pdf") return avvisa(t("e_non_pdf"));
  if (!daDoc) stato.ritorno = "home";
  try {
    attesa(true);
    sblocca.info = await go("goInfo", voce.id, "");
  } catch (e) {
    return avvisaErrore(e);
  } finally { attesa(false); }
  sblocca.voce = voce;
  $("#sNome").textContent = voce.nome;
  $("#sNome").title = voce.nome;
  $("#sPw").value = "";
  $("#sConferma").checked = false;
  $("#sErrore").classList.add("hidden");
  vista("sblocca");
  aggiornaSblocca();
  if (sblocca.info.servePassword) setTimeout(() => $("#sPw").focus(), 50);
}

function aggiornaSblocca() {
  const inf = sblocca.info;
  if (!inf) return;
  let s = t("haBlocchi");
  if (!inf.cifrato) s = t("nonProtetto");
  else if (inf.servePassword) s = t("serveLaPassword");
  // Modo A: per togliere i blocchi serve la password del proprietario (il campo compare anche
  // se il PDF si apre senza password). Modo B: spunta obbligatoria.
  const serveCampo = inf.servePassword || (modoSblocco === "A" && inf.bloccato);
  if (modoSblocco === "A" && inf.bloccato && !inf.servePassword) s += " " + t("serveProprietario");
  $("#sStato").textContent = s;
  $("#sCampo").classList.toggle("hidden", !serveCampo);
  $("#sConfermaRiga").classList.toggle("hidden", modoSblocco !== "B" || !inf.cifrato);
  $("#sVai").disabled = !inf.cifrato || (modoSblocco === "B" && !$("#sConferma").checked);
}
$("#sConferma").onchange = () => aggiornaSblocca();

$("#sMostra").onclick = () => { const i = $("#sPw"); i.type = i.type === "password" ? "text" : "password"; };
$("#sAltro").onclick = async () => { const vv = await scegli(false, true, t("titoloApri")); if (vv.length) apriSblocca(vv[0]); };
$("#sPw").addEventListener("keydown", e => { if (e.key === "Enter") $("#sVai").click(); });
$("#sVai").onclick = async () => {
  if (!sblocca.voce) return;
  $("#sErrore").classList.add("hidden");
  attesa(true);
  let r;
  const inf = sblocca.info;
  const conPw = inf.servePassword || (modoSblocco === "A" && inf.bloccato);
  try { r = await go("goSblocca", sblocca.voce.id, conPw ? $("#sPw").value : "", $("#sConferma").checked); }
  catch (e) {
    attesa(false);
    $("#sErrore").textContent = e.codice === "password" ? t("pwSbagliata") : e.codice === "password_proprietario" ? t("serveProprietario") : testoErrore(e);
    $("#sErrore").classList.remove("hidden");
    return;
  }
  attesa(false);
  await salva(r.id, nomeCon(sblocca.voce.nome, t("suffSbloccato")));
  go("goDimentica", r.id).catch(() => {});
};

// ---------------------------------------------------------------- home, trascinamento, tasti

$("#hApri").onclick = apriDaDialogo;
$("#hUnisci").onclick = async () => { const vv = await scegli(true, false, t("titoloApriMolti")); if (vv.length) apriUnisci(vv); };
$("#hFirma").onclick = async () => { const vv = await scegli(false, true, t("titoloApri")); if (vv.length) apriFirma(vv[0]); };
$("#hSblocca").onclick = async () => { const vv = await scegli(false, true, t("titoloApri")); if (vv.length) apriSblocca(vv[0]); };

// azione: cosa fare con dei file (da una scheda della schermata iniziale, dal menu del tasto destro...).
async function azione(nome, voci) {
  const pdf = voci.filter(v => v.tipo === "pdf");
  const ok = voci.filter(v => ["pdf", "jpg", "png", "heic"].includes(v.tipo));
  if (!ok.length) return avvisa(t("e_formato"));
  switch (nome) {
    case "unisci": return apriUnisci(ok);
    case "firma": return pdf.length ? apriFirma(pdf[0]) : avvisa(t("e_non_pdf"));
    case "sblocca": return pdf.length ? apriSblocca(pdf[0]) : avvisa(t("e_non_pdf"));
    case "comprimi":
      if (!pdf.length) return avvisa(t("e_non_pdf"));
      await apriDocumenti(pdf);
      return __doc.usaStrumento("comprimi");
    case "apri":
      if (!pdf.length) return apriUnisci(ok);
      await apriDocumenti(pdf);
      return;
    default:
      if (pdf.length && pdf.length === ok.length) { await apriDocumenti(pdf); return; }
      return apriUnisci(ok);
  }
}

// ZP07-7: il tipo si guarda dal primo pezzo, prima di caricare tutto: un video trascinato per
// sbaglio non finisce in memoria. Se qualcosa va storto, quello già caricato si libera.
const TIPI_OK = ["pdf", "jpg", "png", "heic"];
async function caricaTrascinati(files) {
  const voci = [];
  attesa(true, t("caricamento"));
  try {
    for (const f of files) {
      const testa = new Uint8Array(await f.slice(0, 1024).arrayBuffer());
      if (!TIPI_OK.includes(await go("goTipoFile", base64DaBytes(testa), f.name))) continue;
      const v = await caricaFile(f);
      v.trascinato = true; // in memoria: si libera quando la scheda si chiude
      voci.push(v);
    }
  } catch (e) {
    attesa(false);
    for (const v of voci) go("goDimentica", v.id).catch(() => { });
    avvisaErrore(e);
    return null;
  }
  attesa(false);
  return voci;
}

async function gestisciFileTrascinati(files, sullaScheda) {
  if (!files.length) return;
  const voci = await caricaTrascinati(files);
  if (!voci) return;
  const ok = voci.filter(v => TIPI_OK.includes(v.tipo));
  for (const v of voci) if (!ok.includes(v)) go("goDimentica", v.id).catch(() => { });
  if (!ok.length) return avvisa(t("e_formato"));
  const pdf = ok.filter(v => v.tipo === "pdf");
  switch (stato.vista) {
    case "unisci": unisci.cambiata = true; return aggiungiAUnisci(ok);
    case "firma":
      if (!pdf.length) return avvisa(t("e_non_pdf"));
      // F16-10: la firma aperta da un documento torna in quella scheda: un altro PDF non va mescolato.
      if (firma.alFine) return avvisa(t("firmaAltroPdf", firma.voce ? firma.voce.nome : ""));
      return apriFirma(pdf[0], "");
    case "sblocca": return pdf.length ? apriSblocca(pdf[0], stato.ritorno === "doc") : avvisa(t("e_non_pdf"));
    case "doc": return azione("auto", ok);
    default: return azione(sullaScheda || "auto", ok);
  }
}

// Trascinando dei file sulla schermata iniziale, la scheda sotto il cursore si illumina nel suo
// colore: rilasciando lì parte quella azione.
let contaTrascina = 0;
const conFile = e => e.dataTransfer && [...e.dataTransfer.types].includes("Files");
const schedaSotto = e => (stato.vista === "home" && e.target && e.target.closest) ? e.target.closest(".scheda[data-azione]") : null;
function illumina(sch) { $$(".scheda[data-azione]").forEach(x => x.classList.toggle("bersaglio", x === sch)); }
window.addEventListener("dragenter", e => { if (conFile(e)) { contaTrascina++; $("#trascinaVelo").classList.add("on"); illumina(schedaSotto(e)); } });
window.addEventListener("dragleave", e => { if (conFile(e) && --contaTrascina <= 0) { contaTrascina = 0; $("#trascinaVelo").classList.remove("on"); illumina(null); } });
window.addEventListener("dragover", e => {
  e.preventDefault();
  if (conFile(e)) { const sch = schedaSotto(e); illumina(sch); if (e.dataTransfer) e.dataTransfer.dropEffect = "copy"; }
});
window.addEventListener("drop", e => {
  e.preventDefault();
  const sch = schedaSotto(e);
  contaTrascina = 0;
  $("#trascinaVelo").classList.remove("on");
  illumina(null);
  if (conFile(e) && e.dataTransfer.files.length) gestisciFileTrascinati([...e.dataTransfer.files], sch ? sch.dataset.azione : "");
});

document.addEventListener("keydown", e => {
  // ZP08-12: Esc in Unisci, Firma e Sblocca = «Indietro» (che chiede, se c'è lavoro da perdere)
  if (e.key === "Escape" && ["unisci", "firma", "sblocca"].includes(stato.vista) && !$(".velo.on") && !$("#nomeMod").classList.contains("on")) {
    const a = document.activeElement;
    if (a && /INPUT|TEXTAREA|SELECT/.test(a.tagName)) return;
    const b = $(`#v-${stato.vista} [data-indietro]`);
    if (b) { e.preventDefault(); b.click(); }
    return;
  }
  if (!(e.ctrlKey || e.metaKey)) return;
  if (e.key.toLowerCase() === "o") { e.preventDefault(); apriDaDialogo(); }
});
// Nessuna navigazione indietro con il tasto o il mouse.
window.addEventListener("keydown", e => { if (e.altKey && (e.key === "ArrowLeft" || e.key === "ArrowRight")) e.preventDefault(); });
window.open = () => null;

$("#toastX").onclick = () => $("#toast").classList.remove("on");
$("#toastMostra").onclick = () => { if (ultimoSalvato) go("goMostra", ultimoSalvato).catch(() => {}); };
// Informazioni, con la riga degli aggiornamenti: li gestisce Tasso (Tasso PDF non usa internet).
$("#btnInfo").onclick = async () => {
  const r = await chiedi("Tasso PDF " + versione, t("infoTesto", versione) + "\n\n" + t("aggVersione", versione) + "\n\n" + t("infoSicurezza") + "\n\n" + t("infoComponenti"),
    [[t("aggControlla"), "agg", false], [t("ok"), true, true]], true);
  if (r !== "agg") return;
  const esito = await go("goControllaAggiornamenti").catch(() => "errore");
  if (esito === "errore") { avvisa(t("aggNonAperto"), t("aggTitolo")); return; }
  if (esito !== "nessuno") return;
  if ((await chiedi(t("aggTitolo"), t("aggSenzaTasso"), [[t("annulla"), false, false], [t("aggApriPagina"), true, true]])) === true) go("goPaginaVersioni").catch(() => {});
};

// ---------------------------------------------------------------- avvio

let nomeUtente = ""; // "Il tuo nome" (vedi più sotto)

(async function avvio() {
  const box = $("#lingue");
  LINGUE.forEach(l => {
    const b = document.createElement("button");
    b.textContent = l.toUpperCase();
    b.dataset.l = l;
    b.onclick = () => { lingua = l; applicaLingua(); go("goLingua", l).catch(() => {}); };
    box.appendChild(b);
  });
  try {
    const a = await go("goAvvio");
    lingua = LINGUE.includes(a.lingua) ? a.lingua : "en";
    versione = a.versione || "";
    firmaSalvataEsiste = !!a.firma;
    if (a.sblocco === "A" || a.sblocco === "B") modoSblocco = a.sblocco;
    $("#hMenu").classList.toggle("hidden", !a.windows);
    $("#hMenuIn").checked = !!a.menu;
    nomeUtente = typeof a.nome === "string" ? a.nome : ""; // "Il tuo nome"
  } catch { /* */ }
  /* un errore nell'avvio non lascia la finestra vuota per sempre (sw331-15) */
  try { initDocumento(); applicaLingua(); } catch (e) { console.error(e); }
  document.documentElement.classList.add("pronta");
  window.__tassoPronto = true;
  // File dell'avvio (doppio clic su un PDF, menu del tasto destro) e quelli che arrivano dopo da
  // un'altra copia del programma, anche molto dopo (ZP07-5): Go chiama window.tassoArrivati.
  window.tassoArrivati = prendiArrivati;
  await prendiArrivati();
})();

let prendendo = false, ancora = false, ultimoUnisci = 0;
async function prendiArrivati() {
  if (prendendo) { ancora = true; return; }
  prendendo = true;
  try {
    do {
      ancora = false;
      for (;;) {
        let fa = null;
        try { fa = await go("goFileAvvio"); } catch { break; }
        if (!fa || !fa.file || !fa.file.length) break;
        const modo = fa.modo || "apri";
        // Dal tasto destro con più file Windows avvia una copia per file: arrivano a pezzi.
        if (modo === "unisci" && stato.vista === "unisci" && Date.now() - ultimoUnisci < 3000) await aggiungiAUnisci(fa.file);
        else await azione(modo, fa.file);
        if (modo === "unisci") ultimoUnisci = Date.now();
      }
    } while (ancora);
  } finally { prendendo = false; }
}

$("#hMenuIn").onchange = async () => {
  const on = $("#hMenuIn").checked;
  try { $("#hMenuIn").checked = await go("goImpostaMenu", on); if (on) avvisa(t("menuFatto")); }
  catch (e) { $("#hMenuIn").checked = !on; avvisaErrore(e); }
};

// ---------------------------------------------------------------- "Il tuo nome" (Ecosistema Tasso 3.2)
// Lo stesso nome di Tasso e Tasso Zip (HKCU\Software\Tasso\Nome, nome_utente.go), solo sul PC.
// Sulla pagina entra sempre con textContent. Le regole sono quelle di nome/nome.go.
/* ==== REGOLE DEL NOME: INIZIO ====
   Uguali, carattere per carattere, nelle pagine di Tasso, installatore, Tasso Zip e Tasso PDF, e
   uguali alle regole in Go (Controlla). Stessi elenchi espliciti di blocchi e di caratteri invisibili,
   così la pagina e Go danno lo stesso esito anche con versioni diverse di Unicode (3.2: tutte le
   scritture delle lingue vive, con tamil, bengali, etiope, 々...; contano come accenti, al massimo 3,
   solo i segni sopra o sotto la lettera, non le vocali che occupano posto). */
const NOME_MIN = 2, NOME_MAX = 20, NOME_MAX_ACCENTI = 3;
const NOME_BLOCCHI = [
  [0x0030, 0x0039], [0x0041, 0x005A], [0x0061, 0x007A], [0x00C0, 0x036F], [0x0370, 0x03FF],
  [0x0400, 0x052F], [0x0531, 0x058F], [0x0591, 0x05FF], [0x0600, 0x07FF], [0x08A0, 0x08FF],
  [0x0900, 0x0C5B], [0x0C5D, 0x0CDB], [0x0CDD, 0x0DFF], [0x0E00, 0x10FF], [0x1200, 0x167F],
  [0x1700, 0x19DF], [0x1A00, 0x1AAF], [0x1B00, 0x1C7F], [0x1C90, 0x1CBF], [0x1E00, 0x1FFF],
  [0x2D00, 0x2DDF], [0x3005, 0x3005], [0x3040, 0x30FF], [0x3100, 0x312F], [0x31A0, 0x31BF],
  [0x31F0, 0x31FF], [0x3400, 0x4DBF], [0x4E00, 0x9FFF], [0xA000, 0xA48F], [0xA4D0, 0xA63F],
  [0xA6A0, 0xA6FF], [0xA880, 0xAB2F], [0xAB70, 0xABFF], [0xAC00, 0xD7A3], [0xF900, 0xFAFF],
  [0x104B0, 0x104FF], [0x11100, 0x1114F], [0x16B00, 0x16B8F], [0x16F00, 0x16F9F], [0x1E100, 0x1E14F],
  [0x1E2C0, 0x1E2FF], [0x1E900, 0x1E95F], [0x20000, 0x2B739], [0x2B740, 0x2CEA1], [0x2CEB0, 0x2EBEF],
  [0x2F800, 0x2FA1F], [0x30000, 0x3134F],
];
const NOME_INVISIBILI = [
  [0x0000, 0x001F], [0x007F, 0x009F], [0x00AD, 0x00AD], [0x034F, 0x034F], [0x0600, 0x0605],
  [0x061C, 0x061C], [0x06DD, 0x06DD], [0x070F, 0x070F], [0x08E2, 0x08E2], [0x115F, 0x1160],
  [0x17B4, 0x17B5], [0x180B, 0x180F], [0x2000, 0x200F], [0x2028, 0x202F], [0x205F, 0x206F],
  [0x3000, 0x3000], [0x3164, 0x3164], [0xFE00, 0xFE0F], [0xFEFF, 0xFEFF], [0xFFA0, 0xFFA0],
  [0xFFF0, 0xFFFB], [0xE0000, 0xE0FFF],
];
function nomeDentro(c, t) { for (const x of t) if (c >= x[0] && c <= x[1]) return true; return false; }
function nomePulisci(s) { return String(s == null ? "" : s).replace(/[\t\n\v\f\r \u00a0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000\ufeff]+/g, " ").trim(); }
function nomeControlla(s) {
  const c = [...s];
  if (c.length < NOME_MIN) return { codice: "corto" };
  if (c.length > NOME_MAX) return { codice: "lungo" };
  let lettera = false, dopoLettera = false, accenti = 0;
  for (const r of c) {
    const k = r.codePointAt(0);
    if (r === " " || r === "." || r === "-" || r === "_" || r === "'" || r === "’") { dopoLettera = false; accenti = 0; }
    else if (nomeDentro(k, NOME_INVISIBILI)) return { codice: "invisibile" };
    else if (!nomeDentro(k, NOME_BLOCCHI)) return { codice: "simbolo", simbolo: r };
    else if (/^[\p{L}\p{Nd}]$/u.test(r)) { lettera = true; dopoLettera = true; accenti = 0; }
    else if (/^\p{M}$/u.test(r)) { if (!dopoLettera || (!/^\p{Mc}$/u.test(r) && ++accenti > NOME_MAX_ACCENTI)) return { codice: "accenti" }; }
    else return { codice: "simbolo", simbolo: r };
  }
  return lettera ? { codice: "" } : { codice: "senza" };
}
/* ==== REGOLE DEL NOME: FINE ==== */
const NOME_ERR = { corto: "nomeErrCorto", lungo: "nomeErrLungo", simbolo: "nomeErrSimbolo", invisibile: "nomeErrInvisibile", senza: "nomeErrSenza", accenti: "nomeErrAccenti", registro: "nomeErrRegistro" };
function nomeDisegna() {
  const n = nomeUtente, h = $("#v-home h1");
  if (h) h.textContent = n ? t("cosaNome", n) : t("cosa");
  $("#nomeB").textContent = n; $("#nomeB").title = n; $("#nomeB").hidden = !n;
  $("#nomeBtn").textContent = n ? t("nomeCambia") : t("nomeAggiungi");
}
function nomeCampo() {
  const p = nomePulisci($("#nomeIn").value), e = nomeControlla(p), err = !!p && !!e.codice, m = $("#nomeMsg");
  $("#nomeCont").textContent = [...p].length + " / 20"; $("#nomeCont").classList.toggle("err", err);
  $("#nomeIn").classList.toggle("err", err); $("#nomeIn").setAttribute("aria-invalid", err ? "true" : "false");
  m.className = "msg" + (err ? " err" : "");
  m.textContent = err ? t(NOME_ERR[e.codice], e.simbolo || "") : t("nomeRegole");
  $("#nomeSi").disabled = !!e.codice;
  return e;
}
function nomeApri() {
  $("#nomeIn").value = nomeUtente; nomeCampo();
  $("#nomeMod").classList.add("on"); setTimeout(() => { $("#nomeIn").focus(); $("#nomeIn").select(); }, 30);
}
function nomeChiudi() { $("#nomeMod").classList.remove("on"); $("#nomeBtn").focus(); }
async function nomeSalva() {
  if ($("#nomeSi").disabled || nomeCampo().codice) return;
  $("#nomeSi").disabled = true;
  let r = null;
  try { r = await go("goNomeSalva", nomePulisci($("#nomeIn").value)); } catch { r = null; }
  $("#nomeSi").disabled = false;
  if (!r || !r.ok) { const m = $("#nomeMsg"); m.className = "msg err"; m.textContent = t(NOME_ERR[(r && r.errore) || "registro"] || "nomeErrRegistro", (r && r.simbolo) || ""); return; }
  nomeUtente = r.nome; nomeChiudi(); nomeDisegna();
  const f = $("#nomeFatto"); f.textContent = t("nomeSalvato", r.nome); clearTimeout(nomeSalva.t); nomeSalva.t = setTimeout(() => { f.textContent = ""; }, 4000);
}
$("#nomeBtn").onclick = nomeApri;
$("#nomeNo").onclick = nomeChiudi;
$("#nomeSi").onclick = nomeSalva;
$("#nomeIn").addEventListener("input", nomeCampo);
$("#nomeIn").addEventListener("keydown", e => { if (e.key === "Enter") { e.preventDefault(); nomeSalva(); } else if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); nomeChiudi(); } });
$("#nomeMod").addEventListener("mousedown", e => { if (e.target === $("#nomeMod")) nomeChiudi(); });
// ZP08-2: come le altre finestre, Esc chiude da qualsiasi tasto e Tab resta dentro.
$("#nomeMod").addEventListener("keydown", e => {
  if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); nomeChiudi(); return; }
  if (e.key !== "Tab") return;
  const f = $$("button, input", $("#nomeMod")).filter(x => !x.disabled && x.getClientRects().length);
  if (!f.length) return;
  const i = f.indexOf(document.activeElement);
  if (e.shiftKey ? i <= 0 : (i < 0 || i === f.length - 1)) { e.preventDefault(); f[e.shiftKey ? f.length - 1 : 0].focus(); }
});
// cambiato in Tasso o in Tasso Zip mentre Tasso PDF era aperto: lo rileggo quando la finestra torna in primo piano
window.addEventListener("focus", async () => { if ($("#nomeMod").classList.contains("on")) return; try { const n = await go("goNome"); if (typeof n === "string" && n !== nomeUtente) { nomeUtente = n; nomeDisegna(); } } catch { /* */ } });

// per le prove automatiche
window.__tasso = { stato, unisci, firma, sblocca, gestisciFileTrascinati, apriDocumento, apriDaDialogo, apriFirma, apriSblocca, apriUnisci, aggiungiElemento, impostaFirma, pngTesto, azione, doc: __doc };
