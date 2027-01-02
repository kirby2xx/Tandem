"use strict";
const $ = s => document.querySelector(s), body = document.body;
const el = (tag, props = {}, ...kids) => { const e = Object.assign(document.createElement(tag), props); e.append(...kids); return e; };
const storeName = { steam: "Steam", epic: "Epic Games", riot: "Riot Games", xbox: "Xbox", ubisoft: "Ubisoft", own: "Added by you" };

let folders = [], games = [], problems = {}, settings = {},
  version = "";
let row = [], picked = null, view = "home", filter = "installed", waiting = null, removing = null, lastScan = 0;

/* ---------- Talking to the app ---------- */
let base = "";
const get = async path => { const r = await fetch(`${base}/api/${path}`, { credentials: "include" }); if (!r.ok) throw new Error(r.status); return r.json(); };
async function post(path, data = {}, onError = toast) {
  try {
    const r = await fetch(`${base}/api/${path}`, { method: "POST", credentials: "include", body: JSON.stringify(data) });
    const j = await r.json();
    if (j.error) { onError(j.error); return false; }
    return j;
  } catch { toast("Tandem stopped responding. Close it and open it again."); return false; }
}
async function load(scan) {
  ({ games, folders, problems, settings, version } = await get("library" + (scan ? "?scan=1" : "")));
  if (scan) lastScan = Date.now();
  applyMotion(); dress(settings.theme);
  draw();
}

/* ---------- Motion ---------- */
// Tandem's own switch wins. Until it's used, Windows' "Animation effects" setting decides.
const windowsStill = matchMedia("(prefers-reduced-motion:reduce)");
const isStill = () => settings.motion ? settings.motion === "off" : windowsStill.matches;
const applyMotion = () => document.documentElement.classList.toggle("still", isStill());
windowsStill.addEventListener("change", applyMotion);

/* ---------- Themes ---------- */
const themes = { ps5: ["PS5", "Full artwork with a small row of games."], ps4: ["PS4", "Big tiles over moving blue waves."], ps3: ["PS3", "Icons across the top, games in a list."], xbox: ["Xbox", "Square tiles, sharp edges and green."] };
let theme = "";
function dress(name) {
  if (!themes[name]) name = "ps5";
  if (name === theme) return;
  theme = name; body.dataset.theme = name;
  const w = $("#wave"); w.replaceChildren();
  if (name === "ps4" || name === "ps3") {
    // Each sheet repeats halfway along, so it can drift sideways forever.
    const line = (k, off) => { let d = ""; for (let x = 0; x <= 2400; x += 40) { const a = x / 1200 * Math.PI * 2; d += `${x ? "L" : "M"}${x} ${(200 + Math.sin(a + off) * 70 * k + Math.sin(a * 2 + off * 1.7) * 26 * (1.4 - k)).toFixed(1)}`; } return d; };
    const sheet = (n, draw) => { const box = el("div", { className: "sheet s" + n }); box.innerHTML = `<svg viewBox="0 0 2400 400" preserveAspectRatio="none">${draw}</svg>`; return box; };
    if (name === "ps4") for (let n = 0; n < 3; n++) w.append(sheet(n, `<path d="${line(1 - n * .22, n * 2.1)}L2400 400L0 400Z"/>`));
    else for (let n = 0; n < 2; n++) w.append(sheet(n, Array.from({ length: 22 }, (_, i) => `<path style="opacity:${(.08 + .5 * Math.sin(i / 21 * Math.PI) ** 2).toFixed(2)}" d="${line(1 - i * .045, n * 2.4 + i * .055)}"/>`).join("")));
  }
  slide(Math.max(0, row.findIndex(g => picked && g.id === picked.id)));
}

/* ---------- Words ---------- */
const size = b => b >= 1e9 ? (b / 2 ** 30).toFixed(b > 1e10 ? 0 : 1) + " GB" : b > 0 ? Math.max(1, Math.round(b / 2 ** 20)) + " MB" : "";
function ago(t) {
  if (!t) return "Not yet";
  const day = d => Math.floor((d - d.getTimezoneOffset() * 6e4) / 864e5), then = new Date(t * 1000), n = day(new Date()) - day(then);
  if (n <= 0) return "Today";
  if (n === 1) return "Yesterday";
  if (n < 7) return n + " days ago";
  return then.toLocaleDateString(undefined, { day: "numeric", month: "short", ...(n > 300 && { year: "numeric" }) });
}
const when = t => { const a = ago(t); return /^(Today|Yesterday)$/.test(a) ? a.toLowerCase() : / ago$/.test(a) ? a : "on " + a; };
const time = m => m < 60 ? m + " min" : (m < 600 ? Math.round(m / 6) / 10 : Math.round(m / 60)).toLocaleString() + (m === 60 ? " hour" : " hours");

/* ---------- Pictures ---------- */
const art = (g, kind) => `/art/${encodeURIComponent(g.id)}/${kind}${g.rev ? "?v=" + g.rev : ""}`;
const hue = s => [...s].reduce((h, c) => (h * 31 + c.charCodeAt(0)) % 360, 7);
/* A cover for games that have none: the name, set as large as its tile allows. */
const inks = [["#0e4038", "#a5ecca"], ["#4f1726", "#ffb7a8"], ["#15336b", "#accbff"], ["#5a3d05", "#ffd978"], ["#352456", "#d3beff"], ["#11475a", "#97e2f3"], ["#2e3340", "#dfe5f5"]];
// Shared out along the whole library, so neighbours rarely match.
const ink = name => { let h = 2166136261; for (const c of name) h = Math.imul(h ^ c.codePointAt(0), 16777619); return inks[((h ^ h >>> 15) >>> 0) % inks.length]; };
const posterFont = document.fonts.load('800 100px Archivo').catch(() => {}), widths = new Map(), posters = new Map();
let ruler;
function lineWidth(text, stretch) { // in ems
  const key = stretch + text;
  if (!widths.has(key)) {
    if (!ruler) { ruler = el("span", { className: "ruler" }); body.append(ruler); }
    ruler.style.fontStretch = stretch + "%"; ruler.textContent = text;
    widths.set(key, ruler.getBoundingClientRect().width / 100);
  }
  return widths.get(key);
}
function layout(name) { // tries each way of breaking the name, and keeps the one that fills the square best
  if (posters.has(name)) return posters.get(name);
  const words = name.toUpperCase().replace(/[™®©]/g, "").split(/\s+/).filter(Boolean).slice(0, 7), gaps = words.length - 1;
  let best = null;
  for (let cut = 0; cut < 1 << gaps; cut++) {
    const lines = [words[0]]; for (let i = 0; i < gaps; i++) if (cut >> i & 1) lines.push(words[i + 1]); else lines[lines.length - 1] += " " + words[i + 1];
    if (lines.length > 5) continue;
    for (const stretch of [62, 75, 88, 100, 112, 125]) {
      const sizes = lines.map(l => Math.min(62, 99 / lineWidth(l, stretch))), tall = sizes.reduce((a, b) => a + b * .8, 0);
      if (tall > 99) continue;
      const score = tall - lines.length * 2 - Math.max(0, 15 - Math.min(...sizes)) * 5;
      if (!best || score > best.score) best = { score, stretch, lines, sizes };
    }
  }
  if (!best) { const t = words.join(" "); best = { stretch: 62, lines: [t], sizes: [99 / lineWidth(t, 62)] }; }
  posters.set(name, best); return best;
}
function poster(box, name) {
  const [back, front] = ink(name);
  box.style.setProperty("--back", back); box.style.setProperty("--front", front); box.setAttribute("aria-hidden", "true");
  posterFont.then(() => { const p = layout(name || "?"); box.style.fontStretch = p.stretch + "%"; box.replaceChildren(...p.lines.map((l, i) => { const s = el("span", { textContent: l }); s.style.fontSize = p.sizes[i].toFixed(2) + "cqw"; return s; })); });
  return box;
}
function picture(g, lazy) {
  const box = el("div", { className: "pic" }), stand = poster(el("div", { className: "standin" }), g.name);
  const img = el("img", { alt: "", draggable: false, decoding: "async" });
  if (lazy) img.loading = "lazy";
  img.onload = () => { img.classList.add("in"); stand.style.visibility = "hidden"; };
  img.onerror = () => {
    img.remove();
    if (!g.hasIcon) return;
    const icon = el("img", { className: "icon", alt: "", draggable: false });
    icon.onload = () => { icon.classList.add("in"); box.classList.add("hasicon"); };
    icon.onerror = () => icon.remove();
    icon.src = art(g, "icon");
    box.append(icon);
  };
  img.src = g.id ? art(g, "cover") : "data:,";
  img.style.position = "relative";
  box.append(stand, img);
  if (g.running) box.append(el("i", { className: "live" }));
  return box;
}
const lit = document.createElement("canvas"); lit.width = 24; lit.height = 12;
function soften(img) { // 1 leaves it alone; a mostly white picture comes down to about .68
  const x = lit.getContext("2d", { willReadFrequently: true });
  x.drawImage(img, 0, 0, 24, 12);
  const d = x.getImageData(0, 0, 24, 12).data, mix = [0, 0, 0]; let sum = 0, all = .001;
  for (let i = 0; i < d.length; i += 4) {
    sum += d[i] * .3 + d[i + 1] * .59 + d[i + 2] * .11;
    const hi = Math.max(d[i], d[i + 1], d[i + 2]), w = ((hi - Math.min(d[i], d[i + 1], d[i + 2])) / (hi || 1)) ** 2 * hi;
    all += w; for (let k = 0; k < 3; k++) mix[k] += d[i + k] * w;
  }
  const top = Math.max(...mix) / all || 1; // the picture's strongest colour, at an even strength
  tone = all > 400 ? `rgb(${mix.map(v => Math.round(v / all / top * 120)).join(" ")})` : "";
  return Math.max(.68, Math.min(1, 1.22 - sum / (d.length / 4) / 255 * .8));
}
let layer = 0, wanted = "", tone = "";
function backdrop(g) {
  const key = art(g, "hero");
  if (wanted === key) return;
  wanted = key;
  const layers = document.querySelectorAll("#backdrop .art");
  const show = (css, dim = 1, hue = "", flat = "", word = null) => {
    if (wanted !== key) return;
    if (hue) body.style.setProperty("--tone", hue); else body.style.removeProperty("--tone");
    layer ^= 1;
    layers[layer].style.backgroundImage = css; layers[layer].style.backgroundColor = flat; layers[layer].replaceChildren(...(word ? [word] : []));
    layers[layer].style.filter = dim < 1 ? `brightness(${dim.toFixed(2)})` : "";
    layers[layer].classList.add("on");
    layers[layer ^ 1].classList.remove("on");
  };
  const h = hue(g.name), img = new Image();
  img.onload = () => { const dim = soften(img); show(`url("${img.src}")`, dim, tone); };
  img.onerror = () => { const [back] = ink(g.name); show("none", 1, back, back, poster(el("div", { className: "giant" }), g.name)); };
  img.src = art(g, "hero");
}

/* ---------- Drawing ---------- */
const shown = () => games.filter(g => !g.hidden);
function draw() {
  row = shown().filter(g => g.installed).sort((a, b) => b.pinned - a.pinned || b.lastPlayed - a.lastPlayed || a.name.localeCompare(b.name));
  const none = !games.length;
  body.classList.toggle("isempty", none && view !== "library");
  $("#empty").hidden = !none;
  if (none) drawEmpty();
  picked = (picked && games.find(g => g.id === picked.id)) || row[0] || null;
  if (modGame) modGame = games.find(g => g.id === modGame.id) || modGame;
  if (view === "home" && picked && !row.some(g => g.id === picked.id)) picked = row[0] || null;
  drawRow(); drawStage(false); drawFilters(); drawFolders(); drawGrid(); drawUpdates();
}
function drawEmpty() {
  const both = problems.steam && problems.epic, box = $("#empty");
  const again = el("button", { textContent: "Look again", onclick: () => rescan() });
  again.dataset.nav = "";
  box.replaceChildren(
    el("h1", { textContent: both ? "Steam and Epic aren't on this PC yet" : "No games here yet" }),
    el("p", { textContent: both ? "Install Steam or the Epic Games Launcher and sign in. Your games will show up here." : "Install a game from Steam or Epic and it will show up here." }), again);
}
const about = g => [storeName[g.store], g.pinned && "Pinned", g.updatePending && "Update available", !g.installed && "Not installed"].filter(Boolean).map((t, i) => i ? t.toLowerCase() : t).join(", ");
let rowKey = "";
function drawRow() {
  const key = JSON.stringify(row.map(g => [g.id, g.name, g.rev, g.running, about(g)]));
  if (key !== rowKey) {
    rowKey = key;
    const had = $("#row").contains(document.activeElement);
    const tiles = row.map((g, i) => {
      const t = el("button", { className: "tile", onclick: () => { if (picked === row[i] && t.dataset.ready) play(); else { choose(i); t.focus({ preventScroll: true }); } } });
      t.dataset.nav = ""; t.setAttribute("aria-label", g.name + (g.running ? ", playing" : ""));
      t.onpointerdown = () => { if (t.classList.contains("on")) t.dataset.ready = "1"; else delete t.dataset.ready; };
      t.onfocus = () => choose(i);
      t.style.setProperty("--i", Math.min(i, 16));
      if (g.updatePending || g.pinned) { const f = el("i", { className: "flag" }); f.innerHTML = g.updatePending ? icons.updates : menuIcons[2][1]; t.append(f); }
      t.append(picture(g), el("span", { className: "label" }, g.name, el("small", { textContent: about(g) })));
      return t;
    });
    const pic = el("div", { className: "pic plain" });
    pic.innerHTML = '<svg viewBox="0 0 24 24"><rect x="4" y="4" width="6.5" height="6.5" rx="1.4"/><rect x="13.5" y="4" width="6.5" height="6.5" rx="1.4"/><rect x="4" y="13.5" width="6.5" height="6.5" rx="1.4"/><rect x="13.5" y="13.5" width="6.5" height="6.5" rx="1.4"/></svg>';
    const lib = el("button", { className: "tile", onclick: () => go("library") }, pic, el("span", { className: "label", textContent: "Library" }));
    lib.dataset.nav = ""; lib.dataset.lib = ""; lib.setAttribute("aria-label", "Library");
    lib.onfocus = () => slide(row.length);
    $("#track").replaceChildren(...tiles, lib);
    if (had) tiles[row.findIndex(g => g === picked)]?.focus({ preventScroll: true });
  }
  if (!$("#track .tile[data-lib]")?.matches(":focus")) slide(Math.max(0, row.findIndex(g => picked && g.id === picked.id)));
}
function slide(i) {
  const tiles = [...$("#track").children];
  tiles.forEach((t, n) => t.classList.toggle("on", n === i));
  // The chosen tile stays put and the row moves past it, one tile kept in view behind.
  if (theme === "ps3") { $("#track").style.transform = `translateY(calc(${-i} * (var(--tile) + var(--gap))))`; return; }
  const step = i > 1 ? `calc(${1 - i} * (var(--tile) + var(--gap)))` : "0px";
  $("#track").style.transform = `translateX(${step})`;
}
function choose(i) {
  if (!row[i]) return;
  const changed = picked?.id !== row[i].id;
  picked = row[i]; slide(i);
  if (changed) { drawStage(true); tick(); }
}
// Trims a logo's empty margins, and turns down ones too dark to read here.
function tidyLogo(img) {
  const k = Math.min(1, 720 / img.width), w = Math.max(1, Math.round(img.width * k)), h = Math.max(1, Math.round(img.height * k));
  const c = el("canvas", { width: w, height: h }), x = c.getContext("2d", { willReadFrequently: true });
  x.drawImage(img, 0, 0, w, h);
  const d = x.getImageData(0, 0, w, h).data;
  let l = w, t = h, r = -1, b = -1, solid = 0, dark = 0;
  for (let i = 0; i < d.length; i += 4) {
    if (d[i + 3] < 100) continue;
    const px = i / 4 % w, py = i / 4 / w | 0;
    l = Math.min(l, px); r = Math.max(r, px); t = Math.min(t, py); b = Math.max(b, py);
    solid++;
    if (d[i] * .3 + d[i + 1] * .59 + d[i + 2] * .11 < 48) dark++;
  }
  if (r < 0 || dark / solid > .38) return "";
  const out = el("canvas", { width: r - l + 1, height: b - t + 1 });
  out.getContext("2d").drawImage(c, -l, -t);
  return out.toDataURL();
}
let settle;
const bestHints = {}; let hintTimer;
function hintBest(g) { // the card says what it would actually do for this game
  const say = t => { $("#besthint").textContent = t; };
  clearTimeout(hintTimer); say(bestHints[g.id] || "Matched to your PC");
  if (bestHints[g.id] || g.noMods) return;
  hintTimer = setTimeout(async () => {
    try { const p = await get(`tune?id=${encodeURIComponent(g.id)}`); bestHints[g.id] = tuneWords(p); if (picked?.id === g.id) say(bestHints[g.id]); } catch { /* the plain words will do */ }
  }, 450);
}
const tuneWords = p => p.missing ? "Open the game once first" : p.changes.length ? `${p.changes.length} change${p.changes.length === 1 ? "" : "s"} suggested` : p.edits ? "Already set for your PC" : "Advice for your PC";
function drawStage(fresh) {
  body.classList.toggle("playing", games.some(g => g.running));
  const g = picked, stage = $("#stage");
  stage.style.visibility = g ? "" : "hidden";
  if (!g) return;
  clearTimeout(settle);
  settle = setTimeout(() => { backdrop(g); hintBest(g); }, fresh ? 130 : 0); // don't load every hero while flicking past
  $("#name").textContent = g.name;
  const logo = $("#logo"), src = art(g, "logo");
  if (logo.dataset.src !== src) {
    logo.dataset.src = src; stage.classList.remove("haslogo"); logo.hidden = true;
    const probe = new Image();
    probe.onload = () => { const clean = tidyLogo(probe); if (clean && picked?.id === g.id) { logo.src = clean; logo.hidden = false; stage.classList.add("haslogo"); } };
    probe.src = src;
  }
  $("#meta").textContent = about(g);
  const p = $("#play"), wait = g.installed && waiting?.id === g.id && !g.running;
  p.className = g.running ? "live-now" : wait ? "wait" : "";
  p.firstChild.textContent = g.running ? "Playing now" : wait ? "Starting…" : g.installed ? "Play" : "Install";
  const patch = $("#patch"), had = patch === document.activeElement;
  $("#mods").hidden = $("#best").hidden = !!g.noMods;
  $("#why").hidden = $("#again").hidden = chosen !== g.id || view !== "hub";
  patch.hidden = !(g.installed && g.updatePending) || g.running;
  if (patch.hidden && had) p.focus();
  const facts = [];
  if (g.minutes > 0) facts.push(["clock", "Time played", time(g.minutes)]);
  if (g.installed || g.lastPlayed) facts.push(["day", "Last played", g.running ? "Now" : ago(g.lastPlayed)]);
  if (g.size) facts.push(["drive", "On your drive", size(g.size)]);
  if (launching && (g.running || !waiting)) endLaunch();
  $("#facts").replaceChildren(...facts.map(([, k, v]) => { const d = el("div"); d.append(el("dt", { textContent: k }), el("dd", { textContent: v })); return d; }));
  if (fresh) { stage.classList.remove("swap"); void stage.offsetWidth; stage.classList.add("swap"); }
}
const tests = {
  installed: ["Installed", g => !g.hidden && g.installed], all: ["All games", g => !g.hidden],
  steam: ["Steam", g => !g.hidden && g.store === "steam"], epic: ["Epic", g => !g.hidden && g.store === "epic"],
  riot: ["Riot", g => !g.hidden && g.store === "riot"], xbox: ["Xbox", g => !g.hidden && g.store === "xbox"], ubisoft: ["Ubisoft", g => !g.hidden && g.store === "ubisoft"],
  own: ["Added by you", g => !g.hidden && g.store === "own"],
  hidden: ["Hidden", g => g.hidden],
};
function drawFilters() {
  const had = document.activeElement?.dataset?.filter;
  const optional = k => !["installed", "all", "steam", "epic"].includes(k);
  if (inFolder() ? !folderNow() : optional(filter) && !games.some(tests[filter][1])) filter = "installed";
  $("#filters").replaceChildren(...Object.entries(tests).filter(([k, t]) => !optional(k) || games.some(t[1])).map(([k, [name, t]]) => {
    const b = el("button", { className: "chip", onclick: () => showOnly(k) }, name, el("span", { textContent: games.filter(t).length }));
    b.dataset.nav = ""; b.dataset.filter = k; b.setAttribute("aria-pressed", k === filter);
    return b;
  }));
  if (had) $(`[data-filter=${had}]`)?.focus();
}
const inFolder = () => filter.startsWith("f:"), folderNow = () => folders.find(f => "f:" + f.id === filter);
const matches = g => inFolder() ? !g.hidden && !!folderNow()?.games.includes(g.id) : tests[filter][1](g);
function showOnly(k) { filter = k; drawFilters(); drawFolders(); drawGrid(); $("#grid").scrollTop = 0; }
const dots = '<svg viewBox="0 0 24 24" class="solid"><circle cx="5" cy="12" r="1.9"/><circle cx="12" cy="12" r="1.9"/><circle cx="19" cy="12" r="1.9"/></svg>';
function drawFolders() {
  const had = document.activeElement?.dataset?.folder;
  const list = folders.flatMap(f => {
    const on = "f:" + f.id === filter, b = el("button", { className: "chip", title: f.name, onclick: () => showOnly(on ? "installed" : "f:" + f.id) });
    b.innerHTML = '<svg viewBox="0 0 24 24"><path d="M3.500 7a2 2 0 0 1 2-2h4l2.200 2.500h6.800a2 2 0 0 1 2 2V17a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2z"/></svg>';
    b.append(el("em", { textContent: f.name }), el("span", { textContent: games.filter(g => !g.hidden && f.games.includes(g.id)).length }));
    b.dataset.nav = ""; b.dataset.folder = f.id; b.setAttribute("aria-pressed", on);
    if (!on) return [b];
    const m = el("button", { className: "round", onclick: () => folderMenu(f, m) });
    m.innerHTML = dots; m.dataset.nav = ""; m.dataset.folder = f.id + "-menu"; m.setAttribute("aria-label", `Options for ${f.name}`);
    return [b, m];
  });
  $("#library .shelf").hidden = !folders.length;
  const add = el("button", { className: "chip new", textContent: folders.length ? "New folder" : "Make a folder", onclick: () => newFolder() });
  add.dataset.nav = ""; add.dataset.folder = "new";
  $("#folders").replaceChildren(...list, add);
  if (had) (document.querySelector(`[data-folder="${had}"]`) || (folders.length ? add : $("#newfolder"))).focus();
}
let gridKey = "";
const plain = s => s.normalize("NFD").replace(/[\u0300-\u036f™®©'’:.,-]/g, "").toLowerCase();
function drawGrid() {
  const words = plain($("#q").value).split(/\s+/).filter(Boolean);
  const list = games.filter(g => matches(g) && words.every(w => plain(g.name).includes(w)));
  const key = JSON.stringify(list.map(g => [g.id, g.name, g.rev, g.running, g.installed]));
  if (key === gridKey && list.length) return;
  gridKey = key;
  const grid = $("#grid"), had = grid.contains(document.activeElement) && document.activeElement.dataset.id;
  if (!list.length) {
    const text = words.length ? `Nothing ${filter === "all" ? "" : inFolder() ? `in ${folderNow().name} ` : "under " + tests[filter][0] + " "}matches “${$("#q").value.trim()}”.`
      : inFolder() ? "This folder is empty. Right-click any game and choose Folders to add it." : filter === "epic" && problems.epic ? "The Epic Games Launcher isn't on this PC." : filter === "steam" && problems.steam ? "Steam isn't on this PC." : "No games here yet.";
    grid.replaceChildren(el("p", { className: "nothing", textContent: text }));
    return;
  }
  grid.replaceChildren(...list.map((g, i) => {
    const c = el("button", { className: "card" + (g.installed ? "" : " away"), title: g.name, onclick: () => open(g.id) }, picture(g, true), el("span", { className: "cap", textContent: g.name }));
    c.dataset.nav = ""; c.dataset.id = g.id; c.style.setProperty("--i", Math.min(i, 28));
    c.onfocus = c.onpointerenter = () => { const img = c.querySelector(".pic img.in"); if (!img?.naturalWidth || img.src.startsWith("data:")) return; const was = tone; soften(img); if (tone) body.style.setProperty("--near", tone); tone = was; }; c.setAttribute("aria-label", g.name + (g.installed ? "" : ", not installed"));
    return c;
  }));
  if (had) grid.querySelector(`[data-id="${CSS.escape(had)}"]`)?.focus();
}

/* ---------- Moving between screens ---------- */
function go(where, focus = true) {
  endLaunch();
  const from = view;
  view = where; body.dataset.view = where;
  body.classList.toggle("isempty", !games.length && where !== "library");
  $("#empty").hidden = !!games.length || where === "library";
  document.querySelectorAll(".tab").forEach(t => t.toggleAttribute("aria-current", t.dataset.go === (where === "home" || (where === "mods" && modFrom === "home") ? "home" : "library")));
  if (where === "home" && !row.some(g => g.id === picked?.id)) { picked = row[0] || null; }
  if (where === "home") { drawRow(); slide(Math.max(0, row.findIndex(g => g.id === picked?.id))); drawStage(from !== "home"); }
  if (where === "library") drawGrid();
  if (focus) {
    if (where === "home") tileNow()?.focus({ preventScroll: true });
    else if (where === "hub") $("#play").focus();
    else if (where === "mods") $("#modback").focus();
    else (from === "hub" && $(`#grid [data-id="${CSS.escape(picked?.id || "")}"]`) || $("#grid .card") || $(".chip"))?.focus();
  }
  hints();
}
const tileNow = () => $("#track .tile.on") || $("#track .tile");
function open(id) { chosen = ""; picked = games.find(g => g.id === id); drawStage(true); go("hub"); }
function back() {
  if (draft) return closeEditor();
  if (keyOpen()) return closeKey();
  if (askOpen()) return closeAsk();
  if (tuneOpen()) return closeTune();
  if (centerOpen()) return closeCenter();
  if (setOpen()) return closeSettings();
  if (!$("#motion").hidden) return setMotion("off");
  if (!$("#menu").hidden) return closeMenu();
  if (view === "mods") { if ($("#mq").value) { $("#mq").value = ""; return loadMods(); } go(modFrom); $("#mods").focus({ preventScroll: true }); return; }
  if (view === "hub") { chosen = ""; return go("library"); }
  if (view === "library") { if ($("#q").value) { $("#q").value = ""; return drawGrid(); } return go("home"); }
  if (games.length && !document.activeElement?.classList.contains("tile")) return tileNow()?.focus({ preventScroll: true });
  openCenter();
}

/* ---------- Playing ---------- */
async function play() {
  const g = picked;
  if (!g || waiting?.id === g.id) return;
  if (g.running) return toast(g.name + " is already running.");
  if (!g.installed) { if (await post("play", { id: g.id })) toast(`Opening ${storeName[g.store]} to install ${g.name}.`); return; }
  waiting = { id: g.id, until: Date.now() + 90e3 };
  drawStage(false); chime(); startLaunch(g);
  if (!await post("play", { id: g.id })) { waiting = null; drawStage(false); }
}
async function uninstall(g) {
  const r = await post("uninstall", { id: g.id });
  if (!r) return;
  removing = { id: g.id, name: g.name, until: Date.now() + 15 * 60e3 };
  toast(r.how === "settings" ? `Find ${g.name} in this list, choose its three dots, then Uninstall.` : r.how === "prompt" ? `${storeName[g.store]} will ask you to confirm.` : `In your Epic library, choose the three dots next to ${g.name}, then Uninstall.`);
}
async function checkRemoved() {
  if (Date.now() > removing.until) { removing = null; return; }
  await load(true);
  if (!removing || games.some(g => g.id === removing.id && g.installed)) return;
  const { id, name } = removing;
  removing = null;
  toast(`${name} is uninstalled.`);
  if (view === "hub" && picked?.id !== id) go("library");
  else if (view === "home" && document.activeElement === body) tileNow()?.focus({ preventScroll: true });
}
let runningKey = "[]", storeRev = 0, polling = false;
async function poll() {
  if (polling) return;
  polling = true;
  try {
    if (removing) await checkRemoved();
    const now = await get("running"), key = JSON.stringify(now.ids);
    if (key !== runningKey || now.rev !== storeRev) { runningKey = key; storeRev = now.rev; await load(false); }
    if (waiting && (JSON.parse(key).includes(waiting.id) || Date.now() > waiting.until)) { waiting = null; drawStage(false); }
  } catch { /* shutting down */ }
  polling = false;
}
async function rescan() {
  try { await load(true); toast(games.length ? `Library refreshed. ${row.length} installed.` : "Still no games found."); } catch { toast("Couldn't refresh the library. Try again."); }
}

/* ---------- Menus ---------- */
const menuIcons = [
  [/^Play$/, '<svg viewBox="0 0 24 24"><path d="M8 5.500v13l10.500-6.500z"/></svg>'], [/^(Install|Update|Check)/, '<svg viewBox="0 0 24 24"><path d="M12 4v11M7.500 11 12 15.500 16.500 11M5 20h14"/></svg>'],
  [/^(Pin|Unpin)/, '<svg viewBox="0 0 24 24"><path d="M9 4h6l-.700 6 3.200 3.500h-11L9.700 10zM12 13.500V20"/></svg>'], [/^Best settings/, '<svg viewBox="0 0 24 24"><path d="M5.600 18.500a8.500 8.500 0 1 1 12.800 0M12 13l3.800-4"/><circle cx="12" cy="13" r="1.200"/></svg>'],
  [/^Mods/, '<svg viewBox="0 0 24 24"><path d="M12 3.500 20 8v8l-8 4.500L4 16V8zM4 8l8 4.500L20 8M12 12.500v8"/></svg>'], [/^(Folders|Open game folder)/, '<svg viewBox="0 0 24 24"><path d="M3.500 7a2 2 0 0 1 2-2h4l2.200 2.500h6.800a2 2 0 0 1 2 2V17a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2z"/></svg>'],
  [/^Change pictures/, '<svg viewBox="0 0 24 24"><rect x="3.500" y="5" width="17" height="14" rx="2"/><circle cx="9" cy="10" r="1.500"/><path d="m4 17 5-4 3.500 2.500L16 12l4.500 4"/></svg>'], [/^(Hide|Show)/, '<svg viewBox="0 0 24 24"><path d="M3 12s3.300-6 9-6 9 6 9 6-3.300 6-9 6-9-6-9-6z"/><circle cx="12" cy="12" r="2.600"/></svg>'],
  [/^(Edit|Rename)/, '<svg viewBox="0 0 24 24"><path d="m5 19 .900-4L16 5l3 3L9 18z"/></svg>'], [/^(Uninstall|Remove from Tandem|Delete)/, '<svg viewBox="0 0 24 24"><path d="M5 7h14M9.500 7V4.500h5V7M7 7l.800 12.500h8.400L17 7M10.300 10.500v5.500M13.700 10.500v5.500"/></svg>']
];
let opener = null;
function menu(from, items, at) {
  opener = from; $("#toast").classList.remove("on");
  const m = $("#menu");
  m.replaceChildren(...items.map(i => {
    if (i === "-") return el("hr");
    if (i.note) return el("p", { textContent: i.note, className: i.head ? "head" : "" });
    const b = el("button", { onclick: async () => { if ("on" in i) { i.on = !i.on; b.setAttribute("aria-checked", i.on); i.do(i.on); } else { closeMenu(); i.do(); } } }, el("span", { textContent: i.text }));
    const pic = menuIcons.find(([re]) => re.test(i.text)); if (pic) b.insertAdjacentHTML("afterbegin", pic[1]);
    b.dataset.nav = ""; b.setAttribute("role", "on" in i ? "menuitemcheckbox" : "menuitem");
    if (i.count) b.append(el("i", { className: "count", textContent: i.count }));
    if ("on" in i) { b.setAttribute("aria-checked", i.on); b.append(el("i", { className: "switch" })); }
    return b;
  }));
  m.hidden = $("#scrim").hidden = false;
  const r = at ? { left: at.x, right: at.x, top: at.y, bottom: at.y - 6 } : from.getBoundingClientRect(), w = m.offsetWidth, h = m.offsetHeight, pad = 12;
  m.style.left = Math.max(pad, Math.min(innerWidth - w - pad, !at && r.left > innerWidth / 2 ? r.right - w : r.left)) + "px";
  m.style.top = (r.bottom + h + pad * 2 < innerHeight ? r.bottom + pad : Math.max(pad, r.top - h - pad)) + "px";
  m.querySelector("button")?.focus();
}
function closeMenu() { if ($("#menu").hidden) return; $("#menu").hidden = $("#scrim").hidden = true; opener?.focus({ preventScroll: true }); }
async function mark(g, change, said) { if (await post("mark", { id: g.id, ...change })) { await load(false); toast(said); if (view === "home") tileNow()?.focus({ preventScroll: true }); } }
function gameMenu(g = picked, from = $("#more"), at = null) {
  if (!g) return;
  const items = [];
  if (from !== $("#more")) {
    items.push({ note: g.name, head: true });
    if (!g.running) items.push({ text: g.installed ? "Play" : "Install", do: () => { if (view === "library") open(g.id); else picked = g; play(); } });
  }
  // Only offered when there is one. Epic doesn't say which of its games need updating.
  if (g.installed && g.updatePending) items.push({ text: "Update game", do: () => updateGames("steam") });
  if (g.installed && !g.hidden) items.push(g.pinned ? { text: "Unpin", do: () => mark(g, { pinned: false }, `${g.name} unpinned.`) } : { text: "Pin to the front", do: () => mark(g, { pinned: true }, `${g.name} pinned to the front.`) });
  if (!g.noMods) items.push({ text: "Best settings", do: () => openTune(g) }, { text: "Mods", do: () => openMods(g) });
  items.push({ text: "Folders", do: () => folderPicker(g, from, at) });
  if (g.store !== "own") items.push({ text: "Change pictures", do: () => picturesMenu(g, from, at) });
  if (g.installed) items.push({ text: "Open game folder", do: () => post("folder", { id: g.id }) });
  items.push(g.hidden ? { text: "Show in library", do: () => mark(g, { hidden: false }, `${g.name} is back in your library.`) }
    : { text: "Hide this game", do: () => mark(g, { hidden: true, pinned: false }, `${g.name} hidden. Find it under Library, Hidden.`) });
  if (g.store === "own") items.push("-", { text: "Edit details", do: () => editor(g) }, { text: "Remove from Tandem", do: () => forget(g) });
  else if (g.installed) items.push("-", { text: "Uninstall game", do: () => uninstall(g) });
  menu(from, items, at);
}
const save = () => post("settings", settings);
const icons = {
  themes: '<svg viewBox="0 0 24 24"><path d="M12 3.500a8.500 8.500 0 1 0 0 17c1.300 0 1.900-.9 1.900-1.800 0-1.300-1-1.600-1-2.700 0-1 .8-1.700 1.800-1.700h2.100a3.700 3.700 0 0 0 3.700-3.700c0-4-3.800-7.100-8.500-7.100zM7.500 12h.01M9.500 7.800h.01M14.500 7.800h.01"/></svg>',
  screen: '<svg viewBox="0 0 24 24"><rect x="3" y="5" width="18" height="12" rx="2"/><path d="M9 20.500h6"/></svg>',
  sound: '<svg viewBox="0 0 24 24"><path d="M4 9.500v5h3.500L12 18.500v-13L7.500 9.500zM15.500 9a4 4 0 0 1 0 6M18 6.500a8 8 0 0 1 0 11"/></svg>',
  mute: '<svg viewBox="0 0 24 24"><path d="M4 9.500v5h3.500L12 18.500v-13L7.500 9.500zM16 9.500l5 5M21 9.500l-5 5"/></svg>',
  games: '<svg viewBox="0 0 24 24"><rect x="4" y="4" width="6.5" height="6.5" rx="1.4"/><rect x="13.5" y="4" width="6.5" height="6.5" rx="1.4"/><rect x="4" y="13.5" width="6.5" height="6.5" rx="1.4"/><rect x="13.5" y="13.5" width="6.5" height="6.5" rx="1.4"/></svg>',
  updates: '<svg viewBox="0 0 24 24"><path d="M12 4v11M7.500 11 12 15.500 16.500 11M5 20h14"/></svg>',
  power: '<svg viewBox="0 0 24 24"><path d="M12 3.500v8M7 6.800a7.500 7.500 0 1 0 10 0"/></svg>',
  home: '<svg viewBox="0 0 24 24"><path d="m4 11 8-7 8 7M6 9.500V20h12V9.500"/></svg>',
  find: '<svg viewBox="0 0 24 24"><circle cx="10.5" cy="10.5" r="6"/><path d="m15 15 5.500 5.500"/></svg>',
  small: '<svg viewBox="0 0 24 24"><rect x="4" y="5" width="16" height="14" rx="2"/><path d="M8.500 15.500h7"/></svg>',
  clock: '<svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="8.500"/><path d="M12 7.500V12l3 2"/></svg>',
  day: '<svg viewBox="0 0 24 24"><rect x="4" y="5.500" width="16" height="14.500" rx="2"/><path d="M4 10h16M8.500 3.500v4M15.500 3.500v4"/></svg>',
  drive: '<svg viewBox="0 0 24 24"><rect x="3.500" y="13" width="17" height="6.500" rx="2"/><path d="M4 14 6.500 6.300A2 2 0 0 1 8.400 5h7.200a2 2 0 0 1 1.900 1.300L20 14M16.500 16.300h.01"/></svg>',
  cog: '<svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="3.1"/><path d="M10.3 3.500h3.400l.5 2.500 1.700 1 2.400-.850 1.700 2.950-1.900 1.650v2.100l1.900 1.650-1.700 2.950-2.400-.850-1.700 1-.5 2.500h-3.400l-.5-2.500-1.700-1-2.400.850L4 14.500l1.900-1.650v-2.100L4 9.100l1.700-2.950 2.400.850 1.700-1z"/></svg>'
};
/* ---------- Settings ---------- */
const setOpen = () => !$("#setpage").hidden;
let setTab = "screen", setFrom = null;
const flip = (key, text, about, not) => ({ text, about, on: not ? !settings[key] : !!settings[key], do: v => { settings[key] = not ? !v : v; save(); } });
const pages = {
  themes: ["Themes", () => [{ themes: true }]],
  screen: ["Screen", () => [flip("fullscreen", "Full screen", "F11 also switches this."), flip("stepAside", "Minimise while a game runs", "Tandem comes back when you close the game."), { text: "Animations", about: windowsStill.matches ? "Windows has animation effects turned off. Turn this on to have them in Tandem anyway." : "Fades, movement and drifting artwork.", on: !isStill(), do: v => { settings.motion = v ? "on" : "off"; applyMotion(); save(); } },
    flip("skipIntro", "Opening animation", "Plays each time Tandem starts. Any button skips it.", true), { text: "Watch the opening", about: "Plays it now.", value: "Play", do: watchOpening }]],
  sound: ["Sound", () => [
    flip("sounds", "Menu sounds", "Sounds as you move around and choose things."),
    { slide: "soundVolume", text: "Menu sound volume", at: volume("soundVolume", 50), done: () => tick(1.25, "open") },
    flip("noMusic", "Background music", "Each theme has its own. It pauses while you play or use another window.", true),
    { slide: "musicVolume", text: "Music volume", at: Math.round(loudness() * 100) },
    { title: "Your own sounds" },
    { note: "Choose a file from your PC for any of these. MP3, WAV, OGG, FLAC and M4A all work, and your files stay on your PC." },
    { text: "Background music", about: settings.musicFile ? file(settings.musicFile) : "The theme's music", value: settings.musicFile ? "Change" : "Choose", do: () => chooseSound("music"), clear: settings.musicFile && (() => { settings.musicFile = ""; save(); redraw(); }) },
    ...Object.entries(moments).map(([k, [name]]) => { const own = settings.soundFiles?.[k]; return { text: name, about: own ? file(own) : "Tandem's sound", value: own ? "Change" : "Choose", do: () => chooseSound(k),
      hear: (() => { if (!settings.sounds) return toast("Menu sounds are off. Turn them on to hear this."); k === "launch" ? chime() : k === "start" ? playSample(k) || introSound(true) : tick({ move: 1, open: 1.25, back: .72 }[k], k); }),
      clear: own && (async () => { delete settings.soundFiles[k]; await save(); await readSample(k); redraw(); }) }; })]],
  games: ["Games and apps", () => [
    ...["steam", "epic"].filter(s => problems[s]).map(s => ({ note: `${s === "steam" ? "Steam" : "The Epic Games Launcher"} ${problems[s] === "missing" ? "wasn't found on this PC" : "couldn't be read"}, so its games aren't listed.` })),
    { text: "Add a game or app", about: "For anything that isn't from one of your stores.", do: () => { closeSettings(); addGame(); } }, { text: "Refresh library", about: "Looks for games you've installed or removed.", do: rescan }]],
  updates: ["Updates", () => updateItems().filter(i => i !== "-")],
  power: ["Tandem", () => [{ brand: true }, { text: "Minimise Tandem", do: () => { closeSettings(); post("window", { action: "minimize" }); } }, { text: "Quit Tandem", do: quit }]]
};
async function chooseSound(kind) {
  const p = await post("pick", { kind: "music" });
  if (!p?.path) return;
  if (!/\.(mp3|m4a|aac|ogg|opus|flac|wav)$/i.test(p.path)) return toast("Tandem can't play that kind of file. Choose an MP3, WAV, OGG, FLAC or M4A.");
  if (kind === "music") { ownBroken = ""; settings.musicFile = p.path; settings.noMusic = false; if (await save()) { if (own) own.file = ""; redraw(); } return; }
  const before = settings.soundFiles?.[kind];
  settings.soundFiles = { ...settings.soundFiles, [kind]: p.path };
  if (!await save()) return;
  delete samples[kind];
  if (!await readSample(kind)) {
    if (before) settings.soundFiles[kind] = before; else delete settings.soundFiles[kind];
    await save(); delete samples[kind]; await readSample(kind); redraw();
    return toast("Tandem couldn't play that file, so nothing was changed.");
  }
  redraw(); playSample(kind);
}
function quit() { body.classList.add("leaving"); setTimeout(() => post("window", { action: "quit" }), 260); setTimeout(() => body.classList.remove("leaving"), 3000); }
function openSettings(tab) {
  if (modal()) return;
  setFrom = document.activeElement; setTab = tab || "themes";
  $("#toast").classList.remove("on");
  $("#setlist").replaceChildren(...Object.entries(pages).map(([k, [name]]) => {
    const b = el("button", { onclick: () => { showSettings(k); if (!body.classList.contains("mouse")) $("#setpanel [data-nav]")?.focus(); }, onfocus: () => { if (setTab !== k) { showSettings(k); tick(.9); } } });
    b.innerHTML = icons[k]; b.append(name); b.dataset.nav = ""; b.dataset.tab = k; return b;
  }));
  $("#setpage").hidden = false; body.classList.add("covered");
  showSettings(setTab); $(`#setlist [data-tab=${setTab}]`).focus();
}
function redraw() { if (!setOpen()) return; const n = [...$("#setpanel").querySelectorAll("button")].indexOf(document.activeElement); showSettings(setTab); const all = $("#setpanel").querySelectorAll("button"); all[Math.min(n, all.length - 1)]?.focus(); }
function showSettings(k) {
  setTab = k;
  document.querySelectorAll("#setlist button").forEach(b => b.toggleAttribute("aria-current", b.dataset.tab === k));
  $("#setpanel").replaceChildren(el("h2", { textContent: pages[k][0] }), ...pages[k][1]().map(i => {
    if (i.note) return el("p", { textContent: i.note });
    if (i.brand) { const d = el("div", { className: "about" }); d.append($("#logo-mark").content.cloneNode(true), el("div", {}, el("b", { textContent: "Tandem" }), el("span", { textContent: `Version ${version}` }), el("span", { textContent: `${shown().length} games from ${new Set(shown().map(g => g.store)).size} places` }))); return d; }
    if (i.title) return el("h3", { textContent: i.title });
    if (i.slide) {
      const out = el("b", { textContent: i.at + "%" }), bar = el("input", { type: "range", min: 0, max: 100, step: 5, value: i.at });
      const paint = () => { bar.style.setProperty("--at", bar.value + "%"); out.textContent = bar.value === "0" ? "Off" : bar.value + "%"; };
      bar.oninput = () => { settings[i.slide] = +bar.value; paint(); clearTimeout(bar.wait); bar.wait = setTimeout(() => { save(); i.done?.(); }, 220); };
      bar.dataset.nav = ""; bar.setAttribute("aria-label", i.text); paint();
      return el("label", { className: "slide" }, el("span", { textContent: i.text }), bar, out);
    }
    if (i.themes) return el("div", { id: "themes" }, ...Object.entries(themes).map(([k, [name, about]]) => {
      const b = el("button", { onclick: () => { if (theme === k) return; settings.theme = k; if (document.startViewTransition) document.startViewTransition(() => dress(k)); else dress(k); save(); document.querySelectorAll("#themes button").forEach(x => x.setAttribute("aria-pressed", x === b)); } },
        el("i", { className: "mini " + k }, ...Array.from({ length: 6 }, () => el("i"))), el("b", { textContent: name }), el("small", { textContent: about }));
      b.dataset.nav = ""; b.setAttribute("aria-pressed", k === theme); return b;
    }));
    const b = el("button", { onclick: () => { if ("on" in i) { i.on = !i.on; b.setAttribute("aria-checked", i.on); i.do(i.on); } else i.do(); } }, el("span", {}, i.text, ...(i.about ? [el("small", { textContent: i.about })] : [])));
    b.dataset.nav = "";
    if (i.count) b.append(el("i", { className: "count", textContent: i.count }));
    if (i.value) b.append(el("b", { textContent: i.value }));
    if ("on" in i) { b.setAttribute("role", "switch"); b.setAttribute("aria-checked", i.on); b.append(el("i", { className: "switch" })); }
    if (!("hear" in i) && !("clear" in i)) return b;
    const extra = (on, name, pic, run) => { if (!on) return ""; const x = el("button", { className: "round" + (name === "Play" ? " hear" : ""), title: name, onclick: run }); x.innerHTML = pic; x.dataset.nav = ""; x.setAttribute("aria-label", `${name}: ${i.text}`); return x; };
    return el("div", { className: "pair" }, b, extra(i.hear, "Play", menuIcons[0][1], i.hear), extra(i.clear, "Remove your file", '<svg viewBox="0 0 24 24"><path d="m7 7 10 10M17 7 7 17"/></svg>', i.clear));
  }));
}
function closeSettings() { $("#setpage").hidden = true; body.classList.remove("covered"); (setFrom?.isConnected && setFrom.offsetParent && setFrom !== body ? setFrom : tileNow())?.focus({ preventScroll: true }); }

/* ---------- Control centre ---------- */
const centerOpen = () => !$("#center").hidden;
let centerFrom = null;
function openCenter() {
  if (modal() || booting) return;
  centerFrom = document.activeElement;
  $("#toast").classList.remove("on");
  const last = [...row].filter(g => g.running || g.lastPlayed).sort((a, b) => b.running - a.running || b.lastPlayed - a.lastPlayed).slice(0, 4);
  $("#recent").replaceChildren(...last.map(g => {
    const b = el("button", { onclick: () => { closeCenter(); choose(row.findIndex(x => x.id === g.id)); go("home"); } }, picture(g), el("span", {}, el("small", { textContent: g.running ? "Playing now" : ago(g.lastPlayed) }), el("b", { textContent: g.name })));
    b.dataset.nav = ""; return b;
  }));
  const n = outdated().length;
  const list = [["home", "Home", () => go("home")], ["games", "Library", () => go("library")], ["find", "Search", () => toLibrary(true)], ["updates", n ? `${n} game update${n === 1 ? "" : "s"}` : ready ? "New Tandem" : "Updates", () => openSettings("updates")],
    [settings.sounds ? "sound" : "mute", settings.sounds ? "Sounds on" : "Sounds off", null], ["cog", "Settings", () => openSettings()], ["small", "Minimise", () => post("window", { action: "minimize" })], ["power", "Quit Tandem", quit]];
  $("#icons").replaceChildren(...list.map(([k, name, run]) => {
    const b = el("button", { onclick: () => {
      if (run) { closeCenter(); return run(); }
      settings.sounds = !settings.sounds; save(); b.innerHTML = icons[settings.sounds ? "sound" : "mute"]; label(settings.sounds ? "Sounds on" : "Sounds off");
    } });
    const label = t => { b.append(el("span", { textContent: t })); b.setAttribute("aria-label", t); };
    b.innerHTML = icons[k]; label(name); b.dataset.nav = "";
    if (k === "updates" && (n || ready)) b.classList.add("some");
    return b;
  }));
  $("#center").hidden = $("#scrim").hidden = false; body.classList.add("centered");
  $("#icons button").focus();
}
function closeCenter() { $("#center").hidden = $("#scrim").hidden = true; body.classList.remove("centered"); (centerFrom?.isConnected && centerFrom.offsetParent && centerFrom.id !== "handle" && centerFrom !== body ? centerFrom : view === "home" ? tileNow() : view === "hub" ? $("#play") : $("#grid .card"))?.focus({ preventScroll: true }); }

/* ---------- Starting a game ---------- */
let launching = 0, launchTimer;
function startLaunch(g) {
  const box = $("#launch"), pic = box.querySelector("img"), logo = $("#logo"), has = $("#stage").classList.contains("haslogo");
  pic.hidden = !has; if (has) pic.src = logo.src;
  box.querySelector("h2").textContent = g.name; box.querySelector("h2").hidden = has;
  launching = Date.now(); box.hidden = false; body.classList.add("launching");
  clearTimeout(launchTimer); launchTimer = setTimeout(endLaunch, 9000);
}
function endLaunch() { if (!launching) return; launching = 0; clearTimeout(launchTimer); $("#launch").hidden = true; body.classList.remove("launching"); }

/* ---------- Opening scene ---------- */
// Two ribbons of light fly in, circle each other and become the two tiles of Tandem's mark.
let sceneFrom = 0, booting = 1, loaded = false, bootTimer, bootHit = 0;
const meet = 1.75, sceneLength = 3.9; // seconds: when they join, and when the home screen takes over
const lights = { ps5: ["255,255,255", "84,146,255", "#14264d", "#070b16"], ps4: ["225,241,255", "110,196,255", "#1769c4", "#072c6b"], ps3: ["246,244,255", "170,162,228", "#403c58", "#0c0b12"], xbox: ["236,255,236", "66,206,66", "#124312", "#050805"] };
const bootCopy = $("#boot").cloneNode(true);
function watchOpening() {
  if (booting || $("#boot")) return;
  if (setOpen()) closeSettings();
  booting = 1; body.classList.add("booting"); body.append(bootCopy.cloneNode(true)); startScene(true);
}
// Asked once, and only on a PC where Windows has animations turned off.
function offerMotion() {
  if (settings.motion || !windowsStill.matches || modal()) return;
  opener = document.activeElement; $("#toast").classList.remove("on");
  $("#motion").hidden = $("#scrim").hidden = false; body.classList.add("editing"); $("#motionyes").focus();
}
function setMotion(v) { settings.motion = v; applyMotion(); save(); $("#motion").hidden = $("#scrim").hidden = true; body.classList.remove("editing"); if (v === "on") watchOpening(); else tileNow()?.focus({ preventScroll: true }); }
function startScene(watch) {
  const box = $("#boot"), [white, tint, near, far] = lights[theme] || lights.ps5;
  box.style.background = `radial-gradient(75% 65% at 50% 52%,${near},${far} 78%)`;
  const calm = isStill() && !watch;
  box.classList.add(calm ? "calm" : "go"); if (!calm) document.documentElement.classList.remove("still");
  post("log", { text: `opening: ${calm ? "still, because animations are off" : "playing"}` }, () => {}); sceneFrom = Date.now();
  bootTimer = setTimeout(() => endBoot(), (calm ? 1.1 : sceneLength) * 1000);
  if (calm) return;
  const c = box.querySelector("canvas"), x = c.getContext("2d"), k = Math.min(1, 1920 / innerWidth), W = c.width = Math.round(innerWidth * k), H = c.height = Math.round(innerHeight * k), S = Math.min(W, H * 1.78), cx = W / 2, cy = H * .46;
  const dot = rgb => { const d = document.createElement("canvas"); d.width = d.height = 64; const g = d.getContext("2d"), f = g.createRadialGradient(32, 32, 0, 32, 32, 32); f.addColorStop(0, `rgba(${rgb},1)`); f.addColorStop(.18, `rgba(${rgb},.55)`); f.addColorStop(.5, `rgba(${rgb},.12)`); f.addColorStop(1, `rgba(${rgb},0)`); g.fillStyle = f; g.fillRect(0, 0, 64, 64); return d; };
  const glow = [dot(white), dot(tint)], rnd = (a, b) => a + Math.random() * (b - a), ease = v => v < 0 ? 0 : v > 1 ? 1 : v * v * (3 - 2 * v);
  const put = (img, px, py, w, h, a) => { if (a < .004) return; x.globalAlpha = Math.min(1, a); x.drawImage(img, px - w / 2, py - h / 2, w, h); };
  const dust = Array.from({ length: 420 }, () => ({ a: rnd(0, 6.283), d: rnd(.05, 1.25), z: rnd(.25, 1) ** 2, s: rnd(0, 6), c: Math.random() < .55 ? 1 : 0 }));
  const strands = Array.from({ length: 9 }, (_, n) => ({ o: (n - 4) / 4, p: rnd(0, 6), w: rnd(.6, 1.3) }));
  // Where ribbon n is at time t. They come from opposite sides, and the circle tightens as it speeds up.
  const path = (n, t, st) => {
    const u = Math.max(0, Math.min(1, t / meet)), turn = n * Math.PI + .35 + 7.4 * u ** 2.1, out = (1 - u) ** 1.35 * .92 + .004, wave = Math.sin(t * 4 + st.p) * .014 + st.o * .1 * Math.sin(u * 4.5 + n * 1.3 + .5);
    const wide = (out + wave * (1 - u * .8)) * S, depth = .55 + .45 * Math.sin(turn);
    return [cx + Math.cos(turn) * wide, cy + Math.sin(turn) * wide * .36 + Math.sin(t * 3 + st.p) * S * .012 * (1 - u) + st.o * S * .02 * Math.cos(u * 6 + n) * (1 - u), depth];
  };
  const begin = performance.now();
  (function frame() {
    if (!box.isConnected) return;
    const t = (performance.now() - begin) / 1000, after = t - meet, leave = ease((t - sceneLength + .55) / .9);
    x.globalCompositeOperation = "source-over"; x.globalAlpha = 1; x.clearRect(0, 0, W, H); x.globalCompositeOperation = "lighter";
    // Dust, pushed outward by the joining and rushing past at the end
    const push = after > 0 ? .16 * (1 - Math.exp(-after * 3.2)) : 0;
    for (const d of dust) {
      const dist = (d.d * (1 - .1 * Math.min(1, t / meet)) + push * (.4 + d.z)) * (1 + leave * 2.4 * d.z), a = d.a + t * .05 * d.z + (after < 0 ? .22 * ease(t / meet) / (d.d + .3) : .22 / (d.d + .3)), r = S * (.003 + .011 * d.z) * (1 + leave * 2);
      put(glow[d.c], cx + Math.cos(a) * dist * W * .55, cy + Math.sin(a) * dist * H * .62, r * 2, r * 2, ease(t / .9) * (.18 + .6 * d.z) * (.55 + .45 * Math.sin(t * 2.2 + d.s)) * (1 - leave));
    }
    // Ribbons
    if (after < .5) for (let n = 0; n < 2; n++) {
      const gone = after > 0 ? 1 - after / .5 : 1, tail = .85, parts = 34, rgb = n ? tint : white;
      x.lineCap = "butt"; x.strokeStyle = `rgb(${rgb})`;
      for (const st of strands) {
        const pts = []; for (let i = 0; i <= parts; i++) { const at = Math.min(meet, t - i / parts * tail); if (at < 0) break; pts.push(path(n, at, st)); }
        for (let i = 1; i < pts.length; i++) {
          const fade = (1 - i / (parts + 1)) ** 1.8 * gone * ease(t / .35), [ax, ay, z] = pts[i - 1], [bx, by] = pts[i];
          x.beginPath(); x.moveTo(ax, ay); x.lineTo(bx, by);
          x.globalAlpha = fade * .07; x.lineWidth = S * .016 * st.w * (.5 + z); x.stroke();
          x.globalAlpha = fade * (.3 + .35 * z); x.lineWidth = S * .0016 * st.w * (.6 + z); x.stroke();
        }
      }
      if (after < 0) { const [px, py, z] = path(n, t, strands[4]), r = S * (.03 + .035 * z); put(glow[n], px, py, r * 2.6, r * 2.6, .85); put(glow[0], px, py, r * .8, r * .8, 1); }
    }
    // The meeting: a flash, a thin streak of light and a ring
    if (after > -.25) {
      const f = after < 0 ? ease(1 + after / .25) * .7 : Math.exp(-after * 3.4);
      put(glow[0], cx, cy, S * (.5 + Math.max(0, after) * .7), S * (.5 + Math.max(0, after) * .7), f * .9);
      put(glow[1], cx, cy, S * 1.5, S * .9, f * .7);
      put(glow[0], cx, cy, S * 2.2 * Math.min(1, .2 + Math.max(0, after) * 4), S * .012, f * 1.2); put(glow[1], cx, cy, S * 2.6, S * .05, f * .8);
      if (after > 0 && after < 1.3) { const q = after / 1.3; x.strokeStyle = `rgb(${tint})`; for (let i = 0; i < 7; i++) { const rad = S * .6 * (1 - (1 - q) ** 3) * (1 - i * .035); x.globalAlpha = (1 - q) ** 2 * .1 * (1 - i / 8); x.lineWidth = S * (.003 + .006 * i); x.beginPath(); x.ellipse(cx, cy, rad, rad * .5, 0, 0, 6.3); x.stroke(); } }
      put(glow[1], cx, cy, S * .95, S * .62, ease(after / .5) * .28 * (1 - leave)); // the light it leaves behind
    }
    requestAnimationFrame(frame);
  })();
  introSound();
}
function endBoot(why = "finished") {
  if (!booting || !loaded) return;
  if (sceneFrom) post("log", { text: `opening: ${typeof why === "string" ? why : "finished"} after ${((Date.now() - sceneFrom) / 1000).toFixed(1)}s` }, () => {});
  booting = 0; clearTimeout(bootTimer);
  if (intro) { const t = audio.currentTime; intro.gain.cancelScheduledValues(t); intro.gain.setValueAtTime(intro.gain.value, t); intro.gain.linearRampToValueAtTime(0, t + 1.6); intro = null; }
  body.classList.remove("booting"); body.classList.add("arriving"); setTimeout(() => body.classList.remove("arriving"), 1500);
  const b = $("#boot"); b.classList.add("gone"); setTimeout(() => { b.remove(); applyMotion(); offerMotion(); }, 950);
}

/* ---------- Updates ---------- */
let updating = false, ready = "";
const outdated = () => shown().filter(g => g.installed && g.updatePending);
function drawUpdates() {
  // The number is games only. A new Tandem is named, so it can't be mistaken for one.
  const n = outdated().length, text = n ? `${n} game update${n === 1 ? "" : "s"}` : ready ? "New Tandem" : "";
  $("#updates b").textContent = text;
  $("#updates").classList.toggle("some", !!text);
  $("#updates").setAttribute("aria-label", text || "Updates");
}
function updateItems() {
  const list = outdated().map(g => g.name), items = [];
  if (!problems.steam) items.push({ note: list.length ? `${list.length} Steam game${list.length === 1 ? " needs" : "s need"} an update: ${list.slice(0, 5).join(", ")}${list.length > 5 ? ` and ${list.length - 5} more` : ""}.` : "Your Steam games are up to date." });
  if (list.length) items.push({ text: "Update Steam games", count: list.length, do: () => updateGames("steam") });
  if (!problems.epic) items.push({ text: "Check in Epic", do: () => updateGames("epic") });
  items.push("-", ready ? { text: updating ? "Updating Tandem…" : `Update Tandem to ${ready}`, do: installUpdate } : { text: "Check for Tandem updates", do: () => checkTandem(true) });
  return items;
}
const updatesMenu = () => menu($("#updates"), updateItems());
async function updateGames(store) {
  if (!await post("updates", { store })) return;
  toast(store === "steam" ? "Opening Steam's downloads. Start the updates there, and the number here goes down as they finish." : "Opening your Epic library. Games with an update show an Update button.");
}
async function checkTandem(asked) {
  if (updating) return;
  if (asked) toast("Checking for updates…");
  let r;
  try { r = await get("update"); } catch { r = { error: "Couldn't check for updates. Try again." }; }
  ready = r.version || ready;
  drawUpdates();
  if (asked) toast(ready ? `Tandem ${ready} is ready. Open Updates to install it.` : r.error || `Tandem is up to date. This is version ${version}.`);
}
async function installUpdate() {
  if (updating) return;
  if (JSON.parse(runningKey).length) return toast("Close your game first, then update Tandem.");
  updating = true;
  toast("Downloading the new Tandem…");
  if (await post("update")) toast("Updated. Tandem is restarting.");
  updating = false;
}

/* ---------- Adding your own ---------- */
let draft = null;
async function addGame() {
  const p = await post("pick", { kind: "program" });
  if (p && p.path) editor({ id: "", name: p.name, path: p.path, args: "" });
}
function editor(g) {
  draft = { id: g.id, path: g.path, cover: "", hero: "", clear: false, g };
  opener = document.activeElement;
  $("#edtitle").textContent = g.id ? "Edit details" : "Add to Tandem";
  $("#edname").value = g.name; $("#edargs").value = g.args || "";
  $("#ederror").textContent = "";
  $("#toast").classList.remove("on");
  $("#editor").hidden = $("#scrim").hidden = false; body.classList.add("editing");
  drawEditor();
  $("#edname").focus(); $("#edname").select();
}
const file = p => p.split(/[\\/]/).pop();
function drawEditor() {
  $("#edpath").textContent = "\u200e" + draft.path; $("#edpath").title = draft.path;
  const label = (kind, had, name) => { $(`[data-pick=${kind}]`).textContent = draft[kind] ? file(draft[kind]).slice(0, 26) : had && !draft.clear ? `Change ${name}` : `Choose ${name}`; };
  label("cover", draft.g.hasCover, "cover"); label("hero", draft.g.hasHero, "background");
  $("#edclear").hidden = !(draft.cover || draft.hero || (!draft.clear && (draft.g.hasCover || draft.g.hasHero)));
  const g = { ...draft.g, name: $("#edname").value || "Name" };
  const plain = !g.id || draft.clear || draft.cover;
  $("#preview").replaceChildren(picture(plain ? { id: "", store: "", name: draft.cover ? "New cover: " + file(draft.cover) : g.name } : g));
}
async function pickFor(kind) {
  const p = await post("pick", { kind: kind === "program" || kind === "file" ? kind : "picture" });
  if (!p || !p.path || !draft) return;
  if (kind === "program") { draft.path = p.path; if (!draft.id) $("#edname").value = p.name; }
  else if (kind === "file") { const a = $("#edargs"); a.value = (a.value.trim() + ` "${p.path}"`).trim(); }
  else draft[kind] = p.path;
  drawEditor();
}
function closeEditor() { $("#editor").hidden = $("#scrim").hidden = true; body.classList.remove("editing"); draft = null; (opener?.isConnected && opener.offsetParent ? opener : view === "home" ? tileNow() : $("#play"))?.focus({ preventScroll: true }); }
async function saveEditor() {
  if (!draft || draft.busy) return;
  draft.busy = true;
  const isNew = !draft.id, name = $("#edname").value.trim(), clear = draft.clear;
  const r = await post("custom", { id: draft.id, name, path: draft.path, args: $("#edargs").value, cover: draft.cover, hero: draft.hero, clearCover: clear, clearHero: clear }, t => { $("#ederror").textContent = t; });
  if (!r) { draft.busy = false; return; }
  await load(false);
  closeEditor();
  if (isNew) {
    picked = games.find(g => g.id === r.id) || picked;
    go("hub"); drawStage(true); toast(`${name} added to Tandem.`);
  } else toast("Changes saved.");
}
async function forget(g) {
  if (!await post("forget", { id: g.id })) return;
  if (view === "hub") go("library", false);
  await load(false);
  toast(`${g.name} removed from Tandem. The program itself is still on your PC.`);
  (view === "home" ? tileNow() : $("#grid .card") || $(".chip"))?.focus({ preventScroll: true });
}

/* ---------- Folders ---------- */
let answer = null;
const askOpen = () => !$("#askform").hidden;
function ask(title, value, yes, run) {
  opener = document.activeElement;
  answer = run;
  $("#asktitle").textContent = title; $("#askbox").value = value; $("#askyes").textContent = yes; $("#askerror").textContent = "";
  $("#toast").classList.remove("on");
  $("#askform").hidden = $("#scrim").hidden = false; body.classList.add("editing");
  $("#askbox").focus(); $("#askbox").select();
}
function closeAsk() { $("#askform").hidden = $("#scrim").hidden = true; body.classList.remove("editing"); answer = null; (opener?.isConnected && opener.offsetParent ? opener : view === "home" ? tileNow() : $("#folders .chip"))?.focus({ preventScroll: true }); }
const refuse = t => { $("#askerror").textContent = t; };
function newFolder(g) {
  ask(g ? `New folder for ${g.name}` : "New folder", "", "Create", async name => {
    const r = await post("group", { name, game: g?.id || "" }, refuse);
    if (!r) return;
    await load(false); closeAsk();
    if (view === "library" && !g) showOnly("f:" + r.id);
    toast(g ? `${g.name} is in ${name}.` : `${name} is ready. Right-click any game and choose Folders to add it.`);
  });
}
function folderMenu(f, from, at) {
  menu(from, [{ note: f.name, head: true },
    { text: "Rename", do: () => ask("Rename folder", f.name, "Save", async name => { if (await post("group", { id: f.id, name }, refuse)) { await load(false); closeAsk(); } }) },
    { text: "Delete folder", do: async () => { if (await post("group", { id: f.id, remove: true })) { await load(false); toast(`${f.name} deleted. The games in it are still in your library.`); } } }], at);
}
function folderPicker(g, from, at) {
  menu(from, [{ note: `Folders for ${g.name}`, head: true },
    ...folders.map(f => ({ text: f.name, on: f.games.includes(g.id), do: async on => { await post("ingroup", { group: f.id, id: g.id, in: on }); await load(false); } })),
    ...(folders.length ? ["-"] : []), { text: "New folder", do: () => newFolder(g) }], at);
}

/* ---------- Your own pictures ---------- */
function picturesMenu(g, from, at) {
  const set = async kind => {
    const p = await post("pick", { kind: "picture" });
    if (p && p.path && await post("pictures", { id: g.id, [kind]: p.path })) { await load(false); toast("Picture changed."); }
  };
  menu(from, [{ note: `Pictures for ${g.name}`, head: true }, { text: "Choose cover", do: () => set("cover") }, { text: "Choose background", do: () => set("hero") },
    ...(g.ownPictures ? ["-", { text: "Use the original pictures", do: async () => { if (await post("pictures", { id: g.id, clear: true })) { await load(false); toast("Original pictures are back."); } } }] : [])], at);
}

/* ---------- Pick for me ---------- */
let chosen = "", passed = [], spin = 0;
function pickForMe() {
  // Chooses from whatever the Library is showing, favouring games you haven't touched.
  let pool = games.filter(g => matches(g) && !g.noMods && !g.hidden);
  if (!pool.length) return toast("There's nothing here to pick from.");
  if (pool.length > 1) { const rest = pool.filter(g => !passed.includes(g.id)); if (rest.length) pool = rest; else { const last = passed.at(-1); passed = []; pool = pool.filter(g => g.id !== last); } }
  const fresh = pool.filter(g => !g.lastPlayed && !g.minutes);
  const from = fresh.length ? fresh : [...pool].sort((a, b) => a.lastPlayed - b.lastPlayed).slice(0, Math.max(1, Math.ceil(pool.length / 2)));
  const g = from[Math.floor(Math.random() * from.length)];
  passed.push(g.id);
  $("#why").textContent = !g.lastPlayed && !g.minutes ? "Picked for you. You haven't played this yet." : `Picked for you. You last played this ${when(g.lastPlayed)}.`;
  const names = games.filter(matches).map(x => x.name), run = ++spin;
  const land = () => { if (run !== spin) return; body.classList.remove("spinning"); picked = g; chosen = g.id; drawStage(true); $("#play").focus({ preventScroll: true }); chime(); };
  picked = g; chosen = g.id;
  if (view !== "hub") go("hub");
  if (names.length < 3 || isStill()) return land();
  body.classList.add("spinning"); $("#stage").classList.remove("haslogo"); $("#logo").hidden = true; delete $("#logo").dataset.src;
  let step = 0;
  (function turn() { if (run !== spin) return; if (step++ > 9) return land(); $("#stage").classList.remove("haslogo"); $("#logo").hidden = true; $("#name").textContent = names[Math.floor(Math.random() * names.length)]; tick(.8 + step / 20); setTimeout(turn, 45 + step * 11); })();
}

/* ---------- Mods ---------- */
const sites = { nexus: "Nexus Mods", gamebanana: "GameBanana", thunderstore: "Thunderstore" };
// Games whose anti-cheat can ban an account for changed files.
const strict = /^(fortnite|tom clancy's rainbow six siege|rocket league|valorant|league of legends|counter-strike 2|apex legends|call of duty)/i;
const extra = {
  "beamngdrive": [["BeamNG repository", "https://www.beamng.com/resources/"]],
  "assettocorsa": [["Overtake", "https://www.overtake.gg/downloads/"]],
};
let modGame = null, modFrom = "home", modSite = "", modSort = "popular", modRun = 0, modPages = {}, modInfo = {};
async function openMods(g) {
  sitePicked = false;
  modFrom = view === "home" && row.some(r => r.id === g.id) ? "home" : "hub";
  picked = g; modGame = g; modSite = ""; modPages = {}; modInfo = {};
  $("#mq").value = "";
  $("#modtitle").textContent = `Mods for ${g.name.replace(/[™®©]/g, "")}`;
  $("#modwarn").hidden = !strict.test(g.name);
  $("#modwarn").textContent = `${g.name.replace(/[™®©]/g, "")} uses anti-cheat. Changing its files or using mods online can get your account banned.`;
  drawStage(false); drawTools(); go("mods");
  loadMods();
  try { modInfo = await get("modsinfo?id=" + encodeURIComponent(g.id)); drawTools(); } catch { /* the buttons just stay hidden */ }
}
function drawTools() {
  const b = (text, run) => { const x = el("button", { className: "chip", textContent: text, onclick: run }); x.dataset.nav = ""; return x; };
  const list = [];
  if (modInfo.folder) list.push(b("Open mods folder", () => post("modsfolder", { id: modGame.id })));
  if (modGame.workshop) list.push(b("Steam Workshop", () => post("workshop", { id: modGame.id })));
  for (const [name, url] of extra[plain(modGame.name).replace(/[^a-z0-9]/g, "")] || []) list.push(b(name, () => post("link", { url })));
  $("#modtools").replaceChildren(...list);
}
const askMods = (site, page) => get("mods?" + new URLSearchParams({ id: modGame.id, site, sort: modSort, page, q: $("#mq").value.trim() })).catch(() => ({ state: "error", mods: [], total: 0 }));
async function loadMods() {
  const run = ++modRun;
  modPages = {};
  drawMods();
  await Promise.all(Object.keys(sites).map(async s => {
    const p = await askMods(s, 1);
    if (run !== modRun) return;
    modPages[s] = { ...p, page: 1, site: p.page };
    if (!modSite || Object.keys(modPages).length === 3) chooseSite();
    drawMods();
  }));
}
// Open on whichever site has the most, until you pick one yourself.
let sitePicked = false;
function chooseSite() {
  if (sitePicked && modPages[modSite] && modPages[modSite].state !== "none") return;
  const best = Object.keys(modPages).filter(s => modPages[s].state === "ok" && modPages[s].total).sort((a, b) => modPages[b].total - modPages[a].total)[0];
  if (best) modSite = best;
  else if (Object.keys(modPages).length === 3) modSite = Object.keys(sites).find(s => ["key", "error", "ok"].includes(modPages[s].state)) || "";
}
function drawMods() {
  const hadSite = document.activeElement?.dataset?.site, hadSort = document.activeElement?.dataset?.sort, all = Object.keys(modPages).length === 3;
  $("#modsites").replaceChildren(...Object.entries(sites).filter(([s]) => modPages[s] && modPages[s].state !== "none").map(([s, name]) => {
    const p = modPages[s], b = el("button", { className: "chip", onclick: () => { modSite = s; sitePicked = true; drawMods(); $("#modgrid").scrollTop = 0; } }, name);
    if (p.state === "ok") b.append(el("span", { textContent: p.total.toLocaleString() }));
    b.dataset.nav = ""; b.dataset.site = s; b.setAttribute("aria-pressed", s === modSite);
    return b;
  }));
  $("#modsort").replaceChildren(...[["popular", "Popular"], ["new", "Newest"]].map(([k, t]) => {
    const b = el("button", { className: "chip", textContent: t, onclick: () => { if (modSort !== k) { modSort = k; loadMods(); } } });
    b.dataset.nav = ""; b.dataset.sort = k; b.setAttribute("aria-pressed", k === modSort);
    return b;
  }));
  if (hadSite) $(`[data-site=${hadSite}]`)?.focus();
  if (hadSort) $(`[data-sort=${hadSort}]`)?.focus();
  const grid = $("#modgrid"), p = modPages[modSite], q = $("#mq").value.trim();
  const note = (text, label, run) => { const box = el("div", { className: "modnote" }, el("p", { textContent: text })); if (label) { const b = el("button", { textContent: label, onclick: run }); b.dataset.nav = ""; box.append(b); } grid.replaceChildren(box); };
  if (!p) {
    if (!all) return grid.replaceChildren(...Array.from({ length: 8 }, () => el("div", { className: "mod ghost" })));
    return note(q ? `No mods match “${q}”.` : "None of these sites have mods for this game.");
  }
  if (p.state === "key") return note("Nexus Mods wants to know who's asking before it shows its mods. Connect it with your free personal key.", "Connect Nexus Mods", openKey);
  if (p.state === "error") return note(`Couldn't reach ${sites[modSite]}. It may be busy, or you may be offline.`, "Try again", loadMods);
  if (!p.mods.length) return note(q ? `No mods on ${sites[modSite]} match “${q}”.` : `${sites[modSite]} doesn't have any mods for this game yet.`);
  const at = grid.scrollTop, had = document.activeElement?.dataset?.mod, more = document.activeElement?.id === "moremods";
  const cards = p.mods.map((m, i) => modCard(m, i));
  if (p.more) { const b = el("button", { id: "moremods", textContent: "Show more", onclick: () => moreMods(b) }); b.dataset.nav = ""; cards.push(b); }
  grid.replaceChildren(...cards);
  grid.scrollTop = at;
  if (more) grid.children[p.from || 0]?.focus({ preventScroll: true }); else if (had) grid.querySelector(`[data-mod="${had}"]`)?.focus({ preventScroll: true });
}
const short = n => n >= 1e6 ? (n / 1e6).toFixed(1).replace(".0", "") + "M" : n >= 1e4 ? Math.round(n / 1e3) + "K" : n.toLocaleString();
function modCard(m, i) {
  const shot = el("div", { className: "shot" + (modSite === "thunderstore" ? " small" : "") });
  shot.style.setProperty("--h", hue(m.name));
  if (m.image) { const img = el("img", { alt: "", loading: "lazy", decoding: "async", draggable: false }); img.onload = () => img.classList.add("in"); img.onerror = () => img.remove(); img.src = "/modart?u=" + encodeURIComponent(m.image); shot.append(img); }
  const facts = [m.downloads ? short(m.downloads) + " downloads" : m.views ? short(m.views) + " views" : "", m.updated ? "updated " + ago(m.updated).replace(/^(Today|Yesterday)$/, s => s.toLowerCase()) : ""].filter(Boolean).join(", ");
  const c = el("button", { className: "mod", title: `Open ${m.name} on ${sites[modSite]}`, onclick: async () => { if (await post("link", { url: m.url })) toast(`Opening ${m.name} in your web browser.`); } }, shot,
    el("div", { className: "text" }, el("strong", { textContent: m.name }), el("span", { className: "by", textContent: m.author ? "by " + m.author : "" }), el("span", { className: "sum", textContent: m.summary }), el("span", { className: "by", textContent: facts })));
  c.dataset.nav = ""; c.dataset.mod = i;
  return c;
}
async function moreMods(b) {
  const p = modPages[modSite], run = modRun, site = modSite;
  if (p.busy) return;
  p.busy = true; b.textContent = "Loading…";
  const next = await askMods(site, p.page + 1);
  p.busy = false;
  if (run !== modRun) return;
  if (next.state !== "ok") { b.textContent = "Show more"; return toast(`Couldn't load more from ${sites[site]}. Try again.`); }
  p.from = p.mods.length; p.mods = p.mods.concat(next.mods); p.more = next.more; p.page++;
  if (site === modSite) drawMods();
}
const keyOpen = () => !$("#keyform").hidden;
/* ---------- Best settings ---------- */
const tuneOpen = () => !$("#tune").hidden;
const modal = () => draft ? $("#editor") : askOpen() ? $("#askform") : keyOpen() ? $("#keyform") : tuneOpen() ? $("#tune") : centerOpen() ? $("#center") : setOpen() ? $("#setpage") : !$("#motion").hidden ? $("#motion") : null;
let tuning = null; // { g, plan, ask }
const goals = [["fps", "High frame rate"], ["balanced", "Balanced"], ["looks", "Best looking"]];
const chip = n => n.replace(/\((R|TM)\)/gi, "").replace(/^(AMD|NVIDIA|Intel)\s+/i, "").replace(/\s+(\d+-Core )?Processor.*$/i, "").replace(/\s+@.*$/, "").replace(/\s+CPU$/i, "").trim();
async function openTune(g = picked) {
  if (!g) return;
  opener = document.activeElement?.closest("#menu") ? opener : document.activeElement;
  tuning = { g, plan: null, ask: 0 };
  $("#toast").classList.remove("on");
  $("#tunetitle").textContent = `Best settings for ${g.name}`; $("#tunepc").textContent = "Checking your PC…"; $("#tuneerror").textContent = "";
  $("#tunehz").hidden = $("#tuneapply").hidden = $("#tuneundo").hidden = true;
  $("#tunegoals").replaceChildren(); $("#tunebody").replaceChildren();
  $("#tune").hidden = $("#scrim").hidden = false; body.classList.add("editing"); $("#tuneclose").focus();
  await loadTune("");
  if (tuneOpen()) ($("#tuneapply").hidden ? $("#tuneclose") : $("#tuneapply")).focus();
}
function closeTune() { $("#tune").hidden = $("#scrim").hidden = true; body.classList.remove("editing"); tuning = null; (opener?.isConnected && opener.offsetParent ? opener : view === "home" ? tileNow() : view === "hub" ? $("#play") : $("#grid .card"))?.focus({ preventScroll: true }); }
async function loadTune(goal) {
  const t = tuning, n = ++t.ask;
  try { const p = await get(`tune?id=${encodeURIComponent(t.g.id)}&goal=${goal}`); if (tuning !== t || t.ask !== n) return; t.plan = p; if (!goal) { bestHints[t.g.id] = tuneWords(p); $("#besthint").textContent = bestHints[picked?.id] || "Matched to your PC"; } drawTune(); }
  catch { if (tuning === t) $("#tuneerror").textContent = "Tandem couldn't check this game. Try again."; }
}
function drawTune() {
  const { g, plan: p } = tuning, h = p.hardware;
  $("#tunepc").textContent = [chip(h.gpu) || "Unknown graphics card", chip(h.cpu), h.ram && `${h.ram} GB memory`, h.width && `${h.width} × ${h.height}` + (h.hz > 1 ? ` at ${h.hz} Hz` : "")].filter(Boolean).join(", ");
  $("#tunehz").hidden = !(h.maxHz > h.hz + 1);
  $("#tunehz").textContent = `Your screen can run at ${h.maxHz} Hz but Windows is using ${h.hz}. Open display settings`;
  const had = document.activeElement?.dataset?.goal;
  $("#tunegoals").replaceChildren(...goals.map(([k, name]) => { const b = el("button", { type: "button", className: "chip", textContent: name, onclick: () => { $("#tuneerror").textContent = ""; loadTune(k); } }); b.dataset.nav = ""; b.dataset.goal = k; b.setAttribute("aria-pressed", k === p.goal); return b; }));
  if (had) $(`#tunegoals [data-goal=${had}]`).focus();
  const out = [], n = p.changes.length;
  if (n) {
    out.push(el("table", { className: n > 9 ? "many" : "" }, el("tbody", {}, ...p.changes.map(c => el("tr", {}, el("th", { scope: "row", textContent: c.label }), el("td", { textContent: c.from }), el("td", { textContent: "→" }), el("td", { textContent: c.to }))))));
    if (p.same) out.push(el("p", { textContent: p.same === 1 ? "1 other setting is already right." : `${p.same} other settings are already right.` }));
  } else if (p.missing) out.push(el("p", { className: "lead", textContent: `${g.name} hasn't saved any settings yet. Open it once, close it, then come back here.` }));
  else if (p.edits) out.push(el("p", { className: "lead", textContent: "Nothing to change. Everything Tandem can set here is already right for this choice." }));
  else out.push(el("p", { className: "lead", textContent: "Tandem can't change this game's settings by itself. Set these in the game's own menu:" }));
  if (p.tips.length) out.push(el("ul", {}, ...p.tips.map(t => el("li", { textContent: t }))));
  $("#tunebody").replaceChildren(...out); $("#tunebody").scrollTop = 0;
  const hadBtn = document.activeElement;
  $("#tuneapply").hidden = !n; $("#tuneapply").textContent = n === 1 ? "Apply 1 change" : `Apply ${n} changes`;
  $("#tuneundo").hidden = !p.undo;
  if (hadBtn?.hidden) $("#tuneclose").focus();
}
async function applyTune(undo) {
  const t = tuning; if (!t?.plan || t.busy) return;
  t.busy = true; $("#tuneerror").textContent = "";
  const r = await post("tune", { id: t.g.id, goal: t.plan.goal, undo }, m => { $("#tuneerror").textContent = m; });
  t.busy = false;
  if (!r || tuning !== t) return;
  toast(undo ? `Your old settings for ${t.g.name} are back.` : `Done. ${t.g.name} will use the new settings next time you play.`);
  loadTune(t.plan.goal);
}
function openKey() { $("#toast").classList.remove("on"); opener = document.activeElement; $("#keybox").value = ""; $("#keyform").hidden = $("#scrim").hidden = false; body.classList.add("editing"); $("#keyget").focus(); }
function closeKey() { $("#keyform").hidden = $("#scrim").hidden = true; $("#keybox").value = ""; body.classList.remove("editing"); (opener?.isConnected ? opener : $("#modback")).focus({ preventScroll: true }); }
async function saveKey() {
  const key = $("#keybox").value.trim();
  if (!key) return $("#keybox").focus();
  if (!await post("nexuskey", { key })) return;
  closeKey(); modSite = "nexus"; sitePicked = true;
  await loadMods();
  toast(modPages.nexus?.state === "ok" ? "Nexus Mods is connected." : "Nexus Mods didn't accept that key. Check it and try again.");
}

let toastTimer;
function toast(text) { const t = $("#toast"); t.textContent = text; t.classList.add("on"); clearTimeout(toastTimer); toastTimer = setTimeout(() => t.classList.remove("on"), 4200); }

/* ---------- Sound ---------- */
let audio;
const volume = (key, usual) => settings[key] ?? usual;
function speaker() { if (!speaker.g || speaker.g.context !== audio) { speaker.g = audio.createGain(); speaker.g.connect(audio.destination); } speaker.g.gain.value = volume("soundVolume", 50) / 50; return speaker.g; }
function note(freq, at, len, vol) {
  const o = audio.createOscillator(), g = audio.createGain(), t = audio.currentTime + at;
  o.type = "sine"; o.frequency.value = freq;
  g.gain.setValueAtTime(0, t); g.gain.linearRampToValueAtTime(vol, t + .006); g.gain.exponentialRampToValueAtTime(.0001, t + len);
  o.connect(g).connect(speaker()); o.start(t); o.stop(t + len);
}
function sound(f) { if (!settings.sounds || !volume("soundVolume", 50)) return; audio ??= new AudioContext(); if (audio.state !== "running" && !navigator.userActivation?.hasBeenActive) return; audio.resume(); f(); }

/* The player's own sounds, one file for each moment */
const moments = { move: ["Moving around", 2], open: ["Selecting", 3], back: ["Going back", 3], launch: ["Starting a game", 15], start: ["Opening Tandem", 20] };
const samples = {}; // moment -> { path, buf, src }
async function readSample(kind) {
  const path = settings.soundFiles?.[kind];
  if (!path) { delete samples[kind]; return null; }
  if (samples[kind]?.path === path) return samples[kind].ready;
  const s = samples[kind] = { path };
  s.ready = (async () => {
    try { const r = await fetch(`/sound/${kind}?${Date.now()}`); if (!r.ok) throw r.status; audio ??= new AudioContext(); s.buf = await audio.decodeAudioData(await r.arrayBuffer()); return s; }
    catch { s.bad = true; return null; }
  })();
  return s.ready;
}
const readSamples = () => Promise.all(Object.keys(moments).map(readSample));
function playSample(kind) {
  const s = samples[kind];
  if (!s?.buf) return false;
  sound(() => {
    const t = audio.currentTime, src = audio.createBufferSource(), g = audio.createGain(), len = Math.min(s.buf.duration, moments[kind][1]);
    try { s.src?.stop(); } catch { /* already over */ }
    src.buffer = s.buf; src.connect(g).connect(speaker()); s.src = src;
    g.gain.setValueAtTime(.6, t); g.gain.setValueAtTime(.6, t + len * .85); g.gain.linearRampToValueAtTime(0, t + len);
    src.start(t); src.stop(t + len);
  });
  return true;
}
// A rise, a soft thump as the lights join, and a chord that hangs in the air.
let intro = null;
function introSound(test) {
  if (!test && playSample("start")) return;
  sound(() => {
    const c = audio, t = c.currentTime + .03, hit = t + (test ? .9 : meet), out = c.createGain(); out.gain.value = 1.5; out.connect(speaker()); if (!test) intro = out;
    const room = hall(c, out), root = { ps5: 38, ps4: 41, ps3: 40, xbox: 33 }[theme] || 38;
    const tone = (type, f, from, peak, end, vol, pan = 0, to = f) => { const o = c.createOscillator(), g = c.createGain(), p = c.createStereoPanner(); o.type = type; o.frequency.setValueAtTime(f, from); if (to !== f) o.frequency.exponentialRampToValueAtTime(to, end); g.gain.setValueAtTime(.0001, from); g.gain.exponentialRampToValueAtTime(vol, peak); g.gain.exponentialRampToValueAtTime(.0001, end); p.pan.setValueAtTime(pan, from); p.pan.linearRampToValueAtTime(-pan * .3, peak); o.connect(g).connect(p); p.connect(out); p.connect(room); o.start(from); o.stop(end + .05); };
    const len = c.sampleRate * 2.2 | 0, b = c.createBuffer(1, len, c.sampleRate), d = b.getChannelData(0); for (let i = 0; i < len; i++) d[i] = Math.random() * 2 - 1;
    const air = c.createBufferSource(), band = c.createBiquadFilter(), ag = c.createGain(); air.buffer = b; band.type = "bandpass"; band.Q.value = .9; band.frequency.setValueAtTime(260, t); band.frequency.exponentialRampToValueAtTime(3200, hit); ag.gain.setValueAtTime(.0001, t); ag.gain.exponentialRampToValueAtTime(.05, hit - .04); ag.gain.exponentialRampToValueAtTime(.0001, hit + .45); air.connect(band).connect(ag); ag.connect(out); ag.connect(room); air.start(t); air.stop(hit + .5);
    tone("sine", hz(root + 24), t, hit - .05, hit + .5, .035, -.9, hz(root + 31)); tone("sine", hz(root + 36), t, hit - .05, hit + .5, .028, .9, hz(root + 31));
    tone("sine", hz(root - 2 + 12), hit, hit + .02, hit + 1.5, .22, 0, hz(root - 5));
    [12, 19, 24, 26, 31].forEach((n, i) => { tone("triangle", hz(root + n), hit + i * .035, hit + .12 + i * .06, hit + 3.6, .05 - i * .005, (i % 2 ? .5 : -.5)); });
    [43, 48, 50, 55].forEach((n, i) => tone("sine", hz(root + n), hit + .25 + i * .13, hit + .27 + i * .13, hit + 2.4 + i * .1, .022, i % 2 ? .6 : -.6));
  });
}
const pitch = { ps5: 620, ps4: 740, ps3: 1180, xbox: 430 };
const tick = (k = 1, kind = "move") => playSample(kind) || sound(() => note((pitch[theme] || 620) * k, 0, theme === "ps3" ? .045 : .07, theme === "ps3" ? .02 : .035));
/* ---------- Music ---------- */
// Written for Tandem and made live, so there are no recordings. Notes are MIDI numbers.
// Each theme: its chords, how long one lasts, the pad's sound, and notes the bells may choose from.
const scores = {
  ps5: { len: 11, pad: "triangle", bright: 900, bell: .05, every: 2.6, chords: [[38, 57, 62, 66, 73], [43, 59, 62, 69, 74], [35, 57, 62, 66, 71], [40, 55, 62, 67, 71]], bells: [74, 78, 81, 83, 86, 90] },
  ps4: { len: 9, pad: "sawtooth", bright: 480, bell: .045, every: 1.9, chords: [[41, 57, 60, 64, 67], [45, 55, 60, 64, 71], [38, 57, 60, 65, 72], [43, 58, 62, 65, 69]], bells: [72, 76, 77, 79, 84] },
  ps3: { len: 14, pad: "sine", bright: 2400, bell: .032, every: 3.7, chords: [[40, 59, 66, 71, 76], [37, 56, 64, 71, 76], [45, 59, 64, 68, 73]], bells: [83, 88, 90, 92, 95] },
  xbox: { len: 8, pad: "sawtooth", bright: 340, bell: .04, every: 1, chords: [[33, 52, 57, 59, 64], [29, 53, 57, 60, 64], [36, 52, 55, 62, 67], [31, 50, 55, 59, 62]], bells: [69, 71, 72, 76, 79] }
};
const hz = n => 440 * 2 ** ((n - 69) / 12);
function hall(c, out) { // an echo, as in a large room
  const n = c.sampleRate * 4 | 0, b = c.createBuffer(2, n, c.sampleRate);
  for (let ch = 0; ch < 2; ch++) { const d = b.getChannelData(ch); for (let k = 0; k < n; k++) d[k] = (Math.random() * 2 - 1) * (1 - k / n) ** 3; }
  const v = c.createConvolver(), g = c.createGain(); v.buffer = b; g.gain.value = .5; v.connect(g).connect(out); return v;
}
function bar(c, out, room, name, n, t) { // one chord and the bells over it; returns when the next begins
  const s = scores[name], chord = s.chords[n % s.chords.length], low = c.createBiquadFilter();
  low.type = "lowpass"; low.Q.value = .4;
  low.frequency.setValueAtTime(s.bright * .6, t); low.frequency.linearRampToValueAtTime(s.bright * 1.25, t + s.len * .6); low.frequency.linearRampToValueAtTime(s.bright * .6, t + s.len * 1.5);
  low.connect(out); low.connect(room);
  chord.forEach((note, k) => [-5, 5].forEach(cents => {
    const o = c.createOscillator(), g = c.createGain(), loud = (k ? .03 : .06) * (s.pad === "sawtooth" ? .8 : 1);
    o.type = k ? s.pad : "sine"; o.frequency.value = hz(note); o.detune.value = cents + (k - 2) * .8;
    g.gain.setValueAtTime(0, t); g.gain.linearRampToValueAtTime(loud, t + s.len * .42); g.gain.setValueAtTime(loud, t + s.len * .85); g.gain.linearRampToValueAtTime(0, t + s.len * 1.45);
    o.connect(g).connect(low); o.start(t); o.stop(t + s.len * 1.5);
  }));
  for (let at = s.every * .5; at < s.len; at += s.every) {
    if (Math.random() < .3) continue;
    const fits = s.bells.filter(b => chord.some(x => [0, 2, 3, 4, 5, 7].includes((b - x + 120) % 12))), b = fits[Math.random() * fits.length | 0], when = t + at + Math.random() * .12;
    [[1, 1], [2.01, .22]].forEach(([m, v]) => {
      const o = c.createOscillator(), g = c.createGain(); o.frequency.value = hz(b) * m;
      g.gain.setValueAtTime(0, when); g.gain.linearRampToValueAtTime(s.bell * v * (.6 + Math.random() * .4), when + .02); g.gain.exponentialRampToValueAtTime(.0001, when + 3.2);
      o.connect(g); g.connect(room); g.connect(out); o.start(when); o.stop(when + 3.3);
    });
  }
  return t + s.len;
}
let band = null, own = null, ownBroken = "";
const loudness = () => volume("musicVolume", [0, 30, 60, 100][settings.musicLevel || 2]) / 100;
const wantMusic = () => "theme" in settings && !settings.noMusic && !launching && !booting && !document.hidden && document.hasFocus() && !body.classList.contains("playing");
function stopBand(b, secs) { b.gone = true; const g = b.main.gain, t = b.c.currentTime; g.cancelScheduledValues(t); g.setValueAtTime(g.value, t); g.linearRampToValueAtTime(0, t + secs); setTimeout(() => b.c.close(), secs * 1000 + 200); }
function music() {
  const on = wantMusic(), file = settings.musicFile && settings.musicFile !== ownBroken ? settings.musicFile : "";
  // The player's own file
  if (own && own.file !== file) { own.pause(); own.removeAttribute("src"); own = null; }
  if (file) {
    if (!own && on) { own = new Audio("/music?" + Date.now()); own.file = file; own.loop = true; own.volume = 0; own.onerror = () => { if (own?.file !== file) return; ownBroken = file; own = null; toast("Tandem couldn't play that music file, so it's using the theme's music."); }; }
    if (own) { const to = on ? loudness() * .7 : 0; own.volume = Math.abs(to - own.volume) < .05 ? to : own.volume + Math.sign(to - own.volume) * .05; if (on && own.paused) own.play().catch(() => {}); if (!on && !own.volume && !own.paused) own.pause(); }
  }
  // The theme's music
  const name = on && !file ? theme : "";
  if (band && band.name !== name) { stopBand(band, name ? 2 : .8); band = null; }
  if (!name) return;
  if (!band) {
    const c = new AudioContext(), main = c.createGain(), squeeze = c.createDynamicsCompressor(); main.gain.value = 0; main.connect(squeeze).connect(c.destination);
    band = { c, main, name, room: hall(c, main), n: 0, next: 0 };
  }
  if (band.c.state !== "running") { band.c.resume(); return; } // waits for the first press where the browser insists
  const t = band.c.currentTime, to = loudness();
  if (band.to !== to) { band.main.gain.cancelScheduledValues(t); band.main.gain.setTargetAtTime(to, t, band.to === undefined ? 1.6 : .2); band.to = to; }
  if (!band.next) band.next = t + .1;
  while (band.next < t + 3) band.next = bar(band.c, band.main, band.room, band.name, band.n++, band.next);
}
setInterval(music, 120);

const chime = () => playSample("launch") || sound(() => { note(392, 0, .5, .04); note(587, .08, .6, .04); note(784, .16, .8, .035); });

/* ---------- Arrow keys and controller ---------- */
function move(dir) {
  body.classList.remove("mouse"); body.classList.add("nocursor");
  const menuOpen = !$("#menu").hidden, here = document.activeElement, editing = !!modal(), scope = menuOpen ? $("#menu") : modal() || document;
  if (tuneOpen() && (dir === "up" || dir === "down")) { const b = $("#tunebody"), was = b.scrollTop; b.scrollTop += dir === "up" ? -90 : 90; if (b.scrollTop !== was) return; }
  const all = [...scope.querySelectorAll("[data-nav]")].filter(e => e.offsetParent !== null || e.closest("#menu,#editor,#keyform,#askform,#tune,#center,#setpage,#motion") || getComputedStyle(e).position === "fixed").filter(e => e.getClientRects().length && !e.closest("[hidden]"));
  if (!all.includes(here)) return (menuOpen || editing ? all[0] : view === "home" ? tileNow() : view === "hub" ? $("#play") : view === "mods" ? $("#modback") : $("#grid .card") || all[0])?.focus({ preventScroll: true });
  const inRow = here.classList.contains("tile"), side = dir === "left" || dir === "right";
  if (theme === "ps3" && view === "home" && !menuOpen && !editing) { // the list runs down, the icons run across
    const t = here[dir === "up" ? "previousElementSibling" : "nextElementSibling"];
    if (inRow && side) return (dir === "left" ? $("#updates") : "lib" in here.dataset ? $("[data-go=library]") : $("#play")).focus({ preventScroll: true });
    if (inRow) return (t || (dir === "up" ? $("[data-go=home]") : here)).focus({ preventScroll: true });
    if (here.closest("#top") && dir === "down" || here.id === "play" && dir === "left") return tileNow()?.focus({ preventScroll: true });
  }
  if (inRow && side) { (dir === "left" ? here.previousElementSibling : here.nextElementSibling)?.focus({ preventScroll: true }); return; }
  if (menuOpen) { if (!side) all[(all.indexOf(here) + (dir === "down" ? 1 : all.length - 1)) % all.length].focus(); return; }
  if (inRow && dir === "down" && theme !== "xbox") { if (picked && !("lib" in here.dataset)) $("#play").focus(); return; }
  if (here.type === "range" && side) { dir === "left" ? here.stepDown() : here.stepUp(); here.oninput(); return; }
  if (setOpen() && dir === "left" && here.closest("#setpanel")) return $("#setlist [aria-current]").focus();
  if (setOpen() && dir === "right" && here.closest("#setlist")) return $("#setpanel [data-nav]")?.focus();
  const a = here.getBoundingClientRect(), ax = a.left + a.width / 2, ay = a.top + a.height / 2;
  let best = null, cost = Infinity;
  for (const e of all) {
    if (e === here) continue;
    const b = e.getBoundingClientRect(), dx = b.left + b.width / 2 - ax, dy = b.top + b.height / 2 - ay;
    const along = { left: -dx, right: dx, up: -dy, down: dy }[dir], across = Math.abs(side ? dy : dx);
    if (along < 4 || (side && across > Math.max(a.height, b.height) * .6) || (!side && along < a.height * .4)) continue;
    const c = along * (side ? 1 : 2.2) + across * (side ? 3 : 1);
    if (c < cost) { cost = c; best = e; }
  }
  if (!best) return;
  if (best.classList.contains("tile")) best = tileNow();
  best.focus({ preventScroll: true });
  if (best.matches(".card,.mod,#moremods,#setpanel *")) best.scrollIntoView({ block: "nearest", behavior: "smooth" });
  if (!best.classList.contains("tile")) tick(.9);
}
function press() { const e = document.activeElement; if (e.classList.contains("tile") && !("lib" in e.dataset)) play(); else if (e !== body) e.click(); }
function toLibrary(search) { if (view !== "library") go("library"); if (search) { $("#q").focus(); $("#q").select(); } }

addEventListener("keydown", e => {
  if (modal()) {
    if (e.key === "Tab") { const f = [...modal().querySelectorAll("[data-nav]")].filter(x => x.offsetParent), i = f.indexOf(document.activeElement); e.preventDefault(); body.classList.remove("mouse"); f[(i + (e.shiftKey ? f.length - 1 : 1)) % f.length].focus(); return; }
    if (e.key === "F5" || e.key === "F11" || (e.ctrlKey && "rf".includes(e.key.toLowerCase()))) return e.preventDefault();
    if (!/^Arrow(Up|Down|Left|Right)$|^Escape$/.test(e.key)) return;
  }
  const typing = e.target.matches?.("input"), dir = { ArrowLeft: "left", ArrowRight: "right", ArrowUp: "up", ArrowDown: "down" }[e.key];
  if (dir && !(typing && (dir === "left" || dir === "right"))) { e.preventDefault(); return move(dir); }
  if (e.key === "Escape") { e.preventDefault(); tick(.72, "back"); return back(); }
  if (e.key === "F11") { e.preventDefault(); settings.fullscreen = !settings.fullscreen; return void save(); }
  if (e.key === "F5" || (e.ctrlKey && e.key.toLowerCase() === "r")) { e.preventDefault(); return void rescan(); }
  if (typing && e.target.id === "mq") { if (e.key === "Enter") { e.preventDefault(); $("#modgrid .mod:not(.ghost)")?.focus(); } return; }
  if (typing) { if (e.key === "Enter") { e.preventDefault(); $("#grid .card")?.focus(); } return; }
  if (e.key === "/" || (e.ctrlKey && e.key.toLowerCase() === "f")) { e.preventDefault(); if (view === "mods") return $("#mq").focus(); return toLibrary(true); }
  if (e.key === "Enter" && e.target.classList?.contains("tile") && !("lib" in e.target.dataset)) { e.preventDefault(); if (!e.repeat) play(); return; }
  if (e.key === "Tab") body.classList.remove("mouse");
});
// One sound for choosing something and one for going back, wherever it happens.
const leaving = "#back,#setback,#modback,#tuneclose,#askno,#keycancel,#edcancel";
addEventListener("click", e => {
  const b = e.target.closest?.("button[data-nav]");
  if (!b || b.matches("#play,.tile:not([data-lib]),.hear")) return;
  b.matches(leaving) ? tick(.72, "back") : tick(1.25, "open");
});
addEventListener("contextmenu", e => {
  if (e.target.matches?.("input")) return;
  e.preventDefault();
  if (modal()) return;
  closeMenu();
  const shelf = e.target.closest?.("[data-folder]"), f = shelf && folders.find(f => f.id === shelf.dataset.folder);
  if (f) return folderMenu(f, shelf, { x: e.clientX, y: e.clientY });
  const spot = document.elementsFromPoint(e.clientX, e.clientY).map(x => x.closest(".tile,.card,#stage")).find(Boolean) || e.target.closest?.(".tile,.card,#stage");
  if (!spot || "lib" in spot.dataset) return;
  const g = spot.id === "stage" ? picked : spot.classList.contains("card") ? games.find(g => g.id === spot.dataset.id) : row[[...$("#track").children].indexOf(spot)];
  if (!g) return;
  if (spot.classList.contains("tile")) choose(row.indexOf(g));
  gameMenu(g, spot.id === "stage" ? $("#play") : spot, e.button === 2 ? { x: e.clientX, y: e.clientY } : null);
});
addEventListener("pointerdown", () => body.classList.add("mouse"), true);
let glide = 0;
addEventListener("pointermove", e => {
  if (e.movementX || e.movementY) body.classList.remove("nocursor");
  if (glide) return; // the artwork leans a little away from the pointer
  glide = requestAnimationFrame(() => { glide = 0; $("#backdrop").style.setProperty("--lean", `${((.5 - e.clientX / innerWidth) * 1.1).toFixed(2)}rem ${((.5 - e.clientY / innerHeight) * .7).toFixed(2)}rem`); });
}, { passive: true });
// The first press during the opening scene or a launch only skips it.
for (const kind of ["keydown", "click", "contextmenu"]) addEventListener(kind, e => {
  if (!booting && !launching) return;
  e.preventDefault(); e.stopImmediatePropagation();
  if (e.repeat) return;
  endBoot(`skipped with ${e.type === "keydown" ? "the keyboard" : "the mouse"}`); if (Date.now() - launching > 400) endLaunch();
}, true);
$("#row").addEventListener("wheel", e => {
  const now = Date.now();
  if (now - (scrolled || 0) < 110 || Math.abs(e.deltaY + e.deltaX) < 8) return;
  scrolled = now;
  const i = row.findIndex(g => g.id === picked?.id) + Math.sign(e.deltaY + e.deltaX);
  if (row[i]) choose(i);
}, { passive: true });
let scrolled = 0;

const padKeys = ["left", "right", "up", "down", "ok", "no", "find", "more", "lb", "rb", "menu", "center"], held = {};
let padKind = "";
function hints() {
  const f = $("#hints"), menuKey = padKind === "ps" ? "Options" : "Menu";
  f.hidden = !padKind;
  if (!padKind) return;
  const [ok, no, more] = padKind === "ps" ? ["Cross", "Circle", "Triangle"] : ["A", "B", "Y"];
  const list = view === "mods" ? [[ok, "Open"], [no, "Back"]] : view === "library" ? [[ok, "Open"], [more, "Game options"], [no, "Back"]] : [[ok, "Select"], [more, "Game options"], [no, "Back"]];
  f.replaceChildren(...[...list, [padKind === "ps" ? "Create" : "View", "Control centre"], [menuKey, "Settings"]].map(([k, t]) => el("span", {}, el("b", { textContent: k }), t)));
}
let resting = new Set();
function freshPress(p) { // true only for a button seen up first, then down
  let hit = false;
  p.buttons.forEach((b, i) => { const k = p.index + ":" + i; if (!b.pressed) resting.add(k); else if (resting.delete(k)) hit = true; });
  return hit;
}
function pads() {
  const p = document.hasFocus() ? [...navigator.getGamepads()].find(p => p?.connected) : null;
  if (p && (booting || launching)) { if (freshPress(p)) { endBoot(`skipped with ${p.id}`.slice(0, 150)); if (Date.now() - launching > 900) endLaunch(); } for (const k of padKeys) held[k] = Infinity; }
  else if (p) {
    const b = i => !!p.buttons[i]?.pressed, [x, y] = p.axes, now = performance.now();
    const state = { left: b(14) || x < -.55, right: b(15) || x > .55, up: b(12) || y < -.55, down: b(13) || y > .55, ok: b(0), no: b(1), find: b(2), more: b(3), lb: b(4), rb: b(5), menu: b(9), center: b(8) || b(16) };
    const kind = /054c|dualsense|dualshock|playstation|wireless controller/i.test(p.id) && !/045e|xbox/i.test(p.id) ? "ps" : "xbox";
    resting.clear();
    if (Object.values(state).some(Boolean) && padKind !== kind) { padKind = kind; hints(); }
    for (const [k, on] of Object.entries(state)) {
      const arrow = "left right up down".includes(k);
      if (!on) { held[k] = 0; continue; }
      if (held[k] && !(arrow && now > held[k])) continue;
      held[k] = now + (held[k] ? 95 : 380);
      body.classList.remove("mouse");
      if (arrow) move(k);
      else if (k === "ok") press();
      else if (modal() && k !== "no") continue;
      else if (k === "no") { tick(.72, "back"); back(); }
      else if (k === "more") { if (!$("#menu").hidden) closeMenu(); else if (view === "mods") return requestAnimationFrame(pads); else if (view !== "library") gameMenu(); else { const c = document.activeElement, g = games.find(g => g.id === c.dataset.id); if (g) gameMenu(g, c); } }
      else if (k === "find") { if (view === "mods") $("#mq").focus(); else toLibrary(true); }
      else if (k === "menu") { closeMenu(); openSettings(); }
      else if (k === "center") { closeMenu(); openCenter(); }
      else if (k === "lb" || k === "rb") { closeMenu(); go(k === "lb" ? "home" : "library"); }
    }
  } else for (const k in held) held[k] = Infinity; // buttons pressed in a game don't count here
  requestAnimationFrame(pads);
}

/* ---------- Start ---------- */
document.querySelectorAll(".tab").forEach(t => t.onclick = () => go(t.dataset.go));
$("#play").onclick = play; $("#more").onclick = () => gameMenu(); $("#gear").onclick = () => openSettings(); $("#setback").onclick = closeSettings; $("#handle").onclick = openCenter; $("#back").onclick = back;
$("#find").onclick = () => toLibrary(true); $("#scrim").onclick = () => { if (centerOpen()) closeCenter(); else if (!modal()) closeMenu(); };
$("#askform").onsubmit = e => { e.preventDefault(); const v = $("#askbox").value.trim(); if (v && answer) answer(v); else refuse("Give the folder a name first."); }; $("#askno").onclick = closeAsk;
$("#pickme").onclick = () => { passed = []; pickForMe(); }; $("#again").onclick = pickForMe; $("#add").onclick = addGame; $("#newfolder").onclick = () => newFolder(); $("#updates").onclick = updatesMenu; $("#patch").onclick = () => updateGames("steam");
$("#editor").onsubmit = e => { e.preventDefault(); saveEditor(); }; $("#edcancel").onclick = closeEditor; $("#edname").oninput = drawEditor;
$("#mods").onclick = () => openMods(picked); $("#modback").onclick = () => { $("#mq").value = ""; back(); };
let typingMods; $("#mq").oninput = () => { clearTimeout(typingMods); typingMods = setTimeout(loadMods, 450); };
$("#keyform").onsubmit = e => { e.preventDefault(); saveKey(); }; $("#keycancel").onclick = closeKey;
$("#keyget").onclick = () => post("link", { url: "https://next.nexusmods.com/settings/api-keys" });
$("#motionyes").onclick = () => setMotion("on"); $("#motionno").onclick = () => setMotion("off"); $("#best").onclick = () => openTune(); $("#tuneclose").onclick = closeTune; $("#tuneapply").onclick = () => applyTune(false); $("#tuneundo").onclick = () => applyTune(true); $("#tunehz").onclick = () => post("display", {}, m => { $("#tuneerror").textContent = m; });
$("#edclear").onclick = () => { draft.cover = draft.hero = ""; draft.clear = true; drawEditor(); $("[data-pick=cover]").focus(); };
document.querySelectorAll("[data-pick]").forEach(b => b.onclick = () => pickFor(b.dataset.pick));
 $("#q").oninput = drawGrid;
const clock = () => { $("#clock").textContent = new Date().toLocaleTimeString([], { hour: "numeric", minute: "2-digit" }); };
clock(); setInterval(clock, 5000); setInterval(poll, 2000);
addEventListener("focus", () => { if (Date.now() - lastScan > 15e3) load(true).catch(() => {}); });
get("address").then(a => { base = a; return load(false); }).then(() => { lastScan = Date.now(); loaded = true; go("home"); const files = readSamples(); if (settings.skipIntro) { endBoot(); files.then(() => playSample("start")); } else Promise.race([files, new Promise(f => setTimeout(f, 400))]).then(() => { if (booting) startScene(); }); checkTandem(false); setInterval(() => checkTandem(false), 6 * 3600e3); }).catch(() => { loaded = true; endBoot(); toast("Couldn't load your library. Close Tandem and open it again."); });
requestAnimationFrame(pads);
