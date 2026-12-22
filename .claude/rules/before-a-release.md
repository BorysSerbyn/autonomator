# Before a release

A release is tagged only when I say so, and only once `main`'s CI is fully green, the macOS jobs included.

Before the tag, Claude runs the `regression-qa` skill on the commit to be tagged and tells me how each scenario went. One that fails stops the release.
