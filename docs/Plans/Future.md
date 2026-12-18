Back to [[Home]]. See also: [[Plans/Problems|Problems, and a tree of statuses]].

# Future plans

Work I've decided to leave for later, with what's known so far. Nothing here is planned yet.

## Judging and sending only what changed
A container pressure test of the problems plan, with 200 automations, measured the idle daemon at about 29% of a core, against 17% before the plan. What's left is in the design, not in waste:
- **Every state change judges the whole tree** (about 23% of the daemon's CPU). Judging only the nodes a change reaches, and their ancestors, would cut it.
- **Every status change sends the whole tree to everyone following it** (about 16%). With a remote of 200 automations, `status --watch` printed 61 lines a minute of about 155 KB each. Sending only what changed, a node at a time, would cut it, at the cost of a new idea in streams and in what the status reactors hear.
- **Every status change runs both status reactors**, and each run is another state change.

Worth doing once hundreds of automations are a real case.

## Refactoring the MCP server
I have plans for the MCP server beyond it being a node in the tree (`mcp.connect` to opt out, `connect the MCP server` as its hook). They're to be written.

## Profiling and oddities to look at
Found by the pressure test; each behaves the same as before the problems plan:
- **A restart with runs still queued** records each as missed and notifies, then "recovered" a minute later: about 60 notifications for 30 queued runs.
- **A hook flooded past its rate** flaps "missed / recovered / missed" within a second.
- **`app-events` after a restart** replays old notifications to a newly added hook.
- **A remote that can't be reached** ("No route to host") gets a fix that starts with `SSH_AUTH_SOCK`.
- **An upgrade leaves `*.json.lock` files behind.**
