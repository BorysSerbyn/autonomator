package mainloop

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"
)

const whatFollowsWithin = time.Minute

var errStillFollows = errors.New("what follows is still going on after a minute")

type waiter struct {
	follows bool
	done    chan struct{}
	mu      sync.Mutex
	left    int
	errs    []error
}

func newWaiter(follows bool) *waiter {
	return &waiter{follows: follows, left: 1, done: make(chan struct{})}
}

func (w *waiter) begins() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.left++
}

func (w *waiter) ends(err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err != nil {
		w.errs = append(w.errs, err)
	}
	if w.left--; w.left == 0 {
		close(w.done)
	}
}

func (w *waiter) wait(ctx context.Context) error {
	var enough <-chan time.Time
	if w.follows {
		enough = time.After(whatFollowsWithin)
	}
	select {
	case <-w.done:
		return errors.Join(w.errs...)
	case <-enough:
		return errStillFollows
	case <-ctx.Done():
		return ctx.Err()
	}
}

type awaiting struct {
	*waiter
	asked bool
}

type awaited []awaiting

func (a *awaited) by(w *waiter, asked bool) {
	if at := slices.IndexFunc(*a, func(has awaiting) bool { return has.waiter == w }); at >= 0 {
		(*a)[at].asked = (*a)[at].asked || asked
		return
	}
	w.begins()
	*a = append(*a, awaiting{w, asked})
}

func (a *awaited) byAll(of awaited) {
	for _, w := range of {
		a.by(w.waiter, w.asked)
	}
}

func (a *awaited) byWhoFollows(of awaited) {
	for _, w := range of {
		if w.follows {
			a.by(w.waiter, false)
		}
	}
}

func (a *awaited) ended(err error) {
	for _, w := range *a {
		if w.asked {
			w.ends(err)
		} else {
			w.ends(nil)
		}
	}
	*a = nil
}

func whoAwaits(by context.Context, w *waiter, asked bool) (who awaited) {
	if r := runIn(by); r != nil {
		who.byWhoFollows(r.awaited)
	}
	if w != nil {
		who.by(w, asked)
	}
	return who
}

type goKey struct{}

func in(ctx context.Context, is *run) context.Context { return context.WithValue(ctx, goKey{}, is) }

func OnItsOwn(ctx context.Context) context.Context { return in(ctx, &run{}) }

func runIn(ctx context.Context) *run {
	is, _ := ctx.Value(goKey{}).(*run)
	return is
}
