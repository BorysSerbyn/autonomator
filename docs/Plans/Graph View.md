Back to [[Home]]. See also: [[Plans/Problems|Problems, and a tree of statuses]] · [[Spec/Technical Decisions|Technical Decisions]].

# Plan: the graph view

An Obsidian-like graph of the app's tree, the one the daemon already models, opened from the automations page (issue #186). In progress on the feature branch `graph-view`.

## What exists already
- `status [<head>] --detail all` gives every node below any head, each with its key, name, health, whether it's held, its problems, what below it stops it (`unmet`), what's directly below it (`below`) and its `target`.
- A node's kind was only its key's prefix: core, automation, stream, gatherer, chore, reactor, sign-in, plugin, permission, app, remote and the MCP connection.

## The core: the graph is part of status (decided)
- **A node says its kind.** `statustree.Node` answers `Kind()`, and its key is worked out from its kind and name. No new types and no type checks.
- **A `graph` detail.** `status --detail graph` is `all` with the drawing added by the edge as the status is printed, so the daemon and the reactors don't change, and `line`, `problems` and `all` print as they did, with no layout run.
  - Each node's `drawn`: its kind's icon and title, its place, a label and a summary for the overlay, and each edge down from it with its route.
  - The status's `graph`: the drawing's size, the icon size and a legend of the groups present (see the legend, below).
- **Groups can be hidden.** `--hide <group>` and `--show <group>` pick the groups drawn, changes to the edge's default, which hides Internal (what the app has without what I installed, most of the first ring) and Shared. A hidden node isn't laid out; what it leads to hangs from what leads to it. Hiding changes no node's health or problems, the head's included. The legend lists every group present, hidden ones included, each with its word for the flags and whether it's shown.
- **One table in the edge** gives each kind its title and icon, as `shownWords` does for routines and hooks (an automation is drawn as its section: a routine or a hook).
- **The layout is layered**, computed once in the edge by `github.com/nulab/autog` (MIT, pure Go, no dependencies beyond its tests'). Its layers are drawn as rings: the head at the centre, each layer a ring around it. Positions are points at zoom 1, from 0,0, which each frontend scales for zoom and pan. A status that's followed is laid out again only when the drawing's shape changes: a new colour or a run starting keeps the last layout.
- `make contracts` regenerates the contract, and from it the Go types and the Swift clients.

## The frontends: draw only, no graph library (decided)
- In both: a graph button at the top right of the automations page's nav bar.
- The graph view follows `status --watch --detail graph` while it's open.
- It draws nodes as icons, each with its status dot in its corner, and edges as polylines along their routes.
- Pointing at a node highlights its edges and shows the overlay (its label and summary).
- Clicking a node opens its target when the target is one the frontend can open; otherwise the click does nothing.
- It has a legend, + and − buttons, scroll-wheel zoom and drag to pan.
- Clicking a group in the legend hides it, or brings it back, by following again with a `--hide` or `--show` for each group clicked; the choice is kept while the graph is open, as its zoom is, and a newly opened graph starts from the core's default.
- SwiftUI: `Canvas` for the edges, views for the nodes, `onContinuousHover`, scroll and magnify for zoom. Icons are SF Symbols, mapped one to one from the core's icon names. No package.
- Fyne: one custom widget that zooms on scroll, pans on drag, highlights on hover and opens on tap, built from `canvas.Line` and the icons. Icons Fyne's theme lacks get SVGs beside `ui/icons.go`.
- Rejected: Grape (SwiftUI), which lays out its own force-directed graph and would fight the core's positions; fyne-x's `diagramwidget`, which is experimental, lets nodes be dragged and has no zoom.

## Remotes as sub-centres (decided)
- The app stays the centre; each remote is a sub-centre with its routines and hooks on a circle around it, one layer and no other kinds, to keep the drawing quiet.
- **No protocol change, nothing new in the daemon.** The status's `routines` already list every remote's automations with their remote, qualified names, verdicts and targets; the edge adds them as nodes below their remote at `--detail graph`, keyed `automation:<remote>:<name>`. A remote that's down, or runs nothing, is its node alone; hiding remotes hides what they run too.
- **The layout**: each remote and its automations stay out of autog's; the turn is the app's widest row followed by each remote's wedge, as wide as its circle; the remotes sit on a ring a layer past the first, each with its automations around it, the place facing the app left empty for the spoke.
- The legend, pointing, clicking and the health dots work as for the app's own: a remote's routine hides with Automation, and opens on its remote.
- The frontends draw it as given; the windows app's test drawing has a remote in it.

## The legend: four groups (decided)
- **Four entries, in this order**, each one word for `--hide` and `--show`: Automation (a bolt), Internal (a gear; hidden by default), Shared (hidden by default) and Remote (a server). Titles name the group alone.
- **Internal is what the app still reaches without passing through anything a file of mine defines**: its reporters, its own streams that are things in their own right (the clock, the status changes, its announcements), its tools, and its own things. Control loop elements, and a stream held by the one thing that reads it, aren't nodes and aren't drawn. Everything else is in Automation: what I installed, used yet or not, and what only my things rely on, such as an automation's plugin with its sign-in and permissions.
- **Shared is what so many things rely on that its lines would swamp the drawing**: the model backend, which every prompt relies on. Which things are Shared is the edge's own list; a node says nothing about how it's drawn.
- **Nodes keep their kind's icon and title**: a routine is still a clock, a sign-in a key; a reporter is a reporter, and a node with no kind is titled Internal. Each drawn node carries its group's word, which the desktop apps light by when I point at an entry.
- **The head has no entry**, and is never hidden.
- **The old words are refused**, as any word that names no group; the relay, whose page keeps them in its address, asks again without them and sends the page to itself with only the words the legend has.
- See "the core draws the graph view" in [[Spec/Technical Decisions|Technical Decisions]].

## The control loop view (decided)
- **The page's other view** (issue #311): how each thing is checked and kept, drawn from what every control loop element declares in code: its thing, its kind and what wakes it (the clock, a stream, a change to a thing, or, for the app's own controller, the things it asks what should exist). An element changes only its own thing, so an arrow between two loops is always a wake. A node says whether it judges itself, so a loop with neither an actuator nor a verdict shows as open.
- **`status --detail loops`** is the status with this drawing added by the edge, as `graph` is: each loop's things, elements, lines (those to other loops among them, curves as Bézier bends), the figure of me or the open end, the lines marked outside, and a key. Everything drawn has a key of its own. Words come already broken into lines and placed, shortened to their room.
- **Both details name the page's views** and their titles, and say in words why a drawing is empty, so a frontend writes neither.
- **The same legend and words** (`--hide`, `--show`), but it opens showing only Internal and Shared, and each frontend keeps the two views' choices apart.
- **The page has no title bar**, on either view; the switch between them is in the bar with back and forward.
- **A core that can't give it** names no views, so the relay's page of it has no switch.

## The relay (decided)
- **Asked of each core over serve**: `status` is served read-only, and the relay asks it for `detail: graph` with the page's `hide` and `show`, always `--local` (the core's own tree); the core's edge lays it out, the relay draws it. No new protocol: an older core refuses it, and the page says so.
- **A page per core**, `/cores/<name>/graph`, opened by a graph button beside the core's name; asked again on each live swap, so it follows the core.
- **Made for a phone**: the drawing fills the screen, pinch, drag, double tap and + − move it; a tap picks the nearest node and shows a card (Open when the relay has a page for it); the legend is a row of chips along the bottom that hides and shows groups through the page's address. Icons are an SVG sprite named as the core names them, a name it has no picture for drawn as a circle, as a node with no kind is.
- On `main` directly, as a simple change; see "the core draws the graph view" in [[Spec/Technical Decisions|Technical Decisions]].

## Phases
On the feature branch `graph-view`; each phase on a branch of its own, merged into it when done, one review of the whole before `main`.

| # | Phase | What it adds |
|---|---|---|
| 1 | **The core.** `Kind`, the `graph` detail and its view, autog, contracts, docs | `status --detail graph --json`, tested on a test home: kinds, legend, edges, every node placed without overlap |
| 2 | **The Fyne windows app** (`autonomator-tray/windows`) | The graph button and the graph view, tested so that pointing highlights and clicking opens the target |
| 3 | **SwiftUI** (`autonomator-ui`), by a fresh agent for the design | The same in the menu bar app's window; it can't be built on Linux, so it's reported unverified |

## Done when
Both windows open the graph from Automations and follow the status while it's open, every kind has its icon in each, and the docs say it once: a requirement for the view, the `graph` detail in Technical Requirements, and Technical Decisions on the layout in the edge, autog, `Kind` on the node and no graph library in the frontends.
