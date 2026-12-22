Autonomator runs LLM **routines** on a schedule and **hooks** on events: prompt files that a model runs in the background, at a time or when something happens, with the tools I allow from MCP servers, or programs run the same way. A Go core and the `autono` CLI do the work; on macOS, autonomator-ui (a menu bar status indicator, and one window with routines, hooks, setup and settings) sits on top, and on Linux and Windows (experimental) a tray (autonomator-tray) with the same window (autonomator-windows). On its own the app does nothing: the routines and hooks I add give it a purpose.

## Guides
Everything needed to use the app, in reading order:
- [[Guides/Getting started|Getting started]] (what it is; install, setup, update, uninstall)
- [[Guides/The menu bar app|The menu bar app]] (the status dot, its menu and window, notifications; the tray on Linux and Windows)
- [[Guides/Routines|Routines]] (templates, dry runs, trust, turning them on, running, history, memories)
- [[Guides/Writing a routine|Writing a routine]] (the routine file, through `autono guide automations`)
- [[Guides/Writing a program|Writing a program]] (a routine that runs an executable rather than a prompt, through `autono guide programs`)
- [[Guides/Writing a hook|Writing a hook]] (a prompt or program run on events, and the stream that prints them, through `autono guide hooks`)
- [[Guides/Plugins and sign-ins|Plugins and sign-ins]] (the model backend, plugins, signing in)
- [[Guides/Adding a plugin|Adding a plugin]] (any MCP server, or one of your own as a folder, through `autono guide plugins`; servers in the config file)
- [[Guides/Settings|Settings]] (app-wide and per routine, the usage limit, start at login)
- [[Guides/Installing a server|Installing a server]] (`--server`, signing in without a browser, its secrets file, keeping it running)
- [[Guides/Remotes|Remotes]] (other cores over SSH: adding one, keys, who can use it, their status and notifications)
- [[Guides/The relay|The relay]] (every core's status on my phone: installing and running it, adding cores, HTTPS, the home-screen app, a core's graph, notifications, updating)
- [[Guides/Using it from Claude|Using it from Claude]] (the MCP server)
- [[Guides/Troubleshooting|Troubleshooting]] (a red dot, `status --check`, run history, logs)
- [[Guides/Developing|Developing]] (building, testing, releasing, and building another app on it)

## Spec
What the app is, and why it's built the way it is:
- [[Spec/Scope|Scope]] (what it is and isn't, in a page)
- [[Spec/Requirements/Functional/Functional Requirements|Functional Requirements]]
- [[Spec/Requirements/Functional/Agentic Functional Requirements|Agentic Functional Requirements]] (Claude as a frontend; the agent inside a routine)
- [[Spec/Requirements/Technical/Technical Requirements|Technical Requirements]]
- Distribution: [[Spec/Requirements/Functional/Distribution|functional]] · [[Spec/Requirements/Technical/Distribution|technical]]
- [[Spec/Technical Decisions|Technical Decisions]] (what shapes the app, and what was rejected)

## Glossary
[[Glossary]]: the terms the code and the docs use, each defined as the code has it.

## Working notes
- Complexity analysis: [[Complexity analysis/De-complexify|De-complexify]] (the concepts in the app, their rough sizes, and where complexity could be cut) · [[Complexity analysis/Frontends|Frontends]]
- Plans: [[Plans/Problems|Problems, and a tree of statuses]] (setup, doctor, status and health on one concept) · [[Plans/Frontends|Frontends]] (sharing logic between the frontends) · [[Plans/Hooks|A minimal hook]] (a gatherer is a hook; an automation is a hook and more) · [[Plans/Bounded Memory|Bounded memory]] (nothing grows without a bound) · [[Plans/MCP Server|The MCP server]] (one process, fewer tokens) · [[Plans/Graph View|The graph view]] (the tree drawn, laid out in the core) · [[Plans/Ancestors|Lessons from the design's ancestors]] (control theory first, then Kubernetes, Redis, build systems and the rest: what each has to teach, and where the design is unusual) · [[Plans/Future|Future plans]] (work left for later)
