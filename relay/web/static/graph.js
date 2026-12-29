const zooms = [0.1, 4], step = 1.25, margin = 24, slop = 8, reach = 24;
const words = 0.5, views = {};
let view = null;
const fingers = new Map();
let gesture = null, lastTap = null;

const stage = () => document.querySelector(".graph:has(.drawing)");
const clamp = (zoom) => Math.min(Math.max(zoom, zooms[0]), zooms[1]);
const local = (e) => {
  const r = stage().getBoundingClientRect();
  return { x: e.clientX - r.left, y: e.clientY - r.top };
};

const size = () => ({ width: +stage().dataset.width, height: +stage().dataset.height });
const drawing = () => drawings[stage().dataset.view];
const draw = () => {
  if (!stage()) return;
  if (!view.zoom) drawing().fit(true);
  drawing().draw();
};

const zoomBy = (factor, at) => {
  const zoom = clamp(view.zoom * factor), k = zoom / view.zoom;
  Object.assign(view, { zoom, fitted: false, x: at.x - (at.x - view.x) * k, y: at.y - (at.y - view.y) * k });
  draw();
};

const centre = () => {
  const r = stage().getBoundingClientRect();
  return { x: r.width / 2, y: r.height / 2 };
};

const showSheet = (it) => {
  const sheet = stage().querySelector(".sheet");
  sheet.hidden = !it;
  if (!it) return;
  sheet.querySelector(".title").textContent = it.label;
  sheet.querySelector(".summary").textContent = it.summary ?? "";
  sheet.querySelector(".dot").className = "dot " + it.health;
  sheet.querySelector(".dot").hidden = !it.health;
  sheet.querySelector(".says").replaceChildren(...(it.says ?? []).map((said) => Object.assign(document.createElement("p"), { textContent: said })));
  sheet.querySelector(".glyph").hidden = !it.glyph;
  if (it.glyph) sheet.querySelector(".glyph use").setAttribute("href", it.glyph);
  const open = sheet.querySelector(".open");
  open.hidden = !it.href;
  if (it.href) open.href = it.href;
};

const aboveSheet = (below) => {
  const g = stage(), top = g.querySelector(".sheet").getBoundingClientRect().top - g.getBoundingClientRect().top;
  if (below <= top) return;
  view.y -= below - top;
  draw();
};

const nodesDrawing = (smallest, corner) => {
  const anchor = () => corner ? { x: 0, y: 0 } : { x: size().width / 2, y: size().height / 2 };
  const fromAnchor = (n) => ({ x: n.dataset.x - anchor().x, y: n.dataset.y - anchor().y });
  const onScreen = (n) => {
    const p = fromAnchor(n);
    return { x: view.x + p.x * view.zoom, y: view.y + p.y * view.zoom };
  };
  const node = (key) => key && stage().querySelector(`.node[data-key="${CSS.escape(key)}"]`);
  const nearest = (at) => {
    let best = null, bestDistance = Infinity;
    for (const n of stage().querySelectorAll(".node")) {
      const p = onScreen(n), d = Math.hypot(p.x - at.x, p.y - at.y);
      if (d <= Math.max(reach, n.dataset.radius * view.zoom) && d < bestDistance) [best, bestDistance] = [n.dataset.key, d];
    }
    return best;
  };
  const mark = () => {
    const g = stage(), chosen = node(view.selected);
    view.selected = chosen ? chosen.dataset.key : null;
    view.held = chosen && fromAnchor(chosen);
    const near = new Set([view.selected]);
    const edges = g.querySelector(".edges");
    for (const path of [...edges?.children ?? []]) {
      const lit = !!chosen && (path.dataset.from === view.selected || path.dataset.to === view.selected);
      path.classList.toggle("lit", lit);
      if (lit) {
        near.add(path.dataset.from).add(path.dataset.to);
        edges.append(path);
      }
    }
    g.querySelector("svg.drawing").classList.toggle("focused", !!chosen && !!edges);
    for (const n of g.querySelectorAll(".node")) {
      n.classList.toggle("near", near.has(n.dataset.key));
      n.classList.toggle("chosen", n === chosen);
    }
    showSheet(chosen && { ...chosen.dataset, href: chosen.getAttribute("href"), glyph: chosen.querySelector("use").getAttribute("href") });
  };
  const select = (key) => {
    view.selected = key;
    mark();
    const chosen = node(key);
    if (chosen) aboveSheet(onScreen(chosen).y + +chosen.dataset.radius * view.zoom + 12);
  };
  return {
    fit(opening) {
      const r = stage().getBoundingClientRect(), { width, height } = size();
      const zoom = clamp(Math.min(Math.max(Math.min((r.width - 2 * margin) / width, (r.height - 2 * margin) / height), opening ? smallest : zooms[0]), 1));
      const from = (room, length) => corner ? Math.max((room - length * zoom) / 2, margin / 2) : room / 2;
      Object.assign(view, { zoom, x: from(r.width, width), y: from(r.height, height) });
    },
    draw() {
      const r = stage().getBoundingClientRect(), svg = stage().querySelector("svg.drawing"), { x, y } = anchor();
      svg.setAttribute("viewBox", `${x - view.x / view.zoom} ${y - view.y / view.zoom} ${r.width / view.zoom} ${r.height / view.zoom}`);
      svg.style.setProperty("--z", view.zoom);
      svg.classList.toggle("named", view.zoom >= 1);
      svg.classList.toggle("worded", view.zoom >= words);
    },
    arrived() {
      const chosen = node(view.selected);
      if (chosen && view.held) {
        const now = fromAnchor(chosen);
        view.x -= (now.x - view.held.x) * view.zoom;
        view.y -= (now.y - view.held.y) * view.zoom;
      }
      draw();
      mark();
    },
    tapped: (at) => select(nearest(at)),
    select,
  };
};

const drawings = { graph: nodesDrawing(0.5, false), loops: nodesDrawing(0.8, true), evaluators: evaluatorsDrawing() };

const tapped = (at, e) => {
  const now = Date.now();
  if (lastTap && now - lastTap.at < 300 && Math.hypot(at.x - lastTap.x, at.y - lastTap.y) < 30) {
    lastTap = null;
    return zoomBy(2, at);
  }
  lastTap = { ...at, at: now };
  drawing().tapped(at, e);
};

const begin = () => {
  const [a, b] = [...fingers.values()];
  gesture = { from: { ...view }, a, b, moved: !!b || gesture?.moved === true };
};

addEventListener("pointerdown", (e) => {
  if (!e.target.closest?.(".graph .drawing") || (e.pointerType === "mouse" && e.button !== 0)) return;
  fingers.set(e.pointerId, local(e));
  begin();
});

addEventListener("pointermove", (e) => {
  if (!stage()) return;
  if (!fingers.has(e.pointerId)) return drawing().pointed?.(e.pointerType === "mouse" && e.target.closest?.(".drawing") ? drawing().under(local(e)) : null);
  fingers.set(e.pointerId, local(e));
  const [a, b] = [...fingers.values()], from = gesture.from;
  if (b && gesture.b) {
    const mid = { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 }, was = { x: (gesture.a.x + gesture.b.x) / 2, y: (gesture.a.y + gesture.b.y) / 2 };
    const zoom = clamp(from.zoom * Math.hypot(a.x - b.x, a.y - b.y) / Math.max(Math.hypot(gesture.a.x - gesture.b.x, gesture.a.y - gesture.b.y), 1));
    Object.assign(view, { zoom, fitted: false, x: mid.x - (was.x - from.x) * zoom / from.zoom, y: mid.y - (was.y - from.y) * zoom / from.zoom });
  } else {
    if (!gesture.moved && Math.hypot(a.x - gesture.a.x, a.y - gesture.a.y) < slop) return;
    gesture.moved = true;
    Object.assign(view, { fitted: false, x: from.x + a.x - gesture.a.x, y: from.y + a.y - gesture.a.y });
  }
  draw();
});

const lift = (e) => {
  if (!fingers.delete(e.pointerId)) return;
  if (fingers.size) return begin();
  if (e.type === "pointerup" && !gesture.moved && stage()) tapped(local(e), e);
  gesture = null;
};
addEventListener("pointerup", lift);
addEventListener("pointercancel", lift);

addEventListener("wheel", (e) => {
  if (!e.target.closest?.(".graph .drawing")) return;
  e.preventDefault();
  if (e.ctrlKey || e.metaKey) return zoomBy(Math.exp(-e.deltaY / 100), local(e));
  Object.assign(view, { fitted: false, x: view.x - e.deltaX, y: view.y - e.deltaY });
  draw();
}, { passive: false });

document.addEventListener("click", (e) => {
  const n = e.target.closest?.(".graph .node");
  if (n) {
    e.preventDefault();
    if (e.detail === 0) drawing().select(n.dataset.key);
    return;
  }
  const button = e.target.closest?.(".graph button");
  if (!button) return;
  if (button.classList.contains("close")) return drawing().select(null);
  const zoom = button.dataset.zoom;
  if (zoom === "fit") {
    drawing().fit(false);
    draw();
  } else if (zoom) zoomBy(zoom === "in" ? step : 1 / step, centre());
});

document.addEventListener("focusin", (e) => {
  const to = e.target.closest?.(".graph .unseen a");
  if (to) drawing().pointed({ key: to.dataset.key, row: to.dataset.row });
});

document.addEventListener("keydown", (e) => {
  if (e.key === "Escape" && view?.selected && stage()) drawing().select(null);
});

const ready = () => {
  const g = stage();
  if (!g) return;
  view = views[g.dataset.view] ??= { zoom: 0, x: 0, y: 0, selected: null, held: null };
  g.querySelector(".zoom").hidden = false;
  drawing().arrived();
};
document.addEventListener("relay:swapped", ready);
addEventListener("resize", () => {
  if (stage()) (drawing().resized ?? draw)();
});
ready();
