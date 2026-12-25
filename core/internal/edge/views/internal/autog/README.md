# autog, with its ordering made faster

This is [autog](https://github.com/nulab/autog) v0.13.0, MIT licensed (`LICENSE`), whole but for its tests and tools. It differs in its import paths, in the field names in `internal/phase5/splines.go` that `go vet` asks for, and in two functions of `internal/phase3/wmedian.go`, which order each layer and give the same order as they did:

- `transpose`, which decides whether to swap two neighbours in a layer, counted every crossing between that layer and the ones beside it, twice for each pair. It counts those between the pair's own edges, the only ones a swap changes.
- `sortLayer` looked up medians at every comparison and wrote positions at every swap, in maps. It looks each median up once, and writes each position once, at the end.

It's a copy, not a `replace` in `go.mod`, because an app built on the core doesn't get the core's `replace`. When a release of autog has the same, delete this folder and require that release.
