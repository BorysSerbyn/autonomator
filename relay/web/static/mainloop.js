const mainLoopTurning = { at: 0, to: 0, speed: 0, pull: 0, since: 0 };
const mainLoopTones = {
  state: ["#0a8fc0", "#3cc4f0"], dispatcher: ["#1f7cf2", "#55a2ff"], outside: ["#4f5cf0", "#868fff"], writer: ["#7c4df0", "#ab8bff"], middle: ["#4b52e0", "#7d83ff"],
  statePale: ["#c9ecf8", "#173e4d"], dispatcherPale: ["#cfe3fd", "#1a3458"], outsidePale: ["#d9dcfd", "#2a2d5c"], writerPale: ["#e4dafd", "#3a2d5e"], middlePale: ["#e8e9fd", "#2b2d52"],
  stateVeil: ["#9de3f9", "#0f5d79"], dispatcherVeil: ["#a9d1ff", "#15498f"], outsideVeil: ["#bdc3ff", "#353b97"], writerVeil: ["#d3bfff", "#553b9b"], middleVeil: ["#dbddff", "#373b83"],
  page: ["#f5f5f7", "#1f1f21"], paper: ["#ffffff", "#2a2a2d"], line: ["#c4c4ca", "#515157"], text: ["#1d1d1f", "#ececf0"], second: ["#6e6e73", "#a1a1a6"], onMiddle: ["#ffffff", "#ffffff"], onMiddleSoft: ["#ffffff33", "#ffffff33"],
  green: ["#c4ecce", "#22502f"], yellow: ["#f7e6a1", "#57491a"], red: ["#f9cdca", "#612d2d"], grey: ["#d9d9de", "#46464b"],
};

const mainLoopView = (root, { first, core, icons }) => {
  const turning = mainLoopTurning, narrowest = 300, veil = 0.5, outline = 1.2, tipScale = 1.3;
  const still = matchMedia("(prefers-reduced-motion: reduce)"), dark = matchMedia("(prefers-color-scheme: dark)");
  const part = (tag, name, more = {}) => Object.assign(document.createElement(tag), { className: name }, more);
  const room = part("div", "main-loop-room"), stage = part("div", "main-loop-stage"), light = part("a", "main-loop-light", { href: `${core}/graph` }), dot = part("span", ""), canvas = part("canvas", ""), card = part("div", "main-loop-card", { hidden: true });
  const foot = part("div", "main-loop-foot"), button = part("button", "", { type: "button" });
  canvas.setAttribute("role", "img");
  card.setAttribute("aria-hidden", "true");
  light.append(dot);
  stage.append(light, canvas, card);
  room.append(stage);
  foot.append(button);
  root.append(room, foot);
  const shown = canvas.getContext("2d"), aside = document.createElement("canvas").getContext("2d");
  const font = getComputedStyle(root).fontFamily, glyphs = new Map(), gone = new AbortController();
  let drawing = first, status = first.status, asked = null, frame = 0, last = 0, pulse = null;

  const now = (track) => {
    if (track.length < 2) return track[0] ?? 0;
    const at = turning.at * (track.length - 1), i = Math.min(Math.floor(at), track.length - 2);
    return track[i] + (track[i + 1] - track[i]) * (at - i);
  };
  const spot = (p) => [now(p.x), now(p.y)];
  const colour = (tone) => mainLoopTones[tone][+dark.matches];
  const channels = (tone) => [1, 3, 5].map((i) => parseInt(colour(tone).slice(i, i + 2), 16));
  const between = (from, to, share) => {
    const a = channels(from), b = channels(to);
    return `rgb(${a.map((v, i) => v + (b[i] - v) * share).join(" ")})`;
  };
  const shade = (ctx, line) => {
    const along = ctx.createLinearGradient(...spot(line.along[0]), ...spot(line.along[1]));
    along.addColorStop(0, between(line.from, line.to, now(line.starts)));
    along.addColorStop(1, between(line.from, line.to, now(line.ends)));
    return along;
  };
  const trace = (ctx, line) => {
    const at = line.path.map(spot);
    ctx.beginPath();
    ctx.moveTo(...at[0]);
    for (let i = 1; i + 2 < at.length; i += 3) ctx.bezierCurveTo(...at[i], ...at[i + 1], ...at[i + 2]);
  };
  const stroke = (ctx, line) => {
    trace(ctx, line);
    Object.assign(ctx, { lineWidth: now(line.width ?? [1]), strokeStyle: shade(ctx, line) });
    ctx.stroke();
  };
  const tip = (ctx, [x, y], [fromX, fromY], tone) => {
    ctx.save();
    ctx.translate(x, y);
    ctx.rotate(Math.atan2(y - fromY, x - fromX));
    ctx.scale(tipScale, tipScale);
    ctx.translate(-6.5, -5);
    ctx.beginPath();
    for (const corner of [[1.5, 1], [9, 5], [1.5, 9], [3.2, 5]]) ctx.lineTo(...corner);
    ctx.closePath();
    Object.assign(ctx, { fillStyle: colour(tone), strokeStyle: colour(tone), lineWidth: 1 });
    ctx.fill();
    ctx.stroke();
    ctx.restore();
  };
  const arrow = (ctx, line) => {
    stroke(ctx, line);
    const { path } = line;
    tip(ctx, spot(path.at(-1)), spot(path.at(-2)), line.to);
    if (line.both) tip(ctx, spot(path[0]), spot(path[1]), line.from);
  };
  const asOne = (opacity, draw) => {
    aside.save();
    aside.setTransform(1, 0, 0, 1, 0, 0);
    aside.clearRect(0, 0, aside.canvas.width, aside.canvas.height);
    aside.restore();
    draw(aside);
    shown.save();
    shown.setTransform(1, 0, 0, 1, 0, 0);
    shown.globalAlpha = opacity;
    shown.drawImage(aside.canvas, 0, 0);
    shown.restore();
  };
  const box = (b) => {
    const width = now(b.width), height = now(b.height);
    shown.beginPath();
    shown.roundRect(now(b.x) - width / 2, now(b.y) - height / 2, width, height, now(b.radius));
    shown.fillStyle = colour(b.tone);
    shown.fill();
    if (!b.outline) return;
    Object.assign(shown, { strokeStyle: colour(b.outline), lineWidth: outline });
    shown.stroke();
  };
  const icon = (i) => {
    const glyph = glyphs.get(i.name);
    if (!glyph) return;
    shown.save();
    shown.translate(now(i.x) - i.size / 2, now(i.y) - i.size / 2);
    shown.scale(i.size / glyph.size, i.size / glyph.size);
    Object.assign(shown, { fillStyle: colour(i.tone), strokeStyle: colour(i.tone) });
    for (const { path, width } of glyph.parts) {
      if (width) {
        shown.lineWidth = width;
        shown.stroke(path);
      } else shown.fill(path);
    }
    shown.restore();
  };
  const words = (t) => {
    Object.assign(shown, { font: `${t.bold ? 600 : 400} ${now(t.size)}px ${font}`, fillStyle: colour(t.tone) });
    const { width, fontBoundingBoxAscent: up, fontBoundingBoxDescent: down } = shown.measureText(t.text);
    shown.fillText(t.text, now(t.x) - width * now(t.align), now(t.y) + (up - down) / 2);
  };
  const draw = () => {
    const { width } = drawing.asked, height = Math.ceil(Math.max(...drawing.height)), ratio = devicePixelRatio || 1;
    for (const { canvas: c } of [shown, aside]) {
      const [across, down] = [Math.round(width * ratio), Math.round(height * ratio)];
      if (c.width !== across || c.height !== down) Object.assign(c, { width: across, height: down });
    }
    Object.assign(canvas.style, { width: `${width}px`, height: `${height}px` });
    Object.assign(stage.style, { width: `${width}px`, height: `${Math.floor(now(drawing.height))}px` });
    for (const ctx of [shown, aside]) {
      ctx.setTransform(ratio, 0, 0, ratio, 0, 0);
      Object.assign(ctx, { lineCap: "round", lineJoin: "round", textRendering: "geometricPrecision" });
    }
    shown.clearRect(0, 0, width, height);
    for (const t of drawing.tints) {
      shown.globalAlpha = now(t.opacity);
      if (!shown.globalAlpha) continue;
      trace(shown, t);
      shown.fillStyle = shade(shown, t);
      shown.fill();
    }
    shown.globalAlpha = 1;
    asOne(veil, (ctx) => {
      for (const b of drawing.bands) {
        ctx.globalAlpha = now(b.opacity);
        if (ctx.globalAlpha) stroke(ctx, b);
      }
      ctx.globalAlpha = 1;
    });
    for (const a of drawing.arrows) {
      const opacity = now(a.opacity);
      if (opacity === 1) arrow(shown, a);
      else if (opacity) asOne(opacity, (ctx) => arrow(ctx, a));
    }
    for (const s of drawing.shapes) {
      shown.globalAlpha = now(s.opacity);
      if (!shown.globalAlpha) continue;
      if (s.box) box(s.box);
      if (s.icon) icon(s.icon);
      if (s.text) words(s.text);
    }
    shown.globalAlpha = 1;
    lights();
  };

  const lights = () => {
    const { x, y, radius } = drawing.light, opacity = now(drawing.light.opacity), { pace } = drawing;
    Object.assign(light.style, { left: `${x - radius}px`, top: `${y - radius}px`, width: `${2 * radius}px`, height: `${2 * radius}px`, opacity });
    dot.style.background = colour(status.colour);
    light.inert = opacity < 1;
    light.setAttribute("aria-label", [...status.says, drawing.light.does].join(". "));
    if (light.inert) card.hidden = true;
    const pulses = status.pulses && opacity === 1 && !still.matches;
    if (pulses && !pulse) pulse = dot.animate([{ opacity: 1 }, { opacity: pace.dims }], { duration: pace.pulses, direction: "alternate", iterations: Infinity, easing: "ease-in-out" });
    if (pulses || !pulse) return;
    pulse.cancel();
    pulse = null;
  };
  const point = (e) => {
    const [heading, ...more] = status.says, at = stage.getBoundingClientRect(), [x, y] = [e.clientX - at.left, e.clientY - at.top];
    card.replaceChildren(part("b", "", { textContent: heading }), ...more.map((textContent) => part("p", "", { textContent })), part("p", "does", { textContent: drawing.light.does }));
    card.hidden = false;
    const width = card.offsetWidth, height = card.offsetHeight;
    card.style.left = `${Math.max(6, Math.min(at.width - width - 6, x + 16 + width > at.width ? x - width - 14 : x + 16))}px`;
    card.style.top = `${Math.max(6, Math.min(at.height - height - 6, y + 14))}px`;
  };

  const names = () => {
    const other = drawing.views[1 - turning.to], is = document.createElementNS("http://www.w3.org/2000/svg", "svg"), use = document.createElementNS(is.namespaceURI, "use");
    use.setAttribute("href", `${icons}#${other.icon}`);
    is.append(use);
    button.replaceChildren(is, other.title);
    canvas.setAttribute("aria-label", drawing.says);
  };
  const step = (at) => {
    const { pace } = drawing, took = Math.max(0, Math.min(pace.longest, at - last)), follows = Math.min(1, took / pace.smooths);
    last = at;
    turning.since += took;
    const full = (turning.to ? 1 : -1) * (pace.starts + (1 - pace.starts) * Math.min(1, turning.since / pace.ramp)) / pace.takes;
    turning.pull += (full - turning.pull) * follows;
    turning.speed += (turning.pull - turning.speed) * follows;
    turning.at = Math.max(0, Math.min(1, turning.at + turning.speed * took));
    frame = turning.at === turning.to ? 0 : requestAnimationFrame(step);
    draw();
  };
  const turnOver = () => {
    turning.to = 1 - turning.to;
    names();
    if (still.matches) {
      cancelAnimationFrame(frame);
      frame = 0;
      turning.at = turning.to;
      draw();
      return stage.animate([{ opacity: 0 }, { opacity: 1 }], drawing.pace.fades);
    }
    if (frame) return;
    Object.assign(turning, { speed: 0, pull: 0, since: 0 });
    last = performance.now();
    frame = requestAnimationFrame(step);
  };

  const readGlyphs = async () => {
    const all = new DOMParser().parseFromString(await (await fetch(icons)).text(), "image/svg+xml");
    for (const symbol of all.querySelectorAll("symbol")) {
      const parts = [...symbol.querySelectorAll("path, circle")].map((p) => {
        const path = new Path2D(p.getAttribute("d") ?? undefined), width = +(p.closest("[stroke-width]")?.getAttribute("stroke-width") ?? 0);
        if (p.localName === "circle") path.arc(...["cx", "cy", "r"].map((k) => +p.getAttribute(k)), 0, 2 * Math.PI);
        return { path, width };
      });
      glyphs.set(symbol.id, { parts, size: +symbol.getAttribute("viewBox").split(" ")[2] });
    }
    draw();
  };
  const fetched = async (path) => {
    const res = await fetch(`${core}/${path}`).catch(() => null);
    if (!res || !root.isConnected) return null;
    return !res.ok || res.redirected ? location.reload() : res.json();
  };
  const fit = async () => {
    const wanted = () => {
      const { width, height } = root.getBoundingClientRect();
      return { width: Math.max(narrowest, Math.round(width)), height: Math.round(height) };
    };
    const fits = (is, { width, height }) => is.width === width && is.height === height;
    if (asked) return;
    for (let next = wanted(); next.height > foot.offsetHeight && !fits(next, asked ?? { width: drawing.asked.width, height: drawing.asked.height + foot.offsetHeight }); next = wanted()) {
      asked = next;
      document.cookie = `room=${next.width}x${next.height}; path=/cores; max-age=31536000; samesite=lax`;
      const is = await fetched(`drawing/main-loop?width=${next.width}&height=${next.height}`);
      if (!is) break;
      drawing = is;
      names();
      draw();
    }
    asked = null;
  };

  light.addEventListener("pointermove", (e) => e.pointerType === "mouse" && point(e));
  light.addEventListener("pointerleave", (e) => e.pointerType === "mouse" && (card.hidden = true));
  light.addEventListener("click", (e) => {
    if (!card.hidden || e.pointerType !== "touch") return;
    e.preventDefault();
    point(e);
  });
  document.addEventListener("pointerdown", (e) => light.contains(e.target) || (card.hidden = true), { signal: gone.signal });
  button.addEventListener("click", turnOver);
  dark.addEventListener("change", draw, { signal: gone.signal });
  const sized = new ResizeObserver(() => {
    if (root.isConnected) {
      draw();
      return fit();
    }
    sized.disconnect();
    gone.abort();
    cancelAnimationFrame(frame);
  });
  if (!frame) turning.at = turning.to;
  names();
  draw();
  sized.observe(root);
  readGlyphs();

  return {
    refresh: async () => {
      status = await fetched("light") ?? status;
      lights();
    },
  };
};

const mainLoopPage = () => {
  const root = document.querySelector(".main-loop");
  if (!root || root.view) return;
  root.view = mainLoopView(root, { first: JSON.parse(root.querySelector("script").textContent), ...root.dataset });
};
document.addEventListener("relay:swapped", mainLoopPage);
document.addEventListener("relay:changed", (e) => {
  const { view } = document.querySelector(".main-loop") ?? {};
  if (!view) return;
  e.preventDefault();
  view.refresh();
});
mainLoopPage();
