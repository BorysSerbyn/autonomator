const followedView = (root, { ask, open, went, icons }) => {
  const still = matchMedia("(prefers-reduced-motion: reduce)"), dark = matchMedia("(prefers-color-scheme: dark)");
  const worstFirst = ["error", "attention", "ok", "none"];

  const part = (tag, name, more = {}) => Object.assign(document.createElement(tag), { className: name }, more);
  const gone = new AbortController();
  const legend = part("div", "followed-legend"), changes = part("div", "followed-changes"), stage = part("div", "followed-stage"), canvas = part("canvas", "followed-canvas"), card = part("div", "followed-card", { hidden: true }), rows = part("ul", "unseen"), said = part("div", "unseen"), zooming = part("div", "followed-zoom");
  said.setAttribute("aria-live", "polite");
  rows.setAttribute("aria-label", "Lines");
  legend.setAttribute("role", "group");
  canvas.setAttribute("aria-hidden", "true");
  stage.append(canvas, card);
  root.append(legend, stage, changes, zooming, rows, said);
  const ctx = canvas.getContext("2d");

  let now = null, before = null, colours = null;
  let question = {}, asking = null, waitingToAsk = null;
  let playing = null, trail = null, passing = null, queue = [], seen = null, playNext = null;
  let hover = null, pointer = null, sliding = null, scrolled = 0, landsAt = 0, view = { zoom: 1, x: 0, y: 0 }, touched = false, frame = 0, timer = 0, listOpen = false, othersToo = false;

  const flat = (points) => {
    const held = (p) => p.stays ? 1 : 0, on = [[points[0].x, points[0].y, held(points[0])]];
    const between = (n, at, to, from = to) => {
      for (let i = 1; i <= n; i++) on.push([...at(i / n), from + (to - from) * (i / n) ** 2 * (3 - 2 * i / n)]);
    };
    points.slice(1).forEach((p, i) => {
      const from = points[i], to = points[i + 2], last = on.at(-1);
      if (p.bend) {
        const [a, b] = p.bend;
        return between(26, (t) => ["x", "y"].map((k) => (1 - t) ** 3 * from[k] + 3 * (1 - t) ** 2 * t * a[k] + 3 * (1 - t) * t * t * b[k] + t ** 3 * p[k]), held(p), held(from));
      }
      const inward = Math.hypot(p.x - from.x, p.y - from.y), outward = to ? Math.hypot(to.x - p.x, to.y - p.y) : 0, turn = Math.min(p.turn ?? 0, inward / 2, outward / 2);
      if (turn < 0.5) return on.push([p.x, p.y, held(p)]);
      const start = [p.x + (from.x - p.x) * turn / inward, p.y + (from.y - p.y) * turn / inward], end = [p.x + (to.x - p.x) * turn / outward, p.y + (to.y - p.y) * turn / outward];
      on.push([...start, held(p)]);
      between(5, (t) => [0, 1].map((k) => (1 - t) ** 2 * start[k] + 2 * t * (1 - t) * [p.x, p.y][k] + t * t * end[k]), held(p));
    });
    return on;
  };
  const way = (line) => {
    const shift = stayed();
    if (line.shift === shift) return line;
    line.on ??= flat(line.points);
    line.pts = line.on.map(([x, y, held]) => [x, y + shift * held]);
    line.far = [0];
    line.pts.forEach(([x, y], i) => i && line.far.push(line.far[i - 1] + Math.hypot(x - line.pts[i - 1][0], y - line.pts[i - 1][1])));
    line.length = line.far.at(-1);
    line.shift = shift;
    return line;
  };
  const along = ({ pts, far }, at) => {
    let i = 1;
    while (i < far.length - 1 && far[i] < at) i++;
    const share = Math.max(0, Math.min(1, (at - far[i - 1]) / (far[i] - far[i - 1] || 1)));
    return [0, 1].map((k) => pts[i - 1][k] + (pts[i][k] - pts[i - 1][k]) * share);
  };
  const trace = (line, to = line.length) => {
    ctx.beginPath();
    line.pts.forEach((p, i) => line.far[i] <= to && ctx.lineTo(...p));
    if (to < line.length) ctx.lineTo(...along(line, to));
  };

  const played = (shown) => shown && {
    ...shown, state: new Set(shown.play.state), lights: shown.play.lights ?? [], fills: new Map((shown.play.fills ?? []).map((f) => [f.mark, f])),
    reach: new Map((shown.play.reach ?? []).map((r) => [r.key, r.at])), arrives: new Map((shown.play.lights ?? []).map((l) => [l.line, l.to])), graphs: new Map((shown.play.graphs ?? []).map((g) => [g.key, g])),
  };
  const indexed = (d) => ({
    ...d, marks: d.marks, named: new Map(d.marks.map((m) => [m.key, m])), rowNamed: new Map((d.rows ?? []).map((r) => [r.key, r])), written: new Map((d.texts ?? []).filter((t) => t.key).map((t) => [t.key, t.text])),
    health: new Map(d.lines.map((l) => [`${l.from}|${l.to}`, l.health])), legendWord: new Map(d.graphs.map((g) => [g.word, g])), shown: played(d.shown), quiet: played(d.quiet),
  });

  const stayed = () => Math.max(0, Math.min(now?.stays ?? 0, scrolled));
  const roomBelow = () => now.page.drawing.height - now.page.headings;
  const elapsed = () => !playing ? Infinity : playing.at ?? performance.now() - playing.from;
  const change = () => playing ? playing.is : trail;
  const news = () => playing && !playing.again;
  const notYet = (key) => news() && elapsed() < (playing.is.reach.get(key) ?? -1);
  const landed = (key) => news() && playing.is.reach.has(key) && !before.named.has(key) ? still.matches ? +(elapsed() >= playing.is.reach.get(key)) : Math.max(0, Math.min(1, (elapsed() - playing.is.reach.get(key)) / 180)) : 1;
  const got = (is, key) => is?.reach.has(key) && elapsed() >= is.reach.get(key);
  const as = (m) => notYet(m.key) ? { ...m, health: before.named.get(m.key)?.health ?? m.health } : m;

  const send = async (next) => {
    const { width, height } = root.getBoundingClientRect();
    if (!width || !height) return;
    waitingToAsk = { ...next, width: Math.round(width), height: Math.round(height) };
    if (asking) return;
    while (waitingToAsk) {
      asking = waitingToAsk;
      waitingToAsk = null;
      const is = await ask(asking);
      if (is && (!waitingToAsk || sameQuestion(waitingToAsk, asking))) comes(is);
    }
    asking = null;
  };
  const sameQuestion = (a, b) => (a.graph ?? "") === (b.graph ?? "") && (a.change ?? "") === (b.change ?? "") && sameList(a.open, b.open);
  const sameList = (a = [], b = []) => a.length === b.length && a.every((x, i) => x === b[i]);
  const go = (next) => {
    const elsewhere = (next.graph ?? "") !== (question.graph ?? "");
    went(next, elsewhere, scrolled);
    show(next);
  };
  const show = (next, at = 0) => {
    if ((next.graph ?? "") !== (question.graph ?? "")) {
      stop();
      trail = null;
      queue = [];
      othersToo = false;
      playNext = true;
      landsAt = at;
    }
    question = next;
    send(question);
  };

  const spots = () => new Map((now?.marks ?? []).map((m) => [m.key, [m.x * view.zoom + view.x, (m.stays ? m.y + stayed() : m.y) * view.zoom + view.y, m.width * view.zoom, m.height * view.zoom]]));
  const comes = (d) => {
    const was = now, from = spots(), next = indexed(d);
    const moved = was && ((was.asked.graph ?? "") !== (d.asked.graph ?? "") || !sameList(was.asked.open, d.asked.open) || !sameList([...was.rowNamed.keys()], [...next.rowNamed.keys()]));
    const elsewhere = was && (was.asked.graph ?? "") !== (d.asked.graph ?? "");
    if (!news()) before = elsewhere ? null : was;
    now = next;
    before ??= now;
    if (elsewhere) scrolled = landsAt;
    settle();
    if (moved && d.reveal) reveal(d.reveal);
    if (was && !still.matches && (moved || was.asked.width === d.asked.width && was.asked.height === d.asked.height)) slideFrom(from, moved);
    const fresh = d.changes.each.filter((c) => seen && !seen.has(c.key)).reverse(), first = !seen;
    seen = new Set(d.changes.each.map((c) => c.key));
    page();
    if (pointer) {
      hover = null;
      point(...pointer);
    }
    if (playing) {
      const same = playing.is.key === now.shown?.key ? now.shown : playing.is.key === now.quiet?.key ? now.quiet : null;
      if (same) playing.is = same;
      else stop();
    }
    if (trail) trail = now.shown;
    const quietly = now.quiet && now.quiet.key !== was?.quiet?.key && was;
    queue = [...queue, ...fresh].filter((c) => seen.has(c.key));
    if (queue.length > now.pace.waiting) queue = queue.slice(-1);
    if (playNext || first) {
      const wait = first || still.matches ? 0 : now.pace.settles;
      if (now.shown) play(now.shown, true, wait);
      playNext = null;
    } else if (!playing && !passing) nextOne(moved ? now.pace.slides : 0);
    if (quietly && !playing && !passing && !queue.length) play(now.quiet, false);
    loop();
    draw();
  };
  const nextOne = (wait = 0) => {
    const c = queue[0];
    if (!c) return;
    if (!c.here) {
      queue.shift();
      return passBy(c);
    }
    if (now.shown?.key !== c.key) {
      question = c.press;
      return send(question);
    }
    queue.shift();
    play(now.shown, false, wait);
  };
  const passBy = (c) => {
    passing = c;
    legendMarks();
    announce(c, c.graphs ?? []);
    timer = setTimeout(() => {
      passing = null;
      before = now;
      legendMarks();
      nextOne();
    }, now.pace.passes);
  };
  const announce = (c, graphs) => {
    const reached = graphs.filter((g) => !g.same).map((g) => now.legendWord.get(g.key)?.title);
    said.textContent = `${c.name}, ${c.what}.${now.graphs.length > reached.length && now.page.as !== "path" ? ` Changed: ${reached.join(", ") || "nothing"}` : ""}`;
  };
  const stop = () => {
    cancelAnimationFrame(frame);
    clearTimeout(timer);
    playing = passing = null;
  };
  const play = (is, again, wait = 0) => {
    stop();
    if (is !== now.quiet) trail = null;
    playing = { is, again, quiet: is === now.quiet, from: performance.now() + wait };
    if (!again && !playing.quiet) announce(is, is.play.graphs ?? []);
    lists();
    if (!still.matches) return loop();
    const steps = [...is.play.steps ?? [0]];
    const step = () => {
      if (!steps.length) return over();
      playing.at = steps.shift();
      draw();
      timer = setTimeout(step, now.pace.steps);
    };
    step();
  };
  const over = () => {
    const { quiet } = playing;
    stop();
    if (!quiet) trail = now.shown;
    before = now;
    draw();
    nextOne();
  };
  const loop = () => {
    cancelAnimationFrame(frame);
    frame = requestAnimationFrame(() => {
      if (sliding && performance.now() - sliding.from > now.pace.slides) sliding = null;
      if (playing && playing.at === undefined && elapsed() > playing.is.play.took) return over();
      draw();
      if (sliding || playing && playing.at === undefined) loop();
    });
  };

  const slideFrom = (from, redrawn) => {
    const offs = new Map();
    let any = redrawn;
    for (const m of now.marks) {
      const was = [m.key, ...m.was ?? []].map((k) => from.get(k)).find(Boolean);
      if (!was) continue;
      const off = [(was[0] - view.x) / view.zoom - m.x, (was[1] - view.y) / view.zoom - (m.stays ? m.y + stayed() : m.y), was[2] / view.zoom - m.width, was[3] / view.zoom - m.height];
      any ||= off.some((by) => Math.abs(by) > 0.5);
      offs.set(m.key, off);
    }
    if (any) sliding = { from: performance.now(), offs, redrawn };
  };
  const settle = () => {
    scrolled = Math.max(0, Math.min(scrolled, now.height - roomBelow()));
    if (touched) return;
    view = { zoom: 1, x: Math.max(0, (now.page.drawing.width - now.width) / 2), y: now.page.headings - scrolled };
  };
  const reveal = ({ y, height }) => {
    if (y >= scrolled && y + height <= scrolled + roomBelow()) return;
    scrolled = y - 6;
    settle();
  };
  const scroll = (by) => {
    const was = scrolled;
    scrolled += by;
    settle();
    if (was === scrolled) return;
    hover = null;
    card.hidden = true;
    draw();
  };
  const zoomBy = (k, x = now.page.drawing.width / 2, y = now.page.drawing.height / 2) => {
    const zoom = Math.max(0.15, Math.min(5, view.zoom * k));
    view = { zoom, x: x - (x - view.x) * zoom / view.zoom, y: y - (y - view.y) * zoom / view.zoom };
    touched = true;
    draw();
  };
  const fit = () => {
    const whole = !touched && now.height > roomBelow();
    touched = whole;
    if (!whole) settle();
    else {
      const zoom = Math.min(1, roomBelow() / now.height);
      view = { zoom, x: Math.max(0, (now.page.drawing.width - now.width * zoom) / 2), y: now.page.headings };
    }
    draw();
  };

  const readColours = () => {
    const probe = document.createElement("i"), one = document.createElement("canvas").getContext("2d", { willReadFrequently: true });
    root.append(probe);
    colours = { font: getComputedStyle(root).fontFamily };
    for (const [name, of] of Object.entries({ ok: "green", attention: "yellow", error: "red", none: "gray", accent: "blue", page: "bg", paper: "paper", label: "label", second: "second", third: "third", line: "line", faint: "faint", hover: "over", rule: "rule", soft: "soft" })) {
      probe.style.color = `var(--${of})`;
      one.clearRect(0, 0, 1, 1);
      one.fillStyle = getComputedStyle(probe).color;
      one.fillRect(0, 0, 1, 1);
      const [r, g, b, a] = one.getImageData(0, 0, 1, 1).data;
      colours[name] = `rgba(${r},${g},${b},${(a / 255).toFixed(3)})`;
    }
    probe.remove();
  };
  const alpha = (colour, a) => colour.replace(/([\d.]+)\)$/, (_, v) => `${v * a})`);
  const glyphs = new Map();
  const readGlyphs = async () => {
    const all = new DOMParser().parseFromString(await (await fetch(icons)).text(), "image/svg+xml");
    for (const icon of all.querySelectorAll("symbol")) glyphs.set(icon.id, { path: new Path2D([...icon.querySelectorAll("path")].map((p) => p.getAttribute("d")).join(" ")), size: +icon.getAttribute("viewBox").split(" ")[2] });
    if (now) draw();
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
  const disc = (x, y, r) => {
    ctx.beginPath();
    ctx.arc(x, y, r, 0, 7);
  };
  const round = (x, y, w, h, r) => {
    ctx.beginPath();
    ctx.roundRect(x, y, w, h, r);
  };
  const fill = (colour) => {
    ctx.fillStyle = colour;
    ctx.fill();
  };
  const stroke = (colour, width, dash = []) => {
    ctx.strokeStyle = colour;
    ctx.lineWidth = width;
    ctx.setLineDash(dash);
    ctx.stroke();
    ctx.setLineDash([]);
  };
  const write = (text, x, y, size, colour, align = "left", weight = 400) => {
    ctx.font = `${weight} ${size}px ${colours.font}`;
    ctx.fillStyle = colour;
    ctx.textAlign = align;
    ctx.textBaseline = "middle";
    ctx.fillText(text, x, y);
  };

  const pulse = (since, lasts, x, y, r, colour, width) => {
    if (!playing || since < 0 || since > lasts) return;
    disc(x, y, r * since / lasts + width.from);
    stroke(alpha(colour, 1 - since / lasts), width.line);
  };
  const outline = (m, more = 0) => round(m.x - m.width / 2 - more, m.y - m.height / 2 - more, m.width + 2 * more, m.height + 2 * more, (m.radius ?? Math.min(m.width, m.height) / 2) + more);
  const drawMark = {
    state(m, { is, at }) {
      const since = at - (is?.play.begins ?? 0), lit = is?.state.has(m.key) && since >= 0 && (!isQuiet() || playing);
      outline(m);
      fill(lit ? colours.accent : colours.none);
      if (lit && m.width === m.height) pulse(since, now.pace.rings, m.x, m.y, 7, colours.accent, { from: m.width / 2, line: 1.5 });
    },
    told(m, { is }) {
      const lit = got(is, m.key);
      outline(m);
      fill(lit ? colours.accent : colours.page);
      stroke(lit ? colours.accent : colours.third, 1);
    },
    evaluator(m, { is, at }) {
      const f = is?.fills.get(m.key), quiet = isQuiet(), started = f && at >= f.from, over = f && at >= f.to, named = m.height > 12;
      const fade = !quiet ? 1 : over ? Math.max(0, 1 - (at - f.to) / Math.max(1, f.fades - f.to)) : 0.5;
      const radius = m.radius ?? Math.min(m.height / 2, 12), shape = () => round(m.x - m.width / 2, m.y - m.height / 2, m.width, m.height, radius);
      shape();
      fill(colours.paper);
      if (started && fade > 0 && (!over || f.new)) {
        const share = over ? 1 : (at - f.from) / (f.to - f.from || 1);
        ctx.save();
        ctx.clip();
        ctx.fillStyle = alpha(colours.accent, (!over ? 0.6 : named || quiet ? 0.26 : 0.75) * fade);
        ctx.fillRect(m.x - m.width / 2, m.y - m.height / 2, m.down ? m.width : m.width * share, m.down ? m.height * share : m.height);
        ctx.restore();
      }
      shape();
      stroke(started && fade > 0 ? alpha(colours.accent, fade) : m.dashed ? colours.third : colours.line, named ? 1.1 : 0.9, m.dashed ? [3, 2.5] : []);
      if (over && !f.new && fade > 0) write("=", m.x + m.width / 2 + 2.5, m.y, named ? 13 : Math.max(9, m.height * 1.7), alpha(colours.accent, fade), "left", 600);
    },
    status(m, { is, at }) {
      const colour = colours[as(m).health], r = m.width / 2, reached = is?.reach.get(m.key);
      if (m.dashed) {
        disc(m.x, m.y, r + 2.6);
        fill(colours.page);
        stroke(got(is, m.key) ? colours.accent : colours.third, 1, [2, 2.2]);
      }
      disc(m.x, m.y, r);
      fill(colour);
      pulse(at - reached, now.pace.turns, m.x, m.y, 9, colour, { from: r, line: 2 });
    },
    app(m, { is, at }) {
      const colour = colours[as(m).health], r = m.width / 2;
      disc(m.x, m.y, r * 1.22);
      fill(alpha(colour, 0.16));
      disc(m.x, m.y, r);
      fill(colours.paper);
      stroke(colour, r * 0.14, m.dashed ? [4, 3] : []);
      pulse(at - is?.reach.get(m.key), now.pace.rings, m.x, m.y, 16, colour, { from: r, line: 3 });
    },
    end(m, { is, at }) {
      const reached = is?.reach.get(m.key), hit = got(is, m.key) && !isQuiet(), f = is?.fills.get(m.key);
      if (hit && playing && at < reached + now.pace.glows) {
        outline(m, 4);
        fill(alpha(colours.accent, 0.22 * (1 - (at - reached) / now.pace.glows)));
      }
      outline(m);
      fill(colours.paper);
      stroke(hit ? colours.accent : hover?.mark === m && m.press ? colours.third : colours.rule, hit ? 1.5 : 1);
      if (!f || f.new || at < f.to || isQuiet()) return;
      disc(m.x - m.width / 2 - 9, m.y, 7.5);
      fill(colours.page);
      write("=", m.x - m.width / 2 - 9, m.y, 13, colours.accent, "center", 600);
    },
    reached(m, { is }) {
      if (isQuiet() || !got(is, m.key)) return;
      outline(m);
      fill(alpha(colours.accent, 0.16));
    },
    box(m) {
      const line = m.outline ?? (m.colour === "paper" ? m.dashed ? "third" : "line" : null);
      outline(m);
      if (m.colour) fill(m.pale ? alpha(colours[m.colour], 0.24) : colours[m.colour]);
      if (line) stroke(colours[line], m.outline ? 1.2 : 1, m.dashed ? [3, 2.5] : []);
    },
  };
  const isQuiet = () => playing?.quiet;

  const draw = () => {
    if (!now || !root.isConnected) return;
    if (!colours) readColours();
    const { width, height } = now.page.drawing, ratio = devicePixelRatio || 1;
    if (canvas.width !== Math.round(width * ratio) || canvas.height !== Math.round(height * ratio)) Object.assign(canvas, { width: Math.round(width * ratio), height: Math.round(height * ratio) });
    ctx.setTransform(ratio, 0, 0, ratio, 0, 0);
    ctx.clearRect(0, 0, width, height);
    ctx.save();
    ctx.translate(view.x, view.y);
    ctx.scale(view.zoom, view.zoom);
    ctx.lineCap = ctx.lineJoin = "round";
    const is = change(), at = elapsed(), slid = sliding ? Math.min(1, (performance.now() - sliding.from) / now.pace.slides) : 1, ease = 1 - (1 - slid) ** 3, late = sliding && !sliding.redrawn ? 1 : Math.max(0, slid * 2 - 1);
    const lit = hover?.lit, on = (key) => !lit || !key || lit.marks.has(key) || lit.rows.has(key);
    const shift = stayed(), low = (p) => p.stays ? p.y + shift : p.y;

    for (const f of now.frames ?? []) {
      round(f.x, f.y, f.width, f.height, f.radius);
      stroke(colours.rule, 1);
    }
    if (hover?.row?.press) {
      const r = hover.row;
      round(r.x, r.y, r.width, r.head ?? r.height, 5);
      fill(colours.hover);
    }
    const moved = (key, m) => {
      const off = sliding?.offs.get(key), fresh = sliding && !sliding.redrawn && now.named.has(key);
      ctx.globalAlpha = (off ? 1 : fresh ? ease : late) * landed(m?.of ?? key) * (m ? on(m.of ?? m.key) ? 1 : 0.25 : 1);
      ctx.translate((off?.[0] ?? 0) * (1 - ease), (off?.[1] ?? 0) * (1 - ease));
      return m && off ? { ...m, width: m.width + off[2] * (1 - ease), height: m.height + off[3] * (1 - ease) } : m;
    };
    const ways = { is, at };
    const drawMarks = (under) => {
      for (const m of now.marks) {
        if (!!m.under !== under) continue;
        ctx.save();
        const as = moved(m.key, m);
        drawMark[m.kind]?.(m.stays ? { ...as, y: m.y + shift } : as, ways);
        ctx.restore();
      }
    };
    drawMarks(true);
    const coloured = [];
    now.lines.forEach((l, i) => {
      const lights = !lit || lit.lines.has(i);
      way(l);
      if (l.dashed) {
        ctx.globalAlpha = late * (lit ? 0.3 : 1);
        trace(l);
        stroke(colours.third, l.width, [3, 4]);
        return arrowhead(l, colours.third);
      }
      if (l.unseen && !(lit && lights)) return;
      const health = news() && at < (is.arrives.get(i) ?? -1) ? before.health.get(`${l.from}|${l.to}`) : l.health;
      if (health) return coloured.push([l, health, lights]);
      ctx.globalAlpha = late * (lights ? 1 : 0.22);
      trace(l);
      stroke(l.tone ? alpha(colours[l.tone], l.faint ? 0.5 : 1) : lit && lights ? alpha(colours.label, 0.75) : l.faint ? colours.faint : colours.line, l.width);
    });
    coloured.sort((a, b) => worstFirst.indexOf(b[1]) - worstFirst.indexOf(a[1]));
    for (const [l, health, lights] of coloured) {
      ctx.globalAlpha = late * (lights ? 1 : 0.22);
      trace(l);
      stroke(colours[health], Math.max(1.6, l.width));
    }
    ctx.globalAlpha = late * (lit ? 0.22 : 1);
    for (const j of now.joints ?? []) {
      disc(j.x, low(j), 1.5);
      fill(colours.line);
    }
    for (const light of is?.lights ?? []) {
      const l = now.lines[light.line];
      if (at < light.from || at >= light.fades) continue;
      const colour = light.health ? colours[light.health] : colours.accent, share = playing?.at !== undefined ? 1 : Math.min(1, (at - light.from) / (light.to - light.from));
      if (!l.unseen) {
        ctx.globalAlpha = (!lit || lit.lines.has(light.line) ? late : 0.22) * (isQuiet() ? Math.max(0, 1 - Math.max(0, at - light.to) / (light.fades - light.to)) : 1);
        trace(l, l.length * share);
        stroke(alpha(colour, isQuiet() ? 0.3 : l.health ? 1 : 0.8), Math.max(1.7, l.width * 0.8));
      }
      if (share === 1) {
        if (l.dashed) arrowhead(l, colour);
        continue;
      }
      ctx.globalAlpha = isQuiet() ? 0.45 : 1;
      const [x, y] = along(l, l.length * share);
      disc(x, y, 7.5);
      fill(alpha(colour, 0.22));
      disc(x, y, 3.3);
      fill(colour);
    }
    drawMarks(false);
    for (const r of now.rows ?? []) {
      if (!r.arrow) continue;
      ctx.globalAlpha = late * (on(r.key) ? 1 : 0.35);
      ctx.beginPath();
      for (const [dx, dy] of [[-2, -3.8], [2.3, 0], [-2, 3.8]]) ctx.lineTo(r.arrow.x + (r.open ? -dy : dx), r.arrow.y + (r.open ? dx : dy));
      stroke(colours.third, 1.4);
    }
    for (const i of now.icons ?? []) {
      ctx.save();
      moved(i.of);
      ctx.globalAlpha *= on(i.of) ? 1 : 0.35;
      glyph(i.name, i.x, low(i), i.size, i.tone === "onAccent" ? "#fff" : colours[i.tone] ?? colours.label);
      ctx.restore();
    }
    for (const t of now.texts ?? []) {
      const about = is?.state.has(t.of) && at >= (is.play.begins ?? 0) && (!isQuiet() || playing);
      ctx.save();
      moved(t.of);
      ctx.globalAlpha *= on(t.of) ? 1 : 0.35;
      const text = t.key && notYet(t.of) ? before.written.get(t.key) ?? t.text : t.text, colour = about ? colours.label : t.tone === "onAccent" ? "#fff" : colours[t.tone] ?? colours.label;
      ctx.translate(t.x, low(t));
      if (t.upright) ctx.rotate(-Math.PI / 2);
      write(text, 0, 0, t.size, colour, t.align, t.bold ? 600 : about ? 500 : 400);
      ctx.restore();
    }
    ctx.restore();
    ctx.globalAlpha = late;
    drawHeadings(width);
    ctx.globalAlpha = 1;
    drawScrollbar(width);
    legendMarks();
  };
  const arrowhead = ({ pts }, colour) => {
    const [x, y] = pts.at(-1), [px, py] = pts.at(-2);
    ctx.save();
    ctx.translate(x, y);
    ctx.rotate(Math.atan2(y - py, x - px));
    ctx.beginPath();
    for (const [dx, dy] of [[-4.5, -4], [0.5, 0], [-4.5, 4]]) ctx.lineTo(dx, dy);
    stroke(colour, 1.2);
    ctx.restore();
  };
  const drawHeadings = (width) => {
    if (!now.headings?.length) return;
    const high = now.page.headings;
    ctx.fillStyle = colours.page;
    ctx.fillRect(0, 0, width, high);
    for (const h of now.headings) {
      const x = view.x + h.x * view.zoom;
      write(h.title, x, high > 30 ? 14 : 13, 12, h.press ? colours.accent : colours.label, "center", 600);
      if (h.says) write(h.says, x, 30, 11, colours.second, "center");
    }
  };
  const drawScrollbar = (width) => {
    const room = roomBelow();
    if (touched || now.height <= room + 1) return;
    const high = Math.max(24, room * room / now.height);
    round(width - 6, now.page.headings + 2 + (room - high - 4) * scrolled / (now.height - room), 4, high, 2);
    fill(alpha(colours.none, 0.55));
  };

  const place = (el, f) => Object.assign(el.style, { left: `${f.x}px`, top: `${f.y}px`, width: `${f.width}px`, height: `${f.height}px` });
  const icon = (name) => `<svg viewBox="0 0 24 24"><use href="${icons}#${name}"/></svg>`;
  const button = (name, press, text = "") => {
    const b = part("button", name, { type: "button", textContent: text });
    b.onclick = press;
    return b;
  };
  const page = () => {
    const { page } = now;
    root.dataset.as = page.as;
    root.classList.toggle("listed", !!page.listed);
    place(legend, page.legend);
    place(stage, page.drawing);
    place(changes, page.changes);
    legend.hidden = !page.legend.height;
    changes.hidden = zooming.hidden = !page.changes.height;
    legend.setAttribute("aria-label", now.title);
    Object.assign(canvas.style, { width: `${page.drawing.width}px`, height: `${page.drawing.height}px` });
    legend.replaceChildren(...now.graphs.map((g) => {
      const b = button("", () => go(g.press));
      b.dataset.graph = g.word;
      b.setAttribute("aria-current", !!g.here);
      b.innerHTML = `${icon(g.icon)}<i></i><b></b><small></small><span class="hit" aria-hidden="true"></span>`;
      b.querySelector("b").textContent = g.title;
      b.disabled = page.as === "path" && !!g.here;
      return b;
    }));
    legend.dataset.title = now.title;
    rows.replaceChildren(...(now.rows ?? []).filter((r) => r.press).map((r) => {
      const li = part("li", "");
      li.append(button("", () => go(r.press), r.label));
      return li;
    }), ...now.marks.filter((m) => m.label && (m.opens || m.press)).map((m) => {
      const li = part("li", "");
      li.append(button("", () => m.press ? go(m.press) : open(m), [m.label, ...m.says ?? []].join(". ")));
      return li;
    }));
    lists();
    legendMarks();
  };
  const legendMarks = () => {
    const is = passing ? new Map((passing.graphs ?? []).map((g) => [g.key, g])) : isQuiet() ? null : change()?.graphs, at = passing ? Infinity : elapsed();
    for (const b of legend.children) {
      const word = b.dataset.graph, hit = is?.get(word), came = hit && at >= hit.at, g = news() && hit && !came ? before.legendWord.get(word) ?? now.legendWord.get(word) : now.legendWord.get(word);
      const says = `${g.says}|${g.health ?? ""}|${came ? hit.same ? "in" : "end" : ""}|${!!hover?.leads && !hover.leads.has(word)}`;
      if (b.dataset.says === says) continue;
      b.dataset.says = says;
      b.querySelector("small").textContent = g.says;
      b.dataset.health = g.health ?? "";
      b.querySelector(".hit").className = `hit ${came ? hit.same ? "in" : "end" : ""}`;
      b.classList.toggle("off", !!word && !!hover?.leads && !hover.leads.has(word));
      b.title = g.says + (came ? hit.same ? ". The change shown came in, and changed nothing here" : ". The change shown got here" : "");
    }
  };
  const chips = (is) => {
    const all = part("div", "chips");
    all.append(part("span", "", { textContent: is.reached }));
    for (const e of is.ends ?? []) all.append(button(e.here ? "here" : "", () => e.here || go(e.press), e.title));
    return all;
  };
  const did = (name, text) => {
    const line = part("div", `did ${name}`);
    line.innerHTML = `<svg viewBox="0 0 24 12">${name === "changed" ? '<circle cx="8" cy="6" r="3.4" stroke="none"/>' : '<rect x="1" y="2" width="15" height="8" rx="4"/>'}${name === "same" ? '<path d="M19 4.7h4M19 7.3h4" fill="none"/>' : ""}</svg><span></span>`;
    line.querySelector("span").textContent = text;
    return line;
  };
  const again = (c) => {
    listOpen = false;
    queue = [];
    if (now.shown?.key === c.key) return play(now.shown, true);
    question = c.press;
    playNext = true;
    send(question);
  };
  const lists = () => {
    const { shown, changes: { each, title, latest, none, others, fewer } } = now, line = part("div", "line"), listed = part("div", "list"), all = part("ol", "");
    for (const c of each) {
      const is = c.key === shown?.key;
      if (!is && c.here !== "reached" && !(othersToo && c.here)) continue;
      const li = part("li", is ? "shown" : ""), b = button("", () => again(c));
      b.append(...[["b", c.name], ["i", c.what], ["time", c.at]].map(([tag, textContent]) => part(tag, "", { textContent })));
      li.append(b);
      if (is) li.append(did("changed", shown.changed), ...shown.new ? [did("new", shown.new)] : [], ...shown.same ? [did("same", shown.same)] : [], chips(shown), part("div", "took", { textContent: shown.took }));
      all.append(li);
    }
    if (none && !all.children.length) all.append(part("li", "more", { textContent: none }));
    if (others) {
      const li = part("li", "");
      li.append(button("more", () => {
        othersToo = !othersToo;
        lists();
      }, othersToo ? fewer : others));
      all.append(li);
    }
    listed.append(part("h2", "", { textContent: title }), all);
    const one = button("one", () => shown && play(now.shown, true));
    one.append(...[["b", shown?.name ?? none ?? ""], ["i", shown?.what ?? ""], ["time", shown?.at ?? ""]].map(([tag, textContent]) => part(tag, "", { textContent })));
    line.append(one, ...shown ? [chips(shown)] : [], button("many", () => {
      listOpen = !listOpen;
      changes.classList.toggle("open", listOpen);
    }, `${latest} ⌃`));
    const top = changes.querySelector("ol")?.scrollTop ?? 0;
    listed.style.setProperty("--room", `${now.page.drawing.height - 8}px`);
    changes.replaceChildren(line, listed);
    all.scrollTop = top;
    changes.classList.toggle("open", listOpen);
  };

  const under = (px, py) => {
    const high = now.page.headings;
    if (py < high) {
      const h = now.headings?.find((h) => h.press && Math.abs(px - view.x - h.x * view.zoom) < 40);
      return h ? { heading: h, key: h.title } : null;
    }
    const x = (px - view.x) / view.zoom, y = (py - view.y) / view.zoom, slack = 4 / view.zoom;
    let mark = null, least = Infinity;
    for (const m of now.marks) {
      if (!m.label) continue;
      const w = Math.max(4, m.width / 2), h = Math.max(4, m.height / 2), my = m.stays ? m.y + stayed() : m.y;
      if (Math.abs(x - m.x) < w + slack && Math.abs(y - my) < h + slack / 2 && w * h < least) [mark, least] = [m, w * h];
    }
    if (mark) return { mark, key: mark.key };
    const row = now.rows?.find((r) => y >= r.y && y < r.y + r.height && x > r.x - 2 && x < r.x + r.width);
    return row ? { row, key: `row ${row.key}` } : null;
  };
  const hint = ({ label, says, ran, does }) => {
    card.replaceChildren(part("b", "", { textContent: label }), ...[...says ?? [], ...ran && !playing ? [ran] : []].map((textContent) => part("p", "", { textContent })), ...does ? [part("p", "does", { textContent: does })] : []);
    card.hidden = false;
  };
  const point = (px, py) => {
    pointer = [px, py];
    const at = under(px, py), is = at?.mark ?? at?.row;
    canvas.style.cursor = at && (at.heading || is.press || is.opens) ? "pointer" : "default";
    if (at?.key !== hover?.key) {
      hover = null;
      card.hidden = true;
      if (at && !at.heading) {
        const lines = new Set(is.joined), marks = new Set(at.mark ? [at.mark.key] : now.marks.filter((m) => m.row === at.row.key).map((m) => m.key));
        for (const i of lines) marks.add(now.lines[i].from).add(now.lines[i].to);
        const lit = new Set([...marks].map((key) => now.named.get(key)?.row).filter(Boolean));
        if (at.row) lit.add(at.row.key);
        for (const key of is.with ?? []) marks.add(key);
        hover = { ...at, lit: lines.size || at.mark ? { lines, marks, rows: lit } : null, leads: is.leads && new Set(is.leads) };
        if (is.label) hint(is);
      }
      draw();
    }
    if (card.hidden) return;
    const { width, height } = now.page.drawing, w = card.offsetWidth, h = card.offsetHeight;
    card.style.left = `${Math.max(6, Math.min(width - w - 6, px + 16 + w > width ? px - w - 14 : px + 16))}px`;
    card.style.top = `${Math.max(6, Math.min(height - h - 6, py + 14))}px`;
  };
  const press = (px, py) => {
    const at = under(px, py), is = at?.heading ?? at?.mark ?? at?.row;
    if (is?.press) return go(is.press);
    if (is?.opens) return open(is);
    point(px, py);
  };

  const fingers = new Map();
  let dragged = 0, apart = 0;
  canvas.onpointerdown = (e) => {
    canvas.setPointerCapture(e.pointerId);
    fingers.set(e.pointerId, [e.offsetX, e.offsetY]);
    dragged = apart = 0;
  };
  canvas.onpointermove = (e) => {
    const was = fingers.get(e.pointerId), at = [e.offsetX, e.offsetY];
    if (!now) return;
    if (!was) return e.pointerType === "touch" ? undefined : point(...at);
    fingers.set(e.pointerId, at);
    if (fingers.size === 2) {
      const [a, b] = [...fingers.values()], gap = Math.hypot(a[0] - b[0], a[1] - b[1]);
      if (apart) zoomBy(gap / apart, (a[0] + b[0]) / 2, (a[1] + b[1]) / 2);
      apart = gap;
      dragged = 99;
      return;
    }
    dragged += Math.abs(at[0] - was[0]) + Math.abs(at[1] - was[1]);
    if (dragged <= 4) return;
    if (!touched) return scroll(was[1] - at[1]);
    view.x += at[0] - was[0];
    view.y += at[1] - was[1];
    draw();
  };
  canvas.onpointerup = canvas.onpointercancel = (e) => {
    if (fingers.delete(e.pointerId) && dragged <= 4 && e.type === "pointerup" && now) press(e.offsetX, e.offsetY);
    apart = 0;
  };
  canvas.onpointerleave = (e) => {
    if (e.pointerType === "touch") return;
    pointer = null;
    if (!hover) return;
    hover = null;
    card.hidden = true;
    draw();
  };
  canvas.addEventListener("wheel", (e) => {
    e.preventDefault();
    if (!now) return;
    if (e.ctrlKey || e.metaKey) return zoomBy(Math.exp(-e.deltaY * 0.01), e.offsetX, e.offsetY);
    if (!touched) return scroll(e.deltaY);
    view.x -= e.deltaX;
    view.y -= e.deltaY;
    draw();
  }, { passive: false });
  document.addEventListener("pointerdown", (e) => {
    if (!listOpen || changes.contains(e.target)) return;
    listOpen = false;
    changes.classList.remove("open");
  }, gone);
  dark.addEventListener("change", () => {
    readColours();
    draw();
  }, gone);
  for (const [label, path, press] of [["Zoom out", "M8 11h6", () => zoomBy(1 / 1.3)], ["Show it all", "M4 9V4h5M15 4h5v5M20 15v5h-5M9 20H4v-5", fit], ["Zoom in", "M8 11h6M11 8v6", () => zoomBy(1.3)]]) {
    const b = button("", press);
    b.setAttribute("aria-label", label);
    b.innerHTML = `<svg viewBox="0 0 24 24">${press === fit ? "" : '<circle cx="11" cy="11" r="7"/><path d="M16.2 16.2L21 21"/>'}<path d="${path}"/></svg>`;
    zooming.append(b);
  }
  const sized = new ResizeObserver(() => {
    if (root.isConnected) return question && send(question);
    sized.disconnect();
    gone.abort();
    stop();
  });
  sized.observe(root);
  readGlyphs();

  return { show, refresh: () => send(question) };
};

const followedPage = () => {
  const root = document.querySelector(".followed");
  if (!root || root.view) return;
  const first = JSON.parse(root.querySelector("script").textContent), { from, icons } = root.dataset;
  let hrefs = {};
  const words = ({ graph, open = [] }) => new URLSearchParams([...graph ? [["of", graph]] : [], ...open.map((o) => ["open", o])]);
  const inAddress = () => {
    const at = new URLSearchParams(location.search), graph = at.get("of");
    return { ...graph && { graph }, ...at.has("open") && { open: at.getAll("open") } };
  };
  const addressOf = (question) => {
    const at = new URLSearchParams(location.search);
    for (const word of ["of", "open"]) at.delete(word);
    for (const [word, is] of words(question)) at.append(word, is);
    return `${location.pathname}?${at}`;
  };
  const ask = async (question) => {
    document.cookie = `room=${question.width}x${question.height}; path=/cores; max-age=31536000; samesite=lax`;
    const same = ["graph", "change", "width", "height"].every((k) => (first.asked[k] ?? "") === (question[k] ?? "")) && `${first.asked.open ?? []}` === `${question.open ?? []}`;
    if (same && !root.view.asked) {
      root.view.asked = true;
      hrefs = first.hrefs;
      return first;
    }
    root.view.asked = true;
    const asked = words(question);
    for (const k of ["change", "width", "height"]) if (question[k]) asked.set(k, question[k]);
    const res = await fetch(`${from}?${asked}`).catch(() => null);
    if (!res || !root.isConnected) return null;
    if (!res.ok || res.redirected) return location.reload();
    const drawing = await res.json();
    hrefs = drawing.hrefs;
    return drawing;
  };
  root.view = followedView(root, {
    ask, icons,
    open: ({ key }) => hrefs[key] && location.assign(hrefs[key]),
    went: (question, elsewhere, scrolled) => {
      if (elsewhere) history.replaceState({ scrolled }, "");
      history[elsewhere ? "pushState" : "replaceState"](null, "", addressOf(question));
      for (const a of document.querySelectorAll(".switch a:not([aria-current])")) {
        const to = new URL(a.href);
        to.searchParams.set(from.split("/").at(-1), words(question));
        a.href = to;
      }
    },
  });
  root.view.returned = (scrolled) => root.view.show(inAddress(), scrolled);
  root.view.returned();
};
addEventListener("popstate", (e) => document.querySelector(".followed")?.view.returned(e.state?.scrolled));
document.addEventListener("relay:swapped", followedPage);
document.addEventListener("relay:changed", (e) => {
  const { view } = document.querySelector(".followed") ?? {};
  if (!view) return;
  e.preventDefault();
  view.refresh();
});
followedPage();
