const zooms = [0.1, 4], step = 1.25, readable = 0.5, margin = 24, slop = 8, reach = 24;
const view = { zoom: 0, x: 0, y: 0, selected: null, held: null };
const fingers = new Map();
let gesture = null, lastTap = null;

const stage = () => document.querySelector(".graph");
const clamp = (zoom) => Math.min(Math.max(zoom, zooms[0]), zooms[1]);
const local = (e) => {
  const r = stage().getBoundingClientRect();
  return { x: e.clientX - r.left, y: e.clientY - r.top };
};

const size = () => ({ width: +stage().dataset.width, height: +stage().dataset.height });
const fromCentre = (n) => ({ x: n.dataset.x - size().width / 2, y: n.dataset.y - size().height / 2 });
const onScreen = (n) => {
  const p = fromCentre(n);
  return { x: view.x + p.x * view.zoom, y: view.y + p.y * view.zoom };
};

const fit = (smallest) => {
  const r = stage().getBoundingClientRect(), { width, height } = size();
  const zoom = clamp(Math.min(Math.max(Math.min((r.width - 2 * margin) / width, (r.height - 2 * margin) / height), smallest), 1));
  Object.assign(view, { zoom, x: r.width / 2, y: r.height / 2 });
};

const draw = () => {
  const g = stage();
  if (!g) return;
  if (!view.zoom) fit(readable);
  const r = g.getBoundingClientRect(), svg = g.querySelector("svg.drawing"), { width, height } = size();
  svg.setAttribute("viewBox", `${width / 2 - view.x / view.zoom} ${height / 2 - view.y / view.zoom} ${r.width / view.zoom} ${r.height / view.zoom}`);
  svg.style.setProperty("--z", view.zoom);
  svg.classList.toggle("named", view.zoom >= 1);
};

const zoomBy = (factor, at) => {
  const zoom = clamp(view.zoom * factor), k = zoom / view.zoom;
  Object.assign(view, { zoom, x: at.x - (at.x - view.x) * k, y: at.y - (at.y - view.y) * k });
  draw();
};

const centre = () => {
  const r = stage().getBoundingClientRect();
  return { x: r.width / 2, y: r.height / 2 };
};

const node = (key) => key && stage()?.querySelector(`.node[data-key="${CSS.escape(key)}"]`);

const mark = () => {
  const g = stage();
  if (!g) return;
  const chosen = node(view.selected);
  view.selected = chosen ? chosen.dataset.key : null;
  view.held = chosen && fromCentre(chosen);
  const near = new Set([view.selected]);
  const edges = g.querySelector(".edges");
  for (const path of [...edges.children]) {
    const lit = !!chosen && (path.dataset.from === view.selected || path.dataset.to === view.selected);
    path.classList.toggle("lit", lit);
    if (lit) {
      near.add(path.dataset.from).add(path.dataset.to);
      edges.append(path);
    }
  }
  g.querySelector("svg.drawing").classList.toggle("focused", !!chosen);
  for (const n of g.querySelectorAll(".node")) {
    n.classList.toggle("near", near.has(n.dataset.key));
    n.classList.toggle("chosen", n === chosen);
  }
  const sheet = g.querySelector(".sheet");
  sheet.hidden = !chosen;
  if (!chosen) return;
  sheet.querySelector(".title").textContent = chosen.dataset.label;
  sheet.querySelector(".summary").textContent = chosen.dataset.summary;
  sheet.querySelector(".dot").className = "dot " + chosen.dataset.health;
  sheet.querySelector(".glyph use").setAttribute("href", chosen.querySelector("use").getAttribute("href"));
  const open = sheet.querySelector(".open"), href = chosen.getAttribute("href");
  open.hidden = !href;
  if (href) open.href = href;
};

const select = (key) => {
  view.selected = key;
  mark();
  const chosen = node(key);
  if (!chosen) return;
  const g = stage(), sheet = g.querySelector(".sheet");
  const below = onScreen(chosen).y + +g.dataset.radius * view.zoom + 12;
  const top = sheet.getBoundingClientRect().top - g.getBoundingClientRect().top;
  if (below > top) {
    view.y -= below - top;
    draw();
  }
};

const nearest = (at) => {
  let best = null, bestDistance = Math.max(reach, +stage().dataset.radius * view.zoom);
  for (const n of stage().querySelectorAll(".node")) {
    const p = onScreen(n), d = Math.hypot(p.x - at.x, p.y - at.y);
    if (d <= bestDistance) [best, bestDistance] = [n.dataset.key, d];
  }
  return best;
};

const tapped = (at) => {
  const now = Date.now();
  if (lastTap && now - lastTap.at < 300 && Math.hypot(at.x - lastTap.x, at.y - lastTap.y) < 30) {
    lastTap = null;
    return zoomBy(2, at);
  }
  lastTap = { ...at, at: now };
  select(nearest(at));
};

const begin = () => {
  const [a, b] = [...fingers.values()];
  gesture = { from: { ...view }, a, b, moved: !!b || gesture?.moved === true };
};

addEventListener("pointerdown", (e) => {
  if (!e.target.closest?.(".graph svg.drawing") || (e.pointerType === "mouse" && e.button !== 0)) return;
  fingers.set(e.pointerId, local(e));
  begin();
});

addEventListener("pointermove", (e) => {
  if (!fingers.has(e.pointerId) || !stage()) return;
  fingers.set(e.pointerId, local(e));
  const [a, b] = [...fingers.values()], from = gesture.from;
  if (b && gesture.b) {
    const mid = { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 }, was = { x: (gesture.a.x + gesture.b.x) / 2, y: (gesture.a.y + gesture.b.y) / 2 };
    const zoom = clamp(from.zoom * Math.hypot(a.x - b.x, a.y - b.y) / Math.max(Math.hypot(gesture.a.x - gesture.b.x, gesture.a.y - gesture.b.y), 1));
    Object.assign(view, { zoom, x: mid.x - (was.x - from.x) * zoom / from.zoom, y: mid.y - (was.y - from.y) * zoom / from.zoom });
  } else {
    if (!gesture.moved && Math.hypot(a.x - gesture.a.x, a.y - gesture.a.y) < slop) return;
    gesture.moved = true;
    Object.assign(view, { x: from.x + a.x - gesture.a.x, y: from.y + a.y - gesture.a.y });
  }
  draw();
});

const lift = (e) => {
  if (!fingers.delete(e.pointerId)) return;
  if (fingers.size) return begin();
  if (e.type === "pointerup" && !gesture.moved && stage()) tapped(local(e));
  gesture = null;
};
addEventListener("pointerup", lift);
addEventListener("pointercancel", lift);

addEventListener("wheel", (e) => {
  if (!e.target.closest?.(".graph svg.drawing")) return;
  e.preventDefault();
  if (e.ctrlKey || e.metaKey) return zoomBy(Math.exp(-e.deltaY / 100), local(e));
  Object.assign(view, { x: view.x - e.deltaX, y: view.y - e.deltaY });
  draw();
}, { passive: false });

document.addEventListener("click", (e) => {
  const n = e.target.closest?.(".graph .node");
  if (n) {
    e.preventDefault();
    if (e.detail === 0) select(n.dataset.key);
    return;
  }
  const button = e.target.closest?.(".graph button");
  if (!button) return;
  if (button.classList.contains("close")) return select(null);
  const zoom = button.dataset.zoom;
  if (zoom === "fit") {
    fit(zooms[0]);
    draw();
  } else if (zoom) zoomBy(zoom === "in" ? step : 1 / step, centre());
});

document.addEventListener("keydown", (e) => {
  if (e.key === "Escape" && view.selected) select(null);
});

const keepHeld = () => {
  const chosen = node(view.selected);
  if (!chosen || !view.held) return;
  const now = fromCentre(chosen);
  view.x -= (now.x - view.held.x) * view.zoom;
  view.y -= (now.y - view.held.y) * view.zoom;
};

const ready = () => {
  const g = stage();
  if (!g) return;
  g.querySelector(".zoom").hidden = false;
  keepHeld();
  draw();
  mark();
};
document.addEventListener("relay:swapped", ready);
addEventListener("resize", draw);
ready();
