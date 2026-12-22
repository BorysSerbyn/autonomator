# Before a release

A release is tagged only when I say so, and only once `main`'s CI is fully green, the macOS jobs included.

Before the tag, on the commit to be tagged, Claude:
- runs the `regression-qa` skill and tells me how each scenario went. One that fails stops the release
- runs `make perf` and `make perf-reads` against the last release (`BASE=<its tag>`) and gives me both tables

A perf regression is a judgement call, not a gate. A small one goes out, is reported with the release, and is fixed in a patch. A larger one may be a cost worth paying, but only I accept a cost: it comes to me with what it buys, and the release waits for my answer.
