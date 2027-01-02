package engine

import (
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

func (g *graph) prunes[T thing](of T, d looper.Deed, prune looper.Deciding[T]) {
	looper.Unawaited(of, d, func(on looper.Turn) (looper.Change[T], error) {
		if !takenIn(g.config()) || !takenIn(of) {
			return nil, nil
		}
		return prune(on)
	}, aNewHour)
}

func (n *notifyTool) pruneNotices(looper.Turn) (looper.Change[*notifyTool], error) {
	aged, err := n.g.agedNotices(n.g.app.notificationRetention(), time.Now())
	if len(aged) == 0 {
		return nil, err
	}
	return func(w looper.Write, n *notifyTool) error { return n.drops(w, aged...) }, err
}

func (n *runHistory) prune(looper.Turn) (looper.Change[*runHistory], error) {
	vals, now := n.g.app.Settings(), time.Now()
	keep := history.Retention{Before: now.AddDate(0, 0, -vals.Int("history.retention-days")), Most: vals.Int("history.max-runs"), NeededFrom: n.neededFrom(now)}
	aged, err := history.Pruned(n.runs(), keep)
	from, _ := n.lookedBackFrom(now)
	if is := n.itsGaps(); len(aged) == 0 && len(is.TooLong()) == 0 && evaluating.Same(is, is.Since(from, n.staysOpen)) {
		return nil, err
	}
	stays := map[string]bool{}
	for _, e := range n.runs().Kept() {
		stays[e.ID] = !e.Ended()
	}
	if of := n.g.automation(n.name); of != nil && !of.sinceWhenOn().IsZero() {
		_, latest := n.latestTime(of.sinceWhenOn(), now)
		stays[latest] = true
	}
	aged = slices.DeleteFunc(aged, func(id string) bool { return stays[n.name+"/"+id] })
	return func(w looper.Write, n *runHistory) error {
		return errors.Join(n.drops(w, aged...), n.letsGoOfGaps(w, from))
	}, err
}

func (n *runHistory) neededFrom(now time.Time) time.Time {
	if of := n.g.automation(n.name); of != nil {
		return of.needsItsHistoryFrom(now)
	}
	return time.Time{}
}

func pruneLog[T thing](of T, log func(T) *stateAndLog) looper.Deciding[T] {
	return func(looper.Turn) (looper.Change[T], error) {
		stale, err := log(of).log().Stale(time.Now(), of.tendedBy().g.looksBackAtItsEventsFor())
		if len(stale) == 0 {
			return nil, err
		}
		return func(w looper.Write, of T) error {
			return log(of).logged.Change(w, func(l streams.Log) error { return l.Drop(stale...) })
		}, err
	}
}

func (n *spending) pruneSpend(looper.Turn) (looper.Change[*spending], error) {
	spent, err := n.spends().Listed()
	var old []string
	for _, s := range spent {
		if time.Since(s.At) > usage.Week {
			old = append(old, s.ID)
		}
	}
	if len(old) == 0 {
		return nil, err
	}
	return func(w looper.Write, n *spending) error {
		return n.spent.Change(w, func(spent keptSpend) error { return spent.Drop(old...) })
	}, err
}
