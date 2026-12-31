package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/todo"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

func (n *toDoList) leftOfWhatRan() (left []todo.Item) {
	of, all := n.whose(), n.items.All()
	if of == nil || len(all) == 0 {
		return nil
	}
	is, since, looks := slices.Clone(all), time.Now(), of.ranSince
	for _, i := range all {
		since = occurrence.Earlier(since, i.DueSince())
	}
	if time.Since(since) < rateWindow {
		looks = of.ranAmongTheLatest
	}
	err := looks(since, func(e *history.Entry) {
		for at := range is {
			if e.Ended() {
				is[at] = is[at].After(e)
			}
		}
	})
	if err != nil {
		logf("%s: what it ran of what it had to can't all be read: %v", n.name, err)
	}
	for at, i := range is {
		if i.IsOver() || len(i.Events) < len(all[at].Events) {
			left = append(left, i)
		}
	}
	return left
}

func (n *toDoList) settlesWhatRan(_ context.Context, _ *App, again tryAgain) (ownChange[*toDoList], error) {
	if n.isLeftOver() {
		return func(n *toDoList) error { return n.empties() }, nil
	}
	if len(n.leftOfWhatRan()) == 0 {
		return nil, nil
	}
	return func(n *toDoList) error {
		var errs []error
		for _, left := range n.leftOfWhatRan() {
			errs = append(errs, n.items.Leaves(left))
		}
		err := errors.Join(errs...)
		if n.filed(err); err != nil {
			again(fileAgain)
		}
		return nil
	}, nil
}

func (n *toDoList) isLeftOver() bool { return n.g.isGone(automationKey + n.name) }

func (n *toDoList) empties() error {
	n.moveTo(occurrence.Place{})
	return n.items.DropAll()
}

func (n *toDoList) asksForWhatsDue(*App) toOutside {
	of := n.whose()
	if of == nil || of.history().cantBeSaved() {
		return toOutside{}
	}
	next, _ := n.next(of)
	if next.IsOver() {
		return toOutside{}
	}
	return doing(func(ctx context.Context) error {
		n.g.heard(ctx, whatsAskedFor, askingFor(n.name, next))
		return nil
	})
}

func (n *toDoList) next(of *automation) (left todo.Item, unread error) {
	for _, i := range n.items.Waiting() {
		if left, unread = of.leftOf(i); !left.IsOver() {
			return left, unread
		}
	}
	return todo.Item{}, nil
}

func (n *toDoList) prune(context.Context, *App, tryAgain) (ownChange[*toDoList], error) {
	if n.isLeftOver() {
		return func(n *toDoList) error { return n.empties() }, nil
	}
	of := n.whose()
	if of == nil {
		return nil, nil
	}
	was := n.isAt()
	is := was.PastItsRuns(n.resumes(of))
	if is.Listening == nil || is.Listening.Since.Equal(was.Listening.Since) {
		return nil, nil
	}
	return func(n *toDoList) error {
		n.moveTo(n.isAt().PastItsRuns(n.resumes(of)))
		return nil
	}, nil
}
