# Contracts

The interfaces between the Go core and anything that talks to it (the menu bar app, future settings UI, scripts).

| File | What | Source |
|---|---|---|
| `cli.yaml` | Every CLI command: usage, flags, which JSON schema its `--json` output follows | Generated |
| `cli/<command>.schema.json` | JSON Schema of each command's `--json` output | Generated |
| `settings.schema.json` | Every setting: type, default, limits, unit, description | Generated from the settings registry |
| `run-status.schema.json` | The run-status file the core writes and frontends watch | Generated from the run-status types |
| `serve-request.schema.json`, `serve-message.schema.json` | The `serve` protocol: one JSON line per request, and per hello, response or event | Generated from the protocol types |
| `serve.yaml` | Every command `serve` runs: whether `--read-only` runs it, its request's `args` (a JSON Schema), its response's `output` schema, and whether the response carries a file (`notifications window`'s is `notifications-window.schema.json`) | Generated from the served commands |
| `openapi.yaml` | Every type a frontend reads (run status, each `--json` output) as OpenAPI components | Generated |
| `examples/` | Example files both the Go and Swift test suites check against; `examples/serve/` has `serve --read-only`'s messages (`*.message.json`) and answers (named after the command) | Hand-written |

Generated files come from `core/` (`make contracts`) and are committed; Go doc comments become schema descriptions. A Go test fails when they're out of date, so the code and the contract can't drift.

Frontends generate their types from `openapi.yaml` instead of hand-writing them: autonomator-ui does it at build time (Apple's swift-openapi-generator plugin, via a link to this file in `autonomator-ui/Sources/AutonomatorUICore/`). Change a Go type, run `make contracts`, and its types follow.

Adding a setting: add one entry to `core/internal/settings/registry.go`, then `make contracts`.
