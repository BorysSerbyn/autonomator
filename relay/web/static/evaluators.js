const evaluatorsDrawing = () => {
  const narrow = matchMedia("(max-width: 516px)"), still = matchMedia("(prefers-reduced-motion: reduce)"), dark = matchMedia("(prefers-color-scheme: dark)");
  const header = 40, roomiest = 1.15, stepTook = 170, beatEvery = 100, mostWaiting = 2;
  const comet = { pieces: 9, length: 70, fades: 160 }, flash = 620, empties = 420, settles = 900, ring = 520;

  let now = null, before = null;
  let playing = null, waiting = [], played = [], marked = null;
  let frame = 0, timer = 0, beating = 0;
  let pointed = null, pressed = null;
  let brought = {}, scrolled = 0;
  let colours = null, ctx = null;

  const indexed = (drawn) => {
    const marks = new Map(), changes = new Map();
    for (const n of drawn.nodes) marks.set(n.key, { ...n, kind: "status", width: n.size, height: n.size });
    for (const kind of ["state", "each", "ends"]) for (const m of drawn[kind]) marks.set(m.key, { ...m, kind });
    for (const c of drawn.changes) {
      const { state = [], lights = [], fills = [], statuses = [], ends = [] } = c.play;
      changes.set(c.key, {
        ...c, lights, state: new Set(state), fills: new Map(fills.map((f) => [f.evaluator, f])), lit: new Map(lights.map((l) => [l.line, l.to])),
        told: new Map([...statuses, ...ends].map((a) => [a.key, a.at])), steps: c.play.steps ?? [], turns: c.play.turns ?? [],
      });
    }
    return { ...drawn, marks, changes, lines: drawn.lines.map((l) => ({ ...l, ...route(l.points) })) };
  };

  const route = (points) => {
    const path = new Path2D(), at = [points[0]], far = [0], curve = 14;
    path.moveTo(points[0].x, points[0].y);
    for (const p of points.slice(1)) {
      const from = at.at(-1), [a, b] = p.bend ?? [];
      if (a) path.bezierCurveTo(a.x, a.y, b.x, b.y, p.x, p.y);
      else path.lineTo(p.x, p.y);
      for (let i = 1; a && i < curve; i++) {
        const t = i / curve, u = 1 - t, on = (k) => u ** 3 * from[k] + 3 * u * u * t * a[k] + 3 * u * t * t * b[k] + t ** 3 * p[k];
        at.push({ x: on("x"), y: on("y") });
      }
      at.push(p);
    }
    for (let i = 1; i < at.length; i++) far.push(far[i - 1] + Math.hypot(at[i].x - at[i - 1].x, at[i].y - at[i - 1].y));
    return { path, at, far, length: far.at(-1) };
  };

  const along = (line, distance) => {
    const i = Math.max(1, line.far.findIndex((d) => d >= distance)), a = line.at[i - 1], b = line.at[i];
    const s = (distance - line.far[i - 1]) / Math.max(line.far[i] - line.far[i - 1], 0.001);
    return { x: a.x + (b.x - a.x) * s, y: a.y + (b.y - a.y) * s };
  };

  const change = (key) => now.changes.get(key);
  const elapsed = () => playing.at ?? performance.now() - playing.from;
  const turned = () => change(playing.key).turns.filter((at) => at <= elapsed()).length;

  const yetToReach = (reachedAt) => {
    if (!playing || playing.again || played.some((key) => change(key) && reachedAt(change(key)) !== undefined)) return false;
    const at = reachedAt(change(playing.key));
    return at === undefined ? waiting.some((key) => reachedAt(change(key)) !== undefined) : elapsed() < at;
  };

  const next = () => {
    if (waiting.some((key) => !change(key).quiet)) waiting = waiting.filter((key) => !change(key).quiet);
    if (waiting.length > mostWaiting) waiting = waiting.slice(-1);
    if (waiting.length) return play(waiting.shift());
    before = now;
    played = [];
    listed();
    draw();
    beat();
  };

  const play = (key, again = false) => {
    playing = { key, again, from: performance.now() };
    listed();
    if (!still.matches) return tick();
    const steps = [...change(key).steps];
    const step = () => {
      if (!steps.length) return over();
      playing.at = steps.shift();
      draw();
      timer = setTimeout(step, stepTook);
    };
    step();
  };

  const tick = () => {
    frame = requestAnimationFrame(() => {
      if (!shows()) return over();
      if (elapsed() > change(playing.key).play.took) return over();
      if (turned() !== playing.turned) draw();
      else drawMotion();
      tick();
    });
  };

  const over = () => {
    cancelAnimationFrame(frame);
    clearTimeout(timer);
    if (!change(playing.key).quiet) marked = playing.key;
    if (!playing.again) played.push(playing.key);
    playing = null;
    next();
    if (!shows()) return;
    showPointed();
    if (view.selected) showSelected();
  };

  const replay = (key) => {
    cancelAnimationFrame(frame);
    clearTimeout(timer);
    waiting = [];
    played = [];
    before = now;
    play(key, true);
  };

  const beat = () => {
    clearInterval(beating);
    if (!still.matches && now.nodes.some((n) => !n.idling)) beating = setInterval(() => !playing && !document.hidden && shows() && drawMotion(), beatEvery);
  };

  const comes = (drawn) => {
    const seen = now?.changes;
    now = indexed(drawn);
    before ??= now;
    marked = change(marked) ? marked : null;
    waiting = waiting.filter(change);
    const fresh = [...now.changes.values()].filter((c) => seen ? !seen.has(c.key) : !c.quiet).map((c) => c.key);
    if (playing && !change(playing.key)) {
      cancelAnimationFrame(frame);
      clearTimeout(timer);
      playing = null;
    }
    if (!seen) {
      if (fresh.length) play(fresh[0], true);
      return beat();
    }
    waiting.push(...fresh.reverse());
    if (playing && waiting.length && (playing.again || change(playing.key).quiet)) return over();
    if (!playing) next();
  };

  const alpha = (colour, a) => `color-mix(in srgb, ${colour} ${Math.round(a * 100)}%, transparent)`;
  const readColours = () => {
    const style = getComputedStyle(stage()), of = (name) => style.getPropertyValue(`--${name}`);
    const probe = document.createElement("i");
    stage().append(probe);
    const resolved = (name) => {
      probe.style.color = of(name);
      return getComputedStyle(probe).color;
    };
    colours = { font: style.fontFamily };
    for (const [as, name] of Object.entries({ ok: "green", attention: "yellow", error: "red", none: "gray", blue: "blue", bg: "bg", paper: "card", label: "label", second: "second", third: "third", line: "line", faint: "faint", hover: "fill" })) colours[as] = resolved(name);
    probe.remove();
  };

  const glyphs = new Map();
  const drawGlyphs = async (from) => {
    if (glyphs.size) return;
    const icons = new DOMParser().parseFromString(await (await fetch(from)).text(), "image/svg+xml");
    for (const icon of icons.querySelectorAll("symbol")) glyphs.set(icon.id, { path: new Path2D(icon.querySelector("path").getAttribute("d")), size: +icon.getAttribute("viewBox").split(" ")[2] });
    if (shows()) draw();
  };
  const glyph = (name, x, y, size, colour) => {
    const g = glyphs.get(name) ?? glyphs.get("circle");
    if (!g) return;
    ctx.save();
    ctx.translate(x - size / 2, y - size / 2);
    ctx.scale(size / g.size, size / g.size);
    ctx.fillStyle = colour;
    ctx.fill(g.path);
    ctx.restore();
  };

  const font = (t) => `${t.bold ? 600 : 400} ${t.size}px ${colours.font}`;
  const write = (t, colour) => {
    ctx.font = font(t);
    ctx.textAlign = t.align ?? "left";
    ctx.textBaseline = "middle";
    ctx.fillStyle = colour;
    ctx.fillText(t.text, t.x, t.y);
  };
  const pill = (m, more = 0) => {
    ctx.beginPath();
    ctx.roundRect(m.x - m.width / 2 - more, m.y - m.height / 2 - more, m.width + 2 * more, m.height + 2 * more, Math.min(m.width, m.height) / 2 + more);
  };
  const disc = (x, y, r) => {
    ctx.beginPath();
    ctx.arc(x, y, r, 0, 7);
  };
  const fill = (colour) => {
    ctx.fillStyle = colour;
    ctx.fill();
  };
  const stroke = (colour, width, path) => {
    ctx.strokeStyle = colour;
    ctx.lineWidth = width;
    path ? ctx.stroke(path) : ctx.stroke();
  };

  const shows = () => now && stage()?.querySelector("canvas.still");
  const written = (title) => view.zoom >= now.wordsFrom ? title : title.away ?? { ...title, words: [] };
  const arrow = ({ x, y, size, open }) => {
    const s = size / 7, points = open ? [[-3.4, -1.6], [0, 1.8], [3.4, -1.6]] : [[-1.6, -3.4], [1.8, 0], [-1.6, 3.4]];
    ctx.beginPath();
    for (const [dx, dy] of points) ctx.lineTo(x + dx * s, y + dy * s);
    stroke(colours.third, 1.5 * s);
  };
  const drawTitle = (title) => {
    const t = written(title);
    if (t.arrow) arrow(t.arrow);
    if (t.icon) glyph(t.icon.name, t.icon.x, t.icon.y, t.icon.size, colours.second);
    for (const text of t.words ?? []) write(text, text.faint ? colours.second : colours.label);
  };

  const connected = (key) => {
    const lines = (now.marks.get(key).joined ?? []).map((i) => now.lines[i]);
    return { keys: new Set([key, ...lines.flatMap((l) => [l.from, l.to])]), lines };
  };

  const clear = (canvas) => {
    const ratio = devicePixelRatio || 1, width = canvas.clientWidth, height = canvas.clientHeight;
    if (canvas.width !== Math.round(width * ratio) || canvas.height !== Math.round(height * ratio)) Object.assign(canvas, { width: Math.round(width * ratio), height: Math.round(height * ratio) });
    ctx = canvas.getContext("2d");
    if (!colours) readColours();
    ctx.setTransform(ratio, 0, 0, ratio, 0, 0);
    ctx.clearRect(0, 0, width, height);
    ctx.setTransform(ratio * view.zoom, 0, 0, ratio * view.zoom, ratio * view.x, ratio * view.y);
    ctx.lineCap = ctx.lineJoin = "round";
    return { width, ratio };
  };

  const seenNow = () => {
    const shown = playing ? change(playing.key) : change(marked), key = view.selected ?? pointed?.key;
    const row = !playing && !key && now.rows.find((r) => r.key === pointed?.row);
    return {
      shown, row, under: shown?.quiet ? change(marked) : null, lit: key && !playing ? connected(key) : null, group: row?.press && row.press.flag !== "open" ? row.group : null,
      at: playing ? elapsed() : Infinity, stepping: playing?.at !== undefined, hair: 1 / view.zoom, worded: view.zoom >= now.wordsFrom,
    };
  };
  const bringing = (light) => light.health ? colours[light.health] : colours.blue;
  const drawMarks = (marks, ways) => {
    for (const m of marks) {
      ctx.globalAlpha = ways.lit ? ways.lit.keys.has(m.key) ? 1 : 0.28 : ways.group && m.group !== ways.group ? 0.28 : 1;
      drawMark[m.kind](m, ways);
    }
    ctx.globalAlpha = 1;
  };
  const beats = (m) => m.kind === "status" && !m.idling && !still.matches;

  const drawMotion = () => {
    clear(stage().querySelector("canvas.motion"));
    const ways = { ...seenNow(), moving: true }, { shown, at } = ways, moves = !playing || ways.stepping ? null : shown;
    for (const l of moves?.lights ?? []) if (at >= l.from && at < l.to + comet.fades) drawComet(now.lines[l.line], l, at, bringing(l), shown.quiet);
    const recent = (from, lasts) => at >= from && at < from + lasts;
    drawMarks([...now.marks.values()].filter((m) => beats(m) || moves && (moves.state.has(m.key) && recent(0, flash) || recent(moves.fills.get(m.key)?.from, Infinity) && at < moves.fills.get(m.key).to + settles || m.kind === "status" && recent(moves.told.get(m.key), ring))), ways);
  };

  const render = () => {
    if (playing) playing.turned = turned();
    const { width, ratio } = clear(stage().querySelector("canvas.still"));
    const ways = seenNow(), { shown, under, row, lit, group, at, stepping, hair, worded } = ways;

    if (row?.press && !row.frame) {
      ctx.beginPath();
      ctx.roundRect(row.x, row.y + 0.5, row.width, row.height - 1, 5);
      fill(colours.hover);
    }
    for (const { frame: f } of now.rows) {
      if (!f) continue;
      ctx.beginPath();
      ctx.roundRect(f.x, f.y, f.width, f.height, f.radius);
      fill(alpha(colours.paper, 0.62));
      stroke(colours.faint, Math.max(1, hair));
    }

    const seen = now.lines.filter((l) => !l.unseen);
    for (const l of seen) stroke(l.faint || lit || group ? colours.faint : colours.line, Math.max(l.faint ? 0.9 : 1.1, hair * (l.faint ? 0.9 : 1)), l.path);
    for (const j of now.joints) {
      disc(j.x, j.y, 1.6);
      fill(lit ? colours.faint : colours.line);
    }
    if (!lit) {
      const once = new Map(before.lines.map((l) => [`${l.from}|${l.to}`, l.health]));
      now.lines.forEach((l, i) => {
        const health = yetToReach((c) => c.lit.get(i)) ? once.get(`${l.from}|${l.to}`) : l.health;
        if (health && !l.unseen) stroke(alpha(colours[health], group ? 0.25 : 0.8), Math.max(1.6, hair * 1.3), l.path);
      });
    }
    if (!lit && !group) for (const c of [under, shown]) {
      for (const l of c?.lights ?? []) {
        const arrived = c !== shown || at >= (stepping ? l.from : l.to);
        if (arrived && !(at >= l.fades)) stroke(alpha(bringing(l), c.quiet ? 0.3 : 0.5), Math.max(1.5, hair * 1.2), now.lines[l.line].path);
      }
    }
    if (lit) for (const l of lit.lines) if (!l.unseen) stroke(colours.blue, Math.max(1.6, hair * 1.4), l.path);

    for (const r of now.rows) {
      ctx.globalAlpha = group && r.group !== group ? 0.35 : 1;
      drawTitle(r.title);
    }
    ctx.globalAlpha = 1;
    drawTitle(yetToReach((c) => c.told.get(now.nodes[0].key)) ? before.head : now.head);

    drawMarks([...now.marks.values()].filter((m) => !beats(m)), ways);
    if (worded) drawColumns(width, ratio);
    drawMotion();
  };

  const drawMark = {
    state(m, { at, moving, worded, shown, under, lit }) {
      const changed = !lit && shown?.state.has(m.key), hot = lit?.keys.has(m.key) || changed || !lit && under?.state.has(m.key);
      pill(m);
      fill(hot ? colours.blue : m.words ? colours.second : colours.third);
      if (changed && at < flash && moving) {
        disc(m.x, m.y, 3 + at / flash * 13);
        stroke(alpha(colours.blue, 0.7 * (1 - at / flash)), 1.6);
      }
      if (m.words && worded) write(m.words, hot ? colours.label : colours.second);
    },
    each(m, { at, moving, worded, hair, shown, under, lit }) {
      const ran = lit ? null : shown?.fills.get(m.key), earlier = lit || ran ? null : under?.fills.get(m.key), f = ran ?? earlier;
      const since = !f ? -Infinity : earlier ? Infinity : at - f.to, filling = f && since < 0 && at >= f.from && moving, done = since >= 0;
      let full = 0, strength = 0;
      if (filling) [full, strength] = [Math.max(0.08, (at - f.from) / Math.max(f.to - f.from, 1)), 1];
      if (done && f.new) [full, strength] = [1, !moving ? 0.22 : Math.max(0.22, 1 - since / settles)];
      if (done && !f.new && since < empties && moving) [full, strength] = [1 - since / empties, 0.9];
      pill(m);
      fill(colours.paper);
      if (full) {
        ctx.save();
        ctx.clip();
        ctx.fillStyle = alpha(colours.blue, strength);
        ctx.fillRect(m.x - m.width / 2, m.y - m.height / 2, m.width * full, m.height);
        ctx.restore();
      }
      pill(m);
      stroke(lit?.keys.has(m.key) || filling || done ? colours.blue : colours.third, Math.max(m.words ? 1 : 0.9, hair * 0.9));
      if (m.words && worded) write(m.words, strength > 0.6 && full > 0.5 ? "#fff" : colours.label);
      if (!done || f.new || ran && at >= f.fades) return;
      const s = m.words ? 1 : 0.7, x = m.x + m.width / 2 + (m.words ? 9 : 5);
      disc(x, m.y, 6.5 * s);
      fill(colours.bg);
      ctx.beginPath();
      for (const dy of [-2 * s, 2 * s]) {
        ctx.moveTo(x - 3.6 * s, m.y + dy);
        ctx.lineTo(x + 3.6 * s, m.y + dy);
      }
      stroke(colours.blue, 1.7 * s);
    },
    ends(m, { at, worded, shown, lit }) {
      const told = !lit && at >= (shown?.told.get(m.key) ?? Infinity);
      pill(m);
      fill(colours.bg);
      stroke(told || lit?.keys.has(m.key) ? colours.blue : colours.third, 1.4);
      if (told) {
        disc(m.x, m.y, 1.6);
        fill(colours.blue);
      }
      if (m.words && worded) write(m.words, colours.second);
    },
    status(m, { at, moving, hair, shown, lit }) {
      const is = yetToReach((c) => c.told.get(m.key)) ? before.marks.get(m.key) ?? m : m, colour = colours[is.health], r = m.width / 2;
      const since = playing && moving ? at - (shown.told.get(m.key) ?? Infinity) : Infinity, opaque = ctx.globalAlpha;
      const beats = is.idling || still.matches ? 1 : 0.62 + 0.38 * Math.cos(performance.now() / 255);
      if (since >= 0 && since < ring) {
        disc(m.x, m.y, r + since / ring * (r > 20 ? 21 : r * 1.8 + 3));
        stroke(alpha(colour, 0.5 * (1 - since / ring)), 1.5);
      }
      if (m.key === now.nodes[0].key) {
        disc(m.x, m.y, r + 9);
        fill(alpha(colour, 0.13));
        pill(m);
        fill(colours.paper);
        ctx.globalAlpha = opaque * beats;
        stroke(colour, 4.5);
        ctx.globalAlpha = opaque;
        return glyph(m.icon, m.x, m.y, m.size * 0.46, colours.label);
      }
      pill(m, 1.3);
      fill(colours.bg);
      ctx.globalAlpha = opaque * beats;
      pill(m, since >= 0 && since < empties ? r * 0.6 * Math.sin(Math.PI * since / empties) : 0);
      fill(colour);
      ctx.globalAlpha = opaque;
      if (!lit?.keys.has(m.key)) return;
      pill(m, 2.5);
      stroke(colours.blue, Math.max(1.5, hair));
    },
  };

  const drawComet = (line, light, at, colour, quiet) => {
    const p = Math.min(1, (at - light.from) / (light.to - light.from)), gone = Math.max(0, (at - light.to) / comet.fades);
    const head = (p < 0.5 ? 2 * p * p : 1 - (2 - 2 * p) ** 2 / 2) * line.length, tail = Math.min(comet.length, line.length * 0.8) * (1 - gone);
    for (let i = 0; i < comet.pieces; i++) {
      const a = Math.max(0, head - tail * (1 - i / comet.pieces)), b = Math.max(0, head - tail * (1 - (i + 1) / comet.pieces));
      if (b <= a) continue;
      const from = along(line, a), to = along(line, b);
      ctx.beginPath();
      ctx.moveTo(from.x, from.y);
      line.far.forEach((d, j) => d > a && d < b && ctx.lineTo(line.at[j].x, line.at[j].y));
      ctx.lineTo(to.x, to.y);
      stroke(alpha(colour, ((i + 1) / comet.pieces) ** 1.7 * (quiet ? 0.55 : 1) * (1 - gone)), (quiet ? 1.2 : 1.6) + 1.3 * i / comet.pieces);
    }
    if (gone) return;
    const { x, y } = along(line, head);
    disc(x, y, quiet ? 1.9 : 3);
    fill(colour);
  };

  const drawColumns = (width, ratio) => {
    ctx.setTransform(ratio, 0, 0, ratio, 0, 0);
    if (view.y < header) {
      ctx.fillStyle = colours.bg;
      ctx.fillRect(0, 0, width, header);
      ctx.fillStyle = colours.faint;
      ctx.fillRect(0, header, width, 1);
    }
    const said = now.columns.map((c) => ({ title: { text: c.title, x: view.x + c.x * view.zoom, size: 11.5, align: "center", bold: true }, says: { text: c.says, x: view.x + c.x * view.zoom, y: 28, size: 10.5, align: "center" } }));
    const halves = said.map(({ says }) => {
      ctx.font = font(says);
      return ctx.measureText(says.text).width / 2;
    });
    const fits = said.every(({ says }, i) => !i || says.x - halves[i] > said[i - 1].says.x + halves[i - 1] + 4);
    for (const { title, says } of said) {
      write({ ...title, y: fits ? 13 : 20 }, colours.label);
      if (fits) write(says, colours.second);
    }
  };

  const under = (at) => {
    if (!shows()) return null;
    const x = (at.x - view.x) / view.zoom, y = (at.y - view.y) / view.zoom, worded = view.zoom >= now.wordsFrom;
    const slack = (narrow.matches ? 12 : 3) / view.zoom;
    let key = null, best = slack;
    for (const m of now.marks.values()) {
      let left = m.x - m.width / 2, right = m.x + m.width / 2;
      if (m.words && worded && m.words.align !== "center") {
        ctx.font = font(m.words);
        const long = ctx.measureText(m.words.text).width;
        left = Math.min(left, m.words.x - (m.words.align === "right" ? long : 0));
        right = Math.max(right, m.words.x + (m.words.align === "right" ? 0 : long));
      }
      const d = Math.hypot(Math.max(0, left - x, x - right), Math.max(0, Math.abs(y - m.y) - m.height / 2));
      if (d < best || d === best && !key) [key, best] = [m.key, d];
    }
    return { key, row: now.rows.find((r) => x >= r.x && x < r.x + r.width && y >= r.y && y < r.y + r.height)?.key };
  };

  const told = (key) => {
    const m = now.marks.get(key);
    if (m?.kind !== "each" || !change(marked)) return m;
    const f = change(marked).fills.get(key);
    return { ...m, says: [...m.says ?? [], f ? f.new ? now.ran.new : now.ran.same : now.ran.not] };
  };

  const pointAt = (is) => {
    if (!shows() || is?.key === pointed?.key && is?.row === pointed?.row) return;
    pointed = is;
    showPointed();
    if (!playing) draw();
  };

  const showPointed = () => {
    const key = pointed?.key, row = now.rows.find((r) => r.key === pointed?.row);
    const link = key ? stage().querySelector(`[data-key="${CSS.escape(key)}"][href]`) : row?.press;
    stage().querySelector("canvas.still").style.cursor = link ? "pointer" : "";
    showCard(key ? told(key) : row?.label ? { ...row, x: now.marks.get(now.state[0]?.key)?.x ?? row.x, y: row.y + row.height / 2 } : null);
  };

  const showCard = (it) => {
    const card = stage().querySelector(".pointed");
    card.hidden = !it;
    if (!it) return;
    const line = (tag, text) => Object.assign(document.createElement(tag), { textContent: text });
    card.replaceChildren(line("b", it.label));
    if (it.summary) {
      const p = line("p", it.summary);
      p.className = "is";
      p.prepend(Object.assign(document.createElement("span"), { className: "dot " + it.health }));
      card.append(p);
    }
    card.append(...(it.says ?? []).map((said) => line("p", said)));
    const g = stage(), below = view.y + (it.y + it.height / 2) * view.zoom + 9, above = view.y + (it.y - it.height / 2) * view.zoom - 9 - card.offsetHeight;
    card.style.left = Math.max(8, Math.min(view.x + it.x * view.zoom - 24, g.clientWidth - card.offsetWidth - 8)) + "px";
    card.style.top = Math.max(8, below + card.offsetHeight > g.clientHeight - 8 ? above : below) + "px";
  };

  const showSelected = () => {
    const key = view.selected, m = key && told(key);
    showSheet(m && { ...m, href: stage().querySelector(`[data-key="${CSS.escape(key)}"]`)?.getAttribute("href") });
    return m;
  };

  const select = (key) => {
    if (!shows()) return;
    view.selected = key;
    const m = showSelected();
    draw();
    if (m) aboveSheet(view.y + (m.y + m.height / 2) * view.zoom + 12);
  };

  const press = (key) => {
    pressed = key;
    pointed = null;
    showCard(null);
    stage().querySelector(`[data-row="${CSS.escape(key)}"]`)?.click();
  };

  const listed = () => {
    const list = stage()?.querySelector(".latest ol");
    if (!list) return;
    const key = playing && !change(playing.key).quiet ? playing.key : marked, buttons = [...list.querySelectorAll("button")];
    for (const button of buttons) {
      button.setAttribute("aria-current", button.dataset.change === key);
      button.onclick = () => replay(button.dataset.change);
    }
    const shown = buttons.find((button) => button.dataset.change === key) ?? buttons[0];
    list.style.setProperty("--shown", shown.offsetHeight + "px");
    const place = buttons.indexOf(shown);
    if (key !== brought.key || place !== brought.place) scrolled = Math.max(shown.offsetTop + shown.offsetHeight - list.clientHeight, Math.min(shown.offsetTop, scrolled));
    brought = { key, place };
    list.scrollTop = scrolled;
    list.onscroll = () => scrolled = list.scrollTop;
  };

  const fit = (opening) => {
    const g = stage(), { width, height } = size(), tall = narrow.matches, side = Math.min(20, Math.max(8, (g.clientWidth - width * now.wordsFrom - 1) / 2)), across = (g.clientWidth - 2 * side) / width;
    const top = across < now.wordsFrom ? 14 : header + 4, below = tall ? (g.querySelector(".latest")?.offsetHeight ?? 0) + 8 : 14;
    const whole = Math.min(across, (g.clientHeight - top - below) / height);
    const zoom = clamp(Math.min(roomiest, opening ? Math.max(whole, Math.min(tall ? 1 : 0.74, across)) : whole));
    Object.assign(view, { zoom, x: Math.max((g.clientWidth - width * zoom) / 2, side), y: top, fitted: true });
  };

  const showPressed = () => {
    const row = now.rows.find((r) => r.key === pressed);
    pressed = null;
    if (!row) return;
    if (narrow.matches && row.frame) return Object.assign(view, { zoom: 0.8, x: 8 - row.frame.x * 0.8, y: header + 8 - row.y * 0.8 });
    if (narrow.matches || row.press?.flag !== "open") fit(true);
    if (narrow.matches) view.y = Math.min(view.y, stage().clientHeight / 3 - row.y * view.zoom);
  };

  const arrived = () => {
    const drawn = stage().querySelector(".drawn");
    if (!drawn) return;
    if (narrow.matches !== "tall" in drawn.dataset) return resized();
    drawGlyphs(drawn.dataset.icons);
    comes(JSON.parse(drawn.textContent));
    if (!view.zoom) fit(true);
    if (pressed) showPressed();
    listed();
    if (pointed) pointed = { key: now.marks.has(pointed.key) ? pointed.key : null, row: pointed.row };
    showPointed();
    if (view.selected && !now.marks.has(view.selected)) view.selected = null;
    select(view.selected);
  };

  const resized = () => {
    const drawn = stage().querySelector(".drawn");
    if (!drawn) return;
    if (narrow.matches !== "tall" in drawn.dataset) {
      const to = new URL(location.href);
      narrow.matches ? to.searchParams.set("tall", "1") : to.searchParams.delete("tall");
      view.zoom = 0;
      history.replaceState(history.state, "", to);
      return refresh();
    }
    if (view.fitted) fit(true);
    draw();
  };

  dark.addEventListener("change", () => {
    colours = null;
    if (shows()) draw();
  });

  return {
    fit, select, arrived, resized, under,
    draw: () => shows() && render(),
    pointed: pointAt,
    tapped(at, e) {
      const is = under(at);
      if (!is) return;
      const href = is.key && stage().querySelector(`[data-key="${CSS.escape(is.key)}"]`)?.href;
      if (href && e.pointerType === "mouse") return location.assign(href);
      const mark = now.marks.get(is.key), row = now.rows.find((r) => r.key === is.row);
      if (row?.press && !(mark && (mark.kind === "status" || mark.words || row.frame))) return press(row.key);
      select(e.pointerType === "mouse" ? null : is.key);
    },
  };
};
