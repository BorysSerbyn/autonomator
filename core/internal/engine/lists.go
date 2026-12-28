package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

func (n *appNode) lists(g *graph) {
	hooks := alongWhatExists(g, func(x *automation) evaluating.Input[row[HookFacts]] { return x.row })
	n.hookRows = g.evaluator(n, "the automations", evaluating.Of3(hooks, n.remotesRows(Hooks), g.today(), listing[HookFacts]))
	n.streamRows = g.evaluator(n, "the streams", evaluating.Of4(alongWhatExists(g, func(x *Stream) evaluating.Input[row[StreamFacts]] { return x.row }),
		hooks, n.remotesRows(Streams), g.today(), streamListing))
}

func alongWhatExists[N statustree.Node, V any](g *graph, of func(N) evaluating.Input[V]) evaluating.Input[[]V] {
	return evaluating.Each(g.whatExists(), func(all []statustree.Node) (each []evaluating.Input[V]) {
		for _, n := range all {
			if x, is := n.(N); is {
				each = append(each, of(x))
			}
		}
		return each
	})
}

func (g *graph) today() evaluating.Input[time.Time] {
	return evaluating.Of1(g.theTime(), func(now time.Time) time.Time {
		y, m, d := now.Local().Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.Local)
	})
}

func (n *appNode) remotesRows(s Store) evaluating.Input[[]Followed] {
	return alongLines(&n.lines, func(x *remoteNode) evaluating.Input[Followed] {
		return evaluating.Of2(&x.definition, &x.state, func(def *remoteDefinition, st *remoteState) Followed {
			f := Followed{Remote: st.remoteAt(def), Hello: st.followed.Hello}
			if theirs := st.followed.Rows[s.Name()]; theirs != nil {
				f.Rows = map[string]json.RawMessage{s.Name(): theirs}
			}
			return f
		})
	})
}

func streamListing(rows []row[StreamFacts], hooks []row[HookFacts], remotes []Followed, day time.Time) *RowsWithRemotes[StreamFacts] {
	out := listing(rows, remotes, day)
	for i, s := range out.Rows {
		events := slices.Clone(s.Events)
		for _, h := range hooks {
			if h.is == nil {
				continue
			}
			for _, d := range h.is.Dependencies {
				if d.Stream != nil && d.Name == s.Name {
					s.Dependents = append(s.Dependents, DependentFacts{h.is.Name, d.Off})
				}
			}
			for j, e := range events {
				if h.hears != nil && h.hears.Stream == s.Name && h.hears.Matches(e.Type) {
					events[j].Hooks = append(slices.Clone(e.Hooks), h.is.Name)
				}
			}
		}
		s.Events = events
		out.Rows[i] = s
	}
	return out
}

func listNow[T any](g *graph, list *evaluating.Output[*RowsWithRemotes[T]], of ListOf) (*RowsWithRemotes[T], error) {
	all, err := outputNow(g, list)
	if err != nil {
		return nil, err
	}
	is, err := all.part(of)
	if of.Remote != "" && len(is.Remotes) == 0 {
		return nil, fmt.Errorf("no remote %q", of.Remote)
	}
	return is, err
}

type hooksListed struct{ ListOf }

func (q *hooksListed) answer(_ context.Context, g *graph) (any, error) {
	return listNow(g, g.theApp().hookRows, q.ListOf)
}

func (c *Client) ListHooks(of ListOf) (RowsWithRemotes[HookFacts], error) {
	return answered[RowsWithRemotes[HookFacts]](c, &hooksListed{of})
}

func (c *Client) WatchHooks(ctx context.Context, of ListOf, each func(RowsWithRemotes[HookFacts], error)) error {
	return watchList(ctx, c, askAutomations, of, each)
}

type streamsListed struct{ ListOf }

func (q *streamsListed) answer(_ context.Context, g *graph) (any, error) {
	return listNow(g, g.theApp().streamRows, q.ListOf)
}

func (c *Client) ListStreams(of ListOf) (RowsWithRemotes[StreamFacts], error) {
	return answered[RowsWithRemotes[StreamFacts]](c, &streamsListed{of})
}

func (c *Client) WatchStreams(ctx context.Context, of ListOf, each func(RowsWithRemotes[StreamFacts], error)) error {
	return watchList(ctx, c, askStreams, of, each)
}

func watchList[T any](ctx context.Context, c *Client, what string, of ListOf, each func(RowsWithRemotes[T], error)) error {
	return follow(ctx, c, what, of, silentUntilThereAreNews, whenDown(func() { each(RowsWithRemotes[T]{}, errDaemonDown) }), func(r *RowsWithRemotes[T]) { each(*r, nil) })
}
