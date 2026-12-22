# Before a release

A release is tagged only when I say so, and only once `main`'s CI is fully green, the macOS jobs included.

Before the tag, on the commit to be tagged, Claude:
- runs the `regression-qa` skill and tells me how each scenario went. One that fails stops the release
- runs `make perf` and `make perf-reads` against the last release (`BASE=<its tag>`) and gives me both tables. A regression stops the release
