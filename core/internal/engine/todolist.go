package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/todo"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const (
	toDoKey  = "to-do:"
	theItems = "items"
	whatsDue = "what's due"
)

type toDoList struct {
	tending
	name    string
	items   todo.List
	place   ownValue[occurrence.Place]
	unfiled unsaved
}

func (n *toDoList) Name() string { return n.name }
func (n *toDoList) Key() string  { return toDoKey + n.name }

func (*toDoList) SaysNothingWhileWell() {}

func (n *toDoList) whose() *automation { return n.g.automation(n.name) }

func (n *toDoList) listensFor() statustree.Node {
	if of := n.whose(); of != nil {
		return of
	}
	return n
}

func (g *graph) toDo(name string) *toDoList {
	if is := known(g, &toDoList{name: name}); is != nil {
		return is
	}
	return &toDoList{name: name, tending: tending{g: g}, items: todo.InMemory()}
}

func (n *automation) toDo() *toDoList { return n.g.toDo(n.name) }

func (n *toDoList) Implies() desired.Says {
	if n.items.Empty() && n.saved() == nil {
		return desired.Says{}
	}
	return desired.Says{Implies: []string{n.Key()}}
}

func (n *toDoList) belowTheApp() placeBelowTheApp {
	of := n.whose()
	return amongItsParts.onlyIf(of == nil || !of.present())
}

func (n *toDoList) joined(g *graph) {
	n.tending.joined(g)
	var err error
	if n.items, err = todo.Open(g.app.Layout.ToDo(n.name)); err != nil {
		logf("%s: what it still has to run can't all be read: %v", n.name, err)
	}
	g.tells(n, theItems, n.items, whoeverNamesIt)
	g.tellsWhatMoved(n, whatsDue, n.items, whoeverNamesIt, n.items.Asked)
}

type savedToDoList struct {
	Clock *occurrence.Place `json:"clock,omitempty"`
}

func (n *toDoList) saved() any {
	if at := n.isAt().Kept(); at != nil {
		return savedToDoList{at}
	}
	return nil
}

func (n *toDoList) restore(states atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedToDoList](states, key)
	n.place.Store(v.Clock)
	return err
}

func (n *toDoList) isAt() occurrence.Place {
	if p := n.place.Load(); p != nil {
		return *p
	}
	return occurrence.Place{}
}

func (n *toDoList) moveTo(p occurrence.Place) {
	if p != n.isAt() {
		n.place.Store(&p)
	}
}

func (n *toDoList) filed(err error) { n.unfiled.saved("what "+n.name+" still has to run", err) }

func (n *toDoList) judged(unfiled *string, hooks hooksGo) statustree.Verdict {
	v := statustree.Verdict{Problems: notSaved(unfiled, "what "+n.name+" still has to run can't be saved"), Target: runstatus.Target{Hook: n.name}.Aimed("")}
	for i := range v.Problems {
		v.Problems[i].PassesPause = true
	}
	return hooks.shownIn(v)
}

func (is toDoRead) catchesUp() bool { return is.catchingUp != nil }

func (n *toDoList) catchesUp() bool { return n.items.CatchingUp() != nil }

func (n *toDoList) toDoRead() evaluating.Input[toDoRead] {
	items := evaluating.State(partOf(n.Key(), theItems), func() toDoRead { return toDoRead{open: n.items.Gaps(), catchingUp: n.items.CatchingUp()} })
	return evaluating.Of2(items, &n.place, func(is toDoRead, at *occurrence.Place) toDoRead {
		is.place = at
		return is
	})
}

func (n *toDoList) openGaps(now time.Time) []runstatus.Gap {
	of := n.whose()
	if of == nil {
		return []runstatus.Gap{}
	}
	c, alone := of.standsAlone()
	if !alone {
		return []runstatus.Gap{}
	}
	return todo.GapsSince(n.items.Gaps(), now.Add(-c.CatchUpWindow))
}

func (n *toDoList) needsItsHistoryFrom(now time.Time) (since time.Time) {
	earliest := func(at time.Time) {
		if since.IsZero() || at.Before(since) {
			since = at
		}
	}
	if of := n.whose(); of != nil {
		if def := of.runnable(); def != nil && def.Config.gapWindow() != 0 {
			earliest(now.Add(-def.Config.gapWindow()))
		}
		if on := n.isAt().Listening; on != nil {
			if e, ran, _ := of.history().runs.NewestSince(on.Since, isATimesRun); ran && e.For.After(on.Since) {
				earliest(e.StartedAt.Truncate(time.Second))
			}
		}
	}
	for _, i := range n.items.Due() {
		earliest(i.DueSince())
	}
	return since
}
