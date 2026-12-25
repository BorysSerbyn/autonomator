# Before a release

A release is tagged only when I say so, and only once `main`'s CI is green and CI's macOS checks passed on the commit to be tagged: `~/VMs/macos-ci/run <commit>`, `make ci` on a Mac, or the CI workflow started by hand.

Before the tag, on the commit to be tagged, Claude:
- runs the `regression-qa` skill and tells me how each scenario went. One that fails stops the release
- runs `make perf` and `make perf-reads` against the last release (`BASE=<its tag>`) and gives me both tables
- runs the Release workflow by hand on it (`gh workflow run Release --ref <branch or main>`): run that way it publishes nothing, and it's the only place the Windows install test runs. A job that fails there stops the release

Then `~/VMs/macos-ci/release major|minor|patch`, from that commit, releases it: it tags it, runs the macOS checks and builds and signs the Apple silicon app in the VM, then pushes the tag, and the Release workflow publishes it all. If it fails, nothing is released, and it's run again without the part. A tag is never pushed by itself. The VM is an Intel one, so nothing opens the Apple silicon app before it's out: I accepted that, over waiting for GitHub's Macs.

A perf regression is a judgement call, not a gate. A small one goes out, is reported with the release, and is fixed in a patch. A larger one may be a cost worth paying, but only I accept a cost: it comes to me with what it buys, and the release waits for my answer.
