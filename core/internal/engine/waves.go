package engine

import (
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const wavesKept = 20

type waves struct {
	kept []*wave
	next chan struct{}
}

type wave struct {
	began, ended time.Time
	of           []string
	ran          []ran
	told         []string
}

type ran struct {
	evaluator string
	moved     bool
	health    runstatus.Health
}

func (ws *waves) sweeps(of []string, stillGoing bool, watch string) {
	if !stillGoing || len(ws.kept) == 0 {
		if n := len(ws.kept); n > 0 && ws.kept[n-1].quiet(watch) {
			ws.kept = ws.kept[:n-1]
		}
		if len(ws.kept) == wavesKept {
			ws.kept = slices.Delete(ws.kept, 0, 1)
		}
		ws.kept = append(ws.kept, &wave{began: time.Now()})
	}
	is := ws.kept[len(ws.kept)-1]
	for _, piece := range of {
		if !slices.Contains(is.of, piece) {
			is.of = append(is.of, piece)
		}
	}
}

func (w *wave) quiet(watch string) bool {
	return !slices.ContainsFunc(w.ran, func(r ran) bool { return r.moved && r.evaluator != watch })
}

func (ws *waves) wentThrough(r ran) {
	if len(ws.kept) == 0 {
		return
	}
	is := ws.kept[len(ws.kept)-1]
	is.ended = time.Now()
	if at := slices.IndexFunc(is.ran, func(was ran) bool { return was.evaluator == r.evaluator }); at < 0 {
		is.ran = append(is.ran, r)
	} else {
		r.moved = r.moved || is.ran[at].moved
		is.ran[at] = r
	}
	ws.shows()
}

func (ws *waves) wasTold(by string, at time.Time) {
	for _, w := range slices.Backward(ws.kept) {
		if !w.began.After(at) {
			if !slices.Contains(w.told, by) {
				w.told = append(w.told, by)
				ws.shows()
			}
			return
		}
	}
}

func (ws *waves) shows() {
	if ws.next != nil {
		close(ws.next)
		ws.next = nil
	}
}

func (ws *waves) onceMore() <-chan struct{} {
	if ws.next == nil {
		ws.next = make(chan struct{})
	}
	return ws.next
}

func (ws *waves) facts(watch string) (facts []WaveFacts) {
	for _, w := range slices.Backward(ws.kept) {
		is := WaveFacts{Began: w.began, Took: max(0, w.ended.Sub(w.began)), State: slices.Clone(w.of), Told: slices.Clone(w.told), Quiet: w.quiet(watch)}
		for _, r := range w.ran {
			is.Ran = append(is.Ran, RanFacts{Evaluator: r.evaluator, New: r.moved, Health: r.health})
		}
		facts = append(facts, is)
	}
	return facts
}
