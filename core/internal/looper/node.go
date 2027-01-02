package looper

import (
	"context"
	"iter"
	"maps"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/state"
)

type Keyed interface{ Key() string }

type Thing interface {
	Keyed
	Tend()
	node() *Node
}

type Node struct {
	loop        *Loop
	thing       Thing
	made        string
	hooks       []*Hook
	evaluators  []Evaluated
	runs        []*Running
	stuck       state.NamedValue[stuckHooks]
	failed      state.NamedValue[failedHooks]
	neededSince state.Value[time.Time]
	lines       state.Value[Lines]
	circles     state.Value[[][]string]
}

var _ interface{ node() *Node } = (*Node)(nil)

func (n *Node) node() *Node { return n }

func (n *Node) Hooks() iter.Seq[*Hook] { return slices.Values(n.hooks) }

func (n *Node) Keeps(values any, called string) { n.loop.state.Keeps(values, n.thing.Key(), called) }

func (n *Node) hook(kind sequencer.Kind, d Deed, on evaluating.Input[[]trigger], act action) *Hook {
	h := &Hook{of: n, kind: kind, deed: d, triggers: on, act: act}
	n.hooks = append(n.hooks, h)
	return h
}

type Line struct {
	To  Thing
	Off bool
}

type Lines []Line

func (ls Lines) Same(as Lines) bool { return slices.Equal(ls, as) }

func (n *Node) Lines() Lines {
	if is := n.lines.Load(); is != nil {
		return *is
	}
	return nil
}

func (n *Node) ItsLines() evaluating.Input[Lines] {
	return evaluating.State(n.lines.Triggers()[0].Piece, n.Lines)
}

func (n *Node) ItsCircles() evaluating.Input[[][]string] {
	return evaluating.State(n.circles.Triggers()[0].Piece, n.Circles)
}

func (n *Node) Circles() [][]string {
	if is := n.circles.Load(); is != nil {
		return *is
	}
	return nil
}

func (n *Node) goesTo(w Write, lines Lines, circles [][]string) {
	if !n.Lines().Same(lines) {
		n.lines.Store(w, &lines)
	}
	if !evaluating.Same(n.Circles(), circles) {
		n.circles.Store(w, &circles)
	}
}

func (n *Node) itsOwn(w Write, change func() error) error {
	if n.isTheApps() {
		return change()
	}
	return w.By(n.thing.Key(), change)
}

func (n *Node) isTheApps() bool { return n.loop.app.node() == n }

func (n *Node) IsNeededNow(w Write) { n.neededSince.Store(w, new(time.Now())) }

func (n *Node) NeededSince() evaluating.Input[*time.Time] { return &n.neededSince }

func (n *Node) isNeededSince(at time.Time) bool {
	since := n.neededSince.Load()
	return since != nil && since.After(at)
}

type failedHooks map[string]string

func (f *failedHooks) why(h *Hook) string {
	if f == nil {
		return ""
	}
	return (*f)[h.Name()]
}

func (n *Node) ran(h *Hook, asked string, failed error) {
	why := ""
	if failed != nil {
		why = n.loop.Why(failed)
	}
	h.last.Store(&lastRun{time.Now(), asked})
	if h.Failed() == why {
		return
	}
	_ = n.loop.Write(context.Background(), func(w Write) error {
		is := failedHooks{}
		if was := n.failed.Load(); was != nil {
			maps.Copy(is, *was)
		}
		if is[h.Name()] = why; why == "" {
			delete(is, h.Name())
		}
		return n.failed.Holds(w, is)
	})
}

type stuckHooks map[string]time.Duration

func (s *stuckHooks) past(h *Hook) (atMost time.Duration) {
	if s == nil {
		return 0
	}
	return (*s)[h.Name()]
}

func (n *Node) seesWhatsStuck(w Write) {
	stuck := stuckHooks{}
	for _, h := range n.hooks {
		if atMost := n.loop.sequencer.StuckPast(h.Name()); atMost > 0 {
			stuck[h.Name()] = atMost
		}
	}
	if len(stuck) == 0 {
		n.stuck.Store(w, nil)
		return
	}
	n.stuck.Store(w, &stuck)
}

type Goes struct {
	*Hook
	InForce   bool
	WokenBy   []Waker
	Failed    string
	StuckPast time.Duration
}

func HowItsHooksGo(of Thing) evaluating.Input[[]Goes] {
	return evaluating.Each(evaluating.Fixed(of.node()), func(n *Node) (each []evaluating.Input[Goes]) {
		for _, h := range n.hooks {
			if h.kind != sequencer.Automator {
				each = append(each, h.goes())
			}
		}
		return each
	})
}

func (h *Hook) goes() evaluating.Input[Goes] {
	while := evaluating.Each(h.triggers, func(on []trigger) (each []evaluating.Input[bool]) {
		for _, t := range on {
			if !t.isntShown {
				each = append(each, t.While())
			}
		}
		return each
	})
	return evaluating.Of4(h.triggers, while, &h.of.failed, &h.of.stuck, func(on []trigger, while []bool, failed *failedHooks, stuck *stuckHooks) Goes {
		is := Goes{Hook: h, InForce: slices.Contains(while, true), Failed: failed.why(h), StuckPast: stuck.past(h)}
		for _, t := range on {
			if t.isntShown {
				continue
			}
			if while[0] {
				is.WokenBy = append(is.WokenBy, t.waker)
			}
			while = while[1:]
		}
		return is
	})
}

func (h *Hook) StuckPast() evaluating.Input[time.Duration] {
	return evaluating.Of1(&h.of.stuck, func(stuck *stuckHooks) time.Duration { return stuck.past(h) })
}
